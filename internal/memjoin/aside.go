package memjoin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file is the person's asides (spec/DECISIONS.md item 465). Jae, 19
// December 2026: "when i ask irrelevant questions, shouldn't that be in a
// new frame context that gets popped (with no result) at least when i
// continue with the previous task? or is there a better way to clear that
// from context?"
//
// A question typed in the middle of other work, which has nothing to do
// with that work, stayed in the model's view until the todo around it was
// popped, or for good at the root: read again with every request, and one
// more thing for a small model to mix into the work. /btw keeps such a
// question out, but only when the person thinks of it before they type,
// and for one question with no tool.
//
// Now gnosh does what he describes, by itself. As a turn the person's own
// message began ends in words alone (no tool was called), with every
// message of it answered and work in hand (a todo the session stands in, or
// another message of theirs still open), one side request asks whether the
// exchange is beside that work. If it is, it is an aside, and it stays in
// the view while the person goes on with it. It leaves when the work goes
// on: before a prompt gnosh writes itself goes out (the session's own work
// while the person is away, the news of a command in the background), and
// before a message of the person's that a second side request finds to
// leave the question. The cut is recorded in the session's file as a frame
// entry of its own kind (transcript.OpAside), and it is made before the
// next prompt is stored: it takes the end of the conversation, so a model
// server keeps everything it read before the question, and the prompt that
// follows is all it reads anew.
//
// Nothing is put in the aside's place, and the model is told nothing: its
// view reads as it did before the question. The person still sees all of
// it, is told in a line what left, and the session's file keeps it.
//
// What is never an aside: a turn that called a tool, or was begun by
// anything but the person's own message; a message that was not found
// answered, or whose check closed another message of theirs; a turn in
// which gnosh put anything before the model but the lines that go with
// every typed prompt, since a line told once (a message from another
// machine, a changed setting) would leave with it; and an exchange the
// check did not plainly call beside the work. Every doubt leaves the view
// as it is.

const (
	// metaAside holds the aside the session's last turn left open, as JSON
	// (asideRecord), or nothing once it is cut or let go. The newest one
	// stands.
	metaAside = "mem.aside"
	// maxAsideLabel is how much of an aside's first message the person is
	// told and the session's file keeps as the cut's label.
	maxAsideLabel = 80
	// maxAsideKept is how many characters of each message and of the
	// reply the session keeps with an open aside, for the second check.
	maxAsideKept = 2000
	// maxAsideShown is how many of an aside's messages a check is shown: how
	// it began, and where it stood last.
	maxAsideShown = 3
	// asideWait is how long each of the two checks may take. The second
	// holds the person's message back, so it is short: a check that does
	// not answer in time leaves the view as it is.
	asideWait = 20 * time.Second
)

// asideRecord is an aside that is open: an exchange of words beside the
// work, still in the model's view.
type asideRecord struct {
	// From is the entry of the session's file it begins at.
	From string `json:"from"`
	// Asked is what the person typed in it, message by message, and
	// Answered the last reply to them.
	Asked    []string `json:"asked"`
	Answered string   `json:"answered"`
}

// asideState is the session's asides as the join holds them. It is guarded
// by the join's lock.
type asideState struct {
	// open is the aside the last turn left open, or nil, and kept what the
	// session's file says of it.
	open *asideRecord
	kept string
	// turn is the turn the loop is storing entries of, first the first
	// entry of the session's file it wrote for that turn, and plain says
	// that nothing was stored in it but the person's own messages, the
	// lines that go with them, and replies.
	turn, first string
	plain       bool
	// follow is the turn the person began by going on with the open aside.
	follow string
	// found is what the check of a turn about to end made of it, the aside
	// it leaves open if it ends there; foundIn is that turn.
	found   *asideRecord
	foundIn string
}

// load reads the open aside from the session's log: the newest record.
func (a *asideState) load(entries []transcript.Entry) {
	for i := len(entries) - 1; i >= 0; i-- {
		if e := &entries[i]; e.Type == transcript.TypeMeta && e.Key == metaAside {
			var r asideRecord
			if e.Value != "" && json.Unmarshal([]byte(e.Value), &r) == nil && r.From != "" {
				a.open, a.kept = &r, e.Value
			}
			return
		}
	}
}

