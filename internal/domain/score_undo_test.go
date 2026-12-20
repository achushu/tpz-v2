package domain

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"
)

// The undo window (7.10): two seconds unless the organizer sets it, a whole
// number of seconds from 0 to 10, and carried by the ring view.
func TestScoreUndoSetting(t *testing.T) {
	r := newRing(t)
	undo := func() (time.Duration, int64) {
		t.Helper()
		var d time.Duration
		var ms int64
		r.read(func(tx *sql.Tx) error {
			comp, err := GetCompetition(tx)
			if err != nil {
				return err
			}
			d = ScoreUndoOf(comp.Settings)
			seat := r.seats["Judge 1"]
			view, err := r.m.BuildRingView(tx, r.ring, Viewer{Seat: &seat})
			if err != nil {
				return err
			}
			ms = view.ScoreUndo
			return nil
		})
		return d, ms
	}
	if d := ScoreUndoOf(nil); d != 2*time.Second {
		t.Errorf("with no settings: %s", d)
	}
	if d, ms := undo(); d != 2*time.Second || ms != 2000 {
		t.Errorf("absent: %s, %d ms in the view", d, ms)
	}
	// As the organizer's application sends it: JSON, so a number is a float64.
	set := func(value string) error {
		var s Settings
		if err := json.Unmarshal([]byte(`{"score_undo_seconds":`+value+`}`), &s); err != nil {
			t.Fatal(err)
		}
		_, err := r.m.Do(ctx, r.s, r.req(), &CompetitionUpdate{Settings: s})
		return err
	}
	for _, c := range []struct {
		value string
		want  time.Duration
	}{{"5", 5 * time.Second}, {"0", 0}, {"10", 10 * time.Second}, {"3.0", 3 * time.Second}} {
		if err := set(c.value); err != nil {
			t.Fatalf("%s: %v", c.value, err)
		}
		if d, ms := undo(); d != c.want || ms != c.want.Milliseconds() {
			t.Errorf("%s: %s, %d ms in the view", c.value, d, ms)
		}
	}
	for _, bad := range []string{"-1", "11", "2.5", `"3"`, "true"} {
		rejectedWith(t, set(bad), CodeInvalid, "whole number of seconds from 0 to 10")
	}
	if d, _ := undo(); d != 3*time.Second {
		t.Errorf("after the refusals: %s", d)
	}
	// Removed: the default again.
	if err := set("null"); err != nil {
		t.Fatal(err)
	}
	if d, ms := undo(); d != 2*time.Second || ms != 2000 {
		t.Errorf("removed: %s, %d ms in the view", d, ms)
	}
	// A value given in Go, and one at the competition's creation.
	r.do(&CompetitionUpdate{Settings: Settings{SettingScoreUndoSeconds: 4}})
	if d, _ := undo(); d != 4*time.Second {
		t.Errorf("an int: %s", d)
	}
	f := newFixture(t)
	f.refuse(&CompetitionCreate{Name: "X", Settings: Settings{SettingScoreUndoSeconds: 30}}, CodeInvalid, "whole number of seconds")
	r.verify()
}
