package app

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// A model on a chat-completions server goes on from its own thinking at the
// next step of a turn, and in the next turn it is gone; a llama.cpp server
// is sent none.
func TestThinkingGoesBackWithinATurn(t *testing.T) {
	const thought = "The sum is in main.go, so I read that first."
	for _, c := range []struct {
		typ  string
		sent bool
	}{{"openai-compatible", true}, {"llamacpp", false}} {
		w := apptest.NewWorld(t,
			apptest.Reply{Thinking: thought, Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"echo 4","description":"add"}`}}},
			apptest.Reply{Text: "It is 4."},
			apptest.Reply{Text: "Nothing else."})
		w.Settings(`{"providers": {"it": {"type": "` + c.typ + `", "baseUrl": "` + w.Model.URL + `"}}, "model": "it/test-model"}`)
		w.Allow("Bash")
		run(t, w, "-p", "add it up").wantCode(t, 0)
		run(t, w, "-c", "-p", "anything else?").wantCode(t, 0)
		reqs := w.Model.Requests()
		if len(reqs) != 3 {
			t.Fatalf("%s: %d requests, want 3", c.typ, len(reqs))
		}
		if c.sent {
			has(t, c.typ+", the step after", string(reqs[1].Body), thought)
		} else {
			hasNot(t, c.typ+", the step after", string(reqs[1].Body), thought)
		}
		hasNot(t, c.typ+", the next turn", string(reqs[2].Body), thought)
	}
}

// However long one step's thinking is, the turn goes on: it goes back to the
// model where there is room for it, and is left out where there is none. What a
// server refuses is not counted either.
func TestALongThoughtDoesNotEndTheTurn(t *testing.T) {
	const window = 16000
	for _, c := range []struct {
		name, typ string
		size      int // of the long thought, in bytes
		refused   bool
		makesRoom bool // gnosh makes room by itself
		sent      bool
	}{
		{"it fits", "openai-compatible", 24000, false, true, true},
		{"it does not", "openai-compatible", 42000, false, true, false},
		{"it does not, and gnosh makes no room by itself", "openai-compatible", 42000, false, false, false},
		{"it fills the window", "openai-compatible", 90000, false, true, false},
		{"the server is sent none", "llamacpp", 42000, false, true, false},
		{"the server refused it", "openai-compatible", 42000, true, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := apptest.NewWorld(t)
			if c.refused {
				no := apptest.Reply{Status: 400, Body: `{"error":{"message":"property 'reasoning_content' is unsupported","type":"invalid_request_error"}}`}
				w.Model.Add(thinks("c0", 10), no, no)
			}
			w.Model.Add(thinks("c1", c.size), thinks("c2", 10), apptest.Reply{Text: "It is 4."})
			w.Model.SetWindow(window)
			w.Settings(fmt.Sprintf(`{"providers": {"it": {"type": "%s", "baseUrl": "%s"}}, "models": {"it/test-model": {"contextWindow": %d}}, "model": "it/test-model", "options": {"autoCompactEnabled": %v}}`, c.typ, w.Model.URL, window, c.makesRoom))
			w.Allow("Bash")
			r := run(t, w, "-p", "add it up").wantCode(t, 0)
			has(t, "stdout", r.out, "It is 4.")
			reqs := w.Model.Requests()
			last := reqs[len(reqs)-1]
			if got := strings.Contains(string(last.Body), "thought line 0005"); got != c.sent {
				t.Errorf("the long thought went back: %v, want %v", got, c.sent)
			}
			has(t, "the last request", string(last.Body), "add it up")
			results, want := 0, 2
			for _, m := range last.Messages() {
				if m["role"] == "tool" {
					results++
				}
			}
			if c.refused {
				want = 3 // the short thought's too
			}
			if results != want {
				t.Errorf("the last request holds the results of %d rounds, want %d", results, want)
			}
			if last.In > window {
				t.Errorf("the last request is %d tokens, and the window %d", last.In, window)
			}
		})
	}
}

// A thought there is no room for takes no rounds with it: the turn keeps those
// before it, and goes on without its thinking. Nor does one that a turn holds
// which was halted, and is gone on with in the session opened again.
func TestALongThoughtTakesNoRoundsWithIt(t *testing.T) {
	const rounds = 6
	for _, c := range []struct {
		size int
		next string // the prompt that a halted turn is gone on with
	}{{10, ""}, {42000, ""}, {60000, ""}, {16000, "go on"}, {16000, plainLines("paste", 12000)}, {42000, "go on"}} {
		w := thinkingWorld(t, 16000)
		w.Model.Add(counts(rounds)...)
		w.Model.Add(thinks("long", c.size), thinks("c1", 10), thinks("c2", 10), apptest.Reply{Text: "It is 4."})
		args := []string{"-p", "add it up"}
		if c.next != "" {
			run(t, w, "-p", "add it up", "--max-turns", fmt.Sprint(rounds+1))
			args = []string{"-c", "-p", c.next}
		}
		r := run(t, w, args...).wantCode(t, 0)
		has(t, "stdout", r.out, "It is 4.")
		for n, req := range w.Model.Requests()[rounds:] {
			what := fmt.Sprintf("request %d, the thought %d bytes, gone on with %.10q", n, c.size, c.next)
			for i := range rounds {
				has(t, what, string(req.Body), fmt.Sprintf(`round%d\n1\n2`, i))
			}
			hasNot(t, what, string(req.Body), "thought line 0005")
		}
	}
}

// A server that keeps what it has read reads all that follows the first thing to
// leave again. In a turn of one todo that is for a tenth of the window, or for
// more room than it reads, however long the thoughts are.
func TestTheRoomIsWorthWhatIsReadAgain(t *testing.T) {
	const window = 32000
	for _, size := range []int{60, 1000, 4000, 14000} {
		w := thinkingWorld(t, window)
		replies := counts(60)
		for i := range replies {
			replies[i].Thinking = plainLines("thought", size)
		}
		w.Model.Add(append(replies, apptest.Reply{Text: "It is 4."})...)
		run(t, w, "-p", "add it up").wantCode(t, 0)
		reqs, anew := w.Model.Requests(), 0
		for n, r := range reqs[1:] {
			if goesOn(r, reqs[n]) {
				continue
			}
			anew++
			now := r.Messages()
			again, err := json.Marshal(now[same(r, reqs[n]) : len(now)-2]) // (all but the newest round)
			if err != nil {
				t.Fatal(err)
			}
			// (A twelfth of the window, and a twentieth more than the room, as what
			// leaves is estimated.)
			if read, room := len(again)/4, window*8/10-r.In; room < window/12 && read > room+window/20 {
				t.Errorf("thoughts of %d bytes: request %d has the server read %d tokens again for %d of room", size, n+1, read, room)
			}
		}
		if anew == 0 {
			t.Errorf("thoughts of %d bytes: no room was made", size)
		}
	}
}

// same is how many messages a request begins with as the one before it did.
func same(r, before apptest.Request) int {
	n, old, now := 0, before.Messages(), r.Messages()
	for n < min(len(old), len(now)) && reflect.DeepEqual(old[n], now[n]) {
		n++
	}
	return n
}

// goesOn reports whether a request begins with all the messages of the one
// before it.
func goesOn(r, before apptest.Request) bool {
	return same(r, before) == len(before.Messages())
}

// wantsThinking has a server refuse a request with a reply in it that lacks the
// field of the model's own thinking, or has nothing there, as the APIs of
// DeepSeek and Kimi do in a conversation with tools (spec/DECISIONS.md item
// 498). It counts them in refused, and leaves the others to the script.
func wantsThinking(refused *int) func(int, apptest.Request) *apptest.Reply {
	return func(_ int, r apptest.Request) *apptest.Reply {
		for i, m := range r.Messages() {
			if m["role"] == "assistant" && (m["reasoning_content"] == nil || m["reasoning_content"] == "") {
				*refused++
				return &apptest.Reply{Status: 400, Body: fmt.Sprintf(`{"error":{"message":"thinking is enabled but reasoning_content is missing in assistant tool call message at index %d","type":"invalid_request_error"}}`, i)}
			}
		}
		return nil
	}
}

// Such a server refuses a session once, whatever becomes of it: turns that are
// over, whose thinking it is sent from then on, room that is made, and the
// session opened again, which learns it anew. Turns may end in the same words, or
// after the same thought.
func TestAServerThatWantsTheThinkingInEveryReply(t *testing.T) {
	for name, end := range map[string]func(turn int) apptest.Reply{
		"the same words": func(int) apptest.Reply { return apptest.Reply{Text: "Nothing new."} },
		"the same thought": func(turn int) apptest.Reply {
			return apptest.Reply{Thinking: "Done.", Text: fmt.Sprintf("Answer %d.", turn)}
		},
	} {
		t.Run(name, func(t *testing.T) { wantsThinkingInEveryReply(t, end) })
	}
}

func wantsThinkingInEveryReply(t *testing.T, end func(turn int) apptest.Reply) {
	const window = 16000
	w := thinkingWorld(t, window)
	var refused int
	w.Model.Respond(wantsThinking(&refused))
	for turn, rounds := range []int{3, 3, 14, 3} {
		for i := range rounds {
			w.Model.Add(apptest.Reply{Thinking: plainLines(fmt.Sprint("turn", turn), 1200), Calls: []apptest.Call{{ID: fmt.Sprintf("t%dr%d", turn, i), Name: "Bash", Args: `{"command":"seq 1 400","description":"count"}`}}})
		}
		w.Model.Add(end(turn))
	}
	o := testOptions(w, "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose")
	o.Stdin = strings.NewReader(`{"type":"user","message":{"role":"user","content":"one"}}
{"type":"user","message":{"role":"user","content":"two"},"priority":"later"}
{"type":"user","message":{"role":"user","content":"three"},"priority":"later"}
`)
	o.StdinIsTerminal = false
	r := runWith(t, t.Context(), o).wantCode(t, 0)
	has(t, "stdout", r.out, end(0).Text, end(1).Text, end(2).Text)
	if refused != 1 {
		t.Errorf("three turns were refused %d times, want once", refused)
	}
	has(t, "stdout", run(t, w, "-c", "-p", "four").wantCode(t, 0).out, end(3).Text)
	if refused != 2 {
		t.Errorf("the session opened again was refused %d times, want once", refused-1)
	}
	var took []apptest.Request
	for _, r := range w.Model.Requests() {
		if r.Reply.Status == 0 {
			took = append(took, r)
		}
		if r.In > window {
			t.Errorf("a request is %d tokens, and the window %d", r.In, window)
		}
	}
	if len(took) != 27 {
		t.Fatalf("%d requests were answered, want 27", len(took))
	}
	hasNot(t, "the first request of the second turn", string(took[4].Body), "turn0 line")
	if !goesOn(took[8], took[7]) {
		t.Error("the third turn does not begin as the second ended")
	}
	has(t, "its first request", string(took[8].Body), "turn1 line")
	hasNot(t, "the session opened again", string(took[23].Body), "turn2 line")
}

// A model that takes a turn over, from one whose server went away, is sent none
// of the other's thinking before an answer of its own has named the field, and
// none of it later either: each of its requests begins as the one before. So it
// is on a server that wants the field in every reply.
func TestAModelThatTakesATurnOver(t *testing.T) {
	for _, wants := range []bool{false, true} {
		w := apptest.NewWorld(t, thinks("a1", 900), thinks("a2", 900))
		w.Model.Respond(func(n int, _ apptest.Request) *apptest.Reply {
			if n < 2 {
				return nil
			}
			return &apptest.Reply{Status: 503, Body: `{"error":{"message":"overloaded","type":"unavailable_error"}}`}
		})
		second := apptest.NewModel(t, thinks("b1", 60), thinks("b2", 60), thinks("b3", 60), apptest.Reply{Text: "It is 4."})
		var refused, want int
		if wants {
			second.Respond(wantsThinking(&refused))
			want = 1
		}
		w.Settings(fmt.Sprintf(`{"providers": {"it": {"type": "openai-compatible", "baseUrl": "%s"}, "two": {"type": "openai-compatible", "baseUrl": "%s"}}, "model": "it/test-model", "fallbackModel": ["two/test-model"]}`, w.Model.URL, second.URL))
		w.Allow("Bash")
		has(t, "stdout", run(t, w, "-p", "add it up").wantCode(t, 0).out, "It is 4.")
		took := second.Requests()[want:]
		if refused != want || len(took) != 4 {
			t.Fatalf("the second model wants every reply's: %v; it refused %d requests, want %d, and took %d, want 4", wants, refused, want, len(took))
		}
		for n, r := range took {
			if n > 0 && !goesOn(r, took[n-1]) {
				t.Errorf("the second model wants every reply's: %v; its request %d does not begin as the one before", wants, n)
			}
			hasNot(t, fmt.Sprint("its request ", n), string(r.Body), "thought line 0005")
		}
		has(t, "its last request", string(took[3].Body), "thought line 0000")
	}
}

// counts is n replies that each run a command of some 500 tokens' output, which
// begins with round and the reply's number.
func counts(n int) []apptest.Reply {
	var out []apptest.Reply
	for i := range n {
		out = append(out, apptest.Reply{Thinking: "short", Calls: []apptest.Call{{ID: fmt.Sprint("r", i), Name: "Bash", Args: fmt.Sprintf(`{"command":"echo round%d; seq 1 400","description":"count"}`, i)}}})
	}
	return out
}

// thinks is a reply that thinks this many bytes, more or less, and runs a
// command.
func thinks(id string, size int) apptest.Reply {
	return apptest.Reply{Thinking: plainLines("thought", size), Calls: []apptest.Call{{ID: id, Name: "Bash", Args: `{"command":"echo 4","description":"add"}`}}}
}

// thinkingWorld is a session's world with a model of window tokens on a
// chat-completions server, and five files of some 3,000 tokens each.
func thinkingWorld(t *testing.T, window int) *apptest.World {
	w := apptest.NewWorld(t)
	w.Model.SetWindow(window)
	w.Settings(fmt.Sprintf(`{"providers": {"it": {"type": "openai-compatible", "baseUrl": "%s"}}, "models": {"it/test-model": {"contextWindow": %d}}, "model": "it/test-model"}`, w.Model.URL, window))
	w.Allow("Bash")
	for _, name := range []string{"alpha", "bravo", "charlie", "delta", "echo"} {
		w.Write(name+".txt", plainLines(name, 12000))
	}
	return w
}

// Sessions at random, closed and opened again, with a model that thinks a little
// or a great deal, on servers of every kind: ones whose chat template keeps the
// thinking they are sent, leaves it out, or keeps what follows the last user
// message; ones that refuse it, or a reply without it; and ones that count
// nothing. No request is over the window, and no turn fails.
func TestThinkingOnServersOfEveryKind(t *testing.T) {
	const window = 16000
	for seed := range uint64(60) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewPCG(seed, 11))
			keeps := []string{"all", "none", "what follows"}[rng.IntN(3)]
			refuses, counts := rng.IntN(5) == 0, rng.IntN(5) > 0
			wants, refused := wantsThinking(new(int)), !refuses && rng.IntN(3) == 0
			story := []string{fmt.Sprintf("the server keeps %s, refuses it: %v, or a reply without it: %v, counts: %v", keeps, refuses, refused, counts)}
			tell := func(format string, args ...any) { story = append(story, fmt.Sprintf(format, args...)) }
			w := thinkingWorld(t, window)
			w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
				if no := wants(n, r); refused && no != nil {
					return no
				}
				size, words := len(r.Body), 0
				for i, m := range r.Messages() {
					if m["role"] == "user" {
						words = i
					}
				}
				for i, m := range r.Messages() {
					v, ok := m["reasoning_content"].(string)
					if ok && refuses {
						return &apptest.Reply{Status: 400, Body: `{"error":{"message":"property 'reasoning_content' is unsupported","type":"invalid_request_error"}}`}
					}
					if ok && (keeps == "none" || keeps == "what follows" && i < words) {
						b, _ := json.Marshal(v)
						size -= len(`"reasoning_content":,`) + len(b)
					}
				}
				size /= 4
				tell("request %d, %d tokens", n, size)
				if size > window {
					t.Errorf("request %d is %d tokens by the server's count, and the window %d", n, size, window)
				}
				rep := apptest.Reply{}
				switch k := rng.IntN(12); {
				case k < 5:
					rep.Calls = []apptest.Call{{ID: fmt.Sprint("c", n), Name: "Bash", Args: fmt.Sprintf(`{"command":"seq 1 %d","description":"count"}`, []int{4, 400, 1500}[rng.IntN(3)])}}
				case k < 9:
					rep = readsOf([]string{"alpha", "bravo", "charlie", "delta", "echo"}[:1+rng.IntN(5)]...)
				default:
					rep.Text = plainLines("answer", []int{20, 400, 6000}[rng.IntN(3)])
				}
				rep.Thinking = plainLines("thought", []int{10, 10, 2000, 8000, 24000, 44000}[rng.IntN(6)])
				tell("  thinks %d bytes, says %d, calls %d tools", len(rep.Thinking), len(rep.Text), len(rep.Calls))
				rep.Out = 1
				if counts {
					rep.In, rep.Out = size, 1+len(rep.Text+rep.Thinking)/4
				}
				return &rep
			})
			for i := range 5 {
				prompt := []string{"go on", plainLines("paste", 9000)}[rng.IntN(2)]
				args := []string{"-p", prompt, "--max-turns", fmt.Sprint(1 + rng.IntN(9))}
				if i > 0 {
					args = append(args, "-c")
				}
				tell("%.40q and %s", prompt, args[2:])
				r := run(t, w, args...)
				for _, bad := range []string{"The turn failed", "treats its window as", "internal error"} {
					if strings.Contains(r.out+r.err, bad) {
						t.Errorf("it ended with code %d: %s", r.code, clip(r.err))
					}
				}
			}
			if t.Failed() {
				t.Log(strings.Join(story, "\n"))
			}
		})
	}
}
