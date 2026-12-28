package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/update"
)

// releasePlace stands in for the address gnosh's releases are published
// at: it serves the newest release's release.json and its program for
// this machine, and remembers what it was asked.
type releasePlace struct {
	t   *testing.T
	srv *httptest.Server

	mu    sync.Mutex
	files map[string][]byte
	asked []string
}

func newReleasePlace(t *testing.T) *releasePlace {
	t.Helper()
	p := &releasePlace{t: t, files: map[string][]byte{}}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.asked = append(p.asked, r.URL.Path)
		data, ok := p.files[r.URL.Path]
		p.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

// address is what Options.Releases is given.
func (p *releasePlace) address() string { return p.srv.URL + "/releases" }

// publish makes program the newest release's program for this machine,
// under the version given: "1.1.0".
func (p *releasePlace) publish(version string, program string, changes ...string) *update.Release {
	p.t.Helper()
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	_, _ = z.Write([]byte(program))
	_ = z.Close()
	sum := sha256.Sum256([]byte(program))
	platform := update.Platform()
	number, err := update.ParseVersion(version)
	if err != nil {
		p.t.Fatal(err)
	}
	r := &update.Release{
		Number:   number,
		Semver:   version,
		Count:    number.Minor + 1,
		Commit:   "89abcdef0123456789abcdef0123456789abcdef",
		Time:     time.Date(2026, 12, 8, 7, 29, 0, 0, time.UTC),
		Released: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC),
		Changes:  changes,
		Files: map[string]update.File{platform: {
			Name: "gnosh-" + platform + ".gz", Size: int64(len(program)), SHA256: hex.EncodeToString(sum[:]), Packed: int64(packed.Len()),
		}},
	}
	data, err := json.Marshal(r)
	if err != nil {
		p.t.Fatal(err)
	}
	p.mu.Lock()
	p.files["/releases/download/"+r.Tag()+"/gnosh-"+platform+".gz"] = packed.Bytes()
	p.files["/releases/latest/download/"+update.Manifest] = data
	p.mu.Unlock()
	return r
}

// fetched reports how often a program was asked for.
func (p *releasePlace) fetched() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, path := range p.asked {
		if strings.Contains(path, "/download/v") {
			n++
		}
	}
	return n
}

// looks reports how often the newest release was asked for.
func (p *releasePlace) looks() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, path := range p.asked {
		if strings.HasSuffix(path, "/latest/download/"+update.Manifest) {
			n++
		}
	}
	return n
}

