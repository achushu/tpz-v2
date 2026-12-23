// Package domain holds the competition's entities (design §3) and the
// management commands that create and edit them (Requirement 2, 13). It is
// the store's Model: every accepted command is a log entry whose payload
// Apply turns into state, deterministically, so that replaying the log
// reproduces the state.
//
// A command goes through two steps. Prepare checks it against the current
// state inside the write transaction and completes it — server identifiers,
// record keys and order keys are chosen here and written into the payload,
// never in Apply — and Apply performs the state change from the payload
// alone. The command handler (task 12) adds identifiers, idempotent answers
// and entitlements around these.
package domain

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"tpz/internal/auth"
	"tpz/internal/store"
)

// Rejection codes (design §6.1, §12): machine-readable reasons a command is
// refused. Message is for the user and never carries internal detail (21.1).
const (
	CodeInvalid      = "invalid"            // a field's shape or value
	CodeNotFound     = "not-found"          // a referenced record does not exist
	CodeDuplicate    = "duplicate"          // a key or pair that must be unique is taken
	CodeInUse        = "in-use"             // the change would orphan records that still use the value
	CodeWrongState   = "wrong-state"        // the record is not in a state that allows this
	CodeConfirmation = "needs-confirmation" // the command is valid but must be confirmed (3.6, 13.6)
	CodeRuleset      = "ruleset"            // the ruleset is missing or rejects the content
	CodeNotEntitled  = "not-entitled"       // the sender may not issue this command, or not for this record
)

