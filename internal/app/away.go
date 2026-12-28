package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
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
//
// A standing order (keep working, do not stop) takes the waits between the
// session's own turns away: while it stands the next one starts as the last
// one ends, and as the turn that gave the order does, if they typed nothing
// after it (Jae, 21 December 2026: "i told [it] to not idle and yet it keeps
// idling, waiting for 'idle · goes on by itself at 19:23'... this is
// inefficient"; spec/DECISIONS.md item 484). What still rests it is a turn of
// its own that moved nothing, on a clock of minutes, Esc, and the person: any
// other turn of theirs, typed or by a command, leaves them the next word, for
// less time than without the order. Until 27 December 2026 it left them none,
// and the work went on over the answer they were reading (Jae: "/away always
// on working kicks in too early"; item 513).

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
	// awayHere is the least time that passes after a turn of the person's,
	// and after they open the session, before the session works on its own,
	// whatever the option's time: the person is there, and the next word is
	// theirs (Jae, 6 December 2026: "you responded and within a minute i
	// think, mem.Show()... should wait at least 3 minutes ... before doing
	// anything"). orderHere is that time while a standing order of theirs
	// holds: the least he called enough, since he wants no idling then.
	awayHere  = 5 * time.Minute
	orderHere = 3 * time.Minute
	// orderRest is how long the work rests under a standing order of the
	// person's after a turn of its own that moved nothing: 1, 3, 5 …
	// minutes, each time in a row, and never more than orderRestMost.
	orderRest     = time.Minute
	orderRestMost = 15 * time.Minute
)

// awayNotice is the line the person sees as such a turn starts, and
// orderNotice the one while a standing order of theirs holds.
const (
	awayNotice  = "Working on its own while you are away: your next prompt stops it, and what it did is kept."
	orderNotice = "Going on by itself, as you told it to: your next prompt comes first, and what it did is kept."
)

// What holds the session's own work back, as the idle line says it.
const (
	whyTheirs  = "your turn"
	whyNothing = "found nothing to do"
	whyStill   = "the last turn moved nothing"
	whyFailed  = "the last turn failed"
	whyCut     = "the last turn was cut short"
	whyStopped = "you stopped it"
)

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
	// until is when the session may work on its own again after a turn of
	// its own that rested it, why what rested it, and idle how many of them
	// in a row found nothing worth doing.
	until time.Time
	why   string
	idle  int
	// spoke is the turn a prompt of theirs last went out in, and typed says
	// they typed that prompt, where a command of theirs may have sent it.
	spoke string
	typed bool
	// here is since when the session leaves the next word to them, for waits
	// of the option's or for least when that is longer (awayLeft), and hereWhy
	// why: from the end of such a turn or of any that they stopped or that was
	// cut short, and from when they open the session or send a prompt. It is
	// zero after a turn in which a standing order was the last they had to
	// say, and once a turn that was not theirs has ended after that time.
	here    time.Time
	waits   int
	least   time.Duration
	hereWhy string
	// did is the calls the turn under way has made, each with whether it
	// went well, and before those of the session's own turn before it
	// (moved). on says that turn moved the work, and nothing came since.
	did, before map[callKey]bool
	on          bool
}

// callKey is a call to a tool, by a hash of its name and arguments.
type callKey [sha256.Size]byte

// awayCalled notes a call the session's own agent made, as it ends.
func (l *live) awayCalled(done agent.ToolDone) {
	k := callKey(sha256.Sum256([]byte(done.Call.Name + "\x00" + string(done.Call.Input))))
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	if l.away.did == nil {
		l.away.did = map[callKey]bool{}
	}
	l.away.did[k] = l.away.did[k] || !done.Result.IsError && !done.Interrupted
}

// moved reports whether a turn that made the calls did moved the work: one
// of them went well that had not in the session's own turn before it. A
// session that only looks again at what it waits for moves nothing.
func moved(did, before map[callKey]bool) bool {
	for k, well := range did {
		if well && !before[k] {
			return true
		}
	}
	return false
}

// pause rests the work under a standing order, for longer each time in a
// row.
func (s *awayState) pause(now time.Time, why string) {
	rest := min(orderRest*time.Duration(2*s.idle+1), orderRestMost)
	s.idle++
	s.until, s.why = now.Add(rest), why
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
	c.Say("Away work is on: after %d s idle, and no sooner than %g minutes after your last turn (%g if you told it to keep working), gnosh goes on with your work by itself. Each turn is requests to your model. /away turns it off.", n, awayHere.Minutes(), orderHere.Minutes())
	return nil
}

