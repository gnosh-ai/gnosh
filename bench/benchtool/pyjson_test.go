package main

import (
	"math"
	"testing"
)

// What Python 3 writes for these, as its json, repr and round do.

func TestDumpsAsPython(t *testing.T) {
	v, err := parseJSON([]byte(`{"b": 1, "a": [1, 2.5, null, true, false], "c": "é\n\"\\\u0001\u007f😀 ", "d": {}, "e": [], "b": 2, "f": 1e2, "g": -0.0, "h": 12345678901234567890, "i": -0}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		enc  encoder
		want string
	}{
		{pyDumps, `{"b": 2, "a": [1, 2.5, null, true, false], "c": "` + u("00e9") + `\n\"\\` + u("0001") + u("007f") + u("d83d") + u("de00") + u("2028") + `", "d": {}, "e": [], "f": 100.0, "g": -0.0, "h": 12345678901234567890, "i": 0}`},
		{pyDumpsText, "{\"b\": 2, \"a\": [1, 2.5, null, true, false], \"c\": \"é\\n\\\"\\\\\\u0001\u007f😀 \", \"d\": {}, \"e\": [], \"f\": 100.0, \"g\": -0.0, \"h\": 12345678901234567890, \"i\": 0}"},
		{pyCompact, `{"b":2,"a":[1,2.5,null,true,false],"c":"` + u("00e9") + `\n\"\\` + u("0001") + u("007f") + u("d83d") + u("de00") + u("2028") + `","d":{},"e":[],"f":100.0,"g":-0.0,"h":12345678901234567890,"i":0}`},
		{pySorted, `{"a": [1, 2.5, null, true, false], "b": 2, "c": "` + u("00e9") + `\n\"\\` + u("0001") + u("007f") + u("d83d") + u("de00") + u("2028") + `", "d": {}, "e": [], "f": 100.0, "g": -0.0, "h": 12345678901234567890, "i": 0}`},
	} {
		if got := c.enc.dumps(v); got != c.want {
			t.Errorf("got  %s\nwant %s", got, c.want)
		}
	}
	got := pyIndent.dumps(kv("a", []any{int64(1), kv()}, "b", kv("c", nil)))
	want := "{\n \"a\": [\n  1,\n  {}\n ],\n \"b\": {\n  \"c\": null\n }\n}"
	if got != want {
		t.Errorf("indent=1: got %q, want %q", got, want)
	}
}

func TestFloatRepr(t *testing.T) {
	for _, c := range []struct {
		f    float64
		want string
	}{
		{0, "0.0"}, {math.Copysign(0, -1), "-0.0"}, {1, "1.0"}, {0.1, "0.1"}, {1.5, "1.5"},
		{100, "100.0"}, {123.456, "123.456"}, {0.0001, "0.0001"}, {0.00001, "1e-05"},
		{1e16, "1e+16"}, {9999999999999998, "9999999999999998.0"}, {1.5e16, "1.5e+16"},
		{1765546800.1234567, "1765546800.1234567"}, {1.2345678901234568e+18, "1.2345678901234568e+18"},
		{1e100, "1e+100"}, {5e-324, "5e-324"}, {-2.5e-7, "-2.5e-07"}, {2.0 / 3, "0.6666666666666666"},
		{math.Inf(1), "inf"}, {math.NaN(), "nan"},
	} {
		if got := floatRepr(c.f); got != c.want {
			t.Errorf("floatRepr(%v) = %s, want %s", c.f, got, c.want)
		}
	}
	if got := floatJSON(math.Inf(-1)); got != "-Infinity" {
		t.Errorf("floatJSON(-inf) = %s", got)
	}
}

func TestRound(t *testing.T) {
	for _, c := range []struct{ f, want float64 }{
		{12.25, 12.2}, {0.05, 0.1}, {0.15, 0.1}, {0.25, 0.2}, {2.675, 2.7}, {-1.25, -1.2}, {123.864197532, 123.9},
	} {
		if got := round1(c.f); got != c.want {
			t.Errorf("round1(%v) = %v, want %v", c.f, got, c.want)
		}
	}
	for _, c := range []struct {
		f    float64
		want int64
	}{{0.5, 0}, {1.5, 2}, {2.5, 2}, {-0.5, 0}, {2.675, 3}} {
		if got := roundInt(pnum{f: c.f, float: true}); got != c.want {
			t.Errorf("round(%v) = %d, want %d", c.f, got, c.want)
		}
	}
}

func TestRepr(t *testing.T) {
	for _, c := range []struct {
		v    any
		want string
	}{
		{"abc", `'abc'`}, {"it's", `"it's"`}, {`a"b'c`, `'a"b\'c'`}, {"a\nb\tc\\", `'a\nb\tc\\'`},
		{string([]rune{0, 0x7f, 0x85, 0xa0, 0xe9, 0x200b, 0x1f600, 0xe0001}), `'\x00\x7f\x85\xa0` + string(rune(0xe9)) + u("200b") + string(rune(0x1f600)) + `\U000e0001'`},
		{nil, "None"}, {true, "True"}, {1.0, "1.0"}, {int64(3), "3"},
		{kv("message", "x", "code", int64(400), "ok", false, "n", nil), `{'message': 'x', 'code': 400, 'ok': False, 'n': None}`},
		{[]any{"a", 1.5, []any{}}, `['a', 1.5, []]`},
	} {
		if got := pyRepr(c.v); got != c.want {
			t.Errorf("repr(%v) = %s, want %s", c.v, got, c.want)
		}
	}
	if got := pyStr("plain"); got != "plain" {
		t.Errorf("str of a str: %s", got)
	}
}

func TestMedianAndNumbers(t *testing.T) {
	m, _ := median([]pnum{intNum(3), intNum(1), intNum(2)})
	if pyStr(m) != "2" {
		t.Errorf("median of 1 2 3 = %s", pyStr(m))
	}
	m, _ = median([]pnum{intNum(1), intNum(3)})
	if pyStr(m) != "2.0" {
		t.Errorf("median of 1 3 = %s", pyStr(m))
	}
	m, _ = median([]pnum{intNum(10), intNum(13)})
	if pyStr(m) != "11.5" {
		t.Errorf("median of 10 13 = %s", pyStr(m))
	}
	if _, ok := median(nil); ok {
		t.Error("a median of nothing")
	}
	if !pyEqual(int64(1), 1.0) || !pyEqual(true, int64(1)) || pyEqual("1", int64(1)) {
		t.Error("numbers compare by value, and only with numbers")
	}
	if !pyEqual(kv("a", int64(1), "b", int64(2)), kv("b", 2.0, "a", true)) {
		t.Error("objects compare whatever their order")
	}
	if numOr0(0.0).float || numOr0(nil).float || !numOr0(0.5).float {
		t.Error("v or 0")
	}
	if or(nil, "", int64(0), nil) != nil || or(nil, "x", "y") != "x" {
		t.Error("or")
	}
	if head("aé😀b", 3) != "aé😀" || head("ab", 5) != "ab" || slice("aé😀bcd", 2, 4) != "😀b" {
		t.Error("characters, not bytes")
	}
}

func TestMemVerbs(t *testing.T) {
	code := "mem.Todo(\"a\").Push()\nmem.Fact (\"x\")\nxmem.Pop(\"no\")\n_mem.Next()\nmem.Show()\n(mem.Next\t())\némem.Drop()\nmem.lower()\nmem.Pop ()\nmem.Pop.X()"
	got := memVerbs(code)
	want := []string{"Todo", "Fact", "Show", "Next", "Pop"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// u is a JSON escape of a code unit: u("00e9") is the six characters of the
// escape of é.
func u(hex string) string { return "\\" + "u" + hex }
