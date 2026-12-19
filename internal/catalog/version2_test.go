package catalog

import (
	"strings"
	"testing"

	"tpz/internal/ruleset"
)

// Version 2 of the IWUF definitions: the corrections of the rules audit of
// 19 December 2026 against the 2024 rules, as data. One version of each id is
// shipped.
func TestIWUFVersion2(t *testing.T) {
	defs, err := Shipped()
	if err != nil {
		t.Fatal(err)
	}
	versions := map[string][]int{}
	for _, d := range defs {
		versions[d.ID] = append(versions[d.ID], d.Version)
	}
	for _, id := range []string{"iwuf-2024", "iwuf-2024-ab"} {
		if v := versions[id]; len(v) != 1 || v[0] != 2 {
			t.Errorf("%s is shipped in versions %v, want 2 alone", id, v)
		}
	}

	iwuf, ab := shipped(t, "iwuf-2024"), shipped(t, "iwuf-2024-ab")
	for _, def := range []struct{ name, id string }{{"with difficulty", "iwuf-2024"}, {"without difficulty", "iwuf-2024-ab"}} {
		d := shipped(t, def.id)
		// Article 24 §2: B is cut off at three places. Articles 25 and 27: the
		// final score is the sum, which has three places and is not rounded.
		if r := d.Panel("B").Aggregation[0].Rounding; r == nil || r.Places != 3 || r.Mode != "down" {
			t.Errorf("%s: B rounding %+v", def.name, r)
		}
		if r := d.Result.Rounding; r.Places != 3 || r.Mode != "down" {
			t.Errorf("%s: result rounding %+v", def.name, r)
		}
		// Articles 26 and 27: a choreography code comes off the final score, an
		// A-panel code the head judge applies off the A score (11.3).
		if a := d.Panel("A"); len(a.HeadJudgeCodes) != 0 || d.DeductionPanel("80") != "" || d.DeductionPanel("86") != "" || d.DeductionPanel("72") != "A" {
			t.Errorf("%s: panel A claims %v; 80 on %q, 72 on %q", def.name, a.HeadJudgeCodes, d.DeductionPanel("80"), d.DeductionPanel("72"))
		}
		// Table 10-4-1: code 84 is of compulsory routines, as 81 and 82 are.
		for _, code := range []ruleset.Code{"81", "84"} {
			e, _ := d.FindDeduction(code)
			if e == nil || !strings.HasPrefix(e.Names["en"], "Compulsory Routines: ") || !strings.HasPrefix(e.Names["zh"], "规定套路：") {
				t.Errorf("%s: code %s is named %v", def.name, code, e)
			}
		}
		// Table 10-1-3 (2.1.2): 0.3 at most for each taiji hand form, body
		// posture and hand technique; the hook (03) is not among them, and no
		// other family has the limit.
		table := d.CodeTables["a-deductions"]
		for _, c := range table.Codes {
			limited := map[string]bool{"01": true, "02": true, "04": true, "05": true, "06": true}[string(c.Code)]
			l := c.LimitFor("taiji")
			if limited != (l != nil) || (l != nil && l.String() != "0.3") {
				t.Errorf("%s: code %s has the taiji limit %v", def.name, c.Code, l)
			}
			if c.LimitFor("changquan") != nil || c.LimitFor("nanquan") != nil || c.LimitFor("") != nil {
				t.Errorf("%s: code %s is limited outside taiji", def.name, c.Code)
			}
		}
	}
	if ab.Panel("C") != nil {
		t.Fatal("iwuf-2024-ab has a difficulty panel")
	}
	// Article 22 §2.3: a combination's value is counted once.
	if c := iwuf.Panel("C").Aggregation[1]; c.EachCombinationOnce == nil || !*c.EachCombinationOnce {
		t.Errorf("capped-sum %+v", c)
	}
	// Table 10-3-8: 323B+324C is grade D in nanquan as in changquan, in the
	// nanquan table's own wording.
	connections := iwuf.CodeTables["connections"]
	conn := connections.Find("323B+324C")
	if conn == nil {
		t.Fatal("no connection 323B+324C")
	}
	for _, group := range []string{"changquan", "nanquan"} {
		if v, g, _ := conn.For(group); v.String() != "0.25" || g != "D" {
			t.Errorf("323B+324C in %s: %s %s", group, v, g)
		}
	}
	if _, _, names := conn.For("nanquan"); !strings.Contains(names["zh"], "腾空外摆腿") {
		t.Errorf("323B+324C in nanquan is named %q", names["zh"])
	}
}
