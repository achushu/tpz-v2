package domain

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"tpz/internal/engine"
	"tpz/internal/ruleset"
	"tpz/internal/store"
)

// Views (design §6.2): the complete state a client needs for one purpose,
// computed from current state on every read and filtered by the viewer's
// entitlement on the server. The gateway revisions them and adds what only
// it knows: connection state and notices.

// Viewer is who a view is for.
type Viewer struct {
	// Seat is the viewer's seat, nil for the organizer, a display or a
	// device without a seat.
	Seat *Seat
	// Organizer is true for an organizer session, which sees everything.
	Organizer bool
}

// Competitor as views show it.
type ViewCompetitor struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Bib  string `json:"bib,omitempty"`
	Team string `json:"team,omitempty"`
}

// viewCompetitor is a competitor as the views show one.
func viewCompetitor(c *Competitor) ViewCompetitor {
	return ViewCompetitor{ID: c.ID, Name: c.Name, Bib: c.Bib, Team: c.Team}
}

// ViewRoutine is one current routine as the ring view shows it.
type ViewRoutine struct {
	Entry      string                 `json:"entry"`
	Competitor ViewCompetitor         `json:"competitor"`
	Event      ViewEvent              `json:"event"`
	State      string                 `json:"state"`
	Review     bool                   `json:"review,omitempty"`
	Floor      string                 `json:"floor,omitempty"` // front/back in a pair
	Declared   []string               `json:"declared,omitempty"`
	Timer      *Timer                 `json:"timer,omitempty"`
	Time       *engine.TimeAssessment `json:"time,omitempty"`
	// Inputs the viewer may see: a judge's own position, the head judge's
	// and organizer's everything.
	Inputs *RoutineInputs `json:"inputs,omitempty"`
	// Result and Explanation are for the head judge and organizer (10.6,
	// 10.7); Problems is the publish confirmation's list (11.2).
	Result      string            `json:"result,omitempty"`
	Components  map[string]string `json:"components,omitempty"`
	Missing     []string          `json:"missing,omitempty"`
	Explanation []string          `json:"explanation,omitempty"`
	Problems    []Problem         `json:"problems,omitempty"`
	// MarkTimelines is the time graph of each timed-marks panel, for the
	// head judge and organizer (11.14). A judge of a timed-marks panel gets
	// one, the judge's own time graph (8.10): that panel's line with the
	// judge's own marks and nothing of the other positions', so no
	// deductions. Any other judge gets none.
	MarkTimelines []MarkTimeline `json:"mark_timelines,omitempty"`
	// TimedBy names who started and who stopped the timer (6.1) as a screen
	// says it, for the head judge, the timekeeper and the organizer: the
	// timer itself names them by seat id.
	TimedBy *ViewTimedBy `json:"timed_by,omitempty"`
	// TimeDeductions are the adjustments that are time deductions (6.7), for
	// the head judge and organizer: the head judge's screen shows each in
	// the timer's panel and not among the adjustments.
	TimeDeductions []ViewTimeDeduction `json:"time_deductions,omitempty"`
	// NoDeclaration is set when the routine has no valid declaration (9.4).
	NoDeclaration string `json:"no_declaration,omitempty"`
	// Declaration is the declared content laid out for the checklist view
	// (9.1), for a checklist judge, the head judge and the organizer. Each
	// connection names the techniques whose failure fails it (9.2, D3).
	Declaration []ViewElement `json:"declaration,omitempty"`
	// Hint is the scoring hint for the judge's panel and the event's labels
	// (7.7).
	Hint *ViewHint `json:"hint,omitempty"`
	// Published is the latest result record when the routine is published.
	Published *ResultRecord `json:"published,omitempty"`
}

// ViewTimedBy is who started and who stopped a routine's timer (6.1).
type ViewTimedBy struct {
	Start *ViewWho `json:"start,omitempty"`
	Stop  *ViewWho `json:"stop,omitempty"`
}

// ViewWho names an actor for a screen: a seat by its kind and, for a judge,
// its number, so that each screen says it in its own language; the organizer
// by WhoOrganizer.
type ViewWho struct {
	Kind   string `json:"kind"`
	Number int    `json:"number,omitempty"`
}

