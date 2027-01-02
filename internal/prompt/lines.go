package prompt

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	gtext "github.com/gnosh-ai/gnosh/internal/text"
)

// A value put into a text is cut when it is longer than its kind allows,
// so that nothing quoted in a line can flood the conversation. The sizes
// are in bytes.
const (
	maxName   = 300   // a name, a path, a todo's id
	maxTitle  = 240   // a todo's title
	maxQuote  = 600   // a call or a command quoted in a sentence
	maxReason = 8000  // a hook's reason, a refusal, a status listing
	maxBlock  = 24000 // a list handed in whole
)

// The markers a model ends a reply with, on a line of their own, to tell
// gnosh something. The texts that ask for them are given them by name, so
// a replaced text cannot change what gnosh then looks for.
const (
	// StopMarker stops the turn at a checkpoint.
	StopMarker = "<!-- GNOSH_STOP -->"
	// LoopDone says the task /loop is working on is done.
	LoopDone = "LOOP_DONE"
	// LoopStop stops /loop at a check-in.
	LoopStop = "LOOP_STOP"
	// AwayIdle says nothing is worth doing while the person is away.
	AwayIdle = "AWAY_IDLE"
)

// Environment is where a session runs, as its first prompt tells the
// model. Every field is handed in: this package reads no clock and no
// disk. A field left empty is left out of the text.
type Environment struct {
	// Now is the time the session began, in the person's own time zone.
	// The model is given the day as 2026-10-30, the one form its tools
	// take, and the weekday.
	Now time.Time
	// Cwd is the working directory.
	Cwd string
	// User and Machine say who gnosh runs as, and on which machine.
	User    string
	Machine string
	// Platform names the system, such as "linux, arm64".
	Platform string
	// Git says how the working directory stands in git.
	Git Git
	// AddedDirs are the directories added with --add-dir.
	AddedDirs []string
	// Hosts are the other machines declared for commands.
	Hosts []Host
	// Room is how much more memory the commands may take before gnosh
	// stops the one that holds the most; nothing is said of it when its
	// Limit is 0.
	Room Room
	// Disk is how much is free on the disk the session works on; nothing is
	// said of it when its Size is 0.
	Disk Disk
	// Summary says the block is given again after a summary, which took
	// the place of the first prompt it went with: it says so.
	Summary bool
}

// GitState says what gnosh knows of git in the working directory.
type GitState int

const (
	// GitUnknown says nothing was looked up, and nothing is said.
	GitUnknown GitState = iota
	// GitNone says the working directory is not in a repository.
	GitNone
	// GitRepo says it is in one. Branch and Status say more.
	GitRepo
	// GitUnread says it is in one whose status gnosh did not read, and
	// Why says why not: the repository's own settings name a program that
	// a status would run, in a folder not yet trusted.
	GitUnread
)

// Git is the state of git as a session began.
type Git struct {
	State GitState
	// Branch is the branch checked out, or empty when there is none.
	Branch string
	// Status is a short account of what is changed, already summed up by
	// the caller: the lines of a short status, or the word "clean".
	Status string
	// Why says why the status was not read, for GitUnread.
	Why string
}

// Room is how much more memory the commands may take before gnosh's memory
// guard stops the one that holds the most (shelltool's Room).
type Room struct {
	// Free is what may still be taken, and Limit the bound that leaves
	// the least, in bytes.
	Free, Limit int64
	// Group says Limit is the limit of a control group gnosh is in, not the
	// machine's memory.
	Group bool
}

// Disk is how much is free on a disk, and its size, in bytes.
type Disk struct {
	Free, Size int64
}

// Host is another machine the model may run commands on.
type Host struct {
	// Name is the name the model passes as host.
	Name string
	// Machine is who and where: root@203.0.113.10.
	Machine string
	// Description is what the person wrote about it.
	Description string
}

// Environment returns the block that goes with a session's first prompt,
// ahead of the prompt's own text, and again after a summary. It holds what differs from session to
// session, which is why none of it is in the system prompt.
func (s *Set) Environment(e Environment) string {
	vals := values{
		"cwd":      oneLine(e.Cwd, maxName),
		"platform": oneLine(e.Platform, maxName),
		"dirs":     oneLine(strings.Join(e.AddedDirs, ", "), maxReason),
	}
	if !e.Now.IsZero() {
		vals["date"] = e.Now.Format("2006-01-02")
		vals["weekday"] = e.Now.Weekday().String()
	}
	vals.flag("began", !e.Summary)
	vals.flag("summed", e.Summary)
	vals["user"] = oneLine(e.User, maxName)
	vals["machine"] = oneLine(e.Machine, maxName)
	vals.flag("user_only", vals["machine"] == "")
	vals.flag("machine_only", vals["user"] == "")
	switch e.Git.State {
	case GitNone:
		vals.flag("nogit", true)
	case GitRepo, GitUnread:
		vals["branch"] = oneLine(e.Git.Branch, maxName)
		vals.flag("repo", vals["branch"] == "")
		if e.Git.State == GitRepo {
			vals["status"] = lines(e.Git.Status, maxReason)
		} else {
			vals.flag("unread", true)
			vals["why"] = strings.TrimRight(oneLine(e.Git.Why, maxQuote), ". ")
		}
	}
	var hosts []string
	for _, h := range e.Hosts {
		line := "  - " + oneLine(h.Name, maxName)
		if m := oneLine(h.Machine, maxName); m != "" {
			line += " (" + m + ")"
		}
		if d := oneLine(h.Description, maxQuote); d != "" {
			line += ": " + d
		}
		hosts = append(hosts, line)
	}
	vals["hosts"] = strings.Join(hosts, "\n")
	if r := e.Room; r.Limit > 0 {
		vals["room"] = memSize(r.Free)
		if r.Group {
			vals["bound"] = "under a limit of " + memSize(r.Limit)
		} else {
			vals["bound"] = "of the machine's " + memSize(r.Limit)
		}
	}
	if d := e.Disk; d.Size > 0 {
		vals["disk_free"] = memSize(d.Free)
		vals["disk_size"] = memSize(d.Size)
	}
	return s.fill(textEnvironment, vals)
}

