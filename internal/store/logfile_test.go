package store

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// populate writes a few entries and a devices file into a store.
func populate(t *testing.T, s *Store) []Entry {
	t.Helper()
	ctx := context.Background()
	var entries []Entry
	entries = append(entries, must(s.Append(ctx, set("c1", "one", "n1"))))
	entries = append(entries, must(s.Append(ctx, set("c2", "two", "n2"))))
	entries = append(entries, must(s.Append(ctx, set("c3", "one again", "n1"))))
	entries = append(entries, must(s.Append(ctx, del("c4", "n2"))))
	if err := os.WriteFile(filepath.Join(s.Location(), DevicesFolder, "health.txt"), []byte("dev-7 fine"), 0o644); err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestExportThenRestoreReproducesLogAndState(t *testing.T) {
	ctx := context.Background()
	src := open(t, t.TempDir(), &fakeClock{run: "run-a"})
	want := populate(t, src)
	wantNotes := readNotes(t, src)

	archive := filepath.Join(t.TempDir(), "backup.zip")
	m := must(src.ExportFile(ctx, archive, ExportInfo{Competition: "Lakeside Open 2026", ServerAddress: "http://10.0.0.5:8080", Program: "test"}))
	if m.Format != ManifestFormat || m.StoreVersion != FormatVersion || m.LastSeq != 4 || m.Competition != "Lakeside Open 2026" {
		t.Errorf("manifest %+v", m)
	}
	read := must(ReadManifest(archive))
	if read.DatabaseSHA256 != m.DatabaseSHA256 || read.ServerAddress != "http://10.0.0.5:8080" {
		t.Errorf("ReadManifest %+v", read)
	}
	// The source keeps running after the export.
	must(src.Append(ctx, set("c5", "after the backup", "n3")))

	dst := filepath.Join(t.TempDir(), "restored")
	if _, err := Restore(ctx, archive, dst, notes{}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	// The restore recreated the entries verbatim: sequence, stamps, actors,
	// devices and payloads, with no new run or command.
	restored := open(t, dst, &fakeClock{run: "run-b"})
	got := must(restored.Entries(ctx, 0, 0))
	if len(got) != len(want) {
		t.Fatalf("%d entries restored, want %d", len(got), len(want))
	}
	for i := range want {
		if fmt.Sprintf("%+v", got[i]) != fmt.Sprintf("%+v", want[i]) {
			t.Errorf("entry %d restored as\n%+v\nwant\n%+v", i, got[i], want[i])
		}
	}
	if gotNotes := readNotes(t, restored); fmt.Sprint(gotNotes) != fmt.Sprint(wantNotes) {
		t.Errorf("state %v, want %v", gotNotes, wantNotes)
	}
	if err := restored.Verify(ctx); err != nil {
		t.Error(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, DevicesFolder, "health.txt")); err != nil || string(b) != "dev-7 fine" {
		t.Errorf("devices folder: %q %v", b, err)
	}
	// The competition continues from the restored log (17.6).
	if e := must(restored.Append(ctx, set("c5", "continued", "n3"))); e.Seq != 5 || e.Stamp.Run != "run-b" {
		t.Errorf("entry after restore %+v", e)
	}
}

func TestRestoreRefusesANonEmptyLocation(t *testing.T) {
	ctx := context.Background()
	src := open(t, t.TempDir(), nil)
	populate(t, src)
	archive := filepath.Join(t.TempDir(), "backup.zip")
	must(src.ExportFile(ctx, archive, ExportInfo{}))

	occupied := t.TempDir()
	os.WriteFile(filepath.Join(occupied, "notes.txt"), []byte("x"), 0o644)
	_, err := Restore(ctx, archive, occupied, notes{})
	if !errors.Is(err, ErrNotEmpty) || !strings.Contains(err.Error(), "notes.txt") {
		t.Fatalf("restore into a non-empty location: %v", err)
	}
	// Including the source's own location.
	if _, err := Restore(ctx, archive, src.Location(), notes{}); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("restore over a store: %v", err)
	}
}

// rewrite copies an archive, letting the test edit the extracted database
// and the manifest on the way.
func rewrite(t *testing.T, src, dst string, editDB func(dbPath string), editManifest func(*Manifest)) {
	t.Helper()
	zr, err := zip.OpenReader(src)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	m := must(readManifest(&zr.Reader))
	work := t.TempDir()
	var others []string
	for _, f := range zr.File {
		if f.Name == ManifestFile {
			continue
		}
		p := filepath.Join(work, filepath.FromSlash(f.Name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if _, _, err := extractFile(f, p); err != nil {
			t.Fatal(err)
		}
		if f.Name != DatabaseFile {
			others = append(others, f.Name)
		}
	}
	dbPath := filepath.Join(work, DatabaseFile)
	if editDB != nil {
		editDB(dbPath)
		m.DatabaseSHA256, m.DatabaseSize, err = fileDigest(dbPath)
		if err != nil {
			t.Fatal(err)
		}
	}
	if editManifest != nil {
		editManifest(m)
	}
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	if err := writeManifest(zw, m); err != nil {
		t.Fatal(err)
	}
	if err := addFile(context.Background(), zw, DatabaseFile, dbPath); err != nil {
		t.Fatal(err)
	}
	for _, n := range others {
		if err := addFile(context.Background(), zw, n, filepath.Join(work, filepath.FromSlash(n))); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func editSQL(t *testing.T, stmts ...string) func(string) {
	return func(dbPath string) {
		db, err := openDB(dbPath, false)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		for _, stmt := range stmts {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("%s: %v", stmt, err)
			}
		}
		// Fold the WAL back into the file so that the archive holds one file.
		if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRestoreRefusesTamperedAndNewerFiles(t *testing.T) {
	ctx := context.Background()
	src := open(t, t.TempDir(), nil)
	populate(t, src)
	archive := filepath.Join(t.TempDir(), "backup.zip")
	must(src.ExportFile(ctx, archive, ExportInfo{}))
	tmp := t.TempDir()

	cases := []struct {
		name         string
		editDB       func(string)
		editManifest func(*Manifest)
		wantErr      error
		wantText     string
	}{
		{
			name: "snapshot edited behind the log",
			// The log is kept but the state no longer follows from it.
			editDB:   editSQL(t, "DROP TRIGGER log_no_update", "UPDATE notes SET text='tampered' WHERE id='n1'"),
			wantErr:  ErrStateMismatch,
			wantText: "tampered",
		},
		{
			name:     "log entry edited",
			editDB:   editSQL(t, "DROP TRIGGER log_no_update", `UPDATE log SET payload='{"id":"n1","text":"edited"}' WHERE seq=3`),
			wantErr:  ErrStateMismatch,
			wantText: "edited",
		},
		{
			name:   "database changed without the manifest",
			editDB: nil,
			editManifest: func(m *Manifest) {
				m.DatabaseSHA256 = strings.Repeat("0", 64)
			},
			wantText: "does not match its manifest",
		},
		{
			name:         "newer store format",
			editManifest: func(m *Manifest) { m.StoreVersion = FormatVersion + 1 },
			wantErr:      ErrNewerFormat,
		},
		{
			name:     "database of a newer format",
			editDB:   editSQL(t, "UPDATE meta SET value='7' WHERE key='format_version'"),
			wantErr:  ErrNewerFormat,
			wantText: "format 7",
		},
		{
			name:         "older store format",
			editManifest: func(m *Manifest) { m.StoreVersion = FormatVersion - 1 },
			wantErr:      ErrOlderFormat,
		},
		{
			name:     "database of an older format",
			editDB:   editSQL(t, "UPDATE meta SET value='1' WHERE key='format_version'"),
			wantErr:  ErrOlderFormat,
			wantText: "format 1",
		},
		{
			name:         "not a competition log file",
			editManifest: func(m *Manifest) { m.Format = "tpz-competition" },
			wantText:     "not a competition log file",
		},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			bad := filepath.Join(tmp, fmt.Sprintf("bad%d.zip", i))
			rewrite(t, archive, bad, c.editDB, c.editManifest)
			before, _, err := fileDigest(bad)
			if err != nil {
				t.Fatal(err)
			}
			dst := filepath.Join(tmp, fmt.Sprintf("restored%d", i))
			_, err = Restore(ctx, bad, dst, notes{})
			if err == nil {
				t.Fatal("the restore was accepted")
			}
			if c.wantErr != nil && !errors.Is(err, c.wantErr) {
				t.Errorf("error %v, want %v", err, c.wantErr)
			}
			if !strings.Contains(err.Error(), c.wantText) {
				t.Errorf("error %q does not mention %q", err, c.wantText)
			}
			// The location is left as it was and the file untouched.
			if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the refused restore left %s behind (%v)", dst, err)
			}
			if after, _, _ := fileDigest(bad); after != before {
				t.Error("the restore modified the file")
			}
		})
	}
}

func TestRestoreIntoAnExistingEmptyDirectoryKeepsItOnRefusal(t *testing.T) {
	ctx := context.Background()
	src := open(t, t.TempDir(), nil)
	populate(t, src)
	archive := filepath.Join(t.TempDir(), "backup.zip")
	must(src.ExportFile(ctx, archive, ExportInfo{}))
	bad := filepath.Join(t.TempDir(), "bad.zip")
	rewrite(t, archive, bad, editSQL(t, "DROP TRIGGER log_no_delete", "DELETE FROM log WHERE seq=4"), nil)

	dst := t.TempDir()
	if _, err := Restore(ctx, bad, dst, notes{}); !errors.Is(err, ErrStateMismatch) {
		t.Fatalf("restore of a trimmed log: %v", err)
	}
	if empty, contents, _ := IsEmptyLocation(dst); !empty {
		t.Errorf("the refused restore left %v behind", contents)
	}
	// And the good file still restores there.
	if _, err := Restore(ctx, archive, dst, notes{}); err != nil {
		t.Fatal(err)
	}
}

func TestExportIsAConsistentCopyWhileWriting(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir(), nil)
	populate(t, s)
	// Export in the middle of a stream of appends; the file must restore and
	// verify whatever point it captured.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 50; i++ {
			s.Append(ctx, set(fmt.Sprintf("w%d", i), "busy", fmt.Sprintf("n%d", i%4)))
		}
	}()
	var buf bytes.Buffer
	m, err := s.Export(ctx, &buf, ExportInfo{})
	<-done
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "mid.zip")
	os.WriteFile(archive, buf.Bytes(), 0o644)
	dst := filepath.Join(t.TempDir(), "restored")
	if _, err := Restore(ctx, archive, dst, notes{}); err != nil {
		t.Fatal(err)
	}
	r := open(t, dst, nil)
	if seq := must(r.LastSeq(ctx)); seq != m.LastSeq || seq < 4 {
		t.Errorf("restored last seq %d, manifest %d", seq, m.LastSeq)
	}
}

