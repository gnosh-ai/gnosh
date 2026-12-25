package transcript

import "slices"

// This file is the slide: what leaves the view, without leaving a frame,
// when the view is over its budget. It follows spec/gnosh/frames.md
// section 8. A slide is planned here and then recorded as a frame entry
// (op "slide"), so that every later view cuts the same place. Nothing else
// makes room by itself: no conversation is ever too much for it (section
// 8.10, DECISIONS 497).

// planSlides picks, applies and returns the cuts of a slide that frees at
// least need tokens, or as much as can go.
//
// What goes, in order, until enough is freed: the oldest rounds of each
// stretch of the conversation (stretches), from the first stretch to the
// last. That is
//
//	(a) the rounds before the first frame, from the summary (or the start)
//	    to the bottom frame's push;
//	(b) each frame that has a frame above it, from the bottom: its whole
//	    body, from its push round to the next frame's push;
//	(c) the oldest rounds of the frame the session stands in.
//
// The root is a frame too. A session that stands in no frame has the
// oldest rounds of its root cut, from the summary (or the start) on, as
// (a) cuts them before a first frame, and its newest rounds kept as (c)
// keeps a frame's (DECISIONS 402: "it should always operate in a frame").
//
// Every such cut starts after a round that stays (the first round of the
// stretch, or the frame's push round) and ends before a reply with a tool
// call, so no call is parted from its result and each open frame keeps the
// round that entered the next. Where the cut may end anywhere, (a) and
// (c), it is the shortest that frees the need and at least half of the
// stretch; if none does, the longest. The prompt the model is answering is
// never cut: it parts the stretch it lies in in two, one before it and one
// after it.
//
// Rounds are not all there is. In a talk there are none, or few. When all
// the rounds that can go do not free the need, whole exchanges go too, in
// the same stretches: from after the first reply that is words to before
// something that was said to the model later (exchanges). Whichever of the
// two kinds frees more goes first, and then the other.
//
// Last, when the caller says that the request cannot be sent as it is
// (ViewOptions.LastResort), what those leave goes as well, but the prompt
// being answered, the newest reply and the lines the conversation opens with
// (lastCuts).
//
// A plain slide (ViewOptions.PlainSlides, for a model server that moves
// what a slide keeps) makes the first of those cuts and stops, so that
// what stays is two pieces the server can move, not three with a short one
// between that it would read again; the loop sends the request after it
// and slides again before the next. Its cut starts a round later where the
// last row before it and the first after it would be of one role, which
// the view would join into one message, written otherwise than the first
// was.
func (c *conv) planSlides(st *derived, need int, opts ViewOptions) []cut {
	if need <= 0 {
		return nil
	}
	prompt := c.promptRow(opts.Prompt)
	parts := c.stretches(st, prompt, max(opts.KeepRounds, 1))

	var out []cut
	// take makes a cut, and reports whether the slide is done: enough freed,
	// or one cut made when it is plain.
	take := func(ct cut) bool {
		c.apply(&ct)
		out = append(out, ct)
		if ct.frame != "" {
			st.slid[ct.of] = true
		}
		need -= ct.tokens
		return need <= 0 || c.plain
	}
	order := []step{byRound, byExchange}
	if n := c.most(parts, byRound); n < need && n < c.most(parts, byExchange) {
		slices.Reverse(order)
	}
	for _, by := range order {
		for _, s := range parts {
			if ct, ok := c.slideIn(st, s, by, need); ok && take(ct) {
				return out
			}
		}
	}
	if opts.LastResort && prompt >= c.start {
		for _, bounds := range c.lastCuts(prompt) {
			if ct, ok := c.plan(st, -1, bounds[0], bounds[1]); ok && take(ct) {
				return out
			}
		}
	}
	return out
}

// step is what the cuts of a slide take the conversation by.
type step uint8

const (
	// byRound: the cut starts after a round that stays and ends before
	// another: rounds go, with what was said between them.
	byRound step = iota
	// byExchange: it starts after a reply that is words and ends before what
	// was said to the model later: whole exchanges go.
	byExchange
)

