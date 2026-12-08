package command

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"tpz/internal/domain"
	"tpz/internal/store"
)

var ctx = context.Background()

type fixture struct {
	t    *testing.T
	s    *store.Store
	m    *domain.Model
	h    *Handler
	logs []string
}

func newFixture(t *testing.T, extra ...Executor) *fixture {
	t.Helper()
	m := domain.New(nil, &domain.Counter{})
	s, err := store.Open(t.TempDir(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f := &fixture{t: t, s: s, m: m}
	f.h = New(s, OrganizerPolicy(), append([]Executor{Management{Model: m}}, extra...)...)
	f.h.Logf = func(format string, args ...any) { f.logs = append(f.logs, fmt.Sprintf(format, args...)) }
	return f
}

var organizer = store.Actor{Kind: store.ActorUser, ID: "organizer"}
var judge = store.Actor{Kind: store.ActorSeat, ID: "ring1/judge3"}

func env(id, kind string, actor store.Actor, payload string) Envelope {
	return Envelope{ID: id, Device: "dev", Actor: actor, Kind: kind, Payload: json.RawMessage(payload)}
}

func (f *fixture) accept(id, kind, payload string) Answer {
	f.t.Helper()
	ans := f.h.Handle(ctx, env(id, kind, organizer, payload))
	if !ans.Accepted {
		f.t.Fatalf("%s %s rejected: %+v", id, kind, ans)
	}
	return ans
}

func TestAcceptedAndRejectedWithReasons(t *testing.T) {
	f := newFixture(t)
	a1 := f.accept("c1", "competition.create", `{"name": "Lakeside Open 2026"}`)
	a2 := f.accept("c2", "ring.create", `{"key": "ring-1", "name": "Ring 1"}`)
	if a1.Seq != 1 || a2.Seq != 2 || a1.ID != "c1" {
		t.Errorf("answers %+v %+v", a1, a2)
	}
	// A domain rejection reaches the sender with its code, field and message.
	r := f.h.Handle(ctx, env("c3", "ring.create", organizer, `{"key": "ring-1", "name": "Again"}`))
	if r.Accepted || r.Code != domain.CodeDuplicate || r.Field != "key" || !strings.Contains(r.Message, "already used") {
		t.Errorf("duplicate key answer %+v", r)
	}
	if seq, _ := f.s.LastSeq(ctx); seq != 2 {
		t.Errorf("rejected command was logged: seq %d", seq)
	}
}

func TestRepeatedIdentifierReturnsTheOriginalAnswer(t *testing.T) {
	f := newFixture(t)
	f.accept("c1", "competition.create", `{"name": "Lakeside Open 2026"}`)
	first := f.accept("c2", "competitor.create", `{"name": "Wei Zhang"}`)
	// The retry, even with a different payload, is answered as before and
	// creates nothing (16.6).
	again := f.h.Handle(ctx, env("c2", "competitor.create", organizer, `{"name": "Someone Else"}`))
	if !sameAnswer(again, first) {
		t.Errorf("retry answered %+v, first %+v", again, first)
	}
	f.read(func(tx *sql.Tx) error {
		all, _ := domain.ListCompetitors(tx)
		if len(all) != 1 {
			t.Errorf("%d competitors after a retry", len(all))
		}
		return nil
	})
	// A rejected command is answered the same way on retry, even when the
	// state would now accept it.
	rej := f.h.Handle(ctx, env("c3", "event.create", organizer, `{"name": "E", "ring_key": "ring-1", "ruleset": {"id": "uswu-ten-point", "version": 1}}`))
	if rej.Accepted || rej.Code != domain.CodeNotFound {
		t.Fatalf("event without ring: %+v", rej)
	}
	f.accept("c4", "ring.create", `{"key": "ring-1", "name": "Ring 1"}`)
	if retry := f.h.Handle(ctx, env("c3", "event.create", organizer, `{"name": "E", "ring_key": "ring-1", "ruleset": {"id": "uswu-ten-point", "version": 1}}`)); retry != rej {
		t.Errorf("retry of a rejected command answered %+v, first %+v", retry, rej)
	}
	// A fresh identifier is evaluated afresh.
	f.accept("c5", "event.create", `{"name": "E", "ring_key": "ring-1", "ruleset": {"id": "uswu-ten-point", "version": 1}}`)
	// Answers survive a new handler over the same store for accepted commands.
	h2 := New(f.s, OrganizerPolicy(), Management{Model: f.m})
	if ans := h2.Handle(ctx, env("c2", "competitor.create", organizer, `{"name": "X"}`)); !sameAnswer(ans, first) {
		t.Errorf("new handler answered the old command %+v", ans)
	}
}

func (f *fixture) read(fn func(tx *sql.Tx) error) {
	f.t.Helper()
	if err := f.s.Read(ctx, fn); err != nil {
		f.t.Fatal(err)
	}
}

func TestMalformedAndUnknownAndUnentitled(t *testing.T) {
	f := newFixture(t)
	f.accept("c1", "competition.create", `{"name": "Lakeside Open 2026"}`)
	cases := []struct {
		name  string
		env   Envelope
		code  string
		field string
	}{
		{"no id", Envelope{Kind: "ring.create", Actor: organizer}, CodeMalformed, "id"},
		{"long id", Envelope{ID: strings.Repeat("x", 201), Kind: "ring.create", Actor: organizer}, CodeMalformed, "id"},
		{"no kind", Envelope{ID: "k1", Actor: organizer}, CodeMalformed, "kind"},
		{"bad json", env("k2", "ring.create", organizer, `{"name": `), CodeMalformed, "payload"},
		{"huge payload", env("k3", "ring.create", organizer, `"`+strings.Repeat("x", MaxPayloadLength)+`"`), CodeMalformed, "payload"},
		{"bad actor", Envelope{ID: "k4", Kind: "ring.create", Actor: store.Actor{Kind: "robot"}}, CodeMalformed, "actor"},
		{"unknown kind", env("k5", "ring.explode", organizer, `{}`), CodeUnknownKind, "kind"},
		{"wrong fields", env("k6", "ring.create", organizer, `{"name": 5}`), CodeMalformed, "payload"},
		{"unknown field", env("k7", "ring.create", organizer, `{"name": "R", "colour": "red"}`), CodeMalformed, "payload"},
		{"judge managing", env("k8", "ring.create", judge, `{"name": "R"}`), CodeNotEntitled, ""},
	}
	for _, c := range cases {
		ans := f.h.Handle(ctx, c.env)
		if ans.Accepted || ans.Code != c.code || ans.Field != c.field || ans.Message == "" {
			t.Errorf("%s: %+v", c.name, ans)
		}
	}
	if ans := f.h.Handle(ctx, env("k8", "ring.create", judge, `{"name": "R"}`)); !strings.Contains(ans.Message, "a seat may not create a ring") {
		t.Errorf("entitlement message %q", ans.Message)
	}
	if seq, _ := f.s.LastSeq(ctx); seq != 1 {
		t.Errorf("a refused command was logged: seq %d", seq)
	}
}

// failing is an executor whose first attempt fails inside the server. When
// it works it logs a real command, since the model must be able to replay
// whatever is appended.
type failing struct {
	m        *domain.Model
	attempts int
}

func (x *failing) Kinds() []string { return []string{"test.flaky"} }
func (x *failing) Execute(tx *store.Tx, env Envelope) (store.Entry, error) {
	x.attempts++
	if x.attempts == 1 {
		return store.Entry{}, errors.New("disk on fire: /very/internal/path")
	}
	entries, err := x.m.SubmitTx(tx, domain.Request{ID: env.ID, Actor: organizer}, &domain.CompetitorCreate{Name: env.ID})
	if err != nil {
		return store.Entry{}, err
	}
	return entries[0], nil
}

// allowAll lets every actor issue test commands alongside the policy.
type allowAll struct{ Policy }

func (a allowAll) Allow(q domain.DB, env Envelope) error {
	if strings.HasPrefix(env.Kind, "test.") {
		return nil
	}
	return a.Policy.Allow(q, env)
}

func TestInternalFaultsAreHiddenAndNotRemembered(t *testing.T) {
	f := newFixture(t)
	f.accept("c1", "competition.create", `{"name": "Lakeside Open 2026"}`)
	flaky := &failing{m: f.m}
	f.h = New(f.s, allowAll{OrganizerPolicy()}, Management{Model: f.m}, flaky)
	f.h.Logf = func(format string, args ...any) { f.logs = append(f.logs, fmt.Sprintf(format, args...)) }
	ans := f.h.Handle(ctx, env("x1", "test.flaky", judge, `{}`))
	if ans.Accepted || ans.Code != CodeInternal || strings.Contains(ans.Message, "disk") || strings.Contains(ans.Message, "/very") {
		t.Errorf("internal fault answer %+v", ans)
	}
	if len(f.logs) != 1 || !strings.Contains(f.logs[0], "disk on fire") {
		t.Errorf("fault not logged: %v", f.logs)
	}
	if seq, _ := f.s.LastSeq(ctx); seq != 1 {
		t.Errorf("a failed command was logged: seq %d", seq)
	}
	// The retry is tried again, not answered from memory.
	if again := f.h.Handle(ctx, env("x1", "test.flaky", judge, `{}`)); !again.Accepted || again.Seq != 2 {
		t.Errorf("retry after fault %+v", again)
	}
	if flaky.attempts != 2 {
		t.Errorf("%d attempts", flaky.attempts)
	}
}

// expecting is an executor for a ring-style command that names its routine
// and expected state and, optionally, the result being confirmed.
type expecting struct{ m *domain.Model }

func (expecting) Kinds() []string { return []string{"test.publish"} }
func (x expecting) Execute(tx *store.Tx, env Envelope) (store.Entry, error) {
	var body struct {
		domain.Expect
	}
	if err := json.Unmarshal(env.Payload, &body); err != nil {
		return store.Entry{}, &domain.Rejection{Code: CodeMalformed, Field: "payload", Message: "bad"}
	}
	if err := domain.CheckExpect(tx, body.Expect); err != nil {
		return store.Entry{}, err
	}
	entries, err := x.m.SubmitTx(tx, domain.Request{ID: env.ID, Actor: organizer}, &domain.CompetitorCreate{Name: env.ID})
	if err != nil {
		return store.Entry{}, err
	}
	return entries[0], nil
}

func TestExpectedStateChecks(t *testing.T) {
	f := newFixture(t)
	f.h = New(f.s, allowAll{OrganizerPolicy()}, Management{Model: f.m}, expecting{m: f.m})
	f.accept("c1", "competition.create", `{"name": "Lakeside Open 2026"}`)
	f.accept("c2", "ring.create", `{"key": "ring-1", "name": "Ring 1"}`)
	f.accept("c3", "event.create", `{"key": "e", "name": "E", "ring_key": "ring-1", "ruleset": {"id": "uswu-ten-point", "version": 1}}`)
	f.accept("c4", "competitor.create", `{"key": "c", "name": "Wei Zhang"}`)
	f.accept("c5", "entry.create", `{"key": "e/c", "event_key": "e", "competitor_key": "c"}`)
	var entry string
	f.read(func(tx *sql.Tx) error {
		entry, _ = domain.IDByKey(tx, "entries", "e/c")
		return nil
	})
	saved := domain.CurrentResult
	defer func() { domain.CurrentResult = saved }()
	result := "8.70"
	domain.CurrentResult = func(domain.DB, string) (string, error) { return result, nil }

	publish := func(id, payload string) Answer {
		return f.h.Handle(ctx, env(id, "test.publish", judge, payload))
	}
	// Wrong routine, wrong state, changed result, then the matching command.
	if ans := publish("p1", `{"routine": "nope", "state": "scoring"}`); ans.Code != domain.CodeNotFound {
		t.Errorf("unknown routine %+v", ans)
	}
	if ans := publish("p2", fmt.Sprintf(`{"routine": %q, "state": "published"}`, entry)); ans.Code != domain.CodeStale || !strings.Contains(ans.Message, "is scoring, not published") {
		t.Errorf("wrong state %+v", ans)
	}
	if ans := publish("p3", fmt.Sprintf(`{"routine": %q, "state": "scoring", "result": "8.65"}`, entry)); ans.Code != domain.CodeStale || ans.Field != "result" || !strings.Contains(ans.Message, "8.70, was 8.65") {
		t.Errorf("changed result %+v", ans)
	}
	if ans := publish("p4", `{"state": "scoring"}`); ans.Code != domain.CodeInvalid {
		t.Errorf("no routine %+v", ans)
	}
	ok := publish("p5", fmt.Sprintf(`{"routine": %q, "state": "scoring", "result": "8.70"}`, entry))
	if !ok.Accepted {
		t.Fatalf("matching expectation rejected %+v", ok)
	}
	// Queued offline and sent again after the result moved: the identifier
	// answers as before; a new identifier is stale.
	result = "8.75"
	if again := publish("p5", fmt.Sprintf(`{"routine": %q, "state": "scoring", "result": "8.70"}`, entry)); !sameAnswer(again, ok) {
		t.Errorf("retry %+v", again)
	}
	if ans := publish("p6", fmt.Sprintf(`{"routine": %q, "state": "scoring", "result": "8.70"}`, entry)); ans.Code != domain.CodeStale {
		t.Errorf("stale after change %+v", ans)
	}
}

func TestRecentAnswersAreBounded(t *testing.T) {
	a := newAnswers(3)
	for i := 0; i < 5; i++ {
		a.put(Answer{ID: fmt.Sprint(i), Code: "x"})
	}
	if _, ok := a.get("0"); ok {
		t.Error("oldest answer kept")
	}
	if _, ok := a.get("4"); !ok {
		t.Error("newest answer dropped")
	}
	a.put(Answer{ID: "4", Code: "y"})
	if ans, _ := a.get("4"); ans.Code != "x" {
		t.Error("an answer was replaced")
	}
}

func TestPolicyCoversEveryManagementKind(t *testing.T) {
	p := OrganizerPolicy()
	for _, k := range domain.Kinds() {
		if err := p.Allow(nil, Envelope{Kind: k, Actor: organizer}); err != nil {
			t.Errorf("organizer refused %s: %v", k, err)
		}
		if err := p.Allow(nil, Envelope{Kind: k, Actor: judge}); err == nil {
			t.Errorf("seat allowed %s", k)
		}
	}
	if err := p.Allow(nil, Envelope{Kind: "foo.bar", Actor: judge}); err == nil || !strings.Contains(err.Error(), "nobody may") {
		t.Errorf("unknown prefix: %v", err)
	}
}

// sameAnswer compares what an answer says: identifier, outcome, sequence
// and the target in its details (the map makes Answer uncomparable).
func sameAnswer(a, b Answer) bool {
	ta, _ := a.Details.(map[string]string)
	tb, _ := b.Details.(map[string]string)
	return a.ID == b.ID && a.Accepted == b.Accepted && a.Seq == b.Seq && a.Code == b.Code && ta["target"] == tb["target"]
}
