// Package folder lists the server's folders, for the organizer to choose the
// backup location from (17.5), and answers whether a folder can be written to,
// for the readiness check's store and backup items (19.11). The check is asked every
// few seconds by every organizer page that shows it, and the folder may be a
// USB drive or a network share: one that was writable a moment ago is not
// written to again, and one that does not answer keeps one goroutine waiting
// and no request.
package folder

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// Probe asks folders whether they can be written to. A nil Probe asks the
// file system each time and waits for it.
type Probe struct {
	// Fresh is how long a folder found writable is taken to be so. A folder
	// found not to be is asked again each time: the answer is wanted the
	// moment a drive is put back.
	Fresh time.Duration
	// Patience is how long Check waits for the file system before it says the
	// folder does not answer; zero waits for ever.
	Patience time.Duration

	mu    sync.Mutex
	dirs  map[string]*asked
	now   func() time.Time
	write func(dir string) error
}

// asked is what is known of one folder.
type asked struct {
	okAt  time.Time // when it was last found writable
	run   *run      // the write in progress, if any
	since time.Time // when that write began
}

// run is one write to a folder and its outcome.
type run struct {
	done chan struct{}
	err  error
}

// NewProbe makes a probe with the readiness check's patience: an answer is good
// for half a minute, and two seconds are waited for one.
func NewProbe() *Probe {
	return &Probe{Fresh: 30 * time.Second, Patience: 2 * time.Second}
}

// Check reports why the folder cannot be written to, or nil when it can: a
// file was made in it and removed. A folder that is missing is made.
func (p *Probe) Check(dir string) error {
	if p == nil {
		return write(dir)
	}
	p.mu.Lock()
	if p.dirs == nil {
		p.dirs = map[string]*asked{}
	}
	if p.now == nil {
		p.now = time.Now
	}
	if p.write == nil {
		p.write = write
	}
	a := p.dirs[dir]
	if a == nil {
		a = &asked{}
		p.dirs[dir] = a
	}
	now := p.now()
	if !a.okAt.IsZero() && now.Sub(a.okAt) < p.Fresh {
		p.mu.Unlock()
		return nil
	}
	if a.run == nil {
		// One write at a time for a folder, on a goroutine of its own: a drive
		// that has stopped answering holds that goroutine and nobody else.
		r := &run{done: make(chan struct{})}
		a.run, a.since = r, now
		go func() {
			r.err = p.write(dir)
			p.mu.Lock()
			a.run = nil
			a.okAt = time.Time{}
			if r.err == nil {
				a.okAt = p.now()
			}
			p.mu.Unlock()
			close(r.done)
		}()
	}
	r, since := a.run, a.since
	p.mu.Unlock()

	var late <-chan time.Time
	if p.Patience > 0 {
		t := time.NewTimer(p.Patience)
		defer t.Stop()
		late = t.C
	}
	select {
	case <-r.done:
		return r.err
	case <-late:
		return fmt.Errorf("it has not answered for %s", (now.Sub(since) + p.Patience).Round(time.Second))
	}
}

func write(dir string) error {
	f, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		if os.MkdirAll(dir, 0o755) != nil {
			return err
		}
		if f, err = os.CreateTemp(dir, ".probe-*"); err != nil {
			return err
		}
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return nil
}
