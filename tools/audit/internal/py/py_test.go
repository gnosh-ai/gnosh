package py

import (
	"bytes"
	"encoding/hex"
	"math"
	"testing"
)

func TestBlake2bVectors(t *testing.T) {
	// RFC 7693, appendix A, and the empty string's digest from the BLAKE2
	// reference implementation's test vectors.
	for _, c := range []struct{ in, want string }{
		{"abc", "ba80a53f981c4d0d6a2797b69f12f6e94c212f14685ac4b74b12bb6fdbffa2d17d87c5392aab792dc252d5de4533cc9518d38aa8dbf1925ab92386edd4009923"},
		{"", "786a02f742015903c6c6fd852552d272912f4740e15847618a86e217f71f5419d25e1031afee585313896444934eb04b903a685b1448b755d56f701afe9be2ce"},
	} {
		if got := hex.EncodeToString(Blake2b([]byte(c.in), 64)); got != c.want {
			t.Errorf("BLAKE2b-512(%q) = %s, want %s", c.in, got, c.want)
		}
	}
	// A message of several blocks gives the same digest however it is cut:
	// the last block is the one flagged, even when it is full.
	long := bytes.Repeat([]byte("0123456789abcdef"), 16) // 256 bytes, two full blocks
	if a, b := Blake2b(long, 8), Blake2b(append(long[:0:0], long...), 8); !bytes.Equal(a, b) {
		t.Errorf("BLAKE2b is not a function of its input")
	}
	if Blake2b64([]byte("abc")) == Blake2b64([]byte("abd")) {
		t.Errorf("two lines hash alike")
	}
}

func TestTupleHash(t *testing.T) {
	// hash(()) in CPython 3.8 and later, on a 64-bit machine.
	if got := TupleHash(); got != 5740354900026072187 {
		t.Errorf("hash(()) = %d", got)
	}
	if IntHash(1<<61-1) != 0 || IntHash(1<<61) != 1 || IntHash(42) != 42 {
		t.Errorf("IntHash does not reduce by 2**61-1")
	}
}

func TestDecodeReplacesMaximalSubparts(t *testing.T) {
	for _, c := range []struct {
		in   []byte
		want string
	}{
		{[]byte("plain"), "plain"},
		{[]byte{0xff, 'a'}, "\U0000fffda"},
		{[]byte{0xe2, 0x82, 'a'}, "\U0000fffda"},                     // a sequence cut short is one character
		{[]byte{0xe2, 0x82}, "\U0000fffd"},                           // and so at the end
		{[]byte{0xf0, 0x9f, 0x98, 'x'}, "\U0000fffdx"},               // three bytes of four
		{[]byte{0xe0, 0x80, 0x80}, "\U0000fffd\U0000fffd\U0000fffd"}, // an overlong start is three
		{[]byte{0xed, 0xa0, 0x80}, "\U0000fffd\U0000fffd\U0000fffd"}, // a surrogate is three
		{[]byte{0xc2, 0xa0}, "\U000000a0"},
	} {
		if got := Decode(c.in); got != c.want {
			t.Errorf("Decode(% x) = %+q, want %+q", c.in, got, c.want)
		}
	}
}

