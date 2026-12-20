package catalog

import (
	"strings"
	"testing"
	"time"

	"tpz/internal/engine"
	"tpz/internal/ruleset"
)

// What a reference chart lists for an event style (3.10, 8.11;
// reference-charts-design.md sections 2 and 7), read from both shipped IWUF
// definitions: a weapon code for the styles of its weapon alone, the Duilian
// and Jiti codes for those events, every code for the group family and for an
// event with no style.
func TestIWUFCodesByEventStyle(t *testing.T) {
	for _, id := range []string{"iwuf-2024", "iwuf-2024-ab"} {
		def := shipped(t, id)
		table := def.CodeTables["a-deductions"]
		applies := func(style string) string {
			var out []string
			for i := range table.Codes {
				if def.CodeApplies(&table, &table.Codes[i], style) {
					out = append(out, string(table.Codes[i].Code))
				}
			}
			return " " + strings.Join(out, " ") + " "
		}
		for _, c := range []struct {
			style     string
			has, lack []string
		}{
			// The codes of the printed taiji sheet, less the fan's for a sword event.
			{"taijijian", []string{"01", "17", "59", "60", "61", "68", "70A", "73", "79"}, []string{"03", "10", "62", "63", "64", "66", "69", "90"}},
			{"taijishan", []string{"60", "61", "63", "66", "69", "74"}, []string{"62", "64", "68"}},
			{"taijiquan", []string{"05", "59", "72"}, []string{"60", "66", "68", "69", "73", "74", "75"}},
			// Barehand changquan has no weapon method and no weapon error.
			{"changquan", []string{"01", "10", "58", "70B", "79"}, []string{"05", "60", "62", "64", "66", "73", "74", "75", "97"}},
			{"gunshu", []string{"64", "65", "66", "73", "75"}, []string{"60", "62", "63", "67"}},
			{"qiangshu", []string{"63", "65", "66", "74"}, []string{"60", "62", "64"}},
			{"daoshu", []string{"62", "66", "73"}, []string{"60", "61", "63", "64", "65"}},
			{"jianshu", []string{"60", "61", "66", "73"}, []string{"62", "63", "64", "65", "68"}},
			{"nanquan", []string{"27", "40", "55", "72"}, []string{"62", "67", "73", "10"}},
			{"nandao", []string{"62", "73"}, []string{"67", "66"}},
			{"nangun", []string{"67", "75"}, []string{"62", "64"}},
			// Duilian and Jiti: their own codes and the other errors, a weapon's
			// among them, and no technique code.
			{"duilian", []string{"90", "93", "95", "70A", "73", "79"}, []string{"01", "23", "64", "69", "96", "97"}},
			{"jiti", []string{"90", "92", "96", "97", "72", "75"}, []string{"01", "23", "64", "69"}},
			// Every code: the group family, and an event with no style.
			{"group", []string{"01", "05", "23", "42", "64", "69", "70A", "73", "90", "97"}, nil},
			{"", []string{"01", "64", "68", "73", "97"}, nil},
		} {
			got := applies(c.style)
			for _, code := range c.has {
				if !strings.Contains(got, " "+code+" ") {
					t.Errorf("%s, style %q: %s is not among its codes:%s", id, c.style, code, got)
				}
			}
			for _, code := range c.lack {
				if strings.Contains(got, " "+code+" ") {
					t.Errorf("%s, style %q: %s is among its codes:%s", id, c.style, code, got)
				}
			}
		}
		if n := len(strings.Fields(applies("group"))); n != len(table.Codes) {
			t.Errorf("%s: the group family is shown %d of %d codes", id, n, len(table.Codes))
		}

		// Every code is under a heading, in the table's order.
		var under []string
		for _, s := range table.Sections {
			if s.Names["en"] == "" || s.Names["zh"] == "" {
				t.Errorf("%s: a section lacks an English or Chinese name: %+v", id, s.Names)
			}
			for _, code := range s.Codes {
				under = append(under, string(code))
			}
		}
		var codes []string
		for _, e := range table.Codes {
			codes = append(codes, string(e.Code))
		}
		if strings.Join(under, " ") != strings.Join(codes, " ") {
			t.Errorf("%s: the sections list\n%v\nand the table has\n%v", id, under, codes)
		}
	}
}

