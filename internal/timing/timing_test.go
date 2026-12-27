package timing

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/domain/domaintest"
	"tpz/internal/store"
)

var ctx = context.Background()

var organizer = domaintest.Organizer

// fakeClock stamps the log with a time the test advances.
type fakeClock struct{ start, now time.Time }

func (c *fakeClock) Now() store.Stamp {
	return store.Stamp{Run: "t", Mono: c.now.Sub(c.start), Wall: c.now}
}

type fixture struct {
	*domaintest.World
	t     *testing.T
	clock *fakeClock
	ring  string
	head  store.Actor
	judge []store.Actor
	ids   map[string]string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	start := time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC)
	f := &fixture{t: t, clock: &fakeClock{start: start, now: start}, ids: map[string]string{}}
	f.World = domaintest.New(t, f.clock)
	f.Do(organizer, &domain.CompetitionCreate{Name: "Timing"})
	f.Do(organizer, &domain.LabelsSet{Category: domain.CategoryExperience, Values: []string{"Beginner", "Advanced"}})
	ring := &domain.RingCreate{Key: "ring-1", Name: "Ring 1"}
	f.Do(organizer, ring)
	f.ring = ring.ID
	f.Do(organizer, &domain.RingSeats{Ring: f.ring, Judges: 5, Timekeeper: false})
	uswu := domain.RulesetRef{ID: "uswu-ten-point", Version: 2}
	pairing := true
	for _, ev := range []struct{ key, name, exp string }{{"a", "Event A", "Beginner"}, {"b", "Event B", "Advanced"}, {"c", "Event C", "Beginner"}} {
		e := &domain.EventCreate{Key: ev.key, Name: ev.name, Ring: f.ring, Ruleset: uswu, Labels: map[string]string{domain.CategoryExperience: ev.exp}, PairingAllowed: &pairing}
		f.Do(organizer, e)
		f.ids["event "+ev.key] = e.ID
		for i := 1; i <= 3; i++ {
			c := &domain.CompetitorCreate{Key: fmt.Sprintf("%s%d", ev.key, i), Name: fmt.Sprintf("Competitor %s%d", strings.ToUpper(ev.key), i), Experience: ev.exp}
			f.Do(organizer, c)
			en := &domain.EntryCreate{Key: ev.key + "/" + c.Key, Event: e.ID, Competitor: c.ID}
			f.Do(organizer, en)
			f.ids[c.Key] = en.ID
		}
	}
	seats := f.Ring(f.ring)
	f.head, f.judge = seats.Head, seats.Judges
	return f
}

func (f *fixture) advance(d time.Duration) { f.clock.now = f.clock.now.Add(d) }

func (f *fixture) next() {
	var cur *domain.Cursor
	f.Store.Read(ctx, func(tx *sql.Tx) error { cur, _ = domain.GetCursor(tx, f.ring); return nil })
	n := &domain.RingNext{}
	n.Ring, n.Expect, n.Confirm = f.ring, cur.EntryID, domain.Confirmed
	f.Do(f.head, n)
}

// publish scores and publishes the current routine(s); with a timer, the
// routine is timed for the duration.
func (f *fixture) publish(entries []string, timed time.Duration) {
	f.t.Helper()
	if timed > 0 {
		st := f.clock.Now()
		at := domain.Instant{Run: st.Run, Mono: st.Mono, Wall: st.Wall}
		f.Do(f.head, &domain.TimerStart{Entry: entries[0], At: at})
		f.advance(timed)
		for _, e := range entries {
			st = f.clock.Now()
			f.Do(f.head, &domain.TimerStop{Entry: e, At: domain.Instant{Run: st.Run, Mono: st.Mono, Wall: st.Wall}})
		}
	}
	for _, e := range entries {
		for i := 0; i < 4; i++ {
			f.Do(f.judge[i], &domain.ScoreSubmit{Entry: e, Value: fmt.Sprintf("8.%d", i)})
		}
	}
	var results []string
	f.Store.Read(ctx, func(tx *sql.Tx) error {
		for _, e := range entries {
			c, _ := f.Model.Calculate(tx, e)
			results = append(results, c.Final())
		}
		return nil
	})
	p := &domain.Publish{Entry: entries[0], Result: results[0], Confirm: domain.Confirmed}
	if len(entries) > 1 {
		p.Both = &domain.PublishPartner{Entry: entries[1], Result: results[1]}
	}
	f.Do(f.head, p)
}

