package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"tpz/internal/repo"
)

// counter makes a folder with the build number's file in it.
func counter(t *testing.T, content string) (root, name string) {
	t.Helper()
	root = t.TempDir()
	name = filepath.Join(root, filepath.FromSlash(buildFile))
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, name
}

// TestNextBuild (task 64): every package takes the number after the last, the
// file holds the last one taken, and a file that does not hold a number is
// refused and left as it is.
func TestNextBuild(t *testing.T) {
	root, name := counter(t, "100\r\n")
	for _, want := range []int{101, 102} {
		if got, err := nextBuild(root); err != nil || got != want {
			t.Fatalf("next build: %d %v, want %d", got, err, want)
		}
	}
	if b, _ := os.ReadFile(name); string(b) != "102\n" {
		t.Errorf("the file holds %q", b)
	}

	for _, content := range []string{"", "b101", "-1", "<<<<<<< HEAD\n103\n=======\n104\n>>>>>>> other\n"} {
		root, name := counter(t, content)
		if n, err := nextBuild(root); err == nil || !strings.Contains(err.Error(), "higher") {
			t.Errorf("%q gave %d, %v", content, n, err)
		}
		if b, _ := os.ReadFile(name); string(b) != content {
			t.Errorf("%q was rewritten as %q", content, b)
		}
	}
	if _, err := nextBuild(t.TempDir()); err == nil {
		t.Error("a missing file gave a number")
	}
}

// TestBuildNumberInTheRepository: the committed file holds a number.
func TestBuildNumberInTheRepository(t *testing.T) {
	root, err := repo.Root()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(buildFile)))
	if err != nil {
		t.Fatal(err)
	}
	copied, _ := counter(t, string(b))
	if n, err := nextBuild(copied); err != nil || n <= 100 {
		t.Errorf("the next package would be build %d: %v", n, err)
	}
}

// TestOlderFullPackageIsKept: an output folder with a toolchain in it is one
// of the full packages built before task 55, and is not emptied.
func TestOlderFullPackageIsKept(t *testing.T) {
	out := t.TempDir()
	kept := filepath.Join(out, "toolchain", "go")
	if err := os.MkdirAll(kept, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := build(options{root: t.TempDir(), out: out, version: "v1"}); err == nil || !strings.Contains(err.Error(), "older full install package") {
		t.Errorf("building over an older full package: %v", err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Error("the older package was emptied")
	}
}

// TestCheckout: the manifest's commit, and whether the tree held more than
// it. The build number's own file does not count, and a folder that is not
// the top of a checkout has no commit.
func TestCheckout(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root, name := counter(t, "100\n")
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if commit, modified := checkout(root); commit != "" || modified {
		t.Errorf("no checkout: %q %v", commit, modified)
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "first")
	head := git("rev-parse", "HEAD")
	if _, err := nextBuild(root); err != nil {
		t.Fatal(err)
	}
	if commit, modified := checkout(root); commit != head || modified {
		t.Errorf("only %s changed: %q %v, want %q false", name, commit, modified, head)
	}
	if err := os.WriteFile(filepath.Join(root, "new.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if commit, modified := checkout(root); commit != head || !modified {
		t.Errorf("a file not added: %q %v, want %q true", commit, modified, head)
	}
	if commit, _ := checkout(filepath.Join(root, "tools")); commit != "" {
		t.Errorf("a folder inside a checkout has the commit %q", commit)
	}
}
