package app

import (
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// What the person is told of a model server's slots while a request of
// about 12k tokens waits.
func TestLoadText(t *testing.T) {
	slot := func(busy bool, prompt, read int) core.SlotLoad {
		return core.SlotLoad{Busy: busy, Prompt: prompt, Read: read}
	}
	// A slot writing its reply, on a server that counts the reply's
	// tokens in with the prompt's.
	replying := func(prompt, read int) core.SlotLoad {
		return core.SlotLoad{Busy: true, Prompt: prompt, Read: read, Replying: true}
	}
	idle := slot(false, 0, 0)
	for _, c := range []struct {
		slots []core.SlotLoad
		want  string
	}{
		{[]core.SlotLoad{idle}, ""},
		{[]core.SlotLoad{slot(true, 12400, 8100)}, "reading the prompt: 8.1k of 12.4k tokens"},
		{[]core.SlotLoad{slot(true, 11000, 5000), idle}, "reading the prompt: 5k of about 12k tokens"},
		{[]core.SlotLoad{slot(true, 12400, 8100), slot(true, 30000, 1000), idle}, "reading the prompt: 8.1k of 12.4k tokens, beside 1 other request"},
		{[]core.SlotLoad{slot(true, 40000, 3000)}, "the server is busy with another request; yours waits"},
		{[]core.SlotLoad{slot(true, 40000, 3000), slot(true, 900, 900), slot(true, 50000, 0)}, "the server's 3 slots are all busy with other requests; yours waits"},
		{[]core.SlotLoad{slot(true, 40000, 3000), idle, idle}, "the server is also answering 1 other request"},
		{[]core.SlotLoad{slot(true, 40000, 3000), slot(true, 900, 900), idle}, "the server is also answering 2 other requests"},
		// A server that counts a prompt only as far as it has read it: the
		// one slot reading a prompt not yet past this one's length, with a
		// slot idle so that this request waits for none, is this one's.
		{[]core.SlotLoad{slot(true, 6100, 4052), idle, idle}, "reading the prompt: 4.1k of about 12k tokens"},
		{[]core.SlotLoad{slot(true, 6100, 4052), replying(1124, 900), idle}, "reading the prompt: 4.1k of about 12k tokens, beside 1 other request"},
		// Two such slots: which is this one's cannot be told.
		{[]core.SlotLoad{slot(true, 6100, 4052), slot(true, 5000, 2952), idle}, "the server is also answering 2 other requests"},
		// No slot idle: this request may be waiting, and the reading slot
		// someone else's.
		{[]core.SlotLoad{slot(true, 6100, 4052)}, "the server is busy with another request; yours waits"},
	} {
		if got := loadText(core.ServerLoad{Slots: c.slots}, 12000); got != c.want {
			t.Errorf("loadText(%+v) = %q, want %q", c.slots, got, c.want)
		}
	}
	// The Mac Studio's slots minutes into reading a long prompt, which
	// were shown as another request.
	studio := []core.SlotLoad{idle, idle, slot(true, 77932, 75884), idle}
	if got, want := loadText(core.ServerLoad{Slots: studio}, 215000), "reading the prompt: 75.9k of about 215k tokens"; got != want {
		t.Errorf("loadText(%+v) = %q, want %q", studio, got, want)
	}
	// A server that reads a prompt chunk by chunk shows a slot that has
	// read all it counts for the moment between two chunks. A watcher that
	// took the slot for this request's own at an earlier look keeps it
	// while it stays busy, begins no reply and reads no less: AI box 1's
	// slots on 8 December 2026, a second before and at the end of a chunk
	// of a 159K-token prompt, which a look alone shows as another request.
	between := []core.SlotLoad{idle, slot(true, 88895, 88895), idle}
	if got, want := loadText(core.ServerLoad{Slots: between}, 162800), "the server is also answering 1 other request"; got != want {
		t.Errorf("one look at %+v = %q, want %q: it cannot tell whose the slot is", between, got, want)
	}
	seen := loadSeen{slot: -1}
	for _, c := range []struct {
		slots []core.SlotLoad
		want  string
	}{
		{[]core.SlotLoad{idle, slot(true, 82751, 80703), idle}, "reading the prompt: 80.7k of about 162.8k tokens"},
		{between, "reading the prompt: 88.9k of about 162.8k tokens"},
		{[]core.SlotLoad{idle, slot(true, 90943, 88900), idle}, "reading the prompt: 88.9k of about 162.8k tokens"},
		{[]core.SlotLoad{slot(true, 3000, 3000), slot(true, 90943, 90943), idle}, "reading the prompt: 90.9k of about 162.8k tokens, beside 1 other request"},
		// The slot went on to something that had read less: it is no
		// longer known for this request's, and is not taken for it again.
		{[]core.SlotLoad{idle, slot(true, 4000, 4000), idle}, "the server is also answering 1 other request"},
		{[]core.SlotLoad{idle, slot(true, 6000, 6000), idle}, "the server is also answering 1 other request"},
		// A slot that begins its reply is no reader.
		{[]core.SlotLoad{idle, slot(true, 82751, 80703), idle}, "reading the prompt: 80.7k of about 162.8k tokens"},
		{[]core.SlotLoad{idle, replying(88895, 88895), idle}, "the server is also answering 1 other request"},
	} {
		if got := loadTextSeen(core.ServerLoad{Slots: c.slots}, 162800, &seen); got != c.want {
			t.Errorf("loadTextSeen(%+v) after the looks before = %q, want %q", c.slots, got, c.want)
		}
	}
	// A watcher that times its looks says how long the reading has left
	// once it has watched it move: 12,000 tokens in 30 seconds leave the
	// 68,000 to come about three minutes.
	timed := loadSeen{slot: -1}
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		after time.Duration
		slots []core.SlotLoad
		want  string
	}{
		{0, []core.SlotLoad{idle, slot(true, 84799, 82751), idle}, "reading the prompt: 82.8k of about 162.8k tokens"},
		{3 * time.Second, []core.SlotLoad{idle, slot(true, 85999, 83951), idle}, "reading the prompt: 84k of about 162.8k tokens"},
		{30 * time.Second, []core.SlotLoad{idle, slot(true, 96799, 94751), idle}, "reading the prompt: 94.8k of about 162.8k tokens, about 3 min left"},
		{150 * time.Second, []core.SlotLoad{idle, slot(true, 144799, 142751), idle}, "reading the prompt: 142.8k of about 162.8k tokens, about 1 min left"},
		{170 * time.Second, []core.SlotLoad{slot(true, 3000, 3000), slot(true, 160799, 158751), idle}, "reading the prompt: 158.8k of about 162.8k tokens, about 10 s left, beside 1 other request"},
	} {
		timed.now = t0.Add(c.after)
		if got := loadTextSeen(core.ServerLoad{Slots: c.slots}, 162800, &timed); got != c.want {
			t.Errorf("a timed look %v in = %q, want %q", c.after, got, c.want)
		}
	}
	for n, want := range map[int]string{950: "950", 8100: "8.1k", 12000: "12k", 131072: "131.1k"} {
		if got := kTokens(n); got != want {
			t.Errorf("kTokens(%d) = %q, want %q", n, got, want)
		}
	}
}
