package app

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// paceFront is a front end that sends one prompt, waits for its turn, and
// keeps what the pace check found and the notices it was given.
type paceFront struct {
	prompt  string
	mu      sync.Mutex
	paces   []PaceEvent
	notices []string
}

func (f *paceFront) Event(ev any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch ev := ev.(type) {
	case *PaceEvent:
		f.paces = append(f.paces, *ev)
	case *agent.NoticeEvent:
		f.notices = append(f.notices, ev.Text)
	}
}

func (f *paceFront) Run(ctx context.Context, c Controls) int {
	if _, err := c.Submit(agent.Prompt{Text: f.prompt}); err != nil {
		return 1
	}
	if err := c.Wait(ctx); err != nil {
		return 1
	}
	c.Quit("prompt_input_exit")
	return 0
}

func (f *paceFront) found() []PaceEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]PaceEvent(nil), f.paces...)
}

func (f *paceFront) told() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.notices, "\n")
}

// runPace runs an interactive session of w, permissions skipped, with one
// prompt, and says how long it took.
func runPace(t *testing.T, w *apptest.World, prompt string) (*paceFront, time.Duration) {
	t.Helper()
	f := &paceFront{prompt: prompt}
	o := testOptions(w, "-y")
	o.StdinIsTerminal, o.StdoutIsTerminal = true, true
	o.Interactive = func(FrontendInfo) Frontend { return f }
	began := time.Now()
	runWith(t, t.Context(), o).wantCode(t, 0)
	return f, time.Since(began)
}

// A Bash command that prints nothing for three seconds is looked at at
// once, by a side request on the side requests' own slot, beside the work;
// a look that finds it stuck shows it, moves the command to the background
// as Ctrl+B does, so that the model has the turn back long before the
// command would have ended, and tells the model with its next request.
func TestPaceCheckMovesAStuckCommand(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"sleep 30","description":"wait for the lock"}`}}},
		apptest.Reply{Text: `{"pace": "stuck", "why": "sleep 30 prints nothing and waits on nothing", "left": 1}`},
		apptest.Reply{Text: "It waited on nothing, so I moved on."},
	)
	w.Settings(`{"providers": {"local": {"sideExtraBody": {"id_slot": 1}}}, "options": {"paceCheck": 3600}}`)
	f, took := runPace(t, w, "take the lock and go on")
	if took > 20*time.Second {
		t.Errorf("the session took %v: the stuck command was not moved to the background", took)
	}
	reqs := w.Model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want the turn's, the look's and the turn's next", len(reqs))
	}
	look := string(reqs[1].Body)
	has(t, "the look", look, "You watch an AI agent while it works", "The task: take the lock and go on", "running Bash: sleep 30", "which has printed nothing for")
	var side, own map[string]any
	if err := json.Unmarshal(reqs[1].Body, &side); err != nil || side["id_slot"] != float64(1) {
		t.Errorf("the look did not go to the side requests' slot: %v (%v)", side["id_slot"], err)
	}
	if err := json.Unmarshal(reqs[0].Body, &own); err != nil || own["id_slot"] != nil {
		t.Errorf("the turn's own request went to the side requests' slot: %v", own["id_slot"])
	}
	has(t, "the turn's next request", string(reqs[2].Body), "A pace check, 0:0", "finds it stuck: sleep 30 prints nothing and waits on nothing.", "now runs in the background")
	found := f.found()
	if len(found) != 1 || found[0].Pace != "stuck" || !strings.Contains(found[0].Moved, "sleep 30") || found[0].Next != time.Hour || found[0].Plan {
		t.Errorf("the interface was shown %+v", found)
	}
}

// A look taken for a command's silence that sees a faster way moves the
// command to the background too, so that the model reads the note now and
// not when the command has ended: a session that only waits while other
// work could go on is told to leave the wait and do that work (Jae, 8
// December 2026: "it was just waiting on something and not using time
// wisely"). Until then only a command found stuck was moved, and a faster
// way was told once there was nothing left to be faster than.
func TestPaceCheckMovesAWaitTheWorkNeedNotSitThrough(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"sleep 30","description":"wait for the build"}`}}},
		apptest.Reply{Text: `{"pace": "faster", "why": "it only waits for the build: leave the wait in the background and write the notes meanwhile", "left": 2}`},
		apptest.Reply{Text: "I wrote the notes while the build ran."},
	)
	w.Settings(`{"providers": {"local": {"sideExtraBody": {"id_slot": 1}}}, "options": {"paceCheck": 3600}}`)
	f, took := runPace(t, w, "build it and write the notes")
	if took > 20*time.Second {
		t.Errorf("the session took %v: the command it only waited on was not moved to the background", took)
	}
	reqs := w.Model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want the turn's, the look's and the turn's next", len(reqs))
	}
	has(t, "the look's instructions", string(reqs[1].Body), "An agent that only waits", "say to leave the wait in the background and what to do meanwhile")
	has(t, "the turn's next request", string(reqs[2].Body), "A pace check, 0:0", "sees a faster way: it only waits for the build", "The command that was running", "now runs in the background", "you are told when it ends")
	found := f.found()
	if len(found) != 1 || found[0].Pace != "faster" || !strings.Contains(found[0].Moved, "sleep 30") {
		t.Errorf("the interface was shown %+v", found)
	}
}

