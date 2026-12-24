package app

import (
	"bytes"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/permission"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/tools/shelltool"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// What mem's search finds in the person's notes and their other projects
// (the option memReads; spec/DECISIONS.md item 496) is shown to models of
// their own machine or network, and to a hosted one only when the option
// says so. A conversation that was shown some may still come to a hosted
// model: by /model, a session resumed with another model, a fallback, a
// sub-agent with a model of its own. So each thing shown is marked where it
// comes in: the part a prompt brought, by how it begins, and the result of a
// call (core.MetaPrivate), mem's own or one that read a note without a
// question. No request to a hosted model holds a marked thing (withhold).
// What the models wrote of them cannot be told from the rest: the person is
// asked before that goes (inboxgate.go).

const (
	// ElsewhereHead begins the part of a prompt that shows what mem's search
	// found outside the project.
	ElsewhereHead = "<mem>\nFrom outside this project's mem"

	// metaSubShown is the key of the meta entries that say a sub-agent of the
	// session was shown something marked: its report is its own words.
	metaSubShown = "subAgentShownPrivate"

	// notesLayer names the layer of allow rules letNotesBeRead adds.
	notesLayer = "the notes mem's search reads (memReads)"
)

// isPrivate reports whether an entry of the file holds anything marked.
func isPrivate(te *transcript.Entry) bool {
	if te.Type == transcript.TypeMeta {
		return te.Key == metaSubShown
	}
	return slices.ContainsFunc(te.Message.Blocks, isElsewhere) || privateResult(te)
}

// isElsewhere reports whether a block is the part of a prompt that shows
// what mem's search found outside the project.
func isElsewhere(b core.Block) bool {
	return b.Type == core.BlockText && strings.HasPrefix(b.Text, ElsewhereHead)
}

// privateResult reports whether an entry of the file is a marked result.
func privateResult(te *transcript.Entry) bool {
	if !bytes.Contains(te.Extra[loopExtra], []byte(core.MetaPrivate)) {
		return false
	}
	f, _ := loopOf(te)
	return f.Kind == agent.EntryResult && f.Meta[core.MetaPrivate] == true
}

// restOf is where more of what a marked result shows may be read: the file its
// output went to, and the command in the background that still writes it. Of
// a sub-agent's, the session's file keeps it as metaSubShown's values.
func restOf(te *transcript.Entry) []string {
	if te.Type == transcript.TypeMeta && te.Key == metaSubShown {
		return []string{te.Value}
	}
	if !privateResult(te) {
		return nil
	}
	f, _ := loopOf(te)
	var rest []string
	for _, key := range []string{"persistedOutputPath", "backgroundTaskId"} {
		if s, _ := f.Meta[key].(string); s != "" {
			rest = append(rest, s)
		}
	}
	return rest
}

// shownPrivate reports whether the conversation was shown anything marked,
// or one of its sub-agents was.
func (l *sessionLog) shownPrivate() bool { return l != nil && l.private.Load() }

// withhold takes what is marked out of a request to a hosted model: a line
// stands in its place.
func (l *sessionLog) withhold(req *core.Request) {
	if !l.shownPrivate() {
		return
	}
	results := map[string]bool{}
	entries := l.ts.Entries()
	for i := range entries {
		if te := &entries[i]; privateResult(te) {
			for _, b := range te.Message.Blocks {
				results[b.ToolUseID] = b.Type == core.BlockToolResult
			}
		}
	}
	for _, m := range req.Messages {
		for i := range m.Blocks {
			switch b := &m.Blocks[i]; {
			case isElsewhere(*b):
				b.Text = prompt.PrivateWithheld
			case b.Type == core.BlockToolResult && results[b.ToolUseID]:
				b.Content = []core.Block{core.Text(prompt.PrivateWithheld)}
			}
		}
	}
}

// subWasShown marks the session's own conversation: a sub-agent of it was
// shown something marked, and reports to it. rest is where more of it is.
func (l *live) subWasShown(rest []string) {
	l.subShown.Do(func() { rest = append(rest, "yes") })
	for _, s := range rest {
		l.log.private.Store(true)
		if _, err := l.ts.Append(transcript.MetaEntry(metaSubShown, s)); err != nil {
			l.flog.logf("private", "that a sub-agent was shown the person's notes could not be kept in the session's file: %v", err)
		}
	}
}

// hostedOf names a model that is not on the person's own machine or network
// and is sent what the agent of that id ("" for the session's own) reads; ""
// when there is none.
func (l *live) hostedOf(id string) string {
	if id == "" {
		return l.hosted()
	}
	l.subMu.Lock()
	var sub *subSession
	for s := range l.subs {
		if s.id == id {
			sub = s
		}
	}
	l.subMu.Unlock()
	if sub == nil {
		return "a sub-agent's model, not known,"
	}
	return sub.hosted()
}

// hosted is hostedOf for a sub-agent: its own model, those of the
// sub-agents it works for, which read its report, and the session's.
func (s *subSession) hosted() string {
	for o := s; o != nil; o = o.owner {
		if o.agent == nil {
			return "a sub-agent's model, not known yet,"
		}
		if m := o.agent.Model(); !m.Local {
			return "a sub-agent's model, " + oneLine(m.Info.ID, 80) + ","
		}
	}
	return s.l.hosted()
}

// letNotesBeRead has the engine let reads of the folders of notes that mem's
// search shows paragraphs of (the option memReads) run without a question;
// judge says for whom that counts.
func (l *live) letNotesBeRead() {
	if l.engine == nil || l.cfg == nil {
		return
	}
	var folders []string
	for _, it := range l.cfg.Options.MemReads {
		if filepath.IsAbs(it.V) {
			folders = append(folders, it.V)
		}
	}
	if len(folders) == 0 {
		return
	}
	var rules []string
	for _, p := range append(folders, realPaths(folders)...) {
		rules = append(rules, "Read(/"+permission.EscapePath(filepath.ToSlash(p))+"/**)")
	}
	if err := l.engine.AddLayer(permission.Layer{Scope: permission.ScopeSession, Name: notesLayer, Allow: rules}); err != nil {
		l.flog.logf("permission", "the rules %v could not be added (%v); reading a note will ask", rules, err)
		return
	}
	l.notesOpen = true
}

// realPaths is where the links of folders lead, those that lead elsewhere. A
// folder that is not found within a second is on a disk that does not
// answer, and nothing waits for it.
func realPaths(folders []string) []string {
	found := make(chan string, len(folders))
	for _, dir := range folders {
		go func() {
			real, err := filepath.EvalSymlinks(dir)
			if err != nil || real == dir {
				real = ""
			}
			found <- real
		}()
	}
	var out []string
	late := time.After(time.Second)
	for range folders {
		select {
		case real := <-found:
			if real != "" {
				out = append(out, real)
			}
		case <-late:
			return out
		}
	}
	return out
}

// judge is what the rules and the mode say of a call of the agent of that id
// ("" for the session's own), with what it reaches (reach), and whether its
// result is to be marked. A call that runs only because it reads notes
// (letNotesBeRead) is marked; it is judged without that when a hosted model
// would be sent what it reads, or when that would not come back as the call's
// own result. One that reads the rest of what a marked result shows is marked
// too, whoever lets it run, and is refused to a hosted model.
func (l *live) judge(who, cwd string, call core.ToolCall, action core.Action) (d permission.Decision, private bool) {
	if call.Name == shelltool.MonitorName {
		return l.judgeUnmarked(who, cwd, call, action), false
	}
	d = l.judgeWithout("", who, cwd, call, action)
	if rest := l.readsRest(who, cwd, call, action); rest != "" {
		if call.Name != shelltool.StopName && l.closedTo(who) {
			return l.restClosed(who, rest), false
		}
		return d, true
	}
	if d.Behavior != permission.Allow || !l.notesOpen {
		return d, false
	}
	without := l.judgeWithout(notesLayer, who, cwd, call, action)
	if without.Behavior == permission.Allow || l.closedTo(who) || !l.engine.Looks(who, cwd, call.Name, call, action).Reader {
		return without, false
	}
	return d, true
}

// closedTo reports whether what is marked is not for the agent of that id: a
// hosted model would be sent it.
func (l *live) closedTo(who string) bool {
	return !l.cfg.Options.ReadsHosted() && l.hostedOf(who) != ""
}

// judgeUnmarked is judge for what comes into the conversation as no result of
// a call of its own, where nothing would mark it: what a Monitor passes on,
// what a command of a skill or of a todo's check prints, a file given back after
// a summary. The notes are not open to it, nor is the rest of a marked result.
func (l *live) judgeUnmarked(who, cwd string, call core.ToolCall, action core.Action) permission.Decision {
	if rest := l.readsRest(who, cwd, call, action); rest != "" && !l.cfg.Options.ReadsHosted() {
		return l.restClosed(who, rest)
	}
	return l.judgeWithout(notesLayer, who, cwd, call, action)
}

// restClosed refuses the agent of that id a call that reads rest, the rest of
// a marked result.
func (l *live) restClosed(who, rest string) permission.Decision {
	then := "Read it with the Read tool."
	if l.closedTo(who) {
		then = "Go on without it, or ask the user for what you need of it."
	}
	return permission.Decision{Behavior: permission.Deny, Reason: "This reads " + rest + ", the rest of a result that is held back from hosted models: it is from the user's notes or another project of theirs. " + then}
}

// judgeWithout is judge as it would be without the layer of rules of that
// name.
func (l *live) judgeWithout(layer, who, cwd string, call core.ToolCall, action core.Action) permission.Decision {
	return l.reach(layer, who, cwd, call, action, l.engine.DecideWithout(layer, who, cwd, call.Name, call, action))
}

// readsRest names what a call reads of the rest of what a marked result shows
// (restOf); "" for nothing. A call that names the file counts, whatever it does
// with it, and so does one that reads all of a folder it is in.
func (l *live) readsRest(who, cwd string, call core.ToolCall, action core.Action) string {
	if !l.log.shownPrivate() {
		return ""
	}
	var rest []string
	entries := l.ts.Entries()
	for i := range entries {
		rest = append(rest, restOf(&entries[i])...)
	}
	if len(rest) == 0 {
		return ""
	}
	reads := func(s string) bool { return strings.Contains(string(call.Input), strconv.Quote(s)) } // a command, by its id
	if call.Name != shelltool.OutputName && call.Name != shelltool.StopName {
		look := l.engine.Looks(who, cwd, call.Name, call, action)
		files := append(look.Reads, look.Touches...)
		reads = func(s string) bool {
			return filepath.IsAbs(s) && (strings.Contains(string(call.Input), s) || slices.Contains(files, s) || slices.Contains(files, filepath.Dir(s)) ||
				slices.ContainsFunc(look.Trees, func(t string) bool { return strings.HasPrefix(s, strings.TrimSuffix(t, "/")+"/") }))
		}
	}
	if i := slices.IndexFunc(rest, reads); i >= 0 {
		return rest[i]
	}
	return ""
}
