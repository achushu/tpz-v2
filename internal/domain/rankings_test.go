package domain

import (
	"database/sql"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"tpz/internal/engine"
	"tpz/internal/store"
)

// Rankings and all-around standings (Requirements 15, 24; design §9, §13
// "Rankings").

// scores gives an entry one score per judge, in order.
func (r *ringFixture) scores(entry string, values ...string) {
	r.t.Helper()
	for i, v := range values {
		r.must(r.as(r.judge(i+1), "", &ScoreSubmit{Entry: entry, Value: v}))
	}
}

func (r *ringFixture) standings(eventID string) *EventStandings {
	r.t.Helper()
	var es *EventStandings
	r.read(func(tx *sql.Tx) error {
		ev, err := GetEvent(tx, eventID)
		if err != nil {
			return err
		}
		current, _ := CurrentEntries(tx, r.ring)
		es, err = r.m.EventStandings(tx, ev, current)
		return err
	})
	return es
}

func ranks(es *EventStandings) string {
	var out []string
	for _, s := range es.Ranked {
		mark := ""
		if s.Tied {
			mark = "="
		}
		if s.Manual {
			mark = "*"
		}
		out = append(out, strings.TrimPrefix(s.Competitor.Name, "Competitor ")+":"+itoa(s.Rank)+mark)
	}
	return strings.Join(out, " ")
}

