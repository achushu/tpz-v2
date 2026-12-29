package backup

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/domain/domaintest"
	"tpz/internal/store"
)

var ctx = context.Background()

func newStore(t *testing.T) *store.Store {
	t.Helper()
	w := domaintest.New(t, nil)
	w.Do(domaintest.Organizer, &domain.CompetitionCreate{Name: "Lakeside Open"})
	return w.Store
}

// TestScheduledAndOnDemandBackupsAreLogFilesAndBounded (17.5, 22.4): a tick
// writes a backup when the interval has passed and not before; an
// on-demand backup writes at once with its own name; each file is a
// restorable competition log file; only the newest scheduled files are
// kept; the schedule restarts when the configuration changes.
func TestScheduledAndOnDemandBackupsAreLogFilesAndBounded(t *testing.T) {
	s := newStore(t)
	b := New(s)
	now := time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)
	b.SetClock(func() time.Time { return now })
	dir := filepath.Join(t.TempDir(), "backups")
	// Nothing happens without a location.
	tick(b)
	if _, err := b.Now(ctx); err == nil || !strings.Contains(err.Error(), "no backup location") {
		t.Errorf("on demand without a location: %v", err)
	}
	if v, _ := b.Check(); v != "warn" {
		t.Errorf("check without a location: %s", v)
	}
	b.Configure(ConfigOf(domain.Settings{SettingLocation: dir, SettingInterval: 15.0, SettingKeep: 3.0}, ""))
	if v, d := b.Check(); v != "pass" || !strings.Contains(d, "first scheduled backup is due") {
		t.Errorf("check before the first backup: %s %s", v, d)
	}
	// The first tick starts the schedule; the backup comes one interval later.
	tick(b)
	if files(t, dir) != 0 {
		t.Fatal("a backup at the first tick")
	}
	now = now.Add(14 * time.Minute)
	tick(b)
	if files(t, dir) != 0 {
		t.Fatal("a backup before the interval passed")
	}
	now = now.Add(time.Minute)
	tick(b)
	if files(t, dir) != 1 {
		t.Fatal("no backup when the interval passed")
	}
	st := b.Status()
	if st.Last == nil || !st.Last.Scheduled || st.Last.LastSeq != 1 || st.NextDue == nil || !st.NextDue.Equal(now.Add(15*time.Minute)) || st.Kept != 1 {
		t.Errorf("status %+v", st)
	}
	// On demand: at once, named as manual, counted but never pruned.
	now = now.Add(time.Minute)
	rec, err := b.Now(ctx)
	if err != nil || !strings.HasSuffix(rec.Path, "-manual.zip") || rec.Scheduled {
		t.Fatalf("on demand: %+v %v", rec, err)
	}
	m, err := store.ReadManifest(rec.Path)
	if err != nil || m.Competition == "" && m.LastSeq != 1 {
		t.Errorf("manifest %+v %v", m, err)
	}
	// Three more scheduled backups: the oldest scheduled one goes, the
	// manual one stays.
	for i := 0; i < 3; i++ {
		now = now.Add(15 * time.Minute)
		tick(b)
	}
	want := []string{
		"competition-log-20261108-091600-manual.zip",
		"competition-log-20261108-093100.zip",
		"competition-log-20261108-094600.zip",
		"competition-log-20261108-100100.zip",
	}
	if names := list(t, dir); !slices.Equal(names, want) { // the one of 09:15 went
		t.Errorf("kept %v, want %v", names, want)
	}
	// Each backup restores (2.12).
	dst := filepath.Join(t.TempDir(), "restored")
	if _, err := store.Restore(ctx, rec.Path, dst, domain.New(nil, nil)); err != nil {
		t.Errorf("restore of a backup: %v", err)
	}
	// A changed interval counts from now.
	b.Configure(ConfigOf(domain.Settings{SettingLocation: dir, SettingInterval: 5.0, SettingKeep: 3.0}, ""))
	now = now.Add(4 * time.Minute)
	tick(b)
	if len(list(t, dir)) != 4 {
		t.Error("a changed interval fired at once")
	}
	now = now.Add(2 * time.Minute)
	tick(b)
	if len(list(t, dir)) != 4 { // one pruned, one added
		t.Error("the new interval did not fire")
	}
	// An unwritable location is reported, not fatal.
	bad := filepath.Join(t.TempDir(), "file")
	os.WriteFile(bad, []byte("x"), 0o644)
	b.Configure(Config{Location: filepath.Join(bad, "sub"), Interval: time.Minute, Keep: 3})
	now = now.Add(2 * time.Minute)
	tick(b)
	now = now.Add(2 * time.Minute)
	tick(b)
	if st := b.Status(); st.LastError == "" {
		t.Errorf("no error for an unwritable location: %+v", st)
	}
	if v, _ := b.Check(); v != "fail" {
		t.Errorf("check of an unwritable location: %s", v)
	}
}

