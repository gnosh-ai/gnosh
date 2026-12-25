package text

import (
	"strings"
	"unicode/utf8"
)

// replayTabStop is how far apart a terminal's tab stops are until a program
// moves them, which a command's output does not.
const replayTabStop = 8

// Replay returns the output of a command as a terminal would have left it,
// for the ways a command draws over what it has already written on a line:
//
//   - A backspace (U+0008) moves the cursor one cell to the left, so that
//     what comes next is written over what was there. A manual page marks
//     bold as "X\bX" and underline as "_\bX"; both come out as "X".
//   - A carriage return that does not end the line moves the cursor to the
//     start of it. A progress meter that redraws its line, as curl's does,
//     comes out as its last state, and where that state is shorter than the
//     one before it, what it did not reach is still there, as on a screen.
//   - Erase in line (ESC [ K, with 0, 1 or 2 for the part of the line)
//     blanks from the cursor to the end of the line, from its start through
//     the cursor, or all of it. git ends its progress lines with it.
//
// On a line that is drawn over, a tab is what it is to a terminal: a move to
// the next tab stop, every eighth cell, that erases nothing. A tab that
// nothing was drawn over stays a tab.
//
// The cursor moves in cells, as Width counts them: a wide character takes
// two, and writing over either half of it blanks the other, which is what
// xterm does. A combining mark that arrives when the cursor has moved joins
// the character to the cursor's left, if there is one.
//
// Replay is not a terminal, and every other escape sequence stays where it
// stood, among them the ones that move the cursor up and down, clear the
// screen or set the window's title: those reach beyond the line, and a tool
// that quotes a command's output does not let the command drive its display.
// Colours and styles stay too, in the order they were set, so that text that
// is still there has the colour it had; StripSGR takes them out. The result
// is still text from outside: a caller that draws it makes its control
// characters visible or removes them, as it did before.
//
// An escape sequence that was cut short (see Token.Complete) ends the
// replaying of its line, and so does a byte that is not UTF-8: what a
// terminal makes of the bytes after it is not known, and a byte moved up
// against it could complete it into a sequence, or a character, that was
// never written. From there to the line's end the output is left exactly as
// it stood.
//
// over counts the characters that were drawn and are no longer there: those
// that a different character was written over, and those that were erased.
// Drawing a character over itself, or over an underscore, takes nothing
// away, so bold and underline count for nothing. A caller that shows the
// result can say that something was drawn over, where over is not zero.
//
// The line is taken to be as long as it needs to be: Replay knows no width,
// so it never wraps, and a carriage return goes back to the start of the
// line however long the line is.
//
// Replay takes time proportional to len(s), and returns s itself, without
// allocating, when nothing in it draws over anything. A line with no
// backspace, carriage return or erase in it comes out byte for byte as it
// went in, and replaying the result again changes nothing.
func Replay(s string) (out string, over int) { return Metrics{}.Replay(s) }

// Replay is like the package's Replay, with ambiguous-width characters
// counted by m's rule.
func (m Metrics) Replay(s string) (out string, over int) {
	if !needsReplay(s) {
		return s, 0
	}
	var r replayer
	r.out.Grow(len(s))
	left := -1 // where the part of the line that is left as it stood begins
	for at := 0; at < len(s); {
		p, _ := m.nextPiece(s[at:])
		switch {
		case p.kind == Plain && isNewline(p.text):
			if left < 0 {
				left = at
			}
			r.end(s[left:at], p.text)
			left = -1
		case left >= 0:
		case !replayable(p):
			left = at
		default:
			r.take(p)
		}
		at += len(p.text)
	}
	if left < 0 {
		left = len(s)
	}
	r.end(s[left:], "")
	return r.out.String(), r.over
}

// replayable reports whether Replay knows what a terminal makes of p: it is
// not an escape sequence that was cut short, holds none, and is not bytes
// that are not UTF-8. A character that whole escape sequences stand inside
// is read without them, as the rest of the package reads it.
func replayable(p piece) bool {
	switch {
	case p.kind != Plain:
		return p.complete
	case p.inner:
		return !hasUnfinished(p.text) && utf8.ValidString(Strip(p.text))
	}
	return utf8.ValidString(p.text)
}

