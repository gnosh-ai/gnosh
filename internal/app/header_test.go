package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// A conversation keeps its header from one gnosh to the next
// (spec/DECISIONS.md item 482): a session opened again in a gnosh whose
// system prompt or tools differ sends the ones the conversation began
// with, so that its model server's cache still holds; what holds now goes
// to the model once, in a note after everything it has read; and the
// thinking levels learned of the model are kept with it.

// mainRequests are the session's own requests, in order: the ones whose
// system message is gnosh's.
func mainRequests(m *apptest.Model) []apptest.Request {
	var out []apptest.Request
	for _, r := range m.Requests() {
		if msgs := r.Messages(); len(msgs) > 0 && msgs[0]["role"] == "system" &&
			strings.Contains(contentText(msgs[0]["content"]), "coding agent inside gnosh") {
			out = append(out, r)
		}
	}
	return out
}

// contentText is a message's content as text.
func contentText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	data, _ := json.Marshal(v)
	return string(data)
}

// systemOf is a request's system message.
func systemOf(r apptest.Request) string { return contentText(r.Messages()[0]["content"]) }

// afterSystem is a request's messages after the system message, as text.
func afterSystem(r apptest.Request) string {
	var b strings.Builder
	for _, m := range r.Messages()[1:] {
		b.WriteString(contentText(m["content"]))
		b.WriteString("\n")
	}
	return b.String()
}

func TestHeaderIsKeptWhenTheSystemPromptChanges(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "First."}, apptest.Reply{Text: "Second."}, apptest.Reply{Text: "Third."})
	run(t, w, "-p", "hello").wantCode(t, 0)
	// A newer gnosh, as far as the header goes: the system prompt has a
	// part it did not have.
	run(t, w, "-c", "--append-system-prompt", "Always answer in verse.", "-p", "again").wantCode(t, 0)
	run(t, w, "-c", "--append-system-prompt", "Always answer in verse.", "-p", "once more").wantCode(t, 0)
	reqs := mainRequests(w.Model)
	if len(reqs) != 3 {
		t.Fatalf("the session made %d requests of its own, want 3", len(reqs))
	}
	if systemOf(reqs[1]) != systemOf(reqs[0]) || systemOf(reqs[2]) != systemOf(reqs[0]) {
		t.Errorf("the system prompt changed under the conversation:\nfirst: %q\nthen:  %q", systemOf(reqs[0]), systemOf(reqs[1]))
	}
	hasNot(t, "the kept system prompt", systemOf(reqs[1]), "Always answer in verse.")
	has(t, "the request after the newer gnosh opened the session", afterSystem(reqs[1]),
		"gnosh changed since this conversation began", "Instructions, new or changed:\nAlways answer in verse.")
	// Told once: the next request carries the note where it went, and no other.
	if n := strings.Count(afterSystem(reqs[2]), "gnosh changed since this conversation began"); n != 1 {
		t.Errorf("the third request holds the note %d times, want 1", n)
	}
	if !strings.Contains(afterSystem(reqs[2]), "hello") {
		t.Errorf("the conversation is not whole in the third request")
	}
}

func TestHeaderKeepsTheToolsWhereTheServerShowsThem(t *testing.T) {
	for _, shows := range []bool{true, false} {
		w := apptest.NewWorld(t, apptest.Reply{Text: "First."}, apptest.Reply{Text: "Second."})
		w.Model.SetPromptTools(shows)
		run(t, w, "-p", "hello").wantCode(t, 0)
		run(t, w, "-c", "--tools", "Read,Bash", "-p", "again").wantCode(t, 0)
		reqs := mainRequests(w.Model)
		if len(reqs) != 2 {
			t.Fatalf("shows %v: the session made %d requests of its own, want 2", shows, len(reqs))
		}
		names := func(v any) []string {
			list, _ := v.([]any)
			var out []string
			for _, item := range list {
				fn, _ := item.(map[string]any)["function"].(map[string]any)
				out = append(out, contentText(fn["name"]))
			}
			return out
		}
		first, second := reqs[0].JSON, reqs[1].JSON
		if got := strings.Join(names(second["tools"]), ","); got != "Read,Bash" && got != "Bash,Read" {
			t.Errorf("shows %v: the second request may call %s, want Read and Bash", shows, got)
		}
		if shows {
			if strings.Join(names(second["prompt_tools"]), ",") != strings.Join(names(first["tools"]), ",") {
				t.Errorf("the prompt does not show the tools it began with: %v, then %v", names(first["tools"]), names(second["prompt_tools"]))
			}
			has(t, "the request after the tools changed", afterSystem(reqs[1]), "Tools taken away, which can no longer be called:")
			continue
		}
		if _, ok := second["prompt_tools"]; ok {
			t.Errorf("a server that cannot show one list and take another was sent prompt_tools")
		}
		hasNot(t, "a header made new", afterSystem(reqs[1]), "gnosh changed since this conversation began")
	}
}

func TestThinkingLevelsAreKeptWithTheConversation(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "First."}, apptest.Reply{Text: "Second."})
	w.Model.SetTemplate(`{%- set e = reasoning_effort if reasoning_effort is defined and reasoning_effort in ['low', 'high'] else 'max' -%}
<|system|>Reasoning Effort: {{ e }}{%- for m in messages -%}<|{{ m.role }}|>{{ m.content }}{%- endfor -%}<|assistant|><think>`)
	run(t, w, "-p", "think about it").wantCode(t, 0)
	// The server is slow to say, or says nothing, as the session opens
	// again: what it said before stands.
	w.Model.SetTemplate("")
	run(t, w, "-c", "-p", "and again").wantCode(t, 0)
	reqs := mainRequests(w.Model)
	if len(reqs) != 2 {
		t.Fatalf("the session made %d requests of its own, want 2", len(reqs))
	}
	for i, r := range reqs {
		hasNot(t, "request "+string(rune('1'+i)), string(r.Body), "enable_thinking")
	}
}

func TestHeaderChange(t *testing.T) {
	tool := func(name, desc string) core.ToolSpec {
		return core.ToolSpec{Name: name, Description: desc, InputSchema: json.RawMessage(`{"type": "object"}`)}
	}
	c := headerChange(
		[]string{"Rule one.\n\nRule two.", "Style: plain."},
		[]string{"Rule one.\n\nRule two, now with more words.", "Style: plain."},
		[]core.ToolSpec{tool("Read", "Reads."), tool("NotebookEdit", "Edits a notebook."), tool("Bash", "Runs.")},
		[]core.ToolSpec{tool("Read", "Reads a file."), {Name: "Bash", Description: "Runs.", InputSchema: json.RawMessage(`{"type":"object"}`)}, tool("Lookup", "Finds.")},
	)
	if len(c.Instructions) != 1 || c.Instructions[0] != "Rule two, now with more words." {
		t.Errorf("instructions %q", c.Instructions)
	}
	if len(c.Gone) != 1 || c.Gone[0] != "Rule two." {
		t.Errorf("gone %q", c.Gone)
	}
	if len(c.Tools) != 1 || !strings.Contains(c.Tools[0], `"name":"Lookup"`) {
		t.Errorf("new tools %q", c.Tools)
	}
	if len(c.Changed) != 1 || !strings.Contains(c.Changed[0], `"description":"Reads a file."`) {
		t.Errorf("changed tools %q (Bash differs only in spaces, which is no change)", c.Changed)
	}
	if len(c.Removed) != 1 || c.Removed[0] != "NotebookEdit" {
		t.Errorf("removed %q", c.Removed)
	}
}
