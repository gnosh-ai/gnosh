package memjoin

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The tests of the person's asks (asks.go, spec/DECISIONS.md item 435).
// Jae, 12 December 2026, of his chat on a machine at home: "why did [his
// chat] not do what i asked it to do, until i just recently nudged it, and
// what is your fix?"; to the fix: "yes".

// The words the send-back of an ask not done begins with, and the line the
// mem line names the open asks with.
const (
	askSentBack = "Not done yet, the check of the user's messages found:"
	askListed   = "Still open in mem from the user's earlier messages, oldest first: "
)

// asksChecked lists, for each check of the person's asks so far, the asks
// it was shown.
func (w *world) asksChecked() [][]string {
	var out [][]string
	for _, r := range w.script.sides(sideAsks) {
		out = append(out, checked(r))
	}
	return out
}

// askBookOf reads the newest record of the person's open asks that the
// session's file at path keeps: each ask's name, words and what the check
// last found of it.
func (w *world) askBookOf(path string) []map[string]any {
	w.t.Helper()
	var book struct {
		Open []map[string]any `json:"open"`
	}
	found := false
	for _, e := range w.session(path).Entries() {
		if e.Type == transcript.TypeMeta && e.Key == "mem.asks" {
			book.Open = nil
			if err := json.Unmarshal([]byte(e.Value), &book); err != nil {
				w.t.Fatalf("the record of the asks does not read: %v\n%s", err, e.Value)
			}
			found = true
		}
	}
	if !found {
		w.t.Fatalf("the session's file keeps no record of the person's asks")
	}
	return book.Open
}

// verdictsInTurn is the check's answer that gives the asks it was shown the
// verdicts given, in the order shown: each a verdict and its reason, and
// what one in progress waits on as a careful check names it (askWaitsOn).
func verdictsInTurn(r apptest.Request, each ...[2]string) *apptest.Reply {
	type entry struct {
		Name    string `json:"name"`
		Verdict string `json:"verdict"`
		WaitsOn string `json:"waits_on,omitempty"`
		Reason  string `json:"reason"`
	}
	var list []entry
	for i, name := range checked(r) {
		if i < len(each) {
			list = append(list, entry{name, each[i][0], askWaitsOn(r, each[i][0]), each[i][1]})
		}
	}
	raw, _ := json.Marshal(map[string]any{"asks": list})
	return &apptest.Reply{Text: string(raw)}
}

// memShows is what gnosh mem show prints of name.
func (w *world) memShows(name string) string {
	w.t.Helper()
	r := w.run("mem", "show", name)
	r.wantCode(w.t, 0)
	return r.out
}

// attachAt is attach, by the clock now.
func (w *world) attachAt(now func() time.Time, run func(ctx context.Context, c app.SessionControls, f *front) int, args ...string) (*front, result) {
	w.t.Helper()
	f := &front{t: w.t, run: run}
	o := w.options(args...)
	o.Now = now
	o.StdinIsTerminal, o.StdoutIsTerminal = true, true
	o.Signals = make(chan os.Signal, 4)
	o.Interactive = func(app.FrontendInfo) app.Frontend { return f }
	return f, w.runWith(o)
}

