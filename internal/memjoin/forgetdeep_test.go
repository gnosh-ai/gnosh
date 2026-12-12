package memjoin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// deepSession builds a conversation of three topics: weather (replies
// 1-2), the word (replies 3-5), and sweep logistics (replies 6-7). It
// returns the session and the session id.
func deepSession(t *testing.T) (*transcript.Session, string) {
	t.Helper()
	st := transcript.New(t.TempDir())
	s, err := st.Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	say := func(id, text string, calls ...core.Block) {
		blocks := []core.Block{{Type: "text", Text: text}}
		blocks = append(blocks, calls...)
		if _, err := s.Append(transcript.Entry{Type: transcript.TypeAssistant, Message: core.Message{Role: "assistant", Blocks: blocks}}); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(text string) {
		if _, err := s.Append(transcript.Entry{Type: transcript.TypeUser, Source: transcript.SourcePrompt, Message: core.Message{Role: "user", Blocks: []core.Block{{Type: "text", Text: text}}}}); err != nil {
			t.Fatal(err)
		}
	}
	// Topic 1: weather (2 replies).
	ask("how is the weather")
	say("", "Sunny and 21 degrees today.")
	ask("and tomorrow")
	say("", "Cloudy tomorrow, rain by evening.")
	// Topic 2: the word (3 replies, the middle one with a tool call).
	ask("tell me about girderbeam")
	say("", "The girderbeam is a beam of unusual strength.")
	say("", "Let me check the records.", core.Block{Type: "tool_use", ID: "c1", Name: "Bash", Input: []byte(`{"command":"grep girderbeam records"}`)})
	if _, err := s.Append(transcript.Entry{Type: transcript.TypeUser, Source: transcript.SourceToolResults, Message: core.Message{Role: "user", Blocks: []core.Block{
		{Type: "tool_result", ToolUseID: "c1", Text: "girderbeam: 3 records found"},
	}}}); err != nil {
		t.Fatal(err)
	}
	say("", "Three records mention the girderbeam, all from the 1920s.")
	// Topic 3: sweep logistics (2 replies).
	ask("start the sweep")
	say("", "The sweep is running on both boxes now.")
	ask("how long will it take")
	say("", "About six hours at the current rate.")
	return s, s.ID()
}

// viewText is what the session's view holds, as one string.
func viewText(t *testing.T, s *transcript.Session) string {
	t.Helper()
	msgs, info := s.View(transcript.ViewOptions{})
	_ = info
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(m.Text())
		b.WriteString("\n")
	}
	return b.String()
}

// TestDeepForgetTemporal checks the deep path without a model (the
// endpoint is unreachable, so the contextual widening stands down): the
// matched turn leaves the view whole — its prompt, its replies and the
// prompt that ended it — and the turns of other topics stay.
func TestDeepForgetTemporal(t *testing.T) {
	s, _ := deepSession(t)
	j := &join{ts: s, id: s.ID()}
	told := j.deepForget(context.Background(), "girderbeam")
	if told == "" {
		t.Fatal("deepForget said nothing: the match was not found")
	}
	view := viewText(t, s)
	for _, want := range []string{"Sunny", "rain by evening"} {
		if !strings.Contains(view, want) {
			t.Errorf("the weather topic should stay in the view (no model to widen with), missing %q", want)
		}
	}
	for _, want := range []string{"sweep is running", "six hours"} {
		if !strings.Contains(view, want) {
			t.Errorf("the sweep topic should stay in the view, missing %q", want)
		}
	}
	for _, gone := range []string{"girderbeam", "unusual strength", "Three records", "tell me about", "start the sweep"} {
		if strings.Contains(view, gone) {
			t.Errorf("the girderbeam turn should be gone from the view, found %q", gone)
		}
	}
}

// TestDeepForgetContextual checks the widening with a model: the mock
// endpoint takes every candidate reply, so the whole conversation around
// the match leaves the view.
func TestDeepForgetContextual(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"1 2 5 6"}}]}`))
	}))
	defer srv.Close()
	s, _ := deepSession(t)
	j := &join{ts: s, id: s.ID(), testEndpoint: srv.URL}
	told := j.deepForget(context.Background(), "girderbeam")
	if told == "" {
		t.Fatal("deepForget said nothing: the match was not found")
	}
	view := viewText(t, s)
	// The mock takes replies 1, 2, 5 and 6 (weather and the first sweep
	// reply) beside the matched 3-5. The last sweep reply (7) stays, with
	// the prompt that began its turn taken (it sits inside the taken
	// range's turn end, and held no word of its own to keep it).
	for _, gone := range []string{"Sunny", "rain by evening", "girderbeam", "sweep is running"} {
		if strings.Contains(view, gone) {
			t.Errorf("with the model taking every candidate, %q should be gone from the view", gone)
		}
	}
	for _, want := range []string{"About six hours"} {
		if !strings.Contains(view, want) {
			t.Errorf("the last sweep reply should stay in the view, missing %q", want)
		}
	}
}

// TestDeepForgetLiteral checks the opt-out: /forget <text> literal takes
// only the word, and the turns around it stay.
func TestDeepForgetLiteral(t *testing.T) {
	s, _ := deepSession(t)
	j := &join{ts: s, id: s.ID()}
	j.forgetSlash(context.Background(), &app.SlashContext{
		Args: "girderbeam literal",
		Say:  func(string, ...any) {},
	})
	view := viewText(t, s)
	for _, want := range []string{"Sunny", "sweep", "six hours"} {
		if !strings.Contains(view, want) {
			t.Errorf("literal forget should leave %q in the view", want)
		}
	}
	if strings.Contains(view, "girderbeam") {
		t.Error("literal forget should still scrub the word itself")
	}
}

// TestClassifyParsesNumbers checks the model's reply is read as reply
// numbers, and that an unreachable endpoint takes nothing.
func TestClassifyParsesNumbers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"2 4 [6] nope none"}}]}`))
	}))
	defer srv.Close()
	asks := []ask{{1, "a"}, {2, "b"}, {4, "c"}, {6, "d"}}
	got := classify(context.Background(), srv.URL, "the text", asks)
	if len(got) != 3 || got[0] != 2 || got[1] != 4 || got[2] != 6 {
		t.Errorf("classify gave %v, want [2 4 6]", got)
	}
	// An endpoint that is not there: nothing, no panic.
	if got := classify(context.Background(), "http://127.0.0.1:1", "x", asks); got != nil {
		t.Errorf("classify on a dead endpoint gave %v, want nil", got)
	}
}
