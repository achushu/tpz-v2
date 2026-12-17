package domain

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"tpz/internal/store"
)

// register issues a device identity as the gateway would and returns the
// device's id and its actor.
func (f *fixture) register(label string) (string, store.Actor) {
	f.t.Helper()
	reg := &DeviceRegister{Label: label}
	if err := f.as(store.Actor{Kind: store.ActorDevice}, "", reg); err != nil {
		f.t.Fatal(err)
	}
	return reg.ID, store.Actor{Kind: store.ActorDevice, ID: reg.ID}
}

func TestDeviceIdentityAndJoinFlow(t *testing.T) {
	f, seats, _, _ := seated(t, 4)
	devA, actA := f.register("Tablet A")
	devB, actB := f.register("Tablet B")
	if devA == devB || !strings.HasPrefix(devA, "id") {
		t.Fatalf("ids %q %q", devA, devB)
	}
	// The secret is kept aside as a hash only.
	secret, _ := NewDeviceSecret()
	if err := f.s.Aside(ctx, func(tx *sql.Tx) error { return StoreDeviceSecret(tx, devA, secret) }); err != nil {
		t.Fatal(err)
	}
	f.read(func(tx *sql.Tx) error {
		ok, _ := CheckDeviceSecret(tx, devA, secret)
		bad, _ := CheckDeviceSecret(tx, devA, "wrong")
		none, _ := CheckDeviceSecret(tx, devB, secret)
		if !ok || bad || none {
			t.Errorf("secret check %v %v %v", ok, bad, none)
		}
		var h string
		tx.QueryRow("SELECT hash FROM device_secrets WHERE device_id=?", devA).Scan(&h)
		if h == secret || len(h) != 64 {
			t.Errorf("stored %q", h)
		}
		info, _ := GetJoinInfo(tx, f.m.Rulesets())
		if info.JoinCodeRequired || len(info.Rings) != 2 || len(info.Rings[0].Seats) != 6 || info.Rings[0].Seats[0].Label != "Head judge" {
			t.Errorf("join info %+v", info)
		}
		return nil
	})
	j1, head := seats["Judge 1"], seats["Head judge"]
	// Claiming: an unregistered device cannot; a registered one takes a free
	// seat and leaves standby.
	if err := f.as(store.Actor{Kind: store.ActorDevice, ID: "ghost"}, "ghost", &SeatClaim{Seat: j1.ID}); err == nil {
		t.Error("unregistered device claimed a seat")
	}
	if err := f.as(actA, devA, &DeviceStandby{Ring: f.ring}); err != nil {
		t.Fatal(err)
	}
	if err := f.as(actA, devA, &SeatClaim{Seat: j1.ID}); err != nil {
		t.Fatal(err)
	}
	f.read(func(tx *sql.Tx) error {
		d, _ := GetDevice(tx, devA)
		s, _ := SeatOfDevice(tx, devA)
		if d.Standby || d.RingID != f.ring || s == nil || s.ID != j1.ID {
			t.Errorf("after claim %+v %+v", d, s)
		}
		info, _ := GetJoinInfo(tx, f.m.Rulesets())
		if !info.Rings[0].Seats[2].Held {
			t.Errorf("join info does not show the held seat %+v", info.Rings[0].Seats)
		}
		return nil
	})
	// A join code is text: a number, which would ask nothing of a device, is
	// refused. Once set it is required and never logged (4.14, 21.6).
	f.refuse(&CompetitionUpdate{Settings: Settings{SettingJoinCode: 4242.0}}, CodeInvalid, "must be text")
	f.do(&CompetitionUpdate{Settings: Settings{SettingJoinCode: "4242"}})
	err := f.as(actB, devB, &SeatClaim{Seat: seats["Judge 2"].ID})
	rejectedWith(t, err, "not-entitled", "join code is wrong or missing")
	err = f.as(actB, devB, &SeatClaim{Seat: seats["Judge 2"].ID, Code: "0000"})
	rejectedWith(t, err, "not-entitled", "join code")
	if err := f.as(actB, devB, &SeatClaim{Seat: seats["Judge 2"].ID, Code: "4242"}); err != nil {
		t.Fatal(err)
	}
	entries := mustList(f.s.Entries(ctx, 0, 0))
	for _, e := range entries {
		if e.Kind == "seat.claim" && strings.Contains(string(e.Payload), "4242") {
			t.Errorf("join code in the log: %s", e.Payload)
		}
	}
	// B takes A's seat with one confirmation (4.9); A is told by the record.
	err = f.as(actB, devB, &SeatClaim{Seat: j1.ID, Code: "4242"})
	rejectedWith(t, err, CodeConfirmation, "held by another device")
	if err := f.as(actB, devB, &SeatClaim{Seat: j1.ID, Code: "4242", Confirm: Confirmed}); err != nil {
		t.Fatal(err)
	}
	f.read(func(tx *sql.Tx) error {
		s, _ := SeatOfDevice(tx, devA)
		s2, _ := SeatOfDevice(tx, devB)
		if s != nil || s2 == nil || s2.ID != j1.ID {
			t.Errorf("after takeover A holds %+v, B holds %+v", s, s2)
		}
		if seat, _ := GetSeat(tx, seats["Judge 2"].ID); seat.Device != "" {
			t.Errorf("B still holds Judge 2")
		}
		return nil
	})
	// Relabel, language, standby for another ring by the organizer.
	f.do(&DeviceLabel{Device: devA, Label: "Spare tablet"})
	f.refuse(&DeviceLabel{Device: "nope", Label: "x"}, CodeNotFound, "no such device")
	if err := f.as(actA, devA, &DeviceLanguage{Language: "zh"}); err != nil {
		t.Fatal(err)
	}
	err = f.as(actA, devA, &DeviceLanguage{Language: "fr"})
	rejectedWith(t, err, CodeInvalid, "en and zh")
	f.do(&DeviceStandby{Device: devB, Ring: f.rings[1]})
	f.read(func(tx *sql.Tx) error {
		a, _ := GetDevice(tx, devA)
		b, _ := GetDevice(tx, devB)
		if a.Label != "Spare tablet" || a.Language != "zh" || !b.Standby || b.RingID != f.rings[1] {
			t.Errorf("devices %+v %+v", a, b)
		}
		if s, _ := SeatOfDevice(tx, devB); s != nil {
			t.Errorf("standby device still seated %+v", s)
		}
		sb, _ := StandbyDevices(tx, f.rings[1])
		if len(sb) != 1 || sb[0].ID != devB {
			t.Errorf("standby list %+v", sb)
		}
		return nil
	})
	// A device cannot put another device on standby.
	if err := f.as(actA, devA, &DeviceStandby{Device: devB, Ring: f.ring}); err == nil {
		t.Error("a device moved another device")
	}
	_ = head
	f.verify()
}

