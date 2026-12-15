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
)

// The tests of a reply held to its word (goeson.go, spec/DECISIONS.md item
// 447). Jae, 15 December 2026, of his chat on a machine at home: "ssh
// studio said it was continuing work but i saw nothing in the UX", and then
// "i had to make it continue".

// The words the send-back of a reply that says work goes on begins with,
// and the line that tells the person it has stopped all the same.
const (
	wordSentBack = "Your reply tells the user that work goes on: "
	wordStopped  = "The work has stopped, though the reply says it goes on"
)

// alsoSays is the check's answer that gives every ask it was shown the same
// verdict, and the words of the reply that say work goes on, which nothing
// on the list is doing.
func alsoSays(r apptest.Request, verdict, reason string, goesOn any) *apptest.Reply {
	return keptBy(r, verdict, reason, goesOn, "none")
}

// keptBy is alsoSays, with what is doing that work.
func keptBy(r apptest.Request, verdict, reason string, goesOn, by any) *apptest.Reply {
	var v map[string]any
	_ = json.Unmarshal([]byte(verdicts(r, verdict, reason).Text), &v)
	v["goes_on"], v["by"] = goesOn, by
	raw, _ := json.Marshal(v)
	return &apptest.Reply{Text: string(raw)}
}

// turnsEnded is how many turns the front end was told have ended.
func (f *front) turnsEnded() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, ev := range f.events {
		if _, ok := ev.(*agent.TurnEndEvent); ok {
			n++
		}
	}
	return n
}

// His case, in other words. The session works through experiments, and he
// asks it something in between. The reply answers him and ends by saying
// that the work goes on. On the old code the turn ended there with nothing
// running, and his next message had to send it on. Now the check that finds
// his question answered also finds that the reply says so, and the model is
// sent back to that work in the same turn; and again when the reply after a
// stretch of it says that more comes next, though no message of his is open
// by then. The turn ends on the reply that says nothing of the kind.
func TestReplyThatSaysWorkGoesOnIsHeldToIt(t *testing.T) {
	const (
		question = "is the domain live yet?"
		first    = "The experiments go on meanwhile: the second one next."
		second   = "Next I run the third."
	)
	w := newWorld(t,
		reply(memCall("c1", `mem.Todo("run the experiments", "the first experiment").Push()`)),
		says("I stand in the experiments."),
		// His question, and a word about the work.
		says("Not yet: the registry has not picked it up.\n\n"+first),
		// Sent back: a stretch of it.
		reply(call("c2", "Write", map[string]any{"file_path": "second.txt", "content": "42\n"})),
		says("The second experiment gives 42. "+second),
		// Sent back again: the next one.
		reply(call("c3", "Write", map[string]any{"file_path": "third.txt", "content": "43\n"})),
		says("The third gives 43. That was the last one."),
	)
	checks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		checks++
		switch checks {
		case 1:
			return verdicts(r, "answered", "the plan was made and entered")
		case 2:
			return alsoSays(r, "answered", "the reply says not yet", first)
		case 3:
			return alsoSays(r, "answered", "", second)
		}
		return alsoSays(r, "answered", "", "")
	}
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "run the experiments, one after another")
		f.say(ctx, c, question)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	if a, b := w.Read("second.txt"), w.Read("third.txt"); a != "42\n" || b != "43\n" {
		t.Errorf("second.txt = %q and third.txt = %q: the work the reply said goes on did not", a, b)
	}
	if n := f.turnsEnded(); n != 2 {
		t.Errorf("%d turns ended, want his two: the work goes on in the turn of his question", n)
	}

	reqs := w.script.requests()
	if len(reqs) != 7 {
		t.Fatalf("the session made %d requests, want 7", len(reqs))
	}
	has(t, "the first send-back", lastUser(t, reqs[3]), wordSentBack+`"`+first+`"`, "the turn ends with your reply", "Go on with that work now")
	has(t, "the second send-back", lastUser(t, reqs[5]), wordSentBack+`"`+second+`"`)

	sides := w.script.sides(sideAsks)
	if len(sides) != 4 {
		t.Fatalf("%d checks, want one for his first message and three for the turn of his question", len(sides))
	}
	// The check is told what runs beside the conversation: nothing. And
	// with his question closed it is asked about the reply alone.
	has(t, "what the second check was shown", lastUser(t, sides[1]), question, "What runs beside the conversation, and goes on by itself:\n(nothing)")
	if asked := checked(sides[2]); len(asked) != 0 {
		t.Errorf("the check after the first stretch was shown the messages %q, want none: his question is closed", asked)
	}
	hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), wordStopped)
}

