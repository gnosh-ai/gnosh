package transcript

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// What a slide takes when the oldest rounds are not enough, as
// spec/gnosh/frames.md sections 8.3 and 8.10 state it: whole exchanges of a
// talk, and, for a request that could not be sent otherwise, all but the
// prompt being answered and the newest reply. Before DECISIONS 497 each of
// these ended in a summary. Every row counts ten tokens.

// A talk in which no tool was called.
const specTalk = `
	prompt one
	@w1 say first
	@p2 prompt two
	@w2 say second
	@p3 prompt three
	@w3 say third
	@p4 prompt four
`

// Section 8.3: "Where the rounds that can go do not free the need, whole
// exchanges go": from after the first reply in words to before something
// said to the model later.
func TestSpec8_3_ATalkSlidesByWholeExchanges(t *testing.T) {
	tests := []struct {
		name string
		src  string
		need int
		at   string // the prompt being answered
		want []string
		view string
	}{
		{
			name: "the shortest that frees the need and half of what can go",
			src:  specTalk, need: 20, at: "p4",
			want: []string{"- w1 p3"},
			view: `
				U: one
				A: first
				U: three
				A: third
				U: four
			`,
		},
		{
			name: "up to the prompt being answered, which stays",
			src:  specTalk, need: 1000, at: "p4",
			want: []string{"- w1 p4"},
			view: `
				U: one
				A: first
				U: four
			`,
		},
		{
			name: "before a prompt goes out, the newest exchange stays",
			src:  specTalk + "say fourth", need: 1000,
			want: []string{"- w1 p4"},
			view: `
				U: one
				A: first
				U: four
				A: fourth
			`,
		},
		{
			name: "a prompt of gnosh's own begins one too",
			src: `
				prompt one
				@w1 say first
				@n2 notice a file changed
				say second
				@p3 prompt three
			`, need: 1000, at: "p3",
			want: []string{"- w1 p3"},
			view: `
				U: one
				A: first
				U: three
			`,
		},
		{
			name: "prompts sent together stay together",
			src: `
				prompt one
				@w1 say first
				prompt two
				say second
				@p3 prompt three
				@p4 prompt and four
			`, need: 1000, at: "p4",
			want: []string{"- w1 p3"},
			view: `
				U: one
				A: first
				U: three + and four
			`,
		},
		{
			name: "one exchange and the prompt: nothing can go",
			src: `
				prompt one
				say first
				@p2 prompt two
			`, need: 1000, at: "p2",
			view: `
				U: one
				A: first
				U: two
			`,
		},
		{
			name: "after a summary",
			src: `
				prompt old
				say old answer
				summary so far
				prompt one
				@w1 say first
				prompt two
				say second
				@p3 prompt three
			`, need: 1000, at: "p3",
			want: []string{"- w1 p3"},
			view: `
				U: summary(so far) + one
				A: first
				U: three
			`,
		},
		{
			name: "inside the frame the session stands in",
			src: `
				prompt go
				@a1 call t1:gnovm_run
				results t1
				push A t1
				@w1 say what now
				prompt two
				say second
				@p3 prompt three
			`, need: 1000, at: "p3",
			want: []string{"A w1 p3"},
			view: `
				U: go
				A: call(t1)
				U: result(t1)
				A: what now
				U: three
			`,
		},
		{
			name: "what a hook said between the answers to a cancelled reply begins none: they stay with their calls",
			src: `
				prompt one
				@w1 say first
				prompt two
				@a1 call! t1:Read t2:Read
				results t1
				@h1 hook in between
				results t2
				@p3 prompt three
			`, need: 10, at: "p3",
			want: []string{"- w1 p3"},
			view: `
				U: one
				A: first
				U: three
			`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refs, _, view, _ := slid(t, tt.src, tt.need, tt.at)
			if !reflect.DeepEqual(refs, tt.want) {
				t.Errorf("slides = %q, want %q", refs, tt.want)
			}
			if view != tidy(tt.view) {
				t.Errorf("view:\n%s\n--- want ---\n%s", view, tidy(tt.view))
			}
		})
	}
}

