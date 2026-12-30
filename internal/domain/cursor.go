package domain

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Cursor is a ring's pointer to the entry the head judge navigated to
// (design §5), and to the active pair when one is current (§5.1). The
// entries it points at are the ring's current entries.
type Cursor struct {
	RingID  string `json:"ring"`
	EntryID string `json:"entry,omitempty"`
	PairID  string `json:"pair,omitempty"`
	// Skip is the partner just left when a pair ended, which "next" passes
	// over once (23.9).
	Skip string `json:"skip,omitempty"`
	// The order keys of the place the entry had in the ring when it went to
	// another ring, of its event and its own; read by StandsAt alone.
	leftEvent, leftEntry string
}

// GetCursor returns a ring's cursor; an empty one when the ring has not
// started.
func GetCursor(q DB, ringID string) (*Cursor, error) {
	c := &Cursor{RingID: ringID}
	err := q.QueryRow("SELECT entry_id, pair_id, skip_entry, left_event, left_entry FROM cursors WHERE ring_id=?", ringID).Scan(&c.EntryID, &c.PairID, &c.Skip, &c.leftEvent, &c.leftEntry)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	return c, err
}

// CurrentEntries returns the ring's current entries: the cursor's entry, and
// the pair's other entry when a pair is current. One that has gone to another
// ring is not among them: its routine is that ring's, under that ring's seats.
// Read in one query, since the ring view asks after every command; the CROSS
// JOINs have SQLite start from the cursor (22.2).
func CurrentEntries(q DB, ringID string) ([]string, error) {
	return queryAll(q, func(row scanner) (string, error) {
		var id string
		return id, row.Scan(&id)
	}, `SELECT e.id FROM cursors c LEFT JOIN pairs p ON p.id=c.pair_id
		CROSS JOIN entries e ON e.id IN (c.entry_id, p.entry_a, p.entry_b)
		CROSS JOIN events ev ON ev.id=e.event_id AND ev.ring_id=c.ring_id
		WHERE c.ring_id=? ORDER BY e.id=p.entry_b`, ringID)
}

// IsCurrent reports whether an entry is one of its ring's current entries.
func IsCurrent(q DB, entryID string) (bool, *Entry, error) {
	entry, err := GetEntry(q, entryID)
	if err != nil || entry == nil {
		return false, entry, err
	}
	event, err := GetEvent(q, entry.EventID)
	if err != nil || event == nil {
		return false, entry, err
	}
	cur, err := CurrentEntries(q, event.RingID)
	if err != nil {
		return false, entry, err
	}
	for _, id := range cur {
		if id == entryID {
			return true, entry, nil
		}
	}
	return false, entry, nil
}

// OrderedEntry is one place in a ring's running order: an entry and its
// event, with the state of its routine (scoring, until the routine has a
// state of its own) and its competitor's name. Whoever walks the order has
// them of every entry from the order's one read (22.2).
type OrderedEntry struct {
	Entry      Entry
	Event      Event
	State      string
	Competitor string
}

// ringEntries selects the entries of a ring's events. Its readers name the
// ring this way, and not by joining the tables, so that SQLite starts from the
// ring's few events and reaches the entries by their index; asked as a join it
// reads every entry of the competition.
const ringEntries = "FROM entries WHERE event_id IN (SELECT id FROM events WHERE ring_id=?)"

// runningOrderQuery reads the entries of a ring's events, an event at a time and
// each event's in running order, each with its routine's state and its
// competitor's name. The ring is named as in ringEntries; the routine and the
// competitor are reached from the entry by their keys.
var runningOrderQuery = "SELECT e." + strings.ReplaceAll(entryColumns, ", ", ", e.") + `, r.state, c.name
	FROM entries e LEFT JOIN routines r ON r.entry_id = e.id LEFT JOIN competitors c ON c.id = e.competitor_id
	WHERE e.event_id IN (SELECT id FROM events WHERE ring_id=?) ORDER BY e.event_id, e.ord`

// RunningOrder is the ring's active entries in order: active events in ring
// order, each with its active entries in running order (5.9).
func RunningOrder(q DB, ringID string) ([]OrderedEntry, error) {
	whole, err := wholeOrder(q, ringID)
	return activeOf(whole), err
}

// activeOf is the running order within the whole one: the entries that are not
// withdrawn.
func activeOf(whole []OrderedEntry) []OrderedEntry {
	withdrawn := func(o OrderedEntry) bool { return o.Entry.Status != StatusActive }
	if !slices.ContainsFunc(whole, withdrawn) {
		return whole
	}
	var out []OrderedEntry
	for _, o := range whole {
		if !withdrawn(o) {
			out = append(out, o)
		}
	}
	return out
}

