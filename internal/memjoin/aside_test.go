package memjoin

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
	"github.com/gnosh-ai/gnosh/internal/prompt"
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
	asideLeftLine = "left the model's context as the conversation goes on"
)

// asidePlan is the model's work on the first message: a plan, entered.
func asidePlan() []apptest.Reply {
	return []apptest.Reply{
		reply(memCall("c1", `mem.Todo("rename the greeting", "change hello to hi in greet.txt").Push()`)),
		reply(memCall("c2", `mem.Next()`)),
		says(asideStand),
	}
}

// asideSides answers the two checks of an exchange: nothing of an exchange
// is needed later (it is beside the work), but for the one that goes back
// to the work, which is the work, and needed whole; and a message leaves
// the exchange unless it is one of goesOn.
func asideSides(goesOn ...string) func(kind string, r apptest.Request) *apptest.Reply {
	return func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideAside:
			if strings.Contains(lastUserOf(r), asideBack) {
				return &apptest.Reply{Text: needsJSON(needsAll)}
			}
			return &apptest.Reply{Text: needsJSON(needsNothing)}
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

// asideSidesOf answers the two checks as asideSides does, but for this:
// only of an exchange that holds words is nothing needed later; any other
// is needed whole.
func asideSidesOf(words string, goesOn ...string) func(kind string, r apptest.Request) *apptest.Reply {
	all := asideSides(goesOn...)
	return func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAside && !strings.Contains(lastUserOf(r), words) {
			return &apptest.Reply{Text: needsJSON(needsAll)}
		}
		return all(kind, r)
	}
}

// What the first check can find of an exchange, as the tests say it:
// nothing of it is needed later (it is beside the work), its words are,
// or all of it is.
const (
	needsNothing = "nothing"
	needsWords   = "words"
	needsAll     = "all"
)

// needsJSON is the first check's answer that says needs.
func needsJSON(needs string) string {
	switch needs {
	case needsNothing:
		return `{"beside": true, "calls_needed": false}`
	case needsWords:
		return `{"beside": false, "calls_needed": false}`
	}
	return `{"beside": false, "calls_needed": true}`
}

// asideLong is a file's text that begins with word and is long enough for
// the read of it to be worth taking out of the view (minAnsweredBytes).
func asideLong(word string) string {
	return word + "\n" + strings.Repeat("the quick brown fox jumps over the lazy dog\n", 1+minAnsweredBytes/44)
}

// needsOf answers the first check with needs for every exchange but the
// one that goes back to the work, which is needed whole, and the second
// with "it leaves the exchange".
func needsOf(needs string) func(kind string, r apptest.Request) *apptest.Reply {
	return func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideAside:
			if strings.Contains(lastUserOf(r), asideBack) {
				return &apptest.Reply{Text: needsJSON(needsAll)}
			}
			return &apptest.Reply{Text: needsJSON(needs)}
		case sideNext:
			return &apptest.Reply{Text: `{"goes_on": false}`}
		}
		return nil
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

// asideEntries returns the aside entries of the session's file at path, and
// answeredEntries those of its answered exchanges.
func (w *world) asideEntries(path string) []transcript.Entry {
	return w.cutEntries(path, transcript.OpAside)
}

func (w *world) answeredEntries(path string) []transcript.Entry {
	return w.cutEntries(path, transcript.OpAnswered)
}

