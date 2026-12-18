package prompt

import (
	"slices"
	"strings"
	"unicode"
)

// This file is gnosh's guide to itself (spec/DECISIONS.md item 449). Jae,
// 15 December 2026, of a chat on a machine of his: "i asked a simple
// question, how do rules work in terms of gnosh architecture, and it takes
// a while, too long to think. it should be able to tell me how it works
// faster."
//
// Nothing the model was given said how gnosh works. So it reasoned the
// answer out, up to its whole thinking budget before each reply, and every
// typed prompt told it to look in mem before it answers, where the answer
// was not. The guide is a page for each part of gnosh, short enough to be
// read in a second or two. A question about gnosh takes its page with it
// (AboutGnosh), so that the answer is in front of the model when it begins
// to think, and no look-up comes first.
//
// Which page a question is about is told by its words, with no model asked:
// a request for it would cost the time the page saves. The reading is
// strict. A prompt that is an order, or that asks how some work stands, gets
// no page: a page that is not wanted costs a little reading and says the
// wrong thing, and a question that is missed is answered as before.

// A guidePage is one page of the guide: the text that holds it, what the
// page says, and the words of a question that is about it. A word is held
// against the question's words in lower case, with no possessive.
type guidePage struct {
	text  string
	says  string
	words []string
}

// guideWhole is the page on gnosh as a whole, for a question that names no
// part of it.
const guideWhole = "about-gnosh"

// guidePages are the pages, in the order they are listed.
var guidePages = []guidePage{
	{guideWhole, "gnosh as a whole: what a turn is, what the model is sent, the parts", []string{
		"architecture", "architected", "design", "designed", "internals", "structure", "structured", "overview", "components"}},
	{"about-rules", "standing rules in mem, instruction files and permission rules", []string{
		"rule", "rules", "instruction", "instructions", "gnosh.md", "agents.md", "claude.md", "guideline", "guidelines"}},
	{"about-permissions", "how a tool call is let through, refused or put to the person", []string{
		"permission", "permissions", "allow", "allowed", "deny", "denied", "approve", "approval", "approvals", "sandbox", "sandboxed", "trust", "trusted", "bypass", "mode", "modes"}},
	{"about-mem", "the model's memory: what it holds, how a session gets it, where it is", []string{
		"mem", "/mem", "memory", "memories", "remember", "remembers", "fact", "facts", "forget", "forgets", "recall", "recalls", "journal", "todo", "todos"}},
	{"about-frames", "the context as a call stack: pops, slides, and what they cost", []string{
		"frame", "frames", "stack", "context", "push", "pop", "pops", "popped", "slide", "slides", "sliding", "compact", "compacts", "compacting", "compaction", "summarize", "summarizes", "window"}},
	{"about-sessions", "what a session is, going on with one, copies, restarts", []string{
		"session", "sessions", "resume", "resumes", "restart", "restarts", "conversation", "conversations", "chat", "chats", "transcript", "transcripts", "branch", "fork", "rewind", "background"}},
	{"about-own-work", "what gnosh does with nobody typing, and what keeps a turn going", []string{
		"away", "idle", "alone", "autonomous", "autonomously", "unattended", "overnight", "loop", "loops", "/loop", "cron", "schedule", "scheduled", "schedules", "monitor", "monitors", "pace", "goal", "/goal"}},
	{"about-speed", "what the wait for an answer is made of, and the model's settings", []string{
		"slow", "slower", "slowly", "fast", "faster", "speed", "quick", "quicker", "latency", "wait", "waits", "waiting", "long", "longer", "thinking", "thinks", "effort", "budget", "token", "tokens", "cache", "cached", "caches", "slot", "slots", "model", "models", "provider", "providers", "server", "servers"}},
	{"about-skills", "skills and sub-agents", []string{
		"skill", "skills", "note", "notes", "subagent", "subagents", "sub-agent", "sub-agents", "agent", "agents"}},
	{"about-hooks", "hooks", []string{
		"hook", "hooks"}},
	{"about-tools", "the tools, other machines, the web and MCP servers", []string{
		"tool", "tools", "bash", "shell", "mcp", "web", "search", "host", "hosts", "ssh", "deliver", "deliverable", "deliverables", "inbox", "inboxes"}},
	{"about-gno", "Gno and its machines inside gnosh", []string{
		"gno", "gnovm", "machine", "machines", "realm", "realms", "chain", "gno.land", "interpreter", "gas", "gnokey"}},
	{"about-releases", "releases, updates, and gnosh at work on itself", []string{
		"release", "releases", "released", "update", "updates", "updating", "updater", "upgrade", "upgrades", "version", "versions", "install", "installs", "installed", "improve", "improves"}},
}

