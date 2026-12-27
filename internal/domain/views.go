package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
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
	// ReopenAsks are the panel positions ("A2") whose judges have asked the
	// head judge to reopen their submitted input for this routine (7.11):
	// every one for the head judge and the organizer, a judge's own for the
	// judge. An ask is not in the log, so like a seat's Connected it is not
	// the store's to know: the gateway fills it, and ReadRing and View never
	// do.
	ReopenAsks []string `json:"reopen_asks,omitempty"`
	// LastToSubmit is set for a judge when every other position of the judge's
	// panel has submitted and the judge has not (7.13), a checklist by marking
	// every element. It says nothing of what the others gave.
	LastToSubmit bool `json:"last_to_submit,omitempty"`
	// ReopenedPanel is set for a judge whose input was reopened with the whole
	// panel's and not alone (7.14), for the wording of the message. The state
	// does not keep the difference: the gateway fills it, as it does ReopenAsks.
	ReopenedPanel bool `json:"reopened_panel,omitempty"`
}

// InputLocked reports whether a panel position's input for the routine is
// submitted and stands, as the view's inputs show it: a score or a checklist
// that is current and not reopened, or Done given for timed marks (7.5, 8.8).
// It is what an ask to reopen is about (7.11), and says no for a published
// routine, whose correction is the head judge's reopen of the routine (12).
func (vr *ViewRoutine) InputLocked(panel, position string) bool {
	return vr.State != RoutinePublished && vr.Inputs.stands(panel, position)
}

// stands reports whether a panel position's input is submitted and not
// reopened (see InputLocked).
func (in *RoutineInputs) stands(panel, position string) bool {
	if in == nil {
		return false
	}
	for _, s := range in.Scores {
		if s.Panel == panel && s.Position == position && !s.Reopened && s.Superseded == "" {
			return true
		}
	}
	for _, c := range in.Checklists {
		if c.Panel == panel && c.Position == position && !c.Reopened && c.Superseded == "" {
			return true
		}
	}
	for _, d := range in.Dones {
		if d.Panel == panel && d.Position == position {
			return true
		}
	}
	return false
}

// lastToSubmit reports whether a position is the one its panel waits for
// (7.13): its own input does not stand, and that of every other position of the
// panel does. A checklist is in once every element is marked, a reopened one's
// too (9.2). A panel of one position has no last judge, and the head judge's
// own optional score (11.11) is not counted. A checklist with no valid
// declaration is submitted by nobody (9.4), so nobody is its last.
func (c *Calculation) lastToSubmit(a Assignment) bool {
	in := func(pos int) bool {
		return c.Inputs.stands(a.Panel, itoa(pos)) || c.allMarked(a.Panel, itoa(pos))
	}
	size := c.Layout.Sizes[a.Panel]
	if size < 2 || in(a.Position) {
		return false
	}
	for pos := 1; pos <= size; pos++ {
		if pos != a.Position && !in(pos) {
			return false
		}
	}
	return true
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
	// LastPartner is the same for the other routine of the pair that one was
	// half of, once both are published (23.5).
	LastPartner *Comparison `json:"last_partner,omitempty"`
	// Status is the competition's status (paused, running).
	Status string `json:"status,omitempty"`
	// Theme is the competition's theme, which every application keeps to
	// (2.1, 20.6).
	Theme string `json:"theme,omitempty"`
	// ScoreUndo is the undo window in milliseconds: how long a judge's device
	// holds a score after Submit before sending it (7.10). 0 is no hold.
	ScoreUndo int64 `json:"score_undo_ms"`
	// Advance is the ring's pending auto-advance (5.8, 5.12), for the head
	// judge and organizer: set while the ring is about to move on by itself
	// from its published current routine. Like a seat's Connected it is not
	// the store's to know: the gateway fills it from the ring runtime.
	Advance   *ViewAdvance `json:"advance,omitempty"`
	Seats     []ViewSeat   `json:"seats,omitempty"`
	NextEvent *ViewEvent   `json:"next_event,omitempty"`
	HasNext   bool         `json:"has_next"`
	// RunningOrder is the ring's whole order, the withdrawn entries in their
	// places (5.13), for the head judge and the organizer, whose screens show it; a judge's and the timekeeper's
	// views have none.
	RunningOrder []ViewOrder `json:"running_order,omitempty"`
	// OrderEvents names the events of the running order, in the order they
	// run, so that it can be shown under event headings. Names are sent
	// once per event rather than on every row: a long day's order is
	// hundreds of rows.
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
	// Withdrawn marks an entry that is only shown: it cannot be called, and
	// "next" passes it (5.13).
	Withdrawn bool `json:"withdrawn,omitempty"`
	// Pairable says that the head judge may pair the ring's current entry
	// with this one now (23.1): pair.form would accept it as the partner.
	// It is set only for the viewers who are told Pairing.
	Pairable bool `json:"pairable,omitempty"`
}

// BuildRingView builds the ring view for a viewer: ReadRing, then View.
// Whoever builds it for more than one viewer of the same state reads once.
func (m *Model) BuildRingView(q DB, ringID string, v Viewer) (*RingView, error) {
	s, err := m.ReadRing(q, ringID)
	if err != nil {
		return nil, err
	}
	return s.View(v), nil
}

