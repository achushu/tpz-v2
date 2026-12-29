package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// The applications' files as they are served (22.1, 22.2): each with a
// validator, so that a browser that holds a file downloads nothing; as gzip
// to a browser that takes it while the organizer's setting is on; and a
// relay serves its own few files the same way and nothing else (25.9).

// fetch asks the handler for a path with the headers given and returns the
// answer with its body as sent.
func fetch(t *testing.T, h http.Handler, method, target string, headers ...string) (*http.Response, []byte) {
	t.Helper()
	r := httptest.NewRequest(method, target, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	resp := rec.Result()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

func unpack(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFilesCarryAValidatorAndAreSentCompressed(t *testing.T) {
	var on atomic.Bool
	on.Store(true)
	h := Handler("v-test", on.Load)
	for _, target := range []string{"/device.js", "/app.css", "/text/zh.json", "/guides.json", "/judge", "/admin", "/display/ring-1"} {
		plain, body := fetch(t, h, "GET", target)
		tag := plain.Header.Get("ETag")
		if plain.StatusCode != 200 || len(body) == 0 || tag == "" || plain.Header.Get("Content-Encoding") != "" || plain.Header.Get("Cache-Control") != "no-cache" || plain.Header.Get("Vary") != "Accept-Encoding" {
			t.Fatalf("%s as it is: %d, %d bytes, headers %v", target, plain.StatusCode, len(body), plain.Header)
		}
		// A browser that holds it is told so (and is sent nothing).
		if again, b := fetch(t, h, "GET", target, "If-None-Match", tag); again.StatusCode != 304 || len(b) != 0 {
			t.Errorf("%s with its validator: %d, %d bytes", target, again.StatusCode, len(b))
		}
		if other, _ := fetch(t, h, "GET", target, "If-None-Match", `"another"`); other.StatusCode != 200 {
			t.Errorf("%s with another validator: %d", target, other.StatusCode)
		}
		// A browser that takes gzip gets the same bytes, fewer of them, under
		// a validator of their own.
		packed, gz := fetch(t, h, "GET", target, "Accept-Encoding", "gzip, deflate")
		gztag := packed.Header.Get("ETag")
		if packed.StatusCode != 200 || packed.Header.Get("Content-Encoding") != "gzip" || gztag == "" || gztag == tag || packed.Header.Get("Content-Type") != plain.Header.Get("Content-Type") {
			t.Fatalf("%s compressed: %d, headers %v", target, packed.StatusCode, packed.Header)
		}
		if len(gz) >= len(body) || packed.Header.Get("Content-Length") == "" || !bytes.Equal(unpack(t, gz), body) {
			t.Errorf("%s compressed: %d bytes of %d, length %q", target, len(gz), len(body), packed.Header.Get("Content-Length"))
		}
		if again, b := fetch(t, h, "GET", target, "Accept-Encoding", "gzip", "If-None-Match", gztag); again.StatusCode != 304 || len(b) != 0 || again.Header.Get("Content-Encoding") != "" {
			t.Errorf("%s compressed, with its validator: %d, %d bytes, %v", target, again.StatusCode, len(b), again.Header)
		}
		// The headers alone, and a part of the file, which is of the file as it is.
		if head, b := fetch(t, h, "HEAD", target, "Accept-Encoding", "gzip"); head.StatusCode != 200 || len(b) != 0 || head.Header.Get("ETag") != gztag {
			t.Errorf("%s headers: %d, %d bytes", target, head.StatusCode, len(b))
		}
		if part, b := fetch(t, h, "GET", target, "Accept-Encoding", "gzip", "Range", "bytes=0-9"); part.StatusCode != 206 || part.Header.Get("Content-Encoding") != "" || !bytes.Equal(b, body[:10]) {
			t.Errorf("%s part: %d %q", target, part.StatusCode, b)
		}
		// With the setting off, as it is, whatever the browser takes; a
		// validator of the compressed form no longer matches.
		on.Store(false)
		if off, b := fetch(t, h, "GET", target, "Accept-Encoding", "gzip", "If-None-Match", gztag); off.StatusCode != 200 || off.Header.Get("Content-Encoding") != "" || !bytes.Equal(b, body) || off.Header.Get("ETag") != tag {
			t.Errorf("%s with compression off: %d, headers %v", target, off.StatusCode, off.Header)
		}
		on.Store(true)
	}
	// A page carries the version and the mode, and is typed as a page; a
	// bundle as a script, whatever the machine's own table says.
	page, body := fetch(t, h, "GET", "/judge")
	if !strings.Contains(string(body), "v-test") || strings.Contains(string(body), "__TPZ_") || !strings.HasPrefix(page.Header.Get("Content-Type"), "text/html") {
		t.Errorf("page: %q %s", page.Header.Get("Content-Type"), body)
	}
	if js, _ := fetch(t, h, "GET", "/head.js"); !strings.HasPrefix(js.Header.Get("Content-Type"), "text/javascript") {
		t.Errorf("bundle typed %q", js.Header.Get("Content-Type"))
	}
	// Another version's page is another file to a browser that holds this one.
	_, old := fetch(t, h, "GET", "/judge")
	tagged, _ := fetch(t, h, "GET", "/judge")
	if next, b := fetch(t, Handler("v-next", nil), "GET", "/judge", "If-None-Match", tagged.Header.Get("ETag")); next.StatusCode != 200 || bytes.Equal(b, old) {
		t.Errorf("the next version's page: %d", next.StatusCode)
	}
	// What is not a file is not found: no folder is listed.
	for _, target := range []string{"/nothing.js", "/text/", "/text", "/.gitkeep", "/../embed.go"} {
		if resp, _ := fetch(t, h, "GET", target); resp.StatusCode != 404 {
			t.Errorf("%s: %d", target, resp.StatusCode)
		}
	}
}

func TestRelayServesItsFilesTheSameWayAndNothingElse(t *testing.T) {
	var on atomic.Bool
	on.Store(true)
	h := RelayHandler("v-test", on.Load)
	for _, target := range []string{"/", "/results", "/results.js", "/app.css", "/text/en.json", "/text/zh.json"} {
		plain, body := fetch(t, h, "GET", target)
		packed, gz := fetch(t, h, "GET", target, "Accept-Encoding", "gzip")
		if plain.StatusCode != 200 || plain.Header.Get("ETag") == "" || packed.Header.Get("Content-Encoding") != "gzip" || !bytes.Equal(unpack(t, gz), body) {
			t.Fatalf("%s: %d, compressed %v", target, plain.StatusCode, packed.Header)
		}
		if again, _ := fetch(t, h, "GET", target, "If-None-Match", plain.Header.Get("ETag")); again.StatusCode != 304 {
			t.Errorf("%s with its validator: %d", target, again.StatusCode)
		}
		on.Store(false)
		if off, b := fetch(t, h, "GET", target, "Accept-Encoding", "gzip"); off.Header.Get("Content-Encoding") != "" || !bytes.Equal(b, body) {
			t.Errorf("%s with compression off: %v", target, off.Header)
		}
		on.Store(true)
	}
	if _, body := fetch(t, h, "GET", "/"); !strings.Contains(string(body), `name="tpz-mode" content="relay"`) {
		t.Errorf("the relay's page does not say its mode: %s", body)
	}
	// The judging applications are not a relay's to serve (25.8, 25.9).
	for _, target := range []string{"/device.js", "/head.js", "/organizer.js", "/admin", "/judge", "/index.html", "/organizer.html", "/guides.json", "/api/address"} {
		if resp, _ := fetch(t, h, "GET", target); resp.StatusCode != 404 {
			t.Errorf("%s: %d", target, resp.StatusCode)
		}
	}
}
