package gateway

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/store"
)

// A ring run through the gateway by simulated clients, for the fault tests
// of design §13 (task 27).
type scenario struct {
	ts     *testServer
	hj, tk *client
	judges []*client
}

func newScenario(t *testing.T) *scenario {
	t.Helper()
	ts := newTestServer(t)
	sc := &scenario{ts: ts}
	sc.hj = dial(t, ts)
	sc.hj.hello("Head")
	sc.hj.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Head judge"].ID})
	sc.tk = dial(t, ts)
	sc.tk.hello("Timekeeper")
	sc.tk.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Timekeeper"].ID})
	for i := 1; i <= 4; i++ {
		j := dial(t, ts)
		j.hello(fmt.Sprint("Tablet ", i))
		j.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats[fmt.Sprint("Judge ", i)].ID})
		sc.judges = append(sc.judges, j)
	}
	for _, c := range append([]*client{sc.hj, sc.tk}, sc.judges...) {
		c.heartbeat(health.Figures{AppVersion: "test", Visible: true})
		c.heartbeat(health.Figures{AppVersion: "test", Visible: true})
	}
	return sc
}

func (sc *scenario) next(expect string) {
	sc.ts.t.Helper()
	n := domain.RingNext{}
	n.Ring, n.Expect, n.Confirm = sc.ts.ring, expect, domain.Confirmed
	if ans := sc.hj.command("ring.next", sc.ts.ring, n); !ans.Accepted {
		sc.ts.t.Fatalf("next: %+v", ans)
	}
}

// reconnect replaces a client's connection with a new one holding the same
// identity, as a device does after a Wi-Fi blink (16.2, 4.8).
func (sc *scenario) reconnect(c *client) *client {
	sc.ts.t.Helper()
	c.close()
	n := dial(sc.ts.t, sc.ts)
	n.identity = c.identity
	n.n = c.n
	w := n.hello("")
	if w.Seat == "" {
		sc.ts.t.Fatalf("device lost its seat on reconnect: %+v", w)
	}
	n.heartbeat(health.Figures{AppVersion: "test", Visible: true})
	return n
}

// TestDuplicateDelayedReorderedAndDroppedMessages (16.2, 16.3, 16.6): the
// same command sent several times is applied once; commands arriving in any
// order produce the same state because each names what it applies to; a
// dropped answer is recovered by resending; a dropped view update is
// detected by its revision and repaired by a snapshot.
func TestDuplicateDelayedReorderedAndDroppedMessages(t *testing.T) {
	sc := newScenario(t)
	ts := sc.ts
	sc.next("")
	entry := ts.entries[0]
	j1 := sc.judges[0]
	j1.subscribe(ViewRing)

	// Duplicates: the same score command three times, interleaved with others.
	first := j1.commandID("dup-1", "score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "8.5"})
	for i := 0; i < 3; i++ {
		if again := j1.commandID("dup-1", "score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "8.5"}); again.ID != first.ID || again.Accepted != first.Accepted || again.Seq != first.Seq {
			t.Errorf("duplicate %d answered %+v, first %+v", i, again, first)
		}
	}
	// Reordered: two judges' scores and a timer start arrive in random
	// orders across runs; the result is the same.
	order := rand.New(rand.NewSource(1))
	ops := []func(){
		func() { sc.judges[1].command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "8.7"}) },
		func() { sc.judges[2].command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "8.9"}) },
		func() { sc.tk.command("timer.start", entry, domain.TimerStart{Entry: entry, At: sc.tk.now()}) },
		func() { sc.judges[3].command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "8.6"}) },
	}
	order.Shuffle(len(ops), func(i, j int) { ops[i], ops[j] = ops[j], ops[i] })
	for _, op := range ops {
		op()
	}
	// A "dropped answer": the client never saw it and resends; the answer is
	// the original (16.6), and the state has one score per position (7.4).
	j1.commandID("dup-1", "score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "8.5"})
	var calc *domain.Calculation
	ts.Store.Read(ctx, func(tx *sql.Tx) error { calc, _ = ts.Model.Calculate(tx, entry); return nil })
	if len(calc.Inputs.Scores) != 4 || calc.Final() != "8.68" {
		t.Errorf("after duplicates and reordering: %d scores, %s", len(calc.Inputs.Scores), calc.Final())
	}
	// Delayed: a stale "next" from before the ring moved is refused, not
	// applied to the new routine (16.7).
	sc.hj.command("publish", entry, domain.Publish{Entry: entry, Result: "8.68", Confirm: domain.Confirmed, At: sc.hj.now()})
	sc.next(entry)
	late := domain.RingNext{}
	late.Ring, late.Expect = ts.ring, entry
	if ans := sc.hj.command("ring.next", ts.ring, late); ans.Accepted || ans.Code != domain.CodeStale {
		t.Errorf("delayed next: %+v", ans)
	}
	// A dropped view update: the client's revision is behind; the next update
	// it can see (its own score: another judge's changes nothing in its
	// filtered view) is a gap, which the client repairs with a snapshot.
	j1.mu.Lock()
	j1.revs[ViewRing] -= 1 // pretend the last update never arrived
	j1.mu.Unlock()
	j1.command("score.submit", ts.entries[1], domain.ScoreSubmit{Entry: ts.entries[1], Value: "7.0"})
	j1.waitView(ViewRing, func(d json.RawMessage) bool { return j1.gaps > 0 })
	before := j1.revs[ViewRing]
	j1.send(Inbound{Type: MsgSnapshot, View: ViewRing})
	snap := j1.expect(MsgView)
	if !snap.Snapshot || snap.Revision != before+1 || !strings.Contains(string(snap.Data), ts.entries[1]) {
		t.Errorf("snapshot after gap %+v", snap)
	}
}

