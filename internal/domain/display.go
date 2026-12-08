package domain

import (
	"database/sql"
	"errors"
)

// Display modes (14.5): live, the last result, the event's standings, or a
// blank screen with an optional message. Display control is the organizer's,
// never the head judge's. A mode change is the one thing that cuts a result
// short: it clears the ring's result queue (design §5.1).
const (
	DisplayLive       = "live"
	DisplayLastResult = "last-result"
	DisplayStandings  = "standings"
	DisplayBlank      = "blank"
)

// DisplayModeOf returns a ring's display mode and message; live by default.
func DisplayModeOf(q DB, ringID string) (mode, message string, err error) {
	err = q.QueryRow("SELECT mode, message FROM display_modes WHERE ring_id=?", ringID).Scan(&mode, &message)
	if errors.Is(err, sql.ErrNoRows) {
		return DisplayLive, "", nil
	}
	return mode, message, err
}

// DisplayMode sets a ring's display mode (14.5).
type DisplayMode struct {
	Ring    string `json:"ring"`
	Mode    string `json:"mode"`
	Message string `json:"message,omitempty"`
}

func (c *DisplayMode) Kind() string   { return "display.mode" }
func (c *DisplayMode) Target() string { return c.Ring }

func (c *DisplayMode) prepare(p *prep) error {
	if err := requireActiveRing(p, c.Ring, "ring"); err != nil {
		return err
	}
	if err := oneOf(c.Mode, "mode", DisplayLive, DisplayLastResult, DisplayStandings, DisplayBlank); err != nil {
		return err
	}
	if c.Mode != DisplayBlank {
		c.Message = ""
	}
	return nil
}

func (c *DisplayMode) apply(tx *sql.Tx) error {
	if err := exec(tx, "INSERT INTO display_modes(ring_id, mode, message) VALUES (?, ?, ?) ON CONFLICT(ring_id) DO UPDATE SET mode=excluded.mode, message=excluded.message", c.Ring, c.Mode, c.Message); err != nil {
		return err
	}
	return ClearDisplayQueue(tx, c.Ring)
}

func init() {
	register("display.mode", func() Command { return &DisplayMode{} })
}