// RingState is what a ring's views are made from: everything they take from
// the store, which is the same whoever looks. The view is built for each of
// a ring's seats after every command, and built one by one a dozen seats
// asked the same fifty queries a dozen times (22.2): ReadRing asks them once,
// and View makes a viewer's view of what was read without asking anything.
//
// It holds every position's inputs, and View is what keeps a judge to the
// judge's own (judging is independent, 8.10). Nothing in it changes once it is
// read: a view has slices of its own where something is filled in afterwards
// (the seats' connections, the order's pairable entries) and shares the rest,
// which is therefore not to be changed in a view either.
type RingState struct {
	ring          Ring
	cursor        Cursor
	status, theme string
	scoreUndo     time.Duration
	pair          *Pair
	current       []ringRoutine
	// event is the current event, nil with no routine on the floor; def and
	// layout are its ruleset's, and seats, last and limits are read with it.
	event  *Event
	def    *ruleset.Definition
	layout *Layout
	seats  []Seat
	last   *lastPublished
	limits []string
	// The running order as every viewer sees it. pairing says whether the
	// current entry may take a partner, and pairable which entries it may
	// take (nil when none), for the viewers who are told.
	order       []ViewOrder
	orderEvents []ViewOrderEvent
	pairing     bool
	pairable    []bool
	hasNext     bool
	nextEvent   *ViewEvent
}

// ringRoutine is a current routine as it was read, for every viewer.
type ringRoutine struct {
	entry      string
	calc       *Calculation
	competitor *Competitor
	routine    *Routine
	published  *ResultRecord
	timedBy    *ViewTimedBy
	problems   []Problem
}

// ReadRing reads what the views of a ring are made from.
func (m *Model) ReadRing(q DB, ringID string) (*RingState, error) {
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
	s := &RingState{ring: *ring, cursor: *cur, scoreUndo: DefaultScoreUndo}
	if comp, _ := GetCompetition(q); comp != nil {
		s.status, s.theme, s.scoreUndo = comp.Status, comp.Theme, ScoreUndoOf(comp.Settings)
	}
	current, err := CurrentEntries(q, ringID)
	if err != nil {
		return nil, err
	}
	if cur.PairID != "" {
		s.pair, _ = GetPair(q, cur.PairID)
	}
	for _, id := range current {
		rr, err := m.readRoutine(q, id)
		if err != nil {
			return nil, err
		}
		if s.event == nil {
			s.event = rr.calc.Event
		}
		s.current = append(s.current, rr)
	}
	// What the current event's ruleset and layout say, the seats under that
	// layout, and the routine the judges compare their own input with.
	if s.event != nil {
		s.def, _ = m.rulesets.Get(q, s.event.Ruleset)
		if s.layout, err = LayoutFor(q, m.rulesets, ringID, s.event.Ruleset); err != nil {
			return nil, err
		}
		if s.last, err = m.readLastPublished(q, ringID); err != nil {
			return nil, err
		}
		if s.seats, err = ListSeats(q, ringID); err != nil {
			return nil, err
		}
		if s.def != nil {
			s.pairing = s.def.Pairing && s.event.PairingAllowed && cur.PairID == ""
			for _, tl := range s.def.Result.TimeLimits {
				if len(tl.StyleGroups) == 0 || slices.Contains(tl.StyleGroups, s.def.StyleGroupOf(s.event.Style)) {
					s.limits = append(s.limits, describeLimit(tl))
				}
			}
		}
	}
	// The order comes with the states and names of all of it: a ring has some
	// hundreds of entries (22.2).
	whole, err := wholeOrder(q, ringID)
	if err != nil {
		return nil, err
	}
	// The ring moves among the active ones; the withdrawn are only shown (5.13).
	order := activeOf(whole)
	i, onFloor, err := StandsAt(q, order, cur)
	if err != nil {
		return nil, err
	}
	skip, err := passedOver(q, cur)
	if err != nil {
		return nil, err
	}
	// The current entry can take a partner while pairing is open and its own
	// routine is unpublished (23.1).
	if s.pairing && onFloor && order[i].State != RoutinePublished {
		s.pairable = make([]bool, len(whole))
	}
	for j, o := range whole {
		current, withdrawn := onFloor && o.Entry.ID == cur.EntryID, o.Entry.Status != StatusActive
		s.order = append(s.order, ViewOrder{Entry: o.Entry.ID, Event: o.Event.ID, Competitor: o.Competitor, State: o.State, Current: current, Withdrawn: withdrawn})
		if n := len(s.orderEvents); n == 0 || s.orderEvents[n-1].ID != o.Event.ID {
			s.orderEvents = append(s.orderEvents, ViewOrderEvent{ID: o.Event.ID, Name: o.Event.Name})
		}
		if s.pairable != nil {
			s.pairable[j] = !current && !withdrawn && o.State != RoutinePublished && pairableEvents(order[i].Event, o.Event)
		}
	}
	if j := nextInOrder(order, i, skip); j >= 0 {
		s.hasNext = true
		if next := order[j].Event; s.event != nil && next.ID != s.event.ID {
			s.nextEvent = viewEvent(&next)
		}
	}
	return s, nil
}

// readRoutine reads a current routine for every viewer.
func (m *Model) readRoutine(q DB, entryID string) (ringRoutine, error) {
	rr := ringRoutine{entry: entryID}
	var err error
	if rr.calc, err = m.Calculate(q, entryID); err != nil {
		return rr, err
	}
	if rr.competitor, err = GetCompetitor(q, rr.calc.Entry.CompetitorID); err != nil {
		return rr, err
	}
	if rr.routine, err = GetRoutine(q, entryID); err != nil {
		return rr, err
	}
	if rr.routine.State == RoutinePublished {
		rr.published, _ = LatestResult(q, entryID)
	}
	if rr.timedBy, err = timedBy(q, rr.calc.Timer); err != nil {
		return rr, err
	}
	rr.problems, _ = PublishProblems(q, rr.calc)
	return rr, nil
}

