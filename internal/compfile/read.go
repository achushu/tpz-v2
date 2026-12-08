package compfile

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"tpz/internal/yamldoc"
)

// Problem is one thing wrong with a competition file: where it is, and the
// record it concerns when it concerns one (2.5).
type Problem struct {
	yamldoc.Problem
	// Record is the record type ("ring", "competitor", "event", "entry"), or
	// "" for the file as a whole; Key is the record's key when known.
	Record string
	Key    string
}

// Problems is the list of problems a check found; it is the error Check
// returns.
type Problems []Problem

// Error lists every problem on its own line.
func (ps Problems) Error() string {
	lines := make([]string, len(ps))
	for i, p := range ps {
		lines[i] = p.Error()
	}
	return strings.Join(lines, "\n")
}

var (
	schemaOnce sync.Once
	schema     *jsonschema.Schema
	schemaErr  error
)

func compiledSchema() (*jsonschema.Schema, error) {
	schemaOnce.Do(func() {
		schema, schemaErr = yamldoc.CompileSchema("competition.schema.json", schemaJSON)
	})
	return schema, schemaErr
}

// Document is a parsed competition file, before or after validation.
type Document struct {
	File *File
	// ReadVersion is the version the file stated before any upgrade.
	ReadVersion int
	doc         *yamldoc.Document
}

// Parse reads a competition file: syntax, format and version (upgrading an
// earlier version in memory, 2.13), the schema, and decoding. Validate then
// checks keys, references, rulesets and declared content.
func Parse(src []byte) (*Document, Problems) {
	sch, err := compiledSchema()
	if err != nil {
		return nil, Problems{{Problem: yamldoc.Problem{Message: "internal: competition file schema does not compile: " + err.Error()}}}
	}
	readVersion := 0
	doc, ps := yamldoc.ParseWith(src, sch, func(instance any) (any, yamldoc.Problems) {
		m, ok := instance.(map[string]any)
		if !ok {
			return nil, yamldoc.Problems{{Message: "a competition file is a mapping with format, version and the record sections"}}
		}
		if f, _ := m["format"].(string); f != Format {
			return nil, yamldoc.Problems{{Path: "format", Message: fmt.Sprintf("this is not a competition file: format is %v, not %q", m["format"], Format)}}
		}
		n, ok := m["version"].(json.Number)
		v, err := n.Int64()
		if !ok || err != nil || v < 0 {
			return nil, yamldoc.Problems{{Path: "version", Message: "version must be a whole number"}}
		}
		readVersion = int(v)
		if v > Version {
			return nil, yamldoc.Problems{{Path: "version", Message: fmt.Sprintf("the file is version %d, newer than this program reads (%d); update the program", v, Version)}}
		}
		for from := int(v); from < Version; from++ {
			step, ok := upgrades[from]
			if !ok {
				return nil, yamldoc.Problems{{Path: "version", Message: fmt.Sprintf("version %d is not a version this program knows", v)}}
			}
			if err := step(m); err != nil {
				return nil, yamldoc.Problems{{Path: "version", Message: fmt.Sprintf("upgrading from version %d: %v", from, err)}}
			}
		}
		m["version"] = json.Number(fmt.Sprint(Version))
		return m, nil
	})
	if len(ps) > 0 {
		return nil, fromYAML(ps, nil)
	}
	var f File
	if err := doc.Decode(&f); err != nil {
		return nil, Problems{{Problem: yamldoc.Problem{Message: "the file does not decode: " + err.Error()}}}
	}
	return &Document{File: &f, ReadVersion: readVersion, doc: doc}, nil
}

// upgrades holds one in-memory step per earlier version, applied to the
// generic document in order. Version 1 is the first, so there are none yet.
var upgrades = map[int]func(m map[string]any) error{}

// Check parses and validates a file in one call.
func Check(src []byte, ctx Context) (*File, Problems) {
	doc, ps := Parse(src)
	if len(ps) > 0 {
		return nil, ps
	}
	if ps := doc.Validate(ctx); len(ps) > 0 {
		return nil, ps
	}
	return doc.File, nil
}

// fromYAML lifts schema and syntax problems, naming the record each one is
// in from its path when the instance allows.
func fromYAML(ps yamldoc.Problems, f *File) Problems {
	out := make(Problems, len(ps))
	for i, p := range ps {
		out[i] = Problem{Problem: p}
		tokens := yamldoc.SplitPath(p.Path)
		if len(tokens) >= 2 {
			out[i].Record = singular(tokens[0])
			if f != nil {
				out[i].Key = keyAt(f, tokens[0], tokens[1])
			}
		}
	}
	return out
}

func singular(section string) string {
	switch section {
	case "rings":
		return "ring"
	case "competitors":
		return "competitor"
	case "events":
		return "event"
	case "entries":
		return "entry"
	}
	return ""
}

func keyAt(f *File, section, index string) string {
	var i int
	if _, err := fmt.Sscan(index, &i); err != nil || i < 0 {
		return ""
	}
	switch section {
	case "rings":
		if i < len(f.Rings) {
			return string(f.Rings[i].Key)
		}
	case "competitors":
		if i < len(f.Competitors) {
			return string(f.Competitors[i].Key)
		}
	case "events":
		if i < len(f.Events) {
			return string(f.Events[i].Key)
		}
	case "entries":
		if i < len(f.Entries) {
			return string(f.Entries[i].Key)
		}
	}
	return ""
}
