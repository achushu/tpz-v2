package importer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tpz/internal/compfile"
	"tpz/internal/domain"
	"tpz/internal/domain/domaintest"
	"tpz/internal/store"
)

var ctx = context.Background()

type fixture struct {
	*domaintest.World
	t *testing.T
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	return &fixture{World: domaintest.New(t, nil), t: t}
}

// req is a request from the organizer's laptop.
func (f *fixture) req() domain.Request {
	r := f.Request(domaintest.Organizer)
	r.Device = "laptop"
	return r
}

func (f *fixture) plan(src string, opts Options) *Preview {
	f.t.Helper()
	var p *Preview
	err := f.Store.Read(ctx, func(tx *sql.Tx) error {
		var err error
		p, err = Plan(tx, f.Model.Rulesets(), []byte(src), opts)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fixture) apply(src string, opts Options) (*Preview, []store.Entry) {
	f.t.Helper()
	p, entries, err := Apply(ctx, f.Store, f.Model, f.req(), []byte(src), opts)
	if err != nil {
		f.t.Fatalf("Apply: %v\n%s", err, summary(p))
	}
	if err := f.Store.Verify(ctx); err != nil {
		f.t.Errorf("replay after import: %v", err)
	}
	return p, entries
}

func (f *fixture) read(fn func(tx *sql.Tx) error) {
	f.t.Helper()
	if err := f.Store.Read(ctx, fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) export() *compfile.File {
	f.t.Helper()
	var out *compfile.File
	f.read(func(tx *sql.Tx) error {
		var err error
		out, err = Export(tx, "test")
		return err
	})
	return out
}

// summary renders a preview as one line per item, for assertions.
func summary(p *Preview) string {
	if p == nil {
		return "<nil>"
	}
	var lines []string
	for _, it := range p.Items {
		line := fmt.Sprintf("%s %s/%s", it.Action, it.Kind, it.Key)
		if len(it.Changes) > 0 && it.Action != Create && it.Kind != "labels" {
			var fs []string
			for _, c := range it.Changes {
				fs = append(fs, c.Field)
			}
			line += " [" + strings.Join(fs, ",") + "]"
		}
		lines = append(lines, line)
	}
	for _, pr := range p.Problems {
		lines = append(lines, "problem: "+pr)
	}
	return strings.Join(lines, "\n")
}

func readTestdata(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "compfile", "testdata", "valid", "complete.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

func TestFreshImportCreatesEverything(t *testing.T) {
	f := newFixture(t)
	src := readTestdata(t)
	p := f.plan(src, Options{})
	want := `create competition/competition
change labels/gender
change labels/age-group
change labels/experience
create ring/ring-1
create ring/ring-2
create competitor/reg-1042
create competitor/reg-1043
create competitor/reg-2001
create event/adv-nandu-cq-m
create event/beg-cq
create entry/adv-nandu-cq-m/reg-1042
create entry/adv-nandu-cq-m/reg-1043
create entry/beg-cq/reg-2001
create entry/beg-cq/reg-1043`
	if got := summary(p); got != want {
		t.Errorf("preview:\n%s\nwant:\n%s", got, want)
	}
	if fmt.Sprint(p.NewLabels) != "map[age-group:[{Adult 2} {Youth 1}] experience:[{Beginner 2} {Intermediate 0} {Advanced 3}] gender:[{Female 2} {Male 2}]]" {
		t.Errorf("new labels %v", p.NewLabels)
	}
	if p.Counts[Create] != 12 || p.Counts[Change] != 3 || !p.CanApply(Options{}) {
		t.Errorf("counts %v", p.Counts)
	}
	// The competition has no records yet, which the preview says, so that a
	// screen counts the creates instead of listing them (2.4).
	if !p.First {
		t.Error("the preview of an import into an empty competition is not marked as the first")
	}
	// As JSON, a record that will be created names no existing one.
	if b, err := json.Marshal(p); err != nil || !strings.Contains(string(b), `"action":"create"`) || strings.Contains(string(b), "existing") {
		t.Errorf("preview JSON: %v %s", err, b)
	}

	_, entries := f.apply(src, Options{})
	if len(entries) != 15 {
		t.Errorf("%d log entries", len(entries))
	}
	f.read(func(tx *sql.Tx) error {
		c, _ := domain.GetCompetition(tx)
		if c == nil || c.Name != "Lakeside Wushu Open 2026" || c.Theme != "red" {
			t.Errorf("competition %+v", c)
		}
		labels, _ := domain.GetLabels(tx)
		if fmt.Sprint(labels) != "map[age-group:[Adult Youth] experience:[Beginner Intermediate Advanced] gender:[Female Male]]" {
			t.Errorf("labels %v", labels)
		}
		ev, _ := domain.IDByKey(tx, "events", "adv-nandu-cq-m")
		list, _ := domain.ListEntries(tx, ev)
		if got := keys(list); got != "adv-nandu-cq-m/reg-1042 adv-nandu-cq-m/reg-1043" {
			t.Errorf("running order %q", got)
		}
		if fmt.Sprint(list[0].Declared) != "[312A+324B 323B+1 323A+3 143B ]" {
			t.Errorf("declared %v", list[0].Declared)
		}
		ev2, _ := domain.IDByKey(tx, "events", "beg-cq")
		e, _ := domain.GetEvent(tx, ev2)
		if e.PairingAllowed || e.Labels[domain.CategoryExperience] != "Beginner" {
			t.Errorf("event %+v", e)
		}
		cmp, _ := domain.IDByKey(tx, "competitors", "reg-2001")
		c2, _ := domain.GetCompetitor(tx, cmp)
		if !c2.PublicBibOnly || c2.AgeGroup != "Youth" {
			t.Errorf("competitor %+v", c2)
		}
		return nil
	})

	// Importing the same file again changes nothing (2.6).
	p2, entries2 := f.apply(src, Options{})
	if p2.Counts[Skip] != 12 || p2.Counts[Create]+p2.Counts[Change] != 0 || len(entries2) != 0 {
		t.Errorf("re-import:\n%s", summary(p2))
	}
	if p2.First {
		t.Error("an import into a competition with records is marked as the first")
	}
}

// A competition made by hand, with a name and nothing else, is still one a
// first import fills; one ring or one competitor made by hand and the
// preview lists every record again, since some may match (2.4, 2.6).
func TestFirstImportIsOneIntoNoRecords(t *testing.T) {
	src := readTestdata(t)
	for _, c := range []struct {
		name  string
		cmds  []domain.Command
		first bool
	}{
		{"a competition only", nil, true},
		{"a ring", []domain.Command{&domain.RingCreate{Name: "Hall A"}}, false},
		{"a competitor", []domain.Command{&domain.CompetitorCreate{Name: "Someone Else"}}, false},
	} {
		f := newFixture(t)
		f.Do(domaintest.Organizer, &domain.CompetitionCreate{Name: "Made By Hand", Theme: "red"})
		for _, cmd := range c.cmds {
			f.Do(domaintest.Organizer, cmd)
		}
		if p := f.plan(src, Options{}); p.First != c.first {
			t.Errorf("%s: first = %v, want %v\n%s", c.name, p.First, c.first, summary(p))
		}
	}
}

func keys(entries []domain.Entry) string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Key)
	}
	return strings.Join(out, " ")
}

func TestCorrectedReimportUpdatesOnlyCorrectedRecords(t *testing.T) {
	f := newFixture(t)
	src := readTestdata(t)
	f.apply(src, Options{})

	corrected := strings.Replace(src, `bib: 117, team: Northgate`, `bib: 171, team: "Northgate Wushu"`, 1)
	corrected = strings.Replace(corrected, `sections: ["312A+324B 323B+1", "323A+3", "143B", ""]`, `sections: ["312A+324B 323B+1", "323A+3", "143B", "445A+9"]`, 1)
	corrected = strings.Replace(corrected, `name: "Beginner Changquan"`, `name: "Beginner Changquan (Longfist)"`, 1)
	p, entries := f.apply(corrected, Options{})
	want := `skip competition/competition
skip ring/ring-1
skip ring/ring-2
change competitor/reg-1042 [bib,team]
skip competitor/reg-1043
skip competitor/reg-2001
skip event/adv-nandu-cq-m
change event/beg-cq [name]
change entry/adv-nandu-cq-m/reg-1042 [declared]
skip entry/adv-nandu-cq-m/reg-1043
skip entry/beg-cq/reg-2001
skip entry/beg-cq/reg-1043`
	if got := summary(p); got != want {
		t.Errorf("preview:\n%s\nwant:\n%s", got, want)
	}
	if len(entries) != 3 {
		t.Errorf("%d log entries for 3 changes", len(entries))
	}
	var it Item
	for _, x := range p.Items {
		if x.Key == "reg-1042" {
			it = x
		}
	}
	if fmt.Sprint(it.Changes) != "[{bib 117 171} {team Northgate Northgate Wushu}]" {
		t.Errorf("field changes %v", it.Changes)
	}
	f.read(func(tx *sql.Tx) error {
		id, _ := domain.IDByKey(tx, "competitors", "reg-1042")
		c, _ := domain.GetCompetitor(tx, id)
		if c.Bib != "171" || c.Team != "Northgate Wushu" || c.Name != "Wei Zhang" {
			t.Errorf("competitor %+v", c)
		}
		return nil
	})
}

func TestRunningOrderFollowsTheFile(t *testing.T) {
	f := newFixture(t)
	src := readTestdata(t)
	f.apply(src, Options{})
	// Swap the two beginner entries and add a third between them.
	reordered := strings.Replace(src,
		`  - { key: "beg-cq/reg-2001", event: beg-cq, competitor: "reg-2001" }
  - { key: "beg-cq/reg-1043", event: beg-cq, competitor: "reg-1043" }`,
		`  - { key: "beg-cq/reg-1043", event: beg-cq, competitor: "reg-1043" }
  - { key: "beg-cq/reg-1042", event: beg-cq, competitor: "reg-1042" }
  - { key: "beg-cq/reg-2001", event: beg-cq, competitor: "reg-2001" }`, 1)
	p, _ := f.apply(reordered, Options{})
	if !strings.Contains(summary(p), "create entry/beg-cq/reg-1042") || !strings.Contains(summary(p), "change entry/beg-cq/reg-2001 [order]") {
		t.Errorf("preview:\n%s", summary(p))
	}
	f.read(func(tx *sql.Tx) error {
		ev, _ := domain.IDByKey(tx, "events", "beg-cq")
		list, _ := domain.ListEntries(tx, ev)
		if got := keys(list); got != "beg-cq/reg-1043 beg-cq/reg-1042 beg-cq/reg-2001" {
			t.Errorf("running order %q", got)
		}
		return nil
	})
	// And again: nothing to do.
	p2, entries := f.apply(reordered, Options{})
	if len(entries) != 0 {
		t.Errorf("second import changed %d things:\n%s", len(entries), summary(p2))
	}
}

// eventsFile is a competition file of two rings and the given events, each
// written "<ring key>/<event key>", in that order, with one entry per event
// named after "+".
func eventsFile(events ...string) string {
	var b strings.Builder
	b.WriteString("format: tpz-competition\nversion: 1\ncompetition: { name: \"Event order\" }\n")
	b.WriteString("rings:\n  - { key: ring-1, name: \"Ring 1\" }\n  - { key: ring-2, name: \"Ring 2\" }\n")
	b.WriteString("competitors:\n  - { key: c1, name: \"Kim Lee\" }\n")
	var entries []string
	b.WriteString("events:\n")
	for _, e := range events {
		ring, key, _ := strings.Cut(e, "/")
		if k, entered := strings.CutSuffix(key, "+"); entered {
			key = k
			entries = append(entries, key)
		}
		fmt.Fprintf(&b, "  - { key: %s, name: \"Event %s\", ring: %s, ruleset: { id: uswu-ten-point, version: 2 } }\n", key, key, ring)
	}
	if len(entries) > 0 {
		b.WriteString("entries:\n")
		for _, key := range entries {
			fmt.Fprintf(&b, "  - { key: \"%s/c1\", event: %s, competitor: c1 }\n", key, key)
		}
	}
	return b.String()
}

// entriesFile is a competition file of ring 1 with events a and b and the given
// entries, each written "<event key>/<entry key>", in that order. Every entry
// has a competitor of its own.
func entriesFile(entries ...string) string {
	var competitors, records strings.Builder
	for _, e := range entries {
		event, key, _ := strings.Cut(e, "/")
		fmt.Fprintf(&competitors, "  - { key: c-%s, name: \"Competitor %s\" }\n", key, key)
		fmt.Fprintf(&records, "  - { key: %s, event: %s, competitor: c-%s }\n", key, event, key)
	}
	return strings.Replace(eventsFile("ring-1/a", "ring-1/b"), "competitors:\n", "competitors:\n"+competitors.String(), 1) + "entries:\n" + records.String()
}

// eventEntries is an event's entries in running order, by record key.
func (f *fixture) eventEntries(eventKey string) string {
	f.t.Helper()
	var out string
	f.read(func(tx *sql.Tx) error {
		ev, err := domain.IDByKey(tx, "events", eventKey)
		if err != nil {
			return err
		}
		list, err := domain.ListEntries(tx, ev)
		out = keys(list)
		return err
	})
	return out
}

// An entry's place is found among the entries that are in its event now, not
// among those the file moves there later or leaves where they are.
func TestEntryMovedToAnotherEventTakesItsPlaceInTheFile(t *testing.T) {
	for _, c := range []struct {
		name          string
		before, after []string
		a, b          string
	}{
		{"a new entry before one moving in", []string{"b/x"}, []string{"a/n", "a/x"}, "n x", ""},
		{"one moving in before one that is there", []string{"a/y", "b/x"}, []string{"a/x", "a/y"}, "x y", ""},
		{"a new entry, one moving in and one that is there", []string{"a/y", "b/x"}, []string{"a/n", "a/x", "a/y"}, "n x y", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.apply(entriesFile(c.before...), Options{})
			f.apply(entriesFile(c.after...), Options{})
			if a, b := f.eventEntries("a"), f.eventEntries("b"); a != c.a || b != c.b {
				t.Errorf("event a %q, event b %q; want %q and %q", a, b, c.a, c.b)
			}
			if p, entries := f.apply(entriesFile(c.after...), Options{}); len(entries) != 0 {
				t.Errorf("second import changed %d things:\n%s", len(entries), summary(p))
			}
		})
	}
}

