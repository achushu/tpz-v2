// Package auth holds organizer accounts and sessions (4.1, 21.3, 21.4,
// 21.6, 21.8, 22.5). Both live in the competition store's aside tables: they
// travel with the competition but never enter the log, and a password is
// stored only as an argon2id hash from which it cannot be recovered. A
// session token is stored only as its SHA-256, so a copy of the store cannot
// be used to sign in. Sessions end on sign-out, and with a change of the
// account's password (21.8), and never through idleness.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"tpz/internal/store"
)

// Tables are the aside tables this package owns.
var Tables = []store.AsideTable{
	{Name: "users", Create: `CREATE TABLE IF NOT EXISTS users (
		name    TEXT PRIMARY KEY,
		hash    TEXT NOT NULL,
		created INTEGER NOT NULL
	)`},
	{Name: "sessions", Create: `CREATE TABLE IF NOT EXISTS sessions (
		token_hash TEXT PRIMARY KEY,
		user       TEXT NOT NULL REFERENCES users(name),
		created    INTEGER NOT NULL,
		last_seen  INTEGER NOT NULL
	)`},
}

// DB is what the functions read and write through.
type DB interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
}

// Errors.
var (
	ErrFirstStart    = errors.New("no organizer account exists yet; set the credential first")
	ErrAlreadySetUp  = errors.New("an organizer account already exists")
	ErrBadCredential = errors.New("the name or password is wrong")
	ErrNoSession     = errors.New("the session is not signed in")
	ErrWeakPassword  = errors.New("the password must be at least 8 characters")
	ErrNoAccount     = errors.New("no organizer account has that name")
)

// Session is a signed-in organizer. ID names the session without being its
// token: the token's hash, which is all the store keeps of it.
type Session struct {
	ID       string
	User     string
	Created  time.Time
	LastSeen time.Time
}

// FirstStart reports whether no account exists yet (21.3).
func FirstStart(q DB) (bool, error) {
	var n int
	err := q.QueryRow("SELECT count(*) FROM users").Scan(&n)
	return n == 0, err
}

// SetFirstCredential creates the organizer account at first start. It is
// refused once an account exists; Change and Reset are the ways after that.
func SetFirstCredential(q DB, name, password string, now time.Time) error {
	first, err := FirstStart(q)
	if err != nil {
		return err
	}
	if !first {
		return ErrAlreadySetUp
	}
	if strings.TrimSpace(name) == "" {
		return errors.New("the account needs a name")
	}
	if err := checkPassword(password); err != nil {
		return err
	}
	h, err := hashPassword(password)
	if err != nil {
		return err
	}
	_, err = q.Exec("INSERT INTO users(name, hash, created) VALUES (?, ?, ?)", name, h, now.UnixNano())
	return err
}

// Change sets a new password for a signed-in organizer who gives the current
// one (21.8). Every other session of the account ends with it, so that
// whoever else held the old password is signed out; the session whose token
// is given stays, and the organizer who made the change goes on working. It
// returns how many sessions ended.
//
// Like Login it takes the store and hashes with no transaction open. The new
// hash replaces the one the current password was checked against and no
// other: of two changes at once, the second finds its current password wrong.
func Change(ctx context.Context, s *store.Store, user, current, password, keep string) (ended int, err error) {
	if err := checkPassword(password); err != nil {
		return 0, err
	}
	var was string
	err = s.Read(ctx, func(tx *sql.Tx) error {
		var err error
		_, was, err = credential(tx, user)
		return err
	})
	if err != nil {
		return 0, err
	}
	var hash string
	err = hashed(ctx, func() error {
		if err := checkCredential(was, current); err != nil {
			return err
		}
		var err error
		hash, err = hashPassword(password)
		return err
	})
	if err != nil {
		return 0, err
	}
	err = s.Aside(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec("UPDATE users SET hash=? WHERE name=? AND hash=?", hash, user, was)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrBadCredential
		}
		ended, err = endSessions(tx, user, tokenHash(keep))
		return err
	})
	return ended, err
}

// Check says whether a password is the account's, for something a session
// alone is not enough for (21.9): nil when it is, ErrBadCredential when it is
// not. It opens no session and changes nothing. Like Login it takes the store
// and hashes with no transaction open.
func Check(ctx context.Context, s *store.Store, user, password string) error {
	var hash string
	err := s.Read(ctx, func(tx *sql.Tx) error {
		var err error
		_, hash, err = credential(tx, user)
		return err
	})
	if err != nil {
		return err
	}
	return hashed(ctx, func() error { return checkCredential(hash, password) })
}

// Reset sets a new password for an account without the current one, and ends
// every session of the account (21.8). It is for the person at the server
// machine, who can reach the store anyway: the program offers it as a
// subcommand and the server offers it to no client. It returns how many
// sessions ended.
func Reset(ctx context.Context, s *store.Store, user, password string) (ended int, err error) {
	if err := checkPassword(password); err != nil {
		return 0, err
	}
	var hash string
	err = hashed(ctx, func() error {
		var err error
		hash, err = hashPassword(password)
		return err
	})
	if err != nil {
		return 0, err
	}
	err = s.Aside(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec("UPDATE users SET hash=? WHERE name=?", hash, user)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNoAccount
		}
		ended, err = endSessions(tx, user, "")
		return err
	})
	return ended, err
}

