package ruleset

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/shopspring/decimal"
)

// Validate checks the rules the schema cannot express and returns every problem
// found, without positions (Load adds them). It assumes the shape the schema
// guarantees — required fields present, enums within range — but tolerates
// missing pieces so that a Definition built in code can be checked too.
func Validate(def *Definition) Problems {
	c := &checker{def: def}
	c.format()
	c.styleGroups()
	c.panels()
	c.headJudgePanel()
	c.codeTables()
	c.declaredContent()
	c.result()
	c.tieBreaks()
	c.presentation()
	c.examples()
	return c.ps
}

type checker struct {
	def *Definition
	ps  Problems
}

func (c *checker) add(path, format string, args ...any) {
	c.ps = append(c.ps, Problem{Path: path, Message: fmt.Sprintf(format, args...)})
}

// SupportedFormat is the definition format version this program reads.
const SupportedFormat = 1

func (c *checker) format() {
	if c.def.Format != SupportedFormat {
		c.add("format", "unsupported format %d; this program reads format %d", c.def.Format, SupportedFormat)
	}
	if c.def.ID == "" {
		c.add("id", "id is required")
	}
	if c.def.Version < 1 {
		c.add("version", "version must be 1 or more")
	}
	if len(c.def.Panels) == 0 {
		c.add("panels", "at least one panel is required")
	}
}

func (c *checker) styleGroups() {
	seen := map[string]string{} // style → group
	for _, g := range slices.Sorted(maps.Keys(c.def.StyleGroups)) {
		styles := c.def.StyleGroups[g]
		if len(styles) == 0 {
			c.add("style-groups."+g, "style group %q lists no styles", g)
		}
		for i, s := range styles {
			if other, ok := seen[s]; ok {
				c.add(fmt.Sprintf("style-groups.%s[%d]", g, i), "style %q is already in group %q", s, other)
				continue
			}
			seen[s] = g
		}
	}
}

func (c *checker) hasStyleGroup(name string) bool {
	_, ok := c.def.StyleGroups[name]
	return ok
}

func (c *checker) checkStyleGroups(path string, groups []string) {
	for i, g := range groups {
		if !c.hasStyleGroup(g) {
			c.add(fmt.Sprintf("%s[%d]", path, i), "unknown style group %q", g)
		}
	}
}

func (c *checker) panels() {
	ids := map[string]int{}
	for i := range c.def.Panels {
		p := &c.def.Panels[i]
		path := fmt.Sprintf("panels[%d]", i)
		if p.ID == AdjustmentsTerm {
			c.add(path+".id", "%q is reserved for the result formula and cannot be a panel id", AdjustmentsTerm)
		} else if j, dup := ids[p.ID]; dup {
			c.add(path+".id", "panel id %q is already used by panels[%d]", p.ID, j)
		} else {
			ids[p.ID] = i
		}
		c.panel(path, p)
	}
	// A deduction table counts on one panel at most, or a head judge's code
	// from it would have two scores to come off (11.3).
	claimed := map[string]string{}
	claim := func(path, table string) {
		if table == "" {
			return
		}
		if by, dup := claimed[table]; dup {
			c.add(path, "code table %q already counts on a panel (%s)", table, by)
			return
		}
		claimed[table] = path
	}
	for i := range c.def.Panels {
		p := &c.def.Panels[i]
		if p.Input != InputTimedMarks {
			continue
		}
		claim(fmt.Sprintf("panels[%d].codes", i), p.Codes)
		for j, id := range p.HeadJudgeCodes {
			claim(fmt.Sprintf("panels[%d].head-judge-codes[%d]", i, j), id)
		}
	}
}