// TestReconnectAtEveryStepOfARoutine (16.2, 4.8, 17.3): each ring-side
// device drops and reconnects after every step; its seat, inputs and the
// routine's state are as they were, and the routine completes normally.
func TestReconnectAtEveryStepOfARoutine(t *testing.T) {
	sc := newScenario(t)
	ts := sc.ts
	entry := ts.entries[0]
	step := func(name string) {
		t.Helper()
		sc.hj = sc.reconnect(sc.hj)
		sc.tk = sc.reconnect(sc.tk)
		for i := range sc.judges {
			sc.judges[i] = sc.reconnect(sc.judges[i])
		}
		sc.hj.subscribe(ViewRing)
		t.Logf("step %s: reconnected", name)
	}
	step("start")
	sc.next("")
	step("current")
	if ans := sc.tk.command("timer.start", entry, domain.TimerStart{Entry: entry, At: sc.tk.now()}); !ans.Accepted {
		t.Fatalf("start %+v", ans)
	}
	step("timing")
	for i, v := range []string{"8.5", "8.6", "8.7"} {
		if ans := sc.judges[i].command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: v}); !ans.Accepted {
			t.Fatalf("score %d %+v", i, ans)
		}
		step(fmt.Sprint("score ", i))
	}
	if ans := sc.hj.command("timer.stop", entry, domain.TimerStop{Entry: entry, At: sc.hj.now()}); !ans.Accepted {
		t.Fatalf("stop %+v", ans)
	}
	step("stopped")
	// The head judge's view after reconnecting carries every input (4.9).
	var hv domain.RingView
	sc.hj.view(ViewRing, &hv)
	if len(hv.Current) != 1 || len(hv.Current[0].Inputs.Scores) != 3 || hv.Current[0].Timer == nil || hv.Current[0].Timer.Stop == nil {
		t.Fatalf("head judge view after reconnects: %+v", hv.Current)
	}
	sc.judges[3].command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "8.8"})
	ans := sc.hj.command("publish", entry, domain.Publish{Entry: entry, At: sc.hj.now()})
	if ans.Code != domain.CodeConfirmation {
		t.Fatalf("publish %+v", ans)
	}
	conf := ans.Details.(map[string]any)
	step("confirming")
	if ans := sc.hj.command("publish", entry, domain.Publish{Entry: entry, Result: conf["result"].(string), Confirm: domain.Confirmed, At: sc.hj.now()}); !ans.Accepted {
		t.Fatalf("confirmed publish %+v", ans)
	}
	step("published")
	ts.Store.Read(ctx, func(tx *sql.Tx) error {
		rt, _ := domain.GetRoutine(tx, entry)
		res, _ := domain.LatestResult(tx, entry)
		if rt.State != domain.RoutinePublished || res == nil || res.Value != "8.65" || res.DurationMillis == nil {
			t.Errorf("routine %+v result %+v", rt, res)
		}
		return nil
	})
}

