package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// awayFront is a front end that runs steps, one after another, on the
// session it is given, and then quits.
type awayFront struct {
	steps func(ctx context.Context, c Controls) error
}

func (f *awayFront) Event(any) {}

func (f *awayFront) Run(ctx context.Context, c Controls) int {
	// (On a goroutine of their own: t.Fatal ends the one it is called on,
	// and the program would wait for its front end until the time ran out.)
	done, ok := make(chan struct{}), false
	go func() {
		defer close(done)
		ok = f.steps(ctx, c) == nil
	}()
	<-done
	if !ok {
		return 1
	}
	c.Quit("prompt_input_exit")
	return 0
}

// runAway runs an interactive session of w with the front end's steps, by
// the clock clk, which the steps move. change is what else the program is
// started with.
func runAway(t *testing.T, w *apptest.World, clk *clock, steps func(ctx context.Context, c Controls) error, change ...func(o *Options)) {
	t.Helper()
	awayRun(t, w, clk, steps, change...).wantCode(t, 0)
}

// awayRun is runAway for a session that may end as it likes.
func awayRun(t *testing.T, w *apptest.World, clk *clock, steps func(ctx context.Context, c Controls) error, change ...func(o *Options)) result {
	t.Helper()
	o := testOptions(w)
	o.StdinIsTerminal, o.StdoutIsTerminal = true, true
	o.Now = clk.Now
	o.Interactive = func(FrontendInfo) Frontend { return &awayFront{steps: steps} }
	for _, f := range change {
		f(&o)
	}
	return runWith(t, t.Context(), o)
}

// awaySteps are the moves of a test of the session's own work: what the
// person and the interface do, and how many requests the model has had.
type awaySteps struct {
	t   *testing.T
	w   *apptest.World
	clk *clock
	ctx context.Context
	c   Controls
}

// say sends a prompt of the person's and waits for its turn.
func (s awaySteps) say(text string) {
	s.t.Helper()
	if _, err := s.c.Submit(agent.Prompt{Text: text}); err != nil {
		s.t.Fatalf("the prompt %q: %v", text, err)
	}
	s.wait(fmt.Sprintf("the turn of %q", text))
}

// wait waits until the session has nothing in hand, and no prompt that a hook
// has still to let in.
func (s awaySteps) wait(when string) {
	s.t.Helper()
	for end := time.Now().Add(patience); len(s.c.Queued()) > 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if err := s.c.Wait(s.ctx); err != nil {
		s.t.Fatalf("%s: waiting: %v", when, err)
	}
}

// asked waits until the model has had its want-th request, that of what.
func (s awaySteps) asked(want int, what string) {
	s.t.Helper()
	for end := time.Now().Add(patience); len(s.w.Model.Requests()) < want; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("%s: the model has had %d requests, want %d", what, len(s.w.Model.Requests()), want)
		}
	}
}

// news tells the session something that wakes it, as source does.
func (s awaySteps) news(source, text string) error {
	return s.c.(*controls).cur().agent.Tell(agent.Note{Source: source, Text: text, Wake: true})
}

// turn has begin start a turn, an hour after what came before it, and waits
// for its end. want is how many requests the model has had by then.
func (s awaySteps) turn(what string, want int, begin func() error) {
	s.t.Helper()
	s.clk.add(time.Hour)
	if err := begin(); err != nil {
		s.t.Fatalf("%s: %v", what, err)
	}
	s.asked(want, what)
	s.wait(what)
	if got := len(s.w.Model.Requests()); got != want {
		s.t.Fatalf("%s: the model has had %d requests, want %d", what, got, want)
	}
}

// rests checks how much longer the session's own work rests, and for what.
func (s awaySteps) rests(want time.Duration, why, when string) {
	s.t.Helper()
	rest, ok := s.c.(SessionControls).AwayRest()
	if left := max(rest.Until.Sub(s.clk.Now()), 0); !ok || left != want || rest.Why != why || rest.AtOnce {
		s.t.Errorf("%s: the session's own work rests %v more for %q (any to come: %v, at once: %v), want %v for %q", when, left, rest.Why, ok, rest.AtOnce, want, why)
	}
}

// away lets after pass, has the interface say that the person is away, and
// waits for what that starts. want is how many requests the model has had
// by then, of everything.
func (s awaySteps) away(after time.Duration, want int, when string) {
	s.t.Helper()
	s.clk.add(after)
	had := len(s.w.Model.Requests())
	s.c.Away()
	if want > had {
		s.asked(want, when)
	} else {
		time.Sleep(150 * time.Millisecond)
	}
	s.wait(when)
	if got := len(s.w.Model.Requests()); got != want {
		s.t.Fatalf("%s: the model has had %d requests, want %d", when, got, want)
	}
}