func (c *checker) panel(path string, p *Panel) {
	produces, known := inputKinds[p.Input]
	if !known {
		c.add(path+".input", "unknown input kind %q; the engine has: %s", p.Input, strings.Join(InputKinds(), ", "))
	}

	switch p.Input {
	case InputScore:
		if p.Range == nil {
			c.add(path, "a score panel needs a range")
		} else {
			c.rangeOK(path+".range", p.Range)
		}
		if p.Codes != "" {
			c.add(path+".codes", "codes applies to timed-marks panels only")
		}
		if len(p.HeadJudgeCodes) > 0 {
			c.add(path+".head-judge-codes", "head-judge-codes applies to timed-marks panels only")
		}
	case InputTimedMarks:
		if p.Codes == "" {
			c.add(path, "a timed-marks panel needs codes: the deduction table its marks are coded from")
		} else {
			c.codeTableRef(path+".codes", p.Codes, TableDeduction)
		}
		for i, id := range p.HeadJudgeCodes {
			c.codeTableRef(fmt.Sprintf("%s.head-judge-codes[%d]", path, i), id, TableDeduction)
		}
		if p.Range != nil {
			c.add(path+".range", "range applies to score panels only")
		}
	case InputChecklist:
		if p.Range != nil {
			c.add(path+".range", "range applies to score panels only")
		}
		if p.Codes != "" {
			c.add(path+".codes", "codes applies to timed-marks panels only")
		}
		if len(p.HeadJudgeCodes) > 0 {
			c.add(path+".head-judge-codes", "head-judge-codes applies to timed-marks panels only")
		}
		if c.def.Declared == nil {
			c.add(path, "a checklist panel needs declared-content: what the judges confirm")
		}
	}

	// Sizes and positions (3.1, 4.3, 10.5).
	if p.MinimumPositions < 1 {
		c.add(path+".minimum-positions", "minimum-positions must be 1 or more")
	}
	if len(p.Sizes) == 0 {
		c.add(path+".sizes", "sizes must list the panel sizes rules are defined for")
		return
	}
	if below := p.Sizes.Minus(SizeSet{{p.MinimumPositions, Unbounded}}); len(below) > 0 {
		c.add(path+".sizes", "sizes include %s, below minimum-positions %d", below, p.MinimumPositions)
	}
	if !p.Sizes.Contains(p.DefaultSize) {
		c.add(path+".default-size", "default-size %d is not one of the defined sizes (%s)", p.DefaultSize, p.Sizes)
	}

	// The sizes a rule is needed for (10.5): for a score panel every count of
	// scores it may receive, the head judge's own score included; otherwise the
	// positions a layout may give it.
	required := p.Sizes
	if p.Input == InputScore {
		hi := p.Sizes.Max()
		if hi != Unbounded && p.ID == c.def.HeadJudgePanel {
			hi++
		}
		required = SizeSet{{1, hi}}
	}

	// Aggregation chain: each step must accept what the previous one produces
	// and the chain must end in a component value.
	if len(p.Aggregation) == 0 {
		c.add(path+".aggregation", "at least one aggregation step is required")
		return
	}
	current := produces
	for j := range p.Aggregation {
		a := &p.Aggregation[j]
		apath := fmt.Sprintf("%s.aggregation[%d]", path, j)
		spec, ok := aggregationKinds[a.Kind]
		if !ok {
			c.add(apath+".kind", "unknown aggregation %q; the engine has: %s", a.Kind, strings.Join(AggregationKinds(), ", "))
			current = ""
			continue
		}
		if known && current != "" && spec.in != current {
			c.add(apath+".kind", "%s takes %s, but this step receives %s", a.Kind, spec.in, current)
		}
		current = spec.out
		c.aggregation(apath, p, a, required)
	}
	if known && current != "" && current != dataValue {
		c.add(path+".aggregation", "the aggregation ends with %s; it must end with %s", current, dataValue)
	}
}

func (c *checker) rangeOK(path string, r *Range) {
	if r.Increment.Sign() <= 0 {
		c.add(path+".increment", "increment must be greater than zero")
		return
	}
	if r.Min.Cmp(r.Max) >= 0 {
		c.add(path, "min %s must be below max %s", dec(r.Min), dec(r.Max))
		return
	}
	if !r.Max.Sub(r.Min).Mod(r.Increment).IsZero() {
		c.add(path, "max %s is not reachable from min %s in steps of %s", dec(r.Max), dec(r.Min), dec(r.Increment))
	}
}