// WhoOrganizer is ViewWho's kind for the organizer.
const WhoOrganizer = "organizer"

func viewWho(q DB, a store.Actor) (*ViewWho, error) {
	switch a.Kind {
	case store.ActorUser:
		return &ViewWho{Kind: WhoOrganizer}, nil
	case store.ActorSeat:
		seat, err := GetSeat(q, a.ID)
		if err != nil || seat == nil {
			return nil, err
		}
		return &ViewWho{Kind: seat.Kind, Number: seat.Number}, nil
	}
	return nil, nil
}

func timedBy(q DB, t *Timer) (*ViewTimedBy, error) {
	if t == nil || t.Start == nil {
		return nil, nil
	}
	by := &ViewTimedBy{}
	var err error
	if by.Start, err = viewWho(q, t.StartedBy); err != nil {
		return nil, err
	}
	if t.Stop != nil {
		if by.Stop, err = viewWho(q, t.StoppedBy); err != nil {
			return nil, err
		}
	}
	return by, nil
}

// ViewTimeDeduction is one time deduction (6.7): the adjustment it is, its
// amount, and what it says about the time.
type ViewTimeDeduction struct {
	ID      string `json:"id"`
	Value   string `json:"value"`
	Which   string `json:"which"`
	Seconds string `json:"seconds"`
}

func timeDeductions(in *RoutineInputs) []ViewTimeDeduction {
	var out []ViewTimeDeduction
	for _, a := range in.Adjustments {
		if t := TimeDeductionOf(a); t != nil {
			out = append(out, ViewTimeDeduction{ID: a.ID, Value: a.Value, Which: t.Which, Seconds: t.Seconds})
		}
	}
	return out
}

// ViewEvent is an event as views show it.
type ViewEvent struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Ruleset RulesetRef `json:"ruleset"`
	Style   string     `json:"style,omitempty"`
}

// viewEvent is an event as the views show one.
func viewEvent(e *Event) *ViewEvent {
	return &ViewEvent{ID: e.ID, Name: e.Name, Ruleset: e.Ruleset, Style: e.Style}
}

// ViewSeat is a seat as the head judge and organizer see it. Connected is
// filled by the gateway.
type ViewSeat struct {
	Seat
	Position  string `json:"position,omitempty"` // under the current event's layout
	Connected bool   `json:"connected"`
	Submitted bool   `json:"submitted"` // for the current routine (11.2)
}

// RingView is the ring as a seat sees it (design §6.2).
type RingView struct {
	Ring    Ring          `json:"ring"`
	Cursor  Cursor        `json:"cursor"`
	Current []ViewRoutine `json:"current"`
	Pair    *Pair         `json:"pair,omitempty"`
	// Viewer's own place: seat and panel position under the current event,
	// with the input kind it gives; "standby" when standing by, "" for the
	// head judge, timekeeper and organizer.
	Seat     *Seat  `json:"seat,omitempty"`
	Position string `json:"position,omitempty"`
	Input    string `json:"input,omitempty"`
	// Panel is the judge's panel under the current event; Panels every
	// panel of the current event's ruleset, for the head judge and
	// organizer.
	Panel  *ViewPanel  `json:"panel,omitempty"`
	Panels []ViewPanel `json:"panels,omitempty"`
	// Pairing says whether the head judge may pair the current entry
	// (23.13, 23.14).
	Pairing bool `json:"pairing,omitempty"`
	// Adjustment is the increment adjustments must follow (11.4).
	AdjustmentIncrement string `json:"adjustment_increment,omitempty"`
	// LastPublished is a judge's comparison for the ring's last published
	// routine (7.8).
	LastPublished *Comparison `json:"last_published,omitempty"`
	// Status is the competition's status (paused, running).
	Status string `json:"status,omitempty"`
	// Theme is the competition's theme, which every application keeps to
	// (2.1, 20.6).
	Theme string `json:"theme,omitempty"`
	// Advance is the ring's pending auto-advance (5.8, 5.12), for the head
	// judge and organizer: set while the ring is about to move on by itself
	// from its published current routine. Like a seat's Connected it is not
	// the store's to know: the gateway fills it from the ring runtime.
	Advance      *ViewAdvance `json:"advance,omitempty"`
	Seats        []ViewSeat   `json:"seats,omitempty"`
	NextEvent    *ViewEvent   `json:"next_event,omitempty"`
	HasNext      bool         `json:"has_next"`
	RunningOrder []ViewOrder  `json:"running_order,omitempty"`
	// OrderEvents names the events of the running order, in the order they
	// run, so that it can be shown under event headings. Names are sent
	// once per event rather than on every row: every device is sent the
	// order, and a long day's order is hundreds of rows.
	OrderEvents []ViewOrderEvent `json:"order_events,omitempty"`
	TimeLimits  []string         `json:"time_limits,omitempty"`
}