func (f *fixture) page() *Page {
	f.t.Helper()
	p, err := Build(ctx, f.Store, f.clock.now)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func TestMeasurementsEstimatesAndStatistics(t *testing.T) {
	f := newFixture(t)
	// Event A: three routines; a pause between the second and the third.
	f.next()
	f.publish([]string{f.ids["a1"]}, 70*time.Second)
	f.next()
	f.advance(50 * time.Second) // 120 s after a1
	f.publish([]string{f.ids["a2"]}, 70*time.Second)
	f.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
	f.advance(30 * time.Second)
	f.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusPaused})
	f.advance(10 * time.Minute)
	f.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
	f.next()
	f.advance(60 * time.Second)
	f.publish([]string{f.ids["a3"]}, 0)
	// Event B: its first routine is the changeover.
	f.next()
	f.advance(180 * time.Second)
	f.publish([]string{f.ids["b1"]}, 0)
	// Event C pulled forward as a pair with b2: pair cycles, no changeover.
	f.next()
	pf := &domain.PairForm{Ring: f.ring, Partner: f.ids["c1"], Expect: f.ids["b2"]}
	f.Do(f.head, pf)
	f.advance(200 * time.Second)
	f.publish([]string{f.ids["b2"], f.ids["c1"]}, 0)

	page := f.page()
	if len(page.Measurements) != 6 || page.Excluded != 1 {
		t.Fatalf("%d measurements, %d excluded", len(page.Measurements), page.Excluded)
	}
	byEntry := map[string]Measurement{}
	for _, m := range page.Measurements {
		byEntry[m.Entry] = m
	}
	a1, a2, a3, b1, b2, c1 := byEntry[f.ids["a1"]], byEntry[f.ids["a2"]], byEntry[f.ids["a3"]], byEntry[f.ids["b1"]], byEntry[f.ids["b2"]], byEntry[f.ids["c1"]]
	if !a1.NoCycle || !a1.Changeover || a1.Experience != "Beginner" {
		t.Errorf("a1 %+v", a1)
	}
	if a2.Cycle != 120*time.Second || a2.Changeover || a2.Duration == nil || *a2.Duration != 70*time.Second || *a2.Remainder != 50*time.Second {
		t.Errorf("a2 %+v", a2)
	}
	if a3.Excluded != "pause" || a3.Cycle < 10*time.Minute {
		t.Errorf("a3 %+v", a3)
	}
	if !b1.Changeover || b1.Cycle != 180*time.Second || b1.Experience != "Advanced" {
		t.Errorf("b1 %+v", b1)
	}
	// Both members of the pair measure from b1 (26.2) and neither is a changeover (26.3).
	if !b2.Paired || !c1.Paired || b2.Cycle != 200*time.Second || c1.Cycle != 200*time.Second || b2.Changeover || c1.Changeover {
		t.Errorf("pair %+v %+v", b2, c1)
	}
	// Statistics: overall over the four included cycles (a1 has none, a3 is
	// excluded); paired and changeover groups.
	stats := map[string]Stats{}
	for _, s := range page.Statistics {
		stats[s.Group+"/"+s.Key] = s
	}
	if o := stats["overall/all"]; o.Count != 4 || o.Min != 120*time.Second || o.Max != 200*time.Second || o.Median != 190*time.Second || o.Timed != 1 {
		t.Errorf("overall %+v", o)
	}
	if p := stats["pairing/paired"]; p.Count != 2 || p.Mean != 200*time.Second {
		t.Errorf("paired %+v", p)
	}
	if c := stats["position/changeover"]; c.Count != 1 || c.Mean != 180*time.Second {
		t.Errorf("changeover %+v", c)
	}
	if e := stats["experience/Beginner"]; e.Count != 2 {
		t.Errorf("beginner %+v", e)
	}
	// Estimates: b3 remains in event B, then c2 and c3 in event C, which
	// was mostly paired so far and so is estimated as a pair.
	if len(page.Estimates) != 1 {
		t.Fatalf("estimates %+v", page.Estimates)
	}
	est := page.Estimates[0]
	if est.FloorFinish != nil {
		t.Errorf("floor finish with everything published: %v", est.FloorFinish)
	}
	names := func(es []Estimate) string {
		var out []string
		for _, e := range es {
			out = append(out, fmt.Sprintf("%s@%s/%s/%d/p%v", e.Competitor, e.Start.Sub(f.clock.now), e.Basis, e.Samples, e.Paired))
		}
		return strings.Join(out, "; ")
	}
	if len(est.Entries) != 3 || est.Entries[0].Competitor != "Competitor B3" || est.Entries[0].Start != f.clock.now {
		t.Errorf("entries %s", names(est.Entries))
	}
	// b3: event B has only its first cycle and a pair's, neither of them like
	// b3's, so the estimate rests on the typical time (26.4), saying so (26.5).
	if est.Entries[0].Samples != 0 || est.Entries[0].Basis != "typical for USWU Advanced" {
		t.Errorf("b3 basis %s", names(est.Entries))
	}
	if len(est.Events) != 1 || est.Events[0].EventName != "Event C" || !est.Events[0].Changeover || est.Events[0].Samples != 0 {
		t.Errorf("events %s", names(est.Events))
	}
	if !est.Entries[2].Paired || est.Entries[1].Start != est.Events[0].Start {
		t.Errorf("event C entries %s", names(est.Entries))
	}
	if est.Finish == nil || !est.Finish.After(est.Entries[2].Start) {
		t.Errorf("finish %v", est.Finish)
	}
	// A break inside the walk pushes everything after it (26.7).
	before := *est.Finish
	brk := &domain.RingBreak{Ring: f.ring, Label: "Lunch", From: f.clock.now.Add(30 * time.Second), For: 20 * time.Minute}
	f.Do(organizer, brk)
	est = f.page().Estimates[0]
	if est.Finish.Sub(before) != 20*time.Minute {
		t.Errorf("break not included: %v vs %v", est.Finish, before)
	}
	// CSV exports per routine and summarised (26.10).
	var buf bytes.Buffer
	if err := page.WriteCSV(&buf, false); err != nil || strings.Count(buf.String(), "\n") != 7 || !strings.Contains(buf.String(), "pause") {
		t.Errorf("routine csv: %v\n%s", err, buf.String())
	}
	buf.Reset()
	if err := page.WriteCSV(&buf, true); err != nil || !strings.Contains(buf.String(), "overall,all,4") {
		t.Errorf("summary csv: %v\n%s", err, buf.String())
	}
	// The typical time stands in before any measurement (26.4).
	g := newFixture(t)
	g.next()
	p := g.page()
	if e := p.Estimates[0]; e.FloorFinish == nil || len(e.Entries) != 8 || e.Entries[0].Basis != "typical for USWU Beginner" || e.Entries[0].Samples != 0 {
		t.Errorf("fresh estimates %+v", e.Entries)
	}
}

