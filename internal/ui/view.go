package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/text"
	"github.com/gnosh-ai/gnosh/internal/ui/editor"
)

// The live region, from its first row to its last:
//
//	(a blank row)                      between the scrollback and what follows,
//	                                   but for the answer's own next rows
//	the part of the answer that may still change, or the end of the
//	  model's reasoning while that is folded
//	each call being written or run: its heading, and its last output,
//	or the last rows of its code until the output fills them
//	(a blank row)
//	what gnosh is doing or waiting for   one row, while it is busy; or when it
//	                                   goes on by itself, while it sits idle
//	the session's task list, unless Ctrl+T has put it out of sight
//	the prompts that wait for their turn
//	the question, when one is put; otherwise the prompt box
//	the status line                    one row
//	a short notice a key called for    for a few seconds; wrapped, three rows at most
//
// The rows a person types into, and the status line and notice that go
// with them, are the region's last rows, as Claude Code's input box is
// the last thing on its screen; the task list stands above them, under
// the row that says what gnosh is doing (Jae, 2026-11-21: "the todos
// should be above the prompt not below it"). The renderer keeps the
// region on the bottom rows of the screen from the first frame (Jae,
// 2026-11-22: "the text field is not fixed on bottom of screen").
//
// What is still being written, down to the calls in flight, goes on with
// the conversation: it stands right under the committed rows, and the
// blank rows that keep the region on the bottom of the screen go under
// it, above the row that says what gnosh is doing (the renderer's
// SetJoined). So the rows a folded thought gives up as it ends make no
// hole between an answer and the call after it (Jae, 2026-11-26: "too
// many blank spaces", of five blank rows there while the call ran). The
// rows of the answer that may still change go on with its rows in the
// scrollback when those are the last thing committed: the last row of a
// paragraph stays open until the paragraph or the reply ends, which takes
// as long as the model takes to write a call after it. They stand right
// under the committed rows then, with no blank row between them: a
// paragraph is never seen in two pieces (Jae, 2026-11-26: "green text has
// newlines where it shouldn't", of "...flatter a bad", a blank row, and
// "lemma, though, ...").
//
// It is kept small: everything above the row that says what gnosh is
// doing is cut from its top when the region would grow past its bound,
// because those rows are the ones that reach the scrollback anyway once
// they are final. The rows a person types into are never cut.

// The most rows the parts of the live region take.
const (
	maxQueueRows = 4  // prompts that wait, with the row that names the key
	maxTaskRows  = 8  // the task list
	maxHintRows  = 3  // a short notice a key called for, wrapped
	maxBoxRows   = 10 // the prompt box's text
	lockedRows   = 2  // the prompt box's text while a question has the keys
	liveCap      = 60 // the whole region, however tall the terminal
)

// liveBound is the most rows the live region takes in a terminal of rows
// rows: one row less than the terminal has, so that the last line of the
// scrollback stays on screen, and never more than liveCap.
func liveBound(rows int) int {
	return max(min(rows-1, liveCap), 1)
}

// compose lays the live region out for the terminal's width, and says
// where the cursor is: on row row of lines at cell col, or row -1 when it
// is hidden. joined is how many of the first lines go on with the rows
// committed last (the renderer's SetJoined).
func (s *session) compose() (lines []string, row, col, joined int) {
	w, bound := s.cols, liveBound(s.rows)
	now := s.now()

	// The rows are shared out in the order they matter when there are
	// few: the rows the keys go to, the status line, the line that says
	// what gnosh is doing, the short notice; then what waits, and last
	// what is still being written.
	need := 1
	if s.q != nil {
		need = min(3, bound)
	}
	left := bound - need
	take := func(want bool) bool {
		if want && left > 0 {
			left--
			return true
		}
		return false
	}
	act := ""
	var status, hint []string
	if len(s.custom) == 0 {
		if take(true) {
			status = []string{s.statusLine(w)}
		}
	} else {
		for _, l := range s.customLines(w) {
			if !take(true) {
				break
			}
			status = append(status, l)
		}
	}
	if a := s.activityLine(w, now); take(a != "") {
		act = a
	}
	for _, h := range s.hintLines(w, now) {
		if !take(true) {
			break
		}
		hint = append(hint, h)
	}
	room := need + left

	// The question or the prompt box: what the keys go to.
	var mid []string
	midRow, midCol := -1, 0
	s.lock()
	if q := s.q; q != nil {
		// A draft stays in sight under the question: whole while keys
		// still go to it, and as a reminder afterwards, where there are
		// rows for it. An empty box is not drawn at all, so that the
		// question does not jump when it takes the keys.
		box := editor.View{CursorRow: -1}
		switch {
		case s.ed.IsEmpty():
		case q.guarded:
			s.ed.SetMaxHeight(max(min(maxBoxRows, (room-3)/3), 1))
			box = s.ed.Render(w)
		case room >= 3+lockedRows+2:
			s.ed.SetMaxHeight(lockedRows)
			box = s.ed.Render(w)
		}
		q.ui.SetMaxHeight(max(room-len(box.Lines), 3))
		v := q.ui.Render(w)
		mid = append(mid, v.Lines...)
		switch {
		case q.guarded && box.CursorRow >= 0:
			midRow, midCol = len(mid)+box.CursorRow, box.CursorCol
		case !q.guarded && v.CursorRow >= 0:
			midRow, midCol = v.CursorRow, v.CursorCol
		}
		mid = append(mid, box.Lines...)
	} else {
		s.ed.SetMaxHeight(max(min(maxBoxRows, room/2), 1))
		s.ed.SetPlaceholder(s.placeholder())
		v := s.ed.Render(w)
		mid, midRow, midCol = v.Lines, v.CursorRow, v.CursorCol
	}
	room -= len(mid)

	// The task list and the queue, as far as there is room. The list
	// unfolded (Ctrl+T) takes all the rows the queue leaves, and never
	// fewer than its own.
	var tasks, notes []string
	s.unfold = false
	if room > 0 {
		fold := min(room, maxTaskRows)
		open := max(room-len(s.queueLines(w, min(room, maxQueueRows))), fold)
		tasks, s.unfold = s.taskLines(w, fold, open)
		room -= len(tasks)
	}
	s.listRows = len(tasks)
	if s.treeFocus && len(tasks) == 0 {
		// (The list walked has no row here: its keys go back to the box
		// rather than to lines nobody sees.)
		s.leaveTree()
	}
	if room > 0 {
		notes = s.queueLines(w, min(room, maxQueueRows))
		room -= len(notes)
	}

	// What is still being written, in what room is left: its last rows
	// when it has more. A blank row goes above it when there is one to
	// spare, unless it begins with the answer's own next rows, and
	// another below it when there are two.
	var stream []string
	cut := false
	if room > 0 {
		stream, joined = s.streamLines(w)
		if len(stream) > room {
			stream = stream[len(stream)-room:]
			// Its first rows are cut: what is left no longer goes
			// on from the committed rows.
			joined, cut = 0, true
		}
	}
	spare := room - len(stream)
	gapAbove := spare >= 1 && s.last != blkNone && joined == 0
	gapBelow := len(stream) > 0 && (spare >= 2 || spare == 1 && !gapAbove)
	// All that is still being written goes on from the conversation: it
	// stands right under the committed rows, with the blank row above it
	// when there is one, and the blank rows that keep the region on the
	// bottom rows of the screen go under it, above what gnosh is doing.
	// Above it they made a hole between an answer and the call after it,
	// where a folded thought's rows had been, for as long as the call ran
	// (Jae, 26 November 2026: "too many blank spaces").
	if len(stream) > 0 && !cut {
		joined = len(stream)
		if gapAbove {
			joined++
		}
	}

	lines = make([]string, 0, bound)
	if gapAbove {
		lines = append(lines, "")
	}
	lines = append(lines, stream...)
	if gapBelow {
		lines = append(lines, "")
	}
	if act != "" {
		lines = append(lines, act)
	}
	lines = append(lines, tasks...)
	lines = append(lines, notes...)
	if midRow >= 0 {
		row, col = len(lines)+midRow, midCol
	} else {
		row = -1
	}
	lines = append(lines, mid...)
	lines = append(lines, status...)
	lines = append(lines, hint...)

	// The prompt box may have opened a list under itself that the
	// sharing out did not count on. The top goes then, as far as the row
	// with the cursor, and after that the bottom.
	if over := len(lines) - bound; over > 0 {
		if row >= 0 {
			over = min(over, row)
			row -= over
		}
		if over > 0 {
			joined = 0
		}
		lines = lines[over:]
		if len(lines) > bound {
			lines = lines[:bound]
			if row >= bound {
				row = bound - 1
			}
		}
	}
	for i, l := range lines {
		lines[i] = fit(s.m, l, w)
	}
	return lines, row, col, joined
}