// ViewAdvance is a pending auto-advance: the instant, in server time, at
// which the ring calls its next entry unless the head judge moves first.
type ViewAdvance struct {
	At Instant `json:"at"`
}

// ViewOrderEvent is an event of the running order.
type ViewOrderEvent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ViewOrder is one entry of the running order.
type ViewOrder struct {
	Entry      string `json:"entry"`
	Event      string `json:"event"`
	Competitor string `json:"competitor"`
	State      string `json:"state"`
	Current    bool   `json:"current,omitempty"`
	// Pairable says that the head judge may pair the ring's current entry
	// with this one now (23.1): pair.form would accept it as the partner.
	// It is set only for the viewers who are told Pairing.
	Pairable bool `json:"pairable,omitempty"`
}

// BuildRingView builds the ring view for a viewer.
func (m *Model) BuildRingView(q DB, ringID string, v Viewer) (*RingView, error) {
	ring, err := GetRing(q, ringID)
	if err != nil {
		return nil, err
	}
	if ring == nil {
		return nil, reject(CodeNotFound, "ring", "no such ring")
	}
	cur, err := GetCursor(q, ringID)
	if err != nil {
		return nil, err
	}
	view := &RingView{Ring: *ring, Cursor: *cur}
	if v.Seat != nil {
		s := *v.Seat
		view.Seat = &s
	}
	if comp, _ := GetCompetition(q); comp != nil {
		view.Status, view.Theme = comp.Status, comp.Theme
	}
	current, err := CurrentEntries(q, ringID)
	if err != nil {
		return nil, err
	}
	if cur.PairID != "" {
		view.Pair, _ = GetPair(q, cur.PairID)
	}
	var event *Event
	for _, id := range current {
		vr, ev, err := m.viewRoutine(q, id, v, view.Pair)
		if err != nil {
			return nil, err
		}
		if event == nil {
			event = ev
		}
		view.Current = append(view.Current, *vr)
	}
	// The viewer's position and the seats' positions under the current
	// event's layout.
	if event != nil {
		def, _ := m.rulesets.Get(q, event.Ruleset)
		layout, err := LayoutFor(q, m.rulesets, ringID, event.Ruleset)
		if err != nil {
			return nil, err
		}
		if v.Seat != nil && v.Seat.Kind == SeatJudge {
			a := layout.Assignments[v.Seat.Number]
			if a.Standby() {
				view.Position = "standby"
			} else {
				view.Position = a.String()
				if def != nil {
					if p := def.Panel(a.Panel); p != nil {
						view.Input = p.Input
						vp := viewPanel(def, p)
						view.Panel = &vp
					}
				}
			}
			view.LastPublished, err = m.comparisonFor(q, ringID, v.Seat)
			if err != nil {
				return nil, err
			}
		}
		if def != nil && (v.Organizer || (v.Seat != nil && v.Seat.Kind == SeatHead)) {
			view.Panels = viewPanels(def)
			view.Pairing = def.Pairing && event.PairingAllowed && cur.PairID == ""
			view.AdjustmentIncrement = def.Result.Adjustments.Increment.String()
		}
		if def != nil {
			for _, tl := range def.Result.TimeLimits {
				if len(tl.StyleGroups) == 0 || slices.Contains(tl.StyleGroups, def.StyleGroupOf(event.Style)) {
					view.TimeLimits = append(view.TimeLimits, describeLimit(tl))
				}
			}
		}
		if v.Organizer || (v.Seat != nil && v.Seat.Kind == SeatHead) {
			seats, err := ListSeats(q, ringID)
			if err != nil {
				return nil, err
			}
			submitted := submittedPositions(view.Current)
			for _, s := range seats {
				vs := ViewSeat{Seat: s}
				if s.Kind == SeatJudge {
					a := layout.Assignments[s.Number]
					vs.Position = a.String()
					vs.Submitted = submitted[a.String()]
				}
				view.Seats = append(view.Seats, vs)
			}
		}
	}
	order, err := RunningOrder(q, ringID)
	if err != nil {
		return nil, err
	}
	// The states and names of the whole order are read at once: a ring has
	// some hundreds of entries, and this view is built for each of its seats
	// after every command (22.2).
	states, err := orderStates(q, ringID)
	if err != nil {
		return nil, err
	}
	names, err := orderNames(q, ringID)
	if err != nil {
		return nil, err
	}
	i := indexOf(order, cur.EntryID)
	// The current entry can take a partner while pairing is open to this
	// viewer and its own routine is unpublished (23.1).
	pairing := view.Pairing && i >= 0 && stateIn(states, cur.EntryID) != RoutinePublished
	for j, o := range order {
		state := stateIn(states, o.Entry.ID)
		vo := ViewOrder{Entry: o.Entry.ID, Event: o.Event.ID, Competitor: names[o.Entry.CompetitorID], State: state, Current: j == i}
		if n := len(view.OrderEvents); n == 0 || view.OrderEvents[n-1].ID != o.Event.ID {
			view.OrderEvents = append(view.OrderEvents, ViewOrderEvent{ID: o.Event.ID, Name: o.Event.Name})
		}
		vo.Pairable = pairing && j != i && state != RoutinePublished && pairableEvents(order[i].Event, o.Event)
		view.RunningOrder = append(view.RunningOrder, vo)
		if j > i && !view.HasNext && state != RoutinePublished {
			view.HasNext = true
			if event != nil && o.Event.ID != event.ID {
				view.NextEvent = viewEvent(&o.Event)
			}
		}
	}
	return view, nil
}

