package gateway

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/domain/domaintest"
	"tpz/internal/engine"
	"tpz/internal/health"
	"tpz/internal/store"
)

// A venue is a multi-ring competition with simulated devices in every
// seat, for the soak tests (task 50) and the full scripted competition
// (task 51). It builds on the single-ring testServer: rings, events,
// competitors and entries are created through the model as the organizer
// would, devices connect over real WebSockets and claim their seats, and
// routines run through the protocol — timer, inputs, publish — exactly as
// the browser applications send them.

var (
	uswuRef = domain.RulesetRef{ID: "uswu-ten-point", Version: 1}
	iwufRef = domain.RulesetRef{ID: "iwuf-2024", Version: 1}
)

type venue struct {
	t     *testing.T
	ts    *testServer
	rings []*vring
	comps int
}

// vring is one ring with its seats and devices.
type vring struct {
	id, key string
	seats   map[string]domain.Seat
	hj, tk  *client
	judges  []*client // by seat number, 1-based in seats; index 0 is Judge 1
	display *client
	events  []string            // event ids in running order
	entries map[string][]string // entry ids by event id
	names   map[string]string   // competitor name by entry id
}

// newVenue makes a competition with the given number of rings, each with
// the given judge seats and a timekeeper. Ring 1 is the testServer's.
func newVenue(t *testing.T, rings, judges int) *venue {
	t.Helper()
	ts := newTestServer(t)
	v := &venue{t: t, ts: ts}
	// The testServer's ring gets the asked seat count and keeps its event.
	ts.Do(organizer, &domain.RingSeats{Ring: ts.ring, Judges: judges, Timekeeper: true})
	r1 := &vring{id: ts.ring, key: "ring-1", entries: map[string][]string{}, names: map[string]string{}}
	var ev []domain.Event
	ts.Store.Read(ctx, func(tx *sql.Tx) error { ev, _ = domain.ListEvents(tx, ts.ring); return nil })
	for _, e := range ev {
		if e.RingID == ts.ring {
			r1.events = append(r1.events, e.ID)
			r1.entries[e.ID] = append([]string(nil), ts.entries...)
			for i, id := range ts.entries {
				r1.names[id] = fmt.Sprint("Competitor ", i)
			}
		}
	}
	v.rings = append(v.rings, r1)
	v.comps = 3
	for n := 2; n <= rings; n++ {
		rc := &domain.RingCreate{Key: fmt.Sprint("ring-", n), Name: fmt.Sprint("Ring ", n)}
		ts.Do(organizer, rc)
		ts.Do(organizer, &domain.RingSeats{Ring: rc.ID, Judges: judges, Timekeeper: true})
		v.rings = append(v.rings, &vring{id: rc.ID, key: rc.Key, entries: map[string][]string{}, names: map[string]string{}})
	}
	for _, r := range v.rings {
		v.loadSeats(r)
	}
	return v
}

func (v *venue) loadSeats(r *vring) {
	r.seats = map[string]domain.Seat{}
	v.ts.Store.Read(ctx, func(tx *sql.Tx) error {
		list, _ := domain.ListSeats(tx, r.id)
		for _, st := range list {
			r.seats[st.Label()] = st
		}
		return nil
	})
}

// event adds an event to a ring, with entries for new competitors.
func (v *venue) event(r *vring, key, name string, ref domain.RulesetRef, style string, pairing bool, entries int, declared []string) string {
	v.t.Helper()
	ev := &domain.EventCreate{Key: key, Name: name, Ring: r.id, Ruleset: ref, Style: style}
	if pairing {
		ev.PairingAllowed = ptr(true)
	}
	v.ts.Do(organizer, ev)
	r.events = append(r.events, ev.ID)
	for i := 0; i < entries; i++ {
		v.entry(r, ev.ID, key, declared)
	}
	return ev.ID
}

// entry adds a new competitor and an entry for it.
func (v *venue) entry(r *vring, eventID, eventKey string, declared []string) string {
	v.t.Helper()
	v.comps++
	name := fmt.Sprintf("Athlete %d", v.comps)
	c := &domain.CompetitorCreate{Key: fmt.Sprint("a", v.comps), Name: name, Bib: fmt.Sprint(100 + v.comps)}
	v.ts.Do(organizer, c)
	en := &domain.EntryCreate{Key: fmt.Sprintf("%s/%s", eventKey, c.Key), Event: eventID, Competitor: c.ID, Declared: declared}
	v.ts.Do(organizer, en)
	r.entries[eventID] = append(r.entries[eventID], en.ID)
	r.names[en.ID] = name
	return en.ID
}

