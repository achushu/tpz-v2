// Package backup takes competition log files on a schedule and on demand
// (17.5, 2.12): the backup location and interval are competition settings,
// each backup is a complete competition log file written from a consistent
// online copy of the store without pausing the competition, and the number
// of scheduled backups kept is bounded so that a long day does not fill the
// backup disk (22.4). Restoring a backup is the store's operation
// (store.Restore, store.Replace); the organizer reaches it from the first
// start page or the command line (17.6).
package backup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// Settings keys (17.5).
const (
	SettingLocation = "backup_location"
	SettingInterval = "backup_interval_minutes"
	SettingKeep     = "backup_keep"
)

// Defaults: every 15 minutes while a location is set, keeping the last 96
// scheduled backups (a full day at the default interval).
const (
	DefaultIntervalMinutes = 15
	DefaultKeep            = 96
)

// Config is the backup configuration as the settings give it.
type Config struct {
	Location string        `json:"location"`
	Interval time.Duration `json:"interval"`
	Keep     int           `json:"keep"`
}

// ConfigOf reads the configuration from the competition's settings, with
// defaults filled in. An interval of zero turns scheduled backups off;
// on-demand backups still work while a location is set.
func ConfigOf(s domain.Settings) Config {
	c := Config{Interval: DefaultIntervalMinutes * time.Minute, Keep: DefaultKeep}
	if v, ok := s[SettingLocation].(string); ok {
		c.Location = strings.TrimSpace(v)
	}
	if n, ok := s[SettingInterval].(float64); ok && n >= 0 {
		c.Interval = time.Duration(n * float64(time.Minute))
	}
	if n, ok := s[SettingKeep].(float64); ok && n >= 1 {
		c.Keep = int(n)
	}
	return c
}

// Record describes one backup taken.
type Record struct {
	Path      string    `json:"path"`
	At        time.Time `json:"at"`
	LastSeq   int64     `json:"last_seq"`
	Size      int64     `json:"size"`
	Scheduled bool      `json:"scheduled"`
}

// Status is what the organizer sees.
type Status struct {
	Config    Config     `json:"config"`
	Last      *Record    `json:"last,omitempty"`
	LastError string     `json:"last_error,omitempty"`
	NextDue   *time.Time `json:"next_due,omitempty"`
	// Kept is the number of backup files in the location now.
	Kept int `json:"kept"`
	// Running says a backup is being written.
	Running bool `json:"running"`
}

// Service takes the backups of one competition.
type Service struct {
	store *store.Store
	// Info supplies what the manifest records about the server.
	Info func() store.ExportInfo
	Logf func(format string, args ...any)

	mu       sync.Mutex
	cfg      Config
	last     *Record
	lastErr  string
	lastRun  time.Time
	running  bool
	now      func() time.Time
	changed  bool
	kept     int
	keptScan time.Time
}

// New makes a service over a store. Nothing runs until Configure gives it a
// location.
func New(s *store.Store) *Service {
	return &Service{store: s, Info: func() store.ExportInfo { return store.ExportInfo{Program: "tpz"} }, Logf: func(string, ...any) {}, now: time.Now}
}

// SetClock replaces the clock, for tests.
func (b *Service) SetClock(now func() time.Time) { b.mu.Lock(); b.now = now; b.mu.Unlock() }

// Configure applies the settings. A changed location or interval takes
// effect at the next tick; the schedule restarts from now when the
// interval changes.
func (b *Service) Configure(c Config) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c != b.cfg {
		if c.Location != b.cfg.Location {
			// A failure against the old location says nothing about the new.
			b.lastErr = ""
		}
		b.cfg = c
		b.changed = true
		b.keptScan = time.Time{}
	}
}

// Config returns the configuration in force.
func (b *Service) Config() Config { b.mu.Lock(); defer b.mu.Unlock(); return b.cfg }

// Tick runs a scheduled backup when one is due (17.5). It returns at once
// when none is; the backup itself runs on the caller's goroutine, which is
// the server's ticker and not a connection.
func (b *Service) Tick(ctx context.Context) {
	b.mu.Lock()
	cfg, last, running, changed := b.cfg, b.lastRun, b.running, b.changed
	if changed {
		// A new schedule counts from now, so that changing the interval
		// does not fire a backup at once.
		b.lastRun, b.changed = b.now(), false
		last = b.lastRun
	}
	now := b.now()
	b.mu.Unlock()
	if cfg.Location == "" || cfg.Interval <= 0 || running {
		return
	}
	if last.IsZero() || now.Sub(last) >= cfg.Interval {
		if _, err := b.run(ctx, true); err != nil {
			b.Logf("scheduled backup: %v", err)
		}
	}
}

