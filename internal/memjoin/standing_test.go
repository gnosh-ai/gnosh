package memjoin

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// The tests of a standing order (asks.go and internal/app/away.go;
// spec/DECISIONS.md items 469 and 484). Jae, 20 December 2026, of his chat on
// a machine at home that had sat idle for hours: "i told it to keep working
// and yet it idles", and "no, i told it to keep working and not stop". His
// order had come out done or answered after a turn of work, and nothing held
// the session to it after that. And on the 21st, with the order held: it
// "keeps idling, waiting for 'idle · goes on by itself at 19:23'... this is
// inefficient". The session still rested five minutes after each turn of
// his, the awayAfter option's time between two of its own, and five times
// that after one that found nothing to do. After that it rested after none of
// his turns, and on the 27th: "/away always on working kicks in too early".

// What the tests type, and what gnosh says of it.
const (
	standOrder = "keep working on the backlog and don't stop"
	standStop  = "ok, you can stop now"
	standWhy   = "the user told the agent to keep working from now on"
	standHeld  = "Held as a standing order: \"" + standOrder + "\""
	standEnded = "Standing order ended: \"" + standOrder + "\""
	standNudge = "You stopped, but the user told you to keep working and not stop"
	standAway  = "The user told you to keep working and not stop ("
)

// standSteps are the moves of a test of a session under a standing order.
type standSteps struct {
	t   *testing.T
	w   *world
	clk *askClock
	ctx context.Context
	c   app.SessionControls
}

// stepFailed ends the steps of a test in which one went wrong.
type stepFailed struct{}

// fatal fails the test and ends its steps. They run on the program's own
// goroutine, which t.Fatal would end, and the program would wait for its
// front end until the test's time ran out.
func (s standSteps) fatal(format string, args ...any) {
	s.t.Helper()
	s.t.Errorf(format, args...)
	panic(stepFailed{})
}

// until waits for ok to come true.
func (s standSteps) until(what string, ok func() bool) {
	s.t.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			s.fatal("it never came about that %s", what)
		}
	}
}

// settle waits until the session has nothing in hand.
func (s standSteps) settle(when string) {
	s.t.Helper()
	if err := s.c.Wait(s.ctx); err != nil {
		s.fatal("%s: waiting: %v", when, err)
	}
}

// send sends a prompt of the person's, and does not wait for its turn.
func (s standSteps) send(text string) {
	s.t.Helper()
	if _, err := s.c.Submit(agent.Prompt{Text: text}); err != nil {
		s.fatal("the prompt %q could not be sent: %v", text, err)
	}
}

// goOn tells the session that the person sends nothing, as the interface
// does, at the time the clock stands at, and waits for what that starts.
// want is how many requests the session has made of the model by then.
func (s standSteps) goOn(want int, when string) {
	s.t.Helper()
	s.c.Away()
	s.settle(when)
	if got := len(s.w.script.requests()); got != want {
		s.fatal("%s: the session has made %d requests, want %d", when, got, want)
	}
}

// rests checks what holds the session's own work back: for how long from
// now, why, and whether it then goes on at once.
func (s standSteps) rests(want time.Duration, why string, atOnce bool, when string) {
	s.t.Helper()
	r, ok := s.c.AwayRest()
	left := max(r.Until.Sub(s.clk.Now()), 0)
	if left == 0 {
		// Over: nobody is shown what it was for.
		r.Why = ""
	}
	if !ok || left != want || r.Why != why || r.AtOnce != atOnce {
		s.t.Errorf("%s: the session's own work rests %v more for %q (at once %v, any to come %v), want %v for %q (at once %v)", when, left, r.Why, r.AtOnce, ok, want, why, atOnce)
	}
}

// standWorld is a world whose check finds the order standing, and whose
// session works on its own after three minutes, as Jae's does.
func standWorld(t *testing.T, replies ...apptest.Reply) *world {
	t.Helper()
	w := newWorld(t, replies...)
	w.Settings(`{"options": {"awayAfter": 180}}`)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		return verdicts(r, "standing", standWhy)
	}
	return w
}

// stand runs a session of w in which the person types the order, and then
// steps.
func (w *world) stand(steps func(s standSteps, f *front), args ...string) *front {
	w.t.Helper()
	return w.attend(func(s standSteps, f *front) {
		f.say(s.ctx, s.c, standOrder)
		steps(s, f)
	}, args...)
}

