package transcript

import (
	"slices"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is the cut points of a view (spec/gnosh/frames.md section
// 12.11): the places at which a cut yet to come can begin. The request
// after such a cut is this one up to that place and other from there on, so
// a model server that is told of the places can keep what it needs to go on
// from each. The view flags the block each stands at
// (core.Block.CutPoint), on its own copy.

// cutPoints notes where the cuts yet to come can begin. It is asked once
// every cut there is has been applied.
//
//   - A pop: for each frame on the stack, the answer to its push, where the
//     pop's note goes. When the push's reply is there and that answer is
//     lost, what follows its round; when the push is behind the summary,
//     the first reply after the summary; and in both cases also the first
//     reply from there on, since a pop leaves the prompts of its own turn.
//     An asked frame's pop begins at the first reply after the person's
//     message (section 4.1 step 6): that reply, the message itself (what
//     the pop spares joins it), and its push's place, for a slide inside it.
//   - A slide that takes rounds, in each stretch whose first round stays (what
//     comes before the first frame, and what follows the prompt being answered):
//     the answer that takes its note, or, when slides are plain, what follows
//     that round. (A slide that begins in the round that entered a frame, and
//     a plain one once that frame is popped, does so at the pop's place.)
//   - An exchange: the entries the caller names (ViewOptions.CutFrom).
//
// Where a summary cuts, the first message, is flagged on the finished view
// (View): a last resort begins there too, or after the prompt, which the
// caller names. A slide that takes whole exchanges begins after the first
// reply of its stretch that is words. It is rare, and that place is not
// flagged: what lies between it and the point before is little.
func (c *conv) cutPoints(st *derived, opts ViewOptions) {
	for _, f := range st.stack {
		c.framePoints(f)
		if f.asked >= 0 && f.row >= 0 {
			// (The person's message too: what the pop spares of its own
			// turn joins the message in front of the cut.)
			c.cutPoint(f.asked, -1, "")
			f.asked = -1
			c.framePoints(f)
		}
	}
	for _, s := range c.stretches(st, c.promptRow(opts.Prompt), 1) {
		a := c.anchor(s, byRound)
		if a < 0 || s.push >= 0 || c.plain && slices.ContainsFunc(st.stack, func(f frame) bool { return f.row == a }) {
			continue
		}
		answer, call := -1, firstToolUse(c.rows[a].blocks)
		if !c.plain && call != "" {
			answer = c.answerRow(a, call)
		}
		c.cutPoint(c.lastAnswer(a)+1, answer, call)
	}
	for _, uuid := range opts.CutFrom {
		if at, ok := c.bounds[uuid]; ok && at >= c.start {
			c.cutPoint(at, -1, "")
		}
	}
}

// framePoints notes where a pop of the frame f, on the stack, begins to cut:
// at the answer to its push, or the first row there is from where it
// begins, and then the first reply from there on.
func (c *conv) framePoints(f frame) {
	from, lead, answer := c.popFrom(f)
	if lead < c.start {
		from, answer = c.cont, -1
	}
	c.cutPoint(from, answer, f.call)
	if answer < 0 || !c.present(answer) {
		for from < len(c.rows) && !(c.present(from) && c.rows[from].kind == rowAssistant) {
			from++
		}
		c.cutPoint(from, -1, "")
	}
}

// cutPoint notes one: at the answer to call in the row answer, or, where
// the view has no such row, at the first row it has from the row from on.
func (c *conv) cutPoint(from, answer int, call string) {
	r := answer
	if r < 0 || !c.present(r) {
		call = ""
		r = max(from, c.start)
		for r < len(c.rows) && !c.present(r) {
			r++
		}
		if r == len(c.rows) {
			return
		}
	}
	if c.points == nil {
		c.points = map[int][]string{}
	}
	if !slices.Contains(c.points[r], call) {
		c.points[r] = append(c.points[r], call)
	}
}

// flagAnswer returns blocks with the answer to call flagged as a cut point,
// in a copy.
func flagAnswer(blocks []core.Block, call string) []core.Block {
	blocks = slices.Clone(blocks)
	for i := range blocks {
		if blocks[i].Type == core.BlockToolResult && blocks[i].ToolUseID == call {
			blocks[i].CutPoint = true
			break
		}
	}
	return blocks
}

// flagFirst returns blocks with the first flagged as a cut point, in a
// copy.
func flagFirst(blocks []core.Block) []core.Block {
	blocks = slices.Clone(blocks)
	blocks[0].CutPoint = true
	return blocks
}
