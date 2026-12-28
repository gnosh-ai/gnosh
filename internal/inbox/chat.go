package inbox

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// lookEvery is how often a session looks at the inbox.
const lookEvery = 2 * time.Second

// What one prompt is told at most: tellBytes of messages, as they are sent
// (their blocks, escapes and all), and tellCount messages, but always the
// oldest one waiting that fits the room the conversation has left. The
// rest go with the prompts after it.
const (
	tellBytes = 16 << 10
	tellCount = 8
)

// A message whose block would be longer than inlineMax is given by its
// start, startBytes of its text, and the path of its file, which Read
// shows: a message can be 16 KiB, and its block, with every character
// written as an entity, five times that.
const (
	inlineMax  = 4 << 10
	startBytes = 1 << 10
)

// maxWaiting is the most messages a session keeps in mind to tell; past
// it, the newest are left to /inbox, and the model is told how many.
var maxWaiting = 500

// partSource is the source of what a session is told of the inbox.
const partSource = "inbox"

// waitingFile is the file, in the session's own folder, that holds the
// names of the messages the session found and has not told yet, so that a
// restart of the program (an update, /restart) loses none of them.
const waitingFile = "inbox-waiting"

// session joins a session a person attends: the look at the inbox, the
// line for the person as a message comes, the messages told to the model
// live (before the next request, and an idle session woken for them), the
// inbox hold, and /inbox. A sub-agent is told nothing (the session that
// started it is), nor is a run nobody attends.
func (f *feature) session(_ context.Context, s *app.Session) (*app.Contribution, error) {
	if s.SubAgent || !s.Interactive || s.Dirs.State == "" {
		return &app.Contribution{}, nil
	}
	c := &chat{f: f, s: s, box: f.box(s.Dirs.State), stop: make(chan struct{}), seen: map[string]bool{}, told: map[string]bool{}, toldFrom: map[string]time.Time{}, found: map[string]time.Time{}, queued: map[string]time.Time{}, wakes: map[string][]time.Time{}, spent: map[string]bool{}, sending: map[string]bool{}, own: map[string]bool{}}
	c.box.Now = s.Now
	c.since = c.now()
	c.remember()
	return &app.Contribution{
		PromptLines:   []func(context.Context, agent.LineInfo) ([]agent.Part, error){c.promptLines},
		BeforeRequest: []func(context.Context, agent.RequestInfo) ([]agent.Part, error){c.beforeRequest},
		AfterStored:   c.afterStored,
		TurnEnded:     c.turnEnded,
		Holds:         c.holds,
		HoldMark:      c.holdMark,
		HoldsWork:     c.holdsWork,
		Slash: []app.SlashCommand{{
			Name:    "inbox",
			Summary: "The messages your other machines sent to this one's inbox: who sent each, when, and what it says.",
			InRun:   true,
			Run:     c.slash,
		}},
		Ready: c.ready,
		Close: c.close,
	}, nil
}

// chat is the inbox in one session.
type chat struct {
	f    *feature
	s    *app.Session
	box  *Box
	stop chan struct{}
	once sync.Once

	// since is when this process began to look: a message some other
	// session was told already is told here only when it came after, or
	// when this session found it before a restart (waitingFile).
	since time.Time

	mu sync.Mutex
	// seen are the messages this session has found, by their names;
	// waiting the ones it found and has not told yet, oldest first; told
	// the ones its own conversation holds; and more how many it found past
	// maxWaiting and left to /inbox.
	seen    map[string]bool
	waiting []string
	told    map[string]bool
	more    int
	// broken is the last reason the inbox could not be read, said to the
	// person once, and heldFor the last reason messages were kept from the
	// model (hosted).
	broken, heldFor string
	// summaryWarned says the person was told that a summary may carry
	// messages' words to a hosted model (warnSummary).
	summaryWarned bool
	// found is when this session found each message that waits, and
	// queued when each prompt the person typed while a turn ran was put in
	// line, by its id: such a prompt goes out later, and ends the inbox
	// hold only when it was typed after the messages that hold it came.
	found, queued map[string]time.Time
	// toldFrom are the machines whose messages were told and not typed
	// after yet, trusted or not, with when the newest of each was found.
	// While one of them is not trusted the inbox hold is on: every change
	// of the session's asks the person (holding). held are those the
	// person was last told hold the session (status, weigh).
	toldFrom map[string]time.Time
	held     []string
	// wokeFor is when the newest message a turn was woken for was found,
	// and lastWake when that was: a message is woken for once, and the
	// session at most once in wakeGap. wakes are, by machine, when its
	// messages woke the session in the last senderWindow, and spent the
	// machines the person was told have woken it all they may for now.
	wokeFor, lastWake time.Time
	wakes             map[string][]time.Time
	spent             map[string]bool
	// own are the messages this session sent, by the receipts in the
	// results of its calls that sent: it is not told one (sent). It holds
	// nothing either way: a message that is told holds the session as any
	// does. sending are its shell calls that send to an inbox, by their
	// ids, from when the reply that made them is stored until their
	// results are; aside the messages found meanwhile, which wait for
	// those results. sendResults are the results of the sends its file
	// holds, read for receipts once its shell's mark, shellMark, is known
	// (ready).
	own, sending map[string]bool
	aside        []setAside
	sendResults  []string
	shellMark    string
}

