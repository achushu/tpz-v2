package domain

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"tpz/internal/engine"
	"tpz/internal/ruleset"
	"tpz/internal/store"
)

// judge returns the seat actor of judge n.
func (r *ringFixture) judge(n int) store.Actor { return seatActor(r.seats[fmt.Sprintf("Judge %d", n)]) }

func (r *ringFixture) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *ringFixture) calc(entry string) *Calculation {
	r.t.Helper()
	var c *Calculation
	r.read(func(tx *sql.Tx) error {
		var err error
		c, err = r.m.Calculate(tx, entry)
		return err
	})
	return c
}

func (r *ringFixture) goTo(entry string) {
	r.t.Helper()
	cur := r.cursor()
	r.must(r.as(r.head, "", &RingGoto{cursorCommon: cursorCommon{Ring: r.ring, Expect: cur.EntryID, Confirm: Confirmed}, Entry: entry}))
}

// publish confirms and publishes the current routine with its calculated result.
func (r *ringFixture) publish(entry string) *Confirmation {
	r.t.Helper()
	err := r.as(r.head, "", &Publish{Entry: entry, At: at(500)})
	rej, ok := IsRejection(err)
	if !ok || rej.Code != CodeConfirmation {
		r.t.Fatalf("publish without confirmation: %v", err)
	}
	conf := rej.Details.(*Confirmation)
	r.must(r.as(r.head, "", &Publish{Entry: entry, Result: conf.Result, Confirm: Confirmed, At: at(500)}))
	return conf
}

func TestUSWUScoringFlow(t *testing.T) {
	r := newRing(t)
	d := r.entries["d"] // USWU event: score positions 1..5 on judges 1..5
	r.goTo(d)

	// Judge 1 scores; a judge standing by (6) cannot; a wrong value is refused; a resubmit needs a reopen.
	r.must(r.as(r.judge(1), "", &ScoreSubmit{Entry: d, Value: "8.5"}))
	err := r.as(r.judge(6), "", &ScoreSubmit{Entry: d, Value: "8.5"})
	rejectedWith(t, err, "not-entitled", "standing by")
	err = r.as(r.judge(2), "", &ScoreSubmit{Entry: d, Value: "8.555"})
	rejectedWith(t, err, CodeInvalid, "not a step")
	err = r.as(r.judge(2), "", &ScoreSubmit{Entry: d, Value: "11"})
	rejectedWith(t, err, CodeInvalid, "above the maximum")
	err = r.as(r.judge(1), "", &ScoreSubmit{Entry: d, Value: "8.6"})
	rejectedWith(t, err, CodeWrongState, "already submitted")
	// Timekeeper gives no scores; judge naming a panel that is not theirs.
	if err := r.as(r.tk, "", &ScoreSubmit{Entry: d, Value: "8.0"}); err == nil {
		t.Error("timekeeper scored")
	}
	err = r.as(r.judge(2), "", &ScoreSubmit{Entry: d, Panel: "B", Value: "8.0"})
	rejectedWith(t, err, "not-entitled", "not on panel B")

	// Scores arrive; the result is recomputed on each (10.6).
	r.must(r.as(r.judge(2), "", &ScoreSubmit{Entry: d, Value: "8.7"}))
	r.must(r.as(r.judge(3), "", &ScoreSubmit{Entry: d, Value: "8.6"}))
	c := r.calc(d)
	if c.Final() != "8.60" || c.Result.Components["score"].Scores.Count != 3 {
		t.Errorf("after three scores: %s %+v", c.Final(), c.Result.Components["score"].Scores)
	}
	// The head judge reopens judge 1, who revises; the old score is kept superseded (7.6).
	r.must(r.as(r.head, "", &PanelReopen{Entry: d, Panel: "score", Position: "1"}))
	r.must(r.as(r.judge(1), "", &ScoreSubmit{Entry: d, Value: "9.0"}))
	err = r.as(r.judge(1), "", &ScoreSubmit{Entry: d, Value: "9.1"})
	rejectedWith(t, err, CodeWrongState, "already submitted")
	r.read(func(tx *sql.Tx) error {
		var n int
		tx.QueryRow("SELECT count(*) FROM scores WHERE entry_id=? AND superseded<>''", d).Scan(&n)
		if n != 1 {
			t.Errorf("%d superseded scores", n)
		}
		return nil
	})
	// Judge 4's device died: the head judge enters on its behalf (11.9), and
	// corrects it only after reopening the position, as the judge would (7.5).
	r.must(r.as(r.head, "", &ScoreSubmit{Entry: d, Panel: "score", Position: "4", Value: "8.4"}))
	err = r.as(r.head, "", &ScoreSubmit{Entry: d, Panel: "score", Position: "4", Value: "8.5"})
	rejectedWith(t, err, CodeWrongState, "reopen it")
	r.must(r.as(r.head, "", &PanelReopen{Entry: d, Panel: "score", Position: "4"}))
	r.must(r.as(r.head, "", &ScoreSubmit{Entry: d, Panel: "score", Position: "4", Value: "8.5"}))
	err = r.as(r.head, "", &ScoreSubmit{Entry: d, Panel: "score", Position: "9", Value: "8.5"})
	rejectedWith(t, err, CodeInvalid, "positions 1 to 5")
	// The head judge's own score makes five, so trimming starts (D1, 11.11).
	r.must(r.as(r.head, "", &ScoreSubmit{Entry: d, Value: "8.0"}))
	c = r.calc(d)
	sc := c.Result.Components["score"].Scores
	if c.Final() != "8.60" || sc.Count != 5 || sc.DropCount != 1 {
		t.Errorf("with the head judge's score: %s count %d drop %d", c.Final(), sc.Count, sc.DropCount)
	}
	for _, s := range c.Inputs.Scores {
		if s.Position == "4" && !strings.Contains(s.OnBehalf, "seat") {
			t.Errorf("score on behalf not marked: %+v", s)
		}
		if s.Position == "head" && s.OnBehalf != "" {
			t.Errorf("head judge's own score marked on behalf: %+v", s)
		}
	}
	// Adjustments: by amount and reason, by code (none in USWU), removal.
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: d, Value: "0.3", Reason: "Stepped out of the carpet"}))
	err = r.as(r.head, "", &AdjustmentAdd{Entry: d, Value: "0.333", Reason: "x"})
	rejectedWith(t, err, CodeInvalid, "not a step")
	err = r.as(r.head, "", &AdjustmentAdd{Entry: d, Value: "0.3"})
	rejectedWith(t, err, CodeInvalid, "needs a reason")
	err = r.as(r.head, "", &AdjustmentAdd{Entry: d, Code: "99"})
	rejectedWith(t, err, CodeInvalid, "not in the ruleset's deduction tables")
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: d, Value: "0.1", Reason: "to be removed"}))
	c = r.calc(d)
	if c.Final() != "8.20" {
		t.Errorf("with adjustments: %s", c.Final())
	}
	r.must(r.as(r.head, "", &AdjustmentRemove{Entry: d, Adjustment: c.Inputs.Adjustments[1].ID}))
	err = r.as(r.head, "", &AdjustmentRemove{Entry: d, Adjustment: c.Inputs.Adjustments[1].ID})
	rejectedWith(t, err, CodeNotFound, "no such adjustment")
	c = r.calc(d)
	if c.Final() != "8.30" || len(c.Inputs.Adjustments) != 1 {
		t.Errorf("after removal: %s %v", c.Final(), c.Inputs.Adjustments)
	}

	// A time deduction (6.7) is an amount with over or under and the seconds in place of a
	// reason: the reason is written from them, the head judge's view lists it apart from the
	// other adjustments, and removing it is removing the adjustment.
	err = r.as(r.head, "", &AdjustmentAdd{Entry: d, Value: "0.2", Time: &AdjustmentTime{Which: "long", Seconds: "3"}})
	rejectedWith(t, err, CodeInvalid, "time.which must be one of over, under")
	err = r.as(r.head, "", &AdjustmentAdd{Entry: d, Value: "0.2", Time: &AdjustmentTime{Which: TimeOver, Seconds: "0"}})
	rejectedWith(t, err, CodeInvalid, "not a number of seconds")
	err = r.as(r.head, "", &AdjustmentAdd{Entry: d, Code: "99", Time: &AdjustmentTime{Which: TimeOver, Seconds: "3"}})
	rejectedWith(t, err, CodeInvalid, "not a code")
	// The amount and the seconds are written out in full however they were typed (.2, 3.20).
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: d, Value: ".2", Time: &AdjustmentTime{Which: TimeOver, Seconds: " 3.20 "}}))
	timeDeductionsSeen := func() []ViewTimeDeduction {
		var out []ViewTimeDeduction
		r.read(func(tx *sql.Tx) error {
			head := r.seats["Head judge"]
			view, err := r.m.BuildRingView(tx, r.ring, Viewer{Seat: &head})
			if err != nil {
				return err
			}
			for _, vr := range view.Current {
				if vr.Entry == d {
					out = vr.TimeDeductions
				}
			}
			return nil
		})
		return out
	}
	c = r.calc(d)
	td := timeDeductionsSeen()
	if len(c.Inputs.Adjustments) != 2 || c.Inputs.Adjustments[1].Reason != "Time: over by 3.2 s" || c.Final() != "8.10" {
		t.Errorf("time deduction: %s %+v", c.Final(), c.Inputs.Adjustments)
	}
	if len(td) != 1 || td[0] != (ViewTimeDeduction{ID: c.Inputs.Adjustments[1].ID, Value: "0.2", Which: TimeOver, Seconds: "3.2"}) {
		t.Errorf("time deductions in the head judge's view: %+v", td)
	}
	r.must(r.as(r.head, "", &AdjustmentRemove{Entry: d, Adjustment: td[0].ID}))
	if c, td := r.calc(d), timeDeductionsSeen(); c.Final() != "8.30" || len(c.Inputs.Adjustments) != 1 || len(td) != 0 {
		t.Errorf("after removing the time deduction: %s %+v %+v", c.Final(), c.Inputs.Adjustments, td)
	}

	// Timing with a limit: USWU has none, so no assessment.
	r.must(r.as(r.tk, "", &TimerStart{Entry: d, At: at(10)}))
	r.must(r.as(r.tk, "", &TimerStop{Entry: d, At: at(70)}))
	if c := r.calc(d); c.Time != nil {
		t.Errorf("USWU assessed time %+v", c.Time)
	}

	// Publish: the confirmation shows the result and the one problem (judge 5).
	conf := r.publish(d)
	if conf.Result != "8.30" || conf.Competitor != "Competitor D" || len(conf.Problems) != 1 || !strings.Contains(conf.Problems[0].Message, "Judge 5 (score5) has not submitted a score") {
		t.Errorf("confirmation %+v", conf)
	}
	// Published: inputs refused, result recorded with duration and ruleset (3.8, 6.5, 11.7).
	err = r.as(r.judge(5), "", &ScoreSubmit{Entry: d, Value: "8.0"})
	rejectedWith(t, err, CodeWrongState, "published")
	err = r.as(r.head, "", &AdjustmentAdd{Entry: d, Value: "0.1", Reason: "late"})
	rejectedWith(t, err, CodeWrongState, "published")
	r.read(func(tx *sql.Tx) error {
		rt, _ := GetRoutine(tx, d)
		res, _ := LatestResult(tx, d)
		if rt.State != RoutinePublished || res == nil || res.Value != "8.30" || res.Ruleset != uswu || *res.DurationMillis != 60000 || res.Status != ResultOfficial || res.Seq != 1 {
			t.Errorf("published %+v %+v", rt, res)
		}
		if len(res.Explanation) == 0 || res.Components["score"] != "8.6" {
			t.Errorf("record %+v", res)
		}
		var n int
		tx.QueryRow("SELECT count(*) FROM display_queue WHERE ring_id=?", r.ring).Scan(&n)
		if n != 1 {
			t.Errorf("%d results queued for the display", n)
		}
		return nil
	})
	// A second publish is refused; a stale confirmed value is refused.
	err = r.as(r.head, "", &Publish{Entry: d, Result: "8.30", Confirm: Confirmed, At: at(501)})
	rejectedWith(t, err, CodeWrongState, "published")
	r.verify()
}

