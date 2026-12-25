package inbox

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/shellquote"
	"github.com/gnosh-ai/gnosh/internal/update"
)

// standInPairSSH is a stand-in for ssh, for gnosh inbox pair. Each call is
// written down in a folder of its own under calls, numbered: the words it
// was given, one to a line, and what came on its standard input. The
// command, ssh's last word, is then run as the login shell of a made-up
// machine would run it: the machine the word after "--" names, a folder
// under hosts with a home of its own, with its bin and the system's on the
// PATH and nothing else of this machine's environment. A machine that is
// not there, or one with a file down, is not reached (exit 255); on one
// with a file lose, the connection is lost once a command that lets a key
// in has run there. Nothing ever leaves this machine.
const standInPairSSH = `#!/bin/sh
dir=$(dirname "$0")
mkdir -p "$dir/calls"
n=$(ls "$dir/calls" | wc -l)
call="$dir/calls/$(printf '%03d' $((n + 1)))"
mkdir "$call"
for a in "$@"; do printf '%s\n' "$a"; done > "$call/args"
cat > "$call/stdin"
dest= after= last=
for a in "$@"; do
	if [ -n "$after" ] && [ -z "$dest" ]; then dest=$a; fi
	if [ "$a" = "--" ]; then after=yes; fi
	last=$a
done
host="$dir/hosts/$dest"
if [ -z "$dest" ] || [ ! -d "$host" ]; then
	echo "ssh: Could not resolve hostname $dest: Name or service not known" >&2
	exit 255
fi
if [ -f "$host/down" ]; then
	echo "ssh: connect to host $dest port 22: Connection refused" >&2
	exit 255
fi
cd "$host/home" || exit 255
env -i PATH="$host/bin:/usr/bin:/bin" HOME="$host/home" /bin/sh -c "$last" < "$call/stdin"
code=$?
case "$last" in *" allow "*)
	if [ -f "$host/lose" ]; then
		echo "Connection to $dest closed by remote host." >&2
		exit 255
	fi
esac
exit $code
`

// pairWorld is a world in which gnosh inbox pair reaches made-up machines
// through standInPairSSH. This machine's name is Desk.example.com, and the
// line it writes names /opt/bin/gnosh.
type pairWorld struct {
	*world
	dir string
}

func newPairWorld(t *testing.T) *pairWorld {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("no ssh-keygen here")
	}
	w := newWorld(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(standInPairSSH), 0o755); err != nil {
		t.Fatal(err)
	}
	w.o.SSH = filepath.Join(dir, "ssh")
	w.o.Gnosh = "/opt/bin/gnosh"
	w.o.Hostname = "Desk.example.com"
	return &pairWorld{world: w, dir: dir}
}

// farHost is a made-up machine of a pairWorld: its folder, its home, and
// where its gnosh is.
type farHost struct {
	t                testing.TB
	dir, home, gnosh string
}

// newHost makes the machine dest, with nothing in its home.
func (p *pairWorld) newHost(dest string) *farHost {
	p.t.Helper()
	h := &farHost{t: p.t, dir: filepath.Join(p.dir, "hosts", dest)}
	h.home = filepath.Join(h.dir, "home")
	if err := os.MkdirAll(h.home, 0o755); err != nil {
		p.t.Fatal(err)
	}
	return h
}

// host makes the machine dest, whose gnosh is this test program run as
// that machine's, as the release given (TestInboxHelperProcess): in its
// bin, on the PATH a login gets, or with local in ~/.local/bin, where only
// findGnosh's second look finds it. It writes down the words of each run.
func (p *pairWorld) host(dest, release string, local bool) *farHost {
	p.t.Helper()
	h := p.newHost(dest)
	self, err := os.Executable()
	if err != nil {
		p.t.Fatal(err)
	}
	bin := filepath.Join(h.dir, "bin")
	if local {
		bin = filepath.Join(h.home, ".local", "bin")
	}
	h.gnosh = filepath.Join(bin, "gnosh")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> " + shellquote.Word(filepath.Join(h.dir, "ran")) + "\n" +
		"exec env " + helperEnv + "=1 " + helperHome + "=\"$HOME\" " + helperRelease + "=" + shellquote.Word(release) + " " +
		helperGnosh + "=" + shellquote.Word(h.gnosh) + " " + shellquote.Word(self) + " -test.run='^TestInboxHelperProcess$' -- \"$@\"\n"
	h.write(h.gnosh, script, 0o755)
	return h
}

// scriptHost makes the machine dest whose gnosh is a script, which writes
// down the words of each run: asked its version it prints version, asked
// for its inbox key it prints key, and anything else it answers as a gnosh
// older than the inbox does, with its model's words.
func (p *pairWorld) scriptHost(dest, version, key string) *farHost {
	p.t.Helper()
	h := p.newHost(dest)
	h.write(filepath.Join(h.dir, "version"), version, 0o644)
	h.write(filepath.Join(h.dir, "key"), key, 0o644)
	h.gnosh = filepath.Join(h.dir, "bin", "gnosh")
	h.write(h.gnosh, "#!/bin/sh\n"+
		"printf '%s\\n' \"$*\" >> "+shellquote.Word(filepath.Join(h.dir, "ran"))+"\n"+
		"case \"$*\" in\n"+
		"--version) cat "+shellquote.Word(filepath.Join(h.dir, "version"))+" ;;\n"+
		"\"inbox key\") cat "+shellquote.Word(filepath.Join(h.dir, "key"))+" ;;\n"+
		"*) echo \"Sure! Here is what I would do with: $*\" ;;\n"+
		"esac\n", 0o755)
	return h
}

