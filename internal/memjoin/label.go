package memjoin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// This file labels the person's messages (spec/DECISIONS.md item 493). gnosh
// files every message as it is typed, with no model asked, so its todo began
// as the message's own first words, title and name both. Jae, 23 December
// 2026, of a line of his task list: "asked: the first frame is good but
// everything else is junk. just" is "not really a succinct descriptive
// label"; and every todo planned under it had those words at the head of
// its name.
//
// A message most often never shows as a todo: it is answered, and closed as
// its turn ends. So the label is made when the todo is first to be seen: as
// a call on mem is about to enter it or plan under it, before it has a todo
// under it to be named after it; or as a turn ends that leaves it open. One
// short side request is made, as for the names of the agent's own todos
// (namer.go), and mem gives the todo the label for a title and a name made
// from it. The name it had still reaches it. With no label to be had, its
// lines read the message's words, cut short.
//
// A message may say nothing by itself. Jae, the same day, of "asked:
// continue": "this isn't helpful it should be succinct but more
// descriptive" (item 494). So the request shows what its words may point at:
// what his list has open, or else what he asked before, and the end of the
// last reply.

const (
	// maxLabel is the most characters of a label, and maxShownWords of a
	// message's own words where it has none.
	maxLabel      = 60
	maxShownWords = 80
	// maxLabelled is how many messages are labelled as one turn ends, and
	// maxLabelAsks how many requests are made for one that no model answers.
	// An answer that is no label is the last.
	maxLabelled  = 3
	maxLabelAsks = 2
	// labelWait is the longest mem may take to give a todo its label.
	labelWait = 20 * time.Second
	// maxLabelOpen is how many open lines of the person's list a label is
	// made from, and maxSaidBefore how much of what was said before the
	// message.
	maxLabelOpen  = 6
	maxSaidBefore = 600
	// labelRoom is the room for the answer, in tokens. A label takes ten;
	// the rest is for a model whose server does not end its thought in time
	// (llama.cpp with Muse Glimmer: two of five ran past their 256).
	labelRoom = 160
)

// askedTitle begins the title mem has for the person's messages (gnovm's
// askPrefix). It is mem's and the model's: the person's own list names
// theirs without it.
const askedTitle = "asked: "

// labelCalled is the tools' BeforeMem slot: code is about to run on mem. A
// message of the person's that it enters, starts or plans under is given its
// label first. It returns what the model is told of a todo's new name.
func (j *join) labelCalled(ctx context.Context, _, code string) string {
	takesUp := func(call string) bool { return strings.Contains(code, call) }
	if !j.main || !slices.ContainsFunc([]string{"Push(", "Start(", "Todo("}, takesUp) {
		return ""
	}
	var told []string
	for _, r := range j.unlabelled(func(r askRecord) bool { return namesTodo(code, r.Name) }) {
		name, answered := j.labelAsk(ctx, r)
		if name != r.Name {
			told = append(told, fmt.Sprintf("`%s` is `%s` now; both names reach it.", r.Name, name))
		}
		if !answered {
			break
		}
	}
	return strings.Join(told, "\n")
}

// labelLeft labels the messages a turn that ends leaves open, which the task
// list shows from then on. A prompt the person typed meanwhile comes first,
// and a model that does not answer is not asked again in this turn.
func (j *join) labelLeft(ctx context.Context, a *agent.Agent) {
	left := j.unlabelled(func(r askRecord) bool { return !r.Due })
	for _, r := range left[:min(len(left), maxLabelled)] {
		if typedWaiting(a) || j.frozen() {
			return
		}
		if _, answered := j.labelAsk(ctx, r); !answered {
			return
		}
	}
}

// listFresh ends the wait for the labels of a turn that ended (askState):
// a message that got none is listed by its words.
func (j *join) listFresh() {
	j.mu.Lock()
	bare := slices.ContainsFunc(j.asks.open, func(r askRecord) bool { return !r.Due && j.asks.unnamed(r) })
	j.asks.fresh = nil
	j.mu.Unlock()
	if bare {
		j.show()
	}
}

// unnamed reports whether r is a fresh message with no label.
func (a *askState) unnamed(r askRecord) bool {
	return r.Label == "" && slices.Contains(a.fresh, r.Name)
}

// unlabelled is the open messages with no label that match, but for those no
// label is asked for any more.
func (j *join) unlabelled(match func(askRecord) bool) []askRecord {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []askRecord
	for _, r := range j.asks.open {
		if r.Label == "" && j.asks.asked[r.Name] < maxLabelAsks && match(r) {
			out = append(out, r)
		}
	}
	return out
}

// namesTodo reports whether code names todo name, or one under it, in a
// string.
func namesTodo(code, name string) bool {
	for _, q := range []string{`"`, "`"} {
		if strings.Contains(code, q+name+q) || strings.Contains(code, q+name+"/") {
			return true
		}
	}
	return false
}

