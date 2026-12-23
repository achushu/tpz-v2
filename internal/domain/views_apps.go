package domain

import (
	"encoding/json"
	"time"

	"tpz/internal/engine"
	"tpz/internal/ruleset"
)

// What the ring applications need beyond the raw state: the declared
// elements laid out for the checklist view (9.1), the viewer's panel with
// its range and code table (7.1, 8.2), the scoring hint (7.7), the
// post-publish comparison (7.8), and the display's mode, last result and
// standings (14.3–14.5).

// ViewElement is one declared element in performance order (9.1).
type ViewElement struct {
	Index       int               `json:"index"`
	Section     int               `json:"section"`
	Combination int               `json:"combination"`
	Code        string            `json:"code"`
	Class       string            `json:"class"`
	Value       string            `json:"value"`
	Grade       string            `json:"grade,omitempty"`
	Names       map[string]string `json:"names,omitempty"`
	// Short is the element's short name where the tables give one (9.1): a
	// connection's landing, or the step limit between the techniques it
	// joins; a technique's shorter name, in the languages the table wrote.
	Short map[string]string `json:"short,omitempty"`
	// FailsWith lists, by Index, the techniques whose failure fails this
	// element in a judge's checklist (9.2, D3): for a connection, the
	// techniques immediately before and after it in its combination. It is
	// empty for a technique, for a connection with no technique beside it,
	// and throughout where the ruleset does not make connections depend on
	// techniques. A submitted checklist already carries these failures; the
	// applications show them from this on a checklist in progress.
	FailsWith []int `json:"fails_with,omitempty"`
}

// ViewRange is a score panel's range (7.1).
type ViewRange struct {
	Min       string `json:"min"`
	Max       string `json:"max"`
	Increment string `json:"increment"`
}

// ViewPanel is a panel as the applications need it.
type ViewPanel struct {
	ID    string     `json:"id"`
	Label string     `json:"label"`
	Input string     `json:"input"`
	Range *ViewRange `json:"range,omitempty"`
	// Codes names the code table a timed-marks panel uses; the table itself
	// comes from /api/ruleset.
	Codes string `json:"codes,omitempty"`
	// HeadJudge marks the panel the head judge may score on (11.11).
	HeadJudge bool `json:"head_judge,omitempty"`
}

// ViewHint is the scoring hint for the event's labels (7.7).
type ViewHint struct {
	Min string `json:"min"`
	Max string `json:"max"`
}

// Comparison is a judge's own score against the published panel result (7.8),
// for the last routine published in the ring and, when that was half of a
// pair, for its partner's.
type Comparison struct {
	Entry      string   `json:"entry"`
	Competitor string   `json:"competitor"`
	Result     string   `json:"result,omitempty"`
	Panel      string   `json:"panel"`
	Component  string   `json:"component,omitempty"`
	Own        []string `json:"own,omitempty"`
	// Diff is the judge's score less the panel's result (scoreDiff), absent
	// while the routine is under review: the score may then be a new one, which
	// that result does not count. Places is the decimal places the result is
	// shown with.
	Diff   string `json:"diff,omitempty"`
	Places int32  `json:"places,omitempty"`
	// Floor is the routine's floor position in the pair it was one of (23.4).
	Floor     string    `json:"floor,omitempty"`
	Published time.Time `json:"published"`
}

// DisplayStanding is one line of the event standings the display shows
// (14.5): the ranking of Requirement 15, with shared ranks marked.
type DisplayStanding struct {
	Rank       int            `json:"rank"`
	Tied       bool           `json:"tied,omitempty"`
	Competitor ViewCompetitor `json:"competitor"`
	Value      string         `json:"value"`
	Status     string         `json:"status,omitempty"`
}

func viewPanel(def *ruleset.Definition, p *ruleset.Panel) ViewPanel {
	vp := ViewPanel{ID: p.ID, Label: p.Label, Input: p.Input, Codes: p.Codes, HeadJudge: def.HeadJudgePanel == p.ID}
	if p.Range != nil {
		vp.Range = &ViewRange{Min: p.Range.Min.String(), Max: p.Range.Max.String(), Increment: p.Range.Increment.String()}
	}
	return vp
}

func viewPanels(def *ruleset.Definition) []ViewPanel {
	var out []ViewPanel
	for i := range def.Panels {
		out = append(out, viewPanel(def, &def.Panels[i]))
	}
	return out
}

