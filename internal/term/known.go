package term

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// A lift (lift.go) needs the renderer to know every row above the live
// region. It used to forget them whenever the terminal was resized, and a
// gnosh that /restart started knew none of the rows the gnosh before it
// had drawn. Until a screen's worth of new lines had been committed, a
// question or a menu too tall for the rows below the conversation pushed
// the conversation into the scrollback, and left blank rows where it had
// stood once it closed. On 19 December 2026, after a /restart in a tmux
// session that two windows of different sizes were on (each key typed in
// the other window resizes it), eleven blank rows stood between his
// "continue" and the prompt box (Jae: "fix the whitespace issue, too many
// blank lines etc."): the list of commands opened just after a restart,
// or just after such a resize, leaves exactly that.
//
// So the renderer keeps what it knows:
//
//   - Through a resize, the lines it committed are kept, and taken to be
//     on the screen as a terminal that wraps its lines again puts them
//     (pieces): the rows above the live region are those lines' last rows
//     once the terminal has said again which row the cursor is on.
//   - Until it has said, a transient region is kept to the rows it has on
//     the screen (holding), and drawn whole, lifting the conversation if
//     it must, as soon as the answer comes.
//   - A renderer can hand what it knows to the one that takes the terminal
//     over after it (State, Restore), which takes it up only when the
//     terminal puts the cursor on the row the other left it on.

// pastLines is how many committed lines past keeps: enough for every row
// above the live region of a terminal a few times as tall as one is
// usually made, whatever resizes come.
const pastLines = 400

// pieces is the rows a committed line takes on the screen now: the line
// itself when it fits the width, the line cut at the width on a terminal
// that does not wrap lines again (SetReflow), and otherwise its text in
// rows of the width, broken where the terminal breaks it (wrapRows), each
// row opened with the styles and link in force where it begins.
func (r *Renderer) pieces(l rline) []rline {
	if l.width <= r.cols {
		return []rline{l}
	}
	if !r.reflow {
		return []rline{r.prepare(l.text)}
	}
	var out []rline
	var row, styles strings.Builder
	link := ""
	col := 0
	for i := 0; i < len(l.text); {
		if l.text[i] == 0x1b {
			seq, kind := scanEscape(l.text[i:])
			i += len(seq)
			switch kind {
			case seqStyle:
				if resets(seq) {
					styles.Reset()
				}
				styles.WriteString(seq)
				row.WriteString(seq)
			case seqLink:
				link = seq
				if linkTarget(seq) == "" {
					link = ""
				}
				row.WriteString(seq)
			}
			continue
		}
		ch, size := utf8.DecodeRuneInString(l.text[i:])
		if w := min(r.measure(string(ch)), r.cols); w > 0 {
			if col+w > r.cols {
				out = append(out, r.prepare(row.String()))
				row.Reset()
				row.WriteString(styles.String())
				row.WriteString(link)
				col = 0
			}
			col += w
		}
		row.WriteString(l.text[i : i+size])
		i += size
	}
	return append(out, r.prepare(row.String()))
}

// resets reports whether an SGR sequence begins by putting every style
// back to none: no parameter, or a first one of 0.
func resets(seq string) bool {
	params := strings.TrimSuffix(strings.TrimPrefix(seq, "\x1b["), "m")
	first, _, _ := strings.Cut(params, ";")
	first, _, _ = strings.Cut(first, ":")
	return strings.Trim(first, "0") == ""
}

// linkTarget is the address an OSC 8 sequence opens a hyperlink to; an
// empty one ends the link.
func linkTarget(seq string) string {
	body := strings.TrimPrefix(seq, "\x1b]8;")
	body = strings.TrimSuffix(strings.TrimSuffix(body, "\x1b\\"), "\x07")
	_, target, _ := strings.Cut(body, ";")
	return target
}

// pastRows is the last n rows the lines in past take on the screen now,
// as pieces says, or as many as there are.
func (r *Renderer) pastRows(n int) []rline {
	_, _, rows := r.pastSplit(n)
	return rows
}

// pastSplit is pastRows(n), rows, with where they begin in past: the lines
// before past[cut] are wholly above them, and lead is the rows of
// past[cut] that are, when rows begin inside that line.
func (r *Renderer) pastSplit(n int) (cut int, lead, rows []rline) {
	rows = make([]rline, 0, n)
	cut = len(r.past)
	for cut > 0 && len(rows) < n {
		cut--
		p := r.pieces(r.past[cut])
		take := min(len(p), n-len(rows))
		for j := len(p) - 1; j >= len(p)-take; j-- {
			rows = append(rows, p[j])
		}
		if take < len(p) {
			lead = p[:len(p)-take]
		}
	}
	slices.Reverse(rows)
	return cut, lead, rows
}

