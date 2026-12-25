package transcript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// An aside is a stretch of the conversation beside the work: a question the
// person typed in the middle of other work, and its answer. Once it is
// recorded, the view reads as it did before the question: nothing of the
// aside stays, and nothing is put in its place.
func TestAsides(t *testing.T) {
	tests := []struct {
		name  string
		src   string
		want  string
		check func(t *testing.T, info ViewInfo)
	}{
		{
			name: "an aside at the end of the conversation leaves the view as it was before it",
			src: `
				prompt fix the bug
				call t1:Read
				results t1
				say found it, shall i fix it
				@q prompt what is the tallest mountain
				notice a line that rode with the question
				say Everest
				aside @q
				prompt yes fix it
			`,
			want: `
				U: fix the bug
				A: call(t1)
				U: result(t1)
				A: found it, shall i fix it
				U: yes fix it
			`,
			check: func(t *testing.T, info ViewInfo) {
				if len(info.Cuts) != 1 {
					t.Fatalf("Cuts = %+v", info.Cuts)
				}
				c := info.Cuts[0]
				if c.Kind != OpAside || c.Anchor != "q" || c.Mark() != "aside:q" {
					t.Errorf("cut = %+v, mark %q", c, c.Mark())
				}
				if c.Between != 3 || c.Messages != 3 || c.Tokens <= 0 || c.Spared != 0 || c.Note != "" || c.Reason != "" {
					t.Errorf("cut took between %d, messages %d, tokens %d, spared %d, note %q, reason %q", c.Between, c.Messages, c.Tokens, c.Spared, c.Note, c.Reason)
				}
				if len(info.Stack) != 0 {
					t.Errorf("an aside is on no stack: %+v", info.Stack)
				}
			},
		},
		{
			name: "an aside inside a todo leaves the todo's work, and the stack, as they were",
			src: `
				prompt fix the bug
				call t1:mem
				results t1
				push A t1
				call t2:Read
				results t2
				say i see the cause
				@q prompt what is the tallest mountain
				say Everest
				aside @q
				prompt go on
				call t3:Edit
				results t3
			`,
			want: `
				U: fix the bug
				A: call(t1)
				U: result(t1)
				A: call(t2)
				U: result(t2)
				A: i see the cause
				U: go on
				A: call(t3)
				U: result(t3)
			`,
			check: func(t *testing.T, info ViewInfo) {
				if len(info.Stack) != 1 || info.Stack[0].ID != "A" {
					t.Errorf("Stack = %+v, want A alone", info.Stack)
				}
			},
		},
		{
			name: "the pop of the todo an aside was in takes what is left, and counts the aside's rows once",
			src: `
				prompt fix the bug
				call t1:mem
				results t1
				push A t1
				call t2:Read
				results t2
				say i see the cause
				@q prompt what is the tallest mountain
				say Everest
				aside @q
				prompt go on
				call t3:mem
				results t3
				pop A t3 fixed
				say done
			`,
			want: `
				U: fix the bug
				A: call(t1)
				U: result(t1)* + go on
				A: call(t3)
				U: result(t3)
				A: done
			`,
			check: func(t *testing.T, info ViewInfo) {
				if len(info.Cuts) != 2 {
					t.Fatalf("Cuts = %+v", info.Cuts)
				}
				aside, pop := info.Cuts[0], info.Cuts[1]
				if aside.Kind != OpAside || aside.Messages != 2 {
					t.Errorf("the aside took %d messages: %+v", aside.Messages, aside)
				}
				// The pop's range holds the aside's two rows, which were gone
				// already: it takes the other three (the read's round and the
				// reply after it), and spares the turn's own prompt.
				if pop.Kind != OpPop || pop.Messages != 3 || pop.Spared != 1 {
					t.Errorf("the pop took %d messages and spared %d: %+v", pop.Messages, pop.Spared, pop)
				}
			},
		},
		{
			name: "an aside that names where it ends is cut there, wherever its own line stands",
			src: `
				prompt fix the bug
				say on it
				@q prompt what is the tallest mountain
				say Everest
				@p prompt go on
				call t1:Read
				aside @q @p
				results t1
			`,
			want: `
				U: fix the bug
				A: on it
				U: go on
				A: call(t1)
				U: result(t1)
			`,
		},
		{
			name: "two asides one after the other each take their own rows",
			src: `
				prompt fix the bug
				say on it
				@q1 prompt what is the tallest mountain
				say Everest
				aside @q1
				@q2 prompt and the deepest lake
				say Baikal
				aside @q2
				prompt go on
			`,
			want: `
				U: fix the bug
				A: on it
				U: go on
			`,
		},
		{
			name: "an aside as the first thing said leaves what follows",
			src: `
				@q prompt what is the tallest mountain
				say Everest
				aside @q
				prompt fix the bug
			`,
			want: `
				U: fix the bug
			`,
		},
		{
			name: "an aside whose start a rewind took off the conversation takes nothing",
			src: `
				prompt fix the bug
				@a say on it
				@q prompt what is the tallest mountain
				say Everest
				rewind @a
				prompt fix it another way
				say done
				aside @q
				prompt thanks
			`,
			want: `
				U: fix the bug
				A: on it
				U: fix it another way
				A: done
				U: thanks
			`,
			check: func(t *testing.T, info ViewInfo) {
				if len(info.Cuts) != 1 || info.Cuts[0].Messages != 0 || !strings.Contains(info.Cuts[0].Reason, "not in the conversation") {
					t.Errorf("Cuts = %+v", info.Cuts)
				}
			},
		},
		{
			name: "an aside that names no entry, or one the file does not hold, takes nothing",
			src: `
				prompt fix the bug
				say on it
				aside @nowhere
				aside -
				prompt go on
			`,
			want: `
				U: fix the bug
				A: on it
				U: go on
			`,
		},
		{
			name: "an aside behind the summary changes nothing in front of it",
			src: `
				prompt fix the bug
				say on it
				@q prompt what is the tallest mountain
				say Everest
				aside @q
				summary the bug is being fixed
				prompt go on
				say fixed
			`,
			want: `
				U: summary(the bug is being fixed) + go on
				A: fixed
			`,
		},
		{
			name: "an aside written under the session a branch came from is still out of the view",
			src: `
				session old
				prompt fix the bug
				say on it
				@q prompt what is the tallest mountain
				say Everest
				aside @q
				session new
				prompt go on
			`,
			want: `
				U: fix the bug
				A: on it
				U: go on
			`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msgs, info := mustView(t, script(t, tt.src), ViewOptions{})
			if got, want := render(msgs), tidy(tt.want); got != want {
				t.Errorf("view:\n%s\nwant:\n%s", got, want)
			}
			if tt.check != nil {
				tt.check(t, info)
			}
		})
	}
}

