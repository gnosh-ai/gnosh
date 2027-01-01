package prompt

import (
	"strings"
	"testing"
)

// The way back the frame line gives is from the todo the session took up
// last inside another: the topmost frame, above the first, that is not
// under the frame below it (spec/DECISIONS.md item 525). The line names it,
// and a word to go back there is no work the message's own todo would stand
// for; with nothing taken up the line reads as it did (the golden file holds
// it word for word), and the reminder of mem, which takes the line's first
// sentences, does not name the way back.
func TestTheFrameLineGivesTheWayBack(t *testing.T) {
	stack := func(ids ...string) []Frame {
		out := make([]Frame, len(ids))
		for i, id := range ids {
			out[i] = Frame{ID: id, Purpose: "the words of " + id}
		}
		return out
	}
	for _, c := range []struct {
		ids  []string
		want int
	}{
		{nil, -1},
		{[]string{"a"}, -1},
		{[]string{"a", "a/b", "a/b/c"}, -1},
		{[]string{"a/b", "a/b/c"}, -1}, // entered by name from the root
		{[]string{"a", "a/b", "x"}, 2},
		{[]string{"a", "a/b", "x", "x/y"}, 2},
		{[]string{"a", "a/b", "x", "x/y", "z"}, 4},
		{[]string{"a", "a/b", "a/c"}, 2}, // another todo of the same task
	} {
		if got := WayBack(stack(c.ids...)); got != c.want {
			t.Errorf("WayBack(%v) = %d, want %d", c.ids, got, c.want)
		}
	}

	s := Builtin()
	line := s.FrameLineFor(stack("a", "a/b", "x", "x/y"), nil, "asked-go-back")
	for _, piece := range []string{
		"You are in `x/y` \"the words of x/y\"",
		" If the user asks to go back to `a/b`: mem.Drop(\"x\", \"why\") if they give it up, else mem.Frame(\"x\").Leave(\"why\") to leave it open.",
		" A question answered in words, a go-ahead, a word to go back to `a/b` or a pause is no such work.",
	} {
		if !strings.Contains(line, piece) {
			t.Errorf("the frame line lacks %q:\n%s", piece, line)
		}
	}
	plain := s.FrameLineFor(stack("a", "a/b"), nil, "asked-go-back")
	if !strings.Contains(plain, " A question answered in words, a go-ahead or a pause is no such work.") || strings.Contains(plain, "go back") {
		t.Errorf("a frame line with nothing taken up names a way back:\n%s", plain)
	}
	if onStack := s.FrameLineFor(stack("a", "a/b", "x"), nil, "x"); strings.Contains(onStack, "a word to go back") || !strings.Contains(onStack, "If the user asks to go back to `a/b`") {
		t.Errorf("with the message's own todo on the stack, the line keeps the way back and drops the rest:\n%s", onStack)
	}
	if reminder := s.MemReminder(stack("a", "a/b", "x"), nil); strings.Contains(reminder, "go back") {
		t.Errorf("the reminder of mem names the way back:\n%s", reminder)
	}
}
