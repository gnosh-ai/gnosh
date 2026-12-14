//go:build unix

package ui

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestTmuxPaneScrollsBack shows, on a tmux server of the test's own, that
// Ctrl+Q's tmux pane reads the pane's whole history, and that scrollBack
// puts tmux in copy mode with the row asked for at the top of its view:
// goto-line counts back from the end of the history. It runs only when
// GNOSH_TMUX=1, on a machine with tmux.
func TestTmuxPaneScrollsBack(t *testing.T) {
	if os.Getenv("GNOSH_TMUX") != "1" {
		t.Skip("set GNOSH_TMUX=1 to try Ctrl+Q's tmux pane")
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	sock := fmt.Sprintf("gnosh-ui-%d", os.Getpid())
	tmux := func(args ...string) string {
		cmd := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...)
		cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "TERM=xterm-256color")
		out, _ := cmd.CombinedOutput()
		return strings.TrimRight(string(out), "\n")
	}
	defer tmux("kill-server")
	tmux("new-session", "-d", "-s", "t", "-x", "60", "-y", "10", "seq 1 200; sleep 3600")
	p := tmuxPane{pane: tmux("display-message", "-p", "-t", "t", "#{pane_id}"), sock: sock}

	var rows []string
	var above int
	for deadline := time.Now().Add(5 * time.Second); ; {
		var err error
		rows, above, err = p.history()
		if err == nil && slices.Contains(rows, "200") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the pane never showed the last line: %v %q", err, rows)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !slices.Contains(rows, "1") || above < 150 {
		t.Fatalf("the history is not whole: %d rows, %d above the screen", len(rows), above)
	}
	top := slices.Index(rows, "120")
	back := above - top
	if err := p.scrollBack(back, "the answer to your last prompt"); err != nil {
		t.Fatal(err)
	}
	if got, want := tmux("display-message", "-p", "-t", p.pane, "#{pane_in_mode} #{scroll_position}"), fmt.Sprintf("1 %d", back); got != want {
		t.Fatalf("tmux says %q of its copy mode, want %q", got, want)
	}
	tmux("send-keys", "-t", p.pane, "-X", "top-line")
	// (tmux draws its place in the history, "[72/191]", over the top row.)
	if got := tmux("display-message", "-p", "-t", p.pane, "#{copy_cursor_line}"); !strings.HasPrefix(got+" ", "120 ") {
		t.Fatalf("the top row of tmux's view is %q, want 120", got)
	}
}
