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

// TestTmuxPaneJumps shows, on a tmux server of the test's own, that going
// from the answers view to the conversation reads the pane's whole history,
// and leaves tmux in copy mode with the row asked for second on its screen.
// It runs only when GNOSH_TMUX=1, on a machine with tmux.
func TestTmuxPaneJumps(t *testing.T) {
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
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(tmux("capture-pane", "-p", "-t", p.pane), "200"); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the pane never showed the last line")
		}
	}

	// jumpTo goes to the row that reads line, and returns what tmux says of
	// its copy mode then: whether it is on, the row its cursor is on, and
	// the screen's row that cursor is in, from 0.
	jumpTo := func(line string) (found bool, says string) {
		t.Helper()
		found, err := p.jump(func(rows []string) int {
			if !slices.Contains(rows, "1") || !slices.Contains(rows, "200") {
				t.Fatalf("the rows are not the whole history: %d of them", len(rows))
			}
			return slices.Index(rows, line)
		}, "the place in the thread")
		if err != nil {
			t.Fatal(err)
		}
		return found, tmux("display-message", "-p", "-t", p.pane, "#{pane_in_mode} #{copy_cursor_line} #{copy_cursor_y}")
	}
	// The row asked for goes second on the screen (tmux draws its place in
	// the history, "[72/191]", over the first), the cursor on it.
	if found, says := jumpTo("120"); !found || says != "1 120 1" {
		t.Errorf("going to 120: found %v, tmux says %q, want \"1 120 1\"", found, says)
	}
	tmux("send-keys", "-t", p.pane, "-X", "cancel")
	// One on the last screenful cannot go that high: the cursor is on it
	// where it stands. The first of all has no row over it.
	if found, says := jumpTo("197"); !found || !strings.HasPrefix(says, "1 197 ") {
		t.Errorf("going to 197: found %v, tmux says %q", found, says)
	}
	tmux("send-keys", "-t", p.pane, "-X", "cancel")
	// (tmux's counter is on the end of that row, then.)
	if found, says := jumpTo("1"); !found || !strings.HasPrefix(says, "1 1 ") || !strings.HasSuffix(says, " 0") {
		t.Errorf("going to 1: found %v, tmux says %q, want it on row 0", found, says)
	}
	tmux("send-keys", "-t", p.pane, "-X", "cancel")
	// A place that is not there leaves the pane as it was.
	if found, says := jumpTo("no such line"); found || !strings.HasPrefix(says, "0 ") {
		t.Errorf("going to a line that is not there: found %v, tmux says %q", found, says)
	}
}

// TestTmuxPaneJumpsWhileItIsWrittenTo: rows that a session at work adds
// between the reading and the going do not move the place.
func TestTmuxPaneJumpsWhileItIsWrittenTo(t *testing.T) {
	if os.Getenv("GNOSH_TMUX") != "1" {
		t.Skip("set GNOSH_TMUX=1 to try Ctrl+Q's tmux pane")
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	sock := fmt.Sprintf("gnosh-ui-w-%d", os.Getpid())
	tmux := func(args ...string) string {
		cmd := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...)
		cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "TERM=xterm-256color")
		out, _ := cmd.CombinedOutput()
		return strings.TrimRight(string(out), "\n")
	}
	defer tmux("kill-server")
	tmux("new-session", "-d", "-s", "t", "-x", "60", "-y", "10", "i=0; while :; do i=$((i+1)); echo line $i; sleep 0.002; done")
	p := tmuxPane{pane: tmux("display-message", "-p", "-t", "t", "#{pane_id}"), sock: sock}
	time.Sleep(500 * time.Millisecond)
	for range 10 {
		found, err := p.jump(func(rows []string) int {
			// (As slow as a long conversation is to look through.)
			time.Sleep(40 * time.Millisecond)
			return slices.Index(rows, "line 57")
		}, "here")
		if got := tmux("display-message", "-p", "-t", p.pane, "#{pane_in_mode} #{copy_cursor_line}"); err != nil || !found || got != "1 line 57" {
			t.Fatalf("found %v (%v), and tmux says %q, want \"1 line 57\"", found, err, got)
		}
		tmux("send-keys", "-t", p.pane, "-X", "cancel")
	}
}