// keepAside writes the open aside to the session's log when it changed, so
// that a session started again between a side question and the next prompt
// still takes it out.
func (j *join) keepAside() {
	j.mu.Lock()
	value := ""
	if j.aside.open != nil {
		if raw, err := json.Marshal(j.aside.open); err == nil {
			value = string(raw)
		}
	}
	if value == j.aside.kept {
		j.mu.Unlock()
		return
	}
	j.aside.kept = value
	j.mu.Unlock()
	_, _ = j.ts.Append(transcript.MetaEntry(metaAside, value))
}

// asideLines are the hidden lines that go with every prompt a person types:
// a turn that holds no others is words between the person and the model.
var asideLines = []string{srcMemLine, srcFrameLine, srcRecall}

// asideStored is told each entry the loop has stored, with what was written
// for it. It notes where the turn in hand begins in the session's file, and
// whether anything is in it but an exchange of words.
func (j *join) asideStored(e agent.Entry, written []transcript.Entry) {
	if !j.main || len(written) == 0 {
		return
	}
	switch e.Kind {
	case agent.EntryPrompt, agent.EntryNote, agent.EntryAssistant, agent.EntryResult, agent.EntrySummary:
	default:
		// Nothing the model reads: a line told to the person, the record
		// of a turn's end.
		return
	}
	j.mu.Lock()
	a := &j.aside
	if e.Turn == "" {
		// Written between two turns: the output of a !command the person
		// ran, a summary. It stands after the aside that is open, and a cut
		// made at the next prompt would take it along: the aside is let go,
		// uncut. (So is one the turn just ending would have left open.)
		a.plain = false
		let := a.open != nil
		a.open, a.follow = nil, ""
		j.mu.Unlock()
		if let {
			j.keepAside()
		}
		return
	}
	defer j.mu.Unlock()
	if e.Turn != a.turn {
		a.turn, a.first, a.plain = e.Turn, written[0].UUID, true
	}
	switch e.Kind {
	case agent.EntryPrompt:
		a.plain = a.plain && e.Typed()
	case agent.EntryNote:
		a.plain = a.plain && slices.Contains(asideLines, e.Source)
	case agent.EntryAssistant:
		for _, b := range e.Message.Blocks {
			if b.Type == core.BlockToolUse {
				a.plain = false
			}
		}
	case agent.EntryResult, agent.EntrySummary:
		a.plain = false
	}
}

// asideFound is called as a turn is about to end with the person's messages
// checked: judged are the messages the check looked at and verdicts what it
// said of each. When the turn was an exchange of words in the middle of
// other work, it asks whether that exchange is beside the work, and notes
// the aside the turn then leaves open. A turn that went on with an open
// aside is asked about in the same way, shown what the person typed before
// it in the aside: beside the work, its exchange adds to the aside; else
// the aside is let go with it, uncut.
func (j *join) asideFound(ctx context.Context, a *agent.Agent, te agent.TurnEnd, judged []askJudged, verdicts map[string]askVerdict) {
	j.mu.Lock()
	st := &j.aside
	st.found, st.foundIn = nil, ""
	turn, first, plain := st.turn, st.first, st.plain
	follow := st.follow == te.Turn && st.open != nil
	var open asideRecord
	if follow {
		open = *st.open
	}
	t := j.turn
	served := slices.Clone(j.wakes.served)
	var others []prompt.Ask
	unclosed := false
	for _, r := range j.asks.open {
		if !slices.Contains(served, r.Name) {
			others = append(others, r.line())
		} else {
			// Found answered, and still open: mem refused to close it, so
			// the line of every prompt goes on naming it. Its exchange
			// stays where the model can read the answer.
			unclosed = true
		}
	}
	j.mu.Unlock()

	answer := strings.TrimSpace(te.Text)
	if turn != te.Turn || first == "" || !plain || !t.opened || t.calls != 0 || len(t.asked) == 0 || answer == "" || len(served) == 0 || unclosed {
		return
	}
	// Every message of the turn asked for nothing to be done and was
	// answered, and the check closed nothing else: a word of theirs that
	// closes another message is about the work.
	for _, x := range judged {
		v, ok := verdicts[x.rec.Name]
		if x.heard {
			// Shown to the check for the person's word alone: a message
			// that word just put on hold makes the exchange one about
			// the work.
			if ok && v.holds() {
				return
			}
			continue
		}
		mine := slices.Contains(served, x.rec.Name)
		switch {
		case mine && (!ok || v.verdict != verdictAnswered):
			return
		case !mine && ok && (v.verdict == verdictAnswered || v.verdict == verdictDone):
			return
		case !mine && ok && v.verdict == verdictWaits && v.on == onUser && !x.rec.held():
			// Another message of theirs now waits on them, which it did
			// not before: the exchange put it on hold.
			return
		}
	}
	for _, name := range served {
		if _, ok := verdicts[name]; !ok {
			return
		}
	}
	asked := make([]string, len(t.asked))
	for i, words := range t.asked {
		asked[i] = clipText(words, maxAsideKept)
	}
	rec := asideRecord{From: first, Asked: asked, Answered: clipText(answer, maxAsideKept)}
	stack := j.frames()
	if len(stack) == 0 && len(others) == 0 {
		// No work in hand: the conversation is the work.
		return
	}
	// The exchange is shown to the check with what the person typed before
	// it in the same aside, so that "and in feet?" can be told for what it
	// is.
	shown := asked
	if follow {
		shown = append(slices.Clone(open.Asked), asked...)
		if n := len(shown); n > maxAsideShown {
			shown = append([]string{shown[0]}, shown[n-maxAsideShown+1:]...)
		}
	}
	if typedWaiting(a) || !j.asideBeside(ctx, a, prompt.AsideInput{Stack: stack, Open: others, Asked: shown, Answered: rec.Answered}) {
		// Not beside the work, or not plainly so: nothing is found, and an
		// aside the turn went on with is let go with it, uncut. It could
		// only be cut together with this exchange, which the work may
		// need.
		return
	}
	if follow {
		// The person went on with the aside, and this exchange is beside
		// the work too: it is part of it.
		rec.From, rec.Asked = open.From, append(slices.Clone(open.Asked), asked...)
	}
	j.mu.Lock()
	j.aside.found, j.aside.foundIn = &rec, te.Turn
	j.mu.Unlock()
}

