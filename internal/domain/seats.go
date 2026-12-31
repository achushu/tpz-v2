package domain

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"tpz/internal/ruleset"
	"tpz/internal/store"
)

// Seat kinds (4.2).
const (
	SeatHead       = "head"
	SeatTimekeeper = "timekeeper"
	SeatJudge      = "judge"
)

// Seat is a place in a ring a device can hold (design §2.5). A ring has one
// head judge seat, an optional timekeeper seat and judge seats numbered from
// 1. At most one device holds a seat and a device holds at most one seat
// (4.11).
type Seat struct {
	ID        string `json:"id"`
	RingID    string `json:"ring"`
	Kind      string `json:"kind"`
	Number    int    `json:"number,omitempty"`
	JudgeName string `json:"judge_name,omitempty"`
	Device    string `json:"device,omitempty"`
}

// Label is the seat's name for people: "Head judge", "Timekeeper", "Judge 3".
func (s Seat) Label() string {
	switch s.Kind {
	case SeatHead:
		return "Head judge"
	case SeatTimekeeper:
		return "Timekeeper"
	}
	return fmt.Sprintf("Judge %d", s.Number)
}

const seatColumns = "id, ring_id, kind, number, judge_name, device"

func scanSeat(r scanner) (Seat, error) {
	var s Seat
	err := r.Scan(&s.ID, &s.RingID, &s.Kind, &s.Number, &s.JudgeName, &s.Device)
	return s, err
}

// GetSeat returns a seat by id, or nil.
func GetSeat(q DB, id string) (*Seat, error) {
	s, err := scanSeat(q.QueryRow("SELECT "+seatColumns+" FROM seats WHERE id=?", id))
	return optional(&s, err)
}

// SeatOfDevice returns the seat a device holds, or nil.
func SeatOfDevice(q DB, device string) (*Seat, error) {
	if device == "" {
		return nil, nil
	}
	s, err := scanSeat(q.QueryRow("SELECT "+seatColumns+" FROM seats WHERE device=?", device))
	return optional(&s, err)
}

// Seating answers whether a device holds a seat, and which seat of which
// ring: what the health monitor asks of the store (health.Seated).
func Seating(s *store.Store) func(device string) (seated bool, seat, ring string) {
	return func(device string) (bool, string, string) {
		var seat *Seat
		s.Read(context.Background(), func(tx *sql.Tx) error { seat, _ = SeatOfDevice(tx, device); return nil })
		if seat == nil {
			return false, "", ""
		}
		return true, seat.Label(), seat.RingID
	}
}

// HeldSeats returns every seat a device holds, of every ring: what resolves
// many devices to their seats in one query (never SeatOfDevice in a loop
// over devices).
func HeldSeats(q DB) ([]Seat, error) {
	return queryAll(q, scanSeat, "SELECT "+seatColumns+" FROM seats WHERE device<>''")
}

// ListSeats returns a ring's seats: head judge, timekeeper, then judges by
// number.
func ListSeats(q DB, ringID string) ([]Seat, error) {
	return queryAll(q, scanSeat, "SELECT "+seatColumns+" FROM seats WHERE ring_id=? ORDER BY CASE kind WHEN 'head' THEN 0 WHEN 'timekeeper' THEN 1 ELSE 2 END, number", ringID)
}

// JudgeSeatCount returns how many judge seats a ring has.
func JudgeSeatCount(q DB, ringID string) (int, error) {
	return count(q, "SELECT count(*) FROM seats WHERE ring_id=? AND kind=?", ringID, SeatJudge)
}

// SeatTaken is a device coming to a seat, as a command's payload records it.
type SeatTaken struct {
	Seat      string `json:"seat"`
	Device    string `json:"device"`
	MovedFrom string `json:"moved_from,omitempty"`
	Replaced  string `json:"replaced,omitempty"`
	Ground    string `json:"ground,omitempty"` // of a claim (4.9)
}