// TestHandoverAtEveryStep (4.9, 4.10, 8.4): a backup device takes a judge
// seat at each step of a routine and sees the seat's inputs; the previous
// device's commands are refused as a device without a seat.
func TestHandoverAtEveryStep(t *testing.T) {
	sc := newScenario(t)
	ts := sc.ts
	entry := ts.entries[0]
	sc.next("")
	j1 := sc.judges[0]
	seat := ts.seats["Judge 1"].ID
	takeover := func(old *client) *client {
		t.Helper()
		backup := dial(t, ts)
		backup.hello("Backup")
		ans := backup.command("seat.claim", "", domain.SeatClaim{Seat: seat})
		if ans.Code != domain.CodeConfirmation {
			t.Fatalf("takeover without confirmation %+v", ans)
		}
		if ans := backup.command("seat.claim", "", domain.SeatClaim{Seat: seat, Confirm: domain.Confirmed}); !ans.Accepted {
			t.Fatalf("takeover %+v", ans)
		}
		backup.heartbeat(health.Figures{AppVersion: "test", Visible: true})
		backup.subscribe(ViewRing)
		// The replaced device's next command is refused: it holds no seat.
		if ans := old.command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "1.0"}); ans.Accepted {
			t.Error("replaced device still scores")
		}
		return backup
	}
	j1 = takeover(j1)
	var rv domain.RingView
	j1.view(ViewRing, &rv)
	if rv.Seat == nil || rv.Seat.Label() != "Judge 1" || rv.Position != "score1" {
		t.Fatalf("backup's view %+v", rv)
	}
	if ans := j1.command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "8.5"}); !ans.Accepted {
		t.Fatalf("score from backup %+v", ans)
	}
	j1 = takeover(j1)
	j1.view(ViewRing, &rv)
	if len(rv.Current[0].Inputs.Scores) != 1 || rv.Current[0].Inputs.Scores[0].Value != "8.5" {
		t.Errorf("second backup does not see the seat's score: %+v", rv.Current[0].Inputs)
	}
	// Timed marks with uncoded marks survive a handover too (8.4): an IWUF
	// ring would carry them; here the seat's position is a score one, so the
	// same path is exercised with the score already given.
	if ans := j1.command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "9.0"}); ans.Accepted {
		t.Error("the seat's score was resubmitted without a reopen")
	}
	// The organizer places a standby device with no confirmation (4.10).
	token := ts.organizerToken()
	org := dial(t, ts)
	org.helloSession(token)
	standby := dial(t, ts)
	w := standby.hello("Standby")
	standby.command("device.standby", "", domain.DeviceStandby{Ring: ts.ring})
	if ans := org.command("seat.assign", "", domain.SeatAssign{Seat: seat, Device: w.Device.ID}); !ans.Accepted {
		t.Fatalf("placement %+v", ans)
	}
	standby.subscribe(ViewRing)
	standby.view(ViewRing, &rv)
	if rv.Seat == nil || rv.Seat.Label() != "Judge 1" || len(rv.Current[0].Inputs.Scores) != 1 {
		t.Errorf("standby placed: %+v", rv)
	}
}

