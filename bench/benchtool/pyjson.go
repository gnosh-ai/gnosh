package main

// JSON as the bench's Python scripts read and wrote it, which this program
// replaced (bench/README.md, "What changed since the earlier bench").
//
// Three things of theirs are kept, so that the numbers and the files of a
// run made by this program are those a run made by the scripts had:
//
//   - An object keeps its keys in the order they came, as a Python dict
//     does, and a key set again keeps its place (obj).
//   - Text is written as Python's json.dumps writes it: ", " between items
//     and ": " after a key, non-ASCII as \u escapes unless asked not to,
//     a float as Python's repr gives it (1.0, 1e-05, 1e+16). The proxy's
//     "chars" are the length of the request's messages written so, and the
//     scripted model of the dry run counts a quarter of the bytes it is
//     sent as prompt tokens.
//   - A length is a number of characters (code points), as Python's len()
//     of a str is, and a slice of text is so many characters.
//
// A decoded value is one of: nil, bool, int64, bigInt, float64, string,
// []any or *obj.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// obj is a JSON object that keeps its keys in order.
type obj struct {
	keys []string
	vals map[string]any
}

func newObj() *obj { return &obj{vals: map[string]any{}} }

// kv builds an object from keys and values in turn: kv("a", 1, "b", 2).
func kv(pairs ...any) *obj {
	o := newObj()
	for i := 0; i+1 < len(pairs); i += 2 {
		o.set(pairs[i].(string), pairs[i+1])
	}
	return o
}

func (o *obj) get(k string) any {
	if o == nil {
		return nil
	}
	return o.vals[k]
}

func (o *obj) lookup(k string) (any, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := o.vals[k]
	return v, ok
}

func (o *obj) has(k string) bool {
	_, ok := o.lookup(k)
	return ok
}

// set gives k the value v: in its place if it is there, at the end if not.
func (o *obj) set(k string, v any) *obj {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
	return o
}

// del removes k.
func (o *obj) del(k string) *obj {
	if _, ok := o.vals[k]; ok {
		delete(o.vals, k)
		o.keys = slices.DeleteFunc(o.keys, func(x string) bool { return x == k })
	}
	return o
}

// update sets every key of p, in p's order, as Python's dict.update does.
func (o *obj) update(p *obj) {
	if p == nil {
		return
	}
	for _, k := range p.keys {
		o.set(k, p.vals[k])
	}
}

func (o *obj) len() int {
	if o == nil {
		return 0
	}
	return len(o.keys)
}

// bigInt is an integer too large for an int64, kept as it was written.
type bigInt string

// parseJSON reads one JSON value, and nothing but space after it.
func parseJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("more than one JSON value")
	}
	return v, nil
}

// parseObj reads one JSON object.
func parseObj(data []byte) (*obj, error) {
	v, err := parseJSON(data)
	if err != nil {
		return nil, err
	}
	o, ok := v.(*obj)
	if !ok {
		return nil, errors.New("not a JSON object")
	}
	return o, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := t.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := newObj()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, ok := kt.(string)
				if !ok {
					return nil, fmt.Errorf("an object key that is not a string: %v", kt)
				}
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				o.set(k, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return o, nil
		case '[':
			l := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				l = append(l, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return l, nil
		}
		return nil, fmt.Errorf("unexpected %v", t)
	case json.Number:
		return number(string(t)), nil
	case string, bool, nil:
		return t, nil
	}
	return nil, fmt.Errorf("unexpected token %v", t)
}

// number is a JSON number as Python reads it: an int when it has no
// fraction and no exponent, a float when it has either.
func number(lit string) any {
	if strings.ContainsAny(lit, ".eE") {
		f, _ := strconv.ParseFloat(lit, 64) // out of range: ±Inf, as Python's float() gives
		return f
	}
	if i, err := strconv.ParseInt(lit, 10, 64); err == nil {
		return i
	}
	return bigInt(lit)
}

// encoder writes JSON as Python's json.dumps does with the same options.
type encoder struct {
	ascii    bool   // ensure_ascii
	indent   int    // indent, or -1 for none
	itemSep  string // separators
	keySep   string
	sortKeys bool
}

