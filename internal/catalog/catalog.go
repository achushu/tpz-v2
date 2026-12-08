// Package catalog loads ruleset definitions fully — format, rules and worked
// examples — and carries the definitions shipped with the program (3.2, 3.4).
package catalog

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"

	"tpz/internal/ruleset"
)

//go:embed definitions/*.yaml
var shippedFS embed.FS

// Load parses and validates a definition and then runs its worked examples,
// refusing a definition whose examples do not produce their expected results
// (3.4). The error is a ruleset.Problems.
func Load(src []byte) (*ruleset.Definition, error) {
	def, err := ruleset.Load(src)
	if err != nil {
		return nil, err
	}
	if ps := RunExamples(def); len(ps) > 0 {
		return nil, ps
	}
	return def, nil
}

// LoadFile is Load on a file.
func LoadFile(name string) (*ruleset.Definition, error) {
	src, err := os.ReadFile(name)
	if err != nil {
		return nil, ruleset.Problems{{Message: err.Error()}}
	}
	return Load(src)
}

// ShippedSources returns the shipped definitions' YAML by file name.
func ShippedSources() map[string][]byte {
	out := map[string][]byte{}
	entries, _ := fs.ReadDir(shippedFS, "definitions")
	for _, e := range entries {
		b, err := shippedFS.ReadFile(path.Join("definitions", e.Name()))
		if err == nil {
			out[e.Name()] = b
		}
	}
	return out
}

// Shipped loads every shipped definition, in file-name order. A shipped
// definition that fails to load is a build error, reported as such.
func Shipped() ([]*ruleset.Definition, error) {
	sources := ShippedSources()
	names := make([]string, 0, len(sources))
	for n := range sources {
		names = append(names, n)
	}
	sort.Strings(names)
	var defs []*ruleset.Definition
	var errs []string
	for _, n := range names {
		def, err := Load(sources[n])
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s:\n%v", n, err))
			continue
		}
		defs = append(defs, def)
	}
	if len(errs) > 0 {
		return defs, fmt.Errorf("shipped definitions do not load:\n%s", strings.Join(errs, "\n"))
	}
	return defs, nil
}
