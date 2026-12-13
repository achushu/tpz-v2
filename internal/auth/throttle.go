package auth

import (
	"sync"
	"time"
)

// What a Throttle allows: this many sign-ins that did not succeed, one after
// another from one place, and then none from there until the pause has
// passed since the last of them. An organizer who mistypes is not held up,
// and guessing is slowed to ten tries a minute.
const (
	ThrottleAttempts = 5
	ThrottlePause    = 30 * time.Second
)

// Throttle slows the guessing of a password (requirement 21's mischief on
// the venue network). It counts by key, which is the host a sign-in comes
// from, so that one device's guessing does not shut the organizer's own
// laptop out. The zero value is ready to use.
type Throttle struct {
	mu   sync.Mutex
	seen map[string]*attempts
}

type attempts struct {
	n    int
	last time.Time
}

// Allow reports whether the key may try to sign in now, and how long it must
// wait when it may not. An attempt that is allowed counts against the key at
// once, before its outcome is known, so that many attempts started together
// are limited as the same number one after another would be; Succeeded
// forgets them. An attempt that is refused does not count, so that asking
// again does not lengthen the wait.
func (t *Throttle) Allow(key string, now time.Time) (ok bool, wait time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.seen == nil {
		t.seen = map[string]*attempts{}
	}
	// What has waited out its pause is forgotten, which also keeps the map to
	// the keys of the last half minute.
	for k, a := range t.seen {
		if now.Sub(a.last) >= ThrottlePause {
			delete(t.seen, k)
		}
	}
	a := t.seen[key]
	if a == nil {
		a = &attempts{}
		t.seen[key] = a
	}
	if a.n >= ThrottleAttempts {
		return false, ThrottlePause - now.Sub(a.last)
	}
	a.n++
	a.last = now
	return true, 0
}

// Succeeded forgets a key's attempts: it signed in.
func (t *Throttle) Succeeded(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.seen, key)
}
