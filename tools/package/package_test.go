package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestPackageRunsWithNothingElse (task 53; 1.1, 1.4, 1.5, C1): the package
// holds the program with the applications and rulesets embedded, the
// documentation, the source and the scripts, and the program runs from the
// package folder with no network and no other installation. The toolchain
// and Node trees are left out here for speed; their copying is the same
// copyTree the rest uses.
func TestPackageRunsWithNothingElse(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	root, err := repoRoot()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "pkg")
	m, err := build(options{root: root, out: out, version: "v2.0.0-test", skipToolchain: true, skipNode: true, log: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	exe := "tpz"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	for _, f := range []string{exe, "README.txt", "LICENSE", "THIRD-PARTY-NOTICES.txt", "src/LICENSE", "src/tools/notices/main.go", "manifest.json", "env.ps1", "env.sh", "install.ps1", "install.sh",
		"sample.ps1", "sample.sh", "examples/sample-competition.yaml", "docs/sample-competition.md",
		"docs/competition-setup.md", "docs/operator-guide.md", "docs/backup-and-swap.md", "docs/relay-host.md",
		"rulesets/uswu-ten-point.yaml", "src/go.mod", "src/cmd/tpz/main.go", "src/web/build.mjs", "src/web/text/zh.json"} {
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
	if _, err := os.Stat(filepath.Join(out, "src", "web", "node_modules")); err == nil {
		t.Error("node_modules copied although Node was skipped")
	}
	// The manifest names the binary with a checksum and the version.
	var got manifest
	b, _ := os.ReadFile(filepath.Join(out, "manifest.json"))
	json.Unmarshal(b, &got)
	if got.Version != "v2.0.0-test" || got.Files[exe] == "" || got.Toolchain || got.Node || len(got.Files) != len(m.Files) {
		t.Errorf("manifest %+v", got)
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
	resp, err := httpGet("http://127.0.0.1:18777/organizer")
	if err != nil || !strings.Contains(resp, "<title>") || !strings.Contains(resp, "v2.0.0-test") {
		t.Errorf("organizer page from the package: %v %.200s", err, resp)
	}
	// Results are public in the sample: every event is listed, none judged yet.
	results, err := httpGet("http://127.0.0.1:18777/api/results")
	if err != nil || !strings.Contains(results, "Advanced Changquan Male") || !strings.Contains(results, "Beginner Nanquan") || !strings.Contains(results, `"all_around"`) {
		t.Errorf("public results of the sample: %v %.300s", err, results)
	}
}
