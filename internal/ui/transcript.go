package ui

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/markdown"
	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// The transcript view (Ctrl+O, as Claude Code's): the session's whole
// conversation on the whole screen, as its file holds it. Every prompt
// with what came with it, every reply with its time, its model and its
// reasoning, and every call with its whole input and its result, the work
// of the steps that were popped too. It is what was asked for on 14
// November 2026 ("what about ctrl-o or whatever to expand at least? or
// whatever claude does"), and the way to read a thought again once it
// has gone by (UI-22). Long parts are cut at viewPart lines until Ctrl+E
// shows everything. q, Esc, Ctrl+C or Ctrl+O go back; the session goes on
// meanwhile, the view taking in what is written to the file, and what the
// session said goes into the scrollback when the view closes, as the side
// panel's does. A question for the person closes it.

// transcriber is a session that hands out its conversation for the view
// (app.SessionControls).
type transcriber interface {
	Transcript() []app.TranscriptEntry
}

// viewPart is how many lines of one long part (a call's input, a result,
// what came with a prompt) the view shows until Ctrl+E shows everything.
const viewPart = 24

// viewEvery is how often an open view looks for what was written to the
// session's file since it last looked.
const viewEvery = 300 * time.Millisecond

// transcriptView is the view while it is open.
type transcriptView struct {
	p *term.Panel
	// all says everything is shown whole (Ctrl+E).
	all bool
	// answers says the view is the answers view (Ctrl+Q, answers.go): the
	// person's prompts and the model's answers, and nothing else.
	answers bool
	// prompts are the rows the prompts start at, for { and }, and at
	// where each of those prompts is in the conversation's entries.
	prompts, at []int
	// spots are the parts of the answers view, in the order of their rows;
	// point the row it is at, shown underlined, or -1 (pointAt); and place
	// where the conversation stood when it was opened.
	spots []pageSpot
	point int
	place pagePlace
	// busy is whether the session was at work when the view was laid
	// out: the answers view says so under the last turn.
	busy bool
	// shown is how many entries the view shows, and looked when it last
	// asked for them. base is their lines, and tail those of the
	// reasoning that is arriving, which the file has only once the reply
	// is over.
	shown      int
	looked     time.Time
	base, tail []string
	// held is what the session drew meanwhile.
	held heldScreen
	// panel says the side panel was on, and comes back after.
	panel bool
	// drag says the person holds the mouse's button down over the view,
	// marking text: from the place they pressed at (anchorLine,
	// anchorCell) to where the mouse is (pointCol, pointRow, a cell of the
	// screen). moved says the mouse has left the cell it was pressed in,
	// which is when there is something marked. clicks counts the presses
	// at one cell in quick succession: two mark a word, three a line.
	// resized says the view was laid out for another size since the press,
	// and cleared that the press took a marking away. onLine says the press
	// was on a line of the answers view: pressed and pressedOff are its part
	// and how far down that it is, and pressLine is what it reads.
	drag                   bool
	moved                  bool
	resized, cleared       bool
	anchorLine, anchorCell int
	pointCol, pointRow     int
	clicks                 int
	pressAt                time.Time
	pressCol, pressRow     int
	pressed                pageSpot
	pressedOff             int
	pressLine              string
	onLine                 bool
	// heldAt is when the mouse last did something: while its button is held
	// the view is not laid out anew (refreshView).
	heldAt time.Time
}

// heldMost is how long a button that is held and does not move keeps the
// view from being laid out anew: a terminal may not say it was let go.
const heldMost = 30 * time.Second

// multiClick is how soon after a press another at the same cell counts
// with it.
const multiClick = 400 * time.Millisecond

// heldScreen is what the session draws on while the view has the screen:
// what it commits is kept for the scrollback, and its live region waits.
type heldScreen struct{ lines []string }

func (h *heldScreen) Commit(lines ...string) error {
	h.lines = append(h.lines, lines...)
	return nil
}
func (h *heldScreen) SetLive([]string, int, int) error { return nil }
func (h *heldScreen) Resize(int, int) error            { return nil }
func (h *heldScreen) Clear() error                     { return nil }
func (h *heldScreen) Reset()                           {}

