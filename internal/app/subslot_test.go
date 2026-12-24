package app

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// The slot a sub-agent's request names (subslot.go), case by case. The
// conversation is about 30,000 tokens; slot 3 is the side requests',
// unless a case says otherwise.
func TestSubSlotPick(t *testing.T) {
	const conv = 30000
	at := func(n int) core.SlotLoad { return core.SlotLoad{Prompt: n} }
	work := func(n int) core.SlotLoad { return core.SlotLoad{Busy: true, Prompt: n} }
	held := at(conv + 100) // the conversation, with the last reply
	side := []int{3}
	for _, c := range []struct {
		name         string
		slots        []core.SlotLoad
		side, known  []int
		own, ownSize int
		others, left []int
		want         int
		why          string
	}{
		{"an empty one, neither the conversation's nor the side requests'",
			[]core.SlotLoad{held, at(0), at(0), at(200)}, side, nil, -1, 0, nil, nil,
			1, "at rest and empty (slot 0 the conversation's, slot 3 the side requests')"},
		{"the one it named before, while it holds its work",
			[]core.SlotLoad{held, at(0), at(5100), at(200)}, side, nil, 2, 5000, nil, nil,
			2, "the one it named before (slot 0 the conversation's, slot 3 the side requests')"},
		{"not once another prompt was read in it",
			[]core.SlotLoad{held, at(0), at(9000), at(200)}, side, nil, 2, 5000, nil, nil,
			1, "at rest and empty"},
		{"nor once the conversation is in it",
			[]core.SlotLoad{at(0), held, at(0), at(200)}, side, nil, 1, 5000, nil, nil,
			0, "at rest and empty (slot 1 the conversation's, slot 3 the side requests')"},
		{"nor while a request is in it",
			[]core.SlotLoad{held, work(9000), at(0), at(200)}, side, nil, 1, 5000, nil, nil,
			2, "at rest and empty (slot 0 the conversation's, slot 1 at work, slot 3 the side requests')"},
		{"sub-agents side by side get one each",
			[]core.SlotLoad{held, at(4000), at(0), at(200)}, side, nil, -1, 0, []int{1}, nil,
			2, "at rest and empty"},
		{"another's at rest, when every one at rest is another's",
			[]core.SlotLoad{held, at(4000), at(5000), at(200)}, side, nil, -1, 0, []int{1, 2}, nil,
			1, "at rest, the one that holds least (4k tokens), and another sub-agent's too"},
		{"another's at work only when none is at rest",
			[]core.SlotLoad{held, work(4000), work(5000), at(200)}, side, nil, -1, 0, []int{1, 2}, nil,
			1, "another sub-agent's, at work, since none free is at rest: the server holds the request until it is free"},
		{"never one at work that is no sub-agent's",
			[]core.SlotLoad{held, work(4000), work(5000), at(200)}, side, nil, -1, 0, nil, nil,
			-1, "none of the server's 4 slots is at rest and free of the conversation and the side requests (slot 0 the conversation's, slot 1 at work, slot 2 at work, slot 3 the side requests')"},
		{"an empty one before where one that ended was",
			[]core.SlotLoad{held, at(0), at(6000), at(200)}, side, nil, -1, 0, nil, []int{2},
			1, "at rest and empty"},
		{"where one that ended was, before one that holds less",
			[]core.SlotLoad{held, at(3000), at(6000), at(200)}, side, nil, -1, 0, nil, []int{2},
			2, "at rest, where a sub-agent that has ended was"},
		{"else the one that holds least",
			[]core.SlotLoad{held, at(9000), at(2000), at(200)}, side, nil, -1, 0, nil, nil,
			2, "at rest, the one that holds least (2k tokens)"},
		{"the one it shares with another is left for one of its own",
			[]core.SlotLoad{held, at(4100), at(0), at(200)}, side, nil, 1, 4000, []int{1}, nil,
			2, "at rest and empty"},
		{"and kept while every other is shared too",
			[]core.SlotLoad{held, at(4100), at(5000), at(200)}, side, nil, 1, 4000, []int{1, 2}, nil,
			1, "the one it named before"},
		{"too few slots: none",
			[]core.SlotLoad{held, at(200)}, []int{1}, nil, -1, 0, nil, nil,
			-1, "none of the server's 2 slots is at rest and free of the conversation and the side requests (slot 0 the conversation's, slot 1 the side requests')"},
		{"one slot: none",
			[]core.SlotLoad{held}, nil, nil, -1, 0, nil, nil,
			-1, "none of the server's 1 slot is"},
		{"no slots: none",
			nil, side, nil, -1, 0, nil, nil,
			-1, "the server shows no slots"},
		{"two of about the conversation's size: both left alone",
			[]core.SlotLoad{held, at(conv + 900), at(0), at(200)}, side, nil, -1, 0, nil, nil,
			2, "(slot 0 maybe the conversation's, slot 1 maybe the conversation's, slot 3 the side requests')"},
		{"and the place last known does not tell them apart",
			[]core.SlotLoad{held, at(conv - 3000), work(5000), at(200)}, side, []int{1}, -1, 0, []int{2}, nil,
			2, "another sub-agent's, at work"},
		{"with none of its size at rest, the place last known is left alone too",
			[]core.SlotLoad{work(conv + 500), at(0), at(0), at(200)}, side, []int{1}, -1, 0, nil, nil,
			2, "(slot 0 at work, slot 1 maybe the conversation's, slot 3 the side requests')"},
		{"the session's request at work, one that ended of about its size at rest",
			[]core.SlotLoad{work(conv + 800), at(conv - 4000), work(6000), at(200)}, side, nil, -1, 0, []int{2}, []int{1},
			2, "another sub-agent's, at work"},
		{"the same, that one a sub-agent's at rest between its requests",
			[]core.SlotLoad{work(conv + 800), at(conv - 4000), work(6000), at(200)}, side, nil, -1, 0, []int{1, 2}, nil,
			2, "another sub-agent's, at work"},
		{"the same, that one nobody's: still not the slot at work",
			[]core.SlotLoad{work(conv + 800), at(conv - 4000), work(80000), at(200)}, side, nil, -1, 0, nil, nil,
			-1, "(slot 0 at work, slot 1 the conversation's, slot 2 at work, slot 3 the side requests')"},
		{"its own slot is its own by its count, though that is about the conversation's",
			[]core.SlotLoad{work(conv + 500), held, at(0), at(200)}, side, nil, 1, conv + 50, nil, nil,
			1, "the one it named before (slot 0 at work, slot 3 the side requests')"},
		{"but not where the session last saw its conversation",
			[]core.SlotLoad{at(0), held, at(0), at(200)}, side, []int{1}, 1, conv - 2000, nil, nil,
			0, "at rest and empty (slot 1 the conversation's, slot 3 the side requests')"},
		{"the conversation found, the sub-agents' slots of about its size are theirs, and taken last",
			[]core.SlotLoad{held, at(26000), at(28000), at(200)}, side, nil, -1, 0, []int{1, 2}, nil,
			1, "at rest, the one that holds least (26k tokens), and another sub-agent's too (slot 0 the conversation's, slot 3 the side requests')"},
		{"and so for the one that shares one of them",
			[]core.SlotLoad{held, at(26000), at(28000), at(200)}, side, nil, 1, 40000, []int{1, 2}, nil,
			1, "at rest, the one that holds least (26k tokens), and another sub-agent's too"},
		{"one that ended of about its size comes after an empty one",
			[]core.SlotLoad{held, at(27000), at(0), at(200)}, side, nil, -1, 0, nil, []int{1},
			2, "at rest and empty"},
		{"and before one of nobody's",
			[]core.SlotLoad{held, at(27000), at(9000), at(200)}, side, nil, -1, 0, nil, []int{1},
			1, "at rest, where a sub-agent that has ended was (slot 0 the conversation's, slot 3 the side requests')"},
		{"what is found may be another conversation of its size: one that ended holding the real one is taken, as counts tell nothing more",
			[]core.SlotLoad{at(conv - 1500), at(conv + 100), work(9000), at(200)}, side, nil, -1, 0, nil, []int{1},
			1, "at rest, where a sub-agent that has ended was (slot 0 the conversation's, slot 2 at work, slot 3 the side requests')"},
		{"but not where the session last saw its conversation, found or not",
			[]core.SlotLoad{at(conv - 1500), at(conv + 100), work(9000), at(200)}, side, []int{1}, -1, 0, nil, []int{1},
			-1, "none of the server's 4 slots is at rest and free of the conversation and the side requests (slot 0 the conversation's, slot 1 maybe the conversation's, slot 2 at work, slot 3 the side requests')"},
		{"the conversation not found, a sub-agent's slot of about its size may hold it",
			[]core.SlotLoad{work(conv + 500), at(26000), at(0), at(200)}, side, nil, -1, 0, []int{1}, nil,
			2, "at rest and empty (slot 0 at work, slot 1 maybe the conversation's, slot 3 the side requests')"},
		{"a side slot past the server's last is taken round, as the server takes it",
			[]core.SlotLoad{held, at(0), at(9000), at(15000)}, []int{5}, nil, -1, 0, nil, nil,
			2, "at rest, the one that holds least (9k tokens) (slot 0 the conversation's, slot 1 the side requests')"},
	} {
		t.Run(c.name, func(t *testing.T) {
			set := func(slots []int) map[int]bool {
				out := map[int]bool{}
				for _, s := range slots {
					out[s] = true
				}
				return out
			}
			p := slotPick{load: core.ServerLoad{Slots: c.slots}, size: conv, known: c.known, side: c.side,
				own: c.own, ownSize: c.ownSize, others: set(c.others), left: set(c.left)}
			got, why := p.pick()
			if got != c.want || !strings.Contains(why, c.why) {
				t.Errorf("slot %d (%s), want %d (%s)", got, why, c.want, c.why)
			}
		})
	}
}

