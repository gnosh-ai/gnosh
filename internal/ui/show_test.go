package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// asked is what the session was asked for as turns ended: each turn's id,
// and "front" or "behind".
type asked struct{ turns []string }

// showing makes the stand-in session answer ShowTurn with two pieces that
// name the turn, and keeps what it was asked.
func showing(a *asked) func(*controls) {
	return func(c *controls) {
		c.showTurn = func(turn string, front bool) (*app.PictureShow, error) {
			where := "behind"
			if front {
				where = "front"
			}
			a.turns = append(a.turns, turn+" "+where)
			return &app.PictureShow{Pieces: []string{"<" + turn + ":1>", "<" + turn + ":2>"}, Said: "Sent the pictures of " + turn + "."}, nil
		}
	}
}

// began is a turn that a prompt began: the prompt's event, changed by set.
func (g *rig) began(set func(ev *agent.PromptEvent)) *rig {
	ev := &agent.PromptEvent{ID: "p1", Prompt: agent.Prompt{ID: "p1", Text: "go on"}}
	set(ev)
	return g.ev(busy(), turnStart(), ev, request(1))
}

// hands is a call of Deliver that came to d.
func (g *rig) hands(d app.Deliverable) *rig {
	args := map[string]any{"label": d.Label}
	return g.ev(toolStart("c1", "Deliver", args), toolEnd("c1", "Deliver", args, deliverResult(d, false), 0))
}

// As a turn the person caused ends that delivered a file, its pictures go
// to their screen: in front when they pressed a key a moment ago, behind
// otherwise. A turn of anything else's, and one that delivered no file,
// sends nothing.
func TestPicturesGoAsTheirTurnEnds(t *testing.T) {
	file := app.Deliverable{Label: "chart", Path: "/p/chart.png"}
	typed := func(*agent.PromptEvent) {}
	for _, c := range []struct {
		what  string
		began func(*agent.PromptEvent)
		hands app.Deliverable
		waits time.Duration
		want  []string
	}{
		{"typed", typed, file, 0, []string{"t1 front"}},
		{"typed, a minute ago", typed, file, atTerminal, []string{"t1 behind"}},
		{"a file on another machine", typed, app.Deliverable{Label: "chart", Path: "r/chart.png", Host: "render"}, 0, []string{"t1 front"}},
		{"a claim", typed, app.Deliverable{Label: "chart", Pending: true}, 0, nil},
		{"a claim of a newer version", typed, app.Deliverable{Label: "chart", Path: "/p/chart.png", Pending: true}, 0, nil},
		{"a link", typed, app.Deliverable{Label: "chart", URL: "https://example.com/a.png"}, 0, nil},
		{"a skill of theirs", func(ev *agent.PromptEvent) { ev.Prompt.Hidden, ev.Prompt.Source = true, "skill" }, file, 0, []string{"t1 front"}},
		{"the session's own work", func(ev *agent.PromptEvent) {
			ev.Prompt.Hidden, ev.Prompt.Own, ev.Prompt.Source, ev.Own = true, true, "away", true
		}, file, 0, nil},
		{"a background command's end", func(ev *agent.PromptEvent) {
			ev.Prompt.Hidden, ev.Prompt.Trigger, ev.Own = true, "bg3", true
		}, file, 0, nil},
		{"a schedule", func(ev *agent.PromptEvent) { ev.Prompt.Source, ev.Prompt.Trigger = "cron", "cron 02808fb4" }, file, 0, nil},
		{"a loop", func(ev *agent.PromptEvent) { ev.Prompt.Source = "loop" }, file, 0, nil},
	} {
		var a asked
		g := newRig(t, 100, 24, text.NoColor, showing(&a))
		g.keys(`"x" <Backspace>`)
		g.wait(c.waits)
		g.began(c.began).hands(c.hands).ev(turnEnd(agent.EndCompleted), idle())
		if !slices.Equal(a.turns, c.want) {
			t.Errorf("%s: the session was asked for %q, want %q", c.what, a.turns, c.want)
		}
		var sent []string
		if c.want != nil {
			sent = []string{"<t1:1>", "<t1:2>"}
			g.once("note: Sent the pictures of t1.")
		}
		if !slices.Equal(g.requests, sent) {
			t.Errorf("%s: written to the terminal was %q, want %q", c.what, g.requests, sent)
		}
		// The next turn, which hands nothing over, sends nothing.
		g.began(typed).ev(turnEnd(agent.EndCompleted), idle())
		if len(a.turns) != len(c.want) {
			t.Errorf("%s: a turn that delivered nothing asked for pictures", c.what)
		}
	}
}