// toggleView opens the transcript view, or closes it when it is open.
func (s *session) toggleView() {
	if s.view != nil {
		s.closeView()
		return
	}
	s.openView()
}

// openView takes the screen for the transcript view.
func (s *session) openView() { s.openViewAs(false) }

// openViewAs takes the screen for the transcript view, or with answers
// for the answers view.
func (s *session) openViewAs(answers bool) {
	if _, ok := s.c.(transcriber); !ok {
		s.flash("The transcript view (Ctrl+O) is not joined to this build.")
		return
	}
	cols, rows, ok := s.host.size()
	if !ok {
		cols, rows = s.termCols, s.rows
	}
	// (What waits to be written goes into the scrollback first.)
	s.frame()
	panel := s.panel != nil
	s.closePanel()
	p, err := s.host.openView(cols, rows)
	if err != nil {
		s.notice(agent.LevelWarning, "The transcript view could not be opened: "+err.Error())
		if panel {
			s.openPanel()
		}
		return
	}
	s.view = &transcriptView{p: p, panel: panel, answers: answers, point: -1}
	p.SetStill(answers)
	s.setPlace()
	// (Outside tmux the answers view leaves the mouse to the terminal,
	// whose own selection then works on it: viewReportsMouse.)
	s.keep(p.SetMouse(s.viewReportsMouse(answers)))
	s.r = &s.view.held
	s.termCols, s.rows = cols, rows
	s.refreshView(true)
	// (Its last row is drawn before anything scrolls it: a row asked to
	// the top then stays there. Without it the view stood a row lower
	// than asked, the row of its keys not yet counted.)
	s.viewFrame()
	s.dirty = true
}

// closeView gives the screen back, and writes what the session said
// meanwhile into the scrollback, where it would have been. The agent view,
// when it is open over the session, closes too.
func (s *session) closeView() {
	s.closeAgents()
	v := s.view
	if v == nil {
		return
	}
	_, err := v.p.Close()
	s.keep(err)
	s.view, s.r = nil, s.inline
	if cols, rows, ok := s.host.size(); ok {
		s.termCols, s.rows = cols, rows
	}
	s.keep(s.inline.Resize(s.termCols, s.rows))
	if len(v.held.lines) > 0 {
		s.keep(s.inline.Commit(v.held.lines...))
	}
	s.relayout(s.termCols)
	s.dirty = true
	if v.panel {
		s.openPanel()
	}
}

// viewInput takes in what the terminal reported while the view is open.
func (s *session) viewInput(ev term.Event) {
	v := s.view
	s.dirty = true
	switch ev := ev.(type) {
	case term.Mouse:
		s.viewMouse(ev)
	case term.Key:
		k := ev
		switch {
		case typedRune(k, 'q'), k.IsKey(term.KeyEscape, 0), k.Is('c', term.ModCtrl):
			s.closeView()
		case k.Is('o', term.ModCtrl):
			// From the answers view, the whole transcript at the same
			// prompt; from the transcript, back.
			if v.answers {
				s.switchView(false)
			} else {
				s.closeView()
			}
		case k.Is('q', term.ModCtrl):
			s.toggleAnswers()
		case v.answers && typedRune(k, 'c'):
			s.copyAnswer()
		case v.answers && (k.IsKey(term.KeyEnter, 0) || typedRune(k, 't')):
			s.toThread(s.viewRow())
		case k.IsKey(term.KeyUp, 0), typedRune(k, 'k'):
			v.p.Scroll(1)
		case k.IsKey(term.KeyDown, 0), typedRune(k, 'j'), k.IsKey(term.KeyEnter, 0):
			v.p.Scroll(-1)
		case k.IsKey(term.KeyPageUp, 0), typedRune(k, 'b'):
			v.p.Scroll(v.p.Page())
		case k.IsKey(term.KeyPageDown, 0), typedRune(k, ' '):
			v.p.Scroll(-v.p.Page())
		case k.IsKey(term.KeyHome, 0), typedRune(k, 'g'):
			v.p.ScrollTo(0)
		case k.IsKey(term.KeyEnd, 0), typedRune(k, 'G'):
			v.p.Scroll(-1 << 30)
		case k.Is('e', term.ModCtrl):
			v.all = !v.all
			s.refreshView(true)
		case typedRune(k, '['):
			s.viewToScrollback()
		case typedRune(k, 'v'):
			s.viewInEditor()
		case typedRune(k, '{'):
			at := s.pageRow()
			for i := len(v.prompts) - 1; i >= 0; i-- {
				if v.prompts[i] < at {
					v.p.ScrollTo(v.prompts[i])
					s.pointAt(v.prompts[i])
					break
				}
			}
		case typedRune(k, '}'):
			at := s.pageRow()
			for _, row := range v.prompts {
				if row > at {
					v.p.ScrollTo(row)
					s.pointAt(row)
					break
				}
			}
		}
	}
}