// programFile writes a program file for the gnosh under test to run from.
func programFile(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "gnosh")
	if err := os.WriteFile(exe, []byte("gnosh one"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

// updating gives a session a program file, the address of its releases,
// looks that come at once, and a program that always starts.
func updating(exe string, place *releasePlace, more ...func(*Options)) func(*Options) {
	return func(o *Options) {
		o.Build.Release = "1.0.0"
		o.Executable = exe
		o.Releases = place.address()
		o.UpdateLook = 20 * time.Millisecond
		o.RestartLook = 20 * time.Millisecond
		o.Starts = func(string) error { return nil }
		for _, f := range more {
			f(o)
		}
	}
}

// A session says once that a newer release is out, asks the person when a
// turn of their own has ended, and after a yes fetches the program, puts
// it in the place of the one that runs, keeps that one, and starts again
// in the new one by itself. Nothing is fetched before the yes.
func TestUpdateAsksAndInstalls(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."})
	exe := programFile(t)
	place := newReleasePlace(t)
	place.publish("1.1.0", "gnosh two", "The newest change", "A change with \x1b[31mcolour\x1b[0m in it", "The oldest change")
	var mu sync.Mutex
	var started [][]string
	s := sitWith(t, w, updating(exe, place, func(o *Options) {
		o.Relaunch = func(args, env []string) error {
			mu.Lock()
			started = append(started, args)
			mu.Unlock()
			return os.ErrPermission
		}
	}))
	s.seeAnywhere("gnosh 1.1.0 is out, and this is gnosh 1.0.0. /update shows what it changes and installs it; nothing is fetched before you say yes.")
	if n := place.fetched(); n != 0 {
		t.Fatalf("the program was fetched %d times before anybody was asked", n)
	}

	s.typeLine("say hi")
	s.see("Hi.")
	s.see("? Install gnosh 1.1.0?")
	s.see("gnosh 1.1.0 was released on 9 December 2026. This is gnosh 1.0.0.")
	s.see("What it changes (3 changes, the newest first):")
	s.see("  The newest change")
	s.see("  The oldest change")
	s.see("It comes from " + place.address() + "/tag/v1.1.0 (release v1.1.0, commit 89abcdef0123): ")
	s.see(" to fetch for " + update.Platform() + ", held against the SHA-256 the release names (")
	s.see("The gnosh that runs now is kept beside the new one")
	s.see("  1. Not now")
	s.see("  2. Yes: fetch gnosh 1.1.0 and install it")
	s.see("  3. Skip gnosh 1.1.0: do not offer it again")
	if strings.Contains(s.out.String(), "\x1b[31m") {
		t.Errorf("what the release wrote reached the terminal as it was:\n%q", s.out.String())
	}
	if n := place.fetched(); n != 0 {
		t.Fatalf("the program was fetched %d times before the yes", n)
	}
	s.typeLine("2")
	s.see("Fetching gnosh 1.1.0 for " + update.Platform() + " (")
	s.see("gnosh 1.1.0 is installed. The gnosh it replaced is kept as " + exe + ".before-")
	if data, _ := os.ReadFile(exe); string(data) != "gnosh two" {
		t.Errorf("the program in place is %q, want the release's", data)
	}
	kept, _ := filepath.Glob(exe + ".before-*")
	if len(kept) != 1 {
		t.Fatalf("%d programs are kept, want the one that ran: %q", len(kept), kept)
	}
	if data, _ := os.ReadFile(kept[0]); string(data) != "gnosh one" {
		t.Errorf("what is kept is %q, want the program that ran", data)
	}
	// From here on it is an install like any other: the session goes
	// over to the new program by itself.
	s.seeAnywhere("A newer gnosh has been installed since this one started")
	s.see("gnosh starts again in this session by itself, in the newer one that was installed.")
	if code := s.exit(); code != 1 {
		t.Errorf("exit code %d, want 1 for a start that the test refuses", code)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(started) != 1 {
		t.Errorf("gnosh started again %d times, want once: %q", len(started), started)
	}
	if n := place.fetched(); n != 1 {
		t.Errorf("the program was fetched %d times, want once", n)
	}
	if n := strings.Count(s.out.String(), "gnosh 1.1.0 is out"); n != 1 {
		t.Errorf("the release was said %d times, want once", n)
	}
	// What the address said is kept for the person's other sessions.
	if st := update.ReadState(filepath.Join(w.DataDir(), "releases.json")); st.Latest == nil || st.Latest.Number != (update.Version{Major: 1, Minor: 1}) || st.Checked.IsZero() {
		t.Errorf("what the machine heard of the releases is kept as %+v", st)
	}
}

// The question about a release closes by itself, as "not now", so that a
// session nobody sits at is not held up by it; the person is asked once
// in a session about a release. One they say to pass over is offered in
// no session on the machine again, and /update installs it all the same.
func TestUpdateQuestionClosesAndSkips(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."}, apptest.Reply{Text: "Three."})
	exe := programFile(t)
	place := newReleasePlace(t)
	place.publish("1.1.0", "gnosh two", "A change")
	s := sitWith(t, w, updating(exe, place, func(o *Options) { o.UpdateAskFor = 150 * time.Millisecond }))
	s.seeAnywhere("gnosh 1.1.0 is out, and this is gnosh 1.0.0.")
	s.typeLine("one")
	s.see("One.")
	s.see("? Install gnosh 1.1.0?")
	// Nobody answers. The session goes on, and does not ask again.
	time.Sleep(300 * time.Millisecond)
	s.typeLine("two")
	s.see("Two.")
	time.Sleep(100 * time.Millisecond)
	if n := strings.Count(s.out.String(), "? Install gnosh 1.1.0?"); n != 1 {
		t.Fatalf("the person was asked %d times in one session, want once", n)
	}
	if data, _ := os.ReadFile(exe); string(data) != "gnosh one" || place.fetched() != 0 {
		t.Fatalf("a question nobody answered changed the program (%q, fetched %d times)", data, place.fetched())
	}
	// /update asks whenever the person wants, and waits for the answer.
	s.typeLine("/update")
	s.see("? Install gnosh 1.1.0?")
	time.Sleep(300 * time.Millisecond)
	s.typeLine("3")
	s.see("gnosh 1.1.0 is passed over: it is not offered again on this machine, and the release after it is. /update installs it all the same.")
	if st := update.ReadState(filepath.Join(w.DataDir(), "releases.json")); st.Skipped != "1.1.0" {
		t.Errorf("the release passed over is kept as %q, want 1.1.0", st.Skipped)
	}
	s.typeLine("/exit")
	s.exit()

	// Another session on the machine says nothing of it, and asks nothing.
	s2 := sitWith(t, w, updating(exe, place))
	s2.typeLine("three")
	s2.see("Three.")
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(s2.out.String(), "gnosh 1.1.0") {
		t.Errorf("a release that was passed over is offered again:\n%s", s2.out.String())
	}
	// The release after it is offered.
	place.publish("1.2.0", "gnosh three", "A later change")
	s2.typeLine("/update")
	s2.see("? Install gnosh 1.2.0?")
	s2.typeLine("1")
	s2.see("gnosh 1.2.0 was not installed.")
	if data, _ := os.ReadFile(exe); string(data) != "gnosh one" {
		t.Errorf("a no changed the program: %q", data)
	}
}

// The question about a release is gnosh's own, and gives way to the
// person's writing (QuestionData.ByItself; the interface's side is in
// internal/ui, giveway_test.go). One that a front end did not put, for
// words of the person's in its prompt box (NotPut), is put as their next
// turn ends, and not as one of news does; one they typed over (GaveWay) is
// "not now": nothing is fetched, and it is not put again in the session.
// gnosh.log says which.
func TestUpdateQuestionGivesWay(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "The build passed."}, apptest.Reply{Text: "Two."}, apptest.Reply{Text: "Three."})
	exe := programFile(t)
	place := newReleasePlace(t)
	place.publish("1.1.0", "gnosh two", "A change")
	// asked waits until the session has put the question n times, and
	// returns the nth; nil when it never does.
	asked := func(f *scripted, n int) *agent.QuestionEvent {
		for deadline := time.Now().Add(patience); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if qs := updateAsks(f); len(qs) >= n {
				return qs[n-1]
			}
		}
		t.Errorf("the question about the release was put %d times, never a time %d", len(updateAsks(f)), n)
		return nil
	}
	turn := func(f *scripted, c SessionControls, p agent.Prompt) {
		id, err := c.Submit(p)
		if err != nil {
			t.Errorf("Submit: %v", err)
			return
		}
		find(f, "the end of the turn of "+p.Text, func(e *agent.TurnEndEvent) bool { return slices.Contains(e.Result.Prompts, id) })
	}
	answer := func(f *scripted, c SessionControls, q *agent.QuestionEvent, choice string) {
		if err := c.Answer(q.Question.ID, agent.Answer{Choice: choice}); err != nil {
			t.Errorf("Answer %q: %v", choice, err)
		}
		find(f, "the end of the question", func(e *agent.AnswerEvent) bool { return e.ID == q.Question.ID })
		time.Sleep(50 * time.Millisecond) // (the session takes the answer in)
	}
	_, r := attach(t, w, updating(exe, place), func(ctx context.Context, c SessionControls, f *scripted) int {
		defer c.Quit("prompt_input_exit")
		find(f, "the line that the release is out", func(e *agent.NoticeEvent) bool { return strings.Contains(e.Text, "gnosh 1.1.0 is out") })
		turn(f, c, agent.Prompt{Text: "one"})
		q := asked(f, 1)
		if q == nil {
			return 1
		}
		if d, ok := q.Question.Data.(QuestionData); !ok || !d.GivesWay() || !d.PersonOnly || d.Until.IsZero() {
			t.Errorf("the question about the release carries %#v; want it to give way to the person's writing", q.Question.Data)
		}
		answer(f, c, q, NotPut)
		turn(f, c, agent.Prompt{Text: "A background command has ended.", Hidden: true, Own: true, Source: "background"})
		time.Sleep(100 * time.Millisecond)
		if n := len(updateAsks(f)); n != 1 {
			t.Errorf("the question was put %d times, the last as a turn of news ended", n)
		}
		turn(f, c, agent.Prompt{Text: "two"})
		if q = asked(f, 2); q == nil {
			return 1
		}
		answer(f, c, q, GaveWay)
		turn(f, c, agent.Prompt{Text: "three"})
		time.Sleep(200 * time.Millisecond)
		if n := len(updateAsks(f)); n != 2 {
			t.Errorf("the question was put %d times; want twice, and not again once the person typed over it", n)
		}
		return 0
	})
	r.wantCode(t, 0)
	if data, _ := os.ReadFile(exe); string(data) != "gnosh one" || place.fetched() != 0 {
		t.Errorf("a question that gave way changed the program (%q, fetched %d times)", data, place.fetched())
	}
	logs, _ := filepath.Glob(filepath.Join(w.DataDir(), "projects", "*", "gnosh.log"))
	if len(logs) != 1 {
		t.Fatalf("gnosh.log: %q", logs)
	}
	data, _ := os.ReadFile(logs[0])
	has(t, "the log", string(data), "asked (update): Install gnosh 1.1.0?",
		"not put: words of the person's were in the prompt box, and it is put again later",
		"gave way: the person typed while it was open, and it closed unanswered")
}

