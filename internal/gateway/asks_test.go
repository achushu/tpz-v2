package gateway

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"tpz/internal/domain"
	"tpz/internal/engine"
	"tpz/internal/health"
)

// askRing is a ring of ten judges on an IWUF routine (A1-A3 on judges 1-3,
// B1-B4 on 4-7, C1-C3 on 8-10), with every seat connected: one judge of each
// kind of input, to ask the head judge to reopen it (7.11).
type askRing struct {
	*venue
	r     *vring
	entry string
}

func newAskRing(t *testing.T) *askRing {
	t.Helper()
	v := newVenue(t, 1, 10)
	r := v.rings[0]
	ev := v.event(r, "iw", "IWUF", iwufRef, "changquan", false, 2, []string{"312A+324B", "", "", ""})
	v.connect(r)
	a := &askRing{venue: v, r: r, entry: r.entries[ev][0]}
	a.goTo(a.entry)
	return a
}

func (a *askRing) goTo(entry string) {
	a.t.Helper()
	g := domain.RingGoto{Entry: entry}
	g.Ring, g.Expect, g.Confirm = a.r.id, a.current(a.r), domain.Confirmed
	if ans := a.r.hj.command("ring.goto", a.r.id, g); !ans.Accepted {
		a.t.Fatalf("goto: %+v", ans)
	}
}

// judge is the device in a panel position: "A1", "B2", "C3".
func (a *askRing) judge(position string) *client {
	a.t.Helper()
	for _, j := range a.r.judges {
		if ringViewOf(j).Position == position {
			return j
		}
	}
	a.t.Fatalf("no judge at %s", position)
	return nil
}

func (a *askRing) do(c *client, kind string, payload any) {
	a.t.Helper()
	if ans := c.command(kind, a.entry, payload); !ans.Accepted {
		a.t.Fatalf("%s: %+v", kind, ans)
	}
}

// submit gives the position's input: a score for B, a checklist for C, and
// for A a coded mark and Done.
func (a *askRing) submit(position string) {
	a.t.Helper()
	j := a.judge(position)
	switch position[0] {
	case 'A':
		mark := "m" + position
		a.do(j, "mark.add", domain.MarkAdd{Entry: a.entry, Mark: mark, At: j.now()})
		a.do(j, "mark.code", domain.MarkCode{Entry: a.entry, Mark: mark, Code: "10"})
		a.do(j, "marks.done", domain.MarksDone{Entry: a.entry})
	case 'B':
		a.do(j, "score.submit", domain.ScoreSubmit{Entry: a.entry, Value: "2.50"})
	case 'C':
		rv := ringViewOf(j)
		outcomes := make([]engine.Outcome, len(rv.Current[0].Declaration))
		for k := range outcomes {
			outcomes[k] = engine.Confirmed
		}
		a.do(j, "checklist.submit", domain.ChecklistSubmit{Entry: a.entry, Outcomes: outcomes})
	}
}

// ask sends the position's ask for the routine and waits until the server
// has handled it: a connection's messages are handled in order, and the
// heartbeat that follows is answered.
func (a *askRing) ask(position string) { a.askFor(a.judge(position), a.entry) }

func (a *askRing) askFor(c *client, entry string) {
	a.t.Helper()
	c.send(Inbound{Type: MsgNotice, Kind: "reopen-ask", Text: entry})
	c.heartbeat(health.Figures{AppVersion: "test", Visible: true})
}

// asks are the positions a client's view shows as asking, for the routine.
func (a *askRing) asks(c *client) string {
	a.t.Helper()
	rv := ringViewOf(c)
	for _, r := range rv.Current {
		if r.Entry == a.entry {
			return fmt.Sprint(r.ReopenAsks)
		}
	}
	return "not current"
}

func (a *askRing) want(step string, c *client, want string) {
	a.t.Helper()
	if got := a.asks(c); got != want {
		a.t.Errorf("%s: the view shows the asks %s, want %s", step, got, want)
	}
}

