// Package httpgz answers an HTTP request with a gzip body where the sender
// takes one: the applications' files (web), the feed (internal/gateway) and a
// relay's state (internal/relay). A body is compressed once by whoever keeps
// it and served as it is from then on, so the work does not grow with the
// number of clients (22.1, 25.13). It uses the standard library only.
package httpgz

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
)

// Accepts reports whether the sender of a request takes a gzip answer: its
// Accept-Encoding names gzip and does not refuse it with a quality of zero.
func Accepts(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		coding, params, _ := strings.Cut(part, ";")
		if coding = strings.ToLower(strings.TrimSpace(coding)); coding != "gzip" && coding != "x-gzip" {
			continue
		}
		for _, p := range strings.Split(params, ";") {
			name, value, _ := strings.Cut(strings.TrimSpace(p), "=")
			if q, err := strconv.ParseFloat(strings.TrimSpace(value), 64); strings.EqualFold(strings.TrimSpace(name), "q") && err == nil && q == 0 {
				return false
			}
		}
		return true
	}
	return false
}

// Pack returns a body compressed, at the level of compress/gzip given: the
// best for what is kept as long as the program runs, the default for what is
// made again now and then.
func Pack(body []byte, level int) []byte {
	var out bytes.Buffer
	w, err := gzip.NewWriterLevel(&out, level)
	if err != nil {
		w = gzip.NewWriter(&out)
	}
	w.Write(body)
	w.Close()
	return out.Bytes()
}

// Vary marks an answer as one that depends on what the sender takes, for
// every answer of an address that is sometimes compressed: a cache between
// the two must not hand one sender what was made for another.
func Vary(w http.ResponseWriter) {
	w.Header().Add("Vary", "Accept-Encoding")
}

// Write answers with a body: with packed, its compressed form, when there is
// one and the sender takes it, else with plain. The caller has set the
// content type and whatever else the answer carries.
func Write(w http.ResponseWriter, r *http.Request, status int, plain, packed []byte) {
	Vary(w)
	body := plain
	if packed != nil && Accepts(r) {
		w.Header().Set("Content-Encoding", "gzip")
		body = packed
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	w.Write(body)
}
