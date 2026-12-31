package memjoin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file is the checks gnosh runs on the world (spec/DECISIONS.md item
// 437). Jae, 12 December 2026, of his chat on ai2, which he had asked again
// and again to fix a page of his: "how can we improve something about gnosh
// so this kind of stuff doesn't happen again?", and to the fix: "are you
// going to fix it". The chat closed its todos on its own word: one on
// "the files are gone from the source", which was wrong, and one whose
// work a later turn took out of the live site three hours after it was
// put there; and the service that fed the page had stopped two days
// before, which nothing looked at.
//
// Now a todo may carry a check (mem.Check): one shell command that only
// looks, and exits 0 once what the todo promised holds. gnosh runs it
// itself, through the session's own permissions (Session.RunProbe): once
// as it is kept, which says whether it passes already; as the todo closes,
// when a failing check opens the todo again and the call's result says why;
// as the check of the person's messages finds one done, which a failing
// check makes not done; and after, while it guards the done todo: as each
// turn ends, when the session opens, and every guardEvery while the session
// is open. A guard that fails twice in a row opens its todo again and
// tells the person, and a message of theirs it belonged to is theirs again
// to press (asks.go).

const (
	// metaProbes holds the session's checks as JSON (probeBook). The newest
	// one stands.
	metaProbes = "mem.probes"
	// maxProbes is how many checks the session keeps: the oldest go first.
	maxProbes = 50
	// guardEvery is how often a check that guards a done todo runs while
	// the session is open, and guardAfterTurn how long ago it last ran for
	// a turn's end to run it again.
	guardEvery     = 30 * time.Minute
	guardAfterTurn = 2 * time.Minute
	// guardAgain is the pause before a guard that failed runs once more:
	// one failure of a network is not a todo undone.
	guardAgain = 5 * time.Second
	// maxProbeOut is how much of what a check printed is kept: its end.
	maxProbeOut = 600
)

// probeRecord is one check as the session keeps it, with its last run.
type probeRecord struct {
	// Todo is the todo, Name the thought that keeps it, Command what runs.
	Todo    string `json:"todo"`
	Name    string `json:"name"`
	Command string `json:"command"`
	// Passed, At and Out are its last run: whether it exited 0, when,
	// and the end of what it printed.
	Passed bool      `json:"passed,omitempty"`
	At     time.Time `json:"at"`
	Out    string    `json:"out,omitempty"`
	// Before says it passed when it was kept, before any work: it shows no
	// work done.
	Before bool `json:"before,omitempty"`
	// Guards says its todo was seen done with it passing: from then on it
	// guards the todo.
	Guards bool `json:"guards,omitempty"`
	// Refused says why gnosh may not run it; it is never run then.
	Refused string `json:"refused,omitempty"`
}

// probeBook is what the session's file keeps of its checks.
type probeBook struct {
	Probes []probeRecord `json:"probes"`
}

// probeState is the session's checks as the join holds them. It is guarded
// by the join's lock.
type probeState struct {
	list []probeRecord
	kept string
	// guarding says a round of guards runs: one at a time.
	guarding bool
	// stop ends the session's timer of guards.
	stop chan struct{}
}

// load reads the session's checks from its log: the newest book.
func (c *probeState) load(entries []transcript.Entry) {
	for i := len(entries) - 1; i >= 0; i-- {
		if e := &entries[i]; e.Type == transcript.TypeMeta && e.Key == metaProbes {
			var b probeBook
			if json.Unmarshal([]byte(e.Value), &b) == nil {
				c.list, c.kept = b.Probes, e.Value
			}
			return
		}
	}
}

// keepProbes writes the session's checks to its log when they changed.
func (j *join) keepProbes() {
	j.mu.Lock()
	raw, err := json.Marshal(probeBook{Probes: j.probes.list})
	if err != nil || string(raw) == j.probes.kept {
		j.mu.Unlock()
		return
	}
	j.probes.kept = string(raw)
	j.mu.Unlock()
	_, _ = j.ts.Append(transcript.MetaEntry(metaProbes, string(raw)))
}

// runOne runs a check once and returns it with the run.
func (j *join) runOne(ctx context.Context, r probeRecord) probeRecord {
	r.At = j.now()
	if j.s.RunProbe == nil {
		r.Passed, r.Refused = false, "this session cannot run commands"
		return r
	}
	out, code, refused, err := j.s.RunProbe(ctx, r.Command)
	switch {
	case refused != "":
		r.Passed, r.Refused, r.Out = false, refused, ""
	case err != nil:
		r.Passed, r.Out = false, "it could not run: "+err.Error()
	default:
		r.Passed, r.Out = code == 0, tailOf(out, maxProbeOut)
		if code != 0 {
			r.Out = strings.TrimSuffix(fmt.Sprintf("exit %d: %s", code, r.Out), ": ")
		}
	}
	return r
}

// tailOf is the end of s, at most n bytes of it, on whole lines where it
// can be.
func tailOf(s string, n int) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, "?"))
	if len(s) <= n {
		return s
	}
	cut := s[len(s)-n:]
	if i := strings.IndexByte(cut, '\n'); i >= 0 && i < len(cut)-1 {
		cut = cut[i+1:]
	}
	return "…" + strings.ToValidUTF8(cut, "")
}