// A reset competition measures from the reset on (13.10).
func TestResetStartsTimingOver(t *testing.T) {
	f := newFixture(t)
	f.next()
	f.publish([]string{f.ids["a1"]}, 70*time.Second)
	f.next()
	f.advance(2 * time.Minute)
	f.publish([]string{f.ids["a2"]}, 70*time.Second)
	if page := f.page(); len(page.Measurements) == 0 {
		t.Fatal("nothing measured before the reset")
	}
	f.Do(organizer, &domain.CompetitionReset{Confirm: domain.Confirmed})
	if page := f.page(); len(page.Measurements) != 0 || page.Excluded != 0 {
		t.Errorf("%d measurements, %d excluded after the reset", len(page.Measurements), page.Excluded)
	}
}

// With the current entry withdrawn, the estimates go on from its place as
// "next" does (5.3), without the entries passed before it.
func TestEstimatesAfterTheCurrentEntryIsWithdrawn(t *testing.T) {
	f := newFixture(t)
	f.next()
	f.next() // a1 is passed; a2 is current
	withdrawn := domain.StatusWithdrawn
	f.Do(organizer, &domain.EntryUpdate{ID: f.ids["a2"], Status: &withdrawn, Confirm: domain.Confirmed})
	est := f.page().Estimates[0]
	if len(est.Entries) != 7 || est.Entries[0].Competitor != "Competitor A3" {
		t.Errorf("%d entries, first %+v", len(est.Entries), est.Entries[0])
	}
	if est.FloorFinish != nil {
		t.Errorf("floor finish with nobody on it: %v", est.FloorFinish)
	}
}