// stretch is a run of rows whose oldest steps a slide can take. The
// conversation is parted into them by what has to stay whatever goes: the
// round that entered each frame on the stack, and the prompt being
// answered.
type stretch struct {
	// frame is the frame of the stack whose body it is of, or -1: it lies
	// outside them. (The root has no name.)
	frame int
	// push is the reply that entered that frame, when the stretch begins
	// after its round: a cut by rounds starts there. It is -1 for any other
	// stretch, whose own first round then stays in front of the cut.
	push int
	// The stretch is the rows [from, end). A cut by rounds may end before
	// any round up to the row last, which is end when that is a round, less
	// the newest keep-1.
	from, last, end, keep int
	// whole says that what follows the push goes in one piece.
	whole bool
}

// stretches lists them in the order a slide takes them, which is that of
// the conversation: what comes before the first frame, then the body of
// each frame from the bottom, up to the push of the frame above it, and of
// the last the newest keep rounds stay. The prompt the model is answering
// (its row, or -1) parts the one it lies in.
//
// A frame whose push the model no longer has (it is behind a summary, a
// pop or a last resort took it, or no call is known for it) bounds
// nothing: its rows are of the stretch they lie in. When no push comes
// before them, that stretch is the body of the topmost such frame below
// the first push there is.
func (c *conv) stretches(st *derived, prompt, keep int) []stretch {
	var have []int // the frames whose push the model has, by their places on the stack
	for i, f := range st.stack {
		if f.row >= 0 && c.present(f.row) {
			have = append(have, i)
		}
	}
	var out []stretch
	add := func(s stretch) {
		if prompt < s.from || prompt >= s.end {
			out = append(out, s)
			return
		}
		before, after := s, s
		before.last, before.end, before.keep, before.whole = prompt-1, prompt, 1, false
		after.push, after.from, after.whole = -1, prompt+1, false
		out = append(out, before, after)
	}
	n := len(c.rows)
	first := stretch{frame: len(st.stack) - 1, push: -1, from: c.start, last: n - 1, end: n, keep: keep}
	if len(have) > 0 {
		at := st.stack[have[0]].row
		first.frame, first.last, first.end, first.keep = have[0]-1, at, at, 1
	}
	add(first)
	for k, i := range have {
		push := st.stack[i].row
		s := stretch{frame: i, push: push, from: c.lastAnswer(push) + 1, last: n - 1, end: n, keep: keep}
		if k+1 < len(have) {
			at := st.stack[have[k+1]].row
			s.last, s.end, s.keep, s.whole = at, at, 1, true
		}
		add(s)
	}
	return out
}

// anchor returns the reply that stays in front of a cut of s: the push of
// its frame or its first round, or, by exchanges, its first reply that is
// words. It is -1 when there is none.
func (c *conv) anchor(s stretch, by step) int {
	if by == byRound {
		if s.push >= 0 {
			return s.push
		}
		return c.firstRound(s.from, s.last)
	}
	for r := s.from; r < s.end; r++ {
		if c.present(r) && c.rows[r].kind == rowAssistant && !c.round(r) {
			return r
		}
	}
	return -1
}

// ends lists the rows a cut of s that starts after the reply anchor (and
// what answers its calls) may end before, in order.
func (c *conv) ends(s stretch, by step, anchor int) []int {
	var out []int
	switch {
	case by == byExchange:
		for _, r := range c.exchanges() {
			if r > anchor && r <= s.end {
				out = append(out, r)
			}
		}
	case s.whole:
		out = append(out, s.end)
	default:
		for r := c.lastAnswer(anchor) + 1; r <= s.last && r < len(c.rows); r++ {
			if c.round(r) {
				out = append(out, r)
			}
		}
	}
	return out[:max(len(out)-(s.keep-1), 0)]
}

