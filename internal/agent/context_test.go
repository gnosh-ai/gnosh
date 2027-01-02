package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// job is a model that reads files one round at a time and then says it is
// done. Asked for a summary, it writes one.
type job struct {
	mu        sync.Mutex
	reads     int // how many files it has asked for
	want      int // how many it reads before it is done
	summaries []*core.Request
	summary   func(n int, req *core.Request) step
	next      int
}

func isSummaryAsk(req *core.Request) bool {
	return strings.Contains(lastUserText(req), "Write a summary of it")
}

func (j *job) respond(req *core.Request, _ int) step {
	j.mu.Lock()
	defer j.mu.Unlock()
	if isSummaryAsk(req) {
		j.summaries = append(j.summaries, req)
		if j.summary != nil {
			return j.summary(len(j.summaries), req)
		}
		return say(fmt.Sprintf("SUMMARY %d: the user asked to read files; %d are read.", len(j.summaries), j.reads))
	}
	if j.reads >= j.want {
		return say("done")
	}
	j.reads++
	j.next++
	return use(tc(fmt.Sprintf("r%d", j.next), "Read", fmt.Sprintf(`{"file_path":"/src/file%d.go"}`, j.next)))
}

func (j *job) summaryCount() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.summaries)
}

// fileTool returns a file of about n tokens by the loop's own estimate.
func fileTool(n int) *lookTool {
	return look("Read", func(_ context.Context, call core.ToolCall, _ *core.ToolEnv) (core.ToolResult, error) {
		return core.TextResult(string(call.Input) + "\n" + strings.Repeat("abcdefghi\n", n*3/10)), nil
	})
}

func TestLimits(t *testing.T) {
	cases := []struct {
		window, point, room int
	}{
		{262144, 242144, 10000},
		{131072, 104858, 13107},
		{32768, 26214, 3276},
		{24576, 19661, 2457},
		{4000, 3200, 400},
	}
	for _, c := range cases {
		if got := defaultPoint(c.window); got != c.point {
			t.Errorf("the point for a window of %d = %d, want %d", c.window, got, c.point)
		}
		if got := summaryRoom(c.window); got != c.room {
			t.Errorf("the summary's room for a window of %d = %d, want %d", c.window, got, c.room)
		}
	}
	a := &Agent{}
	m := Model{Provider: &fakeModel{name: "fake"}, Info: core.ModelInfo{ID: "m"}}
	l := a.limits(setup{model: m})
	if l.window != 32768 || l.known || l.point != 26214 || l.hard <= l.point || l.hard >= l.window {
		t.Errorf("limits for an unknown window = %+v", l)
	}
	m.Info.ContextWindow = 262144
	if l := a.limits(setup{model: m, compactAt: 150000}); l.point != 150000 || !l.known {
		t.Errorf("an earlier point was not taken: %+v", l)
	}
	if l := a.limits(setup{model: m, compactAt: 260000}); l.point != 242144 {
		t.Errorf("a later point was taken: %+v", l)
	}
}

// A model whose window nobody could learn is treated as a small one, and
// the person is told. The conversation is kept under it.
func TestUnknownWindowIsSmall(t *testing.T) {
	log := &slideLog{memLog: newMemLog()}
	j := &job{want: 40}
	r := newRig(t, func(o *Options) {
		o.Model.Info.ContextWindow = 0
		o.Log = log
		o.Tools = []core.Tool{fileTool(1500)}
	})
	r.model.honest = true
	r.model.window = UnknownWindow
	r.model.answer(j.respond)

	res := r.run("read forty files")
	if res.Reason != EndCompleted {
		t.Fatalf("result = %+v", res)
	}
	c := r.a.Context()
	if c.Window != 32768 || c.Known || c.Point != 26214 {
		t.Errorf("context = %+v", c)
	}
	warn := notices(r.rec, LevelWarning)
	if len(warn) != 1 || !strings.Contains(warn[0], "could not learn the context window") || !strings.Contains(warn[0], "32,768") {
		t.Errorf("warnings = %v", warn)
	}
	if r.model.refused != 0 {
		t.Errorf("%d requests were longer than the window", r.model.refused)
	}
	if r.model.longest > 26214+1600 {
		t.Errorf("the longest request was %d tokens", r.model.longest)
	}
	if len(log.asked) == 0 || j.summaryCount() != 0 {
		t.Errorf("room was asked for %d times and %d summaries were made", len(log.asked), j.summaryCount())
	}
	r.checkLog()
}