// A request after one of the sub-agent's that broke off unanswered a moment
// ago names its slot at work, which as like as not is still at work on that
// one, and goes on there from what was read of it; not after one that was
// answered, nor in a slot another sub-agent shares, nor where the session
// last saw its conversation, nor in one at work on a request of the
// conversation's size and not of the sub-agent's.
func TestSubSlotAfterABreak(t *testing.T) {
	held := core.SlotLoad{Prompt: 30100}
	decoy := core.SlotLoad{Prompt: 28500} // another conversation of its size
	for _, c := range []struct {
		name         string
		slot0, slot1 core.SlotLoad
		dropped      bool
		others       []int
		known        []int
		want         int
		why          string
	}{
		{"at work on it", held, core.SlotLoad{Busy: true, Prompt: 5000}, true, nil, nil,
			1, "the one it named before, at work on its last request, which broke off: the server holds this one until it is free"},
		{"at work, its last request answered", held, core.SlotLoad{Busy: true, Prompt: 5000}, false, nil, nil,
			2, "at rest and empty"},
		{"at work, and another sub-agent's", held, core.SlotLoad{Busy: true, Prompt: 5000}, true, []int{1}, nil,
			2, "at rest and empty"},
		{"at rest, holding what was read of it", held, core.SlotLoad{Prompt: 9000}, true, nil, nil,
			1, "the one it named before"},
		{"at work on a request of the conversation's size", decoy, core.SlotLoad{Busy: true, Prompt: 30900}, true, nil, nil,
			2, "at rest and empty (slot 0 the conversation's, slot 1 at work, slot 3 the side requests')"},
		{"at work where the session last saw its conversation", decoy, core.SlotLoad{Busy: true, Prompt: 30900}, true, nil, []int{1},
			2, "at rest and empty (slot 0 the conversation's, slot 1 maybe the conversation's, slot 3 the side requests')"},
		{"at rest where the session last saw its conversation", decoy, core.SlotLoad{Prompt: 9000}, true, nil, []int{1},
			2, "at rest and empty"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := slotPick{load: core.ServerLoad{Slots: []core.SlotLoad{c.slot0, c.slot1, {}, {Prompt: 200}}},
				size: 30000, known: c.known, side: []int{3}, own: 1, ownSize: 4000, dropped: c.dropped, others: map[int]bool{}, left: map[int]bool{}}
			for _, o := range c.others {
				p.others[o] = true
			}
			if got, why := p.pick(); got != c.want || !strings.Contains(why, c.why) {
				t.Errorf("slot %d (%s), want %d (%s)", got, why, c.want, c.why)
			}
		})
	}
}

