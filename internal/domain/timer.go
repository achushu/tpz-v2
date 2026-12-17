package domain

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"tpz/internal/store"
)

// Instant is a moment in server time as a client estimated it at the tap
// (design §6.4): the server run, the monotonic reading, the wall-clock time
// for display, and the estimate's uncertainty. Intervals within one run are
// monotonic differences; across runs they fall back to the wall clock.
type Instant struct {
	Run         string        `json:"run,omitempty"`
	Mono        time.Duration `json:"mono"`
	Wall        time.Time     `json:"wall"`
	Uncertainty time.Duration `json:"uncertainty,omitempty"`
}

// Stamp converts the instant for interval arithmetic.
func (i Instant) Stamp() store.Stamp { return store.Stamp{Run: i.Run, Mono: i.Mono, Wall: i.Wall} }

// IsZero reports whether the instant was left unset.
func (i Instant) IsZero() bool { return i.Wall.IsZero() }

// Since returns the interval from o to i (see store.Stamp.Since).
func (i Instant) Since(o Instant) (time.Duration, bool) { return i.Stamp().Since(o.Stamp()) }

func checkInstant(i Instant, field string) error {
	if i.IsZero() {
		return reject(CodeInvalid, field, "the tap needs its instant in server time; a device without a clock estimate cannot time (6.6)")
	}
	return nil
}

// Timer is a routine's timing (6.1–6.5). It belongs to the routine, not to
// a device; it is independent of the routine's state.
type Timer struct {
	EntryID   string      `json:"entry"`
	Start     *Instant    `json:"start,omitempty"`
	StartedBy store.Actor `json:"started_by,omitempty"`
	Stop      *Instant    `json:"stop,omitempty"`
	StoppedBy store.Actor `json:"stopped_by,omitempty"`
}

// Running reports whether the timer was started and not stopped.
func (t *Timer) Running() bool { return t != nil && t.Start != nil && t.Stop == nil }

// Duration returns the timed duration once stopped; spansRuns flags a
// duration that had to fall back to the wall clock.
func (t *Timer) Duration() (d time.Duration, ok bool, spansRuns bool) {
	if t == nil || t.Start == nil || t.Stop == nil {
		return 0, false, false
	}
	d, spans := t.Stop.Since(*t.Start)
	return d, true, spans
}

// GetTimer returns an entry's timer, nil when it was never started.
func GetTimer(q DB, entryID string) (*Timer, error) {
	t := &Timer{EntryID: entryID}
	var start, stop Instant
	var startBy, stopBy, startKind, stopKind sql.NullString
	var stopWall sql.NullInt64
	var stopRun sql.NullString
	var stopMono sql.NullInt64
	var startWall int64
	err := q.QueryRow(`SELECT start_run, start_mono, start_wall, start_by_kind, start_by, stop_run, stop_mono, stop_wall, stop_by_kind, stop_by
		FROM timers WHERE entry_id=?`, entryID).Scan(&start.Run, &start.Mono, &startWall, &startKind, &startBy, &stopRun, &stopMono, &stopWall, &stopKind, &stopBy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	start.Wall = time.Unix(0, startWall).UTC()
	t.Start = &start
	t.StartedBy = store.Actor{Kind: startKind.String, ID: startBy.String}
	if stopWall.Valid {
		stop.Run, stop.Mono, stop.Wall = stopRun.String, time.Duration(stopMono.Int64), time.Unix(0, stopWall.Int64).UTC()
		t.Stop = &stop
		t.StoppedBy = store.Actor{Kind: stopKind.String, ID: stopBy.String}
	}
	return t, nil
}

func init() {
	register("timer.start", func() Command { return &TimerStart{} })
	register("timer.stop", func() Command { return &TimerStop{} })
	register("timer.reset", func() Command { return &TimerReset{} })
}

// requireTimable checks that an entry is a current, unpublished routine
// whose ring the sender's seat is in. It returns the entry.
func requireTimable(p *prep, entryID string) (*Entry, error) {
	current, entry, err := IsCurrent(p.tx, entryID)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, reject(CodeNotFound, "entry", "no such routine")
	}
	if !current {
		return nil, reject(CodeWrongState, "entry", "the routine is not the ring's current one")
	}
	r, err := GetRoutine(p.tx, entryID)
	if err != nil {
		return nil, err
	}
	if r == nil || r.State == RoutinePublished {
		return nil, reject(CodeWrongState, "entry", "the routine is published; reopen it first")
	}
	event, err := GetEvent(p.tx, entry.EventID)
	if err != nil {
		return nil, err
	}
	if err := requireRingSeat(p, event.RingID); err != nil {
		return nil, err
	}
	return entry, nil
}

// TimerStart starts a routine's timer at the tap's instant (6.1, 6.2). For a
// pair it starts both routines (23.6); Entries lists what it started. A
// partner that was timed already, because only this routine's timing was
// reset (6.4), or that is published keeps its time, and this one starts
// alone. A timer already started refuses the tap as stale, so that two seats
// tapping at nearly the same moment produce one start, recorded with whoever
// was first (6.3).
type TimerStart struct {
	Entry   string      `json:"entry"`
	At      Instant     `json:"at"`
	Entries []string    `json:"entries,omitempty"`
	By      store.Actor `json:"by"`
}

func (c *TimerStart) Kind() string   { return "timer.start" }
func (c *TimerStart) Target() string { return c.Entry }

