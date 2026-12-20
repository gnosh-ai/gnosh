package memjoin

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The tests of the person's asides (aside.go, spec/DECISIONS.md item 465).
// Jae, 19 December 2026: "when i ask irrelevant questions, shouldn't that
// be in a new frame context that gets popped (with no result) at least when
// i continue with the previous task?"

// What the tests type and the scripted model answers.
const (
	asideWork     = "rename the greeting to hi"
	asideQuestion = "by the way, what is the tallest mountain in Africa?"
	asideAnswer   = "Kilimanjaro, at 5,895 metres."
	asideMore     = "and in feet?"
	asideMoreSaid = "About 19,341 feet."
	asideBack     = "ok, go on with the rename"
	asideStand    = "I stand in the first todo."
	asideLeftLine = "left the model's context as the work goes on"
)

// asidePlan is the model's work on the first message: a plan, entered.
func asidePlan() []apptest.Reply {
	return []apptest.Reply{
		reply(memCall("c1", `mem.Todo("rename the greeting", "change hello to hi in greet.txt").Push()`)),
		reply(memCall("c2", `mem.Next()`)),
		says(asideStand),
	}
}

// asideSides answers the two checks of an aside: every exchange is beside
// the work, and a message leaves the side question unless it is one of
// goesOn.
func asideSides(goesOn ...string) func(kind string, r apptest.Request) *apptest.Reply {
	return func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideAside:
			return &apptest.Reply{Text: `{"beside": true, "why": "it is about a mountain"}`}
		case sideNext:
			_, next, _ := strings.Cut(lastUserOf(r), "The new message:")
			for _, g := range goesOn {
				if strings.Contains(next, g) {
					return &apptest.Reply{Text: `{"goes_on": true}`}
				}
			}
			return &apptest.Reply{Text: "```json\n{\"goes_on\": false}\n```"}
		}
		return nil
	}
}

// asideSidesOf answers the two checks of an aside as asideSides does, but
// for this: only an exchange that holds words is beside the work.
func asideSidesOf(words string, goesOn ...string) func(kind string, r apptest.Request) *apptest.Reply {
	all := asideSides(goesOn...)
	return func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAside && !strings.Contains(lastUserOf(r), words) {
			return &apptest.Reply{Text: `{"beside": false}`}
		}
		return all(kind, r)
	}
}

// lastUserOf is the last user message of a request.
func lastUserOf(r apptest.Request) string {
	out := ""
	for _, m := range r.Messages() {
		if m["role"] == "user" {
			out = apptest.Text(m)
		}
	}
	return out
}

// asideChecks counts the checks of whether an exchange is beside the work
// that were shown the words.
func (w *world) asideChecks(words string) int {
	n := 0
	for _, r := range w.script.sides(sideAside) {
		if strings.Contains(lastUserOf(r), words) {
			n++
		}
	}
	return n
}

// asideEntries returns the aside entries of the session's file at path.
func (w *world) asideEntries(path string) []transcript.Entry {
	var out []transcript.Entry
	for _, e := range w.session(path).Entries() {
		if e.Type == transcript.TypeFrame && e.Op == transcript.OpAside {
			out = append(out, e)
		}
	}
	return out
}

// asideOpen reads the newest record of an open aside in the session's file
// at path: "" when none is open.
func (w *world) asideOpen(path string) string {
	value := ""
	for _, e := range w.session(path).Entries() {
		if e.Type == transcript.TypeMeta && e.Key == metaAside {
			value = e.Value
		}
	}
	return value
}

