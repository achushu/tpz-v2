package domain

import (
	"sort"
	"time"

	"tpz/internal/ruleset"
)

// The head judge's time graph of a timed-marks panel (11.14): every mark of
// every position on one time line, with the deductions that stand. The server
// places the marks and names the matches; the client only draws them.

// MarkTimeline is one timed-marks panel's marks on a common time line.
type MarkTimeline struct {
	Panel string `json:"panel"`
	// Positions is the panel size under the event's layout: one line each,
	// whether or not the position has marked.
	Positions int `json:"positions"`
	// Timed says the offsets are from the timer's start; otherwise they are
	// from the earliest mark, which is then at zero.
	Timed bool `json:"timed"`
	// Stop is the timer's stop on the same line, when it has stopped.
	Stop  *time.Duration `json:"stop,omitempty"`
	Marks []TimelineMark `json:"marks"`
	// Deductions are the agreements that stand (10.4), in order.
	Deductions []TimelineDeduction `json:"deductions"`
	// HeadJudge are the deductions of this panel the head judge made by code
	// (11.3), in the order they were applied. They have no place on the line.
	HeadJudge []TimelineHeadDeduction `json:"head_judge,omitempty"`
}

// TimelineHeadDeduction is a deduction of the panel made by the head judge
// alone: its code and value.
type TimelineHeadDeduction struct {
	Code  string `json:"code"`
	Value string `json:"value"`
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
// offsets of the first and last marks that matched for it.
type TimelineDeduction struct {
	Code  string        `json:"code"`
	Value string        `json:"value"`
	From  time.Duration `json:"from"`
	To    time.Duration `json:"to"`
}

// markTimelines builds the time graph of each timed-marks panel in the
// definition's panel order. A panel without marks still has its lines.
func markTimelines(calc *Calculation) []MarkTimeline {
	var out []MarkTimeline
	for i := range calc.Def.Panels {
		p := &calc.Def.Panels[i]
		if p.Input != ruleset.InputTimedMarks {
			continue
		}
		tl := MarkTimeline{Panel: p.ID, Positions: calc.Layout.Sizes[p.ID], Marks: []TimelineMark{}, Deductions: []TimelineDeduction{}}
		var marks []Mark
		for _, mk := range calc.Inputs.Marks {
			if mk.Panel == p.ID {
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
		if c := calc.Result.Components[p.ID]; c != nil && c.Marks != nil {
			for _, g := range c.Marks.Groups {
				if !g.Stands {
					continue
				}
				d := TimelineDeduction{Code: string(g.Code), Value: g.Value.String()}
				for k, m := range g.Marks {
					o := offsets[m.ID]
					if k == 0 || o < d.From {
						d.From = o
					}
					if k == 0 || o > d.To {
						d.To = o
					}
				}
				tl.Deductions = append(tl.Deductions, d)
			}
			for _, h := range c.Marks.HeadJudge {
				tl.HeadJudge = append(tl.HeadJudge, TimelineHeadDeduction{Code: string(h.Code), Value: h.Value.String()})
			}
		}
		out = append(out, tl)
	}
	return out
}
