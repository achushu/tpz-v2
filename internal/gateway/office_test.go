package gateway

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// The office's pass (22.2; design §6.2): that it holds nobody up, that it
// shows every change, and that an organizer's answer comes after its effect.

// hold keeps every connection of a group of readers busy until the function
// it returns is called, or the test ends.
func (ts *testServer) hold(r store.Readers, reads int) (release func()) {
	ts.t.Helper()
	stop := make(chan struct{})
	var held, ended sync.WaitGroup
	for range reads {
		held.Add(1)
		ended.Go(func() {
			err := ts.Store.View(ctx, r, func(tx *sql.Tx) error {
				_, err := revision(tx)
				held.Done()
				<-stop
				return err
			})
			if err != nil {
				ts.t.Errorf("holding a connection: %v", err)
			}
		})
	}
	held.Wait()
	release = sync.OnceFunc(func() { close(stop); ended.Wait() })
	ts.t.Cleanup(release)
	return release
}

// fresh builds one of the office's views as it is now, beside the gateway.
func (ts *testServer) fresh(view string, organizer bool) string {
	ts.t.Helper()
	var b []byte
	err := ts.Store.Read(ctx, func(tx *sql.Tx) error {
		var v any
		var err error
		switch view {
		case ViewManage:
			v, err = ts.Model.BuildManageView(tx)
		case ViewVenue:
			v, err = ts.Model.BuildVenueView(tx)
		case ViewResults:
			v, err = ts.Model.BuildResultsView(tx, domain.ResultsOptions{Organizer: organizer, Public: ts.g.resultsPublic(tx)})
		}
		if err == nil {
			b, err = json.Marshal(v)
		}
		return err
	})
	if err != nil {
		ts.t.Fatal(err)
	}
	return string(b)
}

// shown is the copy of a view the client was last sent.
func (c *client) shown(view string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.views[view])
}

func (ts *testServer) organizerClient(views ...string) *client {
	ts.t.Helper()
	c := dial(ts.t, ts)
	c.helloSession(ts.organizerToken())
	c.subscribe(views...)
	return c
}

// judging seats a head judge and a judge and calls the first routine.
func (ts *testServer) judging() (head, judge *client) {
	ts.t.Helper()
	seat := func(label string) *client {
		c := dial(ts.t, ts)
		c.hello(label)
		if ans := c.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats[label].ID}); !ans.Accepted {
			ts.t.Fatalf("claim %+v", ans)
		}
		c.subscribe(ViewRing)
		return c
	}
	head, judge = seat("Head judge"), seat("Judge 1")
	next := domain.RingNext{}
	next.Ring = ts.ring
	if ans := head.command("ring.next", ts.ring, next); !ans.Accepted {
		ts.t.Fatalf("next %+v", ans)
	}
	return head, judge
}

// TestOfficeHoldsNoRing (22.2): with the office's pass stuck in a read, a
// judge's score is answered and reaches the head judge, and the office sees
// it once it can.
func TestOfficeHoldsNoRing(t *testing.T) {
	ts := newTestServer(t)
	org := ts.organizerClient(ViewManage, ViewOps)
	head, judge := ts.judging()
	release := ts.hold(store.Office, 1)
	if ans := judge.command("score.submit", ts.entries[0], domain.ScoreSubmit{Entry: ts.entries[0], Value: "8.5"}); !ans.Accepted {
		t.Fatalf("score %+v", ans)
	}
	head.waitView(ViewRing, func(d json.RawMessage) bool { return bytes.Contains(d, []byte(`"value":"8.5"`)) })
	if org.shown(ViewManage) == ts.fresh(ViewManage, true) {
		t.Error("the office was not held: this test shows nothing")
	}
	release()
	eventually(t, "the office to be shown the score", func() bool { return org.shown(ViewManage) == ts.fresh(ViewManage, true) })
}

// TestRequestsHoldNoOne (22.2): with every connection for requests busy, the
// rings judge and an organizer's command is answered, its effect before it.
func TestRequestsHoldNoOne(t *testing.T) {
	ts := newTestServer(t)
	org := ts.organizerClient(ViewManage)
	head, judge := ts.judging()
	ts.hold(store.Requests, 2)
	if ans := judge.command("score.submit", ts.entries[0], domain.ScoreSubmit{Entry: ts.entries[0], Value: "8.5"}); !ans.Accepted {
		t.Fatalf("score %+v", ans)
	}
	head.waitView(ViewRing, func(d json.RawMessage) bool { return bytes.Contains(d, []byte(`"value":"8.5"`)) })
	began := time.Now()
	if ans := org.command("ring.create", "", domain.RingCreate{Key: "ring-9", Name: "Ring 9"}); !ans.Accepted {
		t.Fatalf("ring %+v", ans)
	}
	if took := time.Since(began); took > patience(officePatience)/2 {
		t.Errorf("answered after %v", took)
	}
	if !strings.Contains(org.shown(ViewManage), `"Ring 9"`) {
		t.Error("the answer came before its effect")
	}
}

