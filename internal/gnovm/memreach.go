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
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Mem's reach (the option memReads; spec/DECISIONS.md item 496): mem is a
// project's own, and what was learned elsewhere stayed there. The person may
// name what mem's search reads besides: folders of notes (memnotes.go), and
// the mem of the other projects on this machine. The search only reads
// them; what is found is shown apart from mem's own, with where it is.

const (
	// ReadsProjects and ReadsHosted are the words that may stand among the
	// folders in Options.Reads: search the other projects' mem too; and show
	// what is found to a hosted model (the caller's to heed: RunRequest.Wide).
	ReadsProjects = "projects"
	ReadsHosted   = "hosted"

	// FarHead begins what mem's search shows of what it found elsewhere, in
	// a prompt's part and in mem.Find's answer: whoever has to know whether
	// a conversation holds any looks for it.
	FarHead = "From outside this project's mem"

	// memFarMargin is how much closer in meaning a row from elsewhere must
	// be than one of the project's own to be shown before it, or at all:
	// there are many more of them, and few are about this project.
	memFarMargin = 0.05
	// memFarStands is how far above the average of all that is elsewhere a
	// row must be, for one part of a prompt, for the prompt to bring it: a
	// long prompt is rather close to everything. memFarCrowd is how many rows
	// make an average. (Set by reading what 60 prompts of a person's brought
	// from 4,000 paragraphs of their notes, TestMemReachLive: 41 lines of 110
	// bore on the prompt; with this, 35 of 58.)
	memFarStands = 0.32
	memFarCrowd  = 200
	// memFarWait is how long a search waits for what is elsewhere, which is
	// read in the background and takes longer now and then: what was read
	// before is the answer then. memFarFinds is how many rows from elsewhere
	// mem.Find shows.
	memFarWait  = 200 * time.Millisecond
	memFarFinds = 5
	// memFarCopied is how much of a row, in one piece, mem keeps no copy of:
	// shorter ones, a path or a name, may be in anyone's words.
	memFarCopied = 40

	// memPlaceFile, beside a mem's journal, holds the folder of the project
	// it is of, for another project's search to name.
	memPlaceFile = "project"
)

// memReach is what the search of one project's mem reads besides it.
type memReach struct {
	data     string // Options.Dir
	own      string // the project's mem folder
	notes    []*noteFolder
	projects bool
	// embed makes the vectors of what is elsewhere; nil makes none, and those
	// made before are used all the same. kept is that there is a server, and
	// it is kept from it (Options.EmbedReads).
	embed *memEmbedder
	kept  bool
}

// newMemReach is the reach o gives project's mem; nil for none.
func newMemReach(o Options, project string) *memReach {
	r := &memReach{data: o.Dir, own: memDir(o.Dir, project), kept: o.Embeddings != "" && !o.EmbedReads}
	if o.EmbedReads {
		r.embed = newMemEmbedder(o.Embeddings)
	}
	for _, s := range o.Reads {
		switch s {
		case ReadsHosted:
		case ReadsProjects:
			r.projects = true
		default:
			r.notes = append(r.notes, openNoteFolder(o.Dir, s))
		}
	}
	if !r.projects && len(r.notes) == 0 {
		return nil
	}
	return r
}

// what names what r reads, for the model and the person.
func (r *memReach) what() string {
	var what []string
	if len(r.notes) > 0 {
		what = append(what, "the user's notes")
	}
	if r.projects {
		what = append(what, "the mem of other projects here")
	}
	return strings.Join(what, " and ")
}

// farPlace is one place elsewhere as it was read: a folder of notes, whose
// rows are named by their files, or the mem of the project in folder at.
type farPlace struct {
	at   string
	snap memSnapshot
}

// farRow is a row found elsewhere.
type farRow struct {
	memScored
	at string // the project's folder; "" for a note
}

// ready waits for the notes to be read a first time, as long as
// noteLookWait: thousands of them take seconds. mem.Find's call does it before
// it locks mem.
func (r *memReach) ready(ctx context.Context) {
	for _, f := range r.notes {
		f.read(ctx)
	}
}

