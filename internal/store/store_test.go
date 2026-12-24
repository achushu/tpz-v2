package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// notes is a small model standing in for the domain: a table of notes with
// set and delete commands, and a command whose apply fails.
type notes struct{}

func (notes) Schema() []string {
	return []string{`CREATE TABLE IF NOT EXISTS notes (
		id    TEXT PRIMARY KEY,
		text  TEXT NOT NULL,
		edits INTEGER NOT NULL
	)`}
}

type notePayload struct {
	ID   string `json:"id"`
	Text string `json:"text,omitempty"`
}

func (notes) Apply(tx *sql.Tx, e Entry) error {
	var p notePayload
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return err
	}
	switch e.Kind {
	case "note.set":
		_, err := tx.Exec(`INSERT INTO notes(id, text, edits) VALUES (?, ?, 1)
			ON CONFLICT(id) DO UPDATE SET text=excluded.text, edits=edits+1`, p.ID, p.Text)
		return err
	case "note.delete":
		_, err := tx.Exec("DELETE FROM notes WHERE id=?", p.ID)
		return err
	case "note.fail":
		return errors.New("this command cannot be applied")
	}
	return fmt.Errorf("unknown command %q", e.Kind)
}

// fakeClock stamps entries deterministically.
type fakeClock struct {
	run  string
	mono time.Duration
}

func (c *fakeClock) Now() Stamp {
	c.mono += time.Second
	return Stamp{Run: c.run, Mono: c.mono, Wall: time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC).Add(c.mono)}
}

func set(id, text, note string) Command {
	body, _ := json.Marshal(notePayload{ID: note, Text: text})
	return Command{ID: id, Actor: Actor{Kind: ActorSeat, ID: "ring1/judge3"}, Device: "dev-7", Kind: "note.set", Target: note, Payload: body}
}

func del(id, note string) Command {
	body, _ := json.Marshal(notePayload{ID: note})
	return Command{ID: id, Actor: Actor{Kind: ActorUser, ID: "organizer"}, Device: "laptop", Kind: "note.delete", Target: note, Payload: body}
}

