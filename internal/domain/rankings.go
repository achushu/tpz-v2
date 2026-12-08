package domain

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"tpz/internal/engine"
	"tpz/internal/ruleset"
	"tpz/internal/store"
)

// Rankings (Requirement 15, design §9). Standings for an event are a view
// over current Results: sort by value, then by each tie-break value in the
// ruleset's order, then apply any manual tie resolution. Entries equal on
// everything share a rank and are marked tied; the next rank skips (15.2).
// Withdrawn entries are omitted; entries without a Result are listed
// unranked (15.3). A routine under review ranks by its previous official
// Result and is marked (12.2). Tie-break values were computed at
// publication and stored with each Result, so nothing is recalculated here.

// Standing is one ranked line of an event's standings.
type Standing struct {
	Rank int `json:"rank"`
	// Tied marks a shared rank that no resolution has ordered (15.2);
	// Manual marks a rank an organizer's resolution decided.
	Tied       bool              `json:"tied,omitempty"`
	Manual     bool              `json:"manual,omitempty"`
	Entry      string            `json:"entry"`
	Competitor ViewCompetitor    `json:"competitor"`
	Value      string            `json:"value"`
	Components map[string]string `json:"components,omitempty"`
	// Status is official or under-review (12.2).
	Status string `json:"status"`
	// DecidedBy names the tie-break that placed this entry behind the one
	// above it when their values were equal; "" when the value decided.
	DecidedBy string `json:"decided_by,omitempty"`
	// TieValues renders each tie-break value in the ruleset's order.
	TieValues []string `json:"tie_values,omitempty"`
	// OnBehalf marks a routine with a score entered on a position's behalf
	// (11.9).
	OnBehalf  bool       `json:"on_behalf,omitempty"`
	Published time.Time  `json:"published"`
	Duration  *int64     `json:"duration_ms,omitempty"`
	Ruleset   RulesetRef `json:"ruleset"`
	Result    string     `json:"result_id,omitempty"`
	Seq       int        `json:"seq,omitempty"`
}

// Unranked is an active entry without a published result (15.3).
type Unranked struct {
	Entry      string         `json:"entry"`
	Competitor ViewCompetitor `json:"competitor"`
	State      string         `json:"state"`
}

// TieResolution is an organizer's manual ordering of entries that remain
// tied after every tie-break (15.2, 24.4). Scope is "event:<id>" with entry
// ids, or "all-around:<group>" with competitor ids. Applied says whether the
// standings used it: a resolution whose members are no longer exactly a
// tied group is kept but has no effect.
type TieResolution struct {
	ID      string      `json:"id"`
	Scope   string      `json:"scope"`
	Entries []string    `json:"entries"`
	Reason  string      `json:"reason"`
	By      store.Actor `json:"by"`
	Applied bool        `json:"applied"`
}

// Event statuses in the results and the public feed (25.2).
const (
	EventUpcoming   = "upcoming"
	EventInProgress = "in-progress"
	EventComplete   = "complete"
)

// EventStandings is an event's ranking.
type EventStandings struct {
	Event    ViewEvent         `json:"event"`
	Key      string            `json:"key"`
	Ring     string            `json:"ring"`
	RingName string            `json:"ring_name"`
	Labels   map[string]string `json:"labels,omitempty"`
	Status   string            `json:"status"`
	// TieBreaks labels the ruleset's tie-breaks in order (15.1).
	TieBreaks   []string        `json:"tie_breaks,omitempty"`
	Ranked      []Standing      `json:"ranked"`
	Unranked    []Unranked      `json:"unranked"`
	Resolutions []TieResolution `json:"resolutions,omitempty"`
	// Pending marks an event that has a tie awaiting a resolution.
	Pending bool `json:"pending_tie,omitempty"`
}

// ScopeEvent and ScopeAllAround prefix tie resolution scopes.
const (
	ScopeEvent     = "event:"
	ScopeAllAround = "all-around:"
)

