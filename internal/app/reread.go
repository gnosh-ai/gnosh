package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is the reading a session does by itself when its model server
// has lost the conversation (Jae, 9 December 2026, of a session whose
// prompt of four words waited nearly nine minutes for its answer to begin:
// "it takes a long while to answer a simple question. what is wrong with
// gnosh").
//
// A model server on one's own machine keeps what it has read of a
// conversation in memory, and a prompt is answered soon because only its
// own words are new to the server. When the server is started again, that
// is gone, and the next prompt waits while the whole conversation is read
// anew: minutes, for a long one. A reboot does it, a server that holds one
// model at a time and was asked for another does it, and on the machine of
// that session the system's nightly update had done it, four times in
// three minutes. Nothing was wrong with the prompt; and the session had
// sat idle for thirteen hours in between.
//
// So a session that sits idle looks at its model server now and then
// (core.LoadReporter). When the server does not hold this conversation,
// nothing is being read or answered there, and a slot stands empty, the
// session reads its conversation to the server: a request beside its own
// (agent.SideRequest with Session and Yield) that asks for one word and
// keeps nothing. The wait is then the session's, while nobody waits.
//
// A server does not say whose conversation a slot holds, only how many
// tokens. So the session learns its place: at the first look after a
// request of its own, the slot whose count is closest to the
// conversation's is taken for the session's, and remembered by its number
// and its count. A slot that reads otherwise at a later look was given to
// another conversation, or the server was started again. Two long
// conversations on one server are told apart that way. Where the guess is
// wrong the server says so itself: its answer to the reading counts what
// it read anew, and a reading of next to nothing is news to nobody.
//
// The reading gives way at once: to a prompt the person sends, and to any
// other request that turns up on the server, another session's say, since
// a long reading in one slot holds up the others. A server works on for a
// moment at a request whose asker has gone, so a reading that was stopped
// waits until the server has let go of it, and the prompt it gave way to
// goes out after: that prompt then finds what was read so far, where one
// sent at once is given another slot and read from its first token.
//
// The wait is a quiet one. A llama.cpp server looks whether an asker has
// gone only when it has had nothing to say to anybody for a second, and an
// answer to "what do your slots hold?" is something said: a server asked
// that four times a second read a prompt to its end, three minutes after
// its asker had gone, and one asked every second and a half stopped within
// three seconds (llama.cpp build 11714, 10 December 2026). So the session
// says nothing for a second and a half, and then asks as seldom. And the
// wait is as long as the server takes: where it cannot be made to stop, it
// reads on to the end, which is no loss, since the prompt that waits would
// have had the same tokens read for itself; the person is shown how far the
// server has come.
//
// The reading never takes a slot that holds a conversation, and never
// names a model to a server that would have to load it, and put another
// out, to answer. After a reading of a conversation's worth the session
// rests an hour before the next, unless a turn of its own came between:
// two sessions whose server gives each the other's slot would else read
// turn and turn about all night.

const (
	// rereadLookEvery is how often a session that sits idle looks whether
	// its model server still holds its conversation (Options.RereadLook),
	// and rereadFirst how soon after it starts: the person who opened a
	// session again is about to prompt, and what the server has read by
	// then is not waited for.
	rereadLookEvery = 2 * time.Minute
	rereadFirst     = 20 * time.Second
	// rereadLeast is the shortest conversation, in tokens, that is read to
	// a server ahead of the person's next prompt: a shorter one is read in
	// less time than it takes to notice (Options.RereadLeast). Half of it
	// is the least a reading must have read anew to be said.
	rereadLeast = 20000
	// rereadMost is the longest one such reading may take.
	rereadMost = 90 * time.Minute
	// rereadRest is how long a session rests after a reading of a
	// conversation's worth before it reads by itself again.
	rereadRest = time.Hour
	// rereadAsk is how long one look at a server that sits idle may take.
	rereadAsk = 5 * time.Second
	// rereadWatch is the pause between two looks at the server while the
	// session reads to it, for a request of somebody else's, and
	// rereadAskBusy how long one such look may take: a server that reads
	// answers between two chunks of the prompt, and a chunk deep in a long
	// conversation takes many seconds.
	rereadWatch   = 3 * time.Second
	rereadAskBusy = 30 * time.Second
	// rereadLetGoPause is how long a reading that was stopped says nothing
	// to the server before it looks whether the server has let go of it,
	// and between two such looks (Options.RereadPause): more than the
	// second of silence after which a server looks for an asker that has
	// gone. rereadLetGoMost is how long it waits in all when it knows the
	// reading's slot, in which the server may have to read to the end, and
	// rereadLetGoBlind when it does not know the slot.
	rereadLetGoPause = 1500 * time.Millisecond
	rereadLetGoMost  = 10 * time.Minute
	rereadLetGoBlind = 15 * time.Second
)

