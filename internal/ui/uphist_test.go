package ui

import (
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// Up walks the session's own prompts and never another session's, from a
// session taken up again as from one that sends now; Ctrl+R finds the
// session's own first, the ones sent since included, and then the folder's
// other sessions'. (Jae, 11 December 2026, of his chat on a machine at home
// after it was started again: "when i type 'up' it doesn't show my last
// prompt, it shows something else". Another session of the folder had been
// written to since, and Up walked the folder's sessions, the one written
// last nearest.)
func TestUpStaysInTheSession(t *testing.T) {
	g := newRig(t, 80, 24, text.NoColor, func(c *controls) {
		c.history = []string{"fix the login page", "deploy the login fix"}
		c.others = []string{"a prompt of another session", "that session's last prompt"}
	})
	for i, want := range []string{"deploy the login fix", "fix the login page", "fix the login page"} {
		g.keys(`<Up>`)
		if g.box() != want {
			t.Fatalf("Up %d shows %q, want %q", i+1, g.box(), want)
		}
	}
	g.keys(`<Down> <Down>`)
	if g.box() != "" {
		t.Fatalf("Down back to the draft shows %q", g.box())
	}

	// A prompt sent now is the session's newest, for Up and for the
	// search.
	g.keys(`"check the login page" <Enter>`).start()
	g.ev(said("Checked.\n"), replyEnd(core.StopEndTurn), turnEnd(agent.EndCompleted), idle())
	g.keys(`<Up>`)
	if g.box() != "check the login page" {
		t.Fatalf("Up after a prompt was sent shows %q", g.box())
	}
	g.keys(`<Down>`)

	// The search: the session's own, the newest first, then the others'.
	g.keys(`<Ctrl+R> "prompt"`)
	if g.box() != "that session's last prompt" {
		t.Fatalf("the search for a word only the other session has shows %q", g.box())
	}
	g.keys(`<Ctrl+C> <Ctrl+R> "login"`)
	for i, want := range []string{"check the login page", "deploy the login fix", "fix the login page"} {
		if i > 0 {
			g.keys(`<Ctrl+R>`)
		}
		if g.box() != want {
			t.Fatalf("search step %d shows %q, want %q", i+1, g.box(), want)
		}
	}
	g.keys(`<Ctrl+C> <Ctrl+R> "a prompt of" <Tab>`)
	if g.box() != "a prompt of another session" {
		t.Fatalf("a line of another session taken from the search: %q", g.box())
	}
	// It is the draft now; Up goes back into the session's own.
	g.keys(`<Up>`)
	if g.box() != "check the login page" {
		t.Fatalf("Up from a line the search took from another session shows %q", g.box())
	}
}