// Before an aside is recorded, Preview says what it would take: how much,
// and the replies in it with their tool calls, so that the caller can tell
// an exchange of words from work.
func TestAsidePreview(t *testing.T) {
	entries := script(t, `
		prompt fix the bug
		say on it
		@q prompt what is the tallest mountain
		say Everest
		@w prompt and read the notes
		call t1:Read
		results t1
		say read
	`)
	cuts, stack := Preview(entries, []Entry{AsideEntry("q", "what is the tallest mountain")}, ViewOptions{})
	if len(cuts) != 1 || len(stack) != 0 {
		t.Fatalf("cuts = %+v, stack = %+v", cuts, stack)
	}
	c := cuts[0]
	if c.Kind != OpAside || c.Label != "what is the tallest mountain" || c.Anchor != "q" || c.Messages != 6 || c.Tokens <= 0 {
		t.Errorf("cut = %+v", c)
	}
	calls := 0
	for _, r := range c.Replies {
		calls += len(r.Calls)
	}
	if len(c.Replies) != 3 || calls != 1 {
		t.Errorf("the cut's replies = %+v, want three with one call among them", c.Replies)
	}

	// One that would take nothing says why.
	cuts, _ = Preview(entries, []Entry{AsideEntry("gone", "")}, ViewOptions{})
	if len(cuts) != 1 || cuts[0].Messages != 0 || cuts[0].Reason == "" {
		t.Errorf("cuts = %+v", cuts)
	}
}

