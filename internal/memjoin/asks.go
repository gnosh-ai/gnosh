package memjoin

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file is the person's asks (spec/DECISIONS.md item 435). Jae, 12
// December 2026, of his chat on a machine at home: "why did [his chat] not
// do what i asked it to do, until i just recently nudged it, and what is
// your fix?"; to the fix: "yes". Seven messages of his went in while the
// session stood in a todo, four of the turns ended in words alone, and
// hours of the session's own work found nothing worth doing while his
// order stood. gnosh held what he asked only as text of the conversation,
// which a pop takes out of the model's view.
//
// Now every message the person types is filed in mem by gnosh itself, as
// a top-level todo made by the user and titled with their words, and stays
// open until it is done. As a turn would end, one side request checks every
// open ask the turn touched: filed in it, worked on in it through mem, or,
// in a turn of the session's own work while the person is away, each that
// is still pressed. An ask is answered (it asked for nothing to be done),
// done (the conversation shows it), in progress (it waits on something), or
// not done: then the agent is sent back to it, at most twice in a row. The
// same request reads the reply the turn would end on for work it says goes
// on with nothing doing it (goeson.go). The session's file keeps which
// todos are its asks (metaAsks), so a session opened again knows them; mem
// keeps the todos, with their words, so a pop that took a message out of
// the model's view loses nothing of it.
//
// Pressed is what the session's own work while the person is away takes
// first, and what keeps that work from resting longer each time (the
// overnight guard): an ask that is open, does not wait on something, and
// was not found not done three times since the person last typed. One that
// waits is checked again when what it waits on may have ended, or when the
// person types; one found not done three times is set aside, the person is
// told in a line, and it waits for them: their next prompt presses it
// again. An order that waited on Jae's reply would otherwise have brought a
// turn and a check every base wait all night.
//
// A standing order is a message that says how to go on from now on, not a
// thing to finish (spec/DECISIONS.md item 469). Jae, 20 December 2026, of
// his chat on a machine at home that had sat idle for hours: "i told it to
// keep working and yet it idles", and of a reading that it waited on him:
// "no, i told it to keep working and not stop". The check had four
// verdicts, all for a thing to finish, and his order came out done or
// answered after a turn of work, and was let go: from then on nothing held
// the session to it, and each turn of its own work that found nothing worth
// doing rested it longer. The check now finds such a message standing. It
// stays open and pressed, so that the session's own work goes on as each
// turn of it ends, with no wait (internal/app/away.go; item 484); it
// sends nobody back within a turn of the person's; the prompt of the
// session's own work names it, and says that nothing worth doing is no
// answer while it stands; and a turn of that work that would end with
// nothing done, or nothing worth doing, is sent back to the next thing once.
// Only the person's word ends it: a later message that ends it, or puts it
// on hold (item 467), in a turn they typed in; in a turn of gnosh's own no
// verdict changes it, so none is asked for.

// The person's asks as a turn checks them.
const (
	// maxSendBacks is how many times in a row the check sends the agent
	// back to one ask in a turn.
	maxSendBacks = 2
	// maxTries is how many times the check may find one ask not done
	// between two prompts of the person's before it is set aside. The line
	// the person is told says "three".
	maxTries = 3
	// maxChecked is the most asks one check judges; the rest wait for the
	// next.
	maxChecked = 8
	// maxHeldWords is how many characters the session keeps of the words
	// that put an ask on hold.
	maxHeldWords = 200
	// maxAskKept is how many characters of a message the session keeps
	// with its ask.
	maxAskKept = 4000
)

// The verdicts of the check.
const (
	verdictAnswered = "answered"
	verdictDone     = "done"
	verdictWaits    = "in progress"
	verdictStanding = "standing"
	verdictNotDone  = "not done"
)

// askRecord is one of the person's messages that is open in mem, as the
// session keeps it.
type askRecord struct {
	// Name is its todo, Words what the person typed, and At when.
	Name  string    `json:"name"`
	Words string    `json:"words"`
	At    time.Time `json:"at"`
	// Prompt is the id of the message it was filed for: a conversation
	// taken back to before that message takes the ask back too
	// (takenBack). An older gnosh filed none.
	Prompt string `json:"prompt,omitempty"`
	// Label is what it asks for in a few words (label.go), once one was
	// made.
	Label string `json:"label,omitempty"`
	// Due says a turn touched it since the check last judged it: it is
	// judged as the next turn ends.
	Due bool `json:"due,omitempty"`
	// Waits says the check last found it in progress, waiting on
	// something: the news that something the session ran beside it has
	// ended makes it due again.
	Waits bool `json:"waits,omitempty"`
	// On is what it waits on while it waits: the first word of a thing the
	// session ran beside its work, or "user", for an answer of theirs or
	// their word to go on with what they put on hold (held).
	On string `json:"on,omitempty"`
	// Word is, of an ask found waiting on the person in a turn they typed
	// in, what else they typed in that turn: the pause, when it is theirs.
	// A later check is shown it with what was found, until a turn that did
	// something finds the ask waiting anew.
	Word string `json:"word,omitempty"`
	// Found is what the check last found of it while it is open.
	Found string `json:"found,omitempty"`
	// Closed says a call of this session's closed or dropped it since the
	// check last looked: the check judges that close.
	Closed bool `json:"closed,omitempty"`
	// Tries counts the times the check found it not done since the person
	// last typed; at maxTries it is set aside.
	Tries int `json:"tries,omitempty"`
	// Standing says the check found it a standing order (keep working, do
	// not stop): it stays open, and only the person's word ends it.
	Standing bool `json:"standing,omitempty"`
}

// pressed reports whether the session's own work while the person is away
// takes the ask up and is held to the base wait by it: it does not wait on
// something, and it is not set aside.
func (r askRecord) pressed() bool {
	return !r.Waits && r.Tries < maxTries
}

// onUser is what an ask that waits on the person waits on.
const onUser = "user"

// held reports whether the ask waits on the person: they put it on hold, or
// the agent asked them something. Nothing gnosh starts by itself goes on
// with it, and it stays so until their words or the agent's work on it show
// otherwise (spec/DECISIONS.md item 467).
func (r askRecord) held() bool {
	return r.Waits && r.On == onUser
}

// when is when the person typed it, as a line says it.
func (r askRecord) when() string {
	if r.At.IsZero() {
		return ""
	}
	return r.At.Format("01-02 15:04")
}

// line is the ask as a line names it.
func (r askRecord) line() prompt.Ask {
	return prompt.Ask{Name: r.Name, Words: r.Words, When: r.when(), Found: r.Found, Standing: r.Standing}
}

// askBook is what the session's file keeps of its asks, as JSON in the
// meta entry mem.asks: the newest one stands.
type askBook struct {
	Open []askRecord `json:"open"`
	// Wrote is when the session last changed mem for its asks, on mem's
	// own clock: a change of its own is no news of mem's.
	Wrote time.Time `json:"wrote,omitempty"`
	// Gen is the generation of the check that judges the session's
	// messages from this book on (checkGen, relook.go). A book with none
	// was written by a gnosh whose check knew less.
	Gen int `json:"gen,omitempty"`
	// Look holds the messages an older gnosh closed that this one has still
	// to look at (relook.go): fixed as this gnosh first opened the session,
	// and let go once the look is made.
	Look []askRecord `json:"look,omitempty"`
}

