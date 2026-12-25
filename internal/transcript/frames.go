package transcript

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is the frame rule: how the stack is read off the frame
// entries, and what a pop or a recorded slide takes out of the view. It
// follows spec/gnosh/frames.md (sections 3, 4 and 11); doc.go restates the
// rule in this package's own terms, CONFORMANCE.md lists every rule of the
// spec with the code and the test that holds it, and frames_spec_test.go
// holds them as examples.

// frame is a frame on a session's stack.
type frame struct {
	id, label string
	call      string // the tool call that entered it
	row       int    // the reply that made that call: an assistant row, or -1
	at        int    // how many rows come before its push entry
	ent       int    // its push entry
	total     int    // the session's token total when it was entered
	// asked is the first row of the person's message an asked frame was
	// entered for (AskedPushEntry), when it is in the conversation and
	// before the push's reply; -1 for every other frame.
	asked int
}

// cut is one pop or slide: the rows it covers and what it left behind.
type cut struct {
	kind                 FrameOp
	frame, label, result string
	ent                  int      // the frame entry that made it; -1 when planned by this call
	pushEnt              int      // the entry that entered the frame; -1 for a slide
	at                   int      // how many rows come before the entry that made it
	above                []string // the frames that stood above a popped frame, and stay
	// A slide concerns one frame on the stack, named by its push entry: the
	// frame whose start it cut, or the bottom frame for the rounds before
	// the first frame (before is then that frame's id). -1 for none.
	of     int
	before string
	live   bool

	// lo is the reply whose round stays in front of the cut (the push's
	// reply, or a slide's anchor) and hi the reply the cut ends before (the
	// pop's reply, or a slide's end). Either is -1 when it is not in the
	// conversation. pushCall and popCall are the tool calls that name them.
	// (A slide of whole exchanges ends before what was said to the model, a
	// prompt row; and a last resort's anchor is the prompt, or -1.)
	lo, hi            int
	pushCall, popCall string

	// The cut covers rows [from, to). Nothing is covered when from >= to;
	// reason then says why.
	from, to int
	reason   string
	// turn is the row the pop's own turn starts at: prompt rows of the
	// range at or after it are spared. A slide spares none.
	turn int
	// behind says the cut begins behind the summary, so the rows that
	// continue the summary stay.
	behind bool
	// noteRow and noteCall say where the cut's note goes: the result row
	// and the tool call whose answer gets it. noteRow is -1 for none.
	noteRow  int
	noteCall string
	// words says the cut is an answered exchange's: the prompt rows of its
	// range stay, and of every reply in it what it said. resultRow is the row
	// that holds what an aside or an answered exchange left behind (its
	// entry's Result), or -1; popCut and slideCut leave it zero and never
	// read it.
	words     bool
	resultRow int

	// What apply found.
	between, messages, tokens, spared, kept int
	note                                    string
	ents, sparedEnts                        []int   // with Trace: the entries taken, and the ones spared
	replies                                 []Reply // with Trace: the replies taken
}

// derived is what the frame entries of a conversation come to.
type derived struct {
	cuts      []cut
	stack     []frame      // the stack of the conversation's own session
	slid      map[int]bool // the push entries of frames on that stack whose start has slid
	unmatched []int        // pop entries that named a frame not on the stack
	made      []int        // for each frame event, the cut it made: an index into cuts, or -1
}

