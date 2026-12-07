package ui

import (
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// A restart gnosh itself wants (a newer gnosh was installed, or a /restart
// that had to wait can happen) closes the session only at a moment when the
// person loses nothing by it: not with a prompt half typed, not within
// three seconds of a key, not while a turn runs. The session has the last
// word, and when it says no the wish is gone until it is sent again. (Jae,
// 7 December 2026: "it should be easier to restart. i'd rather not have to
// do it manually on every one, nor to kill tasks".)
func TestRestartByItselfWaitsForAQuietMoment(t *testing.T) {
	g := newRig(t, 80, 24, text.NoColor)
	asks := func() int {
		g.c.mu.Lock()
		defer g.c.mu.Unlock()
		return g.c.restartAsks
	}
	settled := func(want int, when string) {
		t.Helper()
		g.s.tick()
		if at := g.s.wake(); !at.IsZero() && !at.After(g.now) {
			t.Fatalf("%s, the session asks to be woken at %v, which is not after now (%v): the loop would spin", when, at, g.now)
		}
		if got := asks(); got != want {
			t.Fatalf("%s, the session was asked %d times whether to start again, want %d", when, got, want)
		}
		if g.s.done {
			t.Fatalf("%s, the session closed", when)
		}
	}

	// Nothing is wanted: nothing is asked, and nothing wakes the loop.
	g.wait(time.Minute)
	settled(0, "with no restart wanted")
	if at := g.s.wake(); !at.IsZero() {
		t.Errorf("with no restart wanted the session asks to be woken at %v", at)
	}

	// Wanted, with a prompt half typed: it waits for as long as the text
	// stands in the box.
	g.keys(`"half a prompt"`)
	g.ev(&app.RestartEvent{Auto: true})
	g.wait(time.Minute)
	settled(0, "with a prompt half typed")
	if g.box() != "half a prompt" {
		t.Fatalf("the box holds %q", g.box())
	}

	// The box emptied: not within three seconds of the key, then at once.
	g.keys(`<Ctrl+U>`)
	if g.box() != "" {
		t.Fatalf("the box still holds %q", g.box())
	}
	g.wait(2 * time.Second)
	settled(0, "2 s after the last key")
	g.wait(2 * time.Second)
	settled(1, "4 s after the last key")
	// The session said no: the wish is gone, and nothing wakes the loop
	// for it.
	g.wait(time.Minute)
	settled(1, "after the session said no")
	if at := g.s.wake(); !at.IsZero() {
		t.Errorf("with the wish gone the session asks to be woken at %v", at)
	}

	// While a turn runs, never; once it has ended, with no key pressed
	// for three seconds (here none since the prompt was sent), the session
	// is asked, says yes, and the interface says why and closes for the
	// restart.
	const why = "gnosh starts again in this session by itself, in the newer one that was installed."
	g.c.mu.Lock()
	g.c.restartOK, g.c.restartWhy = true, why
	g.c.mu.Unlock()
	g.keys(`"go on" <Enter>`).start()
	g.ev(&app.RestartEvent{Auto: true})
	g.wait(time.Minute)
	settled(1, "a minute into a turn")
	g.ev(turnEnd(agent.EndCompleted), idle())
	g.wait(time.Second)
	g.s.tick()
	if got := asks(); got != 2 {
		t.Fatalf("after the turn the session was asked %d times, want 2", got)
	}
	if !g.s.done || !g.s.restarting {
		t.Fatalf("the session did not close for the restart (done %v, restarting %v)", g.s.done, g.s.restarting)
	}
	g.frame().committedHas(why)
}
