package inbox

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/config"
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
// with the next prompt the person types, and /inbox. A sub-agent is told
// nothing (the session that started it is), nor is a run nobody attends.
func (f *feature) session(_ context.Context, s *app.Session) (*app.Contribution, error) {
	if s.SubAgent || !s.Interactive || s.Dirs.State == "" {
		return &app.Contribution{}, nil
	}
	c := &chat{f: f, s: s, box: f.box(s.Dirs.State), stop: make(chan struct{}), seen: map[string]bool{}, told: map[string]bool{}, found: map[string]time.Time{}, queued: map[string]time.Time{}}
	c.box.Now = s.Now
	c.since = c.now()
	c.remember()
	return &app.Contribution{
		PromptLines: []func(context.Context, agent.LineInfo) ([]agent.Part, error){c.promptLines},
		AfterStored: c.afterStored,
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
	// line, by its id: such a prompt goes out later, and is told only what
	// was found before it was typed.
	found, queued map[string]time.Time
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
	if c.s.Transcript != nil {
		for _, e := range c.s.Transcript.Entries() {
			// Only the inbox's own notes: a reply of the model's, or any
			// other entry, that quotes a block's start tells nothing.
			if !inboxNote(e) {
				continue
			}
			for _, m := range toldRule.FindAllStringSubmatch(e.Message.Text(), -1) {
				c.told[m[1]] = true
				c.seen[m[1]] = true
			}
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
	if e.Type != transcript.TypeUser || e.Source != transcript.SourceNotice {
		return false
	}
	var f struct {
		Source string `json:"src"`
	}
	raw, ok := e.Extra["loop"]
	return ok && json.Unmarshal(raw, &f) == nil && f.Source == partSource
}

// waitingPath is the session's waitingFile, or "" when the session has no
// folder of its own.
func (c *chat) waitingPath() string {
	if c.s.Dirs.Session == "" {
		return ""
	}
	return filepath.Join(c.s.Dirs.Session, waitingFile)
}

// keepWaiting writes the names that wait to the session's waitingFile, in
// a file of its own renamed into place. It is called with mu held. A file
// that cannot be written costs only a restart's memory of them.
func (c *chat) keepWaiting() {
	path := c.waitingPath()
	if path == "" {
		return
	}
	if len(c.waiting) == 0 {
		os.Remove(path)
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(c.waiting, "\n")+"\n"), 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
	}
}

// ready begins the look at the inbox.
func (c *chat) ready(*agent.Agent) {
	every := c.f.o.Look
	if every <= 0 {
		every = lookEvery
	}
	c.look()
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-c.stop:
				return
			case <-t.C:
				c.look()
			}
		}
	}()
}

// close ends the look.
func (c *chat) close(context.Context) { c.once.Do(func() { close(c.stop) }) }

// look finds the messages this session has not seen: every one no session
// was told, and every one that came since it began to look. Each waits to
// be told with the person's next prompt, and the person is shown a line of
// it as it is found. A message is seen once it is read, or found to be no
// message: one that moved or went while it was looked at is looked for
// again.
func (c *chat) look() {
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
	found := false
	for _, e := range all {
		if e.id == "" || c.seen[e.id] || e.told && e.at.Before(c.since) {
			continue
		}
		m, err := readEntry(e)
		if !seenAfter(err) {
			continue // looked at again next time
		}
		c.seen[e.id] = true
		if err != nil {
			continue // no message: it is looked at no more
		}
		if len(c.waiting) >= maxWaiting {
			c.more++
			continue
		}
		c.waiting = append(c.waiting, e.id)
		c.found[e.id] = c.now()
		found = true
		c.notice(agent.LevelInfo, fmt.Sprintf("A message from %s came to this machine's inbox: “%s” The model is told it with your next prompt, as a message from %s and not your words. /inbox lists them.",
			m.From, oneLine(m.Text, 160), m.From))
	}
	if found {
		c.keepWaiting()
	}
}

// notice puts a line in front of the person.
func (c *chat) notice(level agent.Level, text string) {
	if c.s.Notice != nil {
		c.s.Notice(level, partSource, text)
	}
}

// promptLines tells the model the messages that wait, ahead of a prompt
// the person typed, and with no other: not with a prompt gnosh sends for
// itself (the session's own work while they are away, a scheduled task, a
// background command's news), and never in the middle of a turn. So a
// message never reads as the newest words of a turn nobody watches, and
// what another machine says reaches the model only beside the person's
// own words. As many go as one prompt takes (tellCount, tellBytes as
// sent) and as fit the room the conversation has left; the rest wait for
// the prompts after it, and the last one told says how many. They wait on
// until the prompt's notes are in the session's file (afterStored).
func (c *chat) promptLines(_ context.Context, info agent.LineInfo) ([]agent.Part, error) {
	if info.Prompt.Hidden || info.Prompt.Source != "" {
		return nil, nil
	}
	c.look()
	c.mu.Lock()
	defer c.mu.Unlock()
	// A prompt put in line while a turn ran goes out later: it is told
	// what was found before it was typed, and what came after waits for
	// the next.
	typed, inLine := c.queued[info.ID]
	delete(c.queued, info.ID)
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
	var parts []agent.Part
	var news []prompt.InboxNews
	size, tokens, gone := 0, 0, false
	for _, id := range c.waiting {
		if len(parts) == tellCount {
			break
		}
		if inLine && c.found[id].After(typed) {
			break // (the rest were found later still)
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
		parts = append(parts, agent.Part{Source: partSource, Text: text, Before: true})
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
	if model == nil {
		return "the session's model, not known yet,"
	}
	if !model.Local {
		return "the session's model, " + oneLine(model.Info.ID, 80) + ","
	}
	if cfg == nil {
		return "the session's configuration, not known,"
	}
	for _, ref := range cfg.Fallback.V {
		if !cfg.ProviderLocal(ref.Provider) {
			return "the fallback model " + oneLine(ref.String(), 80) + ","
		}
	}
	if ref := cfg.Small.Model.V; ref.ID != "" && !cfg.ProviderLocal(ref.Provider) {
		return "the small model, " + oneLine(ref.String(), 80) + ","
	}
	return ""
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

// copyOf writes the whole text of a long message where the model can Read
// it, a file of its own in the session's folder, and returns that file; ""
// when the session has no folder, or the file could not be written. (A
// link put where the file goes is replaced, not written through.)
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
	tmp, err := os.CreateTemp(dir, ".part-*")
	if err != nil {
		return ""
	}
	path := filepath.Join(dir, m.ID+".txt")
	_, werr := tmp.WriteString(m.Text)
	if cerr := tmp.Close(); werr != nil || cerr != nil || os.Rename(tmp.Name(), path) != nil {
		_ = os.Remove(tmp.Name())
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
