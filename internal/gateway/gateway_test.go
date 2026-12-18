package gateway

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"tpz/internal/command"
	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/store"
)

func TestDeviceIdentityIsIssuedKeptAndChecked(t *testing.T) {
	ts := newTestServer(t)
	a := dial(t, ts)
	w := a.hello("Tablet A")
	if w.Device == nil || w.Device.ID == "" || w.Device.Secret == "" || w.Actor.Kind != store.ActorDevice || w.Server == nil || w.Run == "" {
		t.Fatalf("welcome %+v", w)
	}
	id := w.Device.ID
	// Reconnecting with the identity: same device, no new secret (4.6, 4.8).
	a.close()
	b := dial(t, ts)
	b.identity = a.identity
	w2 := b.hello("")
	if w2.Device == nil || w2.Device.ID != id || w2.Device.Secret != "" {
		t.Errorf("reconnect welcome %+v", w2)
	}
	// A wrong secret is never taken for the device it names: the connection
	// is a new device with a fresh identity, and the named device keeps its
	// own secret.
	c := dial(t, ts)
	c.send(Inbound{Type: MsgHello, Device: &Identity{ID: id, Secret: "forged"}})
	if w := c.expect(MsgWelcome); w.Device == nil || w.Device.ID == "" || w.Device.ID == id || w.Device.Secret == "" || w.Actor.Kind != store.ActorDevice || w.Actor.ID != w.Device.ID {
		t.Errorf("forged identity: %+v", w)
	}
	// Nothing before hello.
	e := dial(t, ts)
	e.send(Inbound{Type: MsgSubscribe, Views: []string{ViewJoin}})
	if m := e.expect(MsgError); !strings.Contains(m.Message, "say hello first") {
		t.Errorf("%+v", m)
	}
	// The secret's hash is aside, and the registration is logged without it.
	ts.Store.Read(ctx, func(tx *sql.Tx) error {
		ok, _ := domain.CheckDeviceSecret(tx, id, a.identity.Secret)
		if !ok {
			t.Error("secret not stored")
		}
		return nil
	})
	entries, _ := ts.Store.Entries(ctx, 0, 0)
	for _, en := range entries {
		if strings.Contains(string(en.Payload), a.identity.Secret) {
			t.Error("secret in the log")
		}
	}
}

// A tablet seated at one competition and brought to another served on the
// same address presents an identity the new competition never issued. It is
// not locked out: it becomes a new device there, with no seat, and takes one
// as any new device does (4.6, 4.7).
func TestDeviceFromAnotherCompetitionJoinsAsNew(t *testing.T) {
	first, second := newTestServer(t), newTestServer(t)
	a := dial(t, first)
	old := a.hello("Tablet A").Device.ID
	if ans := a.command("seat.claim", "", domain.SeatClaim{Seat: first.seats["Judge 1"].ID}); !ans.Accepted {
		t.Fatalf("claim at the first competition %+v", ans)
	}
	a.close()

	b := dial(t, second)
	b.identity = a.identity
	w := b.hello("Tablet A")
	if w.Device == nil || w.Device.Secret == "" || w.Device.ID == "" || w.Seat != "" || w.Actor.Kind != store.ActorDevice {
		t.Fatalf("welcome at the second competition %+v", w)
	}
	if b.identity.Secret == a.identity.Secret {
		t.Error("the stale secret was kept")
	}
	if ans := b.command("seat.claim", "", domain.SeatClaim{Seat: second.seats["Judge 2"].ID}); !ans.Accepted {
		t.Fatalf("claim at the second competition %+v", ans)
	}
	// The new identity is the device's from then on.
	b.close()
	c := dial(t, second)
	c.identity = b.identity
	if w2 := c.hello(""); w2.Device.ID != w.Device.ID || w2.Device.Secret != "" || w2.Seat != second.seats["Judge 2"].ID {
		t.Errorf("reconnect at the second competition %+v", w2)
	}

	// Nor does naming a seated device with a wrong secret give its seat away.
	d := dial(t, first)
	d.send(Inbound{Type: MsgHello, Device: &Identity{ID: old, Secret: "forged"}})
	if w3 := d.expect(MsgWelcome); w3.Device == nil || w3.Device.ID == old || w3.Seat != "" || w3.Actor.Kind != store.ActorDevice {
		t.Errorf("forged identity of a seated device %+v", w3)
	}
	first.Store.Read(ctx, func(tx *sql.Tx) error {
		if seat, _ := domain.SeatOfDevice(tx, old); seat == nil || seat.ID != first.seats["Judge 1"].ID {
			t.Errorf("the seated device lost its seat: %+v", seat)
		}
		return nil
	})
}

