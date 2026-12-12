// Package py holds the few behaviours of Python 3.12 that the audit's tools
// were first written against and whose numbers they recorded: how bytes are
// read as text, what counts as whitespace, how text is case-folded and
// lowered, how a float is rounded and printed, how a value is printed and
// written as JSON, how a quoted string is read back, and the two hash
// functions whose values the earlier inventory stored. The tools in
// tools/audit are written in Go and give the same results to the digit;
// this is what they share to do so.
//
// Where Unicode's tables matter (letters, digits, case), Go's tables are
// used. Python 3.12 has Unicode 15.0 and Go has a later version, so a
// character added to Unicode since then may be read differently; none of the
// measured text holds one where it would change a number.
package py

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// IsSpace reports whether r is whitespace as Python's str.isspace() and the
// \s of its re module have it: ASCII's six, the four separators U+001C to
// U+001F, and Unicode's spaces and line and paragraph separators.
func IsSpace(r rune) bool {
	if r < 0x80 {
		return r == ' ' || (r >= 0x09 && r <= 0x0d) || (r >= 0x1c && r <= 0x1f)
	}
	switch {
	case r == 0x85, r == 0xa0, r == 0x1680, r >= 0x2000 && r <= 0x200a,
		r == 0x2028, r == 0x2029, r == 0x202f, r == 0x205f, r == 0x3000:
		return true
	}
	return false
}

// SpaceClass is IsSpace as a character class of Go's regexp syntax, for the
// \s of a pattern carried over from Python.
const SpaceClass = `\t\n\v\f\r\x1c-\x1f \x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

// WordClass is the \w of Python's re module for text, as a class of Go's
// regexp syntax: letters, digits and other numbers, and the underscore.
const WordClass = `\p{L}\p{N}_`

// IsWord reports whether r is a \w character of Python's re module.
func IsWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

// Strip is Python's s.strip() with no argument.
func Strip(s string) string { return strings.TrimFunc(s, IsSpace) }

// Fields is Python's s.split() with no argument.
func Fields(s string) []string { return strings.FieldsFunc(s, IsSpace) }

// SplitLines is Python's s.splitlines(): lines end at \n, \r, \r\n, \v, \f,
// \x1c, \x1d, \x1e, \x85, U+2028 and U+2029, and the ends are dropped.
func SplitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			out = append(out, s[start:i])
			i += n
			start = i
			continue
		case '\r':
			out = append(out, s[start:i])
			i += n
			if i < len(s) && s[i] == '\n' {
				i++
			}
			start = i
			continue
		}
		i += n
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// Decode is data.decode('utf-8', 'replace'): valid UTF-8 as it is, and each
// maximal ill-formed subsequence (an invalid byte, or the start of a
// sequence cut short) as one U+FFFD, as Python's decoder does. Go's own
// conversion gives one U+FFFD per byte instead, which would change the
// length of a line and the hash of a line.
func Decode(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	sb.Grow(len(b) + 16)
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			sb.WriteByte(c)
			i++
			continue
		}
		n, lo, hi := seqInfo(c)
		if n == 0 {
			sb.WriteRune(utf8.RuneError)
			i++
			continue
		}
		j, ok := i+1, true
		for k := 1; k < n; k++ {
			if j >= len(b) {
				ok = false
				break
			}
			l, h := byte(0x80), byte(0xbf)
			if k == 1 {
				l, h = lo, hi
			}
			if b[j] < l || b[j] > h {
				ok = false
				break
			}
			j++
		}
		if ok {
			sb.Write(b[i:j])
		} else {
			sb.WriteRune(utf8.RuneError)
		}
		i = j
	}
	return sb.String()
}

// seqInfo gives, for the first byte of a UTF-8 sequence, how long the
// sequence is and which second bytes are allowed (Unicode's table 3-7); n is
// 0 for a byte that cannot start one.
func seqInfo(c byte) (n int, lo, hi byte) {
	switch {
	case c >= 0xc2 && c <= 0xdf:
		return 2, 0x80, 0xbf
	case c == 0xe0:
		return 3, 0xa0, 0xbf
	case c >= 0xe1 && c <= 0xec, c == 0xee, c == 0xef:
		return 3, 0x80, 0xbf
	case c == 0xed:
		return 3, 0x80, 0x9f
	case c == 0xf0:
		return 4, 0x90, 0xbf
	case c >= 0xf1 && c <= 0xf3:
		return 4, 0x80, 0xbf
	case c == 0xf4:
		return 4, 0x80, 0x8f
	}
	return 0, 0, 0
}

// Len is Python's len() of a string: its code points.
func Len(s string) int { return utf8.RuneCountInString(s) }

// foldFull holds the full case foldings of Unicode's CaseFolding.txt (status
// F) that Python's str.casefold() applies and that hold a letter of ASCII:
// the ones that can change the words of a text, which are made of ASCII
// letters and digits.
var foldFull = map[rune]string{
	0x00df: "ss", 0x0130: "i\U00000307", 0x0149: "\U000002bcn", 0x01f0: "j\U0000030c",
	0x1e96: "h\U00000331", 0x1e97: "t\U00000308", 0x1e98: "w\U0000030a", 0x1e99: "y\U0000030a",
	0x1e9a: "a\U000002be", 0x1e9e: "ss",
	0xfb00: "ff", 0xfb01: "fi", 0xfb02: "fl", 0xfb03: "ffi", 0xfb04: "ffl", 0xfb05: "st", 0xfb06: "st",
}

// foldSimple holds the case foldings (status C) that differ from the
// lowercase mapping Go's unicode.ToLower gives.
var foldSimple = map[rune]rune{
	0x00b5: 0x03bc, 0x017f: 's', 0x0345: 0x03b9, 0x03c2: 0x03c3, 0x03d0: 0x03b2, 0x03d1: 0x03b8,
	0x03d5: 0x03c6, 0x03d6: 0x03c0, 0x03f0: 0x03ba, 0x03f1: 0x03c1, 0x03f5: 0x03b5, 0x1e9b: 0x1e61,
	0x1fbe: 0x03b9,
}

// Casefold is Python's s.casefold() for every character that can change a
// word made of ASCII letters and digits, and Go's lowercase mapping for the
// rest.
func Casefold(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return asciiLower(s)
	}
	var sb strings.Builder
	sb.Grow(len(s))
	for _, r := range s {
		if f, ok := foldFull[r]; ok {
			sb.WriteString(f)
			continue
		}
		if f, ok := foldSimple[r]; ok {
			sb.WriteRune(f)
			continue
		}
		sb.WriteRune(unicode.ToLower(r))
	}
	return sb.String()
}

func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// Lower is Python's s.lower(): Unicode's lowercase mapping, with U+0130 as
// "i" and a combining dot, and a capital sigma at the end of a word as a
// final sigma.
func Lower(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return asciiLower(s)
	}
	rs := []rune(s)
	var sb strings.Builder
	sb.Grow(len(s))
	for i, r := range rs {
		switch r {
		case 0x0130:
			sb.WriteString("i\U00000307")
		case 0x03a3:
			sb.WriteRune(finalSigma(rs, i))
		default:
			sb.WriteRune(unicode.ToLower(r))
		}
	}
	return sb.String()
}

func finalSigma(rs []rune, i int) rune {
	j := i - 1
	for j >= 0 && caseIgnorable(rs[j]) {
		j--
	}
	final := j >= 0 && cased(rs[j])
	if final && i+1 < len(rs) {
		j = i + 1
		for j < len(rs) && caseIgnorable(rs[j]) {
			j++
		}
		final = j == len(rs) || !cased(rs[j])
	}
	if final {
		return 0x03c2
	}
	return 0x03c3
}

func cased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

func caseIgnorable(r rune) bool {
	switch r {
	case '\'', '.', ':', '^', '`', 0xb7, 0x387, 0x55f, 0x5f4, 0x2018, 0x2019, 0x2024, 0x2027, 0xfe13, 0xfe52, 0xfe55, 0xff07, 0xff0e, 0xff1a:
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

