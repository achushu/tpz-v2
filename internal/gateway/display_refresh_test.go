package gateway

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tpz/internal/backup"
	"tpz/internal/domain"
	"tpz/internal/domain/domaintest"
	"tpz/internal/engine"
	"tpz/internal/health"
	"tpz/internal/store"
)

// What a ring's display is built for (22.2; display-refresh-design.md). A
// routine's inputs show on its ring's display only where the organizer has the
// display show them (14.10, 14.11), and they are nearly every command of a
// day. The tests here run a day of every such command under every setting of
// the display's options and hold the display to three things: that it shows
// what a view built now would (16.2), that a command the rule says it does
// not show changes nothing of it, and that nothing is built for such a
// command.

// displayShows is the rule (display-refresh-design.md §3): the display options
// under which a command of the kind, on a routine that is not published, can
// change what the ring's display shows. A kind that is not here is not one of
// a routine's inputs, and the display is built for it whatever the options.
var displayShows = map[string]func(domain.DisplayOptions) bool{
	"timer.start":       func(o domain.DisplayOptions) bool { return o.ShowTimer },
	"timer.stop":        func(o domain.DisplayOptions) bool { return o.ShowTimer },
	"timer.reset":       func(o domain.DisplayOptions) bool { return o.ShowTimer },
	"mark.add":          func(o domain.DisplayOptions) bool { return o.LiveDeductions },
	"mark.code":         func(o domain.DisplayOptions) bool { return o.LiveDeductions },
	"mark.remove":       func(o domain.DisplayOptions) bool { return o.LiveDeductions },
	"marks.done":        func(o domain.DisplayOptions) bool { return false },
	"adjustment.add":    func(o domain.DisplayOptions) bool { return o.LiveDeductions },
	"adjustment.remove": func(o domain.DisplayOptions) bool { return o.LiveDeductions },
	"checklist.mark":    func(o domain.DisplayOptions) bool { return o.LiveDifficulty },
	"checklist.submit":  func(o domain.DisplayOptions) bool { return o.LiveDifficulty },
	"panel.reopen":      func(o domain.DisplayOptions) bool { return false },
	"panel.clear":       func(o domain.DisplayOptions) bool { return o.LiveDeductions || o.LiveDifficulty },
	"score.submit":      func(o domain.DisplayOptions) bool { return false },
}

// displaySettings are the settings of the display's options a day is run
// under: every combination of the three that put a routine's inputs on the
// display, and the result screen's options turned the other way with none and
// with all of them.
func displaySettings() map[string]domain.Settings {
	out := map[string]domain.Settings{}
	for i := range 8 {
		timer, deductions, difficulty := i&1 != 0, i&2 != 0, i&4 != 0
		name := fmt.Sprintf("timer=%t,deductions=%t,difficulty=%t", timer, deductions, difficulty)
		out[name] = domain.Settings{
			domain.SettingDisplayShowTimer: timer, domain.SettingDisplayLiveDeductions: deductions, domain.SettingDisplayLiveDifficulty: difficulty,
		}
	}
	for name, on := range map[string]bool{"no scores or rank, nothing live": false, "no scores or rank, everything live": true} {
		out[name] = domain.Settings{
			domain.SettingDisplayShowTimer: on, domain.SettingDisplayLiveDeductions: on, domain.SettingDisplayLiveDifficulty: on,
			domain.SettingDisplayShowScores: false, domain.SettingDisplayShowRank: false, domain.SettingDisplayRandomizeScores: false,
			domain.SettingDisplayResultSeconds: 45.0,
		}
	}
	return out
}

// seen is what one command of the day did to the ring's display.
type seen struct {
	kind, when string
	opts       domain.DisplayOptions
	// input says the command was one of a routine's inputs, on a routine that
	// is not published: the commands the rule is about.
	input bool
	// changed says that a view built after the command differs from one built
	// before it; built that the display was offered a build for it; current
	// that what the display was last sent is the view as built after it.
	changed, built, current bool
}

func (s seen) String() string { return fmt.Sprintf("%s (%s)", s.kind, s.when) }

// displayDay is a ring with ten judges, an IWUF event, the Lakeside USWU event
// and two USWU events that allow pairs, with a display connected.
type displayDay struct {
	*testServer
	t       *testing.T
	seats   domaintest.Ring
	tk      store.Actor
	view    string
	display *conn
	iwuf    []string
	pa, pb  []string
	when    string
	seen    []seen
	// vary, when set, is called before every input: the options change as
	// the day goes.
	vary func()
}

