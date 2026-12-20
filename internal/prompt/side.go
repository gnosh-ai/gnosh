package prompt

import (
	"strconv"
	"strings"
	"unicode"
)

// SummaryWords is the most words a summary is asked to have when the
// caller names no size: about 700 tokens, a minute's writing for a model
// on the person's own machine, and small enough for the room a 32K window
// leaves a summary.
const SummaryWords = 500

// SummaryInput is what the request for a summary depends on.
type SummaryInput struct {
	// Words is the most words the summary may have. Zero means
	// SummaryWords.
	Words int
	// Instructions is what the person typed after /compact, with anything
	// a hook added.
	Instructions string
	// Mem says the session has mem. The summary then leaves out what mem
	// holds, since gnosh hands that back itself afterwards.
	Mem bool
}

// Summary returns the request for a summary. It goes at the end of the
// session's own request, after the same system prompt, tools and messages,
// so that a model server reads only this much anew. That is also why it
// says to call no tool: the request still carries them.
func (s *Set) Summary(in SummaryInput) string {
	words := in.Words
	if words <= 0 {
		words = SummaryWords
	}
	vals := values{"words": strconv.Itoa(words)}
	vals.flag("mem", in.Mem)
	ask := s.bare(textSummary, vals)
	if extra := lines(in.Instructions, maxReason); extra != "" {
		ask += "\n" + s.bare(textSummaryExtra, values{"instructions": extra})
	}
	return Wrap(ask)
}

// SummaryPart returns the request for a summary of the conversation up to
// one of the person's prompts, which the summary is to take the place of,
// while what follows it stays (the rewind's "Summarize up to here"). It
// goes at the end of a request that holds that part alone. It is not in
// the marker: the loop puts it there, with the person's instructions.
func (s *Set) SummaryPart(words int, mem bool) string {
	if words <= 0 {
		words = SummaryWords
	}
	vals := values{"words": strconv.Itoa(words)}
	vals.flag("mem", mem)
	return s.bare(textSummaryPart, vals)
}

// SummaryFrom returns the request for a summary of the conversation from
// the person's prompt that begins with prompt on, which they are setting
// aside (the rewind's "Summarize from here"): mark is what stands at the
// end of that message, in gnosh's marker, so that a prompt written twice
// ("go on") is told apart. It goes at the end of the session's own
// request; the loop puts it in the marker.
func (s *Set) SummaryFrom(prompt, mark string, words int, mem bool) string {
	if words <= 0 {
		words = SummaryWords
	}
	vals := values{"words": strconv.Itoa(words), "prompt": oneLine(prompt, maxQuote), "mark": oneLine(mark, maxName)}
	vals.flag("mem", mem)
	return s.bare(textSummaryFrom, vals)
}

// SideRequest is a small request gnosh makes for itself, to a model that
// sees nothing else of the session: no tools, and as little thinking as
// the model allows.
type SideRequest struct {
	// System is the request's instructions: one part of a system prompt.
	// It is the same for every request of its kind.
	System string
	// Prompt is the one user message.
	Prompt string
}

// Command is a command the agent ran inside a todo, as the harness itself
// recorded it.
type Command struct {
	// Line is the command as it was run.
	Line string
	// Exit is its exit code.
	Exit int
	// NotRun says it could not be started at all.
	NotRun bool
}

// CloseReviewInput is what the reviewer of a close is shown.
type CloseReviewInput struct {
	// Todo is the todo's title, or its id when it has none. The question
	// at the end names it.
	Todo string
	// Thoughts are the thoughts kept on it, one a line: "name: text".
	Thoughts string
	// Ask is what the person asked in this turn. It is given only when
	// Transcript holds none of their words, and is cut at 2,000
	// characters.
	Ask string
	// Files are the files the agent's edits and writes changed in the
	// todo, and Commands the commands it ran there. The harness lists both
	// itself, so that a long transcript, cut short, cannot hide them.
	Files    []string
	Commands []Command
	// Result is what the agent is closing the todo with: its claim.
	Result string
	// Code is the call's own code, when that one call entered the todo
	// and closed it. It is cut at 4,000 characters.
	Code string
	// Transcript is what happened in the todo: what the agent was told,
	// what it said and called, what its tools returned. The caller lays it
	// out and cuts it to size.
	Transcript string
}

