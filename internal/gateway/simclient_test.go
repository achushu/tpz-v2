package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"tpz/internal/auth"
	"tpz/internal/clock"
	"tpz/internal/command"
	"tpz/internal/domain"
	"tpz/internal/domain/domaintest"
	"tpz/internal/health"
	"tpz/internal/store"
)

var ctx = context.Background()

// testServer is a gateway over the Lakeside competition (domaintest): one
// ring of five judges and a USWU event with three entries.
type testServer struct {
	*domaintest.World
	t       *testing.T
	g       *Server
	mon     *health.Monitor
	http    *httptest.Server
	ring    string
	entries []string
	seats   map[string]domain.Seat
}

var organizer = domaintest.Organizer

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	w := domaintest.New(t, nil)
	s := w.Store
	os.MkdirAll(filepath.Join(w.Dir, "devices"), 0o755)
	ts := &testServer{World: w, t: t}
	var err error
	ts.mon, err = health.Open(w.Dir, func(device string) (bool, string, string) {
		var seat *domain.Seat
		s.Read(ctx, func(tx *sql.Tx) error { seat, _ = domain.SeatOfDevice(tx, device); return nil })
		if seat == nil {
			return false, "", ""
		}
		return true, seat.Label(), seat.RingID
	})
	if err != nil {
		t.Fatal(err)
	}
	ts.g = New(s, w.Model, ts.mon)
	ts.g.AllowInsecureOrigins = true
	ts.g.Logf = func(format string, args ...any) { t.Logf(format, args...) }
	ts.http = httptest.NewServer(ts.g.Handler())
	ts.g.Address = ts.http.URL
	t.Cleanup(func() { ts.g.Close(); ts.http.Close(); ts.mon.Close() }) // before the world closes its store

	l := w.Lakeside(nil)
	ts.ring, ts.entries, ts.seats = l.Ring.ID, l.Entries, l.Ring.Seats
	return ts
}

func (ts *testServer) wsURL() string { return "ws" + strings.TrimPrefix(ts.http.URL, "http") + "/ws" }

// client is a simulated device or organizer client over a real WebSocket.
type client struct {
	t     *testing.T
	ws    *websocket.Conn
	in    chan Outbound
	mu    sync.Mutex
	views map[string]json.RawMessage
	revs  map[string]int
	gaps  int
	// received is the last revision of each view the reader took off the
	// connection, and ended says that it has stopped; server is the server's
	// side of the connection and g its gateway (see caughtUp).
	received map[string]int
	ended    bool
	server   *conn
	g        *Server
	// identity the device holds, as a browser would in IndexedDB
	identity *Identity
	est      clock.Estimator
	mono     func() time.Duration
	n        int
	cancel   context.CancelFunc
}

func dial(t *testing.T, ts *testServer) *client {
	t.Helper()
	c, _ := dialWith(t, ts, nil)
	return c
}

// dialWith connects as dial does, with the options given (nil: the
// library's, which offer no compression), and returns the extensions the
// server agreed to.
func dialWith(t *testing.T, ts *testServer, opts *websocket.DialOptions) (c *client, extensions string) {
	t.Helper()
	// One client connects at a time, so that the connection the server gains
	// meanwhile is this client's (see caughtUp).
	dialing.Lock()
	defer dialing.Unlock()
	all := func(peer) bool { return true }
	before := map[*conn]bool{}
	for _, sc := range ts.connsWhere(all) {
		before[sc] = true
	}
	ws, resp, err := websocket.Dial(ctx, ts.wsURL(), opts)
	if err != nil {
		t.Fatal(err)
	}
	extensions = resp.Header.Get("Sec-WebSocket-Extensions")
	ws.SetReadLimit(-1) // a browser has none; the library would stop at 32 KB
	start := time.Now()
	c = &client{t: t, ws: ws, in: make(chan Outbound, 256), views: map[string]json.RawMessage{}, revs: map[string]int{}, received: map[string]int{}, g: ts.g, mono: func() time.Duration { return time.Since(start) }}
	// The server registers a connection just after it has accepted it. One
	// that it never registers, as when it is closing, leaves the client
	// without its other side, and its reads as they come.
	for deadline := time.Now().Add(patience(2 * time.Second)); c.server == nil && time.Now().Before(deadline); {
		for _, sc := range ts.connsWhere(all) {
			if !before[sc] {
				c.server = sc
			}
		}
		if c.server == nil {
			time.Sleep(time.Millisecond)
		}
	}
	rctx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	go c.reader(rctx)
	t.Cleanup(func() { c.close() })
	return c, extensions
}

func (c *client) close() {
	c.cancel()
	c.ws.Close(websocket.StatusNormalClosure, "bye")
}