func TestPublishIsStaleWhenTheResultMoved(t *testing.T) {
	r := newRing(t)
	d := r.entries["d"]
	r.goTo(d)
	for i := 1; i <= 4; i++ {
		r.must(r.as(r.judge(i), "", &ScoreSubmit{Entry: d, Value: "8.5"}))
	}
	// No scores at all is "no result" (10.8), distinct from zero.
	e := r.entries["e"]
	err := r.as(r.head, "", &Publish{Entry: e, Confirm: Confirmed, Result: "0.00", At: at(1)})
	rejectedWith(t, err, CodeWrongState, "not the ring's current one")
	conf := func() *Confirmation {
		err := r.as(r.head, "", &Publish{Entry: d, At: at(1)})
		rej, _ := IsRejection(err)
		return rej.Details.(*Confirmation)
	}()
	if conf.Result != "8.50" {
		t.Fatalf("result %s", conf.Result)
	}
	// A late score arrives while the dialog is open (16.7). With five scores
	// the trimmed mean is still 8.50 (three 8.5 kept); the head judge's own
	// score then moves it.
	r.must(r.as(r.judge(5), "", &ScoreSubmit{Entry: d, Value: "9.5"}))
	r.must(r.as(r.head, "", &ScoreSubmit{Entry: d, Value: "9.0"}))
	err = r.as(r.head, "", &Publish{Entry: d, Result: "8.50", Confirm: Confirmed, At: at(3)})
	rejectedWith(t, err, CodeStale, "the result is now 8.62")
	r.must(r.as(r.head, "", &Publish{Entry: d, Result: "8.62", Confirm: Confirmed, At: at(4)}))
	r.verify()
}

func TestNoResultWithoutScores(t *testing.T) {
	r := newRing(t)
	d := r.entries["d"]
	r.goTo(d)
	err := r.as(r.head, "", &Publish{Entry: d, At: at(1)})
	rejectedWith(t, err, CodeWrongState, "no result yet: panel score has no scores")
	if c := r.calc(d); c.Final() != "" || len(c.Result.Missing) != 1 {
		t.Errorf("calc %s %v", c.Final(), c.Result.Missing)
	}
}

