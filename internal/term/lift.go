package term

import "slices"

// A question or a menu that needs more rows than the screen has below the
// conversation used to push the conversation up the way any output does:
// the terminal scrolled its top rows into the scrollback. When the
// question closed, those rows could not come back, and the rows it had
// taken stood blank between the conversation and the prompt box, which
// stays on the bottom rows, until enough new lines filled them. On
// 13 December 2026 a twenty-row question about a release, taken back
// unanswered, left twenty-one blank rows in the middle of the screen of his
// chat on a machine at home (Jae: "[it] ux is broken right now").
//
// So a region the interface calls transient (SetTransient) lifts the
// conversation instead. The renderer draws the conversation's rows
// higher on the screen itself, from past, rather than letting the
// terminal scroll them away; when the region is short enough again it
// draws them back where they were, and only then are the lines committed
// in the meantime written, as any commit is. Nothing the lift showed goes
// into the scrollback, so nothing stands there twice and nothing is left
// blank. While the region is up, the rows lifted off the top of the
// screen are in neither the screen nor the scrollback; they are back as
// soon as it goes.
//
// A lift needs the renderer to know every row above the live region: the
// row the cursor is on (see Renderer) and, in past, the lines it committed
// there, which it keeps through a resize and takes over from the gnosh
// before it after /restart (known.go). Without them (just after a start
// under other output, or a Reset) the region scrolls the conversation up
// as before. A resize while the conversation is lifted ends the lift where
// it stands: the terminal has rearranged the screen, so the lifted rows
// cannot be drawn back where they were. The rows lifted off the top wait
// in limbo instead, and come back in place of the blank rows the region
// leaves when it gets shorter (unlimbo).

// lift is the state of the screen while a transient region lifts the
// conversation. Rows are counted from the top of the screen.
type lift struct {
	// base is the rows from the top of the screen down to the live
	// region as they stood when the lift began: where they go back to.
	// They are the last rows of past's lines (pastSplit): the lines
	// before past[cut] are wholly above them, and lead is the rows of
	// past[cut] that are, when base begins inside that line.
	base []rline
	cut  int
	lead []rline
	// held is what was committed during the lift, to be committed for
	// good when it ends; it is shown above the region meanwhile. seen
	// is how many of held's last rows the screen shows.
	held []rline
	seen int
	// drawn is what each row of the screen shows now.
	drawn []rline
}

// liftFirst comes first in every update. It goes on with a lift, ends
// it, or begins one, and says what the update proper must write first
// (the conversation drawn back where it was), whether the update is the
// lift's to draw, and what is to be committed: the lines a lift that
// ends held come before commit.
func (r *Renderer) liftFirst(commit []rline) (pre []byte, lifted bool, out []rline) {
	if l := r.lift; l != nil {
		if r.stale {
			return nil, false, r.dropLift(commit)
		}
		if r.wantsLift(commit) {
			return nil, true, commit
		}
		pre, commit = r.lower(commit)
		return pre, false, commit
	}
	if r.wantsLift(commit) && r.canLift() {
		r.raise()
		return nil, true, commit
	}
	return nil, false, commit
}

// wantsLift reports whether the live region is transient and, with the
// lines to commit, needs more rows than there are from the end of the
// conversation to the bottom of the screen: drawn the usual way, it
// would scroll rows of the conversation into the scrollback.
func (r *Renderer) wantsLift(commit []rline) bool {
	if !r.transient || !r.known || r.stale {
		return false
	}
	need := len(commit) + len(r.window())
	end := r.at - r.row
	if l := r.lift; l != nil {
		need += len(l.held)
		end = len(l.base)
	}
	return need > r.rows-end
}

// canLift reports whether the renderer knows every row above the live
// region: there is at least one, and the lines in past take them all
// (pastRows).
func (r *Renderer) canLift() bool {
	top := r.at - r.row
	return top > 0 && top < r.rows && len(r.pastRows(top)) == top
}

// raise begins a lift: the rows above the live region are the last rows
// of past's lines, and the rest of the screen is the region as last
// drawn.
func (r *Renderer) raise() {
	top := r.at - r.row
	l := &lift{}
	l.cut, l.lead, l.base = r.pastSplit(top)
	l.drawn = make([]rline, r.rows)
	copy(l.drawn, l.base)
	for i, s := range r.screen {
		if top+i >= r.rows {
			break
		}
		l.drawn[top+i] = s
	}
	r.lift = l
}