// attend runs a session of w with steps.
func (w *world) attend(steps func(s standSteps, f *front), args ...string) *front {
	w.t.Helper()
	clk := &askClock{now: time.Date(2026, 12, 21, 19, 0, 0, 0, time.Local)}
	f, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		defer func() {
			if r := recover(); r != nil && r != any(stepFailed{}) {
				panic(r)
			}
			c.Quit("prompt_input_exit")
		}()
		steps(standSteps{w.t, w, clk, ctx, c}, f)
		return 0
	}, args...)
	res.wantCode(w.t, 0)
	w.script.done()
	return f
}

// A message that says how to go on from now on is found standing: it stays
// open, the person is told once, and nothing sends the model back as their
// turn ends. The session's own work goes on as that turn ends, and is told
// of the order as what holds it to its work, not as work to take first. A
// turn of it that finds nothing worth doing is sent back to the next thing
// once; no check is asked about the order there, since nothing it could find
// would change it. The person's word ends it, and they are told.
func TestStandingOrderHoldsTheSessionToItsWork(t *testing.T) {
	w := newWorld(t,
		says("On it: I keep going through the backlog."),
		says("Nothing is open.\n\nAWAY_IDLE"),
		says("I ran the backlog's tests again: they pass, and the next item is the flaky import."),
		says("Stopped."),
	)
	w.Settings(`{"options": {"awayAfter": 180}}`)
	checks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		checks++
		if checks == 1 {
			// The order's own turn.
			return verdicts(r, "standing", standWhy)
		}
		// The turn of the word to stop: the new message, and the order,
		// heard for that word.
		return holdVerdicts(r, func(i int, name string) (string, string, string) {
			if i == 0 {
				return "done", "", "the agent stopped"
			}
			return "done", "", "the user said the agent can stop now"
		})
	}
	var bookAfterAway []map[string]any
	f := w.stand(func(s standSteps, f *front) {
		if n := len(w.script.requests()); n != 1 {
			s.fatal("the order's own turn took %d requests, want 1: it sends nobody back", n)
		}
		s.goOn(3, "as the order's own turn ends, and sent back once")
		bookAfterAway = w.askBookOf(w.Sessions()[0])
		f.say(s.ctx, s.c, standStop)
		s.rests(5*time.Minute, "your turn", false, "after the word to stop")
	})
	if n := len(w.asksChecked()); n != 2 {
		t.Errorf("the person's messages were checked %d times, want 2: as each of their own two turns ended, and not as the session's own did", n)
	}

	// Found standing: open, standing, and the person told once.
	if len(bookAfterAway) != 1 || bookAfterAway[0]["standing"] != true || !strings.Contains(bookAfterAway[0]["found"].(string), standWhy) {
		t.Errorf("after the session's own turn, the record of open asks: %v, want the order alone, standing", bookAfterAway)
	}
	told := strings.Join(f.noticed(0), "\n")
	if n := strings.Count(told, standHeld); n != 1 {
		t.Errorf("the person was told %d times that the order stands, want once:\n%s", n, told)
	}
	has(t, "what the person was told", told, "goes on by itself, turn after turn, until you tell it to stop")

	reqs := w.script.requests()
	away := lastUser(t, reqs[1])
	has(t, "the prompt of the session's own work", away, standAway, standOrder, "Nothing worth doing is no answer", "Only when everything left waits")
	hasNot(t, "the prompt of the session's own work", away, "their open asks first", "The user is away", "When nothing is worth doing")
	has(t, "the send-back of the session's own turn", lastUser(t, reqs[2]), standNudge, standOrder)

	// The person's word ends it, and they are told; nothing is left open.
	has(t, "what the person was told", told, standEnded)
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 0 {
		t.Errorf("after the word to stop, the record of open asks: %v, want none", open)
	}
}

// questionWorld is a world whose check finds the order standing in every turn,
// and every other message answered, and whose session works on its own after
// awayAfter seconds.
func questionWorld(t *testing.T, awayAfter int, replies ...apptest.Reply) *world {
	t.Helper()
	w := newWorld(t, replies...)
	w.Settings(fmt.Sprintf(`{"options": {"awayAfter": %d}}`, awayAfter))
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		return holdVerdicts(r, func(_ int, name string) (string, string, string) {
			if strings.Contains(name, "keep-working") {
				return "standing", "", standWhy
			}
			return "answered", "", "the agent said how far it is"
		})
	}
	return w
}

