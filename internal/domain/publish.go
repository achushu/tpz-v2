package domain

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"tpz/internal/engine"
	"tpz/internal/ruleset"
	"tpz/internal/store"
)

// Adjustment is a head judge adjustment (11.3, 11.4).
type Adjustment struct {
	ID      string `json:"id"`
	EntryID string `json:"entry"`
	Code    string `json:"code,omitempty"`
	// Mark is the judge's mark the code was added from, "" when it was typed.
	Mark    string      `json:"mark,omitempty"`
	Value   string      `json:"value"`
	Reason  string      `json:"reason"`
	By      store.Actor `json:"by"`
	Removed bool        `json:"removed,omitempty"`
}

// adjustmentsQuery asks for the adjustments that were not removed (see
// ofRoutine), by the index of their entries.
func adjustmentsQuery(of string) string {
	return "SELECT id, entry_id, code, mark, value, reason, by_kind, by_id, removed FROM adjustments WHERE " + of + " AND removed=0 ORDER BY rowid"
}

// currentAdjustments returns the adjustments that were not removed (see
// ofRoutine).
func currentAdjustments(q DB, of, id string) ([]Adjustment, error) {
	return queryAll(q, func(row scanner) (Adjustment, error) {
		var a Adjustment
		if err := row.Scan(&a.ID, &a.EntryID, &a.Code, &a.Mark, &a.Value, &a.Reason, &a.By.Kind, &a.By.ID, &a.Removed); err != nil {
			return a, err
		}
		return a, nil
	}, adjustmentsQuery(of), id)
}

func init() {
	register("adjustment.add", func() Command { return &AdjustmentAdd{} })
	register("adjustment.remove", func() Command { return &AdjustmentRemove{} })
	register("publish", func() Command { return &Publish{} })
	register("reopen", func() Command { return &Reopen{} })
}

// AdjustmentAdd adds an adjustment (11.3): an amount and a reason, or a code
// from any of the ruleset's deduction tables, whose value becomes the amount
// and whose name the reason, on the head judge's authority alone. A code
// from a timed-marks panel's own table counts as a deduction of that panel's
// score, any other as an adjustment of the result; the engine decides which
// at each calculation. Only the increment is validated (11.4). A time
// deduction (6.7) is an amount with Time in place of a reason: the reason is
// written here from it, in one form whatever the head judge's language, and
// that form is how the views know the adjustment for a time deduction. A code
// added from a judge's mark on the time graph (11.14) comes with Mark, the
// mark's id there, and counts as one that was typed.
type AdjustmentAdd struct {
	Entry  string          `json:"entry"`
	Code   string          `json:"code,omitempty"`
	Mark   string          `json:"mark,omitempty"`
	Value  string          `json:"value,omitempty"`
	Reason string          `json:"reason,omitempty"`
	Time   *AdjustmentTime `json:"time,omitempty"`
	ID     string          `json:"id"`
	By     store.Actor     `json:"by"`
}

// AdjustmentTime is what a time deduction says beside its amount (6.7):
// whether the routine was over or under its time, and by how many seconds.
type AdjustmentTime struct {
	Which   string `json:"which"`
	Seconds string `json:"seconds"`
}

// The two ways a routine misses its time.
const (
	TimeOver  = "over"
	TimeUnder = "under"
)

// reason is the reason of a time deduction's adjustment, as the explanation
// and the audit trail read it: "Time: over by 3.2 s".
func (t AdjustmentTime) reason() string {
	return fmt.Sprintf("Time: %s by %s s", t.Which, t.Seconds)
}

var timeReason = regexp.MustCompile(`^Time: (` + TimeOver + `|` + TimeUnder + `) by (\d+(?:\.\d+)?) s$`)

// TimeDeductionOf reads a time deduction back from an adjustment's reason,
// nil for any other adjustment.
func TimeDeductionOf(a Adjustment) *AdjustmentTime {
	if a.Code != "" {
		return nil
	}
	m := timeReason.FindStringSubmatch(a.Reason)
	if m == nil {
		return nil
	}
	return &AdjustmentTime{Which: m[1], Seconds: m[2]}
}

func (c *AdjustmentAdd) Kind() string   { return "adjustment.add" }
func (c *AdjustmentAdd) Target() string { return c.Entry }