// A competitor due in two rings with less than ten minutes between the end of
// one routine and the start of the other is a clash, named on both entries
// (26.12). Every cycle is five minutes here, with no typical times to go by, so
// that ring 1 has Competitor A1 from 0 to 5 minutes, A2 from 5 to 10 and so on.
func TestClashesBetweenRings(t *testing.T) {
	typical := seeds
	seeds = nil
	t.Cleanup(func() { seeds = typical })
	for _, c := range []struct {
		name   string
		of     string // the entry of ring 1 whose competitor is entered in ring 2 too
		before int    // how many there are before them in ring 2
		steps  func(f *fixture)
		want   string // the other entry's event and start as the entry of ring 1 has them
	}{
		{"at the same time", "a1", 0, nil, "Event X 0"},
		{"one starts as the other ends", "a1", 1, nil, "Event X 5"},
		{"five minutes between", "a1", 2, nil, "Event X 10"},
		{"ten minutes between", "a1", 3, nil, ""},
		{"ring 2 first, five minutes between", "a3", 0, nil, "Event X 0"},
		{"ring 2 first, ten minutes between", "b1", 0, nil, ""},
		{"on the floor in ring 1", "a1", 1, func(f *fixture) { f.next() }, "Event X 5"},
		{"passed in ring 1", "a1", 0, func(f *fixture) { f.next(); f.next() }, ""},
		{"published in ring 1", "a1", 0, func(f *fixture) { f.next(); f.publish([]string{f.ids["a1"]}, 0) }, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.Do(organizer, &domain.CompetitionUpdate{Settings: map[string]any{SettingDefaultCycleSeconds: 300}})
			f.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
			ring := &domain.RingCreate{Key: "ring-2", Name: "Ring 2"}
			f.Do(organizer, ring)
			ev := &domain.EventCreate{Key: "x", Name: "Event X", Ring: ring.ID, Ruleset: domain.RulesetRef{ID: "uswu-ten-point", Version: 2}}
			f.Do(organizer, ev)
			var entry *domain.Entry
			f.Store.Read(ctx, func(tx *sql.Tx) error { entry, _ = domain.GetEntry(tx, f.ids[c.of]); return nil })
			enter := func(key, competitor string) string {
				en := &domain.EntryCreate{Key: key, Event: ev.ID, Competitor: competitor}
				f.Do(organizer, en)
				return en.ID
			}
			for i := 0; i < c.before; i++ {
				// A namesake is somebody else.
				other := &domain.CompetitorCreate{Key: fmt.Sprintf("x%d", i), Name: "Competitor " + strings.ToUpper(c.of)}
				f.Do(organizer, other)
				enter("x/"+other.Key, other.ID)
			}
			there := enter("x/both", entry.CompetitorID)
			if c.steps != nil {
				c.steps(f)
			}
			page := f.page()
			if c.want == "" {
				if len(page.Clashes) != 0 {
					t.Fatalf("clashes %+v", page.Clashes)
				}
				return
			}
			if len(page.Clashes) != 2 {
				t.Fatalf("%d clashes, want one for each entry: %+v", len(page.Clashes), page.Clashes)
			}
			for _, x := range page.Clashes {
				switch x.Entry {
				case f.ids[c.of]:
					if got := fmt.Sprintf("%s %.0f", x.EventName, x.Start.Sub(page.At).Minutes()); got != c.want || x.RingName != "Ring 2" || x.OnFloor {
						t.Errorf("the entry of ring 1 clashes with %+v, want %s", x, c.want)
					}
				case there:
					if x.RingName != "Ring 1" || x.OnFloor != (c.name == "on the floor in ring 1") {
						t.Errorf("the entry of ring 2 clashes with %+v", x)
					}
				default:
					t.Errorf("an entry nobody asked about: %+v", x)
				}
			}
		})
	}
}

