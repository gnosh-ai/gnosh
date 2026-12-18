package prompt

import (
	"slices"
	"strings"
	"testing"
)

// guideTexts are the names of the guide's pages.
func guideTexts() []string {
	var out []string
	for _, p := range guidePages {
		out = append(out, p.text)
	}
	return out
}

// TestAboutGnosh holds which prompts are taken for a question about how
// gnosh works, and which pages each takes with it.
func TestAboutGnosh(t *testing.T) {
	for _, c := range []struct {
		text  string
		pages string // joined by blanks; "" for none
		only  bool
	}{
		// The question this was made for.
		{"how do rules work in terms of gnosh architecture", "about-rules about-gnosh", true},
		{"i asked a simple question, how do rules work in terms of gnosh architecture", "about-rules about-gnosh", true},
		{"How do rules work in gnosh?", "about-rules", true},
		{"explain gnosh frames", "about-frames", true},
		{"gnosh rules?", "about-rules", true},
		{"what is gnosh", "about-gnosh", true},
		{"what is gnosh?", "about-gnosh", true},
		{"how does gnosh work", "about-gnosh", true},
		{"ok so explain how gnosh works in simple terms", "about-gnosh", true},
		{"help me understand how gnosh works", "about-gnosh", true},
		{"can you explain how gnosh slides the context", "about-frames", true},
		{"in gnosh, how does mem differ from CLAUDE.md?", "about-mem about-rules", true},
		{"how does mem work", "about-mem", true},
		{"what is mem", "about-mem", true},
		{"how do i add a fact to mem", "about-mem", true},
		{"explain mem", "about-mem", true},
		{"why is gnosh so slow to answer", "about-speed", true},
		{"why does gnosh take so long to start its reply when i resume a session?", "about-sessions about-speed", true},
		{"how do I update gnosh", "about-releases", true},
		{"does gnosh read AGENTS.md", "about-rules", true},
		{"what goes in gnosh.json for permissions?", "about-permissions", true},
		{"how do gnosh’s hooks differ from its permission rules", "about-hooks about-permissions", true},
		{"what does gnosh do when i'm away?", "about-own-work", true},
		{"should i put this in GNOSH.md or in a rule", "about-rules", true},
		{"can gnosh use tools on another machine", "about-tools about-gno", true},
		{"how does the gnosh inbox work?", "about-tools", true},
		{"do gnosh sub-agents follow the same rules", "about-skills about-rules", true},
		{"how does your memory work?", "about-mem", true},
		{"how do your permission rules work", "about-permissions about-rules", true},
		{"tell me how gnosh decides to slide. thanks", "about-frames", true},
		{"gnosh how do rules work", "about-rules", true},
		{"in gnosh how do rules work", "about-rules", true},
		{"i want to know how gnosh hooks work", "about-hooks", true},
		{"i don't understand gnosh frames", "about-frames", true},
		{"do you know how gnosh frames work", "about-frames", true},
		{"what version of gnosh is this", "about-releases", true},

		// The question, and work beside it: the page, and no short thought.
		{"how do gnosh rules work? also rename the port flag in the docs", "about-rules", false},
		{"How does gnosh's mem work?\nThen add a fact about the staging database to it.", "about-mem", false},

		// Orders.
		{"fix the gnosh rules panel", "", false},
		{"can you fix gnosh so that rules show up", "", false},
		{"could you add a hook to gnosh", "", false},
		{"do the gnosh rules panel first", "", false},
		{"release gnosh 1.7.0", "", false},
		{"restart gnosh", "", false},
		{"how about you make the gnosh frames faster", "", false},
		{"add a rule to mem: never push on fridays", "", false},
		{"gnosh should show the rules in green", "", false},
		{"i know how gnosh rules work, write the docs for them", "", false},

		// How some work stands, what somebody did, what went wrong, and
		// what is in the person's own mem: the model is to look.
		{"is the gnosh release done?", "", false},
		{"what's left on the gnosh update", "", false},
		{"how is the gnosh tools work going", "", false},
		{"what did you change in gnosh's hooks", "", false},
		{"what have we changed in the gnosh rules", "", false},
		{"why did you restart gnosh", "", false},
		{"what do you think of gnosh's frames", "", false},
		{"what is wrong with gnosh's memory", "", false},
		{"what are my rules in gnosh", "", false},
		{"list the rules in mem", "", false},
		{"what's in mem?", "", false},
		{"what todos are open in mem", "", false},
		{"how many todos are open in mem?", "", false},
		{"how many rules are in your memory", "", false},
		{"what does mem say about the staging database", "", false},

		// Nothing of gnosh's.
		{"how do rules work", "", false},
		{"how do the firewall rules work in this repo?", "", false},
		{"what are your thoughts on frames?", "", false},
		{"what is your plan", "", false},
		{"what does gnosh.ai say about the licence", "", false},
		{"why is the memory of this process growing", "", false},
		{"how much mem is free on the box", "", false},
		{"why is so much mem in use", "", false},
		{"what is gnosh worth", "", false},
		{"", "", false},
		{"???", "", false},
	} {
		pages, only := AboutGnosh(c.text)
		if got := strings.Join(pages, " "); got != c.pages || only != c.only {
			t.Errorf("AboutGnosh(%q) = %q, %v; want %q, %v", c.text, got, only, c.pages, c.only)
		}
	}
	// A long paste that happens to hold the words is no question of theirs.
	if pages, _ := AboutGnosh(strings.Repeat("the log line says nothing of note here. ", 14) + "how do gnosh rules work?"); pages != nil {
		t.Errorf("a prompt of more than %d words took %v with it", guideLong, pages)
	}
}

