package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/term/vtest"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// findChat is a conversation with "save point" in it seven times: in a
// prompt, a thought, an answer, a call, twice in its result (the second time
// where the result is cut unless all is shown), and in the last answer.
func findChat() []app.TranscriptEntry {
	at := time.Date(2026, 12, 22, 14, 0, 0, 0, time.Local)
	var out, items strings.Builder
	for i := range 40 {
		what := "a line"
		if i == 5 || i == 30 {
			what = "a save point"
		}
		fmt.Fprintf(&out, "src/file.go:%d: %s\n", i, what)
		fmt.Fprintf(&items, "- item %d\n", i)
	}
	return []app.TranscriptEntry{
		{Kind: "prompt", Time: at, Message: core.UserText("where is the save point kept?")},
		{Kind: "reply", Time: at.Add(time.Second), Model: "local/model", Message: core.Message{Role: core.RoleAssistant, Blocks: []core.Block{
			{Type: core.BlockThinking, Text: "The Save Point may be in the server."},
			core.Text("The **save point** is kept by the server, and read again after each cut."),
			core.ToolUse("grep1", "Bash", json.RawMessage(`{"command":"grep -rn 'save point' src"}`)),
		}}},
		{Kind: "results", Time: at.Add(2 * time.Second), Message: core.Message{Role: core.RoleUser, Blocks: []core.Block{
			core.ToolResultBlock("grep1", core.ToolResult{Content: []core.Block{core.Text(out.String())}}),
		}}},
		{Kind: "prompt", Time: at.Add(time.Minute), Message: core.UserText("thanks")},
		{Kind: "reply", Time: at.Add(time.Minute + time.Second), Model: "local/model", Message: core.AssistantText(items.String() + "\nNo savepoint here.")},
		{Kind: "prompt", Time: at.Add(2 * time.Minute), Message: core.UserText("and the last one?")},
		{Kind: "reply", Time: at.Add(2*time.Minute + time.Second), Model: "local/model", Message: core.AssistantText("The last save point is the newest.")},
	}
}

// findRig is a session with that conversation, in a terminal of cols by rows.
func findRig(t *testing.T, cols, rows int, profile text.Profile, set ...func(*controls)) *rig {
	t.Helper()
	g := newRig(t, cols, rows, profile, set...)
	g.free = true
	g.c.mu.Lock()
	g.c.trans = findChat()
	g.c.mu.Unlock()
	return g
}

// more adds entries to the conversation, as the session does while it works,
// and lets the view look again.
func (g *rig) more(entries ...app.TranscriptEntry) *rig {
	g.t.Helper()
	g.c.mu.Lock()
	g.c.trans = append(slices.Clone(g.c.trans), entries...)
	g.c.mu.Unlock()
	return g.wait(viewEvery)
}

// drawnAs is the text of the cells over the find bar that look so, a string
// for each row with any.
func (g *rig) drawnAs(look func(vtest.Attr) bool) (out []string) {
	cols, rows := g.scr.Size()
	if g.s.view != nil && g.s.view.find != nil {
		rows -= g.s.view.find.rows
	}
	for row := range rows {
		var b strings.Builder
		for col := range cols {
			if c := g.scr.Cell(row, col); look(c.Attr) {
				b.WriteString(c.Text)
			}
		}
		if b.Len() > 0 {
			out = append(out, b.String())
		}
	}
	return out
}

// Without colour a match is underlined, and the one the view is at reversed.
func underlinedCell(a vtest.Attr) bool { return a.Underline }
func reversedCell(a vtest.Attr) bool   { return a.Reverse }

// at fails the test unless the bar's count is so, and the match the view is
// at stands on a row that says words.
func (g *rig) at(count, words string) *rig {
	g.t.Helper()
	g.viewHas(count)
	v := g.s.view
	if v == nil || v.find == nil || v.find.at == nil {
		g.t.Fatalf("the view is at no match:\n%s", g.screenText())
	}
	row, _ := v.find.span()
	if !v.p.Shows(row) {
		g.t.Fatalf("the match is on row %d, which the screen does not show:\n%s", row, g.screenText())
	}
	if line := g.scr.Line(row - v.p.Top()); v.p.Top() > 0 && !strings.Contains(line, words) {
		g.t.Fatalf("the match is on the row %q, want one with %q:\n%s", line, words, g.screenText())
	}
	if now := g.drawnAs(reversedCell); g.s.th.Profile == text.NoColor && len(now) == 0 {
		g.t.Fatalf("the match the view is at is not marked:\n%s", g.screenText())
	}
	return g
}

// press clicks on words of the last rows of the screen.
func (g *rig) press(words string) *rig {
	g.t.Helper()
	lines := g.scr.Lines()
	for row := len(lines) - 1; row >= 0; row-- {
		if i := strings.Index(lines[row], words); i >= 0 {
			col := text.Width(lines[row][:i]) + 1
			return g.mouse(term.MousePress, col, row+1).mouse(term.MouseRelease, col, row+1)
		}
	}
	g.t.Fatalf("no %q to click:\n%s", words, g.screenText())
	return g
}

