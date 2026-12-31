package memjoin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file has a session look again, once, at the messages of the person's
// that an older gnosh closed (spec/DECISIONS.md item 472). Jae, 19 December
// 2026, told that his chat on a machine at home would idle on after the
// update until he typed his order to keep working once more, since the
// gnosh before had closed it: "are you saying i should just redo the
// prompt? why can't it figure it out on its own to keep going after an
// upgrade".
//
// The check of the person's messages learned to find a standing order (item
// 469). A message it had closed before it could, as done or answered after
// one turn of work, stayed closed, and nothing held the session to it. So a
// session opened by a gnosh whose check knows more than the one that judged
// its messages has a check of its own look at the messages closed before,
// once, with what the person typed since, and say which of them orders the
// agent to keep working with no end, and still stands. Such a message is
// opened again in mem and held as a standing order (asks.go), the person is
// told in a line, and the session's own work takes it up.
//
// Nothing else is opened again: the look is shown the person's words and
// none of the work, and would send a session back to work that was
// finished. A doubt opens nothing, since a session that works on by itself
// when nobody told it to is worse than an order typed again. A message that
// was a standing order when it was closed is not looked at: the check that
// held it so closes it at the person's word alone. And a session looks
// once: its book of open messages names the check's generation from then
// on, and what that check closes it closed knowing.

const (
	// checkGen counts the times the check of the person's messages learned
	// a verdict that keeps open what it closed before: 2 is the standing
	// order of item 469. The session's book of open messages names the
	// generation of the check that judges them from that book on
	// (askBook.Gen), and a session whose book names a lower one, or none,
	// looks again once. Raise it with such a verdict.
	checkGen = 2
	// maxRelook is how many closed messages the look is shown: the newest.
	maxRelook = 12
	// maxRelookSaid is how many characters the look is shown of a reply
	// the person answered.
	maxRelookSaid = 300
	// relookWait is how long one try of the look may take, the model's
	// answer included; relookTries how often it is tried as a session
	// opens, for a model that is still starting, and relookPause the wait
	// between two tries. What is still to look at then waits for the
	// session to be opened again.
	relookWait  = 2 * time.Minute
	relookTries = 3
	relookPause = time.Minute
)

// checkGen is the generation of this join's check.
func (j *join) checkGen() int {
	if j.p == nil {
		return checkGen
	}
	if g := j.p.opts.checkGen; g > 0 {
		return g
	}
	return checkGen
}

// relookSoon has a session that an older gnosh last ran look again at the
// messages that gnosh closed, off the session's start. A session whose
// messages this gnosh's check has judged from the first has nothing to
// look at.
//
// What is to be looked at is fixed here, as this gnosh first opens the
// session and before a prompt goes out, and kept in the session's book: the
// look judges these messages and none that this gnosh's own check closes
// later, also when it can only be made the next time the session is opened.
func (j *join) relookSoon() {
	if !j.main || !j.run || j.ts == nil {
		return
	}
	j.mu.Lock()
	first := j.asks.gen < j.checkGen()
	j.mu.Unlock()
	if first {
		closed := closedAsks(transcript.Conversation(j.ts.Entries()), j.id)
		j.mu.Lock()
		j.asks.gen, j.asks.look = j.checkGen(), closed
		j.mu.Unlock()
		j.keepAsks()
	}
	j.mu.Lock()
	pending := len(j.asks.look) > 0
	j.mu.Unlock()
	if !pending {
		return
	}
	once := func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), relookWait)
		defer cancel()
		return j.relook(ctx)
	}
	switch {
	case j.p.opts.relook != nil:
		j.p.opts.relook(func() { once() })
	case !j.p.opts.InProcess:
		go func() {
			for try := 1; !once() && try < relookTries; try++ {
				time.Sleep(relookPause)
			}
		}()
	}
}