// The first look comes once the turn has run for the option's time. A look
// that finds the work on pace is shown for a moment and told to nobody, and
// moves the clock on: the next would come three times the option's time
// later, after the four seconds of counting.
func TestPaceCheckOnPaceIsOnlyShown(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"for i in 1 2 3 4 5 6 7 8; do echo $i; sleep 0.5; done","description":"count slowly"}`}}},
		apptest.Reply{Text: `{"pace": "ok", "why": "counting as asked", "left": 0.1}`},
		apptest.Reply{Text: "Counted."},
	)
	w.Settings(`{"providers": {"local": {"sideExtraBody": {"id_slot": 1}}}, "options": {"paceCheck": 2}}`)
	f, _ := runPace(t, w, "count to eight slowly")
	reqs := w.Model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want the turn's, the look's and the turn's next", len(reqs))
	}
	has(t, "the look", string(reqs[1].Body), "You watch an AI agent while it works", "running Bash: for i in")
	hasNot(t, "the turn's next request", string(reqs[2].Body), "A pace check")
	found := f.found()
	if len(found) != 1 || found[0].Pace != "ok" || found[0].Why != "counting as asked" || found[0].Moved != "" || found[0].Next != 6*time.Second || found[0].Plan {
		t.Errorf("the interface was shown %+v", found)
	}
}

// Where side requests have no place of their own on a local server, no
// look is taken, since it would push the conversation out of the server's
// cache; a person who set the option is told why it does nothing.
func TestPaceCheckWithoutASidePlace(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"sleep 4","description":"wait"}`}}},
		apptest.Reply{Text: "Waited."},
	)
	w.Settings(`{"options": {"paceCheck": 60}}`)
	f, _ := runPace(t, w, "wait four seconds")
	if n := len(w.Model.Requests()); n != 2 {
		t.Errorf("%d requests: a look was taken with no place of its own", n)
	}
	if found := f.found(); len(found) != 0 {
		t.Errorf("the interface was shown %+v", found)
	}
	if got := f.told(); !strings.Contains(got, "The pace check is off here") {
		t.Errorf("the person was not told why the pace check does nothing:\n%s", got)
	}
}

// A small model that a router of one's own serves at a path of its own is
// on another server than the session's, though the two are shown alike,
// without the long pieces of their paths: side requests have a place of
// their own there, and the slots of one are not taken for the other's.
func TestServersShownAlikeAreTwo(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Settings(`{"providers": {
		"big": {"type": "llamacpp", "baseUrl": "` + w.Model.URL + `/upstream/Qwen3-Coder-30B-A3B-Instruct/v1"},
		"small": {"type": "llamacpp", "baseUrl": "` + w.Model.URL + `/upstream/Qwen3-4B-Instruct-2507/v1"}},
		"models": {"big/qwen": {"contextWindow": 262144}, "small/qwen": {"contextWindow": 32768}},
		"model": "big/qwen", "smallModel": "small/qwen"}`)
	_, r := attach(t, w, nil, func(ctx context.Context, c SessionControls, f *scripted) int {
		l := c.(*controls).cur()
		big, small := l.agent.Model(), l.small.model
		if want := w.Model.URL + "/upstream/Qwen…/v1"; big.Address != want || small.Address != want {
			t.Errorf("the servers are shown as %s and %s, want both as %s", big.Address, small.Address, want)
		}
		if !l.agent.SidePlace() {
			t.Error("a small model on a server of its own is taken to be on the session's")
		}
		if serverOf(big) == serverOf(small) {
			t.Error("the slots of one server are taken for the other's")
		}
		c.Quit("prompt_input_exit")
		return 0
	})
	r.wantCode(t, 0)
}