// Where the next key is meant for something here (a prompt half typed, a
// view open), the pictures open behind, however lately one was pressed: a
// window that came up would take it.
func TestPicturesLeaveTheKeysWhereTheyAre(t *testing.T) {
	for what, keys := range map[string]string{
		"a prompt half typed": `"and then"`,
		"the transcript open": `<Ctrl+O>`,
	} {
		var a asked
		g := newRig(t, 100, 24, text.NoColor, showing(&a))
		g.free = true // (The transcript takes the whole screen.)
		g.keys(keys)
		if g.box() == "" && g.s.view == nil {
			t.Fatalf("%s: nothing is typed, and no view is open", what)
		}
		g.began(func(*agent.PromptEvent) {}).hands(app.Deliverable{Label: "chart", Path: "/p/chart.png"})
		g.ev(turnEnd(agent.EndCompleted), idle())
		if !slices.Equal(a.turns, []string{"t1 behind"}) {
			t.Errorf("%s: the session was asked for %q", what, a.turns)
		}
	}
}

// A prompt of the person's that joins a turn something else began makes it
// theirs.
func TestAJoiningPromptMakesATurnTheirs(t *testing.T) {
	var a asked
	g := newRig(t, 100, 24, text.NoColor, showing(&a))
	g.began(func(ev *agent.PromptEvent) { ev.Prompt.Hidden, ev.Prompt.Trigger, ev.Own = true, "bg3", true })
	g.ev(&agent.PromptEvent{ID: "p2", Prompt: agent.Prompt{ID: "p2", Text: "show me"}, Folded: true})
	g.hands(app.Deliverable{Label: "chart", Path: "/p/chart.png"}).ev(turnEnd(agent.EndCompleted), idle())
	if !slices.Equal(a.turns, []string{"t1 behind"}) {
		t.Errorf("the session was asked for %q", a.turns)
	}
}

// What stands in the way is said, and when there is nothing to send nothing
// is.
func TestPicturesThatDoNotGo(t *testing.T) {
	for _, c := range []struct {
		what string
		show *app.PictureShow
		err  error
		want string
	}{
		{"none is one", nil, nil, ""},
		{"nobody looks", &app.PictureShow{Said: "Nobody looks."}, nil, "note: Nobody looks."},
		{"an error", nil, errors.New("no picture could be sent: chart (its file is gone)"), "note: The pictures were not sent to your machine: no picture could be sent: chart (its file is gone)."},
		{"too slow", nil, fmt.Errorf("shrinking: %w", context.DeadlineExceeded), "note: The pictures took too long to make ready, so they were not sent to your machine. /show tries again."},
	} {
		g := newRig(t, 140, 24, text.NoColor, func(co *controls) {
			co.showTurn = func(string, bool) (*app.PictureShow, error) { return c.show, c.err }
		})
		g.began(func(*agent.PromptEvent) {}).hands(app.Deliverable{Label: "chart", Path: "/p/chart.png"}).ev(turnEnd(agent.EndCompleted), idle())
		if len(g.requests) != 0 {
			t.Errorf("%s: written was %q", c.what, g.requests)
		}
		if c.want != "" {
			g.once(c.want)
		} else {
			g.committedLacks("note:")
		}
	}
}

