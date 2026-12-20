package ruleset

import (
	"errors"
	"strings"
	"testing"
)

const (
	fixtureTable = "  a-deductions:\n    kind: deduction\n"
	fixtureSway  = `{ code: 70A, value: "0.05", names: { en: "Torso sways" } }`
)

// The three fields a reference chart reads (3.10) are optional: the fixture
// has none and loads as it always did, and then the style family alone says
// which codes apply.
func TestReferenceFieldsAreOptional(t *testing.T) {
	def := mustLoad(t, readFixture(t, "iwuf-like.yaml"))
	table := def.CodeTables["a-deductions"]
	if len(table.Sections) != 0 || len(table.AllCodes) != 0 || len(table.Find("10").Styles) != 0 {
		t.Fatalf("the fixture has reference fields: %+v", table)
	}
	for _, c := range []struct {
		code, style string
		want        bool
	}{
		{"10", "changquan", true}, {"10", "gunshu", true}, {"10", "nandao", true},
		{"10", "taijiquan", false}, // by-style names changquan and nanquan only
		{"72", "taijiquan", true},  // no by-style: every family
		{"10", "", true},           // an event with no style takes every code
	} {
		if got := def.CodeApplies(&table, table.Find(Code(c.code)), c.style); got != c.want {
			t.Errorf("code %s for style %q: applies %v, want %v", c.code, c.style, got, c.want)
		}
	}
}

// A code narrowed to event styles applies to those alone; a family the table
// names in all-codes takes every code whatever the codes say; the sections
// are read in order.
func TestReferenceFields(t *testing.T) {
	src := readFixture(t, "iwuf-like.yaml")
	for _, r := range [][2]string{
		{fixtureTable, fixtureTable + "    all-codes: [taiji]\n    sections:\n      - { names: { en: \"Hand forms\", zh: \"手型\" }, codes: [10] }\n      - { names: { en: \"Other errors\" }, codes: [70A, 72] }\n"},
		{fixtureSway, `{ code: 70A, value: "0.05", styles: [gunshu, nangun], names: { en: "Torso sways" } }`},
		{"        names: { en: \"Hand form\", zh: \"手型\" }\n", "        names: { en: \"Hand form\", zh: \"手型\" }\n        styles: [daoshu, nandao]\n"},
	} {
		if !strings.Contains(src, r[0]) {
			t.Fatalf("fixture does not contain %q", r[0])
		}
		src = strings.Replace(src, r[0], r[1], 1)
	}
	def := mustLoad(t, src)
	table := def.CodeTables["a-deductions"]
	if len(table.Sections) != 2 || table.Sections[0].Names["zh"] != "手型" || len(table.Sections[1].Codes) != 2 || table.Sections[1].Codes[0] != "70A" {
		t.Errorf("sections: %+v", table.Sections)
	}
	for _, c := range []struct {
		code, style string
		want        bool
	}{
		{"70A", "gunshu", true}, {"70A", "nangun", true}, {"70A", "changquan", false}, {"70A", "daoshu", false},
		{"10", "daoshu", true}, {"10", "nandao", true}, {"10", "changquan", false}, {"10", "nanquan", false},
		{"72", "qiangshu", true},
		// taiji is in all-codes: it takes 10, which its family is not worded
		// for, and 70A, which is narrowed to two other styles.
		{"10", "taijiquan", true}, {"70A", "taijijian", true},
		{"10", "", true}, {"70A", "", true},
	} {
		if got := def.CodeApplies(&table, table.Find(Code(c.code)), c.style); got != c.want {
			t.Errorf("code %s for style %q: applies %v, want %v", c.code, c.style, got, c.want)
		}
	}
}

// What the validator refuses of them, each with its place in the document.
func TestReferenceFieldRejections(t *testing.T) {
	handForm := "        names: { en: \"Hand form\", zh: \"手型\" }\n"
	for _, c := range []struct{ name, old, new, path, message string }{
		{"a style in no style group", fixtureSway, `{ code: 70A, value: "0.05", styles: [gunshu, shuangdao], names: { en: "Torso sways" } }`,
			"code-tables.a-deductions.codes[1].styles[1]", `style "shuangdao" is in no style group`},
		{"a style of a family the code is not worded for", handForm, handForm + "        styles: [daoshu, taijijian]\n",
			"code-tables.a-deductions.codes[0].styles[1]", `style "taijijian" is of style group "taiji", which the code's by-style does not name`},
		{"a style listed twice", fixtureSway, `{ code: 70A, value: "0.05", styles: [gunshu, gunshu], names: { en: "Torso sways" } }`,
			"code-tables.a-deductions.codes[1].styles[1]", `style "gunshu" is already listed at styles[0]`},
		{"a section naming a code the table has not", fixtureTable, fixtureTable + "    sections:\n      - { names: { en: \"Other errors\" }, codes: [72, 73] }\n",
			"code-tables.a-deductions.sections[0].codes[1]", `code "73" is not in the table`},
		{"a code in two sections", fixtureTable, fixtureTable + "    sections:\n      - { names: { en: \"One\" }, codes: [10, 72] }\n      - { names: { en: \"Two\" }, codes: [72] }\n",
			"code-tables.a-deductions.sections[1].codes[0]", `code "72" is already under sections[0]`},
		{"a section without a name", fixtureTable, fixtureTable + "    sections:\n      - { codes: [72] }\n",
			"code-tables.a-deductions.sections[0]", "names"},
		{"a family in all-codes that is no style group", fixtureTable, fixtureTable + "    all-codes: [taiji, group]\n",
			"code-tables.a-deductions.all-codes[1]", `unknown style group "group"`},
		{"a family in all-codes twice", fixtureTable, fixtureTable + "    all-codes: [taiji, taiji]\n",
			"code-tables.a-deductions.all-codes[1]", `style group "taiji" is already listed at all-codes[0]`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadChanged(t, c.old, c.new)
			var ps Problems
			if !errors.As(err, &ps) {
				t.Fatalf("accepted, or not Problems: %v", err)
			}
			for _, p := range ps {
				if p.Path == c.path && strings.Contains(p.Message, c.message) && p.Line > 0 {
					return
				}
			}
			t.Errorf("no problem at %q containing %q; got:\n%v", c.path, c.message, err)
		})
	}
}
