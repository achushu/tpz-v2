package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/store"
)

// The organizer application's endpoints (Phase 6): import preview and
// apply (2.4–2.6), the file check (2.14), exports (2.12), rulesets (3.3),
// readiness, thresholds, alerts and history (19.3, 19.5, 19.8, 19.11), the
// audit trail and calculation replay (18.2, 18.3), the timing page (26) and
// the management view.

type httpClient struct {
	t     *testing.T
	base  string
	token string
}

func (c *httpClient) do(method, path, body string) (int, []byte) {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.base+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (c *httpClient) getJSON(path string, v any) int {
	c.t.Helper()
	code, b := c.do("GET", path, "")
	if v != nil && code == 200 {
		if err := json.Unmarshal(b, v); err != nil {
			c.t.Fatalf("%s: %v (%s)", path, err, b)
		}
	}
	return code
}

func (c *httpClient) postJSON(path string, body any, v any) int {
	c.t.Helper()
	b, _ := json.Marshal(body)
	code, out := c.do("POST", path, string(b))
	if v != nil {
		json.Unmarshal(out, v)
	}
	return code
}

const importFile = `format: tpz-competition
version: 1
rings:
  - { key: ring-2, name: "Ring 2" }
competitors:
  - { key: reg-9, name: "New Person", bib: "9" }
  - { key: c0-again, name: "competitor 0" }
events:
  - { key: us2, name: "USWU 2", ring: ring-2, ruleset: { id: uswu-ten-point, version: 2 } }
entries:
  - { key: us2/reg-9, event: us2, competitor: reg-9 }
`

func TestOrganizerEndpointsNeedASession(t *testing.T) {
	ts := newTestServer(t)
	c := &httpClient{t: t, base: ts.http.URL}
	for _, p := range []string{"/api/ops/readiness", "/api/audit", "/api/timing", "/api/rulesets", "/api/export/competition-file", "/api/addresses"} {
		if code, _ := c.do("GET", p, ""); code != 401 {
			t.Errorf("%s without a session: %d", p, code)
		}
	}
	if code, _ := c.do("POST", "/api/import/preview", `{"source":""}`); code != 401 {
		t.Errorf("preview without a session: %d", code)
	}
}

func TestImportPreviewApplyAndCheck(t *testing.T) {
	ts := newTestServer(t)
	c := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	// The preview shows creates, and a resemblance as a conflict to resolve (2.4, 2.8).
	var out struct {
		Preview  map[string]any `json:"preview"`
		CanApply bool           `json:"can_apply"`
	}
	if code := c.postJSON("/api/import/preview", map[string]any{"source": importFile}, &out); code != 200 {
		t.Fatalf("preview %d", code)
	}
	// An unresolved conflict is skipped, not a blocker (2.8); the apply
	// goes ahead without it unless the organizer resolves it.
	counts := out.Preview["counts"].(map[string]any)
	if counts["create"] != 4.0 || counts["conflict"] != 1.0 || !out.CanApply {
		t.Errorf("counts %v can_apply %v", counts, out.CanApply)
	}
	// Nothing changed yet (2.4).
	var mv domain.ManageView
	org := dial(t, ts)
	org.helloSession(c.token)
	org.subscribe(ViewManage)
	org.view(ViewManage, &mv)
	if len(mv.Rings) != 1 || len(mv.Competitors) != 3 {
		t.Errorf("state changed before confirmation: %d rings %d competitors", len(mv.Rings), len(mv.Competitors))
	}
	// Resolved as a different record, the apply creates everything.
	opts := map[string]any{"resolutions": map[string]string{"competitor/c0-again": "different"}}
	var applied struct {
		Preview map[string]any `json:"preview"`
		Error   string         `json:"error"`
	}
	if code := c.postJSON("/api/import/apply", map[string]any{"source": importFile, "id": "import-1", "options": opts}, &applied); code != 200 {
		t.Fatalf("apply %d %s", code, applied.Error)
	}
	org.view(ViewManage, &mv)
	if len(mv.Rings) != 2 || len(mv.Competitors) != 5 || len(mv.Events) != 2 {
		t.Errorf("after import: %d rings %d competitors %d events", len(mv.Rings), len(mv.Competitors), len(mv.Events))
	}
	// The check reports record, field and reason without importing (2.5, 2.14).
	var check struct {
		Problems []struct{ Record, Key, Path, Message string }
	}
	bad := strings.Replace(importFile, "uswu-ten-point", "nope", 1)
	if code := c.postJSON("/api/check", map[string]any{"source": bad}, &check); code != 200 || len(check.Problems) == 0 {
		t.Fatalf("check %d %+v", code, check)
	}
	if p := check.Problems[0]; p.Record != "event" || p.Key != "us2" || !strings.Contains(p.Message, "nope") {
		t.Errorf("problem %+v", p)
	}
	// What several records lack is said once.
	bad = strings.Replace(bad, "entries:\n", "  - { key: us3, name: \"USWU 3\", ring: ring-2, ruleset: { id: nope, version: 2 } }\nentries:\n", 1)
	if code := c.postJSON("/api/check", map[string]any{"source": bad}, &check); code != 200 || len(check.Problems) != 1 || check.Problems[0].Message != "ruleset nope v2 is not loaded" {
		t.Errorf("check with a shared cause: %d %+v", code, check)
	}
	// Exports: the setup as a competition file, the whole competition as a log file (2.12).
	code, body := c.do("GET", "/api/export/competition-file", "")
	if code != 200 || !strings.Contains(string(body), "format: tpz-competition") || !strings.Contains(string(body), "reg-9") {
		t.Errorf("export %d %s", code, body)
	}
	code, body = c.do("GET", "/api/export/log", "")
	if code != 200 || len(body) < 100 || string(body[:2]) != "PK" {
		t.Errorf("log export %d %d bytes", code, len(body))
	}
}

func TestRulesetEndpoints(t *testing.T) {
	ts := newTestServer(t)
	c := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	var list struct{ Rulesets []domain.ManageRuleset }
	c.getJSON("/api/rulesets", &list)
	if len(list.Rulesets) != 3 || !list.Rulesets[0].Shipped {
		t.Errorf("rulesets %+v", list.Rulesets)
	}
	var out map[string]any
	if code := c.postJSON("/api/rulesets", map[string]string{"source": "format: 1\nid: x\nversion: 1\n"}, &out); code != 400 || out["error"] == nil {
		t.Errorf("invalid definition: %d %v", code, out)
	}
}

func TestOperationsEndpoints(t *testing.T) {
	ts := newTestServer(t)
	c := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	ts.g.Checks = health.DefaultServerChecks{Location: ts.Store.Location(), Addresses: ts.served}
	var rep health.Report
	if code := c.getJSON("/api/ops/readiness", &rep); code != 200 || len(rep.Items) == 0 || rep.Worst == "" {
		t.Errorf("readiness %d %+v", code, rep)
	}
	var th health.Thresholds
	c.getJSON("/api/ops/thresholds", &th)
	if th.HeartbeatInterval == 0 {
		t.Fatalf("thresholds %+v", th)
	}
	th.LatencyDegraded *= 2
	b, _ := json.Marshal(th)
	if code, _ := c.do("PUT", "/api/ops/thresholds", string(b)); code != 200 || ts.mon.Thresholds().LatencyDegraded != th.LatencyDegraded {
		t.Errorf("set thresholds %d %+v", code, ts.mon.Thresholds())
	}
	// What is not sent stays as it is (20.19), and the whole is checked.
	if code, _ := c.do("PUT", "/api/ops/thresholds", `{"low_battery":0.35}`); code != 200 {
		t.Errorf("one threshold: %d", code)
	}
	th.LowBattery = 0.35
	if got := ts.mon.Thresholds(); got != th {
		t.Errorf("after one threshold was set: %+v, want %+v", got, th)
	}
	if code, _ := c.do("PUT", "/api/ops/thresholds", `{"heartbeat_interval":0}`); code != 400 || ts.mon.Thresholds() != th {
		t.Errorf("bad thresholds accepted: %d", code)
	}
	a := ts.mon.Raise(health.Alert{Kind: "test", Message: "x"})
	if code, _ := c.do("POST", "/api/ops/alerts/999/dismiss", ""); code != 404 {
		t.Errorf("dismiss unknown: %d", code)
	}
	if code, _ := c.do("POST", "/api/ops/alerts/"+itoa(a.ID)+"/dismiss", ""); code != 200 || len(ts.mon.Alerts()) != 0 {
		t.Errorf("dismiss %d %+v", code, ts.mon.Alerts())
	}
	var hist struct{ Samples []health.Sample }
	if code := c.getJSON("/api/ops/history/nobody", &hist); code != 200 {
		t.Errorf("history %d", code)
	}
	j := dial(t, ts)
	j.hello("Tablet")
	j.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 1"].ID})
	if code, _ := c.do("POST", "/api/ops/ready/"+ts.ring, ""); code != 200 {
		t.Errorf("ready request %d", code)
	}
	if m := j.expect(MsgNoticeS); m.Notice.Kind != "ready" {
		t.Errorf("judge got %+v", m.Notice)
	}
}

// The readiness check covers each ring's display beside its seats (19.11):
// none is a warning, one is judged by the figures it sends.
func TestReadinessCoversTheRingsDisplay(t *testing.T) {
	ts := newTestServer(t)
	c := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	wait := func(verdict, detail string) {
		t.Helper()
		var got []health.Item
		for deadline := time.Now().Add(patience(5 * time.Second)); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			var rep health.Report
			c.getJSON("/api/ops/readiness", &rep)
			got = nil
			for _, i := range rep.Items {
				if i.Ring == ts.ring && i.Subject == "Display" {
					got = append(got, i)
				}
			}
			if len(got) == 1 && got[0].Verdict == verdict && strings.Contains(got[0].Detail, detail) {
				return
			}
		}
		t.Fatalf("display items %+v, want one %s with %q", got, verdict, detail)
	}
	wait(health.Warn, "no display")
	// The venue board is no ring's display.
	board := dial(t, ts)
	board.send(Inbound{Type: MsgHello, Display: "venue"})
	board.expect(MsgWelcome)
	wait(health.Warn, "no display")
	disp := dial(t, ts)
	disp.send(Inbound{Type: MsgHello, Display: ts.ring})
	disp.expect(MsgWelcome)
	disp.heartbeat(health.Figures{Visible: true})
	wait(health.Pass, "connected and good")
	// A display is good before its first heartbeat too, and heartbeats are
	// recorded beside their answers (see statusWhen): the next is sent once
	// this one is recorded, or the two could be recorded the other way round.
	eventually(t, "the display's heartbeat recorded", func() bool {
		ds := ts.mon.Displays(ts.ring)
		return len(ds) == 1 && ds[0].Last != nil
	})
	disp.heartbeat(health.Figures{Visible: false})
	wait(health.Fail, "background")
	disp.close()
	wait(health.Warn, "no display")
}

