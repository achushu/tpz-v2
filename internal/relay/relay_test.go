package relay

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tpz/internal/httpgz"
	"tpz/internal/loadtest"
)

// Relay mode (Requirement 25.8–25.13, 25.16; design §10.2, §13 "Public
// feed and relay"): freshness within the limit, the stale banner and
// recovery when the link is cut and restored, restart with the last copy,
// no forwarding path of any kind, and 500 viewers (a load test: run only
// when TPZ_LOAD asks for it).

// fakeFeed stands in for the server's feed listener.
type fakeFeed struct {
	t        *testing.T
	server   *httptest.Server
	revision atomic.Int64
	down     atomic.Bool
	version  atomic.Int64
	// plain has the feed tell the relay not to compress, as the server
	// does when the organizer turned it off; zipped counts the answers the
	// feed itself sent as gzip.
	plain  atomic.Bool
	zipped atomic.Int64
	mu     sync.Mutex
	paths  []string
}

func newFakeFeed(t *testing.T) *fakeFeed {
	f := &fakeFeed{t: t}
	f.revision.Store(7)
	f.version.Store(1)
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.paths = append(f.paths, r.URL.Path)
		f.mu.Unlock()
		if f.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path != "/feed" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer k1" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"the relay key is not valid"}`))
			return
		}
		rev := f.revision.Load()
		w.Header().Set(compressionHeader, map[bool]string{false: "on", true: "off"}[f.plain.Load()])
		if have, _ := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64); have == rev {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		doc := fmt.Sprintf(`{"format":"tpz-feed","format_version":%d,"revision":%d,"generated":"2026-11-08T10:00:00Z","available":true,"competition":{"name":"Cup %d","theme":"red"},"rings":[],"events":[],"recent":[]}`, f.version.Load(), rev, rev)
		if !f.plain.Load() && httpgz.Accepts(r) {
			f.zipped.Add(1)
			httpgz.Write(w, r, http.StatusOK, []byte(doc), httpgz.Pack([]byte(doc), gzip.BestSpeed))
			return
		}
		w.Write([]byte(doc))
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeFeed) hits() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.paths)
}

func newRelay(t *testing.T, f *fakeFeed, interval, stale time.Duration) *Relay {
	cfg := DefaultConfig()
	cfg.Feed, cfg.Key, cfg.Interval, cfg.Stale = f.server.URL+"/feed", "k1", interval, stale
	cfg.Copy = filepath.Join(t.TempDir(), "copy", "relay-feed.json")
	return New(cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Write([]byte("<html>results app</html>"))
			return
		}
		http.NotFound(w, r)
	}))
}

type stateDoc struct {
	Status
	Feed json.RawMessage `json:"feed"`
}

func state(t *testing.T, url string, revision int64) (int, stateDoc) {
	t.Helper()
	resp, err := http.Get(fmt.Sprintf("%s/relay/state?revision=%d", url, revision))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var s stateDoc
	if resp.StatusCode == 200 {
		if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode, s
}

func TestRelayFetchesServesAndStaysFresh(t *testing.T) {
	f := newFakeFeed(t)
	r := newRelay(t, f, 50*time.Millisecond, time.Second)
	web := httptest.NewServer(r.Handler())
	defer web.Close()
	// Nothing yet: the state says so, stale, with no feed.
	if code, s := state(t, web.URL, 0); code != 200 || s.Revision != 0 || !s.Stale || s.Feed != nil {
		t.Fatalf("before any fetch: %d %+v", code, s)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	wait(t, func() bool { return r.Status().Revision == 7 })
	code, s := state(t, web.URL, 0)
	if code != 200 || s.Revision != 7 || s.Stale || !strings.Contains(string(s.Feed), `"Cup 7"`) || s.Fetched == nil {
		t.Fatalf("state %d %+v", code, s)
	}
	// Viewers that hold the revision get "unchanged" (design §10.2).
	if code, _ := state(t, web.URL, 7); code != 304 {
		t.Errorf("unchanged answer: %d", code)
	}
	// A new revision appears within 25.10's limit (5 s; here a few intervals).
	f.revision.Store(8)
	start := time.Now()
	wait(t, func() bool { return r.Status().Revision == 8 })
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %s to follow the feed", time.Since(start))
	}
	// The copy was written before being served, and the relay restarts with it (25.11).
	r2 := newRelay(t, f, time.Hour, time.Second)
	r2.cfg.Copy = r.cfg.Copy
	if err := r2.Load(); err != nil {
		t.Fatal(err)
	}
	if st := r2.Status(); st.Revision != 8 || st.Fetched == nil {
		t.Errorf("restart copy %+v", st)
	}
	web2 := httptest.NewServer(r2.Handler())
	defer web2.Close()
	if code, s := state(t, web2.URL, 0); code != 200 || !strings.Contains(string(s.Feed), `"Cup 8"`) || !s.Stale {
		// Stale: the copy is from before, and nothing has been fetched this run.
		t.Errorf("restarted relay %d %+v", code, s)
	}
	// The relay's page is served at / and the status endpoint answers.
	resp, _ := http.Get(web.URL + "/")
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "results app") {
		t.Errorf("page: %s", body)
	}
	resp, _ = http.Get(web.URL + "/relay/status")
	var st Status
	json.NewDecoder(resp.Body).Decode(&st)
	if st.Revision != 8 || st.IntervalS != 0.05 {
		t.Errorf("status %+v", st)
	}
}

