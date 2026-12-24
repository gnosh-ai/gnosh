package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// gnosh writes no summary by itself (spec/DECISIONS.md item 497), however a
// conversation comes to fill the model's window: only /compact asks for one.
// Each session here once ended in a summary, because the slide had nothing it
// could take: it took rounds of tool calls, and never the first or the newest.
func TestNoSummaryByItself(t *testing.T) {
	const window = 16000
	plain := func(word string, size int) string {
		var b strings.Builder
		for i := 0; b.Len() < size; i++ {
			fmt.Fprintf(&b, "%s line %04d holds plain words and nothing else at all\n", word, i)
		}
		return b.String()
	}
	reads := func(names ...string) apptest.Reply {
		var r apptest.Reply
		for _, name := range names {
			r.Calls = append(r.Calls, apptest.Call{ID: "c-" + name, Name: "Read", Args: fmt.Sprintf(`{"file_path":"%s.txt"}`, name)})
		}
		return r
	}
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
					out = append(out, says(plain(fmt.Sprintf("answer%d", i), 6000)))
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
					out = append(out, plain(fmt.Sprintf("paste%d", i), 9000))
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
			replies: []apptest.Reply{reads("alpha", "bravo", "charlie", "delta", "echo"), says("Read.")},
			last:    []string{"read the five files", "alpha line 0005", "echo line 0005"},
		},
		{
			// The first round and the newest, and nothing between them.
			name:    "two rounds that fill it",
			prompts: []string{"read the four files"},
			replies: []apptest.Reply{reads("alpha", "bravo"), reads("charlie", "delta"), says("Read.")},
			last:    []string{"read the four files", "charlie line 0005", "delta line 0005"},
		},
		{
			// A long answer, a long paste after it, and a big read for it.
			name:    "words around one round",
			prompts: []string{"tell me all", plain("paste", 12000)},
			replies: []apptest.Reply{says(plain("answer", 24000)), reads("alpha"), says("Read.")},
			last:    []string{"paste line 0005", "alpha line 0005"},
		},
	} {
		t.Run(s.name, func(t *testing.T) {
			w := apptest.NewWorld(t)
			w.Model.SetWindow(window)
			for _, name := range []string{"alpha", "bravo", "charlie", "delta", "echo"} {
				w.Write(name+".txt", plain(name, 12000))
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

// A last resort can take the conversation's first prompt, a long paste here,
// but not the instruction files, the date and the folder that went out ahead
// of it: every request has those, once. The person and the model are told of
// the slide.
func TestWhatASessionOpensWithStays(t *testing.T) {
	const window = 16000
	lines := func(word string, size int) string {
		return strings.Repeat(word+" line: plain words and nothing else at all\n", size/50)
	}
	w := apptest.NewWorld(t)
	w.Model.SetWindow(window)
	w.Write("CLAUDE.md", "Answer every question in rhyme.\n")
	w.Write("alpha.txt", lines("alpha", 11000))
	w.Write("bravo.txt", lines("bravo", 11000))
	w.Write("small.txt", lines("small", 300))
	read := func(names ...string) (r apptest.Reply) {
		for _, name := range names {
			r.Calls = append(r.Calls, apptest.Call{ID: "c-" + name, Name: "Read", Args: `{"file_path":"` + name + `.txt"}`})
		}
		return r
	}
	w.Model.Add(apptest.Reply{Text: "I have read it."}, read("alpha", "bravo"), read("small"), read("small"), apptest.Reply{Text: "They are read."})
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