// An entry that a conflict leaves in its old event is passed over when the
// entries after it are placed.
func TestEntryAfterOneThatIsNotMoved(t *testing.T) {
	f := newFixture(t)
	f.apply(entriesFile("a/y", "b/x"), Options{})
	saved := domain.RoutineHasInputs
	defer func() { domain.RoutineHasInputs = saved }()
	domain.RoutineHasInputs = func(q domain.DB, entryID string) (bool, error) {
		e, err := domain.GetEntry(q, entryID)
		return e != nil && e.Key == "x", err
	}
	p, _ := f.apply(entriesFile("a/x", "a/n", "a/y"), Options{})
	if p.Counts[Conflict] != 1 {
		t.Errorf("preview:\n%s", summary(p))
	}
	if a, b := f.eventEntries("a"), f.eventEntries("b"); a != "n y" || b != "x" {
		t.Errorf("event a %q, event b %q", a, b)
	}
}

// seat gives a ring its seats, five judges, and returns the ring's server
// identifier and its head judge's seat.
func (f *fixture) seat(ringKey string) (ring, head string) {
	f.t.Helper()
	f.read(func(tx *sql.Tx) error {
		var err error
		ring, err = domain.IDByKey(tx, "rings", ringKey)
		return err
	})
	if _, err := f.Model.Do(ctx, f.Store, f.req(), &domain.RingSeats{Ring: ring, Judges: 5}); err != nil {
		f.t.Fatal(err)
	}
	f.read(func(tx *sql.Tx) error {
		seats, err := domain.ListSeats(tx, ring)
		for _, s := range seats {
			if s.Kind == domain.SeatHead {
				head = s.ID
			}
		}
		return err
	})
	return ring, head
}