// What the log's owner gives back after a slide (Room.Later) is asked once
// the loop has let go of its log, and stored after the slide's line, as
// part of what tells the model of the slide (spec/DECISIONS.md item 526).
func TestTheRoomGivesBackOnceTheLogIsLetGo(t *testing.T) {
	log := &slideLog{memLog: newMemLog()}
	j := &job{want: 40}
	r := newRig(t, func(o *Options) {
		o.Model.Info.ContextWindow = 0
		o.Log = log
		o.Tools = []core.Tool{fileTool(1500)}
	})
	var mu sync.Mutex
	asked, held := 0, 0
	log.later = func(context.Context) []Part {
		mu.Lock()
		defer mu.Unlock()
		asked++
		if !r.a.logMu.TryLock() {
			held++
		} else {
			r.a.logMu.Unlock()
		}
		return []Part{{Source: "mem:plan", Text: "your plan so far"}}
	}
	r.model.honest = true
	r.model.window = UnknownWindow
	r.model.answer(j.respond)
	if res := r.run("read forty files"); res.Reason != EndCompleted {
		t.Fatalf("result = %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if asked == 0 || held != 0 {
		t.Fatalf("Later was asked %d times, %d of them with the log held", asked, held)
	}
	given := 0
	log.mu.Lock()
	for _, e := range log.entries {
		if e.Kind == EntryNote && len(e.Blocks) > 0 && e.Blocks[0].Text == "your plan so far" {
			given++
			if e.Source != "room" {
				t.Errorf("what Later gave is stored under %q, not as what tells of the slide", e.Source)
			}
		}
	}
	log.mu.Unlock()
	if given != asked {
		t.Errorf("Later gave %d times and %d notes were stored", asked, given)
	}
	r.checkLog()
}

// When the provider refuses a request as too long, the same request is
// never sent again: the log is asked for room, and what goes out next is
// shorter.
func TestContextTooLongAsksForRoom(t *testing.T) {
	log := &slideLog{memLog: newMemLog()}
	j := &job{want: 12}
	r := newRig(t, func(o *Options) {
		o.Log = log // the loop believes in a window of 100,000
		o.Tools = []core.Tool{fileTool(600)}
	})
	r.model.honest = true
	r.model.window = 3000 // the server's slot is far smaller
	r.model.answer(j.respond)

	res := r.run("read twelve files")
	if res.Reason != EndCompleted || res.Text != "done" {
		t.Fatalf("result = %+v", res)
	}
	if r.model.refused != 1 {
		t.Errorf("%d requests were refused, want exactly the first surprise", r.model.refused)
	}
	reqs := r.model.requests()
	for i, req := range reqs {
		if n := r.model.realTokens(req); n > 3000 {
			if i+1 >= len(reqs) {
				t.Fatal("the refused request was the last")
			}
			if next := r.model.realTokens(reqs[i+1]); next >= n {
				t.Errorf("after a refusal of %d tokens the next request was %d tokens", n, next)
			}
			if !strings.Contains(lastUserText(reqs[i+1]), "<slid>") {
				t.Errorf("the model was not told that the start of the conversation left its context")
			}
		}
	}
	if c := r.a.Context(); c.Window >= 3200 || c.Window < 2000 || !c.Known {
		t.Errorf("the window the loop now believes in = %+v", c)
	}
	warn := notices(r.rec, LevelWarning)
	if len(warn) != 1 || !strings.Contains(warn[0], "refused a request of about") || !strings.Contains(warn[0], "too long for its context") {
		t.Errorf("warnings = %v", warn)
	}
	if len(log.asked) == 0 {
		t.Fatal("the log was never asked for room")
	}
	prompt := r.log.of(EntryPrompt)[0]
	for _, ask := range log.asked {
		if ask.Protect != prompt.ID || ask.Need <= 0 || ask.Estimate == nil {
			t.Errorf("the log was asked %+v", ask)
		}
	}
	if len(eventsOf[*RoomEvent](r.rec)) == 0 || len(eventsOf[*ContextEvent](r.rec)) == 0 {
		t.Error("the consumer of events was not told")
	}
	if j.summaryCount() != 0 {
		t.Errorf("%d summaries were made though the log had room to give", j.summaryCount())
	}
	r.checkLog()
}

// With no count of the provider's to go by, a refusal means the loop's
// estimate was too low, not that the window is smaller than it was told.
func TestRefusalWithoutACountBlamesTheEstimate(t *testing.T) {
	log := &slideLog{memLog: newMemLog()}
	// A resumed session: a long conversation is already in the log.
	entries := []Entry{{Kind: EntryPrompt, ID: "p0", Blocks: []core.Block{core.Text("read the files")}}}
	for i := 0; i < 20; i++ {
		id := fmt.Sprintf("old%d", i)
		entries = append(entries,
			Entry{Kind: EntryAssistant, ID: "a" + id, StopReason: core.StopToolUse,
				Message: core.Message{Role: core.RoleAssistant, Blocks: []core.Block{core.ToolUse(id, "Read", json.RawMessage(`{}`))}}},
			Entry{Kind: EntryResult, ID: "r" + id, ToolUseID: id, ToolName: "Read", Result: core.TextResult(strings.Repeat("0123456789", 300))},
		)
	}
	entries = append(entries,
		Entry{Kind: EntryAssistant, ID: "alast", StopReason: core.StopEndTurn, Message: core.AssistantText("all read")},
		Entry{Kind: EntryTurn, ID: "t0", Reason: EndCompleted},
	)
	log.Append(context.Background(), entries...)

	r := newRig(t, func(o *Options) {
		o.Log = log
		o.Model.Info.ContextWindow = 30000
	})
	r.model.honest = true
	r.model.dense = 1.6 // the server counts 1.6 tokens where the loop guesses one
	r.model.window = 30000
	r.model.push(say("here is what they hold"))

	res := r.run("what do they hold?")
	if res.Reason != EndCompleted {
		t.Fatalf("result = %+v", res)
	}
	if r.model.refused != 1 {
		t.Errorf("%d refusals", r.model.refused)
	}
	if c := r.a.Context(); c.Window != 30000 {
		t.Errorf("the loop gave up the window it was told: %+v", c)
	}
	warn := notices(r.rec, LevelWarning)
	if len(warn) != 1 || !strings.Contains(warn[0], "estimates were too low") {
		t.Errorf("warnings = %v", warn)
	}
	if len(log.asked) == 0 {
		t.Error("no room was asked for")
	}
	r.checkLog()
}

// At small windows, with a fixed prompt as large as the real one and a
// server that counts more tokens than the loop guesses, a long task never
// produces a request over the window.
func TestSmallWindowsHold(t *testing.T) {
	for _, window := range []int{24576, 32768} {
		t.Run(fmt.Sprint(window), func(t *testing.T) {
			log := &slideLog{memLog: newMemLog()}
			j := &job{want: 80}
			r := newRig(t, func(o *Options) {
				o.Log = log
				o.Model.Info.ContextWindow = window
				// About 10,700 tokens by the loop's guess, 14,000 by the
				// server's count.
				o.System = []string{strings.Repeat("You are gnosh. Follow the rules. ", 970)}
				o.Tools = []core.Tool{fileTool(900)}
			})
			r.model.honest = true
			r.model.dense = 1.3
			r.model.window = window
			r.model.answer(j.respond)

			res := r.run("read eighty files and say done")
			if res.Reason != EndCompleted || res.Text != "done" {
				t.Fatalf("result = %+v", res)
			}
			if r.model.refused != 0 {
				t.Errorf("%d requests were over the window of %d", r.model.refused, window)
			}
			if r.model.longest > window {
				t.Errorf("the longest request was %d tokens", r.model.longest)
			}
			if j.summaryCount() != 0 {
				t.Errorf("%d summaries were made; the slide should have done it", j.summaryCount())
			}
			if len(eventsOf[*RoomEvent](r.rec)) == 0 {
				t.Error("nothing ever slid")
			}
			t.Logf("window %d: %d requests, the longest %d tokens, %d slides", window, r.model.count(), r.model.longest, len(eventsOf[*RoomEvent](r.rec)))
			r.checkLog()
		})
	}
}

// compacted has the model read files, as many as are asked for, and then
// asks for a summary as /compact does. It returns once that has ended.
func (r *rig) compacted(prompt string) {
	r.t.Helper()
	if res := r.run(prompt); res.Reason != EndCompleted {
		r.t.Fatalf("result = %+v", res)
	}
	if err := r.a.Compact(""); err != nil {
		r.t.Fatal(err)
	}
	r.idle()
}

// The request for a summary begins exactly as the session's own requests
// do, and what follows the summary starts from it.
func TestSummaryAndWhatFollowsIt(t *testing.T) {
	j := &job{want: 8}
	var before, after []SummaryInfo
	r := newRig(t, func(o *Options) {
		o.Model.Info.ContextWindow = 8000
		o.System = []string{"You are gnosh."}
		o.Tools = []core.Tool{fileTool(600)}
		o.Moments.BeforeSummary = func(_ context.Context, info SummaryInfo) (string, error) {
			before = append(before, info)
			return "Keep every file name.", nil
		}
		o.Moments.AfterSummary = func(_ context.Context, info SummaryInfo) ([]Part, error) {
			after = append(after, info)
			return []Part{{Source: "files", Text: "<file path=\"/src/file1.go\">fresh from disk</file>"}}, nil
		}
	})
	r.model.honest = true
	r.model.window = 8000
	r.model.answer(j.respond)
	r.compacted("read eight files")
	if res := r.run("go on"); res.Reason != EndCompleted || res.Text != "done" {
		t.Fatalf("result = %+v", res)
	}
	if r.model.refused != 0 {
		t.Errorf("%d requests were over the window", r.model.refused)
	}
	if n := j.summaryCount(); n != 1 {
		t.Fatalf("%d summaries were made, want 1", n)
	}

	reqs := r.model.requests()
	first := slices.IndexFunc(reqs, isSummaryAsk)
	// The request for a summary is the request before it, with what came
	// since and the asking at its end.
	ask, prev := reqs[first], reqs[first-1]
	if strings.Join(ask.System, "|") != "You are gnosh." || len(ask.Tools) != 1 {
		t.Errorf("the summary request does not start as the session's own: system %q, %d tools", ask.System, len(ask.Tools))
	}
	for i, m := range prev.Messages {
		a, _ := json.Marshal(m)
		b, _ := json.Marshal(ask.Messages[i])
		if i < len(prev.Messages)-1 && string(a) != string(b) {
			t.Errorf("the summary request changed message %d", i)
		}
	}
	if text := lastUserText(ask); !strings.Contains(text, "Keep every file name.") {
		t.Errorf("what BeforeSummary returned is not in the asking: %q", clip(text, 200))
	}
	// What follows a summary starts from it, and is short.
	next := reqs[first+1]
	blocks := userBlocks(next)
	// The line before the summary is gnosh's own, and marked; the summary
	// is the model's text, and stands outside the marker.
	if len(next.Messages) != 1 || len(blocks) != 5 || !strings.HasPrefix(blocks[0], "<gnosh>") || !strings.Contains(blocks[0], "At the user's request") {
		t.Fatalf("the request after the summary = %q", blocks)
	}
	if !strings.HasPrefix(blocks[1], "SUMMARY 1") || strings.Contains(blocks[1], "<gnosh>") {
		t.Errorf("the summary = %q", blocks[1])
	}
	if !strings.Contains(blocks[2], "Carry on with the task") || !strings.HasPrefix(blocks[2], "<gnosh>") || !strings.Contains(blocks[3], "fresh from disk") || blocks[4] != "go on" {
		t.Errorf("what the session was given back = %q", blocks[2:])
	}
	if text := lastUserText(ask); !strings.HasSuffix(strings.TrimSpace(text), "</gnosh>") {
		t.Errorf("the request for a summary is not marked as gnosh's own: %q", clip(text, 120))
	}
	if r.model.realTokens(next) > 1500 {
		t.Errorf("the request after the summary is %d tokens", r.model.realTokens(next))
	}

	events := eventsOf[*SummaryEvent](r.rec)
	if len(events) != 2 || events[0].Phase != "start" || events[1].Phase != "end" || events[1].Trigger != "manual" || events[1].Err != nil {
		t.Fatalf("summary events = %+v", events)
	}
	if events[1].PreTokens <= 4800 || events[1].PostTokens >= 1500 {
		t.Errorf("the summary went from %d to %d tokens", events[1].PreTokens, events[1].PostTokens)
	}
	if len(before) != 1 || len(after) != 1 || before[0].Trigger != "manual" || !strings.Contains(after[0].Summary, "SUMMARY 1") {
		t.Errorf("the moments were told %+v and %+v", before, after)
	}
	if got := len(r.log.of(EntrySummary)); got != 1 {
		t.Errorf("%d summary entries for one summary", got)
	}
	for _, e := range r.log.all() {
		if strings.Contains(core.TextOf(e.Blocks), "Write a summary of it") {
			t.Error("the request for a summary was stored in the log")
		}
	}
	r.checkLog()
}

// A summary the model was cut off in is not accepted. It is asked for
// again with less: first without the system prompt and the tools, then
// with the earliest part of the conversation left out.
func TestSummaryCutShortIsAskedAgainWithLess(t *testing.T) {
	j := &job{want: 8}
	j.summary = func(n int, req *core.Request) step {
		if n < 3 {
			return step{evs: []core.Event{{Type: core.EventTextDelta, Text: "SUMMARY cut off in the mid"}, usageEv(0, 0), stopEv(core.StopMaxTokens)}}
		}
		return say("SUMMARY whole")
	}
	r := newRig(t, func(o *Options) {
		o.Model.Info.ContextWindow = 8000
		o.System = []string{"You are gnosh."}
		o.Tools = []core.Tool{fileTool(600)}
	})
	r.model.honest = true
	r.model.answer(j.respond)

	r.compacted("read eight files")
	j.mu.Lock()
	asks := j.summaries
	j.mu.Unlock()
	if len(asks) < 3 {
		t.Fatalf("%d summary requests", len(asks))
	}
	if len(asks[0].System) != 1 || len(asks[0].Tools) != 1 {
		t.Errorf("the first asking is not the session's own request")
	}
	if len(asks[1].System) != 0 || len(asks[1].Tools) != 0 || len(asks[1].Messages) != len(asks[0].Messages) {
		t.Errorf("the second asking is not bare: %d system parts, %d tools", len(asks[1].System), len(asks[1].Tools))
	}
	third := asks[2]
	if len(third.System) != 0 || len(third.Messages) >= len(asks[1].Messages) {
		t.Errorf("the third asking does not leave out the earliest part")
	}
	if got := third.Messages[0].Text(); !strings.Contains(got, "conversation is left out here") {
		t.Errorf("the third asking does not say what was left out: %q", got)
	}
	if got := third.Messages[0].Text(); !strings.HasPrefix(got, "read eight files") {
		t.Errorf("the third asking does not keep the first message, the task as it was set: %q", got)
	}
	if third.Messages[1].Role != core.RoleAssistant {
		t.Errorf("the cut is not at one of the model's own messages")
	}
	if err := checkView(third.Messages); err != nil {
		t.Errorf("the third asking is not a valid conversation: %v", err)
	}
	if r.model.realTokens(third)*4 > r.model.realTokens(asks[1])*3 {
		t.Errorf("the third asking (%d tokens) is not a good deal shorter than the second (%d)", r.model.realTokens(third), r.model.realTokens(asks[1]))
	}
	sums := r.log.of(EntrySummary)
	if len(sums) == 0 || !strings.Contains(core.TextOf(sums[0].Blocks), "SUMMARY whole") {
		t.Fatalf("summary entries = %+v", sums)
	}
	for _, s := range sums {
		if strings.Contains(core.TextOf(s.Blocks), "cut off in the mid") {
			t.Error("a summary that was cut off was stored")
		}
	}
	r.checkLog()
}

// A first message too big to keep in a shorter asking is left out with the
// earliest part: a summary is still made, of what follows it.
func TestSummaryLeavesOutAFirstMessageTooBigToKeep(t *testing.T) {
	j := &job{want: 1}
	j.summary = func(n int, req *core.Request) step {
		if n < 3 {
			return step{evs: []core.Event{{Type: core.EventTextDelta, Text: "SUMMARY cut off in the mid"}, usageEv(0, 0), stopEv(core.StopMaxTokens)}}
		}
		return say("SUMMARY whole")
	}
	r := newRig(t, func(o *Options) {
		o.Model.Info.ContextWindow = 8000
		o.Tools = []core.Tool{fileTool(600)}
	})
	r.model.honest = true
	r.model.answer(j.respond)

	paste := "read the files this log names\n" + strings.Repeat("a long pasted log line\n", 690)
	r.compacted(paste)
	j.mu.Lock()
	asks := j.summaries
	j.mu.Unlock()
	if len(asks) < 3 {
		t.Fatalf("%d summary requests", len(asks))
	}
	for i, ask := range asks {
		t.Logf("asking %d: %d tokens, %d messages", i+1, r.model.realTokens(ask), len(ask.Messages))
	}
	third := asks[2]
	got := third.Messages[0].Text()
	if strings.Contains(got, "a long pasted log line") {
		t.Errorf("the third asking keeps a first message too big to keep")
	}
	if !strings.Contains(got, "conversation is left out here") {
		t.Errorf("the third asking does not say what was left out: %q", got)
	}
	if err := checkView(third.Messages); err != nil {
		t.Errorf("the third asking is not a valid conversation: %v", err)
	}
	sums := r.log.of(EntrySummary)
	if len(sums) == 0 || !strings.Contains(core.TextOf(sums[0].Blocks), "SUMMARY whole") {
		t.Fatalf("summary entries = %+v", sums)
	}
	r.checkLog()
}

// When no summary fits, the conversation is kept as it was and the person
// reads why.
func TestSummaryThatDoesNotFit(t *testing.T) {
	j := &job{want: 8}
	j.summary = func(int, *core.Request) step {
		return step{evs: []core.Event{{Type: core.EventTextDelta, Text: "cut"}, usageEv(0, 0), stopEv(core.StopMaxTokens)}}
	}
	r := newRig(t, func(o *Options) {
		o.Model.Info.ContextWindow = 8000
		o.Tools = []core.Tool{fileTool(600)}
	})
	r.model.honest = true
	r.model.window = 8000
	r.model.answer(j.respond)
	r.compacted("read eight files")
	if j.summaryCount() == 0 || len(r.log.of(EntrySummary)) != 0 {
		t.Errorf("%d summaries were asked for and %d stored", j.summaryCount(), len(r.log.of(EntrySummary)))
	}
	if errs := notices(r.rec, LevelError); len(errs) != 1 || errs[0] != "No summary was made: the summary did not fit in the model's context window. The conversation is as it was." {
		t.Errorf("the person was told %q", errs)
	}
	if res := r.run("never mind"); res.Reason != EndCompleted {
		t.Fatalf("the next turn = %+v", res)
	}
	if r.model.refused != 0 {
		t.Errorf("%d requests over the window were sent", r.model.refused)
	}
	r.checkLog()
}

// A conversation that has outgrown the model, and out of which nothing can
// be taken, ends the turn with a plain explanation: the request that is too
// long is never sent, and no summary is made. The conversation is kept, for
// a model with a larger window.
func TestConversationThatCannotBeMadeToFit(t *testing.T) {
	j := &job{want: 30}
	r := newRig(t, func(o *Options) { // (its log has no room to give)
		o.Model.Info.ContextWindow = 8000
		o.Tools = []core.Tool{fileTool(600)}
	})
	r.model.honest = true
	r.model.window = 8000
	r.model.answer(j.respond)

	res := r.run("read thirty files")
	if res.Reason != EndFailed || res.ErrorKind != "context_too_long" {
		t.Fatalf("result = %+v", res)
	}
	msg := res.Err.Error()
	for _, part := range []string{"The conversation has grown to about", "can read 8K at once", "Everything that could leave it has left it", "(/model)"} {
		if !strings.Contains(msg, part) {
			t.Errorf("the failure %q does not say %q", msg, part)
		}
	}
	if r.model.refused != 0 || j.summaryCount() != 0 {
		t.Errorf("%d requests over the window were sent, and %d summaries asked for", r.model.refused, j.summaryCount())
	}
	big := Model{Provider: r.model, Info: core.ModelInfo{ID: "bigger", ContextWindow: 100000}}
	r.model.window = 100000
	if err := r.a.SetModel(big); err != nil {
		t.Fatal(err)
	}
	j.mu.Lock()
	j.want = 0
	j.mu.Unlock()
	if res := r.run("never mind, just say done"); res.Reason != EndCompleted {
		t.Fatalf("after the switch = %+v", res)
	}
	r.checkLog()
}

// What a slide may take by its own rules goes first. When that is spent and
// the request is still too long to be sent, room is asked for once more as a
// last resort, for no more than what is over the model's limit; and only in
// the middle of a turn, when the prompt is in the log and named. Before the
// prompt goes out a conversation that is too long is no error yet.
func TestLastResort(t *testing.T) {
	log := &slideLog{memLog: newMemLog()}
	r := newRig(t, func(o *Options) {
		o.Log = log
		o.Model.Info.ContextWindow = 8000
		o.Tools = []core.Tool{fileTool(1500)}
	})
	r.model.honest = true
	r.model.window = 8000
	// A long talk: no round for the log to take by its own rules.
	r.model.push(say(strings.Repeat("a long answer. ", 1000)))
	r.model.push(say("yes"))
	r.model.push(use(tc("r1", "Read", `{"file_path":"/a"}`)))
	r.model.push(say("done"))
	if res := r.run("tell me everything"); res.Reason != EndCompleted {
		t.Fatalf("the long answer: %+v", res)
	}
	// It is over the point (6,400) and under the limit (7,500): sent as it is.
	if res := r.run("is that all? " + strings.Repeat("some words. ", 450)); res.Reason != EndCompleted {
		t.Fatalf("the question: %+v", res)
	}
	for _, ask := range log.asked {
		if ask.LastResort {
			t.Fatalf("a last resort was asked for a request that could be sent: %+v", ask)
		}
	}
	if len(log.asked) == 0 {
		t.Fatal("no room was asked for over the point")
	}
	log.asked = nil
	// And now over the limit.
	res := r.run("read the file " + strings.Repeat("more words. ", 300))
	if res.Reason != EndCompleted || res.Text != "done" {
		t.Fatalf("result = %+v", res)
	}
	var said []string
	for _, ask := range log.asked {
		// (Before a prompt goes out, no prompt of the turn is protected.)
		where := "mid-turn"
		if ask.Protect == "" {
			where = "before-prompt"
		}
		said = append(said, fmt.Sprintf("%s %v", where, ask.LastResort))
	}
	if got := strings.Join(said, ", "); got != "before-prompt false, mid-turn false, mid-turn true, mid-turn false" && got != "before-prompt false, mid-turn false, mid-turn true" {
		t.Errorf("room was asked for: %s", got)
	}
	for _, ask := range log.asked {
		if ask.LastResort && (ask.Need <= 0 || ask.Need > 2000 || ask.Protect == "") {
			t.Errorf("the last resort was asked for %d tokens, protecting %q", ask.Need, ask.Protect)
		}
	}
	if r.model.refused != 0 {
		t.Errorf("%d requests over the window were sent", r.model.refused)
	}
	r.checkLog()
}

// A prompt that is too long by itself ends its turn at once and says so:
// nothing is taken out of the conversation for it. It is kept, and the
// prompt after it lets go of it.
func TestPromptTooLongByItself(t *testing.T) {
	log := &slideLog{memLog: newMemLog()}
	r := newRig(t, func(o *Options) {
		o.Log = log
		o.Model.Info.ContextWindow = 8000
		o.System = []string{strings.Repeat("an instruction. ", 100)}
	})
	r.model.honest = true
	r.model.window = 8000
	r.model.push(say("hello"))
	r.model.push(say("done"))
	if res := r.run("hi"); res.Reason != EndCompleted {
		t.Fatalf("result = %+v", res)
	}
	res := r.run(strings.Repeat("a long pasted log line\n", 1200))
	if res.Reason != EndFailed || res.ErrorKind != "context_too_long" {
		t.Fatalf("result = %+v", res)
	}
	for _, part := range []string{"The prompt is about 9K tokens with what goes out with it", "can read 8K at once", "Put the long part in a file"} {
		if !strings.Contains(res.Err.Error(), part) {
			t.Errorf("the failure %q does not say %q", res.Err.Error(), part)
		}
	}
	if len(log.asked) != 0 || r.model.count() != 1 {
		t.Errorf("room was asked for %d times, and %d requests were sent", len(log.asked), r.model.count())
	}
	if p := r.log.of(EntryPrompt); len(p) != 2 {
		t.Errorf("the prompt was not kept: %v", r.log.kinds())
	}
	if res := r.run("never mind"); res.Reason != EndCompleted || res.Text != "done" {
		t.Fatalf("the prompt after it: %+v", res)
	}
	if !slices.ContainsFunc(log.asked, func(ask RoomRequest) bool { return ask.LastResort }) || r.model.refused != 0 {
		t.Errorf("room was asked for as %+v, and %d requests were refused", log.asked, r.model.refused)
	}
	r.checkLog()
}

// What went out ahead of a session's first prompt, the person's instruction
// files, stays whatever leaves: every request has it, the results of a round
// are kept to what it leaves them, and a prompt that does not fit beside it
// is too long.
func TestWhatASessionOpensWithStays(t *testing.T) {
	const rule = "A rule of the house: say what you did.\n"
	log := &slideLog{memLog: newMemLog()}
	r := newRig(t, func(o *Options) {
		o.Log = log
		o.Model.Info.ContextWindow = 8000
		o.Tools = []core.Tool{fileTool(1900)}
		o.Moments.PromptLines = []func(context.Context, LineInfo) ([]Part, error){
			func(_ context.Context, info LineInfo) ([]Part, error) {
				if !info.First {
					return nil, nil
				}
				return []Part{{Source: "instructions", Text: strings.Repeat(rule, 230), Before: true}}, nil // some 3,000 tokens
			},
		}
	})
	r.model.honest = true
	r.model.window = 8000
	var files []core.ToolCall
	for i := range 4 {
		files = append(files, tc(fmt.Sprintf("r%d", i), "Read", fmt.Sprintf(`{"file_path":"/%d"}`, i)))
	}
	r.model.push(say("hello"), use(files...), say("read"), say("yes"))
	if res := r.run(strings.Repeat("a pasted line\n", 720)); res.Reason != EndCompleted {
		t.Fatalf("the paste: %+v", res)
	}
	if res := r.run("read the four files"); res.Reason != EndCompleted || res.Text != "read" {
		t.Fatalf("the files: %+v", res)
	}
	if !slices.ContainsFunc(log.asked, func(ask RoomRequest) bool { return ask.LastResort }) {
		t.Errorf("no last resort was needed: %+v", log.asked)
	}
	// Some 4,500 tokens: they fit in the window, and not beside the rules.
	asked := len(log.asked)
	res := r.run(strings.Repeat("a long pasted log line\n", 590))
	if res.Reason != EndFailed || res.ErrorKind != "context_too_long" || !strings.Contains(res.Err.Error(), "The prompt is about 5K tokens with what goes out with it") {
		t.Errorf("the long prompt: %+v", res)
	}
	if len(log.asked) != asked {
		t.Errorf("room was asked for: %+v", log.asked[asked:])
	}
	if res := r.run("are you there?"); res.Reason != EndCompleted {
		t.Fatalf("the prompt after it: %+v", res)
	}
	for i, req := range r.model.requests() {
		if n := strings.Count(core.TextOf(req.Messages[0].Blocks), rule); n != 230 {
			t.Errorf("request %d has %d of the 230 rules", i, n)
		}
	}
	if refused, _ := r.model.stats(); refused != 0 {
		t.Errorf("%d requests over the window were sent", refused)
	}
	r.checkLog()
}

// The results of one round's calls must fit in the window together: the
// round always stays, so nothing that leaves the conversation would make
// them. Five files of a quarter of the window each ended the turn.
func TestResultsOfARoundFitTogether(t *testing.T) {
	r := newRig(t, func(o *Options) {
		o.Model.Info.ContextWindow = 8000
		o.Tools = []core.Tool{fileTool(1900)}
	})
	r.model.honest = true
	r.model.window = 8000
	five := func(name string) step {
		var calls []core.ToolCall
		for i := range 5 {
			calls = append(calls, tc(fmt.Sprintf("%s%d", name, i), "Read", fmt.Sprintf(`{"file_path":"/%d"}`, i)))
		}
		return use(calls...)
	}
	r.model.push(five("a"))
	r.model.push(say("read"))
	if res := r.run("read the five files"); res.Reason != EndCompleted || res.Text != "read" {
		t.Fatalf("result = %+v", res)
	}
	results := r.log.of(EntryResult)
	if len(results) != 5 {
		t.Fatalf("%d results", len(results))
	}
	total, cut := 0, 0
	for i, e := range results {
		text := core.TextOf(e.Result.Content)
		n := r.a.est(text)
		if total += n; n < 500 {
			t.Errorf("result %d has only %d tokens", i, n)
		}
		if strings.Contains(text, "the model's window has no room for more of it beside the other calls of this reply") {
			cut++
		}
	}
	if total > 6500 || cut == 0 {
		t.Errorf("the results come to %d tokens, %d of them cut", total, cut)
	}
	if r.model.refused != 0 {
		t.Errorf("%d requests over the window were sent", r.model.refused)
	}
	// Where there is room for all of them, none is cut.
	r = newRig(t, func(o *Options) {
		o.Model.Info.ContextWindow = 16000
		o.Tools = []core.Tool{fileTool(1900)}
	})
	r.model.honest = true
	r.model.push(five("b"))
	r.model.push(say("read"))
	if res := r.run("read the five files"); res.Reason != EndCompleted {
		t.Fatalf("result = %+v", res)
	}
	for i, e := range r.log.of(EntryResult) {
		if text := core.TextOf(e.Result.Content); strings.Contains(text, "The output was cut here") {
			t.Errorf("result %d was cut in a window with room for it", i)
		}
	}
}

// The results of a round are not cut for the thinking in its reply, which leaves
// the requests first; but they are where the provider sends it whatever is asked,
// as then it stays beside them.
func TestResultsAreCutForThinkingThatStays(t *testing.T) {
	for _, tt := range []struct {
		name        string
		resends     func(*core.Request) int
		least, most int // about how many tokens the results come to
	}{
		{"it can leave", resendsTurn, 5500, 6500},
		{"it stays", func(*core.Request) int { return 0 }, 2500, 3500},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t, func(o *Options) {
				o.Model.Info.ContextWindow = 8000
				o.Tools = []core.Tool{fileTool(1900)}
			})
			r.model.honest, r.model.window, r.model.resends = true, 8000, tt.resends
			r.model.push(thinks(3000, reads("a", "b", "c", "d", "e")), say("read"))
			if res := r.run("read the five files"); res.Reason != EndCompleted || r.model.refused != 0 {
				t.Fatalf("result = %+v, and %d requests over the window were sent", res, r.model.refused)
			}
			total := 0
			for _, e := range r.log.of(EntryResult) {
				total += r.a.est(core.TextOf(e.Result.Content))
			}
			if total < tt.least || total > tt.most {
				t.Errorf("the results come to %d tokens, want %d to %d", total, tt.least, tt.most)
			}
		})
	}
}

