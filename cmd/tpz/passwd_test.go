package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tpz/internal/auth"
	"tpz/internal/domain"
	"tpz/internal/store"
)

// TestPasswdSetsThePasswordWithoutTheOldOne (21.8): `tpz passwd` gives the
// organizer's account a new password read from standard input, names the
// account, which may be the thing forgotten, and ends its sessions. A
// location that holds no competition is not made into one, a location before
// its first start has no account to change, and a weak password or a wrong
// name changes nothing. The location is opened again each time, as each
// subcommand does, and once while another process's store is open on it, as
// a running server's is.
func TestPasswdSetsThePasswordWithoutTheOldOne(t *testing.T) {
	ctx := context.Background()
	loc := filepath.Join(t.TempDir(), "competition")
	run := func(typed string, args ...string) (int, string) {
		t.Helper()
		file := filepath.Join(t.TempDir(), "stdin")
		if err := os.WriteFile(file, []byte(typed), 0o600); err != nil {
			t.Fatal(err)
		}
		in, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		var out bytes.Buffer
		code := passwdFrom(append([]string{"-location", loc}, args...), in, &out, &out)
		return code, out.String()
	}
	if code, _ := run("new password here\n"); code == 0 {
		t.Error("a folder that holds no competition was given a password")
	}
	if _, err := os.Stat(loc); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder was made into a location: %v", err)
	}

	open := func() *store.Store {
		t.Helper()
		s, err := store.Open(loc, domain.New(nil, nil), nil)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	s.Close()
	if code, _ := run("new password here\n"); code == 0 {
		t.Error("a location before its first start was given a password")
	}
	now := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	s = open()
	if err := s.Aside(ctx, func(tx *sql.Tx) error {
		return auth.SetFirstCredential(tx, "head office", "correct horse battery", now)
	}); err != nil {
		t.Fatal(err)
	}
	token, err := auth.Login(ctx, s, "head office", "correct horse battery", now)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()

	if code, _ := run("short\n"); code == 0 {
		t.Error("a weak password was accepted")
	}
	if code, _ := run("new password here\n", "somebody"); code == 0 {
		t.Error("an account that does not exist was given a password")
	}
	if code, _ := run(""); code == 0 {
		t.Error("no password at all was accepted")
	}
	s = open()
	if _, err := auth.Login(ctx, s, "head office", "correct horse battery", now); err != nil {
		t.Fatalf("the password after the refusals: %v", err)
	}
	// The store stays open, as a running server's does.
	code, out := run("new password here\r\n")
	if code != 0 {
		t.Fatalf("tpz passwd: exit %d: %s", code, out)
	}
	if !strings.Contains(out, `"head office"`) || !strings.Contains(out, "2 of its sessions ended") {
		t.Errorf("the outcome does not name the account and its two sessions: %s", out)
	}
	if strings.Contains(out, "new password here") {
		t.Errorf("the outcome shows the password: %s", out)
	}
	if _, err := auth.Login(ctx, s, "head office", "correct horse battery", now); !errors.Is(err, auth.ErrBadCredential) {
		t.Errorf("the old password after the change: %v", err)
	}
	if _, err := auth.Login(ctx, s, "head office", "new password here", now); err != nil {
		t.Errorf("the new password: %v", err)
	}
	s.Aside(ctx, func(tx *sql.Tx) error {
		if _, err := auth.Authenticate(tx, token, now); !errors.Is(err, auth.ErrNoSession) {
			t.Errorf("a session from before the change: %v", err)
		}
		return nil
	})
	s.Close()

	// By name, and without a line ending.
	if code, out := run("a third password", "head office"); code != 0 {
		t.Fatalf("tpz passwd by name: exit %d: %s", code, out)
	}
	s = open()
	defer s.Close()
	if _, err := auth.Login(ctx, s, "head office", "a third password", now); err != nil {
		t.Errorf("the password set by name: %v", err)
	}
	// Nothing of it is in the log (21.6): the state still follows from it.
	if err := s.Verify(ctx); err != nil {
		t.Error(err)
	}
}
