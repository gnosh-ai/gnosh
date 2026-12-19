//go:build unix

package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// sideLook is how often the side pane looks at its file, and whether the
// gnosh that writes it is still there.
const sideLook = 250 * time.Millisecond

// sideNoteFor is how long what the side pane says of a click stays on its
// last row.
const sideNoteFor = 4 * time.Second

// SidePaneMain is gnosh --side-pane=<file> (IsSidePane): the program of the
// side pane a gnosh in tmux opened beside its own pane (sidepane.go). It
// shows what the file says, anew whenever the file changes, until q, or
// until the gnosh that writes the file is gone. It returns the program's
// exit status.
func SidePaneMain(args []string) int {
	if !IsSidePane(args) {
		fmt.Fprintln(os.Stderr, "gnosh: "+SidePaneFlag+"=<file> is the only way the side panel is started")
		return 2
	}
	t, err := term.Open(os.Stdin, os.Stdout, term.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, "gnosh: the side panel has no terminal to draw on:", err)
		return 1
	}
	defer t.Close()
	defer t.RestoreOnPanic()
	cols, rows, err := t.Size()
	if err != nil || cols < 1 || rows < 1 {
		cols, rows = 40, 24
	}
	var m text.Metrics
	p, err := term.OpenView(t, cols, rows, m.Width, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gnosh: the side panel could not take the screen:", err)
		return 1
	}
	defer p.Close()
	v := &sideView{
		p: p, m: m, rows: rows, file: strings.TrimPrefix(args[0], SidePaneFlag+"="), now: time.Now,
		copy:  func(words string) bool { return copyHere(words, os.Getenv) },
		osc:   func(seq string) error { _, err := t.WriteString(seq); return err },
		focus: func(pane string) { _, _ = tmuxPane{pane: pane}.run("select-pane", "-t", pane) },
		alive: processAlive,
	}
	tick := time.NewTicker(sideLook)
	defer tick.Stop()
	return v.run(t.Events(), tick.C)
}

// processAlive reports whether the process pid is still there.
func processAlive(pid int) bool {
	err := unix.Kill(pid, 0)
	return err == nil || errors.Is(err, unix.EPERM)
}

// sideView is the side pane's program at work: the screen it draws on, the
// file it shows, and how it reaches the clipboard and tmux.
type sideView struct {
	p    *term.Panel
	m    text.Metrics
	rows int
	file string
	// data is what the file said when it was read last, and stamp which
	// version of the file that was; read says it has been read.
	data  sideFile
	stamp fileStamp
	read  bool
	// th is the look data gives, and at the artifact each line drawn
	// shows (sideLines).
	th Theme
	at []int
	// note is what the last row says of the last click, until noteUntil.
	note      string
	noteUntil time.Time
	now       func() time.Time
	// copy puts words on the clipboard the way gnosh's own copy does, and
	// reports whether that took them; osc writes a sequence to the
	// terminal, for the clipboard where nothing else took them; focus gives
	// the keys back to gnosh's pane; alive says whether a process is there.
	copy  func(words string) bool
	osc   func(seq string) error
	focus func(pane string)
	alive func(pid int) bool
}

// fileStamp tells one version of a file from the next: a new version is
// a new file renamed over the old one.
type fileStamp struct {
	mod  int64 // (in nanoseconds since 1970)
	size int64
	ino  uint64
}

// run takes in the terminal's events and looks at the file at each tick,
// until the pane is to close. It returns the program's exit status.
func (v *sideView) run(events <-chan term.Event, tick <-chan time.Time) int {
	v.load()
	v.draw()
	for {
		select {
		case ev, ok := <-events:
			if !ok || v.input(ev) {
				return 0
			}
		case <-tick:
			if v.gone() {
				return 0
			}
			news := v.load()
			if news || v.note != "" && !v.now().Before(v.noteUntil) {
				if !v.now().Before(v.noteUntil) {
					v.note = ""
				}
				v.draw()
			}
		}
	}
}

