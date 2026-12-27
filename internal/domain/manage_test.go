package domain

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Day-of management (Requirement 13): merging competitors, ring breaks,
// the live-routine guard and the management view.

func TestCompetitorMerge(t *testing.T) {
	r := newRing(t)
	a, b := r.entries["a"], r.entries["d"]
	var ea, eb *Entry
	r.read(func(tx *sql.Tx) error { ea, _ = GetEntry(tx, a); eb, _ = GetEntry(tx, b); return nil })
	// The source's entries move to the target; the source is retired.
	r.do(&CompetitorMerge{Into: ea.CompetitorID, From: eb.CompetitorID})
	r.read(func(tx *sql.Tx) error {
		e, _ := GetEntry(tx, b)
		if e.CompetitorID != ea.CompetitorID {
			t.Errorf("entry not moved: %+v", e)
		}
		c, _ := GetCompetitor(tx, eb.CompetitorID)
		if c.Status != StatusRetired {
			t.Errorf("source not retired: %+v", c)
		}
		return nil
	})
	// Two entries in one event cannot merge; a retired source cannot merge again.
	var ec *Entry
	r.read(func(tx *sql.Tx) error { ec, _ = GetEntry(tx, r.entries["b"]); return nil })
	r.refuse(&CompetitorMerge{Into: ea.CompetitorID, From: ec.CompetitorID}, CodeInUse, "IWUF")
	r.refuse(&CompetitorMerge{Into: ea.CompetitorID, From: eb.CompetitorID}, CodeWrongState, "already")
	r.refuse(&CompetitorMerge{Into: ea.CompetitorID, From: ea.CompetitorID}, CodeInvalid, "itself")
	r.verify()
}

// In an event both competitors are entered in, the merge waits until the
// source's entry is withdrawn, and then leaves that entry where it is.
func TestCompetitorMergeOfTwoEnteredInOneEvent(t *testing.T) {
	r := newRing(t)
	competitor := func(letter string) string {
		var e *Entry
		r.read(func(tx *sql.Tx) error { e, _ = GetEntry(tx, r.entries[letter]); return nil })
		return e.CompetitorID
	}
	into, from := competitor("a"), competitor("b")
	other := r.do(&EntryCreate{Key: "us/b", Event: r.us, Competitor: from})
	r.refuse(&CompetitorMerge{Into: into, From: from}, CodeInUse, `withdraw the entry of "Competitor B"`)
	// The other way about, the withdrawn entry would hide the one that counts.
	withdrawn := StatusWithdrawn
	r.do(&EntryUpdate{ID: r.entries["b"], Status: &withdrawn, Confirm: Confirmed})
	r.refuse(&CompetitorMerge{Into: from, From: into}, CodeInUse, `merge "Competitor B" into "Competitor A" instead`)
	r.do(&CompetitorMerge{Into: into, From: from})
	if competitor("b") != from {
		t.Error("the withdrawn entry was moved")
	}
	r.read(func(tx *sql.Tx) error {
		if e, _ := GetEntry(tx, other); e.CompetitorID != into {
			t.Errorf("the entry in another event was not moved: %+v", e)
		}
		if c, _ := GetCompetitor(tx, from); c.Status != StatusRetired {
			t.Errorf("source not retired: %+v", c)
		}
		return nil
	})
	r.verify()
}

func TestRingBreaks(t *testing.T) {
	r := newRing(t)
	from := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	brk := &RingBreak{Ring: r.ring, Label: "Lunch", From: from, For: 45 * time.Minute}
	r.do(brk)
	r.refuse(&RingBreak{Ring: r.ring, From: from}, CodeInvalid, "duration")
	r.refuse(&RingBreak{Ring: r.ring, For: time.Minute}, CodeInvalid, "start")
	// Breaks are the organizer's (26.7), not the head judge's.
	if err := r.as(r.head, "", &RingBreak{Ring: r.ring, From: from, For: time.Minute}); err == nil || !strings.Contains(err.Error(), "may not") {
		t.Errorf("head judge added a break: %v", err)
	}
	r.read(func(tx *sql.Tx) error {
		bs, _ := ListBreaks(tx, r.ring)
		if len(bs) != 1 || bs[0].Label != "Lunch" || !bs[0].From.Equal(from) || bs[0].For != 45*time.Minute {
			t.Errorf("breaks %+v", bs)
		}
		return nil
	})
	r.do(&RingBreakRemove{Ring: r.ring, ID: brk.ID})
	r.refuse(&RingBreakRemove{Ring: r.ring, ID: brk.ID}, CodeNotFound, "break")
	r.read(func(tx *sql.Tx) error {
		if bs, _ := ListBreaks(tx, r.ring); len(bs) != 0 {
			t.Errorf("break not removed: %+v", bs)
		}
		return nil
	})
	r.verify()
}

