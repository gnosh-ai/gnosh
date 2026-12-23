package ui

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/markdown"
	"github.com/gnosh-ai/gnosh/internal/prompt"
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
//
// The turns something else woke were the spam on the page (Jae, 19
// December 2026: "ctrl-q shows spam"; spec/DECISIONS.md item 463): a
// session that watches an inbox or a command, or works on while its person
// is away, starts dozens of them between two prompts of theirs, and the
// answer was lost among them again. So under each prompt the view shows
// the turn the prompt began and the newest turn after it, and the turns in
// between are one line that counts them and says when they were (Ctrl+E
// shows them). Turns under way as the view opens, or begun since, are
// added at its end as before.
//
// Most of the time the session is at work while the view is read, and then
// the view did none of what it is for (Jae, 17 December 2026, of gnosh
// 1.7.0: "i still can't copy paste or jump to location from ctrl-q in
// gnosh"; spec/DECISIONS.md item 452). So:
//
//   - A question asked while the session works has its answer in the
//     model's first words after it, not in its last: the first are shown
//     too (answerTurn.texts).
//   - What the view shows stays where it is. The turn under way and those
//     after it are added to at their end, nothing above changes, and while
//     the mouse's button is held nothing is drawn anew (refreshView): the
//     model's newest words took the place of the ones being marked, and the
//     marking with them, so that a drag at a hand's speed copied nothing.
//   - The view is at one line, shown underlined: the prompt it opened at,
//     the one { or } went to, or the line that was clicked. c copies the
//     answer it belongs to, and Enter goes to it in the conversation itself
//     (inthread.go), as a click on the line that heads a prompt or an
//     answer does.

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
	// mid says the prompt came while the turn ran: the model's first words
	// after it are what it answered in passing, before it worked on.
	mid bool
}

// texts are the places in words of the texts the view shows of the turn.
// The last is its answer. Two kinds of turn show their first as well: one
// the prompt came in the middle of, and one that is live, which was under
// way when the view was opened or began after that. Of a live turn the
// texts from the one that was its last then are shown, so that what was on
// the page stays on it; seen is how many it had then. With all, every text
// is shown.
func (t *answerTurn) texts(all, live bool, seen int) []int {
	n := len(t.words)
	from := n - 1
	switch {
	case all:
		from = 0
	case live:
		from = min(max(seen-1, 0), n-1)
	}
	var out []int
	if from > 0 && (t.mid || live) {
		out = append(out, 0)
	}
	for i := max(from, 0); i < n; i++ {
		out = append(out, i)
	}
	return out
}

// onItsOwn is why a turn began when nothing the session file holds says.
const onItsOwn = "on its own"

// answerAsk is a prompt the person typed and the turns that came of it.
type answerAsk struct {
	// at is the prompt's place in the entries.
	at    int
	turns []answerTurn
}

// pagePlace is where the conversation stood when the answers view was
// opened: the turn that was under way, or else the one that comes next,
// under which prompt, and how many texts the model had written in it.
// under says a turn was under way.
type pagePlace struct {
	ask, turn, texts int
	under            bool
}

// placeNow is where the conversation stands: working says the session is at
// work.
func placeNow(asks []answerAsk, working bool) pagePlace {
	if len(asks) == 0 {
		return pagePlace{}
	}
	a := len(asks) - 1
	turns := asks[a].turns
	if j := len(turns) - 1; working && !turns[j].ended {
		return pagePlace{a, j, len(turns[j].words), true}
	}
	return pagePlace{a, len(turns), 0, false}
}

// newest is which of the nth ask's turns was its newest at the place: the
// one under way there, or the last that had ended. turns is how many the
// ask has now. -1 when the ask came after the place, as all its turns did.
func (p pagePlace) newest(n, turns int) int {
	switch {
	case n < p.ask:
		return turns - 1
	case n > p.ask:
		return -1
	case p.under:
		return p.turn
	}
	return p.turn - 1
}

// folds says whether the answers view folds the nth ask's jth turn into the
// one line that counts the turns gnosh began on its own (spec/DECISIONS.md
// item 463). It shows the turn the person's prompt began, the newest turn
// as the conversation stood when the view was opened, and those under way
// then or begun since, which the view adds at its end; with all, every
// turn.
func (p pagePlace) folds(n, j, turns int, all bool) bool {
	if all || j == 0 || j == p.newest(n, turns) {
		return false
	}
	live, _ := p.live(n, j)
	return !live
}

