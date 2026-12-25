package gateway

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/engine"
	"tpz/internal/feed"
	"tpz/internal/store"
)

// Results and the public feed (Requirements 15, 24, 25): the results view
// for the organizer and, when public, for anyone (15.4, 15.7); the exports
// (15.5, 15.6, 24.8); the venue board (14.7); the feed's keys, revisions,
// rate limit and relay records (25.5–25.7, 25.14).

func (ts *testServer) headActor() store.Actor {
	return store.Actor{Kind: store.ActorSeat, ID: ts.seats["Head judge"].ID}
}

// publishCurrent scores the ring's current entry on every position's
// behalf (11.9) and publishes it.
func (ts *testServer) publishCurrent(entry string, values ...string) {
	ts.t.Helper()
	for i, v := range values {
		ts.Do(organizer, &domain.ScoreSubmit{Entry: entry, Panel: "score", Position: itoa(int64(i + 1)), Value: v})
	}
	_, err := ts.Model.Do(ctx, ts.Store, ts.Request(ts.headActor()), &domain.Publish{Entry: entry, At: domain.Instant{Run: "r", Mono: time.Second, Wall: time.Now()}})
	rej, ok := domain.IsRejection(err)
	if !ok || rej.Code != domain.CodeConfirmation {
		ts.t.Fatalf("publish without confirmation: %v", err)
	}
	conf := rej.Details.(*domain.Confirmation)
	ts.Do(ts.headActor(), &domain.Publish{Entry: entry, Result: conf.Result, Confirm: domain.Confirmed, At: domain.Instant{Run: "r", Mono: 2 * time.Second, Wall: time.Now()}})
}

func TestResultsViewPublicAndOrganizer(t *testing.T) {
	ts := newTestServer(t)
	next := domain.RingNext{}
	next.Ring = ts.ring
	ts.Do(ts.headActor(), &next)
	ts.publishCurrent(ts.entries[0], "8.00", "8.50", "8.50", "8.50", "9.00")

	// The public application connects without identity (15.7); while results
	// are not public it gets an unavailable view and nothing else.
	pub := dial(t, ts)
	pub.send(Inbound{Type: MsgHello, Public: true})
	if m := pub.expect(MsgWelcome); m.Actor == nil || m.Actor.ID != "public" {
		t.Fatalf("welcome %+v", m)
	}
	pub.subscribe(ViewResults)
	var rv domain.ResultsView
	pub.view(ViewResults, &rv)
	if rv.Available || len(rv.Events) != 0 {
		t.Fatalf("public view while private: %+v", rv)
	}
	// The organizer's copy carries everything, including the on-behalf marks.
	org := dial(t, ts)
	org.helloSession(ts.organizerToken())
	org.subscribe(ViewResults)
	org.view(ViewResults, &rv)
	if !rv.Available || !rv.Organizer || len(rv.Events) != 1 || len(rv.Events[0].Ranked) != 1 || !rv.Events[0].Ranked[0].OnBehalf || rv.Events[0].Ranked[0].TieValues == nil || rv.Public == nil {
		t.Fatalf("organizer view %+v", rv)
	}
	// Made public, the view fills in live for the waiting public client (15.4).
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingPublicResults: true, domain.SettingPublicNameFormat: domain.NameFirstInitial}})
	pub.waitView(ViewResults, func(d json.RawMessage) bool { return strings.Contains(string(d), `"available":true`) })
	rv = domain.ResultsView{}
	pub.view(ViewResults, &rv)
	s := rv.Events[0].Ranked[0]
	if rv.Organizer || s.Competitor.Name != "Competitor 0." || s.OnBehalf || s.TieValues != nil || rv.Public != nil || len(rv.Events[0].Unranked) != 2 {
		t.Fatalf("public view %+v %+v", rv, s)
	}
	// A manual tie resolution is the organizer's command; a device may not.
	d := dial(t, ts)
	d.hello("Tablet")
	if ans := d.command("tie.resolve", domain.ScopeEvent+rv.Events[0].Event.ID, map[string]any{"scope": domain.ScopeEvent + rv.Events[0].Event.ID, "entries": ts.entries[:2], "reason": "x"}); ans.Accepted || ans.Code != "not-entitled" {
		t.Errorf("device resolved a tie: %+v", ans)
	}
	// The venue board needs no identity and lists every ring (14.7).
	disp := dial(t, ts)
	disp.send(Inbound{Type: MsgHello, Display: "venue"})
	disp.expect(MsgWelcome)
	disp.subscribe(ViewVenue)
	var vv domain.VenueView
	disp.view(ViewVenue, &vv)
	if vv.Competition != "Lakeside Open" || len(vv.Rings) != 1 || vv.Rings[0].Published != 1 || vv.Rings[0].Total != 3 || len(vv.Recent) != 1 {
		t.Errorf("venue %+v", vv)
	}
}

