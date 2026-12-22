package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/term"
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
	g := newRig(t, 130, 12, text.NoColor)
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
		"on its own, while you were away", "Kept at it: nothing more to do.", "Enter goes to it in the thread · q goes back · c copies the answer")
	g.viewLacks("Reading the docs.", "README.md", "# The project")
	// It leaves the mouse to the terminal, so that its own selection (and
	// tmux's) works there (Jae, 13 December 2026: "i can't select..").
	if g.scr.Mode(1000) {
		t.Error("the answers view has the terminal report the mouse")
	}

	// { goes to the prompt before.
	g.keys(`"{"`)
	g.viewHas("your prompt 1 of 2", "> fix the test", "▸ Ran 1 command, edited 1 file · 3m 00s", "The test passes now: the fixture was stale.",
		"A background command ended: make build", "The build is green too.")
	g.viewLacks("Running the tests.", "go test", "FAIL: TestFixture", "The frame line", "Where this session runs", "exit status 0")

	// c copies the answer to that prompt whole, as the model wrote it: the
	// last words of each of its turns.
	g.keys(`"c"`)
	if n := len(g.copied); n == 0 || g.copied[n-1] != "The test passes now: the fixture was stale.\n\nThe build is green too." {
		t.Errorf("c copied %q", g.copied)
	}
	g.viewHas("Copied the answer: 68 characters.")
	// (The row names the keys again once the word has been read.)
	g.wait(5 * time.Second)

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
	if !g.scr.Mode(1000) {
		t.Error("the transcript view no longer reports the mouse")
	}
	// Ctrl+Q there: the answers, at the same prompt.
	g.keys(`<Ctrl+Q>`)
	if v := g.s.view; v == nil || !v.answers {
		t.Fatal("Ctrl+Q in the transcript did not go over to the answers")
	}
	g.viewHas("your prompt 1 of 2", "> fix the test")
	if g.scr.Mode(1000) {
		t.Error("going back to the answers view left the mouse reported")
	}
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

