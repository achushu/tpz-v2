package gateway

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/loadtest"
	"tpz/internal/store"
)

// The venue of 22.1: 8 rings of five USWU events of fifty entries, 500
// competitors with four entries each, and 120 devices.
const (
	dayRings       = 8
	dayJudges      = 10 // seats a ring; a USWU event takes scores from the first five
	dayScoring     = 5
	dayEvents      = 5
	dayEntries     = 50
	dayRoutines    = dayEvents * dayEntries // a ring
	dayCompetitors = 500
	dayStandby     = 16
	dayMeasured    = 15 // routines a ring at the end of the first event and of the last

	// dayPause is the mean pause before what a ring does next. With eight in a
	// routine, one takes about five seconds: some twenty times as fast as at a
	// venue, so that the rings meet as they do there and more often, without a
	// queue that no venue would have.
	dayPause = 600 * time.Millisecond
)

// venueDay is a venue on the day of the competition.
type venueDay struct {
	*venue
	t       *testing.T
	devices []*client // every device that sends heartbeats
	standby []*client
	office  []*client // the organizer and the venue-wide display, which only listen
	token   string
	clock   *fakeNow // the health monitor's
	stop    chan struct{}
	run     int // routines run so far in every ring

	mu      sync.Mutex
	input   [dayRoutines][]time.Duration // a score sent until the head judge has it, by routine
	publish [dayRoutines][]time.Duration // a result published until the display has it
}

// TestCapacityDay (task 50; design §13) runs a venue at the targets of 22.1
// through a day of 14 hours, its eight rings judging at once, and measures
// input and publication latency (22.2) and the growth of the log, the health
// history and memory (22.4). It is a load test (package loadtest), in
// compressed time: the health monitor's clock is advanced between waves of
// heartbeats.
//
// With TPZ_LOAD=1 only the end of the first event and the end of the last
// are judged by the devices; the routines between are written to the store
// while the devices are away, as over a break, so the last ones meet the
// venue as a whole day leaves it. The devices send a heartbeat every ten
// seconds while they judge and for the last three hours, and one a minute
// between, which is what the history keeps of those hours in any case.
// TPZ_LOAD=full has every routine judged by the devices and a wave every ten
// seconds all day, for what only hours of it would show.
func TestCapacityDay(t *testing.T) {
	full := loadtest.Only(t)
	began := time.Now()
	since := func(what string) {
		t.Logf("%s in %s", what, time.Since(began).Round(100*time.Millisecond))
		began = time.Now()
	}
	d := newVenueDay(t)
	ts := d.ts
	since("set up")
	seqBefore, _ := ts.Store.LastSeq(ctx)
	bytesBefore := d.storeBytes()

	const first = dayEntries - dayMeasured // routines before the ones measured in an event
	if !full {
		d.write(first)
		since("start of the first event written")
	}
	d.connect()
	since(fmt.Sprintf("%d devices connected", len(d.devices)+dayRings))
	heapBefore := heap()
	if full {
		d.hours(14, 10*time.Second, dayRoutines)
	} else {
		d.hours(1, 10*time.Second, dayMeasured)
		since("first event finished")
		d.leave()
		d.write(dayRoutines - dayMeasured - d.run)
		since("routines up to the last event's end written")
		d.comeBack()
		since("devices back")
		d.hours(10, time.Minute, 0)
		d.hours(3, 10*time.Second, dayMeasured)
	}
	since("rest of the day")
	if d.run != dayRoutines {
		t.Fatalf("%d routines a ring, want %d", d.run, dayRoutines)
	}

	d.checkJudged()

	seqAfter, _ := ts.Store.LastSeq(ctx)
	bytesAfter := d.storeBytes()
	heapAfter := heap()
	rows := d.healthRows()
	t.Logf("%d log entries; store %d -> %d bytes (%d per entry); health samples %d; heap %d -> %d MB", seqAfter-seqBefore,
		bytesBefore, bytesAfter, (bytesAfter-bytesBefore)/(seqAfter-seqBefore), rows, heapBefore>>20, heapAfter>>20)

	// 22.2: an accepted input on the head judge's device within 500 ms, a
	// published result on the display within 1 s, for 95% of cases. 22.3: no
	// degrading over the day: the end of the last event is no slower than the
	// end of the first, whose standings are as long. These are limits for the
	// program as it ships: under the race detector the figures are logged and
	// not held to them.
	for _, m := range []struct {
		what  string
		by    [][]time.Duration
		limit time.Duration
	}{
		{"input to head judge", d.input[:], 500 * time.Millisecond},
		{"publish to display", d.publish[:], time.Second},
	} {
		all := slices.Concat(m.by...)
		morning := slices.Concat(m.by[first:dayEntries]...)
		evening := slices.Concat(m.by[dayRoutines-dayMeasured:]...)
		t.Logf("%s: p95 %s of %d; median %s at the first event's end, %s at the last's", m.what,
			percentile(all, 95), len(all), percentile(morning, 50), percentile(evening, 50))
		if raceBuild {
			continue
		}
		if p := percentile(all, 95); p > m.limit {
			t.Errorf("%s: p95 %s, limit %s", m.what, p, m.limit)
		}
		if a, b := percentile(morning, 50), percentile(evening, 50); b > a*3/2 {
			t.Errorf("%s: slower over the day, %s at the first event's end and %s at the last's", m.what, a, b)
		}
	}

	// 22.4: bounded growth. The log grows only with commands; the health
	// history is thinned to a sample a minute past the last hour, a part with
	// each tick, so one hour is there in full; memory does not follow the
	// number of heartbeats.
	if perEntry := (bytesAfter - bytesBefore) / (seqAfter - seqBefore); perEntry > 8<<10 {
		t.Errorf("%d bytes per log entry", perEntry)
	}
	if limit := len(d.devices) * (360 + 14*60 + 50); rows > limit {
		t.Errorf("%d health samples kept, limit %d", rows, limit)
	}
	if heapAfter > heapBefore+128<<20 {
		t.Errorf("heap grew from %d to %d MB", heapBefore>>20, heapAfter>>20)
	}
	// 19.4: no false alert from a healthy device over the day; every device
	// rates good at the end.
	for _, a := range ts.mon.Alerts() {
		if a.Device != "" {
			t.Errorf("alert for a healthy device: %+v", a)
		}
	}
	for _, c := range d.devices {
		if st := ts.mon.Status(c.identity.ID); st.Rating != health.Good {
			t.Errorf("%s rated %s: %v", st.Label, st.Rating, st.Signals)
		}
	}
	if err := ts.Store.Verify(ctx); err != nil {
		t.Error(err)
	}
}

