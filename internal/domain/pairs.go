package domain

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"tpz/internal/store"
)

// Floor positions of a pair (23.4).
const (
	Front = "front"
	Back  = "back"
)

// Pair is two routines on the floor together (design §5.1, Requirement 23).
// Each routine keeps its own state, timer stop, inputs, adjustments and
// Result; the pair only says that both are current.
type Pair struct {
	ID        string `json:"id"`
	RingID    string `json:"ring"`
	EntryA    string `json:"entry_a"`
	EntryB    string `json:"entry_b"`
	PositionA string `json:"position_a"`
	PositionB string `json:"position_b"`
	FormedBy  string `json:"formed_by"`
	Active    bool   `json:"active"`
}

// Partner returns the other entry of the pair.
func (p *Pair) Partner(entry string) string {
	if p.EntryA == entry {
		return p.EntryB
	}
	return p.EntryA
}

// Position returns the floor position of an entry of the pair, or "" for
// an entry that is not in it.
func (p *Pair) Position(entry string) string {
	switch entry {
	case p.EntryA:
		return p.PositionA
	case p.EntryB:
		return p.PositionB
	}
	return ""
}

// GetPair returns a pair by id, or nil.
func GetPair(q DB, id string) (*Pair, error) {
	var p Pair
	err := q.QueryRow("SELECT id, ring_id, entry_a, entry_b, position_a, position_b, formed_by, active FROM pairs WHERE id=?", id).
		Scan(&p.ID, &p.RingID, &p.EntryA, &p.EntryB, &p.PositionA, &p.PositionB, &p.FormedBy, &p.Active)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}

// ActivePair returns the ring's current pair, or nil.
func ActivePair(q DB, ringID string) (*Pair, error) {
	cur, err := GetCursor(q, ringID)
	if err != nil || cur.PairID == "" {
		return nil, err
	}
	return GetPair(q, cur.PairID)
}

func init() {
	register("pair.form", func() Command { return &PairForm{} })
	register("pair.positions", func() Command { return &PairPositions{} })
	register("pair.unpair", func() Command { return &PairUnpair{} })
}

// PairForm pairs the ring's current entry with another unpublished entry of
// the ring (23.1–23.4, 23.13, 23.14). Both events must allow pairing and use
// the same ruleset version; the partner must not be current already. Floor
// positions default to Front for the entry earlier in running order. The
// cursor does not move (23.9).
type PairForm struct {
	Ring    string `json:"ring"`
	Partner string `json:"partner"`
	// Expect is the current entry the head judge saw.
	Expect string `json:"expect"`
	// PartnerPosition is the partner's floor position, Front or Back; ""
	// takes the default.
	PartnerPosition string `json:"partner_position,omitempty"`
	Pair            *Pair  `json:"pair,omitempty"`
}

func (c *PairForm) Kind() string   { return "pair.form" }
func (c *PairForm) Target() string { return c.Ring }

