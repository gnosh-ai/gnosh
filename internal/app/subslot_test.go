package app

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// The slot a sub-agent's requests name (subslot.go), case by case. The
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
		{"the one it named before",
			[]core.SlotLoad{held, at(0), at(5100), at(200)}, side, nil, 2, 5000, nil, nil,
			2, "the one they named before (slot 0 the conversation's, slot 3 the side requests')"},
		{"not once the conversation is in it",
			[]core.SlotLoad{at(0), held, at(0), at(200)}, side, nil, 1, 5000, nil, nil,
			0, "at rest and empty (slot 1 the conversation's, slot 3 the side requests')"},
		{"nor while another's request is in it",
			[]core.SlotLoad{held, work(9000), at(0), at(200)}, side, nil, 1, 5000, nil, nil,
			2, "at rest and empty"},
		{"sub-agents side by side get one each",
			[]core.SlotLoad{held, at(4000), at(0), at(200)}, side, nil, -1, 0, []int{1}, nil,
			2, "at rest and empty"},
		{"and share one only when there is no other at rest",
			[]core.SlotLoad{held, work(4000), at(5000), at(200)}, side, nil, -1, 0, []int{2}, nil,
			2, "at rest, the one that holds least (5k tokens), and another sub-agent's too"},
		{"or no other at all",
			[]core.SlotLoad{held, work(4000), work(5000), at(200)}, side, nil, -1, 0, []int{1, 2}, nil,
			1, "at work: the server holds the request until it is free, and another sub-agent's too"},
		{"where one that ended was, before an empty one",
			[]core.SlotLoad{held, at(0), at(6000), at(200)}, side, nil, -1, 0, nil, []int{2},
			2, "at rest, where a sub-agent that has ended was"},
		{"else the one that holds least",
			[]core.SlotLoad{held, at(9000), at(2000), at(200)}, side, nil, -1, 0, nil, nil,
			2, "at rest, the one that holds least (2k tokens)"},
		{"one at work, the conversation found at rest: the server holds the request",
			[]core.SlotLoad{held, work(4000), at(200)}, []int{2}, nil, -1, 0, nil, nil,
			1, "at work: the server holds the request until it is free"},
		{"too few slots: none",
			[]core.SlotLoad{held, at(200)}, []int{1}, nil, -1, 0, nil, nil,
			-1, "none of the server's 2 slots is free of the conversation and the side requests (slot 0 the conversation's, slot 1 the side requests')"},
		{"one slot: none",
			[]core.SlotLoad{held}, nil, nil, -1, 0, nil, nil,
			-1, "none of the server's 1 slot is free"},
		{"no slots: none",
			nil, side, nil, -1, 0, nil, nil,
			-1, "the server shows no slots"},
		{"two of about the conversation's size: both left alone",
			[]core.SlotLoad{held, at(conv + 900), at(0), at(200)}, side, nil, -1, 0, nil, nil,
			2, "(slot 0 maybe the conversation's, slot 1 maybe the conversation's, slot 3 the side requests')"},
		{"so with no other slot, none",
			[]core.SlotLoad{held, at(conv + 900), at(200)}, []int{2}, nil, -1, 0, nil, nil,
			-1, "none of the server's 3 slots"},
		{"unless the place it was known in tells which",
			[]core.SlotLoad{held, at(conv + 900), at(200)}, []int{2}, []int{1}, -1, 0, nil, nil,
			0, "(slot 1 the conversation's, slot 2 the side requests')"},
		{"the conversation at work in its known place: that slot and every one at work left alone",
			[]core.SlotLoad{work(conv + 500), at(0), work(4000), at(200)}, side, []int{0}, -1, 0, nil, nil,
			1, "(slot 0 the conversation's, slot 2 maybe the conversation's, slot 3 the side requests')"},
		{"the conversation nowhere at rest and its place not known: every slot at work left alone",
			[]core.SlotLoad{work(conv + 500), work(4000), at(0), at(200)}, side, nil, -1, 0, nil, nil,
			2, "(slot 0 maybe the conversation's, slot 1 maybe the conversation's, slot 3 the side requests')"},
		{"and with every other at work, none",
			[]core.SlotLoad{work(conv + 500), work(4000), work(0), at(200)}, side, nil, -1, 0, nil, nil,
			-1, "none of the server's 4 slots"},
		{"its own slot is its own by its count, though that is about the conversation's",
			[]core.SlotLoad{work(conv + 500), held, at(0), at(200)}, side, nil, 1, conv + 50, nil, nil,
			1, "the one they named before"},
		{"a side slot past the server's last is no slot",
			[]core.SlotLoad{held, at(0)}, []int{7}, nil, -1, 0, nil, nil,
			1, "at rest and empty (slot 0 the conversation's)"},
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

