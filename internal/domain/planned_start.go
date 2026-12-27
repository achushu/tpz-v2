package domain

import (
	"strings"
	"time"
)

// SettingPlannedStart is when the competition is planned to start, an instant
// as RFC 3339 text (26.13). With ":" and a ring's identifier behind it, it is
// that ring's own planned start.
const SettingPlannedStart = "planned_start"

// PlannedStartOf reads when a ring is planned to start: its own planned start,
// else the competition's, else the zero time.
func PlannedStartOf(s Settings, ring string) time.Time {
	for _, key := range []string{SettingPlannedStart + ":" + ring, SettingPlannedStart} {
		text, _ := s[key].(string)
		if at, err := time.Parse(time.RFC3339, text); err == nil {
			return at
		}
	}
	return time.Time{}
}

// checkPlannedStart refuses a planned start that is not a time:
// PlannedStartOf would read it as none.
func checkPlannedStart(s Settings) error {
	for key, v := range s {
		if v == nil || key != SettingPlannedStart && !strings.HasPrefix(key, SettingPlannedStart+":") {
			continue
		}
		text, _ := v.(string)
		if _, err := time.Parse(time.RFC3339, text); err != nil {
			return reject(CodeInvalid, "settings."+key, "%s must be a time such as 2026-11-07T09:00:00Z", key)
		}
	}
	return nil
}