// rereader is the session's looking at its model server, and the reading
// it does by itself. It is guarded by its lock.
type rereader struct {
	mu sync.Mutex
	// timer looks again while the session lives.
	timer *time.Timer
	// running says a reading is under way.
	running bool
	// place is where the server holds the conversation, as far as the
	// session knows.
	place serverPlace
	// kept is what the session knows of the file the server keeps of the
	// conversation on its disk (slotfile.go).
	kept keptSlot
}

// serverPlace is what a session knows of where its model server holds its
// conversation.
type serverPlace struct {
	// server names the model server and the model all of this is about. A
	// session whose model is changed knows nothing of the new one's.
	server string
	// learn says a request of the session's own has ended since the place
	// was last looked for: the slot whose count is closest to the
	// conversation's is the session's. read says that request was a
	// reading the session did by itself, and size is then the server's own
	// count of the conversation, from its answer; 0 when it gave none.
	learn, read bool
	size        int
	// known says the place is known: the slot with that number, which
	// held count tokens.
	known       bool
	slot, count int
	// quiet says a reading was done and the server still showed no slot
	// that could hold the conversation: its counts are not ones the
	// session can go by, and it is left alone until the session's next
	// turn. Without this, such a server would be read to at every look.
	quiet bool
	// last is when the last reading of a conversation's worth ended, for
	// rereadRest; zero when a turn of the session's has ended since.
	last time.Time
	// since is when the session's last request of its own ended (or when
	// the place was first looked for): how long the session has rested,
	// for what it keeps on the server's disk (slotfile.go).
	since time.Time
}

// wanted reports whether a model server whose slots stand as load says is
// to be read a conversation of used tokens, and keeps what the look tells
// of the session's place there. It is wanted when the server does not hold
// the conversation, nothing is read or answered there now, and a slot
// stands empty for it, so that no other conversation is put out.
//
// A slot that sits idle counts the tokens it holds: its last prompt and
// the reply to it, or as much of a prompt as was read before the reading
// was stopped (AI box 1, 9 December 2026).
func (p *serverPlace) wanted(load core.ServerLoad, used int, now time.Time) bool {
	for _, s := range load.Slots {
		if s.Busy {
			// (Nothing is learned from a server at work: the look after
			// tells.)
			return false
		}
	}
	if p.quiet {
		return false
	}
	switch {
	case p.learn:
		read, size := p.read, used
		if read && p.size > 0 {
			size = p.size
		}
		p.learn, p.read, p.size, p.known = false, false, 0, false
		// The session's count of its conversation and the server's are
		// two counts of one thing, close and not the same, and the slot
		// holds the last reply too: the slot closest to the count, of
		// those that do not hold much less.
		best, off := -1, 0
		for i, s := range load.Slots {
			if s.Prompt < size-slack(size) {
				continue
			}
			d := s.Prompt - size
			if d < 0 {
				d = -d
			}
			if best < 0 || d < off {
				best, off = i, d
			}
		}
		if best >= 0 {
			p.known, p.slot, p.count = true, best, load.Slots[best].Prompt
			return false
		}
		if read {
			p.quiet = true
			return false
		}
	case p.known:
		if p.slot < len(load.Slots) && load.Slots[p.slot].Prompt == p.count {
			return false
		}
		p.known = false
	}
	if !p.last.IsZero() && now.Sub(p.last) < rereadRest {
		return false
	}
	for _, s := range load.Slots {
		if s.Prompt == 0 {
			return true
		}
	}
	return false
}