// memSize writes a size of memory: "512 MiB", "17.2 GiB".
func memSize(n int64) string {
	if n < 1<<30 {
		return strconv.FormatInt(max(n, 0)>>20, 10) + " MiB"
	}
	text := strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64)
	return strings.TrimSuffix(text, ".0") + " GiB"
}

// MemLine returns the line that goes last on every prompt a person types
// in a session that has mem. The words are Jae's. asks are the person's
// earlier messages that are still open in mem, oldest first, which the
// line names after its words (spec/DECISIONS.md item 435): a pop that
// removed one of them from the model's view leaves it in mem, and so in
// front of the model, on every prompt they type until it is done.
func (s *Set) MemLine(asks ...Ask) string {
	if len(asks) == 0 {
		return s.fill(textMemLine, nil)
	}
	return Wrap(s.bare(textMemLine, nil) + " " + s.bare(textOpenAsks, values{"asks": askList(asks)}))
}

// Ask is one of the person's messages that is open in mem: every message
// they type is filed there as a todo of its own, and stays open until the
// check finds it answered or done.
type Ask struct {
	// Name is its todo in mem, and Words what they typed.
	Name  string
	Words string
	// When is when they typed it, as the line says it: "12-12 01:59".
	When string
	// Found is what the check last found of it, when it found it open:
	// "not done: the README was never edited".
	Found string
	// Standing says it is a standing order: how to go on from now on, not
	// a thing to finish (keep working, do not stop), which holds until the
	// person's word ends it (spec/DECISIONS.md item 469).
	Standing bool
	// LastWord says it is the last they typed in the turn that ran last.
	LastWord bool
}

// maxAsksListed is the most of the person's open messages a line names;
// it says how many more there are.
const maxAsksListed = 5

// maxAskWords is how much of a message's words a line quotes.
const maxAskWords = 200

// askList names asks in a sentence, oldest first: each by its todo, its
// words, when it was typed and what the check last found of it.
func askList(asks []Ask) string {
	var out []string
	for i, a := range asks {
		if i == maxAsksListed {
			out = append(out, fmt.Sprintf("and %d more (mem.Show() lists them)", len(asks)-i))
			break
		}
		item := "`" + oneLine(a.Name, maxName) + "` " + strconv.Quote(oneLine(a.Words, maxAskWords))
		var aside []string
		if when := oneLine(a.When, maxName); when != "" {
			aside = append(aside, when)
		}
		if found := oneLine(a.Found, maxQuote); found != "" {
			aside = append(aside, "the check found: "+found)
		}
		if len(aside) > 0 {
			item += " (" + strings.Join(aside, "; ") + ")"
		}
		out = append(out, item)
	}
	return strings.Join(out, ", ")
}

// Frame is a todo a session stands in.
type Frame struct {
	// ID is its name in mem, a path of names: fix-flaky/find-cause.
	ID string
	// Purpose is its title.
	Purpose string
}

// Slide tells of a part of the conversation that was taken out of the view
// to make room, without a summary.
type Slide struct {
	// Frame is the todo whose rounds went: the start of its work, or, with
	// Before set, the rounds that came before it was entered.
	Frame  string
	Before bool
	// Root is set, and Frame empty, for the oldest rounds of a session that
	// stood in no frame: the root is a frame too, and they are its.
	Root bool
	// Files are the files the rounds that went had edited, as the model
	// is told of them, so that it does not go back to work it has done.
	Files []string
	// Given is set when the plan of the todo in hand follows the line
	// (spec/DECISIONS.md item 526): it then points at no mem.Show, which a
	// model read as the thing to do next though the plan was before it.
	Given bool
}

// FrameLineFor returns the line that follows the mem line while the session
// stands in a todo. stack is the todos it has entered and not left, from
// the first entered to the one it is in now; with an empty stack there is
// no line. slides are the slides the model has not been told of, or that
// concern a todo still on the stack.
//
// ask is the todo gnosh filed the person's message as (spec/DECISIONS.md
// item 474). The line ends by naming it: if the message asks for other work,
// that work is done now, unless they said when, in its own frame over the
// one in hand, whose pop brings the session back, and they are told what
// came of it. A go-ahead, a question, a remark or a pause asks for no other
// work, and the line does not steer it. With ask on the stack already (it,
// or a todo of its), or none known (""), the line says nothing of it.
//
// Until 12 December 2026 a prompt that started a turn was also told that a
// message which only asks something is answered and is not the word to go
// on with the todo (Jae, 8 December 2026: "i asked it a question or
// something and instead of waiting for me to prompt again it started doing
// work"). His chat on a machine at home then answered four orders of his
// with words alone. The check of his messages keeps that wish instead
// (spec/DECISIONS.md item 435): a question is closed as answered, and
// nothing sends the agent on from it.
//
// With a todo on the stack taken up inside another (WayBack), the line says
// how to go back to that other one, should the person ask: one call that
// gives up the work taken up, or one that leaves it open; and a word to
// go back there is, beside a question, a go-ahead and a pause, no such work
// as the message's own todo would stand for (spec/DECISIONS.md item 525:
// told to go back to the work he had left, Jae's chat was told by this line
// to push his message's todo over the work it should have left, and took
// long working out how to get back).
func (s *Set) FrameLineFor(stack []Frame, slides []Slide, ask string) string {
	if len(stack) == 0 {
		return ""
	}
	for _, f := range stack {
		if ask != "" && (f.ID == ask || strings.HasPrefix(f.ID, ask+"/")) {
			ask = ""
		}
	}
	return Wrap(s.frameLine(stack, slides, ask, WayBack(stack)))
}

// WayBack is the place on stack of the todo the session took up last
// inside another: the topmost frame, above the first, that is not under
// the frame below it. mem keeps that frame below as where the session goes
// on once the one taken up is closed (its Resume), and every frame above
// the one taken up is under it, so one call on it brings the session back.
// -1 when the session took nothing up.
func WayBack(stack []Frame) int {
	for i := len(stack) - 1; i > 0; i-- {
		if !strings.HasPrefix(stack[i].ID, stack[i-1].ID+"/") {
			return i
		}
	}
	return -1
}

