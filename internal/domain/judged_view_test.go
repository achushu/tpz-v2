package domain

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"tpz/internal/catalog"
	"tpz/internal/engine"
)

// A judge's own scores beside the published results (7.12), the comparison of
// a pair (7.8, 23.5) and the last judge of a panel (7.13).

// judged is a judge's earlier results in short: each event's name, then for
// each routine the competitor's letter, own score, result and difference.
func (r *ringFixture) judged(n int) string {
	r.t.Helper()
	seat := r.seats[fmt.Sprintf("Judge %d", n)]
	var out []string
	r.read(func(tx *sql.Tx) error {
		s, err := r.m.ReadJudged(tx, r.ring)
		if err != nil {
			return err
		}
		v := s.View(&seat)
		if v.Events == nil {
			r.t.Error("the events are null, not an empty list")
		}
		for _, e := range v.Events {
			out = append(out, e.Name+":")
			for _, x := range e.Results {
				out = append(out, fmt.Sprintf("%s %s/%s/%s", strings.TrimPrefix(x.Competitor, "Competitor "), x.Own, x.Result, x.Diff))
			}
		}
		return nil
	})
	return strings.Join(out, " ")
}

func (r *ringFixture) wantJudged(when string, n int, want string) {
	r.t.Helper()
	if got := r.judged(n); got != want {
		r.t.Errorf("%s: judge %d sees %q, want %q", when, n, got, want)
	}
}

// publishAt publishes a routine as it stands, at an instant.
func (r *ringFixture) publishAt(entry string, sec float64) {
	r.t.Helper()
	r.must(r.as(r.head, "", &Publish{Entry: entry, Result: r.calc(entry).Final(), Confirm: Confirmed, At: at(sec)}))
}

func TestJudgedViewIsThePositionsOwn(t *testing.T) {
	r := newRing(t)
	d, e := r.entries["d"], r.entries["e"]
	r.goTo(d)
	r.wantJudged("before the event's first result", 1, "")
	r.scores(d, "8.5", "8.7", "8.6", "9.0") // the mean is 8.70
	r.wantJudged("scored and not published", 1, "")
	r.publishAt(d, 100)
	r.wantJudged("below the result", 1, "USWU: D 8.50/8.70/-0.20")
	r.wantJudged("at the result", 2, "USWU: D 8.70/8.70/0.00")
	r.wantJudged("above the result", 4, "USWU: D 9.00/8.70/+0.30")
	r.wantJudged("a position that gave none", 5, "USWU: D /8.70/")
	r.wantJudged("standing by", 6, "")

	// The next one, oldest first; one a score of which was entered on the position's behalf (11.9).
	r.goTo(e)
	r.scores(e, "9", "9.1", "9.2")
	r.must(r.as(r.head, "", &ScoreSubmit{Entry: e, Panel: "score", Position: "4", Value: "9.04"}))
	r.publishAt(e, 200)
	r.wantJudged("two results", 1, "USWU: D 8.50/8.70/-0.20 E 9.00/9.08/-0.08")
	r.wantJudged("a score on the position's behalf", 4, "USWU: D 9.00/8.70/+0.30 E 9.04/9.08/-0.04")

	// Under review it is left out; published again it is back, by its new publish.
	r.goTo(d)
	r.must(r.as(r.head, "", &Reopen{Entry: d, Reason: "a wrong score"}))
	r.wantJudged("under review", 1, "USWU: E 9.00/9.08/-0.08")
	r.must(r.as(r.head, "", &PanelReopen{Entry: d, Panel: "score", Position: "1"}))
	r.must(r.as(r.judge(1), "", &ScoreSubmit{Entry: d, Value: "8.9"}))
	r.publishAt(d, 300)
	r.wantJudged("published again", 1, "USWU: E 9.00/9.08/-0.08 D 8.90/8.80/+0.10")

	// Another event on the floor has its own results, and a panel that gives no scores none.
	r.goTo(r.entries["a"])
	r.wantJudged("another event", 1, "")
	r.wantJudged("another event", 4, "")
	r.verify()
}