func TestResultsExportsAndRoutineDetail(t *testing.T) {
	ts := newTestServer(t)
	next := domain.RingNext{}
	next.Ring = ts.ring
	ts.Do(ts.headActor(), &next)
	ts.publishCurrent(ts.entries[0], "8.00", "8.50", "8.50", "8.50", "9.00")
	anon := &httpClient{t: t, base: ts.http.URL}
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	// Private: the organizer exports; the public is refused (15.7).
	if code, _ := anon.do("GET", "/api/results.csv", ""); code != 403 {
		t.Errorf("public export while private: %d", code)
	}
	code, body := org.do("GET", "/api/results.csv?detail=1", "")
	if code != 200 || !strings.Contains(string(body), "Competitor 0") || !strings.Contains(string(body), "on behalf, by organizer") || !strings.Contains(string(body), "unranked") {
		t.Errorf("organizer export %d %s", code, body)
	}
	if code, body := org.do("GET", "/api/results.csv?event=nope", ""); code != 200 || strings.Count(string(body), "\n") != 1 {
		t.Errorf("unknown event export %d %s", code, body)
	}
	if code, body := org.do("GET", "/api/all-around.csv", ""); code != 200 || !strings.HasPrefix(strings.TrimPrefix(string(body), string([]byte{0xEF, 0xBB, 0xBF})), "group,rank") {
		t.Errorf("all-around export %d %s", code, body)
	}
	// Public: standings yes, judges' inputs only when enabled (25.3).
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingPublicResults: true}})
	if code, body := anon.do("GET", "/api/results.csv", ""); code != 200 || !strings.Contains(string(body), "Competitor 0") {
		t.Errorf("public export %d %s", code, body)
	}
	if code, _ := anon.do("GET", "/api/results.csv?detail=1", ""); code != 403 {
		t.Errorf("public detail export without the setting: %d", code)
	}
	if code, _ := anon.do("GET", "/api/results/routine/"+ts.entries[0], ""); code != 403 {
		t.Errorf("public routine detail without the setting: %d", code)
	}
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingPublicShowInputs: true}})
	var detail struct {
		Inputs  []map[string]any `json:"inputs"`
		Results []any            `json:"results"`
	}
	if code := anon.getJSON("/api/results/routine/"+ts.entries[0], &detail); code != 200 || len(detail.Inputs) != 5 || detail.Inputs[0]["on_behalf"] != "organizer" || len(detail.Results) != 1 {
		t.Errorf("routine detail %d %+v", code, detail)
	}
	if code, _ := anon.do("GET", "/api/results/routine/nope", ""); code != 404 {
		t.Errorf("unknown routine: %d", code)
	}
	var rv domain.ResultsView
	if code := anon.getJSON("/api/results", &rv); code != 200 || !rv.Available || rv.Organizer {
		t.Errorf("results json %d %+v", code, rv)
	}
	// The deductions that counted are the organizer's alone, even with results
	// and inputs public (15.8); a ten-point result has none to list.
	if code, _ := anon.do("GET", "/api/results/deductions", ""); code != 401 {
		t.Errorf("deductions without a session: %d", code)
	}
	var ded struct {
		Entries map[string]domain.StandingDeductions `json:"entries"`
	}
	if code := org.getJSON("/api/results/deductions", &ded); code != 200 || ded.Entries == nil || len(ded.Entries) != 0 {
		t.Errorf("deductions %d %+v", code, ded)
	}
}