func (c *AdjustmentAdd) prepare(p *prep) error {
	ic, err := headJudgeInput(p, c.Entry)
	if err != nil {
		return err
	}
	if c.Time != nil && c.Code != "" {
		return reject(CodeInvalid, "time", "a time deduction is an amount, not a code")
	}
	if c.Code != "" {
		entry, _ := ic.def.FindDeduction(ruleset.Code(strings.TrimSpace(c.Code)))
		if entry == nil {
			return reject(CodeInvalid, "code", "code %q is not in the ruleset's deduction tables (%s)", c.Code, strings.Join(ic.def.DeductionTables(), ", "))
		}
		// Recorded as the table writes it, however it was typed (70a → 70A).
		// The table it is found in says what it counts as, each time the
		// result is calculated: a deduction of the panel that marks from that
		// table, or an adjustment of the result (ruleset.DeductionPanel).
		c.Code = string(entry.Code)
		value, _, names := entry.For(ic.def.StyleGroupOf(ic.event.Style))
		c.Value = value.String()
		if c.Reason == "" {
			// The reason is kept with the result, so it names the code as the
			// rules word it, never by its short name (3.11, 11.3).
			c.Reason = fmt.Sprintf("%s %s", c.Code, codeName(names))
		}
	}
	if c.Mark != "" {
		if err := c.checkMark(p); err != nil {
			return err
		}
	}
	if c.Time != nil {
		if err := oneOf(c.Time.Which, "time.which", TimeOver, TimeUnder); err != nil {
			return err
		}
		s, err := decimal.NewFromString(strings.TrimSpace(c.Time.Seconds))
		if err != nil || s.Sign() <= 0 {
			return reject(CodeInvalid, "time.seconds", "%q is not a number of seconds over or under the time", c.Time.Seconds)
		}
		c.Time.Seconds = s.String()
		c.Reason = c.Time.reason()
	}
	if c.Reason == "" {
		return reject(CodeInvalid, "reason", "an adjustment needs a reason or a code")
	}
	v, err := decimal.NewFromString(c.Value)
	if err != nil {
		return reject(CodeInvalid, "value", "%q is not a number", c.Value)
	}
	if v.IsZero() {
		return reject(CodeInvalid, "value", "an adjustment of zero changes nothing")
	}
	if err := engine.ValidateAdjustment(ic.def, engine.Adjustment{Value: v}); err != nil {
		return reject(CodeInvalid, "value", "%v", err)
	}
	c.Value = v.String()
	c.ID = p.newID()
	c.By = p.req.Actor
	return nil
}

// checkMark checks the mark a deduction is added from (11.3): one of the
// routine's, still with the code that is added, and not added already.
func (c *AdjustmentAdd) checkMark(p *prep) error {
	if c.Code == "" {
		return reject(CodeInvalid, "mark", "a deduction from a mark needs the mark's code")
	}
	var code string
	err := p.tx.QueryRow("SELECT code FROM marks WHERE id=? AND entry_id=?", c.Mark, c.Entry).Scan(&code)
	if errors.Is(err, sql.ErrNoRows) {
		return reject(CodeNotFound, "mark", "no such mark on this routine")
	}
	if err != nil {
		return err
	}
	if code != c.Code {
		return reject(CodeStale, "mark", "the mark's code is no longer %s", c.Code)
	}
	n, err := count(p.tx, "SELECT count(*) FROM adjustments WHERE entry_id=? AND mark=? AND code=? AND removed=0", c.Entry, c.Mark, c.Code)
	if err != nil {
		return err
	}
	if n > 0 {
		return reject(CodeWrongState, "mark", "this mark was already added as a deduction")
	}
	return nil
}

func codeName(names map[string]string) string {
	if n, ok := names["en"]; ok {
		return n
	}
	for _, k := range slices.Sorted(maps.Keys(names)) {
		return names[k]
	}
	return ""
}

