package folder

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestListNamesTheFoldersInside (17.5): the folders of a folder, in the order
// of their names whatever their case, without its files and without the
// folders a system keeps to itself, and the way up from it.
func TestListNamesTheFoldersInside(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"beta", "Alpha", "gamma", ".hidden", "$RECYCLE.BIN"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if l.Path != dir || l.Parent != filepath.Dir(dir) || l.Top {
		t.Errorf("listing of %s: %+v", dir, l)
	}
	want := []Entry{{"Alpha", filepath.Join(dir, "Alpha")}, {"beta", filepath.Join(dir, "beta")}, {"gamma", filepath.Join(dir, "gamma")}}
	if len(l.Folders) != len(want) {
		t.Fatalf("folders %+v, want %+v", l.Folders, want)
	}
	for i := range want {
		if l.Folders[i] != want[i] {
			t.Errorf("folder %d: %+v, want %+v", i, l.Folders[i], want[i])
		}
	}
}

// TestListStartsAtTheTop: no folder named gives the drives on Windows and the
// root elsewhere, and nothing is above that.
func TestListStartsAtTheTop(t *testing.T) {
	top, err := List("")
	if err != nil || !top.Top || len(top.Folders) == 0 {
		t.Fatalf("the top: %+v, %v", top, err)
	}
	if runtime.GOOS != "windows" {
		return
	}
	if top.Path != "" {
		t.Errorf("the drives are a folder: %+v", top)
	}
	drive, err := List(filepath.VolumeName(t.TempDir()) + `\`)
	if err != nil || drive.Parent != "" || drive.Top {
		t.Errorf("a drive: %+v, %v", drive, err)
	}
}

func TestListRefusesWhatIsNoFolder(t *testing.T) {
	for _, dir := range []string{"backups", filepath.Join(t.TempDir(), "missing")} {
		if l, err := List(dir); err == nil {
			t.Errorf("%s: %+v", dir, l)
		}
	}
}
