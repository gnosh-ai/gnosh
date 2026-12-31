package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// When a model server is read a conversation: when it does not hold the
// conversation, nothing is at work there, and a slot stands empty. A
// session knows its place on the server from the first look after a
// request of its own, and holds a slot that reads otherwise for lost.
func TestServerPlace(t *testing.T) {
	// A slot that sits idle counts the tokens it holds, and nothing of how
	// they were read (AI box 1, 9 December 2026).
	held := func(tokens int) core.SlotLoad { return core.SlotLoad{Prompt: tokens} }
	busy := func(prompt, read int) core.SlotLoad { return core.SlotLoad{Busy: true, Prompt: prompt, Read: read} }
	empty := core.SlotLoad{}
	const used = 97600
	type look struct {
		name string
		// ended is what ended since the look before: "turn" for a turn of
		// the session's, "read" for a reading it did by itself in which
		// the server read the conversation anew, "had" for one in which
		// the server read next to nothing, and "side" for a request
		// beside the session's own. size is the server's count of the
		// conversation, as its answer to a reading gave it.
		ended string
		size  int
		// after is how long after the look before this one is taken.
		after time.Duration
		slots []core.SlotLoad
		want  bool
	}
	const soon = 2 * time.Minute
	for _, c := range []struct {
		name  string
		looks []look
	}{
		// Box 1 on 9 December 2026: the session's turn ends, and the
		// server holds the conversation; the nightly update starts the
		// server again (the 53 tokens it is warmed with, two slots never
		// used); the session reads; the server holds the conversation.
		{"a server started again overnight", []look{
			{"after the turn", "turn", 0, soon, []core.SlotLoad{held(53), held(98100), empty}, false},
			{"hours later, nothing touched", "", 0, 13 * time.Hour, []core.SlotLoad{held(53), held(98100), empty}, false},
			{"the server was started again", "", 0, soon, []core.SlotLoad{held(53), empty, empty}, true},
			{"while the reading runs", "", 0, soon, []core.SlotLoad{held(53), busy(40000, 3000), empty}, false},
			{"after the reading", "read", 97650, soon, []core.SlotLoad{held(53), held(97651), empty}, false},
			{"and after", "", 0, soon, []core.SlotLoad{held(53), held(97651), empty}, false},
			{"started again the next night", "", 0, 24 * time.Hour, []core.SlotLoad{held(53), empty, empty}, true},
		}},
		{"a server started again twice within the hour", []look{
			{"after the turn", "turn", 0, soon, []core.SlotLoad{held(98100), empty}, false},
			{"started again", "", 0, soon, []core.SlotLoad{empty, empty}, true},
			{"after the reading", "read", 97650, 8 * time.Minute, []core.SlotLoad{held(97651), empty}, false},
			{"started again, twenty minutes on: the session rests", "", 0, 20 * time.Minute, []core.SlotLoad{empty, empty}, false},
			{"and still rests", "", 0, 30 * time.Minute, []core.SlotLoad{empty, empty}, false},
			{"the hour is over", "", 0, 12 * time.Minute, []core.SlotLoad{empty, empty}, true},
		}},
		// Two long conversations on one server: after a start again the
		// other session reads first, and its conversation, as long as this
		// one, is not taken for this one's.
		{"two conversations as long as each other", []look{
			{"after the turn", "turn", 0, soon, []core.SlotLoad{held(98100), held(101000), empty}, false},
			{"the server was started again, and the other session reads", "", 0, soon, []core.SlotLoad{busy(40000, 9000), empty, empty}, false},
			{"the other conversation is held, not this one", "", 0, soon, []core.SlotLoad{held(101000), empty, empty}, true},
			{"after this session's reading", "read", 97650, soon, []core.SlotLoad{held(101000), held(97651), empty}, false},
			{"the other session's next turn", "", 0, soon, []core.SlotLoad{held(101900), held(97651), empty}, false},
		}},
		// A server that gives a request the slot of a conversation that
		// begins as it does, and not an empty one: two sessions would read
		// turn and turn about. Each reads once in the hour.
		{"each session's reading takes the other's slot", []look{
			{"after the turn", "turn", 0, soon, []core.SlotLoad{held(98100), empty}, false},
			{"started again", "", 0, soon, []core.SlotLoad{empty, empty}, true},
			{"after the reading", "read", 97650, soon, []core.SlotLoad{held(97651), empty}, false},
			{"the other session's reading took the slot", "", 0, soon, []core.SlotLoad{held(101000), empty}, false},
			{"and holds it", "", 0, 40 * time.Minute, []core.SlotLoad{held(101000), empty}, false},
			{"the hour is over", "", 0, 20 * time.Minute, []core.SlotLoad{held(101000), empty}, true},
		}},
		{"its slot was given to another conversation, and one is free", []look{
			{"after the turn", "turn", 0, soon, []core.SlotLoad{held(98100), empty}, false},
			{"another conversation took the slot", "", 0, soon, []core.SlotLoad{held(30000), empty}, true},
		}},
		{"its slot was given away, and no slot is free", []look{
			{"after the turn", "turn", 0, soon, []core.SlotLoad{held(98100), held(12000)}, false},
			{"another conversation took the slot", "", 0, soon, []core.SlotLoad{held(30000), held(12000)}, false},
		}},
		{"a session that starts on a server that holds nothing of it", []look{
			{"its first look", "turn", 0, soon, []core.SlotLoad{held(53), empty, empty}, true},
		}},
		{"a session that starts again on a server that still holds it", []look{
			{"its first look", "turn", 0, soon, []core.SlotLoad{held(53), held(97000), empty}, false},
			{"later", "", 0, soon, []core.SlotLoad{held(53), held(97000), empty}, false},
		}},
		{"a server at work teaches nothing", []look{
			{"its own turn's last request still read", "turn", 0, soon, []core.SlotLoad{busy(98000, 97000), empty}, false},
			{"then held", "", 0, soon, []core.SlotLoad{held(98100), empty}, false},
			{"and still", "", 0, soon, []core.SlotLoad{held(98100), empty}, false},
		}},
		// The person stopped a turn while its prompt was read: the slot
		// holds as far as the server had come, and the session reads the
		// rest by itself.
		{"a turn stopped while its prompt was read", []look{
			{"after the turn", "turn", 0, soon, []core.SlotLoad{held(53), held(56600), empty}, true},
		}},
		// A prompt suggestion went into the conversation's slot and left
		// its own count there: the conversation is not lost.
		{"a request beside the session's own left another count", []look{
			{"after the turn", "turn", 0, soon, []core.SlotLoad{held(98100), empty}, false},
			{"after the suggestion", "side", 0, soon, []core.SlotLoad{held(98160), empty}, false},
			{"and after", "", 0, soon, []core.SlotLoad{held(98160), empty}, false},
			{"then the server is started again", "", 0, soon, []core.SlotLoad{empty, empty}, true},
		}},
		// The slot of another conversation was closer to the session's
		// count than its own, which held a long reply too. When the other
		// moves on the session reads, the server says it had the
		// conversation, and the place is learned by the server's count.
		{"another conversation's slot was taken for its own", []look{
			{"after the turn", "turn", 0, soon, []core.SlotLoad{held(96000), held(103000), empty}, false},
			{"the other session's turn", "", 0, soon, []core.SlotLoad{held(96400), held(103000), empty}, true},
			{"the server had it", "had", 103040, soon, []core.SlotLoad{held(96400), held(103041), empty}, false},
			{"the other session's next turn", "", 0, soon, []core.SlotLoad{held(97000), held(103041), empty}, false},
			{"the server is started again", "", 0, soon, []core.SlotLoad{empty, empty, empty}, true},
		}},
		// The server counts the conversation at 80k where the session
		// counts 97.6k: close enough to be the same thing.
		{"a server that counts otherwise", []look{
			{"after the turn", "turn", 0, soon, []core.SlotLoad{held(80000), empty}, false},
			{"later", "", 0, soon, []core.SlotLoad{held(80000), empty}, false},
		}},
		// A server whose counts say nothing (every slot reads as empty
		// whatever it holds): one reading, in which it reads next to
		// nothing, and then it is left alone until the session's next
		// turn, not read to at every look.
		{"a server whose counts cannot be gone by", []look{
			{"after the turn", "turn", 0, soon, []core.SlotLoad{empty, empty}, true},
			{"after the reading", "had", 97650, soon, []core.SlotLoad{empty, empty}, false},
			{"and at every look after", "", 0, 3 * time.Hour, []core.SlotLoad{empty, empty}, false},
			{"after the session's next turn", "turn", 0, soon, []core.SlotLoad{empty, empty}, true},
		}},
		{"no slots at all", []look{{"a look", "turn", 0, soon, nil, false}}},
	} {
		var p serverPlace
		now := time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC)
		for _, lk := range c.looks {
			now = now.Add(lk.after)
			switch lk.ended {
			case "turn":
				p.turnEnded(now)
			case "read":
				p.readingEnded(lk.size, true, now.Add(-time.Minute))
			case "had":
				p.readingEnded(lk.size, false, now.Add(-time.Minute))
			case "side":
				p.sideEnded(now)
			}
			if got := p.wanted(core.ServerLoad{Slots: lk.slots}, used, now); got != lk.want {
				t.Errorf("%s, %s: wanted is %v, want %v (place %+v)", c.name, lk.name, got, lk.want, p)
			}
		}
	}
}