// Section 8.3: "Whichever of the two frees more goes first."
func TestSpec8_3_RoundsOrExchangesFirst(t *testing.T) {
	// Two rounds, and then a talk of four exchanges.
	const mostlyTalk = `
		prompt go
		@a1 call t1:Read
		results t1
		@a2 call t2:Read
		results t2
		@a3 call t3:Read
		results t3
		@w1 say done
		@p2 prompt two
		say second
		@p3 prompt three
		say third
		@p4 prompt four
		say fourth
		@p5 prompt five
		say fifth
		@p6 prompt six
	`
	t.Run("the rounds, when they free the need", func(t *testing.T) {
		refs, cuts, _, _ := slid(t, mostlyTalk, 20, "p6")
		if !reflect.DeepEqual(refs, []string{"- a1 a3"}) || freed(cuts) != 20 {
			t.Errorf("slides = %q, freeing %d", refs, freed(cuts))
		}
	})
	t.Run("the talk, when the rounds do not and it holds more", func(t *testing.T) {
		refs, cuts, view, _ := slid(t, mostlyTalk, 50, "p6")
		if !reflect.DeepEqual(refs, []string{"- w1 p5"}) || freed(cuts) != 60 {
			t.Errorf("slides = %q, freeing %d", refs, freed(cuts))
		}
		if want := tidy(`
			U: go
			A: call(t1)
			U: result(t1)
			A: call(t2)
			U: result(t2)
			A: call(t3)
			U: result(t3)
			A: done
			U: five
			A: fifth
			U: six
		`); view != want {
			t.Errorf("view:\n%s\n--- want ---\n%s", view, want)
		}
	})
	t.Run("then the other", func(t *testing.T) {
		refs, _, view, _ := slid(t, mostlyTalk, 1000, "p6")
		if !reflect.DeepEqual(refs, []string{"- w1 p6", "- a1 a3"}) {
			t.Errorf("slides = %q", refs)
		}
		if want := tidy(`
			U: go
			A: call(t1)
			U: result(t1)*
			A: call(t3)
			U: result(t3)
			A: done
			U: six
		`); view != want {
			t.Errorf("view:\n%s\n--- want ---\n%s", view, want)
		}
	})
	t.Run("an exchange takes its rounds with it", func(t *testing.T) {
		refs, _, view, _ := slid(t, `
			prompt one
			@w1 say first
			prompt two
			call t1:Read
			results t1
			say second
			@p3 prompt three
		`, 1000, "p3")
		if !reflect.DeepEqual(refs, []string{"- w1 p3"}) {
			t.Errorf("slides = %q", refs)
		}
		if want := tidy(`
			U: one
			A: first
			U: three
		`); view != want {
			t.Errorf("view:\n%s\n--- want ---\n%s", view, want)
		}
	})
}

// Section 8.3: "The prompt parts the stretch it lies in in two": the rounds
// of the turn it began slide too, wherever that turn stands. (Of a turn
// begun inside an open todo, none did.)
func TestSpec8_3_TheRoundsAfterThePromptSlideInAnyFrame(t *testing.T) {
	refs, _, view, _ := slid(t, `
		prompt go
		@a1 call t1:gnovm_run
		results t1
		push A t1
		@a2 call t2:Read
		results t2
		say half done
		@p2 prompt go on
		@a3 call t3:Read
		results t3
		@a4 call t4:Read
		results t4
		@a5 call t5:Read
		results t5
	`, 1000, "p2")
	if !reflect.DeepEqual(refs, []string{"A a3 a5"}) {
		t.Errorf("slides = %q", refs)
	}
	if want := tidy(`
		U: go
		A: call(t1)
		U: result(t1)
		A: call(t2)
		U: result(t2)
		A: half done
		U: go on
		A: call(t3)
		U: result(t3)*
		A: call(t5)
		U: result(t5)
	`); view != want {
		t.Errorf("view:\n%s\n--- want ---\n%s", view, want)
	}
}