var (
	// json.dumps(v)
	pyDumps = encoder{ascii: true, indent: -1, itemSep: ", ", keySep: ": "}
	// json.dumps(v, ensure_ascii=False)
	pyDumpsText = encoder{indent: -1, itemSep: ", ", keySep: ": "}
	// json.dumps(v, separators=(",", ":"))
	pyCompact = encoder{ascii: true, indent: -1, itemSep: ",", keySep: ":"}
	// json.dumps(v, sort_keys=True)
	pySorted = encoder{ascii: true, indent: -1, itemSep: ", ", keySep: ": ", sortKeys: true}
	// json.dump(v, f, ensure_ascii=False, indent=1)
	pyIndentText = encoder{indent: 1, itemSep: ",", keySep: ": "}
	// json.dump(v, f, indent=1)
	pyIndent = encoder{ascii: true, indent: 1, itemSep: ",", keySep: ": "}
)

func (e encoder) dumps(v any) string {
	var b strings.Builder
	e.write(&b, v, 0)
	return b.String()
}

func (e encoder) newline(b *strings.Builder, depth int) {
	if e.indent >= 0 {
		b.WriteByte('\n')
		b.WriteString(strings.Repeat(" ", e.indent*depth))
	}
}

func (e encoder) write(b *strings.Builder, v any, depth int) {
	switch v := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if v {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case int:
		b.WriteString(strconv.Itoa(v))
	case int64:
		b.WriteString(strconv.FormatInt(v, 10))
	case bigInt:
		b.WriteString(string(v))
	case float64:
		b.WriteString(floatJSON(v))
	case pnum:
		e.write(b, v.val(), depth)
	case string:
		e.writeString(b, v)
	case []string:
		l := make([]any, len(v))
		for i, s := range v {
			l[i] = s
		}
		e.write(b, l, depth)
	case []any:
		if len(v) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteByte('[')
		for i, x := range v {
			if i > 0 {
				b.WriteString(e.itemSep)
			}
			e.newline(b, depth+1)
			e.write(b, x, depth+1)
		}
		e.newline(b, depth)
		b.WriteByte(']')
	case *obj:
		if v.len() == 0 {
			b.WriteString("{}")
			return
		}
		keys := v.keys
		if e.sortKeys {
			keys = append([]string(nil), keys...)
			sort.Strings(keys)
		}
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteString(e.itemSep)
			}
			e.newline(b, depth+1)
			e.writeString(b, k)
			b.WriteString(e.keySep)
			e.write(b, v.vals[k], depth+1)
		}
		e.newline(b, depth)
		b.WriteByte('}')
	default:
		panic(fmt.Sprintf("benchtool: no JSON for %T", v))
	}
}

func (e encoder) writeString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			switch {
			case r < 0x20:
				fmt.Fprintf(b, `\u%04x`, r)
			case e.ascii && r > 0x7e:
				if r > 0xffff {
					r1, r2 := utf16.EncodeRune(r)
					fmt.Fprintf(b, `\u%04x\u%04x`, r1, r2)
				} else {
					fmt.Fprintf(b, `\u%04x`, r)
				}
			default:
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

// floatJSON is a float as json.dumps writes it.
func floatJSON(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	return floatRepr(f)
}

// floatRepr is Python's repr of a float: the shortest digits that read
// back as the same float, written out in full from 1e-4 up to 1e16 and
// with an exponent outside that, with ".0" when it is whole.
func floatRepr(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	s := strconv.FormatFloat(f, 'e', -1, 64)
	sign := ""
	if s[0] == '-' {
		sign, s = "-", s[1:]
	}
	mant, exps, _ := strings.Cut(s, "e")
	exp, _ := strconv.Atoi(exps)
	digits := strings.Replace(mant, ".", "", 1)
	point := exp + 1 // the value is 0.<digits> times ten to point
	switch {
	case point <= -4 || point > 16:
		out := digits[:1]
		if len(digits) > 1 {
			out += "." + digits[1:]
		}
		es := "+"
		if exp < 0 {
			es, exp = "-", -exp
		}
		return sign + out + "e" + es + fmt.Sprintf("%02d", exp)
	case point <= 0:
		return sign + "0." + strings.Repeat("0", -point) + digits
	case point < len(digits):
		return sign + digits[:point] + "." + digits[point:]
	}
	return sign + digits + strings.Repeat("0", point-len(digits)) + ".0"
}

// round1 is Python's round(f, 1): f to one decimal, rounded as it is
// exactly, half to even.
func round1(f float64) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'f', 1, 64), 64)
	return r
}

// roundInt is Python's round() of a number: a whole number, half to even.
func roundInt(n pnum) int64 {
	if !n.float {
		return n.i
	}
	return int64(math.RoundToEven(n.f))
}

// pyStr is Python's str() of a value.
func pyStr(v any) string {
	switch v := v.(type) {
	case nil:
		return "None"
	case bool:
		if v {
			return "True"
		}
		return "False"
	case string:
		return v
	case float64:
		return floatRepr(v)
	case pnum:
		return pyStr(v.val())
	case int, int64, bigInt:
		return fmt.Sprint(v)
	}
	return pyRepr(v)
}

