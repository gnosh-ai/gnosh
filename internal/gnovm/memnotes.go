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
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	lock "github.com/gnosh-ai/gnosh/internal/filelock"
)

// A folder of notes: Markdown files the person keeps, or another agent wrote
// for them, which mem's search reads and never writes (memreach.go). Each
// paragraph is a row. The files are read into memory, and again when they
// change; only the paragraphs' vectors are kept on disk, under gnosh's own
// data, each under the hash of its text as mem's are.

const (
	// noteStale is how long what was read of a folder stands before its
	// files are looked through again, and noteLookWait how long such a look
	// is waited for by all who want it: one that takes longer goes on by
	// itself, or never ends (a mount that does not answer).
	noteStale    = 10 * time.Second
	noteLookWait = 5 * time.Second
	// noteMost is how many files of a folder are read, noteMax how large
	// one may be, noteLeast how many characters make a paragraph, and
	// noteLong how many bytes of one are kept.
	noteMost  = 20000
	noteMax   = 1 << 20
	noteLeast = 24
	noteLong  = 4000
)

// noteFolder is one folder of notes, as this process last read it.
type noteFolder struct {
	data string // gnosh's folder for machines, where the vectors go
	path string // as the person's settings name it

	mu      sync.Mutex
	snap    memSnapshot
	at      time.Time       // when the files were last looked through
	busy    chan struct{}   // closed when the look under way ends; nil for none
	since   time.Time       // when that look began
	refused map[string]bool // hashes of texts the server will not embed
	failing bool            // the last try to make vectors failed

	// Only the look under way reads and writes these.
	files  map[string]noteFile
	vecsAt int64
}

// noteFile is a note as it was read: again once its size or time changes.
type noteFile struct {
	size int64
	mod  time.Time
	rows []memRow
}

// noteFolders keeps this process's folders, by data folder and path.
var noteFolders = struct {
	sync.Mutex
	m map[string]*noteFolder
}{m: map[string]*noteFolder{}}

func openNoteFolder(data, path string) *noteFolder {
	noteFolders.Lock()
	defer noteFolders.Unlock()
	key := data + "\x00" + path
	f := noteFolders.m[key]
	if f == nil {
		f = &noteFolder{data: data, path: path, refused: map[string]bool{}}
		noteFolders.m[key] = f
	}
	return f
}

// vectorsPath is where the vectors of the folder's paragraphs are kept.
func (f *noteFolder) vectorsPath() string {
	return filepath.Join(f.data, ".notes", projectKey(f.path)+".db")
}

// read is the folder's paragraphs with their vectors. The files are looked
// through again, in the background, when that was more than noteStale ago;
// when that takes longer than ctx or noteLookWait allows, what was read before
// is the answer.
func (f *noteFolder) read(ctx context.Context) memSnapshot {
	f.mu.Lock()
	if f.busy == nil && time.Since(f.at) > noteStale {
		done := make(chan struct{})
		f.busy, f.since = done, time.Now()
		go func() {
			f.look()
			f.mu.Lock()
			f.busy, f.at = nil, time.Now()
			f.mu.Unlock()
			close(done)
		}()
	}
	busy, wait := f.busy, time.Until(f.since.Add(noteLookWait))
	f.mu.Unlock()
	if busy != nil && wait > 0 {
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		select {
		case <-busy:
		case <-ctx.Done():
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap
}

// look reads the files that changed since the last look, and the vectors
// when they did.
func (f *noteFolder) look() {
	files, changed, err := f.walk()
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("a folder of notes could not be read", "error", err)
		}
		files, changed = nil, len(f.files) > 0
	}
	f.mu.Lock()
	snap := f.snap
	f.mu.Unlock()
	if changed {
		f.files = files
		snap.rows, snap.hashes = nil, nil
		for _, at := range slices.Sorted(maps.Keys(files)) {
			snap.rows = append(snap.rows, files[at].rows...)
		}
		snap.hashes = make([]string, len(snap.rows))
		for i, r := range snap.rows {
			snap.hashes[i] = r.hash()
		}
	}
	if vecs, model, n, err := f.vectors(f.vecsAt); err != nil {
		slog.Warn("the notes' vectors could not be read; they are found by words", "error", err)
	} else if n != f.vecsAt {
		snap.vecs, snap.model, f.vecsAt = vecs, model, n
	}
	f.mu.Lock()
	f.snap = snap
	f.mu.Unlock()
}

