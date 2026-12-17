package gateway

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/loadtest"
	"tpz/internal/store"
)

// Capacity and soak (task 50; design §13). TestCapacityDay runs a venue at
// the targets of 22.1 — 8 rings, 120 connected devices, 500 competitors,
// 2,000 entries — through a simulated day with heartbeats from every
// device, measuring input and publication latency (22.2) and the growth of
// the log, the health history and memory (22.4). TestOvernightIdle sets a
// venue up, pauses it and lets it idle for 16 hours with sleeping clients
// and an access point restart, then resumes it (22.3, 22.5–22.7, 19.10–19.12).
//
// Both run in compressed time: the health monitor's clock is advanced
// between heartbeat waves. TestCapacityDay is a load test and runs only when
// TPZ_LOAD asks for it (package loadtest): 1 samples the day (a few routines
// per ring, a heartbeat wave every three minutes), full judges every entry
// with a wave every ten seconds.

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

func p95(ds []time.Duration) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	return ds[(len(ds)*95+99)/100-1]
}

func TestCapacityDay(t *testing.T) {
	full := loadtest.Only(t)
	const rings, judges, competitors, eventsPerRing, entriesPerEvent = 8, 10, 500, 5, 50
	setupStart := time.Now()
	v := newVenue(t, rings, judges)
	ts := v.ts
	// A routine takes a second here, not minutes, so a result's time on the
	// display is as much shorter: at 20 s they would pile up all day.
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingDisplayResultSeconds: 0.2}})
	// 500 competitors in 2,000 entries: five USWU events of fifty per ring,
	// each competitor entered in four events (22.1).
	var comps []string
	for i := 0; i < competitors; i++ {
		c := &domain.CompetitorCreate{Key: fmt.Sprint("s", i), Name: fmt.Sprintf("Athlete %03d", i), Bib: fmt.Sprint(1000 + i)}
		ts.Do(organizer, c)
		comps = append(comps, c.ID)
	}
	n := 0
	for ri, r := range v.rings {
		for e := 0; e < eventsPerRing; e++ {
			key := fmt.Sprintf("r%d-e%d", ri+1, e+1)
			ev := &domain.EventCreate{Key: key, Name: fmt.Sprintf("Ring %d event %d", ri+1, e+1), Ring: r.id, Ruleset: uswuRef}
			ts.Do(organizer, ev)
			r.events = append(r.events, ev.ID)
			for k := 0; k < entriesPerEvent; k++ {
				comp := comps[n%competitors]
				en := &domain.EntryCreate{Key: fmt.Sprintf("%s/%d", key, n), Event: ev.ID, Competitor: comp}
				ts.Do(organizer, en)
				r.entries[ev.ID] = append(r.entries[ev.ID], en.ID)
				n++
			}
		}
	}
	entries := 0
	ts.Store.Read(ctx, func(tx *sql.Tx) error {
		for _, r := range v.rings {
			for _, ev := range r.events {
				list, _ := domain.ListEntries(tx, ev)
				entries += len(list)
			}
		}
		return nil
	})
	if entries < 2000 {
		t.Fatalf("%d entries", entries)
	}
	t.Logf("setup: %d entries in %s", entries, time.Since(setupStart).Round(time.Millisecond))
	// 120 devices: 12 per ring in seats, a display per ring, 16 standby.
	connectStart := time.Now()
	var all []*client
	for _, r := range v.rings {
		v.connect(r)
		all = append(all, r.hj, r.tk)
		all = append(all, r.judges...)
	}
	stop := make(chan struct{})
	defer close(stop)
	for _, r := range v.rings {
		drain(r.display, stop)
	}
	var standby []*client
	for i := 0; i < 16; i++ {
		c := dial(t, ts)
		c.hello(fmt.Sprint("standby ", i))
		if ans := c.command("device.standby", "", domain.DeviceStandby{Ring: v.rings[i%rings].id}); !ans.Accepted {
			t.Fatalf("standby %+v", ans)
		}
		c.heartbeat(health.Figures{AppVersion: "test", Visible: true})
		standby = append(standby, c)
		all = append(all, c)
	}
	if ts.g.Connections() < 120 {
		t.Fatalf("%d connections", ts.g.Connections())
	}
	t.Logf("connected %d devices in %s", ts.g.Connections(), time.Since(connectStart).Round(time.Millisecond))
	// Displays drain on their own; waitDisplayed needs the channel, so the
	// latency measurement uses one ring's display without a drain.
	clock := &fakeNow{t: time.Now()}
	ts.mon.SetClock(clock.now)
	seqBefore, _ := ts.Store.LastSeq(ctx)
	bytesBefore := v.storeBytes()
	heapBefore := heap()

	// The day: 14 hours in waves; routines spread over the first hours.
	hours := 14
	step := 3 * time.Minute
	perRing := 6
	if full {
		step = 10 * time.Second
		perRing = eventsPerRing * entriesPerEvent
	}
	var inputLat, publishLat []time.Duration
	routines := 0
	queue := make([][]string, rings)
	for ri, r := range v.rings {
		for _, ev := range r.events {
			queue[ri] = append(queue[ri], r.entries[ev]...)
		}
	}
	// The measured ring keeps its display undrained for the publish timing.
	measured := v.rings[0]
	measured.display.close()
	measured.display = dial(t, ts)
	measured.display.send(Inbound{Type: MsgHello, Display: measured.id})
	measured.display.expect(MsgWelcome)
	measured.display.subscribe(ViewDisplay + ":" + measured.id)
	start := time.Now()
	wavesPerHour := int(time.Hour / step)
	done := 0
	for h := 0; h < hours; h++ {
		for w := 0; w < wavesPerHour; w++ {
			clock.advance(step)
			wave(t, all)
			v.settle(all, clock.now())
			ts.g.Tick()
			// A routine per ring per wave while entries remain to run.
			if done < perRing {
				for ri, r := range v.rings {
					if len(queue[ri]) == 0 {
						continue
					}
					entry := v.next(r)
					queue[ri] = queue[ri][1:]
					if ans := r.tk.command("timer.start", entry, domain.TimerStart{Entry: entry, At: r.tk.now()}); !ans.Accepted {
						t.Fatalf("start %+v", ans)
					}
					measuredInput := false
					for i, j := range r.judges {
						if rv := ringViewOf(j); rv.Panel == nil || rv.Panel.Input != "score" {
							continue // the layout leaves the seat standing by
						}
						t0 := time.Now()
						if ans := j.command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: fmt.Sprintf("%d.%02d", 7+(done+i)%3, (i*13+done*7)%100)}); !ans.Accepted {
							t.Fatalf("score %+v", ans)
						}
						if !measuredInput {
							v.waitScores(r, entry, 1)
							inputLat = append(inputLat, time.Since(t0))
							measuredInput = true
						}
					}
					if ans := r.tk.command("timer.stop", entry, domain.TimerStop{Entry: entry, At: r.tk.now()}); !ans.Accepted {
						t.Fatalf("stop %+v", ans)
					}
					t0 := time.Now()
					v.publish(r, entry)
					if r == measured {
						v.waitDisplayed(r, entry)
						publishLat = append(publishLat, time.Since(t0))
					}
					routines++
				}
				done++
			}
		}
	}
	elapsed := time.Since(start)
	seqAfter, _ := ts.Store.LastSeq(ctx)
	bytesAfter := v.storeBytes()
	heapAfter := heap()
	rows := v.healthRows()
	t.Logf("%d routines, %d log entries, %s wall time; input p95 %s (n=%d), publish-to-display p95 %s (n=%d)", routines, seqAfter-seqBefore, elapsed.Round(time.Millisecond), p95(inputLat), len(inputLat), p95(publishLat), len(publishLat))
	t.Logf("store %d -> %d bytes (%d per entry); health samples %d; heap %d -> %d MB", bytesBefore, bytesAfter, (bytesAfter-bytesBefore)/(seqAfter-seqBefore), rows, heapBefore>>20, heapAfter>>20)
	// 22.2: an accepted input on the head judge's device within 500 ms, a
	// published result on the display within 1 s, for 95% of cases. These
	// are limits for the program as it ships: under the race detector the
	// figures are logged above and not held to them.
	if p := p95(inputLat); p > 500*time.Millisecond && !raceBuild {
		t.Errorf("input latency p95 %s", p)
	}
	if p := p95(publishLat); p > time.Second && !raceBuild {
		t.Errorf("publish latency p95 %s", p)
	}
	// 22.4: bounded growth. The log grows only with commands; the health
	// history is compacted to a sample a minute past the last hour, once an
	// hour, so up to two hours are there in full; memory does not follow the
	// number of heartbeats.
	if perEntry := (bytesAfter - bytesBefore) / (seqAfter - seqBefore); perEntry > 8<<10 {
		t.Errorf("%d bytes per log entry", perEntry)
	}
	devices := len(all)
	if limit := devices * (int(2*time.Hour/step) + hours*60 + 50); rows > limit {
		t.Errorf("%d health samples kept, limit %d", rows, limit)
	}
	if heapAfter > heapBefore+128<<20 {
		t.Errorf("heap grew from %d to %d MB", heapBefore>>20, heapAfter>>20)
	}
	// 19.4: no false alert from a healthy device over the day; every seated
	// device rates good at the end.
	for _, a := range ts.mon.Alerts() {
		if a.Device != "" {
			t.Errorf("alert for a healthy device: %+v", a)
		}
	}
	for _, c := range all {
		if st := ts.mon.Status(c.identity.ID); st.Rating != health.Good {
			t.Errorf("%s rated %s: %v", st.Label, st.Rating, st.Signals)
		}
	}
	if err := ts.Store.Verify(ctx); err != nil {
		t.Error(err)
	}
	_ = standby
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