func (c *AdjustmentAdd) apply(tx *sql.Tx) error {
	return exec(tx, "INSERT INTO adjustments(id, entry_id, code, mark, value, reason, by_kind, by_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		c.ID, c.Entry, c.Code, c.Mark, c.Value, c.Reason, c.By.Kind, c.By.ID)
}

// AdjustmentRemove removes an adjustment before publishing (11.3).
type AdjustmentRemove struct {
	Entry      string `json:"entry"`
	Adjustment string `json:"adjustment"`
}

func (c *AdjustmentRemove) Kind() string   { return "adjustment.remove" }
func (c *AdjustmentRemove) Target() string { return c.Entry }

func (c *AdjustmentRemove) prepare(p *prep) error {
	if _, err := headJudgeInput(p, c.Entry); err != nil {
		return err
	}
	n, err := count(p.tx, "SELECT count(*) FROM adjustments WHERE id=? AND entry_id=? AND removed=0", c.Adjustment, c.Entry)
	if err != nil {
		return err
	}
	if n == 0 {
		return reject(CodeNotFound, "adjustment", "no such adjustment on this routine")
	}
	return nil
}

func (c *AdjustmentRemove) apply(tx *sql.Tx) error {
	return exec(tx, "UPDATE adjustments SET removed=1 WHERE id=?", c.Adjustment)
}

// ---- calculation ----

// Calculation is a routine's current result with everything it was computed
// from (10.6, 10.7).
type Calculation struct {
	Entry  *Entry
	Event  *Event
	Def    *ruleset.Definition
	Layout *Layout
	Inputs *RoutineInputs
	Result *engine.Result
	Timer  *Timer
	// Time is the duration assessed against the ruleset's limits (6.7), nil
	// without a stopped timer or without limits for the style.
	Time *engine.TimeAssessment
}

// Final returns the result as text, "" when there is none (10.8).
func (c *Calculation) Final() string {
	if c.Result == nil || c.Result.Final == nil {
		return ""
	}
	return c.Result.Final.StringFixed(int32(c.Def.Result.Rounding.Places))
}

// Calculate computes a routine's result from its inputs and the event's
// ruleset version, and nothing else (10.1).
func (m *Model) Calculate(q DB, entryID string) (*Calculation, error) {
	entry, err := GetEntry(q, entryID)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, reject(CodeNotFound, "entry", "no such routine")
	}
	event, err := GetEvent(q, entry.EventID)
	if err != nil {
		return nil, err
	}
	def, err := m.rulesets.Get(q, event.Ruleset)
	if err != nil {
		return nil, err
	}
	if def == nil {
		return nil, fmt.Errorf("ruleset %s is not loaded", event.Ruleset)
	}
	layout, err := LayoutFor(q, m.rulesets, event.RingID, event.Ruleset)
	if err != nil {
		return nil, err
	}
	in, err := GetInputs(q, entryID)
	if err != nil {
		return nil, err
	}
	timer, err := GetTimer(q, entryID)
	if err != nil {
		return nil, err
	}
	calc := &Calculation{Entry: entry, Event: event, Def: def, Layout: layout, Inputs: in, Timer: timer}
	if err := calc.compute(); err != nil {
		return nil, err
	}
	return calc, nil
}