func (c *client) reader(rctx context.Context) {
	for {
		_, data, err := c.ws.Read(rctx)
		if err != nil {
			c.mu.Lock()
			c.ended = true
			c.mu.Unlock()
			close(c.in)
			return
		}
		var m Outbound
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		if m.Type == MsgView {
			c.mu.Lock()
			// A revision other than the next is a gap (16.2): count it, and
			// the test decides whether to ask for a snapshot. A snapshot is in
			// its place in the order too (16.3), which a browser does not check.
			if c.revs[m.View] != 0 && m.Revision != c.revs[m.View]+1 {
				c.gaps++
			}
			c.revs[m.View] = m.Revision
			c.received[m.View] = m.Revision
			c.views[m.View] = m.Data
			c.mu.Unlock()
		}
		c.in <- m
	}
}

func (c *client) send(m Inbound) {
	c.t.Helper()
	b, _ := json.Marshal(m)
	if err := c.ws.Write(ctx, websocket.MessageText, b); err != nil {
		c.t.Fatalf("write: %v", err)
	}
}

func (c *client) sendRaw(s string) {
	c.ws.Write(ctx, websocket.MessageText, []byte(s))
}

// patience is how long a helper waits for the server before it fails the
// test: d as written, and ten times d under the race detector, which slows
// the server and the simulated clients several-fold. A wait is only an
// upper limit, so a longer one changes nothing in a run that passes.
func patience(d time.Duration) time.Duration {
	if raceBuild {
		return 10 * d
	}
	return d
}

// eventually waits until cond holds, failing on timeout: for what the server
// does after a message it does not answer, where a fixed sleep would guess.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(patience(5 * time.Second)); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", what)
		}
	}
}