// CloseReview returns the request that checks a close before mem keeps it:
// did the agent do the todo it says is done? The reviewer answers with one
// JSON object, {"ok": true or false, "reason": "..."}.
//
// The instructions are the ones the earlier gnosh arrived at by replaying
// every real close it had on record. The question comes last and names the
// todo, asking first whether the result is this todo's own: asked the
// other way round, a reviewer passed a close that recorded another todo's
// work half the time.
func (s *Set) CloseReview(in CloseReviewInput) SideRequest {
	var cmds []string
	keep := keepCommands(in.Commands, in.Result)
	for i, c := range in.Commands {
		if !keep[i] {
			continue
		}
		vals := values{"line": oneLine(c.Line, maxQuote)}
		if c.NotRun {
			vals.flag("not_run", true)
		} else {
			vals["exit"] = strconv.Itoa(c.Exit)
		}
		cmds = append(cmds, s.fill(textCloseCommand, vals))
	}
	files, moreFiles := keepFiles(in.Files, in.Result)
	vals := values{
		"todo":       oneLine(in.Todo, maxTitle),
		"thoughts":   Indented(lines(in.Thoughts, maxBlock)),
		"ask":        clipChars(strings.TrimSpace(in.Ask), 2000),
		"files":      strings.Join(files, ", "),
		"commands":   strings.Join(cmds, "\n"),
		"result":     Indented(in.Result),
		"code":       Indented(clipChars(strings.TrimSpace(in.Code), 4000)),
		"transcript": strings.TrimSpace(in.Transcript),
	}
	for _, name := range []string{"thoughts", "files", "commands", "result", "transcript"} {
		vals.flag("no_"+name, vals[name] == "")
	}
	if n := len(in.Commands) - len(cmds); n > 0 {
		vals["left_out"] = strconv.Itoa(n)
	}
	if moreFiles > 0 {
		vals["more_files"] = strconv.Itoa(moreFiles)
	}
	return SideRequest{
		System: s.fill(textCloseReview, nil),
		Prompt: s.fill(textCloseRequest, vals),
	}
}

// How much of the commands and files of a todo a review is shown. Every
// review is a prompt the model server has not seen, read whole before a
// word comes back, and a todo of a long session may have run hundreds of
// commands: on Jae's AI box, reviews of such todos took two minutes and
// more, with the session waiting on each.
const (
	reviewCommands     = 40   // the newest commands shown
	reviewCommandChars = 8000 // and the most characters they take
	reviewNamed        = 20   // earlier commands shown because the result names them
	reviewFiles        = 50   // files shown
)

// keepCommands says which commands a review shows: the newest, as many
// as fit, where what backs a close usually is (the last test run, the
// last check), and the earlier ones the result names, so that a result
// such as "ran the migration first" keeps what it stands on.
func keepCommands(cmds []Command, result string) []bool {
	keep := make([]bool, len(cmds))
	n, size := 0, 0
	for i := len(cmds) - 1; i >= 0; i-- {
		l := len(oneLine(cmds[i].Line, maxQuote))
		if n == reviewCommands || n > 0 && size+l > reviewCommandChars {
			break
		}
		keep[i] = true
		n++
		size += l
	}
	named := 0
	for i := len(cmds) - 1; i >= 0 && named < reviewNamed; i-- {
		if !keep[i] && names(result, cmds[i].Line) {
			keep[i] = true
			named++
		}
	}
	return keep
}

// keepFiles returns the files a review shows, those the result names
// first, and how many more there are.
func keepFiles(paths []string, result string) (shown []string, more int) {
	var named, rest []string
	for _, p := range paths {
		p = oneLine(p, maxName)
		switch {
		case p == "":
		case names(result, p):
			named = append(named, p)
		default:
			rest = append(rest, p)
		}
	}
	all := append(named, rest...)
	if len(all) > reviewFiles {
		return all[:reviewFiles], len(all) - reviewFiles
	}
	return all, 0
}

// names reports whether text names something in s: a word of s that is
// not a flag or one of the shell's common words, and is long or holds a
// path's marks (a test's name, a script, a file), found in text whole, or
// as the last part of a path.
func names(text, s string) bool {
	if text == "" {
		return false
	}
	words := strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("\"'`|&;<>(){}$=,:", r)
	})
	for _, w := range words {
		w = strings.Trim(w, ".")
		if strings.HasPrefix(w, "-") || commonWords[w] {
			continue
		}
		candidates := []string{w}
		if i := strings.LastIndex(w, "/"); i >= 0 {
			candidates = append(candidates, w[i+1:])
		}
		for _, c := range candidates {
			marked := strings.ContainsAny(c, "./_-0123456789")
			if (len(c) >= 8 || marked && len(c) >= 4) && strings.Contains(text, c) {
				return true
			}
		}
	}
	return false
}

