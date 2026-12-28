package app

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// A conversation keeps its header, what its model reads first in every
// request: gnosh's system prompt and its tools. An update restarts every
// session in the new build, and a build whose words there differ by one
// would have the model server read the whole conversation again, minutes
// on a local model (Jae, 2026-12-21: "every time i do a gnosh update i need
// to wait for the model to warm up again"). So the header a conversation
// was sent with is kept beside its session file, a session opened again
// sends that one, and what differs is told the model once, in a note on
// the next request, after everything it has read: append, never rewrite
// (spec/DECISIONS.md items 482 and 510); and again when the note has left what
// the model reads, with a todo popped or in a slide. A server that shows
// one list of tools and takes calls from another (Model.ShowsTools) keeps the
// tools whatever becomes of them. With any other they are kept while they are
// the same to call, however they are described now; a tool more, or less,
// makes the header new, but for one more that can wait until something else
// does (core.ToolSpec.CanWait). So does a summary, another model or another
// output style: the conversation is read again then whatever is kept. The
// file also keeps the thinking levels learned of the model, so that a session
// opened again does not ask its server again, nor fall back to on and off for
// its whole life when the server is slow to say (steeredLevels).

// keptHeader is the file: header.json in the session's own folder.
type keptHeader struct {
	// Provider and Model name the model the header was sent to.
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// System and Tools are the header as the conversation was last sent
	// it: the system prompt in parts, and the tools the prompt shows.
	System []string        `json:"system"`
	Tools  []core.ToolSpec `json:"tools"`
	// Notes are those that told the model since what holds now. gnosh 1.23
	// to 1.27 kept what the last of them told instead, in TellSystem and
	// TellTools, with Told set.
	Notes      []headNote      `json:"notes,omitempty"`
	Told       bool            `json:"told,omitempty"`
	TellSystem []string        `json:"tellSystem,omitempty"`
	TellTools  []core.ToolSpec `json:"tellTools,omitempty"`
	// Levels and Thinks are the model's thinking levels as its server
	// said them, when Steered is set.
	Steered bool     `json:"steered,omitempty"`
	Levels  []string `json:"levels,omitempty"`
	Thinks  bool     `json:"thinks,omitempty"`
}

// headState is the session's side of it.
type headState struct {
	mu sync.Mutex
	// kept is the file as last read or written; nil before the session
	// has one.
	kept *keptHeader
	// frozen says the agent sends the kept header, not the session's own.
	frozen bool
	// steered holds the levels this run learned of a model, by
	// provider/model, to be kept in the file.
	steered map[string]keptLevels
}

// keptLevels are a model's thinking levels as its server said them.
type keptLevels struct {
	levels []string
	thinks bool
}

// headFile is where the session of a file keeps its header: header.json in
// the folder beside it, where its checkpoints are.
func headFile(session string) string {
	return filepath.Join(strings.TrimSuffix(session, ".jsonl"), "header.json")
}

// readHead reads the session's kept header, if it has one, as the session
// opens: before its models are made, which take its thinking levels.
func (l *live) readHead() {
	if l.ts == nil {
		return
	}
	data, err := os.ReadFile(headFile(l.ts.Path()))
	if err != nil {
		return
	}
	var k keptHeader
	if json.Unmarshal(data, &k) != nil {
		return
	}
	if k.Told {
		change, n := headTextOf(l.texts, k.System, k.Tools).change(headTextOf(l.texts, k.TellSystem, k.TellTools))
		n.Text, _, _ = strings.Cut(l.texts.HeaderNote(change), "\n")
		k.Notes, k.Told, k.TellSystem, k.TellTools = append(k.Notes, n), false, nil, nil
	}
	l.head.mu.Lock()
	l.head.kept = &k
	l.head.mu.Unlock()
}

// writeHead keeps k as the session's header file.
func (l *live) writeHead(k *keptHeader) {
	if l.ts == nil || k == nil {
		return
	}
	if data, err := json.Marshal(k); err == nil {
		putHead(headFile(l.ts.Path()), data)
	}
}

// putHead writes a header file. A failure costs only the next session's
// cache, and is not told.
func putHead(path string, data []byte) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

