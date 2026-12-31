package memjoin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The tests of the look a session takes at what an older gnosh closed
// (relook.go; spec/DECISIONS.md item 472). Jae, 19 December 2026, told that
// his chat would idle on after the update until he typed his order again:
// "are you saying i should just redo the prompt? why can't it figure it out
// on its own to keep going after an upgrade".

// What the tests type, and what the person is told.
const (
	relookQuestion = "what does the flaky import test check?"
	relookTaken    = "Taken up again as a standing order: \"" + standOrder + "\""
)

// older makes the world's join a gnosh whose check is a generation behind,
// and newer this gnosh's, which runs its look as the session opens.
func (w *world) older() {
	w.tune = func(o *Options) { o.checkGen = checkGen - 1 }
}

func (w *world) newer() {
	w.tune = func(o *Options) { o.relook = func(look func()) { look() } }
}

// An order to keep working that an older gnosh's check closed, as done
// after a turn of work, is taken up again by the session itself when a
// newer gnosh opens it: the check is shown the messages closed before with
// what the person typed since, the order is found standing, opened again in
// mem and held as one, the person is told, and the session's own work is
// held to it. A question closed with it stays closed. And the session
// looks once: opened again, it asks nothing.
func TestStandingOrderAnOlderGnoshClosedIsTakenUpAgain(t *testing.T) {
	w := newWorld(t,
		says("On it: I keep going through the backlog."),
		says("It checks that two imports of one file do not race."),
		says("Nothing is open.\n\nAWAY_IDLE"),
		says("I ran the backlog's tests again: they pass, and the next item is the flaky import."),
	)
	w.Settings(`{"options": {"awayAfter": 60}}`)
	var looks []apptest.Request
	turn := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideRelook {
			// The look names the order, and no other message.
			looks = append(looks, r)
			for _, name := range checked(r) {
				if strings.Contains(name, "keep") {
					return &apptest.Reply{Text: `{"standing": ["` + name + `"]}`}
				}
			}
			return &apptest.Reply{Text: `{"standing": []}`}
		}
		if kind != sideAsks {
			return nil
		}
		turn++
		switch turn {
		case 1:
			// The older gnosh's check has no verdict for an order with no
			// end: the turn worked, so it is done.
			return verdicts(r, "done", "the agent went through the backlog")
		case 2:
			return verdicts(r, "answered", "the reply says what the test checks")
		}
		// The session's own turn under the newer gnosh: the order stands.
		return verdicts(r, "standing", standWhy)
	}

	// The older gnosh: the order is closed as done, and the question as
	// answered.
	w.older()
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, standOrder)
		f.say(ctx, c, relookQuestion)
		c.Quit("prompt_input_exit")
		return 0
	})
	res.wantCode(t, 0)
	path := w.Sessions()[0]
	if open := w.askBookOf(path); len(open) != 0 {
		t.Fatalf("under the older gnosh, the record of open asks: %v, want none: its check closed the order", open)
	}
	if len(looks) != 0 {
		t.Fatalf("the older gnosh took %d looks", len(looks))
	}

	// The newer gnosh opens the session: it looks, and takes the order up.
	w.newer()
	clk := &askClock{now: time.Now().Add(time.Hour)}
	var bookAtOpen []map[string]any
	var toldAtOpen string
	f, res := w.attachAt(clk.Now, func(ctx context.Context, c app.SessionControls, f *front) int {
		bookAtOpen = w.askBookOf(path)
		// (The line reaches the front end a moment after the look has put
		// the order in the book.)
		for deadline := time.Now().Add(10 * time.Second); !strings.Contains(strings.Join(f.noticed(0), "\n"), relookTaken) && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
		toldAtOpen = strings.Join(f.noticed(0), "\n")
		clk.add(6 * time.Minute)
		c.Away()
		if err := c.Wait(ctx); err != nil {
			t.Errorf("the session's own turn: %v", err)
		}
		c.Quit("prompt_input_exit")
		return 0
	}, "-c")
	res.wantCode(t, 0)
	w.script.done()

	if len(looks) != 1 {
		t.Fatalf("the newer gnosh took %d looks as it opened the session, want 1", len(looks))
	}
	shown := lastUserOf(looks[0])
	has(t, "what the look was shown", shown, standOrder, relookQuestion, "the user: "+standOrder, "the user: "+relookQuestion,
		// each of the person's messages after the reply it answered,
		"the agent: On it: I keep going through the backlog.\nthe user: "+relookQuestion)
	hasNot(t, "what the look was shown", shown, "two imports of one file")
	if len(bookAtOpen) != 1 || bookAtOpen[0]["standing"] != true || bookAtOpen[0]["words"] != standOrder || !strings.Contains(bookAtOpen[0]["found"].(string), "the gnosh before an update had closed") {
		t.Fatalf("as the newer gnosh opened the session, the record of open asks: %v, want the order alone, standing", bookAtOpen)
	}
	has(t, "what the person was told as the session opened", toldAtOpen, relookTaken, "The gnosh before this update had closed it; it stands until you tell the agent to stop.")
	if n := strings.Count(strings.Join(f.noticed(0), "\n"), relookTaken); n != 1 {
		t.Errorf("the person was told %d times that the order was taken up again, want once", n)
	}

	// The session's own work is held to it: its prompt names the order,
	// and a turn of it that finds nothing worth doing is sent back.
	reqs := w.script.requests()
	if len(reqs) != 4 {
		t.Fatalf("the session made %d requests, want 4: two under the older gnosh, the session's own turn and its send-back", len(reqs))
	}
	away := lastUser(t, reqs[2])
	has(t, "the prompt of the session's own work", away, standAway, standOrder)
	has(t, "the send-back of the session's own turn", lastUser(t, reqs[3]), standNudge, standOrder)

	// Opened again, it looks no more: its book names this gnosh's check.
	_, res = w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		c.Quit("prompt_input_exit")
		return 0
	}, "-c")
	res.wantCode(t, 0)
	if len(looks) != 1 {
		t.Errorf("the session looked again as it was opened once more: %d looks", len(looks))
	}
	if open := w.askBookOf(path); len(open) != 1 || open[0]["standing"] != true {
		t.Errorf("the record of open asks at the end: %v, want the order, standing", open)
	}
}

