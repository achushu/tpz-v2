package gateway

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tpz/internal/backup"
	"tpz/internal/domain"
	"tpz/internal/domain/domaintest"
	"tpz/internal/folder"
	"tpz/internal/health"
)

// TestBackupsAndFirstStartRestoreMoveACompetition (17.5, 17.6, 2.12): the
// organizer sets a backup location and interval, the server's tick writes
// backups there while the competition runs, an on-demand backup writes at
// once; a fresh server at first start takes the backup in place and the
// competition continues there — same log, same seats, same organizer
// account — and a server that already holds a competition refuses.
func TestBackupsAndFirstStartRestoreMoveACompetition(t *testing.T) {
	ts := newTestServer(t)
	ts.g.Backups = backup.New(ts.Store)
	now := time.Now()
	ts.g.Backups.SetClock(func() time.Time { return now })
	dir := filepath.Join(t.TempDir(), "backups")
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}

	// A location that was emptied: the readiness item warns, an on-demand backup
	// is refused.
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{backup.SettingLocation: ""}})
	ts.g.Checks = health.DefaultServerChecks{Location: ts.Store.Location(), Backups: ts.g.Backups, Addresses: ts.served}
	var rep health.Report
	org.getJSON("/api/ops/readiness", &rep)
	if item := find(rep.Items, "backup"); item == nil || item.Verdict != health.Warn {
		t.Errorf("backup item without a location: %+v", item)
	}
	if code, _ := org.do("POST", "/api/backup", ""); code != 400 {
		t.Errorf("on demand without a location: %d", code)
	}
	// The settings turn backups on; the tick writes one when due.
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{backup.SettingLocation: dir, backup.SettingInterval: 10.0}})
	ts.g.Tick()
	now = now.Add(10 * time.Minute)
	ts.g.Tick()
	ts.g.Backups.Wait()
	var st backup.Status
	org.getJSON("/api/backup", &st)
	if st.Last == nil || !st.Last.Scheduled || st.Config.Location != dir {
		t.Fatalf("status after a due tick: %+v", st)
	}
	// Work continues; an on-demand backup carries it.
	next := domain.RingNext{}
	next.Ring = ts.ring
	ts.Do(ts.headActor(), &next)
	ts.publishCurrent(ts.entries[0], "8.00", "8.50", "8.50", "8.50", "9.00")
	code, body := org.do("POST", "/api/backup", "")
	var rec backup.Record
	json.Unmarshal(body, &rec)
	lastSeq, _ := ts.Store.LastSeq(ctx)
	if code != 200 || rec.LastSeq != lastSeq || !strings.Contains(rec.Path, "-manual") {
		t.Fatalf("on demand %d %s", code, body)
	}
	org.getJSON("/api/ops/readiness", &rep)
	if item := find(rep.Items, "backup"); item == nil || item.Verdict != health.Pass {
		t.Errorf("backup item with backups: %+v", item)
	}
	wantEntries, _ := ts.Store.Entries(ctx, 0, 0)

	// ---- the replacement machine: a fresh location, first start ----
	w2 := domaintest.New(t, nil)
	s2, m2 := w2.Store, w2.Model
	mon2, _ := health.Open(w2.Dir, nil)
	g2 := New(s2, m2, mon2)
	g2.AllowInsecureOrigins = true
	g2.Logf = func(format string, args ...any) { t.Logf(format, args...) }
	restarted := 0
	g2.OnRestore = func() { restarted++ }
	srv2 := newHTTP(t, g2)
	anon2 := &httpClient{t: t, base: srv2, token: ""}
	t.Cleanup(func() { mon2.Close() })
	var fs map[string]bool
	anon2.getJSON("/api/first-start", &fs)
	if !fs["first_start"] {
		t.Fatal("not at first start")
	}
	// A damaged upload is refused and the server stays at first start.
	if code, body := upload(t, srv2, "/api/restore", []byte("not a zip")); code != 400 {
		t.Errorf("damaged upload %d %s", code, body)
	}
	archive, _ := os.ReadFile(rec.Path)
	code, body = upload(t, srv2, "/api/restore", archive)
	if code != 200 || !strings.Contains(string(body), `"competition":"Lakeside Open"`) || restarted != 1 {
		t.Fatalf("restore %d %s (restarted %d)", code, body, restarted)
	}
	// The log is the backup's, entry for entry; the state verifies.
	got, _ := s2.Entries(ctx, 0, 0)
	if len(got) != len(wantEntries) {
		t.Fatalf("%d entries restored, want %d", len(got), len(wantEntries))
	}
	for i := range got {
		if got[i].Seq != wantEntries[i].Seq || string(got[i].Payload) != string(wantEntries[i].Payload) || got[i].Actor != wantEntries[i].Actor || !got[i].Stamp.Wall.Equal(wantEntries[i].Stamp.Wall) {
			t.Errorf("entry %d differs: %+v / %+v", i, got[i], wantEntries[i])
		}
	}
	if err := s2.Verify(ctx); err != nil {
		t.Error(err)
	}
	// The organizer account came with it; the first-start page is gone.
	anon2.getJSON("/api/first-start", &fs)
	if fs["first_start"] {
		t.Error("still at first start after the restore")
	}
	code, body = anon2.do("POST", "/api/login", `{"name":"organizer","password":"correct horse battery"}`)
	if code != 200 {
		t.Fatalf("login on the replacement %d %s", code, body)
	}
	var login map[string]string
	json.Unmarshal(body, &login)
	org2 := &httpClient{t: t, base: srv2, token: login["session"]}
	// The results and the ring's state are there; the ring continues.
	var rv domain.ResultsView
	org2.getJSON("/api/results", &rv)
	if len(rv.Events) != 1 || len(rv.Events[0].Ranked) != 1 {
		t.Errorf("results on the replacement %+v", rv)
	}
	var seats []domain.Seat
	s2.Read(ctx, func(tx *sql.Tx) error { seats, _ = domain.ListSeats(tx, ts.ring); return nil })
	if len(seats) != 7 || seats[0].Device != ts.seats["Head judge"].Device {
		t.Errorf("seats on the replacement %+v", seats)
	}
	ts2 := &testServer{World: w2, t: t, g: g2, ring: ts.ring, entries: ts.entries, seats: ts.seats}
	next2 := domain.RingNext{}
	next2.Ring, next2.Expect = ts.ring, ts.entries[0]
	ts2.Do(ts2.headActor(), &next2)
	// A second restore is refused: the location holds a competition now.
	if code, _ := upload(t, srv2, "/api/restore", archive); code != 409 {
		t.Errorf("restore over a competition: %d", code)
	}
	// So is a restore into the original, which has log entries.
	if code, _ := upload(t, ts.http.URL, "/api/restore", archive); code != 409 {
		t.Errorf("restore over the original: %d", code)
	}
}

