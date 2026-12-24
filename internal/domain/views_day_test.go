package domain

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"tpz/internal/engine"
	"tpz/internal/ruleset"
)

// variedDay takes a ring through a day with a little of everything its views
// show, and calls step after each change: routines of three events, one of
// them IWUF with timed marks, a checklist and adjustments; a pair across two
// events; results that wait for the screen together; a tie; a routine reopened
// and published again; entries withdrawn, one of them published; an event
// moved to the other ring and one retired; every display mode and option.
// It returns nothing: what is checked is checked in step, for each state.
func variedDay(t *testing.T, step func(r *ringFixture, when string)) {
	t.Helper()
	r, us2 := pairRing(t)
	a, b, d, e, f := r.entries["a"], r.entries["b"], r.entries["d"], r.entries["e"], r.entries["f"]
	g := r.do(&EntryCreate{Key: "us/g", Event: r.us, Competitor: r.competitor("cg", "Competitor G")})
	h := r.do(&EntryCreate{Key: "us/h", Event: r.us, Competitor: r.competitor("ch", "Competitor H")})
	r.entries["g"], r.entries["h"] = g, h
	// publishAt publishes the current routine, and its partner with it, at a
	// second of the day: the results' times decide what waits for the screen.
	publishAt := func(sec float64, entry string, partner ...string) {
		t.Helper()
		c := &Publish{Entry: entry, Result: r.calc(entry).Final(), Confirm: Confirmed, At: at(sec)}
		if len(partner) == 1 {
			c.Both = &PublishPartner{Entry: partner[0], Result: r.calc(partner[0]).Final()}
		}
		r.must(r.as(r.head, "", c))
	}
	set := func(s Settings) { r.do(&CompetitionUpdate{Settings: s}) }
	step(r, "nothing judged")

	// An IWUF routine with every kind of input, shown live.
	r.goTo(a)
	r.must(r.as(r.tk, "", &TimerStart{Entry: a, At: at(10)}))
	for i, m := range []struct {
		judge int
		sec   float64
		code  string
	}{{1, 40, "10"}, {2, 41, "10"}, {3, 21, "20"}, {1, 20, "20"}, {2, 15.5, "30"}, {3, 15, "30"}} {
		r.must(r.as(r.judge(m.judge), "", &MarkAdd{Entry: a, Mark: fmt.Sprint("coded", i), At: at(m.sec), Code: m.code}))
	}
	step(r, "an IWUF routine on the floor")
	set(Settings{SettingDisplayShowTimer: true, SettingDisplayLiveDeductions: true, SettingDisplayLiveDifficulty: true})
	step(r, "the running time and the live detail shown")
	r.must(r.as(r.tk, "", &TimerStop{Entry: a, At: at(91)}))
	r.must(r.as(r.judge(2), "", &MarksDone{Entry: a}))
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 1, Outcome: engine.Failed}))
	r.must(r.as(r.judge(9), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed}}))
	for i, v := range []string{"2.5", "2.6", "2.4", "2.7"} {
		r.must(r.as(r.judge(4+i), "", &ScoreSubmit{Entry: a, Value: v}))
	}
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Code: "80"}))
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Value: "0.1", Reason: "uniform"}))
	step(r, "every kind of input")
	publishAt(100, a)
	step(r, "a result with deductions and adjustments")

	// A pair across two events, published together; the next routine's result
	// comes while theirs still wait for the screen.
	r.goTo(d)
	step(r, "a routine that may take a partner")
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: d}))
	r.scores(d, "8.0", "8.1", "8.2")
	r.scores(f, "9.0", "9.1")
	step(r, "a pair, scored in part")
	r.must(r.as(r.judge(4), "", &ScoreSubmit{Entry: d, Value: "8.3"}))
	r.must(r.as(r.judge(3), "", &ScoreSubmit{Entry: f, Value: "9.2"}))
	r.must(r.as(r.judge(4), "", &ScoreSubmit{Entry: f, Value: "9.3"}))
	publishAt(200, d, f)
	step(r, "a pair published")
	r.must(r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: d}}))
	r.scores(e, "8.5", "8.6")
	step(r, "the next routine, with results to compare and to show")
	r.must(r.as(r.judge(3), "", &ScoreSubmit{Entry: e, Value: "8.7"}))
	publishAt(215, e)
	step(r, "three results waiting for the screen")

	// A tie, and a routine reopened and published a second time with a score
	// on a position's behalf: its first result is still in the queue.
	r.goTo(g)
	r.scores(g, "8.0", "8.1", "8.2", "8.3")
	publishAt(400, g)
	step(r, "a tie")
	r.must(r.do2(&Reopen{Entry: g, Reason: "protest"}))
	step(r, "under review")
	r.must(r.as(r.head, "", &PanelReopen{Entry: g, Panel: "score", Position: "2"}))
	r.must(r.as(r.head, "", &ScoreSubmit{Entry: g, Panel: "score", Position: "2", Value: "9.5"}))
	publishAt(410, g)
	step(r, "published a second time")

	// What the organizer sets for the displays.
	set(Settings{SettingDisplayShowScores: false, SettingDisplayShowRank: false})
	step(r, "no scores and no rank on the result screen")
	set(Settings{SettingDisplayShowScores: true, SettingDisplayShowRank: true, SettingDisplayRandomizeScores: false})
	step(r, "the scores in the panel's order")

	// Entries withdrawn, an event moved and one retired.
	r.do(&EntryUpdate{ID: h, Status: ptr(StatusWithdrawn), Confirm: Confirmed})
	step(r, "an entry withdrawn")
	r.do(&EntryUpdate{ID: e, Status: ptr(StatusWithdrawn), Confirm: Confirmed})
	step(r, "a published entry withdrawn")
	r.do(&EventUpdate{ID: us2, Ring: &r.rings[1], Confirm: Confirmed})
	step(r, "an event moved to the other ring")
	extra := r.event("us3", "USWU 3", uswu, "")
	i := r.do(&EntryCreate{Key: "us3/i", Event: extra, Competitor: r.competitor("ci", "Competitor I")})
	step(r, "another event")
	r.do(&EntryUpdate{ID: i, Status: ptr(StatusWithdrawn), Confirm: Confirmed})
	r.do(&EventUpdate{ID: extra, Status: ptr(StatusRetired), Confirm: Confirmed})
	step(r, "an event retired")

	// The display's modes: a change of mode empties the queue.
	for _, mode := range []string{DisplayStandings, DisplayLastResult, DisplayBlank, DisplayLive} {
		c := &DisplayMode{Ring: r.ring, Mode: mode}
		if mode == DisplayBlank {
			c.Message = "Back at two"
		}
		r.do(c)
		step(r, "the display set to "+mode)
	}

	// A routine of another event than the last result's.
	r.goTo(b)
	step(r, "another event on the floor than the last result's")
}

