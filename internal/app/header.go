package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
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
// (spec/DECISIONS.md item 482). A server that can show one list of tools
// and take calls from another (Model.ShowsTools) keeps the tools too, and
// a tool added since is called all the same; with another server the
// header is made new when the tools differ, since it changes anyway. A
// summary, another model or another output style makes the header new: the
// conversation is read again then whatever is kept. The file also keeps the
// thinking levels learned of the model, so that a session opened again
// does not ask its server again, nor fall back to on and off for its whole
// life when the server is slow to say (steeredLevels).

// keptHeader is the file: header.json in the session's own folder.
type keptHeader struct {
	// Provider and Model name the model the header was sent to.
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// System and Tools are the header as the conversation was last sent
	// it: the system prompt in parts, and the tools the prompt shows.
	System []string        `json:"system"`
	Tools  []core.ToolSpec `json:"tools"`
	// TellSystem and TellTools are what the model was last told holds
	// now, in a note (HeaderNote), when Told is set; else the header's own.
	Told       bool            `json:"told,omitempty"`
	TellSystem []string        `json:"tellSystem,omitempty"`
	TellTools  []core.ToolSpec `json:"tellTools,omitempty"`
	// Levels and Thinks are the model's thinking levels as its server
	// said them, when Steered is set.
	Steered bool     `json:"steered,omitempty"`
	Levels  []string `json:"levels,omitempty"`
	Thinks  bool     `json:"thinks,omitempty"`
	// Day is the last day the model was told, for a model whose chat
	// template is told the day the session began (Model.PinDate).
	Day string `json:"day,omitempty"`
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

// headFile is where a session keeps its header: header.json in the folder
// beside its session file, where its checkpoints are.
func (l *live) headFile() string {
	if l.ts == nil {
		return ""
	}
	return filepath.Join(strings.TrimSuffix(l.ts.Path(), ".jsonl"), "header.json")
}

// readHead reads the session's kept header, if it has one, as the session
// opens: before its models are made, which take its thinking levels.
func (l *live) readHead() {
	path := l.headFile()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var k keptHeader
	if json.Unmarshal(data, &k) != nil {
		return
	}
	l.head.mu.Lock()
	l.head.kept = &k
	l.head.mu.Unlock()
}

// writeHead keeps k as the session's header file. A failure costs only the
// next session's cache, and is not told.
func (l *live) writeHead(k *keptHeader) {
	path := l.headFile()
	if path == "" || k == nil {
		return
	}
	data, err := json.Marshal(k)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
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
	cur, tools := l.systemNow(), l.agent.Specs()
	l.head.mu.Lock()
	defer l.head.mu.Unlock()
	k := l.head.kept
	if k == nil || !sameModel(k, m) || len(k.System) == 0 {
		k = l.freshHead(m, cur, tools, k)
		l.writeHead(k)
		return
	}
	l.levelsInto(k, m)
	sameSystem, sameTools := slices.Equal(k.System, cur), agent.SameTools(k.Tools, tools)
	switch {
	case sameSystem && sameTools:
	case !sameTools && !m.ShowsTools:
		// The server shows the tools the session has: the header changes
		// with them, and is made new now.
		k.System, k.Tools, k.Told, k.TellSystem, k.TellTools = slices.Clone(cur), slices.Clone(tools), false, nil, nil
	default:
		if !sameSystem {
			l.agent.SetSystem(k.System)
		}
		if !sameTools {
			l.agent.ShowTools(k.Tools, true)
		}
		l.head.frozen = true
	}
	l.writeHead(k)
}

// sameModel reports whether k was sent to m.
func sameModel(k *keptHeader, m agent.Model) bool {
	return m.Provider != nil && k.Provider == m.Provider.Name() && k.Model == m.Info.ID
}

// freshHead makes the session's own header the kept one: the agent sends
// it, and the model has been told nothing besides. The day already told
// stays (a summary leaves the date note where it was). Called with
// l.head.mu held.
func (l *live) freshHead(m agent.Model, system []string, tools []core.ToolSpec, old *keptHeader) *keptHeader {
	k := &keptHeader{System: slices.Clone(system), Tools: slices.Clone(tools)}
	if m.Provider != nil {
		k.Provider, k.Model = m.Provider.Name(), m.Info.ID
	}
	if old != nil && sameModel(old, m) {
		k.Day = old.Day
	}
	l.levelsInto(k, m)
	if l.head.frozen && l.agent != nil {
		l.agent.SetSystem(system)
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
	l.writeHead(l.freshHead(m, l.systemNow(), l.agent.Specs(), l.head.kept))
}

// headLines is a BeforeRequest moment. A session whose conversation keeps
// an older header tells the model, once, what holds now where the
// session's own differs from what it was last told; a model whose date is
// pinned is told the date when the day turns; and the file keeps what the
// request will send. Another model than the header's makes it new.
func (l *live) headLines(ctx context.Context, info agent.RequestInfo) ([]agent.Part, error) {
	if l.agent == nil {
		return nil, nil
	}
	m := l.agent.Model()
	cur, tools := l.systemNow(), l.agent.Specs()
	l.head.mu.Lock()
	defer l.head.mu.Unlock()
	k := l.head.kept
	changed := false
	switch {
	case k == nil || !sameModel(k, m):
		// A new model reads the conversation whole anyway.
		k, changed = l.freshHead(m, cur, tools, k), true
	case l.head.frozen && !m.ShowsTools && !agent.SameTools(k.Tools, tools):
		// The tools changed under a server that shows the session's own:
		// the header changes anyway, so all of it is made new.
		k, changed = l.freshHead(m, cur, tools, k), true
	case !l.head.frozen:
		// The session's own header is sent: kept as it is now.
		if !slices.Equal(k.System, cur) || !agent.SameTools(k.Tools, tools) {
			k.System, k.Tools, k.Told, k.TellSystem, k.TellTools = slices.Clone(cur), slices.Clone(tools), false, nil, nil
			changed = true
		}
	}
	var parts []agent.Part
	if l.head.frozen {
		toldSystem, toldTools := k.System, k.Tools
		if k.Told {
			toldSystem, toldTools = k.TellSystem, k.TellTools
		}
		if !m.ShowsTools {
			toldTools = tools // the header shows them as they are
		}
		if note := l.texts.HeaderNote(headerChange(toldSystem, cur, toldTools, tools)); note != "" {
			parts = append(parts, agent.Part{Source: "header", Text: note})
			k.Told, k.TellSystem, k.TellTools = true, slices.Clone(cur), slices.Clone(tools)
			changed = true
		}
	}
	if m.PinDate {
		today := l.p.now().Local().Format(time.DateOnly)
		last := k.Day
		if last == "" {
			last = l.sessionDay()
		}
		if today != last {
			parts = append(parts, agent.Part{Source: "day", Text: l.texts.DayNote(today)})
		}
		if k.Day != today {
			k.Day, changed = today, true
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

// headerChange is what holds now where the session's own system prompt
// and tools differ from those the model was last told: the paragraphs that
// are new or changed and the first words of those gone, the tools new,
// changed and taken away.
func headerChange(toldSystem, system []string, toldTools, tools []core.ToolSpec) prompt.HeaderChange {
	var c prompt.HeaderChange
	before, now := paragraphs(toldSystem), paragraphs(system)
	for _, p := range now {
		if !slices.Contains(before, p) {
			c.Instructions = append(c.Instructions, p)
		}
	}
	for _, p := range before {
		if !slices.Contains(now, p) {
			c.Gone = append(c.Gone, leadWords(p, 12))
		}
	}
	old := map[string]core.ToolSpec{}
	for _, t := range toldTools {
		old[t.Name] = t
	}
	have := map[string]bool{}
	for _, t := range tools {
		have[t.Name] = true
		was, ok := old[t.Name]
		switch {
		case !ok:
			c.Tools = append(c.Tools, toolJSON(t))
		case !agent.SameTools([]core.ToolSpec{was}, []core.ToolSpec{t}):
			c.Changed = append(c.Changed, toolJSON(t))
		}
	}
	for _, t := range toldTools {
		if !have[t.Name] {
			c.Removed = append(c.Removed, t.Name)
		}
	}
	return c
}

// paragraphs splits a system prompt into its paragraphs, trimmed, the
// empty ones left out.
func paragraphs(parts []string) []string {
	var out []string
	for _, part := range parts {
		for _, p := range strings.Split(part, "\n\n") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// leadWords is the first n words of s, with "…" when there were more.
func leadWords(s string, n int) string {
	words := strings.Fields(s)
	if len(words) <= n {
		return strings.Join(words, " ")
	}
	return strings.Join(words[:n], " ") + "…"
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
