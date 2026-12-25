package app

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// When a slot is written to the server's disk: when the session knows its
// place and the place stands as it was learned, nothing is at work on the
// server, the session has rested, and the slot holds a conversation's
// worth that differs by 2,000 tokens or more from what the last save
// asked for held.
func TestSaveDue(t *testing.T) {
	held := func(tokens int) core.SlotLoad { return core.SlotLoad{Prompt: tokens} }
	t0 := time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC)
	known := serverPlace{known: true, slot: 1, count: 98100, since: t0}
	for _, c := range []struct {
		name   string
		place  serverPlace
		slots  []core.SlotLoad
		tried  int
		rested time.Duration
		want   bool
	}{
		{"rested, and never written", known, []core.SlotLoad{held(53), held(98100), {}}, 0, 5 * time.Minute, true},
		{"not rested yet", known, []core.SlotLoad{held(53), held(98100), {}}, 0, 4 * time.Minute, false},
		{"written as it stands", known, []core.SlotLoad{held(53), held(98100), {}}, 98100, time.Hour, false},
		{"grown by a turn of a few hundred tokens", known, []core.SlotLoad{held(53), held(98100), {}}, 97500, time.Hour, false},
		{"grown by 2,000 tokens", known, []core.SlotLoad{held(53), held(98100), {}}, 96100, time.Hour, true},
		{"shrunk by a todo that was closed", known, []core.SlotLoad{held(53), held(98100), {}}, 140000, time.Hour, true},
		{"another request is at work on the server", known, []core.SlotLoad{{Busy: true, Prompt: 900, Read: 100}, held(98100), {}}, 0, time.Hour, false},
		{"the slot reads otherwise than it was learned", known, []core.SlotLoad{held(53), held(30000), {}}, 0, time.Hour, false},
		{"the place is not known", serverPlace{since: t0}, []core.SlotLoad{held(53), held(98100), {}}, 0, time.Hour, false},
		{"the place is to be learned again", serverPlace{known: true, learn: true, slot: 1, count: 98100, since: t0}, []core.SlotLoad{held(53), held(98100), {}}, 0, time.Hour, false},
		{"a conversation too short to be worth it", serverPlace{known: true, slot: 1, count: 12000, since: t0}, []core.SlotLoad{held(53), held(12000), {}}, 0, time.Hour, false},
		{"fewer slots than the place's number", known, []core.SlotLoad{held(98100)}, 0, time.Hour, false},
	} {
		p := c.place
		slot, count, ok := p.saveDue(core.ServerLoad{Slots: c.slots}, c.tried, 20000, t0.Add(c.rested), 5*time.Minute)
		if ok != c.want || ok && (slot != 1 || count != 98100) {
			t.Errorf("%s: saveDue is slot %d, %d tokens, %v; want %v", c.name, slot, count, ok, c.want)
		}
	}
	for n, want := range map[int64]string{44: "44 bytes", 166166156: "158 MB", 1<<30 - 1<<19 - 1: "1023 MB", 1<<30 - 1<<19: "1.0 GB", 1<<30 - 1: "1.0 GB", 9442687180: "8.8 GB"} {
		if got := diskSize(n); got != want {
			t.Errorf("diskSize(%d) = %q, want %q", n, got, want)
		}
	}
}

// keeping gives a session looks that come at once, counts every
// conversation as long enough, and has it rested after 30ms.
func keeping(o *Options) {
	rereading(o)
	o.SlotSaveAfter = 30 * time.Millisecond
}

// What the session says of the first file its server keeps of it.
const slotSaid = "While this session rests, the model server keeps what it has read of the conversation on its own disk ("

// settled waits until the server has been asked for n writings or loadings
// of slots, and returns them all.
func settled(t *testing.T, m *apptest.Model, n int) []apptest.SlotCall {
	t.Helper()
	deadline := time.Now().Add(patience)
	for len(m.SlotCalls()) < n {
		if time.Now().After(deadline) {
			t.Fatalf("the server was asked for %d writings or loadings of slots, want %d: %+v", len(m.SlotCalls()), n, m.SlotCalls())
		}
		time.Sleep(5 * time.Millisecond)
	}
	return m.SlotCalls()
}