// ringEvents is a ring's events in order, by record key.
func (f *fixture) ringEvents(ringKey string) string {
	f.t.Helper()
	var out []string
	f.read(func(tx *sql.Tx) error {
		ring, _ := domain.IDByKey(tx, "rings", ringKey)
		events, err := domain.ListEvents(tx, ring)
		for _, e := range events {
			out = append(out, e.Key)
		}
		return err
	})
	return strings.Join(out, " ")
}

func TestEventOrderFollowsTheFile(t *testing.T) {
	f := newFixture(t)
	f.apply(eventsFile("ring-1/a", "ring-1/b", "ring-1/c", "ring-1/d", "ring-1/e", "ring-1/f", "ring-2/x", "ring-2/y"), Options{})
	if got := f.ringEvents("ring-1"); got != "a b c d e f" {
		t.Fatalf("ring 1 after the first import: %q", got)
	}

	// The host sends the schedule again with ring 1 in another order. An
	// event is moved only when it is out of order relative to the file's.
	reordered := eventsFile("ring-1/a", "ring-1/e", "ring-1/f", "ring-1/d", "ring-1/b", "ring-1/c", "ring-2/x", "ring-2/y")
	p, entries := f.apply(reordered, Options{})
	want := `skip competition/competition
skip ring/ring-1
skip ring/ring-2
skip competitor/c1
skip event/a
skip event/e
skip event/f
change event/d [order]
change event/b [order]
change event/c [order]
skip event/x
skip event/y`
	if got := summary(p); got != want {
		t.Errorf("preview:\n%s\nwant:\n%s", got, want)
	}
	if len(entries) != 3 {
		t.Errorf("%d log entries for 3 moves", len(entries))
	}
	for _, it := range p.Items {
		if it.Key == "d" && fmt.Sprint(it.Changes) != "[{order  after f}]" {
			t.Errorf("field changes %v", it.Changes)
		}
	}
	if got := f.ringEvents("ring-1"); got != "a e f d b c" {
		t.Errorf("ring 1 follows the file: %q", got)
	}
	if got := f.ringEvents("ring-2"); got != "x y" {
		t.Errorf("ring 2 was in order: %q", got)
	}
	// And again: nothing to do.
	p2, entries := f.apply(reordered, Options{})
	if len(entries) != 0 {
		t.Errorf("second import changed %d things:\n%s", len(entries), summary(p2))
	}
}

func TestEventOrderLeavesEventsNotInTheFile(t *testing.T) {
	f := newFixture(t)
	f.apply(eventsFile("ring-1/a", "ring-1/b", "ring-1/c", "ring-1/d"), Options{})
	// A file of part of the ring: a new event first, then two existing ones
	// the other way round. The new one goes before the first of the file's
	// events that is there; a and d are not in the file and keep their places.
	part := eventsFile("ring-1/n", "ring-1/c", "ring-1/b")
	p, _ := f.apply(part, Options{})
	if got := summary(p); !strings.Contains(got, "create event/n") || !strings.Contains(got, "skip event/c") || !strings.Contains(got, "change event/b [order]") {
		t.Errorf("preview:\n%s", got)
	}
	if got := f.ringEvents("ring-1"); got != "a n c b d" {
		t.Errorf("ring 1: %q", got)
	}
	if p2, entries := f.apply(part, Options{}); len(entries) != 0 {
		t.Errorf("second import changed %d things:\n%s", len(entries), summary(p2))
	}
}

func TestEventMovedToAnotherRingTakesItsPlaceInTheFile(t *testing.T) {
	f := newFixture(t)
	f.apply(eventsFile("ring-1/a", "ring-1/b", "ring-1/c", "ring-1/d", "ring-2/x", "ring-2/y"), Options{})
	f.seat("ring-2") // a ring takes an event only when its seats can run it
	// b and d go to ring 2: b first there, d between x and y.
	moved := eventsFile("ring-1/a", "ring-2/b", "ring-1/c", "ring-2/x", "ring-2/d", "ring-2/y")
	p, entries := f.apply(moved, Options{})
	if got := summary(p); !strings.Contains(got, "change event/b [ring,order]") || !strings.Contains(got, "change event/d [ring,order]") || len(entries) != 2 {
		t.Errorf("%d log entries; preview:\n%s", len(entries), got)
	}
	if r1, r2 := f.ringEvents("ring-1"), f.ringEvents("ring-2"); r1 != "a c" || r2 != "b x d y" {
		t.Errorf("ring 1 %q, ring 2 %q", r1, r2)
	}
	if p2, entries := f.apply(moved, Options{}); len(entries) != 0 {
		t.Errorf("second import changed %d things:\n%s", len(entries), summary(p2))
	}
}