// describeLimit renders a time limit for the timekeeper and head judge (6.7).
func describeLimit(tl ruleset.TimeLimit) string {
	switch {
	case tl.Minimum != nil && tl.Maximum != nil:
		return fmt.Sprintf("%s to %s", time.Duration(*tl.Minimum), time.Duration(*tl.Maximum))
	case tl.Minimum != nil:
		return fmt.Sprintf("at least %s", time.Duration(*tl.Minimum))
	case tl.Maximum != nil:
		return fmt.Sprintf("at most %s", time.Duration(*tl.Maximum))
	}
	return ""
}

// submittedPositions says which positions have submitted for the current
// routine(s): a score, Done, or a checklist (11.2).
func submittedPositions(routines []ViewRoutine) map[string]bool {
	out := map[string]bool{}
	for _, r := range routines {
		if r.Inputs == nil {
			continue
		}
		for _, s := range r.Inputs.Scores {
			out[s.Panel+s.Position] = true
		}
		for _, d := range r.Inputs.Dones {
			out[d.Panel+d.Position] = true
		}
		for _, c := range r.Inputs.Checklists {
			out[c.Panel+c.Position] = true
		}
	}
	return out
}

// viewRoutine builds one current routine for the viewer, filtering inputs
// to the viewer's own position for a judge (independent judging).
func (m *Model) viewRoutine(q DB, entryID string, v Viewer, pair *Pair) (*ViewRoutine, *Event, error) {
	calc, err := m.Calculate(q, entryID)
	if err != nil {
		return nil, nil, err
	}
	comp, err := GetCompetitor(q, calc.Entry.CompetitorID)
	if err != nil {
		return nil, nil, err
	}
	r, err := GetRoutine(q, entryID)
	if err != nil {
		return nil, nil, err
	}
	vr := &ViewRoutine{Entry: entryID, State: r.State, Review: r.Review, Declared: calc.Entry.Declared, Timer: calc.Timer, Time: calc.Time,
		Event: *viewEvent(calc.Event)}
	if comp != nil {
		vr.Competitor = viewCompetitor(comp)
	}
	if pair != nil {
		vr.Floor = pair.Position(entryID)
	}
	if calc.Result.DeclarationProblem != nil {
		vr.NoDeclaration = calc.Result.DeclarationProblem.Error()
	}
	if r.State == RoutinePublished {
		vr.Published, _ = LatestResult(q, entryID)
	}
	// A judge's screen says nothing of who timed.
	if v.Organizer || (v.Seat != nil && v.Seat.Kind != SeatJudge) {
		if vr.TimedBy, err = timedBy(q, calc.Timer); err != nil {
			return nil, nil, err
		}
	}
	switch {
	case v.Organizer, v.Seat != nil && v.Seat.Kind == SeatHead:
		vr.Inputs = calc.Inputs
		vr.Result = calc.Final()
		vr.Components = componentValues(calc)
		vr.Missing = calc.Result.Missing
		vr.Explanation = calc.Result.Explain(calc.Def)
		vr.Problems, _ = PublishProblems(q, calc)
		vr.MarkTimelines = markTimelines(calc)
		vr.TimeDeductions = timeDeductions(calc.Inputs)
		vr.Declaration = viewElements(calc.Result.Declaration, checklistPanel(calc.Def))
	case v.Seat != nil && v.Seat.Kind == SeatJudge:
		a := calc.Layout.Assignments[v.Seat.Number]
		if !a.Standby() {
			vr.Inputs = ownInputs(calc.Inputs, a)
			vr.MarkTimelines = ownMarkTimelines(calc, a)
			vr.Hint = hintFor(calc.Def, a.Panel, calc.Event.Labels)
			if p := calc.Def.Panel(a.Panel); p != nil && p.Input == "checklist" {
				vr.Declaration = viewElements(calc.Result.Declaration, p)
			}
		}
	}
	return vr, calc.Event, nil
}