func TestManifestIsReadableJSON(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir(), nil)
	var buf bytes.Buffer
	must(s.Export(ctx, &buf, ExportInfo{Competition: "Test"}))
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != ManifestFile+","+DatabaseFile {
		t.Errorf("members %v", names)
	}
	rc, _ := zr.File[0].Open()
	raw, _ := io.ReadAll(rc)
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil || generic["format"] != ManifestFormat || generic["store_version"] != float64(FormatVersion) {
		t.Errorf("manifest %s: %v", raw, err)
	}
}

// liveDatabase makes a database in a store's devices folder, in the journal
// mode the health history has, and keeps a connection open on it as the
// monitor does. write adds a row.
func liveDatabase(t *testing.T, s *Store, name string) (db *sql.DB, write func()) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(s.Location(), DevicesFolder, name))+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec("CREATE TABLE samples (at INTEGER NOT NULL, figures TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	n := 0
	return db, func() {
		n++
		if _, err := db.Exec("INSERT INTO samples(at, figures) VALUES (?, ?)", n, strings.Repeat("x", 300)); err != nil {
			t.Error(err)
		}
	}
}

// members reads the names in a competition log file, and one member whole.
func members(t *testing.T, archive []byte, want string) (names []string, content []byte) {
	t.Helper()
	zr := must(zip.NewReader(bytes.NewReader(archive), int64(len(archive))))
	for _, f := range zr.File {
		names = append(names, f.Name)
		if f.Name == want {
			rc := must(f.Open())
			content = must(io.ReadAll(rc))
			rc.Close()
		}
	}
	return names, content
}

