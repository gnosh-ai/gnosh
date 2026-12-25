package ui

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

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

// barNow is the time the bar's tests are at: a Saturday evening in
// California.
var barNow = time.Date(2026, 12, 19, 17, 31, 0, 0, time.FixedZone("PST", -8*3600))

// barLogin is what last(1) said of the newest login, as the bar has it.
const barLogin = "Last login: Sat Dec 19 17:02 from 198.51.100.4"

// The bar closed (Jae, 20 December 2026: "the header bar should have the
// gnosh logo, in color theme, animated occasionally... and also show
// datetime in local timezone"): one row exactly as wide as the pane, with
// the wordmark at its left, and at its right the newest artifact, the count,
// and the day and the time with its zone, then ▾. The wordmark, the count
// and the time open the dropdown, and a click on the artifact copies it.
// When the row is narrow, what is least needed goes first, the time last.
func TestSideBadge(t *testing.T) {
	th := DefaultTheme(text.NoColor)
	var m text.Metrics
	none := math.NaN()
	delivered := cardItems[:2]
	row, hits := sideBadge(&th, m, delivered, 100, 0, "", barNow, none)
	if got := m.VisibleWidth(row); got != 100 {
		t.Fatalf("the row is %d wide, want 100: %q", got, row)
	}
	want := "✦ demo video  demo.mp4 ↗   2 artifacts   Sat Dec 19 17:31 PST ▾ "
	if !strings.HasPrefix(row, " GNOSH ") || !strings.HasSuffix(row, want) {
		t.Errorf("the row is %q, want the wordmark at its left and %q at its right", row, want)
	}
	at := func(piece string) int { return m.Width(row[:strings.Index(row, piece)]) + 1 }
	for _, piece := range []string{"GNOSH", "2 artifacts", "Sat Dec 19", "▾"} {
		if h, ok := hitAt(hits, at(piece), 1); !ok || !h.toggle {
			t.Errorf("a click on %q does not open the dropdown: %+v", piece, hits)
		}
	}
	if h, ok := hitAt(hits, at("demo video")+1, 1); !ok || h.item != 1 || h.toggle {
		t.Errorf("a click on the newest does not copy it: %+v", hits)
	}
	if _, ok := hitAt(hits, 20, 1); ok {
		t.Errorf("the blank between takes a click: %+v", hits)
	}

	// Pending: working…, and the mark twinkles.
	row0, _ := sideBadge(&th, m, cardItems, 100, 0, "", barNow, none)
	row1, _ := sideBadge(&th, m, cardItems, 100, 1, "", barNow, none)
	if !strings.Contains(row0, "✧ next video  working…   3 artifacts   Sat Dec 19 17:31 PST ▾") || !strings.Contains(row1, "✦ next video") {
		t.Errorf("pending: %q then %q", row0, row1)
	}
	// What a click said, in the artifact's place.
	if row, _ := sideBadge(&th, m, delivered, 100, 0, "copied ✓ demo.mp4", barNow, none); !strings.HasSuffix(row, "copied ✓ demo.mp4   2 artifacts   Sat Dec 19 17:31 PST ▾ ") {
		t.Errorf("with a note: %q", row)
	}
	// None yet: the wordmark and the time.
	if row, _ := sideBadge(&th, m, nil, 60, 0, "", barNow, none); !strings.HasPrefix(row, " GNOSH ") || !strings.HasSuffix(row, " Sat Dec 19 17:31 PST ▾ ") || strings.Contains(row, "artifact") {
		t.Errorf("with none: %q", row)
	}
	// Narrow: the place goes, then the zone and the count's words and the
	// date, then the artifact and the count, the wordmark, and the time.
	for _, c := range []struct {
		cols       int
		has, hasnt string
	}{
		{60, "✦ demo video   2 artifacts   Sat Dec 19 17:31 PST ▾ ", "↗"},
		{55, "✦ demo video   2 artifacts   Sat Dec 19 17:31 ▾ ", "PST"},
		{40, "✦ demo video   2   Sat 17:31 ▾ ", "artifacts"},
		{25, " GNOSH", "demo"},
		{20, " GNOSH      17:31 ▾ ", "Sat"},
		{10, "17:31 ▾ ", "GNOSH"},
		{3, " ▾ ", "17:31"},
	} {
		row, _ := sideBadge(&th, m, delivered, c.cols, 0, "", barNow, none)
		if got := m.VisibleWidth(row); got != c.cols {
			t.Errorf("at %d columns the row is %d wide: %q", c.cols, got, row)
		}
		if !strings.Contains(row, c.has) || strings.Contains(row, c.hasnt) {
			t.Errorf("at %d columns the row is %q: want %q in it and no %q", c.cols, row, c.has, c.hasnt)
		}
	}
	if row, _ := sideBadge(&th, m, delivered, 1, 0, "", barNow, none); m.VisibleWidth(row) > 1 {
		t.Errorf("at one column the row is %q", row)
	}
}