// branchOf copies the conversation of a session into a new one, and the
// header it keeps with it: the server has the copy's beginning as it has the
// original's. The copy has the marks in its own file (marksOf), for it is gone
// on with after the original's is deleted too.
func branchOf(ctx context.Context, store *transcript.Store, ts *transcript.Session) (*transcript.Session, error) {
	copied, err := store.Branch(ts, "")
	if err != nil {
		return nil, err
	}
	if _, err := copied.AppendAll(marksOf(ctx, store, ts)...); err != nil {
		_ = copied.Close()
		return nil, err
	}
	if data, err := os.ReadFile(headFile(ts.Path())); err == nil {
		putHead(headFile(copied.Path()), data)
	}
	return copied, nil
}

// headLevels returns the thinking levels the session's file keeps for a
// model, as its server said them in an earlier run.
func (l *live) headLevels(provider, model string) (levels []string, thinks, ok bool) {
	l.head.mu.Lock()
	defer l.head.mu.Unlock()
	k := l.head.kept
	if k == nil || !k.Steered || k.Provider != provider || k.Model != model {
		return nil, false, false
	}
	return slices.Clone(k.Levels), k.Thinks, true
}

// steered notes the thinking levels a model's server said, to be kept.
func (l *live) steered(provider, model string, levels []string, thinks bool) {
	l.head.mu.Lock()
	defer l.head.mu.Unlock()
	if l.head.steered == nil {
		l.head.steered = map[string]keptLevels{}
	}
	l.head.steered[provider+"/"+model] = keptLevels{levels: slices.Clone(levels), thinks: thinks}
}

// keepHead puts the kept header in force as the session's agent is made,
// before any request: the system prompt and tools of the conversation as
// it was last sent, when the model is the same. With no file, or another
// model, the session's own header is kept from now on.
func (l *live) keepHead() {
	if l.agent == nil {
		return
	}
	m := l.agent.Model()
	l.head.mu.Lock()
	defer l.head.mu.Unlock()
	k := l.head.kept
	if k == nil || !sameModel(k, m) || len(k.System) == 0 {
		l.writeHead(l.freshHead(m, k))
		return
	}
	l.levelsInto(k, m)
	l.agent.SetSystem(k.System)
	l.agent.ShowTools(k.Tools, true)
	l.head.frozen = true
	l.writeHead(k)
}

// settleHead returns the header for the next request, and whether it was
// made new for it: for another model, or for tools that are no longer the
// same to call where the server takes calls only of those it shows. That is
// seen before a request and not as the session opens, since MCP servers
// connect in between. Called with l.head.mu held.
func (l *live) settleHead(m agent.Model) (k *keptHeader, anew bool) {
	k = l.head.kept
	if k != nil && sameModel(k, m) {
		tools := l.agent.Specs()
		if l.head.frozen && (m.ShowsTools || agent.SameCalls(k.Tools, agent.Arrived(k.Tools, tools))) || k.is(l.systemNow(), tools) {
			return k, false
		}
	}
	return l.freshHead(m, k), true
}

// headForReading settles the header for the reading of the conversation that
// a session does by itself (reread.go), which no BeforeRequest moment stands
// before: under another header than the next prompt's it is for nothing.
func (l *live) headForReading() {
	m := l.agent.Model()
	l.head.mu.Lock()
	defer l.head.mu.Unlock()
	if k, anew := l.settleHead(m); anew {
		l.writeHead(k)
	}
}

// sameModel reports whether k was sent to m.
func sameModel(k *keptHeader, m agent.Model) bool {
	return m.Provider != nil && k.Provider == m.Provider.Name() && k.Model == m.Info.ID
}

// is reports whether k is this system prompt and these tools.
func (k *keptHeader) is(system []string, tools []core.ToolSpec) bool {
	return slices.Equal(k.System, system) && agent.SameTools(k.Tools, tools)
}

// freshHead makes the session's own header the kept one, and the agent sends
// it. The notes stay with the conversation, and the thinking levels with the
// model. Called with l.head.mu held.
func (l *live) freshHead(m agent.Model, old *keptHeader) *keptHeader {
	k := &keptHeader{System: slices.Clone(l.systemNow()), Tools: l.agent.Specs()}
	if m.Provider != nil {
		k.Provider, k.Model = m.Provider.Name(), m.Info.ID
	}
	if old != nil {
		k.Notes = old.Notes
		if sameModel(old, m) {
			k.Steered, k.Levels, k.Thinks = old.Steered, old.Levels, old.Thinks
		}
	}
	l.levelsInto(k, m)
	if l.head.frozen {
		l.agent.SetSystem(k.System)
		l.agent.ShowTools(nil, false)
	}
	l.head.frozen = false
	l.head.kept = k
	return k
}