// pageRow is the row { and } go on from: the one the answers view is at, or
// the top row of the transcript.
func (s *session) pageRow() int {
	if v := s.view; v.answers && v.point >= 0 && v.p.Shows(v.point) {
		return v.point
	}
	return s.view.p.Top()
}

// viewMouse takes in what the mouse did over the view: the wheel scrolls
// it, and a drag with the first button marks text, which goes on the
// person's clipboard when the button is let go, as in Claude Code's whole
// screen (Jae, 13 December 2026, of the answers view: "i can't select..
// and i should also be able to copy paste from ctrl-q"). A drag that
// reaches the top or the bottom row scrolls the view on, and so does the
// wheel while the button is held, so that more than a screen can be
// marked. Two presses at one cell mark a word, three a line; one press
// alone takes the marking away, and one where nothing was marked is a click
// (viewClick).
func (s *session) viewMouse(ev term.Mouse) {
	v := s.view
	v.heldAt = s.now()
	switch ev.Action {
	case term.MouseWheelUp:
		v.p.Scroll(3)
		s.viewDragTo(v.pointCol, v.pointRow, false)
	case term.MouseWheelDown:
		v.p.Scroll(-3)
		s.viewDragTo(v.pointCol, v.pointRow, false)
	case term.MousePress:
		if ev.Button != 1 {
			return
		}
		line, cell, _, ok := v.p.Spot(ev.Col, ev.Row)
		if !ok {
			return
		}
		now := s.now()
		if ev.Col == v.pressCol && ev.Row == v.pressRow && now.Sub(v.pressAt) <= multiClick {
			v.clicks++
		} else {
			v.clicks = 1
		}
		v.pressAt, v.pressCol, v.pressRow = now, ev.Col, ev.Row
		v.pointCol, v.pointRow = ev.Col, ev.Row
		v.drag, v.moved, v.anchorLine, v.anchorCell = true, false, line, cell
		v.resized = false
		v.pressed, v.pressedOff, v.onLine = v.where(line)
		v.onLine = v.onLine && v.p.Shows(line) && line-v.p.Top() == ev.Row-1 && line < len(v.base)
		if v.onLine {
			v.pressLine = v.base[line]
		}
		switch v.clicks {
		case 1:
			v.cleared = v.p.ClearSelection()
		case 2:
			_, _, err := v.p.SelectWord(line, cell)
			s.keep(err)
		default:
			s.keep(v.p.SelectLine(line))
		}
	case term.MouseMotion:
		if ev.Button == 1 {
			s.viewDragTo(ev.Col, ev.Row, true)
		}
	case term.MouseRelease:
		if !v.drag {
			return
		}
		v.drag = false
		if v.moved || v.clicks > 1 {
			s.copySelection()
			return
		}
		s.viewClick()
	}
}

