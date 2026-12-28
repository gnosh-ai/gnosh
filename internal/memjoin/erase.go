package memjoin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file follows an erasure in mem (mem.md section 16). When mem has
// forgotten something or redacted a secret, by the agent's call or by the
// person's /mem, gnosh takes the erased text out of its own copies of
// mem's text, in every session of the project: the hidden parts stored
// after a prompt (the digest, what was recalled, the lines), a summary, a
// goal's binding, a task list, and the frames' own titles and results.
//
// What the person saw stays as it was: what they typed, the model's
// replies, tool calls and their results. Those still reach the model in
// their session, so the sessions that still show a redacted secret are
// named. A search of past chats (chats.go) passes over the messages that
// tell of what was erased, which are listed for it by their ids
// (transcript.Store.PassOver).
//
// The erasure holds the very text erased. It is handed from function to
// function here and to transcript.Redact, kept in memory while the session
// is open (saidErased), and given to nothing else: it is never logged, never
// put in an error, and never written anywhere.

// scrubbed is what following an erasure came to.
type scrubbed struct {
	// files is how many session files were written again.
	files int
	// shown names the sessions whose visible messages still hold a
	// redacted secret.
	shown []string
	// left names the sessions that are open in another gnosh, or cannot be
	// written, whose copies could not be touched.
	left []string
	// unlisted is why the messages that tell of it could not be listed for
	// a search of past chats to pass over.
	unlisted error
}

// onMemErased is the tools' OnMemErased slot: a kept call of the agent
// erased something.
func (j *join) onMemErased(ctx context.Context, _ string, e gnovm.MemErasure) {
	j.tell(agent.LevelWarning, "mem", j.scrub(ctx, e).told())
}

// saidErased is told each entry the loop has stored. What tells again of
// something erased since the session was opened ("I have forgotten that …"), by a
// call of its own, a sub-agent's or the person's /mem, is listed with what was
// said of it before, until they say a forgotten thing again themselves: from then
// on it is new.
func (j *join) saidErased(e agent.Entry, written []transcript.Entry) {
	var ids []string
	j.mu.Lock()
	j.erased = slices.DeleteFunc(j.erased, func(sc *scrubber) bool {
		sc.shown, sc.tells = false, nil
		for i := range written {
			sc.visible(&written[i])
		}
		if e.Typed() && !sc.shown && len(sc.tells) > 0 {
			return true
		}
		ids = append(ids, sc.tells...)
		return false
	})
	j.mu.Unlock()
	if len(ids) > 0 {
		j.tell(agent.LevelWarning, "mem", scrubbed{unlisted: j.theirChats().PassOver(ids)}.told())
	}
}

// told is what the person is told after an erasure, or "" when there is
// nothing to tell.
func (s scrubbed) told() string {
	var parts []string
	if n := len(s.shown); n > 0 {
		parts = append(parts, fmt.Sprintf("what you saw of it is still in %d session(s), %s, and reaches the model again in them: start a new session, or delete those", n, quoted(s.shown)))
	}
	if n := len(s.left); n > 0 {
		// What follows an erasure may have been a forget, or the agent's
		// own call, and neither can be typed again: mem no longer knows
		// the name. /mem redact with the text reaches those copies after
		// any of them.
		parts = append(parts, fmt.Sprintf("%d session(s) are open in another gnosh or cannot be written, %s, so gnosh's own copies in them were left as they are: to take a text out of them too, close them and run /mem redact with that text", n, quoted(s.left)))
	}
	if s.unlisted != nil {
		parts = append(parts, fmt.Sprintf("a search of past chats may still find what was said of it, for that could not be noted (%v)", s.unlisted))
	}
	return strings.Join(parts, "; ")
}

// quoted writes names in quotes, joined by commas.
func quoted(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = fmt.Sprintf("%q", n)
	}
	return strings.Join(out, ", ")
}

