package memjoin

import (
	"context"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
)

// What a hidden prompt that starts a turn makes due for the check of the
// person's asks (asks.go): the session's own work while the person is
// away, every open ask; the news that something run beside the work has
// ended, the asks in progress, which may have waited for it; anything
// else, none.
func TestTurnsThatTouchTheAsks(t *testing.T) {
	b := newBench(t, Options{}, nil)
	set := func() {
		b.j.mu.Lock()
		b.j.asks.open = []askRecord{{Name: "asked-wait", Waits: true}, {Name: "asked-plain"}}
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
		{app.SourceAway, true, "asked-wait asked-plain"},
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

// The check's answer is read by name, and by place when a small model
// copied a name loosely and gave one entry for each ask; a verdict in other
// words is read as one of the four, and one that is none of them leaves its
// ask to be checked again.
func TestAskVerdictsAreRead(t *testing.T) {
	judged := []askJudged{{rec: askRecord{Name: "asked-fix-typo"}}, {rec: askRecord{Name: "asked-why-ci-red"}}}
	got, err := readVerdicts(`Here: {"asks": [{"name": "asked-fix-typo", "verdict": "Not_Done", "reason": "no edit"}, {"name": "why ci red", "verdict": "answered", "reason": "it says why"}]}`, judged)
	if err != nil || got["asked-fix-typo"] != (askVerdict{verdictNotDone, "no edit"}) || got["asked-why-ci-red"] != (askVerdict{verdictAnswered, "it says why"}) {
		t.Errorf("two entries, one by name and one by place: %+v, %v", got, err)
	}
	got, err = readVerdicts(`{"name": "x", "verdict": "waiting", "reason": "the build runs"}`, judged[:1])
	if err != nil || got["asked-fix-typo"] != (askVerdict{verdictWaits, "the build runs"}) {
		t.Errorf("one entry, without the list: %+v, %v", got, err)
	}
	got, err = readVerdicts(`{"asks": [{"name": "asked-fix-typo", "verdict": "maybe"}, {"name": "asked-why-ci-red", "verdict": "done", "reason": "shown"}]}`, judged)
	if err != nil || len(got) != 1 || got["asked-why-ci-red"].verdict != verdictDone {
		t.Errorf("a verdict that is none of the four: %+v, %v", got, err)
	}
	if _, err := readVerdicts(`I think both are fine.`, judged); err == nil {
		t.Error("an answer with no JSON was read")
	}
}