// What the look leaves closed: every message it does not name, a name it
// gives that is none of the messages shown, and a standing order the
// person's own word ended, which it is not even shown.
func TestLookAtWhatAnOlderGnoshClosedOpensNothingElse(t *testing.T) {
	w := newWorld(t,
		says("On it: I keep going through the backlog."),
		says("Stopped."),
		says("It checks that two imports of one file do not race."),
	)
	var looks []apptest.Request
	order := ""
	turn := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind == sideRelook {
			// A look that names what it was not shown: the order their word
			// ended, and a message that is none of the session's.
			looks = append(looks, r)
			return &apptest.Reply{Text: `{"standing": ["` + order + `", "asked-no-such-message"]}`}
		}
		if kind != sideAsks {
			return nil
		}
		turn++
		switch turn {
		case 1:
			// (A gnosh whose check knows a standing order, and whose book
			// does not yet name its generation: 1.17.0.)
			if names := checked(r); len(names) > 0 {
				order = names[0]
			}
			return verdicts(r, "standing", standWhy)
		case 2:
			return holdVerdicts(r, func(i int, name string) (string, string, string) {
				if i == 0 {
					return "done", "", "the agent stopped"
				}
				return "done", "", "the user said the agent can stop now"
			})
		}
		return verdicts(r, "answered", "the reply says what the test checks")
	}
	w.older()
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, standOrder)
		f.say(ctx, c, standStop)
		f.say(ctx, c, relookQuestion)
		c.Quit("prompt_input_exit")
		return 0
	})
	res.wantCode(t, 0)
	has(t, "what the person was told under the older gnosh", strings.Join(f.noticed(0), "\n"), standEnded)
	path := w.Sessions()[0]

	w.newer()
	f, res = w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		c.Quit("prompt_input_exit")
		return 0
	}, "-c")
	res.wantCode(t, 0)
	w.script.done()
	if len(looks) != 1 {
		t.Fatalf("the newer gnosh took %d looks, want 1", len(looks))
	}
	// The order their word ended is not even shown; the word to stop and
	// the question are, and neither is opened again.
	shown := lastUserOf(looks[0])
	asks, _, _ := strings.Cut(shown, "What the user typed since")
	has(t, "the messages the look was shown", asks, standStop, relookQuestion)
	hasNot(t, "the messages the look was shown", asks, standOrder)
	if open := w.askBookOf(path); len(open) != 0 {
		t.Errorf("after the look, the record of open asks: %v, want none", open)
	}
	hasNot(t, "what the person was told by the newer gnosh", strings.Join(f.noticed(0), "\n"), "Taken up again")
}

