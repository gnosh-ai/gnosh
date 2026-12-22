//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/picture"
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
	// gnosh itself ends, and is waited for, before the test's folders are
	// taken away: it writes its mem store as it ends, and a folder taken
	// from under that failed the test now and then.
	p.send("", "C-d", "C-d")
	p.see("gnosh ended with ")
}

// The pictures of a session on the person's own screen, through every piece
// but ssh itself (which internal/relay's TestPictureOverRealSSH tries): the
// real gnosh in tmux, reached over ssh, whose client is gnosh ssh's on the
// person's machine, as in the test above. The model delivers a picture of
// more than a megabyte: as its turn ends gnosh writes it through tmux, and
// gnosh ssh opens it, byte for byte, with nothing of it on the screen.
// /show opens it again. With another window of tmux in front nothing can
// come through, and gnosh says that it did not send; /show does, once the
// person is back. It runs only with GNOSH_UI_TMUX=1, where tmux and script
// are installed.
func TestPicturesOpenOverSSHInTmux(t *testing.T) {
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("script is not installed")
	}
	delivers := func(id, label string) apptest.Reply {
		return apptest.Reply{Calls: []apptest.Call{{ID: id, Name: "Deliver", Args: fmt.Sprintf(`{"label":%q,"target":"noise.png"}`, label)}}}
	}
	release := make(chan struct{})
	w := apptest.NewWorld(t, delivers("c1", "a noisy picture"), apptest.Reply{Text: "There it is."},
		delivers("c2", "the same once more"), apptest.Reply{Text: "And again.", Hold: release})
	asksAnswered(w)
	w.Settings(`{"options": {"deliverablesServer": "127.0.0.1:0"}}`)
	noisy := noisePNG(t, 700)
	if len(noisy) < 1<<20 || len(noisy) > 2<<20 {
		t.Fatalf("the picture has %d bytes, and is to have from one to two megabytes", len(noisy))
	}
	w.Write("noise.png", string(noisy))
	command := "env -i"
	for _, kv := range append(w.Env(), "TERM=tmux-256color", "SSH_CONNECTION=203.0.113.5 50000 203.0.113.6 22") {
		command += " " + quoted(kv)
	}
	command += ` TMUX="$TMUX" TMUX_PANE="$TMUX_PANE" ` + quoted(binary) + `; echo "gnosh ended with $?"; exec sleep 3600`
	p := openTmux(t, w, command)
	p.see("GNOSH", "test-model", "idle")

	socket := p.tmux("display-message", "-p", "-t", "main", "#{socket_path}")
	// (tmux takes SSH_CONNECTION from each client that joins, as it does
	// from a login's.)
	ssh := w.Script(w.Root+"/fakebin-relay/ssh", fmt.Sprintf(`exec env TERM=xterm-256color SSH_CONNECTION="203.0.113.5 50000 203.0.113.6 22" script -qfec "tmux -S %s attach -t main" /dev/null
`, socket))
	opened := make(chan []string, 8)
	fronts := make(chan bool, 8)
	viewer := &picture.Viewer{Dir: w.Root + "/cache", Open: func(_ context.Context, files []string, front bool) error {
		opened <- files
		fronts <- front
		return nil
	}}
	term := openTerminal(t)
	done := make(chan int, 1)
	go func() {
		done <- relay.Run(relay.Options{SSH: ssh, Args: []string{"box"}, In: term.slave, Out: term.slave, Err: term.slave,
			Show: viewer.Show, Notify: func(text string) { t.Logf("a notice: %s", text) }})
	}()
	p.until("gnosh ssh's client is attached", func() bool { return p.tmux("list-clients") != "" })
	arrived := func(when, name string) {
		t.Helper()
		select {
		case files := <-opened:
			if len(files) != 1 || !strings.HasSuffix(files[0], "/"+name+".png") {
				t.Fatalf("%s: opened were %q", when, files)
			}
			if got, err := os.ReadFile(files[0]); err != nil || !bytes.Equal(got, noisy) {
				t.Fatalf("%s: the file opened holds %d bytes (%v), and the picture has %d", when, len(got), err, len(noisy))
			}
			if !<-fronts {
				t.Errorf("%s: the person pressed a key a moment ago, and it opened behind their windows", when)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: the picture was never opened. tmux shows:\n%s", when, p.screen())
		}
	}

	p.send("draw me a picture", "Enter")
	// (gnosh breaks its lines where the window ends: they are read as words.)
	says := func(pane, words string) {
		t.Helper()
		p.until(fmt.Sprintf("gnosh says %q", words), func() bool {
			return strings.Contains(strings.Join(strings.Fields(p.tmux("capture-pane", "-p", "-t", pane, "-S", "-")), " "), words)
		})
	}
	says("main", "a noisy picture · delivered · /show opens it on your machine")
	says("main", "There it is.")
	says("main", "Sent to the machine your terminal is on, where gnosh ssh opens it: a noisy picture. /show sends it again.")
	arrived("as the turn ended", "a noisy picture")
	p.send("/show", "Enter")
	says("main", "gnosh ssh there opens it.")
	arrived("with /show", "a noisy picture")

	// Nothing of it is on the screen, and gnosh's is as it was: the box at
	// the bottom, and what is typed in it.
	p.send("and one more")
	p.see("> and one more")
	for _, where := range []struct{ what, shows string }{{"the pane", p.screen()}, {"its last screen", p.tmux("capture-pane", "-p", "-t", "main")}} {
		for _, bad := range []string{"46674", "Ptmux", "iVBORw0KGgo"} {
			if strings.Contains(where.shows, bad) {
				t.Errorf("%s shows %q:\n%s", where.what, bad, where.shows)
			}
		}
	}

	// Another window in front as the next turn ends.
	p.send("", "Enter")
	p.see("the same once more · delivered")
	p.tmux("new-window", "-t", "main:9", "sleep 3600")
	p.until("the other window is in front", func() bool { return p.tmux("display-message", "-p", "-t", "main", "#{window_index}") == "9" })
	close(release)
	says("main:0", "This turn's picture was not sent to your machine: nobody has this window of tmux on their screen.")
	select {
	case files := <-opened:
		t.Errorf("with another window in front %q was opened", files)
	case <-time.After(time.Second):
	}
	p.tmux("select-window", "-t", "main:0")
	p.send("/show", "Enter")
	arrived("with /show after the person came back", "the same once more")

	p.tmux("detach-client", "-s", "main")
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("gnosh ssh did not end when its client left")
	}
	// gnosh itself ends, and is waited for, before the test's folders are
	// taken away: it writes its mem store as it ends, and a folder taken
	// from under that failed the test now and then.
	p.send("", "C-d", "C-d")
	p.see("gnosh ended with ")
}

