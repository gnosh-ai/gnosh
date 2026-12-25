//go:build unix

package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/term/vtest"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// stripRig is the artifacts strip's program on a screen of the test's own,
// with stand-ins for the clipboard and for tmux, which gives the strip the
// rows it asks for.
type stripRig struct {
	t       *testing.T
	v       *sideView
	scr     *vtest.Screen
	file    string
	copied  []string
	focused []string
	asked   []int
	owner   bool
	// mouseOff says tmux has its mouse off, and mouseAsks counts how often the
	// strip asked it.
	mouseOff  bool
	mouseAsks int
	// at is the strip's clock.
	at time.Time
}

func newStripRig(t *testing.T, cols int, f sideFile) *stripRig {
	t.Helper()
	g := &stripRig{t: t, file: filepath.Join(t.TempDir(), "side.json"), owner: true}
	g.write(f)
	g.scr = vtest.New(cols, 1)
	g.scr.SetWidth(func(s string) int { return text.Width(s) })
	var m text.Metrics
	p, err := term.OpenView(g.scr, cols, 1, m.Width, false)
	if err != nil {
		t.Fatal(err)
	}
	g.at = time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	g.v = &sideView{
		p: p, m: m, cols: cols, rows: 1, want: 1, file: g.file, now: func() time.Time { return g.at },
		copy:  func(words string) bool { g.copied = append(g.copied, words); return true },
		osc:   func(string) error { t.Error("the terminal was asked to copy, with the clipboard there"); return nil },
		focus: func(pane string) { g.focused = append(g.focused, pane) },
		mouse: func() bool { g.mouseAsks++; return !g.mouseOff },
		alive: func(pid int) bool { return pid == 4242 && g.owner },
		// tmux gives the strip what it asks for.
		resize: func(n int) {
			g.asked = append(g.asked, n)
			g.scr.Resize(cols, n)
			g.v.input(term.Resize{Cols: cols, Rows: n})
		},
		most: func() int { return 40 },
	}
	g.v.load()
	g.v.fit()
	g.v.draw()
	return g
}

// write puts f in the strip's file whole, as gnosh does.
func (g *stripRig) write(f sideFile) {
	g.t.Helper()
	data, _ := json.Marshal(f)
	if err := os.WriteFile(g.file+".next", data, 0o600); err != nil {
		g.t.Fatal(err)
	}
	if err := os.Rename(g.file+".next", g.file); err != nil {
		g.t.Fatal(err)
	}
}

func (g *stripRig) shown() string { return strings.Join(g.scr.Lines(), "\n") }

// colOf is the screen's column (from 1) where piece begins, on row.
func (g *stripRig) colOf(row int, piece string) int {
	g.t.Helper()
	l := g.scr.Lines()[row-1]
	i := strings.Index(l, piece)
	if i < 0 {
		g.t.Fatalf("row %d does not show %q:\n%s", row, piece, g.shown())
	}
	return text.Width(l[:i]) + 1
}

// rowOf is the screen's row (from 1) that shows piece.
func (g *stripRig) rowOf(piece string) int {
	g.t.Helper()
	for i, l := range g.scr.Lines() {
		if strings.Contains(l, piece) {
			return i + 1
		}
	}
	g.t.Fatalf("the strip does not show %q:\n%s", piece, g.shown())
	return 0
}

func (g *stripRig) click(col, row int) {
	g.v.input(term.Mouse{Action: term.MousePress, Button: 1, Col: col, Row: row})
}

