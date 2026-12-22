package memjoin

import (
	"fmt"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// When an ask's frame may begin at the person's message (asklead.go): only
// for a message that began its own turn, filed by its own id, with nothing
// after it but looks and the message's own lines. Everything else lets the
// message go: a change, a command that moved the shell, a call the gate does
// not know, a line told once, a summary, a prompt the person did not type,
// another message, or a frame entered or left.
func TestAskLead(t *testing.T) {
	type step struct {
		e     agent.Entry
		looks bool // the gate's word on a result: it only looked
		known bool
	}
	typed := func(id string) step { return step{e: agent.Entry{Kind: agent.EntryPrompt, ID: id}} }
	look := step{e: agent.Entry{Kind: agent.EntryResult}, looks: true, known: true}
	for _, c := range []struct {
		name   string
		folded bool
		steps  []step
		want   string // the UUID the push of "asked-a" names, or ""
	}{
		{"looks", false, []step{typed("a"), look, look}, "u-a"},
		{"its own lines and mem's reminders", false, []step{typed("a"),
			{e: agent.Entry{Kind: agent.EntryNote, Prompt: "a", Source: srcMemLine}},
			{e: agent.Entry{Kind: agent.EntryNote, Source: srcReminder}},
			{e: agent.Entry{Kind: agent.EntryNote, Source: srcLargeStep}}, look}, "u-a"},
		{"typed into a running turn", true, []step{typed("a"), look}, ""},
		{"a change", false, []step{typed("a"), look, {e: agent.Entry{Kind: agent.EntryResult}, known: true}}, ""},
		{"a call the gate does not know", false, []step{typed("a"), {e: agent.Entry{Kind: agent.EntryResult}, looks: true}}, ""},
		{"a look that moved the shell", false, []step{typed("a"), {e: agent.Entry{Kind: agent.EntryResult, Result: core.ToolResult{Cwd: "/w/sub"}}, looks: true, known: true}}, ""},
		{"a line told once", false, []step{typed("a"), {e: agent.Entry{Kind: agent.EntryNote, Source: "background"}}}, ""},
		{"a summary", false, []step{typed("a"), {e: agent.Entry{Kind: agent.EntrySummary}}}, ""},
		{"a prompt the person did not type", false, []step{typed("a"), {e: agent.Entry{Kind: agent.EntryPrompt, ID: "h", Hidden: true, Source: "loop"}}}, ""},
		{"another message", false, []step{typed("a"), typed("b")}, ""},
		{"a hidden prompt before the message", false, []step{{e: agent.Entry{Kind: agent.EntryPrompt, ID: "h", Hidden: true, Source: "loop"}}, typed("a"), look}, "u-a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			j := &join{}
			// Both messages are filed as they go out, before either is
			// stored, as prompts made ready together are.
			j.fileLead(agent.LineInfo{ID: "a", Folded: c.folded}, "asked-a")
			j.fileLead(agent.LineInfo{ID: "b"}, "asked-b")
			for _, s := range c.steps {
				var written []transcript.Entry
				if s.e.Kind == agent.EntryPrompt {
					written = []transcript.Entry{{UUID: "u-" + s.e.ID}}
				}
				j.leadStored(s.e, written, app.Looked{Only: s.looks}, s.known)
			}
			if got := j.askedBy("asked-a"); got != c.want {
				t.Errorf("the push of asked-a names %q, want %q", got, c.want)
			}
			if got := j.askedBy("asked-other"); got != "" {
				t.Errorf("a push of another todo names %q", got)
			}
			j.endLead()
			if got := j.askedBy("asked-a"); got != "" {
				t.Errorf("after a frame was entered the push names %q", got)
			}
		})
	}
	// Prompts filed and never stored are let go.
	j := &join{}
	for i := range 3 * mostFiled {
		j.fileLead(agent.LineInfo{ID: fmt.Sprint(i)}, "asked")
	}
	if n := len(j.lead.filed); n > mostFiled {
		t.Errorf("%d filed prompts are kept", n)
	}
}
