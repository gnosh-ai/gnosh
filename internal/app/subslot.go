package app

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is the slot a sub-agent's requests name on a model server of
// one's own (llama.cpp's id_slot), so that a sub-agent never takes the
// conversation's place in the server's memory.
//
// A llama.cpp server puts a request that names no slot in the slot at rest
// whose prompt begins most as the request's does, when that is more than a
// tenth of the request; or else in an empty slot; or else in the one least
// recently used (build b13494, server_slot_sched::select). A sub-agent is a
// conversation of its own, and while the session waits for it the
// conversation's slot stands at rest. A chat template that writes the
// tools before the system prompt has a sub-agent's request begin as the
// conversation does; and once the other slots have been used since, by the
// side requests or by sub-agents side by side, the conversation's slot is
// the one least recently used. Either way the sub-agent is read there, and
// the session's next request reads the whole conversation again: minutes,
// for a long one (spec/gnosh/harness-local-models.md, LM-14).
//
// So every request of a sub-agent that carries its conversation names a
// slot: one that holds neither the conversation nor the side requests
// (sideExtraBody); the one it named before, for as long as neither the
// conversation nor another's request is found in it; and, where the server
// has enough, one at rest that no other sub-agent of the session holds. A
// server holds a request that names a slot at work until the slot is free.
// With no such slot the request names none, as before. A session whose
// requests name a slot of their own (extraBody) is left as it is, and so
// is a sub-agent with another model than the session's.
//
// A server does not say whose conversation a slot holds, only how many
// tokens. The conversation's is the one slot at rest whose count is about
// the conversation's (core.Near), or else where the session last knew it
// to be (serverload.go, reread.go); when neither says, every slot that may
// hold it is left alone: those at rest of about its size, and those at
// work. A sub-agent looks at the slots before its first request, and again
// after a request of the session's own has gone out, which may have put
// the conversation elsewhere.

// subSlotLook is how long a sub-agent's look at the server's slots may
// take: a server answers between two chunks of a prompt it reads for
// another, and one that has not answered by then is not waited for.
const subSlotLook = 10 * time.Second

// subSlots is what the session keeps of the slots its sub-agents' requests
// name. It is guarded by its lock.
type subSlots struct {
	mu sync.Mutex
	// server names the model server and the model the slots are on
	// (serverOf): a session whose model was changed knows nothing of the
	// new one's.
	server string
	// of is each sub-agent's slot, by its id. One that has ended stays
	// until another takes its slot: the slot holds nobody's work then, and
	// the same sub-agent given more to do (SendMessage) finds its own.
	of map[string]subSlot
	// asked counts the requests of the session's own that carried the
	// conversation.
	asked int
}

// subSlot is the slot a sub-agent's requests name, or -1 for none; looked
// is subSlots.asked as it was when the sub-agent last looked at the
// server, and done says the sub-agent has ended.
type subSlot struct {
	slot, looked int
	done         bool
}

// on makes the slots kept those of server.
func (s *subSlots) on(server string) {
	if s.server != server {
		s.server, s.of = server, map[string]subSlot{}
	}
}

// sent is told that a request of the session's own that carries the
// conversation is going out: it may put the conversation in another slot.
func (s *subSlots) sent() {
	s.mu.Lock()
	s.asked++
	s.mu.Unlock()
}

// fresh reports whether the sub-agent's slot holds without a look: it has
// looked, and no request of the session's own has gone out since. The
// caller holds the lock.
func (s *subSlots) fresh(id string) bool {
	o, ok := s.of[id]
	return ok && !o.done && o.looked == s.asked
}

// ended is told that a sub-agent has ended: its slot holds nobody's work
// now.
func (s *subSlots) ended(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch o, ok := s.of[id]; {
	case !ok:
	case o.slot < 0:
		delete(s.of, id)
	default:
		o.done = true
		s.of[id] = o
	}
}

// subOutgoing is the last look at a sub-agent's requests before they are
// sent: they are prepared as the session's own are, and name a slot of the
// sub-agent's own in place of one of the session's.
func (l *live) subOutgoing(sub *subSession) func(context.Context, string, *core.Request) {
	return func(ctx context.Context, provider string, req *core.Request) {
		l.prepare(provider, req)
		l.nameSubSlot(ctx, sub, provider, req)
	}
}