// SeatsTaken lists the devices that came to a seat by a command in the log,
// in the order they did: by a claim, by the organizer's assignment, or by a
// ring's change of event that carried out the assignments waiting for it
// (4.5). An assignment that waits seats nobody yet. Whoever follows a change
// of seat asks here, not for the kinds of command.
func SeatsTaken(e store.Entry) []SeatTaken {
	switch e.Kind {
	case "seat.claim", "seat.assign":
		var p struct {
			SeatTaken
			When string `json:"when"`
		}
		if json.Unmarshal(e.Payload, &p) == nil && p.When != "next-event" {
			return []SeatTaken{p.SeatTaken}
		}
	case "ring.next", "ring.previous", "ring.goto":
		var p cursorCommon
		if json.Unmarshal(e.Payload, &p) == nil && p.Move != nil {
			return p.Move.Seats
		}
	}
	return nil
}

// ---- layouts ----

// Assignment is a judge seat's place under a layout: a panel position, or
// standing by when Panel is "".
type Assignment struct {
	Panel    string `json:"panel,omitempty"`
	Position int    `json:"position,omitempty"`
}

// Standby reports whether the seat stands by under the layout.
func (a Assignment) Standby() bool { return a.Panel == "" }

func (a Assignment) String() string {
	if a.Standby() {
		return "standing by"
	}
	return fmt.Sprintf("%s%d", a.Panel, a.Position)
}

// Layout maps a ring's judge seats to panel positions for one ruleset
// version (4.3). Seats beyond the ring's current count are ignored.
type Layout struct {
	RingID  string     `json:"ring"`
	Ruleset RulesetRef `json:"ruleset"`
	// Assignments by judge seat number.
	Assignments map[int]Assignment `json:"assignments"`
	// Edited is true for a layout the organizer set; false for the proposal.
	Edited bool `json:"edited"`
	// Valid and Problems are the validation against the ruleset.
	Valid    bool     `json:"valid"`
	Problems []string `json:"problems,omitempty"`
	// Sizes is the number of positions each panel gets.
	Sizes map[string]int `json:"sizes"`
}

// ProposeLayout fills panels in the ruleset's order (design §2.5): first each
// panel's minimum, then up to each panel's default size, in panel order; the
// remaining seats stand by. With too few seats the proposal is short on the
// last panels.
func ProposeLayout(def *ruleset.Definition, judges int) map[int]Assignment {
	counts := make([]int, len(def.Panels))
	left := judges
	give := func(i, upTo int) {
		for counts[i] < upTo && left > 0 {
			counts[i]++
			left--
		}
	}
	for i := range def.Panels {
		give(i, def.Panels[i].MinimumPositions)
	}
	for i := range def.Panels {
		give(i, def.Panels[i].DefaultSize)
	}
	out := map[int]Assignment{}
	seat := 1
	for i, p := range def.Panels {
		for pos := 1; pos <= counts[i]; pos++ {
			out[seat] = Assignment{Panel: p.ID, Position: pos}
			seat++
		}
	}
	for ; seat <= judges; seat++ {
		out[seat] = Assignment{}
	}
	return out
}