// IsUpperStart is Python's s[:1].isupper(): the first character is an
// uppercase one.
func IsUpperStart(s string) bool {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return false
	}
	return unicode.IsUpper(r) || unicode.Is(unicode.Other_Uppercase, r)
}

// IsDigits is Python's s.isdigit() for the fields the tools test, which a
// tool of this directory wrote with %d: not empty, and every character a
// decimal digit.
func IsDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// ---- numbers --------------------------------------------------------------

// Round is Python's round(x, n) for a float: the nearest value with n
// digits after the point, ties to even on the exact binary value.
func Round(x float64, n int) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	f, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', n, 64), 64)
	return f
}

// RoundInt is Python's int(round(x)): ties to even.
func RoundInt(x float64) int { return int(math.RoundToEven(x)) }

// Float is Python's str() and repr() of a float: the shortest digits that
// read back as the same float, with ".0" on a whole number, in exponent
// form below 1e-4 and from 1e16 on.
func Float(x float64) string {
	switch {
	case math.IsNaN(x):
		return "nan"
	case math.IsInf(x, 1):
		return "inf"
	case math.IsInf(x, -1):
		return "-inf"
	}
	a := math.Abs(x)
	if a != 0 && (a < 1e-4 || a >= 1e16) {
		s := strconv.FormatFloat(x, 'e', -1, 64)
		mant, exp, _ := strings.Cut(s, "e")
		sign := exp[0]
		exp = strings.TrimLeft(exp[1:], "0")
		if len(exp) < 2 {
			exp = strings.Repeat("0", 2-len(exp)) + exp
		}
		return mant + "e" + string(sign) + exp
	}
	s := strconv.FormatFloat(x, 'f', -1, 64)
	if !strings.ContainsAny(s, ".") {
		s += ".0"
	}
	return s
}

// Fixed is Python's '%.Nf' % x.
func Fixed(x float64, n int) string { return strconv.FormatFloat(x, 'f', n, 64) }

// Quantile is the q() of the audit's scripts: the value at round(p/100 *
// (n-1)) of the sorted values, 0 when there are none.
func Quantile[T int | float64](v []T, p float64) T {
	if len(v) == 0 {
		return 0
	}
	s := append([]T(nil), v...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	i := RoundInt(p / 100 * float64(len(s)-1))
	if i > len(s)-1 {
		i = len(s) - 1
	}
	return s[i]
}