// nameSubSlot has a request of a sub-agent name the sub-agent's slot. A
// request that does not carry the sub-agent's conversation (one with no
// tools: a side request's) is left alone.
func (l *live) nameSubSlot(ctx context.Context, sub *subSession, provider string, req *core.Request) {
	if len(req.Tools) == 0 {
		return
	}
	if _, named := req.Extra["id_slot"]; named {
		return
	}
	a := l.agentReady.Load()
	if a == nil {
		return
	}
	m := a.Model()
	if !m.Local || m.Provider == nil || m.Provider.Name() != provider || m.Info.ID != req.Model {
		return
	}
	lr, ok := m.Provider.(core.LoadReporter)
	if !ok {
		return
	}
	pu := l.providerUsed(provider)
	if pu == nil || ownSlot(pu.cfg.ExtraBody) != nil {
		return
	}
	server, id := serverOf(m), sub.id
	s := &l.subSlots
	s.mu.Lock()
	s.on(server)
	had, known := s.of[id]
	fresh, asked := s.fresh(id), s.asked
	s.mu.Unlock()
	if fresh {
		if had.slot >= 0 {
			addExtra(req, "id_slot", had.slot)
			l.flog.logf("slot", "sub-agent %s's request names slot %d, as its requests before", shortID(id), had.slot)
		}
		return
	}

	lctx, cancel := context.WithTimeout(ctx, subSlotLook)
	load, err := lr.Load(lctx, m.Info.ID)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return // (the request is not sent)
		}
		// The slot it has while it runs, if any: one that ended and was
		// given more to do may have had its slot taken meanwhile.
		slot := -1
		if known && !had.done {
			slot = had.slot
		}
		s.mu.Lock()
		s.on(server)
		s.of[id] = subSlot{slot: slot, looked: asked}
		s.mu.Unlock()
		if slot < 0 {
			l.flog.logf("slot", "sub-agent %s's requests name no slot: the server's slots could not be read (%v)", shortID(id), err)
			return
		}
		addExtra(req, "id_slot", slot)
		l.flog.logf("slot", "sub-agent %s's request names slot %d, as its requests before: the server's slots could not be read (%v)", shortID(id), slot, err)
		return
	}
	// The conversation's size by the server's own count, the last request
	// and its reply, as its slot holds it (or the session's own count,
	// before the server has counted one); and the sub-agent's.
	p := slotPick{load: load, size: a.Holds(m), known: l.convKnown(server), side: ownSlot(pu.cfg.SideExtraBody)}
	if p.size == 0 {
		p.size = a.Size()
	}
	if sub.agent != nil {
		p.ownSize = sub.agent.Holds(sub.agent.Model())
	}
	s.mu.Lock()
	s.on(server)
	slot, why := s.take(id, p, asked)
	s.mu.Unlock()
	if slot < 0 {
		l.flog.logf("slot", "sub-agent %s's requests name no slot: %s", shortID(id), why)
		return
	}
	addExtra(req, "id_slot", slot)
	l.flog.logf("slot", "sub-agent %s's requests name slot %d: %s", shortID(id), slot, why)
}

// convKnown is where the session last knew its conversation to be on
// server, the likelier first: the slot the looks took for its last
// request while it waited for it (serverload.go), then the place the looks
// of an idle session learned (reread.go).
func (l *live) convKnown(server string) []int {
	var out []int
	l.stopped.mu.Lock()
	last := l.stopped.server
	l.stopped.mu.Unlock()
	l.load.mu.Lock()
	slot := l.load.slot
	l.load.mu.Unlock()
	if slot >= 0 && last == server {
		out = append(out, slot)
	}
	r := &l.reread
	r.mu.Lock()
	if p := r.place; p.known && p.server == server {
		out = append(out, p.slot)
	}
	r.mu.Unlock()
	return out
}

// take chooses the slot of the sub-agent id by p, with what is kept of the
// other sub-agents', and keeps it; asked is subSlots.asked as it was
// before the look. A sub-agent that has ended is forgotten once another
// takes its slot.
func (s *subSlots) take(id string, p slotPick, asked int) (int, string) {
	p.own, p.others, p.left = -1, map[int]bool{}, map[int]bool{}
	for oid, o := range s.of {
		switch {
		case o.slot < 0:
		case oid == id:
			p.own = o.slot
		case o.done:
			p.left[o.slot] = true
		default:
			p.others[o.slot] = true
		}
	}
	slot, why := p.pick()
	s.of[id] = subSlot{slot: slot, looked: asked}
	for oid, o := range s.of {
		if slot >= 0 && oid != id && o.done && o.slot == slot {
			delete(s.of, oid)
		}
	}
	return slot, why
}