func TestJoinClaimAndRingViewsByEntitlement(t *testing.T) {
	ts := newTestServer(t)
	// Head judge, two judges and a timekeeper take seats through the join view.
	hj := dial(t, ts)
	hj.hello("Head laptop")
	hj.subscribe(ViewJoin)
	var join domain.JoinInfo
	hj.view(ViewJoin, &join)
	if len(join.Rings) != 1 || len(join.Rings[0].Seats) != 7 {
		t.Fatalf("join info %+v", join)
	}
	if ans := hj.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Head judge"].ID}); !ans.Accepted {
		t.Fatalf("claim %+v", ans)
	}
	j1 := dial(t, ts)
	j1.hello("Tablet 1")
	if ans := j1.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 1"].ID}); !ans.Accepted {
		t.Fatalf("claim %+v", ans)
	}
	j2 := dial(t, ts)
	j2.hello("Tablet 2")
	j2.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 2"].ID})
	// Each subscribes to its ring; the head judge moves to the first entry.
	hj.subscribe(ViewRing)
	j1.subscribe(ViewRing)
	j2.subscribe(ViewRing)
	var rv domain.RingView
	j1.view(ViewRing, &rv)
	if rv.Seat == nil || rv.Seat.Label() != "Judge 1" || len(rv.Current) != 0 || rv.Position != "" {
		t.Errorf("judge 1 ring view before start %+v", rv)
	}
	next := domain.RingNext{}
	next.Ring = ts.ring
	if ans := hj.command("ring.next", ts.ring, next); !ans.Accepted {
		t.Fatalf("next %+v", ans)
	}
	// Every subscriber gets the update with the next revision.
	for _, c := range []*client{hj, j1, j2} {
		c.waitView(ViewRing, func(d json.RawMessage) bool { return strings.Contains(string(d), `"current":[{`) })
	}
	j1.view(ViewRing, &rv)
	if rv.Position != "score1" || rv.Input != "score" || rv.Current[0].Competitor.Name != "Competitor 0" {
		t.Errorf("judge 1 view %+v", rv)
	}
	// Judge 1 scores; judge 2 sees nothing of it, the head judge sees it
	// with the result (independent judging, 10.6).
	if ans := j1.command("score.submit", ts.entries[0], domain.ScoreSubmit{Entry: ts.entries[0], Value: "8.5"}); !ans.Accepted {
		t.Fatalf("score %+v", ans)
	}
	hj.waitView(ViewRing, func(d json.RawMessage) bool { return strings.Contains(string(d), `"value":"8.5"`) })
	j1.waitView(ViewRing, func(d json.RawMessage) bool { return strings.Contains(string(d), `"value":"8.5"`) })
	var hv domain.RingView
	hj.view(ViewRing, &hv)
	// One score is already a result (10.5): the routine is scored as it stands.
	if len(hv.Current[0].Inputs.Scores) != 1 || hv.Current[0].Result != "8.50" || len(hv.Current[0].Problems) != 4 || len(hv.Seats) != 7 {
		t.Errorf("head judge view %+v", hv.Current[0])
	}
	seats := map[string]domain.ViewSeat{}
	for _, s := range hv.Seats {
		seats[s.Label()] = s
	}
	if !seats["Judge 1"].Connected || !seats["Judge 1"].Submitted || seats["Judge 3"].Connected || seats["Judge 2"].Submitted {
		t.Errorf("seat states %+v", hv.Seats)
	}
	j2.view(ViewRing, &rv)
	if rv.Current[0].Inputs != nil && len(rv.Current[0].Inputs.Scores) != 0 {
		t.Errorf("judge 2 sees another judge's score: %+v", rv.Current[0].Inputs)
	}
	if rv.Current[0].Result != "" || rv.Current[0].Explanation != nil || rv.Seats != nil {
		t.Errorf("judge 2 sees head judge data: %+v", rv.Current[0])
	}
	// Judge 2 may not score for the entry as another position, nor navigate.
	if ans := j2.command("ring.next", ts.ring, next); ans.Accepted || ans.Code != "not-entitled" {
		t.Errorf("judge navigated: %+v", ans)
	}
	// A device without a seat cannot see the ring; a judge cannot see another ring.
	spare := dial(t, ts)
	spare.hello("Spare")
	spare.send(Inbound{Type: MsgSubscribe, Views: []string{ViewRing}})
	if m := spare.expect(MsgError); !strings.Contains(m.Message, "holds no seat") {
		t.Errorf("%+v", m)
	}
	j1.send(Inbound{Type: MsgSubscribe, Views: []string{ViewRing + ":other-ring"}})
	if m := j1.expect(MsgError); !strings.Contains(m.Message, "own ring") {
		t.Errorf("%+v", m)
	}
	// Revisions on each connection are consecutive; a snapshot request gives
	// the view in full with the next revision (16.2).
	if j1.gaps != 0 {
		t.Errorf("%d gaps", j1.gaps)
	}
	before := j1.revs[ViewRing]
	j1.send(Inbound{Type: MsgSnapshot, View: ViewRing})
	m := j1.expect(MsgView)
	if !m.Snapshot || m.Revision != before+1 {
		t.Errorf("snapshot %+v", m)
	}
}