// TestConfigDefaults (17.5): a location that was never set is the one given
// for that, one that was emptied is none, and 48 scheduled backups are kept.
func TestConfigDefaults(t *testing.T) {
	c := ConfigOf(domain.Settings{}, "D:/unset")
	if c.Location != "D:/unset" || c.Interval != 15*time.Minute || c.Keep != 48 {
		t.Errorf("%+v", c)
	}
	c = ConfigOf(domain.Settings{SettingLocation: " D:/backups ", SettingInterval: 0.0}, "D:/unset")
	if c.Location != "D:/backups" || c.Interval != 0 {
		t.Errorf("%+v", c)
	}
	for _, emptied := range []string{"", "  "} {
		if c = ConfigOf(domain.Settings{SettingLocation: emptied}, "D:/unset"); c.Location != "" {
			t.Errorf("a location emptied to %q: %+v", emptied, c)
		}
	}
}

// TestTheDefaultLocationIsBesideTheCompetitions (17.5): the folder backups in
// the folder that holds the competition's, by its full path, wherever the
// program was started from.
func TestTheDefaultLocationIsBesideTheCompetitions(t *testing.T) {
	top := t.TempDir()
	t.Chdir(top)
	for _, location := range []string{"competition", filepath.Join("events", "lakeside"), filepath.Join(top, "elsewhere", "cup")} {
		s, err := store.Open(location, domain.New(nil, nil), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		full := location
		if !filepath.IsAbs(full) {
			full = filepath.Join(top, location)
		}
		if got, want := New(s).DefaultLocation(), filepath.Join(filepath.Dir(full), "backups"); got != want {
			t.Errorf("the default for %s: %s, want %s", location, got, want)
		}
	}
}

// TestABackupIsNamedForItsCompetition (17.5): a file's name begins with the
// competition's, with nothing in it that a file name may not hold.
func TestABackupIsNamedForItsCompetition(t *testing.T) {
	at := time.Date(2026, 11, 8, 9, 16, 0, 0, time.UTC)
	for name, want := range map[string]string{
		"Lakeside Open":         "Lakeside_Open-competition-log-20261108-091600.zip",
		`A/B: "C" <D>|E?*\\F`:   "A_B___C___D__E____F-competition-log-20261108-091600.zip",
		"Tab\there":             "Tab_here-competition-log-20261108-091600.zip",
		"湖边 武术公开赛":              "湖边_武术公开赛-competition-log-20261108-091600.zip",
		strings.Repeat("武", 70): strings.Repeat("武", 60) + "-competition-log-20261108-091600.zip",
		"":                      "competition-log-20261108-091600.zip",
	} {
		if got := FileName(name, at); got != want {
			t.Errorf("%q: %s, want %s", name, got, want)
		}
	}
	s := newStore(t)
	b := New(s)
	b.SetClock(func() time.Time { return at })
	dir := filepath.Join(t.TempDir(), "backups")
	b.Configure(Config{Name: `Cup 1/2: 湖`, Location: dir, Interval: time.Minute, Keep: 3})
	if _, err := b.Now(ctx); err != nil {
		t.Fatal(err)
	}
	if names := list(t, dir); !slices.Equal(names, []string{"Cup_1_2__湖-competition-log-20261108-091600-manual.zip"}) {
		t.Errorf("written as %v", names)
	}
}

// TestOnlyACompetitionsOwnBackupsAreCountedAndDeleted (17.5, 22.4): two
// competitions side by side share a folder, and neither touches the other's
// files. One with "-manual" in its name has its scheduled backups deleted
// all the same, and a new name does not restart the schedule.
func TestOnlyACompetitionsOwnBackupsAreCountedAndDeleted(t *testing.T) {
	s := newStore(t)
	b := New(s)
	now := time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)
	b.SetClock(func() time.Time { return now })
	dir := filepath.Join(t.TempDir(), "backups")
	os.MkdirAll(dir, 0o755)
	others := []string{
		"Lakeside-competition-log-20261101-080000.zip",
		"My_Lakeside-manual-competition-log-20261101-080000.zip",
		"competition-log-20261101-080000.zip",
	}
	for _, name := range others {
		os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644)
	}
	cfg := Config{Name: "Lakeside-manual", Location: dir, Interval: 10 * time.Minute, Keep: 1}
	b.Configure(cfg)
	tick(b)
	if _, err := b.Now(ctx); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		now = now.Add(10 * time.Minute)
		tick(b)
	}
	want := slices.Concat([]string{"Lakeside-manual-competition-log-20261108-090000-manual.zip", "Lakeside-manual-competition-log-20261108-093000.zip"}, others)
	slices.Sort(want)
	if names := list(t, dir); !slices.Equal(names, want) {
		t.Errorf("kept %v, want %v", names, want)
	}
	now = now.Add(2 * time.Minute)
	if st := b.Status(); st.Kept != 2 {
		t.Errorf("counted %d, want the competition's own 2", st.Kept)
	}
	due := b.Status().NextDue
	cfg.Name = "Lakeside Cup"
	b.Configure(cfg)
	tick(b)
	if st := b.Status(); !st.NextDue.Equal(*due) || st.Kept != 0 {
		t.Errorf("after a new name: %+v, want due at %s and none counted", st, due)
	}
}

