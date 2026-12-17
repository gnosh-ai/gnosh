package memjoin

import (
	"context"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// The check of the person's messages on a model that thinks whatever it is
// asked (spec/DECISIONS.md item 453). Jae, 17 December 2026, when a look at
// a machine of his showed the check could not run in 185 of 192 turns of a
// chat there, its answer "cut off at its length limit" each time: "uh but
// [it] says 1.8.0". The model on that machine has no switch that turns
// thinking off, only a dial; gnosh asked for "off", which its server took
// no notice of, and left room for the answer alone.

// dialTemplate is how such a model's chat template steers its thinking: the
// effort is one of two words or else the most, and every answer opens with
// a thought. A llama.cpp server shows the template it runs its model with.
const dialTemplate = `[gMASK]<sop>
{%- set effective_reasoning_effort = reasoning_effort if reasoning_effort is defined and reasoning_effort in ['low', 'high'] else 'max' -%}
<|system|>Reasoning Effort: {{ effective_reasoning_effort | capitalize }}
{%- for m in messages -%}<|{{ m.role }}|>{{ m.content }}{%- endfor -%}
{%- if add_generation_prompt -%}<|assistant|>{{- '<think>' -}}{%- endif -%}`

// His case, with the whole program against a server that shows such a
// template. The check's request asks the model for its low effort, gives
// the thought a budget, and has room for it above the answer; the session's
// own requests are as they were, at the server's own level, so that nothing
// the server has read of the conversation is read again.
func TestCheckOfAsksFitsAModelThatAlwaysThinks(t *testing.T) {
	const order = "write bye to notes.txt"
	w := newWorld(t,
		reply(call("c1", "Write", map[string]any{"file_path": "notes.txt", "content": "bye\n"})),
		says("notes.txt says bye now."),
	)
	w.Model.SetTemplate(dialTemplate)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		return verdicts(r, "done", "the Write of notes.txt put bye in it")
	}
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, order)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	checks := w.script.sides(sideAsks)
	if len(checks) != 1 {
		t.Fatalf("the check of the asks ran %d times, want once", len(checks))
	}
	body := string(checks[0].Body)
	has(t, "the check's request", body, `"chat_template_kwargs":{"reasoning_effort":"low"}`, `"reasoning_budget_tokens":256`)
	hasNot(t, "the check's request", body, "enable_thinking")
	// One message: 300 and 120 tokens for the answer, and 256 for the thought.
	if got, _ := checks[0].JSON["max_tokens"].(float64); got != 300+120+256 {
		t.Errorf("the check's request may take %v tokens, want %d", checks[0].JSON["max_tokens"], 300+120+256)
	}

	// The session's own requests: no level is asked for, so the server's
	// own stands, as before; the thought has the session's budget.
	for i, r := range w.script.requests() {
		own := string(r.Body)
		hasNot(t, "the session's own request", own, "reasoning_effort", "enable_thinking")
		if i == 0 {
			has(t, "the session's own request", own, `"reasoning_budget_tokens":4096`)
		}
	}
	// And the check did its work: the message is closed, and the person told.
	has(t, "what the person was told", strings.Join(f.noticed(0), "\n"), "Done: \""+order+"\"")
	hasNot(t, "what the person was told", strings.Join(f.noticed(0), "\n"), "could not run")
}

// On a server whose template has an off switch, nothing changes: the check
// asks for thinking off, and its room is the answer's.
func TestCheckOfAsksOnAModelWithAnOffSwitchIsAsBefore(t *testing.T) {
	w := newWorld(t,
		reply(call("c1", "Write", map[string]any{"file_path": "notes.txt", "content": "bye\n"})),
		says("notes.txt says bye now."),
	)
	w.Model.SetTemplate(`{%- for m in messages %}<|im_start|>{{ m.role }}
{{ m.content }}<|im_end|>
{% endfor %}<|im_start|>assistant
{%- if enable_thinking is defined and enable_thinking is false %}<think>

</think>
{% endif %}`)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		return verdicts(r, "done", "the Write of notes.txt put bye in it")
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "write bye to notes.txt")
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	checks := w.script.sides(sideAsks)
	if len(checks) != 1 {
		t.Fatalf("the check of the asks ran %d times, want once", len(checks))
	}
	body := string(checks[0].Body)
	has(t, "the check's request", body, `"chat_template_kwargs":{"enable_thinking":false}`)
	hasNot(t, "the check's request", body, "reasoning_budget_tokens", "reasoning_effort")
	if got, _ := checks[0].JSON["max_tokens"].(float64); got != 300+120 {
		t.Errorf("the check's request may take %v tokens, want %d", checks[0].JSON["max_tokens"], 300+120)
	}
	has(t, "the session's own request", string(w.script.requests()[0].Body), `"enable_thinking":true`)
}
