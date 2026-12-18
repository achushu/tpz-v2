package gateway

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tpz/internal/compfile"
	"tpz/internal/domain"
	"tpz/internal/health"
	"tpz/internal/importer"
	"tpz/internal/relay"
	"tpz/internal/store"
)

// TestFullScriptedCompetition (task 51; Requirements 2.6, 4, 12, 13, 16, 17,
// 19, 23, 25 together): two rings and both rulesets through the protocol —
// a ring running an IWUF event with ten judges and then USWU events with
// five (the only direction five seats allow, D23), a judge moved to the
// other ring, a pair across an event boundary, day-of changes while a
// routine is being judged, a corrected re-import, a corrected result, a
// server crash, a tablet off Wi-Fi with a queued input, a device with a
// wrong clock, and a relay fetching the public feed throughout, across the
// crash and the correction.
func TestFullScriptedCompetition(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	v := newVenue(t, 2, 10)
	ts := v.ts
	r1, r2 := v.rings[0], v.rings[1]
	// Ring 1: the testServer's USWU event with six judge seats; ring 2: an
	// IWUF event with ten seats, then two USWU events that allow pairs.
	ts.Do(organizer, &domain.RingSeats{Ring: r1.id, Judges: 6, Timekeeper: true})
	v.loadSeats(r1)
	declared := []string{"312A+324B 323B+1", "323A+3", "143B", ""}
	iwuf := v.event(r2, "adv-cq", "Advanced Changquan", iwufRef, "changquan", false, 3, declared)
	ua := v.event(r2, "beg-a", "Beginner A", uswuRef, "", true, 2, nil)
	ub := v.event(r2, "beg-b", "Beginner B", uswuRef, "", true, 2, nil)
	ts.Do(organizer, &domain.CompetitionUpdate{Settings: domain.Settings{domain.SettingPublicResults: true, domain.SettingPublicFeed: true}})

	// ---- the relay, fetching through a fixed address that survives the crash (25) ----
	org := &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	var issued struct{ ID, Name, Key string }
	if code := org.postJSON("/api/feed/keys", map[string]string{"name": "phones"}, &issued); code != 200 {
		t.Fatalf("feed key %d", code)
	}
	var feed atomic.Pointer[http.Handler]
	fh := ts.g.FeedHandler()
	feed.Store(&fh)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := feed.Load()
		if h == nil {
			http.Error(w, "the server is down", http.StatusBadGateway)
			return
		}
		(*h).ServeHTTP(w, r)
	}))
	defer proxy.Close()
	rl := relay.New(relay.Config{Feed: proxy.URL + "/feed", Key: issued.Key, Interval: time.Second, Stale: 2 * time.Second, Copy: filepath.Join(t.TempDir(), "copy.json")}, nil)
	rl.Logf = func(format string, args ...any) { t.Logf("relay: "+format, args...) }
	if err := rl.FetchOnce(ctx); err != nil {
		t.Fatalf("first fetch: %v", err)
	}
	relayView := func() domain.ResultsView {
		t.Helper()
		rec := httptest.NewRecorder()
		rl.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/relay/state?revision=0", nil))
		var out struct {
			Feed domain.ResultsView `json:"feed"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("relay state: %v %s", err, rec.Body.String())
		}
		return out.Feed
	}
	rev0 := rl.Status().Revision
	if rv := relayView(); !rv.Available || rev0 == 0 {
		t.Fatalf("relay copy %+v", rv)
	}

	// ---- every device takes its seat (4.7) ----
	v.connect(r1)
	v.connect(r2)
	// Ring 1's judge 3 has a wrong clock: three hours off and it jumps. It
	// is rated, and nothing it does is affected (6.4, 19.4).
	var st health.Status
	for i := 0; i < 20; i++ {
		r1.judges[2].heartbeat(health.Figures{AppVersion: "test", Visible: true, WallOffset: 3 * time.Hour, WallJump: time.Hour})
		time.Sleep(20 * time.Millisecond)
		if st = ts.mon.Status(r1.judges[2].identity.ID); st.Rating == health.Degraded {
			break
		}
	}
	if st.Rating != health.Degraded || !strings.Contains(strings.Join(st.Signals, ";"), "clock") {
		t.Errorf("wrong clock not rated: %+v", st)
	}

	// ---- ring 2: IWUF with ten judges ----
	e1 := v.next(r2)
	if e1 != r2.entries[iwuf][0] {
		t.Fatalf("ring 2 current %s", e1)
	}
	v.seen(r2, e1)
	hv := v.headView(r2)
	if len(hv.Panels) != 3 {
		t.Fatalf("IWUF panels %+v", hv.Panels)
	}
	inputs := map[string]int{}
	for _, j := range r2.judges {
		if rv := ringViewOf(j); rv.Panel != nil {
			inputs[rv.Panel.Input]++
		}
	}
	if inputs["timed-marks"] != 3 || inputs["score"] != 4 || inputs["checklist"] != 3 {
		t.Fatalf("ten judges' inputs %v", inputs)
	}
	res1 := v.runIWUF(r2, e1, 0)
	v.waitDisplayed(r2, e1)
	if rec := v.result(e1); rec == nil || rec.Value != res1 || rec.Ruleset != iwufRef {
		t.Fatalf("IWUF result %+v", rec)
	}
	e2 := v.next(r2)
	v.seen(r2, e2)
	// Day-of changes while the routine is being judged (13): an entry added
	// to a later event and one withdrawn from it; neither touches the ring's
	// current routine, so neither needs confirmation.
	if ans := r2.tk.command("timer.start", e2, domain.TimerStart{Entry: e2, At: r2.tk.now()}); !ans.Accepted {
		t.Fatal(ans)
	}
	ub3 := v.entry(r2, ub, "beg-b", nil)
	ts.Do(organizer, &domain.EntryUpdate{ID: r2.entries[ub][1], Status: ptr(domain.StatusWithdrawn)})
	if ans := r2.tk.command("timer.stop", e2, domain.TimerStop{Entry: e2, At: r2.tk.now()}); !ans.Accepted {
		t.Fatal(ans)
	}
	if ans := r2.tk.command("timer.reset", e2, domain.TimerReset{Entry: e2, Confirm: domain.Confirmed}); !ans.Accepted {
		t.Fatal(ans)
	}
	v.runIWUF(r2, e2, 1)
	e3 := v.next(r2)
	v.seen(r2, e3)
	v.runIWUF(r2, e3, 2)
	var rv domain.ResultsView
	org.getJSON("/api/results", &rv)
	for _, es := range rv.Events {
		if es.Event.ID == iwuf && len(es.Ranked) != 3 {
			t.Errorf("IWUF standings %+v", es)
		}
	}

	// ---- a corrected re-import changes only the corrected record (2.6) ----
	var src []byte
	ts.Store.Read(ctx, func(tx *sql.Tx) error {
		f, err := importer.Export(tx, "host corrections")
		if err != nil {
			return err
		}
		for i := range f.Competitors {
			if f.Competitors[i].Key == "c0" {
				f.Competitors[i].Name = "Competitor Zero"
			}
		}
		src, err = compfile.Write(f)
		return err
	})
	var preview *importer.Preview
	ts.Store.Read(ctx, func(tx *sql.Tx) error {
		var err error
		preview, err = importer.Plan(tx, ts.Model.Rulesets(), src, importer.Options{Source: "corrections"})
		return err
	})
	if preview == nil || preview.Counts[importer.Change] != 1 || preview.Counts[importer.Create] != 0 || preview.Counts[importer.Conflict] != 0 {
		t.Fatalf("re-import preview %+v", preview.Counts)
	}
	if _, _, err := importer.Apply(ctx, ts.Store, ts.Model, domain.Request{ID: "reimport", Actor: organizer}, src, importer.Options{Source: "corrections"}); err != nil {
		t.Fatalf("re-import: %v", err)
	}
	ts.Store.Read(ctx, func(tx *sql.Tx) error {
		comps, _ := domain.ListCompetitors(tx)
		found := false
		for _, c := range comps {
			if c.Key == "c0" && c.Name == "Competitor Zero" {
				found = true
			}
		}
		if !found {
			t.Error("the correction did not land")
		}
		return nil
	})

	// ---- ring 2 switches to USWU with five judges (D23); a judge moves to ring 1 (13.8) ----
	for n := 6; n <= 10; n++ {
		ts.Do(organizer, &domain.SeatRelease{Seat: r2.seats[fmtJudge(n)].ID})
	}
	ts.Do(organizer, &domain.RingSeats{Ring: r2.id, Judges: 5, Timekeeper: true})
	moved := r2.judges[5]
	r2.judges = r2.judges[:5]
	v.loadSeats(r2)
	ts.Do(organizer, &domain.SeatRelease{Seat: r1.seats[fmtJudge(6)].ID})
	ts.Do(organizer, &domain.SeatAssign{Seat: r1.seats[fmtJudge(6)].ID, Device: moved.identity.ID})
	moved.waitView(ViewRing, func(d json.RawMessage) bool { return strings.Contains(string(d), `"id":"`+r1.id+`"`) })
	r1.judges[5].close()
	r1.judges[5] = moved
	a1 := v.next(r2)
	if a1 != r2.entries[ua][0] {
		t.Fatalf("ring 2 after IWUF: %s", a1)
	}
	for i, j := range r2.judges {
		j.waitView(ViewRing, func(d json.RawMessage) bool { return strings.Contains(string(d), `"input":"score"`) })
		if rv := ringViewOf(j); rv.Panel == nil || rv.Panel.Input != "score" {
			t.Errorf("judge %d after the switch: %+v", i+1, rv.Panel)
		}
	}
	v.runUSWU(r2, a1, 1)

	// ---- ring 1: a tablet off Wi-Fi with a queued score (16.4, 16.8) ----
	f1 := v.next(r1)
	v.seen(r1, f1)
	if ans := r1.tk.command("timer.start", f1, domain.TimerStart{Entry: f1, At: r1.tk.now()}); !ans.Accepted {
		t.Fatal(ans)
	}
	// The seats the layout gives a score position; the moved judge is one
	// of them or stands by, as the proposal for six seats decides.
	var scoring []int
	for i, j := range r1.judges {
		if rv := ringViewOf(j); rv.Panel != nil && rv.Panel.Input == "score" {
			scoring = append(scoring, i)
		}
	}
	if len(scoring) < 5 {
		t.Fatalf("ring 1 scoring seats %v", scoring)
	}
	droppedAt := scoring[1]
	dropped := r1.judges[droppedAt]
	dropped.close()
	for _, i := range scoring {
		if i == droppedAt {
			continue
		}
		if ans := r1.judges[i].command("score.submit", f1, domain.ScoreSubmit{Entry: f1, Value: "8.50"}); !ans.Accepted {
			t.Fatalf("ring 1 judge %d: %+v", i+1, ans)
		}
	}
	v.waitScores(r1, f1, len(scoring)-1)
	// Back on Wi-Fi: the queued command goes with its original identifier;
	// a resend is answered as before (16.6).
	back := v.reconnect(dropped)
	r1.judges[droppedAt] = back
	a := back.commandID("queued-f1", "score.submit", f1, domain.ScoreSubmit{Entry: f1, Value: "8.70"})
	b := back.commandID("queued-f1", "score.submit", f1, domain.ScoreSubmit{Entry: f1, Value: "8.70"})
	if !a.Accepted || !b.Accepted || a.Seq != b.Seq {
		t.Fatalf("queued score %+v / %+v", a, b)
	}
	v.waitScores(r1, f1, len(scoring))
	if ans := r1.tk.command("timer.stop", f1, domain.TimerStop{Entry: f1, At: r1.tk.now()}); !ans.Accepted {
		t.Fatal(ans)
	}
	f1Result := v.publish(r1, f1)
	v.waitDisplayed(r1, f1)

	// ---- ring 2: a pair across the event boundary (23.1, 23.7, 23.9) ----
	a2 := v.next(r2)
	b1 := r2.entries[ub][0]
	if ans := r2.hj.command("pair.form", r2.id, domain.PairForm{Ring: r2.id, Partner: b1, Expect: a2}); !ans.Accepted {
		t.Fatalf("pair %+v", ans)
	}
	if ans := r2.tk.command("timer.start", a2, domain.TimerStart{Entry: a2, At: r2.tk.now()}); !ans.Accepted {
		t.Fatal(ans)
	}
	for i, j := range r2.judges {
		for k, e := range []string{a2, b1} {
			if ans := j.command("score.submit", e, domain.ScoreSubmit{Entry: e, Value: []string{"7.80", "8.20"}[k]}); !ans.Accepted {
				t.Fatalf("pair judge %d %s: %+v", i+1, e, ans)
			}
		}
	}
	ans := r2.hj.command("publish", a2, domain.Publish{Entry: a2, Both: &domain.PublishPartner{Entry: b1}, At: r2.hj.now()})
	if ans.Code != domain.CodeConfirmation {
		t.Fatalf("pair publish %+v", ans)
	}
	conf := ans.Details.(map[string]any)
	partner := conf["partner"].(map[string]any)
	if ans := r2.hj.command("publish", a2, domain.Publish{Entry: a2, Result: conf["result"].(string), Both: &domain.PublishPartner{Entry: b1, Result: partner["result"].(string)}, Confirm: domain.Confirmed, At: r2.hj.now()}); !ans.Accepted {
		t.Fatalf("pair confirmed %+v", ans)
	}
	if v.result(a2) == nil || v.result(b1) == nil || v.result(a2).Value != "7.80" || v.result(b1).Value != "8.20" {
		t.Errorf("pair results %+v %+v", v.result(a2), v.result(b1))
	}
	// "Next" after the pair passes the partner and the withdrawn entry: the
	// entry added during the day is current (23.9, 13.5).
	if cur := v.next(r2); cur != ub3 {
		t.Fatalf("after the pair: %s, want %s", cur, ub3)
	}

	// ---- a corrected result (12): reopen, adjust, publish again ----
	if err := rl.FetchOnce(ctx); err != nil {
		t.Fatal(err)
	}
	revBefore := rl.Status().Revision
	// Reopening needs the routine current (12.1): the ring has not moved on
	// from it here, but a head judge who had would navigate back first.
	if v.current(r1) != f1 {
		g := domain.RingGoto{Entry: f1}
		g.Ring, g.Expect, g.Confirm = r1.id, v.current(r1), domain.Confirmed
		if ans := r1.hj.command("ring.goto", r1.id, g); !ans.Accepted {
			t.Fatalf("goto %+v", ans)
		}
	}
	if ans := r1.hj.command("reopen", f1, domain.Reopen{Entry: f1, Reason: "head judge's score entered for the wrong competitor"}); !ans.Accepted {
		t.Fatalf("reopen %+v", ans)
	}
	if ans := r1.hj.command("adjustment.add", f1, domain.AdjustmentAdd{Entry: f1, Value: "-0.1", Reason: "time penalty"}); !ans.Accepted {
		t.Fatalf("adjust %+v", ans)
	}
	corrected := v.publish(r1, f1)
	if corrected == f1Result || v.result(f1).Seq != 2 {
		t.Errorf("correction: %s -> %s, seq %d", f1Result, corrected, v.result(f1).Seq)
	}
	if err := rl.FetchOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if st := rl.Status(); st.Revision <= revBefore {
		t.Errorf("relay revision %d after the correction (was %d)", st.Revision, revBefore)
	}
	if !strings.Contains(string(mustJSON(relayView())), `"value":"`+corrected+`"`) {
		t.Error("the relay does not show the corrected result")
	}

	// ---- the server crashes (17.2–17.4); the relay keeps serving its copy (25.11) ----
	feed.Store(nil)
	if err := rl.FetchOnce(ctx); err == nil {
		t.Error("fetch succeeded with the server down")
	}
	if st := rl.Status(); st.Failures == 0 || st.Revision == 0 {
		t.Errorf("relay status while down %+v", st)
	}
	if rv := relayView(); !rv.Available {
		t.Error("relay dropped its copy")
	}
	v.crash()
	fh2 := ts.g.FeedHandler()
	feed.Store(&fh2)
	// Every ring is where it was: ring 2 on the added entry with nothing
	// judged, ring 1 on the corrected entry, published; every device back
	// in its seat without a rejoin (17.3).
	if cur := v.current(r2); cur != ub3 {
		t.Errorf("ring 2 after the crash: %s", cur)
	}
	if hv := v.headView(r1); len(hv.Current) != 1 || hv.Current[0].Entry != f1 || hv.Current[0].State != domain.RoutinePublished {
		t.Errorf("ring 1 after the crash: %+v", hv.Current)
	}
	for _, j := range append(r1.judges, r2.judges...) {
		if rv := ringViewOf(j); rv.Seat == nil {
			t.Error("a judge lost its seat in the crash")
		}
	}
	if err := ts.Store.Verify(ctx); err != nil {
		t.Error(err)
	}
	// The day goes on, and the relay catches up with the same key.
	v.runUSWU(r2, ub3, 2)
	if err := rl.FetchOnce(ctx); err != nil {
		t.Fatalf("fetch after the crash: %v", err)
	}
	if rv := relayView(); !strings.Contains(string(mustJSON(rv)), r2.names[ub3]) {
		t.Error("the relay does not show the result published after the crash")
	}
	org = &httpClient{t: t, base: ts.http.URL, token: ts.organizerToken()}
	org.getJSON("/api/results", &rv)
	published := 0
	for _, es := range rv.Events {
		published += len(es.Ranked)
	}
	if published != 8 { // 3 IWUF; ring 1 f1; ring 2 a1, a2, b1, ub3
		t.Errorf("%d results published", published)
	}
	// The audit trail holds the reopen with its reason (18.1).
	code, body := org.do("GET", "/api/audit?entry="+f1, "")
	if code != 200 || !strings.Contains(string(body), "wrong competitor") {
		t.Errorf("audit %d %s", code, body)
	}
	// The second routine of a pair has in its trail the one start and the one
	// publish of both, and its own result among its replays (18.2, 18.3, 23.7).
	var trail struct{ Entries []AuditEntry }
	org.getJSON("/api/audit?routine="+b1, &trail)
	kinds := map[string]int{}
	for _, e := range trail.Entries {
		kinds[e.Kind]++
	}
	if kinds["timer.start"] != 1 || kinds["publish"] != 1 {
		t.Errorf("the partner's trail %v", kinds)
	}
	var replay struct {
		Result domain.ResultRecord `json:"result"`
		Inputs []AuditEntry        `json:"inputs"`
	}
	if code := org.getJSON("/api/audit/result/"+b1+"/1", &replay); code != 200 || replay.Result.EntryID != b1 || replay.Result.Value != "8.20" || len(replay.Inputs) == 0 {
		t.Errorf("the partner's replay %d %+v", code, replay.Result)
	}
	_ = store.ActorSeat
}

func fmtJudge(n int) string { return "Judge " + itoa(int64(n)) }

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
