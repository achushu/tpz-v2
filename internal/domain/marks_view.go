package domain

import (
	"slices"
	"sort"
	"time"

	"tpz/internal/ruleset"
)

// The head judge's time graph of a timed-marks panel (11.14): every mark of
// every position on one time line, with the deductions that stand. The server
// places the marks and names the matches; the client only draws them.
//
// A judge of a timed-marks panel has a time graph too (8.10): the same line
// with the judge's own marks alone. Judging is independent, so it carries
// nothing that another position's marks decide: no other mark, no deduction
// that stands, no deduction of the head judge's, and, while the routine is
// not timed, offsets from the judge's own earliest mark.

// MarkTimeline is one timed-marks panel's marks on a common time line: every
// position's for the head judge and the organizer, one position's own for
// its judge.
type MarkTimeline struct {
	Panel string `json:"panel"`
	// Positions is the panel size under the event's layout: one line each,
	// whether or not the position has marked.
	Positions int `json:"positions"`
	// Timed says the offsets are from the timer's start; otherwise they are
	// from the earliest mark on the line, which is then at zero.
	Timed bool `json:"timed"`
	// Stop is the timer's stop on the same line, when it has stopped.
	Stop  *time.Duration `json:"stop,omitempty"`
	Marks []TimelineMark `json:"marks"`
	// Deductions are the agreements that stand (10.4), in order. A judge's
	// own time graph has none: they would tell of the other positions' marks.
	Deductions []TimelineDeduction `json:"deductions"`
	// HeadJudge are the deductions of this panel the head judge made by code
	// (11.3), in the order they were applied. They have no place on the line.
	HeadJudge []TimelineHeadDeduction `json:"head_judge,omitempty"`
}

// TimelineHeadDeduction is a deduction of the panel made by the head judge
// alone: its code and value, and the adjustment it is, which is what the head
// judge removes to take it back (11.3). Mark is the mark on the line it was
// added from, "" for a code that was typed, and for one whose mark its judge
// has since removed or given another code: the deduction stands, but that
// mark is not one that was added.
type TimelineHeadDeduction struct {
	ID    string `json:"id"`
	Code  string `json:"code"`
	Value string `json:"value"`
	Mark  string `json:"mark,omitempty"`
}

// TimelineMark is one mark; Code is "" until the judge attaches one (8.1).
// A mark made before the timer started has a negative offset.
type TimelineMark struct {
	ID       string        `json:"id"`
	Position string        `json:"position"`
	Offset   time.Duration `json:"offset"`
	Code     string        `json:"code,omitempty"`
}

// TimelineDeduction is a standing deduction: its code and value, and the
// marks that matched for it, by their ids on the same time line and in time
// order. Which marks they are is the server's to say: the agreement takes at
// most one mark of a position and uses a mark once, so a mark of the same
// code between two of them may belong to another deduction or to none
// (reference-charts-design.md 5.4). A client draws the deduction from the
// first of them to the last, by their offsets on the line: no offsets of its
// own are sent.
type TimelineDeduction struct {
	Code  string   `json:"code"`
	Value string   `json:"value"`
	Marks []string `json:"marks"`
}

// markTimelines builds the time graph of each timed-marks panel in the
// definition's panel order. A panel without marks still has its lines.
func markTimelines(calc *Calculation) []MarkTimeline {
	var out []MarkTimeline
	for i := range calc.Def.Panels {
		if p := &calc.Def.Panels[i]; p.Input == ruleset.InputTimedMarks {
			out = append(out, markTimeline(calc, p, ""))
		}
	}
	return out
}

// ownMarkTimelines builds a judge's own time graph (8.10): the time line of
// the panel the assignment is on, with that position's marks only. A seat
// standing by, or on a panel that takes scores or checklists, has none.
func ownMarkTimelines(calc *Calculation, a Assignment) []MarkTimeline {
	if a.Standby() {
		return nil
	}
	p := calc.Def.Panel(a.Panel)
	if p == nil || p.Input != ruleset.InputTimedMarks {
		return nil
	}
	return []MarkTimeline{markTimeline(calc, p, itoa(a.Position))}
}

// markTimeline builds one timed-marks panel's time line. With a position it
// is that position's own (8.10): its marks alone, placed without regard to
// any other position's, and neither the deductions that stand nor the head
// judge's, which are not the judge's to see. With "" it is the head judge's,
// of every position (11.14).
func markTimeline(calc *Calculation, p *ruleset.Panel, position string) MarkTimeline {
	tl := MarkTimeline{Panel: p.ID, Positions: calc.Layout.Sizes[p.ID], Marks: []TimelineMark{}, Deductions: []TimelineDeduction{}}
	var marks []Mark
	for _, mk := range calc.Inputs.Marks {
		if mk.Panel == p.ID && (position == "" || mk.Position == position) {
			marks = append(marks, mk)
		}
	}
	// The reference instant: the timer's start, else any mark, corrected
	// below so that the earliest mark is at zero.
	var ref Instant
	switch {
	case calc.Timer != nil && calc.Timer.Start != nil:
		ref = *calc.Timer.Start
		tl.Timed = true
		if calc.Timer.Stop != nil {
			d, _ := calc.Timer.Stop.Since(ref)
			tl.Stop = &d
		}
	case len(marks) > 0:
		ref = marks[0].At
	}
	offsets := map[string]time.Duration{}
	var earliest time.Duration
	for j, mk := range marks {
		d, _ := mk.At.Since(ref)
		offsets[mk.ID] = d
		if j == 0 || d < earliest {
			earliest = d
		}
	}
	if !tl.Timed {
		for id := range offsets {
			offsets[id] -= earliest
		}
	}
	for _, mk := range marks {
		tl.Marks = append(tl.Marks, TimelineMark{ID: mk.ID, Position: mk.Position, Offset: offsets[mk.ID], Code: mk.Code})
	}
	sort.SliceStable(tl.Marks, func(a, b int) bool { return tl.Marks[a].Offset < tl.Marks[b].Offset })
	if position != "" {
		return tl
	}
	if c := calc.Result.Components[p.ID]; c != nil && c.Marks != nil {
		for _, g := range c.Marks.Groups {
			if !g.Stands {
				continue
			}
			d := TimelineDeduction{Code: string(g.Code), Value: g.Value.String(), Marks: make([]string, 0, len(g.Marks))}
			for _, m := range g.Marks {
				d.Marks = append(d.Marks, m.ID)
			}
			tl.Deductions = append(tl.Deductions, d)
		}
		for _, h := range c.Marks.HeadJudge {
			d := TimelineHeadDeduction{ID: h.ID, Code: string(h.Code), Value: h.Value.String()}
			for _, a := range calc.Inputs.Adjustments {
				if a.ID == h.ID && slices.ContainsFunc(marks, func(mk Mark) bool { return mk.ID == a.Mark && mk.Code == a.Code }) {
					d.Mark = a.Mark
				}
			}
			tl.HeadJudge = append(tl.HeadJudge, d)
		}
	}
	return tl
}