// walk is the folder's notes, those that have not changed as they were read
// before; changed says whether any did, came or went. An index of the notes
// (MEMORY.md) only repeats them, and is passed over, as is what lies in a
// hidden folder, is no regular file, or has a name that cannot be shown.
func (f *noteFolder) walk() (files map[string]noteFile, changed bool, err error) {
	real, err := filepath.EvalSymlinks(f.path)
	if err != nil {
		return nil, false, err
	}
	type found struct {
		path, at string
		noteFile
		read bool
	}
	var anew []*found
	files = map[string]noteFile{}
	err = filepath.WalkDir(real, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == real {
				return err
			}
			return nil // one that cannot be read is passed over
		}
		name := d.Name()
		if d.IsDir() {
			if p != real && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(name), ".md") || name == "MEMORY.md" {
			return nil
		}
		fi, err := d.Info()
		if err != nil || fi.Size() > noteMax {
			return nil
		}
		if len(files)+len(anew) == noteMost {
			return filepath.SkipAll
		}
		rel, err := filepath.Rel(real, p)
		if err != nil || strings.ContainsFunc(rel, unprinted) {
			return nil
		}
		at := filepath.Join(f.path, rel)
		if had, ok := f.files[at]; ok && had.size == fi.Size() && had.mod.Equal(fi.ModTime()) {
			files[at] = had
			return nil
		}
		anew = append(anew, &found{path: p, at: at, noteFile: noteFile{size: fi.Size(), mod: fi.ModTime()}})
		return nil
	})
	// Several at a time: a first look may find thousands.
	var wg sync.WaitGroup
	next := make(chan *found)
	for range min(len(anew), runtime.GOMAXPROCS(0), 8) {
		wg.Go(func() {
			for n := range next {
				if b, err := os.ReadFile(n.path); err == nil {
					n.rows, n.read = noteRows(n.at, n.mod.Format(time.DateOnly), string(b)), true
				}
			}
		})
	}
	for _, n := range anew {
		next <- n
	}
	close(next)
	wg.Wait()
	for _, n := range anew {
		if n.read {
			files[n.at], changed = n.noteFile, true
		}
	}
	return files, changed || len(files) != len(f.files), err
}

// vectors is the vectors kept for the folder, when they have changed since
// had, the count of writes they were last read at.
func (f *noteFolder) vectors(had int64) (map[string][]int8, string, int64, error) {
	if _, err := os.Stat(f.vectorsPath()); err != nil {
		return nil, "", had, nil // none made yet
	}
	v, err := openMemVectors(f.vectorsPath())
	if err != nil {
		return nil, "", had, err
	}
	defer v.close()
	n, _, err := v.version()
	if err != nil || n == had {
		return nil, "", had, err
	}
	vecs, model, err := v.all()
	return vecs, model, n, err
}

// fill makes the vectors the folder's paragraphs lack, and deletes those of
// texts that are gone. One gnosh does it at a time.
func (f *noteFolder) fill(ctx context.Context, e *memEmbedder) {
	f.mu.Lock()
	rows, unread := f.snap.rows, f.unread(e.model())
	f.mu.Unlock()
	if e == nil || !unread {
		return
	}
	err := f.fillNow(ctx, rows, e)
	if errors.Is(err, lock.ErrContended) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil && !f.failing {
		slog.Warn("the notes' vectors could not be made; they are found by words until they are", "error", err)
	}
	f.failing = err != nil
	if err == nil {
		f.at = time.Time{} // the next search reads them
	}
}

// unread reports whether a paragraph lacks a vector the server would make,
// now with model ("": not known), or a vector its paragraph. A folder that
// holds nothing lacks nothing: one that is away for a while (a disk that is
// not there) keeps its vectors. It is called with the folder's lock held.
func (f *noteFolder) unread(model string) bool {
	if len(f.snap.rows) == 0 {
		return false
	}
	have, stale := map[string]bool{}, model != "" && f.snap.model != model
	for _, h := range f.snap.hashes {
		if (stale || f.snap.vecs[h] == nil) && !f.refused[h] {
			return true
		}
		have[h] = true
	}
	for h := range f.snap.vecs {
		if !have[h] {
			return true
		}
	}
	return false
}