// Ctrl+F in the chat (Jae, 22 December 2026: "i want gnosh feature where i
// can ctrl-f ... that shows a bottom bar, left aligned, with the standard
// search features, next, previous, case match, regex, thoughts, some of these
// as checkmarks for options, etc to search the log"): the whole conversation,
// with the bar under it. What is typed is searched for at once, from the
// newest up; Enter and Up go on to the one before, Down to the one after, and
// round at the ends; Esc goes back to the chat.
func TestFindBar(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`"half a prompt"`)
	g.keys(`<Ctrl+F>`)
	if g.s.view == nil || g.s.view.find == nil {
		t.Fatal("Ctrl+F opened no find bar")
	}
	g.viewHas("find:", "↑ prev  ↓ next  Tab  [ ] match case  [ ] whole word  [ ] regex  [x] thoughts  [x] tools  Esc")
	if last := g.scr.Line(19); !strings.HasPrefix(last, "find: ") {
		t.Errorf("the last row is %q, not the bar", last)
	}
	if row, col := g.scr.Cursor(); row != 19 || col != 6 || !g.scr.CursorVisible() {
		t.Errorf("the cursor is at %d, %d, not in the field", row, col)
	}
	top := g.s.view.p.Top()
	g.keys(`"save point"`)
	g.at("7 of 7", "The last save point is the newest.")
	if now := g.s.view.p.Top(); now != top {
		t.Errorf("the view went from row %d to %d for a match it showed", top, now)
	}
	g.viewHas("find: save point ")
	// Before it: in the part of the result that is cut in the transcript.
	g.keys(`<Enter>`).at("6 of 7", "src/file.go:30: a save point")
	g.keys(`<Up>`).at("5 of 7", "src/file.go:5: a save point")
	g.keys(`<Up>`).at("4 of 7", `"command": "grep -rn 'save point' src"`)
	g.keys(`<Up>`).at("3 of 7", "The save point is kept by the server")
	g.keys(`<Up>`).at("2 of 7", "~ The Save Point may be in the server.")
	g.keys(`<Up>`).at("1 of 7", "> where is the save point kept?")
	if marked := g.drawnAs(underlinedCell); len(marked) < 3 {
		t.Errorf("the other matches on the screen are not marked: %q\n%s", marked, g.screenText())
	}
	// Round at the ends.
	g.keys(`<Up>`).at("7 of 7", "The last save point is the newest.")
	g.keys(`<Down>`).at("1 of 7", "> where is the save point kept?")
	g.keys(`<Down>`).at("2 of 7", "~ The Save Point")
	// The keys of other programs, too, and what terminals that cannot tell
	// Shift+Enter send for it.
	for _, key := range []string{"<Shift+Enter>", "<Alt+Enter>", "<Ctrl+J>", "<Ctrl+N>", "<Ctrl+G>", "<F3>"} {
		before := g.s.view.find.order
		if g.keys(key); g.s.view.find.order != before%7+1 {
			t.Errorf("%s went from match %d to %d", key, before, g.s.view.find.order)
		}
	}
	for _, key := range []string{"<Shift+F3>", "<Ctrl+P>"} {
		before := g.s.view.find.order
		if g.keys(key); g.s.view.find.order != (before+5)%7+1 {
			t.Errorf("%s went from match %d to %d", key, before, g.s.view.find.order)
		}
	}

	// Esc: the chat as it was, with the prompt in the box.
	g.keys(`<Esc>`)
	if g.s.view != nil || g.scr.Mode(1049) || g.box() != "half a prompt" {
		t.Fatalf("Esc did not go back to the chat: view %v, box %q", g.s.view != nil, g.box())
	}
	if !strings.Contains(strings.Join(g.all(), "\n"), "Ctrl+F find") {
		t.Errorf("the status line does not name Ctrl+F:\n%s", strings.Join(g.all(), "\n"))
	}
}

// The next bar has the last one's words, chosen, with how many there are; the
// view stays at the end until one is asked for, and what is typed takes the
// place of the words.
func TestFindBarRemembers(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`<Ctrl+F> "save point" <Tab> <Space> <Up> <Up> <Esc> <Ctrl+F>`)
	g.viewHas("find: save point", "6 found", "[x] match case")
	if g.s.view.p.Back() != 0 {
		t.Errorf("the bar opened at an old match, %d rows back", g.s.view.p.Back())
	}
	if c := g.scr.Cell(19, 6); !c.Attr.Reverse {
		t.Error("the words of the last search are not shown chosen")
	}
	g.keys(`<Enter>`).at("6 of 6", "The last save point is the newest.")
	g.keys(`"thanks"`).at("1 of 1", "> thanks")
	g.viewHas("find: thanks ")
	// Ctrl+F in the bar chooses them again, and an arrow lets them go.
	g.keys(`<Ctrl+F> <Left> <Backspace>`)
	g.viewHas("find: thans ", "no match")
	g.keys(`<Ctrl+F> <Backspace>`)
	if got := g.s.view.find.box.Text(); got != "" {
		t.Errorf("Backspace on the chosen words left %q", got)
	}
}