// load reads the file when it changed, and reports whether it did. A file
// that cannot be read or makes no sense leaves what was shown as it was.
func (v *sideView) load() bool {
	fi, err := os.Stat(v.file)
	if err != nil {
		return false
	}
	st := fileStamp{mod: fi.ModTime().UnixNano(), size: fi.Size()}
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
		st.ino = uint64(sys.Ino)
	}
	if v.read && st == v.stamp {
		return false
	}
	data, err := os.ReadFile(v.file)
	if err != nil {
		return false
	}
	var f sideFile
	if json.Unmarshal(data, &f) != nil {
		return false
	}
	v.data, v.stamp, v.read = f, st, true
	v.th = f.look()
	return true
}

// gone reports whether the pane has nothing more to show: its file was
// taken away, or the gnosh that writes it is gone.
func (v *sideView) gone() bool {
	if _, err := os.Stat(v.file); errors.Is(err, fs.ErrNotExist) {
		return true
	}
	return v.read && v.data.Owner > 0 && !v.alive(v.data.Owner)
}

// draw lays out what the file says, and the last row.
func (v *sideView) draw() {
	cols, _ := v.p.Size()
	lines, at := sideLines(&v.th, v.m, v.data.Cwd, v.data.Home, v.data.Artifacts, v.data.changes(), cols, 0, paneFiles)
	v.at = at
	v.p.SetStill(true)
	last := "click an artifact to copy its address · q closes"
	if v.note != "" {
		last = v.note
	}
	_ = v.p.SetView(lines, []string{fit(v.m, v.th.Quiet.Render(oneLine(last)), cols)}, -1, 0)
}

// input takes in one thing the terminal reported, and reports whether the
// pane is to close.
func (v *sideView) input(ev term.Event) bool {
	switch ev := ev.(type) {
	case term.Resize:
		v.rows = ev.Rows
		_ = v.p.Resize(ev.Cols, ev.Rows)
		v.draw()
	case term.Key:
		switch {
		case typedRune(ev, 'q'), ev.IsKey(term.KeyEscape, 0), ev.Is('c', term.ModCtrl):
			return true
		case ev.IsKey(term.KeyUp, 0), typedRune(ev, 'k'):
			v.p.Scroll(1)
		case ev.IsKey(term.KeyDown, 0), typedRune(ev, 'j'):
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
		switch {
		case ev.Action == term.MouseWheelUp:
			v.p.Scroll(3)
		case ev.Action == term.MouseWheelDown:
			v.p.Scroll(-3)
		case ev.Action == term.MousePress && ev.Button == 1:
			v.click(ev.Col, ev.Row)
		}
	}
	return false
}

// click takes a click at col, row: on an artifact, its address goes on the
// clipboard (or its file, when it has no address), the last row says so,
// and the keys go back to gnosh's pane, where the person was typing.
func (v *sideView) click(col, row int) {
	if row >= v.rows {
		// (The last row says what the pane does.)
		return
	}
	line, _, _, ok := v.p.Spot(col, row)
	if !ok || line >= len(v.at) || v.at[line] < 0 || v.at[line] >= len(v.data.Artifacts) {
		return
	}
	d := v.data.Artifacts[v.at[line]]
	words := sideCopy(d)
	switch {
	case words == "":
		v.say("“" + oneLine(d.Label) + "” is pending: nothing to copy yet.")
	case v.copy(words) || v.osc(term.ClipboardWrite(words)) == nil:
		what := "address"
		if d.URL == "" {
			what = "path"
		}
		v.say("Copied the " + what + " of “" + oneLine(d.Label) + "”.")
	default:
		v.say("“" + oneLine(d.Label) + "” could not be copied.")
	}
	if v.data.Pane != "" {
		v.focus(v.data.Pane)
	}
}

// say puts words on the last row for a while.
func (v *sideView) say(words string) {
	v.note, v.noteUntil = words, v.now().Add(sideNoteFor)
	v.draw()
}
