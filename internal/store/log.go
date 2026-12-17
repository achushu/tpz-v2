package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Actor kinds: who issued a command (design §2.1).
const (
	ActorSeat   = "seat"
	ActorUser   = "user"
	ActorDevice = "device" // a connected device that holds no seat yet
	ActorSystem = "system" // the server itself, e.g. auto-advance or restart recovery
)

// Actor is the seat or user a command is attributed to.
type Actor struct {
	Kind string
	ID   string
}

// Command is an accepted command about to be logged (design §6.1). The store
// does not interpret it beyond stamping and storing it; the command handler
// (task 12) decides acceptance, and the Model derives state from the entry.
type Command struct {
	// ID is the client-generated command identifier, unique in the log (16.6).
	ID     string
	Actor  Actor
	Device string
	// Kind names the command; Target the ring, routine or entity it applies to.
	Kind   string
	Target string
	// Payload is the command's JSON body.
	Payload json.RawMessage
}

// Entry is one row of the log: a command with its sequence number and stamp.
type Entry struct {
	Seq   int64
	Stamp Stamp
	Command
}

// ErrDuplicateCommand is returned when a command identifier is already in the
// log; the original entry is returned alongside it so that the caller can
// answer the retry as before (16.6).
var ErrDuplicateCommand = errors.New("the command identifier is already in the log")

// Append logs one command and applies it to the state in one transaction.
// It returns the entry as stored.
func (s *Store) Append(ctx context.Context, cmd Command) (Entry, error) {
	var entry Entry
	_, err := s.Transact(ctx, func(tx *Tx) error {
		var err error
		entry, err = tx.Append(cmd)
		return err
	})
	return entry, err
}

// Tx is a write transaction: the current state, readable through SQL, and
// the log, which Append extends. Each appended command is applied at once,
// so that a later command in the same transaction sees the records an
// earlier one created, and all of them commit or none does.
type Tx struct {
	*sql.Tx
	s       *Store
	entries []Entry
}

// FindCommand returns the log entry for a command identifier, or nil, as
// seen by the transaction. Reads from a Store method would wait on the
// connection the transaction holds; use this inside Transact.
func (t *Tx) FindCommand(id string) (*Entry, error) {
	return findCommand(t.Tx, id)
}

// Append logs one command and applies it to the state within the
// transaction. The entry is returned as it will be stored.
func (t *Tx) Append(cmd Command) (Entry, error) {
	e, err := t.s.appendTx(t.Tx, cmd)
	if err != nil {
		return Entry{}, err
	}
	t.entries = append(t.entries, e)
	return e, nil
}

// Transact runs fn inside a write transaction. fn reads the current state
// and appends the commands it accepts; an error from fn (a rejection) rolls
// everything back and is returned. The entries appended are returned in log
// order once committed.
func (s *Store) Transact(ctx context.Context, fn func(tx *Tx) error) ([]Entry, error) {
	entries, err := s.transact(ctx, fn)
	if err != nil {
		return nil, err
	}
	s.notify(entries) // with no lock held: the listeners read the store
	return entries, nil
}

func (s *Store) transact(ctx context.Context, fn func(tx *Tx) error) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exchange.RLock()
	defer s.exchange.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t := &Tx{Tx: tx, s: s}
	if err := fn(t); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("committing: %w", err)
	}
	return t.entries, nil
}