// TestExportCopiesALiveHistoryAsOneState (17.5, 19.8): a database of the
// devices folder that is being written is in the file as one consistent
// database, without the files SQLite keeps beside it. Copied as they lay,
// those were no state the history was ever in, the file of its locks could
// not always be read on Windows, which failed the backup, and each backup
// carried the pages the history had freed.
func TestExportCopiesALiveHistoryAsOneState(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir(), &fakeClock{run: "run-a"})
	populate(t, s)
	_, write := liveDatabase(t, s, "health.sqlite")
	for range 200 {
		write()
	}
	// The writer is paced and has an end. Unpaced, it outran the exports on a
	// busy machine: each copy holds a read open on the history, so its log
	// could not be started again, and every export found a larger database
	// than the one before, until the disk was full. A monitor writes a
	// sample for each device every heartbeat, far less than this.
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for range 20000 {
			select {
			case <-stop:
				return
			default:
				write()
				time.Sleep(time.Millisecond)
			}
		}
	}()
	end := sync.OnceFunc(func() { close(stop); <-stopped })
	defer end()
	var archives [][]byte
	for range 20 {
		var buf bytes.Buffer
		m, err := s.Export(ctx, &buf, ExportInfo{})
		if err != nil {
			t.Fatalf("export beside a history that is written: %v", err)
		}
		if len(m.DevicesLeftOut) > 0 {
			t.Fatalf("left out: %v", m.DevicesLeftOut)
		}
		archives = append(archives, buf.Bytes())
	}
	end()

	last := 0
	for i, archive := range archives {
		names, content := members(t, archive, DevicesFolder+"/health.sqlite")
		want := []string{ManifestFile, DatabaseFile, DevicesFolder + "/health.sqlite", DevicesFolder + "/health.txt"}
		if slices.Sort(names); !slices.Equal(names, slices.Sorted(slices.Values(want))) {
			t.Fatalf("export %d holds %v, want %v", i, names, want)
		}
		copied := filepath.Join(t.TempDir(), "health.sqlite")
		if err := os.WriteFile(copied, content, 0o644); err != nil {
			t.Fatal(err)
		}
		db := must(sql.Open("sqlite", "file:"+filepath.ToSlash(copied)))
		var check string
		var rows, top int
		if err := db.QueryRow("PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
			t.Errorf("export %d: the history's copy: %q %v", i, check, err)
		}
		if err := db.QueryRow("SELECT count(*), coalesce(max(at), 0) FROM samples").Scan(&rows, &top); err != nil {
			t.Errorf("export %d: %v", i, err)
		}
		db.Close()
		// One state of it: every row up to the last, none missing among them,
		// and no earlier state than the export before had.
		if rows != top || rows < 200 || rows < last {
			t.Errorf("export %d holds %d samples, the last numbered %d, after an export with %d", i, rows, top, last)
		}
		last = rows
	}
	// The staging folder is gone, and the file restores.
	if left, _ := filepath.Glob(filepath.Join(s.Location(), ".export-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	archive := filepath.Join(t.TempDir(), "backup.zip")
	if err := os.WriteFile(archive, archives[len(archives)-1], 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "restored")
	if _, err := Restore(ctx, archive, dst, notes{}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, DevicesFolder, "health.sqlite")); err != nil {
		t.Error(err)
	}
}

