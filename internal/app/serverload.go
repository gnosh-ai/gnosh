package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// While the session waits for its model to start a reply, gnosh asks a
// model server that can say (core.LoadReporter: llama.cpp's /slots) what
// it is doing, every few seconds, and the person is shown it: the prompt
// being read, so many tokens of so many, the reply being written, none of
// which has come, or the other requests the server is busy with. A model
// server of one's own is often shared, and a long wait is then the
// server's, not the model's (box 1, 16 November: turns stopped after 11 to
// 13 minutes of waiting, with nothing said of why).

// ModeEvent tells the front end the permission mode changed from the
// session's side (a plan approved, EnterPlanMode, a "switch to
// acceptEdits" answer): the screen read it only as a turn ended, and showed
// plan mode while asking about an edit after the plan was approved (seen on
// the devbox's screen).
type ModeEvent struct {
	Mode string
}

// ServerLoadEvent tells the front end what the model server is doing while
// the session waits for a reply to start. Text "" says there is nothing
// more to show.
type ServerLoadEvent struct {
	Text string
}

// loadWatch is the watcher of the request the session waits on.
type loadWatch struct {
	mu   sync.Mutex
	stop chan struct{}
	// slot is the slot the looks took for the request that is out, or
	// that was out last: -1 for none (slotname.go).
	slot int
}

// How long a request waits before the server is first asked, and how
// often after.
var (
	loadFirst = 4 * time.Second
	loadEvery = 3 * time.Second
)

// loadMoment starts or stops the watch as the main session's events go
// by: a request to the model starts it, and the first piece of the reply,
// a retry or the turn's end stops it.
func (l *live) loadMoment(ev any) {
	if e, ok := ev.(agent.Event); ok {
		if m := e.EventMeta(); m != nil && m.Agent != "" {
			return // a sub-agent's
		}
	}
	switch e := ev.(type) {
	case *agent.RequestEvent:
		if e.Purpose == "main" {
			l.watchLoad(e)
		}
	case *agent.TextEvent, *agent.ThinkingEvent, *agent.ToolCallEvent, *agent.ReplyEvent, *agent.RetryEvent, *agent.TurnEndEvent:
		l.stopLoad()
	}
}