// Away is the interface's word that the person seems to be away (see
// awayStart).
func (c *controls) Away() { c.cur().awayStart() }

// AwayRest says what holds the session's own work back, and with ok false
// that there is none to come. The interface tells the person by it when an
// idle session goes on by itself, and calls Away as the rest is over
// (spec/DECISIONS.md item 447). Until 15 December 2026 it knew nothing of
// the rest and called again each time the option's time had gone by, so that
// the work began up to that much later than the rest was over, and no line
// said that it would begin at all.
func (c *controls) AwayRest() (rest AwayRest, ok bool) {
	l := c.cur()
	if !l.awayOn() {
		return AwayRest{}, false
	}
	order := standing(l.awayAsks())
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	rest = AwayRest{Until: l.away.until, Why: l.away.why, AtOnce: order && l.away.here.IsZero()}
	if left := l.awayLeft(); left.After(rest.Until) {
		rest.Until, rest.Why = left, l.away.hereWhy
	}
	return rest, true
}

// standing reports whether a standing order of the person's (keep working,
// do not stop) is among the messages that press the session's own work.
func standing(asks []prompt.Ask) bool {
	return slices.ContainsFunc(asks, func(a prompt.Ask) bool { return a.Standing })
}

// goesOn reports whether a turn of the session's own starts as the one in
// hand ends: a standing order holds, and nothing rests the work.
func (l *live) goesOn() bool {
	if !l.awayOn() || !standing(l.awayAsks()) {
		return false
	}
	now := l.p.now()
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	return !now.Before(l.away.until) && l.away.here.IsZero()
}

// awayOpened leaves the next word to the person as the session opens, as a
// turn of theirs does: whoever has just opened it, or cleared it, is there,
// and has something to say. A session that was at work by itself as gnosh
// started again in it (for an update, /restart, /cd) goes on with that work.
func (l *live) awayOpened() {
	if l.startedAgain() && l.wasAtWork() {
		return
	}
	asks := l.awayAsks()
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	l.awayLeave(1, awayLeast(asks), whyTheirs)
}

// wasAtWork reports whether the session was at its own work last, and that
// was neither stopped nor cut short. News, and going on after a restart, are
// part of what was under way before them.
func (l *live) wasAtWork() bool {
	cut := false
	for e, err := range l.log.Recent(l.ctx) {
		switch {
		case err != nil, e.Kind == agent.EntryTurn && e.Reason == agent.EndStopped:
			return false
		case e.Kind == agent.EntryTurn:
			cut = e.Reason == agent.EndHalted
		case e.Kind == agent.EntryResult && (e.Result.Meta[agent.MetaPlanned] == true || e.Result.Meta[agent.MetaLater] == true):
			// (A tool ended the turn as it meant to: a restart, mem's fence.)
			cut = false
		case e.Kind != agent.EntryPrompt, e.Nudge():
		case cut:
			return false
		case e.Source == SourceAway:
			return true
		case !resumes(e.Source) && !OwnWork(agent.Prompt{Own: e.Own, Source: e.Source}):
			return false
		}
	}
	return false
}

// resumes reports whether source is that of the prompt with which the model
// goes on where it left off, in a gnosh started at its own call
// (restarttool.go, worktreetool.go).
func resumes(source string) bool { return source == "restart" || source == "worktree" }

// OwnWork reports whether gnosh wrote a prompt itself, as the work going
// on: the session's own work while the person is away, a scheduled task's
// prompt and each later run of a /loop, the news of something the session
// started earlier, the "go on" after the session moved. A hidden prompt the
// person caused is not one, and neither is the first run of a /loop, which
// is their own command.
func OwnWork(p agent.Prompt) bool {
	if p.Own || p.Trigger != "" {
		return true
	}
	switch p.Source {
	case SourceAway, SourceTaskNotification, "cron", "monitor":
		return true
	}
	return false
}

// awayLeast is how long the next word is left to the person at the least,
// with asks the messages of theirs that are pressed.
func awayLeast(asks []prompt.Ask) time.Duration {
	if standing(asks) {
		return orderHere
	}
	return awayHere
}

