package app

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
	o.RereadPause = 20 * time.Millisecond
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
// sends. Neither is said. A server works on for a moment at a request
// whose asker has gone, and the person's prompt is sent when the server
// has let go of the reading: it then finds what was read so far, where
// one sent at once is given another slot and read from its first token.
//
// The wait for the server is a quiet one: a server that is asked for its
// slots several times a second does not come to see that an asker has
// gone, and reads on to the end (rereadLetGoPause).
func TestRereadGivesWay(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."})
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	var mu sync.Mutex
	var (
		others   bool          // a request of another session's is at work
		inflight int           // readings whose asker is still there
		gone     time.Time     // when the asker of the last reading went away
		lag      time.Duration // how long the server works on at a reading after that
		turnAt   time.Time     // when the request of the person's prompt came
		asked    int           // how often the server was asked for its slots between the two
	)
	arrived := make(chan int, 16)
	left := make(chan struct{}, 16)
	w.Model.SetSlots(func() []apptest.Slot {
		mu.Lock()
		defer mu.Unlock()
		if lag > 0 && inflight == 0 && turnAt.IsZero() {
			asked++
		}
		mine := apptest.Slot{Prompt: 53}
		switch {
		case inflight > 0 || !gone.IsZero() && time.Now().Before(gone.Add(lag)):
			mine = apptest.Slot{Busy: true, Prompt: 2048, Processed: 1000}
		case !gone.IsZero():
			// What a reading that was stopped left in its slot.
			mine = apptest.Slot{Prompt: 1000}
		}
		if others {
			return []apptest.Slot{mine, {Busy: true, Prompt: 900, Processed: 100}, {}}
		}
		return []apptest.Slot{mine, {}, {}}
	})
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		switch {
		case n == 0:
			return nil
		case !isReading(r):
			mu.Lock()
			turnAt = time.Now()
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
				gone = time.Now()
				mu.Unlock()
				left <- struct{}{}
			},
		}
	})
	const pause = 300 * time.Millisecond
	s := sitWith(t, w, func(o *Options) {
		rereading(o)
		o.RereadPause = pause
	})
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

	// The person's prompt. The server works on at the reading for 400ms
	// after the session has dropped it; the session says nothing to it for
	// 300ms, and then asks every 300ms.
	mu.Lock()
	lag = 400 * time.Millisecond
	reading := inflight
	mu.Unlock()
	if reading != 1 || len(left) != 0 {
		t.Fatalf("before the prompt %d readings are under way and %d more were dropped, want the one reading and none dropped", reading, len(left))
	}
	s.typeLine("and again")
	s.see("Sure.")
	mu.Lock()
	free := gone.Add(lag)
	early, lead := gone.IsZero() || turnAt.Before(free), free.Sub(turnAt)
	asks := asked
	mu.Unlock()
	if early {
		t.Errorf("the prompt was sent %s before the server had let go of the reading", lead.Round(time.Millisecond))
	}
	// Two looks, 300ms and 600ms after the reading was dropped, and at
	// most one that was under way when it was: a session that went on
	// asking as it does while it reads would have asked twenty times.
	if asks < 1 || asks > 4 {
		t.Errorf("the server was asked for its slots %d times while it let go of the reading, want two or three", asks)
	}
	if out := s.out.String(); strings.Contains(out, rereadSaid) {
		t.Errorf("a reading that gave way was said to be done:\n%s", out)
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
