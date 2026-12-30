package domain

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"tpz/internal/store"
)

// Day-of management beyond the record commands (Requirement 13, design §7):
// merging competitors and taking a merge back, removing a record nothing uses
// (13.9), ring breaks for the timing page (26.7), the live-routine guard that
// makes a change to a ring's current routine a confirmed step with a head
// judge notice (13.4), and the management view the organizer's boards are
// built from.

func init() {
	register("competitor.merge", func() Command { return &CompetitorMerge{} })
	register("competitor.unmerge", func() Command { return &CompetitorUnmerge{} })
	for record := range records {
		register(record+".delete", func() Command { return &RecordDelete{record: record} })
	}
	register("ring.break", func() Command { return &RingBreak{} })
	register("ring.break.remove", func() Command { return &RingBreakRemove{} })
}

// ---- competitor merge (13.1) ----

// CompetitorMerge folds one competitor into another: the source's entries
// move to the target and the source is retired. A competitor has one entry in
// an event, so in an event both are entered in the merge is refused, with the
// events named, until the organizer withdraws the source's entry; withdrawn,
// it stays on the source. Nothing with history is removed (design §7).
type CompetitorMerge struct {
	Into string `json:"into"`
	From string `json:"from"`
	// Moved is filled by the server for the record.
	Moved []string `json:"moved,omitempty"`
}

func (c *CompetitorMerge) Kind() string   { return "competitor.merge" }
func (c *CompetitorMerge) Target() string { return c.Into }