// onMemProbes is the tools' OnMemProbes slot: the checks a kept call of the
// session's kept. Each is run once, now, and what it found is told.
func (j *join) onMemProbes(ctx context.Context, _ string, checks []gnovm.MemProbe) string {
	if !j.main {
		return ""
	}
	var lines []string
	for _, c := range checks {
		r := j.runOne(ctx, probeRecord{Todo: c.Todo, Name: c.Name, Command: c.Command})
		r.Before = r.Passed
		j.mu.Lock()
		j.probes.list = append(j.probes.list, r)
		if n := len(j.probes.list) - maxProbes; n > 0 {
			j.probes.list = j.probes.list[n:]
		}
		j.mu.Unlock()
		lines = append(lines, probeKeptLine(r))
	}
	j.keepProbes()
	return strings.Join(lines, "\n")
}

// probeKeptLine is what a check's first run tells the model.
func probeKeptLine(r probeRecord) string {
	switch {
	case r.Refused != "":
		return fmt.Sprintf("gnosh will not run probe `%s`: %s. A probe is one command that only looks, which the user's permissions let run without asking.", r.Name, r.Refused)
	case r.Passed:
		return fmt.Sprintf("probe `%s` passes already, before any work: it cannot show the work done (one that fails now and passes once it is done shows it). gnosh keeps it, and runs it again once `%s` is done.", r.Name, r.Todo)
	}
	return fmt.Sprintf("probe `%s` fails now (%s): `%s` stays open in mem while it fails; gnosh runs it again as the todo closes.", r.Name, firstOf(r.Out, "no output"), r.Todo)
}

// verifyCloses runs, after a kept call of the agent's, each check whose todo
// is done now and that does not guard it yet. Passing, it guards the todo
// from then on. Failing, the todo is opened again; the returned lines, for
// the call's result, say why. A check whose todo was dropped, forgotten or
// is gone is let go.
func (j *join) verifyCloses(ctx context.Context) string {
	j.mu.Lock()
	var todos []string
	for _, r := range j.probes.list {
		if !r.Guards && r.Refused == "" && !slices.Contains(todos, r.Todo) {
			todos = append(todos, r.Todo)
		}
	}
	j.mu.Unlock()
	if len(todos) == 0 {
		return ""
	}
	client, err := j.vms.Get()
	if err != nil {
		return ""
	}
	states, err := client.AskStates(ctx, j.project, j.id, todos, false)
	if err != nil {
		return ""
	}
	var lines []string
	for i, todo := range todos {
		switch states[i].Status {
		case "":
		case "done":
			if failed := j.runProbesOf(ctx, todo); failed != nil {
				why := fmt.Sprintf("its probe `%s` (`%s`) fails: %s", failed.Name, failed.Command, firstOf(failed.Out, "no output"))
				if err := client.GoalReopen(ctx, j.project, gnovm.GoalBinding{Name: todo, Title: states[i].Title}, why); err != nil {
					lines = append(lines, fmt.Sprintf("`%s` is closed, but %s, and it could not be opened again (%v). It is not done: tell the user.", todo, why, err))
					continue
				}
				lines = append(lines, fmt.Sprintf("`%s` is open again: %s. It is not done: do what is missing, or tell the user what stands in the way.", todo, why))
			}
		default:
			j.dropProbesOf(todo)
		}
	}
	j.keepProbes()
	return strings.Join(lines, "\n")
}