// askClock is a clock a test moves.
type askClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *askClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *askClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// His case. A message typed while the session stands in a todo is filed in
// mem; the model answers it with words alone; the check finds it not done,
// and the model is sent back to it, in the same turn, with the person's
// words; it does the work; the check finds it done, and it is closed with
// what shows it. On 12 December four turns of his chat ended so, and his
// orders waited hours for his nudge. The prompt no longer carries the
// sentence that a message which only asks something is answered and no
// more: the check keeps that wish.
func TestAskTypedInATodoIsSentBackUntilDone(t *testing.T) {
	const order = "write bye to notes.txt"
	w := newWorld(t,
		// The first message: a plan, entered.
		reply(memCall("c1", `mem.Todo("rename the greeting", "change hello to hi in greet.txt").Push()`)),
		reply(memCall("c2", `mem.Next()`)),
		says("I stand in the first todo."),
		// The second, typed inside the todo: words alone.
		says("Sure, I will add the line."),
		// Sent back to it: the work.
		reply(call("c3", "Write", map[string]any{"file_path": "notes.txt", "content": "bye\n"})),
		says("notes.txt says bye now."),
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
			return verdicts(r, "not done", "the agent said it would add the line, and notes.txt was never written")
		}
		return verdicts(r, "done", "the Write of notes.txt put bye in it")
	}
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "rename the greeting to hi")
		f.say(ctx, c, order)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	if got := w.Read("notes.txt"); got != "bye\n" {
		t.Errorf("notes.txt = %q: the agent was not sent back to the order", got)
	}

	asked := w.asksChecked()
	if len(asked) != 3 || len(asked[1]) != 1 || len(asked[2]) != 1 || asked[1][0] != asked[2][0] {
		t.Fatalf("the checks of the asks were shown %q, want the first message's, then the order's twice", asked)
	}
	name := asked[1][0]
	has(t, "what the second check was shown", lastUser(t, w.script.sides(sideAsks)[1]), "`"+name+"`", order, "Sure, I will add the line.")

	reqs := w.script.requests()
	if len(reqs) != 6 {
		t.Fatalf("the session made %d requests, want 6", len(reqs))
	}
	// The order went out typed inside the todo, with the frame line, and
	// without the sentence that took the place of the check.
	typed := messagesOf(reqs[3])
	prompt3 := typed[len(typed)-1].text
	has(t, "the order's prompt", prompt3, order, "You are in `rename-greeting/")
	hasNot(t, "the order's prompt", prompt3, "only asks you something")
	// Sent back in the same turn, with the person's words and what is
	// missing.
	back := lastUser(t, reqs[4])
	has(t, "the send-back", back, askSentBack, "`"+name+"` \""+order+"\": the agent said it would add the line, and notes.txt was never written", "Do what is missing now")
	if turn := messagesOf(reqs[4]); turn[len(turn)-2].role != "assistant" || !strings.Contains(turn[len(turn)-2].text, "Sure, I will add the line.") {
		t.Errorf("the send-back does not follow the reply of words alone:\n%s", conversation(reqs[4]))
	}

	// Closed in mem with what shows it, and the person is told.
	has(t, "mem's view of the order", w.memShows(name), "[x] `"+name+"` \"asked: "+order+"\"", "done → the Write of notes.txt put bye in it", "made by the user")
	has(t, "what the person was told", strings.Join(f.noticed(0), "\n"), "Done: \""+order+"\" (`"+name+"`): the Write of notes.txt put bye in it")
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 0 {
		t.Errorf("asks still open in the session's record: %v", open)
	}
}

// A question gets words, the check finds it answered, and it is closed:
// nothing sends the agent on, and the person is not told a line for it
// (Jae, 8 December 2026: "i asked it a question or something and instead
// of waiting for me to prompt again it started doing work").
func TestAskThatOnlyAsksIsClosedAsAnswered(t *testing.T) {
	const question = "which port does the server listen on?"
	w := newWorld(t, says("It listens on 8080 (main.go:12)."))
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAsks {
			return verdicts(r, "answered", "the reply names the port")
		}
		return nil
	}
	r := w.run("-y", "-p", question)
	r.wantCode(t, 0)
	w.script.done()
	if n := len(w.script.requests()); n != 1 {
		t.Errorf("the session made %d requests, want the question's one: nothing may send it on", n)
	}
	asked := w.asksChecked()
	if len(asked) != 1 || len(asked[0]) != 1 {
		t.Fatalf("the checks of the asks were shown %q, want the question once", asked)
	}
	name := asked[0][0]
	has(t, "mem's view of the question", w.memShows(name), "[x] `"+name+"` \"asked: "+question+"\"", "done → answered: the reply names the port")
	hasNot(t, "stderr", r.err, "Done:", "not done", askSentBack)
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 0 {
		t.Errorf("asks still open in the session's record: %v", open)
	}
}

