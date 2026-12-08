// Package tlscert generates the self-signed certificate the server uses
// when the organizer asks for an encrypted connection without supplying
// one (21.5). Encryption is optional and organizer-initiated: on a LAN with
// no certificate authority a self-signed certificate still gives devices the
// secure context that unlocks the browser wake lock (20.7), at the price of
// a one-time warning on each device.
package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Files names the certificate and key inside the directory.
const (
	CertFile = "cert.pem"
	KeyFile  = "key.pem"
)

// Ensure returns the certificate and key paths in dir, generating a
// self-signed pair when either is missing. hosts are the names and
// addresses devices will open; localhost and the machine's host name are
// always included. created reports whether a new pair was written.
func Ensure(dir string, hosts []string) (certPath, keyPath string, created bool, err error) {
	certPath, keyPath = filepath.Join(dir, CertFile), filepath.Join(dir, KeyFile)
	_, cerr := os.Stat(certPath)
	_, kerr := os.Stat(keyPath)
	if cerr == nil && kerr == nil {
		return certPath, keyPath, false, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", false, err
	}
	cert, key, err := Generate(hosts, 10*365*24*time.Hour)
	if err != nil {
		return "", "", false, err
	}
	if err := os.WriteFile(keyPath, key, 0o600); err != nil {
		return "", "", false, err
	}
	if err := os.WriteFile(certPath, cert, 0o644); err != nil {
		return "", "", false, err
	}
	return certPath, keyPath, true, nil
}

// Generate makes a self-signed certificate and key in PEM form for the
// hosts given, valid from an hour ago for the duration.
func Generate(hosts []string, validFor time.Duration) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Ten Point Zero", Organization: []string{"Ten Point Zero competition server"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(validFor),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	seen := map[string]bool{}
	add := func(h string) {
		if h == "" || seen[h] {
			return
		}
		seen[h] = true
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	add("localhost")
	add("127.0.0.1")
	if name, err := os.Hostname(); err == nil {
		add(name)
	}
	for _, h := range hosts {
		add(h)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if certPEM == nil || keyPEM == nil {
		return nil, nil, errors.New("encoding the certificate")
	}
	return certPEM, keyPEM, nil
}