func (w *world) cutEntries(path string, op transcript.FrameOp) []transcript.Entry {
	var out []transcript.Entry
	for _, e := range w.session(path).Entries() {
		if e.Type == transcript.TypeFrame && e.Op == op {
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
	// The second look at a next message is shown the aside whole, turn by
	// turn: every question, and every answer.
	has(t, "what the last check was shown", lastUserOf(w.script.sides(sideNext)[1]), asideQuestion, asideAnswer, asideMore, asideMoreSaid, asideBack)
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
				return &apptest.Reply{Text: needsJSON(needsAll)}
			}
			return &apptest.Reply{Text: needsJSON(needsNothing)}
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
		From  string   `json:"at"`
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
					return &apptest.Reply{Text: needsJSON(needsAll)}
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
			name: "a turn in which a call changed something, of which the check finds the words needed",
			plan: true, second: "what does greet.txt say right now?",
			replies: []apptest.Reply{
				reply(call("c3", "Read", map[string]any{"file_path": "greet.txt"}), call("c4", "Write", map[string]any{"file_path": "seen.txt", "content": "hello\n"})),
				says("It says hello."), says("Going on."),
			},
			// Its words are needed, and no more: but it changed something,
			// so it is work, and stays whole.
			side:   needsOf(needsWords),
			checks: 1,
		},
		{
			name: "a turn in which a call on mem kept something, of which the check finds the words needed",
			plan: true, second: "what does greet.txt say right now?",
			replies: []apptest.Reply{
				reply(memCall("c3", `mem.Fact("greeting", "greet.txt says hello")`)),
				says("It says hello."), says("Going on."),
			},
			side:   needsOf(needsWords),
			checks: 1,
		},
		{
			name: "a turn that looked something up, of which the check finds all needed",
			plan: true, second: "what does greet.txt say right now?",
			replies: []apptest.Reply{
				reply(call("c3", "Read", map[string]any{"file_path": "greet.txt"})),
				says("It says hello."), says("Going on."),
			},
			side:   needsOf(needsAll),
			checks: 1,
		},
		{
			name:   "a turn with no work in hand in which a call changed something: it is the work",
			second: "write hello into seen.txt",
			replies: []apptest.Reply{
				reply(call("c3", "Write", map[string]any{"file_path": "seen.txt", "content": "hello\n"})),
				says("Written."), says("You are welcome."),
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

// What the loop stores in a turn says what the turn can be. plain: nothing
// was put before the model in it but the person's own messages, the lines
// that go with them, and replies with their calls: a line gnosh told the
// model once would leave with an aside, so a turn that holds one can be
// none. fit: nothing in it rules an exchange out. And how many of its
// calls did more than look.
func TestAsideTurnAsStored(t *testing.T) {
	typed := agent.Entry{Kind: agent.EntryPrompt, Turn: "t1"}
	written := []transcript.Entry{{UUID: "u1"}}
	result := func(tool string) agent.Entry {
		return agent.Entry{Kind: agent.EntryResult, Turn: "t1", ToolName: tool, ToolUseID: "c1"}
	}
	calls := func(tool string, input map[string]any) agent.Entry {
		raw, _ := json.Marshal(input)
		return agent.Entry{Kind: agent.EntryAssistant, Turn: "t1", Message: core.Message{Role: core.RoleAssistant, Blocks: []core.Block{core.ToolUse("c1", tool, raw)}}}
	}
	with := func(e agent.Entry, change func(*agent.Entry)) agent.Entry {
		change(&e)
		return e
	}
	only, unknown := &app.Looked{Only: true}, (*app.Looked)(nil)
	tests := []struct {
		name    string
		entries []agent.Entry
		// gate is what the gate found of the turn's call, nil when it knows
		// nothing of it, and kept names a call on mem or on a machine of
		// which something was kept.
		gate       *app.Looked
		kept       string
		fit, plain bool
		changed    int
	}{
		{"a message, its lines and a reply", []agent.Entry{
			typed,
			{Kind: agent.EntryNote, Turn: "t1", Source: srcMemLine},
			{Kind: agent.EntryNote, Turn: "t1", Source: srcFrameLine},
			{Kind: agent.EntryNote, Turn: "t1", Source: srcRecall},
			{Kind: agent.EntryNote, Turn: "t1", Source: srcElsewhere},
			{Kind: agent.EntryAssistant, Turn: "t1", Message: core.AssistantText("an answer")},
			{Kind: agent.EntryNotice, Turn: "t1"},
			{Kind: agent.EntryTurn, Turn: "t1"},
		}, unknown, "", true, true, 0},
		{"a line gnosh tells once", []agent.Entry{typed, {Kind: agent.EntryNote, Turn: "t1", Source: "inbox"}}, unknown, "", true, false, 0},
		{"what mem changed elsewhere", []agent.Entry{typed, {Kind: agent.EntryNote, Turn: "t1", Source: srcDigest}}, unknown, "", true, false, 0},
		{"a line told before the message", []agent.Entry{{Kind: agent.EntryNote, Turn: "t1", Source: "inbox"}, typed}, unknown, "", true, false, 0},
		{"a prompt of gnosh's own", []agent.Entry{typed, {Kind: agent.EntryPrompt, Turn: "t1", Hidden: true, Source: "driver:mem-asks"}}, unknown, "", true, false, 0},
		{"a timer's prompt", []agent.Entry{{Kind: agent.EntryPrompt, Turn: "t1", Source: "cron"}}, unknown, "", false, false, 0},
		{"a summary in the middle of it", []agent.Entry{typed, {Kind: agent.EntrySummary, Turn: "t1"}}, unknown, "", false, false, 0},

		{"a call that only looked", []agent.Entry{typed, result("Read")}, only, "", true, true, 0},
		{"a call the gate knows nothing of", []agent.Entry{typed, result("mcp__notes__add")}, unknown, "", true, true, 1},
		{"a call the gate does not find to read only", []agent.Entry{typed, result("Bash")}, &app.Looked{}, "", true, true, 1},
		{"an edit of a file that is new to the session", []agent.Entry{typed, calls("Write", map[string]any{"file_path": "new.txt"}), with(result("Write"), func(e *agent.Entry) {
			e.Result = core.ToolResult{Meta: map[string]any{"filePath": "/home/u/proj/new.txt"}}
		})}, &app.Looked{}, "", true, true, 1},
		{"an edit of a file the session had read before the turn", []agent.Entry{typed, calls("Edit", map[string]any{"file_path": "seen.txt"}), with(result("Edit"), func(e *agent.Entry) {
			e.Result = core.ToolResult{Meta: map[string]any{"filePath": "/home/u/proj/seen.txt"}}
		})}, &app.Looked{}, "", true, false, 1},
		{"an edit of a file that leads to one the session had read", []agent.Entry{typed, calls("Edit", map[string]any{"file_path": "link.txt"}), with(result("Edit"), func(e *agent.Entry) {
			e.Result = core.ToolResult{Meta: map[string]any{"filePath": "/home/u/proj/link.txt", "realPath": "/home/u/proj/seen.txt"}}
		})}, &app.Looked{}, "", true, false, 1},
		{"an edit whose result names no file", []agent.Entry{typed, calls("Write", map[string]any{"file_path": "new.txt"}), result("Write")}, &app.Looked{}, "", true, false, 1},
		{"a command that names a file the session had read", []agent.Entry{typed, calls("Bash", map[string]any{"command": "sed -i s/a/b/ seen.txt"}), result("Bash")}, &app.Looked{Touches: []string{"/home/u/proj/seen.txt"}}, "", true, false, 1},
		{"a command that names a file new to the session", []agent.Entry{typed, calls("Bash", map[string]any{"command": "touch stamp.txt"}), result("Bash")}, &app.Looked{Touches: []string{"/home/u/proj/stamp.txt"}}, "", true, true, 1},
		{"news of gnosh's own that came into the turn", []agent.Entry{typed, {Kind: agent.EntryPrompt, Turn: "t1", Hidden: true, Source: app.SourceTaskNotification}}, unknown, "", false, false, 0},
		{"an edit that failed", []agent.Entry{typed, calls("Edit", map[string]any{"file_path": "new.txt"}), with(result("Edit"), func(e *agent.Entry) { e.Result = core.ErrorResult("old_string was not found") })}, &app.Looked{}, "", true, false, 1},
		{"a command that only looked, and moved the shell", []agent.Entry{typed, with(result("Bash"), func(e *agent.Entry) { e.Result = core.ToolResult{Cwd: "/tmp/elsewhere"} })}, only, "", true, true, 1},
		{"a command that only looked, and was moved to the background", []agent.Entry{typed, with(result("Bash"), func(e *agent.Entry) { e.Result = core.ToolResult{Meta: map[string]any{"backgroundTaskId": "bg7"}} })}, only, "", false, false, 0},
		{"a call whose arguments the gate changed", []agent.Entry{typed, calls("Read", map[string]any{"file_path": "a.txt"}), with(result("Read"), func(e *agent.Entry) { e.Input = json.RawMessage(`{"file_path":"b.txt"}`) })}, only, "", true, true, 0},

		{"a call that was stopped", []agent.Entry{typed, with(result("Read"), func(e *agent.Entry) { e.Interrupted = true })}, only, "", false, false, 0},
		{"a call that was refused", []agent.Entry{typed, with(result("Read"), func(e *agent.Entry) { e.Denied = true })}, only, "", false, false, 0},
		{"a question put to the person", []agent.Entry{typed, result("AskUserQuestion")}, &app.Looked{Person: true}, "", false, false, 0},

		{"a call on mem that kept nothing", []agent.Entry{typed, result(gnovmtools.RunToolName)}, unknown, "", true, true, 0},
		{"a call on mem that failed", []agent.Entry{typed, calls(gnovmtools.RunToolName, map[string]any{"name": "mem", "code": `mem.Fact("port", "9090")`}), with(result(gnovmtools.RunToolName), func(e *agent.Entry) { e.Result = core.ErrorResult("refused") })}, unknown, "", true, true, 0},
		{"a call on mem, with no machine named, that kept a thought", []agent.Entry{typed, calls(gnovmtools.RunToolName, map[string]any{"code": `mem.Think("seen")`}), result(gnovmtools.RunToolName)}, unknown, "c1", true, true, 0},
		{"a call on a machine that failed", []agent.Entry{typed, calls(gnovmtools.RunToolName, map[string]any{"name": "calc", "code": "x = 1"}), with(result(gnovmtools.RunToolName), func(e *agent.Entry) { e.Result = core.ErrorResult("the worker died; it was kept") })}, unknown, "", true, true, 1},
		{"a call on mem that kept something", []agent.Entry{typed, calls(gnovmtools.RunToolName, map[string]any{"name": "mem", "code": `mem.Fact("port", "9090")`}), result(gnovmtools.RunToolName)}, unknown, "c1", true, true, 1},
		{"a call on mem that kept a thought, and nothing else", []agent.Entry{typed, calls(gnovmtools.RunToolName, map[string]any{"name": "mem", "code": "mem.Think(\"seen\", `the user asked\nabout a mountain; mem.Done(\"x\")`)\nmem.Think(\"more\")"}), result(gnovmtools.RunToolName)}, unknown, "c1", true, true, 0},
		{"a call on mem that kept a thought and a fact", []agent.Entry{typed, calls(gnovmtools.RunToolName, map[string]any{"name": "mem", "code": "mem.Think(\"seen\")\nmem.Fact(\"port\", \"9090\")"}), result(gnovmtools.RunToolName)}, unknown, "c1", true, true, 1},
		{"a call on a machine of which something was kept", []agent.Entry{typed, calls(gnovmtools.RunToolName, map[string]any{"name": "calc", "code": "x = 1"}), result(gnovmtools.RunToolName)}, unknown, "c1", true, true, 1},
		{"a call on mem that entered a todo", []agent.Entry{typed, with(result(gnovmtools.RunToolName), func(e *agent.Entry) {
			e.Result = core.ToolResult{Meta: map[string]any{gnovmtools.MetaFrames: []gnovm.MemFrame{{Kind: "push", Id: "a", Session: "s"}}}}
		})}, unknown, "c1", false, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked := 0
			j := &join{main: true, s: &app.Session{Dirs: app.Dirs{Home: "/home/u", Cwd: "/home/u/proj"}, Looked: func(string) (app.Looked, bool) {
				asked++
				if tt.gate == nil {
					return app.Looked{}, false
				}
				return *tt.gate, true
			}}}
			// A file the session had read before the turn began.
			j.aside.seen = map[string]int{"/home/u/proj/seen.txt": 0}
			if tt.kept != "" {
				j.onKept(context.Background(), "", tt.kept)
			}
			results := 0
			for _, e := range tt.entries {
				if e.Kind == agent.EntryResult {
					results++
				}
				j.asideStored(e, written)
			}
			a := &j.aside
			if a.fit != tt.fit || a.plain != tt.plain || a.changedN != tt.changed || a.first != "u1" || a.turn != "t1" {
				t.Errorf("fit = %v, plain = %v, changed = %d, first = %q, turn = %q; want fit %v, plain %v, changed %d, from u1 of t1", a.fit, a.plain, a.changedN, a.first, a.turn, tt.fit, tt.plain, tt.changed)
			}
			if a.calls != results || asked != results {
				t.Errorf("the turn has %d calls by the count, and the gate was asked about %d; it stored %d results", a.calls, asked, results)
			}
			if len(a.changed) != 0 || len(a.calling) != 0 {
				t.Errorf("a call of the turn is still held after its result: kept %v, calling %v", a.changed, a.calling)
			}
		})
	}
	// What the calls did is kept by name, for the line an aside leaves.
	j := &join{main: true, s: &app.Session{Dirs: app.Dirs{Cwd: "/proj"}, Looked: func(string) (app.Looked, bool) { return app.Looked{}, true }}}
	j.asideStored(typed, written)
	j.asideStored(calls("Write", map[string]any{"file_path": "notes/list.md"}), written)
	j.asideStored(result("Write"), written)
	j.asideStored(calls("Bash", map[string]any{"command": "git commit -am milk"}), written)
	j.asideStored(result("Bash"), written)
	j.onKept(context.Background(), "", "c1")
	j.asideStored(calls(gnovmtools.RunToolName, map[string]any{"name": "mem", "code": `mem.Fact("port", "9090")`}), written)
	j.asideStored(result(gnovmtools.RunToolName), written)
	if a := &j.aside; !reflect.DeepEqual(a.files, []string{"notes/list.md"}) || !reflect.DeepEqual(a.ran, []string{"Bash: git commit -am milk"}) || !reflect.DeepEqual(a.mem, []string{"Fact `port`"}) || a.changedN != 3 || len(a.did) != 3 || len(a.looked) != 0 {
		t.Errorf("what the calls did: files %q, ran %q, mem %q, changed %d, did %q, looked %q", a.files, a.ran, a.mem, a.changedN, a.did, a.looked)
	}
	// A call is read as it ran, and a failed edit is a call that failed,
	// not a file edited.
	j = &join{main: true, s: &app.Session{Looked: func(string) (app.Looked, bool) { return app.Looked{Only: true}, true }}}
	j.asideStored(typed, written)
	j.asideStored(calls("Read", map[string]any{"file_path": "a.txt"}), written)
	j.asideStored(with(result("Read"), func(e *agent.Entry) { e.Input = json.RawMessage(`{"file_path":"b.txt"}`) }), written)
	j.asideStored(calls("Edit", map[string]any{"file_path": "new.txt"}), written)
	j.asideStored(with(result("Edit"), func(e *agent.Entry) { e.Result = core.ErrorResult("old_string was not found") }), written)
	if a := &j.aside; !reflect.DeepEqual(a.looked, []string{"Read: b.txt"}) || !reflect.DeepEqual(a.ran, []string{"Edit: new.txt (failed)"}) || len(a.files) != 0 || a.changedN != 1 {
		t.Errorf("looked %q, ran %q, files %q, changed %d; want the read as it ran, and the failed edit named as failed", a.looked, a.ran, a.files, a.changedN)
	}
	// The files the session has read or written are read from its file as
	// it starts: the file tools' own record forgets what a pop took.
	var st asideState
	st.load([]transcript.Entry{
		{Type: transcript.TypeUser, Source: transcript.SourceToolResults, Extra: map[string]json.RawMessage{"loop": json.RawMessage(`{"kind":"result","tool":"Read","meta":{"filePath":"/p/a.go","realPath":"/q/a.go"}}`)}},
		{Type: transcript.TypeUser, Source: transcript.SourceToolResults, Extra: map[string]json.RawMessage{"loop": json.RawMessage(`{"kind":"result","tool":"Write","denied":true,"meta":{"filePath":"/p/no.go"}}`)}},
		{Type: transcript.TypeUser, Source: transcript.SourcePrompt},
	})
	if !st.seenBefore("/p/a.go") || !st.seenBefore("/q/a.go") || st.seenBefore("/p/no.go") || st.seenBefore("/p/other.go") {
		t.Errorf("the files a session's file shows read: %v, since %d", st.seen, st.since)
	}
	// The next turn starts over.
	j = &join{main: true}
	j.asideStored(agent.Entry{Kind: agent.EntryResult, Turn: "t1", Denied: true}, written)
	j.asideStored(agent.Entry{Kind: agent.EntryPrompt, Turn: "t2"}, []transcript.Entry{{UUID: "u9"}})
	if a := &j.aside; !a.fit || !a.plain || a.first != "u9" || a.calls != 0 {
		t.Errorf("a new turn did not start over: fit = %v, plain = %v, first = %q, calls = %d", a.fit, a.plain, a.first, a.calls)
	}
}

// What two parts of an exchange name together is kept within a count,
// each thing once, and what is over it is counted, not dropped unsaid.
func TestMergeNamed(t *testing.T) {
	var old []string
	for i := range maxAsideDid {
		old = append(old, fmt.Sprintf("f%d.txt", i))
	}
	all, over := mergeNamed(old, []string{"f0.txt", "y.md", "z.md"})
	if len(all) != maxAsideDid || over != 2 || !reflect.DeepEqual(all, old) {
		t.Errorf("merged %d names and left %d out; want %d and 2, the first part's kept", len(all), over, maxAsideDid)
	}
	if all, over := mergeNamed([]string{"a", "b"}, []string{"b", "c"}); over != 0 || !reflect.DeepEqual(all, []string{"a", "b", "c"}) {
		t.Errorf("merged %q, %d over", all, over)
	}
}

// Statements are split outside string literals, and a call that keeps
// thoughts and nothing else is told from one that does more.
func TestOnlyThoughts(t *testing.T) {
	for code, want := range map[string]bool{
		`mem.Think("a", "b")`:                             true,
		"mem.Think(\"a\", `two\nlines; mem.Done(\"x\")`)": true,
		"mem.Think(\"a\")\nmem.Thought(\"b\", \"c\")":     true,
		"// a note\nmem.Think(\"a\"); ":                   true,
		`mem.Think("a"); mem.Done("x")`:                   false,
		`mem.Fact("port", "9090")`:                        false,
		`x := mem.Later("a"); x.Push()`:                   false,
		"":                                                false,
		"mem.Think(\"a \\\" ; mem.Done(\\\"x\\\")\")":     true,
	} {
		if got := onlyThoughts(code); got != want {
			t.Errorf("onlyThoughts(%q) = %v, want %v", code, got, want)
		}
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

// A slide made to fit the message that cut an exchange stands between the cut
// and the message, and at the root so does the line that tells the model of
// it. A conversation taken back to before the message goes back to before all
// three: the model reads the exchange again, its call with it, and what slid.
func TestRewindPastASlideBringsTheExchangeBack(t *testing.T) {
	const (
		work     = "read the three files"
		question = "which word does greet.txt hold?"
		more     = "and how many letters is that?"
		other    = "now, what is two plus two?"
	)
	read := func(name string) map[string]any { return map[string]any{"file_path": name} }
	w := newWorld(t,
		reply(call("c1", "Read", read("alpha.txt"))),
		reply(call("c2", "Read", read("bravo.txt"))),
		reply(call("c3", "Read", read("charlie.txt"))),
		says("I read the three files."),
		reply(call("c4", "Read", read("greet.txt"))),
		says("It holds the word hello."),
		says("Four."),
		says("Five."),
	)
	for _, name := range []string{"alpha", "bravo", "charlie"} {
		w.Write(name+".txt", filler(name, 4000))
	}
	w.Write("greet.txt", asideLong("hello"))
	w.Model.SetWindow(windowWithRoom(startTokens(t, work)))
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		shown := lastUserOf(r)
		switch {
		case kind == sideAside && strings.Contains(shown, question):
			return &apptest.Reply{Text: needsJSON(needsWords)}
		case kind == sideNext && strings.Contains(shown, other):
			return &apptest.Reply{Text: `{"goes_on": false}`}
		}
		return nil
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, work)
		f.say(ctx, c, question)
		// (Long enough to take the conversation over the point where room is
		// made.)
		f.say(ctx, c, other+"\n"+filler("pasted", 12000))
		points := c.RewindPoints()
		if _, err := c.Rewind(ctx, points[len(points)-1].ID); err != nil {
			t.Errorf("the rewind to before %q: %v", other, err)
			return 1
		}
		f.say(ctx, c, more)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	const slid = "left your context to make room"
	reqs := w.script.requests()
	cut := wholeOf(reqs[len(reqs)-2])
	has(t, "the request of the message that cut", cut, slid, other)
	hasNot(t, "the request of the message that cut", cut, "bravo line 0005", "hello\n")
	last := wholeOf(reqs[len(reqs)-1])
	has(t, "the request after the rewind", last, "bravo line 0005", question, "hello\n", "It holds the word hello.", more)
	hasNot(t, "the request after the rewind", last, slid, "Removed from your context", other)
}

// A message typed while the one that cut a side question goes out is written
// down as waiting, between the cut and that one. A conversation taken back to
// before the first of the two has the question in view again; and the second,
// which went out after the first and is taken back with it, does not come back
// as one that was never sent.
func TestRewindPastAMessageTypedMeanwhileBringsTheSideQuestionBack(t *testing.T) {
	const second = "and say so in the README"
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says("Going on with the rename."),
		says("The README says so."),
		says(asideMoreSaid),
	)...)
	w.script.onSide = asideSides(asideMore)
	var controls app.SessionControls
	w.tune = func(o *Options) {
		o.joined = func(c *app.Contribution, _ *join) {
			// (Asked for its lines after the join, which has made the cut.)
			c.PromptLines = append(c.PromptLines, func(_ context.Context, info agent.LineInfo) ([]agent.Part, error) {
				if info.Prompt.Text != asideBack {
					return nil, nil
				}
				if _, err := controls.Submit(agent.Prompt{Text: second}); err != nil {
					t.Errorf("the second message could not be sent: %v", err)
				}
				for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
					if q := controls.Queued(); len(q) == 1 && !q[0].Checking {
						return nil, nil
					} else if time.Now().After(deadline) {
						t.Errorf("the second message does not stand in line: %+v", q)
						return nil, nil
					}
				}
			})
		}
	}
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		controls = c
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		f.say(ctx, c, asideBack)
		points := c.RewindPoints()
		if n := len(points); n != 4 || points[n-2].Text != asideBack || points[n-1].Text != second {
			t.Errorf("the points to go back to: %+v", points)
			return 1
		}
		if _, err := c.Rewind(ctx, points[2].ID); err != nil {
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
	hasNot(t, "the request after the rewind", last, asideBack, second)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, ev := range f.events {
		if r, ok := ev.(*agent.PromptReturnedEvent); ok {
			t.Errorf("the message %q came back as one that was not sent: %s", r.Prompt.Text, r.Reason)
		}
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
		// (The first run of a /loop is the person's own command.)
		{agent.Prompt{Source: "loop"}, false},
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
	has(t, "what the person was told as the question was answered", toldAtFound, "Side question \""+question+"\": it and its answer leave the model's context once the conversation moves on.")
	checks := w.script.sides(sideAside)
	if len(checks) == 0 {
		t.Fatal("the exchange was not asked about")
	}
	shown := lastUserOf(checks[0])
	has(t, "what the check was shown", shown, question, "It says the answer is forty-two.",
		"The agent looked at:", "- Read: facts.txt", "- gnovm_run: ", "mem.Show()")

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
				return &apptest.Reply{Text: needsJSON(needsAll)}
			}
			return &apptest.Reply{Text: needsJSON(needsNothing)}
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
		"Side question \""+asideQuestion+"\": it and its answer leave the model's context once the conversation moves on.",
		"Side question \""+asideQuestion+"\" stays in the model's context after all: the next turn ran with it still there, and was not found to be a side question itself.")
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

// An errand beside the work that changed something is an aside all the
// same: when the work goes on, the request, the calls and the answer leave
// the model's view, and one hidden line stands where they were, which names
// what was changed. (Jae, 20 December 2026: "sometimes writes (not
// read-only) can still be safe ... and still can't it be in its own frame
// and popped with an answer?")
func TestSideErrandThatChangedSomethingLeavesALine(t *testing.T) {
	const errand = "by the way, put the word milk into list.txt for me"
	w := newWorld(t, append(asidePlan(),
		reply(call("c3", "Write", map[string]any{"file_path": "list.txt", "content": "milk\n"}), call("c4", "Bash", map[string]any{"command": "touch stamp.txt", "description": "leave a stamp"})),
		says("Done: list.txt says milk."),
		reply(call("c5", "Write", map[string]any{"file_path": "list.txt", "content": "eggs\n"})),
		reply(call("c6", "Write", map[string]any{"file_path": "greet.txt", "content": "hi\n"})),
		says("greet.txt says hi."),
	)...)
	w.script.onSide = asideSides()
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, errand)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	// The check was shown what the agent changed.
	checks := w.script.sides(sideAside)
	if len(checks) == 0 {
		t.Fatal("the exchange was not asked about")
	}
	has(t, "what the check was shown", lastUserOf(checks[0]), errand, "Its other calls, which may have changed something:", "- Write: list.txt\n", "- Bash: touch stamp.txt")
	hasNot(t, "what the check was shown", lastUserOf(checks[0]), "To answer, the agent looked at:")

	reqs := w.script.requests()
	if len(reqs) != 8 {
		t.Fatalf("the session made %d requests, want 8", len(reqs))
	}
	// The request that goes back to the work holds nothing of the errand
	// but the line it left, which stands before the person's message.
	back := conversation(reqs[5])
	hasNot(t, "the request that goes back to the work", back, "Done: list.txt says milk.", "put the word milk into list.txt for me\n")
	left := lastUserOf(reqs[5])
	has(t, "the line the errand left", left,
		"Beside the work, the user asked \""+errand+"\" and you saw to it; that exchange was removed from your context.",
		"In it you edited list.txt.", "In it you also ran: Bash: touch stamp.txt.",
		"Your reads inside it are forgotten: read a file again before you edit it.", asideBack)
	if at, then := strings.Index(left, "Beside the work"), strings.Index(left, asideBack); at < 0 || then < at {
		t.Errorf("the line does not stand before the person's message:\n%s", left)
	}
	has(t, "the request that goes back to the work", back, asideStand)

	path := w.Sessions()[0]
	cuts := w.asideEntries(path)
	if len(cuts) != 1 || !strings.Contains(cuts[0].Result, "In it you edited list.txt.") {
		t.Fatalf("the aside entries of the session's file: %+v", cuts)
	}
	told := strings.Join(f.noticed(0), "\n")
	has(t, "what the person was told", told,
		"Side request \""+errand+"\": it and what answered it leave the model's context once the conversation moves on; one line will name what it did.",
		"Your side request \""+errand+"\" and what answered it left the model's context as the conversation goes on", "One line stays there, naming what it did besides looking.")
	// What was done stands: the file is written and the command ran. And
	// the file the errand wrote is read again before it is written again,
	// as after a pop: the model no longer has it in front of it.
	if got := w.Read("list.txt"); got != "milk\n" {
		t.Errorf("list.txt = %q: a file written in an errand that left was written again without being read", got)
	}
	if got := w.Read("stamp.txt"); got != "" {
		t.Errorf("stamp.txt = %q", got)
	}
	if got := w.Read("greet.txt"); got != "hi\n" {
		t.Errorf("greet.txt = %q after the work went on", got)
	}
}

