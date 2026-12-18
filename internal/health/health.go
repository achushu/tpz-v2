// Package health is the device health monitor (design §2.6, §6.5, §6.8;
// Requirement 19). It takes heartbeats and the gateway's own measurements,
// keeps a rolling window per device, rates each device good, degraded or
// failing with organizer-adjustable thresholds, looks for early-warning
// trends, raises and clears alerts, and keeps per-device history in the
// location's devices/ folder, apart from the competition log. It holds no
// competition state and its failure cannot affect scoring.
package health

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Figures are what a client reports with each heartbeat (design §6.5),
// fixed-size and cheap (19.9).
type Figures struct {
	// Unacked commands, unsent queued inputs, last view revision applied
	// per view.
	Unacked int            `json:"unacked"`
	Queued  int            `json:"queued"`
	Applied map[string]int `json:"applied,omitempty"`
	// Reconnects and reloads since the last heartbeat; time since load;
	// client errors since load.
	Reconnects int           `json:"reconnects"`
	Reloads    int           `json:"reloads"`
	SinceLoad  time.Duration `json:"since_load"`
	Errors     int           `json:"errors"`
	// Wall-clock offset from server time and any jump detected.
	WallOffset time.Duration `json:"wall_offset"`
	WallJump   time.Duration `json:"wall_jump,omitempty"`
	// Application and page state.
	AppVersion string   `json:"app_version"`
	Visible    bool     `json:"visible"`
	WakeLock   bool     `json:"wake_lock"`
	Battery    *float64 `json:"battery,omitempty"` // 0..1
	Charging   *bool    `json:"charging,omitempty"`
	// On the first heartbeat after loading.
	Browser string `json:"browser,omitempty"`
	OS      string `json:"os,omitempty"`
	Screen  string `json:"screen,omitempty"`
}

// Sample is one heartbeat with what the server measured.
type Sample struct {
	At  time.Time     `json:"at"`
	RTT time.Duration `json:"rtt"`
	Figures
}

// Rating is a device's health rating (19.3).
type Rating string

const (
	Good     Rating = "good"
	Degraded Rating = "degraded"
	Failing  Rating = "failing"
	Unknown  Rating = "unknown" // never heard from
)

// Thresholds are the organizer-adjustable limits (19.3, D18). The reload
// limit among the defaults was set from the first competition's record; the
// others are placeholders until a rehearsal sets them (task 48).
type Thresholds struct {
	HeartbeatInterval time.Duration `json:"heartbeat_interval"`
	// Failing when no heartbeat for this long, or an unacknowledged
	// command older than UnackedFailing.
	MissedFailing  time.Duration `json:"missed_failing"`
	UnackedFailing int           `json:"unacked_failing"`
	// Degraded signals.
	LatencyDegraded time.Duration `json:"latency_degraded"`
	JitterDegraded  time.Duration `json:"jitter_degraded"`
	// Rising latency: the newest third of the window above the oldest third
	// by this much.
	LatencyRising      time.Duration `json:"latency_rising"`
	ReconnectsDegraded int           `json:"reconnects_degraded"` // per window
	ReloadsDegraded    int           `json:"reloads_degraded"`
	QueuedDegraded     int           `json:"queued_degraded"`
	LowBattery         float64       `json:"low_battery"`
	ClockJump          time.Duration `json:"clock_jump"`
	ErrorsDegraded     int           `json:"errors_degraded"`
	// Window is the rolling window the trends are judged over.
	Window time.Duration `json:"window"`
}

// DefaultThresholds are the working defaults. Three page loads in a window,
// each load counted once by the device: one is an update, the organizer's
// reload or a judge's refresh, two is that and a refresh after it, and a
// third within the window is a page that keeps reloading (task 48).
func DefaultThresholds() Thresholds {
	return Thresholds{
		HeartbeatInterval: 3 * time.Second, MissedFailing: 15 * time.Second, UnackedFailing: 3,
		LatencyDegraded: 400 * time.Millisecond, JitterDegraded: 200 * time.Millisecond, LatencyRising: 150 * time.Millisecond,
		ReconnectsDegraded: 3, ReloadsDegraded: 3, QueuedDegraded: 5, LowBattery: 0.2, ClockJump: 2 * time.Second, ErrorsDegraded: 3,
		Window: 3 * time.Minute,
	}
}