// asideBeside asks a model whether an exchange is beside the work in hand.
// Anything but a plain yes is a no.
func (j *join) asideBeside(ctx context.Context, a *agent.Agent, in prompt.AsideInput) bool {
	req := j.texts.AsideCheck(in)
	var v struct {
		Beside json.RawMessage `json:"beside"`
	}
	return j.asideAsk(ctx, a, "aside-check", req, &v) && string(v.Beside) == "true"
}

// asideLeft asks a model whether the message the person typed after an aside
// leaves it. Anything but a plain "it does not go on with it" is a no: the
// aside then stays where it is.
func (j *join) asideLeft(ctx context.Context, a *agent.Agent, open asideRecord, next string) bool {
	in := prompt.AsideInput{Asked: open.Asked, Answered: open.Answered, Next: next}
	if n := len(in.Asked); n > 2 {
		// A long aside is shown by how it began and where it stood last.
		in.Asked = []string{in.Asked[0], in.Asked[n-1]}
	}
	var v struct {
		GoesOn json.RawMessage `json:"goes_on"`
	}
	return j.asideAsk(ctx, a, "aside-next", j.texts.AsideNext(in), &v) && string(v.GoesOn) == "false"
}

// asideAsk makes one of the two side requests and reads the JSON object of
// its answer into v. It reports whether there was one.
func (j *join) asideAsk(ctx context.Context, a *agent.Agent, purpose string, req prompt.SideRequest, v any) bool {
	if a == nil {
		return false
	}
	// asideWait bounds the whole of it. A side request is given its
	// timeout for each model it tries, and once more after an answer cut
	// short: left to that, a message of the person's would wait several
	// times as long.
	ctx, cancel := context.WithTimeout(ctx, asideWait)
	defer cancel()
	zero := 0.0
	res, err := a.Side(ctx, agent.SideRequest{
		Purpose: purpose, System: req.System, Prompt: req.Prompt,
		MaxTokens: 200, Temperature: &zero, Timeout: asideWait,
	})
	if err != nil {
		return false
	}
	obj, ok := agent.JSONObject(res.Text)
	return ok && json.Unmarshal([]byte(obj), v) == nil
}

