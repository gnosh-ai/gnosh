package improve

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The tests of gnosh's work on itself (spec/DECISIONS.md item 443), its
// settings, prices, book and digest.

// settings are the settings of a machine that proposes and merges.
func settings(t *testing.T) Settings {
	return Settings{
		On: true, Every: 4 * time.Hour, Budget: 100,
		Models:  []string{"claude-opus-5-5", "claude-fable-5-2"},
		Propose: "anthropic/claude-opus-5-5", Review: "claude-fable-5-2",
		Merge: true, Repo: "gnosh-ai/gnosh", Source: t.TempDir(), CI: "devbox", CIAddr: "root@203.0.113.9",
	}
}

// The allowlist decides who proposes and who merges: a machine on a model
// that is not on it does neither, a fix is reviewed by another model than
// wrote it, and nothing is merged untested.
func TestSettingsProblems(t *testing.T) {
	s := settings(t)
	propose, merge := s.Problems()
	require.Empty(t, propose)
	require.Empty(t, merge)

	qwen := s
	qwen.Propose, qwen.Review = "local/qwen3.8-27b", "local/qwen3.8-27b"
	propose, merge = qwen.Problems()
	require.Contains(t, strings.Join(propose, "\n"), `improvePropose "local/qwen3.8-27b" is not on improveModels`)
	require.Contains(t, strings.Join(merge, "\n"), `improveReview "local/qwen3.8-27b" is not on improveModels`)

	same := s
	same.Review = "claude-opus-5-5"
	_, merge = same.Problems()
	require.Contains(t, strings.Join(merge, "\n"), "a fix is reviewed by another")

	untested := s
	untested.CIAddr = ""
	propose, merge = untested.Problems()
	require.Empty(t, propose)
	require.Contains(t, strings.Join(merge, "\n"), "nothing is merged untested")

	off := s
	off.On, off.Merge = false, false
	propose, merge = off.Problems()
	require.Equal(t, []string{"improve is off"}, propose)
	require.Contains(t, merge, "improveMerge is off on this machine")
}

// The options of a config come through, with improveCI's declared host.
func TestFromConfig(t *testing.T) {
	cfg := &config.Config{Hosts: []config.Host{{Name: "devbox", SSH: "root@203.0.113.9"}}}
	cfg.Options.Improve.V = true
	cfg.Options.ImproveEvery.V = 240
	cfg.Options.ImproveBudget.V = 100
	cfg.Options.ImproveModels = []config.ListItem{{V: "claude-opus-5-5"}}
	cfg.Options.ImprovePropose.V = "claude-opus-5-5"
	cfg.Options.ImproveCI.V = "devbox"
	cfg.Options.ImprovePrivate = []config.ListItem{{V: "secret-project"}}
	s := FromConfig(cfg)
	require.True(t, s.On)
	require.Equal(t, 4*time.Hour, s.Every)
	require.Equal(t, 100.0, s.Budget)
	require.Equal(t, "root@203.0.113.9", s.CIAddr)
	require.Equal(t, []string{"secret-project"}, s.Private)
	require.True(t, s.Allowed("anthropic/claude-opus-5-5"))
	require.False(t, s.Allowed("claude-fable-5-2"))
}

// What a model's requests cost, at list prices, cache writes at the
// one-hour price; a model with no known price at the dearest.
func TestCost(t *testing.T) {
	u := Usage{Input: 1_000_000, Output: 100_000, CacheWrite: 200_000, CacheRead: 2_000_000}
	// 4 + 2 + 0.2*8 + 2*0.2
	require.InDelta(t, 8.0, Cost("anthropic/claude-opus-5-5", u), 1e-9)
	// 8 + 4 + 0.2*16 + 2*0.2
	require.InDelta(t, 15.6, Cost("claude-fable-5-2", u), 1e-9)
	// 10 + 5 + 0.2*20 + 2*1
	require.InDelta(t, 21.0, Cost("some/unknown-model", u), 1e-9)
}

// The book keeps what was spent by day, the run log keeps the last runs,
// one run holds the lock at a time, and a run is due every so often.
func TestStore(t *testing.T) {
	store := Open(t.TempDir())
	day1 := time.Date(2026, 12, 13, 23, 0, 0, 0, time.UTC)
	require.NoError(t, store.Spend(day1, "propose", "claude-opus-5-5", 3.5))
	require.NoError(t, store.Spend(day1.Add(30*time.Minute), "review", "claude-fable-5-2", 1.25))
	require.NoError(t, store.Spend(day1.Add(2*time.Hour), "propose", "claude-opus-5-5", 10))
	spent, err := store.SpentOn(day1)
	require.NoError(t, err)
	require.InDelta(t, 4.75, spent, 1e-9, "23:00 and 23:30 UTC are one day")
	spent, err = store.SpentOn(day1.Add(2 * time.Hour))
	require.NoError(t, err)
	require.InDelta(t, 10.0, spent, 1e-9, "01:00 UTC is the next")

	for i := range 25 {
		require.NoError(t, store.Record(Run{At: day1, Kind: "skip", Outcome: strings.Repeat("x", i)}))
	}
	runs, err := store.Runs(20)
	require.NoError(t, err)
	require.Len(t, runs, 20)
	require.Len(t, runs[19].Outcome, 24, "the last runs, oldest first")

	release, ok, err := store.Lock()
	require.NoError(t, err)
	require.True(t, ok)
	require.True(t, store.Running())
	_, again, err := store.Lock()
	require.NoError(t, err)
	require.False(t, again)
	release()
	require.False(t, store.Running())

	st := State{LastRun: day1}
	require.NoError(t, store.SaveState(st))
	back, err := store.State()
	require.NoError(t, err)
	require.True(t, back.LastRun.Equal(day1))
	require.False(t, Due(back, 4*time.Hour, day1.Add(3*time.Hour)))
	require.True(t, Due(back, 4*time.Hour, day1.Add(4*time.Hour)))
	require.True(t, Due(State{}, 4*time.Hour, day1))
}

