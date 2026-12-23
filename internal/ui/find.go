package ui

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/text"
	"github.com/gnosh-ai/gnosh/internal/ui/editor"
)

// The find bar: Ctrl+F in the chat, and Ctrl+F or / in the transcript and
// the answers views, search the whole conversation (Jae, 22 December 2026:
// "ctrl-f (if not that, something similar) that shows a bottom bar, left
// aligned, with the standard search features, next, previous, case match,
// regex, thoughts, some of these as checkmarks for options, etc to search
// the log"; spec/DECISIONS.md item 492). The bar is the last row of the
// transcript view:
//
//	find: save point      16 of 17  ↑ prev  ↓ next  Tab [ ] match case  [ ] whole word  [ ] regex  [x] thoughts  [x] tools  Esc closes
//
// The search goes on as the words are typed, from the bottom of the screen
// up, since the newest is what is mostly looked for. Up or Enter goes on to
// the match before, Down to the one after, and round at the ends. Every match
// on the screen is marked, the one the view is at more than the others. Tab
// goes to the ticks and Space turns one, and all of the bar takes a click.
// Where only what the ticks leave out has a match, the bar says so. Esc goes
// back to where the bar was opened.

// findFrom is where a find bar was opened.
type findFrom uint8

const (
	findFromChat findFrom = iota
	findFromTranscript
	findFromAnswers
)

// findMemory is what the last find bar was asked for: the next one opens
// with it.
type findMemory struct {
	words string
	opt   findOptions
}

// finder is the find bar while it is open.
type finder struct {
	// box is the field, and lead the first byte of its words that is shown.
	// fresh says they are the last search's, which the first character typed
	// takes the place of.
	box   *editor.Editor
	lead  int
	fresh bool
	opt   findOptions
	// tick is the tick the keys are at, or -1: they are at the field.
	tick int
	// from is where the bar was opened, and wasAll whether the view showed
	// long parts whole before it.
	from   findFrom
	wasAll bool

	// search is the number of the search, pat what it looks for, or nil for
	// nothing, and wrong what keeps the words from being a regular
	// expression. pending says there is more to search.
	search  int
	pat     *pattern
	wrong   string
	pending bool
	// start is where the search begins, upwards: at the last row shown when
	// the bar opened, or since the person scrolled, or at the match they went
	// to last. seek says the view is still to go to the first match from
	// there, and steps how many matches on from it, or back for less than 0:
	// it goes as far as the search has come (findWalk).
	start findPlace
	seek  bool
	steps int
	// at is the passage of the match the view is at, or nil; nth its number
	// among the passages, and hit the match's in it. down is how far down the
	// screen it was before that got another size, or -1 (findRow).
	at       *passage
	nth, hit int
	down     int
	// total is how many matches there are, order which of them the view is
	// at, counted from 1, and out how many are in what the ticks leave out.
	total, order int
	out          int

	// parts are the places of the bar that take a click, rows how many rows
	// it has, and width how wide the field is.
	parts []findPart
	rows  int
	width int
}

// findPlace is a place in the conversation: an entry, one of its texts
// (passage), and a byte of that one's words.
type findPlace struct {
	entry, piece int
	at           int32
}

// findPart is a place of the bar that takes a click: cells of one of its
// rows, from from up to, not including, to.
type findPart struct {
	row, from, to int
	do            func(cell int)
}

// The ticks of the bar, in their order.
const (
	tickCase = iota
	tickWord
	tickRegex
	tickThoughts
	tickTools
	tickCount
)

// findTicks are the names of the ticks, and in short for a narrow terminal.
var findTicks = [tickCount]struct{ name, short string }{
	{"match case", "case"},
	{"whole word", "word"},
	{"regex", "regex"},
	{"thoughts", "thoughts"},
	{"tools", "tools"},
}

// ticked reports whether tick i is set.
func (o findOptions) ticked(i int) bool {
	return [tickCount]bool{o.matchCase, o.word, o.regex, !o.noThoughts, !o.noTools}[i]
}

// turn turns tick i over.
func (o *findOptions) turn(i int) {
	at := [tickCount]*bool{&o.matchCase, &o.word, &o.regex, &o.noThoughts, &o.noTools}[i]
	*at = !*at
}

// findSlice is how long a search goes on at a time before the keys are
// looked at again.
const findSlice = 15 * time.Millisecond

