package domain

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"tpz/internal/engine"
)

func (r *ringFixture) display() *DisplayView {
	r.t.Helper()
	var v *DisplayView
	r.read(func(tx *sql.Tx) error {
		var err error
		v, err = r.m.BuildDisplayView(tx, r.ring)
		return err
	})
	return v
}

// queued finds an entry's result in the display's queue.
func queued(t *testing.T, v *DisplayView, entry string) DisplayResult {
	t.Helper()
	for _, q := range v.Queue {
		if q.EntryID == entry {
			return q
		}
	}
	t.Fatalf("no result of %s in the queue %+v", entry, v.Queue)
	return DisplayResult{}
}

// scoreValues writes scores in the order given, a dropped one in brackets.
func scoreValues(scores []DisplayScore) string {
	var out []string
	for _, s := range scores {
		if s.Dropped {
			out = append(out, "["+s.Value+"]")
		} else {
			out = append(out, s.Value)
		}
	}
	return strings.Join(out, " ")
}

// 14.3, 14.10: the result screen's judges' scores, the dropped ones marked,
// in an order that tells nothing of the positions unless the organizer has
// them in panel order, or none at all; and the rank, unless the organizer
// turns it off.
func TestDisplayScoresAndRank(t *testing.T) {
	r := newRing(t)
	d, e := r.entries["d"], r.entries["e"]
	r.goTo(d)
	r.scores(d, "8.7", "8.00", "9.00", "8.50", "8.60")
	r.publish(d)

	// By default: the five scores at the panel's places, the highest and the
	// lowest marked as dropped (D1), in an order that holds from one build of
	// the view to the next, and the rank.
	first := queued(t, r.display(), d)
	values := strings.Fields(scoreValues(first.Scores))
	slices.Sort(values)
	if got := strings.Join(values, " "); got != "8.50 8.60 8.70 [8.00] [9.00]" {
		t.Fatalf("scores %q", got)
	}
	for _, s := range first.Scores {
		if s.Panel != "score" {
			t.Errorf("score %+v", s)
		}
	}
	if again := queued(t, r.display(), d); scoreValues(again.Scores) != scoreValues(first.Scores) {
		t.Errorf("the order changed between two builds: %q then %q", scoreValues(first.Scores), scoreValues(again.Scores))
	}
	if first.Rank != 1 || first.Tied {
		t.Errorf("rank %d tied %v", first.Rank, first.Tied)
	}
	if last := r.display().LastResult; last == nil || scoreValues(last.Scores) != scoreValues(first.Scores) || last.Rank != 1 {
		t.Errorf("last result %+v", last)
	}

	// The order is each result's own, and not the panel's: of forty results
	// with these scores, not all read in panel order.
	calc := r.calc(d)
	inOrder := scoreValues(displayScores(calc, "any", false))
	if inOrder != "8.70 [8.00] [9.00] 8.50 8.60" {
		t.Fatalf("in panel order %q", inOrder)
	}
	shuffled := 0
	for i := 0; i < 40; i++ {
		got := displayScores(calc, "result"+itoa(i), true)
		if len(got) != 5 {
			t.Fatalf("scores %+v", got)
		}
		if scoreValues(got) != inOrder {
			shuffled++
		}
	}
	if shuffled == 0 {
		t.Error("no result's scores were listed in an order other than the panel's")
	}

	// A second result ranks ahead: the first reads second, on the same queue.
	r.goTo(e)
	r.scores(e, "9.00", "9.00", "9.00", "9.00", "9.00")
	r.publish(e)
	v := r.display()
	if dr, er := queued(t, v, d), queued(t, v, e); dr.Rank != 2 || er.Rank != 1 {
		t.Errorf("ranks %d %d", dr.Rank, er.Rank)
	}

	// In panel order, and without the rank, when the organizer sets it so.
	r.do(&CompetitionUpdate{Settings: Settings{SettingDisplayRandomizeScores: false, SettingDisplayShowRank: false}})
	if dr := queued(t, r.display(), d); scoreValues(dr.Scores) != inOrder || dr.Rank != 0 {
		t.Errorf("in order %q rank %d", scoreValues(dr.Scores), dr.Rank)
	}
	r.do(&CompetitionUpdate{Settings: Settings{SettingDisplayShowRank: true}})
	// No scores at all when the organizer has the displays list none; the rest stays.
	r.do(&CompetitionUpdate{Settings: Settings{SettingDisplayShowScores: false}})
	if dr := queued(t, r.display(), d); len(dr.Scores) != 0 || dr.Rank != 2 || dr.Value != "8.60" {
		t.Errorf("without scores %+v", dr)
	}
	r.do(&CompetitionUpdate{Settings: Settings{SettingDisplayShowScores: true}})

	// A result under review lists no scores and no rank: its inputs are being changed.
	r.must(r.as(r.head, "", &Reopen{Entry: e, Reason: "wrong competitor"}))
	v = r.display()
	if er := queued(t, v, e); len(er.Scores) != 0 || er.Rank != 0 {
		t.Errorf("under review %+v", er)
	}
	if dr := queued(t, v, d); len(dr.Scores) != 5 || dr.Rank == 0 {
		t.Errorf("beside a result under review %+v", dr)
	}
	r.verify()
}

