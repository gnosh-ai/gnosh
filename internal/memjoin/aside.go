package memjoin

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/tools/fstools"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file is the person's exchanges: what they type, and all that answers
// it, as a frame gnosh opens and closes by itself (spec/gnosh/frames.md
// section 16; spec/DECISIONS.md items 465, 473 and 475).
//
// Jae, 19 December 2026: "when i ask irrelevant questions, shouldn't that
// be in a new frame context that gets popped (with no result) at least when
// i continue with the previous task? or is there a better way to clear that
// from context?" And on the 20th, of the rule that such an exchange stayed
// when its answer took a call that did more than read, or read outside the
// session's folders: "sometimes writes (not read-only) can still be safe,
// or reads outside the session's folders too. think it through, and come
// up with a complete solution. and still can't it be in its own frame and
// popped with an answer?"
//
// What a person types in the middle of other work stayed in the model's
// view with everything the agent did to answer it, until the todo around
// it was popped, or for good at the root: read again with every request.
// /btw keeps a question out, but only when the person thinks of it before
// they type, and for one question with no tool.
//
// Now a turn the person's own message began, which ends with every message
// of it closed (answered, or done), is an exchange: a frame of its own.
// One side request asks what of it is needed later, and it is popped when
// the conversation goes on to something else: before a prompt gnosh writes
// itself goes out (the session's own work while the person is away, the
// news of a command in the background), and before a message of the
// person's that a second side request finds to leave the exchange. Until
// then it stays whole in the view, and the person goes on with it as they
// like.
//
// What the pop leaves is the frame's result, and there are two kinds:
//
//   - An aside is an exchange beside the work in hand: a side question, or
//     an errand that has nothing to do with the work. Nothing in it is
//     needed later, and all of it goes: the person's words, the calls and
//     what they returned, the answers. If its calls changed something (a
//     file edited, a command that is not read-only, anything kept in mem
//     but a thought), one hidden line stands where it was and names what:
//     the work knows as much of the world after it as before, or is told.
//     One that only looked leaves nothing, and the model's view reads as
//     it did before the person's words.
//   - An answered exchange is one the work needs the words of, and no
//     more: it is popped with its answer. Its tool calls go, with what
//     they returned, and what the person typed and all the agent said
//     stay, with one hidden line after them that says so. This is only
//     for an exchange whose calls all looked, and returned enough to be
//     worth taking: one whose calls did more and which is not beside
//     the work is work, and stays whole.
//
// Either cut is recorded in the session's file as a frame entry of its own
// kind (transcript.OpAside, OpAnswered) with the line it leaves as its
// result, and it is made before the next prompt is stored: it takes the end
// of the conversation, so a model server keeps everything it read before
// the exchange. The files read in what was cut are forgotten, as after a
// pop. The person still sees all of it, is told in a line when an exchange
// is found to be an aside and when either kind has left, and the session's
// file keeps it.
//
// An aside that gnosh's own prompt popped may be gone on with all the
// same, the work having gone on while the person read the answer: their
// next message is put to the second check once, and on a plain "it goes
// on with it" the model is given the words of the exchange again.
//
// What is never an exchange: a turn begun by anything but the person's own
// message, or one that did not end as turns do; a message that was not
// found closed (work still open is work); a turn in which a call moved a
// frame, put a question to the person, entered or left plan mode or a work
// tree, started something that goes on after it, or was refused or
// stopped. And what is never an aside: an exchange
// whose check closed another message of theirs or put one on hold; one
// with no work in hand to be beside (the conversation is then the work);
// one that edited a file the session had read or written before it
// began, or ran a command that names one; one whose words are more than
// a check reads, since it is cut whole on what its checks answer, and
// one shown a part of it would let the rest go unread; and one
// in which gnosh put anything before the model but the lines that go
// with every typed prompt, since a line told once (a message from
// another machine, a changed setting) would leave with it. Every doubt
// leaves more in the view.

const (
	// metaAside holds the exchange the session's last turn left open, as
	// JSON (asideRecord), or nothing once it is cut or let go. The newest
	// one stands.
	metaAside = "mem.aside"
	// maxAsideLabel is how much of an exchange's first message the person
	// is told and the session's file keeps as the cut's label.
	maxAsideLabel = 80
	// maxAsideKept is how many characters of each message the session
	// keeps with an open exchange for what the person is told and the line
	// it leaves; and of each turn of an exchange too long to be shown to a
	// check whole.
	maxAsideKept = 2000
	// maxAsideShown is how many of an exchange's messages are kept for
	// those, and how many turns of one too long to be shown whole: how it
	// began, and where it stood last.
	maxAsideShown = 3
	// asideWait is how long each of the two checks may take. The second
	// holds the person's message back, so it is short: a check that does
	// not answer in time leaves the view as it is.
	asideWait = 20 * time.Second
	// asideWaitShort is how long the second check may take where a miss
	// costs nothing: of an exchange whose words stay, and of an aside
	// that may be given back.
	asideWaitShort = 8 * time.Second
	// maxAsideCalled is how many of an exchange's calls that only looked,
	// and how many of those that did more, its check is shown, and
	// maxAsideCall how many characters of each.
	maxAsideCalled = 8
	maxAsideCall   = 160
	// maxAsideDid is how many of each kind of thing an exchange's calls did
	// besides looking (files edited, changes to mem, other calls) are kept
	// by name for the line an aside leaves.
	maxAsideDid = 12
	// maxAsideReads is how many files read an open exchange keeps by name,
	// to forget them when it is cut. One that read more is let go, uncut:
	// a cut that forgot only some of them would leave the model free to
	// change a file from a copy it no longer has.
	maxAsideReads = 400
	// srcAsideBack is the source of the hidden line that gives the model a
	// side question again which gnosh's own prompt had taken out of its
	// view, when the person's next message goes on with it (asideBack).
	srcAsideBack = "aside-back"
)

// minAnsweredBytes is the least its calls must have returned, in bytes, for
// an exchange to be popped with its answer: under it the calls are not
// worth the check that would take them, and stay. (An aside is another
// matter: it goes for what it is about, whatever its size.)
var minAnsweredBytes = 4000

// asidePart is one turn of an exchange: what the person typed in it, and
// all the agent said in it, between its calls and after them.
type asidePart struct {
	Asked []string `json:"asked,omitempty"`
	Said  string   `json:"said,omitempty"`
}

// shown is the record's turns as a check is shown them.
func (r asideRecord) shown() []prompt.AsidePart {
	out := make([]prompt.AsidePart, len(r.Parts))
	for i, p := range r.Parts {
		out[i] = prompt.AsidePart{Asked: p.Asked, Said: p.Said}
	}
	return out
}

