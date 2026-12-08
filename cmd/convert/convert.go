// Package convert holds the maintained converters (design §8.5, task 37):
// separate programs that turn a host's file into a competition file, which
// then follows the one import path (2.2). They are worked examples for
// writing a converter (docs/converters.md): nothing here needs the server,
// only the published file format and the check command.
//
// Two formats, the ones Ten Point Zero has met:
//
//   - PWC registration CSV (cmd/tpz-convert-pwc): one file per ring, in
//     running order, with First Name, Last Name, Gender, Experience and
//     Event columns; consecutive rows with the same experience, event and
//     gender form an event.
//   - UWG ring text (cmd/tpz-convert-uwg): one file per ring; the first
//     line names the ring, an unindented line names an event, indented
//     lines name competitors in running order, and a line starting with
//     "*" below a competitor carries the nandu (declared difficulty)
//     sequence: sections separated by ";", combinations by ",".
package convert

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"

	"tpz/internal/compfile"
	"tpz/internal/domain"
)

// Rulesets the converters name (3.2).
var (
	USWU   = domain.RulesetRef{ID: "uswu-ten-point", Version: 1}
	IWUF   = domain.RulesetRef{ID: "iwuf-2024", Version: 1}
	IWUFAB = domain.RulesetRef{ID: "iwuf-2024-ab", Version: 1}
)

// Experience levels as the hosts write them, in display order.
var experience = map[string]string{
	"firsttimer": "First Timer", "first timer": "First Timer", "ft": "First Timer",
	"beg": "Beginner", "beginner": "Beginner",
	"int": "Intermediate", "intermediate": "Intermediate",
	"adv": "Advanced", "advanced": "Advanced",
}

var gender = map[string]string{"m": "Male", "male": "Male", "f": "Female", "female": "Female"}

// Styles the shipped rulesets know, from the words hosts use (design §4.1).
var styles = []struct {
	words []string
	style string
}{
	{[]string{"changquan", "long fist", "longfist", "cq"}, "changquan"},
	{[]string{"nanquan", "southern fist", "nq"}, "nanquan"},
	{[]string{"taijiquan", "taiji", "tai chi", "tj"}, "taijiquan"},
	{[]string{"daoshu", "broadsword", "ds"}, "daoshu"},
	{[]string{"jianshu", "straightsword", "straight sword", "js"}, "jianshu"},
	{[]string{"gunshu", "staff", "gs"}, "gunshu"},
	{[]string{"qiangshu", "spear", "qs"}, "qiangshu"},
	{[]string{"nandao", "southern broadsword", "nd"}, "nandao"},
	{[]string{"nangun", "southern staff", "ng"}, "nangun"},
	{[]string{"taijijian", "taiji sword", "tjj"}, "taijijian"},
}

// StyleOf guesses the ruleset style from an event name; "" when none fits.
func StyleOf(name string) string {
	lower := strings.ToLower(name)
	// Longer words first so "southern broadsword" beats "broadsword".
	best, bestLen := "", 0
	for _, s := range styles {
		for _, w := range s.words {
			if len(w) > bestLen && containsWord(lower, w) {
				best, bestLen = s.style, len(w)
			}
		}
	}
	return best
}

func containsWord(text, word string) bool {
	re := regexp.MustCompile(`(^|[^a-z])` + regexp.QuoteMeta(word) + `($|[^a-z])`)
	return re.MatchString(text)
}

// Normalize is the record-key rule for names (design §8.3): lower case,
// single spaces, letters and digits only.
func Normalize(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r > 127:
			b.WriteRune(r)
			space = false
		default:
			if !space && b.Len() > 0 {
				b.WriteByte('-')
				space = true
			}
		}
	}
	return strings.TrimRight(b.String(), "-")
}

// Key derives a record key from parts.
func Key(parts ...string) string {
	var out []string
	for _, p := range parts {
		if n := Normalize(p); n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, "/")
}

// Builder accumulates a competition file: competitors and events are
// created once per key, entries appended in running order.
type Builder struct {
	File        compfile.File
	competitors map[string]bool
	events      map[string]bool
	entries     map[string]bool
	Problems    []string
}

func NewBuilder(source string) *Builder {
	return &Builder{
		File:        compfile.File{Format: compfile.Format, Version: compfile.Version, Source: source, Labels: map[string][]string{}},
		competitors: map[string]bool{}, events: map[string]bool{}, entries: map[string]bool{},
	}
}

func (b *Builder) Ring(key, name string) {
	for _, r := range b.File.Rings {
		if string(r.Key) == key {
			return
		}
	}
	b.File.Rings = append(b.File.Rings, compfile.Ring{Key: compfile.Text(key), Name: name})
}

func (b *Builder) label(category, value string) {
	if value == "" {
		return
	}
	for _, v := range b.File.Labels[category] {
		if v == value {
			return
		}
	}
	b.File.Labels[category] = append(b.File.Labels[category], value)
}