func TestIWUFMarksChecklistsAndPublish(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"] // declared ["312A+324B", "", "", ""]
	r.goTo(a)
	// Layout: judges 1-3 A1-A3, 4-7 B1-B4, 8-10 C1-C3.
	// Marks are accepted before the timer starts (8.1); a code must exist (8.2).
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m1", At: at(12)}))
	err := r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m1", At: at(12)})
	rejectedWith(t, err, CodeDuplicate, "already recorded")
	err = r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m2", At: at(13), Code: "999"})
	rejectedWith(t, err, CodeInvalid, "999")
	err = r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m2"})
	rejectedWith(t, err, CodeInvalid, "needs its instant")
	err = r.as(r.judge(4), "", &MarkAdd{Entry: a, Mark: "x", At: at(12)})
	rejectedWith(t, err, "not-entitled", "takes scores, not timed marks")
	// Done is held while a mark lacks a code (8.8).
	err = r.as(r.judge(1), "", &MarksDone{Entry: a})
	rejectedWith(t, err, CodeWrongState, "1 mark(s) still lack a code")
	r.must(r.as(r.judge(1), "", &MarkCode{Entry: a, Mark: "m1", Code: "10"}))
	err = r.as(r.judge(2), "", &MarkCode{Entry: a, Mark: "m1", Code: "11"})
	rejectedWith(t, err, "not-entitled", "belongs to position A1")
	r.must(r.as(r.judge(1), "", &MarksDone{Entry: a}))
	// Two judges agree within 3 s on code 10: 0.1 off; a third mark on 20 alone does not stand.
	r.must(r.as(r.judge(2), "", &MarkAdd{Entry: a, Mark: "m1", At: at(13.5), Code: "10"}))
	r.must(r.as(r.judge(3), "", &MarkAdd{Entry: a, Mark: "m1", At: at(40), Code: "20"}))
	r.must(r.as(r.judge(2), "", &MarksDone{Entry: a}))
	r.must(r.as(r.judge(3), "", &MarksDone{Entry: a}))
	// Judge 1's marks are locked by Done (8.3): a later mark is refused until the head judge reopens
	// the position, which withdraws its Done (8.8), so the seat counts as not submitted again.
	err = r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m2", At: at(50), Code: "20"})
	rejectedWith(t, err, CodeWrongState, "has given Done")
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A", Position: "1"}))
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m2", At: at(50), Code: "20"}))
	c := r.calc(a)
	if len(c.Inputs.Dones) != 2 {
		t.Errorf("dones after a later mark: %+v", c.Inputs.Dones)
	}
	r.must(r.as(r.judge(1), "", &MarkRemove{Entry: a, Mark: "m2"}))
	r.must(r.as(r.judge(1), "", &MarksDone{Entry: a}))
	c = r.calc(a)
	if c.Result.Components["A"].Value.String() != "4.9" {
		t.Errorf("A = %s: %v", c.Result.Components["A"].Value, c.Result.Explain(c.Def))
	}

	// B scores from judges 4-7.
	for i, v := range []string{"2.5", "2.6", "2.4", "2.7"} {
		r.must(r.as(r.judge(4+i), "", &ScoreSubmit{Entry: a, Value: v}))
	}
	// C checklists: outcomes per element (312A, 312A+324B, 324B); mismatch only on connections.
	err = r.as(r.judge(8), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Mismatch, engine.Confirmed, engine.Confirmed}})
	rejectedWith(t, err, CodeInvalid, "mismatch applies to connections")
	err = r.as(r.judge(8), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed}})
	rejectedWith(t, err, CodeInvalid, "1 findings for 3 declared elements")
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed}}))
	r.must(r.as(r.judge(9), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Failed, engine.Confirmed}}))
	r.must(r.as(r.judge(10), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed}}))
	err = r.as(r.judge(10), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Failed, engine.Failed, engine.Failed}})
	rejectedWith(t, err, CodeWrongState, "already submitted")
	c = r.calc(a)
	if c.Result.Components["C"].Value.String() != "0.65" || c.Result.Components["B"].Value.String() != "2.55" {
		t.Errorf("C = %s, B = %s", c.Result.Components["C"].Value, c.Result.Components["B"].Value)
	}
	// 4.9 + 2.55 + 0.65 = 8.100
	if c.Final() != "8.100" {
		t.Errorf("final %s: %v", c.Final(), c.Result.Explain(c.Def))
	}
	// Time: 1m20s–1m35s for changquan; 1m38.5s is 3.5 s over: two periods, 0.2 offered, not applied (6.7).
	r.must(r.as(r.tk, "", &TimerStart{Entry: a, At: at(100)}))
	r.must(r.as(r.tk, "", &TimerStop{Entry: a, At: at(198.5)}))
	c = r.calc(a)
	if c.Time == nil || c.Time.Deduction.String() != "0.2" || c.Final() != "8.100" {
		t.Errorf("time %+v final %s", c.Time, c.Final())
	}
	// The head judge applies it by code 73? No: by amount with the suggested reason, then a code from the tables.
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Value: c.Time.Deduction.String(), Reason: c.Time.Reason}))
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Code: "80"})) // choreography table, 0.2
	c = r.calc(a)
	if c.Final() != "7.700" || !strings.Contains(c.Inputs.Adjustments[1].Reason, "80 ") {
		t.Errorf("final %s adjustments %+v", c.Final(), c.Inputs.Adjustments)
	}
	// The time deduction has no code, and the choreography code is of a table no panel claims:
	// both come off the result, and neither off the A score (11.3, D13).
	if hj := c.Result.Components["A"].Marks.HeadJudge; len(hj) != 0 || c.Result.AdjustmentTotal.String() != "0.4" {
		t.Errorf("head judge's panel deductions %+v, adjustment total %s", hj, c.Result.AdjustmentTotal)
	}
	// Reopen the whole C panel: judge 9 revises; the clear confirmation names what goes.
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "C"}))
	r.must(r.as(r.judge(9), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed}}))
	// Reopening the A panel withdraws its judges' Done and leaves their marks (8.8, 11.8).
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A"}))
	if c := r.calc(a); len(c.Inputs.Dones) != 0 || len(c.Inputs.Marks) != 3 || c.Result.Components["A"].Value.String() != "4.9" {
		t.Errorf("after reopening A: %d dones %d marks A=%s", len(c.Inputs.Dones), len(c.Inputs.Marks), c.Result.Components["A"].Value)
	}
	err = r.as(r.head, "", &PanelClear{Entry: a, Panel: "A"})
	rejectedWith(t, err, CodeConfirmation, "3 mark(s)")
	r.must(r.as(r.head, "", &PanelClear{Entry: a, Panel: "A", Confirm: Confirmed}))
	c = r.calc(a)
	// The judges' marks go, and the A score is whole again; the head judge's code 80 is an
	// adjustment of the result and stays.
	if len(c.Inputs.Marks) != 0 || len(c.Inputs.Dones) != 0 || c.Result.Components["A"].Value.String() != "5" || len(c.Inputs.Adjustments) != 2 {
		t.Errorf("after clearing A: %d marks %d dones A=%s", len(c.Inputs.Marks), len(c.Inputs.Dones), c.Result.Components["A"].Value)
	}
	// Publish: of the three A seats, none of them Done, only the one with a mark without a code is a problem (8.5).
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "late", At: at(199)}))
	conf := r.publish(a)
	if len(conf.Problems) != 1 || conf.Problems[0].Message != "Judge 1 (A1) has not given Done; 1 mark(s) without a code" {
		t.Errorf("problems %+v", conf.Problems)
	}
	if conf.Result != "7.800" { // 5 + 2.55 + 0.65 - 0.4
		t.Errorf("result %s", conf.Result)
	}
	// The display lists the deductions of a panel's score, here none (the
	// judges' marks were cleared), apart from the adjustments of the result,
	// here the time deduction and the head judge's choreography code 80 (14.3).
	r.read(func(tx *sql.Tx) error {
		v, err := r.m.BuildDisplayView(tx, r.ring)
		if err != nil {
			return err
		}
		if v.LastResult == nil || len(v.Queue) != 1 {
			t.Fatalf("display view %+v", v)
		}
		for _, dr := range []DisplayResult{*v.LastResult, v.Queue[0]} {
			// The result says which ruleset it is shown by: the event on the floor may be another (14.3).
			if dr.Ruleset.ID != "iwuf-2024" || dr.Ruleset.Version != 2 {
				t.Errorf("display result's ruleset %+v", dr.Ruleset)
			}
			ds, as := dr.Deductions, dr.Adjustments
			if len(ds) != 0 || len(as) != 2 || as[0].Code != "" || as[0].Value != "0.2" || as[0].Reason == "" || as[1].Code != "80" || as[1].Value != "0.2" {
				t.Errorf("display deductions %+v adjustments %+v", ds, as)
			}
		}
		return nil
	})
	// The organizer's standings list the same against the entry, and nothing
	// against an entry without a result (15.8).
	deductions := func() map[string]StandingDeductions {
		var ds map[string]StandingDeductions
		r.read(func(tx *sql.Tx) error {
			var err error
			ds, err = r.m.ResultDeductions(tx)
			return err
		})
		return ds
	}
	ds := deductions()
	if s := ds[a]; len(ds) != 1 || len(s.Deductions) != 0 || len(s.Adjustments) != 2 || s.Adjustments[0].Value != "0.2" || s.Adjustments[1].Code != "80" {
		t.Errorf("standings' deductions %+v", ds)
	}
	// A result under review lists none: its inputs are being changed.
	r.must(r.as(r.head, "", &Reopen{Entry: a, Reason: "protest"}))
	if ds := deductions(); len(ds) != 0 {
		t.Errorf("deductions of a result under review %+v", ds)
	}
	r.verify()
}

