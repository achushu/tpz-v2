package domain

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"tpz/internal/engine"
	"tpz/internal/ruleset"
	"tpz/internal/store"
)

// Inputs (Requirements 7–9, 11.8, 11.9): scores, timed marks with Done, and
// checklists, keyed by panel position so that a handover or device change
// continues the same inputs (4.9). Accepted only for a current, unpublished
// routine (5.2), never by timer state (8.1). Supersession keeps the old rows
// for the audit trail (7.6); the log holds every command besides.

// Score is a submitted score (7.4).
type Score struct {
	ID        string `json:"id"`
	EntryID   string `json:"entry"`
	Panel     string `json:"panel"`
	Position  string `json:"position"`
	Value     string `json:"value"`
	SeatID    string `json:"seat,omitempty"`
	Device    string `json:"device,omitempty"`
	JudgeName string `json:"judge_name,omitempty"`
	// OnBehalf names who entered the score for the position (11.9), "" when
	// the position's own judge did.
	OnBehalf   string `json:"on_behalf,omitempty"`
	Reopened   bool   `json:"reopened,omitempty"`
	Superseded string `json:"superseded,omitempty"`
}

// Mark is a timed deduction mark (8.1).
type Mark struct {
	ID        string  `json:"id"`
	EntryID   string  `json:"entry"`
	Panel     string  `json:"panel"`
	Position  string  `json:"position"`
	SeatID    string  `json:"seat,omitempty"`
	Device    string  `json:"device,omitempty"`
	JudgeName string  `json:"judge_name,omitempty"`
	At        Instant `json:"at"`
	Code      string  `json:"code,omitempty"`
}

// Done records a timed-mark position's Done (8.8).
type Done struct {
	EntryID   string `json:"entry"`
	Panel     string `json:"panel"`
	Position  string `json:"position"`
	SeatID    string `json:"seat,omitempty"`
	JudgeName string `json:"judge_name,omitempty"`
}

// ChecklistInput is a submitted checklist (9.3).
type ChecklistInput struct {
	ID         string           `json:"id"`
	EntryID    string           `json:"entry"`
	Panel      string           `json:"panel"`
	Position   string           `json:"position"`
	SeatID     string           `json:"seat,omitempty"`
	Device     string           `json:"device,omitempty"`
	JudgeName  string           `json:"judge_name,omitempty"`
	Outcomes   []engine.Outcome `json:"outcomes"`
	Reopened   bool             `json:"reopened,omitempty"`
	Superseded string           `json:"superseded,omitempty"`
}

// ChecklistDraft is a checklist as its judge has marked it so far and not
// yet submitted (9.2): one outcome per declared element, "" where the judge
// has set nothing. It is kept for the panel position, so that a reload or a
// change of device continues it (4.9), and shown to the head judge as it is
// marked (11.15); it counts for nothing until the judge submits (9.3).
type ChecklistDraft struct {
	EntryID   string           `json:"entry"`
	Panel     string           `json:"panel"`
	Position  string           `json:"position"`
	SeatID    string           `json:"seat,omitempty"`
	JudgeName string           `json:"judge_name,omitempty"`
	Outcomes  []engine.Outcome `json:"outcomes"`
}

// RoutineInputs is everything entered for a routine as it stands.
type RoutineInputs struct {
	Scores     []Score
	Marks      []Mark
	Dones      []Done
	Checklists []ChecklistInput
	// ChecklistDrafts are the checklists being marked and not yet submitted.
	ChecklistDrafts []ChecklistDraft
	Adjustments     []Adjustment
}

// Whose inputs the readers below are asked for: one routine's, or those of
// every routine of an event, in each routine the same inputs in the same order.
const (
	ofRoutine = "entry_id=?"
	ofEvent   = "entry_id IN (SELECT id " + eventEntries + ")"
)

// CurrentScores returns a routine's current (not superseded) scores.
func CurrentScores(q DB, entryID string) ([]Score, error) {
	return currentScores(q, ofRoutine, entryID)
}

func currentScores(q DB, of, id string) ([]Score, error) {
	return queryAll(q, func(row scanner) (Score, error) {
		var s Score
		if err := row.Scan(&s.ID, &s.EntryID, &s.Panel, &s.Position, &s.Value, &s.SeatID, &s.Device, &s.JudgeName, &s.OnBehalf, &s.Reopened, &s.Superseded); err != nil {
			return s, err
		}
		return s, nil
	}, `SELECT id, entry_id, panel, position, value, seat_id, device, judge_name, on_behalf, reopened, superseded
		FROM scores WHERE `+of+` AND superseded='' ORDER BY panel, position`, id)
}

func currentMarks(q DB, of, id string) ([]Mark, error) {
	return queryAll(q, func(row scanner) (Mark, error) {
		var m Mark
		var wall int64
		if err := row.Scan(&m.ID, &m.EntryID, &m.Panel, &m.Position, &m.SeatID, &m.Device, &m.JudgeName, &m.At.Run, &m.At.Mono, &wall, &m.Code); err != nil {
			return m, err
		}
		m.At.Wall = time.Unix(0, wall).UTC()
		return m, nil
	}, `SELECT id, entry_id, panel, position, seat_id, device, judge_name, at_run, at_mono, at_wall, code
		FROM marks WHERE `+of+` ORDER BY at_wall, position, id`, id)
}

// currentDones returns the positions that gave Done.
func currentDones(q DB, of, id string) ([]Done, error) {
	return queryAll(q, func(row scanner) (Done, error) {
		var d Done
		if err := row.Scan(&d.EntryID, &d.Panel, &d.Position, &d.SeatID, &d.JudgeName); err != nil {
			return d, err
		}
		return d, nil
	}, "SELECT entry_id, panel, position, seat_id, judge_name FROM dones WHERE "+of+" ORDER BY panel, position", id)
}