// slotPick is what a sub-agent's slot is chosen by: one look at the
// server's slots, and what the session knows.
type slotPick struct {
	load core.ServerLoad
	// size is about how many tokens the conversation is, and known the
	// slots the session last knew it to be in, the likelier first.
	size  int
	known []int
	// side are the side requests' own slots.
	side []int
	// own is the slot the sub-agent named before, or -1, and ownSize about
	// how many tokens its own conversation is; others are the slots of the
	// session's other sub-agents that are at work, and left those of ones
	// that have ended.
	own, ownSize int
	others, left map[int]bool
}

// pick returns the slot the sub-agent's requests name and why, or -1 and
// why none. It is the one it named before, while that one is at rest and
// holds neither the conversation nor the side requests; else the best of
// those that hold neither (better).
func (p slotPick) pick() (int, string) {
	n := len(p.load.Slots)
	off := map[int]string{}
	for _, i := range p.side {
		if i >= 0 && i < n {
			off[i] = "the side requests'"
		}
	}
	conv, maybe := p.conversation()
	for _, i := range maybe {
		if _, set := off[i]; !set {
			off[i] = "maybe the conversation's"
		}
	}
	if conv >= 0 {
		off[conv] = "the conversation's"
	}
	var free []int
	for i := range n {
		if _, out := off[i]; !out {
			free = append(free, i)
		}
	}
	if len(free) == 0 {
		if n == 0 {
			return -1, "the server shows no slots"
		}
		return -1, fmt.Sprintf("none of the server's %s is free of the conversation and the side requests (%s)", countWords(n, "slot", "slots"), slotWords(off))
	}
	taken := ""
	if len(off) > 0 {
		taken = " (" + slotWords(off) + ")"
	}
	if slices.Contains(free, p.own) && !p.load.Slots[p.own].Busy {
		return p.own, "the one they named before" + taken
	}
	best := slices.MinFunc(free, p.better)
	s := p.load.Slots[best]
	why := fmt.Sprintf("at rest, the one that holds least (%s tokens)", kTokens(s.Prompt))
	switch {
	case s.Busy:
		why = "at work: the server holds the request until it is free"
	case p.left[best]:
		why = "at rest, where a sub-agent that has ended was"
	case s.Prompt == 0:
		why = "at rest and empty"
	}
	if p.others[best] {
		why += ", and another sub-agent's too"
	}
	return best, why + taken
}

// better orders two slots that are free for the sub-agent, the better
// first: at rest; not another sub-agent's, so that sub-agents side by side
// are read side by side; where one that has ended was; holding the least;
// the lowest number.
func (p slotPick) better(a, b int) int {
	sa, sb := p.load.Slots[a], p.load.Slots[b]
	return cmp.Or(
		falseFirst(sa.Busy, sb.Busy),
		falseFirst(p.others[a], p.others[b]),
		falseFirst(!p.left[a], !p.left[b]),
		cmp.Compare(sa.Prompt, sb.Prompt),
		cmp.Compare(a, b),
	)
}

// falseFirst orders false before true.
func falseFirst(x, y bool) int {
	switch {
	case x == y:
		return 0
	case !x:
		return -1
	}
	return 1
}

// conversation returns the slot that holds the session's conversation, or
// -1 and the slots that may: the one slot at rest whose count is about the
// conversation's, or else the likeliest known one, with the slots at work,
// one of which a request of the session's may be in. The sub-agent's own
// slot, while its count is about the sub-agent's conversation, is taken
// for its own by its count.
func (p slotPick) conversation() (int, []int) {
	var near, busy []int
	for i, s := range p.load.Slots {
		switch {
		case slices.Contains(p.side, i):
		case s.Busy:
			busy = append(busy, i)
		case i == p.own && p.ownSize > 0 && core.Near(s.Prompt, p.ownSize):
		case p.size > 0 && s.Prompt > 0 && core.Near(s.Prompt, p.size):
			near = append(near, i)
		}
	}
	if len(near) == 1 {
		return near[0], nil
	}
	for _, k := range p.known {
		if k >= 0 && k < len(p.load.Slots) && !slices.Contains(p.side, k) && (len(near) == 0 || slices.Contains(near, k)) {
			return k, busy
		}
	}
	return -1, append(near, busy...)
}

// slotWords says which slots are not free, and whose they are: "slot 0 the
// conversation's, slot 3 the side requests'".
func slotWords(off map[int]string) string {
	var out []string
	for _, i := range slices.Sorted(maps.Keys(off)) {
		out = append(out, fmt.Sprintf("slot %d %s", i, off[i]))
	}
	return strings.Join(out, ", ")
}
