package term

import (
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/term/vtest"
)

// reversed is the text of the cells of a row that are shown reversed.
func reversed(scr *vtest.Screen, row, cols int) string {
	var b strings.Builder
	for col := 0; col < cols; col++ {
		if c := scr.Cell(row, col); c.Attr.Reverse {
			if c.Text == "" && c.Width != 0 {
				b.WriteByte(' ')
			}
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

// A panel keeps a selection of its own: Spot says which place a cell of
// the screen shows, Select marks what lies between two places, both
// included, and draws it reversed with its own colours left under the
// reversal, and Selected gives its text, each row without the blanks at
// its end. A row of the selection that is empty shows one marked blank.
// Wide characters are taken whole.
func TestPanelSelection(t *testing.T) {
	scr := vtest.New(40, 8)
	p, err := OpenView(scr, 40, 8, vtest.Width, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if scr.Mode(1002) != true {
		t.Fatal("the panel does not ask for the mouse's drags")
	}
	lines := []string{
		"first row of words",
		"",
		"\x1b[32mgreen\x1b[0m and \x1b[1mbold\x1b[0m words   ",
		"日本語 wide",
		"last",
	}
	if err := p.SetLines(lines...); err != nil {
		t.Fatal(err)
	}
	if err := p.SetLive([]string{"keys"}, -1, 0); err != nil {
		t.Fatal(err)
	}
	// Five lines on seven rows: they stand at the bottom, over the live
	// region, from the screen's row 3.
	if line, cell, edge, ok := p.Spot(7, 3); !ok || line != 0 || cell != 6 || edge != 0 {
		t.Fatalf("Spot(7, 3) = %d, %d, %d, %v", line, cell, edge, ok)
	}
	// A cell past a row's end is its last one; a row above the lines the
	// first place, and one below them the last.
	if line, cell, _, _ := p.Spot(40, 7); line != 4 || cell != 3 {
		t.Errorf("Spot past the end of the last row = %d, %d", line, cell)
	}
	if line, cell, _, _ := p.Spot(9, 1); line != 0 || cell != 0 {
		t.Errorf("Spot above the lines = %d, %d", line, cell)
	}
	// The second half of a wide character is its first.
	if _, cell, _, _ := p.Spot(2, 6); cell != 0 {
		t.Errorf("Spot on the second half of a wide character = cell %d", cell)
	}

	// From "row" on the first row to "bold" on the third, backwards.
	if err := p.Select(2, 13, 0, 6); err != nil {
		t.Fatal(err)
	}
	want := "row of words\n\ngreen and bold"
	if got := p.Selected(); got != want {
		t.Fatalf("Selected = %q, want %q", got, want)
	}
	for row, want := range map[int]string{2: "row of words", 3: " ", 4: "green and bold", 5: ""} {
		if got := reversed(scr, row, 40); got != want {
			t.Errorf("row %d shows %q marked, want %q", row, got, want)
		}
	}
	// The colours stay under the marking, and end where they ended.
	if c := scr.Cell(4, 0); !c.Attr.Reverse || c.Attr.FG == (vtest.Color{}) {
		t.Errorf("the green word lost its colour under the marking: %+v", c.Attr)
	}
	if c := scr.Cell(4, 10); !c.Attr.Reverse || !c.Attr.Bold {
		t.Errorf("the bold word is not bold under the marking: %+v", c.Attr)
	}
	if c := scr.Cell(4, 15); c.Attr.Reverse || c.Attr.Bold {
		t.Errorf("the cell after the marking: %+v", c.Attr)
	}

	// A wide character is taken whole, from either of its cells.
	p.Select(3, 1, 3, 3)
	if got := p.Selected(); got != "日本" {
		t.Errorf("Selected over wide characters = %q", got)
	}
	// A word, as a double click marks it, and a line.
	if from, to, _ := p.SelectWord(0, 7); from != 6 || to != 8 || p.Selected() != "row" {
		t.Errorf("SelectWord = %d, %d, %q", from, to, p.Selected())
	}
	p.SelectLine(2)
	if got := p.Selected(); got != "green and bold words" {
		t.Errorf("SelectLine = %q", got)
	}

	// The selection stays on its lines while they stay, as when a view
	// grows at its end, and goes when they change.
	p.Select(0, 0, 0, 4)
	p.SetLines(append(lines[:len(lines):len(lines)], "one more")...)
	if got := p.Selected(); got != "first" {
		t.Errorf("after the lines grew at the end, Selected = %q", got)
	}
	p.SetLines(append([]string{"another first row"}, lines[1:]...)...)
	if got := p.Selected(); got != "" {
		t.Errorf("after its line changed, Selected = %q", got)
	}
	p.Select(0, 0, 0, 4)
	if !p.ClearSelection() || p.ClearSelection() || p.Selected() != "" {
		t.Error("ClearSelection did not take the selection away once")
	}
	for row := range 8 {
		if got := reversed(scr, row, 40); got != "" {
			t.Errorf("row %d still shows %q marked", row, got)
		}
	}
}

// While a view is scrolled back, its first and last rows are edges, where
// a drag scrolls it on: Spot says which.
func TestPanelSpotEdges(t *testing.T) {
	scr := vtest.New(20, 6)
	p, err := OpenView(scr, 20, 6, vtest.Width, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var lines []string
	for i := range 30 {
		lines = append(lines, strings.Repeat(string(rune('a'+i%26)), 5))
	}
	p.SetLines(lines...)
	p.SetLive([]string{"keys"}, -1, 0)
	// At the end: nothing below, more above.
	if _, _, edge, _ := p.Spot(1, 5); edge != 0 {
		t.Errorf("at the end, the last row is edge %d", edge)
	}
	if _, _, edge, _ := p.Spot(1, 1); edge != -1 {
		t.Errorf("at the end, the first row is edge %d", edge)
	}
	p.ScrollTo(10)
	if line, _, edge, _ := p.Spot(1, 1); edge != -1 || line != 10 {
		t.Errorf("scrolled back, the first row is line %d, edge %d", line, edge)
	}
	if line, _, edge, _ := p.Spot(1, 5); edge != 1 || line != 14 {
		t.Errorf("scrolled back, the last row is line %d, edge %d", line, edge)
	}
	p.ScrollTo(0)
	if _, _, edge, _ := p.Spot(1, 1); edge != 0 {
		t.Errorf("at the top, the first row is edge %d", edge)
	}
}

// A view that holds its place (SetStill) does not move what it shows when it
// grows at its end: fewer lines than rows stand at the top of the screen,
// and the last of them do not scroll up for more. The line it points at
// (Point) is underlined, its own styles and a marking over it kept.
func TestPanelHoldsItsPlace(t *testing.T) {
	scr := vtest.New(20, 6)
	p, err := OpenView(scr, 20, 6, vtest.Width, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.SetStill(true)
	set := func(n int) {
		t.Helper()
		lines := make([]string, n)
		for i := range lines {
			lines[i] = "line \x1b[1m" + string(rune('a'+i)) + "\x1b[0m end"
		}
		if err := p.SetLines(lines...); err != nil {
			t.Fatal(err)
		}
	}
	shows := func(row int, want string) {
		t.Helper()
		if got := strings.TrimRight(scr.Lines()[row], " "); got != want {
			t.Fatalf("row %d is %q, want %q:\n%s", row, got, want, strings.Join(scr.Lines(), "\n"))
		}
	}
	set(3)
	if err := p.SetLive([]string{"keys"}, -1, 0); err != nil {
		t.Fatal(err)
	}
	shows(0, "line a end")
	shows(3, "")
	shows(5, "keys")
	if line, _, edge, ok := p.Spot(1, 2); !ok || line != 1 || edge != 0 {
		t.Errorf("Spot(1, 2) = line %d, edge %d, %v", line, edge, ok)
	}
	if !p.Shows(2) || p.Shows(3) {
		t.Error("Shows does not go by the lines there are")
	}

	if err := p.Point(1); err != nil {
		t.Fatal(err)
	}
	if err := p.Select(1, 0, 1, 3); err != nil {
		t.Fatal(err)
	}
	for col := range len("line b end") {
		c := scr.Cell(1, col)
		if !c.Attr.Underline || c.Attr.Bold != (col == 5) || c.Attr.Reverse != (col < 4) {
			t.Fatalf("cell %d of the line pointed at: %+v", col, c.Attr)
		}
	}
	if scr.Cell(0, 0).Attr.Underline || scr.Cell(2, 0).Attr.Underline {
		t.Error("another line is underlined too")
	}

	// More lines than rows now: the first stays at the top.
	set(12)
	shows(0, "line a end")
	shows(4, "↓ 7 more rows below:")
	if got := p.Selected(); got != "line" {
		t.Errorf("the marking is %q, want it still on its line", got)
	}
	if p.Shows(4) {
		t.Error("the line under \"more rows below\" counts as shown")
	}
	// Scrolled to its end, it stays there too when it grows.
	p.Scroll(-100)
	shows(0, "line h end")
	set(15)
	shows(0, "line h end")
	if err := p.Resize(20, 8); err != nil {
		t.Fatal(err)
	}
	shows(0, "line h end")
	if err := p.Point(-1); err != nil {
		t.Fatal(err)
	}
	p.ScrollTo(0)
	if scr.Cell(1, 0).Attr.Underline {
		t.Error("a line is underlined after Point(-1)")
	}
	// Let go, fewer lines than rows stand at the bottom again.
	p.SetStill(false)
	set(3)
	shows(4, "line a end")
}
