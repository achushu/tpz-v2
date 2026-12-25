package ruleset

import (
	"errors"
	"strings"
	"testing"
)

// loadChanged loads the IWUF-like fixture with one text replaced by another.
func loadChanged(t *testing.T, old, new string) (*Definition, error) {
	t.Helper()
	src := readFixture(t, "iwuf-like.yaml")
	if !strings.Contains(src, old) {
		t.Fatalf("fixture does not contain %q", old)
	}
	return Load([]byte(strings.Replace(src, old, new, 1)))
}

const (
	fixtureFall      = `{ code: 72, value: "0.3", names: { en: "Fall" } }`
	fixtureHandForm  = `changquan: { names: { en: "Fist not clenched, palm not flat", zh: "拳不紧，掌不平" } }`
	fixtureTechnique = `{ code: 312B, value: "0.3", grade: B, names: { en: "Jumping front straight kick", zh: "腾空正踢腿" } }`
	fixtureCappedSum = "        mismatch-voids-technique: true\n"
)

// A deduction code may carry a limit, on the code or for a style group, and
// the group's own comes first. Both new fields are optional: the fixture has
// neither and loads as it always did.
func TestLimitAndEachCombinationOnceAreOptional(t *testing.T) {
	def := mustLoad(t, readFixture(t, "iwuf-like.yaml"))
	table := def.CodeTables["a-deductions"]
	if e := table.Find("10"); e.LimitFor("changquan") != nil || e.LimitFor("") != nil {
		t.Errorf("a code without a limit has one: %+v", e)
	}
	if a := def.Panel("C").Aggregation[1]; a.Kind != AggCappedSum || a.EachCombinationOnce != nil {
		t.Errorf("capped-sum step %+v", a)
	}

	def, err := loadChanged(t, fixtureFall, `{ code: 72, value: "0.3", limit: "0.6", names: { en: "Fall" } }`)
	if err != nil {
		t.Fatal(err)
	}
	table = def.CodeTables["a-deductions"]
	if l := table.Find("72").LimitFor("changquan"); l == nil || l.String() != "0.6" {
		t.Errorf("limit on the code: %v", l)
	}
	def, err = loadChanged(t, fixtureHandForm, `changquan: { limit: "0.3", names: { en: "Fist not clenched, palm not flat", zh: "拳不紧，掌不平" } }`)
	if err != nil {
		t.Fatal(err)
	}
	table = def.CodeTables["a-deductions"]
	if e := table.Find("10"); e.LimitFor("changquan") == nil || e.LimitFor("changquan").String() != "0.3" || e.LimitFor("nanquan") != nil || e.LimitFor("") != nil {
		t.Errorf("limit for a style group: %+v", e.ByStyle)
	}

	def, err = loadChanged(t, fixtureCappedSum, fixtureCappedSum+"        each-combination-once: true\n")
	if err != nil {
		t.Fatal(err)
	}
	if a := def.Panel("C").Aggregation[1]; a.EachCombinationOnce == nil || !*a.EachCombinationOnce {
		t.Errorf("each-combination-once: %+v", a)
	}
}

// What the validator refuses of them, each with its place in the document.
func TestLimitAndEachCombinationOnceRejections(t *testing.T) {
	for _, c := range []struct{ name, old, new, path, message string }{
		{"a limit of zero", fixtureFall, `{ code: 72, value: "0.3", limit: "0", names: { en: "Fall" } }`,
			"code-tables.a-deductions.codes[2].limit", "limit must be greater than zero"},
		{"a limit off the adjustment increment", fixtureFall, `{ code: 72, value: "0.3", limit: "0.32", names: { en: "Fall" } }`,
			"code-tables.a-deductions.codes[2].limit", "limit 0.32 is not a step of the adjustment increment 0.05"},
		{"a limit for a style group off the increment", fixtureHandForm, `changquan: { limit: "0.01", names: { en: "Fist not clenched, palm not flat", zh: "拳不紧，掌不平" } }`,
			"code-tables.a-deductions.codes[0].by-style.changquan.limit", "is not a step of the adjustment increment"},
		{"a limit on a difficulty code", fixtureTechnique, `{ code: 312B, value: "0.3", limit: "0.3", grade: B, names: { en: "Jumping front straight kick", zh: "腾空正踢腿" } }`,
			"code-tables.difficulty.codes[1].limit", "limit applies to the codes of a deduction table"},
		{"each-combination-once on another step", "      - kind: element-agreement\n", "      - kind: element-agreement\n        each-combination-once: true\n",
			"panels[2].aggregation[0].each-combination-once", "each-combination-once is not a parameter of element-agreement"},
		{"untouched, which said how an unmarked element counts and is no longer a parameter (D6)", "      - kind: element-agreement\n", "      - kind: element-agreement\n        untouched: confirmed\n",
			"panels[2].aggregation[0]", "'untouched' not allowed"},
		{"each-combination-once that is not a boolean", fixtureCappedSum, fixtureCappedSum + "        each-combination-once: sometimes\n",
			"panels[2].aggregation[1].each-combination-once", "boolean"},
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
