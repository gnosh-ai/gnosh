package ui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// The answers view of a session at work, which is how it is read most of
// the time (Jae, 17 December 2026, of gnosh 1.7.0: "i still can't copy
// paste or jump to location from ctrl-q in gnosh").

// atWork is a session that works on a prompt of the person's: step adds a
// text of the model's and a call it made to the conversation, as it stands
// in the session's file and as it is drawn in the thread.
type atWork struct {
	*rig
	at    time.Time
	turn  string
	steps int
}

func newAtWork(t *testing.T, cols, rows int) *atWork {
	g := newRig(t, cols, rows, text.NoColor)
	g.free = true
	g.tmux = true
	w := &atWork{rig: g, at: time.Date(2026, 12, 17, 11, 40, 0, 0, time.Local), turn: "t1"}
	return w.ask("do the work")
}

// ask sends a prompt of the person's, which the turn under way takes when
// there is one.
func (w *atWork) ask(words string) *atWork {
	w.t.Helper()
	w.keys(fmt.Sprintf(`%q <Enter>`, words)).start()
	w.add(app.TranscriptEntry{Kind: "prompt", Time: w.at, Turn: w.turn, Message: core.UserText(words)})
	return w
}

func (w *atWork) add(es ...app.TranscriptEntry) {
	w.c.mu.Lock()
	w.c.trans = append(w.c.trans, es...)
	w.c.mu.Unlock()
}

// step has the model write words and then run a command.
func (w *atWork) step(words string) *atWork {
	w.t.Helper()
	w.steps++
	w.at = w.at.Add(time.Second)
	id := fmt.Sprintf("c%d", w.steps)
	in := map[string]any{"command": fmt.Sprintf("make step%d", w.steps)}
	raw, _ := json.Marshal(in)
	out := core.ToolResult{Content: []core.Block{core.Text(fmt.Sprintf("  built %d\n", w.steps))}}
	w.ev(request(w.steps), said(words+"\n"), toolCall(id, "Bash"), replyEnd(core.StopToolUse), toolStart(id, "Bash", in), toolEnd(id, "Bash", in, out, 0))
	w.add(answerReply(w.at, w.turn, core.Text(words), core.ToolUse(id, "Bash", raw)), answerResult(w.at, w.turn, id, "built", false))
	w.wait(2 * viewEvery)
	return w
}

// With the session at work, what is being marked stays under the mouse and
// is copied: the model's newest words took its place, the marking went with
// it, and nothing was copied and nothing said (seven of eight drags at a
// hand's speed, on a tmux set up as Jae's).
func TestMarkingWhileTheSessionWorks(t *testing.T) {
	w := newAtWork(t, 100, 24)
	w.step("Reading the plan.").step("Laying the first course.")
	w.keys(`<Ctrl+Q>`)
	row := w.rowOf("Laying the first course.")
	was := w.screenText()
	w.mouse(term.MousePress, 1, row)
	w.mouse(term.MouseMotion, 4, row)
	for i, words := range []string{"Now the second course.", "The third, which is longer.\n\nIt takes two paragraphs to say.", "And the fourth."} {
		w.step(words)
		w.mouse(term.MouseMotion, 6+i, row)
		if now := w.rowOf("Laying the first course."); now != row {
			t.Fatalf("the line being marked went from row %d to %d:\n%s", row, now, w.screenText())
		}
	}
	w.mouse(term.MouseMotion, 16, row).mouse(term.MouseRelease, 16, row)
	if len(w.copied) != 1 || w.copied[0] != "Laying the first" {
		t.Fatalf("the drag copied %q, want the words it went over", w.copied)
	}
	w.viewHas("Copied what you marked: 16 characters.")
	if !w.scr.Cell(row-1, 3).Attr.Reverse {
		t.Error("what was copied is not shown marked")
	}
	// Once it has been seen, what came meanwhile is added below, and all
	// that the page showed is still where it was.
	w.wait(5 * time.Second)
	w.viewHas("Now the second course.", "The third, which is longer.", "And the fourth.", "the session is still at work on it")
	now := strings.Split(w.screenText(), "\n")
	for i, l := range strings.Split(was, "\n")[:row] {
		if now[i] != l && !strings.HasPrefix(l, "▸") {
			t.Errorf("row %d was %q and is %q now", i+1, l, now[i])
		}
	}
}