// Pictures are whole or not there: those of one reply that do not fit in the
// window together are left out, each with a line in its place, and the words
// beside them stay. Eleven of them ended the turn.
func TestPicturesOfARoundFitTogether(t *testing.T) {
	r := newRig(t, func(o *Options) {
		o.Model.Info.ContextWindow = 16000
		o.Tools = []core.Tool{look("Read", func(_ context.Context, call core.ToolCall, _ *core.ToolEnv) (core.ToolResult, error) {
			return core.ToolResult{Content: []core.Block{core.Text("the picture " + call.ID), {Type: core.BlockImage, MediaType: "image/png", Data: []byte{1}}}}, nil
		})}
	})
	r.model.honest, r.model.window = true, 16000
	var calls []core.ToolCall
	for i := range 11 {
		calls = append(calls, tc(fmt.Sprintf("p%d", i), "Read", fmt.Sprintf(`{"file_path":"/%d.png"}`, i)))
	}
	r.model.push(use(calls...), say("seen"))
	if res := r.run("look at the eleven pictures"); res.Reason != EndCompleted || res.Text != "seen" {
		t.Fatalf("result = %+v", res)
	}
	shown := 0
	for i, e := range r.log.of(EntryResult) {
		text := core.TextOf(e.Result.Content)
		there := slices.ContainsFunc(e.Result.Content, func(b core.Block) bool { return b.Type == core.BlockImage })
		if there {
			shown++
		}
		if there == strings.Contains(text, "A picture was left out here") || !strings.Contains(text, "the picture p") {
			t.Errorf("result %d has its picture: %v, and says %q", i, there, text)
		}
	}
	if shown < 5 || shown > 8 || r.model.refused != 0 {
		t.Errorf("%d of 11 pictures were shown, and %d requests refused", shown, r.model.refused)
	}
}

