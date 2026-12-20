package domain

import "time"

// SettingScoreUndoSeconds is how long a judge's device holds a score after
// Submit before sending it, so that a slip noticed at once can be taken back
// (7.10): a whole number of seconds from 0 to MaxScoreUndoSeconds, 0 for no
// hold. The score never leaves the device during the hold, so nothing here
// changes what the server accepts.
const SettingScoreUndoSeconds = "score_undo_seconds"

// DefaultScoreUndo applies when the setting is absent.
const DefaultScoreUndo = 2 * time.Second

// MaxScoreUndoSeconds is the longest hold the organizer can set.
const MaxScoreUndoSeconds = 10

// ScoreUndoOf reads the undo window: the default where it is not set.
// checkScoreUndo keeps anything else from being stored.
func ScoreUndoOf(s Settings) time.Duration {
	if n, ok := scoreUndoSeconds(s[SettingScoreUndoSeconds]); ok {
		return time.Duration(n) * time.Second
	}
	return DefaultScoreUndo
}

// scoreUndoSeconds is a setting's value as a whole number of seconds in
// range. A value read from the store is a float64; one given in Go is an int.
func scoreUndoSeconds(v any) (int, bool) {
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case int:
		n = float64(x)
	default:
		return 0, false
	}
	if n != float64(int(n)) || n < 0 || n > MaxScoreUndoSeconds {
		return 0, false
	}
	return int(n), true
}

// checkScoreUndo refuses an undo window that is not a whole number of
// seconds in range: ScoreUndoOf would read it as the default, so it would be
// stored and shown and set nothing.
func checkScoreUndo(s Settings) error {
	v, set := s[SettingScoreUndoSeconds]
	if !set || v == nil {
		return nil
	}
	if _, ok := scoreUndoSeconds(v); !ok {
		return reject(CodeInvalid, "settings."+SettingScoreUndoSeconds, "%s must be a whole number of seconds from 0 to %d", SettingScoreUndoSeconds, MaxScoreUndoSeconds)
	}
	return nil
}