// lock gives the keys to whoever has them: the prompt box is locked while
// a question takes them, and at no other time.
func (s *session) lock() {
	s.ed.SetLocked(s.q != nil && !s.q.guarded)
}

// placeholder is what an empty prompt box says.
func (s *session) placeholder() string {
	// Once a turn the person did not start has written under the answer
	// to their last prompt, the box names the key that shows that answer.
	answer := ""
	if s.buried {
		if k := s.keyHint("app:toggleAnswers", "Ctrl+Q"); k != "" {
			answer = k + " shows the answer to your last prompt"
		}
	}
	switch {
	case s.suggestion != "" && !s.busy:
		return s.suggestion + "  (Tab takes it)"
	case s.busy && len(s.personQueue()) > 0:
		return "Type to queue another prompt; Up takes the queue back"
	case s.busy && answer != "":
		if k := s.keyHint("chat:cancel", "Esc"); k != "" {
			return "Type to queue a prompt; " + answer + "; " + k + " stops the turn"
		}
		return "Type to queue a prompt; " + answer
	case s.busy:
		if k := s.keyHint("chat:cancel", "Esc"); k != "" {
			return "Type to queue a prompt; " + k + " stops the turn"
		}
		return "Type to queue a prompt"
	case s.failHint != "":
		return s.failHint
	case answer != "":
		return "Ask for something; " + answer
	}
	return "Ask for something, or ? for the keys"
}

// failHintFor is what the empty prompt box says after a turn failed in the
// way kind names (agent.TurnResult.ErrorKind): what to try next, as
// Claude Code 2.1.326 says it. The conversation keeps the prompt, so
// "go on" is all a second try needs.
func failHintFor(kind string) string {
	switch kind {
	case "rate_limit", "overloaded":
		return `The model's server is busy: wait a little, then send "go on" to try again`
	case "context_too_long":
		return `Too long for the model: /compact makes room, then send "go on"`
	case "authentication_failed":
		return "The model's server refused gnosh's key: /doctor says more, /model picks another model"
	case "invalid_request":
		return `The server refused the request: /rewind edits the prompt, /doctor says more, /model picks another`
	case "server_error":
		return `Send "go on" to try again; /doctor checks the model's server, /model picks another`
	}
	return `Send "go on" to try again; /debug looks into what went wrong`
}