func (c *PairForm) prepare(p *prep) error {
	if err := requireActiveRing(p, c.Ring, "ring"); err != nil {
		return err
	}
	if err := requireRingSeat(p, c.Ring); err != nil {
		return err
	}
	cur, err := GetCursor(p.tx, c.Ring)
	if err != nil {
		return err
	}
	if cur.EntryID == "" {
		return reject(CodeWrongState, "ring", "the ring has no current entry to pair")
	}
	if cur.EntryID != c.Expect {
		return reject(CodeStale, "expect", "the ring has moved on since; re-read it")
	}
	if cur.PairID != "" {
		return reject(CodeWrongState, "ring", "a pair is already current; unpair first")
	}
	if c.Partner == cur.EntryID {
		return reject(CodeInvalid, "partner", "an entry cannot be paired with itself")
	}
	order, err := RunningOrder(p.tx, c.Ring)
	if err != nil {
		return err
	}
	i, j := indexOf(order, cur.EntryID), indexOf(order, c.Partner)
	if j < 0 {
		return reject(CodeNotFound, "partner", "the partner is not in this ring's running order")
	}
	if i < 0 {
		return reject(CodeWrongState, "ring", "the current entry is not in the running order")
	}
	a, b := order[i], order[j]
	for _, o := range []OrderedEntry{a, b} {
		r, err := GetRoutine(p.tx, o.Entry.ID)
		if err != nil {
			return err
		}
		if r.State == RoutinePublished {
			return reject(CodeWrongState, "partner", "%q is already published", o.Entry.Key)
		}
		if !o.Event.PairingAllowed {
			def, _ := p.model.rulesets.Get(p.tx, o.Event.Ruleset)
			why := "the organizer turned pairing off for it"
			if def != nil && !def.Pairing {
				why = fmt.Sprintf("its ruleset %s does not allow paired routines", o.Event.Ruleset)
			}
			return reject(CodeWrongState, "partner", "event %q cannot be paired: %s", o.Event.Name, why)
		}
	}
	if a.Event.Ruleset != b.Event.Ruleset {
		return reject(CodeWrongState, "partner", "the two events use different rulesets (%s and %s); a pair needs the same ruleset version", a.Event.Ruleset, b.Event.Ruleset)
	}
	switch c.PartnerPosition {
	case "", Front, Back:
	default:
		return reject(CodeInvalid, "partner_position", "a floor position is %s or %s", Front, Back)
	}
	// Front for the entry earlier in running order (23.4).
	posA, posB := Front, Back
	if j < i {
		posA, posB = Back, Front
	}
	if c.PartnerPosition != "" {
		posB = c.PartnerPosition
		posA = Front
		if posB == Front {
			posA = Back
		}
	}
	c.Pair = &Pair{ID: p.newID(), RingID: c.Ring, EntryA: cur.EntryID, EntryB: c.Partner, PositionA: posA, PositionB: posB, FormedBy: actorName(p.req.Actor), Active: true}
	return nil
}

// pairableEvents says whether entries of the two events may be paired: both
// allow pairing and they use the same ruleset version (23.1, 23.3). It is
// what the ring view offers; PairForm makes the same checks and says which
// one failed.
func pairableEvents(a, b Event) bool {
	return a.PairingAllowed && b.PairingAllowed && a.Ruleset == b.Ruleset
}

func (c *PairForm) apply(tx *sql.Tx) error {
	pr := c.Pair
	if err := exec(tx, "INSERT INTO pairs(id, ring_id, entry_a, entry_b, position_a, position_b, formed_by, active) VALUES (?, ?, ?, ?, ?, ?, ?, 1)",
		pr.ID, pr.RingID, pr.EntryA, pr.EntryB, pr.PositionA, pr.PositionB, pr.FormedBy); err != nil {
		return err
	}
	return exec(tx, "UPDATE cursors SET pair_id=?, skip_entry='' WHERE ring_id=?", pr.ID, pr.RingID)
}

// PairPositions swaps the pair's floor positions (23.4).
type PairPositions struct {
	Ring string `json:"ring"`
	Pair string `json:"pair"`
}

func (c *PairPositions) Kind() string   { return "pair.positions" }
func (c *PairPositions) Target() string { return c.Ring }

func (c *PairPositions) prepare(p *prep) error {
	_, err := requireActivePair(p, c.Ring, c.Pair)
	return err
}

func requireActivePair(p *prep, ringID, pairID string) (*Pair, error) {
	if err := requireRingSeat(p, ringID); err != nil {
		return nil, err
	}
	pr, err := ActivePair(p.tx, ringID)
	if err != nil {
		return nil, err
	}
	if pr == nil || pr.ID != pairID {
		return nil, reject(CodeStale, "pair", "that pair is not current")
	}
	return pr, nil
}

func (c *PairPositions) apply(tx *sql.Tx) error {
	return exec(tx, "UPDATE pairs SET position_a=position_b, position_b=position_a WHERE id=?", c.Pair)
}