// The model's own thinking goes back to it within a turn, and leaves the
// requests before anything does that it cannot think again: the round it stands
// in always stays, and a long thought ended the turn. A provider may send it all
// the same, and then the turn does end.
func TestALongThoughtIsLeftOut(t *testing.T) {
	for _, tt := range []struct {
		name    string
		tokens  int // about how long the thought is
		resends func(*core.Request) int
		from    int // where the thinking begins that the second request sends back
		want    EndReason
	}{
		{"there is room for it", 2000, resendsTurn, 0, EndCompleted},
		{"there is none", 9000, resendsTurn, 2, EndCompleted},
		{"it is not sent at all", 9000, nil, 3, EndCompleted},
		{"it is sent whatever is asked", 9000, func(*core.Request) int { return 0 }, 0, EndFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			log := &slideLog{memLog: newMemLog()}
			r := newRig(t, func(o *Options) {
				o.Log = log
				o.Model.Info.ContextWindow = 8000
				o.Tools = []core.Tool{fileTool(600)}
			})
			r.model.honest, r.model.window, r.model.resends = true, 8000, tt.resends
			r.model.push(thinks(tt.tokens, reads("a")), reads("b"), say("read"))
			res := r.run("read the two files")
			if res.Reason != tt.want {
				t.Fatalf("result = %+v", res)
			}
			reqs := r.model.requests()
			if r.model.refused != 0 {
				t.Errorf("%d requests over the window were sent", r.model.refused)
			}
			if tt.want != EndCompleted {
				if res.ErrorKind != "context_too_long" || len(reqs) != 1 {
					t.Errorf("result = %+v after %d requests", res, len(reqs))
				}
				return
			}
			if got := reqs[1].ThinkingFrom; got != tt.from {
				t.Errorf("the second request sends the thinking from message %d on back, want %d", got, tt.from)
			}
			for _, e := range r.log.of(EntryResult) {
				if text := core.TextOf(e.Result.Content); strings.Contains(text, "was cut here") {
					t.Errorf("a result was cut to make room for a thought: %q", text[len(text)-200:])
				}
			}
			if slices.ContainsFunc(log.asked, func(ask RoomRequest) bool { return ask.LastResort }) {
				t.Errorf("a last resort was asked for: %+v", log.asked)
			}
		})
	}
}