// A question beside the work, typed in the middle of it, is answered, and
// stays in the model's view until the person goes back to the work: then
// the question and its answer leave it, the request that follows reads as
// if they had never been, and the person is told. The view up to the
// question is the same before and after, which is what lets a model server
// keep what it read.
func TestSideQuestionLeavesTheViewWhenThePersonGoesBackToTheWork(t *testing.T) {
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		reply(call("c3", "Write", map[string]any{"file_path": "greet.txt", "content": "hi\n"})),
		says("greet.txt says hi."),
	)...)
	w.script.onSide = asideSides()
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	reqs := w.script.requests()
	if len(reqs) != 6 {
		t.Fatalf("the session made %d requests, want 6", len(reqs))
	}
	// The question's own request holds it, inside the todo.
	asked := messagesOf(reqs[3])
	has(t, "the side question's prompt", asked[len(asked)-1].text, asideQuestion, "You are in `rename-greeting/")
	// The request after it holds neither the question nor the answer, and
	// goes on from the reply the question came after.
	back := messagesOf(reqs[4])
	hasNot(t, "the request that goes back to the work", conversation(reqs[4]), "tallest mountain", "Kilimanjaro")
	has(t, "its prompt", back[len(back)-1].text, asideBack, "You are in `rename-greeting/")
	if n := len(back); n < 2 || back[n-2].role != "assistant" || !strings.Contains(back[n-2].text, asideStand) {
		t.Errorf("the prompt does not follow the reply the question came after:\n%s", conversation(reqs[4]))
	}
	// The view up to the question is the view up to the prompt after it.
	if before, after := asked[:len(asked)-1], back[:len(back)-1]; len(before) != len(after) {
		t.Errorf("the view before the question has %d messages and after it %d", len(before), len(after))
	} else {
		for i := range before {
			if !reflect.DeepEqual(before[i], after[i]) {
				t.Errorf("message %d of the view changed with the cut:\n%v\n%v", i, before[i], after[i])
			}
		}
	}

	// One check asked whether the exchange is beside the work, and was
	// shown the todo and the exchange; one asked whether the next message
	// leaves it.
	if a, n := w.asideChecks(asideQuestion), w.script.sides(sideNext); a != 1 || len(n) != 1 {
		t.Fatalf("the aside was checked %d times and the next message %d times, want once each", a, len(n))
	}
	has(t, "what the first check was shown", lastUserOf(w.script.sides(sideAside)[0]), "The work in hand:", "- the todo `rename-greeting", asideQuestion, asideAnswer)
	has(t, "what the second check was shown", lastUserOf(w.script.sides(sideNext)[0]), asideQuestion, asideAnswer, "The new message:", asideBack)

	// The session's file has the cut, from the question's entry on; nothing
	// is open any more; and the person is told what left.
	path := w.Sessions()[0]
	cuts := w.asideEntries(path)
	if len(cuts) != 1 || cuts[0].Anchor == "" || !strings.Contains(cuts[0].Label, "tallest mountain") {
		t.Fatalf("the aside entries of the session's file: %+v", cuts)
	}
	if open := w.asideOpen(path); open != "" {
		t.Errorf("an aside is still open in the session's record: %s", open)
	}
	told := strings.Join(f.noticed(0), "\n")
	has(t, "what the person was told", told, "Your side question \""+asideQuestion+"\"", asideLeftLine, "You still see them")
	// The stack is as it was: the work went on in the todo.
	if stack := w.session(path).Stack(); len(stack) == 0 || !strings.HasPrefix(stack[len(stack)-1].ID, "rename-greeting/") {
		t.Errorf("the session stands in %+v after the cut", stack)
	}
	if got := w.Read("greet.txt"); got != "hi\n" {
		t.Errorf("greet.txt = %q", got)
	}
}

// A message that goes on with the side question leaves it where it is, and
// its own exchange, found beside the work too, is part of the aside; the
// whole of it leaves when the person goes back to the work.
func TestSideQuestionStaysWhileThePersonGoesOnWithIt(t *testing.T) {
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says(asideMoreSaid),
		says("Going on with the rename."),
	)...)
	w.script.onSide = asideSides(asideMore)
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		f.say(ctx, c, asideMore)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	reqs := w.script.requests()
	if len(reqs) != 6 {
		t.Fatalf("the session made %d requests, want 6", len(reqs))
	}
	has(t, "the request of the message that goes on with it", conversation(reqs[4]), asideQuestion, asideAnswer, asideMore)
	hasNot(t, "the request that goes back to the work", conversation(reqs[5]), "tallest mountain", "Kilimanjaro", asideMore, "19,341")
	has(t, "the request that goes back to the work", conversation(reqs[5]), asideStand, asideBack)
	// The exchange that went on with it was asked about as the first was,
	// and shown with the question it follows.
	more := 0
	for _, r := range w.script.sides(sideAside) {
		if shown := lastUserOf(r); strings.Contains(shown, asideMoreSaid) {
			more++
			has(t, "what the check of the exchange that went on was shown", shown, asideQuestion, asideMore)
		}
	}
	if n := w.script.sides(sideNext); more != 1 || len(n) != 2 {
		t.Errorf("the exchange that went on with the aside was asked about %d times, and a next message %d times, want 1 and 2", more, len(n))
	}
	// The second look at a next message is shown how the aside began and
	// where it stood last.
	has(t, "what the last check was shown", lastUserOf(w.script.sides(sideNext)[1]), asideQuestion, asideMore, asideMoreSaid, asideBack)
	if cuts := w.asideEntries(w.Sessions()[0]); len(cuts) != 1 {
		t.Errorf("the session's file has %d aside entries, want the one cut of the whole aside", len(cuts))
	}
}

