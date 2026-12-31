package memjoin

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/transcript"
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
// in the benchmark of 23 December 2026. A yes is read in no other form, and a no
// however it goes on, but for {"ok": true|false, …}, which is neither. The last
// verdict as it was asked for, JSON with a reason, comes before any of these.
func TestLooseVerdictsAreRead(t *testing.T) {
	for _, c := range []struct {
		text string
		want verdict
		read bool
	}{
		{`{"ok": true, "reason": the agent listed the specific bugs in the result"}`, verdict{ok: true, reason: "the agent listed the specific bugs in the result"}, true},
		{`{"ok": true, "reason": the agent edited discount.go to change qty/x*y to qty/(x+y)*y, which matches the todo's claim}`, verdict{ok: true, reason: "the agent edited discount.go to change qty/x*y to qty/(x+y)*y, which matches the todo's claim"}, true},
		{`{"ok": false, "the result says the fix is done but the todo's work is not shown: it changed only the test"}`, verdict{reason: "the result says the fix is done but the todo's work is not shown: it changed only the test"}, true},
		{`{"ok": true, "the result shows the topo package was implemented, and the final go test ./topo passed"}`, verdict{ok: true, reason: "the result shows the topo package was implemented, and the final go test ./topo passed"}, true},
		{"```json\n{ \"ok\" : false, \"reason\" : \"the test \"TestStack\" was not run\" }\n```", verdict{reason: `the test "TestStack" was not run`}, true},
		{`{"ok": false, "reason": "the test was not run"}`, verdict{reason: "the test was not run"}, true},
		{`{"ok": true}`, verdict{ok: true}, true},
		{`{"ok": true, "basis": "user", "reason": "they said so"}`, verdict{ok: true, basis: "user", reason: "they said so"}, true},
		{`{"ok": true, "basis": "user", "reason": they said "that is fine"}`, verdict{ok: true, basis: "user", reason: `they said "that is fine`}, true},
		{`{"ok": true, "reason": the first} or {"ok": false, "reason": the second}`, verdict{}, false},
		{`{"ok": true, "reason": cut off here`, verdict{}, false},
		{`{"ok": truest, "reason": no such word}`, verdict{}, false},
		{`I am to answer {"ok": true|false, "reason": "..."}. The tests were never run, so the close is not shown.`, verdict{}, false},
		{`{"ok": true/false, "reason": "..."}: no, the tests were never run.`, verdict{}, false},
		{`{"ok": true or false, "reason": the tests were never run}`, verdict{}, false},
		{`The form is {"ok": true|false, "reason": "..."}; mine: {"ok": false, "reason": "not run"}`, verdict{reason: "not run"}, true},
		{`{"ok": yes, "reason": "the handler now prints {"ok": false, "error": "no such file"} as the todo asked"}`, verdict{}, false},
		{`{"verdict": "shown", "reason": "a missing file now gives {'ok': false}, as asked"}`, verdict{}, false},
		{`{"ok": false, "reason": "the handler still returns {"ok": true} for a missing file"}`, verdict{reason: `the handler still returns {"ok": true} for a missing file`}, true},
		{`{"ok": false, "missing: the test's output"}`, verdict{reason: "missing: the test's output"}, true},
		{`{"ok": false} since {"error": ...} was all the test printed`, verdict{reason: `since {"error": ...} was all the test printed`}, true},
		{"The body of func Pick() {} is unchanged.\n{\"ok\": false, \"reason\": \"Pick still returns 0\"}", verdict{reason: "Pick still returns 0"}, true},
		{"func Pick() int { return 0 } is gone. {\"ok\": true, \"reason\": \"Pick returns the first\"}", verdict{ok: true, reason: "Pick returns the first"}, true},
		{`{"ok": false, "why": the tests were never run}`, verdict{reason: `why": the tests were never run`}, true},
		{"{\"ok\": false, \"reason\": \"no test was run\"}\nWait, go test ran and passed. Corrected:\n{\"ok\": true, \"reason\": \"go test passed\"}", verdict{ok: true, reason: "go test passed"}, true},
		{`I answer {"ok": false, "reason": "..."} when the work is not shown. It is shown: {"ok": true, "reason": "the test passed"}`, verdict{ok: true, reason: "the test passed"}, true},
		{`A missing file gives {"ok": false}, as asked. {"ok": true, "reason": "its test passed"}`, verdict{ok: true, reason: "its test passed"}, true},
		{`{"ok": false, "reason": "a missing file still passes", "printed": {"ok": true, "reason": "it is there"}}`, verdict{reason: "a missing file still passes"}, true},
		{"The handler returns { ok: false, error: \"no such file\" } now, as asked.\n{\"ok\": true, \"reason\": \"TestMissing passed\"}", verdict{ok: true, reason: "TestMissing passed"}, true},
		{`Reply{OK: false, Err: "no such file"} is there. {"ok": true, "reason": "TestMissing passed"}`, verdict{ok: true, reason: "TestMissing passed"}, true},
		{`I answer {"ok": false, "reason": ...} when the work is not shown. {"ok": true, "reason": "the test passed"}`, verdict{ok: true, reason: "the test passed"}, true},
		{`It should return { ok: true }, and no test was run. {"ok": false, "reason": "no test was run"}`, verdict{reason: "no test was run"}, true},
		{"{\"ok\": false, \"reason\": \"no curl was run\"}\nThe expected body {\"ok\":true} is in no tool's output.", verdict{reason: "no curl was run"}, true},
		{"{\"ok\": false, \"reason\": \"no curl was run\"}\nThe expected body {\"ok\": true, \"id\": ...} is in no tool's output.", verdict{reason: "no curl was run"}, true},
		{"{\"ok\": true, \"reason\": \"curl shows it\"}\nThe body {\"ok\":false,\"error\":\"no such file\"} is what the todo asked for.", verdict{ok: true, reason: "curl shows it"}, true},
		{`The handler returns {"ok": true}, and the test wants {"ok": false}.`, verdict{}, false},
		{`{"ok": false "reason": "the test was not run"}`, verdict{reason: "the test was not run"}, true},
		{"{\"ok\": false\n\"the test was not run\"}", verdict{reason: "the test was not run"}, true},
		{`{"ok": false (partly), the test was not run}`, verdict{reason: "(partly), the test was not run"}, true},
		{`{"ok": false`, verdict{}, true},
		{`{"ok": false, "reason": README.md was read and still says color, as func Pick() {} does"}`, verdict{reason: "README.md was read and still says color, as func Pick() {} does"}, true},
		{`{"ok": false, "the fix returns map[string]int{} and no test of it was run"}`, verdict{reason: "the fix returns map[string]int{} and no test of it was run"}, true},
		{`{"ok": false, "reason": "the tool returned {"error": "no such file"}, so nothing was edited"}`, verdict{reason: `the tool returned {"error": "no such file"}, so nothing was edited`}, true},
		{"README.md was only read.\n{\"ok\": false, \"reason\": README.md still says color\"}", verdict{reason: "README.md still says color"}, true},
		{`{"ok": false, "reason": "README.md still says color"} (The todo's work, {color -> colour}, is not shown.)`, verdict{reason: "README.md still says color"}, true},
		{`{"ok": false, "basis": "conversation", "reason": "the test was not r`, verdict{reason: "the test was not r"}, true},
		{`{"ok": false, true positives were not counted}`, verdict{reason: "true positives were not counted"}, true},
		{`{"ok": "false", "reason": "not run"}`, verdict{reason: "not run"}, true},
		{`{"ok": false, "reason": ["not run", "not shown"]}`, verdict{reason: `["not run", "not shown"]`}, true},
		{`{'ok': False, 'reason': 'not run'}`, verdict{reason: "not run"}, true},
		{`{ok: false, reason: not run}`, verdict{reason: "not run"}, true},
		{`{"ok": "true", "reason": "it is shown"}`, verdict{}, false},
		{`{"ok": true, "reason": ["it is shown"]}`, verdict{ok: true, reason: `["it is shown"]`}, true},
		{`{"ok": true, false, "the tests were not run"}`, verdict{}, false},
		{`{"ok": true, "ok": false, the tests were not run}`, verdict{}, false},
		{`{"ok": true, "ok" = false}`, verdict{}, false},
		{`{"ok": true, "basis": "conversation" or "user"}`, verdict{}, false},
		{`{"ok": true, it is shown}`, verdict{}, false},
		{`It looks ok: false alarms are gone.`, verdict{}, false},
		{`{"ok": true, "ok": false, "reason": the tests were not run}`, verdict{}, false},
		{`{"ok": true, "reason": "no: {"ok" : false}"}`, verdict{}, false},
		{`{"ok": true, "reason": it is shown, ok: false}`, verdict{}, false},
		{`{"ok": true} or {"ok": false, "reason": "..."}? The tests were never run.`, verdict{reason: "..."}, true},
		{`I would say {"ok": true, "reason": it is shown} only if the tests had been run, and they were not.`, verdict{}, false},
		{`I would say {"ok": true, "reason": it is shown}`, verdict{}, false},
		{`The form is {"ok": true, "reason": "..."}; mine: {"OK": false, "reason": "not run"}`, verdict{reason: "not run"}, true},
		{`{"ok": true, "basis": "conversation" or "user", "reason": "..."}`, verdict{}, false},
		{`{"ok": true, "basis": "conversation" or "user", "reason": "..."} is for a goal that is met. This one is not.`, verdict{}, false},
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
	// Names copied loosely say which is meant, in whatever order they come, and
	// that of a message the turn did not touch (asked-old-deploy) is no other's.
	old := askJudged{rec: askRecord{Name: "asked-old-deploy"}, heard: true}
	for _, c := range []struct {
		judged     []askJudged
		entries    string
		typo, ci   string
		unreadable bool
	}{
		{judged, `{"name":"why ci red","verdict":"answered"},{"name":"fix typo","verdict":"not done"}`, verdictNotDone, verdictAnswered, false},
		{judged, `{"name":"the user","verdict":"done"},{"name":"fix typo","verdict":"not done"}`, verdictNotDone, verdictDone, false},
		{[]askJudged{judged[0], old}, `{"name":"old deploy","verdict":"done"},{"name":"fix typo","verdict":"not done"}`, verdictNotDone, "", false},
		{[]askJudged{judged[0], old}, `{"name":"first","verdict":"not done"},{"name":"second","verdict":"done"}`, verdictNotDone, "", false},
		{[]askJudged{judged[0], old}, `{"name":"old deploy","verdict":"done"}`, "", "", true},
		{[]askJudged{judged[0], old}, `{"name":"x","verdict":"done"}`, verdictDone, "", false},
	} {
		got, err := readVerdicts(`{"asks":[`+c.entries+`]}`, c.judged, nil)
		if (err != nil) != c.unreadable || got["asked-fix-typo"].verdict != c.typo || got["asked-why-ci-red"].verdict != c.ci || got["asked-old-deploy"].verdict != "" {
			t.Errorf("entries %s: %+v, %v", c.entries, got, err)
		}
	}
	got, err = readVerdicts(`{"asks":[{"name":"the deploy script","verdict":"done"},{"name":"asked-old-deploy","verdict":"not done"}]}`, []askJudged{judged[0], old}, nil)
	if err != nil || got["asked-fix-typo"].verdict != verdictDone || got["asked-old-deploy"].verdict != verdictNotDone {
		t.Errorf("an entry like an untouched message that has its own: %+v, %v", got, err)
	}
	got, err = readVerdicts(`{"asks":[{"name":"message 1","verdict":"done"},{"name":"message 2","verdict":"not done"}]}`, []askJudged{{rec: askRecord{Name: "asked-continue-2"}}, judged[0]}, nil)
	if err != nil || got["asked-continue-2"].verdict != verdictDone || got["asked-fix-typo"].verdict != verdictNotDone {
		t.Errorf("entries named for their places: %+v, %v", got, err)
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
	for _, names := range [][2]string{{"the user", "the agent"}, {"user-request", "agent-report"}, {"the user's message", "the agent's reply"}, {"user prompt", "agent's work"}, {"the user's word to the agent", "the agent's word to the user"}, {"the user's request to fix the typo", "the agent's reply"}} {
		text := `{"asks":[{"name":"` + names[0] + `","verdict":"done","waits_on":"","reason":"all tests passed"},{"name":"` + names[1] + `","verdict":"answered","waits_on":"","reason":"it reported"}],"goes_on":"","work":"","by":"none"}`
		got, err = readVerdicts(text, judged[:1], nil)
		if err != nil || len(got) != 1 || got["asked-fix-typo"] != (askVerdict{verdict: verdictDone, reason: "all tests passed"}) {
			t.Errorf("one message, and entries for %q: %+v, %v", names, got, err)
		}
		// The same beside a message the turn did not touch, which gets no
		// verdict by it.
		got, err = readVerdicts(text, []askJudged{judged[0], {rec: askRecord{Name: "asked-old"}, heard: true}}, nil)
		if err != nil || len(got) != 1 || got["asked-fix-typo"].verdict != verdictDone {
			t.Errorf("one message and an untouched one, and entries for %q: %+v, %v", names, got, err)
		}
	}
	what := askJudged{rec: askRecord{Name: "asked-what-s-wrong"}}
	got, err = readVerdicts(`{"asks":[{"name":"the user's message","verdict":"done"},{"name":"the agent's reply","verdict":"answered"}]}`, []askJudged{what}, nil)
	if err != nil || got["asked-what-s-wrong"].verdict != verdictDone {
		t.Errorf("a message with an s of its own, and entries for who spoke: %+v, %v", got, err)
	}
	// Two for the user, one that may be the message's by a name copied
	// loosely, two for the agent, or two messages judged: which is meant is not
	// known.
	for _, names := range [][2]string{{"the user", "user"}, {"the user", "fix typo"}, {"reply to the user", "the agent's work"}} {
		if got, err := readVerdicts(`{"asks":[{"name":"`+names[0]+`","verdict":"done"},{"name":"`+names[1]+`","verdict":"not done"}]}`, judged[:1], nil); err == nil {
			t.Errorf("one message, and entries for %q: %+v", names, got)
		}
	}
	for _, asks := range [][2]string{{"asked-fix-typo", "asked-why-ci-red"}, {"asked-fix-the-user-form", "asked-why-ci-red"}, {"asked-agent-docs", "asked-user-request"}} {
		two := []askJudged{{rec: askRecord{Name: asks[0]}}, {rec: askRecord{Name: asks[1]}}}
		for _, entries := range []string{`"the user","verdict":"done"},{"name":"the agent"`, `"user-request","verdict":"done"},{"name":"agent-report"`, `"the user's messages","verdict":"not done"},{"name":"the agent's reply"`, `"user-prompts","verdict":"not done"},{"name":"agent-response"`, `"the user","verdict":"done"},{"name":"the tests","verdict":"done"},{"name":"the agent"`} {
			if got, err := readVerdicts(`{"asks":[{"name":`+entries+`,"verdict":"answered"}]}`, two, nil); err == nil {
				t.Errorf("messages %q, and entries for who spoke (%s): %+v", asks, entries, got)
			}
		}
	}
	// One entry for one message is that message's, whatever it is called, and
	// so are two of the user's for two.
	if got, err := readVerdicts(`{"asks":[{"name":"the agent","verdict":"done"}]}`, judged[:1], nil); err != nil || got["asked-fix-typo"].verdict != verdictDone {
		t.Errorf("one message, and one entry, for the agent: %+v, %v", got, err)
	}
	if got, err := readVerdicts(`{"asks":[{"name":"the user","verdict":"done"},{"name":"the user","verdict":"answered"}]}`, judged, nil); err != nil || got["asked-fix-typo"].verdict != verdictDone || got["asked-why-ci-red"].verdict != verdictAnswered {
		t.Errorf("two messages, and two entries for the user: %+v, %v", got, err)
	}
	// One of the two by its name all the same, and an ask that is about an
	// agent by its place.
	got, err = readVerdicts(`{"asks":[{"name":"asked-why-ci-red","verdict":"answered"},{"name":"user","verdict":"done"},{"name":"assistant","verdict":"done"}]}`, judged, nil)
	if err != nil || len(got) != 1 || got["asked-why-ci-red"].verdict != verdictAnswered {
		t.Errorf("one of two messages by its name, and an entry for each who spoke: %+v, %v", got, err)
	}
	for name, entry := range map[string]string{"asked-write-agent-test": "agent tests", "asked-restart-the-agent": "agent-restarted", "asked-show-the-agents-report": "agent report"} {
		two := []askJudged{{rec: askRecord{Name: name}}, judged[1]}
		got, err := readVerdicts(`{"asks":[{"name":"`+entry+`","verdict":"done"},{"name":"why-ci-was-red","verdict":"answered"}]}`, two, nil)
		if err != nil || got[name].verdict != verdictDone || got["asked-why-ci-red"].verdict != verdictAnswered {
			t.Errorf("%s called %q beside another: %+v, %v", name, entry, got, err)
		}
	}
	about := []askJudged{{rec: askRecord{Name: "asked-agent-docs"}}, {rec: askRecord{Name: "asked-user-login"}}}
	for _, second := range []string{"asked-user-login", "user login"} {
		got, err = readVerdicts(`{"asks":[{"name":"agent docs","verdict":"done"},{"name":"`+second+`","verdict":"not done"}]}`, about, nil)
		if err != nil || got["asked-agent-docs"].verdict != verdictDone || got["asked-user-login"].verdict != verdictNotDone {
			t.Errorf("asks about an agent and a user, the second called %q: %+v, %v", second, got, err)
		}
	}
	if got, err := readVerdicts(`{"asks":[{"name":"the user","verdict":"done"},{"name":"agent docs","verdict":"not done"}]}`, about[:1], nil); err == nil {
		t.Errorf("an ask about an agent, and entries for the user and for it by a loose name: %+v", got)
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

// Giving up what a rewind took back is told as no news only when mem had
// none before it: another's change made since the session last spoke is still
// news, for the next prompt's <mem> block to tell (dropTaken, newsSince).
func TestDropTakenKeepsEarlierNews(t *testing.T) {
	for _, news := range []bool{false, true} {
		t.Run(map[bool]string{false: "no news", true: "news"}[news], func(t *testing.T) {
			b := newBench(t, Options{}, nil)
			j, ctx := b.join(), context.Background()
			if _, err := b.ts.Append(transcript.PromptEntry("make the logo blue")); err != nil {
				t.Fatal(err)
			}
			j.fileAsk(ctx, "make the logo blue", "p1")
			if news {
				// Another session files a message of its own, a second on
				// (mem's times are whole seconds): no message of this
				// session's comes after it.
				time.Sleep(1100 * time.Millisecond)
				client, err := j.vms.Get()
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := client.FileAsk(ctx, j.project, "another-session", "water the plants", time.Now(), nil); err != nil {
					t.Fatal(err)
				}
				if since, _ := j.newsSince(); j.vms.MemChanged(j.project, j.id, since, false) == "" {
					t.Fatal("mem does not tell of the other session's change")
				}
			}
			j.mu.Lock()
			j.asks.taken, j.asks.open = j.asks.open, nil
			was := j.asks.wrote
			j.mu.Unlock()
			j.dropTaken(ctx)
			j.mu.Lock()
			bumped := j.asks.wrote.After(was)
			j.mu.Unlock()
			if bumped == news {
				t.Errorf("the giving up moved the time news is told from: %v", bumped)
			}
			if shown := b.mem(`println(mem.Show("asked-make-logo-blue"))`); !strings.Contains(shown, "its message was taken back") {
				t.Errorf("mem shows the ask so:\n%s", shown)
			}
		})
	}
}

// Which asks a rewind took back (takenBack): from every book since the one
// written as the first message cut went out, before it and before the
// prompts that went out with it, the newest record of each message the
// session typed that the conversation no longer holds, for mem to give up;
// and of one a branch took over from its source, the ask is let go but its
// todo is the source's. A todo an open ask has come to hold since (the same
// words again found it open) is that ask's.
func TestTakenBackAsks(t *testing.T) {
	prompt := func(id, session string) transcript.Entry {
		return transcript.Entry{Type: transcript.TypeUser, SessionID: session, Message: core.UserText(id),
			Extra: map[string]json.RawMessage{loopKey: json.RawMessage(`{"kind":"prompt","id":"` + id + `"}`)}}
	}
	book := func(open ...askRecord) transcript.Entry {
		raw, _ := json.Marshal(askBook{Open: open})
		return transcript.Entry{Type: transcript.TypeMeta, Key: metaAsks, Value: string(raw), SessionID: "s"}
	}
	a0 := askRecord{Name: "asked-zero", Prompt: "p0"}
	a1 := askRecord{Name: "asked-one", Prompt: "p1"}
	a2 := askRecord{Name: "asked-two", Prompt: "p2"}
	a2l := askRecord{Name: "asked-two-labelled", Prompt: "p2"}
	a3 := askRecord{Name: "asked-two-labelled", Prompt: "p3"}
	p0, p1, p2, p3 := prompt("p0", "source"), prompt("p1", "s"), prompt("p2", "s"), prompt("p3", "s")
	// Each message's book stands before it; p1's turn wrote none after it
	// (it failed), and p2's turn labelled its ask.
	all := []transcript.Entry{book(a0), p0, book(a0, a1), p1, book(a0, a1, a2), p2, book(a0, a1, a2l), {Type: transcript.TypeRewind, To: "x"}, book(a0, a3), p3}
	alive := []transcript.Entry{book(a0, a3), p3}
	var a askState
	a.load(alive)
	a.takenBack(all, alive, "s")
	if len(a.taken) != 1 || a.taken[0] != a1 {
		t.Errorf("taken back: %+v, want p1's alone (p2's todo is p3's now)", a.taken)
	}
	if len(a.open) != 1 || a.open[0] != a3 {
		t.Errorf("left open: %+v, want p3's alone", a.open)
	}

	// The newest record of a message, as it is labelled.
	var labelled askState
	labelled.load(alive[1:])
	labelled.takenBack(all, alive[1:], "s")
	if len(labelled.taken) != 2 || labelled.taken[1] != a2l {
		t.Errorf("with no open ask holding its todo, taken back: %+v, want p1's and p2's labelled record", labelled.taken)
	}

	// The last message alone cut, whose turn wrote no book after it: its ask
	// is in the book before it alone, which the rewind keeps.
	last := []transcript.Entry{book(a0), p0, book(a0, a1), p1, book(a0, a1, a2), p2, {Type: transcript.TypeRewind, To: "x"}}
	var one askState
	one.load(last[:5])
	one.takenBack(last, last[:5], "s")
	if len(one.taken) != 1 || one.taken[0] != a2 || len(one.open) != 2 {
		t.Errorf("the last message cut: taken back %+v, left open %+v", one.taken, one.open)
	}

	// Prompts that go out together have their books written first: p1's
	// stands before h, a hidden prompt that went out with it, which the
	// rewind keeps.
	h := prompt("h", "s")
	h.Extra[loopKey] = json.RawMessage(`{"kind":"prompt","id":"h","hidden":true}`)
	reply := transcript.AssistantEntry(core.Message{Blocks: []core.Block{core.Text("ok")}}, core.StopEndTurn)
	together := []transcript.Entry{book(a0), p0, reply, book(a0, a1), h, p1, {Type: transcript.TypeRewind, To: "x"}}
	var batch askState
	batch.load(together[:5])
	batch.takenBack(together, together[:5], "s")
	if len(batch.taken) != 1 || batch.taken[0] != a1 {
		t.Errorf("a message that went out with another: taken back %+v", batch.taken)
	}

	// A file with no rewind takes nothing back.
	var none askState
	none.takenBack(all[:7], alive, "s")
	if len(none.taken) != 0 {
		t.Errorf("with no rewind, taken back: %+v", none.taken)
	}
}
