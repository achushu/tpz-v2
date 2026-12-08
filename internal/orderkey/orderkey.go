// Package orderkey generates sortable order keys (design §3): text keys that
// compare bytewise, so that inserting, removing and reordering rows never
// renumbers the others (5.9). A key strictly between any two keys always
// exists, and appending or prepending many keys keeps them short.
//
// A key is an integer part followed by an optional fraction, both in base 62
// (0-9A-Za-z, which is also byte order). The integer part's first byte gives
// its length: 'a'…'z' for positive integers of 1…26 digits, 'A'…'Z' for
// negative ones, so longer integers sort after shorter ones. The fraction
// never ends in '0'. This is the "fractional indexing" scheme.
package orderkey

import (
	"errors"
	"sort"
	"strings"
)

const digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// First is the key of the first row in an otherwise empty order.
const First = "a0"

var smallest = "A" + strings.Repeat("0", 26)

// Between returns a key strictly between a and b. An empty a is the start of
// the order, an empty b its end; both empty gives First. It panics when a or
// b is not a key or a is not before b, which is a programming error, not a
// data condition.
func Between(a, b string) string {
	k, err := between(a, b)
	if err != nil {
		panic("orderkey: " + err.Error())
	}
	return k
}

func between(a, b string) (string, error) {
	if a != "" && !Valid(a) {
		return "", errors.New("not a key: " + a)
	}
	if b != "" && !Valid(b) {
		return "", errors.New("not a key: " + b)
	}
	if a != "" && b != "" && a >= b {
		return "", errors.New(a + " is not before " + b)
	}
	switch {
	case a == "" && b == "":
		return First, nil
	case a == "":
		ib := integerPart(b)
		fb := b[len(ib):]
		if ib == smallest {
			return ib + midpoint("", fb), nil
		}
		if ib < b { // b has a fraction, so its bare integer part is before it
			return ib, nil
		}
		res, ok := decrement(ib)
		if !ok {
			return "", errors.New("no key before " + b)
		}
		return res, nil
	case b == "":
		ia := integerPart(a)
		fa := a[len(ia):]
		if i, ok := increment(ia); ok {
			return i, nil
		}
		return ia + midpoint(fa, ""), nil
	}
	ia := integerPart(a)
	fa := a[len(ia):]
	ib := integerPart(b)
	fb := b[len(ib):]
	if ia == ib {
		return ia + midpoint(fa, fb), nil
	}
	if i, ok := increment(ia); ok && i < b {
		return i, nil
	}
	return ia + midpoint(fa, ""), nil
}

// midpoint is a fraction strictly between fractions a and b, b == ""
// standing for 1.
func midpoint(a, b string) string {
	if b != "" {
		n := 0
		for n < len(b) && digitAt(a, n) == b[n] {
			n++
		}
		if n > 0 {
			return b[:n] + midpoint(rest(a, n), b[n:])
		}
	}
	da, db := 0, len(digits)
	if a != "" {
		da = index(a[0])
	}
	if b != "" {
		db = index(b[0])
	}
	if db-da > 1 {
		return string(digits[(da+db+1)/2])
	}
	// The first digits are consecutive.
	if len(b) > 1 {
		return b[:1]
	}
	return string(digits[da]) + midpoint(rest(a, 1), "")
}

// digitAt is a's n-th digit, '0' past its end.
func digitAt(a string, n int) byte {
	if n < len(a) {
		return a[n]
	}
	return '0'
}

func rest(a string, n int) string {
	if n < len(a) {
		return a[n:]
	}
	return ""
}

func index(c byte) int {
	i := strings.IndexByte(digits, c)
	if i < 0 {
		panic("orderkey: not a key digit: " + string(c))
	}
	return i
}

func integerLength(head byte) int {
	switch {
	case head >= 'a' && head <= 'z':
		return int(head-'a') + 2
	case head >= 'A' && head <= 'Z':
		return int('Z'-head) + 2
	}
	return 0
}

func integerPart(key string) string {
	return key[:integerLength(key[0])]
}

// increment returns the next integer part, or false at the largest.
func increment(x string) (string, bool) {
	head := x[0]
	ds := []byte(x[1:])
	for i := len(ds) - 1; i >= 0; i-- {
		d := index(ds[i]) + 1
		if d < len(digits) {
			ds[i] = digits[d]
			return string(head) + string(ds), true
		}
		ds[i] = '0'
	}
	switch head {
	case 'Z':
		return "a0", true
	case 'z':
		return "", false
	}
	h := head + 1
	if h > 'a' {
		ds = append(ds, '0')
	} else {
		ds = ds[:len(ds)-1]
	}
	return string(h) + string(ds), true
}

// decrement returns the previous integer part, or false at the smallest.
func decrement(x string) (string, bool) {
	head := x[0]
	ds := []byte(x[1:])
	for i := len(ds) - 1; i >= 0; i-- {
		d := index(ds[i]) - 1
		if d >= 0 {
			ds[i] = digits[d]
			return string(head) + string(ds), true
		}
		ds[i] = 'z'
	}
	switch head {
	case 'a':
		return "Z" + "z", true
	case 'A':
		return "", false
	}
	h := head - 1
	if h < 'Z' {
		ds = append(ds, 'z')
	} else {
		ds = ds[:len(ds)-1]
	}
	return string(h) + string(ds), true
}

// Valid reports whether s is a well-formed key.
func Valid(s string) bool {
	if s == "" || s == smallest {
		return false
	}
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(digits, s[i]) < 0 {
			return false
		}
	}
	n := integerLength(s[0])
	if n == 0 || n > len(s) {
		return false
	}
	return s[len(s)-1] != '0' || n == len(s)
}

// Sequence returns n keys in increasing order, for laying out a list whose
// order is given by position, such as a competition file's entries.
func Sequence(n int) []string {
	keys := make([]string, 0, n)
	prev := ""
	for i := 0; i < n; i++ {
		prev = Between(prev, "")
		keys = append(keys, prev)
	}
	return keys
}

// Sorted reports whether keys are in strictly increasing order.
func Sorted(keys []string) bool {
	if !sort.StringsAreSorted(keys) {
		return false
	}
	for i := 1; i < len(keys); i++ {
		if keys[i] == keys[i-1] {
			return false
		}
	}
	return true
}