// passageCount is how many passages the transcript view has, and passageAt
// one of them: the log's, and last those of the reply that is arriving.
func (v *transcriptView) passageCount() int { return len(v.log.passages) + len(v.tailWords) }

func (v *transcriptView) passageAt(i int) *passage {
	if n := len(v.log.passages); i >= n {
		return v.tailWords[i-n]
	}
	return v.log.passages[i]
}

// passageOn is the number of the last passage that begins on the row or over
// it, or -1.
func (v *transcriptView) passageOn(row int) int {
	return sort.Search(v.passageCount(), func(i int) bool { return v.passageAt(i).row > row }) - 1
}

// upTo is the number of the last passage that begins at a place or before it,
// or -1, and how far in it the place is.
func (v *transcriptView) upTo(to findPlace) (k int, at int32) {
	k = sort.Search(v.passageCount(), func(i int) bool {
		p := v.passageAt(i)
		return p.entry > to.entry || p.entry == to.entry && p.piece > to.piece
	}) - 1
	if k >= 0 && v.passageAt(k).is(to) {
		return k, to.at
	}
	return k, math.MaxInt32
}

// again is the number of the passage that was was before the conversation was
// laid out anew, or went on, or -1. One of the reply that was arriving, which
// has more in it now, or is over and in the log, is known by what it says up
// to a byte of its words.
func (v *transcriptView) again(m text.Metrics, was *passage, upTo int32) int {
	if !was.arriving {
		if k, _ := v.upTo(was.place(0)); k >= 0 && v.passageAt(k).is(was.place(0)) {
			v.passageAt(k).make(m)
			return k
		}
		return -1
	}
	for k := v.passageCount() - 1; k >= 0 && v.passageAt(k).entry >= was.entry-1; k-- {
		p := v.passageAt(k)
		if p.make(m); p.kind == was.kind && strings.HasPrefix(p.words, was.words[:upTo]) {
			return k
		}
	}
	return -1
}

// is reports whether a place is in the passage.
func (p *passage) is(at findPlace) bool { return p.entry == at.entry && p.piece == at.piece }

// place is a place in the passage: a byte of its words.
func (p *passage) place(at int32) findPlace { return findPlace{p.entry, p.piece, at} }

// openFind opens the find bar: over the chat in the transcript view, and in
// the view that is open. An open one has its words chosen, so that typing
// replaces them.
func (s *session) openFind() {
	s.dirty = true
	if v := s.view; v != nil && v.find != nil {
		v.find.tick, v.find.fresh = -1, v.find.box.Text() != ""
		return
	}
	theme := s.th.Editor
	theme.Prompt = ""
	f := &finder{opt: s.found.opt, tick: -1, down: -1, box: editor.New(editor.Options{
		Theme: theme, Metrics: s.m, Plain: true, MaxHeight: 1, Now: s.now, PasteLines: -1, PasteChars: -1,
	})}
	f.box.SetText(s.found.words)
	f.fresh = s.found.words != ""
	switch v := s.view; {
	case v == nil:
		s.openViewAs(false, f)
	default:
		f.from, f.wasAll = findFromTranscript, v.all
		if v.answers {
			f.from = findFromAnswers
			s.switchView(false)
		}
		// Everything is shown whole, or a match in what is cut could be
		// found and not seen.
		v.find, v.all = f, true
		if !f.wasAll {
			s.refreshView(true)
		}
		s.viewFrame()
	}
	v := s.view
	if v == nil {
		return
	}
	s.findHere()
	// (The last search's words are marked again, and the view stays.)
	s.findAsk(false)
}

// findHere has the search begin at the last row the view shows.
func (s *session) findHere() {
	v := s.view
	last := v.p.Top() + v.p.Page()
	if v.p.Back() > 0 {
		last-- // (The row that says how much is below.)
	}
	v.find.start = findPlace{}
	if n := v.passageOn(last); n >= 0 {
		p := v.passageAt(n)
		p.make(s.m)
		v.find.start = p.place(p.after(last))
	}
}

// findPending reports whether the find bar has more to search.
func (s *session) findPending() bool {
	return s.view != nil && s.view.find != nil && s.view.find.pending
}

// keepFind keeps what the find bar was asked for, for the next one.
func (s *session) keepFind() {
	if v := s.view; v != nil && v.find != nil {
		s.found = findMemory{v.find.box.Text(), v.find.opt}
	}
}

