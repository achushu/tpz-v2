package compfile

import (
	"tpz/internal/catalog"
	"tpz/internal/domain"
	"tpz/internal/ruleset"
)

// Context is what validation may ask about the competition the file will be
// imported into: which rulesets are loaded and which records and labels
// already exist (design §8.1). Standalone validation has shipped rulesets and
// nothing else.
type Context interface {
	// Ruleset returns a loaded definition, or nil.
	Ruleset(ref domain.RulesetRef) (*ruleset.Definition, error)
	HasRing(key string) (bool, error)
	HasCompetitor(key string) (bool, error)
	// Event returns an existing event's ruleset and style, or nil.
	Event(key string) (*ExistingEvent, error)
	// Labels returns the competition's defined labels per category.
	Labels() (map[string][]string, error)
}

// ExistingEvent is what an entry needs to know about an event that is in
// the competition rather than in the file.
type ExistingEvent struct {
	Ruleset domain.RulesetRef
	Style   string
}

// Standalone is the context of a check with no competition open (2.14):
// the shipped rulesets plus any given, and no existing records.
type Standalone struct {
	defs map[domain.RulesetRef]*ruleset.Definition
}

// NewStandalone makes a standalone context over the shipped definitions and
// any extra ones, such as files named on the command line.
func NewStandalone(extra ...*ruleset.Definition) (*Standalone, error) {
	shipped, err := catalog.Shipped()
	if err != nil {
		return nil, err
	}
	s := &Standalone{defs: map[domain.RulesetRef]*ruleset.Definition{}}
	for _, d := range append(shipped, extra...) {
		s.defs[domain.RulesetRef{ID: d.ID, Version: d.Version}] = d
	}
	return s, nil
}

func (s *Standalone) Ruleset(ref domain.RulesetRef) (*ruleset.Definition, error) {
	return s.defs[ref], nil
}
func (s *Standalone) HasRing(string) (bool, error)         { return false, nil }
func (s *Standalone) HasCompetitor(string) (bool, error)   { return false, nil }
func (s *Standalone) Event(string) (*ExistingEvent, error) { return nil, nil }
func (s *Standalone) Labels() (map[string][]string, error) { return nil, nil }

// StoreContext validates against an open competition: its added rulesets
// and existing records, read through q (a transaction on the store).
type StoreContext struct {
	Q        domain.DB
	Rulesets *domain.Rulesets
}

func (c *StoreContext) Ruleset(ref domain.RulesetRef) (*ruleset.Definition, error) {
	return c.Rulesets.Get(c.Q, ref)
}

func (c *StoreContext) HasRing(key string) (bool, error) {
	id, err := domain.IDByKey(c.Q, "rings", key)
	return id != "", err
}

func (c *StoreContext) HasCompetitor(key string) (bool, error) {
	id, err := domain.IDByKey(c.Q, "competitors", key)
	return id != "", err
}

func (c *StoreContext) Event(key string) (*ExistingEvent, error) {
	id, err := domain.IDByKey(c.Q, "events", key)
	if err != nil || id == "" {
		return nil, err
	}
	e, err := domain.GetEvent(c.Q, id)
	if err != nil || e == nil {
		return nil, err
	}
	return &ExistingEvent{Ruleset: e.Ruleset, Style: e.Style}, nil
}

func (c *StoreContext) Labels() (map[string][]string, error) {
	return domain.GetLabels(c.Q)
}