// levelsInto keeps in k the levels this run's server said for m. Called
// with l.head.mu held.
func (l *live) levelsInto(k *keptHeader, m agent.Model) {
	if m.Provider == nil {
		return
	}
	if s, ok := l.head.steered[m.Provider.Name()+"/"+m.Info.ID]; ok {
		k.Steered, k.Levels, k.Thinks = true, slices.Clone(s.levels), s.thinks
	}
}

// headAfresh makes the session's own header the one sent and kept from the
// next request on: after a summary, which spent the cache, and when the
// output style changes the system prompt.
func (l *live) headAfresh() {
	if l.agent == nil {
		return
	}
	m := l.agent.Model()
	l.head.mu.Lock()
	defer l.head.mu.Unlock()
	l.writeHead(l.freshHead(m, l.head.kept))
}

// waitingTools lists the session's tools that its conversation goes without
// until its header is made new (core.ToolSpec.CanWait): with its server, a tool
// is there to call only if the prompt shows it. Called with l.head.mu held.
func (l *live) waitingTools() []core.ToolSpec {
	k := l.head.kept
	if k == nil || !l.head.frozen || l.agent.Model().ShowsTools {
		return nil
	}
	return slices.DeleteFunc(l.agent.Specs(), func(t core.ToolSpec) bool { return !agent.Waits(k.Tools, t) })
}

// headLines is a BeforeRequest moment. It tells the model what holds now
// where it reads something else (news), and a model whose date is pinned what
// day it is once the day has turned, each again when the conversation no
// longer holds it; and the file keeps what the request will send.
func (l *live) headLines(ctx context.Context, info agent.RequestInfo) ([]agent.Part, error) {
	if l.agent == nil {
		return nil, nil
	}
	m := l.agent.Model()
	l.head.mu.Lock()
	defer l.head.mu.Unlock()
	k, changed := l.settleHead(m)
	talk := sync.OnceValue(func() (texts []string) {
		view, _ := l.log.View(ctx)
		for _, msg := range view.Messages {
			for _, b := range msg.Blocks {
				texts = append(texts, b.Text)
			}
		}
		return texts
	})
	var parts []agent.Part
	system, tools := l.systemNow(), l.agent.Specs()
	if len(k.Notes) > 0 || !k.is(system, tools) {
		now := headTextOf(l.texts, system, tools)
		for _, t := range l.waitingTools() {
			now.tools[t.Name] = waitText(t)
		}
		if note := k.news(l.texts, now, talk()); note != "" {
			parts = append(parts, agent.Part{Source: "header", Text: note})
			changed = true
		}
	}
	if m.PinDate {
		today := l.p.now().Local().Format(time.DateOnly)
		if note := l.texts.DayNote(today); today != l.sessionDay() && !slices.Contains(talk(), note) {
			parts = append(parts, agent.Part{Source: "day", Text: note})
		}
	}
	if !k.Steered && m.Provider != nil {
		if s, ok := l.head.steered[m.Provider.Name()+"/"+m.Info.ID]; ok {
			k.Steered, k.Levels, k.Thinks = true, slices.Clone(s.levels), s.thinks
			changed = true
		}
	}
	if changed {
		l.writeHead(k)
	}
	return parts, nil
}

// headText is a system prompt and tools as a model reads them: the passages of
// the one that can be told by themselves (prompt.Passages), and the others as
// JSON, by name, but for those that wait (waitText).
type headText struct {
	passages []string
	tools    map[string]string
}

func headTextOf(texts *prompt.Set, system []string, tools []core.ToolSpec) headText {
	t := headText{texts.Passages(system), map[string]string{}}
	for _, s := range tools {
		t.tools[s.Name] = toolJSON(s)
	}
	return t
}

// goneWords is how many of its first words name a passage that is gone.
const goneWords = 12

// headNote is a note that told the model what holds now: its words (the first
// line of them, which all have, for what gnosh 1.23 to 1.27 told), and what
// they said of the passages of the system prompt, those gone by their first
// words, and of the tools, "" for one taken away.
type headNote struct {
	Text  string            `json:"text"`
	New   []string          `json:"new,omitempty"`
	Gone  []string          `json:"gone,omitempty"`
	Tools map[string]string `json:"tools,omitempty"`
}

