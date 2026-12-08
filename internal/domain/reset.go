package domain

import "database/sql"

func init() {
	register("competition.reset", func() Command { return &CompetitionReset{} })
}

// KindCompetitionReset is the reset's kind in the log. What is read from the
// log itself (timing statistics, a result's replay) starts after the latest
// entry of this kind.
const KindCompetitionReset = "competition.reset"

// judgingTables hold what judging produced: inputs, timing, adjustments,
// results and their display queue, tie resolutions, pairs, and where each
// ring stands in its running order.
var judgingTables = []string{
	"display_queue", "tie_resolutions", "results", "adjustments", "checklist_drafts", "checklists", "dones", "marks", "scores",
	"timers", "pairs", "cursors", "display_modes",
}

// CompetitionReset puts the competition back to where it stood before any
// event was judged (13.10), after confirmation: every routine is unjudged
// again, no ring has a current entry, and the competition is in setup. The
// setup itself stays: rings, seats, layouts and the devices in them, the
// roster, events, entries (withdrawn ones stay withdrawn), declared content,
// rulesets, breaks and settings. The log keeps everything that was reset
// (18.1); only the state derived from it starts over.
type CompetitionReset struct {
	Confirm string `json:"confirm,omitempty"`
}

func (c *CompetitionReset) Kind() string   { return KindCompetitionReset }
func (c *CompetitionReset) Target() string { return "competition" }

// ResetEffect is what a reset would discard, for its confirmation.
type ResetEffect struct {
	Published int `json:"published"` // routines with a published result
	Judged    int `json:"judged"`    // routines with any input, timing or result
}

func (c *CompetitionReset) prepare(p *prep) error {
	if err := requireCompetition(p); err != nil {
		return err
	}
	if c.Confirm == Confirmed {
		return nil
	}
	var eff ResetEffect
	var err error
	if eff.Published, err = count(p.tx, "SELECT count(DISTINCT entry_id) FROM results"); err != nil {
		return err
	}
	if eff.Judged, err = count(p.tx, `SELECT count(*) FROM entries e WHERE
		EXISTS (SELECT 1 FROM results WHERE entry_id=e.id) OR EXISTS (SELECT 1 FROM scores WHERE entry_id=e.id) OR
		EXISTS (SELECT 1 FROM marks WHERE entry_id=e.id) OR EXISTS (SELECT 1 FROM checklists WHERE entry_id=e.id) OR
		EXISTS (SELECT 1 FROM checklist_drafts WHERE entry_id=e.id) OR
		EXISTS (SELECT 1 FROM adjustments WHERE entry_id=e.id) OR EXISTS (SELECT 1 FROM timers WHERE entry_id=e.id)`); err != nil {
		return err
	}
	return &Rejection{Code: CodeConfirmation, Field: "confirm", Details: eff,
		Message: "this discards every score, mark, timing, adjustment and result and returns the competition to setup; confirm to reset"}
}

func (c *CompetitionReset) apply(tx *sql.Tx) error {
	for _, table := range judgingTables {
		if err := exec(tx, "DELETE FROM "+table); err != nil {
			return err
		}
	}
	if err := exec(tx, "UPDATE routines SET state=?, attempt=1, review=0", RoutineScoring); err != nil {
		return err
	}
	return exec(tx, "UPDATE competition SET status=? WHERE id=1", StatusSetup)
}