// Alert is an organizer alert (19.4, 19.5, 25.14).
type Alert struct {
	ID        int64      `json:"id"`
	Device    string     `json:"device,omitempty"`
	Seat      string     `json:"seat,omitempty"`
	Ring      string     `json:"ring,omitempty"`
	Kind      string     `json:"kind"`
	Message   string     `json:"message"`
	Remedy    string     `json:"remedy,omitempty"`
	Raised    time.Time  `json:"raised"`
	Cleared   *time.Time `json:"cleared,omitempty"`
	Dismissed bool       `json:"dismissed,omitempty"`
}

// Status is a device's current health as the operations view shows it.
type Status struct {
	Device      string        `json:"device"`
	Label       string        `json:"label,omitempty"`
	Connected   bool          `json:"connected"`
	LastSeen    time.Time     `json:"last_seen"`
	Since       time.Time     `json:"connected_since,omitempty"`
	Rating      Rating        `json:"rating"`
	Signals     []string      `json:"signals,omitempty"`
	RTT         time.Duration `json:"rtt"`
	RTTMedian   time.Duration `json:"rtt_median"`
	Jitter      time.Duration `json:"jitter"`
	Missed      int           `json:"missed"`
	Unconfirmed int           `json:"unconfirmed"` // updates sent and not confirmed
	Last        *Figures      `json:"figures,omitempty"`
	ReadyAt     *time.Time    `json:"ready_at,omitempty"`
}

// Seated tells the monitor whether a device holds a seat (a backgrounded
// seated device is failing; an unseated one is not).
//
// It reads the competition store, so the monitor never calls it while
// holding its own lock: a view or a readiness check asks the monitor for its
// figures from inside a store read, and the store has one connection. Calling
// out under the lock would have each side wait for what the other holds.
type Seated func(device string) (seated bool, seat, ring string)

// seating is a device's seat as Seated answered, read before the lock is
// taken. It can be one command behind the store; the next heartbeat or tick
// evaluates the device again.
type seating struct {
	seated     bool
	seat, ring string
}

func (m *Monitor) seatingOf(device string) seating {
	var s seating
	s.seated, s.seat, s.ring = m.seated(device)
	return s
}

// Monitor is the health monitor for one competition.
//
// Its lock is taken by what the rings wait for: a view of a head judge is
// built with its seats' ratings, and a view is sent with Sent. So the lock is
// never held while the history is written, which takes as long as the disk
// does: a heartbeat writes its sample after releasing it, the compaction runs
// beside it, and Sent has a lock of its own. What is written under it is
// rare: an alert, a notice, a device seen for the first time.
type Monitor struct {
	mu         sync.Mutex
	location   string
	db         *sql.DB
	devices    map[string]*state
	alerts     []*Alert
	nextAlert  int64
	thresholds Thresholds
	paused     bool
	seated     Seated
	// ServerVersion is compared with each device's application version.
	ServerVersion string
	now           func() time.Time
	// Revisions sent per device per view, for the unconfirmed count, under
	// a lock of their own: every view sent to a device is noted here, on the
	// goroutine that committed the command. It is taken after mu when both are.
	sentMu sync.Mutex
	sent   map[string]map[string]int
	// How far the history has been thinned (see compactStep), in nanoseconds
	// and on a whole minute; zero until the first step has looked. The lock
	// keeps a step to itself and is taken before mu.
	compactMu sync.Mutex
	compacted int64
	// The ring displays (19.11), see displays.go.
	displays map[displayKey]*display
}

type state struct {
	label     string
	connected bool
	since     time.Time
	lastSeen  time.Time
	lastDisco time.Time
	samples   []Sample
	missed    int
	rating    Rating
	signals   []string
	readyAt   *time.Time
}

// HistoryFile is the health history database inside the devices folder.
const HistoryFile = "health.sqlite"

