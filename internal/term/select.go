package term

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// A Panel's selection: what the person marked with the mouse in what was
// committed, for the interface to copy (Jae, 13 December 2026, of the
// answers view: "i can't select.. and i should also be able to copy paste
// from ctrl-q"). The terminal reports the mouse while a panel has the
// screen, so its own selection does not work there without a modifier
// key, and inside tmux not at all: the wheel and a drag both go to the
// program or both to tmux. So the panel keeps a selection of its own, as
// Claude Code's whole screen does: the interface says where a drag began
// and where it is (Select), the panel draws those cells reversed, and
// Selected gives their text.
//
// A place is a line of what was committed and a cell of that line, both
// counted from 0. A selection runs from one place to another, both
// included, whichever comes first; between them it takes each line to its
// end.

// Reverse video, on and off, for the cells of the selection, and an
// underline for the line a view points at.
const (
	reverseOn    = "\x1b[7m"
	reverseOff   = "\x1b[27m"
	underlineOn  = "\x1b[4m"
	underlineOff = "\x1b[24m"
)

// underlined is a line's text as it is drawn when the view points at it
// (Panel.Point): underlined from end to end, its own colours and styles
// kept.
func underlined(text string) string {
	var b strings.Builder
	b.WriteString(underlineOn)
	for i := 0; i < len(text); {
		if text[i] != 0x1b {
			j := strings.IndexByte(text[i:], 0x1b)
			if j < 0 {
				j = len(text) - i
			}
			b.WriteString(text[i : i+j])
			i += j
			continue
		}
		seq, kind := scanEscape(text[i:])
		i += len(seq)
		b.WriteString(seq)
		if kind == seqStyle {
			// (A style that resets the rest would end the underline.)
			b.WriteString(underlineOn)
		}
	}
	b.WriteString(underlineOff)
	return b.String()
}

// Spot is the place the screen's cell at col, row (both from 1, as a mouse
// report counts) shows. A cell above, below or beside what was committed
// is taken as the nearest place in it. ok is false when nothing is
// committed. edge is -1 when row is the first row of what was committed
// and there is more above it, 1 when it is the last, or below it, and there
// is more below: a drag that reaches it scrolls.
func (p *Panel) Spot(col, row int) (line, cell, edge int, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.hist) == 0 {
		return 0, 0, 0, false
	}
	view := p.viewRows()
	start := p.startLocked()
	y := min(max(row-1, 0), p.rows-1)
	switch {
	case y >= view-1 && p.back > 0:
		edge = 1
	case y == 0 && start > 0:
		edge = -1
	}
	line = start + min(y, view-1)
	if line < 0 {
		return 0, 0, edge, true
	}
	if line >= len(p.hist) {
		line = len(p.hist) - 1
		return line, max(p.hist[line].width-1, 0), edge, true
	}
	l := p.hist[line]
	cell = min(max(col-1, 0), max(l.width-1, 0))
	return line, p.cellStart(l, cell), edge, true
}

// cellStart is the first cell of the character that takes cell of l.
func (p *Panel) cellStart(l rline, cell int) int {
	at := 0
	for _, ch := range l.plain {
		w := p.left.measure(string(ch))
		if w > 0 && cell < at+w {
			return at
		}
		at += w
	}
	return cell
}

// Select marks what lies between two places, both included, and draws it.
// Places outside what was committed are taken as the nearest in it.
func (p *Panel) Select(fromLine, fromCell, toLine, toCell int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.hist) == 0 {
		return nil
	}
	clamp := func(line int) int { return min(max(line, 0), len(p.hist)-1) }
	p.sel = true
	p.selFrom = place{clamp(fromLine), max(fromCell, 0)}
	p.selTo = place{clamp(toLine), max(toCell, 0)}
	return p.paintLocked()
}

// SelectWord marks the word at a place: the letters, digits and marks of
// a name or a path around it, or the one character there when it is none
// of them. It reports the cells it marked.
func (p *Panel) SelectWord(line, cell int) (from, to int, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if line < 0 || line >= len(p.hist) {
		return 0, 0, nil
	}
	l := p.hist[line]
	type char struct {
		at, w int
		word  bool
	}
	var chars []char
	at := 0
	for _, ch := range l.plain {
		w := p.left.measure(string(ch))
		if w > 0 {
			chars = append(chars, char{at, w, wordRune(ch)})
		}
		at += w
	}
	hit := -1
	for i, c := range chars {
		if cell >= c.at && cell < c.at+c.w {
			hit = i
		}
	}
	if hit < 0 {
		return 0, 0, nil
	}
	first, last := hit, hit
	if chars[hit].word {
		for first > 0 && chars[first-1].word {
			first--
		}
		for last+1 < len(chars) && chars[last+1].word {
			last++
		}
	}
	from, to = chars[first].at, chars[last].at+chars[last].w-1
	p.sel = true
	p.selFrom, p.selTo = place{line, from}, place{line, to}
	return from, to, p.paintLocked()
}