// The running order is read for the ring at once (22.2), and it is what the
// readers of one event and of one record give: the active events in the ring's
// order, each with its active entries in running order (5.9), every entry
// with its routine's state and its competitor's name. In every state of the
// varied day, for both rings, and in two queries.
func TestRunningOrderAgreesWithTheReadersOfOne(t *testing.T) {
	variedDay(t, func(r *ringFixture, when string) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			for _, ring := range r.rings {
				var want []OrderedEntry
				events, err := ListEvents(tx, ring)
				if err != nil {
					return err
				}
				for _, ev := range events {
					if ev.Status != StatusActive {
						continue
					}
					entries, err := ListEntries(tx, ev.ID)
					if err != nil {
						return err
					}
					for _, en := range entries {
						if en.Status != StatusActive {
							continue
						}
						o := OrderedEntry{Entry: en, Event: ev, State: RoutineScoring}
						if rt, _ := GetRoutine(tx, en.ID); rt != nil {
							o.State = rt.State
						}
						if c, _ := GetCompetitor(tx, en.CompetitorID); c != nil {
							o.Competitor = c.Name
						}
						want = append(want, o)
					}
				}
				q := &countingDB{DB: tx}
				got, err := RunningOrder(q, ring)
				if err != nil {
					return err
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s: the running order\n%+v, want\n%+v", when, got, want)
				}
				if q.asked != 2 {
					t.Errorf("%s: %d queries for the running order, want one for the events and one for their entries", when, q.asked)
				}
			}
			return nil
		})
	})
}

