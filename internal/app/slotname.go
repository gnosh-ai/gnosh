package app

import (
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is the naming of a slot in a request that follows one the
// session stopped.
//
// A llama.cpp server works on for a moment at a request whose asker has
// gone: it looks for a gone asker only when it has had nothing to say to
// anybody for a second, and then lets the slot go between two chunks of
// the prompt. A request of the same conversation that comes in that moment
// is not given the slot, which is still at work: it is given another, is
// read there from its first token, and puts out whatever conversation that
// slot held (build 11714, 10 December 2026: five trials of five). So a
// person who stops a turn while a long prompt is read and types again, or
// types while the session works on its own, or while it reads its
// conversation to a server that had lost it, waits for all of the
// conversation to be read anew, beside the reading they stopped.
//
// A request that names its slot (llama.cpp's id_slot) is not sent
// elsewhere. The server holds it until that slot is free and then goes on
// in it from what was read: nothing is read twice, the request is on its
// way at once, and nobody has to ask the server how it is getting on,
// which is what keeps a server from seeing that an asker has gone. A
// server that never comes to see it reads the stopped request to its end,
// and the request that waits then finds all of it read.
//
// So the request that follows a stopped one names the slot the stopped one
// was in, when the session knows it: from the looks it took while it read
// the conversation to the server (reread.go), from the looks taken while
// the stopped request waited for its reply (serverload.go), or from the
// place the conversation was last seen in. It is the one request, and only
// within two minutes of the stop; every other request of the session's
// own is placed by the server, as before. (A sub-agent's requests name a
// slot of the sub-agent's own: subslot.go.) A session whose requests name
// a slot of their own (extraBody) is left as it is.
//
// A rewind in between does not lose it: a person who changes the prompt
// that was being read (Up, then Enter) has the turn stopped and the
// conversation taken back to before it, and the session opened again
// carries the note (carryStop), so that the changed prompt goes on in the
// slot from what was read, up to where it differs.
//
// Nor does a slide (stopCut): the prompt after a stop can take the
// conversation over the point where room is made, and the request it
// sends then holds fewer messages than the stopped one did. That holds
// whether the cut comes before the note or after it: the note is kept
// from the session's events, which go their own way. On a server that
// moves what a slide keeps, the look before the slide takes the slot that
// would be named for the conversation's, whatever the look finds there
// (stoppedSlot, agent.Options.Stopped), and the request after the slide
// names it and asks the server to move (Jae, 31 December 2026, of a chat
// whose short prompt waited more than an hour: the look came two seconds
// before the server let go of the turn he had stopped, found the
// conversation's slot at work, and the server read the whole conversation
// again from the cut).

// stoppedFor is how long after a request of the session's was stopped the
// next one names its slot: a server that has let the slot go by then gives
// it to the next request anyway, as the slot whose conversation begins as
// the request does.
const stoppedFor = 2 * time.Minute

// stopNote is what the session keeps of the last request of its own that
// was stopped, and of the request that is out. It is guarded by its lock.
type stopNote struct {
	mu sync.Mutex
	// server names the model server and model of the request that is
	// out, and msgs how many messages it holds.
	server string
	msgs   int
	// at is when a request was stopped, slot the slot it was in (-1 when
	// the session did not know), in names the server it was on, and held
	// how many messages it held: a request of the same conversation holds
	// as many or more, unless part of the conversation left the view
	// since the request before it (cut).
	at   time.Time
	slot int
	in   string
	held int
	cut  bool
}

// take gives the slot of the stopped request for a request of msgs
// messages to server, or -1, and lets go of the note when the request is
// of the same conversation: it is the one request after the stop. A cut
// is news to the one request after it. It is called with the lock held.
func (n *stopNote) take(server string, msgs int, now time.Time) int {
	slot := -1
	if n.slot >= 0 && n.in == server && (n.cut || msgs >= n.held) {
		if now.Sub(n.at) <= stoppedFor {
			slot = n.slot
		}
		n.slot = -1
	}
	n.cut = false
	return slot
}

// spend is told that the request after a slide went out, which names its
// own slot and asks the server to move: it is the one request after the
// stop and after the cut, whichever slot it names. It is called with the
// lock held.
func (n *stopNote) spend() {
	n.slot, n.cut = -1, false
}

// serverOf names a model's server and the model on it, as the place a
// conversation is held is named (serverPlace.server).
func serverOf(m agent.Model) string {
	return m.Server + " " + m.Info.ID
}

// stopMoment takes the main session's events as they go by: it keeps which
// request is out, and notes the request the person stopped, with the slot
// it was in.
func (l *live) stopMoment(ev any) {
	if e, ok := ev.(agent.Event); ok {
		if m := e.EventMeta(); m != nil && m.Agent != "" {
			return // a sub-agent's
		}
	}
	switch e := ev.(type) {
	case *agent.RequestEvent:
		if e.Purpose != "main" {
			return
		}
		a := l.agentReady.Load()
		if a == nil {
			return
		}
		l.stopped.mu.Lock()
		l.stopped.server, l.stopped.msgs = serverOf(a.Model()), e.Messages
		l.stopped.mu.Unlock()
	case *agent.ReplyEvent:
		if e.Purpose != "main" || e.StopReason != core.StopCancelled {
			return
		}
		// The slot, as the looks at the server during the wait took it,
		// or else as the conversation's place was last known.
		l.load.mu.Lock()
		slot := l.load.slot
		l.load.mu.Unlock()
		l.stopped.mu.Lock()
		server := l.stopped.server
		if slot < 0 {
			r := &l.reread
			r.mu.Lock()
			// (A place that is to be learned again is still the best
			// that is known: the session's own requests leave the
			// conversation in its slot, and change only its count.)
			if p := r.place; p.known && p.server == server {
				slot = p.slot
			}
			r.mu.Unlock()
		}
		l.stopped.at, l.stopped.slot, l.stopped.in, l.stopped.held = l.p.now(), slot, server, l.stopped.msgs
		l.stopped.mu.Unlock()
	}
}

// carryStop gives a session that a rewind opened again the note old kept
// of its last stopped request. The conversation taken back holds fewer
// messages than that request did, so any count will do.
func (l *live) carryStop(old *live) {
	old.stopped.mu.Lock()
	at, slot, in := old.stopped.at, old.stopped.slot, old.stopped.in
	old.stopped.mu.Unlock()
	l.stopped.mu.Lock()
	l.stopped.at, l.stopped.slot, l.stopped.in, l.stopped.held = at, slot, in, 0
	l.stopped.mu.Unlock()
}

// stopCut is told that part of the conversation left the view (a slide,
// or a pop a feature recorded): the request after it holds fewer messages
// than a stopped one did, and is of the same conversation, so any count
// will do, as after a rewind. It is told as the cut is made; the note of
// a stop, kept from the session's events, may come after it.
func (l *live) stopCut() {
	l.stopped.mu.Lock()
	l.stopped.cut = true
	l.stopped.mu.Unlock()
}

// readingSlot is the slot the session's reading of the conversation to
// server is in while it runs (reread.go), or -1: a request of the
// conversation stops it.
func (l *live) readingSlot(server string) int {
	r := &l.reread
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running && r.at >= 0 && r.place.server == server {
		return r.at
	}
	return -1
}

// stoppedSlot gives the slot of m's server that nameSlot would name for
// the request after a slide, or -1, for the look before the slide
// (agent.Options.Stopped): the session's reading of the conversation, or
// else the request the person stopped within stoppedFor. It lets go of
// nothing: the request after the slide does.
func (l *live) stoppedSlot(m agent.Model) int {
	server := serverOf(m)
	if slot := l.readingSlot(server); slot >= 0 {
		return slot
	}
	l.stopped.mu.Lock()
	defer l.stopped.mu.Unlock()
	if n := &l.stopped; n.slot >= 0 && n.in == server && l.p.now().Sub(n.at) <= stoppedFor {
		return n.slot
	}
	return -1
}

// nameSlot has a request that carries the session's conversation name the
// slot of the request the session stopped before it, or is about to stop
// with it (a reading of the conversation that is under way gives way to
// this request). Requests that do not carry the conversation (a title, a
// judge: they bring no tools) are left alone, since naming the
// conversation's slot would have them take its place there.
func (l *live) nameSlot(provider string, req *core.Request) {
	if len(req.Tools) == 0 {
		return
	}
	if _, named := req.Extra["id_slot"]; named {
		if _, moves := req.Extra["n_cache_reuse"]; moves {
			l.stopped.mu.Lock()
			l.stopped.spend()
			l.stopped.mu.Unlock()
		}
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
	if _, ok := m.Provider.(core.LoadReporter); !ok {
		return
	}
	server, why := serverOf(m), ""
	slot := l.readingSlot(server)
	if slot >= 0 {
		why = "the session's reading of the conversation, which gives way to this request, is in it"
	}
	l.stopped.mu.Lock()
	// (The one request after the stop, whichever slot it names.)
	if stopped := l.stopped.take(server, len(req.Messages), l.p.now()); slot < 0 && stopped >= 0 {
		slot, why = stopped, "the request that was stopped before this one was in it"
	}
	l.stopped.mu.Unlock()
	if slot < 0 {
		return
	}
	addExtra(req, "id_slot", slot)
	l.flog.logf("slot", "the request names slot %d: %s", slot, why)
}
