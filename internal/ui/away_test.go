package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// With the awayAfter option on, the session is told that the person is
// away once its time has gone by with no key pressed, and again each time
// it has gone by since: never while a turn runs, and a key starts the count
// again (Jae, 26 November 2026: "i don't want the studio to be idle for
// long"). The session may leave the word be while its own work rests. Told
// once for each time away, as it was until 8 December 2026, a session that
// had rested once was never asked again, and sat idle for as long as the
// person stayed away (Jae, of a session that waited hours for a command in
// the background: "it was just waiting on something and not using time
// wisely").
func TestAwayIsToldAgainWhileThePersonStaysAway(t *testing.T) {
	g := newRig(t, 80, 24, text.NoColor, func(c *controls) { c.info.AwayAfter = time.Minute })
	aways := func() int {
		g.c.mu.Lock()
		defer g.c.mu.Unlock()
		return g.c.aways
	}
	settled := func(want int, when string) {
		t.Helper()
		g.s.tick()
		if at := g.s.wake(); !at.IsZero() && !at.After(g.now) {
			t.Fatalf("%s, the session asks to be woken at %v, which is not after now (%v): the loop would spin", when, at, g.now)
		}
		if got := aways(); got != want {
			t.Fatalf("%s, the session was told %d times that the person is away, want %d", when, got, want)
		}
	}

	// From the start, with nothing typed.
	g.wait(59 * time.Second)
	settled(0, "59 s after the start")
	g.wait(2 * time.Second)
	settled(1, "61 s after the start")

	// Still away: told again a minute after it was told, and each minute
	// after that, and woken for it.
	g.wait(58 * time.Second)
	settled(1, "59 s after it was told")
	if at := g.s.wake(); at.Sub(g.now) > 2*time.Second {
		t.Fatalf("59 s after it was told, the session asks to be woken in %v, want within the minute", at.Sub(g.now))
	}
	g.wait(2 * time.Second)
	settled(2, "61 s after it was told")
	for range 3 {
		g.wait(61 * time.Second)
	}
	settled(5, "five minutes away, with no key")

	// A key: the person is back, and the count starts over.
	g.keys(`"x"`)
	g.wait(59 * time.Second)
	settled(5, "59 s after a key")
	g.wait(2 * time.Second)
	settled(6, "61 s after a key")

	// While a turn runs, never; the turn's end is the machine's doing, not
	// the person's, so it does NOT restart the away count (Jae, 6 December
	// 2026: "you responded and within a minute i think, mem.Show()...
	// should wait at least 3 minutes ... before doing anything"): with no
	// key since before the turn, the session is told the moment the turn
	// ends. What it does with the word after a turn of the person's is its
	// own to say: it leaves the next word to them for five minutes
	// (TestAwayLeavesTheNextWordToThePerson, of the session itself).
	g.keys(`<Enter>`).start()
	g.wait(3 * time.Minute)
	settled(6, "3 minutes into a turn")
	g.ev(turnEnd(agent.EndCompleted), idle())
	g.wait(2 * time.Second)
	settled(7, "just after the turn ended, no key since before it")

	// A turn the session started on its own that ran longer than the
	// option's time: at its end the session is told again at once, so that
	// a session at work on its own goes from one stretch to the next (Jae,
	// 3 December 2026: "there shouldn't be recurring ticks ... once you are
	// in auto mode, you should keep going, not react to ticks"). A short
	// one is followed no sooner than the option's time after it was told:
	// one turn of its own a minute at the most, so that a session that
	// does little in each cannot fill its conversation with them.
	own := func(id string) {
		g.ev(busy(), turnStart(), &agent.PromptEvent{ID: id, Prompt: agent.Prompt{ID: id, Text: "The user is away", Hidden: true, Source: "away"}}, request(1))
	}
	own("a1")
	g.wait(3 * time.Minute)
	settled(7, "3 minutes into a turn of its own")
	g.ev(turnEnd(agent.EndCompleted), idle())
	g.wait(time.Second)
	settled(8, "just after a long turn of its own ended")
	own("a2")
	g.wait(20 * time.Second)
	g.ev(turnEnd(agent.EndCompleted), idle())
	g.wait(time.Second)
	settled(8, "just after a short turn of its own ended")
	g.wait(40 * time.Second)
	settled(9, "a minute after it was told")
}

// With the option off, the session is never told.
func TestAwayIsNotToldWhenOff(t *testing.T) {
	g := newRig(t, 80, 24, text.NoColor)
	g.wait(time.Hour)
	if at := g.s.wake(); !at.IsZero() && at.Sub(g.now) < time.Minute {
		t.Errorf("with awayAfter off the session asks to be woken in %v", at.Sub(g.now))
	}
	g.c.mu.Lock()
	defer g.c.mu.Unlock()
	if g.c.aways != 0 {
		t.Errorf("with awayAfter off the session was told %d times that the person is away", g.c.aways)
	}
}

