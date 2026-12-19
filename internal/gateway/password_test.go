package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tpz/internal/auth"
)

// ask sends one request to the server's handler as the host given, with a
// session when token is not empty, and returns the answer with its body.
func (ts *testServer) ask(method, path, remote, token, body string) (*httptest.ResponseRecorder, map[string]any) {
	ts.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = remote
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	ts.g.Handler().ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

// organizerSession signs in once more and connects with the session.
func (ts *testServer) organizerSession() (token string, c *client) {
	ts.t.Helper()
	token = ts.organizerToken()
	c = dial(ts.t, ts)
	c.helloSession(token)
	c.subscribe(ViewManage)
	return token, c
}

// gone waits for the server to have closed a client's connection.
func (c *client) gone() bool {
	c.t.Helper()
	deadline := time.Now().Add(patience(5 * time.Second))
	for time.Now().Before(deadline) {
		c.mu.Lock()
		ended := c.ended
		c.mu.Unlock()
		if ended {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func (ts *testServer) organizers() int {
	return len(ts.connsWhere(func(p peer) bool { return p.organizer }))
}

// TestOrganizerChangesTheirPassword (21.8): a signed-in organizer sets a new
// password by giving the current one. Without a session, with a wrong
// current password or with a weak new one nothing changes. The change ends
// the account's other sessions and closes their connections, leaves the
// session that made it and its connection as they were, and the old
// password signs nobody in afterwards.
func TestOrganizerChangesTheirPassword(t *testing.T) {
	ts := newTestServer(t)
	mine, here := ts.organizerSession()
	theirs, there := ts.organizerSession()
	const laptop = "10.0.0.2:40000"
	change := func(token, current, password string) (*httptest.ResponseRecorder, map[string]any) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"current": current, "password": password})
		return ts.ask("POST", "/api/password", laptop, token, string(body))
	}

	if rec, _ := change("", "correct horse battery", "new password here"); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a session: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := change(mine, "a guess at it", "new password here"); rec.Code != http.StatusForbidden {
		t.Errorf("with a wrong current password: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := change(mine, "correct horse battery", "short"); rec.Code != http.StatusBadRequest {
		t.Errorf("to a weak password: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := ts.ask("GET", "/api/session", laptop, theirs, ""); rec.Code != http.StatusOK || ts.organizers() != 2 {
		t.Fatalf("a change that was refused ended a session: %d, %d organizers connected", rec.Code, ts.organizers())
	}

	rec, out := change(mine, "correct horse battery", "new password here")
	if rec.Code != http.StatusOK || out["ended"] != float64(1) {
		t.Fatalf("the change: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "password here") {
		t.Errorf("the answer carries the password: %s", rec.Body)
	}
	if !there.gone() {
		t.Error("the other session's connection stayed open")
	}
	if rec, _ := ts.ask("GET", "/api/session", laptop, theirs, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("the other session after the change: %d", rec.Code)
	}
	// The session that made the change goes on, with its connection.
	if rec, _ := ts.ask("GET", "/api/session", laptop, mine, ""); rec.Code != http.StatusOK {
		t.Errorf("the session that changed the password: %d", rec.Code)
	}
	ts.g.Tick()
	if n := ts.organizers(); n != 1 {
		t.Errorf("%d organizers connected after the change, want the one that made it", n)
	}
	here.mu.Lock()
	ended := here.ended
	here.mu.Unlock()
	if ended {
		t.Error("the connection of the session that changed the password was closed")
	}

	signIn := func(password string) int {
		body, _ := json.Marshal(map[string]string{"name": "organizer", "password": password})
		rec, _ := ts.ask("POST", "/api/login", "10.0.0.3:40000", "", string(body))
		return rec.Code
	}
	if code := signIn("correct horse battery"); code != http.StatusUnauthorized {
		t.Errorf("the old password after the change: %d", code)
	}
	if code := signIn("new password here"); code != http.StatusOK {
		t.Errorf("the new password: %d", code)
	}
}

// TestPasswordGuessesWithASessionAreLimited (21.8, 21): a session is no way
// round the limit on guessing. After a few wrong current passwords a host is
// refused before the password is looked at, right or wrong, and the
// organizer's own machine changes the password meanwhile. A request that is
// refused for its new password does not start the count again.
func TestPasswordGuessesWithASessionAreLimited(t *testing.T) {
	ts := newTestServer(t)
	token := ts.organizerToken()
	changeTo := func(remote, current, password string) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"current": current, "password": password})
		rec, _ := ts.ask("POST", "/api/password", remote, token, string(body))
		return rec
	}
	change := func(remote, current string) *httptest.ResponseRecorder {
		t.Helper()
		return changeTo(remote, current, "new password here")
	}
	for i := 0; i < auth.ThrottleAttempts-1; i++ {
		if rec := change("10.0.0.7:40000", "a guess at it"); rec.Code != http.StatusForbidden {
			t.Fatalf("wrong current password, attempt %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	if rec := changeTo("10.0.0.7:40000", "correct horse battery", "short"); rec.Code != http.StatusBadRequest {
		t.Fatalf("a weak new password among the guesses: %d %s", rec.Code, rec.Body)
	}
	rec := change("10.0.0.7:40001", "correct horse battery")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("after the limit: %d, Retry-After %q, %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	if rec := change("10.0.0.8:40000", "correct horse battery"); rec.Code != http.StatusOK {
		t.Errorf("another host: %d %s", rec.Code, rec.Body)
	}
}

// TestSessionEndedElsewhereClosesItsConnection (21.4, 21.8): a connection is
// asked for its session once, at its hello. When the session ends where the
// server is not told, as `tpz passwd` ends them from another process and a
// sign-out does from another tab, the tick closes the organizer's connection;
// a device's and a display's stay.
func TestSessionEndedElsewhereClosesItsConnection(t *testing.T) {
	ts := newTestServer(t)
	_, org := ts.organizerSession()
	signedOut, other := ts.organizerSession()
	judge := dial(t, ts)
	judge.hello("Tablet 1")
	displays, _ := ts.openDisplays(1)

	ts.g.Tick()
	if n := ts.organizers(); n != 2 {
		t.Fatalf("%d organizers connected while both are signed in", n)
	}
	// One signs out in another tab: its connection goes, the other's stays.
	if rec, _ := ts.ask("POST", "/api/logout", "10.0.0.2:40000", signedOut, ""); rec.Code != http.StatusOK {
		t.Fatalf("sign-out: %d %s", rec.Code, rec.Body)
	}
	ts.g.Tick()
	if !other.gone() {
		t.Error("the connection of a session that signed out stayed open")
	}
	if n := ts.organizers(); n != 1 {
		t.Errorf("%d organizers connected after one signed out", n)
	}
	// The password is set at the server machine.
	if _, err := auth.Reset(ctx, ts.Store, "organizer", "new password here"); err != nil {
		t.Fatal(err)
	}
	ts.g.Tick()
	if !org.gone() {
		t.Error("the connection of a session that the reset ended stayed open")
	}
	for name, c := range map[string]*client{"device": judge, "display": displays[0]} {
		c.mu.Lock()
		ended := c.ended
		c.mu.Unlock()
		if ended {
			t.Errorf("the %s's connection was closed with the organizer's", name)
		}
	}
	if n := len(ts.connsWhere(func(peer) bool { return true })); n != 2 {
		t.Errorf("%d connections left, want the device's and the display's", n)
	}
}
