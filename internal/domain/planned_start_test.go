package domain

import (
	"testing"
	"time"
)

// A planned start (26.13) is an instant: a ring's own, else the competition's.
func TestPlannedStartSetting(t *testing.T) {
	r := newRing(t)
	nine, ten := time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC), time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	own := SettingPlannedStart + ":" + r.ring
	for _, c := range []struct {
		name string
		s    Settings
		want time.Time
	}{
		{"none", nil, time.Time{}},
		{"the competition's", Settings{SettingPlannedStart: "2026-11-07T09:00:00Z"}, nine},
		{"the ring's own", Settings{SettingPlannedStart: "2026-11-07T09:00:00Z", own: "2026-11-07T10:00:00.000Z"}, ten},
		{"another ring's", Settings{SettingPlannedStart + ":other": "2026-11-07T10:00:00Z"}, time.Time{}},
	} {
		if got := PlannedStartOf(c.s, r.ring); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		r.do(&CompetitionUpdate{Settings: c.s})
	}
	for _, key := range []string{SettingPlannedStart, own} {
		for _, bad := range []any{"", "09:00", "tomorrow", 9.5, true} {
			_, err := r.m.Do(ctx, r.s, r.req(), &CompetitionUpdate{Settings: Settings{key: bad}})
			rejectedWith(t, err, CodeInvalid, "must be a time")
		}
		r.do(&CompetitionUpdate{Settings: Settings{key: nil}})
	}
	newFixture(t).refuse(&CompetitionCreate{Name: "X", Settings: Settings{SettingPlannedStart: "soon"}}, CodeInvalid, "must be a time")
	r.verify()
}
