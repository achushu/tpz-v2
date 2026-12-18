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
	// Short is a connection's short name: its landing, or the step limit
	// between the techniques it joins (9.1).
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

// Comparison is a judge's own input against the published panel result
// (7.8), for the last routine published in the ring.
type Comparison struct {
	Entry      string    `json:"entry"`
	Competitor string    `json:"competitor"`
	Result     string    `json:"result,omitempty"`
	Panel      string    `json:"panel"`
	Component  string    `json:"component,omitempty"`
	Own        []string  `json:"own,omitempty"`
	Published  time.Time `json:"published"`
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
const lastRingResultQuery = "SELECT entry_id FROM results WHERE entry_id IN (SELECT id " + ringEntries + ") ORDER BY published_wall DESC, seq DESC LIMIT 1"

// lastRingResult finds the entry of the result most recently published in
// a ring, "" when none.
func lastRingResult(q DB, ringID string) (entryID string, err error) {
	rows, err := q.Query(lastRingResultQuery, ringID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if rows.Next() {
		err = rows.Scan(&entryID)
	}
	return entryID, err
}

// lastPublished is the ring's last published routine as it was read, for
// the comparison each judge seat is shown (7.8).
type lastPublished struct {
	entry      string
	rec        *ResultRecord
	competitor string
	layout     *Layout
	// sees is what the ruleset's after-publish presentation lets a judge
	// see; inputs are the routine's, every position's, read when a judge
	// sees the judge's own.
	sees   map[string]bool
	inputs *RoutineInputs
}

// readLastPublished reads the ring's last published routine, nil when there
// is none to compare with.
func (m *Model) readLastPublished(q DB, ringID string) (*lastPublished, error) {
	entryID, err := lastRingResult(q, ringID)
	if err != nil || entryID == "" {
		return nil, err
	}
	rec, err := LatestResult(q, entryID)
	if err != nil || rec == nil {
		return nil, err
	}
	entry, err := GetEntry(q, entryID)
	if err != nil || entry == nil {
		return nil, err
	}
	event, err := GetEvent(q, entry.EventID)
	if err != nil || event == nil {
		return nil, err
	}
	def, _ := m.rulesets.Get(q, event.Ruleset)
	layout, err := LayoutFor(q, m.rulesets, ringID, event.Ruleset)
	if err != nil || def == nil {
		return nil, err
	}
	l := &lastPublished{entry: entryID, rec: rec, layout: layout, sees: map[string]bool{}}
	if comp, _ := GetCompetitor(q, entry.CompetitorID); comp != nil {
		l.competitor = comp.Name
	}
	if def.Presentation.AfterPublish != nil {
		for _, s := range def.Presentation.AfterPublish.JudgesSee {
			l.sees[s] = true
		}
	} else {
		l.sees["own-input"], l.sees["panel-component"] = true, true
	}
	if l.sees["own-input"] {
		if l.inputs, err = GetInputs(q, entryID); err != nil {
			return nil, err
		}
	}
	return l, nil
}

// comparison is a judge seat's post-publish comparison (7.8), as the
// ruleset's after-publish presentation allows: nil with nothing published
// and for a seat that stood by.
func (l *lastPublished) comparison(seat *Seat) *Comparison {
	if l == nil {
		return nil
	}
	a := l.layout.Assignments[seat.Number]
	if a.Standby() {
		return nil
	}
	cmp := &Comparison{Entry: l.entry, Panel: a.Panel, Published: l.rec.PublishedWall, Competitor: l.competitor}
	if l.sees["final"] {
		cmp.Result = l.rec.Value
	}
	if l.sees["panel-component"] {
		cmp.Component = l.rec.Components[a.Panel]
	}
	if l.sees["own-input"] {
		own := ownInputs(l.inputs, a)
		for _, s := range own.Scores {
			cmp.Own = append(cmp.Own, s.Value)
		}
		for _, mk := range own.Marks {
			if mk.Code != "" {
				cmp.Own = append(cmp.Own, mk.Code)
			}
		}
		for _, c := range own.Checklists {
			n := 0
			for _, o := range c.Outcomes {
				if o == engine.Failed {
					n++
				}
			}
			cmp.Own = append(cmp.Own, itoa(len(c.Outcomes)-n)+" confirmed, "+itoa(n)+" failed")
		}
	}
	return cmp
}

// displayResult renders a result record for the display.
func displayResult(q DB, rec *ResultRecord) DisplayResult {
	dr := DisplayResult{QueuedResult: QueuedResult{ResultID: rec.ID, EntryID: rec.EntryID, Published: rec.PublishedWall},
		Ruleset: rec.Ruleset, Value: rec.Value, Components: rec.Components, Status: rec.Status}
	if entry, _ := GetEntry(q, rec.EntryID); entry != nil {
		if comp, _ := GetCompetitor(q, entry.CompetitorID); comp != nil {
			dr.Competitor = viewCompetitor(comp)
		}
		if ev, _ := GetEvent(q, entry.EventID); ev != nil {
			dr.Event = ev.Name
		}
	}
	return dr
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