// An order that is long work itself: after each stretch the check finds it
// not done, and the reply says that the next one comes. The turn goes on
// through all of them, and the person is not told on the way that the order
// waits for them, as they are of one found not done three times: the work
// goes on. After the last stretch the order is checked again, found done and
// closed, and they are told that.
func TestLongOrderIsNotSetAsideWhileItGoesOn(t *testing.T) {
	const order = "run the five experiments, one after another"
	names := []string{"one", "two", "three", "four", "five"}
	next := func(i int) string { return "Next I run number " + names[i] + "." }
	var replies []apptest.Reply
	for i, name := range names {
		said := "Number " + name + " is done."
		if i+1 < len(names) {
			said += " " + next(i+1)
		}
		replies = append(replies, reply(call("c-"+name, "Write", map[string]any{"file_path": name + ".txt", "content": "42\n"})), says(said))
	}
	w := newWorld(t, replies...)
	checks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		if checks++; checks < len(names) {
			return alsoSays(r, "not done", "some of the five are left to run", next(checks))
		}
		return alsoSays(r, "done", "all five files were written", "")
	}
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, order)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	if n := f.turnsEnded(); n != 1 {
		t.Errorf("%d turns ended, want the order's alone", n)
	}
	told := strings.Join(f.noticed(0), "\n")
	hasNot(t, "what the person was told", told, "Still not done", "It waits for you", wordStopped)
	has(t, "what the person was told", told, "Done: \""+order+"\"", "all five files were written")
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 0 {
		t.Errorf("the order is still open: %v", open)
	}
}

// A model that only says so again is sent back twice and no more: the turn
// ends, and the person is told that the work has stopped, whatever the
// reply says. A tool called in between would have counted as work.
func TestReplyThatOnlySaysWorkGoesOnIsSentBackTwice(t *testing.T) {
	const words = "the work goes on"
	w := newWorld(t,
		says("Noted, and "+words+"."),
		says("Yes, "+words+"."),
		says("As I said, "+words+"."),
	)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAsks {
			return alsoSays(r, "answered", "the port is noted", words)
		}
		return nil
	}
	r := w.run("-y", "-p", "the shared port is 8080")
	r.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	if len(reqs) != 3 {
		t.Fatalf("the session made %d requests, want the message's and two send-backs", len(reqs))
	}
	for i := 1; i <= 2; i++ {
		has(t, "send-back", lastUser(t, reqs[i]), wordSentBack+`"`+words+`"`)
	}
	if n := strings.Count(r.err, wordStopped+` ("`+words+`")`); n != 1 {
		t.Errorf("the person was told %d times that the work has stopped, want once:\n%s", n, r.err)
	}
}

// The same of an order: found not done each time, with nothing done but the
// reply saying that the work goes on, the model is sent back twice in all,
// by whichever of the two, and not twice by each.
func TestOrderThatIsOnlyTalkedOfIsSentBackTwiceInAll(t *testing.T) {
	const order, words = "write bye to notes.txt", "I go on with it now"
	w := newWorld(t,
		says("Sure. "+words+"."),
		says("On it. "+words+"."),
		says("Right. "+words+"."),
	)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAsks {
			return alsoSays(r, "not done", "notes.txt was never written", words)
		}
		return nil
	}
	r := w.run("-y", "-p", order)
	r.wantCode(t, 0)
	w.script.done()
	if n := len(w.script.requests()); n != 3 {
		t.Errorf("the session made %d requests, want the order's and two send-backs", n)
	}
	if n := strings.Count(r.err, wordStopped); n != 1 {
		t.Errorf("the person was told %d times that the work has stopped, want once:\n%s", n, r.err)
	}
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 1 {
		t.Errorf("the record of open asks: %v, want the order", open)
	}
}

// Only words that stand in the reply send the model back: what the check
// made up, or wrote in place of nothing, does not. And an answer whose
// goes_on is no text is still read for its verdicts.
func TestOnlyWhatTheReplySaysSendsItBack(t *testing.T) {
	for name, goesOn := range map[string]any{
		"words the reply never said": "I will keep working on the rest of the plan",
		"a word for nothing":         "none",
		"a yes":                      true,
		"null":                       nil,
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, says("It listens on 8080 (main.go:12)."))
			w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
				if kind == sideAsks {
					return alsoSays(r, "answered", "the reply names the port", goesOn)
				}
				return nil
			}
			r := w.run("-y", "-p", "which port does the server listen on?")
			r.wantCode(t, 0)
			w.script.done()
			if n := len(w.script.requests()); n != 1 {
				t.Errorf("the session made %d requests, want the question's one", n)
			}
			hasNot(t, "stderr", r.err, wordStopped, "could not run")
			if open := w.askBookOf(w.Sessions()[0]); len(open) != 0 {
				t.Errorf("the question is still open: %v", open)
			}
		})
	}
}

