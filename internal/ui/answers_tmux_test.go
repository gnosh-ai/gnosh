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

// farTerminal stands for the terminal a person looks at a session of tmux's
// through: a second tmux, which shows the first one's session, takes the
// mouse reports a terminal writes, and keeps what reaches its clipboard as
// its buffer.
type farTerminal struct {
	p     *pane
	outer func(args ...string) string
}

// seenFrom starts gnosh in a session of its own, in a tmux with the mouse
// on, and joins a terminal of cols by rows to it that came over ssh.
func (ps *panes) seenFrom(w *apptest.World, cols, rows int, env ...string) *farTerminal {
	ps.t.Helper()
	// (gnosh finds tmux by TMUX and TMUX_PANE, which the pane's shell has.)
	cmd := strings.Replace(ps.gnosh(w, append(env, "TERM=tmux-256color")...), "env -i", `env -i "TMUX=$TMUX" "TMUX_PANE=$TMUX_PANE"`, 1)
	ps.tmux("new-session", "-d", "-s", "main", "-x", fmt.Sprint(cols), "-y", fmt.Sprint(rows-1), "-c", w.Dir,
		cmd+` -y; echo "gnosh ended with $?"; exec sleep 3600`)
	ps.tmux("set", "-g", "mouse", "on")
	p := &pane{t: ps.t, tmux: ps.tmux, name: "main"}
	sock := fmt.Sprintf("gnosh-outer-%d", os.Getpid())
	f := &farTerminal{p: p, outer: func(args ...string) string {
		c := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...)
		c.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "TERM=xterm-256color")
		out, _ := c.CombinedOutput()
		return strings.TrimRight(string(out), "\n")
	}}
	ps.t.Cleanup(func() { f.outer("kill-server") })
	f.outer("new-session", "-d", "-s", "o", "-x", fmt.Sprint(cols), "-y", fmt.Sprint(rows),
		fmt.Sprintf("env -u TMUX -u TMUX_PANE tmux -L gnosh-ui-%d attach -t main", os.Getpid()))
	f.outer("set", "-s", "set-clipboard", "on")
	// The terminal has joined the session, and came over ssh, as tmux
	// noted when it joined.
	p.until("the terminal has joined the session", func() bool { return p.says("#{session_attached}") == "1" })
	ps.tmux("set-environment", "-t", "main", "SSH_CONNECTION", "203.0.113.5 50000 203.0.113.6 22")
	return f
}

// shown is what the person's terminal shows.
func (f *farTerminal) shown() string { return f.outer("capture-pane", "-p", "-t", "o") }

// send types into the terminal, as pane.send does into a pane. (tmux takes
// its note off the status line, and draws on, once a key comes from the
// terminal itself.)
func (f *farTerminal) send(words string, keys ...string) {
	(&pane{tmux: f.outer, name: "o"}).send(words, keys...)
}

// clipboard is what reached the terminal's clipboard last.
func (f *farTerminal) clipboard() string { return f.outer("show-buffer") }

// mouse is a report of the mouse as the terminal writes one (SGR: the
// button, the cell, and M for a press or a move, m for letting go).
func (f *farTerminal) mouse(button, col, row int, final string) {
	f.outer("send-keys", "-t", "o", "-l", fmt.Sprintf("\x1b[<%d;%d;%d%s", button, col, row, final))
}

// drag marks a row from one column to another at the speed of a hand: more
// than a second on the way, and a moment's rest before the button is let
// go.
func (f *farTerminal) drag(row, from, to int) {
	f.mouse(0, from, row, "M")
	const moves = 12
	for i := 1; i <= moves; i++ {
		time.Sleep(90 * time.Millisecond)
		f.mouse(32, from+(to-from)*i/moves, row, "M")
	}
	time.Sleep(400 * time.Millisecond)
	f.mouse(0, to, row, "m")
}

func (f *farTerminal) sees(what string, pieces ...string) {
	f.p.t.Helper()
	for _, piece := range pieces {
		f.p.until(fmt.Sprintf("the terminal shows %q %s", piece, what), func() bool { return strings.Contains(f.shown(), piece) })
	}
}

