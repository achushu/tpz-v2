package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The text-safety and old-device review's automatable part (task 49; 20.5,
// 20.9, D16): both catalogs hold the same keys with the same placeholders
// and no empty text, every literal key the applications use exists, and the
// built bundles and the stylesheet use nothing newer than Chrome 88. The run on the
// baseline Chromebook and the Chinese reader's review are recorded in
// tasks.md, not here.

func catalog(t *testing.T, lang string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("text", lang+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s: %v", lang, err)
	}
	return m
}

var placeholder = regexp.MustCompile(`\{[a-z_]+\}`)

func TestCatalogsAreCompleteAndAgree(t *testing.T) {
	en, zh := catalog(t, "en"), catalog(t, "zh")
	for k, v := range en {
		if strings.TrimSpace(v) == "" {
			t.Errorf("en %s is empty", k)
		}
		zv, ok := zh[k]
		if !ok {
			t.Errorf("zh lacks %s", k)
			continue
		}
		if strings.TrimSpace(zv) == "" {
			t.Errorf("zh %s is empty", k)
		}
		pe, pz := placeholder.FindAllString(v, -1), placeholder.FindAllString(zv, -1)
		sort.Strings(pe)
		sort.Strings(pz)
		if strings.Join(pe, " ") != strings.Join(pz, " ") {
			t.Errorf("%s: placeholders differ: en %v zh %v", k, pe, pz)
		}
	}
	for k := range zh {
		if _, ok := en[k]; !ok {
			t.Errorf("en lacks %s", k)
		}
	}
	// The product's name is not translated (20.5): it reads the same in
	// every language.
	if en["app.title"] != "Ten Point Zero" || zh["app.title"] != en["app.title"] {
		t.Errorf("app.title is the product's name in every language: en %q, zh %q", en["app.title"], zh["app.title"])
	}
}

// literalKey matches a complete key passed to t(); keys built from a prefix
// are checked by prefix: at least one catalog key must start with it.
var (
	literalKey = regexp.MustCompile(`\bt\('([a-z0-9_.:-]+)'\s*[,)]`)
	prefixKey  = regexp.MustCompile(`\bt\('([a-z0-9_.:-]+\.)'\s*\+`)
)

func TestEveryKeyTheApplicationsUseExists(t *testing.T) {
	en := catalog(t, "en")
	prefixes := map[string]bool{}
	missing := map[string]string{}
	for _, dir := range []string{"apps", "shared", "sync"} {
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !(strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".tsx")) {
				return err
			}
			src, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, m := range literalKey.FindAllStringSubmatch(string(src), -1) {
				if _, ok := en[m[1]]; !ok {
					missing[m[1]] = p
				}
			}
			for _, m := range prefixKey.FindAllStringSubmatch(string(src), -1) {
				prefixes[m[1]] = true
			}
			return nil
		})
	}
	for k, p := range missing {
		t.Errorf("%s uses %q, which the catalog lacks", p, k)
	}
	for prefix := range prefixes {
		found := false
		for k := range en {
			if strings.HasPrefix(k, prefix) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no catalog key starts with %q", prefix)
		}
	}
}

// Browser features that arrived after Chrome 88 (D16: the lowest version on
// the competition's Chromebooks). A bundle that uses one needs a guard or
// another way. The first line holds what arrived in Chrome 89 to 92, which
// the baseline allowed until it was lowered from 92.
var afterChrome88 = []string{
	".at(", "crypto.randomUUID(", "navigator.userAgentData", "navigator.share(", "navigator.canShare(", "measureUserAgentSpecificMemory(",
	"structuredClone(", ".findLast(", ".findLastIndex(", "Object.hasOwn(", ".toSorted(", ".toReversed(", ".toSpliced(", ".with(",
	"AbortSignal.timeout(", "AbortSignal.abort(", "Array.fromAsync(", ".groupBy(", "Promise.withResolvers(", "URL.canParse(",
	"Intl.NumberFormat.prototype.formatRange", "showOpenFilePicker(", "scheduler.postTask(", "reportError(",
}

// A listener removed by an abort signal needs Chrome 90; a fetch's signal is
// as old as fetch, so only the listener form is looked for.
var listenerSignal = regexp.MustCompile(`addEventListener\([^(){}]*\{[^{}]*\bsignal\b`)

