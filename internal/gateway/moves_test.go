package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"tpz/internal/domain"
)

// movingVenue is two rings with an event on the floor in each, and a second
// event in the first ring for it to go on to. cross takes ring 1 to it, which
// carries out the moves that wait for ring 1 (4.5).
func movingVenue(t *testing.T) (v *venue, one, two *vring, org *client, cross func()) {
	t.Helper()
	v = newVenue(t, 2, 5)
	one, two = v.rings[0], v.rings[1]
	second := v.event(one, "us1b", "USWU second", uswuRef, "", false, 1, nil)
	v.event(two, "us2", "USWU ring 2", uswuRef, "", false, 1, nil)
	v.connect(one)
	v.connect(two)
	v.next(one)
	v.next(two)
	org = dial(t, v.ts)
	org.helloSession(v.ts.organizerToken())
	cross = func() {
		t.Helper()
		g := domain.RingGoto{Entry: one.entries[second][0]}
		g.Ring, g.Expect, g.Confirm = one.id, one.entries[one.events[0]][0], domain.Confirmed
		if ans := one.hj.command("ring.goto", one.id, g); !ans.Accepted {
			t.Fatalf("to the next event: %+v", ans)
		}
	}
	return v, one, two, org, cross
}

func (c *client) moveAtNextEvent(device *client, seat domain.Seat) {
	c.t.Helper()
	if ans := c.command("seat.assign", "", domain.SeatAssign{Seat: seat.ID, Device: device.identity.ID, When: "next-event"}); !ans.Accepted {
		c.t.Fatalf("move at the next event: %+v", ans)
	}
}

// me is a device's own status, once the client has it.
func (c *client) me() MeView {
	c.t.Helper()
	var me MeView
	c.view(ViewMe, &me)
	return me
}

// replacedNotices counts the replaced notices that have come to a client. The
// status view is sent on the same connection after a notice, so a caller that
// has waited for the view of a change has its notice too.
func (c *client) replacedNotices() (n int) {
	for {
		select {
		case m, ok := <-c.in:
			if !ok {
				return n
			}
			if m.Type == MsgNoticeS && m.Notice.Kind == "replaced" {
				n++
			}
		default:
			return n
		}
	}
}

// TestMoveToAnotherRingAtTheNextEvent (4.5, 4.9, 4.10): when the ring of a
// device that waits to move changes event, the device has its new seat's views
// at once and judges from it, the new ring's head judge sees the seat change
// hands, and the device that held the seat is told it was replaced.
func TestMoveToAnotherRingAtTheNextEvent(t *testing.T) {
	_, one, two, org, cross := movingVenue(t)
	moved, held := one.judges[0], two.judges[1]
	moved.subscribe(ViewMe)
	held.subscribe(ViewMe)
	org.moveAtNextEvent(moved, two.seats["Judge 2"])
	if me := moved.me(); me.Seat == nil || me.Seat.ID != one.seats["Judge 1"].ID {
		t.Fatalf("the device left its seat before the event changed: %+v", me.Seat)
	}
	if me := held.me(); me.Seat == nil || me.Replaced {
		t.Fatalf("the holder of the seat lost it before the event changed: %+v", me)
	}

	cross()
	if me := moved.me(); me.Seat == nil || me.Seat.ID != two.seats["Judge 2"].ID || me.RingName != "Ring 2" {
		t.Errorf("the moved device's status: %+v, seat %+v", me, me.Seat)
	}
	if rv := ringViewOf(moved); rv.Ring.ID != two.id || rv.Seat == nil || rv.Seat.ID != two.seats["Judge 2"].ID {
		t.Errorf("the moved device is shown ring %s, seat %+v", rv.Ring.Name, rv.Seat)
	}
	if me := held.me(); me.Seat != nil || !me.Replaced {
		t.Errorf("the replaced device's status: %+v", me)
	}
	if n := held.replacedNotices(); n != 1 {
		t.Errorf("the replaced device had %d notices of it", n)
	}
	if n := moved.replacedNotices(); n != 0 {
		t.Errorf("the moved device had %d notices that it was replaced", n)
	}
	// The head judges of both rings see who sits where.
	holder := func(hj *client, label string) string {
		for _, s := range ringViewOf(hj).Seats {
			if s.Label() == label {
				return s.Device
			}
		}
		return "no such seat"
	}
	if got := holder(two.hj, "Judge 2"); got != moved.identity.ID {
		t.Errorf("ring 2's head judge sees Judge 2 held by %q", got)
	}
	if got := holder(one.hj, "Judge 1"); got != "" {
		t.Errorf("ring 1's head judge sees Judge 1 held by %q", got)
	}
	// The device judges the routine its screen shows.
	rv := ringViewOf(moved)
	if len(rv.Current) == 0 {
		t.Fatal("the moved device is shown no routine")
	}
	entry := rv.Current[0].Entry
	if ans := moved.command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "8.5"}); !ans.Accepted {
		t.Errorf("a score from the new seat: %+v", ans)
	}
}

