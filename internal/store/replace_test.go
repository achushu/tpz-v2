package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestReplaceSwapsAnEmptyStoreForARestoredOne (17.6): an open, empty store
// takes a competition log file in place — the log is the file's entry for
// entry, the devices folder is staged for the monitor — and refuses once
// it holds an entry of its own.
func TestReplaceSwapsAnEmptyStoreForARestoredOne(t *testing.T) {
	ctx := context.Background()
	src := open(t, t.TempDir(), &fakeClock{run: "run-a"})
	want := populate(t, src)
	archive := filepath.Join(t.TempDir(), "backup.zip")
	must(src.ExportFile(ctx, archive, ExportInfo{Competition: "Lakeside Open"}))

	dst := open(t, t.TempDir(), &fakeClock{run: "run-b"})
	m, staging, err := dst.Replace(ctx, archive)
	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if m.LastSeq != 4 || m.Competition != "Lakeside Open" {
		t.Errorf("manifest %+v", m)
	}
	got := must(dst.Entries(ctx, 0, 0))
	if len(got) != len(want) {
		t.Fatalf("%d entries, want %d", len(got), len(want))
	}
	for i := range got {
		if got[i].Seq != want[i].Seq || got[i].Stamp.Run != want[i].Stamp.Run || string(got[i].Payload) != string(want[i].Payload) || got[i].Actor != want[i].Actor {
			t.Errorf("entry %d: %+v != %+v", i, got[i], want[i])
		}
	}
	if err := dst.Verify(ctx); err != nil {
		t.Error(err)
	}
	// The store keeps working: a new entry follows the restored ones.
	e := must(dst.Append(ctx, set("c9", "after", "n9")))
	if e.Seq != 5 {
		t.Errorf("seq after restore %d", e.Seq)
	}
	// The devices folder came along, staged for the monitor.
	if b, err := os.ReadFile(filepath.Join(staging, DevicesFolder, "health.txt")); err != nil || string(b) != "dev-7 fine" {
		t.Errorf("staged devices folder: %q %v", b, err)
	}
	os.RemoveAll(staging)
	if _, err := os.Stat(filepath.Join(dst.Location(), ".replaced")); err == nil {
		t.Error("the replaced database was kept")
	}
	// Once the store holds an entry, Replace refuses.
	if _, _, err := dst.Replace(ctx, archive); err == nil {
		t.Error("Replace into a store with entries")
	}
	// A damaged file leaves the empty store untouched and usable.
	empty := open(t, t.TempDir(), &fakeClock{run: "run-c"})
	bad := filepath.Join(t.TempDir(), "bad.zip")
	os.WriteFile(bad, []byte("not a zip"), 0o644)
	if _, _, err := empty.Replace(ctx, bad); err == nil {
		t.Error("Replace from a damaged file")
	}
	if _, err := empty.Append(ctx, set("c1", "x", "n1")); err != nil {
		t.Errorf("store unusable after a refused replace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(empty.Location(), ".restore")); err == nil {
		t.Error("staging folder left after a refused replace")
	}
}

// meanwhile is the notes model with something happening while a restore
// checks the file: during runs once, at the first entry it replays. After
// that the model's aside tables are the ones given, when they are.
type meanwhile struct {
	notes
	during func()
	then   []AsideTable

	begun atomic.Bool
}

func (m *meanwhile) AsideSchema() []AsideTable {
	if m.begun.Load() {
		return m.then
	}
	return nil
}

func (m *meanwhile) Apply(tx *sql.Tx, e Entry) error {
	if m.during != nil && m.begun.CompareAndSwap(false, true) {
		m.during()
	}
	return m.notes.Apply(tx, e)
}

// backupOf writes a competition log file of a populated store.
func backupOf(t *testing.T) (archive string, entries []Entry) {
	t.Helper()
	src := open(t, t.TempDir(), &fakeClock{run: "run-a"})
	entries = populate(t, src)
	archive = filepath.Join(t.TempDir(), "backup.zip")
	must(src.ExportFile(context.Background(), archive, ExportInfo{Competition: "Lakeside Open"}))
	return archive, entries
}

// stillWorks checks that a store whose restore was refused or failed holds
// what it held, takes a command, and is left with nothing of the restore.
func stillWorks(t *testing.T, s *Store, held int) {
	t.Helper()
	ctx := context.Background()
	if got, err := s.Entries(ctx, 0, 0); err != nil || len(got) != held {
		t.Errorf("%d entries, want %d (%v)", len(got), held, err)
	}
	if _, err := s.Append(ctx, set("c9", "after", "n9")); err != nil {
		t.Errorf("the store takes no command: %v", err)
	}
	if err := s.Verify(ctx); err != nil {
		t.Error(err)
	}
	for _, name := range []string{".restore", ".replaced"} {
		if _, err := os.Stat(filepath.Join(s.Location(), name)); err == nil {
			t.Errorf("%s was left behind", name)
		}
	}
}

// TestReplaceWaitsForAReadInProgress (17.6): a read that begins while the
// file is checked, a display's view say, holds the database open, and on
// Windows an open file cannot be exchanged. The restore waits for it.
func TestReplaceWaitsForAReadInProgress(t *testing.T) {
	ctx := context.Background()
	archive, want := backupOf(t)
	m := &meanwhile{}
	s := must(Open(t.TempDir(), m, nil))
	defer s.Close()
	release, read := make(chan struct{}), make(chan error, 1)
	m.during = func() {
		reading := make(chan struct{})
		go func() {
			read <- s.Read(ctx, func(tx *sql.Tx) error {
				var n int
				if err := tx.QueryRow("SELECT count(*) FROM log").Scan(&n); err != nil {
					return err
				}
				close(reading)
				<-release
				return tx.QueryRow("SELECT count(*) FROM log").Scan(&n)
			})
		}()
		<-reading
	}
	replaced := make(chan error, 1)
	go func() {
		_, staging, err := s.Replace(ctx, archive)
		if staging != "" {
			os.RemoveAll(staging)
		}
		replaced <- err
	}()
	select {
	case err := <-replaced:
		t.Errorf("the restore did not wait for the read: %v", err)
		replaced <- err
	case <-time.After(1500 * time.Millisecond): // longer than a refused move is tried again
	}
	close(release)
	if err := <-read; err != nil {
		t.Errorf("the read in progress: %v", err)
	}
	if err := <-replaced; err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if got := must(s.Entries(ctx, 0, 0)); len(got) != len(want) {
		t.Errorf("%d entries, want %d", len(got), len(want))
	}
	if err := s.Verify(ctx); err != nil {
		t.Error(err)
	}
}

// TestReplaceKeepsACommandAcceptedMeanwhile (17.1, 2.12): checking a large
// file takes seconds, and a command accepted in them has been acknowledged.
// The location is not empty any more, and the restore is refused.
func TestReplaceKeepsACommandAcceptedMeanwhile(t *testing.T) {
	ctx := context.Background()
	archive, _ := backupOf(t)
	m := &meanwhile{}
	s := must(Open(t.TempDir(), m, nil))
	defer s.Close()
	m.during = func() { must(s.Append(ctx, set("c8", "meanwhile", "n8"))) }
	if _, _, err := s.Replace(ctx, archive); !errors.Is(err, ErrNotEmpty) {
		t.Errorf("Replace: %v, want %v", err, ErrNotEmpty)
	}
	stillWorks(t, s, 1)
}

// TestReplaceWaitsForNoListener: a listener reads the store after a commit,
// when a restore may be waiting to exchange it. Called with the exchange lock
// still held it would wait for the restore, and the restore for it.
func TestReplaceWaitsForNoListener(t *testing.T) {
	ctx := context.Background()
	archive, _ := backupOf(t)
	m := &meanwhile{}
	s := must(Open(t.TempDir(), m, nil))
	listening, done := make(chan struct{}), make(chan error, 2)
	s.Subscribe(func([]Entry) {
		close(listening)
		time.Sleep(300 * time.Millisecond) // until the restore has come to the exchange
		_, err := s.LastSeq(ctx)
		done <- err
	})
	m.during = func() {
		go s.Append(ctx, set("c8", "meanwhile", "n8"))
		<-listening
	}
	go func() {
		_, _, err := s.Replace(ctx, archive)
		if errors.Is(err, ErrNotEmpty) {
			err = nil
		}
		done <- err
	}()
	for range 2 {
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the restore and the listener wait for one another")
		}
	}
	s.Close()
}

