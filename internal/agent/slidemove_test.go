package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// A server that moves what a slide keeps (Model.CacheReuse,
// spec/DECISIONS.md item 481): the request after a slide, and only it,
// names the slot the conversation is in and asks the server to move, the
// slot of a request the person stopped a moment ago though it is still at
// work (item 523); one slide goes before each request while it fits; every
// request of the session tells the chat template the day the session
// began; and a sub-agent asks none of it.

// slotModel is a fake model whose server says what its slots hold, as
// llama.cpp's /slots does, or fails to say it (fail).
type slotModel struct {
	*fakeModel
	slots func() []core.SlotLoad
	fail  error
	looks atomic.Int64
}

func (s *slotModel) Load(context.Context, string) (core.ServerLoad, error) {
	s.looks.Add(1)
	if s.fail != nil {
		return core.ServerLoad{}, s.fail
	}
	return core.ServerLoad{Slots: s.slots()}, nil
}

// lastHeld is what the honest model's server holds after the last request
// it was sent: the request, by its own count, and a short reply.
func lastHeld(f *fakeModel) int {
	reqs := f.requests()
	if len(reqs) == 0 {
		return 0
	}
	return f.realTokens(reqs[len(reqs)-1]) + 20
}

// sizedFiles is a Read whose first file is small and the rest are about n
// tokens each: the oldest round, which a slide takes first, frees little.
func sizedFiles(small, n int) *lookTool {
	return look("Read", func(_ context.Context, call core.ToolCall, _ *core.ToolEnv) (core.ToolResult, error) {
		size := n
		if strings.Contains(string(call.Input), "/file1.go") {
			size = small
		}
		return core.TextResult(string(call.Input) + "\n" + strings.Repeat("abcdefghi\n", size*3/10)), nil
	})
}

