package health

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// clockAt is a controllable clock.
type clockAt struct{ t time.Time }

func (c *clockAt) now() time.Time          { return c.t }
func (c *clockAt) advance(d time.Duration) { c.t = c.t.Add(d) }

func newMonitor(t *testing.T, seated map[string]bool) (*Monitor, *clockAt, string) {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "devices"), 0o755)
	m, err := Open(dir, func(d string) (bool, string, string) {
		if seated[d] {
			return true, "Judge 1", "ring-1"
		}
		return false, "", ""
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	c := &clockAt{t: time.Date(2026, 11, 7, 8, 0, 0, 0, time.UTC)}
	m.SetClock(c.now)
	m.ServerVersion = "2.0.0"
	return m, c, dir
}

func healthy() Figures {
	return Figures{AppVersion: "2.0.0", Visible: true, WakeLock: true}
}

// beat sends n heartbeats at the interval with the given RTT.
func beat(m *Monitor, c *clockAt, device string, n int, rtt time.Duration, f Figures) Rating {
	var r Rating
	for i := 0; i < n; i++ {
		c.advance(m.Thresholds().HeartbeatInterval)
		r = m.Heartbeat(device, rtt, f)
		m.Tick()
	}
	return r
}

func TestHealthyDeviceOverADayRaisesNoAlert(t *testing.T) {
	m, c, _ := newMonitor(t, map[string]bool{"d1": true})
	m.Connected("d1", "Tablet 1")
	// A simulated day of heartbeats with ordinary LAN latency and some jitter.
	rtts := []time.Duration{20 * time.Millisecond, 35 * time.Millisecond, 60 * time.Millisecond, 25 * time.Millisecond, 90 * time.Millisecond}
	beats := int(14 * time.Hour / m.Thresholds().HeartbeatInterval)
	for i := 0; i < beats; i++ {
		c.advance(m.Thresholds().HeartbeatInterval)
		f := healthy()
		b := 0.9 - float64(i)/float64(beats)*0.4 // 90% down to 50% over the day
		f.Battery = &b
		if r := m.Heartbeat("d1", rtts[i%len(rtts)], f); r != Good {
			t.Fatalf("beat %d rated %s: %v", i, r, m.Status("d1").Signals)
		}
		if i%100 == 0 {
			m.Tick()
		}
	}
	if alerts := m.Alerts(); len(alerts) != 0 {
		t.Errorf("alerts from a healthy day: %+v", alerts)
	}
	st := m.Status("d1")
	if st.Rating != Good || st.RTTMedian != 35*time.Millisecond || !st.Connected {
		t.Errorf("status %+v", st)
	}
	// History is compacted to one sample per minute beyond the last hour (22.4).
	m.Compact()
	hist, _ := m.History("d1", c.now().Add(-14*time.Hour))
	perMinuteOld := 13 * 60
	lastHour := int(time.Hour / m.Thresholds().HeartbeatInterval)
	if len(hist) > perMinuteOld+lastHour+5 || len(hist) < perMinuteOld {
		t.Errorf("%d samples after compaction (bounds %d..%d)", len(hist), perMinuteOld, perMinuteOld+lastHour+5)
	}
}

func TestPoorClientsAreRatedAndAlertedBeforeFailure(t *testing.T) {
	cases := []struct {
		name   string
		run    func(m *Monitor, c *clockAt)
		rating Rating
		signal string
	}{
		{"high latency", func(m *Monitor, c *clockAt) { beat(m, c, "d", 5, 600*time.Millisecond, healthy()) }, Degraded, "latency"},
		{"jittery", func(m *Monitor, c *clockAt) {
			for i := 0; i < 8; i++ {
				rtt := 20 * time.Millisecond
				if i%2 == 1 {
					rtt = 700 * time.Millisecond
				}
				beat(m, c, "d", 1, rtt, healthy())
			}
		}, Degraded, "varies"},
		{"rising latency", func(m *Monitor, c *clockAt) {
			for i := 0; i < 9; i++ {
				beat(m, c, "d", 1, time.Duration(20+i*40)*time.Millisecond, healthy())
			}
		}, Degraded, "rising"},
		{"packet loss", func(m *Monitor, c *clockAt) {
			beat(m, c, "d", 2, 20*time.Millisecond, healthy())
			c.advance(20 * time.Second) // heartbeats lost
			m.Tick()
		}, Failing, "no heartbeat"},
		{"backgrounded page", func(m *Monitor, c *clockAt) {
			f := healthy()
			f.Visible = false
			beat(m, c, "d", 1, 20*time.Millisecond, f)
		}, Failing, "background"},
		{"low battery", func(m *Monitor, c *clockAt) {
			f := healthy()
			b, ch := 0.12, false
			f.Battery, f.Charging = &b, &ch
			beat(m, c, "d", 1, 20*time.Millisecond, f)
		}, Degraded, "battery 12%"},
		{"old version", func(m *Monitor, c *clockAt) {
			f := healthy()
			f.AppVersion = "1.9.0"
			beat(m, c, "d", 1, 20*time.Millisecond, f)
		}, Degraded, "version 1.9.0"},
		{"clock jump", func(m *Monitor, c *clockAt) {
			f := healthy()
			f.WallJump = time.Hour
			beat(m, c, "d", 1, 20*time.Millisecond, f)
		}, Degraded, "clock jumped"},
		{"reconnects", func(m *Monitor, c *clockAt) {
			f := healthy()
			f.Reconnects = 1
			beat(m, c, "d", 3, 20*time.Millisecond, f)
		}, Degraded, "3 reconnects"},
		{"reloads", func(m *Monitor, c *clockAt) {
			f := healthy()
			f.Reloads = 1
			beat(m, c, "d", 3, 20*time.Millisecond, f)
		}, Degraded, "3 reloads"},
		{"unacknowledged commands", func(m *Monitor, c *clockAt) {
			f := healthy()
			f.Unacked = 4
			beat(m, c, "d", 1, 20*time.Millisecond, f)
		}, Failing, "unacknowledged"},
		{"disconnected", func(m *Monitor, c *clockAt) {
			beat(m, c, "d", 2, 20*time.Millisecond, healthy())
			m.Disconnected("d")
			c.advance(5 * time.Second)
			m.Tick()
		}, Failing, "disconnected"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, c, _ := newMonitor(t, map[string]bool{"d": true})
			m.Connected("d", "Tablet")
			tc.run(m, c)
			st := m.Status("d")
			if st.Rating != tc.rating || !strings.Contains(strings.Join(st.Signals, ";"), tc.signal) {
				t.Errorf("rated %s with %v, want %s with %q", st.Rating, st.Signals, tc.rating, tc.signal)
			}
			alerts := m.Alerts()
			if len(alerts) != 1 || alerts[0].Seat != "Judge 1" || alerts[0].Ring != "ring-1" || alerts[0].Remedy == "" || alerts[0].Cleared != nil {
				t.Fatalf("alert %+v", alerts)
			}
			// Recovery clears the alert, which stays listed until dismissed.
			if tc.name == "disconnected" {
				m.Connected("d", "Tablet")
			}
			// Trends are judged over the window, so recovery takes a window of
			// good heartbeats.
			c.advance(m.Thresholds().Window)
			beat(m, c, "d", 12, 20*time.Millisecond, healthy())
			alerts = m.Alerts()
			if len(alerts) != 1 || alerts[0].Cleared == nil {
				t.Errorf("after recovery %+v (rating %s %v)", alerts, m.Status("d").Rating, m.Status("d").Signals)
			}
			if !m.Dismiss(alerts[0].ID) || len(m.Alerts()) != 0 {
				t.Error("dismiss")
			}
		})
	}
}