func (a *askRing) reopen(panel, position string) {
	a.t.Helper()
	a.do(a.r.hj, "panel.reopen", domain.PanelReopen{Entry: a.entry, Panel: panel, Position: position})
}

// A judge of each kind of input submits and asks. The head judge's view has
// every position that asked; a judge's has its own and no other.
func TestReopenAskReachesTheHeadJudge(t *testing.T) {
	a := newAskRing(t)
	for _, p := range []string{"A1", "A2", "B1", "B2", "C1"} {
		a.submit(p)
	}
	a.want("before any ask", a.r.hj, "[]")
	a.ask("B1")
	a.want("B1 asked", a.r.hj, "[B1]")
	a.want("B1 asked", a.judge("B1"), "[B1]")
	a.want("B1 asked", a.judge("B2"), "[]")
	a.want("B1 asked", a.judge("A1"), "[]")
	a.ask("C1")
	a.ask("A2")
	a.want("three asked", a.r.hj, "[A2 B1 C1]")
	a.want("three asked", a.judge("A2"), "[A2]")
	a.want("three asked", a.judge("C1"), "[C1]")
	a.want("three asked", a.judge("B1"), "[B1]")
	a.want("three asked", a.judge("A1"), "[]")
	a.want("three asked", a.judge("B2"), "[]")
	// A view asked for anew carries them too: they are part of the view.
	a.r.hj.subscribe(ViewRing)
	a.want("a snapshot", a.r.hj, "[A2 B1 C1]")
}

func TestReopenAskEndsWithTheReopen(t *testing.T) {
	a := newAskRing(t)
	for _, p := range []string{"A1", "B1", "B2", "C1"} {
		a.submit(p)
		a.ask(p)
	}
	a.want("all asked", a.r.hj, "[A1 B1 B2 C1]")
	// One position: its ask goes, the others stand.
	a.reopen("B", "1")
	a.want("B1 reopened", a.r.hj, "[A1 B2 C1]")
	a.want("B1 reopened", a.judge("B1"), "[]")
	a.want("B1 reopened", a.judge("B2"), "[B2]")
	// A panel: every ask of it.
	a.reopen("A", "")
	a.reopen("C", "")
	a.want("A and C reopened", a.r.hj, "[B2]")
	a.want("A and C reopened", a.judge("A1"), "[]")
	a.want("A and C reopened", a.judge("C1"), "[]")
}

func TestReopenAskEndsWithThePublish(t *testing.T) {
	a := newAskRing(t)
	for _, p := range []string{"B1", "B2", "B3", "B4", "A1", "A2", "A3", "C1", "C2", "C3"} {
		a.submit(p)
	}
	a.ask("B1")
	a.ask("A1")
	a.want("asked", a.r.hj, "[A1 B1]")
	a.publish(a.r, a.entry)
	a.want("published", a.r.hj, "[]")
	a.want("published", a.judge("B1"), "[]")
	a.want("published", a.judge("A1"), "[]")
}

func TestReopenAskEndsWhenTheRingMovesOn(t *testing.T) {
	a := newAskRing(t)
	a.submit("B1")
	a.ask("B1")
	a.want("asked", a.r.hj, "[B1]")
	first := a.entry
	a.next(a.r)
	a.want("moved on", a.r.hj, "not current")
	a.want("moved on", a.judge("B1"), "not current")
	// Nobody answered it: back on the routine, still unpublished and locked, it stands.
	a.goTo(first)
	a.want("back on the routine", a.r.hj, "[B1]")
	a.want("back on the routine", a.judge("B1"), "[B1]")
}

// A reset of the competition discards the inputs (13.10) and the asks with
// them: the position submits for the same routine again, and nobody asks.
func TestReopenAskEndsWithTheReset(t *testing.T) {
	a := newAskRing(t)
	a.submit("B1")
	a.ask("B1")
	a.want("asked", a.r.hj, "[B1]")
	a.ts.Do(organizer, &domain.CompetitionReset{Confirm: domain.Confirmed})
	a.goTo(a.entry)
	a.submit("B1")
	a.want("reset and submitted again", a.r.hj, "[]")
	a.want("reset and submitted again", a.judge("B1"), "[]")
}

