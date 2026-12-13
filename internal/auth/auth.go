// Package auth holds organizer accounts and sessions (4.1, 21.3, 21.4,
// 21.6, 22.5). Both live in the competition store's aside tables: they
// travel with the competition but never enter the log, and a password is
// stored only as an argon2id hash from which it cannot be recovered. A
// session token is stored only as its SHA-256, so a copy of the store cannot
// be used to sign in. Sessions end on sign-out and never through idleness.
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
)

// Session is a signed-in organizer.
type Session struct {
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
// refused once an account exists; ChangePassword is the way after that.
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

// ChangePassword sets a new password for a user whose current one is given.
func ChangePassword(q DB, name, current, password string) error {
	if _, err := verifyUser(q, name, current); err != nil {
		return err
	}
	if err := checkPassword(password); err != nil {
		return err
	}
	h, err := hashPassword(password)
	if err != nil {
		return err
	}
	_, err = q.Exec("UPDATE users SET hash=? WHERE name=?", h, name)
	return err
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
	select {
	case hashing <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	err = checkCredential(hash, password)
	<-hashing
	if err != nil {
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

// hashing admits one password hash at a time (see Login).
var hashing = make(chan struct{}, 1)

// Authenticate resolves a token to its session, touching last_seen. Sessions
// do not expire with time (22.5).
func Authenticate(q DB, token string, now time.Time) (*Session, error) {
	if token == "" {
		return nil, ErrNoSession
	}
	var s Session
	var created, seen int64
	err := q.QueryRow("SELECT user, created, last_seen FROM sessions WHERE token_hash=?", tokenHash(token)).Scan(&s.User, &created, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	s.Created, s.LastSeen = time.Unix(0, created).UTC(), time.Unix(0, seen).UTC()
	if now.Sub(s.LastSeen) > time.Minute {
		q.Exec("UPDATE sessions SET last_seen=? WHERE token_hash=?", now.UnixNano(), tokenHash(token))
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

// verifyUser checks a name and password inside the caller's transaction.
func verifyUser(q DB, name, password string) (string, error) {
	user, hash, err := credential(q, name)
	if err != nil {
		return "", err
	}
	return user, checkCredential(hash, password)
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