// streamLines is what is still being written: the answer's lines that may
// change, the end of the reasoning while it is folded, and the calls in
// flight. joined is how many of its first rows go on with the answer's
// rows committed last: the open rows of a paragraph whose first rows are
// in the scrollback, which must stand right under them.
func (s *session) streamLines(width int) (out []string, joined int) {
	if s.focus && s.fold.calls > 0 {
		// (Above what is being written, where the scrollback will have it.)
		out = append(out, fit(s.m, s.foldLine(true), width))
	}
	rp := &s.reply
	if rp.thinking {
		words := rp.thinkRest
		if !s.detail {
			words = rp.think.String()
		}
		rows := s.thinkEnd(words, width)
		if !s.detail || !rp.thinkBegun {
			head := s.th.Thinking.Render(s.th.ThinkMark + " thinking")
			if !s.detail {
				// Folded, only its last rows show: say every time how
				// to have all of it.
				if h := s.transcriptHint(s.th.Sep, "shows all of it"); h != "" {
					head += s.th.Quiet.Render(h)
				}
			}
			out = append(out, fit(s.m, head, width))
		}
		out = append(out, rows...)
	}
	if rp.md != nil {
		live := rp.md.Live()
		if !rp.begun && len(live) > 0 && len(out) > 0 {
			out = append(out, "")
		}
		if len(out) == 0 && rp.begun && s.last == blkAnswer {
			// Its next lines are committed under those, with no
			// blank line (answer).
			joined = len(live)
		}
		out = append(out, live...)
	}
	if len(s.calls) > 0 && len(out) > 0 {
		out = append(out, "")
	}
	shown := s.calls
	const most = 4
	if len(shown) > most {
		shown = shown[len(shown)-most:]
		out = append(out, fit(s.m, s.th.Quiet.Render(count(len(s.calls)-most, "more call", "more calls")+" in flight"), width))
	}
	for _, c := range shown {
		out = append(out, s.liveRows(c)...)
	}
	return out, joined
}

// thinkLive is how many rows of reasoning show in the live region while
// it arrives folded.
const thinkLive = 4

// thinkRows lays reasoning out as rows: plain words, set in by two cells,
// in the style of reasoning. It is outside text and is made safe here.
func (s *session) thinkRows(words string, width int) []string {
	var rows []string
	for _, l := range safeLines(words) {
		if strings.TrimSpace(l) == "" {
			continue
		}
		rows = append(rows, wrap(s.m, s.th.Thinking.Render(l), width, "  ", "  ")...)
	}
	return rows
}

// thinkLine bounds what a frame lays out of a line of reasoning that does
// not end: such a line begins a new row after every thinkLine bytes of it,
// in the middle of a word or not.
const thinkLine = 1 << 14

// thinkEnd is the last rows of reasoning that is still arriving, at most
// thinkLive of them. Its lines are laid out from where they begin, the last
// one first: so the words stay where they are while more of them arrive,
// and only whole rows move, up. (Laid out from a number of bytes before the
// end, each new word moved all the others. Jae, 22 December 2026: "it's
// hard to read while it's sliding and word-wrapping".)
func (s *session) thinkEnd(words string, width int) []string {
	var rows []string
	for len(rows) < thinkLive {
		words = strings.TrimRightFunc(words, unicode.IsSpace)
		if words == "" {
			break
		}
		from := strings.LastIndexByte(words, '\n') + 1
		if n := (len(words) - from - 1) / thinkLine * thinkLine; n > 0 {
			from += n
			for i := 1; i < utf8.UTFMax && !utf8.RuneStart(words[from]); i++ {
				from-- // (Never in the middle of a character.)
			}
		}
		rows = append(s.thinkRows(words[from:], width), rows...)
		words = words[:from]
	}
	return rows[max(len(rows)-thinkLive, 0):]
}

// personQueue is the prompts of the person's own that have been sent and
// have not gone out: the ones the session lists as waiting, and the ones
// just sent that it has not listed yet.
func (s *session) personQueue() []string {
	var out []string
	listed := map[string]bool{}
	for _, q := range s.queue {
		listed[q.ID] = true
		if !q.Prompt.Hidden {
			out = append(out, q.Prompt.Text)
		}
	}
	for _, p := range s.sending {
		if !listed[p.id] {
			out = append(out, p.draft.Collapsed())
		}
	}
	if r := s.replacing; r != nil {
		// Held to go out after a prompt changed in place (send).
		for _, p := range r.after {
			out = append(out, p.draft.Collapsed())
		}
	}
	return out
}

// queueLines draws the prompts and commands that wait for their turn, one
// row each, on at most most rows.
func (s *session) queueLines(width, most int) []string {
	waiting := s.personQueue()
	for i, line := range s.cmdq {
		shown, _ := shownCommand(line)
		what := "the turn"
		if s.cmdRun != "" && !s.waitsForTurn(line, i > 0) {
			what, _, _ = strings.Cut(s.cmdRun, " ")
		}
		waiting = append(waiting, shown+"  (runs when "+what+" ends)")
	}
	if len(waiting) == 0 || most < 1 {
		return nil
	}
	th := &s.th
	var rows []string
	room := most
	if most >= 2 {
		room-- // the row that names the key
	}
	for i, p := range waiting {
		if i == room-1 && len(waiting) > room {
			rows = append(rows, fit(s.m, th.Quiet.Render(fmt.Sprintf("  and %d more queued", len(waiting)-i)), width))
			break
		}
		first, more := firstLine(p)
		if more {
			first += th.Quiet.Render(" (and more lines)")
		}
		rows = append(rows, fit(s.m, th.Quiet.Render("  queued: ")+first, width))
	}
	if most >= 2 {
		rows = append(rows, fit(s.m, th.Quiet.Render("  Up in an empty box takes the queue back for editing"), width))
	}
	return rows
}

// setTasks takes in the session's task list as it stands. A list unfolded,
// or walked as a tree, stays so until it is done with: an empty one folds
// it, so that the next list, of another job, comes in its own rows.
func (s *session) setTasks(tasks []app.Task) {
	s.taskRows = tasks
	s.inSight()
	s.allTasks = s.allTasks && len(tasks) > 0
	s.treeFocus = s.treeFocus && len(tasks) > 0
}