func TestSeatChangeFollowsTheDeviceWithoutRejoining(t *testing.T) {
	ts := newTestServer(t)
	token := ts.organizerToken()
	org := dial(t, ts)
	if w := org.helloSession(token); w.Actor.Kind != store.ActorUser {
		t.Fatalf("organizer welcome %+v", w)
	}
	bad := dial(t, ts)
	bad.send(Inbound{Type: MsgHello, Session: "forged"})
	bad.expect(MsgError)

	dev := dial(t, ts)
	w := dev.hello("Tablet")
	dev.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 3"].ID})
	dev.subscribe(ViewRing)
	// The organizer moves the device to Judge 1 (4.5): its next view and its
	// next command are as Judge 1, with no action on the device (20.10).
	if ans := org.command("seat.assign", "", domain.SeatAssign{Seat: ts.seats["Judge 1"].ID, Device: w.Device.ID}); !ans.Accepted {
		t.Fatalf("assign %+v", ans)
	}
	dev.waitView(ViewRing, func(d json.RawMessage) bool { return strings.Contains(string(d), `"number":1`) })
	hj := dial(t, ts)
	hj.hello("Head")
	hj.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Head judge"].ID})
	next := domain.RingNext{}
	next.Ring = ts.ring
	hj.command("ring.next", ts.ring, next)
	dev.waitView(ViewRing, func(d json.RawMessage) bool { return strings.Contains(string(d), `"position":"score1"`) })
	if ans := dev.command("score.submit", ts.entries[0], domain.ScoreSubmit{Entry: ts.entries[0], Value: "9.0"}); !ans.Accepted {
		t.Fatalf("score as judge 1 %+v", ans)
	}
	var hv domain.RingView
	hj.subscribe(ViewRing)
	hj.view(ViewRing, &hv)
	if len(hv.Current[0].Inputs.Scores) != 1 || hv.Current[0].Inputs.Scores[0].Position != "1" {
		t.Errorf("score landed on %+v", hv.Current[0].Inputs.Scores)
	}
	// The organizer's operations view shows the ring, the seats' connection
	// state and the monitor's health.
	org.subscribe(ViewOps)
	var ops opsPayload
	org.view(ViewOps, &ops)
	if len(ops.Rings) != 1 || ops.Rings[0].Event == nil || len(ops.Health) == 0 || ops.Paused {
		t.Errorf("ops view %+v", ops)
	}
	// A judge may not have the ops view.
	dev.send(Inbound{Type: MsgSubscribe, Views: []string{ViewOps}})
	dev.expect(MsgError)
	// Sign-out ends the session: a new hello with the token is refused.
	req, _ := http.NewRequest("POST", ts.http.URL+"/api/logout", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("logout %v %v", resp, err)
	}
	again := dial(t, ts)
	again.send(Inbound{Type: MsgHello, Session: token})
	again.expect(MsgError)
}

