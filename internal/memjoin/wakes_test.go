package memjoin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The tests of the work a woken turn is kept to (wakes.go, spec/DECISIONS.md
// item 436). Jae, 12 December 2026, of his chat on ai2: "i've asked ssh ai2
// multiple times to fix https://4skin.lol/gif/catalog but it's still not
// fixed", then "how can we improve something about gnosh so this kind of
// stuff doesn't happen again?", and to the fix: "are you going to fix it".

// untilGo is a command in the background that ends once the file go is in
// the project folder: the test says when its end wakes the session.
const untilGo = `until [ -e go ]; do sleep 0.05; done; echo new mail`

// waitRequests waits until the model has been asked n times, or fails.
func (w *world) waitRequests(n int) {
	w.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for len(w.script.requests()) < n {
		if time.Now().After(deadline) {
			w.t.Fatalf("the model was asked %d times, want %d", len(w.script.requests()), n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// resultIn is the text of the result of the last tool call whose
// arguments hold code, as the session's file at path keeps it. (The model
// server gives the calls ids of its own, so a call is found by what it
// ran.)
func (w *world) resultIn(path, code string) string {
	w.t.Helper()
	id := ""
	for _, e := range w.session(path).Entries() {
		for _, b := range e.Message.Blocks {
			switch {
			case b.Type == core.BlockToolUse && strings.Contains(string(b.Input), code):
				id = b.ID
			case b.Type == core.BlockToolResult && id != "" && b.ToolUseID == id:
				var parts []string
				for _, c := range b.Content {
					parts = append(parts, c.Text)
				}
				return strings.Join(parts, "\n")
			}
		}
	}
	w.t.Fatalf("the session's file keeps no result of a call that ran %q", code)
	return ""
}

// wakesOf reads the newest record of the session's triggers.
func (w *world) wakesOf(path string) wakeBook {
	w.t.Helper()
	var book wakeBook
	for _, e := range w.session(path).Entries() {
		if e.Type == transcript.TypeMeta && e.Key == metaWakes {
			book = wakeBook{}
			if err := json.Unmarshal([]byte(e.Value), &book); err != nil {
				w.t.Fatalf("the record of the triggers does not read: %v\n%s", err, e.Value)
			}
		}
	}
	return book
}

// inProgress answers every check of the person's asks with "in progress":
// nothing is sent back, and nothing closed.
func inProgress(kind string, r apptest.Request) *apptest.Reply {
	if kind == sideAsks {
		return verdicts(r, "in progress", "it waits on the watcher")
	}
	return nil
}

// His case, as it happened on ai2 at 05:42 UTC on 12 December 2026. The
// person's message was worked in a todo filed under an older plan, as the
// model there filed it, and a watcher was started from it. The turn the
// watcher's end woke closed that work, then followed the hint into the
// older plan and redid it. Now the woken turn is told what it is for, may
// close that work, is not hinted on to the older plan, and when it calls
// for the older plan's next todo mem refuses and the turn ends there. The
// person's next message is theirs: it is not fenced.
func TestWokenTurnIsKeptToTheWorkThatSetIt(t *testing.T) {
	w := newWorld(t,
		// The first message: a plan, entered.
		reply(memCall("c1", `mem.Todo("fix the video player", "read the player code").Push()`)),
		says("I stand in the plan."),
		// The second, typed inside it: its work filed under the plan, and
		// a watcher started from there.
		reply(memCall("c2", `mem.Todo("audit the inbox").Push()`)),
		reply(call("c3", "Bash", map[string]any{"command": untilGo, "description": "watch the inbox", "run_in_background": true})),
		says("The watcher runs."),
		// Woken by the watcher's end: it closes the inbox work...
		reply(memCall("c4", `mem.Pop("the inbox is audited")`)),
		// ...and goes on to the older plan, which mem refuses: the turn
		// ends there, and asks the model nothing more.
		reply(memCall("c5", `mem.Next()`)),
		// The person's next message: no fence.
		reply(memCall("c6", "print(\"on the person's word\")\nmem.Next()")),
		says("Reading the player code."),
	)
	w.script.onSide = inProgress
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "fix the video player")
		f.say(ctx, c, "audit the inbox, and watch it")
		w.Write("go", "")
		w.waitRequests(7)
		if err := c.Wait(ctx); err != nil {
			t.Errorf("waiting for the woken turn: %v", err)
		}
		f.say(ctx, c, "now read the player code")
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	path := w.Sessions()[0]

	reqs := w.script.requests()
	if len(reqs) != 9 {
		t.Fatalf("the model was asked %d times, want 9: twice for the first message, three times for the second, twice in the woken turn, twice for the third", len(reqs))
	}
	// What woke the turn, and what it is for.
	woken := lastUser(t, reqs[5])
	has(t, "the woken turn's prompt", woken, "A background command has ended: watch the inbox (job bg1)", "This turn was woken by background command bg", "which was set while you worked on `fix-video-player/", "the turn is for that work alone")
	// Its work closed, the hint does not send it on to the older plan.
	popped := w.resultIn(path, "the inbox is audited")
	has(t, "the pop of the inbox work", popped, "Stop here, and say in a line what is done: what comes next is other work")
	hasNot(t, "the pop of the inbox work", popped, "mem.Next(), if what you were asked")
	// The older plan's next todo: refused, nothing kept, and the turn ended.
	refused := w.resultIn(path, "mem.Next()")
	has(t, "the call for the older plan", refused, "not this turn's work: this turn was woken by background command bg", "` is outside it. Nothing of this call was kept, and the turn ends here")
	has(t, "what the person was told", strings.Join(f.noticed(0), "\n"), "reached for other work in mem; that work waits for your next message")
	// The person's word: the same Next goes through.
	has(t, "the person's turn", w.resultIn(path, "on the person's word"), "in `fix-video-player/")
	hasNot(t, "the person's turn", w.resultIn(path, "on the person's word"), "not this turn's work")
	hasNot(t, "the person's prompt", lastUser(t, reqs[7]), "This turn was woken by")

	// The session's file keeps what the watcher was set for.
	book := w.wakesOf(path)
	if len(book.Triggers) != 1 {
		t.Fatalf("the triggers kept: %v, want the watcher", book.Triggers)
	}
	for id, rec := range book.Triggers {
		if !strings.HasPrefix(id, "bg") || rec.Kind != "background command" || len(rec.Roots) != 2 || len(rec.Asks) != 1 || !strings.HasPrefix(rec.Roots[0], "fix-video-player/") || rec.Roots[1] != rec.Asks[0] {
			t.Errorf("the watcher %s was kept as %+v, want its todo and the message its turn served", id, rec)
		}
	}
}

// A watcher set while the model worked a plan it began for the person's
// message wakes a turn that may go on with that plan: the plan is the
// message's own work.
func TestWokenTurnGoesOnWithThePlanItsMessageBegan(t *testing.T) {
	w := newWorld(t,
		reply(memCall("c1", `mem.Todo("build the site", "write the page", "deploy it").Push()`)),
		reply(memCall("c2", `mem.Next()`)),
		reply(call("c3", "Bash", map[string]any{"command": untilGo, "description": "wait for the page", "run_in_background": true})),
		says("Waiting for the page."),
		reply(memCall("c4", `mem.Pop("the page is written")`)),
		reply(memCall("c5", "print(\"the page is done\")\nmem.Next()")),
		says("Deploying."),
	)
	w.script.onSide = inProgress
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "build the site")
		w.Write("go", "")
		w.waitRequests(7)
		if err := c.Wait(ctx); err != nil {
			t.Errorf("waiting for the woken turn: %v", err)
		}
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	path := w.Sessions()[0]
	has(t, "the pop of the page", w.resultIn(path, "the page is written"), "next: `build-site/")
	has(t, "the next todo of the plan", w.resultIn(path, "the page is done"), "in `build-site/")
	hasNot(t, "the next todo of the plan", w.resultIn(path, "the page is done"), "not this turn's work")
	if plans := w.wakesOf(path).Plans; len(plans) != 1 {
		t.Errorf("the plans kept: %v, want the site's, for the message", plans)
	}
}

// A turn woken by something gnosh kept no work for (set before this
// release, or lost with the session's file) may change no todo.
func TestWokenTurnOfAnUnknownTrigger(t *testing.T) {
	w := newWorld(t,
		reply(memCall("c1", `mem.Todo("fix the typo").Push()`)),
		says("I stand in the todo."),
		reply(memCall("c2", `mem.Pop("fixed")`)),
	)
	w.script.onSide = inProgress
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "fix the typo")
		if _, err := c.Submit(agent.Prompt{Hidden: true, Source: app.SourceTaskNotification, Trigger: "bg9", Text: "A background command ended: bg9 (watch the inbox)."}); err != nil {
			t.Errorf("the note: %v", err)
		}
		w.waitRequests(3)
		if err := c.Wait(ctx); err != nil {
			t.Errorf("waiting for the woken turn: %v", err)
		}
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	has(t, "the woken turn's prompt", lastUser(t, reqs[2]), "This turn was woken by background command or Monitor bg9, which was set before gnosh kept what work such things are for")
	has(t, "the pop", w.resultIn(w.Sessions()[0], "mem.Pop("), "which was set before gnosh kept what work it was set for, so it may change no todo, and `fix-typo` is outside it")
}

// What a stored result starts that may wake the session later, and how a
// line names it.
func TestTriggerOfAResult(t *testing.T) {
	for _, c := range []struct {
		tool string
		meta map[string]any
		id   string
		kind string
	}{
		{"Bash", map[string]any{"backgroundTaskId": "bg3"}, "bg3", "background command"},
		{"Monitor", map[string]any{"taskId": "bg4", "timeoutMs": 1000}, "bg4", "Monitor"},
		{"TaskCreate", map[string]any{"taskId": "7"}, "", ""},
		{"CronCreate", map[string]any{app.MetaCronTask: "02808fb4"}, "cron 02808fb4", "scheduled task"},
		{"Agent", map[string]any{"agentId": "a1", "status": "async_launched"}, "agent a1", "sub-agent"},
		{"Agent", map[string]any{"agentId": "a1", "status": "completed"}, "", ""},
		{"Bash", nil, "", ""},
	} {
		id, kind := triggerOf(agent.Entry{Kind: agent.EntryResult, ToolName: c.tool, Result: core.ToolResult{Meta: c.meta}})
		if id != c.id || kind != c.kind {
			t.Errorf("%s %v: %q %q, want %q %q", c.tool, c.meta, id, kind, c.id, c.kind)
		}
	}
	if id, _ := triggerOf(agent.Entry{Kind: agent.EntryResult, ToolName: "Bash", Result: core.ToolResult{IsError: true, Meta: map[string]any{"backgroundTaskId": "bg3"}}}); id != "" {
		t.Errorf("a failed call started %q", id)
	}
	for trigger, want := range map[string]string{"cron 02808fb4": "scheduled task 02808fb4", "agent a1": "sub-agent a1", "bg9": "background command or Monitor bg9"} {
		if got := triggerWhy("", trigger); got != want {
			t.Errorf("triggerWhy(%q) = %q, want %q", trigger, got, want)
		}
	}
	if got := triggerWhy("Monitor", "bg37"); got != "Monitor bg37" {
		t.Errorf("triggerWhy = %q", got)
	}
}

// A scheduled task the model made, as ai2's inbox check was, runs as a turn
// kept to the work its turn served: an older plan, filed for another
// message, is not its to start.
func TestScheduledTaskTurnIsKeptToTheWorkThatSetIt(t *testing.T) {
	w := newWorld(t,
		// The first message: a plan, filed.
		reply(memCall("c1", `mem.Todo("fix the video player", "read the player code")`)),
		says("Filed."),
		// The second: its own todo, entered, and a check of it scheduled.
		reply(memCall("c2", `mem.Todo("audit the inbox").Push()`)),
		reply(call("c3", "CronCreate", map[string]any{"cron": "* * * * *", "prompt": "check the inbox", "recurring": false})),
		says("Scheduled."),
		// The task's turn goes for the older plan.
		reply(memCall("c4", `mem.Frame("fix-video-player").Push()`)),
	)
	w.script.onSide = inProgress
	clk := &askClock{now: time.Date(2026, 12, 12, 2, 0, 30, 0, time.Local)}
	_, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "fix the video player later")
		f.say(ctx, c, "audit the inbox, and check it every minute")
		clk.add(time.Minute)
		w.waitRequests(6)
		if err := c.Wait(ctx); err != nil {
			t.Errorf("waiting for the task's turn: %v", err)
		}
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	if len(reqs) != 6 {
		t.Fatalf("the model was asked %d times, want 6", len(reqs))
	}
	has(t, "the task's prompt", lastUser(t, reqs[5]), "check the inbox", "This turn was woken by scheduled task ", "which was set while you worked on `audit-inbox`")
	has(t, "the push of the older plan", w.resultIn(w.Sessions()[0], `fix-video-player\").Push()`), "not this turn's work: this turn was woken by scheduled task ", "`fix-video-player` is outside it")
}