func open(t *testing.T, location string, clock Clock) *Store {
	t.Helper()
	s, err := Open(location, notes{}, clock)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// must fails the test, by panic since Go cannot pass a multi-value call
// alongside t, when a store call returns an error.
func must[T any](v T, err error) T {
	if err != nil {
		panic(fmt.Sprintf("unexpected error: %v", err))
	}
	return v
}

func readNotes(t *testing.T, s *Store) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := s.Read(context.Background(), func(tx *sql.Tx) error {
		rows, err := tx.Query("SELECT id, text, edits FROM notes")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, text string
			var edits int
			if err := rows.Scan(&id, &text, &edits); err != nil {
				return err
			}
			out[id] = fmt.Sprintf("%s/%d", text, edits)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAppendReadAndFind(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir(), &fakeClock{run: "run-a"})

	e1 := must(s.Append(ctx, set("c1", "hello", "n1")))
	e2 := must(s.Append(ctx, set("c2", "hello again", "n1")))
	e3 := must(s.Append(ctx, del("c3", "n1")))
	if e1.Seq != 1 || e2.Seq != 2 || e3.Seq != 3 {
		t.Fatalf("sequence numbers %d %d %d", e1.Seq, e2.Seq, e3.Seq)
	}
	if e1.Stamp.Run != "run-a" || e1.Stamp.Mono != time.Second || e2.Stamp.Mono != 2*time.Second {
		t.Errorf("stamps %+v %+v", e1.Stamp, e2.Stamp)
	}
	if got := readNotes(t, s); len(got) != 0 {
		t.Errorf("notes after delete: %v", got)
	}

	entries := must(s.Entries(ctx, 0, 0))
	want := []Entry{e1, e2, e3}
	if len(entries) != 3 {
		t.Fatalf("%d entries", len(entries))
	}
	for i := range want {
		if fmt.Sprintf("%+v", entries[i]) != fmt.Sprintf("%+v", want[i]) {
			t.Errorf("entry %d read back as\n%+v\nwant\n%+v", i, entries[i], want[i])
		}
	}
	if got := must(s.Entries(ctx, 1, 1)); len(got) != 1 || got[0].Seq != 2 {
		t.Errorf("Entries(after 1, limit 1) = %+v", got)
	}
	if seq := must(s.LastSeq(ctx)); seq != 3 {
		t.Errorf("LastSeq = %d", seq)
	}
	found := must(s.FindCommand(ctx, "c2"))
	if found == nil || found.Seq != 2 {
		t.Errorf("FindCommand(c2) = %+v", found)
	}
	if found := must(s.FindCommand(ctx, "nope")); found != nil {
		t.Errorf("FindCommand(nope) = %+v", found)
	}
}

func TestDuplicateCommandIsRefusedWithTheOriginal(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir(), nil)
	first := must(s.Append(ctx, set("c1", "one", "n1")))
	again, err := s.Append(ctx, set("c1", "two", "n1"))
	if !errors.Is(err, ErrDuplicateCommand) {
		t.Fatalf("second append: %v", err)
	}
	_ = again
	if seq := must(s.LastSeq(ctx)); seq != first.Seq {
		t.Errorf("the retry was logged: last seq %d", seq)
	}
	if got := readNotes(t, s)["n1"]; got != "one/1" {
		t.Errorf("the retry changed state: %q", got)
	}
}

func TestRejectedAndFailingCommandsWriteNothing(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir(), nil)
	must(s.Append(ctx, set("c1", "one", "n1")))

	// The model refuses the command: log row and state change both roll back.
	if _, err := s.Append(ctx, Command{ID: "c2", Actor: Actor{Kind: ActorSystem}, Kind: "note.fail", Payload: json.RawMessage(`{}`)}); err == nil {
		t.Fatal("note.fail was accepted")
	}
	// The decision rejects: nothing is written.
	rejected := errors.New("rejected: not entitled")
	_, err := s.Transact(ctx, func(tx *Tx) error {
		if _, err := tx.Append(set("c3", "three", "n3")); err != nil {
			return err
		}
		return rejected
	})
	if !errors.Is(err, rejected) {
		t.Fatalf("Transact returned %v", err)
	}
	// Malformed commands are refused before anything is written.
	for _, bad := range []Command{
		{Kind: "note.set", Actor: Actor{Kind: ActorSeat}},
		{ID: "x", Actor: Actor{Kind: ActorSeat}},
		{ID: "x", Kind: "note.set", Actor: Actor{Kind: "robot"}},
		{ID: "x", Kind: "note.set", Actor: Actor{Kind: ActorSeat}, Payload: json.RawMessage(`{`)},
	} {
		if _, err := s.Append(ctx, bad); err == nil {
			t.Errorf("accepted malformed command %+v", bad)
		}
	}
	if seq := must(s.LastSeq(ctx)); seq != 1 {
		t.Errorf("last seq %d after refused commands", seq)
	}
	if err := s.Verify(ctx); err != nil {
		t.Error(err)
	}
}

func TestTransactLogsSeveralInOrder(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir(), nil)
	entries := must(s.Transact(ctx, func(tx *Tx) error {
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM notes").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return errors.New("expected an empty table")
		}
		for _, c := range []Command{set("a", "1", "n1"), set("b", "2", "n2"), del("c", "n1")} {
			if _, err := tx.Append(c); err != nil {
				return err
			}
		}
		// The second command's effect is visible to the transaction.
		if err := tx.QueryRow("SELECT count(*) FROM notes").Scan(&n); err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("%d notes visible inside the transaction", n)
		}
		return nil
	}))
	if len(entries) != 3 || entries[0].Seq != 1 || entries[2].Seq != 3 || entries[2].Kind != "note.delete" {
		t.Fatalf("entries %+v", entries)
	}
	if got := readNotes(t, s); len(got) != 1 || got["n2"] != "2/1" {
		t.Errorf("notes %v", got)
	}
	// A duplicate inside a batch fails the whole batch.
	_, err := s.Transact(ctx, func(tx *Tx) error {
		for _, c := range []Command{set("d", "x", "n3"), set("a", "y", "n4")} {
			if _, err := tx.Append(c); err != nil {
				return err
			}
		}
		return nil
	})
	if !errors.Is(err, ErrDuplicateCommand) {
		t.Fatalf("batch with duplicate: %v", err)
	}
	if seq := must(s.LastSeq(ctx)); seq != 3 {
		t.Errorf("last seq %d after refused batch", seq)
	}
}

