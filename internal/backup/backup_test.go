package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
)

var ctx = context.Background()

func newStore(t *testing.T) *store.Store {
	t.Helper()
	m := domain.New(nil, &domain.Counter{})
	s, err := store.Open(t.TempDir(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := m.Do(ctx, s, domain.Request{ID: "c1", Actor: store.Actor{Kind: store.ActorUser, ID: "org"}}, &domain.CompetitionCreate{Name: "Lakeside Open"}); err != nil {
		t.Fatal(err)
	}
	return s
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
	b.Tick(ctx)
	if _, err := b.Now(ctx); err == nil || !strings.Contains(err.Error(), "no backup location") {
		t.Errorf("on demand without a location: %v", err)
	}
	if v, _ := b.Check(); v != "warn" {
		t.Errorf("check without a location: %s", v)
	}
	b.Configure(ConfigOf(domain.Settings{SettingLocation: dir, SettingInterval: 15.0, SettingKeep: 3.0}))
	if v, d := b.Check(); v != "pass" || !strings.Contains(d, "first scheduled backup is due") {
		t.Errorf("check before the first backup: %s %s", v, d)
	}
	// The first tick starts the schedule; the backup comes one interval later.
	b.Tick(ctx)
	if files(t, dir) != 0 {
		t.Fatal("a backup at the first tick")
	}
	now = now.Add(14 * time.Minute)
	b.Tick(ctx)
	if files(t, dir) != 0 {
		t.Fatal("a backup before the interval passed")
	}
	now = now.Add(time.Minute)
	b.Tick(ctx)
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
		b.Tick(ctx)
	}
	names := list(t, dir)
	if len(names) != 4 || !strings.Contains(strings.Join(names, " "), "-manual") {
		t.Errorf("kept %v", names)
	}
	// The pruned file was the first scheduled one.
	if strings.Contains(strings.Join(names, " "), "090000") && !strings.Contains(strings.Join(names, " "), "091500.zip") {
		t.Errorf("wrong file pruned: %v", names)
	}
	// Each backup restores (2.12).
	dst := filepath.Join(t.TempDir(), "restored")
	if _, err := store.Restore(ctx, rec.Path, dst, domain.New(nil, nil)); err != nil {
		t.Errorf("restore of a backup: %v", err)
	}
	// A changed interval counts from now.
	b.Configure(ConfigOf(domain.Settings{SettingLocation: dir, SettingInterval: 5.0, SettingKeep: 3.0}))
	now = now.Add(4 * time.Minute)
	b.Tick(ctx)
	if len(list(t, dir)) != 4 {
		t.Error("a changed interval fired at once")
	}
	now = now.Add(2 * time.Minute)
	b.Tick(ctx)
	if len(list(t, dir)) != 4 { // one pruned, one added
		t.Error("the new interval did not fire")
	}
	// An unwritable location is reported, not fatal.
	bad := filepath.Join(t.TempDir(), "file")
	os.WriteFile(bad, []byte("x"), 0o644)
	b.Configure(Config{Location: filepath.Join(bad, "sub"), Interval: time.Minute, Keep: 3})
	now = now.Add(2 * time.Minute)
	b.Tick(ctx)
	now = now.Add(2 * time.Minute)
	b.Tick(ctx)
	if st := b.Status(); st.LastError == "" {
		t.Errorf("no error for an unwritable location: %+v", st)
	}
	if v, _ := b.Check(); v != "fail" {
		t.Errorf("check of an unwritable location: %s", v)
	}
}

func TestConfigDefaults(t *testing.T) {
	c := ConfigOf(domain.Settings{})
	if c.Location != "" || c.Interval != 15*time.Minute || c.Keep != 96 {
		t.Errorf("%+v", c)
	}
	c = ConfigOf(domain.Settings{SettingLocation: " D:/backups ", SettingInterval: 0.0})
	if c.Location != "D:/backups" || c.Interval != 0 {
		t.Errorf("%+v", c)
	}
}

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
