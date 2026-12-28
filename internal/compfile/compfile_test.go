package compfile

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"tpz/internal/domain"
	"tpz/internal/domain/domaintest"
)

func standalone(t *testing.T) *Standalone {
	t.Helper()
	s, err := NewStandalone()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func readValid(t *testing.T) ([]byte, *File) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", "valid", "complete.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	f, ps := Check(src, standalone(t))
	if len(ps) > 0 {
		t.Fatalf("valid file has problems:\n%v", ps)
	}
	return src, f
}

func TestValidFileReadsCompletely(t *testing.T) {
	_, f := readValid(t)
	if f.Version != 1 || f.Competition.Name != "Lakeside Wushu Open 2026" || f.Source == "" {
		t.Errorf("header %+v", f)
	}
	if len(f.Rings) != 2 || len(f.Competitors) != 3 || len(f.Events) != 2 || len(f.Entries) != 4 {
		t.Fatalf("counts %d %d %d %d", len(f.Rings), len(f.Competitors), len(f.Events), len(f.Entries))
	}
	c := f.Competitors[0]
	if c.Key != "reg-1042" || c.Bib != "117" || c.Team != "Northgate" || c.Gender != "Male" || c.AgeGroup != "Adult" || c.Experience != "Advanced" {
		t.Errorf("competitor %+v", c)
	}
	if !f.Competitors[2].PublicBibOnly || f.Competitors[1].Contact != "li@example.org" {
		t.Errorf("competitors %+v", f.Competitors)
	}
	e := f.Events[0]
	if e.Ruleset != (domain.RulesetRef{ID: "iwuf-2024", Version: 2}) || e.Style != "changquan" || e.Labels["gender"] != "Male" || e.Pairing != nil {
		t.Errorf("event %+v", e)
	}
	if f.Events[1].Pairing == nil || *f.Events[1].Pairing {
		t.Errorf("event pairing %+v", f.Events[1])
	}
	en := f.Entries[0]
	if en.Key != "adv-nandu-cq-m/reg-1042" || en.Event != "adv-nandu-cq-m" || en.Competitor != "reg-1042" || fmt.Sprint(en.Declared.Strings()) != "[312A+324B 323B+1 323A+3 143B ]" {
		t.Errorf("entry %+v", en)
	}
	if f.Entries[1].Declared != nil {
		t.Errorf("entry without declared content has %+v", f.Entries[1].Declared)
	}
	if fmt.Sprint(f.Labels["gender"]) != "[Female Male]" || f.Labels["age-group"] != nil {
		t.Errorf("labels %v", f.Labels)
	}
}

// Every file in testdata/invalid carries "# expect: <path>: <text>" lines;
// each must match a reported problem, with a line number, and the file must
// be refused.
func TestEveryValidationErrorHasAnExampleFile(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "invalid", "*.yaml"))
	if err != nil || len(files) < 20 {
		t.Fatalf("%d example files (%v)", len(files), err)
	}
	ctx := standalone(t)
	for _, name := range files {
		t.Run(filepath.Base(name), func(t *testing.T) {
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			var expects [][2]string
			sc := bufio.NewScanner(bytes.NewReader(src))
			for sc.Scan() {
				line := sc.Text()
				if rest, ok := strings.CutPrefix(line, "# expect: "); ok {
					path, text, _ := strings.Cut(rest, ": ")
					expects = append(expects, [2]string{path, text})
				}
			}
			if len(expects) == 0 {
				t.Fatal("the file has no expect line")
			}
			f, ps := Check(src, ctx)
			if f != nil || len(ps) == 0 {
				t.Fatal("the file was accepted")
			}
			for _, want := range expects {
				found := false
				for _, p := range ps {
					if p.Path == want[0] && strings.Contains(p.Message, want[1]) {
						found = true
						if p.Line == 0 {
							t.Errorf("problem %q has no line number", p.Message)
						}
					}
				}
				if !found {
					t.Errorf("no problem at %q containing %q; got:\n%v", want[0], want[1], ps)
				}
			}
		})
	}
}

func TestProblemsNameTheRecord(t *testing.T) {
	src, _ := os.ReadFile(filepath.Join("testdata", "invalid", "declared-bad-code.yaml"))
	_, ps := Check(src, standalone(t))
	if len(ps) != 1 || ps[0].Record != "entry" || ps[0].Key != "x" || !strings.HasPrefix(ps[0].Message, `entry "x": `) {
		t.Errorf("problems %+v", ps)
	}
	// Schema problems name the record too, from the path.
	src, _ = os.ReadFile(filepath.Join("testdata", "invalid", "unknown-field.yaml"))
	_, ps = Check(src, standalone(t))
	if len(ps) != 1 || ps[0].Record != "competitor" || ps[0].Line != 5 {
		t.Errorf("schema problems %+v", ps)
	}
	if !strings.Contains(ps.Error(), "line 5:") {
		t.Errorf("Error() = %q", ps.Error())
	}
}