// compute works the result out, and the assessment of the time, from the
// rest of the calculation, which the caller has read: one routine's
// (Calculate), or that of each routine of an event (publishedCalculations).
func (c *Calculation) compute() error {
	entry, event, def, layout, in := c.Entry, c.Event, c.Def, c.Layout, c.Inputs
	ei := engine.Inputs{Style: event.Style, Declared: entry.Declared, PanelSizes: layout.Sizes,
		Scores: map[string][]engine.Score{}, Marks: map[string][]engine.Mark{}, Checklists: map[string][]engine.Checklist{}}
	for _, s := range in.Scores {
		v, err := decimal.NewFromString(s.Value)
		if err != nil {
			return err
		}
		ei.Scores[s.Panel] = append(ei.Scores[s.Panel], engine.Score{Position: parsePosition(s.Position), Value: v})
	}
	run := commonRun(in.Marks)
	for _, mk := range in.Marks {
		ei.Marks[mk.Panel] = append(ei.Marks[mk.Panel], engine.Mark{ID: mk.ID, Position: parsePosition(mk.Position), At: markTime(mk.At, run), Code: ruleset.Code(mk.Code)})
	}
	for i := range def.Panels {
		p := &def.Panels[i]
		if p.Input != ruleset.InputChecklist {
			continue
		}
		submitted, drafts := c.checklists(p.ID)
		if len(drafts) > 0 && connectionsFailWithTechniques(p) {
			// What ChecklistSubmit writes into a submission holds for the marks too
			// (9.2, D3). Without a valid declaration the engine counts none of them (9.4).
			if decl, err := engine.ParseDeclaration(def, def.StyleGroupOf(event.Style), entry.Declared); err == nil {
				for j := range drafts {
					drafts[j].Outcomes = engine.ForceFailed(decl, drafts[j].Outcomes)
				}
			}
		}
		ei.Checklists[p.ID] = append(submitted, drafts...)
	}
	for _, a := range in.Adjustments {
		v, err := decimal.NewFromString(a.Value)
		if err != nil {
			return err
		}
		ei.Adjustments = append(ei.Adjustments, engine.Adjustment{ID: a.ID, Code: ruleset.Code(a.Code), Value: v, Reason: a.Reason})
	}
	res, err := engine.Compute(def, ei)
	if err != nil {
		return err
	}
	c.Result = res
	if d, ok, _ := c.Timer.Duration(); ok {
		c.Time = engine.AssessTime(def, event.Style, d)
	}
	return nil
}

// checklists returns what counts of each position of a checklist panel, one
// sheet for each: its submission while that stands, and otherwise its marks so
// far (9.2), as its judge set them. A reopened position's submission is
// superseded by its marks at once, which begin as what it had submitted (9.6).
func (c *Calculation) checklists(panel string) (submitted, drafts []engine.Checklist) {
	for _, cl := range c.Inputs.Checklists {
		if cl.Panel == panel && !cl.Reopened {
			submitted = append(submitted, engine.Checklist{Position: parsePosition(cl.Position), Outcomes: cl.Outcomes})
		}
	}
	for _, d := range c.Inputs.ChecklistDrafts {
		if d.Panel == panel {
			drafts = append(drafts, engine.Checklist{Position: parsePosition(d.Position), Outcomes: d.Outcomes})
		}
	}
	return submitted, drafts
}

// ChecklistMarks counts how many declared elements a position of a checklist
// panel confirmed and how many it has not marked, as the calculation took them:
// a connection failed with its technique (9.2, D3) is marked, and not confirmed.
// Both are 0 without a valid declaration.
func (c *Calculation) ChecklistMarks(panel, position string) (confirmed, unmarked int) {
	comp := c.Result.Components[panel]
	if comp == nil || comp.Elements == nil {
		return 0, 0
	}
	pos := parsePosition(position)
	for _, e := range comp.Elements.Elements {
		given := engine.Untouched
		for _, f := range e.Findings {
			if f.Position == pos {
				given = f.Given
			}
		}
		switch given {
		case engine.Confirmed:
			confirmed++
		case engine.Untouched:
			unmarked++
		}
	}
	return confirmed, unmarked
}

// allMarked reports whether a position of a checklist panel has marked every
// declared element, which is when its checklist is in (9.2, 11.2): Submit only
// locks it (9.3). It is not so of a routine that declares nothing to mark.
func (c *Calculation) allMarked(panel, position string) bool {
	comp := c.Result.Components[panel]
	if comp == nil || comp.Elements == nil || len(comp.Elements.Elements) == 0 {
		return false
	}
	_, unmarked := c.ChecklistMarks(panel, position)
	return unmarked == 0
}

func parsePosition(s string) engine.Position {
	if s == "head" {
		return engine.HeadPosition
	}
	n, _ := strconv.Atoi(s)
	return engine.Pos(n)
}

// commonRun returns the run every mark was timed in, or "" when they span
// runs (then the wall clock orders them, design §6.4).
func commonRun(marks []Mark) string {
	run := ""
	for i, m := range marks {
		if i == 0 {
			run = m.At.Run
		} else if m.At.Run != run {
			return ""
		}
	}
	return run
}

// markTime places an instant on a time line the engine can compare: the
// monotonic reading within one run, else the wall clock.
func markTime(i Instant, run string) time.Time {
	if run != "" && i.Run == run {
		return time.Unix(0, 0).Add(i.Mono)
	}
	return i.Wall
}

