package tlscert

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"os"
	"testing"
)

// TestEnsureGeneratesOnceAndNamesTheAddresses (21.5): the first call writes
// a usable pair naming the LAN addresses and localhost; the second call
// returns the same files without rewriting them.
func TestEnsureGeneratesOnceAndNamesTheAddresses(t *testing.T) {
	dir := t.TempDir() + "/tls"
	cert, key, created, err := Ensure(dir, []string{"192.168.1.20", "venue-laptop"})
	if err != nil || !created {
		t.Fatalf("first Ensure: %v created=%v", err, created)
	}
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := parsed.VerifyHostname("192.168.1.20"); err != nil {
		t.Error(err)
	}
	if err := parsed.VerifyHostname("venue-laptop"); err != nil {
		t.Error(err)
	}
	if err := parsed.VerifyHostname("localhost"); err != nil {
		t.Error(err)
	}
	if err := parsed.VerifyHostname("10.0.0.9"); err == nil {
		t.Error("an address not given verified")
	}
	before, _ := os.ReadFile(cert)
	_, _, created, err = Ensure(dir, nil)
	if err != nil || created {
		t.Errorf("second Ensure: %v created=%v", err, created)
	}
	after, _ := os.ReadFile(cert)
	if string(before) != string(after) {
		t.Error("the certificate was rewritten")
	}
	if b, _ := pem.Decode(before); b == nil || b.Type != "CERTIFICATE" {
		t.Error("not PEM")
	}
	if fi, _ := os.Stat(key); fi == nil {
		t.Error("no key file")
	}
}