func TestRequestAfterASlideAsksTheServerToMove(t *testing.T) {
	const day = "2026-12-20"
	for _, c := range []struct {
		name    string
		slots   func(held int) []core.SlotLoad
		fails   bool  // the server does not answer the look
		only    []int // the provider's own slots (Model.Slots)
		stopped int   // the slot the session's own work gives way in (Options.Stopped), or -1 for none
		slot    int   // what the request after each slide names, or -1
	}{
		{name: "one slot holds the conversation", slots: func(n int) []core.SlotLoad { return []core.SlotLoad{{Prompt: 30}, {Prompt: n}, {}} }, stopped: -1, slot: 1},
		{name: "no slot does", slots: func(int) []core.SlotLoad { return []core.SlotLoad{{Prompt: 30}, {}} }, stopped: -1, slot: -1},
		{name: "two might", slots: func(n int) []core.SlotLoad { return []core.SlotLoad{{Prompt: n}, {Prompt: n + 100}} }, stopped: -1, slot: -1},
		{name: "the one that does is at work", slots: func(n int) []core.SlotLoad { return []core.SlotLoad{{Busy: true, Prompt: n}, {}} }, stopped: -1, slot: -1},
		{name: "the server does not answer", fails: true, stopped: -1, slot: -1},
		// The slot of a request the person stopped is the conversation's,
		// whatever the look finds there: at work still, counting what that
		// request read and wrote, or no answer at all.
		{name: "the one that does is at work on the request the person stopped", slots: func(n int) []core.SlotLoad { return []core.SlotLoad{{Busy: true, Prompt: n}, {}} }, stopped: 0, slot: 0},
		{name: "two might, one of them the stopped request's", slots: func(n int) []core.SlotLoad { return []core.SlotLoad{{Prompt: n}, {Prompt: n + 100}} }, stopped: 1, slot: 1},
		{name: "the stopped request's slot counts what it wrote", slots: func(n int) []core.SlotLoad { return []core.SlotLoad{{Busy: true, Prompt: 2 * n, Written: n}, {}} }, stopped: 0, slot: 0},
		{name: "the server does not answer for the stopped request", fails: true, stopped: 1, slot: 1},
		{name: "the stopped request's slot is not the server's", slots: func(n int) []core.SlotLoad { return []core.SlotLoad{{Prompt: n}} }, stopped: 3, slot: 0},
		{name: "the stopped request's slot is not the provider's", slots: func(n int) []core.SlotLoad { return []core.SlotLoad{{Busy: true, Prompt: n}, {Prompt: n}} }, only: []int{1}, stopped: 0, slot: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := &slideLog{memLog: newMemLog()}
			j := &job{want: 14}
			own := map[string]any{"enable_thinking": false}
			var sm *slotModel
			r := newRig(t, func(o *Options) {
				o.Log = log
				o.Model.Info.ContextWindow = 8000
				o.Model.CacheReuse = true
				o.Model.Extra = map[string]any{templateArgs: own}
				o.Day = func() string { return day }
				o.Model.Slots = c.only
				if c.stopped >= 0 {
					o.Stopped = func(Model) int { return c.stopped }
				}
				o.Tools = []core.Tool{fileTool(1200)}
				sm = &slotModel{fakeModel: o.Model.Provider.(*fakeModel)}
				o.Model.Provider = sm
			})
			if c.fails {
				sm.fail = context.DeadlineExceeded
			} else {
				sm.slots = func() []core.SlotLoad { return c.slots(lastHeld(r.model)) }
			}
			r.model.honest = true
			r.model.answer(j.respond)

			if res := r.run("read fourteen files"); res.Reason != EndCompleted || res.Text != "done" {
				t.Fatalf("result = %+v", res)
			}
			rooms := eventsOf[*RoomEvent](r.rec)
			if len(rooms) < 2 || j.summaryCount() != 0 {
				t.Fatalf("%d slides and %d summaries; the test wants slides alone", len(rooms), j.summaryCount())
			}
			if n := sm.looks.Load(); n < int64(len(rooms)) {
				t.Errorf("the server's slots were looked at %d times for %d slides", n, len(rooms))
			}
			reqs := r.model.requests()
			n, after := 0, false
			for _, ev := range r.rec.all() {
				switch e := ev.(type) {
				case *RoomEvent:
					if after {
						t.Errorf("a second slide came before the request after the first")
					}
					after = true
					// (Why says why none, and how the stopped request's
					// slot was taken unchecked.)
					if !e.Looked || e.Slot != c.slot || (e.Why != "") != (c.slot < 0 || c.slot == c.stopped) {
						t.Errorf("the slide's look: looked %v, slot %d (%q); want slot %d", e.Looked, e.Slot, e.Why, c.slot)
					}
				case *RequestEvent:
					req := reqs[n]
					n++
					want := after && c.slot >= 0
					_, asks := req.Extra[reuseField]
					_, named := req.Extra[slotField]
					if asks != want || named != want {
						t.Errorf("request %d (after a slide: %v) asks the server to move: %v, names a slot: %v", n, after, asks, named)
					}
					if want && (req.Extra[reuseField] != reuseChunk || req.Extra[slotField] != c.slot) {
						t.Errorf("request %d asks %v of slot %v, want %d of slot %d", n, req.Extra[reuseField], req.Extra[slotField], reuseChunk, c.slot)
					}
					args, _ := req.Extra[templateArgs].(map[string]any)
					if args[currentDate] != day || args["enable_thinking"] != false || len(args) != 2 {
						t.Errorf("request %d tells the chat template %v, want the day beside the model's own arguments", n, args)
					}
					after = false
				}
			}
			if n != len(reqs) {
				t.Errorf("%d requests and %d request events", len(reqs), n)
			}
			told := 0
			for _, rep := range eventsOf[*ReplyEvent](r.rec) {
				if rep.AfterSlide {
					told++
					if rep.Slot != c.slot {
						t.Errorf("the reply after a slide says slot %d, want %d", rep.Slot, c.slot)
					}
				}
			}
			if told != len(rooms) {
				t.Errorf("%d replies say they came after a slide, and there were %d slides", told, len(rooms))
			}
			if len(own) != 1 {
				t.Errorf("the model's own template arguments were changed: %v", own)
			}
			r.checkLog()
		})
	}
}

// On such a server the request goes out after one slide, while it fits,
// though the slide took less than was over the point; the next request
// slides again. Elsewhere the loop slides until the conversation is under
// the point.
func TestOneSlideBeforeEachRequest(t *testing.T) {
	most := map[bool]int{}
	for _, moves := range []bool{false, true} {
		t.Run(fmt.Sprint("moves ", moves), func(t *testing.T) {
			log := &slideLog{memLog: newMemLog(), least: true}
			j := &job{want: 30}
			var sm *slotModel
			r := newRig(t, func(o *Options) {
				o.Log = log
				o.Model.Info.ContextWindow = 40000
				o.Model.CacheReuse = moves
				o.Tools = []core.Tool{sizedFiles(20, 1500)}
				sm = &slotModel{fakeModel: o.Model.Provider.(*fakeModel)}
				o.Model.Provider = sm
			})
			sm.slots = func() []core.SlotLoad { return []core.SlotLoad{{Prompt: lastHeld(r.model)}} }
			r.model.honest = true
			r.model.answer(j.respond)
			if res := r.run("read thirty files"); res.Reason != EndCompleted || res.Text != "done" {
				t.Fatalf("result = %+v", res)
			}
			run := 0
			for _, ev := range r.rec.all() {
				switch ev.(type) {
				case *RoomEvent:
					run++
					most[moves] = max(most[moves], run)
				case *RequestEvent:
					run = 0
				}
			}
			if j.summaryCount() != 0 {
				t.Errorf("%d summaries were made", j.summaryCount())
			}
			if looks := sm.looks.Load(); moves != (looks > 0) {
				t.Errorf("the server's slots were looked at %d times", looks)
			}
			r.checkLog()
		})
	}
	if most[true] != 1 || most[false] < 2 {
		t.Errorf("slides before one request: at most %d where the server moves, %d where it does not; want 1, and 2 or more", most[true], most[false])
	}
}