// statusWhen waits for the monitor's status of a device to be as wanted, and
// returns it as it then is, or as it is when the wait is over, for the test to
// check. A heartbeat is answered before it is recorded: the server measures
// the round trip beside its answer (handleHeartbeat), so a status read straight
// after heartbeat returns may not have it yet.
func (ts *testServer) statusWhen(device string, wanted func(health.Status) bool) health.Status {
	deadline := time.Now().Add(patience(5 * time.Second))
	for {
		st := ts.mon.Status(device)
		if wanted(st) || time.Now().After(deadline) {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// expect waits for the next message of a type, failing on timeout.
func (c *client) expect(typ string) Outbound {
	c.t.Helper()
	wait := patience(5 * time.Second)
	timeout := time.After(wait)
	for {
		select {
		case m, ok := <-c.in:
			if !ok {
				c.t.Fatalf("connection closed while waiting for %s", typ)
			}
			if m.Type == typ {
				return m
			}
		case <-timeout:
			c.t.Fatalf("no %s message within %s", typ, wait)
		}
	}
}

// expectNone asserts that no message of a type arrives within a short time.
func (c *client) expectNone(typ string, d time.Duration) {
	c.t.Helper()
	timeout := time.After(d)
	for {
		select {
		case m, ok := <-c.in:
			if !ok {
				return
			}
			if m.Type == typ {
				c.t.Fatalf("unexpected %s message: %+v", typ, m)
			}
		case <-timeout:
			return
		}
	}
}

// hello says hello as a device, keeping the issued identity.
func (c *client) hello(label string) Outbound {
	c.t.Helper()
	c.send(Inbound{Type: MsgHello, Device: c.identity, Label: label, Version: "test"})
	w := c.expect(MsgWelcome)
	if w.Device != nil && w.Device.Secret != "" {
		c.identity = w.Device
	}
	return w
}

func (c *client) helloSession(token string) Outbound {
	c.send(Inbound{Type: MsgHello, Session: token})
	return c.expect(MsgWelcome)
}

// command sends a command and returns its answer.
func (c *client) command(kind, target string, payload any) command.Answer {
	c.t.Helper()
	c.n++
	id := fmt.Sprintf("%p-%d", c, c.n)
	return c.commandID(id, kind, target, payload)
}

func (c *client) commandID(id, kind, target string, payload any) command.Answer {
	c.t.Helper()
	b, _ := json.Marshal(payload)
	c.send(Inbound{Type: MsgCommand, ID: id, Kind: kind, Target: target, Payload: b})
	for {
		m := c.expect(MsgAnswer)
		if m.Answer.ID == id {
			return *m.Answer
		}
	}
}

// subscribe subscribes to the views and waits for the snapshot of each, which
// is the server's answer to a subscription. Any view message is not taken
// for it: an update of a view subscribed to earlier can be on its way, and
// counted as the answer it would leave the view asked for unread.
func (c *client) subscribe(views ...string) {
	c.t.Helper()
	c.send(Inbound{Type: MsgSubscribe, Views: views})
	waiting := map[string]bool{}
	for _, v := range views {
		waiting[v] = true
	}
	wait := patience(5 * time.Second)
	timeout := time.After(wait)
	for len(waiting) > 0 {
		select {
		case m, ok := <-c.in:
			if !ok {
				c.t.Fatalf("connection closed while waiting for the snapshot of %v", slices.Sorted(maps.Keys(waiting)))
			}
			if m.Type == MsgView && m.Snapshot {
				delete(waiting, m.View)
			}
		case <-timeout:
			c.t.Fatalf("no snapshot of %v within %s", slices.Sorted(maps.Keys(waiting)), wait)
		}
	}
}

// dialing is held while a client connects (dialWith).
var dialing sync.Mutex

// caughtUp waits until the client has received the view as the server last
// sent it to this connection. A command is answered to its sender when the
// views of its ring have been queued for the ring's connections, and that
// says nothing of what another client has read by then: a view read at once
// can be the one from before, and a test that reads it fails now and then
// (TestFullScriptedCompetition did, and TestOvernightIdle could). So every
// read of a view waits here first, and no test has to remember to: after a
// command that was answered, or a refresh the test asked for itself, view
// gives the state as it is, with no waitView before it. waitView is for what
// the server does by itself later (a notice, the tick, a pass that is held),
// and for a state that is itself what the test asserts.
//
// It asks the server's side of the connection what it has sent, which it
// keeps with each view's revision, and waits for the reader to have taken
// that revision off the connection. Nothing is asked of the server over the
// connection, so nothing is sent that would not have been: a view the server
// failed to send is still missing afterwards, and the test still sees that.
// The office's views are sent by a pass of their own (office.go), which is
// hurried and waited for first, as it is for an organizer's own command.
//
// It takes nothing from c.in, where a test may be waiting for a message.
func (c *client) caughtUp(name string) {
	c.t.Helper()
	sc := c.server
	if sc == nil {
		return
	}
	if sc.peer().office() {
		c.g.settleOffice()
	}
	wait := patience(5 * time.Second)
	for deadline := time.Now().Add(wait); ; time.Sleep(time.Millisecond) {
		sc.mu.Lock()
		sent, closed := 0, sc.closed
		if sub := sc.subs[name]; sub != nil {
			sent = sub.revision
		}
		sc.mu.Unlock()
		c.mu.Lock()
		received, ended := c.received[name], c.ended
		c.mu.Unlock()
		// A connection that has ended brings nothing more: what the client
		// holds is all it will have.
		if received >= sent || closed || ended {
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("view %s: the server sent revision %d and the client has revision %d after %s", name, sent, received, wait)
		}
	}
}

// view decodes the latest copy of a view, once the client has all the
// server has sent it of that view (caughtUp).
func (c *client) view(name string, v any) {
	c.t.Helper()
	c.caughtUp(name)
	c.mu.Lock()
	data := c.views[name]
	c.mu.Unlock()
	if err := json.Unmarshal(data, v); err != nil {
		c.t.Fatalf("view %s: %v (%s)", name, err, data)
	}
}

// waitView waits until the view satisfies pred.
func (c *client) waitView(name string, pred func(json.RawMessage) bool) {
	c.t.Helper()
	deadline := time.After(patience(5 * time.Second))
	for {
		c.mu.Lock()
		data := c.views[name]
		c.mu.Unlock()
		if data != nil && pred(data) {
			return
		}
		select {
		case m, ok := <-c.in:
			if !ok {
				c.t.Fatal("closed while waiting for a view")
			}
			_ = m
		case <-deadline:
			c.t.Fatalf("view %s did not reach the expected state: %s", name, data)
		}
	}
}

// heartbeat sends a heartbeat and feeds the clock estimator.
func (c *client) heartbeat(f health.Figures) {
	c.t.Helper()
	sent := c.mono()
	c.send(Inbound{Type: MsgHeartbeat, T: int64(sent), Figures: &f})
	m := c.expect(MsgClock)
	recv := c.mono()
	wall, _ := time.Parse(time.RFC3339Nano, m.Server.Wall)
	c.est.Add(clock.Sample{ClientSend: time.Duration(m.T), ClientReceive: recv, Server: store.Stamp{Run: m.Server.Run, Mono: time.Duration(m.Server.Mono), Wall: wall}})
}

// now is the client's estimate of server time as an instant for a command.
func (c *client) now() domain.Instant {
	c.t.Helper()
	st, unc, ok := c.est.Now(c.mono())
	if !ok {
		c.t.Fatal("no clock estimate; marking and timing are refused until one exists (6.6)")
	}
	return domain.Instant{Run: st.Run, Mono: st.Mono, Wall: st.Wall, Uncertainty: unc}
}

// organizerToken sets the first credential and signs in over HTTP.
func (ts *testServer) organizerToken() string {
	ts.t.Helper()
	post := func(path, body string, hdr map[string]string) (int, map[string]any) {
		req, _ := http.NewRequest("POST", ts.http.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			ts.t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	var first bool
	ts.Store.Read(ctx, func(tx *sql.Tx) error { first, _ = auth.FirstStart(tx); return nil })
	if first {
		if code, out := post("/api/first-start", `{"name":"organizer","password":"correct horse battery"}`, nil); code != 200 {
			ts.t.Fatalf("first start %d %v", code, out)
		}
	}
	code, out := post("/api/login", `{"name":"organizer","password":"correct horse battery"}`, nil)
	if code != 200 {
		ts.t.Fatalf("login %d %v", code, out)
	}
	return out["session"].(string)
}