func TestUSWUStandingsSpreadTieBreakSharedRankAndManualResolution(t *testing.T) {
	r := newRing(t)
	us := r.us
	d, e := r.entries["d"], r.entries["e"]
	f := r.do(&EntryCreate{Key: "us/f", Event: us, Competitor: r.competitor("cf", "Competitor F")})
	g := r.do(&EntryCreate{Key: "us/g", Event: us, Competitor: r.competitor("cg", "Competitor G")})

	// Same trimmed mean 8.50; the smaller spread wins (D7: most consistent scoring).
	r.goTo(d)
	r.scores(d, "8.00", "8.50", "8.50", "8.50", "9.00")
	r.publish(d)
	r.goTo(e)
	r.scores(e, "8.40", "8.50", "8.50", "8.50", "8.60")
	r.publish(e)
	es := r.standings(us)
	if got := ranks(es); got != "E:1 D:2" {
		t.Fatalf("standings %s", got)
	}
	if es.Ranked[1].DecidedBy == "" || !strings.Contains(es.Ranked[1].DecidedBy, "spread") {
		t.Errorf("decided by %q, want the spread", es.Ranked[1].DecidedBy)
	}
	if len(es.TieBreaks) != 2 || es.Ranked[0].TieValues[0] != "8.5" || es.Ranked[0].TieValues[1] != "0.2" || es.Ranked[1].TieValues[1] != "1" {
		t.Errorf("tie-break labels %v values %v %v", es.TieBreaks, es.Ranked[0].TieValues, es.Ranked[1].TieValues)
	}
	// Two unpublished entries are listed unranked (15.3); the event is in progress.
	if len(es.Unranked) != 2 || es.Status != EventInProgress {
		t.Errorf("unranked %d status %s", len(es.Unranked), es.Status)
	}

	// F equals E on everything: a shared rank, marked tied, and the next
	// rank skips (15.2).
	r.goTo(f)
	r.scores(f, "8.40", "8.50", "8.50", "8.50", "8.60")
	r.publish(f)
	es = r.standings(us)
	if got := ranks(es); got != "E:1= F:1= D:3" || !es.Pending {
		t.Fatalf("standings %s pending %v", got, es.Pending)
	}
	// The organizer resolves it with a reason; only the organizer may.
	err := r.as(r.head, "", &TieResolve{Scope: ScopeEvent + us, Entries: []string{f, e}, Reason: "coin toss"})
	rejectedWith(t, err, "not-entitled", "may not")
	r.refuse(&TieResolve{Scope: ScopeEvent + us, Entries: []string{f, e}}, CodeInvalid, "reason")
	r.refuse(&TieResolve{Scope: ScopeEvent + us, Entries: []string{f}, Reason: "x"}, CodeInvalid, "at least two")
	r.refuse(&TieResolve{Scope: ScopeEvent + us, Entries: []string{f, r.entries["a"]}, Reason: "x"}, CodeInvalid, "belong to the event")
	r.refuse(&TieResolve{Scope: "nope", Entries: []string{f, e}, Reason: "x"}, CodeInvalid, "scope")
	res := &TieResolve{Scope: ScopeEvent + us, Entries: []string{f, e}, Reason: "coin toss at the awards table"}
	r.do(res)
	es = r.standings(us)
	if got := ranks(es); got != "F:1* E:2* D:3" || es.Pending {
		t.Fatalf("resolved standings %s pending %v", got, es.Pending)
	}
	if len(es.Resolutions) != 1 || !es.Resolutions[0].Applied || es.Resolutions[0].Reason != res.Reason || es.Resolutions[0].By.ID != "organizer" {
		t.Errorf("resolutions %+v", es.Resolutions)
	}
	// A result that breaks the tie leaves the resolution recorded but unapplied.
	r.goTo(g)
	r.scores(g, "8.50", "8.50", "8.50", "8.50", "8.50")
	r.publish(g)
	es = r.standings(us)
	// G: spread 0 beats spread 0.2; E and F tie again as a pair so the resolution applies.
	if got := ranks(es); got != "G:1 F:2* E:3* D:4" {
		t.Fatalf("standings after G %s", got)
	}
	r.do(&TieResolveRemove{Scope: ScopeEvent + us, ID: res.ID})
	es = r.standings(us)
	if got := ranks(es); got != "G:1 E:2= F:2= D:4" || len(es.Resolutions) != 0 {
		t.Fatalf("after removal %s %+v", got, es.Resolutions)
	}
	r.refuse(&TieResolveRemove{Scope: ScopeEvent + us, ID: res.ID}, CodeNotFound, "no such")

	// Withdrawn entries leave the rankings (15.3) and return on reinstatement (13.5).
	r.do(&EntryUpdate{ID: g, Status: ptr(StatusWithdrawn), Confirm: Confirmed})
	es = r.standings(us)
	if got := ranks(es); got != "E:1= F:1= D:3" {
		t.Fatalf("after withdrawal %s", got)
	}
	r.do(&EntryUpdate{ID: g, Status: ptr(StatusActive)})
	if got := ranks(r.standings(us)); got != "G:1 E:2= F:2= D:4" {
		t.Fatalf("after reinstatement %s", got)
	}

	// A reopened routine ranks by its previous result, marked under review (12.2).
	r.must(r.as(r.head, "", &Reopen{Entry: g, Reason: "wrong competitor"}))
	es = r.standings(us)
	if got := ranks(es); got != "G:1 E:2= F:2= D:4" || es.Ranked[0].Status != ResultUnderReview {
		t.Fatalf("under review %s %s", got, es.Ranked[0].Status)
	}
	r.publish(g)
	if es = r.standings(us); es.Ranked[0].Status != ResultOfficial || es.Ranked[0].Seq != 2 {
		t.Errorf("republished %+v", es.Ranked[0])
	}
	// The display's standings carry the same ranks and ties.
	r.read(func(tx *sql.Tx) error {
		ev, err := GetEvent(tx, us)
		if err != nil {
			return err
		}
		es, err := r.m.EventStandings(tx, ev, nil)
		if err != nil {
			return err
		}
		ds := displayStandings(es)
		if len(ds) != 4 || ds[0].Rank != 1 || !ds[1].Tied || ds[3].Rank != 4 {
			t.Errorf("display standings %+v", ds)
		}
		return nil
	})
	r.verify()
}

func TestIWUFResultStoresTieBreakValues(t *testing.T) {
	r := newRing(t)
	a := r.entries["a"]
	r.goTo(a)
	// Panel B is judges 4-7 under the ten-seat IWUF layout; A and C may stay silent.
	for i := 4; i <= 7; i++ {
		r.must(r.as(r.judge(i), "", &ScoreSubmit{Entry: a, Value: "2.60"}))
	}
	r.publish(a)
	r.read(func(tx *sql.Tx) error {
		rec, err := LatestResult(tx, a)
		if err != nil {
			return err
		}
		if len(rec.TieValues) != 5 || rec.TieValues[0].Value != "7.6" || rec.Value != "7.600" || len(rec.TieValues[2].Grades) != 0 || rec.TieValues[3].Value != "2.6" {
			t.Errorf("tie values %+v for %s", rec.TieValues, rec.Value)
		}
		// Nothing was discarded from four equal scores: the value is absent, not zero.
		if rec.TieValues[4].Value != "" {
			t.Errorf("lowest discarded %q", rec.TieValues[4].Value)
		}
		return nil
	})
	es := r.standings(r.iw)
	if len(es.TieBreaks) != 5 || !strings.Contains(es.TieBreaks[2], "grade profile") || len(es.Ranked) != 1 || es.Ranked[0].TieValues[2] != "none" {
		t.Errorf("labels %v ranked %+v", es.TieBreaks, es.Ranked)
	}
}

