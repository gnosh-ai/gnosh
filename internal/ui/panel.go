package ui

import (
	"fmt"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/diff"
	"github.com/gnosh-ai/gnosh/internal/term"
)

// The side panel (Jae, 15 November 2026: "i want a real side panel as an
// option"): outside tmux, a way of drawing the session on the whole
// screen, with a panel at the right that shows the session's artifacts
// (its deliverables, with their addresses) and the files it changed. It
// never comes on by itself: /panel turns it on and off, and the sidePanel
// option starts the session with it. While it is on, the conversation is
// drawn at the left (term.Panel), the wheel and PageUp/PageDown scroll
// back through it, and the terminal selects text with a key held
// (selectKey). Turning it off gives the terminal back as it was, and what
// was said meanwhile is written into the scrollback, where it would have
// been. In tmux the side panel is a pane of tmux's own instead
// (sidepane.go).

// panelWords are the lines that turn the panel on and off.
var panelWords = map[string]bool{"/panel": true, "/sidebar": true}

// changedFile is a file the session's calls changed, with what the last
// call did to it and what all of them did in all.
type changedFile struct {
	path           string
	added, removed int
}

// noteChange takes in a call that changed a file: an edit or a write that
// went well, whose result shows the change.
func (s *session) noteChange(ev *agent.ToolEndEvent) {
	d := ev.Result.Display
	if ev.Result.IsError || d == nil || d.Kind != "diff" || d.Path == "" {
		return
	}
	st := diff.Compare(d.Before, d.After, diff.Options{}).Stats
	for i, f := range s.changed {
		if f.path == d.Path {
			f.added += st.Added
			f.removed += st.Removed
			// The newest change first.
			s.changed = append(append([]changedFile{f}, s.changed[:i]...), s.changed[i+1:]...)
			return
		}
	}
	s.changed = append([]changedFile{{path: d.Path, added: st.Added, removed: st.Removed}}, s.changed...)
}

// togglePanel turns the panel on, or off when it is on: in tmux the side
// pane (sidepane.go).
func (s *session) togglePanel() {
	if s.panel == nil && s.host.mux() != nil {
		s.toggleSide()
		return
	}
	if s.panel != nil {
		s.closePanel()
		s.flash("The side panel is off; what was said meanwhile is in the scrollback.")
		return
	}
	if s.openPanel() {
		key := "Shift (Fn in Apple's Terminal, Option in iTerm2)"
		if s.selectKey != "" {
			key = s.selectKey
		}
		s.flash("The side panel is on: the wheel and PageUp scroll back; hold " + key + " to select text. /panel turns it off.")
	}
}

// selectKey is the key a terminal selects text with while a program has
// the mouse reported, by the TERM_PROGRAM it sets: Fn in Apple's
// Terminal, Option in iTerm2, and "" (Shift, in most others) when it is
// not one of those.
func selectKey(program string) string {
	switch program {
	case "Apple_Terminal":
		return "Fn"
	case "iTerm.app":
		return "Option"
	}
	return ""
}

// openPanel takes the screen for the panel, and reports whether it could.
func (s *session) openPanel() bool {
	if s.panel != nil {
		return true
	}
	cols, rows, ok := s.host.size()
	if !ok {
		cols, rows = s.termCols, s.rows
	}
	if !term.PanelFits(cols) {
		s.flash(fmt.Sprintf("The side panel needs a terminal at least %d columns wide, and this one has %d.", term.PanelMinCols, cols))
		return false
	}
	p, err := s.host.openPanel(cols, rows)
	if err != nil {
		s.notice(agent.LevelWarning, "The side panel could not be opened: "+err.Error())
		return false
	}
	// (The last login, which the panel's head says, as the bar's card does
	// in tmux: asked once, as it opens.)
	s.panelLogin = ""
	if s.loginOf != nil {
		s.panelLogin = s.loginOf()
	}
	s.panel, s.r = p, p
	s.termCols, s.rows = cols, rows
	left, _ := p.Size()
	s.relayout(left)
	s.dirty = true
	return true
}

// closePanel gives the screen back and writes what was committed while the
// panel was on into the scrollback.
func (s *session) closePanel() {
	p := s.panel
	if p == nil {
		return
	}
	since, err := p.Close()
	s.keep(err)
	s.panel, s.r = nil, s.inline
	if cols, rows, ok := s.host.size(); ok {
		s.termCols, s.rows = cols, rows
	}
	s.keep(s.inline.Resize(s.termCols, s.rows))
	if len(since) > 0 {
		s.keep(s.inline.Commit(since...))
	}
	s.relayout(s.termCols)
	s.dirty = true
}

// scrollPanel scrolls the panel's view rows rows back (forward when rows
// is negative).
func (s *session) scrollPanel(rows int) {
	if s.panel != nil {
		s.panel.Scroll(rows)
	}
}

// panelLines are what the panel shows, from its top: the day, as gnosh's
// bar opened says it in tmux (sidecard.go), then the session's artifacts,
// then the files it changed. width is the room for text.
func (s *session) panelLines(width int) []string {
	st := newSideStyle(&s.th)
	var lines []string
	for i, l := range dayLines(s.now(), s.panelLogin) {
		for j, row := range wrap(s.m, l, width, "", "  ") {
			switch {
			case i == 0 && j == 0:
				lines = append(lines, st.name.Render(row))
			case i == 1:
				lines = append(lines, st.gold.Render(row))
			default:
				lines = append(lines, st.quiet.Render(row))
			}
		}
	}
	side, _ := sideLines(&s.th, s.m, s.cwd, s.home, s.deliv, s.changed, width, panelDeliverables, panelFiles)
	return append(append(lines, ""), side...)
}

// chunks cuts text into pieces of at most n characters.
func chunks(text string, n int) []string {
	var out []string
	for text != "" {
		if utf8.RuneCountInString(text) <= n {
			return append(out, text)
		}
		i, count := 0, 0
		for i < len(text) && count < n {
			_, size := utf8.DecodeRuneInString(text[i:])
			i += size
			count++
		}
		out = append(out, text[:i])
		text = text[i:]
	}
	return out
}

// cutStart keeps the end of a path that is too long for room cells, with
// "…" in front: the file's own name is what matters.
func cutStart(text string, room int, width func(string) int) string {
	if room < 2 || width(text) <= room {
		return text
	}
	dots := width("…")
	for i := range text {
		if i > 0 && width(text[i:])+dots <= room {
			return "…" + text[i:]
		}
	}
	return "…"
}
