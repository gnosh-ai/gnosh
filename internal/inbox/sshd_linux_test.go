//go:build linux

package inbox

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/cli"
)

// helperEnv marks the test program run as gnosh by an sshd's forced
// command, and helperHome is the home folder it is to use.
const (
	helperEnv  = "INBOX_TEST_HELPER"
	helperHome = "INBOX_TEST_HOME"
)

// TestInboxHelperProcess is not a test: it is gnosh, with the inbox, as
// the line of a sender's key runs it, when the test program is started so
// (helperEnv). The words after "--" are gnosh's; SSH_ORIGINAL_COMMAND, what
// the sender asked for, is passed on, for gnosh to leave alone.
func TestInboxHelperProcess(t *testing.T) {
	if os.Getenv(helperEnv) != "1" {
		t.Skip("run by the real-sshd test only")
	}
	at := slices.Index(os.Args, "--")
	home := os.Getenv(helperHome)
	code := app.Main(context.Background(), app.Options{
		Args:   os.Args[at+1:],
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Environ: []string{
			"HOME=" + home,
			"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
			"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
			"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
			"PATH=" + os.Getenv("PATH"),
			"SSH_ORIGINAL_COMMAND=" + os.Getenv("SSH_ORIGINAL_COMMAND"),
		},
		Cwd:      home,
		Features: []app.Feature{New(Options{})},
		Build:    cli.Build{Commit: "0123456789ab", Time: time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)},
		BuildID:  "test-build",
	})
	os.Exit(code)
}

// The inbox through a real sshd: the line gnosh inbox allow makes lets a
// key leave a message and do nothing else, whatever its sender asks for (a
// command, a terminal, a forwarded port); gnosh inbox send, with the key
// gnosh inbox key made, reaches gnosh inbox take on the far side; and a key
// that was not let in leaves nothing. It runs only with GNOSH_SSHD=1, where
// sshd, ssh and ssh-keygen are installed; the sshd listens on 127.0.0.1
// only, with keys made for the test.
func TestInboxOverRealSSH(t *testing.T) {
	if os.Getenv("GNOSH_SSHD") != "1" {
		t.Skip("set GNOSH_SSHD=1 to send messages through a real sshd")
	}
	sshd := "/usr/sbin/sshd"
	if _, err := os.Stat(sshd); err != nil {
		t.Skip("no sshd")
	}
	for _, tool := range []string{"ssh", "ssh-keygen"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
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
	keygen := func(name string) PublicKey {
		t.Helper()
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", name, "-f", at(name)).CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen: %v %s", err, out)
		}
		pub, _ := os.ReadFile(at(name + ".pub"))
		return mustParse(t, string(pub))
	}
	keygen("host_key")
	hostPub, _ := os.ReadFile(at("host_key.pub"))
	box2Key := keygen("box2_key")
	keygen("stranger_key")

	// The far side's home, and the gnosh its lines run: this test program,
	// as TestInboxHelperProcess.
	farHome := at("far-home")
	if err := os.MkdirAll(farHome, 0o700); err != nil {
		t.Fatal(err)
	}
	write("gnosh", fmt.Sprintf("#!/bin/sh\nexec env %s=1 %s=%s %s -test.run='^TestInboxHelperProcess$' -- \"$@\"\n", helperEnv, helperHome, farHome, self), 0o755)
	line, err := KeyLine(at("gnosh"), "", "box2", box2Key)
	if err != nil {
		t.Fatal(err)
	}
	write("authorized_keys", line+"\n", 0o600)

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	// Forwarding is allowed by the server as a whole: what refuses it to
	// an inbox key is the line's restrict.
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
AllowTcpForwarding yes
PermitTTY yes
X11Forwarding no
LogLevel ERROR
`, port, at("host_key"), at("sshd.pid"), at("authorized_keys")), 0o600)
	write("known_hosts", fmt.Sprintf("[127.0.0.1]:%d %s", port, hostPub), 0o600)
	write("ssh_config", fmt.Sprintf(`Host box
  HostName 127.0.0.1
  Port %d
  User %s
  IdentityAgent none
  UserKnownHostsFile %s
  StrictHostKeyChecking yes
  LogLevel ERROR
