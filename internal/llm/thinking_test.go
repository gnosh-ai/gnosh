package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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

// saysThinking answers a request with a thought, in the field called field.
func saysThinking(field string) string {
	return events(delta(`{"`+field+`":"Hm"}`), delta(`{"content":"Four."}`), finish("stop"))
}

// A request sends back the thinking of the turn in progress and no other
// (DECISIONS 498), and of that only what there is room for; a llama.cpp server
// is sent none.
func TestThinkingOfTheTurnInProgressGoesBack(t *testing.T) {
	turn := []string{"-", "-", "reasoning_content: thought c", "reasoning_content: thought d"}
	none := []string{"-", "-", "-", "-"}
	all := []string{"reasoning_content: thought a", "reasoning_content: thought b", "reasoning_content: thought c", "reasoning_content: thought d"}
	last := []string{"-", "-", "-", "reasoning_content: thought d"}
	n := len(midTurn().Messages)
	for _, tt := range []struct {
		typ, history string
		room         int // where the thinking begins that there is room for
		want         []string
		from         int
	}{
		{TypeOpenAI, "", 0, turn, 4}, {TypeOpenAI, "turn", 0, turn, 4}, {TypeOpenAI, "drop", 0, none, n}, {TypeOpenAI, "keep", 0, all, 0},
		{TypeOpenAI, "", 6, last, 6}, {TypeOpenAI, "keep", 6, last, 6}, {TypeOpenAI, "", n, none, n}, {TypeOpenAI, "keep", n + 1, none, n},
		{TypeLlamaCpp, "", 0, none, n}, {TypeLlamaCpp, "turn", 0, turn, 4}, {TypeLlamaCpp, "keep", 0, all, 0},
	} {
		f := newFake(t, playing(saysThinking("reasoning_content")))
		p := f.provider(tt.typ, func(c *Config) { c.HistoryThinking = tt.history })
		req := midTurn()
		req.ThinkingFrom = tt.room
		// What the server calls it is known once an answer has shown it.
		for _, want := range []struct {
			sent []string
			from int
		}{{none, n}, {tt.want, tt.from}} {
			if got := p.(core.ThinkingResender).ThinkingFrom(req); got != want.from {
				t.Errorf("%s %q, room from %d: the thinking goes back from message %d on, want %d", tt.typ, tt.history, tt.room, got, want.from)
			}
			wantOK(t, drain(p.Stream(context.Background(), req)))
			if got := sentThinking(t, f.last().Body); !slices.Equal(got, want.sent) {
				t.Errorf("%s %q, room from %d, sent %q, want %q", tt.typ, tt.history, tt.room, got, want.sent)
			}
		}
	}
	// Anthropic's API wants the thinking of a turn back, room or not.
	claude, err := New(Config{Type: TypeAnthropic, BaseURL: "http://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	bare := midTurn()
	bare.ThinkingFrom = n
	if got := claude.(core.ThinkingResender).ThinkingFrom(bare); got != 0 {
		t.Errorf("Anthropic's API is sent thinking from message %d on when there is no room for it", got)
	}
	if _, err := New(Config{Type: TypeAnthropic, BaseURL: "http://example.com", HistoryThinking: "turn"}); err == nil {
		t.Error(`"turn" was taken for Anthropic's API`)
	}
}

// A model is sent its thinking in the field its server's answers give it in: a
// server may have two models that differ.
func TestThinkingGoesBackUnderTheServersName(t *testing.T) {
	said := map[string]string{
		"short": `{"reasoning":"Hm"}`,
		"long":  `{"reasoning_content":"Hm"}`,
		"both":  `{"reasoning_content":"Hm","reasoning":"Hm"}`,
		"mute":  `{"content":"Hm"}`,
	}
	f := newFake(t, func(f *fake, w http.ResponseWriter, r *http.Request) {
		var req struct{ Model string }
		if err := json.Unmarshal(f.last().Body, &req); err != nil {
			t.Error(err)
		}
		f.play(w, r, events(delta(said[req.Model]), delta(`{"content":"Four."}`), finish("stop")))
	})
	p := f.provider(TypeOpenAI, nil)
	want := map[string]string{"short": "reasoning: ", "long": "reasoning_content: ", "both": "reasoning_content: "}
	for round := range 3 {
		for _, model := range []string{"short", "long", "both", "mute"} {
			req := midTurn()
			req.Model = model
			wantOK(t, drain(p.Stream(context.Background(), req)))
			sent := []string{"-", "-", "-", "-"}
			if name := want[model]; round > 0 && name != "" {
				sent = []string{"-", "-", name + "thought c", name + "thought d"}
			}
			if got := sentThinking(t, f.last().Body); !slices.Equal(got, sent) {
				t.Errorf("request %d to %q, which says %s, was sent %q, want %q", round, model, said[model], got, sent)
			}
		}
	}
}

// refusing is a server that gives its model's thinking and refuses to be sent
// it back, with body.
func refusing(body string) func(*fake, http.ResponseWriter, *http.Request) {
	return func(f *fake, w http.ResponseWriter, r *http.Request) {
		if sent, _ := io.ReadAll(r.Body); bytes.Contains(sent, []byte(`"reasoning_content"`)) {
			answering(400, nil, body)(f, w, r)
			return
		}
		f.play(w, r, saysThinking("reasoning_content"))
	}
}

// A server that does not take the field refuses it twice, the second time in
// every reply. It is then sent the request without it, and no thinking from then
// on.
func TestThinkingAServerRefusesIsLeftOut(t *testing.T) {
	for _, said := range []string{
		`{"error":{"message":"'messages.5' : for 'role:assistant' the following must be satisfied[('messages.5' : property 'reasoning_content' is unsupported)]","type":"invalid_request_error"}}`,
		`{"detail":[{"type":"extra_forbidden","loc":["body","messages",5,"assistant","reasoning_content"],"msg":"Extra inputs are not permitted"}]}`,
		`{"error":{"message":"不支持reasoning_content字段"}}`,
	} {
		f := newFake(t, refusing(said))
		p := f.provider(TypeOpenAI, nil)
		for range 3 {
			wantOK(t, drain(p.Stream(context.Background(), midTurn())))
		}
		if n := len(f.requests()); n != 5 {
			t.Errorf("%d requests, want the first, the two refused, the same without thinking, and the next", n)
		}
		if got := sentThinking(t, f.last().Body); !slices.Equal(got, []string{"-", "-", "-", "-"}) {
			t.Errorf("after the refusal it was sent %q", got)
		}
		if got, n := p.(core.ThinkingResender).ThinkingFrom(midTurn()), len(midTurn().Messages); got != n {
			t.Errorf("the provider still says it sends thinking back, from message %d on", got)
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
		f := newFake(t, func(f *fake, w http.ResponseWriter, r *http.Request) {
			if len(f.requests()) == 1 {
				f.play(w, r, saysThinking("reasoning_content"))
				return
			}
			answering(c.status, map[string]string{"Retry-After": "20"}, c.said)(f, w, r)
		})
		p := f.provider(TypeOpenAI, nil)
		wantOK(t, drain(p.Stream(context.Background(), midTurn())))
		drain(p.Stream(context.Background(), midTurn()))
		if n := len(f.requests()); n != 2 {
			t.Errorf("%d requests, want the first and the one answered with %d %s", n, c.status, c.said)
		}
		if got := p.(core.ThinkingResender).ThinkingFrom(midTurn()); got != 4 {
			t.Errorf("thinking goes back from message %d on after %d %s", got, c.status, c.said)
		}
	}
}

// Two requests that hold thinking are out at once, of two sub-agents say, when
// the server refuses it: each is answered without it, and those that follow go
// without at once.
func TestThinkingRefusedTwiceAtOnce(t *testing.T) {
	var both sync.WaitGroup
	both.Add(2)
	var n atomic.Int32
	f := newFake(t, func(f *fake, w http.ResponseWriter, r *http.Request) {
		if k := n.Add(1); k == 2 || k == 3 {
			both.Done()
			both.Wait() // (neither is refused before both are out)
		}
		refusing(`{"error":{"message":"property 'reasoning_content' is unsupported"}}`)(f, w, r)
	})
	p := f.provider(TypeOpenAI, nil)
	wantOK(t, drain(p.Stream(context.Background(), midTurn())))
	var asked sync.WaitGroup
	for i := range 2 {
		asked.Go(func() {
			if _, _, _, err := core.Collect(p.Stream(context.Background(), midTurn())); err != nil {
				t.Errorf("request %d of the two: %v", i, err)
			}
		})
	}
	asked.Wait()
	wantOK(t, drain(p.Stream(context.Background(), midTurn())))
	if n := len(f.requests()); n != 8 {
		t.Errorf("%d requests, want the first, three for each of the two, and one more", n)
	}
	if got := sentThinking(t, f.last().Body); !slices.Equal(got, []string{"-", "-", "-", "-"}) {
		t.Errorf("after the refusals it was sent %q", got)
	}
}

// demanding is a server that gives its model's thinking in the field gives and
// refuses a request with a reply in it that lacks the field wants, or has nothing
// there, with body: the APIs of DeepSeek and Kimi do so in a conversation with
// tools (DECISIONS 498).
func demanding(gives, wants, body string) func(*fake, http.ResponseWriter, *http.Request) {
	return func(f *fake, w http.ResponseWriter, r *http.Request) {
		if lacks(f.t, f.last().Body, wants) {
			answering(400, nil, body)(f, w, r)
			return
		}
		f.play(w, r, saysThinking(gives))
	}
}

// lacks reports whether a request has a reply in it with nothing in field.
func lacks(t testing.TB, body []byte, field string) bool {
	var req struct{ Messages []map[string]any }
	if err := json.Unmarshal(body, &req); err != nil {
		t.Error(err)
	}
	return slices.ContainsFunc(req.Messages, func(m map[string]any) bool {
		return m["role"] == "assistant" && (m[field] == nil || m[field] == "")
	})
}

// A server that wants the field in every reply has it there from its first
// refusal on, with the thinking of turns that are over too: such a server reads
// it. A space stands there where the thinking is left out, or the model did not
// think.
func TestThinkingAServerWantsInEveryReply(t *testing.T) {
	with := func(thoughts ...string) (sent []string) {
		for _, s := range thoughts {
			sent = append(sent, "reasoning_content: "+s)
		}
		return sent
	}
	all := with("thought a", "thought b", "thought c", "thought d")
	for _, said := range []string{
		"{\"error\":{\"message\":\"The `reasoning_content` in the thinking mode must be passed back to the API.\",\"type\":\"invalid_request_error\",\"param\":null,\"code\":\"invalid_request_error\"}}",
		`{"error":{"message":"thinking is enabled but reasoning_content is missing in assistant tool call message at index 2","type":"invalid_request_error"}}`,
	} {
		f := newFake(t, demanding("reasoning_content", "reasoning_content", said))
		p := f.provider(TypeOpenAI, nil)
		for i, tt := range []struct {
			room int
			want []string
		}{{0, all}, {0, all}, {6, with(" ", " ", " ", "thought d")}, {len(midTurn().Messages), with(" ", " ", " ", " ")}} {
			req := midTurn()
			req.ThinkingFrom = tt.room
			wantOK(t, drain(p.Stream(context.Background(), req)))
			if got := sentThinking(t, f.last().Body); !slices.Equal(got, tt.want) {
				t.Errorf("request %d, room from %d: sent %q, want %q", i, tt.room, got, tt.want)
			}
			if got := p.(core.ThinkingResender).ThinkingFrom(req); got != tt.room {
				t.Errorf("request %d: the thinking goes back from message %d on, want %d", i, got, tt.room)
			}
		}
		req := midTurn()
		req.Messages[5].Blocks = req.Messages[5].Blocks[1:]
		wantOK(t, drain(p.Stream(context.Background(), req)))
		if got, want := sentThinking(t, f.last().Body), with("thought a", "thought b", " ", "thought d"); !slices.Equal(got, want) {
			t.Errorf("with a reply that did not think: sent %q, want %q", got, want)
		}
		if n := len(f.requests()); n != 6 {
			t.Errorf("%d requests, want the refused one and five", n)
		}
	}

	// One that is sent no thinking is sent the field all the same.
	f := newFake(t, demanding("reasoning_content", "reasoning_content", `{"error":{"message":"reasoning_content is missing"}}`))
	p := f.provider(TypeLlamaCpp, nil)
	wantOK(t, drain(p.Stream(context.Background(), midTurn())))
	if got, want := sentThinking(t, f.last().Body), with(" ", " ", " ", " "); !slices.Equal(got, want) {
		t.Errorf("a server sent no thinking was sent %q, want %q", got, want)
	}

	// What its answers call it is taken for its name, whatever a refusal says:
	// that may come from a template, or from a server behind this one. Before an
	// answer the refusal names it, which may say "reasoning" for a word too, so
	// after the shorter name the longer is tried.
	for _, c := range []struct {
		gives, wants, said string
		answered           bool
		refused            int
	}{
		{"reasoning", "reasoning", "reasoning_content is missing", true, 1},
		{"reasoning_content", "reasoning_content", "the model's reasoning must be passed back", true, 1},
		{"reasoning", "reasoning_content", "reasoning_content is missing", true, 2},
		{"reasoning", "reasoning", "message 1 lacks the field 'reasoning'", false, 1},
		{"reasoning_content", "reasoning_content", "When reasoning is enabled, `reasoning_content` must be sent back in every assistant message.", false, 1},
		{"reasoning_content", "reasoning_content", "the model's reasoning must be passed back", false, 2},
	} {
		f = newFake(t, demanding(c.gives, c.wants, `{"error":{"message":"`+c.said+`"}}`))
		p = f.provider(TypeOpenAI, nil)
		want := c.refused + 2
		if c.answered {
			wantOK(t, drain(p.Stream(context.Background(), &core.Request{Model: "m", Messages: []core.Message{core.UserText("one")}})))
			want++
		}
		for range 2 {
			wantOK(t, drain(p.Stream(context.Background(), midTurn())))
		}
		if n := len(f.requests()); n != want {
			t.Errorf("a server that gives %s, wants %s and says %q was sent %d requests, want %d: %d are refused, once", c.gives, c.wants, c.said, n, want, c.refused)
		}
	}
}

// A refusal of something else that names reasoning is what the caller is told,
// and changes nothing for the thinking of the requests after it, on a server too
// that wants the field in every reply, and looks for that first. A picture is
// left out for it, as for any refusal of one.
func TestThinkingAfterARefusalOfSomethingElse(t *testing.T) {
	picture := core.Block{Type: core.BlockImage, MediaType: "image/png", Data: []byte{1}}
	for _, c := range []struct {
		what, in, said string
		put            func(*core.Request)
		most           int    // how often it may be sent
		told           string // "" where it is answered
	}{
		{"a level it lacks", `"xhigh"`, `{"error":{"message":"Unsupported value: 'xhigh' is not supported with this model.","type":"invalid_request_error","param":"reasoning.effort"}}`,
			func(r *core.Request) { r.Thinking.Effort = "xhigh" }, 3, "xhigh"},
		{"a request too long", "a long thought", `{"error":{"message":"This model's maximum context length is 8192 tokens. However, your messages resulted in 9001 tokens (6000 in the messages, 3001 in their reasoning)."}}`,
			func(r *core.Request) { r.Messages[7].Blocks[0].Text = "a long thought" }, 1, "maximum context length"},
		{"a picture", `"image_url"`, `{"error":{"message":"this reasoning model does not support image input"}}`,
			func(r *core.Request) { r.Messages[8].Blocks = append(r.Messages[8].Blocks, picture) }, 2, ""},
	} {
		for _, every := range []bool{false, true} {
			f := newFake(t, func(f *fake, w http.ResponseWriter, r *http.Request) {
				switch body := f.last().Body; {
				case every && lacks(t, body, "reasoning_content"):
					answering(400, nil, `{"error":{"message":"reasoning_content is missing"}}`)(f, w, r)
				case strings.Contains(string(body), c.in):
					answering(400, nil, c.said)(f, w, r)
				default:
					f.play(w, r, saysThinking("reasoning_content"))
				}
			})
			p := f.provider(TypeOpenAI, nil)
			var before []string
			for range 2 {
				wantOK(t, drain(p.Stream(context.Background(), midTurn())))
				before = sentThinking(t, f.last().Body)
			}
			wrong, sent := midTurn(), len(f.requests())
			c.put(wrong)
			_, _, _, err := core.Collect(p.Stream(context.Background(), wrong))
			if c.told == "" && err != nil || c.told != "" && (err == nil || !strings.Contains(err.Error(), c.told)) {
				t.Errorf("wants it in every reply: %v; %s ended with %v", every, c.what, err)
			}
			if n := len(f.requests()) - sent; n > c.most {
				t.Errorf("wants it in every reply: %v; %s was sent %d times", every, c.what, n)
			}
			sent = len(f.requests())
			wantOK(t, drain(p.Stream(context.Background(), midTurn())))
			if got := sentThinking(t, f.last().Body); !slices.Equal(got, before) || len(f.requests()) != sent+1 {
				t.Errorf("wants it in every reply: %v; after %s it was sent %q in %d requests, want %q in one", every, c.what, got, len(f.requests())-sent, before)
			}
		}
	}
}