// A message that goes on with the side question, or that a check in doubt
// takes to, and whose own exchange is not beside the work, lets the whole
// aside go uncut: what it said stays in the model's view, and so does the
// side question before it, which could only have been cut with it.
func TestFollowUpThatIsNotBesideTheWorkLetsTheSideQuestionGo(t *testing.T) {
	const remember = "ha, ok. remember that the deploy key is on the build box"
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says("Noted."),
		says("Going on with the rename."),
	)...)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideAside:
			// Only the question about the mountain, by itself, is beside the
			// work.
			if shown := lastUserOf(r); strings.Contains(shown, "deploy key") || !strings.Contains(shown, asideQuestion) {
				return &apptest.Reply{Text: `{"beside": false}`}
			}
			return &apptest.Reply{Text: `{"beside": true}`}
		case sideNext:
			// In doubt, a message goes on with the side question.
			return &apptest.Reply{Text: `{"goes_on": true}`}
		}
		return nil
	}
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		f.say(ctx, c, remember)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	has(t, "the last request", conversation(reqs[len(reqs)-1]), asideQuestion, asideAnswer, remember, "Noted.", asideBack)
	path := w.Sessions()[0]
	if cuts := w.asideEntries(path); len(cuts) != 0 {
		t.Errorf("the session's file has an aside entry: %+v", cuts)
	}
	if open := w.asideOpen(path); open != "" {
		t.Errorf("an aside is still open in the session's record: %s", open)
	}
	// The last message found no aside open: nothing was asked about it.
	if n := w.script.sides(sideNext); len(n) != 1 {
		t.Errorf("a next message was checked %d times, want once, for the message that went on", len(n))
	}
	hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), asideLeftLine)
}

// A prompt gnosh writes itself is the work going on: the side question
// leaves the view before it goes out, and no check is asked.
func TestSideQuestionLeavesTheViewBeforeGnoshsOwnPrompt(t *testing.T) {
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says("Nothing more to do here."),
	)...)
	w.script.onSide = asideSides()
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		if _, err := c.Submit(agent.Prompt{Hidden: true, Own: true, Source: app.SourceAway, Text: "The user is away: take the next step of the work."}); err != nil {
			t.Errorf("the session's own prompt could not be sent: %v", err)
		}
		if err := c.Wait(ctx); err != nil {
			t.Errorf("waiting for the session's own turn: %v", err)
		}
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	reqs := w.script.requests()
	if len(reqs) != 5 {
		t.Fatalf("the session made %d requests, want 5", len(reqs))
	}
	hasNot(t, "the request of the session's own work", conversation(reqs[4]), "tallest mountain", "Kilimanjaro")
	has(t, "the request of the session's own work", conversation(reqs[4]), asideStand, "The user is away")
	if n := w.script.sides(sideNext); len(n) != 0 {
		t.Errorf("a prompt of gnosh's own was checked %d times: it always leaves the aside", len(n))
	}
	has(t, "what the person was told", strings.Join(f.noticed(0), "\n"), asideLeftLine)
}

// A session that is started again between the side question and the next
// message still takes the question out: the open aside is in its file.
func TestSideQuestionIsStillOpenAfterARestart(t *testing.T) {
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says("Going on with the rename."),
	)...)
	w.script.onSide = asideSides()
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	path := w.Sessions()[0]
	var open struct {
		From  string   `json:"from"`
		Asked []string `json:"asked"`
	}
	if err := json.Unmarshal([]byte(w.asideOpen(path)), &open); err != nil || open.From == "" || len(open.Asked) != 1 || open.Asked[0] != asideQuestion {
		t.Fatalf("the open aside in the session's record: %q (%v)", w.asideOpen(path), err)
	}
	if cuts := w.asideEntries(path); len(cuts) != 0 {
		t.Fatalf("the aside was cut before the work went on: %+v", cuts)
	}

	_, res = w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y", "-c")
	res.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	last := reqs[len(reqs)-1]
	hasNot(t, "the request after the restart", conversation(last), "tallest mountain", "Kilimanjaro")
	has(t, "the request after the restart", conversation(last), asideStand, asideBack)
	if cuts := w.asideEntries(path); len(cuts) != 1 || cuts[0].Anchor != open.From {
		t.Errorf("the aside entries after the restart: %+v, want one from %s", cuts, open.From)
	}
}

