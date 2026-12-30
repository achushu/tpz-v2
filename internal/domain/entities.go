package domain

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Statuses.
const (
	// Competition status (design §3).
	StatusSetup    = "setup"
	StatusRunning  = "running"
	StatusPaused   = "paused"
	StatusFinished = "finished"

	// Rings, events and competitors are retired; one nothing uses is removed
	// when its addition is undone (13.2, 13.9, design §7).
	StatusActive  = "active"
	StatusRetired = "retired"

	// Entries are withdrawn and reinstated (13.5).
	StatusWithdrawn = "withdrawn"

	// Routine states (5.1).
	RoutineScoring   = "scoring"
	RoutinePublished = "published"
)

// Label categories (2.9): the three category fields of competitors and
// events, whose values are labels the competition defines.
const (
	CategoryGender     = "gender"
	CategoryAgeGroup   = "age-group"
	CategoryExperience = "experience"
)

// Categories lists the label categories in display order.
var Categories = []string{CategoryGender, CategoryAgeGroup, CategoryExperience}

func isCategory(c string) bool {
	for _, k := range Categories {
		if k == c {
			return true
		}
	}
	return false
}

// Settings are the competition's settings (design §3), kept as a JSON object
// so that later tasks add keys without a format change. Each task that uses a
// setting defines its key and default where it reads it.
type Settings map[string]any

// Competition is the one competition a store holds.
type Competition struct {
	Name     string   `json:"name"`
	Theme    string   `json:"theme"`
	Status   string   `json:"status"`
	Settings Settings `json:"settings"`
}

// Ring is a competition area with its own seats and running order.
type Ring struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Name   string `json:"name"`
	Order  string `json:"order"`
	Status string `json:"status"`
}

// Competitor is a registered athlete (2.9).
type Competitor struct {
	ID            string `json:"id"`
	Key           string `json:"key"`
	Name          string `json:"name"`
	Bib           string `json:"bib"`
	Team          string `json:"team"`
	Gender        string `json:"gender"`
	AgeGroup      string `json:"age_group"`
	Experience    string `json:"experience"`
	Contact       string `json:"contact"`
	PublicBibOnly bool   `json:"public_bib_only"`
	Status        string `json:"status"`
}

// RulesetRef names a ruleset version (3.5).
type RulesetRef struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

func (r RulesetRef) String() string { return fmt.Sprintf("%s v%d", r.ID, r.Version) }

// Event is a judged category in a ring, under one ruleset version.
type Event struct {
	ID             string            `json:"id"`
	Key            string            `json:"key"`
	Name           string            `json:"name"`
	RingID         string            `json:"ring"`
	Order          string            `json:"order"`
	Ruleset        RulesetRef        `json:"ruleset"`
	Style          string            `json:"style"`
	Labels         map[string]string `json:"labels"`
	PairingAllowed bool              `json:"pairing_allowed"`
	Status         string            `json:"status"`
}

// Entry is a competitor's participation in an event, in running order.
type Entry struct {
	ID           string `json:"id"`
	Key          string `json:"key"`
	EventID      string `json:"event"`
	CompetitorID string `json:"competitor"`
	Order        string `json:"order"`
	Status       string `json:"status"`
	// Declared is the declared content, one text per section in the
	// ruleset's notation (2.10); nil when none was given.
	Declared []string `json:"declared,omitempty"`
}

// Routine is the performance of an entry (5.1, D22). One exists per entry
// from the entry's creation.
type Routine struct {
	ID      string `json:"id"`
	EntryID string `json:"entry"`
	State   string `json:"state"`
	Attempt int    `json:"attempt"`
	// Review is set while a reopened routine awaits its republish (12.2).
	Review bool `json:"review,omitempty"`
}

// DB is what the queries read from: a *sql.Tx or *sql.DB.
type DB interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

// GetCompetition returns the competition, or nil when none has been created.
func GetCompetition(q DB) (*Competition, error) {
	var c Competition
	var settings string
	err := q.QueryRow("SELECT name, theme, status, settings FROM competition WHERE id=1").Scan(&c.Name, &c.Theme, &c.Status, &settings)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(settings), &c.Settings); err != nil {
		return nil, err
	}
	return &c, nil
}

// GetLabels returns the defined labels per category, in order.
func GetLabels(q DB) (map[string][]string, error) {
	rows, err := q.Query("SELECT category, value FROM labels ORDER BY category, pos")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var c, v string
		if err := rows.Scan(&c, &v); err != nil {
			return nil, err
		}
		out[c] = append(out[c], v)
	}
	return out, rows.Err()
}

const ringColumns = "id, key, name, ord, status"

func scanRing(r scanner) (Ring, error) {
	var x Ring
	err := r.Scan(&x.ID, &x.Key, &x.Name, &x.Order, &x.Status)
	return x, err
}

// GetRing returns a ring by id, or nil.
func GetRing(q DB, id string) (*Ring, error) {
	x, err := scanRing(q.QueryRow("SELECT "+ringColumns+" FROM rings WHERE id=?", id))
	return optional(&x, err)
}

// ListRings returns every ring in order, retired ones included.
func ListRings(q DB) ([]Ring, error) {
	return queryAll(q, scanRing, "SELECT "+ringColumns+" FROM rings ORDER BY ord")
}

const competitorColumns = "id, key, name, bib, team, gender, age_group, experience, contact, public_bib_only, status"

func scanCompetitor(r scanner) (Competitor, error) {
	var x Competitor
	err := r.Scan(&x.ID, &x.Key, &x.Name, &x.Bib, &x.Team, &x.Gender, &x.AgeGroup, &x.Experience, &x.Contact, &x.PublicBibOnly, &x.Status)
	return x, err
}