// needsReplay reports whether s holds anything that draws over a line: a
// backspace, a carriage return that is not part of a line ending, or erase
// in line. What is inside an escape sequence is the sequence's own and does
// not count. It may say yes where there turns out to be nothing to do (a
// backspace after a sequence that was cut short stays where it is), and
// Replay then gives back the same bytes.
func needsReplay(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\b':
			return true
		case '\r':
			if i+1 == len(s) || s[i+1] != '\n' {
				return true
			}
		case escapeByte:
			n, kind, complete := scanSequence(s[i:])
			if _, ok := eraseInLine(piece{text: s[i : i+n], kind: kind, complete: complete}); ok {
				return true
			}
			i += n - 1
		}
	}
	return false
}

// eraseInLine reports whether p is erase in line (EL), and which part of the
// line it erases: '0' from the cursor to the end, '1' from the start through
// the cursor, '2' all of it. The selective erase of the DEC terminals
// (ESC [ ? K) is another sequence, and is left alone.
func eraseInLine(p piece) (part byte, ok bool) {
	if p.kind != CSI || !p.complete {
		return 0, false
	}
	switch p.text[2:] {
	case "K", "0K":
		return '0', true
	case "1K":
		return '1', true
	case "2K":
		return '2', true
	}
	return 0, false
}

// A replayCell is one cell of the line being replayed.
type replayCell struct {
	// seq is what stood in front of the character when it was drawn and
	// takes no cell: escape sequences, and control characters Replay does
	// not act on. It stays with the cell when the character is drawn over,
	// and what comes with the next character is added to it.
	seq []string
	// text is the character drawn in the cell, or "" for a blank cell and
	// for a cell that a character to its left reaches into.
	text string
	// span is how many cells the character takes, counting this one: one
	// for most, two for a wide one, and up to the next stop for a tab. It
	// is one for a blank cell, and zero for a cell that a character to its
	// left reaches into.
	span int
}

// blank reports whether the cell shows nothing and belongs to nothing.
func (c *replayCell) blank() bool { return c.text == "" && c.span == 1 }

// A replayer is the state of Replay: one line of cells and the cursor.
type replayer struct {
	out  strings.Builder
	line []replayCell
	// at is the cell the cursor is on. It may be past the end of line.
	at int
	// pending is what arrived since the last character was drawn and takes
	// no cell. It goes in front of the next character drawn, or at the end
	// of the line if none is.
	pending []string
	// The cells outside [lo, hi) are known to be blank, so that erasing a
	// line over and over costs no more than what was drawn on it.
	lo, hi int
	over   int
}

// take acts on one piece of the output that is not a line ending.
func (r *replayer) take(p piece) {
	switch {
	case p.kind != Plain:
		if part, ok := eraseInLine(p); ok {
			r.erase(part)
			return
		}
		r.pending = append(r.pending, p.text)
	case p.text == "\r":
		r.at = 0
	case p.text == "\b":
		if r.at > 0 {
			r.at--
		}
	case p.text == "\t":
		r.tab()
	case p.width > 0:
		r.put(p.text, p.width)
	case p.text[0] >= 0x20 && p.text[0] != 0x7f && r.join(p.text):
		// A mark with no cell of its own has joined a character.
	default:
		r.pending = append(r.pending, p.text)
	}
}

// reach makes the line at least n cells long.
func (r *replayer) reach(n int) {
	for len(r.line) < n {
		r.line = append(r.line, replayCell{span: 1})
	}
}

// drawn records that the cells in [from, to) may no longer be blank.
func (r *replayer) drawn(from, to int) {
	if r.lo == r.hi {
		r.lo, r.hi = from, to
		return
	}
	r.lo, r.hi = min(r.lo, from), max(r.hi, to)
}