// Now takes a backup on demand (17.5) into the configured location.
func (b *Service) Now(ctx context.Context) (*Record, error) {
	return b.run(ctx, false)
}

// NowTo takes a backup on demand into another folder, leaving the schedule
// and the kept count alone.
func (b *Service) NowTo(ctx context.Context, dir string) (*Record, error) {
	return b.write(ctx, dir, false)
}

var namePattern = regexp.MustCompile(`^competition-log-\d{8}-\d{6}(-manual)?\.zip$`)

func (b *Service) run(ctx context.Context, scheduled bool) (*Record, error) {
	b.mu.Lock()
	if b.running {
		b.mu.Unlock()
		return nil, fmt.Errorf("a backup is already being written")
	}
	cfg := b.cfg
	b.running = true
	b.mu.Unlock()
	defer func() { b.mu.Lock(); b.running = false; b.mu.Unlock() }()
	if cfg.Location == "" {
		err := fmt.Errorf("no backup location is set")
		b.note(nil, err)
		return nil, err
	}
	rec, err := b.write(ctx, cfg.Location, scheduled)
	b.note(rec, err)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	b.lastRun = rec.At
	b.mu.Unlock()
	b.prune(cfg)
	return rec, nil
}

func (b *Service) write(ctx context.Context, dir string, scheduled bool) (*Record, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("backup location: %w", err)
	}
	at := b.now()
	name := "competition-log-" + at.Format("20060102-150405")
	if !scheduled {
		name += "-manual"
	}
	path := filepath.Join(dir, name+".zip")
	// A second backup in the same second gets a distinct name.
	for i := 1; ; i++ {
		if _, err := os.Stat(path); err != nil {
			break
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d.zip", name, i))
	}
	m, err := b.store.ExportFile(ctx, path, b.Info())
	if err != nil {
		return nil, err
	}
	fi, _ := os.Stat(path)
	rec := &Record{Path: path, At: at, LastSeq: m.LastSeq, Scheduled: scheduled}
	if fi != nil {
		rec.Size = fi.Size()
	}
	return rec, nil
}

func (b *Service) note(rec *Record, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil {
		b.lastErr = err.Error()
		return
	}
	b.lastErr = ""
	b.last = rec
	b.keptScan = time.Time{}
}

// prune keeps the newest Keep scheduled backups; manual ones are the
// organizer's to delete (22.4).
func (b *Service) prune(cfg Config) {
	files := b.list(cfg.Location)
	var scheduled []string
	for _, f := range files {
		if !strings.Contains(f, "-manual") {
			scheduled = append(scheduled, f)
		}
	}
	sort.Strings(scheduled) // names sort by time
	for len(scheduled) > cfg.Keep {
		os.Remove(filepath.Join(cfg.Location, scheduled[0]))
		scheduled = scheduled[1:]
	}
}

func (b *Service) list(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && namePattern.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// Status reports the schedule and the last backup (19.11).
func (b *Service) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := Status{Config: b.cfg, Last: b.last, LastError: b.lastErr, Running: b.running}
	if b.cfg.Location != "" && b.cfg.Interval > 0 {
		from := b.lastRun
		if from.IsZero() {
			from = b.now()
		}
		due := from.Add(b.cfg.Interval)
		st.NextDue = &due
	}
	if b.cfg.Location != "" && b.now().Sub(b.keptScan) > time.Minute {
		b.kept, b.keptScan = len(b.list(b.cfg.Location)), b.now()
	}
	st.Kept = b.kept
	return st
}

// Check is the readiness item (19.11): pass when the location is set,
// writable and the last backup succeeded; warn when none is set or the
// last one failed.
func (b *Service) Check() (verdict, detail string) {
	b.mu.Lock()
	cfg, lastErr, last := b.cfg, b.lastErr, b.last
	b.mu.Unlock()
	if cfg.Location == "" {
		return "warn", "no backup location is set"
	}
	f, err := os.CreateTemp(cfg.Location, ".probe-*")
	if err != nil {
		if os.MkdirAll(cfg.Location, 0o755) != nil {
			return "fail", fmt.Sprintf("cannot write to the backup location %s: %v", cfg.Location, err)
		}
		if f, err = os.CreateTemp(cfg.Location, ".probe-*"); err != nil {
			return "fail", fmt.Sprintf("cannot write to the backup location %s: %v", cfg.Location, err)
		}
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	switch {
	case lastErr != "":
		return "warn", "the last backup failed: " + lastErr
	case last != nil:
		return "pass", fmt.Sprintf("backups to %s; last at %s", cfg.Location, last.At.Local().Format("15:04:05"))
	case cfg.Interval <= 0:
		return "warn", "the backup location is writable, but scheduled backups are off"
	}
	return "pass", "the backup location is writable; the first scheduled backup is due"
}
