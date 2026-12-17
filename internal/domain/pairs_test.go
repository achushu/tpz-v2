package domain

import (
	"database/sql"
	"testing"
	"time"
)

// pairRing is a ring whose USWU event has entries d, e and a third USWU
// event with entry f, all pairable.
func pairRing(t *testing.T) (*ringFixture, string) {
	r := newRing(t)
	us2 := r.event("us2", "USWU 2", uswu, "")
	c := r.competitor("cf", "Competitor F")
	r.entries["f"] = r.do(&EntryCreate{Key: "us2/f", Event: us2, Competitor: c})
	return r, us2
}

func (r *ringFixture) pair() *Pair {
	r.t.Helper()
	var p *Pair
	r.read(func(tx *sql.Tx) error {
		var err error
		p, err = ActivePair(tx, r.ring)
		return err
	})
	return p
}

func (r *ringFixture) scoreAll(entry string, v string) {
	r.t.Helper()
	for i := 1; i <= 4; i++ {
		r.must(r.as(r.judge(i), "", &ScoreSubmit{Entry: entry, Value: v}))
	}
}

// The running order tells the head judge which entries the current one may
// be paired with, and pair.form agrees with it for every entry (23.1).
func TestRunningOrderMarksPartners(t *testing.T) {
	r, _ := pairRing(t)
	a, d, e, f := r.entries["a"], r.entries["d"], r.entries["e"], r.entries["f"]
	head := r.seats["Head judge"]
	judge := r.seats["Judge 1"]
	pairable := func(v Viewer) string {
		t.Helper()
		out := ""
		r.read(func(tx *sql.Tx) error {
			view, err := r.m.BuildRingView(tx, r.ring, v)
			if err != nil {
				return err
			}
			for _, o := range view.RunningOrder {
				if o.Pairable {
					out += r.letterOf(o.Entry)
				}
			}
			return nil
		})
		return out
	}
	hj := Viewer{Seat: &head}
	// No current entry; then an IWUF entry, whose ruleset forbids pairing.
	if got := pairable(hj); got != "" {
		t.Errorf("no current entry: %q", got)
	}
	r.goTo(a)
	if got := pairable(hj); got != "" {
		t.Errorf("IWUF current: %q", got)
	}
	// A USWU entry: every other unpublished USWU entry, across events; never itself or IWUF.
	r.goTo(d)
	if got := pairable(hj); got != "ef" {
		t.Errorf("d current: %q", got)
	}
	if got := pairable(Viewer{Seat: &judge}); got != "" {
		t.Errorf("a judge is offered partners: %q", got)
	}
	// What is offered is what pair.form accepts.
	for letter, id := range r.entries {
		err := r.as(r.head, "", &PairForm{Ring: r.ring, Partner: id, Expect: d})
		offered := letter == "e" || letter == "f"
		if (err == nil) != offered {
			t.Errorf("%s: offered %v, pair.form: %v", letter, offered, err)
		}
		if err == nil {
			r.must(r.as(r.head, "", &PairUnpair{Ring: r.ring, Pair: r.pair().ID, Keep: d}))
		}
	}
	// A published entry is not offered; nothing is while a pair is current
	// or once the current routine is published.
	r.setState(e, RoutinePublished)
	if got := pairable(hj); got != "f" {
		t.Errorf("e published: %q", got)
	}
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: d}))
	if got := pairable(hj); got != "" {
		t.Errorf("a pair is current: %q", got)
	}
	r.must(r.as(r.head, "", &PairUnpair{Ring: r.ring, Pair: r.pair().ID, Keep: d}))
	r.setState(d, RoutinePublished)
	if got := pairable(hj); got != "" {
		t.Errorf("current is published: %q", got)
	}
}

