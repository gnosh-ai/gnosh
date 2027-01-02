package app

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/tools/fstools"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// sessionLog joins the loop's log (agent.Log, and agent.Roomer) to a
// session file (transcript.Session). The loop appends its entries and asks
// for the view; the file keeps every field of every entry so that it comes
// back, and computes the view by its own rule.
//
// How the loop's entries are written:
//
//	prompt     a user entry: source "prompt" for one a person typed,
//	           "notice" for one gnosh sent for itself
//	note       a user entry: source "hook" for what a hook added,
//	           "notice" for the rest
//	assistant  an assistant entry with the reply's stop reason. A reply
//	           with no text and no tool call is written with no blocks,
//	           so that it is in no view; a reply that was cancelled or
//	           failed is written even when it holds nothing, because it
//	           ends its turn. After it comes a usage entry with the
//	           request's token counts: one for each of the session's own
//	           requests, and for no other request
//	result     a user entry of source "tool_results" holding the one
//	           tool_result block
//	summary    a summary entry holding the model's own text. The line the
//	           loop puts before it is not written into the summary: the
//	           view puts its own sentence there, and the text would
//	           otherwise say it twice
//	notice, turn, queued, unqueued
//	           entries of those types, which the view passes over
//
// What the file's format has no field for (the loop's id of an entry, its
// turn, who wrote a note, a result's display and metadata, and so on) is
// kept under one extra key, "loop", and read back from it.
type sessionLog struct {
	ts    *transcript.Session
	texts *prompt.Set

	// stored are the features' hands on what is written: each is shown an
	// entry of the loop's and may add entries of its own right after it.
	stored []func(agent.Entry) []transcript.Entry
	// afterStored are told of every entry once it is in the file, with
	// what was written for it.
	afterStored []func(ctx context.Context, e agent.Entry, written []transcript.Entry)
	// slid are told what a slide took out of the view; what each returns
	// is asked once the log is let go (agent.Room.Later).
	slid []func(ctx context.Context, cuts []transcript.Cut) func(context.Context) []agent.Part
	// cutFrom are the features' names for the entries at which a cut of
	// theirs may yet begin (Contribution.CutFrom).
	cutFrom []func() []string
	// onCut is called when part of the conversation has left the view (a
	// pop a feature recorded, or a slide), so that what was given in it
	// can be given again.
	onCut func()
	// onPrompt, when set, is told the session-file entry of each prompt
	// as it goes out, before anything that prompt starts runs.
	onPrompt func(entry string)
	// plain, when set, says whether the session's model now has its slides
	// as plain cuts: its server moves what a slide keeps (cacheReuse,
	// spec/DECISIONS.md item 481). A sub-agent's log has none.
	plain func() bool
	// cwd is the session's working directory now, against which the files
	// a slide's rounds edited are named.
	cwd func() string

	// startedWith names the gnosh that begins the file, for its first
	// entry, or goes on with it in another folder; begun says the file has
	// been looked at for one.
	startedWith string
	begun       bool
	// private is that the file holds something marked (private.go), told
	// that it holds a message from the person's other machines (inboxgate.go),
	// and driven that it holds what the person's own computer showed and keeps
	// from hosted models (core.MetaDriven, drivetool.go). onHeld, when set, is
	// called as the first of each is about to be stored, with driven for what
	// the computer showed.
	private, told, driven atomic.Bool
	onHeld                func(driven bool)
	// runAs names the agent the session runs as, when the file does not
	// say so yet: it is recorded with the first thing stored.
	runAs string

	mu sync.Mutex
	// prompts maps the loop's id of a prompt to the entry it was written
	// as, so that a slide can be told which prompt to keep.
	prompts map[string]string
	// last is the entry of the newest prompt.
	last string
	// keep is the entry of the newest prompt that is no nudge: what a slide
	// in the turn keeps, with all after it (agent.RoomRequest.Protect).
	keep string
}

