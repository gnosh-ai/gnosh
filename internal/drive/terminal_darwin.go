package drive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// appleTerminal is Apple's Terminal as a link drives it, through osascript
// (JavaScript for Automation): it opens windows, reads what they show, types
// lines into them, and signals what runs in front in them, through their
// terminal device. It touches only the windows its links opened, each known
// by Terminal's own id of the window and the device of its tab together: a
// device's name is given to the next terminal once its own is closed, and
// that may be one of the person's own; a window's id is not given again.
type appleTerminal struct {
	osascript string
	// title begins each window's title: the far machine it was opened for.
	title string

	mu     sync.Mutex
	opened map[string]*openedWindow // by the device's name, ttys012
	order  []string
}

// openedWindow is a window a link opened: Terminal's id of it, and what was
// run in it.
type openedWindow struct {
	win     int
	command string
}

// NewTerminal is Apple's Terminal, its windows' titles beginning with
// title; nil where osascript or Terminal is not there.
func NewTerminal(title string) Terminal {
	p, err := exec.LookPath("osascript")
	if err != nil {
		return nil
	}
	if _, err := os.Stat("/System/Applications/Utilities/Terminal.app"); err != nil {
		return nil
	}
	return &appleTerminal{osascript: p, title: title, opened: map[string]*openedWindow{}}
}

// The scripts. Each takes what it works on as arguments, never as its
// text, and finds a tab by its window's id and its device, both.
const (
	// runScript opens a window that runs argv[0] in the person's shell,
	// titled argv[1], says its device and window, and puts the window that
	// was in front back in front, so that what the person types goes on
	// where it went.
	runScript = `function run(argv) {
  const T = Application("Terminal");
  let front = null;
  try { if (T.windows.length > 0) front = T.windows[0].id(); } catch (e) {}
  const tab = T.doScript(argv[0]);
  const tty = tab.tty();
  try { tab.customTitle = argv[1]; tab.titleDisplaysCustomTitle = true; } catch (e) {}
  let win = 0;
  const ids = T.windows.id(), ttys = T.windows.tabs.tty();
  for (let i = 0; i < ids.length; i++) { if (ttys[i].indexOf(tty) >= 0) { win = ids[i]; break; } }
  if (front !== null && front !== win) { try { T.windows.byId(front).frontmost = true; } catch (e) {} }
  return JSON.stringify({tty: tty, win: win});
}`
	// find is the tab of the device tty in the window of the id win, or
	// null: shared by the scripts after it.
	find = `function find(T, win, tty) {
  let w;
  try { w = T.windows.byId(win); w.id(); } catch (e) { return null; }
  const ttys = w.tabs.tty();
  for (let j = 0; j < ttys.length; j++) { if (ttys[j] === tty) return {w: w, tab: w.tabs[j], tabs: ttys.length}; }
  return null;
}
`
	// stateScript says, of each window argv[0] lists ({tty, win}), whether
	// it is busy and what runs in it; and what the one of the device argv[1]
	// holds.
	stateScript = find + `function run(argv) {
  const T = Application("Terminal");
  const out = {};
  for (const want of JSON.parse(argv[0])) {
    const f = find(T, want.win, want.tty);
    if (!f) continue;
    try {
      const st = {busy: f.tab.busy(), processes: f.tab.processes()};
      if (want.tty === argv[1]) st.history = f.tab.history();
      out[want.tty] = st;
    } catch (e) {}
  }
  return JSON.stringify(out);
}`
	// typeScript types the line argv[2] into the tab of the device argv[1]
	// in the window argv[0]: Terminal ends it with Enter.
	typeScript = find + `function run(argv) {
  const T = Application("Terminal");
  const f = find(T, Number(argv[0]), argv[1]);
  if (!f) return "gone";
  T.doScript(argv[2], {in: f.tab});
  return "typed";
}`
	// closeScript closes the window argv[0] where its one tab is the device
	// argv[1]'s; a tab the person put beside it keeps the window open.
	closeScript = find + `function run(argv) {
  const T = Application("Terminal");
  const f = find(T, Number(argv[0]), argv[1]);
  if (!f) return "gone";
  if (f.tabs > 1) return "kept";
  f.w.close();
  return "closed";
}`
)

// scriptWait bounds one script.
const scriptWait = 20 * time.Second