func (c *checker) aggregation(path string, p *Panel, a *Aggregation, required SizeSet) {
	allowed := aggregationFields[a.Kind]
	for _, f := range a.setFields() {
		if !slices.Contains(allowed, f) {
			c.add(path+"."+f, "%s is not a parameter of %s", f, a.Kind)
		}
	}
	switch a.Kind {
	case AggTrimmedMean:
		if a.Drop == nil {
			c.add(path, "trimmed-mean needs drop: the number of scores dropped for each count of scores")
		} else {
			sets := make([]SizeSet, len(a.Drop))
			for k, r := range a.Drop {
				sets[k] = r.Sizes
				if len(r.Sizes) > 0 && 2*r.Count >= r.Sizes.Min() {
					c.add(fmt.Sprintf("%s.drop[%d]", path, k), "dropping %d high and %d low leaves nothing from %d scores", r.Count, r.Count, r.Sizes.Min())
				}
			}
			c.coverage(path+".drop", "drop rule", "scores", sets, required)
		}
		if a.Rounding == nil {
			c.add(path, "trimmed-mean needs rounding")
		}
	case AggTimedAgreement:
		if a.Window <= 0 {
			c.add(path+".window", "window must be a duration greater than zero")
		}
		if a.Base == nil {
			c.add(path, "timed-agreement needs base: the value the deductions come off")
		} else if a.Base.Sign() < 0 {
			c.add(path+".base", "base must not be negative")
		}
		c.minimumRules(path, a, required)
	case AggElementAgreement:
		if a.Untouched == "" {
			c.add(path, "element-agreement needs untouched: how an element no judge touched counts")
		}
		c.minimumRules(path, a, required)
	case AggCappedSum:
		if a.Caps == nil {
			c.add(path, "capped-sum needs caps: the cap per element class")
		} else {
			for _, class := range slices.Sorted(maps.Keys(a.Caps)) {
				if a.Caps[class].Sign() < 0 {
					c.add(path+".caps."+class, "cap must not be negative")
				}
				if c.def.Declared != nil && !c.declaredHasClass(class) {
					c.add(path+".caps."+class, "no declared-content table has %s elements", class)
				}
			}
		}
		for _, f := range []string{"positional", "connection-depends-on-techniques", "mismatch-voids-technique"} {
			if !slices.Contains(a.setFields(), f) {
				c.add(path, "capped-sum needs %s", f)
			}
		}
		if a.Rounding == nil {
			c.add(path, "capped-sum needs rounding")
		}
	}
}

func (c *checker) minimumRules(path string, a *Aggregation, required SizeSet) {
	if a.Minimum == nil {
		c.add(path, "%s needs minimum: the agreeing judges for each panel size", a.Kind)
		return
	}
	sets := make([]SizeSet, len(a.Minimum))
	for k, r := range a.Minimum {
		sets[k] = r.Sizes
		if r.Judges < 1 {
			c.add(fmt.Sprintf("%s.minimum[%d].judges", path, k), "judges must be 1 or more")
		} else if len(r.Sizes) > 0 && r.Judges > r.Sizes.Min() {
			c.add(fmt.Sprintf("%s.minimum[%d]", path, k), "%d agreeing judges cannot be reached on a panel of %d", r.Judges, r.Sizes.Min())
		}
	}
	c.coverage(path+".minimum", "minimum rule", "positions", sets, required)
}

// coverage checks that the rule size sets cover every required size exactly
// once (10.5).
func (c *checker) coverage(path, what, unit string, sets []SizeSet, required SizeSet) {
	var union SizeSet
	for k, s := range sets {
		if len(s) == 0 {
			c.add(fmt.Sprintf("%s[%d].sizes", path, k), "sizes must not be empty")
			continue
		}
		for _, earlier := range sets[:k] {
			if both := s.Intersect(earlier); len(both) > 0 {
				c.add(fmt.Sprintf("%s[%d]", path, k), "sizes %s have more than one %s", both, what)
			}
		}
		union = append(union, s...)
	}
	if gaps := required.Minus(union); len(gaps) > 0 {
		c.add(path, "no %s for %s %s (the panel can have %s)", what, gaps, unit, required)
	}
}

