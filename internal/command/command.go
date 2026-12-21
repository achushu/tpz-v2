// Package command is the command handling core (design §6.1, §12;
// Requirements 16.5–16.7, 21.1). Every command from a client arrives as an
// Envelope with a client-generated identifier and is answered exactly once:
// accepted with its log sequence number, or rejected with a machine-readable
// reason and a message for the user. The handler checks the envelope's
// shape, the sender's entitlement and the command identifier before any
// executor sees it, remembers answers so that a retry gets the same answer
// and has no further effect, and never lets an internal error text reach a
// client.
package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"unicode/utf8"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// Envelope is a command as the gateway hands it to the handler: the client's
// fields plus the actor the gateway resolved from the connection (a seat or
// an organizer session). Clients never state their own actor.
type Envelope struct {
	// ID is the client-generated command identifier, unique per competition.
	ID string `json:"id"`
	// Device is the sending device's identity, "" for an organizer session.
	Device string `json:"device,omitempty"`
	// Actor is who the gateway says is sending: a seat or a user.
	Actor store.Actor `json:"actor"`
	// Kind names the command; Target the ring, routine or entity it is for.
	Kind    string          `json:"kind"`
	Target  string          `json:"target,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// Answer is the one reply to a command (16.5).
type Answer struct {
	ID       string `json:"id"`
	Accepted bool   `json:"accepted"`
	// Seq is the log sequence number of an accepted command.
	Seq int64 `json:"seq,omitempty"`
	// Code, Field and Message describe a rejection (16.9, 21.1); Details
	// carries what a client needs to act on it, such as a confirmation's
	// contents.
	Code    string `json:"code,omitempty"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message,omitempty"`
	Details any    `json:"details,omitempty"`
}

// Rejection codes the handler itself produces; executors add their own (the
// domain's codes, and CodeStale for expected-state mismatches).
const (
	CodeMalformed   = "malformed"            // the envelope's shape
	CodeUnknownKind = "unknown-kind"         // no executor handles the kind
	CodeNotEntitled = domain.CodeNotEntitled // the sender may not issue this command
	CodeInternal    = "internal"             // the server failed; nothing was done
	// CodePasswordNeeded: the command is taken only with the account's
	// password, by the request that carries it (21.9), never as a command.
	CodePasswordNeeded = "password-needed"
)

// Limits on envelope fields (21.1).
const (
	MaxIDLength      = 200
	MaxTargetLength  = 200
	MaxPayloadLength = 256 << 10
)

// Executor carries out commands of the kinds it names, inside the handler's
// transaction. It returns the entry appended, or an error: a
// *domain.Rejection for a reason the sender should see, anything else for a
// server fault, which the handler reports as CodeInternal.
type Executor interface {
	Kinds() []string
	Execute(tx *store.Tx, env Envelope) (store.Entry, error)
}

// Entitlements answers "may this sender issue this command?" (4.13, 21.1).
// The seat registry implements it for ring commands; Policy covers the
// management commands.
type Entitlements interface {
	// Allow returns nil, or a *domain.Rejection with CodeNotEntitled.
	Allow(q domain.DB, env Envelope) error
}

// Handler is the command handling core for one competition.
type Handler struct {
	store     *store.Store
	executors map[string]Executor
	entitled  Entitlements
	recent    *answers
	// Logf reports server faults; it defaults to the standard logger.
	Logf func(format string, args ...any)
}

// New makes a handler over a store with the given executors and entitlement
// policy. A nil policy allows every well-formed command.
func New(s *store.Store, entitled Entitlements, executors ...Executor) *Handler {
	h := &Handler{store: s, executors: map[string]Executor{}, entitled: entitled, recent: newAnswers(4096), Logf: log.Printf}
	for _, ex := range executors {
		for _, k := range ex.Kinds() {
			if _, dup := h.executors[k]; dup {
				panic("command: two executors for " + k)
			}
			h.executors[k] = ex
		}
	}
	return h
}