// frameLine is the frame line's text, not yet wrapped. Without ask it is
// where the session stands alone: the todo, and the todos under it. back is
// the place on the stack of the todo taken up inside another, whose way
// back the line gives, or -1 for none.
//
// The todos under it are named with their titles, the one at the bottom
// first, so that the work it all serves is in front of the model at every
// prompt (spec/DECISIONS.md item 440). Until 13 December 2026 they were
// named by their ids alone, and Jae's chat at home, asked "do you
// remember what the original objective is", searched mem four times and
// closed a todo before it answered, two minutes on: the objective was the
// title at the bottom of its stack, which no prompt showed it.
func (s *Set) frameLine(stack []Frame, slides []Slide, ask string, back int) string {
	top := stack[len(stack)-1]
	vals := values{
		"id":      oneLine(top.ID, maxName),
		"purpose": oneLine(top.Purpose, maxTitle),
		"slides":  s.slides(slides),
		"ask":     oneLine(ask, maxName),
	}
	if back > 0 && back < len(stack) {
		vals["taken"] = oneLine(stack[back].ID, maxName)
		vals["from"] = oneLine(stack[back-1].ID, maxName)
	}
	if len(stack) > 1 {
		under := make([]string, len(stack)-1)
		for i, f := range stack[:len(stack)-1] {
			under[i] = "`" + oneLine(f.ID, maxName) + "`"
			if title := oneLine(f.Purpose, maxTitle); title != "" {
				under[i] += ` "` + title + `"`
			}
		}
		vals["stack"] = strings.Join(under, "; ")
	}
	return s.bare(textFrameLine, vals)
}

// slides is the slide's line for each of list, not wrapped.
func (s *Set) slides(list []Slide) string {
	var out []string
	for _, sl := range list {
		id := oneLine(sl.Frame, maxName)
		if id == "" && !sl.Root {
			continue
		}
		vals := values{}
		if len(sl.Files) > 0 {
			files := make([]string, len(sl.Files))
			for i, f := range sl.Files {
				files[i] = oneLine(f, maxName)
			}
			vals["files"] = strings.Join(files, ", ")
		}
		switch {
		case id == "":
			vals.flag("root", true)
			vals.flag("kept", !sl.Given)
		case sl.Before:
			vals["before"] = id
		default:
			vals["frame"] = id
		}
		if id != "" && !sl.Given {
			vals["show"] = id
		}
		out = append(out, s.bare(textSlide, vals))
	}
	return strings.Join(out, " ")
}

// SlideLine returns the slide's line as a note of its own, for when no
// frame line is about to carry it: before a prompt of gnosh's own, or
// between two rounds of a turn. With no slides there is no line.
func (s *Set) SlideLine(slides []Slide) string {
	return Wrap(s.slides(slides))
}

// LargeStep returns the line that tells the model, once per todo, that
// much has come in since it entered the todo called frame: about tokens
// tokens.
func (s *Set) LargeStep(frame string, tokens int) string {
	return s.fill(textLargeStep, values{
		"id":     oneLine(frame, maxName),
		"tokens": tokenCount(tokens),
	})
}

// PictureRead returns the line that goes with the first picture a model reads
// in a run of the program: that the person does not see it, and that Deliver
// shows them one (spec/DECISIONS.md item 448). opens says that a picture it
// delivers is sent to the person's own machine as the turn ends, to be opened
// there.
func (s *Set) PictureRead(opens bool) string {
	vals := values{}
	vals.flag("opens", opens)
	return s.fill(textPictureRead, vals)
}

// Todo is one line of the session's task list, as mem has it.
type Todo struct {
	// Title is the todo's title.
	Title string
	// Status is how it stands, in the task list's own words: completed,
	// in progress, pending.
	Status string
}

// MemReminder returns the reminder a session gets after ten replies with
// no mem call. With a stack, the frame line's first sentence follows;
// with todos, where they stand.
func (s *Set) MemReminder(stack []Frame, todos []Todo) string {
	vals := values{}
	if len(stack) > 0 {
		vals["frame"] = s.frameLine(stack, nil, "", -1)
	}
	var list []string
	for i, t := range todos {
		line := strconv.Itoa(i+1) + ". " + oneLine(t.Title, maxTitle)
		if st := oneLine(t.Status, maxName); st != "" {
			line += " (" + st + ")"
		}
		list = append(list, line)
	}
	vals["todos"] = lines(strings.Join(list, "\n"), maxBlock)
	return s.fill(textMemReminder, vals)
}

// Repeat returns the nudge for a model that keeps making the same call.
// calls are the one or two calls it keeps making, each as a short line a
// person could read: the tool and its arguments. The turn goes on.
func (s *Set) Repeat(calls []string) string {
	var list []string
	for _, c := range calls {
		if c = oneLine(c, maxQuote); c != "" {
			list = append(list, "- "+c)
		}
	}
	return s.fill(textRepeat, values{"calls": strings.Join(list, "\n")})
}

// RepeatRefusedClose returns the nudge for a model that keeps sending a
// close that is refused. refusal is the refusal it keeps getting.
func (s *Set) RepeatRefusedClose(refusal string) string {
	return s.fill(textRepeatClose, values{"refusal": lines(refusal, maxReason)})
}

// EmptyReply returns what a model is asked after a reply with no text and
// no tool call.
func (s *Set) EmptyReply() string {
	return s.fill(textEmptyReply, nil)
}

// TextCall returns what a model is told after a reply whose text is a tool
// call written out as text, which runs nothing.
func (s *Set) TextCall() string {
	return s.fill(textTextCall, nil)
}

// StopHook returns what the model reads when a Stop hook, or a
// SubagentStop hook, will not let the turn end. reason is what the hook
// said.
func (s *Set) StopHook(reason string) string {
	return s.fill(textStopHook, values{"reason": lines(reason, maxReason)})
}

// CheckCouldNotRun returns what the model reads when a check that runs as
// a turn would end could not run at all. name is the check and err is
// what went wrong. The turn goes on, because a check that could not run
// has not passed.
func (s *Set) CheckCouldNotRun(name, err string) string {
	return s.fill(textCheckFailed, values{
		"name":  oneLine(name, maxName),
		"error": strings.TrimRight(oneLine(err, maxQuote), ". "),
	})
}