// A turn the session started on its own while the person was away says so
// on its working line, and a turn of the person's does not.
func TestAwayTurnSaysSoOnItsWorkingLine(t *testing.T) {
	const words = "on its own while you are away"
	g := newRig(t, 100, 24, text.NoColor, func(c *controls) { c.info.AwayAfter = time.Minute })
	g.ev(busy(), turnStart(), &agent.PromptEvent{ID: "a1", Prompt: agent.Prompt{ID: "a1", Text: "carry on", Hidden: true, Own: true, Source: "away"}})
	g.liveHas(words)
	g.ev(turnEnd(agent.EndStopped), idle())
	g.liveLacks(words)
	g.keys(`"what did you find?" <Enter>`).start()
	g.liveLacks(words)
}

// On a line too narrow for all of it, what a wait is about goes before the
// words that the session works on its own: the brief words make room for
// it, it says less where it is still too long, and a part too long for the
// line costs the parts after it nothing. A wait of four minutes said only
// that the session went on by itself, the model server's word crowded out
// (Jae, 30 December 2026: "what is this about?"). What a reply has written
// so far stays after those words.
func TestWorkingLineSaysWhatTheWaitIsFirst(t *testing.T) {
	const (
		load  = "reading the prompt: 8.1k of 14k tokens"
		left  = "reading the prompt: 95.2k of about 162.8k tokens, about 3 min left"
		anew  = "reading the conversation, which the model server did not have in memory: 120.3k of about 180.5k tokens, about 2 min left"
		own   = "on its own, as you told it to"
		order = "<gnosh>The user told you to keep working and not stop (`keep-on` \"keep on\" (12-21 19:05)): go on in long stretches.</gnosh>"
	)
	away := func(cols int) *rig {
		g := newRig(t, cols, 24, text.NoColor, func(c *controls) { c.info.AwayAfter = time.Minute })
		g.ev(busy(), turnStart(), &agent.PromptEvent{ID: "a1", Prompt: agent.Prompt{ID: "a1", Text: order, Hidden: true, Own: true, Source: app.SourceAway}})
		return g
	}
	for _, w := range []struct {
		cols, try  int
		load, want string
	}{
		{140, 1, load, "* waiting for qwen3.8-27b to start its reply · 1m 15s · " + load + " · " + own + " · Esc stops"},
		{100, 1, load, "* waiting for qwen3.8-27b to start its reply · 1m 15s · " + load},
		{80, 1, load, "* waiting for the model · 1m 15s · " + load},
		{100, 1, left, "* waiting for the model · 1m 15s · reading the prompt: 95.2k of about 162.8k tokens · Esc stops"},
		{100, 1, anew, "* waiting for the model · 1m 15s · reading the conversation · " + own},
		{80, 2, "", "* waiting for the model (try 2) · 1m 15s · about 14k tokens to read · Esc stops"},
		{56, 1, "", "* waiting for qwen3.8-27b to start its reply · 1m 15s"},
	} {
		g := away(w.cols)
		g.ev(&agent.RequestEvent{Purpose: "main", Round: 1, Attempt: w.try, Provider: "local", Model: "qwen3.8-27b", Messages: 3, Estimate: 14200})
		g.wait(75 * time.Second)
		g.ev(&app.ServerLoadEvent{Text: w.load})
		if got := g.s.activityLine(w.cols, g.now); got != w.want {
			t.Errorf("at %d columns, try %d, the server saying %q, the working line is\n%q, want\n%q", w.cols, w.try, w.load, got, w.want)
		}
	}

	// The wait for the person's answer: its count down goes first too, and
	// stands whole or not at all, since its time comes last.
	for cols, want := range map[int]string{
		80: "* waiting for your answer · 30s · answered as no in 1m 30s",
		52: "* waiting for your answer · 30s",
	} {
		g := away(cols)
		g.ev(request(1))
		q := permission("q1")
		q.Data = deadline(g.now.Add(2 * time.Minute))
		g.ev(&agent.QuestionEvent{Question: q})
		g.wait(30 * time.Second)
		if got := g.s.activityLine(cols, g.now); got != want {
			t.Errorf("at %d columns the line of a question is\n%q, want\n%q", cols, got, want)
		}
	}

	// A reply on its way shows itself: the words that the session works on
	// its own keep their place before what it has written so far.
	g := away(80)
	g.ev(request(1), said(strings.Repeat("word ", 400)))
	if got := g.s.activityLine(80, g.now); !strings.Contains(got, own) || strings.Contains(got, "so far") {
		t.Errorf("at 80 columns the line of a reply on its way is\n%q, want the words %q, and no room left for what it has written", got, own)
	}
}