// closedAsks reads from a session's log the messages of the person's that
// were open in one of the session's own books and are in its newest no
// more, each as its last book had it, oldest first, and of those the newest
// maxRelook. The books a branch carries from the session it came from are
// that session's: its messages are for it to take up. A message that was a
// standing order when it left the book is left out: the check that held it
// so closes it at the person's word alone, and whatever else closed it was
// not an older gnosh's check. So is one a rewind took back (takenBack): no
// check closed it.
func closedAsks(entries []transcript.Entry, session string) []askRecord {
	// (A message is told by its words and when it was typed: its todo's name
	// changes once it is labelled.)
	key := func(r askRecord) string { return r.At.UTC().Format(time.RFC3339Nano) + "\n" + r.Words }
	var last askBook
	seen := map[string]askRecord{}
	for i := range entries {
		e := &entries[i]
		if e.Type != transcript.TypeMeta || e.Key != metaAsks || (e.SessionID != "" && e.SessionID != session) {
			continue
		}
		var b askBook
		if json.Unmarshal([]byte(e.Value), &b) != nil {
			continue
		}
		for _, r := range b.Open {
			seen[key(r)] = r
		}
		last = b
	}
	alive := promptsIn(entries)
	var out []askRecord
	for id, r := range seen {
		if !r.Standing && (r.Prompt == "" || alive.has(r.Prompt)) && !slices.ContainsFunc(last.Open, func(o askRecord) bool { return key(o) == id }) {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b askRecord) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	if len(out) > maxRelook {
		out = out[len(out)-maxRelook:]
	}
	return out
}

// relook has the messages still to be looked at judged, and takes up again
// the ones found to be an order to keep working that still stands. It
// reports whether the look was made, which lets go of them: a look that
// could not be made now (plan mode or a hold, in which mem is not changed;
// no model or no mem; no answer) is tried again.
func (j *join) relook(ctx context.Context) bool {
	j.mu.Lock()
	closed := slices.Clone(j.asks.look)
	j.mu.Unlock()
	through := func() bool {
		j.mu.Lock()
		j.asks.look = nil
		j.mu.Unlock()
		j.keepAsks()
		return true
	}
	if len(closed) == 0 {
		return through()
	}
	if j.frozen() {
		return false
	}
	a := j.theAgent()
	client, err := j.vms.Get()
	if a == nil || err != nil {
		return false
	}
	names := make([]string, len(closed))
	for i, r := range closed {
		names[i] = r.Name
	}
	states, err := client.AskStates(ctx, j.project, j.id, names, false)
	if err != nil || len(states) != len(closed) {
		return false
	}
	// Only what stands closed as done is looked at: not what the person or
	// another session dropped or forgot, and not a standing order their own
	// word ended (asks.go closes that as "ended: …").
	var judged []askJudged
	for i, r := range closed {
		if s := states[i]; s.Status == "done" && !strings.HasPrefix(s.Result, "ended: ") {
			judged = append(judged, askJudged{rec: r, state: s})
		}
	}
	if len(judged) == 0 {
		return through()
	}
	standing, err := j.relookAsk(ctx, a, judged)
	if err != nil || j.frozen() {
		return false
	}
	var lines []string
	for _, x := range judged {
		if !slices.Contains(standing, x.rec.Name) {
			continue
		}
		const found = "standing: an order to keep working that the gnosh before an update had closed"
		if !j.reopenAsk(ctx, client, x, found) {
			continue
		}
		r := x.rec
		r.Standing, r.Due, r.Closed, r.Waits, r.On, r.Word, r.Tries, r.Found = true, false, false, false, "", "", 0, found
		j.mu.Lock()
		if !slices.ContainsFunc(j.asks.open, func(o askRecord) bool { return o.Name == r.Name }) {
			j.asks.open = append(j.asks.open, r)
		}
		j.asks.wrote = time.Now()
		j.mu.Unlock()
		lines = append(lines, fmt.Sprintf("Taken up again as a standing order: %s. The gnosh before this update had closed it; it stands until you tell the agent to stop.", r.quoted()))
	}
	through()
	if len(lines) > 0 {
		j.show()
		for _, line := range lines {
			j.tell(agent.LevelInfo, "mem", line)
		}
	}
	return true
}

// relookAsk asks which of the messages in judged orders the agent to keep
// working with no end, and still stands, and returns their names. The
// check is shown the messages' words, and what the person typed from the
// oldest of them on, each message after the reply it answered, cut short:
// only a later message of theirs ends or pauses such an order, and
// "continue" is told from one by what it continues. None of the work
// between is shown. An answer that cannot be read names nothing, as a
// doubt does; no answer is an error, and the look is tried again.
func (j *join) relookAsk(ctx context.Context, a *agent.Agent, judged []askJudged) ([]string, error) {
	from := judged[0].rec.At
	var typed []event
	var said *event
	events := layout(j.ts.Entries(), j.id)
	for i := range events {
		switch e := &events[i]; {
		case e.kind == evSaid:
			said = e
		case e.kind == evPrompt && !e.time.Before(from):
			if said != nil {
				reply := *said
				reply.text = clipText(reply.text, maxRelookSaid)
				typed, said = append(typed, reply), nil
			}
			typed = append(typed, *e)
		}
	}
	shown := make([]prompt.AskShown, len(judged))
	for i, x := range judged {
		shown[i] = prompt.AskShown{Name: x.rec.Name, Words: x.rec.Words, When: x.rec.when()}
	}
	req := j.texts.Relook(prompt.RelookInput{Asks: shown, Conversation: shownTo(typed)})
	zero := 0.0
	res, err := a.Side(ctx, agent.SideRequest{
		Purpose: "relook", System: req.System, Prompt: req.Prompt,
		MaxTokens: 200, Temperature: &zero,
	})
	if err != nil {
		return nil, err
	}
	// The names it gives are taken as they stand: one that is none of the
	// messages shown names nothing.
	obj, ok := agent.JSONObject(res.Text)
	var v struct {
		Standing []string `json:"standing"`
	}
	if !ok || json.Unmarshal([]byte(obj), &v) != nil {
		return nil, nil
	}
	var out []string
	for _, name := range v.Standing {
		out = append(out, strings.Trim(strings.TrimSpace(name), "`\"'"))
	}
	return out, nil
}