// A file of text the model delivers goes the same way (spec/DECISIONS.md
// item 485): through tmux to gnosh ssh, which opens it with the editor of
// text as fetch.py.txt, byte for byte, and nothing of it is on the screen.
// /show opens it again. It runs only with GNOSH_UI_TMUX=1, where tmux and
// script are installed.
func TestTextOpensOverSSHInTmux(t *testing.T) {
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("script is not installed")
	}
	w := apptest.NewWorld(t, apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Deliver", Args: `{"label":"fetch.py","target":"fetch.py"}`}}},
		apptest.Reply{Text: "There it is."})
	asksAnswered(w)
	w.Settings(`{"options": {"deliverablesServer": "127.0.0.1:0"}}`)
	script := "import sys\n\nfor arg in sys.argv[1:]:\n\tprint(f\"{arg!r}\")\n" + strings.Repeat("# a long line of comment to make it more than one piece\n", 200)
	w.Write("fetch.py", script)
	command := "env -i"
	for _, kv := range append(w.Env(), "TERM=tmux-256color", "SSH_CONNECTION=203.0.113.5 50000 203.0.113.6 22") {
		command += " " + quoted(kv)
	}
	command += ` TMUX="$TMUX" TMUX_PANE="$TMUX_PANE" ` + quoted(binary) + `; echo "gnosh ended with $?"; exec sleep 3600`
	p := openTmux(t, w, command)
	p.see("GNOSH", "test-model", "idle")

	socket := p.tmux("display-message", "-p", "-t", "main", "#{socket_path}")
	ssh := w.Script(w.Root+"/fakebin-relay/ssh", fmt.Sprintf(`exec env TERM=xterm-256color SSH_CONNECTION="203.0.113.5 50000 203.0.113.6 22" script -qfec "tmux -S %s attach -t main" /dev/null
`, socket))
	opened := make(chan []string, 8)
	viewer := &picture.Viewer{Dir: w.Root + "/cache/pictures", TextDir: w.Root + "/cache/text",
		Open: func(_ context.Context, files []string, _ bool) error {
			t.Errorf("pictures were opened: %q", files)
			return nil
		},
		OpenText: func(_ context.Context, files []string, _ bool) error {
			opened <- files
			return nil
		}}
	term := openTerminal(t)
	done := make(chan int, 1)
	go func() {
		done <- relay.Run(relay.Options{SSH: ssh, Args: []string{"box"}, In: term.slave, Out: term.slave, Err: term.slave,
			Show: viewer.Show, ShowText: viewer.ShowText, Notify: func(text string) { t.Logf("a notice: %s", text) }})
	}()
	p.until("gnosh ssh's client is attached", func() bool { return p.tmux("list-clients") != "" })
	arrived := func(when string) {
		t.Helper()
		select {
		case files := <-opened:
			if len(files) != 1 || !strings.HasSuffix(files[0], "/fetch.py.txt") {
				t.Fatalf("%s: opened were %q", when, files)
			}
			if got, err := os.ReadFile(files[0]); err != nil || string(got) != script {
				t.Fatalf("%s: the file opened holds %d bytes (%v), and the script has %d", when, len(got), err, len(script))
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: the file was never opened. tmux shows:\n%s", when, p.screen())
		}
	}
	says := func(words string) {
		t.Helper()
		p.until(fmt.Sprintf("gnosh says %q", words), func() bool {
			return strings.Contains(strings.Join(strings.Fields(p.tmux("capture-pane", "-p", "-t", "main", "-S", "-")), " "), words)
		})
	}

	p.send("write me a script", "Enter")
	says("There it is.")
	says("Sent to the machine your terminal is on, where gnosh ssh opens it: fetch.py. /show sends it again.")
	arrived("as the turn ended")
	p.send("/show fetch.py", "Enter")
	says("gnosh ssh there opens it.")
	arrived("with /show")
	if shows := p.tmux("capture-pane", "-p", "-t", "main"); strings.Contains(shows, "46674") || strings.Contains(shows, "Ptmux") {
		t.Errorf("the pane shows the sequence:\n%s", shows)
	}

	p.tmux("detach-client", "-s", "main")
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("gnosh ssh did not end when its client left")
	}
	p.send("", "C-d", "C-d")
	p.see("gnosh ended with ")
}

// noisePNG is a PNG of n by n pixels of noise, which no encoder makes
// small.
func noisePNG(t *testing.T, n int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	rnd := rand.New(rand.NewPCG(8, 9))
	for i := range img.Pix {
		if img.Pix[i] = uint8(rnd.Uint32()); i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