// paintLift draws the screen during a lift: the live region on the
// bottom rows and, above it, the last rows of the conversation as it
// stood when the lift began, followed by what was committed since. commit
// is held, not committed. Only the rows that changed are drawn.
func (r *Renderer) paintLift(commit []rline) error {
	l := r.lift
	l.held = append(l.held, commit...)
	vis := r.window()
	h := len(vis)
	k := r.rows - h
	above := len(l.base) + len(l.held)
	desired := make([]rline, 0, r.rows)
	for i := above - k; i < above; i++ {
		switch {
		case i < 0:
			desired = append(desired, rline{})
		case i < len(l.base):
			desired = append(desired, l.base[i])
		default:
			desired = append(desired, l.held[i-len(l.base)])
		}
	}
	l.seen = min(len(l.held), k)
	desired = append(desired, vis...)

	// The cursor goes where it was asked for, or, hidden, to the top left
	// of the region, as everywhere else.
	row, to := k, 0
	if r.wantShown && h > 0 {
		row += min(max(r.wantRow-(len(r.lines)-h), 0), h-1)
		to = min(r.wantCol, r.cols-1)
	}
	b := r.body[:0]
	at, col := r.at, r.col
	drew := false
	for i, d := range desired {
		if l.drawn[i].text == d.text {
			continue
		}
		b = moveRows(b, at, i)
		at = i
		b = append(b, '\r')
		b = append(b, EraseLine...)
		b = append(b, d.text...)
		col, drew = -1, true
	}
	b = moveRows(b, at, row)
	if at != row {
		col = -1
	}
	if col != to {
		if to == 0 {
			b = append(b, '\r')
		} else {
			b = append(b, CursorColumn(to+1)...)
		}
	}

	l.drawn = desired
	r.body = b
	r.screen = append(r.screen[:0], vis...)
	r.row, r.col = row-k, to
	r.at = row
	// The renderer placed the cursor by its own count: answers to
	// questions about it that are still on their way no longer count.
	r.void, r.moved = r.owed, r.moved[:0]
	return r.send(b, drew)
}

// lower ends a lift. It returns what draws the conversation back where it
// stood, for the update to write first, and the lines to commit: what
// the lift held, then commit. The renderer is left as if the region had
// been drawn below the conversation all along, with the rows below it
// showing what the lift drew there, for the update to draw over.
func (r *Renderer) lower(commit []rline) ([]byte, []rline) {
	l := r.lift
	r.lift = nil
	top := len(l.base)
	var b []byte
	at := r.at
	for i, s := range l.base {
		if l.drawn[i].text == s.text {
			continue
		}
		b = moveRows(b, at, i)
		at = i
		b = append(b, '\r')
		b = append(b, EraseLine...)
		b = append(b, s.text...)
	}
	b = moveRows(b, at, top)
	b = append(b, '\r')
	r.at = top
	r.screen = append(r.screen[:0], l.drawn[top:]...)
	r.row, r.col = 0, 0
	r.void, r.moved = r.owed, r.moved[:0]
	return b, append(l.held, commit...)
}

// dropLift ends a lift after the terminal was resized: it rearranged the
// screen as the lift drew it, so nothing can be drawn back where it was.
// The rows the lift showed above the region stay where the terminal put
// them, the region among them, and the update starts over from the
// region's top as after any resize. Those rows are the conversation's
// last ones, whether the lift held them or they were in base, so past
// ends with them now, as they stand. The rows above them, which the lift
// had drawn off the top of the screen, stand neither on the screen nor in
// the scrollback: they wait in limbo, which belongs right before them
// (limboAt), and come back as soon as there are rows for them, in place
// of blank rows (unlimbo). Nothing that was held is drawn now, and commit
// is committed as any commit is.
func (r *Renderer) dropLift(commit []rline) []rline {
	l := r.lift
	r.lift = nil
	all := append(slices.Clone(l.base), l.held...)
	// How many rows the lift showed above the region: the screen as it
	// drew it, less the region.
	shown := max(len(l.drawn)-len(r.screen), 0)
	from := max(len(all)-shown, 0)
	// (Rows still in limbo from an earlier resize are let go of: where
	// they belong among these is no longer known.)
	r.limbo = all[:from:from]
	r.past = append(append(r.past[:l.cut:l.cut], l.lead...), all[from:]...)
	r.limboAt = l.cut + len(l.lead)
	r.trimPast()
	return commit
}

// trimPast keeps the last pastLines lines of past, and limbo's place among
// them; limbo goes when its place does.
func (r *Renderer) trimPast() {
	over := len(r.past) - pastLines
	if over <= 0 {
		return
	}
	r.past = append(r.past[:0], r.past[over:]...)
	if r.limboAt -= over; r.limboAt < 0 {
		r.limbo, r.limboAt = nil, 0
	}
}

// endLift ends a lift without drawing anything, for Reset: what was held
// and never shown waits for the next update.
func (r *Renderer) endLift() {
	l := r.lift
	if l == nil {
		return
	}
	r.lift = nil
	r.waiting = append(r.waiting, l.held[:len(l.held)-l.seen]...)
}

// remember adds rows just committed to past, which keeps the last
// pastLines of them.
func (r *Renderer) remember(rows []rline) {
	if len(rows) == 0 {
		return
	}
	r.past = append(r.past, rows...)
	r.trimPast()
	// Rows in limbo come back right above the rows that followed them on
	// the screen (unlimbo). Once more lines are committed those rows may
	// scroll away, and limbo's place with them: what is still in limbo
	// is let go of.
	r.limbo, r.limboAt = nil, 0
}

// moveRows appends to b what moves the cursor from row from to row to of
// the screen, both on it: "cursor up" or "cursor down", which stops at
// the bottom of the screen instead of scrolling it.
func moveRows(b []byte, from, to int) []byte {
	switch {
	case to < from:
		b = append(b, CursorUp(from-to)...)
	case to > from:
		b = append(b, CursorDown(to-from)...)
	}
	return b
}