// readinessOf asks for the readiness check and returns a ring's items, by
// their subject.
func (ts *testServer) readinessOf(c *httpClient, ring string) map[string]health.Item {
	ts.t.Helper()
	var rep health.Report
	if code := c.getJSON("/api/ops/readiness", &rep); code != 200 {
		ts.t.Fatalf("readiness %d", code)
	}
	items := map[string]health.Item{}
	for _, i := range rep.Items {
		if i.Ring == ring {
			items[i.Subject] = i
		}
	}
	return items
}

// TestReadinessRatesASeatedDeviceAnew (19.4, 19.12): a rating made while the
// competition is paused overlooks a page in the background, and stood until
// the device's next heartbeat or the next tick. The check asked for as judging
// goes on passed the seat.
func TestReadinessRatesASeatedDeviceAnew(t *testing.T) {
	ts := newTestServer(t)
	c := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
	head := dial(t, ts)
	device := head.hello("Laptop").Device.ID
	if ans := head.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Head judge"].ID}); !ans.Accepted {
		t.Fatalf("claim %+v", ans)
	}
	recorded := func(visible bool) {
		t.Helper()
		head.heartbeat(health.Figures{Visible: visible})
		st := ts.statusWhen(device, func(st health.Status) bool { return st.Last != nil && st.Last.Visible == visible })
		if st.Last == nil || st.Last.Visible != visible {
			t.Fatalf("the heartbeat was not recorded: %+v", st)
		}
	}
	seat := func() health.Item {
		t.Helper()
		return ts.readinessOf(c, ts.ring)["Head judge"]
	}
	recorded(true)
	if i := seat(); i.Verdict != health.Pass {
		t.Fatalf("a device in front: %+v", i)
	}
	ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusPaused})
	recorded(false)
	if i := seat(); i.Verdict != health.Pass {
		t.Errorf("in the background during a pause: %+v", i)
	}
	ts.Do(organizer, &domain.CompetitionStatus{Status: domain.StatusRunning})
	if i := seat(); i.Verdict != health.Fail || !strings.Contains(i.Detail, "background") {
		t.Errorf("in the background as judging goes on: %+v", i)
	}
}

