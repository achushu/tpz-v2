package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// What the Phase 5 applications rely on beyond the Phase 4 protocol: the
// device status view (4.8, 4.10), the replaced notice (4.9), the Ready?
// request and its answer (19.13), the rejected-resend relay (16.8), the
// ruleset endpoint (8.2), the panel and comparison in the judge's view (7.1,
// 7.8), display modes (14.5) and the head judge's declaration correction
// (9.5).

func TestDeviceStatusViewAndReplacedNotice(t *testing.T) {
	ts := newTestServer(t)
	d1 := dial(t, ts)
	d1.hello("Tablet 1")
	d1.subscribe(ViewMe)
	var me MeView
	d1.view(ViewMe, &me)
	if me.Seat != nil || me.Device == "" || me.Replaced {
		t.Fatalf("status before a seat: %+v", me)
	}
	if ans := d1.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 1"].ID}); !ans.Accepted {
		t.Fatalf("claim %+v", ans)
	}
	d1.waitView(ViewMe, func(d json.RawMessage) bool { return strings.Contains(string(d), `"seat":{`) })
	d1.view(ViewMe, &me)
	if me.Seat == nil || me.Seat.Label() != "Judge 1" || me.RingName != "Ring 1" {
		t.Fatalf("status with a seat: %+v", me)
	}
	// A backup device takes the seat after one confirmation; the first
	// device is told it was replaced and its status says so (4.9).
	d2 := dial(t, ts)
	d2.hello("Tablet 2")
	ans := d2.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 1"].ID})
	if ans.Code != "needs-confirmation" {
		t.Fatalf("takeover without confirmation: %+v", ans)
	}
	if ans := d2.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 1"].ID, Confirm: domain.Confirmed}); !ans.Accepted {
		t.Fatalf("takeover %+v", ans)
	}
	if m := d1.expect(MsgNoticeS); m.Notice.Kind != "replaced" {
		t.Errorf("replaced device got %+v", m.Notice)
	}
	d1.waitView(ViewMe, func(d json.RawMessage) bool { return strings.Contains(string(d), `"replaced":true`) })
	me = MeView{}
	d1.view(ViewMe, &me)
	if me.Seat != nil {
		t.Errorf("replaced device still shows a seat: %+v", me)
	}
	// The organizer gives the replaced device another seat: it is not replaced
	// any more, and losing that seat later is a release, not a replacement (4.5).
	org := dial(t, ts)
	org.helloSession(ts.organizerToken())
	if ans := org.command("seat.assign", "", domain.SeatAssign{Seat: ts.seats["Judge 2"].ID, Device: me.Device}); !ans.Accepted {
		t.Fatalf("assign %+v", ans)
	}
	d1.waitView(ViewMe, func(d json.RawMessage) bool {
		return strings.Contains(string(d), `"seat":{`) && !strings.Contains(string(d), `"replaced"`)
	})
	if ans := org.command("seat.release", "", domain.SeatRelease{Seat: ts.seats["Judge 2"].ID}); !ans.Accepted {
		t.Fatalf("release %+v", ans)
	}
	d1.waitView(ViewMe, func(d json.RawMessage) bool {
		return !strings.Contains(string(d), `"seat":{`) && !strings.Contains(string(d), `"replaced"`)
	})
	// The organizer and a display have no status view.
	disp := dial(t, ts)
	disp.send(Inbound{Type: MsgHello, Display: ts.ring})
	disp.expect(MsgWelcome)
	disp.send(Inbound{Type: MsgSubscribe, Views: []string{ViewMe}})
	if m := disp.expect(MsgError); !strings.Contains(m.Message, "only a device") {
		t.Errorf("%+v", m)
	}
}