// derive walks the frame entries in order and reads off each session's
// stack and every cut (frames.md section 3).
//
// A push puts a frame on the stack of the session that wrote the entry. A
// pop takes the topmost frame with its id off that session's stack and
// makes a cut; frames above it stay, since the stack is the pushes without
// a matching pop, in order. A pop that names a frame not on the stack
// changes nothing. A move gives the frames of that session's stack that
// are the moved todo, or under it, their new ids, so that the pops that
// follow, which name them by those, find them. Entries written under another session id (the session a
// branch came from) keep their cuts but put nothing on this session's
// stack: a branch starts at the root.
func (c *conv) derive() *derived {
	type session struct {
		stack  []frame
		slides []int // live slides: indices into st.cuts
	}
	st := &derived{slid: map[int]bool{}, made: make([]int, len(c.events))}
	sessions := map[string]*session{}
	for n, ev := range c.events {
		st.made[n] = -1
		e := &c.entries[ev.ent]
		s := sessions[e.SessionID]
		if s == nil {
			s = &session{}
			sessions[e.SessionID] = s
		}
		c.walk(ev.at)
		switch e.Op {
		case OpPush:
			f := frame{
				id: e.Frame, label: e.Label, call: e.ToolUseID, row: c.callRow(e.ToolUseID),
				at: ev.at, ent: ev.ent, total: ev.total, asked: -1,
			}
			// (An asked frame: the message it names, a prompt the person
			// typed that began a turn of its own, before the push's reply
			// and not behind the summary.)
			if r, ok := c.bounds[e.Anchor]; e.Anchor != "" && ok && r >= c.start && f.row >= 0 && r < f.row &&
				c.rows[r].kind == rowPrompt && !c.rows[r].hidden && c.entries[c.rows[r].ent].UUID == e.Anchor && c.startsTurn(r) {
				f.asked = r
			}
			s.stack = append(s.stack, f)
		case OpPop:
			k := len(s.stack) - 1
			for k >= 0 && s.stack[k].id != e.Frame {
				k--
			}
			if k < 0 {
				st.unmatched = append(st.unmatched, ev.ent)
				continue
			}
			f := s.stack[k]
			var above []string
			for _, g := range s.stack[k+1:] {
				above = append(above, g.id)
			}
			s.stack = slices.Delete(s.stack, k, k+1)
			// A slide stays worth telling of only while the frame it
			// names is on the stack; an empty stack clears them all.
			s.slides = slices.DeleteFunc(s.slides, func(i int) bool {
				if len(s.stack) == 0 || st.cuts[i].of == f.ent {
					st.cuts[i].live = false
					return true
				}
				return false
			})
			cut := c.popCut(f, ev, e)
			cut.above = above
			st.cuts = append(st.cuts, cut)
			st.made[n] = len(st.cuts) - 1
		case OpSlide:
			cut := c.slideCut(ev, e, s.stack)
			st.cuts = append(st.cuts, cut)
			st.made[n] = len(st.cuts) - 1
			if cut.live {
				s.slides = append(s.slides, len(st.cuts)-1)
			}
		case OpAside, OpAnswered:
			// Neither is on a stack: each only takes its rows out.
			st.cuts = append(st.cuts, c.asideCut(ev, e))
			st.made[n] = len(st.cuts) - 1
		case OpMove:
			// The todo was moved, with the todos under it: the frames that
			// are among them go by their new ids, and so does what is still
			// told of a slide in one. Nothing is cut, and what was cut
			// before keeps the name it was cut under.
			for k := range s.stack {
				s.stack[k].id = MovedID(s.stack[k].id, e.Frame, e.To)
			}
			for _, i := range s.slides {
				st.cuts[i].frame = MovedID(st.cuts[i].frame, e.Frame, e.To)
			}
		}
	}
	if s := sessions[c.session]; s != nil {
		st.stack = s.stack
		for _, i := range s.slides {
			if st.cuts[i].frame != "" {
				st.slid[st.cuts[i].of] = true
			}
		}
	}
	return st
}

// popCut works out what the pop written as entry e takes out, for the
// frame f it closes (frames.md section 4.1).
//
//  1. The pop's reply is the assistant row that holds the pop's tool call.
//     If it is not in the conversation, nothing is removed.
//  2. If the same reply made the push, nothing is removed.
//  3. The cut starts after the last result row that answers a call of the
//     push's reply, and ends before the pop's reply. So the push round and
//     the pop round both stay whole.
//  4. When the cut begins behind the summary, the rows that continue the
//     summary stay (stays has that).
//  5. When the push's reply is not in the conversation, the cut starts at
//     the first assistant row after the push entry, and leaves no note.
//     (The spec's fallback starts at the last summary or the first row,
//     because its store knew a push only by its call. Here a push is an
//     entry with a place of its own, so the frame's start is still known,
//     and what came before it stays, as the rule itself says.)
//  6. An asked frame (AskedPushEntry) begins at the person's message it was
//     entered for: the cut starts at the first reply after that message, so
//     what the model looked at for it before the push goes too, the push's
//     round with it, and no note is left. Its push and pop may then share a
//     reply.
//  7. The prompt rows of the turn the pop is made in are spared (section
//     4.2).
func (c *conv) popCut(f frame, ev event, e *Entry) cut {
	cut := cut{
		kind: OpPop, frame: f.id, label: cmp.Or(e.Label, f.label), result: e.Result,
		ent: ev.ent, pushEnt: f.ent, of: -1, at: ev.at, noteRow: -1, turn: len(c.rows),
		lo: f.row, hi: -1, pushCall: f.call, popCall: e.ToolUseID,
	}
	popRow := c.callRow(e.ToolUseID)
	if popRow < 0 {
		cut.reason = "the reply that made the pop call is not in the conversation"
		return cut
	}
	cut.hi = popRow
	if f.asked >= 0 && popRow < f.row {
		// (A pop made before the push: step 2's, not step 6's.)
		f.asked = -1
	}
	if f.row == popRow && f.asked < 0 {
		cut.reason = "the frame was entered and left in one reply"
		return cut
	}
	from, lead, noteRow := c.popFrom(f)
	if from >= popRow {
		cut.reason = "nothing came between entering the frame and leaving it"
		return cut
	}
	cut.from, cut.to = from, popRow
	cut.behind = lead < c.start
	cut.noteRow, cut.noteCall = noteRow, f.call
	cut.turn = c.turnStart(popRow)
	return cut
}