// What the session keeps of its sub-agents' slots: side by side each has
// its own; one keeps its slot without a look until a request of the
// session's own has gone out; the slot of one that ended goes to the next,
// before an empty one, and the one that ended, given more to do, finds its
// own while nobody has taken it.
func TestSubSlotsKept(t *testing.T) {
	var s subSlots
	s.on("server")
	p := slotPick{load: core.ServerLoad{Slots: []core.SlotLoad{{Prompt: 30100}, {}, {}, {}, {Prompt: 200}}}, size: 30000, side: []int{4}}
	take := func(id string, want int) {
		t.Helper()
		s.mu.Lock()
		defer s.mu.Unlock()
		if got, why := s.take(id, p, s.asked); got != want {
			t.Errorf("%s takes slot %d (%s), want %d", id, got, why, want)
		}
	}
	fresh := func(id string, want bool) {
		t.Helper()
		s.mu.Lock()
		defer s.mu.Unlock()
		if got := s.fresh(id); got != want {
			t.Errorf("%s's slot holds without a look: %v, want %v", id, got, want)
		}
	}
	take("a", 1)
	take("b", 2)
	fresh("a", true)
	fresh("c", false)
	s.sent()
	fresh("a", false)
	take("a", 1)
	fresh("a", true)
	s.ended("a")
	fresh("a", false)
	take("c", 1) // where a was, before the empty 3
	take("a", 3) // given more to do, its slot taken
	s.ended("a")
	take("a", 3) // given more again: its own
	s.ended("b")
	take("d", 2)
	if _, kept := s.of["b"]; kept {
		t.Error("the sub-agent that ended is still kept after another took its slot")
	}
	s.mu.Lock()
	n := len(s.of)
	s.mu.Unlock()
	if n != 3 {
		t.Errorf("%d sub-agents kept, want 3 (a, c, d)", n)
	}
	s.on("another server")
	if len(s.of) != 0 {
		t.Errorf("a new server's slots start with %d sub-agents kept", len(s.of))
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

// On a llama.cpp server with four slots, the fourth the side requests', a
// sub-agent's requests name a slot of their own: neither the
// conversation's nor the side requests', the same one for both. The
// conversation's slot is left as it was, so the session's next request is
// read from its new message on. Without the names, the server puts the
// sub-agent in the conversation's slot, as llama.cpp would, and the
// session's next request is read in full.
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
		"'s requests name slot 1: at rest and empty (slot 0 the conversation's, slot 3 the side requests')",
		"'s request names slot 1, as its requests before")

	bare := make([]apptest.Request, len(reqs))
	for i, req := range reqs {
		bare[i] = req
		bare[i].JSON = maps.Clone(req.JSON)
		delete(bare[i].JSON, "id_slot")
	}
	if reads := keep.Reads(bare); reads[1].Lane != 0 || reads[3].From != 0 {
		t.Errorf("without the names, the sub-agent is read in slot %d and the session's next request from message %d: want slot 0 and message 0, or the test shows nothing", reads[1].Lane, reads[3].From)
	}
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
		{"no slot to spare", `{"providers": {"local": {"sideExtraBody": {"id_slot": 1}}}}`, 2, nil,
			"'s requests name no slot: none of the server's 2 slots is free of the conversation and the side requests (slot 0 the conversation's, slot 1 the side requests')"},
		{"no slots shown", `{}`, 0, nil, "'s requests name no slot: the server's slots could not be read"},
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
				hasNot(t, "gnosh.log", log, "'s requests name", "'s request names")
				return
			}
			has(t, "gnosh.log", log, c.log)
		})
	}
}
