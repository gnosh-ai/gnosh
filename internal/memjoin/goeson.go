package memjoin

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/gnosh-ai/gnosh/internal/agent"
)

// This file holds a reply to its word (spec/DECISIONS.md item 447). Jae, 15
// December 2026, of his chat on a machine at home: "ssh studio said it was
// continuing work but i saw nothing in the UX", and then "i had to make it
// continue". He had asked it something in the middle of long work. The
// reply answered him, ended by saying that the work went on meanwhile, and
// with it the turn ended: nothing ran. The session's own work would have
// begun again five minutes on, since whoever has just spoken has the next
// word (internal/app/away.go), and his asking whether it was working began
// the five minutes anew.
//
// Now the check of the person's asks (asks.go), which every turn of theirs
// ends with, is asked one thing more: which words of the reply say that the
// agent's work goes on, when nothing that runs beside the conversation is
// doing it? With such words the turn does not end: the model is sent back
// to that work, or to say that it has stopped. The reply after that is read
// the same way, though no ask of theirs may be open by then, so work that
// has no end goes on for as long as the replies say so; the loop's
// checkpoint asks now and then whether there is a reason to stop, as it does
// for every check. A model that says so again and calls no tool is sent back
// maxSendBacks times in a row, and then the person is told that the work has
// stopped, whatever the reply says.
//
// An order that is such work itself is found not done after each stretch of
// it. While the turn goes on that is no try that failed: it is not set aside
// as one found not done three times is, with "It waits for you" told to the
// person over work that goes on, and it is checked as each stretch ends, so
// that it is closed as the last one does it (applyVerdicts).
//
// Only a turn the person's own prompt is in is held so. A turn of the
// session's own work while they are away is followed by the next by itself,
// and one that something in the background woke is kept to what it was woken
// for (wakes.go).

// wordState is what a turn remembers of being held to its replies' word.
type wordState struct {
	// held says the turn went on at what a reply of its said: the reply it
	// ends on is checked again, whatever asks are due.
	held bool
	// back counts the times in a row it went on so with no tool called in
	// between, and calls is how many it had called by the last of them.
	back, calls int
}

// replyWord is how a turn stands to what the reply it would end on says of
// its work.
type replyWord int

const (
	// wordNone: the reply says nothing of work that goes on, or the turn is
	// not one that is held to it.
	wordNone replyWord = iota
	// wordHeld: it says that work goes on, and so the turn does.
	wordHeld
	// wordEmpty: it says so again, after the model was sent on maxSendBacks
	// times in a row and called no tool.
	wordEmpty
)

// wordOf is how the turn stands to reply, which it would end on: words are
// the reply's that say work goes on, as the check copied them. Words the
// reply does not hold say nothing. A prompt the person typed meanwhile comes
// first; and under /loop the work does go on, with the prompt that follows
// the turn.
func (j *join) wordOf(a *agent.Agent, reply, words string) replyWord {
	if !saidIn(reply, words) || typedWaiting(a) || a.Loop() {
		return wordNone
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	t := &j.turn
	if !t.typed {
		return wordNone
	}
	if t.calls > t.word.calls {
		t.word.back = 0
	}
	if t.word.back >= maxSendBacks {
		return wordEmpty
	}
	return wordHeld
}

// wentOn notes that the turn goes on at its reply's word, whichever check's
// prompt sends it on.
func (j *join) wentOn() {
	j.mu.Lock()
	defer j.mu.Unlock()
	t := &j.turn
	t.word = wordState{held: true, back: t.word.back + 1, calls: t.calls}
}

// holdToWord ends the turn or, when it is held to its reply's word, sends the
// model back to the work that words say goes on. One that did nothing at
// that is let end, and the person is told that the work has stopped.
func (j *join) holdToWord(how replyWord, words string) agent.Verdict {
	said := oneLineClip(words, 200)
	switch how {
	case wordHeld:
		j.wentOn()
		// (The reply stands right above the line the person is told, so the
		// line does not quote it.)
		return agent.Verdict{
			Action:    agent.Continue,
			Prompt:    j.texts.GoesOn(said),
			Objection: "the reply says that work goes on, and nothing was doing it",
		}
	case wordEmpty:
		j.tell(agent.LevelWarning, "mem", fmt.Sprintf("The work has stopped, though the reply says it goes on (%q): sent back to it twice, the model did nothing. Your next message starts it again.", said))
	}
	return agent.Verdict{Action: agent.End}
}

// goesOnOf reads, from the check's answer, the words of the reply that say
// work goes on which nothing is doing: none when the answer holds none, when
// it holds anything but words there, or when it names one of the things
// that run beside the conversation (beside) as doing that work, by its
// first word. One that is not on the list does nothing. (The answer names
// the work too, "work", which is not read: asked to name it first, a small
// model finds far oftener that a thing on the list does some other work.)
func goesOnOf(text string, beside []string) string {
	obj, ok := agent.JSONObject(text)
	if !ok {
		return ""
	}
	var v struct {
		GoesOn json.RawMessage `json:"goes_on"`
		By     json.RawMessage `json:"by"`
	}
	var words, by string
	if json.Unmarshal([]byte(obj), &v) != nil || json.Unmarshal(v.GoesOn, &words) != nil {
		return ""
	}
	_ = json.Unmarshal(v.By, &by)
	by = firstWord(by)
	for _, b := range beside {
		if by != "" && by == firstWord(b) {
			return ""
		}
	}
	return strings.TrimSpace(words)
}

// firstWord is the first word of s, without the marks a list or a quote puts
// around it.
func firstWord(s string) string {
	s = strings.TrimLeft(s, "-•* `\"'(")
	if i := strings.IndexFunc(s, unicode.IsSpace); i >= 0 {
		s = s[:i]
	}
	return strings.TrimRight(s, "`\"'):,.;")
}

// enoughWords is how many words in a row of a quote must stand in the reply
// for the reply to have said it; a shorter quote must stand there whole.
const enoughWords = 3

// saidIn reports whether reply holds the words the check says it does. Marks
// and case are passed over, and a longer quote need not be whole, since a
// small model copies loosely; but what the check made up, copied from an
// earlier reply, or wrote in place of nothing ("none") is not this reply's
// word.
func saidIn(reply, words string) bool {
	said, quote := wordsOf(reply), wordsOf(words)
	switch len(quote) {
	case 0:
		return false
	case 1:
		switch quote[0] {
		case "none", "no", "nothing", "null", "empty", "true", "false", "yes":
			return false
		}
	}
	need := min(len(quote), enoughWords)
	for q := 0; q+need <= len(quote); q++ {
		for s := 0; s+need <= len(said); s++ {
			n := 0
			for n < need && said[s+n] == quote[q+n] {
				n++
			}
			if n == need {
				return true
			}
		}
	}
	// A language written without blanks has a whole clause for a word: one
	// cut short is looked for in the letters alone.
	letters := strings.Join(quote, "")
	return len([]rune(letters)) >= 2*enoughWords && strings.Contains(strings.Join(said, ""), letters)
}

// wordsOf are the words of s in lower case, without the marks between them.
func wordsOf(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
