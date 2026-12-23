package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// What is found in a text, by the ticks of the bar.
func TestPattern(t *testing.T) {
	plain := findOptions{}
	matchCase := findOptions{matchCase: true}
	word := findOptions{word: true}
	regex := findOptions{regex: true}
	regexWord := findOptions{regex: true, word: true}
	for _, tt := range []struct {
		words, query string
		opt          findOptions
		want         []string
	}{
		{"Save save SAVE", "save", plain, []string{"Save", "save", "SAVE"}},
		{"Save save SAVE", "save", matchCase, []string{"save"}},
		{"Ärger ärger ÄRGER", "ärger", plain, []string{"Ärger", "ärger", "ÄRGER"}},
		{"ΣΟΦΙΑ σοφια", "σοφια", plain, []string{"ΣΟΦΙΑ", "σοφια"}},
		{"aaaa", "aa", plain, []string{"aa", "aa"}},
		// (Characters whose lower case is longer stay where they are.)
		{"İstanbul istanbul Ⱥb", "istanbul", plain, []string{"istanbul"}},
		{"İ x İ X", "x", plain, []string{"x", "X"}},
		{"bad \xff Byte", "byte", plain, []string{"Byte"}},
		{"a (b) c", "(b)", plain, []string{"(b)"}},
		{"", "a", plain, nil},
		{"a", "", plain, nil},

		{"save saved resave save_ save-point", "save", word, []string{"save", "save"}},
		{"naïve naïvely", "naïve", word, []string{"naïve"}},
		{"über überall", "über", word, []string{"über"}},
		{"x-- y--", "--", word, []string{"--", "--"}},

		{"err error errors", "err|error", regex, []string{"err", "err", "err"}},
		{"err error errors", "err|error", regexWord, []string{"err", "error"}},
		{"Foo foo", "f.o", regex, []string{"Foo", "foo"}},
		{"Foo foo", "f.o", findOptions{regex: true, matchCase: true}, []string{"foo"}},
		{"one\ntwo\none", "^one$", regex, []string{"one", "one"}},
		{"one\ntwo", "one.two", regex, nil},
		{"one\ntwo", `one\stwo`, regex, []string{"one\ntwo"}},
		{"aaa", "b*", regex, nil},
		{"é1 é2", `é\d`, regex, []string{"é1", "é2"}},
	} {
		pt, err := newPattern(tt.query, tt.opt)
		if err != nil {
			t.Errorf("newPattern(%q): %v", tt.query, err)
			continue
		}
		p := &passage{made: true, words: tt.words}
		var got []string
		for _, h := range pt.in(p) {
			got = append(got, tt.words[h.from:h.to])
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%q with %+v in %q finds %q, want %q", tt.query, tt.opt, tt.words, got, tt.want)
		}
	}
	for query, want := range map[string]string{
		"a(b": "missing closing )", "[a": "missing closing ]", "*": "missing argument to repetition operator",
	} {
		if _, err := newPattern(query, regex); err == nil || err.Error() != want {
			t.Errorf("newPattern(%q) = %v, want %q", query, err, want)
		}
	}
}