// taskLines draws the session's task list above the prompt box: a box for
// each task, ticked when it is done, crossed when it is dropped, and
// pointed at when it is in hand, which reads the way it does while it is
// being done. A task under another stands two columns to the right of it
// (app.Task.Depth), so the tasks the session is in read down the list as a
// stack: each one under the one it was entered from, and the innermost the
// one being worked. The tasks on its fold rows are listedTasks's, or on
// its open rows when Ctrl+T has unfolded it over a question; walked as a
// tree, its rows are treeLines's. One row counts what is not listed.
// Folded, that row names the key that shows the rest: all of it, walked;
// over a question, what unfolding onto the open rows lists, when that is
// more. unfold says it is.
func (s *session) taskLines(width, fold, open int) (rows []string, unfold bool) {
	n := len(s.tasks)
	if s.hideTasks || fold < 1 || n == 0 {
		return nil, false
	}
	if s.treeFocus {
		return s.treeLines(width, open), false
	}
	most := fold
	if s.allTasks {
		most = open
	}
	listed := s.listedTasks(most, s.allTasks)
	th := &s.th
	rows = make([]string, 0, most)
	for _, i := range listed {
		t := s.tasks[i]
		mark, words := th.taskMark(t)
		row := th.Quiet.Render(mark) + " " + oneLine(words)
		switch {
		case t.Closed():
			row = th.Quiet.Render(mark + " " + oneLine(words))
		case t.Status == app.TaskInProgress:
			row = th.Busy.Render(mark) + " " + oneLine(words)
		}
		rows = append(rows, fit(s.m, "  "+strings.Repeat("  ", min(max(t.Depth, 0), maxTaskDepth))+row, width))
	}
	if rest := n - len(listed); rest > 0 {
		// What is not listed is counted: as done, or dropped, when all of
		// it is.
		done, total, _ := s.taskCount()
		restDone, restDropped := 0, 0
		for i, t := range s.tasks {
			if slices.Contains(listed, i) {
				continue
			}
			switch t.Status {
			case app.TaskCompleted:
				restDone++
			case app.TaskDropped:
				restDropped++
			}
		}
		words := fmt.Sprintf("and %s (%d of %d done)", count(rest, "more task", "more tasks"), done, total)
		if rest == restDone+restDropped {
			switch {
			case restDropped == 0:
				words = count(rest, "task done", "tasks done")
			case restDone == 0:
				words = count(rest, "task dropped", "tasks dropped")
			default:
				words = count(restDone, "task done", "tasks done") + ", " + fmt.Sprint(restDropped) + " dropped"
			}
			if len(listed) > 0 {
				words = "and " + words
			}
		}
		if !s.allTasks {
			opened := len(s.listedTasks(open, true))
			unfold = opened > len(listed)
			// Walked as a tree, the list has every line in reach; over a
			// question, which has the keys, it unfolds onto the rows it has.
			// (No frame is drawn while a view is open.)
			what := "all"
			switch {
			case s.q == nil:
			case !unfold:
				what = ""
			case opened < n:
				what = "more"
			}
			if k := s.keyHint("app:toggleTodos", "Ctrl+T"); what != "" && k != "" {
				words += th.Sep + k + " shows " + what
			}
		}
		rows = append(rows, fit(s.m, th.Quiet.Render("  "+words), width))
	}
	return rows, unfold
}

// taskMark is how a line of the task list reads: its box, and its words,
// those it has while it is being done when it is.
func (th *Theme) taskMark(t app.Task) (mark, words string) {
	switch t.Status {
	case app.TaskCompleted:
		return th.TaskDone, t.Content
	case app.TaskDropped:
		return th.TaskDropped, t.Content
	case app.TaskInProgress:
		return th.TaskNow, firstNonEmpty(t.ActiveForm, t.Content)
	}
	return th.TaskTodo, t.Content
}

// listedTasks is the places of the tasks a list of most rows lists, in
// order; all says it is unfolded (Ctrl+T).
//
// What is closed, done or dropped, gives its rows up first. A list that
// fits its rows is listed whole, but for the done tasks that read as
// another task of it does (doneAgain): the turns of something done over and
// over, which the list unfolded lists too. A list longer than its rows
// lists only what is not closed, and from the task in hand on when that is
// longer than the rows too, with the tasks the one in hand stands under
// kept above it: without them it would stand under nothing. The way back
// is kept too (wayTasks): the task the session goes back to next, and the
// first task of its tree, which says whose tree it is, have their rows
// before the ones the task in hand stands under, and the tasks between
// those two come after them (spec/DECISIONS.md item 525: drawn after the
// task in hand, a long task in hand folded the tree it will go back to
// away).
// Unfolded, it gives the rows that what is not closed leaves to the closed
// tasks nearest the one in hand, the turns of a loop last. One row is kept
// to count what is not listed.
func (s *session) listedTasks(most int, all bool) []int {
	n := len(s.tasks)
	listed := make([]int, 0, n)
	if n <= most {
		again := s.doneAgain()
		for i := range s.tasks {
			if all || !again[i] {
				listed = append(listed, i)
			}
		}
		return listed
	}
	for i, t := range s.tasks {
		if !t.Closed() {
			listed = append(listed, i)
		}
	}
	keep, hand := most-1, s.taskInHand()
	switch {
	case len(listed) > keep:
		// The task in hand is one of them: it is not done. Nor are
		// the tasks it stands under, the nearest of which are kept,
		// after the way back's first two (room is what the one in hand
		// leaves).
		above := s.tasksAbove(hand)
		above = slices.DeleteFunc(above, func(i int) bool { return s.tasks[i].Closed() })
		way := s.wayTasks(hand, above)
		room := max(keep-1, 0)
		w := min(len(way), 2, room)
		if room -= w; len(above) > room {
			above = above[len(above)-room:]
		}
		room -= len(above)
		kept := append(slices.Clone(above), way[:w]...)
		kept = append(kept, way[w:w+min(room, len(way)-w)]...)
		rest := slices.DeleteFunc(slices.Clone(listed), func(i int) bool { return slices.Contains(kept, i) })
		room = keep - len(kept)
		at, _ := slices.BinarySearch(rest, hand)
		from := max(min(at, len(rest)-room), 0)
		listed = append(kept, rest[from:min(from+room, len(rest))]...)
		slices.Sort(listed)
	case all:
		// The nearest first, and of two as near the one before it: what
		// was just done. The turns of a loop come after every other.
		done := make([]int, 0, n-len(listed))
		for i, t := range s.tasks {
			if t.Closed() {
				done = append(done, i)
			}
		}
		again := s.doneAgain()
		far := func(i int) int {
			if again[i] {
				return n + max(i-hand, hand-i)
			}
			return max(i-hand, hand-i)
		}
		slices.SortStableFunc(done, func(a, b int) int { return far(a) - far(b) })
		listed = append(listed, done[:keep-len(listed)]...)
		slices.Sort(listed)
	}
	return listed
}

