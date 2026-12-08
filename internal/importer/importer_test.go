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
	"tpz/internal/store"
)

var ctx = context.Background()

type fixture struct {
	t *testing.T
	s *store.Store
	m *domain.Model
	n int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	m := domain.New(nil, &domain.Counter{})
	s, err := store.Open(t.TempDir(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &fixture{t: t, s: s, m: m}
}

func (f *fixture) req() domain.Request {
	f.n++
	return domain.Request{ID: fmt.Sprintf("import%d", f.n), Actor: store.Actor{Kind: store.ActorUser, ID: "organizer"}, Device: "laptop"}
}

func (f *fixture) plan(src string, opts Options) *Preview {
	f.t.Helper()
	var p *Preview
	err := f.s.Read(ctx, func(tx *sql.Tx) error {
		var err error
		p, err = Plan(tx, f.m.Rulesets(), []byte(src), opts)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fixture) apply(src string, opts Options) (*Preview, []store.Entry) {
	f.t.Helper()
	p, entries, err := Apply(ctx, f.s, f.m, f.req(), []byte(src), opts)
	if err != nil {
		f.t.Fatalf("Apply: %v\n%s", err, summary(p))
	}
	if err := f.s.Verify(ctx); err != nil {
		f.t.Errorf("replay after import: %v", err)
	}
	return p, entries
}

func (f *fixture) read(fn func(tx *sql.Tx) error) {
	f.t.Helper()
	if err := f.s.Read(ctx, fn); err != nil {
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
	if fmt.Sprint(p.NewLabels) != "map[age-group:[Adult Youth] experience:[Beginner Intermediate Advanced] gender:[Female Male]]" {
		t.Errorf("new labels %v", p.NewLabels)
	}
	if p.Counts[Create] != 12 || p.Counts[Change] != 3 || !p.CanApply(Options{}) {
		t.Errorf("counts %v", p.Counts)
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
	if _, _, err := Apply(ctx, f.s, f.m, f.req(), []byte(src), Options{}); err == nil {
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
  - { key: new-event, name: "New", ring: ring-9, ruleset: { id: uswu-ten-point, version: 1 } }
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
	if fmt.Sprint(p.NewLabels) != "map[gender:[Unknown]]" {
		t.Errorf("new labels %v", p.NewLabels)
	}
	if p.CanApply(Options{}) {
		t.Error("CanApply with errors and no continue")
	}
	if _, _, err := Apply(ctx, f.s, f.m, f.req(), []byte(src), Options{}); err == nil || !strings.Contains(err.Error(), "3 record(s) have errors") {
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
	if _, err := f.m.Submit(ctx, f.s, req, &domain.EntryUpdate{ID: enID, Status: ptr(domain.StatusWithdrawn)}, &domain.RingCreate{Key: "spare", Name: "Spare"}); err != nil {
		t.Fatal(err)
	}
	f.read(func(tx *sql.Tx) error {
		ringID, _ = domain.IDByKey(tx, "rings", "spare")
		return nil
	})
	if _, err := f.m.Do(ctx, f.s, f.req(), &domain.RingUpdate{ID: ringID, Status: ptr(domain.StatusRetired)}); err != nil {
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
	if _, _, err := Apply(ctx, f.s, f.m, f.req(), []byte("format: nope\nversion: 1\n"), Options{}); err == nil {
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

func TestPreviewIsJSON(t *testing.T) {
	f := newFixture(t)
	p := f.plan(readTestdata(t), Options{})
	b, err := json.Marshal(p)
	if err != nil || !strings.Contains(string(b), `"action":"create"`) || strings.Contains(string(b), "existing") {
		t.Errorf("preview JSON: %v %s", err, b)
	}
}

func ptr[T any](v T) *T { return &v }