// shownFile is a file a call named, as the model is told of it: relative
// to the working directory where it lies under it.
func (l *sessionLog) shownFile(path string) string {
	cwd := ""
	if l.cwd != nil {
		cwd = l.cwd()
	}
	if cwd == "" || !filepath.IsAbs(path) {
		return filepath.ToSlash(path)
	}
	if rel, err := filepath.Rel(cwd, filepath.Clean(path)); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(rel)
	}
	return filepath.Clean(path)
}

// lastPrompt is the session-file entry of the newest prompt, or "" before
// the first.
func (l *sessionLog) lastPrompt() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last
}

// loopExtra is the one key of an entry's Extra under which the loop's own
// fields are kept.
const loopExtra = "loop"

// The types of the entries that only the loop reads. The view passes over
// every type it does not know.
const (
	typeNotice   transcript.EntryType = "notice"
	typeQueued   transcript.EntryType = "queued"
	typeUnqueued transcript.EntryType = "unqueued"
)

// loopFields is what an entry of the loop carries that the session file's
// format has no field for.
type loopFields struct {
	Kind        agent.EntryKind   `json:"kind"`
	ID          string            `json:"id,omitempty"`
	Turn        string            `json:"turn,omitempty"`
	Hidden      bool              `json:"hidden,omitempty"`
	Own         bool              `json:"own,omitempty"`
	Source      string            `json:"src,omitempty"`
	Prompt      string            `json:"prompt,omitempty"`
	Blocks      []core.Block      `json:"blocks,omitempty"`
	Model       string            `json:"model,omitempty"`
	Provider    string            `json:"provider,omitempty"`
	Usage       *core.Usage       `json:"usage,omitempty"`
	Est         int               `json:"est,omitempty"`
	Silent      bool              `json:"silent,omitempty"`
	BadInputs   map[string]string `json:"badInputs,omitempty"`
	ToolName    string            `json:"tool,omitempty"`
	Display     *core.Display     `json:"display,omitempty"`
	ResultCwd   string            `json:"resultCwd,omitempty"`
	Meta        map[string]any    `json:"meta,omitempty"`
	Input       json.RawMessage   `json:"input,omitempty"`
	Denied      bool              `json:"denied,omitempty"`
	Interrupted bool              `json:"interrupted,omitempty"`
	DurationNS  int64             `json:"durNs,omitempty"`
	Level       agent.Level       `json:"level,omitempty"`
	Text        string            `json:"text,omitempty"`
	Reason      agent.EndReason   `json:"reason,omitempty"`
	Trigger     string            `json:"trigger,omitempty"`
	PreTokens   int               `json:"preTokens,omitempty"`
}

// newSessionLog makes the log of a session file, and learns from what the
// file already holds which entry each prompt was written as.
func newSessionLog(ts *transcript.Session, texts *prompt.Set) *sessionLog {
	l := &sessionLog{ts: ts, texts: texts, prompts: map[string]string{}}
	for _, te := range ts.Entries() {
		l.mark(&te)
		if f, ok := loopOf(&te); ok && f.Kind == agent.EntryPrompt {
			l.prompts[f.ID] = te.UUID
			l.noteLast(te.UUID, agent.Entry{Kind: f.Kind, Hidden: f.Hidden, Source: f.Source})
		}
	}
	return l
}

// mark notes that the file holds the entry, and reports whether it is the first
// of its kind among those the person is asked about before they go to a hosted
// model: shown, of what mem found or the inbox told; driven, of what the
// person's own computer showed.
func (l *sessionLog) mark(te *transcript.Entry) (shown, driven bool) {
	private, told := isPrivate(te) && !l.private.Swap(true), tellsInbox(te) && !l.told.Swap(true)
	return private || told, isDriven(te) && !l.driven.Swap(true)
}

// noteLast notes that the newest prompt is e, written as the entry uuid.
func (l *sessionLog) noteLast(uuid string, e agent.Entry) {
	l.last = uuid
	if !e.Nudge() || l.keep == "" {
		l.keep = uuid
	}
}

// loopOf reads the loop's own fields out of an entry.
func loopOf(te *transcript.Entry) (loopFields, bool) {
	raw, ok := te.Extra[loopExtra]
	if !ok {
		return loopFields{}, false
	}
	var f loopFields
	if json.Unmarshal(raw, &f) != nil || f.Kind == "" {
		return loopFields{}, false
	}
	return f, true
}