// wholeOrder is the running order with the withdrawn entries in the places
// they had, which only the order shown to the head judge has (5.13). It asks
// twice, for the ring's events and for their entries: the entries of each
// event, the states and the names were seven queries more over the same rows,
// for every command of the ring (22.2).
func wholeOrder(q DB, ringID string) ([]OrderedEntry, error) {
	events, err := ListEvents(q, ringID)
	if err != nil {
		return nil, err
	}
	entries, err := queryAll(q, func(row scanner) (OrderedEntry, error) {
		var state, name sql.NullString
		en, err := scanEntryWith(row, &state, &name)
		o := OrderedEntry{Entry: en, State: RoutineScoring, Competitor: name.String}
		if state.Valid {
			o.State = state.String
		}
		return o, err
	}, runningOrderQuery, ringID)
	if err != nil {
		return nil, err
	}
	// Where each event's entries begin and end among the rows.
	type span struct{ from, to int }
	of := map[string]span{}
	for i := range entries {
		sp, ok := of[entries[i].Entry.EventID]
		if !ok {
			sp.from = i
		}
		sp.to = i + 1
		of[entries[i].Entry.EventID] = sp
	}
	var out []OrderedEntry
	for _, ev := range events {
		if ev.Status != StatusActive {
			continue
		}
		sp := of[ev.ID]
		if out == nil && sp.to > sp.from {
			out = make([]OrderedEntry, 0, len(entries))
		}
		for i := sp.from; i < sp.to; i++ {
			entries[i].Event = ev
			out = append(out, entries[i])
		}
	}
	return out, nil
}

// stateIn is an entry's routine state among the states a reader has by
// entry: scoring, until the routine has a state of its own.
func stateIn(states map[string]string, entryID string) string {
	if s, ok := states[entryID]; ok {
		return s
	}
	return RoutineScoring
}

// eventEntries selects the entries of an event, for the readers that ask once
// for the event where asking for each entry would cost a query apiece.
const eventEntries = "FROM entries WHERE event_id=?"

// eventCompetitors reads every competitor entered in an event, by id, in one
// query.
func eventCompetitors(q DB, eventID string) (map[string]Competitor, error) {
	list, err := queryAll(q, scanCompetitor, "SELECT "+competitorColumns+" FROM competitors WHERE id IN (SELECT competitor_id "+eventEntries+")", eventID)
	out := make(map[string]Competitor, len(list))
	for _, c := range list {
		out[c.ID] = c
	}
	return out, err
}

func indexOf(order []OrderedEntry, entryID string) int {
	for i, o := range order {
		if o.Entry.ID == entryID {
			return i
		}
	}
	return -1
}

// StandsAt is where a ring stands in its running order: the index of the
// cursor's entry, and true. An entry that left the order while it was current,
// withdrawn or moved to another ring, leaves the ring where it stood: the
// index is that of the last entry before its place, and the answer false. It
// is -1 at the start of the order, as for a ring that has not started. What
// comes after the index is what is still to come (5.3).
func StandsAt(q DB, order []OrderedEntry, cur *Cursor) (int, bool, error) {
	if i := indexOf(order, cur.EntryID); i >= 0 || cur.EntryID == "" {
		return i, i >= 0, nil
	}
	event, entry := cur.leftEvent, cur.leftEntry
	e, err := GetEntry(q, cur.EntryID)
	if err != nil {
		return 0, false, err
	}
	ev, err := GetEvent(q, e.EventID)
	if err != nil {
		return 0, false, err
	}
	if ev.RingID == cur.RingID { // withdrawn: it keeps its place in its event
		event, entry = ev.Order, e.Order
	}
	i := slices.IndexFunc(order, func(o OrderedEntry) bool {
		return o.Event.Order > event || o.Event.Order == event && o.Entry.Order >= entry
	})
	if i < 0 {
		i = len(order)
	}
	return i - 1, false, nil
}

func init() {
	register("ring.next", func() Command { return &RingNext{} })
	register("ring.previous", func() Command { return &RingPrevious{} })
	register("ring.goto", func() Command { return &RingGoto{} })
}