func TestPairsFormRunAndPublish(t *testing.T) {
	r, _ := pairRing(t)
	d, e, f := r.entries["d"], r.entries["e"], r.entries["f"]
	a := r.entries["a"]
	r.goTo(d)
	// Refusals: IWUF partner (ruleset forbids pairing and differs), itself, unknown, stale.
	err := r.as(r.head, "", &PairForm{Ring: r.ring, Partner: a, Expect: d})
	rejectedWith(t, err, CodeWrongState, "does not allow paired routines")
	err = r.as(r.head, "", &PairForm{Ring: r.ring, Partner: d, Expect: d})
	rejectedWith(t, err, CodeInvalid, "with itself")
	err = r.as(r.head, "", &PairForm{Ring: r.ring, Partner: "nope", Expect: d})
	rejectedWith(t, err, CodeNotFound, "not in this ring")
	err = r.as(r.head, "", &PairForm{Ring: r.ring, Partner: e, Expect: e})
	rejectedWith(t, err, CodeStale, "moved on")
	if err := r.as(r.judge(1), "", &PairForm{Ring: r.ring, Partner: e, Expect: d}); err == nil {
		t.Error("a judge paired")
	}
	// Pairing with an entry across an event boundary (f) is fine under the same ruleset (23.1).
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: d}))
	p := r.pair()
	if p == nil || p.EntryA != d || p.EntryB != f || p.PositionA != Front || p.PositionB != Back {
		t.Fatalf("pair %+v", p)
	}
	if cur := r.cursor(); cur.EntryID != d || cur.PairID != p.ID {
		t.Errorf("cursor moved: %+v", cur)
	}
	err = r.as(r.head, "", &PairForm{Ring: r.ring, Partner: e, Expect: d})
	rejectedWith(t, err, CodeWrongState, "already current")
	// Both are current: inputs for both; swap positions; one start times both (23.6).
	r.must(r.as(r.head, "", &PairPositions{Ring: r.ring, Pair: p.ID}))
	if p = r.pair(); p.PositionA != Back || p.PositionB != Front {
		t.Errorf("after swap %+v", p)
	}
	r.must(r.as(r.tk, "", &TimerStart{Entry: d, At: at(10)}))
	err = r.as(r.tk, "", &TimerStart{Entry: f, At: at(10.5)})
	rejectedWith(t, err, CodeStale, "already started")
	r.must(r.as(r.tk, "", &TimerStop{Entry: f, At: at(70)}))
	r.must(r.as(r.tk, "", &TimerStop{Entry: d, At: at(75)}))
	r.read(func(tx *sql.Tx) error {
		td, _ := GetTimer(tx, d)
		tf, _ := GetTimer(tx, f)
		if dd, _, _ := td.Duration(); dd != 65*time.Second {
			t.Errorf("d timed %v", dd)
		}
		if df, _, _ := tf.Duration(); df != 60*time.Second {
			t.Errorf("f timed %v", df)
		}
		return nil
	})
	r.scoreAll(d, "8.0")
	r.scoreAll(f, "9.0")
	// Publish both with one confirmation (23.7): the confirmation shows both.
	err = r.as(r.head, "", &Publish{Entry: d, Both: &PublishPartner{Entry: f}, At: at(100)})
	rej, _ := IsRejection(err)
	conf := rej.Details.(*Confirmation)
	if conf.Result != "8.00" || conf.Partner == nil || conf.Partner.Result != "9.00" || conf.Partner.Competitor != "Competitor F" {
		t.Fatalf("confirmation %+v", conf)
	}
	err = r.as(r.head, "", &Publish{Entry: d, Result: "8.00", Both: &PublishPartner{Entry: e, Result: "9.00"}, Confirm: Confirmed, At: at(100)})
	rejectedWith(t, err, CodeWrongState, "not paired with that entry")
	r.must(r.as(r.head, "", &Publish{Entry: d, Result: "8.00", Both: &PublishPartner{Entry: f, Result: "9.00"}, Confirm: Confirmed, At: at(100)}))
	r.read(func(tx *sql.Tx) error {
		for _, id := range []string{d, f} {
			rt, _ := GetRoutine(tx, id)
			if rt.State != RoutinePublished {
				t.Errorf("%s not published", id)
			}
		}
		// Display queue: both results, in running order, each getting its full time (23.11).
		queue, _ := DisplayQueue(tx, r.ring)
		if len(queue) != 2 || queue[0].EntryID != d || queue[1].EntryID != f {
			t.Fatalf("queue %+v", queue)
		}
		T := 20 * time.Second
		pub := queue[0].Published
		if s, _ := Showing(queue, pub.Add(5*time.Second), T); s == nil || s.EntryID != d {
			t.Errorf("at +5 s showing %+v", s)
		}
		if s, end := Showing(queue, pub.Add(25*time.Second), T); s == nil || s.EntryID != f || !end.Equal(pub.Add(40*time.Second)) {
			t.Errorf("at +25 s showing %+v until %v", s, end)
		}
		if s, _ := Showing(queue, pub.Add(41*time.Second), T); s != nil {
			t.Errorf("at +41 s still showing %+v", s)
		}
		return nil
	})
	// Next after the pair: the cursor was at d; the partner f is skipped, so e comes (23.9).
	r.must(r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: d}}))
	if cur := r.cursor(); r.letterOf(cur.EntryID) != "e" || cur.PairID != "" {
		t.Errorf("after the pair, cursor %+v (%s)", cur, r.letterOf(cur.EntryID))
	}
	// Each routine ranks on its own (23.12): results exist independently.
	r.verify()
}

