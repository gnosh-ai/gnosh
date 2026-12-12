package ui

import (
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// Up walks the session's own prompts and never another session's, from a
// session taken up again as from one that sends now; Ctrl+R finds the
// session's own first, the ones sent since included, and then the folder's
// other sessions'. (Jae, 29 November 2026, of Claude Code's Up: "it shows
// me lines from other sessions. can you fix it?")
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

// Up brings back what the person typed, and not a prompt a scheduled task
// or a /loop sent, though that one is shown as a prompt and went out
// after the person's own. (Jae, 11 December 2026, of his chat on a
// machine at home: "when i type 'up' it doesn't show my last prompt, it
// shows something else".)
func TestUpSkipsATimersPrompt(t *testing.T) {
	g := newRig(t, 80, 24, text.NoColor, func(c *controls) {
		c.history = []string{"fix the catalog page"}
	})
	g.keys(`"did you fix the catalog page?" <Enter>`).start()
	g.ev(said("Not yet.\n"), replyEnd(core.StopEndTurn), turnEnd(agent.EndCompleted), idle())
	for _, src := range []string{"cron", "loop", "initialPrompt"} {
		id := "timer-" + src
		g.ev(busy(), turnStart(), &agent.PromptEvent{ID: id, Prompt: agent.Prompt{ID: id, Text: "check the catalog (" + src + ")", Source: src}}, request(1))
		g.ev(said("Checked.\n"), replyEnd(core.StopEndTurn), turnEnd(agent.EndCompleted), idle())
		if !strings.Contains(g.scroll()+"\n"+g.region(), "check the catalog ("+src+")") {
			t.Fatalf("the %s prompt was not shown:\n%s", src, g.dump())
		}
	}
	for i, want := range []string{"did you fix the catalog page?", "fix the catalog page", "fix the catalog page"} {
		g.keys(`<Up>`)
		if g.box() != want {
			t.Fatalf("Up %d after the timers' prompts shows %q, want %q", i+1, g.box(), want)
		}
	}
	g.keys(`<Down> <Down> <Ctrl+R> "check the catalog"`)
	if strings.Contains(g.box(), "check the catalog") {
		t.Fatalf("the search found a timer's prompt: %q", g.box())
	}
}
