package apptest

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
)

// tmuxServers counts the servers Tmux has named.
var tmuxServers atomic.Int32

// Tmux is a tmux server of a test's own, which ends with the test: how to give
// it a command and read what tmux says to it, and its socket's name (tmux -L).
// The test is skipped where tmux is not installed.
//
// No two servers have one name: started under the name of one that was just
// ended, tmux 3.4 fails now and then.
func Tmux(t testing.TB) (tmux func(args ...string) string, socket string) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	socket = fmt.Sprintf("gnosh-test-%d-%d", os.Getpid(), tmuxServers.Add(1))
	tmux = func(args ...string) string {
		cmd := exec.Command("tmux", append([]string{"-L", socket, "-f", "/dev/null"}, args...)...)
		cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "TERM=xterm-256color")
		out, _ := cmd.CombinedOutput()
		return strings.TrimRight(string(out), "\n")
	}
	t.Cleanup(func() { tmux("kill-server") })
	return tmux, socket
}
