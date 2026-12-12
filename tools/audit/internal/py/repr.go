package py

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Tuple is a Python tuple, for printing.
type Tuple []any

// Dict is a Python dict: its keys in the order they were first set. A key
// is a string, an integer or a Tuple of those.
type Dict struct {
	Keys []any
	Vals []any
	idx  map[string]int
}

// NewDict makes an empty Dict.
func NewDict() *Dict { return &Dict{idx: map[string]int{}} }

// Set sets k to v, keeping k's place if it was set before.
func (d *Dict) Set(k, v any) {
	if d.idx == nil {
		d.idx = map[string]int{}
	}
	r := Repr(k)
	if i, ok := d.idx[r]; ok {
		d.Vals[i] = v
		return
	}
	d.idx[r] = len(d.Keys)
	d.Keys = append(d.Keys, k)
	d.Vals = append(d.Vals, v)
}

// Get returns the value of k.
func (d *Dict) Get(k any) (any, bool) {
	if d == nil || d.idx == nil {
		return nil, false
	}
	i, ok := d.idx[Repr(k)]
	if !ok {
		return nil, false
	}
	return d.Vals[i], true
}

// Len is the number of keys.
func (d *Dict) Len() int { return len(d.Keys) }

// Repr is Python's repr() of a value made of strings, integers, floats,
// booleans, None (nil), lists ([]any, []string, []int), Tuples and Dicts.
func Repr(v any) string {
	var sb strings.Builder
	writeRepr(&sb, v)
	return sb.String()
}

func writeRepr(sb *strings.Builder, v any) {
	switch x := v.(type) {
	case nil:
		sb.WriteString("None")
	case bool:
		if x {
			sb.WriteString("True")
		} else {
			sb.WriteString("False")
		}
	case string:
		sb.WriteString(StrRepr(x))
	case int:
		sb.WriteString(strconv.Itoa(x))
	case int64:
		sb.WriteString(strconv.FormatInt(x, 10))
	case uint64:
		sb.WriteString(strconv.FormatUint(x, 10))
	case int32:
		sb.WriteString(strconv.FormatInt(int64(x), 10))
	case float64:
		sb.WriteString(Float(x))
	case []string:
		sb.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(StrRepr(e))
		}
		sb.WriteByte(']')
	case []int:
		sb.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(strconv.Itoa(e))
		}
		sb.WriteByte(']')
	case []any:
		sb.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				sb.WriteString(", ")
			}
			writeRepr(sb, e)
		}
		sb.WriteByte(']')
	case Tuple:
		sb.WriteByte('(')
		for i, e := range x {
			if i > 0 {
				sb.WriteString(", ")
			}
			writeRepr(sb, e)
		}
		if len(x) == 1 {
			sb.WriteByte(',')
		}
		sb.WriteByte(')')
	case *Dict:
		sb.WriteByte('{')
		for i, k := range x.Keys {
			if i > 0 {
				sb.WriteString(", ")
			}
			writeRepr(sb, k)
			sb.WriteString(": ")
			writeRepr(sb, x.Vals[i])
		}
		sb.WriteByte('}')
	default:
		panic(fmt.Sprintf("py.Repr: no repr for %T", v))
	}
}

// StrRepr is Python's repr() of a string.
func StrRepr(s string) string {
	quote := byte('\'')
	if strings.IndexByte(s, '\'') >= 0 && strings.IndexByte(s, '"') < 0 {
		quote = '"'
	}
	var sb strings.Builder
	sb.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == rune(quote) || r == '\\':
			sb.WriteByte('\\')
			sb.WriteRune(r)
		case r == '\t':
			sb.WriteString(`\t`)
		case r == '\n':
			sb.WriteString(`\n`)
		case r == '\r':
			sb.WriteString(`\r`)
		case r < ' ' || r == 0x7f:
			fmt.Fprintf(&sb, `\x%02x`, r)
		case r < 0x7f:
			sb.WriteRune(r)
		case unicode.IsPrint(r):
			sb.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&sb, `\x%02x`, r)
		case r < 0x10000:
			fmt.Fprintf(&sb, `\u%04x`, r)
		default:
			fmt.Fprintf(&sb, `\U%08x`, r)
		}
	}
	sb.WriteByte(quote)
	return sb.String()
}

// JSON is Python's json.dumps(v, indent=indent, sort_keys=sortKeys,
// ensure_ascii=ascii), with indent < 0 for None. v is made of the same
// kinds of value Repr takes, and map[string]any for an object whose keys
// are written sorted.
func JSON(v any, indent int, sortKeys, ascii bool) string {
	var sb strings.Builder
	writeJSON(&sb, v, indent, sortKeys, ascii, 0)
	return sb.String()
}

