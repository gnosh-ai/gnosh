package main

import (
	"reflect"
	"testing"
)

func TestCountWord(t *testing.T) {
	// The brand words are counted as Python's re counted them with
	// IGNORECASE and no letter on either side: the Kelvin sign is a k, the
	// long s an s, and a dotted capital I an i.
	text := "Crush and crushing and xcrush CRUSH. \U0000212aLASH cru\U0000017fh lip gloss term\U00000130"
	for word, want := range map[string]int{"crush": 3, "klash": 1, "lip gloss": 1, "termai": 0, "termi": 1} {
		if got := countWord(folded(text), word); got != want {
			t.Errorf("countWord(%q) = %d, want %d", word, got, want)
		}
	}
	if !namesCharm("x CHARM y") || namesCharm("char m") {
		t.Errorf("namesCharm")
	}
}

func TestExported(t *testing.T) {
	lines := []string{
		"package x",
		"func Alpha() {}",
		"func (r *T) Beta() {}",
		"func (r *T) gamma() {}",
		"type Delta struct{}",
		"const (",
		"\tEpsilon = 1",
		"\tzeta = 2",
		")",
		"var Eta = 3",
		"var theta = 4",
	}
	got := exported(lines)
	want := map[string]bool{"Alpha": true, "Beta": true, "Delta": true, "Epsilon": true, "Eta": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("exported = %v", got)
	}
}

func TestDirname(t *testing.T) {
	for in, want := range map[string]string{"a/b/c.go": "a/b", "c.go": "", "/c": "/", "a//b": "a"} {
		if got := dirname(in); got != want {
			t.Errorf("dirname(%q) = %q, want %q", in, got, want)
		}
	}
}
