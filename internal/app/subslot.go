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

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is the slot a sub-agent's requests name on a model server of
// one's own (llama.cpp's id_slot), so that a sub-agent never takes the
// conversation's place in the server's memory (spec/DECISIONS.md item
// 495).
//
// A llama.cpp server puts a request that names no slot in the slot at rest
// whose prompt begins most as the request's does, when that is more than a
// tenth of the request; or else in an empty slot; or else in the one least
// recently used (build b13494, server_slot_sched::select). A sub-agent is a
// conversation of its own, and while the session waits for it the
// conversation's slot stands at rest. A chat template that writes the
// tools before the system prompt has a sub-agent's request begin as the
// conversation does; and once the other slots have been used since, by the
// side requests, by other sub-agents or by another session, the
// conversation's slot is the one least recently used. Either way the
// sub-agent is read there, and the session's next request reads the whole
// conversation again: minutes, for a long one
// (spec/gnosh/harness-local-models.md, LM-14).
//
// So each request of a sub-agent that carries its conversation looks at
// the server's slots and names one. Never the conversation's, nor the side
// requests' (sideExtraBody), nor one at work, which may hold a request of
// the session's own: a server holds a request that names a slot at work
// until the slot is free, and then puts it there. It names the slot it
// named before, while that one is at rest and still holds its work, or is
// at work on its own last request, which broke off unanswered a moment ago
// (the server goes on with that for a while, as slotname.go says); else
// one at rest: one no other sub-agent of the session holds, where the
// server has enough; an empty one; one where a sub-agent that has ended
// was; the one that holds least. Only when none is at rest does it name
// another sub-agent's slot at work. With none at all the request names no
// slot, as before, and the next one looks again. A session whose requests
// name a slot of their own (extraBody) is left as it is, and so is a
// sub-agent with another model than the session's.
//
// A server does not say whose conversation a slot holds, only how many
// tokens. The conversation's is the one slot at rest whose count is about
// the conversation's (core.Near), not counting the slots the session's
// sub-agents named, nor the sub-agent's own while its count is about the
// sub-agent's and the session did not last see its conversation there.
// With the conversation's slot found, the sub-agents' slots of about its
// size hold their own work. With two such slots or none, every one of
// them may hold it, the sub-agents' too. The slots the session last knew
// it in (serverload.go, reread.go) may hold it either way.

// subSlotLook is how long a sub-agent's look at the server's slots may
// take before its request goes on without it (Options.SlotLook). A
// llama.cpp server of build b13494 answers it while it computes (it serves
// SLOT_GET while it yields to its queue), in milliseconds; an older one
// between two chunks of a prompt it reads; and none while it writes a slot
// to its disk or reads one back.
const subSlotLook = 10 * time.Second

// slotLook is subSlotLook, or what the program was given.
func (l *live) slotLook() time.Duration {
	if d := l.p.o.SlotLook; d > 0 {
		return d
	}
	return subSlotLook
}

// subSlots is what the session keeps of the slots its sub-agents' requests
// name. It is guarded by its lock.
type subSlots struct {
	mu sync.Mutex
	// server names the model server and the model the slots are on
	// (serverOf): a session whose model was changed knows nothing of the
	// new one's.
	server string
	// of is the slot each sub-agent's last request named, by its id. One
	// that has ended stays until another takes its slot: what is there is
	// nobody's work now, and the same sub-agent given more to do
	// (SendMessage) finds its own.
	of map[string]subSlot
}

// subSlot is the slot a sub-agent's last request named, or -1 for none;
// when, and how many tokens the server had counted of the sub-agent's
// conversation then (agent.Holds): a request that was answered changes
// that count, one that broke off does not. broke is when a request of the
// sub-agent's broke off since, as the events tell it (zero for none), and
// done says the sub-agent has ended.
type subSlot struct {
	slot  int
	at    time.Time
	holds int
	broke time.Time
	done  bool
}

// brokeOff reports whether the request that named the slot last broke
// off unanswered a moment ago: the server's count of the sub-agent's
// conversation, ownSize, is what it was when the request went out, and it
// broke off within two minutes, as the session's own after a stop
// (slotname.go). The time it went out stands for the time it broke off
// until the events tell that.
func (o subSlot) brokeOff(ownSize int, now time.Time) bool {
	if o.done || o.slot < 0 || o.holds != ownSize {
		return false
	}
	return now.Sub(o.at) <= stoppedFor || !o.broke.IsZero() && now.Sub(o.broke) <= stoppedFor
}

// subSlotMoment takes the events as they go by: when a sub-agent's request
// broke off, which a try again or a reply cut short tells.
func (l *live) subSlotMoment(ev any) {
	var id string
	switch e := ev.(type) {
	case *agent.RetryEvent:
		id = e.Agent
	case *agent.ReplyEvent:
		if e.StopReason == core.StopError || e.StopReason == core.StopCancelled {
			id = e.Agent
		}
	}
	if id == "" {
		return
	}
	s := &l.subSlots
	s.mu.Lock()
	defer s.mu.Unlock()
	if o, ok := s.of[id]; ok && !o.done {
		o.broke = l.p.now()
		s.of[id] = o
	}
}

