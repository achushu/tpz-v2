package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"tpz/internal/domain"
)

// The order in which a connection is sent its views (16.2, 16.3; design
// §6.2). Commits refresh at once and a build can be overtaken between its
// read and its sending, so these tests play the overtaking by hand.

// connsWhere returns the server's connections whose peer satisfies pred.
func (ts *testServer) connsWhere(pred func(peer) bool) []*conn {
	ts.g.mu.Lock()
	defer ts.g.mu.Unlock()
	var out []*conn
	for c := range ts.g.conns {
		if pred(c.peer()) {
			out = append(out, c)
		}
	}
	return out
}

// openDisplays opens n displays of the ring and returns the clients with the
// server's side of each, in no particular order.
func (ts *testServer) openDisplays(n int) ([]*client, []*conn) {
	ts.t.Helper()
	var clients []*client
	for range n {
		c := dial(ts.t, ts)
		c.send(Inbound{Type: MsgHello, Display: ts.ring})
		c.expect(MsgWelcome)
		c.subscribe(ViewDisplay + ":" + ts.ring)
		clients = append(clients, c)
	}
	conns := ts.connsWhere(func(p peer) bool { return p.display == ts.ring })
	if len(conns) != n {
		ts.t.Fatalf("%d displays connected, want %d", len(conns), n)
	}
	return clients, conns
}

// lastSent is the revision and the data a connection was last sent of a view.
func (c *conn) lastSent(view string) (int, json.RawMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.subs[view].revision, c.subs[view].last
}

// message changes what the ring's display shows.
func (ts *testServer) message(text string) {
	ts.t.Helper()
	ts.Do(organizer, &domain.DisplayMode{Ring: ts.ring, Mode: domain.DisplayBlank, Message: text})
}

func showing(text string) func(json.RawMessage) bool {
	return func(d json.RawMessage) bool { return bytes.Contains(d, []byte(`"message":"`+text+`"`)) }
}

// TestLateRefreshDoesNotOverwriteANewerOne (16.2): two commits refresh at
// once, and the first is still going through the connections, with what it
// built, when the second has sent them the newer state. A ring's second
// display, or a second organizer, keeps the newer one.
func TestLateRefreshDoesNotOverwriteANewerOne(t *testing.T) {
	ts := newTestServer(t)
	clients, conns := ts.openDisplays(2)
	view := ViewDisplay + ":" + ts.ring
	ts.message("first")

	late := ts.g.newViewCache()
	conns[0].refresh(late) // builds the view of "first", and keeps it for the next display
	ts.message("second")
	sent := make([]int, len(conns))
	for i, c := range conns {
		sent[i], _ = c.lastSent(view)
	}
	conns[1].refresh(late)
	conns[0].refresh(late)
	for i, c := range conns {
		if rev, last := c.lastSent(view); rev != sent[i] || !showing("second")(last) {
			t.Errorf("connection %d was sent revision %d after %d, and left with %s", i+1, rev, sent[i], last)
		}
	}
	ts.message("third") // and goes on from there
	for i, c := range clients {
		c.waitView(view, showing("third"))
		c.mu.Lock()
		if c.gaps != 0 {
			t.Errorf("display %d: %d gaps", i+1, c.gaps)
		}
		c.mu.Unlock()
	}
}

// TestConcurrentCommitsLeaveEveryScreenRight (16.2, 16.3): with many commits
// at once no connection misses a revision or is sent two out of order, and
// each is left with what a fresh build of its view gives.
func TestConcurrentCommitsLeaveEveryScreenRight(t *testing.T) {
	ts := newTestServer(t)
	clients, conns := ts.openDisplays(4)
	view := ViewDisplay + ":" + ts.ring
	stop := make(chan struct{})
	for _, c := range clients {
		drain(c, stop)
	}
	const writers, each = 6, 25
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			for i := range each {
				ts.message(fmt.Sprintf("w%d-%d", w, i))
			}
		})
	}
	// Snapshots are asked for meanwhile, as a client that found a gap does.
	for _, c := range conns {
		wg.Go(func() {
			for range each {
				c.sendSnapshot(view)
			}
		})
	}
	wg.Wait()
	fresh := func() string {
		c := dial(t, ts)
		c.send(Inbound{Type: MsgHello, Display: ts.ring})
		c.expect(MsgWelcome)
		c.subscribe(view)
		c.mu.Lock()
		defer c.mu.Unlock()
		return string(c.views[view])
	}()
	if !strings.Contains(fresh, `"message":"w`) {
		t.Fatalf("the fresh view: %s", fresh)
	}
	for i, c := range clients {
		eventually(t, fmt.Sprintf("display %d to show the state as it is", i+1), func() bool {
			c.mu.Lock()
			defer c.mu.Unlock()
			return string(c.views[view]) == fresh
		})
	}
	close(stop)
	for i, c := range clients {
		c.mu.Lock()
		if c.gaps != 0 {
			t.Errorf("display %d: %d revisions out of order", i+1, c.gaps)
		}
		c.mu.Unlock()
	}
}