func TestHeadJudgeSeatGuard(t *testing.T) {
	f, seats, _, _ := seated(t, 4)
	head := seats["Head judge"]
	devH, actH := f.register("Head laptop")
	devX, actX := f.register("Backup laptop")
	if err := f.as(actH, devH, &SeatClaim{Seat: head.ID}); err != nil {
		t.Fatal(err)
	}
	saved := DeviceOffline
	defer func() { DeviceOffline = saved }()
	offline := map[string]time.Duration{}
	DeviceOffline = func(device string) (time.Duration, bool) {
		d, ok := offline[device]
		return d, ok
	}
	// While the holder is connected, a second device cannot take the seat,
	// even with confirmation; and the holder cannot stand by while seated.
	err := f.as(actX, devX, &SeatClaim{Seat: head.ID, Confirm: Confirmed})
	rejectedWith(t, err, CodeWrongState, "only the organizer can hand it over")
	err = f.as(store.Actor{Kind: store.ActorDevice, ID: devH}, devH, &DeviceStandby{Device: devH, Ring: f.ring})
	rejectedWith(t, err, CodeWrongState, "given up only by the organizer")
	// Disconnected for less than the threshold: still refused.
	offline[devH] = 30 * time.Second
	err = f.as(actX, devX, &SeatClaim{Seat: head.ID, Confirm: Confirmed})
	rejectedWith(t, err, CodeWrongState, "gone less than 2m0s")
	// Past the threshold: the ordinary one-confirmation takeover applies and the ground is recorded.
	offline[devH] = 3 * time.Minute
	err = f.as(actX, devX, &SeatClaim{Seat: head.ID})
	rejectedWith(t, err, CodeConfirmation, "has been gone 3m0s")
	if err := f.as(actX, devX, &SeatClaim{Seat: head.ID, Confirm: Confirmed}); err != nil {
		t.Fatal(err)
	}
	entries := mustList(f.s.Entries(ctx, 0, 0))
	last := entries[len(entries)-1]
	if !strings.Contains(string(last.Payload), `"ground":"abandoned: holder offline 3m0s"`) || !strings.Contains(string(last.Payload), fmt.Sprintf(`"replaced":%q`, devH)) {
		t.Errorf("handover record %s", last.Payload)
	}
	// A shorter threshold from the settings.
	f.do(&CompetitionUpdate{Settings: Settings{SettingHeadJudgeAbandonSeconds: 10.0}})
	offline[devX] = 15 * time.Second
	if err := f.as(actH, devH, &SeatClaim{Seat: head.ID, Confirm: Confirmed}); err != nil {
		t.Fatal(err)
	}
	// The organizer places a device at once, whatever the holder's state (19.7).
	delete(offline, devH)
	f.do(&SeatAssign{Seat: head.ID, Device: devX})
	f.read(func(tx *sql.Tx) error {
		s, _ := GetSeat(tx, head.ID)
		if s.Device != devX {
			t.Errorf("head judge seat held by %q", s.Device)
		}
		return nil
	})
	// The holder may leave the seat itself, as any seat may; the free seat
	// is then taken at once by whoever chooses it.
	headSeat := seatActor(head)
	if err := f.as(headSeat, devX, &SeatRelease{Seat: head.ID}); err != nil {
		t.Fatalf("head judge leaving the seat: %v", err)
	}
	if err := f.as(actH, devH, &SeatClaim{Seat: head.ID}); err != nil {
		t.Fatalf("taking the seat the head judge left: %v", err)
	}
	f.verify()
}

