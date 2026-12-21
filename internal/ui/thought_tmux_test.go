//go:build unix

package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// cellOf is the terminal's row and column (each from 1) where words begin.
func (f *farTerminal) cellOf(words string) (row, col int) {
	f.p.t.Helper()
	for i, l := range strings.Split(f.shown(), "\n") {
		if at := strings.Index(l, words); at >= 0 {
			return i + 1, text.Width(l[:at]) + 1
		}
	}
	f.p.t.Fatalf("the terminal shows no %q:\n%s", words, f.shown())
	return 0, 0
}

// TestThoughtClicksBinding shows, on a tmux server of the test's own, the
// binding gnosh makes: in the root table only, every other click passed on
// as tmux does without it (send-keys -M), acting only on the screen as it
// stands before tmux 3.6; none over a binding of the person's own, or for
// a program file tmux's words cannot hold. It runs only when GNOSH_TMUX=1.
func TestThoughtClicksBinding(t *testing.T) {
	if os.Getenv("GNOSH_TMUX") != "1" {
		t.Skip("set GNOSH_TMUX=1 to try gnosh's tmux binding")
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	sock := fmt.Sprintf("gnosh-click-%d", os.Getpid())
	tmux := func(args ...string) string {
		cmd := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...)
		cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "TERM=xterm-256color")
		out, _ := cmd.CombinedOutput()
		return strings.TrimRight(string(out), "\n")
	}
	defer tmux("kill-server")
	tmux("new-session", "-d", "-s", "t", "-x", "60", "-y", "10", "sleep 3600")
	major, minor, ok := tmuxRelease(strings.TrimPrefix(tmux("-V"), "tmux "))
	if !ok || major == 3 && minor < 4 {
		t.Skipf("this tmux (%s) tells no link under the mouse", tmux("-V"))
	}
	p := tmuxPane{pane: tmux("display-message", "-p", "-t", "t", "#{pane_id}"), sock: sock}
	if p.thoughtClicks("/usr/local/bin/gnosh", "#9d5cff") {
		t.Error("with tmux's mouse off a click was said to reach the popup")
	}
	tmux("set", "-g", "mouse", "on")
	if !p.thoughtClicks("/usr/local/bin/gnosh", "#9d5cff") {
		t.Fatal("no click reaches the popup")
	}
	bound := tmux("list-keys", "-T", "root", "MouseUp1Pane")
	for _, want := range []string{clickedOption, "display-popup", "/usr/local/bin/gnosh", ThoughtFlag, "send-keys -M"} {
		if !strings.Contains(bound, want) {
			t.Errorf("the binding lacks %q: %s", want, bound)
		}
	}
	if old := major == 3 && minor < 6; strings.Contains(bound, "pane_in_mode") != old {
		t.Errorf("tmux %d.%d: the binding is %s", major, minor, bound)
	}
	for _, table := range []string{"copy-mode", "copy-mode-vi"} {
		if got := tmux("list-keys", "-T", table, "MouseUp1Pane"); strings.Contains(got, clickedOption) {
			t.Errorf("%s has a binding of gnosh's: %s", table, got)
		}
	}
	if !p.thoughtClicks("/usr/local/bin/gnosh", "#9d5cff") {
		t.Error("gnosh's own binding, made again, was taken for the person's")
	}
	if p.thoughtClicks("/tmp/it's/gnosh", "#9d5cff") {
		t.Error("a program file with a quote in it was bound")
	}
	tmux("bind-key", "-T", "root", "MouseUp1Pane", "display-message", "mine")
	if p.thoughtClicks("/usr/local/bin/gnosh", "#9d5cff") || !strings.Contains(tmux("list-keys", "-T", "root", "MouseUp1Pane"), "mine") {
		t.Errorf("the person's own binding: %s", tmux("list-keys", "-T", "root", "MouseUp1Pane"))
	}
}

// click presses the first button at a cell and lets it go, as a hand does.
func (f *farTerminal) click(row, col int) {
	f.mouse(0, col, row, "M")
	time.Sleep(80 * time.Millisecond)
	f.mouse(0, col, row, "m")
}