func TestUnpairKeepsInputsAndSkipsThePartnerOnce(t *testing.T) {
	r, _ := pairRing(t)
	d, e, f := r.entries["d"], r.entries["e"], r.entries["f"]
	// Pair d with the earlier? d is first; pair with e (next): "next" afterwards passes over e.
	r.goTo(d)
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: e, Expect: d}))
	p := r.pair()
	r.scoreAll(e, "7.5")
	r.must(r.as(r.judge(1), "", &ScoreSubmit{Entry: d, Value: "8.0"}))
	// Unpair keeping d; e keeps its inputs and place, unpublished (23.8).
	err := r.as(r.head, "", &PairUnpair{Ring: r.ring, Pair: p.ID, Keep: "nope"})
	rejectedWith(t, err, CodeInvalid, "not in the pair")
	r.must(r.as(r.head, "", &PairUnpair{Ring: r.ring, Pair: p.ID, Keep: d}))
	err = r.as(r.head, "", &PairUnpair{Ring: r.ring, Pair: p.ID, Keep: d})
	rejectedWith(t, err, CodeStale, "not current")
	cur := r.cursor()
	if cur.EntryID != d || cur.PairID != "" || cur.Skip != e {
		t.Fatalf("cursor after unpair %+v", cur)
	}
	// e is no longer current: its inputs are kept but refused.
	err = r.as(r.judge(2), "", &ScoreSubmit{Entry: e, Value: "7.0"})
	rejectedWith(t, err, CodeWrongState, "not the ring's current one")
	if c := r.calc(e); len(c.Inputs.Scores) != 4 {
		t.Errorf("e lost inputs: %d", len(c.Inputs.Scores))
	}
	// Publish d; next passes over e to f (D17); e is reached with a specific call.
	for i := 2; i <= 4; i++ {
		r.must(r.as(r.judge(i), "", &ScoreSubmit{Entry: d, Value: "8.0"}))
	}
	r.publish(d)
	r.must(r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: d}}))
	if r.letterOf(r.cursor().EntryID) != "f" {
		t.Errorf("next after unpair went to %s", r.letterOf(r.cursor().EntryID))
	}
	r.must(r.as(r.head, "", &RingGoto{cursorCommon: cursorCommon{Ring: r.ring, Expect: f, Confirm: Confirmed}, Entry: e}))
	if c := r.calc(e); c.Final() != "7.50" {
		t.Errorf("e's result %s", c.Final())
	}
	// Pairing with an earlier entry leaves the cursor in place: from e pair with d? d is published; pair with f (later) then unpair keeping f.
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: e}))
	p = r.pair()
	if p.PositionA != Front || p.PositionB != Back {
		t.Errorf("positions %+v", p)
	}
	r.must(r.as(r.head, "", &PairUnpair{Ring: r.ring, Pair: p.ID, Keep: f}))
	if cur := r.cursor(); cur.EntryID != f || cur.Skip != e {
		t.Errorf("cursor %+v", cur)
	}
	r.verify()
}