// Open opens the monitor over the location's devices/health.sqlite.
func Open(location string, seated Seated) (*Monitor, error) {
	m := &Monitor{location: location, devices: map[string]*state{}, thresholds: DefaultThresholds(), seated: seated, now: time.Now, sent: map[string]map[string]int{}, displays: map[displayKey]*display{}}
	if m.seated == nil {
		m.seated = func(string) (bool, string, string) { return false, "", "" }
	}
	if err := m.open(); err != nil {
		return nil, err
	}
	return m, nil
}

// open opens the history database and loads the open alerts.
func (m *Monitor) open() error {
	location := m.location
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	dsn := "file:" + filepath.ToSlash(filepath.Join(location, "devices", HistoryFile)) + "?" + q.Encode()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS samples (device TEXT NOT NULL, at INTEGER NOT NULL, rtt_ms INTEGER NOT NULL, figures TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS samples_device ON samples(device, at)`,
		// For the compaction, which takes the history a few minutes at a time.
		`CREATE INDEX IF NOT EXISTS samples_at ON samples(at)`,
		`CREATE TABLE IF NOT EXISTS alerts (id INTEGER PRIMARY KEY, device TEXT, seat TEXT, ring TEXT, kind TEXT NOT NULL, message TEXT NOT NULL, remedy TEXT, raised INTEGER NOT NULL, cleared INTEGER, dismissed INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS notices (id INTEGER PRIMARY KEY, device TEXT NOT NULL, kind TEXT NOT NULL, text TEXT NOT NULL, created INTEGER NOT NULL, delivered INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS seen (device TEXT PRIMARY KEY, label TEXT NOT NULL, first INTEGER NOT NULL, last INTEGER NOT NULL)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return fmt.Errorf("health schema: %w", err)
		}
	}
	m.db, m.alerts, m.nextAlert = db, nil, 0
	// Open alerts survive a restart.
	rows, err := db.Query("SELECT id, device, seat, ring, kind, message, remedy, raised FROM alerts WHERE cleared IS NULL AND dismissed=0 ORDER BY id")
	if err == nil {
		for rows.Next() {
			a := &Alert{}
			var raised int64
			var dev, seat, ring, remedy sql.NullString
			if rows.Scan(&a.ID, &dev, &seat, &ring, &a.Kind, &a.Message, &remedy, &raised) == nil {
				a.Device, a.Seat, a.Ring, a.Remedy = dev.String, seat.String, ring.String, remedy.String
				a.Raised = time.Unix(0, raised).UTC()
				m.alerts = append(m.alerts, a)
				if a.ID >= m.nextAlert {
					m.nextAlert = a.ID
				}
			}
		}
		rows.Close()
	}
	db.QueryRow("SELECT coalesce(max(id), 0) FROM alerts").Scan(&m.nextAlert)
	return nil
}

// Close closes the history database.
func (m *Monitor) Close() error { return m.db.Close() }

// Replace adopts the devices folder of a restored competition (17.6): the
// history database is closed, the restored files take its place and it is
// reopened with their alerts. Device states held in memory are dropped;
// devices reappear as they reconnect. A restored competition with no
// history leaves an empty database.
func (m *Monitor) Replace(from string) error {
	m.compactMu.Lock()
	defer m.compactMu.Unlock()
	m.compacted = 0 // another history, thinned as far as it was
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.db.Close(); err != nil {
		return err
	}
	dir := filepath.Join(m.location, "devices")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		os.Remove(filepath.Join(dir, HistoryFile+suffix))
		src := filepath.Join(from, HistoryFile+suffix)
		if _, err := os.Stat(src); err == nil {
			if err := os.Rename(src, filepath.Join(dir, HistoryFile+suffix)); err != nil {
				return err
			}
		}
	}
	m.devices = map[string]*state{}
	m.sentMu.Lock()
	m.sent = map[string]map[string]int{}
	m.sentMu.Unlock()
	return m.open()
}

// SetClock replaces the clock, for tests.
func (m *Monitor) SetClock(now func() time.Time) { m.mu.Lock(); m.now = now; m.mu.Unlock() }