// ownInputs keeps one position's inputs only.
func ownInputs(in *RoutineInputs, a Assignment) *RoutineInputs {
	pos := itoa(a.Position)
	out := &RoutineInputs{}
	for _, s := range in.Scores {
		if s.Panel == a.Panel && s.Position == pos {
			out.Scores = append(out.Scores, s)
		}
	}
	for _, mk := range in.Marks {
		if mk.Panel == a.Panel && mk.Position == pos {
			out.Marks = append(out.Marks, mk)
		}
	}
	for _, d := range in.Dones {
		if d.Panel == a.Panel && d.Position == pos {
			out.Dones = append(out.Dones, d)
		}
	}
	for _, c := range in.Checklists {
		if c.Panel == a.Panel && c.Position == pos {
			out.Checklists = append(out.Checklists, c)
		}
	}
	for _, d := range in.ChecklistDrafts {
		if d.Panel == a.Panel && d.Position == pos {
			out.ChecklistDrafts = append(out.ChecklistDrafts, d)
		}
	}
	return out
}

func itoa(n int) string { return strconv.Itoa(n) }

// DisplayView is the ring display's state (Requirement 14): the current
// entries and the result queue, from which the display derives what to show
// at any instant with Showing.
type DisplayView struct {
	// Competition is the competition's name, the display's heading; Theme
	// its theme, which the display keeps to (14.8).
	Competition string          `json:"competition,omitempty"`
	Theme       string          `json:"theme,omitempty"`
	Ring        Ring            `json:"ring"`
	Event       *ViewEvent      `json:"event,omitempty"`
	Current     []DisplayEntry  `json:"current"`
	Queue       []DisplayResult `json:"queue"`
	ResultTime  time.Duration   `json:"result_time"`
	// Mode is the display mode the organizer set (14.5): live, last-result,
	// standings, blank.
	Mode    string `json:"mode"`
	Message string `json:"message,omitempty"`
	// LastResult is the ring's most recently published result (14.4, the
	// last-result mode); Standings the current event's published results by
	// value (standings mode).
	LastResult *DisplayResult    `json:"last_result,omitempty"`
	Standings  []DisplayStanding `json:"standings,omitempty"`
	// Language is the display's language, set by the organizer (20.5).
	Language string `json:"language,omitempty"`
}

// DisplayEntry is a competitor on the floor.
type DisplayEntry struct {
	Entry      string         `json:"entry"`
	Competitor ViewCompetitor `json:"competitor"`
	Floor      string         `json:"floor,omitempty"`
	Timer      *Timer         `json:"timer,omitempty"`
}

