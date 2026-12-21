package prompt

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// An exchange is shown to its checks whole, turn by turn, while all its
// words are within what a check reads; Whole says so, and a caller cuts no
// exchange whole on a check that read a part of it. A longer one is shown
// in short: how each turn began and ended.
func TestAsideExchangeIsShownWholeOrInShort(t *testing.T) {
	s := Builtin()
	// A finding in the middle of a long report is what a check must not
	// miss: within the limit it is shown.
	report := "Four lookups done.\n" + strings.Repeat("All is well here. ", 150) + "\nThe linux build fails since the last commit.\n" + strings.Repeat("Nothing else to say. ", 100)
	whole := AsideInput{Parts: []AsidePart{
		{Asked: []string{"how's it going?"}, Said: report},
		{Asked: []string{"and what is left?"}, Said: "Three todos."},
	}, Next: "ok fix that linux failure"}
	if n := utf8.RuneCountInString(report); n > maxAsideWhole-100 || n < 4000 {
		t.Fatalf("the report is %d characters: the case wants one over what was once shown (1,200) and within maxAsideWhole", n)
	}
	if !whole.Whole() {
		t.Fatal("an exchange within maxAsideWhole is not held to be whole")
	}
	for name, got := range map[string]string{"the check": s.AsideCheck(whole).Prompt, "the next check": s.AsideNext(whole).Prompt} {
		for _, want := range []string{
			"the user:\n  how's it going?\nthe agent:\n  Four lookups done.",
			"The linux build fails since the last commit.",
			"the user:\n  and what is left?\nthe agent:\n  Three todos.",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s is not shown %q", name, want)
			}
		}
		if strings.Contains(got, "…") {
			t.Errorf("%s is shown a whole exchange with a part left out", name)
		}
	}

	// Over the limit by one character: not whole, and shown in short.
	long := AsideInput{Parts: []AsidePart{
		{Asked: []string{strings.Repeat("q", maxAsideWords+50)}, Said: "FIRST " + strings.Repeat("x", maxAsideWhole) + " LAST"},
		{Asked: []string{"second"}, Said: "two"},
		{Asked: []string{"third"}, Said: "three"},
		{Asked: []string{"fourth"}, Said: "four"},
	}, Next: "BEGIN " + strings.Repeat("n", maxAsideNext) + " END"}
	if long.Whole() {
		t.Fatal("an exchange over maxAsideWhole is held to be whole")
	}
	got := s.AsideNext(long).Prompt
	for _, want := range []string{"FIRST ", " LAST", "…", "  third", "  four", "BEGIN ", " END"} {
		if !strings.Contains(got, want) {
			t.Errorf("a long exchange's check is not shown %q", want)
		}
	}
	// Of more turns than are shown, how it began and where it stood last.
	if strings.Contains(got, "  second") || strings.Contains(got, "  two\n") {
		t.Error("a long exchange is shown a turn of its middle")
	}
	if n := utf8.RuneCountInString(got); n > maxAsideWords+maxAsideReply+maxAsideNext+600 {
		t.Errorf("a long exchange's check is shown %d characters", n)
	}
	edge := AsideInput{Parts: []AsidePart{{Asked: []string{"  q  "}, Said: strings.Repeat("é", maxAsideWhole-1)}}}
	if !edge.Whole() {
		t.Error("an exchange of exactly maxAsideWhole characters, counted without the blanks at its ends, is not whole")
	}
	edge.Parts[0].Said += "é"
	if edge.Whole() {
		t.Error("one character more is still whole")
	}
}

// A check whose answer cuts nothing is shown an exchange in short even
// when it is whole; and an exchange given back to the model is laid out
// whole, the model's own words under "you:".
func TestAsideShortFormAndGiveBack(t *testing.T) {
	s := Builtin()
	said := "BEGIN " + strings.Repeat("word ", 400) + "MIDDLE " + strings.Repeat("word ", 400) + "END"
	in := AsideInput{Parts: []AsidePart{{Asked: []string{"how is it going?"}, Said: said}}, Next: "and what was in the middle?"}
	if !in.Whole() {
		t.Fatal("the case wants an exchange a check reads whole")
	}
	if got := s.AsideNext(in).Prompt; !strings.Contains(got, "MIDDLE") || strings.Contains(got, "…") {
		t.Error("the check of the next message is not shown a whole exchange whole")
	}
	in.Short = true
	if got := s.AsideNext(in).Prompt; strings.Contains(got, "MIDDLE") || !strings.Contains(got, "BEGIN ") || !strings.Contains(got, "END") || !strings.Contains(got, "…") {
		t.Errorf("the short form does not show how the exchange began and ended, without its middle:\n%s", clipEnds(got, 400))
	}
	back := s.AsideBack(in.Parts)
	for _, want := range []string{"the user:\n  how is it going?\nyou:\n  BEGIN ", "MIDDLE", "END\nIt was removed from your context"} {
		if !strings.Contains(back, want) {
			t.Errorf("the line that gives an exchange back does not hold %q", want)
		}
	}
	if strings.Contains(back, "…") || strings.Contains(back, "the agent:") {
		t.Error("the line that gives an exchange back leaves a part out, or speaks of the model as the agent")
	}
}