// SetThresholds replaces the thresholds (19.3).
func (m *Monitor) SetThresholds(t Thresholds) { m.mu.Lock(); m.thresholds = t; m.mu.Unlock() }

// Thresholds returns the current thresholds.
func (m *Monitor) Thresholds() Thresholds { m.mu.Lock(); defer m.mu.Unlock(); return m.thresholds }

// SetPaused suppresses disconnection and background alerts while the
// competition is paused (19.10); history is still kept.
func (m *Monitor) SetPaused(paused bool) { m.mu.Lock(); m.paused = paused; m.mu.Unlock() }

// Paused reports the pause state.
func (m *Monitor) Paused() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.paused }

func (m *Monitor) dev(id string) *state {
	st, ok := m.devices[id]
	if !ok {
		st = &state{rating: Unknown}
		m.devices[id] = st
	}
	return st
}

// Connected records a device's connection.
func (m *Monitor) Connected(device, label string) {
	seat := m.seatingOf(device)
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	st := m.dev(device)
	st.connected, st.since, st.lastSeen, st.missed = true, now, now, 0
	if label != "" {
		st.label = label
	}
	m.db.Exec("INSERT INTO seen(device, label, first, last) VALUES (?, ?, ?, ?) ON CONFLICT(device) DO UPDATE SET label=excluded.label, last=excluded.last", device, st.label, now.UnixNano(), now.UnixNano())
	m.evaluate(device, st, seat)
}

// Disconnected records a device's connection dropping. Seats belong to
// devices, not connections, so nothing else changes (4.8).
func (m *Monitor) Disconnected(device string) {
	seat := m.seatingOf(device)
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.dev(device)
	st.connected, st.lastDisco = false, m.now()
	m.evaluate(device, st, seat)
}

// Offline reports how long a device has been disconnected, for the head
// judge seat's abandonment rule (4.9).
func (m *Monitor) Offline(device string) (time.Duration, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.devices[device]
	if !ok {
		return 0, false
	}
	if st.connected {
		return 0, true
	}
	return m.now().Sub(st.lastDisco), true
}

// Heartbeat takes a device's figures and the round trip the gateway
// measured, and rates the device.
func (m *Monitor) Heartbeat(device string, rtt time.Duration, f Figures) Rating {
	seat := m.seatingOf(device)
	fig, _ := json.Marshal(f)
	m.mu.Lock()
	now := m.now()
	st := m.dev(device)
	st.lastSeen, st.connected, st.missed = now, true, 0
	st.add(Sample{At: now, RTT: rtt, Figures: f}, m.thresholds.Window)
	m.evaluate(device, st, seat)
	rating, db := st.rating, m.db
	m.mu.Unlock()
	// The history is written with the lock released (see Monitor): some
	// thirty devices a second write here, and each would hold up the rings'
	// views for as long as the disk took. A history exchanged meanwhile
	// (Replace) refuses the sample, which was the old competition's.
	db.Exec("INSERT INTO samples(device, at, rtt_ms, figures) VALUES (?, ?, ?, ?)", device, now.UnixNano(), rtt.Milliseconds(), string(fig))
	db.Exec("UPDATE seen SET last=? WHERE device=?", now.UnixNano(), device)
	return rating
}

// add keeps a sample, and drops those that have left the rolling window.
func (st *state) add(s Sample, window time.Duration) {
	st.samples = append(st.samples, s)
	cut := s.At.Add(-window)
	for len(st.samples) > 0 && st.samples[0].At.Before(cut) {
		st.samples = st.samples[1:]
	}
}

// Sent records that a view revision was sent to a device, for the count of
// updates not yet confirmed (19.2). It waits for nothing but another Sent
// (see Monitor).
func (m *Monitor) Sent(device, view string, revision int) {
	m.sentMu.Lock()
	defer m.sentMu.Unlock()
	if m.sent[device] == nil {
		m.sent[device] = map[string]int{}
	}
	m.sent[device][view] = revision
}

// Tick evaluates every device against the clock: missed heartbeats and
// alerts that should clear. Then it thins a part of the history that is due
// (22.4). The gateway calls it every heartbeat interval.
func (m *Monitor) Tick() {
	m.evaluateAll()
	m.compactStep()
}

