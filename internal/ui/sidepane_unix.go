//go:build unix

package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// sideLook is how often the strip looks at its file and whether the gnosh
// that writes it is still there, and how often a pending artifact's mark
// twinkles.
const sideLook = 250 * time.Millisecond

// sideNoteFor is how long what the strip says of a click stays.
const sideNoteFor = 3 * time.Second

// The glint on the wordmark (Jae, 20 December 2026: "the header bar should
// have the gnosh logo, in color theme, animated occasionally"): one runs
// over it as the bar opens, when an artifact comes, and every sideGlintEvery
// besides. It takes sideGlintFor, drawn every sideGlintFrame; between glints
// the bar is drawn only when what it shows changes, the minute among it.
const (
	sideGlintEvery = 5 * time.Minute
	sideGlintFor   = 1200 * time.Millisecond
	sideGlintFrame = 40 * time.Millisecond
)

// SidePaneMain is gnosh --side-pane=<file> (IsSidePane): the program of the
// bar a gnosh in tmux opened above its own pane (sidepane.go). It shows what
// the file says, anew whenever the file changes, until q with the dropdown
// closed, or until the gnosh that writes the file is gone. It returns the
// program's exit status.
func SidePaneMain(args []string) int {
	if !IsSidePane(args) {
		fmt.Fprintln(os.Stderr, "gnosh: "+SidePaneFlag+"=<file> is the only way gnosh's bar is started")
		return 2
	}
	t, err := term.Open(os.Stdin, os.Stdout, term.Options{})
	if err != nil {
		fmt.Fprintln(os.Stderr, "gnosh: gnosh's bar has no terminal to draw on:", err)
		return 1
	}
	defer t.Close()
	defer t.RestoreOnPanic()
	cols, rows, err := t.Size()
	if err != nil || cols < 1 || rows < 1 {
		cols, rows = 80, 1
	}
	var m text.Metrics
	p, err := term.OpenView(t, cols, rows, m.Width, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gnosh: gnosh's bar could not take its pane:", err)
		return 1
	}
	defer p.Close()
	own := tmuxPane{pane: os.Getenv("TMUX_PANE")}
	v := &sideView{
		p: p, m: m, cols: cols, rows: rows, want: rows,
		file: strings.TrimPrefix(args[0], SidePaneFlag+"="), now: time.Now, lastLogin: lastLogin,
		copy:  func(words string) bool { return copyHere(words, os.Getenv) },
		osc:   func(seq string) error { _, err := t.WriteString(seq); return err },
		focus: func(pane string) { _, _ = tmuxPane{pane: pane}.run("select-pane", "-t", pane) },
		mouse: own.mouse,
		alive: processAlive,
		resize: func(n int) {
			if own.pane != "" {
				_, _ = own.run("resize-pane", "-t", own.pane, "-y", strconv.Itoa(n))
			}
		},
		most: func() int {
			out, err := own.run("display-message", "-p", "-t", own.pane, "#{window_height}")
			if n, perr := strconv.Atoi(strings.TrimSpace(out)); err == nil && perr == nil && n > 0 {
				return n
			}
			return 24
		},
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

// sideView is the strip's program at work: the screen it draws on, the file
// it shows, whether the dropdown is open, and how it reaches the clipboard
// and tmux.
type sideView struct {
	p          *term.Panel
	m          text.Metrics
	cols, rows int
	file       string
	// data is what the file said when it was read last, and stamp which
	// version of the file that was; read says it has been read.
	data  sideFile
	stamp fileStamp
	read  bool
	// th is the look data gives.
	th Theme
	// open says the dropdown is open; top is the first artifact it shows,
	// counted from the newest; frame turns a pending artifact's mark; want
	// is how many rows tmux was last asked to give the strip.
	open      bool
	top       int
	frame     int
	want      int
	hits      []sideHit
	note      string
	noteUntil time.Time
	now       func() time.Time
	// copy puts words on the clipboard the way gnosh's own copy does, and
	// reports whether that took them; osc writes a sequence to the
	// terminal, for the clipboard where nothing else took them; focus gives
	// the keys back to gnosh's pane; alive says whether a process is there;
	// resize asks tmux for that many rows; most is how many rows the window
	// has.
	copy   func(words string) bool
	osc    func(seq string) error
	focus  func(pane string)
	alive  func(pid int) bool
	resize func(rows int)
	most   func() int
	// mouse asks tmux whether its mouse is on, which the card's foot goes by,
	// and clicks is what it said last: as the card opened, and at each minute
	// it stays open, for the person who turns the mouse on or off meanwhile.
	mouse  func() bool
	clicks bool
	// login is what last(1) said of the newest login (lastlogin.go), which
	// lastLogin asks it, away from the strip's own work (askLogin); logins
	// brings the answer, and asking says one is awaited.
	login     string
	lastLogin func() string
	logins    chan string
	asking    bool
	// glintFrom is when the glint on the wordmark began (zero: none has),
	// glintNext when the next is to begin (zero: none is); minute is the
	// minute the bar was last drawn in.
	glintFrom, glintNext time.Time
	minute               int64
}

// fileStamp tells one version of a file from the next: a new version is
// a new file renamed over the old one.
type fileStamp struct {
	mod  int64 // (in nanoseconds since 1970)
	size int64
	ino  uint64
}

// run takes in the terminal's events and looks at the file at each tick,
// until the strip is to close; while a glint runs, it draws it at its own
// pace. It returns the program's exit status.
func (v *sideView) run(events <-chan term.Event, tick <-chan time.Time) int {
	v.load()
	v.askLogin()
	v.glintNext = v.now()
	v.fit()
	v.draw()
	var frames *time.Ticker
	defer func() {
		if frames != nil {
			frames.Stop()
		}
	}()
	for {
		var frame <-chan time.Time
		if frames != nil {
			frame = frames.C
		}
		select {
		case ev, ok := <-events:
			if !ok || v.input(ev) {
				return 0
			}
		case login := <-v.logins:
			v.tookLogin(login)
		case <-frame:
			v.draw()
			if !v.glinting() {
				frames.Stop()
				frames = nil
			}
		case <-tick:
			if v.gone() {
				return 0
			}
			if v.beat() && frames == nil {
				frames = time.NewTicker(sideGlintFrame)
			}
		}
	}
}

// beat is the strip's work at each tick: it reads the file when it changed,
// turns a pending artifact's mark, lets a note fade, and starts a glint when
// one is due (a new artifact brings one on); it draws what changed, a new
// minute among it, at which an open card asks about tmux's mouse again. It
// reports whether a glint began.
func (v *sideView) beat() bool {
	before := len(v.data.Artifacts)
	news := v.load()
	if news {
		v.fit()
		if len(v.data.Artifacts) > before {
			v.glintNext = v.now()
		}
	}
	v.frame++
	now := v.now()
	faded := v.note != "" && !now.Before(v.noteUntil)
	if faded {
		v.note = ""
	}
	began := false
	if !v.glintNext.IsZero() && !now.Before(v.glintNext) && v.th.Profile != text.NoColor {
		v.glintFrom, v.glintNext = now, now.Add(sideGlintEvery)
		began = true
	}
	minute := now.Unix()/60 != v.minute
	if minute && v.open {
		v.clicks = v.mouse()
	}
	if news || faded || began || v.pending() || minute {
		v.draw()
	}
	return began
}

// glint is where the glint is on the wordmark now, in letters from its
// first: it comes in from the left and goes out at the right over
// sideGlintFor. It is NaN when none runs.
func (v *sideView) glint() float64 {
	if v.glintFrom.IsZero() {
		return math.NaN()
	}
	p := float64(v.now().Sub(v.glintFrom)) / float64(sideGlintFor)
	if p < 0 || p >= 1 {
		return math.NaN()
	}
	n := 0
	for range text.Graphemes(v.th.Name) {
		n++
	}
	return -2.5 + p*float64(n+4)
}

// glinting reports whether a glint runs now.
func (v *sideView) glinting() bool { return !math.IsNaN(v.glint()) }

// askLogin asks last(1) for the newest login, away from the strip's work,
// unless an answer is awaited already.
func (v *sideView) askLogin() {
	if v.lastLogin == nil || v.asking {
		return
	}
	if v.logins == nil {
		v.logins = make(chan string, 1)
	}
	v.asking = true
	ask, to := v.lastLogin, v.logins
	go func() { to <- ask() }()
}

// tookLogin takes in what last(1) said: an open card gives the line a row,
// or takes the row back.
func (v *sideView) tookLogin(login string) {
	v.asking = false
	if login == v.login {
		return
	}
	v.login = login
	v.fit()
	v.draw()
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

// gone reports whether the strip has nothing more to show: its file was
// taken away, or the gnosh that writes it is gone.
func (v *sideView) gone() bool {
	if _, err := os.Stat(v.file); errors.Is(err, fs.ErrNotExist) {
		return true
	}
	return v.read && v.data.Owner > 0 && !v.alive(v.data.Owner)
}

// pending reports whether an artifact is being made, whose mark twinkles.
func (v *sideView) pending() bool {
	for _, it := range v.data.Artifacts {
		if it.Pending || !it.Delivered() {
			return true
		}
	}
	return false
}

// fit asks tmux for the rows the strip wants: one closed, the card's open.
func (v *sideView) fit() {
	want := 1
	if v.open {
		want = sideRows(true, len(dayLines(v.now(), v.login)), len(v.data.Artifacts), v.most())
	}
	if want != v.want {
		v.want = want
		v.resize(want)
	}
}

// draw lays the strip out: the card when the dropdown is open and has the
// rows for it, the one row otherwise.
func (v *sideView) draw() {
	items := v.data.Artifacts
	now := v.now()
	glint := v.glint()
	var lines []string
	if v.open && v.rows >= 3 {
		day := dayLines(now, v.login)
		_, body := cardRows(v.rows, len(day))
		v.top = min(max(v.top, 0), max(len(items)-body, 0))
		lines, v.hits = sideCard(&v.th, v.m, items, v.cols, v.rows, v.top, v.frame, v.note, day, glint, v.clicks)
	} else {
		row, hits := sideBadge(&v.th, v.m, items, v.cols, v.frame, v.note, now, glint)
		lines, v.hits = []string{row}, hits
	}
	v.minute = now.Unix() / 60
	for len(lines) < v.rows {
		lines = append(lines, "")
	}
	v.p.SetStill(true)
	_ = v.p.SetView(lines[:max(v.rows, 1)], nil, -1, 0)
}

// input takes in one thing the terminal reported, and reports whether the
// strip is to close.
func (v *sideView) input(ev term.Event) bool {
	switch ev := ev.(type) {
	case term.Resize:
		v.cols, v.rows = ev.Cols, ev.Rows
		_ = v.p.Resize(ev.Cols, ev.Rows)
		if ev.Rows != v.want {
			// tmux shares a window's new rows among its panes, the strip's
			// among them: it asks again for the rows it wants (on the
			// machine at home, after a resize, the closed bar stood two
			// rows tall, the second blank).
			v.resize(v.want)
		}
		v.draw()
	case term.Key:
		switch {
		case typedRune(ev, 'q'), ev.IsKey(term.KeyEscape, 0), ev.Is('c', term.ModCtrl):
			if !v.open {
				return true
			}
			v.toggle()
		case ev.IsKey(term.KeyEnter, 0), typedRune(ev, ' '):
			v.toggle()
		case ev.IsKey(term.KeyUp, 0), typedRune(ev, 'k'):
			v.scroll(-1)
		case ev.IsKey(term.KeyDown, 0), typedRune(ev, 'j'):
			v.scroll(1)
		}
	case term.Mouse:
		switch {
		case ev.Action == term.MouseWheelUp:
			v.scroll(-1)
		case ev.Action == term.MouseWheelDown:
			v.scroll(1)
		case ev.Action == term.MousePress:
			if ev.Button == 1 {
				v.click(ev.Col, ev.Row)
			}
			// tmux gives the keys to the pane a button is pressed in, the
			// strip's too, whichever button and whatever is under it: they
			// go back to gnosh's pane, where the person types.
			if v.data.Pane != "" {
				v.focus(v.data.Pane)
			}
		}
	}
	return false
}

// toggle opens the dropdown, or closes it. Opened, it asks for the last
// login anew, and whether tmux's mouse is on.
func (v *sideView) toggle() {
	v.open, v.top = !v.open, 0
	if v.open {
		v.clicks = v.mouse()
		v.askLogin()
	}
	v.fit()
	v.draw()
}

// scroll moves the open dropdown's list by n artifacts.
func (v *sideView) scroll(n int) {
	if v.open {
		v.top += n
		v.draw()
	}
}

// click takes a click at col, row: on the wordmark, the count, the time or
// the card's head the dropdown opens or closes, and on an artifact its
// address goes on the clipboard (its file when it has no address).
func (v *sideView) click(col, row int) {
	h, ok := hitAt(v.hits, col, row)
	if !ok {
		return
	}
	items := v.data.Artifacts
	switch {
	case h.toggle:
		v.toggle()
	case h.item >= 0 && h.item < len(items):
		it := items[h.item]
		words := sideCopy(it.Deliverable)
		switch {
		case words == "":
			v.say("“" + oneLine(it.Label) + "” is still being made")
		case v.copy(words) || v.osc(term.ClipboardWrite(words)) == nil:
			v.say("copied ✓ " + sideWhere(it))
		default:
			v.say("“" + oneLine(it.Label) + "” could not be copied")
		}
	}
}

// say puts words in the strip for a while.
func (v *sideView) say(words string) {
	v.note, v.noteUntil = words, v.now().Add(sideNoteFor)
	v.draw()
}
