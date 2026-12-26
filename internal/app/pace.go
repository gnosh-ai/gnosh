package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/tools/shelltool"
)

// This file is the pace check (the paceCheck option; Jae, 26 November
// 2026: "when a task/prompt/todo takes too long, every minute there should
// be a little frame that pops up, 'is this time efficient?' ... some
// things will require every 10 seconds... can it handle even every
// second? ... the idea is, should look briefly to see if it's the time
// efficient way to do something. of course you can't dwell on that either
// so i guess it should be its own lane? and when running bash scripts or
// whatever i guess, if it doesn't complete in 3 seconds is it worth
// thinking 'is this working?'").
//
// While a turn runs, a look is taken beside it: a short side request,
// shown the task, the time so far, the steps with how long each took and
// what the agent does now, asks whether this is the time-efficient way,
// and guesses how long the work has left. The work never waits for a
// look: the look goes to the side requests' own place on the model server
// (sideExtraBody, a small model on another server, a server that is not
// local), and where there is none it is not taken at all, since it would
// push the conversation out of the server's cache. "ok" is shown to the
// person for a moment. A faster way, or work found stuck, is shown and
// told to the model with its next request, to weigh for a moment and no
// more; the silent command such a look was taken for goes to the
// background, so that the model has the turn back at once.
//
// The looks come on a clock (spec/DECISIONS.md item 438; Jae, 13 December
// 2026, told that his chat at home was looked at every 30 to 60 seconds,
// 12 to 25 seconds a look, on the model server's one card: "that's
// ridiculous, there should be exponential backoff ... the expoonential
// (maybe should be sub-exponential though!) backoff watcher thing is the
// clock that optimizes the clock. make it elegant."). Until then each
// look said when the next should come, and the small model said a minute,
// every time. Now one rule times them all: after n looks that found the
// work on pace, the next comes 2n+1 of the option's time after the last,
// so the k-th comes about k² into the turn (1, 4, 9, 16, 25 minutes at a
// minute: fifteen looks in four hours, half an hour apart by then), and a
// Bash command is looked at once its silence reaches as many steps of
// paceQuiet (3, 9, 15 seconds). A look that finds something wrong holds
// the clock where it is, so trouble is looked at as often as before it.
//
// And work that runs long is planned for time (item 439; the same
// message: "if it's going to take a long time like over 7 minutes, then
// there should first be a planning stage to optimize time given resources
// available ... everything in general should be optimized for time, and
// money secondarily (e.g. if it costs too much to paralellize then at
// some point it isn't worth it, so consider that)"). The first look whose
// time so far and guess of the time left come to planAfter or more sends
// the model to plan the work: the user's time first and their money
// second, by the hourValue option. A look that finds it will now take
// half again the time it was planned in sends it to plan again. The
// command the work waits on goes to the background then, so that the
// plan comes first and not after it.

// How the pace check looks.
const (
	paceQuiet   = 3 * time.Second  // the clock's step for a Bash command's silence
	paceSteps   = 30               // the newest steps a look is shown
	paceTokens  = 400              // room for the answer, thinking included
	paceWait    = 2 * time.Minute  // how long a look may take
	paceBefore  = 5                // the earlier looks a look is shown
	paceRecheck = 10 * time.Minute // where looks have no place, how often that is seen to again
	// planAfter is how long work may look to take in all before it is
	// planned for time (Jae: "like over 7 minutes").
	planAfter = 7 * time.Minute
)

// paceGap is the clock: the time from one look to the next after n looks
// that found the work on pace, in steps of unit: 1, 3, 5, 7, … of them,
// so that the k-th look comes k² steps in. It grows as the square root of
// the time so far, slower than any doubling.
func paceGap(n int, unit time.Duration) time.Duration {
	return time.Duration(2*max(n, 0)+1) * unit
}

// planDue says whether work that looks to take total in all is to be
// planned for time now, when it was planned in planned before (zero for
// never): first once it reaches planAfter, then again once it reaches
// half again the time it was planned in.
func planDue(total, planned time.Duration) bool {
	if planned <= 0 {
		return total >= planAfter
	}
	return 2*total >= 3*planned
}