// watchLoad asks the server of the request what it is doing, until the
// watch is stopped, and tells the front end when that changes.
func (l *live) watchLoad(ev *agent.RequestEvent) {
	l.stopLoad()
	pu := l.providerUsed(ev.Provider)
	if pu == nil {
		return
	}
	lr, ok := pu.prov.(core.LoadReporter)
	if !ok {
		return
	}
	stop := make(chan struct{})
	l.load.mu.Lock()
	l.load.stop, l.load.slot = stop, -1
	l.load.mu.Unlock()
	model, estimate := ev.Model, ev.Estimate
	go func() {
		shown := ""
		seen := loadSeen{slot: -1}
		wait := loadFirst
		for {
			select {
			case <-stop:
				return
			case <-l.ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = loadEvery
			ctx, cancel := context.WithTimeout(l.ctx, 3*time.Second)
			load, err := lr.Load(ctx, model)
			cancel()
			if err != nil {
				return // a server that keeps its slots to itself
			}
			seen.now = time.Now()
			text := loadTextSeen(load, estimate, &seen)
			select {
			case <-stop:
				return
			default:
			}
			l.load.mu.Lock()
			if l.load.stop == stop {
				l.load.slot = seen.slot
			}
			l.load.mu.Unlock()
			if text != shown {
				shown = text
				l.deliver(&ServerLoadEvent{Text: text})
			}
		}
	}()
}

// stopLoad stops the watch, if one runs.
func (l *live) stopLoad() {
	l.load.mu.Lock()
	defer l.load.mu.Unlock()
	if l.load.stop != nil {
		close(l.load.stop)
		l.load.stop = nil
	}
}

// loadSeen is what the watcher of one request keeps from look to look: the
// slot it took for this request's own, -1 for none, and how far that slot
// had read.
type loadSeen struct {
	slot, read int
	// judged says the slot was looked at since it was taken, and anew what
	// that look found: a server that had the conversation in memory no
	// more (readsAnew). It is said of the whole reading, as it was found
	// at the first look, since every look after finds less left to read.
	judged, anew bool
	// now is when the look at hand is taken (the watcher sets it; zero for
	// a look that is not timed), since when the slot was first seen
	// reading this request's prompt, and from how far it had read then:
	// the reading's speed, and so the time it has left, is told from them.
	now, since time.Time
	from       int
}

// readWatched is how long a reading is watched before its time left is
// said: the first looks tell no speed.
const readWatched = 5 * time.Second

// loadTextSeen says what the server is doing, for a request of about estimate
// tokens, and keeps in seen what the watcher's next look goes by. The server
// does not say whose a request is, so this request's is taken to be the slot
// reading a prompt about that long. A server that counts a prompt only as far
// as it has read it gives no such slot until the reading is nearly done;
// there, with a slot standing idle, so that this request waits for none, the
// one slot still reading a prompt not yet past this one's length is taken for
// it. (A Mac Studio, 26 November: nine minutes of reading this request's own
// prompt were shown as "the server is also answering 1 other request".)
//
// A slot taken for this request's own at an earlier look is still its own
// while it is busy, has not begun a reply and has read no less than it had.
// A server that reads a prompt chunk by chunk counts the prompt up to the
// end of the chunk it is in, and for the moment between two chunks its two
// counts are the same: a look in that moment saw a slot that reads nothing,
// and said "the server is also answering 1 other request" for three
// seconds of every chunk of the request's own prompt (AI box 1, 8 December
// 2026, 159K tokens read again after a restart; Jae, of that screen: "ssh
// ai seems stuck"). One look cannot tell that moment from a short prompt
// of somebody else's read in full, so the first look that falls into it
// still says so.
//
// A slot writing a reply is this request's when the prompt it read is
// about this one's length (promptOf): the reply has not come, and the line
// says how much of it is written.
func loadTextSeen(load core.ServerLoad, estimate int, seen *loadSeen) string {
	busy, mine, reader, readers := 0, -1, -1, 0
	for i, s := range load.Slots {
		if !s.Busy {
			continue
		}
		busy++
		if mine < 0 && estimate > 0 && s.Prompt > 0 && near(promptOf(s), estimate) {
			mine = i
		}
		if estimate > 0 && s.Written == 0 && s.Read < s.Prompt && s.Prompt <= estimate+slack(estimate) {
			reader, readers = i, readers+1
		}
	}
	if mine < 0 && readers == 1 && busy < len(load.Slots) {
		mine = reader
	}
	if mine < 0 && seen.slot >= 0 && seen.slot < len(load.Slots) {
		if s := load.Slots[seen.slot]; s.Busy && s.Written == 0 && s.Read >= seen.read && s.Prompt <= estimate+slack(estimate) {
			mine = seen.slot
		}
	}
	if mine != seen.slot {
		// Another slot, or none: the reading is timed anew.
		seen.since, seen.judged = time.Time{}, false
	}
	seen.slot = mine
	if mine >= 0 {
		seen.read = load.Slots[mine].Read
		if seen.since.IsZero() && !seen.now.IsZero() {
			seen.since, seen.from = seen.now, seen.read
		}
	}
	beside := ""
	if others := busy - 1; others > 0 {
		beside = ", beside " + countWords(others, "other request", "other requests")
	}
	switch {
	case mine >= 0 && load.Slots[mine].Written > 0:
		// The prompt is read and the reply is being written, and nothing
		// of it has come: the Mac Studio's DeepSeek, 29 December 2026,
		// wrote for minutes under "reading the prompt: 143.9k of 144.9k
		// tokens", the tokens it wrote counted in with the prompt's (Jae:
		// "why is this one hung on 'reading the prompt: 143.9k of 144.9k
		// token' for minutes?"). What gnosh knows is that none has come,
		// not why.
		n := load.Slots[mine].Written
		written := kTokens(n) + " tokens"
		if n == 1 {
			written = "1 token"
		}
		return "writing its reply: " + written + " so far, none received yet" + beside
	case mine >= 0:
		s := load.Slots[mine]
		// The server's count of the prompt, unless it has not counted as
		// far as the session's estimate yet.
		of := kTokens(s.Prompt)
		if estimate > s.Prompt {
			of = "about " + kTokens(estimate)
		}
		if !seen.judged {
			seen.judged, seen.anew = true, readsAnew(s, estimate)
		}
		// A prompt is its conversation and the few words that are new,
		// and a server that kept the conversation reads the few words.
		// One that reads the conversation is said to: "reading the
		// prompt: 56.6k of about 97.6k tokens, about 3 min left" told the
		// person who had typed four words nothing of why (Jae, 9 December
		// 2026: "it takes a long while to answer a simple question. what
		// is wrong with gnosh").
		what := "reading the prompt"
		if seen.anew {
			what = "reading the conversation, which the model server did not have in memory"
		}
		text := what + ": " + kTokens(s.Read) + " of " + of + " tokens"
		if !seen.since.IsZero() {
			// How long the rest takes at the speed watched so far: a
			// reading of minutes is no session standing idle, and the
			// person is told when it ends (Jae, 8 December 2026, of a
			// session that read 200K tokens anew: "it seems to take
			// forever to respond").
			if left := timeLeft(seen.now.Sub(seen.since), s.Read-seen.from, max(s.Prompt, estimate)-s.Read); left != "" {
				text += ", about " + left + " left"
			}
		}
		return text + beside
	case busy == 0:
		return ""
	case busy == len(load.Slots) && busy == 1:
		return "the server is busy with another request; yours waits"
	case busy == len(load.Slots):
		return fmt.Sprintf("the server's %d slots are all busy with other requests; yours waits", busy)
	}
	return "the server is also answering " + countWords(busy, "other request", "other requests")
}

// promptOf is how long the prompt of a slot's request is. Once its reply
// is begun the server has read all of it, and a server that counts the
// reply's tokens in with the prompt's (llama.cpp's builds of late 2026)
// says so in Read alone.
func promptOf(s core.SlotLoad) int {
	if s.Written > 0 {
		return s.Read
	}
	return s.Prompt
}

// readsAnew reports whether a slot that reads a prompt of about estimate
// tokens reads the conversation itself, and not only what is new in it:
// the server had less than half of the prompt in memory, and has a
// conversation's worth (rereadLeast) still to read. It is so after the
// server was started again or gave the conversation's slot to another, and
// for a long conversation it is asked for the first time.
func readsAnew(s core.SlotLoad, estimate int) bool {
	whole := max(s.Prompt, estimate)
	return s.Read < whole/2 && whole-s.Read >= rereadLeast
}

// timeLeft says how long a reading has left, shortly ("40 s", "6 min"),
// from how much of it was read in the time it was watched and how much is
// left; "" until it has been watched for readWatched and has moved.
func timeLeft(watched time.Duration, read, rest int) string {
	if watched < readWatched || read <= 0 || rest <= 0 {
		return ""
	}
	left := time.Duration(float64(watched) * float64(rest) / float64(read))
	switch {
	case left < 45*time.Second:
		return strconv.Itoa(max(10, int(left.Round(10*time.Second)/time.Second))) + " s"
	case left < 90*time.Second:
		return "1 min"
	}
	return strconv.Itoa(int(left.Round(time.Minute)/time.Minute)) + " min"
}

// near reports whether a server's count of a prompt's tokens is the
// session's estimate of it, as near as the two are made alike (core.Near,
// which the loop's look after a slide goes by too).
func near(count, estimate int) bool { return core.Near(count, estimate) }

// slack is how far a server's count of a prompt's tokens may stand from
// the session's estimate of it and still be taken for it (core.Slack).
func slack(estimate int) int { return core.Slack(estimate) }

// kTokens writes a number of tokens shortly: 950, 8.1k, 12k.
func kTokens(n int) string {
	if n < 1000 {
		return strconv.Itoa(n)
	}
	s := strconv.FormatFloat(float64(n)/1000, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0") + "k"
}