// doneAgain marks the done tasks that read as another task of the list
// does, their numbers aside: "tick 231: the monitors" beside "tick 232:
// the monitors", the turns of a loop. None of them is listed until the
// list is unfolded: the turn in hand, when there is one, says what each of
// them did, and the row that counts says how many there were.
func (s *session) doneAgain() []bool {
	words := make([]string, len(s.tasks))
	times := make(map[string]int, len(s.tasks))
	for i, t := range s.tasks {
		words[i] = lessNumbers(oneLine(t.Content))
		times[words[i]]++
	}
	again := make([]bool, len(s.tasks))
	for i, t := range s.tasks {
		again[i] = t.Status == app.TaskCompleted && times[words[i]] > 1
	}
	return again
}

// lessNumbers is s with a "0" for each of its numbers.
func lessNumbers(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		digit := unicode.IsDigit(r)
		switch {
		case !digit:
			b.WriteRune(r)
		case !in:
			b.WriteByte('0')
		}
		in = digit
	}
	return b.String()
}

// maxTaskDepth is how far to the right a task of the list is drawn at
// most, in steps of two columns: a task deeper than that stands with the
// ones at that depth, so that its words keep their room.
const maxTaskDepth = 8

// wayTasks is the places of the way back's tasks that a folded list keeps:
// the task the session goes back to next (app.Task.Back), then the first
// task of its tree, then the tasks between them, the nearest first; none
// that is closed, the task in hand, or among skip. None when no task is the
// way back.
func (s *session) wayTasks(hand int, skip []int) []int {
	back := slices.IndexFunc(s.tasks, func(t app.Task) bool { return t.Back })
	keep := func(i int) bool {
		return i != hand && !s.tasks[i].Closed() && !slices.Contains(skip, i)
	}
	if back < 0 || !keep(back) {
		return nil
	}
	way := []int{back}
	above := s.tasksAbove(back)
	if len(above) > 0 && keep(above[0]) {
		way = append(way, above[0])
	}
	for k := len(above) - 1; k >= 1; k-- {
		if keep(above[k]) {
			way = append(way, above[k])
		}
	}
	return way
}

// tasksAbove is the places of the tasks the one at place i stands under,
// the outermost first: for each depth less than its own, the nearest task
// above it at that depth or less.
func (s *session) tasksAbove(i int) []int {
	var above []int
	if i < 0 || i >= len(s.tasks) {
		return nil
	}
	depth := s.tasks[i].Depth
	for k := i - 1; k >= 0 && depth > 0; k-- {
		if d := s.tasks[k].Depth; d < depth {
			above = append(above, k)
			depth = d
		}
	}
	slices.Reverse(above)
	return above
}

// taskInHand is the place in the list of the task the session is in
// (app.Task.InHand), or of the first being done when none is marked, or of
// the first that is not closed when none is, or of the last.
func (s *session) taskInHand() int {
	for i, t := range s.tasks {
		if t.InHand {
			return i
		}
	}
	for i, t := range s.tasks {
		if t.Status == app.TaskInProgress {
			return i
		}
	}
	for i, t := range s.tasks {
		if !t.Closed() {
			return i
		}
	}
	return len(s.tasks) - 1
}

// taskCount is how many of the tasks are done, of how many not dropped (a
// dropped task is no work, done or left: spec/DECISIONS.md item 527), and
// what the one in hand says while it is being done: the one the session is
// in, or else the first being done.
func (s *session) taskCount() (done, total int, doing string) {
	marked := false
	for _, t := range s.taskRows {
		if t.Folded {
			// (The lines under a todo off the way down are not counted,
			// open or closed: the count is the list's own.)
			continue
		}
		if t.Status != app.TaskDropped {
			total++
		}
		switch t.Status {
		case app.TaskCompleted:
			done++
		case app.TaskInProgress:
			if doing == "" || t.InHand && !marked {
				doing = oneLine(firstNonEmpty(t.ActiveForm, t.Content))
				marked = t.InHand
			}
		}
	}
	return done, total, doing
}

// hintLines is the short notice under the status line: one a key press
// of the interface's called for, or the prompt box's warning that a
// second press will clear it or leave. It is wrapped to the terminal's
// width, onto three rows at most, so that it is read whole.
func (s *session) hintLines(width int, now time.Time) []string {
	words := ""
	switch {
	case s.hint != "" && now.Before(s.hintUntil):
		words = s.hint
	case s.q == nil || s.q.guarded:
		words = s.ed.Hint().String()
		if h := s.ed.Hint(); h == editor.HintCtrlCExit || h == editor.HintCtrlDExit {
			// Leaving stops what runs in the background: said before the
			// second press, not found out after it.
			if n, err := strconv.Atoi(oneLine(s.facts["background"])); err == nil && n > 0 {
				words += ": " + count(n, "command running in the background stops", "commands running in the background stop") + " with it"
			}
		}
		if words == "" && s.inPlace != nil && !s.ed.Browsing() {
			words = "Enter puts this in place of your prompt, and the model starts over from it; an empty box leaves your prompt as it is"
		}
	}
	if words == "" {
		return nil
	}
	rows := wrap(s.m, s.th.Hint.Render(oneLine(words)), width, "", "")
	if len(rows) > maxHintRows {
		rows = rows[:maxHintRows]
	}
	return rows
}

// minActivity is the fewest cells of words that the activity line cuts
// them to: the tool calls' words, to leave room for how long they have
// run, and a model server's word for a wait (fewer).
const minActivity = 12

