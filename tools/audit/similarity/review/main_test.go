package main

import (
	"reflect"
	"testing"
)

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		want  string
		lines []string
	}{
		{"list or table", []string{`	"a",`, `	"b",`, `}`}},
		{"test scaffold", []string{"func TestX(t *testing.T) {", `	t.Run("x", func(t *testing.T) {`, "	x := 1", "	y := 2"}},
		{"locked accessor", []string{"	mu.Lock()", "	defer mu.Unlock()", "	return x.y"}},
		{"error plumbing", []string{"	x, err := f()", "	if err != nil {", "		return nil, err"}},
		{"struct fields", []string{"	Name string `json:\"name\"`", "	Age int `json:\"age\"`"}},
		// \w is Python's: a letter outside ASCII is a word character.
		{"struct fields", []string{"	Na\U000000efve string `json:\"x\"`"}},
		{"short function", []string{"func (s *S) Name() string { return s.name }", "func (s *S) Age() int { return s.age }"}},
		{"other", []string{"	x := compute()", "	y = x * 2"}},
		// "err" ends a word for the error rule only where a word ends.
		{"other", []string{"	return errs"}},
		{"error plumbing", []string{"	return fooerr"}},
		{"other", []string{"// a comment", "", "}"}},
	} {
		if got := classify(c.lines); got != c.want {
			t.Errorf("classify(%q) = %q, want %q", c.lines, got, c.want)
		}
	}
}

func TestPySlice(t *testing.T) {
	s := []string{"a", "b", "c"}
	for _, c := range []struct {
		i, j int
		want []string
	}{{0, 2, []string{"a", "b"}}, {1, 9, []string{"b", "c"}}, {-1, 3, []string{"c"}}, {2, 1, nil}, {5, 9, nil}} {
		if got := pySlice(s, c.i, c.j); !reflect.DeepEqual(got, c.want) {
			t.Errorf("pySlice(%d, %d) = %q", c.i, c.j, got)
		}
	}
}

func TestMostCommon(t *testing.T) {
	c := newCounter()
	for _, k := range []string{"b", "a", "a", "c", "b", "d"} {
		c.add(k)
	}
	if got := c.mostCommon(-1); !reflect.DeepEqual(got, []string{"b", "a", "c", "d"}) {
		t.Errorf("most_common = %q", got)
	}
	if got := c.mostCommon(2); !reflect.DeepEqual(got, []string{"b", "a"}) {
		t.Errorf("most_common(2) = %q", got)
	}
}