// PaceEvent is what a pace check found, for the interface. Pace is "ok",
// "faster" or "stuck", or empty when the look's answer could not be read,
// Why what it saw, Elapsed how long the turn had run then, Next when it
// looks again, and Moved the command it moved to the background, if it
// did. Plan says the model was sent to plan the work for time: it looked
// to take Total in all, and Planned, when not zero, is the time it was
// planned in before.
type PaceEvent struct {
	Elapsed time.Duration
	Pace    string
	Why     string
	Next    time.Duration
	Moved   string
	Plan    bool
	Total   time.Duration
	Planned time.Duration
}

// paceState is what the pace check knows of the turn it watches. It is
// guarded by its lock.
type paceState struct {
	mu sync.Mutex
	// turn is the turn watched, "" when none runs; began is when it
	// began, and ask the prompt it works on.
	turn  string
	began time.Time
	ask   string
	// steps are its finished calls, the newest paceSteps of them, and
	// left how many earlier ones were let go.
	steps []prompt.PaceStep
	left  int
	// calls are the calls in flight, by id.
	calls map[string]*paceCall
	// next is when the next look is due, looking says one is under way,
	// and before is what the turn's earlier looks said.
	next    time.Time
	looking bool
	before  []string
	// n is the clock: how many of the turn's looks found the work on pace
	// (paceGap). planned is how long in all the work looked to take when
	// the model was last sent to plan it, zero until it was.
	n       int
	planned time.Duration
	// placeless says a look was due where side requests have no place of
	// their own, and the person was told the check is off for that.
	placeless bool
}

// paceCall is a call in flight: its tool, what it was given, when it
// began and when it last printed, and whether a look was taken at its
// present silence.
type paceCall struct {
	name, what   string
	since, heard time.Time
	looked       bool
}

// paceEvery is the paceCheck option, in a session a person attends; zero
// for never.
func (l *live) paceEvery() time.Duration {
	if !l.interactive || l.cfg == nil {
		return 0
	}
	return time.Duration(max(l.cfg.Options.PaceCheck.V, 0)) * time.Second
}

// hourValue is the hourValue option: what an hour of the person's waiting
// is worth to them, in dollars.
func (l *live) hourValue() int {
	if l.cfg == nil {
		return 50
	}
	return max(l.cfg.Options.HourValue.V, 1)
}

// paceObserve takes in what the session reports, for the look's account of
// the turn. Sub-agents' events are their own.
func (l *live) paceObserve(ev any) {
	if l.paceEvery() <= 0 {
		return
	}
	p := &l.pace
	switch ev := ev.(type) {
	case *agent.TurnStartEvent:
		if ev.Agent != "" {
			return
		}
		p.mu.Lock()
		p.turn, p.began, p.ask = ev.Turn, ev.Time, ""
		p.steps, p.left, p.before = nil, 0, nil
		p.calls = map[string]*paceCall{}
		p.n, p.planned = 0, 0
		p.next = ev.Time.Add(paceGap(0, l.paceEvery()))
		p.mu.Unlock()
	case *agent.PromptEvent:
		if ev.Agent != "" {
			return
		}
		p.mu.Lock()
		if p.turn != "" && p.ask == "" {
			p.ask = ev.Prompt.Text
		}
		p.mu.Unlock()
	case *agent.ToolStartEvent:
		if ev.Agent != "" {
			return
		}
		p.mu.Lock()
		if p.turn != "" {
			p.calls[ev.CallID] = &paceCall{name: ev.Name, what: paceWhat(ev.Name, ev.Input), since: ev.Time, heard: ev.Time}
		}
		p.mu.Unlock()
	case *agent.ToolProgressEvent:
		if ev.Agent != "" {
			return
		}
		p.mu.Lock()
		if c := p.calls[ev.CallID]; c != nil && ev.Text != "" {
			c.heard, c.looked = ev.Time, false
		}
		p.mu.Unlock()
	case *agent.ToolEndEvent:
		if ev.Agent != "" {
			return
		}
		p.mu.Lock()
		if c := p.calls[ev.CallID]; c != nil {
			delete(p.calls, ev.CallID)
			p.steps = append(p.steps, prompt.PaceStep{At: c.since.Sub(p.began), Took: ev.Duration, What: c.what, Outcome: paceOutcome(ev)})
			if over := len(p.steps) - paceSteps; over > 0 {
				p.steps = append(p.steps[:0], p.steps[over:]...)
				p.left += over
			}
		}
		p.mu.Unlock()
	case *agent.TurnEndEvent:
		if ev.Agent != "" {
			return
		}
		p.mu.Lock()
		p.turn, p.calls = "", nil
		p.mu.Unlock()
	}
}

