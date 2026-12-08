package ruleset

import (
	"bytes"
	_ "embed"
	"os"
	"sort"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"tpz/internal/yamldoc"
)

//go:embed schema/ruleset.schema.json
var schemaJSON []byte

// SchemaJSON returns the published JSON Schema for the definition format.
func SchemaJSON() []byte { return bytes.Clone(schemaJSON) }

var (
	schemaOnce sync.Once
	schema     *jsonschema.Schema
	schemaErr  error
)

func compiledSchema() (*jsonschema.Schema, error) {
	schemaOnce.Do(func() {
		schema, schemaErr = yamldoc.CompileSchema("ruleset.schema.json", schemaJSON)
	})
	return schema, schemaErr
}

// Problem is one thing wrong with a definition, with where it is
// (yamldoc.Problem).
type Problem = yamldoc.Problem

// Problems is a list of problems; it is the error Load returns.
type Problems = yamldoc.Problems

// LoadFile loads and validates the definition in a YAML file.
func LoadFile(path string) (*Definition, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, Problems{{Message: err.Error()}}
	}
	return Load(src)
}

// Load parses, schema-checks and validates a YAML definition. On failure the
// error is a Problems listing every problem found with its location.
func Load(src []byte) (*Definition, error) {
	sch, err := compiledSchema()
	if err != nil {
		return nil, Problems{{Message: "internal: ruleset schema does not compile: " + err.Error()}}
	}
	doc, ps := yamldoc.Parse(src, sch)
	if len(ps) > 0 {
		return nil, ps
	}
	var def Definition
	if err := doc.Decode(&def); err != nil {
		return nil, Problems{{Message: "definition does not decode: " + err.Error()}}
	}
	if ps := Validate(&def); len(ps) > 0 {
		doc.Locate(ps)
		return nil, ps
	}
	return &def, nil
}

func splitPath(path string) []string { return yamldoc.SplitPath(path) }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