func TestJudgedViewOfAPairOfTwoEvents(t *testing.T) {
	r, _ := pairRing(t)
	d, e, f := r.entries["d"], r.entries["e"], r.entries["f"]
	r.goTo(e)
	r.scoreAll(e, "8")
	r.publishAt(e, 50)
	r.goTo(d)
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: d}))
	r.wantJudged("the pair's one event with a result", 1, "USWU: E 8.00/8.00/0.00")
	r.scoreAll(d, "8.5")
	r.scoreAll(f, "9")
	r.must(r.as(r.head, "", &Publish{Entry: d, Result: r.calc(d).Final(), Both: &PublishPartner{Entry: f, Result: r.calc(f).Final()}, Confirm: Confirmed, At: at(100)}))
	r.wantJudged("both events of the pair", 1, "USWU: E 8.00/8.00/0.00 D 8.50/8.50/0.00 USWU 2: F 9.00/9.00/0.00")
	r.goTo(e)
	r.wantJudged("one event again", 1, "USWU: E 8.00/8.00/0.00 D 8.50/8.50/0.00")
}

// What the ruleset keeps from the judges is not in the view (7.8).
func TestJudgedViewFollowsTheRuleset(t *testing.T) {
	r := newRing(t)
	shipped := string(catalog.ShippedSources()["uswu-ten-point.yaml"])
	for version, c := range map[int]struct{ sees, want string }{
		3: {"[panel-component]", ""},
		4: {"[own-input]", "Hidden 4: X4 8.50//"},
	} {
		src := strings.Replace(shipped, "version: 2\n", fmt.Sprintf("version: %d\n", version), 1)
		src = strings.Replace(src, "judges-see: [own-input, panel-component]", "judges-see: "+c.sees, 1)
		r.do(&RulesetAdd{Source: src})
		ev := r.event(fmt.Sprintf("h%d", version), fmt.Sprintf("Hidden %d", version), RulesetRef{uswu.ID, version}, "")
		entry := r.do(&EntryCreate{Event: ev, Competitor: r.competitor(fmt.Sprintf("x%d", version), fmt.Sprintf("X%d", version))})
		r.goTo(entry)
		r.scoreAll(entry, "8.5")
		r.publishAt(entry, float64(100*version))
		r.wantJudged("judges see "+c.sees, 1, c.want)
	}
}

// The judged view asks no more of an event with more entries and results, and
// makes the views of a ring's seats from one read.
func TestJudgedViewAsksOnceForTheEvent(t *testing.T) {
	r := newRing(t)
	asked := func() (n int) {
		r.read(func(tx *sql.Tx) error {
			q := &countingDB{DB: tx}
			_, err := r.m.ReadJudged(q, r.ring)
			n = q.asked
			return err
		})
		return n
	}
	entries := []string{r.entries["d"], r.entries["e"]}
	r.goTo(entries[0])
	r.scoreAll(entries[0], "8.5")
	r.publishAt(entries[0], 100)
	before := asked()
	for _, key := range []string{"g", "h", "i"} {
		entries = append(entries, r.do(&EntryCreate{Key: "us/" + key, Event: r.us, Competitor: r.competitor("c"+key, "Competitor "+key)}))
	}
	for i, id := range entries[1:] {
		r.goTo(id)
		r.scoreAll(id, "8.5")
		r.publishAt(id, float64(200+i))
	}
	if n := asked(); n != before {
		t.Errorf("%d queries with five results, %d with one", n, before)
	}
}

// Which commands change nothing of the earlier results: a routine's inputs,
// and no command that publishes, reopens or moves the ring.
func TestJudgedShows(t *testing.T) {
	for kind, want := range map[string]bool{
		"score.submit": false, "marks.done": false, "mark.add": false, "checklist.mark": false, "timer.start": false,
		"adjustment.add": false, "panel.reopen": false, "panel.clear": false,
		"publish": true, "reopen": true, "ring.next": true, "pair.form": true, "layout.set": true, "seat.assign": true,
		"competitor.update": true, "something.new": true,
	} {
		if JudgedShows(kind) != want {
			t.Errorf("JudgedShows(%q) is %t", kind, !want)
		}
	}
}