// CSS that arrived after Chrome 88. An older browser drops the declaration
// without complaint, so a layout that depends on one breaks silently there.
// Chrome 89 to 92 first, then later arrivals.
var cssAfterChrome88 = []*regexp.Regexp{
	regexp.MustCompile(`overflow(-[xy])?\s*:\s*clip\b`), regexp.MustCompile(`overflow-clip-margin`),
	regexp.MustCompile(`text-decoration-thickness`), regexp.MustCompile(`border-(start|end)-(start|end)-radius`),
	regexp.MustCompile(`forced-colors`), regexp.MustCompile(`@counter-style`), regexp.MustCompile(`size-adjust`),
	regexp.MustCompile(`accent-color`), regexp.MustCompile(`scrollbar-gutter`), regexp.MustCompile(`@layer\b`),
	regexp.MustCompile(`@container\b`), regexp.MustCompile(`:has\(`), regexp.MustCompile(`\d[sld]v[hw]\b`),
	regexp.MustCompile(`color-mix\(`), regexp.MustCompile(`oklch\(|oklab\(`), regexp.MustCompile(`light-dark\(`),
	regexp.MustCompile(`text-wrap\s*:`), regexp.MustCompile(`\bsubgrid\b`), regexp.MustCompile(`(^|[;{\s])(translate|rotate|scale)\s*:`),
	regexp.MustCompile(`@media[^{]*[<>]=?`), regexp.MustCompile(`:modal\b|:user-(in)?valid\b`),
	regexp.MustCompile(`@starting-style|@scope\b|anchor-name|view-transition`),
}

// TestBaselineChecksCatchWhatTheyNameFor: the patterns above find the
// features they are there for, and pass what the applications do use.
func TestBaselineChecksCatchWhatTheyNameFor(t *testing.T) {
	css := func(line string) bool {
		for _, re := range cssAfterChrome88 {
			if re.MatchString(line) {
				return true
			}
		}
		return false
	}
	for _, line := range []string{
		".a { overflow: clip; }", ".a{overflow-x:clip}", "a { text-decoration-thickness: 2px; }", ".a { height: 100dvh; }",
		".a:has(.b) { color: red; }", "@media (width >= 900px) { .a { color: red; } }", ".a { translate: 10px; }", "input { accent-color: red; }",
	} {
		if !css(line) {
			t.Errorf("the stylesheet check passes %q", line)
		}
	}
	for _, line := range []string{
		".a { position: fixed; inset: 0; overflow: hidden; }", ".a { display: flex; gap: 6px 18px; transform: scale(.98); }",
		"@media (orientation: landscape) and (min-width: 900px) { .a { flex: 1; } }", ".a { height: 100vh; font-size: 2.2vw; overflow-wrap: anywhere; }",
	} {
		if css(line) {
			t.Errorf("the stylesheet check refuses %q, which Chrome 88 has", line)
		}
	}
	if !listenerSignal.MatchString(`window.addEventListener("resize",f,{signal:c.signal})`) {
		t.Error("the listener check passes a listener with an abort signal")
	}
	if listenerSignal.MatchString(`fetch(u,{signal:c.signal});window.addEventListener("resize",f,{passive:true})`) {
		t.Error("the listener check refuses a fetch's signal")
	}
}

// TestStylesStayWithinChrome88 (20.9, D16): the stylesheets use no CSS newer
// than the baseline.
func TestStylesStayWithinChrome88(t *testing.T) {
	entries, err := os.ReadDir("styles")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".css") {
			continue
		}
		b, err := os.ReadFile(filepath.Join("styles", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for n, line := range strings.Split(string(b), "\n") {
			for _, re := range cssAfterChrome88 {
				if m := re.FindString(line); m != "" {
					t.Errorf("styles/%s:%d uses %q, which Chrome 88 lacks", e.Name(), n+1, strings.TrimSpace(m))
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no stylesheet in styles")
	}
}

func TestBundlesStayWithinChrome88(t *testing.T) {
	entries, err := os.ReadDir("dist")
	if err != nil {
		t.Skip("no dist: run node build.mjs")
	}
	checked := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".js") {
			continue
		}
		b, err := os.ReadFile(filepath.Join("dist", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		checked++
		src := string(b)
		for _, api := range afterChrome88 {
			if i := strings.Index(src, api); i >= 0 {
				from := i - 40
				if from < 0 {
					from = 0
				}
				t.Errorf("%s uses %s, which Chrome 88 lacks: …%s…", e.Name(), api, src[from:i+len(api)])
			}
		}
		if m := listenerSignal.FindString(src); m != "" {
			t.Errorf("%s removes a listener by an abort signal, which Chrome 88 lacks: %s", e.Name(), m)
		}
		// ES2020 output: no class fields, no top-level await, no ?? =.
		for _, syntax := range []string{"??=", "||=", "&&=", "#private"} {
			if strings.Contains(src, syntax) {
				t.Errorf("%s contains %s, which is newer than ES2020", e.Name(), syntax)
			}
		}
	}
	if checked == 0 {
		t.Skip("no bundles in dist")
	}
}