// ValidateLayout checks assignments against the ruleset for a ring with the
// given judge seats (4.3): every panel has at least its minimum positions and
// a size the rules are defined for, positions are numbered 1..n without
// gaps, and no seat is assigned twice. Seats beyond the count are ignored.
func ValidateLayout(def *ruleset.Definition, assignments map[int]Assignment, judges int) (problems []string, sizes map[string]int) {
	sizes = map[string]int{}
	positions := map[string]map[int]bool{}
	for _, p := range def.Panels {
		sizes[p.ID] = 0
		positions[p.ID] = map[int]bool{}
	}
	for seat := 1; seat <= judges; seat++ {
		a, ok := assignments[seat]
		if !ok || a.Standby() {
			continue
		}
		if def.Panel(a.Panel) == nil {
			problems = append(problems, fmt.Sprintf("seat %d is on panel %q, which the ruleset does not have", seat, a.Panel))
			continue
		}
		if a.Position < 1 {
			problems = append(problems, fmt.Sprintf("seat %d has position %d on panel %s; positions start at 1", seat, a.Position, a.Panel))
			continue
		}
		if positions[a.Panel][a.Position] {
			problems = append(problems, fmt.Sprintf("position %s%d is given to two seats", a.Panel, a.Position))
			continue
		}
		positions[a.Panel][a.Position] = true
		sizes[a.Panel]++
	}
	for _, p := range def.Panels {
		n := sizes[p.ID]
		for pos := 1; pos <= n; pos++ {
			if !positions[p.ID][pos] {
				problems = append(problems, fmt.Sprintf("panel %s has %d positions but no position %d; number them 1 to %d", p.ID, n, pos, n))
				break
			}
		}
		if n < p.MinimumPositions || !p.Sizes.Contains(n) {
			problems = append(problems, fmt.Sprintf("panel %s has %d position(s); it needs at least %d, and a size of %s", p.ID, n, p.MinimumPositions, p.Sizes))
		}
	}
	return problems, sizes
}

// LayoutFor returns the ring's layout for a ruleset version: the organizer's
// edited one when there is one, otherwise the proposal, validated against
// the ring's current seats (so a seat-count change re-validates every
// layout, 4.2).
func LayoutFor(q DB, rulesets *Rulesets, ringID string, ref RulesetRef) (*Layout, error) {
	def, err := rulesets.Get(q, ref)
	if err != nil {
		return nil, err
	}
	if def == nil {
		return nil, fmt.Errorf("ruleset %s is not loaded", ref)
	}
	judges, err := JudgeSeatCount(q, ringID)
	if err != nil {
		return nil, err
	}
	l := &Layout{RingID: ringID, Ruleset: ref}
	var stored string
	err = q.QueryRow("SELECT assignments FROM layouts WHERE ring_id=? AND ruleset_id=? AND ruleset_version=?", ringID, ref.ID, ref.Version).Scan(&stored)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		l.Assignments = ProposeLayout(def, judges)
	case err != nil:
		return nil, err
	default:
		l.Edited = true
		if err := json.Unmarshal([]byte(stored), &l.Assignments); err != nil {
			return nil, err
		}
		for seat := 1; seat <= judges; seat++ {
			if _, ok := l.Assignments[seat]; !ok {
				l.Assignments[seat] = Assignment{} // a seat added since the edit stands by
			}
		}
		for seat := range l.Assignments {
			if seat > judges {
				delete(l.Assignments, seat)
			}
		}
	}
	l.Problems, l.Sizes = ValidateLayout(def, l.Assignments, judges)
	l.Valid = len(l.Problems) == 0
	return l, nil
}

