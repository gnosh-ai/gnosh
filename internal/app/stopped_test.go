package app

import (
	"context"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// stopFile is a session file to write entries into through gnosh's own log,
// and the session that reads it.
type stopFile struct {
	t   *testing.T
	ts  *transcript.Session
	log *sessionLog
	l   *live
}

func newStopFile(t *testing.T) *stopFile {
	ts, err := transcript.New(t.TempDir()).Create("/work/app")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ts.Close() })
	return &stopFile{t: t, ts: ts, log: newSessionLog(ts, nil), l: &live{ts: ts, texts: prompt.Builtin()}}
}

func (f *stopFile) write(es ...agent.Entry) {
	f.t.Helper()
	var all []transcript.Entry
	for _, e := range es {
		all = append(all, f.log.encode(e)...)
	}
	if _, err := f.ts.AppendAll(all...); err != nil {
		f.t.Fatal(err)
	}
}

// lines is what goes with a prompt that goes out now: one the person typed,
// or with source, one gnosh sends for itself.
func (f *stopFile) lines(source string) []agent.Part {
	f.t.Helper()
	p := agent.Prompt{Text: "next"}
	if source != "" {
		p.Hidden, p.Source = true, source
	}
	parts, err := f.l.stoppedLines(context.Background(), agent.LineInfo{Prompt: p})
	if err != nil {
		f.t.Fatal(err)
	}
	return parts
}

func said(text string) []core.Block { return []core.Block{core.Text(text)} }

// thoughtEnds is gnosh's line after the thought the notice of a stop gives.
const thoughtEnds = prompt.Open + "Your thought ends there." + prompt.Close

func thought(text string, more ...core.Block) core.Message {
	return core.Message{Role: core.RoleAssistant, Blocks: append([]core.Block{{Type: core.BlockThinking, Text: text}}, more...)}
}

// After the person stops a reply, the next prompt tells the model so, ahead
// of its own words, and after gnosh's marker what the model had thought of
// the reply, which it is not sent otherwise; once, and not after a prompt
// has gone out since (spec/DECISIONS.md item 476).
func TestAStoppedReplyIsToldWithItsThought(t *testing.T) {
	f := newStopFile(t)
	f.write(
		agent.Entry{Kind: agent.EntryPrompt, ID: "p1", Turn: "t1", Blocks: said("why does it hang?")},
		agent.Entry{Kind: agent.EntryAssistant, Turn: "t1", Message: core.AssistantText("It waits on the port."), StopReason: core.StopEndTurn},
		agent.Entry{Kind: agent.EntryTurn, Turn: "t1", Reason: agent.EndCompleted},
	)
	if got := f.lines(""); got != nil {
		t.Fatalf("a reply that ended by itself is told as stopped: %+v", got)
	}

	// Stopped while it thought: the reply held the thought alone.
	f.write(
		agent.Entry{Kind: agent.EntryPrompt, ID: "p2", Turn: "t2", Blocks: said("look again")},
		agent.Entry{Kind: agent.EntryAssistant, Turn: "t2", Message: thought("the port is read twice, so"), StopReason: core.StopCancelled, Silent: true},
		agent.Entry{Kind: agent.EntryTurn, Turn: "t2", Reason: agent.EndStopped, Text: "the user stopped the turn"},
	)
	got := f.lines("")
	if len(got) != 1 || !got[0].Before || got[0].Source != StoppedSource {
		t.Fatalf("after a stop while it thought, the prompt carries %+v", got)
	}
	// gnosh's notice, the thought outside gnosh's marker, and gnosh's line
	// where the thought ends.
	marker, after, ok := strings.Cut(got[0].Text, prompt.Close)
	if !ok || !strings.Contains(marker, "The user stopped your reply here") || !strings.Contains(marker, "Go by what they say next") ||
		!strings.Contains(marker, "What you had thought until then follows") || strings.Contains(marker, "read twice") ||
		after != "\n\nthe port is read twice, so\n\n"+thoughtEnds {
		t.Fatalf("the notice of the stop is %q", got[0].Text)
	}
	if again := f.lines(""); again != nil {
		t.Errorf("a second prompt going out with it carries the notice again: %+v", again)
	}

	// Once a prompt has gone out, the stop is behind it.
	f.write(
		agent.Entry{Kind: agent.EntryNote, Turn: "t3", Source: StoppedSource, Prompt: "p3", Blocks: said(got[0].Text)},
		agent.Entry{Kind: agent.EntryPrompt, ID: "p3", Turn: "t3", Blocks: said("what did you mean by twice?")},
	)
	if got := f.lines(""); got != nil {
		t.Errorf("a stop a prompt has gone out after is told again: %+v", got)
	}

	// Stopped after its words began: the thought, which was cut off and
	// has no signature, is told too.
	f.write(
		agent.Entry{Kind: agent.EntryAssistant, Turn: "t3", Message: thought("check the flag parser", core.Text("The flag")), StopReason: core.StopCancelled},
		agent.Entry{Kind: agent.EntryTurn, Turn: "t3", Reason: agent.EndStopped, Text: "the user stopped the turn"},
	)
	if got := f.lines(""); len(got) != 1 || !strings.HasSuffix(got[0].Text, "\n\ncheck the flag parser\n\n"+thoughtEnds) {
		t.Errorf("after a stop in the middle of the words, the prompt carries %+v", got)
	}

	// Stopped before anything came: the stop alone.
	f.write(
		agent.Entry{Kind: agent.EntryPrompt, ID: "p4", Turn: "t4", Blocks: said("go on")},
		agent.Entry{Kind: agent.EntryAssistant, Turn: "t4", Message: core.Message{Role: core.RoleAssistant}, StopReason: core.StopCancelled, Silent: true},
		agent.Entry{Kind: agent.EntryTurn, Turn: "t4", Reason: agent.EndStopped, Text: "the user stopped the turn"},
	)
	if got := f.lines(""); len(got) != 1 || !strings.Contains(got[0].Text, "The user stopped your reply here") || strings.Contains(got[0].Text, "What you had thought") {
		t.Errorf("after a stop before anything came, the prompt carries %+v", got)
	}
}

