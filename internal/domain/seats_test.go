package domain

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"tpz/internal/store"
)

// seated sets up a competition with one ring of n judge seats and a
// timekeeper, an IWUF and a USWU event in it, and returns the seats by label.
func seated(t *testing.T, judges int) (*fixture, map[string]Seat, string, string) {
	t.Helper()
	f := newFixture(t).setup()
	f.do(&RingSeats{Ring: f.ring, Judges: judges, Timekeeper: true})
	iw := f.event("iw", "IWUF", iwuf, "changquan")
	us := f.event("us", "USWU", uswu, "")
	seats := map[string]Seat{}
	f.read(func(tx *sql.Tx) error {
		list, err := ListSeats(tx, f.ring)
		for _, s := range list {
			seats[s.Label()] = s
		}
		return err
	})
	return f, seats, iw, us
}

func (f *fixture) as(actor store.Actor, device string, c Command) error {
	f.n++
	_, err := f.m.Do(ctx, f.s, Request{ID: fmt.Sprintf("req%d", f.n), Actor: actor, Device: device}, c)
	return err
}

func seatActor(s Seat) store.Actor { return store.Actor{Kind: store.ActorSeat, ID: s.ID} }

func TestRingSeatsAndLayoutProposal(t *testing.T) {
	f, seats, iw, us := seated(t, 10)
	if len(seats) != 12 || seats["Head judge"].Kind != SeatHead || seats["Judge 10"].Number != 10 || seats["Timekeeper"].Kind != SeatTimekeeper {
		t.Fatalf("seats %v", seats)
	}
	f.read(func(tx *sql.Tx) error {
		layouts, err := RingLayouts(tx, f.m.Rulesets(), f.ring)
		if err != nil {
			return err
		}
		if len(layouts) != 2 {
			t.Fatalf("%d layouts", len(layouts))
		}
		// IWUF with ten seats: A gets 3, B 4, C 3 (minimums first, then
		// defaults in panel order), everything valid.
		iwl := layouts[0]
		if iwl.Ruleset != iwuf || !iwl.Valid || iwl.Edited || fmt.Sprint(iwl.Sizes) != "map[A:3 B:4 C:3]" {
			t.Errorf("IWUF layout %+v", iwl)
		}
		if iwl.Assignments[1].String() != "A1" || iwl.Assignments[4].String() != "B1" || iwl.Assignments[8].String() != "C1" || iwl.Assignments[10].String() != "C3" {
			t.Errorf("IWUF assignments %v", iwl.Assignments)
		}
		// USWU: score gets its default 5, the other five stand by.
		usl := layouts[1]
		if usl.Ruleset != uswu || !usl.Valid || fmt.Sprint(usl.Sizes) != "map[score:5]" || !usl.Assignments[6].Standby() || usl.Assignments[5].String() != "score5" {
			t.Errorf("USWU layout %+v", usl)
		}
		return nil
	})
	_ = iw
	_ = us

	// Five seats: USWU valid (4 minimum), IWUF short on C (design §2.5).
	f.do(&RingSeats{Ring: f.ring, Judges: 5, Timekeeper: true})
	f.read(func(tx *sql.Tx) error {
		iwl, _ := LayoutFor(tx, f.m.Rulesets(), f.ring, iwuf)
		if iwl.Valid || len(iwl.Problems) != 1 || !strings.Contains(iwl.Problems[0], "panel C has 1 position(s); it needs at least 3, and a size of 3") || fmt.Sprint(iwl.Sizes) != "map[A:3 B:1 C:1]" {
			t.Errorf("IWUF with five seats %+v", iwl)
		}
		usl, _ := LayoutFor(tx, f.m.Rulesets(), f.ring, uswu)
		if !usl.Valid || usl.Sizes["score"] != 5 {
			t.Errorf("USWU with five seats %+v", usl)
		}
		if n, _ := JudgeSeatCount(tx, f.ring); n != 5 {
			t.Errorf("%d judge seats", n)
		}
		return nil
	})
	// Three seats: USWU short too.
	f.do(&RingSeats{Ring: f.ring, Judges: 3, Timekeeper: false})
	f.read(func(tx *sql.Tx) error {
		usl, _ := LayoutFor(tx, f.m.Rulesets(), f.ring, uswu)
		if usl.Valid || !strings.Contains(usl.Problems[0], "panel score has 3 position(s); it needs at least 4") {
			t.Errorf("USWU with three seats %+v", usl)
		}
		list, _ := ListSeats(tx, f.ring)
		if len(list) != 4 {
			t.Errorf("%d seats after removing the timekeeper and seven judges", len(list))
		}
		return nil
	})
	f.refuse(&RingSeats{Ring: f.ring, Judges: 51}, CodeInvalid, "between 0 and 50")
	f.refuse(&RingSeats{Ring: "nope", Judges: 5}, CodeNotFound, "no such ring")
	f.verify()
}