// 14.3: the scores of every panel that takes scores are listed, the IWUF B
// panel's as the ten-point panel's, each under its panel; four scores drop
// none (D1). The rank is the event's.
func TestDisplayScoresOfEveryScorePanel(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	for i, v := range []string{"2.5", "2.6", "2.4", "2.7"} {
		r.must(r.as(r.judge(4+i), "", &ScoreSubmit{Entry: a, Value: v}))
	}
	r.publish(a)
	r.do(&CompetitionUpdate{Settings: Settings{SettingDisplayRandomizeScores: false}})
	dr := queued(t, r.display(), a)
	if got := scoreValues(dr.Scores); got != "2.50 2.60 2.40 2.70" || dr.Rank != 1 {
		t.Errorf("IWUF result: scores %q rank %d", got, dr.Rank)
	}
	for _, s := range dr.Scores {
		if s.Panel != "B" {
			t.Errorf("score %+v", s)
		}
	}
}

// 14.3, 14.11: deductions are listed in the order they occurred in the
// routine, whatever their codes and whenever the marks reached the server;
// the head judge's, which have no moment in it, follow.
func TestDisplayDeductionsInOrderOfOccurrence(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	// The head judge's code is applied first of all, and code 10, which
	// occurred last, is marked first.
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Code: "72"}))
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "late", At: at(40), Code: "10"}))
	r.must(r.as(r.judge(2), "", &MarkAdd{Entry: a, Mark: "late", At: at(41), Code: "10"}))
	r.must(r.as(r.judge(3), "", &MarkAdd{Entry: a, Mark: "mid", At: at(21), Code: "20"}))
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "mid", At: at(20), Code: "20"}))
	r.must(r.as(r.judge(2), "", &MarkAdd{Entry: a, Mark: "early", At: at(5.5), Code: "30"}))
	r.must(r.as(r.judge(3), "", &MarkAdd{Entry: a, Mark: "early", At: at(5), Code: "30"}))
	codes := func(ds []DisplayDeduction) string {
		var out []string
		for _, d := range ds {
			out = append(out, d.Code)
		}
		return strings.Join(out, " ")
	}
	r.do(&CompetitionUpdate{Settings: Settings{SettingDisplayLiveDeductions: true}})
	v := r.display()
	if len(v.Current) != 1 || v.Current[0].Live == nil || codes(v.Current[0].Live.Deductions) != "30 20 10 72" {
		t.Fatalf("live deductions %+v", v.Current)
	}
	for i, val := range []string{"2.5", "2.6", "2.4", "2.7"} {
		r.must(r.as(r.judge(4+i), "", &ScoreSubmit{Entry: a, Value: val}))
	}
	r.publish(a)
	if got := codes(queued(t, r.display(), a).Deductions); got != "30 20 10 72" {
		t.Errorf("the result's deductions %q", got)
	}
}

