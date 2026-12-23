package domain

import (
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"tpz/internal/ruleset"
)

// What a score judge sees of the event's published routines beside the pad
// (7.12): the judge's own score, the panel's result and the difference.
//
// It is a view of its own and not a part of the ring view, which goes to every
// judge at each start of a timer: an event of sixty entries would add
// kilobytes to all of them. This one changes when a result is published or
// reopened and when the ring comes to another event (JudgedShows).

// JudgedView is a judge's earlier results in the events on the floor: one
// event, or for a pair of two events both (23.1), in the order of the current
// routines. An event with none, and one whose panel gives no scores or whose
// ruleset keeps the judge's own input from the judge, is left out.
type JudgedView struct {
	Events []JudgedEvent `json:"events"`
}

// JudgedEvent is an event's published routines, oldest first.
type JudgedEvent struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Results []JudgedResult `json:"results"`
}

// JudgedResult is one published routine as a judge judged it. Own is the score
// of the judge's panel position, "" where the position gave none; Result the
// panel's, "" where the ruleset does not show it; Diff the first less the
// second (scoreDiff), "" without both.
type JudgedResult struct {
	Entry      string    `json:"entry"`
	Competitor string    `json:"competitor"`
	Own        string    `json:"own,omitempty"`
	Result     string    `json:"result,omitempty"`
	Diff       string    `json:"diff,omitempty"`
	Published  time.Time `json:"published"`
}

// JudgedShows says whether a command of a kind can change what a judge's
// earlier results show. It is false for a routine's inputs, its timing and its
// adjustments, which are nearly every command of a day: all of them are refused
// for a published routine, and only published ones are shown. Every other kind
// is shown, and so is a kind that is added later (see DisplayShows).
func JudgedShows(kind string) bool {
	if kind == "score.submit" || kind == "marks.done" {
		return false
	}
	for _, family := range []string{"mark.", "checklist.", "timer.", "adjustment.", "panel."} {
		if strings.HasPrefix(kind, family) {
			return false
		}
	}
	return true
}

// JudgedState is what the judged views of a ring's seats are made from, as
// RingState is for the ring views: read once, and nothing of it changes
// afterwards. It holds every position's scores, and View keeps a judge to the
// judge's own.
type JudgedState struct {
	events []judgedEvent
}

type judgedEvent struct {
	event  Event
	def    *ruleset.Definition
	layout *Layout
	sees   map[string]bool
	// results are the official ones, oldest first, with the names of their
	// competitors; scores what each position gave, by entry, panel and position.
	results []judgedResult
	scores  map[string]string
}

type judgedResult struct {
	rec        ResultRecord
	competitor string
}

func judgedKey(entry, panel, position string) string {
	return entry + "\x00" + panel + "\x00" + position
}

// BuildJudgedView builds the judged view of a judge's seat: ReadJudged, then
// View. Whoever builds it for more than one seat of a ring reads once.
func (m *Model) BuildJudgedView(q DB, ringID string, seat *Seat) (*JudgedView, error) {
	s, err := m.ReadJudged(q, ringID)
	if err != nil {
		return nil, err
	}
	return s.View(seat), nil
}

// ReadJudged reads what the judged views of a ring are made from. What it
// needs of an event's entries it asks for once for the event.
func (m *Model) ReadJudged(q DB, ringID string) (*JudgedState, error) {
	s := &JudgedState{}
	current, err := CurrentEntries(q, ringID)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, id := range current {
		entry, err := GetEntry(q, id)
		if err != nil {
			return nil, err
		}
		if entry == nil || seen[entry.EventID] {
			continue
		}
		seen[entry.EventID] = true
		je, err := m.readJudgedEvent(q, ringID, entry.EventID)
		if err != nil {
			return nil, err
		}
		if je != nil {
			s.events = append(s.events, *je)
		}
	}
	return s, nil
}