// With the awayAfter option on, the interface's word that the person is
// away has the session send itself the next piece of work, hidden, in the
// conversation itself, so that the model has all of it and its server the
// conversation's cache. A reply that says nothing is worth doing rests the
// work: the next word that the person is away sends nothing. With the
// option off, the word does nothing.
func TestAwayWorksOnItsOwnAndRests(t *testing.T) {
	for _, on := range []bool{true, false} {
		clk := &clock{now: time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)}
		w := apptest.NewWorld(t,
			apptest.Reply{Text: "The flaky test races on the cache."},
			apptest.Reply{Text: "I wrote a test that shows the race.\n\nAWAY_IDLE"},
		)
		if on {
			w.Settings(`{"options": {"awayAfter": 60}}`)
		}
		runAway(t, w, clk, func(ctx context.Context, c Controls) error {
			if c.Info().AwayAfter != map[bool]time.Duration{true: time.Minute, false: 0}[on] {
				t.Errorf("on %v: the interface is told to wait %v", on, c.Info().AwayAfter)
			}
			s := awaySteps{t, w, clk, ctx, c}
			s.say("look into the flaky test")
			if !on {
				s.away(time.Hour, 1, "with the option off")
				return nil
			}
			s.away(6*time.Minute, 2, "six minutes after the person's turn")
			// The work rests now: this sends nothing.
			s.away(time.Minute, 2, "a minute after a turn that found nothing more to do")
			return nil
		})
		reqs := w.Model.Requests()
		if !on {
			if len(reqs) != 1 {
				t.Errorf("with the option off, %d requests, want the person's turn alone", len(reqs))
			}
			continue
		}
		if len(reqs) != 2 {
			t.Fatalf("%d requests, want the person's turn and one turn on its own", len(reqs))
		}
		// The same conversation: the person's prompt and the answer are in
		// it, and the hidden prompt after them.
		has(t, "the request of the turn on its own", string(reqs[1].Body), "look into the flaky test", "The flaky test races on the cache.", "The user is away, and the time is theirs", "AWAY_IDLE")
		// What the hidden prompt asks for: work in long stretches, other
		// work while something is waited for, the work where the person's
		// instructions put it, nothing that reaches other people, and the
		// person's prompt first. Until 8 December 2026 it said "Do only
		// what stays on this machine", which a session that builds and
		// tests on another machine read as: build and test here.
		has(t, "the hidden prompt", string(reqs[1].Body),
			"use it in long stretches, not one small step at a time",
			"keep going until the work is done, waits on the user, or nothing can move",
			"Waiting is not work",
			"builds and tests that have a machine of their own run there, not here",
			"Do nothing that reaches other people or cannot be undone",
			"The user's next prompt stops you and comes first")
		if strings.Contains(string(reqs[1].Body), "stays on this machine") {
			t.Errorf("the hidden prompt still tells the session to do only what stays on this machine")
		}
		data, _ := os.ReadFile(w.Sessions()[0])
		has(t, "the session's file", string(data), `"hidden":true,"own":true,"src":"away"`)
	}
}

// The person's own prompt leaves the next word to them. After its turn the
// session does not work on its own until five minutes have gone by, though
// the interface says each minute that they are away: who has just spoken
// is at the keyboard, reading the answer (Jae, 6 December 2026: "you
// responded and within a minute i think, mem.Show()... should wait at
// least 3 minutes ... before doing anything"; 8 December: "i asked it a
// question or something and instead of waiting for me to prompt again it
// started doing work. it shouldn't do that as much"). Until then a minute
// without a key after an answer set it to work.
func TestAwayLeavesTheNextWordToThePerson(t *testing.T) {
	clk := &clock{now: time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)}
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "Round five failed on the second gate."},
		apptest.Reply{Text: "I looked into the second gate."},
		apptest.Reply{Text: "The first gate passed because its input was small."},
		apptest.Reply{Text: "I wrote the second gate's failing case down."},
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		s := awaySteps{t, w, clk, ctx, c}
		s.say("how did round five go?")
		for minute := 1; minute <= 4; minute++ {
			s.away(time.Minute, 1, "within five minutes of the person's question")
		}
		s.away(2*time.Minute, 2, "six minutes after the person's question")
		// They are back: the count begins anew at the end of their turn.
		clk.add(30 * time.Second)
		s.say("and why did the first gate pass?")
		s.away(4*time.Minute, 3, "four minutes after the person's second question")
		s.away(2*time.Minute, 4, "six minutes after it")
		return nil
	})
}

