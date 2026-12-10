package convert

import (
	"bytes"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tpz/internal/compfile"
)

// The maintained converters against v1's sample inputs (task 37): each
// output must pass the standalone check (2.14), the one gate a converter
// has to clear.
//
// The inputs in testdata are hosts' files as they arrived (their columns,
// running order, padding, capitalisation and typing mistakes) with every
// competitor, school and age replaced by an invented one. Keep it so: no
// real person's details belong in the repository.

func check(t *testing.T, b *Builder, allowed ...string) *compfile.File {
	t.Helper()
	var buf bytes.Buffer
	if err := b.Write(&buf); err != nil {
		t.Fatal(err)
	}
	ctx, err := compfile.NewStandalone()
	if err != nil {
		t.Fatal(err)
	}
	f, problems := compfile.Check(buf.Bytes(), ctx)
	// A host's own mistakes come out of the check as problems naming the
	// record (2.5), never as corrupt data; a test may expect those.
	for _, p := range problems {
		ok := false
		for _, a := range allowed {
			if strings.Contains(p.Error(), a) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("check: %s", p.Error())
		}
	}
	if len(problems) != len(allowed) {
		t.Errorf("%d problems, expected %d", len(problems), len(allowed))
	}
	if f == nil && len(allowed) == 0 {
		t.Fatalf("file did not check:\n%s", buf.String())
	}
	return f
}

func TestPWC(t *testing.T) {
	for _, name := range []string{"registration-ring1.csv", "registration-blue.csv"} {
		path := filepath.Join("testdata", name)
		src, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		b := NewBuilder("test")
		err = PWC(b, RingKeyFromFile(path), "Ring", src, path)
		src.Close()
		if err != nil {
			t.Fatal(err)
		}
		f := check(t, b)
		if len(f.Rings) != 1 || len(f.Events) < 10 || len(f.Entries) < 100 || len(f.Competitors) < 50 {
			t.Errorf("%s: %d rings %d events %d entries %d competitors", name, len(f.Rings), len(f.Events), len(f.Entries), len(f.Competitors))
		}
		if len(b.Problems) > 0 {
			t.Logf("%s: %d notes, e.g. %s", name, len(b.Problems), b.Problems[0])
		}
	}
	// The details of one file: events in row order with style and labels,
	// placeholders skipped, keys by name and team.
	path := filepath.Join("testdata", "registration-ring1.csv")
	src, _ := os.Open(path)
	b := NewBuilder("test")
	PWC(b, "ring-1", "Ring 1", src, path)
	src.Close()
	f := check(t, b)
	first := f.Events[0]
	if first.Name != "Advanced Self-Made Nanquan (Southern fist) Male" || first.Style != "nanquan" || first.Labels["experience"] != "Advanced" || first.Labels["gender"] != "Male" || first.Ruleset != USWU {
		t.Errorf("first event %+v", first)
	}
	if f.Entries[0].Competitor != "vincent-ferrer" || f.Competitors[0].Name != "Vincent Ferrer" {
		t.Errorf("first entry %+v %+v", f.Entries[0], f.Competitors[0])
	}
	for _, c := range f.Competitors {
		if strings.HasPrefix(c.Name, "XX") {
			t.Errorf("placeholder kept: %s", c.Name)
		}
	}
	if len(f.Labels["experience"]) == 0 || len(f.Labels["gender"]) != 2 {
		t.Errorf("labels %v", f.Labels)
	}
}