// Competitor adds a competitor once; the key is the normalised name plus
// team (design §8.3), since these hosts give no registration number.
func (b *Builder) Competitor(name, team, gender, experience string) string {
	key := Key(name, team)
	if !b.competitors[key] {
		b.competitors[key] = true
		b.File.Competitors = append(b.File.Competitors, compfile.Competitor{Key: compfile.Text(key), Name: strings.TrimSpace(name), Team: team, Gender: gender, Experience: experience})
		b.label(domain.CategoryGender, gender)
		b.label(domain.CategoryExperience, experience)
	}
	return key
}

// Event adds an event once, keyed by ring and name.
func (b *Builder) Event(ringKey, name string, ref domain.RulesetRef, style string, labels map[string]string) string {
	key := Key(ringKey, name)
	if !b.events[key] {
		b.events[key] = true
		clean := map[string]string{}
		for k, v := range labels {
			if v != "" {
				clean[k] = v
				b.label(k, v)
			}
		}
		b.File.Events = append(b.File.Events, compfile.Event{Key: compfile.Text(key), Name: strings.TrimSpace(name), Ring: compfile.Text(ringKey), Ruleset: ref, Style: style, Labels: clean})
	}
	return key
}

// Entry appends an entry in running order; a competitor entered twice in
// an event is reported and kept once.
func (b *Builder) Entry(eventKey, competitorKey string, declared []string, where string) {
	key := eventKey + "/" + competitorKey
	if b.entries[key] {
		b.Problems = append(b.Problems, fmt.Sprintf("%s: %s is already entered in this event; kept once", where, competitorKey))
		return
	}
	b.entries[key] = true
	e := compfile.Entry{Key: compfile.Text(key), Event: compfile.Text(eventKey), Competitor: compfile.Text(competitorKey)}
	if declared != nil {
		e.Declared = &compfile.Declared{}
		for _, s := range declared {
			e.Declared.Sections = append(e.Declared.Sections, compfile.Text(s))
		}
	}
	b.File.Entries = append(b.File.Entries, e)
}

// Write renders the file as YAML.
func (b *Builder) Write(w io.Writer) error {
	out, err := compfile.Write(&b.File)
	if err != nil {
		return err
	}
	_, err = w.Write(out)
	return err
}

// ---- PWC registration CSV ----

