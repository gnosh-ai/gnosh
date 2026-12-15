package app

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// awayFront is a front end that runs steps, one after another, on the
// session it is given, and then quits.
type awayFront struct {
	steps func(ctx context.Context, c Controls) error
}

func (f *awayFront) Event(any) {}

func (f *awayFront) Run(ctx context.Context, c Controls) int {
	if err := f.steps(ctx, c); err != nil {
		return 1
	}
	c.Quit("prompt_input_exit")
	return 0
}

// runAway runs an interactive session of w with the front end's steps, by
// the clock clk, which the steps move.
func runAway(t *testing.T, w *apptest.World, clk *clock, steps func(ctx context.Context, c Controls) error) {
	t.Helper()
	o := testOptions(w)
	o.StdinIsTerminal, o.StdoutIsTerminal = true, true
	o.Now = clk.Now
	o.Interactive = func(FrontendInfo) Frontend { return &awayFront{steps: steps} }
	runWith(t, t.Context(), o).wantCode(t, 0)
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
	if err := s.c.Wait(s.ctx); err != nil {
		s.t.Fatalf("waiting for the turn of %q: %v", text, err)
	}
}

// away lets after pass, has the interface say that the person is away, and
// waits for what that starts. want is how many requests the model has had
// by then, of everything.
func (s awaySteps) away(after time.Duration, want int, when string) {
	s.t.Helper()
	s.clk.add(after)
	s.c.Away()
	time.Sleep(150 * time.Millisecond)
	if err := s.c.Wait(s.ctx); err != nil {
		s.t.Fatalf("%s: waiting: %v", when, err)
	}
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
		has(t, "the session's file", string(data), `"hidden":true,"src":"away"`)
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
// then: five minutes after a turn of theirs, longer after each of its own
// in a row that found nothing worth doing, and at once when nothing holds it
// back. It has none to come in plan mode, or with the option off.
func TestAwayRestSaysWhenTheSessionGoesOn(t *testing.T) {
	clk := &clock{now: time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)}
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "Not yet: the registry has not picked it up."},
		apptest.Reply{Text: "AWAY_IDLE"},
		apptest.Reply{Text: "AWAY_IDLE"},
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	runAway(t, w, clk, func(ctx context.Context, c Controls) error {
		more := c.(SessionControls)
		rests := func(want time.Duration, when string) {
			t.Helper()
			until, ok := more.AwayRest()
			if left := max(until.Sub(clk.Now()), 0); !ok || left != want {
				t.Errorf("%s: the session's own work rests %v more (any to come: %v), want %v", when, left, ok, want)
			}
		}
		s := awaySteps{t, w, clk, ctx, c}
		rests(0, "before anything was said")
		s.say("is the domain live yet?")
		rests(5*time.Minute, "after a turn of the person's")
		s.away(5*time.Minute, 2, "as that rest is over, to the minute")
		rests(5*time.Minute, "after a turn of its own that found nothing")
		s.away(5*time.Minute, 3, "as that rest is over")
		rests(15*time.Minute, "after the second in a row")

		if err := c.SetMode("plan"); err != nil {
			t.Fatal(err)
		}
		if _, ok := more.AwayRest(); ok {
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
