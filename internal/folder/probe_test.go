package folder

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// A folder is written to, a missing one is made, and what cannot hold a
// folder is said (19.11). No probe file is left.
func TestCheckWritesToTheFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "backups")
	for _, p := range []*Probe{nil, NewProbe()} {
		if err := p.Check(dir); err != nil {
			t.Errorf("a folder that can be made: %v", err)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("left in the folder: %v", left)
		}
		file := filepath.Join(t.TempDir(), "file")
		os.WriteFile(file, []byte("x"), 0o644)
		if err := p.Check(filepath.Join(file, "sub")); err == nil {
			t.Error("a folder inside a file was found writable")
		}
	}
}

// The readiness check is asked every few seconds by every page that shows it
// (19.11): a folder found writable is not written to again for a while, and
// one found not to be is asked each time, so that a drive put back is seen at
// once.
func TestAnAnswerIsKeptForAWhile(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	writes, fail := 0, error(nil)
	p := &Probe{Fresh: 30 * time.Second, now: func() time.Time { return now }, write: func(string) error { writes++; return fail }}
	for range 5 {
		if err := p.Check("d"); err != nil {
			t.Fatal(err)
		}
		now = now.Add(5 * time.Second)
	}
	if writes != 1 {
		t.Errorf("%d writes in 25 seconds", writes)
	}
	// Another folder is another question.
	if p.Check("e"); writes != 2 {
		t.Errorf("%d writes after another folder was asked", writes)
	}
	now = now.Add(10 * time.Second)
	fail = errors.New("the drive is gone")
	for range 3 {
		if err := p.Check("d"); err == nil || err.Error() != "the drive is gone" {
			t.Fatalf("a drive that is gone: %v", err)
		}
	}
	if writes != 5 {
		t.Errorf("%d writes: a folder that failed is asked each time", writes)
	}
	fail = nil
	if err := p.Check("d"); err != nil {
		t.Errorf("the drive put back: %v", err)
	}
}

// A drive that does not answer holds one goroutine and no caller: each is
// told so within the patience, however many ask, and the answer is taken
// when it comes.
func TestAFolderThatDoesNotAnswer(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	writes := 0
	p := &Probe{Fresh: 30 * time.Second, Patience: 50 * time.Millisecond, write: func(string) error {
		mu.Lock()
		writes++
		mu.Unlock()
		<-release
		return nil
	}}
	for range 3 {
		began := time.Now()
		err := p.Check("d")
		if err == nil || !strings.Contains(err.Error(), "not answered") {
			t.Fatalf("a folder that does not answer: %v", err)
		}
		if took := time.Since(began); took > 5*time.Second {
			t.Fatalf("answered after %v", took)
		}
	}
	mu.Lock()
	if writes != 1 {
		t.Errorf("%d writes are waiting for the folder", writes)
	}
	mu.Unlock()
	close(release)
	deadline := time.Now().Add(10 * time.Second)
	for p.Check("d") != nil {
		if time.Now().After(deadline) {
			t.Fatal("the folder answered and is still not writable")
		}
		time.Sleep(time.Millisecond)
	}
}