// Codes 90 to 95 mean one thing in a Duilian routine and another in a Jiti
// routine (Tables 10-1-4 and 10-1-5): each family reads its own wording, and
// the general wording, which the group family reads, joins the two. 96 and 97
// are Jiti's alone. Each is 0.1.
func TestIWUFDuilianAndJitiCodes(t *testing.T) {
	def := shipped(t, "iwuf-2024-ab")
	table := def.CodeTables["a-deductions"]
	for code, want := range map[ruleset.Code][2]string{
		"90": {"Attack goes wide or off target area", "Footwork/Stance, Leg Technique not meeting the requirements"},
		"91": {"Motionless state held for more than 3 seconds", "Jumping technique, Tumbling Technique not meeting the requirements"},
		"92": {"Duration without attack and defense exceeds 3 seconds", "Weapon Technique not meeting the requirements"},
		"93": {"Misses in attack or defense", "Misses in attack or defense during sparring content"},
		"94": {"Waiting for partner to attack", "Waiting for partner to attack during sparring content"},
		"95": {"Mishit on Partner/s", "Mishit on Partner/s during sparring content"},
		"96": {"", "Single technique not executed uniformly"},
		"97": {"", "Group formation not uniform"},
	} {
		e := table.Find(code)
		if e == nil {
			t.Errorf("code %s is not in the table", code)
			continue
		}
		value, _, duilian := e.For("duilian")
		_, _, jiti := e.For("jiti")
		_, _, group := e.For("group")
		general := want[1]
		if want[0] != "" {
			general = want[0] + "; " + want[1]
			if duilian["en"] != want[0] || duilian["zh"] == "" {
				t.Errorf("code %s for Duilian: %q", code, duilian["en"])
			}
		} else if _, ok := e.ByStyle["duilian"]; ok {
			t.Errorf("code %s has a Duilian wording", code)
		}
		if jiti["en"] != want[1] || jiti["zh"] == "" || group["en"] != general || value.String() != "0.1" || e.LimitFor("jiti") != nil {
			t.Errorf("code %s: Jiti %q, group %q, value %s", code, jiti["en"], group["en"], value)
		}
	}
}

// Durations and time deductions (Articles 11 and 26 §1.1): a Duilian routine
// is 50 s to 1 min at 0.1 for each 2 s started, a Jiti routine 3 to 4 min at
// 0.1 for each 5 s started. The group family has neither, whatever the length
// of its routine, and the three families there were are as they were.
func TestIWUFTimeOfDuilianJitiAndGroup(t *testing.T) {
	for _, id := range []string{"iwuf-2024", "iwuf-2024-ab"} {
		def := shipped(t, id)
		for _, c := range []struct {
			style     string
			d         time.Duration
			deduction string
		}{
			{"duilian", 55 * time.Second, ""},
			{"duilian", 62 * time.Second, "0.1"},
			{"duilian", 47 * time.Second, "0.2"},
			{"jiti", 3*time.Minute + 30*time.Second, ""},
			{"jiti", 2*time.Minute + 54*time.Second, "0.2"},
			{"jiti", 4*time.Minute + 5*time.Second, "0.1"},
			{"changquan", 78 * time.Second, "0.1"},
			{"taijiquan", 3*time.Minute + 21*time.Second, "0.2"},
		} {
			a := engine.AssessTime(def, c.style, c.d)
			if a == nil {
				t.Errorf("%s, %s at %s: no time limit", id, c.style, c.d)
				continue
			}
			got := ""
			if a.Deduction != nil {
				got = a.Deduction.String()
			}
			if got != c.deduction {
				t.Errorf("%s, %s at %s: deduction %q, want %q (%+v)", id, c.style, c.d, got, c.deduction, a)
			}
		}
		for _, d := range []time.Duration{10 * time.Second, 4*time.Minute + 30*time.Second, time.Hour} {
			if a := engine.AssessTime(def, "group", d); a != nil {
				t.Errorf("%s: a group routine of %s has a time assessment: %+v", id, d, a)
			}
		}
	}
}