func newDisplayDay(t *testing.T, settings domain.Settings) *displayDay {
	t.Helper()
	ts := newTestServer(t)
	d := &displayDay{testServer: ts, t: t, view: ViewDisplay + ":" + ts.ring}
	ts.Do(organizer, &domain.RingSeats{Ring: ts.ring, Judges: 10, Timekeeper: true})
	d.seats = ts.Ring(ts.ring)
	d.tk = store.Actor{Kind: store.ActorSeat, ID: d.seats.Seats["Timekeeper"].ID}
	event := func(key string, ref domain.RulesetRef, style string, declared []string) (entries []string) {
		ev := &domain.EventCreate{Key: key, Name: "Event " + key, Ring: ts.ring, Ruleset: ref, Style: style}
		if declared == nil {
			ev.PairingAllowed = ptr(true)
		}
		ts.Do(organizer, ev)
		for i := range 2 {
			c := &domain.CompetitorCreate{Key: fmt.Sprint(key, i), Name: fmt.Sprintf("Athlete %s %d", key, i)}
			ts.Do(organizer, c)
			en := &domain.EntryCreate{Key: fmt.Sprintf("%s/%d", key, i), Event: ev.ID, Competitor: c.ID, Declared: declared}
			ts.Do(organizer, en)
			entries = append(entries, en.ID)
		}
		return entries
	}
	d.iwuf = event("iw", iwufRef, "changquan", []string{"312A+324B", "", "", ""})
	d.pa, d.pb = event("pa", uswuRef, "", nil), event("pb", uswuRef, "", nil)
	if settings != nil {
		ts.Do(organizer, &domain.CompetitionUpdate{Settings: settings})
	}
	_, displays := ts.openDisplays(1)
	d.display = displays[0]
	return d
}

func second(sec float64) domain.Instant {
	at := time.Duration(sec * float64(time.Second))
	return domain.Instant{Run: "r1", Mono: at, Wall: time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC).Add(at)}
}

// fresh is the ring's display view as it is built now, beside the gateway,
// with the display's options in force.
func (d *displayDay) fresh() (string, domain.DisplayOptions) {
	d.t.Helper()
	var b []byte
	var opts domain.DisplayOptions
	err := d.Store.Read(ctx, func(tx *sql.Tx) error {
		v, err := d.Model.BuildDisplayView(tx, d.ring)
		if err != nil {
			return err
		}
		comp, err := domain.GetCompetition(tx)
		if err != nil {
			return err
		}
		opts = domain.DisplayOptionsOf(comp.Settings)
		b, err = json.Marshal(v)
		return err
	})
	if err != nil {
		d.t.Fatal(err)
	}
	return string(b), opts
}

// offered is the build the display was last offered, and what it was last sent.
func (d *displayDay) offered() (int64, string) {
	d.display.mu.Lock()
	defer d.display.mu.Unlock()
	sub := d.display.subs[d.view]
	return sub.stamp.build, string(sub.last)
}

// do issues a command and notes what it did to the display. The rings' views
// are refreshed by the commit, so they are as they will be when it returns.
func (d *displayDay) do(actor store.Actor, c domain.Command) {
	d.t.Helper()
	d.note(actor, c, false)
}

// input issues one of a routine's inputs on a routine that is not published.
func (d *displayDay) input(actor store.Actor, c domain.Command) {
	d.t.Helper()
	if displayShows[c.Kind()] == nil {
		d.t.Fatalf("%s is not a routine's input in the rule", c.Kind())
	}
	if d.vary != nil {
		d.vary()
	}
	d.note(actor, c, true)
}

func (d *displayDay) note(actor store.Actor, c domain.Command, input bool) {
	d.t.Helper()
	before, opts := d.fresh()
	build, _ := d.offered()
	d.Do(actor, c)
	after, _ := d.fresh()
	now, sent := d.offered()
	d.seen = append(d.seen, seen{kind: c.Kind(), when: d.when, opts: opts, input: input, changed: before != after, built: now != build, current: sent == after})
}

func (d *displayDay) judge(n int) store.Actor { return d.seats.Judges[n-1] }

