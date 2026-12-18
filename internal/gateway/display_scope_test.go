package gateway

import (
	"maps"
	"slices"
	"testing"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// A commit of several commands (22.2, 16.2; display-refresh-design.md §4). The
// tests of display_refresh_test.go issue one command to a commit; here a
// commit holds several, and a ring's display is in its scope when any one of
// them can show on it.

// TestScopeOfACommitOfSeveralCommands: the scope of a batch has a ring's
// display for any one command that shows on it, of that ring only, whatever
// stands beside it in the batch; the ring itself is in the scope for every
// one of them.
func TestScopeOfACommitOfSeveralCommands(t *testing.T) {
	ts := newTestServer(t)
	// A second ring, with a routine of its own.
	ring2 := &domain.RingCreate{Key: "ring-2", Name: "Ring 2"}
	ts.Do(organizer, ring2)
	ev := &domain.EventCreate{Key: "us2", Name: "USWU 2", Ring: ring2.ID, Ruleset: uswuRef}
	ts.Do(organizer, ev)
	comp := &domain.CompetitorCreate{Key: "other", Name: "Another Competitor"}
	ts.Do(organizer, comp)
	en := &domain.EntryCreate{Key: "us2/other", Event: ev.ID, Competitor: comp.ID}
	ts.Do(organizer, en)
	here, there := ts.entries[0], en.ID
	one, two := ts.ring, ring2.ID

	of := func(kind, target string) store.Entry {
		return store.Entry{Command: store.Command{Kind: kind, Target: target}}
	}
	type batch struct {
		name     string
		entries  []store.Entry
		rings    []string
		displays []string
		all      bool
		seatless bool
	}
	check := func(when string, cases ...batch) {
		t.Helper()
		for _, c := range cases {
			sc := ts.g.scopeOf(c.entries)
			if sc.all != c.all || sc.seatless != c.seatless {
				t.Errorf("%s, %s: all %t and seatless %t, want %t and %t", when, c.name, sc.all, sc.seatless, c.all, c.seatless)
			}
			if c.all {
				continue // every ring and every display, whatever else is named
			}
			slices.Sort(c.rings)
			slices.Sort(c.displays)
			if got := slices.Sorted(maps.Keys(sc.rings)); !slices.Equal(got, c.rings) {
				t.Errorf("%s, %s: rings %v, want %v", when, c.name, got, c.rings)
			}
			if got := slices.Sorted(maps.Keys(sc.displays)); !slices.Equal(got, c.displays) {
				t.Errorf("%s, %s: displays %v, want %v", when, c.name, got, c.displays)
			}
		}
	}
	set := func(s domain.Settings) { ts.Do(organizer, &domain.CompetitionUpdate{Settings: s}) }

	check("nothing set",
		batch{name: "inputs alone", rings: []string{one},
			entries: []store.Entry{of("score.submit", here), of("mark.add", here), of("timer.start", here), of("checklist.mark", here), of("panel.clear", here)}},
		batch{name: "a publication among scores", rings: []string{one}, displays: []string{one},
			entries: []store.Entry{of("score.submit", here), of("publish", here), of("score.submit", here)}},
		batch{name: "the ring moved on after a score", rings: []string{one}, displays: []string{one}, seatless: true,
			entries: []store.Entry{of("score.submit", here), of("ring.next", one)}},
		batch{name: "a score in one ring and a reopening in another", rings: []string{one, two}, displays: []string{two},
			entries: []store.Entry{of("score.submit", here), of("reopen", there)}},
		batch{name: "a change of the competition after a score", all: true,
			entries: []store.Entry{of("score.submit", here), of("competition.update", "")}},
	)
	set(domain.Settings{domain.SettingDisplayShowTimer: true})
	check("the running time shown",
		batch{name: "a timer's stop among scores", rings: []string{one}, displays: []string{one},
			entries: []store.Entry{of("score.submit", here), of("timer.stop", here), of("score.submit", here)}},
		batch{name: "inputs of the other families", rings: []string{one},
			entries: []store.Entry{of("score.submit", here), of("mark.add", here), of("checklist.mark", here), of("panel.reopen", here), of("adjustment.add", here)}},
		batch{name: "a timer in one ring and a score in another", rings: []string{one, two}, displays: []string{two},
			entries: []store.Entry{of("timer.start", there), of("score.submit", here)}},
	)
	set(domain.Settings{domain.SettingDisplayShowTimer: false, domain.SettingDisplayLiveDeductions: true})
	check("the live deductions shown",
		batch{name: "an adjustment after a score", rings: []string{one}, displays: []string{one},
			entries: []store.Entry{of("score.submit", here), of("adjustment.add", here)}},
		batch{name: "a panel cleared after a score", rings: []string{one}, displays: []string{one},
			entries: []store.Entry{of("score.submit", here), of("panel.clear", here)}},
		batch{name: "a checklist and a timer", rings: []string{one},
			entries: []store.Entry{of("checklist.submit", here), of("timer.start", here), of("score.submit", here)}},
	)
	set(domain.Settings{domain.SettingDisplayLiveDeductions: false, domain.SettingDisplayLiveDifficulty: true})
	check("the live difficulty shown",
		batch{name: "a checklist's mark after a score", rings: []string{one}, displays: []string{one},
			entries: []store.Entry{of("score.submit", here), of("checklist.mark", here)}},
		batch{name: "marks and a timer", rings: []string{one},
			entries: []store.Entry{of("mark.add", here), of("marks.done", here), of("timer.stop", here)}},
	)
}

// TestKeptSettingsAreNotReplacedByAnEarlierRead (16.2): two changes of the
// settings are followed up at once, and the read of the earlier may be the
// last to be kept. What is kept is kept with the state of the log it was read
// at, and a read of an earlier state leaves it: here the kept options are
// given a later state than the log has, by hand, and the next change's read
// does not replace them. Kept at the log's own state, they follow it again.
func TestKeptSettingsAreNotReplacedByAnEarlierRead(t *testing.T) {
	ts := newTestServer(t)
	set := func(timer bool) {
		ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingDisplayShowTimer: timer}})
	}
	set(true)
	if !ts.g.displayOptions().ShowTimer {
		t.Fatal("the kept options do not follow a change of the settings")
	}
	seq, err := ts.Store.LastSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	at := func(seq int64) {
		ts.g.settings.Lock()
		ts.g.settingsAt = seq
		ts.g.settings.Unlock()
	}
	at(seq + 100) // as a read of a later state would have left them
	set(false)
	if !ts.g.displayOptions().ShowTimer {
		t.Error("a read of an earlier state of the log replaced the options kept from a later one")
	}
	at(seq)
	set(true)
	set(false)
	if ts.g.displayOptions().ShowTimer {
		t.Error("the kept options no longer follow the settings")
	}
}