func TestReassignmentNowOrAtNextEvent(t *testing.T) {
	r := newRing(t)
	devA, actA := r.register("Tablet A")
	j1, j2 := r.seats["Judge 1"], r.seats["Judge 2"]
	if err := r.as(actA, devA, &SeatClaim{Seat: j1.ID}); err != nil {
		t.Fatal(err)
	}
	// Queue a move to Judge 2 at the next event change; the device stays put meanwhile.
	r.do(&SeatAssign{Seat: j2.ID, Device: devA, When: "next-event"})
	r.refuse(&SeatAssign{Seat: j2.ID, Device: devA, When: "later"}, CodeInvalid, "now or next-event")
	r.read(func(tx *sql.Tx) error {
		s, _ := SeatOfDevice(tx, devA)
		pm, _ := PendingMoves(tx, r.ring)
		if s.ID != j1.ID || len(pm) != 1 || pm[0].SeatID != j2.ID {
			t.Errorf("queued move: seat %+v pending %+v", s, pm)
		}
		return nil
	})
	// Navigation within the event does not apply it; crossing into the USWU event does.
	r.goTo(r.entries["a"])
	r.goTo(r.entries["b"])
	r.read(func(tx *sql.Tx) error {
		s, _ := SeatOfDevice(tx, devA)
		if s.ID != j1.ID {
			t.Errorf("move applied within the event")
		}
		return nil
	})
	r.goTo(r.entries["d"])
	r.read(func(tx *sql.Tx) error {
		s, _ := SeatOfDevice(tx, devA)
		pm, _ := PendingMoves(tx, r.ring)
		if s.ID != j2.ID || len(pm) != 0 {
			t.Errorf("after the event change: seat %+v pending %+v", s, pm)
		}
		return nil
	})
	// An immediate move to another ring's seat.
	r.do(&RingSeats{Ring: r.rings[1], Judges: 2})
	var other Seat
	r.read(func(tx *sql.Tx) error {
		list, _ := ListSeats(tx, r.rings[1])
		other = list[1]
		return nil
	})
	r.do(&SeatAssign{Seat: other.ID, Device: devA})
	r.read(func(tx *sql.Tx) error {
		s, _ := SeatOfDevice(tx, devA)
		d, _ := GetDevice(tx, devA)
		if s.ID != other.ID || d.RingID != r.rings[1] {
			t.Errorf("after the move %+v %+v", s, d)
		}
		return nil
	})
	r.verify()
}

// A competition being set up has no rings, then rings without seats: the join
// information lists nothing, never null, which the join screen could not read.
func TestJoinInfoBeforeRingsAndSeats(t *testing.T) {
	f := newFixture(t)
	read := func() string {
		var b []byte
		f.read(func(tx *sql.Tx) error {
			info, err := GetJoinInfo(tx, f.m.Rulesets())
			if err != nil {
				return err
			}
			b, err = json.Marshal(info)
			return err
		})
		return string(b)
	}
	if s := read(); !strings.Contains(s, `"rings":[]`) {
		t.Errorf("before any ring: %s", s)
	}
	f.do(&CompetitionCreate{Name: "New Cup", Theme: "red"})
	f.do(&RingCreate{Key: "r1", Name: "Ring 1"})
	if s := read(); !strings.Contains(s, `"seats":[`) {
		t.Errorf("a ring without seats: %s", s)
	}
}

func TestJoinURL(t *testing.T) {
	if got := JoinURL("http://10.0.0.5:8080/", "r1", "s9", ""); got != "http://10.0.0.5:8080/join?ring=r1&seat=s9" {
		t.Errorf("JoinURL = %q", got)
	}
	if got := JoinURL("http://10.0.0.5:8080", "r1", "s9", "42 42"); got != "http://10.0.0.5:8080/join?code=42+42&ring=r1&seat=s9" {
		t.Errorf("JoinURL with code = %q", got)
	}
}
