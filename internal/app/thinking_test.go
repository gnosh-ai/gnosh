package app

import (
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// A model on a chat-completions server goes on from its own thinking at the
// next step of a turn, and in the next turn it is gone; a llama.cpp server
// is sent none.
func TestThinkingGoesBackWithinATurn(t *testing.T) {
	const thought = "The sum is in main.go, so I read that first."
	for _, c := range []struct {
		typ  string
		sent bool
	}{{"openai-compatible", true}, {"llamacpp", false}} {
		w := apptest.NewWorld(t,
			apptest.Reply{Thinking: thought, Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"echo 4","description":"add"}`}}},
			apptest.Reply{Text: "It is 4."},
			apptest.Reply{Text: "Nothing else."})
		w.Settings(`{"providers": {"it": {"type": "` + c.typ + `", "baseUrl": "` + w.Model.URL + `"}}, "model": "it/test-model"}`)
		w.Allow("Bash")
		run(t, w, "-p", "add it up").wantCode(t, 0)
		run(t, w, "-c", "-p", "anything else?").wantCode(t, 0)
		reqs := w.Model.Requests()
		if len(reqs) != 3 {
			t.Fatalf("%s: %d requests, want 3", c.typ, len(reqs))
		}
		if c.sent {
			has(t, c.typ+", the step after", string(reqs[1].Body), thought)
		} else {
			hasNot(t, c.typ+", the step after", string(reqs[1].Body), thought)
		}
		hasNot(t, c.typ+", the next turn", string(reqs[2].Body), thought)
	}
}

// However long one step's thinking is, the turn goes on: it goes back to the
// model where there is room for it, and is left out where there is none. What a
// server refuses is not counted either.
func TestALongThoughtDoesNotEndTheTurn(t *testing.T) {
	const window = 16000
	thinks := func(id, thought string) apptest.Reply {
		return apptest.Reply{Thinking: thought, Calls: []apptest.Call{{ID: id, Name: "Bash", Args: `{"command":"echo 4","description":"add"}`}}}
	}
	for _, c := range []struct {
		name, typ string
		size      int // of the long thought, in bytes
		refused   bool
		sent      bool
	}{
		{"it fits", "openai-compatible", 24000, false, true},
		{"it does not", "openai-compatible", 42000, false, false},
		{"it fills the window", "openai-compatible", 90000, false, false},
		{"the server is sent none", "llamacpp", 42000, false, false},
		{"the server refused it", "openai-compatible", 42000, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := apptest.NewWorld(t)
			if c.refused {
				w.Model.Add(thinks("c0", "a short thought"),
					apptest.Reply{Status: 400, Body: `{"error":{"message":"property 'reasoning_content' is unsupported","type":"invalid_request_error"}}`})
			}
			w.Model.Add(thinks("c1", plainLines("thought", c.size)), thinks("c2", "nearly there"), apptest.Reply{Text: "It is 4."})
			w.Model.SetWindow(window)
			w.Settings(`{"providers": {"it": {"type": "` + c.typ + `", "baseUrl": "` + w.Model.URL + `"}}, "models": {"it/test-model": {"contextWindow": 16000}}, "model": "it/test-model"}`)
			w.Allow("Bash")
			r := run(t, w, "-p", "add it up").wantCode(t, 0)
			has(t, "stdout", r.out, "It is 4.")
			reqs := w.Model.Requests()
			last := reqs[len(reqs)-1]
			if got := strings.Contains(string(last.Body), "thought line 0005"); got != c.sent {
				t.Errorf("the long thought went back: %v, want %v", got, c.sent)
			}
			has(t, "the last request", string(last.Body), "add it up")
			results, want := 0, 2
			for _, m := range last.Messages() {
				if m["role"] == "tool" {
					results++
				}
			}
			if c.refused {
				want = 3 // the short thought's too
			}
			if results != want {
				t.Errorf("the last request holds the results of %d rounds, want %d", results, want)
			}
			if last.In > window {
				t.Errorf("the last request is %d tokens, and the window %d", last.In, window)
			}
		})
	}
}