func (c *checker) headJudgePanel() {
	id := c.def.HeadJudgePanel
	if id == "" {
		c.add("head-judge-panel", "head-judge-panel is required: the panel the head judge may add their own score to (11.11)")
		return
	}
	p := c.def.Panel(id)
	switch {
	case p == nil:
		c.add("head-judge-panel", "no panel is called %q", id)
	case p.Input != InputScore:
		c.add("head-judge-panel", "panel %q must be a score panel for the head judge to add a score to it", id)
	}
}

func (c *checker) codeTableRef(path, id, wantKind string) *CodeTable {
	t, ok := c.def.CodeTables[id]
	if !ok {
		c.add(path, "unknown code table %q", id)
		return nil
	}
	if wantKind != "" && t.Kind != wantKind {
		c.add(path, "code table %q is a %s table; a %s table is needed here", id, t.Kind, wantKind)
	}
	return &t
}

func (c *checker) codeTables() {
	for _, id := range slices.Sorted(maps.Keys(c.def.CodeTables)) {
		t := c.def.CodeTables[id]
		path := "code-tables." + id
		if len(t.Codes) == 0 {
			c.add(path+".codes", "a code table needs at least one code")
		}
		grades := map[string]bool{}
		for i, g := range t.Grades {
			if grades[g] {
				c.add(fmt.Sprintf("%s.grades[%d]", path, i), "grade %q is listed twice", g)
			}
			grades[g] = true
		}
		seen := map[Code]int{}
		for i, e := range t.Codes {
			epath := fmt.Sprintf("%s.codes[%d]", path, i)
			if j, dup := seen[e.Code]; dup {
				c.add(epath+".code", "code %q is already defined at codes[%d]", e.Code, j)
			} else {
				seen[e.Code] = i
			}
			if e.Value.Sign() < 0 {
				c.add(epath+".value", "value must not be negative")
			}
			switch {
			case t.Kind == TableDifficulty && e.Class != "" && e.Class != ClassTechnique:
				c.add(epath+".class", "codes in a difficulty table are techniques")
			case t.Kind == TableConnection && e.Class != "" && e.Class != ClassConnection:
				c.add(epath+".class", "codes in a connection table are connections")
			}
			if e.Grade != "" {
				if len(t.Grades) == 0 {
					c.add(epath+".grade", "the table lists no grades; add grades (lowest first) to the table")
				} else if !grades[e.Grade] {
					c.add(epath+".grade", "grade %q is not one of the table's grades (%s)", e.Grade, strings.Join(t.Grades, ", "))
				}
			}
			if len(e.Names) == 0 {
				c.add(epath+".names", "a code needs a name in at least one language")
			}
			c.limit(epath+".limit", &t, e.Limit)
			for _, g := range slices.Sorted(maps.Keys(e.ByStyle)) {
				vpath := epath + ".by-style." + g
				v := e.ByStyle[g]
				if !c.hasStyleGroup(g) {
					c.add(vpath, "unknown style group %q", g)
				}
				if v.Value != nil && v.Value.Sign() < 0 {
					c.add(vpath+".value", "value must not be negative")
				}
				c.limit(vpath+".limit", &t, v.Limit)
				if v.Grade != "" {
					if len(t.Grades) == 0 {
						c.add(vpath+".grade", "the table lists no grades; add grades (lowest first) to the table")
					} else if !grades[v.Grade] {
						c.add(vpath+".grade", "grade %q is not one of the table's grades (%s)", v.Grade, strings.Join(t.Grades, ", "))
					}
				}
			}
			c.codeStyles(epath+".styles", &e)
		}
		c.sections(path+".sections", t.Sections, seen)
		named := map[string]int{}
		for i, g := range t.AllCodes {
			gpath := fmt.Sprintf("%s.all-codes[%d]", path, i)
			if !c.hasStyleGroup(g) {
				c.add(gpath, "unknown style group %q", g)
			}
			if j, dup := named[g]; dup {
				c.add(gpath, "style group %q is already listed at all-codes[%d]", g, j)
			}
			named[g] = i
		}
	}
}