// newVenueDay sets the competition up, with no device connected yet.
func newVenueDay(t *testing.T) *venueDay {
	t.Helper()
	d := &venueDay{venue: newVenue(t, dayRings, dayJudges), t: t}
	ts := d.ts
	// A routine takes a second here, not minutes, so a result's time on the
	// display is as much shorter: at 20 s they would pile up all day.
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingDisplayResultSeconds: 0.05}})
	var comps []string
	for i := range dayCompetitors {
		c := &domain.CompetitorCreate{Key: fmt.Sprint("s", i), Name: fmt.Sprintf("Athlete %03d", i), Bib: fmt.Sprint(1000 + i)}
		ts.Do(organizer, c)
		comps = append(comps, c.ID)
	}
	n := 0
	for ri, r := range d.rings {
		for e := range dayEvents {
			key := fmt.Sprintf("r%d-e%d", ri+1, e+1)
			ev := &domain.EventCreate{Key: key, Name: fmt.Sprintf("Ring %d event %d", ri+1, e+1), Ring: r.id, Ruleset: uswuRef}
			ts.Do(organizer, ev)
			r.events = append(r.events, ev.ID)
			for range dayEntries {
				en := &domain.EntryCreate{Key: fmt.Sprintf("%s/%d", key, n), Event: ev.ID, Competitor: comps[n%dayCompetitors]}
				ts.Do(organizer, en)
				r.entries[ev.ID] = append(r.entries[ev.ID], en.ID)
				n++
			}
		}
	}
	if n < 2000 {
		t.Fatalf("%d entries", n)
	}
	// Ring 1 begins with the testServer's small event; with it over, every
	// ring has the same day before it.
	for i := range ts.entries {
		d.writeRoutine(d.rings[0], i)
	}
	d.token = ts.organizerToken()
	return d
}