// TestDisplayIsBuiltForACommitWithOneCommandItShows: the head judge's two
// commands in one commit, a score entered on a position's behalf and an
// adjustment. The ring's display is built for the commit when its options
// have it show the adjustments, and shows what a view built now would; it is
// built for neither with the options as they are when nothing was set, nor
// for a commit of two scores under any.
func TestDisplayIsBuiltForACommitWithOneCommandItShows(t *testing.T) {
	ts := newTestServer(t)
	_, displays := ts.openDisplays(1)
	view := ViewDisplay + ":" + ts.ring
	head, entry := ts.headActor(), ts.entries[0]
	next := &domain.RingNext{}
	next.Ring = ts.ring
	ts.Do(head, next)
	offered := func() int64 {
		displays[0].mu.Lock()
		defer displays[0].mu.Unlock()
		return displays[0].subs[view].stamp.build
	}
	position := 0
	score := func() domain.Command {
		position++
		return &domain.ScoreSubmit{Entry: entry, Panel: "score", Position: string(rune('0' + position)), Value: "8.5"}
	}
	// commit issues the commands in one commit and says whether the display
	// was offered a build for it.
	commit := func(cmds ...domain.Command) bool {
		t.Helper()
		before := offered()
		entries, err := ts.Model.Submit(ctx, ts.Store, ts.Request(head), cmds...)
		if err != nil || len(entries) != len(cmds) {
			t.Fatalf("a commit of %d commands: %d entries, %v", len(cmds), len(entries), err)
		}
		if _, sent := displays[0].lastSent(view); string(sent) != ts.displayNow() {
			t.Errorf("after a commit of %d commands the display shows\n%s\nand a view built now is\n%s", len(cmds), sent, ts.displayNow())
		}
		return offered() != before
	}
	adjustment := func() domain.Command {
		return &domain.AdjustmentAdd{Entry: entry, Value: "0.1", Reason: "uniform"}
	}

	if commit(score(), adjustment()) {
		t.Error("with nothing set, the display was built for a score and an adjustment")
	}
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingDisplayLiveDeductions: true}})
	if !commit(score(), adjustment()) {
		t.Error("with the live deductions shown, the display was offered no build for a commit of a score and an adjustment")
	}
	if !commit(adjustment(), score()) {
		t.Error("with the live deductions shown, the display was offered no build for a commit of an adjustment and a score")
	}
	if commit(score(), score()) {
		t.Error("with the live deductions shown, the display was built for a commit of two scores")
	}
}
