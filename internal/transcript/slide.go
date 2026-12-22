package transcript

// This file is the slide: what leaves the view, without leaving a frame,
// when the view is over its budget. It follows spec/gnosh/frames.md
// section 8. A slide is planned here and then recorded as a frame entry
// (op "slide"), so that every later view cuts the same place.

// planSlides picks, applies and returns the cuts of a slide that frees at
// least need tokens, or as much as can go.
//
// What goes, in order, until enough is freed:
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
// Every cut starts after a round that stays (the first round of the
// region, or the frame's push round) and ends before a reply with a tool
// call, so no call is parted from its result and each open frame keeps the
// round that entered the next. Where the cut may end anywhere, (a) and
// (c), it is the shortest that frees the need and at least half of the
// region; if none does, the longest. The prompt the model is answering is
// never cut: a region that holds it is cut before it, and in (a) after it
// as well. The walk stops at the first frame whose push the model no
// longer has.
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
	keep := max(opts.KeepRounds, 1)
	prompt := c.promptRow(opts.Prompt)

	var push []int // the push rows of the frames, bottom up, while the model has them
	for _, f := range st.stack {
		if f.row < 0 || !c.present(f.row) {
			break
		}
		push = append(push, f.row)
	}
	if len(st.stack) > 0 && len(push) == 0 {
		return nil
	}

	var out []cut
	// plan works out the cut from after anchor's round to before until,
	// for the frame i of the stack whose start it cuts (-1 for the rounds
	// before the first frame, and with no frame for the root's own), and
	// says whether there is one.
	plan := func(i, anchor, until int) (cut, bool) {
		if until < 0 || c.entries[c.rows[anchor].ent].UUID == "" || c.entries[c.rows[until].ent].UUID == "" {
			return cut{}, false
		}
		ct := cut{kind: OpSlide, ent: -1, pushEnt: -1, at: len(c.rows), noteRow: -1, turn: len(c.rows), live: true, lo: -1, hi: -1}
		switch {
		case i >= 0:
			ct.frame, ct.of = st.stack[i].id, st.stack[i].ent
		case len(st.stack) > 0:
			ct.of, ct.before = st.stack[0].ent, st.stack[0].id
		default:
			ct.live = false // the root's: no frame on the stack names it
		}
		c.bound(&ct, anchor, until, st.stack)
		if ct.from >= ct.to || c.span(ct.from, ct.to) == 0 {
			return cut{}, false
		}
		return ct, true
	}
	// slide cuts from after anchor's round to before the reply end gives
	// for it, and reports whether the slide is done: enough freed, or one
	// cut made when it is plain.
	slide := func(i, anchor int, end func(anchor int) int) bool {
		ct, ok := plan(i, anchor, end(anchor))
		for c.plain && ok && c.joins(&ct) {
			next := c.firstRound(c.lastAnswer(anchor)+1, ct.to-1)
			if next < 0 {
				return false
			}
			anchor = next
			ct, ok = plan(i, anchor, end(anchor))
		}
		if !ok {
			return false
		}
		c.apply(&ct)
		out = append(out, ct)
		if i >= 0 {
			st.slid[ct.of] = true
		}
		need -= ct.tokens
		return need <= 0 || c.plain
	}
	// upTo is the end of a cut that may end before any round up to last,
	// less the newest k-1 (partial).
	upTo := func(last, end, k int) func(int) int {
		return func(a int) int { return c.partial(a, last, end, need, k) }
	}

	// (a) The rounds outside the frames: before the first, or with none on
	// the stack the root's.
	for _, g := range c.regions(st, prompt, keep) {
		if slide(-1, g.anchor, upTo(g.last, g.end, g.keep)) {
			return out
		}
	}

	// (b) Each frame with a frame above it, from the bottom.
	for i := 0; i+1 < len(push); i++ {
		a, next := push[i], push[i+1]
		end := func(int) int { return next }
		if prompt > a && prompt < next {
			end = upTo(prompt-1, prompt, 1)
		}
		if slide(i, a, end) {
			return out
		}
	}

	// (c) The frame the session stands in.
	if n := len(push); n > 0 && n == len(st.stack) {
		a := push[n-1]
		last, end, k := len(c.rows)-1, len(c.rows), keep
		if prompt > a {
			last, end, k = prompt-1, prompt, 1
		}
		slide(n-1, a, upTo(last, end, k))
	}
	return out
}

// region is a stretch of rows outside every frame whose oldest rounds a
// slide can take. The round of the reply anchor stays in front of the cut,
// which may end before any round up to the row last, less the newest
// keep-1; end is where the stretch ends.
type region struct{ anchor, last, end, keep int }

// regions lists them in the order a slide takes them: the rounds before
// the first frame, or, when the session stands in no frame, all of the
// conversation, of which the newest keep rounds stay. When the prompt the
// model is answering (its row, or -1) lies in it, that is two: the turns
// before the prompt, and then the turn's own rounds. The round that entered
// the bottom frame anchors its stretch when no other comes before it: there is
// nothing to take after it yet, and a slide begins there once that frame is
// popped. There is none while the model no longer has that round.
func (c *conv) regions(st *derived, prompt, keep int) []region {
	last, end := len(c.rows)-1, len(c.rows)
	if len(st.stack) > 0 {
		bottom := st.stack[0].row
		if bottom < 0 || !c.present(bottom) {
			return nil
		}
		last, end, keep = bottom, bottom, 1
	}
	var out []region
	add := func(from, last, end, keep int) {
		if a := c.firstRound(from, last); a >= 0 {
			out = append(out, region{a, last, end, keep})
		}
	}
	from := c.start
	if prompt >= c.start && prompt < end {
		add(from, prompt-1, prompt, 1)
		from = prompt + 1
	}
	add(from, last, end, keep)
	return out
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

// partial picks where a cut that starts after anchor's round should end.
// The cut may end before any round that starts in rows [from, last], less
// the newest keep-1 of them. It ends at the first that frees at least need
// tokens and at least half of what the rows up to end hold; at the last
// when none frees that much. It returns -1 when the cut would free
// nothing.
func (c *conv) partial(anchor, last, end, need, keep int) int {
	from := c.lastAnswer(anchor) + 1
	var ends []int
	for r := from; r <= last && r < len(c.rows); r++ {
		if c.round(r) {
			ends = append(ends, r)
		}
	}
	if len(ends) < keep {
		return -1
	}
	ends = ends[:len(ends)-(keep-1)]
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
	return Entry{
		Type:   TypeFrame,
		Op:     OpSlide,
		Frame:  ct.frame,
		Anchor: c.entries[c.rows[ct.lo].ent].UUID,
		Until:  c.entries[c.rows[ct.hi].ent].UUID,
	}
}