// A session that finds nothing worth doing is asked again once its rest is
// over, and rests longer each time in a row, on the pace check's clock:
// 5, 15, 25 … minutes at a minute's wait (spec/DECISIONS.md item 438;
// until 13 December 2026 the rest doubled). A turn of its own that
// did something ends the row, and so does news of gnosh's own, such as a
// command in the background that has ended: there is something new to go
// on (Jae, 8 December 2026, of a session that waited hours for such a
// command: "it was just waiting on something and not using time wisely").
// A turn of its own that called no tool rests the work as one that said
// nothing was worth doing: it did nothing, whatever it wrote, and is not
// sent again a minute later.
func TestAwayRestsLongerEachTimeNothingIsWorthDoing(t *testing.T) {
	clk := &clock{now: time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)}
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "The build runs in the background."},
		apptest.Reply{Text: "AWAY_IDLE"},
		apptest.Reply{Text: "The build still runs.\n\nAWAY_IDLE"},
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Read", Args: `{"file_path":"notes.txt"}`}}},
		apptest.Reply{Text: "I read the notes for the release while it runs."},
		apptest.Reply{Text: "The build still runs."},
		apptest.Reply{Text: "The build passed."},
		apptest.Reply{Text: "I tagged nothing: that is the user's to do.\n\nAWAY_IDLE"},
	)
	w.Write("notes.txt", "the release notes\n")
	w.Settings(`{"options": {"awayAfter": 60}}`)
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		s := awaySteps{t, w, clk, ctx, c}
		s.say("build it in the background")
		s.away(6*time.Minute, 2, "the first turn of its own, which finds nothing to do")
		s.away(4*time.Minute, 2, "four minutes into the first rest")
		s.away(2*time.Minute, 3, "after the first rest, five minutes")
		s.away(14*time.Minute, 3, "fourteen minutes into the second rest")
		s.away(2*time.Minute, 5, "after the second rest, fifteen minutes: this turn reads a file")
		s.away(time.Minute, 6, "a minute after a turn that did something: this one only talks")
		s.away(4*time.Minute, 6, "four minutes into the rest after a turn that called no tool")
		// News of gnosh's own ends the rest.
		if _, err := c.Submit(agent.Prompt{Text: "A background command has ended: make build. It finished with exit code 0.", Hidden: true, Own: true, Source: "background"}); err != nil {
			return err
		}
		if err := c.Wait(ctx); err != nil {
			return err
		}
		s.away(time.Minute, 8, "a minute after the news that the command has ended")
		return nil
	})
}

// The person's next prompt stops a turn the session started on its own at
// once, and goes out next: it does not wait for that turn to end (Jae, 26
// November 2026: "such that it doesn't affect my UX in terms of
// responsiveness").
func TestAwayTurnGivesWayToThePerson(t *testing.T) {
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	arrived := make(chan struct{}, 1)
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "Looked."},
		apptest.Reply{Text: "Working on the next step", Hold: hold, Arrived: func() { arrived <- struct{}{} }},
		apptest.Reply{Text: "I found the race."},
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	var took time.Duration
	clk := &clock{now: time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)}
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		if _, err := c.Submit(agent.Prompt{Text: "look into the flaky test"}); err != nil {
			return err
		}
		if err := c.Wait(ctx); err != nil {
			return err
		}
		clk.add(6 * time.Minute)
		c.Away()
		select {
		case <-arrived:
		case <-time.After(10 * time.Second):
			t.Fatal("the turn on its own never asked the model")
		}
		start := time.Now()
		if _, err := c.Submit(agent.Prompt{Text: "what did you find?"}); err != nil {
			return err
		}
		err := c.Wait(ctx)
		took = time.Since(start)
		return err
	})
	if took > 5*time.Second {
		t.Errorf("the person's prompt was answered %v after it was sent: it waited for the turn on its own", took)
	}
	reqs := w.Model.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want the person's turn, the turn on its own, and the person's next", len(reqs))
	}
	has(t, "the person's next request", string(reqs[2].Body), "what did you find?")
	if !strings.Contains(string(reqs[2].Body), "The user is away, and the time is theirs") {
		t.Errorf("the person's next request does not hold the stopped turn's prompt: the conversation lost it")
	}
}

// The session says until when its own work rests (AwayRest), so that the
// interface can tell the person when an idle session goes on, and call Away
// then: five minutes after it opened and after a turn of theirs, and longer
// after each of its own in a row that found nothing worth doing. It has none
// to come in plan mode, or with the option off.
func TestAwayRestSaysWhenTheSessionGoesOn(t *testing.T) {
	clk := &clock{now: time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)}
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "Not yet: the registry has not picked it up."},
		apptest.Reply{Text: "AWAY_IDLE"},
		apptest.Reply{Text: "AWAY_IDLE"},
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		s := awaySteps{t, w, clk, ctx, c}
		s.rests(5*time.Minute, "your turn", "before anything was said")
		clk.add(2 * time.Minute)
		s.say("is the domain live yet?")
		s.rests(5*time.Minute, "your turn", "after a turn of the person's")
		s.away(5*time.Minute, 2, "as that rest is over, to the minute")
		s.rests(5*time.Minute, "found nothing to do", "after a turn of its own that found nothing")
		s.away(5*time.Minute, 3, "as that rest is over")
		s.rests(15*time.Minute, "found nothing to do", "after the second in a row")

		if err := c.SetMode("plan"); err != nil {
			t.Fatal(err)
		}
		if _, ok := c.(SessionControls).AwayRest(); ok {
			t.Error("in plan mode the session says that its own work is to come")
		}
		return nil
	})

	off := apptest.NewWorld(t)
	runAway(t, off, clk, func(_ context.Context, c Controls) error {
		if _, ok := c.(SessionControls).AwayRest(); ok {
			t.Error("with the option off the session says that its own work is to come")
		}
		return nil
	})
}

