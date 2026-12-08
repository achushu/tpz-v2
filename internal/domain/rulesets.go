package domain

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"sync"

	"tpz/internal/catalog"
	"tpz/internal/ruleset"
)

// Rulesets looks up ruleset definitions by id and version: the shipped ones
// (3.2) and those added to the competition with ruleset.add, whose source is
// kept in the store. A version is immutable once it exists (3.5), so parsed
// definitions are cached.
type Rulesets struct {
	mu      sync.Mutex
	shipped map[RulesetRef]*ruleset.Definition
	added   map[RulesetRef]*ruleset.Definition
}

// NewRulesets makes a lookup over the shipped definitions. A shipped
// definition that fails to load is a build error and panics.
func NewRulesets() *Rulesets {
	defs, err := catalog.Shipped()
	if err != nil {
		panic(err)
	}
	r := &Rulesets{shipped: map[RulesetRef]*ruleset.Definition{}, added: map[RulesetRef]*ruleset.Definition{}}
	for _, d := range defs {
		r.shipped[RulesetRef{d.ID, d.Version}] = d
	}
	return r
}

// Refs lists every usable version: shipped ones, then those added to the
// competition, by id then version.
func (r *Rulesets) Refs(q DB) []RulesetRef {
	var out []RulesetRef
	for ref := range r.shipped {
		out = append(out, ref)
	}
	added, _ := ListRulesets(q)
	for _, ref := range added {
		if _, ok := r.shipped[ref]; !ok {
			out = append(out, ref)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Version < out[j].Version
	})
	return out
}

// Shipped reports whether a version is one shipped with the program.
func (r *Rulesets) Shipped(ref RulesetRef) bool {
	_, ok := r.shipped[ref]
	return ok
}

// Get returns a definition, or nil when the version is neither shipped nor
// added to this competition.
func (r *Rulesets) Get(q DB, ref RulesetRef) (*ruleset.Definition, error) {
	if d, ok := r.shipped[ref]; ok {
		return d, nil
	}
	r.mu.Lock()
	d, ok := r.added[ref]
	r.mu.Unlock()
	if ok {
		return d, nil
	}
	var source string
	err := q.QueryRow("SELECT source FROM rulesets WHERE id=? AND version=?", ref.ID, ref.Version).Scan(&source)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d, err = catalog.Load([]byte(source))
	if err != nil {
		// It was validated when added; a failure here means the program's
		// validator has changed since. Report, do not guess.
		return nil, fmt.Errorf("the added ruleset %s no longer loads: %w", ref, err)
	}
	r.mu.Lock()
	r.added[ref] = d
	r.mu.Unlock()
	return d, nil
}

// require returns a definition or the rejection for a missing one (2.10).
func (r *Rulesets) require(q DB, ref RulesetRef, field string) (*ruleset.Definition, error) {
	d, err := r.Get(q, ref)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, reject(CodeRuleset, field, "ruleset %s is not loaded", ref)
	}
	return d, nil
}