func (s *Store) appendTx(tx *sql.Tx, cmd Command) (Entry, error) {
	if err := cmd.check(); err != nil {
		return Entry{}, err
	}
	if prev, err := findCommand(tx, cmd.ID); err != nil {
		return Entry{}, err
	} else if prev != nil {
		return *prev, ErrDuplicateCommand
	}
	e := Entry{Stamp: s.clock.Now(), Command: cmd}
	if len(e.Payload) == 0 {
		e.Payload = json.RawMessage("null")
	}
	res, err := tx.Exec(`INSERT INTO log(run, mono, wall, actor_kind, actor, device, command_id, kind, target, payload)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.Stamp.Run, int64(e.Stamp.Mono), e.Stamp.Wall.UnixNano(),
		e.Actor.Kind, e.Actor.ID, e.Device, e.ID, e.Kind, e.Target, []byte(e.Payload))
	if err != nil {
		return Entry{}, fmt.Errorf("appending to the log: %w", err)
	}
	e.Seq, err = res.LastInsertId()
	if err != nil {
		return Entry{}, err
	}
	// Round-trip the wall clock through its stored form so that the entry
	// returned equals the entry read back.
	e.Stamp.Wall = time.Unix(0, e.Stamp.Wall.UnixNano()).UTC()
	if err := s.model.Apply(tx, e); err != nil {
		return Entry{}, fmt.Errorf("applying %s: %w", e.Kind, err)
	}
	return e, nil
}

func (c Command) check() error {
	switch {
	case strings.TrimSpace(c.ID) == "":
		return errors.New("a command needs an identifier")
	case c.Kind == "":
		return errors.New("a command needs a kind")
	case c.Actor.Kind != ActorSeat && c.Actor.Kind != ActorUser && c.Actor.Kind != ActorDevice && c.Actor.Kind != ActorSystem:
		return fmt.Errorf("unknown actor kind %q", c.Actor.Kind)
	case len(c.Payload) > 0 && !json.Valid(c.Payload):
		return errors.New("the payload is not valid JSON")
	}
	return nil
}

const entryColumns = "seq, run, mono, wall, actor_kind, actor, device, command_id, kind, target, payload"

type rowScanner interface{ Scan(dest ...any) error }

func scanEntry(r rowScanner) (Entry, error) {
	var e Entry
	var mono, wall int64
	var payload []byte
	err := r.Scan(&e.Seq, &e.Stamp.Run, &mono, &wall, &e.Actor.Kind, &e.Actor.ID, &e.Device, &e.ID, &e.Kind, &e.Target, &payload)
	if err != nil {
		return Entry{}, err
	}
	e.Stamp.Mono = time.Duration(mono)
	e.Stamp.Wall = time.Unix(0, wall).UTC()
	e.Payload = json.RawMessage(payload)
	return e, nil
}

type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func findCommand(q querier, id string) (*Entry, error) {
	e, err := scanEntry(q.QueryRow("SELECT "+entryColumns+" FROM log WHERE command_id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// FindCommand returns the log entry for a command identifier, or nil.
func (s *Store) FindCommand(ctx context.Context, id string) (*Entry, error) {
	var found *Entry
	err := s.Read(ctx, func(tx *sql.Tx) error {
		var err error
		found, err = findCommand(tx, id)
		return err
	})
	return found, err
}

// Entries returns log entries with seq > after, at most limit (0 for all), in
// order. The log is long at the end of a day: this is for requests (View), not
// for commands.
func (s *Store) Entries(ctx context.Context, after int64, limit int) ([]Entry, error) {
	var entries []Entry
	err := s.View(ctx, Requests, func(tx *sql.Tx) error {
		var err error
		entries, err = readEntries(tx, after, limit)
		return err
	})
	return entries, err
}

func readEntries(q querier, after int64, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = -1
	}
	rows, err := q.Query("SELECT "+entryColumns+" FROM log WHERE seq > ? ORDER BY seq LIMIT ?", after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// LastSeq returns the sequence number of the last entry, 0 for an empty log.
func (s *Store) LastSeq(ctx context.Context) (int64, error) {
	s.exchange.RLock()
	defer s.exchange.RUnlock()
	return s.lastSeq(ctx)
}

// lastSeq is LastSeq for a caller that holds the exchange lock.
func (s *Store) lastSeq(ctx context.Context) (int64, error) {
	var seq int64
	err := s.db.QueryRowContext(ctx, "SELECT coalesce(max(seq), 0) FROM log").Scan(&seq)
	return seq, err
}