// Section 8.10: "With nothing left to cut and the request still too big to
// send", first what lies between the view's first message and the message
// the prompt is in, then what lies between the prompt and the newest reply,
// then the first message but for what the view opens with, then what stands
// before the prompt in its own.
func TestSpec8_10_TheLastResort(t *testing.T) {
	const src = `
		@p1 prompt one
		@w1 say first
		@p2 prompt two, never answered
		@p3 prompt three
		@a1 call t1:Read
		results t1
		@a2 call t2:Read
		results t2
	`
	last := func(t *testing.T, src string, need int, prompt string, plain bool) ([]string, string, []Entry) {
		t.Helper()
		entries := script(t, src)
		opts := ViewOptions{Estimate: ten, Prompt: prompt, LastResort: true, PlainSlides: plain}
		slides, _ := Slide(entries, need, opts)
		recorded := entries
		if len(slides) > 0 {
			recorded = record(entries, slides)
		}
		msgs, _ := mustView(t, recorded, ViewOptions{Estimate: ten, PlainSlides: plain})
		return slideRefs(slides), render(msgs), recorded
	}
	for _, tt := range []struct {
		name string
		need int
		want []string
		view string
	}{
		{"first what follows the first message, up to the prompt's", 10, []string{"- p1 p2"}, `
			U: one + two, never answered + three
			A: call(t1)
			U: result(t1)
			A: call(t2)
			U: result(t2)
		`},
		{"then what lies between the prompt and the newest reply", 20, []string{"- p1 p2", "- p3 a2"}, `
			U: one + two, never answered + three
			A: call(t2)
			U: result(t2)
		`},
		{"then the first message", 40, []string{"- p1 p2", "- p3 a2", "-  p2"}, `
			U: two, never answered + three
			A: call(t2)
			U: result(t2)
		`},
		{"then what stands before the prompt in its own", 1000, []string{"- p1 p2", "- p3 a2", "-  p2", "-  p3"}, `
			U: three
			A: call(t2)
			U: result(t2)
		`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			refs, view, recorded := last(t, src, tt.need, "p3", false)
			if !reflect.DeepEqual(refs, tt.want) {
				t.Errorf("slides = %q, want %q", refs, tt.want)
			}
			if view != tidy(tt.view) {
				t.Errorf("view:\n%s\n--- want ---\n%s", view, tidy(tt.view))
			}
			// The next slide works on what is left, as any does.
			more := append(recorded, script(t, `
				@b3 call t3:Read
				@r3 results t3
				@b4 call t4:Read
				@r4 results t4
			`)...)
			from := "a1"
			if tt.need > 10 {
				from = "a2"
			}
			slides, _ := Slide(more, 1000, ViewOptions{Estimate: ten, Prompt: "p3"})
			if got := slideRefs(slides); !reflect.DeepEqual(got, []string{"- " + from + " b4"}) {
				t.Errorf("the slide after it: %q", got)
			}
		})
	}
	t.Run("nothing goes by it unless it is asked for", func(t *testing.T) {
		if refs, _, _, _ := slid(t, src, 1000, "p3"); len(refs) != 0 {
			t.Errorf("slides = %q", refs)
		}
	})
	t.Run("a plain one makes one cut at a time", func(t *testing.T) {
		refs, _, recorded := last(t, src, 1000, "p3", true)
		if !reflect.DeepEqual(refs, []string{"- p1 p2"}) {
			t.Errorf("slides = %q", refs)
		}
		slides, _ := Slide(recorded, 1000, ViewOptions{Estimate: ten, Prompt: "p3", LastResort: true, PlainSlides: true})
		if refs := slideRefs(slides); !reflect.DeepEqual(refs, []string{"- p3 a2"}) {
			t.Errorf("the next = %q", refs)
		}
	})
	t.Run("in a frame, whose push goes too: a pop still ends it", func(t *testing.T) {
		refs, view, recorded := last(t, `
			@p1 prompt one
			@a1 call t1:gnovm_run
			results t1
			push A t1
			say half done
			@p2 prompt go on
			@a2 call t2:Read
			results t2
		`, 30, "p2", false)
		if !reflect.DeepEqual(refs, []string{"- p1 p2"}) {
			t.Errorf("slides = %q", refs)
		}
		if want := tidy(`
			U: one + go on
			A: call(t2)
			U: result(t2)
		`); view != want {
			t.Errorf("view:\n%s\n--- want ---\n%s", view, want)
		}
		popped := append(recorded, script(t, `
			@a3 call t3:gnovm_run
			@r3 results t3
			@o3 pop A t3 done
		`)...)
		msgs, info := mustView(t, popped, ViewOptions{Estimate: ten})
		if len(info.Stack) != 0 {
			t.Errorf("the frame is still open: %+v", info.Stack)
		}
		if want := tidy(`
			U: one + go on
			A: call(t3)
			U: result(t3)
		`); render(msgs) != want {
			t.Errorf("after the pop:\n%s\n--- want ---\n%s", render(msgs), want)
		}
	})
	t.Run("with no prompt named there is none", func(t *testing.T) {
		if refs, _, _ := last(t, `
			prompt one
			say first
			prompt two
		`, 1000, "", false); len(refs) != 0 {
			t.Errorf("slides = %q with no prompt named", refs)
		}
	})
	t.Run("results and a prompt in one entry: the round stays with it", func(t *testing.T) {
		refs, view, _ := last(t, `
			@p1 prompt one
			say first
			prompt two
			@a1 call t1:Read
			@m1 mixed t1 | and three
			@a2 call t2:Read
			results t2
		`, 1000, "m1", false)
		if !reflect.DeepEqual(refs, []string{"- p1 a1", "-  a1"}) {
			t.Errorf("slides = %q", refs)
		}
		if want := tidy(`
			U: (The start of this conversation is not shown.)
			A: call(t1)
			U: result(t1) + and three
			A: call(t2)
			U: result(t2)
		`); view != want {
			t.Errorf("view:\n%s\n--- want ---\n%s", view, want)
		}
	})
	t.Run("a prompt typed while the model worked: the round it has not read stays", func(t *testing.T) {
		const src = `
			@p1 prompt one
			@a1 call t1:Read
			results t1
			@a2 call t2:Read
			results t2
			@h2 hook said after it
			@p2 prompt and two
		`
		refs, view, recorded := last(t, src, 1000, "p2", false)
		if !reflect.DeepEqual(refs, []string{"- p1 a2", "-  a2"}) {
			t.Errorf("slides = %q", refs)
		}
		if want := tidy(`
			U: (The start of this conversation is not shown.)
			A: call(t2)
			U: result(t2) + said after it + and two
		`); view != want {
			t.Errorf("view:\n%s\n--- want ---\n%s", view, want)
		}
		// Once a reply has read them, they go as any do.
		slides, _ := Slide(append(recorded, script(t, `
			@a3 call t3:Read
			@r3 results t3
		`)...), 1000, ViewOptions{Estimate: ten, Prompt: "p2", LastResort: true})
		if refs := slideRefs(slides); !reflect.DeepEqual(refs, []string{"-  h2", "-  p2"}) {
			t.Errorf("the next = %q", refs)
		}
	})
	t.Run("nor does it stay once its turn is over", func(t *testing.T) {
		refs, view, _ := last(t, `
			@p1 prompt one
			@a1 call t1:Read
			results t1
			@a2 call! t2:Read       # cancelled
			results t2
			@p2 prompt two
		`, 1000, "p2", false)
		if !reflect.DeepEqual(refs, []string{"- p1 p2", "-  p2"}) {
			t.Errorf("slides = %q", refs)
		}
		if want := "U: two"; view != want {
			t.Errorf("view:\n%s\n--- want ---\n%s", view, want)
		}
	})
	t.Run("and a turn's record of its end is enough, wherever it stopped", func(t *testing.T) {
		// The first prompt's turn was stopped in a round, and the second did
		// not fit by itself: without the record both would be of a turn that
		// never ended.
		refs, view, _ := last(t, `
			@p1 prompt one
			@a1 call t1:Read
			results t1
			ended
			@p2 prompt two, too long by itself
			ended
			@p3 prompt three
		`, 1000, "p3", false)
		if !reflect.DeepEqual(refs, []string{"- p1 p2", "-  p2", "-  p3"}) {
			t.Errorf("slides = %q", refs)
		}
		if want := "U: three"; view != want {
			t.Errorf("view:\n%s\n--- want ---\n%s", view, want)
		}
	})
	t.Run("a prompt between two answers of one reply: the round stays with it", func(t *testing.T) {
		refs, view, _ := last(t, `
			@p1 prompt one
			@a1 call t1:Read t2:Read
			results t1
			@p2 prompt two
			results t2
			@a3 call t3:Read
			results t3
			@a4 call t4:Read
			results t4
		`, 1000, "p2", false)
		if !reflect.DeepEqual(refs, []string{"- a1 a4", "-  a1"}) {
			t.Errorf("slides = %q", refs)
		}
		if want := tidy(`
			U: (The start of this conversation is not shown.)
			A: call(t1) + call(t2)
			U: result(t1)* + result(t2) + two
			A: call(t4)
			U: result(t4)
		`); view != want {
			t.Errorf("view:\n%s\n--- want ---\n%s", view, want)
		}
	})
}