func TestAllAroundStandings(t *testing.T) {
	r := newRing(t)
	us := r.us
	d, e := r.entries["d"], r.entries["e"]
	cf := r.competitor("cf", "Competitor F")
	f := r.do(&EntryCreate{Key: "us/f", Event: us, Competitor: cf})
	us2 := r.do(&EventCreate{Key: "us2", Name: "USWU 2", Ring: r.ring, Ruleset: uswu, Labels: map[string]string{CategoryGender: "Male"}})
	us3 := r.do(&EventCreate{Key: "us3", Name: "USWU 3", Ring: r.ring, Ruleset: uswu, Labels: map[string]string{CategoryGender: "Male"}})
	cd, ce := r.entryCompetitor(d), r.entryCompetitor(e)
	d2 := r.do(&EntryCreate{Key: "us2/d", Event: us2, Competitor: cd})
	e2 := r.do(&EntryCreate{Key: "us2/e", Event: us2, Competitor: ce})
	d3 := r.do(&EntryCreate{Key: "us3/d", Event: us3, Competitor: cd})
	e3 := r.do(&EntryCreate{Key: "us3/e", Event: us3, Competitor: ce})
	f2 := r.do(&EntryCreate{Key: "us2/f", Event: us2, Competitor: cf})

	// Off by default (24.1).
	view := r.results()
	if view.AllAround != nil {
		t.Fatal("all-around standings before they are turned on")
	}
	cfg := AllAroundConfigOf(Settings{})
	if cfg.Enabled || cfg.Count != 4 || cfg.Minimum != 4 || strings.Join(cfg.GroupBy, ",") != "age-group,gender" || cfg.Events != nil {
		t.Errorf("defaults %+v", cfg)
	}
	r.do(&CompetitionUpdate{Settings: Settings{SettingAllAround: true, SettingAllAroundCount: 2.0}})

	// us: E first (spread), D second; F tied with E.
	r.goTo(d)
	r.scores(d, "8.00", "8.50", "8.50", "8.50", "9.00")
	r.publish(d)
	r.goTo(e)
	r.scores(e, "8.40", "8.50", "8.50", "8.50", "8.60")
	r.publish(e)
	r.goTo(f)
	r.scores(f, "8.00", "8.00", "8.00", "8.00", "8.00")
	r.publish(f)
	// us2: D first, E second on the spread; F has no result there.
	r.goTo(d2)
	r.scores(d2, "9.00", "9.00", "9.00", "9.00", "9.00")
	r.publish(d2)
	r.goTo(e2)
	r.scores(e2, "8.90", "9.00", "9.00", "9.00", "9.10")
	r.publish(e2)

	// Fixture competitors have no age group: with the default grouping
	// everyone is unassigned and flagged (24.7).
	view = r.results()
	aa := view.AllAround
	if aa == nil || len(aa.Groups) != 1 || !aa.Groups[0].Unassigned || len(aa.Warnings) != 1 || !strings.Contains(aa.Warnings[0], "unassigned") {
		t.Fatalf("unassigned grouping: %+v", aa)
	}
	r.do(&CompetitionUpdate{Settings: Settings{SettingAllAroundGroupBy: []any{CategoryGender}}})
	aa = r.results().AllAround
	if len(aa.Groups) != 1 || aa.Groups[0].Key != "Male" || aa.Groups[0].Labels[CategoryGender] != "Male" || len(aa.Warnings) != 0 {
		t.Fatalf("groups %+v warnings %v", aa.Groups, aa.Warnings)
	}
	g := aa.Groups[0]
	// Totals equal at 17.50 (8.50 + 9.00 each); placings D [2,1], E [1,2]
	// count back equal → tied, resolvable manually (24.4). F has one score
	// of the two needed: not qualified, listed below with count and sum (24.3, D19).
	if len(g.Ranked) != 2 || g.Ranked[0].Total != "17.50" || !g.Ranked[0].Tied || !g.Ranked[1].Tied || g.Ranked[1].Rank != 1 || !g.Pending {
		t.Fatalf("ranked %+v", g.Ranked)
	}
	if len(g.NotQualified) != 1 || g.NotQualified[0].Competitor.Name != "Competitor F" || g.NotQualified[0].Count != 1 || g.NotQualified[0].Total != "8.00" || g.NotQualified[0].Rank != 0 || g.NotQualified[0].Qualified {
		t.Fatalf("not qualified %+v", g.NotQualified)
	}
	// Each standing shows which scores counted and from which events (24.5).
	var counted []string
	for _, s := range g.Ranked[0].Scores {
		if s.Counted {
			counted = append(counted, s.EventName+"="+s.Value+"@"+itoa(s.Placing))
		}
	}
	if len(counted) != 2 {
		t.Errorf("counted %v", counted)
	}
	r.do(&TieResolve{Scope: ScopeAllAround + "Male", Entries: []string{ce, cd}, Reason: "head-to-head in the final event"})
	g = r.results().AllAround.Groups[0]
	if g.Ranked[0].Competitor.ID != ce || g.Ranked[0].Rank != 1 || !g.Ranked[0].Manual || g.Ranked[1].Rank != 2 || g.Pending {
		t.Fatalf("resolved %+v", g.Ranked)
	}

	// A third event with the count raised to 3: totals stay equal, and D's
	// two first places beat E's one (count-back, D19).
	r.do(&CompetitionUpdate{Settings: Settings{SettingAllAroundCount: 3.0, SettingAllAroundMinimum: 2.0}})
	r.goTo(d3)
	r.scores(d3, "7.00", "7.00", "7.00", "7.00", "7.00")
	r.publish(d3)
	r.goTo(e3)
	r.scores(e3, "6.90", "7.00", "7.00", "7.00", "7.10")
	r.publish(e3)
	g = r.results().AllAround.Groups[0]
	if len(g.Ranked) != 2 || g.Ranked[0].Competitor.ID != cd || g.Ranked[0].Rank != 1 || g.Ranked[0].Tied || g.Ranked[0].Manual || g.Ranked[1].Rank != 2 || g.Ranked[0].Total != "24.50" {
		t.Fatalf("count-back %+v", g.Ranked)
	}
	// With the minimum at 2, F (one score) still does not qualify; a second score qualifies F.
	r.goTo(f2)
	r.scores(f2, "6.00", "6.00", "6.00", "6.00", "6.00")
	r.publish(f2)
	g = r.results().AllAround.Groups[0]
	if len(g.Ranked) != 3 || g.Ranked[2].Competitor.ID != cf || g.Ranked[2].Count != 2 || len(g.NotQualified) != 0 {
		t.Fatalf("qualified with the minimum %+v / %+v", g.Ranked, g.NotQualified)
	}
	// Only the counted events (24.1): with us and us2 counted, E leads on the spread in us.
	r.do(&CompetitionUpdate{Settings: Settings{SettingAllAroundEvents: []any{us, us2}, SettingAllAroundCount: 2.0}})
	aa = r.results().AllAround
	if len(aa.Events) != 2 || aa.Groups[0].Ranked[0].Competitor.ID != ce || !aa.Groups[0].Ranked[0].Manual {
		t.Fatalf("counted events %+v %+v", aa.Events, aa.Groups[0].Ranked)
	}
	// A routine under review counts with its previous result and is marked (24.5).
	r.must(r.as(r.head, "", &Reopen{Entry: f2, Reason: "check"}))
	r.do(&CompetitionUpdate{Settings: Settings{SettingAllAroundEvents: nil}})
	g = r.results().AllAround.Groups[0]
	for _, s := range g.Ranked {
		if s.Competitor.ID == cf && (!s.Review || s.Total != "14.00") {
			t.Errorf("under review %+v", s)
		}
	}
	// Shipped rulesets share a score range, so no warning (24.6).
	for _, ref := range []RulesetRef{uswu, iwuf, iwufB} {
		r.read(func(tx *sql.Tx) error {
			def, err := r.m.rulesets.Get(tx, ref)
			if err != nil {
				return err
			}
			if max := engine.MaxResult(def); max.String() != "10" {
				t.Errorf("%s max %s", ref, max)
			}
			return nil
		})
	}
	r.verify()
}

