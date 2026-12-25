//go:build unix

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// gnosh's bar in tmux, with the real program (Jae, 19 December 2026: "when i
// ask gnosh to do something, i want to see the artifacts i asked for on a
// side panel", and of the pane that came of it: "make it more like a top
// right dropdown that can be minimized"; 20 December 2026: "the header bar
// should have the gnosh logo ... show datetime in local timezone, and also
// once expanded show the hebrew calendar too"): as gnosh starts, a strip of
// tmux's opens above its pane, one row tall, running gnosh again, with the
// wordmark at its left and the time at its right; the model claims an
// artifact and delivers it, and the artifact is at the strip's right. Seen
// through a terminal joined to the session as a person's is: a click on the
// artifact puts its address in tmux's buffer and on the terminal's
// clipboard and gives the keys back to gnosh, as a click on nothing and a
// right click do; a click on the count drops the
// card down, with the day, the Hebrew date and the artifact, and q in the
// strip folds it up again and then closes the strip; /panel opens it again
// and closes it; with tmux's mouse off /panel and the card's foot name the
// keys, which tmux's own take to the strip; and it closes when gnosh ends.
// With GNOSH_SHOTS set to a folder, what the terminal shows closed and open is
// written there, colours and all. It runs only with GNOSH_UI_TMUX=1, on a
// machine with tmux.
func TestSidePaneInTmux(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Deliver", Args: `{"label":"demo video"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Deliver", Args: `{"label":"demo video","target":"demo.mp4"}`}}},
		apptest.Reply{Text: "The demo video is delivered."},
	)
	w.Write("demo.mp4", strings.Repeat("not really a video\n", 60000))
	asksAnswered(w)
	// gnosh finds tmux by TMUX and TMUX_PANE, which the window's shell has,
	// and takes 24-bit colour, as from Ghostty. It starts once the terminal
	// has joined, which tmux asks what it can show.
	command := strings.Replace(gnoshLine(w), "env -i", `env -i "TMUX=$TMUX" "TMUX_PANE=$TMUX_PANE" COLORTERM=truecolor`, 1)
	p := openTmux(t, w, `sleep 1; `+command+`; echo "gnosh ended with $?"; exec sleep 3600`)
	p.tmux("set", "-g", "mouse", "on")
	p.tmux("set", "-as", "terminal-features", ",*:RGB")
	outer := farTerminal(t, p, 150, 31)
	panes := func() []string {
		out := p.tmux("list-panes", "-t", "main", "-F", "#{pane_id} #{pane_top} #{pane_height} #{pane_active}")
		return strings.Split(strings.TrimSpace(out), "\n")
	}
	gnoshPane := strings.Fields(panes()[0])[0]
	// toGnosh types into gnosh's pane, whichever pane has the keys.
	toGnosh := func(words string, keys ...string) {
		if words != "" {
			p.tmux("send-keys", "-t", gnoshPane, "-l", words)
		}
		if len(keys) > 0 {
			p.tmux(append([]string{"send-keys", "-t", gnoshPane}, keys...)...)
		}
	}
	p.see("GNOSH", "idle")
	shots := os.Getenv("GNOSH_SHOTS")
	shot := func(name string) {
		if shots != "" {
			time.Sleep(400 * time.Millisecond)
			err := os.WriteFile(filepath.Join(shots, name+".ans"), []byte(outer("capture-pane", "-e", "-p", "-t", "o")), 0o644)
			if err != nil {
				t.Error(err)
			}
		}
	}

	p.until("the bar has opened as gnosh started", func() bool { return len(panes()) == 2 })
	var strip string
	for _, l := range panes() {
		if f := strings.Fields(l); f[0] != gnoshPane {
			strip = f[0]
			if f[1] != "0" || f[2] != "1" {
				t.Errorf("the strip is at row %s and %s rows tall, want at the top and one: %q", f[1], f[2], panes())
			}
		}
	}
	stripShows := func() string { return p.tmux("capture-pane", "-p", "-t", strip) }
	p.until("the bar shows the wordmark at its left and the time at its right", func() bool {
		s := strings.TrimRight(stripShows(), "\n")
		return strings.HasPrefix(s, " GNOSH ") && strings.HasSuffix(s, " ▾") && strings.Contains(s, time.Now().Format("Mon Jan 2"))
	})

	toGnosh("render the demo video", "Enter")
	p.see("The demo video is delivered.")
	p.until("the strip shows the artifact at its right", func() bool {
		return strings.Contains(stripShows(), "✦ demo video  demo.mp4 ↗   1 artifact   ")
	})
	if got := p.tmux("display-message", "-p", "-t", gnoshPane, "#{pane_active}"); got != "1" {
		t.Errorf("the strip took the keys from gnosh's pane")
	}
	shot("closed")

	// A click on the artifact, from the terminal: its address is in tmux's
	// buffer and on the terminal's clipboard, and the keys are back in
	// gnosh's pane.
	col := func(piece string) int {
		t.Helper()
		l := strings.Split(stripShows(), "\n")[0]
		i := strings.Index(l, piece)
		if i < 0 {
			t.Fatalf("the strip does not show %q: %q", piece, l)
		}
		return len([]rune(l[:i])) + 1
	}
	// click presses and lets go a mouse button on the terminal, as it reports
	// them: 0 is the left one, 2 the right. Clicks come at the pace of a hand:
	// a second one within tmux's double-click time is a double click to tmux,
	// which it acts on a moment later in whatever pane is then under the mouse.
	click := func(button, c, r int) {
		time.Sleep(700 * time.Millisecond)
		for _, end := range []string{"M", "m"} {
			outer("send-keys", "-t", "o", "-l", fmt.Sprintf("\x1b[<%d;%d;%d%s", button, c, r, end))
		}
	}
	click(0, col("demo video")+2, 1)
	p.until("the address is in tmux's buffer", func() bool { return strings.HasPrefix(p.tmux("show-buffer"), "http://127.0.0.1:") })
	address := p.tmux("show-buffer")
	if !strings.HasSuffix(address, "/demo.mp4") {
		t.Errorf("the buffer holds %q", address)
	}
	p.until("the address is on the terminal's clipboard", func() bool { return outer("show-buffer") == address })
	keysBack := func() bool { return p.tmux("display-message", "-p", "-t", gnoshPane, "#{pane_active}") == "1" }
	p.until("the keys are back in gnosh's pane", keysBack)
	outer("send-keys", "-t", "o", "-l", "typed after")
	p.see("> typed after")
	toGnosh("", "C-u")

	// A click where the strip shows nothing, and a right click there: the
	// strip has the keys, as tmux gives them to it at any press, and gives
	// them back. (It kept them.)
	for _, button := range []int{0, 2} {
		p.tmux("select-pane", "-t", strip)
		click(button, col("GNOSH")+20, 1)
		p.until("the keys are back in gnosh's pane after a click on nothing", keysBack)
	}

	// A click on the count drops the card down.
	click(0, col("1 artifact")+2, 1)
	height := func() int {
		n, _ := strconv.Atoi(p.tmux("display-message", "-p", "-t", strip, "#{pane_height}"))
		return n
	}
	p.until("the card has dropped down", func() bool { return height() >= 6 })
	p.until("the card shows the day and the artifact", func() bool {
		s := stripShows()
		return strings.Contains(s, "╭─ GNOSH ─") && strings.Contains(s, time.Now().Format("Monday, January 2, 2006")) &&
			strings.Contains(s, " with the missing years") && strings.Contains(s, "├─ 1 artifact ─") &&
			strings.Contains(s, "│ ✦ demo video") && strings.Contains(s, "demo.mp4 ↗")
	})
	shot("open")

	// q in the strip folds the card up, and q again closes the strip.
	p.tmux("send-keys", "-t", strip, "q")
	p.until("q folded the card up", func() bool { return height() == 1 })
	p.tmux("send-keys", "-t", strip, "q")
	p.until("q closed the strip", func() bool { return len(panes()) == 1 })

	// /panel opens it again, and closes it.
	toGnosh("/panel", "Enter")
	p.until("/panel opened the strip", func() bool { return len(panes()) == 2 })
	toGnosh("/panel", "Enter")
	p.until("/panel closed the strip", func() bool { return len(panes()) == 1 })
	p.see("gnosh's bar is hidden; /panel shows it again.")

	// With tmux's mouse off, as it is unless the person turns it on, the
	// terminal is asked for no click while gnosh's pane has the keys. /panel
	// says how the keys get to the bar, and the card's foot names the one that
	// closes it.
	p.tmux("set", "-g", "mouse", "off")
	toGnosh("/panel", "Enter")
	p.until("/panel opened the strip", func() bool { return len(panes()) == 2 })
	p.see("with tmux's mouse off, tmux's prefix and ↑ take the keys there, and Enter opens it")
	for _, l := range panes() {
		if id := strings.Fields(l)[0]; id != gnoshPane {
			strip = id
		}
	}
	p.until("the terminal is asked for no click", func() bool {
		return outer("display-message", "-p", "-t", "o", "#{mouse_any_flag}") == "0"
	})
	// (Its program takes keys once it shows the bar.)
	p.until("the strip shows the artifact", func() bool { return strings.Contains(stripShows(), "1 artifact") })
	toStrip := func() {
		outer("send-keys", "-t", "o", "C-b", "Up")
		p.until("tmux's own keys took the keys to the strip", func() bool {
			return p.tmux("display-message", "-p", "-t", strip, "#{pane_active}") == "1"
		})
	}
	toStrip()
	outer("send-keys", "-t", "o", "Enter")
	p.until("the card's foot names the key that closes it", func() bool { return strings.Contains(stripShows(), "╰─ q closes ─") })
	// While the strip has the keys tmux passes on what it asks of the terminal:
	// a click there copies too. It gives the keys back, and then none gets there.
	p.tmux("set-buffer", "nothing copied yet")
	for i, l := range strings.Split(stripShows(), "\n") {
		if strings.Contains(l, "demo video") {
			click(0, 140, i+1)
		}
	}
	p.until("the click copied the address", func() bool { return p.tmux("show-buffer") == address })
	p.until("the keys are back in gnosh's pane", keysBack)
	p.until("the terminal is asked for no click again", func() bool {
		return outer("display-message", "-p", "-t", "o", "#{mouse_any_flag}") == "0"
	})
	toStrip()
	outer("send-keys", "-t", "o", "q")
	p.until("q folded the card up", func() bool { return height() == 1 })
	// The mouse turned on: the next card's foot names what a click does.
	p.tmux("set", "-g", "mouse", "on")
	outer("send-keys", "-t", "o", "Enter")
	p.until("the card's foot names a click", func() bool {
		return strings.Contains(stripShows(), "╰─ click copies an address · ▴ closes ─")
	})

	// Open as gnosh ends: it closes with it.
	time.Sleep(200 * time.Millisecond)
	p.tmux("send-keys", "-t", gnoshPane, "C-d", "C-d")
	p.until("gnosh has ended", func() bool {
		return strings.Contains(p.tmux("capture-pane", "-p", "-t", gnoshPane), "gnosh ended with 0")
	})
	p.until("the strip closed with gnosh", func() bool { return len(panes()) == 1 })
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
