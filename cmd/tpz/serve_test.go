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