// lastCount is what the scripted server counts the last request it was
// sent as: a quarter of its bytes, which is what it reports as read, and
// so about what the session counts its conversation as.
func lastCount(m *apptest.Model) int {
	reqs := m.Requests()
	if len(reqs) == 0 {
		return 0
	}
	return len(reqs[len(reqs)-1].Body) / 4
}

// rereading gives a session looks that come at once, and counts every
// conversation as long enough.
func rereading(o *Options) {
	o.RereadLook = 20 * time.Millisecond
	o.RereadLeast = 1
}

// What the session says when it has read its conversation to the server.
const (
	rereadSaid     = "The model server did not have this conversation in memory (as after a restart), so this session read it in while the server was free: "
	rereadSaidLast = " Your next prompt will not wait for that."
)

// isReading reports whether a request is a reading the session does by
// itself: the conversation, with the question of one word after it.
func isReading(r apptest.Request) bool {
	msgs := r.Messages()
	return len(msgs) > 0 && strings.Contains(apptest.Text(msgs[len(msgs)-1]), "Write the one word ok and nothing else.")
}

// A session that sits idle finds its model server started again (its slots
// hold nothing of the conversation) and reads the conversation to it by
// itself: the session's own next request, with a question of one word
// after it and one token asked for, so that the server keeps the reading
// for the person's next prompt. It says so once, and does not read again
// while the server holds the conversation.
func TestRereadWhenTheServerLostTheConversation(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."}, apptest.Reply{Text: "ok"}, apptest.Reply{Text: "Sure."})
	var read atomic.Bool
	w.Model.SetSlots(func() []apptest.Slot {
		if read.Load() {
			return []apptest.Slot{{Prompt: 53}, {Prompt: lastCount(w.Model)}, {}}
		}
		return []apptest.Slot{{Prompt: 53}, {}, {}}
	})
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		if n == 1 {
			read.Store(true)
		}
		return nil
	})
	s := sitWith(t, w, rereading)
	s.typeLine("say hi")
	s.see("Hi.")
	s.seeAnywhere(rereadSaid)
	s.seeAnywhere(rereadSaidLast)

	reqs := w.Model.Requests()
	if len(reqs) != 2 {
		t.Fatalf("the model server was sent %d requests, want the turn's and the reading's", len(reqs))
	}
	first, again := reqs[0].Messages(), reqs[1].Messages()
	// The reading is the conversation as the next request would send it:
	// what the turn sent, its reply, and then the question.
	if len(again) != len(first)+2 {
		t.Fatalf("the reading has %d messages after a turn of %d, want the turn's, its reply and the question", len(again), len(first))
	}
	for i := range first {
		a, _ := json.Marshal(first[i])
		b, _ := json.Marshal(again[i])
		if string(a) != string(b) {
			t.Errorf("message %d of the reading is not the conversation's:\n%s\n%s", i, a, b)
		}
	}
	if text := apptest.Text(again[len(again)-2]); text != "Hi." {
		t.Errorf("the reading's last message before its question is %q, want the reply", text)
	}
	if !isReading(reqs[1]) {
		t.Errorf("the reading's question is %q", apptest.Text(again[len(again)-1]))
	}
	asked := 0.0
	for _, key := range []string{"max_tokens", "max_completion_tokens"} {
		if v, ok := reqs[1].JSON[key].(float64); ok {
			asked = v
		}
	}
	if asked != 1 {
		t.Errorf("the reading asks for %v tokens, want one: %s", asked, reqs[1].Body)
	}
	// What is said is what the server read: its own count of the request.
	if want := rereadSaid + kTokens(lastCount(w.Model)) + " tokens in 0s." + rereadSaidLast; !strings.Contains(s.out.String(), want) {
		t.Errorf("the screen does not say %q:\n%s", want, s.out.String())
	}

	// The server holds the conversation now: nothing more is read, and
	// the person's next prompt is a turn like any other.
	time.Sleep(150 * time.Millisecond)
	if n := len(w.Model.Requests()); n != 2 {
		t.Fatalf("with the conversation held the session sent %d requests by itself, want none after the reading", n-1)
	}
	if n := strings.Count(s.out.String(), rereadSaid); n != 1 {
		t.Errorf("the reading was said %d times, want once", n)
	}
	s.typeLine("and again")
	s.see("Sure.")
}