// An ask that was answered does not come back when the position is locked
// again: after a reopen and a second submission, after a clear and a second
// submission, and after a publish and the routine's reopen (12).
func TestReopenAskDoesNotReturn(t *testing.T) {
	a := newAskRing(t)
	for _, p := range []string{"A1", "B1", "C1"} {
		a.submit(p)
		a.ask(p)
	}
	a.want("asked", a.r.hj, "[A1 B1 C1]")

	a.reopen("B", "1")
	a.submit("B1")
	a.reopen("A", "1")
	a.do(a.judge("A1"), "marks.done", domain.MarksDone{Entry: a.entry})
	a.want("reopened and submitted again", a.r.hj, "[C1]")
	a.want("reopened and submitted again", a.judge("B1"), "[]")
	a.want("reopened and submitted again", a.judge("A1"), "[]")

	a.do(a.r.hj, "panel.clear", domain.PanelClear{Entry: a.entry, Panel: "C", Confirm: domain.Confirmed})
	a.submit("C1")
	a.want("cleared and submitted again", a.r.hj, "[]")
	a.want("cleared and submitted again", a.judge("C1"), "[]")

	// A new ask after that stands, and a publish answers it for good.
	a.ask("B1")
	a.want("asked again", a.r.hj, "[B1]")
	for _, p := range []string{"B2", "B3", "B4", "A2", "A3", "C2", "C3"} {
		a.submit(p)
	}
	a.publish(a.r, a.entry)
	a.do(a.r.hj, "reopen", domain.Reopen{Entry: a.entry, Reason: "a protest"})
	a.want("published and the routine reopened", a.r.hj, "[]")
	a.want("published and the routine reopened", a.judge("B1"), "[]")
}

func TestReopenAskIsIgnoredWhenNothingIsLocked(t *testing.T) {
	a := newAskRing(t)
	revision := func(c *client) int {
		c.caughtUp(ViewRing)
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.revs[ViewRing]
	}
	before := revision(a.r.hj)
	check := func(step string) {
		t.Helper()
		a.want(step, a.r.hj, "[]")
		if now := revision(a.r.hj); now != before {
			t.Errorf("%s: the head judge was sent a view (revision %d, was %d)", step, now, before)
		}
	}
	// Nothing submitted; marks without Done; a reopened score.
	a.ask("B1")
	check("nothing submitted")
	j := a.judge("A1")
	a.do(j, "mark.add", domain.MarkAdd{Entry: a.entry, Mark: "m", At: j.now()})
	before = revision(a.r.hj)
	a.ask("A1")
	check("marks without Done")
	a.submit("B2")
	a.reopen("B", "2")
	before = revision(a.r.hj)
	a.ask("B2")
	check("a reopened score")
	// An entry that is not on the floor, and one that does not exist.
	a.submit("B1")
	before = revision(a.r.hj)
	a.askFor(a.judge("B1"), a.r.entries[a.r.events[len(a.r.events)-1]][1])
	a.askFor(a.judge("B1"), "nope")
	check("an entry not current")
	// The timekeeper and the head judge hold no judge's seat; a device with no seat holds none.
	a.askFor(a.r.tk, a.entry)
	a.askFor(a.r.hj, a.entry)
	loose := dial(t, a.ts)
	loose.hello("no seat")
	a.askFor(loose, a.entry)
	check("no judge's seat")
	// The ask that is in order still works after all that.
	a.ask("B1")
	a.want("B1 asked", a.r.hj, "[B1]")
}