func (m *Monitor) evaluateAll() {
	// Seats are read before the lock is taken (see Seated). A device first
	// heard from in between is evaluated by its own connection.
	m.mu.Lock()
	ids := make([]string, 0, len(m.devices))
	for id := range m.devices {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	seats := make(map[string]seating, len(ids))
	for _, id := range ids {
		seats[id] = m.seatingOf(id)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for id, st := range m.devices {
		seat, ok := seats[id]
		if !ok {
			continue
		}
		if st.connected && now.Sub(st.lastSeen) > m.thresholds.HeartbeatInterval {
			st.missed = int(now.Sub(st.lastSeen) / m.thresholds.HeartbeatInterval)
		}
		m.evaluate(id, st, seat)
	}
}

// rate works out the rating and its signals from what is known of a device
// (19.3). inUse says whether somebody depends on its page being in front: a
// seated device's or a ring display's.
func (m *Monitor) rate(st *state, inUse bool) {
	t := m.thresholds
	now := m.now()
	var signals []string
	rating := Good
	degrade := func(s string) {
		signals = append(signals, s)
		if rating == Good {
			rating = Degraded
		}
	}
	fail := func(s string) {
		signals = append(signals, s)
		rating = Failing
	}
	if len(st.samples) == 0 && !st.connected {
		st.rating, st.signals = Unknown, nil
		return
	}
	if !st.connected {
		if !m.paused {
			fail(fmt.Sprintf("disconnected for %s", now.Sub(st.lastDisco).Round(time.Second)))
		}
	} else if gap := now.Sub(st.lastSeen); gap > t.MissedFailing && !m.paused {
		fail(fmt.Sprintf("no heartbeat for %s", gap.Round(time.Second)))
	}
	if n := len(st.samples); n > 0 {
		last := st.samples[n-1]
		if inUse && !last.Visible && !m.paused {
			fail("page in the background while seated")
		}
		if last.Unacked >= t.UnackedFailing {
			fail(fmt.Sprintf("%d commands unacknowledged", last.Unacked))
		}
		rtts := make([]time.Duration, n)
		for i, s := range st.samples {
			rtts[i] = s.RTT
		}
		median, jitter := stats(rtts)
		if median > t.LatencyDegraded {
			degrade(fmt.Sprintf("latency %s", median.Round(time.Millisecond)))
		}
		if jitter > t.JitterDegraded {
			degrade(fmt.Sprintf("latency varies by %s", jitter.Round(time.Millisecond)))
		}
		if n >= 6 {
			third := n / 3
			oldM, _ := stats(rtts[:third])
			newM, _ := stats(rtts[n-third:])
			if newM-oldM > t.LatencyRising {
				degrade(fmt.Sprintf("latency rising (%s to %s)", oldM.Round(time.Millisecond), newM.Round(time.Millisecond)))
			}
		}
		reconnects, reloads := 0, 0
		for _, s := range st.samples {
			reconnects += s.Reconnects
			reloads += s.Reloads
		}
		if reconnects >= t.ReconnectsDegraded {
			degrade(fmt.Sprintf("%d reconnects in %s", reconnects, t.Window))
		}
		if reloads >= t.ReloadsDegraded {
			degrade(fmt.Sprintf("%d reloads in %s", reloads, t.Window))
		}
		if last.Queued >= t.QueuedDegraded {
			degrade(fmt.Sprintf("%d inputs queued unsent", last.Queued))
		}
		if last.Battery != nil && *last.Battery < t.LowBattery && (last.Charging == nil || !*last.Charging) {
			degrade(fmt.Sprintf("battery %.0f%% and not charging", *last.Battery*100))
		}
		if m.ServerVersion != "" && last.AppVersion != "" && last.AppVersion != m.ServerVersion {
			degrade(fmt.Sprintf("application version %s, server %s", last.AppVersion, m.ServerVersion))
		}
		if last.WallJump > t.ClockJump || -last.WallJump > t.ClockJump {
			degrade(fmt.Sprintf("clock jumped %s", last.WallJump.Round(time.Millisecond)))
		}
		if last.Errors >= t.ErrorsDegraded {
			degrade(fmt.Sprintf("%d client errors", last.Errors))
		}
	}
	st.rating, st.signals = rating, signals
}

// evaluate rates a device and raises or clears its alert (19.3, 19.4).
func (m *Monitor) evaluate(id string, st *state, held seating) {
	seated, seat, ring := held.seated, held.seat, held.ring
	m.rate(st, seated)
	rating, signals := st.rating, st.signals
	if rating == Unknown {
		return
	}
	// Alerts for seated devices (19.4); cleared when the device is good again.
	open := m.openAlert(id, "health")
	switch {
	case seated && rating != Good && open == nil:
		remedy := "put a standby device into the seat"
		if rating == Degraded {
			remedy = "have a standby device ready; watch the seat"
		}
		m.raise(&Alert{Device: id, Seat: seat, Ring: ring, Kind: "health", Message: fmt.Sprintf("%s is %s: %s", m.labelOf(id), rating, joinSignals(signals)), Remedy: remedy})
	case open != nil && (rating == Good || !seated):
		m.clear(open)
	case open != nil:
		open.Message = fmt.Sprintf("%s is %s: %s", m.labelOf(id), rating, joinSignals(signals))
	}
}

func (m *Monitor) labelOf(id string) string {
	if st, ok := m.devices[id]; ok && st.label != "" {
		return st.label
	}
	return "device " + id
}

func joinSignals(s []string) string {
	if len(s) == 0 {
		return "no signals"
	}
	out := ""
	for i, x := range s {
		if i > 0 {
			out += "; "
		}
		out += x
	}
	return out
}

func stats(rtts []time.Duration) (median, jitter time.Duration) {
	if len(rtts) == 0 {
		return 0, 0
	}
	sorted := append([]time.Duration{}, rtts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	median = sorted[len(sorted)/2]
	var dev time.Duration
	for _, r := range rtts {
		d := r - median
		if d < 0 {
			d = -d
		}
		dev += d
	}
	return median, dev / time.Duration(len(rtts))
}

// ---- alerts ----

func (m *Monitor) openAlert(device, kind string) *Alert {
	for _, a := range m.alerts {
		if a.Device == device && a.Kind == kind && a.Cleared == nil && !a.Dismissed {
			return a
		}
	}
	return nil
}

func (m *Monitor) raise(a *Alert) {
	m.nextAlert++
	a.ID, a.Raised = m.nextAlert, m.now()
	m.alerts = append(m.alerts, a)
	m.db.Exec("INSERT INTO alerts(id, device, seat, ring, kind, message, remedy, raised) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", a.ID, a.Device, a.Seat, a.Ring, a.Kind, a.Message, a.Remedy, a.Raised.UnixNano())
}

func (m *Monitor) clear(a *Alert) {
	now := m.now()
	a.Cleared = &now
	m.db.Exec("UPDATE alerts SET cleared=? WHERE id=?", now.UnixNano(), a.ID)
}

// Raise raises an alert from outside the ratings: a head judge handover
// (4.9), a relay that stopped fetching (25.14), a server clock correction.
func (m *Monitor) Raise(a Alert) Alert {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.raise(&a)
	return a
}

// Open reports whether an alert of the kind is open for the device (or the
// relay named as one).
func (m *Monitor) Open(device, kind string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.openAlert(device, kind) != nil
}

// Clear clears the open alert of the kind for the device, if any; it stays
// listed until dismissed (19.5).
func (m *Monitor) Clear(device, kind string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a := m.openAlert(device, kind); a != nil {
		m.clear(a)
	}
}

// Alerts lists alerts, open ones first, newest first; cleared ones are kept
// for review until dismissed (19.5).
func (m *Monitor) Alerts() []Alert {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Alert
	for i := len(m.alerts) - 1; i >= 0; i-- {
		if !m.alerts[i].Dismissed {
			out = append(out, *m.alerts[i])
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Cleared == nil && out[j].Cleared != nil })
	return out
}

// Dismiss removes an alert from the list (19.5).
func (m *Monitor) Dismiss(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.alerts {
		if a.ID == id {
			a.Dismissed = true
			m.db.Exec("UPDATE alerts SET dismissed=1 WHERE id=?", id)
			return true
		}
	}
	return false
}

// ---- status and history ----

// Status returns a device's current status.
func (m *Monitor) Status(device string) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status(device)
}

func (m *Monitor) status(device string) Status {
	st, ok := m.devices[device]
	if !ok {
		return Status{Device: device, Rating: Unknown}
	}
	return m.statusOf(device, st)
}

func (m *Monitor) statusOf(device string, st *state) Status {
	s := Status{Device: device, Label: st.label, Connected: st.connected, LastSeen: st.lastSeen, Since: st.since, Rating: st.rating, Signals: st.signals, Missed: st.missed, ReadyAt: st.readyAt}
	if n := len(st.samples); n > 0 {
		last := st.samples[n-1]
		f := last.Figures
		s.Last, s.RTT = &f, last.RTT
		rtts := make([]time.Duration, n)
		for i, x := range st.samples {
			rtts[i] = x.RTT
		}
		s.RTTMedian, s.Jitter = stats(rtts)
		m.sentMu.Lock()
		for view, sent := range m.sent[device] {
			if sent > f.Applied[view] {
				s.Unconfirmed++
			}
		}
		m.sentMu.Unlock()
	}
	return s
}

// All returns every device the monitor has heard from, by device id.
func (m *Monitor) All() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := slices.Sorted(maps.Keys(m.devices))
	out := make([]Status, 0, len(ids))
	for _, id := range ids {
		out = append(out, m.status(id))
	}
	return out
}

// History returns a device's stored samples since a time (19.8).
func (m *Monitor) History(device string, since time.Time) ([]Sample, error) {
	rows, err := m.db.Query("SELECT at, rtt_ms, figures FROM samples WHERE device=? AND at>=? ORDER BY at", device, since.UnixNano())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sample
	for rows.Next() {
		var at, rtt int64
		var fig string
		if err := rows.Scan(&at, &rtt, &fig); err != nil {
			return nil, err
		}
		s := Sample{At: time.Unix(0, at).UTC(), RTT: time.Duration(rtt) * time.Millisecond}
		json.Unmarshal([]byte(fig), &s.Figures)
		out = append(out, s)
	}
	return out, rows.Err()
}

// The history keeps every sample of the last hour and, of what is older, one
// a minute for each device, so that neither a long day nor a long idle period
// grows storage (22.4).
const (
	fullHistory = time.Hour
	// compactSlice is about how many samples one step looks at. With 120
	// devices a minute of history is 2,400, so a step in a running
	// competition thins the one minute that has just become due.
	compactSlice = 2000
)

// compactStep thins the next part of the history that is due, and reports
// whether more is. A part is whole minutes, from where the step before ended,
// holding about compactSlice samples: it takes milliseconds, however much
// there is to catch up with after a start or a night without a tick, where
// one statement over an hour of 120 devices' samples took a second and a half.
//
// No lock of the monitor is held while it writes (see Monitor). The
// heartbeats' samples wait for it, each on its own goroutine, since the
// history has one connection.
//
// Where the last run of the program ended is not kept: the first step starts
// at the oldest sample, and goes through what is thinned already without
// finding anything to remove.
func (m *Monitor) compactStep() (more bool) {
	m.compactMu.Lock()
	defer m.compactMu.Unlock()
	m.mu.Lock()
	db, now := m.db, m.now()
	m.mu.Unlock()
	const minute = int64(time.Minute)
	due := now.Add(-fullHistory).UnixNano() / minute * minute
	if m.compacted == 0 {
		var first sql.NullInt64
		if err := db.QueryRow("SELECT min(at) FROM samples").Scan(&first); err != nil {
			return false
		}
		m.compacted = due // with no sample older, there is nothing before it
		if first.Valid && first.Int64 < due {
			m.compacted = first.Int64 / minute * minute
		}
	}
	if m.compacted >= due {
		return false
	}
	// The part ends with the minute of the sample that fills it, so that no
	// minute is thinned in two halves, which would leave it two samples.
	end := due
	var last int64
	switch err := db.QueryRow("SELECT at FROM samples WHERE at >= ? AND at < ? ORDER BY at LIMIT 1 OFFSET ?", m.compacted, due, compactSlice).Scan(&last); {
	case err == nil:
		end = last/minute*minute + minute
	case !errors.Is(err, sql.ErrNoRows):
		return false
	}
	if _, err := db.Exec(thinSamples("at >= ? AND at < ?"), m.compacted, end, m.compacted, end); err != nil {
		return false
	}
	m.compacted = end
	return end < due
}

// thinSamples is the statement that leaves, of the samples the condition
// selects, the first of each minute for each device. The condition stands in
// it twice, and so do its arguments.
func thinSamples(where string) string {
	return "DELETE FROM samples WHERE " + where + " AND rowid NOT IN (SELECT min(rowid) FROM samples WHERE " + where + " GROUP BY device, at / 60000000000)"
}

// ThinHistory thins a copy of the history database all through, the last hour
// too, to what the history keeps of anything older: one sample a minute for
// each device. It is for the scheduled backups (17.5), which are taken every
// quarter of an hour and kept by the hundred, and would each carry an hour of
// every device's samples. A restored history is then what the history here
// becomes within the hour; alerts, notices and the devices seen are as they
// were. It is never the history in use: path is a copy nothing else has open.
func ThinHistory(path string) error {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(thinSamples("true")); err != nil {
		return err
	}
	// The pages the samples left are given back, or the copy stays its size.
	_, err = db.Exec("VACUUM")
	return err
}

// ThinCopy is ThinHistory for store.ExportInfo's Devices: of the databases of
// the devices folder it thins the history, by its name there.
func ThinCopy(name, path string) error {
	if name != HistoryFile {
		return nil
	}
	return ThinHistory(path)
}

// Compact thins everything that is due now, for tests.
func (m *Monitor) Compact() {
	for m.compactStep() {
	}
}

// ---- notices and ready requests ----

// Notice is a device command that is delivered, not logged (19.7): identify,
// message, reload, and the "Ready?" request (19.13). A device that is not
// connected receives it when it returns.
type Notice struct {
	ID      int64     `json:"id"`
	Device  string    `json:"device"`
	Kind    string    `json:"kind"`
	Text    string    `json:"text,omitempty"`
	Created time.Time `json:"created"`
}

// Notify queues a notice for a device.
func (m *Monitor) Notify(device, kind, text string) Notice {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	res, _ := m.db.Exec("INSERT INTO notices(device, kind, text, created) VALUES (?, ?, ?, ?)", device, kind, text, now.UnixNano())
	id, _ := res.LastInsertId()
	if kind == "ready" {
		m.dev(device).readyAt = nil
	}
	return Notice{ID: id, Device: device, Kind: kind, Text: text, Created: now}
}

// Delivered marks one notice as delivered: it was pushed to a device that is
// connected, and is not to be sent again at the device's next hello. Other
// notices waiting for the device stay waiting.
func (m *Monitor) Delivered(id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.db.Exec("UPDATE notices SET delivered=1 WHERE id=?", id)
}

// Pending returns a device's undelivered notices and marks them delivered.
func (m *Monitor) Pending(device string) []Notice {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, err := m.db.Query("SELECT id, kind, text, created FROM notices WHERE device=? AND delivered=0 ORDER BY id", device)
	if err != nil {
		return nil
	}
	var out []Notice
	for rows.Next() {
		var n Notice
		var created int64
		if rows.Scan(&n.ID, &n.Kind, &n.Text, &created) == nil {
			n.Device, n.Created = device, time.Unix(0, created).UTC()
			out = append(out, n)
		}
	}
	rows.Close()
	for _, n := range out {
		m.db.Exec("UPDATE notices SET delivered=1 WHERE id=?", n.ID)
	}
	return out
}

// ReadyAnswer records a device's one-tap answer to "Ready?" (19.13).
func (m *Monitor) ReadyAnswer(device string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.dev(device).readyAt = &now
}
