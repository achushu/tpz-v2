package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
	"tpz/internal/update"
	"tpz/internal/update/updatetest"
)

var built = time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)

// competitionIn makes a competition location with n accepted commands.
func competitionIn(t *testing.T, location string, n int) {
	t.Helper()
	m := domain.New(nil, nil)
	s, err := store.Open(location, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	last, _ := s.LastSeq(context.Background())
	for i := 0; i < n; i++ {
		var c domain.Command = &domain.CompetitionCreate{Name: "Lakeside Open"}
		if last > 0 || i > 0 {
			name := fmt.Sprint("Lakeside Open ", last+int64(i))
			c = &domain.CompetitionUpdate{Name: &name}
		}
		req := domain.Request{ID: fmt.Sprint("test/", last+int64(i)), Actor: store.Actor{Kind: store.ActorUser, ID: "organizer"}}
		if _, err := m.Do(context.Background(), s, req, c); err != nil {
			t.Fatal(err)
		}
	}
}

// setFormat rewrites a location's store format, as a version with another
// format would have left it.
func setFormat(t *testing.T, location string, format int) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(location, store.DatabaseFile)))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE meta SET value=? WHERE key='format_version'", fmt.Sprint(format)); err != nil {
		t.Fatal(err)
	}
}

func installed(t *testing.T, install string) string {
	t.Helper()
	m, err := update.Installed(install)
	if err != nil {
		t.Fatal(err)
	}
	return m.Version
}