// The ticks: Tab goes to them and Space turns one, and a click does. Where only
// what they leave out has a match, the bar says so.
func TestFindBarTicks(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`<Ctrl+F> "save"`).at("8 of 8", "save")
	g.press("whole word")
	g.viewHas("7 of 7", "[x] whole word")
	g.press("match case")
	g.viewHas("6 of 6", "[x] match case")
	g.press("match case").press("whole word").press("thoughts")
	g.viewHas("7 of 7", "[ ] thoughts  ")
	g.press("tools")
	g.viewHas("4 of 4", "[ ] thoughts  ", "[ ] tools  ")
	// Only what they leave out has it: that is said.
	g.keys(`<Ctrl+U> "may be"`)
	g.viewHas("1 left out")
	g.keys(`<Ctrl+U> "save"`)
	g.press("tools").press("thoughts")
	g.viewHas("8 of 8", "[x] thoughts  ", "[x] tools  ")

	// Tab: the cursor goes to the ticks, one after the other, and back.
	on := func(what string) {
		t.Helper()
		row, col := g.scr.Cursor()
		if line := g.scr.Line(row); !strings.HasPrefix(line[len(string([]rune(line)[:col-1])):], what) {
			t.Errorf("the cursor is at %d, %d, not on %q:\n%s", row, col, what, g.screenText())
		}
	}
	g.keys(`<Tab>`)
	on("[ ] match case")
	g.keys(`<Tab> <Tab> <Space>`)
	on("[x] regex")
	g.viewHas("8 of 8")
	// A letter goes to the field, where it is typed.
	g.keys(`".?point"`).at("8 of 8", "The last save point is the newest.")
	g.viewHas("find: save.?point ")
	g.keys(`<Shift+Tab>`)
	on("[x] tools")
	g.keys(`<Enter>`)
	g.viewHas("[ ] tools  ", "5 of 5")
	g.keys(`<Right>`)
	if _, col := g.scr.Cursor(); col != len("find: save.?point") {
		t.Errorf("after the last tick the cursor is at %d, not in the field", col)
	}
	g.keys(`<Tab> <Left>`).press("tools")

	// Everything takes a click, and the field keeps the keys.
	g.press("↑ prev").at("7 of 8", "No savepoint here.")
	g.press("↓ next").at("8 of 8", "The last save point is the newest.")
	g.press("[x] regex")
	g.viewHas("[ ] regex", "no match")
	g.press("[ ] regex")
	g.press("[x] thoughts")
	g.viewHas("7 of 7", "[ ] thoughts  ")
	g.press("[ ] thoughts")
	g.mouse(term.MousePress, 7, 20).keys(`"x" <Backspace>`)
	if row, col := g.scr.Cursor(); row != 19 || col != 6 {
		t.Errorf("a click at the start of the field left the cursor at %d, %d", row, col)
	}
	g.press("Esc")
	if g.s.view != nil {
		t.Error("a click on Esc did not close the bar")
	}
}

// What cannot be a regular expression yet is said, and moves nothing.
func TestFindBarRegex(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`<Ctrl+F> <Tab> <Tab> <Tab> <Space> "save (point|spot)"`)
	g.viewHas("7 of 7")
	top := g.s.view.p.Top()
	g.keys(`<Backspace>`)
	g.viewHas("not a regex")
	g.keys(`<Enter>`)
	g.viewHas("That is no regular expression yet: missing closing ).", "find: save (point|spot ")
	if now := g.s.view.p.Top(); now != top {
		t.Errorf("the view went from row %d to %d", top, now)
	}
	if marked := g.drawnAs(underlinedCell); len(marked) > 0 {
		t.Errorf("with no regular expression %q is marked", marked)
	}
	// ^ and $ are the ends of a line, and nothing is no match.
	g.keys(`<Ctrl+U> "^thanks$"`).at("1 of 1", "> thanks")
	g.keys(`<Ctrl+U> "x*"`)
	g.viewHas("no match")
}

// Opened in the transcript, with Ctrl+F or /, the bar closes to it, and the
// view stays at what was found. Ctrl+O closes the bar that was opened over
// the chat to the transcript, too, for reading on there.
func TestFindBarInTheTranscript(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`<Ctrl+O>`)
	g.viewHas("Ctrl+F finds")
	g.keys(`<Home> "/"`)
	g.viewHas("find: ")
	// From what the screen shows: up first, and down when there is none.
	g.keys(`"last"`).at("1 of 2", "> and the last one?")
	g.keys(`<Down>`).at("2 of 2", "The last save point")
	g.keys(`<Up>`).at("1 of 2", "> and the last one?")
	top := g.s.view.p.Top()
	g.keys(`<Esc>`)
	if v := g.s.view; v == nil || v.find != nil || v.p.Top() != top {
		t.Fatalf("Esc did not go back to the transcript at what was found:\n%s", g.screenText())
	}
	g.viewHas("transcript · ", "q goes back")
	if marked := append(g.drawnAs(underlinedCell), g.drawnAs(reversedCell)...); len(marked) > 0 {
		t.Errorf("after the bar closed %q is still marked", marked)
	}
	// With nothing found, long parts are cut as they were.
	g.keys(`<Ctrl+E> <Home> <Ctrl+F> "zzz" <Esc>`)
	g.viewHas("> where is the save point kept?", "Ctrl+E shows all")
	g.keys(`<Ctrl+F>`)
	g.viewHas("find: zzz", "no match")
	g.keys(`<Ctrl+O>`)
	if g.s.view != nil {
		t.Fatal("Ctrl+O did not close the transcript the bar was opened in")
	}

	g.keys(`<Ctrl+F> "item 7" <Ctrl+O>`)
	if v := g.s.view; v == nil || v.find != nil || v.answers {
		t.Fatal("Ctrl+O did not leave the transcript open at what was found")
	}
	g.viewHas("• item 7", "transcript · ")
	g.keys(`"q"`)
	if g.s.view != nil {
		t.Error("q did not go back to the chat")
	}
}

// Opened in the answers view, the bar searches everything all the same, and
// closes to the answers at the prompt that was found under. Ctrl+Q goes there
// from any bar.
func TestFindBarInTheAnswers(t *testing.T) {
	g := findRig(t, 134, 16, text.NoColor)
	g.keys(`<Ctrl+Q> <Ctrl+F> "file.go:5"`).at("1 of 1", "src/file.go:5: a save point")
	g.keys(`<Esc>`)
	if v := g.s.view; v == nil || !v.answers || v.find != nil {
		t.Fatalf("Esc did not go back to the answers:\n%s", g.screenText())
	}
	g.viewHas("> where is the save point kept?")
	if strings.Contains(g.screenText(), "file.go") {
		t.Errorf("the answers view shows a result:\n%s", g.screenText())
	}
	g.keys(`"q" <Ctrl+F> "item 20" <Ctrl+Q>`)
	if v := g.s.view; v == nil || !v.answers || v.find != nil {
		t.Fatalf("Ctrl+Q did not go to the answers:\n%s", g.screenText())
	}
	g.viewHas("> thanks")
	g.keys(`<Ctrl+Q>`)
	if g.s.view != nil {
		t.Error("Ctrl+Q did not close the answers")
	}
}