func TestEventOnTheFloorIsNotMoved(t *testing.T) {
	f := newFixture(t)
	f.apply(eventsFile("ring-1/a+", "ring-1/b+", "ring-1/c+", "ring-1/d+"), Options{})
	// Ring 1 is on event b.
	ring, head := f.seat("ring-1")
	var entry string
	f.read(func(tx *sql.Tx) error {
		var err error
		entry, err = domain.IDByKey(tx, "entries", "b/c1")
		return err
	})
	to := &domain.RingGoto{Entry: entry}
	to.Ring = ring
	if _, err := f.Model.Do(ctx, f.Store, domain.Request{ID: "goto", Actor: store.Actor{Kind: store.ActorSeat, ID: head}}, to); err != nil {
		t.Fatal(err)
	}

	// The file has b last. Moving the event a ring is on needs the
	// organizer's confirmation and tells its head judge (13.4), so the import
	// leaves it and says so; the events after it are placed as if the file
	// did not have it.
	p, entries := f.apply(eventsFile("ring-1/c+", "ring-1/a+", "ring-1/d+", "ring-1/b+"), Options{})
	if p.Counts[Conflict] != 1 || len(entries) != 1 {
		t.Errorf("%d log entries; preview:\n%s", len(entries), summary(p))
	}
	for _, it := range p.Items {
		if it.Action == Conflict && (it.Key != "b" || !strings.Contains(it.Reason, "on the floor in Ring 1")) {
			t.Errorf("conflict %s: %q", it.Key, it.Reason)
		}
	}
	if got := f.ringEvents("ring-1"); got != "b c a d" {
		t.Errorf("ring 1: %q", got)
	}
}

func TestResemblanceIsAConflictNeverAMerge(t *testing.T) {
	f := newFixture(t)
	f.apply(readTestdata(t), Options{})
	src := `
format: tpz-competition
version: 1
competitors:
  - { key: "host-77", name: "wei  ZHANG", bib: "900" }
entries:
  - { key: "beg-cq/host-77", event: beg-cq, competitor: "host-77" }
`
	p := f.plan(src, Options{})
	want := `conflict competitor/host-77
error entry/beg-cq/host-77`
	if got := summary(p); got != want {
		t.Errorf("preview:\n%s\nwant:\n%s", got, want)
	}
	if r := p.Items[0].Resembles; r == nil || r.Key != "reg-1042" || r.Name != "Wei Zhang" {
		t.Errorf("resemblance %+v", p.Items[0])
	}
	if !strings.Contains(p.Items[1].Reason, `depends on competitor "host-77"`) {
		t.Errorf("dependent entry: %s", p.Items[1].Reason)
	}
	// Applying with the conflict unresolved imports nothing of it.
	if _, _, err := Apply(ctx, f.Store, f.Model, f.req(), []byte(src), Options{}); err == nil {
		t.Fatal("applied with an error")
	}

	// "Different": a new competitor.
	diff := Options{Resolutions: map[string]Resolution{"competitor/host-77": Different}}
	p = f.plan(src, diff)
	if got := summary(p); got != "create competitor/host-77\ncreate entry/beg-cq/host-77" {
		t.Errorf("different:\n%s", got)
	}

	// "Same": the existing competitor is updated and takes the file's key.
	same := Options{Resolutions: map[string]Resolution{"competitor/host-77": Same}}
	p, _ = f.apply(src, same)
	if got := summary(p); got != "change competitor/host-77 [key,name,bib]\ncreate entry/beg-cq/host-77" {
		t.Errorf("same:\n%s", got)
	}
	f.read(func(tx *sql.Tx) error {
		all, _ := domain.ListCompetitors(tx)
		if len(all) != 3 {
			t.Errorf("%d competitors after resolving as the same record", len(all))
		}
		if id, _ := domain.IDByKey(tx, "competitors", "reg-1042"); id != "" {
			t.Error("the old key is still there")
		}
		id, _ := domain.IDByKey(tx, "competitors", "host-77")
		c, _ := domain.GetCompetitor(tx, id)
		if c.Name != "wei  ZHANG" || c.Bib != "900" || c.Team != "Northgate" {
			t.Errorf("competitor %+v", c)
		}
		ev, _ := domain.IDByKey(tx, "events", "beg-cq")
		list, _ := domain.ListEntries(tx, ev)
		if len(list) != 3 || list[2].CompetitorID != id {
			t.Errorf("entries %v", keys(list))
		}
		return nil
	})
}

func TestErrorsStopOrAreSkippedOnRequest(t *testing.T) {
	f := newFixture(t)
	f.apply(readTestdata(t), Options{})
	src := `
format: tpz-competition
version: 1
competitors:
  - { key: "reg-3000", name: "New Person" }
  - { key: "reg-3001", name: "Bad Label", gender: Unknown }
events:
  - { key: new-event, name: "New", ring: ring-9, ruleset: { id: uswu-ten-point, version: 2 } }
entries:
  - { key: "beg-cq/reg-3000", event: beg-cq, competitor: "reg-3000" }
  - { key: "beg-cq/reg-3001", event: beg-cq, competitor: "reg-3001" }
  - { key: "new-event/reg-3000", event: new-event, competitor: "reg-3000" }
  - { key: "adv-nandu-cq-m/reg-3000", event: adv-nandu-cq-m, competitor: "reg-3000", declared: { sections: ["999Z", "", "", ""] } }
`
	p := f.plan(src, Options{})
	want := `change labels/gender
create competitor/reg-3000
create competitor/reg-3001
error event/new-event
create entry/beg-cq/reg-3000
create entry/beg-cq/reg-3001
error entry/new-event/reg-3000
error entry/adv-nandu-cq-m/reg-3000`
	if got := summary(p); got != want {
		t.Errorf("preview:\n%s\nwant:\n%s", got, want)
	}
	// "Unknown" is a gender label the file does not declare, so it is
	// collected rather than refused: the labels item adds it.
	if fmt.Sprint(p.NewLabels) != "map[gender:[{Unknown 1}]]" {
		t.Errorf("new labels %v", p.NewLabels)
	}
	if p.CanApply(Options{}) {
		t.Error("CanApply with errors and no continue")
	}
	if _, _, err := Apply(ctx, f.Store, f.Model, f.req(), []byte(src), Options{}); err == nil || !strings.Contains(err.Error(), "3 record(s) have errors") {
		t.Errorf("Apply with errors: %v", err)
	}
	p, entries := f.apply(src, Options{ContinueWithErrors: true})
	if len(entries) != 5 {
		t.Errorf("%d log entries, want the 5 valid records:\n%s", len(entries), summary(p))
	}
	for _, it := range p.Items {
		if it.Action == Error && !strings.Contains(it.Reason, "ring-9") && !strings.Contains(it.Reason, "999Z") && !strings.Contains(it.Reason, `depends on event "new-event"`) {
			t.Errorf("error reason %q", it.Reason)
		}
	}
}