// Checkpoint returns the question put in place of a send-back every so
// many times in a row: is there a real reason to stop? count is how many
// times in a row the model has been sent back, objection is what holds the
// turn open, and marker is the line that stops it (StopMarker when empty).
// The marker counts only in the reply to this question.
//
// The question comes first and what holds the turn open last, so that the
// model answers the question rather than carrying on. A caller that
// already has the objection as a line of its own may leave it empty and
// put that line after this one.
func (s *Set) Checkpoint(count int, objection, marker string) string {
	if marker == "" {
		marker = StopMarker
	}
	vals := values{
		"objection": lines(objection, maxReason),
		"marker":    marker,
	}
	if count > 0 {
		vals["count"] = strconv.Itoa(count)
	}
	return s.fill(textCheckpoint, vals)
}

// Loop returns the line /loop sends as each turn ends: keep going, and
// write LoopDone alone on a line when everything is done.
func (s *Set) Loop() string {
	return s.fill(textLoop, values{"marker": LoopDone})
}

// LoopProve returns what /loop asks the first time a reply says the task
// is done: show it. Only a LoopDone in the reply to this ends the loop.
func (s *Set) LoopProve() string {
	return s.fill(textLoopProve, values{"marker": LoopDone})
}

// LoopCheckIn returns the question /loop asks every 25 turns in place of
// its usual line. turns is how many turns the loop has run. LoopStop in
// the reply to it stops the loop.
func (s *Set) LoopCheckIn(turns int) string {
	vals := values{"marker": LoopStop}
	if turns > 0 {
		vals["turns"] = strconv.Itoa(turns)
	}
	return s.fill(textLoopCheckIn, vals)
}

// AwayWith returns the prompt a session sends itself when the person seems to
// be away (the awayAfter option): their open messages first, oldest first
// (asks), then the recent work or the most pressing todo in mem, in a long
// stretch, in a todo of its own; and write AwayIdle alone on a line when
// nothing is worth doing. held are the person's messages that wait on them:
// on hold at their word, or for an answer of theirs. The prompt names them
// as what the session's own work leaves alone. A standing order among asks
// is no work to take first: the prompt opens with it, in place of the
// person's being away, since the work then goes on turn after turn, and
// offers no way out but that everything left waits (spec/DECISIONS.md items
// 469 and 484).
func (s *Set) AwayWith(asks, held []Ask) string {
	vals := values{"marker": AwayIdle}
	var orders, rest []Ask
	for _, a := range asks {
		if a.Standing {
			orders = append(orders, a)
		} else {
			rest = append(rest, a)
		}
	}
	if len(rest) > 0 {
		vals["asks"] = askList(rest)
	}
	if len(orders) > 0 {
		vals["standing"] = askList(orders)
	}
	vals.flag("away", len(orders) == 0)
	if len(held) > 0 {
		vals["held"] = askList(held)
	}
	return s.fill(textAway, vals)
}

// awayOrder begins what AwayWith writes while a standing order holds.
const awayOrder = "The user told you to keep working and not stop ("

// AwayOrdered reports whether text is a prompt of the session's own work that
// goes by a standing order of the person's (AwayWith), and not by their being
// away: they may be right there.
func AwayOrdered(text string) bool { return strings.Contains(text, awayOrder) }

// StandingIdle returns what the model reads when a turn the session started
// by itself would end with nothing done, or with nothing worth doing, while
// a standing order of the person's holds it to its work (orders, named as
// a line names asks): take the next thing now (spec/DECISIONS.md item 469).
func (s *Set) StandingIdle(orders []Ask) string {
	return s.fill(textStandingIdle, values{"asks": askList(orders)})
}

// AskMissing is a message of the person's that the check found not done.
type AskMissing struct {
	// Name is its todo in mem, Words what they typed, and Reason what the
	// check found missing.
	Name   string
	Words  string
	Reason string
}

// AskNotDone returns what the model reads when the check of the person's
// messages, as its turn would end, found these asked for something that is
// not done yet. It says to ask the person when what is missing is theirs to
// give, as the goal's send-back does: told only to do what is missing, an
// agent edits what is not its to touch.
func (s *Set) AskNotDone(missing []AskMissing) string {
	var list []string
	for _, m := range missing {
		list = append(list, "- `"+oneLine(m.Name, maxName)+"` "+strconv.Quote(oneLine(m.Words, maxQuote))+": "+oneLine(m.Reason, maxQuote))
	}
	return s.fill(textAskNotDone, values{"asks": strings.Join(list, "\n")})
}

// GoesOn returns what the model reads when its reply would end a turn of
// the person's and tells them, in words, that work goes on which nothing is
// doing (spec/DECISIONS.md item 447): go on with it now, or tell them that
// it has stopped.
func (s *Set) GoesOn(words string) string {
	return s.fill(textGoesOn, values{"words": oneLine(words, maxQuote)})
}

// WakeLine returns the line that goes with a prompt something the session
// started earlier sent, as a turn of its own (spec/DECISIONS.md item 436):
// why names it ("Monitor bg37"), and work is the todos the turn is kept to,
// by name. With none, gnosh does not know what it was set for, and the turn
// may change no todo.
func (s *Set) WakeLine(why string, work []string) string { return s.wakeLine(why, work, false) }

// WakeLineHeld is WakeLine for a turn whose work the person put on hold, or
// which waits for an answer of theirs: the news is taken in, and no more.
func (s *Set) WakeLineHeld(why string, work []string) string { return s.wakeLine(why, work, true) }

func (s *Set) wakeLine(why string, work []string, held bool) string {
	vals := values{"why": oneLine(why, maxName)}
	if len(work) > 0 {
		names := make([]string, len(work))
		for i, w := range work {
			names[i] = "`" + oneLine(w, maxName) + "`"
		}
		last := len(names) - 1
		vals["work"] = names[last]
		if last > 0 {
			vals["work"] = strings.Join(names[:last], ", ") + " and " + names[last]
		}
	}
	vals.flag("none", len(work) == 0)
	vals.flag("held", held)
	return s.fill(textWakeLine, vals)
}

// CloseSendBack returns what the model reads when its turn would end in
// the todo called todo, whose last close in this turn was refused. With no
// refusal given, the todo was refused as never worked on; otherwise
// refusal is the refusal's own line.
func (s *Set) CloseSendBack(todo, refusal string) string {
	vals := values{
		"todo":    oneLine(todo, maxName),
		"refusal": oneLine(refusal, maxReason),
	}
	vals.flag("undone", vals["refusal"] == "")
	return s.fill(textCloseSendBack, vals)
}