// TestOvertakenSnapshotIsAnswered (16.2): a client that asked for a snapshot
// gets one, also when a newer state went out while it was built: the newer
// one, as a snapshot with the next revision.
func TestOvertakenSnapshotIsAnswered(t *testing.T) {
	ts := newTestServer(t)
	clients, conns := ts.openDisplays(1)
	view := ViewDisplay + ":" + ts.ring
	ts.message("first")
	overtaken, err := conns[0].compute(view, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts.message("second")
	before, _ := conns[0].lastSent(view)
	conns[0].deliver(view, overtaken, true)
	for {
		m := clients[0].expect(MsgView)
		if m.Revision <= before {
			continue // what the two messages themselves sent
		}
		if m.Revision != before+1 || !m.Snapshot || !showing("second")(m.Data) {
			t.Errorf("answered with revision %d after %d, snapshot %v: %s", m.Revision, before, m.Snapshot, m.Data)
		}
		return
	}
}

// TestUnchangedBuildStillCounts (16.2): a change and its undoing leave a view
// as it was, and nothing is sent; the state between the two, arriving late,
// must not be taken for news.
func TestUnchangedBuildStillCounts(t *testing.T) {
	ts := newTestServer(t)
	ts.message("as it was")
	_, conns := ts.openDisplays(1)
	view := ViewDisplay + ":" + ts.ring
	c := conns[0]
	// The connection's own refreshes are left out: this plays them by hand.
	c.mu.Lock()
	sub := c.subs[view]
	delete(c.subs, view)
	c.mu.Unlock()
	ts.message("changed")
	between, err := c.compute(view, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts.message("as it was")
	after, err := c.compute(view, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.subs[view] = sub
	c.mu.Unlock()
	before, _ := c.lastSent(view)
	c.deliver(view, after, false)
	c.deliver(view, between, false)
	if rev, last := c.lastSent(view); rev != before || !showing("as it was")(last) {
		t.Errorf("sent revision %d after %d, and left with %s", rev, before, last)
	}
}

// TestDeliveryIsInOrder (16.3): builds offered to a connection by many
// goroutines at once go out in the order of their revisions, none missing,
// and never an older state after a newer one.
func TestDeliveryIsInOrder(t *testing.T) {
	const senders, each = 8, 400
	c := &conn{g: &Server{}, out: make(chan []byte, senders*each), subs: map[string]*subscription{ViewRing: {}}}
	var wg sync.WaitGroup
	for range senders {
		wg.Go(func() {
			for i := range each {
				n := c.g.builds.Add(1)
				c.deliver(ViewRing, built{data: fmt.Appendf(nil, `{"build":%d}`, n), stamp: stamp{build: n}}, i%10 == 0)
			}
		})
	}
	wg.Wait()
	close(c.out)
	revision, newest := 0, int64(0)
	for b := range c.out {
		var m Outbound
		var d struct{ Build int64 }
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		if err := json.Unmarshal(m.Data, &d); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		if m.Revision != revision+1 || d.Build < newest {
			t.Fatalf("revision %d of build %d was queued after revision %d of build %d", m.Revision, d.Build, revision, newest)
		}
		revision, newest = m.Revision, d.Build
	}
	if newest != senders*each {
		t.Errorf("left with build %d of %d", newest, senders*each)
	}
}

// TestViewMessage: the message put together by hand is the one the protocol
// describes.
func TestViewMessage(t *testing.T) {
	// As compute makes it: json.Marshal writes < and > as escapes.
	data, _ := json.Marshal(map[string]any{"name": "<b> 张伟 & co", "list": []any{1, nil}})
	for _, snapshot := range []bool{true, false} {
		want := Outbound{Type: MsgView, View: ViewDisplay + ":r\"1", Revision: 7, Snapshot: snapshot, Data: data}
		wantJSON, _ := json.Marshal(want)
		if got := viewMessage(want.View, want.Revision, snapshot, data); string(got) != string(wantJSON) {
			t.Errorf("got  %s\nwant %s", got, wantJSON)
		}
	}
}