func TestRoutineWithInputsIsAConflict(t *testing.T) {
	f := newFixture(t)
	src := readTestdata(t)
	f.apply(src, Options{})
	saved := domain.RoutineHasInputs
	defer func() { domain.RoutineHasInputs = saved }()
	domain.RoutineHasInputs = func(q domain.DB, entryID string) (bool, error) {
		e, err := domain.GetEntry(q, entryID)
		return e != nil && e.Key == "adv-nandu-cq-m/reg-1042", err
	}
	changed := strings.Replace(src, `sections: ["312A+324B 323B+1", "323A+3", "143B", ""]`, `sections: ["312A", "", "", ""]`, 1)
	changed = strings.Replace(changed, `name: "Li Na"`, `name: "Li Na Chen"`, 1)
	p, entries := f.apply(changed, Options{})
	if p.Counts[Conflict] != 1 || p.Counts[Change] != 1 || len(entries) != 1 {
		t.Errorf("preview:\n%s", summary(p))
	}
	for _, it := range p.Items {
		if it.Action == Conflict && !strings.Contains(it.Reason, "has inputs") {
			t.Errorf("conflict reason %q", it.Reason)
		}
	}
	f.read(func(tx *sql.Tx) error {
		id, _ := domain.IDByKey(tx, "entries", "adv-nandu-cq-m/reg-1042")
		e, _ := domain.GetEntry(tx, id)
		if fmt.Sprint(e.Declared) != "[312A+324B 323B+1 323A+3 143B ]" {
			t.Errorf("declared content changed under a routine with inputs: %v", e.Declared)
		}
		return nil
	})
}

func TestSetupExportThenImportReproducesTheSetup(t *testing.T) {
	f := newFixture(t)
	f.apply(readTestdata(t), Options{})
	// Add something the file could not say: a withdrawn entry and a retired ring.
	f.read(func(tx *sql.Tx) error { return nil })
	req := f.req()
	var enID, ringID string
	f.read(func(tx *sql.Tx) error {
		enID, _ = domain.IDByKey(tx, "entries", "beg-cq/reg-2001")
		return nil
	})
	if _, err := f.Model.Submit(ctx, f.Store, req, &domain.EntryUpdate{ID: enID, Status: ptr(domain.StatusWithdrawn)}, &domain.RingCreate{Key: "spare", Name: "Spare"}); err != nil {
		t.Fatal(err)
	}
	f.read(func(tx *sql.Tx) error {
		ringID, _ = domain.IDByKey(tx, "rings", "spare")
		return nil
	})
	if _, err := f.Model.Do(ctx, f.Store, f.req(), &domain.RingUpdate{ID: ringID, Status: ptr(domain.StatusRetired)}); err != nil {
		t.Fatal(err)
	}

	exported := f.export()
	out, err := compfile.Write(exported)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "spare") || strings.Contains(string(out), "beg-cq/reg-2001") {
		t.Errorf("export carries retired or withdrawn records:\n%s", out)
	}
	if !strings.Contains(string(out), "pairing: false") || !strings.Contains(string(out), "name: Lakeside Wushu Open 2026") {
		t.Errorf("export:\n%s", out)
	}

	g := newFixture(t)
	p, _ := g.apply(string(out), Options{})
	if p.Counts[Error]+p.Counts[Conflict] != 0 {
		t.Errorf("import of the export:\n%s", summary(p))
	}
	again, _ := compfile.Write(g.export())
	if !bytes.Equal(again, out) {
		t.Errorf("setup differs after export and import:\n%s\n---\n%s", out, again)
	}
	// Re-importing the export into the original changes nothing.
	p2, entries := f.apply(string(out), Options{})
	if len(entries) != 0 {
		t.Errorf("re-import of own export changed %d things:\n%s", len(entries), summary(p2))
	}
}

func TestFileLevelProblems(t *testing.T) {
	f := newFixture(t)
	p := f.plan("format: tpz-competition\nversion: 1\nrings: [{key: r, name: R}]\n", Options{})
	if len(p.Problems) != 1 || !strings.Contains(p.Problems[0], "must name one") || p.CanApply(Options{}) {
		t.Errorf("empty location without a competition name: %+v", p)
	}
	p = f.plan("format: nope\nversion: 1\n", Options{})
	if len(p.Problems) != 1 || !strings.Contains(p.Problems[0], "not a competition file") {
		t.Errorf("wrong format: %+v", p)
	}
	if _, _, err := Apply(ctx, f.Store, f.Model, f.req(), []byte("format: nope\nversion: 1\n"), Options{}); err == nil {
		t.Error("applied a file with problems")
	}
}

func TestNormalize(t *testing.T) {
	for a, b := range map[string]string{"Wei  ZHANG": "wei zhang", "José Núñez": "jose nunez", " Li\tNa ": "li na", "Zhang Wei": "zhang wei"} {
		if got := Normalize(a); got != b {
			t.Errorf("Normalize(%q) = %q, want %q", a, got, b)
		}
	}
	if Normalize("Zhang Wei") == Normalize("Wei Zhang") {
		t.Error("word order is not folded")
	}
}

func ptr[T any](v T) *T { return &v }

// No two rings have one name (13.2), so a file that would give a ring the name
// of another is told so in the preview, and the rest can still be imported.
func TestImportRefusesTheNameOfAnotherRing(t *testing.T) {
	f := newFixture(t)
	file := func(rings string) string {
		return "format: tpz-competition\nversion: 1\ncompetition: { name: Names }\nrings:\n" + rings
	}
	f.apply(file("  - { key: a, name: East }\n  - { key: b, name: West }\n  - { key: d, name: South }\n"), Options{})
	p := f.plan(file("  - { key: a, name: North }\n  - { key: b, name: East }\n  - { key: c, name: south }\n"), Options{})
	var got []string
	for _, it := range p.Items {
		if it.Kind == "ring" {
			got = append(got, it.Key+" "+string(it.Action)+" "+it.Reason)
		}
	}
	// The name that ring a gives up in the same file is free for ring b.
	if s := strings.Join(got, "|"); s != `a change |b change |c error a ring named "South" already exists` {
		t.Errorf("rings: %s", s)
	}
}