// guideMost is the most pages one question takes with it.
const guideMost = 2

// The lengths of a prompt, in words: past guideLong it is more than a
// question about gnosh and gets no page, and past guideShort it is not taken
// to ask nothing else.
const (
	guideLong  = 100
	guideShort = 40
)

// AboutGnosh reads what a person typed as a question about how gnosh itself
// works. pages are the texts of the guide that answer it, the one it names
// most first; none when it is no such question. only says that the prompt
// asks nothing else, so that a short thought is enough for the reply.
func AboutGnosh(text string) (pages []string, only bool) {
	all := questionWords(text)
	if len(all) == 0 || len(all) > guideLong {
		return nil, false
	}
	// What is asked, and whether something beside it is.
	var asked []string
	only = len(all) <= guideShort
	for _, sentence := range sentences(text) {
		ws := questionWords(sentence)
		if question(sentence) {
			asked = append(asked, ws...)
		} else if len(ws) > 3 {
			only = false
		}
	}
	if len(asked) == 0 || slices.ContainsFunc(all, asksOfWork) || aboutSomebody(all) {
		return nil, false
	}
	if !slices.ContainsFunc(all, namesGnosh) && !ownPart(asked) {
		return nil, false
	}

	type hit struct{ page, first, count int }
	var hits []hit
	for i, p := range guidePages {
		h := hit{page: i, first: len(asked)}
		var seen []string
		for at, w := range asked {
			if slices.Contains(p.words, w) && !slices.Contains(seen, w) {
				seen = append(seen, w)
				h.first = min(h.first, at)
			}
		}
		if h.count = len(seen); h.count > 0 {
			hits = append(hits, h)
		}
	}
	if len(hits) == 0 {
		// No part of it named: the whole, when nothing else is asked about.
		if slices.ContainsFunc(asked, func(w string) bool { return !slices.Contains(smallWords, w) && !namesGnosh(w) }) {
			return nil, false
		}
		return []string{guideWhole}, only
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		if a.count != b.count {
			return b.count - a.count
		}
		return a.first - b.first
	})
	for _, h := range hits[:min(len(hits), guideMost)] {
		pages = append(pages, guidePages[h.page].text)
	}
	return pages, only
}

// namesGnosh reports whether a word names gnosh, or a file that is gnosh's
// alone. The site (gnosh.ai) and the repository are not it.
func namesGnosh(w string) bool {
	switch w {
	case "gnosh", "gnosh.json", "gnosh.md":
		return true
	}
	return false
}

// ownPart reports whether a question that does not name gnosh asks how mem
// works, or how a part of the one it is put to does: "how does your memory
// work". What is in mem ("what does mem say of the staging database") is for
// the model to look up, and so is how much of it a machine has.
func ownPart(asked []string) bool {
	if !asksHow(asked) {
		return false
	}
	own := []string{"memory", "rules", "permissions", "permission", "frames", "context", "hooks", "skills", "sandbox", "tools", "architecture", "harness"}
	for i, w := range asked {
		if (w == "mem" || w == "/mem") && (i == 0 || !slices.Contains([]string{"much", "free", "enough", "more", "less"}, asked[i-1])) {
			return true
		}
		if w != "your" {
			continue
		}
		for _, next := range asked[i+1 : min(i+3, len(asked))] {
			if slices.Contains(own, next) {
				return true
			}
		}
	}
	return false
}

