package main

import (
	"archive/zip"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"tpz/internal/repo"
	"tpz/internal/store"
	"tpz/internal/update"
)

// zipNames lists the files in the zip called name.
func zipNames(t *testing.T, name string) []string {
	t.Helper()
	zr, err := zip.OpenReader(name)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	return names
}

// TestPackageRunsWithNothingElse (tasks 53, 55 and 74; 1.1, 1.4, 1.5, C1): the
// package holds the program with the applications and rulesets embedded, the
// documentation, the source as one archive and the scripts, and nothing to
// build with;
// the program runs from the package folder with no network and no other
// installation.
func TestPackageRunsWithNothingElse(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	root, err := repo.Root()
	if err != nil {
		t.Fatal(err)
	}
	// The source inside a package is not a checkout: its examples lie beside
	// src, not in it, and there is nothing to package from.
	if _, err := os.Stat(filepath.Join(root, "examples")); err != nil {
		t.Skip("not a checkout: no examples beside go.mod")
	}
	out := filepath.Join(t.TempDir(), "pkg")
	counted, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(buildFile)))
	if err != nil {
		t.Fatal(err)
	}
	m, err := build(options{root: root, out: out, version: "v2.0.2-test", zip: true, log: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	// A package given its version takes no build number (task 64).
	if b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(buildFile))); m.Build != 0 || string(b) != string(counted) {
		t.Errorf("a package given its version took build %d; %s went from %q to %q", m.Build, buildFile, counted, b)
	}
	exe := "tpz"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	for _, f := range []string{exe, "README.txt", "LICENSE", "THIRD-PARTY-NOTICES.txt", "src.zip", "manifest.json", "install.ps1", "install.sh", "update.bat", "update.sh",
		"sample.ps1", "sample.sh", "examples/sample-competition.yaml", "examples/basic-competition.yaml", "docs/sample-competition.md",
		"docs/competition-setup.md", "docs/operator-guide.md", "docs/backup-and-swap.md", "docs/relay-host.md",
		"rulesets/uswu-ten-point.yaml"} {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(f))); err != nil {
			t.Errorf("package lacks %s", f)
		}
	}
	// The specification is packaged when the checkout has it: specs/ is kept
	// outside the repository.
	_, haveSpecs := os.Stat(filepath.Join(root, "specs"))
	_, packedSpecs := os.Stat(filepath.Join(out, "docs", "spec", "requirements.md"))
	if (haveSpecs == nil) != (packedSpecs == nil) {
		t.Errorf("specs in the checkout: %v; docs/spec/requirements.md in the package: %v", haveSpecs == nil, packedSpecs == nil)
	}
	// Nothing to build with is in it (task 55): no toolchain, no Node and no
	// script that points a shell at them. The source is in its archive only.
	for _, f := range []string{"toolchain", "tools", "src", "env.ps1", "env.sh"} {
		if _, err := os.Stat(filepath.Join(out, f)); err == nil {
			t.Errorf("package holds %s", f)
		}
	}
	// The source (task 74) is in one folder, src, with its licence, the built
	// client applications, so that it builds as it is, and the generator of
	// the IWUF 2024 definitions; and without the installed web packages.
	source := zipNames(t, filepath.Join(out, "src.zip"))
	for _, f := range []string{"go.mod", "go.sum", "LICENSE", "THIRD-PARTY-NOTICES.txt", "cmd/tpz/main.go",
		"internal/store/store.go", "internal/catalog/definitions/iwuf-2024.yaml",
		"web/build.mjs", "web/guides.mjs", "docs/judge-guide.md", "web/package-lock.json", "web/text/zh.json", "web/dist/index.html",
		"tools/package/BUILD", "tools/notices/main.go", "tools/iwuf-tables/gen_iwuf.py"} {
		if !slices.Contains(source, "src/"+f) {
			t.Errorf("src.zip lacks src/%s", f)
		}
	}
	for _, f := range source {
		if !strings.HasPrefix(f, "src/") || strings.Contains(f, "/node_modules/") || strings.Contains(f, "/test-results/") {
			t.Errorf("src.zip holds %s", f)
			break
		}
	}
	// The manifest names the version and every file with its checksum.
	var got manifest
	b, _ := os.ReadFile(filepath.Join(out, "manifest.json"))
	json.Unmarshal(b, &got)
	if got.Version != "v2.0.2-test" || got.Files[exe] == "" || len(got.Files) != len(m.Files) {
		t.Errorf("manifest %+v", got)
	}
	for f, sum := range got.Files {
		if sum == "" {
			t.Errorf("manifest lists %s without a checksum", f)
		}
	}
	// The same package is the update (tasks 54 and 55; 1.8): its zip opens with
	// every file matching the manifest, which says the store format the
	// program writes, and against the folder it was zipped from it changes
	// nothing. The update scripts have their platforms' line ends.
	p, err := update.Open(out + ".zip")
	if err != nil {
		t.Fatalf("the package's zip is not an update package: %v", err)
	}
	if p.Version != "v2.0.2-test" || p.StoreFormat != store.FormatVersion || len(p.Files) != len(m.Files) {
		t.Errorf("the zip's manifest: version %s, store format %d, %d files", p.Version, p.StoreFormat, len(p.Files))
	}
	if pl, err := p.Plan(out); err != nil || pl.Changes() || pl.Same != len(m.Files) {
		t.Errorf("the zip against its own folder: %+v %v", pl, err)
	}
	p.Close()
	// Everything in the zip is inside one folder, named without the version.
	for _, f := range zipNames(t, out+".zip") {
		if !strings.HasPrefix(f, "tpz-v2/") {
			t.Errorf("the zip holds %s outside the folder tpz-v2", f)
			break
		}
	}
	bat, _ := os.ReadFile(filepath.Join(out, "update.bat"))
	if !strings.Contains(string(bat), `tpz.exe" update "%TARGET%"`) || strings.Count(string(bat), "\n") != strings.Count(string(bat), "\r\n") {
		t.Error("update.bat does not run tpz update, or has bare line feeds")
	}
	if sh, _ := os.ReadFile(filepath.Join(out, "update.sh")); !strings.Contains(string(sh), `exec "$tpz" update "$@"`) || strings.Contains(string(sh), "\r") {
		t.Error("update.sh does not run tpz update, or has carriage returns")
	}
	// The program runs from the package with an empty environment: no PATH,
	// no HOME, no proxy; the rulesets and applications are inside it.
	cmd := exec.Command(filepath.Join(out, exe), "rulesets")
	cmd.Env = []string{"SYSTEMROOT=" + os.Getenv("SYSTEMROOT")}
	o, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(o), "uswu-ten-point") || !strings.Contains(string(o), "iwuf-2024") {
		t.Fatalf("tpz rulesets from the package: %v\n%s", err, o)
	}
	cmd = exec.Command(filepath.Join(out, exe), "validate", filepath.Join(out, "rulesets", "uswu-ten-point.yaml"))
	cmd.Env = []string{"SYSTEMROOT=" + os.Getenv("SYSTEMROOT")}
	if o, err := cmd.CombinedOutput(); err != nil || !strings.HasPrefix(string(o), "ok") {
		t.Errorf("validate from the package: %v\n%s", err, o)
	}
	// The sample competition (docs/sample-competition.md): the packaged file
	// checks clean, and the packaged script loads it into its own location
	// beside the program, twice without changing anything the second time.
	cmd = exec.Command(filepath.Join(out, exe), "check", filepath.Join(out, "examples", "sample-competition.yaml"))
	cmd.Env = []string{"SYSTEMROOT=" + os.Getenv("SYSTEMROOT")}
	if o, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(o), "2 rings, 24 competitors, 9 events, 45 entries") {
		t.Fatalf("check of the sample from the package: %v\n%s", err, o)
	}
	script := func() *exec.Cmd {
		if runtime.GOOS == "windows" {
			return exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(out, "sample.ps1"), "prepare")
		}
		return exec.Command("sh", filepath.Join(out, "sample.sh"), "prepare")
	}
	first, err := script().CombinedOutput()
	if err != nil || !strings.Contains(string(first), "created") || !strings.Contains(string(first), "The sample competition is in") {
		t.Fatalf("sample script: %v\n%s", err, first)
	}
	second, err := script().CombinedOutput()
	if err != nil || !strings.Contains(string(second), "0 created, 0 changed") {
		t.Fatalf("sample script, second run: %v\n%s", err, second)
	}
	loc := filepath.Join(out, "sample-competition")
	cmd = exec.Command(filepath.Join(out, exe), "verify", loc)
	cmd.Env = []string{"SYSTEMROOT=" + os.Getenv("SYSTEMROOT")}
	if o, err := cmd.CombinedOutput(); err != nil || !strings.HasPrefix(string(o), "ok") {
		t.Errorf("verify of the sample location: %v\n%s", err, o)
	}
	// Serving the sample from the package answers with the embedded
	// applications and the competition.
	srv := exec.Command(filepath.Join(out, exe), "serve", "-location", loc, "-listen", "127.0.0.1:18777", "-feed-listen", "off", "-no-qr", "-no-open")
	srv.Env = []string{"SYSTEMROOT=" + os.Getenv("SYSTEMROOT")}
	stdout, _ := srv.StdoutPipe()
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { srv.Process.Kill(); srv.Wait() }()
	buf := make([]byte, 4096)
	n, _ := stdout.Read(buf)
	if !strings.Contains(string(buf[:n]), "clients open: http://127.0.0.1:18777") || !strings.Contains(string(buf[:n]), "Sample Wushu Open") {
		t.Errorf("start-up line: %s", buf[:n])
	}
	resp, err := httpGet("http://127.0.0.1:18777/admin")
	if err != nil || !strings.Contains(resp, "<title>") || !strings.Contains(resp, "v2.0.2-test") {
		t.Errorf("organizer page from the package: %v %.200s", err, resp)
	}
	// Results are public in the sample: every event is listed, none judged yet.
	results, err := httpGet("http://127.0.0.1:18777/api/results")
	if err != nil || !strings.Contains(results, "Advanced Changquan Male") || !strings.Contains(results, "Beginner Nanquan") || !strings.Contains(results, `"all_around"`) {
		t.Errorf("public results of the sample: %v %.300s", err, results)
	}
}