// A seat standing by under the current event has no position, and so nothing to ask about.
func TestReopenAskFromASeatStandingBy(t *testing.T) {
	v := newVenue(t, 1, 10)
	r := v.rings[0]
	v.connect(r)
	entry := v.next(r) // the ring's USWU event: five score positions, five seats standing by
	var standby *client
	for _, j := range r.judges {
		if ringViewOf(j).Position == "standby" {
			standby = j
		}
	}
	if standby == nil {
		t.Fatal("no seat standing by")
	}
	standby.send(Inbound{Type: MsgNotice, Kind: "reopen-ask", Text: entry})
	standby.heartbeat(health.Figures{AppVersion: "test", Visible: true})
	if hv := v.headView(r); len(hv.Current) != 1 || len(hv.Current[0].ReopenAsks) != 0 {
		t.Errorf("asks %v", hv.Current)
	}
}

// The ask belongs to the seat (design §1, decision 6): a backup device that
// takes the judge's seat shows it, and a device that takes the head judge's
// seat has it in its view.
func TestReopenAskFollowsTheSeat(t *testing.T) {
	a := newAskRing(t)
	a.submit("B1")
	a.ask("B1")
	seat := ringViewOf(a.judge("B1")).Seat.ID

	backup := dial(t, a.ts)
	backup.hello("backup tablet")
	if ans := backup.command("seat.claim", "", domain.SeatClaim{Seat: seat, Confirm: domain.Confirmed}); !ans.Accepted {
		t.Fatalf("takeover: %+v", ans)
	}
	backup.subscribe(ViewRing)
	a.want("the backup device", backup, "[B1]")
	a.want("the backup device", a.r.hj, "[B1]")

	org := dial(t, a.ts)
	org.helloSession(a.ts.organizerToken())
	spare := dial(t, a.ts)
	w := spare.hello("spare laptop")
	if ans := org.command("seat.assign", "", domain.SeatAssign{Seat: a.r.seats["Head judge"].ID, Device: w.Device.ID}); !ans.Accepted {
		t.Fatalf("placing the spare laptop: %+v", ans)
	}
	spare.subscribe(ViewRing)
	a.want("the new head judge's device", spare, "[B1]")
}

// One ask a seat and routine: a second changes no view, so nobody is told twice.
func TestReopenAskTwiceChangesNothing(t *testing.T) {
	a := newAskRing(t)
	a.submit("B1")
	a.ask("B1")
	a.want("asked", a.r.hj, "[B1]")
	revisions := func() []int {
		var out []int
		for _, c := range slices.Concat([]*client{a.r.hj}, a.r.judges) {
			c.caughtUp(ViewRing)
			c.mu.Lock()
			out = append(out, c.revs[ViewRing])
			c.mu.Unlock()
		}
		return out
	}
	before := revisions()
	a.ask("B1")
	a.ask("B1")
	if now := revisions(); !slices.Equal(now, before) {
		t.Errorf("a second ask sent views: revisions %v, were %v", now, before)
	}
	a.want("asked again", a.r.hj, "[B1]")
}

// The ask is part of the view as it is sent, under its own name.
func TestReopenAskInTheViewAsSent(t *testing.T) {
	a := newAskRing(t)
	a.submit("B1")
	a.ask("B1")
	var sent struct {
		Current []struct {
			Asks []string `json:"reopen_asks"`
		} `json:"current"`
		Undo *int64 `json:"score_undo_ms"`
	}
	a.r.hj.caughtUp(ViewRing)
	a.r.hj.mu.Lock()
	data := a.r.hj.views[ViewRing]
	a.r.hj.mu.Unlock()
	if err := json.Unmarshal(data, &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent.Current) != 1 || fmt.Sprint(sent.Current[0].Asks) != "[B1]" {
		t.Errorf("reopen_asks as sent: %+v", sent.Current)
	}
	if sent.Undo == nil || *sent.Undo != 2000 {
		t.Errorf("score_undo_ms as sent: %v", sent.Undo)
	}
}

