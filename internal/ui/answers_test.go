package ui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// answerReply is a reply of the model's, as the session file holds it.
func answerReply(at time.Time, turn string, blocks ...core.Block) app.TranscriptEntry {
	return app.TranscriptEntry{Kind: "reply", Time: at, Turn: turn, Message: core.Message{Role: core.RoleAssistant, Blocks: blocks}}
}

// answerResult is the result of the call id.
func answerResult(at time.Time, turn, id, out string, failed bool) app.TranscriptEntry {
	return app.TranscriptEntry{Kind: "results", Time: at, Turn: turn, Message: core.Message{Role: core.RoleUser, Blocks: []core.Block{
		core.ToolResultBlock(id, core.ToolResult{Content: []core.Block{core.Text(out)}, IsError: failed}),
	}}}
}

// viewLacks fails the test if the screen shows any of the pieces.
func (g *rig) viewLacks(pieces ...string) {
	g.t.Helper()
	screen := g.screenText()
	for _, p := range pieces {
		if strings.Contains(screen, p) {
			g.t.Fatalf("the screen shows %q:\n%s", p, screen)
		}
	}
}

// Ctrl+Q, the answers view (Jae, 13 December 2026: "there's no way for me
// to figure out what the answer was for my last prompt when there's a
// lot of noise"): it opens at the last prompt the person typed, and
// under each of their prompts shows the model's last words of every turn
// until their next prompt, each turn's calls summed up in one line. What
// the model wrote between calls, the calls, their output and what gnosh
// sent with a prompt stay out. { goes to their earlier prompt, Ctrl+E
// shows every word the model wrote, Ctrl+O the whole transcript at the
// same prompt, Ctrl+Q there comes back, and Ctrl+Q again closes it.
func TestAnswersView(t *testing.T) {
	g := newRig(t, 100, 12, text.NoColor)
	g.free = true
	at := time.Date(2026, 12, 13, 14, 2, 0, 0, time.Local)
	g.c.mu.Lock()
	g.c.trans = []app.TranscriptEntry{
		{Kind: "notice", Time: at, Message: core.UserText("<gnosh>Where this session runs: here.</gnosh>")},
		{Kind: "prompt", Time: at, Turn: "t1", Message: core.UserText("fix the test")},
		{Kind: "notice", Time: at, Turn: "t1", Message: core.UserText("<gnosh>The frame line that rides the prompt.</gnosh>")},
		answerReply(at.Add(time.Second), "t1", core.Text("Running the tests."), core.ToolUse("c1", "Bash", json.RawMessage(`{"command":"go test ./..."}`))),
		answerResult(at.Add(2*time.Second), "t1", "c1", "FAIL: TestFixture", false),
		answerReply(at.Add(3*time.Second), "t1", core.ToolUse("c2", "Edit", json.RawMessage(`{"file_path":"/p/fixture_test.go","old_string":"a","new_string":"b"}`))),
		answerResult(at.Add(4*time.Second), "t1", "c2", "edited", false),
		answerReply(at.Add(3*time.Minute), "t1", core.Text("The test passes now: the fixture was stale.")),
		{Kind: "notice", Time: at.Add(4 * time.Minute), Message: core.UserText("<gnosh>A background command ended: make build\nexit status 0</gnosh>")},
		answerReply(at.Add(5*time.Minute), "t2", core.Text("The build is green too.")),
		{Kind: "prompt", Time: at.Add(10 * time.Minute), Turn: "t3", Message: core.UserText("and the docs?")},
		answerReply(at.Add(11*time.Minute), "t3", core.Text("Reading the docs."), core.ToolUse("c3", "Read", json.RawMessage(`{"file_path":"/p/README.md"}`))),
		answerResult(at.Add(11*time.Minute), "t3", "c3", "# The project", false),
		answerReply(at.Add(12*time.Minute), "t3", core.Text("The docs said nothing of it, so I added a line.")),
		{Kind: "notice", Time: at.Add(30 * time.Minute), Turn: "t4", Source: "away", Message: core.UserText("<gnosh>You are on your own for a while.</gnosh>")},
		answerReply(at.Add(31*time.Minute), "t4", core.Text("Kept at it: nothing more to do.")),
	}
	g.c.mu.Unlock()

	g.keys(`<Ctrl+Q>`)
	v := g.s.view
	if v == nil || !v.answers || !g.scr.AltScreenEver() {
		t.Fatal("Ctrl+Q did not open the answers view")
	}
	// The last prompt is at the top, its answer under it: as near the top
	// as the end lets it be.
	if top := v.p.Top(); len(v.prompts) != 2 || top > v.prompts[1] || v.prompts[1]-top > 1 {
		t.Fatalf("the view's top is row %d, want the last prompt's (%v)", top, v.prompts)
	}
	g.viewLacks("> fix the test")
	g.viewHas("your prompt 2 of 2", "> and the docs?", "▸ Read 1 file · 2m 00s", "The docs said nothing of it, so I added a line.",
		"on its own, while you were away", "Kept at it: nothing more to do.", "answers · q goes back")
	g.viewLacks("Reading the docs.", "README.md", "# The project")

	// { goes to the prompt before.
	g.keys(`"{"`)
	g.viewHas("your prompt 1 of 2", "> fix the test", "▸ Ran 1 command, edited 1 file · 3m 00s", "The test passes now: the fixture was stale.",
		"A background command ended: make build", "The build is green too.")
	g.viewLacks("Running the tests.", "go test", "FAIL: TestFixture", "The frame line", "Where this session runs", "exit status 0")

	// Ctrl+E: every word the model wrote; again, its last words only.
	g.keys(`<Ctrl+E>`)
	g.viewHas("Running the tests.", "Ctrl+E last words")
	g.keys(`<Ctrl+E>`)
	g.viewLacks("Running the tests.")

	// Ctrl+O: the whole transcript, at the same prompt.
	g.keys(`<Ctrl+O>`)
	if v := g.s.view; v == nil || v.answers {
		t.Fatal("Ctrl+O in the answers view did not go over to the transcript")
	}
	g.viewHas("> fix the test", "▸ Bash", `"command": "go test ./..."`, "Ctrl+Q answers only")
	// Ctrl+Q there: the answers, at the same prompt.
	g.keys(`<Ctrl+Q>`)
	if v := g.s.view; v == nil || !v.answers {
		t.Fatal("Ctrl+Q in the transcript did not go over to the answers")
	}
	g.viewHas("your prompt 1 of 2", "> fix the test")
	// Ctrl+Q again gives the screen back.
	g.keys(`<Ctrl+Q>`)
	if g.s.view != nil || g.scr.Mode(1000) {
		t.Fatal("Ctrl+Q did not close the answers view")
	}

	// [ writes the answers into the scrollback, where the terminal can
	// search them, and leaves the calls out there too.
	g.keys(`<Ctrl+Q> "["`)
	if g.s.view != nil {
		t.Fatal("[ did not close the answers view")
	}
	all := strings.Join(g.all(), "\n")
	if !strings.Contains(all, "The test passes now: the fixture was stale.") || !strings.Contains(all, "Kept at it: nothing more to do.") ||
		strings.Contains(all, "FAIL: TestFixture") {
		t.Errorf("after [ the scrollback holds:\n%s", all)
	}
}