// tieBreakLabel describes a tie-break for the standings (15.1).
func tieBreakLabel(def *ruleset.Definition, tb ruleset.TieBreak) string {
	arrow := "higher wins"
	if tb.Direction == "lower" {
		arrow = "lower wins"
	}
	panel := tb.Panel
	if p := def.Panel(tb.Panel); p != nil && p.Label != "" {
		panel = p.Label
	}
	switch tb.Value {
	case ruleset.TieResult:
		return "final score (" + arrow + ")"
	case ruleset.TieComponent:
		return panel + " (" + arrow + ")"
	case ruleset.TieGradeProfile:
		return "grade profile (" + arrow + ")"
	case ruleset.TieLowestDiscarded:
		return "lowest discarded " + panel + " score (" + arrow + ")"
	case ruleset.TieSpread:
		return "spread of " + panel + " scores (" + arrow + ")"
	}
	return tb.Value + " (" + arrow + ")"
}

func renderTieValues(def *ruleset.Definition, tv []engine.TieValue) []string {
	if def == nil {
		return nil
	}
	out := make([]string, len(def.TieBreaks))
	for i, tb := range def.TieBreaks {
		if i >= len(tv) {
			break
		}
		if tb.Value == ruleset.TieGradeProfile {
			out[i] = strings.Join(tv[i].Grades, " ")
			if out[i] == "" {
				out[i] = "none"
			}
			continue
		}
		out[i] = tv[i].Value
	}
	return out
}

// compareStandings orders two lines: by the stored tie-break values when
// the definition is known and both carry them, else by value alone.
func compareStandings(def *ruleset.Definition, a, b *rankLine) engine.Comparison {
	if def != nil && len(a.tv) > 0 && len(b.tv) > 0 {
		return engine.CompareTieValues(def, a.tv, b.tv)
	}
	c := b.v.Cmp(a.v)
	if c == 0 {
		return engine.Comparison{DecidedBy: -1}
	}
	return engine.Comparison{Order: c, DecidedBy: 0}
}

type rankLine struct {
	Standing
	v  decimal.Decimal
	tv []engine.TieValue
}

// ListTieResolutions lists a scope's resolutions, oldest first, removed
// ones left out.
func ListTieResolutions(q DB, scope string) ([]TieResolution, error) {
	rows, err := q.Query("SELECT id, scope, entries, reason, by_kind, by_id FROM tie_resolutions WHERE scope=? AND removed=0 ORDER BY rowid", scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TieResolution
	for rows.Next() {
		var r TieResolution
		var entries string
		if err := rows.Scan(&r.ID, &r.Scope, &entries, &r.Reason, &r.By.Kind, &r.By.ID); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(entries), &r.Entries)
		out = append(out, r)
	}
	return out, rows.Err()
}

func members(ids []string) string {
	s := append([]string{}, ids...)
	sort.Strings(s)
	return strings.Join(s, "\n")
}

// resolveTies turns sorted lines with equal keys into ranks: a tied group
// takes a resolution that names exactly its members (ranks consecutive,
// marked manual), else shares the rank and is marked tied (15.2). The
// resolutions used are marked applied. Positions are 1-based.
func resolveTies(n int, equal func(i, j int) bool, resolutions []TieResolution, idOf func(i int) string,
	set func(i, rank int, tied, manual bool), reorder func(group []int, order []string)) bool {
	pending := false
	for i := 0; i < n; {
		j := i + 1
		for j < n && equal(j, j-1) {
			j++
		}
		group := make([]int, 0, j-i)
		for k := i; k < j; k++ {
			group = append(group, k)
		}
		if len(group) == 1 {
			set(i, i+1, false, false)
			i = j
			continue
		}
		ids := make([]string, len(group))
		for k, g := range group {
			ids[k] = idOf(g)
		}
		want := members(ids)
		var res *TieResolution
		for k := range resolutions {
			if members(resolutions[k].Entries) == want {
				res = &resolutions[k]
			}
		}
		if res != nil {
			res.Applied = true
			reorder(group, res.Entries)
			for k := range group {
				set(i+k, i+k+1, false, true)
			}
		} else {
			pending = true
			for k := range group {
				set(i+k, i+1, true, false)
			}
		}
		i = j
	}
	return pending
}

