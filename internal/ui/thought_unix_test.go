//go:build unix

package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/term/vtest"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// popupRig is a thought's popup on a screen of the test's: what it copied,
// and its clock.
type popupRig struct {
	t      *testing.T
	v      *thoughtView
	scr    *vtest.Screen
	copied []string
	at     time.Time
}

func newPopupRig(t *testing.T, f thoughtFile, missing string) *popupRig {
	t.Helper()
	const cols, rows = 60, 12
	g := &popupRig{t: t, at: time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)}
	g.scr = vtest.New(cols, rows)
	g.scr.SetWidth(func(s string) int { return text.Width(s) })
	var m text.Metrics
	p, err := term.OpenView(g.scr, cols, rows, m.Width, false)
	if err != nil {
		t.Fatal(err)
	}
	g.v = &thoughtView{
		p: p, m: m, cols: cols, rows: rows, now: func() time.Time { return g.at },
		copy: func(words string) bool { g.copied = append(g.copied, words); return true },
		osc:  func(string) error { t.Error("the terminal was asked to copy, with the clipboard there"); return nil },
	}
	g.v.show(f, missing)
	return g
}

// shown is what the popup shows.
func (g *popupRig) shown() string { return strings.Join(g.scr.Lines(), "\n") }

// has fails unless the popup shows every piece, and lacks unless none.
func (g *popupRig) has(pieces ...string) {
	g.t.Helper()
	for _, p := range pieces {
		if !strings.Contains(g.shown(), p) {
			g.t.Fatalf("the popup does not show %q:\n%s", p, g.shown())
		}
	}
}

func (g *popupRig) lacks(pieces ...string) {
	g.t.Helper()
	for _, p := range pieces {
		if strings.Contains(g.shown(), p) {
			g.t.Fatalf("the popup shows %q:\n%s", p, g.shown())
		}
	}
}

// rowOf is the popup's row (from 1) that holds words.
func (g *popupRig) rowOf(words string) int {
	g.t.Helper()
	for i, l := range g.scr.Lines() {
		if strings.Contains(l, words) {
			return i + 1
		}
	}
	g.t.Fatalf("no row of the popup holds %q:\n%s", words, g.shown())
	return 0
}

func key(code term.KeyCode) term.Key { return term.Key{Code: code} }
func letter(r rune) term.Key         { return term.Key{Code: term.KeyRune, Rune: r, Text: string(r)} }

// A thought's popup shows it from its top: what the line said, when, and
// the thought, with the keys on the last row. The keys and the wheel
// scroll it; c copies the whole thought, and a drag what it marks, each
// said on the last row for a while; q closes it.
func TestAThoughtsPopup(t *testing.T) {
	var words strings.Builder
	words.WriteString("THE THOUGHT begins here.\n")
	for i := range 30 {
		fmt.Fprintf(&words, "step %d of the thought\n", i)
	}
	words.WriteString("THE END OF IT.")
	g := newPopupRig(t, thoughtFile{Head: "thought for 9s", When: time.Date(2026, 12, 21, 8, 59, 50, 0, time.UTC), Text: words.String()}, "")
	g.has("~ thought for 9s", "THE THOUGHT begins here.", "step 0 of the thought", "q closes")
	g.lacks("THE END OF IT.")
	g.v.input(key(term.KeyEnd))
	g.has("THE END OF IT.")
	g.lacks("THE THOUGHT begins here.")
	g.v.input(key(term.KeyHome))
	g.has("THE THOUGHT begins here.")
	g.v.input(term.Mouse{Action: term.MouseWheelDown, Col: 5, Row: 5})
	g.lacks("~ thought for 9s")
	g.v.input(term.Mouse{Action: term.MouseWheelUp, Col: 5, Row: 5})
	g.has("~ thought for 9s")

	g.v.input(letter('c'))
	if len(g.copied) != 1 || g.copied[0] != words.String() {
		t.Fatalf("c copied %q", g.copied)
	}
	g.has("Copied the thought:")
	// The note goes after a while, and the keys are back.
	g.at = g.at.Add(thoughtNoteFor)
	g.v.foot()
	g.has("q closes")

	// A drag over part of a row: on the clipboard when the button is let go.
	row := g.rowOf("step 2 of the thought")
	g.v.input(term.Mouse{Action: term.MousePress, Button: 1, Col: 3, Row: row})
	g.v.input(term.Mouse{Action: term.MouseMotion, Button: 1, Col: 9, Row: row})
	g.v.input(term.Mouse{Action: term.MouseRelease, Button: 1, Col: 9, Row: row})
	if len(g.copied) != 2 || !strings.Contains("step 2 of the thought", strings.TrimSpace(g.copied[1])) || strings.TrimSpace(g.copied[1]) == "" {
		t.Fatalf("the drag copied %q", g.copied)
	}
	g.has("Copied what you marked:")
	// A click alone, a while later, copies nothing.
	g.at = g.at.Add(time.Second)
	g.v.input(term.Mouse{Action: term.MousePress, Button: 1, Col: 3, Row: row})
	g.v.input(term.Mouse{Action: term.MouseRelease, Button: 1, Col: 3, Row: row})
	if len(g.copied) != 2 {
		t.Errorf("a click copied %q", g.copied[2:])
	}
	if !g.v.input(letter('q')) {
		t.Error("q did not close the popup")
	}
}

// A popup with no thought says why, and q closes it; c copies nothing.
func TestAThoughtsPopupWithNoThought(t *testing.T) {
	g := newPopupRig(t, thoughtFile{}, "That thought is not kept any more: the gnosh that kept it has ended.")
	g.has("not kept any more", "q closes")
	g.v.input(letter('c'))
	if len(g.copied) != 0 {
		t.Errorf("c copied %q", g.copied)
	}
	if !g.v.input(key(term.KeyEscape)) {
		t.Error("Esc did not close the popup")
	}
}