func (c *CompetitorMerge) prepare(p *prep) error {
	if c.Into == c.From {
		return reject(CodeInvalid, "from", "a competitor cannot be merged into itself")
	}
	into, err := GetCompetitor(p.tx, c.Into)
	if err != nil {
		return err
	}
	from, err := GetCompetitor(p.tx, c.From)
	if err != nil {
		return err
	}
	if into == nil || from == nil {
		return reject(CodeNotFound, "from", "no such competitor")
	}
	if from.Status == StatusRetired {
		return reject(CodeWrongState, "from", "%q was already merged or retired", from.Name)
	}
	rows, err := p.tx.Query("SELECT e.id, e.event_id, ev.name, e.status FROM entries e JOIN events ev ON ev.id=e.event_id WHERE e.competitor_id=? ORDER BY ev.ord, e.ord", c.From)
	if err != nil {
		return err
	}
	defer rows.Close()
	c.Moved = nil
	var clashes, withdrawn []string
	for rows.Next() {
		var id, event, name, status string
		if err := rows.Scan(&id, &event, &name, &status); err != nil {
			return err
		}
		var other string
		switch err := p.tx.QueryRow("SELECT status FROM entries WHERE event_id=? AND competitor_id=?", event, c.Into).Scan(&other); {
		case errors.Is(err, sql.ErrNoRows):
			c.Moved = append(c.Moved, id)
		case err != nil:
			return err
		case status == StatusWithdrawn:
			// The target's entry is the one that counts; this one stays here.
		case other == StatusWithdrawn:
			withdrawn = append(withdrawn, name)
		default:
			clashes = append(clashes, name)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(clashes) > 0 {
		return reject(CodeInUse, "from", "both competitors are entered in %s; withdraw the entry of %q there first", strings.Join(clashes, ", "), from.Name)
	}
	if len(withdrawn) > 0 {
		return reject(CodeInUse, "from", "%q has a withdrawn entry in %s; merge %q into %q instead", into.Name, strings.Join(withdrawn, ", "), into.Name, from.Name)
	}
	return nil
}

func (c *CompetitorMerge) apply(tx *sql.Tx) error {
	for _, id := range c.Moved {
		if err := exec(tx, "UPDATE entries SET competitor_id=? WHERE id=?", c.Into, id); err != nil {
			return err
		}
	}
	return exec(tx, "UPDATE competitors SET status=? WHERE id=?", StatusRetired, c.From)
}

// CompetitorUnmerge takes a merge back (13.9): the entries named, those the
// merge moved, go back to the competitor they came from, who is active again.
type CompetitorUnmerge struct {
	Into    string   `json:"into"`
	From    string   `json:"from"`
	Entries []string `json:"entries,omitempty"`
}

func (c *CompetitorUnmerge) Kind() string   { return "competitor.unmerge" }
func (c *CompetitorUnmerge) Target() string { return c.From }

func (c *CompetitorUnmerge) prepare(p *prep) error {
	from, err := GetCompetitor(p.tx, c.From)
	if err != nil {
		return err
	}
	if from == nil {
		return reject(CodeNotFound, "from", "no such competitor")
	}
	if from.Status != StatusRetired {
		return reject(CodeWrongState, "from", "%q is not merged into another competitor", from.Name)
	}
	for _, id := range c.Entries {
		e, err := GetEntry(p.tx, id)
		if err != nil {
			return err
		}
		if e == nil {
			return reject(CodeNotFound, "entries", "no such entry")
		}
		if e.CompetitorID != c.Into {
			return reject(CodeInvalid, "entries", "entry %q is not the merged competitor's", e.Key)
		}
		if err := uniqueEntry(p, e.EventID, c.From, id); err != nil {
			return err
		}
	}
	return nil
}

func (c *CompetitorUnmerge) apply(tx *sql.Tx) error {
	for _, id := range c.Entries {
		if err := exec(tx, "UPDATE entries SET competitor_id=? WHERE id=?", c.From, id); err != nil {
			return err
		}
	}
	return exec(tx, "UPDATE competitors SET status=? WHERE id=?", StatusActive, c.From)
}

// ---- removing a record nothing uses (13.9) ----

// RecordDelete removes a record nothing uses, which is how an addition is
// undone (13.9).
type RecordDelete struct {
	ID string `json:"id"`
	// Filled by the server, for the audit trail: the record is no longer there to name.
	Key        string `json:"key,omitempty"`
	Name       string `json:"name,omitempty"`
	Ring       string `json:"ring,omitempty"`       // an event's
	Event      string `json:"event,omitempty"`      // an entry's
	Competitor string `json:"competitor,omitempty"` // an entry's
	record     string // "ring", "event", "competitor" or "entry"
}

// recordUse is a table whose rows use a record, and which of them do.
type recordUse struct{ table, where string }

// records are what RecordDelete removes: the table, the columns that tell the
// audit trail what it was, and what uses one. Any row counts, whatever its
// status. The all-around's list, which uses an event, is in the settings.
var records = map[string]struct {
	table, columns string
	uses           []recordUse
}{
	"ring": {"rings", "key, name, '', '', ''", []recordUse{
		{"events", "ring_id=?"}, {"seats", "ring_id=?"}, {"layouts", "ring_id=?"}, {"breaks", "ring_id=?"},
		{"cursors", "ring_id=?"}, {"pairs", "ring_id=?"}, {"pending_moves", "ring_id=?"},
		{"display_queue", "ring_id=?"}, {"display_modes", "ring_id=?"},
		// A device keeps the ring it had a seat in, which uses it no longer.
		{"devices", "ring_id=? AND standby=1"},
	}},
	"event":      {"events", "key, name, ring_id, '', ''", []recordUse{{"entries", "event_id=?"}}},
	"competitor": {"competitors", "key, name, '', '', ''", []recordUse{{"entries", "competitor_id=?"}}},
	"entry": {"entries", "key, '', '', event_id, competitor_id", []recordUse{
		{"scores", "entry_id=?"}, {"marks", "entry_id=?"}, {"dones", "entry_id=?"},
		{"checklists", "entry_id=?"}, {"checklist_drafts", "entry_id=?"}, {"adjustments", "entry_id=?"},
		{"results", "entry_id=?"}, {"timers", "entry_id=?"}, {"pairs", "entry_a=?"}, {"pairs", "entry_b=?"},
		// No foreign key guards these: StandsAt reads the cursor's entry as one that is there.
		{"cursors", "entry_id=?"}, {"cursors", "skip_entry=?"},
	}},
}

func (c *RecordDelete) Kind() string   { return c.record + ".delete" }
func (c *RecordDelete) Target() string { return c.ID }

func (c *RecordDelete) prepare(p *prep) error {
	r := records[c.record]
	err := p.tx.QueryRow("SELECT "+r.columns+" FROM "+r.table+" WHERE id=?", c.ID).Scan(&c.Key, &c.Name, &c.Ring, &c.Event, &c.Competitor)
	if errors.Is(err, sql.ErrNoRows) {
		return reject(CodeNotFound, "id", "no such %s", c.record)
	}
	if err != nil {
		return err
	}
	for _, u := range r.uses {
		n, err := count(p.tx, "SELECT count(*) FROM "+u.table+" WHERE "+u.where, c.ID)
		if err != nil {
			return err
		}
		if n > 0 {
			return reject(CodeInUse, "id", "%s %q is still in use (%s)", c.record, cmp.Or(c.Name, c.Key), strings.ReplaceAll(u.table, "_", " "))
		}
	}
	if c.record == "event" {
		comp, err := GetCompetition(p.tx)
		if err != nil {
			return err
		}
		if slices.Contains(AllAroundConfigOf(comp.Settings).Events, c.ID) {
			return reject(CodeInUse, "id", "event %q is among the events of the all-around", c.Name)
		}
	}
	return nil
}

func (c *RecordDelete) apply(tx *sql.Tx) error {
	if c.record == "entry" {
		// Its routine was created with it.
		if err := exec(tx, "DELETE FROM routines WHERE entry_id=?", c.ID); err != nil {
			return err
		}
	}
	return exec(tx, "DELETE FROM "+records[c.record].table+" WHERE id=?", c.ID)
}

// ---- ring breaks (26.7) ----

// Break is a planned pause in a ring: lunch, an opening ceremony.
type Break struct {
	ID      string        `json:"id"`
	RingID  string        `json:"ring"`
	Label   string        `json:"label"`
	From    time.Time     `json:"from"`
	For     time.Duration `json:"for"`
	Removed bool          `json:"removed,omitempty"`
}

// ListBreaks returns a ring's breaks in time order, removed ones left out.
func ListBreaks(q DB, ringID string) ([]Break, error) {
	return queryAll(q, func(row scanner) (Break, error) {
		var b Break
		var from, dur int64
		if err := row.Scan(&b.ID, &b.RingID, &b.Label, &from, &dur); err != nil {
			return b, err
		}
		b.From, b.For = time.Unix(0, from).UTC(), time.Duration(dur)
		return b, nil
	}, "SELECT id, ring_id, label, from_wall, for_ns FROM breaks WHERE ring_id=? AND removed=0 ORDER BY from_wall", ringID)
}

// RingBreak adds a break to a ring.
type RingBreak struct {
	Ring  string        `json:"ring"`
	Label string        `json:"label"`
	From  time.Time     `json:"from"`
	For   time.Duration `json:"for"`
	ID    string        `json:"id"`
}

func (c *RingBreak) Kind() string   { return "ring.break" }
func (c *RingBreak) Target() string { return c.Ring }

func (c *RingBreak) prepare(p *prep) error {
	if err := requireActiveRing(p, c.Ring); err != nil {
		return err
	}
	if c.From.IsZero() {
		return reject(CodeInvalid, "from", "a break needs a start time")
	}
	if c.For <= 0 {
		return reject(CodeInvalid, "for", "a break needs a duration")
	}
	if c.Label == "" {
		c.Label = "Break"
	}
	c.ID = p.model.ids.New()
	return nil
}

func (c *RingBreak) apply(tx *sql.Tx) error {
	return exec(tx, "INSERT INTO breaks(id, ring_id, label, from_wall, for_ns, removed) VALUES (?, ?, ?, ?, ?, 0)", c.ID, c.Ring, c.Label, c.From.UnixNano(), int64(c.For))
}

// RingBreakRemove removes a break.
type RingBreakRemove struct {
	Ring string `json:"ring"`
	ID   string `json:"id"`
}

func (c *RingBreakRemove) Kind() string   { return "ring.break.remove" }
func (c *RingBreakRemove) Target() string { return c.Ring }

func (c *RingBreakRemove) prepare(p *prep) error {
	n, err := count(p.tx, "SELECT count(*) FROM breaks WHERE id=? AND ring_id=? AND removed=0", c.ID, c.Ring)
	if err != nil {
		return err
	}
	if n == 0 {
		return reject(CodeNotFound, "id", "no such break")
	}
	return nil
}

func (c *RingBreakRemove) apply(tx *sql.Tx) error {
	return exec(tx, "UPDATE breaks SET removed=1 WHERE id=?", c.ID)
}

// ---- the live-routine guard (13.4) ----

// liveGuard checks a management change against a ring's current routine:
// it needs the organizer's confirmation, and once confirmed the command
// records the ring so that the gateway notifies its head judge.
func liveGuard(p *prep, entryID, confirm, what string, needConfirm bool) (ring string, err error) {
	if p.req.Actor.Kind != store.ActorUser {
		return "", nil
	}
	current, entry, err := IsCurrent(p.tx, entryID)
	if err != nil || !current || entry == nil {
		return "", err
	}
	ev, err := GetEvent(p.tx, entry.EventID)
	if err != nil || ev == nil {
		return "", err
	}
	r, _ := GetRing(p.tx, ev.RingID)
	name := ev.RingID
	if r != nil {
		name = r.Name
	}
	if needConfirm && confirm != Confirmed {
		return "", &Rejection{Code: CodeConfirmation, Field: "confirm",
			Message: fmt.Sprintf("this %s is on the floor in %s now; confirm to change it anyway, and its head judge will be told", what, name),
			Details: map[string]string{"ring": ev.RingID, "ring_name": name}}
	}
	return ev.RingID, nil
}

// LiveChange is what the gateway reads from a confirmed change to a ring's
// current routine to notify the head judge (13.4).
type LiveChange struct {
	AffectsRing string `json:"affects_ring,omitempty"`
}

// ---- the management view ----

// ManageEvent is an event with its entries in running order.
type ManageEvent struct {
	Event
	RingName string        `json:"ring_name"`
	Entries  []ManageEntry `json:"entries"`
	Layout   *Layout       `json:"layout,omitempty"`
}

// ManageEntry is an entry with its routine's state. Its competitor is the
// identifier the entry carries, to be found in the view's competitors: the
// record itself in each entry would send every competitor once more for each
// event they are entered in.
type ManageEntry struct {
	Entry
	State     string `json:"state"`
	HasInputs bool   `json:"has_inputs"`
	Result    string `json:"result,omitempty"`
	Current   bool   `json:"current"`
	// Behind marks an entry its ring has passed without a published result,
	// which "next" does not come to again (13.11).
	Behind bool `json:"behind,omitempty"`
}

// ManageRing is a ring with its seats, layouts and breaks.
type ManageRing struct {
	Ring
	Seats   []Seat    `json:"seats"`
	Layouts []*Layout `json:"layouts"`
	Breaks  []Break   `json:"breaks"`
	Cursor  Cursor    `json:"cursor"`
}

// ManageRuleset is one ruleset version the competition can use.
type ManageRuleset struct {
	RulesetRef
	Name    string `json:"name"`
	Shipped bool   `json:"shipped"`
	Pairing bool   `json:"pairing"`
	// Difficulty says whether its entries declare difficulty (2.10).
	Difficulty bool `json:"difficulty"`
}

// ManageView is everything the organizer's boards show (Requirement 13,
// task 39): records including retired and withdrawn ones, since nothing
// with history is removed.
type ManageView struct {
	Competition *Competition        `json:"competition"`
	Labels      map[string][]string `json:"labels"`
	Rings       []ManageRing        `json:"rings"`
	Competitors []Competitor        `json:"competitors"`
	Events      []ManageEvent       `json:"events"`
	Rulesets    []ManageRuleset     `json:"rulesets"`
	Devices     []Device            `json:"devices"`
}

// BuildManageView builds the organizer's management view.
func (m *Model) BuildManageView(q DB) (*ManageView, error) {
	v := &ManageView{}
	var err error
	if v.Competition, err = GetCompetition(q); err != nil {
		return nil, err
	}
	if v.Labels, err = GetLabels(q); err != nil {
		return nil, err
	}
	rings, err := ListRings(q)
	if err != nil {
		return nil, err
	}
	ringNames := map[string]string{}
	current := map[string][]string{} // the entries on the floor, by ring
	behind := map[string]bool{}      // the entries their ring has left behind
	for _, r := range rings {
		ringNames[r.ID] = r.Name
		current[r.ID], _ = CurrentEntries(q, r.ID)
		mr := ManageRing{Ring: r}
		if mr.Seats, err = ListSeats(q, r.ID); err != nil {
			return nil, err
		}
		if r.Status == StatusActive {
			if mr.Layouts, err = RingLayouts(q, m.rulesets, r.ID); err != nil {
				return nil, err
			}
		}
		if mr.Breaks, err = ListBreaks(q, r.ID); err != nil {
			return nil, err
		}
		cur, err := GetCursor(q, r.ID)
		if err != nil {
			return nil, err
		}
		mr.Cursor = *cur
		order, err := RunningOrder(q, r.ID)
		if err != nil {
			return nil, err
		}
		passed, err := leftBehind(q, order, cur, current[r.ID])
		if err != nil {
			return nil, err
		}
		for _, o := range passed {
			behind[o.Entry.ID] = true
		}
		v.Rings = append(v.Rings, mr)
	}
	if v.Competitors, err = ListCompetitors(q); err != nil {
		return nil, err
	}
	events, err := ListEvents(q, "")
	if err != nil {
		return nil, err
	}
	// What the board shows of each entry is asked for once for the whole
	// competition: asked entry by entry it is thousands of queries (22.2).
	entries, err := entriesByEvent(q)
	if err != nil {
		return nil, err
	}
	states, err := queryMap(q, "SELECT entry_id, state FROM routines")
	if err != nil {
		return nil, err
	}
	inputs, err := entriesWithInputs(q)
	if err != nil {
		return nil, err
	}
	values, err := resultValues(q)
	if err != nil {
		return nil, err
	}
	for _, ev := range events {
		me := ManageEvent{Event: ev, RingName: ringNames[ev.RingID]}
		for _, e := range entries[ev.ID] {
			me.Entries = append(me.Entries, ManageEntry{Entry: e, State: stateIn(states, e.ID),
				HasInputs: inputs[e.ID], Result: values[e.ID], Current: slices.Contains(current[ev.RingID], e.ID), Behind: behind[e.ID]})
		}
		if ev.Status == StatusActive {
			me.Layout, _ = LayoutFor(q, m.rulesets, ev.RingID, ev.Ruleset)
		}
		v.Events = append(v.Events, me)
	}
	v.Rulesets = m.ManageRulesets(q)
	v.Devices, err = ListDevices(q)
	return v, err
}

// ManageRulesets lists the ruleset versions an event may reference, each with
// its name, whether it allows pairing, whether it has difficulty and whether it
// was shipped with the program: the manage view's list, and the one of /api/rulesets.
func (m *Model) ManageRulesets(q DB) []ManageRuleset {
	var out []ManageRuleset
	for _, ref := range m.rulesets.Refs(q) {
		mr := ManageRuleset{RulesetRef: ref, Shipped: m.rulesets.Shipped(ref)}
		if d, _ := m.rulesets.Get(q, ref); d != nil {
			mr.Name, mr.Pairing, mr.Difficulty = d.Name, d.Pairing, d.Declared != nil
		}
		out = append(out, mr)
	}
	return out
}