// activityLine is the one line that says what gnosh is doing or waiting
// for, with how long that has lasted. When the session is idle it is the
// line that says when it goes on by itself (idleLine), and empty when it
// does not; the status line says that it is idle.
//
// Nothing in it looks like data: a mark, plain words, a time. With colour
// the mark turns and colour falls through the words, the more the longer
// the model has been in one thought (fall.go); the words stay as they
// are.
func (s *session) activityLine(width int, now time.Time) string {
	th := &s.th
	// what says it in full and brief in fewer words, for a terminal too
	// narrow for the first. wait says that extra is what a wait is about:
	// the model's reply, or the person's answer (below); and server that it
	// is the model server's own word, which says less where it is too long.
	what, brief, extra := "", "", ""
	wait, server := false, false
	// cuttable says what is the tool calls' own words, a command line
	// say, which may be as long as anything: they are cut to leave the
	// time room (below). gnosh's own words, made to fit, are not.
	cuttable := false
	since := s.since
	model := firstNonEmpty(oneLine(s.model), "the model")
	switch {
	case s.stopping:
		what = "stopping the turn"
	case s.q != nil:
		// The question itself stands right under this line.
		what, wait = "waiting for your answer", true
		since = s.q.opened
		switch d := s.q.deadline; {
		case !d.IsZero():
			extra = "answered as no in " + span(d.Sub(now))
		case s.q.idle > 0:
			if left := s.q.idle - now.Sub(s.q.idleSince(s.lastInput)); left <= awayCountdown {
				extra = "goes on without you in " + span(max(left, 0))
			}
		}
	case !s.busy && s.cmdRun != "":
		shown, _ := shownCommand(s.cmdRun)
		what = "running " + oneLine(shown)
	case !s.busy:
		return s.idleLine(width, now)
	case s.hookStatus != "":
		// A hook's own words for what it does, while it runs.
		what = s.hookStatus
	default:
		switch s.ph {
		case phStarting:
			what = firstNonEmpty(s.said(), "starting")
		case phRequest:
			what, brief, wait = "waiting for "+model+" to start its reply", "waiting for the model", true
			if s.attempt > 1 {
				try := fmt.Sprintf(" (try %d)", s.attempt)
				what, brief = what+try, brief+try
			}
			switch {
			case s.load != "":
				// The server's own word for the wait (app.ServerLoadEvent).
				extra, server = s.load, true
			case s.estimate > 0:
				extra = "about " + tokenCount(s.estimate) + " to read"
			}
		case phThinking:
			what, brief = model+" is thinking", "thinking"
			if s.thinkingFor(now) >= deepAfter {
				// The words say what the working mark shows.
				what, brief = model+" is deep in thought", "deep in thought"
			}
		case phWriting:
			what, brief = model+" is writing", "writing"
			if s.reply.chars > 0 {
				extra = "about " + tokenCount(max(s.reply.chars/4, 1)) + " so far"
			}
		case phCall:
			what, brief = model+" is writing a tool call", "writing a tool call"
			if n := len(s.calls); n > 0 {
				what = model + " is writing a " + oneLine(s.calls[n-1].name) + " call"
				brief = "writing a " + oneLine(s.calls[n-1].name) + " call"
			}
		case phTools:
			what, cuttable = s.running(), true
		case phRetry:
			what, brief = "waiting to try "+model+" again", "waiting to try again"
			tail := ""
			if left := s.retryUntil.Sub(now); left > 0 {
				tail += " in " + span(left+time.Second-1)
			}
			if s.retries > 1 {
				tail += fmt.Sprintf(" (try %d)", s.retries+1)
			}
			what, brief = what+tail, brief+tail
			since = s.retrySince
		case phSummary:
			what, brief = "writing a summary of the conversation", "summarizing"
		default:
			what = firstNonEmpty(s.said(), "working")
		}
	}
	// With colour, and unless a question waits for the person (a line
	// that waits for someone does not move), the line moves: its mark
	// turns, and the fall passes over its words (fall.go).
	moving := th.Fall.moves() && s.q == nil
	markWidth := s.m.Width(th.BusyMark)
	if moving {
		markWidth = 1
	}
	room := width - markWidth - 1
	if brief != "" && s.m.Width(what) > room {
		what = brief
	}
	took := ""
	if d := now.Sub(since); !since.IsZero() && d >= time.Second {
		took = span(d)
	}
	sep := s.m.Width(th.Sep)
	// What a wait is about comes next after the time, before the words
	// that the session works on its own. The brief words make room for it,
	// since what the model server does says more than the model's name, and
	// where the server's word is still too long it says less (fewer). gnosh's
	// own words for a wait are short, and cut would lose their point: they
	// stand whole or not at all, and the brief words make room for them only
	// where they then fit. Jae, 30 December 2026, of a wait of four minutes
	// whose line had no room left for what the server did: "what is this
	// about?"
	if wait && extra != "" {
		lead := 0
		if took != "" {
			lead = sep + s.m.Width(took)
		}
		if brief != "" && s.m.Width(what)+lead+sep+s.m.Width(extra) > room && (server || s.m.Width(brief)+lead+sep+s.m.Width(extra) <= room) {
			what = brief
		}
		if server {
			extra = fewer(s.m, extra, room-s.m.Width(what)-lead-sep)
		}
	}
	// How long the tool calls have run shows however long their words
	// are: a line whose time cannot be seen looks stuck (Jae, 26 November
	// 2026, "is it stuck now?", of a command line that took the whole
	// width). Words too long to leave the time room are cut, unless that
	// would leave too little of them to read.
	if keep := s.m.Width(th.Sep) + s.m.Width(took); cuttable && took != "" && s.m.Width(what)+keep > room && room-keep >= minActivity {
		what = s.m.Truncate(what, room-keep, "…")
	}
	parts := []string{what, took}
	if wait {
		parts = append(parts, extra, s.awayTurn)
	} else {
		parts = append(parts, s.awayTurn, extra)
	}
	if k := s.keyHint("chat:cancel", "Esc"); k != "" && !s.stopping && s.q == nil {
		parts = append(parts, k+" stops")
	}
	// As many of the parts as fit, in that order: what gnosh is doing is
	// always there, then how long; what a wait is about before the words
	// that the session works on its own, and what a reply has written so
	// far after them; then the key. A part too long for the room left is
	// left out, and the shorter ones after it still take theirs.
	rest := ""
	used := s.m.Width(parts[0])
	for _, p := range parts[1:] {
		if p == "" || used+sep+s.m.Width(p) > room {
			continue
		}
		rest += th.Sep + p
		used += sep + s.m.Width(p)
	}
	if !moving {
		return fit(s.m, th.Busy.Render(th.BusyMark)+" "+th.Activity.Render(parts[0])+th.Quiet.Render(rest), width)
	}
	s.fall.step(now, depthOf(s.thinkingFor(now)), used)
	return fit(s.m, s.fall.mark(&th.Fall)+" "+s.fall.wash(&th.Fall, s.m, parts[0], rest), width)
}

