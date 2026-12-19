package domain

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

// IWUF 2024, Table 10-1-3 (task 86): a code that reached its limit for the
// routine. The head judge sees every deduction, those the limit refused among
// them, and the explanation says what was not taken (10.7, 11.14); a display
// and the organizer's standings list only what counted, so that the list adds
// up to the A score shown (14.3, 14.11, 15.8).
func TestCodeLimitOnTheHeadJudgesGraphAndTheDisplay(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.do(&EventUpdate{ID: r.iw, Style: ptr("taijiquan")})
	r.goTo(a)
	// Two A judges agree on code 05 four times; the head judge adds a fifth.
	for i := 1; i <= 4; i++ {
		r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: fmt.Sprintf("m%d", i), At: at(float64(10 * i)), Code: "05"}))
		r.must(r.as(r.judge(2), "", &MarkAdd{Entry: a, Mark: fmt.Sprintf("m%d", i), At: at(float64(10*i) + 1), Code: "05"}))
	}
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Code: "05"}))
	c := r.calc(a)
	if got := c.Result.Components["A"].Value.String(); got != "4.7" {
		t.Fatalf("A = %s: %v", got, c.Result.Explain(c.Def))
	}
	hj := markTimelines(c)
	if len(hj) != 1 || len(hj[0].Deductions) != 4 || len(hj[0].HeadJudge) != 1 || hj[0].Deductions[3].Value != "0.1" || hj[0].HeadJudge[0].Value != "0.1" {
		t.Errorf("head judge's time line %+v", hj)
	}
	if lines := strings.Join(c.Result.Explain(c.Def), "\n"); !strings.Contains(lines, "code 05: at most 0.3 in one routine; 0.2 of the 0.5 above not taken") {
		t.Errorf("the explanation:\n%s", lines)
	}

	listed := func(ds []DisplayDeduction) string {
		var out []string
		for _, d := range ds {
			out = append(out, d.Panel+" "+d.Code+" "+d.Value)
		}
		return strings.Join(out, ", ")
	}
	const three = "A 05 0.1, A 05 0.1, A 05 0.1"
	r.do(&CompetitionUpdate{Settings: Settings{SettingDisplayLiveDeductions: true}})
	if v := r.display(); len(v.Current) != 1 || v.Current[0].Live == nil || listed(v.Current[0].Live.Deductions) != three {
		t.Fatalf("live deductions %+v", v.Current)
	}
	for i, val := range []string{"2.5", "2.5", "2.5", "2.5"} {
		r.must(r.as(r.judge(4+i), "", &ScoreSubmit{Entry: a, Value: val}))
	}
	if conf := r.publish(a); conf.Result != "7.200" { // 4.7 + 2.5 + 0
		t.Errorf("result %s", conf.Result)
	}
	if got := listed(queued(t, r.display(), a).Deductions); got != three {
		t.Errorf("the result's deductions %q", got)
	}
	r.read(func(tx *sql.Tx) error {
		ds, err := r.m.ResultDeductions(tx)
		if err != nil {
			return err
		}
		if got := listed(ds[a].Deductions); got != three || len(ds[a].Adjustments) != 0 {
			t.Errorf("standings' deductions %q, adjustments %+v", got, ds[a].Adjustments)
		}
		return nil
	})
	r.verify()
}

// 24.2 (task 86): an all-around total is shown with the places of the scores
// it adds. Two totals of three-place results that differ read differently,
// as they rank.
func TestAllAroundTotalOfThreePlaceScores(t *testing.T) {
	r := newRing(t)
	a, b := r.entries["a"], r.entries["b"]
	iw2 := r.event("iw2", "IWUF 2", iwuf, "changquan")
	ca, cb := r.entryCompetitor(a), r.entryCompetitor(b)
	a2 := r.do(&EntryCreate{Key: "iw2/a", Event: iw2, Competitor: ca, Declared: []string{"", "", "", ""}})
	b2 := r.do(&EntryCreate{Key: "iw2/b", Event: iw2, Competitor: cb, Declared: []string{"", "", "", ""}})
	r.do(&CompetitionUpdate{Settings: Settings{SettingAllAround: true, SettingAllAroundCount: 2.0}})
	// Panel B is judges 4-7: four scores, none dropped, the mean cut off at
	// three places. 2.6025 is 2.602, so A's first result is 7.602.
	for entry, scores := range map[string][]string{
		a:  {"2.60", "2.60", "2.60", "2.61"},
		b:  {"2.60", "2.60", "2.60", "2.60"},
		a2: {"2.60", "2.60", "2.60", "2.60"},
		b2: {"2.60", "2.60", "2.60", "2.60"},
	} {
		r.goTo(entry)
		for i, v := range scores {
			r.must(r.as(r.judge(4+i), "", &ScoreSubmit{Entry: entry, Value: v}))
		}
		r.publish(entry)
	}
	standings := map[string]AllAroundStanding{}
	for _, g := range r.results().AllAround.Groups {
		for _, s := range append(append([]AllAroundStanding{}, g.Ranked...), g.NotQualified...) {
			standings[s.Competitor.ID] = s
		}
	}
	sa, sb := standings[ca], standings[cb]
	if sa.Total != "15.202" || sb.Total != "15.200" || sa.Rank != 1 || sb.Rank != 2 || sa.Tied || sb.Tied {
		t.Errorf("A %s rank %d, B %s rank %d", sa.Total, sa.Rank, sb.Total, sb.Rank)
	}
	r.verify()
}