// connect brings every device to its place: 12 to a ring in seats, a display
// to a ring, the standby tablets, and the organizer's laptop and the
// venue-wide display.
func (d *venueDay) connect() {
	d.t.Helper()
	for _, r := range d.rings {
		d.venue.connect(r)
	}
	for i := range dayStandby {
		c := dial(d.t, d.ts)
		c.hello(fmt.Sprint("standby ", i))
		if ans := c.command("device.standby", "", domain.DeviceStandby{Ring: d.rings[i%dayRings].id}); !ans.Accepted {
			d.t.Fatalf("standby %+v", ans)
		}
		c.heartbeat(health.Figures{AppVersion: "test", Visible: true})
		d.standby = append(d.standby, c)
	}
	d.clock = &fakeNow{t: time.Now()}
	d.ts.mon.SetClock(d.clock.now)
	d.present()
}

// present opens the office's connections, has the judges follow their earlier
// results as their devices do (7.12), and lists the devices that are there.
func (d *venueDay) present() {
	d.t.Helper()
	d.stop = make(chan struct{})
	org := dial(d.t, d.ts)
	org.helloSession(d.token)
	org.subscribe(ViewOps, ViewManage, ViewResults) // as the application does
	board := dial(d.t, d.ts)
	board.send(Inbound{Type: MsgHello, Display: "venue"})
	board.expect(MsgWelcome)
	board.subscribe(ViewVenue)
	d.office = []*client{org, board}
	for _, c := range d.office {
		drain(c, d.stop)
	}
	d.devices = slices.Clone(d.standby)
	for _, r := range d.rings {
		d.devices = append(d.devices, r.hj, r.tk)
		d.devices = append(d.devices, r.judges...)
		for _, j := range r.judges {
			j.subscribe(ViewJudged)
		}
	}
	if n := len(d.devices) + dayRings; n < 120 {
		d.t.Fatalf("%d devices", n)
	}
}

// checkJudged checks that the judges' earlier results were part of the day: at
// its end each scoring judge has the whole of the last event, and the others,
// who stand by, nothing.
func (d *venueDay) checkJudged() {
	d.t.Helper()
	for _, r := range d.rings {
		for i, j := range r.judges {
			var v domain.JudgedView
			j.view(ViewJudged, &v)
			got, want := 0, 0
			for _, e := range v.Events {
				got += len(e.Results)
			}
			if i < dayScoring {
				want = dayEntries
			}
			if got != want {
				d.t.Errorf("%s judge %d has %d earlier results at the end of the day, want %d", r.key, i+1, got, want)
			}
		}
	}
}

// leave pauses the competition and has every device drop its connection, as
// over a break.
func (d *venueDay) leave() {
	d.t.Helper()
	d.ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusPaused}) // no alert for what is away (19.10)
	close(d.stop)
	for _, c := range slices.Concat(d.devices, d.office) {
		c.close()
	}
	for _, r := range d.rings {
		r.display.close()
	}
	eventually(d.t, "every device to be gone", func() bool { return d.ts.g.Connections() == 0 })
}

// comeBack reconnects every device with the identity it holds, and
// the competition goes on.
func (d *venueDay) comeBack() {
	d.t.Helper()
	for _, r := range d.rings {
		d.reconnectRing(r)
	}
	for i, c := range d.standby {
		d.standby[i] = d.reconnect(c)
	}
	d.ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
	d.present()
}

// hours lets time pass with a wave of heartbeats every step, and has every
// ring judge a number of routines spread evenly over it, the rings at once.
func (d *venueDay) hours(n int, step time.Duration, routines int) {
	d.t.Helper()
	waves := n * int(time.Hour/step)
	for w := range waves {
		d.clock.advance(step)
		wave(d.t, d.devices)
		d.settle(d.devices, d.clock.now())
		d.ts.g.Tick()
		if (w+1)*routines/waves == w*routines/waves {
			continue
		}
		var wg sync.WaitGroup
		for _, r := range d.rings {
			wg.Go(func() { d.judge(r, d.run) })
		}
		wg.Wait()
		if d.t.Failed() {
			// A ring's goroutine can end only itself.
			d.t.Fatalf("routine %d of the day was not finished in every ring; with no answer or view in time, the server did not keep up", d.run+1)
		}
		d.run++
	}
}