// PWC reads one PWC registration CSV: one ring, events in row order.
// Columns are found by header: First Name, Last Name, Gender, Experience,
// Event, and School or Team when present. Rows whose names start with "XX"
// are placeholders and skipped, as are rows without an event. Events whose
// name contains "Nandu" use IWUF with difficulty, "Comp" IWUF without; the
// rest the USWU ten-point ruleset.
func PWC(b *Builder, ringKey, ringName string, r io.Reader, where string) error {
	records, err := csv.NewReader(r).ReadAll()
	if err != nil {
		return fmt.Errorf("%s: %v", where, err)
	}
	if len(records) == 0 {
		return fmt.Errorf("%s: empty file", where)
	}
	col := map[string]int{}
	for i, h := range records[0] {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	need := []string{"first name", "last name", "event"}
	for _, n := range need {
		if _, ok := col[n]; !ok {
			return fmt.Errorf("%s: no %q column (have %s)", where, n, strings.Join(records[0], ", "))
		}
	}
	get := func(row []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}
	b.Ring(ringKey, ringName)
	for n, row := range records[1:] {
		line := n + 2
		first, last, event := get(row, "first name"), get(row, "last name"), get(row, "event")
		if event == "" || (first == "" && last == "") || strings.HasPrefix(first, "XX") || strings.HasPrefix(last, "XX") {
			continue
		}
		g := gender[strings.ToLower(get(row, "gender"))]
		exp := experience[strings.ToLower(get(row, "experience"))]
		if exp == "" && get(row, "experience") != "" {
			b.Problems = append(b.Problems, fmt.Sprintf("%s:%d: unknown experience %q", where, line, get(row, "experience")))
		}
		team := get(row, "school")
		if team == "" {
			team = get(row, "team")
		}
		name := strings.TrimSpace(first + " " + last)
		ref := USWU
		lower := strings.ToLower(event)
		if strings.Contains(lower, "nandu") {
			ref = IWUF
		} else if strings.Contains(lower, " comp") || strings.HasPrefix(lower, "comp") {
			ref = IWUFAB
		}
		eventName := strings.TrimSpace(strings.Join([]string{exp, event, g}, " "))
		ck := b.Competitor(name, team, g, exp)
		ek := b.Event(ringKey, eventName, ref, StyleOf(event), map[string]string{domain.CategoryGender: g, domain.CategoryExperience: exp})
		b.Entry(ek, ck, nil, fmt.Sprintf("%s:%d", where, line))
	}
	return nil
}

// ---- UWG ring text ----

var (
	annotation = regexp.MustCompile(`\([A-Za-z]\)`)
	// v1 wrote a connection's grade after its single-digit code ("+1A");
	// the ruleset's tables carry the grade, so the notation is "+1".
	gradedConnection = regexp.MustCompile(`^([0-9])[A-Da-d]$`)
)

// NanduSections turns v1's nandu line into the ruleset's notation (2.10):
// sections split by ";", combinations by ",", joined by spaces, with the
// "(A)" grade annotations dropped, since values and grades come from the
// ruleset's tables.
func NanduSections(line string) []string {
	parts := strings.Split(line, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		var combos []string
		for _, c := range strings.Split(p, ",") {
			c = annotation.ReplaceAllString(strings.TrimSpace(c), "")
			if c == "" {
				continue
			}
			tokens := strings.Split(c, "+")
			for i, t := range tokens {
				tokens[i] = gradedConnection.ReplaceAllString(strings.TrimSpace(t), "$1")
			}
			combos = append(combos, strings.Join(tokens, "+"))
		}
		out = append(out, strings.Join(combos, " "))
	}
	return out
}

// UWG reads one UWG ring text file. The event name's tokens give the
// experience (Beg, Int, Adv), the style (CQ, NQ, ...), whether it is a nandu
// or compulsory event, and the gender (last token); everything before the
// experience is the age group.
func UWG(b *Builder, ringKey string, r io.Reader, where string) error {
	sc := bufio.NewScanner(r)
	line := 0
	var eventKey, lastCompetitor string
	var eventGender, eventExp string
	for sc.Scan() {
		line++
		raw := sc.Text()
		text := strings.TrimSpace(raw)
		if text == "" {
			continue
		}
		at := fmt.Sprintf("%s:%d", where, line)
		if line == 1 && !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") && !isEventName(text) {
			b.Ring(ringKey, text)
			continue
		}
		b.Ring(ringKey, ringKey)
		switch {
		case strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t"):
			if strings.HasPrefix(text, "*") {
				// The nandu sequence of the competitor above.
				if lastCompetitor == "" || eventKey == "" {
					b.Problems = append(b.Problems, at+": nandu line without a competitor above it")
					continue
				}
				sections := NanduSections(strings.TrimSpace(text[1:]))
				for i := range b.File.Entries {
					e := &b.File.Entries[i]
					if string(e.Event) == eventKey && string(e.Competitor) == lastCompetitor {
						e.Declared = &compfile.Declared{}
						for _, s := range sections {
							e.Declared.Sections = append(e.Declared.Sections, compfile.Text(s))
						}
					}
				}
				continue
			}
			if eventKey == "" {
				b.Problems = append(b.Problems, at+": competitor before any event")
				continue
			}
			lastCompetitor = b.Competitor(text, "", eventGender, eventExp)
			b.Entry(eventKey, lastCompetitor, nil, at)
		default:
			ref, style, exp, g, labels := parseUWGEvent(text)
			eventGender, eventExp = g, exp
			eventKey = b.Event(ringKey, text, ref, style, labels)
			lastCompetitor = ""
		}
	}
	return sc.Err()
}

func isEventName(text string) bool {
	_, _, exp, _, _ := parseUWGEvent(text)
	return exp != ""
}

// parseUWGEvent reads "Group A Adv CQ Nandu M": age group words, the
// experience, the style words, Nandu/Comp, and the gender.
func parseUWGEvent(name string) (ref domain.RulesetRef, style, exp, g string, labels map[string]string) {
	tokens := strings.Fields(name)
	ref = USWU
	expIdx := -1
	for i, t := range tokens {
		if e, ok := experience[strings.ToLower(t)]; ok {
			exp, expIdx = e, i
			break
		}
	}
	end := len(tokens)
	if end > 0 {
		if gg, ok := gender[strings.ToLower(tokens[end-1])]; ok {
			g = gg
			end--
		}
	}
	var styleWords []string
	for i := expIdx + 1; i < end; i++ {
		switch strings.ToLower(tokens[i]) {
		case "nandu":
			ref = IWUF
		case "comp":
			ref = IWUFAB
		default:
			styleWords = append(styleWords, tokens[i])
		}
	}
	style = StyleOf(strings.Join(styleWords, " "))
	labels = map[string]string{domain.CategoryGender: g, domain.CategoryExperience: exp}
	if expIdx > 0 {
		labels[domain.CategoryAgeGroup] = strings.Join(tokens[:expIdx], " ")
	}
	return ref, style, exp, g, labels
}

// RingKeyFromFile derives a ring key from a file name: "open-2026-ring1.csv"
// gives "open-2026-ring1".
func RingKeyFromFile(path string) string {
	base := filepath.Base(path)
	return Normalize(strings.TrimSuffix(base, filepath.Ext(base)))
}