// What a cycle is expected to take (26.4) and what that rests on (26.5): the
// typical time for the ruleset and level, counted as three cycles beside the
// event's own.
func TestExpectedCycle(t *testing.T) {
	uswu, ab := domain.RulesetRef{ID: "uswu-ten-point", Version: 2}, domain.RulesetRef{ID: "iwuf-2024-ab", Version: 7}
	for _, c := range []struct {
		name    string
		ruleset domain.RulesetRef
		style   string
		level   string
		paired  bool
		own     []Measurement
		want    int // seconds
		basis   string
		samples int
	}{
		{name: "before any measurement", ruleset: uswu, level: "Beginner", want: 105, basis: "typical for USWU Beginner"},
		{name: "any version of a ruleset", ruleset: ab, level: "Advanced", want: 155, basis: "typical for IWUF without difficulty Advanced"},
		{name: "a level the table does not name", ruleset: uswu, level: "Masters", want: 125, basis: "typical for USWU"},
		{name: "no level", ruleset: uswu, want: 125, basis: "typical for USWU"},
		{name: "taiji, whatever the level", ruleset: uswu, style: "taijijian", level: "Beginner", want: 245, basis: "typical for USWU taiji"},
		{name: "a ruleset with no typical time", ruleset: domain.RulesetRef{ID: "local", Version: 1}, level: "Beginner", want: 150, basis: "default cycle time"},
		{name: "two of its own", ruleset: uswu, level: "Beginner", own: cycles(200, 210), want: 105, basis: "this event", samples: 2},
		{name: "three of its own lie between", ruleset: uswu, level: "Beginner", own: cycles(205, 215, 225), want: 155, basis: "this event", samples: 3},
		{name: "four of its own decide", ruleset: uswu, level: "Beginner", own: cycles(205, 215, 225, 235), want: 205, basis: "this event", samples: 4},
		{name: "a ruleset with no typical time, measured", ruleset: domain.RulesetRef{ID: "local", Version: 1}, own: cycles(205, 215, 225, 235), want: 205, basis: "this event", samples: 4},
		// The first of an opening published together has no cycle or is the changeover.
		{name: "an opening published together", ruleset: uswu, level: "Beginner", own: cycles(20, 25), want: 105, basis: "this event", samples: 2},
		{name: "what does not count", ruleset: uswu, level: "Beginner", want: 105, basis: "typical for USWU Beginner", own: []Measurement{
			{Event: "other", Cycle: time.Hour}, {Event: "e", NoCycle: true}, {Event: "e", Cycle: time.Hour, Excluded: "outlier"},
			{Event: "e", Cycle: time.Hour, Changeover: true}, {Event: "e", Cycle: time.Hour, Paired: true},
		}},
		{name: "a pair", ruleset: uswu, level: "Beginner", paired: true, want: 105, basis: "typical for USWU Beginner", own: cycles(200, 200, 200, 200)},
	} {
		t.Run(c.name, func(t *testing.T) {
			page := &Page{DefaultCycle: DefaultCycle, Measurements: c.own}
			d, basis, n := page.expected(domain.Event{ID: "e", Ruleset: c.ruleset, Style: c.style}, c.level, c.paired)
			if d != time.Duration(c.want)*time.Second || basis != c.basis || n != c.samples {
				t.Errorf("%v, %q, %d; want %d s, %q, %d", d, basis, n, c.want, c.basis, c.samples)
			}
		})
	}
}

// cycles are measurements of the event "e", in seconds.
func cycles(seconds ...int) []Measurement {
	var out []Measurement
	for _, s := range seconds {
		out = append(out, Measurement{Event: "e", Cycle: time.Duration(s) * time.Second})
	}
	return out
}