// A request broke off when the server's count of the sub-agent's
// conversation is what it was when the request went out, and only within
// two minutes of its break, which the events tell (a try again, a reply cut
// short); until they do, of the time it went out.
func TestSubSlotBrokeOff(t *testing.T) {
	t0 := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	now := t0
	l := &live{p: &program{now: func() time.Time { return now }}}
	l.subSlots.on("server")
	l.subSlots.of["a"] = subSlot{slot: 1, at: t0, holds: 5000}
	broke := func(ownSize int, at time.Time) bool {
		t.Helper()
		l.subSlots.mu.Lock()
		defer l.subSlots.mu.Unlock()
		return l.subSlots.of["a"].brokeOff(ownSize, at)
	}
	if broke(5300, t0.Add(10*time.Second)) {
		t.Error("a request that was answered since is taken to have broken off")
	}
	if !broke(5000, t0.Add(10*time.Second)) {
		t.Error("a request with no answer, ten seconds after it went out, is not taken to have broken off")
	}
	if broke(5000, t0.Add(3*time.Minute)) {
		t.Error("a request that went out three minutes ago is taken to have broken off a moment ago")
	}
	// Its answer broke off two minutes and a half after it went out: the
	// window is from then.
	now = t0.Add(150 * time.Second)
	l.subSlotMoment(&agent.RetryEvent{Meta: agent.Meta{Agent: "a"}})
	if !broke(5000, t0.Add(3*time.Minute)) {
		t.Error("half a minute after its answer broke off, the request is not taken to have broken off")
	}
	if broke(5000, t0.Add(5*time.Minute)) {
		t.Error("two minutes and a half after its answer broke off, the request is taken to have broken off a moment ago")
	}
	// Events of the session's own, and replies that ended well, tell nothing.
	l.subSlots.of["b"] = subSlot{slot: 2, at: t0, holds: 0}
	now = t0.Add(4 * time.Minute)
	l.subSlotMoment(&agent.RetryEvent{})
	l.subSlotMoment(&agent.ReplyEvent{Meta: agent.Meta{Agent: "b"}, StopReason: core.StopEndTurn})
	if o := l.subSlots.of["b"]; !o.broke.IsZero() {
		t.Errorf("a reply that ended well set the time of a break: %v", o.broke)
	}
	l.subSlotMoment(&agent.ReplyEvent{Meta: agent.Meta{Agent: "b"}, StopReason: core.StopError})
	if o := l.subSlots.of["b"]; !o.broke.Equal(now) {
		t.Errorf("a reply cut short by a failure set the time of a break to %v, want %v", o.broke, now)
	}
}

