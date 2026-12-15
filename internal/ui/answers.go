package ui

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/markdown"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// The answers view (Ctrl+Q): the answer to the person's last prompt, on
// the whole screen, with nothing in the way (spec/DECISIONS.md item 442).
// Jae, 13 December 2026: "there's no way for me to figure out what
// the answer was for my last prompt when there's a lot of noise. claude
// code does this thing where you can see the last prompt on top, it's
// sticky as you scroll... that's good but i wish it was easier than
// that because you still need to scroll right to find it".
//
// The view is the transcript view's screen (term.OpenView) with less in
// it. It opens with the last prompt the person typed at its top. Under
// each prompt of theirs stands what came of it: every turn from that
// prompt to their next, the turn their prompt began first, then each
// turn something else woke (a background command that ended, a
// schedule, the session working on while they were away), under a line
// that says when and why. Each turn shows the model's last words, which
// are its answer, after one line that sums up its calls and how long it
// worked. The words the model wrote between calls, its thoughts and the
// calls themselves are left out: Ctrl+E shows all the model's words,
// and Ctrl+O shows the whole transcript at the same prompt. { and } go
// between the person's prompts, and Ctrl+Q, q or Esc go back.

// typedPrompt reports whether e is a prompt the person typed: not one gnosh
// sent for itself, nor one a schedule, a loop or a run's first prompt
// sent for them.
func typedPrompt(e app.TranscriptEntry) bool {
	return e.Kind == "prompt" && agent.Prompt{Hidden: e.Hidden, Source: e.Source}.Typed()
}

// answerTurn is one turn of what came of a prompt, as the answers view
// shows it.
type answerTurn struct {
	// why says what began a turn the person's prompt did not: the first
	// line of the note or prompt that woke it. "" for the turn their
	// prompt began.
	why string
	// from and to are when the turn began and when it last wrote.
	from, to time.Time
	// words are the texts of its replies, in order: the last is its answer.
	words []string
	// calls sums up the calls it made.
	calls fold
	// warnings are what gnosh warned the person of during it, and how
	// much each mattered.
	warnings []app.TranscriptEntry
	// ended says its last reply made no call: the model had finished.
	ended bool
}

// onItsOwn is why a turn began when nothing the session file holds says.
const onItsOwn = "on its own"

// answerAsk is a prompt the person typed and the turns that came of it.
type answerAsk struct {
	// at is the prompt's place in the entries.
	at    int
	turns []answerTurn
}

// answerAsks reads the conversation as the answers view shows it: a prompt
// the person typed, and every turn until their next. Turns are told apart
// by the ids the session file gives them; in a file that has none, a
// note or a prompt the person did not type, after a reply that made no
// call, begins a turn, as it is what woke the model. A turn is kept once
// the model wrote in it, or gnosh warned of something in it: what rides
// in front of the person's next prompt (the instruction files that go
// with a first prompt) begins none. What came before the person's first
// prompt is left out.
func answerAsks(entries []app.TranscriptEntry) []answerAsk {
	failed := map[string]bool{}
	for _, e := range entries {
		if e.Kind != "results" {
			continue
		}
		for _, b := range e.Message.Blocks {
			if b.Type == core.BlockToolResult && b.IsError {
				failed[b.ToolUseID] = true
			}
		}
	}
	var asks []answerAsk
	// cur is the turn the model last wrote in; pend one begun that it has
	// not written in yet; turn the id of the last of them, and why what a
	// note told between turns says began the next.
	var cur, pend *answerTurn
	turn, why := "", ""
	for i, e := range entries {
		if typedPrompt(e) {
			asks = append(asks, answerAsk{at: i, turns: []answerTurn{{from: e.Time, to: e.Time}}})
			a := &asks[len(asks)-1]
			cur, pend, turn, why = &a.turns[0], nil, e.Turn, ""
			continue
		}
		if cur == nil {
			continue
		}
		a := &asks[len(asks)-1]
		// What began the turn e may begin: a note or a prompt the person
		// did not type.
		starter := ""
		if e.Kind == "prompt" || e.Kind == "notice" && e.Text == "" {
			if texts := blockTexts(e.Message); len(texts) > 0 {
				starter = wokeBy(e.Source, texts[0])
			}
		}
		begin := func(w string) {
			if w == "" {
				w = onItsOwn
			}
			pend = &answerTurn{why: w, from: e.Time, to: e.Time}
		}
		switch {
		case e.Turn != "" && e.Turn != turn && (turn != "" || cur.ended):
			// A turn of its own begins.
			begin(firstNonEmpty(why, starter))
			turn, why = e.Turn, ""
		case e.Turn != "" && e.Turn == turn:
			// The turn goes on. What began it may come after a notice
			// that opened it.
			if t := pend; t != nil && t.why == onItsOwn && starter != "" {
				t.why = starter
			}
		case e.Turn != "":
			// The file has ids from here on.
			turn = e.Turn
		case turn == "" && cur.ended && starter != "":
			// No ids in the file: a note or a prompt after the model had
			// finished woke it.
			if pend == nil {
				begin(starter)
			}
			continue
		case turn != "":
			// A note told between turns: it says why the next one began.
			why = firstNonEmpty(why, starter)
		}
		warned := e.Kind == "notice" && e.Text != "" && (e.Level == agent.LevelWarning || e.Level == agent.LevelError)
		if pend != nil && (e.Kind == "reply" || e.Kind == "results" || warned) {
			a.turns = append(a.turns, *pend)
			cur, pend = &a.turns[len(a.turns)-1], nil
		}
		switch {
		case e.Kind == "reply":
			cur.to = e.Time
			if t := strings.TrimSpace(strings.Join(blockTexts(e.Message), "\n\n")); t != "" {
				cur.words = append(cur.words, t)
			}
			cur.ended = true
			for _, b := range e.Message.Blocks {
				if b.Type != core.BlockToolUse {
					continue
				}
				cur.ended = false
				cur.calls.addCall(b.Name, failed[b.ID], editedPath(b.Input))
			}
		case e.Kind == "results":
			cur.to = e.Time
		case warned:
			cur.warnings = append(cur.warnings, e)
		}
	}
	return asks
}