// ---- publishing ----

// Problem is one thing the publish confirmation must show (11.5). Position is
// the panel position it is about ("A2"), or the panel where it is the panel's.
type Problem struct {
	Position string `json:"position"`
	Seat     string `json:"seat,omitempty"`
	Message  string `json:"message"`
}

// PublishProblems lists the seats that have not submitted a score, the elements
// a checklist's judge has not marked, the marks without a code (11.2, 8.5) and
// the deductions taken twice, by a panel and by the head judge from one of the
// marks that matched (11.14). A missing declaration is not one (9.4).
func PublishProblems(q DB, calc *Calculation) ([]Problem, error) {
	var out []Problem
	seats, err := ListSeats(q, calc.Event.RingID)
	if err != nil {
		return nil, err
	}
	seatOf := map[string]string{}
	for _, s := range seats {
		if s.Kind == SeatJudge {
			seatOf[calc.Layout.Assignments[s.Number].String()] = s.Label()
		}
	}
	scored := map[string]bool{}
	for _, s := range calc.Inputs.Scores {
		scored[s.Panel+s.Position] = true
	}
	uncoded := map[string]int{}
	for _, m := range calc.Inputs.Marks {
		if m.Code == "" {
			uncoded[m.Panel+m.Position]++
		}
	}
	for _, p := range calc.Def.Panels {
		for pos := 1; pos <= calc.Layout.Sizes[p.ID]; pos++ {
			key := p.ID + strconv.Itoa(pos)
			seat := seatOf[key]
			switch p.Input {
			case ruleset.InputScore:
				if !scored[key] {
					out = append(out, Problem{Position: key, Seat: seat, Message: fmt.Sprintf("%s (%s) has not submitted a score", seat, key)})
				}
			case ruleset.InputTimedMarks:
				// Done is refused while a mark has no code (8.8), so such a position has not given it.
				if n := uncoded[key]; n > 0 {
					out = append(out, Problem{Position: key, Seat: seat, Message: fmt.Sprintf("%s (%s) has not given Done; %d mark(s) without a code", seat, key, n)})
				}
			case ruleset.InputChecklist:
				// The marks count without a Submit (9.2), so only an element without one is a problem.
				if _, n := calc.ChecklistMarks(p.ID, strconv.Itoa(pos)); n > 0 {
					out = append(out, Problem{Position: key, Seat: seat, Message: fmt.Sprintf("%s (%s) has not marked %d element(s)", seat, key, n)})
				}
			}
		}
	}
	for _, tl := range markTimelines(calc) {
		for _, h := range tl.HeadJudge {
			if h.Mark != "" && slices.ContainsFunc(tl.Deductions, func(d TimelineDeduction) bool { return slices.Contains(d.Marks, h.Mark) }) {
				out = append(out, Problem{Position: tl.Panel, Message: fmt.Sprintf("%s is deducted twice, by the panel and by the head judge", h.Code)})
			}
		}
	}
	return out, nil
}

// ResultRecord is a published Result (design §3): the value, its components
// and explanation, the ruleset that produced it (3.8), the duration (6.5),
// and its status.
type ResultRecord struct {
	ID             string            `json:"id"`
	EntryID        string            `json:"entry"`
	Seq            int               `json:"seq"`
	Value          string            `json:"value"`
	Components     map[string]string `json:"components"`
	Explanation    []string          `json:"explanation"`
	Ruleset        RulesetRef        `json:"ruleset"`
	DurationMillis *int64            `json:"duration_ms,omitempty"`
	Status         string            `json:"status"`
	PublishedWall  time.Time         `json:"published"`
	By             store.Actor       `json:"by"`
	Reason         string            `json:"reason,omitempty"`
	// TieValues are the ruleset's tie-break values at publication, in the
	// definition's order (design §9); rankings compare them (15.1).
	TieValues []engine.TieValue `json:"tie_values,omitempty"`
}

// Result statuses (12.2, 12.4).
const (
	ResultOfficial    = "official"
	ResultUnderReview = "under-review"
	ResultSuperseded  = "superseded"
)

