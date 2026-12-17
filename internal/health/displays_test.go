package health

import (
	"strings"
	"testing"
	"time"
)

// A ring's display is rated for the readiness check (19.11) by its ring and
// host, leaves the list when it goes away or falls silent, and is neither a
// device nor a reason for an alert.
func TestDisplaysAreRatedByRingAndHost(t *testing.T) {
	m, c, _ := newMonitor(t, nil)
	const host = "10.0.0.5"
	beats := func(n int, f Figures) {
		for range n {
			c.advance(m.Thresholds().HeartbeatInterval)
			m.DisplayHeartbeat("ring-1", host, 20*time.Millisecond, f)
		}
	}
	one := func(want Rating, signal string) {
		t.Helper()
		got := m.Displays("ring-1")
		if len(got) != 1 || got[0].Label != host || got[0].Rating != want || !strings.Contains(strings.Join(got[0].Signals, ";"), signal) {
			t.Fatalf("displays %+v, want one rated %s with %q", got, want, signal)
		}
	}
	m.DisplayConnected("ring-1", host)
	beats(2, healthy())
	one(Good, "")
	if got := m.Displays("ring-2"); len(got) != 0 {
		t.Errorf("another ring's displays %+v", got)
	}
	f := healthy()
	f.Visible = false
	beats(1, f)
	one(Failing, "background")

	// A reconnect keeps the figures, so a display that keeps dropping shows;
	// the old connection may end after the new one began.
	f = healthy()
	f.Reconnects = 1
	for range 3 {
		m.DisplayConnected("ring-1", host)
		m.DisplayDisconnected("ring-1", host)
		beats(1, f)
	}
	one(Degraded, "3 reconnects")

	// Silent without closing: switched off at the wall.
	c.advance(m.Thresholds().MissedFailing + time.Second)
	if got := m.Displays("ring-1"); len(got) != 0 {
		t.Errorf("a silent display is listed: %+v", got)
	}
	beats(1, healthy())
	if got := m.Displays("ring-1"); len(got) != 1 {
		t.Errorf("a display heard from again is not listed: %+v", got)
	}

	m.DisplayDisconnected("ring-1", host)
	beats(1, healthy()) // measured before the connection ended
	if got := m.Displays("ring-1"); len(got) != 0 {
		t.Errorf("a closed display is listed: %+v", got)
	}
	if all := m.All(); len(all) != 0 {
		t.Errorf("a display is counted among the devices: %+v", all)
	}
	if a := m.Alerts(); len(a) != 0 {
		t.Errorf("a display raised %+v", a)
	}
	// What is gone for longer than the window is forgotten.
	c.advance(m.Thresholds().Window + time.Second)
	m.DisplayConnected("ring-2", host)
	if len(m.displays) != 1 {
		t.Errorf("%d displays kept, want 1", len(m.displays))
	}
}