// paceLoop looks at the clock every second while the session lives, and
// takes a look when one is due.
func (l *live) paceLoop(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.paceTick()
		}
	}
}

// paceTick takes a look when one is due: the clock says the next look's
// time has come, or a Bash command has printed nothing for as many steps
// of paceQuiet. It does not wait for the look.
func (l *live) paceTick() {
	if l.paceEvery() <= 0 {
		return
	}
	a := l.agentReady.Load()
	if a == nil {
		return
	}
	now := l.p.now()
	p := &l.pace
	p.mu.Lock()
	if p.turn == "" || p.looking {
		p.mu.Unlock()
		return
	}
	quiet := ""
	for id, c := range p.calls {
		if c.name == shelltool.BashName && !c.looked && now.Sub(c.heard) >= paceGap(p.n, paceQuiet) {
			quiet = id
			break
		}
	}
	if quiet == "" && now.Before(p.next) {
		p.mu.Unlock()
		return
	}
	if !a.SidePlace() {
		// No place of its own: a look would take the conversation's place
		// in the model server's cache. Said once a session.
		p.next = now.Add(paceRecheck)
		told := p.placeless
		p.placeless = true
		p.mu.Unlock()
		if !told && l.cfg.Options.PaceCheck.Set {
			l.notice(agent.LevelInfo, "pace", "The pace check is off here: side requests have no place of their own on the model server, and a look would push the conversation out of its cache. A provider's sideExtraBody gives them one, such as {\"id_slot\": 1} for llama.cpp.")
		}
		return
	}
	if quiet != "" {
		p.calls[quiet].looked = true
	}
	// The command the work waits on, should a plan be due: the Bash call
	// that has run longest.
	held := quiet
	if held == "" {
		var since time.Time
		for id, c := range p.calls {
			if c.name == shelltool.BashName && (held == "" || c.since.Before(since)) {
				held, since = id, c.since
			}
		}
	}
	look := paceLookOf{turn: p.turn, elapsed: now.Sub(p.began), in: l.paceInput(now, a), quiet: quiet, held: held}
	if held != "" {
		look.heldWhat = p.calls[held].what
	}
	p.looking = true
	p.mu.Unlock()
	l.background(func(ctx context.Context) { l.paceLook(ctx, a, look) })
}

// paceLookOf is one look as it is taken: the turn, how long it had run,
// what the look is shown, the Bash call it was taken for (quiet, when its
// silence called it), and the Bash call the work waits on (held), with
// what that call runs.
type paceLookOf struct {
	turn        string
	elapsed     time.Duration
	in          prompt.PaceInput
	quiet, held string
	heldWhat    string
}

// paceInput is the look's account of the turn as it stands at now. The
// lock is held.
func (l *live) paceInput(now time.Time, a *agent.Agent) prompt.PaceInput {
	p := &l.pace
	in := prompt.PaceInput{
		Ask:     p.ask,
		Elapsed: now.Sub(p.began),
		Steps:   append([]prompt.PaceStep(nil), p.steps...),
		LeftOut: p.left,
		Before:  append([]string(nil), p.before...),
	}
	in.Todo = l.statusFacts()["frame"]
	var longest *paceCall
	for _, c := range p.calls {
		if longest == nil || c.since.Before(longest.since) {
			longest = c
		}
	}
	switch st := a.State(); {
	case longest != nil:
		in.Now = fmt.Sprintf("running %s for %s", longest.what, prompt.PaceClock(now.Sub(longest.since)))
		if silent := now.Sub(longest.heard); silent >= paceQuiet {
			in.Now += fmt.Sprintf(", which has printed nothing for %s", prompt.PaceClock(silent))
		}
	case st.Phase == agent.PhaseReply || st.Phase == agent.PhaseRequest:
		in.Now = fmt.Sprintf("the model has been writing its reply for %s", prompt.PaceClock(now.Sub(st.Since)))
	case st.Phase == agent.PhaseQuestion:
		in.Now = fmt.Sprintf("waiting for the user to answer a question, for %s", prompt.PaceClock(now.Sub(st.Since)))
	case st.Waiting != "":
		in.Now = st.Waiting
	}
	return in
}

