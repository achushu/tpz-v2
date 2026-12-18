package health

import (
	"context"
	"testing"
	"time"
)

// within fails the test when fn has not returned in a time no lock or disk
// accounts for.
func within(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s waited", what)
	}
}

// What a ring waits for does not wait for the history (22.2): a view is sent
// while the monitor's lock is held, and the ratings are read while a
// heartbeat's sample waits for the disk.
func TestRingsDoNotWaitForTheHistory(t *testing.T) {
	m, c, _ := newMonitor(t, map[string]bool{"d": true})
	m.Connected("d", "Tablet")
	beat(m, c, "d", 1, 20*time.Millisecond, healthy())

	m.mu.Lock()
	within(t, "Sent, with the monitor's lock held", func() { m.Sent("d", "ring", 3) })
	m.mu.Unlock()

	// The history has one connection. With it taken, a heartbeat's sample
	// cannot be written.
	busy, err := m.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c.advance(m.Thresholds().HeartbeatInterval)
	at := c.now()
	written := make(chan struct{})
	go func() { m.Heartbeat("d", 20*time.Millisecond, healthy()); close(written) }()
	within(t, "the heartbeat's figures", func() {
		for !m.Status("d").LastSeen.Equal(at) {
			time.Sleep(time.Millisecond)
		}
	})
	within(t, "a view's ratings, with a sample waiting for the disk", func() {
		m.Status("d")
		m.All()
		m.Alerts()
		m.Sent("d", "ring", 4)
	})
	select {
	case <-written:
		t.Fatal("the heartbeat did not wait for the history's connection: the test shows nothing")
	default:
	}
	busy.Close()
	within(t, "the heartbeat, with the history free again", func() { <-written })
	if hist, _ := m.History("d", at); len(hist) != 1 {
		t.Errorf("%d samples of the heartbeat that waited", len(hist))
	}
}

// The history is thinned a part at a time (22.4, 22.2): one statement over
// all that was due held every ring for a second and more, once an hour.
func TestHistoryIsThinnedAPartAtATime(t *testing.T) {
	m, c, dir := newMonitor(t, nil)
	const devices, beats = 30, 3000 // two and a half hours at three seconds
	interval := m.Thresholds().HeartbeatInterval
	perMinute := int(time.Minute / interval)
	tx, err := m.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for k := beats; k >= 1; k-- {
		at := c.now().Add(-time.Duration(k) * interval).UnixNano()
		for d := range devices {
			if _, err := tx.Exec("INSERT INTO samples(device, at, rtt_ms, figures) VALUES (?, ?, 20, '{}')", "d"+string(rune('A'+d)), at); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	rows := func() int {
		var n int
		if err := m.db.QueryRow("SELECT count(*) FROM samples").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := rows()
	if before != devices*beats {
		t.Fatalf("%d samples written", before)
	}

	// One tick thins one part: about compactSlice samples and the rest of
	// the last minute among them.
	m.Tick()
	if removed := before - rows(); removed == 0 || removed > compactSlice+devices*perMinute {
		t.Errorf("one tick removed %d samples of %d, a part is %d and a minute %d", removed, before, compactSlice, devices*perMinute)
	}
	ticks := 1
	for n := rows(); ; ticks++ {
		m.Tick()
		if now := rows(); now == n {
			break
		} else {
			n = now
		}
		if ticks > before {
			t.Fatal("the compaction does not end")
		}
	}
	// What is left is what one statement left: the last hour whole, and of
	// each minute before it each device's first sample.
	old := (beats - int(time.Hour/interval)) / perMinute // minutes older than the hour
	want := devices * (int(time.Hour/interval) + old)
	if got := rows(); got != want {
		t.Errorf("%d samples after %d ticks, want %d", got, ticks, want)
	}
	due := c.now().Add(-fullHistory).UnixNano()
	var kept, first int
	if err := m.db.QueryRow("SELECT count(*), coalesce(sum(at % 60000000000 = 0), 0) FROM samples WHERE at < ?", due).Scan(&kept, &first); err != nil {
		t.Fatal(err)
	}
	if kept != devices*old || first != kept {
		t.Errorf("of the minutes past the hour %d samples are kept, %d of them a minute's first; want %d", kept, first, devices*old)
	}
	var most int
	m.db.QueryRow("SELECT coalesce(max(n), 0) FROM (SELECT count(*) AS n FROM samples WHERE at < ? GROUP BY device, at / 60000000000)", due).Scan(&most)
	if most != 1 {
		t.Errorf("a device has %d samples in a minute past the hour", most)
	}

	// The next minute that becomes due is thinned by the next tick.
	c.advance(time.Minute)
	m.Tick()
	if got := rows(); got != want-devices*(perMinute-1) {
		t.Errorf("%d samples a minute later, want %d", got, want-devices*(perMinute-1))
	}
	want -= devices * (perMinute - 1)

	// A program started again begins at the oldest sample and finds nothing
	// to remove in what is thinned already.
	m.Close()
	again, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	again.SetClock(c.now)
	again.Compact()
	var n int
	again.db.QueryRow("SELECT count(*) FROM samples").Scan(&n)
	if n != want {
		t.Errorf("%d samples after a restart, want %d", n, want)
	}
	if again.compacted != c.now().Add(-fullHistory).UnixNano() {
		t.Errorf("thinned as far as %d, the hour is at %d", again.compacted, c.now().Add(-fullHistory).UnixNano())
	}
}