// A session that rests has its model server write the conversation's slot
// to the server's disk, under the session's own name, for the model it
// uses and without making a server that holds several models load it. It
// says so the first time. The slot is not written again while it holds
// what it held, nor after a turn of a few tokens; it is when the
// conversation has grown by 2,000 tokens.
func TestSlotIsSavedWhenTheSessionRests(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."}, apptest.Reply{Text: "Sure."}, apptest.Reply{Text: "Done."})
	var more atomic.Int64 // what the slot holds beyond the session's last request
	holds := func() int { return lastCount(w.Model) + int(more.Load()) }
	w.Model.SetSlots(func() []apptest.Slot {
		return []apptest.Slot{{Prompt: 53}, {Prompt: holds()}, {}}
	})
	w.Model.SetSlotFiles(func(c apptest.SlotCall) (int, map[string]any) {
		return http.StatusOK, map[string]any{"id_slot": c.Slot, "filename": c.Name, "n_saved": holds(), "n_written": 9442687180, "timings": map[string]any{"save_ms": 6012.5}}
	})
	// (The third turn brings the conversation 2,500 tokens: the slot holds
	// them from the moment the turn's request is read.)
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		if n == 2 {
			more.Store(2500)
		}
		return nil
	})
	s := sitWith(t, w, keeping)
	s.typeLine("say hi")
	s.see("Hi.")
	s.seeAnywhere(slotSaid)
	s.seeAnywhere(", 8.8 GB, written in ")

	calls := settled(t, w.Model, 1)
	c := calls[0]
	if c.Action != "save" || c.Slot != 1 || c.Model != "test-model" || c.Autoload != "false" {
		t.Errorf("the server was asked %+v, want slot 1 saved for the session's model, with no loading of it", c)
	}
	if !strings.HasPrefix(c.Name, "gnosh-") || !strings.HasSuffix(c.Name, ".slot") || strings.ContainsAny(c.Name, `/\ `) || len(c.Name) < len("gnosh-.slot")+8 {
		t.Errorf("the file's name is %q, want the session's own", c.Name)
	}

	// The slot holds what it held: it is not written again.
	time.Sleep(150 * time.Millisecond)
	if n := len(w.Model.SlotCalls()); n != 1 {
		t.Fatalf("a slot that holds what it held was written %d times, want once", n)
	}
	// Nor after a turn of a few tokens.
	s.typeLine("and again")
	s.see("Sure.")
	time.Sleep(200 * time.Millisecond)
	if n := len(w.Model.SlotCalls()); n != 1 {
		t.Fatalf("after a turn of a few tokens the slot was written again (%d writings)", n)
	}
	// It is when the conversation has grown by 2,000 tokens and more.
	s.typeLine("and once more")
	s.see("Done.")
	calls = settled(t, w.Model, 2)
	if c2 := calls[1]; c2.Action != "save" || c2.Slot != 1 || c2.Name != c.Name {
		t.Errorf("the second writing is %+v, want slot 1 to the same file as the first (%s)", c2, c.Name)
	}
	if n := strings.Count(s.out.String(), slotSaid); n != 1 {
		t.Errorf("the keeping was said %d times, want once", n)
	}
}