// asideTurnEnded is told how a turn ended. The aside its check found stays
// open when the turn ended there, as it would have, with no tool called
// since; any other end leaves none open. One that was open before the turn
// was cut as the turn began, or the turn went on with it and is part of
// what is found.
func (j *join) asideTurnEnded(res agent.TurnResult) {
	if !j.main {
		return
	}
	j.mu.Lock()
	st := &j.aside
	found := st.found
	if found != nil && (st.foundIn != res.Turn || res.Reason != agent.EndCompleted || !st.plain || st.turn != res.Turn) {
		found = nil
	}
	st.open, st.found, st.foundIn, st.follow = found, nil, "", ""
	j.mu.Unlock()
	j.keepAside()
}

// asideAtPrompt is asked as a prompt that starts a turn is about to go out,
// before anything of it is stored. An aside that is open leaves the model's
// view when the work goes on: at a prompt gnosh wrote itself, always, and
// at a message of the person's when a check finds that it leaves the
// aside. One that goes on with it starts a turn that is part of the aside
// if it ends in words alone and its exchange is beside the work too.
//
// A turn decides once. Any other prompt leaves the aside where it is, and
// the turn it starts lets it go uncut unless it is words alone: a hidden
// prompt the person caused (the output of a !command, a skill, an MCP
// prompt), which may be about the side question as well as not; and
// several prompts that start a turn together, or one that starts it while
// a message of the person's still waits, of which one may go on with
// it whatever another does. In plan mode nothing is asked or cut.
func (j *join) asideAtPrompt(ctx context.Context, info agent.LineInfo) {
	if !j.main || !j.run || info.Folded || j.planMode() {
		return
	}
	j.mu.Lock()
	var open asideRecord
	has := j.aside.open != nil
	if has {
		open = *j.aside.open
	}
	decided := info.Turn != "" && j.aside.follow == info.Turn
	j.mu.Unlock()
	if !has || decided {
		return
	}
	a := j.theAgent()
	cut := false
	switch p := info.Prompt; {
	case info.Together > 1:
	case a != nil && typedWaiting(a):
		// A message of the person's waits behind this prompt, or is still
		// being checked on its way in: it joins this turn or follows it,
		// and may go on with the side question. (Two prompts sent
		// together are let in one after the other, so the first can
		// start a turn alone.)
	case asideOwn(p):
		cut = true
	case p.Typed():
		cut = j.asideLeft(ctx, a, open, p.Text)
	}
	if !cut {
		j.mu.Lock()
		j.aside.follow = info.Turn
		j.mu.Unlock()
		return
	}
	j.asideCut(open)
}

// asideOwn reports whether gnosh wrote a prompt itself, as the work going
// on: the session's own work while the person is away, the next prompt of a
// /loop or of a scheduled task, the news of something the session started
// earlier, the "go on" after the session moved. A hidden prompt the person
// caused is not one.
func asideOwn(p agent.Prompt) bool {
	if p.Own || p.Trigger != "" {
		return true
	}
	switch p.Source {
	case app.SourceAway, app.SourceTaskNotification, "cron", "loop", "monitor":
		return true
	}
	return false
}

// asideCut takes an open aside out of the model's view: it records the cut
// in the session's file, at its end, and tells the person. It first has the
// session file's own rule say what the cut would take, and makes none that
// would take a tool call, or nothing.
func (j *join) asideCut(open asideRecord) {
	label := ""
	if len(open.Asked) > 0 {
		label = oneLineClip(open.Asked[0], maxAsideLabel)
	}
	entry := transcript.AsideEntry(open.From, label)
	cuts, _ := j.ts.Preview([]transcript.Entry{entry}, transcript.ViewOptions{})
	ok := len(cuts) == 1 && cuts[0].Messages > 0
	if ok {
		for _, r := range cuts[0].Replies {
			if len(r.Calls) > 0 {
				ok = false
			}
		}
	}
	if ok {
		if _, err := j.ts.Append(entry); err != nil {
			ok = false
			j.tell(agent.LevelWarning, "mem", fmt.Sprintf("Your side question %q could not be taken out of the model's context (%v). It stays there until the todo around it is closed.", label, err))
		}
	}
	j.mu.Lock()
	j.aside.open, j.aside.follow = nil, ""
	j.mu.Unlock()
	j.keepAside()
	if ok {
		j.tell(agent.LevelInfo, "mem", fmt.Sprintf("Your side question %q and its answer left the model's context as the work goes on: about %s tokens. You still see them, and the session's file keeps them.", label, tokenCount(cuts[0].Tokens)))
	}
}