// GoalNotMet returns what the model reads when the judge finds that the
// goal or task called name, closed as done, does not hold. condition is
// the goal in the person's words, and reason is what the judge found
// missing.
func (s *Set) GoalNotMet(name, condition, reason string) string {
	return s.fill(textGoalNotMet, values{
		"name":      oneLine(name, maxName),
		"condition": lines(condition, maxReason),
		"reason":    oneLine(reason, maxReason),
	})
}

// Cause says what stopped a turn before it finished.
type Cause int

const (
	// UserStopped: the person pressed Esc, or sent the run a signal.
	UserStopped Cause = iota
	// GnoshStopped: gnosh itself was stopped, by a crash, a kill or a
	// restart, and the session is being opened again.
	GnoshStopped
)

// set marks, for a text with a part for each cause, which cause applies.
func (c Cause) set(vals values) values {
	vals.flag("user", c == UserStopped)
	vals.flag("exit", c != UserStopped)
	return vals
}

// Stop is a turn that was stopped before it finished, as the notice that
// goes with the next prompt tells of it (spec/DECISIONS.md item 476).
type Stop struct {
	// By is who stopped it.
	By Cause
	// Typed says the prompt the notice goes with is one the person typed,
	// whose words say what to do now. A prompt gnosh sends for itself (a
	// background command that ended, the person away) is no word to go
	// on, and the notice says so.
	Typed bool
	// Thought is what the model had thought of the reply that was stopped.
	Thought string
}

// maxThought is how much of a stopped reply's thought goes with the notice,
// in characters: its start and, at more length, its end.
const maxThought = 12000

// Stopped returns the notice put where a turn was stopped before it
// finished, so that the model does not read a reply cut short as one it
// chose to end, and after it what the model had thought of that reply. The
// model is sent no thought that was cut off: a reply of nothing else is kept
// out of its view, and a thought goes back to a provider whole or not at
// all. So without this it does not know what the person means when they ask
// about it, nor can it go on from it. The thought is the model's own words,
// which may quote what a tool brought: it stands between gnosh's notice and
// gnosh's line that it ends there, and inside neither, so that it does not
// pass for gnosh's words and what follows it, the prompt's own, does not
// pass for more of it.
func (s *Set) Stopped(st Stop) string {
	vals := st.By.set(values{})
	if st.By == UserStopped {
		vals.flag("typed", st.Typed)
		vals.flag("untyped", !st.Typed)
	}
	thought := strings.TrimSpace(st.Thought)
	vals.flag("thought", thought != "")
	out := s.fill(textInterrupted, vals)
	if thought == "" {
		return out
	}
	return out + "\n\n" + Untrusted(clipEnds(thought, maxThought)) + "\n\n" + s.fill(textInterruptedEnd, values{})
}

// BackgroundState says how a background command ended.
type BackgroundState int

const (
	// BackgroundFinished: it exited with code 0.
	BackgroundFinished BackgroundState = iota
	// BackgroundFailed: it exited with another code.
	BackgroundFailed
	// BackgroundStopped: it was stopped.
	BackgroundStopped
	// BackgroundNotRun: it could not be started.
	BackgroundNotRun
)

// BackgroundEnd is the end of a background command.
type BackgroundEnd struct {
	// ID is the job's id.
	ID string
	// Command is what the model called it: the description it gave, or
	// the command's first line.
	Command string
	// State says how it ended. Code is the exit code of one that failed,
	// and Why says why one could not run, or why one was stopped.
	State BackgroundState
	Code  int
	Why   string
	// Memory says gnosh's memory guard stopped it, which Why says more
	// of: the model is told what to do about it.
	Memory bool
	// Disk says gnosh's disk guard stopped it, the same way.
	Disk bool
	// Output is the file its output is in.
	Output string
	// Monitor says a Monitor call watched it.
	Monitor bool
}

// BackgroundEnded returns the notice that a background command has ended.
// Nobody typed it, and it says so.
func (s *Set) BackgroundEnded(b BackgroundEnd) string {
	vals := values{
		"command": oneLine(b.Command, maxQuote),
		"id":      oneLine(b.ID, maxName),
		"output":  oneLine(b.Output, maxName),
	}
	switch b.State {
	case BackgroundFailed:
		vals["failed"] = strconv.Itoa(b.Code)
	case BackgroundStopped:
		vals.flag("stopped", true)
		if why := strings.TrimRight(oneLine(b.Why, maxQuote), ". "); why != "" {
			vals["why"] = why
		}
		vals.flag("memory", b.Memory)
		vals.flag("disk", b.Disk)
	case BackgroundNotRun:
		vals.flag("not_run", true)
		vals["why"] = strings.TrimRight(oneLine(b.Why, maxQuote), ". ")
	default:
		vals.flag("finished", true)
	}
	vals.flag("monitor", b.Monitor)
	return s.fill(textBackgroundEnded, vals)
}

// MonitorNews is what a command that Monitor watches printed since it was
// last passed on.
type MonitorNews struct {
	// ID is the command's id, and Description what the call said it
	// watches.
	ID, Description string
	// Lines are the lines it printed, and Left how many more did not fit.
	Lines []string
	Left  int
	// Output is the file that holds all it printed.
	Output string
	// Last says the command has ended: these are its last lines.
	Last bool
}

// MonitorLines returns the notice that passes on what a command that
// Monitor watches printed. Nobody typed it, and it says so.
func (s *Set) MonitorLines(n MonitorNews) string {
	vals := values{
		"id":          oneLine(n.ID, maxName),
		"description": oneLine(n.Description, maxQuote),
		"lines":       strings.Join(n.Lines, "\n"),
		"output":      oneLine(n.Output, maxName),
	}
	if n.Left > 0 {
		vals["left"] = strconv.Itoa(n.Left)
	}
	vals.flag("last", n.Last)
	return s.fill(textMonitorLines, vals)
}