// foundIn are the matches of a query in entries laid out at a width: what the
// rows of the view show marked, joined where a match goes on over a row, and
// how many matches there are.
func foundIn(t *testing.T, entries []app.TranscriptEntry, width int, profile text.Profile, query string) (marked string, n int) {
	t.Helper()
	th := DefaultTheme(profile)
	l := transcriptLog{look: transcriptLook{th: &th, width: width, all: true}}
	l.update(entries)
	pt, err := newPattern(query, findOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, p := range l.passages {
		p.make(text.Metrics{})
		p.hits = pt.in(p)
		n += len(p.hits)
	}
	for row, line := range l.lines {
		plain := text.Strip(line)
		k := slices.IndexFunc(l.passages, func(p *passage) bool { return p.row > row })
		if k < 0 {
			k = len(l.passages)
		}
		if k == 0 {
			continue
		}
		for _, m := range l.passages[k-1].marks(row, -1, "", "") {
			b.WriteString(plain[m.From:m.To] + "|")
		}
	}
	return b.String(), n
}

// A phrase is found however the view wrapped it: over a row's end, in a cell
// of a table, in a long line of a result, in any width, and it is marked where
// it stands.
func TestFoundInAnyWidth(t *testing.T) {
	entries := append(findChat(), app.TranscriptEntry{Kind: "reply", Model: "save point", Message: core.AssistantText(
		"| part | what it does |\n|---|---|\n| server | it keeps the save point of every chat |\n| client | nothing of a kind |\n\n" +
			"1. first the *save* point\n2. then `save point` again\n\n> a quoted save point\n\n```\ncode with a save point in a line that is rather long for a narrow terminal, save point\n```\n")})
	for _, profile := range []text.Profile{text.NoColor, text.TrueColor} {
		for _, width := range []int{200, 134, 80, 60, 47, 33} {
			marked, n := foundIn(t, entries, width, profile, "save point")
			// (Not the model's name over its reply.)
			if n != 13 {
				t.Errorf("at width %d there are %d matches, want 13", width, n)
			}
			if got := strings.Count(strings.ToLower(strings.NewReplacer("|", "", " ", "").Replace(marked)), "savepoint"); got != 13 {
				t.Errorf("at width %d %d of them are marked: %s", width, got, marked)
			}
		}
	}
	// What is only drawn is not found: marks, and words cut across entries.
	for _, query := range []string{"⎿", "▸", "~", "· local", "local/model", "kept?\n─"} {
		if marked, n := foundIn(t, entries, 80, text.NoColor, query); n != 0 {
			t.Errorf("%q is found %d times: %s", query, n, marked)
		}
	}
	// The time over a reply is, and the label before a line.
	if _, n := foundIn(t, entries, 80, text.NoColor, "14:01:01"); n != 1 {
		t.Errorf("the time over a reply is found %d times", n)
	}
	entries = append(entries, app.TranscriptEntry{Kind: "reply", Stop: core.StopCancelled, Message: core.AssistantText("half")},
		app.TranscriptEntry{Kind: "notice", Text: "a command ended"},
		app.TranscriptEntry{Kind: "frame", Op: "push", Frame: "fix", Label: "make it pass"})
	for _, query := range []string{"stopped by you", "note: a command", "step fix: make it"} {
		if _, n := foundIn(t, entries, 80, text.NoColor, query); n != 1 {
			t.Errorf("%q is found %d times", query, n)
		}
	}
}

// The transcript laid out as it grows, an entry at a time, with results that
// come after their calls, is what it is laid out at once: the same rows, the
// same prompts, the same passages. What was there before is not laid out
// again.
func TestTranscriptLogGrows(t *testing.T) {
	th := DefaultTheme(text.TrueColor)
	for _, all := range []bool{false, true} {
		look := transcriptLook{th: &th, width: 80, all: all, showAll: "Ctrl+E"}
		entries := append(findChat(), longChat(14)...)
		grown := transcriptLog{look: look}
		for n := range entries {
			var had []*passage
			if n > 2 {
				had = slices.Clone(grown.passages[:grown.entries[n-2].first])
			}
			grown.update(entries[:n+1])
			whole := transcriptLog{look: look}
			whole.update(entries[:n+1])
			if !slices.Equal(grown.lines, whole.lines) || !slices.Equal(grown.prompts, whole.prompts) || !slices.Equal(grown.at, whole.at) {
				t.Fatalf("all=%v: grown to %d entries the transcript is\n%s\nand laid out at once\n%s", all, n+1, strings.Join(grown.lines, "\n"), strings.Join(whole.lines, "\n"))
			}
			say := func(ps []*passage) (out []string) {
				for _, p := range ps {
					p.make(text.Metrics{})
					out = append(out, fmt.Sprint(p.kind, p.row, p.words))
				}
				return out
			}
			if !slices.Equal(say(grown.passages), say(whole.passages)) {
				t.Fatalf("all=%v: at %d entries the passages differ", all, n+1)
			}
			if !slices.Equal(had, grown.passages[:len(had)]) {
				t.Fatalf("all=%v: entry %d laid out what was there before it again", all, n+1)
			}
		}
		// And back: entries gone (a rewind), or others in their place.
		grown.update(entries[:3])
		other := slices.Clone(entries[:5])
		other[1].Message = core.AssistantText("another answer")
		grown.update(other)
		whole := transcriptLog{look: look}
		whole.update(other)
		if !slices.Equal(grown.lines, whole.lines) || !slices.Equal(grown.prompts, whole.prompts) || !slices.Equal(grown.at, whole.at) {
			t.Fatalf("all=%v: after other entries the transcript is\n%s\nwant\n%s", all, strings.Join(grown.lines, "\n"), strings.Join(whole.lines, "\n"))
		}
	}
}

// A line that fits is laid out without the wrapper, as the wrapper would.
func TestWrapRunsOfALineThatFits(t *testing.T) {
	m := text.Metrics{}
	for _, s := range []string{"", " ", "   ", "a", "a b", "  two  words  ", "well-known (or not)", "~!@#$%^&*()_+`-={}[]|\\:\";'<>?,./", "x = \"y\"  # z ", "tab\there", "naïve", "漢字", "e\u0301"} {
		for _, first := range []string{"", "    ", "  ⎿ ", "  \x1b[31m✗\x1b[0m ", "error: "} {
			for width := 1; width < 60; width++ {
				rows, runs := wrapRuns(m, s, width, first, "  ")
				want, wantRuns := m.WrapRuns(s, width, text.WrapOptions{First: first, Rest: "  "})
				for i, r := range want {
					if m.VisibleWidth(r) > width {
						want[i] = m.Truncate(r, width, "")
					}
				}
				if !slices.Equal(rows, want) || !slices.Equal(runs, wantRuns) {
					t.Fatalf("%q after %q at %d is %q %v, and the wrapper says %q %v", s, first, width, rows, runs, want, wantRuns)
				}
			}
		}
	}
}