// With no prompt the person typed there is no answer to show: Ctrl+Q says
// so and leaves the screen as it is. A prompt a schedule sent is not one
// of theirs.
func TestAnswersViewWithNothingAsked(t *testing.T) {
	g := newRig(t, 80, 20, text.NoColor)
	g.c.mu.Lock()
	g.c.trans = []app.TranscriptEntry{
		{Kind: "notice", Message: core.UserText("<gnosh>Where this session runs: here.</gnosh>")},
		{Kind: "prompt", Source: "cron", Message: core.UserText("check the deploy")},
		answerReply(time.Time{}, "", core.Text("The deploy is fine.")),
	}
	g.c.mu.Unlock()
	g.keys(`<Ctrl+Q>`)
	if g.s.view != nil {
		t.Fatal("Ctrl+Q opened a view with nothing of the person's in it")
	}
	if !strings.Contains(g.s.hint, "Nothing you typed has an answer yet") {
		t.Errorf("Ctrl+Q said %q", g.s.hint)
	}
}

// Once a turn the person did not start runs after the answer to their
// prompt, the empty prompt box names Ctrl+Q, while that turn runs and
// after; their next prompt takes the words away.
func TestAnswersKeyInTheEmptyBox(t *testing.T) {
	g := newRig(t, 120, 20, text.NoColor)
	const words = "Ctrl+Q shows the answer to your last prompt"
	g.keys(`"go" <Enter>`).start()
	g.ev(said("Done.\n"), replyEnd(core.StopEndTurn), turnEnd(agent.EndCompleted), idle())
	g.viewLacks(words)

	// A background command ended, and woke the model.
	g.ev(busy(), turnStart(), request(1))
	g.viewHas("Type to queue a prompt; " + words + "; Esc stops the turn")
	g.ev(said("The build is green.\n"), replyEnd(core.StopEndTurn), turnEnd(agent.EndCompleted), idle())
	g.viewHas("Ask for something; " + words)

	// A prompt of theirs: the answer under it is the one at the bottom.
	g.keys(`"next" <Enter>`).start()
	g.viewLacks(words)
	g.viewHas("Esc stops the turn")
}

