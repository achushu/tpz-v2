package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"tpz/internal/auth"
	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/store"
)

// TestSlowClientIsClosedWithoutWaitingForIt (16.11): a client that stops
// reading is disconnected once its queue is full, and whoever was pushing to
// it is not kept waiting. The push happens on the goroutine that committed a
// command, so a wait there would be every other client's.
func TestSlowClientIsClosedWithoutWaitingForIt(t *testing.T) {
	ts := newTestServer(t)
	ws, _, err := websocket.Dial(ctx, ts.wsURL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	hello, _ := json.Marshal(Inbound{Type: MsgHello, Label: "Stalled tablet", Version: "test"})
	if err := ws.Write(ctx, websocket.MessageText, hello); err != nil {
		t.Fatal(err)
	}
	var welcome Outbound
	for welcome.Type != MsgWelcome {
		_, data, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		json.Unmarshal(data, &welcome)
	}
	// From here the client reads nothing, as a tablet does whose page hangs
	// or whose Wi-Fi has gone without the connection knowing it yet.
	conns := ts.g.connectionsOf(welcome.Device.ID)
	if len(conns) != 1 {
		t.Fatalf("%d connections of the device", len(conns))
	}
	c := conns[0]
	large := Outbound{Type: MsgError, Message: strings.Repeat("x", 64<<10)}
	var slowest time.Duration
	closed := false
	for i := 0; i < 8000 && !closed; i++ {
		start := time.Now()
		c.send(large)
		if d := time.Since(start); d > slowest {
			slowest = d
		}
		c.mu.Lock()
		closed = c.closed
		c.mu.Unlock()
	}
	if !closed {
		t.Fatal("the client that reads nothing was never closed")
	}
	if slowest > 2*time.Second {
		t.Errorf("a push to the slow client waited %s", slowest)
	}
	deadline := time.Now().Add(patience(5 * time.Second))
	for ts.g.Connections() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the slow client's connection did not end")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestSignInIsLimitedByHost (21, mischief on the venue network): after a
// few sign-ins that did not succeed, a host is refused before its password
// is looked at, right or wrong, and another host signs in meanwhile.
func TestSignInIsLimitedByHost(t *testing.T) {
	ts := newTestServer(t)
	ts.organizerToken()
	h := ts.g.Handler()
	signIn := func(remote, password string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"name":"organizer","password":"`+password+`"}`))
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for i := 0; i < auth.ThrottleAttempts; i++ {
		if rec := signIn("10.0.0.7:40000", "a guess at it"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password, attempt %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	rec := signIn("10.0.0.7:40001", "correct horse battery")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), "try again in") {
		t.Errorf("sign-in after the limit: %d, Retry-After %q, %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	if rec := signIn("10.0.0.8:40000", "correct horse battery"); rec.Code != http.StatusOK {
		t.Errorf("another host: %d %s", rec.Code, rec.Body)
	}
}

// TestDeviceWhoseIdentityCannotBeReadKeepsIt (4.6, 4.8): unknown is what the
// store says about an identity, not what a failed read leaves. A device
// whose identity could not be read is refused, without being told why
// (21.1), and is not registered as a new device, which would cost it its
// seat; once the store reads again it is back in its seat.
func TestDeviceWhoseIdentityCannotBeReadKeepsIt(t *testing.T) {
	ts := newTestServer(t)
	seat := ts.seats["Judge 1"].ID
	c := dial(t, ts)
	c.hello("Tablet 1")
	if ans := c.command("seat.claim", "", domain.SeatClaim{Seat: seat}); !ans.Accepted {
		t.Fatalf("claim %+v", ans)
	}
	identity := *c.identity
	c.close()
	devices := func() (n int) {
		ts.Store.Read(ctx, func(tx *sql.Tx) error { return tx.QueryRow("SELECT count(*) FROM devices").Scan(&n) })
		return n
	}
	rename := func(from, to string) {
		t.Helper()
		if err := ts.Store.Aside(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec("ALTER TABLE " + from + " RENAME TO " + to)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	before := devices()

	rename("device_secrets", "device_secrets_away")
	again := dial(t, ts)
	again.send(Inbound{Type: MsgHello, Device: &identity, Version: "test"})
	refused := false
	timeout := time.After(patience(5 * time.Second))
	for open := true; open; {
		select {
		case m, ok := <-again.in:
			switch {
			case !ok:
				open = false
			case m.Type == MsgWelcome:
				t.Fatalf("welcomed though its identity could not be read: %+v", m)
			case m.Type == MsgError:
				refused = true
				if strings.Contains(m.Message, "device_secrets") || strings.Contains(strings.ToLower(m.Message), "sql") {
					t.Errorf("the refusal carries internal details: %q", m.Message)
				}
			}
		case <-timeout:
			t.Fatal("the connection was neither welcomed nor closed")
		}
	}
	if !refused {
		t.Error("closed without a reason")
	}
	if n := devices(); n != before {
		t.Errorf("%d devices, %d before: the device was registered as a new one", n, before)
	}

	rename("device_secrets_away", "device_secrets")
	back := dial(t, ts)
	back.identity = &identity
	w := back.hello("")
	if w.Seat != seat || w.Device == nil || w.Device.ID != identity.ID || w.Device.Secret != "" {
		t.Errorf("after the store reads again: %+v, device %+v", w, w.Device)
	}
}

// TestSeatThatCannotBeReadIsNotNoSeat (4.8, 16.2): a read that fails says
// nothing about a device's seat or about the ring a change touched. The
// device is not taken for one without a seat, whose input would be refused
// for good, and the change is taken to touch every ring.
func TestSeatThatCannotBeReadIsNotNoSeat(t *testing.T) {
	ts := newTestServer(t)
	seat := ts.seats["Judge 1"].ID
	c := dial(t, ts)
	c.hello("Tablet 1")
	if ans := c.command("seat.claim", "", domain.SeatClaim{Seat: seat}); !ans.Accepted {
		t.Fatalf("claim %+v", ans)
	}
	conns := ts.g.connectionsOf(c.identity.ID)
	if len(conns) != 1 {
		t.Fatalf("%d connections of the device", len(conns))
	}
	if a, err := conns[0].actorNow(ctx); err != nil || a != (store.Actor{Kind: store.ActorSeat, ID: seat}) {
		t.Fatalf("actor %+v %v", a, err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if a, err := conns[0].actorNow(gone); err == nil {
		t.Errorf("with its seat unread the device acts as %+v", a)
	}

	change := []store.Entry{{Command: store.Command{Kind: "score.submit", Target: ts.entries[0]}}}
	if sc := ts.g.scopeOf(change); sc.all || !sc.rings[ts.ring] || len(sc.rings) != 1 {
		t.Errorf("scope of a score: %+v", sc)
	}
	ts.Store.Close()
	if sc := ts.g.scopeOf(change); !sc.all {
		t.Errorf("scope of a change that could not be read: %+v", sc)
	}
}

// TestConnectionsAreReadWhileOthersSayHello: who a connection is is set by
// its own goroutine at hello and read by others (the goroutine pushing views
// after a commit, a notice looking for a device's connections). It is read
// under the connection's lock; the race detector fails this test otherwise.
func TestConnectionsAreReadWhileOthersSayHello(t *testing.T) {
	ts := newTestServer(t)
	stop := make(chan struct{})
	var reading sync.WaitGroup
	reading.Add(1)
	go func() {
		defer reading.Done()
		for {
			select {
			case <-stop:
				return
			default:
				ts.g.connectionsOf("no such device")
				ts.g.refreshAll()
			}
		}
	}()
	for i := 0; i < 20; i++ {
		c := dial(t, ts)
		c.hello("Tablet")
		c.subscribe(ViewJoin, ViewMe)
		c.heartbeat(health.Figures{AppVersion: "test", Visible: true})
	}
	close(stop)
	reading.Wait()
}

// TestRefreshResolvesSeatsOnce (22.2): a refresh reads the seats devices
// hold once and resolves every connection's actor from that, as each
// connection's own read would. What it read may be a moment old by the time
// a view is built, so a seat handed over in between is not shown to the
// device that lost it.
func TestRefreshResolvesSeatsOnce(t *testing.T) {
	ts := newTestServer(t)
	seat := ts.seats["Judge 1"].ID
	seated := dial(t, ts)
	seated.hello("Tablet 1")
	if ans := seated.command("seat.claim", "", domain.SeatClaim{Seat: seat}); !ans.Accepted {
		t.Fatalf("claim %+v", ans)
	}
	bare := dial(t, ts)
	bare.hello("Tablet 2")
	org := dial(t, ts)
	org.helloSession(ts.organizerToken())
	connOf := func(c *client) *conn {
		t.Helper()
		conns := ts.g.connectionsOf(c.identity.ID)
		if len(conns) != 1 {
			t.Fatalf("%d connections of %s", len(conns), c.identity.ID)
		}
		return conns[0]
	}
	var orgConn *conn
	ts.g.mu.Lock()
	for c := range ts.g.conns {
		if c.peer().organizer {
			orgConn = c
		}
	}
	ts.g.mu.Unlock()

	cache := ts.g.newViewCache()
	if cache.seats == nil || len(cache.seats) != 1 {
		t.Fatalf("seats held: %+v", cache.seats)
	}
	for name, c := range map[string]*conn{"seated": connOf(seated), "without a seat": connOf(bare), "organizer": orgConn} {
		p := c.peer()
		own, err := c.actorNow(ctx)
		if got := p.seated(cache.seats[p.device]); err != nil || got != own {
			t.Errorf("%s: from the refresh's seats %+v, by its own read %+v (%v)", name, got, own, err)
		}
	}
	if a, _ := connOf(seated).actorNow(ctx); a != (store.Actor{Kind: store.ActorSeat, ID: seat}) {
		t.Errorf("seated device acts as %+v", a)
	}
	if _, err := connOf(seated).compute(ViewRing, cache); err != nil {
		t.Fatalf("the seated device's ring view: %v", err)
	}

	// The seat goes to the other device after the seats were read.
	if ans := bare.command("seat.claim", "", domain.SeatClaim{Seat: seat, Confirm: domain.Confirmed}); !ans.Accepted {
		t.Fatalf("takeover %+v", ans)
	}
	stale := &viewCache{data: map[string]json.RawMessage{}, seats: cache.seats}
	if data, err := connOf(seated).compute(ViewRing, stale); err == nil {
		t.Errorf("the device that lost the seat is still shown it: %s", data)
	}
	if _, err := connOf(bare).compute(ViewRing, ts.g.newViewCache()); err != nil {
		t.Errorf("the device that took the seat: %v", err)
	}
}

// TestDeliveringANoticeLeavesTheOthersWaiting (19.7): pushing one notice to
// a connected device marks that notice delivered and no other. One that is
// still waiting for the device reaches it at its next hello, once.
func TestDeliveringANoticeLeavesTheOthersWaiting(t *testing.T) {
	ts := newTestServer(t)
	c := dial(t, ts)
	id := c.hello("Tablet 1").Device.ID
	ts.mon.Notify(id, "message", "first") // kept, and not pushed yet
	ts.g.deliver(id, ts.mon.Notify(id, "message", "second"))
	if m := c.expect(MsgNoticeS); m.Notice == nil || m.Notice.Text != "second" {
		t.Fatalf("pushed %+v", m.Notice)
	}
	c.close()
	again := dial(t, ts)
	again.identity = c.identity
	again.hello("")
	if m := again.expect(MsgNoticeS); m.Notice == nil || m.Notice.Text != "first" {
		t.Errorf("at the next hello %+v", m.Notice)
	}
	again.expectNone(MsgNoticeS, 300*time.Millisecond)
}
