package gateway

import (
	"encoding/json"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/store"
)

// Soak (task 50; design §13). TestOvernightIdle sets a venue up, pauses it and
// lets it idle for 16 hours with sleeping clients and an access point restart,
// then resumes it (22.3, 22.5–22.7, 19.10–19.12). It runs in compressed time:
// the health monitor's clock is advanced between heartbeat waves. The helpers
// below are TestCapacityDay's too (capacity_test.go).

type fakeNow struct {
	mu sync.Mutex
	t  time.Time
}

func (f *fakeNow) now() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.t }
func (f *fakeNow) advance(d time.Duration) {
	f.mu.Lock()
	f.t = f.t.Add(d)
	f.mu.Unlock()
}

// tryHeartbeat is heartbeat for goroutines: it reports failure instead of
// ending the test.
func (c *client) tryHeartbeat(f health.Figures) error {
	sent := c.mono()
	b, _ := json.Marshal(Inbound{Type: MsgHeartbeat, T: int64(sent), Figures: &f})
	if err := c.ws.Write(ctx, websocket.MessageText, b); err != nil {
		return err
	}
	timeout := time.After(patience(10 * time.Second))
	for {
		select {
		case m, ok := <-c.in:
			if !ok {
				return fmt.Errorf("connection closed")
			}
			if m.Type == MsgClock {
				return nil
			}
		case <-timeout:
			return fmt.Errorf("no clock answer")
		}
	}
}

// wave sends one heartbeat from every client, concurrently.
func wave(t *testing.T, clients []*client) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make(chan error, len(clients))
	for _, c := range clients {
		wg.Add(1)
		go func(c *client) {
			defer wg.Done()
			if err := c.tryHeartbeat(health.Figures{AppVersion: "test", Visible: true}); err != nil {
				errs <- err
			}
		}(c)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("heartbeat: %v", err)
	}
}

// settle waits until the monitor has recorded every client's heartbeat at
// the virtual time: the gateway answers a heartbeat before it measures the
// round trip and records the figures (handleHeartbeat), so a wave's
// answers can arrive before the monitor has seen the wave.
func (v *venue) settle(clients []*client, at time.Time) {
	v.t.Helper()
	deadline := time.Now().Add(patience(15 * time.Second))
	for _, c := range clients {
		for v.ts.mon.Status(c.identity.ID).LastSeen.Before(at) {
			if time.Now().After(deadline) {
				v.t.Fatalf("heartbeat of %s not recorded", c.identity.ID)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
}

func heap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func TestOvernightIdle(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	v := newVenue(t, 2, 5)
	ts := v.ts
	v.event(v.rings[1], "beg", "Beginner", uswuRef, "", false, 3, nil)
	token := ts.organizerToken()
	org := &httpClient{t: t, base: ts.http.URL, token: token}
	ts.g.Checks = health.DefaultServerChecks{Location: ts.Store.Location(), Address: ts.http.URL}
	var all []*client
	for _, r := range v.rings {
		v.connect(r)
		all = append(all, r.hj, r.tk)
		all = append(all, r.judges...)
	}
	stop := make(chan struct{})
	for _, r := range v.rings {
		drain(r.display, stop)
	}
	// The evening: everything seated and good; the readiness check passes
	// for every seat (19.11).
	ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
	var rep health.Report
	org.getJSON("/api/ops/readiness", &rep)
	for _, it := range rep.Items {
		if it.Ring != "" && it.Verdict != health.Pass {
			t.Errorf("evening readiness %+v", it)
		}
	}
	clock := &fakeNow{t: time.Now()}
	ts.mon.SetClock(clock.now)
	alertsBefore := len(ts.mon.Alerts())
	bytesBefore := v.storeBytes()
	heapBefore := heap()
	// Pause (19.10) and leave. Half the tablets sleep — their connections
	// drop — and the rest stay connected but silent, as a frozen page is.
	ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusPaused})
	for i, c := range all {
		if i%2 == 0 {
			c.close()
		}
	}
	close(stop)
	for _, r := range v.rings {
		r.display.close()
	}
	for h := 0; h < 16; h++ {
		for m := 0; m < 6; m++ {
			clock.advance(10 * time.Minute)
			ts.g.Tick()
		}
		if h == 7 {
			// The access point restarts: every remaining connection drops.
			for i, c := range all {
				if i%2 == 1 {
					c.close()
				}
			}
		}
	}
	if n := len(ts.mon.Alerts()); n != alertsBefore {
		t.Errorf("%d alerts raised while paused: %+v", n-alertsBefore, ts.mon.Alerts())
	}
	// The morning: each device wakes, reconnects with its identity, gets a
	// clock and a snapshot, and is ready — no reload, no rejoin (22.6).
	for _, r := range v.rings {
		for i := range r.judges {
			t0 := time.Now()
			n := dial(t, ts)
			n.identity = r.judges[i].identity
			w := n.hello("")
			if w.Seat == "" {
				t.Fatalf("a judge lost its seat overnight (22.5): %+v", w)
			}
			n.heartbeat(health.Figures{AppVersion: "test", Visible: true})
			n.subscribe(ViewRing)
			if d := time.Since(t0); d > patience(5*time.Second) {
				t.Errorf("ready after %s", d)
			}
			r.judges[i] = n
		}
		r.hj = v.reconnect(r.hj)
		r.hj.subscribe(ViewRing)
		r.tk = v.reconnect(r.tk)
		v.openDisplay(r)
	}
	// The organizer's session did not expire either (22.5).
	if code, _ := org.do("GET", "/api/session", ""); code != 200 {
		t.Errorf("organizer session expired: %d", code)
	}
	// Resume: the readiness check reflects the morning — every seat held,
	// connected and good, and every ring's display open (19.11, 19.12).
	ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
	var awake []*client
	for _, r := range v.rings {
		awake = append(awake, r.hj, r.tk)
		awake = append(awake, r.judges...)
	}
	v.settle(awake, clock.now())
	ts.g.Tick()
	org.getJSON("/api/ops/readiness", &rep)
	for _, it := range rep.Items {
		if it.Ring != "" && it.Verdict != health.Pass {
			t.Errorf("morning readiness %+v", it)
		}
	}
	// Nothing grew: two status entries in the log, a bounded history, a
	// heap no larger than the evening's (22.4).
	if grew := v.storeBytes() - bytesBefore; grew > 1<<20 {
		t.Errorf("store grew by %d bytes while idle", grew)
	}
	if rows := v.healthRows(); rows > len(all)*120 {
		t.Errorf("%d health samples after an idle night", rows)
	}
	if after := heap(); after > heapBefore+32<<20 {
		t.Errorf("heap grew from %d to %d MB while idle", heapBefore>>20, after>>20)
	}
	// And the day starts: a routine on each ring.
	for _, r := range v.rings {
		entry := v.next(r)
		v.runUSWU(r, entry, 0)
	}
	_ = store.ActorSeat
}