// shellMarkOf is the mark of the session's shell (shelltool.MarkVar),
// which the receipts of its commands' sends are bound to; "" when it has
// none. The shell is made, and a restart's handed over, before the
// session is ready.
func (c *chat) shellMarkOf() string {
	if c.s.Shell == nil {
		return ""
	}
	if m := c.s.Shell(); m != nil {
		return m.Mark()
	}
	return ""
}

// setAside is a message found while the session sent one, and when it was
// found.
type setAside struct {
	m  Message
	at time.Time
}

func (c *chat) now() time.Time {
	if c.s.Now != nil {
		return c.s.Now()
	}
	return time.Now()
}

// remember takes up what the session knew before the program started:
// the messages its conversation was told already, and the ones it had
// found and not told yet when the program was last stopped.
func (c *chat) remember() {
	c.rememberWakes()
	if c.s.Transcript != nil {
		// The inbox hold too, as the file leaves it: on from a note that
		// told a message of a machine the person does not trust, off from
		// a prompt they typed after it. A restart (which a model may ask
		// for) does not lift it.
		typedAt := map[string]time.Time{}
		sendCalls := map[string]bool{}
		for _, e := range c.s.Transcript.Entries() {
			f := loopOf(e)
			switch {
			case f.Kind == string(agent.EntryQueued) && !f.Hidden && f.Source == "":
				typedAt[f.ID] = e.Timestamp
			case f.Kind == string(agent.EntryPrompt) && !f.Hidden && f.Source == "":
				at, ok := typedAt[f.ID]
				if !ok {
					at = e.Timestamp
				}
				c.typedPrompt(at)
			}
			// The messages it sent itself, by the receipts in the results
			// of its calls that sent (sent).
			switch {
			case e.Type == transcript.TypeAssistant:
				for _, u := range e.Message.ToolUses() {
					if sends(u) {
						sendCalls[u.ID] = true
					}
				}
			case e.Type == transcript.TypeUser && e.Source == transcript.SourceToolResults:
				for _, b := range e.Message.Blocks {
					if b.Type != core.BlockToolResult || !sendCalls[b.ToolUseID] {
						continue
					}
					c.sendResults = append(c.sendResults, core.TextOf(b.Content))
				}
			}
			// Only the inbox's own notes: a reply of the model's, or any
			// other entry, that quotes a block's start tells nothing.
			if !inboxNote(e) {
				continue
			}
			for _, m := range toldRule.FindAllStringSubmatch(e.Message.Text(), -1) {
				c.told[m[1]] = true
				c.seen[m[1]] = true
				if _, from, _ := c.box.named(m[1]); from != "" {
					c.toldFrom[from] = e.Timestamp
				}
			}
		}
		if c.held = c.holding(); len(c.held) > 0 {
			c.status()
		}
	}
	if path := c.waitingPath(); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		for _, id := range strings.Fields(string(data)) {
			if idRule.MatchString(id) && !c.seen[id] && len(c.waiting) < maxWaiting {
				c.seen[id] = true
				c.waiting = append(c.waiting, id)
			}
		}
	}
}

// inboxNote reports whether the entry of a session's file is a note of the
// inbox's: what gnosh put in front of the model with a prompt, as the
// session's log writes it (a note of gnosh's, its source the inbox's).
func inboxNote(e transcript.Entry) bool {
	return e.Type == transcript.TypeUser && e.Source == transcript.SourceNotice && loopOf(e).Source == partSource
}

// loopFields is what the session's log keeps of an entry of the loop's
// that the file's format has no field for, as far as the inbox reads it.
type loopFields struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Hidden bool   `json:"hidden"`
	Source string `json:"src"`
}

// loopOf reads the loop's own fields of an entry of the session's file;
// none, for one that has none.
func loopOf(e transcript.Entry) loopFields {
	var f loopFields
	if raw, ok := e.Extra["loop"]; ok {
		_ = json.Unmarshal(raw, &f)
	}
	return f
}

// waitingPath is the session's waitingFile, or "" when the session has no
// folder of its own.
func (c *chat) waitingPath() string {
	if c.s.Dirs.Session == "" {
		return ""
	}
	return filepath.Join(c.s.Dirs.Session, waitingFile)
}