// popFrom returns where a pop of the frame f begins to cut, whenever it is
// made: the first row after the round of the push's reply; that reply, the
// lead of the cut; and the row of the answer to the push call, where the
// pop's note goes, or -1. Without the push's reply the cut is led by the
// first reply after the push entry, and begins at it. An asked frame's cut
// is led by the first reply after the person's message, begins at it, and
// leaves no note (section 4.1 step 6).
func (c *conv) popFrom(f frame) (from, lead, answer int) {
	if f.asked >= 0 {
		from = f.asked
		for from < len(c.rows) && c.rows[from].kind != rowAssistant {
			from++
		}
		return from, from, -1
	}
	if f.row >= 0 {
		return c.lastAnswer(f.row) + 1, f.row, c.answerRow(f.row, f.call)
	}
	from = f.at
	for from < len(c.rows) && c.rows[from].kind != rowAssistant {
		from++
	}
	return from, from, -1
}

// slideCut works out what the recorded slide e takes out: the rows after
// its anchor's round and before the entry it ends at. stack is the stack of
// the session that wrote it, as it stood then.
//
// A last resort's (section 8.10) is of no frame. Its anchor is a line of words,
// right after which it begins, or none, and then it begins where the view did.
func (c *conv) slideCut(ev event, e *Entry, stack []frame) cut {
	cut := cut{kind: OpSlide, frame: e.Frame, ent: ev.ent, pushEnt: -1, of: -1, at: ev.at, noteRow: -1, turn: len(c.rows)}
	cut.lo, cut.hi = c.entryRow(e.Anchor, ev.at), c.entryRow(e.Until, ev.at)
	switch {
	case e.Anchor == "" || cut.lo >= 0 && !c.replyAt(cut.lo):
	case e.Frame != "":
		if k := topmost(stack, e.Frame, cut.lo); k >= 0 {
			cut.of = stack[k].ent
		}
	case len(stack) > 0:
		cut.of, cut.before = stack[0].ent, stack[0].id
	}
	cut.live = cut.of >= 0
	if cut.lo < 0 && e.Anchor != "" || cut.hi < 0 {
		cut.reason = "what bounds the slide is not in the conversation"
		return cut
	}
	c.bound(&cut, stack)
	return cut
}

// asideCut works out what the recorded aside, or answered exchange, e
// takes out. Its range is every row from the first row of the entry it
// begins at, up to the entry it ends before, or up to the frame entry
// itself when it names none.
//
// Of an aside nothing in the range stays but what continues a summary the
// cut began behind: no prompt is spared, since the aside is the person's
// words and all that answered them, and no note is put on an answer in
// front of it.
//
// Of an answered exchange the calls go, and the words stay: every prompt
// row, the person's and the harness's (stays), and of every reply what it
// said, its tool calls and its reasoning taken out of it (apply). A reply
// that said nothing goes, and so does every result row.
//
// Either leaves its Result, when it has one, as a hidden row where the
// frame entry stands (newConv laid it out; resultRow is that row). One
// whose bounds are not in the conversation (a rewind took them) takes
// nothing, and shows no result.
func (c *conv) asideCut(ev event, e *Entry) cut {
	cut := cut{kind: e.Op, label: e.Label, result: e.Result, ent: ev.ent, pushEnt: -1, of: -1, at: ev.at, noteRow: -1, resultRow: -1, turn: len(c.rows), lo: -1, hi: -1}
	cut.words = e.Op == OpAnswered
	if ev.at < len(c.rows) && c.rows[ev.at].ent == ev.ent {
		cut.resultRow = ev.at
	}
	from, ok := c.bounds[e.Anchor]
	if e.Anchor == "" || !ok || from < 0 {
		cut.reason = "the entry the aside begins at is not in the conversation"
		return cut
	}
	to := ev.at
	if e.Until != "" {
		if to, ok = c.bounds[e.Until]; !ok || to < 0 {
			cut.reason = "the entry the aside ends before is not in the conversation"
			return cut
		}
	}
	if from >= to {
		cut.reason = "nothing lies between the aside's bounds"
		return cut
	}
	cut.from, cut.to = from, to
	cut.behind = from < c.start
	return cut
}

