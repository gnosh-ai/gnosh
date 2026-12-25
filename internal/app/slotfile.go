package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is what a session keeps of its conversation on its model
// server's disk (Jae, 9 December 2026, when told that a session now reads
// its conversation to a server that was started again: "can't restarts not
// require rereading everything?").
//
// They need not. A llama.cpp server that was started with a folder for it
// (--slot-save-path) writes what one of its slots holds to a file, and
// reads a file back into a slot (core.SlotKeeper). What it has read of a
// conversation then outlives it: a server of the build Jae's machines run
// that was started again loaded 13,505 tokens from its disk in 71
// milliseconds, and read the 14 that were new, where it had taken 146
// seconds to read them all (10 December 2026, a small model on a test
// machine). The file is large: by the size their server's log gives for
// its state, about 92 KB a token for the model of 27 billion parameters
// those machines run, nine gigabytes for a conversation of 97,000 tokens.
//
// So a session that rests has its server write the conversation's slot to
// the server's disk, once it has rested for five minutes and the slot
// holds 2,000 tokens more or fewer than the file does: a file of gigabytes
// is not written after every turn. And a session that finds its server
// without the conversation (reread.go) has the server load the file into
// an empty slot before it reads anything: what is read after is what the
// file does not hold.
//
// The file is the server's, in the server's folder, under the session's
// name: gnosh has no way to take it away again, and the folder is its
// owner's to prune. A server that was not started for it says so, and is
// not asked again.

const (
	// slotSaveAfter is how long a session rests before its server is
	// asked to write the conversation's slot to its disk
	// (Options.SlotSaveAfter).
	slotSaveAfter = 5 * time.Minute
	// slotSaveStale is how many tokens the slot must hold more or fewer
	// than at the last save asked for, for another to be asked: a server
	// that loads a file reads what the file lacks in seconds.
	slotSaveStale = 2000
	// slotFileMost is how long a server is given to write a slot or to
	// load one.
	slotFileMost = 3 * time.Minute
)

// keptSlot is what a session knows of the file its model server keeps of
// its conversation. It is guarded by the rereader's lock.
type keptSlot struct {
	// off says the server keeps no slots on its disk: it said so, and is
	// not asked again.
	off bool
	// tried is how many tokens the slot held at the last save that was
	// asked for, answered or not: a server that was asked writes the slot
	// when it is idle, whether or not its asker is still there.
	tried int
	// told says the person was told that the file is kept.
	told bool
}

// saveDue reports whether what the session's slot holds is to be written
// to the server's disk now, and which slot that is and how many tokens it
// holds. It is when the place is known and stands as it was learned,
// nothing is at work on the server, the session has rested for after, and
// the slot holds a conversation's worth (least) that differs by
// slotSaveStale tokens or more from what the last save asked for held.
func (p *serverPlace) saveDue(load core.ServerLoad, tried, least int, now time.Time, after time.Duration) (slot, count int, ok bool) {
	if !p.known || p.learn || p.slot >= len(load.Slots) || now.Sub(p.since) < after {
		return 0, 0, false
	}
	for _, s := range load.Slots {
		if s.Busy {
			return 0, 0, false
		}
	}
	count = load.Slots[p.slot].Prompt
	d := count - tried
	if d < 0 {
		d = -d
	}
	if count != p.count || count < least || d < slotSaveStale {
		return 0, 0, false
	}
	return p.slot, count, true
}

// slotsOn reports whether this session has its model server keep the
// conversation on the server's disk: the saveWhenIdle option is on.
func (l *live) slotsOn() bool {
	return l.cfg != nil && l.cfg.Options.SaveWhenIdle.V
}

// saveAfter is slotSaveAfter, or what the program was given.
func (l *live) saveAfter() time.Duration {
	if d := l.p.o.SlotSaveAfter; d > 0 {
		return d
	}
	return slotSaveAfter
}

// slotName is the name of the file the server keeps of this session's
// conversation: the session's own, so that a session that is opened again
// finds it. "" for a session that has no name of its own.
func (l *live) slotName() string {
	if l.ts == nil {
		return ""
	}
	id := l.ts.ID()
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return ""
		}
	}
	if id == "" {
		return ""
	}
	return "gnosh-" + id + ".slot"
}