// keepWaiting writes the names that wait to the session's waitingFile,
// whole or not at all. It is called with mu held. A file that cannot be
// written costs only a restart's memory of them.
func (c *chat) keepWaiting() {
	path := c.waitingPath()
	if path == "" {
		return
	}
	ids := c.waiting
	for _, a := range c.aside {
		ids = append(ids[:len(ids):len(ids)], a.m.ID)
	}
	if len(ids) == 0 {
		os.Remove(path)
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	_ = config.WriteFileAtomic(path, []byte(strings.Join(ids, "\n")+"\n"), 0o600)
}

// ready begins the look at the inbox, once the messages the session sent
// before it started are known by their receipts. A restart that carries
// the session's background commands over keeps its shell's mark; one
// that starts the shell afresh makes a new one, which no earlier receipt
// bears.
func (c *chat) ready(*agent.Agent) {
	every := c.f.o.Look
	if every <= 0 {
		every = lookEvery
	}
	mark := c.shellMarkOf() // (not under mu: it asks the shell)
	c.mu.Lock()
	c.shellMark = mark
	for _, text := range c.sendResults {
		for _, id := range c.box.receipts(c.shellMark, text) {
			c.own[id] = true
			c.seen[id] = true
		}
	}
	c.sendResults = nil
	c.mu.Unlock()
	c.look()
	c.wake()
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-c.stop:
				return
			case <-t.C:
				c.look()
				c.wake()
			}
		}
	}()
}

// close ends the look.
func (c *chat) close(context.Context) { c.once.Do(func() { close(c.stop) }) }

// look finds the messages this session has not seen: every one no session
// was told, and every one that came since it began to look. Each waits to
// be told before the next request (beforeRequest, or a turn wake starts),
// and the person is shown a line of it as it is found. A message is seen once it is read, or found to be no
// message: one that moved or went while it was looked at is looked for
// again. First the person is told what their trust changed of the inbox hold
// (weigh).
func (c *chat) look() {
	c.weigh()
	all, err := c.box.entries()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if why := err.Error(); why != c.broken {
			c.broken = why
			c.notice(agent.LevelWarning, "The inbox could not be read, so no message from another machine reaches this session: "+oneLine(why, 300))
		}
		return
	}
	c.broken = ""
	// What waited aside past the end of any send is let go: a send may
	// wait on the person's yes, and they are not kept from the rest
	// meanwhile.
	found := false
	now := c.now()
	kept := c.aside[:0]
	for _, a := range c.aside {
		if now.Sub(a.at) <= asideMost {
			kept = append(kept, a)
		} else if !c.own[a.m.ID] {
			c.queue(a.m, now)
		}
	}
	// (What is set aside is kept with what waits, in the waitingFile.)
	aside := len(kept) < len(c.aside)
	c.aside = kept
	for _, e := range all {
		if e.id == "" || c.seen[e.id] || e.told && e.at.Before(c.since) {
			continue
		}
		m, err := readEntry(e)
		if !seenAfter(err) {
			continue // looked at again next time
		}
		c.seen[e.id] = true
		if err != nil || c.own[e.id] {
			continue // no message, or one the session sent: it is looked at no more
		}
		if len(c.sending) > 0 {
			// A command of the session's sends: this may be its own
			// message, which the command's result names (sent).
			if len(c.aside) >= maxWaiting {
				c.more++
				continue
			}
			c.aside = append(c.aside, setAside{m, c.now()})
			aside = true
			continue
		}
		found = c.queue(m, c.now()) || found
	}
	if found || aside {
		c.keepWaiting()
	}
}

// queue puts a message the session found at at in line to be told, and
// shows the person its line, unless too many wait. It reports whether it
// did. The caller holds c.mu, and writes the waitingFile after.
func (c *chat) queue(m Message, at time.Time) bool {
	if len(c.waiting) >= maxWaiting {
		c.more++
		return false
	}
	c.waiting = append(c.waiting, m.ID)
	c.found[m.ID] = at
	c.notice(agent.LevelInfo, fmt.Sprintf("A message from %s came to this machine's inbox: “%s” The model is told it now, as a message from %s and not your words. /inbox lists them.",
		m.From, oneLine(m.Text, 160), m.From))
	return true
}

// A session that leaves a message in its own machine's inbox, for another
// session there, is neither told it nor held by it (spec/DECISIONS.md item
// 514): the words are its own model's, and the inbox hold is for words
// from elsewhere. Every other session is told it, and held by it, as
// before. Which message is its own the receipt says that gnosh inbox send
// prints (receipt.go), in the result of a call of the session's that sends,
// and in no other. From when the reply that makes such a call is stored
// until its result is, what comes to the inbox waits aside, so that the
// person is not shown a line of a message the model will not be told; for
// asideMost at most, since the call may first wait on the person's yes.

// asideMost is how long a message waits aside at most: longer than any
// send runs.
const asideMost = sendDeadline + 30*time.Second

// sendsRule is a command that sends to an inbox, as the session's shell
// runs it.
var sendsRule = regexp.MustCompile(`\binbox\s+send\b`)

// sends reports whether a tool call of the session's is a command that
// sends to an inbox.
func sends(u core.Block) bool {
	if u.Name != shellTool {
		return false
	}
	var in struct {
		Command string `json:"command"`
	}
	return json.Unmarshal(u.Input, &in) == nil && sendsRule.MatchString(in.Command)
}

// shellTool is the session's shell tool, by its name (shelltool.BashName).
const shellTool = "Bash"

