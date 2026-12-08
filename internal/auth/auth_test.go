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
	"tpz/internal/store"
)

var ctx = context.Background()

func open(t *testing.T, dir string) *store.Store {
	t.Helper()
	s, err := store.Open(dir, domain.New(nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestFirstStartLoginAndLogout(t *testing.T) {
	s := open(t, t.TempDir())
	now := time.Date(2026, 11, 7, 8, 0, 0, 0, time.UTC)
	var token string
	err := s.Aside(ctx, func(tx *sql.Tx) error {
		first, err := auth.FirstStart(tx)
		if err != nil || !first {
			t.Fatalf("auth.FirstStart %v %v", first, err)
		}
		// No login before the credential is set (21.3); no default password.
		if _, err := auth.Login(tx, "organizer", "anything", now); !errors.Is(err, auth.ErrFirstStart) {
			t.Errorf("login at first start: %v", err)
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
		if _, err := auth.Login(tx, "organizer", "wrong password", now); !errors.Is(err, auth.ErrBadCredential) {
			t.Errorf("wrong password: %v", err)
		}
		if _, err := auth.Login(tx, "nobody", "correct horse battery", now); !errors.Is(err, auth.ErrBadCredential) {
			t.Errorf("unknown user: %v", err)
		}
		token, err = auth.Login(tx, "organizer", "correct horse battery", now)
		return err
	})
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
		// Change password: old one stops working.
		if err := auth.ChangePassword(tx, "organizer", "wrong", "new password here"); !errors.Is(err, auth.ErrBadCredential) {
			t.Errorf("change with wrong current: %v", err)
		}
		if err := auth.ChangePassword(tx, "organizer", "correct horse battery", "new password here"); err != nil {
			t.Fatal(err)
		}
		if _, err := auth.Login(tx, "organizer", "correct horse battery", later); !errors.Is(err, auth.ErrBadCredential) {
			t.Errorf("old password still works: %v", err)
		}
		if _, err := auth.Login(tx, "organizer", "new password here", later); err != nil {
			t.Errorf("new password: %v", err)
		}
		n, _ := auth.Sessions(tx, "organizer")
		if n != 1 {
			t.Errorf("%d sessions", n)
		}
		return nil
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