// Next is offered where it would be accepted: the routines left after the
// cursor are the partner of the pair on the floor or the one just left, which
// "next" passes over (23.9).
func TestNextIsOfferedAsItIsAccepted(t *testing.T) {
	r, _ := pairRing(t)
	d, e, f := r.entries["d"], r.entries["e"], r.entries["f"]
	check := func(when, expect string, want bool) {
		t.Helper()
		r.read(func(tx *sql.Tx) error {
			v, err := r.m.BuildRingView(tx, r.ring, Viewer{Organizer: true})
			if err != nil {
				return err
			}
			if v.HasNext != want || (v.NextEvent != nil && !want) {
				t.Errorf("%s: next offered %v (event %v), want %v", when, v.HasNext, v.NextEvent, want)
			}
			return nil
		})
		if !want {
			err := r.as(r.head, "", &RingNext{cursorCommon: cursorCommon{Ring: r.ring, Expect: expect, Confirm: Confirmed}})
			rejectedWith(t, err, CodeWrongState, "no unpublished entries left")
		}
	}
	r.goTo(e)
	check("f is left", e, true)
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: e}))
	check("paired with the last", e, false)
	r.must(r.as(r.head, "", &PairUnpair{Ring: r.ring, Pair: r.pair().ID, Keep: e}))
	check("the partner just left", e, false)
	r.goTo(d)
	check("called again, both are left", d, true)
	r.verify()
}

// Once only one routine's timing of a pair is discarded, starting it starts
// that one alone and the partner keeps its time (6.4, 23.6).
func TestStartAfterResettingOneOfAPair(t *testing.T) {
	r, _ := pairRing(t)
	d, e := r.entries["d"], r.entries["e"]
	r.goTo(d)
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: e, Expect: d}))
	starts := func() (sd, se *Timer) {
		r.read(func(tx *sql.Tx) error { sd, _ = GetTimer(tx, d); se, _ = GetTimer(tx, e); return nil })
		return
	}
	r.must(r.as(r.tk, "", &TimerStart{Entry: d, At: at(10)}))
	r.must(r.as(r.tk, "", &TimerStop{Entry: d, At: at(70)}))
	r.must(r.as(r.tk, "", &TimerReset{Entry: e, Confirm: Confirmed}))
	rejectedWith(t, r.as(r.tk, "", &TimerStart{Entry: d, At: at(80)}), CodeStale, "already started")
	r.must(r.as(r.tk, "", &TimerStart{Entry: e, At: at(90)}))
	sd, se := starts()
	if sd == nil || sd.Stop == nil || sd.Start.Mono != at(10).Mono || se == nil || se.Start.Mono != at(90).Mono {
		t.Errorf("timers after the restart: %+v %+v", sd, se)
	}
	// With both discarded one start is both's again; a published partner is never started.
	r.must(r.as(r.tk, "", &TimerReset{Entry: d, Confirm: Confirmed}))
	r.must(r.as(r.tk, "", &TimerReset{Entry: e, Confirm: Confirmed}))
	r.must(r.as(r.tk, "", &TimerStart{Entry: e, At: at(100)}))
	if sd, se = starts(); sd == nil || se == nil {
		t.Errorf("one start left one of the pair: %+v %+v", sd, se)
	}
	r.must(r.as(r.tk, "", &TimerReset{Entry: d, Confirm: Confirmed}))
	r.must(r.as(r.tk, "", &TimerReset{Entry: e, Confirm: Confirmed}))
	r.scoreAll(d, "8.0")
	r.publish(d)
	r.must(r.as(r.tk, "", &TimerStart{Entry: e, At: at(120)}))
	if sd, se = starts(); sd != nil || se == nil {
		t.Errorf("beside a published partner: %+v %+v", sd, se)
	}
	r.verify()
}