func TestDeclarationCorrectionDiscardsChecklists(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed}}))
	err := r.do2(&EntryUpdate{ID: a, Declared: &[]string{"323B+1", "", "", ""}})
	rejectedWith(t, err, CodeConfirmation, "1 checklist(s) were given")
	r.do(&EntryUpdate{ID: a, Declared: &[]string{"323B+1", "", "", ""}, Confirm: Confirmed})
	c := r.calc(a)
	if len(c.Inputs.Checklists) != 0 || c.Result.Declaration == nil || c.Result.Declaration.Elements[0].Code != "323B" {
		t.Errorf("after correction: %d checklists, %+v", len(c.Inputs.Checklists), c.Result.Declaration)
	}
	// An invalid declaration: judges cannot submit, difficulty is zero (9.4).
	r.do(&EntryUpdate{ID: a, Declared: &[]string{}})
	r.must(r.as(r.judge(4), "", &ScoreSubmit{Entry: a, Value: "2.5"}))
	c = r.calc(a)
	if c.Result.DeclarationProblem == nil || c.Result.Components["C"].Value.String() != "0" || c.Final() != "7.500" {
		t.Errorf("without declaration: %+v final %s", c.Result.DeclarationProblem, c.Final())
	}
	err = r.as(r.judge(8), "", &ChecklistSubmit{Entry: a})
	rejectedWith(t, err, CodeRuleset, "no valid declaration")
	r.verify()
}

// A checklist is marked element by element before it is submitted (9.2): the
// marks are kept for the position and are no submission until Submit (9.3).
func TestChecklistMarkedLive(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"] // declared ["312A+324B", "", "", ""]: 312A, 312A+324B, 324B
	r.goTo(a)
	draft := func(want string) {
		t.Helper()
		c := r.calc(a)
		got := ""
		for _, d := range c.Inputs.ChecklistDrafts {
			got += d.Panel + d.Position + fmt.Sprint(d.Outcomes)
		}
		if got != want {
			t.Errorf("checklists in progress %q, want %q", got, want)
		}
	}
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 1, Outcome: engine.Failed}))
	draft("C1[ failed ]")
	if c := r.calc(a); len(c.Inputs.Checklists) != 0 || len(c.Result.Missing) == 0 {
		t.Errorf("a mark counted as a submission: %d checklists, missing %v", len(c.Inputs.Checklists), c.Result.Missing)
	}
	err := r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 3, Outcome: engine.Failed})
	rejectedWith(t, err, CodeInvalid, "elements 0 to 2")
	err = r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 0, Outcome: engine.Mismatch})
	rejectedWith(t, err, CodeInvalid, "mismatch applies to connections")
	err = r.as(r.judge(4), "", &ChecklistMark{Entry: a, Element: 0, Outcome: engine.Confirmed})
	rejectedWith(t, err, "not-entitled", "takes scores, not checklists")
	// Changed until submitting: back to untouched, and another element.
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 1}))
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 0, Outcome: engine.Failed}))
	r.must(r.as(r.judge(9), "", &ChecklistMark{Entry: a, Element: 2, Outcome: engine.Confirmed}))
	draft("C1[failed  ]C2[  confirmed]")
	// 324B is not marked yet, so there is nothing to submit (9.3).
	err = r.as(r.judge(8), "", &ChecklistSubmit{Entry: a})
	rejectedWith(t, err, CodeInvalid, "element 3 (324B) is not marked")
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 2, Outcome: engine.Confirmed}))
	// Submit without outcomes takes the checklist as marked; the marks are then the submission.
	// The connection out of the failed 312A is submitted as failed with it (9.2, D3).
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a}))
	draft("C2[  confirmed]")
	c := r.calc(a)
	if len(c.Inputs.Checklists) != 1 || fmt.Sprint(c.Inputs.Checklists[0].Outcomes) != "[failed failed confirmed]" {
		t.Errorf("submitted %+v", c.Inputs.Checklists)
	}
	err = r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 0, Outcome: engine.Confirmed})
	rejectedWith(t, err, CodeWrongState, "already submitted")
	// After a reopen marking goes on from the judge's own marks, the connection as it was left; what was
	// submitted stays on record as it was until the next Submit supersedes it (7.6).
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "C", Position: "1"}))
	draft("C1[failed  confirmed]C2[  confirmed]")
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 2, Outcome: engine.Failed}))
	draft("C1[failed  failed]C2[  confirmed]")
	if c := r.calc(a); fmt.Sprint(c.Inputs.Checklists[0].Outcomes) != "[failed failed confirmed]" {
		t.Errorf("the submitted checklist changed before Submit: %+v", c.Inputs.Checklists)
	}
	// A declaration correction warns of and discards marks as it does submissions (9.5).
	err = r.do2(&EntryUpdate{ID: a, Declared: &[]string{"323B+1", "", "", ""}})
	rejectedWith(t, err, CodeConfirmation, "2 checklist(s) were given or begun")
	// A clear for a re-judge takes them too (11.8).
	r.must(r.as(r.head, "", &PanelClear{Entry: a, Panel: "C", Confirm: Confirmed}))
	draft("")
	r.must(r.as(r.judge(10), "", &ChecklistMark{Entry: a, Element: 0, Outcome: engine.Failed}))
	r.do(&EntryUpdate{ID: a, Declared: &[]string{"323B+1", "", "", ""}, Confirm: Confirmed})
	draft("")
	r.verify()
}

