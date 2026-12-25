package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// midTurn is a conversation in the middle of its second turn, whose replies
// all thought.
func midTurn() *core.Request {
	think := func(s string) core.Block { return core.Block{Type: core.BlockThinking, Text: s} }
	result := func(id string) core.Message {
		return core.Message{Role: core.RoleUser, Blocks: []core.Block{core.ToolResultBlock(id, core.TextResult("ok"))}}
	}
	call := func(id, thought string) core.Message {
		return core.Message{Role: core.RoleAssistant, Blocks: []core.Block{think(thought), core.ToolUse(id, "Read", json.RawMessage(`{}`))}}
	}
	return &core.Request{Model: "m", Messages: []core.Message{
		core.UserText("one"), call("a", "thought a"), result("a"),
		{Role: core.RoleAssistant, Blocks: []core.Block{think("thought b"), core.Text("Done.")}},
		core.UserText("two"), call("c", "thought c"), result("c"), call("d", "thought d"), result("d"),
	}}
}

// sentThinking lists the thinking of each reply in a request's body, with the
// name of its field.
func sentThinking(t *testing.T, body []byte) []string {
	t.Helper()
	var req struct{ Messages []map[string]any }
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range req.Messages {
		if m["role"] != "assistant" {
			continue
		}
		s := "-"
		for _, k := range []string{"reasoning_content", "reasoning"} {
			if v, ok := m[k].(string); ok {
				s = k + ": " + v
			}
		}
		out = append(out, s)
	}
	return out
}