// Move is what every cursor command records: where the cursor went, the
// event change if any, the seats whose panel position changed with it (5.7,
// 4.4), the devices that came to a seat with it, and the pair it ended.
type Move struct {
	To        string `json:"to"`
	FromEvent string `json:"from_event,omitempty"`
	ToEvent   string `json:"to_event"`
	// PositionChanges lists seats whose assignment differs between the two
	// events' layouts, as "Judge 4: B1 -> standing by".
	PositionChanges []string `json:"position_changes,omitempty"`
	// Seats are the seat moves that waited for the event change (4.5), in the
	// order they are made; read through SeatsTaken.
	Seats     []SeatTaken `json:"seats,omitempty"`
	EndedPair string      `json:"ended_pair,omitempty"`
}

// cursorCommon is shared by the navigation commands.
type cursorCommon struct {
	Ring string `json:"ring"`
	// Expect is the current cursor entry the sender saw ("" for none), so
	// that a stale retry does not move the ring twice (16.7).
	Expect string `json:"expect"`
	// Confirm is needed to move away from an unpublished current routine
	// that has begun (5.4). It is never needed by auto-advance after a publish.
	Confirm string `json:"confirm,omitempty"`
	Move    *Move  `json:"move,omitempty"`
}

// begin checks the common conditions and returns the ring's order and the
// cursor.
func (c *cursorCommon) begin(p *prep) ([]OrderedEntry, *Cursor, error) {
	if err := requireActiveRing(p, c.Ring); err != nil {
		return nil, nil, err
	}
	if err := requireRingSeat(p, c.Ring); err != nil {
		return nil, nil, err
	}
	cur, err := GetCursor(p.tx, c.Ring)
	if err != nil {
		return nil, nil, err
	}
	if cur.EntryID != c.Expect {
		return nil, nil, reject(CodeStale, "expect", "the ring has moved on since; re-read it before navigating")
	}
	order, err := RunningOrder(p.tx, c.Ring)
	if err != nil {
		return nil, nil, err
	}
	// Leaving an unpublished routine that has begun needs confirmation (5.4).
	if c.Confirm != Confirmed {
		current, err := CurrentEntries(p.tx, c.Ring)
		if err != nil {
			return nil, nil, err
		}
		for _, id := range current {
			r, err := GetRoutine(p.tx, id)
			if err != nil {
				return nil, nil, err
			}
			if r == nil || r.State == RoutinePublished {
				continue
			}
			begun, err := routineBegun(p.tx, id)
			if err != nil {
				return nil, nil, err
			}
			if begun {
				return nil, nil, &Rejection{Code: CodeConfirmation, Field: "confirm", Message: "the current routine is not published; confirm to move on and keep its inputs for later",
					Details: map[string]string{"entry": id}}
			}
		}
	}
	return order, cur, nil
}

// routineBegun reports whether anything was given for a routine, by a judge or
// by the head judge, or its timer started: what the head judge is asked about
// before leaving it unpublished (5.4).
func routineBegun(q DB, entryID string) (bool, error) {
	timer, err := GetTimer(q, entryID)
	if err != nil {
		return false, err
	}
	if timer != nil && timer.Start != nil {
		return true, nil
	}
	in, err := GetInputs(q, entryID)
	if err != nil {
		return false, err
	}
	return len(in.Scores)+len(in.Marks)+len(in.Dones)+len(in.Checklists)+len(in.ChecklistDrafts)+len(in.Adjustments) > 0, nil
}

// requireRingSeat checks that a seat actor's seat is in the ring.
func requireRingSeat(p *prep, ringID string) error {
	if p.req.Actor.Kind != "seat" {
		return nil
	}
	seat, err := GetSeat(p.tx, p.req.Actor.ID)
	if err != nil {
		return err
	}
	if seat == nil || seat.RingID != ringID {
		return reject(CodeNotEntitled, "ring", "this seat is not in the ring")
	}
	return nil
}

// finish records the move to the target, checking that the ring can run
// the target's event (4.3).
func (c *cursorCommon) finish(p *prep, order []OrderedEntry, cur *Cursor, target OrderedEntry) error {
	l, err := LayoutFor(p.tx, p.model.rulesets, c.Ring, target.Event.Ruleset)
	if err != nil {
		return err
	}
	if !l.Valid {
		return &Rejection{Code: CodeWrongState, Field: "ring", Message: fmt.Sprintf("the ring cannot run %q: its layout for %s is not valid (%s); the organizer must fix seats or layout first", target.Event.Name, target.Event.Ruleset, strings.Join(l.Problems, "; ")), Details: l}
	}
	m := &Move{To: target.Entry.ID, ToEvent: target.Event.ID, EndedPair: cur.PairID}
	if i := indexOf(order, cur.EntryID); i >= 0 {
		m.FromEvent = order[i].Event.ID
	} else if cur.EntryID != "" {
		if e, _ := GetEntry(p.tx, cur.EntryID); e != nil {
			m.FromEvent = e.EventID
		}
	}
	if m.FromEvent != "" && m.FromEvent != m.ToEvent {
		from, err := GetEvent(p.tx, m.FromEvent)
		if err != nil {
			return err
		}
		if from != nil && from.Ruleset != target.Event.Ruleset {
			m.PositionChanges, err = PositionChanges(p.tx, p.model.rulesets, c.Ring, from.Ruleset, target.Event.Ruleset)
			if err != nil {
				return err
			}
		}
		if m.Seats, err = waitingMoves(p.tx, c.Ring); err != nil {
			return err
		}
	}
	c.Move = m
	return nil
}