func (r *ringFixture) entryCompetitor(entry string) string {
	var id string
	r.read(func(tx *sql.Tx) error {
		e, err := GetEntry(tx, entry)
		if e != nil {
			id = e.CompetitorID
		}
		return err
	})
	return id
}

func (r *ringFixture) results() *ResultsView {
	r.t.Helper()
	var v *ResultsView
	r.read(func(tx *sql.Tx) error {
		var err error
		v, err = r.m.BuildResultsView(tx, ResultsOptions{Organizer: true})
		return err
	})
	return v
}

func TestResultsViewPublicFiltering(t *testing.T) {
	r := newRing(t)
	d, e := r.entries["d"], r.entries["e"]
	r.goTo(d)
	r.scores(d, "8.00", "8.50", "8.50", "8.50", "9.00")
	r.publish(d)
	r.goTo(e)
	// A score entered on a position's behalf is marked in the organizer's copy (11.9).
	r.must(r.as(r.head, "", &ScoreSubmit{Entry: e, Value: "8.40", Panel: "score", Position: "1"}))
	for i, v := range []string{"8.50", "8.50", "8.50", "8.60"} {
		r.must(r.as(r.judge(i+2), "", &ScoreSubmit{Entry: e, Value: v}))
	}
	r.publish(e)
	r.do(&CompetitorUpdate{ID: r.entryCompetitor(e), PublicBibOnly: ptr(true), Bib: ptr("42")})

	// Not public: nothing for the public viewer (15.7).
	var pub *ResultsView
	build := func(opts ResultsOptions) *ResultsView {
		var v *ResultsView
		r.read(func(tx *sql.Tx) error {
			var err error
			v, err = r.m.BuildResultsView(tx, opts)
			return err
		})
		return v
	}
	pub = build(ResultsOptions{})
	if pub.Available || pub.Competition != nil || len(pub.Events) != 0 {
		t.Fatalf("public view while not public: %+v", pub)
	}
	org := build(ResultsOptions{Organizer: true})
	us := org.Events[1]
	if !org.Available || !org.Organizer || us.Event.ID != r.us || len(us.Ranked) != 2 || !us.Ranked[0].OnBehalf || us.Ranked[1].OnBehalf || us.Ranked[1].TieValues == nil || org.Public == nil || org.Public.Results {
		t.Fatalf("organizer view %+v %+v", org, us.Ranked)
	}
	// Public with the first-initial format: names formatted, the bib-only
	// competitor shown by bib, diagnostics and on-behalf marks gone (25.3, 25.4).
	r.do(&CompetitionUpdate{Settings: Settings{SettingPublicResults: true, SettingPublicNameFormat: NameFirstInitial}})
	pub = build(ResultsOptions{Public: true})
	us = pub.Events[1]
	if !pub.Available || pub.Organizer || pub.Public != nil || len(us.Ranked) != 2 {
		t.Fatalf("public view %+v", pub)
	}
	// E (bib-only, 8.50 with the smaller spread) ranks first; D is "Competitor D." by the format.
	if us.Ranked[0].Competitor.Name != "#42" || us.Ranked[1].Competitor.Name != "Competitor D." || us.Ranked[1].OnBehalf || us.Ranked[1].TieValues != nil || us.TieBreaks != nil || us.Ranked[1].DecidedBy != "" {
		t.Errorf("public standings %+v", us.Ranked)
	}
	if len(pub.Recent) != 2 || pub.Recent[0].Competitor.Name != "#42" || len(pub.Rings) != 2 || len(pub.Rings[0].Events) != 2 || len(pub.Rings[0].Current) != 1 {
		t.Errorf("recent %+v rings %+v", pub.Recent, pub.Rings)
	}
	if PublicName("Wei Zhang", "7", false, NameBib) != "#7" || PublicName("Wei Zhang", "", true, NameFull) != "W. Z." || PublicName("Li Na", "1", false, NameFirstInitial) != "Li N." {
		t.Error("public name formats")
	}
	// The organizer's own copy keeps full names.
	if build(ResultsOptions{Organizer: true}).Events[1].Ranked[0].Competitor.Name != "Competitor E" {
		t.Error("organizer copy formatted")
	}
	// Statuses (25.2): IWUF upcoming, USWU in progress while E is on the floor.
	if pub.Events[0].Status != EventUpcoming || us.Status != EventInProgress {
		t.Errorf("statuses %s %s", pub.Events[0].Status, us.Status)
	}
	// The venue board (14.7): every ring with its state and the recent results.
	r.read(func(tx *sql.Tx) error {
		v, err := r.m.BuildVenueView(tx)
		if err != nil {
			return err
		}
		if v.Competition == "" || len(v.Rings) != 2 || v.Rings[0].Published != 2 || v.Rings[0].Total != 5 || len(v.Recent) != 2 || v.Rings[0].LastResult == nil {
			t.Errorf("venue %+v", v)
		}
		return nil
	})
	_ = store.ActorUser
}