// after is what a model reads that reads t and then n: a passage gives way to
// one of n's that begins as it does, and to its first words among those gone.
func (t headText) after(n headNote) headText {
	kept := slices.DeleteFunc(slices.Clone(t.passages), func(p string) bool {
		return beginAs(n.New, p) || slices.Contains(n.Gone, leadWords(p, goneWords))
	})
	tools := maps.Clone(t.tools)
	maps.Copy(tools, n.Tools)
	maps.DeleteFunc(tools, func(_, tool string) bool { return tool == "" })
	return headText{append(kept, n.New...), tools}
}

// change is what a note has to say for a model that reads t to know now, and
// that note but for its words. Passages that begin alike are told together,
// since each of them takes the place of the others (after).
func (t headText) change(now headText) (prompt.HeaderChange, headNote) {
	n := headNote{Tools: map[string]string{}}
	gone := without(t.passages, now.passages)
	differ := append(without(now.passages, t.passages), gone...)
	for _, p := range now.passages {
		if beginAs(differ, p) {
			n.New = append(n.New, p)
		}
	}
	for _, p := range gone {
		if !beginAs(n.New, p) {
			n.Gone = append(n.Gone, leadWords(p, goneWords))
		}
	}
	c := prompt.HeaderChange{Instructions: n.New, Gone: n.Gone}
	for _, name := range slices.Sorted(maps.Keys(now.tools)) {
		tool, was := now.tools[name], t.tools[name]
		switch {
		case was == tool:
			continue
		case !strings.HasPrefix(tool, "{"):
			c.Waiting = append(c.Waiting, tool)
		case !strings.HasPrefix(was, "{"):
			// (New, or it waited until now.)
			c.Tools = append(c.Tools, tool)
		default:
			c.Changed = append(c.Changed, tool)
		}
		n.Tools[name] = tool
	}
	for _, name := range slices.Sorted(maps.Keys(t.tools)) {
		if _, has := now.tools[name]; !has {
			c.Removed = append(c.Removed, name)
			n.Tools[name] = ""
		}
	}
	return c, n
}

// without is list less those.
func without(list, those []string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return slices.Contains(those, s) })
}

// beginAs reports whether one of passages begins with the words that would
// name p among those gone: it is p, as it was or changed.
func beginAs(passages []string, p string) bool {
	lead := strings.Fields(p)
	lead = lead[:min(len(lead), goneWords)]
	return slices.ContainsFunc(passages, func(q string) bool {
		words := strings.Fields(q)
		return len(words) >= len(lead) && slices.Equal(words[:len(lead)], lead)
	})
}

// news is the note to give the model before a request, or "": what holds now
// where the model reads something else, in the header or in a note since. A
// note counts where it stands among the texts of the conversation: a todo
// popped, a slide or a rewind may take it away, and a rewind bring it back.
func (k *keptHeader) news(texts *prompt.Set, now headText, talk []string) string {
	reads, told := headTextOf(texts, k.System, k.Tools), map[string]headNote{}
	for _, n := range k.Notes {
		told[n.Text] = n
	}
	for _, text := range talk {
		n, ok := told[text]
		if !ok {
			line, _, _ := strings.Cut(text, "\n")
			n, ok = told[line]
		}
		if ok {
			reads = reads.after(n)
		}
	}
	change, n := reads.change(now)
	if n.Text = texts.HeaderNote(change); n.Text != "" {
		k.Notes = append(slices.DeleteFunc(k.Notes, func(o headNote) bool { return o.Text == n.Text }), n)
	}
	return n.Text
}

// leadWords is the first n words of s, with "…" when there were more.
func leadWords(s string, n int) string {
	words := strings.Fields(s)
	if len(words) <= n {
		return strings.Join(words, " ")
	}
	return strings.Join(words[:n], " ") + "…"
}

// waitText is what a model is told of a tool that waits: its name, and the
// first sentence of its description.
func waitText(t core.ToolSpec) string {
	what, _, _ := strings.Cut(t.Description, ". ")
	return t.Name + ": " + what
}

// toolJSON writes a tool as a model reads tools: its name, description and
// parameters.
func toolJSON(t core.ToolSpec) string {
	params := json.RawMessage(t.InputSchema)
	if len(params) == 0 || !json.Valid(params) {
		params = json.RawMessage(`{"type":"object"}`)
	}
	data, err := json.Marshal(struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters"`
	}{t.Name, t.Description, params})
	if err != nil {
		return t.Name
	}
	return string(data)
}