// TestAThoughtOpensWithAClickInTmux runs gnosh in a tmux set up as a
// person's machines have it (the mouse on), seen through a terminal that
// came over ssh (farTerminal), and does what Jae asked for (21 December
// 2026: "i should be able to click on a thought to read it", "it's just
// screen UX"). A click on another line opens nothing; a click on the
// thought's line opens a tmux popup with the thought from its top, which
// a drag copies from, the wheel and End scroll, and c copies whole; q
// closes it, and the keys are gnosh's again. Other clicks still reach
// programs that take the mouse (Ctrl+Q's view). Scrolled back, tmux 3.6+
// opens the thought and stays scrolled back after q; before 3.6 nothing
// opens. It runs only with GNOSH_UI_TMUX=1, on tmux 3.4 or later.
func TestAThoughtOpensWithAClickInTmux(t *testing.T) {
	ps := startPanes(t)
	major, minor, ok := tmuxRelease(strings.TrimPrefix(ps.tmux("-V"), "tmux "))
	if !ok || major == 3 && minor < 4 {
		t.Skipf("this tmux (%s) tells no link under the mouse", ps.tmux("-V"))
	}
	var thought strings.Builder
	thought.WriteString("THE THOUGHT begins here.\n")
	for i := range 40 {
		fmt.Fprintf(&thought, "step %d of the thought\n", i)
	}
	thought.WriteString("THE END OF IT.")
	w := apptest.NewWorld(t,
		apptest.Reply{Thinking: thought.String(), Text: "THE ANSWER.\n"},
		apptest.Reply{Text: "MORE.\n"},
	)
	// (gnosh's bar would take a row above gnosh's pane: not this test's.)
	w.Settings(`{"options": {"autoSidePanel": false}}`)
	f := ps.seenFrom(w, 100, 31, selfVar+"=1")
	p := f.p
	p.see("idle")
	// (gnosh has tmux bind the click away from its loop, as it starts: a
	// thought folded before that is no link.)
	p.until("tmux has gnosh's binding of a click", func() bool {
		return strings.Contains(ps.tmux("list-keys", "-T", "root", "MouseUp1Pane"), clickedOption)
	})
	time.Sleep(300 * time.Millisecond)
	p.send("why?", "Enter")
	p.see("THE ANSWER.")
	f.sees("on the thought's line", "click or Ctrl+O shows it")

	row, _ := f.cellOf("THE ANSWER.")
	f.click(row, 3)
	time.Sleep(time.Second)
	if strings.Contains(f.shown(), "THE THOUGHT begins") {
		t.Fatalf("a click on the answer opened the thought:\n%s", f.shown())
	}

	row, col := f.cellOf("thought for")
	f.click(row, col+2)
	f.sees("after the click on the thought's line", "THE THOUGHT begins here.", "step 0 of the thought", "q closes")
	if testing.Verbose() {
		t.Logf("the terminal with the popup open:\n%s", f.shown())
	}
	if strings.Contains(f.shown(), "THE END OF IT.") {
		t.Errorf("the popup did not open at the thought's top:\n%s", f.shown())
	}
	// tmux passes the mouse on to the popup: the wheel scrolls it, and a
	// drag over a row's words puts them on the terminal's clipboard.
	row, col = f.cellOf("step 3 of the thought")
	f.mouse(0, col+5, row, "M")
	for _, at := range []int{col + 7, col + 10, col + 12} {
		time.Sleep(60 * time.Millisecond)
		f.mouse(32, at, row, "M")
	}
	time.Sleep(200 * time.Millisecond)
	f.mouse(0, col+12, row, "m")
	p.until("the drag's words are on the terminal's clipboard", func() bool { return f.clipboard() == "3 of the" })
	f.sees("after the drag, in the popup", "Copied what you marked: 8 characters.")
	f.mouse(65, col, row, "M")
	// (A turn of the wheel is three rows: the page's head, a blank row and
	// the thought's first line.)
	p.until("the wheel scrolled the popup", func() bool { return !strings.Contains(f.shown(), "THE THOUGHT begins here.") })
	f.send("", "End")
	f.sees("after End", "THE END OF IT.")
	f.send("c")
	p.until("the thought is on the terminal's clipboard", func() bool { return strings.Contains(f.clipboard(), "THE END OF IT.") })
	f.send("q")
	p.until("the popup closed", func() bool { return !strings.Contains(f.shown(), "THE END OF IT.") })
	f.sees("after q", "THE ANSWER.", "click or Ctrl+O shows it")
	// The keys are gnosh's again.
	p.send("and?", "Enter")
	p.see("MORE.")
	// Every other click still reaches a program that takes the mouse: in
	// Ctrl+Q's view, a click on a line of the answer.
	f.send("", "C-q")
	f.sees("after Ctrl+Q", "Enter goes to it in the thread")
	row, _ = f.cellOf("MORE.")
	f.click(row, 3)
	f.sees("after a click in Ctrl+Q's view", "Enter goes to this line in the thread.")
	f.send("q")
	p.until("Ctrl+Q's view closed", func() bool { return !strings.Contains(f.shown(), "Enter goes to it in the thread") })

	// Scrolled back with the wheel, in tmux's copy mode.
	row, col = f.cellOf("thought for")
	f.mouse(64, col, row, "M")
	p.until("tmux is scrolled back", func() bool { return p.says("#{pane_in_mode}") == "1" })
	// (A hand's pause: once, here, a click at once after the wheel left copy
	// mode on tmux 3.4; a bare tmux never did, with gnosh's binding or not.)
	time.Sleep(500 * time.Millisecond)
	row, col = f.cellOf("thought for")
	f.click(row, col+2)
	if major == 3 && minor < 6 {
		// (Before 3.6 tmux reads another row's link there: nothing opens.)
		time.Sleep(time.Second)
		if strings.Contains(f.shown(), "THE THOUGHT begins") || p.says("#{pane_in_mode}") != "1" {
			t.Errorf("tmux %d.%d: a click scrolled back opened a thought, or ended copy mode:\n%s", major, minor, f.shown())
		}
		return
	}
	f.sees("after the click scrolled back", "THE THOUGHT begins here.", "q closes")
	f.send("q")
	p.until("the popup closed", func() bool { return !strings.Contains(f.shown(), "THE THOUGHT begins") })
	if p.says("#{pane_in_mode}") != "1" {
		t.Errorf("after q tmux is no longer scrolled back:\n%s", f.shown())
	}
}