// EventStandings ranks an event (15.1–15.3). current lists the entries on
// the floor in the event's ring, for the event's status (25.2).
func (m *Model) EventStandings(q DB, ev *Event, current []string) (*EventStandings, error) {
	es := &EventStandings{Event: ViewEvent{ID: ev.ID, Name: ev.Name, Ruleset: ev.Ruleset, Style: ev.Style}, Key: ev.Key, Ring: ev.RingID, Labels: ev.Labels}
	if r, _ := GetRing(q, ev.RingID); r != nil {
		es.RingName = r.Name
	}
	def, _ := m.rulesets.Get(q, ev.Ruleset)
	if def != nil {
		for _, tb := range def.TieBreaks {
			es.TieBreaks = append(es.TieBreaks, tieBreakLabel(def, tb))
		}
	}
	entries, err := ListEntries(q, ev.ID)
	if err != nil {
		return nil, err
	}
	var lines []*rankLine
	onFloor := false
	for _, e := range entries {
		if e.Status != StatusActive {
			continue
		}
		if contains(current, e.ID) {
			onFloor = true
		}
		comp, _ := GetCompetitor(q, e.CompetitorID)
		vc := ViewCompetitor{ID: e.CompetitorID}
		if comp != nil {
			vc = ViewCompetitor{ID: comp.ID, Name: comp.Name, Bib: comp.Bib, Team: comp.Team}
		}
		rec, err := LatestResult(q, e.ID)
		if err != nil {
			return nil, err
		}
		if rec == nil {
			es.Unranked = append(es.Unranked, Unranked{Entry: e.ID, Competitor: vc, State: RoutineScoring})
			continue
		}
		v, err := decimal.NewFromString(rec.Value)
		if err != nil {
			continue
		}
		l := &rankLine{v: v, tv: rec.TieValues}
		l.Standing = Standing{Entry: e.ID, Competitor: vc, Value: rec.Value, Components: rec.Components, Status: rec.Status,
			TieValues: renderTieValues(def, rec.TieValues), Published: rec.PublishedWall, Duration: rec.DurationMillis, Ruleset: rec.Ruleset,
			Result: rec.ID, Seq: rec.Seq}
		if scores, _ := CurrentScores(q, e.ID); scores != nil {
			for _, s := range scores {
				if s.OnBehalf != "" {
					l.OnBehalf = true
				}
			}
		}
		lines = append(lines, l)
	}
	sort.SliceStable(lines, func(i, j int) bool { return compareStandings(def, lines[i], lines[j]).Order < 0 })
	for i := 1; i < len(lines); i++ {
		if c := compareStandings(def, lines[i-1], lines[i]); c.DecidedBy > 0 && def != nil {
			lines[i].DecidedBy = tieBreakLabel(def, def.TieBreaks[c.DecidedBy])
		}
	}
	es.Resolutions, err = ListTieResolutions(q, ScopeEvent+ev.ID)
	if err != nil {
		return nil, err
	}
	es.Pending = resolveTies(len(lines),
		func(i, j int) bool { return compareStandings(def, lines[i], lines[j]).Order == 0 },
		es.Resolutions,
		func(i int) string { return lines[i].Entry },
		func(i, rank int, tied, manual bool) {
			lines[i].Rank, lines[i].Tied, lines[i].Manual = rank, tied, manual
		},
		func(group []int, order []string) {
			byID := map[string]*rankLine{}
			for _, g := range group {
				byID[lines[g].Entry] = lines[g]
			}
			for k, id := range order {
				lines[group[k]] = byID[id]
			}
		})
	es.Ranked = make([]Standing, 0, len(lines))
	for _, l := range lines {
		es.Ranked = append(es.Ranked, l.Standing)
	}
	switch {
	case len(es.Ranked) > 0 && len(es.Unranked) == 0 && !onFloor:
		es.Status = EventComplete
	case len(es.Ranked) > 0 || onFloor:
		es.Status = EventInProgress
	default:
		es.Status = EventUpcoming
	}
	return es, nil
}