// byItself reports whether a user entry is a prompt, gnosh's own included, or
// what a command of the person's printed, and not a line that goes with a
// prompt.
func byItself(te *transcript.Entry) bool {
	f, ok := loopOf(te)
	return ok && (f.Kind == agent.EntryPrompt || f.Source == shellSource)
}

// withLoop puts the loop's own fields on an entry. Metadata that cannot be
// written as JSON is left out rather than losing the entry.
func withLoop(te transcript.Entry, f loopFields) transcript.Entry {
	raw, err := json.Marshal(f)
	if err != nil {
		f.Meta = nil
		raw, err = json.Marshal(f)
	}
	if err != nil {
		raw, _ = json.Marshal(loopFields{Kind: f.Kind, ID: f.ID, Turn: f.Turn})
	}
	te.Extra = map[string]json.RawMessage{loopExtra: raw}
	return te
}

// encode turns one entry of the loop into the entries the file is written.
// The first of them is the entry itself.
func (l *sessionLog) encode(e agent.Entry) []transcript.Entry {
	f := loopFields{Kind: e.Kind, ID: e.ID, Turn: e.Turn}
	var te transcript.Entry
	switch e.Kind {
	case agent.EntryPrompt:
		src := transcript.SourcePrompt
		if e.Hidden {
			src = transcript.SourceNotice
		}
		te = transcript.UserEntry(core.Message{Blocks: e.Blocks}, src)
		f.Hidden, f.Own, f.Source = e.Hidden, e.Own, e.Source
	case agent.EntryNote:
		src := transcript.SourceNotice
		if strings.HasPrefix(e.Source, "hook") {
			src = transcript.SourceHook
		}
		te = transcript.UserEntry(core.Message{Blocks: e.Blocks}, src)
		f.Source, f.Prompt = e.Source, e.Prompt
	case agent.EntryAssistant:
		msg := e.Message
		if e.Silent {
			// Kept for the record, and out of every view.
			f.Blocks = msg.Blocks
			msg = core.Message{}
		}
		te = transcript.AssistantEntry(msg, e.StopReason)
		usage := e.Usage
		f.Model, f.Provider, f.Usage = e.Model, e.Provider, &usage
		f.Est = e.Estimate
		f.Silent, f.BadInputs, f.DurationNS = e.Silent, e.BadInputs, int64(e.Duration)
	case agent.EntryResult:
		te = transcript.UserEntry(core.Message{Blocks: []core.Block{core.ToolResultBlock(e.ToolUseID, e.Result)}}, transcript.SourceToolResults)
		f.ToolName, f.Display, f.ResultCwd, f.Meta = e.ToolName, e.Result.Display, e.Result.Cwd, e.Result.Meta
		f.Input, f.Denied, f.Interrupted, f.DurationNS = e.Input, e.Denied, e.Interrupted, int64(e.Duration)
	case agent.EntrySummary:
		// The summary is the model's writing about a conversation that
		// held outside text (files, pages, tool output): it is kept with
		// gnosh's own marks and chat-template tokens in it broken, as a
		// tool's output is, since it goes back to the model on the user's
		// side, after gnosh's line that says whose it is.
		te = transcript.SummaryEntry(prompt.Untrusted(summaryText(e.Blocks)), e.Covers)
		f.Blocks, f.Trigger, f.PreTokens = e.Blocks, e.Trigger, e.PreTokens
	case agent.EntryNotice:
		te = transcript.Entry{Type: typeNotice}
		f.Level, f.Source, f.Text = e.Level, e.Source, e.Text
	case agent.EntryTurn:
		te = transcript.Entry{Type: transcript.TypeTurn}
		f.Reason, f.Text = e.Reason, e.Text
	case agent.EntryQueued:
		te = transcript.Entry{Type: typeQueued}
		f.Blocks, f.Hidden, f.Source = e.Blocks, e.Hidden, e.Source
	case agent.EntryUnqueued:
		te = transcript.Entry{Type: typeUnqueued}
		f.Prompt, f.Text = e.Prompt, e.Text
	default:
		te = transcript.Entry{Type: transcript.EntryType(e.Kind)}
	}
	te.Timestamp = e.Time
	out := []transcript.Entry{withLoop(te, f)}
	if e.Kind == agent.EntryAssistant && e.Usage != (core.Usage{}) {
		// The session's own request: its count is what a frame's size is
		// later measured against.
		u := transcript.UsageEntry(e.Usage, e.Model, e.Duration)
		u.Timestamp = e.Time
		out = append(out, u)
	}
	return out
}