// The marks of a checklist count as they are made (9.2): each changes the C
// score and the result at once, Submit and a reopen change neither, and a
// position is a problem of the publish confirmation only while elements are
// unmarked (11.5).
func TestChecklistMarksCountAtOnce(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"] // 0: 312A (0.2), 1: 312A+324B (0.15), 2: 324B (0.3)
	r.goTo(a)
	mark := func(judge, element int, o engine.Outcome) {
		t.Helper()
		r.must(r.as(r.judge(judge), "", &ChecklistMark{Entry: a, Element: element, Outcome: o}))
	}
	// submitted is which C seats the head judge's view says have submitted (11.2).
	submitted := func(step, want string) {
		t.Helper()
		head := r.seats["Head judge"]
		r.read(func(tx *sql.Tx) error {
			view, err := r.m.BuildRingView(tx, r.ring, Viewer{Seat: &head})
			if err != nil {
				return err
			}
			var got []string
			for _, s := range view.Seats {
				if s.Submitted && strings.HasPrefix(s.Position, "C") {
					got = append(got, s.Position)
				}
			}
			if strings.Join(got, " ") != want {
				t.Errorf("%s: %v have submitted, want %q", step, got, want)
			}
			return nil
		})
	}
	check := func(step, c, final string) {
		t.Helper()
		calc := r.calc(a)
		if got := calc.Result.Components["C"].Value.String(); got != c || calc.Final() != final {
			t.Errorf("%s: C = %s, result %q; want %s and %q\n%s", step, got, calc.Final(), c, final, strings.Join(calc.Result.Explain(calc.Def), "\n"))
		}
	}
	problems := func(step string, want ...string) {
		t.Helper()
		var got []string
		r.read(func(tx *sql.Tx) error {
			calc, err := r.m.Calculate(tx, a)
			if err != nil {
				return err
			}
			list, err := PublishProblems(tx, calc)
			for _, p := range list {
				if strings.HasPrefix(p.Position, "C") {
					got = append(got, p.Message)
				}
			}
			return err
		})
		if strings.Join(got, "; ") != strings.Join(want, "; ") {
			t.Errorf("%s: problems %q, want %q", step, got, want)
		}
	}
	// Layout: judges 4-7 are B1-B4, 8-10 C1-C3.
	check("nothing marked", "0", "")
	problems("nothing marked", "Judge 8 (C1) has not marked 3 element(s)", "Judge 9 (C2) has not marked 3 element(s)", "Judge 10 (C3) has not marked 3 element(s)")
	r.must(r.as(r.judge(4), "", &ScoreSubmit{Entry: a, Value: "2.5"}))
	mark(8, 0, engine.Confirmed)
	check("one judge confirms 312A", "0", "7.500")
	mark(9, 0, engine.Confirmed)
	check("two confirm 312A", "0.2", "7.700")
	mark(8, 1, engine.Confirmed)
	mark(9, 1, engine.Confirmed)
	check("two confirm the connection, which waits for 324B", "0.2", "7.700")
	submitted("324B unmarked", "")
	mark(8, 2, engine.Confirmed)
	mark(9, 2, engine.Confirmed)
	check("two confirm 324B", "0.65", "8.150")
	submitted("two have marked every element", "C1 C2")
	// C1 fails 324B instead, and with it the connection C1 had confirmed (D3).
	mark(8, 2, engine.Failed)
	check("C1 changes 324B to failed", "0.2", "7.700")
	mark(10, 2, engine.Confirmed)
	check("C3 confirms 324B", "0.5", "8.000")
	mark(10, 1, engine.Confirmed)
	check("C3 confirms the connection", "0.65", "8.150")
	problems("only C3 lacks a mark", "Judge 10 (C3) has not marked 1 element(s)")

	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a}))
	check("C1 submits", "0.65", "8.150")
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "C", Position: "1"}))
	check("C1 is reopened", "0.65", "8.150")
	submitted("C1 is reopened, and its marks stay", "C1 C2")
	mark(8, 0, engine.Untouched)
	submitted("C1 takes a mark off", "C2")
	// The marks count and not the submission that was reopened.
	mark(8, 0, engine.Failed)
	mark(9, 0, engine.Failed)
	check("312A failed by two after the reopen", "0.3", "7.800")
	mark(8, 0, engine.Confirmed)
	mark(9, 0, engine.Confirmed)
	check("and confirmed again", "0.65", "8.150")
	problems("as before the reopen", "Judge 10 (C3) has not marked 1 element(s)")
	mark(10, 0, engine.Confirmed)
	problems("every element marked, nothing submitted")

	// The published result is found again from the marks it was made of (14.3).
	if conf := r.publish(a); conf.Result != "8.150" {
		t.Errorf("published %s", conf.Result)
	}
	r.read(func(tx *sql.Tx) error {
		rec, err := LatestResult(tx, a)
		if err != nil {
			return err
		}
		if calc := r.m.publishedCalculation(tx, rec); calc == nil {
			t.Error("the published result is not what its inputs give")
		} else if confirmed, unmarked := calc.ChecklistMarks("C", "1"); confirmed != 1 || unmarked != 0 {
			t.Errorf("C1's sheet counted with %d confirmed and %d unmarked", confirmed, unmarked)
		}
		return nil
	})
	r.verify()
}