// While the order stands the session does not idle: its work goes on as the
// turn that gave the order ends, and as each of its own that did something
// does, with the clock not moved at all.
func TestStandingOrderLeavesNoWaitBetweenTurns(t *testing.T) {
	w := questionWorld(t, 180,
		says("On it."),
		reply(memCall("c1", "mem.Show()")),
		says("The first item is done."),
		reply(memCall("c2", `mem.Fact("tests-pass", "the backlog's tests pass")`)),
		says("The second item is done."),
		says("Two are done, and I go on with the third."),
		reply(memCall("c3", `mem.Fact("third-done", "the third item is done")`)),
		says("The third item is done."),
		says("I was going on already."),
	)
	// The person is told as a stretch of it begins, and not turn after turn.
	begun := func(f *front, want int, when string) {
		t.Helper()
		if n := strings.Count(strings.Join(f.noticed(0), "\n"), "Going on by itself, as you told it to"); n != want {
			t.Errorf("%s: the person was told %d times that it goes on by itself, want %d", when, n, want)
		}
	}
	w.stand(func(s standSteps, f *front) {
		s.rests(0, "", true, "after the order's own turn")
		s.goOn(3, "as the order's own turn ends")
		s.rests(0, "", true, "after a turn of its own")
		s.goOn(5, "as the first turn of its own ends")
		begun(f, 1, "two turns of its own in a row")
		f.say(s.ctx, s.c, "how far are you?")
		s.clk.add(3 * time.Minute)
		s.goOn(8, "three minutes after a question of the person's")
		begun(f, 2, "after a question of the person's")
		s.rests(0, "", true, "after the next turn of its own")
		f.say(s.ctx, s.c, standOrder)
		s.rests(0, "", true, "after the order said again")
	})
}

// Any other turn of the person's leaves the next word to them, order or none:
// for three minutes, or for the awayAfter option's time when that is longer,
// so that the work does not go on over the answer they are reading (Jae, 27
// December 2026: "/away always on working kicks in too early"). News in those
// minutes takes none of them, and after them the session does not idle again.
func TestStandingOrderLeavesTheNextWordToThePerson(t *testing.T) {
	w := questionWorld(t, 60,
		says("On it."),
		says("Two are done, and I go on with the third."),
		says("The build passed."),
		reply(memCall("c1", `mem.Fact("third-done", "the third item is done")`)),
		says("The third item is done."),
		says("The fourth."),
		says("The deploy is up."),
		says("Six are left."),
	)
	news := func(s standSteps, text string) {
		t.Helper()
		if _, err := s.c.Submit(agent.Prompt{Text: text, Hidden: true, Own: true, Source: "background"}); err != nil {
			s.fatal("the news could not be sent: %v", err)
		}
		s.settle("the turn of the news")
	}
	w.stand(func(s standSteps, f *front) {
		f.say(s.ctx, s.c, "how far are you?")
		s.rests(3*time.Minute, "your turn", false, "after a question of the person's")
		s.clk.add(2 * time.Minute)
		news(s, "A background command has ended: make build.")
		s.rests(time.Minute, "your turn", false, "after news in those minutes")
		s.clk.add(time.Minute - time.Second)
		s.goOn(3, "a second before they are over")
		s.clk.add(time.Second)
		s.goOn(5, "as they are over")
		s.rests(0, "", true, "after the turn of its own that followed")

		f.say(s.ctx, s.c, "which one is next?")
		s.clk.add(4 * time.Minute)
		s.rests(0, "", false, "a minute after they were over, with the person at the keys")
		news(s, "A background command has ended: make deploy.")
		s.rests(0, "", true, "after news that came once they were over")

		if _, err := s.c.Command(s.ctx, "/away 300"); err != nil {
			s.fatal("/away 300: %v", err)
		}
		f.say(s.ctx, s.c, "how many are left?")
		s.rests(5*time.Minute, "your turn", false, "after a question, with a longer time set")
		if _, err := s.c.Command(s.ctx, "/away 60"); err != nil {
			s.fatal("/away 60: %v", err)
		}
		s.rests(3*time.Minute, "your turn", false, "with a shorter one set in those minutes")
	})
}