// summaryLead is what stands before a summary when it becomes the first
// message the model reads: gnosh's own line, in its marks, that the summary
// is the model's, and not the person's words.
func (l *sessionLog) summaryLead() string {
	if l.texts == nil {
		return ""
	}
	// (The line is in gnosh's marker already: marked again, the model was
	// shown the inner marker broken by a zero-width space.)
	return l.texts.SummaryIntro() + "\n\n"
}

// plainSlides reports whether the session's slides are plain cuts now
// (transcript.ViewOptions.PlainSlides).
func (l *sessionLog) plainSlides() bool { return l.plain != nil && l.plain() }

// viewOptions is what the session's view is made with. The prompt a slide
// in the turn would keep and the entries a feature may cut at are named
// for its cut points.
func (l *sessionLog) viewOptions() transcript.ViewOptions {
	l.mu.Lock()
	keep := l.keep
	l.mu.Unlock()
	opts := transcript.ViewOptions{Prompt: keep, ByItself: byItself, SummaryLead: l.summaryLead(), PartLead: l.partLead(), PlainSlides: l.plainSlides()}
	for _, f := range l.cutFrom {
		func() {
			defer func() { _ = recover() }()
			opts.CutFrom = append(opts.CutFrom, f()...)
		}()
	}
	return opts
}

// viewTraced is View with, for each message, the session-file entries it
// came from.
func (l *sessionLog) viewTraced() ([]core.Message, [][]string) {
	opts := l.viewOptions()
	opts.Trace = true
	msgs, info := l.ts.View(opts)
	return msgs, info.Sources
}

// viewUpTo is the conversation as the model would be sent it, up to and
// including the session-file entry uuid: the part a summary up to one of
// the person's prompts stands for. It is nil when there is no such entry.
func (l *sessionLog) viewUpTo(uuid string) []core.Message {
	entries := l.ts.Entries()
	at := slices.IndexFunc(entries, func(e transcript.Entry) bool { return e.UUID == uuid })
	if uuid == "" || at < 0 {
		return nil
	}
	msgs, _ := transcript.View(entries[:at+1], transcript.ViewOptions{SummaryLead: l.summaryLead(), PartLead: l.partLead(), PlainSlides: l.plainSlides()})
	return msgs
}

// partLead is what stands before a summary of part of the conversation,
// which the person asked for: gnosh's line that says so and whose it is.
func (l *sessionLog) partLead() string {
	if l.texts == nil {
		return ""
	}
	return l.texts.SummaryPartIntro() + "\n\n"
}