// While the session sits idle and is to go on by itself, the place of the
// line that says what gnosh is doing says so: that it is idle, and at what
// time it goes on. The session is told that the person is away at that time:
// not before its own work has rested, and not a whole wait after. Until then
// nothing is written to the terminal, by which an idle session is told from
// one at work (tmux's window_activity). Jae, 15 December 2026: "ssh studio
// said it was continuing work but i saw nothing in the UX"; the session
// rested five minutes after his question, and the screen did not say that it
// would go on at all.
func TestIdleLineSaysWhenTheSessionGoesOnByItself(t *testing.T) {
	const words = "goes on by itself at "
	g := newRig(t, 100, 24, text.NoColor, func(c *controls) { c.info.AwayAfter = 3 * time.Minute })
	set := func(rest time.Time, none bool) {
		g.c.mu.Lock()
		defer g.c.mu.Unlock()
		g.c.rest, g.c.noOwn = app.AwayRest{Until: rest}, none
	}
	aways := func() int {
		g.c.mu.Lock()
		defer g.c.mu.Unlock()
		return g.c.aways
	}
	// (The rig's clock starts at 09:00:00 UTC.)
	g.liveHas("idle · " + words + "09:03 UTC")

	// A turn of the person's: the line is the working one while it runs. It
	// ends at 09:01:26, and the session's own work rests until 09:06:26.
	g.keys(`"is the domain live yet?" <Enter>`).start()
	g.liveLacks(words)
	g.wait(86 * time.Second)
	set(g.now.Add(5*time.Minute), false)
	g.ev(said("Not yet.\n"), turnEnd(agent.EndCompleted), idle())
	g.liveHas("idle · " + words + "09:07 UTC")

	// Nothing is written while it waits, and the session asks to be woken
	// when the rest is over and for nothing before.
	if d := g.s.wake().Sub(g.now); d != 5*time.Minute {
		t.Errorf("idle, the session asks to be woken in %v, want as the rest is over, in five minutes", d)
	}
	writes := len(g.writes)
	for range 4 {
		g.wait(time.Minute)
	}
	g.wait(59 * time.Second)
	if n := len(g.writes); n != writes {
		t.Errorf("idle for five minutes, the session wrote to the terminal %d times: %q", n-writes, g.writes[writes:])
	}
	if n := aways(); n != 0 {
		t.Fatalf("the session was told %d times that the person is away while its own work rested", n)
	}
	g.wait(time.Second)
	if n := aways(); n != 1 {
		t.Fatalf("as the rest was over the session was told %d times that the person is away, want once", n)
	}
	// (This one leaves the word be: the line names the next.)
	g.liveHas("idle · " + words + "09:10 UTC")

	// A question takes the line's place, and the line is there again when it
	// goes; a rest into the next day names the day.
	g.ev(&agent.QuestionEvent{Question: permission("q1")})
	g.liveHas("waiting for your answer").liveLacks(words)
	set(time.Date(2026, 11, 14, 1, 30, 0, 0, time.UTC), false)
	g.ev(&agent.AnswerEvent{ID: "q1"})
	g.liveHas(words + "Sat 01:30 UTC")

	// A session that does nothing on its own, as in plan mode: no line, and
	// it is not told.
	set(time.Time{}, true)
	g.ev(&app.ModeEvent{Mode: "plan"})
	g.liveLacks(words)
	before := aways()
	g.wait(time.Hour)
	if n := aways(); n != before {
		t.Errorf("a session that does nothing on its own was told %d times more that the person is away", n-before)
	}
}

// Without the awayAfter option the session never goes on by itself, and no
// line says that it does.
func TestNoIdleLineWhenTheSessionDoesNotGoOn(t *testing.T) {
	g := newRig(t, 100, 24, text.NoColor)
	g.liveLacks("goes on by itself")
	g.keys(`"hello" <Enter>`).start()
	g.ev(said("Hello.\n"), turnEnd(agent.EndCompleted), idle())
	g.liveLacks("goes on by itself").liveHas("idle · manual mode")
}