// While the session works what was found stays where it is, and what comes is
// counted; a thought is found while it arrives, and is the same match when
// its reply is whole. A question closes the bar, so that it is seen.
func TestFindBarAtWork(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`"go" <Enter>`).start()
	g.keys(`<Ctrl+F> "save point" <Up>`).at("6 of 7", "src/file.go:30: a save point")
	top := g.s.view.p.Top()
	at := time.Date(2026, 12, 22, 14, 5, 0, 0, time.Local)
	for i := range 5 {
		g.more(app.TranscriptEntry{Kind: "reply", Time: at, Model: "local/model", Message: core.AssistantText(fmt.Sprintf("Save point %d is made.", i))})
		g.at(fmt.Sprintf("6 of %d", 8+i), "src/file.go:30: a save point")
	}
	g.ev(thought("One more save point, "))
	g.wait(viewEvery)
	g.at("6 of 13", "src/file.go:30: a save point")
	if now := g.s.view.p.Top(); now != top {
		t.Errorf("the view went from row %d to %d while the session worked", top, now)
	}
	// Round to the first and up to the newest: the thought.
	for range 7 {
		g.keys(`<Down>`)
	}
	g.at("13 of 13", "~ One more save point,")
	g.ev(thought("and a save point after it."))
	g.wait(viewEvery)
	g.at("13 of 14", "~ One more save point, and a save point after it.")
	g.ev(replyEnd(core.StopEndTurn))
	g.more(app.TranscriptEntry{Kind: "reply", Time: at, Model: "local/model", Message: core.Message{Role: core.RoleAssistant, Blocks: []core.Block{
		{Type: core.BlockThinking, Text: "One more save point, and a save point after it."}, core.Text("A save point it is."),
	}}})
	g.at("13 of 15", "~ One more save point, and a save point after it.")
	g.ev(&agent.QuestionEvent{Question: permission("p1")})
	if g.s.view != nil || g.s.q == nil {
		t.Fatal("a question did not close the bar")
	}
	if g.s.found.words != "save point" {
		t.Errorf("the bar the question closed is remembered with %q", g.s.found.words)
	}
}

// In a conversation shorter than the screen nothing moves when the bar opens.
func TestFindBarInAShortChat(t *testing.T) {
	g := newRig(t, 134, 20, text.NoColor)
	g.free = true
	g.c.mu.Lock()
	g.c.trans = findChat()[:1]
	g.c.mu.Unlock()
	g.keys(`<Ctrl+O>`)
	row := g.rowOf("> where is the save point kept?")
	g.keys(`<Ctrl+F> "save"`)
	g.viewHas("1 of 1")
	if now := g.rowOf("> where is the save point kept?"); now != row {
		t.Errorf("the prompt went from row %d to %d:\n%s", row, now, g.screenText())
	}
	if now := g.drawnAs(reversedCell); !slices.Equal(now, []string{"save"}) {
		t.Errorf("marked is %q", now)
	}
	// With no conversation at all there is nothing to find, and no harm.
	g.c.mu.Lock()
	g.c.trans = nil
	g.c.mu.Unlock()
	g.keys(`<Esc> <Esc> <Ctrl+F> "x" <Enter> <Down> <Tab> <Space>`)
	g.viewHas("no match")
}

// Another size of the terminal: the same matches, whatever rows they wrap to,
// and the one the view is at is still on the screen. The bar is cut nowhere,
// but takes more rows, and stays at the bottom.
func TestFindBarResized(t *testing.T) {
	g := findRig(t, 134, 24, text.NoColor)
	g.keys(`<Ctrl+F> "kept by the server, and read" <Up>`).at("1 of 1", "kept by the server, and read again")
	for _, size := range [][2]int{{60, 24}, {40, 12}, {26, 16}, {200, 50}, {134, 24}} {
		g.resize(size[0], size[1])
		g.viewHas("1 of 1")
		if got := strings.Join(g.drawnAs(reversedCell), " "); got != "kept by the server, and read" {
			t.Errorf("at %d by %d the match is shown as %q:\n%s", size[0], size[1], got, g.screenText())
		}
	}
	g.keys(`<Ctrl+U> "save point"`)
	for cols := 200; cols >= 24; cols-- {
		g.resize(cols, 24)
		v := g.s.view
		screen := g.scr.Lines()
		bar := strings.Join(screen[len(screen)-v.find.rows:], "\n")
		for _, part := range []string{"find: ", "of 7", "↑ prev", "↓ next", " case", " word", "[ ] regex", "[x] thoughts", "[x] tools", "Esc"} {
			if !strings.Contains(bar, part) {
				t.Fatalf("at %d columns the bar lacks %q:\n%s", cols, part, bar)
			}
		}
		if row, _ := g.scr.Cursor(); row != 24-v.find.rows {
			t.Fatalf("at %d columns the cursor is on row %d of 24, with a bar of %d rows", cols, row, v.find.rows)
		}
		if cols >= 30 && !strings.HasPrefix(bar, "find: save point ") {
			t.Fatalf("at %d columns the field does not show what is in it:\n%s", cols, bar)
		}
		if cols >= 128 && v.find.rows != 1 {
			t.Errorf("at %d columns the bar takes %d rows", cols, v.find.rows)
		}
	}
	// A click finds its part in the second row too.
	g.resize(60, 24)
	g.press("[ ] regex")
	g.viewHas("[x] regex")
}