// tick ticks the schedule and waits for the backup it started, if any.
func tick(b *Service) { b.Tick(ctx); b.Wait() }

func files(t *testing.T, dir string) int { return len(list(t, dir)) }

func list(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".zip") {
			out = append(out, e.Name())
		}
	}
	return out
}

// history makes a database in the store's devices folder, as the monitor's.
func history(t *testing.T, s *store.Store) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(s.Location(), store.DevicesFolder, "health.sqlite")))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE samples (at INTEGER NOT NULL)"); err != nil {
		t.Fatal(err)
	}
}

// TestScheduledBackupsThinTheHistory (17.5, 19.8): a scheduled backup's copy
// of each database of the devices folder is given to be thinned, and one taken
// on demand is not. A copy that cannot be thinned is left out of the file,
// which holds the competition all the same: the backup is taken, says what it
// lacks, and the readiness item warns.
func TestScheduledBackupsThinTheHistory(t *testing.T) {
	s := newStore(t)
	history(t, s)
	b := New(s)
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	b.SetClock(func() time.Time { return now })
	var thinned []string
	var fail error
	b.Thin = func(name, copy string) error {
		if _, err := os.Stat(copy); err != nil {
			t.Errorf("the copy of %s: %v", name, err)
		}
		thinned = append(thinned, name)
		return fail
	}
	dir := filepath.Join(t.TempDir(), "backups")
	b.Configure(ConfigOf(domain.Settings{SettingLocation: dir, SettingInterval: 15.0}, ""))
	tick(b)
	now = now.Add(15 * time.Minute)
	tick(b)
	st := b.Status()
	if st.Last == nil || !st.Last.Scheduled || st.Last.Warning != "" || !slices.Equal(thinned, []string{"health.sqlite"}) {
		t.Fatalf("a scheduled backup: %+v, thinned %v", st.Last, thinned)
	}
	if v, _ := b.Check(); v != "pass" {
		t.Errorf("check after a backup: %s", v)
	}
	now = now.Add(time.Minute)
	rec, err := b.Now(ctx)
	if err != nil || rec.Warning != "" || len(thinned) != 1 {
		t.Fatalf("on demand: %+v %v, thinned %v", rec, err, thinned)
	}
	if _, err := b.NowTo(ctx, filepath.Join(t.TempDir(), "elsewhere")); err != nil || len(thinned) != 1 {
		t.Fatalf("on demand to another folder: %v, thinned %v", err, thinned)
	}

	fail = errors.New("no room")
	now = now.Add(15 * time.Minute)
	tick(b)
	st = b.Status()
	if st.LastError != "" || st.Last == nil || !st.Last.At.Equal(now) || !strings.Contains(st.Last.Warning, "health.sqlite: no room") {
		t.Fatalf("a backup whose history could not be thinned: %+v", st)
	}
	if v, d := b.Check(); v != "warn" || !strings.Contains(d, "health.sqlite: no room") {
		t.Errorf("check after it: %s %s", v, d)
	}
	m, err := store.ReadManifest(st.Last.Path)
	if err != nil || len(m.DevicesLeftOut) != 1 {
		t.Errorf("manifest %+v %v", m, err)
	}
	if _, err := store.Restore(ctx, st.Last.Path, filepath.Join(t.TempDir(), "restored"), domain.New(nil, nil)); err != nil {
		t.Errorf("restore of it: %v", err)
	}
	// It was taken: the next is due an interval later, not at the next tick.
	n := files(t, dir)
	now = now.Add(time.Minute)
	tick(b)
	if files(t, dir) != n {
		t.Error("a backup that left the history out was taken again at once")
	}
}