// judge runs a ring's next routine from its devices, measuring.
func (d *venueDay) judge(r *vring, n int) {
	pause := func() { time.Sleep(rand.N(2 * dayPause)) }
	pause()
	entry := d.next(r)
	if ans := r.tk.command("timer.start", entry, domain.TimerStart{Entry: entry, At: r.tk.now()}); !ans.Accepted {
		d.t.Fatalf("%s start: %+v", r.key, ans)
	}
	var input []time.Duration
	for i, j := range r.judges {
		if rv := ringViewOf(j); rv.Panel == nil || rv.Panel.Input != "score" {
			continue // the layout leaves the seat standing by
		}
		pause()
		sent := time.Now()
		if ans := j.command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: dayScore(n, i)}); !ans.Accepted {
			d.t.Fatalf("%s judge %d score: %+v", r.key, i+1, ans)
		}
		d.waitScores(r, entry, len(input)+1)
		input = append(input, time.Since(sent))
	}
	if len(input) != dayScoring {
		d.t.Fatalf("%s: %d judges scored, want %d", r.key, len(input), dayScoring)
	}
	pause()
	if ans := r.tk.command("timer.stop", entry, domain.TimerStop{Entry: entry, At: r.tk.now()}); !ans.Accepted {
		d.t.Fatalf("%s stop: %+v", r.key, ans)
	}
	pause()
	sent := time.Now()
	d.venue.publish(r, entry)
	d.waitDisplayed(r, entry)
	took := time.Since(sent)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.input[n] = append(d.input[n], input...)
	d.publish[n] = append(d.publish[n], took)
}

// write has every ring run routines with no device there: the same commands
// by the same seats, issued straight to the model.
func (d *venueDay) write(routines int) {
	d.t.Helper()
	for range routines {
		for _, r := range d.rings {
			d.writeRoutine(r, d.run)
		}
		d.run++
	}
}

func (d *venueDay) writeRoutine(r *vring, n int) {
	d.t.Helper()
	ts := d.ts
	seat := func(label string) store.Actor { return store.Actor{Kind: store.ActorSeat, ID: r.seats[label].ID} }
	at := func() domain.Instant {
		now := ts.Store.Now()
		return domain.Instant{Run: now.Run, Mono: now.Mono, Wall: now.Wall}
	}
	head, timekeeper := seat("Head judge"), seat("Timekeeper")
	next := &domain.RingNext{}
	next.Ring, next.Expect, next.Confirm = r.id, d.current(r), domain.Confirmed
	ts.Do(head, next)
	entry := d.current(r)
	ts.Do(timekeeper, &domain.TimerStart{Entry: entry, At: at()})
	for i := range dayScoring {
		ts.Do(seat(fmt.Sprint("Judge ", i+1)), &domain.ScoreSubmit{Entry: entry, Value: dayScore(n, i)})
	}
	ts.Do(timekeeper, &domain.TimerStop{Entry: entry, At: at()})
	_, err := ts.Model.Do(ctx, ts.Store, ts.Request(head), &domain.Publish{Entry: entry, At: at()})
	rej, _ := domain.IsRejection(err)
	if rej == nil || rej.Code != domain.CodeConfirmation {
		d.t.Fatalf("%s publish %s: %v", r.key, entry, err)
	}
	ts.Do(head, &domain.Publish{Entry: entry, Result: rej.Details.(*domain.Confirmation).Result, Confirm: domain.Confirmed, At: at()})
}

// dayScore is judge i's score of a ring's routine n.
func dayScore(n, i int) string { return fmt.Sprintf("%d.%02d", 7+(n+i)%3, (i*13+n*7)%100) }

// percentile is the value p per cent of the durations are within.
func percentile(ds []time.Duration, p int) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	ds = slices.Sorted(slices.Values(ds))
	return ds[(len(ds)*p+99)/100-1]
}