// A ring's newest result, which its display and its judges' comparison show
// (7.8, 14.3): none before the first, then the last published whatever its
// routine, a republished one included, and after an event moved to another
// ring that ring's.
func TestLastRingResult(t *testing.T) {
	r, us2 := pairRing(t)
	d, e, f := r.entries["d"], r.entries["e"], r.entries["f"]
	newest := func(when, want, wantElsewhere string) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			for i, want := range []string{want, wantElsewhere} {
				got, err := lastRingResult(tx, r.rings[i])
				if err != nil {
					return err
				}
				if got != want {
					t.Errorf("%s: the newest result of ring %d is of %q (%s), want %q", when, i+1, got, r.letterOf(got), want)
				}
			}
			return nil
		})
	}
	publish := func(sec float64, entry string, both *PublishPartner) {
		t.Helper()
		result := r.calc(entry).Final()
		if both != nil {
			both.Result = r.calc(both.Entry).Final()
		}
		r.must(r.as(r.head, "", &Publish{Entry: entry, Result: result, Both: both, Confirm: Confirmed, At: at(sec)}))
	}
	republish := func(sec float64, entry string) {
		t.Helper()
		r.goTo(entry)
		r.must(r.as(r.head, "", &Reopen{Entry: entry, Reason: "protest reviewed"}))
		publish(sec, entry, nil)
	}
	newest("nothing published", "", "")

	// A pair's results have the same instant; which of the two counts as the
	// newest is not specified, but it does not change from one view to the next.
	r.goTo(d)
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: d}))
	r.scoreAll(d, "8.0")
	r.scoreAll(f, "9.0")
	publish(100, d, &PublishPartner{Entry: f})
	newest("a pair", d, "")

	r.goTo(e)
	r.scoreAll(e, "8.5")
	publish(200, e, nil)
	newest("the next routine", e, "")

	republish(300, d)
	newest("an earlier routine again", d, "")

	republish(400, f)
	newest("the partner again", f, "")
	r.goTo(e)
	r.do(&EventUpdate{ID: us2, Ring: &r.rings[1], Confirm: Confirmed})
	newest("its event moved", d, f)
}