// A retired competitor takes no entry (13.5), and an import leaves them retired:
// a file that enters one is told so in the preview, whether it lists them or not.
func TestImportRefusesAnEntryOfARetiredCompetitor(t *testing.T) {
	f := newFixture(t)
	const head = "format: tpz-competition\nversion: 1\ncompetition: { name: Retired }\n"
	const setup = "rings:\n  - { key: r, name: Ring }\nevents:\n  - { key: e, name: Event, ring: r, ruleset: { id: uswu-ten-point, version: 2 } }\n"
	const competitor = "competitors:\n  - { key: c, name: Late Entry }\n"
	const entry = "entries:\n  - { key: e/c, event: e, competitor: c }\n"
	f.apply(head+setup+competitor, Options{})
	var id string
	f.read(func(tx *sql.Tx) error { id, _ = domain.IDByKey(tx, "competitors", "c"); return nil })
	if _, err := f.Model.Do(ctx, f.Store, f.req(), &domain.CompetitorUpdate{ID: id, Status: ptr(domain.StatusRetired)}); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{head + entry, head + competitor + entry} {
		p := f.plan(src, Options{})
		if it := p.Items[len(p.Items)-1]; it.Key != "e/c" || it.Action != Error || it.Reason != `depends on competitor "c", who is retired` {
			t.Errorf("item %+v", it)
		}
	}
}

// A record that needs one the import leaves retired is told so in the preview,
// and what the preview does not refuse is accepted when it is applied (2.4).
func TestImportOfRecordsThatNeedARetiredOne(t *testing.T) {
	const head = "format: tpz-competition\nversion: 1\ncompetition: { name: Retired }\n"
	const uswu, iwuf = "{ id: uswu-ten-point, version: 2 }", "{ id: iwuf-2024-ab, version: 2 }"
	// Somebody new, so that every import has something to apply.
	const added = "competitors:\n  - { key: n, name: Newcomer }\n"
	saved := domain.RoutinesHaveInputs
	defer func() { domain.RoutinesHaveInputs = saved }()
	domain.RoutinesHaveInputs = func(q domain.DB, eventID string) (bool, error) { return true, nil }
	for _, c := range []struct{ name, src, want string }{
		{"a retired ring given the name of another",
			"rings:\n  - { key: b, name: East }\n" + added + "events:\n  - { key: new, name: New, ring: b, ruleset: " + uswu + " }\n",
			`ring/b error a ring named "East" already exists|event/new error depends on ring "b", which is retired`},
		{"an event of a retired ring that the file does not list",
			added + "events:\n  - { key: new, name: New, ring: b, ruleset: " + uswu + " }\n",
			`event/new error depends on ring "b", which is retired`},
		{"an entry of a retired event that the file does not list",
			added + "entries:\n  - { key: gone/n, event: gone, competitor: n }\n",
			`entry/gone/n error depends on event "gone", which is retired`},
		{"an entry of a retired event left alone as a conflict",
			added + "events:\n  - { key: gone, name: Gone, ring: a, ruleset: " + iwuf + " }\nentries:\n  - { key: gone/n, event: gone, competitor: n }\n",
			`event/gone conflict changes the ruleset from uswu-ten-point v2 to iwuf-2024-ab v2, but routines in this event have inputs; change it in the organizer app|entry/gone/n error depends on event "gone", which is retired`},
		{"a retired competitor under another key",
			added + "  - { key: new, name: Late Entry }\nentries:\n  - { key: e/new, event: e, competitor: new }\n",
			`competitor/new change |entry/e/new error depends on competitor "new", who is retired`},
		{"a ring and an event that the file lists, and so reinstates",
			"rings:\n  - { key: b, name: West }\n" + added + "events:\n  - { key: gone, name: Gone, ring: a, ruleset: " + uswu + " }\n  - { key: new, name: New, ring: b, ruleset: " + uswu + " }\nentries:\n  - { key: gone/n, event: gone, competitor: n }\n",
			`ring/b change |event/gone change |event/new create |entry/gone/n create `},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.apply(head+"rings:\n  - { key: a, name: East }\n  - { key: b, name: West }\ncompetitors:\n  - { key: old, name: Late Entry }\n"+
				"events:\n  - { key: e, name: Event, ring: a, ruleset: "+uswu+" }\n  - { key: gone, name: Gone, ring: a, ruleset: "+uswu+" }\n", Options{})
			id := func(table, key string) string {
				var id string
				f.read(func(tx *sql.Tx) (err error) { id, err = domain.IDByKey(tx, table, key); return err })
				return id
			}
			f.Do(domaintest.Organizer, &domain.RingUpdate{ID: id("rings", "b"), Status: ptr(domain.StatusRetired)})
			f.Do(domaintest.Organizer, &domain.EventUpdate{ID: id("events", "gone"), Status: ptr(domain.StatusRetired)})
			f.Do(domaintest.Organizer, &domain.CompetitorUpdate{ID: id("competitors", "old"), Status: ptr(domain.StatusRetired)})
			p, _ := f.apply(head+c.src, Options{ContinueWithErrors: true, Resolutions: map[string]Resolution{"competitor/new": Same}})
			var got []string
			for _, it := range p.Items {
				if it.Kind != "competition" && it.Key != "n" {
					got = append(got, fmt.Sprintf("%s/%s %s %s", it.Kind, it.Key, it.Action, it.Reason))
				}
			}
			if s := strings.Join(got, "|"); s != c.want {
				t.Errorf("preview: %s\nwant: %s", s, c.want)
			}
			if id("competitors", "n") == "" {
				t.Error("the rest was not imported")
			}
		})
	}
}

// peopleFile is a competition file of ring 1 with events a and b, the given
// competitors, each written "<key>/<name>/<team>", and the given entries, each
// written "<event key>/<competitor key>", which is then the entry's key as it is
// in a file made of a CSV, or with a key of its own after "=".
func peopleFile(competitors, entries []string) string {
	var b strings.Builder
	b.WriteString("format: tpz-competition\nversion: 1\ncompetition: { name: People }\nrings:\n  - { key: ring-1, name: \"Ring 1\" }\ncompetitors:\n")
	for _, c := range competitors {
		f := strings.Split(c, "/")
		fmt.Fprintf(&b, "  - { key: %s, name: \"%s\", team: \"%s\" }\n", f[0], f[1], f[2])
	}
	b.WriteString("events:\n")
	for _, e := range []string{"a", "b"} {
		fmt.Fprintf(&b, "  - { key: %s, name: \"Event %s\", ring: ring-1, ruleset: { id: uswu-ten-point, version: 2 } }\n", e, e)
	}
	if len(entries) > 0 {
		b.WriteString("entries:\n")
	}
	for _, e := range entries {
		pair, key, own := strings.Cut(e, "=")
		if !own {
			key = pair
		}
		event, competitor, _ := strings.Cut(pair, "/")
		fmt.Fprintf(&b, "  - { key: %s, event: %s, competitor: %s }\n", key, event, competitor)
	}
	return b.String()
}

// planApply plans a file and applies it, which checks the replay as well, and
// returns the preview without the ring's and the events' lines.
func (f *fixture) planApply(src string, opts Options) string {
	f.t.Helper()
	p := f.plan(src, opts)
	if applied, _ := f.apply(src, opts); summary(applied) != summary(p) {
		f.t.Errorf("applied:\n%s\npreviewed:\n%s", summary(applied), summary(p))
	}
	return people(p)
}

