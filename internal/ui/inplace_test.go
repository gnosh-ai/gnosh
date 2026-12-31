package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// inPlaceRig is a rig whose session can go back to before its prompts:
// p1, the first the test sends, is at point u1. set is newRig's.
func inPlaceRig(t *testing.T, set ...func(*controls)) *rig {
	g := newRig(t, 100, 24, text.NoColor, set...)
	reads := 0
	g.s.c = rewindControls{g.c, []app.RewindPoint{
		{ID: "u0", Prompt: "p0", Text: "an earlier prompt", Time: stamp},
		{ID: "u1", Prompt: "p1", Text: "fix the bug in foo.go", Time: stamp},
	}, &reads}
	return g
}

// Up in an empty box, while a turn works on the person's prompt and nothing
// waits, takes that prompt back to be changed in place. The turn goes on
// meanwhile. Enter with it changed stops the turn, takes the conversation
// back to before the prompt and sends the change; the line above it says so.
func TestChangeInPlace(t *testing.T) {
	g := inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start().ev(said("Reading foo.go. "))
	g.keys(`<Up>`)
	if g.box() != "fix the bug in foo.go" || g.c.stopped() != 0 {
		t.Fatalf("Up: the box holds %q, %d stops", g.box(), g.c.stopped())
	}
	g.liveHas("Enter puts this in place of your prompt")
	g.keys(`<Ctrl+W> "bar.go" <Enter>`)
	if g.c.stopped() != 1 || len(g.c.sent()) != 1 || len(g.c.rewound) != 0 {
		t.Fatalf("Enter: %d stops, sent %q, went back to %q", g.c.stopped(), g.c.sent(), g.c.rewound)
	}
	g.liveHas("stopping the turn")
	g.ev(turnEnd(agent.EndStopped), idle())
	if !slices.Equal(g.c.rewound, []string{"u1"}) {
		t.Fatalf("went back to %q, want the prompt's point u1", g.c.rewound)
	}
	if got := g.c.sent(); len(got) != 2 || got[1] != "fix the bug in bar.go" {
		t.Fatalf("sent %q", got)
	}
	g.once("Your prompt is changed in place: the model starts over from the one below.")
	g.start().committedHas("> fix the bug in bar.go")
	g.liveLacks("Enter puts this in place")
}