func (d *displayDay) goTo(entry string) {
	d.t.Helper()
	g := &domain.RingGoto{Entry: entry}
	g.Ring, g.Confirm = d.ring, domain.Confirmed
	d.Store.Read(ctx, func(tx *sql.Tx) error {
		if cur, _ := domain.GetCursor(tx, d.ring); cur != nil {
			g.Expect = cur.EntryID
		}
		return nil
	})
	d.do(d.seats.Head, g)
}

// publish publishes the current routine, and its partner with it, at a second
// of the day: the results' times decide what waits for the screen.
func (d *displayDay) publish(sec float64, entry string, partner ...string) {
	d.t.Helper()
	c := &domain.Publish{Entry: entry, At: second(sec)}
	if len(partner) == 1 {
		c.Both = &domain.PublishPartner{Entry: partner[0]}
	}
	_, err := d.Model.Do(ctx, d.Store, d.Request(d.seats.Head), c)
	rej, ok := domain.IsRejection(err)
	if !ok || rej.Code != domain.CodeConfirmation {
		d.t.Fatalf("publish without confirmation: %v", err)
	}
	conf := rej.Details.(*domain.Confirmation)
	c = &domain.Publish{Entry: entry, Result: conf.Result, Confirm: domain.Confirmed, At: second(sec)}
	if len(partner) == 1 {
		c.Both = &domain.PublishPartner{Entry: partner[0], Result: conf.Partner.Result}
	}
	d.do(d.seats.Head, c)
}

// scores has the first judges of the ten-point panel score the routine.
func (d *displayDay) scores(entry string, values ...string) {
	d.t.Helper()
	for i, v := range values {
		d.input(d.judge(i+1), &domain.ScoreSubmit{Entry: entry, Value: v})
	}
}

