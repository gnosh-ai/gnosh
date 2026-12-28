package memjoin

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
	"github.com/gnosh-ai/gnosh/internal/tools/shelltool"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file is the work a turn the person did not start is kept to
// (spec/DECISIONS.md item 436). Jae, 12 December 2026, of his chat on ai2:
// "i've asked ssh ai2 multiple times to fix https://4skin.lol/gif/catalog
// but it's still not fixed", and then "how can we improve something about
// gnosh so this kind of stuff doesn't happen again?". A Monitor that
// watched an inbox woke a turn at 05:42; the model closed the inbox work,
// closed the todo above it, which was other work, and went on by the hint
// after the pop to a plan two days old, which it did from an old copy of
// the code and deployed, taking out what one of his orders had put live
// three hours before. Nobody had asked for any of it.
//
// Now each thing the session starts that may wake it later (a command in
// the background, a Monitor, a sub-agent in the background, a scheduled
// task the model makes) is kept, by its id, with the work of the turn that
// started it: the todo the session stood in, and the person's messages the
// turn served (asks.go), with the plans a turn began for them. When it wakes
// the session, its prompt names it (agent.Prompt.Trigger), and the turn is
// fenced to that work: mem refuses a call that enters, closes or changes a
// todo outside it, and the turn ends there (gnovm.Fence); a call that closes
// the last of it ends the turn too, and the hint after a pop never sends it
// on to other work. A trigger set in a fenced turn carries the same fence,
// so a chain of them stays on the first one's work. A trigger gnosh kept no
// work for (one set before this, or lost with the session's file) leaves
// its turn no todo to change. The person's word lifts the fence: a prompt
// they type that joins the turn makes it theirs. What a scheduled task /loop
// made, and the session's own work while the person is away, are not
// fenced: the first is the person's own order, and the second takes their
// open asks first already (item 435).

const (
	// metaWakes holds the work each trigger of the session's was set in,
	// and the plans begun for the person's messages, as JSON (wakeBook).
	// The newest one stands.
	metaWakes = "mem.wakes"
	// maxWakes is how many triggers the session keeps the work of: the
	// oldest go first.
	maxWakes = 200
	// maxPlans is how many plans are kept for one message, and how many
	// messages have plans kept.
	maxPlans = 20
)

// wakeRecord is the work of the turn that set a trigger.
type wakeRecord struct {
	// Kind says what the trigger is, as a line names it: "Monitor",
	// "background command", "scheduled task", "sub-agent".
	Kind string `json:"kind"`
	// Roots are the todos its turns may change, each with what is under
	// it: the todo the session stood in, and the person's messages the
	// turn served; or a fenced turn's own roots.
	Roots []string `json:"roots,omitempty"`
	// Asks are the person's messages among them, whose plans count too.
	Asks []string `json:"asks,omitempty"`
	// At is when it was set.
	At time.Time `json:"at"`
}

// wakeBook is what the session's file keeps of its triggers.
type wakeBook struct {
	Triggers map[string]wakeRecord `json:"triggers,omitempty"`
	// Plans are the top-level todos a turn began while it served the
	// person's messages, by message: the plan the agent makes for an ask is
	// a todo of its own, not one under the ask.
	Plans map[string][]string `json:"plans,omitempty"`
}

// wakeState is the session's triggers as the join holds them, and the
// fence of the turn in hand. It is guarded by the join's lock.
type wakeState struct {
	book wakeBook
	kept string
	// turn is the turn the fence belongs to; fence is nil for a turn the
	// person, or gnosh's own work, started, and asks are the person's
	// messages among its roots.
	turn  string
	fence *gnovm.Fence
	asks  []string
	// served are the person's messages the turn in hand serves: filed in
	// it, or worked on through mem in it (not those only due to be checked
	// as it ends, as one that waits is whenever the person types).
	served []string
}

// load reads the session's triggers from its log: the newest book.
func (w *wakeState) load(entries []transcript.Entry) {
	for i := len(entries) - 1; i >= 0; i-- {
		if e := &entries[i]; e.Type == transcript.TypeMeta && e.Key == metaWakes {
			var b wakeBook
			if json.Unmarshal([]byte(e.Value), &b) == nil {
				w.book, w.kept = b, e.Value
			}
			return
		}
	}
}

// keepWakes writes the session's triggers to its log when they changed, so
// that a session opened again, or started again by /restart with its
// Monitors running on, knows them.
func (j *join) keepWakes() {
	j.mu.Lock()
	raw, err := json.Marshal(j.wakes.book)
	if err != nil || string(raw) == j.wakes.kept {
		j.mu.Unlock()
		return
	}
	j.wakes.kept = string(raw)
	j.mu.Unlock()
	_, _ = j.ts.Append(transcript.MetaEntry(metaWakes, string(raw)))
}