// turnEnded is told that a turn of the session's has ended: the server
// holds the conversation now, the next look learns in which slot, and what
// kept the session from reading by itself is over.
func (p *serverPlace) turnEnded(now time.Time) {
	p.learn, p.read, p.size = true, false, 0
	p.quiet, p.last, p.since = false, time.Time{}, now
}

// readingEnded is told that a reading the session did by itself was
// answered: the server holds the conversation now and counts it as size
// tokens (0 when it did not say), and the next look learns in which slot.
// worth says the server read a conversation's worth anew, which the
// session rests after.
func (p *serverPlace) readingEnded(size int, worth bool, now time.Time) {
	p.learn, p.read, p.size, p.since = true, true, size, now
	if worth {
		p.last = now
	}
}

// sideEnded is told that a request the session asked beside its own (a
// prompt suggestion, a recap) was answered. It may have gone into the
// conversation's slot and left another count there: the place is learned
// again, where the changed count would else be taken for a conversation
// that was lost. A session that does not know its place learns nothing
// from it: the request need not have held the conversation.
func (p *serverPlace) sideEnded(now time.Time) {
	p.since = now
	if p.known {
		p.learn = true
	}
}

// errOthersAtWork ends a reading the session does by itself: another
// request has turned up on the model server.
var errOthersAtWork = errors.New("another request is at work on the model server")

// rereadOn reports whether this session reads its conversation to its
// model server by itself: a person attends it, and the rereadWhenIdle
// option is on.
func (l *live) rereadOn() bool {
	return l.interactive && l.cfg != nil && l.cfg.Options.RereadWhenIdle.V
}

// rereadEvery is rereadLookEvery, or what the program was given.
func (l *live) rereadEvery() time.Duration {
	if d := l.p.o.RereadLook; d > 0 {
		return d
	}
	return rereadLookEvery
}

// rereadFrom is rereadLeast, or what the program was given.
func (l *live) rereadFrom() int {
	if n := l.p.o.RereadLeast; n > 0 {
		return n
	}
	return rereadLeast
}

// rereadPause is rereadLetGoPause, or what the program was given.
func (l *live) rereadPause() time.Duration {
	if d := l.p.o.RereadPause; d > 0 {
		return d
	}
	return rereadLetGoPause
}

// watchReread has the session look at its model server from time to time
// while it lives.
func (l *live) watchReread() {
	if !l.rereadOn() {
		return
	}
	r := &l.reread
	var look func()
	look = func() {
		if l.closing.Load() {
			return
		}
		l.background(l.rereadLook)
		r.mu.Lock()
		if !l.closing.Load() {
			r.timer = time.AfterFunc(l.rereadEvery(), look)
		}
		r.mu.Unlock()
	}
	r.mu.Lock()
	r.timer = time.AfterFunc(min(rereadFirst, l.rereadEvery()), look)
	r.mu.Unlock()
}

// unwatchReread ends watchReread's looking, as the session closes.
func (l *live) unwatchReread() {
	r := &l.reread
	r.mu.Lock()
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	r.mu.Unlock()
}

