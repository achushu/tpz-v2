package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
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