// Left as it was, or emptied, the box leaves the prompt alone: nothing
// stops, and a prompt typed after the box was emptied is queued as ever.
func TestChangeInPlaceLeftAlone(t *testing.T) {
	g := inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> <Enter>`)
	if g.c.stopped() != 0 || len(g.c.sent()) != 1 || g.box() != "" {
		t.Fatalf("Enter on the prompt unchanged: %d stops, sent %q, the box holds %q", g.c.stopped(), g.c.sent(), g.box())
	}
	if g.s.hint != "Unchanged: your prompt goes on as it was." {
		t.Fatalf("the hint is %q", g.s.hint)
	}
	g.keys(`<Up> <Ctrl+U> "and add a test" <Enter>`)
	if g.c.stopped() != 0 || len(g.c.rewound) != 0 {
		t.Fatalf("a prompt typed in the emptied box: %d stops, went back to %q", g.c.stopped(), g.c.rewound)
	}
	if got := g.c.sent(); len(got) != 2 || got[1] != "and add a test" {
		t.Fatalf("sent %q", got)
	}
	g.liveHas("queued: and add a test")
}

// What Up takes is the queue when prompts wait, and history when no turn
// of the person's prompt runs: a scheduled task's prompt is not theirs to
// change.
func TestChangeInPlaceOnlyThePromptAtWork(t *testing.T) {
	g := inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`"second thing" <Enter>`)
	g.c.queue = queueAs("p2", "second thing")
	g.ev(&agent.QueueEvent{Queued: g.c.queue}).keys(`<Up>`)
	if g.box() != "second thing" || g.s.inPlace != nil {
		t.Fatalf("Up with a prompt queued: the box holds %q", g.box())
	}
	g.keys(`<Ctrl+U>`).ev(turnEnd(agent.EndCompleted), idle())
	g.keys(`<Up>`)
	if g.box() != "fix the bug in foo.go" || g.s.inPlace != nil {
		t.Fatalf("Up after the turn: the box holds %q, in place %v", g.box(), g.s.inPlace != nil)
	}
	g.keys(`<Ctrl+U>`).ev(busy(), turnStart(), &agent.PromptEvent{ID: "c1", Prompt: agent.Prompt{ID: "c1", Text: "the nightly check", Source: "cron"}})
	g.keys(`<Up>`)
	if g.s.inPlace != nil || g.box() == "the nightly check" {
		t.Fatalf("Up while a scheduled task's prompt runs: the box holds %q, in place %v", g.box(), g.s.inPlace != nil)
	}
}

// A prompt whose turn ended while it was being changed is still changed in
// place: its answer goes back with it. Esc meanwhile stops the turn as ever,
// and the change waits for Enter.
func TestChangeInPlaceAfterTheTurn(t *testing.T) {
	g := inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> " and run the tests"`).ev(said("Done."), turnEnd(agent.EndCompleted), idle())
	g.keys(`<Enter>`)
	if g.c.stopped() != 0 || !slices.Equal(g.c.rewound, []string{"u1"}) {
		t.Fatalf("%d stops, went back to %q", g.c.stopped(), g.c.rewound)
	}
	if got := g.c.sent(); len(got) != 2 || got[1] != "fix the bug in foo.go and run the tests" {
		t.Fatalf("sent %q", got)
	}

	g = inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> " now" <Esc>`)
	if g.c.stopped() != 1 || g.box() != "fix the bug in foo.go now" {
		t.Fatalf("Esc: %d stops, the box holds %q", g.c.stopped(), g.box())
	}
	g.ev(turnEnd(agent.EndStopped), idle()).keys(`<Enter>`)
	if !slices.Equal(g.c.rewound, []string{"u1"}) || len(g.c.sent()) != 2 {
		t.Fatalf("Enter after Esc: went back to %q, sent %q", g.c.rewound, g.c.sent())
	}
}

// A turn of gnosh's own that starts between the stop and the change, such
// as the news that a command in the background ended, is stopped too: the
// change does not wait for it.
func TestChangeInPlaceStopsATurnThatStartsMeanwhile(t *testing.T) {
	g := inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> <Ctrl+W> "bar.go" <Enter>`).ev(turnEnd(agent.EndStopped))
	g.ev(turnStart(), &agent.PromptEvent{ID: "h1", Prompt: agent.Prompt{ID: "h1", Text: "bg1 ended", Hidden: true, Own: true}})
	if g.c.stopped() != 2 || len(g.c.rewound) != 0 {
		t.Fatalf("a turn that started meanwhile: %d stops, went back to %q", g.c.stopped(), g.c.rewound)
	}
	g.ev(turnEnd(agent.EndStopped), idle())
	if !slices.Equal(g.c.rewound, []string{"u1"}) || len(g.c.sent()) != 2 {
		t.Fatalf("went back to %q, sent %q", g.c.rewound, g.c.sent())
	}
}

// A prompt sent while the change waits for the turn to stop is held, shown
// as queued, and goes out after the change: the session would else take it
// before the conversation goes back, and the going back would cut it. Up
// meanwhile takes it back; before it, Up walks the history, and does not
// take the prompt being replaced back to change it again.
func TestChangeInPlaceHoldsWhatIsSentMeanwhile(t *testing.T) {
	g := inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> <Ctrl+W> "bar.go" <Enter>`)
	g.keys(`<Up>`)
	if g.s.inPlace != nil {
		t.Fatalf("Up while the change waits took the prompt being replaced back again")
	}
	g.keys(`<Ctrl+U> "also check baz.go" <Enter>`)
	if len(g.c.sent()) != 1 {
		t.Fatalf("a prompt sent while the change waits went to the session: %q", g.c.sent())
	}
	g.liveHas("queued: also check baz.go")
	g.keys(`<Up>`)
	if g.box() != "also check baz.go" {
		t.Fatalf("Up took back %q, want the prompt held behind the change", g.box())
	}
	g.keys(`" and qux.go" <Enter>`).ev(turnEnd(agent.EndStopped), idle())
	if got := g.c.sent(); !slices.Equal(got, []string{"fix the bug in foo.go", "fix the bug in bar.go", "also check baz.go and qux.go"}) {
		t.Fatalf("sent %q, want the change and then what was held", got)
	}
}

// An entry of the history sent from the box is a prompt of its own, as
// before: Up, Up and Enter queue the prompt before, and stop nothing.
func TestChangeInPlaceNotForTheHistory(t *testing.T) {
	g := inPlaceRig(t, func(c *controls) { c.history = []string{"an earlier prompt"} })
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> <Up>`)
	if g.box() != "an earlier prompt" {
		t.Fatalf("Up, Up: the box holds %q", g.box())
	}
	g.liveLacks("Enter puts this in place")
	g.keys(`<Enter>`)
	if g.c.stopped() != 0 || len(g.c.rewound) != 0 {
		t.Fatalf("%d stops, went back to %q", g.c.stopped(), g.c.rewound)
	}
	if got := g.c.sent(); len(got) != 2 || got[1] != "an earlier prompt" {
		t.Fatalf("sent %q", got)
	}
}