// An exchange the work needs the words of is popped with its answer: when
// the work goes on, the calls made to answer and what they returned leave
// the model's view, and what the person typed and what the agent answered
// stay, with a line after them that says so.
func TestAnsweredExchangeIsPoppedWithItsAnswer(t *testing.T) {
	const question = "which word does greet.txt hold right now?"
	w := newWorld(t, append(asidePlan(),
		reply(call("c3", "Read", map[string]any{"file_path": "greet.txt"}), memCall("c4", `mem.Show()`)),
		says("It holds the word hello."),
		reply(call("c5", "Write", map[string]any{"file_path": "greet.txt", "content": "hi\n"})),
		reply(call("c6", "Read", map[string]any{"file_path": "greet.txt"})),
		says("greet.txt still says hello: I must read it again first."),
	)...)
	w.Write("greet.txt", asideLong("hello"))
	w.script.onSide = needsOf(needsWords)
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		from := f.mark()
		f.say(ctx, c, question)
		// Nothing is said of it yet: its words stay, and its calls leave as
		// a pop's do, when the work goes on.
		hasNot(t, "what the person was told as it was answered", strings.Join(f.noticed(from), "\n"), "Side question", "left the model's context")
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	reqs := w.script.requests()
	if len(reqs) != 8 {
		t.Fatalf("the session made %d requests, want 8", len(reqs))
	}
	// Whole while it is open: the file's words are in front of the model.
	has(t, "the request that answers", wholeOf(reqs[4]), question, "hello")
	// Then the question and the answer, and neither call.
	back := messagesOf(reqs[5])
	all := wholeOf(reqs[5])
	has(t, "the request that goes back to the work", all, question, "It holds the word hello.", asideStand)
	for _, m := range back {
		// (The calls before the exchange are the plan's, on mem; the
		// exchange's were a Read and a mem.Show().)
		if m.role == "tool" && strings.Contains(m.text, "quick brown fox") || slices.Contains(m.names, "Read") || slices.ContainsFunc(m.args, func(a string) bool { return strings.Contains(a, "mem.Show()") }) {
			t.Errorf("a call of the exchange is still in the request:\n%s", m.raw)
		}
	}
	last := back[len(back)-1].text
	has(t, "the line after the exchange", last,
		"Removed from your context, now that the exchange above is answered: the 2 tool calls in it (Read 1, gnovm_run 1), which only looked things up, with what they returned.",
		"What the user said and what you said stay.", "Your reads inside it are forgotten: read a file again before you edit it.", asideBack)
	if n := len(back); n < 2 || back[n-2].role != "assistant" || !strings.Contains(back[n-2].text, "It holds the word hello.") {
		t.Errorf("the line does not follow the answer:\n%s", all)
	}

	path := w.Sessions()[0]
	if cuts := w.asideEntries(path); len(cuts) != 0 {
		t.Errorf("the session's file has an aside entry: %+v", cuts)
	}
	cuts := w.answeredEntries(path)
	if len(cuts) != 1 || cuts[0].Anchor == "" || !strings.Contains(cuts[0].Result, "the 2 tool calls in it") || cuts[0].Label != question {
		t.Fatalf("the answered entries of the session's file: %+v", cuts)
	}
	if open := w.asideOpen(path); open != "" {
		t.Errorf("an exchange is still open in the session's record: %s", open)
	}
	told := strings.Join(f.noticed(0), "\n")
	has(t, "what the person was told", told, "The 2 tool calls behind the answer to \""+question+"\" left the model's context as the conversation goes on", "Your words and the answer stay there.")
	hasNot(t, "what the person was told", told, "Side question")
	// The read the cut took is forgotten: the write that followed was
	// refused until the file was read again.
	if got := w.Read("greet.txt"); got != asideLong("hello") {
		t.Errorf("greet.txt begins %q: a file read in an exchange whose calls left was written without being read again", clip(got))
	}
}