// View is the ring as a viewer sees it. It reads nothing.
func (s *RingState) View(v Viewer) *RingView {
	view := &RingView{Ring: s.ring, Cursor: s.cursor, Status: s.status, Theme: s.theme, ScoreUndo: s.scoreUndo.Milliseconds(), Pair: s.pair, HasNext: s.hasNext}
	if v.Seat != nil {
		seat := *v.Seat
		view.Seat = &seat
	}
	for i := range s.current {
		view.Current = append(view.Current, s.current[i].view(v, s.pair))
	}
	head := v.Organizer || (v.Seat != nil && v.Seat.Kind == SeatHead)
	// The viewer's position and the seats' positions under the current
	// event's layout.
	if s.event != nil {
		if v.Seat != nil && v.Seat.Kind == SeatJudge {
			a := s.layout.Assignments[v.Seat.Number]
			if a.Standby() {
				view.Position = "standby"
			} else {
				view.Position = a.String()
				if s.def != nil {
					if p := s.def.Panel(a.Panel); p != nil {
						view.Input = p.Input
						vp := viewPanel(s.def, p)
						view.Panel = &vp
					}
				}
			}
			if view.LastPublished = s.last.comparison(v.Seat); view.LastPublished != nil {
				view.LastPartner = s.last.partner.comparison(v.Seat)
			}
		}
		if s.def != nil && head {
			view.Panels = viewPanels(s.def)
			view.Pairing = s.pairing
			view.AdjustmentIncrement = s.def.Result.Adjustments.Increment.String()
		}
		view.TimeLimits = slices.Clone(s.limits)
		if head {
			submitted := submittedPositions(s.current)
			for _, seat := range s.seats {
				vs := ViewSeat{Seat: seat}
				if seat.Kind == SeatJudge {
					a := s.layout.Assignments[seat.Number]
					vs.Position = a.String()
					vs.Submitted = submitted[a.String()]
				}
				view.Seats = append(view.Seats, vs)
			}
		}
	}
	// The order is for the screens that show it, the head judge's and the
	// organizer's. It is nine tenths of the view for a ring of some hundreds
	// of entries, and a timer's start sent it to every seat of the ring.
	if head {
		view.RunningOrder, view.OrderEvents = slices.Clone(s.order), slices.Clone(s.orderEvents)
		if view.Pairing && s.pairable != nil {
			for j := range view.RunningOrder {
				view.RunningOrder[j].Pairable = s.pairable[j]
			}
		}
	}
	if s.nextEvent != nil {
		next := *s.nextEvent
		view.NextEvent = &next
	}
	return view
}

