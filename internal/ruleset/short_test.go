package ruleset

import (
	"reflect"
	"strings"
	"testing"
)

// A short name (3.11) is optional and may differ by style family. ShortFor
// gives the family's own before the general one, language by language, and
// only the languages the table wrote: a screen reads the longer name in any
// other.
func TestShortNames(t *testing.T) {
	src := readFixture(t, "iwuf-like.yaml")
	plain := mustLoad(t, src).CodeTables["a-deductions"]
	if got := plain.Find("10").ShortFor("changquan"); len(got) != 0 {
		t.Fatalf("the fixture has a short name: %v", got)
	}
	for _, r := range [][2]string{
		{"        names: { en: \"Hand form\", zh: \"手型\" }\n", "        names: { en: \"Hand form\", zh: \"手型\" }\n        short: { en: \"Hand\", zh: \"手\" }\n"},
		{`nanquan: { names: { en: "Fist not clenched, fingers apart", zh: "拳不紧，指不并" } }`, `nanquan: { names: { en: "Fist not clenched, fingers apart", zh: "拳不紧，指不并" }, short: { en: "Claw" } }`},
		{fixtureSway, `{ code: 70A, value: "0.05", names: { en: "Torso sways" }, short: { en: "Sway" } }`},
	} {
		if !strings.Contains(src, r[0]) {
			t.Fatalf("fixture does not contain %q", r[0])
		}
		src = strings.Replace(src, r[0], r[1], 1)
	}
	table := mustLoad(t, src).CodeTables["a-deductions"]
	for _, c := range []struct {
		code, group string
		want        map[string]string
	}{
		{"10", "", map[string]string{"en": "Hand", "zh": "手"}},
		{"10", "changquan", map[string]string{"en": "Hand", "zh": "手"}}, // a family with no short name of its own
		{"10", "nanquan", map[string]string{"en": "Claw", "zh": "手"}},   // its own English, the general Chinese
		{"10", "taiji", map[string]string{"en": "Hand", "zh": "手"}},     // a family the code is not worded for
		{"70A", "nanquan", map[string]string{"en": "Sway"}},
		{"72", "nanquan", nil},
	} {
		if got := table.Find(Code(c.code)).ShortFor(c.group); len(got) != len(c.want) || (len(got) > 0 && !reflect.DeepEqual(got, c.want)) {
			t.Errorf("code %s for %q: short %v, want %v", c.code, c.group, got, c.want)
		}
	}
	// The general short name is not changed by reading a family's.
	if got := table.Find("10").Short; !reflect.DeepEqual(got, map[string]string{"en": "Hand", "zh": "手"}) {
		t.Errorf("the general short name became %v", got)
	}
}