func TestHeartbeatClockAndNotices(t *testing.T) {
	ts := newTestServer(t)
	dev := dial(t, ts)
	w := dev.hello("Tablet")
	// Before any heartbeat there is no estimate, so no instant (6.6).
	if _, _, ok := dev.est.Now(dev.mono()); ok {
		t.Fatal("estimate before synchronising")
	}
	for i := 0; i < 3; i++ {
		dev.heartbeat(health.Figures{AppVersion: "test", Visible: true})
	}
	inst := dev.now()
	if inst.Run != w.Run || inst.Uncertainty < 0 || inst.Uncertainty > time.Second {
		t.Errorf("instant %+v", inst)
	}
	// The estimate places the server's stamp at the midpoint of the round
	// trip, so it may run ahead of the server's clock by as much as the
	// uncertainty it states (half the round trip), and no further.
	serverNow := ts.Store.Now()
	if d := serverNow.Mono - inst.Mono; d < -inst.Uncertainty || d > time.Second {
		t.Errorf("estimate is %v off the server's clock", d)
	}
	// The monitor saw the heartbeats and rates the device.
	st := ts.statusWhen(w.Device.ID, func(st health.Status) bool { return st.Last != nil })
	if st.Rating != health.Good || !st.Connected || st.Last == nil {
		t.Errorf("status %+v", st)
	}
	// The organizer sends notices; a device away receives them on return.
	token := ts.organizerToken()
	org := dial(t, ts)
	org.helloSession(token)
	org.send(Inbound{Type: MsgNotice, To: w.Device.ID, Kind: "message", Text: "Please come to the table"})
	if n := dev.expect(MsgNoticeS); n.Notice.Kind != "message" || n.Notice.Text != "Please come to the table" {
		t.Errorf("notice %+v", n)
	}
	dev.close()
	eventually(t, "the device's connection gone", func() bool { return len(ts.g.connectionsOf(w.Device.ID)) == 0 })
	org.send(Inbound{Type: MsgNotice, To: w.Device.ID, Kind: "identify"})
	org.send(Inbound{Type: MsgNotice, To: w.Device.ID, Kind: "bogus"})
	org.expect(MsgError)
	back := dial(t, ts)
	back.identity = dev.identity
	back.hello("")
	if n := back.expect(MsgNoticeS); n.Notice.Kind != "identify" {
		t.Errorf("queued notice %+v", n)
	}
	// Ready request and answer.
	back.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 1"].ID})
	if err := ts.g.ReadyRequest(ctx, ts.ring); err != nil {
		t.Fatal(err)
	}
	if n := back.expect(MsgNoticeS); n.Notice.Kind != "ready" {
		t.Errorf("ready notice %+v", n)
	}
	back.send(Inbound{Type: MsgNotice, Kind: "ready"})
	eventually(t, "the ready answer recorded", func() bool { return ts.mon.Status(w.Device.ID).ReadyAt != nil })
	// A device may not send notices.
	back.send(Inbound{Type: MsgNotice, To: "x", Kind: "message", Text: "hi"})
	back.expect(MsgError)
	// Disconnection is presence, and the abandonment rule reads it.
	back.close()
	eventually(t, "the device known to be offline", func() bool {
		off, known := ts.g.offline(w.Device.ID)
		return known && off > 0
	})
}