func (f *noteFolder) fillNow(ctx context.Context, rows []memRow, e *memEmbedder) error {
	if err := mkdirSync(filepath.Dir(f.vectorsPath())); err != nil {
		return err
	}
	release, err := lock.TryFile(f.vectorsPath() + ".lock")
	if err != nil {
		return err
	}
	defer release()
	v, err := openMemVectors(f.vectorsPath())
	if err != nil {
		return err
	}
	defer v.close()
	have, err := v.madeBy(e.model())
	if err != nil {
		return err
	}
	f.mu.Lock()
	refused := maps.Clone(f.refused)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.refused = refused
	}()
	var todo []memRow
	for _, r := range rows {
		if h := r.hash(); !have[h] && !refused[h] {
			have[h] = true
			todo = append(todo, r)
		}
	}
	for len(todo) > 0 {
		batch := todo[:min(len(todo), memEmbedBatch)]
		todo = todo[len(batch):]
		hashes, vecs, model, err := e.fillBatch(ctx, batch, refused)
		if err != nil {
			return err
		}
		if err := v.put(model, hashes, vecs); err != nil {
			return err
		}
	}
	return v.keepOnly(rows)
}

var (
	noteHeadingRe = regexp.MustCompile(`^#{1,6}\s+`)
	noteEntryRe   = regexp.MustCompile(`^(?:[-*+]|\d+[.)])\s+`)
	noteLinkRe    = regexp.MustCompile(`\[\[[^\]]*\]\]|\]\([^)\s]*\)|https?://\S+`)
)

// noteRows is the paragraphs of the note at path, last written on day. Of
// its front matter only the description counts. A list's entries are
// paragraphs of their own, and each paragraph has its heading before it. One
// that is links and little else ("Related: …") says nothing to be found by,
// and one that holds a secret (noteSecret) would be shown: both are left out.
// A text that only looks like a key made at random may be an id, which mem
// has its agent say (memnotsecret.go) and a note cannot: it is shown as "…".
func noteRows(path, day, text string) []memRow {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	file := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	var rows []memRow
	add := func(heading, p string) {
		p = memCut(strings.Join(strings.Fields(p), " "), noteLong)
		said := p
		if heading != "" && p != "" {
			said = heading + ": " + p
		}
		said = strings.Map(func(r rune) rune {
			if unprinted(r) {
				return -1
			}
			return r
		}, said)
		if utf8.RuneCountInString(said) < noteLeast || noteSecret(file, heading, p) {
			return
		}
		toks, _ := randomTokens(said)
		for _, tok := range toks {
			said = strings.ReplaceAll(said, tok, "…")
		}
		rows = append(rows, memRow{kind: "note", name: path, title: said, day: day})
	}
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		if front, body, ok := strings.Cut(rest, "\n---\n"); ok {
			text = body
			for line := range strings.Lines(front) {
				if about, ok := strings.CutPrefix(line, "description:"); ok {
					add("", strings.Trim(strings.TrimSpace(about), `"'`))
				}
			}
		}
	}
	heading, cur, fenced, armored := "", "", false, false
	flush := func() {
		if !linksAlone(cur) {
			add(heading, cur)
		}
		cur = ""
	}
	for line := range strings.Lines(text) {
		t := strings.TrimSpace(line)
		switch {
		case armored:
			armored = !strings.HasPrefix(t, "-----END")
		case strings.HasPrefix(t, "-----BEGIN"):
			armored = !strings.Contains(t, "-----END") // a key, whole
		case strings.HasPrefix(t, "```"):
			fenced = !fenced
		case t == "":
			flush()
		case !fenced && noteHeadingRe.MatchString(t):
			flush()
			heading = noteHeadingRe.ReplaceAllString(t, "")
		case !fenced && noteEntryRe.MatchString(t):
			flush()
			cur = t
		default:
			cur += " " + t
		}
	}
	flush()
	return rows
}

