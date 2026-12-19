//go:build unix

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// The side panel in tmux, with the real program (Jae, 19 December 2026:
// "when i ask gnosh to do something, i want to see the artifacts i asked
// for on a side panel. it used to be there before charm crush was
// removed"): the model claims an artifact and delivers it, and a pane of
// tmux's opens by itself at the right of gnosh's, running gnosh again, which
// lists it with its address. A click on the artifact puts the address in
// tmux's buffer and gives the keys back to gnosh's pane; q closes the pane,
// /panel opens it again and closes it, and the pane closes when gnosh
// ends. It runs only with GNOSH_UI_TMUX=1, on a machine with tmux.
func TestSidePaneInTmux(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Deliver", Args: `{"label":"demo video"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Deliver", Args: `{"label":"demo video","target":"demo.mp4"}`}}},
		apptest.Reply{Text: "The demo video is delivered."},
	)
	w.Write("demo.mp4", "not really a video\n")
	asksAnswered(w)
	// gnosh finds tmux by TMUX and TMUX_PANE, which the window's shell has.
	command := strings.Replace(gnoshLine(w), "env -i", `env -i "TMUX=$TMUX" "TMUX_PANE=$TMUX_PANE"`, 1)
	p := openTmux(t, w, command+`; echo "gnosh ended with $?"; exec sleep 3600`)
	p.tmux("resize-window", "-t", "main", "-x", "150", "-y", "30")
	p.tmux("set", "-g", "mouse", "on")
	panes := func() []string {
		out := p.tmux("list-panes", "-t", "main", "-F", "#{pane_id} #{pane_width} #{pane_active}")
		return strings.Split(strings.TrimSpace(out), "\n")
	}
	gnoshPane := strings.Fields(panes()[0])[0]
	p.see("GNOSH", "idle")

	p.send("render the demo video", "Enter")
	p.see("The demo video is delivered.")
	p.until("a side pane has opened", func() bool { return len(panes()) == 2 })
	p.see("Your artifacts are in the side panel")
	side := strings.Fields(panes()[1])
	if side[1] != "52" || !strings.HasSuffix(panes()[0], " 1") {
		t.Errorf("the panes: %q", panes())
	}
	sideShows := func() string { return p.tmux("capture-pane", "-p", "-t", side[0]) }
	p.until("the side pane lists the artifact", func() bool {
		s := sideShows()
		return strings.Contains(s, "Artifacts") && strings.Contains(s, "✦ demo video") && strings.Contains(s, "http://127.0.0.1:")
	})
	if s := sideShows(); strings.Contains(s, "pending") {
		t.Errorf("the side pane still shows the claim:\n%s", s)
	}

	// A click on the address, from the terminal the person looks at tmux
	// through (a second tmux, joined to the session as a person's terminal
	// is, with the mouse on in the first as on his machines): the address
	// is in tmux's buffer and on that terminal's clipboard, and the keys
	// are back in gnosh's pane.
	row := 0
	for i, l := range strings.Split(sideShows(), "\n") {
		if strings.Contains(l, "http://127.0.0.1:") {
			row = i + 1
			break
		}
	}
	outer := farTerminal(t, p, 150, 31)
	left, _ := strconv.Atoi(p.tmux("display-message", "-p", "-t", side[0], "#{pane_left}"))
	for _, end := range []string{"M", "m"} {
		outer("send-keys", "-t", "o", "-l", fmt.Sprintf("\x1b[<0;%d;%d%s", left+8, row, end))
	}
	p.until("the address is in tmux's buffer", func() bool { return strings.HasPrefix(p.tmux("show-buffer"), "http://127.0.0.1:") })
	address := p.tmux("show-buffer")
	if !strings.HasSuffix(address, "/demo.mp4") || !strings.Contains(sideShows(), "Copied the address of “demo video”.") {
		t.Errorf("the buffer holds %q; the side pane shows:\n%s", address, sideShows())
	}
	p.until("the address is on the terminal's clipboard", func() bool { return outer("show-buffer") == address })
	p.until("the keys are back in gnosh's pane", func() bool {
		return p.tmux("display-message", "-p", "-t", gnoshPane, "#{pane_active}") == "1"
	})
	outer("send-keys", "-t", "o", "-l", "typed after")
	p.see("> typed after")
	p.send("", "C-u")

	// q in the pane closes it; /panel opens it again, and closes it.
	p.tmux("send-keys", "-t", side[0], "q")
	p.until("q closed the side pane", func() bool { return len(panes()) == 1 })
	p.send("/panel", "Enter")
	p.until("/panel opened the side pane", func() bool { return len(panes()) == 2 })
	p.send("/panel", "Enter")
	p.until("/panel closed the side pane", func() bool { return len(panes()) == 1 })
	p.see("The side panel is closed; /panel opens it again.")

	// Open as gnosh ends: it closes with it.
	p.send("/panel", "Enter")
	p.until("/panel opened the side pane", func() bool { return len(panes()) == 2 })
	time.Sleep(200 * time.Millisecond)
	p.send("", "C-d", "C-d")
	p.see("gnosh ended with 0")
	p.until("the side pane closed with gnosh", func() bool { return len(panes()) == 1 })
	w.Model.Done()
}

// farTerminal joins a terminal of cols by rows to the session p's window
// is in: a second tmux of the test's own, whose one pane is a client of
// p's tmux, as a person's terminal is a client of theirs. It returns how to
// give that second tmux commands; its window is "o", mouse reports written
// into it reach p's tmux as a terminal's do, and what reaches the
// terminal's clipboard is its buffer.
func farTerminal(t *testing.T, p *pane, cols, rows int) func(args ...string) string {
	t.Helper()
	sock := fmt.Sprintf("gnosh-main-outer-%d", os.Getpid())
	outer := func(args ...string) string {
		c := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...)
		c.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "TERM=xterm-256color")
		out, _ := c.CombinedOutput()
		return strings.TrimRight(string(out), "\n")
	}
	t.Cleanup(func() { outer("kill-server") })
	outer("new-session", "-d", "-s", "o", "-x", fmt.Sprint(cols), "-y", fmt.Sprint(rows),
		fmt.Sprintf("env -u TMUX -u TMUX_PANE tmux -L gnosh-main-%d attach -t main", os.Getpid()))
	outer("set", "-s", "set-clipboard", "on")
	p.until("the terminal has joined the session", func() bool {
		return p.tmux("display-message", "-p", "-t", "main", "#{session_attached}") == "1"
	})
	return outer
}
