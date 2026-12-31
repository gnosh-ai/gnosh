// Copyright (C) 2026 Jae Kwon
//
// This file is part of gnosh's GnoVM machine subsystem. It is licensed under
// the GNO Network General Public License, version 6, as published by
// NewTendermint, LLC or its successor, or any later version of that License
// that the Licensor accepts as the proxy under its section 14, by a statement
// published in the canonical copy of internal/gnovm/LICENSE.md; together with
// the Additional Terms (Strong Attribution) in that file.

package gnovm

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Recall (MEMPLAN §6): with each prompt the user types in a main session,
// gnosh gives the model what mem holds close in meaning to it, which the
// model may not think to look for. It reads mem's index and vectors in
// gnosh's own process, under mem's lock, and waits no longer than
// memEmbedWait: with no embedding server set, or with it down, a prompt
// goes without.

const (
	// memRecalls is how many items or facts recall gives at most, and
	// memRecallMax about how many bytes.
	memRecalls   = 5
	memRecallMax = 1000
)

// MemStart is told that a session of project starts in folder from, a resumed
// one too, and whether it keeps the project's mem and the others' apart. That
// is noted beside the mem, for their searches and its own (memreach.go), and
// taken back only by a session whose word is lasting: its settings', and not
// its command line's.
func (l *Lazy) MemStart(project, from string, apart, lasting bool) {
	root := memRoot(l.opts.Dir, project)
	dir := keyedMemDir(l.opts.Dir, root)
	keepMemPlace(dir, root)
	keepMemApart(dir, realDir(from), apart, lasting)
}

// MemApart reports whether the mem of the project in folder dir is kept apart
// (MemStart), and with it what was said there. One whose folder is gone, or
// does not answer while ctx lasts, counts as kept apart: its mem is shown to
// no other project either (memPlace).
func (l *Lazy) MemApart(ctx context.Context, dir string) bool {
	return !memThere(ctx, dir) || len(memApart(memDir(l.opts.Dir, dir))) > 0
}

// MemBlock is what session is told of project's mem as it starts, and
// again after each summary: the <mem> block (MemBlock), and, when wide, that
// mem's search reads elsewhere too (memReach). What it names is not recalled
// to the session until its next summary.
func (l *Lazy) MemBlock(project, session string, wide bool) string {
	block := MemBlock(l.opts.Dir, project)
	l.show(session, memNamesIn(block))
	fillMemVectors(memDir(l.opts.Dir, project), newMemEmbedder(l.opts.Embeddings))
	if far := l.reach(project, wide); far != nil {
		far.warmSoon()
		block = strings.TrimSuffix(cmp.Or(block, "<mem>\n</mem>"), "</mem>") +
			"`mem.Find(\"words\")` also searches, and never changes, the mem of other projects here.\n</mem>"
	}
	return block
}

// reach is what the search of project's mem reads besides it, for a session
// that may be shown that (wide); nil when that is nothing, or there is no
// other project.
func (l *Lazy) reach(project string, wide bool) *memReach {
	if !wide {
		return nil
	}
	if r := newMemReach(l.opts.Options, memDir(l.opts.Dir, project)); len(r.others()) > 0 {
		return r
	}
	return nil
}

// MemChanged is the <mem> block for session, resumed, when mem changed
// after since, the time of the session's last turn: by another session,
// or the user's /mem. A session's own changes come in its turns, before
// since. Both are whole seconds, so a change in the very second the turn
// ended is not seen. "" when mem has not changed since, or holds nothing
// to tell.
func (l *Lazy) MemChanged(project, session string, since time.Time, wide bool) string {
	if !l.MemNewer(project, since) {
		return ""
	}
	return l.MemBlock(project, session, wide)
}

// MemNewer reports whether project's mem changed after since, in whole
// seconds, as MemChanged takes it, without making the block (which marks
// what it shows as shown).
func (l *Lazy) MemNewer(project string, since time.Time) bool {
	st, ok := readMemStatus(memDir(l.opts.Dir, project))
	return ok && st.At > since.Unix()
}

// MemSummarized is told that session was summarized: what it was shown
// of mem may be recalled to it again.
func (l *Lazy) MemSummarized(session string) {
	l.shownMu.Lock()
	defer l.shownMu.Unlock()
	delete(l.shown, session)
}

