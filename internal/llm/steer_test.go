package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// The tests of how a model's thinking is steered (llamacpp.go
// ThinkingSteer, spec/DECISIONS.md item 453). Jae, 17 December 2026, when a
// look at a machine of his showed that gnosh's check of his messages could
// not run in 185 of 192 turns there: the model it runs has no switch that
// turns thinking off, and gnosh asked for no other.

// The lines of three chat templates that say how thinking is steered. The
// first is the way of the model on that machine (GLM-5): the effort is one
// of two words or else the most, and every answer opens with a thought.
const (
	dialTemplate = `[gMASK]<sop>
{%- set effective_reasoning_effort = reasoning_effort if reasoning_effort is defined and reasoning_effort in ['low', 'high'] else 'max' -%}
{%- if effective_reasoning_effort is not none -%}<|system|>Reasoning Effort: {{ effective_reasoning_effort | capitalize }}{%- endif -%}
{%- for m in messages -%}{%- if m.role == 'user' -%}<|user|>{{ m.content }}{%- endif -%}{%- endfor -%}
{%- if add_generation_prompt -%}<|assistant|>{{- '<think>' -}}{%- endif -%}`
	switchTemplate = `{%- for m in messages %}<|im_start|>{{ m.role }}
{{ m.content }}<|im_end|>
{% endfor %}{%- if add_generation_prompt %}<|im_start|>assistant
{%- if enable_thinking is defined and enable_thinking is false %}<think>

</think>

{% endif %}{%- endif %}`
	thinkerTemplate = `{%- for m in messages %}<|{{ m.role }}|>{{ m.content }}{% endfor %}{%- if add_generation_prompt %}<|assistant|><think>
{% endif %}`
	plainTemplate = `{%- for m in messages %}[{{ m.role }}] {{ m.content }}
{% endfor %}`
	// One level alone in quotes is no dial gnosh can read: what the least
	// level is called is not said.
	oneLevelTemplate = `{%- if reasoning_effort is not defined %}{%- set reasoning_effort = "medium" %}{%- endif %}Reasoning: {{ reasoning_effort }}`
)