// scrub takes what e erased out of gnosh's own copies of mem's text in
// every session of the project, and in those of other projects that were
// shown some, and lists the messages that tell of it: in other projects'
// sessions, those that hold a redacted secret.
func (j *join) scrub(ctx context.Context, e gnovm.MemErasure) scrubbed {
	var out scrubbed
	if len(e.Texts) == 0 && len(e.Names) == 0 && len(e.Renamed) == 0 {
		return out
	}
	if j.s.Sessions == nil {
		return out
	}
	// (Of two that rewrite one file at once, one would find it locked.)
	j.p.erasing.Lock()
	defer j.p.erasing.Unlock()
	store := j.theirChats()
	files, _ := filepath.Glob(filepath.Join(store.Dir, "projects", "*", "*.jsonl"))
	if own := j.s.Sessions.Dir; own != store.Dir {
		its, _ := filepath.Glob(filepath.Join(own, "projects", "*", "*.jsonl"))
		files = append(files, its...)
	}
	sort.Strings(files)
	mine := j.vms.MemStatusPath(j.project)
	same := map[string]bool{"": false}
	elsewhere := append(e.SecretForms(), gnovm.FarHead)
	var tells []string
	for _, path := range files {
		id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
		// A session is this project's when the mem of a folder it was in is
		// this mem: the sessions of a repository's subfolders and worktrees
		// share one.
		belongs := slices.ContainsFunc(store.Folders(ctx, path), func(dir string) bool {
			if _, known := same[dir]; !known {
				same[dir] = j.vms.MemStatusPath(dir) == mine
			}
			return same[dir]
		})
		// Another project's session is gone through when mem's search showed
		// it some of other projects (reach.go), or it may hold a secret.
		if !belongs && !transcript.HoldsAny(path, elsewhere) {
			continue
		}
		sc := &scrubber{e: e, far: !belongs}
		var changed int
		var err error
		if open := j.p.open(id); open == nil {
			changed, err = store.Redact(ctx, path, sc.edit)
		} else {
			if belongs {
				open.takeOut(e)
			}
			changed, err = open.ts.Redact(sc.edit)
			open.show()
		}
		switch {
		case err != nil:
			// Its writer is another gnosh, as a rule. The file is read, to
			// say whether anything of what was erased is in it.
			if held := sc.look(ctx, store, path); held {
				out.left = append(out.left, sc.name(id))
			}
		case changed > 0:
			out.files++
		}
		if sc.shown {
			out.shown = append(out.shown, sc.name(id))
		}
		tells = append(tells, sc.tells...)
	}
	out.unlisted = store.PassOver(tells)
	return out
}

// takeOut takes what e erased out of the goal's binding, the task list and the
// person's asks as the open session holds them, which its file may have only
// later, and has saidErased look for it from now on.
func (j *join) takeOut(e gnovm.MemErasure) {
	sc := &scrubber{e: e}
	j.mu.Lock()
	sc.binding(&j.goal.raw)
	j.tasks.list, _ = scrubTasks(j.tasks.list, e)
	j.asks.open, _ = sc.records(j.asks.open)
	j.asks.look, _ = sc.records(j.asks.look)
	j.erased = append(j.erased, sc)
	j.mu.Unlock()
}

// scrubber is the edit a redaction is given: it takes what was erased out
// of the entries that are gnosh's own copies of mem's text, and notes
// what it sees of the session on the way.
type scrubber struct {
	e gnovm.MemErasure
	// tellsOf is e's Teller, once it was asked for.
	tellsOf func(text string) bool
	// far is that the session is another project's: its own mem's text is not
	// what was erased.
	far bool
	// shown says a visible message holds a redacted secret, and held that
	// one of gnosh's own copies holds something that was erased. tells are
	// the ids of what the person saw that tells of what was erased.
	shown bool
	held  bool
	tells []string
	// title is the session's name and prompt the first thing the person
	// typed in it.
	title  string
	user   bool
	prompt string
}