// TestReadinessPassesACompletedRing (19.11): a ring whose routines are all
// published has nothing left to judge, so its empty seats and missing display
// are no faults; until the last is published, and once one is reopened, they
// are. A ring without entries is not completed.
func TestReadinessPassesACompletedRing(t *testing.T) {
	ts := newTestServer(t)
	c := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	failing := func(when string) {
		t.Helper()
		if items := ts.readinessOf(c, ts.ring); items["Head judge"].Verdict != health.Fail {
			t.Errorf("%s the empty seats are not failures: %+v", when, items)
		}
	}
	failing("before the first routine")
	for i, entry := range ts.entries {
		next := &domain.RingNext{}
		next.Ring = ts.ring
		if i > 0 {
			next.Expect = ts.entries[i-1]
		}
		ts.Do(ts.headActor(), next)
		ts.publishCurrent(entry, "8.00", "8.50", "8.50", "8.50", "9.00")
		if i < len(ts.entries)-1 {
			failing("with routines to come")
		}
	}
	items := ts.readinessOf(c, ts.ring)
	if len(items) != 1 || items["events"].Verdict != health.Pass {
		t.Errorf("a completed ring: %+v, want one item, passed", items)
	}
	ts.Do(ts.headActor(), &domain.Reopen{Entry: ts.entries[len(ts.entries)-1], Reason: "a wrong score"})
	failing("with a routine reopened")

	empty := &domain.RingCreate{Key: "ring-2", Name: "Ring 2"}
	ts.Do(organizer, empty)
	if i := ts.readinessOf(c, empty.ID)["events"]; i.Verdict != health.Warn || !strings.Contains(i.Detail, "no entries") {
		t.Errorf("a ring without entries: %+v", i)
	}
}