// topmost returns the index of the frame of stack that a slide of the
// frame id, anchored at the row anchor, cut the start of: the topmost with
// that id that was entered by the anchor's reply, or else the topmost with
// that id; -1 when there is none. (mem never puts one frame on a stack
// twice, so the two are the same frame unless the transcript is not mem's.)
func topmost(stack []frame, id string, anchor int) int {
	found := -1
	for k := len(stack) - 1; k >= 0; k-- {
		if stack[k].id != id {
			continue
		}
		if anchor >= 0 && stack[k].row == anchor {
			return k
		}
		if found < 0 {
			found = k
		}
	}
	return found
}

// bound sets a slide's rows from its anchor (lo) and the row it ends
// before (hi), and names the two tool calls that mark them the way the
// spec's stored marker does (frames.md section 8.6): the first call of the
// anchor's reply, and the first call of the reply the cut ends before; or,
// when the slide cut a frame's start, the frame's own push call, and the
// push call of the frame above it if that is where the cut ends. The note
// goes on the answer to the first of the two. An anchor that is words, or
// no reply at all, has no answer to put one on.
func (c *conv) bound(cut *cut, stack []frame) {
	anchor, until := cut.lo, cut.hi
	cut.popCall = firstToolUse(c.rows[until].blocks)
	from, behind := c.start, anchor < c.start
	switch {
	case c.replyAt(anchor):
		from = c.lastAnswer(anchor) + 1
		cut.pushCall = firstToolUse(c.rows[anchor].blocks)
	case anchor >= 0:
		from = anchor + 1
		for from < until && c.rows[from].ent == c.rows[anchor].ent {
			from++
		}
	default:
		// (Where the view began when the slide was made: behind the summary,
		// if that came later.)
		behind = cut.ent >= 0 && c.summary > cut.ent
	}
	for k := range stack {
		if cut.frame == "" || stack[k].ent != cut.of {
			continue
		}
		if stack[k].row == anchor && stack[k].call != "" {
			cut.pushCall = stack[k].call
		}
		if k+1 < len(stack) && stack[k+1].row == until && stack[k+1].call != "" {
			cut.popCall = stack[k+1].call
		}
		break
	}
	if from >= until {
		cut.reason = "nothing lies between the slide's bounds"
		return
	}
	cut.from, cut.to, cut.behind = from, until, behind
	if cut.pushCall != "" {
		cut.noteRow, cut.noteCall = c.answerRow(anchor, cut.pushCall), cut.pushCall
	}
}

// walk notes the calls of the assistant rows before row at. The frame
// entries are walked in order, so the table read while handling one of them
// knows exactly the rows that come before it.
func (c *conv) walk(at int) {
	for ; c.walked < at && c.walked < len(c.rows); c.walked++ {
		row := &c.rows[c.walked]
		if row.kind != rowAssistant {
			continue
		}
		for i := range row.blocks {
			if b := &row.blocks[i]; b.Type == core.BlockToolUse && b.ID != "" {
				c.calls[b.ID] = c.walked
			}
		}
	}
}

// callRow returns the nearest assistant row, among those walked, that
// holds the tool call id, or -1.
func (c *conv) callRow(id string) int {
	if r, ok := c.calls[id]; ok && id != "" {
		return r
	}
	return -1
}

// entryRow returns the first row that came from the entry uuid, a bound of
// a slide's, when it is among the first at rows of the conversation, or -1.
func (c *conv) entryRow(uuid string, at int) int {
	if r, ok := c.bounds[uuid]; ok && uuid != "" && r >= 0 && r < at && c.entries[c.rows[r].ent].UUID == uuid {
		return r
	}
	return -1
}