// The head judge reopens a timed-marks position, or the whole panel, for
// resubmission (8.8, 11.8): the position's Done is withdrawn, so that the
// seat counts as not submitted until its judge gives Done again; its marks
// and their codes stay, and are editable again (8.3).
func TestReopenTimedMarksWithdrawsDone(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	// Layout: judges 1-3 are A1-A3, 4-7 B1-B4, 8-10 C1-C3. Each A judge marks
	// and gives Done; a B judge scores and a C judge submits a checklist.
	for n := 1; n <= 3; n++ {
		r.must(r.as(r.judge(n), "", &MarkAdd{Entry: a, Mark: "m1", At: at(float64(10 + n)), Code: "10"}))
		r.must(r.as(r.judge(n), "", &MarksDone{Entry: a}))
	}
	r.must(r.as(r.judge(4), "", &ScoreSubmit{Entry: a, Value: "2.5"}))
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed}}))

	head := r.seats["Head judge"]
	// check compares the positions that gave Done with what every reader of
	// them says: the routine's inputs, the head judge's seats (11.2) and each A
	// judge's own view. The marks are there throughout, all with a code, so that
	// no position is a problem of the publish confirmation (8.5).
	check := func(step, want string) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			dones, err := currentDones(tx, ofRoutine, a)
			if err != nil {
				return err
			}
			got := ""
			for _, d := range dones {
				got += d.Panel + d.Position + " "
			}
			if got != want {
				t.Errorf("%s: Done given by %q, want %q", step, got, want)
			}
			view, err := r.m.BuildRingView(tx, r.ring, Viewer{Seat: &head})
			if err != nil {
				return err
			}
			submitted := ""
			for _, s := range view.Seats {
				if s.Submitted && strings.HasPrefix(s.Position, "A") {
					submitted += s.Position + " "
				}
			}
			for _, p := range view.Current[0].Problems {
				if strings.HasPrefix(p.Position, "A") {
					t.Errorf("%s: problem %q", step, p.Message)
				}
			}
			if submitted != want {
				t.Errorf("%s: seats submitted %q, want %q", step, submitted, want)
			}
			for n := 1; n <= 3; n++ {
				seat := r.seats[fmt.Sprintf("Judge %d", n)]
				own, err := r.m.BuildRingView(tx, r.ring, Viewer{Seat: &seat})
				if err != nil {
					return err
				}
				in := own.Current[0].Inputs
				if done := len(in.Dones) == 1; done != strings.Contains(want, own.Position) {
					t.Errorf("%s: %s sees its Done as %v", step, own.Position, done)
				}
				if len(in.Marks) != 1 || in.Marks[0].Code != "10" || in.Marks[0].At != at(float64(10+n)) {
					t.Errorf("%s: %s's marks %+v", step, own.Position, in.Marks)
				}
			}
			return nil
		})
		// The marks count toward the result whether or not Done stands (8.5).
		if c := r.calc(a); len(c.Inputs.Marks) != 3 || c.Result.Components["A"].Value.String() != "4.9" {
			t.Errorf("%s: %d marks, A = %s", step, len(c.Inputs.Marks), c.Result.Components["A"].Value)
		}
	}
	check("all Done", "A1 A2 A3 ")

	// Only the head judge reopens.
	err := r.as(r.judge(2), "", &PanelReopen{Entry: a, Panel: "A", Position: "2"})
	rejectedWith(t, err, "not-entitled", "may not reopen a panel")
	err = r.as(r.judge(4), "", &PanelReopen{Entry: a, Panel: "A"})
	rejectedWith(t, err, "not-entitled", "may not reopen a panel")
	err = r.as(r.tk, "", &PanelReopen{Entry: a, Panel: "A", Position: "2"})
	rejectedWith(t, err, "not-entitled", "may not reopen a panel")
	err = r.as(r.head, "", &PanelReopen{Entry: a, Panel: "Z", Position: "2"})
	rejectedWith(t, err, CodeNotFound, "no such panel")
	check("after the refusals", "A1 A2 A3 ")

	// One position: A2's Done goes, the others' stand.
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A", Position: "2"}))
	check("A2 reopened", "A1 A3 ")
	// A position that has not given Done: accepted, and nothing changes.
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A", Position: "2"}))
	check("A2 reopened twice", "A1 A3 ")
	// The marks are the judge's to change as before (8.3), and Done is given again.
	r.must(r.as(r.judge(2), "", &MarkCode{Entry: a, Mark: "m1", Code: "20"}))
	r.must(r.as(r.judge(2), "", &MarkCode{Entry: a, Mark: "m1", Code: "10"}))
	r.must(r.as(r.judge(2), "", &MarksDone{Entry: a}))
	check("A2 Done again", "A1 A2 A3 ")

	// The whole panel: every position's Done goes, and no other panel is touched.
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A"}))
	check("A reopened", "")
	c := r.calc(a)
	if len(c.Inputs.Scores) != 1 || c.Inputs.Scores[0].Reopened || len(c.Inputs.Checklists) != 1 || c.Inputs.Checklists[0].Reopened {
		t.Errorf("reopening A touched another panel: %+v %+v", c.Inputs.Scores, c.Inputs.Checklists)
	}
	err = r.as(r.judge(4), "", &ScoreSubmit{Entry: a, Value: "2.6"})
	rejectedWith(t, err, CodeWrongState, "already submitted")
	for n := 1; n <= 3; n++ {
		r.must(r.as(r.judge(n), "", &MarksDone{Entry: a}))
	}
	check("all Done again", "A1 A2 A3 ")

	// A published routine takes no reopen of a panel, as it takes no input (5.2).
	r.publish(a)
	err = r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A", Position: "1"})
	rejectedWith(t, err, CodeWrongState, "published")
	// Replay withdraws each Done where the log does.
	r.verify()
}

// A judge who fails a difficulty technique thereby fails the connections
// beside it (9.2, D3): the checklist in progress keeps what the judge set,
// the submitted checklist carries the forced failures, and such a connection
// is the one element that may be submitted without a mark (9.3).
func TestFailedTechniqueFailsItsConnections(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	// 0: 312A, 1: 312A+323B, 2: 323B, 3: 323B+1.
	r.do(&EntryUpdate{ID: a, Declared: &[]string{"312A+323B+1", "", "", ""}})
	r.goTo(a)
	draft := func(position string) string {
		t.Helper()
		for _, d := range r.calc(a).Inputs.ChecklistDrafts {
			if d.Position == position {
				return fmt.Sprint(d.Outcomes)
			}
		}
		return ""
	}
	submitted := func(position string) string {
		t.Helper()
		for _, cl := range r.calc(a).Inputs.Checklists {
			if cl.Position == position {
				return fmt.Sprint(cl.Outcomes)
			}
		}
		return ""
	}

	// Layout: judges 8-10 are C1-C3. C1 confirms the landing, then fails 323B:
	// the checklist in progress is what the judge set, with nothing forced.
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 3, Outcome: engine.Confirmed}))
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 2, Outcome: engine.Failed}))
	if got := draft("1"); got != "[  failed confirmed]" {
		t.Errorf("checklist in progress %s", got)
	}
	// Taking the failure back gives the landing back as the judge left it.
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 2}))
	if got := draft("1"); got != "[   confirmed]" {
		t.Errorf("checklist in progress after taking the failure back %s", got)
	}
	// C1 fails 323B again and leaves the landing untouched. 312A still needs a
	// mark; the two connections beside 323B do not, and are submitted as failed.
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 3}))
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 2, Outcome: engine.Failed}))
	if got := draft("1"); got != "[  failed ]" {
		t.Errorf("checklist in progress before Submit %s", got)
	}
	err := r.as(r.judge(8), "", &ChecklistSubmit{Entry: a})
	rejectedWith(t, err, CodeInvalid, "element 1 (312A) is not marked")
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 0, Outcome: engine.Confirmed}))
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a}))
	if got := submitted("1"); got != "[confirmed failed failed failed]" {
		t.Errorf("C1 submitted %s", got)
	}
	// C2 confirms 323B and fails its landing: a failed connection fails
	// nothing else. C3 confirms everything.
	r.must(r.as(r.judge(9), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed, engine.Failed}}))
	r.must(r.as(r.judge(10), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed, engine.Confirmed}}))
	if got := submitted("2") + submitted("3"); got != "[confirmed confirmed confirmed failed][confirmed confirmed confirmed confirmed]" {
		t.Errorf("C2 and C3 submitted %s", got)
	}
	// 323B stands, confirmed by C2 and C3. Its landing has one confirmation,
	// C3's, and does not earn: C1's failed with the technique. The connection
	// into 323B stands on C2 and C3.
	c := r.calc(a)
	els := c.Result.Components["C"].Elements.Elements
	status := ""
	for _, e := range els {
		status += fmt.Sprintf("%s:%s:%d ", e.Code, e.Status, e.Confirmations)
	}
	if status != "312A:confirmed:3 312A+323B:confirmed:2 323B:confirmed:2 323B+1:failed:1 " {
		t.Errorf("elements %s", status)
	}
	if f := els[3].Findings[0]; f.Given != engine.Failed {
		t.Errorf("C1's finding on the landing %+v", f)
	}
	want := els[0].Declared.Add(els[1].Declared).Add(els[2].Declared)
	if got := c.Result.Components["C"].Value; !got.Equal(want) || els[3].Earned.Sign() != 0 || els[3].Declared.Sign() <= 0 {
		t.Errorf("C = %s, want %s; the landing earned %s of %s", got, want, els[3].Earned, els[3].Declared)
	}

	// Submitted with outcomes, as on a position's behalf, the same holds; a
	// mismatch beside a failed technique is a failure too.
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "C", Position: "3"}))
	r.must(r.as(r.judge(10), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Failed, engine.Mismatch, engine.Confirmed, engine.Mismatch}}))
	if got := submitted("3"); got != "[failed failed confirmed mismatch]" {
		t.Errorf("C3 resubmitted %s", got)
	}
	// Replay stores each payload as it was logged.
	r.verify()
}

