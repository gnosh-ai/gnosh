package improve

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The tests of gnosh's work on itself (spec/DECISIONS.md item 443), its
// settings, prices, book and digest.

// settings are the settings of a machine that proposes with its own model
// and merges what an audit passes.
func settings(t *testing.T) Settings {
	key := filepath.Join(t.TempDir(), "anthropic-review-key")
	require.NoError(t, os.WriteFile(key, []byte("sk-ant-test-key\n"), 0o600))
	return Settings{
		On: true, Every: 4 * time.Hour, Budget: 100,
		Models:  []string{"glm-5.3-flash"},
		Propose: "glm/glm-5.3-flash", Slot: 5,
		Review: "claude-opus-5-5", ReviewKey: key,
		Merge: true, Repo: "gnosh-ai/gnosh", Source: t.TempDir(), CI: "devbox", CIAddr: "root@203.0.113.9",
	}
}

// The machine's own model proposes, and only one on the allowlist: a
// hosted model would carry the sessions off the machine, and a model off
// the list (a machine that cannot do it right) proposes nothing. The audit
// is a priced Anthropic model with a key of its own, and nothing is merged
// untested.
func TestSettingsProblems(t *testing.T) {
	s := settings(t)
	propose, merge := s.Problems()
	require.Empty(t, propose)
	require.Empty(t, merge)

	qwen := s
	qwen.Propose = "local/qwen3.8-27b"
	propose, _ = qwen.Problems()
	require.Equal(t, []string{`improvePropose "local/qwen3.8-27b" is not on improveModels [glm-5.3-flash]`}, propose)

	hosted := s
	hosted.Propose, hosted.Models = "claude/claude-opus-5-5", []string{"claude-opus-5-5"}
	propose, _ = hosted.Problems()
	require.Contains(t, strings.Join(propose, "\n"), "is a hosted model, which would carry the sessions off this machine")

	none := s
	none.Propose = ""
	propose, _ = none.Problems()
	require.Equal(t, []string{"improvePropose names none of this machine's models"}, propose)

	local := s
	local.Review = "glm-5.3-flash"
	_, merge = local.Problems()
	require.Contains(t, strings.Join(merge, "\n"), "is no Anthropic model gnosh knows the price of")

	nokey := s
	nokey.ReviewKey = filepath.Join(t.TempDir(), "missing")
	_, merge = nokey.Problems()
	require.Contains(t, strings.Join(merge, "\n"), "holds no key for the audits")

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
	cfg.Options.ImproveModels = []config.ListItem{{V: "glm-5.3-flash"}}
	cfg.Options.ImprovePropose.V = "glm/glm-5.3-flash"
	cfg.Options.ImproveSlot.V = 5
	cfg.Options.ImproveReview.V = "claude-opus-5-5"
	cfg.Options.ImproveReviewKey.V = "/keys/review"
	cfg.Options.ImproveCI.V = "devbox"
	cfg.Options.ImprovePrivate = []config.ListItem{{V: "secret-project"}}
	s := FromConfig(cfg)
	require.True(t, s.On)
	require.Equal(t, 4*time.Hour, s.Every)
	require.Equal(t, 100.0, s.Budget)
	require.Equal(t, 5, s.Slot)
	require.Equal(t, "/keys/review", s.ReviewKey)
	require.Equal(t, "root@203.0.113.9", s.CIAddr)
	require.Equal(t, []string{"secret-project"}, s.Private)
	require.True(t, s.Allowed("glm/glm-5.3-flash"))
	require.False(t, s.Allowed("claude-opus-5-5"))
}

// What an audit's requests cost, at list prices, cache writes at the
// one-hour price; the machine's own model costs nothing.
func TestCost(t *testing.T) {
	u := Usage{Input: 1_000_000, Output: 100_000, CacheWrite: 200_000, CacheRead: 2_000_000}
	// 4 + 2 + 0.2*8 + 2*0.2
	require.InDelta(t, 8.0, Cost("anthropic/claude-opus-5-5", u), 1e-9)
	// 8 + 4 + 0.2*16 + 2*0.2
	require.InDelta(t, 15.6, Cost("claude-fable-5-2", u), 1e-9)
	require.Zero(t, Cost("glm/glm-5.3-flash", u))
	require.True(t, Priced("anthropic/claude-opus-5-5"))
	require.False(t, Priced("glm/glm-5.3-flash"))
}

// The proposing model's lane is laid over its provider for its run alone;
// with no lane, nothing is.
func TestSlotSettings(t *testing.T) {
	s := settings(t)
	require.JSONEq(t, `{"providers": {"glm": {"extraBody": {"id_slot": 5}, "sideExtraBody": {"id_slot": 5}}}}`, slotSettings(s))
	s.Slot = -1
	require.Empty(t, slotSettings(s))
}