// Once another turn has begun after the prompt's ended, the box's text is a
// new prompt: putting it in place would take that turn back too.
func TestChangeInPlaceLetGoWhenAnotherTurnBegins(t *testing.T) {
	g := inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> " and run the tests"`).ev(turnEnd(agent.EndCompleted), idle())
	g.ev(busy(), turnStart(), &agent.PromptEvent{ID: "h1", Prompt: agent.Prompt{ID: "h1", Text: "bg1 ended", Hidden: true, Own: true}})
	if g.s.inPlace != nil || g.s.hint != "Another turn has begun since your prompt's, so Enter sends this as a new prompt." {
		t.Fatalf("in place %v, hint %q", g.s.inPlace != nil, g.s.hint)
	}
	g.keys(`<Enter>`)
	if g.c.stopped() != 0 || len(g.c.rewound) != 0 || len(g.c.sent()) != 2 {
		t.Fatalf("%d stops, went back to %q, sent %q", g.c.stopped(), g.c.rewound, g.c.sent())
	}
}

// A prompt that is only an attachment has no words to be found back by:
// Up walks the history instead.
func TestChangeInPlaceNotForAnAttachmentAlone(t *testing.T) {
	g := inPlaceRig(t)
	g.ev(busy(), turnStart(), &agent.PromptEvent{ID: "p1", Prompt: agent.Prompt{ID: "p1", Attachments: []core.Block{core.Text("a pasted file")}}})
	g.keys(`<Up>`)
	if g.s.inPlace != nil {
		t.Fatalf("Up took back a prompt with no words")
	}
}

// A turn of gnosh's own that begins while the conversation is being taken
// back is stopped, and a going back it held up is tried again once the
// session is idle: the change still goes in place.
func TestChangeInPlaceTriesAgainAfterATurnMeanwhile(t *testing.T) {
	g := inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> <Ctrl+W> "bar.go" <Enter>`)
	g.hold = true
	g.ev(turnEnd(agent.EndStopped), idle())
	g.ev(busy(), turnStart(), &agent.PromptEvent{ID: "h1", Prompt: agent.Prompt{ID: "h1", Text: "bg1 ended", Hidden: true, Own: true}})
	g.c.rewindErr = errors.New("a turn is running")
	g.hold = false
	g.release()
	if g.c.stopped() != 2 || len(g.c.sent()) != 1 {
		t.Fatalf("a refusal while a turn began: %d stops, sent %q", g.c.stopped(), g.c.sent())
	}
	g.c.rewindErr = nil
	g.ev(turnEnd(agent.EndStopped), idle())
	if !slices.Equal(g.c.rewound, []string{"u1"}) || len(g.c.sent()) != 2 {
		t.Fatalf("after the turn: went back to %q, sent %q", g.c.rewound, g.c.sent())
	}
	g.committedLacks("could not be taken out of the conversation")
}