// most is about how many tokens cuts by the steps by can free of parts.
func (c *conv) most(parts []stretch, by step) int {
	n := 0
	for _, s := range parts {
		if a := c.anchor(s, by); a >= 0 {
			if ends := c.ends(s, by, a); len(ends) > 0 {
				n += c.span(c.lastAnswer(a)+1, ends[len(ends)-1])
			}
		}
	}
	return n
}

// slideIn works out the cut of s, by the steps by, that frees need tokens,
// and says whether there is one.
func (c *conv) slideIn(st *derived, s stretch, by step, need int) (cut, bool) {
	anchor := c.anchor(s, by)
	for anchor >= 0 {
		until := c.partial(c.lastAnswer(anchor)+1, s.end, need, c.ends(s, by, anchor))
		if until < 0 {
			break
		}
		ct, ok := c.plan(st, s.frame, anchor, until)
		if !ok || !c.plain || !c.joins(&ct) {
			return ct, ok
		}
		// (Only a round whose calls were never answered leaves a reply in
		// front of the cut that a reply after it would join.)
		anchor = c.firstRound(c.lastAnswer(anchor)+1, ct.to-1)
	}
	return cut{}, false
}

// lastCuts gives the bounds of the cuts of a last resort, in order: what
// comes between the view's first message, which holds the task, and the
// message the prompt being answered (its row) is in; what lies between that
// prompt and the newest reply; the view's first message; and what stands
// before the prompt in its own message, such as a prompt that was never
// answered. What is left is the prompt, all from the newest reply on, and
// the lines the view opens with (conv.opens): the person's instruction files
// are among them, and no request may go out without those. What stands ahead
// of the lines goes with the first message.
//
// The newest reply may come before the prompt, which was then folded into
// its turn: the model has not read the results of that round yet, and it
// stays. It goes when an exchange began after it. A round that the prompt
// itself lies in stays whole.
func (c *conv) lastCuts(prompt int) [][2]int {
	newest := len(c.rows) - 1
	for newest >= c.start && !(c.present(newest) && c.rows[newest].kind == rowAssistant) {
		newest--
	}
	c.findTurns()
	unread := newest >= c.start && newest < prompt && !slices.ContainsFunc(c.begins, func(run [2]int) bool { return run[0] > newest })
	// before is where a cut that leaves row r ends: at r, or at the reply
	// whose round stays with it.
	before := func(r int) int {
		if a := c.inside(r); a >= 0 {
			r = a
		} else if r > c.start && c.rows[r-1].ent == c.rows[r].ent {
			// (Its entry holds results too.)
			for r--; r > c.start && c.rows[r].kind != rowAssistant; {
				r--
			}
		}
		if unread {
			r = min(r, newest)
		}
		return r
	}
	// last is the last row of the message the prompt row r is in.
	last := func(r int) int {
		for r+1 < len(c.rows) && c.rows[r+1].kind == rowPrompt {
			r++
		}
		return r
	}
	message := prompt
	for message > c.start && c.rows[message-1].kind == rowPrompt {
		message--
	}
	after := last(prompt)
	if a := c.inside(after); a >= 0 {
		after = a
	}
	cuts := [][2]int{{after, newest}}
	open := -1 // the last of the lines the view opens with
	if c.open > c.opens {
		cuts = append(cuts, [2]int{-1, c.opens})
		open = c.open - 1
	}
	cuts = append(cuts, [2]int{open, before(message)}, [2]int{open, before(prompt)})
	first := c.start
	for first < newest && !c.present(first) {
		first++
	}
	if c.rows[first].kind == rowPrompt {
		cuts = slices.Insert(cuts, 0, [2]int{last(first), before(message)})
	}
	return cuts
}