// view is the routine for the viewer, with a judge's inputs kept to the
// judge's own position (independent judging).
func (rr *ringRoutine) view(v Viewer, pair *Pair) ViewRoutine {
	calc, r := rr.calc, rr.routine
	vr := ViewRoutine{Entry: rr.entry, State: r.State, Review: r.Review, Declared: calc.Entry.Declared, Timer: calc.Timer, Time: calc.Time,
		Event: *viewEvent(calc.Event), Published: rr.published}
	if rr.competitor != nil {
		vr.Competitor = viewCompetitor(rr.competitor)
	}
	if pair != nil {
		vr.Floor = pair.Position(rr.entry)
	}
	if calc.Result.DeclarationProblem != nil {
		vr.NoDeclaration = calc.Result.DeclarationProblem.Error()
	}
	// A judge's screen says nothing of who timed.
	if v.Organizer || (v.Seat != nil && v.Seat.Kind != SeatJudge) {
		vr.TimedBy = rr.timedBy
	}
	switch {
	case v.Organizer, v.Seat != nil && v.Seat.Kind == SeatHead:
		vr.Inputs = calc.Inputs
		vr.Result = calc.Final()
		vr.Components = componentValues(calc)
		vr.Missing = calc.Result.Missing
		vr.Explanation = calc.Result.Explain(calc.Def)
		vr.Problems = rr.problems
		vr.MarkTimelines = markTimelines(calc)
		vr.TimeDeductions = timeDeductions(calc.Inputs)
		vr.Declaration = viewElements(calc.Result.Declaration, checklistPanel(calc.Def))
	case v.Seat != nil && v.Seat.Kind == SeatJudge:
		a := calc.Layout.Assignments[v.Seat.Number]
		if !a.Standby() {
			vr.Inputs = ownInputs(calc.Inputs, a)
			vr.MarkTimelines = ownMarkTimelines(calc, a)
			vr.Hint = hintFor(calc.Def, a.Panel, calc.Event.Labels)
			// From every position's inputs: the view holds the judge's own only.
			vr.LastToSubmit = r.State != RoutinePublished && calc.lastToSubmit(a)
			if p := calc.Def.Panel(a.Panel); p != nil && p.Input == "checklist" {
				vr.Declaration = viewElements(calc.Result.Declaration, p)
			}
		}
	}
	return vr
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
// routine(s): a score, Done, or a checklist with every element marked (11.2).
func submittedPositions(routines []ringRoutine) map[string]bool {
	out := map[string]bool{}
	for _, r := range routines {
		in := r.calc.Inputs
		for _, s := range in.Scores {
			out[s.Panel+s.Position] = true
		}
		for _, d := range in.Dones {
			out[d.Panel+d.Position] = true
		}
		for _, c := range in.Checklists {
			if !c.Reopened || r.calc.allMarked(c.Panel, c.Position) {
				out[c.Panel+c.Position] = true
			}
		}
		for _, d := range in.ChecklistDrafts {
			if r.calc.allMarked(d.Panel, d.Position) {
				out[d.Panel+d.Position] = true
			}
		}
	}
	return out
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
	// Live is what the panels have decided so far on the routine, where the
	// organizer has the display show it (14.11).
	Live *DisplayProgress `json:"live,omitempty"`
}

// DisplayProgress is a routine on the floor as its panels stand at this moment
// (14.11): the deductions that stand so far on a timed-marks panel, the
// judges' agreed ones and the head judge's, and the declared elements of the
// checklist panel with what is already decided of each. Either is there only
// when the organizer's setting asks for it.
type DisplayProgress struct {
	Deductions []DisplayDeduction `json:"deductions,omitempty"`
	Elements   []DisplayElement   `json:"elements,omitempty"`
}

// DisplayElement is one declared element on the display, in performance
// order: Outcome is "confirmed" or "failed" once the judges still marking can
// no longer change it, and empty until then.
type DisplayElement struct {
	Section     int    `json:"section"`
	Combination int    `json:"combination"`
	Code        string `json:"code"`
	Class       string `json:"class"`
	Outcome     string `json:"outcome,omitempty"`
}

// DisplayResult is a queued result with what the display shows of it.
type DisplayResult struct {
	QueuedResult
	Competitor ViewCompetitor `json:"competitor"`
	Event      string         `json:"event"`
	// Ruleset is the one the result was published under, which says how it is
	// shown: the routine on the floor can by then be of another event (14.3).
	Ruleset    RulesetRef        `json:"ruleset"`
	Value      string            `json:"value"`
	Components map[string]string `json:"components"`
	Status     string            `json:"status"`
	// Deductions are the deductions that counted on a panel's score, the
	// judges' and the head judge's alike, and Adjustments the head judge's
	// adjustments of the result (14.3), on a ring's display only.
	Deductions  []DisplayDeduction `json:"deductions,omitempty"`
	Adjustments []DisplayDeduction `json:"adjustments,omitempty"`
	// Scores are the judges' scores of every panel that takes scores, unless
	// the organizer has the display list none, without the positions they
	// came from: in an order that tells nothing of them, unless the organizer
	// has them in panel order (14.3, 14.10).
	Scores []DisplayScore `json:"scores,omitempty"`
	// Rank is the entry's rank in its event as the standings are now, and Tied
	// whether it shares it, where the organizer's setting and the ruleset's
	// display both show a rank (14.3, 14.10); 0 otherwise.
	Rank int  `json:"rank,omitempty"`
	Tied bool `json:"tied,omitempty"`
}

// DisplayScore is one judge's score on a published result, at the places of
// its panel's increment. Dropped marks a score the panel's rule left out of
// its mean, a highest or a lowest (10.4).
type DisplayScore struct {
	Panel   string `json:"panel"`
	Value   string `json:"value"`
	Dropped bool   `json:"dropped,omitempty"`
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

// publishedCalculation computes again the calculation a published result came
// from. A result does not record its inputs apart from its explanation, so
// what a screen lists of them is computed from the routine's inputs, which
// stand as they were published until the routine is reopened: a result that
// is no longer the routine's official one, or whose value the inputs no
// longer give, has none, rather than detail it may not have had.
func (m *Model) publishedCalculation(q DB, rec *ResultRecord) *Calculation {
	if rec == nil || rec.Status != ResultOfficial {
		return nil
	}
	if r, _ := GetRoutine(q, rec.EntryID); r == nil || r.State != RoutinePublished {
		return nil
	}
	if latest, _ := LatestResult(q, rec.EntryID); latest == nil || latest.ID != rec.ID {
		return nil
	}
	calc, err := m.Calculate(q, rec.EntryID)
	if err != nil || calc == nil || calc.Result == nil || calc.Final() != rec.Value {
		return nil
	}
	return calc
}

// publishedCalculations is publishedCalculation for the latest result of
// every routine of an event, in the entries' order and without those it has
// nothing for. It asks once for the event. The timers are not read: no
// calculation it returns has one, nor an assessment of the time.
func (m *Model) publishedCalculations(q DB, ev *Event) ([]*Calculation, error) {
	results, err := eventResults(q, ev.ID)
	if err != nil || len(results) == 0 {
		return nil, err
	}
	def, _ := m.rulesets.Get(q, ev.Ruleset)
	if def == nil {
		return nil, nil // a ruleset that does not load costs its own events' detail only
	}
	layout, err := LayoutFor(q, m.rulesets, ev.RingID, ev.Ruleset)
	if err != nil {
		return nil, err
	}
	entries, err := ListEntries(q, ev.ID)
	if err != nil {
		return nil, err
	}
	states, err := queryMap(q, "SELECT entry_id, state FROM routines WHERE "+ofEvent, ev.ID)
	if err != nil {
		return nil, err
	}
	inputs, err := eventInputs(q, ev.ID)
	if err != nil {
		return nil, err
	}
	var out []*Calculation
	for i := range entries {
		e := &entries[i]
		rec, ok := results[e.ID]
		if !ok || rec.Status != ResultOfficial || states[e.ID] != RoutinePublished {
			continue
		}
		calc := &Calculation{Entry: e, Event: ev, Def: def, Layout: layout, Inputs: inputs[e.ID]}
		if calc.Inputs == nil {
			calc.Inputs = &RoutineInputs{}
		}
		if err := calc.compute(); err != nil || calc.Final() != rec.Value {
			continue
		}
		out = append(out, calc)
	}
	return out, nil
}

// countedAgainst lists the deductions that counted on a panel's score of a
// published result and, apart from them, the head judge's adjustments of the
// result (14.3); none without a calculation.
func countedAgainst(calc *Calculation) (deductions, adjustments []DisplayDeduction) {
	if calc == nil {
		return nil, nil
	}
	return panelDeductions(calc), resultAdjustments(calc)
}

// panelDeductions lists the deductions that count on the timed-marks panels
// of a calculation as it stands, in the order they occurred: each group of
// marks that stands by its judges' agreement, by its earliest mark in the
// engine's own order of marks (design §4.3), whichever panel it is of and
// whenever its marks arrived. The codes the head judge applied that count on
// a panel (11.3) belong to no moment of the routine, and follow in the order
// they were applied. Each is listed with what it took off its panel, and one
// that took nothing, its code having reached its limit for the routine, is
// left out, so that the list adds up to what the panel lost; the head judge
// sees those as well (markTimeline).
func panelDeductions(calc *Calculation) []DisplayDeduction {
	type standing struct {
		panel string
		group engine.MarkGroup
	}
	var agreed []standing
	var head []DisplayDeduction
	for _, p := range calc.Def.Panels {
		c := calc.Result.Components[p.ID]
		if c == nil || c.Marks == nil {
			continue
		}
		for _, g := range c.Marks.Groups {
			if g.Stands && !g.Refused() {
				agreed = append(agreed, standing{p.ID, g})
			}
		}
		for _, h := range c.Marks.HeadJudge {
			if !h.Refused() {
				head = append(head, DisplayDeduction{Panel: p.ID, Code: string(h.Code), Value: h.Counted.String()})
			}
		}
	}
	// A panel's groups are in order already; this places two panels' among
	// one another and leaves one panel's as they are.
	slices.SortStableFunc(agreed, func(a, b standing) int {
		switch first, other := a.group.Marks[0], b.group.Marks[0]; {
		case first.At.Before(other.At):
			return -1
		case other.At.Before(first.At):
			return 1
		}
		return 0
	})
	var deductions []DisplayDeduction
	for _, d := range agreed {
		deductions = append(deductions, DisplayDeduction{Panel: d.panel, Code: string(d.group.Code), Value: d.group.Counted.String()})
	}
	return append(deductions, head...)
}

// resultAdjustments lists the head judge's adjustments of the result. A code
// that counts on a panel is that panel's deduction, which panelDeductions
// lists; what is left is taken off, or added to, the result (11.3).
func resultAdjustments(calc *Calculation) []DisplayDeduction {
	var adjustments []DisplayDeduction
	for _, a := range calc.Result.Adjustments {
		if a.Panel != "" {
			continue
		}
		adjustments = append(adjustments, DisplayDeduction{Code: string(a.Code), Value: a.Value.String(), Reason: a.Reason})
	}
	return adjustments
}

// displaySalt keys the order in which a result's scores are listed. It is
// made when the program starts and kept nowhere, so the order of one result
// holds from one build of the view to the next, and nobody can work a judge's
// position out of it from what a display is sent.
var displaySalt = func() []byte {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}()

// displayScores lists the judges' scores of every panel that takes scores,
// in the definition's panel order (14.3), the head judge's own among them
// (11.11), each marked when the panel's rule dropped it from the mean. In
// order they follow the panel positions, the head judge's last; shuffled,
// each result has an order of its own that says nothing of the positions
// (14.10).
func displayScores(calc *Calculation, resultID string, shuffle bool) []DisplayScore {
	type listed struct {
		engine.Score
		dropped bool
	}
	var out []DisplayScore
	for i := range calc.Def.Panels {
		p := &calc.Def.Panels[i]
		c := calc.Result.Components[p.ID]
		if p.Input != ruleset.InputScore || c == nil || c.Scores == nil {
			continue
		}
		places := incrementPlaces(p)
		var scores []listed
		for _, s := range c.Scores.Kept {
			scores = append(scores, listed{Score: s})
		}
		for _, s := range slices.Concat(c.Scores.DroppedLow, c.Scores.DroppedHigh) {
			scores = append(scores, listed{Score: s, dropped: true})
		}
		key := func(s listed) string {
			h := sha256.New()
			h.Write(displaySalt)
			h.Write([]byte(resultID + "\x00" + p.ID + "\x00" + s.Position.String()))
			return string(h.Sum(nil))
		}
		slices.SortFunc(scores, func(a, b listed) int {
			if shuffle {
				return strings.Compare(key(a), key(b))
			}
			switch {
			case a.Position.Less(b.Position):
				return -1
			case b.Position.Less(a.Position):
				return 1
			}
			return 0
		})
		for _, s := range scores {
			out = append(out, DisplayScore{Panel: p.ID, Value: s.Value.StringFixed(places), Dropped: s.dropped})
		}
	}
	return out
}

// displayLive says where the panels stand on a routine on the floor, as far
// as the organizer has the display show it (14.11): nil when there is nothing
// to show yet.
func (m *Model) displayLive(q DB, entryID string, opts DisplayOptions) *DisplayProgress {
	calc, err := m.Calculate(q, entryID)
	if err != nil || calc == nil || calc.Result == nil {
		return nil
	}
	live := &DisplayProgress{}
	if opts.LiveDeductions {
		live.Deductions = panelDeductions(calc)
	}
	if opts.LiveDifficulty {
		live.Elements = liveElements(calc)
	}
	if len(live.Deductions) == 0 && len(live.Elements) == 0 {
		return nil
	}
	return live
}

// liveElements lists the declared elements of a routine with what the
// checklist panel has decided of each so far, from the checklists submitted
// and the ones being marked (14.11). The rule is the engine's.
func liveElements(calc *Calculation) []DisplayElement {
	decl, p := calc.Result.Declaration, checklistPanel(calc.Def)
	if decl == nil || p == nil {
		return nil
	}
	size := p.DefaultSize
	if n, ok := calc.Layout.Sizes[p.ID]; ok {
		size = n
	}
	submitted, drafts := calc.checklists(p.ID)
	outcomes, err := engine.LiveElements(p, decl, size, submitted, drafts)
	if err != nil {
		return nil
	}
	out := make([]DisplayElement, 0, len(decl.Elements))
	for i, e := range decl.Elements {
		out = append(out, DisplayElement{Section: e.Section, Combination: e.Combination, Code: string(e.Code), Class: e.Class, Outcome: string(outcomes[i])})
	}
	return out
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
// It is kept out of the results view on purpose. It reads every input of the
// competition, and the view is rebuilt whenever anything was accepted; this is
// asked for only by an organizer looking at the standings. What it needs of an
// event's entries it asks for once for the event: entry by entry it was some
// fourteen queries each, a second late in the day.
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
			calcs, err := m.publishedCalculations(q, &ev)
			if err != nil {
				return nil, err
			}
			for _, calc := range calcs {
				if calc.Entry.Status != StatusActive {
					continue
				}
				ds, as := countedAgainst(calc)
				if len(ds) > 0 || len(as) > 0 {
					out[calc.Entry.ID] = StandingDeductions{Deductions: ds, Adjustments: as}
				}
			}
		}
	}
	return out, nil
}