// ListResults returns a routine's results, oldest first.
func ListResults(q DB, entryID string) ([]ResultRecord, error) {
	return queryAll(q, scanResult, "SELECT "+resultColumns+", explanation FROM results WHERE entry_id=? ORDER BY seq", entryID)
}

// resultColumns are a result's columns but for its explanation, which
// scanResult reads last: it is the longest by far, and a reader of many
// results that has no use for it asks for an empty text in its place.
const resultColumns = "id, entry_id, seq, value, components, ruleset_id, ruleset_version, duration_ms, status, published_wall, by_kind, by_id, reason, tie_values"

func scanResult(row scanner) (ResultRecord, error) {
	var r ResultRecord
	var comps, expl, ties string
	var dur sql.NullInt64
	var wall int64
	if err := row.Scan(&r.ID, &r.EntryID, &r.Seq, &r.Value, &comps, &r.Ruleset.ID, &r.Ruleset.Version, &dur, &r.Status, &wall, &r.By.Kind, &r.By.ID, &r.Reason, &ties, &expl); err != nil {
		return r, err
	}
	json.Unmarshal([]byte(comps), &r.Components)
	if expl != "" {
		json.Unmarshal([]byte(expl), &r.Explanation)
	}
	if ties != "" {
		json.Unmarshal([]byte(ties), &r.TieValues)
	}
	if dur.Valid {
		d := dur.Int64
		r.DurationMillis = &d
	}
	r.PublishedWall = time.Unix(0, wall).UTC()
	return r, nil
}

// eventResults reads the latest result of every routine of an event that has
// one, by entry, in one query. The explanations are left out.
func eventResults(q DB, eventID string) (map[string]ResultRecord, error) {
	list, err := queryAll(q, scanResult, "SELECT "+resultColumns+", '' FROM results WHERE entry_id IN (SELECT id "+eventEntries+") ORDER BY entry_id, seq", eventID)
	out := make(map[string]ResultRecord, len(list))
	for _, r := range list {
		out[r.EntryID] = r // oldest first, so the latest stays
	}
	return out, err
}

// resultValues reads the value of every routine's latest result, by entry, in
// one query.
func resultValues(q DB) (map[string]string, error) {
	return queryMap(q, "SELECT entry_id, value FROM results ORDER BY entry_id, seq") // oldest first, so the latest stays
}

// LatestResult returns a routine's latest result, or nil.
func LatestResult(q DB, entryID string) (*ResultRecord, error) {
	rs, err := ListResults(q, entryID)
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	return &rs[len(rs)-1], nil
}

// Publish makes the routine Published (11.5–11.7, 5.1). Without Confirm it
// is refused with the confirmation's contents: competitor, result, and the
// problems; with Confirm it carries the result the head judge confirmed and
// is refused as stale when inputs have changed it (16.7). The server fills
// Record. For a pair, Both lists the partner, published atomically with it
// (23.7).
type Publish struct {
	Entry   string `json:"entry"`
	Result  string `json:"result"`
	Confirm string `json:"confirm,omitempty"`
	// Both publishes the pair: the partner's entry and confirmed result.
	Both       *PublishPartner `json:"both,omitempty"`
	Record     *ResultRecord   `json:"record,omitempty"`
	BothRecord *ResultRecord   `json:"both_record,omitempty"`
	At         Instant         `json:"at"`
	RingID     string          `json:"ring,omitempty"`
}

// PublishPartner is the other routine of "publish both".
type PublishPartner struct {
	Entry  string `json:"entry"`
	Result string `json:"result"`
}

// Confirmation is what the publish dialog shows (11.5).
type Confirmation struct {
	Entry      string            `json:"entry"`
	Competitor string            `json:"competitor"`
	Result     string            `json:"result"`
	Components map[string]string `json:"components"`
	Problems   []Problem         `json:"problems"`
	Partner    *Confirmation     `json:"partner,omitempty"`
}

func (c *Publish) Kind() string   { return "publish" }
func (c *Publish) Target() string { return c.Entry }

// ServerNow is the server's current stamp, filled by the program that
// owns the store; a publish without an instant of its own is stamped with
// it, since the moment a result is published is the moment the server
// accepts it (14.3).
var ServerNow = func() Instant { return Instant{} }