// gnosh's bar's program (Jae, 19 December 2026: "make it more like a top
// right dropdown that can be minimized"; 20 December 2026: "the header bar
// should have the gnosh logo ... and also show datetime in local timezone,
// and also once expanded show the hebrew calendar too"): closed, one row
// with the wordmark at its left and the newest artifact, the count and the
// time at its right; a click on the count opens the dropdown, for which it
// asks tmux for rows, says the day and the Hebrew date, and lists the
// artifacts, the newest first; the last login, when last(1) answers, takes a
// row more. A click on an artifact copies its address, and any click gives
// the keys back to gnosh's pane; q closes the dropdown, and q again the
// strip. A new artifact is shown as soon as the file says so, and the strip
// ends when its gnosh, or its file, is gone.
func TestTheStrip(t *testing.T) {
	f := sideFile{Owner: 4242, Pane: "%7", Home: "/home/jae", Artifacts: []sideItem{
		{Deliverable: app.Deliverable{Label: "gno.land page", URL: "https://gno.land/r/demo/boards"}},
		{Deliverable: app.Deliverable{Label: "demo video", Path: "/home/jae/out/demo.mp4", URL: "http://127.0.0.1:7777/tok/demo.mp4"}, Size: 1_100_000},
	}}
	g := newStripRig(t, 100, f)
	if !strings.HasPrefix(g.shown(), " GNOSH ") || !strings.HasSuffix(g.shown(), "✦ demo video  demo.mp4 ↗   2 artifacts   Sat Dec 19 09:00 UTC ▾") || len(g.asked) != 0 {
		t.Fatalf("closed, the strip shows %q (asked for rows %v)", g.shown(), g.asked)
	}

	// The name copies the newest; the keys go back to gnosh.
	g.click(g.colOf(1, "demo video"), 1)
	if len(g.copied) != 1 || g.copied[0] != "http://127.0.0.1:7777/tok/demo.mp4" || len(g.focused) != 1 || g.focused[0] != "%7" {
		t.Fatalf("a click on the newest copied %q and gave the keys to %q", g.copied, g.focused)
	}
	if !strings.Contains(g.shown(), "copied ✓ demo.mp4   2 artifacts   Sat") {
		t.Errorf("after the copy: %q", g.shown())
	}
	// A click where the strip shows nothing, and a right click on the count:
	// tmux gave the strip the keys at each, and each gives them back, and
	// does nothing else.
	g.click(20, 1)
	g.v.input(term.Mouse{Action: term.MousePress, Button: 3, Col: g.colOf(1, "2 artifacts"), Row: 1})
	if len(g.copied) != 1 || g.v.open || strings.Join(g.focused, " ") != "%7 %7 %7" {
		t.Errorf("a click on nothing and a right click: copied %q, open %v, the keys given to %q", g.copied, g.v.open, g.focused)
	}

	// The count opens the dropdown: tmux is asked for the card's rows, the
	// day's two among them.
	g.click(g.colOf(1, "2 artifacts"), 1)
	if len(g.asked) != 1 || g.asked[0] != 7 || !g.v.open {
		t.Fatalf("a click on the count asked for rows %v (open %v)", g.asked, g.v.open)
	}
	for _, want := range []string{"╭─ GNOSH ─", "─ ▴ ─╮", "│ Saturday, December 19, 2026 · 09:00 UTC", "│ 9 Tevet 5787 · 5952 with the missing years",
		"├─ 2 artifacts ─", "│ ✦ demo video", "demo.mp4 ↗", "1.1 MB │", "│ ✦ gno.land page", "gno.land/r/demo/boards ↗", "╰─ copied ✓ demo.mp4"} {
		if !strings.Contains(g.shown(), want) {
			t.Errorf("open, the strip lacks %q:\n%s", want, g.shown())
		}
	}
	if g.rowOf("demo video") > g.rowOf("gno.land page") {
		t.Errorf("the newest is not first:\n%s", g.shown())
	}
	// A click on the older one copies it.
	g.click(80, g.rowOf("gno.land page"))
	if n := len(g.copied); n != 2 || g.copied[1] != "https://gno.land/r/demo/boards" {
		t.Errorf("a click on the link copied %q", g.copied)
	}

	// A third artifact, being made: shown at once at the top, and the card
	// asks for a row more; its mark twinkles.
	f.Artifacts = append(f.Artifacts, sideItem{Deliverable: app.Deliverable{Label: "next video", Pending: true}})
	g.write(f)
	if !g.v.load() {
		t.Fatal("the changed file was not read")
	}
	g.v.fit()
	g.v.draw()
	if g.asked[len(g.asked)-1] != 8 || g.rowOf("next video") != 5 || !strings.Contains(g.shown(), "working…") {
		t.Errorf("with a third: asked %v:\n%s", g.asked, g.shown())
	}
	if !g.v.pending() {
		t.Error("an artifact being made does not twinkle")
	}
	// The last login comes: a row more, under the Hebrew date.
	g.v.tookLogin("Last login: Sat Dec 19 08:41 from 198.51.100.4")
	if g.asked[len(g.asked)-1] != 9 || g.rowOf("Last login: Sat Dec 19 08:41 from 198.51.100.4") != 4 || g.rowOf("next video") != 6 {
		t.Errorf("with the last login: asked %v:\n%s", g.asked, g.shown())
	}
	// A click on what is being made copies nothing.
	g.click(80, g.rowOf("next video"))
	if len(g.copied) != 2 || !strings.Contains(g.shown(), "is still being made") {
		t.Errorf("a click on the pending one: copied %q:\n%s", g.copied, g.shown())
	}

	// q closes the dropdown: one row again; q again closes the strip.
	if g.v.input(term.Key{Code: term.KeyRune, Rune: 'q'}) || g.v.open || g.asked[len(g.asked)-1] != 1 {
		t.Fatalf("q with the dropdown open: open %v, asked %v", g.v.open, g.asked)
	}
	if !g.v.input(term.Key{Code: term.KeyRune, Rune: 'q'}) {
		t.Error("q with the dropdown closed did not close the strip")
	}

	// It ends when its gnosh or its file is gone.
	if g.v.gone() {
		t.Fatal("the strip would end with its gnosh still there")
	}
	g.owner = false
	if !g.v.gone() {
		t.Error("the strip would go on after its gnosh was gone")
	}
	g.owner = true
	if err := os.Remove(g.file); err != nil {
		t.Fatal(err)
	}
	if !g.v.gone() {
		t.Error("the strip would go on after its file was gone")
	}
}