// reads is a reply that reads a file in a call by each of these ids.
func reads(ids ...string) step {
	var calls []core.ToolCall
	for _, id := range ids {
		calls = append(calls, tc(id, "Read", fmt.Sprintf(`{"file_path":"/%s"}`, id)))
	}
	return use(calls...)
}

// thinks is the reply st, which the model comes to after a thought of about this
// many tokens.
func thinks(tokens int, st step) step {
	st.evs = append([]core.Event{{Type: core.EventThinkingDelta, Text: strings.Repeat("hm, let me see\n", tokens/5)}}, st.evs...)
	return st
}

// thinkingIn lists the replies, by the first call of each, whose thinking a
// request gives the model back.
func thinkingIn(req *core.Request) string {
	var ids []string
	for i, m := range req.Messages {
		if i >= req.ThinkingFrom && slices.ContainsFunc(m.Blocks, func(b core.Block) bool { return b.Type == core.BlockThinking }) {
			ids = append(ids, m.ToolUses()[0].ID)
		}
	}
	return strings.Join(ids, " ")
}

// What the model thought leaves the requests before any round of the
// conversation does, and it stays out: when the turn is halted and the person
// says to go on, and also when the rounds that it left with have been popped.
// What the model thinks after that goes back to it.
func TestThinkingLeavesBeforeAnyRound(t *testing.T) {
	for _, popped := range []bool{false, true} {
		log := &slideLog{memLog: newMemLog()}
		most := 6
		r := newRig(t, func(o *Options) {
			o.Log = log
			o.Model.Info.ContextWindow = 16000
			o.Tools = []core.Tool{fileTool(600)}
			o.Moments.MoreRounds = func(_ string, n int) (bool, string) { return n < most, "that is enough" }
		})
		r.model.honest, r.model.window, r.model.resends = true, 16000, resendsTurn
		for i, tokens := range []int{10000, 100, 100, 100, 100, 100} {
			r.model.push(thinks(tokens, reads(fmt.Sprint("r", i))))
		}
		if res := r.run("read the files"); res.Reason != EndHalted {
			t.Fatalf("result = %+v", res)
		}
		want := []string{"", "r0", "r0 r1", "r0 r1 r2", "", "r4"}
		if popped {
			log.mu.Lock()
			for _, e := range log.entries {
				if id := e.ToolUseID; id >= "r3" || e.Kind == EntryAssistant && e.Message.ToolUses()[0].ID >= "r3" {
					log.cut[e.ID] = true
				}
			}
			log.mu.Unlock()
			want = append(want, "", "r6")
		} else {
			want = append(want, "r4 r5", "r4 r5 r6")
		}
		most = 100
		r.model.push(thinks(100, reads("r6")), say("read"))
		if res := r.run("go on"); res.Reason != EndCompleted {
			t.Fatalf("result = %+v", res)
		}
		var got []string
		for _, req := range r.model.requests() {
			got = append(got, thinkingIn(req))
		}
		if !slices.Equal(got, want) {
			t.Errorf("popped: %v: the requests gave back the thinking of %q, want %q", popped, got, want)
		}
		if len(log.asked) != 0 || r.model.refused != 0 {
			t.Errorf("popped: %v: rounds left for the thinking (%+v), or %d requests were refused", popped, log.asked, r.model.refused)
		}
	}
}

