package ruleset

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Code is a code in a code table. It is written as a string or a number in the
// document and kept as text, so "70A" and 10 are both codes.
type Code string

// UnmarshalJSON accepts a JSON string or number.
func (c *Code) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*c = Code(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("code must be a string or a number")
	}
	*c = Code(n.String())
	return nil
}

// Duration is a time.Duration written as a string such as "3s" or "1m20s".
type Duration time.Duration

// UnmarshalJSON parses a Go duration string.
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duration must be a string such as \"3s\"")
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q", s)
	}
	*d = Duration(v)
	return nil
}

// String formats the duration as Go does.
func (d Duration) String() string { return time.Duration(d).String() }

// Unbounded is the upper bound of an open size range.
const Unbounded = math.MaxInt

// SizeRange is a closed range of panel sizes; Hi is Unbounded for "n+".
type SizeRange struct {
	Lo, Hi int
}

func (r SizeRange) String() string {
	switch {
	case r.Hi == Unbounded:
		return fmt.Sprintf("%d+", r.Lo)
	case r.Lo == r.Hi:
		return strconv.Itoa(r.Lo)
	default:
		return fmt.Sprintf("%d-%d", r.Lo, r.Hi)
	}
}

// SizeSet is a set of panel sizes, written as a list of integers, closed
// ranges "a-b" and open ranges "a+".
type SizeSet []SizeRange

// ParseSizeItem parses one item of a size set.
func ParseSizeItem(s string) (SizeRange, error) {
	s = strings.TrimSpace(s)
	switch {
	case strings.HasSuffix(s, "+"):
		lo, err := strconv.Atoi(strings.TrimSuffix(s, "+"))
		if err != nil || lo < 0 {
			return SizeRange{}, fmt.Errorf("invalid size range %q", s)
		}
		return SizeRange{lo, Unbounded}, nil
	case strings.Contains(s, "-"):
		lo, hi, _ := strings.Cut(s, "-")
		l, err1 := strconv.Atoi(lo)
		h, err2 := strconv.Atoi(hi)
		if err1 != nil || err2 != nil || l < 0 {
			return SizeRange{}, fmt.Errorf("invalid size range %q", s)
		}
		if h < l {
			return SizeRange{}, fmt.Errorf("size range %q runs backwards", s)
		}
		return SizeRange{l, h}, nil
	default:
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return SizeRange{}, fmt.Errorf("invalid size %q", s)
		}
		return SizeRange{n, n}, nil
	}
}

// UnmarshalJSON accepts an array of integers and range strings.
func (s *SizeSet) UnmarshalJSON(b []byte) error {
	var items []any
	if err := json.Unmarshal(b, &items); err != nil {
		return fmt.Errorf("sizes must be a list")
	}
	out := make(SizeSet, 0, len(items))
	for _, it := range items {
		var text string
		switch v := it.(type) {
		case string:
			text = v
		case json.Number:
			text = v.String()
		case float64:
			text = strconv.FormatFloat(v, 'f', -1, 64)
		default:
			return fmt.Errorf("sizes must contain integers and ranges")
		}
		r, err := ParseSizeItem(text)
		if err != nil {
			return err
		}
		out = append(out, r)
	}
	*s = out
	return nil
}

// Normalized returns the set as sorted, merged, non-overlapping ranges.
func (s SizeSet) Normalized() SizeSet {
	if len(s) == 0 {
		return nil
	}
	rs := make(SizeSet, len(s))
	copy(rs, s)
	sort.Slice(rs, func(i, j int) bool { return rs[i].Lo < rs[j].Lo })
	out := SizeSet{rs[0]}
	for _, r := range rs[1:] {
		last := &out[len(out)-1]
		if last.Hi == Unbounded || r.Lo <= last.Hi+1 {
			if r.Hi > last.Hi {
				last.Hi = r.Hi
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

// Contains reports whether n is in the set.
func (s SizeSet) Contains(n int) bool {
	for _, r := range s {
		if n >= r.Lo && n <= r.Hi {
			return true
		}
	}
	return false
}

// Min returns the smallest size in the set; the set must not be empty.
func (s SizeSet) Min() int {
	return s.Normalized()[0].Lo
}

// Max returns the largest size in the set, Unbounded for an open set.
func (s SizeSet) Max() int {
	n := s.Normalized()
	return n[len(n)-1].Hi
}

// Minus returns the sizes in s that are not in other.
func (s SizeSet) Minus(other SizeSet) SizeSet {
	var out SizeSet
	for _, r := range s.Normalized() {
		rest := []SizeRange{r}
		for _, o := range other.Normalized() {
			var next []SizeRange
			for _, p := range rest {
				if o.Hi < p.Lo || o.Lo > p.Hi {
					next = append(next, p)
					continue
				}
				if o.Lo > p.Lo {
					next = append(next, SizeRange{p.Lo, o.Lo - 1})
				}
				if o.Hi < p.Hi {
					next = append(next, SizeRange{o.Hi + 1, p.Hi})
				}
			}
			rest = next
		}
		out = append(out, rest...)
	}
	return out.Normalized()
}

// Intersect returns the sizes in both sets.
func (s SizeSet) Intersect(other SizeSet) SizeSet {
	var out SizeSet
	for _, a := range s.Normalized() {
		for _, b := range other.Normalized() {
			lo, hi := max(a.Lo, b.Lo), min(a.Hi, b.Hi)
			if lo <= hi {
				out = append(out, SizeRange{lo, hi})
			}
		}
	}
	return out.Normalized()
}

// String lists the set's ranges, e.g. "1-4, 6, 8+".
func (s SizeSet) String() string {
	n := s.Normalized()
	parts := make([]string, len(n))
	for i, r := range n {
		parts[i] = r.String()
	}
	return strings.Join(parts, ", ")
}