// answers reports whether result row r holds the answer to a call of the
// assistant row a, or to the one call id when id is not empty.
func (c *conv) answers(r, a int, id string) bool {
	for i := range c.rows[r].blocks {
		res := &c.rows[r].blocks[i]
		if res.Type != core.BlockToolResult || id != "" && res.ToolUseID != id {
			continue
		}
		for j := range c.rows[a].blocks {
			if use := &c.rows[a].blocks[j]; use.Type == core.BlockToolUse && use.ID == res.ToolUseID {
				return true
			}
		}
	}
	return false
}

// lastAnswer returns the last result row that answers a call of the
// assistant row a, or a itself when none does. The rows up to it are a's
// round.
func (c *conv) lastAnswer(a int) int {
	last := a
	for r := a + 1; r < len(c.rows) && c.rows[r].kind != rowAssistant; r++ {
		if c.rows[r].kind == rowResult && c.answers(r, a, "") {
			last = r
		}
	}
	return last
}

// inside returns the reply whose round goes on past row r, or -1: r was said
// between the answers to its calls, by a hook, say. A cut that began or
// ended there would part a call from its answer.
func (c *conv) inside(r int) int {
	a := r - 1
	for a >= c.start && c.rows[a].kind != rowAssistant {
		a--
	}
	if a >= c.start && c.present(a) && c.lastAnswer(a) > r {
		return a
	}
	return -1
}

// answerRow returns the result row that answers the call id of the
// assistant row a, or -1.
func (c *conv) answerRow(a int, id string) int {
	for r := a + 1; r < len(c.rows) && c.rows[r].kind != rowAssistant; r++ {
		if c.rows[r].kind == rowResult && c.answers(r, a, id) {
			return r
		}
	}
	return -1
}

// firstToolUse returns the id of the first tool call among blocks.
func firstToolUse(blocks []core.Block) string {
	for i := range blocks {
		if blocks[i].Type == core.BlockToolUse {
			return blocks[i].ID
		}
	}
	return ""
}

// turn is a run of prompt rows that starts a turn: its first row, and the
// last prompt in it that the person typed.
type turn struct {
	start, prompt int
}

// turnStart returns the row at which the turn that holds the assistant
// row at begins (frames.md section 4.3).
//
// Going back from at, the nearest prompt the person typed is found, and
// with it the run of prompt rows it ends. That run starts the turn when
// what comes before it is nothing, the summary, a reply with no tool call
// (the answer to the turn before), or anything else when the nearest reply
// before it was cancelled or failed, or a turn's end is recorded between
// the two. Otherwise the prompt was folded into a turn already running, and
// the search goes on further back. When no such run is found the turn starts
// at the first row the model has.
//
// A turn's end is not a row, nor is a reply that holds nothing, but one that
// was cancelled or failed still ended its turn: c.halts has where both stand.
func (c *conv) turnStart(at int) int {
	c.findTurns()
	// The turns are in order: take the last whose prompt comes before at.
	i, _ := slices.BinarySearchFunc(c.turns, at, func(t turn, at int) int { return cmp.Compare(t.prompt, at) })
	if i == 0 {
		return c.start
	}
	return c.turns[i-1].start
}

// findTurns finds, the first time it is called, the runs of prompt rows that
// follow nothing, the summary, a reply with no tool call or one that was
// cancelled or failed, or a turn's end: with a prompt in it that the person
// typed, such a run starts a turn (turnStart), and with one or without, an
// exchange (exchanges).
func (c *conv) findTurns() {
	if c.turnsBuilt {
		return
	}
	c.turnsBuilt = true
	ended := c.endedBehind // the nearest reply so far was the last of its turn, whatever it held
	h := 0                 // the next of c.halts
	halt := func(r int) bool { return h < len(c.halts) && c.halts[h] <= r }
	for r := c.start; r < len(c.rows); {
		for ; halt(r); h++ {
			ended = true
		}
		if c.rows[r].kind != rowPrompt {
			if c.rows[r].kind == rowAssistant {
				ended = c.rows[r].ended
			}
			r++
			continue
		}
		first, typed := r, -1
		for ; r < len(c.rows) && c.rows[r].kind == rowPrompt && !(r > first && halt(r)); r++ {
			if !c.rows[r].hidden {
				typed = r
			}
		}
		starts := first == c.start || ended
		if !starts {
			before := &c.rows[first-1]
			starts = before.kind == rowAssistant && before.calls == 0
		}
		if !starts {
			continue
		}
		c.begins = append(c.begins, [2]int{first, r})
		if typed >= 0 {
			c.turns = append(c.turns, turn{start: first, prompt: typed})
		}
	}
}