// One load of the page is an update, the organizer's reload or a judge's
// refresh, and a second soon after is still no sign of a failing device: the
// alert is for a page that keeps reloading (19.4; task 48).
func TestTwoReloadsRaiseNoAlert(t *testing.T) {
	m, c, _ := newMonitor(t, map[string]bool{"d": true})
	m.Connected("d", "Tablet")
	f := healthy()
	f.Reloads = 1
	beat(m, c, "d", 2, 20*time.Millisecond, f)
	beat(m, c, "d", 5, 20*time.Millisecond, healthy())
	if st := m.Status("d"); st.Rating != Good || len(m.Alerts()) != 0 {
		t.Errorf("two reloads: rated %s with %v, alerts %v", st.Rating, st.Signals, m.Alerts())
	}
}

func TestUnseatedDevicesRaiseNoAlertsAndPauseSuppressesThem(t *testing.T) {
	m, c, _ := newMonitor(t, map[string]bool{"seated": true})
	m.Connected("standby", "Spare")
	f := healthy()
	f.Visible = false
	beat(m, c, "standby", 2, 20*time.Millisecond, f)
	if st := m.Status("standby"); st.Rating != Good || len(m.Alerts()) != 0 {
		t.Errorf("unseated backgrounded device: %s %v", st.Rating, m.Alerts())
	}
	// Overnight pause: a seated device goes to sleep without an alert (19.10).
	m.Connected("seated", "Tablet")
	beat(m, c, "seated", 2, 20*time.Millisecond, healthy())
	m.SetPaused(true)
	m.Disconnected("seated")
	c.advance(10 * time.Hour)
	m.Tick()
	if len(m.Alerts()) != 0 || m.Status("seated").Rating != Good {
		t.Errorf("paused: alerts %v rating %s", m.Alerts(), m.Status("seated").Rating)
	}
	if off, known := m.Offline("seated"); !known || off != 10*time.Hour {
		t.Errorf("offline %v %v", off, known)
	}
	// Resume: the still-disconnected device now alerts.
	m.SetPaused(false)
	m.Tick()
	if a := m.Alerts(); len(a) != 1 || !strings.Contains(a[0].Message, "disconnected") {
		t.Errorf("after resume %+v", a)
	}
}