// clock is a clock a test moves while a backup reads it.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.at }

func (c *clock) add(d time.Duration) { c.mu.Lock(); c.at = c.at.Add(d); c.mu.Unlock() }

// held makes a service whose backups wait, once they have begun, until the
// function returned is called: a drive that has stopped answering.
func held(t *testing.T, b *Service) (began chan struct{}, release func()) {
	t.Helper()
	began, gate := make(chan struct{}, 8), make(chan struct{})
	b.Info = func() store.ExportInfo {
		began <- struct{}{}
		<-gate
		return store.ExportInfo{Program: "tpz"}
	}
	release = sync.OnceFunc(func() { close(gate) })
	t.Cleanup(func() { release(); b.Wait() })
	return began, release
}

// TestTheTickDoesNotWaitForABackup (17.5, 22.2): a tick starts the backup
// that is due and returns, whatever the drive does; while it is written no
// second one starts, on the schedule or on demand, the status says since
// when, and the readiness item says so once it has taken too long.
func TestTheTickDoesNotWaitForABackup(t *testing.T) {
	s := newStore(t)
	b := New(s)
	c := &clock{at: time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)}
	b.SetClock(c.now)
	dir := filepath.Join(t.TempDir(), "backups")
	b.Configure(Config{Location: dir, Interval: 10 * time.Minute, Keep: 3})
	began, release := held(t, b)
	b.Tick(ctx)
	c.add(10 * time.Minute)
	start := c.now()
	returned := make(chan struct{})
	go func() { b.Tick(ctx); close(returned) }()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("the tick waits for the backup")
	}
	<-began
	for range 5 {
		c.add(3 * time.Second)
		b.Tick(ctx)
	}
	if _, err := b.Now(ctx); err == nil || !strings.Contains(err.Error(), "already being written") {
		t.Errorf("a backup on demand beside one being written: %v", err)
	}
	if len(began) != 0 {
		t.Error("a second backup began beside the first")
	}
	if st := b.Status(); !st.Running || st.RunningSince == nil || !st.RunningSince.Equal(start) {
		t.Errorf("status while a backup is written: %+v", st)
	}
	if v, d := b.Check(); v != "pass" {
		t.Errorf("check with a backup begun 15 s ago: %s %s", v, d)
	}
	c.add(2 * time.Minute)
	if v, d := b.Check(); v != "warn" || !strings.Contains(d, "has not ended") {
		t.Errorf("check with a backup begun two minutes ago: %s %s", v, d)
	}
	release()
	b.Wait()
	if st := b.Status(); st.Running || st.RunningSince != nil || st.Last == nil || !st.Last.Scheduled || st.LastError != "" {
		t.Errorf("status after the backup: %+v", st)
	}
	if n := files(t, dir); n != 1 {
		t.Errorf("%d backups, want 1", n)
	}
}