// DisplayResult is a queued result with what the display shows of it.
type DisplayResult struct {
	QueuedResult
	Competitor ViewCompetitor    `json:"competitor"`
	Event      string            `json:"event"`
	Value      string            `json:"value"`
	Components map[string]string `json:"components"`
	Status     string            `json:"status"`
	// Deductions are the deductions that counted on a panel's score, the
	// judges' and the head judge's alike, and Adjustments the head judge's
	// adjustments of the result (14.3), on a ring's display only.
	Deductions  []DisplayDeduction `json:"deductions,omitempty"`
	Adjustments []DisplayDeduction `json:"adjustments,omitempty"`
}

// DisplayDeduction is one thing that counted against a published result: a
// timed-marks panel's deduction, one that stood by its judges' agreement or
// one the head judge applied by a code that counts on the panel (Panel and
// Code, 11.3), or an adjustment of the result (Code when it has one, else
// Reason). Value is the amount taken off, negative when an adjustment is in
// the competitor's favour.
type DisplayDeduction struct {
	Panel  string `json:"panel,omitempty"`
	Code   string `json:"code,omitempty"`
	Value  string `json:"value"`
	Reason string `json:"reason,omitempty"`
}

// displayDeductions lists the deductions that counted on a panel's score of
// a published result and, apart from them, the head judge's adjustments of
// the result (14.3). A result does not record them apart from its explanation,
// so they are computed again from the routine's inputs, which stand as they
// were published until the routine is reopened: a result that is no longer
// the routine's official one, or whose value the inputs no longer give, gets
// none rather than deductions it may not have had.
func (m *Model) displayDeductions(q DB, rec *ResultRecord) (deductions, adjustments []DisplayDeduction) {
	if rec == nil || rec.Status != ResultOfficial {
		return nil, nil
	}
	if r, _ := GetRoutine(q, rec.EntryID); r == nil || r.State != RoutinePublished {
		return nil, nil
	}
	if latest, _ := LatestResult(q, rec.EntryID); latest == nil || latest.ID != rec.ID {
		return nil, nil
	}
	calc, err := m.Calculate(q, rec.EntryID)
	if err != nil || calc == nil || calc.Result == nil || calc.Final() != rec.Value {
		return nil, nil
	}
	for _, p := range calc.Def.Panels {
		c := calc.Result.Components[p.ID]
		if c == nil || c.Marks == nil {
			continue
		}
		for _, g := range c.Marks.Groups {
			if g.Stands {
				deductions = append(deductions, DisplayDeduction{Panel: p.ID, Code: string(g.Code), Value: g.Value.String()})
			}
		}
		for _, h := range c.Marks.HeadJudge {
			deductions = append(deductions, DisplayDeduction{Panel: p.ID, Code: string(h.Code), Value: h.Value.String()})
		}
	}
	// A code that counts on a panel is that panel's deduction, listed above;
	// what is left is taken off, or added to, the result (11.3).
	for _, a := range calc.Result.Adjustments {
		if a.Panel != "" {
			continue
		}
		adjustments = append(adjustments, DisplayDeduction{Code: string(a.Code), Value: a.Value.String(), Reason: a.Reason})
	}
	return deductions, adjustments
}

// StandingDeductions is what counted against one entry's result, for the
// organizer's standings (15.8): the same lists the ring's display shows.
type StandingDeductions struct {
	Deductions  []DisplayDeduction `json:"deductions,omitempty"`
	Adjustments []DisplayDeduction `json:"adjustments,omitempty"`
}

// ResultDeductions lists, by entry, what counted against the result of every
// ranked entry: the active entries of the active rings' active events, the
// ones the results view ranks. An entry with nothing to list is left out, as
// is a result under review, whose inputs are being changed (15.8).
//
// It is kept out of the results view on purpose. Each entry costs a
// calculation, and the view is rebuilt for the organizer on every commit, on
// the path that pushes every ring's views (22.2); this is asked for only by an
// organizer looking at the standings.
func (m *Model) ResultDeductions(q DB) (map[string]StandingDeductions, error) {
	out := map[string]StandingDeductions{}
	rings, err := ListRings(q)
	if err != nil {
		return nil, err
	}
	for _, r := range rings {
		if r.Status != StatusActive {
			continue
		}
		events, err := ListEvents(q, r.ID)
		if err != nil {
			return nil, err
		}
		for _, ev := range events {
			if ev.Status != StatusActive {
				continue
			}
			entries, err := ListEntries(q, ev.ID)
			if err != nil {
				return nil, err
			}
			for _, e := range entries {
				if e.Status != StatusActive {
					continue
				}
				rec, err := LatestResult(q, e.ID)
				if err != nil {
					return nil, err
				}
				ds, as := m.displayDeductions(q, rec)
				if len(ds) > 0 || len(as) > 0 {
					out[e.ID] = StandingDeductions{Deductions: ds, Adjustments: as}
				}
			}
		}
	}
	return out, nil
}