// stuckChecks are a server's checks with a backup location that does not
// answer until it is released.
type stuckChecks struct {
	health.DefaultServerChecks
	asked, release chan struct{}
}

func (c stuckChecks) BackupLocation() (string, string) {
	c.asked <- struct{}{}
	<-c.release
	return health.Pass, "answered at last"
}

// TestReadinessAsksTheFoldersWithNoReadOpen (19.11, 22.2): the server's
// checks write to the store's folder and the backup location, which may be a
// drive that has stopped answering. They are asked before the store is read:
// asked inside the read, as they were, the check held one of the two
// connections that requests have for as long as the drive took, and two open
// pages held both.
func TestReadinessAsksTheFoldersWithNoReadOpen(t *testing.T) {
	ts := newTestServer(t)
	c := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	checks := stuckChecks{
		DefaultServerChecks: health.DefaultServerChecks{Location: ts.Store.Location(), Addresses: ts.served},
		asked:               make(chan struct{}, 2), release: make(chan struct{}),
	}
	ts.g.Checks = checks
	reports := make(chan health.Report, 2)
	for range 2 {
		go func() {
			var rep health.Report
			c.getJSON("/api/ops/readiness", &rep)
			reports <- rep
		}()
	}
	for range 2 {
		select {
		case <-checks.asked:
		case <-time.After(patience(10 * time.Second)):
			t.Fatal("the backup location was not asked")
		}
	}
	// Both checks wait for the drive, and requests have both their connections.
	free := make(chan func(), 1)
	go func() { free <- ts.hold(store.Requests, 2) }()
	select {
	case release := <-free:
		release()
	case <-time.After(patience(10 * time.Second)):
		t.Error("a check that waits for a folder holds a connection to the store")
	}
	close(checks.release)
	for range 2 {
		select {
		case rep := <-reports:
			if item := find(rep.Items, "backup"); item == nil || item.Detail != "answered at last" || find(rep.Items, "store") == nil || len(rep.Items) < 6 {
				t.Errorf("the check once the drive answered: %+v", rep.Items)
			}
		case <-time.After(patience(10 * time.Second)):
			t.Fatal("no answer once the drive answered")
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// An entry added and removed is no longer there to be asked for (13.9): the
// trail of its event, and of its event's ring, shows both.
func TestAuditTrailOfARemovedEntry(t *testing.T) {
	ts := newTestServer(t)
	token, org := ts.organizerSession()
	c := &httpClient{t: t, base: ts.http.URL, token: token}
	id := func(table, key string) (id string) {
		ts.Store.Read(context.Background(), func(tx *sql.Tx) (err error) { id, err = domain.IDByKey(tx, table, key); return err })
		return id
	}
	event := id("events", "us")
	org.command("competitor.create", "", domain.CompetitorCreate{Key: "late", Name: "Late Entry"})
	org.command("entry.create", "", domain.EntryCreate{Key: "us/late", Event: event, CompetitorKey: "late"})
	entry := id("entries", "us/late")
	if ans := org.command("entry.delete", entry, domain.RecordDelete{ID: entry}); !ans.Accepted || id("entries", "us/late") != "" {
		t.Fatalf("not removed: %+v", ans)
	}
	for _, asked := range []string{"event=" + event, "ring=" + ts.ring} {
		var trail struct{ Entries []AuditEntry }
		c.getJSON("/api/audit?"+asked, &trail)
		var kinds []string
		for _, e := range trail.Entries {
			if e.Target == entry {
				kinds = append(kinds, e.Kind)
			}
		}
		if got := strings.Join(kinds, " "); got != "entry.create entry.delete" {
			t.Errorf("%s: the trail has %q", asked, got)
		}
	}
}

func TestAuditTrailAndReplay(t *testing.T) {
	sc := newScenario(t)
	ts := sc.ts
	c := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	entry := ts.entries[0]
	sc.next("")
	sc.judges[0].command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "8.5"})
	sc.judges[1].command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: "8.7"})
	ans := sc.hj.command("publish", entry, domain.Publish{Entry: entry})
	conf := ans.Details.(map[string]any)
	sc.hj.command("publish", entry, domain.Publish{Entry: entry, Result: conf["result"].(string), Confirm: domain.Confirmed})
	// The trail for a routine: its navigation, inputs and publication, in order (18.1, 18.2).
	var trail struct{ Entries []AuditEntry }
	c.getJSON("/api/audit?routine="+entry, &trail)
	var kinds []string
	for _, e := range trail.Entries {
		kinds = append(kinds, e.Kind)
	}
	if got := strings.Join(kinds, " "); got != "entry.create ring.next score.submit score.submit publish" {
		t.Errorf("routine trail: %s", got)
	}
	if trail.Entries[2].Actor.Kind != "seat" || trail.Entries[2].Device == "" || trail.Entries[2].Wall.IsZero() {
		t.Errorf("entry attribution %+v", trail.Entries[2])
	}
	// By seat and by ring; the CSV export.
	c.getJSON("/api/audit?seat="+ts.seats["Judge 1"].ID, &trail)
	if len(trail.Entries) < 2 || trail.Entries[len(trail.Entries)-1].Kind != "score.submit" {
		t.Errorf("seat trail %d entries", len(trail.Entries))
	}
	c.getJSON("/api/audit?ring="+ts.ring, &trail)
	if len(trail.Entries) < 3 {
		t.Errorf("ring trail %d entries", len(trail.Entries))
	}
	code, body := c.do("GET", "/api/audit?routine="+entry+"&format=csv", "")
	if code != 200 || !strings.HasPrefix(string(body), "seq,time,actor_kind") || strings.Count(string(body), "\n") != 6 {
		t.Errorf("csv %d\n%s", code, body)
	}
	// The calculation replay: the record's explanation and the inputs before the publish (18.3).
	var replay struct {
		Result       domain.ResultRecord `json:"result"`
		PublishedSeq int64               `json:"published_seq"`
		Inputs       []AuditEntry        `json:"inputs"`
	}
	if code := c.getJSON("/api/audit/result/"+entry+"/1", &replay); code != 200 {
		t.Fatalf("replay %d", code)
	}
	if replay.Result.Value != "8.60" || len(replay.Result.Explanation) == 0 || replay.PublishedSeq == 0 || len(replay.Inputs) != 2 {
		t.Errorf("replay %+v", replay)
	}
	if code := c.getJSON("/api/audit/result/"+entry+"/7", nil); code != 404 {
		t.Errorf("unknown result: %d", code)
	}
	// The timing page and its CSV (26.1, 26.10).
	var page struct {
		Measurements []map[string]any `json:"measurements"`
		Estimates    []map[string]any `json:"estimates"`
	}
	if code := c.getJSON("/api/timing", &page); code != 200 || len(page.Measurements) != 1 || len(page.Estimates) != 1 {
		t.Errorf("timing %d %+v", code, page)
	}
	code, body = c.do("GET", "/api/timing.csv?per=summary", "")
	if code != 200 || !strings.HasPrefix(string(body), "group,key,count") {
		t.Errorf("timing csv %d %s", code, body)
	}
}
