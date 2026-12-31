package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"

	"tpz/internal/gateway"
	"tpz/internal/store"
)

// The store meta keys of the address a competition was last served on and of
// the one the organizer chose for it (1.3). They are kept apart: an evening on
// another network changes the last one, and the choice is there again at the
// venue the next morning.
const (
	lastMeta   = "last_address"
	chosenMeta = "chosen_address"
)

// lanAddr is an address of this machine, with the name the operating system
// gives its interface.
type lanAddr struct{ IP, Interface string }

// addresses is what a server knows of the addresses it answers on, one of
// which it gives out (1.3).
type addresses struct {
	store              *store.Store
	gateway            *gateway.Server
	scheme, host, port string // host is what the server listens on
	machine            func() []lanAddr
	routed             func() string

	mu   sync.Mutex
	last string // the address the competition was served on before
}

// newAddresses gives the gateway the addresses and takes the organizer's choice
// from it; start sets the one given out.
func newAddresses(s *store.Store, g *gateway.Server, scheme, listening string) *addresses {
	host, port, _ := net.SplitHostPort(listening)
	a := &addresses{store: s, gateway: g, scheme: scheme, host: host, port: port, machine: machineAddrs, routed: routedIP}
	g.Addresses, g.OnAddress = a.offered, a.choose
	return a
}

// start works out the address given out and records it, with a warning when it
// is not the one the competition was last served on. It is called once nothing
// can stop the server from serving, so that a start that fails records nothing,
// and again after a first-start restore, which brings the values of the restored
// competition.
func (a *addresses) start(ctx context.Context) {
	last, _ := a.store.Meta(ctx, lastMeta)
	host := a.host
	if everyAddress(host) {
		chosen, _ := a.store.Meta(ctx, chosenMeta)
		host = mainHost(chosen, last, lan(a.machine()), a.routed())
	}
	address := addressURL(a.scheme, host, a.port)
	if last != "" && last != address {
		fmt.Fprintf(os.Stderr, "WARNING: this competition was last served on %s and is now on %s; devices hold their identity per address and will need to be seated again\n", last, address)
	}
	a.store.SetMeta(ctx, lastMeta, address)
	a.gateway.SetAddress(address)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.last = last
}

// choose keeps the address the organizer chose, for this start and the next.
func (a *addresses) choose(address string) {
	ctx := context.Background()
	if err := errors.Join(a.store.SetMeta(ctx, chosenMeta, address), a.store.SetMeta(ctx, lastMeta, address)); err != nil {
		a.gateway.Logf("the chosen address is not kept for the next start: %v", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.last = address
}

// check is what the readiness check compares (19.11).
func (a *addresses) check() (last, now string, here bool) {
	a.mu.Lock()
	last = a.last
	a.mu.Unlock()
	now, here = a.gateway.AddressHere()
	return last, now, here
}

// offered lists the addresses the server can be reached on now: the
// machine's, or the one of them it listens on.
func (a *addresses) offered() []gateway.MachineAddress {
	var out []gateway.MachineAddress
	add := func(m lanAddr) {
		out = append(out, gateway.MachineAddress{Address: addressURL(a.scheme, m.IP, a.port), Interface: m.Interface})
	}
	if everyAddress(a.host) {
		for _, m := range lan(a.machine()) {
			add(m)
		}
		return out
	}
	for _, m := range a.machine() {
		if m.IP == a.host {
			add(m)
		}
	}
	return out
}

// mainHost chooses the address given out at a start: the first of these that
// the machine has. The chosen and the last address are compared by host alone,
// since the scheme and the port are those of this start. localhost is no
// address of the machine: a competition first started with no network was last
// served on it, and would stay there once the network is up.
func mainHost(chosen, last string, machine []lanAddr, routed string) string {
	for _, host := range []string{hostOf(chosen), hostOf(last), routed} {
		for _, m := range machine {
			if m.IP == host {
				return host
			}
		}
	}
	if len(machine) > 0 {
		return machine[0].IP
	}
	return "localhost"
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// routedIP is the address the operating system would reach other networks
// from, or "" when it has no route. 192.0.2.1 is reserved for documentation,
// and opening a UDP socket sends nothing (1.5).
func routedIP() string {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}

// probeURL is where the program asks, on this machine, whether a server
// answers on the address it listened on.
func probeURL(scheme, addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	if everyAddress(host) {
		host = "127.0.0.1"
	}
	return scheme + "://" + net.JoinHostPort(host, port) + "/api/address"
}

// addressURL renders an address as the URL clients open. It drops the port
// when it is the one the scheme implies, as a browser does:
// http://192.168.1.20:80 is shown, typed and held as a device's server address
// as http://192.168.1.20.
func addressURL(scheme, host, port string) string {
	address := fmt.Sprintf("%s://%s:%s", scheme, host, port)
	if scheme == "https" {
		return strings.TrimSuffix(address, ":443")
	}
	return strings.TrimSuffix(address, ":80")
}

// serveAddress renders the listen address of the feed or a relay as the URL
// clients open: the machine's first, where it listens on all of them.
func serveAddress(scheme, addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return scheme + "://" + addr
	}
	if everyAddress(host) {
		host = "localhost"
		if ips := lanIPs(); len(ips) > 0 {
			host = ips[0]
		}
	}
	return addressURL(scheme, host, port)
}

// everyAddress says whether listening on this host is listening on all of
// the machine's addresses.
func everyAddress(host string) bool {
	return host == "" || host == "::" || host == "0.0.0.0"
}

// lanAddresses lists the machine's other addresses: the ones after the
// first, which serveAddress shows. A relay that listens on one address
// alone has no others.
func lanAddresses(scheme, addr string) []string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || !everyAddress(host) {
		return nil
	}
	return otherAddresses(scheme, port, lanIPs())
}

// otherAddresses renders every address after the first. A machine that is
// on no network has none at all, and the program still serves on it (1.4):
// the venue's network may only come up later.
func otherAddresses(scheme, port string, ips []string) []string {
	var out []string
	for i, ip := range ips {
		if i == 0 {
			continue
		}
		out = append(out, addressURL(scheme, ip, port))
	}
	return out
}

// machineAddrs lists every address of the machine, in the operating system's
// order.
func machineAddrs() []lanAddr {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []lanAddr
	for _, i := range interfaces {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok {
				out = append(out, lanAddr{ipnet.IP.String(), i.Name})
			}
		}
	}
	return out
}

// lan keeps the addresses other machines can open: the IPv4 ones, private
// ones first.
func lan(all []lanAddr) []lanAddr {
	var private, other []lanAddr
	for _, a := range all {
		ip := net.ParseIP(a.IP)
		if ip.To4() == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		if ip.IsPrivate() {
			private = append(private, a)
		} else {
			other = append(other, a)
		}
	}
	return append(private, other...)
}

// lanIPs lists the machine's IPv4 addresses, private ones first.
func lanIPs() []string {
	var out []string
	for _, a := range lan(machineAddrs()) {
		out = append(out, a.IP)
	}
	return out
}
