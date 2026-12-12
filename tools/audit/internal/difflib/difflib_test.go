package difflib

import (
	"strings"
	"testing"
)

func chars(s string) []string { return strings.Split(s, "") }

func TestDocumentedExamples(t *testing.T) {
	// The examples of Python's difflib documentation.
	m := New(nil, chars("abxcd"), chars("abcd"), true)
	want := []Match{{0, 0, 2}, {3, 2, 2}, {5, 4, 0}}
	got := m.MatchingBlocks()
	if len(got) != len(want) {
		t.Fatalf("blocks = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("blocks = %v, want %v", got, want)
		}
	}
	if r := New(nil, chars("abcd"), chars("bcde"), true).Ratio(); r != 0.75 {
		t.Errorf("ratio = %v, want 0.75", r)
	}
	if x := New(nil, chars(" abcd"), chars("abcd abcd"), true).FindLongestMatch(0, 5, 0, 9); x != (Match{0, 4, 5}) {
		t.Errorf("find_longest_match = %v", x)
	}
	space := func(s string) bool { return s == " " }
	if x := New(space, chars(" abcd"), chars("abcd abcd"), true).FindLongestMatch(0, 5, 0, 9); x != (Match{1, 0, 4}) {
		t.Errorf("find_longest_match with junk = %v", x)
	}
	r := New(space, chars("private Thread currentThread;"), chars("private volatile Thread currentThread;"), true).Ratio()
	if s := round3(r); s != 0.866 {
		t.Errorf("ratio = %v (%v), want 0.866", r, s)
	}
}

func round3(x float64) float64 { return float64(int(x*1000+0.5)) / 1000 }

func TestAutoJunk(t *testing.T) {
	// An element of b that stands more than len(b)/100+1 times among 200 or
	// more is "popular" and matched only by extending a match next to it.
	a := []string{"x", "x"}
	b := append([]string{"y"}, strings.Split(strings.Repeat("x", 250), "")...)
	if got := New(nil, a, b, true).MatchingBlocks(); len(got) != 1 {
		t.Errorf("with autojunk: %v, want no match", got)
	}
	if got := New(nil, a, b, false).MatchingBlocks(); len(got) != 2 || got[0] != (Match{0, 1, 2}) {
		t.Errorf("without autojunk: %v", got)
	}
}

func TestEmpty(t *testing.T) {
	if r := New(nil, nil, nil, false).Ratio(); r != 1 {
		t.Errorf("ratio of two empty sequences = %v", r)
	}
	if got := New(nil, []string{"a"}, nil, false).MatchingBlocks(); len(got) != 1 || got[0] != (Match{1, 0, 0}) {
		t.Errorf("blocks = %v", got)
	}
}