// Section 8.10: "No slide takes the lines the view opens with", those written
// ahead of its first prompt, whatever goes with that prompt.
func TestSpec8_10_WhatTheViewOpensWithStays(t *testing.T) {
	slideAll := func(t *testing.T, src, prompt string, byItself func(*Entry) bool) ([]string, string, ViewInfo) {
		t.Helper()
		opts := ViewOptions{Estimate: ten, Prompt: prompt, LastResort: true, ByItself: byItself}
		entries := script(t, src)
		slides, _ := Slide(entries, 1000, opts)
		msgs, info := mustView(t, record(entries, slides), ViewOptions{Estimate: ten, ByItself: byItself})
		return slideRefs(slides), render(msgs), info
	}
	const rounds = `
		@a1 call t1:Read
		results t1
		@p2 prompt two
		@m2 notice with two
		@a2 call t2:Read
		results t2
		@a3 call t3:Read
		results t3
	`
	for _, tt := range []struct {
		name, src string
		prompt    string
		byItself  func(*Entry) bool
		want      []string
		view      string
		opening   string
	}{
		{"ahead of the first prompt", `
			@i1 notice the rules
			@i2 notice the date
			@p1 prompt one
			@n1 notice with one` + rounds, "p2", nil, []string{"- n1 p2", "- m2 a3", "- i2 p2"}, `
			U: the rules + the date + two + with two
			A: call(t3)
			U: result(t3)
		`, "the rules + the date"},
		{"when the prompt being answered is the first", `
			@i1 notice the rules
			@p1 prompt one, never answered` + "\n" + `@p2 prompt two
			@a2 call t2:Read
			results t2
			@a3 call t3:Read
			results t3
		`, "p2", nil, []string{"- p2 a3", "- i1 p2"}, `
			U: the rules + two
			A: call(t3)
			U: result(t3)
		`, "the rules"},
		{"behind a summary, with it", `
			@p0 prompt zero
			say zeroth
			summary what was said
			@i1 notice the rules
			@p1 prompt one` + rounds, "p2", nil, []string{"- p1 p2", "- m2 a3", "- i1 p2"}, `
			U: summary(what was said) + the rules + two + with two
			A: call(t3)
			U: result(t3)
		`, SummaryPrefix + "what was said + the rules"},
		{"a prompt of gnosh's own is no such line", `
			@i1 notice the rules
			@h1 notice do the check
			@n1 notice with the check` + rounds, "p2", func(e *Entry) bool { return e.UUID == "h1" }, []string{"- n1 p2", "- m2 a3", "- i1 p2"}, `
			U: the rules + two + with two
			A: call(t3)
			U: result(t3)
		`, "the rules"},
		{"nor is what a command of the person's printed, which goes from ahead of them", `
			@s1 notice what ls printed
			@s2 notice what make printed
			@i1 notice the rules
			@p1 prompt one` + rounds, "p2", func(e *Entry) bool { return strings.HasPrefix(e.UUID, "s") }, []string{"- p1 p2", "- m2 a3", "-  i1", "- i1 p2"}, `
			U: the rules + two + with two
			A: call(t3)
			U: result(t3)
		`, "the rules"},
		{"with nothing to open with but that", `
			@s1 notice what ls printed
			@p1 prompt one` + rounds, "p2", func(e *Entry) bool { return e.UUID == "s1" }, []string{"- p1 p2", "- m2 a3", "-  p2"}, `
			U: two + with two
			A: call(t3)
			U: result(t3)
		`, ""},
		{"and is taken for one when the caller does not say", `
			@i1 notice the rules
			@h1 notice do the check` + rounds, "p2", nil, []string{"- h1 p2", "- m2 a3"}, `
			U: the rules + do the check + two + with two
			A: call(t3)
			U: result(t3)
		`, "the rules + do the check"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			refs, view, info := slideAll(t, tt.src, tt.prompt, tt.byItself)
			if !reflect.DeepEqual(refs, tt.want) {
				t.Errorf("slides = %q, want %q", refs, tt.want)
			}
			if view != tidy(tt.view) {
				t.Errorf("view:\n%s\n--- want ---\n%s", view, tidy(tt.view))
			}
			var stay []string
			for _, b := range info.Opening {
				stay = append(stay, b.Text)
			}
			if got := strings.Join(stay, " + "); got != tt.opening {
				t.Errorf("%q is said to stay, want %q", got, tt.opening)
			}
		})
	}
}