// askState is the session's asks as the join holds them. It is guarded by
// the join's lock.
type askState struct {
	// open is its asks that are open, oldest first.
	open []askRecord
	// wrote is askBook.Wrote, gen askBook.Gen, and kept the last book
	// written; booked says the session's log held one. look is
	// askBook.Look.
	wrote  time.Time
	gen    int
	booked bool
	kept   string
	look   []askRecord
	// told names the asks the person was told are still not done since
	// they last typed: once is enough.
	told map[string]bool
	// failed says a message could not be filed and the person was told,
	// which they are once until one is filed again.
	failed bool
	// asked counts the requests for an ask's label that gave none
	// (label.go).
	asked map[string]int
	// fresh names the messages a turn that is ending was about, while its
	// checks run, which label what it leaves open: meanwhile the person's
	// list has none of them by its words.
	fresh []string
	// taken are the asks a rewind took back (takenBack) that mem has still
	// to give up (dropTaken).
	taken []askRecord
}

// load reads the session's asks from its log: the newest book, the one a
// copy of another session carried included.
func (a *askState) load(entries []transcript.Entry) {
	for i := len(entries) - 1; i >= 0; i-- {
		if e := &entries[i]; e.Type == transcript.TypeMeta && e.Key == metaAsks {
			var b askBook
			if json.Unmarshal([]byte(e.Value), &b) == nil {
				a.open, a.wrote, a.gen, a.look, a.kept, a.booked = b.Open, b.Wrote, b.Gen, b.Look, e.Value, true
			}
			return
		}
	}
}

// takenBack lets go of the asks whose message a rewind took out of the
// conversation (Esc Esc, or the prompt changed in place): one in all, the
// session's file, that alive, the conversation, no longer holds. Of those
// session typed, mem is to give up the todos (dropTaken): the newest
// record of each, from every book since the reply before the first of
// them, since another rewind may have gone back past the book a session
// opened again read. The book that holds such an ask was written as its
// message went out, before the message itself, so a rewind keeps it, ask
// and all. A message a branch took over from the session it came from is
// that session's, and so is its todo; and a todo an open ask holds is that
// ask's (the same words again found it open). A file with no rewind takes
// nothing back.
func (a *askState) takenBack(all, alive []transcript.Entry, session string) {
	if !slices.ContainsFunc(all, func(e transcript.Entry) bool { return e.Type == transcript.TypeRewind }) {
		return
	}
	in, still := promptsIn(all), promptsIn(alive)
	gone := func(r askRecord) bool { return r.Prompt != "" && in.has(r.Prompt) && !still.has(r.Prompt) }
	mine := func(id string) bool { e := &all[in[id]]; return e.SessionID == "" || e.SessionID == session }
	first := len(all)
	for id, i := range in {
		if !still.has(id) && mine(id) {
			first = min(first, i)
		}
	}
	// (A message's book is written as it goes out, before the message and
	// before the prompts that go out with it: the books read begin after
	// the reply before the first.)
	from := len(all)
	if first < len(all) {
		from = 0
		for i := first - 1; i >= 0; i-- {
			if all[i].Type == transcript.TypeAssistant {
				from = i + 1
				break
			}
		}
	}
	at := map[string]int{}
	for i := from; i < len(all); i++ {
		e := &all[i]
		var b askBook
		if e.Type != transcript.TypeMeta || e.Key != metaAsks || (e.SessionID != "" && e.SessionID != session) || json.Unmarshal([]byte(e.Value), &b) != nil {
			continue
		}
		for _, r := range b.Open {
			if !gone(r) || !mine(r.Prompt) {
				continue
			}
			// (A later record of the message names its todo as mem calls
			// it since a label.)
			if k, ok := at[r.Prompt]; ok {
				a.taken[k] = r
				continue
			}
			at[r.Prompt] = len(a.taken)
			a.taken = append(a.taken, r)
		}
	}
	a.open = slices.DeleteFunc(a.open, gone)
	a.taken = slices.DeleteFunc(a.taken, func(r askRecord) bool { return a.holds(r.Name) })
}

// holds reports whether one of the open asks is the todo name.
func (a *askState) holds(name string) bool {
	return slices.ContainsFunc(a.open, func(r askRecord) bool { return r.Name == name })
}

// prompts names the prompts of a list of entries, by the ids the loop gave
// them, each with the place of its entry.
type prompts map[string]int

// has reports whether the prompt with that id is among them.
func (p prompts) has(id string) bool {
	_, ok := p[id]
	return ok
}

// promptsIn names the prompts that entries hold.
func promptsIn(entries []transcript.Entry) prompts {
	ids := prompts{}
	for i := range entries {
		var loop struct {
			Kind agent.EntryKind `json:"kind"`
			ID   string          `json:"id"`
		}
		if e := &entries[i]; e.Type == transcript.TypeUser && e.Extra[loopKey] != nil && json.Unmarshal(e.Extra[loopKey], &loop) == nil && loop.Kind == agent.EntryPrompt && loop.ID != "" {
			ids[loop.ID] = i
		}
	}
	return ids
}

// dropTaken gives up in mem the asks a rewind took back, as the next prompt
// goes out, before anything of mem goes with it: their messages are no
// more. It is the session's own input, which may give up a todo the cut
// turn had entered; one that mem holds closed already is only let go. One
// that mem will not give up (another session holds it) stays open there,
// and the person is told. In plan mode and under the hold mem is left
// alone, and they wait, as they do for a later prompt when mem could not
// be asked.
func (j *join) dropTaken(ctx context.Context) {
	if !j.run || j.frozen() {
		return
	}
	j.mu.Lock()
	taken := j.asks.taken
	j.asks.taken = nil
	// (A todo an open ask has come to hold, as the same words again found it
	// open while mem was not to be changed, is that ask's.)
	taken = slices.DeleteFunc(taken, func(r askRecord) bool { return j.asks.holds(r.Name) })
	j.mu.Unlock()
	if len(taken) == 0 {
		return
	}
	later := func(rs []askRecord) {
		j.mu.Lock()
		j.asks.taken = append(slices.Clone(rs), j.asks.taken...)
		j.mu.Unlock()
	}
	names := make([]string, len(taken))
	for i, r := range taken {
		names[i] = r.Name
	}
	client, err := j.vms.Get()
	var states []gnovm.AskState
	if err == nil {
		states, err = client.AskStates(ctx, j.project, j.id, names, false)
	}
	if err != nil {
		later(taken)
		return
	}
	// News of mem's from before the giving up is still told; the giving up
	// itself is the session's own change, no news.
	since, spoke := j.newsSince()
	news := spoke && j.vms.MemNewer(j.project, since)
	dropped := false
	for i, r := range taken {
		if states[i].Status != "" {
			continue
		}
		name := cmp.Or(states[i].Name, r.Name)
		j.mu.Lock()
		held := j.asks.holds(name)
		j.mu.Unlock()
		if held {
			// (Labelled since an open ask came to hold it: that ask's.)
			continue
		}
		if err := client.AskDrop(ctx, j.project, j.id, name, "its message was taken back: the conversation went back to before it"); err != nil {
			if ctx.Err() != nil {
				later(taken[i:])
				return
			}
			j.tell(agent.LevelWarning, "mem", fmt.Sprintf("Your message %q was taken back, but mem would not give up its todo `%s` (%v): it stays open there.", oneLineClip(r.Words, 80), name, err))
			continue
		}
		dropped = true
	}
	if dropped && !news {
		j.mu.Lock()
		j.asks.wrote = time.Now()
		j.mu.Unlock()
	}
	j.keepAsks()
}

