package memjoin

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// The tests of a standing order (asks.go; spec/DECISIONS.md item 469). Jae,
// 20 December 2026, of his chat on a machine at home that had sat idle for
// hours: "i told it to keep working and yet it idles", and "no, i told it to
// keep working and not stop". His order had come out done or answered after
// a turn of work, and nothing held the session to it after that.

// What the tests type.
const (
	standOrder = "keep working on the backlog and don't stop"
	standStop  = "ok, you can stop now"
	standWhy   = "the user told the agent to keep working from now on"
	standHeld  = "Held as a standing order: \"" + standOrder + "\""
	standEnded = "Standing order ended: \"" + standOrder + "\""
	standNudge = "You stopped with nothing done, but the user told you to keep working and not stop"
	standAway  = "They told you to keep working and not stop ("
)

// A message that says how to go on from now on is found standing: it stays
// open, the person is told once, and nothing sends the model back as their
// turn ends. The session's own work is told of it, not as work to take
// first but as what holds it to its work; a turn of it that finds nothing
// worth doing is sent back to the next thing once, and a slip of the check
// there, which finds the order done, ends nothing. The person's word ends
// it, and they are told.
func TestStandingOrderHoldsTheSessionToItsWork(t *testing.T) {
	w := newWorld(t,
		says("On it: I keep going through the backlog."),
		says("Nothing is open.\n\nAWAY_IDLE"),
		says("I ran the backlog's tests again: they pass, and the next item is the flaky import."),
		says("Stopped."),
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	checks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		checks++
		switch checks {
		case 1:
			// The order's own turn.
			return verdicts(r, "standing", standWhy)
		case 2:
			// The session's own turn, which did nothing: a slip.
			return verdicts(r, "done", "the agent kept working")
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
	clk := &askClock{now: time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)}
	marks := map[string]int{}
	var bookAfterAway []map[string]any
	f, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, standOrder)
		marks["order"] = len(w.script.requests())
		clk.add(6 * time.Minute)
		c.Away()
		if err := c.Wait(ctx); err != nil {
			t.Errorf("the session's own turn: %v", err)
		}
		marks["away"] = len(w.script.requests())
		bookAfterAway = w.askBookOf(w.Sessions()[0])
		f.say(ctx, c, standStop)
		marks["stop"] = len(w.script.requests())
		c.Quit("prompt_input_exit")
		return 0
	})
	res.wantCode(t, 0)
	w.script.done()
	if marks["order"] != 1 || marks["away"] != 3 || marks["stop"] != 4 {
		t.Fatalf("requests after each step: %v, want 1, 3 and 4: the order's turn sends nobody back, the session's own turn is sent back once, and the word to stop takes one reply", marks)
	}

	// Found standing: open, standing, and the person told once.
	if len(bookAfterAway) != 1 || bookAfterAway[0]["standing"] != true || !strings.Contains(bookAfterAway[0]["found"].(string), standWhy) {
		t.Errorf("after the session's own turn, the record of open asks: %v, want the order alone, standing", bookAfterAway)
	}
	told := strings.Join(f.noticed(0), "\n")
	if n := strings.Count(told, standHeld); n != 1 {
		t.Errorf("the person was told %d times that the order stands, want once:\n%s", n, told)
	}

	// The session's own work is told of it as what holds it to its work,
	// and not as work to take first; the turn that found nothing worth
	// doing was sent back to the next thing.
	reqs := w.script.requests()
	away := lastUser(t, reqs[1])
	has(t, "the prompt of the session's own work", away, "The user is away", standAway, standOrder, "nothing worth doing is no answer")
	hasNot(t, "the prompt of the session's own work", away, "their open asks first")
	has(t, "the send-back of the session's own turn", lastUser(t, reqs[2]), standNudge, standOrder)

	// The person's word ends it, and they are told; nothing is left open.
	has(t, "what the person was told", told, standEnded)
	if open := w.askBookOf(w.Sessions()[0]); len(open) != 0 {
		t.Errorf("after the word to stop, the record of open asks: %v, want none", open)
	}
}