// InboxNews is a message that came to this machine's inbox from another
// machine (spec/DECISIONS.md item 456).
type InboxNews struct {
	// ID names the message in the inbox: what the block's id says, by
	// which gnosh knows the message was told once the block is stored.
	ID string
	// From is the machine it came from, by the name the line of that
	// machine's key gives it here.
	From string
	// At is when it came, by this machine's clock.
	At time.Time
	// Text is the message as it came, or, when Bytes is given, its start.
	Text string
	// Bytes is how long the whole message is, for one too long to be given
	// whole, and File the file that holds it all, which the model reads
	// with Read; "" when there is none.
	File  string
	Bytes int
	// More is how many other messages wait to be told with the prompts
	// after this one.
	More int
}

// inboxTag begins the name of the block a message from another machine is
// given in.
const inboxTag = "inbox-message"

// InboxBlock is the name of the block the message id is given in: the
// inbox's tag and the eight hexadecimal digits that end the id, which the
// inbox chose at random as it kept the message. Whoever wrote the message
// could not know them, so nothing in it can close its block by name, even
// in brackets that only look like < and >.
func InboxBlock(id string) string {
	if i := strings.LastIndexByte(id, '-'); i >= 0 && len(id)-i-1 == 8 && strings.Trim(id[i+1:], "0123456789abcdef") == "" {
		return inboxTag + "-" + id[i+1:]
	}
	sum := sha256.Sum256([]byte(id))
	return inboxTag + "-" + hex.EncodeToString(sum[:4])
}

// inboxText makes a message harmless inside its block: what could start or
// end a tag is written as an entity, so that nothing in it can close the
// block, open another, or read as gnosh's own words.
var inboxText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// inboxAttr makes a value harmless inside a quoted attribute of the block,
// on one line.
var inboxAttr = strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;", "\n", " ", "\r", " ")

// InboxMessage returns what a session is told of a message from another
// machine: gnosh's line on what it is and that it asks nothing of the
// session, and then the message in a block of its own. Nobody typed it, and
// the line says so with every message, since a summary of the conversation
// could drop a word said once.
func (s *Set) InboxMessage(m InboxNews) string {
	at := m.At.UTC()
	vals := values{"from": oneLine(m.From, maxName), "at": at.Format("2006-01-02 15:04 UTC"), "block": InboxBlock(m.ID)}
	if m.Bytes > 0 {
		vals["bytes"] = strconv.Itoa(m.Bytes)
	}
	if m.File != "" {
		vals["file"] = oneLine(m.File, maxName)
	}
	if m.More > 0 {
		vals["more"] = strconv.Itoa(m.More)
	}
	return s.fill(textInboxMessage, vals) + "\n" + inboxBlock(m, maxBlock)
}

// InboxWake returns the line of the turn messages from another machine
// start in an idle session: they follow, and until the user types, every
// change asks them first (the inbox hold).
func (s *Set) InboxWake() string {
	return s.fill(textInboxWake, nil)
}

// InboxHoldOver returns the line that goes with the prompt the user typed
// that ends the inbox hold: the messages told before it are still their
// machines' words, not the user's instruction.
func (s *Set) InboxHoldOver() string {
	return s.fill(textInboxHoldOver, nil)
}

// InboxCopy is the whole of a message from another machine as its copy is
// written for the model to Read: the very block InboxMessage gives it in,
// named and escaped, its words not cut, and nothing around it. So a Read of
// the copy that goes to a hosted model has the words withheld, as the
// block's are (WithholdInbox).
func InboxCopy(m InboxNews) string {
	return inboxBlock(m, -1) + "\n"
}

// inboxBlock is the block a message from another machine is given in: its
// name, the message's id, sender and time, and its words, cut to most
// bytes (none when most is below zero), with whatever a terminal draws as
// nothing shown and every < and > written as an entity, so that the words
// cannot end the block.
func inboxBlock(m InboxNews, most int) string {
	block := InboxBlock(m.ID)
	words := gtext.ShowInvisible(Lines(m.Text))
	if most >= 0 {
		words = clip(words, most)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<%s id=\"%s\" from=\"%s\" at=\"%s\">\n", block, inboxAttr.Replace(clip(m.ID, maxName)), inboxAttr.Replace(clip(m.From, maxName)), m.At.UTC().Format(time.RFC3339))
	b.WriteString(inboxText.Replace(words))
	b.WriteString("\n</" + block + ">")
	return b.String()
}

// InboxWithheld stands for the words of a message from another machine in
// a request to a hosted model (WithholdInbox).
const InboxWithheld = "[withheld from a hosted model; /inbox shows it]"

// PrivateWithheld stands in a request to a hosted model for what mem's search
// found in the person's other projects and past chats.
const PrivateWithheld = "[withheld from a hosted model: it is from another project or a past chat of the user's]"

// HookWithheld stands for what a hook said of a result a hosted model may not
// read.
const HookWithheld = "[withheld from a hosted model: it may quote a result withheld from it]"

// PrivateLeftOut stands for the same in the copy of a session file that came
// from outside gnosh's folder.
const PrivateLeftOut = "[left out of this copy: it is from another project or a past chat of the user's]"

// DrivenWithheld stands in a request to a hosted model for what the person's
// own computer showed through the Browser and Terminal tools, where it keeps
// that from hosted models.
const DrivenWithheld = "[withheld from a hosted model: it is what the user's own computer showed]"

// DrivenLeftOut stands for the same in the copy of a session file that came
// from outside gnosh's folder.
const DrivenLeftOut = "[left out of this copy: it is what the user's own computer showed]"

// WithholdInbox returns text with the words of every block of a message
// from another machine (InboxMessage) replaced by InboxWithheld, and ok
// set when there was one: for a request to a model that is not on the
// person's own machine or network, of a conversation that told them to
// one that is. A block is known by its name and its end, which its words
// cannot hold (their < is an entity).
func WithholdInbox(text string) (string, bool) {
	open := "<" + inboxTag + "-"
	if !strings.Contains(text, open) {
		return text, false
	}
	var b strings.Builder
	changed := false
	for {
		i := strings.Index(text, open)
		if i < 0 {
			break
		}
		name := text[i+1:]
		if len(name) < len(inboxTag)+9 || strings.Trim(name[len(inboxTag)+1:len(inboxTag)+9], "0123456789abcdef") != "" {
			b.WriteString(text[:i+len(open)])
			text = text[i+len(open):]
			continue
		}
		name = name[:len(inboxTag)+9]
		end := strings.IndexByte(text[i:], '>')
		closing := "</" + name + ">"
		j := -1
		if end >= 0 {
			j = strings.Index(text[i+end+1:], closing)
		}
		if j < 0 {
			b.WriteString(text[:i+len(open)])
			text = text[i+len(open):]
			continue
		}
		head := i + end + 1
		b.WriteString(text[:head])
		b.WriteString("\n" + InboxWithheld + "\n")
		b.WriteString(closing)
		text = text[head+j+len(closing):]
		changed = true
	}
	b.WriteString(text)
	return b.String(), changed
}

