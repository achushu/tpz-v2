package domain

import (
	"fmt"
	"sort"
	"strings"

	"github.com/shopspring/decimal"

	"tpz/internal/engine"
)

// All-around standings (Requirement 24, design §9.1): a view over the same
// official Results as the event standings. Competitors are grouped by the
// configured labels; each takes its highest published final scores from the
// counted events, up to the configured number, and is ranked within the
// group by the total, then by count-back on placings, then manually (D19).

// Settings keys (24.1).
const (
	SettingAllAround        = "all_around"
	SettingAllAroundCount   = "all_around_count"
	SettingAllAroundMinimum = "all_around_minimum"
	SettingAllAroundGroupBy = "all_around_group_by"
	SettingAllAroundEvents  = "all_around_events"
	// UnassignedGroup collects competitors missing a grouping label (24.7).
	UnassignedGroup = "unassigned"
)

// AllAroundConfig is the configuration as the settings give it, with the
// defaults of 24.1 filled in.
type AllAroundConfig struct {
	Enabled bool `json:"enabled"`
	// Count is how many of each competitor's best scores count; Minimum how
	// many published scores a competitor needs to qualify (D19).
	Count   int      `json:"count"`
	Minimum int      `json:"minimum"`
	GroupBy []string `json:"group_by"`
	// Events lists the counted events; empty means every event.
	Events []string `json:"events,omitempty"`
}

// AllAroundConfigOf reads the configuration from the settings.
func AllAroundConfigOf(s Settings) AllAroundConfig {
	c := AllAroundConfig{Count: 4, GroupBy: []string{CategoryAgeGroup, CategoryGender}}
	if b, ok := s[SettingAllAround].(bool); ok {
		c.Enabled = b
	}
	if n, ok := s[SettingAllAroundCount].(float64); ok && n >= 1 {
		c.Count = int(n)
	}
	c.Minimum = c.Count
	if n, ok := s[SettingAllAroundMinimum].(float64); ok && n >= 1 {
		c.Minimum = int(n)
	}
	if list, ok := s[SettingAllAroundGroupBy].([]any); ok {
		c.GroupBy = nil
		for _, x := range list {
			if str, ok := x.(string); ok && str != "" {
				c.GroupBy = append(c.GroupBy, str)
			}
		}
	}
	if list, ok := s[SettingAllAroundEvents].([]any); ok {
		for _, x := range list {
			if str, ok := x.(string); ok && str != "" {
				c.Events = append(c.Events, str)
			}
		}
	}
	return c
}

// CountedScore is one published score of a competitor in a counted event;
// Counted says whether it is among the scores summed (24.5).
type CountedScore struct {
	Entry     string `json:"entry"`
	Event     string `json:"event"`
	EventName string `json:"event_name"`
	Value     string `json:"value"`
	Placing   int    `json:"placing"`
	Status    string `json:"status"`
	Counted   bool   `json:"counted"`
}

// AllAroundStanding is one competitor in a group.
type AllAroundStanding struct {
	Rank       int            `json:"rank,omitempty"`
	Tied       bool           `json:"tied,omitempty"`
	Manual     bool           `json:"manual,omitempty"`
	Competitor ViewCompetitor `json:"competitor"`
	Total      string         `json:"total"`
	// Count is the number of published scores the competitor has in the
	// counted events; Qualified whether it meets the minimum (24.3).
	Count     int            `json:"count"`
	Qualified bool           `json:"qualified"`
	Scores    []CountedScore `json:"scores"`
	// Review marks a counted score that is under review (24.5, 12.2).
	Review bool `json:"review,omitempty"`

	total    decimal.Decimal
	placings []int
}

// AllAroundGroup is one group of the standings.
type AllAroundGroup struct {
	Key          string              `json:"key"`
	Labels       map[string]string   `json:"labels,omitempty"`
	Unassigned   bool                `json:"unassigned,omitempty"`
	Ranked       []AllAroundStanding `json:"ranked"`
	NotQualified []AllAroundStanding `json:"not_qualified"`
	Resolutions  []TieResolution     `json:"resolutions,omitempty"`
	Pending      bool                `json:"pending_tie,omitempty"`
}