func (h *farHost) write(path, content string, mode os.FileMode) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		h.t.Fatal(err)
	}
}

// box is the machine's inbox, keysFile its authorized_keys.
func (h *farHost) box() *Box        { return Open(filepath.Join(h.home, ".local", "share", "gnosh")) }
func (h *farHost) keysFile() string { return filepath.Join(h.home, ".ssh", "authorized_keys") }

// key is the inbox key its gnosh made.
func (h *farHost) key() PublicKey {
	h.t.Helper()
	data, err := os.ReadFile(h.box().KeyPath() + ".pub")
	if err != nil {
		h.t.Fatalf("the made-up machine has no inbox key: %v", err)
	}
	k, err := ParsePublicKey(string(data))
	if err != nil {
		h.t.Fatal(err)
	}
	return k
}

// ran is the words its gnosh was run with, a run to an item.
func (h *farHost) ran() []string {
	data, _ := os.ReadFile(filepath.Join(h.dir, "ran"))
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// ownKey is this machine's inbox key.
func (p *pairWorld) ownKey() PublicKey {
	p.t.Helper()
	data, err := os.ReadFile(p.box().KeyPath() + ".pub")
	if err != nil {
		p.t.Fatalf("this machine has no inbox key: %v", err)
	}
	return mustParse(p.t, string(data))
}

// ownKeysFile is this machine's authorized_keys.
func (p *pairWorld) ownKeysFile() string { return filepath.Join(p.Home, ".ssh", "authorized_keys") }

// sshCall is one run of the stand-in ssh: its words, and what came on its
// standard input.
type sshCall struct {
	args  []string
	stdin string
}

// calls are the runs of the stand-in ssh, in order.
func (p *pairWorld) calls() []sshCall {
	entries, _ := os.ReadDir(filepath.Join(p.dir, "calls"))
	var out []sshCall
	for _, e := range entries {
		args, _ := os.ReadFile(filepath.Join(p.dir, "calls", e.Name(), "args"))
		stdin, _ := os.ReadFile(filepath.Join(p.dir, "calls", e.Name(), "stdin"))
		out = append(out, sshCall{args: strings.Split(strings.TrimSuffix(string(args), "\n"), "\n"), stdin: string(stdin)})
	}
	return out
}

// call is a run of ssh as pair makes one: pairSSH, then "--", the host
// and the command, and stdin on its standard input.
func call(host, command, stdin string) sshCall {
	return sshCall{args: append(append(slices.Clone(pairSSH), "--", host), command), stdin: stdin}
}

// checkCalls holds the runs of the stand-in ssh to want, and holds that no
// word of any run holds any of keys.
func (p *pairWorld) checkCalls(want []sshCall, keys ...PublicKey) {
	p.t.Helper()
	got := p.calls()
	if len(got) != len(want) {
		p.t.Errorf("ssh ran %d times, want %d:\n%v", len(got), len(want), got)
	}
	for i := range min(len(got), len(want)) {
		if !slices.Equal(got[i].args, want[i].args) {
			p.t.Errorf("run %d of ssh was given\n%q\nwant\n%q", i+1, got[i].args, want[i].args)
		}
		if got[i].stdin != want[i].stdin {
			p.t.Errorf("run %d of ssh had %q on its standard input, want %q", i+1, got[i].stdin, want[i].stdin)
		}
	}
	for i, c := range got {
		for _, a := range c.args {
			for _, k := range keys {
				if strings.Contains(a, k.Data) {
					p.t.Errorf("run %d of ssh holds the key %s in a word: %q", i+1, k.Fingerprint(), a)
				}
			}
		}
	}
}

// changedNothing holds that no machine lets anything in, and that this one
// made no inbox key.
func (p *pairWorld) changedNothing(hosts ...*farHost) {
	p.t.Helper()
	if p.box().HasKey() {
		p.t.Error("this machine made an inbox key")
	}
	homes := []string{p.Home}
	for _, h := range hosts {
		homes = append(homes, h.home)
	}
	for _, home := range homes {
		if _, err := os.Stat(filepath.Join(home, ".ssh")); err == nil {
			p.t.Errorf("%s was made", filepath.Join(home, ".ssh"))
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("%v", err)
	}
	return string(data)
}

// inboxLine is k as gnosh inbox key prints it.
func inboxLine(k PublicKey) string { return k.Type + " " + k.Data + " " + keyComment }

const version1110 = "2026-12-18T00:00:00Z 0123456789ab (gnosh 1.11.0)"

func TestPairThisMachineAndAHost(t *testing.T) {
	p := newPairWorld(t)
	box2 := p.host("box2", "1.11.0", false)
	r := p.gnosh("", "inbox", "pair", "box2")
	if r.code != 0 {
		t.Fatalf("pair: %d\n%s\n%s", r.code, r.out, r.err)
	}
	desk, far := p.ownKey(), box2.key()
	there, _ := KeyLineFrom(box2.gnosh, "", "desk", "", desk)
	here, _ := KeyLineFrom("/opt/bin/gnosh", "", "box2", "", far)
	if got := read(t, box2.keysFile()); got != there+"\n" {
		t.Errorf("box2's authorized_keys holds\n%s\nwant\n%s", got, there)
	}
	if got := read(t, p.ownKeysFile()); got != here+"\n" {
		t.Errorf("this machine's authorized_keys holds\n%s\nwant\n%s", got, here)
	}
	for _, says := range []string{
		"box2 runs gnosh 1.11.0 (" + box2.gnosh + ").\n",
		"On box2: added to " + box2.keysFile() + " the line that lets desk's inbox key " + desk.Fingerprint() + " leave messages there as desk, and do nothing else.\n",
		"On this machine (desk): added to " + p.ownKeysFile() + " the line that lets box2's inbox key " + far.Fingerprint() + " leave messages here as box2, and do nothing else.\n",
		"desk and box2 may now leave messages in each other's inbox: gnosh inbox send box2 \"...\" sends one from here.\n",
	} {
		if !strings.Contains(r.out, says) {
			t.Errorf("pair does not say %q:\n%s", says, r.out)
		}
	}
	// Its version first, then its key, then the line, with this machine's
	// key on standard input and in no word.
	p.checkCalls([]sshCall{
		call("box2", remoteVersion, ""),
		call("box2", remoteInbox("key"), ""),
		call("box2", remoteInbox("allow", "desk", "-", "--write"), inboxLine(desk)+"\n"),
	}, desk, far)
	if ran := box2.ran(); !slices.Equal(ran, []string{"--version", "inbox key", "inbox allow desk - --write"}) {
		t.Errorf("box2's gnosh was run with %q", ran)
	}

	// Again: every line is there, and nothing changes.
	before := read(t, box2.keysFile()) + read(t, p.ownKeysFile())
	r = p.gnosh("", "inbox", "pair", "box2")
	if r.code != 0 || strings.Count(r.out, " already; nothing was changed.\n") != 2 || !strings.Contains(r.out, "Nothing was changed: desk and box2 were paired already.\n") {
		t.Errorf("pair again: %d\n%s\n%s", r.code, r.out, r.err)
	}
	if after := read(t, box2.keysFile()) + read(t, p.ownKeysFile()); after != before {
		t.Errorf("pair again changed the files:\n%s", after)
	}
}

func TestPairTwoOtherMachines(t *testing.T) {
	p := newPairWorld(t)
	studio := p.host("studio", "1.11.0", true)
	ai2 := p.host("ai2", "1.12.3", false)
	r := p.gnosh("", "inbox", "pair", "studio", "ai2")
	if r.code != 0 {
		t.Fatalf("pair: %d\n%s\n%s", r.code, r.out, r.err)
	}
	sk, ak := studio.key(), ai2.key()
	onStudio, _ := KeyLineFrom(studio.gnosh, "", "ai2", "", ak)
	onAI2, _ := KeyLineFrom(ai2.gnosh, "", "studio", "", sk)
	if got := read(t, studio.keysFile()); got != onStudio+"\n" {
		t.Errorf("studio's authorized_keys holds\n%s\nwant\n%s", got, onStudio)
	}
	if got := read(t, ai2.keysFile()); got != onAI2+"\n" {
		t.Errorf("ai2's authorized_keys holds\n%s\nwant\n%s", got, onAI2)
	}
	// This machine is left out: it made no inbox key and lets nothing in.
	p.changedNothing()
	for _, says := range []string{
		"studio runs gnosh 1.11.0 (" + studio.gnosh + ").\n",
		"ai2 runs gnosh 1.12.3 (" + ai2.gnosh + ").\n",
		"On ai2: added to " + ai2.keysFile() + " the line that lets studio's inbox key " + sk.Fingerprint() + " leave messages there as studio, and do nothing else.\n",
		"On studio: added to " + studio.keysFile() + " the line that lets ai2's inbox key " + ak.Fingerprint() + " leave messages there as ai2, and do nothing else.\n",
		"studio and ai2 may now leave messages in each other's inbox, with gnosh inbox send on either. This machine was let in on neither.\n",
	} {
		if !strings.Contains(r.out, says) {
			t.Errorf("pair does not say %q:\n%s", says, r.out)
		}
	}
	p.checkCalls([]sshCall{
		call("studio", remoteVersion, ""),
		call("ai2", remoteVersion, ""),
		call("studio", remoteInbox("key"), ""),
		call("ai2", remoteInbox("key"), ""),
		call("ai2", remoteInbox("allow", "studio", "-", "--write"), inboxLine(sk)+"\n"),
		call("studio", remoteInbox("allow", "ai2", "-", "--write"), inboxLine(ak)+"\n"),
	}, sk, ak)

	before := read(t, studio.keysFile()) + read(t, ai2.keysFile())
	r = p.gnosh("", "inbox", "pair", "studio", "ai2")
	if r.code != 0 || strings.Count(r.out, " already; nothing was changed.\n") != 2 || !strings.Contains(r.out, "Nothing was changed: studio and ai2 were paired already.\n") {
		t.Errorf("pair again: %d\n%s\n%s", r.code, r.out, r.err)
	}
	if after := read(t, studio.keysFile()) + read(t, ai2.keysFile()); after != before {
		t.Errorf("pair again changed the files:\n%s", after)
	}
}

func TestPairNamesTheMachines(t *testing.T) {
	senders := func(t *testing.T, path string) []string {
		t.Helper()
		list, err := Senders(path)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, s := range list {
			names = append(names, s.Name)
		}
		return names
	}

	// Each is named after its host.
	p := newPairWorld(t)
	studio := p.host("studio.lan", "1.11.0", false)
	ai2 := p.host("jae@ai2.example.com", "1.11.0", false)
	if r := p.gnosh("", "inbox", "pair", "studio.lan", "jae@ai2.example.com"); r.code != 0 {
		t.Fatalf("pair: %d\n%s\n%s", r.code, r.out, r.err)
	}
	if got := senders(t, studio.keysFile()); !slices.Equal(got, []string{"ai2"}) {
		t.Errorf("studio.lan lets in %q, want ai2", got)
	}
	if got := senders(t, ai2.keysFile()); !slices.Equal(got, []string{"studio"}) {
		t.Errorf("jae@ai2.example.com lets in %q, want studio", got)
	}

	// --as names the first machine, and --name the second.
	p = newPairWorld(t)
	box2 := p.host("box2", "1.11.0", false)
	r := p.gnosh("", "inbox", "pair", "box2", "--as", "laptop", "--name", "build-box")
	if r.code != 0 {
		t.Fatalf("pair --as --name: %d\n%s\n%s", r.code, r.out, r.err)
	}
	if got := senders(t, box2.keysFile()); !slices.Equal(got, []string{"laptop"}) {
		t.Errorf("box2 lets in %q, want laptop", got)
	}
	if got := senders(t, p.ownKeysFile()); !slices.Equal(got, []string{"build-box"}) {
		t.Errorf("this machine lets in %q, want build-box", got)
	}
	if !strings.Contains(r.out, "On build-box (box2): added") {
		t.Errorf("pair does not name box2 as build-box:\n%s", r.out)
	}
}

// A host set up again with a new inbox key is paired again only with
// --replace, whose new line takes the place of the old one.
func TestPairAgainWithANewKey(t *testing.T) {
	p := newPairWorld(t)
	box2 := p.host("box2", "1.11.0", false)
	if r := p.gnosh("", "inbox", "pair", "box2"); r.code != 0 {
		t.Fatalf("pair: %d\n%s\n%s", r.code, r.out, r.err)
	}
	old := box2.key()
	for _, f := range []string{box2.box().KeyPath(), box2.box().KeyPath() + ".pub"} {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	r := p.gnosh("", "inbox", "pair", "box2")
	if r.code == 0 || !strings.Contains(r.err, "already lets another key ("+old.Fingerprint()+") in as box2") || !strings.Contains(r.err, "Nothing was let in on any machine") {
		t.Errorf("pair with box2's new key: %d\n%s\n%s", r.code, r.out, r.err)
	}
	r = p.gnosh("", "inbox", "pair", "box2", "--replace")
	if r.code != 0 {
		t.Fatalf("pair --replace: %d\n%s\n%s", r.code, r.out, r.err)
	}
	fresh := box2.key()
	want, _ := KeyLineFrom("/opt/bin/gnosh", "", "box2", "", fresh)
	if got := read(t, p.ownKeysFile()); got != want+"\n" {
		t.Errorf("this machine's authorized_keys holds\n%s\nwant only\n%s", got, want)
	}
	if !strings.Contains(r.out, "lets desk's inbox key") || !strings.Contains(r.out, "already") {
		t.Errorf("box2's line for desk should have been there already:\n%s", r.out)
	}
	if !strings.Contains(r.out, "It took the place of 1 line that let box2 or this key in before.") {
		t.Errorf("pair --replace does not say the line it took the place of here:\n%s", r.out)
	}
	if ran := box2.ran(); ran[len(ran)-1] != "inbox allow desk - --write --replace" {
		t.Errorf("box2's gnosh was last run with %q", ran[len(ran)-1])
	}
}

// Nothing but gnosh --version goes to a machine before its gnosh is known
// to have the inbox, and a gnosh without it is sent nothing more: there,
// gnosh inbox would be a prompt for its model.
func TestPairGoesNoFurtherThanTheVersion(t *testing.T) {
	key := testKey(t, 9)
	for _, c := range []struct{ name, version, says string }{
		{"a release older than the inbox", "2026-12-10T00:00:00Z 4b507b8a1b2c (gnosh 1.10.0)", "is 1.10.0, and the inbox came in 1.11.0: update gnosh there first (gnosh update, on box2)"},
		{"a build that is no release", "2026-12-18T11:40:51Z 2629182d55d9 (gnosh)", "is no release (2026-12-18T11:40:51Z 2629182d55d9 (gnosh)), so whether it has the inbox cannot be told"},
		{"a build with changes", "2026-12-18T11:40:51Z 2629182d55d9+changes (gnosh)", "is no release"},
		{"a version that is none", "2026-12-18T00:00:00Z 0123456789ab (gnosh 1.11)", "a release that is none"},
		{"another program", "gnosh v8", "did not answer as gnosh says its version: it printed"},
		{"a login that says more", "Welcome to box2!\n" + version1110, "did not answer as gnosh says its version"},
		{"an escape after it", version1110 + "\x1b]0;owned\a", `\x1b]0;owned\x07`},
		{"nothing", "", "did not answer as gnosh says its version"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPairWorld(t)
			box2 := p.scriptHost("box2", c.version+"\n", key+"\n")
			r := p.gnosh("", "inbox", "pair", "box2")
			if r.code == 0 || !strings.Contains(r.err, c.says) || !strings.Contains(r.err, "Nothing was changed on any machine: none was asked more than gnosh --version") {
				t.Errorf("pair: %d\n%s\n%s", r.code, r.out, r.err)
			}
			if strings.ContainsAny(r.err+r.out, "\x1b\a") {
				t.Errorf("what the machine printed reached the terminal as it is: %q", r.err)
			}
			if ran := box2.ran(); !slices.Equal(ran, []string{"--version"}) {
				t.Errorf("box2's gnosh was run with %q, want --version alone", ran)
			}
			if n := len(p.calls()); n != 1 {
				t.Errorf("ssh ran %d times, want once", n)
			}
			p.changedNothing(box2)
		})
	}

	// With two hosts, every one is asked before anything else goes to any.
	p := newPairWorld(t)
	studio := p.host("studio", "1.11.0", false)
	old := p.scriptHost("old", "2026-12-10T00:00:00Z 4b507b8a1b2c (gnosh 1.10.0)\n", key+"\n")
	r := p.gnosh("", "inbox", "pair", "studio", "old")
	if r.code == 0 || !strings.Contains(r.err, "the gnosh on old ("+old.gnosh+") is 1.10.0") {
		t.Errorf("pair with an old gnosh second: %d\n%s\n%s", r.code, r.out, r.err)
	}
	for _, h := range []*farHost{studio, old} {
		if ran := h.ran(); !slices.Equal(ran, []string{"--version"}) {
			t.Errorf("%s's gnosh was run with %q, want --version alone", h.dir, ran)
		}
	}
	if studio.box().HasKey() {
		t.Error("studio was asked for its key before old's version was known")
	}
	p.changedNothing(studio, old)
}

func TestPairSaysWhenAHostCannotBeAsked(t *testing.T) {
	p := newPairWorld(t)
	down := p.host("down", "1.11.0", false)
	down.write(filepath.Join(down.dir, "down"), "", 0o644)
	p.newHost("bare")
	for _, c := range []struct{ host, says string }{
		{"nowhere", "ssh could not reach nowhere, or did not know its host key, or was not let in with your keys, when nowhere was asked which gnosh it runs (gnosh inbox pair logs in as ssh nowhere does, by key alone, asks for no password, and takes no host key it has not seen: ssh there by hand first to take one); it said: ssh: Could not resolve hostname nowhere"},
		{"down", "Connection refused"},
		{"bare", "no gnosh was found on bare: none on the PATH a login without a terminal gets there, and none at ~/.local/bin/gnosh"},
	} {
		r := p.gnosh("", "inbox", "pair", c.host)
		if r.code == 0 || !strings.Contains(r.err, c.says) || !strings.Contains(r.err, "Nothing was changed on any machine") {
			t.Errorf("pair %s: %d\n%s\n%s", c.host, r.code, r.out, r.err)
		}
	}
	p.changedNothing(down)
}

// Every key is held to be one inbox key, as gnosh inbox key prints it,
// before it goes anywhere.
func TestPairChecksEveryKey(t *testing.T) {
	good := testKey(t, 9)
	fields := strings.Fields(good)
	var rsa []byte
	for _, part := range [][]byte{[]byte("ssh-rsa"), {1, 0, 1}, make([]byte, 64)} {
		rsa = binary.BigEndian.AppendUint32(rsa, uint32(len(part)))
		rsa = append(rsa, part...)
	}
	for _, c := range []struct{ name, key, says string }{
		{"two keys", good + "\n" + testKey(t, 10), "2 lines were printed, and an inbox key is one"},
		{"a blank line before it", "\n" + good, "2 lines were printed"},
		{"options in front", `command="sh" ` + good, "begins with options"},
		{"restrict in front", "restrict " + good, "is not a type of key the inbox takes"},
		{"a key of another type", "ssh-rsa " + base64.StdEncoding.EncodeToString(rsa) + " gnosh-inbox", "it is a key of the type ssh-rsa, and an inbox key is an Ed25519 key"},
		{"the person's own key", fields[0] + " " + fields[1] + " jae@laptop", "it is not written as gnosh inbox key writes an inbox key"},
		{"no comment", fields[0] + " " + fields[1], "it is not written as gnosh inbox key writes an inbox key"},
		{"two blanks", fields[0] + "  " + fields[1] + " gnosh-inbox", "it is not written as"},
		{"an escape after it", good + " \x1b[2J", "no control characters"},
		{"what a model answered", "inbox key", "inbox is not a type of key the inbox takes"},
		{"nothing", "", "nothing was printed"},
		{"too much", strings.Repeat("x", maxThere+1), "printed more than 65536 bytes"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPairWorld(t)
			box2 := p.scriptHost("box2", version1110+"\n", c.key+"\n")
			r := p.gnosh("", "inbox", "pair", "box2")
			if r.code == 0 || !strings.Contains(r.err, c.says) || !strings.Contains(r.err, "Nothing was let in on any machine") {
				t.Errorf("pair: %d\n%s\n%s", r.code, r.out, r.err)
			}
			if strings.ContainsAny(r.err+r.out, "\x1b") {
				t.Errorf("what the machine printed reached the terminal as it is: %q", r.err)
			}
			if ran := box2.ran(); !slices.Equal(ran, []string{"--version", "inbox key"}) {
				t.Errorf("box2's gnosh was run with %q, want --version and inbox key alone", ran)
			}
			if _, err := os.Stat(p.ownKeysFile()); err == nil {
				t.Error("this machine let a key in")
			}
		})
	}

	// One machine reached twice, or by another name, has one key for both.
	p := newPairWorld(t)
	own, _, err := p.box().Key(context.Background(), "ssh-keygen")
	if err != nil {
		t.Fatal(err)
	}
	self := p.scriptHost("self", version1110+"\n", own+"\n")
	r := p.gnosh("", "inbox", "pair", "self")
	if r.code == 0 || !strings.Contains(r.err, "have the same inbox key") || !strings.Contains(r.err, "Nothing was let in on any machine") {
		t.Errorf("pair with this machine itself: %d\n%s\n%s", r.code, r.out, r.err)
	}
	other := p.scriptHost("also-self", version1110+"\n", own+"\n")
	r = p.gnosh("", "inbox", "pair", "self", "also-self")
	if r.code == 0 || !strings.Contains(r.err, "self and also-self have the same inbox key") {
		t.Errorf("pair of one machine by two names: %d\n%s\n%s", r.code, r.out, r.err)
	}
	for _, h := range []*farHost{self, other} {
		for _, ran := range h.ran() {
			if strings.HasPrefix(ran, "inbox allow") {
				t.Errorf("%s was asked to let a key in", h.dir)
			}
		}
	}
	if _, err := os.Stat(p.ownKeysFile()); err == nil {
		t.Error("this machine let a key in")
	}
}

// pair stops at the first step that fails, and says what was and was not
// done, and how to finish.
func TestPairStopsAtTheFirstFailure(t *testing.T) {
	ctx := context.Background()

	t.Run("the host refuses the line", func(t *testing.T) {
		p := newPairWorld(t)
		box2 := p.host("box2", "1.11.0", false)
		line, _, err := p.box().Key(ctx, "ssh-keygen")
		if err != nil {
			t.Fatal(err)
		}
		old, _ := KeyLineFrom("/usr/local/bin/gnosh", "", "desk", "", mustParse(t, line))
		box2.write(box2.keysFile(), old+"\n", 0o600)
		r := p.gnosh("", "inbox", "pair", "box2")
		if r.code == 0 || !strings.Contains(r.err, "already lets this key in as desk, with another line") || !strings.Contains(r.err, "Nothing was let in on any machine") {
			t.Errorf("pair: %d\n%s\n%s", r.code, r.out, r.err)
		}
		if got := read(t, box2.keysFile()); got != old+"\n" {
			t.Errorf("box2's authorized_keys changed: %s", got)
		}
		if _, err := os.Stat(p.ownKeysFile()); err == nil {
			t.Error("this machine let box2's key in")
		}
	})

	t.Run("this machine would refuse the line", func(t *testing.T) {
		p := newPairWorld(t)
		box2 := p.host("box2", "1.11.0", false)
		line, _, err := box2.box().Key(ctx, "ssh-keygen")
		if err != nil {
			t.Fatal(err)
		}
		k := mustParse(t, line)
		login := "no-pty " + k.Type + " " + k.Data + " laptop\n"
		box2.write(p.ownKeysFile(), login, 0o600)
		r := p.gnosh("", "inbox", "pair", "box2")
		if r.code == 0 || !strings.Contains(r.err, "this machine would not let box2's inbox key in: line 1 of") || !strings.Contains(r.err, "Nothing was let in on any machine") {
			t.Errorf("pair: %d\n%s\n%s", r.code, r.out, r.err)
		}
		if ran := box2.ran(); !slices.Equal(ran, []string{"--version", "inbox key"}) {
			t.Errorf("box2's gnosh was run with %q, want nothing let in there", ran)
		}
		if _, err := os.Stat(box2.keysFile()); err == nil {
			t.Error("box2 let a key in")
		}
		if got := read(t, p.ownKeysFile()); got != login {
			t.Errorf("this machine's authorized_keys changed: %s", got)
		}
	})

	t.Run("this machine fails last", func(t *testing.T) {
		p := newPairWorld(t)
		box2 := p.host("box2", "1.11.0", false)
		elsewhere := filepath.Join(t.TempDir(), "elsewhere")
		box2.write(elsewhere, "", 0o600)
		if err := os.MkdirAll(filepath.Dir(p.ownKeysFile()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, p.ownKeysFile()); err != nil {
			t.Fatal(err)
		}
		r := p.gnosh("", "inbox", "pair", "box2")
		if r.code == 0 || !strings.Contains(r.out, "On box2: added to") ||
			!strings.Contains(r.err, "box2 lets desk's inbox key in, but on this machine (desk) it does not let box2's in: ") ||
			!strings.Contains(r.err, "a link is not written through") ||
			!strings.Contains(r.err, "Once that is mended, gnosh inbox pair box2 again finishes it, and leaves what is done as it is") {
			t.Errorf("pair: %d\n%s\n%s", r.code, r.out, r.err)
		}
		if got := read(t, elsewhere); got != "" {
			t.Errorf("the line was written through the link: %s", got)
		}
		// Mended, the same pair finishes it.
		if err := os.Remove(p.ownKeysFile()); err != nil {
			t.Fatal(err)
		}
		r = p.gnosh("", "inbox", "pair", "box2")
		if r.code != 0 || !strings.Contains(r.out, "On box2: "+box2.keysFile()+" lets desk's inbox key") || !strings.Contains(r.out, "On this machine (desk): added to") {
			t.Errorf("pair again: %d\n%s\n%s", r.code, r.out, r.err)
		}
	})

	t.Run("the second host fails last", func(t *testing.T) {
		p := newPairWorld(t)
		studio := p.host("studio", "1.11.0", false)
		ai2 := p.host("ai2", "1.11.0", false)
		elsewhere := filepath.Join(t.TempDir(), "elsewhere")
		studio.write(elsewhere, "", 0o600)
		if err := os.MkdirAll(filepath.Dir(studio.keysFile()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, studio.keysFile()); err != nil {
			t.Fatal(err)
		}
		r := p.gnosh("", "inbox", "pair", "studio", "ai2")
		if r.code == 0 || !strings.Contains(r.out, "On ai2: added to") ||
			!strings.Contains(r.err, "ai2 lets studio's inbox key in, but on studio it does not let ai2's in: studio, asked to let ai2's inbox key in, ended with exit 1; it said: gnosh inbox allow: ") ||
			!strings.Contains(r.err, "gnosh inbox pair studio ai2 again finishes it") {
			t.Errorf("pair: %d\n%s\n%s", r.code, r.out, r.err)
		}
		if senders, _ := Senders(ai2.keysFile()); len(senders) != 1 || senders[0].Name != "studio" {
			t.Errorf("ai2 lets in %+v, want studio", senders)
		}
		if got := read(t, elsewhere); got != "" {
			t.Errorf("the line was written through the link: %s", got)
		}
	})

	t.Run("ssh is lost once the host has the line", func(t *testing.T) {
		p := newPairWorld(t)
		box2 := p.host("box2", "1.11.0", false)
		box2.write(filepath.Join(box2.dir, "lose"), "", 0o644)
		r := p.gnosh("", "inbox", "pair", "box2")
		if r.code == 0 || !strings.Contains(r.err, "Whether box2 let desk's inbox key in is not known") || !strings.Contains(r.err, "gnosh inbox pair box2 again finishes the work either way") {
			t.Errorf("pair: %d\n%s\n%s", r.code, r.out, r.err)
		}
		if _, err := os.Stat(p.ownKeysFile()); err == nil {
			t.Error("this machine let box2's key in after the first half was lost")
		}
		os.Remove(filepath.Join(box2.dir, "lose"))
		r = p.gnosh("", "inbox", "pair", "box2")
		if r.code != 0 || !strings.Contains(r.out, "lets desk's inbox key "+p.ownKey().Fingerprint()+" in as desk already") || !strings.Contains(r.out, "On this machine (desk): added to") {
			t.Errorf("pair again: %d\n%s\n%s", r.code, r.out, r.err)
		}
	})
}

// What is no pairing is refused before ssh runs at all.
func TestPairRefusesWhatIsNoPairing(t *testing.T) {
	for _, c := range []struct {
		name, hostname string
		args           []string
		says           string
	}{
		{"no host", "", []string{"inbox", "pair"}, "give the host to pair this machine with, or two hosts to pair with each other; nothing was done"},
		{"three hosts", "", []string{"inbox", "pair", "studio", "ai2", "box2"}, "give the host to pair"},
		{"a host that is an option", "", []string{"inbox", "pair", "--", "-oProxyCommand=sh"}, "is no host"},
		{"an option before the host", "", []string{"inbox", "pair", "-oProxyCommand=sh", "box2"}, ""},
		{"a host given twice", "", []string{"inbox", "pair", "box2", "box2"}, "box2 is given twice, and a machine is not paired with itself"},
		{"one name for both", "", []string{"inbox", "pair", "studio", "ai2", "--as", "x", "--name", "x"}, "both machines would be named x"},
		{"this machine named as the host", "box2.local", []string{"inbox", "pair", "box2"}, "both machines would be named box2: give one of them another name, with --as or --name"},
		{"a name that is none", "", []string{"inbox", "pair", "box2", "--as", "AI2"}, `--as: "AI2" is no name`},
		{"another name that is none", "", []string{"inbox", "pair", "box2", "--name", "a/b"}, `--name: "a/b" is no name`},
		{"a host that makes no name", "", []string{"inbox", "pair", "[::]"}, "no name can be made of the host [::]: give it one with --name"},
		{"this machine's name makes none", "---", []string{"inbox", "pair", "box2"}, `no name for this machine can be made of its own name ("---"): give it one with --as`},
		{"--as with send", "", []string{"inbox", "send", "box2", "hi", "--as", "x"}, "--as and --name belong to pair alone"},
		{"--name with allow", "", []string{"inbox", "allow", "box2", testKey(t, 1), "--name", "x"}, "--as and --name belong to pair alone"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPairWorld(t)
			if c.hostname != "" {
				p.o.Hostname = c.hostname
			}
			box2 := p.host("box2", "1.11.0", false)
			r := p.gnosh("", c.args...)
			if r.code == 0 || !strings.Contains(r.err, c.says) {
				t.Errorf("%q: %d\n%s\n%s", c.args, r.code, r.out, r.err)
			}
			if calls := p.calls(); len(calls) != 0 {
				t.Errorf("ssh ran: %v", calls)
			}
			p.changedNothing(box2)
		})
	}
}

func TestNameOf(t *testing.T) {
	for host, want := range map[string]string{
		"studio":                       "studio",
		"ai2":                          "ai2",
		"Studio":                       "studio",
		"jae@ai2":                      "ai2",
		"studio.local":                 "studio",
		"Jaes-MacBook-Pro.local":       "jaes-macbook-pro",
		"build_box":                    "build-box",
		"a--b":                         "a-b",
		"___box-":                      "box",
		"x.":                           "x",
		"192.168.1.5":                  "192-168-1-5",
		"jae@198.51.100.65":            "198-51-100-65",
		"[2001:db8::1]":                "2001-db8-1",
		"[fe80::1%en0]":                "fe80-1-en0",
		strings.Repeat("a", 40):        strings.Repeat("a", 32),
		strings.Repeat("a", 31) + "-b": strings.Repeat("a", 31),
		"":                             "",
		"-":                            "",
		"[::]":                         "",
		"é":                            "",
	} {
		if got := nameOf(host); got != want {
			t.Errorf("nameOf(%q) = %q, want %q", host, got, want)
		}
	}
}

// A ProxyJump's last hop, as ssh -G writes it, goes to ssh as OpenSSH
// hands it on: its user to -l, its port to -p, and its host alone, an IPv6
// address out of its brackets (ssh takes none in brackets in an ssh://
// URI). The user is what comes before the last @.
func TestHopParts(t *testing.T) {
	for hop, want := range map[string][3]string{
		"j2":                  {"", "j2", ""},
		"ju2@j2":              {"ju2", "j2", ""},
		"ju2@j2:2222":         {"ju2", "j2", "2222"},
		"me@[fe80::1]:2222":   {"me", "fe80::1", "2222"},
		"root@[::1]:2200":     {"root", "::1", "2200"},
		"[2001:db8::1]":       {"", "2001:db8::1", ""},
		"2001:db8::1":         {"", "2001:db8::1", ""},
		"ssh://u@j3:22":       {"u", "j3", "22"},
		"ssh://u@[::1]:2200":  {"u", "::1", "2200"},
		"u@x@j4:9":            {"u@x", "j4", "9"},
		"198.51.100.65:10022": {"", "198.51.100.65", "10022"},
	} {
		if user, host, port := hopParts(hop); [3]string{user, host, port} != want {
			t.Errorf("hopParts(%q) = %q, %q, %q, want %q", hop, user, host, port, want)
		}
	}
}

// What the far side's gnosh inbox allow answers is read whole: lines a
// --replace took the place of are said, and an answer of another shape is
// no "added": whether the key is let in there is not known.
func TestPairReadsTheWholeAnswer(t *testing.T) {
	p := newPairWorld(t)
	p.scriptHost("odd", version1110+"\n", testKey(t, 40)+"\n")
	r := p.gnosh("", "inbox", "pair", "odd")
	if r.code == 0 || !strings.Contains(r.err, "its answer is not one gnosh inbox pair reads") || !strings.Contains(r.err, "is not known") || !strings.Contains(r.err, "gnosh inbox senders, there") || strings.Contains(r.out, "added") {
		t.Errorf("pair with an answer it cannot read: %d\n%s\n%s", r.code, r.out, r.err)
	}
	if _, err := os.Stat(p.ownKeysFile()); err == nil {
		t.Error("this machine let odd's key in after an answer it could not read")
	}
}

// The commands pair sends are fixed words: the shell of the other machine
// reads each as one word, and none of them can hold a key.
func TestPairCommandsAreFixedWords(t *testing.T) {
	// ssh is the person's own, with host keys it knows, no forwarding, no
	// shared connection, none of the config's commands, keys alone, and --
	// before the host. (A change here is a change to what pair asks of
	// ssh: the other tests hold the calls to pairSSH itself.)
	if want := []string{
		"-T", "-o", "RequestTTY=no", "-o", "StrictHostKeyChecking=yes",
		"-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "ForwardX11=no", "-o", "Tunnel=no",
		"-o", "ControlMaster=no", "-o", "ControlPath=none",
		"-o", "RemoteCommand=none", "-o", "PermitLocalCommand=no",
		"-o", "PreferredAuthentications=publickey", "-o", "PasswordAuthentication=no",
		"-o", "KbdInteractiveAuthentication=no", "-o", "NumberOfPasswordPrompts=0",
		"-o", "ConnectTimeout=15", "-o", "ServerAliveInterval=10",
	}; !slices.Equal(pairSSH, want) {
		t.Errorf("pair runs ssh with %q, want %q", pairSSH, want)
	}
	for _, o := range pairSSH {
		if strings.HasPrefix(o, "BatchMode") || strings.HasPrefix(o, "IdentitiesOnly") || strings.HasPrefix(o, "IdentityAgent") {
			t.Errorf("pair runs ssh with %s, and it logs in with the person's own keys and agent, which may ask for a touch", o)
		}
	}
	if strings.Contains(findGnosh, "'") {
		t.Error("findGnosh holds a single quote")
	}
	for _, c := range []struct {
		command string
		want    []string
	}{
		{remoteVersion, []string{"/bin/sh", "-c", findGnosh + `; printf "%s\n" "$g"; exec "$g" --version`}},
		{remoteInbox("key"), []string{"/bin/sh", "-c", findGnosh + `; exec "$g" "$@"`, "gnosh", "inbox", "key"}},
		{remoteInbox("allow", "build-box", "-", "--write"), []string{"/bin/sh", "-c", findGnosh + `; exec "$g" "$@"`, "gnosh", "inbox", "allow", "build-box", "-", "--write"}},
	} {
		got, err := shellquote.Split(c.command)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s is read as %q, %v; want %q", c.command, got, err, c.want)
		}
	}
	since, err := update.ParseVersion(inboxSince)
	if err != nil || since.Compare(update.Version{Major: 1, Minor: 10}) <= 0 {
		t.Errorf("inboxSince %q: %v, %v", inboxSince, since, err)
	}
}

func TestInboxKey(t *testing.T) {
	good := testKey(t, 1)
	for _, text := range []string{good, good + "\n"} {
		if k, err := inboxKey(text); err != nil || inboxLine(k) != good {
			t.Errorf("inboxKey(%q) = %v, %v", text, k, err)
		}
	}
	for _, text := range []string{"", "\n", good + "\n\n", " " + good, good + " ", good + "\r\n", strings.Replace(good, "gnosh-inbox", "gnosh-inbox-from-box2", 1)} {
		if _, err := inboxKey(text); err == nil {
			t.Errorf("inboxKey took %q", text)
		}
	}
}