// MemRecall is what project's mem holds close in meaning to prompt, which
// the user typed in session: a <mem> block of at most memRecalls items or
// facts, in about memRecallMax bytes, that the session was not shown since
// its last summary. When wide, what is elsewhere (memReach) shares that room,
// a row of it counting as memFarMargin less close and having to stand out
// from the rest there (memFarStands), and far is its own block.
// Each is "" when there is none of it, when no embedding server is set, or
// when the server or mem's lock takes longer than memEmbedWait.
func (l *Lazy) MemRecall(ctx context.Context, project, session, prompt string, wide bool) (own, far string) {
	e := newMemEmbedder(l.opts.Embeddings)
	if e == nil || strings.TrimSpace(prompt) == "" {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, memEmbedWait)
	defer cancel()
	// What is elsewhere is read while the server works on the prompt: a disk
	// that is slow to answer takes nothing from the project's own.
	reach := l.reach(project, wide)
	var places []farPlace
	var reading sync.WaitGroup
	if reach != nil {
		reading.Go(func() { places = reach.places(ctx) })
	}
	dir := memDir(l.opts.Dir, project)
	s, ok, err := keptMemSnapshot(ctx, dir)
	if err != nil || !ok {
		s = memSnapshot{}
	}
	if len(s.vecs) == 0 && reach == nil {
		if s.lacksVectors("") {
			fillMemVectors(dir, e)
		}
		return "", ""
	}
	var q memQueryVecs
	q.vecs, q.model, err = e.query(ctx, prompt)
	reading.Wait()
	if s.lacksVectors(e.model()) {
		fillMemVectors(dir, e)
	}
	if reach != nil {
		reach.warmSoon()
	}
	if err != nil {
		return "", ""
	}
	// A session this process has told nothing yet is given the <mem> block
	// with its first prompt, after this, or was given it as it started:
	// what the block names is not recalled.
	if !l.hasShown(session) {
		l.show(session, memNamesIn(MemBlock(l.opts.Dir, project)))
	}
	told := map[string]bool{} // the texts of its own rows the session was shown
	for _, r := range s.rows {
		told[r.title] = told[r.title] || l.wasShown(session, r.name)
	}
	near := s.nearest(q.vecs, q.model, memRecallScore, "item", "thought", "fact")
	near = slices.DeleteFunc(near, func(r memScored) bool { return l.wasShown(session, r.name) })
	others := nearFar(places, q, memRecallScore+memFarMargin, true, func(r farRow) bool { return told[r.title] || l.wasShown(session, r.key()) })
	var b strings.Builder
	var names []string
	var rows []farRow
	for size := 0; len(names) < memRecalls && len(near)+len(others) > 0; {
		if len(others) == 0 || len(near) > 0 && near[0].score >= others[0].score-memFarMargin {
			line := memRecallLine(near[0].memRow, false)
			if size += len(line); size > memRecallMax {
				break
			}
			b.WriteString(line)
			names = append(names, near[0].name)
			others = slices.DeleteFunc(others, func(r farRow) bool { return r.title == near[0].title })
			near = near[1:]
			continue
		}
		// One that does not fit, behind a long path, leaves its room to the
		// next.
		if line := others[0].line(false); size+len(line) <= memRecallMax {
			size += len(line)
			rows, names = append(rows, others[0]), append(names, others[0].key())
		}
		others = others[1:]
	}
	l.show(session, names)
	if b.Len() > 0 {
		own = "<mem>\nFrom your memory (mem), what may bear on what the user just wrote, found by meaning; `mem.Show(\"name\")` shows one in full:\n" + b.String() + "</mem>"
	}
	if len(rows) > 0 {
		far = "<mem>\n" + farBlock(rows, false) + "</mem>"
	}
	return own, far
}

// memRecallLine is how recall shows a row: a fact or a rule with its text;
// an item marked as mem marks it, with its title and, once closed, its
// result. With long, up to memFarShown bytes of each are shown.
func memRecallLine(r memRow, long bool) string {
	text, title, result := 200, 80, 160
	if long {
		text, title, result = memFarShown, memFarShown, memFarShown
	}
	if r.kind == "fact" || r.kind == "rule" {
		return "- " + r.kind + " `" + r.name + "` = " + memEscape(memLine(r.title, text)) + "\n"
	}
	mark := "[-]"
	switch r.status {
	case "":
		mark = "[ ]"
	case "done":
		mark = "[x]"
	}
	line := "- " + mark + " " + memRefCut(r.name, r.title, title)
	if r.result != "" {
		line += " → " + memEscape(memLine(r.result, result))
	}
	return line + "\n"
}

// memNameRe is a name as mem's text shows one, in backticks.
var memNameRe = regexp.MustCompile("`([^`\\s]+)`")

// memNamesIn is the names text shows in backticks.
func memNamesIn(text string) []string {
	var names []string
	for _, m := range memNameRe.FindAllStringSubmatch(text, -1) {
		names = append(names, m[1])
	}
	return names
}

// show notes that session was shown names.
func (l *Lazy) show(session string, names []string) {
	if session == "" || len(names) == 0 {
		return
	}
	l.shownMu.Lock()
	defer l.shownMu.Unlock()
	if l.shown == nil {
		l.shown = map[string]map[string]bool{}
	}
	if l.shown[session] == nil {
		l.shown[session] = map[string]bool{}
	}
	for _, n := range names {
		l.shown[session][n] = true
	}
}

func (l *Lazy) wasShown(session, name string) bool {
	l.shownMu.Lock()
	defer l.shownMu.Unlock()
	return l.shown[session][name]
}

func (l *Lazy) hasShown(session string) bool {
	l.shownMu.Lock()
	defer l.shownMu.Unlock()
	return l.shown[session] != nil
}
