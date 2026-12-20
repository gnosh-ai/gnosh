package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/permission"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file is the rest of the hold on a session's changes
// (Contribution.Holds: the inbox hold, spec/DECISIONS.md item 465), past
// the gate's step 2b, which puts every call that does not only look to the
// person while something holds the session:
//
//   - Work begun under a hold carries it (the inbox-live audits of
//     2026-12-19: a prompt scheduled while the session was held ran its
//     command once the person had typed, with nobody asked). A call that
//     ran under a hold is marked by its id; what it starts is marked with
//     the hold: a scheduled prompt (CronCreate, ScheduleWakeup, a /loop's
//     next run made while a held turn ended) keeps it for each of its runs,
//     CronCreate's in the session's file too, so that -c brings it back
//     held; a sub-agent keeps it for its whole life, and a background
//     command or Monitor until its news comes. The turn such work starts,
//     when it fires or ends, is held from its first request to its end,
//     whatever the person typed in between: every change it makes asks the
//     person, and where nobody can answer it is refused.
//   - What ran under a hold, what asked and what was refused, is kept, and
//     the person is shown it when the hold ends (HoldAccount): the files
//     read, those among them where a credential is kept, and the calls
//     that asked or were refused.

// holdState is the session's record of the holds past the features' own.
type holdState struct {
	mu sync.Mutex
	// turn is the hold the turn under way carries, as the news of work
	// begun under one; "" when it carries none.
	turn string
	// calls are the holds the calls that ran under one were made under, by
	// call id, until their results are in; agents the holds the sub-agents
	// begun under one carry, by their ids; work those of the background
	// commands and Monitors begun under one, by their task ids.
	calls, agents, work map[string]string
	// log is what happened under a hold since the person was last told.
	log []heldCall
}

// heldCall is one call made while the session was held, as the person is
// told of it.
type heldCall struct {
	// what is the call in a few words: its tool and what it was about.
	what string
	// reads are the files a call that only looked read, and secret the
	// first of them where a credential is kept.
	reads  []string
	secret string
	// ran says it ran, asked that the person was asked (and answered yes
	// when it ran), and why why it did not run.
	ran, asked bool
	why        string
}

// holdFor says why the calls of the agent who ("" for the session's own)
// are held to the person's yes now, or "": a feature holds the session, or
// the call is part of work begun under a hold.
func (l *live) holdFor(who string) string {
	if why := l.holds(); why != "" {
		return why
	}
	l.hold.mu.Lock()
	defer l.hold.mu.Unlock()
	if who == "" {
		return l.hold.turn
	}
	return l.hold.agents[who]
}

// heldCallWhy returns the hold the call with this id ran under, or "".
func (l *live) heldCallWhy(id string) string {
	if id == "" {
		return ""
	}
	l.hold.mu.Lock()
	defer l.hold.mu.Unlock()
	return l.hold.calls[id]
}

// keepHeld records under m the hold why for key, when there is one. The
// marks of background work and of sub-agents are kept in the session's
// file too (keepHoldsLocked): a restart that carries a command over brings
// its mark with it.
func (l *live) keepHeld(m *map[string]string, key, why string) {
	if why == "" || key == "" {
		return
	}
	l.hold.mu.Lock()
	defer l.hold.mu.Unlock()
	if *m == nil {
		*m = map[string]string{}
	}
	(*m)[key] = why
	if m == &l.hold.work || m == &l.hold.agents {
		l.keepHoldsLocked()
	}
}

// metaHolds is the key of the meta entries that hold the marks of the
// background work and the sub-agents begun under a hold, as JSON
// (savedHolds); the last one is in force.
const metaHolds = "holds"

// savedHolds is what the session's file keeps of the holds.
type savedHolds struct {
	Work   map[string]string `json:"work,omitempty"`
	Agents map[string]string `json:"agents,omitempty"`
}

