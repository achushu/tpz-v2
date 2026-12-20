// Package ruleset loads and validates ruleset definitions (design.md section 4).
//
// A definition is a YAML document. Loading converts it to a JSON value, checks it
// against the published JSON Schema (schema/ruleset.schema.json), decodes it into
// a Definition and then checks the rules the schema cannot express: every panel
// size has a rule, every reference resolves, every building block exists. Each
// problem names its location in the document (requirement 3.3).
package ruleset

import (
	"maps"
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

// StyleGroupOf returns the style group a style belongs to, or "" when the
// definition groups no such style.
func (d *Definition) StyleGroupOf(style string) string {
	for group, styles := range d.StyleGroups {
		for _, s := range styles {
			if s == style {
				return group
			}
		}
	}
	return ""
}

// Definition is one ruleset definition (design.md section 4.1).
type Definition struct {
	Format         int                  `json:"format"`
	ID             string               `json:"id"`
	Version        int                  `json:"version"`
	Name           string               `json:"name"`
	Authority      string               `json:"authority"`
	Edition        string               `json:"edition"`
	Pairing        bool                 `json:"pairing"`
	StyleGroups    map[string][]string  `json:"style-groups"`
	Panels         []Panel              `json:"panels"`
	HeadJudgePanel string               `json:"head-judge-panel"`
	CodeTables     map[string]CodeTable `json:"code-tables"`
	Declared       *DeclaredContent     `json:"declared-content"`
	Result         Result               `json:"result"`
	TieBreaks      []TieBreak           `json:"tie-breaks"`
	Presentation   Presentation         `json:"presentation"`
	Examples       []Example            `json:"examples"`
}

// Panel returns the panel with the given id, or nil.
func (d *Definition) Panel(id string) *Panel {
	for i := range d.Panels {
		if d.Panels[i].ID == id {
			return &d.Panels[i]
		}
	}
	return nil
}

// Input kinds (design.md section 4.2).
const (
	InputScore      = "score"
	InputTimedMarks = "timed-marks"
	InputChecklist  = "checklist"
)

// Aggregation kinds (design.md section 4.2).
const (
	AggTrimmedMean      = "trimmed-mean"
	AggTimedAgreement   = "timed-agreement"
	AggElementAgreement = "element-agreement"
	AggCappedSum        = "capped-sum"
)

// Panel is one judging panel of a ruleset.
type Panel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Input string `json:"input"`
	// Range applies to score panels.
	Range *Range `json:"range"`
	// Codes names the deduction table a timed-marks panel's codes come from.
	Codes string `json:"codes"`
	// HeadJudgeCodes names further deduction tables whose codes count as
	// deductions of this timed-marks panel when the head judge applies one
	// (11.3): tables of the head judge's own, which no judge marks from.
	HeadJudgeCodes   []string      `json:"head-judge-codes"`
	MinimumPositions int           `json:"minimum-positions"`
	DefaultSize      int           `json:"default-size"`
	Sizes            SizeSet       `json:"sizes"`
	Aggregation      []Aggregation `json:"aggregation"`
}

// Range is the valid range and increment of a score input.
type Range struct {
	Min       decimal.Decimal `json:"min"`
	Max       decimal.Decimal `json:"max"`
	Increment decimal.Decimal `json:"increment"`
}

// Aggregation is one step of turning a panel's inputs into a component. Which
// fields apply depends on Kind; the validator checks that nothing else is set.
type Aggregation struct {
	Kind string `json:"kind"`

	// trimmed-mean
	Drop     []DropRule `json:"drop"`
	Rounding *Rounding  `json:"rounding"` // also capped-sum

	// timed-agreement
	Window  Duration         `json:"window"`
	Minimum []MinimumRule    `json:"minimum"` // also element-agreement
	Base    *decimal.Decimal `json:"base"`

	// element-agreement
	Untouched string `json:"untouched"`

	// capped-sum
	Caps                          map[string]decimal.Decimal `json:"caps"`
	Positional                    *bool                      `json:"positional"`
	ConnectionDependsOnTechniques *bool                      `json:"connection-depends-on-techniques"`
	MismatchVoidsTechnique        *bool                      `json:"mismatch-voids-technique"`
	// EachCombinationOnce, when true, counts a combination declared more
	// than once at its first attempt only (IWUF 2024, Article 22 §2.3). It
	// may be left out, which is false.
	EachCombinationOnce *bool `json:"each-combination-once"`
}