// start returns the cell where the character that takes cell i begins.
func (r *replayer) start(i int) int {
	for r.line[i].span == 0 {
		i--
	}
	return i
}

// wipe blanks cell i, and with it all of a character that takes more cells
// than that one: half of a wide character is not a character. with is what
// is about to be drawn there, or "" when the cell is erased.
func (r *replayer) wipe(i int, with string) {
	i = r.start(i)
	c := &r.line[i]
	if c.text == "" {
		return
	}
	if c.text != with && c.text != " " && c.text != "\t" && (c.text != "_" || with == "") {
		r.over++
	}
	for j := i + 1; j < i+c.span; j++ {
		r.line[j].span = 1
	}
	c.text, c.span = "", 1
}

// put draws a character width cells wide at the cursor.
func (r *replayer) put(text string, width int) {
	r.reach(r.at + width)
	for i := r.at; i < r.at+width; i++ {
		r.wipe(i, text)
	}
	c := &r.line[r.at]
	c.seq = append(c.seq, r.pending...)
	c.text, c.span = text, width
	r.pending = r.pending[:0]
	for i := r.at + 1; i < r.at+width; i++ {
		r.line[i].span = 0
	}
	r.drawn(r.at, r.at+width)
	r.at += width
}

// join adds a mark that takes no cell to the character to the left of the
// cursor, and reports whether there was one to add it to.
func (r *replayer) join(mark string) bool {
	if r.at == 0 || r.at > len(r.line) {
		return false
	}
	c := &r.line[r.start(r.at-1)]
	if c.text == "" || c.text == "\t" {
		return false
	}
	c.text += strings.Join(r.pending, "") + mark
	r.pending = r.pending[:0]
	return true
}

// tab moves the cursor to the next tab stop. At the end of what is drawn
// the tab is kept as it stands, in the cells it passes over, so that a line
// nothing draws over keeps its tabs; drawing into those cells later turns
// it into the blanks it showed as.
func (r *replayer) tab() {
	n := replayTabStop - r.at%replayTabStop
	if r.at < len(r.line) {
		r.at += n
		return
	}
	r.reach(r.at)
	r.line = append(r.line, replayCell{seq: append([]string(nil), r.pending...), text: "\t", span: n})
	for range n - 1 {
		r.line = append(r.line, replayCell{})
	}
	r.pending = r.pending[:0]
	r.drawn(r.at, r.at+n)
	r.at += n
}

// erase is erase in line: part '0' blanks from the cursor to the end of the
// line, '1' from its start through the cursor, and '2' all of it. The
// cursor stays where it is.
func (r *replayer) erase(part byte) {
	from, to := r.lo, r.hi
	switch part {
	case '0':
		from = max(from, r.at)
	case '1':
		to = min(to, r.at+1)
	}
	for i := from; i < to; i++ {
		r.wipe(i, "")
	}
	switch part {
	case '0':
		r.hi = min(r.hi, r.at)
	case '1':
		r.lo = max(r.lo, r.at+1)
	case '2':
		r.hi = r.lo
	}
	if r.lo >= r.hi {
		r.lo, r.hi = 0, 0
	}
}

// end writes the line out, then left, the part of it that was left as it
// stood, then ending, and starts the next line. Blank cells at the end of
// what was drawn are cells nothing is in, and are not written as spaces; a
// space the command wrote is a character like any other and stays.
func (r *replayer) end(left, ending string) {
	last := len(r.line)
	for last > 0 && r.line[last-1].blank() {
		last--
	}
	for i := range r.line {
		c := &r.line[i]
		for _, seq := range c.seq {
			r.out.WriteString(seq)
		}
		switch {
		case c.text != "":
			r.out.WriteString(c.text)
		case c.span == 1 && i < last:
			r.out.WriteByte(' ')
		}
	}
	for _, seq := range r.pending {
		r.out.WriteString(seq)
	}
	r.out.WriteString(left)
	r.out.WriteString(ending)
	r.line, r.pending = r.line[:0], r.pending[:0]
	r.at, r.lo, r.hi = 0, 0, 0
}