// A session that finds its model server without the conversation has the
// server load what it keeps of it on its disk, into an empty slot, before
// anything is read: what is read after is what the file does not hold.
// The session says what was loaded and what was read, and the file is not
// written again for the few tokens it lacks.
func TestSlotIsLoadedWhenTheServerLostTheConversation(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."})
	var read atomic.Bool
	w.Model.SetSlots(func() []apptest.Slot {
		if read.Load() {
			return []apptest.Slot{{Prompt: 53}, {Prompt: lastCount(w.Model)}, {}}
		}
		return []apptest.Slot{{Prompt: 53}, {}, {}}
	})
	var filed atomic.Int64 // how many tokens the file holds
	var loaded atomic.Bool // the server was asked to load it
	w.Model.SetSlotFiles(func(c apptest.SlotCall) (int, map[string]any) {
		if c.Action != "restore" {
			return http.StatusOK, map[string]any{"id_slot": c.Slot, "filename": c.Name, "n_saved": lastCount(w.Model), "n_written": 1 << 20}
		}
		loaded.Store(true)
		return http.StatusOK, map[string]any{"id_slot": c.Slot, "filename": c.Name, "n_restored": filed.Load(), "n_read": 9442687180, "timings": map[string]any{"restore_ms": 4100.1}}
	})
	// (Respond runs under the server's own lock: it asks the server
	// nothing.)
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		if !isReading(r) {
			// (The file holds what the first request was.)
			filed.Store(int64(len(r.Body) / 4))
			return nil
		}
		// The server had all of the prompt but 14 tokens from the file.
		if !loaded.Load() {
			t.Errorf("the reading came before the server was asked to load the file")
		}
		read.Store(true)
		in := len(r.Body) / 4
		return &apptest.Reply{Text: "ok", In: in, Out: 1, Cached: in - 14}
	})
	s := sitWith(t, w, func(o *Options) {
		keeping(o)
		o.RereadLeast = 100
	})
	s.typeLine("say hi")
	s.see("Hi.")
	s.seeAnywhere("so this session had the server load it back from its disk (" + kTokens(int(filed.Load())) + " tokens in ")
	s.seeAnywhere(") and read the 14 tokens the file did not hold. Your next prompt will not wait for that.")

	calls := settled(t, w.Model, 1)
	if c := calls[0]; c.Action != "restore" || c.Slot != 1 || c.Model != "test-model" || c.Autoload != "false" || !strings.HasPrefix(c.Name, "gnosh-") {
		t.Errorf("the server was asked %+v, want the session's file loaded into slot 1, the first empty one", c)
	}
	if reqs := w.Model.Requests(); len(reqs) != 2 || !isReading(reqs[1]) {
		t.Fatalf("the server was sent %d requests, want the turn's and the reading's", len(reqs))
	}
	// The file lacks a few tokens of what the slot holds now: it is not
	// written again for them.
	time.Sleep(200 * time.Millisecond)
	if calls := w.Model.SlotCalls(); len(calls) != 1 {
		t.Errorf("after the loading the server was asked %+v, want nothing more", calls[1:])
	}
	if out := s.out.String(); strings.Contains(out, rereadSaid) || strings.Contains(out, slotSaid) {
		t.Errorf("the screen says more than the loading:\n%s", out)
	}
}