// TestCloseEndsABackup: a backup that has copied the store and is at the
// devices folder when the service closes writes no file and leaves nothing
// of one; Close returns when it has ended, and nothing begins after it.
func TestCloseEndsABackup(t *testing.T) {
	s := newStore(t)
	history(t, s)
	b := New(s)
	c := &clock{at: time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)}
	b.SetClock(c.now)
	dir := filepath.Join(t.TempDir(), "backups")
	b.Configure(Config{Location: dir, Interval: 10 * time.Minute, Keep: 3})
	at, gate := make(chan struct{}), make(chan struct{})
	b.Thin = func(string, string) error { close(at); <-gate; return nil }
	b.Tick(ctx)
	c.add(10 * time.Minute)
	b.Tick(ctx)
	<-at
	closed := make(chan struct{})
	go func() { b.Close(time.Minute); close(closed) }()
	select {
	case <-closed:
		t.Fatal("Close returned while the backup was being written")
	case <-time.After(100 * time.Millisecond):
	}
	close(gate)
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Close did not return when the backup ended")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		t.Errorf("a backup that was ended left %s", e.Name())
	}
	if st := b.Status(); st.Running || st.Last != nil || st.LastError == "" {
		t.Errorf("status after Close: %+v", st)
	}
	c.add(time.Hour)
	b.Tick(ctx)
	b.Wait()
	if _, err := b.Now(ctx); err == nil || !strings.Contains(err.Error(), "stopping") {
		t.Errorf("a backup on demand after Close: %v", err)
	}
	if n := files(t, dir); n != 0 {
		t.Errorf("%d backups after Close", n)
	}
	if left, _ := filepath.Glob(filepath.Join(s.Location(), ".export-*")); len(left) != 0 {
		t.Errorf("left in the location: %v", left)
	}
}

// TestCloseDoesNotWaitForADriveThatDoesNotAnswer: Close gives a backup the
// time it is told and no more, and says that it left one behind.
func TestCloseDoesNotWaitForADriveThatDoesNotAnswer(t *testing.T) {
	s := newStore(t)
	b := New(s)
	c := &clock{at: time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)}
	b.SetClock(c.now)
	var mu sync.Mutex
	var said []string
	b.Logf = func(format string, args ...any) { mu.Lock(); said = append(said, format); mu.Unlock() }
	b.Configure(Config{Location: filepath.Join(t.TempDir(), "backups"), Interval: 10 * time.Minute, Keep: 3})
	began, _ := held(t, b)
	b.Tick(ctx)
	c.add(10 * time.Minute)
	b.Tick(ctx)
	<-began
	asked := time.Now()
	b.Close(200 * time.Millisecond)
	if took := time.Since(asked); took < 150*time.Millisecond || took > 5*time.Second {
		t.Errorf("Close took %s, given 200 ms", took)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(said) != 1 || !strings.Contains(said[0], "left behind") {
		t.Errorf("said %q", said)
	}
}