// runProbesOf runs the checks of todo that gnosh may run, notes each run,
// and marks them as guarding when all pass. It returns the first that
// failed, or nil.
func (j *join) runProbesOf(ctx context.Context, todo string) *probeRecord {
	j.mu.Lock()
	var mine []probeRecord
	for _, r := range j.probes.list {
		if r.Todo == todo && r.Refused == "" {
			mine = append(mine, r)
		}
	}
	j.mu.Unlock()
	var failed *probeRecord
	for i := range mine {
		mine[i] = j.runOne(ctx, mine[i])
		if !mine[i].Passed && failed == nil {
			failed = &mine[i]
		}
	}
	j.mu.Lock()
	for i := range j.probes.list {
		r := &j.probes.list[i]
		for _, m := range mine {
			if r.Todo == m.Todo && r.Name == m.Name {
				guards := failed == nil
				*r = m
				r.Guards = guards
			}
		}
	}
	j.mu.Unlock()
	return failed
}

// dropProbesOf lets the checks of todo go.
func (j *join) dropProbesOf(todo string) {
	j.mu.Lock()
	j.probes.list = slices.DeleteFunc(j.probes.list, func(r probeRecord) bool { return r.Todo == todo })
	j.mu.Unlock()
}

// probesOfAsk runs the checks of an ask the check of the person's messages
// found done, and returns why it is not done when one fails ("" when none
// fails, or it has none).
func (j *join) probesOfAsk(ctx context.Context, name string) string {
	j.mu.Lock()
	has := slices.ContainsFunc(j.probes.list, func(r probeRecord) bool { return r.Todo == name && r.Refused == "" })
	j.mu.Unlock()
	if !has {
		return ""
	}
	if failed := j.runProbesOf(ctx, name); failed != nil {
		j.keepProbes()
		return fmt.Sprintf("its probe `%s` (`%s`) fails: %s", failed.Name, failed.Command, firstOf(failed.Out, "no output"))
	}
	j.keepProbes()
	return ""
}

// guardProbes runs again each check that guards a done todo and has not
// run for at least age. One that fails, and fails again after guardAgain,
// opens its todo again, and the person is told; a message of theirs it
// belonged to is open again in the session's asks. Rounds do not overlap.
func (j *join) guardProbes(ctx context.Context, age time.Duration) {
	j.mu.Lock()
	if j.probes.guarding {
		j.mu.Unlock()
		return
	}
	j.probes.guarding = true
	now := j.now()
	var todos []string
	for _, r := range j.probes.list {
		if r.Guards && now.Sub(r.At) >= age && !slices.Contains(todos, r.Todo) {
			todos = append(todos, r.Todo)
		}
	}
	j.mu.Unlock()
	defer func() {
		j.mu.Lock()
		j.probes.guarding = false
		j.mu.Unlock()
	}()
	if len(todos) == 0 {
		return
	}
	client, err := j.vms.Get()
	if err != nil {
		return
	}
	states, err := client.AskStates(ctx, j.project, j.id, todos, false)
	if err != nil {
		return
	}
	for i, todo := range todos {
		switch states[i].Status {
		case "done":
		case "":
			// Opened again by someone: the close will run it again.
			j.unguard(todo)
			continue
		default:
			j.dropProbesOf(todo)
			continue
		}
		failed := j.runProbesOf(ctx, todo)
		if failed != nil && guardAgain > 0 && j.probePause(ctx) {
			failed = j.runProbesOf(ctx, todo)
		}
		if failed == nil {
			continue
		}
		why := fmt.Sprintf("its probe `%s` (`%s`) fails now: %s", failed.Name, failed.Command, firstOf(failed.Out, "no output"))
		if err := client.GoalReopen(ctx, j.project, gnovm.GoalBinding{Name: todo, Title: states[i].Title}, why); err != nil {
			continue
		}
		j.askAgain(todo, states[i].Title)
		j.tell(agent.LevelWarning, "mem", fmt.Sprintf("Broke after it was done: `%s` %q: %s. It is open again.", todo, states[i].Title, why))
	}
	j.keepProbes()
	j.keepAsks()
	j.show()
}