// The session's own work while the person is away takes their pressed asks
// first (open, not waiting on something, not set aside): its hidden prompt
// names each, oldest first, and the check looks at them as each such turn
// ends. A turn that found nothing worth doing rests the work for the base
// wait while one is pressed, where it rested longer each time in a row
// before. On 12 December his chat's own turns found nothing worth doing
// from 02:29 to 05:11, resting 18, 33 and 63 minutes, while his order was
// open. Here the order stays pressed because the check cannot read its own
// answer, which leaves an ask as it was.
func TestAwayTakesOpenAsksFirstAndRestsNoLonger(t *testing.T) {
	const order = "make the banner red"
	w := newWorld(t,
		says("I will change the banner's color."),
		says("Nothing more I can do now.\n\nAWAY_IDLE"),
		says("AWAY_IDLE"),
		says("AWAY_IDLE"),
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAsks {
			return &apptest.Reply{Text: "I cannot tell from this."}
		}
		return nil
	}
	clk := &askClock{now: time.Date(2026, 12, 12, 2, 0, 0, 0, time.Local)}
	counts := map[string]int{}
	_, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, order)
		away := func(after time.Duration, when string) {
			clk.add(after)
			c.Away()
			if err := c.Wait(ctx); err != nil {
				t.Errorf("%s: %v", when, err)
			}
			counts[when] = len(w.script.requests())
		}
		away(6*time.Minute, "first")
		away(5*time.Minute, "second")
		away(5*time.Minute, "third")
		c.Quit("prompt_input_exit")
		return 0
	})
	res.wantCode(t, 0)
	if counts["first"] != 2 || counts["second"] != 3 {
		t.Fatalf("requests after the first two times away: %v, want 2 and 3", counts)
	}
	if counts["third"] != 4 {
		t.Errorf("five minutes after the second turn that found nothing worth doing, the session had made %d requests, want 4: with an ask of the person's pressed, the rest stays at the base wait", counts["third"])
	}
	asked := w.asksChecked()
	if len(asked) != 4 {
		t.Fatalf("the asks were checked %d times, want as the person's turn ended and as each turn of the session's own did", len(asked))
	}
	name := asked[0][0]
	for i, a := range asked[1:] {
		if len(a) != 1 || a[0] != name {
			t.Errorf("the check of away turn %d was shown %q, want the open order", i+1, a)
		}
	}
	reqs := w.script.requests()
	has(t, "the prompt of the session's own work", lastUser(t, reqs[1]),
		"The user is away", "their open asks first, oldest first: `"+name+"` \""+order+"\"")
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 1 || open[0]["name"] != name {
		t.Errorf("the record of open asks: %v, want the order", open)
	}
}

// An ask that waits on the person (the check found it in progress: the
// agent asked them something) is not pressed: the session's own work does
// not take it up or check it, and its rest grows each time as it did
// before there were asks, on the clock of item 438. Before this guard, an
// order that waited on Jae's reply brought a turn of the session's own and
// a check every base wait, all night. Two hours away are played here, one
// word that they are away every five minutes.
func TestAwayRestsAsBeforeWhileAnAskWaitsOnThePerson(t *testing.T) {
	const order = "make the banner red"
	replies := []apptest.Reply{says("Which red: the brand's, or plain red?")}
	for i := 0; i < 5; i++ {
		replies = append(replies, says("Nothing can move until the user picks a red.\n\nAWAY_IDLE"))
	}
	w := newWorld(t, replies...)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAsks {
			return verdicts(r, "in progress", "it waits on the user's pick of a red")
		}
		return nil
	}
	clk := &askClock{now: time.Date(2026, 12, 12, 2, 0, 0, 0, time.Local)}
	var turns []int // the minutes at which a turn of the session's own began
	_, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, order)
		for minute := 6; minute <= 120; minute += 5 {
			if minute == 6 {
				clk.add(6 * time.Minute)
			} else {
				clk.add(5 * time.Minute)
			}
			before := len(w.script.requests())
			c.Away()
			if err := c.Wait(ctx); err != nil {
				t.Errorf("minute %d: %v", minute, err)
			}
			if len(w.script.requests()) > before {
				turns = append(turns, minute)
			}
		}
		c.Quit("prompt_input_exit")
		return 0
	})
	res.wantCode(t, 0)
	// Rests of 5, 15, 25 and 35 minutes, counted from each turn: the
	// clock of spec/DECISIONS.md item 438.
	if want := []int{6, 11, 26, 51, 86}; !slices.Equal(turns, want) {
		t.Errorf("the session's own turns began at minutes %v, want %v: an ask that waits on the person holds no turn", turns, want)
	}
	if n := len(w.asksChecked()); n != 1 {
		t.Errorf("the asks were checked %d times, want once, as the person's turn ended: one that waits is not checked by the session's own work", n)
	}
	reqs := w.script.requests()
	if len(reqs) > 1 {
		// It is not given as work to take, and is named as what waits on the
		// person, to be left alone (spec/DECISIONS.md item 467).
		hasNot(t, "the prompt of the session's own work", lastUser(t, reqs[1]), "their open asks first")
		has(t, "the prompt of the session's own work", lastUser(t, reqs[1]), "Leave alone what the user put on hold, or what waits for their answer: `", "\""+order+"\"")
	}
}