// A sub-agent's request after one that was answered does not wait in its
// slot at work: whoever is at work there now is somebody else.
func TestSubAgentAnsweredLeavesItsSlotAtWork(t *testing.T) {
	w := subAgentScript(t)
	w.Settings(`{"providers": {"local": {"sideExtraBody": {"id_slot": 3}}}}`)
	var looks atomic.Int64
	w.Model.SetSlots(func() []apptest.Slot {
		reqs := w.Model.Requests()
		slots := []apptest.Slot{{Prompt: reqs[0].In + reqs[0].Out}, {}, {}, {Prompt: 200}}
		if looks.Add(1) > 1 {
			slots[1] = apptest.Slot{Busy: true, Prompt: 100}
		}
		return slots
	})
	r := run(t, w, "-p", "which port does the server use?").wantCode(t, 0)
	reqs := w.Model.Requests()
	if len(reqs) != 4 || reqs[1].JSON["id_slot"] != 1.0 || reqs[2].JSON["id_slot"] != 2.0 {
		t.Fatalf("%d requests, the sub-agent's naming slots %v and %v, want 1, then 2 with 1 at work\nstderr:\n%s", len(reqs), reqs[1].JSON["id_slot"], reqs[2].JSON["id_slot"], r.err)
	}
}

// slotsAt is a look at a server whose slots hold so many tokens, slot 0
// the conversation of about 30,000 and slot 4 the side requests'.
func slotsAt(counts ...int) slotPick {
	var load core.ServerLoad
	for _, n := range counts {
		load.Slots = append(load.Slots, core.SlotLoad{Prompt: n})
	}
	return slotPick{load: load, size: 30000, side: []int{4}}
}