func TestLiveRoutineGuard(t *testing.T) {
	r := newRing(t)
	d := r.entries["d"]
	r.goTo(d)
	withdrawn := StatusWithdrawn
	// Withdrawing, moving or reordering the current entry needs confirmation
	// (13.4); once confirmed the command names the ring for the head judge's
	// notice.
	rej := r.refuse(&EntryUpdate{ID: d, Status: &withdrawn}, CodeConfirmation, "on the floor")
	if rej.Details.(map[string]string)["ring"] != r.ring {
		t.Errorf("details %+v", rej.Details)
	}
	r.refuse(&EntryUpdate{ID: d, Place: &Place{After: r.entries["e"]}}, CodeConfirmation, "on the floor")
	// Another entry of the ring is not guarded.
	r.do(&EntryUpdate{ID: r.entries["e"], Place: &Place{Before: d}})
	cmd := &EntryUpdate{ID: d, Status: &withdrawn, Confirm: Confirmed}
	r.do(cmd)
	if cmd.AffectsRing != r.ring {
		t.Errorf("affects_ring %q", cmd.AffectsRing)
	}
	var last []byte
	r.read(func(tx *sql.Tx) error {
		return tx.QueryRow("SELECT payload FROM log ORDER BY seq DESC LIMIT 1").Scan(&last)
	})
	var lc LiveChange
	json.Unmarshal(last, &lc)
	if lc.AffectsRing != r.ring {
		t.Errorf("logged payload %s", last)
	}
	// The current event's ruleset, ring or order is guarded the same way.
	r.goTo(r.entries["a"])
	style := "nanquan"
	r.refuse(&EventUpdate{ID: r.iw, Style: &style}, CodeConfirmation, "on the floor")
	ev := &EventUpdate{ID: r.iw, Style: &style, Confirm: Confirmed}
	r.do(ev)
	if ev.AffectsRing != r.ring {
		t.Errorf("event affects_ring %q", ev.AffectsRing)
	}
	// Renaming is not a change to the routine.
	name := "IWUF renamed"
	r.do(&EventUpdate{ID: r.iw, Name: &name})
	r.verify()
}