func (c *Publish) prepare(p *prep) error {
	ic, err := headJudgeInput(p, c.Entry)
	if err != nil {
		return err
	}
	if c.At.IsZero() {
		c.At = ServerNow()
	}
	c.RingID = ic.event.RingID
	conf, rec, err := p.model.prepareOne(p, c.Entry, c.Result, c.Confirm == Confirmed)
	if err != nil {
		return err
	}
	if c.Both != nil {
		paired, err := pairedEntries(p.tx, ic.entry)
		if err != nil {
			return err
		}
		if len(paired) != 2 || (paired[0] != c.Both.Entry && paired[1] != c.Both.Entry) || c.Both.Entry == c.Entry {
			return reject(CodeWrongState, "both", "the routine is not paired with that entry")
		}
		partner, prec, err := p.model.prepareOne(p, c.Both.Entry, c.Both.Result, c.Confirm == Confirmed)
		if err != nil {
			return err
		}
		conf.Partner = partner
		c.BothRecord = prec
	}
	if c.Confirm != Confirmed {
		msg := fmt.Sprintf("%s: %s", conf.Competitor, conf.Result)
		if conf.Partner != nil {
			msg += fmt.Sprintf("; %s: %s", conf.Partner.Competitor, conf.Partner.Result)
		}
		if n := len(conf.Problems); n > 0 {
			msg += fmt.Sprintf(" — %d problem(s)", n)
		}
		return &Rejection{Code: CodeConfirmation, Field: "confirm", Message: "confirm to publish " + msg, Details: conf}
	}
	c.Record = rec
	return nil
}

// prepareOne computes one routine's result and, when confirming, checks the
// confirmed value against it and builds the record. The duration comes from
// the timer when stopped (6.5).
func (m *Model) prepareOne(p *prep, entryID, confirmed string, confirm bool) (*Confirmation, *ResultRecord, error) {
	r, err := GetRoutine(p.tx, entryID)
	if err != nil {
		return nil, nil, err
	}
	if r == nil || r.State == RoutinePublished {
		return nil, nil, reject(CodeWrongState, "entry", "the routine is already published")
	}
	calc, err := m.Calculate(p.tx, entryID)
	if err != nil {
		return nil, nil, err
	}
	comp, err := GetCompetitor(p.tx, calc.Entry.CompetitorID)
	if err != nil {
		return nil, nil, err
	}
	final := calc.Final()
	if final == "" {
		return nil, nil, reject(CodeWrongState, "entry", "there is no result yet: %s", strings.Join(noResultWhy(calc), "; "))
	}
	problems, err := PublishProblems(p.tx, calc)
	if err != nil {
		return nil, nil, err
	}
	conf := &Confirmation{Entry: entryID, Competitor: comp.Name, Result: final, Components: componentValues(calc), Problems: problems}
	if !confirm {
		return conf, nil, nil
	}
	if confirmed != final {
		return nil, nil, &Rejection{Code: CodeStale, Field: "result", Message: fmt.Sprintf("the result is now %s, not the %s that was confirmed; re-read it and publish again", final, confirmed), Details: conf}
	}
	rec := &ResultRecord{ID: p.newID(), EntryID: entryID, Seq: 1, Value: final, Components: conf.Components,
		Explanation: calc.Result.Explain(calc.Def), Ruleset: calc.Event.Ruleset, Status: ResultOfficial, By: p.req.Actor,
		TieValues: engine.TieValues(calc.Def, calc.Result)}
	if prev, err := LatestResult(p.tx, entryID); err != nil {
		return nil, nil, err
	} else if prev != nil {
		rec.Seq = prev.Seq + 1
	}
	if d, ok, _ := calc.Timer.Duration(); ok {
		ms := d.Milliseconds()
		rec.DurationMillis = &ms
	}
	return conf, rec, nil
}

func componentValues(calc *Calculation) map[string]string {
	out := map[string]string{}
	for id, c := range calc.Result.Components {
		out[id] = c.Value.String()
	}
	return out
}

func noResultWhy(calc *Calculation) []string {
	var out []string
	for _, id := range calc.Result.Missing {
		out = append(out, fmt.Sprintf("panel %s has no scores", id))
	}
	return out
}