// wordRune reports whether ch is part of a word as a double click takes
// one: a name, a number, a path, an address.
func wordRune(ch rune) bool {
	return unicode.IsLetter(ch) || unicode.IsDigit(ch) || unicode.IsMark(ch) || strings.ContainsRune("_-./~@:%+=#?&", ch)
}

// SelectLine marks the whole of a line.
func (p *Panel) SelectLine(line int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if line < 0 || line >= len(p.hist) {
		return nil
	}
	p.sel = true
	p.selFrom, p.selTo = place{line, 0}, place{line, max(p.hist[line].width-1, 0)}
	return p.paintLocked()
}

// ClearSelection takes the selection away, and reports whether there was
// one.
func (p *Panel) ClearSelection() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.sel {
		return false
	}
	p.sel = false
	_ = p.paintLocked()
	return true
}

// Selected is the text of the selection, "" when there is none: each line
// as it is shown, without its colours and the blanks at its end, the
// lines parted by line breaks.
func (p *Panel) Selected() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.sel {
		return ""
	}
	a, b := p.selSpan()
	var rows []string
	for line := a.line; line <= b.line && line < len(p.hist); line++ {
		from, to, _ := p.selCells(line, a, b)
		rows = append(rows, strings.TrimRight(p.cut(p.hist[line], from, to), " "))
	}
	return strings.Join(rows, "\n")
}

// place is a line of what was committed and a cell of it.
type place struct{ line, cell int }

// selSpan is the selection's two places, the earlier first.
func (p *Panel) selSpan() (a, b place) {
	a, b = p.selFrom, p.selTo
	if b.line < a.line || b.line == a.line && b.cell < a.cell {
		a, b = b, a
	}
	return a, b
}

// selCells is the part of line the selection from a to b takes: the cells
// from from up to, not including, to; and whether it takes any of it.
func (p *Panel) selCells(line int, a, b place) (from, to int, any bool) {
	if !p.sel || line < a.line || line > b.line || line >= len(p.hist) {
		return 0, 0, false
	}
	l := p.hist[line]
	from, to = 0, l.width
	if line == a.line {
		from = min(p.cellStart(l, a.cell), l.width)
	}
	if line == b.line {
		// (The cell the selection ends on is in it, with the whole of
		// its character.)
		to = min(p.charEnd(l, b.cell), l.width)
	}
	return from, to, true
}

// charEnd is the cell after the character that takes cell of l.
func (p *Panel) charEnd(l rline, cell int) int {
	at := 0
	for _, ch := range l.plain {
		w := p.left.measure(string(ch))
		if w > 0 && cell < at+w {
			return at + w
		}
		at += w
	}
	return cell + 1
}

// cut is the text of l's cells from from up to, not including, to.
func (p *Panel) cut(l rline, from, to int) string {
	var b strings.Builder
	at, in := 0, false
	for _, ch := range l.plain {
		w := p.left.measure(string(ch))
		if w > 0 {
			in = at >= from && at < to
		}
		if in {
			b.WriteRune(ch)
		}
		at += w
	}
	return b.String()
}

// marked is l as it is drawn with its cells from from up to, not
// including, to reversed: its own colours stay, under the reversal. A
// line with nothing in those cells (a blank line inside a selection) gets
// one reversed blank, which is its width then, so that it is seen to be
// taken.
func (p *Panel) marked(l rline, from, to int) (text string, width int) {
	if from >= to || l.width == 0 {
		if l.width == 0 {
			return reverseOn + " " + reverseOff, 1
		}
		return l.text, l.width
	}
	var b strings.Builder
	at, on := 0, false
	text = l.text
	for i := 0; i < len(text); {
		if text[i] == 0x1b {
			seq, kind := scanEscape(text[i:])
			i += len(seq)
			b.WriteString(seq)
			if on && kind == seqStyle {
				// (A style that resets the rest would end the reversal.)
				b.WriteString(reverseOn)
			}
			continue
		}
		ch, size := utf8.DecodeRuneInString(text[i:])
		w := p.left.measure(string(ch))
		if w > 0 {
			switch in := at >= from && at < to; {
			case in && !on:
				b.WriteString(reverseOn)
				on = true
			case !in && on:
				b.WriteString(reverseOff)
				on = false
			}
		}
		b.WriteString(text[i : i+size])
		at += w
		i += size
	}
	if on {
		b.WriteString(reverseOff)
	}
	return b.String(), l.width
}