// fewer is words in at most width cells: without as many of its last
// clauses (what follows ", ") as that takes, and its first cut with "…"
// where that alone is too long, or nothing where fewer than minActivity
// cells would be left of it. What a model server says of a wait ends in
// what matters least ("…, about 3 min left, beside 1 other request").
func fewer(m text.Metrics, words string, width int) string {
	for m.Width(words) > width {
		i := strings.LastIndex(words, ", ")
		if i < 0 {
			if width < minActivity {
				return ""
			}
			return m.Truncate(words, width, "…")
		}
		words = words[:i]
	}
	return words
}

// thinkingFor is how long the thought that is arriving now has lasted, or
// nothing when the model is not thinking.
func (s *session) thinkingFor(now time.Time) time.Duration {
	if !s.busy || s.ph != phThinking || !s.reply.thinking {
		return 0
	}
	return max(now.Sub(s.reply.thinkSince), 0)
}

// said is what the session itself says it is waiting for, in its own
// plain words, for the moments its events do not describe.
func (s *session) said() string {
	st := s.c.State()
	if !st.Busy {
		return ""
	}
	return oneLine(st.Waiting)
}

// running names the tool calls that are running.
func (s *session) running() string {
	var started []*call
	for _, c := range s.calls {
		if c.started {
			started = append(started, c)
		}
	}
	switch len(started) {
	case 0:
		return firstNonEmpty(s.said(), "running tool calls")
	case 1:
		c := started[0]
		h := s.headOf(c.name, c.input, &c.action)
		if h.shell {
			// What the command's shell runs just now, once the tool has
			// said: the command's first line may be a file it wrote at
			// once, the time going to the line after it.
			return "running " + firstNonEmpty(oneLine(c.now), h.arg, "a command")
		}
		if h.code && h.name == "" {
			// (A Gno call by its code, as its heading gives it.)
			return "running " + h.arg
		}
		// (The name as the call's heading gives it: an MCP tool's as
		// Claude Code names it.)
		name := firstNonEmpty(h.name, oneLine(c.name))
		if h.arg != "" {
			return "running " + name + " " + h.arg
		}
		return "running " + name
	}
	names := make([]string, len(started))
	for i, c := range started {
		names[i] = firstNonEmpty(s.headOf(c.name, c.input, &c.action).name, oneLine(c.name))
	}
	return fmt.Sprintf("running %d tool calls: %s", len(started), strings.Join(names, ", "))
}

// segment is one part of the status line. keep is how long it stays as
// the terminal gets narrower: the part with the lowest keep goes first.
type segment struct {
	words string
	style text.Style
	keep  int
}

// The permission modes as the status line names them.
var modeNames = map[string]string{
	"default":           "manual mode",
	"acceptEdits":       "accept edits",
	"plan":              "plan mode",
	"dontAsk":           "don't ask",
	"bypassPermissions": "BYPASS PERMISSIONS",
}

// customLines is the status line the configured command printed (Claude
// Code's statusLine): the permission mode first, when it is not the
// default, and the runs in the background that wait on the person, since
// those are always in sight, and then the command's lines, made safe to
// draw and set in by the padding.
func (s *session) customLines(width int) []string {
	var out, head []string
	if v := s.vimWords(); v != "" {
		head = append(head, s.th.Mode.Render(v))
	}
	if s.mode != "" && s.mode != "default" {
		head = append(head, s.modeWords())
	}
	if v := oneLine(s.facts["inbox"]); v != "" {
		head = append(head, s.th.Mode.Render(v))
	}
	if v := s.agentsWord(); v != "" {
		head = append(head, s.th.Status.Render(v))
	}
	if len(head) > 0 {
		out = append(out, strings.Join(head, "  "))
	}
	pad := strings.Repeat(" ", min(s.customPad, width/2))
	for _, l := range s.custom {
		l = statusText(l)
		if s.th.Profile == text.NoColor {
			// No colour at all where the person asked for none (NO_COLOR),
			// or the terminal takes none: the command's go too.
			l = text.Strip(l)
		}
		out = append(out, pad+l)
	}
	return out
}

// agentsWord is what the status line says of the runs in the background
// (the "agents" fact): how many wait on the person, or are done since they
// looked, after the ← that opens the agent view over the session, as Claude
// Code's footer reads "← 2 agents"; for a session's first seconds, "← for
// agents". Where there is no agent view to open, gnosh agents answers them.
func (s *session) agentsWord() string {
	v := oneLine(s.facts["agents"])
	switch {
	case v == "" && s.agentsOffered() && s.now().Before(s.agentsHintUntil):
		return "← for agents"
	case v == "":
		return ""
	case s.agentsOffered():
		return "← " + v
	}
	return v + ": gnosh agents"
}

// vimWords names the mode of the box's vim keys as vim's status line does
// ("-- INSERT --"), or is "" when they are off.
func (s *session) vimWords() string {
	if v := s.ed.Vim(); v != editor.VimOff {
		return "-- " + v.String() + " --"
	}
	return ""
}

