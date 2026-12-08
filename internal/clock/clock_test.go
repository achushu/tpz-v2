package clock

import (
	"testing"
	"time"

	"tpz/internal/store"
)

func stamp(mono time.Duration) store.Stamp {
	return store.Stamp{Run: "r1", Mono: mono, Wall: time.Date(2026, 11, 7, 9, 0, 0, 0, time.UTC).Add(mono)}
}

func TestEstimatorKeepsTheLeastDelayAndIsImmuneToDeviceWallClock(t *testing.T) {
	var e Estimator
	if _, _, ok := e.Now(0); ok || e.Ready() {
		t.Fatal("estimate before any sample")
	}
	// The device's monotonic timer started 1000 s before the server's run
	// started; its wall clock is irrelevant and never consulted.
	e.Add(Sample{ClientSend: 1000 * time.Second, ClientReceive: 1000*time.Second + 80*time.Millisecond, Server: stamp(5 * time.Second)})
	st, unc, ok := e.Now(1001 * time.Second)
	if !ok || unc != 40*time.Millisecond || st.Mono != 5*time.Second+960*time.Millisecond || st.Run != "r1" {
		t.Errorf("estimate %+v %v %v", st, unc, ok)
	}
	// A tighter sample replaces the anchor; a looser one does not.
	e.Add(Sample{ClientSend: 1002 * time.Second, ClientReceive: 1002*time.Second + 20*time.Millisecond, Server: stamp(7*time.Second + 10*time.Millisecond)})
	e.Add(Sample{ClientSend: 1003 * time.Second, ClientReceive: 1003*time.Second + 300*time.Millisecond, Server: stamp(8*time.Second + 150*time.Millisecond)})
	st, unc, _ = e.Now(1010 * time.Second)
	if unc != 10*time.Millisecond || st.Mono != 15*time.Second {
		t.Errorf("after better and worse samples %+v %v", st, unc)
	}
	// A new server run replaces the anchor whatever its delay.
	e.Add(Sample{ClientSend: 2000 * time.Second, ClientReceive: 2000*time.Second + 500*time.Millisecond, Server: store.Stamp{Run: "r2", Mono: time.Second, Wall: time.Now()}})
	st, _, _ = e.Now(2001 * time.Second)
	if st.Run != "r2" || st.Mono != time.Second+750*time.Millisecond {
		t.Errorf("after restart %+v", st)
	}
	// A gap resets the estimate; marking is refused until a new one exists.
	e.Reset()
	if e.Ready() {
		t.Error("ready after reset")
	}
}

func TestEstimatorMaxAge(t *testing.T) {
	e := Estimator{MaxAge: time.Minute}
	e.Add(Sample{ClientSend: 0, ClientReceive: 10 * time.Millisecond, Server: stamp(0)})
	e.Add(Sample{ClientSend: 30 * time.Second, ClientReceive: 30*time.Second + 50*time.Millisecond, Server: stamp(30 * time.Second)})
	if st, unc, _ := e.Now(40 * time.Second); unc != 5*time.Millisecond || st.Mono != 40*time.Second-5*time.Millisecond {
		t.Errorf("young anchor kept: %+v %v", st, unc)
	}
	e.Add(Sample{ClientSend: 100 * time.Second, ClientReceive: 100*time.Second + 50*time.Millisecond, Server: stamp(100 * time.Second)})
	if _, unc, _ := e.Now(101 * time.Second); unc != 25*time.Millisecond {
		t.Errorf("old anchor not replaced: %v", unc)
	}
}

func TestJumpDetector(t *testing.T) {
	var d JumpDetector
	base := stamp(0)
	if j := d.Observe(base); j != 0 {
		t.Errorf("first observation jumped %v", j)
	}
	// Normal passage: wall and mono advance together.
	if j := d.Observe(stamp(10 * time.Second)); j != 0 {
		t.Errorf("steady clock jumped %v", j)
	}
	// The wall clock is set forward by an hour: a jump of about an hour.
	moved := stamp(20 * time.Second)
	moved.Wall = moved.Wall.Add(time.Hour)
	if j := d.Observe(moved); j < 59*time.Minute || j > 61*time.Minute {
		t.Errorf("forward set reported as %v", j)
	}
	// Then steady again from the new wall clock.
	next := stamp(30 * time.Second)
	next.Wall = next.Wall.Add(time.Hour)
	if j := d.Observe(next); j != 0 {
		t.Errorf("after the jump %v", j)
	}
	// A new run cannot be compared with the old one.
	if j := d.Observe(store.Stamp{Run: "r2", Mono: 0, Wall: time.Now()}); j != 0 {
		t.Errorf("across runs %v", j)
	}
}