// The organizer's settings for the displays (14.10).
const (
	// SettingDisplayResultSeconds is how long a result shows (14.3).
	SettingDisplayResultSeconds = "display_result_seconds"
	DefaultDisplayResultTime    = 20 * time.Second
	// SettingDisplayLanguage is the public display's language (20.5).
	SettingDisplayLanguage = "display_language"
	// SettingDisplayShowTimer puts the running time of the routine on the
	// floor on the ring's display (6.1). Off unless the organizer sets it.
	SettingDisplayShowTimer = "display_show_timer"
	// SettingDisplayShowScores lists a result's judges' scores on the result
	// screen (14.3). On unless the organizer turns it off.
	SettingDisplayShowScores = "display_show_scores"
	// SettingDisplayRandomizeScores lists them in an order that tells nothing
	// of the positions they came from (14.3). On unless the organizer turns
	// it off.
	SettingDisplayRandomizeScores = "display_randomize_scores"
	// SettingDisplayShowRank puts the competitor's rank on the result screen
	// (14.3). On unless the organizer turns it off.
	SettingDisplayShowRank = "display_show_rank"
	// SettingDisplayLiveDeductions and SettingDisplayLiveDifficulty show, of
	// the routine on the floor, the deductions that stand so far and the
	// declared elements as the panel decides them (14.11). Off unless set.
	SettingDisplayLiveDeductions = "display_live_deductions"
	SettingDisplayLiveDifficulty = "display_live_difficulty"
)

