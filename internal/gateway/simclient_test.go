package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	ws, resp, err := websocket.Dial(ctx, ts.wsURL(), opts)
	if err != nil {
		t.Fatal(err)
	}
	extensions = resp.Header.Get("Sec-WebSocket-Extensions")
	ws.SetReadLimit(-1) // a browser has none; the library would stop at 32 KB
	start := time.Now()
	c = &client{t: t, ws: ws, in: make(chan Outbound, 256), views: map[string]json.RawMessage{}, revs: map[string]int{}, mono: func() time.Duration { return time.Since(start) }}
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

func (c *client) subscribe(views ...string) {
	c.t.Helper()
	c.send(Inbound{Type: MsgSubscribe, Views: views})
	for range views {
		c.expect(MsgView)
	}
}

// view decodes the latest copy of a view.
func (c *client) view(name string, v any) {
	c.t.Helper()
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