// A server that keeps what it has read reads again all that follows the first
// thought to leave. Where that is more than the room it makes, and the room less
// than a tenth of the window, the oldest rounds leave with it. Else none does:
// for thoughts that make more, a few long ones at the end, or the newest, which it
// has not read yet.
func TestWhatLeavesWithTheThinking(t *testing.T) {
	const rounds = 18 // of some 640 tokens each, with room for 20
	for _, tt := range []struct {
		name         string
		tokens, from int // how long the thoughts are, and the round of the first
		slides       int
		sent         string // the thinking that the last request gives back
	}{
		{"a short one in each round", 100, 0, 1, ""},
		{"a longer one in each round", 200, 0, 0, "r16 r17"},
		{"long ones in the last two", 1500, rounds - 2, 0, ""},
		{"the newest", 1500, rounds - 1, 0, ""},
	} {
		log := &slideLog{memLog: newMemLog()}
		r := newRig(t, func(o *Options) {
			o.Log = log
			o.Model.Info.ContextWindow = 16000
			o.Tools = []core.Tool{fileTool(600)}
		})
		r.model.honest, r.model.window, r.model.resends = true, 16000, resendsTurn
		for i := range rounds {
			st := reads(fmt.Sprint("r", i))
			if i >= tt.from {
				st = thinks(tt.tokens, st)
			}
			r.model.push(st)
		}
		r.model.push(say("read"))
		if res := r.run("read the files"); res.Reason != EndCompleted {
			t.Fatalf("%s: result = %+v", tt.name, res)
		}
		reqs := r.model.requests()
		if got := thinkingIn(reqs[rounds]); got != tt.sent || len(log.asked) != tt.slides || r.model.refused != 0 {
			t.Errorf("%s: the last request gives back the thinking of %q, want %q, room was asked for %d times, want %d, and %d requests were refused", tt.name, got, tt.sent, len(log.asked), tt.slides, r.model.refused)
		}
	}
}

// Asked for a summary, or a side question, after a turn that was halted with its
// long thought still in the conversation, the model is sent all of it but the
// thought. How long that is, the counts so far tell. And a summary it was cut off
// in is asked for again without the thought.
func TestAskedAfterALongThought(t *testing.T) {
	for _, tt := range []struct {
		name    string
		summary bool
		thought int
		dense   float64
		answers []step
		want    []string // the thinking that each request after the turn gives back
	}{
		{"a summary, the window full", true, 16000, 1, []step{say("PELICAN")}, []string{""}},
		{"a side question, the window full", false, 16000, 1, []step{say("PELICAN")}, []string{""}},
		{"a summary of dense text", true, 10500, 1.5, []step{say("PELICAN")}, []string{""}},
		{"a side question on dense text", false, 10500, 1.5, []step{say("PELICAN")}, []string{""}},
		{"a side question, and room", false, 3000, 1, []step{say("PELICAN")}, []string{"a"}},
		{"a summary, and room, that is cut off", true, 3000, 1, []step{cutOff(), say("PELICAN")}, []string{"a", ""}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t, func(o *Options) {
				o.Model.Info.ContextWindow = 16000
				o.System = []string{strings.Repeat("Be brief. ", 100)}
				o.Tools = []core.Tool{fileTool(600)}
				o.Moments.MoreRounds = func(string, int) (bool, string) { return false, "that is enough" }
			})
			r.model.honest, r.model.window, r.model.dense, r.model.resends = true, 16000, tt.dense, resendsTurn
			r.model.push(append([]step{say("Noted."), thinks(tt.thought, reads("a"))}, tt.answers...)...)
			r.run("the word is PELICAN")
			r.run("read a")
			if !tt.summary {
				if _, err := r.a.Side(context.Background(), SideRequest{Purpose: "btw", Session: true, Prompt: "what is the word?"}); err != nil {
					t.Fatal(err)
				}
			} else if err := r.a.Compact(""); err != nil {
				t.Fatal(err)
			}
			r.idle()
			var got []string
			for i, req := range r.model.requests()[2:] {
				if got = append(got, thinkingIn(req)); len(req.Messages) != 5 || i == 0 && len(req.System) == 0 {
					t.Errorf("request %d holds %d messages, want all 5, and %d parts of a system prompt", i, len(req.Messages), len(req.System))
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("the requests gave back the thinking of %q, want %q", got, tt.want)
			}
		})
	}
}

// A point the person set earlier than the default is given up when what
// every request begins with all but fills it: every request would be past
// it, and would slide what the model has just read.
func TestEarlierPointIsDroppedWhenItCannotBeMet(t *testing.T) {
	for _, tt := range []struct {
		instructions int // about how many tokens
		dropped      bool
	}{{1400, true}, {1000, false}} {
		log := &slideLog{memLog: newMemLog()}
		j := &job{want: 3}
		r := newRig(t, func(o *Options) {
			o.Log = log
			o.Model.Info.ContextWindow = 20000
			o.CompactAt = 1500
			o.System = []string{strings.Repeat("abcdefghi\n", tt.instructions*3/10)}
			o.Tools = []core.Tool{fileTool(700)}
		})
		r.model.honest = true
		r.model.answer(j.respond)
		if res := r.run("read three files"); res.Reason != EndCompleted {
			t.Fatalf("result = %+v", res)
		}
		point, told := 1500, 0
		if tt.dropped {
			point = 16000
		}
		for _, w := range notices(r.rec, LevelWarning) {
			if strings.Contains(w, "which all but fills the point you set for making room (2K). gnosh goes back to its own point (16K) for this session.") {
				told++
			}
		}
		if c := r.a.Context(); c.Point != point || (told == 1) != tt.dropped || (len(log.asked) == 0) != tt.dropped || j.summaryCount() != 0 {
			t.Errorf("with %d tokens of instructions: context %+v, said %d times, room asked for %d times, %d summaries", tt.instructions, c, told, len(log.asked), j.summaryCount())
		}
		// (Room for the rounds that follow is an eighth of such a point, not a
		// tenth of the window, which is more than all of it.)
		for _, ask := range log.asked {
			if ask.Need >= 1500 {
				t.Errorf("%d tokens were asked for, more than the point itself", ask.Need)
			}
		}
	}
}

// Switching to a model with a smaller window brings the conversation
// under that window before the next prompt goes out.
func TestSwitchToASmallerWindow(t *testing.T) {
	log := &slideLog{memLog: newMemLog()}
	j := &job{want: 12}
	r := newRig(t, func(o *Options) {
		o.Log = log
		o.Tools = []core.Tool{fileTool(800)}
	})
	r.model.honest = true
	r.model.answer(j.respond)
	if res := r.run("read twelve files"); res.Reason != EndCompleted {
		t.Fatalf("result = %+v", res)
	}
	if len(log.asked) != 0 {
		t.Fatalf("room was asked for under a window of 100,000")
	}

	small := &fakeModel{name: "fake", honest: true, window: 8000}
	small.push(say("still with you"))
	if err := r.a.SetModel(Model{Provider: small, Info: core.ModelInfo{ID: "small", ContextWindow: 8000}}); err != nil {
		t.Fatal(err)
	}
	res := r.run("are you still there?")
	if res.Reason != EndCompleted {
		t.Fatalf("result = %+v", res)
	}
	if small.refused != 0 || small.longest > 8000 {
		t.Errorf("the small model was sent %d tokens and refused %d requests", small.longest, small.refused)
	}
	if len(log.asked) == 0 || log.asked[0].Protect != "" {
		t.Fatalf("room was asked for as %+v", log.asked)
	}
	// Before a typed prompt too the model is told by a note: the prompt's
	// lines were made before the room was (spec/DECISIONS.md item 526).
	told := 0
	for _, e := range r.log.of(EntryNote) {
		if e.Source == "room" {
			told++
		}
	}
	if told == 0 {
		t.Errorf("the model was not told of the room made before a typed prompt")
	}
	r.checkLog()
}

// A window smaller than what every request begins with can hold nothing,
// and the person is told so plainly instead of being shown nonsense.
func TestWindowSmallerThanTheFixedPrompt(t *testing.T) {
	r := newRig(t, func(o *Options) {
		o.Model.Info.ContextWindow = 4096
		o.System = []string{strings.Repeat("an instruction. ", 1200)}
	})
	res := r.run("hello")
	if res.Reason != EndFailed || res.ErrorKind != "context_too_long" {
		t.Fatalf("result = %+v", res)
	}
	for _, part := range []string{"can read 4K tokens at once", "instructions and tool descriptions", "no request can fit", "larger context window"} {
		if !strings.Contains(res.Err.Error(), part) {
			t.Errorf("the failure %q does not say %q", res.Err.Error(), part)
		}
	}
	if r.model.count() != 0 {
		t.Error("a request was sent")
	}
	if p := r.log.of(EntryPrompt); len(p) != 1 {
		t.Errorf("the prompt was not kept: %v", r.log.kinds())
	}
	r.checkLog()
}