// ---- manual tie resolution (15.2, 24.4) ----

func init() {
	register("tie.resolve", func() Command { return &TieResolve{} })
	register("tie.resolve.remove", func() Command { return &TieResolveRemove{} })
}

// TieResolve records the organizer's ordering of a tied group with a
// reason. Scope is "event:<event id>" with the tied entries, or
// "all-around:<group key>" with the tied competitors. An earlier resolution
// of the same members in the same scope is replaced.
type TieResolve struct {
	ID      string      `json:"id"`
	Scope   string      `json:"scope"`
	Entries []string    `json:"entries"`
	Reason  string      `json:"reason"`
	By      store.Actor `json:"by"`
}

func (c *TieResolve) Kind() string   { return "tie.resolve" }
func (c *TieResolve) Target() string { return c.Scope }

func (c *TieResolve) prepare(p *prep) error {
	if err := nonEmpty(c.Reason, "reason"); err != nil {
		return err
	}
	if len(c.Entries) < 2 {
		return reject(CodeInvalid, "entries", "a tie resolution orders at least two entries")
	}
	seen := map[string]bool{}
	for _, id := range c.Entries {
		if seen[id] {
			return reject(CodeInvalid, "entries", "an entry is listed twice")
		}
		seen[id] = true
	}
	switch {
	case strings.HasPrefix(c.Scope, ScopeEvent):
		eventID := strings.TrimPrefix(c.Scope, ScopeEvent)
		ev, err := GetEvent(p.tx, eventID)
		if err != nil {
			return err
		}
		if ev == nil {
			return reject(CodeNotFound, "scope", "no such event")
		}
		for _, id := range c.Entries {
			e, err := GetEntry(p.tx, id)
			if err != nil {
				return err
			}
			if e == nil || e.EventID != eventID {
				return reject(CodeInvalid, "entries", "every entry must belong to the event")
			}
		}
	case strings.HasPrefix(c.Scope, ScopeAllAround):
		for _, id := range c.Entries {
			comp, err := GetCompetitor(p.tx, id)
			if err != nil {
				return err
			}
			if comp == nil {
				return reject(CodeNotFound, "entries", "no such competitor")
			}
		}
	default:
		return reject(CodeInvalid, "scope", "the scope is event:<id> or all-around:<group>")
	}
	c.ID = p.newID()
	c.By = p.req.Actor
	return nil
}

func (c *TieResolve) apply(tx *sql.Tx) error {
	entries, _ := json.Marshal(c.Entries)
	m := members(c.Entries)
	if err := exec(tx, "UPDATE tie_resolutions SET removed=1 WHERE scope=? AND members=? AND removed=0", c.Scope, m); err != nil {
		return err
	}
	return exec(tx, "INSERT INTO tie_resolutions(id, scope, members, entries, reason, by_kind, by_id) VALUES (?, ?, ?, ?, ?, ?, ?)",
		c.ID, c.Scope, m, string(entries), c.Reason, c.By.Kind, c.By.ID)
}

// TieResolveRemove withdraws a resolution; the entries share a rank again.
type TieResolveRemove struct {
	Scope string `json:"scope"`
	ID    string `json:"id"`
}

func (c *TieResolveRemove) Kind() string   { return "tie.resolve.remove" }
func (c *TieResolveRemove) Target() string { return c.Scope }

func (c *TieResolveRemove) prepare(p *prep) error {
	n, err := count(p.tx, "SELECT count(*) FROM tie_resolutions WHERE id=? AND scope=? AND removed=0", c.ID, c.Scope)
	if err != nil {
		return err
	}
	if n == 0 {
		return reject(CodeNotFound, "id", "no such tie resolution")
	}
	return nil
}

func (c *TieResolveRemove) apply(tx *sql.Tx) error {
	return exec(tx, "UPDATE tie_resolutions SET removed=1 WHERE id=?", c.ID)
}

var _ = fmt.Sprintf
