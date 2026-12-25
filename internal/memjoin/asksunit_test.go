package memjoin

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
)

// What a hidden prompt that starts a turn makes due for the check of the
// person's asks (asks.go): the session's own work while the person is
// away, the pressed ones, neither one that waits nor one set aside; the
// news that something run beside the work has ended, the asks in progress,
// which may have waited for it; anything else, none.
func TestTurnsThatTouchTheAsks(t *testing.T) {
	b := newBench(t, Options{}, nil)
	set := func() {
		b.j.mu.Lock()
		// (One that waits on the person is not checked when something that ran
		// ends: their word is what it waits on, and they type that.)
		b.j.asks.open = []askRecord{{Name: "asked-wait", Waits: true, On: "bg4"}, {Name: "asked-held", Waits: true, On: onUser}, {Name: "asked-plain"}, {Name: "asked-tried", Tries: maxTries}}
		b.j.mu.Unlock()
	}
	due := func() []string {
		b.j.mu.Lock()
		defer b.j.mu.Unlock()
		var out []string
		for _, r := range b.j.asks.open {
			if r.Due {
				out = append(out, r.Name)
			}
		}
		return out
	}
	for _, c := range []struct {
		source string
		hidden bool
		want   string
	}{
		{app.SourceAway, true, "asked-plain"},
		{app.SourceTaskNotification, true, "asked-wait"},
		{"monitor", true, ""},
		{"cron", false, ""},
	} {
		set()
		info := agent.LineInfo{Prompt: agent.Prompt{Text: "a note", Hidden: c.hidden, Source: c.source}}
		if _, err := b.c.PromptLines[0](context.Background(), info); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(due(), " "); got != c.want {
			t.Errorf("a prompt of %q made %q due, want %q", c.source, got, c.want)
		}
	}
}

// The person's next prompt presses their asks again: one set aside after
// three tries counts from none and is taken up by the session's own work
// again, and one that waits, maybe on their answer, is checked as the turn
// ends.
func TestTypingPressesTheAsksAgain(t *testing.T) {
	b := newBench(t, Options{}, nil)
	typed := func(text string) {
		t.Helper()
		if _, err := b.c.PromptLines[0](context.Background(), agent.LineInfo{Prompt: agent.Prompt{Text: text}}); err != nil {
			t.Fatal(err)
		}
	}
	typed("make the banner red")
	typed("write bye to notes.txt")
	b.j.mu.Lock()
	if len(b.j.asks.open) != 2 {
		b.j.mu.Unlock()
		t.Fatalf("asks filed: %+v", b.j.asks.open)
	}
	b.j.asks.open[0].Due, b.j.asks.open[0].Waits = false, true
	b.j.asks.open[1].Due, b.j.asks.open[1].Tries = false, maxTries
	waits, tried := b.j.asks.open[0].Name, b.j.asks.open[1].Name
	b.j.mu.Unlock()
	if got := b.j.awayAsks(); len(got) != 0 {
		t.Errorf("asks the session's own work takes while one waits and one is set aside: %+v", got)
	}

	typed("are you there?")
	b.j.mu.Lock()
	open := slices.Clone(b.j.asks.open)
	b.j.mu.Unlock()
	if len(open) != 3 || open[0].Name != waits || !open[0].Due || open[1].Name != tried || open[1].Tries != 0 || open[1].Due || !open[2].Due {
		t.Errorf("the asks after the person typed again: %+v", open)
	}
	var names []string
	for _, a := range b.j.awayAsks() {
		names = append(names, a.Name)
	}
	if want := []string{tried, open[2].Name}; !slices.Equal(names, want) {
		t.Errorf("the asks the session's own work takes: %q, want %q", names, want)
	}
}