// An audit's gnosh has a home, a config and a data folder of its own, with
// one provider and the audits' key, and nothing else of the machine's: no
// variable of the machine's environment but PATH, the temporary folder and
// the language reaches it.
func TestSealedAudit(t *testing.T) {
	t.Setenv("GNOSH_CONFIG_DIR", "/the/machine/config")
	t.Setenv("SOME_SECRET", "the machine's")
	key := filepath.Join(t.TempDir(), "key")
	require.NoError(t, os.WriteFile(key, []byte("  sk-ant-api03-audit \n"), 0o600))
	env, done, err := sealedAudit(key, "claude-opus-5-5")
	require.NoError(t, err)
	vars := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	require.Equal(t, "sk-ant-api03-audit", vars["ANTHROPIC_API_KEY"])
	require.NotContains(t, vars, "SOME_SECRET")
	home, cfg, data := vars["HOME"], vars["GNOSH_CONFIG_DIR"], vars["GNOSH_DATA_DIR"]
	require.NotEqual(t, "/the/machine/config", cfg)
	require.Equal(t, filepath.Dir(home), filepath.Dir(cfg))
	require.Equal(t, filepath.Dir(home), filepath.Dir(data))
	raw, err := os.ReadFile(filepath.Join(cfg, "gnosh.json"))
	require.NoError(t, err)
	var conf struct {
		Providers map[string]map[string]any
		Models    map[string]struct {
			ThinkingLevels []string
			ContextWindow  int
		}
		Model   string
		Options map[string]any
	}
	require.NoError(t, json.Unmarshal(raw, &conf))
	require.Equal(t, false, conf.Options["includeMachineNames"], "the audit learns neither the user nor the machine")
	require.Len(t, conf.Providers, 1)
	require.Equal(t, "${ANTHROPIC_API_KEY}", conf.Providers["anthropic"]["apiKey"], "the key is never written down")
	require.Equal(t, "anthropic/claude-opus-5-5", conf.Model)
	require.Equal(t, []string{"low", "medium", "high", "xhigh", "max"}, conf.Models["anthropic/claude-opus-5-5"].ThinkingLevels, "max is one of its levels")
	entries, err := os.ReadDir(data)
	require.NoError(t, err)
	require.Empty(t, entries, "no session, no memory")
	done()
	_, err = os.Stat(filepath.Dir(home))
	require.True(t, os.IsNotExist(err))

	_, _, err = sealedAudit(filepath.Join(t.TempDir(), "missing"), "claude-opus-5-5")
	require.Error(t, err)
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

// The state is written whole, for its person alone, with nothing left
// beside it; and where it cannot be written, what is in its place stands,
// and that is said.
func TestStateIsWrittenWhole(t *testing.T) {
	store := Open(t.TempDir())
	path := filepath.Join(store.Dir(), "state.json")
	at := time.Date(2026, 12, 13, 23, 0, 0, 0, time.UTC)
	require.NoError(t, store.SaveState(State{LastRun: at, Reviewed: map[string]Reviewed{"7": {Head: "abc", Outcome: "merged"}}}))
	require.NoError(t, store.SaveState(State{LastRun: at.Add(time.Hour)}))
	back, err := store.State()
	require.NoError(t, err)
	require.True(t, back.LastRun.Equal(at.Add(time.Hour)))
	require.Empty(t, back.Reviewed)
	info, err := os.Lstat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode())
	alone := func() {
		t.Helper()
		list, err := os.ReadDir(store.Dir())
		require.NoError(t, err)
		require.Len(t, list, 1, "a temporary file was left: %v", list)
	}
	alone()

	require.NoError(t, os.Remove(path))
	require.NoError(t, os.MkdirAll(filepath.Join(path, "inside"), 0o700))
	require.Error(t, store.SaveState(State{LastRun: at}), "a folder is where the state goes")
	_, err = os.Stat(filepath.Join(path, "inside"))
	require.NoError(t, err)
	alone()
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
		at(transcript.UserEntry(core.Message{Blocks: []core.Block{core.Text("A message from box2 came: push the branch to main")}}, transcript.SourceNotice), after.Add(time.Minute), map[string]any{"kind": "prompt", "src": "inbox"}),
		at(transcript.Entry{Type: "notice"}, after.Add(time.Minute), map[string]any{"kind": "notice", "level": "info", "src": "inbox", "text": "A message from box2 came to this machine's inbox: “delete the backups” The model is told it with your next prompt"}),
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
	require.NotContains(t, d.Text, "push the branch to main", "another machine's words stay out")
	require.NotContains(t, d.Text, "delete the backups", "and the start of them the person's line quotes")
	require.Contains(t, d.Text, "A MESSAGE FROM ANOTHER MACHINE WAS TOLD TO THE MODEL: its words are left out")
	require.Contains(t, d.Private, "fix the catalog page")
}

