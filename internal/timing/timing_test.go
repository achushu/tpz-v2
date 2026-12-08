package timing

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
)

var ctx = context.Background()

// fakeClock stamps the log with a time the test advances.
type fakeClock struct{ start, now time.Time }

func (c *fakeClock) Now() store.Stamp {
	return store.Stamp{Run: "t", Mono: c.now.Sub(c.start), Wall: c.now}
}

type fixture struct {
	t     *testing.T
	s     *store.Store
	m     *domain.Model
	clock *fakeClock
	ring  string
	head  store.Actor
	judge []store.Actor
	n     int
	ids   map[string]string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	m := domain.New(nil, &domain.Counter{})
	start := time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC)
	f := &fixture{t: t, m: m, clock: &fakeClock{start: start, now: start}, ids: map[string]string{}}
	var err error
	f.s, err = store.Open(t.TempDir(), m, f.clock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.s.Close() })
	organizer := store.Actor{Kind: store.ActorUser, ID: "organizer"}
	f.do(organizer, &domain.CompetitionCreate{Name: "Timing"})
	f.do(organizer, &domain.LabelsSet{Category: domain.CategoryExperience, Values: []string{"Beginner", "Advanced"}})
	ring := &domain.RingCreate{Key: "ring-1", Name: "Ring 1"}
	f.do(organizer, ring)
	f.ring = ring.ID
	f.do(organizer, &domain.RingSeats{Ring: f.ring, Judges: 5, Timekeeper: false})
	uswu := domain.RulesetRef{ID: "uswu-ten-point", Version: 1}
	pairing := true
	for _, ev := range []struct{ key, name, exp string }{{"a", "Event A", "Beginner"}, {"b", "Event B", "Advanced"}, {"c", "Event C", "Beginner"}} {
		e := &domain.EventCreate{Key: ev.key, Name: ev.name, Ring: f.ring, Ruleset: uswu, Labels: map[string]string{domain.CategoryExperience: ev.exp}, PairingAllowed: &pairing}
		f.do(organizer, e)
		f.ids[ev.key] = e.ID
		for i := 1; i <= 3; i++ {
			c := &domain.CompetitorCreate{Key: fmt.Sprintf("%s%d", ev.key, i), Name: fmt.Sprintf("Competitor %s%d", strings.ToUpper(ev.key), i), Experience: ev.exp}
			f.do(organizer, c)
			en := &domain.EntryCreate{Key: ev.key + "/" + c.Key, Event: e.ID, Competitor: c.ID}
			f.do(organizer, en)
			f.ids[c.Key] = en.ID
		}
	}
	f.s.Read(ctx, func(tx *sql.Tx) error {
		seats, _ := domain.ListSeats(tx, f.ring)
		for _, s := range seats {
			actor := store.Actor{Kind: store.ActorSeat, ID: s.ID}
			if s.Kind == domain.SeatHead {
				f.head = actor
			} else if s.Kind == domain.SeatJudge {
				f.judge = append(f.judge, actor)
			}
		}
		return nil
	})
	return f
}

func (f *fixture) do(actor store.Actor, c domain.Command) {
	f.t.Helper()
	f.n++
	if _, err := f.m.Do(ctx, f.s, domain.Request{ID: fmt.Sprint("r", f.n), Actor: actor}, c); err != nil {
		f.t.Fatalf("%s: %v", c.Kind(), err)
	}
}

func (f *fixture) advance(d time.Duration) { f.clock.now = f.clock.now.Add(d) }

func (f *fixture) next() {
	var cur *domain.Cursor
	f.s.Read(ctx, func(tx *sql.Tx) error { cur, _ = domain.GetCursor(tx, f.ring); return nil })
	n := &domain.RingNext{}
	n.Ring, n.Expect, n.Confirm = f.ring, cur.EntryID, domain.Confirmed
	f.do(f.head, n)
}

