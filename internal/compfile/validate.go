package compfile

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"tpz/internal/domain"
	"tpz/internal/engine"
	"tpz/internal/ruleset"
	"tpz/internal/yamldoc"
)

// Validate checks a parsed file against the rules of design §8.1: every key
// unique for its type (2.7), every reference resolving within the file or
// the competition (through ctx), every ruleset loaded, labels defined, and
// each entry's declared content parsing under its event's ruleset (2.10).
// Every problem names the record and field (2.5).
func (d *Document) Validate(ctx Context) Problems {
	v := &validator{f: d.File, ctx: ctx}
	v.run()
	ys := make(yamldoc.Problems, len(v.ps))
	for i := range v.ps {
		ys[i] = v.ps[i].Problem
	}
	d.doc.Locate(ys)
	for i := range v.ps {
		v.ps[i].Problem = ys[i]
	}
	return v.ps
}

type validator struct {
	f   *File
	ctx Context
	ps  Problems

	// labels are the categories the file declares, with their values.
	labels map[string]map[string]bool
	// existing labels of the competition, loaded on first use.
	existing map[string][]string

	rings       map[string]bool
	competitors map[string]bool
	events      map[string]*Event
	rulesets    map[domain.RulesetRef]*ruleset.Definition
}

func (v *validator) add(record, key, path, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if record != "" && key != "" {
		msg = fmt.Sprintf("%s %q: %s", record, key, msg)
	}
	v.ps = append(v.ps, Problem{Problem: yamldoc.Problem{Path: path, Message: msg}, Record: record, Key: key})
}

// lacks adds the problem of a record that refers to something that is not
// there, which other records may refer to as well.
func (v *validator) lacks(record, key, path, format string, args ...any) {
	v.add(record, key, path, format, args...)
	v.ps[len(v.ps)-1].Cause = fmt.Sprintf(format, args...)
}

func (v *validator) fail(err error) {
	v.ps = append(v.ps, Problem{Problem: yamldoc.Problem{Message: "checking against the competition: " + err.Error()}})
}