// A server is told by the whole of its address but what names no other
// server: a user name, a password and a query.
func TestServerID(t *testing.T) {
	const at = "http://box.lan:8080/upstream/Qwen3-Coder-30B-A3B-Instruct/v1"
	for address, same := range map[string]bool{
		at: true,
		"http://me:pw@box.lan:8080/upstream/Qwen3-Coder-30B-A3B-Instruct/v1?key=sekrit": true,
		"http://box.lan:8080/upstream/Qwen3-4B-Instruct-2507/v1":                        false,
		"http://box.lan:8081/upstream/Qwen3-Coder-30B-A3B-Instruct/v1":                  false,
		"https://box.lan:8080/upstream/Qwen3-Coder-30B-A3B-Instruct/v1":                 false,
		"::not an address": false,
	} {
		if got := serverID(address) == serverID(at); got != same {
			t.Errorf("%s is the same server: %v, want %v", address, got, same)
		}
	}
}

// A look's answer is read past what comes around it; one that cannot be
// read is no finding. Its guess of the time left is in minutes; one that
// is missing or below nothing is no guess (-1), and a week is the most.
func TestParsePace(t *testing.T) {
	for _, c := range []struct {
		text, pace, why string
		left            time.Duration
	}{
		{`{"pace": "ok", "why": "fine", "left": 30}`, "ok", "fine", 30 * time.Minute},
		{"<think>hm</think>\n```json\n{\"pace\": \"Faster\", \"why\": \"run  one\\n test\", \"left\": 0.5}\n```", "faster", "run one test", 30 * time.Second},
		{`{"pace": "stuck", "why": "it waits", "left": 0}`, "stuck", "it waits", 0},
		{`{"pace": "ok", "why": "no guess"}`, "ok", "no guess", -1},
		{`{"pace": "ok", "why": "a guess below nothing", "left": -3}`, "ok", "a guess below nothing", -1},
		{`{"pace": "ok", "why": "forever", "left": 1e12}`, "ok", "forever", 7 * 24 * time.Hour},
		{`{"pace": "ok", "why": "an old answer", "next": 60}`, "ok", "an old answer", -1},
		{`{"pace": "maybe", "why": "?", "left": 5}`, "", "", -1},
		{`not json`, "", "", -1},
	} {
		pace, why, left := parsePace(c.text)
		if pace != c.pace || why != c.why || left != c.left {
			t.Errorf("parsePace(%q) = %q, %q, %v; want %q, %q, %v", c.text, pace, why, left, c.pace, c.why, c.left)
		}
	}
}

// The looks come on a clock (spec/DECISIONS.md item 438): after n looks
// that found the work on pace, the next comes 2n+1 steps after the last,
// so that the k-th comes k² steps in: 1, 4, 9, 16, 25 minutes at a minute,
// fifteen looks in four hours, half an hour apart by then. A command's
// silence is counted in steps of three seconds: 3, 9, 15.
func TestPaceClock(t *testing.T) {
	at := time.Duration(0)
	for k := 1; k <= 15; k++ {
		at += paceGap(k-1, time.Minute)
		if at != time.Duration(k*k)*time.Minute {
			t.Fatalf("look %d comes %v in, want %d minutes", k, at, k*k)
		}
	}
	if at > 4*time.Hour || at+paceGap(15, time.Minute) <= 4*time.Hour {
		t.Errorf("not fifteen looks in four hours: the fifteenth at %v, the sixteenth %v after it", at, paceGap(15, time.Minute))
	}
	for n, want := range []time.Duration{3 * time.Second, 9 * time.Second, 15 * time.Second} {
		if got := paceGap(n, paceQuiet); got != want {
			t.Errorf("after %d looks on pace, a command silent for %v is looked at; want %v", n, got, want)
		}
	}
	if got := paceGap(-1, time.Minute); got != time.Minute {
		t.Errorf("paceGap(-1) = %v", got)
	}
}

// Work is planned for time once it looks to take planAfter in all, and
// planned again once it looks to take half again the time it was planned
// in (spec/DECISIONS.md item 439).
func TestPlanDue(t *testing.T) {
	for _, c := range []struct {
		total, planned time.Duration
		want           bool
	}{
		{6*time.Minute + 59*time.Second, 0, false},
		{7 * time.Minute, 0, true},
		{3 * time.Hour, 0, true},
		{44 * time.Minute, 30 * time.Minute, false},
		{45 * time.Minute, 30 * time.Minute, true},
		{10 * time.Minute, 30 * time.Minute, false},
	} {
		if got := planDue(c.total, c.planned); got != c.want {
			t.Errorf("planDue(%v, %v) = %v, want %v", c.total, c.planned, got, c.want)
		}
	}
}

