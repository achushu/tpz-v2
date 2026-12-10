// Package web embeds the built client applications (stack.md S5) and serves
// them. The sources are the TypeScript under this directory; `node build.mjs`
// (or `go generate ./web`) writes the bundles to dist/, which this package
// embeds so that one binary serves everything (1.1, C1).
package web

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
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
func Handler(version string) http.Handler {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	static := http.FileServer(http.FS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path)
		page := Routes[p]
		if page == "" && strings.HasPrefix(p, "/display/") {
			page = "display.html"
		}
		if page != "" {
			w.Header().Set("Cache-Control", "no-cache")
			// Served directly: the file server would redirect index.html
			// to "/" and loop.
			b, err := fs.ReadFile(files, page)
			if err != nil {
				http.Error(w, "the client applications are not built into this binary; run node build.mjs in web/", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(stamp(b, version, "server"))
			return
		}
		if strings.HasSuffix(p, ".json") || strings.HasSuffix(p, ".js") || strings.HasSuffix(p, ".css") {
			w.Header().Set("Cache-Control", "no-cache")
		}
		static.ServeHTTP(w, r)
	})
}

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
// beyond the embedded files (25.9).
func RelayHandler(version string) http.Handler {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	static := http.FileServer(http.FS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path)
		if p == "/" || p == "/results" {
			b, err := fs.ReadFile(files, "results.html")
			if err != nil {
				http.Error(w, "the client applications are not built into this binary; run node build.mjs in web/", http.StatusNotFound)
				return
			}
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(stamp(b, version, "relay"))
			return
		}
		if !relayFiles[p] {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	})
}