// TestReplaceThatFailsLeavesTheStoreWorking (17.6): when the restored
// database is in place and cannot be opened, the empty one is put back.
func TestReplaceThatFailsLeavesTheStoreWorking(t *testing.T) {
	archive, _ := backupOf(t)
	m := &meanwhile{during: func() {}, then: []AsideTable{{Name: "nonsense", Create: "CREATE NONSENSE"}}}
	s := must(Open(t.TempDir(), m, nil))
	defer s.Close()
	if _, _, err := s.Replace(context.Background(), archive); err == nil || !strings.Contains(err.Error(), "NONSENSE") {
		t.Fatalf("Replace: %v, want the schema's failure", err)
	}
	m.then = nil
	stillWorks(t, s, 0)
}

// TestReplaceOfAFileInUseLeavesTheStoreWorking: the same when another program
// holds the database open, as a virus scanner may, which only Windows minds.
func TestReplaceOfAFileInUseLeavesTheStoreWorking(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("an open file can be moved here")
	}
	ctx := context.Background()
	archive, _ := backupOf(t)
	s := open(t, t.TempDir(), &fakeClock{run: "run-b"})
	other := must(openDB(filepath.Join(s.Location(), DatabaseFile), true))
	defer other.Close()
	tx := must(other.BeginTx(ctx, &sql.TxOptions{ReadOnly: true}))
	var n int
	if err := tx.QueryRow("SELECT count(*) FROM log").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Replace(ctx, archive); err == nil {
		t.Error("Replace exchanged a file in use")
	}
	tx.Rollback()
	other.Close()
	stillWorks(t, s, 0)
}