// asksHow reports whether a question asks for the way something works: how or
// why it does what it does, or what a thing is and no more ("what is mem", and
// not "what is in mem").
func asksHow(asked []string) bool {
	for i, w := range asked {
		switch w {
		case "why", "explain", "describe":
			return true
		case "how":
			if i+1 == len(asked) || slices.Contains([]string{"do", "does", "is", "are", "can", "should", "to", "your", "mem"}, asked[i+1]) {
				return true
			}
		}
	}
	return !slices.Contains(asked, "in") && !slices.ContainsFunc(asked, func(w string) bool { return !slices.Contains(smallWords, w) && w != "mem" && w != "/mem" })
}

// asksOfWork reports whether a word says that the prompt is about how some
// work stands or what went wrong, and not about how gnosh works: that is for
// the model to look into, with all the thought it takes.
func asksOfWork(w string) bool {
	switch w {
	case "going", "done", "finished", "finish", "ready", "left", "pending", "progress", "status", "eta", "yet",
		"wrong", "broken", "broke", "bug", "bugs", "error", "errors", "crash", "crashed", "crashes", "failed", "failing", "fails",
		"fix", "fixed", "fixing", "commit", "commits", "pushed", "deployed", "list", "my", "our":
		return true
	}
	return false
}

// aboutSomebody reports whether a prompt asks what somebody did, or what the
// one it is put to thinks: "did you release gnosh", "what have we changed in
// gnosh", "what do you think of gnosh's frames".
func aboutSomebody(ws []string) bool {
	for i := 1; i < len(ws); i++ {
		switch ws[i] {
		case "you", "we", "i":
		default:
			continue
		}
		switch ws[i-1] {
		case "did", "didn't", "have", "haven't", "had", "were", "was":
			return true
		}
		if i+1 < len(ws) && slices.Contains([]string{"did", "have", "made", "changed", "wrote", "said", "told", "released", "think", "reckon", "prefer"}, ws[i+1]) {
			return true
		}
	}
	return false
}

// smallWords are the words that may stand around "gnosh" in a question about
// the whole of it: "what is gnosh", "explain how gnosh works in simple
// terms". A question with any other word in it asks about something.
var smallWords = strings.Fields(`what whats what's is how hows how's does do work works working the a an of on in to me i you about tell explain
describe show it its it's itself this that can could would please exactly actually really basically simple simply terms plain words quickly quick
question just so and or but ok okay hey hi jarvis again mean means for with under hood inside all whole harness thing help understand want know like
main idea summary asked then now well`)

// questionWords are the words of text, in lower case, without the marks
// around them and without a possessive.
func questionWords(text string) []string {
	var out []string
	for _, f := range strings.Fields(strings.ToLower(text)) {
		for _, w := range strings.FieldsFunc(f, func(r rune) bool { return strings.ContainsRune(",;:()[]{}\"“”—–?!", r) }) {
			w = strings.ReplaceAll(w, "’", "'")
			w = strings.Trim(w, ".'`*_~<>=")
			w = strings.TrimSuffix(w, "'s")
			if w == "what" || w == "how" || strings.ContainsFunc(w, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
				out = append(out, w)
			}
		}
	}
	return out
}

// sentences splits text where a sentence ends: at a line's end, and at a
// full stop, question mark or exclamation mark with a blank after it, so that
// "gnosh.json" stays whole.
func sentences(text string) []string {
	var out []string
	from := 0
	cut := func(to int) {
		if s := strings.TrimSpace(text[from:to]); s != "" {
			out = append(out, s)
		}
		from = to
	}
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\n':
			cut(i + 1)
		case '.', '?', '!':
			if i+1 == len(text) || text[i+1] == ' ' || text[i+1] == '\n' || text[i+1] == '\t' {
				cut(i + 1)
			}
		}
	}
	cut(len(text))
	return out
}

// question reports whether a sentence asks something, in any of its clauses.
func question(sentence string) bool {
	clauses := strings.FieldsFunc(sentence, func(r rune) bool { return strings.ContainsRune(",;:()—–", r) })
	for _, c := range clauses {
		if asks(questionWords(c)) {
			return true
		}
	}
	// "gnosh rules?"
	ws := questionWords(sentence)
	return strings.HasSuffix(strings.TrimSpace(sentence), "?") && len(ws) <= 5 && !orders(ws)
}

