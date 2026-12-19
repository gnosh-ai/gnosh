package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// cardItems are a session's artifacts, the oldest first: a link, a file
// with its size, and one being made.
var cardItems = []sideItem{
	{Deliverable: app.Deliverable{Label: "gno.land page", URL: "https://gno.land/r/demo/boards"}},
	{Deliverable: app.Deliverable{Label: "demo video", Path: "/home/jae/out/demo.mp4", URL: "http://127.0.0.1:7777/" + strings.Repeat("t", 43) + "/demo.mp4"}, Size: 1_100_000},
	{Deliverable: app.Deliverable{Label: "next video", Pending: true}},
}

// The strip closed: one row exactly as wide as the pane, with the newest
// artifact and the count at its right; the count opens the dropdown and the
// artifact is copied by a click. When the row is narrow, what is least
// needed goes first: the place, then the words of the count, then the name.
func TestSideBadge(t *testing.T) {
	th := DefaultTheme(text.NoColor)
	var m text.Metrics
	delivered := cardItems[:2]
	row, hits := sideBadge(&th, m, delivered, 100, 0, "")
	if got := m.VisibleWidth(row); got != 100 {
		t.Fatalf("the row is %d wide, want 100: %q", got, row)
	}
	want := "✦ demo video  demo.mp4 ↗   2 artifacts ▾ "
	if !strings.HasSuffix(row, want) || strings.TrimSpace(row) != strings.TrimSpace(want) {
		t.Errorf("the row is %q, want it to end in %q", row, want)
	}
	toggle, okT := hitAt(hits, 100-2, 1)
	copyHit, okC := hitAt(hits, 100-len([]rune(want))+3, 1)
	if !okT || !toggle.toggle || !okC || copyHit.item != 1 {
		t.Errorf("the hits: %+v", hits)
	}
	if _, ok := hitAt(hits, 3, 1); ok {
		t.Errorf("the blank at the left takes a click: %+v", hits)
	}

	// Pending: working…, and the mark twinkles.
	row0, _ := sideBadge(&th, m, cardItems, 100, 0, "")
	row1, _ := sideBadge(&th, m, cardItems, 100, 1, "")
	if !strings.Contains(row0, "✧ next video  working…   3 artifacts ▾") || !strings.Contains(row1, "✦ next video") {
		t.Errorf("pending: %q then %q", row0, row1)
	}
	// What a click said, in the artifact's place.
	if row, _ := sideBadge(&th, m, delivered, 100, 0, "copied ✓ demo.mp4"); !strings.HasSuffix(row, "copied ✓ demo.mp4   2 artifacts ▾ ") {
		t.Errorf("with a note: %q", row)
	}
	// Narrow: the place goes, then the count's words; it always fits.
	for _, cols := range []int{40, 30, 20, 8, 3} {
		row, _ := sideBadge(&th, m, delivered, cols, 0, "")
		if got := m.VisibleWidth(row); got > cols {
			t.Errorf("at %d columns the row is %d wide: %q", cols, got, row)
		}
	}
	if row, _ := sideBadge(&th, m, delivered, 40, 0, ""); strings.Contains(row, "↗") || !strings.Contains(row, "2 artifacts ▾") {
		t.Errorf("at 40 columns: %q", row)
	}
	if row, _ := sideBadge(&th, m, nil, 60, 0, ""); !strings.HasSuffix(row, "no artifacts yet   0 artifacts ▾ ") {
		t.Errorf("with none: %q", row)
	}
}