// With no work in hand the conversation is the work, and nothing typed is
// beside it: the words of an exchange always stay. The looking-up behind
// an answer still goes when the person moves on to something else, and
// stays while they go on with it.
func TestAnsweredExchangeAtTheRoot(t *testing.T) {
	const (
		question = "which word does greet.txt hold?"
		more     = "and how many letters is that?"
		other    = "thanks. now, what is two plus two?"
	)
	w := newWorld(t,
		reply(call("c1", "Read", map[string]any{"file_path": "greet.txt"})),
		says("It holds the word hello."),
		says("Five."),
		says("Four."),
	)
	w.Write("greet.txt", asideLong("hello"))
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideAside:
			// (A check that calls it beside the work is not taken at its
			// word where there is no work: the words stay.)
			return &apptest.Reply{Text: needsJSON(needsNothing)}
		case sideNext:
			_, next, _ := strings.Cut(lastUserOf(r), "The new message:")
			return &apptest.Reply{Text: `{"goes_on": ` + map[bool]string{true: "true", false: "false"}[strings.Contains(next, more)] + `}`}
		}
		return nil
	}
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, question)
		f.say(ctx, c, more)
		f.say(ctx, c, other)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	checks := w.script.sides(sideAside)
	if len(checks) != 2 {
		t.Fatalf("the exchange was asked about %d times, want 2: as it was answered, and as the person went on with it", len(checks))
	}
	has(t, "what the first check was shown", lastUserOf(checks[0]), "The work in hand:\nnone: the conversation itself is the work", question, "- Read: ")
	has(t, "what the second check was shown", lastUserOf(checks[1]), question, more, "Five.")

	reqs := w.script.requests()
	if len(reqs) != 4 {
		t.Fatalf("the session made %d requests, want 4", len(reqs))
	}
	// The message that goes on with it still has the file.
	has(t, "the request of the message that goes on with it", wholeOf(reqs[2]), question, "hello", more)
	// The one that leaves it has the words of both turns, and no call.
	last := wholeOf(reqs[3])
	has(t, "the request of the message that leaves it", last, question, "It holds the word hello.", more, "Five.", other,
		"the 1 tool call in it (Read 1)")
	for _, m := range messagesOf(reqs[3]) {
		if m.role == "tool" || len(m.calls) > 0 {
			t.Errorf("a call of the exchange is still in the request:\n%s", m.raw)
		}
	}
	path := w.Sessions()[0]
	if a, b := w.asideEntries(path), w.answeredEntries(path); len(a) != 0 || len(b) != 1 {
		t.Errorf("the session's file has %d aside entries and %d answered entries, want 0 and 1", len(a), len(b))
	}
	told := strings.Join(f.noticed(0), "\n")
	has(t, "what the person was told", told, "The 1 tool call behind the answer to \""+question+"\" left the model's context")
	hasNot(t, "what the person was told", told, "Side question")
}

