package engine

import (
	"path/filepath"
	"testing"
	"time"

	"tpz/internal/ruleset"
)

// iwufDefinition loads the shipped IWUF definition without the catalog,
// which imports this package.
func iwufDefinition(t *testing.T) *ruleset.Definition {
	t.Helper()
	def, err := ruleset.LoadFile(filepath.Join("..", "catalog", "definitions", "iwuf-2024.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return def
}

func TestAssessTime(t *testing.T) {
	def := iwufDefinition(t)
	// Changquan: 1m20s to 1m35s, 0.1 per started 2 s.
	if a := AssessTime(def, "changquan", 85*time.Second); a == nil || a.Under != 0 || a.Over != 0 || a.Deduction != nil || *a.Minimum != 80*time.Second {
		t.Errorf("within limits: %+v", a)
	}
	a := AssessTime(def, "changquan", 78500*time.Millisecond)
	if a == nil || a.Under != 1500*time.Millisecond || a.Periods != 1 || a.Deduction.String() != "0.1" || a.Per != 2*time.Second {
		t.Errorf("1.5 s under: %+v", a)
	}
	a = AssessTime(def, "daoshu", 100*time.Second)
	if a == nil || a.Over != 5*time.Second || a.Periods != 3 || a.Deduction.String() != "0.3" {
		t.Errorf("5 s over: %+v %v", a, a.Reason)
	}
	// Taiji: 2m45s to 3m15s, 0.1 per started 5 s.
	a = AssessTime(def, "taijiquan", 200*time.Second)
	if a == nil || a.Over != 5*time.Second || a.Periods != 1 || a.Deduction.String() != "0.1" || a.Per != 5*time.Second {
		t.Errorf("taiji 5 s over: %+v", a)
	}
	a = AssessTime(def, "taijiquan", 201*time.Second)
	if a == nil || a.Periods != 2 || a.Deduction.String() != "0.2" {
		t.Errorf("taiji 6 s over: %+v", a)
	}
	// A style outside every group: the definition's limits are per group,
	// so none applies.
	if a := AssessTime(def, "capoeira", time.Second); a != nil {
		t.Errorf("unknown style assessed: %+v", a)
	}
}