func TestFeedKeysRevisionsRateLimitAndRelayRecords(t *testing.T) {
	ts := newTestServer(t)
	feedSrv := httptest.NewServer(ts.g.FeedHandler())
	defer feedSrv.Close()
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	get := func(key string, revision string) (int, http.Header, []byte) {
		req, _ := http.NewRequest("GET", feedSrv.URL+"/feed?revision="+revision, nil)
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf strings.Builder
		b := make([]byte, 1<<20)
		for {
			n, err := resp.Body.Read(b)
			buf.Write(b[:n])
			if err != nil {
				break
			}
		}
		return resp.StatusCode, resp.Header, []byte(buf.String())
	}
	// No key, unknown key: refused (25.5).
	if code, _, _ := get("", "0"); code != 401 {
		t.Errorf("no key: %d", code)
	}
	if code, _, _ := get("rk_nope", "0"); code != 401 {
		t.Errorf("unknown key: %d", code)
	}
	// The organizer issues a named key and sees it once.
	var issued struct{ ID, Name, Key string }
	if code := org.postJSON("/api/feed/keys", map[string]string{"name": "Guest Wi-Fi relay"}, &issued); code != 200 || issued.Key == "" || !strings.HasPrefix(issued.Key, "rk_") {
		t.Fatalf("issue %d %+v", code, issued)
	}
	if code := org.postJSON("/api/feed/keys", map[string]string{"name": " "}, nil); code != 400 {
		t.Errorf("nameless key: %d", code)
	}
	// The feed is off by default (25.1).
	if code, _, body := get(issued.Key, "0"); code != 404 || !strings.Contains(string(body), "off") {
		t.Errorf("feed off: %d %s", code, body)
	}
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingPublicFeed: true}})
	code, hdr, body := get(issued.Key, "0")
	var feedDoc domain.ResultsView
	json.Unmarshal(body, &feedDoc)
	if code != 200 || feedDoc.Format != domain.FeedFormat || feedDoc.FormatVersion != 1 || feedDoc.Revision == 0 || hdr.Get("X-Feed-Revision") == "" || !feedDoc.Available || feedDoc.Organizer || feedDoc.Competition.Name != "Lakeside Open" {
		t.Fatalf("feed %d %s", code, body)
	}
	// Only the public fields (25.2, 25.3): a check against the document's keys.
	var generic map[string]any
	json.Unmarshal(body, &generic)
	for _, k := range []string{"public", "inputs", "estimates", "devices", "health", "alerts", "seats"} {
		if _, ok := generic[k]; ok {
			t.Errorf("feed carries %q", k)
		}
	}
	// Naming the current revision gets "unchanged" (25.7); a change moves it on.
	rev := hdr.Get("X-Feed-Revision")
	if code, _, _ := get(issued.Key, rev); code != 304 {
		t.Errorf("unchanged: %d", code)
	}
	ts.Do(organizer, &domain.CompetitionUpdate{Theme: ptr("blue")})
	if code, hdr2, _ := get(issued.Key, rev); code != 200 || hdr2.Get("X-Feed-Revision") == rev {
		t.Errorf("after a change: %d %s", code, hdr2.Get("X-Feed-Revision"))
	}
	// The relay record (25.14): last fetch and revisions behind, in the key list and the ops view.
	var keys struct{ Keys []RelayStatus }
	if code := org.getJSON("/api/feed/keys", &keys); code != 200 || len(keys.Keys) != 1 || keys.Keys[0].LastFetch == nil || keys.Keys[0].Behind != 0 || keys.Keys[0].Name != "Guest Wi-Fi relay" {
		t.Fatalf("keys %d %+v", code, keys)
	}
	oc := dial(t, ts)
	oc.helloSession(org.token)
	oc.subscribe(ViewOps)
	var ops struct{ Relays []RelayStatus }
	oc.view(ViewOps, &ops)
	if len(ops.Relays) != 1 || ops.Relays[0].ID != issued.ID {
		t.Errorf("ops relays %+v", ops.Relays)
	}
	// A relay that stops fetching raises an alert; fetching again clears it.
	// Its last fetch is put back in time, rather than the limit shortened and
	// waited out: on a slow machine a short limit passes again between the
	// fetch that should clear the alert and the tick that looks.
	silent := func() {
		t.Helper()
		if err := ts.Store.Aside(ctx, func(tx *sql.Tx) error {
			return feed.RecordFetch(tx, issued.ID, time.Now().Add(-4*RelayStopped), 0)
		}); err != nil {
			t.Fatal(err)
		}
	}
	silent()
	ts.g.Tick()
	alerts := ts.mon.Alerts()
	if len(alerts) == 0 || alerts[0].Kind != "relay" || alerts[0].Cleared != nil || !strings.Contains(alerts[0].Message, "Guest Wi-Fi relay") {
		t.Fatalf("stopped alert %+v", alerts)
	}
	if code, _, _ := get(issued.Key, "0"); code != 200 {
		t.Fatalf("fetching again: %d", code)
	}
	ts.g.Tick()
	if alerts = ts.mon.Alerts(); len(alerts) != 1 || alerts[0].Cleared == nil {
		t.Errorf("cleared %+v", alerts)
	}
	// While paused no relay alert is raised (19.10).
	ts.mon.Dismiss(alerts[0].ID)
	ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
	ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusPaused})
	silent()
	ts.g.Tick()
	if alerts = ts.mon.Alerts(); len(alerts) != 0 {
		t.Errorf("alert while paused %+v", alerts)
	}
	// The rate limit (25.5): a burst beyond the bucket is refused with 429.
	var limited bool
	for i := 0; i < 12; i++ {
		if code, _, _ := get(issued.Key, "0"); code == 429 {
			limited = true
			break
		}
	}
	if !limited {
		t.Error("no rate limit")
	}
	// Revoked keys are refused at once (25.5).
	if code, _ := org.do("POST", "/api/feed/keys/"+issued.ID+"/revoke", ""); code != 200 {
		t.Errorf("revoke %d", code)
	}
	if code, _ := org.do("POST", "/api/feed/keys/"+issued.ID+"/revoke", ""); code != 404 {
		t.Errorf("revoke twice %d", code)
	}
	var fresh struct{ Key string }
	org.postJSON("/api/feed/keys", map[string]string{"name": "second"}, &fresh)
	if code, _, _ := get(issued.Key, "0"); code != 401 {
		t.Errorf("revoked key accepted: %d", code)
	}
	if code, _, _ := get(fresh.Key, "0"); code != 200 && code != 304 {
		t.Errorf("fresh key: %d", code)
	}
	// Anyone else is refused the key endpoints.
	if code, _ := (&httpClient{t: t, base: ts.http.URL}).do("GET", "/api/feed/keys", ""); code != 401 {
		t.Errorf("keys without a session: %d", code)
	}
}