// run takes the ring through the day: an IWUF routine with every kind of
// input, each of them given, changed and taken back; a pair; a routine judged
// while results wait for the screen; a routine reopened and judged again; and
// routines judged in each of the display's modes.
func (d *displayDay) run() {
	d.t.Helper()
	head, a := d.seats.Head, d.iwuf[0]

	d.when = "an IWUF routine, the ring's first"
	d.goTo(a)
	d.input(d.tk, &domain.TimerStart{Entry: a, At: second(10)})
	for i, m := range []struct {
		judge int
		sec   float64
		code  string
	}{{1, 40, "10"}, {2, 41, "10"}, {3, 21, "20"}, {1, 20, "20"}, {2, 15.5, "30"}, {3, 15, "30"}} {
		d.input(d.judge(m.judge), &domain.MarkAdd{Entry: a, Mark: fmt.Sprint("coded", i), At: second(m.sec), Code: m.code})
	}
	// A mark coded after it was made, agreed with by another judge, and taken back.
	d.input(d.judge(1), &domain.MarkAdd{Entry: a, Mark: "late", At: second(60)})
	d.input(d.judge(2), &domain.MarkAdd{Entry: a, Mark: "agrees", At: second(60.5), Code: "50"})
	d.input(d.judge(1), &domain.MarkCode{Entry: a, Mark: "late", Code: "50"})
	d.input(d.judge(1), &domain.MarkRemove{Entry: a, Mark: "late"})
	d.input(d.tk, &domain.TimerStop{Entry: a, At: second(91)})
	d.input(d.judge(2), &domain.MarksDone{Entry: a})
	// Two of the three positions fail an element: it is decided.
	d.input(d.judge(8), &domain.ChecklistMark{Entry: a, Element: 0, Outcome: engine.Failed})
	d.input(d.judge(9), &domain.ChecklistMark{Entry: a, Element: 0, Outcome: engine.Failed})
	// The last element is decided by the submissions themselves.
	for _, j := range []int{9, 8} {
		d.input(d.judge(j), &domain.ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Failed, engine.Untouched, engine.Confirmed}})
	}
	for i, v := range []string{"2.5", "2.6", "2.4", "2.7"} {
		d.input(d.judge(4+i), &domain.ScoreSubmit{Entry: a, Value: v})
	}
	coded := &domain.AdjustmentAdd{Entry: a, Code: "72"}
	d.input(head, coded)
	d.input(head, &domain.AdjustmentAdd{Entry: a, Value: "0.1", Reason: "uniform"})
	d.input(head, &domain.AdjustmentAdd{Entry: a, Value: "0.1", Time: &domain.AdjustmentTime{Which: domain.TimeOver, Seconds: "2"}})
	d.input(head, &domain.AdjustmentRemove{Entry: a, Adjustment: coded.ID})

	d.when = "an IWUF routine, its panels reopened and cleared"
	d.input(head, &domain.PanelReopen{Entry: a, Panel: "B", Position: "1"})
	d.input(d.judge(4), &domain.ScoreSubmit{Entry: a, Value: "2.8"})
	d.input(head, &domain.PanelReopen{Entry: a, Panel: "C", Position: "1"})
	d.input(d.judge(8), &domain.ChecklistSubmit{Entry: a})
	d.input(head, &domain.PanelReopen{Entry: a, Panel: "A", Position: "2"})
	d.input(d.judge(2), &domain.MarksDone{Entry: a})
	d.input(head, &domain.PanelClear{Entry: a, Panel: "C", Confirm: domain.Confirmed})
	d.input(d.judge(9), &domain.ChecklistSubmit{Entry: a, Outcomes: []engine.Outcome{engine.Confirmed, engine.Confirmed, engine.Confirmed}})
	d.input(d.tk, &domain.TimerReset{Entry: a, Confirm: domain.Confirmed})
	d.input(d.tk, &domain.TimerStart{Entry: a, At: second(95)})
	d.input(d.tk, &domain.TimerStop{Entry: a, At: second(99)})
	d.publish(100, a)

	d.when = "the second IWUF routine, its marks cleared"
	b := d.iwuf[1]
	d.goTo(b)
	d.input(d.judge(1), &domain.MarkAdd{Entry: b, Mark: "b1", At: second(120), Code: "10"})
	d.input(d.judge(2), &domain.MarkAdd{Entry: b, Mark: "b2", At: second(120.5), Code: "10"})
	d.input(head, &domain.PanelClear{Entry: b, Panel: "A", Confirm: domain.Confirmed})
	d.input(d.judge(3), &domain.MarkAdd{Entry: b, Mark: "b3", At: second(130), Code: "20"})

	d.when = "a pair"
	p1, p2, q1, q2 := d.pa[0], d.pa[1], d.pb[0], d.pb[1]
	d.goTo(p1)
	d.do(head, &domain.PairForm{Ring: d.ring, Partner: q1, Expect: p1})
	d.input(d.tk, &domain.TimerStart{Entry: p1, At: second(150)})
	d.scores(p1, "8.0", "8.1", "8.2", "8.3")
	d.scores(q1, "9.0", "9.1", "9.2", "9.3")
	d.input(d.tk, &domain.TimerStop{Entry: p1, At: second(190)})
	d.input(head, &domain.AdjustmentAdd{Entry: q1, Value: "0.1", Reason: "left the floor"})
	d.publish(200, p1, q1)

	d.when = "a routine with results waiting for the screen"
	next := &domain.RingNext{}
	next.Ring, next.Expect = d.ring, p1
	d.do(head, next)
	d.input(d.tk, &domain.TimerStart{Entry: p2, At: second(205)})
	d.scores(p2, "8.5", "8.6", "8.7")
	d.input(d.tk, &domain.TimerStop{Entry: p2, At: second(212)})
	d.publish(215, p2)

	d.when = "a routine under review"
	d.do(head, &domain.Reopen{Entry: p2, Reason: "protest"})
	d.input(head, &domain.PanelReopen{Entry: p2, Panel: "score", Position: "2"})
	d.input(head, &domain.ScoreSubmit{Entry: p2, Panel: "score", Position: "2", Value: "9.5"})
	fault := &domain.AdjustmentAdd{Entry: p2, Value: "0.2", Reason: "music"}
	d.input(head, fault)
	d.input(head, &domain.AdjustmentRemove{Entry: p2, Adjustment: fault.ID})
	d.input(d.tk, &domain.TimerReset{Entry: p2, Confirm: domain.Confirmed})
	d.input(d.tk, &domain.TimerStart{Entry: p2, At: second(220)})
	d.input(d.tk, &domain.TimerStop{Entry: p2, At: second(226)})
	d.publish(230, p2)

	// The display's modes: a change of mode empties the queue.
	d.goTo(q2)
	for i, mode := range []string{domain.DisplayStandings, domain.DisplayLastResult, domain.DisplayBlank, domain.DisplayLive} {
		d.when = "a routine with the display set to " + mode
		d.do(organizer, &domain.DisplayMode{Ring: d.ring, Mode: mode, Message: "Back at two"})
		at := 300 + 10*float64(i)
		d.input(d.tk, &domain.TimerStart{Entry: q2, At: second(at)})
		d.input(d.judge(i+1), &domain.ScoreSubmit{Entry: q2, Value: "8.4"})
		d.input(d.tk, &domain.TimerStop{Entry: q2, At: second(at + 5)})
		d.input(d.tk, &domain.TimerReset{Entry: q2, Confirm: domain.Confirmed})
	}
	d.publish(400, q2)
}