func TestPairingSwitchPerEvent(t *testing.T) {
	r, us2 := pairRing(t)
	d, f := r.entries["d"], r.entries["f"]
	r.do(&EventUpdate{ID: us2, PairingAllowed: ptr(false)})
	r.goTo(d)
	err := r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: d})
	rejectedWith(t, err, CodeWrongState, "the organizer turned pairing off")
	// A published partner is refused too.
	e := r.entries["e"]
	r.goTo(e)
	r.scoreAll(e, "8.0")
	r.publish(e)
	r.goTo(d)
	err = r.as(r.head, "", &PairForm{Ring: r.ring, Partner: e, Expect: d})
	rejectedWith(t, err, CodeWrongState, "already published")
	// Explicit partner position.
	r.do(&EventUpdate{ID: us2, PairingAllowed: ptr(true)})
	r.must(r.as(r.head, "", &PairForm{Ring: r.ring, Partner: f, Expect: d, PartnerPosition: Front}))
	if p := r.pair(); p.PositionA != Back || p.PositionB != Front {
		t.Errorf("explicit positions %+v", p)
	}
	r.verify()
}

// A pair's floor positions by entry, and the display settings the ring
// displays and the venue board read alike (14.3, 20.5).
func TestPairPositionAndDisplayOptions(t *testing.T) {
	p := &Pair{EntryA: "a", EntryB: "b", PositionA: Back, PositionB: Front}
	if p.Position("a") != Back || p.Position("b") != Front || p.Position("c") != "" {
		t.Errorf("positions %q %q %q", p.Position("a"), p.Position("b"), p.Position("c"))
	}
	for _, c := range []struct {
		s    Settings
		lang string
		time time.Duration
	}{
		{nil, "en", DefaultDisplayResultTime},
		{Settings{SettingDisplayLanguage: "", SettingDisplayResultSeconds: 0.0}, "en", DefaultDisplayResultTime},
		{Settings{SettingDisplayLanguage: "zh", SettingDisplayResultSeconds: 12.5}, "zh", 12500 * time.Millisecond},
		{Settings{SettingDisplayLanguage: 7, SettingDisplayResultSeconds: "12"}, "en", DefaultDisplayResultTime},
	} {
		if o := DisplayOptionsOf(c.s); o.Language != c.lang || o.ResultTime != c.time {
			t.Errorf("%v: %q %v", c.s, o.Language, o.ResultTime)
		}
	}
	// 14.10: the scores, their random order and the rank are on, the running
	// time and the live deductions and difficulty off, until each is set; a
	// value that is not a yes or no leaves the default.
	if o := DisplayOptionsOf(nil); !o.ShowScores || !o.RandomizeScores || !o.ShowRank || o.ShowTimer || o.LiveDeductions || o.LiveDifficulty {
		t.Errorf("defaults %+v", o)
	}
	if o := DisplayOptionsOf(Settings{SettingDisplayShowScores: false, SettingDisplayRandomizeScores: false, SettingDisplayShowRank: false, SettingDisplayShowTimer: true,
		SettingDisplayLiveDeductions: true, SettingDisplayLiveDifficulty: true}); o.ShowScores || o.RandomizeScores || o.ShowRank || !o.ShowTimer || !o.LiveDeductions || !o.LiveDifficulty {
		t.Errorf("set %+v", o)
	}
	if o := DisplayOptionsOf(Settings{SettingDisplayRandomizeScores: "off", SettingDisplayShowRank: 0.0, SettingDisplayLiveDeductions: "on"}); !o.RandomizeScores || !o.ShowRank || o.LiveDeductions {
		t.Errorf("not a yes or no %+v", o)
	}
	if JoinCodeOf(nil) != "" || JoinCodeOf(Settings{SettingJoinCode: "tiger"}) != "tiger" || JoinCodeOf(Settings{SettingJoinCode: 5.0}) != "" {
		t.Error("join code")
	}
}