// The mouse over the conversation does what it does in the transcript: the
// wheel scrolls, and a drag copies what it marks, a match in it or not.
func TestFindBarLeavesTheMouse(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`<Ctrl+F> "newest"`).at("1 of 1", "The last save point is the newest.")
	row := g.rowOf("The last save point")
	g.mouse(term.MousePress, 5, row).mouse(term.MouseMotion, 33, row).mouse(term.MouseRelease, 33, row)
	if len(g.copied) != 1 || g.copied[0] != "last save point is the newest" {
		t.Errorf("a drag copied %q", g.copied)
	}
	g.viewHas("Copied what you marked: 29 characters.", "find: newest ")
	back := g.s.view.p.Back()
	g.mouse(term.MouseWheelUp, 5, 5)
	if g.s.view.p.Back() <= back {
		t.Error("the wheel did not scroll the view")
	}
	// A press on the bar marks nothing, and so does letting go there.
	g.press("find:")
	if len(g.copied) != 1 {
		t.Errorf("a click on the bar copied %q", g.copied[1:])
	}
	// PageUp scrolls, too, and the search goes on from the match.
	g.keys(`<PageUp> <PageUp> <Enter>`).at("1 of 1", "The last save point is the newest.")
}

// A paste goes into the field, not into the prompt box: its first line.
func TestFindBarPaste(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`<Ctrl+F> <Paste "  save point  \nand more\n">`).at("7 of 7", "The last save point")
	g.viewHas("find: save point ", "Only the first line of the paste is in the field.")
	if g.keys(`<Esc>`); g.box() != "" {
		t.Errorf("the prompt box has %q", g.box())
	}
}

// Words longer than the field scroll in it, with the cursor in sight.
func TestFindBarLongWords(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`<Ctrl+F> "a line that is much longer than the field is wide 日本語 end"`)
	g.viewHas("日本語 end", "no match")
	bar := g.scr.Line(19)
	if _, col := g.scr.Cursor(); !strings.HasSuffix(bar[:strings.Index(bar, "no match")], " ") || col > text.Width(bar[:strings.Index(bar, "no match")]) {
		t.Errorf("the cursor is at column %d of %q", col, bar)
	}
	g.keys(`<Home>`)
	g.viewHas("find: a line that is much")
	if _, col := g.scr.Cursor(); col != 6 {
		t.Errorf("after Home the cursor is at column %d", col)
	}
	g.keys(`<End>`)
	g.viewHas("日本語 end")
}

// With colour a match is pink and underlined, and the one the view is at
// stands out reversed; the words beside them keep their own colours.
func TestFindBarColours(t *testing.T) {
	g := findRig(t, 134, 20, text.TrueColor)
	g.keys(`<Ctrl+F> "save point" <Up> <Up> <Up> <Up>`).at("3 of 7", "The save point is kept")
	pink := g.s.th.Palette.Pink
	var now, others int
	cols, rows := g.scr.Size()
	for row := range rows - 1 {
		for col := range cols {
			a := g.scr.Cell(row, col).Attr
			if fmt.Sprint(a.FG) != fmt.Sprint(vtestColor(t, pink)) {
				continue
			}
			switch {
			case a.Reverse:
				now++
			case a.Underline:
				others++
			}
		}
	}
	if want := len("save point"); now != want || others < 2*want {
		t.Errorf("%d cells are drawn as the match the view is at, and %d as others:\n%s", now, others, g.screenText())
	}
}

// vtestColor is c as the emulated terminal keeps it.
func vtestColor(t *testing.T, c text.Color) vtest.Color {
	t.Helper()
	scr := vtest.New(2, 1)
	scr.WriteString(text.Style{}.In(text.TrueColor).Fg(c).Render("x"))
	return scr.Cell(0, 0).Attr.FG
}