// keepAsks writes the session's asks to its log when they changed, so
// that a session opened again knows them.
func (j *join) keepAsks() {
	j.mu.Lock()
	raw, err := json.Marshal(askBook{Open: j.asks.open, Wrote: j.asks.wrote, Gen: j.asks.gen, Look: j.asks.look})
	if err != nil || string(raw) == j.asks.kept {
		j.mu.Unlock()
		return
	}
	j.asks.kept = string(raw)
	j.mu.Unlock()
	_, _ = j.ts.Append(transcript.MetaEntry(metaAsks, string(raw)))
}

// fileAsk files a message the person typed as an ask of theirs: in mem, as
// a top-level todo made by the user, titled with their words, by one input
// of gnosh's, with no model asked; and with the session, due to be checked
// as the turn ends. It also learns where the session's other asks stand,
// in the same input, and lets go of those that are closed. It returns the
// other asks that are open, oldest first, which the mem line names, and the
// message's own todo, which the frame line names as the work to do first
// (spec/DECISIONS.md item 474). A message that cannot be filed leaves the
// turn to run without it, and the person is told once; its todo is then "".
// id is the message's own (agent.LineInfo.ID).
func (j *join) fileAsk(ctx context.Context, text, id string) ([]prompt.Ask, string) {
	words := strings.TrimSpace(text)
	j.mu.Lock()
	others := slices.Clone(j.asks.open)
	j.mu.Unlock()
	if words == "" {
		return askLines(others, ""), ""
	}
	names := make([]string, len(others))
	for i, r := range others {
		names[i] = r.Name
	}
	at := j.now()
	client, err := j.vms.Get()
	var filed gnovm.AskFiled
	var states []gnovm.AskState
	if err == nil {
		// The same words again, while the first are open, are the same ask,
		// whatever mem calls it by now.
		if k := slices.IndexFunc(others, func(r askRecord) bool { return r.Words == clipText(words, maxAskKept) }); k >= 0 {
			if states, err = client.AskStates(ctx, j.project, j.id, names, false); err == nil && states[k].Status == "" {
				filed = gnovm.AskFiled{Name: states[k].Name, Title: states[k].Title}
			}
		}
		if err == nil && filed.Name == "" {
			filed, states, err = client.FileAsk(ctx, j.project, j.id, words, at, names)
		}
	}
	if err != nil {
		if ctx.Err() == nil {
			j.askNotFiled(err)
		}
		return askLines(others, ""), ""
	}
	others = j.followed(others, states)
	j.mu.Lock()
	j.asks.wrote = time.Now()
	j.asks.told = nil
	j.asks.failed = false
	open := others[:0:0]
	for i, r := range others {
		if !keepOpen(r, states[i]) {
			continue
		}
		// The person typed: an ask set aside is pressed again, and one that
		// waits, maybe on them, is checked as this turn ends.
		r.Tries = 0
		if r.Waits {
			r.Due = true
		}
		open = append(open, r)
	}
	if k := slices.IndexFunc(open, func(r askRecord) bool { return r.Name == filed.Name }); k >= 0 {
		// The same words again, while the first are open: one ask.
		open[k].Due = true
	} else {
		open = append(open, askRecord{Name: filed.Name, Words: clipText(words, maxAskKept), At: at, Prompt: id, Due: true})
	}
	// What was taken up while mem was asked (a guard that opened a todo
	// again, the look at what an older gnosh closed) stays.
	for _, r := range j.asks.open {
		same := func(o askRecord) bool { return o.Name == r.Name }
		if !slices.ContainsFunc(others, same) && !slices.ContainsFunc(open, same) {
			open = append(open, r)
		}
	}
	j.asks.open = open
	// This turn serves the message (wakes.go): what it sets off later is
	// kept to it.
	j.wakes.served = union(j.wakes.served, []string{filed.Name})
	j.mu.Unlock()
	j.keepAsks()
	j.show()
	return askLines(open, filed.Name), filed.Name
}

// keepOpen reports whether an ask stays one of the session's, by where
// mem says it stands: open, or closed by a call of this session's that the
// check has still to judge. One closed by the person or by another session,
// forgotten, or gone from mem is let go.
func keepOpen(r askRecord, s gnovm.AskState) bool {
	switch s.Status {
	case "":
		return true
	case "done", "dropped":
		return r.Closed
	}
	return false
}

// askLines is the open asks as lines name them, oldest first, but for the
// one called except.
func askLines(open []askRecord, except string) []prompt.Ask {
	var out []prompt.Ask
	for _, r := range open {
		if r.Name != except {
			out = append(out, r.line())
		}
	}
	return out
}

// askNotFiled tells the person, once, that a message of theirs could not
// be filed in mem.
func (j *join) askNotFiled(err error) {
	j.mu.Lock()
	told := j.asks.failed
	j.asks.failed = true
	j.mu.Unlock()
	if !told {
		j.tell(agent.LevelWarning, "mem", fmt.Sprintf("Your message could not be filed in mem (%v), so this turn runs without it and nothing checks it as the turn ends. You are told this once; the next message that is filed ends it.", err))
	}
}

// awayAsks is Contribution.AwayAsks: the person's messages that are
// pressed (askRecord.pressed), oldest first. One that waits on something,
// or was set aside, is neither named to the session's own work nor keeps
// it at the base wait.
func (j *join) awayAsks() []prompt.Ask {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []prompt.Ask
	for _, r := range j.asks.open {
		if r.pressed() {
			a := r.line()
			// (The turn's record stands until a prompt starts the next.)
			a.LastWord = clipText(j.turn.last, maxAskKept) == r.Words
			out = append(out, a)
		}
	}
	return out
}

// awayHeld is Contribution.AwayHeld: the person's messages that wait on
// them, oldest first, which the session's own work is told to leave alone.
func (j *join) awayHeld() []prompt.Ask {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []prompt.Ask
	for _, r := range j.asks.open {
		if r.held() {
			out = append(out, r.line())
		}
	}
	return out
}

// heldWords is what the person typed in the turn that put an ask on hold,
// as the session keeps it: the turn's messages but the ask's own.
func heldWords(asked []string, own string) string {
	var rest []string
	for _, words := range asked {
		if words = strings.TrimSpace(words); words != "" && clipText(words, maxAskKept) != own {
			rest = append(rest, words)
		}
	}
	return oneLineClip(strings.Join(rest, " / "), maxHeldWords)
}

// heldAll reports whether every one of the asks named waits on the person,
// and there is one.
func (j *join) heldAll(names []string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(names) == 0 {
		return false
	}
	for _, name := range names {
		if !slices.ContainsFunc(j.asks.open, func(r askRecord) bool { return r.Name == name && r.held() }) {
			return false
		}
	}
	return true
}

