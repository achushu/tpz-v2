package update_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"tpz/internal/update"
	"tpz/internal/update/updatetest"
)

var (
	t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	t1 = time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
)

// installation writes a version-one installation: the program, a guide, a
// file the next version drops, and things an update must leave alone — a
// competition, a toolchain listed without checksums, the operator's notes.
func installation(t *testing.T) (dir string, files map[string][]byte) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "install")
	files = map[string][]byte{
		updatetest.Program:     []byte("program one"),
		"docs/guide.md":        []byte("guide one"),
		"docs/dropped.md":      []byte("dropped by version two"),
		"docs/edited.md":       []byte("as shipped"),
		"src/cmd/tpz/main.go":  []byte("package main // one"),
		"examples/sample.yaml": []byte("sample"),
	}
	m := updatetest.Manifest("v1", t0, files)
	m.Toolchain = true
	m.Files["toolchain/go/bin/go"] = "" // listed, not summed
	updatetest.Dir(t, dir, m, files)
	write(t, dir, "toolchain/go/bin/go", "the toolchain")
	write(t, dir, "competition/competition.sqlite", "the competition")
	write(t, dir, "notes.txt", "the operator's notes")
	// The operator edited a file the next version drops: it is theirs now.
	write(t, dir, "docs/edited.md", "edited at the venue")
	return dir, files
}

func versionTwo() (update.Manifest, map[string][]byte) {
	files := map[string][]byte{
		updatetest.Program:     []byte("program two"),
		"docs/guide.md":        []byte("guide two"),
		"docs/new/added.md":    []byte("added by version two"),
		"src/cmd/tpz/main.go":  []byte("package main // two"),
		"examples/sample.yaml": []byte("sample"),
	}
	return updatetest.Manifest("v2", t1, files), files
}

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return "<" + filepath.Base(rel) + " missing>"
	}
	return string(b)
}

func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == update.StateFolder {
				return filepath.SkipDir
			}
			return nil
		}
		b, _ := os.ReadFile(p)
		out[rel] = string(b)
		return nil
	})
	return out
}

// TestApplyAndRollback (1.8, 1.10): a package from a zip and from a folder
// changes exactly the files it lists, removes only what the installed
// version shipped unchanged, leaves the competition, the toolchain and the
// operator's files alone, and Rollback puts back every byte.
func TestApplyAndRollback(t *testing.T) {
	for _, form := range []string{"zip", "folder"} {
		t.Run(form, func(t *testing.T) {
			dir, _ := installation(t)
			before := snapshot(t, dir)
			m, files := versionTwo()
			source := filepath.Join(t.TempDir(), "package")
			if form == "zip" {
				source = updatetest.Zip(t, source+".zip", m, files)
			} else {
				updatetest.Dir(t, source, m, files)
			}
			p, err := update.Open(source)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			if (p.Digest != "") != (form == "zip") || p.Version != "v2" {
				t.Errorf("package %+v", p.Manifest)
			}
			pl, err := p.Plan(dir)
			if err != nil {
				t.Fatal(err)
			}
			if pl.From != "v1" || pl.To != "v2" || pl.Older || pl.Same != 1 ||
				strings.Join(pl.Added, " ") != "docs/new/added.md" ||
				strings.Join(pl.Replaced, " ") != "docs/guide.md src/cmd/tpz/main.go "+updatetest.Program ||
				strings.Join(pl.Removed, " ") != "docs/dropped.md" {
				t.Fatalf("plan %+v", pl)
			}
			if got := snapshot(t, dir); len(got) != len(before) {
				t.Fatal("planning changed the installation")
			}
			j, err := p.Apply(dir, update.Options{Protect: []string{filepath.Join(dir, "competition")}})
			if err != nil {
				t.Fatal(err)
			}
			if j.From != "v1" || j.To != "v2" {
				t.Errorf("journal %+v", j)
			}
			after := snapshot(t, dir)
			for rel, want := range map[string]string{
				updatetest.Program: "program two", "docs/guide.md": "guide two", "docs/new/added.md": "added by version two",
				"docs/edited.md": "edited at the venue", "toolchain/go/bin/go": "the toolchain",
				"competition/competition.sqlite": "the competition", "notes.txt": "the operator's notes",
			} {
				if after[rel] != want {
					t.Errorf("%s after the update: %q", rel, after[rel])
				}
			}
			if _, there := after["docs/dropped.md"]; there {
				t.Error("a file the new version dropped is still there")
			}
			if now, err := update.Installed(dir); err != nil || now.Version != "v2" {
				t.Errorf("installed manifest after the update: %+v %v", now, err)
			}
			if prev, err := update.Previous(dir); err != nil || prev == nil || prev.To != "v2" {
				t.Errorf("previous %+v %v", prev, err)
			}
			// The same package again changes nothing.
			if pl, _ := p.Plan(dir); pl.Changes() {
				t.Errorf("a second plan still changes: %+v", pl)
			}

			back, err := update.Rollback(dir)
			if err != nil || back.From != "v1" {
				t.Fatalf("rollback %+v %v", back, err)
			}
			restored := snapshot(t, dir)
			if len(restored) != len(before) {
				t.Errorf("%d files after the rollback, %d before the update", len(restored), len(before))
			}
			for rel, want := range before {
				if restored[rel] != want {
					t.Errorf("%s after the rollback: %q, want %q", rel, restored[rel], want)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "docs", "new")); err == nil {
				t.Error("the folder of an added file was left behind")
			}
			if _, err := update.Rollback(dir); err != update.ErrNoPrevious {
				t.Errorf("a second rollback: %v", err)
			}
		})
	}
}