// TestExportIsWholeWithoutWhatCannotBeCopied (17.5): a part of the devices
// folder that cannot be copied is left out and named in the manifest, and the
// competition is in the file all the same. The export failed on it before,
// and a backup that is not written restores nothing.
func TestExportIsWholeWithoutWhatCannotBeCopied(t *testing.T) {
	ctx := context.Background()
	s := open(t, t.TempDir(), &fakeClock{run: "run-a"})
	populate(t, s)
	_, write := liveDatabase(t, s, "health.sqlite")
	write()
	if err := os.WriteFile(filepath.Join(s.Location(), DevicesFolder, "broken.sqlite"), []byte("this is no database, whatever its name says"), 0o644); err != nil {
		t.Fatal(err)
	}
	// What is given each database's copy may change it, and a copy it fails
	// on is left out too.
	var given []string
	for _, c := range []struct {
		prepare error
		want    []string
		leftOut []string
	}{
		{nil, []string{ManifestFile, DatabaseFile, DevicesFolder + "/health.sqlite", DevicesFolder + "/health.txt"}, []string{"broken.sqlite"}},
		{errors.New("the disk is full"), []string{ManifestFile, DatabaseFile, DevicesFolder + "/health.txt"}, []string{"broken.sqlite", "health.sqlite: the disk is full"}},
	} {
		given = nil
		archive := filepath.Join(t.TempDir(), "backup.zip")
		m, err := s.ExportFile(ctx, archive, ExportInfo{Devices: func(name, copy string) error {
			given = append(given, name)
			if _, err := os.Stat(copy); err != nil {
				t.Errorf("the copy of %s: %v", name, err)
			}
			return c.prepare
		}})
		if err != nil {
			t.Fatalf("export: %v", err)
		}
		if !slices.Equal(given, []string{"health.sqlite"}) {
			t.Errorf("the databases given to be prepared: %v", given)
		}
		if len(m.DevicesLeftOut) != len(c.leftOut) {
			t.Fatalf("left out %v, want %v", m.DevicesLeftOut, c.leftOut)
		}
		for i, want := range c.leftOut {
			if !strings.HasPrefix(m.DevicesLeftOut[i], want) {
				t.Errorf("left out %q, want %q", m.DevicesLeftOut[i], want)
			}
		}
		if read := must(ReadManifest(archive)); !slices.Equal(read.DevicesLeftOut, m.DevicesLeftOut) {
			t.Errorf("the manifest in the file says %v", read.DevicesLeftOut)
		}
		names, _ := members(t, must(os.ReadFile(archive)), "")
		if slices.Sort(names); !slices.Equal(names, slices.Sorted(slices.Values(c.want))) {
			t.Errorf("the file holds %v, want %v", names, c.want)
		}
		dst := filepath.Join(t.TempDir(), "restored")
		if _, err := Restore(ctx, archive, dst, notes{}); err != nil {
			t.Fatalf("Restore: %v", err)
		}
		if err := open(t, dst, &fakeClock{run: "run-b"}).Verify(ctx); err != nil {
			t.Error(err)
		}
	}
}