// PositionChanges lists the seats whose panel position differs between the
// ring's layouts for two ruleset versions (4.4, 5.7).
func PositionChanges(q DB, rulesets *Rulesets, ringID string, from, to RulesetRef) ([]string, error) {
	a, err := LayoutFor(q, rulesets, ringID, from)
	if err != nil {
		return nil, err
	}
	b, err := LayoutFor(q, rulesets, ringID, to)
	if err != nil {
		return nil, err
	}
	judges, err := JudgeSeatCount(q, ringID)
	if err != nil {
		return nil, err
	}
	var out []string
	for n := 1; n <= judges; n++ {
		if a.Assignments[n] != b.Assignments[n] {
			out = append(out, fmt.Sprintf("Judge %d: %s -> %s", n, a.Assignments[n], b.Assignments[n]))
		}
	}
	return out, nil
}

func (c *cursorCommon) apply(tx *sql.Tx) error {
	if c.Move == nil {
		return errors.New("cursor command without a move")
	}
	if c.Move.EndedPair != "" {
		if err := exec(tx, "UPDATE pairs SET active=0 WHERE id=?", c.Move.EndedPair); err != nil {
			return err
		}
	}
	for _, s := range c.Move.Seats {
		if err := bindDevice(tx, s.Seat, s.Device); err != nil {
			return err
		}
	}
	return exec(tx, `INSERT INTO cursors(ring_id, entry_id, pair_id, skip_entry, left_event, left_entry) VALUES (?, ?, '', '', '', '')
		ON CONFLICT(ring_id) DO UPDATE SET entry_id=excluded.entry_id, pair_id='', skip_entry='', left_event='', left_entry=''`, c.Ring, c.Move.To)
}

// RingNext makes current the first entry after the cursor in running order
// whose routine is unpublished (5.3), crossing into the next event when the
// current one has none left (5.7) and passing over the partner of a pair
// just left (23.9).
type RingNext struct {
	cursorCommon
	// Auto marks the server's own auto-advance (5.8).
	Auto bool `json:"auto,omitempty"`
}

// passedOver is what "next" leaves out beside the published routines: the
// partner just left when a pair ended, and the routines of a pair still
// current, whose partner stays unpublished in its place (23.9). The ring view
// offers Next by the same rule, so that what is offered is accepted.
func passedOver(q DB, cur *Cursor) (map[string]bool, error) {
	skip := map[string]bool{cur.Skip: true}
	if cur.PairID != "" {
		pair, err := GetPair(q, cur.PairID)
		if err != nil {
			return nil, err
		}
		if pair != nil {
			skip[pair.EntryA], skip[pair.EntryB] = true, true
		}
	}
	return skip, nil
}

// nextInOrder is where "next" goes from where the ring stands (StandsAt): the
// first entry after it whose routine is unpublished and not passed over
// (5.3), or -1 when the ring has none left. The states are the order's own,
// and skip is passedOver's. The command and the ring view both ask here.
func nextInOrder(order []OrderedEntry, i int, skip map[string]bool) int {
	for j := i + 1; j < len(order); j++ {
		if !skip[order[j].Entry.ID] && order[j].State != RoutinePublished {
			return j
		}
	}
	return -1
}

// leftBehind is what a ring has passed without a result: the entries at or
// before where it stands (StandsAt) that are unpublished and not on the floor.
// "Next" does not come to them again (5.3) and the estimates leave them out
// (26.1), so the organizer is shown them (13.11): one the head judge passed
// over, one added or moved in front of the ring's place, or a result reopened
// after the ring moved on.
func leftBehind(q DB, order []OrderedEntry, cur *Cursor, current []string) ([]OrderedEntry, error) {
	i, _, err := StandsAt(q, order, cur)
	if err != nil {
		return nil, err
	}
	var out []OrderedEntry
	for _, o := range order[:i+1] {
		if o.State != RoutinePublished && !slices.Contains(current, o.Entry.ID) {
			out = append(out, o)
		}
	}
	return out, nil
}