// What is not an aside stays in the view, whatever a check might say of it.
func TestWhatIsNotASideQuestionStays(t *testing.T) {
	tests := []struct {
		name string
		// plan says whether work is in hand before the exchange; replies
		// are the model's to the second and third message.
		plan    bool
		second  string
		replies []apptest.Reply
		side    func(kind string, r apptest.Request) *apptest.Reply
		// checks is how many times the exchange is asked about.
		checks int
	}{
		{
			name: "an exchange the check does not call beside the work",
			plan: true, second: "is the greeting file still called greet.txt?",
			replies: []apptest.Reply{says("Yes, greet.txt."), says("Going on.")},
			side: func(kind string, r apptest.Request) *apptest.Reply {
				if kind == sideAside {
					return &apptest.Reply{Text: `{"beside": false, "why": "it asks about the work's own file"}`}
				}
				return nil
			},
			checks: 1,
		},
		{
			name: "an answer the check cannot be read from",
			plan: true, second: asideQuestion,
			replies: []apptest.Reply{says(asideAnswer), says("Going on.")},
			side: func(kind string, r apptest.Request) *apptest.Reply {
				if kind == sideAside {
					return &apptest.Reply{Text: `It is beside the work, yes: "beside" is "true".`}
				}
				return nil
			},
			checks: 1,
		},
		{
			name: "a turn in which a call changed something",
			plan: true, second: "what does greet.txt say right now?",
			replies: []apptest.Reply{
				reply(call("c3", "Read", map[string]any{"file_path": "greet.txt"}), call("c4", "Write", map[string]any{"file_path": "seen.txt", "content": "hello\n"})),
				says("It says hello."), says("Going on."),
			},
			side: asideSides(),
		},
		{
			name: "a turn in which a call on mem kept something",
			plan: true, second: "what does greet.txt say right now?",
			replies: []apptest.Reply{
				reply(memCall("c3", `mem.Think("greet.txt says hello")`)),
				says("It says hello."), says("Going on."),
			},
			side: asideSides(),
		},
		{
			name: "a message that was not found answered",
			plan: true, second: "also add a line that says bye",
			replies: []apptest.Reply{says("I will add it later."), says("Going on.")},
			side: func(kind string, r apptest.Request) *apptest.Reply {
				if kind == sideAsks && strings.Contains(lastUserOf(r), "also add a line") {
					return verdictsWaiting(r, "in progress", "it waits on the user's go", "user")
				}
				return asideSides()(kind, r)
			},
		},
		{
			name:    "a question with no work in hand: the conversation is the work",
			second:  asideQuestion,
			replies: []apptest.Reply{says(asideAnswer), says("You are welcome.")},
			side:    asideSides(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var replies []apptest.Reply
			first := "hello there"
			if tt.plan {
				replies, first = asidePlan(), asideWork
			} else {
				replies = []apptest.Reply{says("Hello.")}
			}
			w := newWorld(t, append(replies, tt.replies...)...)
			w.Write("greet.txt", "hello\n")
			w.script.onSide = tt.side
			f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
				f.say(ctx, c, first)
				f.say(ctx, c, tt.second)
				f.say(ctx, c, asideBack)
				c.Quit("prompt_input_exit")
				return 0
			}, "-y")
			res.wantCode(t, 0)
			w.script.done()
			reqs := w.script.requests()
			has(t, "the last request", conversation(reqs[len(reqs)-1]), tt.second, asideBack)
			if cuts := w.asideEntries(w.Sessions()[0]); len(cuts) != 0 {
				t.Errorf("the session's file has an aside entry: %+v", cuts)
			}
			if a := w.asideChecks(tt.second); a != tt.checks {
				t.Errorf("the exchange was asked about %d times, want %d", a, tt.checks)
			}
			if n := w.script.sides(sideNext); len(n) != 0 {
				t.Errorf("a next message was checked %d times with no aside open", len(n))
			}
			hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), asideLeftLine)
		})
	}
}

// What the loop stores in a turn says whether the turn is an exchange of
// words between the person and the model and nothing else: a line gnosh
// told the model once would leave with the aside, so a turn that holds one
// is none.
func TestAsideTurnOfWordsAlone(t *testing.T) {
	typed := agent.Entry{Kind: agent.EntryPrompt, Turn: "t1"}
	written := []transcript.Entry{{UUID: "u1"}}
	tests := []struct {
		name    string
		entries []agent.Entry
		plain   bool
		// looks says the gate found the turn's calls only to look, and kept
		// names a call on mem that changed something.
		looks bool
		kept  string
	}{
		{"a message, its lines and a reply", []agent.Entry{
			typed,
			{Kind: agent.EntryNote, Turn: "t1", Source: srcMemLine},
			{Kind: agent.EntryNote, Turn: "t1", Source: srcFrameLine},
			{Kind: agent.EntryNote, Turn: "t1", Source: srcRecall},
			{Kind: agent.EntryAssistant, Turn: "t1", Message: core.AssistantText("an answer")},
			{Kind: agent.EntryNotice, Turn: "t1"},
			{Kind: agent.EntryTurn, Turn: "t1"},
		}, true, false, ""},
		{"a line gnosh tells once", []agent.Entry{typed, {Kind: agent.EntryNote, Turn: "t1", Source: "inbox"}}, false, false, ""},
		{"what mem changed elsewhere", []agent.Entry{typed, {Kind: agent.EntryNote, Turn: "t1", Source: srcDigest}}, false, false, ""},
		{"a line told before the message", []agent.Entry{{Kind: agent.EntryNote, Turn: "t1", Source: "inbox"}, typed}, false, false, ""},
		{"a prompt of gnosh's own", []agent.Entry{typed, {Kind: agent.EntryPrompt, Turn: "t1", Hidden: true, Source: "driver:mem-asks"}}, false, false, ""},
		{"a timer's prompt", []agent.Entry{{Kind: agent.EntryPrompt, Turn: "t1", Source: "cron"}}, false, false, ""},
		{"a call that did not only look", []agent.Entry{typed, {Kind: agent.EntryResult, Turn: "t1", ToolName: "Write", ToolUseID: "c1"}}, false, false, ""},
		{"a call that only looked", []agent.Entry{typed, {Kind: agent.EntryResult, Turn: "t1", ToolName: "Read", ToolUseID: "c1"}}, true, true, ""},
		{"a call that only looked, and one that did not answer", []agent.Entry{typed, {Kind: agent.EntryResult, Turn: "t1", ToolName: "Read", ToolUseID: "c1", Interrupted: true}}, false, true, ""},
		{"a call that was refused", []agent.Entry{typed, {Kind: agent.EntryResult, Turn: "t1", ToolName: "Read", ToolUseID: "c1", Denied: true}}, false, true, ""},
		{"a command that only looked, and moved the shell", []agent.Entry{typed, {Kind: agent.EntryResult, Turn: "t1", ToolName: "Bash", ToolUseID: "c1", Result: core.ToolResult{Cwd: "/tmp/elsewhere"}}}, false, true, ""},
		{"a call on mem that kept nothing", []agent.Entry{typed, {Kind: agent.EntryResult, Turn: "t1", ToolName: gnovmtools.RunToolName, ToolUseID: "c1"}}, true, false, ""},
		{"a call on mem that kept something", []agent.Entry{typed, {Kind: agent.EntryResult, Turn: "t1", ToolName: gnovmtools.RunToolName, ToolUseID: "c1"}}, false, false, "c1"},
		{"a call on mem that failed", []agent.Entry{typed, {Kind: agent.EntryResult, Turn: "t1", ToolName: gnovmtools.RunToolName, ToolUseID: "c1", Result: core.ErrorResult("refused")}}, false, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			j := &join{main: true, s: &app.Session{Looked: func(string) ([]string, bool) { return nil, tt.looks }}}
			if tt.kept != "" {
				j.onKept(context.Background(), "", tt.kept)
			}
			for _, e := range tt.entries {
				j.asideStored(e, written)
			}
			if j.aside.plain != tt.plain || j.aside.first != "u1" || j.aside.turn != "t1" {
				t.Errorf("plain = %v, first = %q, turn = %q; want plain %v from u1 of t1", j.aside.plain, j.aside.first, j.aside.turn, tt.plain)
			}
		})
	}
	// The next turn starts over.
	j := &join{main: true}
	j.asideStored(agent.Entry{Kind: agent.EntryResult, Turn: "t1"}, written)
	j.asideStored(agent.Entry{Kind: agent.EntryPrompt, Turn: "t2"}, []transcript.Entry{{UUID: "u9"}})
	if !j.aside.plain || j.aside.first != "u9" {
		t.Errorf("a new turn did not start over: plain = %v, first = %q", j.aside.plain, j.aside.first)
	}
}

