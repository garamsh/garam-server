package document

import "strings"

// A page's position among its siblings is a string over the digits and
// the lower-case letters, compared as text by its bytes (the "C"
// collation), so a move writes one row: the position between two others
// is found without touching them (ADR-0356 decision 1). The six-digit
// ranks the reshape wrote are positions too.
const positionDigits = "0123456789abcdefghijklmnopqrstuvwxyz"

// digitAt is the value of the i-th digit of s, the lowest past its end.
func digitAt(s string, i int) int {
	if i >= len(s) {
		return 0
	}
	return strings.IndexByte(positionDigits, s[i])
}

// PositionBetween answers a position that sorts after a and before b:
// ” for a is the start, and ” for b is the end. a sorts before b where
// both are set. What it answers never ends in the lowest digit, so a
// position can always be put before it.
func PositionBetween(a, b string) string {
	if b != "" {
		n := 0
		for n < len(b) && digitAt(a, n) == digitAt(b, n) {
			n++
		}
		if n > 0 {
			return b[:n] + PositionBetween(tail(a, n), b[n:])
		}
	}
	da := digitAt(a, 0)
	db := len(positionDigits)
	if b != "" {
		db = digitAt(b, 0)
	}
	if db-da > 1 {
		return string(positionDigits[(da+db+1)/2])
	}
	if b != "" && len(b) > 1 {
		return b[:1]
	}
	return string(positionDigits[da]) + PositionBetween(tail(a, 1), "")
}

func tail(s string, n int) string {
	if n >= len(s) {
		return ""
	}
	return s[n:]
}