// DisplayOptions is what the organizer has set for the displays (14.10).
type DisplayOptions struct {
	Language        string
	ResultTime      time.Duration
	ShowScores      bool
	RandomizeScores bool
	ShowRank        bool
	ShowTimer       bool
	LiveDeductions  bool
	LiveDifficulty  bool
}

// DisplayOptionsOf reads the displays' options from the competition's
// settings, each with its default where it is not set or not of its kind:
// the language (20.5), English; how long a result shows (14.3),
// DefaultDisplayResultTime unless set to more than nothing; the judges'
// scores, their random order and the rank on the result screen, on; the
// running time and the live deductions and difficulty, off.
func DisplayOptionsOf(s Settings) DisplayOptions {
	o := DisplayOptions{Language: "en", ResultTime: DefaultDisplayResultTime, ShowScores: true, RandomizeScores: true, ShowRank: true}
	if lang, ok := s[SettingDisplayLanguage].(string); ok && lang != "" {
		o.Language = lang
	}
	if secs, ok := s[SettingDisplayResultSeconds].(float64); ok && secs > 0 {
		o.ResultTime = time.Duration(secs * float64(time.Second))
	}
	for key, option := range map[string]*bool{
		SettingDisplayShowScores: &o.ShowScores, SettingDisplayRandomizeScores: &o.RandomizeScores,
		SettingDisplayShowRank: &o.ShowRank, SettingDisplayShowTimer: &o.ShowTimer,
		SettingDisplayLiveDeductions: &o.LiveDeductions, SettingDisplayLiveDifficulty: &o.LiveDifficulty,
	} {
		if b, ok := s[key].(bool); ok {
			*option = b
		}
	}
	return o
}

// DisplayShows says whether a command of a kind can change what its ring's
// display shows, with the displays' options as they are (22.2;
// display-refresh-design.md §3). It is false only for a routine's inputs,
// which are nearly every command of a day, and only where the options keep
// that family of input off the display:
//
//   - the timer's taps show with the running time (14.10);
//   - marks and the head judge's adjustments show with the live deductions
//     (14.11), and checklists with the live difficulty;
//   - a panel cleared shows with either;
//   - a score shows on no display before its routine is published (14.3), and
//     neither do a Done and a reopened position: they say how far a panel is
//     and change nothing of what it has decided, since a reopened position
//     keeps its score until a new one comes, and its checklist's marks begin
//     as what it had submitted.
//
// The routine's state need not be asked: every one of these is refused for a
// published routine. The rule is by the kind and not by what one command
// changed: an adjustment with a value is not listed with the live deductions
// and one with a code is, and both follow the option. The kinds are named one
// by one because a prefix is no family: marks.done is not a mark, and the two
// panel kinds differ. Every other kind is shown, and so is a kind that is
// added later: a display built for nothing costs a little work, and one that
// is not built shows what is no longer so until its ring's next change. A
// display that came to show a panel's progress would have to be built for a
// Done and a reopened position.
//
// Whoever passes a display over by this must have options no older than the
// command (see the gateway's onCommit).
func DisplayShows(kind string, o DisplayOptions) bool {
	switch kind {
	case "score.submit", "marks.done", "panel.reopen":
		return false
	case "timer.start", "timer.stop", "timer.reset":
		return o.ShowTimer
	case "mark.add", "mark.code", "mark.remove", "adjustment.add", "adjustment.remove":
		return o.LiveDeductions
	case "checklist.mark", "checklist.submit":
		return o.LiveDifficulty
	case "panel.clear":
		return o.LiveDeductions || o.LiveDifficulty
	}
	return true
}