// orders reports whether words begin as an order put as a question does:
// "can you fix it".
func orders(ws []string) bool {
	return len(ws) >= 2 && slices.Contains([]string{"can", "could", "would", "will"}, ws[0]) && ws[1] == "you"
}

// openers are the words a question begins with that may follow a bare "gnosh":
// "gnosh how do rules work". ("gnosh should show them in green" is a wish.)
var openers = []string{"how", "what", "whats", "what's", "why", "when", "where", "which", "who", "explain", "describe", "tell"}

// asks reports whether the words of a clause begin as a question does, or as
// the wish to be told something.
func asks(ws []string) bool {
	lead := []string{"ok", "okay", "so", "and", "but", "also", "hey", "hi", "wait", "well", "then", "now", "just", "please", "btw", "jarvis", "in", "for", "quick", "simple", "question", "again", "actually"}
	for len(ws) > 0 && (slices.Contains(lead, ws[0]) || ws[0] == "gnosh" && len(ws) > 1 && slices.Contains(openers, ws[1])) {
		ws = ws[1:]
	}
	if len(ws) == 0 {
		return false
	}
	told := []string{"explain", "describe", "tell", "show", "clarify", "summarize", "outline", "teach", "walk", "say"}
	first, rest := ws[0], ws[1:]
	if orders(ws) {
		if len(ws) < 3 {
			return false
		}
		first, rest = ws[2], ws[3:]
		if !slices.Contains(told, first) {
			return false
		}
	}
	switch first {
	case "how":
		return len(rest) == 0 || rest[0] != "about" // (how about you do it)
	case "what", "whats", "what's", "how's", "why", "when", "where", "which", "who", "does", "is", "are", "should", "explain", "describe", "clarify":
		return true
	case "do", "can", "could", "would", "will":
		return len(rest) > 0 && !slices.Contains([]string{"the", "this", "that", "it", "not", "a"}, rest[0]) // (do it)
	case "tell", "show", "teach", "walk", "say", "summarize", "outline":
		return slices.ContainsFunc(rest, func(w string) bool {
			return slices.Contains([]string{"how", "what", "why", "when", "where", "which", "about", "if", "whether", "through"}, w)
		})
	case "help":
		return slices.Contains(rest, "understand")
	case "i", "i'd", "i'm":
		for at, w := range rest {
			switch w {
			case "wonder", "wondering", "curious":
				return true
			case "know", "understand", "get":
				// (I want to know, I do not understand; "i know how it works" asks nothing.)
				if at > 0 && slices.Contains([]string{"to", "don't", "dont", "not", "can't", "cannot"}, rest[at-1]) {
					return true
				}
			}
		}
	}
	return false
}

// About returns the line that goes after a question about gnosh itself: the
// pages of the guide that answer it, and that the answer is given from them
// at once. pages are what AboutGnosh named. told are those of them the model
// was given earlier in the conversation and still has in front of it, which
// are named and not given again. runs says which gnosh it is that runs:
// "version 1.6.0".
func (s *Set) About(pages, told []string, runs string) string {
	var bodies, others []string
	for _, p := range pages {
		if !slices.Contains(told, p) {
			bodies = append(bodies, s.bare(p, nil))
		}
	}
	for _, p := range guidePages {
		if !slices.Contains(pages, p.text) {
			others = append(others, p.text)
		}
	}
	return s.fill(textAbout, values{
		"new":    strings.Join(bodies, "\n\n"),
		"told":   strings.Join(told, ", "),
		"runs":   runs,
		"others": strings.Join(others, ", "),
	})
}

// GuidePage returns a page of the guide as About gives it, so that a session
// can tell whether the conversation still holds it.
func (s *Set) GuidePage(page string) string { return s.bare(page, nil) }

// guideSpecs are the guide's pages as texts of gnosh's, each of which a
// person can read (gnosh prompt show about-rules) and replace.
func guideSpecs() []spec {
	list := make([]spec, len(guidePages))
	for i, p := range guidePages {
		list[i] = spec{name: p.text, kind: KindLine, when: "Inside the line about, as a page of gnosh's guide to itself: " + p.says + "."}
	}
	return list
}
