package health

import (
	"fmt"
	"path/filepath"
	"time"

	"tpz/internal/domain"
	"tpz/internal/folder"
)

// Verdicts of a readiness item (19.11).
const (
	Pass        = "pass"
	Warn        = "warn"
	Fail        = "fail"
	CheckManual = "check-manually"
)

// Item is one line of the readiness check.
type Item struct {
	Ring    string `json:"ring,omitempty"`
	Subject string `json:"subject"`
	Verdict string `json:"verdict"`
	Detail  string `json:"detail,omitempty"`
}

// Report is the readiness check for the venue: server checks, then each
// ring's seats and devices.
type Report struct {
	At    time.Time `json:"at"`
	Items []Item    `json:"items"`
	Worst string    `json:"worst"`
}

// ServerChecks are the server's own checks (19.11, 22.3, 1.3). Each returns
// a verdict and detail; a platform that cannot answer says CheckManual.
type ServerChecks interface {
	StoreWritable() (string, string)
	FreeDisk() (string, string)
	BackupLocation() (string, string)
	MainsAndSleep() (string, string)
	AddressUnchanged() (string, string)
}

// DefaultServerChecks implements the checks a plain program can make: the
// store and backup location are probed with a write; free disk is read from
// the file system; mains power and sleep settings are "check manually"
// unless a platform build adds them.
type DefaultServerChecks struct {
	Location  string
	BackupDir string
	// Backups, when set, answers the backup item from the backup service
	// (17.5): location, writability and the last backup's outcome.
	Backups interface{ Check() (string, string) }
	// Power, when set, reports whether the machine is on mains power and
	// whether the program holds a request against sleep (22.3); known false
	// means the platform cannot say.
	Power func() (mains, known, sleepHeld bool)
	// FreeBytes reads the free space of a path; nil means unknown.
	FreeBytes func(path string) (uint64, error)
	// ExpectedDayBytes is the day's expected growth, for the warning line.
	ExpectedDayBytes uint64
	// Addresses gives the address the competition was last served on, "" for
	// none, the one given out now, and whether the machine still has it (1.3).
	Addresses func() (last, now string, here bool)
	// Probe writes to the folders. The server gives one that does not write
	// again to a folder it has just found writable, nor wait for one that
	// does not answer; with none each check writes, and waits.
	Probe *folder.Probe
}

func (c DefaultServerChecks) StoreWritable() (string, string) {
	return c.probeWrite(c.Location, "the competition store's folder")
}

func (c DefaultServerChecks) BackupLocation() (string, string) {
	if c.Backups != nil {
		return c.Backups.Check()
	}
	if c.BackupDir == "" {
		return Warn, "no backup location is set"
	}
	return c.probeWrite(c.BackupDir, "the backup location")
}

func (c DefaultServerChecks) probeWrite(dir, what string) (string, string) {
	if dir == "" {
		return Fail, what + " is not set"
	}
	if err := c.Probe.Check(dir); err != nil {
		return Fail, fmt.Sprintf("cannot write to %s: %v", what, err)
	}
	return Pass, what + " is writable"
}

func (c DefaultServerChecks) FreeDisk() (string, string) {
	if c.FreeBytes == nil {
		return CheckManual, "free disk space cannot be read on this platform"
	}
	free, err := c.FreeBytes(filepath.Clean(c.Location))
	if err != nil {
		return CheckManual, "free disk space: " + err.Error()
	}
	need := c.ExpectedDayBytes
	if need == 0 {
		need = 512 << 20
	}
	switch {
	case free < need:
		return Fail, fmt.Sprintf("%d MB free, the day may need %d MB", free>>20, need>>20)
	case free < 4*need:
		return Warn, fmt.Sprintf("%d MB free", free>>20)
	}
	return Pass, fmt.Sprintf("%d MB free", free>>20)
}

func (c DefaultServerChecks) MainsAndSleep() (string, string) {
	if c.Power == nil {
		return CheckManual, "mains power and sleep settings: check the server's power settings"
	}
	mains, known, held := c.Power()
	switch {
	case !known && held:
		return CheckManual, "the program is holding the machine awake; mains power cannot be read on this platform, check it"
	case !known:
		return CheckManual, "mains power and sleep settings cannot be read on this platform: check them"
	case !mains && held:
		return Warn, "the machine is on battery power; the program is holding it awake, plug it in (22.3)"
	case !mains:
		return Warn, "the machine is on battery power and nothing holds it awake: plug it in and disable sleep"
	case !held:
		return CheckManual, "on mains power; the program could not ask the system not to sleep, check the power settings"
	}
	return Pass, "on mains power; the program is holding the machine awake while the competition is open"
}

func (c DefaultServerChecks) AddressUnchanged() (string, string) {
	last, now, here := c.Addresses()
	switch {
	case !here:
		return Fail, fmt.Sprintf("devices are given %s, which this machine does not have now: connect its network again, or choose another address on the Competition page (1.3)", now)
	case last == "":
		return Pass, "serving on " + now + " (first start for this competition)"
	case last != now:
		return Fail, fmt.Sprintf("serving on %s, but the competition was last served on %s; devices hold their identity per address (1.3)", now, last)
	}
	return Pass, "serving on " + now + ", as before"
}

// Connected tells the readiness check which devices are connected.
type Connected func(device string) bool