// Section 8.10: "What is left is the prompt and all from the newest reply
// on", and what the view opens with, in every random session.
func TestSpec8_10_ALastResortLeavesOnlyWhatMustStay(t *testing.T) {
	seeds, ran := uint64(600), 0
	if testing.Short() || raceDetector {
		seeds = 200
	}
	for _, seed := range count(seeds) {
		entries, _ := randomTranscript(seed)
		opts := joined(entries, plainSeed(seed))
		slide := func(entries []Entry) []Entry {
			for range 20 { // (a plain one makes one cut at a time)
				slides, _ := Slide(entries, 1<<30, opts)
				if len(slides) == 0 {
					break
				}
				entries = record(entries, slides)
			}
			return entries
		}
		entries = slide(entries) // what may go by the slide's own rules
		_, info0 := View(entries, opts)
		in0 := set(info0.Sources)
		if !in0[opts.Prompt] {
			continue // the prompt is behind a summary: no last resort is made
		}
		ran++
		opts.LastResort = true
		_, info1 := mustView(t, slide(entries), opts)
		in1 := set(info1.Sources)

		stays := map[string]bool{}
		// lines marks the harness's own lines that run begins with; those an
		// exchange left behind too, when left is set.
		lines := func(run []Entry, left bool) {
			for _, e := range run {
				switch {
				case e.Type == TypeUser && e.Source != SourcePrompt && e.Source != SourceToolResults, left && e.Type == TypeFrame && e.Op.exchange():
					stays[e.UUID] = true
				case e.Type == TypeUser, e.Type == TypeAssistant && len(e.Message.Blocks) > 0, e.Type == TypeFrame && e.Op.exchange() && e.Result != "":
					return
				}
			}
		}
		all := Conversation(entries)
		index := func(uuid string) int {
			return slices.IndexFunc(all, func(e Entry) bool { return e.UUID == uuid })
		}
		// The summary, and the lines the view opens with, from where it ends.
		begins := 0
		if at := index(info0.Summary); at >= 0 {
			stays[info0.Summary] = true
			begins = at + 1
			if covered := index(all[at].Covers); covered >= 0 && covered < at {
				begins = covered + 1
			}
		}
		lines(all[begins:], false)
		// The prompt, with what went out with it.
		at := index(opts.Prompt)
		stays[opts.Prompt] = true
		lines(all[at+1:], true)
		// All from the newest reply the model had on; and where the prompt's
		// entry holds results too, the round they are of.
		reply := func(i int, had bool) int {
			for i >= 0 && !(all[i].Type == TypeAssistant && len(all[i].Message.Blocks) > 0 && (in0[all[i].UUID] || !had)) {
				i--
			}
			return i
		}
		newest := reply(len(all)-1, true)
		from := max(newest, at)
		if newest >= 0 && newest < at && !goneOnFrom(all, newest) {
			from = newest // the prompt was folded into its turn
		}
		for i := from; i < len(all); i++ {
			stays[all[i].UUID] = true
		}
		if slices.ContainsFunc(all[at].Message.Blocks, func(b core.Block) bool { return b.Type == core.BlockToolResult }) {
			for i := max(reply(at, false), 0); i < at; i++ {
				stays[all[i].UUID] = true
			}
		}
		for uuid := range in0 {
			if in1[uuid] != stays[uuid] {
				t.Fatalf("seed %d: after a last resort the model has %q: %v, want %v", seed, uuid, in1[uuid], stays[uuid])
			}
		}
	}
	if ran < int(seeds)/2 {
		t.Errorf("only %d of %d sessions had a prompt to keep", ran, seeds)
	}
}