// ---- the comparison of a pair ----

// compared is judge 1's comparison in short: the last result and its partner's.
func (r *ringFixture) compared() string {
	r.t.Helper()
	seat := r.seats["Judge 1"]
	out := ""
	r.read(func(tx *sql.Tx) error {
		v, err := r.m.BuildRingView(tx, r.ring, Viewer{Seat: &seat})
		if err != nil {
			return err
		}
		for _, c := range []*Comparison{v.LastPublished, v.LastPartner} {
			if c != nil {
				out += fmt.Sprintf("[%s %s %v %s %d %s]", r.letterOf(c.Entry), c.Floor, c.Own, c.Diff, c.Places, c.Component)
			}
		}
		return nil
	})
	return out
}

func TestComparisonOfAPair(t *testing.T) {
	// A pair of d and f on the floor, both scored.
	start := func(t *testing.T) (r *ringFixture, d, f string) {
		r, _ = pairRing(t)
		d, f = r.entries["d"], r.entries["f"]
		r.goTo(d)
		r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: d}))
		r.scores(d, "8.5", "8.7", "8.6", "9.0")
		r.scoreAll(f, "9")
		return r, d, f
	}
	const ofD, ofF = "[d front [8.5] -0.20 2 8.7]", "[f back [9] 0.00 2 9]"
	want := func(r *ringFixture, when string, want ...string) {
		r.t.Helper()
		got := r.compared()
		for _, w := range want {
			if got == w {
				return
			}
		}
		r.t.Errorf("%s: judge 1 compares %q, want %q", when, got, want)
	}

	t.Run("published together", func(t *testing.T) {
		r, d, f := start(t)
		want(r, "before the publish", "")
		r.must(r.as(r.head, "", &Publish{Entry: d, Result: r.calc(d).Final(), Both: &PublishPartner{Entry: f, Result: r.calc(f).Final()}, Confirm: Confirmed, At: at(100)}))
		// One instant: either is the last, and the other is its partner.
		want(r, "published", ofD+ofF, ofF+ofD)
		r.goTo(r.entries["e"])
		want(r, "with the ring moved on", ofD+ofF, ofF+ofD)
	})
	t.Run("one at a time", func(t *testing.T) {
		r, d, f := start(t)
		r.publishAt(d, 100)
		want(r, "the first published", ofD)
		r.publishAt(f, 110)
		want(r, "the second published", ofF+ofD)
		r.goTo(r.entries["e"])
		want(r, "with the ring moved on", ofF+ofD)
		r.goTo(d)
		r.must(r.as(r.head, "", &Reopen{Entry: d, Reason: "a wrong score"}))
		want(r, "the partner under review", ofF)
		r.verify()
	})
	t.Run("unpaired", func(t *testing.T) {
		r, d, f := start(t)
		r.publishAt(d, 100)
		p := r.pair()
		r.must(r.as(r.head, "", &PairUnpair{Ring: r.ring, Pair: p.ID, Keep: f}))
		r.publishAt(f, 110)
		// Two routines published apart, with no floor position.
		want(r, "unpaired", "[f  [9] 0.00 2 9]")
	})
	t.Run("no pair", func(t *testing.T) {
		r := newRing(t)
		r.goTo(r.entries["d"])
		r.scoreAll(r.entries["d"], "8.5")
		r.publishAt(r.entries["d"], 100)
		want(r, "a routine alone", "[d  [8.5] 0.00 2 8.5]")
	})
}