// markAsks makes the asks that match due, as a turn that touches them
// begins.
func (j *join) markAsks(match func(r *askRecord) bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for i := range j.asks.open {
		if r := &j.asks.open[i]; match(r) {
			r.Due = true
		}
	}
}

// asksOfTurn marks what a hidden prompt that starts a turn means for the
// asks: the session's own work while the person is away takes the pressed
// ones first, so those are checked as its turns end; and the news that
// something the session ran beside its work has ended may be what one in
// progress waited for.
func (j *join) asksOfTurn(source string) {
	switch source {
	case app.SourceAway:
		// (Not a standing order: no verdict changes one in a turn of
		// gnosh's own, and each such turn would end on a request for none.)
		j.markAsks(func(r *askRecord) bool { return r.pressed() && !r.Standing })
	case app.SourceTaskNotification:
		// (Not one that waits on the person: what they put on hold ends at
		// their word, which they type, and never at the end of something
		// that ran. Judged here, one slip of the check would send the
		// agent back to paused work in a turn told to do no more on it.)
		j.markAsks(func(r *askRecord) bool { return r.Waits && !r.held() })
	}
}

// onMemGoals is the tools' OnMemGoals slot: a kept call of the session
// changed these top-level todos. An ask among them was worked on in this
// turn, and is checked as it ends; one the call closed or dropped is
// judged as closed by the agent.
func (j *join) onMemGoals(_ context.Context, _ string, goals []gnovm.MemGoal) {
	if !j.main {
		return
	}
	j.mu.Lock()
	for _, g := range goals {
		for i := range j.asks.open {
			if r := &j.asks.open[i]; r.Name == g.Name {
				r.Due = true
				r.Closed = g.Status == "done" || g.Status == "dropped"
				j.wakes.served = union(j.wakes.served, []string{r.Name})
			}
		}
	}
	j.mu.Unlock()
	// A plan the call began is the plan of the messages the turn serves,
	// which a trigger set for them may then work on (wakes.go).
	j.notePlans(goals)
}

// isAsk reports whether name is one of the session's open asks.
func (j *join) isAsk(name string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.ContainsFunc(j.asks.open, func(r askRecord) bool { return r.Name == name })
}

// asksDriver is the turn-end check of the person's asks. It is asked after
// the close check's send-back and the goal, and before the person's Stop
// hooks. A send-back is the turn's continuation, counted and put to the
// checkpoint as the goal's are.
func (j *join) asksDriver() agent.Driver {
	return agent.Driver{Name: "mem-asks", Every: 10, Marker: prompt.StopMarker, Decide: j.asksDecide}
}

// askJudged is an ask the check judges, with where mem says it stands.
// heard says the turn did not touch it: the check is shown it only so that
// the person's word, typed in this turn, can put it on hold.
type askJudged struct {
	rec   askRecord
	state gnovm.AskState
	heard bool
}

// asksDecide checks, as a turn would end, every ask the turn touched, in
// one side request, and does what each verdict says; when none of them
// sends the agent back, the reply is held to the work it says goes on
// (goeson.go). A turn that touched no ask costs nothing, unless it was held
// so before. A prompt the person typed that waits for its turn comes first:
// the check waits for the end of that turn, and so does a send-back the
// check would make. A check that cannot run sends nobody back; the asks
// stay due.
func (j *join) asksDecide(ctx context.Context, te agent.TurnEnd) (agent.Verdict, error) {
	j.mu.Lock()
	for _, r := range j.asks.open {
		if r.Due {
			j.asks.fresh = append(j.asks.fresh, r.Name)
		}
	}
	j.mu.Unlock()
	defer j.listFresh()
	v, err := j.asksJudged(ctx, te)
	if a := j.theAgent(); err == nil && v.Action == agent.End && a != nil && !typedWaiting(a) && !j.frozen() {
		// What the turn leaves open stands in the task list from here on.
		j.labelLeft(ctx, a)
	}
	return v, err
}

// asksJudged is asksDecide's check and its verdict.
func (j *join) asksJudged(ctx context.Context, te agent.TurnEnd) (agent.Verdict, error) {
	end := agent.Verdict{Action: agent.End}
	if j.frozen() {
		return end, nil
	}
	j.mu.Lock()
	var due []askRecord
	for _, r := range j.asks.open {
		if r.Due && len(due) < maxChecked {
			due = append(due, r)
		}
	}
	// What the person typed in this turn may be about any message of
	// theirs: "pause that for now". The pressed ones the turn did not touch
	// are shown to the check too, oldest first, and are heard for that word
	// alone (applyVerdicts).
	var heard []askRecord
	if j.turn.typed && len(due) > 0 {
		for _, r := range j.asks.open {
			if !r.Due && r.pressed() && len(due)+len(heard) < maxChecked {
				heard = append(heard, r)
			}
		}
	}
	held := j.turn.word.held
	j.mu.Unlock()
	a := j.theAgent()
	if a == nil || typedWaiting(a) {
		return end, nil
	}
	if len(due) == 0 && !held {
		// Nothing to ask a model of; a standing order holds all the same.
		return j.standingNudge(te), nil
	}
	if len(due) == 0 {
		// The turn goes on at its reply's word, and none of the person's
		// asks is due: the reply alone is checked.
		_, words, err := j.checkAsks(ctx, a, nil)
		if err != nil {
			return end, ctx.Err()
		}
		return j.holdToWord(j.wordOf(a, te.Text, words), words), nil
	}
	client, err := j.vms.Get()
	if err != nil {
		j.checkNotRun(due, err)
		return end, nil
	}
	all := append(slices.Clone(due), heard...)
	names := make([]string, len(all))
	for i, r := range all {
		names[i] = r.Name
	}
	states, err := client.AskStates(ctx, j.project, j.id, names[:len(due)], true)
	if err != nil {
		if ctx.Err() != nil {
			return agent.Verdict{}, ctx.Err()
		}
		j.checkNotRun(due, err)
		return end, nil
	}
	if len(heard) > 0 {
		// The messages the turn did not touch are shown for the person's
		// word alone: where they stand is read, and nothing of mem's text.
		// Unread, the turn's own are judged without them.
		more, err := client.AskStates(ctx, j.project, j.id, names[len(due):], false)
		switch {
		case err == nil && len(more) == len(heard):
			states = append(states, more...)
		case ctx.Err() != nil:
			return agent.Verdict{}, ctx.Err()
		default:
			all = all[:len(due)]
		}
	}
	var judged []askJudged
	var gone []string
	touched := false
	all = j.followed(all, states)
	for i, r := range all {
		if s := states[i]; keepOpen(r, s) {
			judged = append(judged, askJudged{rec: r, state: s, heard: i >= len(due)})
			touched = touched || i < len(due)
		} else {
			gone = append(gone, r.Name)
		}
	}
	if !touched {
		// None of the turn's own is left to judge: nothing is asked for the
		// sake of the others.
		judged = nil
	}
	j.updateAsks(gone, nil)
	if len(judged) == 0 {
		j.keepAsks()
		j.show()
		return end, nil
	}
	verdicts, words, err := j.checkAsks(ctx, a, judged)
	if err != nil {
		if ctx.Err() != nil {
			return agent.Verdict{}, ctx.Err()
		}
		j.keepAsks()
		j.checkNotRun(due, err)
		return end, nil
	}
	// What the conversation shows done is not done while a check on the
	// world fails (checks.go).
	// (Not for a message the turn did not touch: its "done" closes
	// nothing, so nothing is run to hold it against.)
	untouched := map[string]bool{}
	for _, x := range judged {
		untouched[x.rec.Name] = x.heard
	}
	for name, v := range verdicts {
		if v.verdict == verdictDone && !untouched[name] {
			if why := j.probesOfAsk(ctx, name); why != "" {
				verdicts[name] = askVerdict{verdict: verdictNotDone, reason: why}
			}
		}
	}
	how := j.wordOf(a, te.Text, words)
	v := j.applyVerdicts(ctx, client, a, judged, verdicts, how == wordHeld)
	if v.Action == agent.End {
		v = j.holdToWord(how, words)
		if v.Action == agent.End {
			v = j.standingNudge(te)
		}
		if v.Action == agent.End {
			// The turn ends here: was it a side question, beside the work
			// (aside.go)?
			j.asideFound(ctx, a, te, judged, verdicts)
		}
		return v, nil
	}
	if how == wordHeld {
		j.wentOn()
	}
	return v, nil
}

