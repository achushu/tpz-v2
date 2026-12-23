package gateway

import (
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
)

// A judge's earlier results (7.12) as they are sent, and what a judge is told
// of a reopen (7.14).

// judgedOf is a judge's judged view in short: each routine's competitor and
// own score.
func judgedOf(c *client) string {
	c.t.Helper()
	var v domain.JudgedView
	c.view(ViewJudged, &v)
	var out []string
	for _, e := range v.Events {
		for _, r := range e.Results {
			out = append(out, r.Competitor+" "+r.Own)
		}
	}
	return strings.Join(out, ", ")
}

func TestJudgedViewGoesToJudgesOnly(t *testing.T) {
	a := newAskRing(t)
	b1, b2, a1 := a.judge("B1"), a.judge("B2"), a.judge("A1")
	for _, j := range []*client{b1, b2, a1} {
		j.subscribe(ViewJudged)
	}
	// offered says which build of the view the judge's connection was last offered.
	offered := func(c *client) int64 {
		c.server.mu.Lock()
		defer c.server.mu.Unlock()
		return c.server.subs[ViewJudged].stamp.build
	}
	want := func(when string, c *client, want string) {
		t.Helper()
		if got := judgedOf(c); got != want {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	want("before any result", b1, "")

	// Inputs, the timer and the head judge's part build nothing: the ring is not read for it.
	before := offered(b1)
	a.do(b1, "score.submit", domain.ScoreSubmit{Entry: a.entry, Value: "2.51"})
	a.do(b2, "score.submit", domain.ScoreSubmit{Entry: a.entry, Value: "2.62"})
	for _, p := range []string{"B3", "B4", "A1", "A2", "A3", "C1", "C2", "C3"} {
		a.submit(p)
	}
	a.do(a.r.hj, "adjustment.add", domain.AdjustmentAdd{Entry: a.entry, Value: "0.1", Reason: "uniform"})
	a.do(a.r.hj, "panel.reopen", domain.PanelReopen{Entry: a.entry, Panel: "B", Position: "1"})
	a.do(b1, "score.submit", domain.ScoreSubmit{Entry: a.entry, Value: "2.51"})
	a.do(a.r.hj, "timer.start", domain.TimerStart{Entry: a.entry, At: a.r.hj.now()})
	a.do(a.r.hj, "timer.stop", domain.TimerStop{Entry: a.entry, At: a.r.hj.now()})
	if now := offered(b1); now != before {
		t.Errorf("the view was built for a routine's inputs: build %d, then %d", before, now)
	}

	// A publish sends each judge the judge's own score, and nobody else's.
	name := ringViewOf(b1).Current[0].Competitor.Name
	a.publish(a.r, a.entry)
	want("published", b1, name+" 2.51")
	want("published", b2, name+" 2.62")
	want("a judge who gives no score", a1, "")
	b1.mu.Lock()
	sent := string(b1.views[ViewJudged])
	b1.mu.Unlock()
	if strings.Contains(sent, "2.62") {
		t.Errorf("judge B1 was sent another's score: %s", sent)
	}

	// The ring moves on within the event, and the results stay; a reopen takes the routine out.
	first := a.entry
	a.next(a.r)
	want("the next routine", b1, name+" 2.51")
	a.goTo(first)
	if ans := a.r.hj.command("reopen", first, domain.Reopen{Entry: first, Reason: "a wrong score"}); !ans.Accepted {
		t.Fatalf("reopen: %+v", ans)
	}
	want("reopened", b1, "")
	a.publish(a.r, first)
	want("published again", b1, name+" 2.51")

	// Another event on the floor.
	ev := a.event(a.r, "us-other", "USWU", uswuRef, "", false, 1, nil)
	a.goTo(a.r.entries[ev][0])
	want("another event", b1, "")

	// Nobody but a judge has the view.
	for name, c := range map[string]*client{"the head judge": a.r.hj} {
		if _, err := c.server.compute(ViewJudged, nil); err == nil {
			t.Errorf("%s was built a judge's earlier results", name)
		}
	}
}

// A device given another kind of seat while it was away asks, when it is back,
// for the views it had (4.5). It gets those of its seat, and no error for the
// judged view, which would stand on its screen until it is dismissed.
func TestJudgedViewAskedForFromAnotherSeatIsNoError(t *testing.T) {
	a := newAskRing(t)
	for name, c := range map[string]*client{"the timekeeper": a.r.tk, "the head judge": a.r.hj} {
		c.caughtUp(ViewRing)
		c.send(Inbound{Type: MsgSubscribe, Views: []string{ViewJudged, ViewRing}})
		// The views are answered in the order asked: the ring's comes after whatever the judged one brings.
		timeout := time.After(patience(5 * time.Second))
		for done := false; !done; {
			select {
			case m, ok := <-c.in:
				switch {
				case !ok:
					t.Fatalf("%s: the connection closed", name)
				case m.Type == MsgError:
					t.Errorf("%s is sent an error: %s", name, m.Message)
				case m.Type == MsgView && m.View == ViewJudged:
					t.Errorf("%s is sent a judge's earlier results", name)
				case m.Type == MsgView && m.View == ViewRing && m.Snapshot:
					done = true
				}
			case <-timeout:
				t.Fatalf("%s: no snapshot of the ring", name)
			}
		}
	}
}

func TestReopenedPanelIsTold(t *testing.T) {
	a := newAskRing(t)
	for _, p := range []string{"A1", "B1", "B2", "C1"} {
		a.submit(p)
	}
	// told says whether the judge's view of the routine has the whole panel reopened.
	want := func(when, position string, want bool) {
		t.Helper()
		for _, r := range ringViewOf(a.judge(position)).Current {
			if r.Entry == a.entry && r.ReopenedPanel != want {
				t.Errorf("%s: %s is told of the whole panel: %t, want %t", when, position, r.ReopenedPanel, want)
			}
		}
	}
	want("submitted", "B1", false)
	a.reopen("B", "1")
	want("one position", "B1", false)
	want("one position", "B2", false)
	a.reopen("B", "")
	want("the panel", "B1", true)
	want("the panel", "B2", true)
	want("another panel", "A1", false)
	for _, r := range a.headView(a.r).Current {
		if r.ReopenedPanel {
			t.Error("the head judge's view has it, whose panel it is not")
		}
	}
	a.reopen("A", "")
	a.reopen("C", "")
	want("the A panel", "A1", true)
	want("the C panel", "C1", true)

	// Submitted again it is answered; reopened alone afterwards, it is the position's.
	a.submit("B1")
	want("submitted again", "B1", false)
	want("submitted again", "B2", true)
	a.reopen("B", "1")
	want("the position after the panel", "B1", false)
	want("the position after the panel", "B2", true)
	// And the panel's again when all of it is.
	a.submit("B1")
	a.reopen("B", "")
	want("the panel after the position", "B1", true)

	// A publish ends it: reopened for review, a position is reopened alone.
	a.do(a.judge("A1"), "marks.done", domain.MarksDone{Entry: a.entry})
	for _, p := range []string{"A2", "A3", "B1", "B2", "B3", "B4", "C1", "C2", "C3"} {
		a.submit(p)
	}
	a.publish(a.r, a.entry)
	want("published", "B2", false)
	a.do(a.r.hj, "reopen", domain.Reopen{Entry: a.entry, Reason: "a wrong score"})
	a.reopen("B", "2")
	want("after the publish", "B2", false)
}