// A session that is opened again has made no request, and reads its
// conversation to a server that does not hold it all the same, before the
// person has typed a word: after a machine was started again, the session
// that goes on there is one that was opened again.
func TestRereadAfterTheSessionIsOpenedAgain(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."}, apptest.Reply{Text: "ok"})
	// (A server that keeps its slots to itself: the first session reads
	// nothing by itself.)
	s := sitWith(t, w, rereading)
	s.typeLine("say hi")
	s.see("Hi.")
	s.typeLine("/exit")
	s.exit()
	if n := len(w.Model.Requests()); n != 1 {
		t.Fatalf("the first session sent %d requests, want its turn's alone", n)
	}

	var read atomic.Bool
	w.Model.SetSlots(func() []apptest.Slot {
		if read.Load() {
			return []apptest.Slot{{Prompt: lastCount(w.Model)}, {}}
		}
		return []apptest.Slot{{}, {}}
	})
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		read.Store(true)
		return nil
	})
	s = sitWith(t, w, rereading, "-c")
	s.seeAnywhere(rereadSaid)
	reqs := w.Model.Requests()
	if len(reqs) != 2 || !isReading(reqs[1]) {
		t.Fatalf("the session opened again sent %d requests, want the one reading", len(reqs)-1)
	}
	msgs := reqs[1].Messages()
	var said []string
	for _, m := range msgs {
		said = append(said, apptest.Text(m))
	}
	if all := strings.Join(said, "\n"); !strings.Contains(all, "say hi") || !strings.Contains(all, "Hi.") {
		t.Errorf("the reading does not hold the conversation of the session before:\n%s", all)
	}
	time.Sleep(150 * time.Millisecond)
	if n := len(w.Model.Requests()); n != 2 {
		t.Errorf("with the conversation held the session opened again sent %d requests by itself, want the one", n-1)
	}
}