// The bar's clock and the glint on its wordmark, by the strip's own clock: a
// glint runs as the bar opens, takes 1.2 seconds over the word from left to
// right, and runs again five minutes on, and at once when an artifact comes;
// between glints a new minute is drawn when it comes. With no colour nothing
// glints.
func TestTheBarsClockAndGlint(t *testing.T) {
	f := sideFile{Owner: 4242, Pane: "%7", savedLook: savedLook{Profile: int(text.TrueColor)}}
	g := newStripRig(t, 100, f)
	start := g.at
	g.v.glintNext = g.at // (as run starts it)
	if !g.v.beat() || !g.v.glinting() {
		t.Fatal("no glint ran as the bar opened")
	}
	if x := g.v.glint(); x != -2.5 {
		t.Errorf("the glint begins at %v, want before the first letter", x)
	}
	g.at = start.Add(600 * time.Millisecond)
	if x := g.v.glint(); x != 2 {
		t.Errorf("half way, the glint is at %v, want the middle letter", x)
	}
	g.at = start.Add(1200 * time.Millisecond)
	if g.v.glinting() {
		t.Error("the glint goes on after 1.2 seconds")
	}
	// A minute on: the new minute is drawn, and no glint is due.
	g.at = start.Add(time.Minute)
	if g.v.beat() || !strings.HasSuffix(g.shown(), "Sat Dec 19 09:01 UTC ▾") {
		t.Errorf("a minute on: %q", g.shown())
	}
	g.at = start.Add(sideGlintEvery)
	if !g.v.beat() {
		t.Error("no glint five minutes on")
	}
	// An artifact comes: a glint at once.
	g.at = start.Add(sideGlintEvery + 2*time.Second)
	f.Artifacts = []sideItem{{Deliverable: demoItem}}
	g.write(f)
	if !g.v.beat() || !strings.Contains(g.shown(), "✦ demo video") {
		t.Errorf("an artifact came: no glint, or not shown: %q", g.shown())
	}
	// With no colour, nothing glints.
	plain := newStripRig(t, 100, sideFile{Owner: 4242, Pane: "%7"})
	plain.v.glintNext = plain.at
	if plain.v.beat() || plain.v.glinting() {
		t.Error("with no colour a glint ran")
	}
}

// The card's foot goes by tmux's mouse: with it off no click reaches the card
// from gnosh's pane, and the foot names the keys. tmux is asked as the card
// opens and at each minute it stays open, so that a mouse turned on or off
// meanwhile is known by the next; never while the bar is closed.
func TestTheCardsFootGoesByTmuxsMouse(t *testing.T) {
	const keys, clicks = "╰─ q closes ─", "╰─ click copies an address · ▴ closes ─"
	g := newStripRig(t, 100, sideFile{Owner: 4242, Pane: "%7", Artifacts: []sideItem{{Deliverable: demoItem}}})
	g.mouseOff = true
	minute := func(want string, asks int) {
		t.Helper()
		g.at = g.at.Add(time.Minute)
		g.v.beat()
		if !strings.Contains(g.shown(), want) || g.mouseAsks != asks {
			t.Errorf("a minute on, with tmux asked %d times (want %d), the strip lacks %q:\n%s", g.mouseAsks, asks, want, g.shown())
		}
	}
	minute("▾", 0)
	g.v.input(term.Key{Code: term.KeyEnter})
	if !strings.Contains(g.shown(), keys) || g.mouseAsks != 1 {
		t.Errorf("opened with tmux's mouse off (asked %d times), the card lacks %q:\n%s", g.mouseAsks, keys, g.shown())
	}
	g.mouseOff = false
	if g.v.beat(); g.mouseAsks != 1 {
		t.Errorf("tmux was asked again within the minute")
	}
	minute(clicks, 2)
	g.mouseOff = true
	minute(keys, 3)
	g.v.input(term.Key{Code: term.KeyRune, Rune: 'q'})
	minute("▾", 3)
}

// A resize of the window that gives the strip rows it did not ask for (tmux
// shares a window's new rows among its panes) is undone: the strip asks
// again for the rows it wants, one closed.
func TestTheBarKeepsItsRows(t *testing.T) {
	g := newStripRig(t, 100, sideFile{Owner: 4242, Pane: "%7"})
	g.scr.Resize(100, 2)
	g.v.input(term.Resize{Cols: 100, Rows: 2})
	if len(g.asked) != 1 || g.asked[0] != 1 || g.v.rows != 1 {
		t.Errorf("after the window gave the closed bar two rows, it asked for %v and has %d", g.asked, g.v.rows)
	}
}

// demoItem is a delivered artifact, for the bar's tests.
var demoItem = app.Deliverable{Label: "demo video", Path: "/home/jae/out/demo.mp4", URL: "http://127.0.0.1:7777/tok/demo.mp4"}