// Account is the account a name given at the server machine means: the one
// of that name, or with no name the only account there is, so that a
// forgotten name is no obstacle (21.8). Before the first start there is none.
func Account(q DB, name string) (string, error) {
	rows, err := q.Query("SELECT name FROM users ORDER BY name")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return "", err
		}
		if n == name {
			return n, nil
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	switch {
	case len(names) == 0:
		return "", ErrFirstStart
	case name != "":
		return "", fmt.Errorf("%w: %q (there is %s)", ErrNoAccount, name, strings.Join(names, ", "))
	case len(names) > 1:
		return "", fmt.Errorf("name the account: %s", strings.Join(names, ", "))
	}
	return names[0], nil
}

// OpenSessions is the sessions that are signed in, by Session.ID. Whoever
// holds something open for a session (the gateway, a connection) asks it to
// learn that the session has ended, here or from another process.
func OpenSessions(q DB) (map[string]bool, error) {
	rows, err := q.Query("SELECT token_hash FROM sessions")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	open := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		open[id] = true
	}
	return open, rows.Err()
}

// endSessions ends a user's sessions but the one kept ("" keeps none).
func endSessions(q DB, user, keep string) (int, error) {
	res, err := q.Exec("DELETE FROM sessions WHERE user=? AND token_hash<>?", user, keep)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// hashed runs fn in the one turn at hashing a password (see Login), or not
// at all when the caller has gone before its turn came.
func hashed(ctx context.Context, fn func() error) error {
	select {
	case hashing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-hashing }()
	return fn()
}

// Login checks a name and password and opens a session, returning the token
// the client holds. The token itself is never stored.
//
// It takes the store and not a transaction, because the password must be
// hashed outside one: the hash costs a tenth of a second and 64 MB by design,
// the store has one connection and one writer, and sign-in is open to anyone
// on the venue network, so a hash inside a transaction would let any device
// there hold up every judge's command by asking again and again. The account
// is read in one short transaction, the password is checked with none open,
// and the session is written in another. One password is hashed at a time in
// the whole program, so that many sign-ins at once cost one hash's memory.
func Login(ctx context.Context, s *store.Store, name, password string, now time.Time) (string, error) {
	var user, hash string
	err := s.Read(ctx, func(tx *sql.Tx) error {
		if first, err := FirstStart(tx); err != nil {
			return err
		} else if first {
			return ErrFirstStart
		}
		var err error
		user, hash, err = credential(tx, name)
		return err
	})
	if err != nil {
		return "", err
	}
	if err := hashed(ctx, func() error { return checkCredential(hash, password) }); err != nil {
		return "", err
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	err = s.Aside(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO sessions(token_hash, user, created, last_seen) VALUES (?, ?, ?, ?)", tokenHash(token), user, now.UnixNano(), now.UnixNano())
		return err
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// hashing admits one password hash at a time (see Login and hashed).
var hashing = make(chan struct{}, 1)

// Authenticate resolves a token to its session, touching last_seen. Sessions
// do not expire with time (22.5).
func Authenticate(q DB, token string, now time.Time) (*Session, error) {
	if token == "" {
		return nil, ErrNoSession
	}
	s := Session{ID: tokenHash(token)}
	var created, seen int64
	err := q.QueryRow("SELECT user, created, last_seen FROM sessions WHERE token_hash=?", s.ID).Scan(&s.User, &created, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	s.Created, s.LastSeen = time.Unix(0, created).UTC(), time.Unix(0, seen).UTC()
	if now.Sub(s.LastSeen) > time.Minute {
		q.Exec("UPDATE sessions SET last_seen=? WHERE token_hash=?", now.UnixNano(), s.ID)
	}
	return &s, nil
}

// Logout ends a session on the server (21.4).
func Logout(q DB, token string) error {
	res, err := q.Exec("DELETE FROM sessions WHERE token_hash=?", tokenHash(token))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoSession
	}
	return nil
}

// Sessions counts a user's open sessions.
func Sessions(q DB, user string) (int, error) {
	var n int
	err := q.QueryRow("SELECT count(*) FROM sessions WHERE user=?", user).Scan(&n)
	return n, err
}

// credential reads the account a name signs in to and its password hash;
// both are empty, with no error, when no account has the name.
func credential(q DB, name string) (user, hash string, err error) {
	err = q.QueryRow("SELECT name, hash FROM users WHERE name=?", name).Scan(&user, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return user, hash, err
}

// checkCredential checks a password against the hash credential read. It
// reads nothing, so that it can run outside a transaction.
func checkCredential(hash, password string) error {
	if hash == "" {
		// Hash anyway so that a missing name takes as long as a wrong password.
		hashPassword(password)
		return ErrBadCredential
	}
	ok, err := verifyPassword(hash, password)
	if err != nil {
		return err
	}
	if !ok {
		return ErrBadCredential
	}
	return nil
}

func checkPassword(p string) error {
	if len(p) < 8 {
		return ErrWeakPassword
	}
	return nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// argon2id parameters: modest, since the organizer signs in a few times a
// day on a laptop.
const (
	argonTime    = 2
	argonMemory  = 64 * 1024
	argonThreads = 2
	argonKeyLen  = 32
)

func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("argon2id$%d$%d$%d$%s$%s", argonTime, argonMemory, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

func verifyPassword(encoded, password string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "argon2id" {
		return false, errors.New("unknown password hash format")
	}
	var t, m uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[1]+" "+parts[2]+" "+parts[3], "%d %d %d", &t, &m, &p); err != nil {
		return false, err
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, err
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, err
	}
	got := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}
