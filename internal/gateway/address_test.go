package gateway

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"tpz/internal/health"

	"github.com/skip2/go-qrcode"
)

const (
	vpnAddress  = "http://10.2.0.2:8080"
	wifiAddress = "http://192.168.1.20:8080"
)

// TestOrganizerChoosesTheAddress (1.3, 4.7, 19.11): the signed-in organizer
// sees the machine's addresses as they are now and chooses the one given out;
// its code, the seats' codes and the readiness check follow at once. Without
// a session only the one given out is told.
func TestOrganizerChoosesTheAddress(t *testing.T) {
	ts := newTestServer(t)
	machine := []MachineAddress{{vpnAddress, "ProtonVPN"}, {wifiAddress, "Wi-Fi"}}
	ts.g.SetAddress(vpnAddress)
	ts.g.Addresses = func() []MachineAddress { return machine }
	var kept []string
	ts.g.OnAddress = func(a string) { kept = append(kept, a) }
	ts.g.Checks = health.DefaultServerChecks{Location: ts.Store.Location(), Addresses: ts.served}
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	other := &httpClient{t: t, base: ts.http.URL}

	type list struct{ Addresses []listedAddress }
	listed := func(want ...listedAddress) {
		t.Helper()
		var l list
		if code := org.getJSON("/api/addresses", &l); code != 200 || !slices.Equal(l.Addresses, want) {
			t.Errorf("listed %d %+v, want %+v", code, l.Addresses, want)
		}
	}
	verdict := func(want string) {
		t.Helper()
		var rep health.Report
		org.getJSON("/api/ops/readiness", &rep)
		if item := find(rep.Items, "address"); item == nil || item.Verdict != want {
			t.Errorf("address item %+v, want %s", item, want)
		}
	}
	listed(listedAddress{machine[0], true, true}, listedAddress{machine[1], false, true})

	// No choice without a session, nor of an address the machine does not have.
	if code, _ := other.do("POST", "/api/address", `{"address":"`+wifiAddress+`"}`); code != 401 {
		t.Errorf("a choice without a session: %d", code)
	}
	if code, _ := org.do("POST", "/api/address", `{"address":"http://203.0.113.9:8080"}`); code != 400 {
		t.Errorf("an address of another machine: %d", code)
	}
	if ts.g.Address() != vpnAddress || len(kept) != 0 {
		t.Fatalf("after the refusals: %s, kept %v", ts.g.Address(), kept)
	}

	var chosen list
	if code := org.postJSON("/api/address", map[string]string{"address": wifiAddress}, &chosen); code != 200 || len(chosen.Addresses) != 2 || chosen.Addresses[0].Address != wifiAddress {
		t.Fatalf("the choice: %d %+v", code, chosen)
	}
	listed(listedAddress{machine[1], true, true}, listedAddress{machine[0], false, true})
	verdict(health.Pass)
	if !slices.Equal(kept, []string{wifiAddress}) {
		t.Errorf("kept %v", kept)
	}
	want, _ := qrcode.Encode(wifiAddress, qrcode.Medium, 512)
	if _, png := other.do("GET", "/api/address.png", ""); !bytes.Equal(png, want) {
		t.Error("the code is not of the chosen address")
	}
	if _, target := org.do("GET", "/api/seat-code/"+ts.seats["Judge 1"].ID+"?format=text", ""); !strings.HasPrefix(string(target), wifiAddress+"/") {
		t.Errorf("a seat's code: %s", target)
	}
	code, body := other.do("GET", "/api/address", "")
	var told map[string]string
	if err := json.Unmarshal(body, &told); err != nil || code != 200 || told["address"] != wifiAddress || strings.Contains(string(body), "10.2.0.2") {
		t.Errorf("without a session: %d %s", code, body)
	}

	// The network goes, and with it the address given out.
	machine = machine[:1]
	listed(listedAddress{MachineAddress{Address: wifiAddress}, true, false}, listedAddress{machine[0], false, true})
	verdict(health.Fail)
}

// TestAddressChosenWhileCodesAreRead (1.3): what the race detector watches.
func TestAddressChosenWhileCodesAreRead(t *testing.T) {
	ts := newTestServer(t)
	ts.g.Addresses = func() []MachineAddress { return []MachineAddress{{vpnAddress, "ProtonVPN"}, {wifiAddress, "Wi-Fi"}} }
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	var wg sync.WaitGroup
	for _, path := range []string{"/api/address.png", "/api/addresses", "/api/seat-code/" + ts.seats["Judge 1"].ID} {
		wg.Go(func() {
			for range 20 {
				if code, _ := org.do("GET", path, ""); code != 200 {
					t.Errorf("%s: %d", path, code)
				}
			}
		})
	}
	for i := range 20 {
		if code, _ := org.do("POST", "/api/address", `{"address":"`+[]string{vpnAddress, wifiAddress}[i%2]+`"}`); code != 200 {
			t.Errorf("a choice: %d", code)
		}
	}
	wg.Wait()
}
