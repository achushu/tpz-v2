package ruleset

import "sort"

// A head judge applies a deduction by its code (11.3). The code is looked up
// across the definition's deduction tables, and the table it is found in says
// what it counts as: a deduction of the timed-marks panel that claims the
// table — as the codes its judges mark from, or among its head-judge-codes —
// or else an adjustment of the result. The ring and the engine both ask
// here, so that they cannot disagree.

// DeductionTables lists the definition's deduction tables in the order a
// head judge's code is looked up in them: the predefined ones first, as the
// definition lists them, then the others by id.
func (d *Definition) DeductionTables() []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range d.Result.Adjustments.Predefined {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	var rest []string
	for id, t := range d.CodeTables {
		if !seen[id] && t.Kind == TableDeduction {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// FindDeduction looks a code up in the deduction tables and returns its
// entry with the id of the table that holds it, or nil. Letters match in
// either case (8.2); a code written exactly as given wins over one that
// differs by case in an earlier table.
func (d *Definition) FindDeduction(code Code) (*CodeEntry, string) {
	tables := d.DeductionTables()
	for _, id := range tables {
		t := d.CodeTables[id]
		if e := t.Find(code); e != nil {
			return e, id
		}
	}
	for _, id := range tables {
		t := d.CodeTables[id]
		if e := t.FindFold(code); e != nil {
			return e, id
		}
	}
	return nil, ""
}

// DeductionPanel returns the id of the timed-marks panel a head judge's code
// counts on: the panel whose judges mark from the table the code is found
// in, or that names the table among its head-judge-codes. It is "" for a
// code of a table no panel claims, or an unknown code, which stays an
// adjustment of the result. A table is claimed by one panel at most
// (validated), so the answer does not depend on the panels' order.
func (d *Definition) DeductionPanel(code Code) string {
	if code == "" {
		return ""
	}
	_, table := d.FindDeduction(code)
	if table == "" {
		return ""
	}
	for i := range d.Panels {
		p := &d.Panels[i]
		if p.Input != InputTimedMarks {
			continue
		}
		if p.Codes == table {
			return p.ID
		}
		for _, id := range p.HeadJudgeCodes {
			if id == table {
				return p.ID
			}
		}
	}
	return ""
}
