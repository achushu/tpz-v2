package relay

import (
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
	mu       sync.Mutex
	paths    []string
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
		if have, _ := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64); have == rev {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"format":"tpz-feed","format_version":%d,"revision":%d,"generated":"2026-11-08T10:00:00Z","available":true,"competition":{"name":"Cup %d","theme":"red"},"rings":[],"events":[],"recent":[]}`, f.version.Load(), rev, rev)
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
