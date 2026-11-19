// Package fracindex generates fractional-index keys for manual ordering.
//
// A key is a string of base-62 digits read as a fraction 0.d1d2d3... Between
// returns a key strictly between two others without touching any neighbour,
// so two people reordering the same list offline never rewrite each other's
// rows. Keys sort correctly as plain strings (the alphabet is in ASCII order).
//
// Keys never end in the zero digit '0': that guarantees there is always room
// below any key.
package fracindex

import (
	"errors"
	"strings"
)

const digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

var ErrOrder = errors.New("fracindex: a must sort before b")

func idx(c byte) int { return strings.IndexByte(digits, c) }

// Valid reports whether k is a well-formed non-empty key.
func Valid(k string) bool {
	if k == "" || k[len(k)-1] == '0' {
		return false
	}
	for i := 0; i < len(k); i++ {
		if idx(k[i]) < 0 {
			return false
		}
	}
	return true
}

// Between returns a key k with a < k < b. An empty a means "before
// everything", an empty b means "after everything".
func Between(a, b string) (string, error) {
	if a != "" && !Valid(a) || b != "" && !Valid(b) {
		return "", errors.New("fracindex: malformed key")
	}
	if b != "" && a >= b {
		return "", ErrOrder
	}
	return mid(a, b), nil
}

func mid(a, b string) string {
	if b != "" {
		// Skip the shared prefix, treating a as zero-padded.
		n := 0
		for n < len(b) {
			ca := byte('0')
			if n < len(a) {
				ca = a[n]
			}
			if ca != b[n] {
				break
			}
			n++
		}
		if n > 0 {
			rest := ""
			if n < len(a) {
				rest = a[n:]
			}
			return b[:n] + mid(rest, b[n:])
		}
	}
	da, db := 0, len(digits)
	if a != "" {
		da = idx(a[0])
	}
	if b != "" {
		db = idx(b[0])
	}
	if db-da > 1 {
		return string(digits[(da+db)/2])
	}
	// Consecutive digits.
	if len(b) > 1 {
		return b[:1]
	}
	rest := ""
	if len(a) > 1 {
		rest = a[1:]
	}
	return string(digits[da]) + mid(rest, "")
}