// RingLayouts returns a layout for every ruleset version used by the ring's
// active events, in ruleset order.
func RingLayouts(q DB, rulesets *Rulesets, ringID string) ([]*Layout, error) {
	events, err := ListEvents(q, ringID)
	if err != nil {
		return nil, err
	}
	seen := map[RulesetRef]bool{}
	var refs []RulesetRef
	for _, e := range events {
		if e.Status == StatusActive && !seen[e.Ruleset] {
			seen[e.Ruleset] = true
			refs = append(refs, e.Ruleset)
		}
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].ID != refs[j].ID {
			return refs[i].ID < refs[j].ID
		}
		return refs[i].Version < refs[j].Version
	})
	var out []*Layout
	for _, ref := range refs {
		l, err := LayoutFor(q, rulesets, ringID, ref)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// ---- commands ----

func init() {
	register("ring.seats", func() Command { return &RingSeats{} })
	register("seat.name", func() Command { return &SeatName{} })
	register("seat.assign", func() Command { return &SeatAssign{} })
	register("seat.claim", func() Command { return &SeatClaim{} })
	register("seat.release", func() Command { return &SeatRelease{} })
	register("layout.set", func() Command { return &LayoutSet{} })
	register("layout.reset", func() Command { return &LayoutReset{} })
}

// RingSeats sets a ring's seats (4.2): the number of judge seats and whether
// it has a timekeeper seat. Seats a device holds cannot be removed. The
// server fills NewSeats with the seats to create.
type RingSeats struct {
	Ring       string   `json:"ring"`
	Judges     int      `json:"judges"`
	Timekeeper bool     `json:"timekeeper"`
	NewSeats   []Seat   `json:"new_seats,omitempty"`
	Removed    []string `json:"removed,omitempty"`
}

func (c *RingSeats) Kind() string   { return "ring.seats" }
func (c *RingSeats) Target() string { return c.Ring }

func (c *RingSeats) prepare(p *prep) error {
	if err := requireActiveRing(p, c.Ring); err != nil {
		return err
	}
	if c.Judges < 0 || c.Judges > 50 {
		return reject(CodeInvalid, "judges", "a ring has between 0 and 50 judge seats")
	}
	seats, err := ListSeats(p.tx, c.Ring)
	if err != nil {
		return err
	}
	have := map[string]Seat{}
	for _, s := range seats {
		have[s.Kind+"/"+strconv.Itoa(s.Number)] = s
	}
	c.NewSeats, c.Removed = nil, nil
	want := []Seat{{Kind: SeatHead}}
	if c.Timekeeper {
		want = append(want, Seat{Kind: SeatTimekeeper})
	}
	for n := 1; n <= c.Judges; n++ {
		want = append(want, Seat{Kind: SeatJudge, Number: n})
	}
	wanted := map[string]bool{}
	for _, w := range want {
		k := w.Kind + "/" + strconv.Itoa(w.Number)
		wanted[k] = true
		if _, ok := have[k]; !ok {
			w.ID, w.RingID = p.newID(), c.Ring
			c.NewSeats = append(c.NewSeats, w)
		}
	}
	for k, s := range have {
		if wanted[k] {
			continue
		}
		if s.Device != "" {
			return reject(CodeInUse, "judges", "%s is held by a device; release it first", s.Label())
		}
		c.Removed = append(c.Removed, s.ID)
	}
	sort.Strings(c.Removed)
	return nil
}

func (c *RingSeats) apply(tx *sql.Tx) error {
	for _, id := range c.Removed {
		if err := exec(tx, "DELETE FROM seats WHERE id=?", id); err != nil {
			return err
		}
	}
	for _, s := range c.NewSeats {
		if err := exec(tx, "INSERT INTO seats(id, ring_id, kind, number, judge_name, device) VALUES (?, ?, ?, ?, '', '')", s.ID, c.Ring, s.Kind, s.Number); err != nil {
			return err
		}
	}
	return nil
}

// SeatName records the judge's name on a seat (4.15).
type SeatName struct {
	Seat string `json:"seat"`
	Name string `json:"name"`
}

func (c *SeatName) Kind() string   { return "seat.name" }
func (c *SeatName) Target() string { return c.Seat }

func (c *SeatName) prepare(p *prep) error {
	_, err := requireSeat(p, c.Seat)
	return err
}

func (c *SeatName) apply(tx *sql.Tx) error {
	return exec(tx, "UPDATE seats SET judge_name=? WHERE id=?", c.Name, c.Seat)
}

func requireSeat(p *prep, id string) (*Seat, error) {
	s, err := GetSeat(p.tx, id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, reject(CodeNotFound, "seat", "no such seat")
	}
	return s, nil
}

// SeatAssign binds a device to a seat by the organizer's action (4.5, 4.10,
// 19.7): a device holding another seat anywhere is moved from it, and a
// device holding this seat is replaced. With When "next-event" the move
// waits for the device's current ring to change event (4.5). The server
// fills Replaced and MovedFrom for the record. This is one of the two
// grounds for a head judge handover (4.9).
type SeatAssign struct {
	Seat      string `json:"seat"`
	Device    string `json:"device"`
	When      string `json:"when,omitempty"` // "" or "now", or "next-event"
	Replaced  string `json:"replaced,omitempty"`
	MovedFrom string `json:"moved_from,omitempty"`
	// QueuedIn is the ring whose event change applies a deferred move.
	QueuedIn string `json:"queued_in,omitempty"`
}

func (c *SeatAssign) Kind() string   { return "seat.assign" }
func (c *SeatAssign) Target() string { return c.Seat }

func (c *SeatAssign) prepare(p *prep) error {
	seat, err := requireSeat(p, c.Seat)
	if err != nil {
		return err
	}
	if err := nonEmpty(c.Device, "device"); err != nil {
		return err
	}
	dev, err := requireDevice(p, c.Device)
	if err != nil {
		return err
	}
	c.Replaced, c.MovedFrom, c.QueuedIn = "", "", ""
	if seat.Device == c.Device {
		return reject(CodeWrongState, "device", "the device already holds %s", seat.Label())
	}
	c.Replaced = seat.Device
	prev, err := SeatOfDevice(p.tx, c.Device)
	if err != nil {
		return err
	}
	if prev != nil {
		c.MovedFrom = prev.ID
	}
	switch c.When {
	case "", "now":
		c.When = "now"
	case "next-event":
		ring := dev.RingID
		if prev != nil {
			ring = prev.RingID
		}
		if ring == "" {
			return reject(CodeWrongState, "when", "the device is in no ring yet; move it now")
		}
		c.QueuedIn = ring
	default:
		return reject(CodeInvalid, "when", "when is now or next-event")
	}
	return nil
}

func (c *SeatAssign) apply(tx *sql.Tx) error {
	if c.When == "next-event" {
		// Replaced and not updated, so that a device asked for again comes
		// after those asked for before (waitingMoves).
		return exec(tx, "INSERT OR REPLACE INTO pending_moves(device, seat_id, ring_id) VALUES (?, ?, ?)", c.Device, c.Seat, c.QueuedIn)
	}
	return bindDevice(tx, c.Seat, c.Device)
}

// bind moves a device onto a seat, releasing any seat it held.
func bind(tx *sql.Tx, seat, device string) error {
	if err := exec(tx, "UPDATE seats SET device='' WHERE device=?", device); err != nil {
		return err
	}
	return exec(tx, "UPDATE seats SET device=? WHERE id=?", device, seat)
}

// SeatClaim is a device taking a seat for itself (4.7, 4.9, 4.14): a free
// seat at once; a held judge or timekeeper seat with Confirm; a held head
// judge seat only once its device has been disconnected past the abandonment
// threshold (design §6.6), the second ground for a head judge handover. The
// join code, when the competition sets one, must be given; it is checked and
// dropped, never logged. The device is the request's. The server fills Replaced
// and MovedFrom, the seat the device leaves for this one (4.11).
type SeatClaim struct {
	Seat      string `json:"seat"`
	Device    string `json:"device"`
	Code      string `json:"code,omitempty"`
	Confirm   string `json:"confirm,omitempty"`
	Replaced  string `json:"replaced,omitempty"`
	MovedFrom string `json:"moved_from,omitempty"`
	// Ground records why a held head judge seat changed hands.
	Ground string `json:"ground,omitempty"`
}

func (c *SeatClaim) Kind() string   { return "seat.claim" }
func (c *SeatClaim) Target() string { return c.Seat }

func (c *SeatClaim) prepare(p *prep) error {
	seat, err := requireSeat(p, c.Seat)
	if err != nil {
		return err
	}
	if p.req.Device != "" {
		c.Device = p.req.Device
	}
	if err := nonEmpty(c.Device, "device"); err != nil {
		return err
	}
	if _, err := requireDevice(p, c.Device); err != nil {
		return err
	}
	comp, err := GetCompetition(p.tx)
	if err != nil {
		return err
	}
	if required := JoinCodeOf(comp.Settings); required != "" && c.Code != required {
		c.Code = ""
		return reject(CodeNotEntitled, "code", "the join code is wrong or missing")
	}
	c.Code = "" // never logged
	c.Replaced, c.MovedFrom, c.Ground = "", "", ""
	prev, err := SeatOfDevice(p.tx, c.Device)
	if err != nil {
		return err
	}
	if prev != nil {
		c.MovedFrom = prev.ID
	}
	switch {
	case seat.Device == c.Device:
		return reject(CodeWrongState, "seat", "this device already holds %s", seat.Label())
	case seat.Device == "":
	case seat.Kind == SeatHead:
		threshold := DefaultHeadJudgeAbandon
		if secs, ok := comp.Settings[SettingHeadJudgeAbandonSeconds].(float64); ok && secs >= 0 {
			threshold = time.Duration(secs * float64(time.Second))
		}
		offline, known := DeviceOffline(seat.Device)
		holder, _ := GetDevice(p.tx, seat.Device)
		label := seat.Device
		if holder != nil {
			label = holder.Label
		}
		if !known || offline < threshold {
			return &Rejection{Code: CodeWrongState, Field: "seat",
				Message: fmt.Sprintf("the head judge seat is held by %s, which is connected or has been gone less than %s; only the organizer can hand it over", label, describeDuration(threshold)),
				Details: map[string]string{"holder": seat.Device, "holder_label": label}}
		}
		if c.Confirm != Confirmed {
			return &Rejection{Code: CodeConfirmation, Field: "seat", Message: fmt.Sprintf("the head judge seat's device %s has been gone %s; confirm to take the seat over", label, describeDuration(offline)),
				Details: map[string]string{"holder": seat.Device, "holder_label": label}}
		}
		c.Replaced, c.Ground = seat.Device, fmt.Sprintf("abandoned: holder offline %s", describeDuration(offline))
	case c.Confirm != Confirmed:
		return &Rejection{Code: CodeConfirmation, Field: "seat", Message: fmt.Sprintf("%s is held by another device; confirm to take it over", seat.Label()),
			Details: map[string]string{"holder": seat.Device}}
	default:
		c.Replaced = seat.Device
	}
	return nil
}

func (c *SeatClaim) apply(tx *sql.Tx) error { return bindDevice(tx, c.Seat, c.Device) }

// SeatRelease frees a seat, by the organizer or by the device holding it:
// any seat's own device may leave it, the head judge's included. Taking a
// held head judge seat stays the organizer's or an abandonment's (4.9). A
// device released while it waits to move at the next event waits no longer
// (4.5).
type SeatRelease struct {
	Seat     string `json:"seat"`
	Released string `json:"released,omitempty"`
}

func (c *SeatRelease) Kind() string   { return "seat.release" }
func (c *SeatRelease) Target() string { return c.Seat }

func (c *SeatRelease) prepare(p *prep) error {
	seat, err := requireSeat(p, c.Seat)
	if err != nil {
		return err
	}
	if seat.Device == "" {
		return reject(CodeWrongState, "seat", "%s is not held", seat.Label())
	}
	if p.req.Actor.Kind == store.ActorSeat && p.req.Actor.ID != seat.ID {
		return reject(CodeWrongState, "seat", "a seat can only release itself")
	}
	c.Released = seat.Device
	return nil
}

func (c *SeatRelease) apply(tx *sql.Tx) error {
	if err := exec(tx, "DELETE FROM pending_moves WHERE device=?", c.Released); err != nil {
		return err
	}
	return exec(tx, "UPDATE seats SET device='' WHERE id=?", c.Seat)
}

// LayoutSet stores the organizer's layout for a ring and ruleset version
// (4.3). A layout that fails validation under the ring's current seats is
// refused with the panel, the minimum and the sizes named.
type LayoutSet struct {
	Ring        string             `json:"ring"`
	Ruleset     RulesetRef         `json:"ruleset"`
	Assignments map[int]Assignment `json:"assignments"`
}

func (c *LayoutSet) Kind() string   { return "layout.set" }
func (c *LayoutSet) Target() string { return c.Ring }

func (c *LayoutSet) prepare(p *prep) error {
	if err := requireActiveRing(p, c.Ring); err != nil {
		return err
	}
	def, err := p.model.rulesets.require(p.tx, c.Ruleset, "ruleset")
	if err != nil {
		return err
	}
	judges, err := JudgeSeatCount(p.tx, c.Ring)
	if err != nil {
		return err
	}
	if c.Assignments == nil {
		c.Assignments = map[int]Assignment{}
	}
	for seat := range c.Assignments {
		if seat < 1 || seat > judges {
			return reject(CodeInvalid, "assignments", "the ring has judge seats 1 to %d; seat %d does not exist", judges, seat)
		}
	}
	problems, _ := ValidateLayout(def, c.Assignments, judges)
	if len(problems) > 0 {
		return &Rejection{Code: CodeInvalid, Field: "assignments", Message: "the layout is not valid: " + strings.Join(problems, "; "), Details: problems}
	}
	return nil
}

func (c *LayoutSet) apply(tx *sql.Tx) error {
	b, err := json.Marshal(c.Assignments)
	if err != nil {
		return err
	}
	return exec(tx, `INSERT INTO layouts(ring_id, ruleset_id, ruleset_version, assignments) VALUES (?, ?, ?, ?)
		ON CONFLICT(ring_id, ruleset_id, ruleset_version) DO UPDATE SET assignments=excluded.assignments`, c.Ring, c.Ruleset.ID, c.Ruleset.Version, string(b))
}

// LayoutReset drops the organizer's layout so that the proposal applies.
type LayoutReset struct {
	Ring    string     `json:"ring"`
	Ruleset RulesetRef `json:"ruleset"`
}

func (c *LayoutReset) Kind() string   { return "layout.reset" }
func (c *LayoutReset) Target() string { return c.Ring }

func (c *LayoutReset) prepare(p *prep) error {
	n, err := count(p.tx, "SELECT count(*) FROM layouts WHERE ring_id=? AND ruleset_id=? AND ruleset_version=?", c.Ring, c.Ruleset.ID, c.Ruleset.Version)
	if err != nil {
		return err
	}
	if n == 0 {
		return reject(CodeWrongState, "ruleset", "the ring has no edited layout for %s", c.Ruleset)
	}
	return nil
}

func (c *LayoutReset) apply(tx *sql.Tx) error {
	return exec(tx, "DELETE FROM layouts WHERE ring_id=? AND ruleset_id=? AND ruleset_version=?", c.Ring, c.Ruleset.ID, c.Ruleset.Version)
}

// checkDestinationLayout is 13.8: an event moved into a ring needs a valid
// layout there. The organizer is told what is wrong and offered the
// proposal; Confirm lets the move happen anyway.
func checkDestinationLayout(p *prep, ringID string, ref RulesetRef, confirm string) error {
	l, err := LayoutFor(p.tx, p.model.rulesets, ringID, ref)
	if err != nil {
		return err
	}
	if l.Valid || confirm == Confirmed {
		return nil
	}
	ring, _ := GetRing(p.tx, ringID)
	name := ringID
	if ring != nil {
		name = ring.Name
	}
	return &Rejection{Code: CodeConfirmation, Field: "ring",
		Message: fmt.Sprintf("ring %q cannot run %s with its seats: %s. Confirm to move the event anyway; its routines cannot run until the layout is fixed", name, ref, strings.Join(l.Problems, "; ")),
		Details: l}
}

// ---- entitlements ----

// Entitled is the coarse entitlement check by actor kind (4.13, 21.1):
// management commands and layouts are the organizer's; seat commands need a
// seat of the right kind, checked in detail by each command's prepare, which
// also resolves the seat's panel position for the routine. The command
// handler calls this before executing.
func Entitled(q DB, req Request, kind string) error {
	prefix, _, _ := strings.Cut(kind, ".")
	actor := req.Actor.Kind
	management := prefix != "ring" || kind == "ring.seats" || kind == "ring.create" || kind == "ring.update" || kind == "ring.delete" || strings.HasPrefix(kind, "ring.break")
	switch prefix {
	case "display":
		if actor == store.ActorUser {
			return nil
		}
	case "competition", "labels", "competitor", "event", "entry", "ruleset", "layout", "ring", "tie":
		if !management {
			// ring.next, ring.previous, ring.goto: the head judge's, and the
			// server's own auto-advance.
			if actor == store.ActorSystem && kind == "ring.next" {
				return nil
			}
			return seatEntitled(q, req, kind)
		}
		if actor == store.ActorUser {
			return nil
		}
	case "seat":
		switch actor {
		case store.ActorUser:
			return nil
		case store.ActorDevice:
			if kind == "seat.claim" {
				return nil
			}
		case store.ActorSeat:
			if kind == "seat.release" || kind == "seat.claim" {
				return nil
			}
		}
	case "device":
		switch actor {
		case store.ActorUser:
			return nil
		case store.ActorDevice:
			if kind == "device.register" || kind == "device.standby" || kind == "device.language" {
				return nil
			}
		case store.ActorSeat:
			if kind == "device.language" {
				return nil
			}
		}
	default:
		if actor == store.ActorUser && userMayIssue(kind) {
			return nil
		}
		if actor == store.ActorSystem && kind == "ring.next" {
			return nil
		}
		return seatEntitled(q, req, kind)
	}
	return &Rejection{Code: CodeNotEntitled, Message: fmt.Sprintf("a %s may not %s", actor, DescribeKind(kind))}
}

// userMayIssue lists ring-side commands the organizer may issue too: reopen
// (12.1), a score on a position's behalf (11.9).
func userMayIssue(kind string) bool {
	return kind == "reopen" || kind == "score.submit"
}

// seatEntitled checks a seat actor against the seat kinds a command is for.
func seatEntitled(q DB, req Request, kind string) error {
	if req.Actor.Kind != store.ActorSeat {
		return &Rejection{Code: CodeNotEntitled, Message: fmt.Sprintf("a %s may not %s", req.Actor.Kind, DescribeKind(kind))}
	}
	seat, err := GetSeat(q, req.Actor.ID)
	if err != nil {
		return err
	}
	if seat == nil {
		return &Rejection{Code: CodeNotEntitled, Message: "the sender holds no seat"}
	}
	allowed := seatKindsFor(kind)
	for _, k := range allowed {
		if k == seat.Kind {
			return nil
		}
	}
	return &Rejection{Code: CodeNotEntitled, Message: fmt.Sprintf("the %s seat may not %s", seat.Label(), DescribeKind(kind))}
}

// seatKindsFor says which seat kinds may issue a command (design §11).
func seatKindsFor(kind string) []string {
	prefix, _, _ := strings.Cut(kind, ".")
	switch prefix {
	case "timer":
		return []string{SeatHead, SeatTimekeeper}
	case "score", "mark", "marks", "checklist":
		return []string{SeatHead, SeatJudge}
	case "ring", "pair", "adjustment", "panel", "publish", "reopen", "ready":
		return []string{SeatHead}
	}
	return nil
}

// DescribeKind puts a command kind into the words of a refusal: "ring.create"
// is "create a ring". A kind without a verb is given as it is.
func DescribeKind(kind string) string {
	entity, verb, ok := strings.Cut(kind, ".")
	if !ok {
		return kind
	}
	return verb + " a " + strings.ReplaceAll(entity, "-", " ")
}