// displayDays runs the day under every setting of the display's options, and
// once with the options changed before every input, and returns what each
// command did, by the setting's name. The days are run once for the tests
// that read them.
func displayDays(t *testing.T) map[string][]seen {
	t.Helper()
	ranDisplayDays.Do(func() {
		days := map[string][]seen{}
		settings := displaySettings()
		for _, name := range slices.Sorted(maps.Keys(settings)) {
			d := newDisplayDay(t, settings[name])
			d.run()
			days[name] = d.seen
			d.g.Close() // the day's connections are not the next day's
		}
		d := newDisplayDay(t, nil)
		turn := 0
		d.vary = func() {
			turn++
			d.do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{
				domain.SettingDisplayShowTimer: turn&1 != 0, domain.SettingDisplayLiveDeductions: turn&2 != 0, domain.SettingDisplayLiveDifficulty: turn&4 != 0,
			}})
		}
		d.run()
		days[optionsChanging] = d.seen
		d.g.Close()
		displayDaysRan = days
	})
	if len(displayDaysRan) != len(displaySettings())+1 {
		t.Fatal("the days were not run to their end, in the test that ran them first")
	}
	return displayDaysRan
}

const optionsChanging = "the options changed before every input"

var (
	ranDisplayDays sync.Once
	displayDaysRan map[string][]seen
)

// shows says whether the rule has the display show a command.
func (s seen) shows() bool { return !s.input || displayShows[s.kind](s.opts) }

// TestDisplayShowsWhatAViewBuiltNowWould (16.2, 14.10, 14.11): after every
// command of every day, what the ring's display was last sent is its view as
// it is built now, and the display was offered a build for every command that
// is not a routine's input and for every input its options have it show.
func TestDisplayShowsWhatAViewBuiltNowWould(t *testing.T) {
	for name, day := range displayDays(t) {
		commands, shown := 0, 0
		for _, s := range day {
			commands++
			if !s.current {
				t.Errorf("%s: after %s the display does not show what a view built now would", name, s)
			}
			if s.shows() {
				shown++
				if !s.built {
					t.Errorf("%s: the display was offered no build after %s", name, s)
				}
			}
		}
		if commands < 90 || shown < 15 {
			t.Errorf("%s: %d commands, %d of them shown: the day is not what it is meant to be", name, commands, shown)
		}
	}
}

// neverShown are the inputs the rule has a display built for under no option:
// a score, which no display shows before its routine is published (14.3), and
// a Done and a reopened position, which say how far a panel is and change
// nothing of what it has decided: a reopened position keeps its score or its
// checklist until a new one comes. A display that came to show a panel's
// progress would have to be built for them, and the test below would say so.
var neverShown = []string{"score.submit", "marks.done", "panel.reopen"}