// What the session keeps of its sub-agents' slots: side by side each has
// its own; the slot of one that ended goes to the next when none is empty,
// and the one that ended, given more to do, finds its own while nobody has
// taken it; another server starts with nothing kept; and a look that finds
// no slot is no answer for the next request, which looks again.
func TestSubSlotsKept(t *testing.T) {
	var s subSlots
	s.on("server")
	take := func(id string, p slotPick, want int) {
		t.Helper()
		s.mu.Lock()
		defer s.mu.Unlock()
		if got, why := s.take(id, p, time.Time{}); got != want {
			t.Errorf("%s takes slot %d (%s), want %d", id, got, why, want)
		}
	}
	take("a", slotsAt(30100, 0, 0, 0, 200), 1)
	take("b", slotsAt(30100, 5000, 0, 0, 200), 2)
	take("a", slotsAt(30100, 5000, 6000, 0, 200), 1)
	s.ended("a")
	take("c", slotsAt(30100, 5000, 6000, 0, 200), 3) // the empty one, before where a was
	take("a", slotsAt(30100, 5000, 6000, 7000, 200), 1)
	s.ended("a")
	s.ended("c")
	take("d", slotsAt(30100, 5000, 6000, 7000, 200), 1) // where one that ended was: a's, holding less than c's
	if _, kept := s.of["a"]; kept {
		t.Error("the sub-agent that ended is still kept after another took its slot")
	}
	if n := len(s.of); n != 3 {
		t.Errorf("%d sub-agents kept, want 3 (b, c, d)", n)
	}
	s.on("another server")
	if len(s.of) != 0 {
		t.Errorf("a new server's slots start with %d sub-agents kept", len(s.of))
	}
	// None free (two slots of about the conversation's size, the others at
	// work and nobody's), and then one: the next request takes it.
	none := slotsAt(30100, 29000, 4000, 5000, 200)
	none.load.Slots[2].Busy, none.load.Slots[3].Busy = true, true
	take("e", none, -1)
	take("e", slotsAt(30100, 29000, 4000, 0, 200), 3)
}

// Sub-agents that look at the same moment are given a slot each.
func TestSubSlotsAtOnce(t *testing.T) {
	var s subSlots
	s.on("server")
	p := slotsAt(30100, 0, 0, 0, 200)
	got := make([]int, 3)
	var wg sync.WaitGroup
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.mu.Lock()
			defer s.mu.Unlock()
			got[i], _ = s.take(fmt.Sprint("agent-", i), p, time.Time{})
		}()
	}
	wg.Wait()
	slices.Sort(got)
	if !slices.Equal(got, []int{1, 2, 3}) {
		t.Errorf("three sub-agents looking at once took slots %v, want 1, 2 and 3", got)
	}
}

// subAgentScript is a session that hands a task to a sub-agent, which
// greps once and reports, and answers with what it reported.
func subAgentScript(t *testing.T) *apptest.World {
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "I will have it looked up.", Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description":"find the port","prompt":"Find the port the server listens on.","subagent_type":"general-purpose"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Grep", Args: `{"pattern":"Listen","output_mode":"content"}`}}},
		apptest.Reply{Text: "The server listens on port 8080 (main.go:3)."},
		apptest.Reply{Text: "It listens on 8080."},
	)
	w.Write("main.go", "package main\n\nfunc main() { http.ListenAndServe(\":8080\", nil) }\n")
	return w
}