// The pieces go one at a time, with keys and the screen seen to between
// two, and those of one show are never mixed with those of another.
func TestPicturesGoPieceByPiece(t *testing.T) {
	var a asked
	g := newRig(t, 100, 24, text.NoColor, showing(&a), func(c *controls) {
		c.commands = []string{"show"}
		c.command = func(_ context.Context, line string) (app.CommandResult, error) {
			return app.CommandResult{Handled: true, Name: "show", Text: "Sent to the machine your terminal is on.",
				Show: &app.PictureShow{Pieces: []string{"<show:1>", "<show:2>"}}}, nil
		}
	})
	g.began(func(*agent.PromptEvent) {}).hands(app.Deliverable{Label: "chart", Path: "/p/chart.png"})
	g.hold = true
	g.ev(turnEnd(agent.EndCompleted), idle())
	g.release() // (the session has made them ready)
	if !slices.Equal(g.requests, []string{"<t1:1>"}) {
		t.Fatalf("at first %q are written", g.requests)
	}
	g.keys(`"typed"`)
	if g.box() != "typed" {
		t.Errorf("between two pieces the box holds %q", g.box())
	}
	// /show while they are under way: after them.
	g.keys(`<Ctrl+U> "/show" <Enter>`)
	g.release().release().release().release().release()
	if want := []string{"<t1:1>", "<t1:2>", "<show:1>", "<show:2>"}; !slices.Equal(g.requests, want) {
		t.Errorf("written in all: %q, want %q", g.requests, want)
	}
	g.once("note: Sent the pictures of t1.").once("Sent to the machine your terminal is on.")
	if len(g.s.shows) != 0 {
		t.Errorf("%d shows are still to go", len(g.s.shows))
	}
}

// /show does not wait for a turn that runs, and the first picture delivered
// in a turn says so in its entry. What it sent does not go again as the turn
// ends, unless more was delivered since.
func TestShowWhileATurnRuns(t *testing.T) {
	var a asked
	var lines []string
	g := newRig(t, 100, 24, text.NoColor, showing(&a), func(c *controls) {
		c.commands = []string{"show"}
		c.command = func(_ context.Context, line string) (app.CommandResult, error) {
			lines = append(lines, line)
			return app.CommandResult{Handled: true, Name: "show", Text: "Sent.", Show: &app.PictureShow{Pieces: []string{"<show>"}}}, nil
		}
	})
	g.keys(`"draw it" <Enter>`).start()
	args := map[string]any{"label": "chart"}
	res := deliverResult(app.Deliverable{Label: "chart", Path: "/p/chart.png"}, false)
	res.Meta[app.MetaOpens] = true
	g.ev(toolStart("c1", "Deliver", args), toolEnd("c1", "Deliver", args, res, 0))
	g.once("✦ chart · delivered · /show opens it on your machine · /p/chart.png")
	g.keys(`"/show all" <Enter>`)
	if !slices.Equal(lines, []string{"/show all"}) || !slices.Equal(g.requests, []string{"<show>"}) {
		t.Errorf("while a turn runs /show ran as %q and wrote %q", lines, g.requests)
	}
	if strings.Contains(strings.Join(g.live, "\n"), "/show all") {
		t.Error("/show waits for the turn to end")
	}
	deliver := func(label string) {
		res := deliverResult(app.Deliverable{Label: label, Path: "/p/" + label + ".png"}, false)
		res.Meta[app.MetaOpens] = true
		g.ev(toolStart("c2", "Deliver", args), toolEnd("c2", "Deliver", args, res, 0))
	}
	deliver("another")
	g.once("✦ another · delivered · /p/another.png")
	g.keys(`"/show" <Enter>`).ev(turnEnd(agent.EndCompleted), idle())
	if len(a.turns) != 0 {
		t.Errorf("what /show had sent was sent again: %q", a.turns)
	}
	g.began(func(*agent.PromptEvent) {})
	deliver("one")
	g.keys(`"/show" <Enter>`)
	deliver("two")
	g.ev(turnEnd(agent.EndCompleted), idle())
	if !slices.Equal(a.turns, []string{"t1 front"}) {
		t.Errorf("with more delivered after /show the session was asked for %q", a.turns)
	}
	g.once("✦ one · delivered · /show opens it on your machine · /p/one.png", "✦ two · delivered · /p/two.png")
}
