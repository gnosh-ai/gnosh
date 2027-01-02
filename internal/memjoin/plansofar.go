package memjoin

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The plan of the todo in hand, given back where the model lacks it
// (spec/DECISIONS.md item 526). A frame of the active tree (the frames from
// the way back, or from the bottom, to the top, with the session's /goal
// under them while that tree is the goal's own) needs its level, its
// thoughts and what was closed or begun under it, once part of its work is
// out of the view: a slide took rows of its body, or a last resort or a
// summary took its push round (the /goal's: any summary). It has its level
// while the row that last gave it is in the view and stands after the
// newest row that the cut took. A frame that needs its level and lacks it
// is given it once, where the moment is: in a note after a slide's line
// (planAfterSlide), in the answer of a call that pops back to it
// (onMemFrames), after a summary's digest (afterSummary). A push gives its
// own (mem's enter). The row that gives it is marked beside it in the
// session's file, so a session opened again reads the same.

const (
	// srcPlan is the source of the note that gives the plan back after a
	// summary; after a slide the loop stores its note as what tells of the
	// slide (Source "room").
	srcPlan = "mem:plan"
	// markLevel begins the told-once mark of a row that gave a frame's
	// level, which goes on with the frame's push entry, or with "goal:" and
	// the name of the session's /goal.
	markLevel = "level:"
	// levelWait is how long the plan is waited for: past it nothing is
	// given, and the next cut owes it again.
	levelWait = 5 * time.Second
)

// planState is the plan a note is about to give: its text, and the marks
// of the frames it gives. givePlan sets it, and the note that carries the
// text takes it (marks).
type planState struct {
	text string
	keys []string
}

// planFrame is a frame of the active tree as the rule reads it.
type planFrame struct {
	id   string
	key  string // what the mark of its level names
	call string // the tool call that entered it; "" for the /goal
}

// planAfterSlide is what a slide gives back once the loop has let go of
// its log: the plan the model lacks, read then, as a note of its own after
// the slide's line. What is owed is worked out now, from the view alone,
// which does not wait; nil when nothing is, so that the slide's line goes
// on pointing at mem.Show.
func (j *join) planAfterSlide(ctx context.Context) func(context.Context) []agent.Part {
	stack := j.ts.Stack()
	from, to, keys, ok := j.owed(ctx, stack, nil)
	if !ok {
		return nil
	}
	return func(ctx context.Context) []agent.Part {
		return j.givePlan(j.readPlan(ctx, stack, from, to), keys)
	}
}

// givePlan gives plan back as a note of its own, after a slide's line or
// a summary's digest, and keeps it for marks to mark the note that
// carries it.
func (j *join) givePlan(plan string, keys []string) []agent.Part {
	text := ""
	if plan != "" {
		text = prompt.Wrap(j.texts.PlanSoFar(plan))
	}
	j.mu.Lock()
	j.plan = planState{text: text, keys: keys}
	j.mu.Unlock()
	if text == "" {
		return nil
	}
	return []agent.Part{{Source: srcPlan, Text: text}}
}

