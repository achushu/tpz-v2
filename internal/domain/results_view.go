package domain

import (
	"sort"
	"strings"
	"time"
)

// The results view (15.4, 15.7, 24.8) and the public feed built from it
// (Requirement 25, design §10.1): every event's standings, the all-around
// standings, each ring's events in running order with their status and the
// competitors on the floor, and recent results. The organizer's copy
// carries everything; the public copy is filtered to the fields of
// 25.2–25.4, with names formatted on the server by the public name setting
// and each competitor's bib-only flag (D21), so that a relay never receives
// anything it should not show.

// Settings keys for public results and the feed (15.7, 25.1, 25.3, 25.4).
const (
	SettingPublicResults    = "public_results"
	SettingPublicFeed       = "public_feed"
	SettingPublicNameFormat = "public_name_format"
	SettingPublicShowInputs = "public_show_inputs"

	// Public name formats (D21).
	NameFull         = "full"
	NameFirstInitial = "first-initial"
	NameBib          = "bib"

	// FeedFormat and FeedFormatVersion identify the feed document (design
	// §10.1); a relay refuses a newer version.
	FeedFormat        = "tpz-feed"
	FeedFormatVersion = 1
)

// PublicOptions reads the public settings.
type PublicOptions struct {
	Results    bool   `json:"results"`
	Feed       bool   `json:"feed"`
	NameFormat string `json:"name_format"`
	ShowInputs bool   `json:"show_inputs"`
}

// PublicOptionsOf reads the public settings with their defaults: nothing
// public, full names (25.1, D21).
func PublicOptionsOf(s Settings) PublicOptions {
	o := PublicOptions{NameFormat: NameFull}
	if b, ok := s[SettingPublicResults].(bool); ok {
		o.Results = b
	}
	if b, ok := s[SettingPublicFeed].(bool); ok {
		o.Feed = b
	}
	if f, ok := s[SettingPublicNameFormat].(string); ok && (f == NameFull || f == NameFirstInitial || f == NameBib) {
		o.NameFormat = f
	}
	if b, ok := s[SettingPublicShowInputs].(bool); ok {
		o.ShowInputs = b
	}
	return o
}

// PublicName formats a competitor's name for the public (25.4, D21). A
// bib-only competitor shows as the bib whatever the format.
func PublicName(name, bib string, bibOnly bool, format string) string {
	if bibOnly || format == NameBib {
		if bib != "" {
			return "#" + bib
		}
		return initials(name)
	}
	if format == NameFirstInitial {
		parts := strings.Fields(name)
		if len(parts) >= 2 {
			last := parts[len(parts)-1]
			return parts[0] + " " + string([]rune(last)[:1]) + "."
		}
	}
	return name
}

func initials(name string) string {
	var out []string
	for _, p := range strings.Fields(name) {
		out = append(out, string([]rune(p)[:1])+".")
	}
	return strings.Join(out, " ")
}

// ResultsCompetition is the competition as the results show it.
type ResultsCompetition struct {
	Name   string `json:"name"`
	Theme  string `json:"theme"`
	Status string `json:"status"`
}

// ResultsCurrent is a competitor on the floor (25.2).
type ResultsCurrent struct {
	Entry      string         `json:"entry"`
	Event      string         `json:"event"`
	Competitor ViewCompetitor `json:"competitor"`
	Floor      string         `json:"floor,omitempty"`
}

// ResultsRing is a ring with its events in running order (25.2).
type ResultsRing struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Events  []string         `json:"events"`
	Current []ResultsCurrent `json:"current"`
}

// RecentResult is a published result, newest first (25.2).
type RecentResult struct {
	Entry      string         `json:"entry"`
	Event      string         `json:"event"`
	EventName  string         `json:"event_name"`
	Competitor ViewCompetitor `json:"competitor"`
	Value      string         `json:"value"`
	Rank       int            `json:"rank,omitempty"`
	Status     string         `json:"status"`
	Published  time.Time      `json:"published"`
}