// AllAround is the all-around standings view.
type AllAround struct {
	Config AllAroundConfig  `json:"config"`
	Groups []AllAroundGroup `json:"groups"`
	// Warnings carries the mixed-range warning (24.6) and the unassigned
	// flag (24.7).
	Warnings []string `json:"warnings,omitempty"`
	// Events names the counted events as resolved.
	Events []ViewEvent `json:"events"`
}

// BuildAllAround computes the all-around standings from the events'
// standings already ranked (24.2–24.7).
func (m *Model) BuildAllAround(q DB, cfg AllAroundConfig, events []*EventStandings) (*AllAround, error) {
	aa := &AllAround{Config: cfg}
	counted := map[string]bool{}
	for _, id := range cfg.Events {
		counted[id] = true
	}
	var use []*EventStandings
	for _, es := range events {
		if len(cfg.Events) == 0 || counted[es.Event.ID] {
			use = append(use, es)
			aa.Events = append(aa.Events, es.Event)
		}
	}
	// Mixed score ranges (24.6).
	ranges := map[string]string{}
	var rangeList []string
	for _, es := range use {
		if _, seen := ranges[es.Event.Ruleset.String()]; seen {
			continue
		}
		def, _ := m.rulesets.Get(q, es.Event.Ruleset)
		max := "?"
		if def != nil {
			max = engine.MaxResult(def).String()
		}
		ranges[es.Event.Ruleset.String()] = max
		rangeList = append(rangeList, fmt.Sprintf("%s (0 to %s)", es.Event.Ruleset, max))
	}
	distinct := map[string]bool{}
	for _, max := range ranges {
		distinct[max] = true
	}
	if len(distinct) > 1 {
		sort.Strings(rangeList)
		aa.Warnings = append(aa.Warnings, "the counted events use rulesets with different score ranges: "+strings.Join(rangeList, ", "))
	}
	if aa.Events == nil {
		aa.Events = []ViewEvent{}
	}

	// Scores per competitor.
	byComp := map[string]*AllAroundStanding{}
	var order []string
	for _, es := range use {
		for _, s := range es.Ranked {
			st := byComp[s.Competitor.ID]
			if st == nil {
				st = &AllAroundStanding{Competitor: s.Competitor}
				byComp[s.Competitor.ID] = st
				order = append(order, s.Competitor.ID)
			}
			st.Scores = append(st.Scores, CountedScore{Entry: s.Entry, Event: es.Event.ID, EventName: es.Event.Name, Value: s.Value, Placing: s.Rank, Status: s.Status})
		}
	}
	labels, _ := GetLabels(q)
	position := func(category, value string) int {
		for i, v := range labels[category] {
			if v == value {
				return i
			}
		}
		return len(labels[category])
	}
	groups := map[string]*AllAroundGroup{}
	unassigned := 0
	for _, id := range order {
		st := byComp[id]
		sort.SliceStable(st.Scores, func(i, j int) bool {
			vi, _ := decimal.NewFromString(st.Scores[i].Value)
			vj, _ := decimal.NewFromString(st.Scores[j].Value)
			return vi.GreaterThan(vj)
		})
		st.Count = len(st.Scores)
		// The total is shown with the places of the scores it adds, and never
		// fewer than two: a sum of three-place results is exact as shown, so
		// two different totals never read alike (24.2).
		places := int32(2)
		for i := range st.Scores {
			if i < cfg.Count {
				st.Scores[i].Counted = true
				v, _ := decimal.NewFromString(st.Scores[i].Value)
				places = max(places, -v.Exponent())
				st.total = st.total.Add(v)
				st.placings = append(st.placings, st.Scores[i].Placing)
				if st.Scores[i].Status == ResultUnderReview {
					st.Review = true
				}
			}
		}
		st.Total = st.total.StringFixed(places)
		st.Qualified = st.Count >= cfg.Minimum
		// The group (24.1, 24.7).
		comp, _ := GetCompetitor(q, id)
		key, glabels, missing := groupOf(comp, cfg.GroupBy)
		if missing {
			unassigned++
		}
		g := groups[key]
		if g == nil {
			g = &AllAroundGroup{Key: key, Labels: glabels, Unassigned: missing}
			groups[key] = g
		}
		if st.Qualified {
			g.Ranked = append(g.Ranked, *st)
		} else {
			g.NotQualified = append(g.NotQualified, *st)
		}
	}
	if unassigned > 0 {
		aa.Warnings = append(aa.Warnings, fmt.Sprintf("%d competitor(s) lack a label the groups need and are listed as unassigned", unassigned))
	}
	// Rank within each group (24.4, D19).
	var keys []string
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		gi, gj := groups[keys[i]], groups[keys[j]]
		if gi.Unassigned != gj.Unassigned {
			return gj.Unassigned
		}
		for _, cat := range cfg.GroupBy {
			pi, pj := position(cat, gi.Labels[cat]), position(cat, gj.Labels[cat])
			if pi != pj {
				return pi < pj
			}
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		g := groups[k]
		lines := g.Ranked
		sort.SliceStable(lines, func(i, j int) bool { return compareAllAround(&lines[i], &lines[j]) < 0 })
		var err error
		g.Resolutions, err = ListTieResolutions(q, ScopeAllAround+g.Key)
		if err != nil {
			return nil, err
		}
		g.Pending = resolveTies(len(lines),
			func(i, j int) bool { return compareAllAround(&lines[i], &lines[j]) == 0 },
			g.Resolutions,
			func(i int) string { return lines[i].Competitor.ID },
			func(i, rank int, tied, manual bool) {
				lines[i].Rank, lines[i].Tied, lines[i].Manual = rank, tied, manual
			},
			func(group []int, order []string) {
				byID := map[string]AllAroundStanding{}
				for _, gi := range group {
					byID[lines[gi].Competitor.ID] = lines[gi]
				}
				for k, id := range order {
					lines[group[k]] = byID[id]
				}
			})
		if g.Ranked == nil {
			g.Ranked = []AllAroundStanding{}
		}
		if g.NotQualified == nil {
			g.NotQualified = []AllAroundStanding{}
		}
		sort.SliceStable(g.NotQualified, func(i, j int) bool {
			if g.NotQualified[i].Count != g.NotQualified[j].Count {
				return g.NotQualified[i].Count > g.NotQualified[j].Count
			}
			return g.NotQualified[i].total.GreaterThan(g.NotQualified[j].total)
		})
		aa.Groups = append(aa.Groups, *g)
	}
	if aa.Groups == nil {
		aa.Groups = []AllAroundGroup{}
	}
	return aa, nil
}

