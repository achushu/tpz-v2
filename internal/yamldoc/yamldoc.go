// Package yamldoc reads YAML documents that are described by a JSON Schema
// (stack.md S6): ruleset definitions and competition files. It parses the
// YAML, checks it against the schema, decodes it into Go types, and locates
// every problem by line, column and path so that people can fix their files.
package yamldoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// Problem is one thing wrong with a document, with where it is.
type Problem struct {
	// Path locates the problem in the document, e.g. "panels[0].range.max".
	// Empty for the document as a whole.
	Path string
	// Line and Column are the 1-based position in the source, or 0 when the
	// problem has no position (a document built in code, or the whole file).
	Line, Column int
	Message      string
}

// Error formats the problem as "line L:C path: message".
func (p Problem) Error() string {
	var sb strings.Builder
	if p.Line > 0 {
		fmt.Fprintf(&sb, "line %d:%d ", p.Line, p.Column)
	}
	if p.Path != "" {
		sb.WriteString(p.Path)
		sb.WriteString(": ")
	}
	sb.WriteString(p.Message)
	return sb.String()
}

// Problems is a list of problems; it is the error the loaders return.
type Problems []Problem

// Error lists every problem on its own line.
func (ps Problems) Error() string {
	lines := make([]string, len(ps))
	for i, p := range ps {
		lines[i] = p.Error()
	}
	return strings.Join(lines, "\n")
}

// CompileSchema compiles a draft 2020-12 JSON Schema given as JSON.
func CompileSchema(name string, schemaJSON []byte) (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(name, doc); err != nil {
		return nil, err
	}
	return c.Compile(name)
}

// Document is a parsed YAML document that passed its schema.
type Document struct {
	root      *yaml.Node
	canonical []byte
	// Instance is the document as generic JSON values (json.Number for
	// numbers), for callers that need to look at it before decoding.
	Instance any
}

// Parse parses YAML and checks it against the schema. On failure the
// problems carry their locations.
func Parse(src []byte, schema *jsonschema.Schema) (*Document, Problems) {
	return ParseWith(src, schema, nil)
}

// ParseWith is Parse with a step between parsing and the schema check: pre
// sees the generic document and may return a changed one, which is what
// upgrading an earlier format version in memory needs. Problems it returns
// end the parse.
func ParseWith(src []byte, schema *jsonschema.Schema, pre func(instance any) (any, Problems)) (*Document, Problems) {
	var root yaml.Node
	if err := yaml.Unmarshal(src, &root); err != nil {
		return nil, Problems{yamlProblem(err)}
	}
	var generic any
	if root.Kind != 0 {
		if err := root.Decode(&generic); err != nil {
			return nil, Problems{yamlProblem(err)}
		}
	}
	canonical, err := json.Marshal(generic)
	if err != nil {
		return nil, Problems{{Message: "document must be a mapping with string keys: " + err.Error()}}
	}
	var instance any
	dec := json.NewDecoder(bytes.NewReader(canonical))
	dec.UseNumber()
	if err := dec.Decode(&instance); err != nil {
		return nil, Problems{{Message: err.Error()}}
	}
	doc := &Document{root: &root, canonical: canonical, Instance: instance}
	if pre != nil {
		changed, ps := pre(instance)
		if len(ps) > 0 {
			doc.Locate(ps)
			return nil, ps
		}
		if changed != nil {
			instance = changed
			if doc.canonical, err = json.Marshal(instance); err != nil {
				return nil, Problems{{Message: err.Error()}}
			}
			doc.Instance = instance
		}
	}
	if err := schema.Validate(instance); err != nil {
		ve, ok := err.(*jsonschema.ValidationError)
		if !ok {
			return nil, Problems{{Message: err.Error()}}
		}
		ps := schemaProblems(ve)
		doc.Locate(ps)
		return nil, ps
	}
	return doc, nil
}

// Decode decodes the document into v, refusing unknown fields and keeping
// numbers exact.
func (d *Document) Decode(v any) error {
	dec := json.NewDecoder(bytes.NewReader(d.canonical))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// Locate fills in Line and Column for problems that have a path but no
// position, from the parsed YAML tree. A path that resolves only partly (a
// missing required key, say) gets the position of the deepest node found.
func (d *Document) Locate(ps Problems) {
	for i := range ps {
		if ps[i].Line > 0 {
			continue
		}
		if n := findNode(d.root, SplitPath(ps[i].Path)); n != nil {
			ps[i].Line, ps[i].Column = n.Line, n.Column
		}
	}
}

func yamlProblem(err error) Problem {
	msg := strings.TrimPrefix(err.Error(), "yaml: ")
	p := Problem{Message: msg}
	// The YAML library's messages start "line N: ..." for syntax errors.
	if rest, ok := strings.CutPrefix(msg, "line "); ok {
		if num, after, ok := strings.Cut(rest, ":"); ok {
			if n, err := strconv.Atoi(num); err == nil {
				p.Line, p.Column = n, 1
				p.Message = strings.TrimSpace(after)
			}
		}
	}
	return p
}

var englishPrinter = message.NewPrinter(language.English)

// schemaProblems flattens a validation error tree into one problem per leaf,
// ordered by instance location.
func schemaProblems(ve *jsonschema.ValidationError) Problems {
	var ps Problems
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			ps = append(ps, Problem{
				Path:    FormatPath(e.InstanceLocation),
				Message: e.ErrorKind.LocalizedString(englishPrinter),
			})
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(ve)
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].Path < ps[j].Path })
	return ps
}

// FormatPath renders instance-location tokens as "a.b[0].c".
func FormatPath(tokens []string) string {
	var sb strings.Builder
	for _, t := range tokens {
		if _, err := strconv.Atoi(t); err == nil {
			fmt.Fprintf(&sb, "[%s]", t)
			continue
		}
		if sb.Len() > 0 {
			sb.WriteByte('.')
		}
		sb.WriteString(t)
	}
	return sb.String()
}

// SplitPath is the inverse of FormatPath.
func SplitPath(path string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(path); i++ {
		switch path[i] {
		case '.':
			flush()
		case '[':
			flush()
			end := strings.IndexByte(path[i:], ']')
			if end < 0 {
				cur.WriteString(path[i:])
				i = len(path)
				continue
			}
			tokens = append(tokens, path[i+1:i+end])
			i += end
		default:
			cur.WriteByte(path[i])
		}
	}
	flush()
	return tokens
}

func findNode(n *yaml.Node, tokens []string) *yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return nil
		}
		n = n.Content[0]
	}
	for _, t := range tokens {
		switch n.Kind {
		case yaml.MappingNode:
			var next *yaml.Node
			for i := 0; i+1 < len(n.Content); i += 2 {
				if n.Content[i].Value == t {
					next = n.Content[i+1]
					break
				}
			}
			if next == nil {
				return n
			}
			n = next
		case yaml.SequenceNode:
			idx, err := strconv.Atoi(t)
			if err != nil || idx < 0 || idx >= len(n.Content) {
				return n
			}
			n = n.Content[idx]
		default:
			return n
		}
	}
	return n
}