// GetCompetitor returns a competitor by id, or nil.
func GetCompetitor(q DB, id string) (*Competitor, error) {
	x, err := scanCompetitor(q.QueryRow("SELECT "+competitorColumns+" FROM competitors WHERE id=?", id))
	return optional(&x, err)
}

// ListCompetitors returns every competitor, by name then key.
func ListCompetitors(q DB) ([]Competitor, error) {
	return queryAll(q, scanCompetitor, "SELECT "+competitorColumns+" FROM competitors ORDER BY name, key")
}

const eventColumns = "id, key, name, ring_id, ord, ruleset_id, ruleset_version, style, labels, pairing_allowed, status"

func scanEvent(r scanner) (Event, error) {
	var x Event
	var labels string
	err := r.Scan(&x.ID, &x.Key, &x.Name, &x.RingID, &x.Order, &x.Ruleset.ID, &x.Ruleset.Version, &x.Style, &labels, &x.PairingAllowed, &x.Status)
	if err != nil {
		return x, err
	}
	err = json.Unmarshal([]byte(labels), &x.Labels)
	return x, err
}

// GetEvent returns an event by id, or nil.
func GetEvent(q DB, id string) (*Event, error) {
	x, err := scanEvent(q.QueryRow("SELECT "+eventColumns+" FROM events WHERE id=?", id))
	return optional(&x, err)
}

// ListEvents returns the events of a ring in order, or of every ring when
// ringID is "" (then by ring order, then event order).
func ListEvents(q DB, ringID string) ([]Event, error) {
	if ringID == "" {
		return queryAll(q, scanEvent, "SELECT e."+strings.ReplaceAll(eventColumns, ", ", ", e.")+" FROM events e JOIN rings r ON r.id = e.ring_id ORDER BY r.ord, e.ord")
	}
	return queryAll(q, scanEvent, "SELECT "+eventColumns+" FROM events WHERE ring_id=? ORDER BY ord", ringID)
}

const entryColumns = "id, key, event_id, competitor_id, ord, status, declared"

func scanEntry(r scanner) (Entry, error) { return scanEntryWith(r) }

// scanEntryWith reads an entry from a row that has more columns after the
// entry's own, into more.
func scanEntryWith(r scanner, more ...any) (Entry, error) {
	var x Entry
	var declared sql.NullString
	err := r.Scan(append([]any{&x.ID, &x.Key, &x.EventID, &x.CompetitorID, &x.Order, &x.Status, &declared}, more...)...)
	if err != nil {
		return x, err
	}
	if declared.Valid {
		err = json.Unmarshal([]byte(declared.String), &x.Declared)
	}
	return x, err
}

// GetEntry returns an entry by id, or nil.
func GetEntry(q DB, id string) (*Entry, error) {
	x, err := scanEntry(q.QueryRow("SELECT "+entryColumns+" FROM entries WHERE id=?", id))
	return optional(&x, err)
}

// ListEntries returns an event's entries in running order, withdrawn ones
// included (they keep their place, 13.5).
func ListEntries(q DB, eventID string) ([]Entry, error) {
	return queryAll(q, scanEntry, "SELECT "+entryColumns+" FROM entries WHERE event_id=? ORDER BY ord", eventID)
}

// entriesByEvent returns every entry of the competition by its event, each
// event's as ListEntries returns them.
func entriesByEvent(q DB) (map[string][]Entry, error) {
	list, err := queryAll(q, scanEntry, "SELECT "+entryColumns+" FROM entries ORDER BY event_id, ord")
	out := map[string][]Entry{}
	for _, e := range list {
		out[e.EventID] = append(out[e.EventID], e)
	}
	return out, err
}

// GetRoutine returns an entry's routine, or nil.
func GetRoutine(q DB, entryID string) (*Routine, error) {
	var x Routine
	err := q.QueryRow("SELECT id, entry_id, state, attempt, review FROM routines WHERE entry_id=?", entryID).Scan(&x.ID, &x.EntryID, &x.State, &x.Attempt, &x.Review)
	return optional(&x, err)
}

// IDByKey resolves a record key to a server identifier for rings,
// competitors, events or entries (the table name); "" when none.
func IDByKey(q DB, table, key string) (string, error) {
	switch table {
	case "rings", "competitors", "events", "entries":
	default:
		return "", fmt.Errorf("no record keys in %q", table)
	}
	var id string
	err := q.QueryRow("SELECT id FROM "+table+" WHERE key=?", key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// ListRulesets returns the added ruleset versions, by id then version.
func ListRulesets(q DB) ([]RulesetRef, error) {
	return queryAll(q, func(row scanner) (RulesetRef, error) {
		var r RulesetRef
		if err := row.Scan(&r.ID, &r.Version); err != nil {
			return r, err
		}
		return r, nil
	}, "SELECT id, version FROM rulesets ORDER BY id, version")
}

// scanner is a row to read a record from: a query's one row, or one of its rows.
type scanner interface{ Scan(dest ...any) error }

// queryAll runs a query and returns every row as scan reads it, in the
// query's order. It is how the lists of records are read.
func queryAll[T any](q DB, scan func(scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		x, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// queryMap reads a query of two text columns into a map from the first to
// the second.
func queryMap(q DB, query string, args ...any) (map[string]string, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// querySet reads a query of one text column into a set.
func querySet(q DB, query string, args ...any) (map[string]bool, error) {
	ids, err := queryAll(q, func(row scanner) (string, error) {
		var id string
		err := row.Scan(&id)
		return id, err
	}, query, args...)
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

func optional[T any](x *T, err error) (*T, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return x, nil
}