// TestUpdateAndTheCompetition (1.10): what applying and going back do about
// the competition's store. A program that reads an older format is refused
// with nothing changed; before a program that converts the store, or does
// not say, the database is copied; going back restores that copy while
// nothing was accepted since, and is refused once something was.
func TestUpdateAndTheCompetition(t *testing.T) {
	setup := func(t *testing.T) (install, location string) {
		install = filepath.Join(t.TempDir(), "install")
		files := map[string][]byte{updatetest.Program: []byte("program one")}
		m := updatetest.Manifest("v1", built.Add(-24*time.Hour), files)
		m.StoreFormat = store.FormatVersion
		updatetest.Dir(t, install, m, files)
		location = filepath.Join(install, "competition")
		competitionIn(t, location, 3)
		return install, location
	}
	open := func(t *testing.T, format int) *update.Package {
		files := map[string][]byte{updatetest.Program: []byte("program two")}
		m := updatetest.Manifest("v2", built, files)
		m.StoreFormat = format
		p, err := update.Open(updatetest.Zip(t, filepath.Join(t.TempDir(), "p.zip"), m, files))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { p.Close() })
		return p
	}

	t.Run("older format refused", func(t *testing.T) {
		install, location := setup(t)
		_, err := applyUpdate(open(t, store.FormatVersion-1), install, location)
		if err == nil || !strings.Contains(err.Error(), "cannot open the competition") {
			t.Fatalf("applied: %v", err)
		}
		if installed(t, install) != "v1" {
			t.Error("the installation changed")
		}
		if j, _ := update.Previous(install); j != nil {
			t.Error("a previous version is kept after a refusal")
		}
	})

	t.Run("same format", func(t *testing.T) {
		install, location := setup(t)
		j, err := applyUpdate(open(t, store.FormatVersion), install, location)
		if err != nil {
			t.Fatal(err)
		}
		if j.Database == nil || j.Database.Copied || j.Database.Format != store.FormatVersion || j.Database.LastSeq != 3 || j.Database.Location != location {
			t.Errorf("journal's database: %+v", j.Database)
		}
		// Work goes on under the new version; going back keeps it all.
		competitionIn(t, location, 2)
		if _, restored, err := rollbackUpdate(install); err != nil || restored {
			t.Fatalf("rollback: restored %v, %v", restored, err)
		}
		if _, seq, _ := store.Peek(location); seq != 5 || installed(t, install) != "v1" {
			t.Errorf("after going back: %d log entries, version %s", seq, installed(t, install))
		}
	})

	for name, format := range map[string]int{"converting format": store.FormatVersion + 1, "unknown format": 0} {
		t.Run(name+", nothing accepted since", func(t *testing.T) {
			install, location := setup(t)
			j, err := applyUpdate(open(t, format), install, location)
			if err != nil {
				t.Fatal(err)
			}
			if j.Database == nil || !j.Database.Copied {
				t.Fatalf("no copy of the database: %+v", j.Database)
			}
			if again, _ := update.Previous(install); again == nil || again.Database == nil || !again.Database.Copied {
				t.Error("the copy is not in the journal on disk")
			}
			// The new version converts the store and stops.
			setFormat(t, location, store.FormatVersion+1)
			if _, err := store.Open(location, domain.New(nil, nil), nil); err == nil {
				t.Fatal("the converted store opens in this format")
			}
			_, restored, err := rollbackUpdate(install)
			if err != nil || !restored {
				t.Fatalf("rollback: restored %v, %v", restored, err)
			}
			if format, seq, _ := store.Peek(location); format != store.FormatVersion || seq != 3 {
				t.Errorf("the restored store: format %d, %d entries", format, seq)
			}
			s, err := store.Open(location, domain.New(nil, nil), nil)
			if err != nil {
				t.Fatalf("the restored store does not open: %v", err)
			}
			if err := s.Verify(context.Background()); err != nil {
				t.Error(err)
			}
			s.Close()
			if installed(t, install) != "v1" {
				t.Error("the previous version is not back")
			}
		})
	}

	t.Run("converting format, commands accepted since", func(t *testing.T) {
		install, location := setup(t)
		if _, err := applyUpdate(open(t, store.FormatVersion+1), install, location); err != nil {
			t.Fatal(err)
		}
		competitionIn(t, location, 2) // accepted under the new version
		setFormat(t, location, store.FormatVersion+1)
		_, _, err := rollbackUpdate(install)
		if err == nil || !strings.Contains(err.Error(), "2 commands have been accepted since") {
			t.Fatalf("rollback: %v", err)
		}
		if installed(t, install) != "v2" {
			t.Error("the new version was taken away although only it can open the competition")
		}
		if format, seq, _ := store.Peek(location); format != store.FormatVersion+1 || seq != 5 {
			t.Errorf("the store after a refused rollback: format %d, %d entries", format, seq)
		}
	})

	t.Run("no competition", func(t *testing.T) {
		install, _ := setup(t)
		j, err := applyUpdate(open(t, store.FormatVersion+1), install, filepath.Join(install, "elsewhere"))
		if err != nil || j.Database != nil {
			t.Fatalf("journal %+v, %v", j, err)
		}
		if _, err := os.Stat(filepath.Join(install, "elsewhere")); err == nil {
			t.Error("a location was created")
		}
	})

	t.Run("a package that writes into the competition", func(t *testing.T) {
		install, location := setup(t)
		files := map[string][]byte{updatetest.Program: []byte("program two"), "competition/" + store.DatabaseFile: []byte("not a database")}
		m := updatetest.Manifest("v2", built, files)
		p, err := update.Open(updatetest.Zip(t, filepath.Join(t.TempDir(), "p.zip"), m, files))
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		if _, err := applyUpdate(p, install, location); err == nil || !strings.Contains(err.Error(), "holds a competition") {
			t.Fatalf("applied: %v", err)
		}
		if _, seq, err := store.Peek(location); err != nil || seq != 3 {
			t.Errorf("the competition after the refusal: %d entries, %v", seq, err)
		}
	})
}

func TestProbeURL(t *testing.T) {
	for addr, want := range map[string]string{
		"[::]:8080":         "http://127.0.0.1:8080/api/address",
		"0.0.0.0:8080":      "http://127.0.0.1:8080/api/address",
		"192.168.1.20:8080": "http://192.168.1.20:8080/api/address",
		"127.0.0.1:18777":   "http://127.0.0.1:18777/api/address",
		"nonsense":          "",
	} {
		if got := probeURL("http", addr); got != want {
			t.Errorf("%s: %q, want %q", addr, got, want)
		}
	}
}

// ---- the whole thing, with real programs ----

// buildProgram builds this program with a version stamped in.
func buildProgram(t *testing.T, version string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), update.ProgramName(runtime.GOOS))
	cmd := exec.Command("go", "build", "-ldflags", "-X main.Version="+version, "-o", out, ".")
	if o, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building %s: %v\n%s", version, err, o)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// server is a running installation in a test.
