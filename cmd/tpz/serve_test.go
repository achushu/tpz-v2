package main

import (
	"strings"
	"testing"
)

// TestAddressAndScannableCode (1.3): the printed address names the scheme
// and a reachable host, and the start-up code encodes it.
func TestAddressAndScannableCode(t *testing.T) {
	if a := serveAddress("http", "127.0.0.1:8080"); a != "http://127.0.0.1:8080" {
		t.Errorf("address %q", a)
	}
	if a := serveAddress("https", "[::]:8443"); !strings.HasPrefix(a, "https://") || strings.Contains(a, "::") {
		t.Errorf("wildcard address %q", a)
	}
	code := qrText("http://192.168.1.20:8080")
	if lines := strings.Count(code, "\n"); lines < 10 || !strings.ContainsAny(code, "█▄▀") {
		t.Errorf("no scannable code rendered:\n%s", code)
	}
}

// TestDefaultPortIsNotShown (1.3): an address on the port its scheme
// implies is shown without it, as browsers show it; any other port stays,
// and so does the other scheme's.
func TestDefaultPortIsNotShown(t *testing.T) {
	for _, c := range []struct{ scheme, listen, want string }{
		{"http", "192.168.1.20:80", "http://192.168.1.20"},
		{"https", "192.168.1.20:443", "https://192.168.1.20"},
		{"http", "192.168.1.20:443", "http://192.168.1.20:443"},
		{"https", "192.168.1.20:80", "https://192.168.1.20:80"},
		{"http", "192.168.1.20:8080", "http://192.168.1.20:8080"},
		{"http", "192.168.1.20:1080", "http://192.168.1.20:1080"},
	} {
		if got := serveAddress(c.scheme, c.listen); got != c.want {
			t.Errorf("%s on %s: %q, want %q", c.scheme, c.listen, got, c.want)
		}
	}
	if got := otherAddresses("http", "80", []string{"192.168.1.20", "10.0.0.5"}); strings.Join(got, " ") != "http://10.0.0.5" {
		t.Errorf("other addresses: %v", got)
	}
	// The address an earlier version recorded is the same address, and a
	// competition never served has none.
	if got := withoutDefaultPort("http://192.168.1.20:80"); got != "http://192.168.1.20" {
		t.Errorf("recorded address: %q", got)
	}
	if got := withoutDefaultPort(""); got != "" {
		t.Errorf("no recorded address: %q", got)
	}
}

// TestOtherAddresses (1.4): the addresses listed after the first one. A
// machine on no network has no address at all, and starting the server
// there once failed on the list instead of serving.
func TestOtherAddresses(t *testing.T) {
	for _, ips := range [][]string{nil, {}, {"192.168.1.20"}} {
		if got := otherAddresses("http", "8080", ips); len(got) != 0 {
			t.Errorf("%v: %v, want none", ips, got)
		}
	}
	got := otherAddresses("https", "8443", []string{"192.168.1.20", "10.0.0.5", "203.0.113.7"})
	if strings.Join(got, " ") != "https://10.0.0.5:8443 https://203.0.113.7:8443" {
		t.Errorf("three addresses: %v", got)
	}
	// With whatever network this machine has, or none.
	lanAddresses("http", "0.0.0.0:8080")
}