// connect seats a device in every seat of a ring and opens its display.
func (v *venue) connect(r *vring) {
	v.t.Helper()
	r.hj = v.device(fmt.Sprintf("%s head", r.key), r.seats["Head judge"].ID)
	r.tk = v.device(fmt.Sprintf("%s timekeeper", r.key), r.seats["Timekeeper"].ID)
	r.judges = nil
	for n := 1; ; n++ {
		seat, ok := r.seats[fmt.Sprint("Judge ", n)]
		if !ok {
			break
		}
		r.judges = append(r.judges, v.device(fmt.Sprintf("%s tablet %d", r.key, n), seat.ID))
	}
	r.hj.subscribe(ViewRing)
	for _, j := range r.judges {
		j.subscribe(ViewRing)
	}
	v.openDisplay(r)
}

// openDisplay opens a ring's display on a connection of its own.
func (v *venue) openDisplay(r *vring) {
	v.t.Helper()
	r.display = dial(v.t, v.ts)
	r.display.send(Inbound{Type: MsgHello, Display: r.id})
	r.display.expect(MsgWelcome)
	r.display.subscribe(ViewDisplay + ":" + r.id)
}

// device dials, says hello, claims a seat and takes two heartbeats so that
// it has a clock estimate (6.6).
func (v *venue) device(label, seat string) *client {
	v.t.Helper()
	c := dial(v.t, v.ts)
	c.hello(label)
	if ans := c.command("seat.claim", "", domain.SeatClaim{Seat: seat}); !ans.Accepted {
		v.t.Fatalf("%s claim: %+v", label, ans)
	}
	c.heartbeat(health.Figures{AppVersion: "test", Visible: true})
	c.heartbeat(health.Figures{AppVersion: "test", Visible: true})
	return c
}

// reconnect replaces a client's connection with a new one holding the same
// identity (16.2, 4.8), to the venue's current server.
func (v *venue) reconnect(c *client) *client {
	v.t.Helper()
	c.close()
	n := dial(v.t, v.ts)
	n.identity = c.identity
	n.n = c.n
	n.hello("")
	n.heartbeat(health.Figures{AppVersion: "test", Visible: true})
	n.heartbeat(health.Figures{AppVersion: "test", Visible: true})
	return n
}

// reconnectRing reconnects every device of a ring and resubscribes.
func (v *venue) reconnectRing(r *vring) {
	v.t.Helper()
	r.hj = v.reconnect(r.hj)
	r.tk = v.reconnect(r.tk)
	for i := range r.judges {
		r.judges[i] = v.reconnect(r.judges[i])
		r.judges[i].subscribe(ViewRing)
	}
	r.hj.subscribe(ViewRing)
	r.display.close()
	v.openDisplay(r)
}

// current reads the ring's current entry from the head judge's view.
func (v *venue) current(r *vring) string {
	var cur domain.Cursor
	v.ts.Store.Read(ctx, func(tx *sql.Tx) error {
		if c, _ := domain.GetCursor(tx, r.id); c != nil {
			cur = *c
		}
		return nil
	})
	return cur.EntryID
}

// next moves the ring on (5.3).
func (v *venue) next(r *vring) string {
	v.t.Helper()
	n := domain.RingNext{}
	n.Ring, n.Expect, n.Confirm = r.id, v.current(r), domain.Confirmed
	if ans := r.hj.command("ring.next", r.id, n); !ans.Accepted {
		v.t.Fatalf("%s next: %+v", r.key, ans)
	}
	return v.current(r)
}

// headView decodes the head judge's ring view.
func (v *venue) headView(r *vring) domain.RingView {
	v.t.Helper()
	var hv domain.RingView
	r.hj.view(ViewRing, &hv)
	return hv
}

// ringView decodes a judge's ring view.
func ringViewOf(c *client) domain.RingView {
	var rv domain.RingView
	c.view(ViewRing, &rv)
	return rv
}

// publish publishes the current routine through the confirmation (11.5),
// returning the result value.
func (v *venue) publish(r *vring, entry string) string {
	v.t.Helper()
	ans := r.hj.command("publish", entry, domain.Publish{Entry: entry, At: r.hj.now()})
	if ans.Code != domain.CodeConfirmation {
		v.t.Fatalf("%s publish %s: %+v", r.key, entry, ans)
	}
	conf := ans.Details.(map[string]any)
	result := conf["result"].(string)
	if ans := r.hj.command("publish", entry, domain.Publish{Entry: entry, Result: result, Confirm: domain.Confirmed, At: r.hj.now()}); !ans.Accepted {
		v.t.Fatalf("%s confirmed publish: %+v", r.key, ans)
	}
	return result
}

