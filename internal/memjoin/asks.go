package memjoin

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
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
	// maxAskKept is how many characters of a message the session keeps
	// with its ask.
	maxAskKept = 4000
)

// The verdicts of the check.
const (
	verdictAnswered = "answered"
	verdictDone     = "done"
	verdictWaits    = "in progress"
	verdictNotDone  = "not done"
)

// askRecord is one of the person's messages that is open in mem, as the
// session keeps it.
type askRecord struct {
	// Name is its todo, Words what the person typed, and At when.
	Name  string    `json:"name"`
	Words string    `json:"words"`
	At    time.Time `json:"at"`
	// Due says a turn touched it since the check last judged it: it is
	// judged as the next turn ends.
	Due bool `json:"due,omitempty"`
	// Waits says the check last found it in progress, waiting on
	// something: the news that something the session ran beside it has
	// ended makes it due again.
	Waits bool `json:"waits,omitempty"`
	// Found is what the check last found of it while it is open.
	Found string `json:"found,omitempty"`
	// Closed says a call of this session's closed or dropped it since the
	// check last looked: the check judges that close.
	Closed bool `json:"closed,omitempty"`
	// Tries counts the times the check found it not done since the person
	// last typed; at maxTries it is set aside.
	Tries int `json:"tries,omitempty"`
}

// pressed reports whether the session's own work while the person is away
// takes the ask up and is held to the base wait by it: it does not wait on
// something, and it is not set aside.
func (r askRecord) pressed() bool {
	return !r.Waits && r.Tries < maxTries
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
	return prompt.Ask{Name: r.Name, Words: r.Words, When: r.when(), Found: r.Found}
}

// askBook is what the session's file keeps of its asks, as JSON in the
// meta entry mem.asks: the newest one stands.
type askBook struct {
	Open []askRecord `json:"open"`
	// Wrote is when the session last changed mem for its asks, on mem's
	// own clock: a change of its own is no news of mem's.
	Wrote time.Time `json:"wrote,omitempty"`
}

// askState is the session's asks as the join holds them. It is guarded by
// the join's lock.
type askState struct {
	// open is its asks that are open, oldest first.
	open []askRecord
	// wrote is askBook.Wrote, and kept the last book written.
	wrote time.Time
	kept  string
	// told names the asks the person was told are still not done since
	// they last typed: once is enough.
	told map[string]bool
	// failed says a message could not be filed and the person was told,
	// which they are once until one is filed again.
	failed bool
}

// load reads the session's asks from its log: the newest book, the one a
// copy of another session carried included.
func (a *askState) load(entries []transcript.Entry) {
	for i := len(entries) - 1; i >= 0; i-- {
		if e := &entries[i]; e.Type == transcript.TypeMeta && e.Key == metaAsks {
			var b askBook
			if json.Unmarshal([]byte(e.Value), &b) == nil {
				a.open, a.wrote, a.kept = b.Open, b.Wrote, e.Value
			}
			return
		}
	}
}