// A prompt gnosh sends for itself after the stop (a background command that
// ended) is no word of the person's to go on: the notice says they have not
// asked to (spec/DECISIONS.md item 476).
func TestAStopToldWithAPromptOfGnoshs(t *testing.T) {
	f := newStopFile(t)
	f.write(
		agent.Entry{Kind: agent.EntryPrompt, ID: "p1", Turn: "t1", Blocks: said("run the suite and fix what fails")},
		agent.Entry{Kind: agent.EntryAssistant, Turn: "t1", Message: thought("the first failure is in the parser"), StopReason: core.StopCancelled, Silent: true},
		agent.Entry{Kind: agent.EntryTurn, Turn: "t1", Reason: agent.EndStopped, Text: "the user stopped the turn"},
	)
	got := f.lines(SourceTaskNotification)
	if len(got) != 1 || !strings.Contains(got[0].Text, "They have not asked you to go on: do not take that work up again unless they do.") ||
		strings.Contains(got[0].Text, "Go by what they say next") || !strings.HasSuffix(got[0].Text, "the first failure is in the parser\n\n"+thoughtEnds) {
		t.Errorf("with a prompt of gnosh's own, the notice is %+v", got)
	}
}

// A reply stopped because the session itself was closed under it (an ssh
// that dropped, the program ended) is told as gnosh's stop, not the
// person's, in the notice and in the transcript view (spec/DECISIONS.md item
// 476).
func TestAStopOfTheSessionClosing(t *testing.T) {
	f := newStopFile(t)
	f.write(
		agent.Entry{Kind: agent.EntryPrompt, ID: "p1", Turn: "t1", Blocks: said("why does it hang?")},
		agent.Entry{Kind: agent.EntryAssistant, Turn: "t1", Message: thought("the port is read twice"), StopReason: core.StopCancelled, Silent: true},
		agent.Entry{Kind: agent.EntryTurn, Turn: "t1", Reason: agent.EndStopped, Text: agent.SessionClosed},
	)
	got := f.lines("")
	if len(got) != 1 || !strings.Contains(got[0].Text, "gnosh itself was stopped here") || strings.Contains(got[0].Text, "The user stopped") ||
		!strings.HasSuffix(got[0].Text, "the port is read twice\n\n"+thoughtEnds) {
		t.Errorf("after the session closed under a reply, the notice is %+v", got)
	}
	view := f.l.transcriptEntries()
	if len(view) != 2 || view[1].Kind != "reply" || !view[1].Closed || view[1].Stop != core.StopCancelled {
		t.Errorf("the transcript view: %+v", view)
	}
}