// A drag over the line that sums up the calls, which counts on while the
// session works, copies what it went over as it stood when it was pressed.
func TestMarkingOverWhatCountsOn(t *testing.T) {
	w := newAtWork(t, 100, 24)
	w.step("Reading the plan.").step("Laying the first course.")
	w.keys(`<Ctrl+Q>`)
	from, to := w.rowOf("Reading the plan."), w.rowOf("Laying the first course.")
	w.mouse(term.MousePress, 1, from).mouse(term.MouseMotion, 6, from+1)
	w.step("Now the second course.")
	w.mouse(term.MouseMotion, 6, to)
	w.step("The third.")
	w.mouse(term.MouseRelease, 6, to)
	if want := "Reading the plan.\n\n▸ Ran 2 commands · 2s\n\nLaying"; len(w.copied) != 1 || w.copied[0] != want {
		t.Fatalf("the drag copied %q, want %q", w.copied, want)
	}
}

// A button that is held and never said to be let go does not keep the page
// as it is for good.
func TestAHeldButtonLetsThePageGoInTheEnd(t *testing.T) {
	w := newAtWork(t, 100, 24)
	w.step("Reading the plan.")
	w.keys(`<Ctrl+Q>`)
	w.mouse(term.MousePress, 1, w.rowOf("Reading the plan."))
	w.step("The second.")
	w.viewLacks("The second.")
	w.wait(heldMost)
	w.viewHas("The second.")
}

// What a person asks while the session works, the model answers in passing,
// with its first words after it, and works on: the answer is on the page,
// under the question, whatever the model has said since, and stays there
// when the turn is over.
func TestAnAnswerGivenInPassing(t *testing.T) {
	w := newAtWork(t, 110, 24)
	w.step("Reading the plan.").step("Laying the first course.")
	w.ask("how many bricks is it?")
	w.step("Four hundred. Back to the wall.").step("The second course.").step("The third course.").step("The fourth course.")
	w.keys(`<Ctrl+Q>`)
	w.viewHas("your prompt 2 of 2", "> how many bricks is it?", "Four hundred. Back to the wall.",
		"▸ Ran 4 commands · 4s · 2 more texts in between (Ctrl+E)", "The fourth course.")
	w.viewLacks("The second course.", "The third course.")
	// c copies the answer and where the work is now.
	w.keys(`"c"`)
	if n := len(w.copied); n != 1 || w.copied[0] != "Four hundred. Back to the wall.\n\nThe fourth course." {
		t.Errorf("c copied %q", w.copied)
	}
	w.keys(`<Ctrl+Q>`)

	// The turn ends with words of its own about the work.
	w.at = w.at.Add(time.Second)
	w.add(answerReply(w.at, w.turn, core.Text("The wall stands.")))
	w.ev(said("The wall stands.\n"), replyEnd(core.StopEndTurn), turnEnd("completed"), idle())
	w.keys(`<Ctrl+Q>`)
	w.viewHas("> how many bricks is it?", "Four hundred. Back to the wall.", "3 more texts in between (Ctrl+E)", "The wall stands.")
	// (The prompt that began the turn keeps to the last words before the
	// next prompt, as before: what the model said at its start is noise.)
	w.viewHas("> do the work", "Laying the first course.")
	w.viewLacks("Reading the plan.")
}

// Enter goes to the prompt in the thread also while the session works: it
// went to the model's newest words, at the end of the thread, where the
// person was already. A click on words the model wrote in between goes to
// those.
func TestToTheThreadWhileTheSessionWorks(t *testing.T) {
	open := func() *atWork {
		w := newAtWork(t, 100, 30)
		for i := range 12 {
			w.step(fmt.Sprintf("Working on step %d.", i+1))
		}
		w.keys(`<Ctrl+Q>`)
		return w
	}
	w := open()
	w.keys(`<Enter>`)
	if len(w.jumps) != 1 || w.jumps[0].text != "> do the work" {
		t.Fatalf("Enter went to %v", w.jumps)
	}
	w = open()
	w.click(w.rowOf("Working on step 12."))
	w.keys(`<Enter>`)
	if len(w.jumps) != 1 || w.jumps[0].text != "Working on step 12." {
		t.Fatalf("Enter after a click went to %v", w.jumps)
	}
	w = open()
	w.keys(`<Ctrl+E>`)
	w.click(w.rowOf("Working on step 7."))
	w.keys(`<Enter>`)
	if len(w.jumps) != 1 || w.jumps[0].text != "Working on step 7." {
		t.Fatalf("with every word shown, Enter after a click went to %v", w.jumps)
	}
}