// people is a preview's lines for competitors and entries.
func people(p *Preview) string {
	var lines []string
	for _, line := range strings.Split(summary(p), "\n") {
		if strings.Contains(line, " competitor/") || strings.Contains(line, " entry/") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// item is a preview's item for a record.
func item(t *testing.T, p *Preview, kind, key string) Item {
	t.Helper()
	for _, it := range p.Items {
		if it.Kind == kind && it.Key == key {
			return it
		}
	}
	t.Fatalf("no %s %q in the preview:\n%s", kind, key, summary(p))
	return Item{}
}

// places is every entry of events a and b: its event, identifier and place.
func (f *fixture) places() string {
	f.t.Helper()
	var out []string
	f.read(func(tx *sql.Tx) error {
		for _, key := range []string{"a", "b"} {
			ev, _ := domain.IDByKey(tx, "events", key)
			list, err := domain.ListEntries(tx, ev)
			if err != nil {
				return err
			}
			for _, e := range list {
				out = append(out, key, e.ID, e.Order)
			}
		}
		return nil
	})
	return strings.Join(out, " ")
}

func same(keys ...string) Options {
	o := Options{Resolutions: map[string]Resolution{}}
	for _, k := range keys {
		o.Resolutions["competitor/"+k] = Same
	}
	return o
}

// A changed team changes the key of a competitor without a bib, and of their
// entries: answered with "same record", they are the records that were there.
func TestSameRecordTakesItsEntriesAlong(t *testing.T) {
	f := newFixture(t)
	f.apply(peopleFile([]string{"wei-n/Wei Zhang/Northgate", "li/Li Na/Northgate"}, []string{"a/wei-n", "a/li", "b/li", "b/wei-n"}), Options{})
	before := f.places()
	src := peopleFile([]string{"wei-s/Wei Zhang/Southgate", "li/Li Na/Northgate"}, []string{"a/wei-s", "a/li", "b/li", "b/wei-s"})
	want := `change competitor/wei-s [key,team]
skip competitor/li
change entry/a/wei-s [key]
skip entry/a/li
skip entry/b/li
change entry/b/wei-s [key]`
	if got := f.planApply(src, same("wei-s")); got != want {
		t.Errorf("preview:\n%s\nwant:\n%s", got, want)
	}
	if got := f.places(); got != before {
		t.Errorf("entries %s, before %s", got, before)
	}
	if a, b := f.eventEntries("a"), f.eventEntries("b"); a != "a/wei-s a/li" || b != "b/li b/wei-s" {
		t.Errorf("event a %q, event b %q", a, b)
	}
	if p, entries := f.apply(src, Options{}); len(entries) != 0 {
		t.Errorf("the file again changed %d things:\n%s", len(entries), summary(p))
	}
}

// An entry is matched by its key, else by its competitor and event, of which
// there can be only one (2.6).
func TestEntryIsFoundByItsKeyOrItsPair(t *testing.T) {
	const north, south = "wei/Wei Zhang/Northgate", "wei-s/Wei Zhang/Southgate"
	for _, c := range []struct {
		name          string
		before, after string // the competitor
		entry, again  string // the entry, then the file's
		withdrawn     bool
		inputs        bool
		want          string
	}{
		{"a key of its own", north, south, "a/wei=E1", "a/wei-s=E1", false, false, "skip entry/E1"},
		{"another key", north, north, "a/wei=E1", "a/wei=E2", false, false, "change entry/E2 [key]"},
		{"withdrawn", north, south, "a/wei", "a/wei-s", true, false, "change entry/a/wei-s [key,status]"},
		{"with inputs", north, south, "a/wei", "a/wei-s", false, true, "change entry/a/wei-s [key]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.apply(peopleFile([]string{c.before}, []string{c.entry}), Options{})
			before := f.places()
			if c.withdrawn {
				var id string
				f.read(func(tx *sql.Tx) (err error) { id, err = domain.IDByKey(tx, "entries", c.entry); return err })
				f.Do(domaintest.Organizer, &domain.EntryUpdate{ID: id, Status: ptr(domain.StatusWithdrawn)})
			}
			saved := domain.RoutineHasInputs
			defer func() { domain.RoutineHasInputs = saved }()
			domain.RoutineHasInputs = func(domain.DB, string) (bool, error) { return c.inputs, nil }
			src := peopleFile([]string{c.after}, []string{c.again})
			if got := f.planApply(src, same("wei-s")); !strings.HasSuffix(got, "\n"+c.want) {
				t.Errorf("preview:\n%s\nwant %s", got, c.want)
			}
			if got := f.places(); got != before {
				t.Errorf("entries %s, before %s", got, before)
			}
			if p, entries := f.apply(src, Options{}); len(entries) != 0 {
				t.Errorf("the file again changed %d things:\n%s", len(entries), summary(p))
			}
		})
	}
}

// An entry with a key of its own does not go to a new competitor of the name.
func TestEntryStaysWithItsCompetitor(t *testing.T) {
	f := newFixture(t)
	f.apply(peopleFile([]string{"wei/Wei Zhang/Northgate"}, []string{"a/wei=E1"}), Options{})
	p := f.plan(peopleFile([]string{"wei-s/Wei Zhang/Southgate"}, []string{"a/wei-s=E1"}), Options{Resolutions: map[string]Resolution{"competitor/wei-s": Different}})
	if it := item(t, p, "entry", "E1"); it.Action != Error || !strings.Contains(it.Reason, `belongs to competitor "wei", not "wei-s"`) {
		t.Errorf("item %+v", it)
	}
}

// Entries are placed against the keys the others have when it is their turn:
// one that takes a new key has its old one until then, and keeps it when a
// conflict leaves it as it is.
func TestEntriesArePlacedAgainstOnesThatTakeAKey(t *testing.T) {
	f := newFixture(t)
	f.apply(peopleFile([]string{"wei/Wei Zhang/Northgate"}, []string{"a/wei"}), Options{})
	src := peopleFile([]string{"wei-s/Wei Zhang/Southgate", "li/Li Na/Northgate", "bo/Bo Li/Northgate"}, []string{"a/li", "a/wei-s", "a/bo"})
	if got := f.planApply(src, same("wei-s")); !strings.HasSuffix(got, "create entry/a/li\nchange entry/a/wei-s [key]\ncreate entry/a/bo") {
		t.Errorf("preview:\n%s", got)
	}
	if got := f.eventEntries("a"); got != "a/li a/wei-s a/bo" {
		t.Errorf("event a: %q", got)
	}

	g := newFixture(t)
	complete := readTestdata(t)
	g.apply(complete, Options{})
	saved := domain.RoutineHasInputs
	defer func() { domain.RoutineHasInputs = saved }()
	domain.RoutineHasInputs = func(q domain.DB, entryID string) (bool, error) {
		e, err := domain.GetEntry(q, entryID)
		return e != nil && e.Key == "adv-nandu-cq-m/reg-1042", err
	}
	declared := `
format: tpz-competition
version: 1
entries:
  - { key: new, event: adv-nandu-cq-m, competitor: reg-1042, declared: { sections: ["312A", "", "", ""] } }
  - { key: added, event: adv-nandu-cq-m, competitor: reg-2001, declared: { sections: ["312A", "", "", ""] } }
`
	if got := g.planApply(declared, Options{}); got != "conflict entry/new [key,declared]\ncreate entry/added" {
		t.Errorf("preview:\n%s", got)
	}
	if got := g.eventEntries("adv-nandu-cq-m"); got != "adv-nandu-cq-m/reg-1042 added adv-nandu-cq-m/reg-1043" {
		t.Errorf("event: %q", got)
	}
}

// A competitor has one entry in an event, so the preview refuses what would
// give them a second while the first is still there.
func TestEntryOfATakenPairIsAnError(t *testing.T) {
	wei := []string{"wei/Wei Zhang/Northgate"}
	for _, c := range []struct {
		name          string
		before, after []string
		want          string
		reason        string // of E1 or E2, whichever is refused
	}{
		{"a new entry before the one there is moved away", []string{"a/wei=E1"}, []string{"a/wei=E2", "b/wei=E1"}, "error entry/E2\nchange entry/E1 [event]", `the competitor already has another entry in the event, "E1"`},
		{"a new entry after it", []string{"a/wei=E1"}, []string{"b/wei=E1", "a/wei=E2"}, "change entry/E1 [event]\ncreate entry/E2", ""},
		{"an entry moved to where another is", []string{"a/wei=E1", "b/wei=E2"}, []string{"b/wei=E1"}, "error entry/E1", `the competitor already has another entry in the event, "E2"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.apply(peopleFile(wei, c.before), Options{})
			src, opts := peopleFile(wei, c.after), Options{ContinueWithErrors: true}
			p := f.plan(src, opts)
			for _, it := range p.Items {
				if it.Action == Error && it.Reason != c.reason {
					t.Errorf("%s: %q", it.Key, it.Reason)
				}
			}
			if got := f.planApply(src, opts); got != "skip competitor/wei\n"+c.want {
				t.Errorf("preview:\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}

// Whom a new competitor resembles is the first of the name whom the file does
// not have itself (2.8).
func TestResemblanceNamesTheOneTheFileDoesNotHave(t *testing.T) {
	f := newFixture(t)
	f.apply(peopleFile([]string{"wei-a/Wei Zhang/Northgate", "wei-l/Wei Zhang/Lakeside"}, []string{"a/wei-a", "a/wei-l"}), Options{})
	for _, listed := range [][]string{{"wei-a/Wei Zhang/Northgate"}, nil} { // as a competitor and in an entry, or in an entry only
		src := peopleFile(append(listed, "wei-e/Wei Zhang/Eastside"), []string{"a/wei-a", "a/wei-e"})
		it := item(t, f.plan(src, Options{}), "competitor", "wei-e")
		if it.Action != Conflict || it.Resembles == nil || it.Resembles.Key != "wei-l" {
			t.Errorf("item %+v resembles %+v", it, it.Resembles)
		}
	}
}

// "Same record" never makes two people of the file into one: it stays a
// conflict with its choice.
func TestSameRecordIsNotAnotherOfTheFile(t *testing.T) {
	f := newFixture(t)
	f.apply(peopleFile([]string{"wei-n/Wei Zhang/Northgate"}, []string{"a/wei-n"}), Options{})
	const reason = `"Wei Zhang" (wei-n) is another record of the file already; choose different record`
	refused := func(p *Preview, key string) {
		t.Helper()
		if it := item(t, p, "competitor", key); it.Action != Conflict || it.Reason != reason || it.Resembles == nil || it.Resembles.Key != "wei-n" {
			t.Errorf("item %+v resembles %+v", it, it.Resembles)
		}
	}
	refused(f.plan(peopleFile([]string{"wei-n/Wei Zhang/Northgate", "wei-s/Wei Zhang/Southgate"}, []string{"a/wei-n", "a/wei-s"}), same("wei-s")), "wei-s")
	refused(f.plan(peopleFile([]string{"wei-s/Wei Zhang/Southgate"}, []string{"a/wei-n", "b/wei-s"}), same("wei-s")), "wei-s")

	// One there and two new: either may be the same one, but not both.
	two := peopleFile([]string{"wei-s/Wei Zhang/Southgate", "wei-t/Wei Zhang/Tideway"}, []string{"a/wei-s", "a/wei-t"})
	refused(f.plan(two, same("wei-s", "wei-t")), "wei-t")
	second := same("wei-t")
	second.Resolutions["competitor/wei-s"] = Different
	if got := f.planApply(two, second); got != "create competitor/wei-s\nchange competitor/wei-t [key,team]\ncreate entry/a/wei-s\nchange entry/a/wei-t [key]" {
		t.Errorf("preview:\n%s", got)
	}
	if got := f.eventEntries("a"); got != "a/wei-s a/wei-t" {
		t.Errorf("event a: %q", got)
	}
}

// Two of a name there and two new ones: each new one names another, whatever
// has been answered.
func TestAnswersDoNotChangeWhomOthersMean(t *testing.T) {
	f := newFixture(t)
	f.apply(peopleFile([]string{"wei-1/Wei Zhang/Northgate", "wei-2/Wei Zhang/Lakeside"}, nil), Options{})
	id := func(key string) string {
		var id string
		f.read(func(tx *sql.Tx) (err error) { id, err = domain.IDByKey(tx, "competitors", key); return err })
		return id
	}
	src := peopleFile([]string{"wei-s/Wei Zhang/Southgate", "wei-t/Wei Zhang/Tideway"}, nil)
	means := map[string]string{"wei-s": "wei-1", "wei-t": "wei-2"}
	answers := []Resolution{"", Same, Different}
	for _, first := range answers {
		for _, second := range answers {
			p := f.plan(src, Options{Resolutions: map[string]Resolution{"competitor/wei-s": first, "competitor/wei-t": second}})
			for key, answer := range map[string]Resolution{"wei-s": first, "wei-t": second} {
				it := item(t, p, "competitor", key)
				switch answer {
				case Same:
					if it.Action != Change || it.existing != id(means[key]) {
						t.Errorf("answers %q and %q: %s is %+v, not %s", first, second, key, it, means[key])
					}
				case Different:
					if it.Action != Create {
						t.Errorf("answers %q and %q: %s is %+v", first, second, key, it)
					}
				default:
					if it.Action != Conflict || it.Resembles.Key != means[key] {
						t.Errorf("answers %q and %q: %s resembles %+v, not %s", first, second, key, it.Resembles, means[key])
					}
				}
			}
		}
	}
}