func TestUWG(t *testing.T) {
	// One sheet declares a code that is not in the tables and a connection
	// that is not either: the check names both entries.
	expected := map[string][]string{"ring-sheet-unknown-codes.txt": {`"447C": code is not in the ruleset's difficulty tables`, `"312B+9", a connection`}}
	for _, name := range []string{"test-ring.txt", "test-ring-intl.txt", "ring-sheet-morning.txt", "ring-sheet-unknown-codes.txt"} {
		path := filepath.Join("testdata", name)
		src, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		b := NewBuilder("test")
		err = UWG(b, RingKeyFromFile(path), src, path)
		src.Close()
		if err != nil {
			t.Fatal(err)
		}
		f := check(t, b, expected[name]...)
		if f == nil {
			continue
		}
		if len(f.Rings) != 1 || len(f.Events) == 0 || len(f.Entries) == 0 {
			t.Errorf("%s: %d rings %d events %d entries", name, len(f.Rings), len(f.Events), len(f.Entries))
		}
	}
	// The international test ring: nandu events use IWUF with difficulty,
	// the declared content is in the ruleset's notation, and a "Comp" event
	// uses IWUF without difficulty.
	path := filepath.Join("testdata", "test-ring-intl.txt")
	src, _ := os.Open(path)
	b := NewBuilder("test")
	UWG(b, "intl", src, path)
	src.Close()
	f := check(t, b)
	if f.Rings[0].Name != "Test International Ring" {
		t.Errorf("ring %+v", f.Rings[0])
	}
	ev := f.Events[0]
	if ev.Name != "Adult I Adv NQ Nandu M" || ev.Ruleset != IWUF || ev.Style != "nanquan" || ev.Labels["age-group"] != "Adult I" || ev.Labels["experience"] != "Advanced" || ev.Labels["gender"] != "Male" {
		t.Errorf("event %+v", ev)
	}
	en := f.Entries[0]
	if en.Declared == nil || len(en.Declared.Sections) != 4 {
		t.Fatalf("entry %+v", en)
	}
	if got := en.Declared.Sections; string(got[0]) != "324B+1 323A+312A+3" || string(got[1]) != "415A" || string(got[2]) != "324A+3" || string(got[3]) != "" {
		t.Errorf("sections %q", got)
	}
	// v1's ";;;" is four empty sections.
	if got := NanduSections(";;;"); len(got) != 4 || strings.Join(got, "|") != "|||" {
		t.Errorf("empty sections %q", got)
	}
	// Styles from the words hosts use.
	for name, want := range map[string]string{"Adv CQ Nandu M": "changquan", "Elementary Broadsword": "daoshu", "Self-Made Southern Broadsword (Nandao)": "nandao", "Taiji BH": "taijiquan", "Baji": ""} {
		if got := StyleOf(name); got != want {
			t.Errorf("StyleOf(%q) = %q, want %q", name, got, want)
		}
	}
}

// The command the converters share (Run): the files named become one
// competition file, on standard output or in the -out file, and the exit
// status says which way it went, so that a host's script can act on it.
func TestRun(t *testing.T) {
	uwg := Program{
		Name: "tpz-convert-uwg", Source: "UWG ring text", Usage: "ring1.txt ...",
		File: func(b *Builder, _ int, path string, r io.Reader) error {
			return UWG(b, RingKeyFromFile(path), r, path)
		},
	}
	run := func(p Program, args ...string) (status int, stdout, stderr string) {
		var o, e bytes.Buffer
		status = Run(p, args, &o, &e)
		return status, o.String(), e.String()
	}
	sheet := filepath.Join("testdata", "test-ring.txt")

	// No file named: the usage line, and nothing written.
	if st, out, errs := run(uwg); st != 2 || out != "" || !strings.Contains(errs, "usage: tpz-convert-uwg [-name N] [-out F] ring1.txt ...") {
		t.Errorf("no files: status %d, stdout %q, stderr %q", st, out, errs)
	}
	// A flag the program does not have.
	if st, out, _ := run(uwg, "-rings", "Blue", sheet); st != 2 || out != "" {
		t.Errorf("unknown flag: status %d, stdout %q", st, out)
	}
	// A file that is not there.
	if st, out, errs := run(uwg, filepath.Join("testdata", "no-such-ring.txt")); st != 1 || out != "" || errs == "" {
		t.Errorf("missing file: status %d, stdout %q, stderr %q", st, out, errs)
	}

	// To standard output, with the competition named.
	st, printed, _ := run(uwg, "-name", "Spring Open", sheet)
	if st != 0 || !strings.Contains(printed, "Spring Open") || !strings.Contains(printed, "converted from UWG ring text by tpz-convert-uwg") {
		t.Fatalf("to standard output: status %d:\n%s", st, printed)
	}
	// To a file: the same file, and nothing on standard output.
	path := filepath.Join(t.TempDir(), "roster.yaml")
	if st, out, _ := run(uwg, "-name", "Spring Open", "-out", path, sheet); st != 0 || out != "" {
		t.Errorf("to a file: status %d, stdout %q", st, out)
	}
	if written, err := os.ReadFile(path); err != nil || string(written) != printed {
		t.Errorf("the -out file differs from standard output (%v)", err)
	}

	// A program's own flag, and the place of each file on the command line.
	var rings string
	pwc := Program{
		Name: "tpz-convert-pwc", Source: "PWC registration CSV", Usage: "[-rings A,B] ring1.csv ...",
		Flags: func(fs *flag.FlagSet) { fs.StringVar(&rings, "rings", "", "") },
		File: func(b *Builder, i int, path string, r io.Reader) error {
			return PWC(b, RingKeyFromFile(path), strings.Split(rings, ",")[i], r, path)
		},
	}
	st, printed, _ = run(pwc, "-rings", "Blue Ring,Green Ring", filepath.Join("testdata", "registration-blue.csv"), filepath.Join("testdata", "registration-ring1.csv"))
	if st != 0 || !strings.Contains(printed, "Blue Ring") || !strings.Contains(printed, "Green Ring") {
		t.Errorf("two rings by name: status %d", st)
	}
}
