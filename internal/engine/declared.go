package engine

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"tpz/internal/ruleset"
)

// Declared-content grammar (design §4.1, 2.10), in the IWUF notation. An entry
// declares one text per section. A section is combinations separated by
// whitespace; a combination is tokens joined by "+" in performance order. The
// first token is a technique. Each following token forms, with the token
// before it, a connection code "before+token" looked up in the connection
// tables; the token itself is a technique if it is in the difficulty tables
// (two techniques connected), or otherwise a landing or stance that is part
// of the connection and ends the combination:
//
//	323B+1          technique 323B, connection "323B+1" (landing in horse stance)
//	312A+324B       technique 312A, connection "312A+324B", technique 324B
//	312A+323B+1     312A, connection "312A+323B", 323B, connection "323B+1"
//	445A+9          a connection standing alone: its first movement is not a
//	                difficulty technique, and "445A+9" is in the connection tables
//
// Codes are accepted whatever the event's style (2.10); values, grades and
// names come from the tables for the event's style group, falling back to
// the general entry.

// Element is one declared technique or connection, in sheet order.
type Element struct {
	// Index is the element's position in the whole sheet, from 0.
	Index int
	// Section and Combination locate it in the declaration, both from 0.
	Section, Combination int
	Code                 ruleset.Code
	Class                string // ruleset.ClassTechnique or ruleset.ClassConnection
	Value                decimal.Decimal
	Grade                string
	Names                map[string]string
	// Short is the element's short name for the style group where the tables
	// give one: for a connection its landing, or the step limit between the
	// techniques it joins; for a technique a shorter name than Names.
	Short map[string]string
}

// IsTechnique reports whether the element is a technique.
func (e Element) IsTechnique() bool { return e.Class == ruleset.ClassTechnique }

// Declaration is a parsed declared sheet.
type Declaration struct {
	Elements []Element
	// Sections counts the sections declared, including empty ones.
	Sections int
	// StyleGroup is the style group the values were taken for ("" for none).
	StyleGroup string
}

// Neighbours returns the elements immediately before and after e within its
// combination, or nil at the ends.
func (d *Declaration) Neighbours(e Element) (prev, next *Element) {
	if e.Index > 0 {
		p := &d.Elements[e.Index-1]
		if p.Section == e.Section && p.Combination == e.Combination {
			prev = p
		}
	}
	if e.Index+1 < len(d.Elements) {
		n := &d.Elements[e.Index+1]
		if n.Section == e.Section && n.Combination == e.Combination {
			next = n
		}
	}
	return prev, next
}

// AttachedTechnique returns the technique a connection is attached to: the
// technique before it in the combination. It is nil for a technique.
func (d *Declaration) AttachedTechnique(c Element) *Element {
	if c.IsTechnique() {
		return nil
	}
	prev, _ := d.Neighbours(c)
	if prev != nil && prev.IsTechnique() {
		return prev
	}
	return nil
}

// FailsWith returns the indices of the techniques whose failure fails element
// i, in sheet order (9.2, D3): for a connection, the element immediately
// before it and the element immediately after it in its combination, each
// when it is a technique. A technique that is not successfully executed
// leaves the connection into it and the connection out of it unconfirmed.
// Nothing fails a technique this way, and a connection standing alone, with
// no technique beside it, depends on none.
func (d *Declaration) FailsWith(i int) []int {
	if i < 0 || i >= len(d.Elements) || d.Elements[i].IsTechnique() {
		return nil
	}
	var out []int
	prev, next := d.Neighbours(d.Elements[i])
	for _, t := range []*Element{prev, next} {
		if t != nil && t.IsTechnique() {
			out = append(out, t.Index)
		}
	}
	return out
}

// Repeated says, for each element in sheet order, whether it belongs to a
// combination declared earlier on the sheet: one with the same codes in the
// same order, in any section. A combination is one group of a section as the
// sheet writes it, a technique with its connections or a technique alone, so
// 323B+1 declared twice is repeated at its second place, and 323B+1 beside
// 323B+4 or 312A+323B+1 is not, although they share a technique.
func (d *Declaration) Repeated() []bool {
	out := make([]bool, len(d.Elements))
	seen := map[string]bool{}
	for i := 0; i < len(d.Elements); {
		j := i
		var key strings.Builder
		for ; j < len(d.Elements) && d.Elements[j].Section == d.Elements[i].Section && d.Elements[j].Combination == d.Elements[i].Combination; j++ {
			key.WriteString(string(d.Elements[j].Code))
			key.WriteByte(' ')
		}
		if seen[key.String()] {
			for k := i; k < j; k++ {
				out[k] = true
			}
		}
		seen[key.String()] = true
		i = j
	}
	return out
}

