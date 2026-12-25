package app

import (
	"encoding/json"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// What every request carries before the first word of its conversation,
// the system prompt and the tools' descriptions, is held to a budget, as
// internal/prompt holds its texts to theirs. Jae, 18 December 2026: "make
// all core prompts as short as reasonable ... this is to reduce token reads
// without sacrificing effectiveness ... and this itself also as a rule"
// (spec/DECISIONS.md item 459). The tools' descriptions were the larger
// part, about seven times the system prompt, and had no budget at all.
//
// A run's first request is measured: the tools every session has and the
// core, as sent, in bytes. A change that makes it larger says why in the
// same change, and raises the figure here: the core's sentence that an
// inbox-message block is another machine's message, never the user
// speaking (item 460), added 57. NotebookEdit, offered only in a project
// that holds a notebook (item 462), took 842 away: this world has none. Five
// lessons in the core (item 496) added 463. Two lines for clean code (item
// 504) added 32, after the cuts in five other lines that paid for most of
// them. The Skill tool, in every session since gnosh has skills of its own
// (item 509), added 506.
func TestWhatARunSendsFirst(t *testing.T) {
	const budget = 16088 // bytes of system prompt and tool list, as sent

	w := apptest.NewWorld(t, apptest.Reply{Text: "ok"})
	run(t, w, "-p", "hi").wantCode(t, 0)
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools json.RawMessage `json:"tools"`
	}
	if err := json.Unmarshal(w.Model.Requests()[0].Body, &req); err != nil {
		t.Fatal(err)
	}
	n := len(req.Tools)
	for _, m := range req.Messages {
		if m.Role == "system" {
			n += len(m.Content)
		}
	}
	if n > budget {
		t.Errorf("a run's first request carries %d bytes of system prompt and tools, over the budget of %d", n, budget)
	}
}