// standingNudge is the send-back of a turn of the session's own work (none
// of the person's prompts in it) that would end with nothing done, or with
// nothing worth doing, while a standing order of theirs holds the session to
// its work: to the next thing, once a turn (spec/DECISIONS.md item 469). A
// turn that called a tool and ends without saying that nothing is worth
// doing did something, and ends: the next one starts as it does (item 484).
// So does the next, unless the next word is still left to the person, after a
// turn that something in the background woke, which is kept to its own work
// and not sent to other.
func (j *join) standingNudge(te agent.TurnEnd) agent.Verdict {
	end := agent.Verdict{Action: agent.End}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.turn.away || j.turn.typed || j.turn.stoodBack {
		return end
	}
	if j.turn.calls > 0 && !prompt.HasMarkerLine(te.Text, prompt.AwayIdle) {
		return end
	}
	var orders []prompt.Ask
	for _, r := range j.asks.open {
		if r.Standing && r.pressed() {
			orders = append(orders, r.line())
		}
	}
	if len(orders) == 0 {
		return end
	}
	j.turn.stoodBack = true
	return agent.Verdict{Action: agent.Continue, Prompt: j.texts.StandingIdle(orders),
		Objection: fmt.Sprintf("the user's standing order `%s` holds: keep working and not stop", orders[0].Name)}
}

// typedWaiting reports whether a prompt the person typed waits for its
// turn.
func typedWaiting(a *agent.Agent) bool {
	for _, q := range a.Queued() {
		if q.Prompt.Typed() {
			return true
		}
	}
	return false
}

// checkNotRun tells the person that the check of their asks could not run.
// The asks stay open and due.
func (j *join) checkNotRun(due []askRecord, err error) {
	j.tell(agent.LevelWarning, "mem", fmt.Sprintf("The check of your message %s could not run (%v). It stays open in mem and is checked as a later turn ends.", askNames(due), err))
}

// askNames names asks in a line: `a`, `b`.
func askNames(asks []askRecord) string {
	names := make([]string, len(asks))
	for i, r := range asks {
		names[i] = "`" + r.Name + "`"
	}
	return strings.Join(names, ", ")
}

// checkAsks asks a model about the asks judged, and about the reply the
// turn would end on: one request, with each ask, what mem shows of it, what
// runs beside the conversation, and the end of the whole conversation, the
// work of popped todos included. It returns a verdict for each ask it
// answered about, and the words of the reply that say work goes on which
// nothing is doing.
func (j *join) checkAsks(ctx context.Context, a *agent.Agent, judged []askJudged) (map[string]askVerdict, string, error) {
	events := j.events()
	// What the agent looked at since each message, which gnosh counts
	// itself (sight.go); a model that takes no pictures was shown none.
	blind := takesNoPictures(a)
	shown := make([]prompt.AskShown, len(judged))
	for i, x := range judged {
		shown[i] = prompt.AskShown{Name: x.rec.Name, Words: x.rec.Words, When: x.rec.when(), Mem: x.state.Show, Blind: blind, Standing: x.rec.Standing}
		if x.heard {
			// Shown for the person's word alone: what mem holds of it is
			// not what is asked.
			shown[i].Mem = ""
		}
		if x.rec.held() {
			shown[i].Waiting = reasonOr(strings.TrimPrefix(x.rec.Found, "in progress: "), "it was found waiting on the user")
			if x.rec.Word != "" {
				shown[i].Waiting += " (their words then: " + strconv.Quote(x.rec.Word) + ")"
			}
		}
		if !blind {
			s := sightSince(events, x.rec.Words)
			shown[i].Pictures, shown[i].PicturesAfter = s.pictures, s.after
		}
	}
	var beside []string
	if j.s.Beside != nil {
		beside = j.s.Beside()
	}
	req := j.texts.AskCheck(prompt.AskCheckInput{Asks: shown, Beside: beside, Conversation: shownTo(events)})
	zero := 0.0
	res, err := a.Side(ctx, agent.SideRequest{
		Purpose: "ask-check", System: req.System, Prompt: req.Prompt,
		MaxTokens: min(300+120*len(judged), 1300), Temperature: &zero,
	})
	if err != nil {
		return nil, "", err
	}
	words := goesOnOf(res.Text, beside)
	if len(judged) == 0 {
		return nil, words, nil
	}
	verdicts, err := readVerdicts(res.Text, judged, beside)
	return verdicts, words, err
}

// askVerdict is what the check said of one ask.
type askVerdict struct {
	verdict string
	reason  string
	// on is what an ask in progress waits on: onUser, or the first word of
	// a thing that runs beside the conversation.
	on string
}

// holds reports whether the verdict, of a message the turn did not touch,
// puts it on hold: the person's word that it is to wait, or a "done" or an
// "answered", which of such a message is their word that it is no longer
// wanted, or a slip.
func (v askVerdict) holds() bool {
	return v.verdict == verdictWaits && v.on == onUser || v.verdict == verdictDone || v.verdict == verdictAnswered
}