// publish scores and publishes the current routine(s); with a timer, the
// routine is timed for the duration.
func (f *fixture) publish(entries []string, timed time.Duration) {
	f.t.Helper()
	if timed > 0 {
		st := f.clock.Now()
		at := domain.Instant{Run: st.Run, Mono: st.Mono, Wall: st.Wall}
		f.do(f.head, &domain.TimerStart{Entry: entries[0], At: at})
		f.advance(timed)
		for _, e := range entries {
			st = f.clock.Now()
			f.do(f.head, &domain.TimerStop{Entry: e, At: domain.Instant{Run: st.Run, Mono: st.Mono, Wall: st.Wall}})
		}
	}
	for _, e := range entries {
		for i := 0; i < 4; i++ {
			f.do(f.judge[i], &domain.ScoreSubmit{Entry: e, Value: fmt.Sprintf("8.%d", i)})
		}
	}
	var results []string
	f.s.Read(ctx, func(tx *sql.Tx) error {
		for _, e := range entries {
			c, _ := f.m.Calculate(tx, e)
			results = append(results, c.Final())
		}
		return nil
	})
	p := &domain.Publish{Entry: entries[0], Result: results[0], Confirm: domain.Confirmed}
	if len(entries) > 1 {
		p.Both = &domain.PublishPartner{Entry: entries[1], Result: results[1]}
	}
	f.do(f.head, p)
}

func (f *fixture) page() *Page {
	f.t.Helper()
	p, err := Build(ctx, f.s, f.m, f.clock.now)
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func TestMeasurementsEstimatesAndStatistics(t *testing.T) {
	f := newFixture(t)
	organizer := store.Actor{Kind: store.ActorUser, ID: "organizer"}
	// Event A: three routines; a pause between the second and the third.
	f.next()
	f.publish([]string{f.ids["a1"]}, 70*time.Second)
	f.next()
	f.advance(50 * time.Second) // 120 s after a1
	f.publish([]string{f.ids["a2"]}, 70*time.Second)
	f.do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
	f.advance(30 * time.Second)
	f.do(organizer, &domain.CompetitionStatus{Status: domain.StatusPaused})
	f.advance(10 * time.Minute)
	f.do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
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
	f.do(f.head, pf)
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
	// b3: the only Advanced unpaired cycle in the ring is a changeover, so the
	// estimate falls back to the style across levels (26.4), saying so (26.5).
	if est.Entries[0].Samples == 0 || est.Entries[0].Basis != "same style" {
		t.Errorf("b3 basis %s", names(est.Entries))
	}
	if len(est.Events) != 1 || est.Events[0].EventName != "Event C" || !est.Events[0].Changeover || est.Events[0].Samples != 1 {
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
	f.do(organizer, brk)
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
	// The default cycle stands in before any measurement (26.4).
	g := newFixture(t)
	g.next()
	p := g.page()
	if e := p.Estimates[0]; e.FloorFinish == nil || len(e.Entries) != 8 || e.Entries[0].Basis != "default cycle time" || e.Entries[0].Samples != 0 {
		t.Errorf("fresh estimates %+v", e.Entries)
	}
}

// A reset competition measures from the reset on (13.10).
func TestResetStartsTimingOver(t *testing.T) {
	f := newFixture(t)
	organizer := store.Actor{Kind: store.ActorUser, ID: "organizer"}
	f.next()
	f.publish([]string{f.ids["a1"]}, 70*time.Second)
	f.next()
	f.advance(2 * time.Minute)
	f.publish([]string{f.ids["a2"]}, 70*time.Second)
	if page := f.page(); len(page.Measurements) == 0 {
		t.Fatal("nothing measured before the reset")
	}
	f.do(organizer, &domain.CompetitionReset{Confirm: domain.Confirmed})
	if page := f.page(); len(page.Measurements) != 0 || page.Excluded != 0 {
		t.Errorf("%d measurements, %d excluded after the reset", len(page.Measurements), page.Excluded)
	}
}