// Handle answers one command. The same identifier always gets the same
// answer (16.6): an accepted command's from the log, a rejected one's from
// the handler's memory of recent answers.
func (h *Handler) Handle(ctx context.Context, env Envelope) Answer {
	if ans, ok := h.recent.get(env.ID); ok {
		return ans
	}
	if prev, err := h.store.FindCommand(ctx, env.ID); err != nil {
		return h.Fail(env, err)
	} else if prev != nil {
		return accepted(env, *prev)
	}
	if r := checkShape(env); r != nil {
		return h.rejected(env, r)
	}
	ex, ok := h.executors[env.Kind]
	if !ok {
		return h.rejected(env, &domain.Rejection{Code: CodeUnknownKind, Field: "kind", Message: fmt.Sprintf("%q is not a command this server handles", env.Kind)})
	}
	var entry store.Entry
	_, err := h.store.Transact(ctx, func(tx *store.Tx) error {
		// The identifier may have been logged since the check above.
		if prev, err := tx.FindCommand(env.ID); err != nil {
			return err
		} else if prev != nil {
			entry = *prev
			return nil
		}
		if h.entitled != nil {
			if err := h.entitled.Allow(tx.Tx, env); err != nil {
				return err
			}
		}
		var err error
		entry, err = ex.Execute(tx, env)
		return err
	})
	if err != nil {
		if errors.Is(err, store.ErrDuplicateCommand) {
			if prev, ferr := h.store.FindCommand(ctx, env.ID); ferr == nil && prev != nil {
				return accepted(env, *prev)
			}
		}
		if r, ok := domain.IsRejection(err); ok {
			return h.rejected(env, r)
		}
		return h.Fail(env, err)
	}
	return accepted(env, entry)
}

// accepted answers with the entry's sequence and the target as logged: for
// a create, the identifier the server assigned, which the client needs to
// refer to the record it just made.
func accepted(env Envelope, entry store.Entry) Answer {
	return Answer{ID: env.ID, Accepted: true, Seq: entry.Seq, Details: map[string]string{"target": entry.Target}}
}

func (h *Handler) rejected(env Envelope, r *domain.Rejection) Answer {
	ans := Answer{ID: env.ID, Code: r.Code, Field: r.Field, Message: r.Message, Details: r.Details}
	if env.ID != "" {
		h.recent.put(ans)
	}
	return ans
}

// Fail answers a command the server could not carry out, through no fault of
// the command: nothing was changed, and the answer is not remembered, so the
// same command sent again is taken as new (16.6). The cause is logged and
// kept from the sender (21.1). The gateway uses it for a command it could
// not hand to Handle.
func (h *Handler) Fail(env Envelope, err error) Answer {
	h.Logf("command %s (%s) from %s/%s failed: %v", env.ID, env.Kind, env.Actor.Kind, env.Actor.ID, err)
	return Answer{ID: env.ID, Code: CodeInternal, Message: "the server could not carry out the command; nothing was changed. Try again, and tell the organizer if it happens again"}
}

func checkShape(env Envelope) *domain.Rejection {
	switch {
	case strings.TrimSpace(env.ID) == "" || len(env.ID) > MaxIDLength || !utf8.ValidString(env.ID):
		return &domain.Rejection{Code: CodeMalformed, Field: "id", Message: "a command needs an identifier of up to 200 characters"}
	case env.Kind == "" || len(env.Kind) > 100:
		return &domain.Rejection{Code: CodeMalformed, Field: "kind", Message: "a command needs a kind"}
	case len(env.Target) > MaxTargetLength || !utf8.ValidString(env.Target):
		return &domain.Rejection{Code: CodeMalformed, Field: "target", Message: "the target is too long"}
	case len(env.Payload) > MaxPayloadLength:
		return &domain.Rejection{Code: CodeMalformed, Field: "payload", Message: "the command is too large"}
	case len(env.Payload) > 0 && !json.Valid(env.Payload):
		return &domain.Rejection{Code: CodeMalformed, Field: "payload", Message: "the command's payload is not valid JSON"}
	case env.Actor.Kind != store.ActorSeat && env.Actor.Kind != store.ActorUser && env.Actor.Kind != store.ActorDevice && env.Actor.Kind != store.ActorSystem:
		return &domain.Rejection{Code: CodeMalformed, Field: "actor", Message: "the sender is not a seat or a user"}
	}
	return nil
}