func writeJSON(sb *strings.Builder, v any, indent int, sortKeys, ascii bool, level int) {
	nl := func(l int) {
		if indent >= 0 {
			sb.WriteByte('\n')
			sb.WriteString(strings.Repeat(" ", indent*l))
		}
	}
	itemSep := ", "
	if indent >= 0 {
		itemSep = ","
	}
	list := func(n int, item func(int)) {
		if n == 0 {
			sb.WriteString("[]")
			return
		}
		sb.WriteByte('[')
		nl(level + 1)
		for i := 0; i < n; i++ {
			if i > 0 {
				sb.WriteString(itemSep)
				nl(level + 1)
			}
			item(i)
		}
		nl(level)
		sb.WriteByte(']')
	}
	object := func(keys []string, val func(int) any) {
		if len(keys) == 0 {
			sb.WriteString("{}")
			return
		}
		sb.WriteByte('{')
		nl(level + 1)
		for i, k := range keys {
			if i > 0 {
				sb.WriteString(itemSep)
				nl(level + 1)
			}
			sb.WriteString(JSONString(k, ascii))
			sb.WriteString(": ")
			writeJSON(sb, val(i), indent, sortKeys, ascii, level+1)
		}
		nl(level)
		sb.WriteByte('}')
	}
	switch x := v.(type) {
	case nil:
		sb.WriteString("null")
	case bool:
		if x {
			sb.WriteString("true")
		} else {
			sb.WriteString("false")
		}
	case string:
		sb.WriteString(JSONString(x, ascii))
	case int, int64, uint64, int32:
		fmt.Fprint(sb, x)
	case float64:
		switch s := Float(x); s {
		case "nan":
			sb.WriteString("NaN")
		case "inf":
			sb.WriteString("Infinity")
		case "-inf":
			sb.WriteString("-Infinity")
		default:
			sb.WriteString(s)
		}
	case []string:
		list(len(x), func(i int) { sb.WriteString(JSONString(x[i], ascii)) })
	case []int:
		list(len(x), func(i int) { fmt.Fprint(sb, x[i]) })
	case []any:
		list(len(x), func(i int) { writeJSON(sb, x[i], indent, sortKeys, ascii, level+1) })
	case Tuple:
		list(len(x), func(i int) { writeJSON(sb, x[i], indent, sortKeys, ascii, level+1) })
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		object(keys, func(i int) any { return x[keys[i]] })
	case *Dict:
		keys := make([]string, len(x.Keys))
		pos := make([]int, len(x.Keys))
		for i, k := range x.Keys {
			s, ok := k.(string)
			if !ok {
				s = Repr(k)
			}
			keys[i], pos[i] = s, i
		}
		if sortKeys {
			sort.SliceStable(pos, func(a, b int) bool { return keys[pos[a]] < keys[pos[b]] })
			sorted := make([]string, len(pos))
			for i, p := range pos {
				sorted[i] = keys[p]
			}
			keys = sorted
		}
		object(keys, func(i int) any { return x.Vals[pos[i]] })
	default:
		panic(fmt.Sprintf("py.JSON: no JSON for %T", v))
	}
}

// JSONString is a string as Python's json module writes it.
func JSONString(s string, ascii bool) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			sb.WriteString(`\\`)
		case '"':
			sb.WriteString(`\"`)
		case '\b':
			sb.WriteString(`\b`)
		case '\f':
			sb.WriteString(`\f`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			switch {
			case r < 0x20:
				fmt.Fprintf(&sb, `\u%04x`, r)
			case ascii && r > 0x7e:
				if r > 0xffff {
					r -= 0x10000
					fmt.Fprintf(&sb, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
				} else {
					fmt.Fprintf(&sb, `\u%04x`, r)
				}
			default:
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// LiteralString reads a string in double quotes, as Go's strconv.Quote
// writes one, the way Python's ast.literal_eval reads it: \xNN is the code
// point NN (Go meant the byte NN), and \u and \U are code points. It
// reports false where Python would raise.
func LiteralString(s string) (string, bool) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	body := s[1 : len(s)-1]
	var sb strings.Builder
	sb.Grow(len(body))
	for i := 0; i < len(body); {
		c := body[i]
		if c == '"' || c == '\n' {
			return "", false
		}
		if c != '\\' {
			r, n := utf8.DecodeRuneInString(body[i:])
			sb.WriteRune(r)
			i += n
			continue
		}
		if i+1 >= len(body) {
			return "", false
		}
		e := body[i+1]
		switch e {
		case '\\', '\'', '"':
			sb.WriteByte(e)
			i += 2
		case 'a':
			sb.WriteByte('\a')
			i += 2
		case 'b':
			sb.WriteByte('\b')
			i += 2
		case 'f':
			sb.WriteByte('\f')
			i += 2
		case 'n':
			sb.WriteByte('\n')
			i += 2
		case 'r':
			sb.WriteByte('\r')
			i += 2
		case 't':
			sb.WriteByte('\t')
			i += 2
		case 'v':
			sb.WriteByte('\v')
			i += 2
		case 'x', 'u', 'U':
			n := map[byte]int{'x': 2, 'u': 4, 'U': 8}[e]
			if i+2+n > len(body) {
				return "", false
			}
			v, err := strconv.ParseUint(body[i+2:i+2+n], 16, 32)
			if err != nil || v > 0x10ffff {
				return "", false
			}
			sb.WriteRune(rune(v))
			i += 2 + n
		case '0', '1', '2', '3', '4', '5', '6', '7':
			j := i + 1
			for j < len(body) && j < i+4 && body[j] >= '0' && body[j] <= '7' {
				j++
			}
			v, _ := strconv.ParseUint(body[i+1:j], 8, 32)
			sb.WriteRune(rune(v))
			i = j
		default:
			sb.WriteByte('\\')
			i++
		}
	}
	return sb.String(), true
}