// plan works out the cut from after what the row anchor bounds to before
// the row until, for the frame i of the stack whose start it cuts (-1 for
// what lies outside the frames), and says whether it takes anything. The
// anchor is a reply, whose round stays in front of the cut; or, a last
// resort's, a line of words the cut begins after, or -1: it begins where the
// view does.
func (c *conv) plan(st *derived, i, anchor, until int) (cut, bool) {
	named := func(r int) bool { return c.entries[c.rows[r].ent].UUID != "" }
	if until < 0 || !named(until) || anchor >= 0 && !named(anchor) {
		return cut{}, false
	}
	ct := cut{kind: OpSlide, ent: -1, pushEnt: -1, of: -1, at: len(c.rows), noteRow: -1, turn: len(c.rows), lo: anchor, hi: until}
	switch {
	case i >= 0:
		ct.frame, ct.of = st.stack[i].id, st.stack[i].ent
	case len(st.stack) > 0 && c.replyAt(anchor):
		ct.of, ct.before = st.stack[0].ent, st.stack[0].id
	}
	ct.live = ct.of >= 0
	c.bound(&ct, st.stack)
	if ct.from >= ct.to || c.span(ct.from, ct.to) == 0 {
		return cut{}, false
	}
	return ct, true
}

// joins reports whether the cut ct would leave two rows of one role side
// by side: the last row before its end that the model would still have,
// and the first after it. The view joins such rows into one message.
func (c *conv) joins(ct *cut) bool {
	after := -1
	for r := ct.to; r < len(c.rows); r++ {
		if c.present(r) {
			after = r
			break
		}
	}
	if after < 0 {
		return false
	}
	for r := ct.to - 1; r >= c.start; r-- {
		if !c.present(r) || r >= ct.from && !c.stays(ct, r) {
			continue
		}
		return c.rows[r].role() == c.rows[after].role()
	}
	// Nothing of the conversation stands before it but the summary, which
	// is the user's.
	return c.summary >= 0 && c.rows[after].kind != rowAssistant
}

// promptRow returns the prompt row that came from the entry uuid, or -1.
func (c *conv) promptRow(uuid string) int {
	if uuid == "" {
		return -1
	}
	for r := len(c.rows) - 1; r >= 0; r-- {
		if c.rows[r].kind == rowPrompt && c.entries[c.rows[r].ent].UUID == uuid {
			return r
		}
	}
	return -1
}

// replyAt reports whether r is the row of a reply.
func (c *conv) replyAt(r int) bool { return r >= 0 && c.rows[r].kind == rowAssistant }

// round reports whether row r is a reply with a tool call that the model
// still has: the start of a round. (A reply of an answered exchange,
// whose calls were taken out of it, is none: it is words.)
func (c *conv) round(r int) bool {
	if _, words := c.said[r]; words {
		return false
	}
	return c.present(r) && c.rows[r].kind == rowAssistant && c.rows[r].calls > 0
}

// firstRound returns the first round in rows [lo, hi], or -1.
func (c *conv) firstRound(lo, hi int) int {
	for r := max(lo, c.start); r <= hi && r < len(c.rows); r++ {
		if c.round(r) {
			return r
		}
	}
	return -1
}

// partial picks where a cut that starts at the row from should end, of the
// rows ends, in order. It ends at the first that frees at least need tokens
// and at least half of what the rows up to end hold; at the last when none
// frees that much. It returns -1 when the cut would free nothing.
func (c *conv) partial(from, end, need int, ends []int) int {
	target := max(need, c.span(from, end)/2)
	until, freed, r := -1, 0, from
	for _, e := range ends {
		for ; r < e; r++ {
			if c.present(r) {
				freed += c.rowTokens(r)
			}
		}
		until = e
		if freed >= target {
			break
		}
	}
	if freed == 0 {
		return -1
	}
	return until
}

// slideEntry makes the frame entry that records a planned slide.
func (c *conv) slideEntry(ct *cut) Entry {
	e := Entry{Type: TypeFrame, Op: OpSlide, Frame: ct.frame, Until: c.entries[c.rows[ct.hi].ent].UUID}
	if ct.lo >= 0 {
		e.Anchor = c.entries[c.rows[ct.lo].ent].UUID
	}
	return e
}