func (f *fixture) plan(key string, at time.Time) {
	f.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{key: at.Format(time.RFC3339)}})
}

// The instant a ring's times count from (26.13): the planned start while it is
// to come, now once the ring has begun or been judged or the start has passed,
// and none in setup without a planned start.
func TestWhatTheTimesCountFrom(t *testing.T) {
	own := func(f *fixture) string { return domain.SettingPlannedStart + ":" + f.ring }
	running := func(f *fixture) { f.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning}) }
	// Judges event A's first and moves the event to a ring of its own, which has not begun.
	judgedElsewhere := func(f *fixture) {
		f.next()
		f.publish([]string{f.ids["a1"]}, 0)
		ring := &domain.RingCreate{Key: "ring-2", Name: "Ring 2"}
		f.Do(organizer, ring)
		f.Do(organizer, &domain.EventUpdate{ID: f.ids["event a"], Ring: &ring.ID, Confirm: domain.Confirmed})
		f.ring = ring.ID
	}
	const none = -1
	for _, c := range []struct {
		name  string
		steps func(f *fixture)
		want  int // minutes from now
	}{
		{"nothing planned, in setup", func(*fixture) {}, none},
		{"nothing planned, running", running, 0},
		{"the competition's start", func(f *fixture) { f.plan(domain.SettingPlannedStart, f.clock.now.Add(time.Hour)) }, 60},
		{"the ring's own, later", func(f *fixture) {
			f.plan(domain.SettingPlannedStart, f.clock.now.Add(time.Hour))
			f.plan(own(f), f.clock.now.Add(2*time.Hour))
		}, 120},
		{"the ring's own, earlier", func(f *fixture) {
			f.plan(domain.SettingPlannedStart, f.clock.now.Add(time.Hour))
			f.plan(own(f), f.clock.now.Add(30*time.Minute))
		}, 30},
		{"the ring's own cleared", func(f *fixture) {
			f.plan(domain.SettingPlannedStart, f.clock.now.Add(time.Hour))
			f.plan(own(f), f.clock.now.Add(2*time.Hour))
			f.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{own(f): nil}})
		}, 60},
		{"another ring's", func(f *fixture) { f.plan(domain.SettingPlannedStart+":other", f.clock.now.Add(time.Hour)) }, none},
		{"still to come, running", func(f *fixture) { running(f); f.plan(own(f), f.clock.now.Add(time.Hour)) }, 60},
		{"passed, in setup", func(f *fixture) { f.plan(domain.SettingPlannedStart, f.clock.now.Add(-time.Hour)) }, 0},
		{"begun, in setup", func(f *fixture) { f.next() }, 0},
		{"begun before the planned start", func(f *fixture) { f.next(); f.plan(own(f), f.clock.now.Add(time.Hour)) }, 0},
		{"judged but not begun, in setup", judgedElsewhere, 0},
		{"judged but not begun, a start to come", func(f *fixture) { judgedElsewhere(f); f.plan(own(f), f.clock.now.Add(time.Hour)) }, 60},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			c.steps(f)
			var est RingEstimate
			for _, e := range f.page().Estimates {
				if e.Ring == f.ring {
					est = e
				}
			}
			if len(est.Entries) == 0 || est.Length <= 0 {
				t.Fatalf("nothing estimated: %+v", est)
			}
			if c.want == none {
				if est.From != nil || est.Finish != nil || !est.Entries[0].Start.IsZero() || !est.Events[0].Start.IsZero() {
					t.Errorf("times with nothing to count from: %+v", est)
				}
				return
			}
			from := f.clock.now.Add(time.Duration(c.want) * time.Minute)
			if est.From == nil || !est.From.Equal(from) {
				t.Fatalf("counts from %v, want %v", est.From, from)
			}
			if est.FloorFinish == nil && !est.Entries[0].Start.Equal(from) {
				t.Errorf("the first starts at %v, want %v", est.Entries[0].Start, from)
			}
			if est.Finish == nil || est.Finish.Sub(from) != est.Length {
				t.Errorf("finish %v, length %v from %v", est.Finish, est.Length, from)
			}
		})
	}
}