// The strip open: a card at the top right, as many rows as asked, each row
// exactly as wide as the pane; its head closes it, and each artifact's row
// copies it. The newest is first, a file's size is at its row's end, and an
// artifact being made says so.
func TestSideCard(t *testing.T) {
	th := DefaultTheme(text.NoColor)
	var m text.Metrics
	lines, hits := sideCard(&th, m, cardItems, 100, 5, 0, 0, "")
	if len(lines) != 5 {
		t.Fatalf("%d lines, want 5:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for i, l := range lines {
		if got := m.VisibleWidth(l); got != 100-1 {
			t.Errorf("line %d is %d wide, want 99: %q", i, got, l)
		}
	}
	got := strings.Join(lines, "\n")
	for _, want := range []string{
		"╭─ GNOSH · artifacts ─", "─ 3 ▴ ─╮",
		"│ ✧ next video ", " working… ",
		"│ ✦ demo video ", " demo.mp4 ↗ ", " 1.1 MB │",
		"│ ✦ gno.land page ", " gno.land/r/demo/boards ↗ ",
		"╰─ click copies an address · q closes ─",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the card lacks %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "next video") > strings.Index(got, "demo video") || strings.Index(got, "demo video") > strings.Index(got, "gno.land page") {
		t.Errorf("the newest is not first:\n%s", got)
	}
	// As wide as its artifacts need, at the right.
	if lead := len(lines[0]) - len(strings.TrimLeft(lines[0], " ")); lead != 100-52-1 || !strings.HasPrefix(lines[0][lead:], "╭") {
		t.Errorf("the card is not at the right, 52 wide: %q", lines[0])
	}
	if h, ok := hitAt(hits, 99, 1); !ok || !h.toggle {
		t.Errorf("a click on the head does not close it: %+v", hits)
	}
	for row, item := range map[int]int{2: 2, 3: 1, 4: 0} {
		if h, ok := hitAt(hits, 80, row); !ok || h.item != item {
			t.Errorf("a click on row %d is %+v, want artifact %d", row, h, item)
		}
	}

	// Fewer rows than artifacts: the list scrolls, and the foot says so.
	lines, _ = sideCard(&th, m, cardItems, 100, 3, 1, 0, "")
	if got := strings.Join(lines, "\n"); !strings.Contains(got, "demo video") || strings.Contains(got, "next video") || !strings.Contains(got, "↑↓ more") {
		t.Errorf("scrolled one down:\n%s", got)
	}
	// A note in the foot.
	lines, _ = sideCard(&th, m, cardItems, 100, 5, 0, 0, "copied ✓ demo.mp4")
	if !strings.Contains(lines[4], "╰─ copied ✓ demo.mp4 ─") {
		t.Errorf("the foot with a note: %q", lines[4])
	}
	// None yet.
	lines, _ = sideCard(&th, m, nil, 60, 3, 0, 0, "")
	if !strings.Contains(strings.Join(lines, "\n"), "none yet") {
		t.Errorf("with none:\n%s", strings.Join(lines, "\n"))
	}
	// A narrow pane: the card takes it all, and nothing spills over.
	lines, _ = sideCard(&th, m, cardItems, 30, 5, 0, 0, "")
	for i, l := range lines {
		if got := m.VisibleWidth(l); got > 30 {
			t.Errorf("at 30 columns line %d is %d wide: %q", i, got, l)
		}
	}
}

// With colours the marks take the theme's: the reply's green for a file,
// the prompt mark's blue-green for a link and its address, and the GNOSH
// wordmark's fade in the head; an address is a link (OSC 8) the terminal
// can open. With sixteen colours each is the terminal's own.
func TestSideCardColours(t *testing.T) {
	var m text.Metrics
	th := DefaultTheme(text.TrueColor)
	lines, _ := sideCard(&th, m, cardItems, 100, 5, 0, 0, "")
	all := strings.Join(lines, "\n")
	if shots := os.Getenv("GNOSH_SHOTS"); shots != "" {
		// (For a look: the strip closed and open in full colour, as a
		// terminal would show them, and with sixteen colours.)
		badge, _ := sideBadge(&th, m, cardItems, 100, 0, "")
		th16 := DefaultTheme(text.ANSI16)
		badge16, _ := sideBadge(&th16, m, cardItems, 100, 1, "")
		lines16, _ := sideCard(&th16, m, cardItems, 100, 5, 0, 1, "copied ✓ demo.mp4")
		look := badge + "\n\n" + all + "\n\n" + badge16 + "\n\n" + strings.Join(lines16, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(shots, "card.ans"), []byte(look), 0o644); err != nil {
			t.Error(err)
		}
	}
	for _, want := range []string{
		"\x1b]8;;http://127.0.0.1:7777/", // the demo's address, a link
		"\x1b]8;;https://gno.land/r/demo/boards",
		"38;2;74;222;128",  // the reply's green, on the file's mark
		"38;2;104;255;214", // the prompt mark's blue-green
		"38;2;0;255;178",   // the wordmark's first colour
	} {
		if !strings.Contains(all, want) {
			t.Errorf("the card in full colour lacks %q", want)
		}
	}
	th16 := DefaultTheme(text.ANSI16)
	lines, _ = sideCard(&th16, m, cardItems, 100, 5, 0, 0, "")
	if all := strings.Join(lines, "\n"); strings.Contains(all, "38;2;") {
		t.Errorf("with sixteen colours the card writes 24-bit colour")
	}
	plain := DefaultTheme(text.NoColor)
	lines, _ = sideCard(&plain, m, cardItems, 100, 5, 0, 0, "")
	if all := strings.Join(lines, "\n"); strings.Contains(all, "\x1b") {
		t.Errorf("with no colour the card writes escape sequences: %q", all)
	}
}

// How many rows the strip asks for.
func TestSideRows(t *testing.T) {
	for _, c := range []struct {
		open        bool
		items, most int
		want        int
	}{
		{false, 9, 40, 1},
		{true, 0, 40, 3},
		{true, 3, 40, 5},
		{true, 30, 40, sideCardMost},
		{true, 30, 16, 8},
		{true, 30, 4, 3},
	} {
		if got := sideRows(c.open, c.items, c.most); got != c.want {
			t.Errorf("sideRows(%v, %d, %d) = %d, want %d", c.open, c.items, c.most, got, c.want)
		}
	}
	if got := bytesText(1_100_000); got != "1.1 MB" {
		t.Errorf("bytesText = %q", got)
	}
}
