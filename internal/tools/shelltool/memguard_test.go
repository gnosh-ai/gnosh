package shelltool

import (
	"reflect"
	"strings"
	"testing"
)

// A bound is nearly reached when less than its reserve is left: a
// sixteenth of it, and at least 256 MiB or an eighth of it, whichever is
// less. Of several, the lowest is the one: the nearest to the programs.
func TestMemoryGuardFindsTheBoundNearlyReached(t *testing.T) {
	const mib, gib = int64(1) << 20, int64(1) << 30
	for _, c := range []struct {
		limit, reserve int64
	}{
		{160 * mib, 20 * mib},     // an eighth
		{gib, 128 * mib},          // an eighth
		{4 * gib, 256 * mib},      // 256 MiB
		{18 * gib, 18 * gib / 16}, // a sixteenth: box 1's soft limit, 1.125 GiB
		{128 * gib, 8 * gib},      // a sixteenth
	} {
		if got := (memBound{limit: c.limit}).reserve(); got != c.reserve {
			t.Errorf("the reserve of %s is %s, want %s", byteSize(c.limit), byteSize(got), byteSize(c.reserve))
		}
	}

	machine := memBound{limit: 128 * gib, used: 70 * gib}
	group := memBound{limit: 18 * gib, used: 17 * gib, group: true} // 1 GiB left, under 1.125
	if b, ok := nearlyFull([]memBound{machine, group}); !ok || b != group {
		t.Errorf("nearlyFull = %+v, %v; want the group's bound", b, ok)
	}
	group.used = 16 * gib // 2 GiB left
	if b, ok := nearlyFull([]memBound{machine, group}); ok {
		t.Errorf("nearlyFull = %+v with 2 GiB left of 18 and 58 of 128; want none", b)
	}
	machine.used = 125 * gib
	group.used = 17*gib + 512*mib
	if b, ok := nearlyFull([]memBound{machine, group}); !ok || b != group {
		t.Errorf("nearlyFull = %+v, %v with both nearly reached; want the lower, the group's", b, ok)
	}
	if b, ok := nearlyFull([]memBound{{limit: 0, used: 5}}); ok {
		t.Errorf("a bound of nothing was nearly reached: %+v", b)
	}
}

// What the model is told of a stop says what the command held, how much of
// it in swap when that is much, and the bound: a control group's limit or
// the machine's memory.
func TestMemoryGuardSaysWhy(t *testing.T) {
	const gib = int64(1) << 30
	for _, c := range []struct {
		s    *guardStop
		want string
	}{
		{&guardStop{held: 17*gib + gib/5, swap: gib / 100, bound: memBound{limit: 18 * gib, group: true}}, "it held 17.2 GiB when memory ran low under a limit of 18 GiB"},
		{&guardStop{held: 26*gib + gib/2, swap: 8 * gib, bound: memBound{limit: 18 * gib, group: true}}, "it held 26.5 GiB, 8 GiB of it in swap, when memory ran low under a limit of 18 GiB"},
		{&guardStop{held: 120 * gib, bound: memBound{limit: 128 * gib}}, "it held 120 GiB when the machine's 128 GiB ran low"},
	} {
		if got := c.s.why(); got != c.want {
			t.Errorf("why = %q\nwant %q", got, c.want)
		}
	}
	var none *guardStop
	if got := none.why(); got != "memory or the disk ran low" {
		t.Errorf("why of nothing = %q", got)
	}
	if strings.Contains(memAdvice, "\n") {
		t.Errorf("the advice spans lines: %q", memAdvice)
	}
}

// The room the model is told of is what is left under the bound that
// leaves the least, less the reserve the guard keeps.
func TestMemoryRoomIsTheLeast(t *testing.T) {
	const gib = int64(1) << 30
	r, ok := roomOf([]memBound{{limit: 128 * gib, used: 60 * gib}, {limit: 18 * gib, used: 2 * gib, group: true}})
	if want := (Room{Free: 16*gib - 18*gib/16, Limit: 18 * gib, Group: true}); !ok || r != want {
		t.Errorf("roomOf = %+v, %v; want %+v", r, ok, want)
	}
	r, ok = roomOf([]memBound{{limit: 8 * gib, used: 8 * gib}})
	if !ok || r.Free != 0 || r.Limit != 8*gib || r.Group {
		t.Errorf("roomOf a full machine = %+v, %v; want nothing free of 8 GiB", r, ok)
	}
	if _, ok := roomOf(nil); ok {
		t.Errorf("roomOf nothing said there was room")
	}
}

// A stop's record goes over a handover and comes back the same, and a
// handover spells its reason so that the gnosh taking over reads it.
func TestMemoryStopGoesOverAHandover(t *testing.T) {
	s := &guardStop{held: 3 << 30, swap: 1 << 30, bound: memBound{limit: 4 << 30, used: 4<<30 - 1, group: true}}
	if back := stopOf(handStopOf(s)); back == nil || !reflect.DeepEqual(*back, *s) {
		t.Errorf("a stop came back from its record as %+v, want %+v", back, s)
	}
	if stopOf(handStopOf(nil)) != nil {
		t.Errorf("no stop came back as one")
	}
	if got := reasonOf(ReasonMemory); got != endMemory {
		t.Errorf("reasonOf(%q) = %v, want endMemory", ReasonMemory, got)
	}
	if got := reasonOf(ReasonOutputLimit); got != endOutputLimit {
		t.Errorf("reasonOf(%q) = %v, want endOutputLimit", ReasonOutputLimit, got)
	}
}

// What is stopped: the heaviest, when gnosh's sessions together hold a
// quarter of the nearly full bound or more and it holds at least the
// bound's reserve. Several middling commands together count.
func TestMemoryGuardPicksItsVictim(t *testing.T) {
	const gib = int64(1) << 30
	b := memBound{limit: 18 * gib, used: 17 * gib, group: true} // quarter 4.5 GiB, reserve 1.125 GiB
	weights := func(held ...int64) []weighed {
		var ws []weighed
		for i, h := range held {
			ws = append(ws, weighed{sid: 100 + i, held: h})
		}
		return ws
	}
	for _, c := range []struct {
		name string
		held []int64
		want int // the index stopped, or -1
	}{
		{"one job holds it all", []int64{gib / 10, 18 * gib}, 1},
		{"four middling jobs together", []int64{4*gib + gib/5, 4*gib + gib/5, 4*gib + gib/4, 4*gib + gib/5}, 2},
		{"gnosh's commands hold little: not gnosh's to fix", []int64{gib, 2 * gib}, -1},
		{"many small ones: none worth stopping", []int64{gib, gib, gib, gib, gib}, -1},
		{"nothing at all", nil, -1},
	} {
		i, ok := victim(weights(c.held...), b)
		if got := map[bool]int{true: i, false: -1}[ok]; got != c.want {
			t.Errorf("%s: stopped %d, want %d", c.name, got, c.want)
		}
	}
}