// Rejection is why a command was refused. Details carries structured
// information a client needs to act on it, such as the problems a publish
// confirmation must show.
type Rejection struct {
	Code    string `json:"code"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

func (r *Rejection) Error() string {
	if r.Field != "" {
		return fmt.Sprintf("%s: %s (%s)", r.Field, r.Message, r.Code)
	}
	return fmt.Sprintf("%s (%s)", r.Message, r.Code)
}

func reject(code, field, format string, args ...any) error {
	return &Rejection{Code: code, Field: field, Message: fmt.Sprintf(format, args...)}
}

// IsRejection reports whether err is a Rejection, returning it.
func IsRejection(err error) (*Rejection, bool) {
	var r *Rejection
	if errors.As(err, &r) {
		return r, true
	}
	return nil, false
}

// IDs issues server identifiers (design §3). The server uses random ones;
// tests use a counter so that payloads are predictable.
type IDs interface {
	New() string
}

// RandomIDs issues 96-bit random identifiers.
type RandomIDs struct{}

// New implements IDs.
func (RandomIDs) New() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

// Counter issues sequential identifiers for tests.
type Counter struct {
	mu sync.Mutex
	n  int
}

// New implements IDs.
func (c *Counter) New() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	return fmt.Sprintf("id%03d", c.n)
}

// Command is a management command. Implementations are the exported
// *Command types in this package.
type Command interface {
	// Kind names the command in the log, such as "competitor.create".
	Kind() string
	// Target is the entity the command applies to, known after Prepare.
	Target() string
	prepare(p *prep) error
	apply(tx *sql.Tx) error
}

// Model is the store.Model for a competition.
type Model struct {
	rulesets *Rulesets
	ids      IDs
	// unpaired says of a pair that is over, by its id, whether it was ended by
	// unpairing (wasUnpaired).
	unpaired sync.Map
}

// New makes a model. rulesets may be nil for shipped definitions only; ids
// nil for random identifiers.
func New(rulesets *Rulesets, ids IDs) *Model {
	if rulesets == nil {
		rulesets = NewRulesets()
	}
	if ids == nil {
		ids = RandomIDs{}
	}
	m := &Model{rulesets: rulesets, ids: ids}
	CurrentResult = func(q DB, entryID string) (string, error) {
		calc, err := m.Calculate(q, entryID)
		if err != nil {
			return "", err
		}
		return calc.Final(), nil
	}
	return m
}

// Rulesets gives access to the model's ruleset lookup.
func (m *Model) Rulesets() *Rulesets { return m.rulesets }

// NewID issues an identifier outside a command, for records the aside tables
// hold (relay keys).
func (m *Model) NewID() string { return m.ids.New() }

// Schema implements store.Model.
func (m *Model) Schema() []string { return schema }

// AsideSchema implements store.Aside: organizer accounts and sessions, and
// device identity hashes, which travel with the competition but stay out of
// the log (21.6).
func (m *Model) AsideSchema() []store.AsideTable {
	return append(append([]store.AsideTable{}, auth.Tables...), asideTables...)
}

// Apply implements store.Model: it decodes the entry's payload and performs
// the state change.
func (m *Model) Apply(tx *sql.Tx, e store.Entry) error {
	cmd, err := Decode(e.Kind, e.Payload)
	if err != nil {
		return err
	}
	return cmd.apply(tx)
}

// prep is what a command's prepare step may use: the transaction, the
// model, and who is issuing the command.
type prep struct {
	tx    DB
	model *Model
	req   Request
}

func (p *prep) newID() string { return p.model.ids.New() }

// Prepare checks the sender's entitlement (4.13) and the command against the
// current state, and completes the command, returning the payload to log.
// The error is a *Rejection when the command is refused for a reason the
// user should see.
func (m *Model) Prepare(tx *sql.Tx, req Request, c Command) (json.RawMessage, error) {
	if err := Entitled(tx, req, c.Kind()); err != nil {
		return nil, err
	}
	if err := c.prepare(&prep{tx: tx, model: m, req: req}); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// Request is who issues commands and under which identifier (design §6.1).
type Request struct {
	ID     string
	Actor  store.Actor
	Device string
}

// Submit prepares and logs commands in one transaction: all are accepted or
// none, and each is applied before the next is prepared, so that a batch
// may enter a competitor it creates. With several commands the i-th entry's
// identifier is "<ID>#<i>", counting from 1, so that a batch, such as a
// confirmed import, is one request. Prepared payloads, not the commands as
// given, are what the log holds.
func (m *Model) Submit(ctx context.Context, s *store.Store, req Request, cmds ...Command) ([]store.Entry, error) {
	return s.Transact(ctx, func(tx *store.Tx) error {
		_, err := m.SubmitTx(tx, req, cmds...)
		return err
	})
}

// SubmitTx is Submit inside a transaction the caller already holds, for
// callers that decide what to submit from the same consistent view of the
// state, such as an import that matches records before it applies.
func (m *Model) SubmitTx(tx *store.Tx, req Request, cmds ...Command) ([]store.Entry, error) {
	var entries []store.Entry
	for i, c := range cmds {
		payload, err := m.Prepare(tx.Tx, req, c)
		if err != nil {
			if len(cmds) > 1 {
				return nil, fmt.Errorf("command %d of %d (%s): %w", i+1, len(cmds), c.Kind(), err)
			}
			return nil, err
		}
		id := req.ID
		if len(cmds) > 1 {
			id = fmt.Sprintf("%s#%d", req.ID, i+1)
		}
		e, err := tx.Append(store.Command{ID: id, Actor: req.Actor, Device: req.Device, Kind: c.Kind(), Target: c.Target(), Payload: payload})
		if err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// Do submits one command.
func (m *Model) Do(ctx context.Context, s *store.Store, req Request, c Command) (store.Entry, error) {
	entries, err := m.Submit(ctx, s, req, c)
	if err != nil {
		return store.Entry{}, err
	}
	return entries[0], nil
}

// kinds maps a command kind to a constructor of its empty command.
var kinds = map[string]func() Command{}

func register(kind string, make func() Command) {
	kinds[kind] = make
}

// Decode turns a logged payload back into its command.
func Decode(kind string, payload []byte) (Command, error) {
	make, ok := kinds[kind]
	if !ok {
		return nil, fmt.Errorf("unknown command kind %q", kind)
	}
	c := make()
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(c); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", kind, err)
	}
	return c, nil
}

// Kinds lists the command kinds this package handles, for the handler's
// shape validation.
func Kinds() []string {
	out := make([]string, 0, len(kinds))
	for k := range kinds {
		out = append(out, k)
	}
	return out
}