// viewElements lays the parsed declaration out for the checklist view of the
// panel that takes the checklists, naming for each connection the techniques
// whose failure fails it where the panel has that rule (9.2, D3).
func viewElements(d *engine.Declaration, panel *ruleset.Panel) []ViewElement {
	if d == nil {
		return nil
	}
	dependent := connectionsFailWithTechniques(panel)
	out := make([]ViewElement, 0, len(d.Elements))
	for _, e := range d.Elements {
		ve := ViewElement{Index: e.Index, Section: e.Section, Combination: e.Combination, Code: string(e.Code),
			Class: e.Class, Value: e.Value.String(), Grade: e.Grade, Names: e.Names, Short: e.Short}
		if dependent {
			ve.FailsWith = d.FailsWith(e.Index)
		}
		out = append(out, ve)
	}
	return out
}

// checklistPanel returns the definition's panel that takes checklists, nil
// when it has none. The declared content is one sheet, so a definition has
// one such panel; were there more, the first that makes connections depend
// on techniques is the one whose rule the sheet is shown with.
func checklistPanel(def *ruleset.Definition) *ruleset.Panel {
	var first *ruleset.Panel
	for i := range def.Panels {
		p := &def.Panels[i]
		if p.Input != ruleset.InputChecklist {
			continue
		}
		if connectionsFailWithTechniques(p) {
			return p
		}
		if first == nil {
			first = p
		}
	}
	return first
}

// hintFor finds the scoring hint for a panel and the event's labels (7.7).
func hintFor(def *ruleset.Definition, panel string, labels map[string]string) *ViewHint {
	for _, h := range def.Presentation.Hints {
		if h.Panel != "" && h.Panel != panel {
			continue
		}
		value, ok := labels[h.Category]
		if !ok {
			continue
		}
		for _, l := range h.Labels {
			if l == value {
				return &ViewHint{Min: h.Range.Min.String(), Max: h.Range.Max.String()}
			}
		}
	}
	return nil
}

// lastRingResultQuery starts from the ring's entries (see ringEntries) and
// reaches their results by the index on the entry: a join would read every
// result of the competition, for each judge's and each display's view (22.3).
// With the result it finds comes the pair its routine was last one of, so that
// a ring is asked nothing more to learn that there was none. The pairs are
// looked through for that one routine: a competition has some hundreds.
const lastRingResultQuery = `SELECT l.entry_id, coalesce(p.id, ''), coalesce(p.entry_a, ''), coalesce(p.entry_b, ''),
		coalesce(p.position_a, ''), coalesce(p.position_b, ''), coalesce(p.active, 0)
	FROM (SELECT entry_id FROM results WHERE entry_id IN (SELECT id ` + ringEntries + `) ORDER BY published_wall DESC, seq DESC LIMIT 1) l
	LEFT JOIN pairs p ON p.rowid = (SELECT max(rowid) FROM pairs WHERE entry_a=l.entry_id OR entry_b=l.entry_id)`

// lastRingResult finds the entry of the result most recently published in
// a ring, "" when none.
func lastRingResult(q DB, ringID string) (entryID string, err error) {
	entryID, _, err = lastRingPair(q, ringID)
	return entryID, err
}

// lastRingPair is lastRingResult with the pair the routine was last one of,
// nil when it never was.
func lastRingPair(q DB, ringID string) (entryID string, pair *Pair, err error) {
	rows, err := q.Query(lastRingResultQuery, ringID)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return "", nil, rows.Err()
	}
	p := Pair{RingID: ringID}
	if err := rows.Scan(&entryID, &p.ID, &p.EntryA, &p.EntryB, &p.PositionA, &p.PositionB, &p.Active); err != nil {
		return "", nil, err
	}
	if p.ID == "" {
		return entryID, nil, nil
	}
	return entryID, &p, nil
}

// lastPublished is the ring's last published routine as it was read, for
// the comparison each judge seat is shown (7.8).
type lastPublished struct {
	entry      string
	rec        *ResultRecord
	competitor string
	def        *ruleset.Definition
	layout     *Layout
	// sees is what the ruleset's after-publish presentation lets a judge
	// see; inputs are the routine's, every position's, read when a judge
	// sees the judge's own.
	sees   map[string]bool
	inputs *RoutineInputs
	// floor is the routine's floor position when it was half of a pair, and
	// partner the pair's other routine once that is published too (23.5).
	floor   string
	partner *lastPublished
}

// readLastPublished reads the ring's last published routine, nil when there
// is none to compare with, and its partner's with it when the two were a pair
// and the partner's result is official. A pair that was unpaired is no pair
// here (23.8): its two routines were published apart, and are shown apart.
func (m *Model) readLastPublished(q DB, ringID string) (*lastPublished, error) {
	entryID, pair, err := lastRingPair(q, ringID)
	if err != nil || entryID == "" {
		return nil, err
	}
	last, err := m.readPublished(q, ringID, entryID)
	if err != nil || last == nil || pair == nil {
		return last, err
	}
	partner, err := m.readPublished(q, ringID, pair.Partner(entryID))
	if err != nil {
		return nil, err
	}
	official := partner != nil && partner.rec.Status == ResultOfficial
	// Published with one confirmation, the two have one instant (23.7).
	together := pair.Active || official && partner.rec.PublishedWall.Equal(last.rec.PublishedWall)
	if !together {
		unpaired, err := m.wasUnpaired(q, pair)
		if err != nil || unpaired {
			return last, err
		}
	}
	last.floor = pair.Position(entryID)
	if official {
		partner.floor = pair.Position(partner.entry)
		last.partner = partner
	}
	return last, nil
}

