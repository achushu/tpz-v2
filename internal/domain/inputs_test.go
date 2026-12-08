package domain

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"tpz/internal/engine"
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
	rejectedWith(t, err, CodeStale, "the result is now 8.63")
	r.must(r.as(r.head, "", &Publish{Entry: d, Result: "8.63", Confirm: Confirmed, At: at(4)}))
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
	// Judge 1 changes a mark after Done: the seat counts as not submitted again.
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
	r.must(r.as(r.judge(10), "", &ChecklistSubmit{Entry: a})) // untouched: all confirmed (D6)
	err = r.as(r.judge(10), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Failed, engine.Failed, engine.Failed}})
	rejectedWith(t, err, CodeWrongState, "already submitted")
	c = r.calc(a)
	if c.Result.Components["C"].Value.String() != "0.65" || c.Result.Components["B"].Value.String() != "2.55" {
		t.Errorf("C = %s, B = %s", c.Result.Components["C"].Value, c.Result.Components["B"].Value)
	}
	// 4.9 + 2.55 + 0.65 = 8.10
	if c.Final() != "8.10" {
		t.Errorf("final %s: %v", c.Final(), c.Result.Explain(c.Def))
	}
	// Time: 1m20s–1m35s for changquan; 1m38.5s is 3.5 s over: two periods, 0.2 offered, not applied (6.7).
	r.must(r.as(r.tk, "", &TimerStart{Entry: a, At: at(100)}))
	r.must(r.as(r.tk, "", &TimerStop{Entry: a, At: at(198.5)}))
	c = r.calc(a)
	if c.Time == nil || c.Time.Deduction.String() != "0.2" || c.Final() != "8.10" {
		t.Errorf("time %+v final %s", c.Time, c.Final())
	}
	// The head judge applies it by code 73? No: by amount with the suggested reason, then a code from the tables.
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Value: c.Time.Deduction.String(), Reason: c.Time.Reason}))
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Code: "80"})) // choreography table, 0.2
	c = r.calc(a)
	if c.Final() != "7.70" || !strings.Contains(c.Inputs.Adjustments[1].Reason, "80 ") {
		t.Errorf("final %s adjustments %+v", c.Final(), c.Inputs.Adjustments)
	}
	// The time deduction has no code and comes off the result; the choreography code is of a table
	// the A panel names in head-judge-codes, so it comes off the A score (11.3).
	if hj := c.Result.Components["A"].Marks.HeadJudge; len(hj) != 1 || hj[0].Code != "80" || c.Result.AdjustmentTotal.String() != "0.2" {
		t.Errorf("head judge's panel deductions %+v, adjustment total %s", hj, c.Result.AdjustmentTotal)
	}
	// Reopen the whole C panel: judge 9 revises; the clear confirmation names what goes.
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "C"}))
	r.must(r.as(r.judge(9), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed}}))
	err = r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A"})
	rejectedWith(t, err, CodeWrongState, "stay editable")
	err = r.as(r.head, "", &PanelClear{Entry: a, Panel: "A"})
	rejectedWith(t, err, CodeConfirmation, "3 mark(s)")
	r.must(r.as(r.head, "", &PanelClear{Entry: a, Panel: "A", Confirm: Confirmed}))
	c = r.calc(a)
	// The judges' marks go; the head judge's code 80 is an adjustment of theirs and stays (5.0 − 0.2).
	if len(c.Inputs.Marks) != 0 || len(c.Inputs.Dones) != 0 || c.Result.Components["A"].Value.String() != "4.8" {
		t.Errorf("after clearing A: %d marks %d dones A=%s", len(c.Inputs.Marks), len(c.Inputs.Dones), c.Result.Components["A"].Value)
	}
	// Publish: problems name the three A seats (not Done, every mark coded) and nothing else.
	conf := r.publish(a)
	if len(conf.Problems) != 3 || !strings.Contains(conf.Problems[0].Message, "Judge 1 (A1) has not given Done") {
		t.Errorf("problems %+v", conf.Problems)
	}
	if conf.Result != "7.80" { // 5 + 2.55 + 0.65 - 0.4
		t.Errorf("result %s", conf.Result)
	}
	// The display lists the deductions of a panel's score, here the head
	// judge's code 80 on the A panel (the judges' marks were cleared), apart
	// from the adjustments of the result, here the time deduction (14.3).
	r.read(func(tx *sql.Tx) error {
		v, err := r.m.BuildDisplayView(tx, r.ring)
		if err != nil {
			return err
		}
		if v.LastResult == nil || len(v.Queue) != 1 {
			t.Fatalf("display view %+v", v)
		}
		for _, dr := range []DisplayResult{*v.LastResult, v.Queue[0]} {
			ds, as := dr.Deductions, dr.Adjustments
			if len(ds) != 1 || ds[0].Panel != "A" || ds[0].Code != "80" || len(as) != 1 || as[0].Code != "" || as[0].Value != "0.2" || as[0].Reason == "" {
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
	if s := ds[a]; len(ds) != 1 || len(s.Deductions) != 1 || s.Deductions[0].Panel != "A" || s.Deductions[0].Code != "80" || len(s.Adjustments) != 1 || s.Adjustments[0].Value != "0.2" {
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
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a}))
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
	if c.Result.DeclarationProblem == nil || c.Result.Components["C"].Value.String() != "0" || c.Final() != "7.50" {
		t.Errorf("without declaration: %+v final %s", c.Result.DeclarationProblem, c.Final())
	}
	err = r.as(r.judge(8), "", &ChecklistSubmit{Entry: a})
	rejectedWith(t, err, CodeRuleset, "no valid declaration")
	r.verify()
}

// A checklist is marked element by element before it is submitted (9.2): the
// marks are kept for the position and count for nothing until Submit (9.3).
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
	// Submit without outcomes takes the checklist as marked; the marks are then the submission.
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a}))
	draft("C2[  confirmed]")
	c := r.calc(a)
	if len(c.Inputs.Checklists) != 1 || fmt.Sprint(c.Inputs.Checklists[0].Outcomes) != "[failed  ]" {
		t.Errorf("submitted %+v", c.Inputs.Checklists)
	}
	err = r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 0, Outcome: engine.Confirmed})
	rejectedWith(t, err, CodeWrongState, "already submitted")
	// After a reopen marking goes on from what was submitted, which stands until the next Submit.
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "C", Position: "1"}))
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 2, Outcome: engine.Failed}))
	draft("C1[failed  failed]C2[  confirmed]")
	if c := r.calc(a); fmt.Sprint(c.Inputs.Checklists[0].Outcomes) != "[failed  ]" {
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