// currentChecklists returns the checklists that are not superseded.
func currentChecklists(q DB, of, id string) ([]ChecklistInput, error) {
	return queryAll(q, func(row scanner) (ChecklistInput, error) {
		var c ChecklistInput
		var outcomes string
		if err := row.Scan(&c.ID, &c.EntryID, &c.Panel, &c.Position, &c.SeatID, &c.Device, &c.JudgeName, &outcomes, &c.Reopened, &c.Superseded); err != nil {
			return c, err
		}
		if err := json.Unmarshal([]byte(outcomes), &c.Outcomes); err != nil {
			return c, err
		}
		return c, nil
	}, `SELECT id, entry_id, panel, position, seat_id, device, judge_name, outcomes, reopened, superseded
		FROM checklists WHERE `+of+` AND superseded='' ORDER BY panel, position`, id)
}

// currentChecklistDrafts returns the checklists in progress. The marks kept
// for a position whose submission stands are left out: they are in progress
// again once it is reopened.
func currentChecklistDrafts(q DB, of, id string) ([]ChecklistDraft, error) {
	return queryAll(q, func(row scanner) (ChecklistDraft, error) {
		var d ChecklistDraft
		var outcomes string
		if err := row.Scan(&d.EntryID, &d.Panel, &d.Position, &d.SeatID, &d.JudgeName, &outcomes); err != nil {
			return d, err
		}
		if err := json.Unmarshal([]byte(outcomes), &d.Outcomes); err != nil {
			return d, err
		}
		return d, nil
	}, `SELECT entry_id, panel, position, seat_id, judge_name, outcomes
		FROM checklist_drafts WHERE `+of+` AND NOT EXISTS (SELECT 1 FROM checklists c
			WHERE c.entry_id=checklist_drafts.entry_id AND c.panel=checklist_drafts.panel AND c.position=checklist_drafts.position
			AND c.superseded='' AND c.reopened=0)
		ORDER BY panel, position`, id)
}

// checklistPositions counts the positions of a routine, or of one of its
// panels when panel is not "", that have a current checklist or one in
// progress: what a clear or a declaration correction discards.
func checklistPositions(q DB, entryID, panel string) (int, error) {
	return count(q, `SELECT count(*) FROM (
		SELECT panel, position FROM checklists WHERE entry_id=?1 AND superseded='' AND (?2='' OR panel=?2)
		UNION SELECT panel, position FROM checklist_drafts WHERE entry_id=?1 AND (?2='' OR panel=?2))`, entryID, panel)
}

// GetInputs loads everything entered for a routine.
func GetInputs(q DB, entryID string) (*RoutineInputs, error) {
	return readInputs(q, ofRoutine, entryID)
}

// eventInputs is GetInputs for every routine of an event that has any, by
// entry, in one query for each kind of input.
func eventInputs(q DB, eventID string) (map[string]*RoutineInputs, error) {
	all, err := readInputs(q, ofEvent, eventID)
	if err != nil {
		return nil, err
	}
	out := map[string]*RoutineInputs{}
	of := func(entryID string) *RoutineInputs {
		if out[entryID] == nil {
			out[entryID] = &RoutineInputs{}
		}
		return out[entryID]
	}
	for _, s := range all.Scores {
		in := of(s.EntryID)
		in.Scores = append(in.Scores, s)
	}
	for _, m := range all.Marks {
		in := of(m.EntryID)
		in.Marks = append(in.Marks, m)
	}
	for _, d := range all.Dones {
		in := of(d.EntryID)
		in.Dones = append(in.Dones, d)
	}
	for _, c := range all.Checklists {
		in := of(c.EntryID)
		in.Checklists = append(in.Checklists, c)
	}
	for _, d := range all.ChecklistDrafts {
		in := of(d.EntryID)
		in.ChecklistDrafts = append(in.ChecklistDrafts, d)
	}
	for _, a := range all.Adjustments {
		in := of(a.EntryID)
		in.Adjustments = append(in.Adjustments, a)
	}
	return out, nil
}

// readInputs reads what stands of every kind of input (see ofRoutine).
func readInputs(q DB, of, id string) (*RoutineInputs, error) {
	var in RoutineInputs
	var err error
	if in.Scores, err = currentScores(q, of, id); err != nil {
		return nil, err
	}
	if in.Marks, err = currentMarks(q, of, id); err != nil {
		return nil, err
	}
	if in.Dones, err = currentDones(q, of, id); err != nil {
		return nil, err
	}
	if in.Checklists, err = currentChecklists(q, of, id); err != nil {
		return nil, err
	}
	if in.ChecklistDrafts, err = currentChecklistDrafts(q, of, id); err != nil {
		return nil, err
	}
	if in.Adjustments, err = currentAdjustments(q, of, id); err != nil {
		return nil, err
	}
	return &in, nil
}

// inputEntries selects the entry of every input that stands, as often as it
// has inputs: what counts as having inputs is said here only.
const inputEntries = `SELECT entry_id FROM scores WHERE superseded='' UNION ALL SELECT entry_id FROM marks
	UNION ALL SELECT entry_id FROM checklists WHERE superseded='' UNION ALL SELECT entry_id FROM checklist_drafts`

// entriesWithInputs is RoutineHasInputs for every entry of the competition,
// in one query.
func entriesWithInputs(q DB) (map[string]bool, error) {
	return querySet(q, "SELECT DISTINCT entry_id FROM ("+inputEntries+")")
}

// entriesOnBehalf reads which entries of an event have a current score
// entered on a position's behalf (11.9), in one query.
func entriesOnBehalf(q DB, eventID string) (map[string]bool, error) {
	return querySet(q, "SELECT DISTINCT entry_id FROM scores WHERE "+ofEvent+" AND superseded='' AND on_behalf<>''", eventID)
}

