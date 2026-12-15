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
)

// TestAnswersViewInTmux runs gnosh in a tmux set up as a person's
// machines have it (the mouse on, set-clipboard as tmux ships it), shown
// through a second tmux that stands for their terminal: it takes the
// mouse reports a terminal writes, and keeps what reaches its clipboard
// as its buffer. After a turn with calls in it and a turn the person did
// not start, Ctrl+Q opens the answers view there (Jae, 15 December 2026:
// "ctrl-q in gnosh doesn't do what i intended it to do", "it's about
// replies to my prompts"); the wheel scrolls it; a drag marks text, which
// is on the terminal's clipboard when the button is let go; c puts the
// whole answer there; and t leaves the view for tmux's own history,
// scrolled back to the prompt, from which q goes back to gnosh. It runs
// only with GNOSH_UI_TMUX=1, on a machine with tmux.
func TestAnswersViewInTmux(t *testing.T) {
	ps := startPanes(t)
	inner := fmt.Sprintf("gnosh-ui-%d", os.Getpid())
	var long strings.Builder
	for i := range 40 {
		fmt.Fprintf(&long, "answer line %d of the long answer\n\n", i)
	}
	answer := "THE ANSWER: the file holds three lines.\n\n" + strings.TrimSpace(long.String())
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "Looking at the file first.", Calls: []apptest.Call{{ID: "c1", Name: "Read", Args: `{"file_path":"a.txt"}`}}},
		apptest.Reply{Text: "Now counting.", Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command":"seq 1 60","description":"count"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c3", Name: "Bash", Args: `{"command":"sleep 2; echo built","description":"the build","run_in_background":true}`}}},
		apptest.Reply{Text: answer + "\n"},
		apptest.Reply{Text: "Noise: the build nobody asked about is done.", Calls: []apptest.Call{{ID: "c4", Name: "Bash", Args: `{"command":"seq 100 160","description":"more noise"}`}}},
		apptest.Reply{Text: "The build went through.\n"},
	)
	w.Write("a.txt", "one\ntwo\nthree\n")
	// A stand-in for this machine's own clipboard tool, which writes down
	// what it is given. gnosh's environment says nothing of ssh, as a
	// pane's does that was made at the machine itself: what tells where
	// the person's terminal is, in tmux, is tmux.
	tool := w.Home + "/tool-got.txt"
	w.Script(w.Home+"/bin/xclip", `cat > "`+tool+`"`)
	w.PathFirst = []string{w.Home + "/bin"}
	// (gnosh finds tmux by TMUX and TMUX_PANE, which the pane's shell has.)
	cmd := strings.Replace(ps.gnosh(w, "TERM=tmux-256color", "DISPLAY=:9"), "env -i", `env -i "TMUX=$TMUX" "TMUX_PANE=$TMUX_PANE"`, 1)
	ps.tmux("new-session", "-d", "-s", "main", "-x", "100", "-y", "30", "-c", w.Dir,
		cmd+` -y; echo "gnosh ended with $?"; exec sleep 3600`)
	ps.tmux("set", "-g", "mouse", "on")
	p := &pane{t: t, tmux: ps.tmux, name: "main"}

	outerSock := fmt.Sprintf("gnosh-outer-%d", os.Getpid())
	outer := func(args ...string) string {
		c := exec.Command("tmux", append([]string{"-L", outerSock, "-f", "/dev/null"}, args...)...)
		c.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "TERM=xterm-256color")
		out, _ := c.CombinedOutput()
		return strings.TrimRight(string(out), "\n")
	}
	t.Cleanup(func() { outer("kill-server") })
	outer("new-session", "-d", "-s", "o", "-x", "100", "-y", "31", "env -u TMUX -u TMUX_PANE tmux -L "+inner+" attach -t main")
	outer("set", "-s", "set-clipboard", "on")
	// The terminal has joined the session, and came over ssh, as tmux
	// noted when it joined.
	p.until("the terminal has joined the session", func() bool { return p.says("#{session_attached}") == "1" })
	ps.tmux("set-environment", "-t", "main", "SSH_CONNECTION", "203.0.113.5 50000 203.0.113.6 22")
	// shown is what the person's terminal shows, and mouse a report of
	// the mouse as the terminal writes one (SGR: the button, the cell,
	// and M for a press or a move, m for letting go).
	shown := func() string { return outer("capture-pane", "-p", "-t", "o") }
	mouse := func(button, col, row int, final string) {
		outer("send-keys", "-t", "o", "-l", fmt.Sprintf("\x1b[<%d;%d;%d%s", button, col, row, final))
	}
	sees := func(what string, pieces ...string) {
		t.Helper()
		for _, piece := range pieces {
			p.until(fmt.Sprintf("the terminal shows %q %s", piece, what), func() bool { return strings.Contains(shown(), piece) })
		}
	}
	rowOf := func(start string) int {
		t.Helper()
		for i, l := range strings.Split(shown(), "\n") {
			if strings.HasPrefix(l, start) {
				return i + 1
			}
		}
		t.Fatalf("no row of the terminal begins with %q:\n%s", start, shown())
		return 0
	}
	if got := ps.tmux("show", "-sv", "set-clipboard"); got != "external" {
		t.Logf("this tmux ships set-clipboard %q, not external", got)
	}

	p.see("idle")
	p.send("what is in the file?", "Enter")
	p.see("THE ANSWER", "The build went through.")
	p.until("the session is idle again", func() bool { return strings.Contains(shown(), "idle ·") })
	if strings.Contains(shown(), "THE ANSWER") {
		t.Fatalf("the answer is still on the screen: the noise after it did not push it off:\n%s", shown())
	}

	// Ctrl+Q: the answers view, in tmux too, with the mouse reported to it.
	p.send("", "C-q")
	sees("after Ctrl+Q", "> what is in the file?", "THE ANSWER: the file holds three lines.", "drag to copy", "t in the thread")
	if got := p.says("#{pane_in_mode} #{alternate_on} #{mouse_any_flag}"); got != "0 1 1" {
		t.Fatalf("after Ctrl+Q tmux says in_mode, alternate_on, mouse_any_flag = %s, want 0 1 1:\n%s", got, shown())
	}
	for _, noise := range []string{"Now counting.", "Looking at the file first.", "seq 1 60"} {
		if strings.Contains(shown(), noise) {
			t.Errorf("the answers view shows %q:\n%s", noise, shown())
		}
	}

	// A drag over part of the answer's first row: marked, and on the
	// terminal's clipboard when the button is let go.
	row := rowOf("THE ANSWER")
	mouse(0, 5, row, "M")
	mouse(32, 10, row, "M")
	mouse(32, 23, row, "M")
	mouse(0, 23, row, "m")
	p.until("the drag's text is on the terminal's clipboard", func() bool { return outer("show-buffer") == "ANSWER: the file ho" })
	// (Not on this machine's own clipboard: the person is at another.)
	if w.Exists(tool) {
		t.Errorf("with the person's terminal on another machine, this machine's clipboard tool was given %q", w.Read(tool))
	}
	sees("after the drag", "Copied what you marked: 19 characters.")
	if got := p.says("#{pane_in_mode}"); got != "0" {
		t.Errorf("the drag put tmux in its copy mode (%s)", got)
	}

	// The wheel scrolls the view, and tmux stays out of it.
	for range 3 {
		mouse(65, 20, 10, "M")
	}
	sees("after the wheel", "answer line 12 of the long answer")
	if got := p.says("#{pane_in_mode}"); got != "0" || strings.Contains(shown(), "> what is in the file?") {
		t.Errorf("after the wheel: in_mode %s:\n%s", got, shown())
	}
	for range 3 {
		mouse(64, 20, 10, "M")
	}
	sees("after the wheel back", "> what is in the file?")

	// c: the whole answer, as the model wrote it, with the turn after it.
	// The person sits at this machine now (tmux took the note of ssh away
	// when their terminal joined): this machine's own tool gets it too,
	// for a terminal that drops what tmux passes on.
	ps.tmux("set-environment", "-t", "main", "-r", "SSH_CONNECTION")
	time.Sleep(100 * time.Millisecond)
	p.send("c")
	whole := answer + "\n\nThe build went through."
	p.until("c put the whole answer on the terminal's clipboard", func() bool { return outer("show-buffer") == whole })
	p.until("c gave the whole answer to this machine's clipboard tool", func() bool { return w.Exists(tool) && w.Read(tool) == whole })

	// t: the thread itself, in tmux's own history, at the prompt.
	p.send("t")
	p.until("t put tmux in its copy mode, off the whole screen", func() bool {
		return p.says("#{pane_in_mode} #{alternate_on}") == "1 0"
	})
	// (The answer stands far under the prompt here, the calls between
	// them: the row over the answer is at the top, the answer under it,
	// and what came after the answer under that.)
	sees("after t", "THE ANSWER: the file holds three lines.", "answer line 5 of the long answer", jumpNote)
	if got := strings.Split(shown(), "\n")[1]; !strings.HasPrefix(got, "THE ANSWER") {
		t.Errorf("after t the terminal's second row is %q, want the answer's first:\n%s", got, shown())
	}
	if strings.Contains(shown(), "t in the thread") {
		t.Errorf("after t the answers view is still shown:\n%s", shown())
	}
	// q there goes back to gnosh, whose box takes what is typed.
	p.send("q")
	p.until("q left tmux's copy mode", func() bool { return p.says("#{pane_in_mode}") == "0" })
	p.send("typed after")
	sees("after q", "> typed after")
}