// keptParts is what a record keeps of an exchange's turns. Of one its
// checks are shown whole, all of them as they are: the second check reads
// them again. Of a longer one, whose words stay whatever a check says,
// how it began and where it stood last, each in short.
func keptParts(parts []asidePart, whole bool) []asidePart {
	if whole {
		return parts
	}
	if n := len(parts); n > maxAsideShown {
		parts = append([]asidePart{parts[0]}, parts[n-maxAsideShown+1:]...)
	}
	out := make([]asidePart, len(parts))
	for i, p := range parts {
		out[i].Said = clipMiddle(p.Said, maxAsideKept)
		for _, words := range p.Asked {
			out[i].Asked = append(out[i].Asked, clipText(words, maxAsideKept))
		}
	}
	return out
}

// asideRecord is an exchange that is open: answered, still whole in the
// model's view, and to be cut when the conversation goes on to something
// else.
type asideRecord struct {
	// From is the entry of the session's file it begins at. It is kept as
	// "at", where a gnosh before the turns of an exchange were kept wrote
	// "from": such a gnosh finds no "from" in a record of this one's and
	// leaves the exchange alone, where it would cut whole what is now
	// popped with its answer, or an errand with no line to say what it
	// did. Was is what such a gnosh wrote: a record with it is one of
	// theirs, and is let go (load).
	From string `json:"at"`
	Was  string `json:"from,omitempty"`
	// Asked is what the person typed in it, message by message (of many,
	// how it began and where it stood last): what the person is told of
	// it and the line it leaves are made of these.
	Asked []string `json:"asked"`
	// Parts are its turns, in order: what the person typed in each and all
	// the agent said in it. Of an aside they are whole: it is cut whole on
	// what its checks answer, so each check reads all of it
	// (prompt.AsideInput.Whole). Of an exchange whose words stay they may
	// be in short.
	Parts []asidePart `json:"parts,omitempty"`
	// Words says it is no aside: when it is cut its calls go, and what the
	// person typed and what the agent said stay. An aside goes whole.
	Words bool `json:"words,omitempty"`
	// Calls is how many tool calls stand in it. The cut takes them all,
	// with what they returned, and is made only if it takes no other. Size
	// is how much they returned, in bytes.
	Calls int `json:"calls,omitempty"`
	Size  int `json:"size,omitempty"`
	// Changed counts those of them that did more than look (asideCall),
	// which only an aside holds. Files, Mem and Did name them for the
	// line it leaves: the files edited, as the calls gave them; what was
	// changed in mem; and the other calls, each in short.
	Changed int      `json:"changed,omitempty"`
	Files   []string `json:"files,omitempty"`
	Mem     []string `json:"mem,omitempty"`
	Did     []string `json:"did,omitempty"`
	// Unnamed counts the things they did that are over what is kept by
	// name. Moved says one of them left the shell in another folder: the
	// line says where it stands.
	Unnamed int  `json:"unnamed,omitempty"`
	Moved   bool `json:"moved,omitempty"`
	// Reads are the files its calls read as far as the gate could tell, a
	// command's among them: the cut forgets them.
	Reads []string `json:"reads,omitempty"`
	// Last is the last entry of the session's file that is of it: the cut
	// is made only while nothing the model reads stands after it.
	Last string `json:"last,omitempty"`
	// Since is the count of its first turn among the turns this run of
	// the program has seen (asideState.seq); 0 in a record read back
	// from the session's file. The files first seen from that turn on are
	// its own, and are no longer the session's once an aside is cut.
	Since int `json:"-"`
	// Told says the person was told that it is a side question.
	Told bool `json:"told,omitempty"`
}

// asideCalling is a tool call of a reply whose result is still to come: the
// call in short, and its arguments.
type asideCalling struct {
	line  string
	input json.RawMessage
}

// asideState is the session's exchanges as the join holds them. It is
// guarded by the join's lock.
type asideState struct {
	// open is the exchange the last turn left open, or nil, and kept what
	// the session's file says of it.
	open *asideRecord
	kept string
	// turn is the turn the loop is storing entries of, and first the first
	// entry of the session's file it wrote for that turn. fit says nothing
	// in the turn rules an exchange out (asideCall, a summary), and plain
	// that nothing was stored in it but the person's own messages, the
	// lines that go with them, and replies with their calls and results:
	// only such a turn can be an aside.
	turn, first string
	fit, plain  bool
	// calls counts the tool calls of the turn in hand whose results are
	// stored, and changedN those of them that did more than look. looked
	// and did say the two kinds in short, for the check; files, mem and
	// ran are what the second kind did, for the line an aside leaves.
	// size is how much the calls returned, in bytes, and moved says one of
	// them left the shell in another folder.
	calls, changedN int
	looked, did     []string
	files, mem, ran []string
	size            int
	unnamed         int
	moved           bool
	// seen is the files the session has read or written, each as a call's
	// result named it (and as its links lead), with the count of the turn
	// it was first seen in; seq counts the turns as their entries are
	// stored, and since is the count of the first turn of the exchange in
	// hand. A file seen before that turn is the work's: an errand that
	// edits or names one is no aside, whatever a check says (seenBefore).
	// It is read from the session's file as the session starts, since the
	// file tools' own record forgets what a pop or a slide took.
	seen       map[string]int
	seq, since int
	// gone is the aside a prompt of gnosh's own took out of the view last,
	// until the person types again: their message may go on with it
	// (asideBack). back is the one given back to the model with the
	// prompt that began the turn backTurn: that turn goes on with it.
	gone, back *asideRecord
	backTurn   string
	// older is an exchange the session's file holds open as a gnosh
	// before the turns of one were kept noted it: it is let go, and the
	// person told at the next prompt.
	older *asideRecord
	// grew is the turn that went on with an aside and made it longer than
	// a check reads whole: if the aside stays, that is the reason told.
	grew string
	// calling holds each call of the turn's replies, by its id, until its
	// result is stored, and changed names the calls on mem or on a machine
	// of which something was kept (onKept), until then.
	calling map[string]asideCalling
	changed map[string]bool
	// reads are the files the calls read, last the last entry of the turn
	// that the model reads, and said the words of its replies.
	reads []string
	last  string
	said  []string
	// follow is the turn the person began by going on with the open
	// exchange.
	follow string
	// found is what the check of a turn about to end made of it, the
	// exchange it leaves open if it ends there; foundIn is that turn.
	found   *asideRecord
	foundIn string
}

