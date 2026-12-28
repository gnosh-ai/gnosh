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
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Mem's reach (the option memReads; spec/DECISIONS.md items 496 and 511): mem
// is a project's own, and what was learned in another stayed there. So its
// search reads the mem of the other projects on this machine too, unless the
// person keeps the project apart (Lazy.MemStart). It only reads them; what is
// found is shown apart from mem's own, with where it is.

const (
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
	// from 4,000 paragraphs that an agent had noted down over months: 41 lines
	// of 110 bore on the prompt; with this, 35 of 58.)
	memFarStands = 0.32
	memFarCrowd  = 200
	// mem.Find shows memFarFinds rows from elsewhere, and about memFarShown
	// bytes of the text of one: mem.Show has none of them.
	memFarFinds = 5
	memFarShown = 600
	// memFarCopied is how much of a row, in one piece, mem keeps no copy of:
	// shorter ones, a path or a name, may be in anyone's words.
	memFarCopied = 40

	// memPlaceFile, beside a mem's journal, holds the folder of the project
	// it is of, for another project's search to name. While memApartDir, there
	// too, holds a file, the mem is kept apart: its search reads no other's,
	// and theirs leave it out. Each file names a folder whose sessions say so.
	memPlaceFile = "project"
	memApartDir  = "apart"
)

// memFarWait is how long a search waits for what is elsewhere. (A variable
// only so tests can lengthen it.)
var memFarWait = 200 * time.Millisecond

// memReach is what the search of one project's mem reads besides it.
type memReach struct {
	data string // Options.Dir
	own  string // the project's mem folder
	// embed makes the vectors of what is elsewhere; nil makes none, and those
	// made before are used all the same. kept is that there is a server, and
	// it is kept from it (Options.EmbedReads).
	embed *memEmbedder
	kept  bool
}

// newMemReach is the reach o gives the mem in folder own.
func newMemReach(o Options, own string) *memReach {
	r := &memReach{data: o.Dir, own: own, kept: o.Embeddings != "" && !o.EmbedReads}
	if o.EmbedReads {
		r.embed = newMemEmbedder(o.Embeddings)
	}
	return r
}

// farPlace is the mem of the project in folder at, as it was read.
type farPlace struct {
	at   string
	snap memSnapshot
}

// farRow is a row found elsewhere: in the mem of the project in folder at.
type farRow struct {
	memScored
	at string
}

// farFound is what the finds of one input came to elsewhere: the rows they
// showed, and the words they were given.
type farFound struct {
	rows  []farRow
	words []string
}

// places reads what is elsewhere, all of it at once, and gives what could be
// read in memFarWait: a search may read it with this project's mem locked,
// and a gnosh in another project may be doing the same.
func (r *memReach) places(ctx context.Context) []farPlace {
	ctx, cancel := context.WithTimeout(ctx, memFarWait)
	defer cancel()
	dirs := r.others()
	out := make([]farPlace, len(dirs))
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
	wg.Wait()
	return slices.DeleteFunc(out, func(p farPlace) bool { return len(p.snap.rows) == 0 })
}

// others is the mem folders of the other projects, the one last worked in
// first, without those kept apart; none for a project that is.
func (r *memReach) others() []string {
	if len(memApart(r.own)) > 0 {
		return nil
	}
	at := map[string]time.Time{}
	entries, _ := os.ReadDir(r.data)
	for _, d := range entries {
		dir := filepath.Join(r.data, d.Name(), "mem")
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") || dir == r.own || len(memApart(dir)) > 0 {
			continue
		}
		if fi, err := os.Stat(filepath.Join(dir, "journal.jsonl")); err == nil {
			at[dir] = fi.ModTime()
		}
	}
	return slices.SortedFunc(maps.Keys(at), func(a, b string) int { return cmp.Or(at[b].Compare(at[a]), strings.Compare(a, b)) })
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
	if r.embed == nil {
		return
	}
	ctx := context.Background()
	for _, dir := range r.others() {
		s, ok, err := keptMemSnapshot(ctx, dir)
		if err != nil || !ok || !s.lacksVectors(r.embed.model()) {
			continue
		}
		if err := fillMemVectorsOf(ctx, dir, r.embed, false); err != nil {
			return // the server is down: the next prompt tries again
		}
	}
}

// farKinds are the kinds of rows shown from elsewhere. A rule is one: what
// the person ruled in another project often holds here.
var farKinds = []string{"rule", "fact", "item", "thought"}