// wokeBy says in a few words what a note or a prompt the person did not
// type says, as the line over the turn it began: its first sentence, after
// who sent it where the sentence does not say. The session's work while
// the person is away is named so, its long prompt left out.
func wokeBy(source, words string) string {
	if source == app.SourceAway {
		return "on its own, while you were away"
	}
	first, _ := firstLine(unwrapped(words))
	if i := strings.Index(first, ". "); i >= 0 {
		first = first[:i+1]
	}
	switch {
	case first == "":
		return ""
	case source == "" || source == "note" || source == app.SourceTaskNotification || source == "pace":
		// Notes that say for themselves what they are.
		return first
	}
	return source + ": " + first
}

// editedPath is the file an edit's input names, or "".
func editedPath(input json.RawMessage) string {
	var in struct {
		Path string `json:"file_path"`
		Nb   string `json:"notebook_path"`
	}
	if json.Unmarshal(input, &in) != nil {
		return ""
	}
	if in.Path != "" {
		return in.Path
	}
	return in.Nb
}

// layAnswers lays out the answers view at width: its lines, the rows the
// person's prompts start at, and where each of those prompts is in the
// entries. With all, every word the model wrote is shown, and nothing is
// cut. working says the session is at work now: the last turn may not
// have its answer yet. now is the time the view is drawn at, to give a
// day with the times of other days.
func layAnswers(th *Theme, m text.Metrics, entries []app.TranscriptEntry, width int, all, working bool, now time.Time, showAll string) (lines []string, prompts, at []int) {
	width = max(width, 10)
	add := func(rows ...string) { lines = append(lines, rows...) }
	gap := func() {
		if len(lines) > 0 && lines[len(lines)-1] != "" {
			add("")
		}
	}
	quiet := func(l string) string { return th.Quiet.Render(l) }
	when := func(t time.Time) string {
		t = t.Local()
		if y, mo, d := t.Date(); now.IsZero() || !sameDay(now.Local(), y, mo, d) {
			return t.Format("Jan 2 15:04")
		}
		return t.Format("15:04")
	}
	answer := func(words string) {
		md := markdown.New(markdown.Options{Width: width, Profile: th.Profile, Theme: th.Markdown, Metrics: m})
		rows := append(md.Write(words), md.Close()...)
		for len(rows) > 0 && strings.TrimSpace(text.Strip(rows[len(rows)-1])) == "" {
			rows = rows[:len(rows)-1]
		}
		for len(rows) > 0 && strings.TrimSpace(text.Strip(rows[0])) == "" {
			rows = rows[1:]
		}
		add(rows...)
	}
	asks := answerAsks(entries)
	for n, a := range asks {
		gap()
		prompts = append(prompts, len(lines))
		at = append(at, a.at)
		head := when(entries[a.at].Time) + th.Sep + "your prompt"
		if len(asks) > 1 {
			head += " " + grouped(n+1) + " of " + grouped(len(asks))
		}
		add(quiet(fit(m, "─ "+head+" ─", width)))
		mark := th.Prompt.Render(th.PromptMark)
		indent := strings.Repeat(" ", m.Width(th.PromptMark))
		typed := ""
		if texts := blockTexts(entries[a.at].Message); len(texts) > 0 {
			typed = texts[0]
		}
		plines := safeLines(typed)
		cut := 0
		if !all && len(plines) > viewPart {
			plines, cut = plines[:viewPart], len(plines)-viewPart
		}
		for i, l := range plines {
			first := indent
			if i == 0 {
				first = mark
			}
			add(wrap(m, th.PromptText.Render(l), width, first, indent)...)
		}
		if len(plines) == 0 {
			add(mark)
		}
		if cut > 0 {
			more := "… " + count(cut, "more line", "more lines")
			if showAll != "" {
				more += ": " + showAll + " shows all"
			}
			add(wrap(m, quiet(more), width, indent, indent)...)
		}
		for j, t := range a.turns {
			last := n == len(asks)-1 && j == len(a.turns)-1
			if j > 0 {
				gap()
				add(quiet(fit(m, "─ "+when(t.from)+th.Sep+oneLine(t.why)+" ─", width)))
			}
			if !t.calls.empty() {
				if j == 0 {
					gap()
				}
				line := foldWords(th, &t.calls, false)
				if d := t.to.Sub(t.from); d >= time.Second {
					line += quiet(th.Sep + span(d))
				}
				add(wrap(m, line, width, "", "  ")...)
			}
			shown := t.words
			if !all && len(shown) > 1 {
				shown = shown[len(shown)-1:]
			}
			for _, w := range shown {
				gap()
				answer(w)
			}
			for _, w := range t.warnings {
				label := th.WarnLabel.Render("warning:")
				if w.Level == agent.LevelError {
					label = th.ErrorLabel.Render("error:")
				}
				gap()
				add(wrap(m, label+" "+oneLine(w.Text), width, "", "  ")...)
			}
			switch {
			case last && working:
				gap()
				add(quiet("… the session is still at work on it"))
			case len(t.words) == 0:
				gap()
				add(quiet("(no words from the model)"))
			}
		}
	}
	return lines, prompts, at
}

