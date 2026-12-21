package gateway

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tpz/internal/auth"
	"tpz/internal/command"
	"tpz/internal/domain"
)

// status is the competition's, read from the store.
func (ts *testServer) status() string {
	ts.t.Helper()
	var status string
	err := ts.Store.Read(ctx, func(tx *sql.Tx) error {
		c, err := domain.GetCompetition(tx)
		if err == nil && c != nil {
			status = c.Status
		}
		return err
	})
	if err != nil {
		ts.t.Fatal(err)
	}
	return status
}

// resets are the resets in the log.
func (ts *testServer) resets() (found []string) {
	ts.t.Helper()
	all, err := ts.Store.Entries(ctx, 0, 0)
	if err != nil {
		ts.t.Fatal(err)
	}
	for _, e := range all {
		if e.Kind == domain.KindCompetitionReset {
			found = append(found, e.Actor.Kind+"/"+e.Actor.ID+" "+string(e.Payload))
		}
	}
	return found
}

// TestResetNeedsThePassword (13.10, 21.9): the competition is reset only by
// a signed-in organizer who gives the account's password. A reset sent as a
// command over the organizer's connection is refused, confirmed or not;
// without a session, with a wrong password or with none nothing is reset.
// With the password the competition is back in setup, the log names the
// organizer and holds no password, and the same request sent again resets
// nothing more.
func TestResetNeedsThePassword(t *testing.T) {
	ts := newTestServer(t)
	token, here := ts.organizerSession()
	ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
	const laptop = "10.0.0.2:40000"
	reset := func(token, id, password string) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"id": id, "password": password})
		rec, _ := ts.ask("POST", "/api/reset", laptop, token, string(body))
		return rec
	}

	for _, payload := range []any{map[string]string{"confirm": domain.Confirmed}, map[string]string{}, map[string]string{"confirm": domain.Confirmed, "password": "correct horse battery"}} {
		if ans := here.command(domain.KindCompetitionReset, "competition", payload); ans.Accepted || ans.Code != command.CodePasswordNeeded {
			t.Errorf("a reset sent as a command with %v: %+v", payload, ans)
		}
	}
	if rec := reset("", "reset-1", "correct horse battery"); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a session: %d %s", rec.Code, rec.Body)
	}
	if rec := reset(token, "reset-1", "a guess at it"); rec.Code != http.StatusForbidden {
		t.Errorf("with a wrong password: %d %s", rec.Code, rec.Body)
	}
	if rec := reset(token, "reset-1", ""); rec.Code != http.StatusForbidden {
		t.Errorf("with no password: %d %s", rec.Code, rec.Body)
	}
	if rec := reset(token, "", "correct horse battery"); rec.Code != http.StatusBadRequest {
		t.Errorf("with no identifier: %d %s", rec.Code, rec.Body)
	}
	if status, resets := ts.status(), ts.resets(); status != domain.StatusRunning || len(resets) != 0 {
		t.Fatalf("after the refusals the competition is %s, with resets %v", status, resets)
	}

	rec := reset(token, "reset-1", "correct horse battery")
	if rec.Code != http.StatusOK {
		t.Fatalf("with the password: %d %s", rec.Code, rec.Body)
	}
	if status := ts.status(); status != domain.StatusSetup {
		t.Errorf("after the reset the competition is %s", status)
	}
	resets := ts.resets()
	if len(resets) != 1 || !strings.HasPrefix(resets[0], "user/organizer ") || strings.Contains(resets[0], "horse") {
		t.Errorf("the log's resets: %v", resets)
	}
	// The same request again is the same reset (16.6).
	ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
	if rec := reset(token, "reset-1", "correct horse battery"); rec.Code != http.StatusOK {
		t.Errorf("the same request again: %d %s", rec.Code, rec.Body)
	}
	if status, n := ts.status(), len(ts.resets()); status != domain.StatusRunning || n != 1 {
		t.Errorf("the same request again: the competition is %s after %d resets", status, n)
	}
}

// TestResetPasswordGuessesAreLimited (21.9): wrong passwords given for a
// reset count against the host as sign-ins that did not succeed do, and a
// host over the limit is refused before its password is looked at.
func TestResetPasswordGuessesAreLimited(t *testing.T) {
	ts := newTestServer(t)
	token := ts.organizerToken()
	reset := func(remote, id, password string) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"id": id, "password": password})
		rec, _ := ts.ask("POST", "/api/reset", remote, token, string(body))
		return rec
	}
	for i := 0; i < auth.ThrottleAttempts; i++ {
		if rec := reset("10.0.0.7:40000", "guess", "a guess at it"); rec.Code != http.StatusForbidden {
			t.Fatalf("wrong password, attempt %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	rec := reset("10.0.0.7:40001", "limited", "correct horse battery")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("after the limit: %d, Retry-After %q, %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	if n := len(ts.resets()); n != 0 {
		t.Errorf("%d resets from a host over the limit", n)
	}
	// Another machine, the organizer's own, resets meanwhile.
	if rec := reset("10.0.0.2:40000", "mine", "correct horse battery"); rec.Code != http.StatusOK {
		t.Errorf("from another host: %d %s", rec.Code, rec.Body)
	}
}
