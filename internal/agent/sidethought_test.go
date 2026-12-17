package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// The tests of side requests to a model that thinks whatever it is asked
// (ports.go sideThinking, side.go; spec/DECISIONS.md item 453). Jae, 17
// December 2026, when a look at a machine of his showed that gnosh's check
// of his messages could not run in 185 of 192 turns of a chat there: each
// time its answer "was cut off at its length limit". The model on that
// machine has no switch that turns thinking off, only a dial of low and
// high; gnosh asked it for "off", which its server took no notice of, and
// left the answer the room of an answer alone.

// budgetNote is what the server puts at the end of a thought it ends.
const budgetNote = "\n\n(the thought ends here: answer now)\n"

// thinkerRig is a session whose model is as the one on that machine: a dial
// of low and high, left at its server's own level, on a server that takes a
// budget for the thought with each request.
func thinkerRig(t *testing.T) *rig {
	return newRig(t, func(o *Options) {
		o.Model.Levels = []string{"low", "high"}
		o.Model.Level = ""
		o.Model.BudgetFree = true
		o.Model.ThinkingBudget = 4096
		o.Model.BudgetNote = budgetNote
		o.System = []string{"the session's own system prompt"}
		o.Tools = []core.Tool{tool("Bash", nil)}
	})
}

// cutOff is an answer that hits its cap while the model still thinks.
func cutOff() step {
	return step{evs: []core.Event{{Type: core.EventTextDelta, Text: "<think>the first message asks"}, usageEv(900, 280), stopEv(core.StopMaxTokens)}}
}

// What a side request asks of each kind of model, and the room it leaves
// for the thought.
func TestSideThinking(t *testing.T) {
	budget := func(n int) core.Thinking { return core.Thinking{BudgetTokens: n, BudgetNote: budgetNote} }
	low := func(n int) core.Thinking {
		return core.Thinking{Effort: "low", BudgetTokens: n, BudgetNote: budgetNote}
	}
	for _, c := range []struct {
		name        string
		m           Model
		about, wide bool
		want        core.Thinking
		room        int
	}{
		{"an on/off switch is switched off, and needs no room",
			Model{Levels: []string{"off", "on"}, Level: "on", BudgetFree: true, BudgetNote: budgetNote}, false, false, core.Thinking{Mode: "off"}, 0},
		{"a dial is asked for its least, with a budget and room for the thought",
			Model{Levels: []string{"low", "high"}, BudgetFree: true, BudgetNote: budgetNote}, false, false, low(sideThought), sideThought},
		{"and four times both once an answer was cut off",
			Model{Levels: []string{"low", "high"}, BudgetFree: true, BudgetNote: budgetNote}, false, true, low(4 * sideThought), 4 * sideThought},
		{"about the conversation, a dial keeps the session's own level: the prompt must begin as the session's does",
			Model{Levels: []string{"low", "high"}, BudgetFree: true, BudgetNote: budgetNote}, true, false, budget(sideThought), sideThought},
		{"which may be one the person chose",
			Model{Levels: []string{"low", "high"}, Level: "high", BudgetFree: true, BudgetNote: budgetNote}, true, false,
			core.Thinking{Effort: "high", BudgetTokens: sideThought, BudgetNote: budgetNote}, sideThought},
		{"a model that thinks with no switch at all is asked for nothing, and bounded",
			Model{Thinks: true, BudgetFree: true, BudgetNote: budgetNote}, false, false, budget(sideThought), sideThought},
		{"a hosted dial is asked for its least and given room, with no budget to send",
			Model{Levels: []string{"low", "medium", "high"}, Level: "high"}, false, false, core.Thinking{Effort: "low"}, sideThought},
		{"and stays at its least about the conversation, where the level is no part of the prompt",
			Model{Levels: []string{"low", "medium", "high"}, Level: "high"}, true, false, core.Thinking{Effort: "low"}, sideThought},
		{"a model with no known switch that does not think is asked for off, as before",
			Model{}, false, false, core.Thinking{Mode: "off"}, 0},
	} {
		got, room := c.m.sideThinking(c.about, c.wide)
		if got != c.want || room != c.room {
			t.Errorf("%s: %+v with room for %d; want %+v with room for %d", c.name, got, room, c.want, c.room)
		}
	}
}

// His case. The check's request to the model on his machine now asks for
// the low effort, bounds the thought, and has room for it above the answer.
func TestSideRequestOfAModelThatAlwaysThinks(t *testing.T) {
	r := thinkerRig(t)
	r.model.push(say(`<think>one message, an edit shows it</think>{"asks": []}`))
	res, err := r.a.Side(context.Background(), SideRequest{Purpose: "ask-check", System: "You check.", Prompt: "the messages", MaxTokens: 420, Temperature: ptr(0.0)})
	if err != nil || res.Text != `{"asks": []}` {
		t.Fatalf("result = %+v, %v", res, err)
	}
	req := r.model.requests()[0]
	if want := (core.Thinking{Effort: "low", BudgetTokens: sideThought, BudgetNote: budgetNote}); req.Thinking != want {
		t.Errorf("thinking = %+v, want %+v", req.Thinking, want)
	}
	if req.MaxTokens != 420+sideThought {
		t.Errorf("the request may take %d tokens, want the answer's 420 and %d for the thought", req.MaxTokens, sideThought)
	}
}