// A standing order sends the model back at most once in a turn of gnosh's
// own, and not at all in a turn that did something and did not say that
// nothing is worth doing.
func TestStandingOrderSendsBackOnceAndOnlyAnIdleTurn(t *testing.T) {
	w := newWorld(t,
		says("On it."),
		// The session's own turn: a call, then words that end it.
		reply(memCall("c1", "mem.Show()")),
		says("The backlog's tests pass."),
		// The next: nothing, then nothing again after the send-back.
		says("AWAY_IDLE"),
		says("Still nothing.\n\nAWAY_IDLE"),
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		return verdicts(r, "standing", standWhy)
	}
	clk := &askClock{now: time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)}
	marks := map[string]int{}
	_, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, standOrder)
		for _, step := range []string{"worked", "idle"} {
			clk.add(30 * time.Minute)
			c.Away()
			if err := c.Wait(ctx); err != nil {
				t.Errorf("the session's own turn: %v", err)
			}
			marks[step] = len(w.script.requests())
		}
		c.Quit("prompt_input_exit")
		return 0
	})
	res.wantCode(t, 0)
	w.script.done()
	if marks["worked"] != 3 || marks["idle"] != 5 {
		t.Fatalf("requests after each of the session's own turns: %v, want 3 and 5: the turn that worked ends as it would, and the idle one is sent back once", marks)
	}
}

// A standing order closed in mem by another session's call stays the
// session's ask and is opened again by the standing guard: the person's
// word alone ends it (spec/DECISIONS.md item 469). Before, keepOpen let it
// go from the book before the guard saw it, and the session idled with the
// order closed behind its back.
func TestStandingOrderClosedElsewhereIsStaysAndIsReopened(t *testing.T) {
	w := newWorld(t,
		says("On it: I keep going through the backlog."),
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	var orderName string
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		for _, name := range checked(r) {
			if strings.Contains(name, "keep") || name == orderName {
				return verdicts(r, "standing", standWhy)
			}
		}
		// The other session's own message, and anything else: the default.
		return nil
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, standOrder)
		c.Quit("prompt_input_exit")
		return 0
	})
	res.wantCode(t, 0)
	path := w.Sessions()[0]
	open := w.askBookOf(path)
	if len(open) != 1 || open[0]["standing"] != true {
		t.Fatalf("after the order's turn, the record of open asks: %v, want the order alone, standing", open)
	}
	orderName = open[0]["name"].(string)
	// The other session closes the todo in mem.
	w.script.add(
		reply(memCall("b1", `mem.Done("`+orderName+`", "closed by the other session")`)),
		says("Closed."),
	)
	if r := w.run("-y", "-p", "close the backlog order"); !strings.Contains(w.memShows(orderName), "[x] `"+orderName+"`") {
		t.Fatalf("mem after the other session closed the order: %s\nthe other session said:\n%s\n%s", w.memShows(orderName), r.out, r.err)
	}

	// The session's own away turn: the order stays its ask, and is opened
	// again in mem.
	w.script.add(
		// The session's own away turn, idle: the standing order sends it
		// back once.
		says("Nothing is open.\n\nAWAY_IDLE"),
		says("I ran the backlog's tests again: they pass, and the next item is the FLAKY import."),
	)
	clk := &askClock{now: time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)}
	_, res = w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		clk.add(6 * time.Minute)
		c.Away()
		if err := c.Wait(ctx); err != nil {
			t.Errorf("the session's own turn: %v", err)
		}
		c.Quit("prompt_input_exit")
		return 0
	}, "-r", strings.TrimSuffix(filepath.Base(path), ".jsonl"))
	res.wantCode(t, 0)
	w.script.done()
	if book := w.askBookOf(path); len(book) != 1 || book[0]["standing"] != true {
		t.Errorf("after the session's own turn, the record of open asks: %v, want the order still, standing", book)
	}
	if got := w.memShows(orderName); !strings.Contains(got, "[ ] `"+orderName+"`") {
		t.Errorf("mem after the session's own turn: %s, want the order open again", got)
	}
}