// planMarks are the marks of the note that carries the plan givePlan made,
// and only of that one, known by its text: after a slide the loop stores
// it as what tells the model of the slide (Source "room"), after a summary
// under srcPlan.
func (j *join) planMarks(e agent.Entry) []transcript.Entry {
	if e.Kind != agent.EntryNote || len(e.Blocks) == 0 {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if p := j.plan; p.text != "" && e.Blocks[0].Text == p.text {
		j.plan = planState{}
		return levelMarks(p.keys)
	}
	return nil
}

// levelMarks are the told-once marks of the levels keys name.
func levelMarks(keys []string) []transcript.Entry {
	out := make([]transcript.Entry, 0, len(keys))
	for _, k := range keys {
		out = append(out, transcript.MetaEntry(metaSaid, markLevel+k))
	}
	return out
}

// owedPlan is the plan the model lacks, as mem gives it (mem.PlanSoFar),
// and the keys of the frames it gives; "" when nothing is owed, or when
// mem did not answer in time. stack is the session's stack as it will
// stand, and removed the rows that a call about to be stored takes out of
// the view.
func (j *join) owedPlan(ctx context.Context, stack []transcript.Frame, removed map[string]bool) (string, []string) {
	from, to, keys, ok := j.owed(ctx, stack, removed)
	if !ok {
		return "", nil
	}
	if plan := j.readPlan(ctx, stack, from, to); plan != "" {
		return plan, keys
	}
	return "", nil
}

// owed is what of the plan the model lacks, from the view alone: the run
// of levels to give, from and to, and the keys of the frames in it; ok is
// false when nothing is owed.
func (j *join) owed(ctx context.Context, stack []transcript.Frame, removed map[string]bool) (from, to string, keys []string, ok bool) {
	active := activeTree(stack, j.boundGoal(ctx, ""))
	if len(active) == 0 {
		return "", "", nil, false
	}
	entries := j.ts.Entries()
	at := make(map[string]int, len(entries))
	for i, e := range entries {
		at[e.UUID] = i
	}
	_, info := j.ts.View(transcript.ViewOptions{Trace: true})
	seen := map[string]bool{}
	for _, msg := range info.Sources {
		for _, u := range msg {
			if !removed[u] {
				seen[u] = true
			}
		}
	}
	summary := -1
	if i, ok := at[info.Summary]; ok && info.Summary != "" {
		summary = i
		// A summary of part of the conversation stands for what it
		// covers alone: the rows after that stay in the view.
		if c, ok := at[entries[i].Covers]; ok && entries[i].Covers != "" {
			summary = c
		}
	}
	// newest is where a cut ends: the newest row it took.
	newest := func(rows []string) int {
		n := -1
		for _, u := range rows {
			if i, ok := at[u]; ok && i > n {
				n = i
			}
		}
		return n
	}
	lo, hi, rootGone := -1, -1, false
	for k, f := range active {
		cut, gone := -1, false
		for _, c := range info.Cuts {
			if c.Kind == transcript.OpSlide && (f.call != "" && c.Frame == f.id && c.Live || f.call == "" && c.Frame == "") {
				cut = max(cut, newest(c.Removed))
			}
		}
		if f.call == "" {
			cut, gone = max(cut, summary), true
		} else if r := resultRow(entries, f.call); r >= 0 && !seen[entries[r].UUID] {
			// Its push round is out of the view: behind the summary, or
			// taken by a last resort.
			gone = true
			if r < summary {
				cut = max(cut, summary)
			}
			for _, c := range info.Cuts {
				if slices.Contains(c.Removed, entries[r].UUID) {
					cut = max(cut, newest(c.Removed))
				}
			}
		}
		if cut < 0 {
			continue
		}
		if g := givenAt(entries, f.key); g > cut && seen[entries[g].UUID] {
			continue
		}
		if lo < 0 {
			lo, rootGone = k, gone
		}
		hi = k
	}
	if lo < 0 {
		return "", "", nil, false
	}
	// One run, from the lowest frame owed to the highest; from the top of
	// its tree when the lowest is the bottom one and its push round went,
	// which alone gave the todos above it that are on no stack.
	from, to = active[lo].id, active[hi].id
	if lo == 0 && rootGone {
		from, _, _ = strings.Cut(from, "/")
	}
	for _, f := range active[lo : hi+1] {
		keys = append(keys, f.key)
	}
	return from, to, keys, true
}

// readPlan reads the levels from from down to to as mem gives them back
// (mem.PlanSoFar), as the session with stack as its stack, and leaving its
// peers record alone; "" when mem did not answer in time, or gave nothing.
func (j *join) readPlan(ctx context.Context, stack []transcript.Frame, from, to string) string {
	c, err := j.client()()
	if err != nil {
		return ""
	}
	ids := make([]string, len(stack))
	for i, f := range stack {
		ids[i] = f.ID
	}
	rctx, cancel := context.WithTimeout(ctx, levelWait)
	defer cancel()
	res, err := c.Run(rctx, gnovm.RunRequest{Project: j.project, Session: j.id, Name: gnovm.MemVM,
		Code: "print(mem.PlanSoFar(" + strconv.Quote(from) + ", " + strconv.Quote(to) + "))", Frames: ids, Goal: j.boundGoal(ctx, ""), SubAgent: !j.main, Read: true})
	if err != nil || res == nil || res.Err != nil {
		return ""
	}
	plan := strings.TrimRight(res.Output, "\n")
	if strings.TrimSpace(plan) == "" {
		return ""
	}
	return plan
}

// activeTree is the frames the rule reads, the bottom first: those from the
// way back (prompt.WayBack), or from the bottom, to the top, with the
// session's /goal under them while that tree is the goal's own.
func activeTree(stack []transcript.Frame, goal string) []planFrame {
	from := 0
	if i := prompt.WayBack(promptFrames(stack)); i > 0 {
		from = i
	}
	var out []planFrame
	if goal != "" && (from == len(stack) || strings.HasPrefix(stack[from].ID, goal+"/")) {
		out = append(out, planFrame{id: goal, key: "goal:" + goal})
	}
	for _, f := range stack[from:] {
		out = append(out, planFrame{id: f.ID, key: f.UUID, call: f.ToolUseID})
	}
	return out
}

// resultRow is the index of the entry that holds what tool call call
// returned, or -1.
func resultRow(entries []transcript.Entry, call string) int {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Type != transcript.TypeUser {
			continue
		}
		for _, b := range entries[i].Message.Blocks {
			if b.Type == core.BlockToolResult && b.ToolUseID == call {
				return i
			}
		}
	}
	return -1
}

// givenAt is the index of the row that last gave the level the key names:
// the nearest entry before its mark that is neither a mark nor a frame's,
// which is the note or the call's result it was written with; -1 for none.
func givenAt(entries []transcript.Entry, key string) int {
	for i := len(entries) - 1; i >= 0; i-- {
		if e := &entries[i]; e.Type != transcript.TypeMeta || e.Key != metaSaid || e.Value != markLevel+key {
			continue
		}
		for k := i - 1; k >= 0; k-- {
			if t := entries[k].Type; t != transcript.TypeMeta && t != transcript.TypeFrame {
				return k
			}
		}
		return -1
	}
	return -1
}
