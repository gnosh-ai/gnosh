package app

import (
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
