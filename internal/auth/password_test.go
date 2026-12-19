package auth_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"tpz/internal/auth"
	"tpz/internal/store"
)

// account opens a location with the organizer's account set.
func account(t *testing.T) (*store.Store, time.Time) {
	t.Helper()
	s := open(t, t.TempDir())
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	if err := s.Aside(ctx, func(tx *sql.Tx) error {
		return auth.SetFirstCredential(tx, "organizer", "correct horse battery", now)
	}); err != nil {
		t.Fatal(err)
	}
	return s, now
}

func signIn(t *testing.T, s *store.Store, password string, now time.Time) string {
	t.Helper()
	token, err := auth.Login(ctx, s, "organizer", password, now)
	if err != nil {
		t.Fatalf("sign-in with %q: %v", password, err)
	}
	return token
}

// signedIn reports whether a token is still a session.
func signedIn(t *testing.T, s *store.Store, token string, now time.Time) bool {
	t.Helper()
	var err error
	s.Aside(ctx, func(tx *sql.Tx) error { _, err = auth.Authenticate(tx, token, now); return nil })
	if err != nil && !errors.Is(err, auth.ErrNoSession) {
		t.Fatal(err)
	}
	return err == nil
}

// TestChangeNeedsTheCurrentPasswordAndEndsTheOtherSessions (21.8): a
// signed-in organizer sets a new password with the current one. A wrong
// current password or a weak new one changes nothing; a change ends every
// session of the account but the one that made it, and the old password
// signs nobody in afterwards.
func TestChangeNeedsTheCurrentPasswordAndEndsTheOtherSessions(t *testing.T) {
	s, now := account(t)
	mine := signIn(t, s, "correct horse battery", now)
	other := signIn(t, s, "correct horse battery", now)
	third := signIn(t, s, "correct horse battery", now)

	if _, err := auth.Change(ctx, s, "organizer", "a guess at it", "new password here", mine); !errors.Is(err, auth.ErrBadCredential) {
		t.Errorf("change with a wrong current password: %v", err)
	}
	if _, err := auth.Change(ctx, s, "organizer", "correct horse battery", "short", mine); !errors.Is(err, auth.ErrWeakPassword) {
		t.Errorf("change to a weak password: %v", err)
	}
	if _, err := auth.Change(ctx, s, "nobody", "correct horse battery", "new password here", mine); !errors.Is(err, auth.ErrBadCredential) {
		t.Errorf("change for an account that does not exist: %v", err)
	}
	for _, token := range []string{mine, other, third} {
		if !signedIn(t, s, token, now) {
			t.Fatal("a change that was refused ended a session")
		}
	}
	signIn(t, s, "correct horse battery", now)

	ended, err := auth.Change(ctx, s, "organizer", "correct horse battery", "new password here", mine)
	if err != nil {
		t.Fatal(err)
	}
	// The two others and the one the check above signed in.
	if ended != 3 {
		t.Errorf("%d sessions ended, want 3", ended)
	}
	if !signedIn(t, s, mine, now) {
		t.Error("the session that changed the password was ended")
	}
	if signedIn(t, s, other, now) || signedIn(t, s, third, now) {
		t.Error("another session outlived the change of password")
	}
	if _, err := auth.Login(ctx, s, "organizer", "correct horse battery", now); !errors.Is(err, auth.ErrBadCredential) {
		t.Errorf("the old password after the change: %v", err)
	}
	signIn(t, s, "new password here", now)
	// The store holds a hash only (21.4).
	s.Read(ctx, func(tx *sql.Tx) error {
		var hash string
		tx.QueryRow("SELECT hash FROM users").Scan(&hash)
		if len(hash) < 40 || hash[:9] != "argon2id$" {
			t.Errorf("stored %q", hash)
		}
		return nil
	})
}

