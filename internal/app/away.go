package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/permission"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// This file is the session's work while the person is away (the awayAfter
// option; Jae, 26 November 2026: "i want ssh studio to always be doing
// something in the background after an idle like a minute... such that it
// doesn't affect my UX in terms of responsiveness... i don't want the
// studio to be idle for long"). When the interface has seen the session
// idle, with no key pressed, for that long, it calls Away, and the session
// sends itself a hidden prompt: take the next step of the recent work, or
// the most pressing open todo in mem. The turn runs in the conversation
// itself, so the model has all of it, and a model server of one's own
// keeps the conversation where it was: work in a conversation beside it
// would take that place among the server's slots, and the person's next
// prompt would wait while the server read the whole conversation again.
// The person's next prompt stops such a turn at once and goes out on what
// the server kept. A reply that says nothing is worth doing, a turn that
// failed, and Esc rest the work for a while, longer each time in a row that
// nothing was worth doing; and the person's own prompt rests it after its
// turn, since whoever has just spoken is at the keyboard and reads the
// answer (Jae, 8 December 2026: "i asked it a question or something and
// instead of waiting for me to prompt again it started doing work. it
// shouldn't do that as much"). The interface tells the session that the
// person is away once no rest holds the work back (AwayRest), and again and
// again while it sits idle; and above the prompt box it says when that will
// be (Jae, 15 December 2026, of a session that rested so after a question
// of his: "i saw nothing in the UX"). A reply that told him that the work
// went on is another matter: its turn goes on (internal/memjoin/goeson.go).
// And what the person put on hold is not the session's to go on with: the
// prompt names the messages of theirs that wait on them as what to leave
// alone (awayHeld; Jae, 19 December 2026, of work he had paused: "it's
// still spamming the prompt"; spec/DECISIONS.md item 467).

// How the session's own work rests.
const (
	// awayRest is how many of the option's waits the session lets pass
	// before it works on its own again after a turn that rested it: five
	// minutes, at a minute (Jae, 3 December 2026: "there should be a
	// timeout (it should be like 5 minutes btw not 1)"). Each further turn
	// in a row that found nothing worth doing lengthens the rest by two
	// of them, on the pace check's clock (spec/DECISIONS.md item 438):
	// 5, 15, 25, 35 … of the waits, so that the n-th turn after the row
	// began comes n² first rests in, and never more than awayRestMost of
	// the waits (close to three hours) apart. Until 13 December 2026 the
	// rest doubled, and
	// a chat at home that waited on a long job slept two hours, then four
	// (Jae: "exponential (maybe should be sub-exponential though!)"). A
	// session with nothing to do still asks itself a few times a day, and
	// one that waits for a long command is asked again while it waits.
	awayRest     = 5
	awayRestMost = 160
	// awayHere is the least time that passes after a turn the person's own
	// prompt started before the session works on its own, whatever the
	// option's time: the person is there, and the next word is theirs (Jae,
	// 6 December 2026: "you responded and within a minute i think,
	// mem.Show()... should wait at least 3 minutes ... before doing
	// anything").
	awayHere = 5 * time.Minute
)

// awayNotice is the line the person sees as such a turn starts.
const awayNotice = "Working on its own while you are away: your next prompt stops it, and what it did is kept."

// SourceAway is the source of the hidden prompt that starts such a turn
// (agent.Prompt.Source), by which a feature tells it from the others.
const SourceAway = "away"

// awayState is the work done while the person is away. It is guarded by
// its lock.
type awayState struct {
	mu sync.Mutex
	// id is the hidden prompt sent last, until its turn has ended, and
	// yielded says the person's prompt stopped that turn.
	id      string
	yielded bool
	// until is when the session may work on its own again after a turn
	// that rested it, and idle how many turns of its own in a row found
	// nothing worth doing.
	until time.Time
	idle  int
	// spoke says the person sent a prompt whose turn has not ended, and
	// here is until when the session leaves the next word to them after
	// such a turn.
	spoke bool
	here  time.Time
}

// awayAfter is how long the session sits idle with no key pressed before
// it works on its own (the awayAfter option, as /config or /away set it in
// this session, else as it started), in a session a person attends; zero
// for never.
func (l *live) awayAfter() time.Duration {
	if !l.interactive || l.cfg == nil {
		return 0
	}
	n, _ := l.awaySetting()
	return time.Duration(max(n, 0)) * time.Second
}