// A local server whose slot is smaller than the window it was said to
// have cuts the reply off when the slot is full. The loop then learns the
// real window, makes room and asks again.
func TestReplyCutByASmallerWindow(t *testing.T) {
	for _, local := range []bool{true, false} {
		t.Run(fmt.Sprintf("local=%v", local), func(t *testing.T) {
			log := &slideLog{memLog: newMemLog()}
			cuts := 0
			var mu sync.Mutex
			j := &job{want: 6}
			r := newRig(t, func(o *Options) {
				o.Log = log
				o.Model.Local = local
				o.Tools = []core.Tool{fileTool(500)}
			})
			r.model.honest = true
			r.model.answer(func(req *core.Request, n int) step {
				mu.Lock()
				defer mu.Unlock()
				if cuts == 0 && r.model.realTokens(req) > 3000 {
					cuts++
					return step{evs: []core.Event{{Type: core.EventTextDelta, Text: "I have rea"}, usageEv(0, 0), stopEv(core.StopMaxTokens)}}
				}
				return j.respond(req, n)
			})
			res := r.run("read six files")
			if !local {
				// Without the flag a cut reply is the reply.
				if res.Reason != EndCompleted || res.Text != "I have rea" || res.StopReason != core.StopMaxTokens {
					t.Fatalf("result = %+v", res)
				}
				if w := notices(r.rec, LevelWarning); len(w) != 1 || !strings.Contains(w[0], "cut off at the length limit") {
					t.Errorf("warnings = %v", w)
				}
				return
			}
			if res.Reason != EndCompleted || res.Text != "done" {
				t.Fatalf("result = %+v", res)
			}
			c := r.a.Context()
			if c.Window < 3000 || c.Window > 3700 {
				t.Errorf("the window learned = %+v", c)
			}
			found := false
			for _, w := range notices(r.rec, LevelWarning) {
				found = found || strings.Contains(w, "cut its reply off after")
			}
			if !found {
				t.Errorf("warnings = %v", notices(r.rec, LevelWarning))
			}
			for _, e := range r.log.of(EntryAssistant) {
				if e.Message.Text() == "I have rea" {
					t.Error("the reply that was cut off by the window is in the log")
				}
			}
			if len(log.asked) == 0 {
				t.Error("no room was made after the window was learned")
			}
			r.checkLog()
		})
	}
}

// With making room turned off, nothing is slid and nothing is summarized;
// a request that would not fit at all ends the turn and says why.
func TestNoAutoCompact(t *testing.T) {
	log := &slideLog{memLog: newMemLog()}
	j := &job{want: 40}
	r := newRig(t, func(o *Options) {
		o.Log = log
		o.NoAutoCompact = true
		o.Model.Info.ContextWindow = 8000
		o.Tools = []core.Tool{fileTool(600)}
	})
	r.model.honest = true
	r.model.window = 8000
	r.model.answer(j.respond)
	res := r.run("read forty files")
	if res.Reason != EndFailed || !strings.Contains(res.Err.Error(), "Making room automatically is turned off") {
		t.Fatalf("result = %+v", res)
	}
	if len(log.asked) != 0 || j.summaryCount() != 0 || r.model.refused != 0 {
		t.Errorf("%d slides asked, %d summaries, %d refusals", len(log.asked), j.summaryCount(), r.model.refused)
	}
	if r.model.longest <= 6400 {
		t.Errorf("the turn ended at %d tokens, before the window was full", r.model.longest)
	}
	r.checkLog()
}

// /compact: a summary the person asks for, with their instructions.
func TestManualCompact(t *testing.T) {
	j := &job{want: 2}
	r := newRig(t, func(o *Options) { o.Tools = []core.Tool{fileTool(300)} })
	r.model.honest = true
	r.model.answer(j.respond)

	// With nothing to summarize it says so.
	if err := r.a.Compact(""); err != nil {
		t.Fatal(err)
	}
	r.idle()
	if e := notices(r.rec, LevelError); len(e) != 1 || !strings.Contains(e[0], "there is no conversation to summarize yet") {
		t.Errorf("errors = %v", e)
	}

	r.run("read two files")
	if err := r.a.Compact("focus on the auth bug"); err != nil {
		t.Fatal(err)
	}
	r.idle()

	j.mu.Lock()
	asks := j.summaries
	j.mu.Unlock()
	if len(asks) != 1 || !strings.Contains(lastUserText(asks[0]), "The user asks this of the summary: focus on the auth bug") {
		t.Fatalf("summary requests = %d", len(asks))
	}
	events := eventsOf[*SummaryEvent](r.rec)
	if len(events) != 2 || events[0].Trigger != "manual" || events[1].Err != nil {
		t.Fatalf("summary events = %+v", events)
	}
	sums := r.log.of(EntrySummary)
	if len(sums) != 1 || sums[0].Trigger != "manual" || sums[0].PreTokens == 0 {
		t.Fatalf("summary entries = %+v", sums)
	}
	j.mu.Lock()
	j.want = j.reads
	j.mu.Unlock()
	res := r.run("what was that about?")
	if res.Reason != EndCompleted {
		t.Fatalf("result = %+v", res)
	}
	reqs := r.model.requests()
	last := reqs[len(reqs)-1]
	if len(last.Messages) != 1 || !strings.Contains(userBlocks(last)[1], "SUMMARY 1") || !strings.Contains(lastUserText(last), "what was that about?") {
		t.Errorf("the turn after the summary was sent %q", userBlocks(last))
	}
	r.checkLog()

	// A summary by hand can be stopped, and leaves the conversation as it
	// was.
	reached := make(chan struct{})
	j.mu.Lock()
	j.summary = func(int, *core.Request) step { return step{at: once(reached), stall: true} }
	j.mu.Unlock()
	r.a.Compact("")
	<-reached
	if st := r.a.State(); st.Phase != PhaseRequest && st.Phase != PhaseSummary {
		t.Errorf("state during a summary = %+v", st)
	}
	r.a.Interrupt()
	r.idle()
	if len(r.log.of(EntrySummary)) != 1 {
		t.Error("a stopped summary was stored")
	}
	// (It says so, and not that it was made with about 0 tokens after.)
	if evs := eventsOf[*SummaryEvent](r.rec); len(evs) == 0 || !evs[len(evs)-1].Stopped || evs[len(evs)-1].Err != nil || evs[len(evs)-1].PostTokens != 0 {
		t.Errorf("the end of the stopped summary = %+v", evs)
	}
	if got := slices.ContainsFunc(notices(r.rec, LevelInfo), func(s string) bool { return strings.Contains(s, "The summary was stopped") }); !got {
		t.Errorf("the person was not told: %v", notices(r.rec, ""))
	}
	r.checkLog()
}

// The calls of one round share the context's room (TakeRoom): what one
// takes the next cannot have, until it is handed back or a new round
// begins, and none takes more than it asks for. What a call of an old
// round hands back late is not counted in the new one. A result may take
// a quarter of a known window (ResultMost), and any of an unknown one.
func TestTakeRoomIsSharedWithinARound(t *testing.T) {
	a := &Agent{}
	if n, _ := a.TakeRoom(100); n != 0 {
		t.Errorf("before the first count: %d tokens, want none", n)
	}
	a.context = ContextStatus{Window: 1000, Known: true, Point: 800, Used: 300}
	a.newRoomRound()
	n1, give1 := a.TakeRoom(400)
	n2, _ := a.TakeRoom(400)
	if n1 != 400 || n2 != 100 {
		t.Errorf("took %d and %d of 500, want 400 and 100", n1, n2)
	}
	give1(300)
	n3, give3 := a.TakeRoom(1000)
	if n3 != 300 {
		t.Errorf("after 300 handed back: %d, want 300", n3)
	}
	a.newRoomRound()
	give3(300)
	if n, _ := a.TakeRoom(1000); n != 500 {
		t.Errorf("a new round: %d, want the 500 left", n)
	}
	if got := a.context.ResultMost(); got != 250 {
		t.Errorf("ResultMost = %d, want a quarter of 1000", got)
	}
	if got := (ContextStatus{Window: 1000}).ResultMost(); got != 0 {
		t.Errorf("ResultMost of an assumed window = %d, want 0", got)
	}
}

// A server that says its numbers in its refusal (llama.cpp's n_ctx and
// n_prompt_tokens) is taken at its word: its window is the window at
// once, exactly, where a guess had taken a far smaller one and found that
// nothing could fit.
func TestContextTooLongWithTheServersNumbers(t *testing.T) {
	log := &slideLog{memLog: newMemLog()}
	j := &job{want: 12}
	r := newRig(t, func(o *Options) {
		o.Log = log // the loop believes in a window of 100,000
		o.Tools = []core.Tool{fileTool(600)}
	})
	r.model.honest, r.model.says = true, true
	r.model.window = 3000
	r.model.answer(j.respond)

	res := r.run("read twelve files")
	if res.Reason != EndCompleted || res.Text != "done" {
		t.Fatalf("result = %+v", res)
	}
	if r.model.refused != 1 {
		t.Errorf("%d requests were refused, want exactly the first surprise", r.model.refused)
	}
	if c := r.a.Context(); c.Window != 3000 || !c.Known {
		t.Errorf("the window the loop now believes in = %+v, want the server's 3000", c)
	}
	warn := notices(r.rec, LevelWarning)
	if len(warn) != 1 || !strings.Contains(warn[0], "against a window of 3,000") {
		t.Errorf("warnings = %v", warn)
	}
}