// DropRule gives the number of highest and of lowest scores dropped for a set
// of score counts.
type DropRule struct {
	Sizes SizeSet `json:"sizes"`
	Count int     `json:"count"`
}

// MinimumRule gives the minimum number of agreeing judges for a set of panel
// sizes.
type MinimumRule struct {
	Sizes  SizeSet `json:"sizes"`
	Judges int     `json:"judges"`
}

// Rounding is a number of decimal places and a rounding mode.
type Rounding struct {
	Places int    `json:"places"`
	Mode   string `json:"mode"`
}

// Code table kinds.
const (
	TableDeduction  = "deduction"
	TableDifficulty = "difficulty"
	TableConnection = "connection"
)

// Element classes used by capped-sum caps.
const (
	ClassTechnique  = "technique"
	ClassConnection = "connection"
)

// CodeTable is a table of codes with values and names.
type CodeTable struct {
	Kind string `json:"kind"`
	// Grades lists the grades used by this table's codes, lowest first.
	Grades []string    `json:"grades"`
	Codes  []CodeEntry `json:"codes"`
	// Sections are the headings a reference chart groups the table's codes
	// under, in order (8.11); a code in none goes under a last heading with
	// no name. They change no result.
	Sections []CodeSection `json:"sections"`
	// AllCodes lists the style groups that take every code of the table,
	// whatever the codes' ByStyle and Styles say: a family whose routines
	// may hold anything. It changes no result.
	AllCodes []string `json:"all-codes"`
}

// CodeSection is one heading of a code table and the codes under it.
type CodeSection struct {
	Names map[string]string `json:"names"`
	Codes []Code            `json:"codes"`
}

// Find returns the entry for a code, or nil when the table has no such code.
func (t *CodeTable) Find(code Code) *CodeEntry {
	for i := range t.Codes {
		if t.Codes[i].Code == code {
			return &t.Codes[i]
		}
	}
	return nil
}

// FindFold is Find for a code as a person typed it: letters match in either
// case, so "70a" finds "70A". An exact match wins where a table holds codes
// that differ only by case. The entry's Code is the code as the table writes
// it, which is what gets recorded. Deduction codes are looked up this way.
func (t *CodeTable) FindFold(code Code) *CodeEntry {
	if e := t.Find(code); e != nil {
		return e
	}
	for i := range t.Codes {
		if strings.EqualFold(string(t.Codes[i].Code), string(code)) {
			return &t.Codes[i]
		}
	}
	return nil
}

// CodeEntry is one code in a table. Value, Grade and Names are the general
// entry; ByStyle overrides any of them for a style group, where the rules word
// or value a code differently per style family (design §4.1).
type CodeEntry struct {
	Code  Code            `json:"code"`
	Value decimal.Decimal `json:"value"`
	Class string          `json:"class"`
	Grade string          `json:"grade"`
	// Names is the code's name per language: for a deduction, what is
	// deducted for.
	Names map[string]string `json:"names"`
	// Technique names, per language, the technique or techniques a
	// deduction code belongs to ("Snap/Spring Kick; Heel Push Kick; Side
	// Kick"), where the rules give them. A judge recognises a code by it
	// sooner than by the deduction's wording, so it is the hint shown when
	// a code is entered (8.2). It changes no result.
	Technique map[string]string `json:"technique"`
	// Short is the short name a screen shows in place of a longer one, per
	// language (3.11). For a deduction code it is the hint (8.2), in place of
	// Technique or Names where those run long ("Standing Leg-Hold Balance").
	// For a difficulty technique it stands in place of Names on the checklist
	// (9.1). For a connection it names what the connection adds to the
	// technique before it: the landing or stance it ends in ("Cross-Legged
	// Sitting"), or the step limit between two techniques ("(within 4
	// steps)"); the checklist shows it in place of Names, which repeat the
	// techniques' names. A language it leaves out reads the longer name. It
	// changes no result.
	Short map[string]string `json:"short"`
	// Limit is the most a deduction code takes off its panel in one routine,
	// however often it stands; nil for a code with no limit. Deduction
	// tables only.
	Limit *decimal.Decimal `json:"limit"`
	// ByStyle holds per-style-group overrides, keyed by style group.
	ByStyle map[string]StyleVariant `json:"by-style"`
	// Styles lists the event styles the code applies to, where it applies to
	// some styles of its families only (a staff technique in the changquan
	// family). It narrows what a reference chart lists and restricts nothing
	// that is accepted (3.10, 8.2).
	Styles []string `json:"styles"`
}

