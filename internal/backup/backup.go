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
	"unicode"

	"tpz/internal/domain"
	"tpz/internal/folder"
	"tpz/internal/store"
)

// Settings keys (17.5).
const (
	SettingLocation = "backup_location"
	SettingInterval = "backup_interval_minutes"
	SettingKeep     = "backup_keep"
)

// Defaults: every 15 minutes, keeping the last 48 scheduled backups (twelve
// hours at the default interval).
const (
	DefaultIntervalMinutes = 15
	DefaultKeep            = 48
)

// Config is the backup configuration as the settings give it.
type Config struct {
	// Name is the competition's, which its files' names begin with.
	Name     string        `json:"-"`
	Location string        `json:"location"`
	Interval time.Duration `json:"interval"`
	Keep     int           `json:"keep"`
}

// ConfigOf reads the configuration from the competition's settings, with
// defaults filled in: unset is the location while none was ever set, and one
// that was emptied is none. An interval of zero turns scheduled backups off;
// on-demand backups still work while there is a location.
func ConfigOf(s domain.Settings, unset string) Config {
	c := Config{Location: unset, Interval: DefaultIntervalMinutes * time.Minute, Keep: DefaultKeep}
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
	// Warning says what of the devices folder the file does not hold, when a
	// part of it could not be copied; the competition is whole in it.
	Warning string `json:"warning,omitempty"`
}