func init() {
	RoutineHasInputs = func(q DB, entryID string) (bool, error) {
		n, err := count(q, "SELECT count(*) FROM ("+inputEntries+") WHERE "+ofRoutine, entryID)
		return n > 0, err
	}
	RoutinesHaveInputs = func(q DB, eventID string) (bool, error) {
		n, err := count(q, "SELECT count(*) FROM ("+inputEntries+") WHERE "+ofEvent, eventID)
		return n > 0, err
	}
	register("score.submit", func() Command { return &ScoreSubmit{} })
	register("mark.add", func() Command { return &MarkAdd{} })
	register("mark.code", func() Command { return &MarkCode{} })
	register("mark.remove", func() Command { return &MarkRemove{} })
	register("marks.done", func() Command { return &MarksDone{} })
	register("checklist.mark", func() Command { return &ChecklistMark{} })
	register("checklist.submit", func() Command { return &ChecklistSubmit{} })
	register("panel.reopen", func() Command { return &PanelReopen{} })
	register("panel.clear", func() Command { return &PanelClear{} })
}

// inputContext is what every input command resolves first: the current,
// unpublished routine, its event and ruleset, the layout, and the sender's
// seat and panel position under it.
type inputContext struct {
	entry      *Entry
	event      *Event
	def        *ruleset.Definition
	layout     *Layout
	seat       *Seat // nil for the organizer
	assignment Assignment
}

// beginInput checks the routine is current and unpublished in a ring the
// sender belongs to and resolves the sender's position (4.13).
func beginInput(p *prep, entryID string) (*inputContext, error) {
	ic := &inputContext{}
	current, entry, err := IsCurrent(p.tx, entryID)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, reject(CodeNotFound, "entry", "no such routine")
	}
	if !current {
		return nil, reject(CodeWrongState, "entry", "the routine is not the ring's current one; inputs are taken only for the competitor on the floor")
	}
	r, err := GetRoutine(p.tx, entryID)
	if err != nil {
		return nil, err
	}
	if r == nil || r.State == RoutinePublished {
		return nil, reject(CodeWrongState, "entry", "the routine is published; inputs are refused until it is reopened")
	}
	ic.entry = entry
	if ic.event, err = GetEvent(p.tx, entry.EventID); err != nil {
		return nil, err
	}
	if ic.def, err = p.model.rulesets.require(p.tx, ic.event.Ruleset, "entry"); err != nil {
		return nil, err
	}
	if ic.layout, err = LayoutFor(p.tx, p.model.rulesets, ic.event.RingID, ic.event.Ruleset); err != nil {
		return nil, err
	}
	if p.req.Actor.Kind == store.ActorSeat {
		if ic.seat, err = GetSeat(p.tx, p.req.Actor.ID); err != nil {
			return nil, err
		}
		if ic.seat == nil || ic.seat.RingID != ic.event.RingID {
			return nil, reject(CodeNotEntitled, "entry", "this seat is not in the routine's ring")
		}
		if ic.seat.Kind == SeatJudge {
			ic.assignment = ic.layout.Assignments[ic.seat.Number]
		}
	}
	return ic, nil
}

// judgePosition resolves a judge seat's panel position for an input of the
// given kind, checking the panel named (when any) is the seat's.
func (ic *inputContext) judgePosition(panel, kind string) (string, string, error) {
	if ic.seat == nil || ic.seat.Kind != SeatJudge {
		return "", "", reject(CodeNotEntitled, "panel", "only a judge seat gives this input")
	}
	a := ic.assignment
	if a.Standby() {
		return "", "", reject(CodeNotEntitled, "panel", "this seat is standing by for %q and has nothing to enter", ic.event.Name)
	}
	pd := ic.def.Panel(a.Panel)
	if pd == nil || pd.Input != kind {
		return "", "", reject(CodeNotEntitled, "panel", "position %s takes %s, not %s", a, inputNoun(pd), inputNoun(&ruleset.Panel{Input: kind}))
	}
	if panel != "" && panel != a.Panel {
		return "", "", reject(CodeNotEntitled, "panel", "this seat is position %s, not on panel %s", a, panel)
	}
	return a.Panel, strconv.Itoa(a.Position), nil
}

func inputNoun(p *ruleset.Panel) string {
	if p == nil {
		return "nothing"
	}
	switch p.Input {
	case ruleset.InputScore:
		return "scores"
	case ruleset.InputTimedMarks:
		return "timed marks"
	case ruleset.InputChecklist:
		return "checklists"
	}
	return p.Input
}

func (ic *inputContext) seatFields() (seatID, judgeName string) {
	if ic.seat == nil {
		return "", ""
	}
	return ic.seat.ID, ic.seat.JudgeName
}

// positionLabel names a panel position for people: "B2", "Head".
func positionLabel(panel, position string) string {
	if position == "head" {
		return "Head"
	}
	return panel + position
}

// ---- scores ----

// ScoreSubmit enters a score (7.1–7.5). From a judge seat the position is the
// seat's under the layout; from the head judge seat with no position it is
// the head judge's own score on the head judge panel (11.11); from the head
// judge or the organizer with a numbered position it is entered on that
// position's behalf and marked so (11.9). A submitted score is revised only
// after a reopen (7.5), by the judge or by the head judge on the position's
// behalf; the organizer, who has no reopen of its own, may correct it as it
// stands.
type ScoreSubmit struct {
	Entry    string `json:"entry"`
	Panel    string `json:"panel,omitempty"`
	Position string `json:"position,omitempty"`
	Value    string `json:"value"`
	// Filled by the server.
	ID         string `json:"id"`
	SeatID     string `json:"seat,omitempty"`
	JudgeName  string `json:"judge_name,omitempty"`
	OnBehalf   string `json:"on_behalf,omitempty"`
	Supersedes string `json:"supersedes,omitempty"`
}