// TestOrganizerIsAnsweredAfterTheEffect (13.9): when an organizer's command
// or request is answered, the organizer's views show what it did.
func TestOrganizerIsAnsweredAfterTheEffect(t *testing.T) {
	ts := newTestServer(t)
	token := ts.organizerToken()
	org := ts.organizerClient(ViewManage, ViewResults, ViewOps)
	current := func(what string) {
		t.Helper()
		if org.shown(ViewManage) != ts.fresh(ViewManage, true) || org.shown(ViewResults) != ts.fresh(ViewResults, true) {
			t.Errorf("%s: answered before the views showed it", what)
		}
	}
	text := func(s string) *string { return &s }
	for i := range 3 {
		key := fmt.Sprintf("extra-%d", i)
		for _, c := range []struct {
			kind, target string
			payload      any
		}{
			{"competitor.create", "", domain.CompetitorCreate{Key: key, Name: "Extra " + key}},
			{"ring.create", "", domain.RingCreate{Key: key, Name: "Ring " + key}},
			{"ring.update", ts.ring, domain.RingUpdate{ID: ts.ring, Name: text("Renamed " + key)}},
			{"entry.create", "", domain.EntryCreate{Key: key, EventKey: "us", CompetitorKey: key}},
			{"display.mode", ts.ring, domain.DisplayMode{Ring: ts.ring, Mode: domain.DisplayBlank, Message: key}},
		} {
			if ans := org.command(c.kind, c.target, c.payload); !ans.Accepted {
				t.Fatalf("%s %+v", c.kind, ans)
			}
			current(c.kind)
		}
	}

	// A request that is not a command: a relay key, shown by the operations view.
	req, _ := http.NewRequest("POST", ts.http.URL+"/api/feed/keys", strings.NewReader(`{"name":"Web relay"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("issuing a key: %d", resp.StatusCode)
	}
	// What was queued for the organizer before the answer may still be on its
	// way over the other connection, so it is the server's side that is asked.
	conns := ts.connsWhere(func(p peer) bool { return p.organizer })
	if _, last := conns[0].lastSent(ViewOps); !bytes.Contains(last, []byte(`"Web relay"`)) {
		t.Error("the request was answered before the operations view showed it")
	}
}

// TestOrganizersAnswerDoesNotWaitForEver: when the pass cannot run, the
// answer goes before a client would give its connection up, and the view
// follows.
func TestOrganizersAnswerDoesNotWaitForEver(t *testing.T) {
	ts := newTestServer(t)
	org := ts.organizerClient(ViewManage)
	release := ts.hold(store.Office, 1)
	began := time.Now()
	if ans := org.command("ring.create", "", domain.RingCreate{Key: "ring-9", Name: "Ring 9"}); !ans.Accepted {
		t.Fatalf("ring %+v", ans)
	}
	if took := time.Since(began); took < officePatience || (took > 3*time.Second && !raceBuild) {
		t.Errorf("answered after %v, want between %v and the client's 3 s", took, officePatience)
	}
	if strings.Contains(org.shown(ViewManage), `"Ring 9"`) {
		t.Error("the pass was not held: this test shows nothing")
	}
	release()
	org.waitView(ViewManage, func(d json.RawMessage) bool { return bytes.Contains(d, []byte(`"Ring 9"`)) })
}

// TestOfficeMissesNothing (15.4, 19.1): after commands from many sides at
// once every office view is as a fresh build of it.
func TestOfficeMissesNothing(t *testing.T) {
	ts := newTestServer(t)
	org := ts.organizerClient(ViewManage, ViewResults)
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{"public_results": true}})
	pub := dial(t, ts)
	pub.send(Inbound{Type: MsgHello, Public: true})
	pub.expect(MsgWelcome)
	pub.subscribe(ViewResults)
	venue := dial(t, ts)
	venue.send(Inbound{Type: MsgHello, Display: ViewVenue})
	venue.expect(MsgWelcome)
	venue.subscribe(ViewVenue)
	stop := make(chan struct{})
	defer close(stop)
	for _, c := range []*client{org, pub, venue} {
		drain(c, stop)
	}
	same := func(when string) {
		t.Helper()
		for _, v := range []struct {
			c         *client
			view      string
			organizer bool
		}{{org, ViewManage, true}, {org, ViewResults, true}, {pub, ViewResults, false}, {venue, ViewVenue, false}} {
			want := ts.fresh(v.view, v.organizer)
			eventually(t, fmt.Sprintf("%s: %s as it is", when, v.view), func() bool { return v.c.shown(v.view) == want })
		}
	}
	for round := range 3 {
		var wg sync.WaitGroup
		for w := range 4 {
			wg.Go(func() {
				for i := range 10 {
					key := fmt.Sprintf("c%d-%d-%d", round, w, i)
					ts.Do(organizer, &domain.CompetitorCreate{Key: key, Name: "Person " + key})
					ts.Do(organizer, &domain.EntryCreate{Key: key, EventKey: "us", CompetitorKey: key})
					ts.message(key)
				}
			})
		}
		wg.Wait()
		same(fmt.Sprintf("round %d", round+1))
	}
	for _, c := range []*client{org, pub, venue} {
		c.mu.Lock()
		if c.gaps != 0 {
			t.Errorf("%d revisions out of order", c.gaps)
		}
		c.mu.Unlock()
	}
}

// TestChangeDuringAPassIsInTheNext: a pass that has read a view already
// cannot show what is changed while it is still under way, and another
// follows it. An answer waits for the one that shows its change.
func TestChangeDuringAPassIsInTheNext(t *testing.T) {
	ts := newTestServer(t)
	var stick atomic.Bool
	stuck, release := make(chan struct{}), make(chan struct{})
	ts.g.Advance = func(string) (string, domain.Instant, bool) {
		if stick.CompareAndSwap(true, false) {
			close(stuck)
			<-release
		}
		return "", domain.Instant{}, false
	}
	next := &domain.RingNext{}
	next.Ring = ts.ring
	ts.Do(store.Actor{Kind: store.ActorSeat, ID: ts.seats["Head judge"].ID}, next)
	org := ts.organizerClient(ViewManage, ViewRing+":"+ts.ring) // refreshed in this order
	ts.g.settleOffice()
	stick.Store(true)
	ts.g.refreshOrganizers()
	<-stuck // the pass has read the management view
	first := make(chan struct{})
	go func() { ts.g.settleOffice(); close(first) }()
	select {
	case <-first:
		t.Error("an answer did not wait for the pass under way")
	case <-time.After(50 * time.Millisecond):
	}
	ts.Do(organizer, &domain.RingCreate{Key: "ring-9", Name: "Ring 9"})
	settled := make(chan struct{})
	go func() { ts.g.settleOffice(); close(settled) }()
	time.Sleep(50 * time.Millisecond)
	close(release)
	<-first
	<-settled
	conns := ts.connsWhere(func(p peer) bool { return p.organizer })
	if _, last := conns[0].lastSent(ViewManage); !bytes.Contains(last, []byte(`"Ring 9"`)) {
		t.Error("the change is not shown after the pass that follows it")
	}
	org.waitView(ViewManage, func(d json.RawMessage) bool { return bytes.Contains(d, []byte(`"Ring 9"`)) })
}

// TestOfficePassesAreShared: changes that come together share a pass, and
// the rings' views are sent in the order in which they are waited for.
func TestOfficePassesAreShared(t *testing.T) {
	ts := newTestServer(t)
	ts.organizerClient(ViewOps)
	// The only builds from here are one operations view for each pass.
	eventually(t, "the passes of signing in to end", func() bool {
		ts.g.mu.Lock()
		defer ts.g.mu.Unlock()
		return !ts.g.office.running
	})
	before, began := ts.g.builds.Load(), time.Now()
	for range 200 {
		ts.g.refreshOrganizers()
		time.Sleep(time.Millisecond)
	}
	ts.g.settleOffice()
	most := int64(time.Since(began)/officeInterval) + 3 // the first, the hurried one, and one under way
	if n := ts.g.builds.Load() - before; n == 0 || n > most {
		t.Errorf("%d passes for changes within %v, want 1 to %d", n, time.Since(began), most)
	}
}

func TestRingsAreRefreshedInOrder(t *testing.T) {
	ts := newTestServer(t)
	_, displays := ts.openDisplays(1)
	ts.judging()
	ts.message("anything") // refreshes the whole ring
	built := func(view string, pred func(peer) bool) int64 {
		t.Helper()
		c := ts.connsWhere(pred)[0]
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.subs[view].stamp.build
	}
	device := func(label string) string {
		for _, s := range ts.Ring(ts.ring).Seats {
			if s.Label() == label {
				return s.Device
			}
		}
		t.Fatalf("no seat %s", label)
		return ""
	}
	head := built(ViewRing, func(p peer) bool { return p.device == device("Head judge") })
	judge := built(ViewRing, func(p peer) bool { return p.device == device("Judge 1") })
	display := built(ViewDisplay+":"+ts.ring, func(p peer) bool { return p == displays[0].peer() })
	if head >= display || display >= judge {
		t.Errorf("built as %d for the head judge, %d for the display, %d for the judge", head, display, judge)
	}
}

// TestKeptIsBuiltOncePerChange: whoever wants what is kept at the same time
// waits for one build, and it is built again only when the log has grown. A
// build that failed is not kept.
func TestKeptIsBuiltOncePerChange(t *testing.T) {
	ts := newTestServer(t)
	var k kept
	var builds atomic.Int64
	fail := errors.New("not this time")
	if _, err := k.get(ctx, ts.g, store.Requests, func(*sql.Tx) (any, error) { return nil, fail }); !errors.Is(err, fail) {
		t.Fatalf("a failed build: %v", err)
	}
	build := func(*sql.Tx) (any, error) {
		time.Sleep(20 * time.Millisecond)
		return map[string]int64{"build": builds.Add(1)}, nil
	}
	for round := int64(1); round <= 3; round++ {
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() {
				b, err := k.get(ctx, ts.g, store.Requests, build)
				if want := fmt.Sprintf(`{"build":%d}`, round); err != nil || string(b.data) != want {
					t.Errorf("got %s, want %s (%v)", b.data, want, err)
				}
			})
		}
		wg.Wait()
		if n := builds.Load(); n != round {
			t.Fatalf("%d builds after %d changes", n, round)
		}
		ts.message(fmt.Sprint("change ", round))
	}
}

// TestPanicInAPassEndsNothing (16.11): a view that cannot be built is logged,
// and the office's other connections are refreshed.
func TestPanicInAPassEndsNothing(t *testing.T) {
	ts := newTestServer(t)
	var logged atomic.Int64
	ts.g.Logf = func(format string, args ...any) {
		if strings.Contains(format, "panic") {
			logged.Add(1)
		}
	}
	var fault atomic.Bool
	ts.g.Advance = func(string) (string, domain.Instant, bool) {
		if fault.Load() {
			panic("a fault in a view")
		}
		return "", domain.Instant{}, false
	}
	next := &domain.RingNext{}
	next.Ring = ts.ring
	ts.Do(store.Actor{Kind: store.ActorSeat, ID: ts.seats["Head judge"].ID}, next)
	ts.organizerClient(ViewRing + ":" + ts.ring)
	whole := ts.organizerClient(ViewManage)
	fault.Store(true)
	ts.Do(organizer, &domain.RingCreate{Key: "ring-9", Name: "Ring 9"})
	whole.waitView(ViewManage, func(d json.RawMessage) bool { return bytes.Contains(d, []byte(`"Ring 9"`)) })
	eventually(t, "the panic to be logged", func() bool { return logged.Load() > 0 })
}

// TestCloseWithAPass (design §14): closing ends a pass that waits for its
// second and one that is under way, lets a waiting answer go, and leaves
// nothing that reads the store.
func TestCloseWithAPass(t *testing.T) {
	for _, under := range []bool{false, true} {
		ts := newTestServer(t)
		org := ts.organizerClient(ViewManage)
		ts.g.settleOffice()
		var release func()
		if under {
			release = ts.hold(store.Office, 1)
		}
		ts.message("one")
		ts.message("two") // a pass is waiting, or stuck in its read
		settled := make(chan struct{})
		if under {
			org.send(Inbound{Type: MsgCommand, ID: "waits", Kind: "ring.create", Payload: json.RawMessage(`{"key":"r9","name":"Ring 9"}`)})
			go func() { ts.g.settleOffice(); close(settled) }()
			time.Sleep(100 * time.Millisecond)
		} else {
			close(settled)
		}
		began := time.Now()
		closed := make(chan struct{})
		go func() { ts.g.Close(); close(closed) }()
		select {
		case <-settled:
		case <-time.After(officePatience / 2):
			t.Error("an answer still waits for a server that closes")
		}
		if release != nil {
			release() // a read in progress is waited for
		}
		<-closed
		if took := time.Since(began); took > officeInterval/2 && !raceBuild {
			t.Errorf("pass under way %v: closed after %v", under, took)
		}
		ts.g.refreshAll()
		ts.g.mu.Lock()
		if ts.g.office.running || ts.g.office.next != nil {
			t.Error("a pass was started on a closed server")
		}
		ts.g.mu.Unlock()
	}
}