// DeclarationError says what is wrong with a declaration and where (9.4).
type DeclarationError struct {
	// Section is 1-based; Token is the offending code or combination, or "".
	Section int
	Token   string
	Message string
}

func (e *DeclarationError) Error() string {
	var sb strings.Builder
	if e.Section > 0 {
		fmt.Fprintf(&sb, "section %d", e.Section)
		if e.Token != "" {
			fmt.Fprintf(&sb, ", %q", e.Token)
		}
		sb.WriteString(": ")
	}
	sb.WriteString(e.Message)
	return sb.String()
}

// ParseDeclaration parses one text per section against the ruleset's
// declared-content tables, taking values for the given style group. It checks
// the form and that each code exists (2.10) and nothing more: whether a code
// suits the event is the athlete's registration responsibility. The error is
// a *DeclarationError.
func ParseDeclaration(def *ruleset.Definition, styleGroup string, sections []string) (*Declaration, error) {
	dc := def.Declared
	if dc == nil {
		return nil, &DeclarationError{Message: "this ruleset has no declared content"}
	}
	if len(sections) != dc.Sections {
		return nil, &DeclarationError{Message: fmt.Sprintf("%d sections declared; the ruleset has %d", len(sections), dc.Sections)}
	}
	decl := &Declaration{Sections: len(sections), StyleGroup: styleGroup}
	for s, text := range sections {
		for c, combination := range strings.Fields(text) {
			tokens := strings.Split(combination, "+")
			fail := func(token, msg string) (*Declaration, error) {
				return nil, &DeclarationError{Section: s + 1, Token: token, Message: msg}
			}
			for _, t := range tokens {
				if t == "" {
					return fail(combination, "a code is missing beside a + sign")
				}
			}
			first := lookup(def, dc.Elements, ruleset.Code(tokens[0]))
			start := 1
			prevIsTechnique := true
			switch {
			case first != nil:
				decl.add(s, c, ruleset.Code(tokens[0]), ruleset.ClassTechnique, first, styleGroup)
			case len(tokens) >= 2 && lookup(def, dc.Connections, ruleset.Code(tokens[0]+"+"+tokens[1])) != nil:
				// A connection that stands alone, such as throw + dive roll + catch
				// (445A+9), whose first movement is not a difficulty technique.
				pair := ruleset.Code(tokens[0] + "+" + tokens[1])
				decl.add(s, c, pair, ruleset.ClassConnection, lookup(def, dc.Connections, pair), styleGroup)
				start, prevIsTechnique = 2, false
			default:
				return fail(tokens[0], "code is not in the ruleset's difficulty tables")
			}
			for i := start; i < len(tokens); i++ {
				if !prevIsTechnique {
					return fail(combination, fmt.Sprintf("nothing may follow %q, which ends the connection", tokens[i-1]))
				}
				pair := ruleset.Code(tokens[i-1] + "+" + tokens[i])
				conn := lookup(def, dc.Connections, pair)
				tech := lookup(def, dc.Elements, ruleset.Code(tokens[i]))
				switch {
				case conn == nil && tech != nil:
					return fail(combination, fmt.Sprintf("%q is not in the connection tables; declare %s and %s apart if they are not connected", string(pair), tokens[i-1], tokens[i]))
				case conn == nil:
					return fail(tokens[i], fmt.Sprintf("neither a technique nor, as %q, a connection in the ruleset's tables", string(pair)))
				}
				decl.add(s, c, pair, ruleset.ClassConnection, conn, styleGroup)
				if tech != nil {
					decl.add(s, c, ruleset.Code(tokens[i]), ruleset.ClassTechnique, tech, styleGroup)
				}
				prevIsTechnique = tech != nil
			}
		}
	}
	return decl, nil
}

func (d *Declaration) add(section, combination int, code ruleset.Code, class string, entry *ruleset.CodeEntry, styleGroup string) {
	value, grade, names := entry.For(styleGroup)
	if entry.Class != "" {
		class = entry.Class
	}
	d.Elements = append(d.Elements, Element{
		Index: len(d.Elements), Section: section, Combination: combination,
		Code: code, Class: class, Value: value, Grade: grade, Names: names, Short: entry.ShortFor(styleGroup),
	})
}

// lookup finds a code in the named tables, first table first.
func lookup(def *ruleset.Definition, tables []string, code ruleset.Code) *ruleset.CodeEntry {
	for _, id := range tables {
		t, ok := def.CodeTables[id]
		if !ok {
			continue
		}
		if e := t.Find(code); e != nil {
			return e
		}
	}
	return nil
}