// An ask the check keeps finding not done is set aside after the third
// time since the person last typed, the send-backs counted: nothing sends
// the agent back to it again, the person is told in one line, and the
// session's own work while they are away neither takes it up nor is held to
// the base wait by it. Before this guard it was pressed every base wait,
// with two send-backs each time.
func TestAskNotDoneThreeTimesIsSetAside(t *testing.T) {
	const order = "write bye to notes.txt"
	w := newWorld(t,
		says("I will write it."),
		says("I am on it."),
		says("It is as good as done."),
		says("Nothing I can do now.\n\nAWAY_IDLE"),
		says("Nothing I can do now.\n\nAWAY_IDLE"),
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAsks {
			return verdicts(r, "not done", "notes.txt was never written")
		}
		return nil
	}
	clk := &askClock{now: time.Date(2026, 12, 12, 2, 0, 0, 0, time.Local)}
	var turns []int
	f, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, order)
		for _, step := range []struct{ minute, add int }{{6, 6}, {11, 5}, {16, 5}} {
			clk.add(time.Duration(step.add) * time.Minute)
			before := len(w.script.requests())
			c.Away()
			if err := c.Wait(ctx); err != nil {
				t.Errorf("minute %d: %v", step.minute, err)
			}
			if len(w.script.requests()) > before {
				turns = append(turns, step.minute)
			}
		}
		c.Quit("prompt_input_exit")
		return 0
	})
	res.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	if len(reqs) < 3 {
		t.Fatalf("the session made %d requests", len(reqs))
	}
	for i := 1; i <= 2; i++ {
		has(t, "send-back", lastUser(t, reqs[i]), askSentBack, order)
	}
	if n := len(w.asksChecked()); n != 3 {
		t.Errorf("the asks were checked %d times, want three, all in the person's turn", n)
	}
	lines := strings.Join(f.noticed(0), "\n")
	if n := strings.Count(lines, "Still not done after three tries: \""+order+"\" (notes.txt was never written). It waits for you."); n != 1 {
		t.Errorf("the person was told %d times that the order is set aside, want once:\n%s", n, lines)
	}
	// Set aside, it holds the session's own work to nothing: rests of 5 and
	// then 10 minutes.
	if want := []int{6, 11}; !slices.Equal(turns, want) {
		t.Errorf("the session's own turns began at minutes %v, want %v", turns, want)
	}
	if len(reqs) > 3 {
		hasNot(t, "the prompt of the session's own work", lastUser(t, reqs[3]), "their open asks first")
	}
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 1 || open[0]["tries"] != float64(3) {
		t.Errorf("the record of open asks: %v, want the order, tried three times", open)
	}
}

// A prompt a scheduled task or a /loop sends is shown, and is not the
// person's: it is not filed in mem, nothing checks it, and it carries
// neither the mem line nor the frame line, which speak of the user's
// message. Until 12 December 2026 every prompt that was not hidden got
// both.
func TestTimerPromptIsNotFiled(t *testing.T) {
	for _, source := range []string{"cron", "loop"} {
		t.Run(source, func(t *testing.T) {
			w := newWorld(t,
				reply(memCall("c1", `mem.Todo("watch the build").Push()`)),
				says("I stand in the todo."),
				says("The build is green."),
			)
			_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
				f.say(ctx, c, "keep an eye on the build")
				if _, err := c.Submit(agent.Prompt{Text: "check whether the build is green", Source: source}); err != nil {
					t.Errorf("the timer's prompt: %v", err)
				}
				if err := c.Wait(ctx); err != nil {
					t.Errorf("waiting for the timer's turn: %v", err)
				}
				c.Quit("prompt_input_exit")
				return 0
			}, "-y")
			res.wantCode(t, 0)
			w.script.done()
			reqs := w.script.requests()
			timer := lastUser(t, reqs[len(reqs)-1])
			has(t, "the timer's prompt", timer, "check whether the build is green")
			hasNot(t, "the timer's prompt", timer, prompt.Builtin().MemLine(), "You are in `", askListed)
			asked := w.asksChecked()
			if len(asked) != 1 {
				t.Fatalf("the asks were checked %d times, want once, for the person's message alone", len(asked))
			}
			if out := w.run("mem").out; strings.Contains(out, "check whether the build is green") {
				t.Errorf("the timer's prompt was filed in mem:\n%s", out)
			}
		})
	}
}