func TestLogIsAppendOnly(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir(), nil)
	must(s.Append(ctx, set("c1", "one", "n1")))
	for _, stmt := range []string{
		"UPDATE log SET actor='someone else' WHERE seq=1",
		"DELETE FROM log WHERE seq=1",
	} {
		_, err := s.db.ExecContext(ctx, stmt)
		if err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: %v", stmt, err)
		}
	}
	if seq := must(s.LastSeq(ctx)); seq != 1 {
		t.Errorf("last seq %d", seq)
	}
}

func TestVerifyDetectsStateNotDerivedFromTheLog(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir(), nil)
	must(s.Append(ctx, set("c1", "one", "n1")))
	must(s.Append(ctx, set("c2", "two", "n2")))
	if err := s.Verify(ctx); err != nil {
		t.Fatal(err)
	}
	// Edit the state behind the log's back.
	if _, err := s.db.ExecContext(ctx, "UPDATE notes SET text='tampered' WHERE id='n2'"); err != nil {
		t.Fatal(err)
	}
	err := s.Verify(ctx)
	if !errors.Is(err, ErrStateMismatch) || !strings.Contains(err.Error(), "table notes") || !strings.Contains(err.Error(), "tampered") {
		t.Fatalf("Verify after tampering: %v", err)
	}
	// An extra row is reported too.
	if _, err := s.db.ExecContext(ctx, "UPDATE notes SET text='two' WHERE id='n2'; INSERT INTO notes VALUES ('ghost', 'x', 1)"); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(ctx); !errors.Is(err, ErrStateMismatch) || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("Verify with an extra row: %v", err)
	}
}

// TestReplayEqualsStoredState is design §2.1's test: after any sequence of
// commands, the state rebuilt from the log alone equals the stored state.
func TestReplayEqualsStoredState(t *testing.T) {
	base := t.TempDir()
	runs := 0
	rapid.Check(t, func(rt *rapid.T) {
		ctx := context.Background()
		runs++
		dir := filepath.Join(base, fmt.Sprint(runs))
		s, err := Open(dir, notes{}, nil)
		if err != nil {
			rt.Fatal(err)
		}
		defer s.Close()
		n := rapid.IntRange(0, 40).Draw(rt, "commands")
		for i := 0; i < n; i++ {
			note := fmt.Sprintf("n%d", rapid.IntRange(0, 5).Draw(rt, "note"))
			id := fmt.Sprintf("c%d", i)
			var cmd Command
			if rapid.Bool().Draw(rt, "set") {
				cmd = set(id, rapid.StringN(0, 12, 12).Draw(rt, "text"), note)
			} else {
				cmd = del(id, note)
			}
			if _, err := s.Append(ctx, cmd); err != nil {
				rt.Fatal(err)
			}
		}
		if err := s.Verify(ctx); err != nil {
			rt.Fatal(err)
		}
	})
}

