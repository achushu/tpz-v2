// Package store is the competition store (design §2.1, stack.md S2): one
// SQLite database per competition location, holding an append-only log of
// accepted commands and the current state derived from it. A command's log
// row and its state changes are written in one transaction, so the two never
// disagree; the state can always be rebuilt from the log alone, and Verify
// checks that it is. Whole-competition export and restore are the competition
// log file in logfile.go (design §8.6).
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	_ "modernc.org/sqlite"
)

// FormatVersion is the store format this program writes. A location written
// by a newer version is refused on open without being modified (1.6); an
// older one is upgraded on open.
const FormatVersion = 2

// File names inside a competition location (1.2). The devices folder holds
// health history, kept apart from the log (design §2.6).
const (
	DatabaseFile  = "competition.sqlite"
	DevicesFolder = "devices"
)

// Model derives current state from log entries. The domain (task 9)
// implements it; the store only guarantees that Apply runs once per entry, in
// order, in the same transaction as the entry's append, and that replaying
// every entry into fresh tables reproduces the stored state.
type Model interface {
	// Schema returns statements that create the state tables when they do not
	// exist. They must create every table the model writes and nothing the
	// store owns.
	Schema() []string
	// Apply derives the state change of one accepted entry. It must depend on
	// the entry and the state alone, never on the clock or anything outside
	// the transaction, or replay cannot reproduce it.
	Apply(tx *sql.Tx, e Entry) error
}

// Aside is an optional second interface of a Model: tables that live in the
// store but are not derived from the log, so that replay neither rebuilds
// nor compares them. They hold what must travel with the competition yet
// stay out of the audit trail: organizer credentials and sessions, device
// identity hashes (21.6). Names must be distinct from the model's state
// tables.
type Aside interface {
	AsideSchema() []AsideTable
}

// AsideTable is one aside table: its name and the statement creating it.
type AsideTable struct {
	Name   string
	Create string
}

// Store is an open competition location.
type Store struct {
	location string
	db       *sql.DB
	readers  [readerGroups]*sql.DB // read-only, by Readers; see View
	model    Model
	clock    Clock
	aside    map[string]bool

	mu sync.Mutex // serialises writers; SQLite allows one at a time

	// exchange is held for reading by every use of db and readers, from its beginning to
	// its end, and for writing by Replace while it puts another database in
	// this one's place. Closing db does not wait for a transaction in
	// progress, and on Windows a file that is open cannot be moved. It is taken
	// after mu, and never inside itself: with Replace waiting, that would stop
	// both for good. So Transact lets go of it before it calls the listeners,
	// which read the store.
	exchange sync.RWMutex

	listeners struct {
		sync.Mutex
		fns []func([]Entry)
	}
}

// Readers names a group of read-only connections, which share nothing with
// the connection the commands use or with one another: however long a read
// takes, only its own group waits for it (22.2).
type Readers int

const (
	// Office is the one connection of the screens nobody in a ring waits for:
	// the organizer's, the public results' and the venue-wide display's.
	Office Readers = iota
	// Requests is for what is asked for now and then and may take long:
	// results, exports, the audit trail, timing, the public feed.
	Requests

	readerGroups
)

// connections is how many reads of a group run at once; the next one waits.
func (r Readers) connections() int {
	if r == Requests {
		return 2
	}
	return 1
}

// Subscribe registers fn to be called, after each committed transaction,
// with the entries it appended, in order and on the committing goroutine.
// The ring runtime schedules auto-advance from it and the gateway pushes
// views.
func (s *Store) Subscribe(fn func([]Entry)) {
	s.listeners.Lock()
	defer s.listeners.Unlock()
	s.listeners.fns = append(s.listeners.fns, fn)
}

func (s *Store) notify(entries []Entry) {
	if len(entries) == 0 {
		return
	}
	s.listeners.Lock()
	fns := append([]func([]Entry){}, s.listeners.fns...)
	s.listeners.Unlock()
	for _, fn := range fns {
		fn(entries)
	}
}

// Errors returned by Open and Restore. ErrNewerFormat is wrapped with the
// version found.
var (
	ErrNewerFormat   = errors.New("the location was written by a newer version of this program")
	ErrNotEmpty      = errors.New("the location already holds data")
	ErrStateMismatch = errors.New("the stored state does not match the state rebuilt from the log")
)