// Status is what the organizer sees.
type Status struct {
	Config Config `json:"config"`
	// DefaultLocation is where backups go while no location is set.
	DefaultLocation string     `json:"default_location"`
	Last            *Record    `json:"last,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
	NextDue         *time.Time `json:"next_due,omitempty"`
	// Kept is the number of the competition's backup files in the location now.
	Kept int `json:"kept"`
	// Running says a backup is being written, and RunningSince since when.
	Running      bool       `json:"running"`
	RunningSince *time.Time `json:"running_since,omitempty"`
	// Failures counts the scheduled backups that have failed in a row; NextDue
	// is then when the next is tried, sooner than an interval away.
	Failures int `json:"failures,omitempty"`
}

// Service takes the backups of one competition.
type Service struct {
	store *store.Store
	// beside is the location while none is set (DefaultLocation).
	beside string
	// Info supplies what the manifest records about the server.
	Info func() store.ExportInfo
	// Thin, when set, thins the copy of a database of the devices folder in a
	// scheduled backup (see store.ExportInfo's Devices). There is one of those
	// every interval and Keep of them are kept, so each carries the health
	// history at a sample a minute; a backup taken on demand carries it whole.
	Thin func(name, copy string) error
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
	scanning bool
	// A scheduled backup that failed is tried again after a wait that doubles
	// with each failure in a row, counted from lastTry: tried at every tick, a
	// drive that was full had the whole competition copied for it every three
	// seconds.
	failures int
	lastTry  time.Time
	// well says the last backup to end in this program was written: with no
	// failures counted, that is what tells a schedule known to work from one
	// that has not been tried yet.
	well bool
	// The backup being written: when it began, what ends its reading of the
	// store, and what is closed when it has ended. closed says Close was
	// called, after which none begins.
	since  time.Time
	cancel context.CancelFunc
	done   chan struct{}
	closed bool
	// probe writes to the location for Check, now and then and without
	// waiting for a drive that has stopped answering.
	probe *folder.Probe
}

// New makes a service over a store. Nothing runs until Configure gives it a
// location.
func New(s *store.Store) *Service {
	location, err := filepath.Abs(s.Location())
	if err != nil {
		location = s.Location()
	}
	return &Service{store: s, beside: filepath.Join(filepath.Dir(location), "backups"), Info: func() store.ExportInfo { return store.ExportInfo{Program: "tpz"} }, Logf: func(string, ...any) {}, now: time.Now, probe: folder.NewProbe()}
}

// DefaultLocation is where backups go while the organizer has set no location
// (17.5): the folder backups beside the competition's own, by its full path.
func (b *Service) DefaultLocation() string { return b.beside }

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
		renamed := b.cfg
		renamed.Name = c.Name
		b.changed = b.changed || c != renamed // a new name alone leaves the schedule
		b.cfg = c
		b.keptScan = time.Time{}
	}
}

// Config returns the configuration in force.
func (b *Service) Config() Config { b.mu.Lock(); defer b.mu.Unlock(); return b.cfg }

// The wait before a scheduled backup that failed is tried again: retryFirst
// after the first failure, twice as long after each further one, and never
// longer than the interval.
const retryFirst = 30 * time.Second

// lateAfter is how long a backup may be written before the readiness item
// says so: a drive that does not answer keeps it for ever.
const lateAfter = time.Minute

// nextTry is when the next scheduled backup is to be tried. The caller holds
// the lock.
func (b *Service) nextTry() time.Time {
	from := b.lastRun
	if from.IsZero() {
		from = b.now()
	}
	due := from.Add(b.cfg.Interval)
	if b.failures == 0 {
		return due
	}
	wait := b.cfg.Interval
	if shift := b.failures - 1; shift < 16 && retryFirst<<shift < wait {
		wait = retryFirst << shift
	}
	if retry := b.lastTry.Add(wait); retry.After(due) {
		return retry
	}
	return due
}

// Tick starts a scheduled backup when one is due (17.5), and returns at once
// whether or not one is. The backup is written on a goroutine of its own: on
// the server's ticker it kept the devices' evaluation, the relays' check and
// the organizer's operations view waiting for the drive, for as long as the
// drive took (22.2). Wait waits for it, and Close ends it.
func (b *Service) Tick(ctx context.Context) {
	b.mu.Lock()
	if b.changed {
		// A new schedule counts from now, so that changing the interval
		// does not fire a backup at once.
		b.lastRun, b.changed = b.now(), false
		b.failures, b.lastTry = 0, time.Time{}
	}
	if b.cfg.Location == "" || b.cfg.Interval <= 0 || b.running || b.closed || b.now().Before(b.nextTry()) {
		b.mu.Unlock()
		return
	}
	ctx = b.begin(ctx)
	b.mu.Unlock()
	go b.run(ctx, true)
}

// begin marks a backup as being written and returns the context it reads the
// store under. The caller holds the lock and has seen that none is running.
func (b *Service) begin(ctx context.Context) context.Context {
	ctx, b.cancel = context.WithCancel(ctx)
	b.running, b.since, b.done = true, b.now(), make(chan struct{})
	return ctx
}

// Now takes a backup on demand (17.5) into the configured location.
func (b *Service) Now(ctx context.Context) (*Record, error) {
	b.mu.Lock()
	switch {
	case b.closed:
		b.mu.Unlock()
		return nil, fmt.Errorf("the server is stopping")
	case b.running:
		b.mu.Unlock()
		return nil, fmt.Errorf("a backup is already being written")
	}
	ctx = b.begin(ctx)
	b.mu.Unlock()
	return b.run(ctx, false)
}

// NowTo takes a backup on demand into another folder, leaving the schedule
// and the kept count alone.
func (b *Service) NowTo(ctx context.Context, dir string) (*Record, error) {
	return b.write(ctx, b.Config().Name, dir, false)
}

// Wait returns when no backup is being written.
func (b *Service) Wait() {
	b.mu.Lock()
	running, done := b.running, b.done
	b.mu.Unlock()
	if running {
		<-done
	}
}

// Close ends the service before the store closes: no backup begins after it,
// and the one being written stops reading the store. It waits that long for
// the backup to end. One that is still writing then is left behind and said
// so: it is waiting for its drive, and has nothing of the store left to read,
// only its own copy and the drive.
func (b *Service) Close(wait time.Duration) {
	b.mu.Lock()
	b.closed = true
	running, done, location := b.running, b.done, b.cfg.Location
	if running {
		b.cancel()
	}
	b.mu.Unlock()
	if !running {
		return
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
		b.Logf("a backup to %s had not ended after %s and was left behind", location, wait)
	}
}

// nameStem follows the competition's name in the name of a backup, and
// manualEnd ends that of one taken on demand.
const (
	nameStem  = "competition-log-"
	manualEnd = "-manual.zip"
)

var namePattern = regexp.MustCompile(`^` + nameStem + `\d{8}-\d{6}(-manual)?\.zip$`)

// nameLimit is how much of a competition's name a file's name holds, in
// characters.
const nameLimit = 60

// prefix is what the names of a competition's backups begin with: its name,
// with _ for each space and for what a file name may not hold on Windows.
func prefix(competition string) string {
	name := []rune(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, competition))
	if len(name) == 0 {
		return ""
	}
	return string(name[:min(len(name), nameLimit)]) + "-"
}

// FileName is the name of a competition's backup taken at a time (17.5).
func FileName(competition string, at time.Time) string {
	return prefix(competition) + nameStem + at.Format("20060102-150405") + ".zip"
}

// ownName reports whether a file's name is that of a backup of the
// competition: several can share a folder.
func ownName(competition, file string) bool {
	rest, ok := strings.CutPrefix(file, prefix(competition))
	return ok && namePattern.MatchString(rest)
}

// run writes a backup that begin has marked, to the configured location.
func (b *Service) run(ctx context.Context, scheduled bool) (rec *Record, err error) {
	b.mu.Lock()
	cfg := b.cfg
	b.mu.Unlock()
	defer func() {
		// Said before the backup counts as ended, so that whoever waits for
		// it has what it said too.
		if err != nil && scheduled {
			b.Logf("scheduled backup: %v", err)
		}
		b.mu.Lock()
		switch {
		case err == nil:
			b.lastRun, b.failures, b.well = rec.At, 0, true
		case scheduled:
			b.failures, b.lastTry, b.well = b.failures+1, b.now(), false
		}
		b.running = false
		b.cancel()
		close(b.done)
		b.mu.Unlock()
	}()
	if cfg.Location == "" {
		err = fmt.Errorf("no backup location is set")
		b.note(nil, err)
		return nil, err
	}
	rec, err = b.write(ctx, cfg.Name, cfg.Location, scheduled)
	b.note(rec, err)
	if err != nil {
		return nil, err
	}
	b.prune(cfg)
	return rec, nil
}

func (b *Service) write(ctx context.Context, competition, dir string, scheduled bool) (*Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("backup location: %w", err)
	}
	at := b.now()
	name := FileName(competition, at)
	if !scheduled {
		name = strings.TrimSuffix(name, ".zip") + manualEnd
	}
	path := filepath.Join(dir, name)
	// A second backup in the same second gets a distinct name.
	for i := 1; ; i++ {
		if _, err := os.Stat(path); err != nil {
			break
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d.zip", strings.TrimSuffix(name, ".zip"), i))
	}
	info := b.Info()
	if scheduled {
		info.Devices = b.Thin
	}
	m, err := b.store.ExportFile(ctx, path, info)
	if err != nil {
		return nil, err
	}
	fi, _ := os.Stat(path)
	rec := &Record{Path: path, At: at, LastSeq: m.LastSeq, Scheduled: scheduled}
	if len(m.DevicesLeftOut) > 0 {
		// The competition is in the file; what is missing is said, not hidden.
		rec.Warning = "left out of the devices folder: " + strings.Join(m.DevicesLeftOut, "; ")
		b.Logf("backup %s: %s", filepath.Base(path), rec.Warning)
	}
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

// stalePartial is how old a backup's unfinished file is before prune takes it
// for what a program that ended mid-backup left: no backup is written that
// long.
const stalePartial = time.Hour

// prune keeps the competition's newest Keep scheduled backups; manual ones are
// the organizer's to delete (22.4), and so are another competition's. It also removes the unfinished file of a
// backup that a program which ended while writing it left behind.
func (b *Service) prune(cfg Config) {
	if entries, err := os.ReadDir(cfg.Location); err == nil {
		for _, e := range entries {
			name, ok := strings.CutSuffix(e.Name(), store.PartialSuffix)
			if !ok || !ownName(cfg.Name, name) {
				continue
			}
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > stalePartial {
				os.Remove(filepath.Join(cfg.Location, e.Name()))
			}
		}
	}
	files := ownFiles(cfg)
	var scheduled []string
	for _, f := range files {
		if !strings.HasSuffix(f, manualEnd) {
			scheduled = append(scheduled, f)
		}
	}
	sort.Strings(scheduled) // names sort by time
	for len(scheduled) > cfg.Keep {
		os.Remove(filepath.Join(cfg.Location, scheduled[0]))
		scheduled = scheduled[1:]
	}
}

// ownFiles names the competition's backups in its location.
func ownFiles(cfg Config) []string {
	entries, err := os.ReadDir(cfg.Location)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && ownName(cfg.Name, e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// Status reports the schedule and the last backup (19.11).
func (b *Service) Status() Status {
	b.mu.Lock()
	st := Status{Config: b.cfg, DefaultLocation: b.beside, Last: b.last, LastError: b.lastErr, Running: b.running, Failures: b.failures, Kept: b.kept}
	if b.running {
		since := b.since
		st.RunningSince = &since
	}
	if b.cfg.Location != "" && b.cfg.Interval > 0 {
		due := b.nextTry()
		st.NextDue = &due
	}
	scan := b.cfg.Location != "" && !b.scanning && b.now().Sub(b.keptScan) > time.Minute
	if !scan {
		b.mu.Unlock()
		return st
	}
	// The files are counted with the lock free, one count at a time: the
	// location is a drive, the tick takes this lock, and a drive that does not
	// answer must hold neither.
	b.scanning = true
	cfg := b.cfg
	b.mu.Unlock()
	kept := len(ownFiles(cfg))
	b.mu.Lock()
	b.scanning = false
	if cfg.Location == b.cfg.Location && cfg.Name == b.cfg.Name {
		b.kept, b.keptScan = kept, b.now()
		st.Kept = kept
	}
	b.mu.Unlock()
	return st
}

// Failing reports how many scheduled backups have failed in a row, with the
// last failure's reason, and whether the schedule is known to be well: a
// backup has been written since, or none is scheduled. A schedule not tried
// yet is neither. It reads nothing of the location, for the tick.
func (b *Service) Failing() (failures int, reason string, well bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	off := b.cfg.Location == "" || b.cfg.Interval <= 0
	return b.failures, b.lastErr, b.failures == 0 && (b.well || off)
}

// Check is the readiness item (19.11): pass when there is a location, it is
// writable and the last backup succeeded; warn when there is none, the last
// one failed or it left something of the devices folder out. It touches the
// location and no store, and may take the probe's patience to answer: it is
// not for a goroutine that holds a read of the store.
func (b *Service) Check() (verdict, detail string) {
	b.mu.Lock()
	cfg, lastErr, last := b.cfg, b.lastErr, b.last
	var writing time.Duration
	if b.running {
		writing = b.now().Sub(b.since)
	}
	b.mu.Unlock()
	if cfg.Location == "" {
		return "warn", "no backup location is set"
	}
	if err := b.probe.Check(cfg.Location); err != nil {
		return "fail", fmt.Sprintf("cannot write to the backup location %s: %v", cfg.Location, err)
	}
	switch {
	case writing > lateAfter:
		return "warn", fmt.Sprintf("a backup to %s has been written for %s and has not ended: the location may have stopped answering", cfg.Location, writing.Round(time.Second))
	case lastErr != "":
		return "warn", "the last backup failed: " + lastErr
	case last != nil && last.Warning != "":
		return "warn", fmt.Sprintf("the last backup, at %s, %s", last.At.Local().Format("15:04:05"), last.Warning)
	case last != nil:
		return "pass", fmt.Sprintf("backups to %s; last at %s", cfg.Location, last.At.Local().Format("15:04:05"))
	case cfg.Interval <= 0:
		return "warn", "the backup location is writable, but scheduled backups are off"
	}
	return "pass", "the backup location is writable; the first scheduled backup is due"
}
