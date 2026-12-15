package agent

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// answersCome makes every prompt with a question mark bring its answer along:
// the reply to it is to be thought about for 512 tokens at most.
func answersCome(o *Options) {
	o.Model.Levels, o.Model.Level = []string{"off", "on"}, "on"
	o.Model.ThinkingBudget, o.Model.BudgetNote, o.Model.BudgetFree = 4096, "time is up", true
	o.Moments.PromptLines = []func(context.Context, LineInfo) ([]Part, error){
		func(_ context.Context, info LineInfo) ([]Part, error) {
			if !strings.Contains(info.Prompt.Text, "?") {
				return nil, nil
			}
			return []Part{{Source: "guide", Text: "<the answer/>", ThinkAtMost: 512}}, nil
		},
	}
}

// budgets are the thinking budgets of the requests made so far.
func budgets(r *rig) []int {
	var out []int
	for _, req := range r.model.requests() {
		out = append(out, req.Thinking.BudgetTokens)
	}
	return out
}

// A prompt that brought its answer along has one reply thought about briefly:
// the replies after a tool call have the model's own budget, and so does the
// next prompt. The request's event says which it was.
func TestAnswerThatCameAlongTakesAShortThought(t *testing.T) {
	r := newRig(t, func(o *Options) {
		answersCome(o)
		o.Tools = []core.Tool{look("Read", nil)}
	})
	r.model.push(use(tc("a", "Read", `{"file_path":"/a"}`)), say("so it works"), say("done"))
	r.run("how does it work?")
	r.run("then change it")
	if got, want := budgets(r), []int{512, 4096, 4096}; !slices.Equal(got, want) {
		t.Errorf("the requests let the model think %v tokens, want %v", got, want)
	}
	if note := r.model.requests()[0].Thinking.BudgetNote; note != "time is up" {
		t.Errorf("the note at the end of the short thought is %q", note)
	}
	var said []int
	for _, ev := range eventsOf[*RequestEvent](r.rec) {
		said = append(said, ev.ThinkingBudget)
	}
	if !slices.Equal(said, budgets(r)) {
		t.Errorf("the events say %v, the requests %v", said, budgets(r))
	}
}

// An order that goes out beside such a question gets the thought it takes; a
// question sent alone while a command runs gets the short one.
func TestOrderBesideAQuestionKeepsItsThought(t *testing.T) {
	for _, c := range []struct {
		sent []string
		want int
	}{
		{[]string{"how does it work?"}, 512},
		{[]string{"how does it work?", "why?"}, 512},
		{[]string{"how does it work?", "and then change it"}, 4096},
		{[]string{"change it", "how does it work?"}, 4096},
	} {
		bash, started, letGo := heldTool("Bash")
		r := newRig(t, func(o *Options) {
			answersCome(o)
			o.Tools = []core.Tool{bash}
		})
		r.model.push(use(tc("b", "Bash", `{}`)), say("all said"))
		if _, err := r.a.Submit(Prompt{Text: "build it"}); err != nil {
			t.Fatal(err)
		}
		<-started
		for _, text := range c.sent {
			if _, err := r.a.Submit(Prompt{Text: text}); err != nil {
				t.Fatal(err)
			}
		}
		waitQueue(t, r, c.sent...)
		letGo()
		r.idle()
		if got, want := budgets(r), []int{4096, c.want}; !slices.Equal(got, want) {
			t.Errorf("%q: the requests let the model think %v tokens, want %v", c.sent, got, want)
		}
	}
}

// Nothing is asked of a model whose budget may not change between requests,
// nor of one that does not think; a lower budget of the model's own stays,
// and one without a cap takes the short thought.
func TestShortThoughtOnlyWhereItMayBe(t *testing.T) {
	for _, c := range []struct {
		name string
		mod  func(m *Model)
		want int
	}{
		{"a budget that is part of what the service caches", func(m *Model) { m.BudgetFree = false }, 4096},
		{"thinking off", func(m *Model) { m.Level = "off" }, 0},
		{"a lower budget of its own", func(m *Model) { m.ThinkingBudget = 200 }, 200},
		{"no cap", func(m *Model) { m.ThinkingBudget = 0 }, 512},
	} {
		r := newRig(t, func(o *Options) {
			answersCome(o)
			c.mod(&o.Model)
		})
		r.model.push(say("so it works"))
		r.run("how does it work?")
		if got, want := budgets(r), []int{c.want}; !slices.Equal(got, want) {
			t.Errorf("%s: the request lets the model think %v tokens, want %v", c.name, got, want)
		}
	}
}
