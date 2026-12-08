package gateway

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tpz/internal/backup"
	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/store"
)

// TestBackupsAndFirstStartRestoreMoveACompetition (17.5, 17.6, 2.12): the
// organizer sets a backup location and interval, the server's tick writes
// backups there while the competition runs, an on-demand backup writes at
// once; a fresh server at first start takes the backup in place and the
// competition continues there — same log, same seats, same organizer
// account — and a server that already holds a competition refuses.
func TestBackupsAndFirstStartRestoreMoveACompetition(t *testing.T) {
	ts := newTestServer(t)
	ts.g.Backups = backup.New(ts.s)
	now := time.Now()
	ts.g.Backups.SetClock(func() time.Time { return now })
	dir := filepath.Join(t.TempDir(), "backups")
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}

	// No location: the readiness item warns, an on-demand backup is refused.
	ts.g.Checks = health.DefaultServerChecks{Location: ts.s.Location(), Backups: ts.g.Backups, Address: ts.http.URL}
	var rep health.Report
	org.getJSON("/api/ops/readiness", &rep)
	if item := find(rep.Items, "backup"); item == nil || item.Verdict != health.Warn {
		t.Errorf("backup item without a location: %+v", item)
	}
	if code, _ := org.do("POST", "/api/backup", ""); code != 400 {
		t.Errorf("on demand without a location: %d", code)
	}
	// The settings turn backups on; the tick writes one when due.
	ts.do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{backup.SettingLocation: dir, backup.SettingInterval: 10.0}})
	ts.g.Tick()
	now = now.Add(10 * time.Minute)
	ts.g.Tick()
	var st backup.Status
	org.getJSON("/api/backup", &st)
	if st.Last == nil || !st.Last.Scheduled || st.Config.Location != dir {
		t.Fatalf("status after a due tick: %+v", st)
	}
	// Work continues; an on-demand backup carries it.
	next := domain.RingNext{}
	next.Ring = ts.ring
	ts.do(ts.headActor(), &next)
	ts.publishCurrent(ts.entries[0], "8.00", "8.50", "8.50", "8.50", "9.00")
	code, body := org.do("POST", "/api/backup", "")
	var rec backup.Record
	json.Unmarshal(body, &rec)
	lastSeq, _ := ts.s.LastSeq(ctx)
	if code != 200 || rec.LastSeq != lastSeq || !strings.Contains(rec.Path, "-manual") {
		t.Fatalf("on demand %d %s", code, body)
	}
	org.getJSON("/api/ops/readiness", &rep)
	if item := find(rep.Items, "backup"); item == nil || item.Verdict != health.Pass {
		t.Errorf("backup item with backups: %+v", item)
	}
	wantEntries, _ := ts.s.Entries(ctx, 0, 0)

	// ---- the replacement machine: a fresh location, first start ----
	dir2 := t.TempDir()
	m2 := domain.New(nil, &domain.Counter{})
	s2, err := store.Open(dir2, m2, nil)
	if err != nil {
		t.Fatal(err)
	}
	mon2, _ := health.Open(dir2, nil)
	g2 := New(s2, m2, mon2)
	g2.AllowInsecureOrigins = true
	g2.Logf = func(format string, args ...any) { t.Logf(format, args...) }
	restarted := 0
	g2.OnRestore = func() { restarted++ }
	srv2 := newHTTP(t, g2)
	anon2 := &httpClient{t: t, base: srv2, token: ""}
	t.Cleanup(func() { mon2.Close(); s2.Close() })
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
	ts2 := &testServer{t: t, s: s2, m: m2, g: g2, ring: ts.ring, entries: ts.entries, seats: ts.seats}
	ts2.n = 500
	next2 := domain.RingNext{}
	next2.Ring, next2.Expect = ts.ring, ts.entries[0]
	ts2.do(ts2.headActor(), &next2)
	// A second restore is refused: the location holds a competition now.
	if code, _ := upload(t, srv2, "/api/restore", archive); code != 409 {
		t.Errorf("restore over a competition: %d", code)
	}
	// So is a restore into the original, which has log entries.
	if code, _ := upload(t, ts.http.URL, "/api/restore", archive); code != 409 {
		t.Errorf("restore over the original: %d", code)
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
	g.Address = srv.URL
	t.Cleanup(srv.Close)
	return srv.URL
}
