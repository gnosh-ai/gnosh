package inbox

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// lookEvery is how often a session looks at the inbox between requests.
const lookEvery = 2 * time.Second

// What one request is told at most: tellBytes of messages' text and
// tellCount messages, but always the oldest one waiting. The rest go with
// the requests after it.
const (
	tellBytes = 16 << 10
	tellCount = 8
)

// partSource is the source of what a session is told of the inbox.
const partSource = "inbox"

// session joins a session a person attends: the look at the inbox, the
// line for the person as a message comes, the messages told to the model
// before its next request, and /inbox. A sub-agent is told nothing (the
// session that started it is), nor is a run nobody attends.
func (f *feature) session(_ context.Context, s *app.Session) (*app.Contribution, error) {
	if s.SubAgent || !s.Interactive || s.Dirs.State == "" {
		return &app.Contribution{}, nil
	}
	c := &chat{f: f, s: s, box: f.box(s.Dirs.State), stop: make(chan struct{}), seen: map[string]bool{}}
	c.box.Now = s.Now
	c.since = c.now()
	return &app.Contribution{
		BeforeRequest: []func(context.Context, agent.RequestInfo) ([]agent.Part, error){c.beforeRequest},
		AfterStored:   c.afterStored,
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
	// session was told already is told here only when it came after.
	since time.Time

	mu sync.Mutex
	// seen are the messages this process has found, by their names, and
	// waiting the ones it found and has not told yet, oldest first.
	seen    map[string]bool
	waiting []Message
	// broken is the last reason the inbox could not be read, said to the
	// person once.
	broken string
}

func (c *chat) now() time.Time {
	if c.s.Now != nil {
		return c.s.Now()
	}
	return time.Now()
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

// look finds the messages this process has not seen: every one no session
// was told, and every one that came since it began to look. Each waits to
// be told before the next request, and the person is shown a line of it as
// it is found.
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
	for _, e := range all {
		if e.id == "" || c.seen[e.id] || e.told && e.at.Before(c.since) {
			continue
		}
		c.seen[e.id] = true
		m, err := readEntry(e)
		if err != nil {
			// Not a message's file, or gone: it is looked at no more.
			continue
		}
		c.waiting = append(c.waiting, m)
		c.notice(agent.LevelInfo, fmt.Sprintf("A message from %s came to this machine's inbox: “%s” The model is told it before its next reply, as a message from %s and not your words. /inbox lists them.",
			m.From, oneLine(m.Text, 160), m.From))
	}
}

// notice puts a line in front of the person.
func (c *chat) notice(level agent.Level, text string) {
	if c.s.Notice != nil {
		c.s.Notice(level, partSource, text)
	}
}

// beforeRequest is the moment before each request: the messages that wait
// are put in front of the model, as many as one request takes. They wait on
// until the request's notes are in the session's file (afterStored): a
// request the person stopped first stores none, and its messages go with
// the next one.
func (c *chat) beforeRequest(context.Context, agent.RequestInfo) ([]agent.Part, error) {
	c.look()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.waiting) == 0 {
		return nil, nil
	}
	texts := c.s.Texts
	if texts == nil {
		texts = prompt.Builtin()
	}
	var parts []agent.Part
	size := 0
	for i, m := range c.waiting {
		if i == tellCount || i > 0 && size+len(m.Text) > tellBytes {
			break
		}
		size += len(m.Text)
		parts = append(parts, agent.Part{Source: partSource, Text: texts.InboxMessage(prompt.InboxNews{ID: m.ID, From: m.From, At: m.At, Text: m.Text})})
	}
	return parts, nil
}

// toldRule finds the messages a stored note tells, by the id of each
// block. A message's own words cannot hold a block's start: its < is
// written as an entity.
var toldRule = regexp.MustCompile(`<inbox-message-[0-9a-f]{8} id="([0-9]{20}-[a-z0-9][a-z0-9-]{0,31}-[0-9a-f]{8})"`)

// afterStored is told of every entry the session stores. A note of the
// inbox's is in the file now: the messages it tells are told, and move
// from new to read.
func (c *chat) afterStored(_ context.Context, e agent.Entry, _ []transcript.Entry) {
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
	c.waiting = slices.DeleteFunc(c.waiting, func(m Message) bool { return slices.Contains(told, m.ID) })
	c.mu.Unlock()
	for _, id := range told {
		if err := c.box.Told(id); err != nil {
			c.notice(agent.LevelWarning, "A message from another machine was told to the model, and could not be marked as told in the inbox: "+oneLine(err.Error(), 300))
		}
	}
}

// slash is /inbox: the messages in the inbox.
func (c *chat) slash(_ context.Context, sc *app.SlashContext) error {
	text, err := Listing(c.box, 10)
	if err != nil {
		return err
	}
	sc.Say("%s", strings.TrimRight(text, "\n"))
	return nil
}