// name is what a session is called for a person: its title, else the
// start of its first prompt, else the start of its id. A title or a prompt
// may itself hold what was erased, so it is named without it: the person
// is told which session it is, and not the text again.
func (sc *scrubber) name(id string) string {
	if title := strings.TrimSpace(sc.e.Scrub(sc.title)); title != "" {
		return title
	}
	// The whole prompt first, and then its start: a text cut short by the
	// clipping would no longer be found.
	if start := clipText(firstLine(sc.e.Scrub(sc.prompt)), 60); start != "" {
		return start
	}
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// text takes what was erased out of s and reports whether that changed
// it.
func (sc *scrubber) text(s *string) bool {
	if *s == "" {
		return false
	}
	out := sc.e.Scrub(*s)
	if out == *s {
		return false
	}
	*s = out
	return true
}

// secret reports whether blocks hold a secret that was redacted.
func (sc *scrubber) secret(blocks []core.Block) bool {
	return slices.ContainsFunc(blocks, func(b core.Block) bool {
		var input any
		_ = json.Unmarshal(b.Input, &input)
		return sc.e.SecretIn(b.Text) || sc.e.SecretIn(fmt.Sprint(input)) || sc.secret(b.Content)
	})
}

// visible looks at what the person saw, a message or the session's title: it is
// left as it is, a redacted secret in it is noted, and so is what of it a
// search of past chats would show and tells of what was erased. In another
// project's session a secret alone does.
func (sc *scrubber) visible(en *transcript.Entry) {
	if len(sc.e.Secrets()) > 0 && (sc.e.SecretIn(en.Title) || sc.secret(en.Message.Blocks)) {
		sc.shown = true
	}
	if sc.tellsOf == nil {
		sc.tellsOf = sc.e.Teller()
	}
	if slices.ContainsFunc(passagesOf(en), func(p passage) bool {
		return sc.e.SecretIn(p.text) || !sc.far && sc.tellsOf(p.text)
	}) {
		sc.tells = append(sc.tells, en.UUID)
	}
}

// edit is the function handed to transcript.Redact.
func (sc *scrubber) edit(en *transcript.Entry) bool {
	if sc.far && (en.Type == transcript.TypeFrame || en.Type == transcript.TypeMeta || en.Type == saidEntry) {
		return false
	}
	changed := false
	switch en.Type {
	case transcript.TypeTitle:
		if en.Title != "" && (en.Source == transcript.SourceUser || !sc.user) {
			sc.title, sc.user = en.Title, en.Source == transcript.SourceUser
		}
		sc.visible(en)
		return false
	case transcript.TypeAssistant:
		sc.visible(en)
		return false
	case transcript.TypeUser:
		if en.Source == transcript.SourcePrompt || en.Source == transcript.SourceToolResults {
			if en.Source == transcript.SourcePrompt && sc.prompt == "" {
				sc.prompt = en.Message.Text()
			}
			sc.visible(en)
			return false
		}
		// A hidden part: the digest, what was recalled, a line, a
		// reminder, a goal's directive, what a hook added.
		for i := range en.Message.Blocks {
			// (The head of what was found elsewhere stays: the harness knows the
			// part by it.)
			b := &en.Message.Blocks[i]
			text, found := strings.CutPrefix(b.Text, app.ElsewhereHead)
			switch {
			case sc.far && !found || !sc.text(&text):
				continue
			case found:
				text = app.ElsewhereHead + text
			}
			b.Text, changed = text, true
		}
	case transcript.TypeSummary:
		if sc.far {
			// (Its own todos may have the names of those forgotten.)
			all := sc.e
			sc.e = gnovm.MemErasure{Texts: all.Texts}
			defer func() { sc.e = all }()
		}
		changed = sc.text(&en.Summary)
	case transcript.TypeFrame:
		if sc.text(&en.Label) {
			changed = true
		}
		if sc.text(&en.Result) {
			changed = true
		}
		if name := renamed(sc.e, en.Frame); name != en.Frame {
			en.Frame, changed = name, true
		}
		// A move's entry names its todo twice: by the id it had, and by
		// the one it has.
		if en.Op == transcript.OpMove {
			if name := renamed(sc.e, en.To); name != en.To {
				en.To, changed = name, true
			}
		}
	case transcript.TypeMeta:
		switch en.Key {
		case metaGoal:
			changed = sc.binding(&en.Value)
		case metaTasks:
			changed = sc.tasks(&en.Value)
		case metaAsks:
			changed = sc.asks(&en.Value)
		default:
			return false
		}
	default:
		// A line gnosh said for itself about mem is a copy of mem's text
		// too, and the one copy that is neither sent to a model nor
		// something the person typed.
		if sc.said(en) {
			sc.held = true
			return true
		}
		return false
	}
	// What the loop keeps beside such an entry (a summary's own blocks)
	// is a copy of the same text; beside a hidden part it is gnosh's own words.
	if en.Type != transcript.TypeUser {
		for name, raw := range en.Extra {
			if out, ok := sc.raw(raw); ok {
				en.Extra[name], changed = out, true
			}
		}
	}
	if changed {
		sc.held = true
	}
	return changed
}

// How a line gnosh said for itself is kept in a session's file, as the
// wiring writes it: an entry of this type, whose Extra holds the loop's own
// fields under this key. Who said the line is one of those fields, and its
// text another.
const (
	saidEntry transcript.EntryType = "notice"
	loopKey   string               = "loop"
)

// said takes what was erased out of a line gnosh said for itself about
// mem or about a goal (a todo that is due, a rule that was set, a pop, a
// goal's verdict), and reports whether that changed it. Only the line's
// text is gone through: the loop's other fields are words of gnosh's own,
// which an erased text must not be able to change. A line that came from
// anywhere else is not mem's text, and is left as it is.
func (sc *scrubber) said(en *transcript.Entry) bool {
	if en.Type != saidEntry {
		return false
	}
	var loop map[string]json.RawMessage
	if json.Unmarshal(en.Extra[loopKey], &loop) != nil {
		return false
	}
	var kind, src, text string
	if json.Unmarshal(loop["kind"], &kind) != nil || kind != string(saidEntry) {
		return false
	}
	if json.Unmarshal(loop["src"], &src) != nil || (src != "mem" && src != "goal") {
		return false
	}
	if json.Unmarshal(loop["text"], &text) != nil || !sc.text(&text) {
		return false
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(text) != nil {
		return false
	}
	loop["text"] = bytes.TrimRight(buf.Bytes(), "\n")
	out, err := json.Marshal(loop)
	if err != nil {
		return false
	}
	en.Extra[loopKey] = out
	return true
}

// renamed returns the name a todo goes by after the erasure.
func renamed(e gnovm.MemErasure, name string) string {
	for old, now := range e.Renamed {
		switch {
		case name == old:
			return now
		case strings.HasPrefix(name, old+"/"):
			return now + name[len(old):]
		}
	}
	return name
}

// binding takes what was erased out of a goal's binding as it is stored:
// a renamed todo is bound under its new name, and the condition, the
// title, the last verdict and what was last asked lose the erased text.
func (sc *scrubber) binding(value *string) bool {
	var b gnovm.GoalBinding
	if *value == "" || json.Unmarshal([]byte(*value), &b) != nil {
		return false
	}
	changed := false
	if name := renamed(sc.e, b.Name); name != b.Name {
		b.Name, changed = name, true
	}
	for _, s := range []*string{&b.Condition, &b.Title, &b.Verdict, &b.Asked} {
		if sc.text(s) {
			changed = true
		}
	}
	if changed {
		*value = encodeGoal(b)
	}
	return changed
}

// asks takes what was erased out of the person's asks as they are kept. A
// book kept in a shape this build does not read loses the erased text string
// by string.
func (sc *scrubber) asks(value *string) bool {
	var b askBook
	if *value == "" || json.Unmarshal([]byte(*value), &b) != nil {
		out, changed := sc.raw(json.RawMessage(*value))
		if changed {
			*value = string(out)
		}
		return changed
	}
	open, was := sc.records(b.Open)
	look, had := sc.records(b.Look)
	if !was && !had {
		return false
	}
	b.Open, b.Look = open, look
	raw, err := json.Marshal(b)
	if err != nil {
		return false
	}
	*value = string(raw)
	return true
}

// records takes what was erased out of asks, and reports whether that changed
// any: one whose todo was forgotten goes whole, since its words are what was
// forgotten, even where a message of several lines does not hold its title as
// such; the others lose the erased text from their words and from what the
// check found.
func (sc *scrubber) records(asks []askRecord) ([]askRecord, bool) {
	changed := false
	out := asks[:0:0]
	for _, r := range asks {
		name := renamed(sc.e, r.Name)
		if slices.Contains(sc.e.Names, r.Name) || strings.HasPrefix(name, "forgotten-") {
			changed = true
			continue
		}
		if name != r.Name {
			r.Name, changed = name, true
		}
		for _, s := range []*string{&r.Words, &r.Label, &r.Found} {
			if sc.text(s) {
				changed = true
			}
		}
		out = append(out, r)
	}
	return out, changed
}

// tasks takes what was erased out of a task list as it is kept. A list
// kept in a shape this build does not read loses the erased text all the
// same, string by string: an erasure must not depend on which build wrote
// the file.
func (sc *scrubber) tasks(value *string) bool {
	if *value == "" {
		return false
	}
	list, ok := decodeTasks(*value)
	if !ok {
		out, changed := sc.raw(json.RawMessage(*value))
		if changed {
			*value = string(out)
		}
		return changed
	}
	out, changed := scrubTasks(list, sc.e)
	if !changed {
		return false
	}
	*value = encodeTasks(out)
	return true
}

// raw takes what was erased out of every string of a JSON value, and
// reports whether that changed it.
func (sc *scrubber) raw(raw json.RawMessage) (json.RawMessage, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return nil, false
	}
	changed := false
	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case string:
			if sc.text(&x) {
				changed = true
			}
			return x
		case []any:
			for i := range x {
				x[i] = walk(x[i])
			}
		case map[string]any:
			for k := range x {
				x[k] = walk(x[k])
			}
		}
		return v
	}
	v = walk(v)
	if !changed {
		return nil, false
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return nil, false
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), true
}

// look reads a session file that cannot be written, and reports whether
// one of gnosh's own copies in it holds something that was erased. What
// it sees of the session's visible messages is noted as edit notes it.
func (sc *scrubber) look(ctx context.Context, store *transcript.Store, path string) bool {
	s, err := store.OpenPath(ctx, path, true)
	if err != nil {
		return false
	}
	defer s.Close()
	for _, en := range s.Entries() {
		// edit is given a copy, as Redact gives it one: what it changes
		// here is thrown away.
		c := en
		c.Message.Blocks = cloneBlocks(en.Message.Blocks)
		c.Extra = cloneExtra(en.Extra)
		sc.edit(&c)
	}
	return sc.held
}

func cloneBlocks(blocks []core.Block) []core.Block {
	if blocks == nil {
		return nil
	}
	out := append([]core.Block(nil), blocks...)
	for i := range out {
		out[i].Content = cloneBlocks(out[i].Content)
	}
	return out
}

func cloneExtra(extra map[string]json.RawMessage) map[string]json.RawMessage {
	if extra == nil {
		return nil
	}
	out := make(map[string]json.RawMessage, len(extra))
	for k, v := range extra {
		out[k] = v
	}
	return out
}
