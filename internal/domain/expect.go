package domain

import "fmt"

// CodeStale is the rejection code for a command whose expected state no
// longer holds (16.7): a retry or a queued command that would otherwise apply
// to a different routine or a changed result.
const CodeStale = "stale"

// Expect names what a command assumes about the routine it applies to, so
// that a stale retry is rejected rather than applied to something else
// (design §6.1, 16.7). Ring commands embed it; "publish" also carries the
// result the head judge confirmed.
type Expect struct {
	// Routine is the routine's entry id.
	Routine string `json:"routine"`
	// State is the routine state expected, "" for any.
	State string `json:"state,omitempty"`
	// Result is the result value being confirmed, "" when the command does
	// not confirm one. It is compared with the routine's current calculated
	// result by the package that owns results (task 17).
	Result string `json:"result,omitempty"`
}

// CurrentResult returns a routine's current calculated result as text, or ""
// when it has none. The ring controller (task 16) replaces it; until then no
// routine has a result.
var CurrentResult = func(q DB, entryID string) (string, error) { return "", nil }

// CheckExpect compares an expectation with the routine as it is and returns
// a stale rejection when they differ.
func CheckExpect(q DB, e Expect) error {
	if e.Routine == "" {
		return reject(CodeInvalid, "routine", "the command must name its routine")
	}
	r, err := GetRoutine(q, e.Routine)
	if err != nil {
		return err
	}
	if r == nil {
		return reject(CodeNotFound, "routine", "no such routine")
	}
	if e.State != "" && r.State != e.State {
		return reject(CodeStale, "state", "the routine is %s, not %s; re-read it before acting", r.State, e.State)
	}
	if e.Result != "" {
		cur, err := CurrentResult(q, e.Routine)
		if err != nil {
			return err
		}
		if cur != e.Result {
			return reject(CodeStale, "result", "the result has changed since it was confirmed (%s, was %s); re-read it and publish again", orNone(cur), e.Result)
		}
	}
	return nil
}

func orNone(s string) string {
	if s == "" {
		return "no result"
	}
	return fmt.Sprint(s)
}