// script runs the script src with args and returns what it printed. A word
// of gnosh's own goes before args, and the script's run is handed args
// alone: osascript reads what begins with - before its first plain word as
// options of its own, and a command the far side runs may begin so.
func (t *appleTerminal) script(ctx context.Context, src string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, scriptWait)
	defer cancel()
	src = strings.Replace(src, "function run(argv) {", "function run(all) { const argv = all.slice(1);", 1)
	cmd := exec.CommandContext(ctx, t.osascript, append([]string{"-l", "JavaScript", "-e", src, "gnosh"}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("Terminal did not do it: %s", strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("Terminal did not do it: %v", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// device is a window's name as a link gives it: its terminal device, such
// as ttys012.
var device = regexp.MustCompile(`^ttys[0-9]{3,4}$`)

// where is a window as the scripts find it.
type where struct {
	TTY string `json:"tty"`
	Win int    `json:"win"`
}

// window checks that name is a window a link opened, and says where it is.
func (t *appleTerminal) window(name string) (where, error) {
	name = strings.TrimPrefix(name, "/dev/")
	t.mu.Lock()
	o, ok := t.opened[name]
	t.mu.Unlock()
	if !device.MatchString(name) || !ok {
		return where{}, fmt.Errorf("%q is no window this machine opened for a link: list them with action list", name)
	}
	return where{TTY: "/dev/" + name, Win: o.win}, nil
}

// state is what a window shows, as stateScript says.
type state struct {
	Busy      bool     `json:"busy"`
	Processes []string `json:"processes"`
	History   string   `json:"history"`
}

// states says how the windows ws stand, and what the window of the device
// read holds. A window not in the answer is gone.
func (t *appleTerminal) states(ctx context.Context, ws []where, read string) (map[string]state, error) {
	want, _ := json.Marshal(ws)
	out, err := t.script(ctx, stateScript, string(want), read)
	if err != nil {
		return nil, err
	}
	var m map[string]state
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		return nil, fmt.Errorf("Terminal's answer could not be read: %v", err)
	}
	return m, nil
}

// look is the window w as it stands, with its last lines.
func (t *appleTerminal) look(ctx context.Context, w where, lines int) (Window, error) {
	name := strings.TrimPrefix(w.TTY, "/dev/")
	t.mu.Lock()
	win := Window{Window: name}
	if o := t.opened[name]; o != nil {
		win.Command = o.command
	}
	t.mu.Unlock()
	m, err := t.states(ctx, []where{w}, w.TTY)
	if err != nil {
		return win, err
	}
	st, ok := m[w.TTY]
	if !ok {
		win.Gone = true
		return win, nil
	}
	win.Busy, win.Programs = st.Busy, st.Processes
	win.Text, win.Cut = lastLines(st.History, lines)
	return win, nil
}

// waitFor waits until what runs in the window w ends, or wait is over, and
// then looks at it. What never seems to run is given a moment and a half to
// begin: it may have ended before it was looked at.
func (t *appleTerminal) waitFor(ctx context.Context, w where, wait time.Duration, lines int) (Window, error) {
	deadline := time.Now().Add(wait)
	begun := time.Now()
	seen := false
	for {
		m, err := t.states(ctx, []where{w}, "")
		if err != nil {
			return Window{}, err
		}
		st, ok := m[w.TTY]
		switch {
		case !ok:
			return t.look(ctx, w, lines)
		case st.Busy:
			seen = true
		case seen || time.Since(begun) > 1500*time.Millisecond:
			// It ended, or what ran ended before it was seen to run.
			return t.look(ctx, w, lines)
		}
		if time.Now().After(deadline) {
			return t.look(ctx, w, lines)
		}
		select {
		case <-ctx.Done():
			return Window{}, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// still says the window w is still there, the one a link opened: a device
// whose window went may be another's by now, and is not touched.
func (t *appleTerminal) still(ctx context.Context, w where) error {
	m, err := t.states(ctx, []where{w}, "")
	if err != nil {
		return err
	}
	if _, ok := m[w.TTY]; !ok {
		return fmt.Errorf("the window %s was closed: nothing in it was touched", strings.TrimPrefix(w.TTY, "/dev/"))
	}
	return nil
}

func (t *appleTerminal) Run(ctx context.Context, a TerminalArgs) (Window, error) {
	cmd := strings.TrimSpace(a.Command)
	if cmd == "" {
		return Window{}, errors.New("no command to run")
	}
	title := t.title
	if title == "" {
		title = "gnosh"
	}
	out, err := t.script(ctx, runScript, cmd, title+": "+oneLine(cmd))
	if err != nil {
		return Window{}, err
	}
	var w where
	if err := json.Unmarshal([]byte(out), &w); err != nil || !device.MatchString(strings.TrimPrefix(w.TTY, "/dev/")) || w.Win == 0 {
		return Window{}, fmt.Errorf("Terminal did not say which window it opened (%q)", out)
	}
	name := strings.TrimPrefix(w.TTY, "/dev/")
	t.mu.Lock()
	t.opened[name] = &openedWindow{win: w.Win, command: cmd}
	t.order = append(slices.DeleteFunc(t.order, func(s string) bool { return s == name }), name)
	t.mu.Unlock()
	return t.waitFor(ctx, w, waitOf(a, runWait), a.Lines)
}

func (t *appleTerminal) Read(ctx context.Context, a TerminalArgs) (Window, error) {
	w, err := t.window(a.Window)
	if err != nil {
		return Window{}, err
	}
	return t.look(ctx, w, a.Lines)
}

func (t *appleTerminal) Type(ctx context.Context, a TerminalArgs) (Window, error) {
	w, err := t.window(a.Window)
	if err != nil {
		return Window{}, err
	}
	out, err := t.script(ctx, typeScript, strconv.Itoa(w.Win), w.TTY, a.Text)
	if err != nil {
		return Window{}, err
	}
	if out == "gone" {
		return t.look(ctx, w, a.Lines)
	}
	return t.waitFor(ctx, w, waitOf(a, typeWait), a.Lines)
}

// keySignals are the signals TerminalKeys send.
var keySignals = map[string]syscall.Signal{"ctrl-c": syscall.SIGINT, "ctrl-z": syscall.SIGTSTP, `ctrl-\`: syscall.SIGQUIT}

func (t *appleTerminal) Key(ctx context.Context, a TerminalArgs) (Window, error) {
	w, err := t.window(a.Window)
	if err != nil {
		return Window{}, err
	}
	sig, ok := keySignals[strings.ToLower(a.Key)]
	if !ok {
		return Window{}, fmt.Errorf("%q is no key gnosh presses in a window: %s", a.Key, strings.Join(TerminalKeys, ", "))
	}
	if err := t.still(ctx, w); err != nil {
		return Window{}, err
	}
	pgrp, err := foreground(ctx, w.TTY)
	if err != nil {
		return Window{}, err
	}
	if err := syscall.Kill(-pgrp, sig); err != nil {
		return Window{}, fmt.Errorf("the signal did not go: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	return t.look(ctx, w, a.Lines)
}

// foreground is the process group in front in the terminal of dev: what a
// key pressed there would signal. macOS tells it only to a process whose own
// terminal that is (tcgetpgrp), so it is asked of ps, which says it of each
// process on the terminal (tpgid).
func foreground(ctx context.Context, dev string) (int, error) {
	out, err := exec.CommandContext(ctx, "ps", "-t", strings.TrimPrefix(dev, "/dev/"), "-o", "tpgid=").Output()
	if err != nil {
		return 0, fmt.Errorf("what runs in front in the window could not be told: %v", err)
	}
	for _, f := range strings.Fields(string(out)) {
		if pgrp, err := strconv.Atoi(f); err == nil && pgrp > 1 {
			return pgrp, nil
		}
	}
	return 0, errors.New("nothing runs in the window to press a key to")
}

func (t *appleTerminal) Close(ctx context.Context, a TerminalArgs) (Window, error) {
	w, err := t.window(a.Window)
	if err != nil {
		return Window{}, err
	}
	name := strings.TrimPrefix(w.TTY, "/dev/")
	t.mu.Lock()
	o := t.opened[name]
	delete(t.opened, name)
	t.order = slices.DeleteFunc(t.order, func(s string) bool { return s == name })
	t.mu.Unlock()
	win := Window{Window: name, Command: o.command, Gone: true}
	if err := t.still(ctx, w); err != nil {
		win.Text = "(it had been closed already)"
		return win, nil
	}
	// What runs in it ends first, so that Terminal does not ask the person
	// whether to end it.
	hangUp(ctx, name)
	out, err := t.script(ctx, closeScript, strconv.Itoa(w.Win), w.TTY)
	if err != nil {
		return win, err
	}
	if out == "kept" {
		win.Text = "(what ran in it was ended; the window stays, as it holds tabs of yours too)"
	}
	return win, nil
}

// hangUp ends what runs on the terminal name: SIGHUP, as a closed window
// sends, and SIGKILL a second later to what is left.
func hangUp(ctx context.Context, name string) {
	pids := func() []int {
		out, _ := exec.CommandContext(ctx, "ps", "-t", name, "-o", "pid=").Output()
		var ps []int
		for _, f := range strings.Fields(string(out)) {
			if p, err := strconv.Atoi(f); err == nil && p > 1 {
				ps = append(ps, p)
			}
		}
		return ps
	}
	for _, p := range pids() {
		_ = syscall.Kill(p, syscall.SIGHUP)
	}
	for range 10 {
		if len(pids()) == 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, p := range pids() {
		_ = syscall.Kill(p, syscall.SIGKILL)
	}
	time.Sleep(100 * time.Millisecond)
}

func (t *appleTerminal) List(ctx context.Context) ([]Window, error) {
	t.mu.Lock()
	order := slices.Clone(t.order)
	ws := make([]where, 0, len(order))
	cmds := make(map[string]string, len(order))
	for _, n := range order {
		o := t.opened[n]
		ws = append(ws, where{TTY: "/dev/" + n, Win: o.win})
		cmds[n] = o.command
	}
	t.mu.Unlock()
	m, err := t.states(ctx, ws, "")
	if err != nil {
		return nil, err
	}
	out := []Window{}
	for _, n := range order {
		w := Window{Window: n, Command: cmds[n]}
		if st, ok := m["/dev/"+n]; ok {
			w.Busy, w.Programs = st.Busy, st.Processes
		} else {
			w.Gone = true
		}
		out = append(out, w)
	}
	return out, nil
}