func TestReadyRequestAndRejectedRelay(t *testing.T) {
	ts := newTestServer(t)
	hj := dial(t, ts)
	hj.hello("Head laptop")
	hj.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Head judge"].ID})
	j1 := dial(t, ts)
	j1.hello("Tablet 1")
	j1.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 1"].ID})
	// Only the organizer asks the ring whether it is ready (19.13): no seat
	// may, the head judge's included.
	for _, c := range []*client{j1, hj} {
		c.send(Inbound{Type: MsgNotice, Kind: "ready-request"})
		if m := c.expect(MsgError); !strings.Contains(m.Message, "organizer") {
			t.Errorf("%+v", m)
		}
	}
	if err := ts.g.ReadyRequest(context.Background(), ts.ring); err != nil {
		t.Fatal(err)
	}
	if m := j1.expect(MsgNoticeS); m.Notice.Kind != "ready" {
		t.Errorf("judge got %+v", m.Notice)
	}
	j1.send(Inbound{Type: MsgNotice, Kind: "ready"})
	time.Sleep(50 * time.Millisecond)
	if st := ts.mon.Status(j1.identity.ID); st.ReadyAt == nil {
		t.Errorf("ready answer not recorded: %+v", st)
	}
	// A queued input rejected on resend is raised to the head judge (16.8).
	j1.send(Inbound{Type: MsgNotice, Kind: "rejected", Text: "score.submit: the routine is published"})
	// The head judge's own device got the Ready? notice too; the relay follows.
	m := hj.expect(MsgNoticeS)
	for m.Notice.Kind == "ready" {
		m = hj.expect(MsgNoticeS)
	}
	if m.Notice.Kind != "message" || !strings.Contains(m.Notice.Text, "Judge 1") || !strings.Contains(m.Notice.Text, "published") {
		t.Errorf("head judge got %+v", m.Notice)
	}
}

func TestRulesetEndpoint(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Get(ts.http.URL + "/api/ruleset/uswu-ten-point/1")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("ruleset: %v %v", err, resp)
	}
	body, _ := io.ReadAll(resp.Body)
	var def map[string]any
	if err := json.Unmarshal(body, &def); err != nil {
		t.Fatal(err)
	}
	if def["id"] != "uswu-ten-point" || def["panels"] == nil || def["examples"] != nil || def["presentation"] == nil {
		t.Errorf("definition keys: %v", keys(def))
	}
	if resp, _ := http.Get(ts.http.URL + "/api/ruleset/nope/1"); resp.StatusCode != 404 {
		t.Errorf("unknown ruleset: %d", resp.StatusCode)
	}
}