// While the last result is under review the comparison gives no difference: the
// judge's score may be a new one, which the panel's result does not count.
func TestComparisonUnderReviewHasNoDifference(t *testing.T) {
	r := newRing(t)
	d := r.entries["d"]
	want := func(when, want string) {
		t.Helper()
		if got := r.compared(); got != want {
			t.Errorf("%s: judge 1 compares %q, want %q", when, got, want)
		}
	}
	r.goTo(d)
	r.scores(d, "8.5", "8.7", "8.6", "9.0")
	r.publishAt(d, 100)
	want("published", "[d  [8.5] -0.20 2 8.7]")
	r.must(r.as(r.head, "", &Reopen{Entry: d, Reason: "a wrong score"}))
	r.must(r.as(r.head, "", &PanelReopen{Entry: d, Panel: "score", Position: "1"}))
	r.must(r.as(r.judge(1), "", &ScoreSubmit{Entry: d, Value: "8.9"}))
	want("under review, scored again", "[d  [8.9]  2 8.7]")
	r.publishAt(d, 200)
	want("published again", "[d  [8.9] +0.10 2 8.8]")
}

// A judge is shown a comparison for a routine the judge scored, and none for
// one that the seat marked or checked, though the seat scores the next event.
func TestComparisonIsForThePanelThatScored(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"] // A on judges 1-3, B on 4-7, C on 8-10
	r.goTo(a)
	for n := 1; n <= 3; n++ {
		r.must(r.as(r.judge(n), "", &MarksDone{Entry: a}))
	}
	for n := 4; n <= 7; n++ {
		r.must(r.as(r.judge(n), "", &ScoreSubmit{Entry: a, Value: "2.5"}))
	}
	for n := 8; n <= 10; n++ {
		r.must(r.as(r.judge(n), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed}}))
	}
	r.publishAt(a, 100)
	r.goTo(r.entries["d"]) // judges 1-5 score
	r.read(func(tx *sql.Tx) error {
		state, err := r.m.ReadRing(tx, r.ring)
		if err != nil {
			return err
		}
		for n, want := range map[int]bool{1: false, 3: false, 4: true, 5: true, 8: false} {
			seat := r.seats[fmt.Sprintf("Judge %d", n)]
			if c := state.View(Viewer{Seat: &seat}).LastPublished; (c != nil) != want {
				t.Errorf("judge %d compares with %+v, want a comparison: %t", n, c, want)
			}
		}
		return nil
	})
}

// ---- the last judge ----

// last lists the judges whose view says that their panel waits for them.
func (r *ringFixture) last(entry string) string {
	r.t.Helper()
	var out []string
	r.read(func(tx *sql.Tx) error {
		state, err := r.m.ReadRing(tx, r.ring)
		if err != nil {
			return err
		}
		for n := 1; n <= 10; n++ {
			seat := r.seats[fmt.Sprintf("Judge %d", n)]
			for _, c := range state.View(Viewer{Seat: &seat}).Current {
				if c.Entry == entry && c.LastToSubmit {
					out = append(out, fmt.Sprint(n))
				}
			}
		}
		head := r.seats["Head judge"]
		for _, c := range state.View(Viewer{Seat: &head}).Current {
			if c.LastToSubmit {
				out = append(out, "head")
			}
		}
		return nil
	})
	return strings.Join(out, " ")
}

func (r *ringFixture) wantLast(when, entry, want string) {
	r.t.Helper()
	if got := r.last(entry); got != want {
		r.t.Errorf("%s: the last judges are %q, want %q", when, got, want)
	}
}