// With a pair on the floor a judge has two inputs submitted and asks for both
// (7.11, 23.5). Each ask stands under its own routine: the second does not
// take the place of the first, and a reopen answers the one it reopens.
func TestReopenAsksForBothRoutinesOfAPair(t *testing.T) {
	v := newVenue(t, 1, 5)
	r := v.rings[0]
	ev := v.event(r, "u", "USWU", uswuRef, "", true, 2, nil)
	v.connect(r)
	first := &askRing{venue: v, r: r, entry: r.entries[ev][0]}
	second := &askRing{venue: v, r: r, entry: r.entries[ev][1]}
	first.goTo(first.entry)
	if ans := r.hj.command("pair.form", r.id, domain.PairForm{Ring: r.id, Partner: second.entry, Expect: first.entry}); !ans.Accepted {
		t.Fatalf("pair: %+v", ans)
	}
	j := r.judges[0]
	rv := ringViewOf(j)
	if rv.Panel == nil || len(rv.Current) != 2 {
		t.Fatalf("judge 1 has no panel or no pair: position %q, %d routines", rv.Position, len(rv.Current))
	}
	position, asking := rv.Position, "["+rv.Position+"]"
	for _, a := range []*askRing{first, second} {
		a.do(j, "score.submit", domain.ScoreSubmit{Entry: a.entry, Value: "8.50"})
	}

	first.askFor(j, first.entry)
	first.want("the first asked", r.hj, asking)
	second.want("the first asked", r.hj, "[]")
	second.askFor(j, second.entry)
	for _, c := range []*client{r.hj, j} {
		first.want("both asked", c, asking)
		second.want("both asked", c, asking)
	}

	// The first ask again, as a screen that lost it would send it: nothing changes.
	first.askFor(j, first.entry)
	first.want("the first asked again", r.hj, asking)
	second.want("the first asked again", r.hj, asking)

	first.reopen(rv.Panel.ID, position[len(rv.Panel.ID):])
	for _, c := range []*client{r.hj, j} {
		first.want("the first reopened", c, "[]")
		second.want("the first reopened", c, asking)
	}
}

// Both routines of a pair published with one command (23.7): the publish
// answers the asks for both, the partner's too, and neither returns when its
// routine is reopened (12).
func TestReopenAsksOfAPairEndWithThePublishOfBoth(t *testing.T) {
	v := newVenue(t, 1, 5)
	r := v.rings[0]
	ev := v.event(r, "u", "USWU", uswuRef, "", true, 2, nil)
	v.connect(r)
	first := &askRing{venue: v, r: r, entry: r.entries[ev][0]}
	second := &askRing{venue: v, r: r, entry: r.entries[ev][1]}
	first.goTo(first.entry)
	if ans := r.hj.command("pair.form", r.id, domain.PairForm{Ring: r.id, Partner: second.entry, Expect: first.entry}); !ans.Accepted {
		t.Fatalf("pair: %+v", ans)
	}
	for _, a := range []*askRing{first, second} {
		for _, j := range r.judges {
			a.do(j, "score.submit", domain.ScoreSubmit{Entry: a.entry, Value: "8.50"})
		}
	}
	j := r.judges[0]
	asking := "[" + ringViewOf(j).Position + "]"
	for _, a := range []*askRing{first, second} {
		a.askFor(j, a.entry)
		a.want("asked", r.hj, asking)
	}

	ans := r.hj.command("publish", first.entry, domain.Publish{Entry: first.entry, Both: &domain.PublishPartner{Entry: second.entry}, At: r.hj.now()})
	if ans.Code != domain.CodeConfirmation {
		t.Fatalf("publish both: %+v", ans)
	}
	conf := ans.Details.(map[string]any)
	partner := conf["partner"].(map[string]any)
	first.do(r.hj, "publish", domain.Publish{Entry: first.entry, Result: conf["result"].(string), Confirm: domain.Confirmed, At: r.hj.now(),
		Both: &domain.PublishPartner{Entry: second.entry, Result: partner["result"].(string)}})

	for _, a := range []*askRing{first, second} {
		a.do(r.hj, "reopen", domain.Reopen{Entry: a.entry, Reason: "a protest"})
		a.want("published together and reopened", r.hj, "[]")
		a.want("published together and reopened", j, "[]")
	}
}