// The bar open: a card at the top right, as many rows as asked, each row
// exactly as wide as the pane; its head closes it. Under the head it says
// the day and the time, the Hebrew date and the last login, and then lists
// the artifacts under how many there are, the newest first, a file's size
// at its row's end, an artifact being made saying so; a click on one copies
// it. Its foot says what a click does, or, with tmux's mouse off, the keys.
func TestSideCard(t *testing.T) {
	th := DefaultTheme(text.NoColor)
	var m text.Metrics
	none := math.NaN()
	day := dayLines(barNow, barLogin)
	lines, hits := sideCard(&th, m, cardItems, 100, 10, 0, 0, "", day, none, true)
	if len(lines) != 10 {
		t.Fatalf("%d lines, want 10:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for i, l := range lines {
		if got := m.VisibleWidth(l); got != 100-1 {
			t.Errorf("line %d is %d wide, want 99: %q", i, got, l)
		}
	}
	got := strings.Join(lines, "\n")
	for i, want := range []string{
		"╭─ GNOSH ─",
		"│ Saturday, December 19, 2026 · 17:31 PST ",
		"│ 9 Tevet 5787 · 5952 with the missing years ",
		"│ Last login: Sat Dec 19 17:02 from 198.51.100.4 ",
		"├─ 3 artifacts ─",
		"│ ✧ next video ",
		"│ ✦ demo video ",
		"│ ✦ gno.land page ",
	} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("line %d is %q, want %q in it", i, lines[i], want)
		}
	}
	for _, want := range []string{"─ ▴ ─╮", " working… ", " demo.mp4 ↗ ", " 1.1 MB │", " gno.land/r/demo/boards ↗ ", "╰─ click copies an address · ▴ closes ─"} {
		if !strings.Contains(got, want) {
			t.Errorf("the card lacks %q:\n%s", want, got)
		}
	}
	// As wide as what it says needs, at the right.
	if lead := len(lines[0]) - len(strings.TrimLeft(lines[0], " ")); lead != 100-52-1 || !strings.HasPrefix(lines[0][lead:], "╭") {
		t.Errorf("the card is not at the right, 52 wide: %q", lines[0])
	}
	if h, ok := hitAt(hits, 99, 1); !ok || !h.toggle {
		t.Errorf("a click on the head does not close it: %+v", hits)
	}
	for row, item := range map[int]int{6: 2, 7: 1, 8: 0} {
		if h, ok := hitAt(hits, 80, row); !ok || h.item != item {
			t.Errorf("a click on row %d is %+v, want artifact %d", row, h, item)
		}
	}
	for _, row := range []int{2, 3, 4, 5} {
		if h, ok := hitAt(hits, 80, row); ok {
			t.Errorf("a click on row %d, of the day, does %+v", row, h)
		}
	}

	// Fewer rows than it all: the day first, and the list scrolls, which
	// the foot says.
	lines, _ = sideCard(&th, m, cardItems, 100, 7, 1, 0, "", day, none, true)
	if got := strings.Join(lines, "\n"); !strings.Contains(got, "Last login") || !strings.Contains(got, "demo video") || strings.Contains(got, "next video") || !strings.Contains(got, "wheel ↑↓ · click copies · ▴ closes") {
		t.Errorf("seven rows, scrolled one down:\n%s", got)
	}
	// Three rows: the artifacts only.
	lines, _ = sideCard(&th, m, cardItems, 100, 3, 0, 0, "", day, none, true)
	if got := strings.Join(lines, "\n"); strings.Contains(got, "2026") || !strings.Contains(got, "next video") {
		t.Errorf("three rows:\n%s", got)
	}
	// A note in the foot.
	lines, _ = sideCard(&th, m, cardItems, 100, 10, 0, 0, "copied ✓ demo.mp4", day, none, true)
	if !strings.Contains(lines[9], "╰─ copied ✓ demo.mp4 ─") {
		t.Errorf("the foot with a note: %q", lines[9])
	}
	// None yet.
	lines, _ = sideCard(&th, m, nil, 60, 6, 0, 0, "", day[:1], none, true)
	if got := strings.Join(lines, "\n"); !strings.Contains(got, "├─ 0 artifacts") || !strings.Contains(got, "none yet") || !strings.Contains(got, "╰─ ▴ closes ─") {
		t.Errorf("with none:\n%s", got)
	}
	// A narrow pane: the card takes it all, and nothing spills over.
	lines, _ = sideCard(&th, m, cardItems, 30, 10, 0, 0, "", day, none, true)
	for i, l := range lines {
		if got := m.VisibleWidth(l); got > 30 {
			t.Errorf("at 30 columns line %d is %d wide: %q", i, got, l)
		}
	}
	// With tmux's mouse off the foot names what the keys do, and no click.
	for _, c := range []struct {
		items           []sideItem
		cols, rows, top int
		note, want      string
	}{
		{cardItems, 100, 10, 0, "", "╰─ q closes ─"},
		{cardItems, 100, 7, 1, "", "╰─ ↑↓ more · q closes ─"},
		{cardItems, 30, 10, 0, "", "╰─ q closes ─"},
		{cardItems, 30, 7, 0, "", "╰─ ↑↓ more · q closes ─"},
		{nil, 60, 6, 0, "", "╰─ q closes ─"},
		{cardItems, 100, 10, 0, "copied ✓ demo.mp4", "╰─ copied ✓ demo.mp4 ─"},
	} {
		lines, _ := sideCard(&th, m, c.items, c.cols, c.rows, c.top, 0, c.note, day, none, false)
		if foot := lines[len(lines)-1]; !strings.Contains(foot, c.want) {
			t.Errorf("with tmux's mouse off, at %d columns and %d rows the foot is %q, want %q in it", c.cols, c.rows, foot, c.want)
		}
	}
}