// A session just opened leaves the next word to the person, as a turn of
// theirs does: who opens a conversation is there, and is not to be met by
// work that begins before they have typed (Jae, 27 December 2026: "/away
// always on working kicks in too early"; spec/DECISIONS.md item 513). One that
// gnosh started again in, for an update, goes on with the work it was at by
// itself, if it was.
func TestAwayLeavesAnOpenedSessionToThePerson(t *testing.T) {
	clk := &clock{now: time.Date(2026, 12, 27, 16, 0, 0, 0, time.Local)}
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	arrived := make(chan struct{}, 1)
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "The flaky test races on the cache."},
		apptest.Reply{Text: "I looked at the cache's lock."},
		apptest.Reply{Text: "Now the lock's tests", Hold: hold, Arrived: func() { arrived <- struct{}{} }},
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	opened := func(when string, want time.Duration, steps func(s awaySteps), change ...func(o *Options)) {
		t.Helper()
		runAway(t, w, clk, func(ctx context.Context, c Controls) error {
			s, why := awaySteps{t, w, clk, ctx, c}, ""
			if want > 0 {
				why = "your turn"
			}
			s.rests(want, why, when)
			if steps != nil {
				steps(s)
			}
			return nil
		}, change...)
	}
	again := func(o *Options) { o.Args = append(o.Args, "--continue") }
	restarted := func(o *Options) {
		again(o)
		o.Environ = append(o.Environ, RestartedEnv+"=1")
	}
	order := func(o *Options) { o.Features = append(o.Features, orderFeature(false)) }

	opened("a new session", 5*time.Minute, func(s awaySteps) {
		s.away(4*time.Minute, 0, "four minutes after it opened")
		s.say("look into the flaky test")
	})
	opened("opened again", 5*time.Minute, nil, again)
	opened("opened again under a standing order", 3*time.Minute, nil, again, order)
	opened("started again after a turn of the person's", 5*time.Minute, func(s awaySteps) {
		s.away(5*time.Minute, 2, "as that rest is over")
	}, restarted)
	opened("opened again after a turn of its own", 5*time.Minute, nil, again)
	opened("started again after a turn of its own", 0, func(s awaySteps) {
		clk.add(time.Minute)
		s.c.Away()
		select {
		case <-arrived:
		case <-time.After(10 * time.Second):
			t.Error("the turn on its own never asked the model")
		}
		s.c.Interrupt()
		if err := s.c.Wait(s.ctx); err != nil {
			t.Errorf("waiting for the stopped turn: %v", err)
		}
	}, restarted)
	opened("started again after a turn of its own that the person stopped", 5*time.Minute, nil, restarted)
}

// The session's work follows a session through gnosh's own restart for an
// update: work it was at goes on, also when the last turn of it was nudged or
// took news in, and when a tool ended the turn of news after it as it meant to
// or since it reached for other work. Work that was cut short does not, and
// neither does work the person takes the conversation back to, in a gnosh that
// has started again.
func TestAwayAfterGnoshStartedAgain(t *testing.T) {
	clk := &clock{now: time.Date(2026, 12, 27, 16, 0, 0, 0, time.Local)}
	read := apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Read", Args: `{"file_path":"notes.txt"}`}}}
	hold, held := make(chan struct{}), read
	held.Hold = hold
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "The flaky test races on the cache."},
		held, apptest.Reply{}, apptest.Reply{Text: "The notes name the lock, and the build passed."},
		apptest.Reply{Calls: []apptest.Call{findCall("c2", false)}}, apptest.Reply{Calls: []apptest.Call{findCall("c3", true)}},
		apptest.Reply{Text: "The docs are fine."},
		read,
	)
	w.Write("notes.txt", "the cache's lock\n")
	w.Settings(`{"options": {"awayAfter": 60}}`)
	w.Hook("PostToolUse", "Read", w.Script(w.Home+"/hooks/halt.sh", `cat > /dev/null; [ ! -e '`+w.Path("halt")+`' ] || echo '{"continue": false, "stopReason": "enough for today"}'`))
	restarted := func(o *Options) {
		o.Args = append(o.Args, "--continue")
		o.Environ = append(o.Environ, RestartedEnv+"=1")
	}

	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		s := awaySteps{t, w, clk, ctx, c}
		s.say("look into the flaky test")
		clk.add(5 * time.Minute)
		c.Away()
		s.asked(2, "the turn of its own")
		if err := s.news(SourceTaskNotification, "A background command has ended: make build."); err != nil {
			return err
		}
		if err := s.news("channel", "The deploy has ended."); err != nil {
			return err
		}
		close(hold)
		s.wait("the turn of its own")
		if reqs := w.Model.Requests(); len(reqs) != 4 || !strings.Contains(string(reqs[2].Body), "make build") || !strings.Contains(string(reqs[2].Body), "The deploy has ended.") {
			t.Errorf("the turn of its own did not take the news in: %d requests", len(reqs))
		}
		for i, what := range []string{"news that reaches for other work", "news whose work is closed"} {
			s.turn(what, 5+i, func() error { return s.news(SourceTaskNotification, "A background command has ended: make docs.") })
			s.rests(0, "", "after "+what)
		}
		return nil
	}, withEnder)
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		s, more := awaySteps{t, w, clk, ctx, c}, c.(SessionControls)
		s.rests(0, "", "started again at its own work")
		s.say("are the docs fine?")
		points := more.RewindPoints()
		if _, err := more.Rewind(ctx, points[len(points)-1].ID); err != nil {
			return err
		}
		s.rests(5*time.Minute, "your turn", "taken back to its own work by the person")
		w.Write("halt", "")
		s.away(5*time.Minute, 8, "as that rest is over")
		return nil
	}, restarted, withEnder)
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		awaySteps{t, w, clk, ctx, c}.rests(5*time.Minute, "your turn", "started again after work of its own that a hook cut short")
		return nil
	}, restarted, withEnder)
}