// readVerdicts reads the check's answer. An entry is matched to its ask by
// name, or by the likeness of the names and its place when the answer has one
// entry for each ask and the name does not match: a small model copies a name
// loosely. An ask with no verdict that can be read stays due. An ask in progress
// waits on something that is there (waitsOnSomething), or it is not done.
func readVerdicts(text string, judged []askJudged, beside []string) (map[string]askVerdict, error) {
	obj, ok := agent.JSONObject(text)
	if !ok {
		return nil, fmt.Errorf("the check's answer could not be read: %s", clipText(text, 200))
	}
	type entry struct {
		Name    string `json:"name"`
		Verdict string `json:"verdict"`
		WaitsOn string `json:"waits_on"`
		Reason  string `json:"reason"`
	}
	var v struct {
		Asks []entry `json:"asks"`
		entry
	}
	if json.Unmarshal([]byte(obj), &v) != nil {
		return nil, fmt.Errorf("the check's answer could not be read: %s", clipText(text, 200))
	}
	entries := v.Asks
	if len(entries) == 0 && v.Verdict != "" {
		entries = []entry{v.entry}
	}
	out := map[string]askVerdict{}
	// An entry that names an ask exactly is that ask's. The others are for
	// the ask whose name they are most like, and else for the one at their
	// place, among the turn's own asks alone and only when there is one such
	// entry for each of those: a small model copies a name loosely. An entry so
	// matched never takes an ask that has an entry of its own. A message the
	// turn did not touch, shown for the person's word alone (heard), is matched
	// by its exact name or not at all: a verdict that put the wrong one on hold
	// would be worse than none.
	named, heard := map[string]bool{}, map[string]bool{}
	var shown, own []string // (the turn's own are shown first)
	for _, x := range judged {
		shown = append(shown, x.rec.Name)
		if x.heard {
			heard[x.rec.Name] = true
		} else {
			own = append(own, x.rec.Name)
		}
	}
	var rest, users, agents []int
	for i, e := range entries {
		name := strings.Trim(strings.TrimSpace(e.Name), "`\"'")
		if slices.ContainsFunc(judged, func(x askJudged) bool { return x.rec.Name == name }) {
			named[name] = true
		} else if who := speaker(name, judged); who == "user" {
			users = append(users, i)
		} else if who != "" {
			agents = append(agents, i)
		}
		if !heard[name] {
			rest = append(rest, i)
		}
	}
	// (An untouched one with an entry of its own takes no other.)
	shown = slices.DeleteFunc(shown, func(name string) bool { return heard[name] && named[name] })
	place := map[int]string{}
	switch {
	case len(own) == 1 && len(users) == 1 && len(rest) == 1+len(agents):
		// One message judged, and an entry for each who spoke, "the user"
		// and "the agent": the user's is the message's.
		place[users[0]] = own[0]
	case len(entries) > 1 && len(agents) > 0:
		// Of more messages than one, entries for who spoke do not say which is
		// meant.
	case len(rest) == len(own), len(rest) == len(shown):
		// One entry for each of the turn's own, or for each ask shown. (The
		// number in "message 2" is the entry's place, and no part of a name.)
		texts := make([]string, len(shown))
		for k, i := range rest {
			texts[k] = strings.Trim(entries[i].Name, "#0123456789 ")
		}
		for k, name := range bestOrder(texts, shown)[:len(rest)] {
			if !heard[name] {
				place[rest[k]] = name
			}
		}
	}
	for i, e := range entries {
		word := verdictWord(e.Verdict)
		if word == "" && heldVerdict(e.Verdict) {
			// "on hold", "paused": in progress, waiting on the user, whatever
			// it names beside that. A pause is the person's, and read as a
			// wait on something that runs, the work would go on by itself
			// when that ends.
			word = verdictWaits
			e.WaitsOn = onUser
		}
		if word == "" {
			continue
		}
		name := strings.Trim(strings.TrimSpace(e.Name), "`\"'")
		if !named[name] {
			at, ok := place[i]
			if !ok || named[at] {
				continue
			}
			name = at
		}
		v := askVerdict{verdict: word, reason: strings.TrimSpace(e.Reason)}
		if word == verdictWaits {
			if v.on = firstWord(e.WaitsOn); waitsOnUser(e.WaitsOn) {
				v.on = onUser
			}
		}
		if word == verdictWaits && !waitsOnSomething(e.WaitsOn, beside) {
			v = askVerdict{verdict: verdictNotDone, reason: waitsOnNothing + strings.TrimRight(v.reason, ". ") + ")"}
		}
		out[name] = v
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the check's answer gave no verdict that can be read: %s", clipText(text, 200))
	}
	return out, nil
}

// speaker says who spoke, "user" or "agent", when an entry is named for that
// ("the user's message", "agent-report"), and not for whom it was ("reply to the
// user"). One that has another word of a judged message's name in it is named for
// a message: "agent docs" is asked-agent-docs.
func speaker(name string, judged []askJudged) string {
	who := ""
	for _, w := range wordsOf(name) {
		switch w {
		case "user":
			who = cmp.Or(who, "user")
		case "agent", "assistant":
			who = cmp.Or(who, "agent")
		case "to":
			return who
		case "the", "s", "asked": // (every message's name begins with "asked")
		default:
			if slices.ContainsFunc(judged, func(x askJudged) bool { return fit(w, x.rec.Name) > 0 }) {
				return ""
			}
		}
	}
	return who
}

// An ask in progress waits on something, and the session goes back to it
// when that brings it back (spec/DECISIONS.md item 455). Jae, 17 December
// 2026, of a chat on a machine at home: "it was doing something but it
// didn't finish its task. what's wrong with gnosh? fix it". After an hour of
// work the model's reply said what it would do next, and the check found his
// message in progress: waiting, with nothing running for it to wait on. On
// that machine the session does not work on by itself (the awayAfter option
// is off), so nothing ever came back to it; two of his messages there had
// waited so for two days. The check now says what an ask in progress waits
// on: a thing on the list of what runs beside the conversation, whose end or
// news makes the ask due again (wakes.go), or "user", an answer the agent
// asked them for. One that names neither waits on nothing, and is not done:
// the agent is sent back to it and told how to wait for something outside
// (a command in the background that waits for it), as a reply that says the
// work goes on is held to it (goeson.go).

// waitsOnNothing begins the reason given for an ask the check found in
// progress that waits on nothing that is there: its own reason follows.
const waitsOnNothing = "it is not waiting on anything: nothing running beside the conversation is named for it, and it asks no answer of the user (the check said: "

// waitsOnSomething reports whether what the check says an ask in progress
// waits on is there: the user, or a thing on the list of what runs beside
// the conversation, by its first word.
func waitsOnSomething(on string, beside []string) bool {
	if waitsOnUser(on) {
		return true
	}
	switch strings.ToLower(strings.Trim(strings.TrimSpace(on), "`\"'.")) {
	case "", "none", "nothing", "null":
		return false
	}
	first := firstWord(on)
	for _, b := range beside {
		if first != "" && strings.EqualFold(first, firstWord(b)) {
			return true
		}
	}
	return false
}

// waitsOnUser reports whether what the check says an ask in progress waits
// on is the person.
func waitsOnUser(on string) bool {
	// A small model writes it loosely: "the user's word", "user (paused)",
	// "User: their go-ahead". The first word decides, after "the".
	words := strings.FieldsFunc(strings.ToLower(on), func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || strings.ContainsRune("`\"'’.,:;()[]", r)
	})
	if len(words) > 0 && words[0] == "the" {
		words = words[1:]
	}
	if len(words) == 0 {
		return false
	}
	switch words[0] {
	case "user", "users", "you":
		return true
	}
	return false
}

// verdictWord reads a verdict as one of the five, or "".
func verdictWord(s string) string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == ' ' || r == '_' || r == '-' })
	switch strings.Join(words, " ") {
	case "answered":
		return verdictAnswered
	case "done":
		return verdictDone
	case "in progress", "waiting", "waits":
		return verdictWaits
	case "standing", "standing order", "ongoing":
		return verdictStanding
	case "not done", "notdone", "not yet done":
		return verdictNotDone
	}
	return ""
}