// keepHoldsLocked writes the marks of the background work and the
// sub-agents to the session's file. It is called with l.hold.mu held.
func (l *live) keepHoldsLocked() {
	if l.ts == nil {
		return
	}
	data, _ := json.Marshal(savedHolds{Work: l.hold.work, Agents: l.hold.agents})
	if _, err := l.ts.Append(transcript.MetaEntry(metaHolds, string(data))); err != nil {
		l.flog.logf("hold", "the marks of the work begun under a hold could not be kept in the session's file: %v", err)
	}
}

// restoreHolds takes up the marks the session's file keeps, as the session
// starts: a command a restart carried over (it runs here, by its id) keeps
// its hold, and so does a sub-agent taken up again (SendMessage). A mark of
// a command that runs no more is dropped: a new one may come to have its
// id.
func (l *live) restoreHolds() {
	if l.ts == nil {
		return
	}
	entries := l.ts.Entries()
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Type != transcript.TypeMeta || e.Key != metaHolds {
			continue
		}
		var s savedHolds
		if json.Unmarshal([]byte(e.Value), &s) != nil {
			return
		}
		running := map[string]bool{}
		if l.shell != nil {
			for _, t := range l.shell.Tasks() {
				running[t.ID] = t.Running
			}
		}
		for id := range s.Work {
			if !running[id] {
				delete(s.Work, id)
			}
		}
		l.hold.mu.Lock()
		l.hold.work, l.hold.agents = s.Work, s.Agents
		l.hold.mu.Unlock()
		return
	}
}

// heldDecision records a call the gate decided while the session was held
// (why), with what the engine found it reads (look), whether the person
// was asked, and the decision. A call that runs is marked, for what it
// starts (markHeldWork).
func (l *live) heldDecision(why string, call core.ToolCall, action core.Action, look permission.Look, asked bool, dec agent.Decision) {
	c := heldCall{what: heldWhat(call, action), ran: dec.Allow, asked: asked}
	if dec.Allow {
		l.keepHeld(&l.hold.calls, call.ID, why)
		c.reads, c.secret = look.Reads, look.Secret
	} else {
		c.why = oneLine(strings.TrimPrefix(dec.Reason, "This call did not run: "), 120)
	}
	l.hold.mu.Lock()
	defer l.hold.mu.Unlock()
	if len(l.hold.log) < maxHeldCalls {
		l.hold.log = append(l.hold.log, c)
	}
}

// maxHeldCalls is the most calls one account keeps.
const maxHeldCalls = 500

// heldWhat is a call in a few words, for the account.
func heldWhat(call core.ToolCall, action core.Action) string {
	switch {
	case action.Command != "":
		return call.Name + " `" + oneLine(action.Command, 80) + "`"
	case len(action.Paths) > 0:
		return call.Name + " " + action.Paths[0]
	case action.URL != "":
		return call.Name + " " + action.URL
	}
	return call.Name
}

// markHeldWork marks what a call that ran under a hold started with that hold:
// a background command or a Monitor, by the task id its result names. It
// is called as every call's result is in, the sub-agents' included.
func (l *live) markHeldWork(done agent.ToolDone) {
	l.hold.mu.Lock()
	why := l.hold.calls[done.Call.ID]
	delete(l.hold.calls, done.Call.ID)
	l.hold.mu.Unlock()
	if why == "" {
		return
	}
	for _, key := range []string{"backgroundTaskId", "taskId"} {
		if id, ok := done.Result.Meta[key].(string); ok && id != "" {
			l.keepHeld(&l.hold.work, id, why)
		}
	}
}

// metaHeld is the key under which a scheduled prompt made under a hold
// carries it, in its Meta.
const metaHeld = "heldBy"

