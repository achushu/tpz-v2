package health

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestThinHistory (17.5, 19.8): a scheduled backup's copy of the history
// holds one sample a minute for each device, the first, in the last hour as
// in what is older, and everything else as it was; the history in use is not
// touched, and a monitor opened over the copy finds nothing more to thin.
func TestThinHistory(t *testing.T) {
	m, c, _ := newMonitor(t, map[string]bool{"dA": true})
	const devices, beats = 5, 600 // half an hour at three seconds, all of it within the hour kept whole
	interval := m.Thresholds().HeartbeatInterval
	tx, err := m.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for k := beats; k >= 1; k-- {
		at := c.now().Add(-time.Duration(k) * interval).UnixNano()
		for d := range devices {
			if _, err := tx.Exec("INSERT INTO samples(device, at, rtt_ms, figures) VALUES (?, ?, 20, ?)", "d"+string(rune('A'+d)), at, `{"app_version":"2.1.0","visible":true}`); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	m.Connected("dA", "Tablet A")
	m.Raise(Alert{Kind: "test", Device: "dA", Message: "kept"})
	m.Notify("dA", "message", "kept too")
	m.Compact() // nothing is due: the copy is thinned where the history is not
	count := func(db *sql.DB, query string) int {
		t.Helper()
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const samples, minutes = "SELECT count(*) FROM samples", "SELECT count(*) FROM (SELECT 1 FROM samples GROUP BY device, at / 60000000000)"
	before, want := count(m.db, samples), count(m.db, minutes)
	if before != devices*beats || want >= before/10 {
		t.Fatalf("%d samples in %d minutes of a device: the test shows nothing", before, want)
	}

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "devices"), 0o755); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(dir, "devices", HistoryFile)
	if _, err := m.db.Exec("VACUUM INTO ?", filepath.ToSlash(copied)); err != nil {
		t.Fatal(err)
	}
	whole, _ := os.Stat(copied)
	// Only the history is thinned, by its name in the devices folder.
	if err := ThinCopy("other.sqlite", copied); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.Stat(copied); now.Size() != whole.Size() {
		t.Error("a database that is not the history was changed")
	}
	if err := ThinCopy(HistoryFile, copied); err != nil {
		t.Fatal(err)
	}
	thin, _ := os.Stat(copied)
	if thin.Size() > whole.Size()/4 {
		t.Errorf("the copy is %d bytes of %d", thin.Size(), whole.Size())
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(copied + suffix); err == nil {
			t.Errorf("%s was left beside the copy", HistoryFile+suffix)
		}
	}
	if got := count(m.db, samples); got != before {
		t.Errorf("the history in use has %d samples of %d", got, before)
	}

	// A monitor over the copy, as after a restore.
	again, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	again.SetClock(c.now)
	if got := count(again.db, samples); got != want {
		t.Errorf("%d samples in the copy, want one for each device and minute: %d", got, want)
	}
	// Each is its minute's first.
	rows, err := m.db.Query("SELECT device, min(at) FROM samples GROUP BY device, at / 60000000000")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var device string
		var at int64
		if err := rows.Scan(&device, &at); err != nil {
			t.Fatal(err)
		}
		var n int
		again.db.QueryRow("SELECT count(*) FROM samples WHERE device=? AND at=?", device, at).Scan(&n)
		if n != 1 {
			t.Fatalf("the copy has %d samples of %s at %d, its minute's first", n, device, at)
		}
	}
	if alerts := again.Alerts(); len(alerts) != 1 || alerts[0].Message != "kept" {
		t.Errorf("alerts in the copy: %+v", alerts)
	}
	if n := count(again.db, "SELECT count(*) FROM notices"); n != 1 {
		t.Errorf("%d notices in the copy", n)
	}
	if n := count(again.db, "SELECT count(*) FROM seen"); n != 1 {
		t.Errorf("%d devices seen in the copy", n)
	}
	if hist, err := again.History("dA", c.now().Add(-time.Hour)); err != nil || len(hist) != want/devices || hist[0].AppVersion != "2.1.0" {
		t.Errorf("history of a device from the copy: %d samples, %v", len(hist), err)
	}
	c.advance(2 * time.Hour)
	again.Compact()
	if got := count(again.db, samples); got != want {
		t.Errorf("%d samples after the monitor thinned the copy again, want %d", got, want)
	}
}