// Open opens the competition store in a location, creating it when the
// location is empty or does not exist. The clock stamps appended entries; nil
// means a new run clock.
func Open(location string, model Model, clock Clock) (*Store, error) {
	if clock == nil {
		clock = NewRun()
	}
	if err := os.MkdirAll(filepath.Join(location, DevicesFolder), 0o755); err != nil {
		return nil, err
	}
	s := &Store{location: location, model: model, clock: clock, aside: map[string]bool{}}
	if err := s.openFiles(); err != nil {
		return nil, err
	}
	if a, ok := model.(Aside); ok {
		for _, t := range a.AsideSchema() {
			s.aside[t.Name] = true
		}
	}
	if err := s.initialise(context.Background()); err != nil {
		s.closeFiles()
		return nil, err
	}
	return s, nil
}

// openFiles opens the store's connections to its database. The reading ones
// touch the file when they are first used, which must be after initialise.
func (s *Store) openFiles() error {
	path := filepath.Join(s.location, DatabaseFile)
	db, err := openDB(path, false)
	if err != nil {
		return err
	}
	var readers [readerGroups]*sql.DB
	for r := range readerGroups {
		if readers[r], err = openDB(path, true); err != nil {
			for _, opened := range readers[:r] {
				opened.Close()
			}
			db.Close()
			return err
		}
		readers[r].SetMaxOpenConns(r.connections())
	}
	s.db, s.readers = db, readers
	return nil
}

// closeFiles closes the store's connections, the writing one last: SQLite
// tidies the journal away with the last connection to a database, and one
// that only reads cannot.
func (s *Store) closeFiles() error {
	var errs []error
	for _, r := range s.readers {
		errs = append(errs, r.Close())
	}
	return errors.Join(append(errs, s.db.Close())...)
}

// openDB opens one SQLite file. The pragmas here are per connection and do
// not modify the file; the journal mode, which does, is set in initialise
// after the format version has been checked.
func openDB(path string, readOnly bool) (*sql.DB, error) {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(10000)")
	q.Add("_pragma", "foreign_keys(ON)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Set("_time_format", "sqlite")
	if readOnly {
		q.Set("mode", "ro")
	}
	dsn := "file:" + filepath.ToSlash(path) + "?" + q.Encode()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection: writes are serialised anyway, and a single connection
	// keeps session pragmas and transactions simple. openFiles allows a group
	// of readers more.
	db.SetMaxOpenConns(1)
	return db, nil
}

// initialise checks the format version, upgrades an older store, and creates
// the schema for a new one.
func (s *Store) initialise(ctx context.Context) error {
	version, err := formatVersion(ctx, s.db)
	if err != nil {
		return err
	}
	if version > FormatVersion {
		return fmt.Errorf("%w (format %d; this program reads up to %d)", ErrNewerFormat, version, FormatVersion)
	}
	if _, err := s.db.ExecContext(ctx, "PRAGMA journal_mode=WAL"); err != nil {
		return fmt.Errorf("setting journal mode: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if version == 0 {
		if err := createSchema(tx, s.model); err != nil {
			return err
		}
	} else {
		if err := upgrade(tx, version); err != nil {
			return err
		}
		// Model tables are created if missing so that a model gaining a table
		// in a later version still opens an older store.
		for _, stmt := range s.model.Schema() {
			if _, err := tx.Exec(stmt); err != nil {
				return fmt.Errorf("model schema: %w", err)
			}
		}
	}
	if a, ok := s.model.(Aside); ok {
		for _, t := range a.AsideSchema() {
			if _, err := tx.Exec(t.Create); err != nil {
				return fmt.Errorf("aside schema %s: %w", t.Name, err)
			}
		}
	}
	return tx.Commit()
}

// formatVersion reads the format version row; 0 means an empty database.
func formatVersion(ctx context.Context, db *sql.DB) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='meta'").Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("reading the store: %w", err)
	}
	if n == 0 {
		return 0, nil
	}
	var v string
	if err := db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key='format_version'").Scan(&v); err != nil {
		return 0, fmt.Errorf("reading the format version: %w", err)
	}
	version, err := strconv.Atoi(v)
	if err != nil || version < 1 {
		return 0, fmt.Errorf("the store's format version %q is not a number", v)
	}
	return version, nil
}

