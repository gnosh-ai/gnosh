package inbox

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/cli"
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

	// Past the sender's limit.
	for i := range 11 {
		r := w.gnosh("again", "inbox", "take", "--from", "box2")
		if i < 10 && r.code != 0 || i == 10 && (r.code == 0 || !strings.Contains(r.err, "the most it may")) {
			t.Errorf("take %d: exit %d, %q", i+1, r.code, r.err)
		}
	}
}

// standInSSH writes down the words it was run with and what came on its
// standard input, and answers as gnosh inbox take does, or as the file
// exit says.
const standInSSH = `#!/bin/sh
dir=$(dirname "$0")
for a in "$@"; do printf '%s\n' "$a"; done > "$dir/args"
cat > "$dir/stdin"
if [ -f "$dir/exit" ]; then
	echo "ssh: connect to host: Connection refused" >&2
	exit "$(cat "$dir/exit")"
fi
echo "taken 01797588000000000000-mac-0badc0de"
`

func TestSendGoesOverSSHWithTheInboxKey(t *testing.T) {
	w := newWorld(t)
	dir := t.TempDir()
	ssh := filepath.Join(dir, "ssh")
	if err := os.WriteFile(ssh, []byte(standInSSH), 0o755); err != nil {
		t.Fatal(err)
	}
	w.o.SSH = ssh

	// No key yet: nothing is sent.
	r := w.gnosh("", "inbox", "send", "box2", "hello")
	if r.code == 0 || !strings.Contains(r.err, "gnosh inbox key") {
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

	r = w.gnosh("first line\r\nsecond line\r\n", "inbox", "send", "me@box2")
	if r.code != 0 || !strings.Contains(r.out, "Sent to me@box2's inbox (23 bytes), kept there as 01797588000000000000-mac-0badc0de.") {
		t.Fatalf("send: %d\n%s\n%s", r.code, r.out, r.err)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	want := strings.Join([]string{"-T", "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-i", w.box().KeyPath(), "--", "me@box2", "gnosh", "inbox", "take"}, "\n") + "\n"
	if string(args) != want {
		t.Errorf("ssh ran with\n%s\nwant\n%s", args, want)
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
	r = w.gnosh("", "inbox", "send", "box2", "hi")
	if r.code != 255 || !strings.Contains(r.err, "gnosh inbox allow") || !strings.Contains(r.err, "Connection refused") {
		t.Errorf("a host that refuses: %d %q", r.code, r.err)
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
	if r.code != 0 || !strings.Contains(r.out, "box2") || !strings.Contains(r.out, k.Fingerprint()) || !strings.Contains(r.out, "is not there") {
		t.Errorf("senders: %d %q", r.code, r.out)
	}

	for _, args := range [][]string{
		{"inbox", "allow", "AI2", key},
		{"inbox", "allow", "box2", `command="sh" ` + key},
		{"inbox", "allow", "box2", "ssh-ed25519"},
	} {
		if r := w.gnosh("", args...); r.code == 0 {
			t.Errorf("%q: printed %q", args, r.out)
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

func TestASessionHearsAMessageAndIsNotWokenByIt(t *testing.T) {
	w := newWorld(t)
	w.Model.Add(apptest.Reply{Text: "Noted."}, apptest.Reply{Text: "Still noted."})
	var told string
	f := &front{run: func(ctx context.Context, c app.SessionControls, f *front) int {
		m, err := w.box().Put(ctx, "box2", "the nightly backup is done: ~/backups/today.tar")
		if err != nil {
			t.Error(err)
			return 1
		}
		deadline := time.Now().Add(10 * time.Second)
		for len(f.notices()) == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if n := f.notices(); len(n) != 1 || !strings.Contains(n[0], "A message from box2 came") {
			t.Errorf("the person was shown %q", n)
		}
		// Five more looks: a message that woke the session would have
		// made a request by now.
		for range 5 {
			time.Sleep(20 * time.Millisecond)
			if reqs := w.Model.Requests(); len(reqs) != 0 {
				t.Errorf("the message started a turn: %d requests", len(reqs))
				break
			}
		}
		say := func(text string) {
			if _, err := c.Submit(agent.Prompt{Text: text}); err != nil {
				t.Error(err)
			}
			if err := c.Wait(ctx); err != nil {
				t.Error(err)
			}
		}
		say("what came in?")
		reqs := w.Model.Requests()
		if len(reqs) == 0 {
			t.Error("no request was made")
			return 1
		}
		told = requestText(reqs[0])
		if n := strings.Count(told, m.ID); n != 1 {
			t.Errorf("the first request names the message %d times, want once", n)
		}
		say("and now?")
		later := 0
		for _, r := range w.Model.Requests() {
			text := requestText(r)
			if !strings.Contains(text, "and now?") {
				continue
			}
			later++
			if n := strings.Count(text, m.ID); n > 1 {
				t.Errorf("a later request holds the message %d times, want once (it stays where it was told)", n)
			}
		}
		if later == 0 {
			t.Error("no request was made for the second prompt")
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
	for _, want := range []string{`<inbox-message id="`, `from="box2"`, "the nightly backup is done: ~/backups/today.tar", "It comes from another machine."} {
		if !strings.Contains(told, want) {
			t.Errorf("the request does not hold %q:\n%s", want, told)
		}
	}
	if all, _, _ := w.box().List(); len(all) != 1 || !all[0].Told {
		t.Errorf("the inbox holds %+v, want the message told", all)
	}
}