// answers remembers recent rejections by command identifier, bounded.
type answers struct {
	mu    sync.Mutex
	limit int
	byID  map[string]Answer
	order []string
}

func newAnswers(limit int) *answers {
	return &answers{limit: limit, byID: map[string]Answer{}}
}

func (a *answers) get(id string) (Answer, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ans, ok := a.byID[id]
	return ans, ok
}

func (a *answers) put(ans Answer) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.byID[ans.ID]; ok {
		return
	}
	a.byID[ans.ID] = ans
	a.order = append(a.order, ans.ID)
	for len(a.order) > a.limit {
		delete(a.byID, a.order[0])
		a.order = a.order[1:]
	}
}

// Management executes the domain's management commands: it decodes the
// payload as the command of that kind, prepares it against the state and
// appends it.
type Management struct {
	Model *domain.Model
}

// Kinds implements Executor.
func (m Management) Kinds() []string { return domain.Kinds() }

// Execute implements Executor.
func (m Management) Execute(tx *store.Tx, env Envelope) (store.Entry, error) {
	payload := env.Payload
	if len(payload) == 0 {
		payload = json.RawMessage("{}")
	}
	cmd, err := domain.Decode(env.Kind, payload)
	if err != nil {
		return store.Entry{}, &domain.Rejection{Code: CodeMalformed, Field: "payload", Message: "the command's fields do not fit " + env.Kind}
	}
	entries, err := m.Model.SubmitTx(tx, domain.Request{ID: env.ID, Actor: env.Actor, Device: env.Device}, cmd)
	if err != nil {
		return store.Entry{}, err
	}
	return entries[0], nil
}

// DomainPolicy is the Entitlements of the domain (design §11): management
// commands and layouts for the organizer, ring commands for seats of the
// right kind, with each command's prepare checking the detail.
type DomainPolicy struct{}

// Allow implements Entitlements.
func (DomainPolicy) Allow(q domain.DB, env Envelope) error {
	return domain.Entitled(q, domain.Request{ID: env.ID, Actor: env.Actor, Device: env.Device}, env.Kind)
}

// Policy is an Entitlements by actor kind and command kind prefix: the
// management commands are the organizer's (a user). DomainPolicy is the
// complete table; Policy remains for tests of the handler alone.
type Policy struct {
	// Allowed maps a command kind prefix ("competitor.", "ring.") to the actor
	// kinds that may issue it.
	Allowed map[string][]string
}

// OrganizerPolicy allows the management commands to users only.
func OrganizerPolicy() Policy {
	p := Policy{Allowed: map[string][]string{}}
	for _, k := range domain.Kinds() {
		prefix := k
		if i := strings.IndexByte(k, '.'); i >= 0 {
			prefix = k[:i+1]
		}
		p.Allowed[prefix] = []string{store.ActorUser}
	}
	return p
}

// Allow implements Entitlements.
func (p Policy) Allow(_ domain.DB, env Envelope) error {
	for prefix, actors := range p.Allowed {
		if !strings.HasPrefix(env.Kind, prefix) {
			continue
		}
		for _, a := range actors {
			if a == env.Actor.Kind {
				return nil
			}
		}
		return &domain.Rejection{Code: CodeNotEntitled, Message: fmt.Sprintf("a %s may not %s", env.Actor.Kind, domain.DescribeKind(env.Kind))}
	}
	return &domain.Rejection{Code: CodeNotEntitled, Message: fmt.Sprintf("nobody may %s here", domain.DescribeKind(env.Kind))}
}