// A standing order of the person's (keep working, do not stop) leaves an
// idle session nothing to wait for but the person's own hands: it is told as
// the last turn ends, three seconds after the last key, and not while words
// of theirs stand in the prompt box, for the option's time. Jae, 21 December
// 2026, of a session he had told not to idle: "it keeps idling, waiting for
// 'idle · goes on by itself at 19:23'... this is inefficient".
func TestStandingOrderGoesOnAsTheTurnEnds(t *testing.T) {
	const words = "goes on by itself "
	g := newRig(t, 100, 24, text.NoColor, func(c *controls) {
		c.info.AwayAfter = 3 * time.Minute
		c.rest = app.AwayRest{AtOnce: true}
	})
	rests := func(rest app.AwayRest) {
		g.c.mu.Lock()
		defer g.c.mu.Unlock()
		g.c.rest = rest
	}
	settled := func(want int, when string) {
		t.Helper()
		g.s.tick()
		if at := g.s.wake(); !at.IsZero() && !at.After(g.now) {
			t.Fatalf("%s, the session asks to be woken at %v, which is not after now (%v): the loop would spin", when, at, g.now)
		}
		g.c.mu.Lock()
		defer g.c.mu.Unlock()
		if g.c.aways != want {
			t.Fatalf("%s, the session was told to go on %d times, want %d", when, g.c.aways, want)
		}
	}

	// A session just opened leaves a moment to type in, and goes on.
	g.liveHas("idle · " + words + "in a moment")
	g.wait(2 * time.Second)
	settled(0, "2 s after the start")
	g.wait(time.Second)
	settled(1, "3 s after the start")

	// A turn that ran longer than that is followed at once, the one in which
	// they gave the order too.
	g.keys(`"keep working and don't stop" <Enter>`).start()
	g.wait(time.Minute)
	settled(1, "a minute into a turn")
	g.ev(said("On it.\n"), turnEnd(agent.EndCompleted), idle())
	settled(2, "as the turn ended")

	// The person types as it ends: what stands in the box holds it, for the
	// option's time from the last key, and the line says why. The box empty
	// again, three seconds do.
	g.keys(`"and"`).start()
	g.liveLacks("you are writing") // (a turn runs)
	g.ev(said("Next.\n"), turnEnd(agent.EndCompleted), idle())
	g.liveHas("idle · you are writing · " + words + "at ")
	g.wait(2 * time.Minute)
	settled(2, "two minutes with a prompt half typed")
	g.keys(`<Ctrl+U>`)
	g.liveHas("idle · " + words + "in a moment")
	g.wait(2 * time.Second)
	settled(2, "2 s after the last key")
	g.wait(time.Second)
	settled(3, "3 s after the last key")
	g.keys(`"half a prompt"`)
	g.wait(3*time.Minute - time.Second)
	settled(3, "just under three minutes with a prompt half typed")
	g.wait(time.Second)
	settled(4, "three minutes with a prompt half typed")
	g.keys(`<Ctrl+U>`)

	// What rests it all the same is said, and the time.
	rests(app.AwayRest{Until: g.now.Add(5 * time.Minute), Why: "found nothing to do", AtOnce: true})
	g.wait(4 * time.Minute)
	settled(4, "while its work rests")
	g.liveHas("idle · found nothing to do · " + words + "at ")
	g.wait(time.Minute)
	settled(5, "as the rest is over")

	// Any other turn of theirs leaves them the next word: the line says so,
	// and a key in those minutes makes them longer (Jae, 27 December 2026:
	// "/away always on working kicks in too early").
	g.keys(`"is the domain live yet?" <Enter>`).start()
	g.wait(time.Minute)
	rests(app.AwayRest{Until: g.now.Add(3 * time.Minute), Why: "your turn"})
	g.ev(said("Not yet.\n"), turnEnd(agent.EndCompleted), idle())
	g.liveHas("idle · your turn · " + words + "at ")
	g.wait(2 * time.Minute)
	g.keys(`"x" <Backspace>`)
	g.wait(3*time.Minute - time.Second)
	settled(5, "just under three minutes after a key")
	g.wait(time.Second)
	settled(6, "three minutes after a key")
}

// An update that waits to start the session again goes before its next turn:
// a session at work without a pause would else never take one.
func TestStandingOrderLetsARestartGoFirst(t *testing.T) {
	g := newRig(t, 80, 24, text.NoColor, func(c *controls) {
		c.info.AwayAfter = 3 * time.Minute
		c.rest = app.AwayRest{AtOnce: true}
		c.restartOK, c.restartWhy = true, "gnosh starts again in this session by itself, in the newer one that was installed."
	})
	g.keys(`"go on" <Enter>`).start()
	g.ev(&app.RestartEvent{Auto: true})
	g.wait(time.Minute)
	g.ev(turnEnd(agent.EndCompleted), idle())
	g.s.tick()
	g.c.mu.Lock()
	defer g.c.mu.Unlock()
	if g.c.aways != 0 || g.c.restartAsks != 1 || !g.s.restarting {
		t.Errorf("as the turn ended the session was told to go on %d times and asked %d times to start again (restarting: %v), want the restart alone", g.c.aways, g.c.restartAsks, g.s.restarting)
	}
}