// displayResults builds results as a display shows them. What it takes from
// the store it reads once for the view it builds: an entry, its competitor,
// its event and its results, the calculation a result came from, and an
// event's standings, for the rank of each of its results and for the standings
// mode. A ring's last result is as a rule the one its queue holds too, and
// read for each it cost every command of the ring the same twenty queries
// twice (22.2). Nothing it has read is changed: a result is made of copies.
type displayResults struct {
	m           *Model
	q           DB
	opts        DisplayOptions
	ranked      map[string]*EventStandings
	entries     map[string]*Entry
	competitors map[string]*Competitor
	events      map[string]*Event
	results     map[string][]ResultRecord // by entry, oldest first
	calcs       map[string]*Calculation   // by result
}

func (m *Model) newDisplayResults(q DB, opts DisplayOptions) *displayResults {
	return &displayResults{m: m, q: q, opts: opts, ranked: map[string]*EventStandings{}, entries: map[string]*Entry{},
		competitors: map[string]*Competitor{}, events: map[string]*Event{}, results: map[string][]ResultRecord{}, calcs: map[string]*Calculation{}}
}

// readOnce reads a record the first time it is asked for and keeps it, nil
// for one there is none of. A read that failed is not kept.
func readOnce[T any](kept map[string]T, id string, read func(DB, string) (T, error), q DB) (T, error) {
	if x, ok := kept[id]; ok {
		return x, nil
	}
	x, err := read(q, id)
	if err == nil {
		kept[id] = x
	}
	return x, err
}

func (b *displayResults) entry(id string) (*Entry, error) {
	return readOnce(b.entries, id, GetEntry, b.q)
}

func (b *displayResults) competitor(id string) (*Competitor, error) {
	return readOnce(b.competitors, id, GetCompetitor, b.q)
}

func (b *displayResults) event(id string) (*Event, error) {
	return readOnce(b.events, id, GetEvent, b.q)
}

// resultsOf are a routine's results, oldest first.
func (b *displayResults) resultsOf(entryID string) ([]ResultRecord, error) {
	return readOnce(b.results, entryID, ListResults, b.q)
}

// calculation is publishedCalculation, worked out once for a result.
func (b *displayResults) calculation(rec *ResultRecord) *Calculation {
	calc, _ := readOnce(b.calcs, rec.ID, func(q DB, _ string) (*Calculation, error) {
		return b.m.publishedCalculation(q, rec), nil
	}, b.q)
	return calc
}

func (b *displayResults) standings(eventID string) (*EventStandings, error) {
	if es, ok := b.ranked[eventID]; ok {
		return es, nil
	}
	ev, err := b.event(eventID)
	if err != nil || ev == nil {
		return nil, err
	}
	es, err := b.m.EventStandings(b.q, ev, nil)
	if err != nil {
		return nil, err
	}
	b.ranked[eventID] = es
	return es, nil
}

// named adds to a result its competitor and its event's name.
func (b *displayResults) named(dr *DisplayResult) {
	if entry, _ := b.entry(dr.EntryID); entry != nil {
		if comp, _ := b.competitor(entry.CompetitorID); comp != nil {
			dr.Competitor = viewCompetitor(comp)
		}
		if ev, _ := b.event(entry.EventID); ev != nil {
			dr.Event = ev.Name
		}
	}
}

// detail adds to a result what the display shows beside its value.
func (b *displayResults) detail(dr *DisplayResult, rec *ResultRecord) error {
	calc := b.calculation(rec)
	if calc == nil {
		return nil
	}
	dr.Deductions, dr.Adjustments = panelDeductions(calc), resultAdjustments(calc)
	if b.opts.ShowScores {
		dr.Scores = displayScores(calc, rec.ID, b.opts.RandomizeScores)
	}
	if b.opts.ShowRank && slices.Contains(calc.Def.Presentation.Display.Show, ruleset.DisplayRank) {
		es, err := b.standings(calc.Event.ID)
		if err != nil {
			return err
		}
		if es != nil {
			for _, s := range es.Ranked {
				if s.Result == rec.ID {
					dr.Rank, dr.Tied = s.Rank, s.Tied
				}
			}
		}
	}
	return nil
}

// latest is a routine's latest result as the display shows it, nil when it
// has none.
func (b *displayResults) latest(entryID string) (*DisplayResult, error) {
	recs, _ := b.resultsOf(entryID)
	if len(recs) == 0 {
		return nil, nil
	}
	rec := &recs[len(recs)-1]
	dr := DisplayResult{QueuedResult: QueuedResult{ResultID: rec.ID, EntryID: rec.EntryID, Published: rec.PublishedWall},
		Ruleset: rec.Ruleset, Value: rec.Value, Components: rec.Components, Status: rec.Status}
	b.named(&dr)
	if err := b.detail(&dr, rec); err != nil {
		return nil, err
	}
	return &dr, nil
}