// SettingDisplayResultSeconds is how long a result shows (14.3).
const (
	SettingDisplayResultSeconds = "display_result_seconds"
	DefaultDisplayResultTime    = 20 * time.Second
	// SettingDisplayLanguage is the public display's language (20.5).
	SettingDisplayLanguage = "display_language"
	// SettingDisplayShowTimer puts the running time of the routine on the
	// floor on the ring's display (6.1). Off unless the organizer sets it.
	SettingDisplayShowTimer = "display_show_timer"
)

// DisplayOptionsOf reads what the ring displays and the venue board share
// from the competition's settings: the language (20.5), English unless set,
// and how long a result shows (14.3), DefaultDisplayResultTime unless set to
// more than nothing.
func DisplayOptionsOf(s Settings) (language string, resultTime time.Duration) {
	language, resultTime = "en", DefaultDisplayResultTime
	if lang, ok := s[SettingDisplayLanguage].(string); ok && lang != "" {
		language = lang
	}
	if secs, ok := s[SettingDisplayResultSeconds].(float64); ok && secs > 0 {
		resultTime = time.Duration(secs * float64(time.Second))
	}
	return language, resultTime
}

// BuildDisplayView builds a ring's display view.
func (m *Model) BuildDisplayView(q DB, ringID string) (*DisplayView, error) {
	ring, err := GetRing(q, ringID)
	if err != nil {
		return nil, err
	}
	if ring == nil {
		return nil, reject(CodeNotFound, "ring", "no such ring")
	}
	view := &DisplayView{Ring: *ring, Mode: DisplayLive}
	view.Language, view.ResultTime = DisplayOptionsOf(nil)
	showTimer := false
	if comp, _ := GetCompetition(q); comp != nil {
		view.Competition, view.Theme = comp.Name, comp.Theme
		showTimer, _ = comp.Settings[SettingDisplayShowTimer].(bool)
		view.Language, view.ResultTime = DisplayOptionsOf(comp.Settings)
	}
	if mode, message, err := DisplayModeOf(q, ringID); err == nil {
		view.Mode, view.Message = mode, message
	}
	if last, err := lastRingResult(q, ringID); err == nil && last != "" {
		if rec, _ := LatestResult(q, last); rec != nil {
			dr := displayResult(q, rec)
			dr.Deductions, dr.Adjustments = m.displayDeductions(q, rec)
			view.LastResult = &dr
		}
	}
	current, err := CurrentEntries(q, ringID)
	if err != nil {
		return nil, err
	}
	pair, _ := ActivePair(q, ringID)
	for _, id := range current {
		entry, _ := GetEntry(q, id)
		if entry == nil {
			continue
		}
		comp, _ := GetCompetitor(q, entry.CompetitorID)
		de := DisplayEntry{Entry: id}
		if comp != nil {
			de.Competitor = viewCompetitor(comp)
		}
		if pair != nil {
			de.Floor = pair.Position(id)
		}
		if showTimer {
			de.Timer, _ = GetTimer(q, id)
		}
		view.Current = append(view.Current, de)
		if view.Event == nil {
			if ev, _ := GetEvent(q, entry.EventID); ev != nil {
				view.Event = viewEvent(ev)
			}
		}
	}
	queue, err := DisplayQueue(q, ringID)
	if err != nil {
		return nil, err
	}
	for _, qr := range queue {
		dr := DisplayResult{QueuedResult: qr}
		if entry, _ := GetEntry(q, qr.EntryID); entry != nil {
			if comp, _ := GetCompetitor(q, entry.CompetitorID); comp != nil {
				dr.Competitor = viewCompetitor(comp)
			}
			if ev, _ := GetEvent(q, entry.EventID); ev != nil {
				dr.Event = ev.Name
			}
		}
		for _, rec := range mustResults(ListResults(q, qr.EntryID)) {
			if rec.ID == qr.ResultID {
				dr.Value, dr.Components, dr.Status = rec.Value, rec.Components, rec.Status
				dr.Deductions, dr.Adjustments = m.displayDeductions(q, &rec)
			}
		}
		view.Queue = append(view.Queue, dr)
	}
	// Standings serve the standings mode (14.5).
	{
		eventID := ""
		if view.Event != nil {
			eventID = view.Event.ID
		} else if view.LastResult != nil {
			if entry, _ := GetEntry(q, view.LastResult.EntryID); entry != nil {
				eventID = entry.EventID
			}
		}
		if eventID != "" {
			view.Standings, err = m.standings(q, eventID)
			if err != nil {
				return nil, err
			}
		}
	}
	return view, nil
}