// StyleVariant is a code's wording, value or grade for one style group. A
// field left empty falls back to the general entry.
type StyleVariant struct {
	Names     map[string]string `json:"names"`
	Technique map[string]string `json:"technique"`
	Short     map[string]string `json:"short"`
	Value     *decimal.Decimal  `json:"value"`
	Grade     string            `json:"grade"`
	Limit     *decimal.Decimal  `json:"limit"`
}

// CodeApplies reports whether a code of a table applies to an event style, as
// the reference charts read it (3.10): an event with no style, and a style
// of a group the table names in AllCodes, take every code; otherwise the
// style's group must be one the code's ByStyle names, where it names any, and
// the style one of the code's Styles, where it has them. It says what a chart
// lists; every code of the table is accepted whatever it answers (8.2).
func (d *Definition) CodeApplies(t *CodeTable, e *CodeEntry, style string) bool {
	if style == "" {
		return true
	}
	group := d.StyleGroupOf(style)
	if slices.Contains(t.AllCodes, group) {
		return true
	}
	if len(e.ByStyle) > 0 {
		if _, ok := e.ByStyle[group]; !ok {
			return false
		}
	}
	return len(e.Styles) == 0 || slices.Contains(e.Styles, style)
}

// For returns the code's value, grade and names for a style group, falling
// back to the general entry where the group has no override. An empty group
// gives the general entry.
func (e *CodeEntry) For(styleGroup string) (value decimal.Decimal, grade string, names map[string]string) {
	value, grade, names = e.Value, e.Grade, e.Names
	v, ok := e.ByStyle[styleGroup]
	if !ok {
		return
	}
	if v.Value != nil {
		value = *v.Value
	}
	if v.Grade != "" {
		grade = v.Grade
	}
	if len(v.Names) > 0 {
		names = v.Names
	}
	return
}

// LimitFor returns the most the code takes off its panel in one routine for a
// style group, the group's own limit before the general one; nil when the
// code has none.
func (e *CodeEntry) LimitFor(styleGroup string) *decimal.Decimal {
	if v, ok := e.ByStyle[styleGroup]; ok && v.Limit != nil {
		return v.Limit
	}
	return e.Limit
}

// TechniqueFor returns the technique names for a style group, falling back
// to the general entry's; empty where the rules name no technique.
func (e *CodeEntry) TechniqueFor(styleGroup string) map[string]string {
	if v, ok := e.ByStyle[styleGroup]; ok && len(v.Technique) > 0 {
		return v.Technique
	}
	return e.Technique
}

// ShortFor returns the code's short name for a style group, language by
// language: the group's own before the general one. It is empty where the
// table gives none, and holds only the languages the table wrote: a screen
// reads the longer name in any other (3.11).
func (e *CodeEntry) ShortFor(styleGroup string) map[string]string {
	v, ok := e.ByStyle[styleGroup]
	if !ok || len(v.Short) == 0 {
		return e.Short
	}
	out := maps.Clone(v.Short)
	for lang, text := range e.Short {
		if _, ok := out[lang]; !ok {
			out[lang] = text
		}
	}
	return out
}

// DeclaredContent says what an entry must declare for checklist panels.
type DeclaredContent struct {
	Sections    int      `json:"sections"`
	Elements    []string `json:"elements"`
	Connections []string `json:"connections"`
}