// TestOpenRefuses (1.8): a package is checked in full before anything else
// happens, and each refusal says what is wrong.
func TestOpenRefuses(t *testing.T) {
	cases := []struct {
		name string
		make func(m *update.Manifest, files map[string][]byte)
		want string
	}{
		{"changed file", func(m *update.Manifest, files map[string][]byte) { files["docs/guide.md"] = []byte("tampered") }, "does not match its checksum"},
		{"missing file", func(m *update.Manifest, files map[string][]byte) { delete(files, "docs/guide.md") }, "missing from the package"},
		{"another product", func(m *update.Manifest, files map[string][]byte) { m.Name = "Something Else" }, "not a Ten Point Zero package"},
		{"another machine", func(m *update.Manifest, files map[string][]byte) { m.Arch = "s390x" }, "this machine is " + runtime.GOOS},
		{"full package", func(m *update.Manifest, files map[string][]byte) { m.Toolchain = true }, "full install package"},
		{"no program", func(m *update.Manifest, files map[string][]byte) { delete(m.Files, updatetest.Program) }, "holds no " + updatetest.Program},
		{"no checksum", func(m *update.Manifest, files map[string][]byte) { m.Files["docs/guide.md"] = "" }, "without a checksum"},
		{"path above", func(m *update.Manifest, files map[string][]byte) {
			m.Files["../outside.txt"] = m.Files["docs/guide.md"]
		}, "not a path inside the package"},
		{"absolute path", func(m *update.Manifest, files map[string][]byte) { m.Files["/etc/passwd"] = m.Files["docs/guide.md"] }, "not a path inside the package"},
		{"backslash path", func(m *update.Manifest, files map[string][]byte) { m.Files[`docs\..\..\x`] = m.Files["docs/guide.md"] }, "not a path inside the package"},
		{"drive path", func(m *update.Manifest, files map[string][]byte) { m.Files["C:/x"] = m.Files["docs/guide.md"] }, "not a path inside the package"},
		{"state folder", func(m *update.Manifest, files map[string][]byte) {
			files[".update/status.json"] = []byte("{}")
			*m = withFile(*m, ".update/status.json", files[".update/status.json"])
		}, "may not carry"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, files := versionTwo()
			c.make(&m, files)
			for _, form := range []string{"zip", "folder"} {
				source := filepath.Join(t.TempDir(), "package")
				if form == "zip" {
					source = updatetest.Zip(t, source+".zip", m, files)
				} else {
					updatetest.Dir(t, source, m, files)
				}
				p, err := update.Open(source)
				if err == nil {
					p.Close()
					t.Fatalf("%s: opened", form)
				}
				if !strings.Contains(err.Error(), c.want) {
					t.Errorf("%s: %v, want %q", form, err, c.want)
				}
			}
		})
	}
	// Not a package at all.
	junk := filepath.Join(t.TempDir(), "junk.zip")
	os.WriteFile(junk, []byte("not a zip"), 0o644)
	if _, err := update.Open(junk); err == nil || !strings.Contains(err.Error(), "not a zip file") {
		t.Errorf("junk: %v", err)
	}
	empty := updatetest.Zip(t, filepath.Join(t.TempDir(), "empty.zip"), update.Manifest{}, nil)
	if _, err := update.Open(empty); err == nil {
		t.Error("a zip with an empty manifest opened")
	}
}

func withFile(m update.Manifest, rel string, content []byte) update.Manifest {
	one := updatetest.Manifest(m.Version, m.Built, map[string][]byte{rel: content})
	m.Files[rel] = one.Files[rel]
	return m
}