// exchanges lists the rows at which an exchange begins, for a slide that
// takes whole ones (section 8.3): of each run of prompt rows that starts
// one, typed or not (a prompt of gnosh's own starts one too), the first
// row the model still has. A row that is not the first of its entry, which
// holds results as well, cannot be named as where a cut ends and is none; nor
// is one inside a round (a reply that was cancelled, with answers still to
// come after what a hook said).
func (c *conv) exchanges() []int {
	c.findTurns()
	var out []int
	for _, run := range c.begins {
		r := run[0]
		for r < run[1] && !c.present(r) {
			r++
		}
		if r < run[1] && (r == 0 || c.rows[r-1].ent != c.rows[r].ent) && c.inside(r) < 0 {
			out = append(out, r)
		}
	}
	return out
}

// startsTurn reports whether the typed prompt row r is in a run of prompt
// rows that starts a turn (section 4.3): the message began a turn of its
// own, and was not folded into one already running.
func (c *conv) startsTurn(r int) bool {
	c.findTurns()
	i, _ := slices.BinarySearchFunc(c.turns, r+1, func(t turn, at int) int { return cmp.Compare(t.start, at) })
	return i > 0 && c.turns[i-1].start <= r && r <= c.turns[i-1].prompt
}

// stays reports whether row r of the cut is left in the view: a prompt of
// the pop's own turn (the line an aside or an answered exchange left
// behind is of that exchange and of no turn: a pop takes it with the
// rest); a prompt of an answered exchange, or a reply in it that is
// words and nothing else; or a row that continues the summary when the
// cut began behind it.
func (c *conv) stays(cut *cut, r int) bool {
	row := &c.rows[r]
	if row.kind == rowPrompt && r >= cut.turn && !row.left {
		return true
	}
	if c.keeps(cut, r) {
		return true
	}
	return c.summary >= 0 && cut.behind && r >= c.start && r < c.cont
}

// keeps reports whether the cut is an answered exchange's and row r is of
// what such a cut leaves whole: a prompt row, or a reply that holds words
// and nothing else, no tool call and no reasoning. (Of any other reply
// its words stay, and the rest is taken out of it: apply.)
func (c *conv) keeps(cut *cut, r int) bool {
	if !cut.words {
		return false
	}
	row := &c.rows[r]
	if row.kind == rowPrompt {
		return true
	}
	if row.kind != rowAssistant {
		return false
	}
	blocks := row.blocks
	if s, ok := c.said[r]; ok {
		blocks = s
	}
	return len(blocks) > 0 && len(c.words(r)) == len(blocks)
}

// apply takes the cut's rows out of the view, counts what that freed, and
// puts the cut's note on the answer in front of it.
func (c *conv) apply(cut *cut) {
	if cut.from >= cut.to {
		if cut.kind.exchange() && cut.resultRow >= 0 {
			// Its bounds are not in the conversation: it took nothing, and
			// what it would have left behind is not shown either.
			c.removed[cut.resultRow] = true
		}
		return
	}
	calls := map[string]int{}
	total, lastEnt, lastTaken, lastKept := 0, -1, -1, -1
	for r := cut.from; r < cut.to; r++ {
		row := &c.rows[r]
		had := c.present(r)
		if c.stays(cut, r) {
			// A prompt of the pop's turn that a slide took earlier stays
			// taken: only what the model is left with counts as spared.
			if row.kind == rowPrompt && r >= cut.turn && !row.left && had {
				cut.spared++
				if c.trace {
					cut.sparedEnts = append(cut.sparedEnts, row.ent)
				}
			}
			if c.keeps(cut, r) && had && row.ent != lastKept {
				// (A user entry that is two rows is still one message.)
				cut.kept++
				lastKept = row.ent
			}
			continue
		}
		var said []core.Block
		if cut.words && row.kind == rowAssistant {
			said = c.words(r)
		}
		if row.kind == rowAssistant {
			for i := range row.blocks {
				if row.blocks[i].Type == core.BlockToolUse {
					calls[row.blocks[i].Name]++
					total++
				}
			}
			if c.trace {
				cut.replies = append(cut.replies, c.reply(r, !had))
			}
		}
		if row.ent != lastEnt {
			// A user entry that is two rows is still one message.
			cut.between++
			lastEnt = row.ent
		}
		if c.trace {
			cut.ents = append(cut.ents, row.ent)
		}
		if said != nil {
			// Of a reply of an answered exchange that holds more than
			// words (a tool call, reasoning), the words stay: from here
			// on the row is what it said, and counts as that much.
			if had {
				full := c.rowTokens(r)
				if c.said == nil {
					c.said = map[int][]core.Block{}
				}
				c.said[r] = said
				c.tokens[r] = c.est(core.Message{Role: core.RoleAssistant, Blocks: said})
				cut.tokens += full - c.tokens[r]
				if row.ent != lastTaken {
					cut.messages++
					lastTaken = row.ent
				}
			}
			continue
		}
		if had {
			c.removed[r] = true
			cut.tokens += c.rowTokens(r)
			if row.ent != lastTaken {
				cut.messages++
				lastTaken = row.ent
			}
		}
	}
	if cut.noteRow < 0 || cut.between == 0 || c.plain && cut.kind == OpSlide {
		// (A plain slide leaves the answer as it was: the model is told of
		// it at the end, and the server moves what follows the cut.)
		return
	}
	cut.note = noteText(cut.kind, calls, total, cut.between)
	c.addNote(cut.noteRow, note{call: cut.noteCall, text: cut.note, kind: cut.kind, to: cut.to})
}

