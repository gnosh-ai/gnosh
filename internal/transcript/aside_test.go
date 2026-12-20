package transcript

import (
	"fmt"
	"strings"
	"testing"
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

// Asides put anywhere in transcripts nobody thought of, with bounds that
// are right, wrong, missing or out of order: the package and the spec's own
// words (specView) agree on every one, and the view is always a
// conversation a provider accepts, whatever an aside cut through.
func TestAsidesAgainstTheSpec(t *testing.T) {
	seeds := uint64(600)
	if testing.Short() || raceDetector {
		seeds = 150
	}
	took := 0
	for seed := range seeds {
		entries, r := randomTranscript(seed)
		var with []Entry
		n := 0
		for i, e := range entries {
			with = append(with, e)
			if r.IntN(10) != 0 {
				continue
			}
			a := AsideEntry(entries[r.IntN(i+1)].UUID, "")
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
			}
		}
	}
	if took == 0 {
		t.Fatal("no aside took anything: the test shows nothing")
	}
}