// A side question that gnosh's own prompt took out of the model's view may
// be gone on with all the same: the work went on by itself while the person
// read the answer. Their next message is put to the second check once, and
// when it goes on with the question, the model is given the question and
// its answer again, in a hidden line with the message. A message that does
// not go on with it brings nothing back.
func TestSideQuestionIsGivenBackWhenThePersonGoesOnWithItAfterTheWorkWentOn(t *testing.T) {
	for _, goesOn := range []bool{true, false} {
		name := "a message that goes on with it"
		if !goesOn {
			name = "a message that does not"
		}
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, append(asidePlan(),
				says(asideAnswer),
				says("Nothing more to do here."),
				says(asideMoreSaid),
				says("Still nothing."),
			)...)
			w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
				switch kind {
				case sideAside:
					if strings.Contains(lastUserOf(r), asideQuestion) && !strings.Contains(lastUserOf(r), asideMore) {
						return &apptest.Reply{Text: needsJSON(needsNothing)}
					}
					return &apptest.Reply{Text: needsJSON(needsAll)}
				case sideNext:
					if goesOn {
						return &apptest.Reply{Text: `{"goes_on": true}`}
					}
					return &apptest.Reply{Text: `{"goes_on": false}`}
				}
				return nil
			}
			f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
				f.say(ctx, c, asideWork)
				f.say(ctx, c, asideQuestion)
				if _, err := c.Submit(agent.Prompt{Hidden: true, Own: true, Source: app.SourceAway, Text: "The user is away: take the next step of the work."}); err != nil {
					t.Errorf("the session's own prompt could not be sent: %v", err)
				}
				if err := c.Wait(ctx); err != nil {
					t.Errorf("waiting for the session's own turn: %v", err)
				}
				f.say(ctx, c, asideMore)
				// Asked once: a second message finds nothing to give back.
				f.say(ctx, c, "ok")
				c.Quit("prompt_input_exit")
				return 0
			}, "-y")
			res.wantCode(t, 0)
			w.script.done()

			reqs := w.script.requests()
			if len(reqs) != 7 {
				t.Fatalf("the session made %d requests, want 7", len(reqs))
			}
			// The work went on without the question.
			hasNot(t, "the request of the session's own work", wholeOf(reqs[4]), "tallest mountain", "Kilimanjaro")
			more := lastUserOf(reqs[5])
			told := strings.Join(f.noticed(0), "\n")
			if goesOn {
				has(t, "the message that goes on with it", more,
					"Before the work went on, the user and you had this exchange beside it:\nthe user:\n  "+asideQuestion+"\nyou:\n  "+asideAnswer+"\n",
					"It was removed from your context, and the user's message may go on with it.", asideMore)
				has(t, "what the person was told", told, "had left the model's context when the work went on. Your message seems to go on with it, so the model is given that exchange's words again.")
			} else {
				hasNot(t, "the message that does not go on with it", more, "Before the work went on", "Kilimanjaro")
				hasNot(t, "what the person was told", told, "is given that exchange's words again")
			}
			if n := w.script.sides(sideNext); len(n) != 1 {
				t.Errorf("a next message was checked %d times, want once: the message after the work went on", len(n))
			}
			hasNot(t, "the message after that", lastUserOf(reqs[6]), "Before the work went on")
		})
	}
}