// sendingIn takes in a reply of the session's as it is stored: each of its
// calls that sends is sending until its result is stored.
func (c *chat) sendingIn(m core.Message) {
	var ids []string
	for _, u := range m.ToolUses() {
		if sends(u) {
			ids = append(ids, u.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		c.sending[id] = true
	}
}

// sent takes in the result of a call of the session's as it is stored. The
// messages the receipts in a sending call's result name, with their proofs,
// are the session's own; another call's result names none. What was set
// aside while calls sent is let go once none does.
func (c *chat) sent(call, result string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.sending[call] {
		return
	}
	delete(c.sending, call)
	for _, id := range c.box.receipts(c.shellMark, result) {
		c.own[id] = true
		c.seen[id] = true
	}
	if c.letAsideGo() {
		c.keepWaiting()
	}
}

// letAsideGo puts what was set aside in line once no call of the session's
// sends, but for the session's own messages, and reports whether it let any
// go, for the waitingFile. The caller holds c.mu.
func (c *chat) letAsideGo() bool {
	if len(c.sending) > 0 || len(c.aside) == 0 {
		return false
	}
	for _, a := range c.aside {
		if !c.own[a.m.ID] {
			c.queue(a.m, c.now())
		}
	}
	c.aside = nil
	return true
}

// notice puts a line in front of the person.
func (c *chat) notice(level agent.Level, text string) {
	if c.s.Notice != nil {
		c.s.Notice(level, partSource, text)
	}
}

// holdOverSource is the source of the line that goes with the prompt that
// ends the inbox hold.
const holdOverSource = "inbox-hold"

// promptLines watches the prompts that go out: one the person typed after
// the messages that hold the session came ends the inbox hold, and one
// they put in line while a turn ran counts from when they typed it, so a
// prompt typed before a message came does not end a hold that message
// began. As the hold ends the person is shown what happened under it
// (Session.HoldAccount), and the model is told, with that prompt, that
// the messages are still their machines' words and not the person's
// instruction. Messages themselves go before the request (beforeRequest),
// whatever prompt it carries.
func (c *chat) promptLines(_ context.Context, info agent.LineInfo) ([]agent.Part, error) {
	if info.Prompt.Hidden || info.Prompt.Source != "" {
		return nil, nil
	}
	c.mu.Lock()
	typed, inLine := c.queued[info.ID]
	delete(c.queued, info.ID)
	if !inLine {
		typed = c.now()
	}
	ended := c.typedPrompt(typed)
	c.mu.Unlock()
	if !ended {
		return nil, nil
	}
	c.holdOver("you typed")
	texts := c.s.Texts
	if texts == nil {
		texts = prompt.Builtin()
	}
	return []agent.Part{{Source: holdOverSource, Text: texts.InboxHoldOver()}}, nil
}

// beforeRequest tells the model the messages that wait, before every
// request of every turn of the session's own: live, as they are found, the
// person's turns, the session's own work while they are away, a loop's or
// a scheduled task's turn, and a turn a message woke (wake) alike. As
// many go as one request takes (tellCount, tellBytes as sent) and as fit
// the room the conversation has left; the rest wait for the requests after
// it, and the last one told says how many. They wait on until the
// request's notes are in the session's file (afterStored), and the first
// told of a machine the person does not trust starts the inbox hold.
// Nothing is told while a model of the session's is hosted.
func (c *chat) beforeRequest(_ context.Context, info agent.RequestInfo) ([]agent.Part, error) {
	c.look()
	c.mu.Lock()
	defer c.mu.Unlock()
	who := c.hosted()
	if who != "" {
		c.dropCopies()
		c.warnSummary(who)
	}
	if len(c.waiting) == 0 && c.more == 0 {
		return nil, nil
	}
	if who != "" {
		if c.heldFor != who {
			c.heldFor = who
			c.notice(agent.LevelInfo, fmt.Sprintf("Messages from your other machines are not told to the model of this session: %s is hosted, not on your own machine or network, and they stay off it unless the option inboxToHostedModels says otherwise. /inbox lists them.", who))
		}
		return nil, nil
	}
	c.heldFor = ""
	texts := c.s.Texts
	if texts == nil {
		texts = prompt.Builtin()
	}
	room := c.room()
	if info.Point > 0 && info.Used > 0 {
		room = max(info.Point-info.Used, 0)
	}
	var parts []agent.Part
	var news []prompt.InboxNews
	size, tokens, gone := 0, 0, false
	for _, id := range c.waiting {
		if len(parts) == tellCount {
			break
		}
		n, text, ok := c.news(texts, id)
		if !ok {
			gone = true
			continue
		}
		cost := prompt.EstimateTokens(text)
		if len(parts) > 0 && size+len(text) > tellBytes || room >= 0 && tokens+cost > room {
			break
		}
		size, tokens = size+len(text), tokens+cost
		news = append(news, n)
		parts = append(parts, agent.Part{Source: partSource, Text: text})
	}
	if gone {
		c.waiting = slices.DeleteFunc(c.waiting, func(id string) bool { _, err := c.box.find(id); return err != nil })
		c.keepWaiting()
	}
	if len(parts) > 0 {
		if left := len(c.waiting) - len(parts) + c.more; left > 0 {
			last := &news[len(news)-1]
			last.More = left
			parts[len(parts)-1].Text = texts.InboxMessage(*last)
		}
	}
	return parts, nil
}

// wakeSource is the source of the line a turn a message starts goes with,
// and wakeTrigger what that turn is the news of (agent.Prompt.Trigger). A
// trigger nothing of mem's was kept for leaves the turn no todo to change
// (memjoin's wakes.go, item 436), until the person types.
const (
	wakeSource  = "inbox-wake"
	wakeTrigger = "inbox"
)

// How often messages may wake a session (spec/DECISIONS.md item 471):
//
//   - wakeGap: once in three minutes at most, whoever sent them. A woken
//     turn on the person's own model takes about that long to read what
//     came and answer, and nothing waits on the gap: what comes meanwhile
//     is told before the next request of any turn that runs, and the next
//     wake tells the rest together. Ten messages in a minute wake one turn
//     at once and one more three minutes on, not ten.
//   - wakesBySender in senderWindow: six times in any hour for one
//     machine. One that reports every ten minutes is heard as it reports;
//     one sending in a loop costs six turns an hour, not twenty, and its
//     messages wait for a turn that runs anyway (the person's, or one
//     another machine woke). The person is told when one has spent them.
const (
	wakeGap       = 3 * time.Minute
	wakesBySender = 6
	senderWindow  = time.Hour
)

// wake starts a turn of its own for messages that wait, in an idle
// session whose models are the person's own: a turn whose line says that
// nobody typed it, and before whose first request the messages are told
// (beforeRequest), at most once in wakeGap, and for each machine at most
// wakesBySender times in senderWindow. A session at work tells them before
// its next request instead; one on a hosted model shows the person that
// they came, and nothing more.
func (c *chat) wake() {
	c.mu.Lock()
	now := c.now()
	var newest time.Time
	var senders []string
	for _, id := range c.waiting {
		at := c.found[id]
		if !at.After(c.wokeFor) {
			continue
		}
		_, from, _ := c.box.named(id)
		if !c.mayWake(from, now) {
			continue
		}
		if !slices.Contains(senders, from) {
			senders = append(senders, from)
		}
		if at.After(newest) {
			newest = at
		}
	}
	if len(senders) == 0 || !c.lastWake.IsZero() && now.Sub(c.lastWake) < wakeGap || c.hosted() != "" {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	if c.busy() {
		return // (the turn that runs tells them before its next request)
	}
	texts := c.s.Texts
	if texts == nil {
		texts = prompt.Builtin()
	}
	if err := c.tell(agent.Note{Text: texts.InboxWake(), Source: wakeSource, Trigger: wakeTrigger, Wake: true}); err != nil {
		return
	}
	c.mu.Lock()
	c.wokeFor, c.lastWake = newest, now
	for _, from := range senders {
		c.wakes[from] = append(c.wakes[from], now)
	}
	c.keepWakes()
	c.mu.Unlock()
}

// wakesFile is the file, in the session's own folder, that holds when
// messages woke the session in the last senderWindow, and whose they were,
// a line each: a restart of the program (an update, /restart) gives no
// machine its wakes back, nor ends the gap early.
const wakesFile = "inbox-wakes"

// keepWakes writes the wakes of the last senderWindow to the session's
// wakesFile, whole or not at all. It is called with mu held. A file that
// cannot be written costs only a restart's memory of them.
func (c *chat) keepWakes() {
	if c.s.Dirs.Session == "" {
		return
	}
	path := filepath.Join(c.s.Dirs.Session, wakesFile)
	var b strings.Builder
	for _, from := range slices.Sorted(maps.Keys(c.wakes)) {
		for _, at := range c.wakes[from] {
			fmt.Fprintf(&b, "%d %s\n", at.UnixNano(), from)
		}
	}
	if b.Len() == 0 {
		os.Remove(path)
		return
	}
	if err := os.MkdirAll(c.s.Dirs.Session, 0o700); err != nil {
		return
	}
	_ = config.WriteFileAtomic(path, []byte(b.String()), 0o600)
}

// rememberWakes takes up the wakes the session's wakesFile keeps, those of
// the last senderWindow, and the last of them as the last wake.
func (c *chat) rememberWakes() {
	if c.s.Dirs.Session == "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(c.s.Dirs.Session, wakesFile))
	if err != nil {
		return
	}
	now := c.now()
	for _, line := range strings.Split(string(data), "\n") {
		ns, from, ok := strings.Cut(line, " ")
		n, err := strconv.ParseInt(ns, 10, 64)
		if !ok || err != nil || !nameRule.MatchString(from) {
			continue
		}
		at := time.Unix(0, n)
		if at.After(now) || !now.Before(at.Add(senderWindow)) {
			continue
		}
		c.wakes[from] = append(c.wakes[from], at)
		if at.After(c.lastWake) {
			c.lastWake = at
		}
	}
}

// mayWake reports whether the machine from may wake the session at now:
// it has woken it fewer than wakesBySender times in the senderWindow
// before. The first time it may not, the person is told. The caller holds
// c.mu.
func (c *chat) mayWake(from string, now time.Time) bool {
	recent := slices.DeleteFunc(c.wakes[from], func(at time.Time) bool { return !now.Before(at.Add(senderWindow)) })
	c.wakes[from] = recent
	if len(recent) < wakesBySender {
		delete(c.spent, from)
		return true
	}
	if !c.spent[from] {
		c.spent[from] = true
		c.notice(agent.LevelInfo, fmt.Sprintf("Messages from %s no longer wake this session for a while: it woke it %d times in the last hour, the most one machine may. They are told with the next turn that runs, and wake it again from %s.",
			from, wakesBySender, recent[0].Add(senderWindow).Format("15:04")))
	}
	return false
}

// busy reports whether the session has a turn at work, or waiting.
func (c *chat) busy() bool {
	if c.f.busy != nil {
		return c.f.busy()
	}
	if c.s.Agent == nil {
		return true
	}
	a := c.s.Agent()
	return a == nil || a.State().Busy
}

// tell hands the agent a note.
func (c *chat) tell(n agent.Note) error {
	if c.f.tell != nil {
		return c.f.tell(n)
	}
	if c.s.Agent == nil {
		return agent.ErrClosed
	}
	a := c.s.Agent()
	if a == nil {
		return agent.ErrClosed
	}
	return a.Tell(n)
}

// turnEnded looks again as a turn ends, and wakes the session for a
// message that came while the turn ran and was not told before it ended,
// rather than at the next look.
func (c *chat) turnEnded(context.Context, agent.TurnResult) {
	// A call whose result never came sends no more, and what was set
	// aside is let go.
	c.mu.Lock()
	clear(c.sending)
	if c.letAsideGo() {
		c.keepWaiting()
	}
	c.mu.Unlock()
	go func() {
		c.look()
		c.wake()
	}()
}

// holds says why every change of the session's asks the person now: the
// inbox hold (Contribution.Holds), or "".
func (c *chat) holds() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	from := c.holding()
	if len(from) == 0 {
		return ""
	}
	return "A message from another machine (" + strings.Join(from, ", ") + ") is in this conversation. Until a prompt is typed here, every call that may change something asks first, whatever the permission mode (the inbox hold)."
}

// holding are the machines whose messages hold the session now: told, not
// typed after, and not trusted. The caller holds c.mu, or is the session's
// start.
func (c *chat) holding() []string {
	return c.untrusted(slices.Collect(maps.Keys(c.toldFrom)))
}

// untrusted are the machines among names that the person does not trust,
// sorted.
func (c *chat) untrusted(names []string) []string {
	names = slices.DeleteFunc(names, c.box.IsTrusted)
	slices.Sort(names)
	return names
}

// markPrefix begins each line of the inbox hold's marks; the rest is a
// machine's name.
const markPrefix = "inbox hold: a message from "

// holdMark is the mark that work begun now carries (Contribution.HoldMark):
// the machines whose messages were told and not typed after, trusted or not.
func (c *chat) holdMark() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var lines []string
	for from := range c.toldFrom {
		lines = append(lines, markPrefix+from)
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// holdsWork says why work with mark is held now, or "" when the person
// trusts every machine it names (Contribution.HoldsWork). A line that names
// none was left by a gnosh before item 508, in words that could leave a
// machine out: no trust lifts it.
func (c *chat) holdsWork(mark string) string {
	var names []string
	known := true
	for _, line := range strings.Split(mark, "\n") {
		name, named := strings.CutPrefix(line, markPrefix)
		known = known && named
		names = append(names, name)
	}
	by := ""
	if known {
		if names = c.untrusted(names); len(names) == 0 {
			return ""
		}
		by = " (" + strings.Join(names, ", ") + ")"
	}
	return "This work may go back to a message from another machine" + by + ". Until it ends, every call of it that may change something asks first, whatever is typed meanwhile and whatever the permission mode (the inbox hold)."
}

// untilYouType is what the person is told of the inbox hold as it begins.
const untilYouType = "Until you type, every change asks you first, whatever the permission mode; where nobody can answer, it is refused."

// hold notes that a message from from, found at found, was told, and starts
// the inbox hold, or keeps it on, when the person does not trust from. The
// caller holds c.mu.
func (c *chat) hold(from string, found time.Time) {
	if last, on := c.toldFrom[from]; !on || found.After(last) {
		c.toldFrom[from] = found
	}
	if slices.Contains(c.held, from) || c.box.IsTrusted(from) {
		return
	}
	if len(c.held) == 0 {
		c.notice(agent.LevelWarning, fmt.Sprintf("Inbox hold: a message from %s came, and the model was told it. %s Reading in the session's folders runs as before; a read elsewhere, or of a credential's file, asks too. If %s is a machine of yours that should act here unasked, run gnosh inbox trust %s in a terminal of your own.", from, untilYouType, from, from))
	}
	c.held = append(slices.Clone(c.held), from)
	slices.Sort(c.held)
	c.status()
}

// weigh tells the person of the inbox hold as their trust changes it
// (spec/DECISIONS.md item 508): given to the machines that hold the
// session, it ends the hold, and taken away, it holds the session for what
// that machine said since they last typed. The calls themselves are weighed
// as they are made (holding), and a restart finds the same (remember).
func (c *chat) weigh() {
	c.mu.Lock()
	was, now := c.held, c.holding()
	if slices.Equal(was, now) {
		c.mu.Unlock()
		return
	}
	c.held = now
	c.status()
	c.mu.Unlock()
	switch {
	case len(now) == 0:
		c.holdOver("you trust " + strings.Join(was, " and ") + " now")
	case len(was) == 0:
		c.notice(agent.LevelWarning, "Inbox hold: you no longer trust "+strings.Join(now, " and ")+", and the model was told a message from there. "+untilYouType)
	}
}

// typedPrompt takes a prompt the person typed at at, which ends the inbox
// hold for every machine whose messages all came before, and reports
// whether that ended the hold the person was told of. The caller holds
// c.mu, or is the session's start.
func (c *chat) typedPrompt(at time.Time) (ended bool) {
	maps.DeleteFunc(c.toldFrom, func(_ string, found time.Time) bool { return at.After(found) })
	left := slices.DeleteFunc(slices.Clone(c.held), func(from string) bool { _, on := c.toldFrom[from]; return !on })
	if len(left) == len(c.held) {
		return false
	}
	c.held = left
	c.status()
	return len(left) == 0
}

// holdOver tells the person that the inbox hold is over, and why, with
// what happened under it (Session.HoldAccount). It is called with c.mu let
// go: the account is the program's to give.
func (c *chat) holdOver(why string) {
	text := "The inbox hold is over: " + why + ". Changes run as your permission mode lets them again."
	if c.s.HoldAccount != nil {
		if account := c.s.HoldAccount(); account != "" {
			text += " " + account
		}
	}
	c.notice(agent.LevelInfo, text)
}

// status puts the inbox hold on the status line, or takes it off. The
// caller holds c.mu, or is the session's start.
func (c *chat) status() {
	if c.s.Status == nil {
		return
	}
	if len(c.held) > 0 {
		c.s.Status(partSource, "inbox hold ("+strings.Join(c.held, ", ")+"): changes ask until you type")
	} else {
		c.s.Status(partSource, "")
	}
}

// hosted names a model of this session's that is not on the person's own
// machine or network: its model, a fallback model, or the small model that
// reads the conversation for gnosh's side requests; "" when every one is
// local, or the person's own option inboxToHostedModels lets hosted models
// be told. What the person's machines say to each other stays on their
// machines unless they say otherwise (Jae's rule: his private material
// never reaches hosted models). A model not known yet counts as hosted.
func (c *chat) hosted() string {
	if c.f.hostedModel != nil {
		return c.f.hostedModel()
	}
	var model *agent.Model
	if c.s.Agent != nil {
		if a := c.s.Agent(); a != nil {
			m := a.Model()
			model = &m
		}
	}
	return hostedIn(c.s.Config, model)
}

// hostedIn is hosted for the configuration cfg and the session's model,
// nil when it is not known yet.
func hostedIn(cfg *config.Config, model *agent.Model) string {
	if cfg != nil && cfg.Options.InboxToHostedModels.V {
		return ""
	}
	return app.HostedModel(cfg, model)
}

// room is how many tokens the conversation has left before room is made
// for it, as the last count found, or -1 when it was not counted yet.
func (c *chat) room() int {
	if c.f.roomLeft != nil {
		return c.f.roomLeft()
	}
	if c.s.Agent == nil {
		return -1
	}
	a := c.s.Agent()
	if a == nil {
		return -1
	}
	cs := a.Context()
	if cs.Point <= 0 || cs.Used <= 0 {
		return -1
	}
	return cs.Room()
}

// news is the message id as the model is told it, read from its file now:
// whole, or, when its block would pass inlineMax, its start and the path of
// its file. It is false for a message that is no longer there.
func (c *chat) news(texts *prompt.Set, id string) (prompt.InboxNews, string, bool) {
	e, err := c.box.find(id)
	if err != nil {
		return prompt.InboxNews{}, "", false
	}
	m, err := readEntry(e)
	if err != nil {
		return prompt.InboxNews{}, "", false
	}
	n := prompt.InboxNews{ID: m.ID, From: m.From, At: m.At, Text: m.Text}
	text := texts.InboxMessage(n)
	if len(text) > inlineMax {
		n.File, n.Bytes = c.copyOf(m), len(m.Text)
	}
	// The start is cut shorter while its block, escapes and all, is still
	// too long: a kilobyte of & is five as it is sent.
	for start := startBytes; len(text) > inlineMax && start >= 16; start /= 2 {
		n.Text = clipBytes(m.Text, start)
		text = texts.InboxMessage(n)
	}
	return n, text, true
}

// copiesDir is the folder, in the session's own, of the long messages'
// whole texts the model may Read: the inbox's own folder is closed to it.
const copiesDir = "inbox"

// copyOf writes the whole of a long message where the model can Read it,
// a file of its own in the session's folder, as the very block it is told
// in (prompt.InboxCopy), so that a hosted model has its words withheld
// from a Read of it too, and returns that file: "" when the session has no
// folder, or the file could not be written. (A link put where the file
// goes is replaced, not written through.)
func (c *chat) copyOf(m Message) string {
	if c.s.Dirs.Session == "" {
		return ""
	}
	dir := filepath.Join(c.s.Dirs.Session, copiesDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return ""
	}
	path := filepath.Join(dir, m.ID+".txt")
	text := prompt.InboxCopy(prompt.InboxNews{ID: m.ID, From: m.From, At: m.At, Text: m.Text})
	if err := config.WriteFileAtomic(path, []byte(text), 0o600); err != nil {
		return ""
	}
	return path
}

// warnSummary tells the person, once, when the model of a session that told
// messages from their other machines is now hosted, and the conversation
// holds a summary: the blocks of the messages are withheld from it (app's
// withholdInbox), but the summary is the model's own writing, and may say
// what they said.
func (c *chat) warnSummary(who string) {
	if c.summaryWarned || len(c.told) == 0 || c.s.Transcript == nil {
		return
	}
	for _, e := range c.s.Transcript.Entries() {
		if e.Type == transcript.TypeSummary {
			c.summaryWarned = true
			c.notice(agent.LevelWarning, fmt.Sprintf("Messages from your other machines were told to this session's model before, and %s is hosted: their blocks are withheld from it, but a summary of the conversation, which goes along, may say what they said.", who))
			return
		}
	}
}

// dropCopies takes the long messages' copies out of the session's folder,
// for a session whose model is hosted: what it is not told, it does not
// find there either.
func (c *chat) dropCopies() {
	if c.s.Dirs.Session != "" {
		_ = os.RemoveAll(filepath.Join(c.s.Dirs.Session, copiesDir))
	}
}

// toldRule finds the messages a stored note tells, by the id of each
// block. A message's own words cannot hold a block's start: its < is
// written as an entity.
var toldRule = regexp.MustCompile(`<inbox-message-[0-9a-f]{8} id="([0-9]{20}-[a-z0-9][a-z0-9-]{0,31}-[0-9a-f]{8})"`)

// afterStored is told of every entry the session stores. A prompt the
// person typed that is put in line is marked with when it was: it is told
// only what was found before (promptLines). A note of the inbox's is in
// the file now: the messages it tells are told, and move from new to read.
func (c *chat) afterStored(_ context.Context, e agent.Entry, _ []transcript.Entry) {
	switch e.Kind {
	case agent.EntryAssistant:
		c.sendingIn(e.Message)
		return
	case agent.EntryResult:
		c.sent(e.ToolUseID, core.TextOf(e.Result.Content))
		return
	}
	if e.Kind == agent.EntryQueued && !e.Hidden && e.Source == "" && e.ID != "" {
		at := e.Time
		if at.IsZero() {
			at = c.now()
		}
		c.mu.Lock()
		if len(c.queued) < maxWaiting {
			c.queued[e.ID] = at
		}
		c.mu.Unlock()
		return
	}
	if e.Kind != agent.EntryNote || e.Source != partSource {
		return
	}
	var told []string
	for _, b := range e.Blocks {
		for _, m := range toldRule.FindAllStringSubmatch(b.Text, -1) {
			told = append(told, m[1])
		}
	}
	if len(told) == 0 {
		return
	}
	c.mu.Lock()
	c.waiting = slices.DeleteFunc(c.waiting, func(id string) bool { return slices.Contains(told, id) })
	for _, id := range told {
		c.told[id] = true
		// A message of a machine the person does not trust starts the
		// inbox hold, from when it was found (as the note is stored, now,
		// for one found before the program started).
		if _, from, _ := c.box.named(id); from != "" {
			found, ok := c.found[id]
			if !ok {
				found = c.now()
			}
			c.hold(from, found)
		}
		delete(c.found, id)
	}
	c.more = 0
	c.keepWaiting()
	c.mu.Unlock()
	for _, id := range told {
		if err := c.box.Told(id); err != nil {
			c.notice(agent.LevelWarning, "A message from another machine was told to the model, and could not be marked as told in the inbox: "+oneLine(err.Error(), 300))
		}
	}
}

// slash is /inbox: the messages in the inbox.
func (c *chat) slash(_ context.Context, sc *app.SlashContext) error {
	text, err := Listing(c.box, 10, true)
	if err != nil {
		return err
	}
	sc.Say("%s", strings.TrimRight(text, "\n"))
	return nil
}
