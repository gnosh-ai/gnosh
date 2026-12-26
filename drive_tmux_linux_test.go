package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/drive"
	"github.com/gnosh-ai/gnosh/internal/relay"
)

// macTerminal stands in for Apple's Terminal on the person's machine: it
// opens nothing and says what it was asked.
type macTerminal struct {
	mu  sync.Mutex
	ran []string
}

func (m *macTerminal) Run(_ context.Context, a drive.TerminalArgs) (drive.Window, error) {
	m.mu.Lock()
	m.ran = append(m.ran, a.Command)
	m.mu.Unlock()
	return drive.Window{Window: "ttys042", Command: a.Command, Text: "tests passed on the Mac"}, nil
}

func (m *macTerminal) Read(_ context.Context, a drive.TerminalArgs) (drive.Window, error) {
	return drive.Window{Window: a.Window}, nil
}

func (m *macTerminal) Type(_ context.Context, a drive.TerminalArgs) (drive.Window, error) {
	return drive.Window{Window: a.Window}, nil
}

func (m *macTerminal) Key(_ context.Context, a drive.TerminalArgs) (drive.Window, error) {
	return drive.Window{Window: a.Window}, nil
}

func (m *macTerminal) Close(_ context.Context, a drive.TerminalArgs) (drive.Window, error) {
	return drive.Window{Window: a.Window, Gone: true}, nil
}

func (m *macTerminal) List(context.Context) ([]drive.Window, error) { return nil, nil }

// The Terminal tool over ssh through every piece but ssh itself: the real
// gnosh runs in tmux as on a box reached over ssh, and the tmux client that
// shows it is gnosh ssh's, as on the person's own machine (a stand-in for
// ssh that attaches to tmux in a terminal of its own). The model calls
// Terminal: gnosh turns tmux's passthrough on and writes its request for a
// link, tmux passes it to the client, gnosh ssh finds it, the person's
// settings let the machine in, and gnosh ssh's login runs gnosh drive-link
// here (the stand-in runs the login's command as the far side's shell
// would); gnosh connects to it with the request's name, the person's machine
// runs the command, and what it says goes to the model. When the session
// ends the link does, and gnosh ssh says so. It runs only with
// GNOSH_UI_TMUX=1, where tmux and script are installed.
func TestTerminalOverSSHInTmux(t *testing.T) {
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("script is not installed")
	}
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Terminal", Args: `{"action":"run","command":"make test","wait":5}`}}},
		apptest.Reply{Text: "The tests pass on your Mac."})
	asksAnswered(w)
	// The login runs the gnosh the installers put in the home folder: the
	// test's.
	if err := os.MkdirAll(w.Home+"/.local/bin", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(binary, w.Home+"/.local/bin/gnosh"); err != nil {
		t.Fatal(err)
	}
	command := "env -i"
	for _, kv := range append(w.Env(), "TERM=tmux-256color", "SSH_CONNECTION=203.0.113.5 50000 203.0.113.6 22") {
		command += " " + quoted(kv)
	}
	command += ` TMUX="$TMUX" TMUX_PANE="$TMUX_PANE" ` + quoted(binary) + ` -y; echo "gnosh ended with $?"; exec sleep 3600`
	p := openTmux(t, w, command)
	p.see("GNOSH", "test-model", "idle")

	socket := p.tmux("display-message", "-p", "-t", "main", "#{socket_path}")
	logins := w.Root + "/logins"
	ssh := w.Script(w.Root+"/fakebin-relay/ssh", fmt.Sprintf(`case "$*" in
*ClearAllForwardings=yes*)
	echo "$*" >> %s
	eval "last=\${$#}"
	HOME=%s exec sh -c "$last" ;;
esac
exec env TERM=xterm-256color script -qfec "tmux -S %s attach -t main" /dev/null
`, quoted(logins), quoted(w.Home), socket))

	term := openTerminal(t)
	mac := &macTerminal{}
	var mu sync.Mutex
	var said []string
	done := make(chan int, 1)
	go func() {
		done <- relay.Run(relay.Options{SSH: ssh, Args: []string{"box"}, In: term.slave, Out: term.slave, Err: term.slave,
			DriveAccess: func(host string) relay.DriveAccess {
				return relay.DriveAccess{Allowed: host == "box", Hosted: true, StateDir: t.TempDir(), Home: w.Home, Why: "not listed"}
			},
			NewMac:  func(host string, a relay.DriveAccess) *drive.Mac { return &drive.Mac{Terminal: mac} },
			Confirm: func(context.Context, string) bool { return true },
			Notify: func(text string) {
				mu.Lock()
				said = append(said, text)
				mu.Unlock()
			}})
	}()
	notices := func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(said, "\n")
	}
	p.until("gnosh ssh's client is attached", func() bool { return p.tmux("list-clients") != "" })

	p.send("run the tests on my Mac", "Enter")
	p.see("The tests pass on your Mac.")
	found := false
	for _, r := range ownRequests(w) {
		if strings.Contains(string(r.Body), "tests passed on the Mac") {
			found = true
		}
	}
	if !found {
		t.Error("what the person's machine said did not go to the model")
	}
	mac.mu.Lock()
	ran := strings.Join(mac.ran, "|")
	mac.mu.Unlock()
	if ran != "make test" {
		t.Errorf("the person's machine ran %q", ran)
	}
	if got := p.tmux("show-options", "-p", "-v", "-t", "main", "allow-passthrough"); got != "on" {
		t.Errorf("gnosh's pane has allow-passthrough %q, want on", got)
	}
	if b, _ := os.ReadFile(logins); strings.Count(string(b), "ClearAllForwardings=yes") != 1 || !strings.Contains(string(b), drive.LinkWord) {
		t.Errorf("gnosh ssh's logins: %q, want one, of drive-link", b)
	}
	p.until("gnosh ssh says a link opened", func() bool { return strings.Contains(notices(), "box is opening a link to drive this machine") })

	// The session ends, and its link with it.
	p.send("", "C-d", "C-d")
	p.see("gnosh ended with ")
	p.until("gnosh ssh says the link ended", func() bool { return strings.Contains(notices(), "box stopped driving this machine.") })
	if entries, _ := os.ReadDir(w.Home + "/" + drive.Dir); len(entries) != 0 {
		t.Errorf("the link left behind %v", entries)
	}
	p.tmux("detach-client", "-s", "main")
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("gnosh ssh did not end when its client left")
	}
}