// A side question answered in words alone has no call for the second
// question to be about: whatever a check says of that, a plain "it is
// beside the work" makes it an aside.
func TestSideQuestionInWordsAloneNeedsNoWordOfItsCalls(t *testing.T) {
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says("Going on with the rename."),
	)...)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideAside:
			if strings.Contains(lastUserOf(r), asideBack) {
				return &apptest.Reply{Text: needsJSON(needsAll)}
			}
			// (As a model answers that copies the example it was shown.)
			return &apptest.Reply{Text: `{"beside": true, "calls_needed": true}`}
		case sideNext:
			return &apptest.Reply{Text: `{"goes_on": false}`}
		}
		return nil
	}
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	if cuts := w.asideEntries(w.Sessions()[0]); len(cuts) != 1 {
		t.Errorf("the session's file has %d aside entries, want 1", len(cuts))
	}
	has(t, "what the person was told", strings.Join(f.noticed(0), "\n"), asideLeftLine)
}

// The same two answers about an exchange that called a tool are in doubt:
// beside the work, and what its calls returned needed all the same. A doubt
// leaves the view as it is.
func TestSideQuestionWithCallsNeedsBothAnswersPlain(t *testing.T) {
	const question = "what does facts.txt say?"
	w := newWorld(t, append(asidePlan(),
		reply(call("c3", "Read", map[string]any{"file_path": "facts.txt"})),
		says("It says the answer is forty-two."),
		says("Going on with the rename."),
	)...)
	w.Write("facts.txt", "the answer is forty-two\n")
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAside && strings.Contains(lastUserOf(r), question) {
			return &apptest.Reply{Text: `{"beside": true, "calls_needed": true}`}
		}
		return nil
	}
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, question)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	path := w.Sessions()[0]
	if a, b := w.asideEntries(path), w.answeredEntries(path); len(a)+len(b) != 0 {
		t.Errorf("the session's file has %d aside entries and %d answered entries, want none", len(a), len(b))
	}
	hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), "Side question", asideLeftLine)
}

// An errand that edits a file the session had read before the turn began
// is no aside, whatever a check says of it: the file is the work's.
func TestErrandOnAFileTheWorkHadReadStays(t *testing.T) {
	const errand = "by the way, make greet.txt say hey for now"
	w := newWorld(t, append([]apptest.Reply{
		reply(memCall("c1", `mem.Todo("rename the greeting", "change hello to hi in greet.txt").Push()`)),
		reply(memCall("c2", `mem.Next()`)),
		reply(call("c2b", "Read", map[string]any{"file_path": "greet.txt"})),
		says(asideStand),
	},
		reply(call("c3", "Write", map[string]any{"file_path": "greet.txt", "content": "hey\n"})),
		says("Done: greet.txt says hey."),
		says("Going on with the rename."),
	)...)
	w.Write("greet.txt", "hello\n")
	w.script.onSide = asideSides()
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, errand)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	has(t, "the last request", wholeOf(reqs[len(reqs)-1]), errand, "Done: greet.txt says hey.")
	if cuts := w.asideEntries(w.Sessions()[0]); len(cuts) != 0 {
		t.Errorf("the session's file has an aside entry: %+v", cuts)
	}
	// Nothing was asked: it changed something and cannot be beside the work.
	if a := w.asideChecks(errand); a != 0 {
		t.Errorf("the exchange was asked about %d times, want 0", a)
	}
	hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), "Side request", "Side question", asideLeftLine)
}

// A look or two that returned little is not worth the check that would take
// it: with no work in hand nothing is asked, and it stays.
func TestSmallLookupIsNotWorthPoppingWithItsAnswer(t *testing.T) {
	const question = "which word does greet.txt hold?"
	w := newWorld(t,
		reply(call("c1", "Read", map[string]any{"file_path": "greet.txt"})),
		says("It holds the word hello."),
		says("Four."),
	)
	w.Write("greet.txt", "hello\n")
	w.script.onSide = needsOf(needsWords)
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, question)
		f.say(ctx, c, "thanks. now, what is two plus two?")
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	if a, n := w.script.sides(sideAside), w.script.sides(sideNext); len(a)+len(n) != 0 {
		t.Errorf("the exchange was asked about %d times and a next message %d times, want neither", len(a), len(n))
	}
	path := w.Sessions()[0]
	if a, b := w.asideEntries(path), w.answeredEntries(path); len(a)+len(b) != 0 {
		t.Errorf("the session's file has %d aside entries and %d answered entries, want none", len(a), len(b))
	}
	reqs := w.script.requests()
	found := false
	for _, m := range messagesOf(reqs[len(reqs)-1]) {
		found = found || m.role == "tool" && strings.Contains(m.text, "hello")
	}
	if !found {
		t.Errorf("the read is gone from the last request:\n%s", conversation(reqs[len(reqs)-1]))
	}
}

// A file that only a side request touched is not the work's once that
// request is cut: a later errand on the same file can be a side request
// again.
func TestSecondErrandOnAFileOnlyAnErrandTouchedIsASideRequestAgain(t *testing.T) {
	const (
		first  = "by the way, put the word milk into list.txt for me"
		second = "and add the word eggs to list.txt for me"
	)
	w := newWorld(t, append(asidePlan(),
		reply(call("c3", "Write", map[string]any{"file_path": "list.txt", "content": "milk\n"})),
		says("Done: list.txt says milk."),
		says("Going on with the rename."),
		reply(call("c4", "Read", map[string]any{"file_path": "list.txt"})),
		reply(call("c5", "Write", map[string]any{"file_path": "list.txt", "content": "milk\neggs\n"})),
		says("Done: list.txt says milk and eggs."),
		says("Going on with the rename again."),
	)...)
	w.script.onSide = asideSides()
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, first)
		f.say(ctx, c, asideBack)
		f.say(ctx, c, second)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	if got := w.Read("list.txt"); got != "milk\neggs\n" {
		t.Errorf("list.txt = %q", got)
	}
	cuts := w.asideEntries(w.Sessions()[0])
	if len(cuts) != 2 || !strings.Contains(cuts[1].Result, "In it you edited list.txt.") {
		t.Fatalf("the aside entries of the session's file: %+v, want the two errands", cuts)
	}
	told := strings.Join(f.noticed(0), "\n")
	has(t, "what the person was told", told, "Side request \""+first+"\"", "Side request \""+second+"\"")
}