// TestGuidePagesAreReached checks the table of pages: each has a text, says
// what it is about, and is what its own name and its first words bring.
func TestGuidePagesAreReached(t *testing.T) {
	s := Builtin()
	owner := map[string]string{}
	for _, p := range guidePages {
		if p.says == "" || len(p.words) == 0 {
			t.Errorf("%s: no word leads to it, or nothing says what it is about", p.text)
		}
		for _, w := range p.words {
			if w != strings.ToLower(w) {
				t.Errorf("%s: the word %q is not in lower case, so no question has it", p.text, w)
			}
			if got := questionWords(w); !slices.Equal(got, []string{w}) {
				t.Errorf("%s: the word %q is read as %q in a question, so it is never found", p.text, w, got)
			}
			if o := owner[w]; o != "" {
				t.Errorf("the word %q leads to %s and to %s", w, o, p.text)
			}
			owner[w] = p.text
			if asksOfWork(w) {
				t.Errorf("%s: the word %q makes a prompt one about how work stands", p.text, w)
			}
			pages, only := AboutGnosh("how does gnosh handle " + w)
			if !slices.Contains(pages, p.text) || !only {
				t.Errorf("a question about %q brings %v, %v; want %s", w, pages, only, p.text)
			}
		}
		if body := s.GuidePage(p.text); !strings.Contains(s.About([]string{p.text}, nil, "version 1.6.0"), body) {
			t.Errorf("%s: what GuidePage returns is not in the line as it is sent", p.text)
		}
	}
}

// TestAboutNamesWhatItGives checks the line itself: a page given earlier is
// named and not given again, and the pages not given are named.
func TestAboutNamesWhatItGives(t *testing.T) {
	s := Builtin()
	rules, hooks := s.GuidePage("about-rules"), s.GuidePage("about-hooks")
	both := s.About([]string{"about-rules", "about-hooks"}, nil, "version 1.6.0")
	if !strings.Contains(both, "the gnosh that is running now (version 1.6.0)") {
		t.Errorf("the line does not say which gnosh the guide is of:\n%s", both)
	}
	if !strings.Contains(both, rules) || !strings.Contains(both, hooks) || strings.Contains(both, "earlier in this conversation") {
		t.Errorf("two new pages:\n%s", both)
	}
	if !strings.Contains(both, "about-frames") || strings.Contains(both, "Other pages of the guide, each printed by the command `gnosh prompt show <name>`: about-rules") {
		t.Errorf("the other pages are not named as they should be:\n%s", both)
	}
	one := s.About([]string{"about-rules", "about-hooks"}, []string{"about-rules"}, "version 1.6.0")
	if strings.Contains(one, rules) || !strings.Contains(one, hooks) || !strings.Contains(one, "earlier in this conversation: about-rules.") {
		t.Errorf("one page given before:\n%s", one)
	}
	none := s.About([]string{"about-rules"}, []string{"about-rules"}, "version 1.6.0")
	if strings.Contains(none, rules) || strings.Contains(none, "below") || !strings.Contains(none, "earlier in this conversation: about-rules.") {
		t.Errorf("every page given before:\n%s", none)
	}
	for _, text := range []string{both, one, none} {
		if !strings.HasPrefix(text, Open) || !strings.HasSuffix(text, Close) {
			t.Errorf("the line is not between gnosh's own marks:\n%s", text)
		}
	}
}

// FuzzAboutGnosh: no text makes the reading of a prompt fail, and what it
// names is always a page.
func FuzzAboutGnosh(f *testing.F) {
	for _, s := range []string{"how do rules work in gnosh", "gnosh?", "can you", "i", "what.is.gnosh?!", "\n\n?", "’s", "how's gnosh's mem; explain: \"frames\""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		pages, _ := AboutGnosh(text)
		if len(pages) > guideMost {
			t.Fatalf("%q takes %d pages", text, len(pages))
		}
		for _, p := range pages {
			if !slices.Contains(guideTexts(), p) {
				t.Fatalf("%q takes the page %q, which there is not", text, p)
			}
		}
	})
}
