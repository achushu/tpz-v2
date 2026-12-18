package httpgz

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAcceptsReadsWhatTheSenderTakes(t *testing.T) {
	for header, want := range map[string]bool{
		"":                        false,
		"gzip":                    true,
		"gzip, deflate, br":       true,
		"deflate, GZIP;q=0.8":     true,
		"br;q=1.0, gzip ; q=0.5":  true,
		"x-gzip":                  true,
		"gzip;q=0":                false,
		"gzip; q=0.000, identity": false,
		"deflate, br":             false,
		"identity":                false,
		"gzipped":                 false,
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		if header != "" {
			r.Header.Set("Accept-Encoding", header)
		}
		if got := Accepts(r); got != want {
			t.Errorf("Accept-Encoding %q: %v, want %v", header, got, want)
		}
	}
}

func TestWriteSendsThePackedBodyOnlyToASenderThatTakesIt(t *testing.T) {
	plain := []byte(strings.Repeat(`{"name":"Lakeside Open"}`, 200))
	packed := Pack(plain, gzip.BestCompression)
	if len(packed) >= len(plain) {
		t.Fatalf("packed %d bytes of %d", len(packed), len(plain))
	}
	for _, c := range []struct {
		accept string
		packed []byte
		gz     bool
	}{
		{"gzip", packed, true},
		{"", packed, false},
		{"gzip;q=0", packed, false},
		{"gzip", nil, false}, // nothing compressed to send
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		if c.accept != "" {
			r.Header.Set("Accept-Encoding", c.accept)
		}
		rec := httptest.NewRecorder()
		Write(rec, r, http.StatusOK, plain, c.packed)
		body := rec.Body.Bytes()
		if got := rec.Header().Get("Content-Encoding") == "gzip"; got != c.gz {
			t.Errorf("accept %q: gzip %v, want %v", c.accept, got, c.gz)
			continue
		}
		if rec.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("accept %q: Vary %q", c.accept, rec.Header().Get("Vary"))
		}
		if c.gz {
			zr, err := gzip.NewReader(bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			body, _ = io.ReadAll(zr)
		}
		if !bytes.Equal(body, plain) {
			t.Errorf("accept %q: the body is not what was written", c.accept)
		}
	}
}
