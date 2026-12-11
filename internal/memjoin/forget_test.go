package memjoin

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// TestScrubVisibleBlocks checks the /forget path: the scrubber with
// scrubVisibleBlocks set takes the erased text out of the visible
// messages too — the person's prompts, the model's replies and the tool
// results — and reports the change, where /mem redact's scrubber notes
// it and leaves it as it was.
func TestScrubVisibleBlocks(t *testing.T) {
	const word = "girderbeam"
	st := transcript.New(t.TempDir())

	make := func(t *testing.T) *transcript.Session {
		t.Helper()
		s, err := st.Create(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		// A conversation: the person's prompt, the model's reply with a
		// tool call whose input holds the word, and the result.
		for _, en := range []transcript.Entry{
			{Type: transcript.TypeUser, Source: transcript.SourcePrompt, Message: core.Message{Role: "user", Blocks: []core.Block{
				{Type: "text", Text: "what about the " + word + " of it all"},
			}}},
			{Type: transcript.TypeAssistant, Message: core.Message{Role: "assistant", Blocks: []core.Block{
				{Type: "text", Text: "The " + word + " is nine inches."},
				{Type: "tool_use", ID: "call_1", Name: "Bash", Input: []byte(`{"command":"echo ` + word + `"}`)},
			}}},
			{Type: transcript.TypeUser, Source: transcript.SourceToolResults, Message: core.Message{Role: "user", Blocks: []core.Block{
				{Type: "tool_result", ToolUseID: "call_1", Text: word + " confirmed"},
			}}},
		} {
			if _, err := s.Append(en); err != nil {
				t.Fatal(err)
			}
		}
		return s
	}

	t.Run("mem-redact-notes-only", func(t *testing.T) {
		s := make(t)
		sc := &scrubber{e: gnovm.MemErasure{Texts: map[string]string{word: redactedMark}}}
		changed, err := s.Redact(sc.edit)
		if err != nil {
			t.Fatal(err)
		}
		if changed != 0 {
			t.Errorf("mem redact: %d entries changed; visible messages must be left as they are", changed)
		}
		if !sc.shown {
			t.Error("mem redact: visible messages hold the word but shown was not set")
		}
		for _, en := range s.Entries() {
			for _, b := range en.Message.Blocks {
				if !strings.Contains(b.Text, word) && !strings.Contains(string(b.Input), word) {
					continue
				}
				if strings.Contains(b.Text, redactedMark) || strings.Contains(string(b.Input), redactedMark) {
					t.Errorf("mem redact: a visible block was scrubbed: %q / %q", b.Text, string(b.Input))
				}
			}
		}
	})

	t.Run("forget-scrubs-visible", func(t *testing.T) {
		s := make(t)
		sc := &scrubber{e: gnovm.MemErasure{Texts: map[string]string{word: redactedMark}}, scrubVisibleBlocks: true}
		changed, err := s.Redact(sc.edit)
		if err != nil {
			t.Fatal(err)
		}
		if changed != 3 {
			t.Errorf("/forget: %d entries changed, want 3 (prompt, reply, result)", changed)
		}
		if sc.scrubs == 0 {
			t.Error("/forget: scrubs counter is zero; the visible messages were not scrubbed")
		}
		for _, en := range s.Entries() {
			for _, b := range en.Message.Blocks {
				if strings.Contains(b.Text, word) || strings.Contains(string(b.Input), word) {
					t.Errorf("/forget: the word is still in a visible block: %q / %q", b.Text, string(b.Input))
				}
			}
		}
		// The file on disk holds none of it.
		raw, err := os.ReadFile(s.Path())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), word) {
			t.Error("/forget: the session's file still holds the word")
		}
	})
}

// TestForgetSlashArgs checks what forgetSlash says and refuses, with the
// session's parts it needs kept out: bare, too short, and nothing found.
func TestForgetSlashArgs(t *testing.T) {
	st := transcript.New(t.TempDir())
	s, err := st.Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	j := &join{ts: s, id: s.ID()}
	said := ""
	c := &app.SlashContext{
		Args: "",
		Say:  func(format string, a ...any) { said += fmt.Sprintf(format, a...) + "\n" },
	}
	if err := j.forgetSlash(context.Background(), c); err != nil {
		t.Fatalf("bare /forget: %v", err)
	}
	if !strings.Contains(said, "/forget <text>") {
		t.Errorf("bare /forget said %q, want usage", said)
	}
	err = j.forgetSlash(context.Background(), &app.SlashContext{
		Args: "abc",
		Say:  func(string, ...any) {},
	})
	if err == nil || !strings.Contains(err.Error(), "at least 6") {
		t.Errorf("/forget abc: err %v, want the minimum-length refusal", err)
	}
	err = j.forgetSlash(context.Background(), &app.SlashContext{
		Args: "wordnotpresent",
		Say:  func(format string, a ...any) { said = fmt.Sprintf(format, a...) },
	})
	if err != nil {
		t.Fatalf("/forget of an absent word: %v", err)
	}
	if !strings.Contains(said, "Nothing changed") {
		t.Errorf("/forget of an absent word said %q, want nothing-changed", said)
	}
}