// on makes the slots kept those of server.
func (s *subSlots) on(server string) {
	if s.server != server {
		s.server, s.of = server, map[string]subSlot{}
	}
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
		if sub.hosted() != "" && slices.Contains(l.held(false), heldFound) {
			// (What a search brought once /model had gone to a hosted model,
			// which asked nobody, is not for a report that one reads either.)
			sub.log.withhold(req)
		}
		l.prepare(sub.log, provider, req)
		l.nameSubSlot(ctx, sub, provider, req)
	}
}

// nameSubSlot has a request of a sub-agent name the sub-agent's slot, by
// one look at the server's slots. A request that does not carry the
// sub-agent's conversation (one with no tools: a side request's) is left
// alone.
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
	if pu == nil {
		return
	}
	if _, set := pu.cfg.ExtraBody["id_slot"]; set {
		return // (the provider places every request itself, -1 too)
	}
	server, id := serverOf(m), sub.id
	s := &l.subSlots
	// What the server had counted of the sub-agent's conversation by its
	// last answer.
	ownSize := 0
	if sub.agent != nil {
		ownSize = sub.agent.Holds(sub.agent.Model())
	}
	now := l.p.now()

	lctx, cancel := context.WithTimeout(ctx, l.slotLook())
	load, err := lr.Load(lctx, m.Info.ID)
	cancel()
	s.mu.Lock()
	s.on(server)
	last, kept := s.of[id]
	s.mu.Unlock()
	open := kept && !last.done && last.slot >= 0
	if err != nil {
		if ctx.Err() != nil {
			return // (the request is not sent)
		}
		// The slot its last request named, while it runs: nothing says
		// otherwise.
		if !open {
			l.flog.logf("slot", "sub-agent %s's request names no slot: the server's slots could not be read (%v)", shortID(id), err)
			return
		}
		s.mu.Lock()
		s.on(server)
		s.of[id] = subSlot{slot: last.slot, at: now, holds: ownSize}
		s.mu.Unlock()
		addExtra(req, "id_slot", last.slot)
		l.flog.logf("slot", "sub-agent %s's request names slot %d, as its last did: the server's slots could not be read (%v)", shortID(id), last.slot, err)
		return
	}
	// The conversation's size by the server's own count, the last request
	// and its reply, as its slot holds it (or the session's own count,
	// before the server has counted one); and the sub-agent's. Its last
	// request broke off unanswered when the server's count of its
	// conversation is as it was when that request went out.
	p := slotPick{load: load, size: a.Holds(m), known: l.convKnown(server), side: ownSlot(pu.cfg.SideExtraBody), ownSize: ownSize}
	if p.size == 0 {
		p.size = a.Size()
	}
	p.dropped = kept && last.brokeOff(ownSize, now)
	s.mu.Lock()
	s.on(server)
	slot, why := s.take(id, p, now)
	s.mu.Unlock()
	if slot < 0 {
		l.flog.logf("slot", "sub-agent %s's request names no slot: %s", shortID(id), why)
		return
	}
	addExtra(req, "id_slot", slot)
	l.flog.logf("slot", "sub-agent %s's request names slot %d: %s", shortID(id), slot, why)
}

// convKnown is where the session last knew its conversation to be on
// server: the slot the looks took for its last request while it waited
// for it (serverload.go), and the place the looks of an idle session
// learned (reread.go).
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
// other sub-agents', and keeps it, as named now. A sub-agent that has
// ended is forgotten once another takes its slot.
func (s *subSlots) take(id string, p slotPick, now time.Time) (int, string) {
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
	s.of[id] = subSlot{slot: slot, at: now, holds: p.ownSize}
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
	// slots the session last knew it to be in.
	size  int
	known []int
	// side are the side requests' own slots, as their requests name them.
	side []int
	// own is the slot the sub-agent's last request named, or -1, and
	// ownSize about how many tokens its own conversation is (0 before the
	// server has counted it); dropped says that request broke off
	// unanswered a moment ago, and the server may still be at work on it
	// there. others are the slots of the session's other sub-agents that
	// are at work, and left those of ones that have ended.
	own, ownSize int
	dropped      bool
	others, left map[int]bool
}

// Why a slot is not free for the sub-agent.
const (
	offSide  = "the side requests'"
	offConv  = "the conversation's"
	offMaybe = "maybe the conversation's"
	offWork  = "at work"
)

