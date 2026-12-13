package memjoin

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The tests of the checks gnosh runs on the world (checks.go,
// spec/DECISIONS.md item 437). Jae, 12 December 2026, of his chat on ai2:
// "how can we improve something about gnosh so this kind of stuff doesn't
// happen again?", and to the fix: "are you going to fix it".

// probesOfFile reads the newest record of the session's probes.
func (w *world) probesOfFile(path string) []probeRecord {
	w.t.Helper()
	var book probeBook
	for _, e := range w.session(path).Entries() {
		if e.Type == transcript.TypeMeta && e.Key == metaProbes {
			book = probeBook{}
			if err := json.Unmarshal([]byte(e.Value), &book); err != nil {
				w.t.Fatalf("the record of the checks does not read: %v\n%s", err, e.Value)
			}
		}
	}
	return book.Probes
}

// His case, the shape of it: a todo closed on the model's word while the
// world says otherwise. A check kept on the todo fails as it is kept; the
// model closes the todo without the work, and the todo is open again with
// the check's output; it does the work and closes it, and the check, now
// passing, guards it. Later the world changes back (on ai2, a deploy from
// an old copy took out what had been put live), and the round of guards
// at the next turn's end opens the todo again and tells the person.
func TestProbeHoldsATodoToTheWorld(t *testing.T) {
	w := newWorld(t,
		reply(memCall("c1", `mem.Todo("make the banner red").Push()`)),
		reply(memCall("c2", `mem.Probe("grep -q red banner.txt")`)),
		// Closed on its word, after work that does not do it.
		reply(call("c2b", "Bash", map[string]any{"command": "ls"})),
		reply(memCall("c3", `mem.Pop("the banner is red")`)),
		// Sent back by what the call returned: the work, then the close.
		reply(memCall("c4", `mem.Frame("make-banner-red").Push()`)),
		reply(call("c5", "Write", map[string]any{"file_path": "banner.txt", "content": "red\n"})),
		reply(memCall("c6", `mem.Pop("banner.txt says red")`)),
		says("The banner is red."),
		// The person's next message, after the banner went back to blue.
		says("Noted."),
	)
	w.script.onSide = inProgress
	var (
		mu     sync.Mutex
		rounds []func()
	)
	take := func() []func() {
		mu.Lock()
		defer mu.Unlock()
		out := rounds
		rounds = nil
		return out
	}
	w.tune = func(o *Options) {
		o.guardPause = time.Millisecond
		o.guard = func(round func()) {
			mu.Lock()
			rounds = append(rounds, round)
			mu.Unlock()
		}
	}
	clk := &askClock{now: time.Date(2026, 12, 12, 3, 0, 0, 0, time.Local)}
	f, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "make the banner red")
		// The round with this turn's end finds the check just run.
		take()
		clk.add(10 * time.Minute)
		if err := os.WriteFile(w.Path("banner.txt"), []byte("blue\n"), 0o644); err != nil {
			t.Error(err)
		}
		f.say(ctx, c, "thanks")
		ran := take()
		for _, round := range ran {
			round()
		}
		if len(ran) == 0 {
			t.Errorf("no round of guards came as the person's second turn ended")
		}
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	path := w.Sessions()[0]

	has(t, "the probe as it was kept", w.resultIn(path, `mem.Probe(`), "probe `probe", "fails now (exit 2: grep", "`make-banner-red` stays open in mem while it fails")
	has(t, "the close on the model's word", w.resultIn(path, `the banner is red\")`), "`make-banner-red` is open again: its probe `probe", "(`grep -q red banner.txt`) fails", "It is not done")
	hasNot(t, "the close after the work", w.resultIn(path, "banner.txt says red"), "is open again")

	has(t, "what the person was told", strings.Join(f.noticed(0), "\n"), "Broke after it was done: `make-banner-red` \"make the banner red\": its probe `probe", "fails now", "It is open again.")
	has(t, "mem's view of the todo", w.memShows("make-banner-red"), "[ ] `make-banner-red`", "the check found it not met: its probe `probe")
	for _, r := range w.probesOfFile(path) {
		if r.Guards || r.Passed {
			t.Errorf("the check after the banner went back: %+v, want failing and no longer guarding", r)
		}
	}
}

// A check only looks: one that writes a file is not run, and the model is
// told why.
func TestProbeThatWritesIsNotRun(t *testing.T) {
	w := newWorld(t,
		reply(memCall("c1", `mem.Todo("make the banner red").Push()`)),
		reply(memCall("c2", `mem.Probe("echo red > banner.txt")`)),
		says("Kept."),
	)
	w.script.onSide = inProgress
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "make the banner red")
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	has(t, "the probe that writes", w.resultIn(w.Sessions()[0], `mem.Probe(`), "gnosh will not run probe `probe", "a probe only looks, and this one writes ", "banner.txt")
	if _, err := os.Stat(w.Path("banner.txt")); err == nil {
		t.Errorf("the probe that writes ran: banner.txt is there")
	}
}