// enderTool ends the turn, as mem does that of news: what it was called for is
// left to a later turn (agent.MetaLater), or done (agent.MetaPlanned) when it
// is called with far.
type enderTool struct{ findTool }

func (enderTool) Run(_ context.Context, call core.ToolCall, _ *core.ToolEnv) (core.ToolResult, error) {
	res, how := core.TextResult("The turn ends here."), agent.MetaLater
	if strings.Contains(string(call.Input), "true") {
		how = agent.MetaPlanned
	}
	res.Meta = map[string]any{agent.MetaHalt: "its work is another's, or done", how: true}
	return res, nil
}

// withEnder gives a session the tool.
func withEnder(o *Options) {
	o.Features = append(o.Features, Feature{Name: "ender", Tools: []ToolName{{Name: "Find", Quiet: true}},
		Session: func(context.Context, *Session) (*Contribution, error) {
			return &Contribution{Tools: []core.Tool{enderTool{}}}, nil
		}})
}

// The model starts gnosh again in the middle of a task (Restart, a move into
// a work tree) and goes on with it by itself. A task of the person's is
// theirs still: the answer comes, and the next word is left to them. The
// session's own work goes on.
func TestAwayAfterTheModelStartedGnoshAgain(t *testing.T) {
	clk := &clock{now: time.Date(2026, 12, 27, 16, 0, 0, 0, time.Local)}
	restart := apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Restart", Args: `{"reason":"a new build"}`}}}
	report, left := make(chan struct{}), make(chan struct{})
	w := apptest.NewWorld(t,
		restart, apptest.Reply{Text: "Here is the report.", Hold: report},
		apptest.Reply{Text: "I go on with the rest."},
		restart, apptest.Reply{Text: "The next item is done."},
		apptest.Reply{Text: "I leave the work tree."}, apptest.Reply{Text: "The work tree is left.", Hold: left},
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	var args, env []string
	relaunch := func(o *Options) {
		o.Args = append(o.Args, "-y")
		o.Relaunch = func(a, e []string) error {
			args, env = a, e
			return os.ErrPermission
		}
	}
	again := func(o *Options) {
		relaunch(o)
		o.Args, o.Environ = args, env
	}

	// (The first two end in a restart, which goes nowhere here: code 1.)
	awayRun(t, w, clk, func(ctx context.Context, c Controls) error {
		awaySteps{t, w, clk, ctx, c}.say("restart yourself, then write me the report")
		return nil
	}, relaunch).wantCode(t, 1)
	awayRun(t, w, clk, func(ctx context.Context, c Controls) error {
		s := awaySteps{t, w, clk, ctx, c}
		s.asked(2, "the turn that goes on after the restart")
		clk.add(10 * time.Minute)
		close(report)
		s.wait("the turn that goes on after the restart")
		s.rests(5*time.Minute, "your turn", "after the report they asked for")
		s.say("go on with the rest, and restart yourself when you need to")
		s.away(5*time.Minute, 4, "as that rest is over")
		return nil
	}, again).wantCode(t, 1)
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		s := awaySteps{t, w, clk, ctx, c}
		s.asked(5, "the turn that goes on after its own restart")
		s.wait("the turn that goes on after its own restart")
		s.rests(0, "", "after a restart in its own work")
		return nil
	}, again)
	update := func(o *Options) {
		o.Args = append(o.Args, "--continue")
		o.Environ = append(o.Environ, RestartedEnv+"=1")
	}
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		s := awaySteps{t, w, clk, ctx, c}
		s.rests(0, "", "started again for an update after that")
		s.say("leave the work tree")
		return nil
	}, update)
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		s := awaySteps{t, w, clk, ctx, c}
		s.asked(7, "the turn that goes on after the move")
		clk.add(10 * time.Minute)
		close(left)
		s.wait("the turn that goes on after the move")
		s.rests(5*time.Minute, "your turn", "after the move they asked for")
		return nil
	}, update, func(o *Options) {
		o.Environ = append(o.Environ, TreeMoveEnv+`={"left":"/x/tree","name":"tree","branch":"tree"}`)
	})
}