// With colours the marks take the theme's: the reply's green for a file,
// the prompt mark's blue-green for a link and its address, the wordmark's
// fade in the head and the fade's gold on the Hebrew date; an address is a
// link (OSC 8) the terminal can open. With sixteen colours each is the
// terminal's own, and with none there is no escape sequence at all.
func TestSideCardColours(t *testing.T) {
	var m text.Metrics
	none := math.NaN()
	day := dayLines(barNow, barLogin)
	th := DefaultTheme(text.TrueColor)
	lines, _ := sideCard(&th, m, cardItems, 100, 10, 0, 0, "", day, none, true)
	all := strings.Join(lines, "\n")
	if shots := os.Getenv("GNOSH_SHOTS"); shots != "" {
		// (For a look: the bar closed, with a glint on the wordmark, and
		// open, in full colour as a terminal would show them, and with
		// sixteen colours.)
		badge, _ := sideBadge(&th, m, cardItems, 100, 0, "", barNow, 2)
		th16 := DefaultTheme(text.ANSI16)
		badge16, _ := sideBadge(&th16, m, cardItems, 100, 1, "", barNow, none)
		lines16, _ := sideCard(&th16, m, cardItems, 100, 10, 0, 1, "copied ✓ demo.mp4", day, none, true)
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
		"38;2;251;210;55",  // the fade's gold, on the Hebrew date
	} {
		if !strings.Contains(all, want) {
			t.Errorf("the card in full colour lacks %q", want)
		}
	}
	th16 := DefaultTheme(text.ANSI16)
	lines, _ = sideCard(&th16, m, cardItems, 100, 10, 0, 0, "", day, none, true)
	if all := strings.Join(lines, "\n"); strings.Contains(all, "38;2;") {
		t.Errorf("with sixteen colours the card writes 24-bit colour")
	}
	plain := DefaultTheme(text.NoColor)
	lines, _ = sideCard(&plain, m, cardItems, 100, 10, 0, 0, "", day, none, true)
	if all := strings.Join(lines, "\n"); strings.Contains(all, "\x1b") {
		t.Errorf("with no colour the card writes escape sequences: %q", all)
	}
	row, _ := sideBadge(&plain, m, cardItems, 100, 0, "", barNow, 2)
	if strings.Contains(row, "\x1b") {
		t.Errorf("with no colour the bar writes escape sequences: %q", row)
	}
}

