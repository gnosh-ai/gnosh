//go:build unix

package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// alive reports whether the process pid is still there.
func alive(pid int) bool { return processAlive(pid) }

// mine reports whether a file is this user's.
func mine(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// readPlain reads a plain file of this user's, of at most most bytes,
// opened without following a link (errNotPlain for anything else).
func readPlain(path string, most int64) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ELOOP) {
		return nil, errNotPlain
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > most || !mine(fi) {
		return nil, errNotPlain
	}
	data, err := io.ReadAll(io.LimitReader(f, most+1))
	if err == nil && int64(len(data)) > most {
		return nil, errNotPlain
	}
	return data, err
}

// ThoughtMain is gnosh --thought (IsThought): the program of the popup tmux
// opens at a click on a thought's line (thought.go). It shows the thought
// whose link tmux says was clicked last, until q, and returns the
// program's exit status.
func ThoughtMain(args []string) int {
	if !IsThought(args) {
		fmt.Fprintln(os.Stderr, "gnosh: "+ThoughtFlag+" is how a popup of tmux's shows a thought, and takes nothing more")
		return 2
	}
	t, err := term.Open(os.Stdin, os.Stdout, term.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, "gnosh: the thought has no terminal to be shown on:", err)
		return 1
	}
	defer t.Close()
	defer t.RestoreOnPanic()
	cols, rows, err := t.Size()
	if err != nil || cols < 1 || rows < 1 {
		cols, rows = 80, 24
	}
	var m text.Metrics
	p, err := term.OpenView(t, cols, rows, m.Width, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gnosh: the thought could not take its popup:", err)
		return 1
	}
	defer p.Close()
	v := &thoughtView{
		p: p, m: m, cols: cols, rows: rows, now: time.Now,
		copy: func(words string) bool { return copyHere(words, os.Getenv) },
		osc:  func(seq string) error { _, err := t.WriteString(seq); return err },
	}
	link, err := tmuxPane{}.run("show-options", "-gqv", clickedOption)
	if err != nil {
		v.show(thoughtFile{}, "tmux did not say which thought was clicked: "+err.Error())
	} else {
		v.show(readThought(link))
	}
	return v.run(t.Events())
}

// thoughtView is a thought's popup at work: the screen it draws on, the
// thought, what its last row says, and a drag over it.
type thoughtView struct {
	p          *term.Panel
	m          text.Metrics
	cols, rows int
	th         Theme
	f          thoughtFile
	// missing says why there is no thought to show.
	missing string
	// note is said on the last row, in place of the keys, until noteUntil.
	note      string
	noteUntil time.Time
	// drag says the person holds the button down over the view, marking
	// text from where they pressed (anchorLine, anchorCell); moved says the
	// mouse has left the cell it was pressed in. clicks counts the presses
	// at one cell in quick succession: two mark a word, three a line.
	drag, moved            bool
	anchorLine, anchorCell int
	clicks                 int
	pressAt                time.Time
	pressCol, pressRow     int
	// copy puts words on the clipboard the way gnosh's own copy does, and
	// reports whether that took them; osc writes a sequence to the
	// terminal, for the clipboard where nothing else took them.
	copy func(words string) bool
	osc  func(seq string) error
	now  func() time.Time
}

// thoughtNoteFor is how long a note stays on the last row.
const thoughtNoteFor = 4 * time.Second

// show lays out the thought f, or, when missing says why there is none,
// that; and goes to the top.
func (v *thoughtView) show(f thoughtFile, missing string) {
	v.f, v.missing = f, missing
	if missing == "" {
		v.th = f.look()
	} else {
		// (tmux gives the colours to the terminal as it takes them.)
		v.th = DefaultTheme(text.TrueColor)
	}
	v.p.SetStill(true)
	v.lay()
	v.p.ScrollTo(0)
}

// lay lays the thought out at the popup's width, and its last row.
func (v *thoughtView) lay() {
	_ = v.p.SetLines(thoughtPage(&v.th, v.m, v.f, v.missing, v.cols)...)
	v.foot()
}

// thoughtPage is what a thought's popup shows, cols wide: what the line in
// the chat said of it, when, and the thought; or why there is none.
func thoughtPage(th *Theme, m text.Metrics, f thoughtFile, missing string, cols int) []string {
	if missing != "" {
		return wrap(m, th.NoteText.Render(missing), cols, " ", " ")
	}
	head := th.Thinking.Render(th.ThinkMark+" "+oneLine(f.Head)) +
		th.Quiet.Render(th.Sep+f.When.Local().Format("Mon 2 Jan 15:04:05"))
	out := []string{fit(m, head, cols), ""}
	body := thoughtLines(th, m, f.Text, cols)
	if len(body) == 0 {
		body = []string{th.Quiet.Render("(no words)")}
	}
	return append(out, body...)
}

// foot draws the last row: a note while one stands, and else the keys.
func (v *thoughtView) foot() {
	row := v.th.Quiet.Render(strings.Join([]string{"q closes", "↑ ↓ PgUp PgDn scroll", "drag to copy", "c copies it all"}, v.th.Sep))
	if v.note != "" && v.now().Before(v.noteUntil) {
		row = v.th.Hint.Render(oneLine(v.note))
	} else {
		v.note = ""
	}
	_ = v.p.SetLive([]string{fit(v.m, row, v.cols)}, -1, 0)
}