// PairUnpair ends the pair (23.8): the entry kept stays current and the
// other keeps its inputs and its place in running order, unpublished; it is
// passed over by the next "next" (23.9).
type PairUnpair struct {
	Ring string `json:"ring"`
	Pair string `json:"pair"`
	// Keep is the entry that stays current; "" keeps the cursor's entry.
	Keep  string `json:"keep,omitempty"`
	Other string `json:"other,omitempty"`
}

func (c *PairUnpair) Kind() string   { return "pair.unpair" }
func (c *PairUnpair) Target() string { return c.Ring }

func (c *PairUnpair) prepare(p *prep) error {
	pr, err := requireActivePair(p, c.Ring, c.Pair)
	if err != nil {
		return err
	}
	if c.Keep == "" {
		c.Keep = pr.EntryA
	}
	if c.Keep != pr.EntryA && c.Keep != pr.EntryB {
		return reject(CodeInvalid, "keep", "the entry to keep is not in the pair")
	}
	c.Other = pr.Partner(c.Keep)
	return nil
}

func (c *PairUnpair) apply(tx *sql.Tx) error {
	if err := exec(tx, "UPDATE pairs SET active=0 WHERE id=?", c.Pair); err != nil {
		return err
	}
	// The kept entry is current; the other is passed over once by "next"
	// unless it is published already.
	return exec(tx, "UPDATE cursors SET entry_id=?, pair_id='', skip_entry=? WHERE ring_id=?", c.Keep, c.Other, c.Ring)
}

// ---- display result queue ----

// QueuedResult is one result awaiting or getting its time on the ring's
// display (design §5.1, 14.3, 23.11).
type QueuedResult struct {
	Pos       int       `json:"pos"`
	ResultID  string    `json:"result"`
	EntryID   string    `json:"entry"`
	Published time.Time `json:"published"`
}

// DisplayQueue returns the ring's result queue in order.
func DisplayQueue(q DB, ringID string) ([]QueuedResult, error) {
	return queryAll(q, func(row scanner) (QueuedResult, error) {
		var r QueuedResult
		var wall int64
		if err := row.Scan(&r.Pos, &r.ResultID, &r.EntryID, &wall); err != nil {
			return r, err
		}
		r.Published = time.Unix(0, wall).UTC()
		return r, nil
	}, "SELECT pos, result_id, entry_id, published_wall FROM display_queue WHERE ring_id=? ORDER BY pos", ringID)
}

// Showing says what the display shows at an instant: the queued result whose
// turn it is, with the moment its time runs out, or nil when the queue has
// run dry and the display returns to the current entry. Each result gets
// the full result time, starting when it was published or when the one
// before it finished, whichever is later; results of a pair published
// together therefore follow one another (23.11). The function is pure: the
// queue is never popped, so it survives reconnects and restarts.
func Showing(queue []QueuedResult, now time.Time, resultTime time.Duration) (*QueuedResult, time.Time) {
	var end time.Time
	for i := range queue {
		start := queue[i].Published
		if start.Before(end) {
			start = end
		}
		end = start.Add(resultTime)
		if now.Before(end) && !now.Before(queue[i].Published) {
			return &queue[i], end
		}
	}
	return nil, time.Time{}
}

// StillToShow is the part of the queue a display can still have to show: from
// the last result that found the screen free. Whatever is before it had had
// its full time when that result was published, so leaving it out changes
// nothing that Showing answers from then on, and a display's view stays the
// size of what is waiting and does not grow with the day.
func StillToShow(queue []QueuedResult, resultTime time.Duration) []QueuedResult {
	from := 0
	var end time.Time
	for i := range queue {
		start := queue[i].Published
		if start.Before(end) {
			start = end
		} else {
			from = i
		}
		end = start.Add(resultTime)
	}
	return queue[from:]
}

// ClearDisplayQueue is used by a display mode change (14.5): the only thing
// that cuts a result short.
func ClearDisplayQueue(tx *sql.Tx, ringID string) error {
	return exec(tx, "DELETE FROM display_queue WHERE ring_id=?", ringID)
}

var _ = store.ActorSeat