// TestApplyRefusesAndUndoes (1.8, 1.10): a folder that is not an
// installation and a package that would write into the competition are
// refused untouched, and an update that fails while exchanging files leaves
// the installation as it was.
func TestApplyRefusesAndUndoes(t *testing.T) {
	m, files := versionTwo()
	open := func(t *testing.T, m update.Manifest, files map[string][]byte) *update.Package {
		t.Helper()
		p, err := update.Open(updatetest.Zip(t, filepath.Join(t.TempDir(), "p.zip"), m, files))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { p.Close() })
		return p
	}

	// Not an installation: no manifest, or no program.
	bare := t.TempDir()
	write(t, bare, updatetest.Program, "a program built from source")
	if _, err := open(t, m, files).Apply(bare, update.Options{}); err == nil || !strings.Contains(err.Error(), "not a Ten Point Zero installation") {
		t.Errorf("a folder without a manifest: %v", err)
	}
	if update.InstallOf(filepath.Join(bare, updatetest.Program)) != "" {
		t.Error("a bare program counts as an installation")
	}

	// Into the competition.
	dir, _ := installation(t)
	if update.InstallOf(filepath.Join(dir, updatetest.Program)) != dir {
		t.Error("the installation is not recognised from its program")
	}
	before := snapshot(t, dir)
	files2 := map[string][]byte{}
	for k, v := range files {
		files2[k] = v
	}
	files2["competition/competition.sqlite"] = []byte("overwritten")
	m2 := updatetest.Manifest("v2", t1, files2)
	if _, err := open(t, m2, files2).Apply(dir, update.Options{Protect: []string{filepath.Join(dir, "competition")}}); err == nil || !strings.Contains(err.Error(), "holds a competition") {
		t.Errorf("a package writing into the competition: %v", err)
	}
	same(t, before, snapshot(t, dir))

	// A failure part-way: a file stands where the folder of a new file must
	// go. Where the platform reports the new file as merely absent, only the
	// exchange discovers it, after other files have moved, and undoes them;
	// elsewhere the plan fails first. Either way nothing may have changed.
	write(t, dir, "docs/new", "a file in the way")
	before = snapshot(t, dir)
	if _, err := open(t, m, files).Apply(dir, update.Options{}); err == nil {
		t.Fatal("applied with a file in the way of a folder")
	} else if runtime.GOOS == "windows" && !strings.Contains(err.Error(), "as it was") {
		t.Errorf("the failed exchange: %v", err)
	}
	same(t, before, snapshot(t, dir))
	if prev, _ := update.Previous(dir); prev != nil {
		t.Errorf("a failed update left a previous version: %+v", prev)
	}
	if now, _ := update.Installed(dir); now == nil || now.Version != "v1" {
		t.Errorf("the manifest after a failed update: %+v", now)
	}

	// An older package is marked, not refused.
	older := updatetest.Manifest("v0", t0.Add(-24*time.Hour), files)
	if pl, err := open(t, older, files).Plan(dir2(t)); err != nil || !pl.Older {
		t.Errorf("an older package: %+v %v", pl, err)
	}
}

func dir2(t *testing.T) string {
	dir, _ := installation(t)
	return dir
}

func same(t *testing.T, want, got map[string]string) {
	t.Helper()
	if len(want) != len(got) {
		t.Errorf("%d files, want %d", len(got), len(want))
	}
	for rel, w := range want {
		if got[rel] != w {
			t.Errorf("%s: %q, want %q", rel, got[rel], w)
		}
	}
}

// TestSecondUpdateAndStatus: a second update replaces the kept version, so
// that Rollback goes back one step, and the outcome is kept for the page.
func TestSecondUpdateAndStatus(t *testing.T) {
	dir, _ := installation(t)
	m, files := versionTwo()
	apply := func(m update.Manifest, files map[string][]byte) {
		t.Helper()
		p, err := update.Open(updatetest.Zip(t, filepath.Join(t.TempDir(), "p.zip"), m, files))
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		if _, err := p.Apply(dir, update.Options{}); err != nil {
			t.Fatal(err)
		}
	}
	apply(m, files)
	files[updatetest.Program] = []byte("program three")
	apply(updatetest.Manifest("v3", t1.Add(time.Hour), files), files)
	if read(t, dir, updatetest.Program) != "program three" {
		t.Fatal("the third version is not installed")
	}
	if j, err := update.Rollback(dir); err != nil || j.From != "v2" || read(t, dir, updatetest.Program) != "program two" {
		t.Errorf("rollback of the second update: %+v %v, program %q", j, err, read(t, dir, updatetest.Program))
	}

	if s, err := update.ReadStatus(dir); s != nil || err != nil {
		t.Errorf("status before any: %+v %v", s, err)
	}
	want := update.Status{At: t1, From: "v1", To: "v2", Outcome: update.RolledBack, Detail: "it stopped at once", PID: 42}
	if err := update.WriteStatus(dir, want); err != nil {
		t.Fatal(err)
	}
	if s, err := update.ReadStatus(dir); err != nil || s == nil || *s != want {
		t.Errorf("status %+v %v", s, err)
	}
}
