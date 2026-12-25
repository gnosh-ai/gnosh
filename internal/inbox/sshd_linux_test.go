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
	"github.com/gnosh-ai/gnosh/internal/shellquote"
)

// needSSHD skips a test unless it is to go through a real sshd: with
// GNOSH_SSHD=1, where sshd, ssh and ssh-keygen are installed.
func needSSHD(t *testing.T) {
	t.Helper()
	if os.Getenv("GNOSH_SSHD") != "1" {
		t.Skip("set GNOSH_SSHD=1 to send messages through a real sshd")
	}
	if _, err := os.Stat("/usr/sbin/sshd"); err != nil {
		t.Skip("no sshd")
	}
	for _, tool := range []string{"ssh", "ssh-keygen"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
}

// sshKey makes an Ed25519 key named name in dir, with no passphrase, and
// returns its public half.
func sshKey(t *testing.T, dir, name string) PublicKey {
	t.Helper()
	path := filepath.Join(dir, name)
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", name, "-f", path).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	pub, _ := os.ReadFile(path + ".pub")
	return mustParse(t, string(pub))
}

// loopback6 reports whether this machine has the IPv6 loopback address ::1
// to listen on.
func loopback6() bool {
	l, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// startSSHD starts an sshd for a test, with its files in dir: it listens
// on 127.0.0.1, and on ::1 where the machine has it, with a host key made
// for it, and reads the authorized_keys files given. Its key is known on
// both. It returns its port, and the ssh config in
// dir that names it box: a login as this account that knows the sshd's
// host key alone, lends no agent, and, when identity is not "", logs in
// with that key and no other.
func startSSHD(t *testing.T, dir, identity string, authorized ...string) (port int, config string) {
	t.Helper()
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(dir, name) }
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(at(name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sshKey(t, dir, "host_key")
	hostPub, _ := os.ReadFile(at("host_key.pub"))
	// A port free on 127.0.0.1, and on ::1 where the machine has it: the
	// sshd listens on both, for a jump through an IPv6 address.
	six := loopback6()
	for try := 0; ; try++ {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port = l.Addr().(*net.TCPAddr).Port
		free := true
		if six {
			l6, err := net.Listen("tcp", fmt.Sprintf("[::1]:%d", port))
			if free = err == nil; free {
				l6.Close()
			}
		}
		l.Close()
		if free {
			break
		}
		if try == 20 {
			t.Fatal("no port is free on both 127.0.0.1 and ::1")
		}
	}
	listen := "ListenAddress 127.0.0.1\n"
	if six {
		listen += "ListenAddress [::1]\n"
	}
	// Forwarding is allowed by the server as a whole: what refuses it to
	// an inbox key is the line's restrict.
	write("sshd_config", fmt.Sprintf(`Port %d
%sHostKey %s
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
`, port, listen, at("host_key"), at("sshd.pid"), strings.Join(authorized, " ")))
	known := fmt.Sprintf("[127.0.0.1]:%d %s", port, hostPub)
	if six {
		known += fmt.Sprintf("\n[::1]:%d %s", port, hostPub)
	}
	write("known_hosts", known)
	login := ""
	if identity != "" {
		login = fmt.Sprintf("  IdentityFile %s\n  IdentitiesOnly yes\n", identity)
	}
	write("ssh_config", fmt.Sprintf(`Host box
  HostName 127.0.0.1
  Port %d
  User %s
  IdentityAgent none
%s  UserKnownHostsFile %s
  StrictHostKeyChecking yes
  LogLevel ERROR
`, port, me.Username, login, at("known_hosts")))

	server := exec.Command("/usr/sbin/sshd", "-D", "-e", "-f", at("sshd_config"))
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
	return port, at("ssh_config")
}

// The inbox through a real sshd: the line gnosh inbox allow makes lets a
// key leave a message and do nothing else, whatever its sender asks for (a
// command, a terminal, a forwarded port); gnosh inbox send, with the key
// gnosh inbox key made, reaches gnosh inbox take on the far side; and a key
// that was not let in leaves nothing. It runs only with GNOSH_SSHD=1, where
// sshd, ssh and ssh-keygen are installed; the sshd listens on 127.0.0.1
// only, with keys made for the test.
func TestInboxOverRealSSH(t *testing.T) {
	needSSHD(t)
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
	box2Key := sshKey(t, dir, "box2_key")
	sshKey(t, dir, "stranger_key")

	// The far side's home, and the gnosh its lines run: this test program,
	// as TestInboxHelperProcess.
	farHome := at("far-home")
	if err := os.MkdirAll(farHome, 0o700); err != nil {
		t.Fatal(err)
	}
	write("gnosh", fmt.Sprintf("#!/bin/sh\nexec env %s=1 %s=%s %s -test.run='^TestInboxHelperProcess$' -- \"$@\"\n", helperEnv, helperHome, farHome, self), 0o755)
	line, err := KeyLineFrom(at("gnosh"), "", "box2", "", box2Key)
	if err != nil {
		t.Fatal(err)
	}
	write("authorized_keys", line+"\n", 0o600)
	port, config := startSSHD(t, dir, "", at("authorized_keys"))

	far := Open(filepath.Join(farHome, ".local", "share", "gnosh"))
	// ssh runs ssh with the test's config and key, the words given, and
	// stdin; it returns the exit code and what was said.
	ssh := func(key, stdin string, args ...string) (int, string, string) {
		t.Helper()
		all := append([]string{"-F", config, "-i", at(key), "-o", "IdentitiesOnly=yes", "-o", "BatchMode=yes"}, args...)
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
	desk, err := KeyLineFrom(at("gnosh"), "", "desk", "", mustParse(t, keyLine))
	if err != nil {
		t.Fatal(err)
	}
	if added, err := AddLine(at("authorized_keys"), desk, "desk", mustParse(t, keyLine)); err != nil || !added {
		t.Fatalf("AddLine: %v %v", added, err)
	}
	write("ssh-wrapper", fmt.Sprintf("#!/bin/sh\nexec ssh -F %s \"$@\"\n", config), 0o755)
	code, nearOut, nearErr := runAt(nearHome, Options{SSH: at("ssh-wrapper")}, "inbox", "send", "box", "hello", "over", "real", "ssh")
	if code != 0 || !strings.Contains(nearOut, "Sent to box's inbox (19 bytes), kept there as ") {
		t.Fatalf("gnosh inbox send: exit %d, %q, %q", code, nearOut, nearErr)
	}
	all := messages()
	if last := all[len(all)-1]; last.From != "desk" || last.Text != "hello over real ssh" {
		t.Errorf("the far inbox's last message is %+v, want desk's", last)
	}
}

// runAt runs gnosh, with the inbox and the options given, in this test
// program, as the person whose home is home: it returns the exit code and
// what was printed on standard output and standard error.
func runAt(home string, o Options, args ...string) (int, string, string) {
	var out, errb strings.Builder
	code := app.Main(context.Background(), app.Options{
		Args:   args,
		Stdin:  strings.NewReader(""),
		Stdout: &out,
		Stderr: &errb,
		Environ: []string{
			"HOME=" + home,
			"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
			"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
			"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
			"PATH=" + os.Getenv("PATH"),
		},
		Cwd:      home,
		Features: []app.Feature{New(o)},
		Build:    cli.Build{Commit: "0123456789ab", Time: time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC), Release: "1.11.0"},
		BuildID:  "test-build",
	})
	return code, out.String(), errb.String()
}

// gnosh inbox pair through a real sshd and the system's ssh, logged in as
// a person logs in, with a key of their own: this machine (near) and the
// far side are paired; each then leaves the other a message with its own
// inbox key, through the line pair added on the other; pair again changes
// nothing; and a far gnosh older than the inbox is asked its version and
// nothing more. The person's key logs in to a home of the test's own: its
// line's command runs what was asked for with /bin/sh, with that home and
// the far side's gnosh on the PATH, so that nothing pair does there reaches
// the home of the account the test runs as, which is held as it was.
func TestPairOverRealSSH(t *testing.T) {
	needSSHD(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	ownKeys := filepath.Join(me.HomeDir, ".ssh", "authorized_keys")
	ownKeysBefore, ownKeysErr := os.ReadFile(ownKeys)
	ownInbox := filepath.Join(me.HomeDir, ".local", "share", "gnosh", "inbox")
	_, ownInboxErr := os.Stat(ownInbox)

	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	write := func(path, content string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	login := sshKey(t, dir, "login_key")
	farHome, nearHome := at("far-home"), at("near-home")
	// Each side's gnosh is this test program, as TestInboxHelperProcess, in
	// that side's home, as the release given; it writes down its words.
	gnoshAt := func(path, home, release string) {
		write(path, "#!/bin/sh\n"+
			"printf '%s\\n' \"$*\" >> "+shellquote.Word(path+".ran")+"\n"+
			"exec env "+helperEnv+"=1 "+helperHome+"="+shellquote.Word(home)+" "+helperRelease+"="+shellquote.Word(release)+" "+
			helperGnosh+"="+shellquote.Word(path)+" "+shellquote.Word(self)+" -test.run='^TestInboxHelperProcess$' -- \"$@\"\n", 0o755)
	}
	farGnosh, nearGnosh := at("far-bin/gnosh"), at("near-bin/gnosh")
	gnoshAt(farGnosh, farHome, "1.11.0")
	gnoshAt(nearGnosh, nearHome, "1.11.0")
	farKeys, nearKeys := filepath.Join(farHome, ".ssh", "authorized_keys"), filepath.Join(nearHome, ".ssh", "authorized_keys")
	loginLine := `command="HOME=` + farHome + ` PATH=` + filepath.Dir(farGnosh) + `:/usr/bin:/bin exec /bin/sh -c \"$SSH_ORIGINAL_COMMAND\"" ` + login.Type + " " + login.Data + " login"
	write(farKeys, loginLine+"\n", 0o600)
	if err := os.MkdirAll(nearHome, 0o700); err != nil {
		t.Fatal(err)
	}
	port, config := startSSHD(t, dir, at("login_key"), farKeys, nearKeys)
	wrapper := at("ssh-wrapper")
	write(wrapper, fmt.Sprintf("#!/bin/sh\nexec ssh -F %s \"$@\"\n", config), 0o755)
	inbox := func(home string) *Box { return Open(filepath.Join(home, ".local", "share", "gnosh")) }
	keyOf := func(home string) PublicKey {
		t.Helper()
		data, err := os.ReadFile(inbox(home).KeyPath() + ".pub")
		if err != nil {
			t.Fatal(err)
		}
		return mustParse(t, string(data))
	}
	files := func() string {
		t.Helper()
		far, _ := os.ReadFile(farKeys)
		near, _ := os.ReadFile(nearKeys)
		return string(far) + "--\n" + string(near)
	}

	pair := Options{SSH: wrapper, Gnosh: nearGnosh, Hostname: "near.example"}
	code, out, said := runAt(nearHome, pair, "inbox", "pair", "box")
	if code != 0 {
		t.Fatalf("pair: exit %d\n%s\n%s", code, out, said)
	}
	nearKey, farKey := keyOf(nearHome), keyOf(farHome)
	onFar, _ := KeyLineFrom(farGnosh, "", "near", "", nearKey)
	onNear, _ := KeyLineFrom(nearGnosh, "", "box", "", farKey)
	if got, want := files(), loginLine+"\n"+onFar+"\n--\n"+onNear+"\n"; got != want {
		t.Errorf("the authorized_keys files are\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(out, "box runs gnosh 1.11.0 ("+farGnosh+").") || strings.Count(out, ": added to ") != 2 {
		t.Errorf("pair said:\n%s", out)
	}
	if ran, _ := os.ReadFile(farGnosh + ".ran"); string(ran) != "--version\ninbox key\ninbox allow near - --write\n" {
		t.Errorf("the far gnosh was run with %q", ran)
	}

	// Each leaves the other a message with its own inbox key.
	code, out, said = runAt(nearHome, Options{SSH: wrapper}, "inbox", "send", "box", "hello from near")
	if all, _, _ := inbox(farHome).List(); code != 0 || len(all) != 1 || all[0].From != "near" || all[0].Text != "hello from near" {
		t.Errorf("near to far: exit %d, %q, %q; the far inbox holds %+v", code, out, said, all)
	}
	code, out, said = runAt(farHome, Options{SSH: wrapper}, "inbox", "send", "box", "hello from far")
	if all, _, _ := inbox(nearHome).List(); code != 0 || len(all) != 1 || all[0].From != "box" || all[0].Text != "hello from far" {
		t.Errorf("far to near: exit %d, %q, %q; the near inbox holds %+v", code, out, said, all)
	}

	// Again: nothing changes.
	before := files()
	code, out, said = runAt(nearHome, pair, "inbox", "pair", "box")
	if code != 0 || !strings.Contains(out, "Nothing was changed: near and box were paired already.") || files() != before {
		t.Errorf("pair again: exit %d\n%s\n%s", code, out, said)
	}

	// A far gnosh older than the inbox is asked its version, and nothing
	// more.
	os.Remove(farGnosh + ".ran")
	gnoshAt(farGnosh, farHome, "1.10.0")
	code, out, said = runAt(nearHome, pair, "inbox", "pair", "box")
	if code == 0 || !strings.Contains(said, "is 1.10.0, and the inbox came in 1.11.0") || files() != before {
		t.Errorf("pair with an old gnosh: exit %d\n%s\n%s", code, out, said)
	}
	if ran, _ := os.ReadFile(farGnosh + ".ran"); !slices.Equal(strings.Fields(string(ran)), []string{"--version"}) {
		t.Errorf("the old gnosh was run with %q, want --version alone", ran)
	}

	// gnosh inbox send offers the inbox key alone: the person's own key, which
	// their ssh config names for the host and which opens a login there, is
	// never tried, even when the inbox key is not let in.
	ordinary := func(k PublicKey, comment string) string {
		return `command="touch ` + at("login-used") + `; HOME=` + farHome + ` PATH=` + filepath.Dir(farGnosh) + `:/usr/bin:/bin exec /bin/sh -c \"$SSH_ORIGINAL_COMMAND\"" ` + k.Type + " " + k.Data + " " + comment
	}
	write(farKeys, ordinary(login, "login")+"\n", 0o600)
	os.Remove(farGnosh + ".ran")
	code, out, said = runAt(nearHome, Options{SSH: wrapper}, "inbox", "send", "box", "with the inbox key not let in")
	if code != 255 || !strings.Contains(said, "not delivered: ssh could not reach box") {
		t.Errorf("a send with the inbox key not let in: exit %d, %q, %q", code, out, said)
	}
	if _, err := os.Stat(at("login-used")); err == nil {
		t.Error("send logged in with the person's own key")
	}
	// A login that is no inbox line's runs nothing, and the message goes
	// nowhere: not to a shell there, nor to an old gnosh's model.
	write(farKeys, ordinary(login, "login")+"\n"+ordinary(nearKey, "an-ordinary-login")+"\n", 0o600)
	code, out, said = runAt(nearHome, Options{SSH: wrapper}, "inbox", "send", "box", "to an ordinary login")
	if code != notInbox || !strings.Contains(said, "not delivered: box let this machine in as an ordinary login") {
		t.Errorf("a send through an ordinary login: exit %d, %q, %q", code, out, said)
	}
	if ran, err := os.ReadFile(farGnosh + ".ran"); err == nil {
		t.Errorf("the far gnosh ran for a send that was no inbox line's: %q", ran)
	}
	if all, _, _ := inbox(farHome).List(); len(all) != 1 {
		t.Errorf("the far inbox holds %d messages, want the one from before", len(all))
	}

	// What the person's config says of host keys holds for send too: a host
	// whose key it revokes is refused, as their own ssh refuses it. And a
	// jump through another machine on a port of its own (ProxyJump
	// user@host:port) reaches the host.
	write(farKeys, ordinary(login, "login")+"\n"+onFar+"\n", 0o600)
	hostPub, err := os.ReadFile(at("host_key.pub"))
	if err != nil {
		t.Fatal(err)
	}
	write(at("revoked"), string(hostPub), 0o600)
	// (The jump's far end is named localhost, so that ssh sees two machines
	// and no loop; its key is known under that name too.)
	knownHosts, err := os.ReadFile(at("known_hosts"))
	if err != nil {
		t.Fatal(err)
	}
	write(at("known_hosts"), string(knownHosts)+fmt.Sprintf("\n[localhost]:%d %s", port, hostPub), 0o600)
	more := fmt.Sprintf(`Host revoked
  HostName 127.0.0.1
  Port %[1]d
  User %[2]s
  IdentityAgent none
  UserKnownHostsFile %[3]s
  RevokedHostKeys %[4]s
  StrictHostKeyChecking yes
Host viajump
  HostName localhost
  Port %[1]d
  User %[2]s
  IdentityAgent none
  UserKnownHostsFile %[3]s
  StrictHostKeyChecking yes
  ProxyJump %[2]s@127.0.0.1:%[1]d
Host 127.0.0.1
  Port %[1]d
  User %[2]s
  IdentityFile %[5]s
  IdentitiesOnly yes
  IdentityAgent none
  UserKnownHostsFile %[3]s
  StrictHostKeyChecking yes
`, port, me.Username, at("known_hosts"), at("revoked"), at("login_key"))
	// And, where the machine has ::1, a jump whose last hop is an IPv6
	// address with a port (ProxyJump user@[::1]:port).
	six := loopback6()
	if six {
		more += fmt.Sprintf(`Host viajump6
  HostName localhost
  Port %[1]d
  User %[2]s
  IdentityAgent none
  UserKnownHostsFile %[3]s
  StrictHostKeyChecking yes
  ProxyJump %[2]s@[::1]:%[1]d
Host ::1
  Port %[1]d
  User %[2]s
  IdentityFile %[4]s
  IdentitiesOnly yes
  IdentityAgent none
  UserKnownHostsFile %[3]s
  StrictHostKeyChecking yes
`, port, me.Username, at("known_hosts"), at("login_key"))
	}
	conf, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	write(config, string(conf)+more, 0o600)
	farMessages := func() []Message {
		all, _, _ := inbox(farHome).List()
		return all
	}
	kept := len(farMessages())
	code, out, said = runAt(nearHome, Options{SSH: wrapper}, "inbox", "send", "revoked", "to a host whose key is revoked")
	if code != 255 || !strings.Contains(said, "not delivered") || len(farMessages()) != kept {
		t.Errorf("a send to a host whose key the person's config revokes: exit %d, %q, %q", code, out, said)
	}
	code, out, said = runAt(nearHome, Options{SSH: wrapper}, "inbox", "send", "viajump", "through a jump on a port of its own")
	if all := farMessages(); code != 0 || len(all) != kept+1 || all[len(all)-1].Text != "through a jump on a port of its own" {
		t.Errorf("a send through a ProxyJump with a port: exit %d, %q, %q", code, out, said)
	}
	if six {
		code, out, said = runAt(nearHome, Options{SSH: wrapper}, "inbox", "send", "viajump6", "through a jump at an IPv6 address")
		if all := farMessages(); code != 0 || len(all) != kept+2 || all[len(all)-1].Text != "through a jump at an IPv6 address" {
			t.Errorf("a send through a ProxyJump at [::1] with a port: exit %d, %q, %q", code, out, said)
		}
	} else {
		t.Log("this machine has no ::1: the jump through an IPv6 address was not tried")
	}

	// The home of the account the test runs as is as it was.
	ownKeysAfter, err := os.ReadFile(ownKeys)
	if string(ownKeysAfter) != string(ownKeysBefore) || (err == nil) != (ownKeysErr == nil) {
		t.Errorf("%s changed", ownKeys)
	}
	if _, err := os.Stat(ownInbox); (err == nil) != (ownInboxErr == nil) {
		t.Errorf("%s was made or taken away", ownInbox)
	}
}