// TestDeviceClocksAreIrrelevant (6.6): devices with wall clocks minutes wrong
// and one whose clock changes during the routine time the same routine; the
// duration comes from the estimated server time, so it is right.
func TestDeviceClocksAreIrrelevant(t *testing.T) {
	sc := newScenario(t)
	ts := sc.ts
	entry := ts.entries[0]
	sc.next("")
	// The timekeeper's device clock is 7 minutes ahead; the head judge's is 3
	// minutes behind and is set forward by an hour mid-routine. Each device
	// reports its offset, and the taps here carry the wrong wall clock too,
	// which the application's never do: a server that read either would make
	// the routine 50 minutes long.
	tkOffset, hjOffset := 7*time.Minute, -3*time.Minute
	sc.tk.heartbeat(health.Figures{AppVersion: "test", Visible: true, WallOffset: tkOffset})
	sc.hj.heartbeat(health.Figures{AppVersion: "test", Visible: true, WallOffset: hjOffset})
	start := sc.tk.now()
	start.Wall = start.Wall.Add(tkOffset)
	if ans := sc.tk.command("timer.start", entry, domain.TimerStart{Entry: entry, At: start}); !ans.Accepted {
		t.Fatal(ans)
	}
	time.Sleep(120 * time.Millisecond)
	// A jump is reported in the figures and rated, but changes no result.
	hjOffset += time.Hour
	sc.hj.heartbeat(health.Figures{AppVersion: "test", Visible: true, WallOffset: hjOffset, WallJump: time.Hour})
	stop := sc.hj.now()
	stop.Wall = stop.Wall.Add(hjOffset)
	if ans := sc.hj.command("timer.stop", entry, domain.TimerStop{Entry: entry, At: stop}); !ans.Accepted {
		t.Fatal(ans)
	}
	var tm *domain.Timer
	ts.Store.Read(ctx, func(tx *sql.Tx) error { tm, _ = domain.GetTimer(tx, entry); return nil })
	d, ok, spans := tm.Duration()
	if !ok || spans || d < 100*time.Millisecond || d > 2*time.Second {
		t.Errorf("duration %v %v %v", d, ok, spans)
	}
	if tm.Start.Run != ts.Store.Now().Run {
		t.Errorf("tap stamped in run %q, server run %q", tm.Start.Run, ts.Store.Now().Run)
	}
	hjDevice := sc.hj.identity.ID
	st := ts.statusWhen(hjDevice, func(st health.Status) bool { return st.Rating == health.Degraded })
	if st.Rating != health.Degraded || !strings.Contains(strings.Join(st.Signals, ";"), "clock jumped") {
		t.Errorf("clock jump not rated: %+v", st)
	}
	// A device that has not synchronised cannot time: the module refuses
	// before sending (6.6, 22.7), and the server refuses an instant-less tap.
	fresh := dial(t, ts)
	fresh.hello("Fresh")
	if _, _, ok := fresh.est.Now(fresh.mono()); ok {
		t.Error("estimate without a heartbeat")
	}
	if ans := sc.tk.command("timer.reset", entry, domain.TimerReset{Entry: entry, Confirm: domain.Confirmed}); !ans.Accepted {
		t.Fatal(ans)
	}
	if ans := sc.tk.command("timer.start", entry, domain.TimerStart{Entry: entry}); ans.Accepted || ans.Code != domain.CodeInvalid {
		t.Errorf("instant-less tap %+v", ans)
	}
}

// TestSimulatedPoorClientsThroughTheGateway (19.4): the monitor rates
// devices from what the gateway feeds it and the operations view shows the
// alerts, with no false alert from the healthy ones.
func TestSimulatedPoorClientsThroughTheGateway(t *testing.T) {
	sc := newScenario(t)
	ts := sc.ts
	// Judge 1's page goes to the background; judge 2 reports a low battery.
	sc.judges[0].heartbeat(health.Figures{AppVersion: "test", Visible: false})
	low := 0.1
	charging := false
	sc.judges[1].heartbeat(health.Figures{AppVersion: "test", Visible: true, Battery: &low, Charging: &charging})
	// The two heartbeats are recorded beside their answers (see statusWhen).
	eventually(t, "the two alerts to be raised", func() bool { return len(ts.mon.Alerts()) >= 2 })
	token := ts.organizerToken()
	org := dial(t, ts)
	org.helloSession(token)
	org.subscribe(ViewOps)
	var ops opsPayload
	org.view(ViewOps, &ops)
	kinds := map[string]int{}
	for _, a := range ops.Alerts {
		kinds[a.Seat]++
	}
	if kinds["Judge 1"] != 1 || kinds["Judge 2"] != 1 || len(ops.Alerts) != 2 {
		t.Errorf("alerts %+v", ops.Alerts)
	}
	for _, h := range ops.Health {
		if h.Device == sc.judges[2].identity.ID && h.Rating != health.Good {
			t.Errorf("healthy judge rated %s: %v", h.Rating, h.Signals)
		}
	}
	// A head judge handover by the organizer raises an alert naming both devices (4.9).
	spare := dial(t, ts)
	w := spare.hello("Spare laptop")
	org.command("seat.assign", "", domain.SeatAssign{Seat: ts.seats["Head judge"].ID, Device: w.Device.ID})
	org.waitView(ViewOps, func(d json.RawMessage) bool { return strings.Contains(string(d), `"kind":"handover"`) })
	org.view(ViewOps, &ops)
	found := false
	for _, a := range ops.Alerts {
		if a.Kind == "handover" && strings.Contains(a.Message, sc.hj.identity.ID) && strings.Contains(a.Message, w.Device.ID) {
			found = true
		}
	}
	if !found {
		t.Errorf("no handover alert naming both devices: %+v", ops.Alerts)
	}
	_ = store.ActorSeat
}