// sameDay reports whether t falls on the day y, mo, d.
func sameDay(t time.Time, y int, mo time.Month, d int) bool {
	ty, tm, td := t.Date()
	return ty == y && tm == mo && td == d
}

// promptsAt is where layTranscript's prompts are in the entries: the
// entry of each of the rows it gives, in order.
func promptsAt(entries []app.TranscriptEntry) []int {
	var at []int
	for i, e := range entries {
		if e.Kind == "prompt" {
			at = append(at, i)
		}
	}
	return at
}

// toggleAnswers shows the answer to the person's last prompt, in the
// answers view; from the transcript view it goes over to the answers
// view, and in the answers view it closes it. (Item 445 scrolled tmux's
// own history instead, where gnosh runs in tmux; that is the answers
// view's t now, item 446.)
func (s *session) toggleAnswers() {
	switch {
	case s.view != nil && s.view.answers:
		s.closeView()
	case s.view != nil:
		s.switchView(true)
	default:
		s.openAnswers()
	}
}

// viewEntry is where the prompt the open view is at is in the
// conversation's entries: the last prompt at or above its top row, or the
// last prompt of all when the view is at its end, where the last prompt
// may stand lower than the top; the first prompt when the view is above
// them all, and -1 when it shows none.
func (s *session) viewEntry() int {
	v := s.view
	if v == nil {
		return -1
	}
	entry := -1
	top, end := v.p.Top(), v.p.Back() == 0
	for i, row := range v.prompts {
		if (row <= top || end) && i < len(v.at) {
			entry = v.at[i]
		}
	}
	if entry < 0 && len(v.at) > 0 {
		entry = v.at[0]
	}
	return entry
}

// viewTo scrolls the open view to the prompt at entry of the
// conversation, or to the last of the person's before it; to the first
// when entry is before them all.
func (s *session) viewTo(entry int) {
	v := s.view
	if v == nil || len(v.prompts) == 0 {
		return
	}
	row := v.prompts[0]
	for i, e := range v.at {
		if i < len(v.prompts) && entry >= 0 && e <= entry {
			row = v.prompts[i]
		}
	}
	v.p.ScrollTo(row)
	s.dirty = true
}