// paceLook takes one look, moves the clock, and acts on what it found.
func (l *live) paceLook(ctx context.Context, a *agent.Agent, look paceLookOf) {
	req := l.texts.PaceCheck(look.in)
	zero := 0.0
	res, err := a.Side(ctx, agent.SideRequest{
		Purpose:     "pace",
		System:      req.System,
		Prompt:      req.Prompt,
		MaxTokens:   paceTokens,
		Temperature: &zero,
		Timeout:     paceWait,
		Beside:      true,
	})
	pace, why, left := "", "", time.Duration(-1)
	if err == nil {
		pace, why, left = parsePace(res.Text)
	}
	p := &l.pace
	p.mu.Lock()
	p.looking = false
	if p.turn != look.turn {
		// The turn ended meanwhile: what the look found is of no use.
		p.mu.Unlock()
		return
	}
	// A look that finds the work on pace moves the clock on, and so does
	// one whose answer cannot be read, which found nothing; one that finds
	// something wrong holds it.
	if pace == "" || pace == "ok" {
		p.n++
	}
	// Counted from the look's end, so that a look a busy model server
	// slowed never brings the next one at once.
	next := paceGap(p.n, l.paceEvery())
	p.next = l.p.now().Add(next)
	total := look.elapsed + max(left, 0)
	planned := p.planned
	plan := planDue(total, planned)
	if plan {
		p.planned = total
	}
	if pace != "" {
		p.before = append(p.before, prompt.PaceClock(look.elapsed)+" "+pace+": "+why)
		if over := len(p.before) - paceBefore; over > 0 {
			p.before = append(p.before[:0], p.before[over:]...)
		}
	}
	_, running := p.calls[look.held]
	p.mu.Unlock()

	if pace == "" && !plan {
		return
	}
	ev := &PaceEvent{Elapsed: look.elapsed, Pace: pace, Why: why, Next: next, Plan: plan, Total: total, Planned: planned}
	moved := ""
	move := plan || look.quiet != "" && (pace == "faster" || pace == "stuck")
	if move && look.held != "" && running && l.shell != nil && l.shell.BackgroundSoon(look.held) {
		// The command goes to the background, as Ctrl+B sends it, so that
		// the model has the turn back now: one a look found stuck or saw
		// a faster way past, when its silence called the look, and the
		// one the work waits on when a plan is due, which comes first.
		// Told only when the command has ended, a faster way came too
		// late to take, and a session that only waited went on waiting.
		moved = look.heldWhat
		ev.Moved = moved
	}
	l.deliver(ev)
	if pace == "faster" || pace == "stuck" {
		note := prompt.PaceNoteInput{Elapsed: look.elapsed, Stuck: pace == "stuck", Why: why}
		if !plan {
			note.Command = moved
		}
		_ = a.Tell(agent.Note{Text: l.texts.PaceNote(note), Source: "pace"})
	}
	if plan {
		_ = a.Tell(agent.Note{Text: l.texts.PlanNote(prompt.PlanNoteInput{Elapsed: look.elapsed, Total: total, Planned: planned, Hour: l.hourValue(), Command: moved}), Source: "pace"})
	}
}