// triggerOf is the trigger a stored result of a call started, and what kind
// it is; "" when it started none.
func triggerOf(e agent.Entry) (id, kind string) {
	if e.Kind != agent.EntryResult || e.Result.IsError {
		return "", ""
	}
	m := e.Result.Meta
	if s, _ := m["backgroundTaskId"].(string); s != "" {
		return s, "background command"
	}
	if s, _ := m["taskId"].(string); s != "" && e.ToolName == shelltool.MonitorName {
		return s, "Monitor"
	}
	if s, _ := m[app.MetaCronTask].(string); s != "" {
		return app.CronTrigger(s), "scheduled task"
	}
	if s, _ := m["agentId"].(string); s != "" && m["status"] == "async_launched" {
		return "agent " + s, "sub-agent"
	}
	return "", ""
}

// noteTrigger keeps, for a trigger a stored result of the session's
// started, the work of the turn in hand.
func (j *join) noteTrigger(e agent.Entry) {
	if !j.main || !j.run {
		return
	}
	id, kind := triggerOf(e)
	if id == "" {
		return
	}
	roots, asks := j.workInHand()
	j.mu.Lock()
	b := &j.wakes.book
	if b.Triggers == nil {
		b.Triggers = map[string]wakeRecord{}
	}
	b.Triggers[id] = wakeRecord{Kind: kind, Roots: roots, Asks: asks, At: j.now()}
	for len(b.Triggers) > maxWakes {
		oldest := ""
		for k, r := range b.Triggers {
			if oldest == "" || r.At.Before(b.Triggers[oldest].At) {
				oldest = k
			}
		}
		delete(b.Triggers, oldest)
	}
	j.mu.Unlock()
	j.keepWakes()
}