// copyAnswer puts the answer to the prompt the answers view is at on the
// person's clipboard, as the model wrote it: the last words of each turn
// under that prompt, the turn it began first. It is for an answer longer
// than the screen, and for one wanted without the line breaks the screen
// puts in it.
func (s *session) copyAnswer() {
	tr, ok := s.c.(transcriber)
	if s.view == nil || !ok {
		return
	}
	entry := s.viewEntry()
	for _, a := range answerAsks(tr.Transcript()) {
		if a.at != entry {
			continue
		}
		var parts []string
		for _, t := range a.turns {
			if len(t.words) > 0 {
				parts = append(parts, t.words[len(t.words)-1])
			}
		}
		if len(parts) == 0 {
			s.flash("That prompt has no answer in words to copy.")
			return
		}
		words := strings.Join(parts, "\n\n")
		if err := s.host.copy(words); err != nil {
			s.flash("The answer could not be copied: " + err.Error())
			return
		}
		s.flash("Copied the answer: " + count(len([]rune(words)), "character", "characters") + ".")
		return
	}
}

// muxPane is the pane of the terminal multiplexer gnosh runs in (tmux).
// It keeps the conversation's rows as gnosh drew them, and shows them
// scrolled back in its own copy mode, where the person selects, copies
// and scrolls as they do anywhere in it (Jae, 13 December 2026, of the
// answers view on a machine at home: "i can't select.. and i should be
// able to scroll to that part of the thread... and i should also be able
// to copy paste from ctrl-q").
type muxPane interface {
	// history is every row the pane keeps, oldest first and the rows of
	// its screen last, and how many of them are above the screen.
	history() (rows []string, above int, err error)
	// scrollBack shows the pane in its copy mode, back rows from the end
	// of its history, with note on the multiplexer's status line.
	scrollBack(back int, note string) error
}

// jumpNote is what tmux's status line says when the answers view's t has
// scrolled the conversation itself back to a prompt and its answer.
const jumpNote = "Your prompt and its answer, in the thread. q or Esc goes back to gnosh."

// threadAtPrompt leaves the answers view for the conversation itself, at
// the prompt the view is at: the answers view's t ("i should be able to
// scroll to that part of the thread"). Where gnosh runs in tmux, the view
// closes and tmux's own history is scrolled back to the prompt
// (jumpToAsk), where selecting, copying and scrolling are tmux's. Outside
// tmux gnosh cannot scroll the terminal, and when the rows have left
// tmux's history there is nothing to scroll to: then the whole transcript
// is shown at the same prompt, which is the conversation with nothing
// left out.
func (s *session) threadAtPrompt() {
	tr, ok := s.c.(transcriber)
	if s.view == nil || !ok {
		return
	}
	entry := s.viewEntry()
	entries := tr.Transcript()
	var ask *answerAsk
	for _, a := range answerAsks(entries) {
		if a.at == entry {
			ask = &a
			break
		}
	}
	if ask == nil {
		return
	}
	if s.host.mux() == nil || s.view.panel {
		s.switchView(false)
		s.flash("gnosh cannot scroll this terminal for you: this is the whole conversation at that prompt.")
		return
	}
	s.closeView()
	// (The conversation is drawn again first: tmux reads its rows.)
	s.frame()
	if s.jumpToAsk(*ask, entries) {
		return
	}
	s.openViewAs(false)
	s.viewTo(entry)
	s.flash("That prompt's rows have left tmux's history: this is the whole conversation at it.")
}

// jumpToAsk scrolls the multiplexer gnosh runs in back to a prompt of the
// person's and the answer to it, in the conversation itself, and reports
// whether it did. The prompt is found as gnosh drew it, its first row
// starting with the prompt mark and its first words; the answer, the
// first row after it that starts with the first words of the model's
// last words to it. The prompt goes to the top when the answer starts in
// the top third of the screen under it, else the row over the answer
// does. Outside a multiplexer, or when the rows have left its history, it
// does nothing.
func (s *session) jumpToAsk(a answerAsk, entries []app.TranscriptEntry) bool {
	mp := s.host.mux()
	if mp == nil || a.at < 0 || a.at >= len(entries) {
		return false
	}
	typed := ""
	if texts := blockTexts(entries[a.at].Message); len(texts) > 0 {
		typed = texts[0]
	}
	rows, above, err := mp.history()
	if err != nil || len(rows) == 0 {
		return false
	}
	// The live region's rows, at the bottom, are not the conversation.
	end := max(len(rows)-s.liveHeight, 0)
	p := promptRow(rows[:end], s.th.PromptMark, typed)
	if p < 0 {
		return false
	}
	top := p
	if words := answerWords(a); words != "" {
		if r := answerRow(rows[:end], p+1, s.answerKey(words)); r >= 0 && r-p > s.rows/3 {
			top = max(p, r-1)
		}
	}
	if err := mp.scrollBack(max(above-top, 0), jumpNote); err != nil {
		return false
	}
	return true
}