// unlimbo brings rows back from limbo: rows of the conversation that stand
// neither on the screen nor in the scrollback, because a resize ended the
// lift that had drawn them off the top of the screen (dropLift). When
// the update would leave pad blank rows between the conversation and the
// live region, and every row above the region is known, the rows that
// follow limbo's place are drawn lower by as many rows as limbo has, up to
// pad, and limbo's last rows in the rows that frees. It returns what draws
// that, for the update to write first, and leaves the renderer with the
// region beginning right below the conversation as drawn.
//
// Limbo's place is past[limboAt]. The rows from there on stand at the
// bottom of the screen above the region, unless the resize pushed the
// first of them into the scrollback, as a terminal does with the top rows
// when it is made narrower or shorter: those are drawn again too, below
// limbo's rows, so that the screen reads on without a jump, though the
// scrollback then holds them twice. A terminal made taller brought rows
// back from its scrollback instead, above them; those stay where they are,
// and limbo's rows go below them.
func (r *Renderer) unlimbo(pad int) []byte {
	if len(r.limbo) == 0 || pad <= 0 || !r.known || r.stale || r.lift != nil {
		return nil
	}
	top := r.at - r.row
	if top <= 0 || len(r.pastRows(top)) != top || r.limboAt > len(r.past) {
		return nil
	}
	var after []rline
	for _, l := range r.past[r.limboAt:] {
		after = append(after, r.pieces(l)...)
	}
	if over := len(after) - top; over > 0 {
		// The rows the terminal pushed into the scrollback: limbo's last
		// rows now, and its place where the screen's rows begin.
		r.limbo = append(r.limbo, after[:over]...)
		cut, lead, rows := r.pastSplit(top)
		r.past = append(append(r.past[:cut:cut], lead...), rows...)
		r.limboAt = cut + len(lead)
		after = rows
	}
	var back []rline
	for _, l := range r.limbo {
		back = append(back, r.pieces(l)...)
	}
	// All of limbo comes back: what the rows freed cannot hold scrolls
	// into the scrollback above the rest, in order, with the rows above
	// limbo's place, as committed lines do.
	ins := top - len(after)
	rows := append(back, after...)
	var b []byte
	b = moveRows(b, r.at, ins)
	at := ins
	for i, l := range rows {
		if i > 0 {
			// A line feed: on the last row the terminal scrolls.
			b = append(b, '\n')
			at = min(at+1, r.rows-1)
		}
		b = append(b, '\r')
		b = append(b, EraseLine...)
		b = append(b, l.text...)
	}
	b = append(b, '\n', '\r')
	at = min(at+1, r.rows-1)
	r.past = slices.Concat(r.past[:r.limboAt:r.limboAt], back, r.past[r.limboAt:])
	r.limbo, r.limboAt = nil, 0
	r.trimPast()
	// The region's rows below, if any, are drawn afresh.
	r.at, r.screen = at, nil
	r.row, r.col = 0, 0
	// The renderer placed the cursor by its own count: answers to
	// questions about it that are still on their way no longer count.
	r.void, r.moved = r.owed, r.moved[:0]
	return b
}

// holding reports whether a transient region is to be kept to the rows the
// live region has on the screen: the row the cursor is on is not known, a
// question that will tell is on its way, and drawn taller now the region
// would push the conversation into the scrollback, where nothing could
// bring it back once the answer came. It is a moment's wait: the answer
// draws the region whole (CursorAnswer).
func (r *Renderer) holding() bool {
	return r.transient && !r.known && r.owed > r.void && r.lift == nil && len(r.screen) > 0
}

// Screen is what a renderer knew of the screen when the live region was
// cleared, for one that takes the terminal over after it: the size, the
// row the cursor was left on (counted from 0 at the top), and the rows
// above it, from the top down, as drawn.
type Screen struct {
	Cols, Rows int
	Row        int
	Lines      []string
}

// State returns what the renderer knows of the screen, for a renderer that
// draws on the same terminal after it: gnosh started again by /restart.
// Call it after Clear, as the last thing drawn. ok is false when it knows
// too little to be of use: the cursor's row, or any row above it.
func (r *Renderer) State() (s Screen, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.known || r.stale || r.lift != nil || len(r.screen) > 0 || r.at <= 0 {
		return Screen{}, false
	}
	rows := r.pastRows(r.at)
	if len(rows) == 0 {
		return Screen{}, false
	}
	s = Screen{Cols: r.cols, Rows: r.rows, Row: r.at, Lines: make([]string, len(rows))}
	for i, l := range rows {
		s.Lines[i] = l.text
	}
	return s, true
}

// Restore takes up what the renderer before this one knew of the screen
// (State). Call it before anything is drawn, and before the first question
// about the cursor is answered: the rows are taken up only when the
// terminal is the size they were drawn at and its answer puts the cursor
// on the row the other renderer left it on, so that they are the rows
// right above where this one began.
func (r *Renderer) Restore(s Screen) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.Cols != r.cols || s.Rows != r.rows || s.Row <= 0 || s.Row >= r.rows || len(s.Lines) == 0 || r.known || len(r.past) > 0 {
		return
	}
	r.handed = &s
}

// takeHanded takes up the rows Restore was handed, now that the terminal
// has said the cursor began on row (counted from 0): when that is the row
// they were left above, they are the rows above everything this renderer
// has committed. Either way they are not looked at again.
func (r *Renderer) takeHanded(row int) {
	s := r.handed
	r.handed = nil
	if s == nil || row != s.Row || s.Cols != r.cols || s.Rows != r.rows {
		return
	}
	rows := make([]rline, 0, len(s.Lines)+len(r.past))
	for _, l := range s.Lines {
		rows = append(rows, r.prepare(l))
	}
	r.past = append(rows, r.past...)
	r.trimPast()
}
