package gateway

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"tpz/internal/domain"
	"tpz/internal/feed"
	"tpz/internal/relay"
)

// What the server sends compressed (22.1, 25.13), each under the organizer's
// setting, on unless turned off: a device's connection, and the feed, whose
// revision moves only when what the public sees does (25.7).

// offered is a client that offers per-message compression, as a browser does.
var offered = &websocket.DialOptions{CompressionMode: websocket.CompressionNoContextTakeover}

func TestConnectionsAreCompressedWhileTheSettingIsOn(t *testing.T) {
	ts := newTestServer(t)
	token := ts.organizerToken()
	manage := func(c *client) domain.ManageView {
		t.Helper()
		c.helloSession(token)
		c.subscribe(ViewManage)
		var v domain.ManageView
		c.view(ViewManage, &v)
		if v.Competition == nil || v.Competition.Name != "Lakeside Open" || len(v.Competitors) == 0 {
			t.Fatalf("the manage view did not arrive whole: %+v", v.Competition)
		}
		return v
	}
	// On by default: agreed with a client that offers it, and the largest
	// view arrives whole over it.
	first, ext := dialWith(t, ts, offered)
	if !ts.g.Compression().WebSocket || !strings.Contains(ext, "permessage-deflate") {
		t.Fatalf("with nothing set: %+v, extensions %q", ts.g.Compression(), ext)
	}
	manage(first)
	// A client that does not offer it is served as before.
	plain, ext := dialWith(t, ts, nil)
	if ext != "" {
		t.Errorf("a client that offered nothing agreed %q", ext)
	}
	manage(plain)
	// Turned off: the next connection is not compressed, and the one made
	// before goes on as it was, still served.
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingCompressWebSocket: false}})
	if ts.g.Compression().WebSocket {
		t.Fatal("the setting was not taken up")
	}
	second, ext := dialWith(t, ts, offered)
	if ext != "" {
		t.Errorf("with the setting off: extensions %q", ext)
	}
	if v := manage(second); v.Competition.Settings[domain.SettingCompressWebSocket] != false {
		t.Errorf("the organizer is not shown the setting: %v", v.Competition.Settings)
	}
	first.waitView(ViewManage, func(data json.RawMessage) bool {
		var v domain.ManageView
		return json.Unmarshal(data, &v) == nil && v.Competition != nil && v.Competition.Settings[domain.SettingCompressWebSocket] == false
	})
	// Back to the default by removing the setting.
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingCompressWebSocket: nil}})
	if _, ext := dialWith(t, ts, offered); !strings.Contains(ext, "permessage-deflate") {
		t.Errorf("with the setting removed: extensions %q", ext)
	}
}