func TestFaultsStayWithTheirConnection(t *testing.T) {
	ts := newTestServer(t)
	good := dial(t, ts)
	good.hello("Good")
	good.subscribe(ViewJoin)
	bad := dial(t, ts)
	bad.hello("Bad")
	bad.sendRaw(`{"type": "command", "id": 5}`) // wrong types
	bad.expect(MsgError)
	bad.sendRaw(`not json at all`)
	bad.expect(MsgError)
	bad.sendRaw(`{"type": "command", "id": "x", "kind": "ring.create", "payload": {"name": 1}, "extra": true}`)
	bad.expect(MsgError)
	bad.send(Inbound{Type: "teleport"})
	bad.expect(MsgError)
	// Commands with a bad shape get a rejected answer, not an error: not
	// entitled for a device, malformed for the organizer whose payload does
	// not fit.
	ans := bad.command("ring.create", "", map[string]any{"name": 1})
	if ans.Accepted || ans.Code != command.CodeNotEntitled {
		t.Errorf("device management command %+v", ans)
	}
	org := dial(t, ts)
	org.helloSession(ts.organizerToken())
	if ans := org.command("ring.create", "", map[string]any{"name": 1}); ans.Accepted || ans.Code != command.CodeMalformed {
		t.Errorf("malformed command %+v", ans)
	}
	// The good connection is unaffected and the server still serves.
	good.send(Inbound{Type: MsgSnapshot, View: ViewJoin})
	good.expect(MsgView)
	if ts.g.Connections() != 3 {
		t.Errorf("%d connections", ts.g.Connections())
	}
	// Idempotent answers over the wire (16.6).
	hj := dial(t, ts)
	hj.hello("Head")
	first := hj.commandID("claim-1", "seat.claim", "", domain.SeatClaim{Seat: ts.seats["Head judge"].ID})
	again := hj.commandID("claim-1", "seat.claim", "", domain.SeatClaim{Seat: ts.seats["Head judge"].ID})
	if !first.Accepted || again.ID != first.ID || again.Accepted != first.Accepted || again.Seq != first.Seq {
		t.Errorf("retry answered differently: %+v %+v", first, again)
	}
}

func TestSeatCodeAndJoinEndpoints(t *testing.T) {
	ts := newTestServer(t)
	path := "/api/seat-code/" + ts.seats["Judge 2"].ID
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	if code, b := org.do("GET", path+"?format=text", ""); code != 200 || !strings.Contains(string(b), "/join?ring="+ts.ring+"&seat="+ts.seats["Judge 2"].ID) {
		t.Errorf("seat code %d %q", code, b)
	}
	if code, b := org.do("GET", path, ""); code != 200 || http.DetectContentType(b) != "image/png" {
		t.Errorf("png %d %s", code, http.DetectContentType(b))
	}
	// A seat code carries the join code, which is therefore the signed-in
	// organizer's to see and nobody else's (4.14).
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingJoinCode: "4821"}})
	if code, b := org.do("GET", path+"?format=text", ""); code != 200 || !strings.Contains(string(b), "code=4821") {
		t.Errorf("seat code with a join code %d %q", code, b)
	}
	anyone := &httpClient{t: t, base: ts.http.URL}
	for _, p := range []string{path, path + "?format=text", "/api/join"} {
		if code, b := anyone.do("GET", p, ""); strings.Contains(string(b), "4821") || (p != "/api/join" && code != 401) {
			t.Errorf("%s without a session: %d %q", p, code, b)
		}
	}
	resp, _ := http.Get(ts.http.URL + "/api/join")
	var info domain.JoinInfo
	json.NewDecoder(resp.Body).Decode(&info)
	resp.Body.Close()
	if info.Competition != "Lakeside Open" || len(info.Rings) != 1 {
		t.Errorf("join %+v", info)
	}
	resp, _ = http.Get(ts.http.URL + "/api/time")
	var st ServerTime
	json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	if st.Run == "" {
		t.Errorf("time %+v", st)
	}
}