// The messages a session's log shows closed: the ones a book of its open
// messages held and the newest holds no more, oldest first, and of those
// the newest few.
func TestClosedAsksOfASessionsLog(t *testing.T) {
	b := newBench(t, Options{}, nil)
	at := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	write := func(names ...string) {
		b.j.mu.Lock()
		b.j.asks.open = nil
		for _, n := range names {
			var k int
			for i, c := range "abcdefghijklmnopqrst" {
				if strings.HasSuffix(n, string(c)) {
					k = i
				}
			}
			b.j.asks.open = append(b.j.asks.open, askRecord{Name: n, Words: "words of " + n, At: at.Add(time.Duration(k) * time.Minute)})
		}
		b.j.mu.Unlock()
		b.j.keepAsks()
	}
	names := func(list []askRecord) string {
		var out []string
		for _, r := range list {
			out = append(out, r.Name)
		}
		return strings.Join(out, " ")
	}
	if got := closedAsks(b.ts.Entries(), b.ts.ID()); len(got) != 0 {
		t.Errorf("a log with no book has closed asks: %v", got)
	}
	write("asked-a", "asked-b")
	write("asked-b", "asked-c")
	write("asked-c")
	if got := names(closedAsks(b.ts.Entries(), b.ts.ID())); got != "asked-a asked-b" {
		t.Errorf("closed asks = %q, want a and b, oldest first", got)
	}
	// One that was closed and is open again is not closed.
	write("asked-a", "asked-c")
	if got := names(closedAsks(b.ts.Entries(), b.ts.ID())); got != "asked-b" {
		t.Errorf("closed asks = %q, want b alone", got)
	}
	// Only the newest few.
	var more []string
	for _, c := range "defghijklmnopqrs" {
		more = append(more, "asked-"+string(c))
	}
	write(more...)
	write()
	got := closedAsks(b.ts.Entries(), b.ts.ID())
	if len(got) != maxRelook || got[len(got)-1].Name != "asked-s" || got[0].Name != "asked-h" {
		t.Errorf("closed asks = %q, want the newest %d, h to s", names(got), maxRelook)
	}
	if got[0].Words != "words of asked-h" {
		t.Errorf("a closed ask is kept as %+v, want its words as its last book had them", got[0])
	}
	// A message that was a standing order when it left the book is no
	// message an older gnosh's check closed: the check that held it so
	// closes it at the person's word alone.
	b.j.mu.Lock()
	b.j.asks.open = []askRecord{{Name: "asked-y", Words: "keep working", At: at, Standing: true}, {Name: "asked-z", Words: "l", At: at}}
	b.j.mu.Unlock()
	b.j.keepAsks()
	write()
	for _, r := range closedAsks(b.ts.Entries(), b.ts.ID()) {
		if r.Name == "asked-y" {
			t.Errorf("a standing order that left the book is among the closed asks to look at")
		}
	}
	// The books of another session, which a branch carries, are not this
	// session's: their messages are that session's to take up.
	if got := closedAsks(b.ts.Entries(), "another-session"); len(got) != 0 {
		t.Errorf("a session with no book of its own has closed asks: %q", names(got))
	}
	// A message a rewind took back (takenBack) left the book with no check
	// closing it: its prompt is not in the conversation the look is given.
	// One whose prompt is there was closed.
	if _, err := b.ts.Append(transcript.Entry{Type: transcript.TypeUser, Message: core.UserText("v"),
		Extra: map[string]json.RawMessage{loopKey: json.RawMessage(`{"kind":"prompt","id":"p-v"}`)}}); err != nil {
		t.Fatal(err)
	}
	b.j.mu.Lock()
	b.j.asks.open = []askRecord{{Name: "asked-v", Words: "v", At: at.Add(time.Hour), Prompt: "p-v"}, {Name: "asked-w", Words: "w", At: at.Add(time.Hour), Prompt: "p-w"}}
	b.j.mu.Unlock()
	b.j.keepAsks()
	write()
	if got := names(closedAsks(b.ts.Entries(), b.ts.ID())); !strings.Contains(got, "asked-v") || strings.Contains(got, "asked-w") {
		t.Errorf("closed asks = %q, want v, whose prompt is in the conversation, and not w, whose is not", got)
	}
}