func TestAlertsAndNoticesSurviveReopen(t *testing.T) {
	m, c, dir := newMonitor(t, map[string]bool{"d": true})
	m.Connected("d", "Tablet")
	beat(m, c, "d", 1, 20*time.Millisecond, healthy())
	m.Disconnected("d")
	c.advance(time.Second)
	m.Tick()
	m.Raise(Alert{Kind: "handover", Message: "head judge seat moved from Laptop A to Laptop B", Ring: "ring-1"})
	m.Notify("d", "message", "Please come to the organizer table")
	m.Notify("d", "identify", "")
	if a := m.Alerts(); len(a) != 2 {
		t.Fatalf("alerts %+v", a)
	}
	m.Close()
	m2, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	if a := m2.Alerts(); len(a) != 2 || a[0].Kind != "handover" {
		t.Errorf("alerts after reopen %+v", a)
	}
	// Notices wait for the device and are delivered once.
	pending := m2.Pending("d")
	if len(pending) != 2 || pending[0].Kind != "message" || pending[1].Kind != "identify" {
		t.Errorf("pending %+v", pending)
	}
	if again := m2.Pending("d"); len(again) != 0 {
		t.Errorf("delivered twice %+v", again)
	}
	// A notice pushed to a connected device is marked by itself; another
	// one waiting for the device still waits.
	m2.Notify("d", "message", "waiting")
	m2.Delivered(m2.Notify("d", "message", "pushed").ID)
	if left := m2.Pending("d"); len(left) != 1 || left[0].Text != "waiting" {
		t.Errorf("after one was delivered: %+v", left)
	}
	// Ready requests and answers.
	m2.Notify("d", "ready", "Ready?")
	if st := m2.Status("d"); st.ReadyAt != nil {
		t.Error("ready before answering")
	}
	m2.ReadyAnswer("d")
	if st := m2.Status("d"); st.ReadyAt == nil {
		t.Error("ready answer not recorded")
	}
	m2.Notify("d", "ready", "Ready?")
	if st := m2.Status("d"); st.ReadyAt != nil {
		t.Error("a new request did not clear the answer")
	}
}

func TestUnconfirmedUpdates(t *testing.T) {
	m, c, _ := newMonitor(t, nil)
	m.Connected("d", "x")
	m.Sent("d", "ring", 7)
	f := healthy()
	f.Applied = map[string]int{"ring": 5}
	beat(m, c, "d", 1, 20*time.Millisecond, f)
	if st := m.Status("d"); st.Unconfirmed != 1 {
		t.Errorf("unconfirmed %d", st.Unconfirmed)
	}
	f.Applied["ring"] = 7
	beat(m, c, "d", 1, 20*time.Millisecond, f)
	if st := m.Status("d"); st.Unconfirmed != 0 {
		t.Errorf("unconfirmed %d after catching up", st.Unconfirmed)
	}
}

// The seat lookup reads the competition store, and a view built inside a
// store read asks the monitor for its figures, so the monitor must never
// call the lookup while holding its lock: with the store's one connection,
// each side would wait for what the other holds and the server would stop
// answering (16.11).
func TestSeatLookupRunsOutsideTheLock(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "devices"), 0o755)
	var m *Monitor
	calls := 0
	m, err := Open(dir, func(string) (bool, string, string) {
		calls++
		if !m.mu.TryLock() {
			t.Error("the seat lookup was called with the monitor's lock held")
			return true, "Judge 1", "ring-1"
		}
		m.mu.Unlock()
		return true, "Judge 1", "ring-1"
	})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Connected("d1", "Tablet 1")
	m.Heartbeat("d1", 20*time.Millisecond, healthy())
	m.Tick()
	m.Disconnected("d1")
	if calls < 4 {
		t.Errorf("the seat lookup ran %d times, want one per evaluation", calls)
	}
}