// longReport is an answer of more characters than a check reads of an
// exchange, which ends in "That is all."
func longReport() string {
	return "Here is where things stand.\n" + strings.Repeat("All is well with this part. ", 230) + "\nThat is all."
}

// An exchange longer than a check reads is no aside, whatever a check
// would say of it: it would be cut on a part of it, and the rest would go
// unread. (A fourth review, 20 December 2026: of a long report a check was
// shown how it began and ended, and the one sentence that made it the
// work's stood in the middle.)
func TestExchangeTooLongToBeReadWholeIsNoAside(t *testing.T) {
	const question = "how is it going?"
	report := longReport()
	if (prompt.AsideInput{Parts: []prompt.AsidePart{{Asked: []string{question}, Said: report}}}).Whole() {
		t.Fatal("the case wants an exchange longer than a check reads whole")
	}
	w := newWorld(t, append(asidePlan(),
		says(report),
		says("Going on with the rename."),
	)...)
	w.script.onSide = asideSides()
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, question)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	// (In words alone it cannot be popped with its answer either: nothing
	// is asked of it.)
	if n := w.asideChecks(question); n != 0 {
		t.Errorf("an exchange too long to be read whole was put to a check %d times", n)
	}
	reqs := w.script.requests()
	has(t, "the request that goes back to the work", wholeOf(reqs[len(reqs)-1]), question, "That is all.", asideBack)
	path := w.Sessions()[0]
	if cuts := append(w.asideEntries(path), w.answeredEntries(path)...); len(cuts) != 0 {
		t.Errorf("the session's file has a cut of it: %+v", cuts)
	}
	hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), "Side question", asideLeftLine)
}

// Such an exchange can still be popped with its answer: all its words
// stay then, so a check that read them in short takes none of them.
func TestLongExchangeIsStillPoppedWithItsAnswer(t *testing.T) {
	const question = "how is it going, and what does greet.txt hold?"
	report := longReport()
	w := newWorld(t, append(asidePlan(),
		reply(call("c3", "Read", map[string]any{"file_path": "greet.txt"})),
		says(report),
		says("Going on with the rename."),
	)...)
	w.Write("greet.txt", asideLong("hello"))
	// (A check that calls it beside the work, as one that reads a part of
	// it might.)
	w.script.onSide = asideSides()
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, question)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	checks := 0
	for _, r := range w.script.sides(sideAside) {
		if shown := lastUserOf(r); strings.Contains(shown, question) {
			checks++
			has(t, "what the check of a long exchange was shown", shown, "Here is where things stand.", "…", "That is all.")
		}
	}
	if checks != 1 {
		t.Errorf("the exchange was put to a check %d times, want 1", checks)
	}
	reqs := w.script.requests()
	last := reqs[len(reqs)-1]
	has(t, "the request that goes back to the work", wholeOf(last), question, "Here is where things stand.", "That is all.", asideBack,
		"Removed from your context, now that the exchange above is answered: the 1 tool call in it (Read 1)")
	for _, m := range messagesOf(last) {
		if m.role == "tool" && strings.Contains(m.text, "quick brown fox") || slices.Contains(m.names, "Read") {
			t.Errorf("a call of the exchange is still in the request:\n%s", m.raw)
		}
	}
	path := w.Sessions()[0]
	if cuts := w.asideEntries(path); len(cuts) != 0 {
		t.Errorf("the session's file has an aside entry: %+v", cuts)
	}
	if cuts := w.answeredEntries(path); len(cuts) != 1 {
		t.Errorf("the session's file has %d answered entries, want 1", len(cuts))
	}
	hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), "Side question")
}

// The checks of an aside read all of it: what the agent said between its
// calls, and the whole of a long answer, its middle too. So does the check
// of the message that comes next.
func TestChecksOfAnAsideReadAllOfIt(t *testing.T) {
	const (
		question = "how is it going?"
		narrated = "Let me look at where the todo stands."
		middle   = "One thing stands out: nothing has been renamed yet."
	)
	report := "Here is where things stand.\n" + strings.Repeat("All is well with this part. ", 60) + "\n" + middle + "\n" + strings.Repeat("Nothing else to report here. ", 60) + "\nThat is all."
	w := newWorld(t, append(asidePlan(),
		apptest.Reply{Text: narrated, Calls: []apptest.Call{memCall("c3", `mem.Show()`)}},
		says(report),
		says("Going on with the rename."),
	)...)
	w.script.onSide = asideSidesOf(question)
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, question)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	checks := 0
	for _, r := range w.script.sides(sideAside) {
		if shown := lastUserOf(r); strings.Contains(shown, question) {
			checks++
			has(t, "what the check was shown", shown, "the user:\n  "+question+"\nthe agent:\n  "+narrated+"\n  Here is where things stand.", middle, "That is all.")
			hasNot(t, "what the check was shown", shown, "…")
		}
	}
	next := w.script.sides(sideNext)
	if checks != 1 || len(next) != 1 {
		t.Fatalf("the exchange was put to its check %d times and a next message %d times, want 1 and 1", checks, len(next))
	}
	shown := lastUserOf(next[0])
	has(t, "what the check of the next message was shown", shown, question, narrated, "Here is where things stand.", middle, "That is all.", asideBack)
	hasNot(t, "what the check of the next message was shown", shown, "…")
	reqs := w.script.requests()
	hasNot(t, "the request that goes back to the work", wholeOf(reqs[len(reqs)-1]), question, middle, "That is all.")
	if cuts := w.asideEntries(w.Sessions()[0]); len(cuts) != 1 {
		t.Errorf("the session's file has %d aside entries, want 1", len(cuts))
	}
	has(t, "what the person was told", strings.Join(f.noticed(0), "\n"), "Side question \""+question+"\"", asideLeftLine)
}

// An exchange that the session's file holds open as an older gnosh noted
// it, without its turns, is let go: a check would read less of it than
// one now must before it is cut. The person, who was told it would leave,
// is told that it stays.
func TestSideQuestionNotedByAnOlderGnoshIsLetGo(t *testing.T) {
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
	var rec map[string]json.RawMessage
	if err := json.Unmarshal([]byte(w.asideOpen(path)), &rec); err != nil || rec["parts"] == nil || !strings.Contains(string(rec["parts"]), asideAnswer) {
		t.Fatalf("the open aside in the session's record does not hold its turns: %q (%v)", w.asideOpen(path), err)
	}
	// As a gnosh before the turns were kept wrote it: where it begins under
	// "from", and no turns.
	if rec["at"] == nil || rec["from"] != nil {
		t.Fatalf("the open aside is not kept as this gnosh keeps it: %s", w.asideOpen(path))
	}
	rec["from"] = rec["at"]
	delete(rec, "at")
	delete(rec, "parts")
	old, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	ts, err := transcript.New(w.DataDir()).OpenPath(context.Background(), path, false)
	if err != nil {
		t.Fatalf("the session's file could not be opened to write to: %v", err)
	}
	if _, err := ts.Append(transcript.MetaEntry(metaAside, string(old))); err != nil {
		t.Fatalf("the older record could not be written: %v", err)
	}
	ts.Close()
	before := len(w.script.sides(sideNext))

	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y", "-c")
	res.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	has(t, "the request after the restart", conversation(reqs[len(reqs)-1]), asideQuestion, asideAnswer, asideBack)
	if cuts := w.asideEntries(path); len(cuts) != 0 {
		t.Errorf("the session's file has an aside entry: %+v", cuts)
	}
	if open := w.asideOpen(path); open != "" {
		t.Errorf("the exchange is still noted as open: %s", open)
	}
	if n := len(w.script.sides(sideNext)) - before; n != 0 {
		t.Errorf("the next message was put to a check %d times, of an exchange that is let go", n)
	}
	told := strings.Join(f.noticed(0), "\n")
	hasNot(t, "what the person was told", told, asideLeftLine)
	has(t, "what the person was told", told, "Side question \""+asideQuestion+"\" stays in the model's context after all: an older gnosh noted it, and this one cuts only what it noted itself.")
}