// codeStyles checks the event styles a code applies to (3.10): each is a style
// of a style group, and of one the code's by-style names where it names any,
// since a code worded for some families applies to those alone.
func (c *checker) codeStyles(path string, e *CodeEntry) {
	listed := map[string]int{}
	for i, s := range e.Styles {
		spath := fmt.Sprintf("%s[%d]", path, i)
		if j, dup := listed[s]; dup {
			c.add(spath, "style %q is already listed at styles[%d]", s, j)
			continue
		}
		listed[s] = i
		group := c.def.StyleGroupOf(s)
		if group == "" {
			c.add(spath, "style %q is in no style group", s)
			continue
		}
		if _, ok := e.ByStyle[group]; len(e.ByStyle) > 0 && !ok {
			c.add(spath, "style %q is of style group %q, which the code's by-style does not name", s, group)
		}
	}
}

// sections checks a table's headings: each code they name is in the table,
// and under one heading only.
func (c *checker) sections(path string, sections []CodeSection, codes map[Code]int) {
	under := map[Code]int{}
	for i, s := range sections {
		if len(s.Names) == 0 {
			c.add(fmt.Sprintf("%s[%d].names", path, i), "a section needs a name in at least one language")
		}
		for k, code := range s.Codes {
			cpath := fmt.Sprintf("%s[%d].codes[%d]", path, i, k)
			if _, ok := codes[code]; !ok {
				c.add(cpath, "code %q is not in the table", code)
				continue
			}
			if j, dup := under[code]; dup {
				c.add(cpath, "code %q is already under sections[%d]", code, j)
				continue
			}
			under[code] = i
		}
	}
}

// limit checks a code's limit: the most the code takes off its panel in one
// routine. It belongs to deduction codes, and is a step of the adjustment
// increment, as the head judge's deductions that count toward it are.
func (c *checker) limit(path string, t *CodeTable, limit *decimal.Decimal) {
	if limit == nil {
		return
	}
	if t.Kind != TableDeduction {
		c.add(path, "limit applies to the codes of a deduction table")
		return
	}
	if limit.Sign() <= 0 {
		c.add(path, "limit must be greater than zero")
		return
	}
	if inc := c.def.Result.Adjustments.Increment; inc.Sign() > 0 && !limit.Mod(inc).IsZero() {
		c.add(path, "limit %s is not a step of the adjustment increment %s", dec(*limit), dec(inc))
	}
}

// classOf is the element class of a code in a table.
func classOf(t *CodeTable, e CodeEntry) string {
	if e.Class != "" {
		return e.Class
	}
	switch t.Kind {
	case TableDifficulty:
		return ClassTechnique
	case TableConnection:
		return ClassConnection
	}
	return ""
}

func (c *checker) declaredTables() []string {
	if c.def.Declared == nil {
		return nil
	}
	return append(append([]string{}, c.def.Declared.Elements...), c.def.Declared.Connections...)
}

func (c *checker) declaredHasClass(class string) bool {
	for _, id := range c.declaredTables() {
		t, ok := c.def.CodeTables[id]
		if !ok {
			continue
		}
		for _, e := range t.Codes {
			if classOf(&t, e) == class {
				return true
			}
		}
	}
	return false
}

func (c *checker) declaredHasGrades() bool {
	for _, id := range c.declaredTables() {
		if t, ok := c.def.CodeTables[id]; ok && len(t.Grades) > 0 {
			return true
		}
	}
	return false
}

