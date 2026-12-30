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
	writing := func(read, written int) core.SlotLoad {
		return core.SlotLoad{Busy: true, Prompt: read + written, Read: read, Written: written}
	}
	idle := slot(false, 0, 0)
	// What one look alone says, a watcher's first.
	oneLook := func(slots []core.SlotLoad, estimate int) string {
		return loadTextSeen(core.ServerLoad{Slots: slots}, estimate, &loadSeen{slot: -1})
	}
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
		{[]core.SlotLoad{slot(true, 6100, 4052), writing(900, 224), idle}, "reading the prompt: 4.1k of about 12k tokens, beside 1 other request"},
		// Two such slots: which is this one's cannot be told.
		{[]core.SlotLoad{slot(true, 6100, 4052), slot(true, 5000, 2952), idle}, "the server is also answering 2 other requests"},
		// No slot idle: this request may be waiting, and the reading slot
		// someone else's.
		{[]core.SlotLoad{slot(true, 6100, 4052)}, "the server is busy with another request; yours waits"},
	} {
		if got := oneLook(c.slots, 12000); got != c.want {
			t.Errorf("one look at %+v = %q, want %q", c.slots, got, c.want)
		}
	}
	// The Mac Studio's slots minutes into reading a long prompt, which
	// were shown as another request. (The server had none of that
	// conversation in memory, and the line says so: readsAnew.)
	studio := []core.SlotLoad{idle, idle, slot(true, 77932, 75884), idle}
	if got, want := oneLook(studio, 215000), "reading the conversation, which the model server did not have in memory: 75.9k of about 215k tokens"; got != want {
		t.Errorf("one look at %+v = %q, want %q", studio, got, want)
	}
	// The Mac Studio's slots, 29 December 2026: this request's prompt read
	// and a thousand tokens of its reply written, none of them sent, beside
	// another session's reply. They were shown as "reading the prompt: 143.9k
	// of 144.9k tokens" for minutes.
	writes := []core.SlotLoad{writing(143900, 1000), idle, idle, idle, writing(61000, 600), idle}
	if got, want := oneLook(writes, 144000), "writing its reply: 1k tokens so far, none received yet, beside 1 other request"; got != want {
		t.Errorf("one look at %+v = %q, want %q", writes, got, want)
	}
	// A short prompt and a long reply: the slot is told by the prompt it
	// read, not by its count with the reply in.
	long := []core.SlotLoad{writing(12000, 5000), idle}
	if got, want := oneLook(long, 12000), "writing its reply: 5k tokens so far, none received yet"; got != want {
		t.Errorf("one look at %+v = %q, want %q", long, got, want)
	}
	if got, want := oneLook([]core.SlotLoad{writing(12000, 1), idle}, 12000), "writing its reply: 1 token so far, none received yet"; got != want {
		t.Errorf("one token written: %q, want %q", got, want)
	}
	// A server that reads a prompt chunk by chunk shows a slot that has
	// read all it counts for the moment between two chunks. A watcher that
	// took the slot for this request's own at an earlier look keeps it
	// while it stays busy, begins no reply and reads no less: AI box 1's
	// slots on 8 December 2026, a second before and at the end of a chunk
	// of a 159K-token prompt, which a look alone shows as another request.
	between := []core.SlotLoad{idle, slot(true, 88895, 88895), idle}
	if got, want := oneLook(between, 162800), "the server is also answering 1 other request"; got != want {
		t.Errorf("one look at %+v = %q, want %q: it cannot tell whose the slot is", between, got, want)
	}
	// (The server had under half of that prompt in memory when the watcher
	// first saw the slot, and the line says so at every look after.)
	const anew = "reading the conversation, which the model server did not have in memory"
	seen := loadSeen{slot: -1}
	for _, c := range []struct {
		slots []core.SlotLoad
		want  string
	}{
		{[]core.SlotLoad{idle, slot(true, 82751, 80703), idle}, anew + ": 80.7k of about 162.8k tokens"},
		{between, anew + ": 88.9k of about 162.8k tokens"},
		{[]core.SlotLoad{idle, slot(true, 90943, 88900), idle}, anew + ": 88.9k of about 162.8k tokens"},
		{[]core.SlotLoad{slot(true, 3000, 3000), slot(true, 90943, 90943), idle}, anew + ": 90.9k of about 162.8k tokens, beside 1 other request"},
		// The slot went on to something that had read less: it is no
		// longer known for this request's, and is not taken for it again.
		{[]core.SlotLoad{idle, slot(true, 4000, 4000), idle}, "the server is also answering 1 other request"},
		{[]core.SlotLoad{idle, slot(true, 6000, 6000), idle}, "the server is also answering 1 other request"},
		// A slot that begins its reply is no reader.
		{[]core.SlotLoad{idle, slot(true, 82751, 80703), idle}, anew + ": 80.7k of about 162.8k tokens"},
		{[]core.SlotLoad{idle, writing(88895, 50), idle}, "the server is also answering 1 other request"},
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
	// A prompt is its conversation and the few words that are new. The
	// line says which of the two the server reads: the screen of 9 December
	// 2026 ("reading the prompt: 56.6k of about 97.6k tokens, about 3 min
	// left", under a prompt of four words, thirteen hours after the server
	// had been started again) as it reads now. What the first look finds is
	// said of the whole reading.
	lost := loadSeen{slot: -1}
	for _, c := range []struct {
		after time.Duration
		slots []core.SlotLoad
		want  string
	}{
		{0, []core.SlotLoad{slot(false, 53, 0), slot(true, 4100, 2052), idle}, anew + ": 2.1k of about 97.6k tokens"},
		{244 * time.Second, []core.SlotLoad{slot(false, 53, 0), slot(true, 58648, 56600), idle}, anew + ": 56.6k of about 97.6k tokens, about 3 min left"},
		{420 * time.Second, []core.SlotLoad{slot(false, 53, 0), slot(true, 97700, 95652), idle}, anew + ": 95.7k of 97.7k tokens, about 10 s left"},
	} {
		lost.now = t0.Add(c.after)
		if got := loadTextSeen(core.ServerLoad{Slots: c.slots}, 97600, &lost); got != c.want {
			t.Errorf("a server that had lost the conversation, %v in: %q, want %q", c.after, got, c.want)
		}
	}
	for _, c := range []struct {
		name     string
		estimate int
		slots    []core.SlotLoad
		want     string
	}{
		{"a server that kept the conversation reads the new words", 97600, []core.SlotLoad{idle, slot(true, 97700, 97300)}, "reading the prompt: 97.3k of 97.7k tokens"},
		{"a turn that brought a long file", 97600, []core.SlotLoad{idle, slot(true, 97700, 70000)}, "reading the prompt: 70k of 97.7k tokens"},
		{"a reading that goes on from where one before it was stopped", 97600, []core.SlotLoad{idle, slot(true, 62048, 60000)}, "reading the prompt: 60k of about 97.6k tokens"},
		{"a short conversation, lost or not", 19000, []core.SlotLoad{idle, slot(true, 4100, 2052)}, "reading the prompt: 2.1k of about 19k tokens"},
	} {
		if got := oneLook(c.slots, c.estimate); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	for n, want := range map[int]string{950: "950", 8100: "8.1k", 12000: "12k", 131072: "131.1k"} {
		if got := kTokens(n); got != want {
			t.Errorf("kTokens(%d) = %q, want %q", n, got, want)
		}
	}
}
