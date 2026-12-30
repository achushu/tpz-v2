package domain

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"tpz/internal/catalog"
	"tpz/internal/orderkey"
	"tpz/internal/store"
)

var (
	ctx   = context.Background()
	uswu  = RulesetRef{"uswu-ten-point", 2}
	iwuf  = RulesetRef{"iwuf-2024", 2}
	iwufB = RulesetRef{"iwuf-2024-ab", 2}
)

// fixture is an open store with a model whose identifiers count up.
type fixture struct {
	t     *testing.T
	s     *store.Store
	m     *Model
	n     int
	ring  string // the first ring's id
	rings []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	m := New(nil, &Counter{})
	s, err := store.Open(t.TempDir(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &fixture{t: t, s: s, m: m}
}

func (f *fixture) req() Request {
	f.n++
	return Request{ID: fmt.Sprintf("req%d", f.n), Actor: store.Actor{Kind: store.ActorUser, ID: "organizer"}, Device: "laptop"}
}

// do submits a command that must be accepted and returns its target id.
func (f *fixture) do(c Command) string {
	f.t.Helper()
	if _, err := f.m.Do(ctx, f.s, f.req(), c); err != nil {
		f.t.Fatalf("%s: %v", c.Kind(), err)
	}
	return c.Target()
}

// refuse submits a command that must be rejected with the code, and whose
// message mentions the text.
func (f *fixture) refuse(c Command, code, text string) *Rejection {
	f.t.Helper()
	_, err := f.m.Do(ctx, f.s, f.req(), c)
	r, ok := IsRejection(err)
	if !ok {
		f.t.Fatalf("%s was not rejected: %v", c.Kind(), err)
	}
	if r.Code != code {
		f.t.Errorf("%s rejected with %q, want %q: %v", c.Kind(), r.Code, code, r)
	}
	if !strings.Contains(r.Message, text) {
		f.t.Errorf("%s rejection %q does not mention %q", c.Kind(), r.Message, text)
	}
	return r
}

// setup creates a competition with labels and two rings.
func (f *fixture) setup() *fixture {
	f.t.Helper()
	f.do(&CompetitionCreate{Name: "Lakeside Wushu Open 2026", Theme: "red"})
	f.do(&LabelsSet{Category: CategoryGender, Values: []string{"Female", "Male"}})
	f.do(&LabelsSet{Category: CategoryExperience, Values: []string{"Beginner", "Intermediate", "Advanced"}})
	f.do(&LabelsSet{Category: CategoryAgeGroup, Values: []string{"Youth", "Adult"}})
	f.rings = []string{f.do(&RingCreate{Key: "ring-1", Name: "Ring 1"}), f.do(&RingCreate{Key: "ring-2", Name: "Ring 2"})}
	f.ring = f.rings[0]
	return f
}

func (f *fixture) read(fn func(tx *sql.Tx) error) {
	f.t.Helper()
	if err := f.s.Read(ctx, fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) verify() {
	f.t.Helper()
	if err := f.s.Verify(ctx); err != nil {
		f.t.Errorf("replay: %v", err)
	}
}

func (f *fixture) competitor(key, name string) string {
	return f.do(&CompetitorCreate{Key: key, Name: name, Gender: "Male", Experience: "Advanced"})
}

func (f *fixture) event(key, name string, ref RulesetRef, style string) string {
	return f.do(&EventCreate{Key: key, Name: name, Ring: f.ring, Ruleset: ref, Style: style, Labels: map[string]string{CategoryGender: "Male"}})
}

func keysOf[T any](items []T, key func(T) string) string {
	var out []string
	for _, x := range items {
		out = append(out, key(x))
	}
	return strings.Join(out, " ")
}

func TestCompetitionAndRings(t *testing.T) {
	f := newFixture(t)
	// Nothing before the competition exists.
	f.refuse(&RingCreate{Name: "Ring 1"}, CodeWrongState, "import a competition file first")
	f.refuse(&CompetitionCreate{Name: " "}, CodeInvalid, "name is required")
	f.setup()
	f.refuse(&CompetitionCreate{Name: "Another"}, CodeWrongState, "already holds")

	f.read(func(tx *sql.Tx) error {
		c, err := GetCompetition(tx)
		if err != nil {
			return err
		}
		if c.Name != "Lakeside Wushu Open 2026" || c.Theme != "red" || c.Status != StatusSetup || len(c.Settings) != 0 {
			t.Errorf("competition %+v", c)
		}
		rings, err := ListRings(tx)
		if err != nil {
			return err
		}
		if keysOf(rings, func(r Ring) string { return r.Key }) != "ring-1 ring-2" || !orderkey.Sorted([]string{rings[0].Order, rings[1].Order}) {
			t.Errorf("rings %+v", rings)
		}
		if rings[0].ID != "id001" || rings[0].Status != StatusActive {
			t.Errorf("ring %+v", rings[0])
		}
		return nil
	})

	// Settings patch: merge, and null removes.
	f.do(&CompetitionUpdate{Settings: Settings{"auto_advance": true, "result_seconds": 20.0}})
	f.do(&CompetitionUpdate{Theme: ptr("blue"), Settings: Settings{"auto_advance": nil}})
	f.read(func(tx *sql.Tx) error {
		c, _ := GetCompetition(tx)
		if c.Theme != "blue" || fmt.Sprint(c.Settings) != "map[result_seconds:20]" {
			t.Errorf("after update %+v", c)
		}
		// Every application is told the theme it keeps to (20.6, 14.8): the
		// join screen, a ring's seats, its display and the venue board.
		if info, err := GetJoinInfo(tx, f.m.Rulesets()); err != nil || info.Theme != "blue" {
			t.Errorf("join information: theme %q, %v", info.Theme, err)
		}
		if v, err := f.m.BuildRingView(tx, "id001", Viewer{Organizer: true}); err != nil || v.Theme != "blue" {
			t.Errorf("ring view: %+v, %v", v, err)
		}
		if v, err := f.m.BuildDisplayView(tx, "id001"); err != nil || v.Theme != "blue" {
			t.Errorf("display view: %+v, %v", v, err)
		}
		if v, err := f.m.BuildVenueView(tx); err != nil || v.Theme != "blue" {
			t.Errorf("venue view: %+v, %v", v, err)
		}
		return nil
	})

	// Placement and server-assigned keys.
	third := f.do(&RingCreate{Name: "Ring 0", Place: &Place{Before: f.rings[0]}})
	f.do(&RingCreate{Name: "Ring 1b", Place: &Place{After: f.rings[0]}})
	f.refuse(&RingCreate{Name: "x", Place: &Place{After: "nope"}}, CodeNotFound, "no such record")
	f.refuse(&RingCreate{Name: "x", Key: "ring-1"}, CodeDuplicate, `"ring-1" is already used by another ring`)
	f.refuse(&RingCreate{Name: "x", Key: " padded "}, CodeInvalid, "without surrounding spaces")
	f.read(func(tx *sql.Tx) error {
		rings, _ := ListRings(tx)
		if got := keysOf(rings, func(r Ring) string { return r.Name }); got != "Ring 0 Ring 1 Ring 1b Ring 2" {
			t.Errorf("ring order %q", got)
		}
		if !strings.HasPrefix(rings[0].Key, "tpz-") {
			t.Errorf("assigned key %q", rings[0].Key)
		}
		if id, _ := IDByKey(tx, "rings", "ring-2"); id != f.rings[1] {
			t.Errorf("IDByKey = %q", id)
		}
		return nil
	})

	// Update: rename, re-key, reorder, retire.
	f.do(&RingUpdate{ID: third, Name: ptr("Warm-up"), Key: ptr("warm-up"), Place: &Place{After: f.rings[1]}})
	f.refuse(&RingUpdate{ID: third, Key: ptr("ring-1")}, CodeDuplicate, "already used")
	f.do(&RingUpdate{ID: third, Key: ptr("warm-up")}) // its own key is fine
	f.refuse(&RingUpdate{ID: "nope", Name: ptr("x")}, CodeNotFound, "no such ring")
	f.refuse(&RingUpdate{ID: third, Status: ptr("deleted")}, CodeInvalid, "must be one of")
	f.event("e1", "Event in ring 1", uswu, "")
	f.refuse(&RingUpdate{ID: f.ring, Status: ptr(StatusRetired)}, CodeInUse, "still has 1 active event")
	f.do(&RingUpdate{ID: third, Status: ptr(StatusRetired)})
	f.refuse(&EventCreate{Name: "x", Ring: third, Ruleset: uswu}, CodeWrongState, "is retired")
	// No two rings have one name, however it is written, and a retired ring keeps its own (13.2).
	f.refuse(&RingCreate{Name: "ring 1 "}, CodeDuplicate, `a ring named "Ring 1" already exists`)
	f.refuse(&RingCreate{Name: "Warm-up"}, CodeDuplicate, `the retired ring "Warm-up" has this name; reinstate it instead`)
	f.refuse(&RingUpdate{ID: f.rings[1], Name: ptr("Ring 1")}, CodeDuplicate, "already exists")
	f.refuse(&RingUpdate{ID: f.rings[1], Name: ptr("Warm-up")}, CodeDuplicate, "retired ring")
	f.do(&RingUpdate{ID: f.rings[1], Name: ptr("RING 2")}) // its own name, written otherwise
	f.do(&RingUpdate{ID: f.rings[1], Name: ptr("Ring 2")})
	f.read(func(tx *sql.Tx) error {
		rings, _ := ListRings(tx)
		if got := keysOf(rings, func(r Ring) string { return r.Name + ":" + r.Status }); got != "Ring 1:active Ring 1b:active Ring 2:active Warm-up:retired" {
			t.Errorf("ring order %q", got)
		}
		return nil
	})
	// A retired ring has no active event: one is reinstated after its ring, or by moving it (13.2).
	f.do(&RingUpdate{ID: third, Status: ptr(StatusActive)})
	closed := f.do(&EventCreate{Name: "Closed", Ring: third, Ruleset: uswu})
	f.do(&EventUpdate{ID: closed, Status: ptr(StatusRetired)})
	f.do(&RingUpdate{ID: third, Status: ptr(StatusRetired)})
	f.refuse(&EventUpdate{ID: closed, Status: ptr(StatusActive)}, CodeWrongState, `ring "Warm-up" is retired`)
	f.do(&EventUpdate{ID: closed, Name: ptr("Closed for good")})
	f.do(&EventUpdate{ID: closed, Status: ptr(StatusActive), Ring: &f.ring, Confirm: Confirmed})
	f.do(&EventUpdate{ID: closed, Status: ptr(StatusRetired)})
	f.refuse(&EventUpdate{ID: closed, Status: ptr(StatusActive), Ring: &third}, CodeWrongState, `ring "Warm-up" is retired`)
	f.do(&EventUpdate{ID: closed, Status: ptr(StatusActive)})
	f.verify()
}

func TestLabelsAndCompetitors(t *testing.T) {
	f := newFixture(t).setup()
	f.refuse(&LabelsSet{Category: "shoe-size", Values: []string{"9"}}, CodeInvalid, "not a label category")
	f.refuse(&LabelsSet{Category: CategoryGender, Values: []string{"Female", "Female"}}, CodeDuplicate, "listed twice")
	f.refuse(&LabelsSet{Category: CategoryGender, Values: []string{""}}, CodeInvalid, "without surrounding spaces")

	id := f.do(&CompetitorCreate{Key: "reg-1042", Name: "Wei Zhang", Bib: "117", Team: "Northgate", Gender: "Male", Experience: "Advanced", AgeGroup: "Adult", Contact: "wei@example.org"})
	f.refuse(&CompetitorCreate{Name: "X", Gender: "Other"}, CodeInvalid, `"Other" is not one of the competition's gender labels`)
	f.refuse(&CompetitorCreate{Name: "X", Experience: "Pro"}, CodeInvalid, "experience labels")
	f.refuse(&CompetitorCreate{Name: "X", AgeGroup: "Senior"}, CodeInvalid, "age-group labels")
	f.refuse(&CompetitorCreate{Name: ""}, CodeInvalid, "name is required")
	f.refuse(&CompetitorCreate{Name: "Y", Key: "reg-1042"}, CodeDuplicate, "already used by another competitor")
	// A label in use cannot be removed; adding keeps it.
	f.refuse(&LabelsSet{Category: CategoryGender, Values: []string{"Female"}}, CodeInUse, `label "Male" is still used by 1 record`)
	f.do(&LabelsSet{Category: CategoryGender, Values: []string{"Female", "Male", "Mixed"}})

	f.do(&CompetitorUpdate{ID: id, Bib: ptr("118"), PublicBibOnly: ptr(true), Gender: ptr("")})
	f.refuse(&CompetitorUpdate{ID: id, Gender: ptr("Nope")}, CodeInvalid, "gender labels")
	f.refuse(&CompetitorUpdate{ID: "nope", Bib: ptr("1")}, CodeNotFound, "no such competitor")
	f.read(func(tx *sql.Tx) error {
		c, _ := GetCompetitor(tx, id)
		if c.Bib != "118" || !c.PublicBibOnly || c.Gender != "" || c.Name != "Wei Zhang" || c.Team != "Northgate" || c.Key != "reg-1042" || c.Contact != "wei@example.org" {
			t.Errorf("competitor %+v", c)
		}
		labels, _ := GetLabels(tx)
		if fmt.Sprint(labels[CategoryGender]) != "[Female Male Mixed]" || fmt.Sprint(labels[CategoryAgeGroup]) != "[Youth Adult]" {
			t.Errorf("labels %v", labels)
		}
		all, _ := ListCompetitors(tx)
		if len(all) != 1 {
			t.Errorf("%d competitors", len(all))
		}
		return nil
	})
	// Now the label is free to go.
	f.do(&LabelsSet{Category: CategoryGender, Values: []string{"Female"}})
	f.verify()
}

func TestEventsAndRulesetVersions(t *testing.T) {
	f := newFixture(t).setup()
	e1 := f.event("adv-cq-m", "Advanced Changquan Male", iwuf, "changquan")
	e2 := f.event("beg-cq", "Beginner Changquan", uswu, "changquan")
	f.refuse(&EventCreate{Name: "x", Ring: f.ring, Ruleset: RulesetRef{"iwuf-2024", 9}}, CodeRuleset, "ruleset iwuf-2024 v9 is not loaded")
	f.refuse(&EventCreate{Name: "x", Ring: f.ring, Ruleset: iwuf, Style: "capoeira"}, CodeInvalid, `has no style "capoeira"`)
	e3 := f.do(&EventCreate{Name: "any style under USWU", Ring: f.ring, Ruleset: uswu, Style: "capoeira"})
	f.refuse(&EventCreate{Name: "x", Ring: "nope", Ruleset: uswu}, CodeNotFound, "no such ring")
	f.refuse(&EventCreate{Name: "x", Ring: f.ring, Ruleset: uswu, Labels: map[string]string{"shoe": "9"}}, CodeInvalid, "not a label category")
	f.refuse(&EventCreate{Name: "x", Ring: f.ring, Ruleset: uswu, Labels: map[string]string{CategoryGender: "Other"}}, CodeInvalid, "gender labels")
	f.refuse(&EventCreate{Name: "x", Ring: f.ring, Ruleset: iwuf, PairingAllowed: ptr(true)}, CodeInvalid, "does not allow paired routines")
	f.do(&EventCreate{Key: "beg-cq-nopair", Name: "Beginner, no pairing", Ring: f.ring, Ruleset: uswu, PairingAllowed: ptr(false)})

	f.read(func(tx *sql.Tx) error {
		events, _ := ListEvents(tx, f.ring)
		if got := keysOf(events, func(e Event) string { return fmt.Sprintf("%s:%v", e.Key, e.PairingAllowed) }); got != "adv-cq-m:false beg-cq:true tpz-id005:true beg-cq-nopair:false" {
			t.Errorf("events %q", got)
		}
		if events[0].Ruleset != iwuf || events[0].Style != "changquan" || events[0].Labels[CategoryGender] != "Male" || events[0].RingID != f.ring {
			t.Errorf("event %+v", events[0])
		}
		return nil
	})

	// A new version of a ruleset leaves events on the version they reference (3.5).
	src := strings.Replace(string(catalog.ShippedSources()["uswu-ten-point.yaml"]), "version: 2", "version: 3", 1)
	f.do(&RulesetAdd{Source: src})
	f.refuse(&RulesetAdd{Source: src}, CodeDuplicate, "uswu-ten-point v3 already exists")
	f.refuse(&RulesetAdd{Source: string(catalog.ShippedSources()["uswu-ten-point.yaml"])}, CodeDuplicate, "v2 already exists")
	f.refuse(&RulesetAdd{Source: "format: 1\nid: broken\n"}, CodeRuleset, "problem")
	f.read(func(tx *sql.Tx) error {
		e, _ := GetEvent(tx, e2)
		if e.Ruleset != uswu {
			t.Errorf("event moved to %v on its own", e.Ruleset)
		}
		added, _ := ListRulesets(tx)
		if fmt.Sprint(added) != "[uswu-ten-point v3]" {
			t.Errorf("added rulesets %v", added)
		}
		if d, err := f.m.Rulesets().Get(tx, RulesetRef{"uswu-ten-point", 3}); err != nil || d == nil || d.Version != 3 {
			t.Errorf("Get v3: %v %v", d, err)
		}
		return nil
	})
	f.do(&EventUpdate{ID: e2, Ruleset: &RulesetRef{"uswu-ten-point", 3}})
	f.refuse(&EventUpdate{ID: e2, Ruleset: &RulesetRef{"uswu-ten-point", 4}}, CodeRuleset, "not loaded")

	// Pairing follows the ruleset on a ruleset change unless set explicitly (23.14).
	f.do(&EventUpdate{ID: e1, Ruleset: &uswu, Style: ptr("")})
	f.read(func(tx *sql.Tx) error {
		e, _ := GetEvent(tx, e1)
		if !e.PairingAllowed || e.Ruleset != uswu {
			t.Errorf("after ruleset change %+v", e)
		}
		return nil
	})
	f.refuse(&EventUpdate{ID: e1, Ruleset: &iwuf, PairingAllowed: ptr(true)}, CodeInvalid, "does not allow paired")
	f.do(&EventUpdate{ID: e1, Ruleset: &iwuf, Style: ptr("nanquan"), PairingAllowed: ptr(false)})
	f.refuse(&EventUpdate{ID: e1, Style: ptr("ballet")}, CodeInvalid, `no style "ballet"`)

	// Move to the other ring, rename, re-key, relabel, reorder.
	f.do(&EventUpdate{ID: e1, Ring: &f.rings[1], Name: ptr("Advanced Nanquan Male"), Key: ptr("adv-nq-m"), Labels: &map[string]string{CategoryExperience: "Advanced"}, Confirm: Confirmed})
	f.refuse(&EventUpdate{ID: e1, Ring: ptr("nope")}, CodeNotFound, "no such ring")
	f.refuse(&EventUpdate{ID: e1, Key: ptr("beg-cq")}, CodeDuplicate, "already used by another event")
	f.refuse(&EventUpdate{ID: "nope", Name: ptr("x")}, CodeNotFound, "no such event")
	f.do(&EventUpdate{ID: e2, Place: &Place{Before: e3}}) // its current position, still valid
	f.read(func(tx *sql.Tx) error {
		e, _ := GetEvent(tx, e1)
		if e.RingID != f.rings[1] || e.Name != "Advanced Nanquan Male" || e.Key != "adv-nq-m" || fmt.Sprint(e.Labels) != "map[experience:Advanced]" || e.Style != "nanquan" {
			t.Errorf("after move %+v", e)
		}
		r1, _ := ListEvents(tx, f.ring)
		r2, _ := ListEvents(tx, f.rings[1])
		if len(r1) != 3 || len(r2) != 1 {
			t.Errorf("events per ring %d %d", len(r1), len(r2))
		}
		all, _ := ListEvents(tx, "")
		if got := keysOf(all, func(e Event) string { return e.Key }); got != "beg-cq tpz-id005 beg-cq-nopair adv-nq-m" {
			t.Errorf("all events %q", got)
		}
		return nil
	})

	// Retiring.
	comp := f.competitor("c1", "Wei Zhang")
	f.do(&EntryCreate{Event: e2, Competitor: comp})
	f.refuse(&EventUpdate{ID: e2, Status: ptr(StatusRetired)}, CodeInUse, "still has 1 active entry")
	f.do(&EventUpdate{ID: e1, Status: ptr(StatusRetired)})
	f.refuse(&EntryCreate{Event: e1, Competitor: comp}, CodeWrongState, "is retired")
	f.verify()
}

func TestEventRulesetChangeNeedsConfirmationWhenRoutinesHaveInputs(t *testing.T) {
	f := newFixture(t).setup()
	e := f.event("e", "Event", uswu, "")
	saved := RoutinesHaveInputs
	defer func() { RoutinesHaveInputs = saved }()
	RoutinesHaveInputs = func(DB, string) (bool, error) { return true, nil }

	src := strings.Replace(string(catalog.ShippedSources()["uswu-ten-point.yaml"]), "version: 2", "version: 3", 1)
	f.do(&RulesetAdd{Source: src})
	v3 := RulesetRef{"uswu-ten-point", 3}
	f.refuse(&EventUpdate{ID: e, Ruleset: &v3}, CodeConfirmation, "confirm with keep")
	f.refuse(&EventUpdate{ID: e, Ruleset: &iwufB}, CodeConfirmation, "confirm with discard")
	f.refuse(&EventUpdate{ID: e, Ruleset: &iwufB, Confirm: "keep"}, CodeConfirmation, "confirm with discard")
	f.do(&EventUpdate{ID: e, Ruleset: &v3, Confirm: "keep"})
	f.do(&EventUpdate{ID: e, Ruleset: &iwufB, Confirm: "discard"})
	f.do(&EventUpdate{ID: e, Name: ptr("renamed, same ruleset")})
	f.verify()
}

func TestEntriesAndDeclaredContent(t *testing.T) {
	f := newFixture(t).setup()
	iw := f.event("adv-cq-m", "Advanced Changquan Male", iwuf, "changquan")
	us := f.event("beg-cq", "Beginner Changquan", uswu, "")
	c1 := f.competitor("reg-1", "Wei Zhang")
	c2 := f.competitor("reg-2", "Li Na")
	c3 := f.competitor("reg-3", "Kim Lee")

	sheet := []string{"312A+323B+1", "323A+3", "143B", ""}
	en1 := f.do(&EntryCreate{Key: "adv-cq-m/reg-1", Event: iw, Competitor: c1, Declared: sheet})
	en2 := f.do(&EntryCreate{Event: iw, Competitor: c2}) // no sheet yet
	f.refuse(&EntryCreate{Event: iw, Competitor: c1}, CodeDuplicate, "already entered")
	f.refuse(&EntryCreate{Event: iw, Competitor: "nope"}, CodeNotFound, "no such competitor")
	f.refuse(&EntryCreate{Event: "nope", Competitor: c1}, CodeNotFound, "no such event")
	f.refuse(&EntryCreate{Event: iw, Competitor: c3, Declared: []string{"999Z", "", "", ""}}, CodeRuleset, `section 1, "999Z": code is not in the ruleset's difficulty tables`)
	f.refuse(&EntryCreate{Event: iw, Competitor: c3, Declared: []string{"312A"}}, CodeRuleset, "1 sections declared; the ruleset has 4")
	f.refuse(&EntryCreate{Event: us, Competitor: c1, Declared: sheet}, CodeRuleset, "takes no declared content")
	en3 := f.do(&EntryCreate{Event: us, Competitor: c1})
	f.do(&EntryCreate{Event: iw, Competitor: c3, Place: &Place{Before: en1}})

	f.read(func(tx *sql.Tx) error {
		entries, _ := ListEntries(tx, iw)
		if got := keysOf(entries, func(e Entry) string { return e.CompetitorID }); got != c3+" "+c1+" "+c2 {
			t.Errorf("running order %q", got)
		}
		e, _ := GetEntry(tx, en1)
		if e.Key != "adv-cq-m/reg-1" || fmt.Sprint(e.Declared) != fmt.Sprint(sheet) || e.Status != StatusActive {
			t.Errorf("entry %+v", e)
		}
		if e2, _ := GetEntry(tx, en2); e2.Declared != nil {
			t.Errorf("entry without a sheet has %v", e2.Declared)
		}
		r, _ := GetRoutine(tx, en1)
		if r == nil || r.State != RoutineScoring || r.Attempt != 1 {
			t.Errorf("routine %+v", r)
		}
		return nil
	})

	// Declared content added and cleared later; moved; withdrawn and reinstated.
	f.do(&EntryUpdate{ID: en2, Declared: &sheet})
	f.refuse(&EntryUpdate{ID: en2, Declared: &[]string{"", "", "", "445A+9+1"}}, CodeRuleset, "section 4")
	f.do(&EntryUpdate{ID: en2, Declared: &[]string{}})
	f.do(&EntryUpdate{ID: en1, Place: &Place{After: en2}})
	f.do(&EntryUpdate{ID: en2, Status: ptr(StatusWithdrawn)})
	f.refuse(&EntryCreate{Event: iw, Competitor: c2}, CodeDuplicate, "reinstate it instead")
	f.refuse(&EntryUpdate{ID: en2, Status: ptr("gone")}, CodeInvalid, "must be one of")
	f.refuse(&EntryUpdate{ID: "nope", Key: ptr("k")}, CodeNotFound, "no such entry")
	f.refuse(&EntryUpdate{ID: en3, Key: ptr("adv-cq-m/reg-1")}, CodeDuplicate, "already used by another entry")
	f.read(func(tx *sql.Tx) error {
		entries, _ := ListEntries(tx, iw)
		if got := keysOf(entries, func(e Entry) string { return e.CompetitorID + ":" + e.Status }); got != c3+":active "+c2+":withdrawn "+c1+":active" {
			t.Errorf("running order %q", got)
		}
		if e, _ := GetEntry(tx, en2); e.Declared != nil {
			t.Errorf("cleared sheet is %v", e.Declared)
		}
		return nil
	})
	f.do(&EntryUpdate{ID: en2, Status: ptr(StatusActive)})

	// Moving to another event re-validates the sheet under its ruleset, and
	// the competitor may not be entered there already.
	f.refuse(&EntryUpdate{ID: en1, Event: &us}, CodeDuplicate, "already entered")
	us2 := f.event("beg-cq-2", "Beginner Changquan 2", uswu, "")
	f.refuse(&EntryUpdate{ID: en1, Event: &us2}, CodeRuleset, "takes no declared content")
	f.do(&EntryUpdate{ID: en1, Event: &us2, Declared: &[]string{}})
	f.read(func(tx *sql.Tx) error {
		e, _ := GetEntry(tx, en1)
		if e.EventID != us2 || e.Declared != nil {
			t.Errorf("moved entry %+v", e)
		}
		return nil
	})
	f.verify()
}

func TestEntryMoveBackAndRulesetChangeRevalidation(t *testing.T) {
	f := newFixture(t).setup()
	iw := f.event("iw", "IWUF", iwuf, "changquan")
	us := f.event("us", "USWU", uswu, "")
	c1 := f.competitor("reg-1", "Wei Zhang")
	en := f.do(&EntryCreate{Key: "iw/reg-1", Event: iw, Competitor: c1, Declared: []string{"312A+324B", "", "", ""}})
	// Out to USWU (sheet must go) and back in, at the end of the order.
	f.do(&EntryUpdate{ID: en, Event: &us, Declared: &[]string{}})
	f.do(&EntryUpdate{ID: en, Event: &iw, Declared: &[]string{"", "323A+3", "", ""}})
	f.read(func(tx *sql.Tx) error {
		e, _ := GetEntry(tx, en)
		if e.EventID != iw || fmt.Sprint(e.Declared) != "[ 323A+3  ]" {
			t.Errorf("entry %+v", e)
		}
		return nil
	})
	// An event's ruleset change is refused while an entry's sheet has no meaning under it.
	f.refuse(&EventUpdate{ID: iw, Ruleset: &iwufB}, CodeRuleset, "entry iw/reg-1: ruleset iwuf-2024-ab v2 takes no declared content")
	// The same codes read under another style are still codes (2.10).
	f.do(&EventUpdate{ID: iw, Style: ptr("taijiquan")})
	f.do(&EntryUpdate{ID: en, Declared: &[]string{}})
	f.do(&EventUpdate{ID: iw, Ruleset: &iwufB})
	f.verify()
}

func TestPublishedEntryNeedsConfirmation(t *testing.T) {
	f := newFixture(t).setup()
	e1 := f.event("e1", "One", uswu, "")
	e2 := f.event("e2", "Two", uswu, "")
	c := f.competitor("c", "Wei Zhang")
	en := f.do(&EntryCreate{Event: e1, Competitor: c})
	// Publishing arrives with the ring controller; stand in for it.
	if _, err := f.s.Transact(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec("UPDATE routines SET state=? WHERE entry_id=?", RoutinePublished, en)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.refuse(&EntryUpdate{ID: en, Status: ptr(StatusWithdrawn)}, CodeConfirmation, "published result")
	f.refuse(&EntryUpdate{ID: en, Event: &e2}, CodeConfirmation, `changes the rankings of "Two"`)
	f.do(&EntryUpdate{ID: en, Place: &Place{}}) // reordering within the event needs none
	f.do(&EntryUpdate{ID: en, Status: ptr(StatusWithdrawn), Confirm: Confirmed})
	f.do(&EntryUpdate{ID: en, Status: ptr(StatusActive)}) // reinstating needs none
	f.do(&EntryUpdate{ID: en, Event: &e2, Confirm: Confirmed})
}

func TestBatchIsAllOrNothing(t *testing.T) {
	f := newFixture(t).setup()
	_, err := f.m.Submit(ctx, f.s, f.req(),
		&CompetitorCreate{Key: "a", Name: "A"},
		&CompetitorCreate{Key: "b", Name: "B"},
		&CompetitorCreate{Key: "a", Name: "A again"},
	)
	if r, ok := IsRejection(err); !ok || r.Code != CodeDuplicate || !strings.Contains(err.Error(), "command 3 of 3") {
		t.Fatalf("batch error %v", err)
	}
	f.read(func(tx *sql.Tx) error {
		all, _ := ListCompetitors(tx)
		if len(all) != 0 {
			t.Errorf("%d competitors after a refused batch", len(all))
		}
		return nil
	})
	entries, err := f.m.Submit(ctx, f.s, Request{ID: "batch", Actor: store.Actor{Kind: store.ActorUser, ID: "o"}},
		&CompetitorCreate{Key: "a", Name: "A"}, &CompetitorCreate{Key: "b", Name: "B"})
	if err != nil || len(entries) != 2 || entries[0].ID != "batch#1" || entries[1].ID != "batch#2" || entries[1].Target != "id006" {
		t.Fatalf("batch %+v %v", entries, err)
	}
	// A batch may use what it creates, referring to it by record key: a
	// competitor entered in an event, all three new.
	entries, err = f.m.Submit(ctx, f.s, f.req(),
		&EventCreate{Key: "ev", Name: "Event", RingKey: "ring-2", Ruleset: uswu},
		&CompetitorCreate{Key: "c", Name: "C"},
		&EntryCreate{Key: "ev/c", EventKey: "ev", CompetitorKey: "c"},
	)
	if err != nil || len(entries) != 3 {
		t.Fatalf("batch with references %v", err)
	}
	f.refuse(&EntryCreate{EventKey: "nope", CompetitorKey: "c"}, CodeNotFound, `no event with record key "nope"`)
	f.refuse(&EntryCreate{EventKey: "ev"}, CodeInvalid, "competitor is required")
	f.refuse(&EventCreate{Name: "x", RingKey: "ring-9", Ruleset: uswu}, CodeNotFound, `no ring with record key "ring-9"`)
	f.read(func(tx *sql.Tx) error {
		ev, _ := IDByKey(tx, "events", "ev")
		e, _ := GetEvent(tx, ev)
		if e.RingID != f.rings[1] {
			t.Errorf("event by ring key %+v", e)
		}
		list, _ := ListEntries(tx, ev)
		if len(list) != 1 || list[0].Key != "ev/c" {
			t.Errorf("entries %+v", list)
		}
		return nil
	})
	f.do(&EntryUpdate{ID: entries[2].Target, EventKey: "ev"}) // same event by key: a no-op move
	// Placement by record key.
	f.do(&CompetitorCreate{Key: "d", Name: "D"})
	f.do(&EntryCreate{Key: "ev/d", EventKey: "ev", CompetitorKey: "d", Place: &Place{BeforeKey: "ev/c"}})
	f.refuse(&EntryCreate{Key: "ev/x", EventKey: "ev", CompetitorKey: "a", Place: &Place{AfterKey: "nope"}}, CodeNotFound, `no entry with record key "nope"`)
	f.read(func(tx *sql.Tx) error {
		ev, _ := IDByKey(tx, "events", "ev")
		list, _ := ListEntries(tx, ev)
		if got := keysOf(list, func(e Entry) string { return e.Key }); got != "ev/d ev/c" {
			t.Errorf("order by key placement %q", got)
		}
		return nil
	})
	f.verify()
}

func TestPayloadsAreCompleteAndReplayable(t *testing.T) {
	f := newFixture(t).setup()
	c := f.competitor("c", "Wei Zhang")
	e := f.event("e", "Event", iwuf, "changquan")
	f.do(&EntryCreate{Event: e, Competitor: c, Declared: []string{"312A+324B", "", "", ""}, Place: &Place{}})
	entries, err := f.s.Entries(ctx, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	last := entries[len(entries)-1]
	var payload map[string]any
	json.Unmarshal(last.Payload, &payload)
	for _, k := range []string{"id", "routine_id", "key", "order"} {
		if s, _ := payload[k].(string); s == "" {
			t.Errorf("entry.create payload lacks %s: %s", k, last.Payload)
		}
	}
	if payload["id"] != "id006" || payload["routine_id"] != "id007" || payload["order"] != orderkey.First || payload["key"] != "tpz-id005" {
		t.Errorf("payload %s", last.Payload)
	}
	cmd, err := Decode(last.Kind, last.Payload)
	if err != nil || cmd.Kind() != "entry.create" || cmd.Target() != "id006" {
		t.Errorf("Decode: %v %v", cmd, err)
	}
	if _, err := Decode("nothing.at-all", []byte("{}")); err == nil {
		t.Error("unknown kind decoded")
	}
	kinds := strings.Join(Kinds(), " ")
	for _, k := range []string{"competition.create", "labels.set", "ring.create", "competitor.update", "event.update", "entry.create", "ruleset.add"} {
		if !strings.Contains(kinds, k) {
			t.Errorf("kind %s missing from %s", k, kinds)
		}
	}
	f.verify()
}

func ptr[T any](v T) *T { return &v }