// heldVerdict reports whether a verdict that is none of the four is one of
// the few phrases that say the message is on hold or waits on the user:
// "on hold", "paused", "in progress (on hold)", "waiting on the user". It
// is read as in progress, waiting on the user. Only the whole verdict
// counts: "done (it had been paused)" and "not done, no longer on hold"
// are no verdict at all, as before.
func heldVerdict(s string) bool {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return r == ' ' || r == '_' || r == '-' || strings.ContainsRune("`\"'’.,:;()[]", r)
	})
	switch strings.Join(words, " ") {
	case "on hold", "paused", "held", "hold",
		"waiting on the user", "waiting on user", "waits on the user", "waits on user",
		"waiting for the user", "waiting for user", "waits for the user", "waits for user",
		"in progress on hold", "in progress paused", "in progress held",
		"in progress waiting on the user", "in progress waits on the user",
		"on hold waiting on the user", "paused waiting on the user",
		"paused by the user", "on hold by the user":
		return true
	}
	return false
}

// applyVerdicts does what the check found. An answered ask is closed with
// no line, and a done one with a line that says what shows it, both as
// gnosh's own input; mem refuses while the agent stands in it or todos
// under it are open, and it then stays open until a call touches it again.
// An ask in progress stays open and is checked again when what it waits on
// may have ended, or when the person types. An ask not done sends the
// agent back to it, at most maxSendBacks times in a row in a turn; the
// maxTries-th time it is found not done since the person last typed, it is
// set aside, and the person is told in a line. A close of the agent's that
// the check finds not done, or in progress, is reopened with what it found.
// With goesOn the turn goes on whatever becomes of the asks, at its reply's
// word (goeson.go): an ask not done by then is no try that failed, and one
// that stays open is checked again as the next stretch of the turn ends.
func (j *join) applyVerdicts(ctx context.Context, client *gnovm.Client, a *agent.Agent, judged []askJudged, verdicts map[string]askVerdict, goesOn bool) agent.Verdict {
	var (
		missing []prompt.AskMissing
		lines   []string
		stuck   []string
		waiting []string
		kept    []string // the asks a turn of words alone left on hold
		closed  []string
		changed []askRecord
		wrote   bool
		// stood and ended are the lines that say a message became a
		// standing order, or that the person's word ended one.
		stood, ended []string
	)
	j.mu.Lock()
	back, told := maps.Clone(j.turn.asksBack), maps.Clone(j.asks.told)
	calls, typed := j.turn.calls, j.turn.typed
	asked := slices.Clone(j.turn.asked)
	j.mu.Unlock()
	if back == nil {
		back = map[string]int{}
	}
	if told == nil {
		told = map[string]bool{}
	}
	for _, x := range judged {
		v, ok := verdicts[x.rec.Name]
		if !ok {
			continue
		}
		r, open := x.rec, x.state.Status == ""
		words := r.quoted()
		if r.Standing && typed && open && v.holds() {
			// A standing order the person's word ended or paused, in a turn
			// they typed in: it is over, and they are told. Saying it again
			// starts it again. (A message the turn did not touch is shown to
			// the check only in such a turn.)
			if err := client.AskClose(ctx, j.project, r.Name, "ended: "+v.reason); err != nil {
				r.Due = false
				changed = append(changed, r)
				continue
			}
			wrote = true
			closed = append(closed, r.Name)
			delete(back, r.Name)
			ended = append(ended, fmt.Sprintf("Standing order ended: %s: %s.", words, reasonOr(v.reason, "the check found your word that it is over")))
			continue
		}
		if r.Standing && !x.heard {
			// A standing order stands whatever else the check finds of it:
			// no work, reply or pause of the agent's ends it, nor anything in
			// a turn of gnosh's own, and it sends nobody back. A close of the
			// agent's is undone.
			if !open {
				wrote = j.reopenAsk(ctx, client, x, "standing: the user's word has not ended it") || wrote
			}
			r.Due, r.Tries, r.Closed = false, 0, false
			if v.verdict == verdictStanding {
				r.Found = "standing: " + v.reason
			}
			changed = append(changed, r)
			continue
		}
		if x.heard {
			// The turn did not touch it: only the person's word that it is
			// to wait is taken from the check. A "done" or an "answered" of
			// such a message is a word of theirs too ("stop that, I don't
			// need it"), or a slip: either way it is put on hold and they
			// are told, which closes nothing and lets nothing go on with it.
			// A "not done" changes nothing.
			if open && v.holds() {
				r.Waits, r.On, r.Found, r.Word = true, onUser, "in progress: "+v.reason, heldWords(asked, r.Words)
				changed = append(changed, r)
				waiting = append(waiting, fmt.Sprintf("Waiting on you: %s: %s. Nothing goes on with it by itself until you say so.", words, reasonOr(v.reason, "the check found it waiting on you")))
			}
			continue
		}
		wasHeld := r.held()
		if wasHeld && calls == 0 && v.verdict != verdictAnswered && v.verdict != verdictDone {
			// A turn of words alone did nothing on it, so it stays on hold
			// whatever the check makes of it: a slip here would send the
			// agent back to paused work in the middle of a question. If
			// the person said to go on, their own message is not done and
			// sends the agent to the work; the check after that work
			// judges this one.
			r.Due = goesOn
			kept = append(kept, r.Name)
			changed = append(changed, r)
			continue
		}
		switch v.verdict {
		case verdictAnswered, verdictDone:
			if open {
				result := v.reason
				if v.verdict == verdictAnswered {
					result = "answered: " + v.reason
				}
				if err := client.AskClose(ctx, j.project, r.Name, result); err != nil {
					r.Due, r.Closed, r.Waits, r.On, r.Word, r.Found = false, false, false, "", "", ""
					changed = append(changed, r)
					continue
				}
				wrote = true
			}
			closed = append(closed, r.Name)
			delete(back, r.Name)
			if v.verdict == verdictDone {
				lines = append(lines, fmt.Sprintf("Done: %s: %s", words, v.reason))
			}
		case verdictWaits:
			if !open {
				wrote = j.reopenAsk(ctx, client, x, "in progress: "+v.reason) || wrote
			}
			if v.on == onUser && !wasHeld && !typed {
				// Found on hold in a turn the person did not type in: no
				// reply of that turn tells them, so a line does.
				waiting = append(waiting, fmt.Sprintf("Waiting on you: %s: %s. Nothing goes on with it by itself until you say so.", words, reasonOr(v.reason, "the check found it waiting on you")))
			}
			if wasHeld && v.on != onUser {
				// It was on hold, and now waits on a thing that runs: they
				// are told, as of any hold that ends.
				waiting = append(waiting, fmt.Sprintf("No longer waiting on you: %s: it waits on %s (%s).", words, v.on, reasonOr(v.reason, "the check found it so")))
			}
			// The words kept with it are those of the turn that first found
			// it waiting on them. Found so again after work was done, what
			// the check now says of it stands alone: the cause may be a new
			// one, a question of the agent's after they said to go on.
			r.Word = ""
			if v.on == onUser && !wasHeld && typed {
				r.Word = heldWords(asked, r.Words)
			}
			r.Due, r.Closed, r.Waits, r.On, r.Found = goesOn, false, true, v.on, "in progress: "+v.reason
			delete(back, r.Name)
			changed = append(changed, r)
		case verdictStanding:
			// Found a standing order: it stays open, presses the session's
			// own work and sends nobody back; the person is told once.
			if !open {
				wrote = j.reopenAsk(ctx, client, x, "standing: "+v.reason) || wrote
			}
			r.Standing, r.Due, r.Closed, r.Waits, r.On, r.Word, r.Tries, r.Found = true, false, false, false, "", "", 0, "standing: "+v.reason
			delete(back, r.Name)
			changed = append(changed, r)
			goes := "The session goes on by itself, turn after turn, until you tell it to stop"
			if j.s.WorksOn != nil && !j.s.WorksOn() {
				goes = "But work on its own is off here, so it stops as each turn ends: /away on turns it on"
			}
			stood = append(stood, fmt.Sprintf("Held as a standing order: %s: %s. %s.", words, reasonOr(v.reason, "the check found it so"), goes))
		case verdictNotDone:
			if !open {
				wrote = j.reopenAsk(ctx, client, x, v.reason) || wrote
			}
			r.Closed, r.Waits, r.On, r.Word, r.Found = false, false, "", "", "not done: "+v.reason
			if wasHeld {
				// It was on hold, and the turn did something: it waits on
				// the person no more. That alone sends nobody back and
				// counts no try: their word to go on is a message of its
				// own, which does. They are told, so that a check that got
				// it wrong is theirs to see.
				r.Due = goesOn
				waiting = append(waiting, fmt.Sprintf("No longer waiting on you: %s: %s.", words, reasonOr(v.reason, "the check found it not done")))
				changed = append(changed, r)
				continue
			}
			if !goesOn {
				r.Tries++
			}
			switch {
			case r.Tries >= maxTries:
				// Set aside: no send-back, and the session's own work no
				// longer takes it up, until the person types again.
				r.Due = false
				if !told[r.Name] {
					told[r.Name] = true
					stuck = append(stuck, fmt.Sprintf("Still not done after three tries: %q (%s). It waits for you.", r.shown(), strings.TrimRight(v.reason, ". ")))
				}
			case back[r.Name] < maxSendBacks:
				r.Due = true
				missing = append(missing, prompt.AskMissing{Name: r.Name, Words: r.Words, Reason: v.reason})
			default:
				// This turn sent the agent back to it twice already.
				r.Due = goesOn
			}
			changed = append(changed, r)
		}
	}
	// The person typed meanwhile: their prompt comes first, and the asks
	// not done are checked again as its turn ends.
	sendBack := len(missing) > 0 && !typedWaiting(a)
	if sendBack {
		// The turn goes on, to the work of a message that is not done:
		// the asks left on hold are judged again as it ends, with what
		// it then did.
		for i := range changed {
			if slices.Contains(kept, changed[i].Name) {
				changed[i].Due = true
			}
		}
	}
	j.mu.Lock()
	if sendBack {
		for _, m := range missing {
			back[m.Name]++
		}
	}
	j.turn.asksBack = back
	j.asks.told = told
	if wrote {
		j.asks.wrote = time.Now()
	}
	j.mu.Unlock()
	j.updateAsks(closed, changed)
	j.keepAsks()
	j.show()
	for _, line := range lines {
		j.tell(agent.LevelInfo, "mem", line)
	}
	for _, line := range waiting {
		j.tell(agent.LevelInfo, "mem", line)
	}
	for _, line := range append(stood, ended...) {
		j.tell(agent.LevelInfo, "mem", line)
	}
	for _, line := range stuck {
		j.tell(agent.LevelWarning, "mem", line)
	}
	if !sendBack {
		return agent.Verdict{Action: agent.End}
	}
	objection := fmt.Sprintf("the user's message `%s` is not done: %s", missing[0].Name, missing[0].Reason)
	if n := len(missing) - 1; n > 0 {
		objection += fmt.Sprintf(" (and %d more)", n)
	}
	return agent.Verdict{Action: agent.Continue, Prompt: j.texts.AskNotDone(missing), Objection: objection}
}