// viewClick takes in a click on the answers view, a press and a release at
// one cell: on the line over a prompt or an answer it goes to that prompt or
// answer in the conversation itself, and on any other line the view is at
// that line from then on, which Enter goes to. A click that took a marking
// away does nothing else, and neither does one where there is no line.
func (s *session) viewClick() {
	v := s.view
	if !v.answers || v.cleared || !v.onLine {
		return
	}
	// (By its part, not by its row: the view may have been laid out for
	// another size since the press.)
	line := v.rowAt(v.pressed, v.pressedOff)
	if line < 0 {
		return
	}
	if v.pressed.head && v.pressedOff == 0 {
		s.toThread(line)
		return
	}
	// (A blank line is of the words over it.)
	for line > 0 && line < len(v.base) && strings.TrimSpace(text.Strip(v.base[line])) == "" {
		line--
	}
	s.pointAt(line)
	s.flash("Enter goes to this line in the thread.")
}

// viewDragTo takes the marking on to the screen's cell at col, row, where
// the mouse is with its button held. With scroll, a cell on the view's
// first or last row scrolls the view a row on first.
func (s *session) viewDragTo(col, row int, scroll bool) {
	v := s.view
	if !v.drag {
		return
	}
	v.pointCol, v.pointRow = col, row
	line, cell, edge, ok := v.p.Spot(col, row)
	if !ok {
		return
	}
	if v.resized {
		// The view was laid out for another size since the press: tmux gives
		// a session the size of the terminal that is used, so in another
		// window the press itself may change it. The marking begins at the
		// line pressed at where the screen still shows it there, and else
		// where the mouse is: what is under the mouse counts.
		v.resized = false
		was := v.rowAt(v.pressed, v.pressedOff)
		if !v.onLine || was < 0 || was-v.p.Top() != v.pressRow-1 || v.base[was] != v.pressLine {
			v.anchorLine, v.anchorCell = line, cell
			return
		}
		v.anchorLine = was
	}
	if scroll && edge != 0 && v.p.Scroll(-edge) {
		line, cell, _, _ = v.p.Spot(col, row)
	}
	if !v.moved && line == v.anchorLine && cell == v.anchorCell {
		// Still in the cell it was pressed in: a click, or a word or a
		// line the presses marked.
		return
	}
	v.moved = true
	s.keep(v.p.Select(v.anchorLine, v.anchorCell, line, cell))
}

// copySelection puts what is marked in the view on the person's
// clipboard, and says so on the view's last row.
func (s *session) copySelection() {
	words := s.view.p.Selected()
	if strings.TrimSpace(words) == "" {
		s.flash("Nothing was copied: there are no words in what was marked.")
		return
	}
	if err := s.host.copy(words); err != nil {
		s.flash("What you marked could not be copied: " + err.Error())
		return
	}
	s.flash("Copied what you marked: " + count(len([]rune(words)), "character", "characters") + ".")
}

// viewToScrollback closes the view and writes the whole conversation,
// nothing cut, into the terminal's own scrollback, where the terminal's
// own search (Cmd+F, tmux's copy mode) reaches it: Claude Code's [.
func (s *session) viewToScrollback() {
	tr, ok := s.c.(transcriber)
	if !ok {
		return
	}
	entries := tr.Transcript()
	answers := s.view != nil && s.view.answers
	s.closeView()
	s.begin(blkText)
	s.put(s.layView(answers, entries, s.cols, true).lines...)
	if answers {
		s.flash("Your prompts and their answers are in the scrollback now, where the terminal can search them.")
		return
	}
	s.flash("The whole transcript is in the scrollback now, where the terminal can search it.")
}

// layView lays the conversation out as a view shows it: the whole
// transcript, or with answers the answers view.
func (s *session) layView(answers bool, entries []app.TranscriptEntry, width int, all bool) page {
	if answers {
		o := pageLook{width: width, all: all, working: s.busy, now: s.now(), showAll: s.keyHint("transcript:toggleShowAll", "Ctrl+E")}
		if v := s.view; v != nil && v.answers {
			o.place = v.place
			if s.viewReportsMouse(true) {
				o.click = clickHint
			}
		}
		return layAnswers(&s.th, s.m, entries, o)
	}
	lines, prompts := s.transcriptLines(entries, width, all)
	return page{lines: lines, prompts: prompts, at: promptsAt(entries)}
}

