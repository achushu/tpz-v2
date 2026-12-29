package gateway

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/skip2/go-qrcode"
)

// MachineAddress is an address the server can be reached on, with the name
// the operating system gives its interface.
type MachineAddress struct {
	Address   string `json:"address"`
	Interface string `json:"interface"`
}

// listedAddress is an address as the organizer application shows it: whether
// it is the one given out, and whether the machine has it now.
type listedAddress struct {
	MachineAddress
	Main bool `json:"main"`
	Here bool `json:"here"`
}

// Address is the address given out (1.3): the one of the scannable code and
// of every seat's code. It can change while the server runs.
func (g *Server) Address() string {
	if a := g.address.Load(); a != nil {
		return *a
	}
	return ""
}

func (g *Server) SetAddress(address string) { g.address.Store(&address) }

// AddressHere is the address given out and whether the machine still has it
// (19.11).
func (g *Server) AddressHere() (string, bool) {
	main := g.addressList()[0]
	return main.Address, main.Here
}

// addressList lists the address given out, then the machine's others as they
// are now. The machine always answers on localhost, which is given out when it
// was on no network at the start.
func (g *Server) addressList() []listedAddress {
	main := g.Address()
	u, err := url.Parse(main)
	list := []listedAddress{{MachineAddress: MachineAddress{Address: main}, Main: true, Here: g.Addresses == nil || err == nil && u.Hostname() == "localhost"}}
	if g.Addresses == nil {
		return list
	}
	for _, a := range g.Addresses() {
		if a.Address == main {
			list[0].MachineAddress, list[0].Here = a, true
		} else {
			list = append(list, listedAddress{MachineAddress: a, Here: true})
		}
	}
	return list
}

// serveAddress gives the address clients open, its scannable code's path (1.3)
// and the version serving. It needs no session, so it names neither the
// machine's other addresses nor its interfaces.
func (g *Server) serveAddress(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"address": g.Address(), "code": "/api/address.png", "version": g.Version})
}

func (g *Server) serveAddressCode(w http.ResponseWriter, r *http.Request) {
	png, err := qrcode.Encode(g.Address(), qrcode.Medium, 512)
	if err != nil {
		http.Error(w, "cannot render the code", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(png)
}

// serveAddresses lists the addresses for the organizer to choose from (1.3).
func (g *Server) serveAddresses(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"addresses": g.addressList()})
}

// serveChooseAddress makes one of the machine's addresses the one given out
// (1.3), at once. The devices connected through another stay connected.
func (g *Server) serveChooseAddress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Address string `json:"address"`
	}
	if !readBody(w, r, &req) {
		return
	}
	// One choice at a time, so that the one kept is the one given out.
	g.choosing.Lock()
	defer g.choosing.Unlock()
	if !slices.ContainsFunc(g.addressList(), func(a listedAddress) bool { return a.Address == req.Address && a.Here }) {
		writeError(w, http.StatusBadRequest, "this machine does not have the address "+req.Address)
		return
	}
	g.SetAddress(req.Address)
	if g.OnAddress != nil {
		g.OnAddress(req.Address)
	}
	g.serveAddresses(w, r)
}