// A !command the person runs after a side question may be about it: its
// output goes to the model with the question still in view, and nothing is
// cut. The turn it starts is not words alone, so the aside is let go.
func TestSideQuestionStaysWhenThePersonRunsACommandAfterIt(t *testing.T) {
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says("It printed 19341."),
		says("Going on with the rename."),
	)...)
	w.script.onSide = asideSidesOf(asideQuestion)
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		if err := c.Shell("echo 19341"); err != nil {
			t.Errorf("the person's own command: %v", err)
		}
		w.waitRequests(5)
		if err := c.Wait(ctx); err != nil {
			t.Errorf("waiting for the turn of the command's output: %v", err)
		}
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	reqs := w.script.requests()
	if len(reqs) != 6 {
		t.Fatalf("the session made %d requests, want 6", len(reqs))
	}
	has(t, "the request of the command's output", conversation(reqs[4]), asideQuestion, asideAnswer)
	has(t, "the request of the command's output", lastUserOf(reqs[4]), "19341")
	has(t, "the request that goes back to the work", conversation(reqs[5]), asideQuestion, asideAnswer, "It printed 19341.")
	has(t, "the request that goes back to the work", lastUserOf(reqs[5]), asideBack)
	path := w.Sessions()[0]
	if cuts := w.asideEntries(path); len(cuts) != 0 {
		t.Errorf("the session's file has an aside entry: %+v", cuts)
	}
	if open := w.asideOpen(path); open != "" {
		t.Errorf("an aside is still open in the session's record: %s", open)
	}
	if n := w.script.sides(sideNext); len(n) != 0 {
		t.Errorf("a next message was checked %d times: the command's output is asked about by nobody, and no aside was open after it", len(n))
	}
	hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), asideLeftLine)
}

// The output of a !command that the model is not asked about is written
// into the conversation between two turns, after the side question. A cut
// at the next prompt would take it along, so the aside is let go.
func TestSideQuestionStaysWhenSomethingIsWrittenAfterIt(t *testing.T) {
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says("Going on with the rename."),
	)...)
	w.Settings(`{"options": {"respondToBashCommands": false}}`)
	w.script.onSide = asideSidesOf(asideQuestion)
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		path := w.Sessions()[0]
		if w.asideOpen(path) == "" {
			t.Errorf("no aside is open after the side question")
		}
		if err := c.Shell("echo 19341"); err != nil {
			t.Errorf("the person's own command: %v", err)
		}
		for deadline := time.Now().Add(20 * time.Second); w.asideOpen(path) != ""; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Errorf("the aside is still open after the command's output was written into the conversation")
				break
			}
		}
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	reqs := w.script.requests()
	has(t, "the request that goes back to the work", conversation(reqs[len(reqs)-1]), asideQuestion, asideAnswer)
	has(t, "the request that goes back to the work", lastUserOf(reqs[len(reqs)-1]), "19341", asideBack)
	if cuts := w.asideEntries(w.Sessions()[0]); len(cuts) != 0 {
		t.Errorf("the session's file has an aside entry: %+v", cuts)
	}
	if n := w.script.sides(sideNext); len(n) != 0 {
		t.Errorf("a next message was checked %d times, with no aside open", len(n))
	}
	hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), asideLeftLine)
}