// summaryText is the text a summary entry holds: the model's own summary.
// The loop gives a summary as its introducing line, in gnosh's marker, and
// then the summary; the view writes an introducing sentence of its own, so
// the loop's is kept beside the entry and not in it.
func summaryText(blocks []core.Block) string {
	if len(blocks) > 1 && blocks[0].Type == core.BlockText && strings.HasPrefix(blocks[0].Text, prompt.Open) {
		blocks = blocks[1:]
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == core.BlockText && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// decode turns an entry of the file back into the loop's entries. An entry
// the loop did not write (a frame's boundary, a usage count, a title) gives
// none; a message somebody else wrote is read as well as it can be.
func decode(te *transcript.Entry) []agent.Entry {
	f, ok := loopOf(te)
	if !ok {
		return foreign(te)
	}
	e := agent.Entry{Kind: f.Kind, ID: f.ID, Turn: f.Turn, Time: te.Timestamp}
	switch f.Kind {
	case agent.EntryPrompt:
		e.Blocks, e.Hidden, e.Own, e.Source = te.Message.Blocks, f.Hidden, f.Own, f.Source
	case agent.EntryNote:
		e.Blocks, e.Source, e.Prompt = te.Message.Blocks, f.Source, f.Prompt
	case agent.EntryAssistant:
		e.Message = core.Message{Role: core.RoleAssistant, Blocks: te.Message.Blocks}
		if f.Silent {
			e.Message.Blocks = f.Blocks
		}
		e.Model, e.Provider, e.StopReason = f.Model, f.Provider, te.Stop
		if f.Usage != nil {
			e.Usage = *f.Usage
		}
		e.Estimate = f.Est
		e.Silent, e.BadInputs, e.Duration = f.Silent, f.BadInputs, time.Duration(f.DurationNS)
	case agent.EntryResult:
		for _, b := range te.Message.Blocks {
			if b.Type == core.BlockToolResult {
				e.ToolUseID = b.ToolUseID
				e.Result = core.ToolResult{Content: b.Content, IsError: b.IsError}
				break
			}
		}
		e.ToolName = f.ToolName
		e.Result.Display, e.Result.Cwd, e.Result.Meta = f.Display, f.ResultCwd, f.Meta
		e.Input, e.Denied, e.Interrupted, e.Duration = f.Input, f.Denied, f.Interrupted, time.Duration(f.DurationNS)
	case agent.EntrySummary:
		e.Blocks, e.Trigger, e.PreTokens, e.Covers = f.Blocks, f.Trigger, f.PreTokens, te.Covers
		if len(e.Blocks) == 0 {
			e.Blocks = []core.Block{core.Text(te.Summary)}
		}
	case agent.EntryNotice:
		e.Level, e.Source, e.Text = f.Level, f.Source, f.Text
	case agent.EntryTurn:
		e.Reason, e.Text = f.Reason, f.Text
	case agent.EntryQueued:
		e.Blocks, e.Hidden, e.Source = f.Blocks, f.Hidden, f.Source
	case agent.EntryUnqueued:
		e.Prompt, e.Text = f.Prompt, f.Text
	}
	return []agent.Entry{e}
}

// foreign reads an entry that carries none of the loop's fields.
func foreign(te *transcript.Entry) []agent.Entry {
	switch te.Type {
	case transcript.TypeAssistant:
		return []agent.Entry{{
			Kind: agent.EntryAssistant, ID: te.UUID, Time: te.Timestamp,
			Message:    core.Message{Role: core.RoleAssistant, Blocks: te.Message.Blocks},
			StopReason: te.Stop, Silent: len(te.Message.Blocks) == 0,
		}}
	case transcript.TypeUser:
		var out []agent.Entry
		var rest []core.Block
		for _, b := range te.Message.Blocks {
			if b.Type != core.BlockToolResult {
				rest = append(rest, b)
				continue
			}
			out = append(out, agent.Entry{
				Kind: agent.EntryResult, ID: te.UUID, Time: te.Timestamp, ToolUseID: b.ToolUseID,
				Result: core.ToolResult{Content: b.Content, IsError: b.IsError},
			})
		}
		if len(rest) > 0 {
			out = append(out, agent.Entry{
				Kind: agent.EntryPrompt, ID: te.UUID, Time: te.Timestamp, Blocks: rest,
				Hidden: te.Source != transcript.SourcePrompt, Source: string(te.Source),
			})
		}
		return out
	case transcript.TypeSummary:
		return []agent.Entry{{Kind: agent.EntrySummary, ID: te.UUID, Time: te.Timestamp, Blocks: []core.Block{core.Text(te.Summary)}}}
	}
	return nil
}

// Append stores the loop's entries after everything stored before, in one
// write: either all of them are in the file, with what the features added
// beside them, or none is.
func (l *sessionLog) Append(ctx context.Context, entries ...agent.Entry) error {
	if len(entries) == 0 {
		return nil
	}
	// A file that holds nothing yet is begun with an entry that says
	// which gnosh began it. It is written with the first thing the loop
	// stores, not before, so that a session nothing was ever said in
	// leaves no file; and it is what a rewind to before the first prompt
	// goes back to. A session gone on with in another folder than it was
	// last in has one more, which says where.
	if l.startedWith != "" && !l.begun {
		l.begun = true
		if in := transcript.FoldersIn(l.ts.Entries()); len(in) == 0 || in[len(in)-1] != l.ts.Cwd() {
			if _, err := l.ts.Append(transcript.MetaEntry(transcript.StartedKey, l.startedWith)); err != nil {
				return err
			}
		}
		if l.runAs != "" {
			if _, err := l.ts.Append(transcript.MetaEntry(metaAgent, l.runAs)); err != nil {
				return err
			}
		}
	}
	var out []transcript.Entry
	at := make([]int, len(entries))
	cut := false
	for i, e := range entries {
		at[i] = len(out)
		out = append(out, l.encode(e)...)
		for _, f := range l.stored {
			for _, extra := range companions(f, e) {
				if extra.Type == transcript.TypeFrame && extra.Op == transcript.OpPop {
					cut = true
				}
				out = append(out, extra)
			}
		}
	}
	// (Before it is in the file, and so in a view.)
	for i := range out {
		shown, driven := l.mark(&out[i])
		if shown && l.onHeld != nil {
			l.onHeld(false)
		}
		if driven && l.onHeld != nil {
			l.onHeld(true)
		}
	}
	written, err := l.ts.AppendAll(out...)
	if err != nil {
		return err
	}
	var went []string
	l.mu.Lock()
	for i, e := range entries {
		if e.Kind == agent.EntryPrompt && at[i] < len(written) {
			l.prompts[e.ID] = written[at[i]].UUID
			l.noteLast(written[at[i]].UUID, e)
			went = append(went, l.last)
		}
	}
	l.mu.Unlock()
	if l.onPrompt != nil {
		for _, entry := range went {
			l.onPrompt(entry)
		}
	}
	if cut && l.onCut != nil {
		l.onCut()
	}
	// A command that left the session's shell in another directory: what
	// is written from here on says so.
	for _, e := range entries {
		if e.Kind == agent.EntryResult && e.Result.Cwd != "" {
			l.ts.SetCwd(e.Result.Cwd)
		}
	}
	// Everything is in the file. The features are told, entry by entry in
	// the order stored, and the loop goes on when they have returned.
	if len(l.afterStored) > 0 && len(written) == len(out) {
		for i, e := range entries {
			end := len(written)
			if i+1 < len(at) {
				end = at[i+1]
			}
			for _, f := range l.afterStored {
				func() {
					defer func() { _ = recover() }()
					f(ctx, e, slices.Clone(written[at[i]:end]))
				}()
			}
		}
	}
	return nil
}

// companions asks a feature what it writes beside an entry. A feature that
// panics adds nothing.
func companions(f func(agent.Entry) []transcript.Entry, e agent.Entry) (out []transcript.Entry) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	return f(e)
}

// View returns the conversation as the model is to read it: what the
// session file's own rule makes of its entries.
func (l *sessionLog) View(ctx context.Context) (agent.View, error) {
	msgs, info := l.ts.View(l.viewOptions())
	return agent.View{Messages: msgs, Opening: info.Opening}, nil
}

// Recent yields the loop's entries from the newest to the oldest, as they
// were appended. What a rewind took off the conversation is left out, and
// so is everything the loop did not write itself.
func (l *sessionLog) Recent(ctx context.Context) iter.Seq2[agent.Entry, error] {
	return func(yield func(agent.Entry, error) bool) {
		entries := transcript.Conversation(l.ts.Entries())
		for i := len(entries) - 1; i >= 0; i-- {
			if err := ctx.Err(); err != nil {
				yield(agent.Entry{}, err)
				return
			}
			for _, e := range slices.Backward(decode(&entries[i])) {
				if !yield(e, nil) {
					return
				}
			}
		}
	}
}

// MakeRoom takes the oldest part of the conversation out of the view: the
// slide. It cuts in the frames the session stands in, or, standing in
// none, in the root, which is a frame too (DECISIONS 402), and as a last
// resort anywhere. The slide is recorded in the file before MakeRoom
// returns, so that every later view cuts the same place.
func (l *sessionLog) MakeRoom(ctx context.Context, req agent.RoomRequest) (agent.Room, error) {
	l.mu.Lock()
	keep := l.prompts[req.Protect]
	l.mu.Unlock()
	slides, cuts := transcript.Slide(l.ts.Entries(), req.Need, transcript.ViewOptions{
		Session:     l.ts.ID(),
		Prompt:      keep,
		LastResort:  req.LastResort,
		ByItself:    byItself,
		Estimate:    req.EstimateMessage,
		Trace:       true,
		SummaryLead: l.summaryLead(),
		PartLead:    l.partLead(),
		PlainSlides: l.plainSlides(),
	})
	if len(slides) == 0 {
		return agent.Room{}, nil
	}
	if _, err := l.ts.AppendAll(slides...); err != nil {
		return agent.Room{}, fmt.Errorf("the slide could not be recorded: %w", err)
	}
	var room agent.Room
	// What went is told once for each frame, whatever number of cuts it took.
	var told []prompt.Slide
	var freed []int
	names := fstools.Defaults()
	for _, c := range cuts {
		room.Freed += c.Tokens
		sl := prompt.Slide{Frame: c.Frame}
		if c.Frame == "" {
			sl = prompt.Slide{Frame: c.Before, Before: c.Before != "", Root: c.Before == ""}
		}
		i := slices.IndexFunc(told, func(t prompt.Slide) bool { return t.Frame == sl.Frame && t.Before == sl.Before })
		if i < 0 {
			i = len(told)
			told, freed = append(told, sl), append(freed, 0)
		}
		freed[i] += c.Tokens
		// The files the rounds that went had edited, as the frame line
		// names them (memjoin liveSlides).
		for _, p := range c.EditedPaths(names.EditName, names.WriteName) {
			if f := l.shownFile(p); !slices.Contains(told[i].Files, f) {
				told[i].Files = append(told[i].Files, f)
			}
		}
	}
	var notices []string
	for i, t := range told {
		went, of := "the oldest part of the conversation", ""
		switch {
		case t.Before:
			went = "what came before `" + t.Frame + "`"
		case !t.Root:
			went, of = "`"+t.Frame+"`", " of its start"
		}
		notices = append(notices, fmt.Sprintf("slid %s: about %s tokens%s out of the model's context, instead of compacting", went, tokenCount(freed[i]), of))
	}
	room.Notice = strings.Join(notices, "; ")
	var later []func(context.Context) []agent.Part
	for _, f := range l.slid {
		func() {
			defer func() { _ = recover() }()
			if then := f(ctx, cuts); then != nil {
				later = append(later, then)
			}
		}()
	}
	// The model is told here at every moment: a prompt a person typed
	// carries the frame line, but that line was made before this slide
	// (the agent prepares a prompt before it makes room for it), so it
	// names only slides made earlier. What a feature gives back after the
	// line, the plan of the todo in hand (spec/DECISIONS.md item 526), is
	// read once the loop has let go of its log; the line is made then too,
	// and points at no mem.Show where a plan follows it.
	line := func(given bool) string {
		if l.texts == nil {
			return ""
		}
		for i := range told {
			told[i].Given = given
		}
		return l.texts.SlideLine(told)
	}
	if len(later) == 0 {
		room.Reminder = line(false)
	} else {
		room.Later = func(ctx context.Context) []agent.Part {
			var parts []agent.Part
			for _, then := range later {
				func() {
					defer func() { _ = recover() }()
					parts = append(parts, then(ctx)...)
				}()
			}
			given := false
			for _, p := range parts {
				given = given || strings.TrimSpace(p.Text) != ""
			}
			return append([]agent.Part{{Source: "room", Text: line(given)}}, parts...)
		}
	}
	if l.onCut != nil {
		l.onCut()
	}
	return room, nil
}

// tokenCount writes a number of tokens the way gnosh shows them: 850, 44K,
// 1.2M.
func tokenCount(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d", max(n, 0))
	case n < 999500: // (What would round to 1000K is 1.0M.)
		return fmt.Sprintf("%dK", (n+500)/1000)
	}
	return fmt.Sprintf("%.1fM", float64(n)/1e6)
}