// runUSWU runs one USWU routine: timer, a score from every seated judge,
// publish. The scores are 7.00 plus a tenth per judge, shifted by n.
func (v *venue) runUSWU(r *vring, entry string, n int) string {
	v.t.Helper()
	if ans := r.tk.command("timer.start", entry, domain.TimerStart{Entry: entry, At: r.tk.now()}); !ans.Accepted {
		v.t.Fatalf("%s start: %+v", r.key, ans)
	}
	for i, j := range r.judges {
		if rv := ringViewOf(j); rv.Panel == nil || rv.Panel.Input != "score" {
			continue // a seat the layout leaves standing by
		}
		value := fmt.Sprintf("%d.%02d", 7+(n+i)%3, (i*10+n*7)%100)
		if ans := j.command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: value}); !ans.Accepted {
			v.t.Fatalf("%s judge %d score: %+v", r.key, i+1, ans)
		}
	}
	if ans := r.tk.command("timer.stop", entry, domain.TimerStop{Entry: entry, At: r.tk.now()}); !ans.Accepted {
		v.t.Fatalf("%s stop: %+v", r.key, ans)
	}
	return v.publish(r, entry)
}

// runIWUF runs one IWUF routine with ten judges: A judges mark and code
// two deductions each and say Done (8.8), B judges score, C judges confirm
// every declared element (9.3); then publish.
func (v *venue) runIWUF(r *vring, entry string, n int) string {
	v.t.Helper()
	if ans := r.tk.command("timer.start", entry, domain.TimerStart{Entry: entry, At: r.tk.now()}); !ans.Accepted {
		v.t.Fatalf("%s start: %+v", r.key, ans)
	}
	for i, j := range r.judges {
		rv := ringViewOf(j)
		if rv.Panel == nil {
			continue
		}
		switch rv.Panel.Input {
		case "timed-marks":
			for k, code := range []string{"01", "10"} {
				at := j.now()
				at.Mono += time.Duration(k+1) * time.Second
				mark := fmt.Sprintf("m%d-%d", i, k)
				if ans := j.command("mark.add", entry, domain.MarkAdd{Entry: entry, Mark: mark, At: at}); !ans.Accepted {
					v.t.Fatalf("%s judge %d mark: %+v", r.key, i+1, ans)
				}
				if ans := j.command("mark.code", entry, domain.MarkCode{Entry: entry, Mark: mark, Code: code}); !ans.Accepted {
					v.t.Fatalf("%s judge %d code: %+v", r.key, i+1, ans)
				}
			}
			if ans := j.command("marks.done", entry, domain.MarksDone{Entry: entry}); !ans.Accepted {
				v.t.Fatalf("%s judge %d done: %+v", r.key, i+1, ans)
			}
			// The judge's own time graph (8.10): its view carries its panel's
			// time line with its own two marks, and nothing that tells of the
			// other positions' marks, which here agree with it on both codes.
			var own *domain.MarkTimeline
			j.waitView(ViewRing, func(d json.RawMessage) bool {
				var rv domain.RingView
				if json.Unmarshal(d, &rv) != nil {
					return false
				}
				for k := range rv.Current {
					if tls := rv.Current[k].MarkTimelines; rv.Current[k].Entry == entry && len(tls) == 1 && len(tls[0].Marks) == 2 && tls[0].Marks[1].Code != "" {
						own = &tls[0]
						return true
					}
				}
				return false
			})
			if own.Panel != rv.Panel.ID || !own.Timed || own.Positions != 3 || own.Deductions == nil || len(own.Deductions) != 0 || own.HeadJudge != nil {
				v.t.Errorf("%s judge %d's own time line %+v", r.key, i+1, own)
			}
			for _, m := range own.Marks {
				if own.Panel+m.Position != rv.Position || !strings.Contains(m.ID, fmt.Sprintf("m%d-", i)) {
					v.t.Errorf("%s judge %d (%s) is sent the mark %+v", r.key, i+1, rv.Position, m)
				}
			}
		case "score":
			if ans := j.command("score.submit", entry, domain.ScoreSubmit{Entry: entry, Value: fmt.Sprintf("2.%d0", 5+(i+n)%4)}); !ans.Accepted {
				v.t.Fatalf("%s judge %d score: %+v", r.key, i+1, ans)
			}
		case "checklist":
			var cur *domain.ViewRoutine
			for k := range rv.Current {
				if rv.Current[k].Entry == entry {
					cur = &rv.Current[k]
				}
			}
			if cur == nil {
				v.t.Fatalf("%s judge %d does not see %s", r.key, i+1, entry)
			}
			outcomes := make([]engine.Outcome, len(cur.Declaration))
			for k := range outcomes {
				outcomes[k] = engine.Confirmed
			}
			if ans := j.command("checklist.submit", entry, domain.ChecklistSubmit{Entry: entry, Outcomes: outcomes}); !ans.Accepted {
				v.t.Fatalf("%s judge %d checklist: %+v", r.key, i+1, ans)
			}
		}
	}
	if ans := r.tk.command("timer.stop", entry, domain.TimerStop{Entry: entry, At: r.tk.now()}); !ans.Accepted {
		v.t.Fatalf("%s stop: %+v", r.key, ans)
	}
	return v.publish(r, entry)
}