// live says whether the nth ask's jth turn was under way at the place or
// came after it, and how many texts it had there.
func (p pagePlace) live(n, j int) (live bool, seen int) {
	switch {
	case n == p.ask && j == p.turn:
		return true, p.texts
	case n > p.ask || n == p.ask && j > p.turn:
		return true, 0
	}
	return false, 0
}

// pageSpot is a part of the answers view: a prompt of the person's or one of
// the model's texts after it, or the line that heads either.
type pageSpot struct {
	// row is the view's row the part starts at.
	row int
	// entry is the prompt's place in the conversation's entries, and text
	// which of the model's texts since that prompt the part is, from 0; -1
	// for the prompt itself.
	entry, text int
	// head says the part is the line over the prompt or over the text.
	head bool
}

// where is the part of the answers view that shows row, and how many rows
// below the part's first it is.
func (v *transcriptView) where(row int) (spot pageSpot, off int, ok bool) {
	for _, s := range v.spots {
		if s.row > row {
			break
		}
		spot, off, ok = s, row-s.row, true
	}
	return spot, off, ok
}

// rowAt is the row that shows what row off of spot showed before the view
// was laid out anew, or as near to it as the part still reaches.
func (v *transcriptView) rowAt(spot pageSpot, off int) int {
	for i, s := range v.spots {
		if s.entry != spot.entry || s.text != spot.text || s.head != spot.head {
			continue
		}
		end := len(v.base)
		if i+1 < len(v.spots) {
			end = v.spots[i+1].row
		}
		return min(s.row+off, max(end-1, s.row))
	}
	// (Its text is not shown any more: its prompt is the nearest.)
	for _, s := range v.spots {
		if s.entry == spot.entry {
			return s.row
		}
	}
	return -1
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
		if e.Kind == "notice" && e.Source == app.StoppedSource {
			// gnosh's notice that the reply before was stopped, which
			// rides in front of the next prompt: it begins no turn and
			// says nothing of what began one (spec/DECISIONS.md item 476).
			continue
		}
		if typedPrompt(e) {
			// (In a file without ids, a turn whose last reply made a call was
			// still under way. A turn that only a note in front of this
			// prompt began, such as gnosh's notice that the reply before
			// was stopped, which the model has not written in, is this
			// prompt's own: spec/DECISIONS.md item 476.)
			mid := cur != nil && pend == nil && (e.Turn != "" && e.Turn == turn || e.Turn == "" && !cur.ended)
			asks = append(asks, answerAsk{at: i, turns: []answerTurn{{from: e.Time, to: e.Time, mid: mid}}})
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

// What the screen says of a turn the session started on its own: when it
// goes by a standing order (ownOrdered), nothing of the person's being away,
// since such a turn may start as they read the answer to their own.
const (
	ownTurn    = "on its own"
	ownOrdered = ownTurn + ", as you told it to"
)

// wokeBy says in a few words what a note or a prompt the person did not
// type says, as the line over the turn it began: its first sentence, after
// who sent it where the sentence does not say. The session's work while
// the person is away is named so, its long prompt left out.
func wokeBy(source, words string) string {
	if source == app.SourceAway {
		if prompt.AwayOrdered(words) {
			return ownOrdered
		}
		return ownTurn + ", while you were away"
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

// pageLook is how the answers view is laid out.
type pageLook struct {
	// width is the screen's. all shows every word the model wrote and cuts
	// nothing.
	width int
	all   bool
	// working says the session is at work now: the last turn may not have
	// its answer yet. place is where the conversation stood when the view
	// was opened.
	working bool
	place   pagePlace
	// now is the time the view is drawn at, to give a day with the times of
	// other days.
	now time.Time
	// showAll is the key that shows everything, "" for none, and click what
	// the line over each prompt says of a click on it, "" where the mouse
	// is not reported.
	showAll, click string
}

// page is a view as it is laid out: its lines, the rows the person's prompts
// start at, where each of those prompts is in the entries, and, of the
// answers view, its parts in the order of their rows.
type page struct {
	lines       []string
	prompts, at []int
	spots       []pageSpot
}

// layAnswers lays out the answers view.
func layAnswers(th *Theme, m text.Metrics, entries []app.TranscriptEntry, o pageLook) page {
	var pg page
	width, all := max(o.width, 10), o.all
	add := func(rows ...string) { pg.lines = append(pg.lines, rows...) }
	gap := func() {
		if n := len(pg.lines); n > 0 && pg.lines[n-1] != "" {
			add("")
		}
	}
	// spot says that a part begins at the next row.
	spot := func(entry, text int, head bool) {
		pg.spots = append(pg.spots, pageSpot{row: len(pg.lines), entry: entry, text: text, head: head})
	}
	quiet := func(l string) string { return th.Quiet.Render(l) }
	when := func(t time.Time) string {
		t = t.Local()
		if y, mo, d := t.Date(); o.now.IsZero() || !sameDay(o.now.Local(), y, mo, d) {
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
		pg.prompts = append(pg.prompts, len(pg.lines))
		pg.at = append(pg.at, a.at)
		head := when(entries[a.at].Time) + th.Sep + "your prompt"
		if len(asks) > 1 {
			head += " " + grouped(n+1) + " of " + grouped(len(asks))
		}
		if o.click != "" {
			head += th.Sep + o.click
		}
		spot(a.at, -1, true)
		add(quiet(fit(m, "─ "+head+" ─", width)))
		spot(a.at, -1, false)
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
			if o.showAll != "" {
				more += ": " + o.showAll + " shows all"
			}
			add(wrap(m, quiet(more), width, indent, indent)...)
		}
		// (texts counts the model's texts since the prompt, over its turns.)
		texts := 0
		// folded are the turns gnosh began on its own that are left out, in
		// a row: how many, when the first and the last began, and where the
		// first text among them is, -1 for none.
		var folded struct {
			n           int
			first, last time.Time
			text        int
		}
		// unfold writes the line that stands for the turns left out.
		unfold := func() {
			if folded.n == 0 {
				return
			}
			gap()
			if folded.text >= 0 {
				spot(a.at, folded.text, true)
			}
			times := when(folded.first)
			if l := when(folded.last); l != times {
				if y, mo, d := folded.first.Local().Date(); sameDay(folded.last.Local(), y, mo, d) {
					// (The day once.)
					l = folded.last.Local().Format("15:04")
				}
				times += " to " + l
			}
			line := times + th.Sep + count(folded.n, "turn", "turns") + " gnosh began on its own"
			if o.showAll != "" {
				them := "them"
				if folded.n == 1 {
					them = "it"
				}
				line += th.Sep + o.showAll + " shows " + them
			}
			add(quiet(fit(m, "─ "+line+" ─", width)))
			folded.n = 0
		}
		for j, t := range a.turns {
			if o.place.folds(n, j, len(a.turns), all) {
				if folded.n == 0 {
					folded.first, folded.text = t.from, -1
				}
				folded.n++
				folded.last = t.from
				if folded.text < 0 && len(t.words) > 0 {
					folded.text = texts
				}
				texts += len(t.words)
				continue
			}
			unfold()
			last := n == len(asks)-1 && j == len(a.turns)-1
			live, seen := o.place.live(n, j)
			shown := t.texts(all, live, seen)
			if j > 0 {
				gap()
				if len(shown) > 0 {
					spot(a.at, texts+shown[0], true)
				}
				add(quiet(fit(m, "─ "+when(t.from)+th.Sep+oneLine(t.why)+" ─", width)))
			}
			word := func(i int) {
				gap()
				spot(a.at, texts+i, false)
				answer(t.words[i])
			}
			// The calls are summed up where they were made: before the
			// answer, or after the first words where those are shown too.
			first := !all && (t.mid || live) && len(shown) > 0
			if first {
				word(shown[0])
				shown = shown[1:]
			}
			left := 0
			if first && len(shown) > 0 {
				left = shown[0] - 1
			}
			if !t.calls.empty() || left > 0 {
				if j == 0 || first {
					gap()
				}
				line := foldWords(th, &t.calls, false)
				if d := t.to.Sub(t.from); d >= time.Second {
					line += quiet(th.Sep + span(d))
				}
				if left > 0 {
					more := count(left, "more text", "more texts") + " in between"
					if o.showAll != "" {
						more += " (" + o.showAll + ")"
					}
					line += quiet(th.Sep + more)
				}
				add(wrap(m, line, width, "", "  ")...)
			}
			for _, i := range shown {
				word(i)
			}
			texts += len(t.words)
			for _, w := range t.warnings {
				label := th.WarnLabel.Render("warning:")
				if w.Level == agent.LevelError {
					label = th.ErrorLabel.Render("error:")
				}
				gap()
				add(wrap(m, label+" "+oneLine(w.Text), width, "", "  ")...)
			}
			switch {
			case last && o.working:
				gap()
				add(quiet("… the session is still at work on it"))
			case len(t.words) == 0:
				gap()
				add(quiet("(no words from the model)"))
			}
		}
		unfold()
	}
	return pg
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

// pointAt makes row the line the answers view is at: Enter goes to it in
// the conversation, c copies the answer it belongs to, and { and } go on
// from it. It is shown underlined. With -1 the view is at no line but at
// what its top row shows.
func (s *session) pointAt(row int) {
	v := s.view
	if v == nil || !v.answers {
		return
	}
	v.point = row
	s.keep(v.p.Point(row))
	s.dirty = true
}

// viewRow is the row the open view is at: the match the find bar is at, or the
// line the answers view points at, while the screen shows it, else the last
// prompt's when the view is at its end, where that prompt may stand lower than
// the top, else its top row.
func (s *session) viewRow() int {
	v := s.view
	if f := v.find; f != nil && f.at != nil {
		if row, _ := f.span(); v.p.Shows(row) {
			return row
		}
	}
	if v.answers && v.point >= 0 && v.p.Shows(v.point) {
		return v.point
	}
	top := v.p.Top()
	if n := len(v.prompts); n > 0 && v.p.Back() == 0 {
		return max(v.prompts[n-1], top)
	}
	return top
}

// viewEntry is where the prompt the open view is at is in the
// conversation's entries: the last prompt at or above the row it is at;
// the first prompt when the view is above them all, and -1 when it shows
// none.
func (s *session) viewEntry() int {
	v := s.view
	if v == nil {
		return -1
	}
	entry := -1
	at := s.viewRow()
	for i, row := range v.prompts {
		if row <= at && i < len(v.at) {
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
	s.pointAt(row)
	s.dirty = true
}

// copyAnswer puts the answer to the prompt the answers view is at on the
// person's clipboard, as the model wrote it: the last words of each turn
// under that prompt, after its first where the view shows those too, the
// turn it began first. It is for an answer longer than the screen, and for
// one wanted without the line breaks the screen puts in it.
func (s *session) copyAnswer() {
	tr, ok := s.c.(transcriber)
	if s.view == nil || !ok {
		return
	}
	entry := s.viewEntry()
	for n, a := range answerAsks(tr.Transcript()) {
		if a.at != entry {
			continue
		}
		var parts []string
		for j, t := range a.turns {
			// (The turns the view folds stay out, as they are out of sight,
			// until Ctrl+E shows them.)
			if s.view.place.folds(n, j, len(a.turns), s.view.all) {
				continue
			}
			// (Of a turn still under way, its newest words alone with the
			// first: not all that came since the view was opened.)
			live, _ := s.view.place.live(n, j)
			for _, i := range t.texts(false, live, len(t.words)) {
				parts = append(parts, t.words[i])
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
	s.openViewAs(true, nil)
	if v := s.view; v != nil && len(v.at) > 0 {
		s.viewTo(v.at[len(v.at)-1])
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
	s.pointAt(-1)
	v.answers = answers
	v.drag = false
	v.p.ClearSelection()
	v.p.SetStill(answers)
	s.keep(v.p.SetMouse(s.viewReportsMouse(answers)))
	s.setPlace()
	s.refreshView(true)
	// The same prompt, or the last of the person's before it; the first
	// when the view was above every prompt.
	s.viewTo(entry)
	s.dirty = true
}

// setPlace notes where the conversation stands as the answers view opens, so
// that what the view shows then stays on it while the session works on.
func (s *session) setPlace() {
	v := s.view
	tr, ok := s.c.(transcriber)
	if v == nil || !v.answers || !ok {
		return
	}
	v.place = placeNow(answerAsks(tr.Transcript()), s.busy)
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
