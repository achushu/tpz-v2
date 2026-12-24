package auth_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tpz/internal/auth"
	"tpz/internal/domain"
	"tpz/internal/domain/domaintest"
	"tpz/internal/store"
)

var ctx = context.Background()

func open(t *testing.T, dir string) *store.Store {
	t.Helper()
	return domaintest.Open(t, dir, nil).Store
}

func TestFirstStartLoginAndLogout(t *testing.T) {
	s := open(t, t.TempDir())
	now := time.Date(2026, 11, 7, 8, 0, 0, 0, time.UTC)
	// No login before the credential is set (21.3); no default password.
	if _, err := auth.Login(ctx, s, "organizer", "anything", now); !errors.Is(err, auth.ErrFirstStart) {
		t.Errorf("login at first start: %v", err)
	}
	err := s.Aside(ctx, func(tx *sql.Tx) error {
		first, err := auth.FirstStart(tx)
		if err != nil || !first {
			t.Fatalf("auth.FirstStart %v %v", first, err)
		}
		if err := auth.SetFirstCredential(tx, "organizer", "short", now); !errors.Is(err, auth.ErrWeakPassword) {
			t.Errorf("weak password: %v", err)
		}
		if err := auth.SetFirstCredential(tx, "organizer", "correct horse battery", now); err != nil {
			t.Fatal(err)
		}
		if err := auth.SetFirstCredential(tx, "second", "another password", now); !errors.Is(err, auth.ErrAlreadySetUp) {
			t.Errorf("second first-start: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Login(ctx, s, "organizer", "wrong password", now); !errors.Is(err, auth.ErrBadCredential) {
		t.Errorf("wrong password: %v", err)
	}
	if _, err := auth.Login(ctx, s, "nobody", "correct horse battery", now); !errors.Is(err, auth.ErrBadCredential) {
		t.Errorf("unknown user: %v", err)
	}
	token, err := auth.Login(ctx, s, "organizer", "correct horse battery", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) < 40 {
		t.Errorf("token %q", token)
	}
	// The store holds hashes only (21.4, 21.6).
	s.Read(ctx, func(tx *sql.Tx) error {
		var hash, th string
		tx.QueryRow("SELECT hash FROM users").Scan(&hash)
		tx.QueryRow("SELECT token_hash FROM sessions").Scan(&th)
		if strings.Contains(hash, "correct") || !strings.HasPrefix(hash, "argon2id$") || th == token || len(th) != 64 {
			t.Errorf("stored %q %q", hash, th)
		}
		return nil
	})
	// The session survives a long idle (22.5) and a reopen; sign-out ends it.
	later := now.Add(40 * time.Hour)
	s.Aside(ctx, func(tx *sql.Tx) error {
		sess, err := auth.Authenticate(tx, token, later)
		if err != nil || sess.User != "organizer" || !sess.Created.Equal(now) {
			t.Errorf("auth.Authenticate: %+v %v", sess, err)
		}
		if _, err := auth.Authenticate(tx, "forged", later); !errors.Is(err, auth.ErrNoSession) {
			t.Errorf("forged token: %v", err)
		}
		if _, err := auth.Authenticate(tx, "", later); !errors.Is(err, auth.ErrNoSession) {
			t.Errorf("empty token: %v", err)
		}
		return nil
	})
	s.Close()
	s2 := open(t, s.Location())
	s2.Aside(ctx, func(tx *sql.Tx) error {
		if sess, err := auth.Authenticate(tx, token, later); err != nil || sess.User != "organizer" {
			t.Errorf("after reopen: %+v %v", sess, err)
		}
		if err := auth.Logout(tx, token); err != nil {
			t.Fatal(err)
		}
		if _, err := auth.Authenticate(tx, token, later); !errors.Is(err, auth.ErrNoSession) {
			t.Errorf("after logout: %v", err)
		}
		if err := auth.Logout(tx, token); !errors.Is(err, auth.ErrNoSession) {
			t.Errorf("second logout: %v", err)
		}
		return nil
	})
	// Change password: old one stops working. Change takes the store, so it
	// is called with no transaction open.
	if _, err := auth.Change(ctx, s2, "organizer", "wrong", "new password here", ""); !errors.Is(err, auth.ErrBadCredential) {
		t.Errorf("change with wrong current: %v", err)
	}
	if _, err := auth.Change(ctx, s2, "organizer", "correct horse battery", "new password here", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Login(ctx, s2, "organizer", "correct horse battery", later); !errors.Is(err, auth.ErrBadCredential) {
		t.Errorf("old password still works: %v", err)
	}
	if _, err := auth.Login(ctx, s2, "organizer", "new password here", later); err != nil {
		t.Errorf("new password: %v", err)
	}
	s2.Read(ctx, func(tx *sql.Tx) error {
		open, err := auth.OpenSessions(tx)
		if len(open) != 1 {
			t.Errorf("%d sessions", len(open))
		}
		return err
	})
	// Accounts are not derived from the log: replay still verifies, and an
	// export carries them with the competition.
	if err := s2.Verify(ctx); err != nil {
		t.Error(err)
	}
	archive := filepath.Join(t.TempDir(), "b.zip")
	if _, err := s2.ExportFile(ctx, archive, store.ExportInfo{}); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "restored")
	if _, err := store.Restore(ctx, archive, dst, domain.New(nil, nil)); err != nil {
		t.Fatal(err)
	}
	s3 := open(t, dst)
	s3.Read(ctx, func(tx *sql.Tx) error {
		if first, _ := auth.FirstStart(tx); first {
			t.Error("account lost in restore")
		}
		return nil
	})
}

// TestLoginHashesOutsideTheStore: sign-in is open to every device on the
// network and its password hash is slow by design, so the store must be free
// while one is worked out. With the hashing held, a sign-in waits for its
// turn and the store's writer still takes a transaction at once.
func TestLoginHashesOutsideTheStore(t *testing.T) {
	s := open(t, t.TempDir())
	now := time.Date(2026, 11, 7, 8, 0, 0, 0, time.UTC)
	if err := s.Aside(ctx, func(tx *sql.Tx) error {
		return auth.SetFirstCredential(tx, "organizer", "correct horse battery", now)
	}); err != nil {
		t.Fatal(err)
	}
	release := auth.HoldHashing()
	type outcome struct {
		token string
		err   error
	}
	signedIn := make(chan outcome, 1)
	go func() {
		token, err := auth.Login(ctx, s, "organizer", "correct horse battery", now)
		signedIn <- outcome{token, err}
	}()
	// Time for the sign-in to read the account and reach the hashing.
	time.Sleep(200 * time.Millisecond)
	wrote := make(chan error, 1)
	go func() { wrote <- s.Aside(ctx, func(tx *sql.Tx) error { return nil }) }()
	select {
	case err := <-wrote:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the store's writer waited for a sign-in's password hash")
	}
	select {
	case o := <-signedIn:
		t.Fatalf("signed in while the hashing was held: %+v", o)
	default:
	}
	// A sign-in whose client has gone does not wait for its turn.
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := auth.Login(gone, s, "organizer", "correct horse battery", now); !errors.Is(err, context.Canceled) {
		t.Errorf("sign-in of a client that left: %v", err)
	}
	release()
	if o := <-signedIn; o.err != nil || len(o.token) < 40 {
		t.Errorf("sign-in after the hashing was released: %+v", o)
	}
}

// TestThrottle: a host is allowed a few sign-ins that do not succeed, then
// made to wait; the wait is not lengthened by asking again, another host is
// not held up, and a sign-in that succeeds starts the count again.
func TestThrottle(t *testing.T) {
	var th auth.Throttle
	now := time.Date(2026, 11, 7, 8, 0, 0, 0, time.UTC)
	for i := 0; i < auth.ThrottleAttempts; i++ {
		if ok, _ := th.Allow("10.0.0.7", now); !ok {
			t.Fatalf("attempt %d refused", i+1)
		}
		now = now.Add(time.Second)
	}
	last := now.Add(-time.Second)
	if ok, wait := th.Allow("10.0.0.7", now); ok || wait != auth.ThrottlePause-time.Second {
		t.Errorf("attempt after the limit: allowed %v, wait %s", ok, wait)
	}
	if ok, _ := th.Allow("10.0.0.8", now); !ok {
		t.Error("another host is held up")
	}
	// Asking while refused does not start the pause again.
	almost := last.Add(auth.ThrottlePause - time.Second)
	if ok, wait := th.Allow("10.0.0.7", almost); ok || wait != time.Second {
		t.Errorf("just before the pause ends: allowed %v, wait %s", ok, wait)
	}
	if ok, _ := th.Allow("10.0.0.7", last.Add(auth.ThrottlePause)); !ok {
		t.Error("still refused after the pause")
	}
	// A sign-in that succeeds forgets the ones before it.
	var again auth.Throttle
	for i := 0; i < 3*auth.ThrottleAttempts; i++ {
		if ok, _ := again.Allow("10.0.0.9", now); !ok {
			t.Fatalf("attempt %d refused though each one before it succeeded", i+1)
		}
		again.Succeeded("10.0.0.9")
	}
}