// load reads the open exchange from the session's log, the newest record,
// and the files the session has read or written so far, from the results
// of its file tools.
func (a *asideState) load(entries []transcript.Entry) {
	a.seen, a.seq, a.since = map[string]int{}, 1, 1
	// (Not the files only a cut aside touched: those were never the
	// work's. An aside's range runs from the entry it names to its own.)
	at := map[string]int{}
	for i := range entries {
		if id := entries[i].UUID; id != "" {
			at[id] = i
		}
	}
	cut := make([]bool, len(entries))
	for i := range entries {
		if e := &entries[i]; e.Type == transcript.TypeFrame && e.Op == transcript.OpAside {
			if from, ok := at[e.Anchor]; ok && from < i {
				for k := from; k < i; k++ {
					cut[k] = true
				}
			}
		}
	}
	for i := range entries {
		if e := &entries[i]; !cut[i] && e.Type == transcript.TypeUser && e.Source == transcript.SourceToolResults {
			for _, p := range resultFiles(e) {
				a.seen[p] = 0
			}
		}
	}
	for i := len(entries) - 1; i >= 0; i-- {
		if e := &entries[i]; e.Type == transcript.TypeMeta && e.Key == metaAside {
			var r asideRecord
			if e.Value != "" && json.Unmarshal([]byte(e.Value), &r) == nil && (r.From != "" || r.Was != "") {
				if a.kept = e.Value; r.From != "" && len(r.Parts) > 0 {
					a.open = &r
				} else {
					// Noted by a gnosh before the turns of an exchange were
					// kept: this one cuts only what it noted itself.
					if r.From == "" {
						r.From = r.Was
					}
					r.Was = ""
					a.older = &r
				}
			}
			return
		}
	}
}

// keepAside writes the open exchange to the session's log when it changed,
// so that a session started again between an exchange and the next prompt
// still cuts it.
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

// asideLines are the hidden lines that go with every prompt a person types,
// and the line that gives a side question back, which is of the aside it
// goes on with: a turn that holds no others was put nothing before the
// model that would be lost with it.
var asideLines = []string{srcMemLine, srcFrameLine, srcRecall, srcElsewhere, srcAsideBack}

// asideStored is told each entry the loop has stored, with what was written
// for it. It notes where the turn in hand begins in the session's file,
// what its calls did, and whether anything in it rules an exchange, or an
// aside, out.
func (j *join) asideStored(e agent.Entry, written []transcript.Entry) {
	if !j.main {
		return
	}
	// What the gate found of a call is asked for once, whatever comes of
	// the turn: it keeps the answer until then.
	var gate app.Looked
	known := false
	if e.Kind == agent.EntryResult && j.s != nil && j.s.Looked != nil {
		gate, known = j.s.Looked(e.ToolUseID)
	}
	// (And whether an asked frame may still begin at the person's message:
	// asklead.go.)
	j.leadStored(e, written, gate, known)
	if len(written) == 0 {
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
		// ran, a summary. It stands after the exchange that is open, and a
		// cut made at the next prompt would take it along: the exchange is
		// let go, uncut. (So is one the turn just ending would have left
		// open.)
		a.fit, a.plain = false, false
		was := a.open
		a.open, a.follow = nil, ""
		j.mu.Unlock()
		if was != nil {
			j.keepAside()
			j.asideStays(*was, asideFollowed)
		}
		return
	}
	defer j.mu.Unlock()
	if e.Turn != a.turn {
		a.turn, a.first, a.fit, a.plain = e.Turn, written[0].UUID, true, true
		a.calls, a.changedN, a.looked, a.did = 0, 0, nil, nil
		a.files, a.mem, a.ran, a.calling = nil, nil, nil, nil
		a.reads, a.last, a.said = nil, "", nil
		a.size, a.moved, a.unnamed = 0, false, 0
		// Another turn: one that goes on with the open exchange is of it,
		// and any other begins what may be an exchange of its own.
		a.seq++
		if a.follow != e.Turn || a.open == nil {
			a.since = a.seq
		}
	}
	for i := len(written) - 1; i >= 0; i-- {
		if t := written[i].Type; t == transcript.TypeUser || t == transcript.TypeAssistant {
			a.last = written[i].UUID
			break
		}
	}
	switch e.Kind {
	case agent.EntryPrompt:
		a.plain = a.plain && e.Typed()
		if !e.Typed() && asideOwn(agent.Prompt{Hidden: e.Hidden, Source: e.Source}) {
			// News of gnosh's own came into the turn (a command in the
			// background ended, a Monitor's lines): what the turn did
			// for it is the work's, and the turn no exchange.
			a.fit = false
		}
	case agent.EntryNote:
		a.plain = a.plain && slices.Contains(asideLines, e.Source)
	case agent.EntryAssistant:
		if text := strings.TrimSpace(e.Message.Text()); text != "" {
			a.said = append(a.said, text)
		}
		// Its tool calls are judged as their results are stored, and said
		// to the check as the model wrote them.
		for _, b := range e.Message.Blocks {
			if b.Type != core.BlockToolUse {
				continue
			}
			if a.calling == nil {
				a.calling = map[string]asideCalling{}
			}
			a.calling[b.ID] = asideCalling{line: asideCallLine(b.Name, b.Input), input: b.Input}
		}
	case agent.EntryResult:
		j.asideCall(e, gate, known)
	case agent.EntrySummary:
		a.fit, a.plain = false, false
	}
}

// cutFrom is Contribution.CutFrom: the entries at which an exchange may yet
// be cut are the first of the turn in hand, or of the last one, and the
// first of the exchange that is open.
func (j *join) cutFrom() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	from := []string{j.aside.first}
	if j.aside.open != nil {
		from = append(from, j.aside.open.From)
	}
	return from
}

// asideCallLine is a tool call in short, as a check is shown it and as the
// line an aside leaves names it: the tool, and the file it names, or else
// the command's line, the code, or its arguments as they were written.
func asideCallLine(tool string, input json.RawMessage) string {
	var args struct {
		File     string `json:"file_path"`
		Notebook string `json:"notebook_path"`
	}
	if json.Unmarshal(input, &args) == nil && args.File+args.Notebook != "" {
		return oneLineClip(tool+": "+args.File+args.Notebook, maxAsideCall)
	}
	return oneLineClip(tool+": "+callText(&event{tool: tool, input: input}), maxAsideCall)
}