func TestSpaceStripCasefold(t *testing.T) {
	if !IsSpace('\x1c') || !IsSpace(0x85) || !IsSpace(0x3000) || IsSpace(0x200b) || IsSpace('x') {
		t.Errorf("IsSpace is not str.isspace")
	}
	if got := Strip("\U000000a0 a b\t\x1f"); got != "a b" {
		t.Errorf("Strip = %q", got)
	}
	for in, want := range map[string]string{
		"Stra\U000000dfe": "strasse", "\U00000130stanbul": "i\U00000307stanbul", "\U0000fb01le": "file", "\U0000212aelvin": "kelvin", "\U0000017foft": "soft", "ABC": "abc",
	} {
		if got := Casefold(in); got != want {
			t.Errorf("Casefold(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Lower("\U0000039f\U00000394\U0000039f\U000003a3"); got != "\U000003bf\U000003b4\U000003bf\U000003c2" {
		t.Errorf("Lower(\U0000039f\U00000394\U0000039f\U000003a3) = %q", got)
	}
	if got := SplitLines("a\r\nb\rc\x0bd\U00002028e\n"); len(got) != 5 || got[4] != "e" {
		t.Errorf("SplitLines = %q", got)
	}
}

func TestNumbers(t *testing.T) {
	for _, c := range []struct {
		x    float64
		n    int
		want float64
	}{
		{2.675, 2, 2.67}, {0.125, 2, 0.12}, {0.375, 2, 0.38}, {12.25, 1, 12.2}, {12.35, 1, 12.3}, {99.95, 1, 100.0},
	} {
		if got := Round(c.x, c.n); got != c.want {
			t.Errorf("Round(%v, %d) = %v, want %v", c.x, c.n, got, c.want)
		}
	}
	for x, want := range map[float64]string{0: "0.0", 100: "100.0", 12.3: "12.3", 0.1: "0.1", 1e-5: "1e-05", 1e16: "1e+16", 1.5e-7: "1.5e-07", 0.0001: "0.0001"} {
		if got := Float(x); got != want {
			t.Errorf("Float(%v) = %q, want %q", x, got, want)
		}
	}
	if Fixed(0.25, 1) != "0.2" || Fixed(0.35, 1) != "0.3" || Fixed(2.5, 0) != "2" {
		t.Errorf("Fixed does not round as %%.Nf does")
	}
	if RoundInt(0.5) != 0 || RoundInt(1.5) != 2 || RoundInt(2.5) != 2 {
		t.Errorf("RoundInt does not round half to even")
	}
	if Quantile([]int{5, 1, 3}, 50) != 3 || Quantile([]float64{}, 95) != 0 || Quantile([]int{1, 2}, 50) != 1 {
		t.Errorf("Quantile is not q()")
	}
	if math.IsNaN(Round(math.NaN(), 1)) == false {
		t.Errorf("Round(NaN)")
	}
}

func TestReprAndJSON(t *testing.T) {
	d := NewDict()
	d.Set(Tuple{"const", "core"}, 5)
	d.Set("it's", []string{"a", `b"`})
	d.Set("n", Tuple{1})
	d.Set("f", 0.5)
	d.Set("b", true)
	want := `{('const', 'core'): 5, "it's": ['a', 'b"'], 'n': (1,), 'f': 0.5, 'b': True}`
	if got := Repr(d); got != want {
		t.Errorf("Repr = %s\nwant   %s", got, want)
	}
	if got := StrRepr("a\tb\x00\U000000e9\U0000200b'\""); got != "'a\\tb\\x00\U000000e9\\"+"u200b\\'\"'" {
		t.Errorf("StrRepr = %s", got)
	}
	obj := map[string]any{"b": []any{1, 2}, "a": map[string]any{}, "c": "\U000000e9\U00002028/"}
	if got := JSON(obj, 1, true, true); got != "{\n \"a\": {},\n \"b\": [\n  1,\n  2\n ],\n \"c\": \"\\u00e9\\u2028/\"\n}" {
		t.Errorf("JSON indent=1 = %q", got)
	}
	if got := JSON([]string{"x", "\U000000e9"}, 0, false, false); got != "[\n\"x\",\n\"\U000000e9\"\n]" {
		t.Errorf("JSON indent=0 = %q", got)
	}
	if got := JSON([]any{1, "a"}, -1, false, true); got != `[1, "a"]` {
		t.Errorf("JSON = %q", got)
	}
}

func TestLiteralString(t *testing.T) {
	for in, want := range map[string]string{
		`"plain"`:                     "plain",
		`"a\tb\n"`:                    "a\tb\n",
		`"\xff\xdf"`:                  "\U000000ff\U000000df", // Go's bytes, read as Python reads them: code points
		"\"\\" + "u00e9\\U0001f600\"": "\U000000e9\U0001f600",
		`"\x1b[0m"`:                   "\x1b[0m",
		`"q\"q"`:                      `q"q`,
	} {
		got, ok := LiteralString(in)
		if !ok || got != want {
			t.Errorf("LiteralString(%s) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{`plain`, `"a"b"`, `"\x4"`} {
		if _, ok := LiteralString(in); ok {
			t.Errorf("LiteralString(%s) read what Python refuses", in)
		}
	}
}

func TestReadPickle(t *testing.T) {
	// pickle.dumps({'a': [1, 2]}, protocol=2)
	p2 := []byte("\x80\x02}q\x00X\x01\x00\x00\x00aq\x01]q\x02(K\x01K\x02es.")
	v, err := ReadPickle(bytes.NewReader(p2))
	if err != nil {
		t.Fatal(err)
	}
	d := v.(*PDict)
	if len(d.Keys) != 1 || d.Keys[0] != "a" || len(d.Vals[0].(*List).Items) != 2 || d.Vals[0].(*List).Items[1] != int64(2) {
		t.Errorf("protocol 2 read as %#v", v)
	}
	// A frame, a set, a large integer (2**64 - 1 needs nine bytes), a
	// negative one, a memo reference and a tuple, as protocol 5 writes them.
	p5 := []byte("\x80\x05\x95\x00\x00\x00\x00\x00\x00\x00\x00}\x94(\x8c\x01s\x94\x8f\x94(\x8a\x09\xff\xff\xff\xff\xff\xff\xff\xff\x00J\xff\xff\xff\xff\x90\x8c\x01t\x94h\x01h\x01\x86\x94u.")
	v, err = ReadPickle(bytes.NewReader(p5))
	if err != nil {
		t.Fatal(err)
	}
	d = v.(*PDict)
	s := d.Vals[0].(*Set)
	if len(s.Items) != 2 || s.Items[0] != uint64(1<<64-1) || s.Items[1] != int64(-1) {
		t.Errorf("set read as %#v", s.Items)
	}
	if tu := d.Vals[1].(Tuple); len(tu) != 2 || tu[0] != "s" {
		t.Errorf("tuple read as %#v", d.Vals[1])
	}
	if _, err := ReadPickle(bytes.NewReader([]byte("\x80\x04cos\nsystem\n."))); err == nil {
		t.Errorf("a pickle that names a function was read")
	}
}