// Two prompts that start a turn together, of which the person's goes on
// with the side question: nothing is cut, whichever of them stands first,
// and nothing is asked. (Both arrived while the check of the side question's
// turn ran, and waited for it.)
func TestSideQuestionStaysWhenSeveralPromptsStartATurn(t *testing.T) {
	for _, first := range []string{"the person's", "gnosh's own"} {
		t.Run(first+" first", func(t *testing.T) {
			w := newWorld(t, append(asidePlan(),
				says(asideAnswer),
				says(asideMoreSaid),
			)...)
			var controls app.SessionControls
			var once sync.Once
			beside := asideSides(asideMore)
			w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
				if kind == sideAside {
					once.Do(func() {
						typed := agent.Prompt{Text: asideMore}
						own := agent.Prompt{Hidden: true, Own: true, Source: app.SourceAway, Text: "The user is away: take the next step of the work."}
						order := []agent.Prompt{typed, own}
						if first != "the person's" {
							order = []agent.Prompt{own, typed}
						}
						for _, p := range order {
							if _, err := controls.Submit(p); err != nil {
								t.Errorf("a prompt could not be sent while the check ran: %v", err)
							}
						}
						// Both stand in line before the check answers, so that
						// they start the next turn together: prompts are let in
						// one after the other, and the first could start alone
						// (TestSideQuestionStaysWhileThePersonsMessageIsLetIn).
						for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
							q := controls.Queued()
							in := len(q) == 2
							for _, p := range q {
								in = in && !p.Checking
							}
							if in {
								break
							}
							if time.Now().After(deadline) {
								t.Errorf("the two prompts do not both stand in line: %+v", q)
								break
							}
						}
					})
				}
				return beside(kind, r)
			}
			f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
				controls = c
				f.say(ctx, c, asideWork)
				f.say(ctx, c, asideQuestion)
				w.waitRequests(5)
				if err := c.Wait(ctx); err != nil {
					t.Errorf("waiting for the turn of the two prompts: %v", err)
				}
				c.Quit("prompt_input_exit")
				return 0
			}, "-y")
			res.wantCode(t, 0)
			w.script.done()

			reqs := w.script.requests()
			if len(reqs) != 5 {
				t.Fatalf("the session made %d requests, want 5", len(reqs))
			}
			has(t, "the request of the two prompts", conversation(reqs[4]), asideQuestion, asideAnswer)
			has(t, "the request of the two prompts", lastUserOf(reqs[4]), asideMore, "The user is away")
			if cuts := w.asideEntries(w.Sessions()[0]); len(cuts) != 0 {
				t.Errorf("the session's file has an aside entry: %+v", cuts)
			}
			if n := w.script.sides(sideNext); len(n) != 0 {
				t.Errorf("a next message was checked %d times: with several prompts at once nothing is asked", len(n))
			}
			hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), asideLeftLine)
		})
	}
}

// A conversation taken back to before the message that cut a side question
// has the question in the model's view again, and open: the cut was part
// of what that message did.
func TestRewindToBeforeTheCutBringsTheSideQuestionBack(t *testing.T) {
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says("Going on with the rename."),
		says(asideMoreSaid),
	)...)
	w.script.onSide = asideSides(asideMore)
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		f.say(ctx, c, asideBack)
		path := w.Sessions()[0]
		if cuts := w.asideEntries(path); len(cuts) != 1 {
			t.Errorf("the session's file has %d aside entries after the message that goes back to the work, want 1", len(cuts))
		}
		point := ""
		for _, p := range c.RewindPoints() {
			if p.Text == asideBack {
				point = p.ID
			}
		}
		if _, err := c.Rewind(ctx, point); err != nil {
			t.Errorf("the rewind to before %q: %v", asideBack, err)
			return 1
		}
		f.say(ctx, c, asideMore)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	reqs := w.script.requests()
	last := conversation(reqs[len(reqs)-1])
	has(t, "the request after the rewind", last, asideStand, asideQuestion, asideAnswer, asideMore)
	hasNot(t, "the request after the rewind", last, asideBack, "Going on with the rename.")
	// The aside is open again: the message typed after the rewind was put
	// to the check, as one typed after a side question is, and went on
	// with it.
	next := w.script.sides(sideNext)
	if len(next) != 2 {
		t.Fatalf("a next message was checked %d times, want 2: the one that cut, and the one after the rewind", len(next))
	}
	has(t, "what the check after the rewind was shown", lastUserOf(next[1]), asideQuestion, asideAnswer, asideMore)
	// Whether it is still open after that turn hangs on what else went out
	// with the message: a session opened again is told once what mem
	// holds, when mem changed after the point gone back to, and a turn
	// that holds such a line is no aside, so it is let go, uncut. Open,
	// it holds both messages; and nothing was cut a second time either
	// way.
	path := w.Sessions()[0]
	if raw := w.asideOpen(path); raw != "" {
		var open struct {
			Asked []string `json:"asked"`
		}
		if err := json.Unmarshal([]byte(raw), &open); err != nil || !reflect.DeepEqual(open.Asked, []string{asideQuestion, asideMore}) {
			t.Errorf("the open aside after the rewind and the message that goes on: %q (%v)", raw, err)
		}
	}
	if cuts := w.asideEntries(path); len(cuts) != 1 {
		t.Errorf("the session's file has %d aside entries, want the one cut that the rewind took back", len(cuts))
	}
}