func keys(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestJudgeViewPanelAndComparison(t *testing.T) {
	ts := newTestServer(t)
	hj := dial(t, ts)
	hj.hello("Head laptop")
	hj.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Head judge"].ID})
	j1 := dial(t, ts)
	j1.hello("Tablet 1")
	j1.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 1"].ID})
	next := domain.RingNext{}
	next.Ring = ts.ring
	hj.command("ring.next", ts.ring, next)
	hj.subscribe(ViewRing)
	j1.subscribe(ViewRing)
	var rv domain.RingView
	j1.view(ViewRing, &rv)
	// The judge's panel with its range (7.1); the head judge's every panel
	// with the adjustment increment (11.4) and pairing (23.13).
	if rv.Panel == nil || rv.Panel.Input != "score" || rv.Panel.Range == nil || rv.Panel.Range.Increment != "0.01" || rv.Panel.Range.Max != "10" {
		t.Errorf("judge panel %+v", rv.Panel)
	}
	var hv domain.RingView
	hj.view(ViewRing, &hv)
	if len(hv.Panels) != 1 || !hv.Panels[0].HeadJudge || hv.AdjustmentIncrement != "0.01" || !hv.Pairing {
		t.Errorf("head judge panels %+v pairing %v", hv.Panels, hv.Pairing)
	}
	// After a publish the judge's view carries the comparison (7.8).
	j1.command("score.submit", ts.entries[0], domain.ScoreSubmit{Entry: ts.entries[0], Value: "8.5"})
	ans := hj.command("publish", ts.entries[0], domain.Publish{Entry: ts.entries[0]})
	conf := ans.Details.(map[string]any)
	if ans := hj.command("publish", ts.entries[0], domain.Publish{Entry: ts.entries[0], Result: conf["result"].(string), Confirm: domain.Confirmed}); !ans.Accepted {
		t.Fatalf("publish %+v", ans)
	}
	j1.waitView(ViewRing, func(d json.RawMessage) bool { return strings.Contains(string(d), `"last_published"`) })
	j1.view(ViewRing, &rv)
	c := rv.LastPublished
	if c == nil || c.Entry != ts.entries[0] || c.Competitor != "Competitor 0" || c.Panel != "score" || c.Component != "8.5" || len(c.Own) != 1 || c.Own[0] != "8.5" || c.Result != "" {
		t.Errorf("comparison %+v", c)
	}
	if c.Published.IsZero() || time.Since(c.Published) > time.Minute {
		t.Errorf("published time %v", c.Published)
	}
}

func TestDisplayModes(t *testing.T) {
	ts := newTestServer(t)
	hj := dial(t, ts)
	hj.hello("Head laptop")
	hj.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Head judge"].ID})
	j1 := dial(t, ts)
	j1.hello("Tablet 1")
	j1.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 1"].ID})
	disp := dial(t, ts)
	disp.send(Inbound{Type: MsgHello, Display: ts.ring})
	disp.expect(MsgWelcome)
	disp.subscribe(ViewDisplay + ":" + ts.ring)
	next := domain.RingNext{}
	next.Ring = ts.ring
	hj.command("ring.next", ts.ring, next)
	j1.command("score.submit", ts.entries[0], domain.ScoreSubmit{Entry: ts.entries[0], Value: "8.5"})
	ans := hj.command("publish", ts.entries[0], domain.Publish{Entry: ts.entries[0]})
	conf := ans.Details.(map[string]any)
	hj.command("publish", ts.entries[0], domain.Publish{Entry: ts.entries[0], Result: conf["result"].(string), Confirm: domain.Confirmed})
	disp.waitView(ViewDisplay+":"+ts.ring, func(d json.RawMessage) bool { return strings.Contains(string(d), `"queue":[{`) })
	var dv domain.DisplayView
	disp.view(ViewDisplay+":"+ts.ring, &dv)
	// The published result is queued with its publish time, the last result
	// and the standings are there for the rank (14.3, 14.4).
	if dv.Mode != domain.DisplayLive || len(dv.Queue) != 1 || dv.LastResult == nil || dv.LastResult.Value != "8.50" || len(dv.Standings) != 1 || dv.Standings[0].Rank != 1 {
		t.Errorf("display view %+v", dv)
	}
	if time.Since(dv.Queue[0].Published) > time.Minute {
		t.Errorf("queued result published at %v", dv.Queue[0].Published)
	}
	// Display control is the organizer's (14.5), never the head judge's; a
	// mode change clears the queue, the one thing that cuts a result short.
	if ans := hj.command("display.mode", ts.ring, domain.DisplayMode{Ring: ts.ring, Mode: domain.DisplayBlank}); ans.Accepted || ans.Code != "not-entitled" {
		t.Errorf("head judge set the display mode: %+v", ans)
	}
	org := dial(t, ts)
	org.helloSession(ts.organizerToken())
	if ans := org.command("display.mode", ts.ring, domain.DisplayMode{Ring: ts.ring, Mode: domain.DisplayBlank, Message: "Lunch"}); !ans.Accepted {
		t.Fatalf("display.mode %+v", ans)
	}
	disp.waitView(ViewDisplay+":"+ts.ring, func(d json.RawMessage) bool { return strings.Contains(string(d), `"mode":"blank"`) })
	dv = domain.DisplayView{}
	disp.view(ViewDisplay+":"+ts.ring, &dv)
	if dv.Message != "Lunch" || len(dv.Queue) != 0 {
		t.Errorf("blank mode %+v", dv)
	}
	if ans := org.command("display.mode", ts.ring, domain.DisplayMode{Ring: ts.ring, Mode: "disco"}); ans.Accepted {
		t.Errorf("unknown mode accepted")
	}
	if ans := org.command("display.mode", ts.ring, domain.DisplayMode{Ring: ts.ring, Mode: domain.DisplayStandings}); !ans.Accepted {
		t.Fatalf("standings %+v", ans)
	}
	disp.waitView(ViewDisplay+":"+ts.ring, func(d json.RawMessage) bool { return strings.Contains(string(d), `"mode":"standings"`) })
	dv = domain.DisplayView{}
	disp.view(ViewDisplay+":"+ts.ring, &dv)
	if dv.Message != "" || len(dv.Standings) != 1 || dv.Standings[0].Competitor.Name != "Competitor 0" {
		t.Errorf("standings mode %+v", dv)
	}
}

// The head judge changes no entry, its declaration included: corrections are
// the organizer's (13.7).
func TestHeadJudgeCannotChangeEntries(t *testing.T) {
	ts := newTestServer(t)
	hj := dial(t, ts)
	hj.hello("Head laptop")
	hj.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Head judge"].ID})
	next := domain.RingNext{}
	next.Ring = ts.ring
	hj.command("ring.next", ts.ring, next)
	withdrawn := domain.StatusWithdrawn
	if ans := hj.command("entry.update", ts.entries[0], domain.EntryUpdate{ID: ts.entries[0], Status: &withdrawn}); ans.Accepted || ans.Code != "not-entitled" {
		t.Errorf("head judge withdrew an entry: %+v", ans)
	}
	decl := []string{"312A"}
	for _, entry := range ts.entries[:2] {
		if ans := hj.command("entry.update", entry, domain.EntryUpdate{ID: entry, Declared: &decl}); ans.Accepted || ans.Code != "not-entitled" {
			t.Errorf("head judge changed a declaration: %+v", ans)
		}
	}
}

var _ = store.ActorSeat

// The head judge's ring view carries the ring's pending auto-advance, and
// only while that advance will move the ring (5.12): not for a judge, not
// while the routine is unpublished, and not in the view of the head judge's
// own move away, which is built before the ring runtime drops the advance.
func TestRingViewCarriesThePendingAdvance(t *testing.T) {
	ts := newTestServer(t)
	hj := dial(t, ts)
	hj.hello("Head laptop")
	hj.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Head judge"].ID})
	j1 := dial(t, ts)
	j1.hello("Tablet 1")
	j1.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 1"].ID})
	next := domain.RingNext{}
	next.Ring = ts.ring
	hj.command("ring.next", ts.ring, next)
	hj.subscribe(ViewRing)
	j1.subscribe(ViewRing)

	// The ring runtime, as the gateway sees it: an advance armed from the first entry.
	due := domain.Instant{Run: "run", Mono: 48 * time.Second, Wall: time.Date(2026, 12, 9, 10, 0, 8, 0, time.UTC)}
	ts.g.Advance = func(ring string) (string, domain.Instant, bool) {
		return ts.entries[0], due, ring == ts.ring
	}
	has := func(d json.RawMessage) bool { return strings.Contains(string(d), `"advance":{`) }

	// Unpublished, the armed advance would be refused: the view does not show it.
	j1.command("score.submit", ts.entries[0], domain.ScoreSubmit{Entry: ts.entries[0], Value: "8.5"})
	hj.waitView(ViewRing, func(d json.RawMessage) bool { return strings.Contains(string(d), `"value":"8.5"`) })
	var hv domain.RingView
	hj.view(ViewRing, &hv)
	if hv.Advance != nil {
		t.Errorf("an advance is shown for an unpublished routine: %+v", hv.Advance)
	}

	ans := hj.command("publish", ts.entries[0], domain.Publish{Entry: ts.entries[0]})
	conf := ans.Details.(map[string]any)
	if ans := hj.command("publish", ts.entries[0], domain.Publish{Entry: ts.entries[0], Result: conf["result"].(string), Confirm: domain.Confirmed}); !ans.Accepted {
		t.Fatalf("publish %+v", ans)
	}
	hj.waitView(ViewRing, has)
	hj.view(ViewRing, &hv)
	if hv.Advance == nil || hv.Advance.At.Run != "run" || hv.Advance.At.Mono != due.Mono || !hv.Advance.At.Wall.Equal(due.Wall) {
		t.Errorf("advance %+v", hv.Advance)
	}
	// A refresh of the ring, as the runtime asks for when it arms an advance,
	// reaches the judge's view too; that one stays without it.
	ts.g.RefreshRing(ts.ring)
	j1.waitView(ViewRing, func(d json.RawMessage) bool { return strings.Contains(string(d), `"last_published"`) })
	var jv domain.RingView
	j1.view(ViewRing, &jv)
	if jv.Advance != nil {
		t.Errorf("a judge is shown the advance: %+v", jv.Advance)
	}

	// The head judge moves on first: the view of that move has no advance,
	// though the runtime still reports the one armed from the entry just left.
	move := domain.RingNext{}
	move.Ring, move.Expect = ts.ring, ts.entries[0]
	if ans := hj.command("ring.next", ts.ring, move); !ans.Accepted {
		t.Fatalf("next %+v", ans)
	}
	hj.waitView(ViewRing, func(d json.RawMessage) bool {
		return !has(d) && strings.Contains(string(d), `"entry":"`+ts.entries[1]+`"`)
	})
}