// asideCall notes what one tool call of the turn in hand did, as its result
// is stored. gate is what the permission gate found of the call as it let
// it run, when known. The caller holds the join's lock.
//
// A call only looked when it changed nothing, so that the work knows as
// much of the world after it as before: a file read, a search, a page
// fetched, a command the permission engine finds read-only (wherever it
// reads), a lookup of the session's own, a call on mem of which nothing was
// kept, and a thought kept in mem, which is what a thought is for.
//
// A call did more when it moved the shell to another folder, and when the
// gate does not know it to read only: an edit, a command that may change
// something, a tool gnosh knows nothing of, a call on a machine that kept
// something or failed (a machine may keep what a failed call did). Those
// are counted and named, a failed one as failed: only an aside may hold
// one, and it leaves a line that names them. An edit of a file the session
// had read or written before the exchange began is the work's own, and its
// exchange no aside, whatever a check says.
//
// A third kind rules an exchange out, since no line can stand for it: a
// call that moved a frame; one between the session and the person (a
// question to them, whose answer is theirs; plan mode or a work tree
// entered or left); one that was refused or stopped; and one that started
// something which goes on after it (a command in the background, a
// Monitor, a sub-agent, a scheduled prompt): the exchange is then not over,
// and its news is heard of again.
func (j *join) asideCall(e agent.Entry, gate app.Looked, known bool) {
	a := &j.aside
	c := a.calling[e.ToolUseID]
	delete(a.calling, e.ToolUseID)
	kept := a.changed[e.ToolUseID]
	delete(a.changed, e.ToolUseID)
	if e.Input != nil {
		// The gate changed the call's arguments: it ran with these.
		c = asideCalling{line: asideCallLine(e.ToolName, e.Input), input: e.Input}
	}
	if c.line == "" {
		c.line = e.ToolName
	}
	a.calls++
	a.size += len(core.TextOf(e.Result.Content))
	a.reads = append(a.reads, gate.Reads...)
	if id, _ := triggerOf(e); e.Denied || e.Interrupted || gate.Person || id != "" {
		a.fit, a.plain = false, false
		return
	}
	looks := func() {
		if len(a.looked) < maxAsideCalled {
			a.looked = append(a.looked, c.line)
		}
	}
	does := func(list *[]string, what ...string) {
		a.changedN++
		line := c.line
		if e.Result.IsError {
			line += " (failed)"
		}
		if len(a.did) < maxAsideCalled {
			a.did = append(a.did, line)
		}
		for _, w := range what {
			if w == c.line {
				w = line
			}
			switch {
			case w == "" || slices.Contains(*list, w):
			case len(*list) >= maxAsideDid:
				a.unnamed++
			default:
				*list = append(*list, w)
			}
		}
	}
	names := fstools.Defaults()
	switch {
	case e.ToolName == gnovmtools.RunToolName:
		code, onMem := memCode(c.input)
		switch {
		case len(gnovmtools.FramesOf(e.Result.Meta)) > 0:
			// It entered or left a todo, or moved one: the stack is not
			// what it was, and a cut around it would not be one frame's.
			a.fit, a.plain = false, false
		case kept && onMem && onlyThoughts(code):
			looks()
		case kept && onMem:
			changes := memChanges(code)
			if len(changes) == 0 {
				changes = []string{"something (mem.Show() says what it holds)"}
			}
			does(&a.mem, changes...)
		case kept, e.Result.IsError && !onMem:
			// (A machine may have kept what a call that failed did: the
			// tool says so in its result, and no more.)
			does(&a.ran, c.line)
		default:
			// Nothing of it was kept: it read, or mem refused it.
			looks()
		}
	case e.ToolName == names.EditName || e.ToolName == names.WriteName || e.ToolName == names.NotebookEditName:
		path := callPath(c.input)
		if path == "" {
			var args struct {
				Path string `json:"notebook_path"`
			}
			_ = json.Unmarshal(c.input, &args)
			path = args.Path
		}
		if path == "" || e.Result.IsError {
			// (An edit that failed may still have written: it is named as
			// a call that failed, not as a file edited; and with no result
			// to say which file it was, it is taken for one of the work's.)
			a.plain = false
			does(&a.ran, c.line)
			break
		}
		if files := metaFiles(e.Result.Meta); a.seenBefore(files...) || len(files) == 0 {
			// (A file the session knew before the exchange began is the
			// work's; and so is one the result does not name.)
			a.plain = false
		}
		a.sees(metaFiles(e.Result.Meta)...)
		does(&a.files, path)
	default:
		if known && gate.Only && e.Result.Cwd == "" {
			a.sees(metaFiles(e.Result.Meta)...)
			a.sees(gate.Reads...)
			looks()
			break
		}
		if a.seenBefore(gate.Touches...) {
			// It names a file the session knew before the exchange began:
			// the file is the work's, and the exchange no aside.
			a.plain = false
		}
		a.sees(gate.Reads...)
		a.sees(gate.Touches...)
		// (A command that only reads may still move the shell: the model
		// was told where it stands in the call's result, which a cut
		// takes, so the line names the command and says where the shell
		// stands.)
		a.moved = a.moved || e.Result.Cwd != ""
		does(&a.ran, c.line)
	}
}

// seenBefore reports whether the session had read or written one of the
// files at paths before the exchange in hand began. The caller holds the
// join's lock.
func (a *asideState) seenBefore(paths ...string) bool {
	for _, p := range paths {
		if first, ok := a.seen[p]; ok && first < a.since {
			return true
		}
	}
	return false
}

// sees notes that the session has read or written the files at paths, in
// the turn in hand. The caller holds the join's lock.
func (a *asideState) sees(paths ...string) {
	if a.seen == nil {
		a.seen = map[string]int{}
	}
	for _, p := range paths {
		if _, ok := a.seen[p]; !ok && p != "" {
			a.seen[p] = a.seq
		}
	}
}