// A session file written before turns had ids is read by what woke the
// model: a note, or a prompt the person did not type, after a reply that
// made no call begins a turn; one before the model has answered rides
// the prompt.
func TestAnswerAsksWithoutTurnIDs(t *testing.T) {
	var zero time.Time
	entries := []app.TranscriptEntry{
		{Kind: "notice", Message: core.UserText("<gnosh>Before anything was asked.</gnosh>")},
		{Kind: "prompt", Message: core.UserText("build it")},
		{Kind: "notice", Message: core.UserText("<gnosh>the environment</gnosh>")},
		answerReply(zero, "", core.Text("On it."), core.ToolUse("c1", "Bash", json.RawMessage(`{"command":"make"}`))),
		answerResult(zero, "", "c1", "missing header", true),
		answerReply(zero, "", core.Text("It failed: a header is missing.")),
		{Kind: "notice", Level: agent.LevelWarning, Text: "a check could not run"},
		{Kind: "notice", Message: core.UserText("<gnosh>A background command ended: make test</gnosh>")},
		answerReply(zero, "", core.Text("The tests ran.")),
		{Kind: "prompt", Source: "cron", Message: core.UserText("check the deploy")},
		answerReply(zero, "", core.Text("The deploy is fine.")),
	}
	asks := answerAsks(entries)
	if len(asks) != 1 || asks[0].at != 1 {
		t.Fatalf("asks: %+v", asks)
	}
	turns := asks[0].turns
	if len(turns) != 3 {
		t.Fatalf("%d turns, want 3: %+v", len(turns), turns)
	}
	if t0 := turns[0]; t0.why != "" || strings.Join(t0.words, "|") != "On it.|It failed: a header is missing." ||
		t0.calls.calls != 1 || t0.calls.failed != 1 || len(t0.warnings) != 1 {
		t.Errorf("the prompt's own turn: %+v", t0)
	}
	if t1 := turns[1]; t1.why != "A background command ended: make test" || strings.Join(t1.words, "|") != "The tests ran." {
		t.Errorf("the turn the note woke: %+v", t1)
	}
	if t2 := turns[2]; t2.why != "cron: check the deploy" || strings.Join(t2.words, "|") != "The deploy is fine." {
		t.Errorf("the turn the schedule began: %+v", t2)
	}
}