// clickHint is what the line over a prompt says, in the answers view, where
// the mouse is reported to it.
const clickHint = "click here to go to it in the thread"

// viewInEditor closes the view and opens the whole conversation, as plain
// text, in the person's own editor (VISUAL, EDITOR): Claude Code's v.
// What is saved there is let go.
func (s *session) viewInEditor() {
	tr, ok := s.c.(transcriber)
	if !ok {
		return
	}
	lines := s.layView(s.view != nil && s.view.answers, tr.Transcript(), 100, true).lines
	for i, l := range lines {
		lines[i] = strings.TrimRight(text.Strip(l), " ")
	}
	s.closeView()
	// The side panel, which closing the view put back, gives the screen up
	// while the editor has it, as it does for every other editor: the
	// editor ran under it, took mouse reports as keys, and left the panel
	// drawn over the scrollback (the TUI review of 2026-11-19).
	panel := s.panel != nil
	s.closePanel()
	s.frame()
	if _, err := s.host.edit(strings.Join(lines, "\n") + "\n"); err != nil {
		s.flash("The transcript could not be opened in an editor: " + err.Error())
	}
	if panel {
		s.openPanel()
	}
	s.dirty = true
}

// typedRune reports whether k is the character r, as a terminal sends it
// alone or with Shift reported beside it.
func typedRune(k term.Key, r rune) bool {
	return k.Is(r, 0) || k.Is(r, term.ModShift)
}

// viewFrame draws the view: what was written to the session's file since
// it last looked, and its last row, which says where the view is and
// which keys it takes.
func (s *session) viewFrame() {
	s.refreshView(false)
	v := s.view
	if v.answers && v.point >= 0 && !v.p.Shows(v.point) {
		// Scrolled away: the view is at what it shows now.
		s.pointAt(-1)
	}
	th := &s.th
	cols, _ := v.p.Size()
	if s.hint != "" && s.now().Before(s.hintUntil) {
		// What a key or the mouse just did (c copied the answer, a drag
		// copied what it marked) is said here, where the box's hint line
		// is out of sight.
		s.keep(v.p.SetLive([]string{fit(s.m, th.Hint.Render(oneLine(s.hint)), cols)}, -1, 0))
		return
	}
	if v.answers {
		row := th.Quiet.Render(strings.Join(s.answersKeys(), th.Sep))
		s.keep(v.p.SetLive([]string{fit(s.m, row, cols)}, -1, 0))
		return
	}
	parts := []string{"transcript"}
	if s.busy {
		parts = append(parts, "the session is working")
	}
	// (The keys the person bound, where the keybindings file says.)
	if k := s.keyHint("transcript:exit", "q"); k != "" {
		parts = append(parts, k+" goes back")
	}
	if k := s.keyHint("transcript:toggleShowAll", "Ctrl+E"); k != "" {
		if v.all {
			parts = append(parts, k+" cuts long parts")
		} else {
			parts = append(parts, k+" shows all")
		}
	}
	parts = append(parts, "drag to copy", "{ } between prompts")
	if k := s.keyHint("app:toggleAnswers", "Ctrl+Q"); k != "" {
		parts = append(parts, k+" answers only")
	}
	parts = append(parts, "[ into the scrollback", "v in your editor")
	s.keep(v.p.SetLive([]string{fit(s.m, th.Quiet.Render(strings.Join(parts, th.Sep)), cols)}, -1, 0))
}

// answersKeys are the parts of the answers view's last row: the keys it
// takes, the most wanted first, since the row is cut to the screen's width.
// (That the session is at work is said under its last turn.)
func (s *session) answersKeys() []string {
	parts := []string{"Enter goes to it in the thread"}
	if s.viewReportsMouse(true) {
		// (gnosh's own selection: viewMouse.)
		parts = append(parts, "drag to copy")
	}
	if k := s.keyHint("transcript:exit", "q"); k != "" {
		parts = append(parts, k+" goes back")
	}
	parts = append(parts, "c copies the answer", "{ } your prompts")
	if k := s.keyHint("app:toggleTranscript", "Ctrl+O"); k != "" {
		parts = append(parts, k+" everything")
	}
	if k := s.keyHint("transcript:toggleShowAll", "Ctrl+E"); k != "" {
		if s.view != nil && s.view.all {
			parts = append(parts, k+" last words")
		} else {
			parts = append(parts, k+" all words")
		}
	}
	return append(parts, "[ into the scrollback", "v in your editor")
}