// commonWords are words of shell lines that name nothing of the work.
var commonWords = map[string]bool{
	"/dev/null": true, "/tmp": true, "2>&1": true, "./...": true, "...": true,
	"printf": true, "readlink": true, "realpath": true, "basename": true, "dirname": true,
}

// GoalJudgeInput is what the judge of a goal is shown.
type GoalJudgeInput struct {
	// Condition is the goal as the person typed it, or the title of a
	// task that was closed as done.
	Condition string
	// Mem is what mem shows of the goal's todo: its todos, their results
	// and thoughts. These are the agent's claims.
	Mem string
	// Conversation is the end of the conversation, laid out and cut to
	// size by the caller. It is the full conversation, with what a pop
	// removed from the model's view: that is where the evidence is.
	Conversation string
}

// GoalJudge returns the request that judges whether a goal, or a task
// closed as done, really holds. The judge answers with one JSON object,
// {"ok": true, "basis": "conversation" or "user", "reason": "..."} or
// {"ok": false, "reason": "..."}. The basis is a field, and not a phrase
// the judge writes, because a small model asked for a phrase did not give
// it.
func (s *Set) GoalJudge(in GoalJudgeInput) SideRequest {
	vals := values{
		"condition":    strings.TrimSpace(in.Condition),
		"mem":          Indented(in.Mem),
		"conversation": strings.TrimSpace(in.Conversation),
	}
	vals.flag("no_mem", vals["mem"] == "")
	vals.flag("no_conversation", vals["conversation"] == "")
	return SideRequest{
		System: s.fill(textGoalJudge, nil),
		Prompt: s.fill(textGoalRequest, vals),
	}
}

// AskShown is one of the person's open messages as the check of them is
// shown it.
type AskShown struct {
	// Name is its todo in mem, Words what they typed, and When when.
	Name  string
	Words string
	When  string
	// Waiting is what the check found of it when it last found it waiting
	// on the user: on hold at their word, or for an answer of theirs. It
	// stays so until they speak to it, however far back that lies.
	Waiting string
	// Standing says the check found it a standing order before (keep
	// working, do not stop), which stands until the user's word ends it.
	Standing bool
	// Mem is what mem shows of its todo: its todos, their results and
	// thoughts. These are the agent's claims.
	Mem string
	// Pictures is how many pictures the agent's tools showed it since the
	// message was typed, and PicturesAfter how many of them came after its
	// last command, edit or write: gnosh counts them itself, so they are no
	// claim (spec/DECISIONS.md item 450). Blind says the agent's model takes
	// no pictures, so that it was shown none.
	Pictures, PicturesAfter int
	Blind                   bool
}

// seen is what the check is told the agent looked at since a message.
func (a AskShown) seen() string {
	switch {
	case a.Blind:
		return "none: its model takes no pictures"
	case a.Pictures == 0:
		return "none"
	case a.PicturesAfter == 0:
		return strconv.Itoa(a.Pictures) + ", none of them after its last command or edit"
	}
	return strconv.Itoa(a.Pictures) + ", " + strconv.Itoa(a.PicturesAfter) + " of them after its last command or edit"
}

// AskCheckInput is what the check of the person's open messages is shown
// as a turn would end (spec/DECISIONS.md items 435 and 447).
type AskCheckInput struct {
	// Asks are the messages the turn touched, oldest first. With none the
	// check is of the last reply alone.
	Asks []AskShown
	// Beside is what runs beside the conversation and goes on when the
	// turn ends, each in words: a reply may say of that, and of nothing
	// else, that it goes on.
	Beside []string
	// Conversation is the end of the conversation, laid out and cut to
	// size by the caller, the work of popped todos included.
	Conversation string
}

// How much of each message, and of what mem shows of it, the check is
// shown, in characters: the end of the conversation needs the room.
const (
	maxAskCheckWords = 2000
	maxAskCheckMem   = 1500
)

