package main

import (
	"context"
	"path/filepath"
	"testing"

	"tpz/internal/domain"
	"tpz/internal/gateway"
	"tpz/internal/store"
)

// laptop is a machine as the operating system lists it: a VPN and a virtual
// machine's adapter before the venue's network.
var laptop = []lanAddr{{"10.2.0.2", "ProtonVPN"}, {"192.168.56.1", "VMware VMnet1"}, {"192.168.1.20", "Wi-Fi"}}

// TestMainHost (1.3): the address given out is the one chosen, then the one
// last served on, then the one the system would use, then the first; each
// only while the machine has it.
func TestMainHost(t *testing.T) {
	for _, c := range []struct {
		what, chosen, last string
		machine            []lanAddr
		routed, want       string
	}{
		{"the chosen one before every other", "http://192.168.1.20:8080", "http://192.168.56.1:8080", laptop, "10.2.0.2", "192.168.1.20"},
		{"the last one, with none chosen", "", "http://192.168.56.1:8080", laptop, "192.168.1.20", "192.168.56.1"},
		{"the last one, with the chosen one gone", "http://172.16.0.9:8080", "http://192.168.1.20:8080", laptop, "10.2.0.2", "192.168.1.20"},
		{"the routed one at a first start", "", "", laptop, "192.168.1.20", "192.168.1.20"},
		{"the routed one, with both gone", "http://172.16.0.9", "http://172.16.0.8", laptop, "192.168.1.20", "192.168.1.20"},
		{"the first, with no route", "", "", laptop, "", "10.2.0.2"},
		{"the first, with a route the list leaves out", "", "", laptop, "169.254.3.4", "10.2.0.2"},
		{"another scheme and port", "https://192.168.1.20", "", laptop, "", "192.168.1.20"},
		{"no network", "http://192.168.1.20:8080", "http://192.168.1.20:8080", nil, "", "localhost"},
		{"a network after a start without one", "", "http://localhost:8080", laptop, "192.168.1.20", "192.168.1.20"},
	} {
		if got := mainHost(c.chosen, c.last, c.machine, c.routed); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}
}

// addressServer is a gateway over a location, and its addresses as serve
// works them out, on a machine the test gives.
func addressServer(t *testing.T, location, listen string, machine *[]lanAddr) (*addresses, *gateway.Server, *store.Store) {
	t.Helper()
	model := domain.New(nil, nil)
	s, err := store.Open(location, model, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := gateway.New(s, model, nil)
	t.Cleanup(func() { g.Close(); s.Close() })
	a := newAddresses(s, g, "http", listen)
	a.machine = func() []lanAddr { return *machine }
	a.routed = func() string { return "" }
	return a, g, s
}

// TestChosenAddressIsKept (1.3, 19.11): a choice holds from start to start,
// over an evening on another network too, and the readiness check passes on
// it at once and fails when the machine has lost it.
func TestChosenAddressIsKept(t *testing.T) {
	ctx := context.Background()
	location := t.TempDir()
	machine := laptop
	start := func() (*addresses, *gateway.Server, *store.Store) {
		a, g, s := addressServer(t, location, "[::]:8080", &machine)
		a.start(ctx)
		return a, g, s
	}
	check := func(a *addresses, last, now string, here bool) {
		t.Helper()
		if l, n, h := a.check(); l != last || n != now || h != here {
			t.Errorf("check: last %q, now %q, here %v; want %q, %q, %v", l, n, h, last, now, here)
		}
	}
	a, g, s := start()
	check(a, "", "http://10.2.0.2:8080", true)
	if got := a.offered(); len(got) != 3 || got[2] != (gateway.MachineAddress{Address: "http://192.168.1.20:8080", Interface: "Wi-Fi"}) {
		t.Errorf("offered: %+v", got)
	}
	g.SetAddress("http://192.168.1.20:8080")
	a.choose("http://192.168.1.20:8080")
	check(a, "http://192.168.1.20:8080", "http://192.168.1.20:8080", true)
	machine = laptop[:2]
	check(a, "http://192.168.1.20:8080", "http://192.168.1.20:8080", false)
	s.Close()

	// The evening, at home.
	machine = []lanAddr{{"10.0.0.7", "Wi-Fi"}}
	a, _, s = start()
	check(a, "http://192.168.1.20:8080", "http://10.0.0.7:8080", true)
	s.Close()

	// The next morning, at the venue.
	machine = laptop
	a, _, _ = start()
	check(a, "http://10.0.0.7:8080", "http://192.168.1.20:8080", true)
}

// TestListeningOnOneAddress (1.3): a server that listens on one address gives
// out that one, whatever was chosen, and offers no other.
func TestListeningOnOneAddress(t *testing.T) {
	ctx := context.Background()
	machine := laptop
	a, g, s := addressServer(t, t.TempDir(), "192.168.1.20:80", &machine)
	if err := s.SetMeta(ctx, chosenMeta, "http://10.2.0.2"); err != nil {
		t.Fatal(err)
	}
	a.start(ctx)
	if g.Address() != "http://192.168.1.20" {
		t.Errorf("address %s", g.Address())
	}
	if got := a.offered(); len(got) != 1 || got[0].Address != "http://192.168.1.20" || got[0].Interface != "Wi-Fi" {
		t.Errorf("offered: %+v", got)
	}
}

// TestAddressAfterARestore (1.3, 17.6): a restore at first start brings the
// address the competition was served on and the one chosen for it, and the
// address given out is worked out again from them.
func TestAddressAfterARestore(t *testing.T) {
	ctx := context.Background()
	machine := laptop
	from, _, old := addressServer(t, t.TempDir(), "[::]:8080", &machine)
	from.start(ctx)
	from.choose("http://192.168.1.20:8080")
	archive := filepath.Join(t.TempDir(), "backup.zip")
	if _, err := old.ExportFile(ctx, archive, store.ExportInfo{}); err != nil {
		t.Fatal(err)
	}
	a, g, s := addressServer(t, t.TempDir(), "[::]:8080", &machine)
	a.start(ctx)
	if g.Address() != "http://10.2.0.2:8080" {
		t.Fatalf("before: %s", g.Address())
	}
	if _, _, err := s.Replace(ctx, archive); err != nil {
		t.Fatal(err)
	}
	a.start(ctx)
	if last, now, here := a.check(); last != "http://192.168.1.20:8080" || now != last || !here {
		t.Errorf("after: last %q, now %q, here %v", last, now, here)
	}
}