// refreshView lays the session's conversation out in the view again: at
// once with force, and otherwise when viewEvery has gone by and the
// conversation has more in it. While the mouse's button is held it waits:
// with the session at work the rows being marked were drawn anew under the
// mouse, which took the marking away, and nothing was copied.
func (s *session) refreshView(force bool) {
	v := s.view
	tr, ok := s.c.(transcriber)
	if v == nil || !ok {
		return
	}
	now := s.now()
	if !force && (now.Sub(v.looked) < viewEvery || v.drag && now.Sub(v.heldAt) < heldMost) {
		return
	}
	v.looked = now
	cols, _ := v.p.Size()
	changed := force
	// Laid out anew for another size, or with more or less in it, the
	// answers view stays at the lines it was at.
	at := func() {}
	if entries := tr.Transcript(); force || len(entries) != v.shown || v.answers && s.busy != v.busy {
		if v.answers && force {
			point, off, pointed := v.where(v.point)
			top, below, topped := v.where(v.p.Top())
			at = func() {
				if topped {
					v.p.ScrollTo(v.rowAt(top, below))
				}
				if pointed {
					s.pointAt(v.rowAt(point, off))
				}
			}
		}
		v.shown, v.busy = len(entries), s.busy
		pg := s.layView(v.answers, entries, cols, v.all)
		v.base, v.prompts, v.at, v.spots = pg.lines, pg.prompts, pg.at, pg.spots
		changed = true
	}
	tail := s.viewTail(cols)
	if v.answers {
		// The answers view shows no thoughts.
		tail = nil
	}
	if changed || !slices.Equal(tail, v.tail) {
		v.tail = tail
		s.keep(v.p.SetLines(append(v.base[:len(v.base):len(v.base)], tail...)...))
		at()
	}
}

// viewTail lays out the reasoning of the reply that is arriving.
func (s *session) viewTail(width int) []string {
	if s.reply.think.Len() == 0 {
		return nil
	}
	return append([]string{s.th.Quiet.Render(fit(s.m, "─ now ─", width))}, s.viewThought(s.reply.think.String(), width)...)
}

// viewThought lays out reasoning, its blank lines left out.
func (s *session) viewThought(words string, width int) []string {
	return thoughtLines(&s.th, s.m, words, width)
}

// thoughtLines is viewThought in the look th.
func thoughtLines(th *Theme, m text.Metrics, words string, width int) []string {
	var out []string
	lead := th.Quiet.Render(th.ThinkMark) + " "
	for _, l := range safeLines(words) {
		if strings.TrimSpace(l) == "" {
			continue
		}
		out = append(out, wrap(m, th.Thinking.Render(l), width, lead, "  ")...)
		lead = "  "
	}
	return out
}

// transcriptLines lays entries out at width: their lines, and the rows
// the person's prompts start at. With all, nothing is cut.
func (s *session) transcriptLines(entries []app.TranscriptEntry, width int, all bool) (lines []string, prompts []int) {
	return layTranscript(&s.th, s.m, entries, width, all, s.keyHint("transcript:toggleShowAll", "Ctrl+E"))
}