// A reading the session does by itself gives way at once: to a request of
// somebody else's that turns up on the server, and to a prompt the person
// sends. Neither is said. The person's prompt names the slot the reading
// is in, so that the server holds it until that slot is free and goes on
// there from what was read: a server works on for a moment at a request
// whose asker has gone, and a request it placed in that moment would be
// read from its first token in another slot (slotname.go).
func TestRereadGivesWay(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."})
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	var mu sync.Mutex
	var (
		others   bool             // a request of another session's is at work
		inflight int              // readings whose asker is still there
		gone     bool             // a reading was dropped, and left what it had read in its slot
		looks    int              // how often the server was asked for its slots
		prompts  []map[string]any // the requests of the person's prompts after the first
	)
	arrived := make(chan int, 16)
	left := make(chan struct{}, 16)
	// The conversation's readings are in slot 1, another session's request
	// in slot 2.
	w.Model.SetSlots(func() []apptest.Slot {
		mu.Lock()
		defer mu.Unlock()
		looks++
		mine, other := apptest.Slot{}, apptest.Slot{}
		switch {
		case inflight > 0:
			mine = apptest.Slot{Busy: true, Prompt: 2048, Processed: 1000}
		case gone:
			mine = apptest.Slot{Prompt: 1000}
		}
		if others {
			other = apptest.Slot{Busy: true, Prompt: 900, Processed: 100}
		}
		return []apptest.Slot{{Prompt: 53}, mine, other}
	})
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		switch {
		case n == 0:
			return nil
		case !isReading(r):
			mu.Lock()
			prompts = append(prompts, r.JSON)
			mu.Unlock()
			return &apptest.Reply{Text: "Sure."}
		}
		// A reading: the server takes its time over it.
		return &apptest.Reply{Text: "ok ok", Hold: hold,
			Arrived: func() {
				mu.Lock()
				inflight++
				mu.Unlock()
				arrived <- n
			},
			Gone: func() {
				mu.Lock()
				inflight--
				gone = true
				mu.Unlock()
				left <- struct{}{}
			},
		}
	})
	s := sitWith(t, w, rereading)
	s.typeLine("say hi")
	s.see("Hi.")
	wait := func(ch <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(patience):
			t.Fatalf("%s", what)
		}
	}
	began := func(what string) {
		t.Helper()
		select {
		case <-arrived:
		case <-time.After(patience):
			t.Fatalf("%s: the session never began to read the conversation to its server", what)
		}
	}
	began("after the first turn")

	// Another session's request turns up on the server: the reading is
	// dropped, and begins again when that request has gone.
	mu.Lock()
	others = true
	mu.Unlock()
	wait(left, "the reading went on beside a request of somebody else's")
	mu.Lock()
	others = false
	mu.Unlock()
	began("after the other request had gone")

	// The session has seen which slot the reading is in when the server
	// has answered two looks since the reading came.
	mu.Lock()
	seen := looks
	mu.Unlock()
	deadline := time.Now().Add(patience)
	for {
		mu.Lock()
		n, reading := looks, inflight
		mu.Unlock()
		if n >= seen+2 {
			if reading != 1 || len(left) != 0 {
				t.Fatalf("before the prompt %d readings are under way and %d more were dropped, want the one reading and none dropped", reading, len(left))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the session stopped looking at its server while it read to it")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// The person's prompt: the reading is dropped, and the prompt names
	// the reading's slot.
	s.typeLine("and again")
	s.see("Sure.")
	wait(left, "the reading went on beside the person's prompt")
	mu.Lock()
	sent := append([]map[string]any(nil), prompts...)
	mu.Unlock()
	if len(sent) != 1 {
		t.Fatalf("the person's prompt was sent as %d requests, want one", len(sent))
	}
	if slot, ok := sent[0]["id_slot"].(float64); !ok || slot != 1 {
		t.Errorf("the prompt that stopped the reading names slot %v, want slot 1, where the reading was", sent[0]["id_slot"])
	}
	if out := s.out.String(); strings.Contains(out, rereadSaid) {
		t.Errorf("a reading that gave way was said to be done:\n%s", out)
	}
}

// The request that follows one the person stopped names the slot the
// stopped one was in, the conversation's own: the server holds it until
// that slot is free, where it would else give it another and read the
// conversation there from its first token. It is the one request: the
// next is placed by the server again.
func TestRequestAfterAStoppedOneNamesItsSlot(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."})
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	var mu sync.Mutex
	var bodies []map[string]any
	looks := 0
	// The conversation is in slot 1.
	w.Model.SetSlots(func() []apptest.Slot {
		mu.Lock()
		looks++
		mu.Unlock()
		return []apptest.Slot{{Prompt: 53}, {Prompt: lastCount(w.Model)}, {}}
	})
	came := make(chan struct{}, 4)
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		mu.Lock()
		bodies = append(bodies, r.JSON)
		mu.Unlock()
		switch n {
		case 0:
			return nil
		case 1:
			// The request the person stops.
			return &apptest.Reply{Text: "This answer never ends.", Hold: hold, Arrived: func() { came <- struct{}{} }}
		}
		return &apptest.Reply{Text: "Sure."}
	})
	s := sitWith(t, w, rereading)
	s.typeLine("say hi")
	s.see("Hi.")
	s.see("-- done in ")
	// The session learns where its conversation is at its first look after
	// the turn: the server has then answered a look or two.
	deadline := time.Now().Add(patience)
	for {
		mu.Lock()
		n := looks
		mu.Unlock()
		if n >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the session never looked at its server after the turn")
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)

	s.typeLine("tell me a long story")
	select {
	case <-came:
	case <-time.After(patience):
		t.Fatal("the second turn's request never came")
	}
	s.signals <- os.Interrupt
	s.see("-- stopped in ")
	s.typeLine("a short one then")
	s.see("Sure.")
	s.see("-- done in ")
	s.typeLine("and another")
	s.see("Sure.")
	s.see("-- done in ")

	mu.Lock()
	sent := append([]map[string]any(nil), bodies...)
	mu.Unlock()
	if len(sent) != 4 {
		t.Fatalf("the server was sent %d requests, want four", len(sent))
	}
	for i, want := range []any{nil, nil, float64(1), nil} {
		if got := sent[i]["id_slot"]; got != want {
			t.Errorf("request %d names slot %v, want %v", i, got, want)
		}
	}
}