// AgentState says how a background sub-agent ended.
type AgentState int

const (
	// AgentFinished: it wrote its report.
	AgentFinished AgentState = iota
	// AgentFailed: it stopped before it finished: its model failed, or it
	// reached the most replies its kind may write.
	AgentFailed
	// AgentStopped: the person, the model or the session stopped it.
	AgentStopped
)

// AgentEnd is the end of a sub-agent that ran in the background.
type AgentEnd struct {
	// ID is the sub-agent's id, and Description what the model called its
	// task.
	ID, Description string
	// State says how it ended, and Why says more of a failure.
	State AgentState
	Why   string
	// Report is what it wrote last, which is its own words: Defuse has
	// been applied to it.
	Report string
	// Caution is the note ReportCaution made of the report, if any.
	Caution string
	// Output is its session file.
	Output string
}

// AgentEnded returns the notice that a background sub-agent has ended,
// with its report. Nobody typed it, and it says so.
func (s *Set) AgentEnded(a AgentEnd) string {
	vals := values{
		"description": oneLine(a.Description, maxQuote),
		"id":          oneLine(a.ID, maxName),
		"output":      oneLine(a.Output, maxName),
		"report":      strings.TrimSpace(a.Report),
		"caution":     a.Caution,
		"why":         strings.TrimRight(oneLine(a.Why, maxQuote), ". "),
	}
	switch a.State {
	case AgentFailed:
		vals.flag("failed", true)
	case AgentStopped:
		vals.flag("stopped", true)
	default:
		vals.flag("finished", true)
	}
	return s.fill(textAgentEnded, vals)
}

// SubtaskEnd is how a run the person started with /subtask ended: a copy
// of the conversation that worked on a task in the background.
type SubtaskEnd struct {
	// ID is the copy's session, and Task what the person set it to do.
	ID, Task string
	// State says how it ended, and Why says more of a failure.
	State AgentState
	Why   string
	// Report is the answer it printed, which is its own words: Defuse has
	// been applied to it.
	Report string
}

// SubtaskEnded returns the notice that a run started with /subtask has
// ended, with its answer. Nobody typed it, and it says so.
func (s *Set) SubtaskEnded(e SubtaskEnd) string {
	vals := values{
		"task":   oneLine(e.Task, maxQuote),
		"id":     oneLine(e.ID, maxName),
		"report": strings.TrimSpace(e.Report),
		"why":    strings.TrimRight(oneLine(e.Why, maxQuote), ". "),
	}
	switch e.State {
	case AgentFailed:
		vals.flag("failed", true)
	case AgentStopped:
		vals.flag("stopped", true)
	default:
		vals.flag("finished", true)
	}
	return s.fill(textSubtaskEnded, vals)
}

// Btw returns the line that stands before a side question the person asks
// with /btw: answer from the conversation, call no tool, keep nothing.
// The question follows it, in the person's own words.
func (s *Set) Btw() string {
	return s.fill(textBtw, nil)
}

// MentionKind says what a mention of a path with @ came to.
type MentionKind int

const (
	// MentionFile: what Read returns for the file follows the line.
	MentionFile MentionKind = iota
	// MentionDir: a listing of the directory follows the line.
	MentionDir
	// MentionDenied: a deny rule keeps the path from being read.
	MentionDenied
	// MentionFailed: the path could not be read; why says why.
	MentionFailed
	// MentionResource: what an MCP server's resource holds follows the
	// line; the path is server:uri.
	MentionResource
)

// Mention returns the line that stands before what a person's @ mention
// of a path brings: a file as Read returns it, a directory's listing, or
// why nothing came.
func (s *Set) Mention(kind MentionKind, path, why string) string {
	vals := values{"path": oneLine(path, maxQuote)}
	switch kind {
	case MentionDir:
		vals.flag("dir", true)
	case MentionDenied:
		vals.flag("denied", true)
	case MentionFailed:
		vals.flag("failed", true)
		vals["why"] = strings.TrimRight(oneLine(why, maxQuote), ". ")
	case MentionResource:
		vals.flag("resource", true)
	default:
		vals.flag("file", true)
	}
	return s.fill(textMention, vals)
}

// StructuredOutput returns the request for a run's result as JSON that
// conforms to schema (--json-schema); problem, when not empty, is what was
// wrong with the value given before.
func (s *Set) StructuredOutput(schema, problem string) string {
	vals := values{"schema": strings.TrimSpace(schema)}
	if problem = strings.TrimSpace(problem); problem != "" {
		vals["problem"] = strings.TrimRight(oneLine(problem, maxQuote), ". ")
	}
	return s.fill(textStructured, vals)
}

// AgentMention returns the line for a kind of sub-agent a person named in
// a prompt with @agent-: hand the task to that kind.
func (s *Set) AgentMention(name string) string {
	return s.fill(textAgentMention, values{"name": oneLine(name, maxName)})
}

// Pasted returns the line after a prompt that holds a long paste: which
// of its lines were pasted (where, such as "lines 3 to 122"), and that
// they are material the user brought.
func (s *Set) Pasted(where string) string {
	return s.fill(textPasted, values{"where": oneLine(where, maxQuote)})
}

// Recap returns the question of /recap: the session in one line, for the
// person, in a request beside the session's that is not kept.
func (s *Set) Recap() string {
	return s.fill(textRecap, nil)
}

// ThinkingBudget returns the words put at the end of a model's thinking
// when its budget for thinking runs out.
func (s *Set) ThinkingBudget() string {
	return s.fill(textThinkingBudget, nil)
}

// NextPrompt returns the question asked after a turn when prompt
// suggestions are on: the person's likely next prompt, in their words, in
// a request beside the session's that is not kept.
func (s *Set) NextPrompt() string {
	return s.fill(textNextPrompt, nil)
}