// A side question the person was told of, which the message that goes on
// with it turns into an exchange whose words are needed, is said to stay
// with its words: no check found it "not beside the work" in so many
// words, and only the calls behind it may still leave.
func TestSideQuestionThatGoesOnAsAnAnsweredExchangeIsSaidToStayWithItsWords(t *testing.T) {
	const more = "and which word does greet.txt hold right now?"
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		reply(call("c3", "Read", map[string]any{"file_path": "greet.txt"})),
		says("It holds the word hello."),
		says("Going on with the rename."),
	)...)
	w.Write("greet.txt", asideLong("hello"))
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		shown := lastUserOf(r)
		switch kind {
		case sideAside:
			switch {
			case strings.Contains(shown, asideBack):
				return &apptest.Reply{Text: needsJSON(needsAll)}
			case strings.Contains(shown, more):
				return &apptest.Reply{Text: needsJSON(needsWords)}
			}
			return &apptest.Reply{Text: needsJSON(needsNothing)}
		case sideNext:
			if _, next, _ := strings.Cut(shown, "The new message:"); strings.Contains(next, more) {
				return &apptest.Reply{Text: `{"goes_on": true}`}
			}
			return &apptest.Reply{Text: `{"goes_on": false}`}
		}
		return nil
	}
	var toldAsItWentOn string
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		from := f.mark()
		f.say(ctx, c, more)
		toldAsItWentOn = strings.Join(f.noticed(from), "\n")
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	has(t, "what the person was told as the message that went on with it was answered", toldAsItWentOn,
		"Side question \""+asideQuestion+"\" stays in the model's context after all, with its words: only the tool calls behind it may leave.")
	// The check of the turn that went on was shown the first turn whole.
	checks := 0
	for _, r := range w.script.sides(sideAside) {
		if shown := lastUserOf(r); strings.Contains(shown, more) {
			checks++
			has(t, "what the check of the turn that went on was shown", shown,
				"the user:\n  "+asideQuestion+"\nthe agent:\n  "+asideAnswer+"\nthe user:\n  "+more+"\nthe agent:\n  It holds the word hello.")
		}
	}
	if checks != 1 {
		t.Errorf("the turn that went on with the aside was put to a check %d times, want 1", checks)
	}
	reqs := w.script.requests()
	last := reqs[len(reqs)-1]
	has(t, "the request that goes back to the work", wholeOf(last), asideQuestion, asideAnswer, more, "It holds the word hello.", asideBack)
	for _, m := range messagesOf(last) {
		if m.role == "tool" && strings.Contains(m.text, "quick brown fox") || slices.Contains(m.names, "Read") {
			t.Errorf("the call of the exchange is still in the request:\n%s", m.raw)
		}
	}
	path := w.Sessions()[0]
	if cuts := w.asideEntries(path); len(cuts) != 0 {
		t.Errorf("the session's file has an aside entry: %+v", cuts)
	}
	if cuts := w.answeredEntries(path); len(cuts) != 1 || cuts[0].Label != asideQuestion {
		t.Errorf("the answered entries of the session's file: %+v, want one from the side question on", cuts)
	}
	told := strings.Join(f.noticed(0), "\n")
	has(t, "what the person was told", told, "The 1 tool call behind the answer to \""+asideQuestion+"\" left the model's context as the conversation goes on")
	hasNot(t, "what the person was told", told, "Your side question")
}

// A side question that grows, over a message that goes on with it, past
// what a check reads whole is no aside any more: no check is asked, and
// the person, who was told it would leave, is told why it stays.
func TestSideQuestionThatGrowsPastWhatACheckReadsStays(t *testing.T) {
	report := longReport()
	w := newWorld(t, append(asidePlan(),
		says(asideAnswer),
		says(report),
		says("Going on with the rename."),
	)...)
	w.script.onSide = asideSides(asideMore)
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, asideQuestion)
		f.say(ctx, c, asideMore)
		f.say(ctx, c, asideBack)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	if n := w.asideChecks(asideMore); n != 0 {
		t.Errorf("the exchange that grew too long was put to a check %d times", n)
	}
	reqs := w.script.requests()
	has(t, "the request that goes back to the work", wholeOf(reqs[len(reqs)-1]), asideQuestion, asideAnswer, asideMore, "That is all.", asideBack)
	path := w.Sessions()[0]
	if cuts := append(w.asideEntries(path), w.answeredEntries(path)...); len(cuts) != 0 {
		t.Errorf("the session's file has a cut of it: %+v", cuts)
	}
	told := strings.Join(f.noticed(0), "\n")
	has(t, "what the person was told", told, "Side question \""+asideQuestion+"\" stays in the model's context after all: it grew past what a check reads whole.")
	hasNot(t, "what the person was told", told, asideLeftLine, "was not found to be a side question")
}

// A side question given back is given back whole, the middle of a long
// answer too, while the check that decides it is shown the exchange in
// short: its answer cuts nothing, and one that comes late gives nothing
// back.
func TestSideQuestionIsGivenBackWholeOnACheckShownItInShort(t *testing.T) {
	const (
		question = "how is it going?"
		middle   = "One thing stands out: nothing has been renamed yet."
		more     = "and what stood out, again?"
	)
	report := "Here is where things stand.\n" + strings.Repeat("All is well with this part. ", 60) + "\n" + middle + "\n" + strings.Repeat("Nothing else to report here. ", 60) + "\nThat is all."
	w := newWorld(t, append(asidePlan(),
		says(report),
		says("Nothing more to do here."),
		says("That nothing has been renamed yet."),
	)...)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideAside:
			if shown := lastUserOf(r); strings.Contains(shown, question) && !strings.Contains(shown, more) {
				return &apptest.Reply{Text: needsJSON(needsNothing)}
			}
			return &apptest.Reply{Text: needsJSON(needsAll)}
		case sideNext:
			return &apptest.Reply{Text: `{"goes_on": true}`}
		}
		return nil
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, asideWork)
		f.say(ctx, c, question)
		if _, err := c.Submit(agent.Prompt{Hidden: true, Own: true, Source: app.SourceAway, Text: "The user is away: take the next step of the work."}); err != nil {
			t.Errorf("the session's own prompt could not be sent: %v", err)
		}
		if err := c.Wait(ctx); err != nil {
			t.Errorf("waiting for the session's own turn: %v", err)
		}
		f.say(ctx, c, more)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	next := w.script.sides(sideNext)
	if len(next) != 1 {
		t.Fatalf("a next message was checked %d times, want once", len(next))
	}
	shown := lastUserOf(next[0])
	has(t, "what the check of the message was shown", shown, question, "Here is where things stand.", "…", "That is all.", more)
	hasNot(t, "what the check of the message was shown", shown, middle)
	reqs := w.script.requests()
	back := lastUserOf(reqs[len(reqs)-1])
	has(t, "the message that goes on with it", back,
		"Before the work went on, the user and you had this exchange beside it:\nthe user:\n  "+question+"\nyou:\n  Here is where things stand.",
		middle, "That is all.\nIt was removed from your context, and the user's message may go on with it.", more)
	hasNot(t, "the message that goes on with it", back, "…")
	// The check of the turn that went on with it is shown what the model
	// was given back, whole.
	checks := 0
	for _, r := range w.script.sides(sideAside) {
		if shown := lastUserOf(r); strings.Contains(shown, more) {
			checks++
			has(t, "what the check of the turn that went on was shown", shown, question, middle, more, "That nothing has been renamed yet.")
		}
	}
	if checks != 1 {
		t.Errorf("the turn that went on with the aside was put to a check %d times, want 1", checks)
	}
}