// groupOf names a competitor's group by the configured labels.
func groupOf(c *Competitor, groupBy []string) (key string, labels map[string]string, missing bool) {
	labels = map[string]string{}
	var parts []string
	for _, cat := range groupBy {
		v := ""
		if c != nil {
			switch cat {
			case CategoryGender:
				v = c.Gender
			case CategoryAgeGroup:
				v = c.AgeGroup
			case CategoryExperience:
				v = c.Experience
			}
		}
		if v == "" {
			return UnassignedGroup, nil, true
		}
		labels[cat] = v
		parts = append(parts, v)
	}
	if len(parts) == 0 {
		return "all", labels, false
	}
	return strings.Join(parts, " / "), labels, false
}

// compareAllAround orders two qualified standings: higher total first, then
// count-back on placings — more first places, then more seconds, and so on
// (24.4, D19). Zero means tied.
func compareAllAround(a, b *AllAroundStanding) int {
	if c := b.total.Cmp(a.total); c != 0 {
		return c
	}
	max := 0
	for _, p := range append(append([]int{}, a.placings...), b.placings...) {
		if p > max {
			max = p
		}
	}
	for r := 1; r <= max; r++ {
		na, nb := countPlacing(a.placings, r), countPlacing(b.placings, r)
		if na != nb {
			if na > nb {
				return -1
			}
			return 1
		}
	}
	return 0
}

func countPlacing(placings []int, r int) int {
	n := 0
	for _, p := range placings {
		if p == r {
			n++
		}
	}
	return n
}