// closeFind closes the find bar, and goes back to where it was opened: to the
// chat, to the transcript, which stays at what was found, or to the answers
// view, at the prompt that was found under.
func (s *session) closeFind() {
	v := s.view
	f := v.find
	if f.from == findFromChat {
		s.closeView()
		return
	}
	s.keepFind()
	entry := s.viewEntry()
	v.find = nil
	v.p.SetStill(false)
	s.dirty = true
	switch {
	case f.from == findFromAnswers:
		v.all = f.wasAll
		s.switchView(true)
		s.viewTo(entry)
	case f.at == nil && !f.wasAll:
		v.all = false
		s.refreshView(true)
	}
}

// findAsk begins the search anew for what the bar asks now: with seek the
// view goes to the first match.
func (s *session) findAsk(seek bool) {
	v := s.view
	f := v.find
	v.searches++
	f.search = v.searches
	f.pat, f.wrong = nil, ""
	if words := f.box.Text(); words != "" {
		pat, err := newPattern(words, f.opt)
		if err != nil {
			f.wrong = err.Error()
		} else {
			f.pat = pat
		}
	}
	f.at, f.seek, f.steps = nil, seek, 0
	s.findOn()
}

// find searches a passage, unless the search has been over it.
func (f *finder) find(m text.Metrics, p *passage) {
	if p.search != f.search {
		p.make(m)
		p.hits, p.search = f.pat.in(p), f.search
	}
}

// has are the matches in a passage that count: none in one that is left out.
func (f *finder) has(m text.Metrics, p *passage) []hit {
	if f.opt.leavesOut(p.kind) {
		return nil
	}
	f.find(m, p)
	return p.hits
}

// findOn goes on with the search for a while: over the passages from where it
// begins up to the oldest, and then from the newest down to there, so that
// the match the view is to go to is found first. Then it goes there, and
// counts.
func (s *session) findOn() {
	v := s.view
	f := v.find
	n := v.passageCount()
	f.pending = false
	f.total, f.order, f.out = 0, 0, 0
	if f.pat == nil || n == 0 {
		f.at, f.seek, f.steps = nil, false, 0
		return
	}
	s.findSettle()
	from, _ := v.upTo(f.start)
	from = max(from, 0)
	began := s.now()
	for i := range n {
		p := v.passageAt((from - i + n) % n)
		if p.search == f.search {
			continue
		}
		f.find(s.m, p)
		if s.now().Sub(began) >= findSlice {
			f.pending = i+1 < n
			break
		}
	}
	s.findWalk()
	for k := range n {
		p := v.passageAt(k)
		switch {
		case p.search != f.search:
		case f.opt.leavesOut(p.kind):
			f.out += len(p.hits)
		default:
			if p == f.at {
				f.order = f.total + f.hit + 1
			}
			f.total += len(p.hits)
		}
	}
}

// findSettle finds the match the view is at again after the conversation was
// laid out anew, or went on.
func (s *session) findSettle() {
	v := s.view
	f := v.find
	was, n := f.at, v.passageCount()
	if was == nil || f.nth < n && v.passageAt(f.nth) == was {
		return
	}
	f.at = nil
	k := v.again(s.m, was, was.hits[f.hit].to)
	if k < 0 {
		return
	}
	p := v.passageAt(k)
	hits := f.has(s.m, p)
	if len(hits) == 0 {
		return
	}
	f.at, f.nth, f.hit = p, k, min(f.hit, len(hits)-1)
	if was.is(f.start) {
		f.start = p.place(f.start.at)
	}
}

// findWalk takes the view to where it is to go, as far as the search has
// come: to the first match from where the search begins, and then as many on
// or back as the person asked for. A match they went to themselves is where
// words typed after are searched for from.
func (s *session) findWalk() {
	v := s.view
	f := v.find
	if f.seek {
		k, h, found, later := s.findFirst()
		if later {
			return
		}
		if f.seek = false; found {
			s.findGo(k, h)
		}
	}
	for f.steps != 0 {
		dir := 1
		if f.steps < 0 {
			dir = -1
		}
		k, h := f.nth, f.hit
		if f.at == nil {
			// At none: on from where the search begins.
			var at int32
			k, at = v.upTo(f.start)
			k = max(k, 0)
			h = over(v.passageAt(k).hits, at)
			if dir > 0 {
				h--
			}
		}
		k, h, found, later := s.findNext(k, h, dir)
		if later {
			return
		}
		if !found {
			f.steps = 0
			return
		}
		f.steps -= dir
		s.findGo(k, h)
		f.start = f.at.place(f.at.hits[h].from + 1)
	}
}