// TestResetNeedsNoPasswordAndEndsEverySession (21.8): at the server machine
// the password is set without the current one, for the account named or for
// the only one there is, and every session of the account ends.
func TestResetNeedsNoPasswordAndEndsEverySession(t *testing.T) {
	s := open(t, t.TempDir())
	// Before the first start there is no account to give a password to.
	s.Read(ctx, func(tx *sql.Tx) error {
		if _, err := auth.Account(tx, ""); !errors.Is(err, auth.ErrFirstStart) {
			t.Errorf("the account before the first start: %v", err)
		}
		return nil
	})
	if _, err := auth.Reset(ctx, s, "organizer", "new password here"); !errors.Is(err, auth.ErrNoAccount) {
		t.Errorf("reset before the first start: %v", err)
	}
	s.Read(ctx, func(tx *sql.Tx) error {
		if first, _ := auth.FirstStart(tx); !first {
			t.Error("a reset made an account")
		}
		return nil
	})

	s, now := account(t)
	one, two := signIn(t, s, "correct horse battery", now), signIn(t, s, "correct horse battery", now)
	s.Read(ctx, func(tx *sql.Tx) error {
		// A forgotten name is no obstacle: there is one account.
		if name, err := auth.Account(tx, ""); err != nil || name != "organizer" {
			t.Errorf("the only account: %q %v", name, err)
		}
		if name, err := auth.Account(tx, "organizer"); err != nil || name != "organizer" {
			t.Errorf("the account by name: %q %v", name, err)
		}
		if _, err := auth.Account(tx, "somebody"); !errors.Is(err, auth.ErrNoAccount) {
			t.Errorf("an account that does not exist: %v", err)
		}
		return nil
	})
	if _, err := auth.Reset(ctx, s, "organizer", "short"); !errors.Is(err, auth.ErrWeakPassword) {
		t.Errorf("reset to a weak password: %v", err)
	}
	if _, err := auth.Reset(ctx, s, "somebody", "new password here"); !errors.Is(err, auth.ErrNoAccount) {
		t.Errorf("reset of an account that does not exist: %v", err)
	}
	if !signedIn(t, s, one, now) || !signedIn(t, s, two, now) {
		t.Fatal("a reset that was refused ended a session")
	}
	ended, err := auth.Reset(ctx, s, "organizer", "new password here")
	if err != nil {
		t.Fatal(err)
	}
	if ended != 2 || signedIn(t, s, one, now) || signedIn(t, s, two, now) {
		t.Errorf("%d sessions ended, want both", ended)
	}
	s.Read(ctx, func(tx *sql.Tx) error {
		if open, err := auth.OpenSessions(tx); err != nil || len(open) != 0 {
			t.Errorf("open sessions after the reset: %v %v", open, err)
		}
		return nil
	})
	if _, err := auth.Login(ctx, s, "organizer", "correct horse battery", now); !errors.Is(err, auth.ErrBadCredential) {
		t.Errorf("the old password after the reset: %v", err)
	}
	token := signIn(t, s, "new password here", now)
	s.Aside(ctx, func(tx *sql.Tx) error {
		sess, err := auth.Authenticate(tx, token, now)
		if err != nil {
			t.Fatal(err)
		}
		if open, _ := auth.OpenSessions(tx); len(open) != 1 || !open[sess.ID] {
			t.Errorf("open sessions %v, want the one signed in (%s)", open, sess.ID)
		}
		return nil
	})
}

// TestChangeHashesOutsideTheStore: as for a sign-in, the store's writer takes
// a transaction at once while a change of password waits for its hash, and
// a change whose client has gone does not wait for its turn.
func TestChangeHashesOutsideTheStore(t *testing.T) {
	s, now := account(t)
	mine := signIn(t, s, "correct horse battery", now)
	release := auth.HoldHashing()
	changed := make(chan error, 1)
	go func() {
		_, err := auth.Change(ctx, s, "organizer", "correct horse battery", "new password here", mine)
		changed <- err
	}()
	// Time for the change to read the account and reach the hashing.
	time.Sleep(200 * time.Millisecond)
	wrote := make(chan error, 1)
	go func() { wrote <- s.Aside(ctx, func(tx *sql.Tx) error { return nil }) }()
	select {
	case err := <-wrote:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the store's writer waited for a change of password's hash")
	}
	select {
	case err := <-changed:
		t.Fatalf("the password was changed while the hashing was held: %v", err)
	default:
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := auth.Reset(gone, s, "organizer", "another password"); !errors.Is(err, context.Canceled) {
		t.Errorf("reset for a caller that left: %v", err)
	}
	release()
	if err := <-changed; err != nil {
		t.Errorf("the change after the hashing was released: %v", err)
	}
	signIn(t, s, "new password here", now)
}