// ServerItems asks the server's own checks, in the order the check lists
// them; none for no checks. They write to the store's folder and to the
// backup location, which may be a drive that is slow or gone, and read
// nothing of the store: they are asked before Readiness's read begins, so
// that no connection to the store is held meanwhile.
func ServerItems(checks ServerChecks) []Item {
	if checks == nil {
		return nil
	}
	var items []Item
	for _, c := range []struct {
		subject string
		fn      func() (string, string)
	}{
		{"store", checks.StoreWritable}, {"disk", checks.FreeDisk}, {"backup", checks.BackupLocation},
		{"power", checks.MainsAndSleep}, {"address", checks.AddressUnchanged},
	} {
		v, d := c.fn()
		items = append(items, Item{Subject: c.subject, Verdict: v, Detail: d})
	}
	return items
}

// Readiness computes the check (19.11): the server's items, which ServerItems
// gave, then for each active ring the seats its next event's layout needs, the
// state of every seated device and that of the ring's display. A completed
// ring, whose entries are all published, is one passed item. Checking a ring
// is the organizer's; a head judge's part is the "Ready?" answer, shown per
// seat. It is asked every few seconds while the organizer's operations page
// is open, so what it reads of a ring does not grow with the day.
func (m *Monitor) Readiness(q domain.DB, model *domain.Model, server []Item, connected Connected) (*Report, error) {
	rep := &Report{At: m.now(), Worst: Pass}
	add := func(ring, subject, verdict, detail string) {
		rep.Items = append(rep.Items, Item{Ring: ring, Subject: subject, Verdict: verdict, Detail: detail})
		if rank(verdict) > rank(rep.Worst) {
			rep.Worst = verdict
		}
	}
	for _, i := range server {
		add(i.Ring, i.Subject, i.Verdict, i.Detail)
	}
	rings, err := domain.ListRings(q)
	if err != nil {
		return nil, err
	}
	for _, r := range rings {
		if r.Status != domain.StatusActive {
			continue
		}
		// The next event: the current one, or the first with an unpublished entry.
		next, completed, err := domain.NextEvent(q, r.ID)
		if err != nil {
			return nil, err
		}
		if completed {
			add(r.ID, "events", Pass, "every routine is published: nothing left to judge")
			continue
		}
		seats, err := domain.ListSeats(q, r.ID)
		if err != nil {
			return nil, err
		}
		needed := map[int]bool{}
		if next != nil {
			layout, err := domain.LayoutFor(q, model.Rulesets(), r.ID, next.Ruleset)
			if err != nil {
				return nil, err
			}
			if !layout.Valid {
				add(r.ID, "layout", Fail, fmt.Sprintf("layout for %s (%s) is not valid: %v", next.Name, next.Ruleset, layout.Problems))
			}
			for n, a := range layout.Assignments {
				if !a.Standby() {
					needed[n] = true
				}
			}
		} else {
			add(r.ID, "events", Warn, "no entries: nothing to run")
		}
		for _, s := range seats {
			required := s.Kind != domain.SeatJudge || needed[s.Number]
			if !required {
				continue
			}
			if s.Device == "" {
				add(r.ID, s.Label(), Fail, "seat is not held")
				continue
			}
			m.mu.Lock()
			// Rated now: a rating made during a pause overlooks a device that
			// is silent or in the background (19.12).
			if d := m.devices[s.Device]; d != nil {
				m.rate(d, true)
			}
			st := m.status(s.Device)
			m.mu.Unlock()
			verdict, detail := m.verdict("device "+st.Label, st, connected(s.Device), s.Kind != domain.SeatHead)
			if st.ReadyAt != nil {
				detail += "; answered Ready"
			}
			add(r.ID, s.Label(), verdict, detail)
		}
		// The ring's display. A ring can be judged without one, so none is a
		// warning where an empty seat is a failure.
		displays := m.Displays(r.ID)
		if len(displays) == 0 {
			add(r.ID, displaySubject, Warn, "no display is connected for this ring")
		}
		for _, st := range displays {
			// The display's page asks for no wake lock (20.7 is the seats').
			verdict, detail := m.verdict("display at "+st.Label, st, true, false)
			if verdict == Pass {
				detail += " (" + st.Label + ")"
			}
			add(r.ID, displaySubject, verdict, detail)
		}
	}
	return rep, nil
}

// displaySubject names a ring's display among the items, beside the seats'
// labels.
const displaySubject = "Display"

// verdict judges one device or display for the check; wakeLock says whether
// a missing wake lock is worth telling (20.7).
func (m *Monitor) verdict(who string, st Status, connected, wakeLock bool) (verdict, detail string) {
	verdict, detail = Pass, "connected and good"
	switch {
	case !connected:
		verdict, detail = Fail, who+" is not connected"
	case st.Rating == Failing:
		verdict, detail = Fail, fmt.Sprintf("%s is failing: %s", who, joinSignals(st.Signals))
	case st.Rating == Degraded:
		verdict, detail = Warn, fmt.Sprintf("%s is degraded: %s", who, joinSignals(st.Signals))
	case st.Last != nil && m.ServerVersion != "" && st.Last.AppVersion != m.ServerVersion:
		verdict, detail = Warn, "application version "+st.Last.AppVersion
	case wakeLock && st.Last != nil && !st.Last.WakeLock:
		verdict, detail = Pass, "kept awake by device settings (no wake lock offered)"
	}
	if st.Last != nil && st.Last.Battery != nil && *st.Last.Battery < 0.5 && (st.Last.Charging == nil || !*st.Last.Charging) && verdict == Pass {
		verdict, detail = Warn, fmt.Sprintf("battery %.0f%% and not charging", *st.Last.Battery*100)
	}
	return verdict, detail
}

func rank(v string) int {
	switch v {
	case Fail:
		return 3
	case Warn:
		return 2
	case CheckManual:
		return 1
	}
	return 0
}