// A prompt of gnosh's own that starts a turn alone while a message of the
// person's is still being let in does not cut: the message joins that
// turn or follows it, and may go on with the side question. (Prompts are
// let in one after the other, each through the checks a prompt goes
// through, so two sent together can start two turns. Here a hook makes
// the person's message slow to let in.)
func TestSideQuestionStaysWhileThePersonsMessageIsLetIn(t *testing.T) {
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says("Nothing more to do here."),
		says(asideMoreSaid),
	)...)
	w.Hook("UserPromptSubmit", "", w.Script(w.Home+"/hooks/slow.sh", "sleep 0.4"))
	var controls app.SessionControls
	var once sync.Once
	beside := asideSidesOf(asideQuestion)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAside {
			once.Do(func() {
				for _, p := range []agent.Prompt{
					{Hidden: true, Own: true, Source: app.SourceAway, Text: "The user is away: take the next step of the work."},
					{Text: asideMore},
				} {
					if _, err := controls.Submit(p); err != nil {
						t.Errorf("a prompt could not be sent while the check ran: %v", err)
					}
				}
			})
		}
		return beside(kind, r)
	}
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		controls = c
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		w.waitRequests(6)
		if err := c.Wait(ctx); err != nil {
			t.Errorf("waiting for the two prompts: %v", err)
		}
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	reqs := w.script.requests()
	if len(reqs) != 6 {
		t.Fatalf("the session made %d requests, want 6", len(reqs))
	}
	has(t, "the request of gnosh's own prompt", conversation(reqs[4]), asideQuestion, asideAnswer)
	has(t, "the request of gnosh's own prompt", lastUserOf(reqs[4]), "The user is away")
	has(t, "the request of the person's message", conversation(reqs[5]), asideQuestion, asideAnswer)
	has(t, "the request of the person's message", lastUserOf(reqs[5]), asideMore)
	if cuts := w.asideEntries(w.Sessions()[0]); len(cuts) != 0 {
		t.Errorf("the session's file has an aside entry: %+v", cuts)
	}
	hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), asideLeftLine)
}

// Which prompts are gnosh's own, the work going on: those cut an open
// aside with nothing asked. A hidden prompt the person caused does not.
func TestWhichPromptsAreGnoshsOwn(t *testing.T) {
	for _, c := range []struct {
		p    agent.Prompt
		want bool
	}{
		{agent.Prompt{Hidden: true, Own: true, Source: app.SourceAway}, true},
		{agent.Prompt{Hidden: true, Source: app.SourceTaskNotification, Trigger: "bg37"}, true},
		{agent.Prompt{Hidden: true, Source: "monitor", Trigger: "bg4"}, true},
		{agent.Prompt{Source: "cron"}, true},
		{agent.Prompt{Hidden: true, Own: true, Source: "loop"}, true},
		{agent.Prompt{Source: "loop"}, true},
		{agent.Prompt{Hidden: true, Source: "shell"}, false},
		{agent.Prompt{Hidden: true, Source: "skill"}, false},
		{agent.Prompt{Hidden: true, Source: "mcp-prompt"}, false},
		{agent.Prompt{Text: "typed"}, false},
	} {
		if got := asideOwn(c.p); got != c.want {
			t.Errorf("asideOwn(%+v) = %v, want %v", c.p, got, c.want)
		}
	}
}