// gnoshLog is the log of the world's one session.
func gnoshLog(t *testing.T, w *apptest.World) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(filepath.Dir(w.Sessions()[0]), "gnosh.log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// withoutSlots is the requests as they would be without the slots they
// name.
func withoutSlots(reqs []apptest.Request) []apptest.Request {
	out := make([]apptest.Request, len(reqs))
	for i, req := range reqs {
		out[i] = req
		out[i].JSON = maps.Clone(req.JSON)
		delete(out[i].JSON, "id_slot")
	}
	return out
}

// On a llama.cpp server with four slots, the fourth the side requests', a
// sub-agent's requests name a slot of their own: neither the
// conversation's nor the side requests', the same one for both. The
// conversation's slot is left as it was, so the session's next request is
// read from its new message on. Without the names, a server whose template
// writes the tools first puts the sub-agent in the conversation's slot, its
// request beginning as the conversation does, and the session's next
// request is read in full.
func TestSubAgentNamesASlotOfItsOwn(t *testing.T) {
	w := subAgentScript(t)
	w.Settings(`{"providers": {"local": {"sideExtraBody": {"id_slot": 3}}}}`)
	keep := apptest.Keep{Slots: 4}
	w.Model.SetKeep(keep)
	r := run(t, w, "-p", "which port does the server use?").wantCode(t, 0)
	if r.out != "I will have it looked up.\n\nIt listens on 8080.\n" {
		t.Errorf("stdout = %q, stderr:\n%s", r.out, r.err)
	}
	reqs := w.Model.Requests()
	if len(reqs) != 4 {
		t.Fatalf("the model was sent %d requests, want 4", len(reqs))
	}
	reads := keep.Reads(reqs)
	for i, want := range []struct {
		slot any
		lane int
	}{{nil, 0}, {1.0, 1}, {1.0, 1}, {nil, 0}} {
		if got := reqs[i].JSON["id_slot"]; got != want.slot || reads[i].Lane != want.lane {
			t.Errorf("request %d names slot %v and is read in slot %d, want %v and %d", i, got, reads[i].Lane, want.slot, want.lane)
		}
	}
	for _, i := range []int{2, 3} {
		if n := len(reqs[i].Messages()); reads[i].From != n-1 {
			t.Errorf("request %d is read from message %d of %d, want only the last", i, reads[i].From, n)
		}
	}
	has(t, "gnosh.log", gnoshLog(t, w),
		"'s request names slot 1: at rest and empty (slot 0 the conversation's, slot 3 the side requests')",
		"'s request names slot 1: the one it named before (slot 0 the conversation's, slot 3 the side requests')")

	if reads := keep.Reads(withoutSlots(reqs)); reads[1].Lane != 0 || reads[3].From != 0 {
		t.Errorf("without the names, the sub-agent is read in slot %d and the session's next request from message %d: want slot 0 and message 0, or the test shows nothing", reads[1].Lane, reads[3].From)
	}
}

// With a template that writes the system prompt first, as Muse Glimmer's
// does, a sub-agent's request begins as nothing the server holds, and the
// server puts it in an empty slot, or else in the one least recently used.
// Three sub-agents one after the other, on a server of three slots, the
// third the side requests': without names the third is read in the
// conversation's slot, the least recently used by then. With them all
// three are read in slot 1, and the session's next request reads only the
// three reports.
func TestSubAgentsLeaveTheLeastRecentlyUsedConversation(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "Three looks.", Calls: []apptest.Call{
			{ID: "c1", Name: "Agent", Args: `{"description":"find the port","prompt":"Find the port the server listens on.","subagent_type":"Explore"}`},
			{ID: "c2", Name: "Agent", Args: `{"description":"plan the flag","prompt":"Say what a flag for the port would touch.","subagent_type":"Plan"}`},
			{ID: "c3", Name: "Agent", Args: `{"description":"check the docs","prompt":"Say whether the README names the port.","subagent_type":"general-purpose"}`},
		}},
		apptest.Reply{Text: "Port 8080, main.go:3."},
		apptest.Reply{Text: "Only main.go."},
		apptest.Reply{Text: "There is no README."},
		apptest.Reply{Text: "Done."},
	)
	w.Write("main.go", "package main\n\nfunc main() { http.ListenAndServe(\":8080\", nil) }\n")
	w.Settings(`{"providers": {"local": {"sideExtraBody": {"id_slot": 2}}}}`)
	keep := apptest.Keep{Slots: 3, SystemFirst: true}
	w.Model.SetKeep(keep)
	r := run(t, w, "-p", "make the port a flag").wantCode(t, 0)
	reqs := w.Model.Requests()
	if len(reqs) != 5 {
		t.Fatalf("the model was sent %d requests, want 5\nstderr:\n%s", len(reqs), r.err)
	}
	reads := keep.Reads(reqs)
	for i, want := range []struct {
		slot any
		lane int
	}{{nil, 0}, {1.0, 1}, {1.0, 1}, {1.0, 1}, {nil, 0}} {
		if got := reqs[i].JSON["id_slot"]; got != want.slot || reads[i].Lane != want.lane {
			t.Errorf("request %d names slot %v and is read in slot %d, want %v and %d", i, got, reads[i].Lane, want.slot, want.lane)
		}
	}
	if n := len(reqs[4].Messages()); reads[4].From != n-3 {
		t.Errorf("the session's request after the sub-agents is read from message %d of %d, want the three reports only", reads[4].From, n)
	}
	if reads := keep.Reads(withoutSlots(reqs)); reads[3].Lane != 0 || reads[4].From != 0 {
		t.Errorf("without the names, the third sub-agent is read in slot %d and the session's next request from message %d: want slot 0 and message 0, or the test shows nothing", reads[3].Lane, reads[4].From)
	}
}