// TestExportEndsAndSweeps (17.5, 22.4): an export whose context has ended
// writes nothing and leaves nothing; an export removes the staging folder a
// program that ended mid-export left, and not one that may be another
// program's export in progress.
func TestExportEndsAndSweeps(t *testing.T) {
	s := open(t, t.TempDir(), &fakeClock{run: "run-a"})
	populate(t, s)
	old := filepath.Join(s.Location(), stagingPrefix+"1")
	fresh := filepath.Join(s.Location(), stagingPrefix+"2")
	for _, d := range []string{old, fresh} {
		if err := os.MkdirAll(filepath.Join(d, DevicesFolder), 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(d, DatabaseFile), []byte("x"), 0o644)
	}
	long := time.Now().Add(-2 * staleStaging)
	if err := os.Chtimes(old, long, long); err != nil {
		t.Fatal(err)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	archive := filepath.Join(t.TempDir(), "ended.zip")
	if _, err := s.ExportFile(ended, archive, ExportInfo{}); !errors.Is(err, context.Canceled) {
		t.Errorf("an export that was ended: %v", err)
	}
	if left, _ := filepath.Glob(archive + "*"); len(left) != 0 {
		t.Errorf("an export that was ended left %v", left)
	}
	if _, err := s.ExportFile(context.Background(), filepath.Join(t.TempDir(), "whole.zip"), ExportInfo{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the staging folder of two hours ago is still there")
	}
	left, _ := filepath.Glob(filepath.Join(s.Location(), stagingPrefix+"*"))
	if len(left) != 1 || left[0] != fresh {
		t.Errorf("staging folders left: %v", left)
	}
}