// The newest result is reached from the ring's entries by their index: read
// from the results' side it costs as much as the competition has results, for
// every judge's view, and the views slow down over the day (22.3).
func TestLastRingResultReadsTheRingOnly(t *testing.T) {
	r := newRing(t)
	r.read(func(tx *sql.Tx) error {
		steps, err := queryPlan(tx, lastRingResultQuery, r.ring)
		if err != nil {
			return err
		}
		if !strings.Contains(steps, "SEARCH results USING INDEX results_entry") {
			t.Errorf("the query's plan:\n%s", steps)
		}
		return nil
	})
}

// queryPlan is how SQLite would carry a query out, a step a line.
func queryPlan(q DB, query string, args ...any) (string, error) {
	plan, err := queryAll(q, func(row scanner) (string, error) {
		var id, parent, unused int
		var step string
		err := row.Scan(&id, &parent, &unused, &step)
		return step, err
	}, "EXPLAIN QUERY PLAN "+query, args...)
	return strings.Join(plan, "\n"), err
}

// The standings, their deductions and the management view ask once for an event, or for the
// competition, where they asked for each entry (22.2). What they are told is
// what asking for each entry tells: the latest of a routine's results and not
// one it replaced, a score on a position's behalf only while it stands, inputs
// only while they stand, and the entries in their order, withdrawn ones and
// those of an event in another ring included.
func TestReadersOfManyAgreeWithTheReadersOfOne(t *testing.T) {
	r, us2 := pairRing(t)
	a, d, e, f := r.entries["a"], r.entries["d"], r.entries["e"], r.entries["f"]
	withInputs := map[string]bool{}
	agree := func(when string) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatalf("%s: %v", when, err)
				}
			}
			all, err := entriesByEvent(tx)
			check(err)
			inputs, err := entriesWithInputs(tx)
			check(err)
			values, err := resultValues(tx)
			check(err)
			deductions, err := r.m.ResultDeductions(tx)
			check(err)
			events, err := ListEvents(tx, "")
			check(err)
			for _, ev := range events {
				entries, err := ListEntries(tx, ev.ID)
				check(err)
				entered, err := eventInputs(tx, ev.ID)
				check(err)
				if !reflect.DeepEqual(all[ev.ID], entries) {
					t.Errorf("%s: entries of %s\n%+v, want\n%+v", when, ev.Key, all[ev.ID], entries)
				}
				competitors, err := eventCompetitors(tx, ev.ID)
				check(err)
				results, err := eventResults(tx, ev.ID)
				check(err)
				onBehalf, err := entriesOnBehalf(tx, ev.ID)
				check(err)
				any := false
				for _, en := range entries {
					comp, err := GetCompetitor(tx, en.CompetitorID)
					check(err)
					if got := competitors[en.CompetitorID]; !reflect.DeepEqual(got, *comp) {
						t.Errorf("%s: competitor of %s %+v, want %+v", when, en.Key, got, *comp)
					}
					rec, err := LatestResult(tx, en.ID)
					check(err)
					got, ok := results[en.ID]
					if ok != (rec != nil) {
						t.Errorf("%s: %s has a result %v, want %v", when, en.Key, ok, rec != nil)
					}
					if rec != nil {
						if len(rec.Explanation) == 0 {
							t.Errorf("%s: the result of %s has no explanation", when, en.Key)
						}
						rec.Explanation = nil // left out on purpose
						if !reflect.DeepEqual(got, *rec) {
							t.Errorf("%s: result of %s\n%+v, want\n%+v", when, en.Key, got, *rec)
						}
						if values[en.ID] != rec.Value {
							t.Errorf("%s: value of %s %q, want %q", when, en.Key, values[en.ID], rec.Value)
						}
					}
					in, err := GetInputs(tx, en.ID)
					check(err)
					if got := entered[en.ID]; got != nil && !reflect.DeepEqual(got, in) || got == nil && !reflect.DeepEqual(in, &RoutineInputs{}) {
						t.Errorf("%s: inputs of %s\n%+v, want\n%+v", when, en.Key, got, in)
					}
					// Against a withdrawn entry, which is not ranked, nothing is listed.
					var counted StandingDeductions
					if en.Status == StatusActive {
						counted.Deductions, counted.Adjustments = countedAgainst(r.m.publishedCalculation(tx, rec))
					}
					if got := deductions[en.ID]; !reflect.DeepEqual(got, counted) {
						t.Errorf("%s: against %s %+v, want %+v", when, en.Key, got, counted)
					}
					scores, err := currentScores(tx, ofRoutine, en.ID)
					check(err)
					if want := slices.ContainsFunc(scores, func(s Score) bool { return s.OnBehalf != "" }); onBehalf[en.ID] != want {
						t.Errorf("%s: %s scored on behalf %v, want %v", when, en.Key, onBehalf[en.ID], want)
					}
					has, err := RoutineHasInputs(tx, en.ID)
					check(err)
					if inputs[en.ID] != has || has != withInputs[en.ID] {
						t.Errorf("%s: %s has inputs %v among many, %v alone, want %v", when, en.Key, inputs[en.ID], has, withInputs[en.ID])
					}
					any = any || has
				}
				if has, err := RoutinesHaveInputs(tx, ev.ID); err != nil || has != any {
					t.Errorf("%s: %s has inputs %v (%v), want %v", when, ev.Key, has, err, any)
				}
			}
			return nil
		})
	}
	agree("nothing judged")

	r.goTo(a)
	r.must(r.as(r.judge(1), "", &MarkAdd{Entry: a, Mark: "m1", At: at(1)}))
	withInputs[a] = true
	agree("a mark")

	// Every kind of input on one routine, its marks sent out of their order.
	for i, m := range []struct {
		judge int
		sec   float64
		code  string
	}{{1, 40, "10"}, {2, 41, "10"}, {3, 21, "20"}, {1, 20, "20"}, {2, 5.5, "30"}, {3, 5, "30"}} {
		r.must(r.as(r.judge(m.judge), "", &MarkAdd{Entry: a, Mark: fmt.Sprint("coded", i), At: at(m.sec), Code: m.code}))
	}
	r.must(r.as(r.judge(2), "", &MarksDone{Entry: a}))
	r.must(r.as(r.judge(8), "", &ChecklistMark{Entry: a, Element: 1, Outcome: engine.Failed}))
	r.must(r.as(r.judge(9), "", &ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed}}))
	for i, v := range []string{"2.5", "2.6", "2.4", "2.7"} {
		r.must(r.as(r.judge(4+i), "", &ScoreSubmit{Entry: a, Value: v}))
	}
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Code: "80"}))
	r.must(r.as(r.head, "", &AdjustmentAdd{Entry: a, Value: "0.1", Reason: "uniform"}))
	agree("every kind of input")
	r.publish(a)
	agree("a result with deductions")
	r.read(func(tx *sql.Tx) error {
		ds, err := r.m.ResultDeductions(tx)
		if err != nil {
			return err
		}
		got := ""
		for _, x := range slices.Concat(ds[a].Deductions, ds[a].Adjustments) {
			got += x.Code + x.Reason + " "
		}
		if len(ds) != 1 || !strings.HasPrefix(got, "30 20 10 80") || !strings.Contains(got, "uniform") {
			t.Errorf("listed %q against %d entries", got, len(ds))
		}
		return nil
	})

	r.goTo(d)
	r.scoreAll(d, "8.5")
	r.must(r.as(r.head, "", &PanelReopen{Entry: d, Panel: "score", Position: "2"}))
	r.must(r.as(r.head, "", &ScoreSubmit{Entry: d, Panel: "score", Position: "2", Value: "9.5"}))
	withInputs[d] = true
	r.publish(d)
	agree("a score on a position's behalf")

	r.must(r.do2(&Reopen{Entry: d, Reason: "protest"}))
	agree("under review")
	r.must(r.as(r.head, "", &PanelClear{Entry: d, Panel: "score", Confirm: Confirmed}))
	withInputs[d] = false
	agree("every score cleared")
	r.scoreAll(d, "8.0")
	withInputs[d] = true
	r.publish(d)
	agree("published a second time")

	r.goTo(e)
	r.scoreAll(e, "8.0")
	withInputs[e] = true
	r.publish(e)
	r.goTo(f)
	r.scoreAll(f, "7.0")
	withInputs[f] = true
	r.publish(f)
	r.goTo(d)
	r.do(&EntryUpdate{ID: e, Status: ptr(StatusWithdrawn), Confirm: Confirmed})
	r.do(&EventUpdate{ID: us2, Ring: &r.rings[1], Confirm: Confirmed})
	agree("an entry withdrawn and an event moved")
}