// heldPrompt says what hold the prompt going out carries, or "": a
// scheduled prompt made under one (metaHeld), or the news of a background
// command, Monitor or sub-agent begun under one (its Trigger).
func (l *live) heldPrompt(p agent.Prompt) string {
	if why, ok := p.Meta[metaHeld].(string); ok && why != "" {
		return why
	}
	if p.Trigger == "" {
		return ""
	}
	l.hold.mu.Lock()
	defer l.hold.mu.Unlock()
	if id, ok := strings.CutPrefix(p.Trigger, "agent "); ok {
		return l.hold.agents[id]
	}
	return l.hold.work[p.Trigger]
}

// holdTurnLines is a PromptLines provider: a prompt that is the news of work
// begun under a hold holds the turn it starts or joins, to its end
// (holdTurnEnded). It tells the model nothing.
func (l *live) holdTurnLines(_ context.Context, info agent.LineInfo) ([]agent.Part, error) {
	why := l.heldPrompt(info.Prompt)
	if why == "" {
		return nil, nil
	}
	l.hold.mu.Lock()
	was := l.hold.turn
	l.hold.turn = why
	l.hold.mu.Unlock()
	if was == "" {
		l.notice(agent.LevelWarning, "hold", "This turn is the news of work begun while the session was held (the inbox hold): until it ends, every change it makes asks you first, whatever the permission mode; where nobody can answer, it is refused.")
	}
	return nil, nil
}

// holdTurnEnded ends the hold the turn that ended carried, and shows the
// person what happened under it.
func (l *live) holdTurnEnded() {
	l.hold.mu.Lock()
	was := l.hold.turn
	l.hold.turn = ""
	l.hold.mu.Unlock()
	if was == "" {
		return
	}
	l.notice(agent.LevelInfo, "hold", "The turn begun by work made while the session was held is over. "+l.holdAccount())
}

// holdAccount says what happened while the session was held, since the
// person was last told, and starts the next account afresh (Session's
// HoldAccount).
func (l *live) holdAccount() string {
	l.hold.mu.Lock()
	log := l.hold.log
	l.hold.log = nil
	l.hold.mu.Unlock()
	return heldAccount(log)
}

// heldAccount is the account of calls made while the session was held, in
// a few sentences: what was read (and what of it is where a credential is
// kept), what asked the person and how they answered, and what was
// refused.
func heldAccount(log []heldCall) string {
	var reads, secrets, asked, refused []string
	for _, c := range log {
		if c.ran {
			for _, p := range c.reads {
				if !slices.Contains(reads, p) {
					reads = append(reads, p)
				}
			}
			if len(c.reads) == 0 && !c.asked {
				reads = append(reads, c.what)
			}
			if c.secret != "" && !slices.Contains(secrets, c.secret) {
				secrets = append(secrets, c.secret)
			}
		}
		switch {
		case c.ran && !c.asked:
		case c.asked && c.ran:
			asked = append(asked, c.what+": yes")
		case c.asked:
			asked = append(asked, c.what+": no")
		default:
			refused = append(refused, c.what+" ("+c.why+")")
		}
	}
	if len(reads)+len(asked)+len(refused) == 0 {
		return "While it held, nothing was read, asked or refused."
	}
	var parts []string
	if len(reads) > 0 {
		s := "looked at " + listOf(reads, 6)
		if len(secrets) > 0 {
			s += " (where a credential is kept: " + listOf(secrets, 6) + ")"
		}
		parts = append(parts, s)
	}
	if len(asked) > 0 {
		parts = append(parts, countWords(len(asked), "call asked you", "calls asked you")+" ("+listOf(asked, 6)+")")
	}
	if len(refused) > 0 {
		parts = append(parts, countWords(len(refused), "call was refused", "calls were refused")+" ("+listOf(refused, 6)+")")
	}
	return "While it held: " + strings.Join(parts, "; ") + "."
}

// listOf is the first most items joined, and how many more there are.
func listOf(items []string, most int) string {
	if len(items) <= most {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:most], ", ") + fmt.Sprintf(" and %d more", len(items)-most)
}