// awaySetting is the awayAfter option in force, in seconds, and whether
// anything chose it: a file, a flag, or /config in this session.
func (l *live) awaySetting() (seconds int, chosen bool) {
	l.configMu.Lock()
	raw, ok := l.configNow["awayAfter"]
	l.configMu.Unlock()
	if ok && json.Unmarshal(raw, &seconds) == nil {
		return seconds, true
	}
	if l.cfg == nil {
		return 0, false
	}
	return l.cfg.Options.AwayAfter.V, l.cfg.Options.AwayAfter.Set
}

// ownServer reports whether a model's address is on this machine or the
// person's own network, where work while they are away costs no more.
func ownServer(address string) bool {
	host := strings.TrimSpace(address)
	if u, err := url.Parse(host); err == nil && u.Host != "" {
		host = u.Hostname()
	} else if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return config.IsLocal(host)
}

// awayOnAfter is what /away on sets awayAfter to, in seconds, unless the
// person's own files gave another (Jae, 26 November 2026: "after an idle
// like a minute").
const awayOnAfter = 60

// slashAway is /away [on|off|<seconds>]: the session works on its own while
// the person is away, or waits for them (Jae, 21 December 2026: "that
// should be an option you can toggle"; spec/DECISIONS.md item 479). A bare
// /away turns it over. It is the awayAfter option, set as /config sets it:
// at once, and for later sessions.
func (l *live) slashAway(ctx context.Context, c *SlashContext) error {
	now, _ := l.awaySetting()
	on := awayOnAfter
	if l.cfg != nil && l.cfg.Options.AwayAfter.V > 0 {
		on = l.cfg.Options.AwayAfter.V
	}
	var n int
	switch arg := strings.ToLower(strings.TrimSpace(c.Args)); arg {
	case "on":
		n = on
	case "off":
		n = 0
	case "":
		if now <= 0 {
			n = on
		}
	default:
		v, err := strconv.Atoi(strings.TrimSuffix(arg, "s"))
		if err != nil || v < 0 || v > 86400 {
			return fmt.Errorf("/away takes on, off, or seconds idle before gnosh works on its own (up to 86400); %q is none of them", c.Args)
		}
		n = v
	}
	var said []string
	sub := *c
	sub.Args = "awayAfter=" + strconv.Itoa(n)
	sub.Say = func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) }
	if err := l.slashConfig(ctx, &sub); err != nil {
		return err
	}
	if got, _ := l.awaySetting(); got != n {
		// (Not in force: what /config said tells why.)
		for _, s := range said {
			c.Say("%s", s)
		}
		return nil
	}
	if n == 0 {
		c.Say("Away work is off: gnosh waits for you. /away turns it on.")
		return nil
	}
	c.Say("Away work is on: after %d s idle, gnosh goes on with your work by itself. Each turn is requests to your model. /away turns it off.", n)
	return nil
}

// Away is the interface's word that the person seems to be away (see
// awayStart).
func (c *controls) Away() { c.cur().awayStart() }

// AwayRest says until when the session's own work rests, a time gone by
// when nothing holds it back, and with ok false that there is none to come.
// The interface tells the person by it when an idle session goes on by
// itself, and calls Away as the rest is over (spec/DECISIONS.md item 447).
// Until 15 December 2026 it knew nothing of the rest and called again each
// time the option's time had gone by, so that the work began up to that much
// later than the rest was over, and no line said that it would begin at all.
func (c *controls) AwayRest() (until time.Time, ok bool) {
	l := c.cur()
	if !l.awayOn() {
		return time.Time{}, false
	}
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	until = l.away.until
	if l.away.here.After(until) {
		until = l.away.here
	}
	return until, true
}

// awayOn reports whether the session works on its own at all while the
// person is away: the option is on, plan mode is not (the model may look and
// not change), and no /loop keeps the session working already.
func (l *live) awayOn() bool {
	a := l.agentReady.Load()
	return a != nil && l.awayAfter() > 0 && l.engine.Mode() != permission.ModePlan && l.currentLoop() == nil && !a.Loop()
}