// Result is the formula and its rounding, with the adjustments the head judge
// may apply and the time limits.
type Result struct {
	Formula     string      `json:"formula"`
	Rounding    Rounding    `json:"rounding"`
	Adjustments Adjustments `json:"adjustments"`
	TimeLimits  []TimeLimit `json:"time-limits"`
}

// Adjustments describes head judge adjustments. They are not limited by the
// definition (11.4); only the increment is validated.
type Adjustments struct {
	Increment  decimal.Decimal `json:"increment"`
	Predefined []string        `json:"predefined"`
	Time       []TimeDeduction `json:"time"`
}

// TimeDeduction is a deduction per started period over or under the time limit.
type TimeDeduction struct {
	StyleGroups []string        `json:"style-groups"`
	Per         Duration        `json:"per"`
	Value       decimal.Decimal `json:"value"`
}

// TimeLimit gives a routine's minimum and maximum duration for style groups.
type TimeLimit struct {
	StyleGroups []string  `json:"style-groups"`
	Minimum     *Duration `json:"minimum"`
	Maximum     *Duration `json:"maximum"`
}

// Tie-break values (design.md section 4.1).
const (
	TieResult          = "result"
	TieComponent       = "component"
	TieGradeProfile    = "grade-profile"
	TieLowestDiscarded = "lowest-discarded"
	TieSpread          = "spread"
)

// TieBreak is one value to compare, with the direction that wins.
type TieBreak struct {
	Value     string `json:"value"`
	Panel     string `json:"panel"`
	Direction string `json:"direction"`
}

// Presentation covers hints, what judges see after publication and the display.
type Presentation struct {
	Hints        []Hint        `json:"hints"`
	AfterPublish *AfterPublish `json:"after-publish"`
	Display      Display       `json:"display"`
}

// Hint is a scoring range shown beside the entry field for entries whose label
// in a category is one of Labels (7.7).
type Hint struct {
	Category string    `json:"category"`
	Labels   []string  `json:"labels"`
	Panel    string    `json:"panel"`
	Range    HintRange `json:"range"`
}

// HintRange is the suggested range of a hint.
type HintRange struct {
	Min decimal.Decimal `json:"min"`
	Max decimal.Decimal `json:"max"`
}

// AfterPublish says what judges see after a result is published (7.8).
type AfterPublish struct {
	JudgesSee []string `json:"judges-see"`
}

// Display says what the public display shows (14.3).
type Display struct {
	Show   []string       `json:"show"`
	Panels []DisplayPanel `json:"panels"`
}

// What a display definition may show: DisplayRank in Show, the competitor's
// rank on the result screen; DisplayInputs as a panel's Detail, which is for
// score panels. The judges' scores are listed for every score panel when the
// organizer has the displays list them (14.10), whatever its Detail.
const (
	DisplayRank   = "rank"
	DisplayInputs = "inputs"
)

// DisplayPanel says what detail the display shows for one panel.
type DisplayPanel struct {
	Panel  string `json:"panel"`
	Detail string `json:"detail"`
}

// Example is a worked case with its expected result (3.4). Examples are run by
// the example runner (task 6); here only their references are checked.
type Example struct {
	Name string `json:"name"`
	// Style is the event's style, picking the style group for per-style values.
	Style string `json:"style"`
	// PanelSizes gives the layout size of timed-marks and checklist panels; a
	// panel left out has its default size.
	PanelSizes  map[string]int            `json:"panel-sizes"`
	Declared    []string                  `json:"declared"`
	Inputs      map[string]map[string]any `json:"inputs"`
	Adjustments []ExampleAdjustment       `json:"adjustments"`
	Expect      Expect                    `json:"expect"`
}

// ExampleAdjustment is one adjustment applied in an example.
type ExampleAdjustment struct {
	Code   Code            `json:"code"`
	Value  decimal.Decimal `json:"value"`
	Reason string          `json:"reason"`
}

// Expect is an example's expected result and components.
type Expect struct {
	Result     decimal.Decimal            `json:"result"`
	Components map[string]decimal.Decimal `json:"components"`
}
