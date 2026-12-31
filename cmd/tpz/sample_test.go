package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tpz/internal/backup"
	"tpz/internal/domain"
	"tpz/internal/store"
)

// sampleCompetition is the sample competition's file.
func sampleCompetition(t *testing.T) string {
	t.Helper()
	return example(t, "sample-competition.yaml")
}

// example is a file of examples/: at the root of a checkout, and beside src/
// in a package, whose source is one folder deeper.
func example(t *testing.T, name string) string {
	t.Helper()
	for _, root := range []string{filepath.Join("..", ".."), filepath.Join("..", "..", "..")} {
		file := filepath.Join(root, "examples", name)
		if _, err := os.Stat(file); err == nil {
			return file
		}
	}
	t.Fatalf("examples/%s is neither in the checkout nor beside the packaged source", name)
	return ""
}

// TestSampleCompetitionLoadsAndCanRun: the sample competition shipped in
// examples/ (docs/sample-competition.md) imports whole through the
// commands its script uses, the seat counts the script sets give every
// event a valid panel layout, the all-around has competitors in several
// events, and a second import changes nothing (2.6).
func TestSampleCompetitionLoadsAndCanRun(t *testing.T) {
	file := sampleCompetition(t)
	loc := filepath.Join(t.TempDir(), "sample")
	steps := [][]string{
		{"import", "-location", loc, file},
		{"seats", "-location", loc, "-ring", "ring-1", "-judges", "10"},
		{"seats", "-location", loc, "-ring", "ring-2", "-judges", "5"},
		{"setting", "-location", loc, "all_around", "true"},
		{"setting", "-location", loc, "all_around_count", "3"},
		{"setting", "-location", loc, "all_around_minimum", "2"},
		{"setting", "-location", loc, "public_results", "true"},
		{"setting", "-location", loc, "backup_interval_minutes", "0"},
		// Again, as running the script a second time does: nothing is refused,
		// and a setting can go back to an earlier value.
		{"import", "-location", loc, file},
		{"seats", "-location", loc, "-ring", "ring-1", "-judges", "10"},
		{"setting", "-location", loc, "join_code", "4821"},
		{"setting", "-location", loc, "all_around", "false"},
		{"setting", "-location", loc, "all_around", "true"},
	}
	run := map[string]func([]string) int{"import": importFile, "seats": seats, "setting": setting}
	for _, s := range steps {
		if code := run[s[0]](s[1:]); code != 0 {
			t.Fatalf("tpz %v: exit %d", s, code)
		}
	}
	ctx := context.Background()
	m := domain.New(nil, nil)
	s, err := store.Open(loc, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Verify(ctx); err != nil {
		t.Error(err)
	}
	err = s.Read(ctx, func(tx *sql.Tx) error {
		comp, err := domain.GetCompetition(tx)
		if err != nil {
			return err
		}
		if comp == nil || comp.Name != "Sample Wushu Open" || !domain.AllAroundConfigOf(comp.Settings).Enabled || !domain.PublicOptionsOf(comp.Settings).Results {
			t.Errorf("competition %+v", comp)
		}
		// The sample takes no scheduled backups (17.5).
		if every := backup.ConfigOf(comp.Settings, "").Interval; every != 0 {
			t.Errorf("backups every %s", every)
		}
		// A join code of digits alone is a code like any other (4.14).
		if code := domain.JoinCodeOf(comp.Settings); code != "4821" {
			t.Errorf("join code %q", code)
		}
		rings, err := domain.ListRings(tx)
		if err != nil {
			return err
		}
		if len(rings) != 2 {
			t.Fatalf("%d rings", len(rings))
		}
		events, entries, rulesets := 0, 0, map[string]bool{}
		perCompetitor := map[string]int{}
		for _, r := range rings {
			evs, err := domain.ListEvents(tx, r.ID)
			if err != nil {
				return err
			}
			for _, ev := range evs {
				events++
				rulesets[ev.Ruleset.ID] = true
				// The seats the script sets run every event of the ring (4.3, D23).
				layout, err := domain.LayoutFor(tx, m.Rulesets(), r.ID, ev.Ruleset)
				if err != nil {
					return err
				}
				if !layout.Valid {
					t.Errorf("%s in %s: layout not valid: %v", ev.Name, r.Name, layout.Problems)
				}
				list, err := domain.ListEntries(tx, ev.ID)
				if err != nil {
					return err
				}
				entries += len(list)
				for _, en := range list {
					perCompetitor[en.CompetitorID]++
				}
			}
			order, err := domain.RunningOrder(tx, r.ID)
			if err != nil {
				return err
			}
			if len(order) == 0 {
				t.Errorf("%s has no running order", r.Name)
			}
		}
		if events != 9 || entries != 45 || len(rulesets) != 3 {
			t.Errorf("%d events, %d entries, rulesets %v", events, entries, rulesets)
		}
		several := 0
		for _, n := range perCompetitor {
			if n >= 2 {
				several++
			}
		}
		if several < 8 {
			t.Errorf("only %d competitors are in two or more events; the all-around needs some", several)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestTheBasicFileMakesACompetitionToBuildByHand (2.1, 2.11): the file with a
// name and labels alone makes a competition in an empty location, in which a
// ring, a competitor, an event and an entry can then be added.
func TestTheBasicFileMakesACompetitionToBuildByHand(t *testing.T) {
	loc := filepath.Join(t.TempDir(), "basic")
	if code := importFile([]string{"-location", loc, example(t, "basic-competition.yaml")}); code != 0 {
		t.Fatalf("import: exit %d", code)
	}
	ctx := context.Background()
	s, m, req, done, err := openForCommand(loc, "basic")
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	for i, c := range []domain.Command{
		&domain.RingCreate{Key: "ring-1", Name: "Ring 1"},
		&domain.CompetitorCreate{Key: "c1", Name: "Ada Reed", Gender: "Female", AgeGroup: "Adult", Experience: "Beginner"},
		&domain.EventCreate{Key: "e1", Name: "Changquan", RingKey: "ring-1", Ruleset: domain.RulesetRef{ID: "uswu-ten-point", Version: 2}, Labels: map[string]string{"gender": "Female"}},
		&domain.EntryCreate{Key: "e1/c1", EventKey: "e1", CompetitorKey: "c1"},
	} {
		r := req
		r.ID += fmt.Sprint("/", i)
		if _, err := m.Do(ctx, s, r, c); err != nil {
			t.Fatalf("%s: %v", c.Kind(), err)
		}
	}
	if name, err := competitionName(ctx, s); err != nil || name != "New Competition" {
		t.Errorf("the competition's name: %q %v", name, err)
	}
}

// TestCorrectedFileFromTheSamePathImports (2.6): a host's corrected file
// saved over the first one is imported as a new import; only the corrected
// record changes.
func TestCorrectedFileFromTheSamePathImports(t *testing.T) {
	src, err := os.ReadFile(sampleCompetition(t))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file, loc := filepath.Join(dir, "roster.yaml"), filepath.Join(dir, "comp")
	os.WriteFile(file, src, 0o644)
	if code := importFile([]string{"-location", loc, file}); code != 0 {
		t.Fatalf("first import: exit %d", code)
	}
	os.WriteFile(file, []byte(strings.Replace(string(src), "Aiden Calloway", "Aidan Calloway", 1)), 0o644)
	if code := importFile([]string{"-location", loc, file}); code != 0 {
		t.Fatalf("corrected import from the same path: exit %d", code)
	}
	s, err := store.Open(loc, domain.New(nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Read(context.Background(), func(tx *sql.Tx) error {
		comps, _ := domain.ListCompetitors(tx)
		names := ""
		for _, c := range comps {
			names += c.Name + ";"
		}
		if !strings.Contains(names, "Aidan Calloway") || strings.Contains(names, "Aiden Calloway") || len(comps) != 24 {
			t.Errorf("after the correction: %d competitors, %s", len(comps), names)
		}
		return nil
	})
}