// ResultsView is the results application's state, and the feed's document.
type ResultsView struct {
	// Format, FormatVersion, Revision and Generated are set on the feed
	// (design §10.1); the live view leaves them out so that it only changes
	// when its content does.
	Format        string     `json:"format,omitempty"`
	FormatVersion int        `json:"format_version,omitempty"`
	Revision      int64      `json:"revision,omitempty"`
	Generated     *time.Time `json:"generated,omitempty"`
	// Available is false when results are not public and the viewer is not
	// the organizer (15.7); nothing else is then sent.
	Available bool `json:"available"`
	// Organizer marks the unfiltered copy.
	Organizer   bool                `json:"organizer,omitempty"`
	Competition *ResultsCompetition `json:"competition,omitempty"`
	Rings       []ResultsRing       `json:"rings"`
	Events      []*EventStandings   `json:"events"`
	Recent      []RecentResult      `json:"recent"`
	AllAround   *AllAround          `json:"all_around,omitempty"`
	// Public echoes the public settings to the organizer.
	Public *PublicOptions `json:"public,omitempty"`
	// Inputs says whether judges' inputs may be shown publicly (25.3).
	Inputs bool `json:"inputs,omitempty"`
}

// ResultsOptions selects the copy to build.
type ResultsOptions struct {
	// Organizer builds the unfiltered copy; otherwise the public one, empty
	// unless Public is true (results public, or the feed on).
	Organizer bool
	Public    bool
}

// BuildResultsView builds the results view.
func (m *Model) BuildResultsView(q DB, opts ResultsOptions) (*ResultsView, error) {
	comp, err := GetCompetition(q)
	if err != nil {
		return nil, err
	}
	view := &ResultsView{Rings: []ResultsRing{}, Events: []*EventStandings{}, Recent: []RecentResult{}}
	if comp == nil {
		view.Available = opts.Organizer
		return view, nil
	}
	pub := PublicOptionsOf(comp.Settings)
	if !opts.Organizer && !opts.Public {
		return view, nil
	}
	view.Available, view.Organizer = true, opts.Organizer
	view.Competition = &ResultsCompetition{Name: comp.Name, Theme: comp.Theme, Status: comp.Status}
	if opts.Organizer {
		view.Public = &pub
	}
	view.Inputs = opts.Organizer || pub.ShowInputs

	rings, err := ListRings(q)
	if err != nil {
		return nil, err
	}
	bibOnly := map[string]bool{}
	if !opts.Organizer {
		comps, _ := ListCompetitors(q)
		for _, c := range comps {
			bibOnly[c.ID] = c.PublicBibOnly
		}
	}
	format := func(vc *ViewCompetitor) {
		if opts.Organizer {
			return
		}
		only := bibOnly[vc.ID]
		vc.Name = PublicName(vc.Name, vc.Bib, only, pub.NameFormat)
		if only || pub.NameFormat == NameBib {
			vc.Team = ""
		}
	}
	for _, r := range rings {
		if r.Status != StatusActive {
			continue
		}
		rr := ResultsRing{ID: r.ID, Name: r.Name, Events: []string{}, Current: []ResultsCurrent{}}
		current, _ := CurrentEntries(q, r.ID)
		pair, _ := ActivePair(q, r.ID)
		for _, id := range current {
			entry, _ := GetEntry(q, id)
			if entry == nil {
				continue
			}
			rc := ResultsCurrent{Entry: id, Event: entry.EventID}
			if c, _ := GetCompetitor(q, entry.CompetitorID); c != nil {
				rc.Competitor = viewCompetitor(c)
				format(&rc.Competitor)
			}
			if pair != nil {
				rc.Floor = pair.Position(id)
			}
			rr.Current = append(rr.Current, rc)
		}
		events, err := ListEvents(q, r.ID)
		if err != nil {
			return nil, err
		}
		for i := range events {
			ev := &events[i]
			if ev.Status != StatusActive {
				continue
			}
			es, err := m.EventStandings(q, ev, current)
			if err != nil {
				return nil, err
			}
			rr.Events = append(rr.Events, ev.ID)
			view.Events = append(view.Events, es)
		}
		view.Rings = append(view.Rings, rr)
	}
	cfg := AllAroundConfigOf(comp.Settings)
	if cfg.Enabled {
		view.AllAround, err = m.BuildAllAround(q, cfg, view.Events)
		if err != nil {
			return nil, err
		}
	}
	// Recent results across the venue, newest first (25.2, 14.7).
	for _, es := range view.Events {
		for _, s := range es.Ranked {
			view.Recent = append(view.Recent, RecentResult{Entry: s.Entry, Event: es.Event.ID, EventName: es.Event.Name, Competitor: s.Competitor,
				Value: s.Value, Rank: s.Rank, Status: s.Status, Published: s.Published})
		}
	}
	sort.SliceStable(view.Recent, func(i, j int) bool { return view.Recent[i].Published.After(view.Recent[j].Published) })
	if len(view.Recent) > 30 {
		view.Recent = view.Recent[:30]
	}
	if !opts.Organizer {
		view.filterPublic(format)
	}
	return view, nil
}