// pick returns the slot the sub-agent's request names and why, or -1 and
// why none.
func (p slotPick) pick() (int, string) {
	n := len(p.load.Slots)
	if n == 0 {
		return -1, "the server shows no slots"
	}
	conv, maybe, busy := p.conversation()
	off := map[int]string{}
	for _, i := range busy {
		off[i] = offWork
	}
	for _, i := range maybe {
		off[i] = offMaybe
	}
	if conv >= 0 {
		off[conv] = offConv
	}
	for i := range n {
		if p.isSide(i) {
			off[i] = offSide
		}
	}
	taken := " (" + slotWords(off) + ")"
	if len(off) == 0 {
		taken = ""
	}
	if p.own >= 0 && p.own < n && off[p.own] == offWork && !p.others[p.own] && p.heldBreak() {
		// (Its own request, as like as not: what the server read of it
		// is kept for this one.)
		return p.own, "the one it named before, at work on its last request, which broke off: the server holds this one until it is free" + taken
	}
	var free, shared []int
	for i := range n {
		switch off[i] {
		case "":
			free = append(free, i)
		case offWork:
			if p.others[i] {
				shared = append(shared, i)
			}
		}
	}
	if len(free) == 0 {
		if len(shared) == 0 {
			return -1, fmt.Sprintf("none of the server's %s is at rest and free of the conversation and the side requests%s", countWords(n, "slot", "slots"), taken)
		}
		return slices.MinFunc(shared, p.better), "another sub-agent's, at work, since none free is at rest: the server holds the request until it is free" + taken
	}
	best := slices.MinFunc(free, p.better)
	if slices.Contains(free, p.own) && p.stillOwn() && (!p.others[p.own] || p.others[best]) {
		// (One it shares with another is left for a slot of its own.)
		return p.own, "the one it named before" + taken
	}
	s := p.load.Slots[best]
	why := fmt.Sprintf("at rest, the one that holds least (%s tokens)", kTokens(s.Prompt))
	switch {
	case s.Prompt == 0:
		why = "at rest and empty"
	case p.left[best]:
		why = "at rest, where a sub-agent that has ended was"
	}
	if p.others[best] {
		why += ", and another sub-agent's too"
	}
	return best, why + taken
}

// better orders two slots the sub-agent may take, the better first: not
// another sub-agent's, so that sub-agents side by side are read side by
// side; empty; where one that has ended was, whose work is the session's
// and done; holding the least; the lowest number.
func (p slotPick) better(a, b int) int {
	sa, sb := p.load.Slots[a], p.load.Slots[b]
	return cmp.Or(
		falseFirst(p.others[a], p.others[b]),
		falseFirst(sa.Prompt > 0, sb.Prompt > 0),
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

// stillOwn reports whether the sub-agent's own slot still holds its work,
// as far as its count tells (nothing else was read there since), or what
// was read of its last request, which broke off.
func (p slotPick) stillOwn() bool {
	s := p.load.Slots[p.own]
	return p.heldBreak() || p.ownSize == 0 || s.Prompt == 0 || core.Near(s.Prompt, p.ownSize)
}

// heldBreak reports whether the sub-agent's own slot may be at work on, or
// hold what was read of, its last request, which broke off a moment ago:
// not when its count is about the conversation's, unless it is about the
// sub-agent's too. (A slot where the session last saw its conversation is
// none of the sub-agent's: conversation.)
func (p slotPick) heldBreak() bool {
	s := p.load.Slots[p.own]
	return p.dropped && (!core.Near(s.Prompt, p.size) || core.Near(s.Prompt, p.ownSize))
}

// isSide reports whether slot i is the side requests': a server takes the
// number a request names round its slots (id_slot % slots).
func (p slotPick) isSide(i int) bool {
	n := len(p.load.Slots)
	for _, s := range p.side {
		if s >= 0 && s%n == i {
			return true
		}
	}
	return false
}

// conversation returns the slot that holds the session's conversation, or
// -1; the other slots that may hold it; and the slots at work, one of
// which a request of the session's own may be in. It is the one slot at
// rest whose count is about the conversation's, not counting the slots
// the session's sub-agents named, nor the sub-agent's own while its count
// is about the sub-agent's and the session did not last see its
// conversation there. When it is found, the sub-agents' slots of about its
// size hold their own work. When two slots or none are such, every one of
// them may hold it, the sub-agents' too. The slots the session last knew
// it in may hold it either way.
func (p slotPick) conversation() (conv int, maybe, busy []int) {
	n := len(p.load.Slots)
	var near, theirs []int
	for i, s := range p.load.Slots {
		switch {
		case p.isSide(i):
		case s.Busy:
			busy = append(busy, i)
		case i == p.own && p.ownSize > 0 && core.Near(s.Prompt, p.ownSize) && !slices.Contains(p.known, i):
		case p.size > 0 && s.Prompt > 0 && core.Near(s.Prompt, p.size):
			if p.others[i] || p.left[i] {
				theirs = append(theirs, i)
			} else {
				near = append(near, i)
			}
		}
	}
	// (The slots the session last knew it in may hold it whether or not
	// one is found: what is found may be another conversation of its size.)
	var known []int
	for _, k := range p.known {
		if k >= 0 && k < n && !p.isSide(k) {
			known = append(known, k)
		}
	}
	if len(near) == 1 {
		return near[0], known, busy
	}
	return -1, slices.Concat(theirs, near, known), busy
}

// slotWords says which slots are not free, and why: "slot 0 the
// conversation's, slot 3 the side requests'".
func slotWords(off map[int]string) string {
	var out []string
	for _, i := range slices.Sorted(maps.Keys(off)) {
		out = append(out, fmt.Sprintf("slot %d %s", i, off[i]))
	}
	return strings.Join(out, ", ")
}