func (c *checker) declaredContent() {
	d := c.def.Declared
	if d == nil {
		return
	}
	if !c.hasPanelOfKind(InputChecklist) {
		c.add("declared-content", "declared-content is set but no panel is a checklist")
	}
	if d.Sections < 1 {
		c.add("declared-content.sections", "sections must be 1 or more")
	}
	if len(d.Elements) == 0 {
		c.add("declared-content.elements", "at least one difficulty table is required")
	}
	where := map[Code]string{} // code → table
	check := func(path string, ids []string, kind string) {
		for i, id := range ids {
			ipath := fmt.Sprintf("%s[%d]", path, i)
			t := c.codeTableRef(ipath, id, kind)
			if t == nil {
				continue
			}
			for _, e := range t.Codes {
				if other, dup := where[e.Code]; dup && other != id {
					c.add(ipath, "code %q is in both %q and %q; a declared code must be found in one table", e.Code, other, id)
					continue
				}
				where[e.Code] = id
			}
		}
	}
	check("declared-content.elements", d.Elements, TableDifficulty)
	check("declared-content.connections", d.Connections, TableConnection)

	// The grade-profile tie-break compares grades across every declared table,
	// so their grade orders must agree: the shorter list is a prefix of the longer.
	var order []string
	var orderFrom string
	for _, id := range c.declaredTables() {
		t, ok := c.def.CodeTables[id]
		if !ok || len(t.Grades) == 0 {
			continue
		}
		short, long := t.Grades, order
		if len(short) > len(long) {
			short, long = long, short
		}
		for i := range short {
			if short[i] != long[i] {
				c.add("declared-content", "tables %q and %q order their grades differently (%s vs %s)", orderFrom, id, strings.Join(order, ", "), strings.Join(t.Grades, ", "))
				break
			}
		}
		if len(t.Grades) > len(order) {
			order, orderFrom = t.Grades, id
		}
	}
}

// GradeOrder returns the grades used by the declared-content tables, lowest
// first, as the grade-profile tie-break compares them.
func GradeOrder(def *Definition) []string {
	if def.Declared == nil {
		return nil
	}
	var order []string
	for _, id := range append(append([]string{}, def.Declared.Elements...), def.Declared.Connections...) {
		if t, ok := def.CodeTables[id]; ok && len(t.Grades) > len(order) {
			order = t.Grades
		}
	}
	return order
}

func (c *checker) hasPanelOfKind(kind string) bool {
	for _, p := range c.def.Panels {
		if p.Input == kind {
			return true
		}
	}
	return false
}

func (c *checker) result() {
	r := &c.def.Result
	terms, err := ParseFormula(r.Formula)
	if err != nil {
		c.add("result.formula", "%v", err)
	} else {
		used := map[string]bool{}
		for _, t := range terms {
			if t.Name == AdjustmentsTerm {
				if used[t.Name] {
					c.add("result.formula", "adjustments appears more than once")
				}
				used[t.Name] = true
				continue
			}
			if c.def.Panel(t.Name) == nil {
				c.add("result.formula", "unknown panel %q", t.Name)
				continue
			}
			if used[t.Name] {
				c.add("result.formula", "panel %q appears more than once", t.Name)
			}
			used[t.Name] = true
		}
		for _, p := range c.def.Panels {
			if !used[p.ID] {
				c.add("result.formula", "panel %q is not in the formula", p.ID)
			}
		}
	}

	if r.Adjustments.Increment.Sign() <= 0 {
		c.add("result.adjustments.increment", "increment must be greater than zero")
	}
	seen := map[string]bool{}
	for i, id := range r.Adjustments.Predefined {
		path := fmt.Sprintf("result.adjustments.predefined[%d]", i)
		if seen[id] {
			c.add(path, "table %q is listed twice", id)
		}
		seen[id] = true
		c.codeTableRef(path, id, TableDeduction)
	}
	c.styleGroupPartition("result.adjustments.time", len(r.Adjustments.Time), func(i int) []string { return r.Adjustments.Time[i].StyleGroups })
	for i, t := range r.Adjustments.Time {
		path := fmt.Sprintf("result.adjustments.time[%d]", i)
		c.checkStyleGroups(path+".style-groups", t.StyleGroups)
		if t.Per <= 0 {
			c.add(path+".per", "per must be a duration greater than zero")
		}
		if t.Value.Sign() <= 0 {
			c.add(path+".value", "value must be greater than zero")
		}
	}
	c.styleGroupPartition("result.time-limits", len(r.TimeLimits), func(i int) []string { return r.TimeLimits[i].StyleGroups })
	for i, t := range r.TimeLimits {
		path := fmt.Sprintf("result.time-limits[%d]", i)
		c.checkStyleGroups(path+".style-groups", t.StyleGroups)
		if t.Minimum == nil && t.Maximum == nil {
			c.add(path, "a time limit needs a minimum, a maximum or both")
		}
		if t.Minimum != nil && t.Maximum != nil && *t.Minimum >= *t.Maximum {
			c.add(path, "minimum %s must be below maximum %s", *t.Minimum, *t.Maximum)
		}
	}
}

