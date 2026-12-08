package app

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// heardFront is a front end that sends one prompt and, once the turn's
// first command is running, a second one: a person who asks something
// while the session works.
type heardFront struct {
	first, second string
	once          sync.Once
	running       chan struct{}
}

func (f *heardFront) Event(ev any) {
	if ev, ok := ev.(*agent.ToolStartEvent); ok && ev.Agent == "" && ev.Name == "Bash" {
		f.once.Do(func() { close(f.running) })
	}
}

func (f *heardFront) Run(ctx context.Context, c Controls) int {
	if _, err := c.Submit(agent.Prompt{Text: f.first}); err != nil {
		return 1
	}
	select {
	case <-f.running:
	case <-ctx.Done():
		return 1
	}
	if _, err := c.Submit(agent.Prompt{Text: f.second}); err != nil {
		return 1
	}
	if err := c.Wait(ctx); err != nil {
		return 1
	}
	c.Quit("prompt_input_exit")
	return 0
}

// runHeard runs an interactive session of w, permissions skipped, in which
// the person sends second while the first prompt's command runs, and says
// how long it took.
func runHeard(t *testing.T, w *apptest.World, first, second string) time.Duration {
	t.Helper()
	f := &heardFront{first: first, second: second, running: make(chan struct{})}
	o := testOptions(w, "-y")
	o.StdinIsTerminal, o.StdoutIsTerminal = true, true
	o.Interactive = func(FrontendInfo) Frontend { return f }
	began := time.Now()
	runWith(t, t.Context(), o).wantCode(t, 0)
	return time.Since(began)
}

// A message the person sends while a command of the model's runs in the
// foreground is not left waiting for the command: the command goes to the
// background, where it runs on, and the model reads the message with its
// next request (Jae, 8 December 2026: "i asked ssh studio are you working,
// and it seems to take forever to respond"). Until then the message went
// in at the boundary between two rounds, which the command held off for as
// long as it ran: this one runs until it is stopped.
func TestAMessageIsHeardWhileACommandRuns(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"printf '%s-%s\\n' half way; tail -f /dev/null","description":"measure it"}`}}},
		apptest.Reply{Text: "Yes: the measurement runs in the background."},
	)
	took := runHeard(t, w, "measure it", "are you working?")
	if took > 30*time.Second {
		t.Errorf("the session took %v: the message waited for the command", took)
	}
	reqs := w.Model.Requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests, want the turn's first and the one that carries the message", len(reqs))
	}
	next := string(reqs[1].Body)
	has(t, "the request after the message", next, "moved to the background as ", "where it is still running", "half-way", "are you working?")
	if at, msg := strings.Index(next, "moved to the background as "), strings.LastIndex(next, "are you working?"); at < 0 || msg < at {
		t.Errorf("the message does not come after the command's result")
	}
}

// A command that ends within the time a message may wait is left to end:
// the model has the result it asked for, and the message after it.
func TestAMessageWaitsForAShortCommand(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"sleep 1; printf '%s-%s\\n' all told","description":"count"}`}}},
		apptest.Reply{Text: "Yes: it is counted."},
	)
	runHeard(t, w, "count it", "are you working?")
	reqs := w.Model.Requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests, want two", len(reqs))
	}
	next := string(reqs[1].Body)
	has(t, "the request after the message", next, "all-told", "are you working?")
	hasNot(t, "the request after the message", next, "moved to the background")
}