// 14.11: the deductions that stand so far and the declared elements as the
// panel decides them, on the routine on the floor, only where the organizer
// has the display show them.
func TestDisplayLiveDeductionsAndDifficulty(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"] // declared 312A+324B: 312A, the connection 312A+324B, 324B
	r.goTo(a)
	live := func() *DisplayProgress {
		t.Helper()
		v := r.display()
		if len(v.Current) != 1 || v.Current[0].Entry != a {
			t.Fatalf("display current %+v", v.Current)
		}
		return v.Current[0].Live
	}
	outcomes := func(p *DisplayProgress) string {
		var out []string
		for _, e := range p.Elements {
			o := e.Outcome
			if o == "" {
				o = "open"
			}
			out = append(out, e.Code+":"+o)
		}
		return strings.Join(out, " ")
	}
	// Two A judges agree on code 10; a third marks 20 alone. Two C judges
	// confirm 312A and its connection as they are performed.
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m1", At: at(12), Code: "10"}))
	r.must(r.as(r.judge(2), "", &MarkAdd{Entry: a, Mark: "m1", At: at(13.5), Code: "10"}))
	r.must(r.as(r.judge(3), "", &MarkAdd{Entry: a, Mark: "m1", At: at(40), Code: "20"}))
	for _, j := range []int{8, 9} {
		r.must(r.as(r.judge(j), "", &ChecklistMark{Entry: a, Element: 0, Outcome: engine.Confirmed}))
		r.must(r.as(r.judge(j), "", &ChecklistMark{Entry: a, Element: 1, Outcome: engine.Confirmed}))
	}
	if p := live(); p != nil {
		t.Fatalf("the display shows the panels' progress by default: %+v", p)
	}

	r.do(&CompetitionUpdate{Settings: Settings{SettingDisplayLiveDeductions: true}})
	p := live()
	if p == nil || len(p.Deductions) != 1 || p.Deductions[0].Panel != "A" || p.Deductions[0].Code != "10" || len(p.Elements) != 0 {
		t.Fatalf("live deductions %+v", p)
	}
	// The head judge's own deduction on the panel shows with them (11.3).
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Code: "72"}))
	if p := live(); p == nil || len(p.Deductions) != 2 || p.Deductions[1].Code != "72" {
		t.Errorf("with the head judge's %+v", p)
	}

	r.do(&CompetitionUpdate{Settings: Settings{SettingDisplayLiveDeductions: false, SettingDisplayLiveDifficulty: true}})
	p = live()
	if p == nil || len(p.Deductions) != 0 {
		t.Fatalf("live difficulty %+v", p)
	}
	// 312A stands; its connection waits for 324B, the other technique it joins.
	if got := outcomes(p); got != "312A:confirmed 312A+324B:open 324B:open" {
		t.Errorf("elements %s", got)
	}
	if e := p.Elements[1]; e.Class != "connection" || e.Section != 0 || e.Combination != 0 {
		t.Errorf("connection %+v", e)
	}
	// Two judges fail 324B: it has failed, and the connection with it (D3).
	for _, j := range []int{8, 9} {
		r.must(r.as(r.judge(j), "", &ChecklistMark{Entry: a, Element: 2, Outcome: engine.Failed}))
	}
	if got := outcomes(live()); got != "312A:confirmed 312A+324B:failed 324B:failed" {
		t.Errorf("elements %s", got)
	}
	// None of it is a submission (9.3).
	if c := r.calc(a); len(c.Inputs.Checklists) != 0 {
		t.Errorf("checklists %+v", c.Inputs.Checklists)
	}
	// A reopened position is shown by its marks, not by what it had submitted.
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a}))
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "C", Position: "1"}))
	if got := outcomes(live()); got != "312A:confirmed 312A+324B:failed 324B:failed" {
		t.Errorf("elements after a reopen %s", got)
	}
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 2, Outcome: engine.Confirmed}))
	if got := outcomes(live()); got != "312A:confirmed 312A+324B:open 324B:open" {
		t.Errorf("elements after a change of a reopened sheet %s", got)
	}
	// A routine without a declared sheet has no elements to show.
	r.goTo(r.entries["d"])
	v := r.display()
	if len(v.Current) != 1 || v.Current[0].Live != nil {
		t.Errorf("ten-point routine %+v", v.Current)
	}
	r.verify()
}