// rereadLook is one look of an idle session at its model server, and the
// start of a reading when the server does not hold the conversation.
func (l *live) rereadLook(ctx context.Context) {
	a := l.agentReady.Load()
	if a == nil || l.closing.Load() {
		return
	}
	r := &l.reread
	r.mu.Lock()
	running := r.running
	r.mu.Unlock()
	if running {
		return
	}
	if st := a.State(); st.Busy || st.Queued > 0 || st.Loop {
		// A turn runs or is about to: the server reads as part of it.
		return
	}
	// (A session that was opened again has made no request yet, and
	// counts its conversation itself: agent.Size.)
	used := a.Size()
	if used < l.rereadFrom() {
		return
	}
	m := a.Model()
	lr, ok := m.Provider.(core.LoadReporter)
	if !ok || !m.Local {
		return
	}
	actx, cancel := context.WithTimeout(ctx, rereadAsk)
	defer cancel()
	if ml, ok := m.Provider.(core.ModelLister); ok {
		// A server that holds several models loads the one a request
		// names and puts another out for it. Its list names none, and says
		// which it holds: only then is it asked for its slots.
		infos, err := ml.Models(actx)
		if err != nil {
			return
		}
		for _, info := range infos {
			if info.ID == m.Info.ID && info.State != "" && info.State != "loaded" {
				return
			}
		}
	}
	load, err := lr.Load(actx, m.Info.ID)
	if err != nil {
		return
	}
	server := m.Address + " " + m.Info.ID
	now := l.p.now()
	// A server that keeps slots on its disk, when the session has it do so
	// (slotfile.go).
	k, _ := m.Provider.(core.SlotKeeper)
	r.mu.Lock()
	if r.place.server != server {
		// Another model than the place was learned for, or the first
		// look of a session, which may go on with a conversation the
		// server still holds (as after /restart): the place is learned.
		r.place = serverPlace{server: server, learn: true, since: now}
		r.kept = keptSlot{}
	}
	if r.running {
		r.mu.Unlock()
		return
	}
	if !l.slotsOn() || r.kept.off {
		k = nil
	}
	read := r.place.wanted(load, used, now)
	slot, count, save := 0, 0, false
	if !read && k != nil {
		slot, count, save = r.place.saveDue(load, r.kept.tried, l.rereadFrom(), now, l.saveAfter())
	}
	if !read && !save {
		r.mu.Unlock()
		return
	}
	r.running = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.running = false
		r.mu.Unlock()
	}()
	if save {
		l.keepSlot(ctx, k, m.Info.ID, slot, count)
		return
	}
	// (wanted has seen to it that a slot stands empty.)
	free := -1
	for i, s := range load.Slots {
		if !s.Busy && s.Prompt == 0 {
			free = i
			break
		}
	}
	l.rereadNow(ctx, a, lr, k, m.Info.ID, used, free)
}

// rereadNow reads the conversation to the model server, and says so when
// it is done. A reading that gave way, to the person's prompt or to
// another request on the server, says nothing: the next request, or the
// next look, goes on from what the server kept of it.
//
// A server that keeps the conversation on its disk loads it into its empty
// slot free first (slotfile.go): what is read after is what the file does
// not hold.
func (l *live) rereadNow(ctx context.Context, a *agent.Agent, lr core.LoadReporter, k core.SlotKeeper, model string, used, free int) {
	r := &l.reread
	loaded, loadTook := l.loadSlot(ctx, k, model, free)
	fromDisk := loaded.Tokens >= max(l.rereadFrom()/2, 1)
	if st := a.State(); st.Busy || st.Queued > 0 || st.Loop {
		// A turn began while the server loaded the file, which takes
		// seconds for a long conversation: the turn's own request reads
		// what the file does not hold, and the session reads nothing.
		if fromDisk {
			l.notice(agent.LevelInfo, "reread", fmt.Sprintf(
				"The model server did not have this conversation in memory (as after a restart), so this session had the server load it back from its disk: %s tokens in %s.",
				kTokens(loaded.Tokens), rereadSpan(loadTook)))
		}
		return
	}
	rctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	// The slot the reading is in: the one at work, once the server has
	// shown one alone at work. settling is closed when the reading was
	// stopped: the server is then asked by the wait alone (rereadLetGo).
	var mu sync.Mutex
	mine := -1
	settling := make(chan struct{})
	go func() {
		pause := min(rereadWatch, l.rereadEvery())
		for {
			select {
			case <-rctx.Done():
				return
			case <-settling:
				return
			case <-time.After(pause):
			}
			actx, cancel := context.WithTimeout(rctx, rereadAskBusy)
			load, err := lr.Load(actx, model)
			cancel()
			if err != nil {
				continue
			}
			busy, at := 0, -1
			for i, s := range load.Slots {
				if s.Busy {
					busy, at = busy+1, i
				}
			}
			switch {
			case busy > 1:
				stop(errOthersAtWork)
				return
			case busy == 1:
				mu.Lock()
				mine = at
				mu.Unlock()
			}
		}
	}()
	began := l.p.now()
	l.flog.logf("reread", "the model server does not hold this conversation: reading it to the server (about %s tokens)", kTokens(used))
	res, err := a.Side(rctx, agent.SideRequest{
		Purpose: "reread", Session: true, Yield: true, Prompt: l.texts.Reread(), MaxTokens: 1, Timeout: rereadMost,
		Settle: func(sctx context.Context) {
			close(settling)
			mu.Lock()
			at := mine
			mu.Unlock()
			l.rereadLetGo(sctx, a, lr, model, at, used)
		},
	})
	if err != nil && !errors.Is(err, agent.ErrCutOff) {
		l.flog.logf("reread", "the reading ended early: %v", firstErr(context.Cause(rctx), err))
		return
	}
	// The server holds the conversation now, and says how long it is and
	// how much of it was new to it: where it holds it is learned at the
	// next look.
	whole, anew := res.Usage.PromptTokens(), res.Usage.InputTokens
	worth := anew >= l.rereadFrom()/2
	r.mu.Lock()
	r.place.readingEnded(whole, worth, l.p.now())
	r.mu.Unlock()
	switch {
	case fromDisk:
		l.notice(agent.LevelInfo, "reread", fmt.Sprintf(
			"The model server did not have this conversation in memory (as after a restart), so this session had the server load it back from its disk (%s tokens in %s) and read the %s tokens the file did not hold. Your next prompt will not wait for that.",
			kTokens(loaded.Tokens), rereadSpan(loadTook), kTokens(anew)))
	case worth:
		l.notice(agent.LevelInfo, "reread", fmt.Sprintf(
			"The model server did not have this conversation in memory (as after a restart), so this session read it in while the server was free: %s tokens in %s. Your next prompt will not wait for that.",
			kTokens(anew), rereadSpan(l.p.now().Sub(began))))
	default:
		// The server had the conversation after all, in a slot the
		// session did not take for its own.
		l.flog.logf("reread", "the model server had the conversation: it read %s tokens of %s anew", kTokens(anew), kTokens(whole))
	}
}