// The review of a close is read where GLM-4.7-Flash left out the opening
// quote of its reason, or its key (spec/DECISIONS.md item 500): its answers
// in the benchmark of 23 December 2026. An answer that says no "ok", or two,
// is read as before, or not at all.
func TestLooseVerdictsAreRead(t *testing.T) {
	for _, c := range []struct {
		text string
		want verdict
		read bool
	}{
		{`{"ok": true, "reason": the agent listed the specific bugs in the result"}`, verdict{ok: true, reason: "the agent listed the specific bugs in the result"}, true},
		{`{"ok": true, "reason": the agent edited discount.go to change qty/x*y to qty/(x+y)*y, which matches the todo's claim}`, verdict{ok: true, reason: "the agent edited discount.go to change qty/x*y to qty/(x+y)*y, which matches the todo's claim"}, true},
		{`{"ok": false, "the result says the fix is done but the todo's work is not shown: it changed only the test"}`, verdict{reason: "the result says the fix is done but the todo's work is not shown: it changed only the test"}, true},
		{"The verdict:\n```json\n{ \"ok\" : false, \"reason\" : \"the test \"TestStack\" was not run\" }\n```", verdict{reason: `the test "TestStack" was not run`}, true},
		{`{"ok": false, "reason": "the test was not run"}`, verdict{reason: "the test was not run"}, true},
		{`{"ok": true}`, verdict{ok: true}, true},
		{`{"ok": true, "basis": "user", "reason": "they said so"}`, verdict{ok: true, basis: "user", reason: "they said so"}, true},
		{`{"ok": true, "basis": "user", "reason": they said "that is fine"}`, verdict{ok: true, basis: "user", reason: `they said "that is fine`}, true},
		{`{"ok": true, "reason": the first} or {"ok": false, "reason": the second}`, verdict{}, false},
		{`{"ok": true, "reason": cut off here`, verdict{}, false},
		{`{"ok": truest, "reason": no such word}`, verdict{}, false},
		{`{"verdict": "ok", reason: true}`, verdict{}, false},
		{`I think it is probably fine.`, verdict{}, false},
	} {
		if got, read := readVerdict(c.text); got != c.want || read != c.read {
			t.Errorf("readVerdict(%s) = %+v, %v; want %+v, %v", c.text, got, read, c.want, c.read)
		}
	}
}