func TestLayoutEditsAndPositionResolution(t *testing.T) {
	f, seats, iw, us := seated(t, 6)
	c := f.competitor("c", "Wei Zhang")
	iwEntry := f.do(&EntryCreate{Event: iw, Competitor: c})
	usEntry := f.do(&EntryCreate{Event: us, Competitor: c})

	// An edit giving panel A two positions is refused with minimum and sizes.
	bad := map[int]Assignment{1: {"A", 1}, 2: {"A", 2}, 3: {"B", 1}, 4: {"C", 1}, 5: {"C", 2}, 6: {"C", 3}}
	r := f.refuse(&LayoutSet{Ring: f.ring, Ruleset: iwuf, Assignments: bad}, CodeInvalid, "panel A has 2 position(s); it needs at least 3, and a size of 3")
	if ps, ok := r.Details.([]string); !ok || len(ps) != 1 {
		t.Errorf("details %v", r.Details)
	}
	f.refuse(&LayoutSet{Ring: f.ring, Ruleset: iwuf, Assignments: map[int]Assignment{7: {"A", 1}}}, CodeInvalid, "seat 7 does not exist")
	f.refuse(&LayoutSet{Ring: f.ring, Ruleset: uswu, Assignments: map[int]Assignment{1: {"score", 1}, 2: {"score", 1}, 3: {"score", 2}, 4: {"score", 3}}}, CodeInvalid, "given to two seats")
	f.refuse(&LayoutSet{Ring: f.ring, Ruleset: uswu, Assignments: map[int]Assignment{1: {"score", 1}, 2: {"score", 2}, 3: {"score", 3}, 4: {"score", 5}}}, CodeInvalid, "no position 4")
	f.refuse(&LayoutSet{Ring: f.ring, Ruleset: uswu, Assignments: map[int]Assignment{1: {"judges", 1}}}, CodeInvalid, `panel "judges", which the ruleset does not have`)
	f.refuse(&LayoutSet{Ring: f.ring, Ruleset: RulesetRef{"iwuf-2024", 9}, Assignments: nil}, CodeRuleset, "not loaded")

	// A valid edit: judges 4–6 on A, 1–3 on C, nobody on B? B needs 1.
	edit := map[int]Assignment{4: {"A", 1}, 5: {"A", 2}, 6: {"A", 3}, 1: {"C", 1}, 2: {"C", 2}, 3: {"C", 3}}
	f.refuse(&LayoutSet{Ring: f.ring, Ruleset: iwuf, Assignments: edit}, CodeInvalid, "panel B has 0 position(s); it needs at least 1")
	f.do(&RingSeats{Ring: f.ring, Judges: 7, Timekeeper: true})
	edit[7] = Assignment{"B", 1}
	f.do(&LayoutSet{Ring: f.ring, Ruleset: iwuf, Assignments: edit})

	j1, j4, j7 := seats["Judge 1"], seats["Judge 4"], Seat{}
	f.read(func(tx *sql.Tx) error {
		for _, s := range mustList(ListSeats(tx, f.ring)) {
			if s.Label() == "Judge 7" {
				j7 = s
			}
		}
		l, _ := LayoutFor(tx, f.m.Rulesets(), f.ring, iwuf)
		if !l.Edited || !l.Valid || l.Assignments[1].String() != "C1" || l.Assignments[4].String() != "A1" {
			t.Errorf("edited layout %+v", l)
		}
		// Resolution per routine: the same seat is C1 for the IWUF entry and
		// score1 for the USWU entry (4.4 needs no command).
		a, ev, err := PositionFor(tx, f.m.Rulesets(), j1, iwEntry)
		if err != nil || a.String() != "C1" || ev.ID != iw {
			t.Errorf("Judge 1 on IWUF: %v %v %v", a, ev, err)
		}
		a, _, _ = PositionFor(tx, f.m.Rulesets(), j1, usEntry)
		if a.String() != "score1" {
			t.Errorf("Judge 1 on USWU: %v", a)
		}
		a, _, _ = PositionFor(tx, f.m.Rulesets(), j7, usEntry)
		if !a.Standby() {
			t.Errorf("Judge 7 on USWU: %v", a)
		}
		a, _, _ = PositionFor(tx, f.m.Rulesets(), seats["Head judge"], iwEntry)
		if !a.Standby() {
			t.Errorf("head judge has a panel position %v", a)
		}
		if _, _, err := PositionFor(tx, f.m.Rulesets(), j4, "nope"); err == nil {
			t.Error("unknown routine resolved")
		}
		// The join screen names each judge seat's position under the layout
		// of the event the ring starts with (4.7); other seats have none.
		info, err := GetJoinInfo(tx, f.m.Rulesets())
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, r := range info.Rings {
			if r.ID == f.ring {
				for _, s := range r.Seats {
					got[s.Label] = s.Position
				}
			}
		}
		if got["Judge 1"] != "C1" || got["Judge 4"] != "A1" || got["Judge 7"] != "B1" || got["Head judge"] != "" || got["Timekeeper"] != "" {
			t.Errorf("join positions %v", got)
		}
		return nil
	})
	// Fewer seats re-validate the edited layout: seat 7 (B1) is gone.
	f.do(&RingSeats{Ring: f.ring, Judges: 6, Timekeeper: true})
	f.read(func(tx *sql.Tx) error {
		l, _ := LayoutFor(tx, f.m.Rulesets(), f.ring, iwuf)
		if l.Valid || !l.Edited || !strings.Contains(l.Problems[0], "panel B has 0") {
			t.Errorf("edited layout after losing a seat %+v", l)
		}
		return nil
	})
	f.do(&LayoutReset{Ring: f.ring, Ruleset: iwuf})
	f.refuse(&LayoutReset{Ring: f.ring, Ruleset: iwuf}, CodeWrongState, "no edited layout")
	f.read(func(tx *sql.Tx) error {
		l, _ := LayoutFor(tx, f.m.Rulesets(), f.ring, iwuf)
		if l.Edited || l.Valid || fmt.Sprint(l.Sizes) != "map[A:3 B:1 C:2]" {
			t.Errorf("proposal with six seats %+v", l)
		}
		return nil
	})
	f.verify()
}

