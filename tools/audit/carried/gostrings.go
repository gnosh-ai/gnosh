package main

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// goStrings returns the values of the string literals of Go source, in
// order: those in double quotes with their escapes read, and those in
// backquotes (a struct tag is one). Comments, rune literals and import
// declarations are passed over. It reads the text as the earlier script
// did, character by character, so that it finds the same strings in the
// same order; a string that is not valid UTF-8 keeps its bytes.
func goStrings(text, path string) []string {
	src := []rune(text)
	n := len(src)
	var out []string

	at := func(i int, s string) bool {
		rs := []rune(s)
		if i+len(rs) > n {
			return false
		}
		for k, r := range rs {
			if src[i+k] != r {
				return false
			}
		}
		return true
	}
	index := func(s string, from int) int {
		for i := from; i < n; i++ {
			if at(i, s) {
				return i
			}
		}
		return -1
	}
	simple := map[rune]string{'a': "\a", 'b': "\b", 'f': "\f", 'n': "\n", 'r': "\r", 't': "\t", 'v': "\v", '\\': "\\", '"': "\"", '\'': "'"}
	hexAt := func(i, k, base int) int {
		if i+k > n {
			fail("%s: an escape runs past the end of the file", path)
		}
		v, err := strconv.ParseInt(string(src[i:i+k]), base, 64)
		if err != nil {
			fail("%s: an escape this script does not read: %s", path, string(src[i:i+k]))
		}
		return int(v)
	}
	quoted := func(i int) (string, int) {
		var val []byte
		i++
		for i < n && src[i] != '"' {
			c := src[i]
			if c == '\n' {
				fail("%s: a string in double quotes runs past the end of its line", path)
			}
			if c != '\\' {
				val = utf8.AppendRune(val, c)
				i++
				continue
			}
			if i+1 >= n {
				fail("%s: a string in double quotes runs past the end of the file", path)
			}
			e := src[i+1]
			switch {
			case simple[e] != "":
				val = append(val, simple[e]...)
				i += 2
			case e == 'x':
				val = append(val, byte(hexAt(i+2, 2, 16)))
				i += 4
			case e == 'u':
				val = utf8.AppendRune(val, rune(hexAt(i+2, 4, 16)))
				i += 6
			case e == 'U':
				val = utf8.AppendRune(val, rune(hexAt(i+2, 8, 16)))
				i += 10
			case e >= '0' && e <= '7':
				val = append(val, byte(hexAt(i+1, 3, 8)))
				i += 4
			default:
				fail("%s: an escape this script does not read: \\%c", path, e)
			}
		}
		return string(val), i + 1
	}
	raw := func(i int) (string, int) {
		j := index("`", i+1)
		if j < 0 {
			fail("%s: a string in backquotes is not closed", path)
		}
		return strings.ReplaceAll(string(src[i+1:j]), "\r", ""), j + 1
	}
	// skip passes over a comment, a rune literal or a string that starts at
	// i, and returns where it ends; i itself if none starts there.
	skip := func(i int) int {
		switch {
		case at(i, "//"):
			if j := index("\n", i); j >= 0 {
				return j
			}
			return n
		case at(i, "/*"):
			j := index("*/", i)
			if j < 0 {
				fail("%s: a comment is not closed", path)
			}
			return j + 2
		case src[i] == '\'':
			j := i + 1
			for j < n && src[j] != '\'' {
				if src[j] == '\\' {
					j += 2
				} else {
					j++
				}
			}
			return j + 1
		case src[i] == '"':
			_, j := quoted(i)
			return j
		case src[i] == '`':
			_, j := raw(i)
			return j
		}
		return i
	}
	isWord := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }
	for i := 0; i < n; {
		c := src[i]
		switch {
		case c == '"':
			var v string
			v, i = quoted(i)
			out = append(out, v)
		case c == '`':
			var v string
			v, i = raw(i)
			out = append(out, v)
		case unicode.IsLetter(c) || c == '_':
			j := i
			for j < n && isWord(src[j]) {
				j++
			}
			word := string(src[i:j])
			i = j
			if word != "import" {
				continue
			}
			// An import declaration: one path, or a list in parentheses.
			for i < n && (src[i] == ' ' || src[i] == '\t') {
				i++
			}
			if i < n && src[i] == '(' {
				for i < n && src[i] != ')' {
					if j := skip(i); j > i {
						i = j
					} else {
						i++
					}
				}
				i++
			} else {
				for i < n && src[i] != '\n' {
					if j := skip(i); j > i {
						i = j
					} else {
						i++
					}
				}
			}
		default:
			if j := skip(i); j > i {
				i = j
			} else {
				i++
			}
		}
	}
	return out
}