// A message typed while a turn is at work is folded into it, and is filed
// as one typed when the session sat idle is: the check as the turn ends
// looks at both.
func TestFoldedAskIsFiled(t *testing.T) {
	const first, second = "read greet.txt", "and then write bye to notes.txt"
	hold := make(chan struct{})
	arrived := make(chan struct{}, 1)
	held := reply(call("c1", "Read", map[string]any{"file_path": "greet.txt"}))
	held.Hold, held.Arrived = hold, func() { arrived <- struct{}{} }
	w := newWorld(t,
		held,
		reply(call("c2", "Write", map[string]any{"file_path": "notes.txt", "content": "bye\n"})),
		says("greet.txt says hello, and notes.txt says bye."),
	)
	w.Write("greet.txt", "hello, world\n")
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAsks {
			return verdicts(r, "done", "the conversation shows it")
		}
		return nil
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		if _, err := c.Submit(agent.Prompt{Text: first}); err != nil {
			t.Errorf("the first prompt: %v", err)
		}
		select {
		case <-arrived:
		case <-ctx.Done():
			t.Error("the first request never reached the model")
		}
		if _, err := c.Submit(agent.Prompt{Text: second}); err != nil {
			t.Errorf("the second prompt: %v", err)
		}
		close(hold)
		if err := c.Wait(ctx); err != nil {
			t.Errorf("waiting: %v", err)
		}
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	if len(reqs) != 3 {
		t.Fatalf("the session made %d requests, want one turn of three", len(reqs))
	}
	// Folded into the turn: the second request holds it after the first
	// call's result.
	has(t, "the request after the first round", string(reqs[1].Body), second)
	asked := w.asksChecked()
	if len(asked) != 1 || len(asked[0]) != 2 {
		t.Fatalf("the checks of the asks were shown %q, want one check of both messages", asked)
	}
	shown := lastUser(t, w.script.sides(sideAsks)[0])
	has(t, "what the check was shown", shown, first, second)
	for _, name := range asked[0] {
		has(t, "mem's view of "+name, w.memShows(name), "[x] `"+name+"`")
	}
}

// A session opened again takes up the person's asks that are open, from
// its own file: its next prompt names them, in their words, with what the
// check found; and one that waits, here on their answer, is checked again
// as the turn of their next prompt ends.
func TestReopenedSessionKeepsItsAsks(t *testing.T) {
	const order = "make the banner red"
	w := newWorld(t, says("Which red: the brand's, or plain red?"))
	checks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		checks++
		if checks == 1 {
			return verdicts(r, "in progress", "it waits on the user's pick of a red")
		}
		// The order, oldest, then the new message.
		return verdictsInTurn(r, [2]string{"in progress", "it still waits on the user's pick of a red"}, [2]string{"answered", "the reply says what is left"})
	}
	w.run("-y", "-p", order).wantCode(t, 0)
	asked := w.asksChecked()
	if len(asked) != 1 || len(asked[0]) != 1 {
		t.Fatalf("the first run's check was shown %q", asked)
	}
	name := asked[0][0]

	w.script.add(says("The banner waits for your pick of a red."))
	w.run("-y", "-c", "-p", "what is left to do?").wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	typed := lastUser(t, reqs[len(reqs)-1])
	has(t, "the prompt of the session opened again", typed, "what is left to do?",
		askListed+"`"+name+"` \""+order+"\"", "the check found: in progress: it waits on the user's pick of a red")
	if asked = w.asksChecked(); len(asked) != 2 || len(asked[1]) != 2 || asked[1][0] != name || asked[1][1] == name {
		t.Errorf("the second run's check was shown %q, want the order, which waits on the person, and then the new message", asked)
	}
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 1 || open[0]["name"] != name {
		t.Errorf("the record of open asks after the second run: %v, want the order", open)
	}
	has(t, "mem's view of the order", w.memShows(name), "[ ] `"+name+"` \"asked: "+order+"\"")
}