// workInHand is the work of the turn in hand: a woken turn's fence; or else
// the todo the session stands in and the person's messages the turn serves
// (wakeState.served).
func (j *join) workInHand() (roots, asks []string) {
	var top string
	if j.ts != nil {
		if stack := j.ts.Stack(); len(stack) > 0 {
			top = stack[len(stack)-1].ID
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if f := j.wakes.fence; f != nil {
		return slices.Clone(f.Roots), slices.Clone(j.wakes.asks)
	}
	asks = slices.Clone(j.wakes.served)
	if top != "" {
		roots = append(roots, top)
	}
	for _, a := range asks {
		if !slices.Contains(roots, a) {
			roots = append(roots, a)
		}
	}
	return roots, asks
}

// notePlans keeps the plans a kept call of the session's began, top-level
// todos it added, as the plans of the person's messages the turn serves.
func (j *join) notePlans(goals []gnovm.MemGoal) {
	var added []string
	for _, g := range goals {
		if g.Added && !strings.HasPrefix(g.Title, askedTitle) {
			added = append(added, g.Name)
		}
	}
	if len(added) == 0 {
		return
	}
	_, asks := j.workInHand()
	if len(asks) == 0 {
		return
	}
	j.mu.Lock()
	b := &j.wakes.book
	if b.Plans == nil {
		b.Plans = map[string][]string{}
	}
	for _, a := range asks {
		plans := b.Plans[a]
		for _, p := range added {
			if !slices.Contains(plans, p) {
				plans = append(plans, p)
			}
		}
		if len(plans) > maxPlans {
			plans = plans[len(plans)-maxPlans:]
		}
		b.Plans[a] = plans
	}
	if len(b.Plans) > maxPlans*10 {
		// The messages of the plans kept longest go first; they are
		// closed long since.
		for a := range b.Plans {
			if !j.isAskLocked(a) {
				delete(b.Plans, a)
			}
		}
	}
	j.mu.Unlock()
	j.keepWakes()
}

// isAskLocked is isAsk under the join's lock.
func (j *join) isAskLocked(name string) bool {
	return slices.ContainsFunc(j.asks.open, func(r askRecord) bool { return r.Name == name })
}

// wakeFence is the fence of a turn that trigger starts, from what the
// session kept of it: its roots, with the plans begun for the person's
// messages among them; and those messages.
func (j *join) wakeFence(trigger string) (*gnovm.Fence, []string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	rec, ok := j.wakes.book.Triggers[trigger]
	if !ok {
		return &gnovm.Fence{Why: triggerWhy("", trigger)}, nil
	}
	roots := slices.Clone(rec.Roots)
	for _, a := range rec.Asks {
		for _, p := range j.wakes.book.Plans[a] {
			if !slices.Contains(roots, p) {
				roots = append(roots, p)
			}
		}
	}
	return &gnovm.Fence{Roots: roots, Why: triggerWhy(rec.Kind, trigger)}, slices.Clone(rec.Asks)
}

// triggerWhy names a trigger as a line says it: "Monitor bg37", "scheduled
// task 02808fb4", "sub-agent a1b2c3".
func triggerWhy(kind, trigger string) string {
	id := trigger
	if k, rest, ok := strings.Cut(trigger, " "); ok {
		id = rest
		if kind == "" {
			switch k {
			case "cron":
				kind = "scheduled task"
			case "agent":
				kind = "sub-agent"
			}
		}
	}
	if kind == "" {
		kind = "background command or Monitor"
	}
	return kind + " " + id
}

// wakeTurn is told each prompt as it goes out (promptLines), and sets the
// fence of the turn the prompt starts or joins. The first prompt of a turn
// decides: one something the session started sent fences the turn to that
// trigger's work; any other leaves it unfenced. Within the turn, a prompt
// the person typed lifts the fence, and another trigger's widens it by its
// own work. It returns the line that goes with a woken turn's prompt, or
// "".
func (j *join) wakeTurn(info agent.LineInfo) string {
	if !j.main || !j.run {
		return ""
	}
	p := info.Prompt
	j.mu.Lock()
	same := info.Turn != "" && info.Turn == j.wakes.turn
	if !same {
		j.wakes.turn, j.wakes.fence, j.wakes.asks, j.wakes.served = info.Turn, nil, nil, nil
	}
	cur := j.wakes.fence
	j.mu.Unlock()
	switch {
	case p.Typed():
		j.setFence(nil, nil)
		return ""
	case p.Trigger == "", same && cur == nil:
		return ""
	}
	f, asks := j.wakeFence(p.Trigger)
	if same {
		f = &gnovm.Fence{Roots: union(cur.Roots, f.Roots), Why: cur.Why + " and " + f.Why}
		j.mu.Lock()
		asks = union(j.wakes.asks, asks)
		j.mu.Unlock()
	}
	j.setFence(f, asks)
	if j.heldAll(asks) {
		// All the work it was set for waits on the person: the news is taken
		// in, and the work is not gone on with (asks.go, held).
		return j.texts.WakeLineHeld(f.Why, f.Roots)
	}
	return j.texts.WakeLine(f.Why, f.Roots)
}

// setFence sets the fence of the turn in hand.
func (j *join) setFence(f *gnovm.Fence, asks []string) {
	j.mu.Lock()
	j.wakes.fence, j.wakes.asks = f, asks
	j.mu.Unlock()
}

// union is a with what of b it lacks, in order.
func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, s := range b {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// memFence is the tools' MemFence slot: the fence of the turn in hand, or
// nil.
func (j *join) memFence(context.Context, string) *gnovm.Fence {
	j.mu.Lock()
	defer j.mu.Unlock()
	if f := j.wakes.fence; f != nil {
		return &gnovm.Fence{Roots: slices.Clone(f.Roots), Why: f.Why}
	}
	return nil
}

// wakeTurnEnded lets the fence of the turn that ended go.
func (j *join) wakeTurnEnded() {
	j.mu.Lock()
	j.wakes.turn, j.wakes.fence, j.wakes.asks, j.wakes.served = "", nil, nil, nil
	j.mu.Unlock()
}

// haltFenced ends the turn after a call of gnovm_run that mem refused for
// reaching outside the work the turn was woken for, or that closed the last
// of that work: what it said is in the result's Meta (gnovmtools.MetaFenced,
// MetaFenceDone), and the loop ends the turn by agent.MetaHalt.
func (j *join) haltFenced(res core.ToolResult) core.ToolResult {
	if res.Meta == nil {
		return res
	}
	why := ""
	j.mu.Lock()
	if f := j.wakes.fence; f != nil {
		why = f.Why
	}
	j.mu.Unlock()
	why = firstOf(why, "something the session ran beside its work")
	if _, ok := res.Meta[gnovmtools.MetaFenced].(string); ok {
		res.Meta[agent.MetaHalt] = "this turn, woken by " + why + ", reached for other work in mem; that work waits for a turn of its own"
		res.Meta[agent.MetaLater] = true
		return res
	}
	if _, ok := res.Meta[gnovmtools.MetaFenceDone].(string); ok {
		res.Meta[agent.MetaHalt] = "the work this turn was woken for (" + why + ") is closed"
		res.Meta[agent.MetaPlanned] = true
	}
	return res
}
