package term

import (
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/term/vtest"
)

// underlinedOn is the text of the cells of a row that are shown underlined.
func underlinedOn(scr *vtest.Screen, row, cols int) string {
	var b strings.Builder
	for col := range cols {
		if c := scr.Cell(row, col); c.Attr.Underline {
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

// A mark is drawn over a line's own styles, which go on after it as they
// were, and nothing of it is left at the line's end.
func TestWithMarks(t *testing.T) {
	const on = "\x1b[4m"
	for _, tt := range []struct {
		line  string
		marks []Mark
		want  string
	}{
		{"one two three", []Mark{{4, 7, on}}, "one \x1b[4mtwo\x1b[m three"},
		{"one two three", []Mark{{0, 3, on}, {8, 13, on}}, "\x1b[4mone\x1b[m two \x1b[4mthree\x1b[m"},
		{"\x1b[32mgreen\x1b[m and", []Mark{{2, 7, on}}, "\x1b[32mgr\x1b[4meen a\x1b[mnd"},
		{"\x1b[32mgreen\x1b[m", []Mark{{1, 3, on}}, "\x1b[32mg\x1b[4mre\x1b[m\x1b[32men\x1b[m"},
		{"\x1b[1m\x1b[32mgreen\x1b[m", []Mark{{0, 5, on}}, "\x1b[1m\x1b[32m\x1b[4mgreen\x1b[m"},
		{"ab", []Mark{{0, 1, on}, {1, 2, "\x1b[7m"}}, "\x1b[4ma\x1b[m\x1b[7mb\x1b[m"},
		{"日本語", []Mark{{3, 6, on}}, "日\x1b[4m本\x1b[m語"},
	} {
		got := withMarks(tt.line, tt.marks)
		// What counts is what a terminal shows.
		a, b := vtest.New(20, 1), vtest.New(20, 1)
		a.WriteString(got)
		b.WriteString(tt.want)
		for col := range 20 {
			if a.Cell(0, col) != b.Cell(0, col) {
				t.Errorf("withMarks(%q, %v) = %q, want what %q shows", tt.line, tt.marks, got, tt.want)
				break
			}
		}
		a.WriteString("x")
		if c := a.Cell(0, func() int { _, col := a.Cursor(); return col - 1 }()); c.Attr != (vtest.Attr{}) {
			t.Errorf("withMarks(%q, %v) = %q leaves a style on", tt.line, tt.marks, got)
		}
	}
}

// SetMarks marks lines of a view: each line it shows is asked for whenever it
// is drawn, so the marks are where they belong after the view scrolled, grew
// or took another size, and go when there are none.
func TestPanelMarks(t *testing.T) {
	scr := vtest.New(20, 5)
	p, err := OpenView(scr, 20, 5, vtest.Width, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	lines := []string{"a word", "none", "two words", "word word", "end", "a last word"}
	p.SetLines(lines...)
	p.SetLive([]string{"bar"}, 0, 1)
	find := func(line int) (out []Mark) {
		for at := 0; ; {
			i := strings.Index(lines[line][at:], "word")
			if i < 0 {
				return out
			}
			out = append(out, Mark{at + i, at + i + 4, "\x1b[4m"})
			at += i + 4
		}
	}
	shows := func(when string, want ...string) {
		t.Helper()
		var got []string
		_, rows := scr.Size()
		for row := range rows {
			got = append(got, underlinedOn(scr, row, 20))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s the rows show %q marked, want %q\n%s", when, got, want, strings.Join(scr.Lines(), "\n"))
		}
	}
	shows("before there are marks", "", "", "", "", "")
	p.SetMarks(find)
	shows("at the end", "word", "wordword", "", "word", "")
	p.ScrollTo(0)
	shows("at the top", "word", "", "word", "", "")
	lines = append(lines, "one more word")
	p.SetLines(lines...)
	shows("after it grew", "word", "", "word", "", "")
	p.Scroll(-10)
	shows("at its new end", "wordword", "", "word", "word", "")
	// A selection over a mark is seen as a selection, and the mark is there
	// again after.
	p.Select(5, 0, 5, 20)
	if got := reversed(scr, 2, 20); got != "a last word" {
		t.Errorf("a selection over a mark shows %q", got)
	}
	p.ClearSelection()
	shows("after a selection", "wordword", "", "word", "word", "")
	scr.Resize(12, 4)
	p.Resize(12, 4)
	shows("in a smaller terminal, which cuts a line", "", "word", "wor", "")
	p.SetMarks(nil)
	shows("after the marks went", "", "", "", "")
}