// A sub-agent at work beside the session never names a slot at work that is
// no sub-agent's: it may hold the session's own request, and a server puts
// a request that names a slot at work there once the slot is free, over
// the conversation. Here the session's request is at work in slot 0 while
// the background sub-agent looks; slot 1 holds about the conversation's
// count, and slot 2 another client's request. Nothing is free, and the
// sub-agent names no slot.
func TestBackgroundSubAgentLeavesTheSessionsRequest(t *testing.T) {
	out := make(chan struct{})  // the session's second request is out
	back := make(chan struct{}) // the sub-agent's request came, and that one may end
	var outOnce, backOnce sync.Once
	w := apptest.NewWorld(t)
	w.Settings(`{"providers": {"local": {"sideExtraBody": {"id_slot": 3}}}}`)
	roots := 0
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		if strings.Contains(string(r.Body), "You are a sub-agent inside gnosh") {
			backOnce.Do(func() { close(back) })
			return &apptest.Reply{Text: "The server listens on port 8080."}
		}
		roots++
		switch roots {
		case 1:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description":"find the port","prompt":"Find the port the server listens on.","run_in_background":true}`}}}
		case 2:
			return &apptest.Reply{Text: "It looks in the background.", Arrived: func() { outOnce.Do(func() { close(out) }) }, Hold: back}
		}
		return &apptest.Reply{Text: "It is 8080."}
	})
	w.Model.SetSlots(func() []apptest.Slot {
		select {
		case <-out:
		case <-time.After(10 * time.Second):
		}
		reqs := w.Model.Requests()
		held := reqs[0].In + reqs[0].Out
		at := false
		select {
		case <-back:
		default:
			at = true
		}
		return []apptest.Slot{{Busy: at, Prompt: held + 300}, {Prompt: held * 9 / 10}, {Busy: true, Prompt: 80000}, {Prompt: 200}}
	})
	r := run(t, w, "-p", "which port does the server use?").wantCode(t, 0)
	subs := 0
	for i, req := range w.Model.Requests() {
		if !strings.Contains(string(req.Body), "You are a sub-agent inside gnosh") {
			continue
		}
		subs++
		if got := req.JSON["id_slot"]; got != nil {
			t.Errorf("the sub-agent's request %d names slot %v", i, got)
		}
	}
	if subs != 1 {
		t.Fatalf("%d requests of the sub-agent, want 1\nstderr:\n%s", subs, r.err)
	}
	has(t, "gnosh.log", gnoshLog(t, w),
		"'s request names no slot: none of the server's 4 slots is at rest and free of the conversation and the side requests (slot 0 at work, slot 1 the conversation's, slot 2 at work, slot 3 the side requests')")
}

// A sub-agent's request whose answer broke off is sent again to the slot it
// named, which the server is still at work in: the server holds it there,
// and goes on from what it read of the one that broke off.
func TestSubAgentRetryKeepsItsSlot(t *testing.T) {
	var cut atomic.Bool
	var named atomic.Int64
	named.Store(-1)
	subs := 0
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "I will have it looked up.", Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description":"find the port","prompt":"Find the port the server listens on.","subagent_type":"general-purpose"}`}}},
		apptest.Reply{Text: "It listens on 8080."},
	)
	w.Settings(`{"providers": {"local": {"sideExtraBody": {"id_slot": 3}}}}`)
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		if !strings.Contains(string(r.Body), "You are a sub-agent inside gnosh") {
			return nil
		}
		if subs++; subs == 1 {
			if slot, ok := r.JSON["id_slot"].(float64); ok {
				named.Store(int64(slot))
			}
			cut.Store(true)
			return &apptest.Reply{Text: "The server listens on", Cut: true}
		}
		cut.Store(false)
		return &apptest.Reply{Text: "The server listens on port 8080."}
	})
	w.Model.SetSlots(func() []apptest.Slot {
		reqs := w.Model.Requests()
		slots := []apptest.Slot{{Prompt: reqs[0].In + reqs[0].Out}, {}, {}, {Prompt: 200}}
		if i := named.Load(); i >= 0 && cut.Load() {
			slots[i] = apptest.Slot{Busy: true, Prompt: 1500}
		}
		return slots
	})
	r := run(t, w, "-p", "which port does the server use?").wantCode(t, 0)
	var sub []any
	for _, req := range w.Model.Requests() {
		if strings.Contains(string(req.Body), "You are a sub-agent inside gnosh") {
			sub = append(sub, req.JSON["id_slot"])
		}
	}
	if len(sub) != 2 || sub[0] != 1.0 || sub[1] != 1.0 {
		t.Fatalf("the sub-agent's requests name slots %v, want 1 and 1 again\nstderr:\n%s", sub, r.err)
	}
	has(t, "gnosh.log", gnoshLog(t, w), "'s request names slot 1: the one it named before, at work on its last request, which broke off")
}