// What the person types while a turn of theirs runs joins it, and its end is
// their answer. The work follows it at once only when the order was the last
// they typed: the answer to a question asked after the order is theirs to
// read.
func TestStandingOrderGoesByTheLastWordOfATurn(t *testing.T) {
	const question = "how far are you?"
	for _, c := range []struct {
		first, last string
		want        time.Duration
		why         string
		atOnce      bool
	}{
		{standOrder, question, 3 * time.Minute, "your turn", false},
		{question, standOrder, 0, "", true},
		{question, standOrder + ":\n" + strings.Repeat("- one more thing to do\n", 200), 0, "", true}, // (kept in part: maxAskKept)
	} {
		hold, arrived := make(chan struct{}), make(chan struct{}, 1)
		first := reply(memCall("c1", "mem.Show()"))
		first.Hold, first.Arrived = hold, func() { arrived <- struct{}{} }
		w := questionWorld(t, 60, first, says("Two are done, and four are left."))
		w.attend(func(s standSteps, f *front) {
			s.send(c.first)
			s.until("the turn began", func() bool { return len(arrived) > 0 })
			s.send(c.last)
			s.until("the second message waits", func() bool { q := s.c.Queued(); return len(q) == 1 && !q[0].Checking })
			close(hold)
			s.settle("the turn of both")
			if n := len(w.script.requests()); n != 2 {
				s.fatal("the turn of both took %d requests, want 2", n)
			}
			s.rests(c.want, c.why, c.atOnce, fmt.Sprintf("after a turn that ended with %.60q", c.last))
		})
	}
}

// The last word of a turn is the last the person typed, whatever gnosh sent or
// showed after it.
func TestTheLastWordOfATurnIsTyped(t *testing.T) {
	var turn turnState
	for _, e := range []agent.Entry{
		{Blocks: []core.Block{core.Text(standOrder)}},
		{Blocks: []core.Block{core.Text("look at the deploy")}, Source: "cron"},
		{Blocks: []core.Block{core.Text("A background command has ended.")}, Source: app.SourceTaskNotification, Hidden: true, Own: true},
	} {
		e.Kind, e.Turn = agent.EntryPrompt, "t1"
		turn.prompt(e)
	}
	if turn.last != standOrder {
		t.Errorf("the last word of the turn is %q, want the order", turn.last)
	}
}

// A session under the order that is opened again leaves the next word to
// whoever opened it.
func TestStandingOrderWaitsForWhoeverOpensTheSession(t *testing.T) {
	w := questionWorld(t, 60, says("On it."))
	w.stand(func(standSteps, *front) {})
	clk := &askClock{now: time.Date(2026, 12, 22, 9, 0, 0, 0, time.Local)}
	_, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, _ *front) int {
		standSteps{t, w, clk, ctx, c}.rests(3*time.Minute, "your turn", false, "opened again")
		c.Quit("prompt_input_exit")
		return 0
	}, "--continue")
	res.wantCode(t, 0)
}

