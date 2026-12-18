// Package web embeds the built client applications (stack.md S5) and serves
// them. The sources are the TypeScript under this directory; `node build.mjs`
// (or `go generate ./web`) writes the bundles to dist/, which this package
// embeds so that one binary serves everything (1.1, C1).
package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"tpz/internal/httpgz"
)

//go:generate node build.mjs

//go:embed all:dist
var dist embed.FS

// Routes maps application paths to the page that serves them. Every device
// application is a page that says hello and renders for the seat the device
// holds now (4.8, 20.10); the display takes its ring from the path.
var Routes = map[string]string{
	"/":           "index.html",
	"/join":       "index.html",
	"/judge":      "index.html",
	"/timekeeper": "index.html",
	"/head":       "head.html",
	"/display":    "display.html",
	"/admin":      "organizer.html",
	"/results":    "results.html",
}

// Handler serves the applications: a page for each route and the bundles,
// stylesheets and text catalogs beside them.
// The pages carry the server's version in a meta tag, which the
// applications report in their health figures (19.2).
//
// Every file is served with a validator made from its content, so a browser
// that holds it is told so and downloads nothing, and as gzip to a browser
// that takes it while compress answers true (nil: always), which is the
// organizer's setting (22.1, 22.2).
func Handler(version string, compress func() bool) http.Handler {
	s := newSite(version, "server", compress)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path)
		page := Routes[p]
		if page == "" && strings.HasPrefix(p, "/display/") {
			page = "display.html"
		}
		if page != "" {
			// Served by name: "/" is not a file, and a device's page is the
			// same file at several addresses.
			if !s.serve(w, r, page) {
				http.Error(w, notBuilt, http.StatusNotFound)
			}
			return
		}
		if !s.serve(w, r, strings.TrimPrefix(p, "/")) {
			http.NotFound(w, r)
		}
	})
}

const notBuilt = "the client applications are not built into this binary; run node build.mjs in web/"

// stamp fills a page's version and mode meta tags.
func stamp(page []byte, version, mode string) []byte {
	page = bytes.ReplaceAll(page, []byte("__TPZ_VERSION__"), []byte(version))
	return bytes.ReplaceAll(page, []byte("__TPZ_MODE__"), []byte(mode))
}

// relayFiles are the only files a relay serves beside its page: the public
// results application, the stylesheet and the text catalogs (25.12).
var relayFiles = map[string]bool{"/results.js": true, "/results.js.map": true, "/app.css": true, "/text/en.json": true, "/text/zh.json": true}

// RelayHandler serves the public results application in relay mode
// (design §10.2): the results page at / and /results, its files, and
// nothing else — every other path is 404, so no request can reach anything
// beyond the embedded files (25.9). The files are served as Handler serves
// them; compress is what the relay was last told with the feed.
func RelayHandler(version string, compress func() bool) http.Handler {
	s := newSite(version, "relay", compress)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path)
		if p == "/" || p == "/results" {
			if !s.serve(w, r, "results.html") {
				http.Error(w, notBuilt, http.StatusNotFound)
			}
			return
		}
		if !relayFiles[p] || !s.serve(w, r, strings.TrimPrefix(p, "/")) {
			http.NotFound(w, r)
		}
	})
}

// site is the built files as one program serves them. A file is read, and
// its validator worked out, when it is first asked for, and compressed when
// it is first asked for compressed: once each, however many devices ask.
type site struct {
	files    fs.FS
	version  string
	mode     string
	compress func() bool
	held     map[string]*file // by name in dist; not changed after newSite
}

type file struct {
	load   sync.Once
	body   []byte
	kind   string // the content type
	text   bool   // of a kind that is worth compressing
	etag   string // of the body as it is; the compressed form's adds "-gz"
	pack   sync.Once
	packed []byte // nil when compressing gains nothing
}

// kinds are the content types of the files the build writes. They are named
// here because the table the standard library reads on Windows is the
// machine's registry, which another program may have changed.
var kinds = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".json": "application/json",
	".map":  "application/json",
	".svg":  "image/svg+xml",
	".txt":  "text/plain; charset=utf-8",
}

func newSite(version, mode string, compress func() bool) *site {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	s := &site{files: files, version: version, mode: mode, compress: compress, held: map[string]*file{}}
	// Only the names: nothing is read until it is asked for.
	fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasPrefix(path.Base(name), ".") {
			s.held[name] = &file{}
		}
		return nil
	})
	return s
}

// serve answers a request with the file of this name, and reports whether
// there is one.
func (s *site) serve(w http.ResponseWriter, r *http.Request, name string) bool {
	f := s.held[name]
	if f == nil {
		return false
	}
	f.load.Do(func() {
		b, err := fs.ReadFile(s.files, name)
		if err != nil {
			return
		}
		ext := path.Ext(name)
		if ext == ".html" {
			b = stamp(b, s.version, s.mode)
		}
		if f.kind, f.text = kinds[ext], kinds[ext] != ""; !f.text {
			if f.kind = mime.TypeByExtension(ext); f.kind == "" {
				f.kind = http.DetectContentType(b)
			}
		}
		sum := sha256.Sum256(b)
		f.body, f.etag = b, hex.EncodeToString(sum[:12])
	})
	if f.etag == "" {
		return false
	}
	h := w.Header()
	// A browser asks each time whether what it holds is current, so that an
	// update reaches it (1.9), and the validator makes the answer a short one.
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Type", f.kind)
	body, etag := f.body, f.etag
	if f.text {
		httpgz.Vary(w)
		// A part of a file is asked for of the file as it is.
		if (s.compress == nil || s.compress()) && httpgz.Accepts(r) && r.Header.Get("Range") == "" {
			f.pack.Do(func() {
				if p := httpgz.Pack(f.body, gzip.BestCompression); len(p) < len(f.body) {
					f.packed = p
				}
			})
			if f.packed != nil {
				body, etag = f.packed, f.etag+"-gz"
				h.Set("Content-Encoding", "gzip")
				h.Set("Content-Length", strconv.Itoa(len(body)))
			}
		}
	}
	h.Set("ETag", `"`+etag+`"`)
	// ServeContent answers "not modified" to a request that names the
	// validator, and a request for the headers or for a part.
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	return true
}
