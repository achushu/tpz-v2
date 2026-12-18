package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"tpz/internal/domain"
)

// TestDevicesWithoutASeatCostTheRingsNothing (22.2): the tablets that wait
// at the join screen share one build of it, and a ring's scores and marks
// build nothing for them. A seat taken still reaches them.
func TestDevicesWithoutASeatCostTheRingsNothing(t *testing.T) {
	ts := newTestServer(t)
	var idle []*client
	for i := range 3 {
		c := dial(t, ts)
		c.hello(fmt.Sprint("Idle ", i))
		c.subscribe(ViewMe, ViewJoin)
		idle = append(idle, c)
	}
	// offered is the build of a view that a device was last offered.
	offered := func(c *client, view string) int64 {
		t.Helper()
		conns := ts.g.connectionsOf(c.identity.ID)
		if len(conns) != 1 {
			t.Fatalf("%d connections of %s", len(conns), c.identity.ID)
		}
		conns[0].mu.Lock()
		defer conns[0].mu.Unlock()
		return conns[0].subs[view].stamp.build
	}
	all := func(view string) (builds []int64) {
		for _, c := range idle {
			builds = append(builds, offered(c, view))
		}
		return builds
	}
	asked := all(ViewJoin)

	// Seats are taken and the ring begins: the join screen changes, and the
	// three are offered the one build of it.
	head, judge := ts.judging()
	began := all(ViewJoin)
	for i, b := range began {
		if b <= asked[i] {
			t.Errorf("idle device %d was offered no join view after the seats were taken (build %d, then %d)", i, asked[i], b)
		}
		if b != began[0] {
			t.Errorf("the join view was built for each device: builds %v", began)
		}
	}
	status := all(ViewMe)

	// A score is no change of theirs: nothing is built for them, and the
	// ring's own devices have it.
	before, headBefore := ts.g.builds.Load(), offered(head, ViewRing)
	if ans := judge.command("score.submit", ts.entries[0], domain.ScoreSubmit{Entry: ts.entries[0], Value: "8.5"}); !ans.Accepted {
		t.Fatalf("score %+v", ans)
	}
	if offered(head, ViewRing) <= headBefore {
		t.Error("the head judge was offered no ring view after the score")
	}
	if got := all(ViewJoin); fmt.Sprint(got) != fmt.Sprint(began) {
		t.Errorf("the join view was built for the idle devices after a score: builds %v, then %v", began, got)
	}
	if got := all(ViewMe); fmt.Sprint(got) != fmt.Sprint(status) {
		t.Errorf("the status view was built for the idle devices after a score: builds %v, then %v", status, got)
	}
	// The head judge's ring view and the judge's, where there were eight
	// views with the three devices' join and status views.
	if n := ts.g.builds.Load() - before; n != 2 {
		t.Errorf("%d views built for a score with two seated devices", n)
	}

	// A seat taken by another device is shown to them.
	other := dial(t, ts)
	other.hello("Tablet 2")
	if ans := other.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 2"].ID}); !ans.Accepted {
		t.Fatalf("claim %+v", ans)
	}
	held := func(d json.RawMessage) bool {
		var info domain.JoinInfo
		if json.Unmarshal(d, &info) != nil {
			return false
		}
		for _, r := range info.Rings {
			for _, s := range r.Seats {
				if s.ID == ts.seats["Judge 2"].ID {
					return s.Held
				}
			}
		}
		return false
	}
	for _, c := range idle {
		c.waitView(ViewJoin, held)
	}
	// And a device's own change is, though it holds no seat.
	ts.Do(organizer, &domain.DeviceLabel{Device: idle[0].identity.ID, Label: "Spare tablet"})
	idle[0].waitView(ViewMe, func(d json.RawMessage) bool { return bytes.Contains(d, []byte(`"Spare tablet"`)) })
}