// How long a ring and its events take (26.13): the ring's runs to its finish
// and holds the breaks placed before it, an event's is its own routines'.
func TestLengths(t *testing.T) {
	f := newFixture(t)
	beginner, advanced := 3*105*time.Second, 3*135*time.Second
	lunch := 20 * time.Minute
	f.Do(organizer, &domain.RingBreak{Ring: f.ring, Label: "Lunch", From: f.clock.now.Add(time.Hour + time.Minute), For: lunch})
	check := func(what string, ring time.Duration, events ...time.Duration) {
		t.Helper()
		est := f.page().Estimates[0]
		var got []time.Duration
		for _, e := range est.Events {
			got = append(got, e.Length)
		}
		if est.Length != ring || !slices.Equal(got, events) {
			t.Errorf("%s: the ring takes %v and its events %v, want %v and %v", what, est.Length, got, ring, events)
		}
	}
	// A break has a time of day, so it cannot be placed where there is no start.
	check("no start", 2*beginner+advanced, beginner, advanced, beginner)
	f.plan(domain.SettingPlannedStart, f.clock.now.Add(time.Hour))
	check("a planned start before the break", 2*beginner+advanced+lunch, beginner, advanced, beginner)
	f.next()
	f.publish([]string{f.ids["a1"]}, 0)
	f.next()
	check("a routine on the floor", 2*beginner+advanced-105*time.Second, advanced, beginner)
}

// A pair adds one cycle to its event's length (26.4, 26.13).
func TestLengthWithAPair(t *testing.T) {
	f := newFixture(t)
	c := &domain.CompetitorCreate{Key: "c4", Name: "Competitor C4", Experience: "Beginner"}
	f.Do(organizer, c)
	f.Do(organizer, &domain.EntryCreate{Key: "c/c4", Event: f.ids["event c"], Competitor: c.ID})
	for range 6 {
		f.next()
	}
	// The one of event C that is published was in a pair, so its last two are taken as one.
	f.Do(f.head, &domain.PairForm{Ring: f.ring, Partner: f.ids["c1"], Expect: f.ids["b3"]})
	f.publish([]string{f.ids["b3"], f.ids["c1"]}, 0)
	est := f.page().Estimates[0]
	if len(est.Entries) != 3 || !est.Entries[2].Paired || len(est.Events) != 1 {
		t.Fatalf("%+v", est)
	}
	if want := 2 * 105 * time.Second; est.Events[0].Length != want || est.Length != want {
		t.Errorf("the event takes %v and the ring %v, want %v", est.Events[0].Length, est.Length, want)
	}
}

// Clashes are found before the start where both rings have one planned (26.12, 26.13).
func TestClashesOfPlannedStarts(t *testing.T) {
	f := newFixture(t)
	ring := &domain.RingCreate{Key: "ring-2", Name: "Ring 2"}
	f.Do(organizer, ring)
	ev := &domain.EventCreate{Key: "x", Name: "Event X", Ring: ring.ID, Ruleset: domain.RulesetRef{ID: "uswu-ten-point", Version: 2}}
	f.Do(organizer, ev)
	var entry *domain.Entry
	f.Store.Read(ctx, func(tx *sql.Tx) error { entry, _ = domain.GetEntry(tx, f.ids["a1"]); return nil })
	f.Do(organizer, &domain.EntryCreate{Key: "x/a1", Event: ev.ID, Competitor: entry.CompetitorID})
	check := func(what string, want int) {
		t.Helper()
		if got := f.page().Clashes; len(got) != want {
			t.Errorf("%s: %d clashes, want %d: %+v", what, len(got), want, got)
		}
	}
	check("no start", 0)
	f.plan(domain.SettingPlannedStart+":"+f.ring, f.clock.now.Add(time.Hour))
	check("a start for one ring", 0)
	f.plan(domain.SettingPlannedStart, f.clock.now.Add(time.Hour))
	check("both at once", 2)
	f.plan(domain.SettingPlannedStart, f.clock.now.Add(3*time.Hour))
	check("two hours apart", 0)
}