// The turns gnosh began on its own between two prompts of the person's are
// one line on the page (Jae, 19 December 2026: "ctrl-q shows spam"): a
// session that watches an inbox starts a turn at every message, and the
// answer to the prompt was lost among them. The page shows the turn the
// prompt began and the newest turn after it; Ctrl+E shows them all, and c
// copies what is shown.
func TestAnswersViewFoldsTheTurnsGnoshBegan(t *testing.T) {
	g := newRig(t, 130, 40, text.NoColor)
	g.free = true
	at := time.Date(2026, 12, 19, 9, 0, 0, 0, time.Local)
	trans := []app.TranscriptEntry{
		{Kind: "prompt", Time: at, Turn: "t0", Message: core.UserText("render the demo video")},
		answerReply(at.Add(time.Minute), "t0", core.Text("Rendered: the demo video is delivered.")),
	}
	for i := 1; i <= 25; i++ {
		when := at.Add(time.Duration(i) * 5 * time.Minute)
		turn := fmt.Sprintf("m%d", i)
		trans = append(trans,
			app.TranscriptEntry{Kind: "notice", Time: when, Turn: turn, Source: "monitor",
				Message: core.UserText(fmt.Sprintf("<gnosh>Monitor bg42 passed on 1 line: inbox message %d.</gnosh>", i))},
			answerReply(when.Add(time.Second), turn, core.Text(fmt.Sprintf("Noted inbox message %d.", i))))
	}
	trans = append(trans,
		app.TranscriptEntry{Kind: "prompt", Time: at.Add(3 * time.Hour), Turn: "t1", Message: core.UserText("is it on the site?")},
		answerReply(at.Add(3*time.Hour+time.Minute), "t1", core.Text("Yes, it is on the site now.")),
		app.TranscriptEntry{Kind: "notice", Time: at.Add(4 * time.Hour), Turn: "a1", Source: "away", Message: core.UserText("<gnosh>You are on your own for a while.</gnosh>")},
		answerReply(at.Add(4*time.Hour+time.Minute), "a1", core.Text("Nothing more to do.")))
	g.c.mu.Lock()
	g.c.trans = trans
	g.c.mu.Unlock()

	g.keys(`<Ctrl+Q> "{"`)
	g.viewHas("your prompt 1 of 2", "> render the demo video", "Rendered: the demo video is delivered.",
		"─ Dec 19 09:05 to 11:00 · 24 turns gnosh began on its own · Ctrl+E shows them ─",
		"inbox message 25. ─", "Noted inbox message 25.")
	g.viewLacks("inbox message 1.", "Noted inbox message 24.")
	// One woken turn after a prompt is its newest, and nothing is folded.
	page := strings.Join(g.s.view.base, "\n")
	second := page[strings.Index(page, "your prompt 2 of 2"):]
	if strings.Count(page, "gnosh began on its own") != 1 || strings.Contains(second, "gnosh began on its own") ||
		!strings.Contains(second, "on its own, while you were away") || !strings.Contains(second, "Nothing more to do.") {
		t.Errorf("the page:\n%s", page)
	}

	// c copies what the page shows of the answer: the prompt's turn and
	// the newest.
	g.keys(`"{" "c"`)
	if n := len(g.copied); n == 0 || g.copied[n-1] != "Rendered: the demo video is delivered.\n\nNoted inbox message 25." {
		t.Errorf("c copied %q", g.copied)
	}

	// Ctrl+E shows every turn, and c then copies them all.
	g.keys(`<Ctrl+E>`)
	g.viewLacks("gnosh began on its own")
	all := strings.Join(g.s.view.base, "\n")
	for _, w := range []string{"Noted inbox message 1.", "Noted inbox message 12.", "Noted inbox message 24."} {
		if !strings.Contains(all, w) {
			t.Errorf("with Ctrl+E the page lacks %q", w)
		}
	}
	g.keys(`"c"`)
	if n := len(g.copied); n == 0 || strings.Count(g.copied[n-1], "Noted inbox message") != 25 {
		t.Errorf("with Ctrl+E, c copied %q", g.copied[len(g.copied)-1])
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
	pg := layAnswers(&th, text.Metrics{}, entries, pageLook{width: 80, working: true, place: placeNow(asks, true), showAll: "Ctrl+E"})
	if len(pg.prompts) != 2 || pg.at[0] != 0 || pg.at[1] != 3 {
		t.Fatalf("prompts %v at %v", pg.prompts, pg.at)
	}
	got := text.Strip(strings.Join(pg.lines, "\n"))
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
	if asks[1].turns[0].mid {
		t.Errorf("the prompt the instruction files rode in front of reads as typed in the middle of a turn")
	}
}

// After a reply the person stopped, gnosh's notice of the stop rides in
// front of their next prompt, with its turn: that prompt is no prompt typed
// in the middle of a turn, and the turn is its own (spec/DECISIONS.md item
// 476).
func TestAnswerAsksAfterAStop(t *testing.T) {
	var zero time.Time
	entries := []app.TranscriptEntry{
		{Kind: "prompt", Turn: "t1", Message: core.UserText("why does it hang?")},
		{Kind: "reply", Turn: "t1", Stop: core.StopCancelled, Message: core.Message{Role: core.RoleAssistant, Blocks: []core.Block{{Type: core.BlockThinking, Text: "the port is read twice"}}}},
		{Kind: "notice", Turn: "t2", Source: app.StoppedSource, Message: core.UserText("<gnosh>The user stopped your reply here, so it may be cut short.</gnosh>\n\nthe port is read twice")},
		{Kind: "prompt", Turn: "t2", Message: core.UserText("what did you mean by twice?")},
		answerReply(zero, "t2", core.Text("It is parsed in two places.")),
	}
	asks := answerAsks(entries)
	if len(asks) != 2 || len(asks[1].turns) != 1 || asks[1].turns[0].mid || strings.Join(asks[1].turns[0].words, "|") != "It is parsed in two places." {
		t.Fatalf("asks: %+v", asks)
	}

	// A turn something else began after the stop says what began it, not
	// the notice of the stop that rode in front of it.
	entries = []app.TranscriptEntry{
		{Kind: "prompt", Turn: "t1", Message: core.UserText("run the suite")},
		{Kind: "reply", Turn: "t1", Stop: core.StopCancelled, Message: core.Message{Role: core.RoleAssistant, Blocks: []core.Block{{Type: core.BlockThinking, Text: "the parser fails first"}}}},
		{Kind: "notice", Turn: "t2", Source: app.StoppedSource, Message: core.UserText("<gnosh>The user stopped your reply here, so it may be cut short. They have not asked you to go on: do not take that work up again unless they do.</gnosh>")},
		{Kind: "notice", Turn: "t2", Source: app.SourceTaskNotification, Message: core.UserText("<gnosh>A background command has ended: make (job b2). It finished with exit code 0. This is news from gnosh.</gnosh>")},
		answerReply(zero, "t2", core.Text("The build passed.")),
	}
	asks = answerAsks(entries)
	if len(asks) != 1 || len(asks[0].turns) != 2 || asks[0].turns[1].why != "A background command has ended: make (job b2)." || strings.Join(asks[0].turns[1].words, "|") != "The build passed." {
		t.Fatalf("asks: %+v", asks)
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
		{app.SourceAway, "<gnosh>The user told you to keep working and not stop (`keep-on` \"keep on\" (12-21 19:05)): go on in long stretches.</gnosh>", "on its own, as you told it to"},
		{"cron", "check the deploy\nand say how it went", "cron: check the deploy"},
		{"loop", "", ""},
	} {
		if got := wokeBy(c.source, c.words); got != c.want {
			t.Errorf("wokeBy(%q, %q) = %q, want %q", c.source, c.words, got, c.want)
		}
	}
}

// jumpTurn plays, and puts in the session's file, a prompt of the
// person's, a turn that reads a file and then answers, and a turn
// something else woke that writes enough to push it all off the screen.
// far puts the answer far under the prompt.
func jumpTurn(g *rig, far bool) {
	read := map[string]any{"file_path": "/p/fixture_test.go"}
	at := time.Date(2026, 12, 14, 6, 40, 0, 0, time.Local)
	g.keys(`"fix the test" <Enter>`).start()
	looking := "Looking at the test first."
	if far {
		looking = strings.Repeat("Looking at the test first.\n\n", 4)
	}
	g.ev(said(looking+"\n"), toolCall("c1", "Read"), replyEnd(core.StopToolUse), toolStart("c1", "Read", read))
	g.ev(toolEnd("c1", "Read", read, core.ToolResult{Content: []core.Block{core.Text("x\n")}}, 0))
	g.ev(request(2), said("The test passes now: the fixture was stale.\n"), replyEnd(core.StopEndTurn), turnEnd(agent.EndCompleted), idle())
	var woke strings.Builder
	for i := range 30 {
		fmt.Fprintf(&woke, "build step %d\n\n", i)
	}
	g.ev(busy(), turnStart(), request(1), said(woke.String()), replyEnd(core.StopEndTurn), turnEnd(agent.EndCompleted), idle())
	g.c.mu.Lock()
	g.c.trans = []app.TranscriptEntry{
		{Kind: "prompt", Time: at, Turn: "t1", Message: core.UserText("fix the test")},
		answerReply(at, "t1", core.Text(looking), core.ToolUse("c1", "Read", json.RawMessage(`{"file_path":"/p/fixture_test.go"}`))),
		answerResult(at, "t1", "c1", "x", false),
		answerReply(at, "t1", core.Text("The test passes now: the fixture was stale.")),
		{Kind: "notice", Time: at, Source: "task-notification", Message: core.UserText("<gnosh>A background command has ended: make.</gnosh>")},
		answerReply(at, "t2", core.Text(woke.String())),
	}
	g.c.mu.Unlock()
}

// mouse hands the session what the mouse did at the screen's cell col,
// row (from 1), as the terminal reports it, drawing after.
func (g *rig) mouse(action term.MouseAction, col, row int) *rig {
	g.t.Helper()
	g.s.input(term.Mouse{Action: action, Button: 1, Col: col, Row: row})
	g.frame()
	return g
}

// rowOf is the screen's row (from 1) that begins with start, and fails
// the test when none does.
func (g *rig) rowOf(start string) int {
	g.t.Helper()
	for i, l := range g.scr.Lines() {
		if strings.HasPrefix(l, start) {
			return i + 1
		}
	}
	g.t.Fatalf("no row of the screen begins with %q:\n%s", start, g.screenText())
	return 0
}

// In tmux too, Ctrl+Q opens the answers view: the person's prompt and
// the answers to it, and nothing else (Jae, 15 December 2026, of item
// 445, which scrolled tmux's own history instead: "ctrl-q in gnosh
// doesn't do what i intended it to do", and what it is for: "it's about
// replies to my prompts"). There the view has the terminal report the
// mouse, so that the wheel scrolls it, and a drag marks text which is
// copied when the button is let go ("i can't select.. and i should also
// be able to copy paste from ctrl-q").
func TestCtrlQOpensTheAnswersViewInTmux(t *testing.T) {
	g := newRig(t, 80, 14, text.NoColor)
	g.free = true
	g.tmux = true
	jumpTurn(g, false)
	g.keys(`<Ctrl+Q>`)
	v := g.s.view
	if v == nil || !v.answers || len(g.jumps) != 0 {
		t.Fatalf("Ctrl+Q in tmux: answers view open %v, tmux went to %v", v != nil && v.answers, g.jumps)
	}
	if !g.scr.Mode(1000) || !g.scr.Mode(1002) {
		t.Fatal("in tmux the answers view does not have the terminal report the mouse and its drags")
	}
	g.viewHas("> fix the test", "The test passes now: the fixture was stale.", "Enter goes to it in the thread", "drag to copy")

	// A drag over part of the answer marks it, and letting go copies it.
	row := g.rowOf("The test passes now")
	g.mouse(term.MousePress, 5, row)
	if len(g.copied) != 0 {
		t.Fatalf("a press alone copied %q", g.copied)
	}
	g.mouse(term.MouseMotion, 15, row)
	if c := g.scr.Cell(row-1, 4); !c.Attr.Reverse {
		t.Errorf("the cell the drag began on is not shown marked: %+v", c)
	}
	if c := g.scr.Cell(row-1, 15); c.Attr.Reverse {
		t.Errorf("a cell past the drag's end is shown marked: %+v", c)
	}
	g.mouse(term.MouseRelease, 15, row)
	if n := len(g.copied); n != 1 || g.copied[0] != "test passes" {
		t.Fatalf("the drag copied %q, want the cells from 5 to 15 of the row", g.copied)
	}
	g.viewHas("Copied what you marked: 11 characters.")

	// A drag down over rows takes each to its end, and the first from
	// where it began.
	g.wait(5 * time.Second)
	top := g.rowOf("> fix the test")
	g.mouse(term.MousePress, 3, top).mouse(term.MouseMotion, 8, row).mouse(term.MouseRelease, 8, row)
	want := "fix the test\n\n▸ Read 1 file\n\nThe test"
	if n := len(g.copied); n != 2 || g.copied[1] != want {
		t.Fatalf("the drag over rows copied %q, want %q", g.copied, want)
	}

	// One press takes the marking away and copies nothing.
	g.mouse(term.MousePress, 2, row).mouse(term.MouseRelease, 2, row)
	if c := g.scr.Cell(row-1, 4); c.Attr.Reverse || len(g.copied) != 2 {
		t.Errorf("after a click: marked %v, copied %q", c.Attr.Reverse, g.copied)
	}
	// Two presses at one cell mark the word there, three its line.
	g.wait(time.Second)
	g.mouse(term.MousePress, 6, row).mouse(term.MouseRelease, 6, row)
	g.mouse(term.MousePress, 6, row).mouse(term.MouseRelease, 6, row)
	if n := len(g.copied); n != 3 || g.copied[2] != "test" {
		t.Fatalf("a double click copied %q, want the word", g.copied)
	}
	g.mouse(term.MousePress, 6, row).mouse(term.MouseRelease, 6, row)
	if n := len(g.copied); n != 4 || g.copied[3] != "The test passes now: the fixture was stale." {
		t.Fatalf("a triple click copied %q, want the line", g.copied)
	}

	// The wheel scrolls the view, three rows a notch.
	was := v.p.Top()
	g.s.input(term.Mouse{Action: term.MouseWheelDown, Col: 5, Row: 5})
	g.frame()
	if v.p.Top() != was+3 {
		t.Errorf("the wheel down left the view at row %d, not %d", v.p.Top(), was+3)
	}
	g.s.input(term.Mouse{Action: term.MouseWheelUp, Col: 5, Row: 5})
	g.frame()
	if v.p.Top() != was {
		t.Errorf("the wheel down and up again left the view at row %d, not %d", v.p.Top(), was)
	}
}

// A drag that reaches the view's last row scrolls it on, so that more
// than a screen can be marked; and the wheel does too while the button
// is held.
func TestDragScrollsTheView(t *testing.T) {
	g := newRig(t, 80, 10, text.NoColor)
	g.free = true
	g.tmux = true
	jumpTurn(g, false)
	g.keys(`<Ctrl+Q>`)
	v := g.s.view
	top := g.rowOf("> fix the test")
	was := v.p.Top()
	g.mouse(term.MousePress, 3, top)
	for range 4 {
		g.mouse(term.MouseMotion, 6, 9)
	}
	if moved := v.p.Top() - was; moved != 4 {
		t.Fatalf("four moves on the last row scrolled the view %d rows, want 4", moved)
	}
	g.s.input(term.Mouse{Action: term.MouseWheelDown, Col: 6, Row: 9})
	g.frame()
	g.mouse(term.MouseRelease, 6, 9)
	// (From the prompt's row to the screen's row 9, and the seven rows
	// the view went on meanwhile: four for the moves, three for the wheel.)
	if n := len(g.copied); n != 1 || !strings.HasPrefix(g.copied[0], "fix the test\n\n▸ Read 1 file\n\nThe test passes now: the fixture was stale.\n") ||
		strings.Count(g.copied[0], "\n") != 9-top+7 {
		t.Fatalf("the drag copied %q", g.copied)
	}
}

// Enter in the answers view leaves it for the conversation itself, at the
// line the view is at (Jae, 13 December 2026: "i should be able to scroll
// to that part of the thread"; 17 December: "i still can't ... jump to
// location from ctrl-q"): the prompt it opened at, or the line that was
// clicked since. t does as Enter does. In tmux it closes the view and shows
// tmux's own history there, in its copy mode; tmux's status line says how
// to go back.
func TestEnterInTheAnswersViewGoesToTheThread(t *testing.T) {
	for _, c := range []struct {
		name, keys, click, want string
	}{
		{"the prompt it opened at", `<Enter>`, "", "> fix the test"},
		{"the same with t", `"t"`, "", "> fix the test"},
		{"an answer that was clicked", `<Enter>`, "The test passes now", "The test passes now: the fixture was stale."},
		{"a line inside an answer", `<Enter>`, "build step 2", "build step 2"},
		{"the line of a turn's calls: the prompt it is under", `<Enter>`, "▸ Read 1 file", "> fix the test"},
	} {
		for _, far := range []bool{false, true} {
			g := newRig(t, 80, 24, text.NoColor)
			g.free = true
			g.tmux = true
			jumpTurn(g, far)
			g.keys(`<Ctrl+Q>`)
			if c.click != "" {
				g.click(g.rowOf(c.click))
				g.viewHas("Enter goes to this line in the thread.")
				if len(g.jumps) != 0 {
					t.Fatalf("%s: a click went to %v by itself", c.name, g.jumps)
				}
			}
			g.keys(c.keys)
			if g.s.view != nil || len(g.jumps) != 1 || g.jumps[0].text != c.want {
				t.Fatalf("%s (far %v): view open %v, went to %v, want %q", c.name, far, g.s.view != nil, g.jumps, c.want)
			}
			if g.muxNote != jumpNote {
				t.Errorf("tmux was told %q", g.muxNote)
			}
			if g.scr.Mode(1000) || g.scr.Mode(1049) {
				t.Error("the view's whole screen or its mouse reports are still on")
			}
		}
	}
}

// click presses and lets go at the start of the screen's row.
func (g *rig) click(row int) *rig {
	g.t.Helper()
	g.wait(time.Second)
	return g.mouse(term.MousePress, 4, row).mouse(term.MouseRelease, 4, row)
}

// A click on the line over a prompt or an answer goes there at once, and
// the line over a prompt says so. A click that takes a marking away does
// only that, and one under the last line nothing.
func TestAClickOnAHeadingGoesToTheThread(t *testing.T) {
	open := func() *rig {
		g := newRig(t, 100, 24, text.NoColor)
		g.free = true
		g.tmux = true
		jumpTurn(g, false)
		return g.keys(`<Ctrl+Q>`)
	}
	g := open()
	g.viewHas("your prompt · " + clickHint)
	g.click(g.rowOf("─ Dec 14 06:40 · your prompt"))
	if g.s.view != nil || len(g.jumps) != 1 || g.jumps[0].text != "> fix the test" {
		t.Fatalf("a click on the line over the prompt: view open %v, went to %v", g.s.view != nil, g.jumps)
	}
	g = open()
	g.click(g.rowOf("─ Dec 14 06:40 · A background command has ended"))
	if g.s.view != nil || len(g.jumps) != 1 || g.jumps[0].text != "build step 0" {
		t.Fatalf("a click on the line over the second answer: view open %v, went to %v", g.s.view != nil, g.jumps)
	}

	g = open()
	row := g.rowOf("The test passes now")
	g.mouse(term.MousePress, 5, row).mouse(term.MouseMotion, 15, row).mouse(term.MouseRelease, 15, row)
	g.click(g.rowOf("─ Dec 14 06:40 · your prompt"))
	if g.s.view == nil || len(g.jumps) != 0 || g.scr.Cell(row-1, 6).Attr.Reverse {
		t.Fatalf("a click with something marked: view open %v, went to %v", g.s.view != nil, g.jumps)
	}
}

// When tmux's history no longer holds the prompt, t shows the whole
// transcript at that prompt instead, and says why; outside tmux, where
// gnosh cannot scroll the terminal, it always does, and there the answers
// view leaves the mouse to the terminal, whose own selection works on it.
func TestTWithoutTheThread(t *testing.T) {
	g := newRig(t, 80, 12, text.NoColor)
	g.free = true
	g.tmux = true
	jumpTurn(g, false)
	g.c.mu.Lock()
	g.c.trans[0].Message = core.UserText("a prompt the screen never showed")
	g.c.mu.Unlock()
	g.keys(`<Ctrl+Q> <Enter>`)
	if v := g.s.view; len(g.jumps) != 0 || v == nil || v.answers {
		t.Fatalf("went to %v, transcript open %v", g.jumps, g.s.view != nil && !g.s.view.answers)
	}
	g.viewHas("> a prompt the screen never showed", "tmux's history no longer holds that place")

	g = newRig(t, 80, 12, text.NoColor)
	g.free = true
	jumpTurn(g, false)
	g.keys(`<Ctrl+Q>`)
	if g.scr.Mode(1000) {
		t.Error("outside tmux the answers view has the terminal report the mouse")
	}
	g.viewLacks("drag to copy")
	g.keys(`<Enter>`)
	if v := g.s.view; len(g.jumps) != 0 || v == nil || v.answers {
		t.Fatalf("outside tmux: went to %v, transcript open %v", g.jumps, g.s.view != nil && !g.s.view.answers)
	}
	g.viewHas("> fix the test", "gnosh cannot scroll this terminal for you")
}

// The status line names Ctrl+Q always (Jae, 13 December 2026: "ctrl-q
// should be in the helper text below").
func TestCtrlQOnTheStatusLine(t *testing.T) {
	g := newRig(t, 120, 20, text.NoColor)
	g.viewHas("Ctrl+Q last answer")
}