// TestReplaceAmongOtherUses: with reads, commands and their listeners, which
// read the store, all going on, a restore ends and so does everything else.
func TestReplaceAmongOtherUses(t *testing.T) {
	ctx := context.Background()
	archive, _ := backupOf(t)
	for _, commands := range []bool{false, true} {
		s := open(t, t.TempDir(), nil)
		s.Subscribe(func([]Entry) { readNotes(t, s) })
		stop := make(chan struct{})
		var wg sync.WaitGroup
		use := func(what string, fn func(i int) error) {
			wg.Go(func() {
				for i := 0; ; i++ {
					select {
					case <-stop:
						return
					default:
					}
					if err := fn(i); err != nil {
						t.Errorf("%s: %v", what, err)
						return
					}
				}
			})
		}
		for range 3 {
			use("read", func(int) error { _, err := s.Entries(ctx, 0, 0); return err })
		}
		use("setting", func(int) error { return s.SetMeta(ctx, "last_address", "x") })
		use("aside", func(int) error { return s.Aside(ctx, func(*sql.Tx) error { return nil }) })
		if commands {
			use("command", func(i int) error {
				_, err := s.Append(ctx, set(fmt.Sprint("during", i), "x", "n"))
				return err
			})
		}
		_, staging, err := s.Replace(ctx, archive)
		if staging != "" {
			os.RemoveAll(staging)
		}
		time.Sleep(20 * time.Millisecond) // and the uses go on
		close(stop)
		wg.Wait()
		if commands {
			if err != nil && !errors.Is(err, ErrNotEmpty) { // refused, but for a restore done before the first
				t.Errorf("Replace among commands: %v", err)
			}
		} else if err != nil {
			t.Errorf("Replace among reads: %v", err)
		}
		if err := s.Verify(ctx); err != nil {
			t.Error(err)
		}
	}
}