// { and } go to the person's other prompts, also when the whole page fits on
// the screen, and c and Enter are about the one that is underlined.
func TestThePromptThePageIsAt(t *testing.T) {
	w := newAtWork(t, 100, 30)
	w.step("Reading the plan.")
	w.ask("and the roof?")
	w.step("The roof comes last.")
	w.keys(`<Ctrl+Q>`)
	lined := func(start string) bool {
		return w.scr.Cell(w.rowOf(start)-1, 2).Attr.Underline
	}
	second, first := "─ Dec 17 11:40 · your prompt 2 of 2", "─ Dec 17 11:40 · your prompt 1 of 2"
	if !lined(second) || lined(first) {
		t.Fatalf("the page is not shown to be at the last prompt:\n%s", w.screenText())
	}
	w.keys(`"{"`)
	if lined(second) || !lined(first) {
		t.Fatalf("{ did not go to the prompt before:\n%s", w.screenText())
	}
	w.keys(`"c"`)
	if n := len(w.copied); n != 1 || w.copied[0] != "Reading the plan." {
		t.Errorf("c at the first prompt copied %q", w.copied)
	}
	w.keys(`"}"`)
	if !lined(second) {
		t.Fatal("} did not go back to the last prompt")
	}
	w.keys(`"{" <Enter>`)
	if len(w.jumps) != 1 || w.jumps[0].text != "> do the work" {
		t.Errorf("Enter at the first prompt went to %v", w.jumps)
	}
}

// The terminal changes size under a press (tmux gives a session the size of
// the window that is used): what is marked then begins at what was pressed,
// where the screen still shows it there, and not a screenful away.
func TestMarkingAcrossAChangeOfSize(t *testing.T) {
	long := strings.Repeat("A long line that the width of the window breaks where it must. ", 4)
	w := newAtWork(t, 100, 20)
	w.step(strings.Repeat(long+"\n\n", 12))
	w.ask("and the roof?")
	var roof strings.Builder
	for i := range 30 {
		fmt.Fprintf(&roof, "roof line %d\n\n", i+1)
	}
	w.step(roof.String() + long + "\n\nThe last line of it.")
	w.keys(`<Ctrl+Q>`)
	// The answer over the page breaks otherwise at the new width, so every
	// line of the page has another place in it, and stands where it stood.
	row := w.rowOf("roof line 3")
	w.mouse(term.MousePress, 1, row)
	w.resize(64, 26)
	if now := w.rowOf("roof line 3"); now != row {
		t.Fatalf("the line pressed at went from row %d to %d", row, now)
	}
	w.mouse(term.MouseMotion, 5, row).mouse(term.MouseMotion, 9, row).mouse(term.MouseRelease, 9, row)
	if n := len(w.copied); n != 1 || w.copied[0] != "roof line" {
		t.Fatalf("the drag copied %q, want the words pressed at", w.copied)
	}
	// A click whose press changed the size is on what was pressed.
	w.wait(5 * time.Second)
	row = w.rowOf("roof line 2")
	w.mouse(term.MousePress, 3, row)
	w.resize(100, 20)
	w.mouse(term.MouseRelease, 3, row)
	w.keys(`<Esc>`) // (The marking of before is taken away by that click.)
	w.keys(`<Ctrl+Q>`)
	row = w.rowOf("roof line 2")
	w.mouse(term.MousePress, 3, row)
	w.resize(64, 26)
	w.mouse(term.MouseRelease, 3, row).keys(`<Enter>`)
	if len(w.jumps) != 1 || w.jumps[0].text != "roof line 2" {
		t.Errorf("Enter after such a click went to %v", w.jumps)
	}
	// Where the line has moved from under the mouse, the marking begins at
	// what is under it now.
	w = newAtWork(t, 100, 24)
	w.step(long + "\n\nThe last line of it.")
	w.keys(`<Ctrl+Q>`)
	row = w.rowOf("The last line of it.")
	w.mouse(term.MousePress, 1, row)
	w.resize(50, 24)
	under := w.scr.Lines()[row-1]
	if w.rowOf("The last line of it.") == row || len(under) < 20 {
		t.Fatalf("the test's line did not move with the width, or left a blank one: %q", under)
	}
	w.mouse(term.MouseMotion, 5, row).mouse(term.MouseMotion, 12, row).mouse(term.MouseRelease, 12, row)
	if len(w.copied) != 1 || w.copied[0] != strings.TrimRight(under[4:12], " ") {
		t.Errorf("with the line moved away from under the mouse, the drag copied %q of %q", w.copied, under)
	}
}