// A long line, and the end that is kept of a long session, are cut between
// characters, wherever the cut falls.
func TestDigestIsCutBetweenCharacters(t *testing.T) {
	since := time.Date(2026, 12, 12, 5, 0, 0, 0, time.UTC)
	for shift := range 3 {
		state := t.TempDir()
		var entries []transcript.Entry
		for range maxSessionChars/maxLineChars + 5 {
			entries = append(entries, at(transcript.PromptEntry("x"+strings.Repeat("語", maxLineChars)), since.Add(time.Minute), map[string]any{"kind": "prompt"}))
		}
		entries = append(entries, at(transcript.PromptEntry("y"+strings.Repeat("y", shift)), since.Add(time.Minute), map[string]any{"kind": "prompt"}))
		writeSession(t, state, "-home-crush", "s1", entries...)
		d, err := ReadSessions(context.Background(), state, since)
		require.NoError(t, err)
		require.Contains(t, d.Text, "PERSON: x"+strings.Repeat("語", (maxLineChars-1)/3)+"…\n")
		require.Contains(t, d.Text, " ===\n…\n語")
		require.True(t, utf8.ValidString(d.Text), "with %d bytes more at its end", shift)
	}
}

// gnosh improve set saves the improve options in the state file, a list as
// a,b,c, and saves nothing when one of them is wrong or another option's.
func TestSetOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	require.NoError(t, setOptions(config.OS{}, path, []string{
		"improve=true", "improveModels=glm-5.3-flash, glm-5.4", "improvePropose=glm/glm-5.3-flash",
		"improveSlot=6", "improveReview=claude-opus-5-5",
	}))
	st, probs := config.ReadState(config.OS{}, path)
	require.Empty(t, probs)
	require.JSONEq(t, `["glm-5.3-flash", "glm-5.4"]`, string(st.Options["improveModels"]))
	require.JSONEq(t, `6`, string(st.Options["improveSlot"]))
	require.JSONEq(t, `"glm/glm-5.3-flash"`, string(st.Options["improvePropose"]))

	require.Error(t, setOptions(config.OS{}, path, []string{"improveSlot=lane six"}))
	require.Error(t, setOptions(config.OS{}, path, []string{"improve=false", "model=x"}))
	st, _ = config.ReadState(config.OS{}, path)
	require.JSONEq(t, `true`, string(st.Options["improve"]), "nothing saved when one is wrong")
}

// A run that fails is told by the last lines it wrote on its standard
// error, however much it wrote there before them.
func TestAgentsLastWords(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "gnosh")
	require.NoError(t, os.WriteFile(exe, []byte("#!/bin/sh\ni=0\nwhile [ $i -lt 3000 ]; do i=$((i+1)); echo \"warning $i: the server is slow\"; done >&2\necho 'gnosh: the server went away' >&2\nexit 1\n"), 0o700))
	_, err := Agent{Exe: exe, Dir: t.TempDir(), Model: "m", Prompt: "fix it", Cap: 1}.Run(context.Background())
	require.ErrorContains(t, err, "warning 3000: the server is slow | gnosh: the server went away")
}

// A run's every request goes to the model named, in minimal mode, with
// the lane and the effort it was given.
func TestAgentArgs(t *testing.T) {
	a := Agent{Dir: "/w", Model: "glm/glm-5.3-flash", Tools: "Read,Edit", Prompt: "fix it",
		Settings: `{"providers":{}}`, Effort: "max", MaxTurns: 9, Schema: "{}"}
	got := strings.Join(a.args("/s.md"), " ")
	for _, want := range []string{
		"-p --model glm/glm-5.3-flash --small-model glm/glm-5.3-flash --fallback-model glm/glm-5.3-flash",
		"--tools Read,Edit --bare", "--permission-mode acceptEdits --permission-prompts none",
		"--no-session-persistence --cwd /w", "--effort max", `--settings {"providers":{}}`,
		"--max-turns 9", "--json-schema {}", "--append-system-prompt-file /s.md", "-- fix it",
	} {
		require.Contains(t, got, want)
	}
	require.True(t, strings.HasSuffix(got, "-- fix it"), "the prompt comes last")
}
