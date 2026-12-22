package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// The tests of how gnosh learns the way a model's thinking is steered
// (model.go thinkingLevels, steeredLevels; spec/DECISIONS.md item 453).
// Jae, 17 December 2026, of a machine of his whose model has no switch that
// turns thinking off: gnosh's short checks asked it for "off", its server
// took no notice, and four in five of them were cut off mid-thought.

// teller is a provider that says how its model's thinking is steered.
type teller struct {
	core.Provider
	steer core.ThinkingSteer
	known bool
	err   error
}

func (t teller) ThinkingSteer(context.Context) (core.ThinkingSteer, bool, error) {
	return t.steer, t.known, t.err
}

// Who names a model's thinking levels: the settings first, then what gnosh
// knows of the model by its name; a model neither speaks of is taken for
// one with an on/off switch, which is not sure.
func TestThinkingLevels(t *testing.T) {
	local := config.Provider{ID: "local", Type: "llamacpp"}
	for _, c := range []struct {
		name string
		pc   config.Provider
		cm   config.Model
		reg  bool
		id   string
		want []string
		sure bool
	}{
		{"the settings' own list", local, config.Model{ThinkingLevels: config.Value[[]string]{V: []string{"a", "b"}, Set: true}}, true, "glm-5.3-flash", []string{"a", "b"}, true},
		{"the settings' empty list: no switch", local, config.Model{ThinkingLevels: config.Value[[]string]{Set: true}}, true, "anything", nil, true},
		{"a model known by its name", local, config.Model{}, false, "gpt-oss-120b", []string{"low", "medium", "high"}, true},
		{"the model of that machine: a dial with no off", local, config.Model{}, false, "glm-5.3-flash", []string{"low", "high"}, true},
		{"and by any spelling of its name", local, config.Model{}, true, "GLM-5.3-Flash-UD-Q4_K_XL", []string{"low", "high"}, true},
		{"a model nothing speaks of", local, config.Model{}, false, "some-new-model", []string{"off", "on"}, false},
	} {
		got, sure := thinkingLevels(c.pc, c.cm, c.reg, c.id)
		if !slices.Equal(got, c.want) || sure != c.sure {
			t.Errorf("%s: %v (sure %v), want %v (sure %v)", c.name, got, sure, c.want, c.sure)
		}
	}
}

// What gnosh makes of what a server's template says, and what it falls back
// on when the server cannot say.
func TestSteeredLevels(t *testing.T) {
	assumed := []string{"off", "on"}
	for _, c := range []struct {
		name   string
		prov   core.Provider
		want   []string
		thinks bool
	}{
		{"a provider that cannot tell", nil, assumed, false},
		{"a server that does not know", teller{}, assumed, false},
		{"a server that does not answer", teller{known: true, err: errors.New("connection refused")}, assumed, false},
		{"a template with an off switch", teller{known: true, steer: core.ThinkingSteer{Off: true, Thinks: true}}, []string{"off", "on"}, false},
		{"a dial with no off switch", teller{known: true, steer: core.ThinkingSteer{Efforts: []string{"low", "high"}, Thinks: true}}, []string{"low", "high"}, false},
		{"an off switch and a dial: the switch is the least", teller{known: true, steer: core.ThinkingSteer{Off: true, Efforts: []string{"low", "high"}, Thinks: true}}, []string{"off", "on"}, false},
		{"a dial whose least level is not named", teller{known: true, steer: core.ThinkingSteer{Efforts: []string{"medium"}, Thinks: true}}, nil, true},
		{"a thought and no switch at all", teller{known: true, steer: core.ThinkingSteer{Thinks: true}}, nil, true},
		{"no thinking at all", teller{known: true}, nil, false},
	} {
		got, thinks, _ := steeredLevels(context.Background(), c.prov, assumed)
		if !slices.Equal(got, c.want) || thinks != c.thinks {
			t.Errorf("%s: %v (thinks %v), want %v (thinks %v)", c.name, got, thinks, c.want, c.thinks)
		}
	}
}

// The whole program against a server whose template shows a dial with no
// off switch, for a model gnosh does not know by name: the session's own
// request asks for no level and no switch (the server's own level stands,
// and what it has read of a conversation is not read again), and /status
// says the model is at its own default.
func TestModelWithADialIsLearnedFromItsServer(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "ok"})
	w.Model.SetTemplate(`{%- set e = reasoning_effort if reasoning_effort is defined and reasoning_effort in ['low', 'high'] else 'max' -%}
<|system|>Reasoning Effort: {{ e }}{%- for m in messages -%}<|{{ m.role }}|>{{ m.content }}{%- endfor -%}<|assistant|><think>`)
	run(t, w, "-p", "think about it").wantCode(t, 0)
	own := string(w.Model.Requests()[0].Body)
	hasNot(t, "the session's own request", own, "enable_thinking", "reasoning_effort")
	has(t, "the session's own request", own, `"reasoning_budget_tokens":4096`)

	r := run(t, w, "-p", "/status").wantCode(t, 0)
	has(t, "/status", r.out, "thinking     the model's own default, at most 4096 tokens before a reply")

	// With no template shown, the model is taken for one with a switch, as
	// before.
	w = apptest.NewWorld(t, apptest.Reply{Text: "ok"})
	run(t, w, "-p", "think about it").wantCode(t, 0)
	has(t, "a server that shows no template", string(w.Model.Requests()[0].Body), `"enable_thinking":true`)
}