// A prompt the person typed while a turn ran, and that the turn read, is
// a prompt of its own: what the turn wrote after it is its answer. A turn
// that has not answered yet says the session is at work on it.
func TestAnswerAsksPromptReadMidTurn(t *testing.T) {
	var zero time.Time
	entries := []app.TranscriptEntry{
		{Kind: "prompt", Turn: "t1", Message: core.UserText("run the suite")},
		answerReply(zero, "t1", core.ToolUse("c1", "Bash", json.RawMessage(`{"command":"go test ./..."}`))),
		answerResult(zero, "t1", "c1", "ok", false),
		{Kind: "prompt", Turn: "t1", Message: core.UserText("and lint it too")},
		answerReply(zero, "t1", core.Text("Linting."), core.ToolUse("c2", "Bash", json.RawMessage(`{"command":"go vet ./..."}`))),
	}
	asks := answerAsks(entries)
	if len(asks) != 2 || len(asks[1].turns) != 1 || strings.Join(asks[1].turns[0].words, "|") != "Linting." {
		t.Fatalf("asks: %+v", asks)
	}
	th := DefaultTheme(text.NoColor)
	lines, prompts, at := layAnswers(&th, text.Metrics{}, entries, 80, false, true, time.Time{}, "Ctrl+E")
	if len(prompts) != 2 || at[0] != 0 || at[1] != 3 {
		t.Fatalf("prompts %v at %v", prompts, at)
	}
	got := text.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(got, "… the session is still at work on it") || !strings.Contains(got, "(no words from the model)") {
		t.Errorf("the view:\n%s", got)
	}
}

// What rides in front of a prompt of the person's (the instruction files a
// first prompt in a new folder takes) is that prompt's, and begins no turn
// under the prompt before. A turn something else woke, which failed before
// the model wrote, is kept for its warning.
func TestAnswerAsksNotesBeforeAPrompt(t *testing.T) {
	var zero time.Time
	entries := []app.TranscriptEntry{
		{Kind: "prompt", Turn: "t1", Message: core.UserText("first")},
		answerReply(zero, "t1", core.Text("One.")),
		{Kind: "notice", Turn: "t2", Source: "instructions", Message: core.UserText("<gnosh>The instruction files of the new folder.</gnosh>")},
		{Kind: "prompt", Turn: "t2", Message: core.UserText("second")},
		answerReply(zero, "t2", core.Text("Two.")),
		{Kind: "notice", Source: "background", Message: core.UserText("<gnosh>A background command ended: make</gnosh>")},
		{Kind: "notice", Turn: "t3", Level: agent.LevelError, Text: "the model's server failed"},
	}
	asks := answerAsks(entries)
	if len(asks) != 2 || len(asks[0].turns) != 1 || len(asks[1].turns) != 2 {
		t.Fatalf("asks: %+v", asks)
	}
	if w := asks[1].turns[1]; w.why != "background: A background command ended: make" || len(w.warnings) != 1 || len(w.words) != 0 {
		t.Errorf("the turn that failed: %+v", w)
	}
}

// The line over a turn something else began says what began it in its
// first sentence, and names who sent it where that sentence does not.
func TestWokeBy(t *testing.T) {
	for _, c := range []struct{ source, words, want string }{
		{app.SourceTaskNotification, "<gnosh>A background command has ended: make build (job b1). It finished with exit code 0. This is news from gnosh.</gnosh>",
			"A background command has ended: make build (job b1)."},
		{"pace", "A pace check, 4m into this work, finds it stuck: the build waits on a lock. Weigh it.", "A pace check, 4m into this work, finds it stuck: the build waits on a lock."},
		{app.SourceAway, "The user is away, and the time is theirs: use it in long stretches.", "on its own, while you were away"},
		{"cron", "check the deploy\nand say how it went", "cron: check the deploy"},
		{"loop", "", ""},
	} {
		if got := wokeBy(c.source, c.words); got != c.want {
			t.Errorf("wokeBy(%q, %q) = %q, want %q", c.source, c.words, got, c.want)
		}
	}
}