func (c *ScoreSubmit) Kind() string   { return "score.submit" }
func (c *ScoreSubmit) Target() string { return c.Entry }

func (c *ScoreSubmit) prepare(p *prep) error {
	ic, err := beginInput(p, c.Entry)
	if err != nil {
		return err
	}
	c.ID, c.SeatID, c.JudgeName, c.OnBehalf, c.Supersedes = "", "", "", "", ""
	switch {
	case ic.seat != nil && ic.seat.Kind == SeatJudge:
		if c.Panel, c.Position, err = ic.judgePosition(c.Panel, ruleset.InputScore); err != nil {
			return err
		}
		c.SeatID, c.JudgeName = ic.seatFields()
	case ic.seat != nil && ic.seat.Kind == SeatHead && (c.Position == "" || c.Position == "head"):
		// The head judge's own optional score (11.11).
		if c.Panel == "" {
			c.Panel = ic.def.HeadJudgePanel
		}
		if c.Panel != ic.def.HeadJudgePanel {
			return reject(CodeInvalid, "panel", "the head judge's own score goes on panel %s", ic.def.HeadJudgePanel)
		}
		c.Position = "head"
		c.SeatID, c.JudgeName = ic.seatFields()
	case (ic.seat != nil && ic.seat.Kind == SeatHead) || p.req.Actor.Kind == store.ActorUser:
		// On a position's behalf (11.9).
		if c.Panel == "" || c.Position == "" {
			return reject(CodeInvalid, "position", "a score on a position's behalf names the panel and position")
		}
		pd := ic.def.Panel(c.Panel)
		if pd == nil || pd.Input != ruleset.InputScore {
			return reject(CodeInvalid, "panel", "panel %q is not a score panel", c.Panel)
		}
		n, err := strconv.Atoi(c.Position)
		if err != nil || n < 1 || n > ic.layout.Sizes[c.Panel] {
			return reject(CodeInvalid, "position", "panel %s has positions 1 to %d", c.Panel, ic.layout.Sizes[c.Panel])
		}
		c.OnBehalf = actorName(p.req.Actor)
		if ic.seat != nil {
			c.SeatID = ic.seat.ID
		}
	default:
		return reject(CodeNotEntitled, "entry", "this seat does not give scores")
	}
	v, err := decimal.NewFromString(c.Value)
	if err != nil {
		return reject(CodeInvalid, "value", "%q is not a number", c.Value)
	}
	if err := engine.ValidateScore(ic.def.Panel(c.Panel), v); err != nil {
		return reject(CodeInvalid, "value", "%v", err)
	}
	c.Value = v.String()
	// One current score per position (7.4); revising needs a reopen (7.5),
	// for the head judge entering on the position's behalf as for the judge,
	// unless the organizer is correcting it (11.9).
	var prevID string
	var reopened bool
	err = p.tx.QueryRow("SELECT id, reopened FROM scores WHERE entry_id=? AND panel=? AND position=? AND superseded=''", c.Entry, c.Panel, c.Position).Scan(&prevID, &reopened)
	switch {
	case err == sql.ErrNoRows:
	case err != nil:
		return err
	case reopened || (c.OnBehalf != "" && ic.seat == nil):
		c.Supersedes = prevID
	case c.OnBehalf != "":
		return reject(CodeWrongState, "value", "position %s has already submitted a score; reopen it to enter one on its behalf", positionLabel(c.Panel, c.Position))
	default:
		return reject(CodeWrongState, "value", "position %s has already submitted a score; the head judge must reopen it to change it", positionLabel(c.Panel, c.Position))
	}
	c.ID = p.newID()
	return nil
}

func (c *ScoreSubmit) apply(tx *sql.Tx) error {
	if c.Supersedes != "" {
		if err := exec(tx, "UPDATE scores SET superseded=? WHERE id=?", c.ID, c.Supersedes); err != nil {
			return err
		}
	}
	return exec(tx, `INSERT INTO scores(id, entry_id, panel, position, value, seat_id, device, judge_name, on_behalf) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Entry, c.Panel, c.Position, c.Value, c.SeatID, "", c.JudgeName, c.OnBehalf)
}

// ---- marks ----

// MarkAdd records a timed mark at its instant, with or without a code
// (8.1). The mark id is the client's, unique within the position's marks for
// the routine, so that a retry does not make two marks. A position that has
// given Done takes no mark until the head judge reopens it (8.3, 8.8).
type MarkAdd struct {
	Entry     string  `json:"entry"`
	Panel     string  `json:"panel,omitempty"`
	Mark      string  `json:"mark"`
	At        Instant `json:"at"`
	Code      string  `json:"code,omitempty"`
	Position  string  `json:"position,omitempty"`
	SeatID    string  `json:"seat,omitempty"`
	JudgeName string  `json:"judge_name,omitempty"`
}

func (c *MarkAdd) Kind() string   { return "mark.add" }
func (c *MarkAdd) Target() string { return c.Entry }

func (c *MarkAdd) prepare(p *prep) error {
	if err := checkInstant(c.At, "at"); err != nil {
		return err
	}
	if strings.TrimSpace(c.Mark) == "" {
		return reject(CodeInvalid, "mark", "a mark needs an identifier")
	}
	ic, err := beginInput(p, c.Entry)
	if err != nil {
		return err
	}
	if c.Panel, c.Position, err = ic.judgePosition(c.Panel, ruleset.InputTimedMarks); err != nil {
		return err
	}
	c.SeatID, c.JudgeName = ic.seatFields()
	if err := doneGiven(p, c.Entry, c.Panel, c.Position); err != nil {
		return err
	}
	if c.Code != "" {
		if c.Code, err = markCode(ic, c.Panel, c.Code); err != nil {
			return err
		}
	}
	n, err := count(p.tx, "SELECT count(*) FROM marks WHERE id=?", markRowID(c.Entry, c.Position, c.Mark))
	if err != nil {
		return err
	}
	if n > 0 {
		return reject(CodeDuplicate, "mark", "this mark is already recorded")
	}
	return nil
}

// markCode checks a mark's code against the panel's deduction table and
// returns it as the table writes it: codes are taken in either case, and one
// spelling is recorded so that positions agree on it.
func markCode(ic *inputContext, panel, code string) (string, error) {
	table, ok := ic.def.CodeTables[ic.def.Panel(panel).Codes]
	if !ok {
		return "", reject(CodeInvalid, "code", "panel %s has no code table", panel)
	}
	canonical, err := engine.CanonicalCode(&table, ruleset.Code(strings.TrimSpace(code)))
	if err != nil {
		return "", reject(CodeInvalid, "code", "%v", err)
	}
	return string(canonical), nil
}

func markRowID(entry, position, mark string) string { return entry + "/" + position + "/" + mark }

func (c *MarkAdd) apply(tx *sql.Tx) error {
	return exec(tx, `INSERT INTO marks(id, entry_id, panel, position, seat_id, device, judge_name, at_run, at_mono, at_wall, code) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		markRowID(c.Entry, c.Position, c.Mark), c.Entry, c.Panel, c.Position, c.SeatID, "", c.JudgeName, c.At.Run, int64(c.At.Mono), c.At.Wall.UnixNano(), c.Code)
}