// result reads an entry's latest result.
func (v *venue) result(entry string) *domain.ResultRecord {
	var rec *domain.ResultRecord
	v.ts.Store.Read(ctx, func(tx *sql.Tx) error { rec, _ = domain.LatestResult(tx, entry); return nil })
	return rec
}

// crash terminates the server abruptly and starts a new one over the same
// location (17.2, 17.4): the HTTP server closes with every connection, the
// store and monitor are reopened by a new gateway, and the venue's devices
// are reconnected with their identities.
func (v *venue) crash() {
	v.t.Helper()
	t := v.t
	ts := v.ts
	dir := ts.Store.Location()
	ts.http.Close()
	ts.g.Close() // what a crash would end with the program
	ts.mon.Close()
	ts.Store.Close()
	w := domaintest.Open(t, dir, nil)
	s, m := w.Store, w.Model
	mon, err := health.Open(dir, func(device string) (bool, string, string) {
		var seat *domain.Seat
		s.Read(ctx, func(tx *sql.Tx) error { seat, _ = domain.SeatOfDevice(tx, device); return nil })
		if seat == nil {
			return false, "", ""
		}
		return true, seat.Label(), seat.RingID
	})
	if err != nil {
		t.Fatal(err)
	}
	g := New(s, m, mon)
	g.AllowInsecureOrigins = true
	g.Logf = func(format string, args ...any) { t.Logf(format, args...) }
	g.Version = ts.g.Version
	srv := httptest.NewServer(g.Handler())
	g.Address = srv.URL
	t.Cleanup(func() { g.Close(); srv.Close(); mon.Close() }) // before the world closes its store
	ts.World, ts.g, ts.mon, ts.http = w, g, mon, srv
	for _, r := range v.rings {
		if r.hj != nil {
			v.reconnectRing(r)
		}
	}
}

// storeBytes is the size of the competition store on disk.
func (v *venue) storeBytes() int64 {
	var n int64
	for _, suffix := range []string{"", "-wal"} {
		if fi, err := os.Stat(filepath.Join(v.ts.Store.Location(), store.DatabaseFile+suffix)); err == nil {
			n += fi.Size()
		}
	}
	return n
}

// healthRows counts the stored health samples.
func (v *venue) healthRows() int {
	var n int
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(v.ts.Store.Location(), "devices", "health.sqlite")))
	if err != nil {
		return -1
	}
	defer db.Close()
	db.QueryRow("SELECT count(*) FROM samples").Scan(&n)
	return n
}

// waitScores waits until the head judge's view shows n scores for the entry.
func (v *venue) waitScores(r *vring, entry string, n int) {
	v.t.Helper()
	r.hj.waitView(ViewRing, func(d json.RawMessage) bool {
		var rv domain.RingView
		if json.Unmarshal(d, &rv) != nil {
			return false
		}
		for _, c := range rv.Current {
			if c.Entry == entry && c.Inputs != nil && len(c.Inputs.Scores) >= n {
				return true
			}
		}
		return false
	})
}

// seen waits until every judge of the ring has been sent the entry as its
// ring's current one. A command's answer comes when the ring's views were
// queued for its connections, and says nothing of what the other devices
// have read by then: a judge's view read at once can be the one from before.
func (v *venue) seen(r *vring, entry string) {
	v.t.Helper()
	for _, j := range r.judges {
		j.waitView(ViewRing, func(d json.RawMessage) bool {
			var rv domain.RingView
			if json.Unmarshal(d, &rv) != nil {
				return false
			}
			for _, c := range rv.Current {
				if c.Entry == entry {
					return true
				}
			}
			return false
		})
	}
}

// waitDisplayed waits until the ring's display shows the entry's result.
func (v *venue) waitDisplayed(r *vring, entry string) {
	v.t.Helper()
	r.display.waitView(ViewDisplay+":"+r.id, func(d json.RawMessage) bool {
		return strings.Contains(string(d), `"entry":"`+entry+`"`) && strings.Contains(string(d), `"value":"`)
	})
}

// drain discards a client's incoming messages until stop is closed, for
// clients that only listen.
func drain(c *client, stop <-chan struct{}) {
	go func() {
		for {
			select {
			case <-stop:
				return
			case _, ok := <-c.in:
				if !ok {
					return
				}
			}
		}
	}()
}
