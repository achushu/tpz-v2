package ring

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"tpz/internal/domain"
	"tpz/internal/store"
)

// TestRingStateSurvivesRestart (17.2): everything a ring holds — cursor,
// pair, timers, inputs, layouts, seat bindings — is in the store, so a new
// process over the same location sees the ring as it was.
func TestRingStateSurvivesRestart(t *testing.T) {
	w := newWorld(t, nil)
	c := &domain.RingNext{}
	c.Ring = w.ring
	w.Do(w.head, c)
	reg := &domain.DeviceRegister{Label: "tablet-1"}
	w.Do(organizer, reg)
	w.Do(organizer, &domain.SeatAssign{Seat: w.judges[0].ID, Device: reg.ID})
	w.Do(organizer, &domain.LayoutSet{Ring: w.ring, Ruleset: domain.RulesetRef{ID: "uswu-ten-point", Version: 1},
		Assignments: map[int]domain.Assignment{1: {Panel: "score", Position: 1}, 2: {Panel: "score", Position: 2}, 3: {Panel: "score", Position: 3}, 4: {Panel: "score", Position: 4}, 5: {}}})
	w.Do(w.head, &domain.TimerStart{Entry: w.entries[0], At: domain.Instant{Run: "r", Mono: time.Second, Wall: time.Now()}})
	w.Do(w.judges[0], &domain.ScoreSubmit{Entry: w.entries[0], Value: "8.1"})
	w.Do(w.head, &domain.AdjustmentAdd{Entry: w.entries[0], Value: "0.1", Reason: "x"})
	pf := &domain.PairForm{Ring: w.ring, Partner: w.entries[1], Expect: w.entries[0]}
	w.Do(w.head, pf)
	before := w.snapshot()

	w.Store.Close()
	s2, err := store.Open(w.Dir, domain.New(nil, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	w.Store = s2
	if after := w.snapshot(); after != before {
		t.Errorf("ring state after restart differs:\n%s\n---\n%s", after, before)
	}
	if err := s2.Verify(ctx); err != nil {
		t.Error(err)
	}
}

// snapshot renders the ring's state as text.
func (w *world) snapshot() string {
	var sb strings.Builder
	w.Store.Read(ctx, func(tx *sql.Tx) error {
		cur, _ := domain.GetCursor(tx, w.ring)
		fmt.Fprintf(&sb, "cursor %+v\n", cur)
		if p, _ := domain.ActivePair(tx, w.ring); p != nil {
			fmt.Fprintf(&sb, "pair %+v\n", *p)
		}
		seats, _ := domain.ListSeats(tx, w.ring)
		for _, s := range seats {
			fmt.Fprintf(&sb, "seat %+v\n", s)
		}
		layouts, _ := domain.RingLayouts(tx, domain.New(nil, nil).Rulesets(), w.ring)
		for _, l := range layouts {
			fmt.Fprintf(&sb, "layout %v %v %v\n", l.Edited, l.Valid, l.Assignments)
		}
		for _, e := range w.entries {
			tm, _ := domain.GetTimer(tx, e)
			in, _ := domain.GetInputs(tx, e)
			rt, _ := domain.GetRoutine(tx, e)
			timing := "none"
			if tm != nil {
				timing = fmt.Sprintf("start %v by %v stop %v", *tm.Start, tm.StartedBy, tm.Stop)
			}
			fmt.Fprintf(&sb, "entry %s routine %+v timer %s inputs %+v\n", e, rt, timing, in)
		}
		return nil
	})
	return sb.String()
}

// TestRingSurvivesAbruptTermination (17.4) kills a child that runs a ring
// through many routines at a random moment, then checks the ring is
// consistent: the state follows from the log, every published routine has
// an official result and a queued display entry, and the ring can carry on.
func TestRingSurvivesAbruptTermination(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 3; round++ {
		dir := t.TempDir()
		cmd := exec.Command(exe, "-test.run=TestRingScriptWriter", "-test.v")
		cmd.Env = append(os.Environ(), "TPZ_RING_WRITER="+dir)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		lines := make(chan string, 64)
		go func() {
			sc := bufio.NewScanner(out)
			for sc.Scan() {
				lines <- sc.Text()
			}
			close(lines)
		}()
		acked := int64(0)
		deadline := time.After(time.Duration(300+rand.Intn(900)) * time.Millisecond)
	read:
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					break read
				}
				if n, err := strconv.ParseInt(strings.TrimPrefix(line, "acked "), 10, 64); err == nil && strings.HasPrefix(line, "acked ") {
					acked = n
				}
			case <-deadline:
				break read
			}
		}
		cmd.Process.Kill()
		cmd.Wait()
		for range lines {
		}

		m := domain.New(nil, nil)
		s, err := store.Open(dir, m, nil)
		if err != nil {
			t.Fatalf("round %d: open after kill: %v", round, err)
		}
		if seq, _ := s.LastSeq(ctx); seq < acked {
			t.Errorf("round %d: %d acknowledged, %d stored", round, acked, seq)
		}
		if err := s.Verify(ctx); err != nil {
			t.Errorf("round %d: %v", round, err)
		}
		if err := s.Read(ctx, func(tx *sql.Tx) error {
			rings, _ := domain.ListRings(tx)
			if len(rings) == 0 {
				return nil // killed before setup finished
			}
			ring := rings[0].ID
			cur, err := domain.GetCursor(tx, ring)
			if err != nil {
				return err
			}
			if cur.EntryID != "" {
				if e, _ := domain.GetEntry(tx, cur.EntryID); e == nil {
					t.Errorf("round %d: cursor points at a missing entry", round)
				}
			}
			events, _ := domain.ListEvents(tx, ring)
			queue, _ := domain.DisplayQueue(tx, ring)
			published := 0
			for _, ev := range events {
				entries, _ := domain.ListEntries(tx, ev.ID)
				for _, en := range entries {
					rt, _ := domain.GetRoutine(tx, en.ID)
					res, _ := domain.LatestResult(tx, en.ID)
					if rt.State == domain.RoutinePublished {
						published++
						if res == nil || res.Status != domain.ResultOfficial {
							t.Errorf("round %d: published routine without an official result", round)
						}
					} else if res != nil && res.Status == domain.ResultOfficial {
						t.Errorf("round %d: unpublished routine with an official result", round)
					}
				}
			}
			if len(queue) != published {
				t.Errorf("round %d: %d published, %d queued for display", round, published, len(queue))
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		s.Close()
		t.Logf("round %d: %d acknowledged", round, acked)
	}
}

// TestRingScriptWriter is the child of TestRingSurvivesAbruptTermination.
func TestRingScriptWriter(t *testing.T) {
	dir := os.Getenv("TPZ_RING_WRITER")
	if dir == "" {
		t.Skip("not the ring writer")
	}
	m := domain.New(nil, nil)
	s, err := store.Open(dir, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	wr := bufio.NewWriter(os.Stdout)
	n := 0
	do := func(actor store.Actor, c domain.Command) store.Entry {
		n++
		e, err := m.Do(context.Background(), s, domain.Request{ID: fmt.Sprint("x", n), Actor: actor}, c)
		if err != nil {
			t.Fatalf("%s: %v", c.Kind(), err)
		}
		fmt.Fprintf(wr, "acked %d\n", e.Seq)
		wr.Flush()
		return e
	}
	do(organizer, &domain.CompetitionCreate{Name: "Crash"})
	ring := &domain.RingCreate{Key: "r", Name: "R"}
	do(organizer, ring)
	do(organizer, &domain.RingSeats{Ring: ring.ID, Judges: 4})
	ev := &domain.EventCreate{Key: "e", Name: "E", Ring: ring.ID, Ruleset: domain.RulesetRef{ID: "uswu-ten-point", Version: 1}}
	do(organizer, ev)
	var head store.Actor
	var judges []store.Actor
	s.Read(context.Background(), func(tx *sql.Tx) error {
		seats, _ := domain.ListSeats(tx, ring.ID)
		for _, st := range seats {
			a := store.Actor{Kind: store.ActorSeat, ID: st.ID}
			if st.Kind == domain.SeatHead {
				head = a
			} else {
				judges = append(judges, a)
			}
		}
		return nil
	})
	for i := 0; ; i++ {
		c := &domain.CompetitorCreate{Name: fmt.Sprint("C", i)}
		do(organizer, c)
		en := &domain.EntryCreate{Event: ev.ID, Competitor: c.ID}
		do(organizer, en)
		next := &domain.RingNext{}
		next.Ring = ring.ID
		if i > 0 {
			var cur *domain.Cursor
			s.Read(context.Background(), func(tx *sql.Tx) error { cur, _ = domain.GetCursor(tx, ring.ID); return nil })
			next.Expect = cur.EntryID
		}
		do(head, next)
		for _, j := range judges {
			do(j, &domain.ScoreSubmit{Entry: en.ID, Value: fmt.Sprintf("8.%d", i%10)})
		}
		do(head, &domain.Publish{Entry: en.ID, Result: fmt.Sprintf("8.%d0", i%10), Confirm: domain.Confirmed, At: domain.Instant{Run: "r", Wall: time.Now()}})
	}
}