// findFirst is the first match from where the search begins, by its passage
// and its number there: the nearest over that place, and with none there the
// nearest under it. later says the search has not come to it yet.
func (s *session) findFirst() (k, h int, found, later bool) {
	v := s.view
	f := v.find
	from, at := v.upTo(f.start)
	from = max(from, 0)
	first := over(v.passageAt(from).hits, at)
	for k := from; k >= 0; k-- {
		p := v.passageAt(k)
		if p.search != f.search {
			return 0, 0, false, true
		}
		h := len(p.hits)
		if k == from {
			h = first
		}
		if h > 0 && !f.opt.leavesOut(p.kind) {
			return k, h - 1, true, false
		}
	}
	return s.findNext(from, first-1, 1)
}

// over is how many of the matches in a passage begin before a place in it.
func over(hits []hit, at int32) int {
	return sort.Search(len(hits), func(i int) bool { return hits[i].from >= at })
}

// findNext is the match before (dir -1) or after (1) match h of passage k,
// round from the first to the last, as findFirst says it.
func (s *session) findNext(k, h, dir int) (nk, nh int, found, later bool) {
	v := s.view
	f := v.find
	n := v.passageCount()
	for i := range n + 1 {
		p := v.passageAt(k)
		if p.search != f.search {
			return 0, 0, false, true
		}
		if i > 0 {
			h = -1
			if dir < 0 {
				h = len(p.hits)
			}
		}
		if to := h + dir; to >= 0 && to < len(p.hits) && !f.opt.leavesOut(p.kind) {
			return k, to, true, false
		}
		k = (k + dir + n) % n
	}
	return 0, 0, false, false
}

// findGo takes the view to match h of passage k.
func (s *session) findGo(k, h int) {
	f := s.view.find
	f.at, f.nth, f.hit = s.view.passageAt(k), k, h
	s.findShow()
}

// span is the first and the last row of the match the view is at.
func (f *finder) span() (first, last int) {
	h := f.at.hits[f.hit]
	return f.at.rowOf(h.from), f.at.rowOf(h.to - 1)
}

// findSeen reports whether the view is at a match, and the screen shows it.
func (s *session) findSeen() bool {
	v := s.view
	if v.find == nil || v.find.at == nil {
		return false
	}
	first, last := v.find.span()
	return v.p.Shows(first) && v.p.Shows(last)
}

// findShow scrolls the view to the match it is at, unless the screen shows
// it: to a third of the way down, with what stands before it over it.
func (s *session) findShow() {
	if !s.findSeen() {
		first, _ := s.view.find.span()
		p := s.view.p
		p.ScrollTo(max(first-(p.Page()+1)/3, 0))
	}
}

// findHold scrolls the view, as little as it takes, to the match it is at
// where that is not among the rows it shows now: the row that says how much is
// below it came, a notice over the bar, or a second row of the bar.
func (s *session) findHold() {
	v := s.view
	if v.find.at == nil || s.findSeen() {
		return
	}
	first, last := v.find.span()
	if first < v.p.Top() {
		v.p.ScrollTo(first)
	} else if over := last - (v.p.Top() + v.p.Page() - 1); over > 0 {
		v.p.ScrollTo(min(v.p.Top()+over, first))
	}
}

// findRow is how far down the screen the match the view is at is, or -1 where
// the screen does not show it.
func (s *session) findRow() int {
	if !s.findSeen() {
		return -1
	}
	first, _ := s.view.find.span()
	return first - s.view.p.Top()
}

// findStay has the match the view is at as far down the screen again as it
// was (findRow), after the conversation was laid out anew or more came over it.
// With end the view is at its end, and stays there where that shows it.
func (s *session) findStay(down int, end bool) {
	f := s.view.find
	if s.findSettle(); f.at == nil || down < 0 || end && s.findSeen() {
		return
	}
	first, _ := f.span()
	s.view.p.ScrollTo(max(first-down, 0))
	s.findHold()
}

// findStep takes the view to the next match up (-1) or down (1): at once, or
// when the search has come to it.
func (s *session) findStep(dir int) {
	f := s.view.find
	switch {
	case f.wrong != "":
		s.flash("That is no regular expression yet: " + f.wrong + ".")
	case f.pat != nil && s.view.passageCount() > 0:
		f.steps += dir
		s.findWalk()
	}
}

