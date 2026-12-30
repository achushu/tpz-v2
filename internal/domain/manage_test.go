package domain

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"tpz/internal/store"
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

// A competitor is retired (13.5), once without active entries.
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
	// Retired, they take no entry: neither the withdrawn one again nor a new one.
	r.refuse(&EntryUpdate{ID: entry, Status: ptr(StatusActive)}, CodeWrongState, "is retired")
	r.refuse(&EntryCreate{Event: r.iw, Competitor: id}, CodeWrongState, "is retired")
	r.do(&CompetitorUpdate{ID: id, Status: ptr(StatusActive)})
	r.do(&EntryUpdate{ID: entry, Status: ptr(StatusActive)})
	r.verify()
}

// remove is a RecordDelete as a client sends it.
func remove(t *testing.T, record, id string) Command {
	t.Helper()
	c, err := Decode(record+".delete", []byte(`{"id":"`+id+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// An addition is undone by removing the record while nothing uses it (13.9).
func TestRecordDelete(t *testing.T) {
	r := newRing(t)
	// Twice over: what is removed leaves its key and its name free.
	var ring, event, competitor, entry string
	add := func() {
		ring = r.do(&RingCreate{Key: "ring-9", Name: "Ring 9"})
		event = r.do(&EventCreate{Key: "new", Name: "New", Ring: ring, Ruleset: uswu})
		competitor = r.competitor("late", "Late Entry")
		entry = r.do(&EntryCreate{Key: "new/late", Event: event, Competitor: competitor})
	}
	for range 2 {
		add()
		r.refuse(remove(t, "ring", ring), CodeInUse, `"Ring 9"`)
		r.refuse(remove(t, "event", event), CodeInUse, `"New"`)
		r.refuse(remove(t, "competitor", competitor), CodeInUse, `"Late Entry"`)
		c := remove(t, "entry", entry).(*RecordDelete)
		r.do(c)
		if c.Key != "new/late" || c.Event != event || c.Competitor != competitor {
			t.Errorf("the log says of the entry %+v", c)
		}
		r.do(remove(t, "competitor", competitor))
		c = remove(t, "event", event).(*RecordDelete)
		r.do(c)
		if c.Key != "new" || c.Name != "New" || c.Ring != ring {
			t.Errorf("the log says of the event %+v", c)
		}
		r.do(remove(t, "ring", ring))
		r.refuse(remove(t, "ring", ring), CodeNotFound, "no such ring")
	}
	r.verify()

	// Whatever uses a record keeps it, a row that is over included. Each use is
	// put in the state alone, in a transaction that is not kept.
	add()
	free := r.do(&RingCreate{Name: "Ring 10"})
	unused := r.do(&EventCreate{Name: "Unused", Ring: ring, Ruleset: uswu})
	alone := r.competitor("alone", "Alone")
	device := r.do(&DeviceRegister{Label: "Tablet"})
	seat, other := r.seats["Judge 1"].ID, r.entries["d"]
	kept := errors.New("not kept")
	for _, use := range []struct{ record, id, sql string }{
		{"ring", free, ""},
		{"ring", free, `INSERT INTO events SELECT 'e', 'e', 'E', '` + free + `', ord, ruleset_id, ruleset_version, style, labels, pairing_allowed, 'retired' FROM events LIMIT 1`},
		{"ring", free, `INSERT INTO seats VALUES ('s', '` + free + `', 'head', 0, '', '')`},
		{"ring", free, `INSERT INTO layouts VALUES ('` + free + `', 'uswu-ten-point', 2, '{}')`},
		{"ring", free, `INSERT INTO breaks VALUES ('b', '` + free + `', 'Lunch', 0, 1, 1)`},
		{"ring", free, `INSERT INTO cursors VALUES ('` + free + `', '', '', '', '', '')`},
		{"ring", free, `INSERT INTO pairs VALUES ('p', '` + free + `', '` + entry + `', '` + other + `', '', '', '', 0)`},
		{"ring", free, `INSERT INTO pending_moves VALUES ('` + device + `', '` + seat + `', '` + free + `')`},
		{"ring", free, `INSERT INTO display_queue VALUES ('` + free + `', 0, '', '', 0)`},
		{"ring", free, `INSERT INTO display_modes VALUES ('` + free + `', 'message', '')`},
		{"ring", free, `UPDATE devices SET ring_id='` + free + `', standby=1`},
		{"event", unused, ""},
		{"event", unused, `INSERT INTO entries VALUES ('n', 'n', '` + unused + `', '` + alone + `', 'a', 'withdrawn', NULL)`},
		{"event", unused, `UPDATE competition SET settings='{"all_around_events":["` + unused + `"]}'`},
		{"competitor", alone, ""},
		{"competitor", alone, `INSERT INTO entries VALUES ('n', 'n', '` + unused + `', '` + alone + `', 'a', 'withdrawn', NULL)`},
		{"entry", entry, ""},
		{"entry", entry, `INSERT INTO scores VALUES ('x', '` + entry + `', '', '', '', '', '', '', 0, 'cleared')`},
		{"entry", entry, `INSERT INTO marks VALUES ('x', '` + entry + `', '', '', '', '', '', 0, 0, '')`},
		{"entry", entry, `INSERT INTO dones VALUES ('` + entry + `', '', '', '', '')`},
		{"entry", entry, `INSERT INTO checklists VALUES ('x', '` + entry + `', '', '', '', '', '', 0, 'cleared')`},
		{"entry", entry, `INSERT INTO checklist_drafts VALUES ('` + entry + `', '', '', '', '', '')`},
		{"entry", entry, `INSERT INTO adjustments VALUES ('x', '` + entry + `', '', '', '', '', '', '', 1)`},
		{"entry", entry, `INSERT INTO results(id, entry_id, seq, value, components, explanation, ruleset_id, ruleset_version, status, published_wall, by_kind, by_id) VALUES ('x', '` + entry + `', 1, '', '', '', '', 1, '', 0, '', '')`},
		{"entry", entry, `INSERT INTO timers(entry_id, start_run, start_mono, start_wall, start_by_kind, start_by) VALUES ('` + entry + `', '', 0, 0, '', '')`},
		{"entry", entry, `INSERT INTO pairs VALUES ('p', '` + ring + `', '` + entry + `', '` + other + `', '', '', '', 0)`},
		{"entry", entry, `INSERT INTO pairs VALUES ('p', '` + ring + `', '` + other + `', '` + entry + `', '', '', '', 0)`},
		{"entry", entry, `INSERT INTO cursors VALUES ('` + ring + `', '` + entry + `', '', '', '', '')`},
		{"entry", entry, `INSERT INTO cursors VALUES ('` + ring + `', '', '', '` + entry + `', '', '')`},
	} {
		_, err := r.s.Transact(ctx, func(tx *store.Tx) error {
			if use.sql != "" {
				if _, err := tx.Exec(use.sql); err != nil {
					return fmt.Errorf("%s: %w", use.sql, err)
				}
			}
			if _, err := r.m.Prepare(tx.Tx, r.req(), remove(t, use.record, use.id)); err != nil {
				return err
			}
			return kept
		})
		if use.sql == "" {
			if !errors.Is(err, kept) {
				t.Errorf("an unused %s: %v", use.record, err)
			}
			continue
		}
		if rej, ok := IsRejection(err); !ok || rej.Code != CodeInUse {
			t.Errorf("%s: want in-use, got %v", use.sql, err)
		}
	}

	// Removing is the organizer's, a ring's too.
	for _, record := range []struct{ kind, id string }{{"ring", free}, {"event", unused}, {"competitor", alone}, {"entry", entry}} {
		rejectedWith(t, r.as(r.head, "", remove(t, record.kind, record.id)), CodeNotEntitled, "may not delete")
	}
}

// Every foreign key at a record is among the uses that keep it (13.9), so that
// a table added later is not forgotten. An entry's routine goes with it.
func TestDeleteKnowsEveryReference(t *testing.T) {
	f := newFixture(t)
	f.read(func(tx *sql.Tx) error {
		refs, err := queryAll(tx, func(row scanner) ([3]string, error) {
			var r [3]string
			return r, row.Scan(&r[0], &r[1], &r[2])
		}, `SELECT k."table", m.name, k."from" FROM sqlite_master m, pragma_foreign_key_list(m.name) k WHERE m.type='table'`)
		if err != nil {
			return err
		}
		seen := 0
		for record, r := range records {
			for _, ref := range refs {
				if ref[0] != r.table || ref[1] == "routines" {
					continue
				}
				seen++
				if !slices.Contains(r.uses, recordUse{ref[1], ref[2] + "=?"}) {
					t.Errorf("%s.%s names a %s, which removing one does not look at", ref[1], ref[2], record)
				}
			}
		}
		if seen < 20 {
			t.Errorf("only %d references found", seen)
		}
		return nil
	})
}