// The check's answer is read by name, and by place when a small model
// copied a name loosely and gave one entry for each ask; a verdict in other
// words is read as one of the four, and one that is none of them leaves its
// ask to be checked again.
func TestAskVerdictsAreRead(t *testing.T) {
	judged := []askJudged{{rec: askRecord{Name: "asked-fix-typo"}}, {rec: askRecord{Name: "asked-why-ci-red"}}}
	got, err := readVerdicts(`Here: {"asks": [{"name": "asked-fix-typo", "verdict": "Not_Done", "reason": "no edit"}, {"name": "why ci red", "verdict": "answered", "reason": "it says why"}]}`, judged, nil)
	if err != nil || got["asked-fix-typo"] != (askVerdict{verdict: verdictNotDone, reason: "no edit"}) || got["asked-why-ci-red"] != (askVerdict{verdict: verdictAnswered, reason: "it says why"}) {
		t.Errorf("two entries, one by name and one by place: %+v, %v", got, err)
	}
	beside := []string{"bg2 (the build)"}
	got, err = readVerdicts(`{"name": "x", "verdict": "waiting", "waits_on": "bg2", "reason": "the build runs"}`, judged[:1], beside)
	if err != nil || got["asked-fix-typo"] != (askVerdict{verdict: verdictWaits, reason: "the build runs", on: "bg2"}) {
		t.Errorf("one entry, without the list: %+v, %v", got, err)
	}
	got, err = readVerdicts(`{"asks": [{"name": "asked-fix-typo", "verdict": "maybe"}, {"name": "asked-why-ci-red", "verdict": "done", "reason": "shown"}]}`, judged, nil)
	if err != nil || len(got) != 1 || got["asked-why-ci-red"].verdict != verdictDone {
		t.Errorf("a verdict that is none of the four: %+v, %v", got, err)
	}
	if _, err := readVerdicts(`I think both are fine.`, judged, nil); err == nil {
		t.Error("an answer with no JSON was read")
	}
	// One message, and an entry for each who spoke, as gpt-oss-120b answers
	// now and then (spec/DECISIONS.md item 500): the user's is the message's.
	for _, names := range [][2]string{{"the user", "the agent"}, {"user-request", "agent-report"}} {
		text := `{"asks":[{"name":"` + names[0] + `","verdict":"done","waits_on":"","reason":"all tests passed"},{"name":"` + names[1] + `","verdict":"answered","waits_on":"","reason":"it reported"}],"goes_on":"","work":"","by":"none"}`
		got, err = readVerdicts(text, judged[:1], nil)
		if err != nil || len(got) != 1 || got["asked-fix-typo"] != (askVerdict{verdict: verdictDone, reason: "all tests passed"}) {
			t.Errorf("one message, and entries for %q: %+v, %v", names, got, err)
		}
		// The same beside a message the turn did not touch, which gets no
		// verdict by it.
		got, err = readVerdicts(text, []askJudged{{rec: askRecord{Name: "asked-old"}, heard: true}, judged[0]}, nil)
		if err != nil || len(got) != 1 || got["asked-fix-typo"].verdict != verdictDone {
			t.Errorf("one message and an untouched one, and entries for %q: %+v, %v", names, got, err)
		}
	}
	// Two for the user, one that may be the message's by a name copied
	// loosely, or two messages judged: which is meant is not known.
	for _, other := range []string{"user", "fix typo"} {
		if got, err := readVerdicts(`{"asks":[{"name":"the user","verdict":"done"},{"name":"`+other+`","verdict":"not done"}]}`, judged[:1], nil); err == nil {
			t.Errorf("one message, and entries for the user and %q: %+v", other, got)
		}
	}
	for _, more := range []string{``, `,{"name":"the tests","verdict":"done"}`} {
		if got, err := readVerdicts(`{"asks":[{"name":"the user","verdict":"done"},{"name":"the agent","verdict":"answered"}`+more+`]}`, judged, nil); err == nil {
			t.Errorf("two messages, and an entry for each who spoke%s: %+v", more, got)
		}
	}
	// One of the two by its name all the same, and an ask that is about an
	// agent by its place.
	got, err = readVerdicts(`{"asks":[{"name":"asked-why-ci-red","verdict":"answered"},{"name":"user","verdict":"done"},{"name":"assistant","verdict":"done"}]}`, judged, nil)
	if err != nil || len(got) != 1 || got["asked-why-ci-red"].verdict != verdictAnswered {
		t.Errorf("one of two messages by its name, and an entry for each who spoke: %+v, %v", got, err)
	}
	about := []askJudged{{rec: askRecord{Name: "asked-agent-docs"}}, {rec: askRecord{Name: "asked-user-login"}}}
	got, err = readVerdicts(`{"asks":[{"name":"agent docs","verdict":"done"},{"name":"asked-user-login","verdict":"not done"}]}`, about, nil)
	if err != nil || got["asked-agent-docs"].verdict != verdictDone || got["asked-user-login"].verdict != verdictNotDone {
		t.Errorf("asks about an agent and a user: %+v, %v", got, err)
	}
	// In progress, waiting on nothing that is there, is not done
	// (spec/DECISIONS.md item 455); on the user, it is in progress.
	got, err = readVerdicts(`{"asks": [{"name": "asked-fix-typo", "verdict": "in progress", "waits_on": "bg7", "reason": "the build runs."}, {"name": "asked-why-ci-red", "verdict": "in progress", "waits_on": "user", "reason": "it asked which job"}]}`, judged, beside)
	if want := (askVerdict{verdict: verdictNotDone, reason: waitsOnNothing + "the build runs)"}); err != nil || got["asked-fix-typo"] != want || got["asked-why-ci-red"] != (askVerdict{verdict: verdictWaits, reason: "it asked which job", on: onUser}) {
		t.Errorf("in progress on what is not running, and on the user: %+v, %v", got, err)
	}
	got, err = readVerdicts(`{"asks": [{"name": "asked-fix-typo", "verdict": "in progress", "reason": "it will do it next"}]}`, judged[:1], beside)
	if err != nil || got["asked-fix-typo"].verdict != verdictNotDone {
		t.Errorf("in progress, naming nothing it waits on: %+v, %v", got, err)
	}
}