// A look whose guess of the time left makes the work take more than seven
// minutes in all sends the model to plan it for time, the user's time
// first and their money second at the hourValue option's price of an hour,
// and the command the work waits on goes to the background, so that the
// plan comes first and not after it (spec/DECISIONS.md item 439; Jae, 13
// December 2026: "if it's going to take a long time like over 7 minutes,
// then there should first be a planning stage to optimize time given
// resources available").
func TestPaceCheckPlansLongWorkFirst(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"sleep 30","description":"render the frames"}`}}},
		apptest.Reply{Text: `{"pace": "ok", "why": "the render runs as it should", "left": 30}`},
		apptest.Reply{Text: "I split the render over four processes; done by 10:20."},
	)
	w.Settings(`{"providers": {"local": {"sideExtraBody": {"id_slot": 1}}}, "options": {"paceCheck": 1, "hourValue": 80}}`)
	f, took := runPace(t, w, "render the frames")
	if took > 20*time.Second {
		t.Errorf("the session took %v: the command the work waited on was not moved to the background", took)
	}
	reqs := w.Model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want the turn's, the look's and the turn's next", len(reqs))
	}
	has(t, "the look's instructions", string(reqs[1].Body), "guess how many minutes of work are left", `\"left\": 5`)
	has(t, "the turn's next request", string(reqs[2].Body), "gnosh's clock, 0:0", "guesses it will take 30:0", "work that long is planned for time first",
		"The user's time comes first and their money second", "dollars ÷ $80", "says when it will be done", "If you have planned this work already",
		"The command that was running, Bash: sleep 30, now runs in the background")
	hasNot(t, "the turn's next request", string(reqs[2].Body), "A pace check")
	found := f.found()
	if len(found) != 1 || found[0].Pace != "ok" || !found[0].Plan || found[0].Total < 30*time.Minute || found[0].Planned != 0 || !strings.Contains(found[0].Moved, "sleep 30") {
		t.Errorf("the interface was shown %+v", found)
	}
	if line := found[0].Line(); !strings.Contains(line, "· planning for time: 30:0") {
		t.Errorf("the person was shown %q", line)
	}
}

// A step is told in a few words: the tool and what it was given, and how
// it ended.
func TestPaceSteps(t *testing.T) {
	if got := paceWhat("Bash", json.RawMessage(`{"command":"go test\n  ./...","description":"test"}`)); got != "Bash: go test ./..." {
		t.Errorf("paceWhat = %q", got)
	}
	if got := paceWhat("Read", json.RawMessage(`{"file_path":"/w/a.go"}`)); got != "Read: /w/a.go" {
		t.Errorf("paceWhat = %q", got)
	}
	if got := paceWhat("Odd", json.RawMessage(`{"x":1}`)); got != `Odd: {"x":1}` {
		t.Errorf("paceWhat = %q", got)
	}
	ended := func(name, text string, isErr bool, meta map[string]any) *agent.ToolEndEvent {
		return &agent.ToolEndEvent{Name: name, Result: core.ToolResult{Content: []core.Block{core.Text(text)}, IsError: isErr, Meta: meta}}
	}
	for _, c := range []struct {
		ev   *agent.ToolEndEvent
		want string
	}{
		{ended("Bash", "FAIL TestFlaky\nmore", false, map[string]any{"exitCode": 1}), "exit 1: FAIL TestFlaky"},
		{ended("Read", "\n  package main\n", false, nil), "ok: package main"},
		{ended("Edit", "no such file", true, nil), "failed: no such file"},
		{ended("Bash", "", false, map[string]any{"backgroundTaskId": "bash_3"}), "moved to the background as bash_3"},
		{&agent.ToolEndEvent{Name: "Bash", Denied: true}, "refused"},
		{&agent.ToolEndEvent{Name: "Bash", Interrupted: true}, "stopped"},
	} {
		if got := paceOutcome(c.ev); got != c.want {
			t.Errorf("paceOutcome = %q, want %q", got, c.want)
		}
	}
	line := paceLine(&PaceEvent{Elapsed: 185 * time.Second, Pace: "stuck", Why: "it waits", Moved: "Bash: sleep 30"})
	if line != "pace 3:05 · stuck: it waits (moved to the background: Bash: sleep 30)" {
		t.Errorf("paceLine = %q", line)
	}
	if line := paceLine(&PaceEvent{Elapsed: time.Minute, Pace: "ok", Why: "fine"}); line != "pace 1:00 · on pace: fine" {
		t.Errorf("paceLine = %q", line)
	}
	if line := paceLine(&PaceEvent{Elapsed: 7 * time.Minute, Plan: true, Total: 7 * time.Minute}); line != "pace 7:00 · planning for time: 7:00 in all" {
		t.Errorf("paceLine = %q", line)
	}
	if line := paceLine(&PaceEvent{Elapsed: 20 * time.Minute, Pace: "faster", Why: "split it", Plan: true, Total: 48 * time.Minute, Planned: 31 * time.Minute}); line != "pace 20:00 · faster: split it · planning again: 48:00 in all, planned in 31:00" {
		t.Errorf("paceLine = %q", line)
	}
}