// keepSlot has the server write the slot, which holds count tokens of the
// conversation, to its disk. The person is told of the first such file of
// a session, since it is theirs to know that gigabytes are written.
func (l *live) keepSlot(ctx context.Context, k core.SlotKeeper, model string, slot, count int) {
	r := &l.reread
	name := l.slotName()
	if name == "" {
		return
	}
	r.mu.Lock()
	r.kept.tried = count
	r.mu.Unlock()
	sctx, cancel := context.WithTimeout(ctx, slotFileMost)
	defer cancel()
	began := l.p.now()
	f, err := k.SaveSlot(sctx, model, slot, name)
	switch {
	case errors.Is(err, core.ErrNoSlotFiles):
		r.mu.Lock()
		r.kept.off = true
		r.mu.Unlock()
		l.flog.logf("slotfile", "the model server keeps no slots on its disk (it was not started with a folder for them)")
		return
	case err != nil:
		l.flog.logf("slotfile", "the model server did not write slot %d to its disk: %v", slot, err)
		return
	case !near(f.Tokens, count):
		// The slot went to another conversation between the look and
		// the writing: the file is not this conversation's.
		l.flog.logf("slotfile", "slot %d held %s tokens when the server wrote it, not this conversation's %s", slot, kTokens(f.Tokens), kTokens(count))
		return
	}
	took := l.p.now().Sub(began)
	l.flog.logf("slotfile", "the model server wrote slot %d to its disk as %s: %s tokens, %s, in %s", slot, name, kTokens(f.Tokens), diskSize(f.Bytes), rereadSpan(took))
	r.mu.Lock()
	told := r.kept.told
	r.kept.told = true
	r.mu.Unlock()
	if told {
		return
	}
	l.notice(agent.LevelInfo, "slotfile", fmt.Sprintf(
		"While this session rests, the model server keeps what it has read of the conversation on its own disk (%s tokens, %s, written in %s), so that a server that is started again loads it in seconds and does not read it all anew. The file is written again when the conversation has grown. \"saveWhenIdle\": false stops it.",
		kTokens(f.Tokens), diskSize(f.Bytes), rereadSpan(took)))
}

// loadSlot has the server read what it keeps of the conversation on its
// disk into its empty slot free, and returns what the server says it read
// and how long that took; nothing when there is no such file, or none the
// server can use. A server that fails to read a file empties the slot it
// was to read it into, which is why the slot is an empty one.
func (l *live) loadSlot(ctx context.Context, k core.SlotKeeper, model string, free int) (core.SlotFile, time.Duration) {
	name := l.slotName()
	if k == nil || free < 0 || name == "" {
		return core.SlotFile{}, 0
	}
	lctx, cancel := context.WithTimeout(ctx, slotFileMost)
	defer cancel()
	began := l.p.now()
	f, err := k.LoadSlot(lctx, model, free, name)
	switch {
	case errors.Is(err, core.ErrNoSlotFiles):
		l.reread.mu.Lock()
		l.reread.kept.off = true
		l.reread.mu.Unlock()
		l.flog.logf("slotfile", "the model server keeps no slots on its disk (it was not started with a folder for them)")
		return core.SlotFile{}, 0
	case err != nil:
		l.flog.logf("slotfile", "the model server has no file of this conversation that it can load (%v)", err)
		return core.SlotFile{}, 0
	}
	took := l.p.now().Sub(began)
	l.flog.logf("slotfile", "the model server loaded %s into slot %d: %s tokens, %s, in %s", name, free, kTokens(f.Tokens), diskSize(f.Bytes), rereadSpan(took))
	// The file holds that much: it is written again when the slot has
	// come to hold slotSaveStale tokens more or fewer.
	l.reread.mu.Lock()
	l.reread.kept.tried = f.Tokens
	l.reread.mu.Unlock()
	return f, took
}

// diskSize writes a number of bytes shortly: 44 bytes, 158 MB, 8.8 GB.
func diskSize(n int64) string {
	switch {
	case n < 1<<20:
		return strconv.FormatInt(n, 10) + " bytes"
	case n < 1<<30-1<<19: // (What would round to 1024 MB is 1.0 GB.)
		return strconv.FormatInt((n+1<<19)>>20, 10) + " MB"
	}
	return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) + " GB"
}