// answerWords are the model's last words to a prompt of the person's: of
// the turn their prompt began, or of the first turn after it that has
// any.
func answerWords(a answerAsk) string {
	for _, t := range a.turns {
		if len(t.words) > 0 {
			return t.words[len(t.words)-1]
		}
	}
	return ""
}

// answerKey is what the first row of words starts with as gnosh draws
// them: their first line laid out as the answer is, without its look.
func (s *session) answerKey(words string) string {
	md := markdown.New(markdown.Options{Width: max(s.cols, 20), Profile: s.th.Profile, Theme: s.th.Markdown, Metrics: s.m})
	for _, l := range append(md.Write(words), md.Close()...) {
		if k := squeeze(text.Strip(l)); k != "" {
			return k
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

// startsWith reports whether row starts with the first keyRunes
// characters of key, both squeezed.
func startsWith(row, key string) bool {
	if r := []rune(key); len(r) > keyRunes {
		key = string(r[:keyRunes])
	}
	return key != "" && strings.HasPrefix(squeeze(row), key)
}

// promptRow is the last row that starts as a prompt of typed was drawn:
// the prompt mark, then the first words of its first line; or -1.
func promptRow(rows []string, mark, typed string) int {
	first, _ := firstLine(typed)
	key := squeeze(mark + first)
	if first == "" {
		return -1
	}
	for i := len(rows) - 1; i >= 0; i-- {
		if startsWith(rows[i], key) {
			return i
		}
	}
	return -1
}

// answerRow is the first row from from on that starts with key, or -1.
func answerRow(rows []string, from int, key string) int {
	for i := from; i < len(rows); i++ {
		if startsWith(rows[i], key) {
			return i
		}
	}
	return -1
}

// openAnswers takes the screen for the answers view, at the last prompt
// the person typed. With no prompt of theirs yet there is nothing to show,
// and it says so.
func (s *session) openAnswers() {
	tr, ok := s.c.(transcriber)
	if !ok {
		s.flash("The answers view (Ctrl+Q) is not joined to this build.")
		return
	}
	asked := false
	for _, e := range tr.Transcript() {
		if typedPrompt(e) {
			asked = true
			break
		}
	}
	if !asked {
		s.flash("Nothing you typed has an answer yet: there is no prompt of yours in this session.")
		return
	}
	s.openViewAs(true)
	if v := s.view; v != nil && len(v.prompts) > 0 {
		v.p.ScrollTo(v.prompts[len(v.prompts)-1])
	}
}

// switchView turns the open view into the answers view or the whole
// transcript, at the prompt it was at: the last prompt at or above its top
// row, or the last prompt of all when the view is at its end, where the
// last prompt may stand lower than the top.
func (s *session) switchView(answers bool) {
	v := s.view
	if v == nil || v.answers == answers {
		return
	}
	entry := s.viewEntry()
	v.answers = answers
	v.drag = false
	v.p.ClearSelection()
	s.keep(v.p.SetMouse(s.viewReportsMouse(answers)))
	s.refreshView(true)
	// The same prompt, or the last of the person's before it; the first
	// when the view was above every prompt.
	s.viewTo(entry)
	s.dirty = true
}

// viewReportsMouse says whether the terminal reports the mouse to a view:
// to the transcript view always, as Claude Code's does, and to the
// answers view where gnosh runs in tmux. Reported, the wheel scrolls the
// view and a drag marks text in gnosh's own selection, which is copied
// when the button is let go (viewMouse). Not reported, the terminal's own
// selection works on the view, and the wheel scrolls it where the
// terminal sends arrow keys on a whole screen (item 445). Inside tmux
// with its mouse on that is no choice: tmux keeps a wheel the program
// does not ask for and shows its own history of a whole screen, rows of
// the conversation and of the view mixed (seen on tmux 3.4, 15 December
// 2026), so there the answers view takes the mouse and selects itself.
func (s *session) viewReportsMouse(answers bool) bool {
	return !answers || s.host.mux() != nil
}