`, port, me.Username, at("known_hosts")), 0o600)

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

	far := Open(filepath.Join(farHome, ".local", "share", "gnosh"))
	// ssh runs ssh with the test's config and key, the words given, and
	// stdin; it returns the exit code and what was said.
	ssh := func(key, stdin string, args ...string) (int, string, string) {
		t.Helper()
		all := append([]string{"-F", at("ssh_config"), "-i", at(key), "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes"}, args...)
		cmd := exec.Command("ssh", all...)
		cmd.Stdin = strings.NewReader(stdin)
		var out, errb strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		code := 0
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return code, out.String(), errb.String()
	}
	messages := func() []Message {
		t.Helper()
		all, _, err := far.List()
		if err != nil {
			t.Fatal(err)
		}
		return all
	}

	// What the sender asks to run is not run: the line's command is, with
	// the line's name.
	code, out, said := ssh("box2_key", "the backup is done\n", "-T", "box", "touch "+at("pwned")+"; gnosh inbox take --from desk")
	if code != 0 || !strings.HasPrefix(out, "taken ") {
		t.Fatalf("a message through the key's line: exit %d, %q, %q", code, out, said)
	}
	if _, err := os.Stat(at("pwned")); err == nil {
		t.Error("the command the sender asked for ran")
	}
	if all := messages(); len(all) != 1 || all[0].From != "box2" || all[0].Text != "the backup is done\n" {
		t.Errorf("the far inbox holds %+v, want one message from box2", all)
	}

	// No terminal: the request is refused, and the line's command runs.
	code, _, said = ssh("box2_key", "with a terminal asked for\n", "-tt", "box")
	if !strings.Contains(said, "PTY allocation request failed") {
		t.Errorf("a terminal asked for: exit %d, %q; want the request refused", code, said)
	}

	// No forwarding: a port asked for on the far side is refused.
	code, _, said = ssh("box2_key", "with a port\n", "-T", "-o", "ExitOnForwardFailure=yes", "-R", fmt.Sprintf("127.0.0.1:0:127.0.0.1:%d", port), "box")
	if code == 0 || !strings.Contains(said, "forwarding failed") {
		t.Errorf("a forwarded port asked for: exit %d, %q; want it refused", code, said)
	}

	// A key that was never let in leaves nothing.
	before := len(messages())
	if code, _, _ := ssh("stranger_key", "let me in", "-T", "box"); code == 0 {
		t.Error("a key with no line was let in")
	}
	if got := len(messages()); got != before {
		t.Errorf("a key with no line left a message: %d before, %d after", before, got)
	}

	// gnosh inbox send, with the key gnosh inbox key made, as the far side
	// lets it in with gnosh inbox allow --write.
	nearHome := at("near-home")
	near := Open(filepath.Join(nearHome, ".local", "share", "gnosh"))
	keyLine, made, err := near.Key(context.Background(), "ssh-keygen")
	if err != nil || !made {
		t.Fatalf("the near side's key: %v %v", made, err)
	}
	desk, err := KeyLine(at("gnosh"), "", "desk", mustParse(t, keyLine))
	if err != nil {
		t.Fatal(err)
	}
	if added, err := AddLine(at("authorized_keys"), desk, "desk", mustParse(t, keyLine)); err != nil || !added {
		t.Fatalf("AddLine: %v %v", added, err)
	}
	write("ssh-wrapper", fmt.Sprintf("#!/bin/sh\nexec ssh -F %s \"$@\"\n", at("ssh_config")), 0o755)
	var nearOut, nearErr strings.Builder
	code = app.Main(context.Background(), app.Options{
		Args:   []string{"inbox", "send", "box", "hello", "over", "real", "ssh"},
		Stdin:  strings.NewReader(""),
		Stdout: &nearOut,
		Stderr: &nearErr,
		Environ: []string{
			"HOME=" + nearHome,
			"XDG_CONFIG_HOME=" + filepath.Join(nearHome, ".config"),
			"XDG_DATA_HOME=" + filepath.Join(nearHome, ".local", "share"),
			"XDG_CACHE_HOME=" + filepath.Join(nearHome, ".cache"),
			"PATH=" + os.Getenv("PATH"),
		},
		Cwd:      dir,
		Features: []app.Feature{New(Options{SSH: at("ssh-wrapper")})},
		Build:    cli.Build{Commit: "0123456789ab", Time: time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)},
		BuildID:  "test-build",
	})
	if code != 0 || !strings.Contains(nearOut.String(), "Sent to box's inbox (19 bytes), kept there as ") {
		t.Fatalf("gnosh inbox send: exit %d, %q, %q", code, nearOut.String(), nearErr.String())
	}
	all := messages()
	if last := all[len(all)-1]; last.From != "desk" || last.Text != "hello over real ssh" {
		t.Errorf("the far inbox's last message is %+v, want desk's", last)
	}
}