func ptr[T any](v T) *T { return &v }

// The routine's detail lists the checklist that counts for each position: the
// marks of its judge, whether or not Submit was pressed (9.2). An element nobody
// marked is not confirmed (D6), nor is a connection beside a technique its
// judge failed (D3).
func TestRoutineDetailOfAChecklist(t *testing.T) {
	a := newAskRing(t)
	mark := func(position string, element int, o engine.Outcome) {
		t.Helper()
		a.do(a.judge(position), "checklist.mark", domain.ChecklistMark{Entry: a.entry, Element: element, Outcome: o})
	}
	elements := len(ringViewOf(a.judge("C1")).Current[0].Declaration)
	a.submit("C1")
	mark("C2", 0, engine.Confirmed)
	a.submit("C3")
	a.reopen("C", "3")
	mark("C3", 0, engine.Failed)
	var d *routineDetail
	if err := a.ts.Store.Read(ctx, func(tx *sql.Tx) error {
		var err error
		d, err = a.ts.g.routineDetail(tx, a.entry)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, in := range d.Inputs {
		got[in.Panel+in.Position] = in.Value
	}
	// The first element is a technique with a connection after it, which fails with it.
	want := map[string]string{
		"C1": fmt.Sprintf("%d of %d confirmed", elements, elements),
		"C2": fmt.Sprintf("1 of %d confirmed", elements),
		"C3": fmt.Sprintf("%d of %d confirmed", elements-2, elements),
	}
	if !maps.Equal(got, want) {
		t.Errorf("inputs %v, want %v", got, want)
	}
}
