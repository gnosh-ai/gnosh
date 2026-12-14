//go:build linux

package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/relay"
)

// Ctrl+V over ssh through every piece but ssh itself (which
// internal/relay's TestPictureOverRealSSH tries): the real gnosh runs in
// tmux as it does on a box reached over ssh (SSH_CONNECTION is set), and
// the tmux client that shows it is gnosh ssh's, as on the person's own
// machine: a stand-in for ssh that attaches to tmux in a terminal of its
// own (script) and writes what tmux draws on its output, as ssh would. A
// person presses Ctrl+V: gnosh turns tmux's passthrough on for its pane
// and writes its request, tmux passes it on to the client, gnosh ssh finds
// it on its way through, takes the picture off a stand-in clipboard and
// runs its login (the stand-in runs the receiving command here, as the
// far side's shell would), and gnosh takes the picture into the box as
// @image-1, which goes to the model with the prompt as a picture. It runs
// only with GNOSH_UI_TMUX=1, where tmux and script are installed.
func TestPictureOverSSHInTmux(t *testing.T) {
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("script is not installed")
	}
	w := apptest.NewWorld(t, apptest.Reply{Text: "A dot of a picture."})
	asksAnswered(w)
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	command := "env -i"
	for _, kv := range append(w.Env(), "TERM=tmux-256color", "SSH_CONNECTION=203.0.113.5 50000 203.0.113.6 22") {
		command += " " + quoted(kv)
	}
	command += ` TMUX="$TMUX" TMUX_PANE="$TMUX_PANE" ` + quoted(binary) + `; echo "gnosh ended with $?"; exec sleep 3600`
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
	var mu sync.Mutex
	var said []string
	done := make(chan int, 1)
	go func() {
		done <- relay.Run(relay.Options{SSH: ssh, Args: []string{"box"}, In: term.slave, Out: term.slave, Err: term.slave,
			Picture: func(context.Context) ([]byte, error) { return png, nil },
			Notify: func(text string) {
				mu.Lock()
				said = append(said, text)
				mu.Unlock()
			}})
	}()
	p.until("gnosh ssh's client is attached", func() bool { return p.tmux("list-clients") != "" })

	p.send("what is in", "C-v")
	p.see("@image-1")
	if got := p.tmux("show-options", "-p", "-v", "-t", "main", "allow-passthrough"); got != "on" {
		t.Errorf("gnosh's pane has allow-passthrough %q, want on", got)
	}
	p.send("", "Enter")
	p.see("A dot of a picture.")
	if b, _ := os.ReadFile(logins); strings.Count(string(b), "ClearAllForwardings=yes") != 1 {
		t.Errorf("gnosh ssh's logins: %q, want one", b)
	}
	if entries, _ := os.ReadDir(w.Home + "/.gnosh/incoming"); len(entries) != 0 {
		t.Errorf("what came is still in incoming: %v", entries)
	}
	found := false
	for _, r := range ownRequests(w) {
		if body := string(r.Body); strings.Contains(body, "image/png") && strings.Contains(body, "iVBORw0KGgo") {
			found = true
		}
	}
	if !found {
		t.Error("the picture did not go to the model with the prompt")
	}
	notices := func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(said, "\n")
	}
	p.until("gnosh ssh says the far side asked", func() bool { return strings.Contains(notices(), "box asked for the picture on your clipboard") })
	if strings.Contains(notices(), "did not reach") {
		t.Errorf("the notices: %q", notices())
	}

	p.tmux("detach-client", "-s", "main")
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("gnosh ssh did not end when its client left")
	}
}