func TestManageView(t *testing.T) {
	r := newRing(t)
	r.goTo(r.entries["d"])
	r.must(r.as(r.judge(1), "", &ScoreSubmit{Entry: r.entries["d"], Value: "8.5"}))
	var v *ManageView
	r.read(func(tx *sql.Tx) error {
		var err error
		v, err = r.m.BuildManageView(tx)
		return err
	})
	if v.Competition == nil || len(v.Rings) != 2 || len(v.Competitors) != 5 || len(v.Events) != 2 || len(v.Rulesets) != 3 {
		t.Fatalf("view counts: rings %d competitors %d events %d rulesets %d", len(v.Rings), len(v.Competitors), len(v.Events), len(v.Rulesets))
	}
	if len(v.Rings[0].Seats) != 12 || len(v.Rings[0].Layouts) != 2 || v.Rings[0].Cursor.EntryID != r.entries["d"] {
		t.Errorf("ring %+v", v.Rings[0])
	}
	var us *ManageEvent
	for i := range v.Events {
		if v.Events[i].ID == r.us {
			us = &v.Events[i]
		}
	}
	if us == nil || len(us.Entries) != 2 || !us.Entries[0].Current || !us.Entries[0].HasInputs || us.Layout == nil {
		t.Fatalf("event %+v", us)
	}
	// An entry names its competitor by identifier, and the record is in the
	// view once, however many events the competitor is entered in.
	names := map[string]string{}
	for _, c := range v.Competitors {
		names[c.ID] = c.Name
	}
	for _, ev := range v.Events {
		for _, e := range ev.Entries {
			if names[e.CompetitorID] == "" {
				t.Errorf("entry %s: competitor %q is not among the view's competitors", e.Key, e.CompetitorID)
			}
		}
	}
	if names[us.Entries[0].CompetitorID] != "Competitor D" {
		t.Errorf("the entry on the floor is %q's", names[us.Entries[0].CompetitorID])
	}
	sent, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(sent), `"name":"Competitor D"`); n != 1 {
		t.Errorf("the view carries Competitor D's record %d times, want once", n)
	}
	if !v.Rulesets[0].Shipped || v.Rulesets[0].Name == "" {
		t.Errorf("rulesets %+v", v.Rulesets)
	}
	// Only IWUF with difficulty has a declaration to edit.
	for _, rs := range v.Rulesets {
		if rs.Difficulty != (rs.ID == "iwuf-2024") {
			t.Errorf("%s: difficulty %v", rs.ID, rs.Difficulty)
		}
	}
}

// A merge is taken back (13.9): the entries that moved return, the source is
// active again, and an entry that stayed with it is as it was.
func TestCompetitorUnmerge(t *testing.T) {
	r := newRing(t)
	competitor := func(id string) string {
		var e *Entry
		r.read(func(tx *sql.Tx) error { e, _ = GetEntry(tx, id); return nil })
		return e.CompetitorID
	}
	into, from := competitor(r.entries["a"]), competitor(r.entries["b"])
	other := r.do(&EntryCreate{Key: "us/b", Event: r.us, Competitor: from})
	r.do(&EntryUpdate{ID: r.entries["b"], Status: ptr(StatusWithdrawn)})
	r.refuse(&CompetitorUnmerge{Into: into, From: from}, CodeWrongState, "is not merged")
	r.do(&CompetitorMerge{Into: into, From: from})
	// Only entries the target has can go back, and never to a second in one event.
	r.refuse(&CompetitorUnmerge{Into: into, From: from, Entries: []string{r.entries["d"]}}, CodeInvalid, "us/d")
	r.refuse(&CompetitorUnmerge{Into: into, From: from, Entries: []string{r.entries["a"]}}, CodeDuplicate, "already")
	r.refuse(&CompetitorUnmerge{Into: into, From: from, Entries: []string{"nope"}}, CodeNotFound, "entry")
	r.do(&CompetitorUnmerge{Into: into, From: from, Entries: []string{other}})
	if competitor(other) != from || competitor(r.entries["b"]) != from || competitor(r.entries["a"]) != into {
		t.Error("the entries are not as they were before the merge")
	}
	r.read(func(tx *sql.Tx) error {
		if c, _ := GetCompetitor(tx, from); c.Status != StatusActive {
			t.Errorf("source not active: %+v", c)
		}
		return nil
	})
	r.verify()
}

// A competitor added by mistake is retired (13.9), once without active entries.
func TestCompetitorRetired(t *testing.T) {
	r := newRing(t)
	id := r.competitor("late", "Late Entry")
	entry := r.do(&EntryCreate{Key: "us/late", Event: r.us, Competitor: id})
	r.refuse(&CompetitorUpdate{ID: id, Status: ptr("gone")}, CodeInvalid, "status")
	r.refuse(&CompetitorUpdate{ID: id, Status: ptr(StatusRetired)}, CodeInUse, "1 active entry")
	r.do(&EntryUpdate{ID: entry, Status: ptr(StatusWithdrawn)})
	r.do(&CompetitorUpdate{ID: id, Status: ptr(StatusRetired)})
	r.read(func(tx *sql.Tx) error {
		if c, _ := GetCompetitor(tx, id); c.Status != StatusRetired || c.Name != "Late Entry" {
			t.Errorf("competitor %+v", c)
		}
		return nil
	})
	r.verify()
}