// countingDB counts the queries asked of a transaction.
type countingDB struct {
	DB
	asked int
}

func (c *countingDB) Query(query string, args ...any) (*sql.Rows, error) {
	c.asked++
	return c.DB.Query(query, args...)
}

func (c *countingDB) QueryRow(query string, args ...any) *sql.Row {
	c.asked++
	return c.DB.QueryRow(query, args...)
}

// The organizer's views, the standings' deductions and the venue board ask no more queries of an event
// with more entries: at 2,000 entries one query for each would cost every
// command of every ring a quarter of a second (22.1, 22.2).
func TestViewsDoNotAskForEachEntry(t *testing.T) {
	r := newRing(t)
	r.goTo(r.entries["d"])
	r.scoreAll(r.entries["d"], "8.5")
	r.publish(r.entries["d"])
	views := map[string]func(q DB) error{
		"results": func(q DB) error { _, err := r.m.BuildResultsView(q, ResultsOptions{Organizer: true}); return err },
		"manage":  func(q DB) error { _, err := r.m.BuildManageView(q); return err },
		"venue":   func(q DB) error { _, err := r.m.BuildVenueView(q); return err },
		"display": func(q DB) error { _, err := r.m.BuildDisplayView(q, r.ring); return err },
		// Not a view, but asked for by every standings page after every publication (15.8).
		"deductions": func(q DB) error { _, err := r.m.ResultDeductions(q); return err },
	}
	ask := func() map[string]int {
		out := map[string]int{}
		r.read(func(tx *sql.Tx) error {
			for name, build := range views {
				q := &countingDB{DB: tx}
				if err := build(q); err != nil {
					return err
				}
				out[name] = q.asked
			}
			return nil
		})
		return out
	}
	before := ask()
	for _, key := range []string{"g", "h", "i", "j", "k"} {
		r.do(&EntryCreate{Key: "us/" + key, Event: r.us, Competitor: r.competitor("c"+key, "Competitor "+key)})
	}
	for name, n := range ask() {
		if n != before[name] {
			t.Errorf("%s: %d queries with five more entries, %d before", name, n, before[name])
		}
	}
}