// metaFiles is the file a file tool's result says it read or changed: the
// path as the call gave it, made absolute, and where its links lead.
func metaFiles(meta map[string]any) []string {
	var out []string
	for _, key := range []string{"filePath", "realPath"} {
		if p, _ := meta[key].(string); p != "" {
			out = append(out, p)
		}
	}
	if file, _ := meta["file"].(map[string]any); file != nil {
		if p, _ := file["filePath"].(string); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// resultFiles is metaFiles of a stored result, read from what the loop
// keeps beside it; none for a call that was refused.
func resultFiles(e *transcript.Entry) []string {
	var loop struct {
		Denied bool           `json:"denied"`
		Meta   map[string]any `json:"meta"`
	}
	if json.Unmarshal(e.Extra[loopKey], &loop) != nil || loop.Denied {
		return nil
	}
	return metaFiles(loop.Meta)
}

// thoughtRe is a statement that begins by keeping a thought in mem.
var thoughtRe = regexp.MustCompile(`^mem\.(Think|Thought)\(`)

// onlyThoughts reports whether a call's code on mem does nothing but keep
// thoughts: every statement of it is a mem.Think or a mem.Thought. A
// thought is what a session writes down to have after a cut, so keeping
// one is no change the work must be told of.
func onlyThoughts(code string) bool {
	some := false
	for _, line := range statements(code) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if !thoughtRe.MatchString(line) {
			return false
		}
		some = true
	}
	return some
}

// statements splits code at the line ends and semicolons that stand
// outside its string literals, so that a thought of several lines is one
// statement.
func statements(code string) []string {
	var out []string
	start, quote := 0, byte(0)
	for i := 0; i < len(code); i++ {
		switch c := code[i]; {
		case quote == '"' && c == '\\':
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '`':
			quote = c
		case c == '\n' || c == ';':
			out = append(out, code[start:i])
			start = i + 1
		}
	}
	return append(out, code[start:])
}

// asideFound is called as a turn is about to end with the person's messages
// checked: judged are the messages the check looked at and verdicts what it
// said of each. When the turn closed every message that began it, it asks
// what of the exchange is needed later, and notes the exchange the turn
// then leaves open: an aside when nothing is (and it can be one), an
// answered exchange when its words are and its calls only looked. A turn
// that went on with an open exchange is asked about in the same way, shown
// the turns before it in the exchange, and adds to it; when it
// cannot, the exchange is let go with it, uncut.
func (j *join) asideFound(ctx context.Context, a *agent.Agent, te agent.TurnEnd, judged []askJudged, verdicts map[string]askVerdict) {
	j.mu.Lock()
	st := &j.aside
	st.found, st.foundIn = nil, ""
	turn, first, fit, plain := st.turn, st.first, st.fit, st.plain
	rec := asideRecord{
		From: first, Calls: st.calls, Changed: st.changedN, Size: st.size, Moved: st.moved, Unnamed: st.unnamed, Since: st.since,
		Files: slices.Clone(st.files), Mem: slices.Clone(st.mem), Did: slices.Clone(st.ran),
		Reads: slices.Clone(st.reads), Last: st.last,
	}
	looked, did, said := slices.Clone(st.looked), slices.Clone(st.did), slices.Clone(st.said)
	follow := st.follow == te.Turn && st.open != nil
	var back *asideRecord
	if st.back != nil && st.backTurn == te.Turn {
		r := *st.back
		back = &r
	}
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
			// Found closed, and still open: mem refused to close it, so the
			// line of every prompt goes on naming it. Its exchange stays
			// where the model can read the answer.
			unclosed = true
		}
	}
	j.mu.Unlock()

	answer := strings.TrimSpace(te.Text)
	if turn != te.Turn || first == "" || !fit || !t.opened || len(t.asked) == 0 || answer == "" || len(served) == 0 || unclosed {
		return
	}
	// Every message of the turn was closed by it: answered, or done. A
	// message that is still open is work, and its turn is no exchange. And
	// for an aside the check closed nothing else: a word of theirs that
	// closes another message, or puts one on hold, is about the work.
	beside := plain
	for _, x := range judged {
		v, ok := verdicts[x.rec.Name]
		if x.heard {
			// Shown to the check for the person's word alone: a message
			// that word just put on hold makes the exchange one about the
			// work.
			if ok && v.holds() {
				beside = false
			}
			continue
		}
		mine := slices.Contains(served, x.rec.Name)
		switch {
		case mine && (!ok || v.verdict != verdictAnswered && v.verdict != verdictDone):
			return
		case !mine && ok && (v.verdict == verdictAnswered || v.verdict == verdictDone):
			beside = false
		case !mine && ok && v.verdict == verdictWaits && v.on == onUser && !x.rec.held():
			// Another message of theirs now waits on them, which it did
			// not before: the exchange put it on hold.
			beside = false
		}
	}
	for _, name := range served {
		if _, ok := verdicts[name]; !ok {
			return
		}
	}
	stack := j.frames()
	if len(stack) == 0 && len(others) == 0 {
		// No work in hand to be beside: the conversation is the work.
		beside = false
	}
	// One turn of the exchange: what the person typed in it, and all the
	// agent said in it, between its calls and after them.
	all := strings.Join(said, "\n")
	if !strings.HasSuffix(all, answer) {
		// (The last reply is not among what was stored, or not as the turn
		// gave it: it is what the turn ended with all the same.)
		all = strings.TrimSpace(all + "\n" + answer)
	}
	// The turns before it in the same exchange: of the open one the turn
	// went on with; or those of an aside that was given back to the model
	// as the turn began, which it was given whole. A check is shown them,
	// so that "and in feet?" can be told for what it is, and since the
	// line that gave them back is of this exchange and goes with it.
	var parts []asidePart
	var prior []string
	switch {
	case follow:
		parts, prior = slices.Clone(open.Parts), open.Asked
	case back != nil:
		parts, prior = slices.Clone(back.Parts), back.Asked
	}
	parts = append(parts, asidePart{Asked: slices.Clone(t.asked), Said: all})
	in := prompt.AsideInput{Stack: stack, Open: others, Looked: looked, Did: did}
	for _, p := range parts {
		in.Parts = append(in.Parts, prompt.AsidePart{Asked: p.Asked, Said: p.Said})
	}
	whole := in.Whole()
	if !whole {
		// An aside is cut whole on what its checks answer, and a check
		// shown a part of it would let the rest go unread: an exchange
		// longer than a check reads is none. (Its calls can still go: its
		// words stay.)
		beside = false
	}
	if !whole && follow && !open.Words {
		j.mu.Lock()
		j.aside.grew = te.Turn
		j.mu.Unlock()
	}
	rec.Parts = keptParts(parts, whole)
	// What the person is told of it and the line it leaves are made of what
	// was typed in it.
	asked := make([]string, len(t.asked))
	for i, words := range t.asked {
		asked[i] = clipText(words, maxAsideKept)
	}
	rec.Asked = append(slices.Clone(prior), asked...)
	if n := len(rec.Asked); n > maxAsideShown {
		rec.Asked = append([]string{rec.Asked[0]}, rec.Asked[n-maxAsideShown+1:]...)
	}
	turnCalls := rec.Calls
	if follow {
		// The person went on with the open exchange: this turn is part of
		// it, or lets it go.
		rec.From, rec.Told, rec.Since = open.From, open.Told, open.Since
		rec.Calls, rec.Changed, rec.Size = rec.Calls+open.Calls, rec.Changed+open.Changed, rec.Size+open.Size
		rec.Moved, rec.Unnamed = rec.Moved || open.Moved, rec.Unnamed+open.Unnamed
		// (What the two parts name together, each thing once; what is over
		// what an exchange keeps by name is counted.)
		merge := func(old, add []string) []string {
			all, over := mergeNamed(old, add)
			rec.Unnamed += over
			return all
		}
		rec.Files, rec.Mem, rec.Did = merge(open.Files, rec.Files), merge(open.Mem, rec.Mem), merge(open.Did, rec.Did)
		rec.Reads = append(slices.Clone(open.Reads), rec.Reads...)
	}
	if rec.Reads = someOf(rec.Reads, maxAsideReads+1); len(rec.Reads) > maxAsideReads {
		// More files read than an exchange keeps by name: it is let go.
		return
	}
	// What it can be. An aside: beside the work, and what it goes on with
	// is one. An answered exchange: none of its calls did more than look,
	// and they returned enough to be worth taking.
	canAside := beside && (!follow || !open.Words)
	canWords := rec.Changed == 0 && rec.Calls > 0 && rec.Size >= minAnsweredBytes
	if !canAside && !canWords {
		// (Words alone that are not beside the work, a look or two not
		// worth a check, or work: a call changed something, with no work
		// in hand for it to be beside.)
		return
	}
	if typedWaiting(a) {
		// A message of the person's waits for its turn: it goes out first,
		// and the exchange stays.
		return
	}
	isBeside, wordsDo := j.asideNeeds(ctx, a, in)
	switch {
	case canAside && isBeside && (wordsDo || turnCalls == 0):
		// (Both answers, plainly: one that calls the exchange beside the
		// work, and what its calls returned needed all the same, is in
		// doubt, and a doubt leaves the view as it is. With no call in the
		// turn the second answer is about nothing: the calls of an earlier
		// part of the exchange were asked about as it was found.)
	case canWords && wordsDo:
		rec.Words = true
	default:
		// What its calls returned is needed, or not plainly not: nothing is
		// found, and an exchange the turn went on with is let go with it,
		// uncut. It could only be cut together with this turn.
		return
	}
	j.mu.Lock()
	j.aside.found, j.aside.foundIn = &rec, te.Turn
	j.mu.Unlock()
}