// pyRepr is Python's repr() of a value.
func pyRepr(v any) string {
	switch v := v.(type) {
	case string:
		return reprString(v)
	case []string:
		parts := make([]string, len(v))
		for i, s := range v {
			parts[i] = reprString(s)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case []any:
		parts := make([]string, len(v))
		for i, x := range v {
			parts[i] = pyRepr(x)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case *obj:
		parts := make([]string, 0, v.len())
		for _, k := range v.keys {
			parts = append(parts, reprString(k)+": "+pyRepr(v.vals[k]))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return pyStr(v)
}

// reprString is Python's repr() of a str.
func reprString(s string) string {
	quote := '\''
	if strings.ContainsRune(s, '\'') && !strings.ContainsRune(s, '"') {
		quote = '"'
	}
	var b strings.Builder
	b.WriteRune(quote)
	for _, r := range s {
		switch {
		case r == quote || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < 0x7f || unicode.IsPrint(r):
			b.WriteRune(r)
		case r <= 0xff:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r <= 0xffff:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
	}
	b.WriteRune(quote)
	return b.String()
}

// truthy is Python's bool() of a value.
func truthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case int64:
		return v != 0
	case int:
		return v != 0
	case bigInt:
		return true
	case float64:
		return v != 0
	case string:
		return v != ""
	case []any:
		return len(v) > 0
	case *obj:
		return v.len() > 0
	}
	return true
}

// or is Python's "a or b or ...": the first value that is true, or else
// the last.
func or(vs ...any) any {
	for _, v := range vs[:len(vs)-1] {
		if truthy(v) {
			return v
		}
	}
	return vs[len(vs)-1]
}

// pyLen is Python's len() of a str, list or dict, 0 for anything else.
func pyLen(v any) int {
	switch v := v.(type) {
	case string:
		return utf8.RuneCountInString(v)
	case []any:
		return len(v)
	case *obj:
		return v.len()
	}
	return 0
}

// head is s[:n] in Python: its first n characters.
func head(s string, n int) string {
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

// chars is Python's len() of a str: its characters.
func chars(s string) int { return utf8.RuneCountInString(s) }

// pyEqual is Python's == between two decoded values: numbers by value
// (True is 1), lists in order, objects whatever their order.
func pyEqual(a, b any) bool {
	if x, ok := num(a); ok {
		if y, ok := num(b); ok {
			return x.cmp(y) == 0
		}
		return false
	}
	switch a := a.(type) {
	case nil:
		return b == nil
	case string:
		s, ok := b.(string)
		return ok && a == s
	case []any:
		l, ok := b.([]any)
		if !ok || len(l) != len(a) {
			return false
		}
		for i := range a {
			if !pyEqual(a[i], l[i]) {
				return false
			}
		}
		return true
	case *obj:
		o, ok := b.(*obj)
		if !ok || o.len() != a.len() {
			return false
		}
		for _, k := range a.keys {
			v, ok := o.lookup(k)
			if !ok || !pyEqual(a.vals[k], v) {
				return false
			}
		}
		return true
	}
	return false
}

// pnum is a Python number: an int, or a float once a float is in it.
type pnum struct {
	i     int64
	f     float64
	float bool
}

func intNum(i int64) pnum { return pnum{i: i} }

// num is v as a number: an int, a float or a bool (True is 1).
func num(v any) (pnum, bool) {
	switch v := v.(type) {
	case bool:
		if v {
			return pnum{i: 1}, true
		}
		return pnum{}, true
	case int:
		return pnum{i: int64(v)}, true
	case int64:
		return pnum{i: v}, true
	case float64:
		return pnum{f: v, float: true}, true
	case bigInt:
		f, _ := strconv.ParseFloat(string(v), 64)
		return pnum{f: f, float: true}, true
	case pnum:
		return v, true
	}
	return pnum{}, false
}

// numOr0 is Python's "v or 0" for a number: v when it is a number and not
// zero, the whole number 0 when it is false (0, 0.0, None) or no number.
func numOr0(v any) pnum {
	if !truthy(v) {
		return pnum{}
	}
	n, _ := num(v)
	return n
}

func (a pnum) fl() float64 {
	if a.float {
		return a.f
	}
	return float64(a.i)
}

func (a pnum) val() any {
	if a.float {
		return a.f
	}
	return a.i
}

func (a pnum) add(b pnum) pnum {
	if a.float || b.float {
		return pnum{f: a.fl() + b.fl(), float: true}
	}
	return pnum{i: a.i + b.i}
}

func (a pnum) sub(b pnum) pnum {
	if a.float || b.float {
		return pnum{f: a.fl() - b.fl(), float: true}
	}
	return pnum{i: a.i - b.i}
}

func (a pnum) cmp(b pnum) int {
	if !a.float && !b.float {
		switch {
		case a.i < b.i:
			return -1
		case a.i > b.i:
			return 1
		}
		return 0
	}
	x, y := a.fl(), b.fl()
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// median is Python's statistics.median: the middle value, or the mean of
// the two in the middle (a float). ok is false for no values.
func median(xs []pnum) (m pnum, ok bool) {
	if len(xs) == 0 {
		return pnum{}, false
	}
	s := append([]pnum(nil), xs...)
	sort.SliceStable(s, func(i, j int) bool { return s[i].cmp(s[j]) < 0 })
	n := len(s)
	if n%2 == 1 {
		return s[n/2], true
	}
	a, b := s[n/2-1], s[n/2]
	if !a.float && !b.float {
		return pnum{f: float64(a.i+b.i) / 2, float: true}, true
	}
	return pnum{f: (a.fl() + b.fl()) / 2, float: true}, true
}

// counter counts keys and keeps the order each was first counted in, as
// Python's collections.Counter does.
type counter struct {
	keys []string
	n    map[string]int64
}

func newCounter() *counter { return &counter{n: map[string]int64{}} }

func (c *counter) add(k string, n int64) {
	if _, ok := c.n[k]; !ok {
		c.keys = append(c.keys, k)
	}
	c.n[k] += n
}

func (c *counter) total() int64 {
	var t int64
	for _, k := range c.keys {
		t += c.n[k]
	}
	return t
}

// mostCommon is Counter.most_common(): the most counted first, keys
// counted alike in the order they were first counted.
func (c *counter) mostCommon() []string {
	keys := append([]string(nil), c.keys...)
	sort.SliceStable(keys, func(i, j int) bool { return c.n[keys[i]] > c.n[keys[j]] })
	return keys
}

// obj is the counts as an object, the most counted first.
func (c *counter) obj() *obj {
	o := newObj()
	for _, k := range c.mostCommon() {
		o.set(k, c.n[k])
	}
	return o
}

// setKey is the key two values share when Python's set would hold them as
// one: numbers by value, everything else by its JSON.
func setKey(v any) string {
	if n, ok := num(v); ok {
		if n.float && n.f == math.Trunc(n.f) && math.Abs(n.f) < 1<<62 {
			return "n:" + strconv.FormatInt(int64(n.f), 10)
		}
		if n.float {
			return "f:" + floatRepr(n.f)
		}
		return "n:" + strconv.FormatInt(n.i, 10)
	}
	if s, ok := v.(string); ok {
		return "s:" + s
	}
	return "j:" + pySorted.dumps(v)
}

// distinct is Python's set() of the values, in the order first seen.
func distinct(vs []any) []any {
	seen := map[string]bool{}
	var out []any
	for _, v := range vs {
		k := setKey(v)
		if !seen[k] {
			seen[k] = true
			out = append(out, v)
		}
	}
	return out
}

// pySort sorts values as Python's sorted() does for values of one kind:
// numbers by value, strings by code point. Values of different kinds,
// which Python refuses to sort, go None first, then numbers, then strings,
// then the rest by their JSON.
func pySort(vs []any) []any {
	rank := func(v any) int {
		if v == nil {
			return 0
		}
		if _, ok := num(v); ok {
			return 1
		}
		if _, ok := v.(string); ok {
			return 2
		}
		return 3
	}
	out := append([]any(nil), vs...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		ra, rb := rank(a), rank(b)
		if ra != rb {
			return ra < rb
		}
		switch ra {
		case 1:
			x, _ := num(a)
			y, _ := num(b)
			return x.cmp(y) < 0
		case 2:
			return a.(string) < b.(string)
		case 3:
			return pySorted.dumps(a) < pySorted.dumps(b)
		}
		return false
	})
	return out
}

// sortByStr is sorted(values, key=str).
func sortByStr(vs []any) []any {
	out := append([]any(nil), vs...)
	sort.SliceStable(out, func(i, j int) bool { return pyStr(out[i]) < pyStr(out[j]) })
	return out
}

// asObj is v when it is an object, an empty object when it is not.
func asObj(v any) *obj {
	if o, ok := v.(*obj); ok {
		return o
	}
	return newObj()
}

// asList is v when it is a list, nil when it is not.
func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// asString is v when it is a string, "" when it is not.
func asString(v any) string {
	s, _ := v.(string)
	return s
}