// TestAFailedScheduleIsTriedLessAndLessOften (17.5, 22.2): a scheduled backup
// that fails is tried again after half a minute, then after twice as long
// each time and never less often than the interval, where it was tried at
// every tick; the status says when; the first that succeeds puts the
// schedule back. A backup on demand that fails changes none of it.
func TestAFailedScheduleIsTriedLessAndLessOften(t *testing.T) {
	s := newStore(t)
	b := New(s)
	began := time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)
	c := &clock{at: began}
	b.SetClock(c.now)
	var mu sync.Mutex
	var tried []time.Duration
	b.Logf = func(string, ...any) { mu.Lock(); tried = append(tried, c.now().Sub(began)); mu.Unlock() }
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, []byte("x"), 0o644)
	b.Configure(Config{Location: filepath.Join(blocker, "sub"), Interval: 10 * time.Minute, Keep: 3})
	tick(b)
	for c.now().Sub(began) < 50*time.Minute {
		c.add(3 * time.Second)
		tick(b)
	}
	m, sec := time.Minute, time.Second
	want := []time.Duration{10 * m, 10*m + 30*sec, 11*m + 30*sec, 13*m + 30*sec, 17*m + 30*sec, 25*m + 30*sec, 35*m + 30*sec, 45*m + 30*sec}
	if !slices.Equal(tried, want) {
		t.Fatalf("tried at %v, want %v", tried, want)
	}
	st := b.Status()
	if st.Failures != len(want) || st.LastError == "" || st.NextDue == nil || !st.NextDue.Equal(began.Add(55*m+30*sec)) {
		t.Errorf("status of a failing schedule: %+v", st)
	}
	if n, reason, well := b.Failing(); n != len(want) || reason == "" || well {
		t.Errorf("failing: %d %q %v", n, reason, well)
	}
	if _, err := b.Now(ctx); err == nil {
		t.Fatal("a backup on demand to a location that cannot be written")
	}
	if st := b.Status(); st.Failures != len(want) || !st.NextDue.Equal(began.Add(55*m+30*sec)) {
		t.Errorf("a failed backup on demand changed the schedule: %+v", st)
	}
	// The location answers again: the next try is written, and the one after
	// it comes an interval later.
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	for c.now().Sub(began) < 56*time.Minute {
		c.add(3 * time.Second)
		tick(b)
	}
	st = b.Status()
	if len(tried) != len(want) || st.Failures != 0 || st.LastError != "" || st.Last == nil || !st.Last.At.Equal(began.Add(55*m+30*sec)) || !st.NextDue.Equal(began.Add(65*m+30*sec)) {
		t.Errorf("status once the location answers: %+v (tried %v)", st, tried)
	}
	if n, _, well := b.Failing(); n != 0 || !well {
		t.Errorf("failing after a backup: %d %v", n, well)
	}
}

// TestAnUnfinishedBackupLeftBehindIsRemoved (22.4): the unfinished file of a
// program that ended while it wrote a backup goes with the next backup; one
// that may still be being written stays.
func TestAnUnfinishedBackupLeftBehindIsRemoved(t *testing.T) {
	s := newStore(t)
	b := New(s)
	dir := filepath.Join(t.TempDir(), "backups")
	os.MkdirAll(dir, 0o755)
	old := filepath.Join(dir, "competition-log-20261108-080000.zip"+store.PartialSuffix)
	fresh := filepath.Join(dir, "competition-log-20261108-085900.zip"+store.PartialSuffix)
	other := filepath.Join(dir, "notes.partial")
	for _, p := range []string{old, fresh, other} {
		os.WriteFile(p, []byte("x"), 0o644)
	}
	long := time.Now().Add(-2 * time.Hour)
	os.Chtimes(old, long, long)
	os.Chtimes(other, long, long)
	b.Configure(Config{Location: dir, Interval: 10 * time.Minute, Keep: 3})
	if _, err := b.Now(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the unfinished file of two hours ago is still there")
	}
	for _, p := range []string{fresh, other} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed", filepath.Base(p))
		}
	}
}
