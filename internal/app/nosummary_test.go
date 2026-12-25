package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// plainLines is about size bytes of lines that hold word and their number.
func plainLines(word string, size int) string {
	var b strings.Builder
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, "%s line %04d holds plain words and nothing else at all\n", word, i)
	}
	return b.String()
}

// readsOf is a reply that reads the files of these names, all at once.
func readsOf(names ...string) apptest.Reply {
	var r apptest.Reply
	for _, name := range names {
		r.Calls = append(r.Calls, apptest.Call{ID: "c-" + name, Name: "Read", Args: fmt.Sprintf(`{"file_path":"%s.txt"}`, name)})
	}
	return r
}

// gnosh writes no summary by itself (spec/DECISIONS.md item 497), however a
// conversation comes to fill the model's window: only /compact asks for one.
// Each session here once ended in a summary, because the slide had nothing it
// could take: it took rounds of tool calls, and never the first or the newest.
func TestNoSummaryByItself(t *testing.T) {
	const window = 16000
	says := func(text string) apptest.Reply { return apptest.Reply{Text: text} }

	for _, s := range []struct {
		name    string
		prompts []string
		replies []apptest.Reply
		// last holds what the last request must hold of the conversation, and
		// gone what it must not.
		last, gone []string
	}{
		{
			// Twelve answers in words, of some 1,500 tokens each.
			name: "a talk without a tool call",
			prompts: func() (out []string) {
				for i := range 12 {
					out = append(out, fmt.Sprintf("question %d of twelve", i))
				}
				return out
			}(),
			replies: func() (out []apptest.Reply) {
				for i := range 12 {
					out = append(out, says(plainLines(fmt.Sprintf("answer%d", i), 6000)))
				}
				return out
			}(),
			last: []string{"question 11 of twelve", "answer10 line 0005"},
			gone: []string{"question 1 of twelve", "answer1 line 0005"},
		},
		{
			// The person's own words are what fills it.
			name: "long pastes",
			prompts: func() (out []string) {
				for i := range 8 {
					out = append(out, plainLines(fmt.Sprintf("paste%d", i), 9000))
				}
				return out
			}(),
			replies: func() (out []apptest.Reply) {
				for i := range 8 {
					out = append(out, says(fmt.Sprintf("read paste %d", i)))
				}
				return out
			}(),
			last: []string{"paste7 line 0005"},
			gone: []string{"paste1 line 0005", "read paste 1"},
		},
		{
			// Five files of a fifth of the window each, asked for at once.
			name:    "one round that fills it",
			prompts: []string{"read the five files"},
			replies: []apptest.Reply{readsOf("alpha", "bravo", "charlie", "delta", "echo"), says("Read.")},
			last:    []string{"read the five files", "alpha line 0005", "echo line 0005"},
		},
		{
			// The first round and the newest, and nothing between them.
			name:    "two rounds that fill it",
			prompts: []string{"read the four files"},
			replies: []apptest.Reply{readsOf("alpha", "bravo"), readsOf("charlie", "delta"), says("Read.")},
			last:    []string{"read the four files", "charlie line 0005", "delta line 0005"},
		},
		{
			// A long answer, a long paste after it, and a big read for it.
			name:    "words around one round",
			prompts: []string{"tell me all", plainLines("paste", 12000)},
			replies: []apptest.Reply{says(plainLines("answer", 24000)), readsOf("alpha"), says("Read.")},
			last:    []string{"paste line 0005", "alpha line 0005"},
		},
	} {
		t.Run(s.name, func(t *testing.T) {
			w := apptest.NewWorld(t)
			w.Model.SetWindow(window)
			for _, name := range []string{"alpha", "bravo", "charlie", "delta", "echo"} {
				w.Write(name+".txt", plainLines(name, 12000))
			}
			next := 0
			w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
				if isSummaryRequest(r) {
					t.Errorf("request %d asks for a summary", n)
					return &apptest.Reply{Text: "SUMMARY"}
				}
				if next == len(s.replies) {
					t.Errorf("request %d is one more than the session should make", n)
					return &apptest.Reply{Text: "(no more replies)"}
				}
				next++
				return &s.replies[next-1]
			})
			for i, p := range s.prompts {
				args := []string{"-p", p}
				if i > 0 {
					args = append([]string{"-c"}, args...)
				}
				r := run(t, w, args...).wantCode(t, 0)
				hasNot(t, "stderr", r.err, "summar")
			}
			if next != len(s.replies) {
				t.Errorf("the model gave %d of its %d replies", next, len(s.replies))
			}
			reqs := w.Model.Requests()
			for i, r := range reqs {
				if size := len(r.Body) / 4; size > window {
					t.Errorf("request %d is about %d tokens, and the window %d", i, size, window)
				}
			}
			body := string(reqs[len(reqs)-1].Body)
			has(t, "the last request", body, s.last...)
			hasNot(t, "the last request", body, s.gone...)
			checkSession(t, w, w.Sessions()[0])
		})
	}
}

