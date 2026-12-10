package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
	"tpz/internal/update"
	"tpz/internal/update/updatetest"
)

// sendPackage uploads an update package as a signed-in organizer.
func sendPackage(t *testing.T, base, token string, body []byte) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest("POST", base+"/api/update/package", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/zip")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// TestUpdateFromTheOrganizerApplication (1.8–1.10, 21.7): the organizer
// uploads an update package; the server verifies it in full, says what it
// would change and hands it to the program only on a confirmation that
// names the package shown — a second one when a routine is being judged.
// A damaged package, a program that cannot open the competition, a request
// from another machine and one that is not signed in are refused, and a
// program that does not run from an installation offers no update at all.
func TestUpdateFromTheOrganizerApplication(t *testing.T) {
	ts := newTestServer(t)
	token := ts.organizerToken()
	org := &httpClient{t: t, base: ts.http.URL, token: token}
	built := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	newFiles := map[string][]byte{updatetest.Program: []byte("program two"), "docs/guide.md": []byte("guide two"), "docs/added.md": []byte("added")}
	pack := func(change func(m *update.Manifest, files map[string][]byte)) []byte {
		t.Helper()
		files := map[string][]byte{}
		for k, v := range newFiles {
			files[k] = v
		}
		m := updatetest.Manifest("v2", built, files)
		m.StoreFormat = store.FormatVersion
		if change != nil {
			change(&m, files)
		}
		b, err := os.ReadFile(updatetest.Zip(t, filepath.Join(t.TempDir(), "update.zip"), m, files))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	// A program built in a source checkout: nothing to update.
	var st updateStatus
	if code := org.getJSON("/api/update", &st); code != 200 || st.Available || !st.Local {
		t.Fatalf("status without an installation: %d %+v", code, st)
	}
	if code, body := sendPackage(t, ts.http.URL, token, pack(nil)); code != 409 || !strings.Contains(string(body), "install package") {
		t.Errorf("a package without an installation: %d %s", code, body)
	}

	// The same server, running from an installation at version one.
	install := filepath.Join(t.TempDir(), "install")
	oldFiles := map[string][]byte{updatetest.Program: []byte("program one"), "docs/guide.md": []byte("guide one")}
	updatetest.Dir(t, install, updatetest.Manifest("v1", built.Add(-24*time.Hour), oldFiles), oldFiles)
	var handed []string
	ts.g.Install, ts.g.Version = install, "v1"
	ts.g.OnUpdate = func(zip string) { handed = append(handed, zip) }
	if org.getJSON("/api/update", &st); !st.Available || !st.Local || st.Version != "v1" || st.Last != nil || st.Previous != "" {
		t.Fatalf("status of an installation: %+v", st)
	}

	// Not signed in.
	if code, _ := sendPackage(t, ts.http.URL, "", pack(nil)); code != 401 {
		t.Errorf("a package without a session: %d", code)
	}
	// Not a package, and a package with a changed file: refused, not kept.
	if code, body := sendPackage(t, ts.http.URL, token, []byte("not a zip")); code != 400 || !strings.Contains(string(body), "not a zip") {
		t.Errorf("junk: %d %s", code, body)
	}
	code, body := sendPackage(t, ts.http.URL, token, pack(func(m *update.Manifest, files map[string][]byte) {
		files[updatetest.Program] = []byte("another program")
	}))
	if code != 400 || !strings.Contains(string(body), "does not match its checksum") {
		t.Errorf("a changed program: %d %s", code, body)
	}
	if _, err := os.Stat(update.Staged(install)); err == nil {
		t.Error("a refused package was kept")
	}
	if code := org.postJSON("/api/update/apply", map[string]any{"digest": "x"}, nil); code != 409 {
		t.Errorf("apply with nothing waiting: %d", code)
	}

	// A program that reads an older store format than the competition's.
	code, body = sendPackage(t, ts.http.URL, token, pack(func(m *update.Manifest, files map[string][]byte) { m.StoreFormat = store.FormatVersion - 1 }))
	var pv updatePreview
	json.Unmarshal(body, &pv)
	if code != 200 || !strings.Contains(pv.Refused, "cannot open this competition") {
		t.Errorf("an older store format: %d %s", code, body)
	}
	if code := org.postJSON("/api/update/apply", map[string]any{"digest": pv.Digest}, nil); code != 409 || len(handed) != 0 {
		t.Errorf("applying a refused package: %d, handed %v", code, handed)
	}

	// A good package: the preview says what changes; nothing has changed.
	code, body = sendPackage(t, ts.http.URL, token, pack(func(m *update.Manifest, files map[string][]byte) { m.StoreFormat = store.FormatVersion + 1 }))
	pv = updatePreview{}
	if err := json.Unmarshal(body, &pv); err != nil || code != 200 {
		t.Fatalf("preview %d %s", code, body)
	}
	if pv.From != "v1" || pv.To != "v2" || pv.Older || pv.Refused != "" || !pv.Converts || len(pv.Digest) != 64 ||
		strings.Join(pv.Replaced, " ") != "docs/guide.md "+updatetest.Program || strings.Join(pv.Added, " ") != "docs/added.md" || len(pv.Removed) != 0 || len(pv.Judging) != 0 {
		t.Errorf("preview %+v %+v", pv, pv.Plan)
	}
	if b, _ := os.ReadFile(filepath.Join(install, updatetest.Program)); string(b) != "program one" {
		t.Error("the preview changed the installation")
	}
	// The confirmation must name the package shown.
	if code := org.postJSON("/api/update/apply", map[string]any{"digest": strings.Repeat("0", 64)}, nil); code != 409 || len(handed) != 0 {
		t.Errorf("apply naming another package: %d, handed %v", code, handed)
	}

	// A routine is being judged: the ring is named, and a plain
	// confirmation is not enough.
	next := domain.RingNext{}
	next.Ring = ts.ring
	ts.Do(ts.headActor(), &next)
	code, body = sendPackage(t, ts.http.URL, token, pack(nil))
	pv = updatePreview{}
	json.Unmarshal(body, &pv)
	if code != 200 || len(pv.Judging) != 0 || pv.Converts {
		t.Errorf("an entry only called to the floor: %d %+v", code, pv)
	}
	ts.Do(organizer, &domain.ScoreSubmit{Entry: ts.entries[0], Panel: "score", Position: "1", Value: "8.50"})
	var refusal struct {
		Code    string   `json:"code"`
		Judging []string `json:"judging"`
	}
	if code := org.postJSON("/api/update/apply", map[string]any{"digest": pv.Digest}, &refusal); code != 409 || refusal.Code != "judging" || strings.Join(refusal.Judging, ",") != "Ring 1" || len(handed) != 0 {
		t.Errorf("apply while a routine is judged: %d %+v, handed %v", code, refusal, handed)
	}

	// From another machine: the status says so and both steps are refused,
	// whatever the session (21.7).
	remote := func(method, path string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.RemoteAddr = "203.0.113.7:50000"
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		ts.g.Handler().ServeHTTP(rec, req)
		return rec
	}
	if rec := remote("GET", "/api/update", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"local":false`) {
		t.Errorf("status from another machine: %d %s", rec.Code, rec.Body)
	}
	if rec := remote("POST", "/api/update/package", pack(nil)); rec.Code != 403 {
		t.Errorf("a package from another machine: %d %s", rec.Code, rec.Body)
	}
	confirm, _ := json.Marshal(map[string]any{"digest": pv.Digest, "confirm_judging": true})
	if rec := remote("POST", "/api/update/apply", confirm); rec.Code != 403 || len(handed) != 0 {
		t.Errorf("apply from another machine: %d %s, handed %v", rec.Code, rec.Body, handed)
	}

	// Confirmed twice over on the server machine: the package is handed to
	// the program, once.
	var answer struct {
		Restarting bool   `json:"restarting"`
		To         string `json:"to"`
	}
	if code := org.postJSON("/api/update/apply", map[string]any{"digest": pv.Digest, "confirm_judging": true}, &answer); code != 200 || !answer.Restarting || answer.To != "v2" {
		t.Fatalf("apply: %d %+v", code, answer)
	}
	if len(handed) != 1 || handed[0] != update.Staged(install) {
		t.Fatalf("handed to the program: %v", handed)
	}
	if p, err := update.Open(handed[0]); err != nil || p.Version != "v2" {
		t.Errorf("the package handed over: %v", err)
	} else {
		p.Close()
	}
	if code := org.postJSON("/api/update/apply", map[string]any{"digest": pv.Digest, "confirm_judging": true}, nil); code != 409 || len(handed) != 1 {
		t.Errorf("a second apply: %d, handed %v", code, handed)
	}

	// The outcome the program records is what the page is shown.
	update.WriteStatus(install, update.Status{At: built, From: "v1", To: "v2", Outcome: update.RolledBack, Detail: "version v2 did not start"})
	if org.getJSON("/api/update", &st); st.Last == nil || st.Last.Outcome != update.RolledBack || st.Last.To != "v2" {
		t.Errorf("status with an outcome: %+v", st.Last)
	}
}

// TestLocalRemote (21.7): a request is the server machine's own when it
// comes from a loopback address or from one of the machine's addresses.
func TestLocalRemote(t *testing.T) {
	_, lan, _ := net.ParseCIDR("192.168.1.20/24")
	lan.IP = net.ParseIP("192.168.1.20")
	_, v6, _ := net.ParseCIDR("fd00::20/64")
	v6.IP = net.ParseIP("fd00::20")
	own := []net.Addr{lan, v6}
	for remote, want := range map[string]bool{
		"127.0.0.1:5000":           true,
		"[::1]:5000":               true,
		"192.168.1.20:5000":        true,
		"[::ffff:192.168.1.20]:80": true,
		"[fd00::20]:5000":          true,
		"192.168.1.21:5000":        false,
		"[fd00::21]:5000":          false,
		"203.0.113.7:50000":        false,
		"192.168.1.20":             false, // no port: not a connection's address
		"":                         false,
	} {
		if got := localRemote(remote, own); got != want {
			t.Errorf("%q: local %v, want %v", remote, got, want)
		}
	}
}

// TestReloadAfterAVersionChange (1.9, design §6.7): a client that arrives
// with another version of the applications than the server serves is told
// to load them again, once; one with the server's version is not.
func TestReloadAfterAVersionChange(t *testing.T) {
	ts := newTestServer(t)
	ts.g.Version = "v2"

	old := dial(t, ts)
	old.hello("Tablet 1") // the simulated devices run version "test"
	if m := old.expect(MsgNoticeS); m.Notice == nil || m.Notice.Kind != "reload" {
		t.Fatalf("notice to a device on another version: %+v", m.Notice)
	}
	// The same device again, still on the old version: left to the health
	// signal rather than reloaded for ever.
	again := dial(t, ts)
	again.identity = old.identity
	again.hello("Tablet 1")
	again.expectNone(MsgNoticeS, 300*time.Millisecond)

	current := dial(t, ts)
	current.send(Inbound{Type: MsgHello, Label: "Tablet 2", Version: "v2"})
	current.expect(MsgWelcome)
	current.expectNone(MsgNoticeS, 300*time.Millisecond)

	// The organizer's and the display's pages are told as well.
	org := dial(t, ts)
	org.send(Inbound{Type: MsgHello, Session: ts.organizerToken(), Version: "v1"})
	if m := org.expect(MsgNoticeS); m.Notice == nil || m.Notice.Kind != "reload" {
		t.Errorf("notice to the organizer's page: %+v", m.Notice)
	}
	display := dial(t, ts)
	display.send(Inbound{Type: MsgHello, Display: ts.ring, Version: "v1"})
	if m := display.expect(MsgNoticeS); m.Notice == nil || m.Notice.Kind != "reload" {
		t.Errorf("notice to a display: %+v", m.Notice)
	}
}

// TestCloseEndsConnections (design §14): Close ends every connection and
// returns once their handlers have finished, and no connection is accepted
// afterwards.
func TestCloseEndsConnections(t *testing.T) {
	ts := newTestServer(t)
	a, b := dial(t, ts), dial(t, ts)
	a.hello("Tablet 1")
	b.hello("Tablet 2")
	if ts.g.Connections() != 2 {
		t.Fatalf("%d connections", ts.g.Connections())
	}
	ts.g.Close()
	if n := ts.g.Connections(); n != 0 {
		t.Errorf("%d connections after Close", n)
	}
	for _, c := range []*client{a, b} {
		select {
		case _, open := <-c.in:
			for open {
				_, open = <-c.in
			}
		case <-time.After(patience(5 * time.Second)):
			t.Fatal("a client was not disconnected")
		}
	}
	// A device that dials now is turned away at once.
	late := dial(t, ts)
	select {
	case _, open := <-late.in:
		if open {
			t.Error("a message for a connection made after Close")
		}
	case <-time.After(patience(5 * time.Second)):
		t.Error("a connection made after Close stays open")
	}
}
