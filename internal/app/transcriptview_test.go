package app

import (
	"encoding/json"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The transcript view's entries: the conversation the rewinds left, each
// prompt, reply and result whole, the work of a popped step too, a
// reply's model from the usage entry written after it, and what each
// entry is.
func TestTranscriptEntries(t *testing.T) {
	ts, err := transcript.New(t.TempDir()).Create("/work/app")
	if err != nil {
		t.Fatal(err)
	}
	defer ts.Close()
	reply := core.Message{Role: core.RoleAssistant, Blocks: []core.Block{
		{Type: core.BlockThinking, Text: "read it first"},
		core.ToolUse("c1", "Read", json.RawMessage(`{"file_path":"/work/app/a.go"}`)),
	}}
	if _, err := ts.Append(transcript.PromptEntry("an earlier prompt")); err != nil {
		t.Fatal(err)
	}
	first, err := ts.Append(transcript.PromptEntry("fix the test"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = ts.AppendAll(
		transcript.PromptEntry("a turn the rewind cuts off"),
		transcript.RewindEntry(first.UUID),
		transcript.PushEntry("fix", "make the test pass", "c0"),
		transcript.AssistantEntry(reply, core.StopToolUse),
		transcript.UsageEntry(core.Usage{InputTokens: 10}, "qwen/qwen3.8-27b", 0),
		transcript.UserEntry(core.Message{Role: core.RoleUser, Blocks: []core.Block{core.ToolResultBlock("c1", core.TextResult("package app"))}}, transcript.SourceToolResults),
		transcript.PopEntry("fix", "make the test pass", "it passes", "c2"),
		transcript.UserEntry(core.UserText("a hook's word"), transcript.SourceHook),
	)
	if err != nil {
		t.Fatal(err)
	}
	got := (&live{ts: ts}).transcriptEntries()
	var kinds []string
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	want := []string{"prompt", "prompt", "frame", "reply", "results", "frame", "hook"}
	if len(kinds) != len(want) {
		t.Fatalf("kinds %q, want %q", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("kinds %q, want %q", kinds, want)
		}
	}
	if got[1].Message.Blocks[0].Text != "fix the test" {
		t.Errorf("the second prompt is %q", got[1].Message.Blocks[0].Text)
	}
	if r := got[3]; r.Model != "qwen/qwen3.8-27b" || len(r.Message.Blocks) != 2 || r.Message.Blocks[0].Text != "read it first" {
		t.Errorf("the reply: model %q, blocks %+v", r.Model, r.Message.Blocks)
	}
	if f := got[5]; f.Op != "pop" || f.Frame != "fix" || f.Text != "it passes" {
		t.Errorf("the pop: %+v", f)
	}
	if (&live{}).transcriptEntries() != nil {
		t.Errorf("a session with no file has entries")
	}
}

// The transcript view's entries say who sent a prompt the person did not
// type, who wrote a note to the model, and which turn each entry is of:
// the answers view (Ctrl+Q) finds the person's own prompts, and the turns
// that came of each, by them. A note told between turns has no turn.
func TestTranscriptEntriesSourceAndTurn(t *testing.T) {
	ts, err := transcript.New(t.TempDir()).Create("/work/app")
	if err != nil {
		t.Fatal(err)
	}
	defer ts.Close()
	l := newSessionLog(ts, nil)
	var all []transcript.Entry
	for _, e := range []agent.Entry{
		{Kind: agent.EntryPrompt, ID: "p1", Turn: "t1", Blocks: []core.Block{core.Text("fix the test")}},
		{Kind: agent.EntryAssistant, Turn: "t1", Message: core.AssistantText("Fixed."), StopReason: core.StopEndTurn},
		{Kind: agent.EntryNote, Source: "background", Blocks: []core.Block{core.Text("A background command ended.")}},
		{Kind: agent.EntryAssistant, Turn: "t2", Message: core.AssistantText("It ended well."), StopReason: core.StopEndTurn},
		{Kind: agent.EntryPrompt, ID: "p2", Turn: "t3", Source: "cron", Blocks: []core.Block{core.Text("check the deploy")}},
		{Kind: agent.EntryPrompt, ID: "p3", Turn: "t4", Hidden: true, Source: "away", Blocks: []core.Block{core.Text("work on")}},
	} {
		all = append(all, l.encode(e)...)
	}
	if _, err := ts.AppendAll(all...); err != nil {
		t.Fatal(err)
	}
	got := (&live{ts: ts}).transcriptEntries()
	type seen struct{ kind, source, turn string }
	want := []seen{
		{"prompt", "", "t1"}, {"reply", "", "t1"}, {"notice", "background", ""}, {"reply", "", "t2"},
		{"prompt", "cron", "t3"}, {"notice", "away", "t4"},
	}
	if len(got) != len(want) {
		t.Fatalf("%d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if g := (seen{got[i].Kind, got[i].Source, got[i].Turn}); g != w {
			t.Errorf("entry %d is %+v, want %+v", i, g, w)
		}
	}
}

// A thought the person stopped half way is in the transcript view (Ctrl+O):
// the reply held no words and no call, so it is kept out of the model's
// view, but what it thought is the person's to read again, under the
// reason it ended (spec/DECISIONS.md item 476). A reply kept out with no
// thought in it shows nothing.
func TestTranscriptShowsAStoppedThought(t *testing.T) {
	ts, err := transcript.New(t.TempDir()).Create("/work/app")
	if err != nil {
		t.Fatal(err)
	}
	defer ts.Close()
	l := newSessionLog(ts, nil)
	half := core.Message{Role: core.RoleAssistant, Blocks: []core.Block{{Type: core.BlockThinking, Text: "the port is read twice, so"}}}
	var all []transcript.Entry
	for _, e := range []agent.Entry{
		{Kind: agent.EntryPrompt, ID: "p1", Turn: "t1", Blocks: []core.Block{core.Text("why does it hang?")}},
		{Kind: agent.EntryAssistant, Turn: "t1", Message: half, StopReason: core.StopCancelled, Silent: true},
		{Kind: agent.EntryPrompt, ID: "p2", Turn: "t2", Blocks: []core.Block{core.Text("go on")}},
		{Kind: agent.EntryAssistant, Turn: "t2", Message: core.Message{Role: core.RoleAssistant}, StopReason: core.StopError, Silent: true},
	} {
		all = append(all, l.encode(e)...)
	}
	if _, err := ts.AppendAll(all...); err != nil {
		t.Fatal(err)
	}
	// What the model is sent of the stopped reply holds no thought: the
	// file's message is empty, and the thought is gnosh's record alone.
	for _, e := range ts.Entries() {
		if e.Type == transcript.TypeAssistant && len(e.Message.Blocks) != 0 {
			t.Fatalf("a reply kept out of every view has a message: %+v", e.Message.Blocks)
		}
	}
	got := (&live{ts: ts}).transcriptEntries()
	if len(got) != 4 {
		t.Fatalf("%d entries, want 4: %+v", len(got), got)
	}
	r := got[1]
	if r.Kind != "reply" || r.Stop != core.StopCancelled || len(r.Message.Blocks) != 1 || r.Message.Blocks[0].Text != "the port is read twice, so" {
		t.Errorf("the stopped reply: kind %q, stop %q, blocks %+v", r.Kind, r.Stop, r.Message.Blocks)
	}
	if e := got[3]; e.Kind != "reply" || e.Stop != core.StopError || len(e.Message.Blocks) != 0 {
		t.Errorf("a reply kept out with nothing in it: %+v", e)
	}
}