// The file's form: an aside entry is written and read back as it was, and
// its line holds nothing but what it needs.
func TestAsideEntryRoundTrip(t *testing.T) {
	e := AsideEntry("u7", "what is the tallest mountain")
	e.UUID, e.SessionID, e.V = "u9", "s", Version
	line, err := e.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"type":"frame"`, `"op":"aside"`, `"anchor":"u7"`, `"label":"what is the tallest mountain"`} {
		if !strings.Contains(string(line), want) {
			t.Errorf("the line %s lacks %s", line, want)
		}
	}
	var back Entry
	if err := back.UnmarshalJSON(line); err != nil {
		t.Fatal(err)
	}
	if back.Op != OpAside || back.Anchor != "u7" || back.Until != "" || back.Label != e.Label {
		t.Errorf("read back %+v", back)
	}
}

// Asides and answered exchanges put anywhere in transcripts nobody thought
// of, with and without a line to leave, with bounds that
// are right, wrong, missing or out of order: the package and the spec's own
// words (specView) agree on every one, and the view is always a
// conversation a provider accepts, whatever an aside cut through.
func TestAsidesAgainstTheSpec(t *testing.T) {
	seeds := uint64(600)
	if testing.Short() || raceDetector {
		seeds = 150
	}
	took, kept := 0, 0
	for _, seed := range count(seeds) {
		entries, r := randomTranscript(seed)
		var with []Entry
		n := 0
		for i, e := range entries {
			with = append(with, e)
			if r.IntN(10) != 0 {
				continue
			}
			a := AsideEntry(entries[r.IntN(i+1)].UUID, "")
			if r.IntN(2) == 0 {
				a = AnsweredEntry(a.Anchor, "")
			}
			if r.IntN(3) == 0 {
				a.Result = fmt.Sprintf("[left by %d]", i)
			}
			switch r.IntN(8) {
			case 0:
				a.Anchor = "nowhere"
			case 1:
				a.Until = entries[r.IntN(len(entries))].UUID
			}
			n++
			a.UUID, a.SessionID, a.V = fmt.Sprintf("aside%d-%d", seed, n), e.SessionID, Version
			with = append(with, a)
		}
		for k := len(with); k > 0; k -= 1 + len(with)/8 {
			if diff := againstSpec(with[:k], ""); diff != "" {
				t.Fatalf("seed %d, the first %d entries: %s", seed, k, diff)
			}
			msgs, info := View(with[:k], ViewOptions{})
			if err := Check(msgs); err != nil {
				t.Fatalf("seed %d, the first %d entries: the view is not a valid conversation: %v\n%s", seed, k, err, render(msgs))
			}
			for _, c := range info.Cuts {
				if c.Kind == OpAside && c.Messages > 0 {
					took++
				}
				if c.Kind == OpAnswered && c.Messages > 0 && c.Kept > 0 {
					kept++
				}
			}
		}
	}
	if took == 0 || kept == 0 {
		t.Fatalf("asides that took something: %d; answered exchanges that took something and kept something: %d: the test shows nothing of one of them", took, kept)
	}
}

// An answered exchange is popped with its answer: once it is recorded, its
// tool calls and what they returned are out of the view, and its words
// stay: what the person typed, what the harness told with it, and all the
// model said, a reply that called no tool whole, and of one that called a
// tool its words. What either kind of cut left behind is a hidden line
// where its entry stands.
func TestAnsweredExchanges(t *testing.T) {
	tests := []struct {
		name string
		src  string
		// entries, when set, makes the transcript in place of src.
		entries func() []Entry
		want    string
		check   func(t *testing.T, info ViewInfo)
	}{
		{
			name: "the calls of an answered exchange go, and its words stay",
			src: `
				prompt fix the bug
				say on it
				@q prompt why did the last run fail
				notice a line that rode with the question
				tell let me look | t1:Read t2
				results t1 t2
				call t3:Grep
				results t3
				say the lock timed out
				answered @q
				prompt go on
			`,
			want: `
				U: fix the bug
				A: on it
				U: why did the last run fail + a line that rode with the question
				A: let me look + ¶the lock timed out
				U: go on
			`,
			check: func(t *testing.T, info ViewInfo) {
				if len(info.Cuts) != 1 {
					t.Fatalf("Cuts = %+v", info.Cuts)
				}
				c := info.Cuts[0]
				if c.Kind != OpAnswered || c.Anchor != "q" || c.Mark() != "answered:q" {
					t.Errorf("cut = %+v, mark %q", c, c.Mark())
				}
				// Two rounds: two replies and two results. Of the first reply
				// what it said stays; the question, the line with it and the
				// answer stay whole.
				if c.Between != 4 || c.Messages != 4 || c.Kept != 3 || c.Tokens <= 0 || c.Spared != 0 || c.Note != "" || c.Reason != "" {
					t.Errorf("cut took between %d, messages %d, kept %d, tokens %d, spared %d, note %q, reason %q", c.Between, c.Messages, c.Kept, c.Tokens, c.Spared, c.Note, c.Reason)
				}
				if len(info.Stack) != 0 {
					t.Errorf("an answered exchange is on no stack: %+v", info.Stack)
				}
			},
		},
		{
			name: "a reply that called a tool and said nothing goes whole; one that held the answer keeps it",
			src: `
				prompt fix the bug
				say on it
				@q prompt which port does the server use
				call t1:Read
				results t1
				tell it listens on 8080 | t2:gnovm_run
				results t2
				say noted
				answered @q
				prompt go on
			`,
			want: `
				U: fix the bug
				A: on it
				U: which port does the server use
				A: it listens on 8080 + ¶noted
				U: go on
			`,
			check: func(t *testing.T, info ViewInfo) {
				if c := info.Cuts[0]; c.Between != 4 || c.Messages != 4 || c.Kept != 2 {
					t.Errorf("cut took between %d, messages %d, kept %d", c.Between, c.Messages, c.Kept)
				}
			},
		},
		{
			name: "a reply's reasoning goes with its calls, and a reply that said nothing goes whole",
			entries: func() []Entry {
				think := core.Block{Type: core.BlockThinking, Text: "hm", Signature: "sig"}
				out := script(t, `
					prompt fix the bug
					say on it
					@q prompt which port does the server use
				`)
				for i, e := range []Entry{
					AssistantEntry(core.Message{Blocks: []core.Block{think, core.Text("let me check"), core.ToolUse("t1", "Read", nil)}}, core.StopToolUse),
					UserEntry(core.Message{Blocks: []core.Block{core.ToolResultBlock("t1", core.TextResult("out t1"))}}, SourceToolResults),
					AssistantEntry(core.Message{Blocks: []core.Block{think, core.ToolUse("t2", "Read", nil)}}, core.StopToolUse),
					UserEntry(core.Message{Blocks: []core.Block{core.ToolResultBlock("t2", core.TextResult("out t2"))}}, SourceToolResults),
					AssistantEntry(core.Message{Blocks: []core.Block{think}}, core.StopEndTurn),
					AssistantEntry(core.Message{Blocks: []core.Block{think, core.Text("it listens on 8080")}}, core.StopEndTurn),
					AnsweredEntry("q", ""),
					PromptEntry("go on"),
				} {
					e.UUID, e.SessionID, e.V = fmt.Sprintf("x%d", i), "s1", Version
					out = append(out, e)
				}
				return out
			},
			want: `
				U: fix the bug
				A: on it
				U: which port does the server use
				A: let me check + ¶it listens on 8080
				U: go on
			`,
		},
		{
			name: "what an answered exchange leaves behind stands after its answer, as a line of the harness's",
			src: `
				prompt fix the bug
				say on it
				@q prompt why did the last run fail
				call t1:Read
				results t1
				say the lock timed out
				answered @q | [your 1 tool call was removed]
				prompt go on
				say going on
			`,
			want: `
				U: fix the bug
				A: on it
				U: why did the last run fail
				A: the lock timed out
				U: [your 1 tool call was removed] + go on
				A: going on
			`,
		},
		{
			name: "an exchange of several turns keeps every question and every answer",
			src: `
				prompt fix the bug
				say on it
				@q prompt why did the last run fail
				call t1:Read
				results t1
				say the lock timed out
				prompt and the one before
				call t2:Read
				results t2
				say that one passed
				answered @q
				prompt go on
			`,
			want: `
				U: fix the bug
				A: on it
				U: why did the last run fail
				A: the lock timed out
				U: and the one before
				A: that one passed
				U: go on
			`,
		},
		{
			name: "an aside that changed something leaves a line where it was",
			src: `
				prompt fix the bug
				say on it
				@q prompt add milk to the list
				call t1:Edit
				results t1
				say added
				aside @q | [beside the work you edited list.md]
				prompt go on
			`,
			want: `
				U: fix the bug
				A: on it
				U: [beside the work you edited list.md] + go on
			`,
			check: func(t *testing.T, info ViewInfo) {
				if len(info.Cuts) != 1 || info.Cuts[0].Kind != OpAside || info.Cuts[0].Result != "[beside the work you edited list.md]" || info.Cuts[0].Messages != 4 {
					t.Errorf("Cuts = %+v", info.Cuts)
				}
			},
		},
		{
			name: "the pop of the todo around it takes the words that stayed and the line that was left",
			src: `
				prompt fix the bug
				call t1:mem
				results t1
				push A t1
				call t2:Read
				results t2
				say i see the cause
				@q prompt why did the last run fail
				call t3:Read
				results t3
				say the lock timed out
				answered @q | [your 1 tool call was removed]
				prompt go on
				call t4:mem
				results t4
				pop A t4 fixed
				say done
			`,
			want: `
				U: fix the bug
				A: call(t1)
				U: result(t1)* + go on
				A: call(t4)
				U: result(t4)
				A: done
			`,
			check: func(t *testing.T, info ViewInfo) {
				if len(info.Cuts) != 2 {
					t.Fatalf("Cuts = %+v", info.Cuts)
				}
				answered, pop := info.Cuts[0], info.Cuts[1]
				if answered.Kind != OpAnswered || answered.Messages != 2 || answered.Kept != 2 {
					t.Errorf("the answered exchange took %d messages and kept %d: %+v", answered.Messages, answered.Kept, answered)
				}
				// The pop's range holds the round the exchange had taken
				// already. It takes the rest: the read's round and the reply
				// after it, the question, its answer, and the line left
				// behind, which is of the exchange and of no turn. It spares
				// its own turn's prompt.
				if pop.Kind != OpPop || pop.Messages != 6 || pop.Spared != 1 {
					t.Errorf("the pop took %d messages and spared %d: %+v", pop.Messages, pop.Spared, pop)
				}
			},
		},
		{
			name: "one whose start a rewind took off the conversation takes nothing, and leaves no line",
			src: `
				prompt fix the bug
				@a say on it
				@q prompt why did the last run fail
				call t1:Read
				results t1
				say the lock timed out
				rewind @a
				prompt fix it another way
				say done
				answered @q | [your 1 tool call was removed]
				aside @q | [beside the work you edited list.md]
				prompt thanks
			`,
			want: `
				U: fix the bug
				A: on it
				U: fix it another way
				A: done
				U: thanks
			`,
			check: func(t *testing.T, info ViewInfo) {
				if len(info.Cuts) != 2 || info.Cuts[0].Messages != 0 || info.Cuts[1].Messages != 0 || !strings.Contains(info.Cuts[0].Reason, "not in the conversation") {
					t.Errorf("Cuts = %+v", info.Cuts)
				}
			},
		},
		{
			name: "an answered exchange with no round takes nothing and still leaves its line",
			src: `
				prompt fix the bug
				say on it
				@q prompt why did the last run fail
				say the lock timed out
				answered @q | [a line]
				prompt go on
			`,
			want: `
				U: fix the bug
				A: on it
				U: why did the last run fail
				A: the lock timed out
				U: [a line] + go on
			`,
			check: func(t *testing.T, info ViewInfo) {
				if len(info.Cuts) != 1 || info.Cuts[0].Messages != 0 || info.Cuts[0].Between != 0 || info.Cuts[0].Kept != 2 {
					t.Errorf("Cuts = %+v", info.Cuts)
				}
			},
		},
		{
			name: "an answered exchange behind the summary changes nothing in front of it",
			src: `
				prompt fix the bug
				say on it
				@q prompt why did the last run fail
				call t1:Read
				results t1
				say the lock timed out
				answered @q | [your 1 tool call was removed]
				summary the bug is being fixed
				prompt go on
				say fixed
			`,
			want: `
				U: summary(the bug is being fixed) + go on
				A: fixed
			`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries := script(t, tt.src)
			if tt.entries != nil {
				entries = tt.entries()
			}
			msgs, info := mustView(t, entries, ViewOptions{})
			if got, want := render(msgs), tidy(tt.want); got != want {
				t.Errorf("view:\n%s\nwant:\n%s", got, want)
			}
			if tt.check != nil {
				tt.check(t, info)
			}
		})
	}
}

// Preview says what an answered exchange would take before it is recorded:
// the replies that called a tool, with their calls, and none of the words.
func TestAnsweredPreview(t *testing.T) {
	entries := script(t, `
		prompt fix the bug
		say on it
		@q prompt why did the last run fail
		tell let me look | t1:Read=run.log
		results t1
		say the lock timed out
	`)
	e := AnsweredEntry("q", "why did the last run fail")
	e.Result = "[a line]"
	cuts, stack := Preview(entries, []Entry{e}, ViewOptions{})
	if len(cuts) != 1 || len(stack) != 0 {
		t.Fatalf("cuts = %+v, stack = %+v", cuts, stack)
	}
	c := cuts[0]
	if c.Kind != OpAnswered || c.Anchor != "q" || c.Result != "[a line]" || c.Messages != 2 || c.Kept != 2 || c.Tokens <= 0 {
		t.Errorf("cut = %+v", c)
	}
	if len(c.Replies) != 1 || len(c.Replies[0].Calls) != 1 || c.Replies[0].Calls[0].Path != "run.log" || !c.Replies[0].Said {
		t.Errorf("the cut's replies = %+v, want the one that called Read", c.Replies)
	}
}

// The file's form of an answered exchange, with the line it leaves.
func TestAnsweredEntryRoundTrip(t *testing.T) {
	e := AnsweredEntry("u7", "why did the last run fail")
	e.Result = "[a line]"
	e.UUID, e.SessionID, e.V = "u9", "s", Version
	line, err := e.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"type":"frame"`, `"op":"answered"`, `"anchor":"u7"`, `"result":"[a line]"`} {
		if !strings.Contains(string(line), want) {
			t.Errorf("the line %s lacks %s", line, want)
		}
	}
	var back Entry
	if err := back.UnmarshalJSON(line); err != nil {
		t.Fatal(err)
	}
	if back.Op != OpAnswered || back.Anchor != "u7" || back.Result != "[a line]" || back.Label != e.Label {
		t.Errorf("read back %+v", back)
	}
}