// TestScheduledBackupCarriesTheHistoryThinned (17.5, 19.8): beside a monitor
// that is writing its history, a scheduled backup holds it as one database
// with a sample a minute for each device, and a backup taken on demand holds
// every sample.
func TestScheduledBackupCarriesTheHistoryThinned(t *testing.T) {
	ts := newTestServer(t)
	ts.g.Backups = backup.New(ts.Store)
	ts.g.Backups.Thin = health.ThinCopy // as the server program sets it
	now := time.Now()
	ts.g.Backups.SetClock(func() time.Time { return now })
	dir := filepath.Join(t.TempDir(), "backups")
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{backup.SettingLocation: dir, backup.SettingInterval: 10.0}})
	const beats = 40
	began := time.Now()
	for range beats {
		ts.mon.Heartbeat("tablet-1", 20*time.Millisecond, health.Figures{Visible: true})
	}
	minutes := 1
	if time.Now().Minute() != began.Minute() {
		minutes = 2 // the heartbeats began in one minute and ended in the next
	}
	samples := func(archive string) int {
		t.Helper()
		zr, err := zip.OpenReader(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		n := -1
		for _, f := range zr.File {
			switch f.Name {
			case "devices/health.sqlite":
				rc, _ := f.Open()
				b, _ := io.ReadAll(rc)
				rc.Close()
				copied := filepath.Join(t.TempDir(), "health.sqlite")
				os.WriteFile(copied, b, 0o644)
				db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(copied))
				if err != nil {
					t.Fatal(err)
				}
				if err := db.QueryRow("SELECT count(*) FROM samples WHERE device='tablet-1'").Scan(&n); err != nil {
					t.Errorf("the history in %s: %v", filepath.Base(archive), err)
				}
				db.Close()
			case "devices/health.sqlite-wal", "devices/health.sqlite-shm":
				t.Errorf("%s holds %s", filepath.Base(archive), f.Name)
			}
		}
		return n
	}
	ts.g.Tick()
	now = now.Add(10 * time.Minute)
	ts.g.Tick()
	ts.g.Backups.Wait()
	st := ts.g.Backups.Status()
	if st.Last == nil || !st.Last.Scheduled || st.Last.Warning != "" {
		t.Fatalf("the scheduled backup: %+v", st)
	}
	if n := samples(st.Last.Path); n < 1 || n > minutes {
		t.Errorf("the scheduled backup holds %d samples of a device heard %d times in %d minutes", n, beats, minutes)
	}
	now = now.Add(time.Minute)
	rec, err := ts.g.Backups.Now(ctx)
	if err != nil || rec.Warning != "" {
		t.Fatalf("on demand: %+v %v", rec, err)
	}
	if n := samples(rec.Path); n != beats {
		t.Errorf("the backup taken on demand holds %d samples of %d", n, beats)
	}
}