// A request sends back the thinking of the turn in progress and no other
// (DECISIONS 498); a llama.cpp server is sent none.
func TestThinkingOfTheTurnInProgressGoesBack(t *testing.T) {
	turn := []string{"-", "-", "reasoning_content: thought c", "reasoning_content: thought d"}
	none := []string{"-", "-", "-", "-"}
	all := []string{"reasoning_content: thought a", "reasoning_content: thought b", "reasoning_content: thought c", "reasoning_content: thought d"}
	for _, tt := range []struct {
		typ, history string
		want         []string
	}{
		{TypeOpenAI, "", turn}, {TypeOpenAI, "turn", turn}, {TypeOpenAI, "drop", none}, {TypeOpenAI, "keep", all},
		{TypeLlamaCpp, "", none}, {TypeLlamaCpp, "turn", turn}, {TypeLlamaCpp, "keep", all},
	} {
		f := newFake(t, playing(okStream))
		p := f.provider(tt.typ, func(c *Config) { c.HistoryThinking = tt.history })
		wantOK(t, drain(p.Stream(context.Background(), midTurn())))
		if got := sentThinking(t, f.last().Body); !slices.Equal(got, tt.want) {
			t.Errorf("%s %q sent %q, want %q", tt.typ, tt.history, got, tt.want)
		}
		if got, want := p.(core.ThinkingResender).ResendsThinking(midTurn()), tt.want[3] != "-"; got != want {
			t.Errorf("%s %q: ResendsThinking = %v", tt.typ, tt.history, got)
		}
		// A request that has no room for any goes without.
		bare := midTurn()
		bare.NoPastThinking = true
		wantOK(t, drain(p.Stream(context.Background(), bare)))
		if got := sentThinking(t, f.last().Body); !slices.Equal(got, none) || p.(core.ThinkingResender).ResendsThinking(bare) {
			t.Errorf("%s %q sent %q with a request that was to have none", tt.typ, tt.history, got)
		}
	}
	// Anthropic's API wants the thinking of a turn back, room or not.
	claude, err := New(Config{Type: TypeAnthropic, BaseURL: "http://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if !claude.(core.ThinkingResender).ResendsThinking(&core.Request{Model: "m", NoPastThinking: true}) {
		t.Error("Anthropic's API is sent no thinking when there is no room for it")
	}
	if _, err := New(Config{Type: TypeAnthropic, BaseURL: "http://example.com", HistoryThinking: "turn"}); err == nil {
		t.Error(`"turn" was taken for Anthropic's API`)
	}
}

// A server is sent thinking under the name its answers give it.
func TestThinkingGoesBackUnderTheServersName(t *testing.T) {
	for field, name := range map[string]string{
		`{"reasoning":"Hm"}`:                          "reasoning",
		`{"reasoning_content":"Hm"}`:                  "reasoning_content",
		`{"reasoning_content":"Hm","reasoning":"Hm"}`: "reasoning_content",
	} {
		f := newFake(t, playing(events(delta(field), delta(`{"content":"Four."}`), finish("stop"))))
		p := f.provider(TypeOpenAI, nil)
		wantOK(t, drain(p.Stream(context.Background(), midTurn())))
		wantOK(t, drain(p.Stream(context.Background(), midTurn())))
		want := []string{"-", "-", name + ": thought c", name + ": thought d"}
		if got := sentThinking(t, f.last().Body); !slices.Equal(got, want) {
			t.Errorf("after %s it was sent %q, want %q", field, got, want)
		}
	}
}

// A server that does not take the field is sent the request again without
// it, and no thinking from then on.
func TestThinkingAServerRefusesIsLeftOut(t *testing.T) {
	refuse := func(body string) func(*fake, http.ResponseWriter, *http.Request) {
		return func(f *fake, w http.ResponseWriter, r *http.Request) {
			if bytes.Contains(f.last().Body, []byte(`"reasoning_content"`)) {
				answering(400, nil, body)(f, w, r)
				return
			}
			f.play(w, r, okStream)
		}
	}
	for _, said := range []string{
		`{"error":{"message":"'messages.5' : for 'role:assistant' the following must be satisfied[('messages.5' : property 'reasoning_content' is unsupported)]","type":"invalid_request_error"}}`,
		`{"detail":[{"type":"extra_forbidden","loc":["body","messages",5,"assistant","reasoning_content"],"msg":"Extra inputs are not permitted"}]}`,
	} {
		f := newFake(t, refuse(said))
		p := f.provider(TypeOpenAI, nil)
		wantOK(t, drain(p.Stream(context.Background(), midTurn())))
		wantOK(t, drain(p.Stream(context.Background(), midTurn())))
		if n := len(f.requests()); n != 3 {
			t.Errorf("%d requests, want the refused one, the same without thinking, and the next", n)
		}
		if got := sentThinking(t, f.last().Body); !slices.Equal(got, []string{"-", "-", "-", "-"}) {
			t.Errorf("after the refusal it was sent %q", got)
		}
		if p.(core.ThinkingResender).ResendsThinking(midTurn()) {
			t.Error("the provider still says it sends thinking back")
		}
	}

	// A refusal of anything else is the caller's, once, and thinking still goes
	// with the next request.
	for _, c := range []struct {
		status int
		said   string
	}{
		{400, `{"error":{"message":"reasoning_effort must be low, medium or high"}}`},
		{400, `{"error":{"message":"microsoft/phi-4-reasoning takes no tools"}}`},
		{429, `{"error":{"message":"Rate limit reached for model microsoft/phi-4-reasoning on requests per minute"}}`},
		{429, `{"error":{"message":"Too many requests with reasoning. Try again in 20s."}}`},
	} {
		f := newFake(t, answering(c.status, map[string]string{"Retry-After": "20"}, c.said))
		p := f.provider(TypeOpenAI, nil)
		drain(p.Stream(context.Background(), midTurn()))
		if n := len(f.requests()); n != 1 {
			t.Errorf("%d requests after %d %s", n, c.status, c.said)
		}
		if !p.(core.ThinkingResender).ResendsThinking(midTurn()) {
			t.Errorf("no thinking is sent after %d %s", c.status, c.said)
		}
	}
}

// What a server refuses is a name for the thinking. The first request may hold
// some, of a session opened again in the middle of a turn, before an answer
// has told the server's own name for it, which it is sent from then on.
func TestThinkingRefusedUnderOneNameGoesUnderAnother(t *testing.T) {
	f := newFake(t, func(f *fake, w http.ResponseWriter, r *http.Request) {
		if bytes.Contains(f.last().Body, []byte(`"reasoning_content"`)) {
			answering(400, nil, `{"error":{"message":"不支持reasoning_content字段"}}`)(f, w, r)
			return
		}
		f.play(w, r, events(delta(`{"reasoning":"Hm"}`), delta(`{"content":"Four."}`), finish("stop")))
	})
	p := f.provider(TypeOpenAI, nil)
	for i, want := range [][]string{{"-", "-", "-", "-"}, {"-", "-", "reasoning: thought c", "reasoning: thought d"}} {
		wantOK(t, drain(p.Stream(context.Background(), midTurn())))
		if got := sentThinking(t, f.last().Body); !slices.Equal(got, want) {
			t.Errorf("request %d went with %q, want %q", i, got, want)
		}
	}
	if n := len(f.requests()); n != 3 {
		t.Errorf("%d requests, want the refused one, the same without thinking, and the next", n)
	}
}
