//go:build unix

package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// look keeps what the terminal shows, with its colours, in the folder
// GNOSH_SHOTS names, for a person to look at.
func (f *farTerminal) look(name string) {
	if dir := os.Getenv("GNOSH_SHOTS"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, name+".ans"), []byte(f.outer("capture-pane", "-e", "-p", "-t", "o")+"\n"), 0o644); err != nil {
			f.p.t.Error(err)
		}
	}
}

// press clicks on words of the terminal's last rows, as a hand does: the
// button is held for a moment.
func (f *farTerminal) press(words string) {
	f.p.t.Helper()
	lines := strings.Split(f.shown(), "\n")
	for row := len(lines) - 1; row >= 0; row-- {
		if i := strings.Index(lines[row], words); i >= 0 {
			col := text.Width(lines[row][:i]) + 1
			f.mouse(0, col, row+1, "M")
			time.Sleep(90 * time.Millisecond)
			f.mouse(0, col, row+1, "m")
			return
		}
	}
	f.p.t.Fatalf("no %q to click on the terminal:\n%s", words, f.shown())
}

// TestFindBarAtWorkInTmux searches a session that goes on working, in a tmux
// with the mouse on, through a terminal that came over ssh, and at the speed
// of a hand (item 492): what is found stays under the person's eyes while the
// session writes, the ticks take keys and clicks, a drag copies, and Esc goes
// back to the chat. It runs only with GNOSH_UI_TMUX=1, on a machine with
// tmux.
func TestFindBarAtWorkInTmux(t *testing.T) {
	ps := startPanes(t)
	var work []apptest.Reply
	for i := 1; i < 400; i++ {
		say := fmt.Sprintf("Working on step %d now.", i)
		if i%3 == 0 {
			say += "\n\nThe save point is where it was, and the next part is under way."
		}
		work = append(work, apptest.Reply{Thinking: fmt.Sprintf("Step %d is next: the save point has to be read again before it.", i), Text: say,
			Calls: []apptest.Call{{ID: fmt.Sprintf("b%d", i), Name: "Bash",
				Args: fmt.Sprintf(`{"command":"seq %d %d; sleep 0.3","description":"step %d"}`, i*100, i*100+30, i)}}})
	}
	w := apptest.NewWorld(t, work...)
	const cols, rows = 134, 40
	f := ps.seenFrom(w, cols, rows, "COLORTERM=truecolor")
	p := f.p
	f.sees("at the start", "idle", "Ctrl+F find")
	f.send("please do the work", "Enter")
	f.sees("at work", "Working on step 8 now.")
	f.look("1-chat")

	f.send("half a prompt")
	f.send("", "C-f")
	f.sees("after Ctrl+F", "find: ", "[ ] match case", "[x] thoughts")
	if got := p.says("#{pane_in_mode} #{alternate_on} #{mouse_any_flag}"); got != "0 1 1" {
		t.Fatalf("after Ctrl+F tmux says in_mode, alternate_on, mouse_any_flag = %s, want 0 1 1", got)
	}
	f.send("step 5 now")
	f.sees("after typing", "1 of 1", "Working on step 5 now.")
	row := f.rowOf("Working on step 5 now.")
	before := len(w.Model.Requests())
	f.look("2-found")
	// A drag over what was found, with the bar open.
	f.drag(row, 1, len("Working on step 5"))
	p.until("the drag's text is on the terminal's clipboard", func() bool { return f.clipboard() == "Working on step 5" })
	f.sees("after the drag", "Copied what you marked: 17 characters.", "find: step 5 now")

	// Other words, over the first ones: every reply has them, more come all
	// the time, and the view stays where it is.
	f.send("", "C-f")
	f.send("save point")
	f.sees("after other words", "find: save point", " of ")
	for range 3 {
		f.send("", "Up")
		time.Sleep(150 * time.Millisecond)
	}
	f.look("3-many")
	at := func() (n, of int) {
		lines := strings.Split(f.shown(), "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			if _, rest, ok := strings.Cut(lines[i], "find: save point"); ok {
				fmt.Sscanf(strings.TrimSpace(rest), "%d of %d", &n, &of)
				return n, of
			}
		}
		return 0, 0
	}
	page := func() string {
		lines := strings.Split(f.shown(), "\n")
		return strings.Join(lines[:min(len(lines), rows-4)], "\n")
	}
	n, of := at()
	was := page()
	p.until("the session wrote more to be found", func() bool { _, now := at(); return now > of+3 })
	if now, _ := at(); now != n {
		t.Errorf("the view was at match %d, and is at %d after the session worked on", n, now)
	}
	if got := page(); got != was {
		t.Errorf("the page moved while the session worked:\n%s\n\nand now\n%s", was, got)
	}
	if now := len(w.Model.Requests()); now < before+3 {
		t.Errorf("the session hardly worked meanwhile: %d requests, and %d before", now, before)
	}

	// The ticks, by a click and by the keys.
	f.press("[x] thoughts")
	f.sees("after a click", "[ ] thoughts  ")
	f.look("4-no-thoughts")
	f.send("", "Tab")
	f.send(" ")
	f.sees("after Tab and Space", "[x] match case")
	f.press("[ ] thoughts")
	f.sees("after a click", "[x] thoughts")
	f.press("↓ next")
	f.press("[ ] regex")
	f.send("", "C-f")
	f.send(`step 1?[0-9] now\.$`)
	f.sees("with a regular expression", "[x] regex", " of ")
	f.look("5-regex")
	f.send("", "C-u")
	f.send("(step")
	f.sees("with half an expression", "not a regex")
	f.look("6-not-a-regex")

	// Smaller, as when tmux splits the window, and back.
	f.outer("resize-window", "-t", "o", "-x", "70", "-y", "30")
	f.sees("in a smaller terminal", "[x] tools", "find: (step")
	f.look("7-narrow")
	f.outer("resize-window", "-t", "o", "-x", fmt.Sprint(cols), "-y", fmt.Sprint(rows))

	f.send("", "Escape")
	f.sees("after Esc", "half a prompt")
	if got := p.says("#{pane_in_mode} #{alternate_on}"); got != "0 0" {
		t.Errorf("after Esc tmux says in_mode, alternate_on = %s, want 0 0", got)
	}
	f.send(" and its end")
	f.sees("typing on", "half a prompt and its end")
	f.look("8-back")
	if h := p.screen(); strings.Contains(h, "find: ") || !strings.Contains(h, "Working on step 5 now.") {
		t.Errorf("the scrollback has the bar in it, or lacks what the session wrote:\n%s", h)
	}
}