// A look at the slots that takes too long is not waited for: the request
// goes on with the slot its sub-agent's last one named.
func TestSubAgentSlotLookTimesOut(t *testing.T) {
	w := subAgentScript(t)
	w.Settings(`{"providers": {"local": {"sideExtraBody": {"id_slot": 3}}}}`)
	var looks atomic.Int64
	release := make(chan struct{})
	defer close(release)
	w.Model.SetSlots(func() []apptest.Slot {
		if looks.Add(1) > 1 {
			select {
			case <-release:
			case <-time.After(5 * time.Second):
			}
		}
		reqs := w.Model.Requests()
		return []apptest.Slot{{Prompt: reqs[0].In + reqs[0].Out}, {}, {}, {Prompt: 200}}
	})
	o := testOptions(w, "-p", "which port does the server use?")
	o.SlotLook = 200 * time.Millisecond
	r := runWith(t, context.Background(), o).wantCode(t, 0)
	reqs := w.Model.Requests()
	if len(reqs) != 4 || reqs[1].JSON["id_slot"] != 1.0 || reqs[2].JSON["id_slot"] != 1.0 {
		t.Fatalf("%d requests, the sub-agent's naming slots %v and %v, want 1 and 1\nstderr:\n%s", len(reqs), reqs[1].JSON["id_slot"], reqs[2].JSON["id_slot"], r.err)
	}
	has(t, "gnosh.log", gnoshLog(t, w), "'s request names slot 1, as its last did: the server's slots could not be read")
}

// Where it cannot help, a sub-agent's requests name no slot, as before: a
// provider whose extraBody names one for every request, a server with no
// slot to spare, a server that does not show its slots.
func TestSubAgentNamesNoSlot(t *testing.T) {
	for _, c := range []struct {
		name, settings string
		slots          int // the server's, or 0 for a server that does not show them
		slot           any // what every request names
		log            string
	}{
		{"the provider names one", `{"providers": {"local": {"extraBody": {"id_slot": 0}, "sideExtraBody": {"id_slot": 3}}}}`, 4, 0.0, ""},
		{"the provider leaves it to the server", `{"providers": {"local": {"extraBody": {"id_slot": -1}, "sideExtraBody": {"id_slot": 3}}}}`, 4, -1.0, ""},
		{"no slot to spare", `{"providers": {"local": {"sideExtraBody": {"id_slot": 1}}}}`, 2, nil,
			"'s request names no slot: none of the server's 2 slots is at rest and free of the conversation and the side requests (slot 0 the conversation's, slot 1 the side requests')"},
		{"no slots shown", `{}`, 0, nil, "'s request names no slot: the server's slots could not be read"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := subAgentScript(t)
			w.Settings(c.settings)
			if c.slots > 0 {
				w.Model.SetKeep(apptest.Keep{Slots: c.slots})
			}
			run(t, w, "-p", "which port does the server use?").wantCode(t, 0)
			for i, req := range w.Model.Requests() {
				if got := req.JSON["id_slot"]; got != c.slot {
					t.Errorf("request %d names slot %v, want %v", i, got, c.slot)
				}
			}
			log := gnoshLog(t, w)
			if c.log == "" {
				hasNot(t, "gnosh.log", log, "'s request names")
				return
			}
			has(t, "gnosh.log", log, c.log)
		})
	}
}