// AskCheck returns the request that checks the person's open messages a
// turn touched, all of them in one request, and the reply the turn would
// end on. The answer is one JSON object, {"asks": [{"name": …, "verdict":
// "answered", "done", "in progress", "standing" or "not done", "reason": …}],
// "goes_on": …}: a verdict for each message, which the code reads, and a
// reason in a sentence, which the person or the model is told; and the
// words of the reply that say the agent's work goes on with nothing doing
// it, or "".
func (s *Set) AskCheck(in AskCheckInput) SideRequest {
	var list []string
	for _, a := range in.Asks {
		item := "`" + oneLine(a.Name, maxName) + "`"
		if when := oneLine(a.When, maxName); when != "" {
			item += ", typed " + when
		}
		item += ":\n" + Indented(clipChars(strings.TrimSpace(a.Words), maxAskCheckWords))
		if mem := Indented(clipChars(strings.TrimSpace(a.Mem), maxAskCheckMem)); mem != "" {
			item += "\nWhat the agent's memory says of it:\n" + mem
		}
		if waiting := oneLine(a.Waiting, maxQuote); waiting != "" {
			item += "\nFound waiting on the user before, and still so unless they have since answered or said to go on: " + waiting
		}
		if a.Standing {
			item += "\nFound a standing order before, and still so unless a later message of the user's ended or paused it."
		}
		item += "\nPictures the agent's tools showed it since, which gnosh counted: " + a.seen()
		list = append(list, item)
	}
	var beside []string
	for _, b := range in.Beside {
		beside = append(beside, "- "+oneLine(b, maxQuote))
	}
	vals := values{
		"asks":         strings.Join(list, "\n\n"),
		"beside":       strings.Join(beside, "\n"),
		"conversation": strings.TrimSpace(in.Conversation),
	}
	vals.flag("no_asks", vals["asks"] == "")
	vals.flag("no_beside", vals["beside"] == "")
	vals.flag("no_conversation", vals["conversation"] == "")
	return SideRequest{
		System: s.fill(textAskCheck, nil),
		Prompt: s.fill(textAskRequest, vals),
	}
}

// RelookInput is what the look at the messages an older gnosh closed is
// shown (spec/DECISIONS.md item 472).
type RelookInput struct {
	// Asks are the messages closed before, oldest first: Name, Words and
	// When are read.
	Asks []AskShown
	// Conversation is what the person typed from the oldest of them on,
	// each message after the reply it answered, laid out as for the
	// check of a turn.
	Conversation string
}

// Relook returns the request that asks which of the person's messages,
// closed by the check of an older gnosh, orders the agent to keep working
// with no end, and still stands: no later message of theirs ended or
// paused it. The answer is one JSON object, {"standing": [names]}. The
// check of a turn (AskCheck) knows a standing order too, and is not asked
// here: shown a bare "keep going" with no work around it, a small model
// found it standing three times of three, and a session would then have
// worked on by itself that nobody told to. This text says what is none
// (to go on with one thing, a rule for how to work, words that only
// report such an order), and that a doubt is none: an order it misses
// is typed again, as before.
func (s *Set) Relook(in RelookInput) SideRequest {
	var list []string
	for _, a := range in.Asks {
		item := "`" + oneLine(a.Name, maxName) + "`"
		if when := oneLine(a.When, maxName); when != "" {
			item += ", typed " + when
		}
		list = append(list, item+":\n"+Indented(clipChars(strings.TrimSpace(a.Words), maxAskCheckWords)))
	}
	vals := values{"asks": strings.Join(list, "\n\n"), "conversation": strings.TrimSpace(in.Conversation)}
	vals.flag("no_conversation", vals["conversation"] == "")
	return SideRequest{System: s.fill(textRelook, nil), Prompt: s.fill(textRelookRequest, vals)}
}

// AsideInput is what the two checks of an aside are shown: an exchange of
// words between the person and the agent in the middle of other work.
type AsideInput struct {
	// Stack is the todos the session stands in, bottom to top, and Open
	// the person's other messages that are still open: the work in hand.
	Stack []Frame
	Open  []Ask
	// Asked is what the person typed in the exchange, message by message,
	// and Answered what the agent said in it: its last reply, after what
	// it said between its calls.
	Asked    []string
	Answered string
	// Looked is what the agent called to answer, each call in a line. Every
	// one of them only looked: the harness holds that, not the check.
	Looked []string
	// Next is the message the person typed after it, for AsideNext.
	Next string
}

// How much of an aside's messages, and of the reply to them, its checks are
// shown, in characters: enough to tell what the exchange is about.
const (
	maxAsideWords = 600
	maxAsideReply = 1200
)

