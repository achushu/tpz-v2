package health

import (
	"strings"
	"testing"
	"time"
)

// TestStatsMeasureTheHistoryAndProposeThresholds (task 48, D18): the
// percentiles, gaps and reconnects of a recorded rehearsal are summarised
// per device, and the proposal follows the documented rules — twice the
// 95th percentile with floors, the longest survived gap for missed
// heartbeats — without ever lowering a limit below healthy figures.
func TestStatsMeasureTheHistoryAndProposeThresholds(t *testing.T) {
	m, c, _ := newMonitor(t, map[string]bool{"a": true, "b": true})
	start := c.now()
	// Device a: steady 40 ms with one 1 s spike; device b: 120 ms, jittery,
	// a 20 s Wi-Fi gap and two reconnects.
	for i := 0; i < 100; i++ {
		rtt := 40 * time.Millisecond
		if i == 50 {
			rtt = time.Second
		}
		m.Heartbeat("a", rtt, healthy())
		f := healthy()
		if i == 30 || i == 70 {
			f.Reconnects = 1
		}
		if i == 60 {
			c.advance(20 * time.Second)
		}
		m.Heartbeat("b", 120*time.Millisecond+time.Duration(i%5)*20*time.Millisecond, f)
		c.advance(3 * time.Second)
	}
	s, err := m.Stats(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Devices) != 2 || s.Overall.Samples != 200 {
		t.Fatalf("summary %+v", s.Overall)
	}
	a, b := s.Devices[0], s.Devices[1]
	if a.RTTp50 != 40*time.Millisecond || a.RTTp95 != 40*time.Millisecond || a.RTTMax != time.Second || a.Reconnects != 0 {
		t.Errorf("a %+v", a)
	}
	if b.RTTp50 < 120*time.Millisecond || b.RTTp95 < 180*time.Millisecond || b.Reconnects != 2 || b.Gaps != 1 || b.LongestGap < 20*time.Second {
		t.Errorf("b %+v", b)
	}
	// The proposal: twice the overall p95 (b's 200 ms) is 400 ms; the
	// missed limit tolerates the 20 s gap plus an interval.
	if s.Suggested.LatencyDegraded != 400*time.Millisecond {
		t.Errorf("latency_degraded %s", s.Suggested.LatencyDegraded)
	}
	if s.Suggested.MissedFailing < 23*time.Second || s.Suggested.MissedFailing > 26*time.Second {
		t.Errorf("missed_failing %s", s.Suggested.MissedFailing)
	}
	if s.Suggested.JitterDegraded < 100*time.Millisecond || s.Suggested.LatencyRising != 200*time.Millisecond {
		t.Errorf("jitter %s rising %s", s.Suggested.JitterDegraded, s.Suggested.LatencyRising)
	}
	// Unmeasured limits keep their values.
	if s.Suggested.LowBattery != s.Current.LowBattery || s.Suggested.Window != s.Current.Window {
		t.Error("unmeasured thresholds changed")
	}
	out := s.Render()
	if !strings.Contains(out, "suggested thresholds") || !strings.Contains(out, "latency_degraded") {
		t.Errorf("render:\n%s", out)
	}
	// Too little history proposes nothing.
	m2, _, _ := newMonitor(t, nil)
	s2, _ := m2.Stats(start)
	if s2.Suggested != s2.Current || len(s2.Notes) != 1 {
		t.Errorf("empty history proposed %+v", s2.Suggested)
	}
}