// rereadLetGo waits, for a reading that was stopped, until the model
// server has let go of it: the slot at, which the reading was seen in, is
// at work no more. It says nothing to the server for rereadLetGoPause
// first, and between its looks, so that the server comes to see that the
// asker has gone (see the top of this file). A server that does not stop
// reads to the end, and is waited for: while a turn of the session's waits
// behind it, the person is shown how far the server has come.
//
// When the reading was stopped before it was seen in a slot (at is -1),
// the wait is for fewer slots at work than at its first look, and a short
// one. A server that does not answer is not waited for.
func (l *live) rereadLetGo(ctx context.Context, a *agent.Agent, lr core.LoadReporter, model string, at, used int) {
	most := rereadLetGoMost
	if at < 0 {
		most = rereadLetGoBlind
	}
	ctx, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	pause := l.rereadPause()
	first, shown := -1, false
	defer func() {
		if shown {
			l.deliver(&ServerLoadEvent{})
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		load, err := lr.Load(ctx, model)
		if err != nil {
			return
		}
		busy := 0
		for _, s := range load.Slots {
			if s.Busy {
				busy++
			}
		}
		switch {
		case busy == 0:
			return
		case at >= 0:
			if at >= len(load.Slots) || !load.Slots[at].Busy {
				return
			}
			if a.State().Busy {
				s := load.Slots[at]
				l.deliver(&ServerLoadEvent{Text: "the server is still at the reading this session had begun: " + kTokens(s.Read) + " of about " + kTokens(max(used, s.Prompt)) + " tokens"})
				shown = true
			}
		case first < 0:
			first = busy
		case busy < first:
			return
		}
	}
}

// rereadTurnEnded tells the place that a turn of the session's has ended.
func (l *live) rereadTurnEnded() {
	l.reread.mu.Lock()
	l.reread.place.turnEnded(l.p.now())
	l.reread.mu.Unlock()
}

// rereadMoment takes the session's events as they go by, and tells the
// place of a request beside the session's own that was answered.
func (l *live) rereadMoment(ev any) {
	e, ok := ev.(*agent.SideEvent)
	if !ok || e.Purpose == "reread" || e.Err != nil && !errors.Is(e.Err, agent.ErrCutOff) {
		return
	}
	if m := e.EventMeta(); m != nil && m.Agent != "" {
		return // a sub-agent's
	}
	l.reread.mu.Lock()
	l.reread.place.sideEnded(l.p.now())
	l.reread.mu.Unlock()
}

// rereadSpan writes how long a reading took: "42s", "8m 44s", "1h 03m".
func rereadSpan(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}

// firstErr is the first of the errors that is one.
func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