func TestSteerOfTemplate(t *testing.T) {
	for _, c := range []struct {
		name     string
		template string
		want     core.ThinkingSteer
	}{
		{"a dial with no off switch", dialTemplate, core.ThinkingSteer{Efforts: []string{"low", "high"}, Thinks: true}},
		{"an on/off switch", switchTemplate, core.ThinkingSteer{Off: true, Thinks: true}},
		{"a thought and no switch", thinkerTemplate, core.ThinkingSteer{Thinks: true}},
		{"no thinking at all", plainTemplate, core.ThinkingSteer{}},
		{"an effort with one level named", oneLevelTemplate, core.ThinkingSteer{Efforts: []string{"medium"}, Thinks: true}},
	} {
		got := steerOfTemplate(c.template)
		if got.Off != c.want.Off || got.Thinks != c.want.Thinks || !slices.Equal(got.Efforts, c.want.Efforts) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// propsOf is a server's /props with a chat template.
func propsOf(template string) string {
	raw, _ := json.Marshal(map[string]any{
		"default_generation_settings": map[string]any{"n_ctx": 65536},
		"total_slots":                 1,
		"chat_template":               template,
	})
	return string(raw)
}

func TestLlamaCppThinkingSteer(t *testing.T) {
	const oneModel = `{"object":"list","data":[{"id":"glm","object":"model","created":1,"owned_by":"llamacpp"}]}`
	serve := func(t *testing.T, models, props string) core.ThinkingTeller {
		t.Helper()
		f := newFake(t, func(f *fake, w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.URL.Path == "/v1/models":
				io.WriteString(w, models)
			case r.URL.Path == "/props" && props != "":
				io.WriteString(w, props)
			default:
				http.Error(w, `{"error":{"code":404,"message":"File Not Found","type":"not_found_error"}}`, 404)
			}
		})
		teller, ok := f.provider(TypeLlamaCpp, nil).(core.ThinkingTeller)
		if !ok {
			t.Fatal("the llama.cpp provider cannot say how its model's thinking is steered")
		}
		return teller
	}

	t.Run("the template the server runs its model with is read", func(t *testing.T) {
		steer, ok, err := serve(t, oneModel, propsOf(dialTemplate)).ThinkingSteer(context.Background())
		if err != nil || !ok {
			t.Fatalf("ok %v, err %v", ok, err)
		}
		if steer.Off || !steer.Thinks || !slices.Equal(steer.Efforts, []string{"low", "high"}) {
			t.Errorf("steer = %+v, want a dial of low and high with no off switch", steer)
		}
	})
	t.Run("a server that holds several models is not asked for one's", func(t *testing.T) {
		several := `{"object":"list","data":[{"id":"a","status":{"value":"loaded"}},{"id":"b","status":{"value":"unloaded"}}]}`
		if _, ok, err := serve(t, several, propsOf(dialTemplate)).ThinkingSteer(context.Background()); ok || err != nil {
			t.Errorf("ok %v, err %v; want not known and no error", ok, err)
		}
	})
	t.Run("a server with no /props, or no template in it, cannot say", func(t *testing.T) {
		if _, ok, err := serve(t, oneModel, "").ThinkingSteer(context.Background()); ok || err != nil {
			t.Errorf("no /props: ok %v, err %v; want not known and no error", ok, err)
		}
		if _, ok, err := serve(t, oneModel, `{"default_generation_settings":{"n_ctx":4096}}`).ThinkingSteer(context.Background()); ok || err != nil {
			t.Errorf("no template: ok %v, err %v; want not known and no error", ok, err)
		}
	})
}

// A side request that asks a dial for its least effort and gives the
// thought a budget sends both in the words a llama.cpp server reads.
func TestLlamaCppSendsTheEffortAndTheBudgetOfASideRequest(t *testing.T) {
	body := obj{}
	(&openAI{}).llamaFields(body, &core.Request{Thinking: core.Thinking{Effort: "low", BudgetTokens: 256, BudgetNote: "answer now"}})
	kwargs, _ := body["chat_template_kwargs"].(obj)
	if kwargs["reasoning_effort"] != "low" {
		t.Errorf("chat_template_kwargs = %v, want reasoning_effort low", body["chat_template_kwargs"])
	}
	if _, has := kwargs["enable_thinking"]; has {
		t.Errorf("a switch the model does not have was asked for: %v", kwargs)
	}
	if body["reasoning_budget_tokens"] != 256 || body["reasoning_budget_message"] != "answer now" {
		t.Errorf("the budget went out as %v with %v", body["reasoning_budget_tokens"], body["reasoning_budget_message"])
	}
	// A model with no switch at all, asked for nothing: the budget alone.
	body = obj{}
	(&openAI{}).llamaFields(body, &core.Request{Thinking: core.Thinking{BudgetTokens: 256}})
	if _, has := body["chat_template_kwargs"]; has || body["reasoning_budget_tokens"] != 256 {
		t.Errorf("a model with no switch was sent %v, budget %v", body["chat_template_kwargs"], body["reasoning_budget_tokens"])
	}
}

// What a server says of itself in its /props (core.TraitTeller).
func TestLlamaCppServerTraits(t *testing.T) {
	for _, c := range []struct {
		name, props string
		want        core.ServerTraits
	}{
		{"a stock server", propsOf("{{ messages }}"), core.ServerTraits{}},
		{"no /props", "", core.ServerTraits{}},
		{"a template that writes a date", propsOf("{{ current_date }}"), core.ServerTraits{CurrentDate: true}},
		{"save points at cut points, and what a slide keeps moved with them", `{"prompt_tools":true,"cache":{"marks":16,"move":true,"carry":true}}`,
			core.ServerTraits{PromptTools: true, Cache: &core.CacheTraits{Marks: 16, Move: true, Carry: true}}},
		{"both turned off", `{"cache":{"marks":0,"move":false,"carry":false}}`, core.ServerTraits{Cache: &core.CacheTraits{}}},
		{"a model that needs no save points", `{"cache":{"move":true,"carry":false}}`, core.ServerTraits{Cache: &core.CacheTraits{Marks: -1, Move: true}}},
		{"a cache of another kind", `{"prompt_tools":true,"cache":{"ram":8192}}`, core.ServerTraits{PromptTools: true}},
		{"and of another still", `{"prompt_tools":true,"cache":true}`, core.ServerTraits{PromptTools: true}},
	} {
		f := newFake(t, func(f *fake, w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path != "/props" || c.props == "" {
				http.Error(w, `{"error":{"code":404,"message":"File Not Found","type":"not_found_error"}}`, 404)
				return
			}
			io.WriteString(w, c.props)
		})
		got, err := f.provider(TypeLlamaCpp, nil).(core.TraitTeller).ServerTraits(context.Background())
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, cache %+v (%v), want %+v, cache %+v", c.name, got, got.Cache, err, c.want, c.want.Cache)
		}
	}
}