func TestFeedIsUnchangedUntilWhatThePublicSeesChanges(t *testing.T) {
	ts := newTestServer(t)
	ts.g.mu.Lock()
	ts.g.feedLimiter = feed.NewLimiter(1000, 1000) // the limit is another test's
	ts.g.mu.Unlock()
	feedSrv := httptest.NewServer(ts.g.FeedHandler())
	defer feedSrv.Close()
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	var issued struct{ ID, Key string }
	if code := org.postJSON("/api/feed/keys", map[string]string{"name": "phones"}, &issued); code != 200 {
		t.Fatalf("issue %d", code)
	}
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingPublicFeed: true}})
	// The body is read as it was sent: this client unpacks nothing by itself.
	raw := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	defer raw.CloseIdleConnections()
	type answer struct {
		code        int
		revision    int64
		gzip        bool
		compression string
		sent        int
		body        []byte // unpacked
		doc         domain.ResultsView
	}
	get := func(have int64, accept string) answer {
		t.Helper()
		req, _ := http.NewRequest("GET", feedSrv.URL+"/feed?revision="+strconv.FormatInt(have, 10), nil)
		req.Header.Set("Authorization", "Bearer "+issued.Key)
		if accept != "" {
			req.Header.Set("Accept-Encoding", accept)
		}
		resp, err := raw.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		a := answer{code: resp.StatusCode, gzip: resp.Header.Get("Content-Encoding") == "gzip", compression: resp.Header.Get(CompressionHeader), sent: len(b)}
		a.revision, _ = strconv.ParseInt(resp.Header.Get("X-Feed-Revision"), 10, 64)
		if a.gzip {
			zr, err := gzip.NewReader(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			b, _ = io.ReadAll(zr)
		}
		if a.body = b; a.code == 200 {
			if err := json.Unmarshal(b, &a.doc); err != nil {
				t.Fatalf("the feed is not readable: %v (%s)", err, b)
			}
		}
		return a
	}
	behind := func() int64 {
		t.Helper()
		var keys struct{ Keys []RelayStatus }
		if code := org.getJSON("/api/feed/keys", &keys); code != 200 || len(keys.Keys) != 1 {
			t.Fatalf("keys %d %+v", code, keys)
		}
		return keys.Keys[0].Behind
	}

	// The feed, compressed for a relay that takes it and as it is for one
	// that does not, is one document under one revision.
	first := get(0, "gzip")
	if first.code != 200 || !first.gzip || first.compression != "on" || first.revision == 0 || first.doc.Revision != first.revision || first.sent >= len(first.body) {
		t.Fatalf("the feed: %+v", first)
	}
	if same := get(0, ""); same.code != 200 || same.gzip || !bytes.Equal(same.body, first.body) {
		t.Errorf("the feed as it is: %d, compressed %v, the same %v", same.code, same.gzip, bytes.Equal(same.body, first.body))
	}
	if a := get(first.revision, "gzip"); a.code != 304 || a.sent != 0 {
		t.Errorf("unchanged: %d, %d bytes", a.code, a.sent)
	}
	// Commands that change nothing the public sees: a setting, the ring
	// moving to its first routine's scores, one judge's score. The revision
	// stays, a relay that holds it is told "unchanged", and one that holds
	// nothing gets the very same document. The relay's record still follows
	// the log (25.14).
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingAllAroundMinimum: 3.0}})
	next := domain.RingNext{}
	next.Ring = ts.ring
	ts.Do(ts.headActor(), &next)
	moved := get(first.revision, "gzip")
	if moved.code != 200 || moved.revision <= first.revision {
		t.Fatalf("after the ring moved on: %d, revision %d after %d", moved.code, moved.revision, first.revision)
	}
	ts.Do(organizer, &domain.ScoreSubmit{Entry: ts.entries[0], Panel: "score", Position: "1", Value: "8.50"})
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingJoinCode: "4242"}})
	if a := get(moved.revision, "gzip"); a.code != 304 || a.revision != moved.revision {
		t.Errorf("after commands the public sees nothing of: %d, revision %d, was %d", a.code, a.revision, moved.revision)
	}
	if a := get(0, "gzip"); a.code != 200 || a.revision != moved.revision || !bytes.Equal(a.body, moved.body) {
		t.Errorf("the document was built again: %d, revision %d, was %d", a.code, a.revision, moved.revision)
	}
	if n := behind(); n != 0 {
		t.Errorf("a relay that holds the feed as it stands is shown %d behind", n)
	}
	// A result published is a new revision, named by the document.
	for i, v := range []string{"8.50", "8.50", "8.50", "9.00"} {
		ts.Do(organizer, &domain.ScoreSubmit{Entry: ts.entries[0], Panel: "score", Position: itoa(int64(i + 2)), Value: v})
	}
	ts.publishCurrent(ts.entries[0])
	published := get(moved.revision, "gzip")
	if published.code != 200 || published.revision <= moved.revision || published.doc.Revision != published.revision || len(published.doc.Recent) != 1 {
		t.Fatalf("after a result: %d, revision %d after %d, %d recent", published.code, published.revision, moved.revision, len(published.doc.Recent))
	}
	// Turned off by the organizer: sent as it is, the relay told so, and the
	// revision is not moved by it.
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingCompressRelay: false}})
	if a := get(published.revision, "gzip"); a.code != 304 || a.compression != "off" {
		t.Errorf("with compression off, unchanged: %d, told %q", a.code, a.compression)
	}
	if a := get(0, "gzip"); a.code != 200 || a.gzip || a.compression != "off" || !bytes.Equal(a.body, published.body) {
		t.Errorf("with compression off: %d, compressed %v, told %q", a.code, a.gzip, a.compression)
	}
	// A relay itself: it is told with what it fetches, changed or not, and
	// reads the feed compressed as it reads it plain.
	rl := relay.New(relay.Config{Feed: feedSrv.URL + "/feed", Key: issued.Key, Copy: filepath.Join(t.TempDir(), "copy.json")}, nil)
	if err := rl.FetchOnce(ctx); err != nil || rl.Compress() || rl.Status().Revision != published.revision {
		t.Fatalf("a relay with compression off: %v, compressing %v, revision %d", err, rl.Compress(), rl.Status().Revision)
	}
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingCompressRelay: true}})
	if err := rl.FetchOnce(ctx); err != nil || !rl.Compress() {
		t.Errorf("a relay told to compress with an unchanged feed: %v, compressing %v", err, rl.Compress())
	}
	fresh := relay.New(relay.Config{Feed: feedSrv.URL + "/feed", Key: issued.Key, Copy: filepath.Join(t.TempDir(), "copy.json")}, nil)
	if err := fresh.FetchOnce(ctx); err != nil || !fresh.Compress() || fresh.Status().Revision != published.revision {
		t.Errorf("a relay fetching the compressed feed: %v, compressing %v, revision %d", err, fresh.Compress(), fresh.Status().Revision)
	}
}