// updateAsks is the questions about a release a front end was put.
func updateAsks(f *scripted) []*agent.QuestionEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*agent.QuestionEvent
	for _, ev := range f.events {
		if q, ok := ev.(*agent.QuestionEvent); ok && q.Question.Kind == updateKind {
			out = append(out, q)
		}
	}
	return out
}

// /update installs a newer release after a yes and starts gnosh again in
// it; with none that is newer it says so, and with the autoUpdates option
// off a session looks for none by itself.
func TestSlashUpdate(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Settings(`{"options": {"autoUpdates": false}}`)
	exe := programFile(t)
	place := newReleasePlace(t)
	var mu sync.Mutex
	var started [][]string
	s := sitWith(t, w, updating(exe, place, func(o *Options) {
		o.Relaunch = func(args, env []string) error {
			mu.Lock()
			started = append(started, args)
			mu.Unlock()
			return os.ErrPermission
		}
	}))
	time.Sleep(200 * time.Millisecond)
	if n := place.looks(); n != 0 {
		t.Fatalf("with autoUpdates off the session looked for a release %d times by itself", n)
	}
	// Nothing released yet, and then a release that is this one.
	s.typeLine("/update")
	s.see("This is gnosh 1.0.0, and no release is newer.")
	place.publish("1.0.0", "gnosh one", "The first release")
	s.typeLine("/update")
	s.see("This is gnosh 1.0.0, and no release is newer.")
	// A newer one: asked, fetched, installed, started.
	place.publish("1.1.0", "gnosh two", "A change")
	s.typeLine("/update")
	s.see("? Install gnosh 1.1.0?")
	s.typeLine("2")
	s.see("gnosh 1.1.0 is installed. The gnosh it replaced is kept as " + exe + ".before-")
	s.see("gnosh starts again, the newer one, in this session.")
	if code := s.exit(); code != 1 {
		t.Errorf("exit code %d, want 1 for a start that the test refuses", code)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(started) != 1 {
		t.Errorf("gnosh started again %d times, want once", len(started))
	}
	if data, _ := os.ReadFile(exe); string(data) != "gnosh two" {
		t.Errorf("the program in place is %q", data)
	}
}

// With a gnosh installed since the session started (by another session's
// yes, say), the session says nothing of a release and asks nothing: the
// gnosh in place may be that release, and is gone over to first. /update
// is then /restart, as it was before gnosh had releases.
func TestUpdateLeavesANewerGnoshToRestart(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."}, apptest.Reply{Text: "Again."})
	exe := programFile(t)
	place := newReleasePlace(t)
	var mu sync.Mutex
	var started [][]string
	s := sitWith(t, w, updating(exe, place, func(o *Options) {
		// The gnosh that is put in place does not start, so the session
		// stays in the one it runs until it is told to go over.
		o.Starts = func(string) error { return os.ErrInvalid }
		o.Relaunch = func(args, env []string) error {
			mu.Lock()
			started = append(started, args)
			mu.Unlock()
			return os.ErrPermission
		}
	}))
	s.typeLine("say hi")
	s.see("Hi.")
	if err := os.WriteFile(exe+".new", []byte("gnosh two"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(exe+".new", exe); err != nil {
		t.Fatal(err)
	}
	// A release comes out, and the session's next look learns of it (what
	// the machine heard before is taken away until it has).
	place.publish("1.1.0", "gnosh two", "A change")
	state := filepath.Join(w.DataDir(), "releases.json")
	for deadline := time.Now().Add(patience); ; time.Sleep(10 * time.Millisecond) {
		if st := update.ReadState(state); st.Latest != nil && st.Latest.Number == (update.Version{Major: 1, Minor: 1}) {
			break
		}
		_ = os.Remove(state)
		if time.Now().After(deadline) {
			t.Fatal("the session never learned of the release")
		}
	}
	s.typeLine("again")
	s.see("Again.")
	s.seeAnywhere("The newer gnosh that was installed does not start")
	time.Sleep(100 * time.Millisecond)
	if out := s.out.String(); strings.Contains(out, "gnosh 1.1.0 is out") || strings.Contains(out, "? Install gnosh 1.1.0?") {
		t.Fatalf("a release was said or asked about with a newer gnosh already in place:\n%s", out)
	}
	s.typeLine("/update")
	s.see("gnosh starts again, the newer one, in this session.")
	if code := s.exit(); code != 1 {
		t.Errorf("exit code %d, want 1 for a start that the test refuses", code)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(started) != 1 || place.fetched() != 0 {
		t.Errorf("gnosh started again %d times and fetched %d programs, want once and none", len(started), place.fetched())
	}
}

// A program that is not the one the release names, or does not start, is
// not put in the place of the gnosh that works.
func TestUpdateRefusesABadProgram(t *testing.T) {
	w := apptest.NewWorld(t)
	exe := programFile(t)
	place := newReleasePlace(t)
	r := place.publish("1.1.0", "gnosh two", "A change")
	var broken atomic.Bool
	s := sitWith(t, w, updating(exe, place, func(o *Options) {
		o.Starts = func(string) error {
			if broken.Load() {
				return os.ErrInvalid
			}
			return nil
		}
	}))
	// Another program is served under the release's name.
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	_, _ = z.Write([]byte("gnosh TWO"))
	_ = z.Close()
	place.mu.Lock()
	good := place.files["/releases/download/v1.1.0/"+r.Files[update.Platform()].Name]
	place.files["/releases/download/v1.1.0/"+r.Files[update.Platform()].Name] = packed.Bytes()
	place.mu.Unlock()
	s.typeLine("/update")
	s.see("? Install gnosh 1.1.0?")
	s.typeLine("2")
	s.see("gnosh 1.1.0 was not installed: the program from ")
	s.see("is not the one release 1.1.0 names")
	s.see("The gnosh that runs is as it was")
	// The release's own program, which does not start here.
	place.mu.Lock()
	place.files["/releases/download/v1.1.0/"+r.Files[update.Platform()].Name] = good
	place.mu.Unlock()
	broken.Store(true)
	s.typeLine("/update")
	s.see("? Install gnosh 1.1.0?")
	s.typeLine("2")
	s.see("gnosh 1.1.0 was not installed: the program of release 1.1.0 does not start on this machine")
	if data, _ := os.ReadFile(exe); string(data) != "gnosh one" {
		t.Errorf("a program that was refused is in place: %q", data)
	}
	if left, _ := os.ReadDir(filepath.Dir(exe)); len(left) != 1 {
		t.Errorf("a refused install left %d files beside the program, want none", len(left)-1)
	}
}

// gnosh update is /update from a shell: it says what the newest release
// is, installs it after a yes typed at the terminal or given with --yes,
// and only says with --check.
func TestUpdateCommand(t *testing.T) {
	w := apptest.NewWorld(t)
	exe := programFile(t)
	place := newReleasePlace(t)
	cmd := func(change func(*Options), args ...string) result {
		o := testOptions(w, append([]string{"update"}, args...)...)
		o.Build.Release = "1.0.0"
		o.Executable = exe
		o.Releases = place.address()
		o.Starts = func(string) error { return nil }
		if change != nil {
			change(&o)
		}
		return runWith(t, t.Context(), o)
	}
	r := cmd(nil).wantCode(t, 0)
	has(t, "with nothing released", r.out, "No release of gnosh has been published yet at "+place.address()+". This is gnosh 1.0.0.")

	place.publish("1.1.0", "gnosh two", "A change")
	r = cmd(nil, "--check").wantCode(t, 0)
	has(t, "--check", r.out, "gnosh 1.1.0 was released on 9 December 2026. This is gnosh 1.0.0.", "  A change", "held against the SHA-256 the release names")
	// Nobody is at a terminal, and nothing said yes.
	r = cmd(nil).wantCode(t, 1)
	has(t, "with nobody to ask", r.err, "gnosh 1.1.0 was not installed: nobody is at a terminal to say yes. gnosh update --yes installs it without asking.")
	// Anything but a yes leaves the program as it is.
	r = cmd(func(o *Options) { o.StdinIsTerminal, o.Stdin = true, strings.NewReader("\n") }).wantCode(t, 1)
	has(t, "an empty answer", r.out, "Install gnosh 1.1.0? Type yes and Enter", "gnosh 1.1.0 was not installed.")
	if data, _ := os.ReadFile(exe); string(data) != "gnosh one" || place.fetched() != 0 {
		t.Fatalf("the program changed before a yes (%q, fetched %d times)", data, place.fetched())
	}
	r = cmd(func(o *Options) { o.StdinIsTerminal, o.Stdin = true, strings.NewReader("yes\n") }).wantCode(t, 0)
	has(t, "a yes", r.out, "gnosh 1.1.0 is installed at "+exe+". The gnosh it replaced is kept as "+exe+".before-", "A session that runs goes over to it by itself")
	if data, _ := os.ReadFile(exe); string(data) != "gnosh two" {
		t.Errorf("the program in place is %q", data)
	}
	// Once more, as a script says it: the program in place is the
	// release's already, and nothing is fetched.
	r = cmd(nil, "--yes").wantCode(t, 0)
	has(t, "the release in place", r.out, "gnosh 1.1.0 is installed at "+exe+" already.")
	if n := place.fetched(); n != 1 {
		t.Errorf("the program was fetched %d times, want once", n)
	}
	// The release itself says no release is newer, and so does a build of
	// a later day that is no release.
	r = cmd(func(o *Options) { o.Build.Release = "1.1.0" }).wantCode(t, 0)
	has(t, "the newest release", r.out, "This is gnosh 1.1.0, and no release is newer (the newest is gnosh 1.1.0).")
	r = cmd(func(o *Options) {
		o.Build.Release, o.Build.Time = "", time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	}).wantCode(t, 0)
	has(t, "a later build", r.out, "This is a gnosh built from the source of 10 December 2026, which is no release, and no release is newer (the newest is gnosh 1.1.0).")
	// An address that does not answer is said, and nothing changes.
	place.srv.Close()
	r = cmd(nil).wantCode(t, 1)
	has(t, "an address that is down", r.err, "gnosh's releases could not be looked at: ", "This is gnosh 1.0.0.")
	// A program that was not told where its releases are looks for none.
	r = cmd(func(o *Options) { o.Releases = "" }).wantCode(t, 1)
	has(t, "no address", r.err, "this gnosh was not told where its releases are published")
}