// wasUnpaired says whether a pair that is over was ended by unpairing (23.8)
// and not by the ring moving on. The pair's row does not say, and a column for
// it would change the store's format for the sake of one card, so the log is
// asked, from its end back to the command that ended the pair. What it says
// never changes, and is kept: a ring's views are read after every command.
func (m *Model) wasUnpaired(q DB, pair *Pair) (bool, error) {
	if known, ok := m.unpaired.Load(pair.ID); ok {
		return known.(bool), nil
	}
	rows, err := q.Query(`SELECT kind FROM log WHERE target=?1 AND (
			kind='pair.unpair' AND json_extract(CAST(payload AS TEXT), '$.pair')=?2
			OR kind IN ('ring.next', 'ring.previous', 'ring.goto') AND json_extract(CAST(payload AS TEXT), '$.move.ended_pair')=?2)
		ORDER BY seq DESC LIMIT 1`, pair.RingID, pair.ID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	kind := ""
	if rows.Next() {
		if err := rows.Scan(&kind); err != nil {
			return false, err
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	m.unpaired.Store(pair.ID, kind == "pair.unpair")
	return kind == "pair.unpair", nil
}

// readPublished reads a published routine of the ring, nil when it has no
// result or is in another ring by now.
func (m *Model) readPublished(q DB, ringID, entryID string) (*lastPublished, error) {
	rec, err := LatestResult(q, entryID)
	if err != nil || rec == nil {
		return nil, err
	}
	entry, err := GetEntry(q, entryID)
	if err != nil || entry == nil {
		return nil, err
	}
	event, err := GetEvent(q, entry.EventID)
	if err != nil || event == nil || event.RingID != ringID {
		return nil, err
	}
	def, _ := m.rulesets.Get(q, event.Ruleset)
	layout, err := LayoutFor(q, m.rulesets, ringID, event.Ruleset)
	if err != nil || def == nil {
		return nil, err
	}
	l := &lastPublished{entry: entryID, rec: rec, def: def, layout: layout, sees: judgesSee(def)}
	if comp, _ := GetCompetitor(q, entry.CompetitorID); comp != nil {
		l.competitor = comp.Name
	}
	if l.sees[seesOwnInput] {
		if l.inputs, err = GetInputs(q, entryID); err != nil {
			return nil, err
		}
	}
	return l, nil
}

// comparison is a judge seat's post-publish comparison (7.8), as the
// ruleset's after-publish presentation allows: nil with nothing published, for
// a seat that stood by, and for one whose panel under that routine's event gave
// no scores, whatever the seat judges now.
func (l *lastPublished) comparison(seat *Seat) *Comparison {
	if l == nil {
		return nil
	}
	a := l.layout.Assignments[seat.Number]
	if a.Standby() {
		return nil
	}
	p := l.def.Panel(a.Panel)
	if p == nil || p.Input != ruleset.InputScore {
		return nil
	}
	cmp := &Comparison{Entry: l.entry, Panel: a.Panel, Published: l.rec.PublishedWall, Competitor: l.competitor, Floor: l.floor}
	if l.sees[seesFinal] {
		cmp.Result = l.rec.Value
	}
	if l.sees[seesPanelComponent] {
		cmp.Component = l.rec.Components[a.Panel]
	}
	if l.sees[seesOwnInput] {
		for _, s := range ownInputs(l.inputs, a).Scores {
			cmp.Own = append(cmp.Own, s.Value)
		}
	}
	if cmp.Component != "" {
		cmp.Places = resultPlaces(p)
		if len(cmp.Own) == 1 && l.rec.Status == ResultOfficial {
			cmp.Diff = scoreDiff(p, cmp.Own[0], cmp.Component)
		}
	}
	return cmp
}

// displayStandings lists an event's standings for the display (14.5): the
// ranking of 15.1 with shared ranks marked tied. Nil standings give none.
func displayStandings(es *EventStandings) []DisplayStanding {
	if es == nil {
		return nil
	}
	out := make([]DisplayStanding, 0, len(es.Ranked))
	for _, s := range es.Ranked {
		out = append(out, DisplayStanding{Rank: s.Rank, Tied: s.Tied, Competitor: s.Competitor, Value: s.Value, Status: s.Status})
	}
	return out
}

var _ = json.Marshal