// keepAsks writes the session's asks to its log when they changed, so
// that a session opened again knows them.
func (j *join) keepAsks() {
	j.mu.Lock()
	raw, err := json.Marshal(askBook{Open: j.asks.open, Wrote: j.asks.wrote})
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
// other asks that are open, oldest first, which the mem line names. A
// message that cannot be filed leaves the turn to run without it, and the
// person is told once.
func (j *join) fileAsk(ctx context.Context, text string) []prompt.Ask {
	words := strings.TrimSpace(text)
	j.mu.Lock()
	others := slices.Clone(j.asks.open)
	j.mu.Unlock()
	if words == "" {
		return askLines(others, "")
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
		filed, states, err = client.FileAsk(ctx, j.project, j.id, words, at, names)
	}
	if err != nil {
		if ctx.Err() == nil {
			j.askNotFiled(err)
		}
		return askLines(others, "")
	}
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
		open = append(open, askRecord{Name: filed.Name, Words: clipText(words, maxAskKept), At: at, Due: true})
	}
	j.asks.open = open
	// This turn serves the message (wakes.go): what it sets off later is
	// kept to it.
	j.wakes.served = union(j.wakes.served, []string{filed.Name})
	j.mu.Unlock()
	j.keepAsks()
	j.show()
	return askLines(open, filed.Name)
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
			out = append(out, r.line())
		}
	}
	return out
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
		j.markAsks(func(r *askRecord) bool { return r.pressed() })
	case app.SourceTaskNotification:
		j.markAsks(func(r *askRecord) bool { return r.Waits })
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
type askJudged struct {
	rec   askRecord
	state gnovm.AskState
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
	end := agent.Verdict{Action: agent.End}
	if j.planMode() {
		return end, nil
	}
	j.mu.Lock()
	var due []askRecord
	for _, r := range j.asks.open {
		if r.Due && len(due) < maxChecked {
			due = append(due, r)
		}
	}
	held := j.turn.word.held
	j.mu.Unlock()
	if len(due) == 0 && !held {
		return end, nil
	}
	a := j.theAgent()
	if a == nil || typedWaiting(a) {
		return end, nil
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
	names := make([]string, len(due))
	for i, r := range due {
		names[i] = r.Name
	}
	states, err := client.AskStates(ctx, j.project, j.id, names, true)
	if err != nil {
		if ctx.Err() != nil {
			return agent.Verdict{}, ctx.Err()
		}
		j.checkNotRun(due, err)
		return end, nil
	}
	var judged []askJudged
	var gone []string
	for i, r := range due {
		if s := states[i]; keepOpen(r, s) {
			judged = append(judged, askJudged{rec: r, state: s})
		} else {
			gone = append(gone, r.Name)
		}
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
	for name, v := range verdicts {
		if v.verdict == verdictDone {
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
	events := layout(j.ts.Entries(), j.id)
	// What the agent looked at since each message, which gnosh counts
	// itself (sight.go); a model that takes no pictures was shown none.
	blind := takesNoPictures(a)
	shown := make([]prompt.AskShown, len(judged))
	for i, x := range judged {
		shown[i] = prompt.AskShown{Name: x.rec.Name, Words: x.rec.Words, When: x.rec.when(), Mem: x.state.Show, Blind: blind}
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
}

// readVerdicts reads the check's answer. An entry is matched to its ask by
// name, or by its place when the answer has one entry for each ask and the
// name does not match: a small model copies a name loosely. An ask with no
// verdict that can be read stays due. An ask in progress waits on something
// that is there (waitsOnSomething), or it is not done.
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
	for i, e := range entries {
		word := verdictWord(e.Verdict)
		if word == "" {
			continue
		}
		name := strings.Trim(strings.TrimSpace(e.Name), "`\"'")
		if !slices.ContainsFunc(judged, func(x askJudged) bool { return x.rec.Name == name }) {
			if len(entries) != len(judged) {
				continue
			}
			name = judged[i].rec.Name
		}
		v := askVerdict{verdict: word, reason: strings.TrimSpace(e.Reason)}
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
	switch strings.ToLower(strings.Trim(strings.TrimSpace(on), "`\"'.")) {
	case "user", "the user", "you":
		return true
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

// verdictWord reads a verdict as one of the four, or "".
func verdictWord(s string) string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == ' ' || r == '_' || r == '-' })
	switch strings.Join(words, " ") {
	case "answered":
		return verdictAnswered
	case "done":
		return verdictDone
	case "in progress", "waiting", "waits":
		return verdictWaits
	case "not done", "notdone", "not yet done":
		return verdictNotDone
	}
	return ""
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
		closed  []string
		changed []askRecord
		wrote   bool
	)
	j.mu.Lock()
	back, told := maps.Clone(j.turn.asksBack), maps.Clone(j.asks.told)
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
		words := oneLineClip(r.Words, 120)
		switch v.verdict {
		case verdictAnswered, verdictDone:
			if open {
				result := v.reason
				if v.verdict == verdictAnswered {
					result = "answered: " + v.reason
				}
				if err := client.AskClose(ctx, j.project, r.Name, result); err != nil {
					r.Due, r.Closed, r.Waits, r.Found = false, false, false, ""
					changed = append(changed, r)
					continue
				}
				wrote = true
			}
			closed = append(closed, r.Name)
			delete(back, r.Name)
			if v.verdict == verdictDone {
				lines = append(lines, fmt.Sprintf("Done: %q (`%s`): %s", words, r.Name, v.reason))
			}
		case verdictWaits:
			if !open {
				wrote = j.reopenAsk(ctx, client, x, "in progress: "+v.reason) || wrote
			}
			r.Due, r.Closed, r.Waits, r.Found = goesOn, false, true, "in progress: "+v.reason
			delete(back, r.Name)
			changed = append(changed, r)
		case verdictNotDone:
			if !open {
				wrote = j.reopenAsk(ctx, client, x, v.reason) || wrote
			}
			r.Closed, r.Waits, r.Found = false, false, "not done: "+v.reason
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
					stuck = append(stuck, fmt.Sprintf("Still not done after three tries: %q (%s). It waits for you.", words, strings.TrimRight(v.reason, ". ")))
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
// names are listed: those the check has looked at and found still open, in
// the person's words. One that is due is the turn's own work, and one that
// mem's list has a line of, or of a todo under it, is not shown twice.
func shownAsks(open []askRecord, listed []string) []string {
	var out []string
	for _, r := range open {
		if r.Due || slices.ContainsFunc(listed, func(n string) bool { return n == r.Name || strings.HasPrefix(n, r.Name+"/") }) {
			continue
		}
		out = append(out, oneLineClip(r.Words, 120))
	}
	return out
}

// oneLineClip is s on one line, cut to max characters.
func oneLineClip(s string, max int) string {
	return clipText(strings.Join(strings.Fields(s), " "), max)
}