// say puts words on the last row for a while.
func (v *thoughtView) say(words string) {
	v.note, v.noteUntil = words, v.now().Add(thoughtNoteFor)
	v.foot()
}

// run takes in the terminal's events until the popup is to close, and
// returns the program's exit status.
func (v *thoughtView) run(events <-chan term.Event) int {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case ev, ok := <-events:
			if !ok || v.input(ev) {
				return 0
			}
		case <-tick.C:
			if v.note != "" && !v.now().Before(v.noteUntil) {
				v.foot()
			}
		}
	}
}

// input takes in one thing the terminal reported, and reports whether the
// popup is to close.
func (v *thoughtView) input(ev term.Event) bool {
	switch ev := ev.(type) {
	case term.Resize:
		v.cols, v.rows = ev.Cols, ev.Rows
		_ = v.p.Resize(ev.Cols, ev.Rows)
		v.lay()
	case term.Key:
		switch {
		case typedRune(ev, 'q'), ev.IsKey(term.KeyEscape, 0), ev.Is('c', term.ModCtrl):
			return true
		case typedRune(ev, 'c'):
			v.copyAll()
		case ev.IsKey(term.KeyUp, 0), typedRune(ev, 'k'):
			v.p.Scroll(1)
		case ev.IsKey(term.KeyDown, 0), typedRune(ev, 'j'), ev.IsKey(term.KeyEnter, 0):
			v.p.Scroll(-1)
		case ev.IsKey(term.KeyPageUp, 0), typedRune(ev, 'b'):
			v.p.Scroll(v.p.Page())
		case ev.IsKey(term.KeyPageDown, 0), typedRune(ev, ' '):
			v.p.Scroll(-v.p.Page())
		case ev.IsKey(term.KeyHome, 0), typedRune(ev, 'g'):
			v.p.ScrollTo(0)
		case ev.IsKey(term.KeyEnd, 0), typedRune(ev, 'G'):
			v.p.Scroll(-1 << 30)
		}
	case term.Mouse:
		v.mouse(ev)
	}
	return false
}

// mouse takes in what the mouse did: the wheel scrolls, and a drag with the
// first button marks text, which goes on the clipboard when the button is
// let go, as in the transcript view (transcript.go's viewMouse). Two presses
// at one cell mark a word, three a line.
func (v *thoughtView) mouse(ev term.Mouse) {
	switch ev.Action {
	case term.MouseWheelUp:
		v.p.Scroll(3)
	case term.MouseWheelDown:
		v.p.Scroll(-3)
	case term.MousePress:
		if ev.Button != 1 {
			return
		}
		line, cell, _, ok := v.p.Spot(ev.Col, ev.Row)
		if !ok {
			return
		}
		now := v.now()
		if ev.Col == v.pressCol && ev.Row == v.pressRow && now.Sub(v.pressAt) <= multiClick {
			v.clicks++
		} else {
			v.clicks = 1
		}
		v.pressAt, v.pressCol, v.pressRow = now, ev.Col, ev.Row
		v.drag, v.moved, v.anchorLine, v.anchorCell = true, false, line, cell
		switch v.clicks {
		case 1:
			v.p.ClearSelection()
		case 2:
			_, _, _ = v.p.SelectWord(line, cell)
		default:
			_ = v.p.SelectLine(line)
		}
	case term.MouseMotion:
		if ev.Button != 1 || !v.drag {
			return
		}
		line, cell, edge, ok := v.p.Spot(ev.Col, ev.Row)
		if !ok {
			return
		}
		if edge != 0 && v.p.Scroll(-edge) {
			line, cell, _, _ = v.p.Spot(ev.Col, ev.Row)
		}
		if !v.moved && line == v.anchorLine && cell == v.anchorCell {
			return
		}
		v.moved = true
		_ = v.p.Select(v.anchorLine, v.anchorCell, line, cell)
	case term.MouseRelease:
		if !v.drag {
			return
		}
		v.drag = false
		if v.moved || v.clicks > 1 {
			v.put(v.p.Selected(), "what you marked")
		}
	}
}

// copyAll puts the whole thought on the clipboard.
func (v *thoughtView) copyAll() {
	if v.missing != "" {
		return
	}
	v.put(v.f.Text, "the thought")
}

// put puts words on the clipboard, and says on the last row whether
// something took them: gnosh's own copy (tmux's buffer, the machine's
// clipboard), or else only the terminal was asked (UI-10).
func (v *thoughtView) put(words, what string) {
	switch {
	case strings.TrimSpace(words) == "":
		v.say("Nothing was copied: there are no words in " + what + ".")
	case v.copy(words):
		v.say("Copied " + what + ": " + count(len([]rune(words)), "character", "characters") + ".")
	case v.osc(term.ClipboardWrite(words)) == nil:
		v.say("Asked the terminal to copy " + what + " (some terminals do not).")
	default:
		v.say(what + " could not be copied.")
	}
}