// labelAsk has a label made for r and gives it to its todo. It returns the
// name the todo goes by then, and whether a model answered. A todo taken up
// already, as one of an older gnosh's may be, keeps its name and title in
// mem, and the label is the session's alone.
func (j *join) labelAsk(ctx context.Context, r askRecord) (now string, answered bool) {
	label, err := j.makeLabel(ctx, r)
	if ctx.Err() != nil {
		// Stopped: asked for again the next time.
		return r.Name, false
	}
	if label == "" {
		j.mu.Lock()
		if j.asks.asked == nil {
			j.asks.asked = map[string]int{}
		}
		j.asks.asked[r.Name]++
		if err == nil {
			j.asks.asked[r.Name] = maxLabelAsks
		}
		j.mu.Unlock()
		return r.Name, err == nil
	}
	return j.giveLabel(ctx, r, label), true
}

// giveLabel gives the todo of message r its label, unless the message was
// closed, or had words taken out, while the label was made; and returns the
// name the todo goes by then.
func (j *join) giveLabel(ctx context.Context, r askRecord, label string) string {
	j.p.labels.Lock()
	defer j.p.labels.Unlock()
	j.mu.Lock()
	same := slices.ContainsFunc(j.asks.open, func(o askRecord) bool { return o.Name == r.Name && o.Words == r.Words })
	j.mu.Unlock()
	if !same {
		return r.Name
	}
	name := r.Name
	if client, err := j.vms.Get(); err == nil {
		// (Not stopped with the turn: mem kept the label of some that were,
		// and the session was never told the todo's new name.)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), labelWait)
		defer cancel()
		if filed, err := client.LabelAsk(ctx, j.project, j.id, r.Name, label); err == nil && filed.Name != "" {
			name = filed.Name
		}
	}
	j.labelled(r.Name, name, label)
	return name
}

// followed is asks under the names mem has them by, as states say, and has
// the session keep those: another session that holds the same message, as a
// branch of this one does, may have labelled it.
func (j *join) followed(asks []askRecord, states []gnovm.AskState) []askRecord {
	out := slices.Clone(asks)
	for i := range out {
		r, s := &out[i], states[i]
		if s.Name == "" || s.Name == r.Name {
			continue
		}
		if r.Label == "" {
			r.Label = labelIn(s.Title, r.Words)
		}
		j.labelled(r.Name, s.Name, r.Label)
		r.Name = s.Name
	}
	return out
}

// labelIn is the label in title, mem's of the message words; "" where the
// title is the message's own first words.
func labelIn(title, words string) string {
	label, ok := strings.CutPrefix(title, askedTitle)
	if !ok || strings.HasPrefix(strings.Join(strings.Fields(words), " "), strings.TrimSuffix(label, " …")) {
		return ""
	}
	return label
}

// makeLabel asks a model for the label of message r; "" when none came, with
// the error when none was answered.
func (j *join) makeLabel(ctx context.Context, r askRecord) (string, error) {
	a := agent.FromContext(ctx)
	if a == nil {
		a = j.theAgent()
	}
	if a == nil {
		return "", errors.New("no agent to ask")
	}
	req := j.texts.AskLabel(j.labelInput(r))
	res, err := a.Side(ctx, agent.SideRequest{
		Purpose: "label", System: req.System, Prompt: req.Prompt, MaxTokens: labelRoom, Timeout: 40 * time.Second,
	})
	if err != nil {
		return "", err
	}
	return cleanLabel(res.Text), nil
}

// labelInput is message r with what its words may point at: the lines the
// person's list has open but for its own, or with none their message before
// it, and the end of the reply it answers.
func (j *join) labelInput(r askRecord) prompt.AskLabelInput {
	in := prompt.AskLabelInput{Words: r.Words}
	j.mu.Lock()
	list := slices.Clone(j.tasks.list)
	asks := slices.DeleteFunc(slices.Clone(j.asks.open), func(o askRecord) bool { return o.Name == r.Name })
	j.mu.Unlock()
	listed := make([]string, 0, len(list))
	for _, l := range list {
		if l.Kind == gnovmtools.LineWay || l.Folded {
			// A tree of the way back is there to be seen, not read out:
			// its own line stands for it (spec/DECISIONS.md item 525); so is
			// a folded line, which its open line above stands for (item 528).
			continue
		}
		listed = append(listed, l.Name)
		if !l.State.Closed() && l.Name != r.Name {
			in.Open = append(in.Open, oneLineClip(askWords(asks, l.Name, l.Title), maxShownWords))
		}
	}
	in.Open = append(in.Open, shownAsks(asks, listed)...)
	in.Open = in.Open[:min(len(in.Open), maxLabelOpen)]
	if j.ts == nil {
		return in
	}
	asked, said := saidBefore(layout(j.ts.Entries(), j.id), r.Words)
	in.Before = tail(said, maxSaidBefore)
	if len(in.Open) == 0 {
		in.Asked = oneLineClip(asked, maxSaidBefore)
	}
	return in
}