// words returns what the assistant row r said, for an answered exchange's
// cut: its text blocks that hold something, as they stand after an
// earlier such cut; nil when it said nothing. Its tool calls and its
// reasoning are not among them.
func (c *conv) words(r int) []core.Block {
	blocks := c.rows[r].blocks
	if s, ok := c.said[r]; ok {
		blocks = s
	}
	var out []core.Block
	for i := range blocks {
		if blocks[i].Type == core.BlockText && strings.TrimSpace(blocks[i].Text) != "" {
			out = append(out, blocks[i])
		}
	}
	return out
}

// reply describes the assistant row r for the caller: whether it says
// anything, and its tool calls with their results. gone says an earlier
// cut or the summary had taken it out of the view already.
func (c *conv) reply(r int, gone bool) Reply {
	row := &c.rows[r]
	out := Reply{UUID: c.entries[row.ent].UUID, Gone: gone}
	for i := range row.blocks {
		b := &row.blocks[i]
		switch b.Type {
		case core.BlockText:
			if strings.TrimSpace(b.Text) != "" {
				out.Said = true
			}
		case core.BlockToolUse:
			call := Call{ID: b.ID, Name: b.Name, Input: b.Input, Path: filePath(b.Input)}
			if res, ent := c.result(r, b.ID); res != nil {
				call.Answered, call.IsError, call.Content = true, res.IsError, res.Content
				call.ResultUUID = c.entries[ent].UUID
			}
			out.Calls = append(out.Calls, call)
		}
	}
	return out
}

// result returns the block that answers the call id of the assistant row
// a, and the entry that holds it; or nil.
func (c *conv) result(a int, id string) (*core.Block, int) {
	if id == "" {
		return nil, -1
	}
	for r := a + 1; r < len(c.rows) && c.rows[r].kind != rowAssistant; r++ {
		if c.rows[r].kind != rowResult {
			continue
		}
		for i := range c.rows[r].blocks {
			if b := &c.rows[r].blocks[i]; b.Type == core.BlockToolResult && b.ToolUseID == id {
				return b, c.rows[r].ent
			}
		}
	}
	return nil, -1
}

// filePath returns the "file_path" argument of a tool call's input, or
// empty when it has none.
func filePath(input json.RawMessage) string {
	if len(input) == 0 {
		return ""
	}
	var args struct {
		FilePath string `json:"file_path"`
	}
	if json.Unmarshal(input, &args) != nil {
		return ""
	}
	return args.FilePath
}

// note is a line added to one answer of a result row.
type note struct {
	call string  // the tool call whose answer gets the line
	text string  // the line
	kind FrameOp // the kind of cut that made it
	to   int     // where that cut ends
}

// addNote records a note for result row r. An answer carries one note:
// a pop's wins over a slide's, and between two of a kind the one whose
// cut reaches furthest.
func (c *conv) addNote(r int, n note) {
	if c.notes == nil {
		c.notes = map[int][]note{}
	}
	for i, old := range c.notes[r] {
		if old.call != n.call {
			continue
		}
		if n.kind != old.kind && n.kind == OpPop || n.kind == old.kind && n.to > old.to {
			c.notes[r][i] = n
		}
		return
	}
	c.notes[r] = append(c.notes[r], n)
}