type server struct {
	t       *testing.T
	install string
	base    string
	cmd     *exec.Cmd
	out     *bytes.Buffer
	token   string
}

func startServer(t *testing.T, install string) *server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	s := &server{t: t, install: install, base: "http://" + addr, out: &bytes.Buffer{}}
	// A relative location, as "tpz serve" has by default: the hand-over must
	// start the next version in the same working folder.
	s.cmd = exec.Command(filepath.Join(install, updatetest.Program), "serve", "-location", "competition", "-listen", addr, "-feed-listen", "off", "-no-qr", "-no-open")
	s.cmd.Dir = install
	s.cmd.Stdout, s.cmd.Stderr = s.out, s.out
	if err := s.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stop)
	return s
}

// stop ends the server: the process that serves now, which after a
// hand-over is not the one the test started, and then that one, which ends
// when the one it waits for does.
func (s *server) stop() {
	if s.cmd == nil {
		return
	}
	if st, _ := update.ReadStatus(s.install); st != nil && st.PID != 0 && st.PID != s.cmd.Process.Pid {
		if p, err := os.FindProcess(st.PID); err == nil {
			p.Kill()
		}
		done := make(chan struct{})
		go func() { s.cmd.Wait(); close(done) }()
		select {
		case <-done:
			s.cmd = nil
			return
		case <-time.After(10 * time.Second):
		}
	}
	s.cmd.Process.Kill()
	s.cmd.Wait()
	s.cmd = nil
}