// The glint on the wordmark: none, and it is the wordmark the header draws;
// in full colour the letters near it are lit towards white, the one under it
// most, and the others keep the fade; with sixteen colours the letter under
// it takes the names' style; with none nothing glints.
func TestTheWordmarksGlint(t *testing.T) {
	th := DefaultTheme(text.TrueColor)
	st := newSideStyle(&th)
	if got := st.logo(math.NaN()); got != th.wordmark() {
		t.Errorf("with no glint the wordmark is %q, want the header's %q", got, th.wordmark())
	}
	// Far from it, each letter has the fade's own colour.
	far := st.logo(-40)
	if got := text.Strip(far); got != "GNOSH" {
		t.Errorf("the glinted wordmark says %q", got)
	}
	if got, want := fgCodes(far), fgCodes(th.wordmark()); strings.Join(got, " ") != strings.Join(want, " ") || len(got) != 5 {
		t.Errorf("far from the glint the colours are %v, want the fade's %v", got, want)
	}
	// Under it, the middle letter is lit towards white; the first and the
	// last are as good as the fade's.
	lit := fgCodes(st.logo(2))
	want := fgCodes(th.wordmark())
	if len(lit) != 5 || lit[2] == want[2] || lit[2] != rgbCode(text.Blend(stopAt(th.WordmarkStops, 0.5), th.Palette.Prompt, 0.8)) {
		t.Errorf("a glint on the middle letter: %v, the fade's %v", lit, want)
	}
	if lit[0] == lit[2] || lit[4] == lit[2] {
		t.Errorf("the glint lit the ends as much as the middle: %v", lit)
	}

	th16 := DefaultTheme(text.ANSI16)
	st16 := newSideStyle(&th16)
	if got := st16.logo(2); got == th16.wordmark() || !strings.Contains(got, st16.name.Render("O")) {
		t.Errorf("with sixteen colours the glint does not light the middle letter: %q", got)
	}
	plain := DefaultTheme(text.NoColor)
	if got := newSideStyle(&plain).logo(2); got != "GNOSH" {
		t.Errorf("with no colour the wordmark is %q", got)
	}
}

// fgCodes are the 24-bit foreground colours s is written in, in order.
func fgCodes(s string) []string {
	return regexp.MustCompile(`38;2;\d+;\d+;\d+`).FindAllString(s, -1)
}

// rgbCode is how a 24-bit colour, such as Blend makes, is written as a
// foreground colour.
func rgbCode(c text.Color) string {
	return fmt.Sprintf("38;2;%d;%d;%d", uint8(c>>16), uint8(c>>8), uint8(c))
}

// How many rows the bar asks for, and how the open card's rows are shared
// between the day and the artifacts.
func TestSideRows(t *testing.T) {
	for _, c := range []struct {
		open             bool
		day, items, most int
		want             int
	}{
		{false, 3, 9, 40, 1},
		{true, 0, 0, 40, 3},
		{true, 0, 3, 40, 5},
		{true, 3, 3, 40, 9},
		{true, 3, 0, 40, 7},
		{true, 3, 30, 40, sideCardMost},
		{true, 3, 30, 16, 8},
		{true, 3, 30, 4, 3},
	} {
		if got := sideRows(c.open, c.day, c.items, c.most); got != c.want {
			t.Errorf("sideRows(%v, %d, %d, %d) = %d, want %d", c.open, c.day, c.items, c.most, got, c.want)
		}
	}
	for _, c := range []struct{ rows, day, shown, body int }{
		{10, 3, 3, 4}, {7, 3, 3, 1}, {5, 3, 1, 1}, {3, 3, 0, 1}, {9, 0, 0, 7},
	} {
		if shown, body := cardRows(c.rows, c.day); shown != c.shown || body != c.body {
			t.Errorf("cardRows(%d, %d) = %d, %d, want %d, %d", c.rows, c.day, shown, body, c.shown, c.body)
		}
	}
	// A size that would round to a thousand of its unit is one of the next.
	for n, want := range map[int64]string{
		999: "999 B", 1000: "1 KB", 999_499: "999 KB", 999_500: "1.0 MB", 1_100_000: "1.1 MB",
		999_949_999: "999.9 MB", 999_950_000: "1.0 GB",
	} {
		if got := bytesText(n); got != want {
			t.Errorf("bytesText(%d) = %q, want %q", n, got, want)
		}
	}
}