// A message taken back by a rewind (Esc Esc, or the prompt changed in place:
// Up, then Enter) takes its ask with it. The record of the asks was written
// as the message went out, before it, so the rewind keeps it: the session
// opened again lets the ask go, mem gives it up as the next message goes
// out, and the model is not told it is open.
func TestAskTakenBackByARewind(t *testing.T) {
	const first, second = "make the logo blue", "make the logo green"
	w := newWorld(t, says("Which blue?"), says("Green it is."))
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		return verdicts(r, "in progress", "it waits on the user's pick of a shade")
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, first)
		points := c.RewindPoints()
		if len(points) != 1 {
			t.Errorf("the points to go back to: %+v", points)
			return 1
		}
		if _, err := c.Rewind(ctx, points[0].ID); err != nil {
			t.Errorf("the rewind: %v", err)
			return 1
		}
		f.say(ctx, c, second)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	asked := w.asksChecked()
	if len(asked) != 2 || len(asked[0]) != 1 || len(asked[1]) != 1 || asked[0][0] == asked[1][0] {
		t.Fatalf("the checks were shown %q, want the first message, then the second alone", asked)
	}
	reqs := w.script.requests()
	hasNot(t, "the second message's prompt", lastUser(t, reqs[len(reqs)-1]), first, askListed)
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 1 || open[0]["name"] != asked[1][0] {
		t.Errorf("the record of open asks: %v, want the second message's alone", open)
	}
	if shown := w.memShows(asked[0][0]); !strings.Contains(shown, "its message was taken back") {
		t.Errorf("mem shows the first message's ask so:\n%s", shown)
	}
}

// Two rewinds with no message between, the second further back than the
// first: the asks of both messages are given up, though the record the
// session was opened again from the second time predates the second ask.
func TestAskTakenBackByTwoRewinds(t *testing.T) {
	const first, second, third = "make the logo blue", "and the banner red", "make the logo green"
	w := newWorld(t, says("Which blue?"), says("Which red?"), says("Green it is."))
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		each := make([][2]string, len(checked(r)))
		for i := range each {
			each[i] = [2]string{"in progress", "it waits on the user's pick"}
		}
		return verdictsInTurn(r, each...)
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, first)
		f.say(ctx, c, second)
		for _, n := range []int{1, 0} {
			if _, err := c.Rewind(ctx, c.RewindPoints()[n].ID); err != nil {
				t.Errorf("the rewind to before prompt %d: %v", n+1, err)
				return 1
			}
		}
		f.say(ctx, c, third)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	asked := w.asksChecked()
	if len(asked) < 2 || len(asked[1]) != 2 {
		t.Fatalf("the checks were shown %q, want the second shown both messages", asked)
	}
	for _, name := range asked[1] {
		if shown := w.memShows(name); !strings.Contains(shown, "its message was taken back") {
			t.Errorf("mem shows %s so:\n%s", name, shown)
		}
	}
}

// Giving up what a rewind took back is the session's own change of mem, no
// news of mem's: the next message, not the session's first, carries no
// <mem> block for it, though mem's times are whole seconds and it came more
// than a second after the record of the asks was last written.
func TestAskTakenBackIsNoNewsOfMems(t *testing.T) {
	const first, second, third = "the logo is in logo.svg", "make the logo blue", "make the logo green"
	w := newWorld(t, says("Noted."), says("Which blue?"), says("Green it is."))
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		each := make([][2]string, len(checked(r)))
		for i := range each {
			each[i] = [2]string{"in progress", "it waits on the user's pick"}
		}
		return verdictsInTurn(r, each...)
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, first)
		f.say(ctx, c, second)
		if _, err := c.Rewind(ctx, c.RewindPoints()[1].ID); err != nil {
			t.Errorf("the rewind: %v", err)
			return 1
		}
		time.Sleep(1100 * time.Millisecond)
		f.say(ctx, c, third)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	typed := lastUser(t, reqs[len(reqs)-1])
	has(t, "the third message's prompt", typed, third, askListed)
	hasNot(t, "the third message's prompt", typed, "</mem>", second)
}