func mustList[T any](v []T, err error) []T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestEventMoveChecksTheDestinationLayout(t *testing.T) {
	f, _, iw, _ := seated(t, 10)
	// Ring 2 has no seats at all.
	err := f.as(store.Actor{Kind: store.ActorUser, ID: "o"}, "", &EventUpdate{ID: iw, Ring: &f.rings[1]})
	r, ok := IsRejection(err)
	if !ok || r.Code != CodeConfirmation || !strings.Contains(r.Message, `ring "Ring 2" cannot run iwuf-2024 v1 with its seats`) || !strings.Contains(r.Message, "panel A has 0") {
		t.Fatalf("move into a ring without seats: %v", err)
	}
	if l, ok := r.Details.(*Layout); !ok || l.Valid || l.RingID != f.rings[1] {
		t.Errorf("details %+v", r.Details)
	}
	f.do(&EventUpdate{ID: iw, Ring: &f.rings[1], Confirm: Confirmed})
	// With seats the move needs no confirmation.
	f.do(&RingSeats{Ring: f.rings[1], Judges: 11})
	f.do(&EventUpdate{ID: iw, Ring: &f.ring})
	f.do(&EventUpdate{ID: iw, Ring: &f.rings[1]})
	f.verify()
}

func TestEntitlementTable(t *testing.T) {
	f, seats, _, _ := seated(t, 3)
	user := Request{Actor: store.Actor{Kind: store.ActorUser, ID: "o"}}
	device := Request{Actor: store.Actor{Kind: store.ActorDevice, ID: "d"}, Device: "d"}
	head := Request{Actor: seatActor(seats["Head judge"])}
	tk := Request{Actor: seatActor(seats["Timekeeper"])}
	judge := Request{Actor: seatActor(seats["Judge 1"])}
	system := Request{Actor: store.Actor{Kind: store.ActorSystem}}
	nobody := Request{Actor: store.Actor{Kind: store.ActorSeat, ID: "gone"}}
	cases := []struct {
		req  Request
		kind string
		ok   bool
	}{
		{user, "competitor.create", true}, {judge, "competitor.create", false}, {head, "ring.update", false},
		{user, "layout.set", true}, {head, "layout.set", false},
		{user, "ring.seats", true}, {head, "ring.seats", false},
		{user, "seat.assign", true}, {device, "seat.assign", false}, {device, "seat.claim", true}, {judge, "seat.release", true}, {judge, "seat.name", false},
		{head, "ring.next", true}, {judge, "ring.next", false}, {system, "ring.next", true}, {user, "ring.next", false},
		{tk, "timer.start", true}, {head, "timer.start", true}, {judge, "timer.start", false},
		{judge, "score.submit", true}, {head, "score.submit", true}, {user, "score.submit", true}, {tk, "score.submit", false},
		{judge, "mark.add", true}, {judge, "checklist.submit", true}, {judge, "publish", false}, {head, "publish", true},
		{head, "reopen", true}, {user, "reopen", true}, {judge, "reopen", false},
		{head, "adjustment.add", true}, {judge, "adjustment.add", false},
		{nobody, "score.submit", false}, {device, "score.submit", false},
	}
	f.read(func(tx *sql.Tx) error {
		for _, c := range cases {
			err := Entitled(tx, c.req, c.kind)
			if (err == nil) != c.ok {
				t.Errorf("%s/%s %s: ok=%v (%v)", c.req.Actor.Kind, c.req.Actor.ID, c.kind, err == nil, err)
			}
			if r, ok := IsRejection(err); err != nil && (!ok || r.Code != "not-entitled") {
				t.Errorf("%s: %v is not a not-entitled rejection", c.kind, err)
			}
		}
		return nil
	})
}