// A side question the agent answers after looking something up is a side
// question still: a file read and a look into mem change nothing, so the
// work knows as much after them as before. The check is shown what was
// looked at, the person is told as the exchange is found, and when they go
// back to the work the question, the calls, what they returned and the
// answer all leave the model's view. (Jae, 20 December 2026: "i asked
// [it] why it's idling, and i don't think it's doing it in a new frame
// context ... it should, right?" A model that is told to look into mem
// before it answers calls a tool for nearly every question.)
func TestSideQuestionAnsweredAfterALookLeavesTheView(t *testing.T) {
	const question = "what does facts.txt say?"
	w := newWorld(t, append(asidePlan(),
		reply(call("c3", "Read", map[string]any{"file_path": "facts.txt"}), memCall("c4", `mem.Show()`)),
		says("It says the answer is forty-two."),
		reply(call("c5", "Write", map[string]any{"file_path": "facts.txt", "content": "the answer is seven\n"})),
		reply(call("c6", "Write", map[string]any{"file_path": "greet.txt", "content": "hi\n"})),
		says("greet.txt says hi."),
	)...)
	w.Write("facts.txt", "the answer is forty-two\n")
	w.script.onSide = asideSidesOf(question)
	var toldAtFound string
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		from := f.mark()
		f.say(ctx, c, question)
		toldAtFound = strings.Join(f.noticed(from), "\n")
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	// Found, and said so at once.
	has(t, "what the person was told as the question was answered", toldAtFound, "Side question \""+question+"\": it and its answer leave the model's context when the work goes on.")
	checks := w.script.sides(sideAside)
	if len(checks) == 0 {
		t.Fatal("the exchange was not asked about")
	}
	shown := lastUserOf(checks[0])
	has(t, "what the check was shown", shown, question, "It says the answer is forty-two.",
		"To answer, the agent looked at (it changed nothing):", "- Read: ", "facts.txt", "- gnovm_run: ", "mem.Show()")

	// Gone when the work goes on: the question, both calls and what they
	// returned, and the answer.
	reqs := w.script.requests()
	if len(reqs) != 8 {
		t.Fatalf("the session made %d requests, want 8", len(reqs))
	}
	// (The request that goes back to the work: the model's own calls
	// after it name the file again.)
	last := conversation(reqs[5])
	hasNot(t, "the last request", last, question, "forty-two", "facts.txt")
	has(t, "the last request", last, asideStand)
	has(t, "the request that goes back to the work", lastUserOf(reqs[5]), asideBack)
	path := w.Sessions()[0]
	if cuts := w.asideEntries(path); len(cuts) != 1 {
		t.Fatalf("the session's file has %d aside entries, want 1", len(cuts))
	}
	has(t, "what the person was told", strings.Join(f.noticed(0), "\n"), asideLeftLine)
	// What the cut took the model read facts.txt in: it has the file in
	// front of it no more, so it may not write it without reading it
	// again, as after a pop.
	if got := w.Read("facts.txt"); got != "the answer is forty-two\n" {
		t.Errorf("facts.txt = %q: a file read in a side question that left was written without being read again", got)
	}
	if got := w.Read("greet.txt"); got != "hi\n" {
		t.Errorf("greet.txt = %q after the work went on", got)
	}
}

// An exchange the person was told is a side question, and that stays after
// all, is said to stay: a message that goes on with it and is not beside
// the work lets the whole of it go, uncut.
func TestSideQuestionThatStaysAfterAllIsSaidToStay(t *testing.T) {
	const remember = "ha, ok. remember that the deploy key is on the build box"
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says("Noted."),
	)...)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideAside:
			if shown := lastUserOf(r); strings.Contains(shown, "deploy key") {
				return &apptest.Reply{Text: `{"beside": false}`}
			}
			return &apptest.Reply{Text: `{"beside": true}`}
		case sideNext:
			return &apptest.Reply{Text: `{"goes_on": true}`}
		}
		return nil
	}
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		f.say(ctx, c, remember)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	told := strings.Join(f.noticed(0), "\n")
	has(t, "what the person was told", told,
		"Side question \""+asideQuestion+"\": it and its answer leave the model's context when the work goes on.",
		"Side question \""+asideQuestion+"\" stays in the model's context after all: what came after it is not beside the work.")
	hasNot(t, "what the person was told", told, asideLeftLine)
}

// A side question is cut only while nothing the model reads stands after
// it. A session that was started again in the middle of a turn that went on
// with it has that turn's rows after it in its file, and no memory of the
// turn: the cut would take them too, so there is none.
func TestSideQuestionIsNotCutWhenSomethingStandsAfterIt(t *testing.T) {
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says("Going on with the rename."),
	)...)
	w.script.onSide = asideSidesOf(asideQuestion)
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	path := w.Sessions()[0]
	if w.asideOpen(path) == "" {
		t.Fatal("no aside is open after the side question")
	}
	// A prompt that was stored and never answered, as a session that was
	// killed in the middle of a turn leaves one.
	ts, err := transcript.New(w.DataDir()).OpenPath(context.Background(), path, false)
	if err != nil {
		t.Fatalf("the session's file could not be opened to write to: %v", err)
	}
	if _, err := ts.Append(transcript.Entry{Type: transcript.TypeUser, Source: transcript.SourcePrompt, Message: core.UserText("and what is the second tallest?")}); err != nil {
		t.Fatalf("a row could not be written after the aside: %v", err)
	}
	ts.Close()

	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y", "-c")
	res.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	has(t, "the request after the restart", conversation(reqs[len(reqs)-1]), asideQuestion, asideAnswer)
	if cuts := w.asideEntries(path); len(cuts) != 0 {
		t.Errorf("the session's file has an aside entry: %+v", cuts)
	}
	told := strings.Join(f.noticed(0), "\n")
	hasNot(t, "what the person was told", told, asideLeftLine)
	has(t, "what the person was told", told, "stays in the model's context after all: something else was written after it.")
}