// TestRoutineInputsChangeTheDisplayOnlyAsItsOptionsSay (14.10, 14.11; the
// rule of display-refresh-design.md §3 against the views as they are built):
// an input the rule says the display does not show changes nothing of the
// display's view, in any state of any day. And the rule asks for no more than
// it must: under each option alone, every kind the rule has shown under it
// does change the view somewhere in the day.
func TestRoutineInputsChangeTheDisplayOnlyAsItsOptionsSay(t *testing.T) {
	days := displayDays(t)
	inputs, quiet := 0, 0
	changes := map[string]bool{}
	for name, day := range days {
		for _, s := range day {
			if !s.input {
				continue
			}
			inputs++
			if s.changed {
				changes[s.kind] = true
			}
			if !s.shows() {
				quiet++
				if s.changed {
					t.Errorf("%s: %s changed the display, and the rule says it is not shown with timer=%t, deductions=%t, difficulty=%t",
						name, s, s.opts.ShowTimer, s.opts.LiveDeductions, s.opts.LiveDifficulty)
				}
			}
		}
	}
	if inputs < 800 || quiet < 400 {
		t.Errorf("%d inputs, %d of them not shown: the days are not what they are meant to be", inputs, quiet)
	}
	everything := domain.DisplayOptions{ShowTimer: true, LiveDeductions: true, LiveDifficulty: true}
	for _, kind := range neverShown {
		if displayShows[kind](everything) {
			t.Errorf("the rule has %s shown with every option on", kind)
		}
		if changes[kind] {
			t.Errorf("%s changed the display of a routine that is not published: the display must be built for it", kind)
		}
	}
	for name, only := range map[string]domain.DisplayOptions{
		"timer=true,deductions=false,difficulty=false": {ShowTimer: true},
		"timer=false,deductions=true,difficulty=false": {LiveDeductions: true},
		"timer=false,deductions=false,difficulty=true": {LiveDifficulty: true},
	} {
		changed := map[string]bool{}
		for _, s := range days[name] {
			if s.input && s.changed {
				changed[s.kind] = true
			}
		}
		for kind, shows := range displayShows {
			if shows(only) && !changed[kind] {
				t.Errorf("%s: no %s changed the display, and the rule has it shown", name, kind)
			}
		}
	}
}

// TestDisplayIsNotBuiltForInputsItDoesNotShow (22.2): a ring's display is
// built for none of the inputs its options do not have it show, under any
// setting of the options and while they change. With the options as they are
// when nothing was set, that is every input of the day.
func TestDisplayIsNotBuiltForInputsItDoesNotShow(t *testing.T) {
	days := displayDays(t)
	for name, day := range days {
		quiet, built := 0, map[string]int{}
		for _, s := range day {
			if s.input && !s.shows() {
				quiet++
				if s.built {
					built[s.kind]++
				}
			}
		}
		// A score is shown under no setting, so every day has some.
		if quiet < 20 {
			t.Errorf("%s: %d inputs that are not shown: the day is not what it is meant to be", name, quiet)
		}
		var kinds []string
		for _, kind := range slices.Sorted(maps.Keys(built)) {
			kinds = append(kinds, fmt.Sprint(built[kind], " ", kind))
		}
		if len(kinds) > 0 {
			t.Errorf("%s: the display was built for inputs it does not show: %s", name, strings.Join(kinds, ", "))
		}
	}
	inputs := 0
	for _, s := range days["timer=false,deductions=false,difficulty=false"] {
		if s.input {
			inputs++
			if s.shows() {
				t.Errorf("%s is shown with the options as they are when nothing was set", s)
			}
		}
	}
	if inputs < 75 {
		t.Errorf("%d inputs in the day", inputs)
	}
}

// displayNow is a ring's display view as it is built now.
func (ts *testServer) displayNow() string {
	ts.t.Helper()
	var b []byte
	err := ts.Store.Read(ctx, func(tx *sql.Tx) error {
		v, err := ts.Model.BuildDisplayView(tx, ts.ring)
		if err == nil {
			b, err = json.Marshal(v)
		}
		return err
	})
	if err != nil {
		ts.t.Fatal(err)
	}
	return string(b)
}

// timed starts the timer of the ring's first routine and checks that the
// display, whose options have it show the running time, shows it.
func (ts *testServer) timed(display *conn, when string) {
	ts.t.Helper()
	next := &domain.RingNext{}
	next.Ring = ts.ring
	ts.Do(ts.headActor(), next)
	tk := store.Actor{Kind: store.ActorSeat, ID: ts.seats["Timekeeper"].ID}
	ts.Do(tk, &domain.TimerStart{Entry: ts.entries[0], At: second(5)})
	_, sent := display.lastSent(ViewDisplay + ":" + ts.ring)
	if now := ts.displayNow(); string(sent) != now || !strings.Contains(now, `"timer":{`) {
		ts.t.Errorf("%s the display shows\n%s\nand a view built now is\n%s", when, sent, now)
	}
}

// TestDisplayOptionsAreReadWhenTheServerStarts (14.10, 17.2): a server started
// over a competition whose display shows the running time builds the display
// for a timer's start, though no command has set the options since it began.
func TestDisplayOptionsAreReadWhenTheServerStarts(t *testing.T) {
	v := newVenue(t, 1, 5)
	ts := v.ts
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingDisplayShowTimer: true}})
	v.crash()
	_, displays := ts.openDisplays(1)
	ts.timed(displays[0], "after a restart")
}