// A rewind between the stop and the next request keeps the slot named: the
// person changed the prompt whose turn ran (Up, then Enter in the
// interface), the conversation went back to before it, and the changed one
// goes on in the stopped one's slot from what was read, though it holds
// fewer messages than the stopped request, which came after a tool call.
func TestRequestAfterARewindNamesTheStoppedSlot(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."})
	w.Write("notes.txt", "a cat sat\n")
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	var mu sync.Mutex
	var bodies []map[string]any
	looks := 0
	// The conversation is in slot 1.
	w.Model.SetSlots(func() []apptest.Slot {
		mu.Lock()
		looks++
		mu.Unlock()
		return []apptest.Slot{{Prompt: 53}, {Prompt: lastCount(w.Model)}, {}}
	})
	came := make(chan struct{}, 4)
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		mu.Lock()
		bodies = append(bodies, r.JSON)
		mu.Unlock()
		switch n {
		case 0:
			return nil
		case 1:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Read", Args: `{"file_path":"notes.txt"}`}}}
		case 2:
			// The turn of the prompt the person changes, after its call.
			return &apptest.Reply{Text: "This answer never ends.", Hold: hold, Arrived: func() { came <- struct{}{} }}
		}
		return &apptest.Reply{Text: "Sure."}
	})
	s := sitWith(t, w, rereading)
	s.typeLine("say hi")
	s.see("Hi.")
	s.see("-- done in ")
	deadline := time.Now().Add(patience)
	for {
		mu.Lock()
		n := looks
		mu.Unlock()
		if n >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the session never looked at its server after the turn")
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)

	s.typeLine("tell me a long story about a cat")
	select {
	case <-came:
	case <-time.After(patience):
		t.Fatal("the request of the prompt to change never came")
	}
	s.signals <- os.Interrupt
	s.see("-- stopped in ")
	s.typeLine("/rewind 2")
	s.see("The conversation is back to before this prompt of yours")
	s.typeLine("tell me a long story about a dog")
	s.see("Sure.")
	s.see("-- done in ")

	mu.Lock()
	sent := append([]map[string]any(nil), bodies...)
	mu.Unlock()
	if len(sent) != 4 {
		t.Fatalf("the server was sent %d requests, want four", len(sent))
	}
	if got := sent[3]["id_slot"]; got != float64(1) {
		t.Errorf("the changed prompt's request names slot %v, want 1, the stopped one's", got)
	}
	msgs := func(i int) int { m, _ := sent[i]["messages"].([]any); return len(m) }
	if msgs(3) >= msgs(2) {
		t.Errorf("the changed prompt's request holds %d messages, the stopped one %d: the test wants fewer", msgs(3), msgs(2))
	}
	reqs := w.Model.Requests()
	has(t, "the changed prompt's request", string(reqs[3].Body), "about a dog")
	hasNot(t, "the changed prompt's request", string(reqs[3].Body), "about a cat", "a cat sat")
}