// TestAFailingScheduleRaisesOneAlert (17.5, 19.5): a scheduled backup that
// fails raises an alert, one however many times it is tried again, and the
// first backup written clears it.
func TestAFailingScheduleRaisesOneAlert(t *testing.T) {
	ts := newTestServer(t)
	ts.g.Backups = backup.New(ts.Store)
	now := time.Now()
	ts.g.Backups.SetClock(func() time.Time { return now })
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, []byte("x"), 0o644)
	dir := filepath.Join(blocker, "sub")
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{backup.SettingLocation: dir, backup.SettingInterval: 10.0}})
	alerts := func() (open, cleared int) {
		for _, a := range ts.mon.Alerts() {
			switch {
			case a.Kind != "backup":
			case a.Cleared == nil:
				open++
				if !strings.Contains(a.Message, dir) || a.Remedy == "" {
					t.Errorf("the alert: %+v", a)
				}
			default:
				cleared++
			}
		}
		return
	}
	// tick is a tick of the server, the backup it started, and the tick after.
	tick := func() {
		ts.g.Tick()
		ts.g.Backups.Wait()
		ts.g.Tick()
		ts.g.Backups.Wait()
	}
	tick()
	if open, _ := alerts(); open != 0 {
		t.Fatal("an alert before any backup was due")
	}
	for range 12 { // the first failure and those of the hour after it
		now = now.Add(10 * time.Minute)
		tick()
	}
	if n, _, _ := ts.g.Backups.Failing(); n < 3 {
		t.Fatalf("%d failures counted", n)
	}
	if open, cleared := alerts(); open != 1 || cleared != 0 {
		t.Fatalf("%d open and %d cleared alerts of a failing schedule, want one open", open, cleared)
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	now = now.Add(10 * time.Minute)
	tick()
	if open, cleared := alerts(); open != 0 || cleared != 1 {
		t.Errorf("%d open and %d cleared alerts after a backup was written", open, cleared)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*.zip")); len(files) != 1 {
		t.Errorf("backups written: %v", files)
	}
}