// What still rests the work under an order is a turn of its own that moved
// nothing: it found nothing to do though asked twice, or none of its calls
// went well but those the one before it had made. The rests are 1, 3, 5 …
// minutes, never more than fifteen, and a turn that moves something starts
// them over.
func TestStandingOrderRestsOnlyWhenNothingMoves(t *testing.T) {
	const idle = 9
	replies := []apptest.Reply{says("On it.")}
	for range idle {
		replies = append(replies, says("Everything waits on the run.\n\nAWAY_IDLE"), says("It still does."))
	}
	replies = append(replies,
		reply(memCall("c1", "mem.Show()")), says("The run goes on."),
		reply(memCall("c2", "mem.Show()")), says("The run still goes on."),
		reply(memCall("c3", "mem.Show()")), says("And on."),
		reply(memCall("c4", `mem.Fact("run-ended", "the run has ended")`)), says("It ended."),
		reply(memCall("c5", "mem.NoSuchThing()")), says("That call failed."),
	)
	w := standWorld(t, replies...)
	w.stand(func(s standSteps, f *front) {
		want := 1
		var got []time.Duration
		for i := range idle {
			want += 2
			s.goOn(want, fmt.Sprintf("idle turn %d", i+1))
			r, _ := s.c.AwayRest()
			if r.Why != "found nothing to do" {
				t.Errorf("after idle turn %d the session rests for %q", i+1, r.Why)
			}
			rest := r.Until.Sub(s.clk.Now())
			got = append(got, rest)
			s.clk.add(rest - time.Second)
			s.goOn(want, "a second before the rest is over")
			s.clk.add(time.Second)
		}
		m := time.Minute
		if rests := []time.Duration{m, 3 * m, 5 * m, 7 * m, 9 * m, 11 * m, 13 * m, 15 * m, 15 * m}; !slices.Equal(got, rests) {
			t.Errorf("the rests in a row: %v, want %v", got, rests)
		}

		s.goOn(want+2, "a turn that looks")
		s.rests(0, "", true, "after a turn that made a call the one before had not")
		s.goOn(want+4, "a turn that looks at the same again")
		s.rests(m, "the last turn moved nothing", true, "after a turn that made only the call of the one before")
		s.clk.add(m)
		s.goOn(want+6, "and once more")
		s.rests(3*m, "the last turn moved nothing", true, "after the second in a row")
		s.clk.add(3 * m)
		s.goOn(want+8, "a turn that does something")
		s.rests(0, "", true, "after it")
		s.goOn(want+10, "a turn whose one call fails")
		s.rests(m, "the last turn moved nothing", true, "after it")
	})
}

// refuse answers the first question put from the event numbered from on with
// a bare no, and waits for the turn to end.
func (s standSteps) refuse(f *front, from int) {
	s.t.Helper()
	question := ""
	s.until("a question was put to the person", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, ev := range f.events[from:] {
			if q, ok := ev.(*agent.QuestionEvent); ok {
				question = q.Question.ID
			}
		}
		return question != ""
	})
	if err := s.c.Answer(question, agent.Answer{Choice: "no"}); err != nil {
		s.fatal("the question could not be answered: %v", err)
	}
	s.settle("after the refused call")
}

// A call the person refuses with no word ends the turn: they want the work
// to stop, and are not asked for the next thing at once, order or none.
func TestStandingOrderRestsAfterARefusedCall(t *testing.T) {
	write := func(id string) apptest.Reply {
		return reply(call(id, "Write", map[string]any{"file_path": id + ".txt", "content": "red\n"}))
	}
	w := standWorld(t, says("On it."), write("w1"), write("w2"))
	w.stand(func(s standSteps, f *front) {
		from := f.mark()
		s.c.Away()
		s.refuse(f, from)
		s.rests(15*time.Minute, "the last turn was cut short", false, "after a refused call in a turn of its own")
		from = f.mark()
		s.send("write the other one")
		s.refuse(f, from)
		s.rests(5*time.Minute, "the last turn was cut short", false, "after a refused call in a turn of the person's")
	})
}

// A turn the person stopped leaves the next word to them, order or none; and
// a turn of its own that fails rests the work, so that a model server that
// is down is not asked again at once.
func TestStandingOrderRestsAfterAStopAndAFailure(t *testing.T) {
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	arrived := make(chan struct{}, 1)
	w := standWorld(t,
		says("On it."),
		apptest.Reply{Status: 400, Body: `{"error":{"message":"the request cannot be read"}}`},
		apptest.Reply{Text: "Let me look at it", Hold: hold, Arrived: func() { arrived <- struct{}{} }},
	)
	w.stand(func(s standSteps, f *front) {
		s.goOn(2, "a turn of its own that fails")
		s.rests(time.Minute, "the last turn failed", true, "after it")
		s.send("look at the third item first")
		s.until("the person's prompt reached the model", func() bool { return len(arrived) > 0 })
		s.c.Interrupt()
		s.settle("after Esc")
		s.rests(5*time.Minute, "you stopped it", false, "after the person stopped their own turn")
	})
}

