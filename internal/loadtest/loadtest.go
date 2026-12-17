// Package loadtest keeps the load tests out of every run that does not ask
// for them. They measure the program at the capacity of 22.1 and 25.13: what
// they find depends on the machine and on what else it is doing, so they are
// for a release candidate, on a machine left to itself, and not for everyday
// runs or CI.
//
// TPZ_LOAD asks for them: 1 is the check of a release candidate; full has the
// venue day judge every routine, for what only hours of it would show.
// It is for tests only.
package loadtest

import (
	"os"
	"testing"
)

// Only skips the test unless the load tests were asked for, and reports
// whether the long day was. A value it does not know fails the test, since
// a misspelt one would pass for a run that happened.
func Only(t testing.TB) (full bool) {
	t.Helper()
	switch v := os.Getenv("TPZ_LOAD"); v {
	case "":
		t.Skip("a load test, for release candidates: set TPZ_LOAD=1")
	case "1":
	case "full":
		return true
	default:
		t.Fatalf("TPZ_LOAD is %q; it is 1 or full", v)
	}
	return false
}