// styleGroupPartition checks that entries keyed by style groups do not claim a
// group twice, counting an entry with no groups as claiming every group.
func (c *checker) styleGroupPartition(path string, n int, groups func(int) []string) {
	claimed := map[string]int{}
	var catchAll = -1
	for i := 0; i < n; i++ {
		gs := groups(i)
		if len(gs) == 0 {
			if catchAll >= 0 {
				c.add(fmt.Sprintf("%s[%d]", path, i), "entry [%d] already applies to every style group", catchAll)
			}
			catchAll = i
			continue
		}
		for _, g := range gs {
			if j, dup := claimed[g]; dup {
				c.add(fmt.Sprintf("%s[%d].style-groups", path, i), "style group %q is already covered by entry [%d]", g, j)
			}
			claimed[g] = i
		}
	}
}

func (c *checker) tieBreaks() {
	if len(c.def.TieBreaks) == 0 {
		c.add("tie-breaks", "at least one tie-break is required (15.1)")
	}
	seen := map[string]int{}
	for i, t := range c.def.TieBreaks {
		path := fmt.Sprintf("tie-breaks[%d]", i)
		key := t.Value + "/" + t.Panel
		if j, dup := seen[key]; dup {
			c.add(path, "this tie-break repeats tie-breaks[%d]", j)
		}
		seen[key] = i
		needsPanel := t.Value == TieComponent || t.Value == TieLowestDiscarded || t.Value == TieSpread
		switch {
		case needsPanel && t.Panel == "":
			c.add(path, "%s needs a panel", t.Value)
			continue
		case !needsPanel && t.Panel != "":
			c.add(path+".panel", "%s does not take a panel", t.Value)
			continue
		}
		switch t.Value {
		case TieComponent, TieLowestDiscarded, TieSpread:
			p := c.def.Panel(t.Panel)
			if p == nil {
				c.add(path+".panel", "no panel is called %q", t.Panel)
				continue
			}
			if t.Value != TieComponent && p.Input != InputScore {
				c.add(path+".panel", "%s applies to a score panel; %q is a %s panel", t.Value, t.Panel, p.Input)
			}
			if t.Value == TieLowestDiscarded && !hasAggregation(p, AggTrimmedMean) {
				c.add(path+".panel", "lowest-discarded needs a panel aggregated by trimmed-mean")
			}
		case TieGradeProfile:
			if !c.hasPanelOfKind(InputChecklist) {
				c.add(path, "grade-profile needs a checklist panel")
			} else if !c.declaredHasGrades() {
				c.add(path, "grade-profile needs grades on a declared-content table")
			}
		case TieResult:
		default:
			c.add(path+".value", "unknown tie-break value %q", t.Value)
		}
	}
}

func hasAggregation(p *Panel, kind string) bool {
	for _, a := range p.Aggregation {
		if a.Kind == kind {
			return true
		}
	}
	return false
}