func TestReopenContinuesTheLogAcrossRuns(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := open(t, dir, &fakeClock{run: "run-a"})
	e1 := must(s.Append(ctx, set("c1", "one", "n1")))
	if err := s.SetMeta(ctx, "last_address", "http://10.0.0.5:8080"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s2 := open(t, dir, &fakeClock{run: "run-b"})
	if got := readNotes(t, s2); got["n1"] != "one/1" {
		t.Fatalf("state after reopen %v", got)
	}
	if addr := must(s2.Meta(ctx, "last_address")); addr != "http://10.0.0.5:8080" {
		t.Errorf("meta after reopen %q", addr)
	}
	e2 := must(s2.Append(ctx, set("c2", "two", "n2")))
	if e2.Seq != 2 || e2.Stamp.Run != "run-b" {
		t.Errorf("entry after reopen %+v", e2)
	}
	if _, spans := e2.Stamp.Since(e1.Stamp); !spans {
		t.Error("an interval across runs must be flagged")
	}
	if d, spans := e2.Stamp.Since(e2.Stamp); spans || d != 0 {
		t.Errorf("Since within a run = %v, %v", d, spans)
	}
	if err := s2.Verify(ctx); err != nil {
		t.Error(err)
	}
	if err := s2.SetMeta(ctx, "format_version", "9"); err == nil {
		t.Error("the format version could be set as a setting")
	}
}

// A location of another store format, newer or older, is refused as it is
// (1.6): there is no upgrade.
func TestAnotherFormatIsRefusedUnmodified(t *testing.T) {
	for format, want := range map[int]error{99: ErrNewerFormat, FormatVersion - 1: ErrOlderFormat} {
		refusedUnmodified(t, format, want)
	}
}

func refusedUnmodified(t *testing.T, format int, want error) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	s := open(t, dir, nil)
	must(s.Append(ctx, set("c1", "one", "n1")))
	if _, err := s.db.ExecContext(ctx, "UPDATE meta SET value=? WHERE key='format_version'", strconv.Itoa(format)); err != nil {
		t.Fatal(err)
	}
	s.Close()
	dbPath := filepath.Join(dir, DatabaseFile)
	before, _, err := fileDigest(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	_, err = Open(dir, notes{}, nil)
	if !errors.Is(err, want) || !strings.Contains(err.Error(), fmt.Sprintf("format %d;", format)) {
		t.Fatalf("Open of a store of format %d: %v", format, err)
	}
	after, _, err := fileDigest(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Errorf("the store of format %d was modified", format)
	}
}

func TestRunClock(t *testing.T) {
	r := NewRun()
	a := r.Now()
	time.Sleep(2 * time.Millisecond)
	b := r.Now()
	if a.Run == "" || a.Run != b.Run || b.Mono <= a.Mono || !b.Wall.After(a.Wall) {
		t.Errorf("stamps %+v %+v", a, b)
	}
	if NewRun().ID == r.ID {
		t.Error("two runs share an identifier")
	}
}

func TestIsEmptyLocation(t *testing.T) {
	dir := t.TempDir()
	if empty, _, err := IsEmptyLocation(filepath.Join(dir, "missing")); err != nil || !empty {
		t.Errorf("missing: %v %v", empty, err)
	}
	if empty, _, err := IsEmptyLocation(dir); err != nil || !empty {
		t.Errorf("empty dir: %v %v", empty, err)
	}
	os.WriteFile(filepath.Join(dir, "x.txt"), nil, 0o644)
	if empty, contents, err := IsEmptyLocation(dir); err != nil || empty || len(contents) != 1 {
		t.Errorf("dir with a file: %v %v %v", empty, contents, err)
	}
}

// TestViewsAndCommandsDoNotWaitForOneAnother (22.2): a long read through View
// keeps its snapshot while commands are accepted, and no command, nor a read
// of the other group, waits for it. A reading connection cannot write.
func TestViewsAndCommandsDoNotWaitForOneAnother(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s := open(t, t.TempDir(), nil)
	must(s.Append(ctx, set("c1", "one", "n1")))
	count := func(tx *sql.Tx) (n int) {
		if err := tx.QueryRow("SELECT count(*) FROM log").Scan(&n); err != nil {
			t.Error(err)
		}
		return n
	}
	err := s.View(ctx, Office, func(long *sql.Tx) error {
		if n := count(long); n != 1 {
			t.Errorf("%d entries, want 1", n)
		}
		must(s.Append(ctx, set("c2", "two", "n2")))
		s.Read(ctx, func(tx *sql.Tx) error { count(tx); return nil })
		// Both connections for requests at once, and each sees the command.
		return s.View(ctx, Requests, func(a *sql.Tx) error {
			return s.View(ctx, Requests, func(b *sql.Tx) error {
				if x, y, z := count(a), count(b), count(long); x != 2 || y != 2 || z != 1 {
					t.Errorf("%d and %d entries in the later reads and %d in the earlier, want 2, 2 and 1", x, y, z)
				}
				return nil
			})
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []Readers{Office, Requests} {
		err := s.View(ctx, r, func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM notes"); return err })
		if err == nil {
			t.Errorf("readers %d wrote to the store", r)
		}
	}
	if got := readNotes(t, s); len(got) != 2 {
		t.Errorf("notes %v", got)
	}
}

// TestCloseLeavesNoJournal: a store whose readers were used is one file again
// when it is closed, which an update that copies the database relies on.
func TestCloseLeavesNoJournal(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := must(Open(dir, notes{}, nil))
	must(s.Append(ctx, set("c1", "one", "n1")))
	for _, r := range []Readers{Office, Requests} {
		if err := s.View(ctx, r, func(tx *sql.Tx) error { _, err := readEntries(tx, 0, 0); return err }); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(filepath.Join(dir, DatabaseFile+suffix)); err == nil {
			t.Errorf("%s was left", suffix)
		}
	}
}