// awayStart sends the session its next piece of work while the person is
// away, unless it does none (awayOn), the work rests, the person has only
// just spoken, or anything else is in hand or waiting.
func (l *live) awayStart() {
	if !l.awayOn() {
		return
	}
	a := l.agentReady.Load()
	if st := a.State(); st.Busy || st.Queued > 0 {
		return
	}
	l.away.mu.Lock()
	now := l.p.now()
	rest := now.Before(l.away.until) || now.Before(l.away.here)
	l.away.mu.Unlock()
	if rest {
		return
	}
	id, err := a.Submit(agent.Prompt{Text: l.texts.AwayWith(l.awayAsks(), l.awayHeld()), Hidden: true, Own: true, Source: SourceAway, Notice: awayNotice})
	if err != nil {
		return
	}
	l.away.mu.Lock()
	l.away.id, l.away.yielded = id, false
	l.away.mu.Unlock()
}

// awayYield is told, before a prompt the person sent goes in, that they
// are back: the work rests no more, and it reports whether a turn the
// session started on its own is under way, which is to stop so that the
// prompt goes out at once. (With the session idle, a prompt recorded as
// sent is one whose end was never told, as one withdrawn before it ran;
// it is forgotten, so that the person's own turn is never the one
// stopped.)
func (l *live) awayYield(a *agent.Agent) bool {
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	l.away.until, l.away.idle = time.Time{}, 0
	l.away.spoke = true
	if l.away.id == "" {
		return false
	}
	if a == nil || !a.State().Busy {
		l.away.id = ""
		return false
	}
	l.away.yielded = true
	return true
}

// awayStopped is told that the person stopped a turn (Esc): one the
// session started on its own rests the work, since they want it quiet
// for now.
func (l *live) awayStopped() {
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	if l.away.id != "" && !l.away.yielded {
		l.away.until = l.p.now().Add(awayRest * l.awayAfter())
	}
}

// awayTurnEnded follows every turn as it ends. One the session started on
// its own that found nothing worth doing, called no tool, or failed, rests
// the work, for longer each time in a row; one that did something ends the
// row. While a message of the person's is pressed (AwayAsks: open, not
// waiting on something, and not set aside), such a turn rests the work for
// the base wait and no longer: their order is not left for hours while the
// session tells itself that nothing is worth doing (spec/DECISIONS.md item
// 435). One that waits on them holds nothing, so a night of waiting for
// their reply rests as it did before. A turn
// the person's prompt started leaves the next word to them: for the
// option's time, and for awayHere at the least, counted from the end of
// the last turn that held a prompt of theirs. Any other turn, such as the
// one gnosh starts with the news that a command in the background has
// ended, ends the rest: there is something new to go on.
func (l *live) awayTurnEnded(res agent.TurnResult) {
	queued := 0
	if a := l.agentReady.Load(); a != nil {
		queued = a.State().Queued
	}
	asks := len(l.awayAsks()) > 0
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	now := l.p.now()
	own := l.away.id != "" && slices.Contains(res.Prompts, l.away.id)
	if own {
		l.away.id, l.away.yielded = "", false
	}
	if l.away.spoke {
		l.away.here = now.Add(max(l.awayAfter(), awayHere))
		l.away.spoke = queued > 0
		return
	}
	switch {
	case !own:
		l.away.until, l.away.idle = time.Time{}, 0
	case res.Reason == agent.EndFailed || res.Reason == agent.EndCompleted && (res.Rounds <= 1 || prompt.HasMarkerLine(res.Text, prompt.AwayIdle)):
		// (A turn of one reply called no tool: it did nothing, whatever
		// it said, and is not to be sent again a minute later, and again.)
		if asks {
			// An order of theirs is pressed: the base wait, and the row
			// of turns that found nothing does not grow.
			l.away.until = now.Add(awayRest * l.awayAfter())
			return
		}
		rest := awayRest * (2*min(l.away.idle, awayRestMost) + 1)
		l.away.idle++
		l.away.until = now.Add(time.Duration(min(rest, awayRestMost)) * l.awayAfter())
	default:
		l.away.idle = 0
	}
}

// awayHeld lists the person's messages that the features have the session's
// own work leave alone, since they wait on the person
// (Contribution.AwayHeld).
func (l *live) awayHeld() []prompt.Ask {
	var out []prompt.Ask
	for _, c := range l.contribs {
		if c.c.AwayHeld != nil {
			out = append(out, c.c.AwayHeld()...)
		}
	}
	return out
}

// awayAsks lists the person's messages that the features have the
// session's own work take first, oldest first (Contribution.AwayAsks).
func (l *live) awayAsks() []prompt.Ask {
	var out []prompt.Ask
	for _, c := range l.contribs {
		if c.c.AwayAsks != nil {
			out = append(out, c.c.AwayAsks()...)
		}
	}
	return out
}