func (c *checker) presentation() {
	pr := &c.def.Presentation

	var scorePanels []*Panel
	for i := range c.def.Panels {
		if c.def.Panels[i].Input == InputScore {
			scorePanels = append(scorePanels, &c.def.Panels[i])
		}
	}
	seenLabel := map[string]int{}
	for i, h := range pr.Hints {
		path := fmt.Sprintf("presentation.hints[%d]", i)
		if h.Category == "" {
			c.add(path+".category", "a hint needs the label category it applies to")
		}
		within := map[string]bool{}
		for j, l := range h.Labels {
			lpath := fmt.Sprintf("%s.labels[%d]", path, j)
			if within[l] {
				c.add(lpath, "label %q is listed twice", l)
				continue
			}
			within[l] = true
			key := h.Category + "/" + l
			if k, dup := seenLabel[key]; dup {
				c.add(lpath, "label %q in category %q already has a hint at hints[%d]", l, h.Category, k)
			}
			seenLabel[key] = i
		}
		if h.Range.Min.Cmp(h.Range.Max) > 0 {
			c.add(path+".range", "min %s is above max %s", dec(h.Range.Min), dec(h.Range.Max))
		}
		targets := scorePanels
		if h.Panel != "" {
			p := c.def.Panel(h.Panel)
			switch {
			case p == nil:
				c.add(path+".panel", "no panel is called %q", h.Panel)
				continue
			case p.Input != InputScore:
				c.add(path+".panel", "hints apply to score panels; %q is a %s panel", h.Panel, p.Input)
				continue
			}
			targets = []*Panel{p}
		} else if len(scorePanels) == 0 {
			c.add(path, "hints apply to score panels, and this ruleset has none")
			continue
		}
		for _, p := range targets {
			if p.Range == nil {
				continue
			}
			if h.Range.Min.Cmp(p.Range.Min) < 0 || h.Range.Max.Cmp(p.Range.Max) > 0 {
				c.add(path+".range", "%s–%s is outside panel %q's range %s–%s", dec(h.Range.Min), dec(h.Range.Max), p.ID, dec(p.Range.Min), dec(p.Range.Max))
			}
		}
	}

	if pr.AfterPublish != nil {
		c.unique("presentation.after-publish.judges-see", pr.AfterPublish.JudgesSee)
	}
	c.unique("presentation.display.show", pr.Display.Show)
	seenPanel := map[string]int{}
	for i, dp := range pr.Display.Panels {
		path := fmt.Sprintf("presentation.display.panels[%d]", i)
		if j, dup := seenPanel[dp.Panel]; dup {
			c.add(path+".panel", "panel %q already appears at panels[%d]", dp.Panel, j)
		}
		seenPanel[dp.Panel] = i
		p := c.def.Panel(dp.Panel)
		if p == nil {
			c.add(path+".panel", "no panel is called %q", dp.Panel)
			continue
		}
		want := map[string]string{DisplayInputs: InputScore, "codes": InputTimedMarks, "elements": InputChecklist}
		if kind, ok := want[dp.Detail]; ok && p.Input != kind {
			c.add(path+".detail", "%s is shown for %s panels; %q is a %s panel", dp.Detail, kind, dp.Panel, p.Input)
		}
	}
}

func (c *checker) unique(path string, items []string) {
	seen := map[string]bool{}
	for i, s := range items {
		if seen[s] {
			c.add(fmt.Sprintf("%s[%d]", path, i), "%q is listed twice", s)
		}
		seen[s] = true
	}
}

func (c *checker) examples() {
	names := map[string]int{}
	for i, ex := range c.def.Examples {
		path := fmt.Sprintf("examples[%d]", i)
		if j, dup := names[ex.Name]; dup {
			c.add(path+".name", "example name %q is already used by examples[%d]", ex.Name, j)
		}
		names[ex.Name] = i
		for _, id := range slices.Sorted(maps.Keys(ex.Inputs)) {
			ipath := path + ".inputs." + id
			if c.def.Panel(id) == nil {
				c.add(ipath, "no panel is called %q", id)
				continue
			}
			if _, head := ex.Inputs[id]["head"]; head && id != c.def.HeadJudgePanel {
				c.add(ipath+".head", "only the head judge panel (%q) takes a head score", c.def.HeadJudgePanel)
			}
		}
		for _, id := range slices.Sorted(maps.Keys(ex.Expect.Components)) {
			if c.def.Panel(id) == nil {
				c.add(path+".expect.components."+id, "no panel is called %q", id)
			}
		}
		switch {
		case ex.Declared != nil && c.def.Declared == nil:
			c.add(path+".declared", "this ruleset has no declared-content")
		case c.def.Declared != nil && ex.Declared != nil && len(ex.Declared) != c.def.Declared.Sections:
			c.add(path+".declared", "%d sections declared; declared-content has %d", len(ex.Declared), c.def.Declared.Sections)
		}
	}
}

// dec formats a decimal as it was written, keeping trailing zeros ("10.00").
func dec(d decimal.Decimal) string {
	if d.Exponent() < 0 {
		return d.StringFixed(-d.Exponent())
	}
	return d.String()
}

var _ = sort.Strings
