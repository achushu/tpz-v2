package store

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// Stamp is the server time of a log entry (design §6.4, stack.md implementation
// notes). Go's monotonic reading does not survive a process restart, so an
// entry carries the identifier of the run that wrote it, the monotonic
// nanoseconds since that run started, and the wall-clock time. An interval
// within one run is a difference of Mono readings; one that spans runs falls
// back to Wall.
type Stamp struct {
	Run  string
	Mono time.Duration
	Wall time.Time
}

// SameRun reports whether two stamps can be compared by their monotonic
// readings.
func (s Stamp) SameRun(o Stamp) bool { return s.Run != "" && s.Run == o.Run }

// Since returns the interval from o to s. Within one run it is the monotonic
// difference; across runs it is the wall-clock difference and spansRuns is
// true so that the caller can flag it.
func (s Stamp) Since(o Stamp) (d time.Duration, spansRuns bool) {
	if s.SameRun(o) {
		return s.Mono - o.Mono, false
	}
	return s.Wall.Sub(o.Wall), true
}

// Clock supplies stamps. The server uses a Run; tests may supply their own.
type Clock interface {
	Now() Stamp
}

// Run is the clock of one process run: a random identifier and a start
// instant whose monotonic reading every stamp is measured from.
type Run struct {
	ID    string
	start time.Time
}

// NewRun starts a run clock.
func NewRun() *Run {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return &Run{ID: hex.EncodeToString(b[:]), start: time.Now()}
}

// Now returns the current stamp. Mono is taken from Go's monotonic clock, so
// a wall-clock correction on the server cannot move it.
func (r *Run) Now() Stamp {
	now := time.Now()
	return Stamp{Run: r.ID, Mono: now.Sub(r.start), Wall: now.Round(0)}
}