func TestLastJudgeOfAScorePanel(t *testing.T) {
	r, _ := pairRing(t)
	d, f := r.entries["d"], r.entries["f"]
	r.goTo(d)
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: d}))
	r.scores(d, "8.5", "8.5", "8.5")
	r.wantLast("two of five to come", d, "")
	// The head judge's own score is no position's (11.11).
	r.must(r.as(r.head, "", &ScoreSubmit{Entry: d, Value: "8.5"}))
	r.wantLast("the head judge's own score", d, "")
	r.must(r.as(r.judge(4), "", &ScoreSubmit{Entry: d, Value: "8.5"}))
	r.wantLast("one to come", d, "5")
	r.wantLast("the pair's other routine", f, "")
	// A reopened score does not stand, though it is kept (7.5).
	r.must(r.as(r.head, "", &PanelReopen{Entry: d, Panel: "score", Position: "1"}))
	r.wantLast("another reopened", d, "")
	r.must(r.as(r.judge(5), "", &ScoreSubmit{Entry: d, Value: "8.5"}))
	r.wantLast("the reopened one to come", d, "1")
	r.must(r.as(r.judge(1), "", &ScoreSubmit{Entry: d, Value: "8.6"}))
	r.wantLast("all submitted", d, "")
	// Published without a score that was reopened, nobody is waited for.
	r.must(r.as(r.head, "", &PanelReopen{Entry: d, Panel: "score", Position: "2"}))
	r.wantLast("one reopened", d, "2")
	r.publishAt(d, 100)
	r.wantLast("published", d, "")
}

func TestLastJudgeByPanel(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"] // A on judges 1-3, B on 4-7, C on 8-10
	r.goTo(a)
	r.must(r.as(r.judge(1), "", &MarksDone{Entry: a}))
	r.must(r.as(r.judge(2), "", &MarksDone{Entry: a}))
	r.wantLast("the A panel", a, "3")
	for n := 4; n <= 6; n++ {
		r.must(r.as(r.judge(n), "", &ScoreSubmit{Entry: a, Value: "2.5"}))
	}
	r.wantLast("the B panel too", a, "3 7")
	all := []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed}
	// A checklist is in once every element is marked, submitted or not (9.2).
	mark := func(n, element int, o engine.Outcome) {
		t.Helper()
		r.must(r.as(r.judge(n), "", &ChecklistMark{Entry: a, Element: element, Outcome: o}))
	}
	r.must(r.as(r.judge(8), "", &ChecklistSubmit{Entry: a, Outcomes: all}))
	mark(10, 0, engine.Confirmed)
	mark(10, 1, engine.Confirmed)
	r.wantLast("C waits for two", a, "3 7")
	mark(10, 2, engine.Confirmed)
	r.wantLast("each panel waits for one", a, "3 7 9")
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "C"}))
	r.must(r.as(r.head, "", &PanelReopen{Entry: a, Panel: "A", Position: "1"}))
	r.wantLast("C reopened whole, whose marks stay, and one of A", a, "7 9")
	r.must(r.as(r.judge(3), "", &MarksDone{Entry: a}))
	r.wantLast("the reopened A judge", a, "1 7 9")
	// The last element is marked, or fails with its technique (9.2, D3), and C waits for nobody.
	mark(9, 0, engine.Confirmed)
	mark(9, 2, engine.Failed)
	r.wantLast("C marked in full", a, "1 7")
}

func TestNoLastJudge(t *testing.T) {
	r := newRing(t)
	// A panel of one position has none (B on judge 4 alone).
	r.do(&LayoutSet{Ring: r.ring, Ruleset: iwuf, Assignments: map[int]Assignment{
		1: {"A", 1}, 2: {"A", 2}, 3: {"A", 3}, 4: {"B", 1}, 8: {"C", 1}, 9: {"C", 2}, 10: {"C", 3}}})
	r.goTo(r.entries["a"])
	r.wantLast("a panel of one", r.entries["a"], "")
	// With no valid declaration no difficulty judge can submit (9.4), so none is ever the last.
	c := r.competitor("cn", "Competitor N")
	n := r.do(&EntryCreate{Key: "iw/n", Event: r.iw, Competitor: c})
	r.goTo(n)
	for _, j := range []int{8, 9} {
		rejectedWith(t, r.as(r.judge(j), "", &ChecklistSubmit{Entry: n}), CodeRuleset, "no valid declaration")
	}
	r.wantLast("no valid declaration", n, "")
}