// exchange lays the aside out as the checks read it: whose each part is,
// and the part set in under it, so that no line of it stands as a line of
// gnosh's own.
func (in AsideInput) exchange() string {
	var b strings.Builder
	for _, words := range in.Asked {
		if words = Indented(clipChars(strings.TrimSpace(words), maxAsideWords)); words != "" {
			b.WriteString("the user:\n" + words + "\n")
		}
	}
	if reply := Indented(clipEnds(strings.TrimSpace(in.Answered), maxAsideReply)); reply != "" {
		b.WriteString("the agent:\n" + reply + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// clipEnds is s within max characters, its middle left out when it is
// longer: how a reply began and, at more length, how it ended.
func clipEnds(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	head := max / 3
	return string(r[:head]) + "\n…\n" + string(r[len(r)-(max-head):])
}

// AsideCheck returns the request that asks whether an exchange of words in
// the middle of other work is beside that work: a side question, with
// nothing in it the work needs. The answer is one JSON object, {"beside":
// true or false}, and the code takes anything but a plain true as false.
// (It asked for a reason after the verdict until a reviewer pointed out
// that nobody reads it, and that written after the verdict it cannot
// change it: about 35 tokens of writing each time, on a machine at home two
// seconds before the turn ends.)
func (s *Set) AsideCheck(in AsideInput) SideRequest {
	var work []string
	for _, f := range in.Stack {
		line := "- the todo `" + oneLine(f.ID, maxName) + "`"
		if purpose := oneLine(f.Purpose, maxName); purpose != "" {
			line += " \"" + purpose + "\""
		}
		work = append(work, line)
	}
	for _, a := range in.Open {
		if words := oneLine(a.Words, maxName); words != "" {
			work = append(work, "- a message of the user's that is still open: "+words)
		}
	}
	var looked []string
	for _, l := range in.Looked {
		if l = oneLine(l, maxQuote); l != "" {
			looked = append(looked, "- "+l)
		}
	}
	return SideRequest{
		System: s.fill(textAsideCheck, nil),
		Prompt: s.fill(textAsideRequest, values{"work": strings.Join(work, "\n"), "exchange": in.exchange(), "looked": strings.Join(looked, "\n")}),
	}
}

// AsideNext returns the request that asks, of the message the person typed
// after a side question, whether it goes on with that question or leaves
// it. The answer is one JSON object, {"goes_on": true or false}; the code
// takes anything but a plain false as true, and leaves the side question
// where it is.
func (s *Set) AsideNext(in AsideInput) SideRequest {
	return SideRequest{
		System: s.fill(textAsideNext, nil),
		Prompt: s.fill(textAsideNextRequest, values{
			"exchange": in.exchange(),
			"next":     Indented(clipChars(strings.TrimSpace(in.Next), maxAsideWords)),
		}),
	}
}

// maxTitleSource is how much of a conversation's beginning the title
// request shows, in characters.
const maxTitleSource = 2000

// Title returns the request that gives a session its title. beginning is
// how the conversation begins: its first prompt, and the first answer if
// the caller has it. The request is to be made after the session's first
// turn has ended, never beside the turn's first request, and never for a
// sub-agent's session: asked earlier, it pushed the conversation itself
// out of a model server's cache. With nothing to read there is nothing to
// ask, and both fields are empty.
func (s *Set) Title(beginning string) SideRequest {
	beginning = strings.TrimSpace(beginning)
	if beginning == "" {
		return SideRequest{}
	}
	return SideRequest{
		System: s.fill(textTitle, nil),
		Prompt: Untrusted(clipChars(beginning, maxTitleSource)),
	}
}

// Namer returns the request that names the todos, thoughts and facts a
// mem call is about to make from their texts alone. One text is asked for
// one name; several are asked for in one request, numbered, and the answer
// is one name a line in the same order. With no texts there is nothing to
// ask, and both fields are empty.
func (s *Set) Namer(texts []string) SideRequest {
	if len(texts) == 0 {
		return SideRequest{}
	}
	var prompt string
	if len(texts) == 1 {
		prompt = Untrusted(oneLine(texts[0], maxQuote))
	} else {
		list := make([]string, len(texts))
		for i, t := range texts {
			list[i] = strconv.Itoa(i+1) + ". " + Untrusted(oneLine(t, maxQuote))
		}
		prompt = strings.Join(list, "\n")
	}
	return SideRequest{System: s.fill(textNamer, nil), Prompt: prompt}
}