func (c *TimerStart) prepare(p *prep) error {
	if err := checkInstant(c.At, "at"); err != nil {
		return err
	}
	entry, err := requireTimable(p, c.Entry)
	if err != nil {
		return err
	}
	paired, err := pairedEntries(p.tx, entry)
	if err != nil {
		return err
	}
	c.Entries = nil
	for _, id := range paired {
		t, err := GetTimer(p.tx, id)
		if err != nil {
			return err
		}
		if id != entry.ID {
			r, err := GetRoutine(p.tx, id)
			if err != nil {
				return err
			}
			if t == nil && r != nil && r.State != RoutinePublished {
				c.Entries = append(c.Entries, id)
			}
			continue
		}
		c.Entries = append(c.Entries, id)
		if t != nil {
			return &Rejection{Code: CodeStale, Field: "entry", Message: fmt.Sprintf("the timer was already started by the %s at %s; this tap is not recorded", actorName(t.StartedBy), t.Start.Wall.Format("15:04:05.000")), Details: t}
		}
	}
	c.By = p.req.Actor
	return nil
}

// pairedEntries returns the entry and its active partner, when paired.
func pairedEntries(q DB, entry *Entry) ([]string, error) {
	event, err := GetEvent(q, entry.EventID)
	if err != nil {
		return nil, err
	}
	cur, err := GetCursor(q, event.RingID)
	if err != nil {
		return nil, err
	}
	if cur.PairID != "" {
		pair, err := GetPair(q, cur.PairID)
		if err != nil {
			return nil, err
		}
		if pair != nil && (pair.EntryA == entry.ID || pair.EntryB == entry.ID) {
			return []string{pair.EntryA, pair.EntryB}, nil
		}
	}
	return []string{entry.ID}, nil
}

func actorName(a store.Actor) string {
	switch a.Kind {
	case store.ActorSeat:
		return "seat " + a.ID
	case store.ActorUser:
		return "organizer"
	}
	return a.Kind
}

func (c *TimerStart) apply(tx *sql.Tx) error {
	for _, id := range c.Entries {
		if err := exec(tx, `INSERT INTO timers(entry_id, start_run, start_mono, start_wall, start_by_kind, start_by) VALUES (?, ?, ?, ?, ?, ?)`,
			id, c.At.Run, int64(c.At.Mono), c.At.Wall.UnixNano(), c.By.Kind, c.By.ID); err != nil {
			return err
		}
	}
	return nil
}

// TimerStop stops one routine's timer at the tap's instant. Routines of a
// pair stop separately (23.6). A stop that finds the timer stopped is a
// late tap and is refused as stale, so that two seats tapping at nearly the
// same moment produce one stop, recorded with whoever was first (6.3) —
// unless it is sent with Again: the stop was pressed on a timer its device
// showed as stopped, to take the time again (6.4). That one replaces the
// stop instant, the start standing, where its instant is the later of the
// two; the latest such press is the routine's time.
type TimerStop struct {
	Entry string      `json:"entry"`
	At    Instant     `json:"at"`
	Again bool        `json:"again,omitempty"`
	By    store.Actor `json:"by"`
}

func (c *TimerStop) Kind() string   { return "timer.stop" }
func (c *TimerStop) Target() string { return c.Entry }

func (c *TimerStop) prepare(p *prep) error {
	if err := checkInstant(c.At, "at"); err != nil {
		return err
	}
	if _, err := requireTimable(p, c.Entry); err != nil {
		return err
	}
	t, err := GetTimer(p.tx, c.Entry)
	if err != nil {
		return err
	}
	switch {
	case t == nil:
		return reject(CodeStale, "entry", "the timer has not been started")
	case t.Stop != nil && !c.Again:
		return &Rejection{Code: CodeStale, Field: "entry", Message: fmt.Sprintf("the timer was already stopped by the %s at %s; this tap is not recorded", actorName(t.StoppedBy), t.Stop.Wall.Format("15:04:05.000")), Details: t}
	case t.Stop != nil:
		// Taken again: only a later press moves the stop, so that of two the later stands
		// whichever arrives first.
		if d, _ := c.At.Since(*t.Stop); d <= 0 {
			return &Rejection{Code: CodeStale, Field: "entry", Message: fmt.Sprintf("the timer was stopped later, by the %s at %s; this tap is not recorded", actorName(t.StoppedBy), t.Stop.Wall.Format("15:04:05.000")), Details: t}
		}
	}
	if d, _ := c.At.Since(*t.Start); d < 0 {
		return reject(CodeInvalid, "at", "the stop instant is before the start")
	}
	c.By = p.req.Actor
	return nil
}

func (c *TimerStop) apply(tx *sql.Tx) error {
	return exec(tx, `UPDATE timers SET stop_run=?, stop_mono=?, stop_wall=?, stop_by_kind=?, stop_by=? WHERE entry_id=?`,
		c.At.Run, int64(c.At.Mono), c.At.Wall.UnixNano(), c.By.Kind, c.By.ID, c.Entry)
}

// TimerReset discards a routine's timing so that it can be started again
// (6.4), after confirmation.
type TimerReset struct {
	Entry   string `json:"entry"`
	Confirm string `json:"confirm,omitempty"`
}

func (c *TimerReset) Kind() string   { return "timer.reset" }
func (c *TimerReset) Target() string { return c.Entry }

func (c *TimerReset) prepare(p *prep) error {
	if _, err := requireTimable(p, c.Entry); err != nil {
		return err
	}
	t, err := GetTimer(p.tx, c.Entry)
	if err != nil {
		return err
	}
	if t == nil {
		return reject(CodeWrongState, "entry", "the timer has not been started")
	}
	if c.Confirm != Confirmed {
		return &Rejection{Code: CodeConfirmation, Field: "confirm", Message: "this discards the routine's timing; confirm to restart the timer", Details: t}
	}
	return nil
}

func (c *TimerReset) apply(tx *sql.Tx) error {
	return exec(tx, "DELETE FROM timers WHERE entry_id=?", c.Entry)
}