// A slide between the stop and the next request keeps the slot named: the
// prompt after the stop takes the conversation over the point where room
// is made, and the request it sends holds fewer messages than the stopped
// one. Where the server moves what a slide keeps (cacheReuse), the look
// before the slide finds the server still at work in that slot, on the
// request the person stopped, and takes it all the same: the request
// names it and asks the server to move (spec/DECISIONS.md item 523: on
// Jae's AI box the look came two seconds before the server let go of the
// stopped turn, and a short prompt waited more than an hour for the
// conversation to be read again from the cut).
func TestSlideAfterAStopNamesTheStoppedSlot(t *testing.T) {
	for _, c := range []struct {
		name  string
		moves bool // the provider's cacheReuse
	}{
		{"a server that reads after the cut", false},
		{"a server that moves", true},
	} {
		moves := c.moves
		t.Run(c.name, func(t *testing.T) {
			// (The window is TestNoticeFromTheLogCallbacksDoesNotHang's: the
			// reads outgrow it, and the session slides.)
			const window, files = 17500, 14
			w := apptest.NewWorld(t)
			w.Model.SetWindow(window)
			if moves {
				w.Settings(`{"providers": {"local": {"cacheReuse": true}}}`)
			}
			var b strings.Builder
			for i := 0; b.Len() < 4000; i++ {
				fmt.Fprintf(&b, "line %04d of the file holds plain words and nothing else at all\n", i)
			}
			for i := range files {
				w.Write(fmt.Sprintf("part%d.txt", i), b.String())
			}
			hold := make(chan struct{})
			t.Cleanup(func() { close(hold) })
			var mu sync.Mutex
			var bodies []map[string]any
			looks, stopped := 0, -1
			// The conversation is in slot 1, and the server is at work there
			// from the request the person stops on.
			var atWork atomic.Bool
			w.Model.SetSlots(func() []apptest.Slot {
				mu.Lock()
				looks++
				mu.Unlock()
				return []apptest.Slot{{Prompt: 53}, {Busy: atWork.Load(), Prompt: lastCount(w.Model)}, {}}
			})
			came := make(chan struct{}, 1)
			w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
				if isReading(r) {
					return &apptest.Reply{Text: "ok"}
				}
				mu.Lock()
				defer mu.Unlock()
				bodies = append(bodies, r.JSON)
				switch i := len(bodies); {
				case i <= files:
					return &apptest.Reply{Calls: []apptest.Call{{ID: fmt.Sprintf("c%d", i), Name: "Read", Args: fmt.Sprintf(`{"file_path":"part%d.txt"}`, i-1)}}}
				case i == files+1:
					return &apptest.Reply{Text: "All read."}
				case i == files+2:
					stopped = i - 1
					atWork.Store(true)
					return &apptest.Reply{Text: "This answer never ends.", Hold: hold, Arrived: func() { came <- struct{}{} }}
				}
				return &apptest.Reply{Text: "Sure."}
			})
			s := sitWith(t, w, rereading)
			s.typeLine("read all the files")
			s.see("All read.")
			s.see("-- done in ")
			// The session learns where its conversation is at its first look
			// after the turn.
			mu.Lock()
			from := looks
			mu.Unlock()
			deadline := time.Now().Add(patience)
			for {
				mu.Lock()
				n := looks
				mu.Unlock()
				if n >= from+2 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the session never looked at its server after the turn")
				}
				time.Sleep(5 * time.Millisecond)
			}
			time.Sleep(50 * time.Millisecond)

			s.typeLine("tell me a long story")
			select {
			case <-came:
			case <-time.After(patience):
				t.Fatal("the request the person stops never came")
			}
			s.signals <- os.Interrupt
			s.see("-- stopped in ")
			// About 2,000 tokens: over the point, whatever the reads left.
			s.typeLine("now this " + strings.Repeat("a plain word ", 620))
			s.see("Sure.")
			s.see("-- done in ")
			// The next names no slot by the stop: that was the one request
			// after it. (The fake server stays at work in slot 1, so no look
			// finds it at rest.)
			s.typeLine("and another")
			s.see("Sure.")
			s.see("-- done in ")

			mu.Lock()
			defer mu.Unlock()
			if stopped < 0 || len(bodies) != stopped+3 {
				t.Fatalf("the server was sent %d requests, and the stopped one was %d; want two after it", len(bodies), stopped)
			}
			if got := bodies[stopped+2]["id_slot"]; got != nil {
				t.Errorf("the request after the one after the stop names slot %v, want none", got)
			}
			after := bodies[stopped+1]
			msgs := func(body map[string]any) int { m, _ := body["messages"].([]any); return len(m) }
			if msgs(after) >= msgs(bodies[stopped]) {
				t.Fatalf("the request after the stop holds %d messages, the stopped one %d: the test wants a slide between them", msgs(after), msgs(bodies[stopped]))
			}
			if got := after["id_slot"]; got != float64(1) {
				t.Errorf("the request after the stop and the slide names slot %v, want 1, the stopped one's", got)
			}
			if reuse, asks := after["n_cache_reuse"]; asks != moves || moves && reuse != float64(64) {
				t.Errorf("the request after the stop and the slide asks the server to move: %v (%v), want %v", asks, reuse, moves)
			}
			if moves {
				logText, err := os.ReadFile(filepath.Join(filepath.Dir(w.Sessions()[0]), "gnosh.log"))
				if err != nil {
					t.Fatal(err)
				}
				has(t, "gnosh.log", string(logText), "the server's slot 1 holds the conversation (the slot the session's own work gives way in, at work still)")
			}
		})
	}
}