// The relay takes the feed as gzip and sends its state as gzip to a viewer
// that takes it, put together and compressed once for all of them (25.13),
// until the feed's answer says the organizer turned compression off.
func TestRelayStateIsCompressedOnceForItsViewers(t *testing.T) {
	f := newFakeFeed(t)
	r := newRelay(t, f, time.Hour, time.Minute)
	web := httptest.NewServer(r.Handler())
	defer web.Close()
	if err := r.FetchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.zipped.Load() != 1 || r.Status().Revision != 7 || !r.Compress() {
		t.Fatalf("the feed was sent compressed %d times; relay at %d, compressing %v", f.zipped.Load(), r.Status().Revision, r.Compress())
	}
	// A viewer's request as a browser sends it; the body is read as sent.
	raw := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	defer raw.CloseIdleConnections()
	get := func(revision int64, accept string) (code int, zipped bool, vary string, body []byte) {
		t.Helper()
		req, _ := http.NewRequest("GET", fmt.Sprintf("%s/relay/state?revision=%d", web.URL, revision), nil)
		if accept != "" {
			req.Header.Set("Accept-Encoding", accept)
		}
		resp, err := raw.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ = io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Get("Content-Encoding") == "gzip", resp.Header.Get("Vary"), body
	}
	code, zipped, vary, packed := get(0, "gzip, deflate, br")
	if code != 200 || !zipped || vary != "Accept-Encoding" {
		t.Fatalf("to a viewer that takes gzip: %d, compressed %v, vary %q", code, zipped, vary)
	}
	zr, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	unpacked, _ := io.ReadAll(zr)
	code, zipped, _, plain := get(0, "")
	if code != 200 || zipped || !bytes.Equal(plain, unpacked) {
		t.Fatalf("to a viewer that does not: %d, compressed %v, the same %v", code, zipped, bytes.Equal(plain, unpacked))
	}
	var s stateDoc
	if err := json.Unmarshal(plain, &s); err != nil || s.Revision != 7 || s.Stale || s.Fetched == nil || !strings.Contains(string(s.Feed), `"Cup 7"`) {
		t.Fatalf("the state: %v %+v", err, s)
	}
	if code, _, vary, body := get(7, "gzip"); code != 304 || len(body) != 0 || vary != "Accept-Encoding" {
		t.Errorf("unchanged: %d, %d bytes, vary %q", code, len(body), vary)
	}
	// One document for every viewer while the copy and its freshness stand,
	// another once the relay has reached the feed again.
	r.mu.Lock()
	c, st := r.copy, r.status()
	r.mu.Unlock()
	p1, z1, _ := r.stateBody(c, st, true)
	p2, z2, _ := r.stateBody(c, st, true)
	if &p1[0] != &p2[0] || &z1[0] != &z2[0] || !bytes.Equal(p1, plain) {
		t.Error("the state was put together again for the second viewer")
	}
	later := st
	at := st.Contact.Add(2 * time.Second)
	later.Contact = &at
	if p3, _, _ := r.stateBody(c, later, true); &p3[0] == &p1[0] || !strings.Contains(string(p3), `"Cup 7"`) {
		t.Error("the state kept does not follow the relay's status")
	}
	// The organizer turns compression off: the relay learns it with its next
	// fetch, whether or not the feed changed, and sends its state as it is.
	f.plain.Store(true)
	if err := r.FetchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if code, zipped, _, body := get(0, "gzip"); r.Compress() || code != 200 || zipped || !strings.Contains(string(body), `"Cup 7"`) {
		t.Errorf("with compression off: compressing %v, %d, compressed %v", r.Compress(), code, zipped)
	}
	f.plain.Store(false)
	f.revision.Store(8)
	if err := r.FetchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if code, zipped, _, _ := get(7, "gzip"); !r.Compress() || code != 200 || !zipped || f.zipped.Load() != 2 {
		t.Errorf("with compression on again: compressing %v, %d, compressed %v, feed compressed %d times", r.Compress(), code, zipped, f.zipped.Load())
	}
	// Before anything was fetched there is a state with no feed in it.
	empty := newRelay(t, f, time.Hour, time.Minute)
	if b, _, err := empty.stateBody(nil, empty.Status(), false); err != nil || strings.Contains(string(b), `"feed"`) || json.Unmarshal(b, &s) != nil {
		t.Errorf("with no copy: %v %s", err, b)
	}
}