// A checklist is submitted only when every element is marked (9.3), whether
// its outcomes are sent or are the marks the server holds.
func TestChecklistSubmittedOnlyWhenMarked(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"] // 0: 312A, 1: 312A+324B, 2: 324B
	r.goTo(a)
	for _, outcomes := range [][]engine.Outcome{
		nil,
		{engine.Untouched, engine.Confirmed, engine.Confirmed},
		{engine.Confirmed, engine.Untouched, engine.Confirmed},
		// The connection fails with 312A; 324B is still the judge's to mark.
		{engine.Failed, engine.Untouched, engine.Untouched},
	} {
		err := r.as(r.judge(8), "", &ChecklistSubmit{Entry: a, Outcomes: outcomes})
		rejectedWith(t, err, CodeInvalid, "is not marked")
	}
	if n := len(r.calc(a).Inputs.Checklists); n != 0 {
		t.Errorf("%d checklists after the refusals", n)
	}
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Untouched, engine.Failed}}))
	if got := fmt.Sprint(r.calc(a).Inputs.Checklists[0].Outcomes); got != "[confirmed failed failed]" {
		t.Errorf("submitted %s", got)
	}
	r.verify()
}

// The judge's own marks outlast a submission (9.6): a connection failed with
// its technique has the judge's mark again after a reopen, so that it stands
// once the technique is set otherwise. Until the reopen nobody is shown a
// checklist in progress beside the submitted one (11.15).
func TestOwnMarksOutlastASubmission(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"] // 0: 312A, 1: 312A+324B, 2: 324B
	r.goTo(a)
	head, c1 := r.seats["Head judge"], r.seats["Judge 8"]
	drafts := func(step, want string) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			for who, v := range map[string]Viewer{"head judge": {Seat: &head}, "C1": {Seat: &c1}} {
				view, err := r.m.BuildRingView(tx, r.ring, v)
				if err != nil {
					return err
				}
				got := ""
				for _, d := range view.Current[0].Inputs.ChecklistDrafts {
					got += fmt.Sprint(d.Outcomes)
				}
				if got != want {
					t.Errorf("%s: the %s sees the checklist in progress %q, want %q", step, who, got, want)
				}
			}
			return nil
		})
	}
	reopen := func() { r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "C", Position: "1"})) }

	// What a client sends as the marks is not taken: the server fills them.
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a,
		Outcomes: []engine.Outcome{engine.Failed, engine.Confirmed, engine.Confirmed},
		Marked:   []engine.Outcome{engine.Failed}}))
	drafts("submitted", "")
	reopen()
	drafts("reopened", "[failed confirmed confirmed]")
	// Submitted again without outcomes: the marks held are the submission, and stay.
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a}))
	if got := fmt.Sprint(r.calc(a).Inputs.Checklists[0].Outcomes); got != "[failed failed confirmed]" {
		t.Errorf("submitted again %s", got)
	}
	drafts("submitted again", "")
	reopen()
	drafts("reopened again", "[failed confirmed confirmed]")
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 0, Outcome: engine.Confirmed}))
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a}))
	if got := fmt.Sprint(r.calc(a).Inputs.Checklists[0].Outcomes); got != "[confirmed confirmed confirmed]" {
		t.Errorf("submitted with 312A confirmed %s", got)
	}
	r.verify()
}

// A declaration whose sections are all empty has no element to mark. Its
// checklist is submitted and reopened like any other, and the marks kept are an
// empty list, which the application reads, and not null.
func TestChecklistOfAnEmptySheet(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.do(&EntryUpdate{ID: a, Declared: &[]string{"", "", "", ""}})
	r.goTo(a)
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{}}))
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "C", Position: "1"}))
	if d := r.calc(a).Inputs.ChecklistDrafts; len(d) != 1 || d[0].Outcomes == nil || len(d[0].Outcomes) != 0 {
		t.Errorf("checklists in progress %+v", d)
	}
	r.verify()
}

// The checklist view names, for each connection, the techniques whose
// failure fails it (9.2, D3), for the checklist judge, the head judge and the
// organizer, where the ruleset makes connections depend on techniques.
func TestDeclarationNamesWhatFailsAConnection(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	// 0: 312A, 1: 312A+323B, 2: 323B, 3: 323B+1.
	r.do(&EntryUpdate{ID: a, Declared: &[]string{"312A+323B+1", "", "", ""}})
	r.goTo(a)
	declaration := func(v Viewer) []ViewElement {
		t.Helper()
		var els []ViewElement
		r.read(func(tx *sql.Tx) error {
			view, err := r.m.BuildRingView(tx, r.ring, v)
			if err != nil {
				return err
			}
			els = view.Current[0].Declaration
			return nil
		})
		return els
	}
	head, c1, a1 := r.seats["Head judge"], r.seats["Judge 8"], r.seats["Judge 1"]
	for who, v := range map[string]Viewer{"head judge": {Seat: &head}, "organizer": {Organizer: true}, "C1": {Seat: &c1}} {
		got := ""
		for _, e := range declaration(v) {
			got += fmt.Sprintf("%s%v ", e.Code, e.FailsWith)
		}
		if got != "312A[] 312A+323B[0 2] 323B[] 323B+1[2] " {
			t.Errorf("%s: %s", who, got)
		}
	}
	if els := declaration(Viewer{Seat: &a1}); els != nil {
		t.Errorf("a judge of the A panel is sent the declaration %+v", els)
	}
	// As it is sent: a technique carries no fails_with at all.
	els := declaration(Viewer{Seat: &c1})
	sent, err := json.Marshal([]ViewElement{els[2], els[3]})
	r.must(err)
	if s := string(sent); strings.Count(s, "fails_with") != 1 || !strings.HasSuffix(s, `"fails_with":[2]}]`) {
		t.Errorf("sent %s", s)
	}

	// Rules are data: the dependency is the capped-sum step's parameter, on a
	// checklist panel. Without it no element names any, and nothing is forced.
	decl, def := r.calc(a).Result.Declaration, r.calc(a).Def
	panel := *def.Panel("C")
	if !connectionsFailWithTechniques(&panel) || checklistPanel(def) == nil || checklistPanel(def).ID != "C" {
		t.Fatalf("the IWUF C panel does not make connections depend on techniques")
	}
	if connectionsFailWithTechniques(nil) || connectionsFailWithTechniques(def.Panel("A")) || connectionsFailWithTechniques(def.Panel("B")) {
		t.Error("a panel that takes no checklists has the dependency")
	}
	off := false
	panel.Aggregation = append([]ruleset.Aggregation(nil), panel.Aggregation...)
	for i := range panel.Aggregation {
		if panel.Aggregation[i].Kind == ruleset.AggCappedSum {
			panel.Aggregation[i].ConnectionDependsOnTechniques = &off
		}
	}
	if connectionsFailWithTechniques(&panel) {
		t.Error("the dependency holds with the parameter false")
	}
	for _, e := range viewElements(decl, &panel) {
		if e.FailsWith != nil {
			t.Errorf("%s names %v without the dependency", e.Code, e.FailsWith)
		}
	}
	for _, e := range viewElements(decl, nil) {
		if e.FailsWith != nil {
			t.Errorf("%s names %v without a checklist panel", e.Code, e.FailsWith)
		}
	}
}