// The note of a stopped request names its slot to the one request after
// the stop that carries the conversation: one that holds as many messages
// or more, or one that comes after a cut, whether the cut came before the
// note or after it (the note is kept from the session's events, which go
// their own way). A cut is news to the one request after it alone
// (spec/DECISIONS.md item 523).
func TestStopNoteTake(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 18, 49, 0, time.UTC)
	for _, c := range []struct {
		name   string
		steps  string // in order: n for the note of the stop, c for a cut, s for a request after a slide that names its slot and asks the server to move
		msgs   int    // what the request after them holds; the stopped one held 10
		server string
		later  time.Duration // how long after the stop the request comes
		want   int
		spent  bool // the note is let go
	}{
		{"as many messages", "n", 12, "box m", 0, 1, true},
		{"fewer messages", "n", 8, "box m", 0, -1, false},
		{"fewer messages after a cut", "nc", 8, "box m", 0, 1, true},
		{"fewer messages after a cut that came before the note", "cn", 8, "box m", 0, 1, true},
		{"another server", "nc", 12, "other m", 0, -1, false},
		{"after the window", "n", 12, "box m", stoppedFor + time.Second, -1, true},
		{"no note", "c", 8, "box m", 0, -1, true},
		{"a request after a slide went out", "ncs", 12, "box m", 0, -1, true},
		{"a note that came after the request after the slide", "csn", 8, "box m", 0, -1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := stopNote{slot: -1}
			for _, step := range c.steps {
				switch step {
				case 'n':
					n.at, n.slot, n.in, n.held = now, 1, "box m", 10
				case 'c':
					n.cut = true
				case 's':
					n.spend()
				}
			}
			if got := n.take(c.server, c.msgs, now.Add(c.later)); got != c.want {
				t.Errorf("the request after names slot %d, want %d", got, c.want)
			}
			if spent := n.slot < 0; spent != c.spent {
				t.Errorf("the note is let go: %v, want %v", spent, c.spent)
			}
			if n.cut {
				t.Errorf("the cut is news to the request after the next one too")
			}
		})
	}
}