func TestRelayMarksStaleWhenTheFeedIsCutAndRecovers(t *testing.T) {
	f := newFakeFeed(t)
	r := newRelay(t, f, 30*time.Millisecond, 150*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)
	wait(t, func() bool { return r.Status().Revision == 7 })
	// The link is cut: the last copy stays served, marked stale past the threshold (25.11).
	f.down.Store(true)
	wait(t, func() bool { s := r.Status(); return s.Stale && s.LastError != "" && s.Failures > 0 })
	web := httptest.NewServer(r.Handler())
	defer web.Close()
	if code, s := state(t, web.URL, 0); code != 200 || s.Revision != 7 || !s.Stale || !strings.Contains(string(s.Feed), "Cup 7") {
		t.Fatalf("while cut: %d %+v", code, s)
	}
	// Back-off: fewer fetches per second while down than while up.
	before := f.hits()
	time.Sleep(300 * time.Millisecond)
	if n := f.hits() - before; n > 8 {
		t.Errorf("%d fetches in 300 ms while the feed is down; expected back-off", n)
	}
	// The feed returns: the relay resumes by itself and is fresh again.
	f.revision.Store(9)
	f.down.Store(false)
	wait(t, func() bool { s := r.Status(); return s.Revision == 9 && !s.Stale && s.LastError == "" })
}

func TestRelayRefusesANewerFeedFormatAndReportsRefusedKeys(t *testing.T) {
	f := newFakeFeed(t)
	f.version.Store(2)
	r := newRelay(t, f, time.Second, time.Second)
	if err := r.FetchOnce(context.Background()); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Errorf("newer format: %v", err)
	}
	f.version.Store(1)
	r.cfg.Key = "wrong"
	if err := r.FetchOnce(context.Background()); err == nil || !strings.Contains(err.Error(), "401") || r.Status().Revision != 0 {
		t.Errorf("refused key: %v %+v", err, r.Status())
	}
}

