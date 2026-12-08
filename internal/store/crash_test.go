package store

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestSurvivesAbruptTermination (17.1, 17.4) runs a child process that
// appends entries as fast as it can and prints each sequence number once the
// store has acknowledged it, kills the child at a random moment, and checks
// that every acknowledged entry is in the store, the database is intact and
// the state still follows from the log.
func TestSurvivesAbruptTermination(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	rounds := 3
	for round := 0; round < rounds; round++ {
		dir := t.TempDir()
		cmd := exec.Command(exe, "-test.run=TestCrashWriter", "-test.v")
		cmd.Env = append(os.Environ(), "TPZ_CRASH_WRITER="+dir)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		acked := int64(0)
		sc := bufio.NewScanner(out)
		deadline := time.After(time.Duration(200+rand.Intn(600)) * time.Millisecond)
		lines := make(chan string, 64)
		go func() {
			for sc.Scan() {
				lines <- sc.Text()
			}
			close(lines)
		}()
	read:
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					break read
				}
				if n, err := strconv.ParseInt(strings.TrimPrefix(line, "acked "), 10, 64); err == nil && strings.HasPrefix(line, "acked ") {
					acked = n
				}
			case <-deadline:
				break read
			}
		}
		if err := cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		cmd.Wait()
		for range lines { // drain
		}

		ctx := context.Background()
		s, err := Open(dir, notes{}, nil)
		if err != nil {
			t.Fatalf("round %d: Open after kill: %v", round, err)
		}
		last, err := s.LastSeq(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if last < acked {
			t.Errorf("round %d: %d entries acknowledged, %d in the store", round, acked, last)
		}
		var check string
		if err := s.db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
			t.Errorf("round %d: integrity %q %v", round, check, err)
		}
		if err := s.Verify(ctx); err != nil {
			t.Errorf("round %d: %v", round, err)
		}
		// And it keeps working.
		if e, err := s.Append(ctx, set("after-crash", "resumed", "n0")); err != nil || e.Seq != last+1 {
			t.Errorf("round %d: append after crash: %+v %v", round, e, err)
		}
		s.Close()
		t.Logf("round %d: %d acknowledged, %d stored", round, acked, last)
	}
}

// TestCrashWriter is the child of TestSurvivesAbruptTermination. It does
// nothing unless TPZ_CRASH_WRITER names a location.
func TestCrashWriter(t *testing.T) {
	dir := os.Getenv("TPZ_CRASH_WRITER")
	if dir == "" {
		t.Skip("not the crash writer")
	}
	s, err := Open(dir, notes{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	w := bufio.NewWriter(os.Stdout)
	for i := 0; ; i++ {
		body, _ := json.Marshal(notePayload{ID: fmt.Sprintf("n%d", i%7), Text: strings.Repeat("x", i%50)})
		e, err := s.Append(ctx, Command{ID: fmt.Sprintf("c%d", i), Actor: Actor{Kind: ActorSeat, ID: "j1"}, Device: "d", Kind: "note.set", Target: "n", Payload: body})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(w, "acked %d\n", e.Seq)
		w.Flush()
	}
}