// A turn that begins while the server loads the file, which takes seconds
// for a long conversation, reads what the file does not hold itself: the
// session reads nothing beside it, and says the loading alone.
func TestSlotLoadedWhileATurnBegins(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."})
	var held atomic.Bool // the server holds the conversation: the second turn's request has come
	w.Model.SetSlots(func() []apptest.Slot {
		if held.Load() {
			return []apptest.Slot{{Prompt: 53}, {Prompt: lastCount(w.Model)}, {}}
		}
		return []apptest.Slot{{Prompt: 53}, {}, {}}
	})
	asked, loading := make(chan struct{}, 4), make(chan struct{})
	w.Model.SetSlotFiles(func(c apptest.SlotCall) (int, map[string]any) {
		if c.Action != "restore" {
			return http.StatusOK, map[string]any{"id_slot": c.Slot, "filename": c.Name, "n_saved": lastCount(w.Model), "n_written": 1 << 20}
		}
		// The server takes its time over the loading.
		asked <- struct{}{}
		<-loading
		return http.StatusOK, map[string]any{"id_slot": c.Slot, "filename": c.Name, "n_restored": 4000, "n_read": 9442687180}
	})
	came, answer := make(chan struct{}), make(chan struct{})
	var readings atomic.Int32
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		switch {
		case isReading(r):
			readings.Add(1)
			return &apptest.Reply{Text: "ok"}
		case n == 0:
			return nil
		}
		held.Store(true)
		return &apptest.Reply{Text: "Sure.", Hold: answer, Arrived: func() { close(came) }}
	})
	s := sitWith(t, w, func(o *Options) {
		keeping(o)
		o.RereadLeast = 100
	})
	s.typeLine("say hi")
	s.see("Hi.")
	s.see("-- done in ")
	wait := func(ch <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(patience):
			t.Fatalf("%s", what)
		}
	}
	wait(asked, "the server was never asked to load the file")
	s.typeLine("and again")
	wait(came, "the turn's request never came while the server loaded the file")
	close(loading)
	s.seeAnywhere("so this session had the server load it back from its disk: 4k tokens in ")
	// (The reply comes in two pieces with the session's line between
	// them, so the turn's end is waited for, not the reply's words.)
	close(answer)
	s.see("-- done in ")
	time.Sleep(200 * time.Millisecond)
	if n := readings.Load(); n != 0 {
		t.Errorf("the session read the conversation to the server %d times beside the turn, want not at all", n)
	}
	if out := s.out.String(); strings.Contains(out, "tokens the file did not hold") {
		t.Errorf("a reading was said that was not done:\n%s", out)
	}
}

// A server that was not started to keep slots says so once, and is asked
// no more: the conversation is read to it as before. A server that has no
// file of the conversation has it read too, and written when the session
// has rested. With the saveWhenIdle option off the server is asked for
// neither.
func TestSlotFilesWhereThereAreNone(t *testing.T) {
	for _, c := range []struct {
		name     string
		settings string
		files    func(apptest.SlotCall) (int, map[string]any)
		want     []string // the actions asked for, in order
	}{
		{name: "a server that was not started for it", want: []string{"restore"}},
		{name: "a server with no file of the conversation", want: []string{"restore", "save"},
			files: func(c apptest.SlotCall) (int, map[string]any) {
				if c.Action == "restore" {
					return http.StatusBadRequest, map[string]any{"error": map[string]any{"code": 400, "type": "invalid_request_error",
						"message": "Unable to restore slot: No available space in KV cache or invalid slot save file"}}
				}
				return http.StatusOK, map[string]any{"id_slot": c.Slot, "filename": c.Name, "n_saved": 1 << 30, "n_written": 1 << 20}
			}},
		{name: "the option is off", settings: `{"options": {"saveWhenIdle": false}}`,
			files: func(apptest.SlotCall) (int, map[string]any) { return http.StatusOK, map[string]any{} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."}, apptest.Reply{Text: "ok"})
			if c.settings != "" {
				w.Settings(c.settings)
			}
			var read atomic.Bool
			w.Model.SetSlots(func() []apptest.Slot {
				if read.Load() {
					return []apptest.Slot{{Prompt: 53}, {Prompt: lastCount(w.Model)}, {}}
				}
				return []apptest.Slot{{Prompt: 53}, {}, {}}
			})
			if c.files != nil {
				w.Model.SetSlotFiles(c.files)
			}
			w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
				if isReading(r) {
					read.Store(true)
				}
				return nil
			})
			s := sitWith(t, w, keeping)
			s.typeLine("say hi")
			s.see("Hi.")
			// The conversation is read to the server, as it is where no
			// slots are kept.
			s.seeAnywhere(rereadSaid)
			settled(t, w.Model, len(c.want))
			time.Sleep(200 * time.Millisecond)
			var got []string
			for _, call := range w.Model.SlotCalls() {
				got = append(got, call.Action)
			}
			if strings.Join(got, " ") != strings.Join(c.want, " ") {
				t.Errorf("the server was asked for %v, want %v", got, c.want)
			}
			if n := len(w.Model.Requests()); n != 2 {
				t.Errorf("the server was sent %d requests, want the turn's and the one reading", n)
			}
		})
	}
}