// Mem ends the turn of news that reaches for other work than it was woken for
// (wakes.go). Nobody stopped that work, so it rests no longer than it did.
func TestStandingOrderGoesOnAfterNewsThatReachedForOtherWork(t *testing.T) {
	for _, order := range []bool{true, false} {
		w := questionWorld(t, 60,
			says("On it."),
			reply(memCall("c1", `mem.Todo("fix the video player", "read the player code").Push()`)),
			says("I stand in the plan."),
			reply(memCall("c2", `mem.Todo("audit the inbox").Push()`)),
			reply(call("c3", "Bash", map[string]any{"command": untilGo, "description": "watch the inbox", "run_in_background": true})),
			says("The watcher runs."),
			reply(memCall("c4", `mem.Pop("the inbox is audited")`)),
			reply(memCall("c5", `mem.Next()`)),
		)
		w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
			if kind != sideAsks {
				return nil
			}
			return holdVerdicts(r, func(_ int, name string) (string, string, string) {
				if strings.Contains(name, "keep-working") {
					return "standing", "", standWhy
				}
				return "in progress", askWaitsOn(r, "in progress"), "it waits on the watcher"
			})
		}
		first := standOrder
		if !order {
			first = "how far are you?"
		}
		w.attend(func(s standSteps, f *front) {
			f.say(s.ctx, s.c, first)
			f.say(s.ctx, s.c, "fix the video player")
			f.say(s.ctx, s.c, "audit the inbox, and watch it")
			s.clk.add(10 * time.Minute)
			w.Write("go", "")
			s.until("the watcher's end woke the session", func() bool { return len(w.script.requests()) == 8 })
			s.settle("the turn of the watcher's end")
			has(t, "what the person was told", strings.Join(f.noticed(0), "\n"), "reached for other work in mem")
			s.rests(0, "", order, "after news that reached for other work")
		}, "-y")
	}
}

// A scheduled prompt goes in only while the session is idle, and a session
// under a standing order hardly is: one that has come due goes before the
// next turn of its own, and that follows on it.
func TestStandingOrderLetsAScheduledPromptGoFirst(t *testing.T) {
	w := standWorld(t,
		reply(call("c1", "CronCreate", map[string]any{"cron": "*/5 * * * *", "prompt": "look at the deploy", "recurring": true})),
		says("On it, and I look at the deploy every five minutes."),
		reply(memCall("c2", "mem.Show()")),
		says("The first item is done."),
		says("The deploy is fine."),
		reply(memCall("c3", `mem.Fact("second-done", "the second item is done")`)),
		says("The second item is done."),
	)
	w.stand(func(s standSteps, f *front) {
		s.goOn(4, "with the scheduled prompt not yet due")
		s.clk.add(5 * time.Minute)
		s.c.Away()
		s.until("the scheduled prompt went out", func() bool { return len(w.script.requests()) == 5 })
		s.settle("the scheduled prompt's turn")
		has(t, "the turn after the scheduled prompt came due", lastUser(t, w.script.requests()[4]), "look at the deploy")
		s.goOn(7, "after the scheduled prompt's turn")
	}, "-y")
}

// With the session's own work turned off, the person is told that the order
// cannot hold it, and how to turn it on: nothing goes on by itself.
func TestStandingOrderSaysWhenOwnWorkIsOff(t *testing.T) {
	w := standWorld(t, says("On it."))
	w.Settings(`{"options": {"awayAfter": 0}}`)
	f := w.stand(func(s standSteps, f *front) {
		if _, ok := s.c.AwayRest(); ok {
			t.Error("with the option off the session says that work of its own is to come")
		}
		s.goOn(1, "with the option off")
	})
	told := strings.Join(f.noticed(0), "\n")
	has(t, "what the person was told", told, standHeld, "work on its own is off here", "/away on")
	hasNot(t, "what the person was told", told, "goes on by itself, turn after turn")
}

// A standing order sends the model back at most once in a turn of gnosh's
// own, and not at all in a turn that did something and did not say that
// everything waits.
func TestStandingOrderSendsBackOnceAndOnlyAnIdleTurn(t *testing.T) {
	w := standWorld(t,
		says("On it."),
		// The session's own turn: a call, then words that end it.
		reply(memCall("c1", "mem.Show()")),
		says("The backlog's tests pass."),
		// The next: nothing, then nothing again after the send-back.
		says("AWAY_IDLE"),
		says("Still nothing.\n\nAWAY_IDLE"),
	)
	w.stand(func(s standSteps, f *front) {
		s.goOn(3, "the turn that worked, which ends as it would")
		s.goOn(5, "the idle one, which is sent back once")
	})
}