func TestRelayHasNoForwardingPath(t *testing.T) {
	f := newFakeFeed(t)
	r := newRelay(t, f, time.Hour, time.Second)
	if err := r.FetchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(r.Handler())
	defer web.Close()
	before := f.hits()
	// Every path a viewer could craft is answered locally: the application's
	// files, the relay's own endpoints, or 404. Nothing reaches the feed.
	for _, p := range []string{"/feed", "/api/time", "/api/results", "/ws", "/admin", "/relay/state?revision=1&url=" + f.server.URL,
		"//" + strings.TrimPrefix(f.server.URL, "http://") + "/feed", "/..%2f..%2ffeed", "/relay/../feed", "/proxy?u=" + f.server.URL} {
		resp, err := http.Get(web.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if !strings.HasPrefix(p, "/relay/state") && resp.StatusCode != 404 && !(p == "/feed" && resp.StatusCode == 404) {
			t.Errorf("%s answered %d, want 404", p, resp.StatusCode)
		}
	}
	// Proxy-style requests (absolute URIs, CONNECT) get nothing either.
	for _, raw := range []string{
		"GET " + f.server.URL + "/feed HTTP/1.1\r\nHost: " + strings.TrimPrefix(f.server.URL, "http://") + "\r\nConnection: close\r\n\r\n",
		"CONNECT " + strings.TrimPrefix(f.server.URL, "http://") + " HTTP/1.1\r\nHost: " + strings.TrimPrefix(f.server.URL, "http://") + "\r\nConnection: close\r\n\r\n",
	} {
		conn, err := net.Dial("tcp", strings.TrimPrefix(web.URL, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		conn.Write([]byte(raw))
		reply, _ := io.ReadAll(conn)
		conn.Close()
		if !strings.Contains(string(reply), " 404 ") && !strings.Contains(string(reply), " 400 ") {
			t.Errorf("proxy-style request answered: %q", firstLine(string(reply)))
		}
	}
	if f.hits() != before {
		t.Errorf("the feed saw %d requests from the relay's viewers", f.hits()-before)
	}
}

func firstLine(s string) string {
	if i := strings.Index(s, "\n"); i >= 0 {
		return s[:i]
	}
	return s
}

func TestRelayServesFiveHundredViewers(t *testing.T) {
	loadtest.Only(t)
	f := newFakeFeed(t)
	r := newRelay(t, f, time.Hour, time.Hour)
	if err := r.FetchOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(r.Handler())
	defer web.Close()
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 600, MaxConnsPerHost: 0}, Timeout: 10 * time.Second}
	// On a busy machine the system refuses some connections of such a burst
	// before the relay sees them. A browser asks again, and so does this, for
	// a connection that could not be made only: a request the relay took and
	// did not answer is a failure.
	var redials atomic.Int64
	get := func(url string) (*http.Response, error) {
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			resp, err := client.Get(url)
			var op *net.OpError
			if err == nil || !errors.As(err, &op) || op.Op != "dial" || time.Now().After(deadline) {
				return resp, err
			}
			redials.Add(1)
		}
	}
	const viewers = 500
	var wg sync.WaitGroup
	var failures atomic.Int64
	var full, unchanged atomic.Int64
	start := time.Now()
	var firstErr atomic.Value
	for i := 0; i < viewers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			time.Sleep(time.Duration(i) * 400 * time.Microsecond) // viewers arrive over 200 ms
			rev := int64(0)
			for n := 0; n < 5; n++ {
				resp, err := get(fmt.Sprintf("%s/relay/state?revision=%d", web.URL, rev))
				if err != nil {
					firstErr.CompareAndSwap(nil, err.Error())
					failures.Add(1)
					return
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				switch resp.StatusCode {
				case 200:
					var s stateDoc
					json.Unmarshal(body, &s)
					rev = s.Revision
					full.Add(1)
				case 304:
					unchanged.Add(1)
				default:
					failures.Add(1)
				}
			}
		}(i)
	}
	wg.Wait()
	elapsed := time.Since(start)
	if failures.Load() != 0 || full.Load() != viewers || unchanged.Load() != 4*viewers {
		t.Errorf("failures %d full %d unchanged %d (first error: %v)", failures.Load(), full.Load(), unchanged.Load(), firstErr.Load())
	}
	if elapsed > 15*time.Second {
		t.Errorf("%d viewers took %s", viewers, elapsed)
	}
	t.Logf("%d viewers, %d requests in %s, %d connections made again", viewers, 5*viewers, elapsed, redials.Load())
}

func TestConfigDefaultsFileAndValidation(t *testing.T) {
	cfg, err := LoadConfig(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil || cfg.Interval != 2*time.Second || cfg.Stale != 30*time.Second || cfg.Listen != ":8082" || cfg.Copy != "relay-feed.json" {
		t.Fatalf("defaults %+v %v", cfg, err)
	}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "feed address") {
		t.Errorf("validate without a feed: %v", err)
	}
	p := filepath.Join(t.TempDir(), "relay.yaml")
	os.WriteFile(p, []byte("feed: http://10.0.0.5:8081/feed\nkey: rk_abc\ninterval: 5s\nlisten: 192.168.1.20:80\n"), 0o644)
	cfg, err = LoadConfig(p)
	if err != nil || cfg.Feed != "http://10.0.0.5:8081/feed" || cfg.Key != "rk_abc" || cfg.Interval != 5*time.Second || cfg.Stale != 30*time.Second || cfg.Listen != "192.168.1.20:80" {
		t.Fatalf("from file %+v %v", cfg, err)
	}
	if err := cfg.Validate(); err != nil {
		t.Error(err)
	}
	cfg.Feed = "10.0.0.5/feed"
	if err := cfg.Validate(); err == nil {
		t.Error("accepted a feed address without a scheme")
	}
}

func wait(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}