// bookOf reads the newest book of open messages in the session's file at
// path.
func (w *world) bookOf(path string) askBook {
	w.t.Helper()
	var b askBook
	for _, e := range w.session(path).Entries() {
		if e.Type == transcript.TypeMeta && e.Key == metaAsks {
			b = askBook{}
			if err := json.Unmarshal([]byte(e.Value), &b); err != nil {
				w.t.Fatalf("a book of open messages cannot be read: %v", err)
			}
		}
	}
	return b
}

// A session opened in plan mode, in which mem is not changed, does not
// look. What is to be looked at was fixed as this gnosh first opened the
// session and is kept in its book, and the look is made as the session is
// next opened.
func TestLookWaitsWhileMemMayNotBeChanged(t *testing.T) {
	w := newWorld(t, says("On it: I keep going through the backlog."))
	looks := 0
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideRelook:
			looks++
			return &apptest.Reply{Text: `{"standing": ["` + strings.Join(checked(r), `", "`) + `"]}`}
		case sideAsks:
			return verdicts(r, "done", "the agent went through the backlog")
		}
		return nil
	}
	w.older()
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, standOrder)
		c.Quit("prompt_input_exit")
		return 0
	})
	res.wantCode(t, 0)
	path := w.Sessions()[0]

	w.newer()
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		c.Quit("prompt_input_exit")
		return 0
	}, "-c", "--permission-mode", "plan")
	res.wantCode(t, 0)
	if looks != 0 {
		t.Errorf("a session opened in plan mode looked %d times", looks)
	}
	hasNot(t, "what the person was told in plan mode", strings.Join(f.noticed(0), "\n"), "Taken up again")
	if b := w.bookOf(path); b.Gen != checkGen || len(b.Look) != 1 || b.Look[0].Words != standOrder || len(b.Open) != 0 {
		t.Fatalf("after the open in plan mode, the book: %+v, want this gnosh's generation, the order still to look at and nothing open", b)
	}

	f, res = w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		c.Quit("prompt_input_exit")
		return 0
	}, "-c")
	res.wantCode(t, 0)
	w.script.done()
	if looks != 1 {
		t.Errorf("the session opened again looked %d times, want once", looks)
	}
	has(t, "what the person was told as the session was opened again", strings.Join(f.noticed(0), "\n"), relookTaken)
	if b := w.bookOf(path); len(b.Look) != 0 || len(b.Open) != 1 || !b.Open[0].Standing {
		t.Errorf("after the look, the book: %+v, want nothing left to look at and the order open, standing", b)
	}
}