// places reads what is elsewhere, all of it at once, and gives what could be
// read in memFarWait: a search may read it with this project's mem locked,
// and a gnosh in another project may be doing the same.
func (r *memReach) places(ctx context.Context) []farPlace {
	ctx, cancel := context.WithTimeout(ctx, memFarWait)
	defer cancel()
	dirs := r.others()
	out := make([]farPlace, len(dirs)+len(r.notes))
	var wg sync.WaitGroup
	few := make(chan struct{}, 8)
	for i, dir := range dirs {
		wg.Go(func() {
			few <- struct{}{}
			defer func() { <-few }()
			at, ok := memPlace(ctx, dir)
			if !ok {
				return
			}
			if s, ok, err := keptMemSnapshot(ctx, dir); err == nil && ok {
				out[i] = farPlace{at: at, snap: s}
			}
		})
	}
	for i, f := range r.notes {
		wg.Go(func() { out[len(dirs)+i] = farPlace{snap: f.read(ctx)} })
	}
	wg.Wait()
	return slices.DeleteFunc(out, func(p farPlace) bool { return len(p.snap.rows) == 0 })
}

// others is the mem folders of the other projects, when r reads them.
func (r *memReach) others() (dirs []string) {
	if !r.projects {
		return nil
	}
	entries, _ := os.ReadDir(r.data)
	for _, d := range entries {
		dir := filepath.Join(r.data, d.Name(), "mem")
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") || dir == r.own {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "journal.jsonl")); err == nil {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// memWarms is the projects, by their mem's folder, whose reach this process is
// reading ahead.
var memWarms = struct {
	sync.Mutex
	running map[string]bool
}{running: map[string]bool{}}

// warmSoon reads, in the background, what is elsewhere, and has the vectors
// made that it lacks: gnosh's main process does it as a session starts, ahead
// of the first search, and with each prompt (memrecall.go).
func (r *memReach) warmSoon() {
	memWarms.Lock()
	defer memWarms.Unlock()
	if memWarms.running[r.own] {
		return
	}
	memWarms.running[r.own] = true
	go func() {
		r.warm()
		memWarms.Lock()
		defer memWarms.Unlock()
		delete(memWarms.running, r.own)
	}()
}

// warm asks for one batch of vectors at a time, whatever there is to do: the
// server answers the searches of the project's own mem in between.
func (r *memReach) warm() {
	ctx := context.Background()
	for _, f := range r.notes {
		f.read(ctx)
		f.fill(ctx, r.embed)
	}
	if r.embed == nil {
		return
	}
	for _, dir := range r.others() {
		s, ok, err := keptMemSnapshot(ctx, dir)
		if err != nil || !ok || !s.lacksVectors(r.embed.model()) {
			continue
		}
		if err := fillMemVectorsNow(ctx, dir, r.embed); err != nil {
			return // the server is down: the next prompt tries again
		}
	}
}

// farKinds are the kinds of rows shown from elsewhere. A rule is one: what
// the person ruled in another project often holds here.
var farKinds = []string{"note", "rule", "fact", "item", "thought"}

// nearFar is the rows of places at least least close to q, closest first,
// without those the session was shown (nil: none was): of a note its closest
// paragraph, and a text that stands in several places once. With stands, a
// row has to stand out from the rest as well (memFarStands), for one part of
// q or another: a part that is close to everything does not hide what another
// is close to.
func nearFar(places []farPlace, q memQueryVecs, least float64, stands bool, shown func(farRow) bool) []farRow {
	var all, out []farRow
	var near []float64 // how close each of all is to each part of q
	bars := make([]float64, len(q.vecs))
	for _, p := range places {
		p.snap.each(q.vecs, q.model, farKinds, func(r memRow, to []float64) {
			all, near = append(all, farRow{memScored: memScored{memRow: r}, at: p.at}), append(near, to...)
			for i, c := range to {
				bars[i] += c
			}
		})
	}
	for i, sum := range bars {
		bars[i] = least
		if stands && len(all) >= memFarCrowd {
			bars[i] = max(least, sum/float64(len(all))+memFarStands)
		}
	}
	for _, r := range all {
		for i, bar := range bars {
			if near[i] >= bar {
				r.score = max(r.score, near[i])
			}
		}
		near = near[len(bars):]
		if r.score > 0 && (shown == nil || !shown(r)) {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	return eachOnce(out)
}

// holdFar is the rows of places that hold every word of words, in any case,
// newest notes first. Words of one or two characters are not looked for:
// they are parts of most others.
func holdFar(places []farPlace, words string) []farRow {
	var terms []string
	for _, w := range strings.Fields(strings.ToLower(words)) {
		if utf8.RuneCountInString(w) >= 3 {
			terms = append(terms, w)
		}
	}
	if len(terms) == 0 {
		return nil
	}
	var out []farRow
	for _, p := range places {
		for _, r := range p.snap.rows {
			if !slices.Contains(farKinds, r.kind) || r.status == "forgotten" {
				continue
			}
			text := strings.ToLower(r.text())
			if !slices.ContainsFunc(terms, func(w string) bool { return !strings.Contains(text, w) }) {
				out = append(out, farRow{memScored: memScored{memRow: r}, at: p.at})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].day > out[j].day })
	return eachOnce(out)
}

// eachOnce is rows with one row of each note, the first, and each text once.
func eachOnce(rows []farRow) []farRow {
	seen := map[string]bool{}
	return slices.DeleteFunc(rows, func(r farRow) bool {
		file := ""
		if r.kind == "note" {
			file = "note " + r.name
		}
		if seen[file] || seen["text "+r.title] {
			return true
		}
		seen["text "+r.title] = true
		if file != "" {
			seen[file] = true
		}
		return false
	})
}

// find is what mem.Find shows from elsewhere: the rows holding all the
// words, then those close to q in meaning.
func (r *memReach) find(ctx context.Context, words string, q memQueryVecs) []farRow {
	places := r.places(ctx)
	rows := eachOnce(append(holdFar(places, words), nearFar(places, q, memFindScore+memFarMargin, false, nil)...))
	return rows[:min(len(rows), memFarFinds)]
}

// key is what a session is noted to have been shown of r (Lazy.show): its
// text, which may stand in several places, and not its note, whose other
// paragraphs may answer another prompt.
func (r farRow) key() string { return "\x00" + r.title }

// shown is r as it is shown: where it is from, of a note its file and the day
// that was last written; and its text, of another project's row as recall shows
// one.
func (r farRow) shown() (from, text string) {
	if r.kind == "note" {
		return "note " + memEscape(memLine(r.name, len(r.name)*2)) + " (" + r.day + ")", memEscape(memLine(r.title, 220))
	}
	return "in " + memEscape(memLine(r.at, 200)), strings.TrimSpace(strings.TrimPrefix(memRecallLine(r.memRow), "- "))
}

// line is r in the list of what was found.
func (r farRow) line() string {
	from, text := r.shown()
	return "- " + from + ": " + text + "\n"
}

// copyOf reports whether text holds one of rows as Find showed it, or
// memFarCopied bytes in a row of one, however a program cut it.
func copyOf(rows []farRow, text string) bool {
	for _, r := range rows {
		for _, shown := r.shown(); shown != ""; shown = shown[1:] {
			if strings.Contains(text, shown[:min(len(shown), memFarCopied)]) {
				return true
			}
			if len(shown) <= memFarCopied {
				break
			}
		}
	}
	return false
}

// farBlock is rows as they are shown, under FarHead; "" for none.
func farBlock(rows []farRow) string {
	if len(rows) == 0 {
		return ""
	}
	head := FarHead + ", read-only: it may be old, or hold only where it was learned."
	if slices.ContainsFunc(rows, func(r farRow) bool { return r.kind == "note" }) {
		head += " Read a note's file for the whole of it."
	}
	if slices.ContainsFunc(rows, func(r farRow) bool { return r.kind != "note" }) {
		head += " `gnosh mem --cwd DIR show NAME` shows another project's in full."
	}
	var b strings.Builder
	b.WriteString(head + "\n")
	for _, r := range rows {
		b.WriteString(r.line())
	}
	return b.String()
}

// memPlace is the folder of the project whose mem is in dir. A mem made
// before gnosh kept it is named by its key, without the hash. ok is false
// for a project whose folder is gone: what it knew was of that folder.
func memPlace(ctx context.Context, dir string) (at string, ok bool) {
	key := filepath.Base(filepath.Dir(dir))
	b, err := os.ReadFile(filepath.Join(dir, memPlaceFile))
	root := strings.TrimSpace(string(b))
	if err != nil || root == "" || projectKey(root) != key {
		if i := strings.LastIndex(key, "-"); i > 0 {
			key = key[:i]
		}
		return key, true
	}
	if !memThere(ctx, root) {
		return "", false
	}
	if filepath.Base(root) == ".git" {
		root = filepath.Dir(root)
	}
	return root, true
}

// memRoots is the looks for projects' folders that are under way.
var memRoots = struct {
	sync.Mutex
	m map[string]*memRootLook
}{m: map[string]*memRootLook{}}

// memRootLook is one look for a folder; done is closed when it ends.
type memRootLook struct {
	done  chan struct{}
	there bool
}

// memThere reports whether the folder root is there. The look is made in the
// background, once at a time, and waited for no longer than ctx allows: on a
// mount that does not answer it never ends, and the folder is not there.
func memThere(ctx context.Context, root string) bool {
	memRoots.Lock()
	l := memRoots.m[root]
	if l == nil {
		l = &memRootLook{done: make(chan struct{})}
		memRoots.m[root] = l
		go func() {
			_, err := os.Stat(root)
			l.there = err == nil
			memRoots.Lock()
			delete(memRoots.m, root)
			memRoots.Unlock()
			close(l.done)
		}()
	}
	memRoots.Unlock()
	select {
	case <-l.done:
		return l.there
	case <-ctx.Done():
		return false
	}
}

// keepMemPlace notes, beside project's mem when it has one, which folder it
// is of (memPlace). It is best effort: without it the project goes by its key.
func keepMemPlace(data, project string) {
	root := memRoot(data, project)
	dir := keyedMemDir(data, root)
	if _, err := os.Stat(filepath.Join(dir, "journal.jsonl")); err != nil {
		return
	}
	path := filepath.Join(dir, memPlaceFile)
	if b, err := os.ReadFile(path); err == nil && string(b) == root+"\n" {
		return
	}
	_ = os.WriteFile(path, []byte(root+"\n"), 0o600)
}

// line is what /mem says of what mem's search reads besides mem; "" for
// nothing.
func (r *memReach) line(ctx context.Context) string {
	if r == nil {
		return ""
	}
	r.ready(ctx)
	notes, read, all, projects := map[string]bool{}, 0, 0, 0
	for _, p := range r.places(ctx) {
		if p.at != "" {
			projects++
			continue
		}
		for i, row := range p.snap.rows {
			notes[row.name] = true
			all++
			if p.snap.vecs[p.snap.hash(i)] != nil {
				read++
			}
		}
	}
	var what []string
	if len(r.notes) > 0 {
		s := memPlural(len(notes), "note")
		if (r.embed != nil || read > 0) && all > 0 {
			s += " (" + strconv.Itoa(100*read/all) + "% read for meaning)"
		}
		what = append(what, s)
	}
	if r.projects {
		what = append(what, "the mem of "+memPlural(projects, "other project"))
	}
	s := "mem's search also reads, and never changes, " + strings.Join(what, " and ") + " (memReads)"
	if r.kept {
		s += ", by their words alone: memEmbeddingsUrl is not on this machine, or not from your own settings"
	}
	return s
}