// layTranscript is transcriptLines in the look th. showAll is the key
// that shows a long part whole, named under one that is cut, or "".
func layTranscript(th *Theme, m text.Metrics, entries []app.TranscriptEntry, width int, all bool, showAll string) (lines []string, prompts []int) {
	width = max(width, 10)
	// Each call is shown with its result, which comes in the entry after
	// the reply that made the call.
	results := map[string]core.Block{}
	for _, e := range entries {
		if e.Kind != "results" {
			continue
		}
		for _, b := range e.Message.Blocks {
			if b.Type == core.BlockToolResult {
				results[b.ToolUseID] = b
			}
		}
	}
	shown := map[string]bool{}
	add := func(rows ...string) { lines = append(lines, rows...) }
	// text lays out outside text, safe to draw, a row per line of it,
	// wrapped: first leads its first row and rest the others. With prose,
	// blank lines are left out.
	rowsOf := func(words string, style func(string) string, first, rest string, prose bool) []string {
		var out []string
		lead := first
		for _, l := range safeLines(words) {
			if prose && strings.TrimSpace(l) == "" {
				continue
			}
			out = append(out, wrap(m, style(l), width, lead, rest)...)
			lead = rest
		}
		return out
	}
	quiet := func(l string) string { return th.Quiet.Render(l) }
	plain := func(l string) string { return l }
	// part is a long part, cut at viewPart rows until everything is shown.
	part := func(rows []string) []string {
		if all || len(rows) <= viewPart {
			return rows
		}
		more := "    … " + count(len(rows)-viewPart, "more line", "more lines")
		if showAll != "" {
			more += ": " + showAll + " shows all"
		}
		return append(rows[:viewPart:viewPart], quiet(more))
	}
	call := func(b core.Block) {
		add(wrap(m, th.Tool.Render(th.ToolMark)+" "+th.ToolName.Render(oneLine(b.Name)), width, "", "  ")...)
		add(part(rowsOf(viewJSON(b.Input), quiet, "    ", "    ", false))...)
		r, ok := results[b.ID]
		if !ok {
			return
		}
		shown[b.ID] = true
		style, first := plain, "  ⎿ "
		if r.IsError {
			style, first = func(l string) string { return th.Fail.Render(l) }, "  "+th.Fail.Render(th.FailMark)+" "
		}
		out := rowsOf(resultText(r), style, first, "    ", false)
		if len(out) == 0 {
			out = []string{"  ⎿ " + quiet("(nothing)")}
		}
		add(part(out)...)
	}
	for _, e := range entries {
		when := e.Time.Local().Format("15:04:05")
		switch e.Kind {
		case "prompt":
			prompts = append(prompts, len(lines))
			texts := blockTexts(e.Message)
			mark := th.Prompt.Render(th.PromptMark)
			if e.Hidden {
				mark = quiet(th.PromptMark)
			}
			if len(texts) == 0 {
				add(mark + quiet(when))
				continue
			}
			add(rowsOf(texts[0], plain, mark, strings.Repeat(" ", m.Width(th.PromptMark)), false)...)
			// The rest came with the prompt: what gnosh and the hooks added.
			for _, t := range texts[1:] {
				add(part(rowsOf(unwrapped(t), quiet, "  + ", "    ", false))...)
			}
		case "reply":
			head := when
			if e.Model != "" {
				head += th.Sep + e.Model
			}
			switch {
			case e.Stop == core.StopCancelled && e.Closed:
				head += th.Sep + "cut off when the session closed"
			case e.Stop == core.StopCancelled:
				// What arrived before the person stopped it: often a
				// thought cut off half way (spec/DECISIONS.md item 476).
				head += th.Sep + "stopped by you"
			case e.Stop == core.StopError:
				head += th.Sep + "cut off when the request failed"
			}
			add(quiet(fit(m, "─ "+head+" ─", width)))
			for _, b := range e.Message.Blocks {
				switch b.Type {
				case core.BlockThinking:
					add(thoughtLines(th, m, b.Text, width)...)
				case core.BlockText:
					md := markdown.New(markdown.Options{Width: width, Profile: th.Profile, Theme: th.Markdown, Metrics: m})
					add(append(md.Write(b.Text), md.Close()...)...)
				case core.BlockToolUse:
					call(b)
				}
			}
		case "results":
			// A result whose call the view did not show (its reply was cut
			// off), and what came with the results.
			for _, b := range e.Message.Blocks {
				switch {
				case b.Type == core.BlockToolResult && !shown[b.ToolUseID]:
					add(part(rowsOf(resultText(b), plain, quiet("  ⎿ "+oneLine(b.ToolUseID)+": "), "    ", false))...)
				case b.Type == core.BlockText:
					add(part(rowsOf(unwrapped(b.Text), quiet, "  + ", "    ", false))...)
				}
			}
		case "hook":
			for _, t := range blockTexts(e.Message) {
				add(part(rowsOf(unwrapped(t), quiet, "  hook: ", "    ", false))...)
			}
		case "notice":
			if e.Text != "" {
				label := th.NoteLabel.Render("note:")
				switch e.Level {
				case agent.LevelWarning:
					label = th.WarnLabel.Render("warning:")
				case agent.LevelError:
					label = th.ErrorLabel.Render("error:")
				}
				add(rowsOf(e.Text, plain, label+" ", "  ", true)...)
				continue
			}
			for _, t := range blockTexts(e.Message) {
				add(part(rowsOf(unwrapped(t), quiet, "  gnosh: ", "    ", false))...)
			}
		case "summary":
			add(part(rowsOf(e.Text, quiet, "※ what came before, in short: ", "  ", true))...)
		case "frame":
			switch e.Op {
			case "push":
				add(rowsOf(e.Frame+": "+e.Label, quiet, "⇥ step ", "  ", true)...)
			case "pop":
				add(rowsOf(e.Frame+" done: "+e.Text, quiet, "⇤ step ", "  ", true)...)
			case "aside":
				add(rowsOf(e.Label, quiet, "⋯ a side question left what the model is sent: ", "  ", true)...)
			case "move":
				add(rowsOf(e.Frame+" is now "+e.Text, quiet, "⇄ step ", "  ", true)...)
			default:
				add(quiet(fit(m, "⋯ older work slid out of what the model is sent", width)))
			}
		}
	}
	return lines, prompts
}

