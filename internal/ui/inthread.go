package ui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/markdown"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// From the answers view to the same place in the conversation itself
// (Jae, 13 December 2026, of the answers view: "i should be able to scroll
// to that part of the thread"; 17 December 2026, of gnosh 1.7.0: "i still
// can't copy paste or jump to location from ctrl-q in gnosh"). Enter, and t
// as before, go to the line the view is at, and a click on a line that
// heads a prompt or an answer goes to that prompt or answer.
//
// Where gnosh runs in tmux, the conversation is in tmux's history: the view
// closes and tmux's copy mode opens with the place under its first row,
// where scrolling, selecting and copying are tmux's. What the place is
// comes from the conversation (which prompt, which of the model's texts
// after it, how far into that text), and where it is from the rows tmux
// keeps. Before this (spec/DECISIONS.md item 452) t went to the model's last
// words to the prompt: with the session at work those are its newest, at
// the end of the thread, so that t seemed to do nothing.

// muxPane is the pane of the terminal multiplexer gnosh runs in (tmux).
// It keeps the conversation's rows as gnosh drew them, and shows them
// scrolled back in its own copy mode.
type muxPane interface {
	// jump shows the pane in its copy mode at the row pick chooses, with
	// note on the multiplexer's status line. pick is given every row the
	// pane keeps, the oldest first and the rows of its screen last, and
	// returns -1 when the place is not among them: then the pane is left as
	// it was, and found is false.
	jump(pick func(rows []string) int, note string) (found bool, err error)
	// id is the pane's own name in the multiplexer (tmux's %N).
	id() string
	// split opens a pane rows tall above this one, as wide, which runs argv,
	// and leaves the keys with this one; it returns the new pane's id. kill
	// closes a pane, and alive says whether it is still there (sidepane.go).
	split(rows int, argv []string) (id string, err error)
	kill(id string) error
	alive(id string) bool
	// mark sets an option of this pane's to value ("" takes it away), and
	// marked is what it is set to, "" for nothing.
	mark(name, value string) error
	marked(name string) string
	// mouse reports whether the multiplexer takes the mouse: only then does a
	// click reach a pane that does not have the keys (sidecard.go).
	mouse() bool
	// thoughtClicks has a click on the link of a thought gnosh keeps open
	// the thought in a popup of the multiplexer's, which runs exe
	// --thought, framed in border's colour, and reports whether such a
	// click reaches the popup (thought.go).
	thoughtClicks(exe, border string) bool
}

// jumpNote is what tmux's status line says once the conversation itself
// is shown at the place the person went to.
const jumpNote = "Here it is in the thread: scroll and select as usual. q goes back to gnosh."

// toThread leaves the answers view for the conversation itself, at the
// place row of the view shows. Outside tmux gnosh cannot scroll the
// terminal, and when the place has left tmux's history there is nothing to
// scroll to: then the whole transcript is shown at the same prompt, which
// is the conversation with nothing left out, and it says why.
func (s *session) toThread(row int) {
	tr, ok := s.c.(transcriber)
	v := s.view
	if v == nil || !ok {
		return
	}
	spot, off, ok := v.where(row)
	if !ok {
		return
	}
	s.pointAt(row)
	if s.host.mux() == nil || v.panel {
		s.switchView(false)
		s.flash("gnosh cannot scroll this terminal for you: this is the whole conversation at that prompt.")
		return
	}
	line := ""
	if row < len(v.base) {
		line = text.Strip(v.base[row])
	}
	entries := tr.Transcript()
	s.closeView()
	// (The conversation is drawn again first: tmux reads its rows.)
	s.frame()
	if s.jumpTo(entries, spot, off, line) {
		return
	}
	s.openViewAs(false, nil)
	s.viewTo(spot.entry)
	s.flash("tmux's history no longer holds that place: this is the whole conversation.")
}

// jumpTo has the multiplexer show the conversation at a place of the
// answers view: off rows into the part spot names, the row there reading
// line. It reports whether the place was found.
func (s *session) jumpTo(entries []app.TranscriptEntry, spot pageSpot, off int, line string) bool {
	mp := s.host.mux()
	if mp == nil {
		return false
	}
	asks := answerAsks(entries)
	nth := -1
	typed := make([]string, len(asks))
	for i, a := range asks {
		if a.at == spot.entry {
			nth = i
		}
		if texts := blockTexts(entries[a.at].Message); len(texts) > 0 {
			typed[i] = texts[0]
		}
	}
	if nth < 0 {
		return false
	}
	found, err := mp.jump(func(rows []string) int {
		// The live region's rows, at the bottom, are not the conversation.
		rows = rows[:max(len(rows)-s.liveHeight, 0)]
		at := promptRows(rows, s.th.PromptMark, typed)
		if at[nth] < 0 {
			return -1
		}
		end := len(rows)
		for _, next := range at[nth+1:] {
			if next >= 0 {
				end = next
				break
			}
		}
		return s.placeInThread(rows[:end], at[nth], asks[nth], spot.text, off, line)
	}, jumpNote)
	return err == nil && found
}