// nearFar is the rows of places at least least close to q, closest first,
// without those the session was shown (nil: none was), and a text that stands
// in several places once. With stands, a row has to stand out from the rest as
// well (memFarStands), for one part of q or another: a part that is close to
// everything does not hide what another is close to.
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

// holdFar is the rows of places that hold every word of words, in any case.
// Words of one or two characters are not looked for: they are parts of most
// others.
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
	return eachOnce(out)
}

// eachOnce is rows with each text once, where it stands first.
func eachOnce(rows []farRow) []farRow {
	seen := map[string]bool{}
	return slices.DeleteFunc(rows, func(r farRow) bool {
		had := seen[r.title]
		seen[r.title] = true
		return had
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
// text, which may stand in several places.
func (r farRow) key() string { return "\x00" + r.title }

// shown is r's text as recall shows a row of the project's own, or with long
// as mem.Find shows one of these.
func (r farRow) shown(long bool) string {
	return strings.TrimSpace(strings.TrimPrefix(memRecallLine(r.memRow, long), "- "))
}

// line is r in the list of what was found, with where it is from.
func (r farRow) line(long bool) string {
	return "- in " + memEscape(memLine(r.at, 200)) + ": " + r.shown(long) + "\n"
}

// copyOf reports whether text holds one of rows as Find showed it, or
// memFarCopied bytes in a row of one, however a program cut it.
func copyOf(rows []farRow, text string) bool {
	for _, r := range rows {
		for shown := r.shown(true); shown != ""; shown = shown[1:] {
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

// farBlock is rows as a prompt brings them, or with long as mem.Find shows
// them, under FarHead; "" for none.
func farBlock(rows []farRow, long bool) string {
	if len(rows) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(FarHead + ", read-only: it may be old, or hold only where it was learned.")
	if !long {
		b.WriteString(" `mem.Find(\"words\")` shows more of each.")
	}
	b.WriteString("\n")
	for _, r := range rows {
		b.WriteString(r.line(long))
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

// keepMemPlace notes, beside the mem in dir when there is one, that it is of
// the project in root (memPlace). It is best effort: without it the project
// goes by its key.
func keepMemPlace(dir, root string) {
	if _, err := os.Stat(filepath.Join(dir, "journal.jsonl")); err != nil || root == "" {
		return
	}
	path := filepath.Join(dir, memPlaceFile)
	if b, err := os.ReadFile(path); err == nil && string(b) == root+"\n" {
		return
	}
	_ = os.WriteFile(path, []byte(root+"\n"), 0o600)
}

// memApart is the folders whose sessions keep the mem in dir apart, by the
// file that says so; none for a mem that is not.
func memApart(dir string) map[string]string {
	from := map[string]string{}
	marks, _ := os.ReadDir(filepath.Join(dir, memApartDir))
	for _, m := range marks {
		path := filepath.Join(dir, memApartDir, m.Name())
		b, _ := os.ReadFile(path)
		from[path] = string(b)
	}
	return from
}

// keepMemApart notes whether the sessions of folder from keep the mem in dir
// apart, before there is one: what the first keeps is not for others either.
// A project's settings are those of the folder a session starts in, so one
// that starts in another folder of the project takes nothing back, nor does
// one that says so for itself alone (not lasting); a folder that is gone says
// nothing any more.
func keepMemApart(dir, from string, apart, lasting bool) {
	mark := filepath.Join(dir, memApartDir, projectKey(from))
	var err error
	if apart {
		if err = os.MkdirAll(filepath.Dir(mark), 0o700); err == nil {
			err = os.WriteFile(mark, []byte(from), 0o600)
		}
	}
	for path, at := range memApart(dir) {
		if _, gone := os.Stat(at); path == mark && !apart && lasting || errors.Is(gone, fs.ErrNotExist) {
			err = cmp.Or(err, os.Remove(path))
		}
	}
	if err != nil {
		slog.Warn("whether this project's mem is kept apart from the others' could not be noted", "error", err)
	}
}

// line is what /mem says of what mem's search reads besides mem; "" for
// nothing.
func (r *memReach) line(ctx context.Context) string {
	if r == nil {
		return ""
	}
	if from := memApart(r.own); len(from) > 0 {
		return "mem and your other projects' are kept apart: memReads is \"none\" for sessions in " + strings.Join(slices.Sorted(maps.Values(from)), ", ")
	}
	n := len(r.places(ctx))
	if n == 0 {
		return ""
	}
	s := "mem's search also reads, and never changes, the mem of " + memPlural(n, "other project") + " (memReads)"
	if r.kept {
		s += ", by their words alone: memEmbeddingsUrl is not on this machine, or not from your own settings"
	}
	return s
}