// An answer that is cut off mid-thought all the same (a server that keeps
// no budget) is asked for once more, with four times the room; and the
// side requests after it start with that room.
func TestSideCutOffMidThoughtIsAskedAgainWithMoreRoom(t *testing.T) {
	r := thinkerRig(t)
	r.model.push(cutOff())
	r.model.push(say(`<think>long</think>{"ok": true}`))
	res, err := r.a.Side(context.Background(), SideRequest{Purpose: "goal-judge", Prompt: "is it met?", MaxTokens: 300})
	if err != nil || res.Text != `{"ok": true}` {
		t.Fatalf("result = %+v, %v", res, err)
	}
	reqs := r.model.requests()
	if len(reqs) != 2 || reqs[0].MaxTokens != 300+sideThought || reqs[1].MaxTokens != 300+4*sideThought || reqs[1].Thinking.BudgetTokens != 4*sideThought {
		t.Fatalf("the two tries had room for %d and %d tokens (budget %d), want %d and %d", reqs[0].MaxTokens, reqs[len(reqs)-1].MaxTokens,
			reqs[len(reqs)-1].Thinking.BudgetTokens, 300+sideThought, 300+4*sideThought)
	}
	r.drain()
	if evs := eventsOf[*SideEvent](r.rec); len(evs) != 2 || !errors.Is(evs[0].Err, ErrCutOff) || evs[1].Err != nil {
		t.Errorf("side events = %+v", evs)
	}
	// The next one does not have to be cut off first.
	r.model.push(say("a-name"))
	if _, err := r.a.Side(context.Background(), SideRequest{Purpose: "name", Prompt: "name it", MaxTokens: 24}); err != nil {
		t.Fatal(err)
	}
	if got := r.model.requests()[2].MaxTokens; got != 24+4*sideThought {
		t.Errorf("the next side request had room for %d tokens, want %d at once", got, 24+4*sideThought)
	}
	// Cut off even so, it is not asked a third time: the caller is told.
	r.model.push(cutOff())
	if _, err := r.a.Side(context.Background(), SideRequest{Purpose: "goal-judge", Prompt: "is it met?", MaxTokens: 300}); !errors.Is(err, ErrCutOff) {
		t.Errorf("err = %v, want the cut-off told", err)
	}
	if n := len(r.model.requests()); n != 4 {
		t.Errorf("%d requests in all, want 4", n)
	}
}

// A side question about the conversation is the session's own request with
// a question after it. For a dial the level is written at the top of the
// prompt, so asking for another would have the server read the whole
// conversation again, for the question and again for the session's next
// request: the level stays the session's, and the thought gets a budget.
func TestSideAboutTheConversationKeepsTheSessionsLevel(t *testing.T) {
	r := thinkerRig(t)
	r.model.push(say("The number is 7."))
	if res := r.run("remember the number 7"); res.Reason != EndCompleted {
		t.Fatalf("turn = %+v", res)
	}
	r.model.push(say("<think>easy</think>It was 7."))
	res, err := r.a.Side(context.Background(), SideRequest{Purpose: "btw", Session: true, Prompt: "which number was it?", MaxTokens: 64})
	if err != nil || res.Text != "It was 7." {
		t.Fatalf("result = %+v, %v", res, err)
	}
	reqs := r.model.requests()
	main, side := reqs[0], reqs[len(reqs)-1]
	if main.Thinking.Effort != "" || side.Thinking.Effort != main.Thinking.Effort || side.Thinking.Mode != main.Thinking.Mode {
		t.Errorf("the side question asks for %+v where the session's own request asks for %+v: the server would read the conversation again", side.Thinking, main.Thinking)
	}
	if side.Thinking.BudgetTokens != sideThought || main.Thinking.BudgetTokens != 4096 {
		t.Errorf("budgets: the side question's %d, the session's %d; want %d and 4096", side.Thinking.BudgetTokens, main.Thinking.BudgetTokens, sideThought)
	}
	if side.MaxTokens != 64+sideThought {
		t.Errorf("the side question may take %d tokens, want %d", side.MaxTokens, 64+sideThought)
	}
	if strings.Join(side.System, "|") != strings.Join(main.System, "|") || len(side.Tools) != len(main.Tools) {
		t.Errorf("the side question's request does not begin as the session's")
	}

	// A request of one token, which only has the server read the
	// conversation, stays one token.
	r.model.push(say("."))
	if _, err := r.a.Side(context.Background(), SideRequest{Purpose: "reread", Session: true, Prompt: "ready?", MaxTokens: 1}); err != nil {
		t.Fatal(err)
	}
	if got := r.model.requests()[len(r.model.requests())-1].MaxTokens; got != 1 {
		t.Errorf("the request of one token went out with room for %d", got)
	}
}