// placeInThread is the row of the conversation that shows a place of the
// answers view: off rows into the model's nth text after the prompt drawn
// at row from, reading line there; or the prompt itself, for nth below 0.
// The texts are found in their order, each below the one before it, so
// that one the model wrote twice is found at its own place. Where the
// text cannot be found, the nearest one before it is the place.
func (s *session) placeInThread(rows []string, from int, a answerAsk, nth, off int, line string) int {
	if nth < 0 {
		return from
	}
	// (By what each row begins with, so that a text that is not there costs
	// no look through all of them: /focus draws few of a turn's texts.)
	begins := map[string][]int{}
	for i := from + 1; i < len(rows); i++ {
		if k := rowKey(rows[i]); k != "" {
			begins[k] = append(begins[k], i)
		}
	}
	at, n := from, 0
	found := false
	for _, t := range a.turns {
		for _, w := range t.words {
			if n > nth {
				break
			}
			places := begins[rowKey(s.firstRow(w))]
			i, _ := slices.BinarySearch(places, at+1)
			if found = i < len(places); found {
				at = places[i]
			}
			n++
		}
	}
	if !found || off <= 0 || rowKey(line) == "" {
		return at
	}
	// The same row of the text, where the thread has it as the view does: it
	// may stand a few rows off, for a window that had another width then.
	best, by := at, 0
	for i := at + 1; i < min(at+2*off+50, len(rows)); i++ {
		d := max(i-at-off, at+off-i)
		if rowKey(rows[i]) == rowKey(line) && (best == at || d < by) {
			best, by = i, d
		}
	}
	return best
}

// firstRow is the first row of words as gnosh draws them: their first line
// laid out as the answer is, without its look.
func (s *session) firstRow(words string) string {
	// (Their start is enough, and a long text is not laid out for it.)
	if len(words) > 4096 {
		words = strings.ToValidUTF8(words[:4096], "")
	}
	md := markdown.New(markdown.Options{Width: max(s.cols, 20), Profile: s.th.Profile, Theme: s.th.Markdown, Metrics: s.m})
	for _, l := range append(md.Write(words), md.Close()...) {
		if l = text.Strip(l); strings.TrimSpace(l) != "" {
			return l
		}
	}
	return ""
}

// squeeze is a row as rows are matched: its runs of blanks made one space,
// and none at either end.
func squeeze(row string) string { return strings.Join(strings.Fields(row), " ") }

// keyRunes is how much of a row's start is matched: enough to tell rows
// apart, little enough to fit on the first row however the terminal's
// width has changed since.
const keyRunes = 24

// rowKey is what a row is matched by: its first words, and whether it begins
// at the edge or is set in (a command's output is, the model's words are
// not). A row shorter than that is matched whole: "yes" is not "yes, but".
// It is "" for a blank row, which matches none.
func rowKey(row string) string {
	k := squeeze(row)
	if r := []rune(k); len(r) > keyRunes {
		k = string(r[:keyRunes])
	}
	if k != "" && strings.HasPrefix(row, " ") {
		return " " + k
	}
	return k
}

// recapHead is how the line starts under which a session that was taken up
// again shows its last prompt and answer once more (recap.go).
const recapHead = "Where this session left off"

// promptRows are the rows the person's prompts were drawn at, each -1 when
// it is not among rows. They are looked for from the last to the first,
// each above the one after it, so that a prompt typed twice ("continue") is
// found at its own place. The copy of the last prompt that a session taken
// up again shows is not its place, unless it is all there is.
func promptRows(rows []string, mark string, typed []string) []int {
	// Only the rows that begin with the prompt mark are looked at: a day's
	// history is fifty thousand rows.
	mark = strings.TrimSpace(mark)
	var marked []int
	recap := map[int]bool{}
	for i, r := range rows {
		if !strings.HasPrefix(r, mark) {
			continue
		}
		marked = append(marked, i)
		for j := i - 1; j >= max(i-3, 0); j-- {
			if strings.HasPrefix(rows[j], recapHead) {
				recap[i] = true
			}
		}
	}
	at := make([]int, len(typed))
	end := len(marked)
	for n := len(typed) - 1; n >= 0; n-- {
		at[n] = -1
		copied := -1
		for k := end - 1; k >= 0; k-- {
			if !isPrompt(rows[marked[k]:], mark, typed[n]) {
				continue
			}
			if recap[marked[k]] {
				if copied < 0 {
					copied = k
				}
				continue
			}
			at[n], end = marked[k], k
			break
		}
		if at[n] < 0 && copied >= 0 {
			at[n], end = marked[copied], copied
		}
	}
	return at
}

// isPrompt reports whether the prompt typed was drawn at the first of rows:
// the mark and the prompt's first words. A long paste was drawn folded
// ("[pasted 120 lines]"), so what stood before it is compared then, and the
// paste's size with the prompt's.
func isPrompt(rows []string, mark, typed string) bool {
	row := squeeze(strings.TrimPrefix(rows[0], mark))
	first, _ := firstLine(typed)
	first = squeeze(first)
	if rowKey(row) == rowKey(first) {
		return true
	}
	// A word too long for the row, such as an address, begins the next one,
	// which is set in as the rest of a prompt is.
	all := row
	for i := 1; i < len(rows) && len([]rune(all)) < keyRunes && strings.HasPrefix(rows[i], "  "); i++ {
		all = squeeze(all + " " + rows[i])
	}
	if typed := squeeze(safeLine(strings.ReplaceAll(typed, "\n", " "))); typed != "" && rowKey(all) == rowKey(typed) {
		return true
	}
	if before, rest, ok := strings.Cut(row, "[pasted "); ok {
		size, unit, _ := strings.Cut(rest, " ")
		if n, err := strconv.Atoi(size); err == nil {
			has := strings.Count(typed, "\n") + 1
			if strings.HasPrefix(unit, "character") {
				has = len([]rune(typed))
			}
			return n <= has && strings.HasPrefix(first, strings.TrimSpace(before))
		}
	}
	return false
}