// modeWords is the permission mode as the status line names it, styled.
func (s *session) modeWords() string {
	th := &s.th
	name, ok := modeNames[s.mode]
	if !ok {
		name = oneLine(s.mode) + " mode"
	}
	switch s.mode {
	case "default":
		return th.Status.Render(name)
	case "bypassPermissions":
		return th.Bypass.Render("[" + name + "]")
	}
	return th.Mode.Render(name)
}

// statusLine is the one line under the prompt box: whether gnosh is idle,
// the permission mode, the model and how hard it thinks, how full its
// window is, the folder and its branch, and what the session has told of
// beyond that (the frame it is in, the task in hand, commands in the
// background, how many deliverables are delivered and how many pending).
// It never wraps: in a narrow terminal its parts go one by one, the least
// needed first, and the permission mode last.
func (s *session) statusLine(width int) string {
	th := &s.th
	var segs []segment
	if v := s.vimWords(); v != "" {
		segs = append(segs, segment{v, th.Mode, 95})
	}
	if !s.busy && s.cmdRun == "" && s.q == nil {
		segs = append(segs, segment{"idle", th.Status, 85})
	}

	// The mode is named in words, always, and the one in which nothing
	// asks is in capitals and brackets, so that it cannot be missed with
	// no colour at all.
	name, ok := modeNames[s.mode]
	if !ok {
		name = oneLine(s.mode) + " mode"
	}
	switch s.mode {
	case "default":
		segs = append(segs, segment{name, th.Status, 100})
	case "bypassPermissions":
		segs = append(segs, segment{"[" + name + "]", th.Bypass, 100})
	default:
		segs = append(segs, segment{name, th.Mode, 100})
	}
	// Beside it, what holds every change to the person's yes whatever the
	// mode: the inbox hold (spec/DECISIONS.md item 471), the last to go
	// after the mode itself.
	if v := oneLine(s.facts["inbox"]); v != "" {
		segs = append(segs, segment{v, th.Mode, 99})
	}

	if m := oneLine(firstNonEmpty(s.model, s.info.Model)); m != "" {
		segs = append(segs, segment{m, th.ModelName, 90})
	}
	if lvl := oneLine(s.info.Thinking); lvl != "" {
		segs = append(segs, segment{"thinking " + lvl, th.Status, 70})
	}
	if c := s.ctxs; c.Window > 0 {
		pct := c.Used * 100 / c.Window
		words := fmt.Sprintf("context %d%%", pct)
		if !c.Known {
			words += " of an assumed " + tokens(c.Window)
		}
		style := th.Status
		if c.Point > 0 && c.Used*10 >= c.Point*9 {
			style = th.Full
		}
		segs = append(segs, segment{words, style, 80})
	}
	if s.loop {
		segs = append(segs, segment{"/loop on", th.Mode, 75})
	}
	if s.cwd != "" {
		where := showPath("", s.home, s.cwd)
		if s.branch != "" {
			where += " (" + s.branch + ")"
		}
		segs = append(segs, segment{where, th.Status, 60})
	}
	if done, total, doing := s.taskCount(); total > 0 {
		// How far the task list has come, of what is not dropped; and the
		// task in hand, when the list itself is out of sight.
		words, keep := fmt.Sprintf("tasks %d/%d", done, total), 55
		if s.hideTasks && doing != "" {
			words += ": " + s.m.Truncate(doing, 32, "...")
			keep = 72
		}
		segs = append(segs, segment{words, th.Status, keep})
	}
	if v := oneLine(lastPart(s.facts["frame"])); v != "" {
		segs = append(segs, segment{"in " + v, th.Status, 50})
	}
	if v := oneLine(s.facts["goal"]); v != "" {
		segs = append(segs, segment{"goal: " + v, th.Status, 45})
	}
	if v := oneLine(s.facts["background"]); v != "" && v != "0" {
		segs = append(segs, segment{v + " in the background", th.Status, 65})
	}
	if v := s.agentsWord(); v != "" {
		segs = append(segs, segment{v, th.Status, 66})
	}
	if delivered, pending := app.CountDeliverables(s.deliv); delivered+pending > 0 {
		// What the agent has handed over and what it has promised, which
		// /deliverables lists: "2 delivered · 1 pending". They are two
		// parts, so that in a narrow terminal the promise goes first and
		// the count of what there is to open stays.
		if delivered > 0 {
			segs = append(segs, segment{fmt.Sprintf("%d delivered", delivered), th.Status, 68})
		}
		switch {
		case pending > 0 && delivered > 0:
			segs = append(segs, segment{fmt.Sprintf("%d pending", pending), th.Status, 62})
		case pending > 0:
			segs = append(segs, segment{count(pending, "deliverable", "deliverables") + " pending", th.Status, 62})
		}
	}
	if v := oneLine(s.facts["session"]); v != "" {
		segs = append(segs, segment{v, th.Status, 30})
	}
	if s.detail {
		segs = append(segs, segment{"detail on", th.Status, 40})
	}
	// The key that shows the answer to the last prompt, always (Jae, 13
	// December 2026: "ctrl-q should be in the helper text below"). It is
	// the first to go where the line is short of room: the state of the
	// session comes first.
	if k := s.keyHint("app:toggleAnswers", "Ctrl+Q"); k != "" {
		segs = append(segs, segment{k + " last answer", th.Status, 35})
	}
	if k := s.keyHint("app:find", "Ctrl+F"); k != "" {
		segs = append(segs, segment{k + " find", th.Status, 34})
	}

	sep := s.m.Width(th.Sep)
	for {
		total := 0
		for i, g := range segs {
			if i > 0 {
				total += sep
			}
			total += s.m.Width(g.words)
		}
		if total <= width || len(segs) <= 1 {
			break
		}
		drop := 0
		for i, g := range segs {
			if g.keep < segs[drop].keep {
				drop = i
			}
		}
		segs = append(segs[:drop], segs[drop+1:]...)
	}
	var b strings.Builder
	for i, g := range segs {
		if i > 0 {
			b.WriteString(th.Status.Render(th.Sep))
		}
		b.WriteString(g.style.Render(g.words))
	}
	return fit(s.m, b.String(), width)
}