// What many records refer to and is not there is one problem in the summary;
// what is wrong with one record, or alike in several, stays with each (2.14).
func TestSummaryStatesASharedCauseOnce(t *testing.T) {
	src := []byte(`
format: tpz-competition
version: 1
rings:
  - { key: r, name: R }
competitors:
  - { key: a, name: A }
  - { key: b, name: B }
  - { key: b, name: B }
  - { key: a, name: A }
events:
  - { key: ev, name: One, ring: r, ruleset: { id: iwuf-2024, version: 1 } }
  - { key: ev2, name: Two, ring: nowhere, ruleset: { id: uswu-ten-point, version: 2 } }
entries:
  - { key: x, event: ev, competitor: a, declared: { sections: ["312A", "", "", ""] } }
  - { key: y, event: ev, competitor: b, declared: { sections: ["312A", "", "", ""] } }
`)
	_, ps := Check(src, standalone(t))
	if len(ps) != 6 {
		t.Fatalf("%d problems, not 6:\n%v", len(ps), ps)
	}
	var got []string
	for _, p := range ps.Summary() {
		got = append(got, fmt.Sprintf("%d %s %s", p.Line, p.Key, p.Message))
	}
	want := []string{
		`9 b competitor "b": record key is used twice`,
		`10 a competitor "a": record key is used twice`,
		`0  ruleset iwuf-2024 v1 is not loaded`,
		`13 ev2 event "ev2": ring "nowhere" is neither in this file nor in the competition`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("summary:\n%s\nnot:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestWriteThenReadRoundTrips(t *testing.T) {
	_, f := readValid(t)
	f.Version = 0 // the writer sets it
	out, err := Write(f)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "format: tpz-competition\nversion: 1\n") {
		t.Errorf("header:\n%s", out)
	}
	// Numeric-looking text stays text.
	if !strings.Contains(string(out), `bib: "117"`) || !strings.Contains(string(out), `- ""`) {
		t.Errorf("quoting:\n%s", out)
	}
	back, ps := Check(out, standalone(t))
	if len(ps) > 0 {
		t.Fatalf("written file has problems:\n%v\n%s", ps, out)
	}
	f.Version = Version
	a, _ := json.Marshal(back)
	b, _ := json.Marshal(f)
	if !bytes.Equal(a, b) {
		t.Errorf("round trip differs:\n%s\n%s", a, b)
	}
	if again, _ := Write(back); !bytes.Equal(again, out) {
		t.Error("writing twice gives different output")
	}
}

func TestStoreContextSeesTheCompetition(t *testing.T) {
	ctx := context.Background()
	w := domaintest.New(t, nil)
	s, m := w.Store, w.Model
	if _, err := m.Submit(ctx, s, w.Request(domaintest.Organizer),
		&domain.CompetitionCreate{Name: "Lakeside Open"},
		&domain.LabelsSet{Category: domain.CategoryGender, Values: []string{"Female", "Male"}},
		&domain.RingCreate{Key: "ring-1", Name: "Ring 1"},
		&domain.CompetitorCreate{Key: "reg-1", Name: "Wei Zhang"},
		&domain.EventCreate{Key: "ev", Name: "Event", RingKey: "ring-1", Ruleset: domain.RulesetRef{ID: "iwuf-2024", Version: 2}, Style: "changquan"},
	); err != nil {
		t.Fatal(err)
	}
	// References to the competition's records resolve; the existing event's
	// ruleset validates the declared content; the competition's labels count
	// as defined.
	src := []byte(`
format: tpz-competition
version: 1
labels: { gender: [Mixed] }
competitors:
  - { key: reg-2, name: "Li Na", gender: Male }
events:
  - { key: ev2, name: "Second", ring: ring-1, ruleset: { id: uswu-ten-point, version: 2 } }
entries:
  - { key: a, event: ev, competitor: reg-1, declared: { sections: ["312A+324B", "", "", ""] } }
  - { key: b, event: ev, competitor: reg-2, declared: { sections: ["999Z", "", "", ""] } }
  - { key: c, event: ev2, competitor: reg-1 }
`)
	var ps Problems
	if err := s.Read(ctx, func(tx *sql.Tx) error {
		_, ps = Check(src, &StoreContext{Q: tx, Rulesets: m.Rulesets()})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[0].Key != "b" || !strings.Contains(ps[0].Message, "999Z") {
		t.Errorf("problems %v", ps)
	}
	// Without the competition the same file has unresolved references.
	_, ps = Check(src, standalone(t))
	var paths []string
	for _, p := range ps {
		paths = append(paths, p.Path)
	}
	if fmt.Sprint(paths) != "[competitors[0].gender entries[0].competitor entries[0].event entries[1].event entries[2].competitor events[0].ring]" {
		t.Errorf("standalone problems %v", ps)
	}
}