// mergeNamed is what two parts of an exchange name together, each thing
// once and in order, within what an exchange keeps by name; over counts
// what is left out.
func mergeNamed(old, add []string) (all []string, over int) {
	all = someOf(append(slices.Clone(old), add...), len(old)+len(add))
	if over = len(all) - maxAsideDid; over > 0 {
		return all[:maxAsideDid], over
	}
	return all, 0
}

// someOf is list with each thing in it once, in order, and no more than max
// of them.
func someOf(list []string, max int) []string {
	var out []string
	for _, s := range list {
		if len(out) == max {
			break
		}
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// asideNeeds asks a model two things of an exchange: whether it is beside
// the work in hand, and whether what its tool calls returned is needed
// later. beside is true only for a plain yes to the first, and words
// only for a plain no to the second: anything else, an answer that
// cannot be read among it, is that all of it is needed.
func (j *join) asideNeeds(ctx context.Context, a *agent.Agent, in prompt.AsideInput) (beside, words bool) {
	var v struct {
		Beside json.RawMessage `json:"beside"`
		Calls  json.RawMessage `json:"calls_needed"`
	}
	if !j.asideAsk(ctx, a, "aside-check", j.texts.AsideCheck(in), asideWait, &v) {
		return false, false
	}
	return string(v.Beside) == "true", string(v.Calls) == "false"
}

// asideLeft asks a model whether the message the person typed after an
// exchange leaves it. Anything but a plain "it does not go on with it" is a
// no: the exchange then stays where it is.
func (j *join) asideLeft(ctx context.Context, a *agent.Agent, open asideRecord, next string) bool {
	var v struct {
		GoesOn json.RawMessage `json:"goes_on"`
	}
	// (A miss leaves an answered exchange whole, which is where it was
	// before this rule: its check holds the person's message back for
	// less.)
	wait := asideWait
	if open.Words {
		wait = asideWaitShort
	}
	return j.asideAsk(ctx, a, "aside-next", j.texts.AsideNext(j.asideNextInput(open, next)), wait, &v) && string(v.GoesOn) == "false"
}

// asideNextInput is what the second check is shown: the work in hand as it
// stands now (a message that only sends the agent back to it leaves the
// exchange), the exchange turn by turn as the session kept it (an aside
// whole), and the message the person typed after it.
func (j *join) asideNextInput(open asideRecord, next string) prompt.AsideInput {
	j.mu.Lock()
	var others []prompt.Ask
	for _, r := range j.asks.open {
		others = append(others, r.line())
	}
	j.mu.Unlock()
	return prompt.AsideInput{Stack: j.frames(), Open: others, Parts: open.shown(), Next: next}
}

// asideAsk makes one of the two side requests and reads the JSON object of
// its answer into v. It reports whether there was one.
func (j *join) asideAsk(ctx context.Context, a *agent.Agent, purpose string, req prompt.SideRequest, wait time.Duration, v any) bool {
	if a == nil {
		return false
	}
	// wait bounds the whole of it. A side request is given its
	// timeout for each model it tries, and once more after an answer cut
	// short: left to that, a message of the person's would wait several
	// times as long.
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	zero := 0.0
	res, err := a.Side(ctx, agent.SideRequest{
		Purpose: purpose, System: req.System, Prompt: req.Prompt,
		MaxTokens: 200, Temperature: &zero, Timeout: wait,
	})
	if err != nil {
		return false
	}
	obj, ok := agent.JSONObject(res.Text)
	return ok && json.Unmarshal([]byte(obj), v) == nil
}

// asideTurnEnded is told how a turn ended. The exchange its check found
// stays open when the turn ended there, as it would have, with nothing
// stored since that rules it out; any other end leaves none open. One that
// was open before the turn was cut as the turn began, or the turn went on
// with it and is part of what is found.
func (j *join) asideTurnEnded(res agent.TurnResult) {
	if !j.main {
		return
	}
	j.mu.Lock()
	st := &j.aside
	was, found := st.open, st.found
	grew := st.grew != "" && st.grew == res.Turn
	st.grew = ""
	// (found.Last: the turn was sent back after its check, by a hook's
	// word, and went on: what was found is no longer the whole of it.)
	if found != nil && (st.foundIn != res.Turn || res.Reason != agent.EndCompleted || !st.fit || st.turn != res.Turn || !found.Words && !st.plain || found.Last != st.last) {
		found = nil
	}
	// The person is told once that an exchange is a side question, as it
	// is found, and again if it stays after all: one the turn went on
	// with, which was not beside the work. (An answered exchange is told
	// of as its calls leave, as a pop is.)
	tell := found != nil && !found.Told && !found.Words
	if tell {
		found.Told = true
	}
	stays := was != nil && was.Told && (found == nil || found.Words)
	if stays && found != nil {
		found.Told = false
	}
	st.open, st.found, st.foundIn, st.follow = found, nil, "", ""
	if found != nil {
		// A new exchange is open: an aside that might still have been
		// given back is behind it now.
		st.gone = nil
	}
	j.mu.Unlock()
	j.keepAside()
	switch {
	case tell:
		if found.Changed > 0 {
			j.tell(agent.LevelInfo, "mem", fmt.Sprintf("Side request %q: it and what answered it leave the model's context once the conversation moves on; one line will name what it did.", asideLabel(*found)))
			break
		}
		j.tell(agent.LevelInfo, "mem", fmt.Sprintf("Side question %q: it and its answer leave the model's context once the conversation moves on.", asideLabel(*found)))
	case stays && found != nil:
		// It goes on as an exchange whose words stay.
		j.tell(agent.LevelInfo, "mem", fmt.Sprintf("%s %q stays in the model's context after all, with its words: only the tool calls behind it may leave.", asideNoun(*was), asideLabel(*was)))
	case stays:
		if grew {
			j.asideStays(*was, asideGrew)
			break
		}
		j.asideStays(*was, asideNotBeside)
	}
}

// asideAtPrompt is asked as a prompt that starts a turn is about to go out,
// before anything of it is stored. An exchange that is open is cut when the
// conversation goes on to something else: at a prompt gnosh wrote itself,
// always, and at a message of the person's when a check finds that it
// leaves the exchange. One that goes on with it starts a turn that is part
// of the exchange if it ends as one (asideFound).
//
// A turn decides once. Any other prompt leaves the exchange where it is,
// and the turn it starts lets it go uncut unless it is part of it: a hidden
// prompt the person caused (the output of a !command, a skill, an MCP
// prompt, the first run of a /loop), which may be about the exchange as
// well as not; and several prompts that start a turn together, or one that
// starts it while a message of the person's still waits, of which one may
// go on with it whatever another does. In plan mode nothing is asked or
// cut.
//
// It returns a hidden line for the model to read with the prompt, or "":
// a side question that gnosh's own prompt had taken out of its view, given
// back because the person's message goes on with it (asideBack).
func (j *join) asideAtPrompt(ctx context.Context, info agent.LineInfo) string {
	if !j.main || !j.run {
		return ""
	}
	j.mu.Lock()
	older := j.aside.older
	j.aside.older = nil
	j.mu.Unlock()
	if older != nil {
		j.keepAside()
		j.asideStays(*older, asideOlder)
	}
	if j.planMode() {
		// Nothing is asked or cut in plan mode; an aside that might have
		// been given back is not kept for a later message.
		if info.Prompt.Typed() {
			j.mu.Lock()
			j.aside.gone = nil
			j.mu.Unlock()
		}
		return ""
	}
	if info.Folded {
		// Typed into a turn that is running: nothing is cut for it, but
		// it may go on with a side question that turn's own prompt took
		// out of the view.
		return j.asideBack(ctx, info)
	}
	j.mu.Lock()
	var open asideRecord
	has := j.aside.open != nil
	if has {
		open = *j.aside.open
	}
	decided := info.Turn != "" && j.aside.follow == info.Turn
	j.mu.Unlock()
	if decided {
		return ""
	}
	if !has {
		return j.asideBack(ctx, info)
	}
	a := j.theAgent()
	cut := false
	switch p := info.Prompt; {
	case info.Together > 1:
	case a != nil && typedWaiting(a):
		// A message of the person's waits behind this prompt, or is still
		// being checked on its way in: it joins this turn or follows it,
		// and may go on with the exchange. (Two prompts sent together are
		// let in one after the other, so the first can start a turn
		// alone.)
	case asideOwn(p):
		cut = true
	case p.Typed():
		cut = j.asideLeft(ctx, a, open, p.Text)
		// (Asked about the open exchange: an aside that was remembered
		// before it is behind both.)
		j.mu.Lock()
		j.aside.gone = nil
		j.mu.Unlock()
	}
	if !cut {
		j.mu.Lock()
		j.aside.follow = info.Turn
		j.mu.Unlock()
		return ""
	}
	j.asideCut(open, asideOwn(info.Prompt))
	return ""
}

// asideBack gives the model a side question again that a prompt of gnosh's
// own took out of its view, when the message the person now types may go
// on with it: the work went on by itself while they read the answer (the
// session's own work while they were away, the news of a command), and
// "and in feet?" would reach a model that has no trace of the question.
// The second check is asked, once, and a plain "it goes on with it" gives
// the words of the exchange back, in a hidden line with the message;
// its doubt says the same, which is why the line says "may". The message
// may start a turn or be typed into one that is running. One that comes
// with others is not asked about: the next that comes alone is.
func (j *join) asideBack(ctx context.Context, info agent.LineInfo) string {
	if !info.Prompt.Typed() {
		return ""
	}
	j.mu.Lock()
	gone := j.aside.gone
	j.mu.Unlock()
	a := j.theAgent()
	if gone == nil || a == nil || info.Together > 1 || !info.Folded && typedWaiting(a) {
		return ""
	}
	var v struct {
		GoesOn json.RawMessage `json:"goes_on"`
	}
	// (Shown in short: its answer cuts nothing, and one that comes late
	// gives nothing back.)
	in := j.asideNextInput(*gone, info.Prompt.Text)
	in.Short = true
	on := j.asideAsk(ctx, a, "aside-next", j.texts.AsideNext(in), asideWaitShort, &v) && string(v.GoesOn) == "true"
	j.mu.Lock()
	if j.aside.gone == gone {
		j.aside.gone = nil
	}
	if on {
		// The turn goes on with it: its check is shown the turns given
		// back, and what it leaves open holds them too.
		j.aside.back, j.aside.backTurn = gone, info.Turn
	}
	j.mu.Unlock()
	if !on {
		return ""
	}
	j.tell(agent.LevelInfo, "mem", fmt.Sprintf("%s %q had left the model's context when the work went on. Your message seems to go on with it, so the model is given that exchange's words again.", asideNoun(*gone), asideLabel(*gone)))
	return j.texts.AsideBack(gone.shown())
}

// asideOwn reports whether gnosh wrote a prompt itself, as the work going
// on: the session's own work while the person is away, a scheduled task's
// prompt and each later run of a /loop, the news of something the session
// started earlier, the "go on" after the session moved. A hidden prompt the
// person caused is not one, and neither is the first run of a /loop, which
// is their own command.
func asideOwn(p agent.Prompt) bool {
	if p.Own || p.Trigger != "" {
		return true
	}
	switch p.Source {
	case app.SourceAway, app.SourceTaskNotification, "cron", "monitor":
		return true
	}
	return false
}

// asideCut pops an open exchange: it records the cut in the session's
// file, at its end, with the line the cut leaves, and tells the person. An
// aside goes whole, and leaves a line only when its calls did more than
// look; of an answered exchange the calls go, and a line after its words
// says so. It first has the session file's own rule say what the cut would
// take, and makes none that would take a tool call that is not the
// exchange's own, or nothing. own says a prompt of gnosh's own makes the
// cut, with no check: an aside it takes is kept until the person types,
// whose message may go on with it (asideBack).
func (j *join) asideCut(open asideRecord, own bool) {
	label := asideLabel(open)
	entry := transcript.AsideEntry(open.From, label)
	if open.Words {
		entry = transcript.AnsweredEntry(open.From, label)
	}
	cuts, _ := j.ts.Preview([]transcript.Entry{entry}, transcript.ViewOptions{})
	// why says why no cut is made, when none is.
	ok, why := len(cuts) == 1 && cuts[0].Messages > 0, asideUnclean
	if open.Last != "" && j.lastRow() != open.Last {
		// Something the model reads was written after the exchange (a
		// session that was started again in the middle of a turn that went
		// on with it): the cut would take that too.
		ok, why = false, asideFollowed
	}
	tools := map[string]int{}
	touched := slices.Clone(open.Reads)
	if ok {
		// Its own calls, and no other.
		calls := 0
		for _, r := range cuts[0].Replies {
			for _, c := range r.Calls {
				calls++
				tools[c.Name]++
				if c.Path != "" {
					touched = append(touched, j.expand(c.Path))
				}
			}
		}
		ok = calls == open.Calls
	}
	failed := false
	if ok {
		env := j.env()
		switch {
		case open.Words:
			entry.Result = j.texts.AnsweredLeft(tools, len(touched) > 0)
		case open.Changed > 0:
			left := prompt.AsideLeft{Asked: label, Changes: open.Mem, Did: open.Did, More: open.Unnamed, Reads: len(touched) > 0}
			for _, f := range open.Files {
				left.Files = append(left.Files, j.shown(f, env.Cwd))
			}
			if open.Moved {
				left.Cwd = env.Cwd
			}
			entry.Result = j.texts.AsideLeft(left)
		}
		if _, err := j.ts.Append(entry); err != nil {
			ok, failed = false, true
			j.tell(agent.LevelWarning, "mem", fmt.Sprintf("%q could not be taken out of the model's context (%v). It stays there.", label, err))
		} else {
			// The model no longer has what the reads in it vouched for, as
			// after a pop: a file it read there is read again before it is
			// changed.
			fstools.Forget(env, touched...)
		}
	}
	j.mu.Lock()
	j.aside.open, j.aside.follow = nil, ""
	if ok && !open.Words && open.Since > 0 {
		// What only the aside touched is not the work's: a later errand on
		// the same file can be a side request again.
		for p, first := range j.aside.seen {
			if first >= open.Since {
				delete(j.aside.seen, p)
			}
		}
	}
	if ok && own && !open.Words {
		j.aside.gone = &open
	}
	j.mu.Unlock()
	j.keepAside()
	switch {
	case failed:
	case !ok:
		j.asideStays(open, why)
	case open.Words:
		calls := "tool calls"
		if open.Calls == 1 {
			calls = "tool call"
		}
		j.tell(agent.LevelInfo, "mem", fmt.Sprintf("The %d %s behind the answer to %q left the model's context as the conversation goes on: about %s tokens. Your words and the answer stay there. You still see all of it, and the session's file keeps it.", open.Calls, calls, label, tokenCount(cuts[0].Tokens)))
	case open.Changed > 0:
		j.tell(agent.LevelInfo, "mem", fmt.Sprintf("Your side request %q and what answered it left the model's context as the conversation goes on: about %s tokens. One line stays there, naming what it did besides looking. You still see all of it, and the session's file keeps it.", label, tokenCount(cuts[0].Tokens)))
	default:
		j.tell(agent.LevelInfo, "mem", fmt.Sprintf("Your side question %q and its answer left the model's context as the conversation goes on: about %s tokens. You still see them, and the session's file keeps them.", label, tokenCount(cuts[0].Tokens)))
	}
}

// asideLabel is an exchange's first words, as the person is told them and
// as its cut is labelled.
func asideLabel(r asideRecord) string {
	if len(r.Asked) == 0 {
		return ""
	}
	return oneLineClip(r.Asked[0], maxAsideLabel)
}

// Why an aside the person was told of stays in the model's view after all.
const (
	asideNotBeside = "the next turn ran with it still there, and was not found to be a side question itself"
	asideFollowed  = "something else was written after it"
	asideUnclean   = "the session's file does not hold it as it was noted"
	asideOlder     = "an older gnosh noted it, and this one cuts only what it noted itself"
	asideGrew      = "it grew past what a check reads whole"
)

// lastRow is the last entry of the conversation that the model reads: a
// message of the person's or of gnosh's, a reply, a call's result.
func (j *join) lastRow() string {
	entries := transcript.Conversation(j.ts.Entries())
	for i := len(entries) - 1; i >= 0; i-- {
		if t := entries[i].Type; t == transcript.TypeUser || t == transcript.TypeAssistant {
			return entries[i].UUID
		}
	}
	return ""
}

// clipMiddle is s within max characters, its middle left out when it is
// longer: how an answer began, and how it ended.
func clipMiddle(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	head := max / 3
	return string(r[:head]) + "\n…\n" + string(r[len(r)-(max-head):])
}

// asideNoun is what the person was told an aside is, as it was found: a
// side question, or a side request when it did more than look.
func asideNoun(r asideRecord) string {
	if r.Changed > 0 {
		return "Side request"
	}
	return "Side question"
}

// asideStays tells the person that an exchange they were told was a side
// question stays in the model's view after all: it was let go, uncut, or
// only its calls will leave.
func (j *join) asideStays(r asideRecord, why string) {
	if r.Told {
		j.tell(agent.LevelInfo, "mem", fmt.Sprintf("%s %q stays in the model's context after all: %s.", asideNoun(r), asideLabel(r), why))
	}
}

// onKept is the tools' OnKept slot: a call on mem or on a machine was
// kept, so it changed something.
func (j *join) onKept(_ context.Context, _ string, callID string) {
	j.mu.Lock()
	if j.aside.changed == nil {
		j.aside.changed = map[string]bool{}
	}
	j.aside.changed[callID] = true
	j.mu.Unlock()
}