// doneGiven refuses a change to the marks of a position that has given Done
// (8.3, 8.8): what is submitted stays as it is until the head judge reopens
// the position or its panel (7.5, 11.8), for marks as for a score or a
// checklist. The judge's screen is read-only from the press of Done; this is
// what holds whatever a device sends.
func doneGiven(p *prep, entry, panel, position string) error {
	n, err := count(p.tx, "SELECT count(*) FROM dones WHERE entry_id=? AND panel=? AND position=?", entry, panel, position)
	if err != nil {
		return err
	}
	if n > 0 {
		return reject(CodeWrongState, "entry", "position %s has given Done; the head judge must reopen it to change its marks", positionLabel(panel, position))
	}
	return nil
}

// ownMark finds the sender's mark, refusing another position's.
func ownMark(p *prep, ic *inputContext, entry, mark string) (*Mark, error) {
	panel, position, err := ic.judgePosition("", ruleset.InputTimedMarks)
	if err != nil {
		return nil, err
	}
	var m Mark
	err = p.tx.QueryRow("SELECT panel, position, code FROM marks WHERE id=?", markRowID(entry, position, mark)).Scan(&m.Panel, &m.Position, &m.Code)
	if err == sql.ErrNoRows {
		// Another position's mark of that id is not this seat's to touch.
		var owner string
		if e := p.tx.QueryRow("SELECT position FROM marks WHERE entry_id=? AND id LIKE ?", entry, entry+"/%/"+mark).Scan(&owner); e == nil {
			return nil, reject(CodeNotEntitled, "mark", "the mark belongs to position %s", positionLabel(panel, owner))
		}
		return nil, reject(CodeNotFound, "mark", "no such mark")
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// MarkCode attaches a code to a mark, or clears it with "" (8.1, 8.3), until
// the position gives Done.
type MarkCode struct {
	Entry    string `json:"entry"`
	Mark     string `json:"mark"`
	Code     string `json:"code"`
	Panel    string `json:"panel,omitempty"`
	Position string `json:"position,omitempty"`
}

func (c *MarkCode) Kind() string   { return "mark.code" }
func (c *MarkCode) Target() string { return c.Entry }

func (c *MarkCode) prepare(p *prep) error {
	ic, err := beginInput(p, c.Entry)
	if err != nil {
		return err
	}
	m, err := ownMark(p, ic, c.Entry, c.Mark)
	if err != nil {
		return err
	}
	c.Panel, c.Position = m.Panel, m.Position
	if err := doneGiven(p, c.Entry, c.Panel, c.Position); err != nil {
		return err
	}
	if c.Code != "" {
		if c.Code, err = markCode(ic, m.Panel, c.Code); err != nil {
			return err
		}
	}
	return nil
}

func (c *MarkCode) apply(tx *sql.Tx) error {
	return exec(tx, "UPDATE marks SET code=? WHERE id=?", c.Code, markRowID(c.Entry, c.Position, c.Mark))
}

// MarkRemove removes the sender's own mark (8.3), until the position gives
// Done.
type MarkRemove struct {
	Entry    string `json:"entry"`
	Mark     string `json:"mark"`
	Panel    string `json:"panel,omitempty"`
	Position string `json:"position,omitempty"`
}

func (c *MarkRemove) Kind() string   { return "mark.remove" }
func (c *MarkRemove) Target() string { return c.Entry }

func (c *MarkRemove) prepare(p *prep) error {
	ic, err := beginInput(p, c.Entry)
	if err != nil {
		return err
	}
	m, err := ownMark(p, ic, c.Entry, c.Mark)
	if err != nil {
		return err
	}
	c.Panel, c.Position = m.Panel, m.Position
	return doneGiven(p, c.Entry, c.Panel, c.Position)
}

func (c *MarkRemove) apply(tx *sql.Tx) error {
	return exec(tx, "DELETE FROM marks WHERE id=?", markRowID(c.Entry, c.Position, c.Mark))
}

// MarksDone is a timed-mark position's submission (8.8, 11.2): allowed only
// when every mark has a code, or there are none, and not while the routine's
// timer is running. It locks the position's marks (8.3) and stands until the
// head judge reopens the position (11.8), and is then given again.
//
// The timer holds it back because of the lock: a Done given in the middle of
// a performance would leave the judge unable to mark the next error without
// a reopen. Each routine of a pair has its own timer and they stop
// separately (23.6), so each decides for itself. A routine that is not timed,
// or whose timer was reset, takes Done at any moment, since marking does not
// depend on the timer (8.1).
type MarksDone struct {
	Entry     string `json:"entry"`
	Panel     string `json:"panel,omitempty"`
	Position  string `json:"position,omitempty"`
	SeatID    string `json:"seat,omitempty"`
	JudgeName string `json:"judge_name,omitempty"`
}

func (c *MarksDone) Kind() string   { return "marks.done" }
func (c *MarksDone) Target() string { return c.Entry }

func (c *MarksDone) prepare(p *prep) error {
	ic, err := beginInput(p, c.Entry)
	if err != nil {
		return err
	}
	if c.Panel, c.Position, err = ic.judgePosition(c.Panel, ruleset.InputTimedMarks); err != nil {
		return err
	}
	c.SeatID, c.JudgeName = ic.seatFields()
	timer, err := GetTimer(p.tx, c.Entry)
	if err != nil {
		return err
	}
	if timer.Running() {
		return reject(CodeWrongState, "entry", "the routine is still being timed; give Done once the timer has stopped")
	}
	uncoded, err := count(p.tx, "SELECT count(*) FROM marks WHERE entry_id=? AND panel=? AND position=? AND code=''", c.Entry, c.Panel, c.Position)
	if err != nil {
		return err
	}
	if uncoded > 0 {
		return reject(CodeWrongState, "entry", "%d mark(s) still lack a code; Done is enabled once every mark has one", uncoded)
	}
	return nil
}

func (c *MarksDone) apply(tx *sql.Tx) error {
	return exec(tx, `INSERT INTO dones(entry_id, panel, position, seat_id, device, judge_name) VALUES (?, ?, ?, ?, '', ?)
		ON CONFLICT(entry_id, panel, position) DO UPDATE SET seat_id=excluded.seat_id, judge_name=excluded.judge_name`, c.Entry, c.Panel, c.Position, c.SeatID, c.JudgeName)
}

// ---- checklists ----

// ChecklistMark sets one declared element of the sender's checklist to
// confirmed or failed, or back to untouched with "" (9.2), as the judge
// marks it. The checklist in progress is kept for the position and shown to
// the head judge (11.15); nothing counts until the judge submits (9.3).
// After submitting, marking needs a reopen (7.5), and then goes on from the
// marks as the judge left them.
//
// The checklist in progress holds exactly what the judge set. The failures
// a failed technique forces on the connections beside it (9.2, D3) are not
// written into it, so that a judge who takes the failure back has the
// connections as they were left; the applications show them from each
// element's FailsWith, and ChecklistSubmit records them.
type ChecklistMark struct {
	Entry   string         `json:"entry"`
	Panel   string         `json:"panel,omitempty"`
	Element int            `json:"element"`
	Outcome engine.Outcome `json:"outcome"`
	// Filled by the server: the position, and the whole checklist in progress
	// with this element set.
	Position  string           `json:"position,omitempty"`
	SeatID    string           `json:"seat,omitempty"`
	JudgeName string           `json:"judge_name,omitempty"`
	Outcomes  []engine.Outcome `json:"outcomes,omitempty"`
}

func (c *ChecklistMark) Kind() string   { return "checklist.mark" }
func (c *ChecklistMark) Target() string { return c.Entry }

func (c *ChecklistMark) prepare(p *prep) error {
	ic, err := beginInput(p, c.Entry)
	if err != nil {
		return err
	}
	if c.Panel, c.Position, err = ic.judgePosition(c.Panel, ruleset.InputChecklist); err != nil {
		return err
	}
	c.SeatID, c.JudgeName = ic.seatFields()
	decl, err := engine.ParseDeclaration(ic.def, ic.def.StyleGroupOf(ic.event.Style), ic.entry.Declared)
	if err != nil {
		return reject(CodeRuleset, "entry", "the routine has no valid declaration (%v); the head judge proceeds with a difficulty of zero", err)
	}
	if c.Element < 0 || c.Element >= len(decl.Elements) {
		return reject(CodeInvalid, "element", "the declaration has elements 0 to %d", len(decl.Elements)-1)
	}
	var reopened bool
	err = p.tx.QueryRow("SELECT reopened FROM checklists WHERE entry_id=? AND panel=? AND position=? AND superseded=''", c.Entry, c.Panel, c.Position).Scan(&reopened)
	switch {
	case err == sql.ErrNoRows:
	case err != nil:
		return err
	case !reopened:
		return reject(CodeWrongState, "outcome", "position %s has already submitted; the head judge must reopen it to change it", positionLabel(c.Panel, c.Position))
	}
	// What the mark is made on: the judge's marks so far, or an untouched sheet.
	var draft string
	err = p.tx.QueryRow("SELECT outcomes FROM checklist_drafts WHERE entry_id=? AND panel=? AND position=?", c.Entry, c.Panel, c.Position).Scan(&draft)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	c.Outcomes = nil
	if err == nil {
		if err := json.Unmarshal([]byte(draft), &c.Outcomes); err != nil {
			return err
		}
	}
	if len(c.Outcomes) != len(decl.Elements) {
		c.Outcomes = make([]engine.Outcome, len(decl.Elements))
	}
	c.Outcomes[c.Element] = c.Outcome
	if err := engine.ValidateChecklist(decl, engine.Checklist{Outcomes: c.Outcomes}); err != nil {
		return reject(CodeInvalid, "outcome", "%v", err)
	}
	return nil
}

func (c *ChecklistMark) apply(tx *sql.Tx) error {
	return keepMarks(tx, c.Entry, c.Panel, c.Position, c.SeatID, c.JudgeName, c.Outcomes)
}

// keepMarks writes a position's checklist as its judge has marked it.
func keepMarks(tx *sql.Tx, entry, panel, position, seat, judge string, marks []engine.Outcome) error {
	outcomes, err := json.Marshal(marks)
	if err != nil {
		return err
	}
	return exec(tx, `INSERT INTO checklist_drafts(entry_id, panel, position, seat_id, judge_name, outcomes) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(entry_id, panel, position) DO UPDATE SET seat_id=excluded.seat_id, judge_name=excluded.judge_name, outcomes=excluded.outcomes`,
		entry, panel, position, seat, judge, string(outcomes))
}

// ChecklistSubmit submits a checklist (9.2, 9.3): one outcome per declared
// element in sheet order; sent without outcomes it submits the position's
// checklist in progress. Where the ruleset makes connections depend on
// techniques, a connection beside a technique the judge failed is submitted as
// failed, whatever was set on it (9.2, D3), and need not be marked; every other
// element must be. After submitting, a revision needs a reopen (7.5).
type ChecklistSubmit struct {
	Entry    string           `json:"entry"`
	Panel    string           `json:"panel,omitempty"`
	Outcomes []engine.Outcome `json:"outcomes"`
	// Marked is filled by the server: the outcomes as the judge set them,
	// without the forced failures, for the judge to go on from after a reopen
	// (9.6).
	Marked     []engine.Outcome `json:"marked"`
	Position   string           `json:"position,omitempty"`
	ID         string           `json:"id"`
	SeatID     string           `json:"seat,omitempty"`
	JudgeName  string           `json:"judge_name,omitempty"`
	Supersedes string           `json:"supersedes,omitempty"`
}

func (c *ChecklistSubmit) Kind() string   { return "checklist.submit" }
func (c *ChecklistSubmit) Target() string { return c.Entry }

func (c *ChecklistSubmit) prepare(p *prep) error {
	ic, err := beginInput(p, c.Entry)
	if err != nil {
		return err
	}
	if c.Panel, c.Position, err = ic.judgePosition(c.Panel, ruleset.InputChecklist); err != nil {
		return err
	}
	c.SeatID, c.JudgeName = ic.seatFields()
	decl, err := engine.ParseDeclaration(ic.def, ic.def.StyleGroupOf(ic.event.Style), ic.entry.Declared)
	if err != nil {
		return reject(CodeRuleset, "entry", "the routine has no valid declaration (%v); the head judge proceeds with a difficulty of zero", err)
	}
	if c.Outcomes == nil {
		var draft string
		err := p.tx.QueryRow("SELECT outcomes FROM checklist_drafts WHERE entry_id=? AND panel=? AND position=?", c.Entry, c.Panel, c.Position).Scan(&draft)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil {
			if err := json.Unmarshal([]byte(draft), &c.Outcomes); err != nil {
				return err
			}
		}
		if c.Outcomes == nil {
			c.Outcomes = make([]engine.Outcome, len(decl.Elements))
		}
	}
	if err := engine.ValidateChecklist(decl, engine.Checklist{Outcomes: c.Outcomes}); err != nil {
		return reject(CodeInvalid, "outcomes", "%v", err)
	}
	// A judge who fails a technique thereby fails the connections beside it
	// (9.2, D3), where the ruleset makes connections depend on techniques.
	// The failures are written into the payload here, so the submitted
	// checklist, the log and the calculation all carry them.
	c.Marked = c.Outcomes
	if connectionsFailWithTechniques(ic.def.Panel(c.Panel)) {
		c.Outcomes = engine.ForceFailed(decl, c.Outcomes)
	}
	// Every element is marked, or failed just now with its technique (9.3).
	if i := slices.Index(c.Outcomes, engine.Untouched); i >= 0 {
		return reject(CodeInvalid, "outcomes", "element %d (%s) is not marked; every element is marked before submitting", i+1, decl.Elements[i].Code)
	}
	var prevID string
	var reopened bool
	err = p.tx.QueryRow("SELECT id, reopened FROM checklists WHERE entry_id=? AND panel=? AND position=? AND superseded=''", c.Entry, c.Panel, c.Position).Scan(&prevID, &reopened)
	switch {
	case err == sql.ErrNoRows:
	case err != nil:
		return err
	case reopened:
		c.Supersedes = prevID
	default:
		return reject(CodeWrongState, "outcomes", "position %s has already submitted; the head judge must reopen it to change it", positionLabel(c.Panel, c.Position))
	}
	c.ID = p.newID()
	return nil
}

// apply stores the outcomes of the payload as they are. The failures a failed
// technique forces on its connections (9.2, D3) were written into the payload
// by prepare, so a log written before that rule replays to the checklists it
// held then: nothing is forced on replay.
func (c *ChecklistSubmit) apply(tx *sql.Tx) error {
	if c.Supersedes != "" {
		if err := exec(tx, "UPDATE checklists SET superseded=? WHERE id=?", c.ID, c.Supersedes); err != nil {
			return err
		}
	}
	// The judge's own marks are kept for a reopen.
	if err := keepMarks(tx, c.Entry, c.Panel, c.Position, c.SeatID, c.JudgeName, c.Marked); err != nil {
		return err
	}
	outcomes, err := json.Marshal(c.Outcomes)
	if err != nil {
		return err
	}
	return exec(tx, `INSERT INTO checklists(id, entry_id, panel, position, seat_id, device, judge_name, outcomes) VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
		c.ID, c.Entry, c.Panel, c.Position, c.SeatID, c.JudgeName, string(outcomes))
}

// connectionsFailWithTechniques says whether, on this panel, a judge who
// fails a technique thereby fails the connections beside it (9.2, D3). Rules
// are data: it is so where the panel's capped-sum step makes connections
// depend on techniques, the same parameter by which the engine voids an
// agreed connection beside a technique the panel did not confirm.
func connectionsFailWithTechniques(p *ruleset.Panel) bool {
	if p == nil || p.Input != ruleset.InputChecklist {
		return false
	}
	for i := range p.Aggregation {
		a := &p.Aggregation[i]
		if a.Kind == ruleset.AggCappedSum && a.ConnectionDependsOnTechniques != nil && *a.ConnectionDependsOnTechniques {
			return true
		}
	}
	return false
}

// ---- head judge: reopen and clear ----

// headJudgeInput checks a head judge command on the current routine.
func headJudgeInput(p *prep, entryID string) (*inputContext, error) {
	ic, err := beginInput(p, entryID)
	if err != nil {
		return nil, err
	}
	if p.req.Actor.Kind == store.ActorSeat && (ic.seat == nil || ic.seat.Kind != SeatHead) {
		return nil, reject(CodeNotEntitled, "entry", "only the head judge seat may do this")
	}
	return ic, nil
}

// PanelReopen lets a seat, or a whole panel, submit again. On a score or
// checklist panel the submitted scores or checklists may then be revised
// (7.5, 7.6). On a timed-marks panel it withdraws the position's Done (8.8,
// 11.8): the seat counts as not submitted until its judge gives Done again,
// and its marks, which Done had locked (8.3), are untouched and the judge's
// to change again.
// Position "" means the whole panel. Reopening a position that has submitted
// nothing is accepted and changes nothing.
type PanelReopen struct {
	Entry    string `json:"entry"`
	Panel    string `json:"panel"`
	Position string `json:"position,omitempty"`
}

func (c *PanelReopen) Kind() string   { return "panel.reopen" }
func (c *PanelReopen) Target() string { return c.Entry }

func (c *PanelReopen) prepare(p *prep) error {
	ic, err := headJudgeInput(p, c.Entry)
	if err != nil {
		return err
	}
	if ic.def.Panel(c.Panel) == nil {
		return reject(CodeNotFound, "panel", "no such panel")
	}
	return nil
}

// apply works from the payload alone, which does not say what kind of input
// the panel takes, so it does all three things: a score and a checklist are
// marked reopened, and a Done is withdrawn (8.8, 11.8). Each touches only the
// rows of its own kind of panel: a score or checklist panel has no rows in
// dones, and a timed-marks panel none in scores or checklists. Replay
// reproduces the state of a log written before Done could be withdrawn this
// way, because a panel.reopen of a timed-marks panel was never accepted then.
func (c *PanelReopen) apply(tx *sql.Tx) error {
	for _, stmt := range []string{
		"UPDATE scores SET reopened=1 WHERE entry_id=? AND panel=? AND superseded=''",
		"UPDATE checklists SET reopened=1 WHERE entry_id=? AND panel=? AND superseded=''",
		"DELETE FROM dones WHERE entry_id=? AND panel=?",
	} {
		args := []any{c.Entry, c.Panel}
		if c.Position != "" {
			stmt += " AND position=?"
			args = append(args, c.Position)
		}
		if err := exec(tx, stmt, args...); err != nil {
			return err
		}
	}
	return nil
}

// Cleared says what a clear will remove, for the confirmation (11.8).
type Cleared struct {
	Scores     int `json:"scores"`
	Marks      int `json:"marks"`
	Checklists int `json:"checklists"`
}

// PanelClear clears a panel's inputs for a re-judge (11.8), after a
// confirmation that says exactly what goes. Cleared rows stay in the state
// as superseded, and in the log.
type PanelClear struct {
	Entry   string   `json:"entry"`
	Panel   string   `json:"panel"`
	Confirm string   `json:"confirm,omitempty"`
	Cleared *Cleared `json:"cleared,omitempty"`
}

func (c *PanelClear) Kind() string   { return "panel.clear" }
func (c *PanelClear) Target() string { return c.Entry }

func (c *PanelClear) prepare(p *prep) error {
	ic, err := headJudgeInput(p, c.Entry)
	if err != nil {
		return err
	}
	if ic.def.Panel(c.Panel) == nil {
		return reject(CodeNotFound, "panel", "no such panel")
	}
	cl := &Cleared{}
	if cl.Scores, err = count(p.tx, "SELECT count(*) FROM scores WHERE entry_id=? AND panel=? AND superseded=''", c.Entry, c.Panel); err != nil {
		return err
	}
	if cl.Marks, err = count(p.tx, "SELECT count(*) FROM marks WHERE entry_id=? AND panel=?", c.Entry, c.Panel); err != nil {
		return err
	}
	// Checklists being marked go with the submitted ones.
	if cl.Checklists, err = checklistPositions(p.tx, c.Entry, c.Panel); err != nil {
		return err
	}
	if cl.Scores+cl.Marks+cl.Checklists == 0 {
		return reject(CodeWrongState, "panel", "panel %s has no inputs to clear", c.Panel)
	}
	c.Cleared = cl
	if c.Confirm != Confirmed {
		return &Rejection{Code: CodeConfirmation, Field: "confirm", Message: fmt.Sprintf("this clears panel %s for a re-judge: %d score(s), %d mark(s), %d checklist(s)", c.Panel, cl.Scores, cl.Marks, cl.Checklists), Details: cl}
	}
	return nil
}

func (c *PanelClear) apply(tx *sql.Tx) error {
	return clearPanel(tx, c.Entry, c.Panel)
}

func clearPanel(tx *sql.Tx, entry, panel string) error {
	for _, stmt := range []string{
		"UPDATE scores SET superseded='cleared' WHERE entry_id=? AND panel=? AND superseded=''",
		"UPDATE checklists SET superseded='cleared' WHERE entry_id=? AND panel=? AND superseded=''",
		"DELETE FROM checklist_drafts WHERE entry_id=? AND panel=?",
		"DELETE FROM marks WHERE entry_id=? AND panel=?",
		"DELETE FROM dones WHERE entry_id=? AND panel=?",
	} {
		if err := exec(tx, stmt, entry, panel); err != nil {
			return err
		}
	}
	return nil
}
