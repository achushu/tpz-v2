package gateway

import (
	"bytes"
	"encoding/json"
	"testing"

	"tpz/internal/domain"
)

// TestARefreshReadsARingOnce (22.2): the views of a ring's seats are made
// from one read of the ring in a refresh, and each is what the seat is shown
// when the ring is read for it alone. A command committed between two builds
// of the refresh is in the later one: the ring is read again, because what
// was read is of a state the later build does not see (16.2).
func TestARefreshReadsARingOnce(t *testing.T) {
	ts := newTestServer(t)
	head, judge := ts.judging()
	second := dial(t, ts)
	second.hello("Tablet 2")
	if ans := second.command("seat.claim", "", domain.SeatClaim{Seat: ts.seats["Judge 2"].ID}); !ans.Accepted {
		t.Fatalf("claim %+v", ans)
	}
	second.subscribe(ViewRing)
	conn := func(c *client) *conn {
		t.Helper()
		conns := ts.g.connectionsOf(c.identity.ID)
		if len(conns) != 1 {
			t.Fatalf("%d connections of %s", len(conns), c.identity.ID)
		}
		return conns[0]
	}
	build := func(c *client, cache *viewCache) built {
		t.Helper()
		b, err := conn(c).compute(ViewRing, cache)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	scores := func(b built) int {
		t.Helper()
		var v domain.RingView
		if err := json.Unmarshal(b.data, &v); err != nil {
			t.Fatal(err)
		}
		if len(v.Current) != 1 {
			t.Fatalf("%d current routines", len(v.Current))
		}
		if v.Current[0].Inputs == nil {
			return 0
		}
		return len(v.Current[0].Inputs.Scores)
	}

	cache := ts.g.newViewCache()
	first := build(head, cache)
	read := cache.rings[ts.ring]
	if read.state == nil || read.seq != first.stamp.seq {
		t.Fatalf("the ring was kept as read at %d, with the head judge's view of %d", read.seq, first.stamp.seq)
	}
	own := build(judge, cache)
	if again := cache.rings[ts.ring]; again.state != read.state {
		t.Error("the ring was read again for the judge, with nothing committed since")
	}
	if alone := build(judge, nil); !bytes.Equal(own.data, alone.data) {
		t.Errorf("the judge's view from the ring's one read\n%s\nread for the judge alone\n%s", own.data, alone.data)
	}
	if alone := build(head, nil); !bytes.Equal(first.data, alone.data) {
		t.Errorf("the head judge's view from the ring's one read\n%s\nread for the head judge alone\n%s", first.data, alone.data)
	}

	// A score is committed while the refresh is on its way through the seats.
	if ans := second.command("score.submit", ts.entries[0], domain.ScoreSubmit{Entry: ts.entries[0], Value: "8.5"}); !ans.Accepted {
		t.Fatalf("score %+v", ans)
	}
	later := build(second, cache)
	if later.stamp.seq <= first.stamp.seq {
		t.Fatalf("the later view is of state %d, the first of %d", later.stamp.seq, first.stamp.seq)
	}
	if n := scores(later); n != 1 {
		t.Errorf("the judge's view, stamped with the state after the score, shows %d scores of the judge's own", n)
	}
	if again := cache.rings[ts.ring]; again.state == read.state || again.seq != later.stamp.seq {
		t.Errorf("the ring is kept as read at %d after a build of state %d", again.seq, later.stamp.seq)
	}
}