// awayLeave leaves the next word to the person from now on, for waits of the
// option's or for least when that is longer (awayLeft). The caller holds
// away.mu.
func (l *live) awayLeave(waits int, least time.Duration, why string) {
	l.away.here, l.away.waits, l.away.least, l.away.hereWhy = l.p.now(), waits, least, why
}

// awayLeft is until when the next word is the person's, by the option as it
// is set now. It is zero when it is not left to them. The caller holds
// away.mu.
func (l *live) awayLeft() time.Time {
	if l.away.here.IsZero() {
		return time.Time{}
	}
	return l.away.here.Add(max(time.Duration(l.away.waits)*l.awayAfter(), l.away.least))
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
	if l.cronDue() {
		// A scheduled prompt goes in only while the session is idle, and is
		// looked for once a second: it goes first, or work that follows on
		// work would keep it waiting for good.
		return
	}
	l.away.mu.Lock()
	now := l.p.now()
	rest := now.Before(l.away.until) || now.Before(l.awayLeft())
	lost, on := l.away.id != "", l.away.on
	l.away.mu.Unlock()
	if rest {
		return
	}
	asks, notice := l.awayAsks(), awayNotice
	if standing(asks) {
		if lost {
			// The prompt sent last never came to a turn (it was refused, or
			// taken back before it went out). The next one would fare no
			// better just now.
			l.away.mu.Lock()
			l.away.id, l.away.yielded = "", false
			l.away.pause(now, whyFailed)
			l.away.mu.Unlock()
			return
		}
		notice = orderNotice
		if on {
			// (Said as the stretch began.)
			notice = ""
		}
	}
	id, err := a.Submit(agent.Prompt{Text: l.texts.AwayWith(asks, l.awayHeld()), Hidden: true, Own: true, Source: SourceAway, Notice: notice})
	if err != nil {
		return
	}
	l.away.mu.Lock()
	l.away.id, l.away.yielded = id, false
	l.away.mu.Unlock()
}