// NextEvent is the event a ring is at or comes to: that of the first entry in
// running order that is current or whose routine is unpublished, nil when the
// ring has none. completed says that the ring has entries and all of them are
// published, the current one too: that one stays current, and next, until the
// ring moves on. The readiness check asks for both, the event for the seats
// its layout needs (19.11). The states are the order's, read once for the
// ring, not once for each routine the ring has behind it.
func NextEvent(q DB, ringID string) (next *Event, completed bool, err error) {
	order, err := RunningOrder(q, ringID)
	if err != nil {
		return nil, false, err
	}
	cur, err := GetCursor(q, ringID)
	if err != nil {
		return nil, false, err
	}
	completed = len(order) > 0
	for i := range order {
		published := order[i].State == RoutinePublished
		if next == nil && (!published || order[i].Entry.ID == cur.EntryID) {
			next = &order[i].Event
		}
		completed = completed && published
	}
	return next, completed, nil
}

func (c *RingNext) Kind() string   { return "ring.next" }
func (c *RingNext) Target() string { return c.Ring }

func (c *RingNext) prepare(p *prep) error {
	order, cur, err := c.begin(p)
	if err != nil {
		return err
	}
	i, _, err := StandsAt(p.tx, order, cur)
	if err != nil {
		return err
	}
	skip, err := passedOver(p.tx, cur)
	if err != nil {
		return err
	}
	// The states are the order's, read once for the ring: asked for each
	// entry passed, a "next" from an early routine of a ring nearly finished
	// asked as many queries as the ring had published, with every ring
	// waiting (22.2).
	j := nextInOrder(order, i, skip)
	if j < 0 {
		return reject(CodeWrongState, "ring", "the ring has no unpublished entries left after this one")
	}
	return c.finish(p, order, cur, order[j])
}

// RingPrevious makes current the entry before the cursor in running order,
// whatever its state (5.3).
type RingPrevious struct{ cursorCommon }

func (c *RingPrevious) Kind() string   { return "ring.previous" }
func (c *RingPrevious) Target() string { return c.Ring }

func (c *RingPrevious) prepare(p *prep) error {
	order, cur, err := c.begin(p)
	if err != nil {
		return err
	}
	i, current, err := StandsAt(p.tx, order, cur)
	if err != nil {
		return err
	}
	if current {
		i--
	}
	if i < 0 {
		return reject(CodeWrongState, "ring", "there is no entry before this one")
	}
	return c.finish(p, order, cur, order[i])
}

// RingGoto makes a specific active entry of the ring current (5.3).
type RingGoto struct {
	cursorCommon
	Entry string `json:"entry"`
}

func (c *RingGoto) Kind() string   { return "ring.goto" }
func (c *RingGoto) Target() string { return c.Ring }

func (c *RingGoto) prepare(p *prep) error {
	order, cur, err := c.begin(p)
	if err != nil {
		return err
	}
	j := indexOf(order, c.Entry)
	if j < 0 {
		return reject(CodeNotFound, "entry", "the entry is not in this ring's running order (withdrawn, retired or elsewhere)")
	}
	if c.Entry == cur.EntryID && cur.PairID == "" {
		return reject(CodeWrongState, "entry", "the entry is already current")
	}
	return c.finish(p, order, cur, order[j])
}

// RingsJudging names the rings that have a routine being judged: a current
// entry that is not published and already has a started timer or a judge's
// input. An entry merely called to the floor does not count. Updating the
// program asks before restarting the server under such a ring (1.9).
func RingsJudging(q DB) ([]string, error) {
	rings, err := ListRings(q)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rings {
		if r.Status != StatusActive {
			continue
		}
		current, err := CurrentEntries(q, r.ID)
		if err != nil {
			return nil, err
		}
		judging := false
		for _, id := range current {
			routine, err := GetRoutine(q, id)
			if err != nil {
				return nil, err
			}
			if routine == nil || routine.State == RoutinePublished {
				continue
			}
			if timer, _ := GetTimer(q, id); timer != nil && timer.Start != nil {
				judging = true
				break
			}
			has, err := RoutineHasInputs(q, id)
			if err != nil {
				return nil, err
			}
			if has {
				judging = true
				break
			}
		}
		if judging {
			out = append(out, r.Name)
		}
	}
	return out, nil
}