// rowOf is the terminal's row (from 1) that begins with start.
func (f *farTerminal) rowOf(start string) int {
	f.p.t.Helper()
	for i, l := range strings.Split(f.shown(), "\n") {
		if strings.HasPrefix(l, start) {
			return i + 1
		}
	}
	f.p.t.Fatalf("no row of the terminal begins with %q:\n%s", start, f.shown())
	return 0
}

// TestAnswersViewInTmux runs gnosh in a tmux set up as a person's
// machines have it (the mouse on, set-clipboard as tmux ships it), and
// looks at it through a terminal that came over ssh (farTerminal). After a
// turn with calls in it and a turn the person did not start, Ctrl+Q opens
// the answers view there (Jae, 15 December 2026: "ctrl-q in gnosh doesn't
// do what i intended it to do", "it's about replies to my prompts"); the
// wheel scrolls it; a drag marks text, which is on the terminal's clipboard
// when the button is let go; c puts the whole answer there; and Enter
// leaves the view for tmux's own history, at the prompt or at the line that
// was clicked, from which q goes back to gnosh. It runs only with
// GNOSH_UI_TMUX=1, on a machine with tmux.
func TestAnswersViewInTmux(t *testing.T) {
	ps := startPanes(t)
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
	// (By both names: on a Mac it would be the person's own clipboard.)
	for _, name := range []string{"xclip", "pbcopy"} {
		w.Script(w.Home+"/bin/"+name, `cat > "`+tool+`"`)
	}
	w.PathFirst = []string{w.Home + "/bin"}
	f := ps.seenFrom(w, 100, 31, "DISPLAY=:9")
	p, shown, mouse, sees, rowOf := f.p, f.shown, f.mouse, f.sees, f.rowOf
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
	sees("after Ctrl+Q", "> what is in the file?", "THE ANSWER: the file holds three lines.", "Enter goes to it in the thread", "drag to copy")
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
	p.until("the drag's text is on the terminal's clipboard", func() bool { return f.clipboard() == "ANSWER: the file ho" })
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
	p.until("c put the whole answer on the terminal's clipboard", func() bool { return f.clipboard() == whole })
	p.until("c gave the whole answer to this machine's clipboard tool", func() bool { return w.Exists(tool) && w.Read(tool) == whole })

	// Enter: the thread itself, in tmux's own history, at the prompt; q
	// there goes back to gnosh.
	there := func(what, start string) {
		t.Helper()
		p.until(what+" put tmux in its copy mode, off the whole screen", func() bool {
			return p.says("#{pane_in_mode} #{alternate_on}") == "1 0"
		})
		sees("after "+what, start, jumpNote)
		if got := strings.Split(shown(), "\n")[1]; !strings.HasPrefix(got, start) {
			t.Errorf("after %s the terminal's second row is %q, want %q:\n%s", what, got, start, shown())
		}
		f.send("q")
		p.until("q left tmux's copy mode", func() bool { return p.says("#{pane_in_mode}") == "0" })
	}
	f.send("", "Enter")
	there("Enter", "> what is in the file?")
	// A click on a line of the answer, and Enter: that line. A click on the
	// line over the prompt: the prompt, at once.
	f.send("", "C-q")
	sees("after Ctrl+Q", "Enter goes to it in the thread")
	row = rowOf("answer line 5 of the long answer")
	mouse(0, 5, row, "M")
	mouse(0, 5, row, "m")
	sees("after a click", "Enter goes to this line in the thread.")
	f.send("", "Enter")
	there("a click and Enter", "answer line 5 of the long answer")
	f.send("", "C-q")
	sees("after Ctrl+Q", clickHint)
	mouse(0, 5, 1, "M")
	mouse(0, 5, 1, "m")
	there("a click on the line over the prompt", "> what is in the file?")
	// gnosh's box takes what is typed.
	f.send("typed after")
	sees("after q", "> typed after")
}