// findMarks are the matches on a row of the view, for the screen.
func (s *session) findMarks(row int) []term.Mark {
	v := s.view
	if v == nil || v.find == nil || v.find.pat == nil {
		return nil
	}
	f := v.find
	k := v.passageOn(row)
	if k < 0 {
		return nil
	}
	p := v.passageAt(k)
	if p.search != f.search || f.opt.leavesOut(p.kind) {
		return nil
	}
	now := -1
	if p == f.at {
		now = f.hit
	}
	look, lookNow := s.foundLooks()
	return p.marks(row, now, look, lookNow)
}

// foundLooks are the sequences that turn on the look of a match and of the
// one the view is at. Without colour a match is underlined, and that one
// reversed.
func (s *session) foundLooks() (look, now string) {
	if s.th.Profile == text.NoColor {
		return "\x1b[4m", "\x1b[7m"
	}
	return s.th.Found.Sequence(), s.th.FoundNow.Sequence()
}

// findInput takes in a key, a paste or the mouse while the find bar is open,
// and reports whether it was for the bar: the mouse over the view is not.
func (s *session) findInput(ev term.Event) bool {
	f := s.view.find
	switch ev := ev.(type) {
	case term.Mouse:
		return s.findMouse(ev)
	case term.Paste:
		s.findPaste(ev)
	case term.Key:
		s.findKey(f, ev)
	}
	return true
}

// findKey takes in a key.
func (s *session) findKey(f *finder, k term.Key) {
	p := s.view.p
	if k.Mod&term.ModAlt != 0 && (k.Code == term.KeyRune || k.Code == term.KeyEscape) {
		// Esc with a key typed straight after it comes, from tmux too, as that
		// key with Alt. It is the Esc it began with, and then the key, for
		// what has the keys next: a prompt begun as the bar goes. (A second Esc
		// would stop the turn there.)
		s.closeFind()
		if k.Code == term.KeyRune {
			s.passKey(withoutAlt(k))
		}
		return
	}
	switch {
	case k.IsKey(term.KeyEscape, 0), k.Is('c', term.ModCtrl):
		s.closeFind()
	case k.Is('f', term.ModCtrl):
		s.openFind()
	case k.Is('o', term.ModCtrl):
		// The transcript stays, without the bar; where the bar was opened in it,
		// back to the chat.
		if f.from == findFromTranscript {
			s.closeView()
			return
		}
		f.from = findFromTranscript
		s.closeFind()
	case k.Is('q', term.ModCtrl):
		f.from = findFromAnswers
		s.closeFind()
	case k.IsKey(term.KeyTab, 0), f.tick >= 0 && k.IsKey(term.KeyRight, 0):
		f.tick++
		if f.tick == tickCount {
			f.tick = -1
		}
	case k.IsKey(term.KeyTab, term.ModShift), f.tick >= 0 && k.IsKey(term.KeyLeft, 0):
		if f.tick--; f.tick < -1 {
			f.tick = tickCount - 1
		}
	case f.tick >= 0 && (typedRune(k, ' ') || k.IsKey(term.KeyEnter, 0)):
		s.findTurn(f.tick)
	// (Ctrl+J and Alt+Enter are what some terminals send for Shift+Enter.)
	case k.IsKey(term.KeyDown, 0), k.Is('n', term.ModCtrl), k.Is('g', term.ModCtrl), k.IsKey(term.KeyF3, 0),
		k.IsKey(term.KeyEnter, term.ModShift), k.IsKey(term.KeyEnter, term.ModAlt), k.Is('j', term.ModCtrl):
		s.findStep(1)
	case k.IsKey(term.KeyUp, 0), k.Is('p', term.ModCtrl), k.IsKey(term.KeyF3, term.ModShift), k.Code == term.KeyEnter:
		s.findStep(-1)
	case k.IsKey(term.KeyPageUp, 0):
		p.Scroll(p.Page())
		s.findHere()
	case k.IsKey(term.KeyPageDown, 0):
		p.Scroll(-p.Page())
		s.findHere()
	default:
		s.findType(k, typesText(k))
	}
}