func (v *validator) run() {
	v.labels = map[string]map[string]bool{}
	for cat, values := range v.f.Labels {
		set := map[string]bool{}
		for _, x := range values {
			set[x] = true
		}
		v.labels[cat] = set
	}
	v.rings = map[string]bool{}
	for i, r := range v.f.Rings {
		path := fmt.Sprintf("rings[%d]", i)
		if v.rings[string(r.Key)] {
			v.add("ring", string(r.Key), path+".key", "record key is used twice")
		} else if slices.ContainsFunc(v.f.Rings[:i], func(o Ring) bool { return domain.SameRingName(o.Name, r.Name) }) {
			v.add("ring", string(r.Key), path+".name", "another ring of the file has this name")
		}
		v.rings[string(r.Key)] = true
	}
	v.competitors = map[string]bool{}
	for i, c := range v.f.Competitors {
		path := fmt.Sprintf("competitors[%d]", i)
		if v.competitors[string(c.Key)] {
			v.add("competitor", string(c.Key), path+".key", "record key is used twice")
		}
		v.competitors[string(c.Key)] = true
		for _, cat := range domain.Categories {
			v.checkLabel("competitor", string(c.Key), path+"."+cat, cat, c.Labels()[cat])
		}
	}
	v.events = map[string]*Event{}
	v.rulesets = map[domain.RulesetRef]*ruleset.Definition{}
	for i := range v.f.Events {
		e := &v.f.Events[i]
		path := fmt.Sprintf("events[%d]", i)
		key := string(e.Key)
		if _, dup := v.events[key]; dup {
			v.add("event", key, path+".key", "record key is used twice")
		}
		v.events[key] = e
		if !v.rings[string(e.Ring)] {
			ok, err := v.ctx.HasRing(string(e.Ring))
			if err != nil {
				v.fail(err)
			} else if !ok {
				v.lacks("event", key, path+".ring", "ring %q is neither in this file nor in the competition", e.Ring)
			}
		}
		def := v.ruleset(e.Ruleset, "event", key, path+".ruleset")
		if def != nil {
			if e.Style != "" && len(def.StyleGroups) > 0 && def.StyleGroupOf(e.Style) == "" {
				v.lacks("event", key, path+".style", "ruleset %s has no style %q (it has %s)", e.Ruleset, e.Style, strings.Join(styles(def), ", "))
			}
			if e.Pairing != nil && *e.Pairing && !def.Pairing {
				v.add("event", key, path+".pairing", "ruleset %s does not allow paired routines", e.Ruleset)
			}
		}
		for _, cat := range slices.Sorted(maps.Keys(e.Labels)) {
			v.checkLabel("event", key, path+".labels."+cat, cat, e.Labels[cat])
		}
	}
	entries := map[string]bool{}
	pairs := map[string]bool{}
	for i, en := range v.f.Entries {
		path := fmt.Sprintf("entries[%d]", i)
		key := string(en.Key)
		if entries[key] {
			v.add("entry", key, path+".key", "record key is used twice")
		}
		entries[key] = true
		pair := string(en.Event) + "\x00" + string(en.Competitor)
		if pairs[pair] {
			v.add("entry", key, path, "competitor %q is entered in event %q twice", en.Competitor, en.Event)
		}
		pairs[pair] = true
		if !v.competitors[string(en.Competitor)] {
			ok, err := v.ctx.HasCompetitor(string(en.Competitor))
			if err != nil {
				v.fail(err)
			} else if !ok {
				v.lacks("entry", key, path+".competitor", "competitor %q is neither in this file nor in the competition", en.Competitor)
			}
		}
		var ref domain.RulesetRef
		var style string
		if e, ok := v.events[string(en.Event)]; ok {
			ref, style = e.Ruleset, e.Style
		} else {
			ex, err := v.ctx.Event(string(en.Event))
			switch {
			case err != nil:
				v.fail(err)
				continue
			case ex == nil:
				v.lacks("entry", key, path+".event", "event %q is neither in this file nor in the competition", en.Event)
				continue
			}
			ref, style = ex.Ruleset, ex.Style
		}
		if en.Declared == nil {
			continue
		}
		def := v.ruleset(ref, "entry", key, path+".declared")
		if def == nil {
			continue
		}
		if def.Declared == nil {
			v.add("entry", key, path+".declared", "ruleset %s takes no declared content", ref)
			continue
		}
		if _, err := engine.ParseDeclaration(def, def.StyleGroupOf(style), en.Declared.Strings()); err != nil {
			v.add("entry", key, path+".declared.sections", "%v", err)
		}
	}
	sort.SliceStable(v.ps, func(i, j int) bool { return v.ps[i].Path < v.ps[j].Path })
}

// ruleset returns a definition, reporting a missing one once per reference.
func (v *validator) ruleset(ref domain.RulesetRef, record, key, path string) *ruleset.Definition {
	if def, seen := v.rulesets[ref]; seen {
		if def == nil {
			v.lacks(record, key, path, "ruleset %s is not loaded", ref)
		}
		return def
	}
	def, err := v.ctx.Ruleset(ref)
	if err != nil {
		v.fail(err)
		return nil
	}
	v.rulesets[ref] = def
	if def == nil {
		v.lacks(record, key, path, "ruleset %s is not loaded", ref)
	}
	return def
}

// checkLabel applies the label rule: a category the file declares must list
// every value used; a category the file leaves out is collected from the
// records, except that a value the competition already defines is fine
// either way.
func (v *validator) checkLabel(record, key, path, category, value string) {
	if value == "" {
		return
	}
	declared, ok := v.labels[category]
	if !ok || declared[value] {
		return
	}
	if v.existing == nil {
		ex, err := v.ctx.Labels()
		if err != nil {
			v.fail(err)
			return
		}
		if ex == nil {
			ex = map[string][]string{}
		}
		v.existing = ex
	}
	for _, x := range v.existing[category] {
		if x == value {
			return
		}
	}
	v.lacks(record, key, path, "%s %q is not in the file's %s labels", category, value, category)
}

func styles(def *ruleset.Definition) []string {
	var out []string
	for _, group := range slices.Sorted(maps.Keys(def.StyleGroups)) {
		out = append(out, def.StyleGroups[group]...)
	}
	return out
}