// The check is shown what runs beside the conversation, a command in the
// background by what it is for and a prompt the model scheduled with when it
// comes, and a reply about one of them is let stand: the work it says goes on
// does.
func TestReplyAboutWhatRunsIsLetStand(t *testing.T) {
	w := newWorld(t,
		reply(
			call("c1", "Bash", map[string]any{"command": untilGo, "description": "wait for the domain", "run_in_background": true}),
			call("c2", "CronCreate", map[string]any{"cron": "0 * * * *", "prompt": "look at the domain again", "recurring": true}),
		),
		says("The watch runs on, and I look again every hour."),
	)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAsks {
			return keptBy(r, "in progress", "it waits for the domain", "The watch runs on", "bg1")
		}
		return nil
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "tell me when the domain is live")
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	sides := w.script.sides(sideAsks)
	if len(sides) != 1 {
		t.Fatalf("%d checks, want one", len(sides))
	}
	inOrder(t, "what the check was shown", lastUser(t, sides[0]),
		"What runs beside the conversation, and goes on by itself:",
		"bg1 (wait for the domain)",
		`"0 * * * *"`, "look at the domain again",
		"The end of the conversation:")
}

// A turn of the session's own work is not held to its reply: the next
// stretch of that work comes by itself, and the person reads of it later.
func TestOwnWorkIsNotSentBackForItsReply(t *testing.T) {
	const words = "The second banner comes next."
	w := newWorld(t,
		says("I will change the banner's color."),
		reply(call("c1", "Write", map[string]any{"file_path": "banner.txt", "content": "red\n"})),
		says("The first banner is red. "+words),
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		if len(w.script.side[sideAsks]) == 1 {
			// (The order stays open for the session's own work.)
			return &apptest.Reply{Text: "I cannot tell from this."}
		}
		return alsoSays(r, "in progress", "one banner is left", words)
	}
	clk := &askClock{now: time.Date(2026, 12, 15, 2, 0, 0, 0, time.Local)}
	f, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "make the banners red")
		clk.add(6 * time.Minute)
		c.Away()
		if err := c.Wait(ctx); err != nil {
			t.Errorf("waiting for the session's own turn: %v", err)
		}
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	if n := len(w.script.requests()); n != 3 {
		t.Errorf("the session made %d requests, want the order's one and its own two", n)
	}
	hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), wordStopped)
}

// The check's answer is read for words that say work goes on which nothing
// is doing: what it names as doing it counts when it is on the list of what
// runs, by its first word, however that is written, and not when it is not.
func TestWhatDoesTheWorkIsReadFromTheList(t *testing.T) {
	beside := []string{"bg4 (make release)", `3f2a  "*/10 * * * *"  recurring, next run 12:40: look whether the domain is live`}
	for _, c := range []struct{ answer, want string }{
		{`{"asks": [], "goes_on": "the experiments go on", "work": "the experiments", "by": "none"}`, "the experiments go on"},
		{`{"asks": [], "goes_on": "I'll pick it up when it ends", "work": "the release", "by": "bg4"}`, ""},
		{`{"asks": [], "goes_on": "I look again in ten minutes", "by": "- 3f2a \"*/10 * * * *\""}`, ""},
		{"{\"goes_on\": \"the build goes on\", \"by\": \"`bg4` (make release)\"}", ""},
		{`{"goes_on": "the experiments go on", "by": "bg9"}`, "the experiments go on"},
		{`{"goes_on": "the experiments go on", "by": ""}`, "the experiments go on"},
		{`{"goes_on": "the experiments go on"}`, "the experiments go on"},
		{`{"goes_on": "", "by": "none"}`, ""},
		{`{"asks": []}`, ""},
		{"I cannot tell.", ""},
	} {
		if got := goesOnOf(c.answer, beside); got != c.want {
			t.Errorf("goesOnOf(%s) = %q, want %q", c.answer, got, c.want)
		}
	}
}

// The words the check copies from the reply are looked for there: marks and
// case are passed over, and three words in a row are enough of a longer
// quote, since a small model copies loosely. One copied the words of the
// reply before, about work that was done by then.
func TestWordsOfTheReplyAreFound(t *testing.T) {
	const reply = "Not yet: the registry has not picked it up.\n\n**The experiments** continue meanwhile — the second one next."
	for words, want := range map[string]bool{
		"The experiments continue meanwhile — the second one next.": true,
		"the experiments continue meanwhile":                        true,
		"All the experiments continue, the next one first":          true,
		"continue meanwhile":                                        true,
		"The agent says that it will keep working":                  false,
		"the reply does not say so":                                 false,
		"I run the first of them now":                               false,
		"none":                                                      false,
		"":                                                          false,
		" . ":                                                       false,
	} {
		if got := saidIn(reply, words); got != want {
			t.Errorf("saidIn(%q) = %v, want %v", words, got, want)
		}
	}
	// A language written without blanks.
	if !saidIn("还没有。实验继续进行,下一个是第二个。", "实验继续进行") {
		t.Error("words of a language without blanks are not found")
	}
}