func (c *Publish) apply(tx *sql.Tx) error {
	if c.Record == nil {
		return errors.New("publish without a record")
	}
	if err := publishRecord(tx, c.Entry, c.Record, c.At, c.RingID); err != nil {
		return err
	}
	if c.Both != nil && c.BothRecord != nil {
		return publishRecord(tx, c.Both.Entry, c.BothRecord, c.At, c.RingID)
	}
	return nil
}

func publishRecord(tx *sql.Tx, entry string, rec *ResultRecord, at Instant, ringID string) error {
	comps, _ := json.Marshal(rec.Components)
	expl, _ := json.Marshal(rec.Explanation)
	ties := ""
	if rec.TieValues != nil {
		b, _ := json.Marshal(rec.TieValues)
		ties = string(b)
	}
	var dur any
	if rec.DurationMillis != nil {
		dur = *rec.DurationMillis
	}
	if err := exec(tx, "UPDATE results SET status=? WHERE entry_id=? AND status<>?", ResultSuperseded, entry, ResultSuperseded); err != nil {
		return err
	}
	wall := at.Wall.UnixNano()
	if err := exec(tx, `INSERT INTO results(id, entry_id, seq, value, components, explanation, ruleset_id, ruleset_version, duration_ms, status, published_wall, by_kind, by_id, reason, tie_values)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, entry, rec.Seq, rec.Value, string(comps), string(expl), rec.Ruleset.ID, rec.Ruleset.Version, dur, ResultOfficial, wall, rec.By.Kind, rec.By.ID, rec.Reason, ties); err != nil {
		return err
	}
	if err := exec(tx, "UPDATE routines SET state=?, review=0 WHERE entry_id=?", RoutinePublished, entry); err != nil {
		return err
	}
	// The display's result queue (design §5.1, 14.3).
	var next int
	if err := tx.QueryRow("SELECT coalesce(max(pos), 0) + 1 FROM display_queue WHERE ring_id=?", ringID).Scan(&next); err != nil {
		return err
	}
	return exec(tx, "INSERT INTO display_queue(ring_id, pos, result_id, entry_id, published_wall) VALUES (?, ?, ?, ?, ?)", ringID, next, rec.ID, entry, wall)
}

// Reopen puts the ring's current, published routine back in Scoring with a
// reason (12.1–12.5), flagged under review until it is published again; its
// result stays shown as under review meanwhile.
type Reopen struct {
	Entry  string      `json:"entry"`
	Reason string      `json:"reason"`
	By     store.Actor `json:"by"`
}

func (c *Reopen) Kind() string   { return "reopen" }
func (c *Reopen) Target() string { return c.Entry }

func (c *Reopen) prepare(p *prep) error {
	if err := nonEmpty(c.Reason, "reason"); err != nil {
		return err
	}
	current, entry, err := IsCurrent(p.tx, c.Entry)
	if err != nil {
		return err
	}
	if entry == nil {
		return reject(CodeNotFound, "entry", "no such routine")
	}
	if !current {
		return reject(CodeWrongState, "entry", "only the ring's current routine can be reopened; make it current first (5.3)")
	}
	r, err := GetRoutine(p.tx, c.Entry)
	if err != nil {
		return err
	}
	if r.State != RoutinePublished {
		return reject(CodeWrongState, "entry", "the routine is not published")
	}
	event, err := GetEvent(p.tx, entry.EventID)
	if err != nil {
		return err
	}
	if err := requireRingSeat(p, event.RingID); err != nil {
		return err
	}
	if p.req.Actor.Kind == store.ActorSeat {
		seat, _ := GetSeat(p.tx, p.req.Actor.ID)
		if seat == nil || seat.Kind != SeatHead {
			return reject(CodeNotEntitled, "entry", "only the head judge or the organizer may reopen")
		}
	}
	c.By = p.req.Actor
	return nil
}

func (c *Reopen) apply(tx *sql.Tx) error {
	if err := exec(tx, "UPDATE routines SET state=?, review=1, attempt=attempt+1 WHERE entry_id=?", RoutineScoring, c.Entry); err != nil {
		return err
	}
	return exec(tx, "UPDATE results SET status=?, reason=? WHERE entry_id=? AND status=?", ResultUnderReview, c.Reason, c.Entry, ResultOfficial)
}