// TestBackupsAreOnUnlessTheLocationIsEmptied (17.5, 19.11): with no location
// set the backups go beside the competition's folder, under its name; the
// status gives that folder whatever is set, and the readiness item passes.
// Setting a location and taking the setting away again leads back to it.
func TestBackupsAreOnUnlessTheLocationIsEmptied(t *testing.T) {
	ts := newTestServer(t)
	ts.g.Backups = backup.New(ts.Store)
	now := time.Now()
	ts.g.Backups.SetClock(func() time.Time { return now })
	ts.g.Checks = health.DefaultServerChecks{Location: ts.Store.Location(), Backups: ts.g.Backups, Addresses: ts.served}
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	beside := filepath.Join(filepath.Dir(ts.Store.Location()), "backups")
	status := func() (st backup.Status) { t.Helper(); ts.g.Tick(); org.getJSON("/api/backup", &st); return }
	st := status()
	if st.Config.Location != beside || st.DefaultLocation != beside || st.Config.Keep != 48 {
		t.Fatalf("with no location set: %+v, want %s", st, beside)
	}
	now = now.Add(15 * time.Minute)
	ts.g.Tick()
	ts.g.Backups.Wait()
	if st = status(); st.Last == nil || filepath.Dir(st.Last.Path) != beside || !strings.HasPrefix(filepath.Base(st.Last.Path), "Lakeside_Open-competition-log-") {
		t.Fatalf("the first scheduled backup: %+v", st)
	}
	var rep health.Report
	org.getJSON("/api/ops/readiness", &rep)
	if item := find(rep.Items, "backup"); item == nil || item.Verdict != health.Pass {
		t.Errorf("backup item with the default: %+v", item)
	}
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{backup.SettingLocation: ""}})
	if st = status(); st.Config.Location != "" || st.DefaultLocation != beside || st.NextDue != nil {
		t.Errorf("emptied: %+v", st)
	}
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{backup.SettingLocation: nil}})
	if st = status(); st.Config.Location != beside {
		t.Errorf("with the setting taken away: %+v", st)
	}
}

// TestACompleteBackupIsNamedForItsCompetition (17.5, 2.12): the export is
// offered under the name a backup would have, in any script.
func TestACompleteBackupIsNamedForItsCompetition(t *testing.T) {
	ts := newTestServer(t)
	name := "湖边 Open"
	ts.Do(organizer, &domain.CompetitionUpdate{Name: &name})
	req, _ := http.NewRequest("GET", ts.http.URL+"/api/export/log", nil)
	req.Header.Set("Authorization", "Bearer "+ts.organizerToken())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	if err != nil || !strings.HasPrefix(params["filename"], "湖边_Open-competition-log-") {
		t.Errorf("%q: %v %v", resp.Header.Get("Content-Disposition"), params, err)
	}
}

func find(items []health.Item, subject string) *health.Item {
	for i := range items {
		if items[i].Subject == subject && items[i].Ring == "" {
			return &items[i]
		}
	}
	return nil
}

func upload(t *testing.T, base, path string, body []byte) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest("POST", base+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/zip")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// newHTTP serves a gateway for a test and returns its base URL.
func newHTTP(t *testing.T, g *Server) string {
	t.Helper()
	srv := httptest.NewServer(g.Handler())
	g.SetAddress(srv.URL)
	t.Cleanup(func() { g.Close(); srv.Close() })
	return srv.URL
}

// TestTheOrganizerBrowsesTheServersFolders (17.5): the signed-in organizer
// sees the folders of the server, to choose the backup location from, and
// nobody else does.
func TestTheOrganizerBrowsesTheServersFolders(t *testing.T) {
	ts := newTestServer(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "backups"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := "/api/folders?path=" + url.QueryEscape(dir)
	if code, _ := (&httpClient{t: t, base: ts.http.URL}).do("GET", path, ""); code != http.StatusUnauthorized {
		t.Errorf("without a session: %d", code)
	}
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	var l folder.Listing
	if code := org.getJSON(path, &l); code != 200 || l.Path != dir || len(l.Folders) != 1 || l.Folders[0].Name != "backups" {
		t.Errorf("listing %d %+v", code, l)
	}
	if code, body := org.do("GET", path+"-missing", ""); code != 400 || !strings.Contains(string(body), "error") {
		t.Errorf("a missing folder: %d %s", code, body)
	}
}