// filterPublic reduces the view to the public fields (25.2–25.4): formatted
// names, no tie-break diagnostics, no on-behalf marks, no resolution
// reasons or authors.
func (v *ResultsView) filterPublic(format func(*ViewCompetitor)) {
	for _, es := range v.Events {
		es.TieBreaks = nil
		es.Resolutions = nil
		for i := range es.Ranked {
			s := &es.Ranked[i]
			format(&s.Competitor)
			s.TieValues, s.DecidedBy, s.OnBehalf, s.Duration, s.Result, s.Seq = nil, "", false, nil, "", 0
		}
		for i := range es.Unranked {
			format(&es.Unranked[i].Competitor)
		}
	}
	for i := range v.Recent {
		format(&v.Recent[i].Competitor)
	}
	if v.AllAround != nil {
		for gi := range v.AllAround.Groups {
			g := &v.AllAround.Groups[gi]
			g.Resolutions = nil
			for i := range g.Ranked {
				format(&g.Ranked[i].Competitor)
			}
			for i := range g.NotQualified {
				format(&g.NotQualified[i].Competitor)
			}
		}
	}
}

// ---- venue-wide display (14.7) ----

// VenueRing is one ring on the venue board.
type VenueRing struct {
	Ring       Ring           `json:"ring"`
	Event      *ViewEvent     `json:"event,omitempty"`
	Current    []DisplayEntry `json:"current"`
	LastResult *DisplayResult `json:"last_result,omitempty"`
	Published  int            `json:"published"`
	Total      int            `json:"total"`
	Mode       string         `json:"mode"`
	Message    string         `json:"message,omitempty"`
}

// VenueView is the venue-wide display's state: every ring's current state
// and the venue's recent results, which the display cycles through.
type VenueView struct {
	Competition string          `json:"competition"`
	Theme       string          `json:"theme,omitempty"`
	Rings       []VenueRing     `json:"rings"`
	Recent      []DisplayResult `json:"recent"`
	Language    string          `json:"language,omitempty"`
	ResultTime  time.Duration   `json:"result_time"`
}

// BuildVenueView builds the venue board.
func (m *Model) BuildVenueView(q DB) (*VenueView, error) {
	view := &VenueView{Rings: []VenueRing{}, Recent: []DisplayResult{}}
	opts := DisplayOptionsOf(nil)
	view.Language, view.ResultTime = opts.Language, opts.ResultTime
	comp, err := GetCompetition(q)
	if err != nil {
		return nil, err
	}
	if comp != nil {
		view.Competition, view.Theme = comp.Name, comp.Theme
		opts = DisplayOptionsOf(comp.Settings)
		view.Language, view.ResultTime = opts.Language, opts.ResultTime
	}
	rings, err := ListRings(q)
	if err != nil {
		return nil, err
	}
	results := m.newDisplayResults(q, opts) // one for the board, so that an event is ranked once
	var recent []QueuedResult
	for _, r := range rings {
		if r.Status != StatusActive {
			continue
		}
		dv, err := results.ring(r)
		if err != nil {
			return nil, err
		}
		vr := VenueRing{Ring: r, Event: dv.Event, Current: dv.Current, LastResult: dv.LastResult, Mode: dv.Mode, Message: dv.Message}
		if vr.Current == nil {
			vr.Current = []DisplayEntry{}
		}
		order, _ := RunningOrder(q, r.ID)
		vr.Total = len(order)
		states, _ := orderStates(q, r.ID)
		for _, o := range order {
			if stateIn(states, o.Entry.ID) == RoutinePublished {
				vr.Published++
			}
		}
		view.Rings = append(view.Rings, vr)
		queue, err := DisplayQueue(q, r.ID)
		if err != nil {
			return nil, err
		}
		recent = append(recent, queue...)
	}
	// The newest eight of the venue, chosen before anything of them is built.
	sort.SliceStable(recent, func(i, j int) bool { return recent[i].Published.After(recent[j].Published) })
	for _, qr := range recent[:min(len(recent), 8)] {
		dr, err := results.queued(qr)
		if err != nil {
			return nil, err
		}
		view.Recent = append(view.Recent, dr)
	}
	return view, nil
}
