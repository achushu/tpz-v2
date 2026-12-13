// Package compfile reads, validates and writes competition files (design
// §8.2–8.4, Requirement 2): the one format the server imports setup data
// from. Converters produce it; the import pipeline (task 11) consumes it; the
// validate step is available on its own for people writing converters (2.14).
package compfile

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"

	"go.yaml.in/yaml/v3"

	"tpz/internal/domain"
)

// Format is the value of the file's format field.
const Format = "tpz-competition"

// Version is the file format version this program writes. Earlier versions
// are upgraded in memory on read; a later one is refused (2.13).
const Version = 1

//go:embed schema/competition.schema.json
var schemaJSON []byte

// SchemaJSON returns the published JSON Schema for the current version.
func SchemaJSON() []byte { return bytes.Clone(schemaJSON) }

// Text is a field that may be written as a string or a number in YAML and is
// kept as text: record keys, bibs, declared sections.
type Text string

// UnmarshalJSON accepts a string or a number.
func (t *Text) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*t = Text(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("expected text, got %s", b)
	}
	*t = Text(n.String())
	return nil
}

// MarshalYAML writes the text quoted when it would otherwise read back as a
// number or another scalar type.
func (t Text) MarshalYAML() (any, error) {
	s := string(t)
	if _, err := strconv.ParseFloat(s, 64); err == nil || s == "" || s == "true" || s == "false" || s == "null" {
		return &yaml.Node{Kind: yaml.ScalarNode, Style: yaml.DoubleQuotedStyle, Value: s}, nil
	}
	return s, nil
}

// File is a competition file's contents.
type File struct {
	Format      string              `json:"format" yaml:"format"`
	Version     int                 `json:"version" yaml:"version"`
	Source      string              `json:"source,omitempty" yaml:"source,omitempty"`
	Competition *Competition        `json:"competition,omitempty" yaml:"competition,omitempty"`
	Labels      map[string][]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Rings       []Ring              `json:"rings,omitempty" yaml:"rings,omitempty"`
	Competitors []Competitor        `json:"competitors,omitempty" yaml:"competitors,omitempty"`
	Events      []Event             `json:"events,omitempty" yaml:"events,omitempty"`
	Entries     []Entry             `json:"entries,omitempty" yaml:"entries,omitempty"`
}

// Competition names the competition the file describes (optional).
type Competition struct {
	Name  string `json:"name,omitempty" yaml:"name,omitempty"`
	Theme string `json:"theme,omitempty" yaml:"theme,omitempty"`
}

// Ring is a ring record.
type Ring struct {
	Key  Text   `json:"key" yaml:"key"`
	Name string `json:"name" yaml:"name"`
}

// Competitor is a competitor record (2.9).
type Competitor struct {
	Key           Text   `json:"key" yaml:"key"`
	Name          string `json:"name" yaml:"name"`
	Bib           Text   `json:"bib,omitempty" yaml:"bib,omitempty"`
	Team          string `json:"team,omitempty" yaml:"team,omitempty"`
	Gender        string `json:"gender,omitempty" yaml:"gender,omitempty"`
	AgeGroup      string `json:"age-group,omitempty" yaml:"age-group,omitempty"`
	Experience    string `json:"experience,omitempty" yaml:"experience,omitempty"`
	Contact       string `json:"contact,omitempty" yaml:"contact,omitempty"`
	PublicBibOnly bool   `json:"public-bib-only,omitempty" yaml:"public-bib-only,omitempty"`
}

// Labels returns the competitor's category values keyed by category.
func (c Competitor) Labels() map[string]string {
	return map[string]string{domain.CategoryGender: c.Gender, domain.CategoryAgeGroup: c.AgeGroup, domain.CategoryExperience: c.Experience}
}

// Event is an event record.
type Event struct {
	Key     Text              `json:"key" yaml:"key"`
	Name    string            `json:"name" yaml:"name"`
	Ring    Text              `json:"ring" yaml:"ring"`
	Ruleset domain.RulesetRef `json:"ruleset" yaml:"ruleset"`
	Style   string            `json:"style,omitempty" yaml:"style,omitempty"`
	Labels  map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	// Pairing is the per-event switch (23.14); nil means the ruleset's default.
	Pairing *bool `json:"pairing,omitempty" yaml:"pairing,omitempty"`
}

// Entry is an entry record. Entries appear in running order within their
// event; the file carries order by position.
type Entry struct {
	Key        Text      `json:"key" yaml:"key"`
	Event      Text      `json:"event" yaml:"event"`
	Competitor Text      `json:"competitor" yaml:"competitor"`
	Declared   *Declared `json:"declared,omitempty" yaml:"declared,omitempty"`
}

// Declared is declared content in the ruleset's notation (2.10).
type Declared struct {
	Sections []Text `json:"sections" yaml:"sections"`
}

// Strings returns the sections as plain text.
func (d *Declared) Strings() []string {
	if d == nil {
		return nil
	}
	out := make([]string, len(d.Sections))
	for i, s := range d.Sections {
		out[i] = string(s)
	}
	return out
}

// Write renders a file in the current version (2.13). Format and Version are
// set on the way out.
func Write(f *File) ([]byte, error) {
	out := *f
	out.Format = Format
	out.Version = Version
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&out); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