// TestAnswersViewAtWorkInTmux is the same while the session works, which
// is most of the time, and at the speed of a hand (Jae, 17 December 2026, of
// gnosh 1.7.0: "i still can't copy paste or jump to location from ctrl-q in
// gnosh"): of eight drags like these over the page of such a session seven
// had copied nothing, and t had gone to the end of the thread. A question
// asked meanwhile is answered in passing, and the answer is on the page
// however far the work has gone since; a drag over it is on the terminal's
// clipboard; and Enter goes to the question in the thread. It runs only
// with GNOSH_UI_TMUX=1, on a machine with tmux.
func TestAnswersViewAtWorkInTmux(t *testing.T) {
	ps := startPanes(t)
	var work []apptest.Reply
	for i := 1; i < 400; i++ {
		text := fmt.Sprintf("Working on step %d now.", i)
		if i%3 == 0 {
			text += "\n\nIt looks right so far, and the next part is under way."
		}
		work = append(work, apptest.Reply{Text: text, Calls: []apptest.Call{{ID: fmt.Sprintf("b%d", i), Name: "Bash",
			Args: fmt.Sprintf(`{"command":"seq %d %d; sleep 0.3","description":"step %d"}`, i*100, i*100+30, i)}}})
	}
	w := apptest.NewWorld(t, work...)
	asked := false
	w.Model.Respond(func(_ int, req apptest.Request) *apptest.Reply {
		for _, m := range req.Messages() {
			if !asked && strings.Contains(apptest.Text(m), "two plus two") {
				asked = true
				return &apptest.Reply{Text: "FOUR is the answer to your question. Back to the work.",
					Calls: []apptest.Call{{ID: "q1", Name: "Bash", Args: `{"command":"echo on; sleep 0.3","description":"on"}`}}}
			}
		}
		return nil
	})
	f := ps.seenFrom(w, 118, 35)
	p := f.p
	f.sees("at the start", "idle")
	f.send("please do the work", "Enter")
	f.sees("at work", "Working on step 3 now.")
	f.send("by the way, what is two plus two?", "Enter")
	f.sees("at work", "FOUR is the answer", "Working on step 8 now.")

	f.send("", "C-q")
	f.sees("after Ctrl+Q", "your prompt 2 of 2", "> by the way, what is two plus two?", "FOUR is the answer to your question. Back to the work.")
	row := f.rowOf("FOUR is the answer")
	before := len(w.Model.Requests())
	for i, want := range []string{"FOUR is the answer", "FOUR", "FOUR is the answer to your question."} {
		f.drag(row, 1, len(want))
		p.until(fmt.Sprintf("drag %d's text is on the terminal's clipboard (it has %q)", i+1, f.clipboard()), func() bool { return f.clipboard() == want })
		if now := f.rowOf("FOUR is the answer"); now != row {
			t.Errorf("the answer went from row %d to %d while the session worked:\n%s", row, now, f.shown())
		}
	}
	// What the model wrote last when the page opened can be marked too,
	// though the model has gone on since.
	if n := len(w.Model.Requests()); n < before+5 {
		t.Fatalf("the session hardly worked meanwhile: %d requests, and %d before", n, before)
	}
	last := 0
	for i, l := range strings.Split(f.shown(), "\n") {
		if strings.HasPrefix(l, "Working on step ") {
			last = i + 1
			break
		}
	}
	f.drag(last, 1, 15)
	p.until("the last drag's text is on the terminal's clipboard", func() bool { return f.clipboard() == "Working on step" })

	f.send("", "Enter")
	p.until("Enter put tmux in its copy mode, off the whole screen", func() bool {
		return p.says("#{pane_in_mode} #{alternate_on}") == "1 0"
	})
	f.sees("after Enter", "> by the way, what is two plus two?", "FOUR is the answer to your question. Back to the work.", jumpNote)
	if got := strings.Split(f.shown(), "\n")[1]; !strings.HasPrefix(got, "> by the way") {
		t.Errorf("after Enter the terminal's second row is %q, want the question's:\n%s", got, f.shown())
	}
}