// Taken back, a message whose ask the check had closed is let go as it
// stands in mem, done, with no word to the person; and one whose todo the
// turn taken back had entered, as the frame line tells the model to (item
// 474), is given up all the same: the session that entered it is the one
// that gives it up, and stands in it no more.
func TestAskTakenBackClosedOrEntered(t *testing.T) {
	const first, second = "make the logo blue", "make the logo green"
	for _, entered := range []bool{false, true} {
		w := newWorld(t)
		if entered {
			w.script.add(reply(memCall("c1", `mem.Frame("asked-make-logo-blue").Push()`)))
		}
		w.script.add(says("Which blue?"), says("Green it is."))
		w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
			if kind != sideAsks {
				return nil
			}
			if entered {
				return verdicts(r, "in progress", "it waits on the user's pick of a shade")
			}
			return verdicts(r, "answered", "the reply asks which blue")
		}
		f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
			f.say(ctx, c, first)
			if _, err := c.Rewind(ctx, c.RewindPoints()[0].ID); err != nil {
				t.Errorf("the rewind: %v", err)
				return 1
			}
			f.say(ctx, c, second)
			c.Quit("prompt_input_exit")
			return 0
		}, "-y")
		res.wantCode(t, 0)
		w.script.done()
		for _, n := range f.noticed(0) {
			if strings.Contains(n, "would not give up") {
				t.Errorf("entered %v: the person was told %q", entered, n)
			}
		}
		shown := w.memShows("asked-make-logo-blue")
		if took := strings.Contains(shown, "its message was taken back"); took != entered {
			t.Errorf("entered %v: mem shows the first message's ask so:\n%s", entered, shown)
		}
	}
}

// A message typed inside a todo is in mem, in the person's words, and so
// it outlives the pop of that todo, which takes what was said inside it
// out of the model's view; it rides on the person's next prompt. On 12
// December his order was lost to the model so.
func TestAskOutlivesThePopOfItsTodo(t *testing.T) {
	const (
		todo  = "rename-greeting/change-hello-hi-greet"
		order = "also add a line bye to notes.txt"
	)
	w := newWorld(t)
	w.Write("greet.txt", "hello, world\n")
	checks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		checks++
		switch checks {
		case 1:
			return verdicts(r, "answered", "the conversation shows it")
		case 2:
			// (It waits on the person's answer to where the line goes. Work
			// the agent will do itself is no wait, but not done: item 455.)
			return verdicts(r, "in progress", "it waits on the user's word on where the line goes")
		}
		// The order, which waits and so is looked at again whenever the
		// person types, then the message of the turn.
		return verdictsInTurn(r, [2]string{"in progress", "it still waits on the user's word on where the line goes"}, [2]string{"answered", "the conversation shows it"})
	}
	w.script.add(
		reply(memCall("c1", `mem.Todo("rename the greeting", "change hello to hi in greet.txt").Push()`)),
		reply(memCall("c2", `mem.Next()`)),
		says("I stand in the first todo."),
	)
	w.run("-y", "-p", "rename the greeting to hi").wantCode(t, 0)
	w.script.add(says("Noted, for once this todo is done: at the top of notes.txt, or at its end?"))
	w.run("-y", "-c", "-p", order).wantCode(t, 0)
	asked := w.asksChecked()
	if len(asked) != 2 || len(asked[1]) != 1 {
		t.Fatalf("the checks of the asks were shown %q, want the first message's, then the order's", asked)
	}
	name := asked[1][0]
	w.script.add(
		reply(call("c3", "Read", map[string]any{"file_path": "greet.txt"})),
		reply(call("c4", "Edit", map[string]any{"file_path": "greet.txt", "old_string": "hello", "new_string": "hi"})),
		reply(memCall("c5", `mem.Pop("greet.txt says hi")`)),
		says("The greeting says hi."),
	)
	w.run("-y", "-c", "-p", "finish the todo").wantCode(t, 0)
	w.script.add(says("Next is the line in notes.txt."))
	w.run("-y", "-c", "-p", "what is next?").wantCode(t, 0)
	w.script.done()

	reqs := w.script.requests()
	last := reqs[len(reqs)-1]
	// The pop took the prompt typed inside the todo out of the view.
	for _, m := range messagesOf(last) {
		if m.role == "user" && strings.HasPrefix(m.text, order) {
			t.Errorf("the prompt typed inside the popped todo is still in the view:\n%s", conversation(last))
		}
	}
	has(t, "the prompt after the pop", lastUser(t, last), "what is next?", askListed+"`"+name+"` \""+order+"\"")
	has(t, "mem's view of the order", w.memShows(name), "[ ] `"+name+"` \"asked: "+order+"\"")
	has(t, "mem's view of the popped todo", w.memShows(todo), "[x] `"+todo+"`")
}