// A turn that a command of the person's began leaves the next word to them as
// a prompt they typed does: a /command that asks the model for something,
// what a !command printed, the first run of a /loop. News does not: of
// something in the background, or a channel's, which names nothing that it
// came of.
func TestAwayLeavesTheNextWordAfterACommandOfTheirs(t *testing.T) {
	clk := &clock{now: time.Date(2026, 12, 27, 16, 0, 0, 0, time.Local)}
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "The project has no instructions yet."},
		apptest.Reply{Text: "It says three tests failed."},
		apptest.Reply{Text: "The build passed."},
		apptest.Reply{Text: "The deploy is up."},
		apptest.Reply{Text: "The build is green so far."},
		apptest.Reply{Text: "It has none still."},
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	command := func(s awaySteps, line string) func() error {
		return func() error {
			_, err := s.c.(SessionControls).Command(s.ctx, line)
			return err
		}
	}
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		s := awaySteps{t, w, clk, ctx, c}
		s.turn("a command that asks the model", 1, command(s, "/init"))
		s.rests(5*time.Minute, "your turn", "after a command that asks the model")
		s.turn("a !command", 2, func() error { return c.(SessionControls).Shell("echo 3 failed") })
		s.rests(5*time.Minute, "your turn", "after a !command")
		s.turn("the news of a command that ended", 3, func() error { return s.news(SourceTaskNotification, "A background command has ended: make build.") })
		s.rests(0, "", "after the news of a command that ended")
		s.turn("a channel's event", 4, func() error { return s.news("channel", "The deploy has ended.") })
		s.rests(0, "", "after a channel's event")
		s.turn("the first run of a /loop", 5, command(s, "/loop 30m check the build"))
		s.rests(5*time.Minute, "your turn", "after the first run of a /loop")
		return nil
	})
	// A command they gave after a standing order, whose turn took it in: what
	// it asked for is theirs to read.
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		s := awaySteps{t, w, clk, ctx, c}
		s.turn("a command after the order", 6, command(s, "/init"))
		s.rests(3*time.Minute, "your turn", "after a command that followed the order")
		return nil
	}, func(o *Options) { o.Features = append(o.Features, orderFeature(true)) })
}

// Which prompts gnosh wrote itself, as the work going on. A hidden prompt the
// person caused is none.
func TestWhichPromptsAreOwnWork(t *testing.T) {
	for _, c := range []struct {
		p    agent.Prompt
		want bool
	}{
		{agent.Prompt{Hidden: true, Own: true, Source: SourceAway}, true},
		{agent.Prompt{Hidden: true, Source: SourceTaskNotification, Trigger: "bg37"}, true},
		{agent.Prompt{Hidden: true, Source: "monitor", Trigger: "bg4"}, true},
		{agent.Prompt{Source: "cron"}, true},
		{agent.Prompt{Hidden: true, Own: true, Source: "loop"}, true},
		// (The first run of a /loop is the person's own command.)
		{agent.Prompt{Source: "loop"}, false},
		{agent.Prompt{Hidden: true, Source: "shell"}, false},
		{agent.Prompt{Hidden: true, Source: "skill"}, false},
		{agent.Prompt{Hidden: true, Source: "mcp-prompt"}, false},
		{agent.Prompt{Text: "typed"}, false},
	} {
		if got := OwnWork(c.p); got != c.want {
			t.Errorf("OwnWork(%+v) = %v, want %v", c.p, got, c.want)
		}
	}
}

