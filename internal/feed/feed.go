// Package feed holds what the public feed needs beside the view itself
// (Requirement 25, design §10.1): relay keys, stored hashed, named and
// revocable (25.5), and the per-key rate limiter. The feed document is the
// public results view (internal/domain); the gateway serves it on its own
// listener.
package feed

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

// Key is a relay key's record: the key itself is held only by the relay.
type Key struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Created      time.Time  `json:"created"`
	Revoked      *time.Time `json:"revoked,omitempty"`
	LastFetch    *time.Time `json:"last_fetch,omitempty"`
	LastRevision int64      `json:"last_revision"`
}

// ErrNotFound is returned for an unknown key id.
var ErrNotFound = errors.New("no such relay key")

func hash(plain string) string {
	h := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(h[:])
}

// Issue creates a named key and returns it in the clear, the only time it
// is available (25.5).
func Issue(tx *sql.Tx, id, name string, now time.Time) (string, error) {
	if name == "" {
		return "", errors.New("a relay key needs a name")
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	plain := "rk_" + base64.RawURLEncoding.EncodeToString(raw)
	_, err := tx.Exec("INSERT INTO relay_keys(id, name, hash, created) VALUES (?, ?, ?, ?)", id, name, hash(plain), now.UnixNano())
	if err != nil {
		return "", err
	}
	return plain, nil
}

// Lookup finds the key a request presented; nil when none matches. A
// revoked key is returned with Revoked set, so that the caller refuses it.
func Lookup(tx *sql.Tx, plain string) (*Key, error) {
	if plain == "" {
		return nil, nil
	}
	rows, err := tx.Query("SELECT id, name, created, revoked, last_fetch, last_revision FROM relay_keys WHERE hash=?", hash(plain))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	k, err := scan(rows)
	if err != nil {
		return nil, err
	}
	return &k, nil
}

func scan(rows *sql.Rows) (Key, error) {
	var k Key
	var created int64
	var revoked, fetched sql.NullInt64
	if err := rows.Scan(&k.ID, &k.Name, &created, &revoked, &fetched, &k.LastRevision); err != nil {
		return k, err
	}
	k.Created = time.Unix(0, created).UTC()
	if revoked.Valid {
		t := time.Unix(0, revoked.Int64).UTC()
		k.Revoked = &t
	}
	if fetched.Valid {
		t := time.Unix(0, fetched.Int64).UTC()
		k.LastFetch = &t
	}
	return k, nil
}

// List lists every key, oldest first, revoked ones included.
func List(tx *sql.Tx) ([]Key, error) {
	rows, err := tx.Query("SELECT id, name, created, revoked, last_fetch, last_revision FROM relay_keys ORDER BY created, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Key
	for rows.Next() {
		k, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// Revoke revokes a key; it is refused at once (25.5).
func Revoke(tx *sql.Tx, id string, now time.Time) error {
	res, err := tx.Exec("UPDATE relay_keys SET revoked=? WHERE id=? AND revoked IS NULL", now.UnixNano(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordFetch notes a relay's fetch and the revision it now holds (25.14).
func RecordFetch(tx *sql.Tx, id string, at time.Time, revision int64) error {
	_, err := tx.Exec("UPDATE relay_keys SET last_fetch=?, last_revision=? WHERE id=?", at.UnixNano(), revision, id)
	return err
}

// Limiter is a token bucket per key (25.5): Rate tokens a second, up to
// Burst held.
type Limiter struct {
	Rate  float64
	Burst float64
	mu    sync.Mutex
	seen  map[string]*bucket
}

type bucket struct {
	tokens float64
	at     time.Time
}

// NewLimiter makes a limiter; the defaults allow a relay's fetch every
// second with room for a retry (25.10 fetches every two).
func NewLimiter(rate, burst float64) *Limiter {
	return &Limiter{Rate: rate, Burst: burst, seen: map[string]*bucket{}}
}

// Allow takes a token for the key, false when the bucket is empty.
func (l *Limiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.seen[key]
	if b == nil {
		b = &bucket{tokens: l.Burst, at: now}
		l.seen[key] = b
	}
	b.tokens += now.Sub(b.at).Seconds() * l.Rate
	if b.tokens > l.Burst {
		b.tokens = l.Burst
	}
	b.at = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
