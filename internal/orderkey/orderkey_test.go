package orderkey

import (
	"sort"
	"testing"

	"pgregory.net/rapid"
)

func TestBetweenExamples(t *testing.T) {
	cases := []struct{ a, b, want string }{
		{"", "", "a0"},
		{"a0", "", "a1"},
		{"", "a0", "Zz"},
		{"a0", "a1", "a0V"},
		{"a0", "a0V", "a0G"},
		{"a0V", "a1", "a0l"},
		{"az", "", "b00"},
		{"b00", "", "b01"},
		{"", "Zz", "Zy"},
		{"", "Z0", "Yzz"},
		{"a0", "a00V", "a00G"},
		{"a0V", "a0V1", "a0V0V"},
	}
	for _, c := range cases {
		got := Between(c.a, c.b)
		if got != c.want {
			t.Errorf("Between(%q, %q) = %q, want %q", c.a, c.b, got, c.want)
		}
		if !Valid(got) || (c.a != "" && got <= c.a) || (c.b != "" && got >= c.b) {
			t.Errorf("Between(%q, %q) = %q is not strictly between", c.a, c.b, got)
		}
	}
}

func TestBetweenPanicsOnBadInput(t *testing.T) {
	for _, c := range [][2]string{{"a1", "a0"}, {"a0", "a0"}, {"x", ""}, {"", "a00"}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Between(%q, %q) did not panic", c[0], c[1])
				}
			}()
			Between(c[0], c[1])
		}()
	}
}

func TestValid(t *testing.T) {
	for s, want := range map[string]bool{
		"a0": true, "a0V": true, "b00": true, "Zz": true, "zz0000000000000000000000000": true,
		"": false, "a00": false, "a-b": false, "é": false, "a": false, "A" + "00000000000000000000000000": false,
	} {
		if Valid(s) != want {
			t.Errorf("Valid(%q) = %v", s, !want)
		}
	}
}

func TestSequence(t *testing.T) {
	keys := Sequence(100)
	if len(keys) != 100 || !Sorted(keys) {
		t.Errorf("Sequence(100) not sorted: %v", keys)
	}
	if !Sorted([]string{"a0", "a1"}) || Sorted([]string{"a1", "a0"}) || Sorted([]string{"a0", "a0"}) {
		t.Error("Sorted")
	}
}

// Keys inserted at random positions keep the order they were inserted in,
// and stay strictly between their neighbours.
func TestInsertionOrderIsPreserved(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		var keys []string
		n := rapid.IntRange(1, 200).Draw(rt, "inserts")
		for i := 0; i < n; i++ {
			pos := rapid.IntRange(0, len(keys)).Draw(rt, "pos")
			a, b := "", ""
			if pos > 0 {
				a = keys[pos-1]
			}
			if pos < len(keys) {
				b = keys[pos]
			}
			k := Between(a, b)
			if !Valid(k) {
				rt.Fatalf("invalid key %q", k)
			}
			keys = append(keys[:pos], append([]string{k}, keys[pos:]...)...)
			if !Sorted(keys) {
				rt.Fatalf("not sorted after inserting %q at %d: %v", k, pos, keys)
			}
		}
		sorted := append([]string(nil), keys...)
		sort.Strings(sorted)
		for i := range keys {
			if keys[i] != sorted[i] {
				rt.Fatalf("bytewise sort differs from insertion order at %d", i)
			}
		}
	})
}

// Appending, prepending and inserting at the same spot over and over keep
// keys short enough to be practical.
func TestKeysStayShort(t *testing.T) {
	keys := Sequence(5000)
	if l := len(keys[len(keys)-1]); l > 4 {
		t.Errorf("after 5000 appends the key is %d bytes: %s", l, keys[len(keys)-1])
	}
	k := ""
	for i := 0; i < 5000; i++ {
		k = Between("", k)
	}
	if len(k) > 4 {
		t.Errorf("after 5000 prepends the key is %d bytes: %s", len(k), k)
	}
	a, b := "a0", "a1"
	for i := 0; i < 100; i++ {
		a = Between(a, b)
	}
	if len(a) > 30 {
		t.Errorf("after 100 inserts at one spot the key is %d bytes", len(a))
	}
}