// TestDisplayOptionsAreReadAfterARestore (14.10, 17.6): a server that restored
// a competition whose display shows the running time builds the display for a
// timer's start: the options are the restored competition's, not those of the
// server before it.
func TestDisplayOptionsAreReadAfterARestore(t *testing.T) {
	ts := newTestServer(t)
	ts.g.Backups = backup.New(ts.Store)
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{
		backup.SettingLocation: filepath.Join(t.TempDir(), "backups"), domain.SettingDisplayShowTimer: true,
	}})
	code, body := org.do("POST", "/api/backup", "")
	var rec backup.Record
	if json.Unmarshal(body, &rec); code != 200 || rec.Path == "" {
		t.Fatalf("backup %d %s", code, body)
	}
	archive, err := os.ReadFile(rec.Path)
	if err != nil {
		t.Fatal(err)
	}

	// The replacement machine, at its first start.
	w := domaintest.New(t, nil)
	mon, err := health.Open(w.Dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := New(w.Store, w.Model, mon)
	g.AllowInsecureOrigins = true
	g.Logf = func(format string, args ...any) { t.Logf(format, args...) }
	srv := httptest.NewServer(g.Handler())
	g.SetAddress(srv.URL)
	t.Cleanup(func() { g.Close(); srv.Close(); mon.Close() })
	if code, body := upload(t, srv.URL, "/api/restore", archive); code != 200 {
		t.Fatalf("restore %d %s", code, body)
	}
	there := &testServer{World: w, t: t, g: g, mon: mon, http: srv, ring: ts.ring, entries: ts.entries, seats: ts.seats}
	_, displays := there.openDisplays(1)
	there.timed(displays[0], "after a restore")
}

// TestDisplayOptionsChangedWhileARoutineIsTimed (16.2, 14.10): the organizer
// turns the running time on, and the timekeeper starts the timer the moment
// the display has the build that change asked for, while the change's refresh
// is still going through the hall's other devices. The start is not in that
// build, so it is the start's own refresh that must build the display: with
// the options as they are now, not as they were when the change's refresh
// began. A server that took the new options only when that refresh had ended
// would pass the start over and leave the display without its running time.
func TestDisplayOptionsChangedWhileARoutineIsTimed(t *testing.T) {
	ts := newTestServer(t)
	_, displays := ts.openDisplays(1)
	view := ViewDisplay + ":" + ts.ring
	// Devices at the join screen: a change of the competition is a view built
	// for each of them, after the display's.
	for i := range 24 {
		c := dial(t, ts)
		c.hello(fmt.Sprint("Idle ", i))
		c.subscribe(ViewMe, ViewJoin)
	}
	next := &domain.RingNext{}
	next.Ring = ts.ring
	ts.Do(ts.headActor(), next)
	tk, entry := store.Actor{Kind: store.ActorSeat, ID: ts.seats["Timekeeper"].ID}, ts.entries[0]
	offered := func() int64 {
		displays[0].mu.Lock()
		defer displays[0].mu.Unlock()
		return displays[0].subs[view].stamp.build
	}
	for round := range 30 {
		before, started := offered(), make(chan error, 1)
		go func() {
			for deadline := time.Now().Add(patience(5 * time.Second)); offered() == before; runtime.Gosched() {
				if time.Now().After(deadline) {
					started <- fmt.Errorf("the display was offered no build for the change of its options")
					return
				}
			}
			_, err := ts.Model.Do(ctx, ts.Store, ts.Request(tk), &domain.TimerStart{Entry: entry, At: second(float64(round*10) + 1)})
			started <- err
		}()
		ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingDisplayShowTimer: true}})
		if err := <-started; err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		_, sent := displays[0].lastSent(view)
		if now := ts.displayNow(); string(sent) != now || !strings.Contains(now, `"timer":{`) {
			t.Fatalf("round %d: the display shows\n%s\nand a view built now is\n%s", round, sent, now)
		}
		ts.Do(tk, &domain.TimerStop{Entry: entry, At: second(float64(round*10) + 2)})
		ts.Do(tk, &domain.TimerReset{Entry: entry, Confirm: domain.Confirmed})
		ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingDisplayShowTimer: false}})
	}
}