func mustResults(rs []ResultRecord, err error) []ResultRecord {
	if err != nil {
		return nil
	}
	return rs
}

// OpsRing is one ring in the operations view (19.1).
type OpsRing struct {
	Ring      Ring          `json:"ring"`
	Event     *ViewEvent    `json:"event,omitempty"`
	Current   []ViewOrder   `json:"current,omitempty"`
	Pair      bool          `json:"pair,omitempty"`
	Published int           `json:"published"`
	Total     int           `json:"total"`
	Seats     []ViewSeat    `json:"seats"`
	Standby   []Device      `json:"standby,omitempty"`
	Layouts   []*Layout     `json:"layouts,omitempty"`
	Pending   []PendingMove `json:"pending_moves,omitempty"`
}

// OpsView is the organizer's operations view: every ring at a glance (19.1).
// Device health and alerts come from the monitor and are added by the
// gateway.
type OpsView struct {
	Competition *Competition `json:"competition,omitempty"`
	Rings       []OpsRing    `json:"rings"`
	Devices     []Device     `json:"devices"`
}

// BuildOpsView builds the operations view.
func (m *Model) BuildOpsView(q DB) (*OpsView, error) {
	view := &OpsView{}
	var err error
	if view.Competition, err = GetCompetition(q); err != nil {
		return nil, err
	}
	rings, err := ListRings(q)
	if err != nil {
		return nil, err
	}
	for _, r := range rings {
		if r.Status != StatusActive {
			continue
		}
		or := OpsRing{Ring: r}
		cur, _ := GetCursor(q, r.ID)
		or.Pair = cur.PairID != ""
		current, _ := CurrentEntries(q, r.ID)
		order, _ := RunningOrder(q, r.ID)
		or.Total = len(order)
		var layout *Layout
		states, _ := orderStates(q, r.ID)
		for _, o := range order {
			state := stateIn(states, o.Entry.ID)
			if state == RoutinePublished {
				or.Published++
			}
			if slices.Contains(current, o.Entry.ID) {
				comp, _ := GetCompetitor(q, o.Entry.CompetitorID)
				name := ""
				if comp != nil {
					name = comp.Name
				}
				or.Current = append(or.Current, ViewOrder{Entry: o.Entry.ID, Event: o.Event.ID, Competitor: name, State: state, Current: true})
				if or.Event == nil {
					or.Event = viewEvent(&o.Event)
					layout, _ = LayoutFor(q, m.rulesets, r.ID, o.Event.Ruleset)
				}
			}
		}
		seats, _ := ListSeats(q, r.ID)
		for _, s := range seats {
			vs := ViewSeat{Seat: s}
			if layout != nil && s.Kind == SeatJudge {
				vs.Position = layout.Assignments[s.Number].String()
			}
			or.Seats = append(or.Seats, vs)
		}
		or.Standby, _ = StandbyDevices(q, r.ID)
		or.Layouts, _ = RingLayouts(q, m.rulesets, r.ID)
		or.Pending, _ = PendingMoves(q, r.ID)
		view.Rings = append(view.Rings, or)
	}
	view.Devices, err = ListDevices(q)
	return view, err
}