// The look before a slide is given the slot the request after the slide
// would be named: the session's reading of the conversation, which that
// request stops, or else the request the person stopped within
// stoppedFor, on the model's own server. It lets go of nothing.
func TestStoppedSlot(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 18, 49, 0, time.UTC)
	m := agent.Model{Server: "box", Info: core.ModelInfo{ID: "m"}}
	for _, c := range []struct {
		name    string
		reading string // the server the reading in slot 2 is to, if one runs
		stop    string // the server the request stopped in slot 1 was on, if one was
		ago     time.Duration
		want    int
	}{
		{"nothing gives way", "", "", 0, -1},
		{"a reading", "box m", "", 0, 2},
		{"a reading, and a stopped request", "box m", "box m", 0, 2},
		{"a stopped request", "", "box m", 5 * time.Second, 1},
		{"a stopped request, long ago", "", "box m", stoppedFor + time.Second, -1},
		{"another server's", "other m", "other m", 0, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := &live{p: &program{now: func() time.Time { return now }}}
			l.stopped.slot = -1
			if c.stop != "" {
				l.stopped.at, l.stopped.slot, l.stopped.in, l.stopped.held = now.Add(-c.ago), 1, c.stop, 10
			}
			if c.reading != "" {
				l.reread.running, l.reread.at, l.reread.place.server = true, 2, c.reading
			}
			if got := l.stoppedSlot(m); got != c.want {
				t.Errorf("the look is given slot %d, want %d", got, c.want)
			}
			if c.stop != "" && l.stopped.slot != 1 {
				t.Errorf("the note was let go")
			}
		})
	}
}

// A slot's count that the session did not take for the conversation's is
// no lost conversation when the server says, in its answer to the reading,
// that it read next to nothing anew: nothing is said then, and a server
// whose counts cannot be gone by is not read to again until the session's
// next turn.
func TestRereadSaysNothingWhenTheServerHadTheConversation(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."})
	// Slots that read as empty whatever they hold.
	w.Model.SetSlots(func() []apptest.Slot { return []apptest.Slot{{}, {}} })
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		if !isReading(r) {
			return nil
		}
		// All of the prompt but ten tokens came from the server's memory.
		in := len(r.Body) / 4
		return &apptest.Reply{Text: "ok", In: in, Out: 1, Cached: in - 10}
	})
	s := sitWith(t, w, func(o *Options) {
		o.RereadLook = 20 * time.Millisecond
		o.RereadLeast = 100
	})
	s.typeLine("say hi")
	s.see("Hi.")
	deadline := time.Now().Add(patience)
	for len(w.Model.Requests()) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the session never asked its server, whose slots read as empty")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if n := len(w.Model.Requests()); n != 2 {
		t.Errorf("the session sent %d requests by itself, want the one", n-1)
	}
	if out := s.out.String(); strings.Contains(out, "did not have this conversation in memory") {
		t.Errorf("a server that had the conversation was said not to have had it:\n%s", out)
	}
}

// The session leaves its model server alone when the server is at work,
// holds the conversation, has no slot free, or would have to load the
// model to answer; and with the rereadWhenIdle option off it does not
// look at all.
func TestRereadLeavesTheServerAlone(t *testing.T) {
	for _, c := range []struct {
		name   string
		slots  []apptest.Slot
		states map[string]string
		off    bool
		held   bool // the first slot holds what the last request was
	}{
		{name: "a request is at work there", slots: []apptest.Slot{{Busy: true, Prompt: 5000, Processed: 100}, {}}},
		{name: "the conversation is held", slots: []apptest.Slot{{}, {}}, held: true},
		{name: "no slot is free", slots: []apptest.Slot{{Prompt: 53}, {Prompt: 12}}},
		{name: "the model is not loaded", slots: []apptest.Slot{{}, {}}, states: map[string]string{"test-model": "unloaded"}},
		{name: "the option is off", slots: []apptest.Slot{{}, {}}, off: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."})
			if c.off {
				w.Settings(`{"options": {"rereadWhenIdle": false}}`)
			}
			w.Model.SetSlots(func() []apptest.Slot {
				slots := append([]apptest.Slot(nil), c.slots...)
				if c.held {
					slots[0] = apptest.Slot{Prompt: lastCount(w.Model)}
				}
				return slots
			})
			if c.states != nil {
				w.Model.SetStates(c.states)
			}
			s := sitWith(t, w, rereading)
			s.typeLine("say hi")
			s.see("Hi.")
			time.Sleep(200 * time.Millisecond)
			if n := len(w.Model.Requests()); n != 1 {
				t.Errorf("the session sent %d requests by itself", n-1)
			}
			asked := 0
			for _, p := range w.Model.Paths() {
				if p == "GET /slots" {
					asked++
				}
			}
			switch {
			case c.off && asked > 0:
				t.Errorf("with the option off the server was asked for its slots %d times", asked)
			case c.states != nil && asked > 0:
				t.Errorf("a server that would have to load the model was asked for its slots %d times", asked)
			}
		})
	}
}
