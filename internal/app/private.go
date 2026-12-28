package app

import (
	"bytes"
	"context"
	"slices"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// What mem's search finds in the person's other projects and in past chats (the
// option memReads; spec/DECISIONS.md items 496, 511 and 515) is shown to models
// of their own machine or network, and to a hosted one only when the option
// says so. A conversation that was shown some may still come to a hosted model:
// by /model, a session resumed with another model, a fallback, a sub-agent with
// a model of its own. So each thing shown is marked where it comes in: the
// part a prompt brought, by how it begins, and the result of a call to mem
// (core.MetaPrivate). No request to a hosted model holds a marked thing
// (withhold; for one that judges a hook, withheldText), nor what a hook says of
// one while the model is hosted (hookRunner.run). What was written of them before
// cannot be told from the rest: the person is asked before that goes
// (inboxgate.go).

const (
	// ElsewhereHead begins the part of a prompt that shows what mem's search
	// found outside the project.
	ElsewhereHead = "<mem>\nFrom outside this project's mem"

	// metaSubShown is the key of the meta entry that says a sub-agent of the
	// session was shown something marked: its report is its own words. It says
	// so too of the copy a /subtask set to work, of a hook that was given it
	// (postToolHooks), and of the session this one was made from (marksOf).
	metaSubShown = "subAgentShownPrivate"

	// metaSubDriven says so of what the person's own computer showed and
	// keeps from hosted models (core.MetaDriven, drivetool.go).
	metaSubDriven = "subAgentShownDriven"

	// metaSubOf is the key of the meta entry of a sub-agent's session file that
	// says which session it worked for.
	metaSubOf = "subagentOf"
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

// withheldText is what a hosted model that judges a hook is told in place of a
// result (hooks.Input.Withheld) that is marked, that shows what the person's
// own computer showed (core.MetaDriven, whatever the options say), or that
// shows a message of the person's other machines; "" for one it may read. A
// hook's own program is given every result, for it may be there to hide part
// of it.
func (l *live) withheldText(res core.ToolResult) string {
	if res.Meta[core.MetaDriven] == true {
		return prompt.DrivenWithheld
	}
	if res.Meta[core.MetaPrivate] == true && !l.cfg.Options.ReadsHosted() {
		return prompt.PrivateWithheld
	}
	if text, ok := prompt.WithholdInbox(core.TextOf(res.Content)); ok && !l.cfg.Options.InboxToHostedModels.V {
		return text
	}
	return ""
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
	hide := hider(l.ts.Entries(), prompt.PrivateWithheld, privateResult, true)
	for _, m := range req.Messages {
		hide(m.Blocks)
	}
}

// isDriven reports whether an entry of the file holds what the person's own
// computer showed and keeps from hosted models, or says that a sub-agent, a
// subtask, a hook or the session this one was made from was shown some.
func isDriven(te *transcript.Entry) bool {
	if te.Type == transcript.TypeMeta {
		return te.Key == metaSubDriven
	}
	return drivenResult(te)
}

// drivenResult reports whether an entry of the file is a result that shows
// what the person's own computer showed and keeps from hosted models
// (core.MetaDriven, drivetool.go).
func drivenResult(te *transcript.Entry) bool {
	if !bytes.Contains(te.Extra[loopExtra], []byte(core.MetaDriven)) {
		return false
	}
	f, _ := loopOf(te)
	return f.Kind == agent.EntryResult && f.Meta[core.MetaDriven] == true
}

// shownDriven reports whether the conversation was shown what the person's
// own computer showed and keeps from hosted models.
func (l *sessionLog) shownDriven() bool { return l != nil && l.driven.Load() }

// withholdDriven takes what the person's own computer showed out of a request
// to a hosted model, whatever the options here say: the computer's own
// settings (driveFrom) are what let it go, and those kept it.
func (l *sessionLog) withholdDriven(req *core.Request) {
	if !l.shownDriven() {
		return
	}
	hide := hider(l.ts.Entries(), prompt.DrivenWithheld, drivenResult, false)
	for _, m := range req.Messages {
		hide(m.Blocks)
	}
}

// hider returns what puts line in the place of all that is marked in blocks
// of the conversation entries: the results of the entries marked finds, and,
// where elsewhere says, the part of a prompt that shows what mem found
// outside the project.
func hider(entries []transcript.Entry, line string, marked func(*transcript.Entry) bool, elsewhere bool) func(blocks []core.Block) {
	results := map[string]bool{}
	for i := range entries {
		if te := &entries[i]; marked(te) {
			for _, b := range te.Message.Blocks {
				results[b.ToolUseID] = b.Type == core.BlockToolResult
			}
		}
	}
	return func(blocks []core.Block) {
		for i := range blocks {
			switch b := &blocks[i]; {
			case elsewhere && isElsewhere(*b):
				b.Text = line
			case b.Type == core.BlockToolResult && results[b.ToolUseID]:
				b.Content = []core.Block{core.Text(line)}
			}
		}
	}
}

// markShown marks the session's own conversation, once for each kind: a
// sub-agent of it, the copy a /subtask set to work, or a hook was shown
// something marked, and reports to it; with driven, what the person's own
// computer showed.
func (l *live) markShown(driven bool) {
	key := metaSubShown
	if driven {
		key = metaSubDriven
	}
	l.keepMark(transcript.MetaEntry(key, "yes"))
}

// keepMark puts one of the marks marksOf gives on the session's own
// conversation, unless it has it.
func (l *live) keepMark(m transcript.Entry) {
	if shown, driven := l.log.mark(&m); !shown && !driven {
		return
	}
	l.closeHeld()
	if _, err := l.ts.Append(m); err != nil {
		l.flog.logf("private", "that the conversation holds what a hosted model is not sent (%s) could not be kept in the session's file: %v", m.Key, err)
	}
}

// takesFrom is Session.TakesFrom: the conversation goes on with some of the
// words of another, so it has that one's marks from now on.
func (l *live) takesFrom(entries []transcript.Entry) bool {
	var of sessionLog
	for i := range entries {
		of.mark(&entries[i])
	}
	marks := marksFor(of.toldInbox(), of.shownPrivate(), of.shownDriven())
	if l.hosted() != "" && slices.ContainsFunc(marks, func(m transcript.Entry) bool {
		return m.Key == metaSubDriven || m.Key == metaTold && !l.cfg.Options.InboxToHostedModels.V ||
			m.Key == metaSubShown && !l.cfg.Options.ReadsHosted()
	}) {
		return false
	}
	for _, m := range marks {
		l.keepMark(m)
	}
	return true
}

// marksOf are the meta entries of a session that goes on with the words of ts:
// what that conversation was told and shown of what a hosted model is not sent.
// A sub-agent's file has the marks of the session it worked for too, which its
// task, its own sub-agents' reports and what it read may speak of; where that
// one cannot be read, it may have been told and shown all.
func marksOf(ctx context.Context, store *transcript.Store, ts *transcript.Session) []transcript.Entry {
	log := newSessionLog(ts, nil)
	told, shown, driven := log.toldInbox(), log.shownPrivate(), log.shownDriven()
	if id := subOf(ts); id != "" {
		if of, err := store.OpenReadOnly(ctx, id); err != nil {
			told, shown, driven = true, true, true
		} else {
			log := newSessionLog(of, nil)
			told, shown, driven = told || log.toldInbox(), shown || log.shownPrivate(), driven || log.shownDriven()
			of.Close()
		}
	}
	return marksFor(told, shown, driven)
}

// marksFor are the meta entries that say what a conversation was told and
// shown of what a hosted model is not sent.
func marksFor(told, shown, driven bool) []transcript.Entry {
	var marks []transcript.Entry
	if told {
		marks = append(marks, transcript.MetaEntry(metaTold, "yes"))
	}
	if shown {
		marks = append(marks, transcript.MetaEntry(metaSubShown, "yes"))
	}
	if driven {
		marks = append(marks, transcript.MetaEntry(metaSubDriven, "yes"))
	}
	return marks
}

// subOf is the id of the session whose sub-agent wrote the file, or "".
func subOf(ts *transcript.Session) string {
	for _, e := range ts.Entries() {
		if e.Type == transcript.TypeMeta && e.Key == metaSubOf {
			return e.Value
		}
	}
	return ""
}

// wasShown reports whether the conversation in the session file at path was
// told messages of the inbox's, shown anything marked, and shown what the
// person's own computer showed: one that cannot be read may have been all three.
func (l *live) wasShown(ctx context.Context, path string) (told, shown, driven bool) {
	ts, err := l.store.OpenPath(ctx, path, true)
	if err != nil {
		return true, true, true
	}
	defer ts.Close()
	log := newSessionLog(ts, nil)
	return log.toldInbox(), log.shownPrivate(), log.shownDriven()
}

// hostedTo is live.hosted for what the agent with the id reads: a sub-agent, or
// the session's own ("").
func (l *live) hostedTo(id string) string {
	if s := l.sub(id); s != nil {
		return s.hosted()
	}
	return l.hosted()
}

// hosted is live.hosted for a sub-agent: its own model, those of the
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