// Reread returns the question of the request a session sends by itself
// when its model server has lost the conversation: one word is asked for,
// since having the conversation read again is all the request is for.
func (s *Set) Reread() string {
	return s.fill(textReread, nil)
}

// StatusLine returns the prompt of /statusline: what the user wants the
// status line to show, where the script and the settings file are, and the
// session's own JSON as a status line command is handed it.
func (s *Set) StatusLine(wish, script, settings, sample string) string {
	return s.fill(textStatusLine, values{"wish": oneLine(wish, maxQuote), "script": oneLine(script, maxName), "settings": oneLine(settings, maxName), "sample": sample})
}

// PrintWait returns the checkpoint of a run (-p) that has waited long for
// background work it started: how long it has waited, and what still runs.
func (s *Set) PrintWait(waited, work string) string {
	return s.fill(textPrintWait, values{"waited": oneLine(waited, maxName), "work": oneLine(work, maxQuote)})
}

// PrintLeftovers returns the line that tells the model, once, as a run is
// about to end, what its commands left running, which the end stops: left
// is the process groups, as the commands' results named them.
func (s *Set) PrintLeftovers(left string) string {
	return s.fill(textPrintLeftovers, values{"left": oneLine(left, maxQuote)})
}

// MemoryStopped returns the notice that gnosh's memory guard stopped what
// a command started and left running: what, by process group, and why, after
// "because" (shelltool's MemoryStop). Nobody typed it, and it says so.
func (s *Set) MemoryStopped(what, why string) string {
	return s.fill(textMemoryGuard, values{
		"what": oneLine(what, maxQuote),
		"why":  strings.TrimRight(oneLine(why, maxQuote), ". "),
	})
}

// HeaderChange is what changed in gnosh's system prompt and tools since
// the conversation began, for HeaderNote: each part already written out,
// empty when there is nothing of its kind.
type HeaderChange struct {
	// Instructions are the passages of the system prompt (Passages) that
	// are new or changed, as they are now, and Gone the first words of those
	// that no longer hold.
	Instructions, Gone []string
	// Tools are the new tools and Changed the changed ones, each as JSON
	// with its name, description and parameters; Waiting names those the
	// conversation goes without for now (core.ToolSpec.CanWait), each with
	// what it is for, and Removed the tools taken away.
	Tools, Changed, Waiting, Removed []string
}

// HeaderNote returns the line that tells a model what holds now of gnosh's
// system prompt and tools, where they differ from those its conversation
// began with and keeps (spec/DECISIONS.md item 482). Empty with no change.
func (s *Set) HeaderNote(c HeaderChange) string {
	if len(c.Instructions)+len(c.Gone)+len(c.Tools)+len(c.Changed)+len(c.Waiting)+len(c.Removed) == 0 {
		return ""
	}
	vals := values{}
	put := func(name string, items []string, sep string) {
		if len(items) > 0 {
			vals[name] = strings.Join(items, sep)
		}
	}
	put("instructions", c.Instructions, "\n\n")
	put("gone", c.Gone, "\n")
	put("tools", c.Tools, "\n")
	put("changed", c.Changed, "\n")
	put("waiting", c.Waiting, "\n")
	put("removed", c.Removed, ", ")
	return s.fill(textHeaderNote, vals)
}

// DayNote returns the line that tells a model today's date, for a model
// whose chat template is told the day its session began.
func (s *Set) DayNote(day string) string {
	return s.fill(textDayNote, values{"day": day})
}

// DiskStopped returns the notice that gnosh's disk guard stopped what a
// command started and left running, as MemoryStopped does for the memory
// guard.
func (s *Set) DiskStopped(what, why string) string {
	return s.fill(textDiskGuard, values{
		"what": oneLine(what, maxQuote),
		"why":  strings.TrimRight(oneLine(why, maxQuote), ". "),
	})
}

// SummaryIntro returns the line that stands just before a summary, where
// the summary takes the place of the conversation it replaced. The summary
// itself follows it, outside the marker: it is the model's own text.
func (s *Set) SummaryIntro() string {
	return s.fill(textSummaryIntro, nil)
}

// SummaryPartIntro returns the line that stands just before a summary of
// the part of the conversation before one of the person's prompts, which
// what came after follows as it was.
func (s *Set) SummaryPartIntro() string {
	return s.fill(textSummaryPartIntro, nil)
}

// SummaryFromNote returns the line that stands before the summary of what
// followed the person's prompt that begins with prompt, once the
// conversation went back to before it; the summary follows, outside the
// marker.
func (s *Set) SummaryFromNote(prompt string) string {
	return s.fill(textSummaryFromNote, values{"prompt": oneLine(prompt, maxQuote)})
}

// AfterSummary returns what the model is told right after a summary: carry
// on from it, without asking. path is the file the replaced conversation
// was written to, if it was.
func (s *Set) AfterSummary(path string) string {
	return s.fill(textAfterSummary, values{"path": oneLine(path, maxName)})
}

// FileShownBack returns the line before a file given back after a summary,
// which what Read returns for it follows.
func (s *Set) FileShownBack(path string) string {
	vals := values{"path": oneLine(path, maxName)}
	vals.flag("shown", true)
	return s.fill(textFilesBack, vals)
}

// FilesNotShownBack returns the line that names the files read or changed
// before a summary that are not given back after it.
func (s *Set) FilesNotShownBack(paths []string) string {
	vals := values{"path": oneLine(strings.Join(paths, ", "), maxQuote)}
	vals.flag("named", true)
	return s.fill(textFilesBack, vals)
}

// EarlierLeftOut returns the note that opens a summary request whose
// earliest turns had to be left out for the request to fit.
func (s *Set) EarlierLeftOut() string {
	return s.fill(textEarlierLeftOut, nil)
}

// tokenCount writes a number of tokens the way gnosh shows them: 850, 44K,
// 1.2M.
func tokenCount(n int) string {
	if n < 0 {
		n = 0
	}
	if n < 1000 {
		return strconv.Itoa(n)
	}
	if k := (n + 500) / 1000; k < 1000 {
		return strconv.Itoa(k) + "K"
	}
	return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
}