// What it counted in the request that it refused holds for that request, and
// not what it had counted in the one before: what is new there is what was
// taken for too little.
func TestARefusedRequestIsNotTakenToFitAgain(t *testing.T) {
	r := newRig(t, func(o *Options) { o.Model.Info.ContextWindow = 16000 })
	su := r.a.setup()
	r.a.tie(anchor{est: 12000}, core.Usage{InputTokens: 12000}, su.model)
	r.a.refusedAsTooLong(fitted{est: 12600, predicted: 12600, su: su, lim: r.a.limits(su)}, &core.ProviderError{Tokens: 16400, Window: 16000})
	if got := r.a.predict(12600, su.model); got != 16400 {
		t.Errorf("the request is taken for %d tokens, where the server counted 16,400", got)
	}
	if got := r.a.limits(su).window; got != 16000 {
		t.Errorf("the window is taken to be %d, and the server said 16,000", got)
	}
}

// A session opened again measures its conversation by the provider's count
// of its newest request, as the process that sent it did, and not by its
// estimate alone (reanchor). A Mac Studio session, 27 November 2026: the
// estimate ran a seventh over llama.cpp's count, past the point where room
// is made, and every prompt after the restart made room in a
// conversation that fitted.
func TestReopenedSessionKeepsTheCount(t *testing.T) {
	const dense = 0.75 // the server counts three tokens for four estimated
	setup := func(o *Options) {
		o.Model.Info.ContextWindow = 10000 // room is made past 8,000
		o.Tools = []core.Tool{fileTool(600)}
	}
	j := &job{want: 13}
	r := newRig(t, setup)
	r.model.honest, r.model.dense = true, dense
	r.model.answer(j.respond)
	if res := r.run("read the files"); res.Reason != EndCompleted {
		t.Fatalf("result = %+v", res)
	}
	reqs := r.model.requests()
	real := r.model.realTokens(reqs[len(reqs)-1])
	if est := int(float64(real) / dense); est <= 8000 || real >= 8000 {
		t.Fatalf("the last request of the first process is estimated %d and counted %d: the test needs the estimate past 8,000 and the count not", est, real)
	}
	for _, e := range r.log.of(EntryAssistant) {
		if e.Estimate <= 0 {
			t.Fatalf("a reply was stored without its estimate: %+v", e)
		}
	}

	// reopen opens a session again on entries, as a new process would, and
	// says how often it asked for room.
	reopen := func(entries []Entry) (*rig, int) {
		l := &slideLog{memLog: newMemLog()}
		l.entries = entries
		j := &job{} // done at once
		r := newRig(t, func(o *Options) { setup(o); o.Log = l })
		r.model.honest, r.model.dense = true, dense
		r.model.answer(j.respond)
		if res := r.run("thanks"); res.Reason != EndCompleted {
			t.Fatalf("result = %+v", res)
		}
		return r, len(l.asked)
	}
	again, asked := reopen(r.log.all())
	if asked != 0 {
		t.Errorf("the session opened again asked for room %d times, for a conversation of %d tokens of a window of 10,000", asked, real)
	}
	again.checkLog()

	// Without the estimates (a log written before replies kept them), the
	// estimate alone is past the point, and room is made: what the
	// test above guards against.
	var old []Entry
	for _, e := range r.log.all() {
		e.Estimate = 0
		old = append(old, e)
	}
	if _, asked := reopen(old); asked == 0 {
		t.Error("with no estimate kept, no room was asked for: the test does not reach what it guards against")
	}
}

// Whether a conversation can keep the tools its prompt began with where its
// server takes calls of those alone: they must be the ones there are now, each
// with the arguments it takes, whatever is said of either.
func TestSameCalls(t *testing.T) {
	tool := func(name, desc, schema string) core.ToolSpec {
		return core.ToolSpec{Name: name, Description: desc, InputSchema: json.RawMessage(schema)}
	}
	const read = `{"type":"object","description":"What to read.","properties":{"path":{"type":"string","description":"A file."},"parts":{"type":"array","items":{"type":"object","properties":{"kind":{"enum":["text","code"],"description":"Which."},"as":{"const":{"description":"plain"}}}}},"lines":{"anyOf":[{"type":"integer","maximum":9007199254740993,"description":"How many."},{"type":"null"}]}},"required":["path"]}`
	began := []core.ToolSpec{tool("Read", "Reads.", read), tool("Bash", "Runs.", `{"type":"object","properties":{"command":{"type":"string"}}}`), tool("Odd", "Odd.", `not JSON`)}
	change := func(from, to string) []core.ToolSpec {
		if strings.Count(read, from) != 1 {
			t.Fatalf("%q is in the schema %d times", from, strings.Count(read, from))
		}
		return []core.ToolSpec{tool("Read", "Reads.", strings.Replace(read, from, to, 1)), began[1], began[2]}
	}
	for _, c := range []struct {
		name string
		now  []core.ToolSpec
		want bool
	}{
		{"the same", began, true},
		{"in another order", []core.ToolSpec{began[1], began[2], began[0]}, true},
		{"none", nil, false},
		{"one taken away", began[1:], false},
		{"one described anew", []core.ToolSpec{tool("Read", "Reads a file.", read), began[1], began[2]}, true},
		{"spaces", change(`"type":"array"`, `"type": "array"`), true},
		{"the arguments described anew", change("What to read.", "What it reads."), true},
		{"an argument described anew", change("A file.", "A file's path."), true},
		{"an argument no longer described", change(`,"description":"A file."`, ""), true},
		{"an argument within an argument described anew", change("Which.", "Which kind."), true},
		{"one of the forms of an argument described anew", change("How many.", "How many lines."), true},
		{"a new tool", append(slices.Clone(began), tool("Look", "Looks.", `{}`)), false},
		{"another name", []core.ToolSpec{tool("read", "Reads.", read), began[1], began[2]}, false},
		{"a new argument", change(`"properties":{"path"`, `"properties":{"from":{"type":"integer"},"path"`), false},
		{"a new argument named description", change(`"properties":{"path"`, `"properties":{"description":{"type":"string"},"path"`), false},
		{"an argument gone", change(`"path":{"type":"string","description":"A file."},`, ""), false},
		{"an argument of another type", change(`"path":{"type":"string"`, `"path":{"type":"integer"`), false},
		{"an argument that is no longer required", change(`,"required":["path"]`, ""), false},
		{"another value to give, by its description", change(`{"description":"plain"}`, `{"description":"fancy"}`), false},
		{"another limit, by one in a number that is large", change("9007199254740993", "9007199254740992"), false},
		{"another choice within an argument", change(`"code"`, `"data"`), false},
		{"a schema that is not JSON, changed", []core.ToolSpec{began[0], began[1], tool("Odd", "Odd.", `not JSON either`)}, false},
	} {
		if got := SameCalls(began, c.now); got != c.want {
			t.Errorf("%s: SameCalls is %v, want %v", c.name, got, c.want)
		}
		if got := SameCalls(c.now, began); got != c.want {
			t.Errorf("%s, the other way round: SameCalls is %v, want %v", c.name, got, c.want)
		}
	}
	if string(began[0].InputSchema) != read {
		t.Errorf("a comparison changed a schema: %s", began[0].InputSchema)
	}
}

// A new tool that can wait is left out of a prompt that began without it, and
// any other tool is not.
func TestArrived(t *testing.T) {
	read, look, wait := core.ToolSpec{Name: "Read"}, core.ToolSpec{Name: "Look"}, core.ToolSpec{Name: "Wait", CanWait: true}
	now := []core.ToolSpec{read, wait, look}
	for _, c := range []struct{ shown, want []core.ToolSpec }{
		{[]core.ToolSpec{read}, []core.ToolSpec{read, look}},
		{[]core.ToolSpec{read, {Name: "Wait"}}, now}, // (as a kept header has it)
		{nil, []core.ToolSpec{read, look}},
	} {
		if got := Arrived(c.shown, now); !SameTools(got, c.want) {
			t.Errorf("of a prompt that began with %v: %v, want %v", c.shown, got, c.want)
		}
	}
	if !SameTools(now, []core.ToolSpec{read, wait, look}) {
		t.Errorf("the list itself was changed: %v", now)
	}
}