// A turn of news that the person stopped, or that was cut short, in a
// sub-agent of its too, leaves the next word to them as one of theirs does,
// order or none, whatever rested the work before: they are there, and want it
// quiet. One of the session's own rests it for five of the option's waits as
// it is set, and for no less than theirs, and news takes nothing of that,
// however it ends.
func TestAwayRestsAfterATurnThatWasStopped(t *testing.T) {
	const build, deploy = "A background command has ended: make build.", "A background command has ended: make deploy."
	for _, order := range []bool{false, true} {
		clk := &clock{now: time.Date(2026, 12, 27, 16, 0, 0, 0, time.Local)}
		hold := make(chan struct{})
		t.Cleanup(func() { close(hold) })
		held := apptest.Reply{Text: "The build passed, so I", Hold: hold}
		read := apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Read", Args: `{"file_path":"notes.txt"}`}}}
		sub := apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "read", "prompt": "Read notes.txt."}`}}}
		w := apptest.NewWorld(t)
		w.Write("notes.txt", "the cache's lock\n")
		w.Settings(`{"options": {"awayAfter": 120}}`)
		w.Hook("PostToolUse", "Read", w.Script(w.Home+"/hooks/halt.sh", `cat > /dev/null; echo '{"continue": false, "stopReason": "enough for today"}'`))
		runAway(t, w, clk, func(ctx context.Context, c Controls) error {
			s := awaySteps{t, w, clk, ctx, c}
			replies := func(r ...apptest.Reply) (asked int) {
				w.Model.Add(r...)
				return len(w.Model.Requests()) + len(r)
			}
			news := func(text string) func() error {
				return func() error { return s.news(SourceTaskNotification, text) }
			}
			stopped := func(what string, begin func() error) {
				t.Helper()
				asked := replies(held)
				if err := begin(); err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				s.asked(asked, what)
				c.Interrupt()
				s.wait(what)
			}

			replies(apptest.Reply{Text: "The flaky test races on the cache."})
			s.say("look into the flaky test")
			if !order {
				s.away(5*time.Minute, replies(apptest.Reply{Text: "AWAY_IDLE"}), "a turn of its own that finds nothing")
				s.away(10*time.Minute, replies(apptest.Reply{Text: "AWAY_IDLE"}), "another")
				s.rests(30*time.Minute, "found nothing to do", "after two turns of its own that found nothing")
			}
			stopped("news", news(build))
			s.rests(5*time.Minute, "you stopped it", "after news that the person stopped")
			s.turn("news that a hook cuts short", replies(read), news(deploy))
			s.rests(5*time.Minute, "the last turn was cut short", "after news that a hook cut short")
			s.turn("news whose sub-agent a hook cuts short", replies(sub, read), news(deploy))
			s.rests(5*time.Minute, "the last turn was cut short", "after news whose sub-agent a hook cut short")

			stopped("a turn of its own", func() error {
				clk.add(5 * time.Minute)
				c.Away()
				return nil
			})
			s.rests(10*time.Minute, "you stopped it", "after a turn of its own that the person stopped")
			clk.add(time.Minute)
			asked := replies(apptest.Reply{Text: "The build passed."})
			if err := s.news(SourceTaskNotification, build); err != nil {
				return err
			}
			s.asked(asked, "news in that rest")
			s.wait("news in that rest")
			s.rests(9*time.Minute, "you stopped it", "after news in that rest")
			stopped("more news", news(deploy))
			s.rests(9*time.Minute, "you stopped it", "after news in that rest that the person stopped")
			asked = replies(read)
			if err := s.news(SourceTaskNotification, build); err != nil {
				return err
			}
			s.asked(asked, "news in that rest that a hook cuts short")
			s.wait("news in that rest that a hook cuts short")
			s.rests(9*time.Minute, "you stopped it", "after news in that rest that a hook cut short")
			for _, o := range []struct {
				after string
				left  time.Duration
			}{{"240", 19 * time.Minute}, {"30", 4 * time.Minute}, {"120", 9 * time.Minute}} {
				if _, err := c.(SessionControls).Command(ctx, "/away "+o.after); err != nil {
					return err
				}
				s.rests(o.left, "you stopped it", "with /away "+o.after+" in that rest")
			}
			clk.add(5 * time.Minute)
			stopped("news late in that rest", news(build))
			s.rests(5*time.Minute, "you stopped it", "after news late in that rest that the person stopped")
			s.away(5*time.Minute, replies(read), "as that rest is over")
			s.rests(10*time.Minute, "the last turn was cut short", "after a turn of its own that a hook cut short")
			stopped("a command of theirs", func() error {
				_, err := c.(SessionControls).Command(ctx, "/init")
				return err
			})
			s.rests(5*time.Minute, "you stopped it", "after a command of theirs in that rest, which they stopped")
			return nil
		}, func(o *Options) {
			if order {
				o.Features = append(o.Features, orderFeature(false))
			}
		})
	}
}

// A prompt that a hook refuses starts no turn: it leaves the next word to the
// person from when they sent it, also when it stopped a turn of the session's
// own, and the turn after it is the session's own, which under a standing
// order the next one follows at once.
func TestAwayAfterAPromptThatAHookRefused(t *testing.T) {
	clk := &clock{now: time.Date(2026, 12, 27, 16, 0, 0, 0, time.Local)}
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "The flaky test races on the cache."},
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Read", Args: `{"file_path":"notes.txt"}`}}},
		apptest.Reply{Text: "The notes name the lock."},
		apptest.Reply{Text: "The lock is held too long, so", Hold: hold},
	)
	w.Write("notes.txt", "the cache's lock\n")
	w.Settings(`{"options": {"awayAfter": 60}}`)
	w.Hook("UserPromptSubmit", "", w.Script(w.Home+"/hooks/refuse.sh", `if grep -q "the password is"; then echo "no secrets here" >&2; exit 2; fi`))
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		s := awaySteps{t, w, clk, ctx, c}
		s.say("look into the flaky test")
		clk.add(time.Hour)
		s.say("the password is swordfish")
		s.rests(3*time.Minute, "your turn", "after a prompt that a hook refused")
		s.away(3*time.Minute, 3, "as that rest is over")
		c.Away()
		s.asked(4, "as the turn of its own ends")
		s.say("the password is swordfish")
		s.rests(3*time.Minute, "your turn", "after such a prompt that stopped a turn of its own")
		return nil
	}, func(o *Options) { o.Features = append(o.Features, orderFeature(false)) })
}

// orderFeature holds a standing order of the person's (keep working, do not
// stop), as mem does once the check of their messages has found one, and a
// message of theirs that is open still. last says the last they typed is the
// order, and not that message.
func orderFeature(last bool) Feature {
	return Feature{Name: "order", Session: func(context.Context, *Session) (*Contribution, error) {
		return &Contribution{AwayAsks: func() []prompt.Ask {
			return []prompt.Ask{
				{Name: "keep-working", Words: "keep working and don't stop", Standing: true, LastWord: last},
				{Name: "mend-import", Words: "mend the import", LastWord: !last},
			}
		}}, nil
	}}
}

// A prompt of the session's own that never came to a turn (refused, or taken
// back before it went out) is no reason to send the next at once: under a
// standing order that would go round as fast as the interface asks. One that
// the person stopped before it went out rests the work as stopping the turn
// does.
func TestAwayPromptThatNeverRanRestsTheWork(t *testing.T) {
	clk := &clock{now: time.Date(2026, 12, 21, 19, 0, 0, 0, time.Local)}
	w := apptest.NewWorld(t, apptest.Reply{Text: "Nothing is open.\n\nAWAY_IDLE"})
	w.Settings(`{"options": {"awayAfter": 180}}`)
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		l := c.(*controls).cur()
		l.away.mu.Lock()
		l.away.id = "never-ran"
		l.away.mu.Unlock()
		s := awaySteps{t, w, clk, ctx, c}
		s.away(3*time.Minute, 0, "after a prompt that never ran")
		s.rests(time.Minute, "the last turn failed", "after a prompt that never ran")
		s.away(time.Minute, 1, "a minute later")
		l.away.mu.Lock()
		l.away.id = "never-ran-either"
		l.away.mu.Unlock()
		c.Interrupt()
		s.rests(15*time.Minute, "you stopped it", "after a prompt that was stopped before it ran")
		return nil
	}, func(o *Options) { o.Features = append(o.Features, orderFeature(false)) })
}

// A prompt of the person's stops the turn the session is in on its own, and
// under a standing order one is nearly always under way: the command it waits
// on goes to the background first and runs on, and the model is told where,
// or a long build would die of the first question they ask. Without such an
// order the command stops with the turn.
func TestStandingOrderKeepsACommandRunningThroughAPrompt(t *testing.T) {
	for _, order := range []bool{true, false} {
		clk := &clock{now: time.Date(2026, 12, 21, 19, 0, 0, 0, time.Local)}
		w := apptest.NewWorld(t)
		w.Model.Respond(func(_ int, r apptest.Request) *apptest.Reply {
			msgs := r.Messages()
			last := msgs[len(msgs)-1]
			switch text := apptest.Text(last); {
			case last["role"] == "tool":
				return &apptest.Reply{Text: "The command is dealt with."}
			case strings.Contains(text, "how far are you?"):
				return &apptest.Reply{Text: "It builds."}
			case strings.Contains(text, "AWAY_IDLE"):
				return &apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"touch begun; until [ -e go ]; do sleep 0.05; done; touch built","description":"build it"}`}}}
			}
			return &apptest.Reply{Text: "Noted."}
		})
		w.Settings(`{"options": {"awayAfter": 180}}`)
		o := testOptions(w, "-y")
		o.StdinIsTerminal, o.StdoutIsTerminal = true, true
		o.Now = clk.Now
		if order {
			o.Features = append(o.Features, orderFeature(false))
		}
		is := func(name string, within time.Duration) bool {
			for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				if _, err := os.Stat(w.Path(name)); err == nil {
					return true
				}
			}
			return false
		}
		var answered time.Duration
		o.Interactive = func(FrontendInfo) Frontend {
			return &awayFront{steps: func(ctx context.Context, c Controls) error {
				s := awaySteps{t, w, clk, ctx, c}
				s.say("build it, and keep going")
				clk.add(6 * time.Minute)
				c.Away()
				if !is("begun", 10*time.Second) {
					t.Fatalf("with a standing order %v: the session's own turn never ran its command", order)
				}
				start := time.Now()
				s.say("how far are you?")
				answered = time.Since(start)
				w.Write("go", "")
				if got := is("built", map[bool]time.Duration{true: 10 * time.Second, false: time.Second / 2}[order]); got != order {
					t.Errorf("with a standing order %v: the command ran on through the person's prompt: %v", order, got)
				}
				return c.Wait(ctx)
			}}
		}
		runWith(t, t.Context(), o).wantCode(t, 0)

		if answered > 5*time.Second {
			t.Errorf("with a standing order %v: the person's prompt was answered %v after it was sent", order, answered)
		}
		said, told := "interrupted after", ""
		if order {
			said = "moved to the background as"
		}
		for _, r := range w.Model.Requests() {
			if !strings.Contains(lastUser(t, r), "how far are you?") {
				continue
			}
			for _, m := range r.Messages() {
				if m["role"] == "tool" {
					told += apptest.Text(m) + "\n"
				}
			}
			break
		}
		has(t, "what the model was told of its command", told, said)
	}
}