// Section 8.6: "One whose bounds are not in the conversation takes nothing."
func TestSpec8_6_ASlideWhoseBoundsAreUnknownTakesNothing(t *testing.T) {
	const src = `
		prompt one
		@w1 say first
		@p2 prompt two
		say second
		@p3 prompt three
	`
	msgs, _ := View(script(t, src), ViewOptions{})
	whole := render(msgs)
	for _, line := range []string{"slide - @nowhere @p3", "slide - @w1 @nowhere", "slide - - @nowhere", "slide - @p3 @w1", "slide - @p3 @p3", "slide - @p2 @later\n@later say late"} {
		msgs, info := mustView(t, script(t, src+"\n"+line), ViewOptions{Trace: true})
		got := render(msgs)
		if line == "slide - @p2 @later\n@later say late" {
			// (A bound that comes after the slide is none.)
			if got != whole+"\nA: late" {
				t.Errorf("%s:\n%s", line, got)
			}
			continue
		}
		if got != whole {
			t.Errorf("%s:\n%s\n--- want ---\n%s", line, got, whole)
		}
		if len(info.Cuts) != 1 || info.Cuts[0].Reason == "" {
			t.Errorf("%s: cuts %+v, want one that says why it took nothing", line, info.Cuts)
		}
	}
}