// awayYield is told, before a prompt the person sent goes in, that they
// are back: the work rests no more and leaves them the next word, should a
// hook refuse the prompt. It reports whether a turn the session started on
// its own is under way, which is to stop so that the prompt goes out at once.
// (With the session idle, a prompt recorded as sent is one whose end was
// never told, as one withdrawn before it ran; it is forgotten, so that the
// person's own turn is never the one stopped.)
func (l *live) awayYield(a *agent.Agent) bool {
	asks := l.awayAsks()
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	l.away.until, l.away.idle = time.Time{}, 0
	l.awayLeave(1, awayLeast(asks), whyTheirs)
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

// awayLines is a PromptLines provider that gives none: it notes, as a prompt
// of the person's goes out, that the turn is theirs (awayTurnEnded). They
// typed it, or a command of theirs sent it (a skill, /review, /loop, what a
// !command printed). A model that goes on after it started gnosh again is at
// their task still, if it was before.
func (l *live) awayLines(_ context.Context, info agent.LineInfo) ([]agent.Part, error) {
	theirs := !info.Own && !OwnWork(info.Prompt)
	if resumes(info.Prompt.Source) {
		theirs = !l.wasAtWork()
	}
	if theirs {
		l.away.mu.Lock()
		defer l.away.mu.Unlock()
		l.away.until, l.away.idle = time.Time{}, 0
		l.away.spoke, l.away.typed = info.Turn, info.Prompt.Typed()
	}
	return nil, nil
}

// awayKeepRunning sends what a turn of the session's own runs in the
// foreground to the background, as Ctrl+B does, before the person's prompt
// stops that turn. Under a standing order such a turn is nearly always under
// way, and a long build would die of the first question they ask
// (spec/DECISIONS.md item 484). With no such order the command stops with
// the turn: they are back, and the work was the session's own idea. (The
// stop may follow at once: a call goes by what it was asked first.)
func (l *live) awayKeepRunning() {
	if l.shell != nil && standing(l.awayAsks()) {
		l.shell.BackgroundOwn(0)
	}
}

// awayStopped is told that the person stopped a turn (Esc): one the
// session started on its own rests the work, since they want it quiet
// for now.
func (l *live) awayStopped() {
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	if l.away.id != "" && !l.away.yielded {
		l.awayLeave(awayRest, awayHere, whyStopped)
	}
}

// awayTurnEnded follows every turn as it ends. One that held a prompt of the
// person's (awayLines), that they stopped, or that was cut short (a call they
// refused with no word, a hook that ended it) leaves the next word to them,
// counted from its end (awayLeave): for awayRest of the option's waits, if
// that is longer, when it was the session's own. News takes nothing of that,
// stopped or not. Of the others, one the session started on its own
// that found nothing worth doing, called no tool, or failed, rests the work,
// for longer each time in a row, and one that did something ends the row.
// While a message of theirs is pressed (AwayAsks: open, not waiting on
// something, and not set aside), a turn that found nothing rests the work for
// the base wait and no longer: their order is not left for hours while the
// session tells itself that nothing is worth doing (spec/DECISIONS.md item
// 435). One that waits on them holds nothing, so a night of waiting for their
// reply rests as it did before. Any other turn, such as the one gnosh starts
// with the news that a command in the background has ended, ends such a rest,
// and takes nothing of what is left to the person: there is something new to
// go on.
//
// Under a standing order of theirs the work goes on as each of its own turns
// ends, and as one does in which the order was the last they had to say
// (spec/DECISIONS.md items 484 and 513). One of its own that moved nothing
// rests it on a clock of minutes (pause), so that a session that can only
// wait does not fill its conversation with asking: one that found nothing to
// do though asked twice, that failed, or whose calls all failed or were those
// of the one before it again.
func (l *live) awayTurnEnded(res agent.TurnResult) {
	asks := l.awayAsks()
	order := standing(asks)
	l.away.mu.Lock()
	defer l.away.mu.Unlock()
	now := l.p.now()
	spoke := l.away.spoke == res.Turn
	own := l.away.id != "" && slices.Contains(res.Prompts, l.away.id)
	// (Their prompt stops a turn of its own too, and has the next word left
	// to them already: awayYield.)
	stopped := res.Reason == agent.EndStopped && !(own && l.away.yielded)
	cut := res.Reason == agent.EndHalted && !res.Planned && !res.Later
	did, before := l.away.did, l.away.before
	l.away.did, l.away.before, l.away.on = nil, nil, false
	if own {
		l.away.id, l.away.yielded = "", false
		l.away.before = did
	}
	if spoke || stopped || cut {
		l.away.until, l.away.idle = time.Time{}, 0
		waits := 1
		if own {
			waits = awayRest
		}
		switch {
		case !spoke && !own && l.awayLeft().After(now.Add(max(l.awayAfter(), awayHere))):
			// (News, in the longer rest of a turn of its own that they stopped.)
		case stopped:
			l.awayLeave(waits, awayHere, whyStopped)
		case cut:
			l.awayLeave(waits, awayHere, whyCut)
		case l.away.typed && slices.ContainsFunc(asks, func(a prompt.Ask) bool { return a.Standing && a.LastWord }):
			// They have just told the session to keep working.
			l.away.here = time.Time{}
		default:
			l.awayLeave(1, awayLeast(asks), whyTheirs)
		}
		return
	}
	if !now.Before(l.awayLeft()) {
		// (The person had their minutes, and this turn was not theirs.)
		l.away.here = time.Time{}
	}
	failed := res.Reason == agent.EndFailed
	// (A turn of one reply called no tool: it did nothing, whatever it
	// said, and is not to be sent again a minute later, and again.)
	nothing := res.Reason == agent.EndCompleted && (res.Rounds <= 1 || prompt.HasMarkerLine(res.Text, prompt.AwayIdle))
	switch {
	case !own:
		l.away.until, l.away.idle = time.Time{}, 0
	case order && failed:
		l.away.pause(now, whyFailed)
	case order && (nothing || len(did) == 0):
		l.away.pause(now, whyNothing)
	case order && !moved(did, before):
		l.away.pause(now, whyStill)
	case order:
		l.away.idle, l.away.on = 0, true
	case failed || nothing:
		l.away.why = whyNothing
		if failed {
			l.away.why = whyFailed
		}
		if len(asks) > 0 {
			// An order of theirs is pressed: the base wait, and the row
			// of turns that found nothing does not grow.
			l.away.until = now.Add(awayRest * l.awayAfter())
			break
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
