package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestPeek (1.10): Peek reads a location's store format and last log
// sequence without creating, upgrading or changing anything — a location
// with no database, one in this program's format, one written by a newer
// program that Open refuses, and one a server still has open.
func TestPeek(t *testing.T) {
	ctx := context.Background()
	// Nothing there: format 0, and nothing is created.
	none := filepath.Join(t.TempDir(), "none")
	if format, seq, err := Peek(none); err != nil || format != 0 || seq != 0 {
		t.Errorf("no location: %d %d %v", format, seq, err)
	}
	if _, err := os.Stat(none); err == nil {
		t.Error("Peek created the location")
	}

	dir := t.TempDir()
	s := open(t, dir, &fakeClock{run: "run-a"})
	want := populate(t, s)
	// While a server has it open.
	if format, seq, err := Peek(dir); err != nil || format != FormatVersion || seq != want[len(want)-1].Seq {
		t.Errorf("an open store: %d %d %v", format, seq, err)
	}
	if len(DatabaseFiles(dir)) == 0 {
		t.Error("no database files listed for an open store")
	}
	must(0, s.Close())
	if format, seq, err := Peek(dir); err != nil || format != FormatVersion || seq != want[len(want)-1].Seq {
		t.Errorf("a closed store: %d %d %v", format, seq, err)
	}

	// A newer format: Open refuses it, Peek reads it and leaves it alone.
	db := must(openDB(filepath.Join(dir, DatabaseFile), false))
	must(db.ExecContext(ctx, "UPDATE meta SET value=? WHERE key='format_version'", FormatVersion+1))
	must(0, db.Close())
	if _, err := Open(dir, notes{}, nil); err == nil {
		t.Fatal("a newer format opened")
	}
	if format, seq, err := Peek(dir); err != nil || format != FormatVersion+1 || seq != want[len(want)-1].Seq {
		t.Errorf("a newer store: %d %d %v", format, seq, err)
	}
}