// storeSchema is the store's own tables: meta, the log and the triggers that
// keep the log append-only (18.1). Every other table belongs to the model
// and is state derived from the log.
var storeSchema = []string{
	`CREATE TABLE IF NOT EXISTS meta (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS log (
		seq        INTEGER PRIMARY KEY,
		run        TEXT    NOT NULL,
		mono       INTEGER NOT NULL,
		wall       INTEGER NOT NULL,
		actor_kind TEXT    NOT NULL,
		actor      TEXT    NOT NULL,
		device     TEXT    NOT NULL,
		command_id TEXT    NOT NULL UNIQUE,
		kind       TEXT    NOT NULL,
		target     TEXT    NOT NULL,
		payload    BLOB    NOT NULL
	)`,
	`CREATE TRIGGER IF NOT EXISTS log_no_update BEFORE UPDATE ON log
		BEGIN SELECT RAISE(ABORT, 'the log is append-only'); END`,
	`CREATE TRIGGER IF NOT EXISTS log_no_delete BEFORE DELETE ON log
		BEGIN SELECT RAISE(ABORT, 'the log is append-only'); END`,
}

// storeTables are the tables excluded from state comparison.
var storeTables = map[string]bool{"meta": true, "log": true}

func createSchema(tx *sql.Tx, model Model) error {
	for _, stmt := range storeSchema {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("store schema: %w", err)
		}
	}
	for _, stmt := range model.Schema() {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("model schema: %w", err)
		}
	}
	_, err := tx.Exec("INSERT INTO meta(key, value) VALUES ('format_version', ?)", strconv.Itoa(FormatVersion))
	return err
}

// upgrades holds one step per earlier format version, run in order on open
// (1.6, design §8.6). Format 2 (Phase 7) stores each Result's tie-break
// values beside it; the model's new tables are created by the schema pass
// that follows an upgrade.
var upgrades = map[int]func(tx *sql.Tx) error{
	1: func(tx *sql.Tx) error {
		_, err := tx.Exec("ALTER TABLE results ADD COLUMN tie_values TEXT NOT NULL DEFAULT ''")
		return err
	},
}

func upgrade(tx *sql.Tx, from int) error {
	for v := from; v < FormatVersion; v++ {
		step, ok := upgrades[v]
		if !ok {
			return fmt.Errorf("no upgrade from store format %d", v)
		}
		if err := step(tx); err != nil {
			return fmt.Errorf("upgrading store format %d: %w", v, err)
		}
		if _, err := tx.Exec("UPDATE meta SET value=? WHERE key='format_version'", strconv.Itoa(v+1)); err != nil {
			return err
		}
	}
	return nil
}

// Location is the competition location the store was opened in.
func (s *Store) Location() string { return s.location }

// Now is the store's clock: the server time entries are stamped with. The
// gateway hands the same clock to clients, so that their estimates and the
// log share one run.
func (s *Store) Now() Stamp { return s.clock.Now() }

// Close closes the store.
func (s *Store) Close() error {
	s.exchange.RLock()
	defer s.exchange.RUnlock()
	return s.closeFiles()
}

// Meta reads an operational setting kept with the store but outside the log
// and the derived state, such as the address the competition was last served
// on (1.3). It returns "" when unset.
func (s *Store) Meta(ctx context.Context, key string) (string, error) {
	s.exchange.RLock()
	defer s.exchange.RUnlock()
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key=?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetMeta writes an operational setting. The format version cannot be set.
func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	if key == "format_version" {
		return errors.New("the format version is not a setting")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exchange.RLock()
	defer s.exchange.RUnlock()
	_, err := s.db.ExecContext(ctx, "INSERT INTO meta(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}

// Read runs a read-only transaction over the current state and the log, on
// the connection the commands use: it is for commands and for what the rings
// wait for, and it must be short, since every command waits for it. Anything
// else is read through View.
func (s *Store) Read(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return s.read(ctx, func() *sql.DB { return s.db }, fn)
}

// View runs a read-only transaction like Read's on a connection of the group
// given. It sees every command accepted before its first query, and no command
// waits for it.
func (s *Store) View(ctx context.Context, r Readers, fn func(tx *sql.Tx) error) error {
	return s.read(ctx, func() *sql.DB { return s.readers[r] }, fn)
}

// read is Read and View over the connections that db returns, which is asked
// under the exchange lock since Replace changes them.
func (s *Store) read(ctx context.Context, db func() *sql.DB, fn func(tx *sql.Tx) error) error {
	s.exchange.RLock()
	defer s.exchange.RUnlock()
	tx, err := db().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return fn(tx)
}

// IsEmptyLocation reports whether a location can receive a restore: it does
// not exist, or is a directory with nothing in it. Otherwise it returns what
// is there, for the refusal's reason (2.12).
func IsEmptyLocation(location string) (empty bool, contents []string, err error) {
	entries, err := os.ReadDir(location)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	for _, e := range entries {
		contents = append(contents, e.Name())
	}
	return len(contents) == 0, contents, nil
}