// unwrapped is a text gnosh added, without the marker around it (the
// <gnosh> of prompt.Open and Close, or mem's own <mem>): the label beside
// it in the view already says whose it is. A text that is more than one
// marked piece is left as it is.
func unwrapped(s string) string {
	t := strings.TrimSpace(s)
	if u, ok := unwrapOne(t); ok {
		return u
	}
	// Several paragraphs, some of them gnosh's own whole, as the notice of
	// a stop is: gnosh's words, the model's thought, and gnosh's line where
	// it ends (spec/DECISIONS.md item 476). Each of gnosh's is shown
	// without its marker; the rest as they are.
	if strings.HasPrefix(t, "<gnosh>") && strings.Contains(t, "\n\n") {
		parts := strings.Split(t, "\n\n")
		changed := false
		for i, p := range parts {
			if u, ok := unwrapOne(p); ok {
				parts[i], changed = u, true
			}
		}
		if changed {
			return strings.Join(parts, "\n\n")
		}
	}
	return s
}

// unwrapOne is t without gnosh's (or mem's) marker, when t is one text
// inside it, whole.
func unwrapOne(t string) (string, bool) {
	for _, tag := range []string{"gnosh", "mem"} {
		open, end := "<"+tag+">", "</"+tag+">"
		if strings.HasPrefix(t, open) && strings.HasSuffix(t, end) {
			if inner := t[len(open) : len(t)-len(end)]; !strings.Contains(inner, end) {
				return strings.TrimSpace(inner), true
			}
		}
	}
	return t, false
}

// blockTexts are the texts of a message's text blocks.
func blockTexts(m core.Message) []string {
	var out []string
	for _, b := range m.Blocks {
		if b.Type == core.BlockText && strings.TrimSpace(b.Text) != "" {
			out = append(out, b.Text)
		}
	}
	return out
}

// resultText is what a tool result says, its pictures named.
func resultText(b core.Block) string {
	var parts []string
	for _, c := range b.Content {
		switch c.Type {
		case core.BlockText:
			parts = append(parts, c.Text)
		case core.BlockImage:
			parts = append(parts, "[a picture, "+c.MediaType+"]")
		}
	}
	return strings.Join(parts, "\n")
}

// viewJSON is a call's input laid out to be read, a field to a line.
func viewJSON(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Indent(&b, raw, "", "  ") != nil {
		return string(raw)
	}
	return b.String()
}