// writeSession writes a session file of entries under the state directory
// state, in project, as gnosh writes them.
func writeSession(t *testing.T, state, project, id string, entries ...transcript.Entry) string {
	t.Helper()
	dir := filepath.Join(state, "projects", project)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	var b strings.Builder
	for _, e := range entries {
		raw, err := json.Marshal(e)
		require.NoError(t, err)
		b.Write(raw)
		b.WriteByte('\n')
	}
	path := filepath.Join(dir, id+".jsonl")
	require.NoError(t, os.WriteFile(path, []byte(b.String()), 0o600))
	return path
}

// at is e at the time at, with gnosh's own fields loop.
func at(e transcript.Entry, t time.Time, loop map[string]any) transcript.Entry {
	e.Timestamp = t
	if loop != nil {
		raw, _ := json.Marshal(loop)
		e.Extra = map[string]json.RawMessage{"loop": raw}
	}
	return e
}

// The digest takes, from the sessions written to since a time, what the
// person typed, what gnosh told them and the model, how turns ended, the
// model's replies and calls, failed tool calls and moves in mem; and leaves
// out what came before the time and the output of tools that did not fail.
func TestReadSessions(t *testing.T) {
	state := t.TempDir()
	since := time.Date(2026, 12, 12, 5, 0, 0, 0, time.UTC)
	before, after := since.Add(-time.Hour), since.Add(15*time.Minute)
	writeSession(t, state, "-home-crush", "s1",
		at(transcript.PromptEntry("an old message from before"), before, map[string]any{"kind": "prompt"}),
		at(transcript.PromptEntry("fix the catalog page"), after, map[string]any{"kind": "prompt"}),
		at(transcript.UserEntry(core.Message{Blocks: []core.Block{core.Text("Monitor bg37 passed on 1 line")}}, transcript.SourceNotice), after.Add(time.Minute), map[string]any{"kind": "prompt", "hidden": true, "src": "monitor"}),
		at(transcript.AssistantEntry(core.Message{Role: core.RoleAssistant, Blocks: []core.Block{core.Text("Back to the video work."), {Type: core.BlockToolUse, ID: "c1", Name: "Bash"}}}, ""), after.Add(2*time.Minute), nil),
		at(transcript.UserEntry(core.Message{Blocks: []core.Block{{Type: core.BlockToolResult, ToolUseID: "c1", IsError: true, Content: []core.Block{core.Text("exit 1: permission denied")}}}}, transcript.SourceToolResults), after.Add(3*time.Minute), nil),
		at(transcript.UserEntry(core.Message{Blocks: []core.Block{{Type: core.BlockToolResult, ToolUseID: "c2", Content: []core.Block{core.Text("the contents of a private file")}}}}, transcript.SourceToolResults), after.Add(3*time.Minute), nil),
		at(transcript.Entry{Type: "notice"}, after.Add(4*time.Minute), map[string]any{"kind": "notice", "level": "warning", "text": "Still not done after three tries"}),
		at(transcript.Entry{Type: "turn"}, after.Add(5*time.Minute), map[string]any{"kind": "turn", "reason": "halted", "text": "reached for other work"}),
		at(transcript.PopEntry("fix-video/faces", "faces", "done", "c3"), after.Add(6*time.Minute), nil),
	)
	old := writeSession(t, state, "-home-crush", "s0", at(transcript.PromptEntry("nothing new here"), before, nil))
	require.NoError(t, os.Chtimes(old, before, before))

	d, err := ReadSessions(context.Background(), state, since)
	require.NoError(t, err)
	require.Equal(t, 1, d.Sessions)
	for _, want := range []string{
		"=== session s1 (project -home-crush)",
		"05:15:00 PERSON: fix the catalog page",
		"GNOSH TO THE MODEL (monitor): Monitor bg37 passed on 1 line",
		"MODEL: Back to the video work. [calls Bash]",
		"TOOL FAILED (Bash): exit 1: permission denied",
		"GNOSH TOLD THE PERSON (warning): Still not done after three tries",
		"TURN ENDED: halted reached for other work",
		"MEM pop: fix-video/faces faces",
	} {
		require.Contains(t, d.Text, want)
	}
	require.NotContains(t, d.Text, "an old message from before")
	require.NotContains(t, d.Text, "the contents of a private file", "a tool's output that did not fail stays out")
	require.NotContains(t, d.Text, "nothing new here")
	require.Contains(t, d.Private, "fix the catalog page")
}