// 14.3, 23.11: what StillToShow leaves out of the queue is never on the screen
// again. From the newest publication on, at any moment and for any result
// time, the display shows the same result until the same moment with what is
// left as with the whole queue.
func TestStillToShowShowsWhatTheWholeQueueShows(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		var queue []QueuedResult
		wall := at(0).Wall
		for i := range rapid.IntRange(0, 12).Draw(rt, "results") {
			wall = wall.Add(time.Duration(rapid.IntRange(0, 40).Draw(rt, "gap")) * time.Second)
			queue = append(queue, QueuedResult{Pos: i, ResultID: fmt.Sprint("r", i), Published: wall})
		}
		resultTime := time.Duration(rapid.IntRange(0, 30).Draw(rt, "result time")) * time.Second
		left := StillToShow(queue, resultTime)
		if len(queue) > 0 && len(left) == 0 {
			rt.Fatal("the newest result was left out")
		}
		for s := 0; s <= 12*30; s++ {
			now := wall.Add(time.Duration(s) * time.Second)
			whole, until := Showing(queue, now, resultTime)
			got, gotUntil := Showing(left, now, resultTime)
			if (whole == nil) != (got == nil) || whole != nil && whole.ResultID != got.ResultID || !until.Equal(gotUntil) {
				rt.Fatalf("at +%d s: %+v until %v, with the whole queue %+v until %v", s, got, gotUntil, whole, until)
			}
		}
	})
}

// A ring's display is sent the results it can still have to show and not the
// day's, while the venue-wide display keeps its recent results (14.3, 14.7).
func TestDisplayViewLeavesOutResultsAlreadyShown(t *testing.T) {
	r := newRing(t)
	d, e := r.entries["d"], r.entries["e"]
	publishAt := func(entry, value string, sec float64) {
		t.Helper()
		r.goTo(entry)
		r.scores(entry, value, value, value, value, value)
		r.must(r.as(r.head, "", &Publish{Entry: entry, Result: value, Confirm: Confirmed, At: at(sec)}))
	}
	shown := func() string {
		var out []string
		for _, q := range r.display().Queue {
			out = append(out, r.letterOf(q.EntryID)+" "+q.Value)
		}
		return strings.Join(out, ", ")
	}
	publishAt(d, "8.00", 500)
	publishAt(e, "9.00", 515) // d still has 5 of its 20 seconds
	if got := shown(); got != "d 8.00, e 9.00" {
		t.Errorf("published 15 s apart: %s", got)
	}
	r.do(&CompetitionUpdate{Settings: Settings{SettingDisplayResultSeconds: 15.0}})
	if got := shown(); got != "e 9.00" {
		t.Errorf("with 15 s each, d was over when e was published: %s", got)
	}
	r.read(func(tx *sql.Tx) error {
		v, err := r.m.BuildVenueView(tx)
		if err != nil {
			return err
		}
		if len(v.Recent) != 2 || v.Recent[0].EntryID != e || v.Recent[1].EntryID != d || v.Recent[1].Value != "8.00" || len(v.Recent[1].Scores) != 5 {
			t.Errorf("venue's recent results %+v", v.Recent)
		}
		return nil
	})
}