// The same when the turn has only said it is on its way (a turn waits for
// its moment before it begins): a refusal then is tried again too.
func TestChangeInPlaceTriesAgainAfterABusySession(t *testing.T) {
	g := inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> <Ctrl+W> "bar.go" <Enter>`)
	g.hold = true
	g.ev(turnEnd(agent.EndStopped), idle(), busy())
	g.c.rewindErr = errors.New("a turn is running")
	g.hold = false
	g.release()
	if len(g.c.sent()) != 1 {
		t.Fatalf("a refusal while the session was busy: sent %q", g.c.sent())
	}
	g.c.rewindErr = nil
	g.ev(turnStart(), turnEnd(agent.EndStopped), idle())
	if !slices.Equal(g.c.rewound, []string{"u1"}) || len(g.c.sent()) != 2 {
		t.Fatalf("after the turn: went back to %q, sent %q", g.c.rewound, g.c.sent())
	}
}

// Until the change has gone out it counts as a turn: /clear typed meanwhile
// puts it back into the box, with what was sent behind it, and sends
// nothing into the session it leaves; a command that waits for a turn waits
// for the change's.
func TestChangeInPlaceIsATurnUntilItGoesOut(t *testing.T) {
	g := inPlaceRig(t, withClear)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> <Ctrl+W> "bar.go" <Enter> "also baz.go" <Enter> "/clear" <Enter>`)
	g.ev(turnEnd(agent.EndStopped), idle())
	if want := "fix the bug in bar.go\n\nalso baz.go"; g.box() != want {
		t.Fatalf("after /clear the box holds %q, want %q", g.box(), want)
	}
	if len(g.c.sent()) != 1 || len(g.c.rewound) != 0 || !slices.Equal(g.c.commands, []string{"/clear"}) {
		t.Fatalf("sent %q, went back to %q, ran %q", g.c.sent(), g.c.rewound, g.c.commands)
	}

	g = inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> <Ctrl+W> "bar.go" <Enter> "/compact" <Enter>`).ev(turnEnd(agent.EndStopped), idle())
	if len(g.c.sent()) != 2 || len(g.c.commands) != 0 {
		t.Fatalf("as the change went out: sent %q, ran %q", g.c.sent(), g.c.commands)
	}
	g.ev(busy(), turnStart(), promptOut("p2", "fix the bug in bar.go"), turnEnd(agent.EndCompleted), idle())
	if !slices.Equal(g.c.commands, []string{"/compact"}) {
		t.Fatalf("after the change's turn: ran %q", g.c.commands)
	}
}

// Alt+Up takes back what was sent last behind the change, and Ctrl+Enter
// says the change goes first.
func TestChangeInPlaceQueueKeys(t *testing.T) {
	g := inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> <Ctrl+W> "bar.go" <Enter> "one" <Enter> "two" <Enter> <Alt+Up>`)
	if g.box() != "two" {
		t.Fatalf("Alt+Up took back %q", g.box())
	}
	g.keys(`<Ctrl+U> <Ctrl+X> <Ctrl+S>`)
	if !strings.HasPrefix(g.s.hint, "Your changed prompt goes out as soon as the turn has stopped") {
		t.Fatalf("Ctrl+X Ctrl+S said %q", g.s.hint)
	}
	g.ev(turnEnd(agent.EndStopped), idle())
	if got := g.c.sent(); !slices.Equal(got, []string{"fix the bug in foo.go", "fix the bug in bar.go", "one"}) {
		t.Fatalf("sent %q", got)
	}
}

// A change that cannot be sent (the session closing) sends nothing: the
// change and what waited behind it are back in the box, in order, with what
// went with them.
func TestChangeInPlaceThatCannotBeSent(t *testing.T) {
	g := inPlaceRig(t)
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> <Ctrl+W> "bar.go" <Enter>`)
	g.s.attach = []core.Block{core.Text("a pasted file")}
	g.keys(`"also baz.go" <Enter>`)
	g.c.submitErr = errors.New("the session is closing")
	g.ev(turnEnd(agent.EndStopped), idle())
	if want := "fix the bug in bar.go\n\nalso baz.go"; g.box() != want {
		t.Fatalf("the box holds %q, want %q", g.box(), want)
	}
	if len(g.s.attach) != 1 {
		t.Fatalf("what went with them: %v", g.s.attach)
	}
	g.once("Your changed prompt was not sent: the session is closing")
}

// When the conversation cannot be taken back (here, what runs in the
// background would stop), the change still goes out, after the prompt, and
// a line says why the prompt stays.
func TestChangeInPlaceThatCannotGoBack(t *testing.T) {
	g := inPlaceRig(t)
	g.c.rewindErr = errors.New("this is still running, and going back now would stop it: bg1 (npm run dev)")
	g.keys(`"fix the bug in foo.go" <Enter>`).start()
	g.keys(`<Up> <Ctrl+W> "bar.go" <Enter>`).ev(turnEnd(agent.EndStopped), idle())
	if got := g.c.sent(); len(got) != 2 || got[1] != "fix the bug in bar.go" {
		t.Fatalf("sent %q", got)
	}
	g.once("Your prompt could not be taken out of the conversation, so your change goes after it: this is still running, and going back now would stop it: bg1 (npm run dev)")
	g.committedLacks("Your prompt is changed in place")
}