// resultAlone is a result as a display shows it, from the readers of one
// record and with nothing kept from one result to the next: what a display's
// view is held to, which reads what it shows of its results once.
func resultAlone(q DB, m *Model, opts DisplayOptions, qr QueuedResult) DisplayResult {
	dr := DisplayResult{QueuedResult: qr}
	if entry, _ := GetEntry(q, qr.EntryID); entry != nil {
		if comp, _ := GetCompetitor(q, entry.CompetitorID); comp != nil {
			dr.Competitor = viewCompetitor(comp)
		}
		if ev, _ := GetEvent(q, entry.EventID); ev != nil {
			dr.Event = ev.Name
		}
	}
	recs, _ := ListResults(q, qr.EntryID)
	for _, rec := range recs {
		if rec.ID != qr.ResultID {
			continue
		}
		dr.Ruleset, dr.Value, dr.Components, dr.Status = rec.Ruleset, rec.Value, rec.Components, rec.Status
		calc := m.publishedCalculation(q, &rec)
		if calc == nil {
			continue
		}
		dr.Deductions, dr.Adjustments = m.displayDeductions(q, &rec)
		if opts.ShowScores {
			dr.Scores = displayScores(calc, rec.ID, opts.RandomizeScores)
		}
		if opts.ShowRank && slices.Contains(calc.Def.Presentation.Display.Show, ruleset.DisplayRank) {
			if es, _ := m.EventStandings(q, calc.Event, nil); es != nil {
				for _, s := range es.Ranked {
					if s.Result == rec.ID {
						dr.Rank, dr.Tied = s.Rank, s.Tied
					}
				}
			}
		}
	}
	return dr
}

// A display's view and the venue board read once what they show of a result,
// though a ring's last result is as a rule in its queue too (22.2), and each
// result is shown as it is read alone: in every state of the varied day, for
// the last result, the queue and the board's recent results. The ring's own
// standings are its event's.
func TestDisplayResultsReadOnceAreAsReadAlone(t *testing.T) {
	marshal := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	shown, ranked := 0, 0
	variedDay(t, func(r *ringFixture, when string) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			comp, err := GetCompetition(tx)
			if err != nil {
				return err
			}
			opts := DisplayOptionsOf(comp.Settings)
			agree := func(what string, got DisplayResult) {
				t.Helper()
				shown++
				if got.Rank > 0 {
					ranked++
				}
				if want := resultAlone(tx, r.m, opts, got.QueuedResult); marshal(got) != marshal(want) {
					t.Errorf("%s: %s\n%s\nread alone\n%s", when, what, marshal(got), marshal(want))
				}
			}
			// last is a ring's last result as it is read alone.
			last := func(what, ring string, got *DisplayResult) {
				t.Helper()
				entry, err := lastRingResult(tx, ring)
				if err != nil {
					t.Fatal(err)
				}
				rec, _ := LatestResult(tx, entry)
				if (rec == nil) != (got == nil) {
					t.Fatalf("%s: %s is %+v, the ring's last result %+v", when, what, got, rec)
				}
				if rec == nil {
					return
				}
				if want := (QueuedResult{ResultID: rec.ID, EntryID: rec.EntryID, Published: rec.PublishedWall}); got.QueuedResult != want {
					t.Errorf("%s: %s is %+v, want %+v", when, what, got.QueuedResult, want)
				}
				agree(what, *got)
			}
			for i, ring := range r.rings {
				name := fmt.Sprint("ring ", i+1)
				v, err := r.m.BuildDisplayView(tx, ring)
				if err != nil {
					return err
				}
				last("the last result of "+name, ring, v.LastResult)
				for _, dr := range v.Queue {
					agree("a queued result of "+name, dr)
				}
				var want []DisplayStanding
				if v.Event != nil {
					ev, err := GetEvent(tx, v.Event.ID)
					if err != nil {
						return err
					}
					es, err := r.m.EventStandings(tx, ev, nil)
					if err != nil {
						return err
					}
					want = displayStandings(es)
				}
				if v.Event != nil && marshal(v.Standings) != marshal(want) {
					t.Errorf("%s: the standings of %s\n%s, want its event's\n%s", when, name, marshal(v.Standings), marshal(want))
				}
			}
			board, err := r.m.BuildVenueView(tx)
			if err != nil {
				return err
			}
			for _, vr := range board.Rings {
				last("the board's last result of "+vr.Ring.Name, vr.Ring.ID, vr.LastResult)
			}
			for _, dr := range board.Recent {
				agree("a recent result of the board", dr)
			}
			return nil
		})
	})
	if shown < 60 || ranked < 10 {
		t.Errorf("%d results compared, %d of them ranked: the day does not show what it is meant to", shown, ranked)
	}
}