// A sub-agent's requests ask no server to move and tell no template a
// date, whatever its model: that is the session's own. The session's own
// requests tell the day.
func TestSubAgentAsksNoServerToMove(t *testing.T) {
	const day = "2026-12-20"
	var logs []*memLog
	var sub *slideLog
	var sm *slotModel
	j := &job{want: 14}
	r := newRig(t, func(o *Options) {
		o.Model.Info.ContextWindow = 8000
		o.Model.CacheReuse = true
		o.Day = func() string { return day }
		o.System = []string{"the parent's instructions"}
		o.Tools = []core.Tool{agentTool(&logs, func(s *SubOptions) {
			sub = &slideLog{memLog: newMemLog()}
			s.Log = sub
			s.System = []string{"the sub-agent's instructions"}
			s.Tools = []core.Tool{fileTool(1200)}
		})}
		sm = &slotModel{fakeModel: o.Model.Provider.(*fakeModel)}
		o.Model.Provider = sm
	})
	sm.slots = func() []core.SlotLoad { return []core.SlotLoad{{Prompt: lastHeld(r.model)}} }
	r.model.honest = true
	r.model.answer(func(req *core.Request, n int) step {
		if slices.Contains(req.System, "the sub-agent's instructions") {
			return j.respond(req, n)
		}
		if results, _ := toolResults(req); results["ag1"] != "" {
			return say("all read")
		}
		return use(tc("ag1", "Agent", `{"prompt":"read fourteen files"}`))
	})
	if res := r.run("have them read"); res.Reason != EndCompleted || res.Text != "all read" {
		t.Fatalf("result = %+v", res)
	}
	if sub == nil || len(sub.asked) == 0 {
		t.Fatal("the sub-agent never slid; the test wants it to")
	}
	parents := 0
	for i, req := range r.model.requests() {
		args, _ := req.Extra[templateArgs].(map[string]any)
		_, asks := req.Extra[reuseField]
		_, named := req.Extra[slotField]
		if slices.Contains(req.System, "the sub-agent's instructions") {
			if asks || named || args != nil {
				t.Errorf("the sub-agent's request %d carries %v", i, req.Extra)
			}
			continue
		}
		parents++
		if asks || named || args[currentDate] != day {
			t.Errorf("the session's request %d carries %v, want the day alone", i, req.Extra)
		}
	}
	if parents != 2 {
		t.Errorf("the session made %d requests, want 2", parents)
	}
	if n := sm.looks.Load(); n != 0 {
		t.Errorf("the server's slots were looked at %d times, by a sub-agent", n)
	}
}

// With the setting off a request carries nothing more; with it on it
// carries the day, and a date the model's own fields give stands.
func TestTheDayGoesWithTheSetting(t *testing.T) {
	for _, c := range []struct {
		name  string
		moves bool
		extra map[string]any
		want  any // the request's current_date; nil for none
	}{
		{"off", false, nil, nil},
		{"on", true, nil, "2026-12-20"},
		{"on, with a date of the model's own", true, map[string]any{templateArgs: map[string]any{currentDate: ""}}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, func(o *Options) {
				o.Model.CacheReuse = c.moves
				o.Model.Extra = c.extra
				o.Day = func() string { return "2026-12-20" }
			})
			r.model.push(say("hi"))
			r.run("hi")
			req := r.model.requests()[0]
			args, _ := req.Extra[templateArgs].(map[string]any)
			if args[currentDate] != c.want {
				t.Errorf("the request tells the template %v, want the date %v", args, c.want)
			}
			if !c.moves && len(req.Extra) != 0 {
				t.Errorf("with the setting off the request carries %v", req.Extra)
			}
		})
	}
}