// probePause waits guardAgain, or less when ctx ends; it reports whether
// the wait was whole.
func (j *join) probePause(ctx context.Context) bool {
	pause := guardAgain
	if p := j.p.opts.guardPause; p > 0 {
		pause = p
	}
	t := time.NewTimer(pause)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// unguard makes the checks of todo gate its next close again.
func (j *join) unguard(todo string) {
	j.mu.Lock()
	for i := range j.probes.list {
		if j.probes.list[i].Todo == todo {
			j.probes.list[i].Guards = false
		}
	}
	j.mu.Unlock()
}

// askAgain makes a message of the person's that a guard opened again one of
// the session's open asks, pressed, so that the session's own work while
// they are away takes it up (asks.go). A todo that is no message of theirs
// is left as it is.
func (j *join) askAgain(todo, title string) {
	words, ok := strings.CutPrefix(title, askedTitle)
	if !ok {
		return
	}
	j.unguard(todo)
	// The message as the session last had it open: its todo's title may be
	// its label, which is not what the person typed.
	was := lastAsk(j.ts.Entries(), todo)
	j.mu.Lock()
	defer j.mu.Unlock()
	if slices.ContainsFunc(j.asks.open, func(r askRecord) bool { return r.Name == todo }) {
		return
	}
	if was.Name == "" {
		was = askRecord{Words: words, At: j.now()}
	}
	j.asks.open = append(j.asks.open, askRecord{
		Name: todo, Words: was.Words, Label: was.Label, At: was.At, Prompt: was.Prompt,
		Found: "not done: its probe fails again",
	})
}

// lastAsk is the message whose todo is name as the session's newest book
// that has it open keeps it; one with no name for none.
func lastAsk(entries []transcript.Entry, name string) askRecord {
	for i := len(entries) - 1; i >= 0; i-- {
		var b askBook
		if e := &entries[i]; e.Type != transcript.TypeMeta || e.Key != metaAsks || json.Unmarshal([]byte(e.Value), &b) != nil {
			continue
		}
		if k := slices.IndexFunc(b.Open, func(r askRecord) bool { return r.Name == name }); k >= 0 {
			return b.Open[k]
		}
	}
	return askRecord{}
}

// guardAfterTurnEnd runs a round of guards as a turn ends, off the loop.
func (j *join) guardAfterTurnEnd() {
	if !j.main || j.s.RunProbe == nil {
		return
	}
	j.mu.Lock()
	guarded := slices.ContainsFunc(j.probes.list, func(r probeRecord) bool { return r.Guards })
	j.mu.Unlock()
	if !guarded {
		return
	}
	round := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		j.guardProbes(ctx, guardAfterTurn)
	}
	if j.p.opts.guard != nil {
		j.p.opts.guard(round)
		return
	}
	go round()
}

// startGuards starts the session's timer of guards: a round every
// guardEvery, until the session closes.
func (j *join) startGuards() {
	if !j.main || j.s.RunProbe == nil || j.p.opts.InProcess {
		return
	}
	stop := make(chan struct{})
	j.mu.Lock()
	j.probes.stop = stop
	j.mu.Unlock()
	go func() {
		t := time.NewTicker(guardEvery)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				j.guardProbes(ctx, guardEvery-time.Minute)
				cancel()
			}
		}
	}()
}

// stopGuards ends the session's timer of guards.
func (j *join) stopGuards() {
	j.mu.Lock()
	stop := j.probes.stop
	j.probes.stop = nil
	j.mu.Unlock()
	if stop != nil {
		close(stop)
	}
}