// noteText writes the line that tells the model what a cut removed
// (frames.md sections 4.4 and 8.6): the tool calls of the removed replies
// by name, or, when there were none, how many messages went. A slide's
// line differs from a pop's in how it ends, and, with no tool call, in
// leaving out "of work in it".
func noteText(kind FrameOp, calls map[string]int, total, messages int) string {
	end := "removed from your context when you popped it.]"
	if kind == OpSlide {
		end = "removed from your context to make room.]"
	}
	if total > 0 {
		names := make([]string, 0, len(calls))
		for name := range calls {
			names = append(names, name)
		}
		slices.Sort(names)
		for i, name := range names {
			names[i] = fmt.Sprintf("%s %d", name, calls[name])
		}
		word := "tool calls"
		if total == 1 {
			word = "tool call"
		}
		return fmt.Sprintf("[Then came the work in it, %d %s (%s), %s", total, word, strings.Join(names, ", "), end)
	}
	word := "messages"
	if messages == 1 {
		word = "message"
	}
	if kind == OpSlide {
		return fmt.Sprintf("[Then came %d %s, %s", messages, word, end)
	}
	return fmt.Sprintf("[Then came %d %s of work in it, %s", messages, word, end)
}

// withNotes returns row r's blocks with its notes added to the answers
// they belong to. The row's own blocks are not changed.
func (c *conv) withNotes(r int) []core.Block {
	notes := c.notes[r]
	if len(notes) == 0 {
		return c.rows[r].blocks
	}
	out := slices.Clone(c.rows[r].blocks)
	for _, n := range notes {
		for i := range out {
			if out[i].Type == core.BlockToolResult && out[i].ToolUseID == n.call {
				out[i].Content = appendLine(out[i].Content, n.text)
				break
			}
		}
	}
	return out
}

// appendLine returns content with line added to the end of its last text
// block, or as a text block of its own when it has none.
func appendLine(content []core.Block, line string) []core.Block {
	out := slices.Clone(content)
	for i := len(out) - 1; i >= 0; i-- {
		if out[i].Type != core.BlockText {
			continue
		}
		switch {
		case out[i].Text == "":
			out[i].Text = line
		case strings.HasSuffix(out[i].Text, "\n"):
			out[i].Text += line
		default:
			out[i].Text += "\n" + line
		}
		return out
	}
	return append(out, core.Text(line))
}

// cutInfo describes a cut for the caller.
func (c *conv) cutInfo(cut *cut) Cut {
	out := Cut{
		Kind: cut.kind, Frame: cut.frame, Label: cut.label, Result: cut.result,
		Planned: cut.ent < 0, Above: cut.above, Before: cut.before,
		PushCall: cut.pushCall, PopCall: cut.popCall,
		Between: cut.between, Messages: cut.messages, Tokens: cut.tokens, Spared: cut.spared,
		Note: cut.note, Live: cut.live, Reason: cut.reason,
	}
	if cut.ent >= 0 {
		out.UUID = c.entries[cut.ent].UUID
		if cut.kind.exchange() {
			out.Anchor = c.entries[cut.ent].Anchor
			out.Kept = cut.kept
		}
	}
	if cut.pushEnt >= 0 {
		out.PushUUID = c.entries[cut.pushEnt].UUID
	}
	if cut.lo >= 0 {
		out.PushReply = c.entries[c.rows[cut.lo].ent].UUID
	}
	if cut.hi >= 0 {
		out.PopReply = c.entries[c.rows[cut.hi].ent].UUID
	}
	if c.trace {
		out.Removed = c.uuids(cut.ents)
		out.SparedEntries = c.uuids(cut.sparedEnts)
		out.Replies = cut.replies
	}
	return out
}

// frames describes the stack for the caller.
func (c *conv) frames(st *derived) []Frame {
	var out []Frame
	for _, f := range st.stack {
		out = append(out, Frame{
			ID: f.id, Label: f.label, UUID: c.entries[f.ent].UUID, ToolUseID: f.call,
			Slid: st.slid[f.ent], TotalAtPush: f.total,
		})
	}
	return out
}

// report writes the stack and the cuts into info.
func (c *conv) report(st *derived, info *ViewInfo) {
	info.Stack = c.frames(st)
	for i := range st.cuts {
		cut := &st.cuts[i]
		if c.summary >= 0 && cut.at <= c.start {
			// The cut was made behind the summary: the view shows nothing
			// of it.
			continue
		}
		info.Cuts = append(info.Cuts, c.cutInfo(cut))
	}
	for _, ent := range st.unmatched {
		info.UnmatchedPops = append(info.UnmatchedPops, c.entries[ent].UUID)
	}
}
