package domain

import (
	"database/sql"
	"testing"
)

// A reset discards what judging produced and keeps the setup (13.10).
func TestCompetitionReset(t *testing.T) {
	r := newRing(t)
	d, e := r.entries["d"], r.entries["e"]
	if c := r.competition(); c.Status != StatusRunning {
		r.must(r.do2(&CompetitionStatus{Status: StatusRunning}))
	}
	r.goTo(d)
	r.must(r.as(r.head, "", &TimerStart{Entry: d, At: at(10)}))
	r.must(r.as(r.head, "", &TimerStop{Entry: d, At: at(70)}))
	for i := 1; i <= 4; i++ {
		r.must(r.as(r.judge(i), "", &ScoreSubmit{Entry: d, Value: "8.5"}))
	}
	r.publish(d)
	r.must(r.do2(&Reopen{Entry: d, Reason: "review"}))
	r.goTo(e)
	r.must(r.as(r.judge(1), "", &ScoreSubmit{Entry: e, Value: "9.0"}))
	r.must(r.do2(&EntryUpdate{ID: r.entries["a"], Status: ptr(StatusWithdrawn)}))

	// Only the organizer, and only after confirmation that states the effect.
	if err := r.as(r.head, "", &CompetitionReset{Confirm: Confirmed}); err == nil {
		t.Error("a head judge reset the competition")
	}
	err := r.do2(&CompetitionReset{})
	rejectedWith(t, err, CodeConfirmation, "returns the competition to setup")
	if rej, _ := IsRejection(err); rej != nil {
		if eff, ok := rej.Details.(ResetEffect); !ok || eff.Published != 1 || eff.Judged != 2 {
			t.Errorf("effect %+v", rej.Details)
		}
	}
	var before struct{ seats, layouts, entries, events, competitors int }
	counts := func(dst *struct{ seats, layouts, entries, events, competitors int }) {
		r.read(func(tx *sql.Tx) error {
			dst.seats, _ = count(tx, "SELECT count(*) FROM seats")
			dst.layouts, _ = count(tx, "SELECT count(*) FROM layouts")
			dst.entries, _ = count(tx, "SELECT count(*) FROM entries")
			dst.events, _ = count(tx, "SELECT count(*) FROM events")
			dst.competitors, _ = count(tx, "SELECT count(*) FROM competitors")
			return nil
		})
	}
	counts(&before)
	r.must(r.do2(&CompetitionReset{Confirm: Confirmed}))

	after := before
	counts(&after)
	if after != before || before.seats == 0 || before.entries != 5 {
		t.Errorf("setup changed: %+v, was %+v", after, before)
	}
	r.read(func(tx *sql.Tx) error {
		for _, table := range judgingTables {
			if n, _ := count(tx, "SELECT count(*) FROM "+table); n != 0 {
				t.Errorf("%s keeps %d row(s)", table, n)
			}
		}
		if n, _ := count(tx, "SELECT count(*) FROM routines WHERE state<>? OR attempt<>1 OR review<>0", RoutineScoring); n != 0 {
			t.Errorf("%d routine(s) not back to unjudged", n)
		}
		if a, _ := GetEntry(tx, r.entries["a"]); a.Status != StatusWithdrawn {
			t.Errorf("withdrawn entry is %s", a.Status)
		}
		return nil
	})
	if c := r.competition(); c.Status != StatusSetup {
		t.Errorf("status %s", c.Status)
	}
	if cur := r.cursor(); cur.EntryID != "" {
		t.Errorf("cursor at %s", cur.EntryID)
	}

	// The day can be judged again from the start.
	r.must(r.do2(&CompetitionStatus{Status: StatusRunning}))
	r.goTo(d)
	for i := 1; i <= 4; i++ {
		r.must(r.as(r.judge(i), "", &ScoreSubmit{Entry: d, Value: "9.0"}))
	}
	if conf := r.publish(d); conf.Result != "9.00" {
		t.Errorf("published %s after the reset", conf.Result)
	}
	r.read(func(tx *sql.Tx) error {
		if rs, _ := ListResults(tx, d); len(rs) != 1 || rs[0].Seq != 1 {
			t.Errorf("results %+v", rs)
		}
		return nil
	})
	r.verify()
}

func (r *ringFixture) competition() *Competition {
	r.t.Helper()
	var c *Competition
	r.read(func(tx *sql.Tx) error {
		var err error
		c, err = GetCompetition(tx)
		return err
	})
	return c
}
