//go:build linux

package relay

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/picture"
	"github.com/gnosh-ai/gnosh/internal/term"
)

// Ctrl+V over ssh from end to end, with real OpenSSH and real tmux: gnosh
// ssh at a terminal logs in to an sshd of the test's own, where tmux runs
// with a pane that asks for a picture as gnosh does (passthrough turned on
// for the pane, the request wrapped for it). tmux passes the request on to
// the terminal, gnosh ssh finds it, takes the picture off a stand-in
// clipboard, and sends it through a login of its own: real ssh with the
// session's own arguments, which writes it, whole, into the far side's
// folder, where the pane sees it come. Nothing of that login reaches the
// screen. Then the pane sends pictures of its own, more than a megabyte of
// them, as gnosh does as a turn ends: they come through the same ssh, whole,
// and are opened on this side, and the screen is as it was.
// It runs only with GNOSH_SSHD=1, where sshd, ssh, ssh-keygen and
// tmux are installed; the sshd listens on 127.0.0.1 only, with keys made
// for the test.
func TestPictureOverRealSSH(t *testing.T) {
	if os.Getenv("GNOSH_SSHD") != "1" {
		t.Skip("set GNOSH_SSHD=1 to send a picture through a real sshd")
	}
	sshd := "/usr/sbin/sshd"
	if _, err := os.Stat(sshd); err != nil {
		t.Skip("no sshd")
	}
	for _, tool := range []string{"ssh", "ssh-keygen", "tmux"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	write := func(name, content string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(at(name), []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"host_key", "user_key"} {
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", key, "-f", at(key)).CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen: %v %s", err, out)
		}
	}
	userPub, _ := os.ReadFile(at("user_key.pub"))
	hostPub, _ := os.ReadFile(at("host_key.pub"))
	write("authorized_keys", string(userPub), 0o600)

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	// The session forwards a port of its own, and gives up if it cannot
	// (ExitOnForwardFailure): the login that sends the picture would fail
	// too were it to forward the port again.
	l, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	forwarded := l.Addr().(*net.TCPAddr).Port
	l.Close()
	write("sshd_config", fmt.Sprintf(`Port %d
ListenAddress 127.0.0.1
HostKey %s
PidFile %s
AuthorizedKeysFile %s
StrictModes no
UsePAM no
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
PermitRootLogin prohibit-password
AllowTcpForwarding no
X11Forwarding no
LogLevel ERROR
`, port, at("host_key"), at("sshd.pid"), at("authorized_keys")), 0o600)
	write("known_hosts", fmt.Sprintf("[127.0.0.1]:%d %s", port, hostPub), 0o600)
	write("ssh_config", fmt.Sprintf(`Host box
  HostName 127.0.0.1
  Port %d
  User %s
  IdentityFile %s
  IdentitiesOnly yes
  IdentityAgent none
  UserKnownHostsFile %s
  StrictHostKeyChecking yes
  LogLevel ERROR
  ExitOnForwardFailure yes
  LocalForward 127.0.0.1:%d 127.0.0.1:%d
`, port, me.Username, at("user_key"), at("known_hosts"), forwarded, port), 0o600)

	server := exec.Command(sshd, "-D", "-e", "-f", at("sshd_config"))
	var serverSaid strings.Builder
	server.Stderr = &serverSaid
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = server.Process.Kill()
		_ = server.Wait()
		if t.Failed() {
			t.Logf("sshd said: %s", serverSaid.String())
		}
	})
	for deadline := time.Now().Add(10 * time.Second); ; {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sshd never listened: %s", serverSaid.String())
		}
		time.Sleep(20 * time.Millisecond)
	}

	// The far side: tmux, whose pane asks for the picture once a client
	// shows it, and says when it comes.
	name := strings.Repeat("e5", 16)
	incoming := at("incoming")
	socket := fmt.Sprintf("gnosh-relay-%d", os.Getpid())
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", socket, "kill-server").Run() })
	write("request", term.TmuxWrap(term.PictureAsk(name)), 0o600)
	noisy := noisePNG(t, 700)
	if len(noisy) < 1<<20 {
		t.Fatalf("the picture has %d bytes, and is to have more than a megabyte", len(noisy))
	}
	batch, err := picture.Batch{Pictures: []picture.Picture{{Name: "noise", Data: noisy}, {Name: "dot", Data: png1}}}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	var pieces strings.Builder
	for _, seq := range term.PictureShow(strings.Repeat("7d", 16), batch) {
		pieces.WriteString(term.TmuxWrap(seq))
	}
	write("pictures", pieces.String(), 0o600)
	write("pane.sh", fmt.Sprintf(`while [ -z "$(tmux -L %[1]s list-clients 2>/dev/null)" ]; do sleep 0.1; done
tmux -L %[1]s set-option -p -t "$TMUX_PANE" allow-passthrough on
sleep 0.3
cat %[2]s
i=0
while [ ! -f %[3]s/%[4]s.png ] && [ $i -lt 400 ]; do sleep 0.05; i=$((i+1)); done
echo "the picture came: $(wc -c < %[3]s/%[4]s.png) bytes"
cat %[5]s
echo "the pictures went"
sleep 1
`, socket, at("request"), incoming, name, at("pictures")), 0o700)

	scr := newScreen(t, 30, 100)
	t.Setenv("TERM", "xterm-256color")
	clip := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("pixels ", 1000))
	var mu sync.Mutex
	var said []string
	opened := make(chan []string, 4)
	viewer := &picture.Viewer{Dir: at("cache"), Open: func(_ context.Context, files []string, front bool) error {
		if front {
			t.Error("the pictures were opened in front")
		}
		opened <- files
		return nil
	}}
	done := make(chan int, 1)
	go func() {
		done <- Run(Options{SSH: "ssh", In: scr.slave, Out: scr.slave, Err: scr.slave,
			Args:     []string{"-F", at("ssh_config"), "-t", "box", "tmux", "-L", socket, "-f", "/dev/null", "new-session", "-s", "far", "sh " + at("pane.sh")},
			Incoming: incoming,
			Picture:  func(context.Context) ([]byte, error) { return clip, nil },
			Show:     viewer.Show,
			Notify: func(text string) {
				mu.Lock()
				said = append(said, text)
				mu.Unlock()
			}})
	}()
	scr.see(fmt.Sprintf("the picture came: %d bytes", len(clip)))
	if b, err := os.ReadFile(filepath.Join(incoming, name+".png")); err != nil || string(b) != string(clip) {
		t.Errorf("the picture on the far side: %d bytes, %v", len(b), err)
	}
	scr.see("the pictures went")
	select {
	case files := <-opened:
		if len(files) != 2 {
			t.Fatalf("opened were %q", files)
		}
		if got, err := os.ReadFile(files[0]); err != nil || !bytes.Equal(got, noisy) {
			t.Errorf("%s holds %d bytes (%v), and %d were sent", files[0], len(got), err, len(noisy))
		}
		if got, err := os.ReadFile(files[1]); err != nil || !bytes.Equal(got, png1) {
			t.Errorf("%s is not what was sent (%v)", files[1], err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the pictures were never opened")
	}
	if info, err := os.Stat(incoming); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the far side's folder: %v, %v", info, err)
	}
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("gnosh ssh did not end with the session")
	}
	mu.Lock()
	defer mu.Unlock()
	for _, s := range said {
		if strings.Contains(s, "did not reach") {
			t.Errorf("a notice said %q", s)
		}
	}
	if scr.shows("Address already in use") || scr.shows("cannot listen") {
		t.Error("the picture's login tried the session's forwarding")
	}
}