func (s *server) request(method, path, contentType string, body []byte) (int, []byte, error) {
	req, _ := http.NewRequest(method, s.base+path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, nil
}

func (s *server) json(method, path string, in, out any) int {
	s.t.Helper()
	var body []byte
	if in != nil {
		body, _ = json.Marshal(in)
	}
	code, b, err := s.request(method, path, "application/json", body)
	if err != nil {
		s.t.Fatalf("%s %s: %v\n%s", method, path, err, s.out)
	}
	if out != nil {
		json.Unmarshal(b, out)
	}
	return code
}

// version waits until the server answers and returns the version serving.
func (s *server) version(want string) string {
	s.t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		if code, b, err := s.request("GET", "/api/address", "", nil); err == nil && code == 200 {
			var a struct {
				Version string `json:"version"`
			}
			json.Unmarshal(b, &a)
			if got = a.Version; got == want {
				return got
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	s.t.Fatalf("version %q is not serving (last seen %q)\n%s", want, got, s.out)
	return got
}

type updateInfo struct {
	Available bool           `json:"available"`
	Local     bool           `json:"local"`
	Version   string         `json:"version"`
	Previous  string         `json:"previous"`
	Last      *update.Status `json:"last"`
}

// outcome waits for the outcome of an update asked for at since.
func (s *server) outcome(since time.Time) updateInfo {
	s.t.Helper()
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		code, b, err := s.request("GET", "/api/update", "", nil)
		var info updateInfo
		if err == nil && code == 200 && json.Unmarshal(b, &info) == nil && info.Last != nil && info.Last.At.After(since.Add(-2*time.Second)) {
			return info
		}
		time.Sleep(200 * time.Millisecond)
	}
	s.t.Fatalf("no outcome of the update\n%s", s.out)
	return updateInfo{}
}

func fileIs(t *testing.T, path string, want []byte, what string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s is not %s (%v)", path, what, err)
	}
}

// TestUpdateARunningServer (1.8–1.10, 17.2, 17.3; design §14) builds two
// versions of the program and takes an installation of the first through
// everything updating does:
//
//   - "tpz update" from the unpacked package is refused while the server
//     runs (where the platform can tell);
//   - the organizer's upload and confirmation make the running server stop,
//     install the second version and start it on the same address, in the
//     same working folder, with the competition and the session intact;
//   - "tpz update -rollback" puts the first version back;
//   - "tpz update <installation>" applies the package with the server
//     stopped;
//   - a package whose program cannot start is installed, found not to
//     serve, and taken out again, and the version before serves once more.
func TestUpdateARunningServer(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the program twice and restarts it")
	}
	one, two := buildProgram(t, "v-test-1"), buildProgram(t, "v-test-2")
	if bytes.Equal(one, two) {
		t.Fatal("the two versions built the same program")
	}
	program := updatetest.Program
	install := filepath.Join(t.TempDir(), "install")
	oldFiles := map[string][]byte{program: one, "docs/guide.md": []byte("guide one"), "docs/dropped.md": []byte("dropped")}
	oldManifest := updatetest.Manifest("v-test-1", built.Add(-24*time.Hour), oldFiles)
	oldManifest.StoreFormat = store.FormatVersion
	updatetest.Dir(t, install, oldManifest, oldFiles)

	newFiles := map[string][]byte{program: two, "docs/guide.md": []byte("guide two"), "docs/added.md": []byte("added")}
	newManifest := updatetest.Manifest("v-test-2", built, newFiles)
	newManifest.StoreFormat = store.FormatVersion
	pkg := filepath.Join(t.TempDir(), "tpz-update")
	updatetest.Dir(t, pkg, newManifest, newFiles)
	zipped, err := os.ReadFile(updatetest.Zip(t, filepath.Join(t.TempDir(), "update.zip"), newManifest, newFiles))
	if err != nil {
		t.Fatal(err)
	}
	run := func(exe string, args ...string) (string, error) {
		o, err := exec.Command(exe, args...).CombinedOutput()
		return string(o), err
	}

	// ---- the first version serves; the organizer signs in ----
	s := startServer(t, install)
	s.version("v-test-1")
	account := map[string]string{"name": "organizer", "password": "correct horse battery"}
	if code := s.json("POST", "/api/first-start", account, nil); code != 200 {
		t.Fatalf("first start: %d", code)
	}
	var login struct {
		Session string `json:"session"`
	}
	if s.json("POST", "/api/login", account, &login); login.Session == "" {
		t.Fatal("no session")
	}
	s.token = login.Session
	var info updateInfo
	if s.json("GET", "/api/update", nil, &info); !info.Available || !info.Local || info.Version != "v-test-1" {
		t.Fatalf("update status of a served installation: %+v", info)
	}

	// The command line refuses while the server runs.
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		if out, err := run(filepath.Join(pkg, program), "update", install); err == nil || !strings.Contains(out, "stop it first") {
			t.Errorf("tpz update under a running server: %v\n%s", err, out)
		}
		fileIs(t, filepath.Join(install, program), one, "the first version")
	}

	// ---- the organizer's update ----
	code, body, err := s.request("POST", "/api/update/package", "application/zip", zipped)
	var preview struct {
		Digest   string `json:"digest"`
		From, To string
		Replaced []string `json:"replaced"`
		Added    []string `json:"added"`
		Removed  []string `json:"removed"`
		Refused  string   `json:"refused"`
	}
	json.Unmarshal(body, &preview)
	if err != nil || code != 200 || preview.To != "v-test-2" || preview.From != "v-test-1" || preview.Refused != "" ||
		len(preview.Replaced) != 2 || len(preview.Added) != 1 || len(preview.Removed) != 1 {
		t.Fatalf("preview: %d %v %s", code, err, body)
	}
	asked := time.Now()
	if code := s.json("POST", "/api/update/apply", map[string]any{"digest": preview.Digest}, nil); code != 200 {
		t.Fatalf("apply: %d\n%s", code, s.out)
	}
	s.version("v-test-2")
	info = s.outcome(asked)
	if info.Last.Outcome != update.Updated || info.Last.From != "v-test-1" || info.Last.To != "v-test-2" || info.Last.PID == 0 || info.Previous != "v-test-1" || info.Version != "v-test-2" {
		t.Errorf("outcome: %+v %+v", info, info.Last)
	}
	// The session was made under the first version: the competition's store
	// came through, and so did the relative location.
	if code := s.json("GET", "/api/session", nil, nil); code != 200 {
		t.Errorf("the session after the update: %d", code)
	}
	if _, err := os.Stat(filepath.Join(install, "competition", store.DatabaseFile)); err != nil {
		t.Errorf("the competition is not where it was: %v", err)
	}
	fileIs(t, filepath.Join(install, program), two, "the second version")
	fileIs(t, filepath.Join(install, "docs", "guide.md"), []byte("guide two"), "the second version's")
	fileIs(t, filepath.Join(install, update.StateFolder, "previous", program), one, "the first version, kept")
	if _, err := os.Stat(filepath.Join(install, "docs", "dropped.md")); err == nil {
		t.Error("a file the second version dropped is still there")
	}
	if _, err := os.Stat(update.Staged(install)); err == nil {
		t.Error("the applied package is still waiting")
	}
	if !strings.Contains(s.out.String(), "update: version v-test-2 is installed; starting it") {
		t.Errorf("the server's terminal:\n%s", s.out)
	}
	s.stop()

	// ---- back to the first version, from the command line ----
	if out, err := run(filepath.Join(install, program), "update", "-rollback"); err != nil || !strings.Contains(out, "is back at version v-test-1") {
		t.Fatalf("tpz update -rollback: %v\n%s", err, out)
	}
	fileIs(t, filepath.Join(install, program), one, "the first version")
	fileIs(t, filepath.Join(install, "docs", "dropped.md"), []byte("dropped"), "back")
	if installed(t, install) != "v-test-1" {
		t.Error("the manifest is not the first version's")
	}
	if out, err := run(filepath.Join(install, program), "update", "-rollback"); err == nil || !strings.Contains(out, "no previous version") {
		t.Errorf("a second rollback: %v\n%s", err, out)
	}

	// ---- the package's own program, with the server stopped ----
	if out, err := run(filepath.Join(pkg, program), "update", pkg); err == nil || !strings.Contains(out, "the update package itself") {
		t.Errorf("tpz update onto its own folder: %v\n%s", err, out)
	}
	out, err := run(filepath.Join(pkg, program), "update", install)
	if err != nil || !strings.Contains(out, "is updated from version v-test-1 to v-test-2") || !strings.Contains(out, "is untouched") {
		t.Fatalf("tpz update: %v\n%s", err, out)
	}
	fileIs(t, filepath.Join(install, program), two, "the second version")
	if out, err := run(filepath.Join(pkg, program), "update", "-rollback", install); err != nil {
		t.Fatalf("tpz update -rollback <installation>: %v\n%s", err, out)
	}
	fileIs(t, filepath.Join(install, program), one, "the first version")

	// ---- a version that does not start ----
	brokenFiles := map[string][]byte{program: []byte("this is not a program"), "docs/guide.md": []byte("guide three")}
	brokenManifest := updatetest.Manifest("v-test-3", built.Add(time.Hour), brokenFiles)
	brokenManifest.StoreFormat = store.FormatVersion
	broken, err := os.ReadFile(updatetest.Zip(t, filepath.Join(t.TempDir(), "broken.zip"), brokenManifest, brokenFiles))
	if err != nil {
		t.Fatal(err)
	}
	s = startServer(t, install)
	s.token = login.Session
	s.version("v-test-1")
	code, body, err = s.request("POST", "/api/update/package", "application/zip", broken)
	json.Unmarshal(body, &preview)
	if err != nil || code != 200 || preview.To != "v-test-3" {
		t.Fatalf("preview of the broken version: %d %v %s", code, err, body)
	}
	asked = time.Now()
	if code := s.json("POST", "/api/update/apply", map[string]any{"digest": preview.Digest}, nil); code != 200 {
		t.Fatalf("apply: %d\n%s", code, s.out)
	}
	info = s.outcome(asked)
	if info.Last.Outcome != update.RolledBack || info.Last.To != "v-test-3" || !strings.Contains(info.Last.Detail, "did not start") || info.Version != "v-test-1" || info.Previous != "" {
		t.Errorf("outcome of the broken version: %+v %+v", info, info.Last)
	}
	s.version("v-test-1")
	if code := s.json("GET", "/api/session", nil, nil); code != 200 {
		t.Errorf("the session after the rollback: %d", code)
	}
	fileIs(t, filepath.Join(install, program), one, "the first version")
	fileIs(t, filepath.Join(install, "docs", "guide.md"), []byte("guide one"), "the first version's")
	if installed(t, install) != "v-test-1" {
		t.Error("the manifest is not the first version's")
	}
	s.stop()
}