// TestHeadJudgeReplacedAtTheNextEvent (4.9): a head judge handover carried out
// when the event changes raises the organizer's alert then, not when it was
// asked for.
func TestHeadJudgeReplacedAtTheNextEvent(t *testing.T) {
	_, one, two, org, cross := movingVenue(t)
	moved := one.judges[0]
	alerts := func() (found []string) {
		for _, a := range one.hj.g.monitor.Alerts() {
			if a.Kind == "handover" {
				found = append(found, a.Message)
			}
		}
		return found
	}
	org.moveAtNextEvent(moved, two.seats["Head judge"])
	if got := alerts(); len(got) != 0 {
		t.Fatalf("alerts before the event changed: %v", got)
	}
	cross()
	got := alerts()
	if len(got) != 1 || !strings.Contains(got[0], "Ring 2") || !strings.Contains(got[0], moved.identity.ID) || !strings.Contains(got[0], two.hj.identity.ID) {
		t.Errorf("alerts after the event changed: %v", got)
	}
}

// TestSeatsExchangedAtTheNextEvent (4.5, 4.9): two devices that wait to take
// each other's seats both have a seat afterwards, so neither was replaced.
func TestSeatsExchangedAtTheNextEvent(t *testing.T) {
	_, one, two, org, cross := movingVenue(t)
	a, b := one.judges[0], one.judges[1]
	other := two.judges[2]
	for _, c := range []*client{a, b, other} {
		c.subscribe(ViewMe)
	}
	org.moveAtNextEvent(a, one.seats["Judge 2"])
	org.moveAtNextEvent(b, one.seats["Judge 1"])
	cross()
	for _, c := range []struct {
		device *client
		seat   string
	}{{a, one.seats["Judge 2"].ID}, {b, one.seats["Judge 1"].ID}, {other, two.seats["Judge 3"].ID}} {
		if me := c.device.me(); me.Seat == nil || me.Seat.ID != c.seat || me.Replaced {
			b, _ := json.Marshal(me)
			t.Errorf("status after the exchange: %s, want seat %s", b, c.seat)
		}
		if n := c.device.replacedNotices(); n != 0 {
			t.Errorf("a device with a seat had %d notices that it was replaced", n)
		}
	}
}

// TestTwoDevicesMovedToOneSeat (4.9, 4.10, 4.11): of two devices that wait for
// one seat, the one asked for last has it, and the other is told that it was
// replaced, as is the device that held the seat before.
func TestTwoDevicesMovedToOneSeat(t *testing.T) {
	_, one, two, org, cross := movingVenue(t)
	first, last, held := one.judges[0], one.judges[1], two.judges[2]
	for _, c := range []*client{first, last, held} {
		c.subscribe(ViewMe)
	}
	org.moveAtNextEvent(first, two.seats["Judge 3"])
	org.moveAtNextEvent(last, two.seats["Judge 3"])
	cross()
	if me := last.me(); me.Seat == nil || me.Seat.ID != two.seats["Judge 3"].ID || me.Replaced {
		t.Errorf("the device asked for last: %+v, seat %+v", me, me.Seat)
	}
	if n := last.replacedNotices(); n != 0 {
		t.Errorf("the device asked for last had %d notices that it was replaced", n)
	}
	for name, c := range map[string]*client{"asked for first": first, "that held the seat": held} {
		if me := c.me(); me.Seat != nil || !me.Replaced {
			t.Errorf("the device %s: %+v, seat %+v", name, me, me.Seat)
		}
		if n := c.replacedNotices(); n != 1 {
			t.Errorf("the device %s had %d notices that it was replaced", name, n)
		}
	}
}

// TestAuditTrailOfAMoveAtTheNextEvent (18.1, 18.2): the command that carries a
// waiting move out is in the trail of the seat the device came to and of that
// seat's ring, and in no other seat's of either ring.
func TestAuditTrailOfAMoveAtTheNextEvent(t *testing.T) {
	v, one, two, org, cross := movingVenue(t)
	org.moveAtNextEvent(one.judges[0], two.seats["Judge 2"])
	cross()
	c := &httpClient{t: t, base: v.ts.http.URL, token: v.ts.organizerToken()}
	for _, asked := range []struct {
		filter string
		want   int
	}{
		{"seat=" + two.seats["Judge 2"].ID, 1},
		{"ring=" + two.id, 1},
		{"seat=" + two.seats["Judge 3"].ID, 0},
		{"seat=" + one.seats["Judge 1"].ID, 0}, // the seat it left, as for a move made at once
	} {
		var trail struct{ Entries []AuditEntry }
		c.getJSON("/api/audit?"+asked.filter, &trail)
		n := 0
		for _, e := range trail.Entries {
			if e.Kind == "ring.goto" {
				n++
			}
		}
		if n != asked.want {
			t.Errorf("%s: the trail has the change of event %d times, want %d", asked.filter, n, asked.want)
		}
	}
}

// TestSeatClaimedFromAnotherRing (4.7, 4.11): a device that holds a seat and
// claims one in another ring, by scanning its code, leaves the first, and the
// head judge of the ring it left sees that seat free at once.
func TestSeatClaimedFromAnotherRing(t *testing.T) {
	_, one, two, _, _ := movingVenue(t)
	moved := one.judges[0]
	claim := domain.SeatClaim{Seat: two.seats["Judge 2"].ID, Confirm: domain.Confirmed}
	if ans := moved.command("seat.claim", claim.Seat, claim); !ans.Accepted {
		t.Fatalf("claim: %+v", ans)
	}
	for _, hj := range []*client{one.hj, two.hj} {
		for _, s := range ringViewOf(hj).Seats {
			if holds := s.Device == moved.identity.ID; holds != (s.ID == claim.Seat) {
				t.Errorf("the head judge of ring %s sees %s held by %q", s.RingID, s.Label(), s.Device)
			}
		}
	}
}