// queued is a result of a display's queue with what is shown of it.
func (b *displayResults) queued(qr QueuedResult) (DisplayResult, error) {
	dr := DisplayResult{QueuedResult: qr}
	b.named(&dr)
	recs, _ := b.resultsOf(qr.EntryID)
	for i := range recs {
		if rec := &recs[i]; rec.ID == qr.ResultID {
			dr.Ruleset, dr.Value, dr.Components, dr.Status = rec.Ruleset, rec.Value, rec.Components, rec.Status
			if err := b.detail(&dr, rec); err != nil {
				return dr, err
			}
		}
	}
	return dr, nil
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
	comp, _ := GetCompetition(q)
	opts := DisplayOptionsOf(nil)
	if comp != nil {
		opts = DisplayOptionsOf(comp.Settings)
	}
	results := m.newDisplayResults(q, opts)
	view, err := results.ring(*ring)
	if err != nil {
		return nil, err
	}
	if comp != nil {
		view.Competition, view.Theme = comp.Name, comp.Theme
	}
	view.Language, view.ResultTime = opts.Language, opts.ResultTime
	queue, err := DisplayQueue(q, ringID)
	if err != nil {
		return nil, err
	}
	// Every build carries the whole queue, so only what can still be shown.
	for _, qr := range StillToShow(queue, opts.ResultTime) {
		dr, err := results.queued(qr)
		if err != nil {
			return nil, err
		}
		view.Queue = append(view.Queue, dr)
	}
	// Standings serve the standings mode (14.5).
	{
		eventID := ""
		if view.Event != nil {
			eventID = view.Event.ID
		} else if view.LastResult != nil {
			if entry, _ := results.entry(view.LastResult.EntryID); entry != nil {
				eventID = entry.EventID
			}
		}
		if eventID != "" {
			es, err := results.standings(eventID)
			if err != nil {
				return nil, err
			}
			view.Standings = displayStandings(es)
		}
	}
	return view, nil
}

// ring is a ring's state as a display shows it: its mode, its last result and
// who is on the floor. The ring's own display adds its queue and standings to
// it; the venue board shows it as it is, for every ring.
func (b *displayResults) ring(ring Ring) (*DisplayView, error) {
	q, ringID := b.q, ring.ID
	view := &DisplayView{Ring: ring, Mode: DisplayLive}
	if mode, message, err := DisplayModeOf(q, ringID); err == nil {
		view.Mode, view.Message = mode, message
	}
	if last, err := lastRingResult(q, ringID); err == nil && last != "" {
		if view.LastResult, err = b.latest(last); err != nil {
			return nil, err
		}
	}
	current, err := CurrentEntries(q, ringID)
	if err != nil {
		return nil, err
	}
	pair, _ := ActivePair(q, ringID)
	for _, id := range current {
		entry, _ := b.entry(id)
		if entry == nil {
			continue
		}
		comp, _ := b.competitor(entry.CompetitorID)
		de := DisplayEntry{Entry: id}
		if comp != nil {
			de.Competitor = viewCompetitor(comp)
		}
		if pair != nil {
			de.Floor = pair.Position(id)
		}
		if b.opts.ShowTimer {
			de.Timer, _ = GetTimer(q, id)
		}
		if b.opts.LiveDeductions || b.opts.LiveDifficulty {
			de.Live = b.m.displayLive(q, id, b.opts)
		}
		view.Current = append(view.Current, de)
		if view.Event == nil {
			if ev, _ := b.event(entry.EventID); ev != nil {
				view.Event = viewEvent(ev)
			}
		}
	}
	return view, nil
}

// OpsRing is one ring in the operations view (19.1).
type OpsRing struct {
	Ring    Ring        `json:"ring"`
	Event   *ViewEvent  `json:"event,omitempty"`
	Current []ViewOrder `json:"current,omitempty"`
	// Behind lists the entries the ring has passed without a published
	// result, which "next" does not come to again (13.11).
	Behind    []ViewOrder   `json:"behind,omitempty"`
	Pair      bool          `json:"pair,omitempty"`
	Published int           `json:"published"`
	Total     int           `json:"total"`
	Seats     []ViewSeat    `json:"seats"`
	Standby   []Device      `json:"standby,omitempty"`
	Layouts   []*Layout     `json:"layouts,omitempty"`
	Pending   []PendingMove `json:"pending_moves,omitempty"`
	// DisplayMode and DisplayMessage are what the ring's display was set to
	// show (14.5).
	DisplayMode    string `json:"display_mode"`
	DisplayMessage string `json:"display_message,omitempty"`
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
		if or.DisplayMode, or.DisplayMessage, err = DisplayModeOf(q, r.ID); err != nil {
			return nil, err
		}
		cur, _ := GetCursor(q, r.ID)
		or.Pair = cur.PairID != ""
		current, _ := CurrentEntries(q, r.ID)
		order, _ := RunningOrder(q, r.ID)
		or.Total = len(order)
		var layout *Layout
		for _, o := range order {
			if o.State == RoutinePublished {
				or.Published++
			}
			if slices.Contains(current, o.Entry.ID) {
				or.Current = append(or.Current, ViewOrder{Entry: o.Entry.ID, Event: o.Event.ID, Competitor: o.Competitor, State: o.State, Current: true})
				if or.Event == nil {
					or.Event = viewEvent(&o.Event)
					layout, _ = LayoutFor(q, m.rulesets, r.ID, o.Event.Ruleset)
				}
			}
		}
		behind, err := leftBehind(q, order, cur, current)
		if err != nil {
			return nil, err
		}
		for _, o := range behind {
			or.Behind = append(or.Behind, ViewOrder{Entry: o.Entry.ID, Event: o.Event.ID, Competitor: o.Competitor, State: o.State})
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
