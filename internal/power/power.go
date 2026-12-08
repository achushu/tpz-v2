// Package power asks the operating system not to sleep while a competition
// is open and reads whether the machine is on mains power (22.3, 19.11,
// stack.md S9). Each platform's call lives behind a build tag; a platform
// without one reports that it cannot, and the readiness check then says
// "check manually" rather than passing.
package power

import "sync"

// Hold is a request against sleep. Release ends it; the program's exit ends
// it too, since the request belongs to the process.
type Hold struct {
	mu      sync.Mutex
	release func()
	held    bool
}

// Inhibit asks the system not to sleep or idle while the hold stands. why is
// shown by systems that list such requests.
func Inhibit(why string) *Hold {
	h := &Hold{}
	release, ok := inhibit(why)
	if ok {
		h.release, h.held = release, true
	}
	return h
}

// Held reports whether the system accepted the request.
func (h *Hold) Held() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.held
}

// Release ends the request. It is safe to call more than once.
func (h *Hold) Release() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.held && h.release != nil {
		h.release()
	}
	h.held = false
}

// OnMains reports whether the machine runs on mains power; known is false
// where the platform cannot say, and on machines without a battery it is
// true with mains true.
func OnMains() (mains, known bool) { return onMains() }

// Supported reports whether this platform build can hold the system awake.
func Supported() bool { return supported }