// The rows the person's prompts stand at in the thread: each at its own,
// also when they typed the same twice, began with a paste that was drawn
// folded, or one begins as another does; and not at the copy of the last
// one that a session taken up again shows.
func TestPromptRows(t *testing.T) {
	rows := []string{
		"> continue",                            // 0
		"Going on.",                             // 1
		"> yes, but slower",                     // 2
		"> continue",                            // 3
		"  > continue",                          // 4: a command's output
		"> yes",                                 // 5
		"> look at this: [pasted 3 lines]",      // 6
		"> [pasted 12 lines] what is it?",       // 7
		"> a much longer prompt that fills",     // 8: wrapped by a narrow window
		"  the row and goes on",                 // 9
		"> /status",                             // 10: a command, not a prompt
		"> continue",                            // 11
		"The end.",                              // 12
		"Where this session left off (Ctrl+O):", // 13
		"",                                      // 14
		"> continue",                            // 15
		"The end.",                              // 16
	}
	typed := []string{
		"gone from the history",
		"continue",
		"yes, but slower",
		"continue",
		"yes",
		"look at this: one\ntwo\nthree",
		strings.Repeat("a line of it\n", 12) + " what is it?",
		"a much longer prompt that fills the row and goes on",
		"continue",
	}
	want := []int{-1, 0, 2, 3, 5, 6, 7, 8, 11}
	if got := promptRows(rows, "> ", typed); !slices.Equal(got, want) {
		t.Errorf("the prompts are at %v, want %v", got, want)
	}
	// With its own place gone, the copy is where the last prompt is.
	if got := promptRows(rows[12:], "> ", typed[8:]); !slices.Equal(got, []int{3}) {
		t.Errorf("with only the copy left, the prompt is at %v, want 3", got)
	}

	link := "https://example.org/" + strings.Repeat("a/long/address/", 8)
	for _, c := range []struct {
		name  string
		rows  []string
		typed string
		want  bool
	}{
		{"a long word begins the next row", []string{"> see", "  " + link[:78], "  " + link[78:]}, "see " + link, true},
		{"and is another one", []string{"> see", "  " + link[:78]}, "see https://example.com/", false},
		{"two lines", []string{"> yes", "  and then no", ""}, "yes\nand then no", true},
		{"with what came with it under it", []string{"> yes", "  [1 attachment]"}, "yes", true},
		{"a paste of another size", []string{"> [pasted 12 lines] what?"}, "one\ntwo\n what?", false},
		{"a paste after other words", []string{"> look: [pasted 2 lines]"}, "see: one\ntwo", false},
		{"a pasted line", []string{"> why [pasted 900 characters]"}, "why " + strings.Repeat("x", 900), true},
		{"words that are no paste", []string{"> [pasted things] are odd"}, "[pasted things] are odd", true},
		{"nothing typed", []string{">"}, "", true},
	} {
		if got := isPrompt(c.rows, ">", c.typed); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A place in an answer is found at its own text: the second of two that
// read the same, not a command's output that does, and the same line of it.
func TestPlaceInThread(t *testing.T) {
	g := newRig(t, 80, 24, text.NoColor)
	a := answerAsk{turns: []answerTurn{
		{words: []string{"Done.", "Looking again."}},
		{words: []string{"Done.", "First line.\n\nSecond line.\n\nThird line."}},
	}}
	rows := []string{
		"> go",           // 0
		"  Done.",        // 1: output
		"Done.",          // 2
		"$ make",         // 3
		"Looking again.", // 4
		"Done. It said",  // 5: other words
		"Done.",          // 6
		"",               // 7
		"First line.",    // 8
		"",               // 9
		"Second line.",   // 10
		"",               // 11
		"Third line.",    // 12
	}
	for _, c := range []struct {
		name     string
		nth, off int
		line     string
		want     int
	}{
		{"the prompt", -1, 0, "", 0},
		{"the first text", 0, 0, "Done.", 2},
		{"the same words again", 2, 0, "Done.", 6},
		{"the start of the last text", 3, 0, "First line.", 8},
		{"a line inside it", 3, 4, "Third line.", 12},
		{"a line the thread broke otherwise: its text", 3, 3, "no such row", 8},
	} {
		if got := g.s.placeInThread(rows, 0, a, c.nth, c.off, c.line); got != c.want {
			t.Errorf("%s: row %d, want %d", c.name, got, c.want)
		}
	}
	// Many that were never drawn (/focus), in a long history: the nearest
	// before each, and soon.
	long := append(slices.Clone(rows), slices.Repeat([]string{"  a row of a command's output that nothing of the model's reads like"}, 50000)...)
	many := answerAsk{turns: []answerTurn{a.turns[0]}}
	for i := range 2000 {
		many.turns[0].words = append(many.turns[0].words, fmt.Sprintf("text %d, not drawn", i))
	}
	began := time.Now()
	if got := g.s.placeInThread(long, 0, many, 2001, 0, ""); got != 4 || time.Since(began) > 5*time.Second {
		t.Errorf("two thousand texts that were not drawn: row %d, want 4, after %v", got, time.Since(began))
	}
	// A text that is not there any more: the nearest before it.
	a.turns[1].words = append(a.turns[1].words, "never drawn")
	if got := g.s.placeInThread(rows, 0, a, 4, 0, "never drawn"); got != 8 {
		t.Errorf("a text that is not there: row %d, want the one before it, 8", got)
	}
}