var (
	// notePlain takes out Markdown's marks, which part a secret from its name
	// ("**Password:** …", "| password | … |").
	notePlain = strings.NewReplacer("*", "", "`", "", "|", " ")
	// noteNamed is a text behind a word that names a secret, with a space and
	// signs between: mem's own check wants "=", ":" or "is" there.
	noteNamed = regexp.MustCompile(`(?i)\b(?:passw(?:or)?ds?|passphrase|pwd?|secret|token|creds|credentials?|(?:api|access|secret|private)[ _-]?key)\b\W{0,4}[\s:=]\W{0,4}(\S+)`)
	// noteAbout is what a heading, a file or a table's head says when what
	// stands under it is secrets.
	noteAbout = regexp.MustCompile(`(?i)\b(?:passw(?:or)?ds?|passphrases?|pwd?|secrets?|creds|credentials?|logins?|(?:api|access|secret|private)[ _-]?keys?)\b`)
	// notePassword is a password named in a paragraph, which may give it a few
	// words later.
	notePassword = regexp.MustCompile(`(?i)passw(?:or)?d|passphrase|\b(?:pwd?|creds|credentials?)\b`)
	// noteTableRe is the line under a table's head.
	noteTableRe = regexp.MustCompile(`\|\s*:?-{3,}`)
	// noteHarmless is a key's fingerprint, which is public, a day with its
	// time, and a version, alone or behind a name.
	noteHarmless = regexp.MustCompile(`^SHA256:|^\d{4}-\d\d-\d\d|^[A-Za-z-]*\d+(?:\.\d+)+(?:-\w+)?$`)
)

// noteSecret reports whether p, a paragraph under heading in the note file,
// holds a secret: what mem would not keep (knownSecret), and, since here
// nobody is asked, any text that may be one right behind a secret's name, or
// under a heading, in a file or in a table that says it is about them; and
// one that looks random in a paragraph that names a password at all.
func noteSecret(file, heading, p string) bool {
	plain := strings.TrimSpace(notePlain.Replace(noteEntryRe.ReplaceAllString(p, "")))
	if what, _ := knownSecret(heading + ": " + plain); what != "" {
		return true
	}
	about := strings.NewReplacer("-", " ", "_", " ").Replace(file) + " " + heading
	low := lowerASCII(about + " " + plain)
	if !slices.ContainsFunc([]string{"pass", "pw", "secret", "token", "cred", "key", "login"}, func(w string) bool { return strings.Contains(low, w) }) {
		return false // each name has one of these in it, and is slow to look for
	}
	for _, m := range noteNamed.FindAllStringSubmatch(plain, -1) {
		if maySecret(m[1], 1) {
			return true
		}
	}
	if at := noteTableRe.FindStringIndex(p); at != nil {
		about += " " + p[:at[0]]
	}
	turns := 0
	switch {
	case noteAbout.MatchString(about):
		turns = 1
	case notePassword.MatchString(plain):
		turns = 4
	default:
		return false
	}
	return slices.ContainsFunc(strings.Fields(plain), func(v string) bool { return maySecret(v, turns) })
}

// maySecret reports whether v may be a password or a key where one is
// expected: eight characters or more, with digits among letters that turn
// from one kind to another at so many places (kindTurns), or a sign that
// words are not written with.
func maySecret(v string, turns int) bool {
	v = strings.Trim(v, "\"',;:.?()<>[]")
	if len(v) < 8 || !secretValue(v) || address.MatchString(v) || noteHarmless.MatchString(v) {
		return false
	}
	n, mixed := kindTurns(v)
	if turns > 1 {
		return mixed && n >= turns
	}
	return n > 0 && strings.ContainsAny(v, "0123456789") || strings.ContainsAny(strings.TrimSuffix(v, "!"), "!$%^&")
}

// unprinted reports whether r would act on a terminal, or turn the order the
// text around it is drawn in.
func unprinted(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }

// linksAlone reports whether p is links with less than a paragraph's worth
// of letters and digits (noteLeast) beside them.
func linksAlone(p string) bool {
	rest := noteLinkRe.ReplaceAllString(p, "")
	if len(rest) == len(p) {
		return false
	}
	said := 0
	for _, r := range rest {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			said++
		}
	}
	return said < noteLeast
}