// withoutAlt is the character key k as it is when Alt is not held.
func withoutAlt(k term.Key) term.Key {
	k.Mod &^= term.ModAlt
	if k.Mod&term.ModShift != 0 {
		k.Rune = unicode.ToUpper(k.Rune)
	}
	if k.Mod&term.ModCtrl == 0 {
		k.Text = string(k.Rune)
	}
	return k
}

// findPaste puts a paste into the field: its first line, since that is all a
// field of one row shows.
func (s *session) findPaste(ev term.Paste) {
	line, more := firstLine(ev.Text)
	if line == "" {
		return
	}
	ev.Text = line
	s.findType(ev, true)
	if more {
		s.flash("Only the first line of the paste is in the field.")
	}
}

// findType gives the field a key or a paste, and searches for its words when
// they changed. Words the last search left there go when something is typed,
// or deleted.
func (s *session) findType(ev term.Event, types bool) {
	f := s.view.find
	f.tick = -1
	was, anew := f.box.Text(), false
	if f.fresh {
		f.fresh = false
		k, _ := ev.(term.Key)
		if types || k.Code == term.KeyBackspace || k.Code == term.KeyDelete {
			f.box.SetText("")
			f.lead = 0
			anew = true
		}
	}
	f.box.Handle(ev)
	if f.box.Text() != was || anew {
		s.findAsk(true)
	}
}

// findTurn turns a tick over, and searches again.
func (s *session) findTurn(i int) {
	f := s.view.find
	f.opt.turn(i)
	if i == tickThoughts || i == tickTools {
		// What was found stands: only what counts of it is another.
		f.at, f.seek, f.steps = nil, true, 0
		s.findOn()
		return
	}
	s.findAsk(true)
}

// findMouse takes in the mouse over the bar, and reports whether it was
// there: a press does what is under it.
func (s *session) findMouse(ev term.Mouse) bool {
	f := s.view.find
	_, rows := s.view.p.Size()
	row := ev.Row - (rows - f.rows) - 1
	if ev.Action == term.MouseWheelUp || ev.Action == term.MouseWheelDown {
		s.viewMouse(ev)
		s.findHere()
		return true
	}
	if ev.Action != term.MousePress || row < 0 {
		return false
	}
	if ev.Button != 1 {
		return true
	}
	for _, p := range f.parts {
		if p.row == row && ev.Col-1 >= p.from && ev.Col-1 < p.to {
			p.do(ev.Col - 1 - p.from)
			break
		}
	}
	return true
}

// The field's width, and the room kept for the count beside it so that what
// follows stays in its place as one types.
const (
	findFieldMin = 20
	findFieldMax = 40
	findCount    = 11
)

// findItem is a part of the bar: how it is drawn, how wide it is, and what a
// click on it does.
type findItem struct {
	drawn string
	width int
	do    func(cell int)
}

// findBar draws the bar for a screen of cols by rows: its rows, and where
// the cursor is.
func (s *session) findBar(cols, rows int) (lines []string, curRow, curCol int) {
	const gap = 2
	f := s.view.find
	label := s.th.Editor.SearchLabel.Render("find:") + " "
	labelWidth := s.m.VisibleWidth(label)
	// All in one row with the names in full, or in short, or else the ticks
	// under the field.
	var ways, ticks []findItem
	field, together := 0, false
	for _, look := range []struct{ short, closes bool }{{false, true}, {false, false}, {true, false}} {
		ways, ticks = s.findItems(look.short, look.closes)
		field = cols - labelWidth
		for _, it := range append(ways[:len(ways):len(ways)], ticks...) {
			field -= gap + it.width
		}
		if together = field >= findFieldMin; together {
			break
		}
	}
	if !together {
		long, all := s.findItems(false, true)
		width := -gap
		for _, it := range all {
			width += gap + it.width
		}
		if width <= cols {
			ways, ticks = long, all
		}
		field = cols - labelWidth
		for _, it := range ways {
			field -= gap + it.width
		}
	}
	field = min(max(field, min(findFieldMin, cols-labelWidth-gap-findCount), 8), findFieldMax)

	f.parts, f.width = f.parts[:0], field
	shown, cell := f.window(s.m, field)
	if f.fresh && shown != "" {
		// (Chosen, as in the terminal's own selection.)
		shown = "\x1b[7m" + shown + text.Reset
	}
	line := label + s.th.PromptText.Render(shown)
	at := labelWidth + field
	line += strings.Repeat(" ", max(at-s.m.VisibleWidth(line), 0))
	f.parts = append(f.parts, findPart{0, 0, at, func(cell int) { f.click(s.m, cell-labelWidth) }})
	curCol = labelWidth + cell
	put := func(it findItem, tick int) {
		if at > 0 && at+gap+it.width > cols {
			lines, line, at = append(lines, line), "", 0
		}
		if at > 0 {
			line, at = line+strings.Repeat(" ", gap), at+gap
		}
		if it.do != nil {
			f.parts = append(f.parts, findPart{len(lines), at, at + it.width, it.do})
		}
		if tick >= 0 && tick == f.tick {
			// (On the tick itself, between its brackets.)
			curRow, curCol = len(lines), at+1
		}
		line, at = line+it.drawn, at+it.width
	}
	for _, it := range ways {
		put(it, -1)
	}
	if !together {
		lines, line, at = append(lines, line), "", 0
	}
	for i, it := range ticks {
		put(it, i-1) // (The first says how to get to them.)
	}
	lines = append(lines, line)
	if most := max((rows-1)/2, 1); len(lines) > most {
		lines = lines[:most]
	}
	for i, l := range lines {
		lines[i] = fit(s.m, l, cols)
	}
	f.rows = len(lines)
	return lines, min(curRow, len(lines)-1), curCol
}