// What does not fit ends its turn, and the prompt after it lets it go
// (spec/gnosh/frames.md section 8.10), wherever the turn before had stopped and
// whatever stands ahead of the first prompt. None of these sessions answered
// another prompt: every one was taken to be of the first turn, or what a
// command printed for one of the lines a session opens with.
func TestThePromptAfterGoesOut(t *testing.T) {
	const window = 16000
	long := plainLines("paste", 60000)
	// world's model answers its first request with first, and every other in
	// words.
	world := func(t *testing.T, first apptest.Reply) *apptest.World {
		w := apptest.NewWorld(t)
		w.Model.SetWindow(window)
		w.Allow("Bash")
		w.Write("alpha.txt", plainLines("alpha", 3000))
		w.Write("bravo.txt", plainLines("bravo", 48000))
		n := 0
		w.Model.Respond(func(int, apptest.Request) *apptest.Reply {
			if n++; n == 1 {
				return &first
			}
			return &apptest.Reply{Text: "Fine."}
		})
		return w
	}
	check := func(t *testing.T, w *apptest.World, gone string) {
		t.Helper()
		reqs := w.Model.Requests()
		body := string(reqs[len(reqs)-1].Body)
		has(t, "the last request", body, "never mind 1", "- Working directory: ")
		hasNot(t, "the last request", body, gone)
		if size := len(body) / 4; size > window {
			t.Errorf("the last request is about %d tokens, and the window %d", size, window)
		}
		checkSession(t, w, w.Sessions()[0])
	}

	t.Run("a turn cut in a round, and a prompt too long", func(t *testing.T) {
		w := world(t, readsOf("alpha"))
		run(t, w, "-p", "read alpha", "--max-turns", "1")
		has(t, "stderr", run(t, w, "-c", "-p", long).wantCode(t, 1).err, "The prompt is about ")
		for i := range 2 {
			run(t, w, "-c", "-p", fmt.Sprintf("never mind %d", i)).wantCode(t, 0)
		}
		check(t, w, "paste line 0005")
	})
	t.Run("a round cut short, and a smaller window", func(t *testing.T) {
		w := world(t, readsOf("bravo"))
		w.Model.SetWindow(100000)
		run(t, w, "-p", "read bravo", "--max-turns", "1")
		w.Model.SetWindow(window)
		for i := range 2 {
			run(t, w, "-c", "-p", fmt.Sprintf("never mind %d", i)).wantCode(t, 0)
		}
		check(t, w, "bravo line 0005")
	})

	held := make(chan struct{})
	reading := readsOf("alpha")
	reading.Text, reading.Hold = "I read alpha first.", held
	say := func(ctx context.Context, c SessionControls, text string) {
		_, _ = c.Submit(agent.Prompt{Text: text})
		_ = c.Wait(ctx)
	}
	for _, tt := range []struct {
		name  string
		first apptest.Reply
		play  func(ctx context.Context, c SessionControls, f *scripted)
		ends  []agent.EndReason // of the turns before the two short prompts
		gone  string
	}{
		{
			name:  "a turn stopped in a command, and a prompt too long",
			first: apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"echo begun; sleep 30","description":"wait"}`}}},
			play: func(ctx context.Context, c SessionControls, f *scripted) {
				_, _ = c.Submit(agent.Prompt{Text: "run it"})
				find(f, "the command's start", func(*agent.ToolStartEvent) bool { return true })
				c.Interrupt()
				_ = c.Wait(ctx)
				say(ctx, c, long)
			},
			ends: []agent.EndReason{agent.EndStopped, agent.EndFailed},
			gone: "paste line 0005",
		},
		{
			name:  "a prompt too long typed into a turn",
			first: reading,
			play: func(ctx context.Context, c SessionControls, f *scripted) {
				_, _ = c.Submit(agent.Prompt{Text: "read alpha"})
				find(f, "the first piece of the held reply", func(*agent.TextEvent) bool { return true })
				_, _ = c.Submit(agent.Prompt{Text: long})
				find(f, "the prompt in the queue", func(e *agent.QueueEvent) bool { return len(e.Queued) == 1 })
				close(held)
				_ = c.Wait(ctx)
			},
			ends: []agent.EndReason{agent.EndFailed},
			gone: "paste line 0005",
		},
		{
			name:  "what the person's commands printed ahead of the first prompt",
			first: apptest.Reply{Text: "Fine."},
			play: func(_ context.Context, c SessionControls, f *scripted) {
				for i := range 3 {
					for c.Shell(fmt.Sprintf("head -c 25000 bravo.txt; echo printed %d", i)) != nil { // the one before is not over yet
						time.Sleep(2 * time.Millisecond)
					}
					find(f, "what the command printed", func(e *agent.NoteEvent) bool {
						return strings.Contains(e.Note.Text, fmt.Sprintf("printed %d", i))
					})
				}
			},
			gone: "printed 0",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := world(t, tt.first)
			w.Settings(`{"options": {"respondToBashCommands": false}}`)
			front, r := attach(t, w, nil, func(ctx context.Context, c SessionControls, f *scripted) int {
				tt.play(ctx, c, f)
				for i := range 2 {
					say(ctx, c, fmt.Sprintf("never mind %d", i))
				}
				c.Quit("prompt_input_exit")
				return 0
			})
			r.wantCode(t, 0)
			var ends []agent.EndReason
			for _, ev := range front.events {
				if e, ok := ev.(*agent.TurnEndEvent); ok {
					ends = append(ends, e.Result.Reason)
				}
			}
			if want := append(slices.Clone(tt.ends), agent.EndCompleted, agent.EndCompleted); !slices.Equal(ends, want) {
				t.Errorf("the turns ended %v, want %v", ends, want)
			}
			check(t, w, tt.gone)
		})
	}
}

// A last resort can take the conversation's first prompt, a long paste here,
// but not the instruction files, the date and the folder that went out ahead
// of it: every request has those, once. The person and the model are told of
// the slide.
func TestWhatASessionOpensWithStays(t *testing.T) {
	const window = 16500
	lines := func(word string, size int) string {
		return strings.Repeat(word+" line: plain words and nothing else at all\n", size/50)
	}
	w := apptest.NewWorld(t)
	w.Model.SetWindow(window)
	w.Write("CLAUDE.md", "Answer every question in rhyme.\n")
	w.Write("alpha.txt", lines("alpha", 11000))
	w.Write("bravo.txt", lines("bravo", 11000))
	w.Write("small.txt", lines("small", 300))
	w.Model.Add(apptest.Reply{Text: "I have read it."}, readsOf("alpha", "bravo"), readsOf("small"), readsOf("small"), apptest.Reply{Text: "They are read."})
	run(t, w, "-p", lines("paste", 30000)).wantCode(t, 0)
	r := run(t, w, "-c", "-p", "read the three files").wantCode(t, 0)
	has(t, "stderr", r.err, "slid the oldest part of the conversation: about ")
	hasNot(t, "stderr", r.err, "summar", "changed on disk")

	var held []int
	for _, req := range w.Model.Requests() {
		body := string(req.Body)
		if n := len(req.Body) / 4; n > window {
			t.Errorf("a request is about %d tokens, and the window %d", n, window)
		}
		held = append(held, strings.Count(body, "Answer every question in rhyme."))
	}
	last := string(w.Model.Requests()[len(held)-1].Body)
	has(t, "the last request", last, "read the three files", "An earlier part of this conversation left your context to make room", "- Today: ", "- Working directory: ")
	hasNot(t, "the last request", last, "paste line: plain words")
	if got := fmt.Sprint(held); got != "[1 1 1 1 1]" {
		t.Errorf("the instructions are in the requests so many times: %v", held)
	}
	checkSession(t, w, w.Sessions()[0])
}