// A ring's read and its display's view ask no more of a ring with more events
// (the running order asked once for each), and a display asks nothing for a
// result in its queue that is the ring's last, which it has read (22.2). The
// counts are what they came down to, so that a query added says so here.
func TestRingViewsAskOnceForTheRing(t *testing.T) {
	r := newRing(t)
	d := r.entries["d"]
	r.goTo(d)
	r.scoreAll(d, "8.5")
	r.publish(d)
	asked := func(build func(q DB) error) (n int) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			q := &countingDB{DB: tx}
			err := build(q)
			n = q.asked
			return err
		})
		return n
	}
	ring := func(q DB) error { _, err := r.m.ReadRing(q, r.ring); return err }
	display := func(q DB) error { _, err := r.m.BuildDisplayView(q, r.ring); return err }
	queued := func() (n int) {
		r.read(func(tx *sql.Tx) error {
			v, err := r.m.BuildDisplayView(tx, r.ring)
			if err == nil && v.LastResult == nil {
				t.Fatal("the ring has no last result")
			}
			n = len(v.Queue)
			return err
		})
		return n
	}

	// The published routine is the ring's last result and waits in the queue.
	if n := queued(); n != 1 {
		t.Fatalf("%d results in the queue, want the one published", n)
	}
	ringBefore, displayBefore := asked(ring), asked(display)
	const ringMost, displayMost = 37, 30
	if ringBefore > ringMost || displayBefore > displayMost {
		t.Errorf("%d queries to read the ring and %d for its display, want no more than %d and %d", ringBefore, displayBefore, ringMost, displayMost)
	}

	// The order's one query starts from the ring's events and reaches the
	// entries, their routines and their competitors by an index each: it
	// reads nothing of the other rings.
	r.read(func(tx *sql.Tx) error {
		plan, err := queryPlan(tx, runningOrderQuery, r.ring, StatusActive)
		for _, step := range []string{"SEARCH e USING INDEX", "SEARCH r USING INDEX", "SEARCH c USING INDEX"} {
			if !strings.Contains(plan, step) {
				t.Errorf("the plan of the running order's query has no %q:\n%s", step, plan)
			}
		}
		return err
	})

	// More events, each with entries.
	for _, key := range []string{"x", "y", "z"} {
		ev := r.event(key, "USWU "+key, uswu, "")
		for _, n := range []string{"1", "2"} {
			r.do(&EntryCreate{Key: key + "/" + n, Event: ev, Competitor: r.competitor("c"+key+n, "Competitor "+key+n)})
		}
	}
	if n := asked(ring); n != ringBefore {
		t.Errorf("%d queries to read the ring with three more events, %d before", n, ringBefore)
	}
	if n := asked(display); n != displayBefore {
		t.Errorf("%d queries for the display with three more events, %d before", n, displayBefore)
	}

	// Setting the mode empties the queue: the display asked nothing for the
	// result that was in it.
	r.do(&DisplayMode{Ring: r.ring, Mode: DisplayLive})
	if n := queued(); n != 0 {
		t.Fatalf("%d results in the queue after the mode was set", n)
	}
	if n := asked(display); n != displayBefore {
		t.Errorf("%d queries for the display with its last result alone, %d with the same result in its queue too", n, displayBefore)
	}
}