// The check sends the model back to an ask not done at most twice in a row;
// the third time it is found not done the turn ends, the ask stays open,
// set aside, and the person is told in one line.
func TestAskSendBackStopsAfterTwo(t *testing.T) {
	const order = "write bye to notes.txt"
	w := newWorld(t,
		says("I will write it."),
		says("I am on it."),
		says("It is as good as done."),
	)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideAsks {
			return verdicts(r, "not done", "notes.txt was never written")
		}
		return nil
	}
	r := w.run("-y", "-p", order)
	r.wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	if len(reqs) != 3 {
		t.Fatalf("the session made %d requests, want the order's and two send-backs", len(reqs))
	}
	for i := 1; i <= 2; i++ {
		has(t, "send-back", lastUser(t, reqs[i]), askSentBack, order, "notes.txt was never written")
	}
	asked := w.asksChecked()
	if len(asked) != 3 {
		t.Fatalf("the asks were checked %d times, want three", len(asked))
	}
	name := asked[0][0]
	if n := strings.Count(r.err, "Still not done after three tries: \""+order+"\" (notes.txt was never written). It waits for you."); n != 1 {
		t.Errorf("the person was told %d times that the order is still not done, want once:\n%s", n, r.err)
	}
	has(t, "mem's view of the order", w.memShows(name), "[ ] `"+name+"` \"asked: "+order+"\"")
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 1 || open[0]["name"] != name || !strings.Contains(open[0]["found"].(string), "not done: notes.txt was never written") {
		t.Errorf("the record of open asks: %v", open)
	}
}

// mem keeps no secrets: a message that holds what looks like one is filed
// with a stand-in for its words, which stay in the session's own file.
func TestAskWithASecretKeepsItOutOfMem(t *testing.T) {
	const token = "ghp_abcdefgh12345678"
	w := newWorld(t, says("Noted."))
	r := w.run("-y", "-p", "the deploy token is "+token)
	r.wantCode(t, 0)
	w.script.done()
	asked := w.asksChecked()
	if len(asked) != 1 || len(asked[0]) != 1 {
		t.Fatalf("the check was shown %q", asked)
	}
	shown := w.memShows(asked[0][0])
	has(t, "mem's view of the message", shown, "\"asked: (a message of ", "not kept here: it held what looks like an API key or token")
	for _, args := range [][]string{{"mem"}, {"mem", "log"}} {
		if out := w.run(args...).out; strings.Contains(out, token) {
			t.Errorf("gnosh %s shows the token:\n%s", strings.Join(args, " "), out)
		}
	}
}

// A message longer than a todo's title is filed with the start of its words
// as the title, and all of them, as far as a thought holds, kept on it.
func TestAskOfALongMessageKeepsItsWords(t *testing.T) {
	words := "please go through every file under internal and " + strings.Repeat("make each comment say what the code does, ", 6) + "and keep the tests green\nthen tell me what changed"
	w := newWorld(t, says("I will start with internal/app."))
	w.run("-y", "-p", words).wantCode(t, 0)
	w.script.done()
	asked := w.asksChecked()
	if len(asked) != 1 || len(asked[0]) != 1 {
		t.Fatalf("the check was shown %q", asked)
	}
	shown := w.memShows(asked[0][0])
	has(t, "mem's view of the long message", shown, "please go through every file under internal", " …\"", "the user's words in full: ", "then tell me what changed")
}