// findItems are the parts of the bar after the field: the count and the two
// ways to go, and the ticks with the key that goes to them before and the one
// that closes the bar after.
func (s *session) findItems(short, closes bool) (ways, ticks []findItem) {
	th, f := &s.th, s.view.find
	item := func(style text.Style, words string, do func(int)) findItem {
		return findItem{style.Render(words), s.m.Width(words), do}
	}
	n := strconv.Itoa(f.total)
	if f.pending {
		n += "+"
	}
	words, look := "", th.Quiet
	switch {
	case f.wrong != "":
		words, look = "not a regex", th.Menu.Missing
	case f.pat == nil:
	case f.order > 0:
		words = strconv.Itoa(f.order) + " of " + n
	case f.total > 0:
		words = n + " found"
	case f.pending:
		words = "searching"
	case f.out > 0:
		words, look = strconv.Itoa(f.out)+" left out", th.Menu.Missing
	default:
		words, look = "no match", th.Menu.Missing
	}
	tally := item(look, words, nil)
	if room := findCount - tally.width; room > 0 {
		tally.drawn, tally.width = tally.drawn+strings.Repeat(" ", room), findCount
	}
	way := th.ToolArg
	if f.total == 0 {
		way = th.Quiet
	}
	ways = []findItem{
		tally,
		item(way, "↑ prev", func(int) { s.findStep(-1) }),
		item(way, "↓ next", func(int) { s.findStep(1) }),
	}
	ticks = []findItem{item(th.Quiet, "Tab", nil)}
	for i, t := range findTicks {
		box, look := th.Menu.Unchecked, th.Quiet
		if f.opt.ticked(i) {
			box, look = th.Menu.Checked, th.ToolArg
		}
		if i == f.tick {
			look = th.Menu.Selected
		}
		name := t.name
		if short {
			name = t.short
		}
		words := box + " " + name
		ticks = append(ticks, item(look, words, func(int) { s.findTurn(i) }))
	}
	esc := "Esc"
	if closes {
		esc = "Esc closes"
	}
	return ways, append(ticks, item(th.Quiet, esc, func(int) { s.closeFind() }))
}

// window is the part of the field's words that width cells have room for,
// the cursor among them, and the cell the cursor is at.
func (f *finder) window(m text.Metrics, width int) (shown string, cell int) {
	words, cur := f.box.Text(), f.box.Cursor()
	if f.lead > cur {
		f.lead = 0
	}
	for f.lead < cur && m.Width(words[f.lead:cur]) >= width {
		cl, _, _ := m.NextGrapheme(words[f.lead:])
		f.lead += len(cl)
	}
	if f.lead > 0 && m.Width(words) < width {
		f.lead = 0
	}
	return m.Truncate(words[f.lead:], width, ""), m.Width(words[f.lead:cur])
}

// click puts the cursor at a cell of the field.
func (f *finder) click(m text.Metrics, cell int) {
	// (The words may be others than were drawn.)
	f.window(m, f.width)
	words := f.box.Text()
	f.tick, f.fresh = -1, false
	f.box.SetCursor(f.lead + byteAt(m, words[f.lead:], cell))
}
