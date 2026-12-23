package markdown

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/text"
)

// said is the text the runs are of: each cut out of its line, and joined to
// the one before it as it says.
func said(t *testing.T, lines []string, runs []text.Run) string {
	t.Helper()
	var b strings.Builder
	for i, r := range runs {
		if r.Line < 0 || r.Line >= len(lines) {
			t.Fatalf("run %d is on line %d of %d", i, r.Line, len(lines))
		}
		if i > 0 {
			b.WriteString([]string{text.JoinLine: "\n", text.JoinSpace: " ", text.JoinNone: ""}[r.Join])
		}
		cell := 0
		for rest := text.Strip(lines[r.Line]); rest != ""; {
			cl, w, after := text.Metrics{}.NextGrapheme(rest)
			if cell >= r.From && (r.To == 0 || cell < r.To) {
				b.WriteString(cl)
			}
			cell, rest = cell+w, after
		}
	}
	return b.String()
}

// sources are the texts the renderer is tested with: the golden files, and
// the samples of the streaming tests.
func sources(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("testdata/golden/*.md")
	if err != nil || len(files) == 0 {
		t.Fatalf("no golden files: %v", err)
	}
	all := slices.Clone(samples)
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, string(src))
	}
	return all
}

// RenderRuns draws the very lines Render does, and what its runs say is the
// same however narrow the lines are: no word is cut in two, none lost, and
// none run into the next. (But for a table, which a narrow terminal shows as
// a list with the head of each column before each cell, and for the numbers of
// lists nested deeper than a line has room for.)
func TestRenderRuns(t *testing.T) {
	for _, src := range sources(t) {
		for _, opts := range []Options{{}, {Profile: text.TrueColor, Hyperlinks: true}} {
			var wide []string
			for _, width := range []int{200, 80, 48, 24} {
				opts.Width = width
				lines, runs := RenderRuns(src, opts)
				if want := Render(src, opts); !slices.Equal(lines, want) {
					t.Fatalf("at width %d RenderRuns(%q) draws\n%q\nand Render\n%q", width, src, lines, want)
				}
				words := strings.Fields(said(t, lines, runs))
				if wide == nil {
					wide = words
				}
				if deep := strings.Repeat("1. ", 40); !strings.Contains(src, deep) && !strings.Contains(src, "|") && !slices.Equal(words, wide) {
					t.Errorf("at width %d the runs of %q say\n%q\nand at width 200\n%q", width, src, words, wide)
				}
			}
		}
	}
}

// What a run is of: a phrase is whole over a wrapped line and inside a cell
// of a table, a list item has its number, and what is only drawn (marks,
// margins, rules) is in none.
func TestRunsSay(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		width     int
		want      string
	}{
		{"a paragraph", "the save point is read again after each cut\n", 16, "the save point is read again after each cut"},
		{"two of them", "one two three\n\nfour\n", 8, "one two three\nfour"},
		{"a word longer than the line", "a supercalifragilistic word\n", 10, "a supercalifragilistic word"},
		{"marks", "> quoted words here\n\n- an item of two lines\n\n---\n", 12, "quoted words here\nan item of two lines"},
		{"numbers", "1. first\n2. second\n", 40, "1. first\n2. second"},
		{"a heading", "## The save point\n", 40, "## The save point"},
		{"code", "```go\nfmt.Println(\"a long line of code\")\n\nreturn\n```\n", 16, "fmt.Println(\"a long line of code\")\n\nreturn"},
		{"a table", "| what | where |\n|---|---|\n| the save point of a chat | here |\n| | alone |\n", 24, "what\nwhere\nthe save point of a chat\nhere\nalone"},
		{"a table, right", "| what | where |\n|--:|:-:|\n| the save point of a chat | here |\n", 24, "what\nwhere\nthe save point of a chat\nhere"},
	} {
		lines, runs := RenderRuns(tt.src, Options{Width: tt.width})
		if got := said(t, lines, runs); got != tt.want {
			t.Errorf("%s: the runs say\n%q\nwant\n%q\nof\n%s", tt.name, got, tt.want, strings.Join(lines, "\n"))
		}
	}
}