// readJudgedEvent reads one event's, nil when no judge is shown anything of it.
func (m *Model) readJudgedEvent(q DB, ringID, eventID string) (*judgedEvent, error) {
	ev, err := GetEvent(q, eventID)
	if err != nil || ev == nil {
		return nil, err
	}
	def, _ := m.rulesets.Get(q, ev.Ruleset)
	if def == nil {
		return nil, nil // a ruleset that does not load costs its own events' results only
	}
	je := &judgedEvent{event: *ev, def: def, sees: judgesSee(def), scores: map[string]string{}}
	if !je.sees[seesOwnInput] {
		return nil, nil
	}
	if je.layout, err = LayoutFor(q, m.rulesets, ringID, ev.Ruleset); err != nil {
		return nil, err
	}
	results, err := eventResults(q, eventID)
	if err != nil {
		return nil, err
	}
	entries, err := ListEntries(q, eventID)
	if err != nil {
		return nil, err
	}
	competitors, err := eventCompetitors(q, eventID)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		// A result under review is left out until it is published again: the
		// panel's result and the judge's score might no longer belong together.
		if rec, ok := results[e.ID]; ok && rec.Status == ResultOfficial {
			je.results = append(je.results, judgedResult{rec: rec, competitor: competitors[e.CompetitorID].Name})
		}
	}
	// A pair published together has one instant, and keeps the running order.
	slices.SortStableFunc(je.results, func(a, b judgedResult) int { return a.rec.PublishedWall.Compare(b.rec.PublishedWall) })
	scores, err := currentScores(q, ofEvent, eventID)
	if err != nil {
		return nil, err
	}
	for _, sc := range scores {
		je.scores[judgedKey(sc.EntryID, sc.Panel, sc.Position)] = sc.Value
	}
	return je, nil
}

// View is what a judge's seat is shown. The own score is that of the seat's
// panel position, as in the comparison after a publish (7.8), so that whoever
// takes the seat over sees the seat's scores. It reads nothing.
func (s *JudgedState) View(seat *Seat) *JudgedView {
	view := &JudgedView{Events: []JudgedEvent{}}
	for _, je := range s.events {
		a := je.layout.Assignments[seat.Number]
		if a.Standby() || len(je.results) == 0 {
			continue
		}
		p := je.def.Panel(a.Panel)
		if p == nil || p.Input != ruleset.InputScore {
			continue
		}
		ev := JudgedEvent{ID: je.event.ID, Name: je.event.Name, Results: make([]JudgedResult, 0, len(je.results))}
		for _, r := range je.results {
			jr := JudgedResult{Entry: r.rec.EntryID, Competitor: r.competitor, Published: r.rec.PublishedWall}
			own := je.scores[judgedKey(r.rec.EntryID, a.Panel, itoa(a.Position))]
			jr.Own = atPlaces(own, incrementPlaces(p))
			if component := r.rec.Components[a.Panel]; je.sees[seesPanelComponent] && component != "" {
				jr.Result, jr.Diff = atPlaces(component, resultPlaces(p)), scoreDiff(p, own, component)
			}
			ev.Results = append(ev.Results, jr)
		}
		view.Events = append(view.Events, ev)
	}
	return view
}

// What a ruleset's after-publish presentation may let a judge see (7.8).
const (
	seesOwnInput       = "own-input"
	seesPanelComponent = "panel-component"
	seesFinal          = "final"
)

// judgesSee is what judges see of a published result: what the ruleset says,
// or without a word of it the judge's own input and the panel's result.
func judgesSee(def *ruleset.Definition) map[string]bool {
	if def.Presentation.AfterPublish == nil {
		return map[string]bool{seesOwnInput: true, seesPanelComponent: true}
	}
	sees := map[string]bool{}
	for _, s := range def.Presentation.AfterPublish.JudgesSee {
		sees[s] = true
	}
	return sees
}

// incrementPlaces is how many decimal places a score on the panel has: those
// of its increment (7.1).
func incrementPlaces(p *ruleset.Panel) int32 {
	if p.Range != nil && p.Range.Increment.Exponent() < 0 {
		return -p.Range.Increment.Exponent()
	}
	return 0
}

// resultPlaces is how many decimal places the panel's result has: those it is
// rounded to, and never fewer than its scores have, so that a score and a
// result are compared with nothing rounded away.
func resultPlaces(p *ruleset.Panel) int32 {
	places := incrementPlaces(p)
	for _, a := range p.Aggregation {
		if a.Rounding != nil {
			places = max(places, int32(a.Rounding.Places))
		}
	}
	return places
}

// atPlaces writes a score or a panel's result with the places given, and what
// is no number as it is.
func atPlaces(value string, places int32) string {
	d, err := decimal.NewFromString(value)
	if err != nil {
		return value
	}
	return d.StringFixed(places)
}

// scoreDiff is how far a judge's score is from the panel's result, at the
// result's places and with its sign: "+0.083" where the judge was above it,
// "-0.017" below, "0.000" at it. "" without both.
func scoreDiff(p *ruleset.Panel, own, result string) string {
	a, err := decimal.NewFromString(own)
	if err != nil {
		return ""
	}
	b, err := decimal.NewFromString(result)
	if err != nil {
		return ""
	}
	sign := ""
	if a.GreaterThan(b) {
		sign = "+"
	}
	return sign + a.Sub(b).StringFixed(resultPlaces(p))
}
