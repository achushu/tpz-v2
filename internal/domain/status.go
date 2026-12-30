package domain

import "database/sql"

func init() {
	register("competition.status", func() Command { return &CompetitionStatus{} })
}

// CompetitionStatus starts, pauses, resumes or finishes the competition
// (19.10). Pausing suppresses disconnection alerts in the health monitor; the
// organizer application asks for the readiness check when it starts or resumes
// the competition (19.12).
type CompetitionStatus struct {
	Status string `json:"status"`
}

func (c *CompetitionStatus) Kind() string   { return "competition.status" }
func (c *CompetitionStatus) Target() string { return "competition" }

func (c *CompetitionStatus) prepare(p *prep) error {
	cur, err := GetCompetition(p.tx)
	if err != nil {
		return err
	}
	if cur == nil {
		return reject(CodeWrongState, "", "import a competition file first")
	}
	if err := oneOf(c.Status, "status", StatusSetup, StatusRunning, StatusPaused, StatusFinished); err != nil {
		return err
	}
	if cur.Status == c.Status {
		return reject(CodeWrongState, "status", "the competition is already %s", c.Status)
	}
	return nil
}

func (c *CompetitionStatus) apply(tx *sql.Tx) error {
	return exec(tx, "UPDATE competition SET status=? WHERE id=1", c.Status)
}