// The person's own keys: a key they bound to app:find opens the bar, one they
// took away does not, and what is typed in the field is typed, whatever its
// letters are bound to.
func TestFindBarOwnKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keybindings.json")
	if err := os.WriteFile(path, []byte(`{"bindings": [
		{"context": "Global", "bindings": {"ctrl+f": null, "alt+f": "app:find"}},
		{"context": "Transcript", "bindings": {"a": "transcript:exit", "ctrl+x": "transcript:exit"}}
	]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	g := findRig(t, 134, 20, text.NoColor, func(c *controls) { c.info.Keybindings = path })
	if g.keys(`<Ctrl+F>`); g.s.view != nil {
		t.Fatal("Ctrl+F opened the bar after it was taken away")
	}
	g.keys(`<Alt+F> "save"`).at("8 of 8", "save")
	g.keys(`<Ctrl+X>`)
	if g.s.view != nil {
		t.Error("the person's own key to leave did not close the bar")
	}
}

// A long search goes on in parts, so that keys are answered meanwhile: what
// was searched so far is counted, and the loop comes back at once.
func TestFindBarSearchesInParts(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	entries := longChat(60)
	g.c.mu.Lock()
	g.c.trans = entries
	g.c.mu.Unlock()
	// (A clock that goes on by a millisecond whenever it is looked at.)
	clock := g.s.now
	g.s.now = func() time.Time { g.now = g.now.Add(time.Millisecond); return clock() }
	g.keys(`<Ctrl+F> "internal/ui/file.go:77"`)
	f := g.s.view.find
	if !f.pending || !g.s.findPending() {
		t.Fatal("the search was done in one go")
	}
	if f.at == nil {
		t.Fatal("the newest match was not found first")
	}
	g.viewHas("+")
	if at := g.s.wake(); at.IsZero() || at.After(g.now) {
		t.Errorf("the loop comes back at %v, not at once (%v)", at, g.now)
	}
	parts := 0
	for ; f.pending && parts < 1000; parts++ {
		g.s.tick()
	}
	g.frame()
	if parts < 2 {
		t.Errorf("the search went on for %d parts", parts)
	}
	g.at("60 of 60", "internal/ui/file.go:77:")
}

// Every letter is searched for from where the typing began: a slip that found
// something far away does not stay there. From a match gone to with a key the
// words go on from that match, and after scrolling from what the screen shows.
func TestFindBarSearchesFromWhereTypingBegan(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`<Ctrl+F> "grep"`).at("1 of 1", "grep -rn 'save point' src")
	g.keys(`<Ctrl+W> "save"`).at("8 of 8", "The last save point is the newest.")
	g.keys(`<Up> <Up> <Up>`).at("5 of 8", "src/file.go:5: a save point")
	g.keys(`" point"`).at("5 of 7", "src/file.go:5: a save point")
	g.keys(`<Ctrl+U> "item 9"`).at("1 of 1", "item 9")
	g.keys(`<Ctrl+U> "save point"`).at("5 of 7", "src/file.go:5: a save point")
	for range 5 {
		g.keys(`<PageDown>`)
	}
	g.keys(`<Backspace>`).at("7 of 7", "The last save point is the newest.")
	for range 40 {
		g.mouse(term.MouseWheelUp, 5, 5)
	}
	g.keys(`<Backspace>`).at("5 of 7", "src/file.go:5: a save point")
}

// Keys and a click that come before the bar is drawn again: the click is in
// the words that are in the field now, not in the longer ones that were drawn.
// (It ended gnosh: the review of this bar.)
func TestFindBarClickBeforeTheNextDraw(t *testing.T) {
	for _, key := range []term.Key{{Code: term.KeyRune, Rune: 'u', Mod: term.ModCtrl}, {Code: term.KeyRune, Rune: 'w', Mod: term.ModCtrl}} {
		g := findRig(t, 134, 20, text.NoColor)
		g.keys(`<Ctrl+F> "one aVeryLongWordThatIsLongerThanTheFieldOfTheBarIsWide"`)
		if g.s.view.find.lead == 0 {
			t.Fatal("the words fit in the field")
		}
		g.s.input(key)
		g.s.input(term.Mouse{Action: term.MousePress, Button: 1, Col: 12, Row: 20})
		g.frame()
		g.keys(`"x"`)
		if got := g.s.view.find.box.Text(); got != "x" && got != "one x" {
			t.Errorf("after %v and a click the field has %q", key, got)
		}
	}
}

// A question that comes while the person types into the bar, or reads a view:
// the keys on their way were for that, and neither answer it nor go into the
// prompt box, where the Enter among them sent a half-written prompt.
func TestAQuestionTakesNoKeysOfTheViewItCloses(t *testing.T) {
	for _, view := range []string{`<Ctrl+F> "save po"`, `<Ctrl+Q>`, `<Ctrl+O>`} {
		g := findRig(t, 134, 20, text.NoColor)
		g.keys(`"go" <Enter>`).start()
		sent := len(g.c.sent())
		g.keys(`"half a prompt"`).keys(view)
		g.ev(&agent.QuestionEvent{Question: permission("p1")})
		if g.s.view != nil || g.s.q == nil {
			t.Fatalf("%s: the question did not take the view's place", view)
		}
		g.keys(`"int" <Enter>`).wait(300 * time.Millisecond).keys(`<Enter>`)
		if g.box() != "half a prompt" || len(g.c.sent()) != sent || len(g.c.answers) > 0 {
			t.Errorf("%s: the box has %q, %d prompts were sent and the answers are %v", view, g.box(), len(g.c.sent())-sent, g.c.answers)
		}
		// A pause, and the question has the keys.
		g.wait(2 * time.Second).keys(`<Enter>`)
		if len(g.c.answers) != 1 {
			t.Errorf("%s: after a pause the answers are %v", view, g.c.answers)
		}
	}
	// One that gnosh puts by itself waits for another time.
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`<Ctrl+F> "save"`)
	g.ev(&agent.QuestionEvent{Question: release("u1", g.now.Add(time.Minute))})
	if g.s.view == nil || g.s.q != nil || len(g.c.answers) != 1 || g.c.answers[0].ans.Choice != app.NotPut {
		t.Errorf("the question of a release closed the bar: %v", g.c.answers)
	}
}

// The newest match is in the last row, and the terminal gets another size: the
// match is on the screen all the same.
func TestFindBarResizedAtTheEnd(t *testing.T) {
	for _, words := range []string{"needle one", "needle two", "needle three"} {
		for _, size := range [][2]int{{120, 40}, {100, 40}, {70, 40}, {70, 20}, {134, 12}, {30, 14}, {200, 60}} {
			g := findRig(t, 134, 40, text.NoColor)
			para := strings.Repeat("The server keeps what it read of the conversation, so that the next request reads only what is new to it. ", 5)
			g.more(app.TranscriptEntry{Kind: "reply", Model: "m", Message: core.AssistantText(
				para + "\n\nThe needle one.\n\n" + para + "\n\n" + para + "\n\nThe needle two.\n\n" + para + "\n\nThe needle three.")})
			g.keys(`<Ctrl+F> "`+words+`"`).at("1 of 1", words)
			g.resize(size[0], size[1])
			g.viewHas("1 of 1")
			if got := strings.Join(g.drawnAs(reversedCell), " "); got != words {
				t.Errorf("%s: at %d by %d the match is shown as %q:\n%s", words, size[0], size[1], got, g.screenText())
			}
		}
	}
}

// Calls that run beside each other: their results come one by one, over what
// was found and under it, and it stays the match the view is at, on the same
// row of the screen.
func TestFindBarWhileResultsCome(t *testing.T) {
	g := findRig(t, 134, 30, text.NoColor)
	var calls []core.Block
	for i, name := range []string{"find", "keys", "view", "last"} {
		calls = append(calls, core.ToolUse(fmt.Sprintf("c%d", i), "Bash", json.RawMessage(fmt.Sprintf(`{"command":"wc -l internal/ui/%s.go"}`, name))))
	}
	at := time.Date(2026, 12, 22, 14, 5, 0, 0, time.Local)
	g.more(app.TranscriptEntry{Kind: "reply", Time: at, Model: "m", Message: core.Message{Role: core.RoleAssistant, Blocks: calls}})
	g.keys(`<Ctrl+F> "internal/ui" <Up>`).at("3 of 4", "internal/ui/view.go")
	row := g.rowOf(`      "command": "wc -l internal/ui/view.go"`)
	result := func(i int) app.TranscriptEntry {
		return app.TranscriptEntry{Kind: "results", Time: at, Message: core.Message{Role: core.RoleUser, Blocks: []core.Block{
			core.ToolResultBlock(fmt.Sprintf("c%d", i), core.ToolResult{Content: []core.Block{core.Text("one\ntwo\nthree")}}),
		}}}
	}
	for _, come := range [][]int{{0}, {3, 1}, {2}} {
		var entries []app.TranscriptEntry
		for _, i := range come {
			entries = append(entries, result(i))
		}
		g.more(entries...).at("3 of 4", "internal/ui/view.go")
		if now := g.rowOf(`      "command": "wc -l internal/ui/view.go"`); now != row {
			t.Errorf("after the results %v the match went from row %d to %d", come, row, now)
		}
	}
	g.keys(`<Up>`).at("2 of 4", "internal/ui/keys.go")
}

// A conversation shorter than the screen that outgrows it goes on under what
// was found.
func TestFindBarOutgrown(t *testing.T) {
	for _, words := range []string{`"save point"`, ``} {
		g := newRig(t, 134, 20, text.NoColor)
		g.free = true
		g.c.mu.Lock()
		g.c.trans = findChat()[:1]
		g.c.mu.Unlock()
		g.keys(`<Ctrl+F> ` + words)
		g.more(findChat()[1:3]...)
		g.viewHas("> where is the save point kept?", "more rows below")
		if words != "" {
			g.viewHas("1 of 6")
			if now := g.drawnAs(reversedCell); !slices.Equal(now, []string{"save point"}) {
				t.Errorf("marked is %q", now)
			}
		}
	}
}

// Esc with a key typed straight after it reaches gnosh as that key with Alt,
// in a tmux that waits to tell them apart: the bar goes, no tick is turned,
// and the key is typed where it goes next.
func TestFindBarEscAndTypingOn(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`"go" <Enter>`).start()
	g.keys(`<Ctrl+F> "save point" <Alt+t> "hanks"`)
	if g.s.view != nil || g.box() != "thanks" {
		t.Fatalf("Esc and \"thanks\": the view is open %v, the box has %q", g.s.view != nil, g.box())
	}
	if g.s.found.opt != (findOptions{}) {
		t.Errorf("a tick was turned: %+v", g.s.found.opt)
	}
	// Esc twice as fast closes the bar, and does not stop the turn as well.
	stops := g.c.stops
	g.keys(`<Ctrl+F>`)
	g.s.input(term.Key{Code: term.KeyEscape, Mod: term.ModAlt})
	g.frame()
	if g.s.view != nil || g.c.stops != stops {
		t.Errorf("Esc Esc: the view is open %v, and the turn was stopped %d times", g.s.view != nil, g.c.stops-stops)
	}
	// In the transcript the key is the transcript's.
	g.keys(`<Ctrl+O> <Ctrl+F> <Alt+q>`)
	if g.s.view != nil {
		t.Error("Esc and q did not close the bar and the transcript")
	}
}

// The words of a call's input, whole: a line of a file it writes begins after
// a \n, whose n is no part of the first word.
func TestFindBarWholeWordsOfAFile(t *testing.T) {
	g := findRig(t, 134, 30, text.NoColor)
	input, err := json.Marshal(map[string]string{"content": "package main\n\nfunc main() {\n\treturn\n}\n", "file_path": "main.go"})
	if err != nil {
		t.Fatal(err)
	}
	g.more(app.TranscriptEntry{Kind: "reply", Model: "m", Message: core.Message{Role: core.RoleAssistant, Blocks: []core.Block{core.ToolUse("w1", "Write", input)}}})
	g.keys(`<Ctrl+F>`).press("whole word")
	for _, word := range []string{"func", "return", "package"} {
		g.keys(`<Ctrl+U> "`+word+`"`).at("1 of 1", word)
	}
	g.keys(`<Ctrl+U> "unc"`)
	g.viewHas("no match")
}

// The answer that is arriving is in the view as it is in the chat, is found,
// and is the same match when the reply is whole.
func TestFindBarInTheAnswerThatArrives(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`"go" <Enter>`).start()
	g.ev(thought("Where is it?"), said("The **needle** is in the haystack.\n\nAnd more"))
	g.keys(`<Ctrl+F> "needle is"`).at("1 of 1", "The needle is in the haystack.")
	g.viewHas("─ now ─", "~ Where is it?")
	g.ev(said(" is on its way: a needle is small."))
	g.wait(viewEvery).at("1 of 2", "The needle is in the haystack.")
	// (More of a thought comes over it.)
	row := g.rowOf("The needle is in the haystack.")
	g.ev(thought("\nHere it was.\n\nAnd there."))
	g.wait(viewEvery).at("1 of 2", "The needle is in the haystack.")
	if now := g.rowOf("The needle is in the haystack."); now != row {
		t.Errorf("the match went from row %d to %d:\n%s", row, now, g.screenText())
	}
	reply := app.TranscriptEntry{Kind: "reply", Model: "m", Message: core.Message{Role: core.RoleAssistant, Blocks: []core.Block{
		{Type: core.BlockThinking, Text: "Where is it?\nHere it was.\n\nAnd there."},
		core.Text("The **needle** is in the haystack.\n\nAnd more is on its way: a needle is small."),
	}}}
	// (The file has it a moment before the reply is known to be over.)
	g.more(reply)
	g.ev(replyEnd(core.StopEndTurn))
	g.wait(viewEvery).at("1 of 2", "The needle is in the haystack.")
	g.keys(`<Down>`).at("2 of 2", "a needle is small.")
	if strings.Contains(g.screenText(), "─ now ─") {
		t.Errorf("the reply is over, and still shown as arriving:\n%s", g.screenText())
	}
}

// The same words typed or pasted over the chosen ones are a search like any.
func TestFindBarTheSameWordsAgain(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.keys(`<Ctrl+F> "g" <Esc> <Ctrl+F>`)
	g.viewHas(" found")
	g.keys(`"g"`)
	if g.s.view.find.at == nil {
		t.Errorf("the same letter again went to no match:\n%s", g.screenText())
	}
	g.keys(`<Ctrl+U> "save point" <Up> <Esc> <Ctrl+F> <Paste "save point">`).at("7 of 7", "The last save point is the newest.")
}

// Enter while the search goes on waits for it, and does not hold the keys up
// until all is searched: the view goes there when the search has come to it.
func TestFindBarStepsWhileItSearches(t *testing.T) {
	g := findRig(t, 134, 20, text.NoColor)
	g.c.mu.Lock()
	g.c.trans = longChat(60)
	g.c.mu.Unlock()
	clock := g.s.now
	looks := 0
	g.s.now = func() time.Time { looks++; g.now = g.now.Add(time.Millisecond); return clock() }
	g.keys(`<Ctrl+F>`).press("regex")
	g.keys(`"internal/ui/file\\.go:77"`)
	f := g.s.view.find
	searched := func() (n int) {
		for i := range g.s.view.passageCount() {
			if g.s.view.passageAt(i).search == f.search {
				n++
			}
		}
		return n
	}
	if !f.pending {
		t.Fatal("the search was done in one go")
	}
	before := searched()
	for range 40 {
		g.s.findStep(-1)
	}
	if now := searched(); now != before {
		t.Errorf("40 keys had %d more passages searched at once", now-before)
	}
	for range 1000 {
		if g.s.tick(); !f.pending {
			break
		}
	}
	g.frame()
	g.at("20 of 60", "internal/ui/file.go:77:")
	// For words that are nowhere it ends, too.
	g.keys(`<Ctrl+U> "nowhere to be found" <Enter> <Down>`)
	for range 1000 {
		if g.s.tick(); !f.pending {
			break
		}
	}
	if g.frame(); f.steps != 0 || f.at != nil {
		t.Errorf("with no match %d steps are left to go", f.steps)
	}
	g.viewHas("no match")
}

// Whatever row is at the top of the transcript, the first words on the screen
// stay where they are while the results of calls above and among them come.
func TestTranscriptStaysWhileResultsCome(t *testing.T) {
	at := time.Date(2026, 12, 22, 14, 5, 0, 0, time.Local)
	var calls []core.Block
	for i := range 3 {
		calls = append(calls, core.ToolUse(fmt.Sprintf("c%d", i), "Bash", json.RawMessage(fmt.Sprintf(`{"command":"wc -l %d.go"}`, i))))
	}
	for _, keys := range []string{`<Ctrl+O>`, `<Ctrl+F> "zzz"`} {
		for top := 0; ; top++ {
			g := findRig(t, 134, 16, text.NoColor)
			g.c.trans = append(g.c.trans, app.TranscriptEntry{Kind: "reply", Time: at, Model: "m", Message: core.Message{Role: core.RoleAssistant, Blocks: calls}})
			for i := range 20 {
				g.c.trans = append(g.c.trans, app.TranscriptEntry{Kind: "prompt", Time: at, Message: core.UserText(fmt.Sprintf("and then %d?", i))})
			}
			g.keys(keys)
			v := g.s.view
			rowWith := func(words string) int {
				return slices.IndexFunc(v.base, func(l string) bool { return strings.Contains(l, words) })
			}
			row := rowWith("wc -l 0.go") - 6 + top
			if v.p.ScrollTo(row); v.p.Top() != row || row >= rowWith("and then 2?") {
				if top < 15 {
					t.Fatalf("%s: only %d rows were tried", keys, top)
				}
				break
			}
			first := slices.IndexFunc(g.scr.Lines(), func(l string) bool { return strings.TrimSpace(l) != "" })
			words := g.scr.Line(first)
			for i := range calls {
				g.more(app.TranscriptEntry{Kind: "results", Time: at, Message: core.Message{Role: core.RoleUser, Blocks: []core.Block{
					core.ToolResultBlock(fmt.Sprintf("c%d", i), core.ToolResult{Content: []core.Block{core.Text("one\ntwo\nthree")}}),
				}}})
				if now := g.scr.Line(first); now != words {
					t.Fatalf("%s, with row %d at the top: after result %d row %d of the screen went from %q to %q", keys, top, i, first, words, now)
				}
			}
		}
	}
}