// parsePace reads a look's answer: {"pace": …, "why": …, "left": minutes}.
// What cannot be read is no finding; left is -1 when the look made no
// guess of the time left.
func parsePace(text string) (pace, why string, left time.Duration) {
	left = -1
	text = strings.TrimSpace(text)
	if i := strings.Index(text, "{"); i >= 0 {
		text = text[i:]
	}
	if j := strings.LastIndex(text, "}"); j >= 0 {
		text = text[:j+1]
	}
	var ans struct {
		Pace string   `json:"pace"`
		Why  string   `json:"why"`
		Left *float64 `json:"left"`
	}
	if json.Unmarshal([]byte(text), &ans) != nil {
		return "", "", -1
	}
	switch pace = strings.ToLower(strings.TrimSpace(ans.Pace)); pace {
	case "ok", "faster", "stuck":
	default:
		return "", "", -1
	}
	why = oneLineText(ans.Why)
	if ans.Left != nil && *ans.Left >= 0 {
		// (A guess of more than a week is no guess.)
		left = time.Duration(min(*ans.Left, 7*24*60) * float64(time.Minute)).Round(time.Second)
	}
	return pace, why, left
}

// paceWhat is a call in a few words, for a look: the tool, and what it was
// given.
func paceWhat(name string, input json.RawMessage) string {
	var args map[string]any
	_ = json.Unmarshal(input, &args)
	pick := func(keys ...string) string {
		for _, k := range keys {
			if s, ok := args[k].(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
		return ""
	}
	what := pick("command", "code", "file_path", "notebook_path", "path", "pattern", "url", "query", "description", "prompt")
	if what == "" && len(input) > 0 {
		what = string(input)
	}
	what = oneLineText(what)
	if r := []rune(what); len(r) > 200 {
		what = string(r[:200]) + "…"
	}
	if what == "" {
		return name
	}
	return name + ": " + what
}

// paceOutcome says in a few words how a call ended.
func paceOutcome(ev *agent.ToolEndEvent) string {
	switch {
	case ev.Denied:
		return "refused"
	case ev.Interrupted:
		return "stopped"
	}
	if id, _ := ev.Result.Meta["backgroundTaskId"].(string); id != "" {
		return "moved to the background as " + id
	}
	text := core.TextOf(ev.Result.Content)
	if ev.Name == shelltool.BashName {
		_, text = shelltool.SplitStamp(text)
	}
	if ev.Result.Meta[core.MetaPrivate] == true || ev.Result.Meta[core.MetaDriven] == true {
		text = "" // (the model a look asks may be hosted by then)
	}
	first := oneLineText(firstLineOf(text))
	if r := []rune(first); len(r) > 120 {
		first = string(r[:120]) + "…"
	}
	head := "ok"
	if ev.Result.IsError {
		head = "failed"
	}
	if code, ok := metaNumber(ev.Result.Meta, "exitCode"); ok && ev.Name == shelltool.BashName {
		head = fmt.Sprintf("exit %d", code)
	}
	if first == "" {
		return head
	}
	return head + ": " + first
}

// firstLineOf is the first line of s that is not blank.
func firstLineOf(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		if strings.TrimSpace(line) != "" {
			return line
		}
	}
	return ""
}

// oneLineText is s on one line, with its runs of spaces as one.
func oneLineText(s string) string { return strings.Join(strings.Fields(s), " ") }

// metaNumber reads a whole number out of a result's facts, as a tool put
// it there or as JSON gave it back.
func metaNumber(meta map[string]any, key string) (int, bool) {
	switch v := meta[key].(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case json.Number:
		n, err := v.Int64()
		return int(n), err == nil
	}
	return 0, false
}

// paceLine is what a pace check found, in a line for the person: "pace
// 3:05 · faster: run the one failing test", with the command it moved to
// the background, and the plan it sent the model to make.
func paceLine(ev *PaceEvent) string {
	line := "pace " + prompt.PaceClock(ev.Elapsed)
	switch ev.Pace {
	case "ok":
		line += " · on pace"
	case "faster":
		line += " · faster"
	case "stuck":
		line += " · stuck"
	}
	if ev.Why != "" {
		line += ": " + ev.Why
	}
	if ev.Moved != "" {
		line += " (moved to the background: " + ev.Moved + ")"
	}
	switch {
	case ev.Plan && ev.Planned > 0:
		line += " · planning again: " + prompt.PaceClock(ev.Total) + " in all, planned in " + prompt.PaceClock(ev.Planned)
	case ev.Plan:
		line += " · planning for time: " + prompt.PaceClock(ev.Total) + " in all"
	}
	return line
}

// Line is the event as the interface shows it (paceLine).
func (ev *PaceEvent) Line() string { return paceLine(ev) }