// do2 submits as the organizer and returns the error.
func (r *ringFixture) do2(c Command) error {
	return r.as(store.Actor{Kind: store.ActorUser, ID: "organizer"}, "", c)
}

func TestReopenAndRepublish(t *testing.T) {
	r := newRing(t)
	d := r.entries["d"]
	r.goTo(d)
	for i := 1; i <= 4; i++ {
		r.must(r.as(r.judge(i), "", &ScoreSubmit{Entry: d, Value: "8.5"}))
	}
	r.publish(d)
	// Reopen needs a reason, the current routine, a published one, and the head judge or organizer.
	err := r.as(r.head, "", &Reopen{Entry: d})
	rejectedWith(t, err, CodeInvalid, "reason is required")
	err = r.as(r.head, "", &Reopen{Entry: r.entries["e"], Reason: "x"})
	rejectedWith(t, err, CodeWrongState, "only the ring's current routine")
	if err := r.as(r.judge(1), "", &Reopen{Entry: d, Reason: "x"}); err == nil {
		t.Error("a judge reopened")
	}
	r.must(r.do2(&Reopen{Entry: d, Reason: "Judge 2 typed 8.5 for 9.5"}))
	err = r.do2(&Reopen{Entry: d, Reason: "again"})
	rejectedWith(t, err, CodeWrongState, "not published")
	r.read(func(tx *sql.Tx) error {
		rt, _ := GetRoutine(tx, d)
		res, _ := LatestResult(tx, d)
		if rt.State != RoutineScoring || !rt.Review || rt.Attempt != 2 || res.Status != ResultUnderReview || res.Reason != "Judge 2 typed 8.5 for 9.5" {
			t.Errorf("reopened %+v %+v", rt, res)
		}
		return nil
	})
	// It takes inputs like any unpublished routine (12.3): reopen judge 2's
	// position, correct it on the position's behalf, republish.
	r.must(r.as(r.head, "", &PanelReopen{Entry: d, Panel: "score", Position: "2"}))
	r.must(r.as(r.head, "", &ScoreSubmit{Entry: d, Panel: "score", Position: "2", Value: "9.5"}))
	conf := r.publish(d)
	if conf.Result != "8.75" {
		t.Errorf("republished %s", conf.Result)
	}
	// A review that changes nothing still ends in a new, equal record (12.4).
	r.must(r.do2(&Reopen{Entry: d, Reason: "protest reviewed"}))
	r.publish(d)
	r.read(func(tx *sql.Tx) error {
		rs, _ := ListResults(tx, d)
		if len(rs) != 3 || rs[0].Status != ResultSuperseded || rs[1].Status != ResultSuperseded || rs[2].Status != ResultOfficial || rs[1].Value != rs[2].Value || rs[2].Seq != 3 {
			t.Errorf("results %+v", rs)
		}
		rt, _ := GetRoutine(tx, d)
		if rt.State != RoutinePublished || rt.Review {
			t.Errorf("routine %+v", rt)
		}
		return nil
	})
	r.verify()
}

// Deduction codes are taken in either case and recorded as the ruleset
// writes them, for a judge's marks and the head judge's adjustments alike.
func TestDeductionCodesIgnoreCase(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m1", At: at(12), Code: "70a"}))
	r.must(r.as(r.judge(2), "", &MarkAdd{Entry: a, Mark: "m1", At: at(13)}))
	r.must(r.as(r.judge(2), "", &MarkCode{Entry: a, Mark: "m1", Code: "70A"}))
	r.must(r.as(r.judge(3), "", &MarkAdd{Entry: a, Mark: "m1", At: at(13.5)}))
	r.must(r.as(r.judge(3), "", &MarkCode{Entry: a, Mark: "m1", Code: " 70a "}))
	err := r.as(r.judge(3), "", &MarkCode{Entry: a, Mark: "m1", Code: "70z"})
	rejectedWith(t, err, CodeInvalid, "70z")
	c := r.calc(a)
	for _, m := range c.Inputs.Marks {
		if m.Code != "70A" {
			t.Errorf("mark %s recorded with code %q", m.ID, m.Code)
		}
	}
	if groups := c.Result.Components["A"].Marks.Groups; len(groups) != 1 || !groups[0].Stands || len(groups[0].Marks) != 3 {
		t.Errorf("groups %+v", groups)
	}
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Code: "70b"}))
	c = r.calc(a)
	if adj := c.Inputs.Adjustments; len(adj) != 1 || adj[0].Code != "70B" || !strings.HasPrefix(adj[0].Reason, "70B ") {
		t.Errorf("adjustments %+v", adj)
	}
	// A code of the A panel's table is a deduction of the A score, on the head
	// judge's authority alone, and not an adjustment of the result (11.3).
	m := c.Result.Components["A"].Marks
	if len(m.HeadJudge) != 1 || m.HeadJudge[0].Code != "70B" || !c.Result.AdjustmentTotal.IsZero() {
		t.Fatalf("head judge's deductions %+v, adjustment total %s", m.HeadJudge, c.Result.AdjustmentTotal)
	}
	if want := m.Base.Sub(m.Groups[0].Value).Sub(m.HeadJudge[0].Value); !m.Value.Equal(want) || !m.Deductions.Equal(m.Base.Sub(want)) {
		t.Errorf("A = %s with %s in deductions, want %s", m.Value, m.Deductions, want)
	}
	// The head judge's time graph names it apart from the agreed deductions (11.14).
	if tl := markTimelines(c); len(tl) != 1 || len(tl[0].Deductions) != 1 || len(tl[0].HeadJudge) != 1 || tl[0].HeadJudge[0].Code != "70B" {
		t.Errorf("timelines %+v", tl)
	}
}

// A routine's adjustments, and an event's, are reached by the index of their
// entries: read without it they cost as much as the day has adjustments, for
// every view of every ring (22.3).
func TestAdjustmentsAreReadByTheirEntry(t *testing.T) {
	r := newRing(t)
	r.read(func(tx *sql.Tx) error {
		for name, of := range map[string]string{"a routine's": ofRoutine, "an event's": ofEvent} {
			steps, err := queryPlan(tx, adjustmentsQuery(of), "x")
			if err != nil {
				return err
			}
			if !strings.Contains(steps, "SEARCH adjustments USING INDEX adjustments_entry") {
				t.Errorf("the plan for %s adjustments:\n%s", name, steps)
			}
		}
		return nil
	})
}