// reopenAsk opens again an ask the agent closed and the check found not
// done, with what it found as a note, as the goal judge does. It reports
// whether mem was changed.
func (j *join) reopenAsk(ctx context.Context, client *gnovm.Client, x askJudged, found string) bool {
	return client.GoalReopen(ctx, j.project, gnovm.GoalBinding{Name: x.rec.Name, Title: x.state.Title}, found) == nil
}

// updateAsks lets go of the asks named in gone and puts changed in place
// of the asks of the same names.
func (j *join) updateAsks(gone []string, changed []askRecord) {
	if len(gone) == 0 && len(changed) == 0 {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	open := j.asks.open[:0:0]
	for _, r := range j.asks.open {
		if slices.Contains(gone, r.Name) {
			continue
		}
		if k := slices.IndexFunc(changed, func(c askRecord) bool { return c.Name == r.Name }); k >= 0 {
			r = changed[k]
		}
		open = append(open, r)
	}
	j.asks.open = open
}

// asksTurnEnded is told how a turn ended. A turn the person stopped, one
// the model stopped at a checkpoint, and one a refusal or a hook ended
// leave the asks it touched open and not due: the person takes it from
// there, and their next message says what they want. A turn a tool ended
// as it meant to (a restart) leaves them due, for the turn that goes on.
func (j *join) asksTurnEnded(res agent.TurnResult) {
	switch {
	case res.Reason == agent.EndStopped, res.Reason == agent.EndModelStopped:
	case res.Reason == agent.EndHalted && !res.Planned:
	default:
		return
	}
	j.mu.Lock()
	for i := range j.asks.open {
		j.asks.open[i].Due = false
	}
	j.mu.Unlock()
	j.keepAsks()
	j.show()
}

// shownAsks is the asks the task list shows after mem's own lines, whose
// names are listed: those the check has looked at and found still open, by
// their labels (label.go). One that is due is the turn's own work, and one
// that mem's list has a line of, or of a todo under it, is not shown twice.
func shownAsks(open []askRecord, listed []string) []string {
	var out []string
	for _, r := range open {
		if r.Due || slices.ContainsFunc(listed, func(n string) bool { return n == r.Name || strings.HasPrefix(n, r.Name+"/") }) {
			continue
		}
		if r.held() {
			// On hold at their word, or for their answer: the line says
			// whose move it is.
			out = append(out, r.shown()+" (waits on you)")
			continue
		}
		out = append(out, r.shown())
	}
	return out
}

// reasonOr is a reason of the check as a line says it: without the period at
// its end, and none when the check gave no reason.
func reasonOr(reason, none string) string {
	if reason = strings.TrimRight(strings.TrimSpace(reason), ". "); reason == "" {
		return none
	}
	return reason
}

// oneLineClip is s on one line, cut to max characters.
func oneLineClip(s string, max int) string {
	return clipText(strings.Join(strings.Fields(s), " "), max)
}