// saidBefore is what came before the message words: the person's last
// message that says more than it, since "yes" tells nothing of what
// "continue" goes on with, and the words of the last reply. Each is "" when
// there is none, or the message is not among events.
func saidBefore(events []event, words string) (asked, said string) {
	words = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(words), "…"))
	at, same := -1, false
	for i, e := range events {
		if e.kind != evPrompt || words == "" {
			continue
		}
		// (Another message may hold the words of a short one.)
		if is := strings.TrimSpace(e.text) == words; is || !same && strings.Contains(e.text, words) {
			at, same = i, is
		}
	}
	for i := at - 1; i >= 0 && (asked == "" || said == ""); i-- {
		switch e := events[i]; {
		case e.kind == evSaid && said == "":
			said = e.text
		case e.kind == evPrompt && asked == "" && len(e.text) > len(words):
			asked = e.text
		}
	}
	return asked, said
}

// cleanLabel reads a model's answer as a label: its first line that says
// something, without what a model puts around one, at most maxLabel
// characters, cut at a word. An answer with no letter in it gives "".
func cleanLabel(answer string) string {
	for _, line := range strings.Split(answer, "\n") {
		line = strings.TrimLeft(strings.Join(strings.Fields(line), " "), "-*•·#> ")
		for _, lead := range []string{"label:", "title:", "asked:"} {
			if len(line) >= len(lead) && strings.EqualFold(line[:len(lead)], lead) {
				line = line[len(lead):]
			}
		}
		line = strings.TrimRight(strings.Trim(line, "\"'`“”‘’«»*_ "), ".,;:… ")
		if !strings.ContainsFunc(line, unicode.IsLetter) {
			continue
		}
		if utf8.RuneCountInString(line) <= maxLabel {
			return line
		}
		cut := string([]rune(line)[:maxLabel])
		if i := strings.LastIndexByte(cut, ' '); i > 0 {
			cut = cut[:i]
		}
		return strings.TrimRight(cut, ".,;:… ")
	}
	return ""
}

// labelled puts the label of the message whose todo was called was, "" for
// none, and the name the todo has now, wherever the session keeps them.
func (j *join) labelled(was, name, label string) {
	now := func(id string) string {
		if id == was {
			return name
		}
		if rest, ok := strings.CutPrefix(id, was+"/"); ok {
			return name + "/" + rest
		}
		return id
	}
	all := func(ids []string) []string {
		out := slices.Clone(ids)
		for i := range out {
			out[i] = now(out[i])
		}
		return out
	}
	j.mu.Lock()
	for i := range j.asks.open {
		if r := &j.asks.open[i]; r.Name == was {
			r.Name, r.Label = name, label
		}
	}
	list := slices.Clone(j.tasks.list)
	for i := range list {
		if l := &list[i]; l.Name == was && label != "" {
			l.Title, l.AtWork = askedTitle+label, askedTitle+label
		}
		list[i].Name = now(list[i].Name)
	}
	j.tasks.list = list
	if name != was {
		// (mem changed by gnosh's own hand, which is no news of mem's.)
		j.asks.wrote = time.Now()
		if j.asks.told[was] {
			j.asks.told[name] = true
		}
		if n, ok := j.turn.asksBack[was]; ok {
			delete(j.turn.asksBack, was)
			j.turn.asksBack[name] = n
		}
		for id, ask := range j.lead.filed {
			j.lead.filed[id] = now(ask)
		}
		j.lead.ask = now(j.lead.ask)
		for i := range j.probes.list {
			j.probes.list[i].Todo = now(j.probes.list[i].Todo)
		}
		w := &j.wakes
		w.served, w.asks = all(w.served), all(w.asks)
		if w.fence != nil {
			f := *w.fence
			f.Roots = all(f.Roots)
			w.fence = &f
		}
		for id, rec := range w.book.Triggers {
			rec.Roots, rec.Asks = all(rec.Roots), all(rec.Asks)
			w.book.Triggers[id] = rec
		}
		if plans, ok := w.book.Plans[was]; ok {
			delete(w.book.Plans, was)
			w.book.Plans[name] = plans
		}
	}
	j.mu.Unlock()
	j.keepAsks()
	j.keepWakes()
	j.keepProbes()
	j.show()
}

// shown is how a line names the message to the person: by its label, or
// else by its words, cut short.
func (r askRecord) shown() string {
	if r.Label != "" {
		return r.Label
	}
	return oneLineClip(r.Words, maxShownWords)
}

// quoted is shown as a line quotes it, with the name of its todo after words
// that are no label: a label says what the name does.
func (r askRecord) quoted() string {
	if r.Label != "" {
		return fmt.Sprintf("%q", r.Label)
	}
	return fmt.Sprintf("%q (`%s`)", r.shown(), r.Name)
}

// askWords is title, of todo name, as the person's task list reads it: a
// message of theirs by its label, or by its words cut short, and any other
// todo by its title.
func askWords(asks []askRecord, name, title string) string {
	words, ok := strings.CutPrefix(title, askedTitle)
	if !ok {
		return title
	}
	if k := slices.IndexFunc(asks, func(r askRecord) bool { return r.Name == name && r.Label != "" }); k >= 0 {
		return asks[k].Label
	}
	return oneLineClip(words, maxShownWords)
}