// As the turn in which the person gave a standing order ends the next is
// already coming, so no model is asked for the prompt they would likely send
// next: the session's own request would stop it half asked, and a model
// server of one's own would have read it for nothing. A later turn of theirs
// leaves them the next word, and so the guess at it.
func TestNoSuggestionWhileAStandingOrderGoesOn(t *testing.T) {
	for _, given := range []bool{false, true} {
		w := apptest.NewWorld(t, apptest.Reply{Text: "The tests pass."}, apptest.Reply{Text: "Commit the fix"})
		w.Settings(`{"options": {"promptSuggestionEnabled": true, "awayAfter": 180}}`)
		front := &suggestFront{prompt: "run the tests", shows: true, wait: 300 * time.Millisecond, in: make(chan string, 1)}
		o := testOptions(w)
		o.Features = append(o.Features, orderFeature(given))
		if !given {
			front.wait = 20 * time.Second
		}
		o.StdinIsTerminal, o.StdoutIsTerminal = true, true
		o.Interactive = func(FrontendInfo) Frontend { return front }
		runWith(t, t.Context(), o).wantCode(t, 0)
		if n, want := len(w.Model.Requests()), map[bool]int{false: 2, true: 1}[given]; n != want {
			t.Errorf("with the standing order given in that turn %v: %d requests, want %d", given, n, want)
		}
	}
}
