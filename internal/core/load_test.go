package core

import "testing"

// The slot that holds a conversation is the one slot at rest whose count
// is near the conversation's; with none, or two, no slot is sure.
func TestHolding(t *testing.T) {
	held := func(n int) SlotLoad { return SlotLoad{Prompt: n} }
	busy := func(n int) SlotLoad { return SlotLoad{Busy: true, Prompt: n} }
	for _, c := range []struct {
		name  string
		slots []SlotLoad
		n     int
		want  int
	}{
		{"one slot near it", []SlotLoad{held(53), held(98100), {}}, 97600, 1},
		{"a server that counts a little otherwise", []SlotLoad{held(80000), {}}, 97600, 0},
		{"none near it", []SlotLoad{held(53), held(30000), {}}, 97600, -1},
		{"two near it", []SlotLoad{held(96000), held(101000), {}}, 97600, -1},
		{"the one near it is at work", []SlotLoad{busy(98100), {}}, 97600, -1},
		{"a busy one near it beside the one at rest", []SlotLoad{busy(97000), held(98100)}, 97600, 1},
		{"a short conversation, by 500 tokens", []SlotLoad{held(1400), held(3000)}, 1000, 0},
		{"no slots", nil, 1000, -1},
	} {
		if got := (ServerLoad{Slots: c.slots}).Holding(c.n); got != c.want {
			t.Errorf("%s: Holding(%d) = %d, want %d", c.name, c.n, got, c.want)
		}
	}
	// A session given a slot of its own (extraBody's id_slot) is in it, or
	// in none: another slot near its count holds another's conversation.
	two := ServerLoad{Slots: []SlotLoad{held(96000), held(101000), {}}}
	if got := two.Holding(97600, 0); got != 0 {
		t.Errorf("among slot 0 alone, Holding = %d, want 0", got)
	}
	if got := (ServerLoad{Slots: []SlotLoad{held(30000), held(101000)}}).Holding(97600, 0); got != -1 {
		t.Errorf("with slot 0 holding something else, Holding = %d, want -1", got)
	}
	if Slack(1000) != 500 || Slack(100000) != 25000 || !Near(125000, 100000) || Near(125001, 100000) {
		t.Errorf("the slack is not a quarter, and 500 at least")
	}
}
