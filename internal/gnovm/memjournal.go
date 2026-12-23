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
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// mem's journal is the record of every input that changed mem: what ran,
// who ran it, and the Ops it made. It is the source: the store and the index
// are built from it, and can be rebuilt from it. Its framing is a VM
// journal's (journal.go): a header line, then one line per entry, appended
// and synced before anything else is written. Its header's kind is "mem",
// and it carries mem's instance id, which a rewrite keeps.

const memJournalKind = "mem"

// memEntry is one input that changed mem.
type memEntry struct {
	Seq int64 `json:"seq"`
	// Time is when the input ran, in Unix seconds: the time its Ops stamp
	// items with. Offset is the user's UTC offset then, in seconds.
	Time   int64 `json:"time"`
	Offset int   `json:"offset"`
	// Req is the request's id, so a caller that lost the reply can ask
	// whether the input was kept.
	Req string `json:"req,omitempty"`
	// Who ran it: "agent" (a session's), "user" or "klash"; and the
	// session it came from, if any.
	Who     string `json:"who"`
	Session string `json:"session,omitempty"`
	// Code is the Gno the input ran, and Ops what it changed, in order.
	Code string  `json:"code"`
	Ops  []memOp `json:"ops"`
	// Frames is the frames the input pushed and popped, in order
	// (FRAMES.md): a record beside the Ops, which nothing replays and undo
	// leaves alone.
	Frames []MemFrame `json:"frames,omitempty"`
}

func (e memEntry) seqNo() int64 { return e.Seq }

// createMemJournal writes a new mem journal, for a new mem: a new
// generation and a new instance id.
func createMemJournal(path string, now time.Time) (*journal, error) {
	return writeJournalHeader(path, journalHeader{Generation: newGeneration(), Created: now.UTC(), Kind: memJournalKind, Instance: newGeneration()})
}

// readMemJournal reads a whole mem journal. A torn last line is reported as
// torn, for the caller to cut under mem's lock.
func readMemJournal(path string) (j *journal, entries []memEntry, torn bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, false, err
	}
	return parseJournalOf[memEntry](path, data, memJournalKind)
}

// The words erased text becomes in the journal, as in the store.
const (
	memRedacted  = "(redacted)"
	memForgotten = "(forgotten)"
)

// memErasure is what one input erases: the texts it redacts, and the items,
// facts and rules it forgets, as their opTarget and name ("fact cmd/test").
type memErasure struct {
	secrets   []string
	forgotten map[string]bool
}

// erasureOf is what ops erase; ok is false when they erase nothing.
func erasureOf(ops []memOp) (er memErasure, ok bool) {
	for _, op := range ops {
		switch op.Kind {
		case "redact":
			if !slices.Contains(er.secrets, op.Old) {
				er.secrets = append(er.secrets, op.Old)
			}
			ok = true
		case "forget":
			if er.forgotten == nil {
				er.forgotten = map[string]bool{}
			}
			er.forgotten[opTarget(op)+" "+op.Name] = true
			ok = true
		}
	}
	return er, ok
}

// forgets reports whether er forgets the item, fact or rule (target) name.
func (er memErasure) forgets(target, name string) bool {
	return er.forgotten[target+" "+name]
}

// opTarget is what an Op names: an "item", "fact" or "rule"; or
// "statements", for a redact of past inputs' code alone.
func opTarget(op memOp) string {
	switch {
	case op.Kind == "fact" || op.Kind == "rule":
		return op.Kind
	case op.Kind == "redact", op.Kind == "forget" && op.Field != "":
		return op.Field
	}
	return "item"
}

// holds reports whether s holds a secret, as typed or Go-quoted, as it sits
// in statements.
func (er memErasure) holds(s string) bool {
	for _, t := range er.secrets {
		if strings.Contains(s, t) || strings.Contains(s, quotedInner(t)) {
			return true
		}
	}
	return false
}

// nameHolds reports whether a name holds a secret, as typed or in a
// name's form.
func (er memErasure) nameHolds(name string) bool {
	for _, t := range er.secrets {
		if f := memNameForm(t); strings.Contains(name, t) || f != "" && strings.Contains(name, f) {
			return true
		}
	}
	return false
}

// scrub replaces each secret, as typed or Go-quoted, with "(redacted)".
func (er memErasure) scrub(s string) string {
	for _, t := range er.secrets {
		s = strings.ReplaceAll(s, t, memRedacted)
		if q := quotedInner(t); q != t {
			s = strings.ReplaceAll(s, q, memRedacted)
		}
	}
	return s
}

// erase rewrites mem's journal entries so that none holds what er erases:
//   - each secret, typed or Go-quoted, becomes "(redacted)" in every Op's
//     Old and New and in every input's statements; an entry whose Ops held
//     one has its statements replaced whole, since a secret may sit in them
//     escaped or split;
//   - every non-empty Old and New of an Op naming a forgotten item becomes
//     "(forgotten)", except a status set's, and redacts of it are dropped;
//     an entry with such an Op has its statements replaced whole;
//   - an item that is forgotten, or whose own name holds a secret, typed or
//     in a name's form, is renamed forgotten-<n> in every entry, under its
//     parent's name as that stands (a goal's steps are named from their
//     titles, as a goal is), and a thought of a forgotten item, or whose
//     name holds a secret, thought-<n>; a fact or rule that is forgotten,
//     or whose name holds a secret, loses every Op, its forget among them,
//     and the entries that had one their statements.
//
// An item that was moved had other ids before, and the entries from then
// name it by them: it is forgotten under every id it had, each of them
// renamed, and so are the ids an Op holds as a value: the id a move gives,
// the todo a session goes on with, the todo a thought became.
//
// Kinds, fields, status words and who made what are left as they are. It
// returns the entries, and what gnosh's own copies must lose too (see
// MemErasure): the goals renamed, old name to new, the texts erased, each
// with what took its place, and the names forgotten.
func erase(entries []memEntry, er memErasure) ([]memEntry, MemErasure) {
	// What an item is forgotten by is the id it has now; the entries made
	// before a move name it by the id it had.
	moves := memMoves(entries)
	if len(moves) > 0 {
		forgotten := er.forgotten
		er.forgotten = map[string]bool{}
		for k := range forgotten {
			er.forgotten[k] = true
		}
		for _, e := range entries {
			for _, op := range e.Ops {
				if opTarget(op) != "item" {
					continue
				}
				ids := []string{memItemOf(op.Name)}
				if op.Kind == "move" {
					ids = append(ids, op.New)
				}
				for _, id := range ids {
					for p := id; p != ""; p = memParentOf(p) {
						if forgotten["item "+memNow(moves, p)] {
							er.forgotten["item "+p] = true
						}
					}
				}
			}
		}
	}
	renamed := map[string]string{}
	gone := MemErasure{Texts: map[string]string{}}
	for _, t := range er.secrets {
		gone.Texts[t] = memRedacted
	}
	forget := func(op memOp) {
		for _, t := range []string{op.Old, op.New} {
			if t != "" && gone.Texts[t] == "" {
				gone.Texts[t] = memForgotten
			}
		}
		if item := memItemOf(op.Name); !slices.Contains(gone.Names, item) {
			gone.Names = append(gone.Names, item)
		}
	}
	// A thought's name is made from its text: one of a forgotten item, or
	// one holding a secret, is renamed thought-<n> in every entry.
	thoughts := map[string]string{}
	nextThought := 1
	for _, e := range entries {
		for _, op := range e.Ops {
			if _, name, ok := strings.Cut(op.Name, "#"); ok && opTarget(op) == "item" {
				if n, err := strconv.Atoi(strings.TrimPrefix(name, "thought-")); err == nil && n >= nextThought {
					nextThought = n + 1
				}
			}
		}
	}
	renameThought := func(addr string) string {
		item, name, ok := strings.Cut(addr, "#")
		if !ok || strings.HasPrefix(name, "thought-") {
			return addr
		}
		if !er.forgets("item", item) && !er.nameHolds(name) {
			return addr
		}
		// One thought has one new name, under every id its item had.
		key := memNow(moves, item) + "#" + name
		if thoughts[key] == "" {
			thoughts[key] = "thought-" + strconv.Itoa(nextThought)
			nextThought++
		}
		return item + "#" + thoughts[key]
	}
	next := 1
	for _, e := range entries {
		for _, op := range e.Ops {
			if opTarget(op) != "item" {
				continue
			}
			for _, seg := range strings.Split(memItemOf(op.Name), "/") {
				if n, err := strconv.Atoi(strings.TrimPrefix(seg, "forgotten-")); err == nil && strings.HasPrefix(seg, "forgotten-") && n >= next {
					next = n + 1
				}
			}
		}
	}
	// renamed maps each item's id, as the journal has it, to its new id;
	// an item under a renamed one is renamed with it. The id a move gives
	// is an item's id too.
	// An item that was moved is renamed alike under every id it had: a move
	// keeps the names of the items under the one it moves, and the entries
	// after it name them under the new id.
	given := map[string]string{}
	rename := func(whole string) {
		id := ""
		for _, seg := range strings.Split(whole, "/") {
			parent := id
			if id == "" {
				id = seg
			} else {
				id += "/" + seg
			}
			if renamed[id] != "" {
				continue
			}
			name := seg
			if strings.HasPrefix(seg, "forgotten-") {
				continue
			}
			if er.forgets("item", id) || er.nameHolds(seg) {
				now := memNow(moves, id)
				if given[now] == "" {
					given[now] = "forgotten-" + strconv.Itoa(next)
					next++
				}
				name = given[now]
			}
			if name != seg || renamed[parent] != "" {
				renamed[id] = memJoinID(memRenamed(renamed, parent), name)
			}
		}
	}
	for _, e := range entries {
		for _, op := range e.Ops {
			if opTarget(op) != "item" {
				continue
			}
			rename(memItemOf(op.Name))
			if op.Kind == "move" {
				rename(op.New)
				// A message of the user's moves to the name its label makes
				// (Mem.Label), beside where it was: of two names both erased,
				// the second is another, since nothing moves to where it is.
				if now := memRenamed(renamed, op.New); now == memRenamed(renamed, op.Name) {
					renamed[op.New] = memJoinID(memParentOf(now), "forgotten-"+strconv.Itoa(next))
					next++
				}
			}
		}
	}
	out := make([]memEntry, 0, len(entries))
	for _, e := range entries {
		wipe := ""
		var ops []memOp
		for _, op := range e.Ops {
			switch target := opTarget(op); {
			case (target == "fact" || target == "rule") && er.nameHolds(op.Name):
				wipe = memRedacted
				continue
			case (target == "fact" || target == "rule") && er.forgets(target, op.Name):
				if op.Kind == target {
					forget(op)
				}
				if wipe == "" {
					wipe = memForgotten
				}
				continue
			case target == "item" && er.forgets("item", memItemOf(op.Name)):
				if op.Kind == "redact" {
					wipe = memForgotten
					continue
				}
				if memTextOp(op) {
					forget(op)
				}
				// A move holds an id and two places, which are no text of
				// the item's: the id is renamed below, with the item.
				if op.Kind != "move" && (op.Kind != "set" || op.Field != "status") {
					if op.Old != "" {
						op.Old = memForgotten
					}
					if op.New != "" {
						op.New = memForgotten
					}
				}
				if wipe == "" {
					wipe = memForgotten
				}
			}
			switch {
			case op.Kind == "move":
				// (The id a move gives is renamed below, as every id is, and
				// not scrubbed as a text: the entries after it go by it.)
				if er.nameHolds(op.Name) || er.nameHolds(op.New) {
					wipe = memRedacted
				}
			case er.holds(op.Old) || er.holds(op.New):
				op.Old, op.New = er.scrub(op.Old), er.scrub(op.New)
				wipe = memRedacted
			}
			if opTarget(op) == "item" {
				op.Name = renameThought(op.Name)
				item, thought, ok := strings.Cut(op.Name, "#")
				op.Name = memRenamed(renamed, item)
				if ok {
					op.Name += "#" + thought
				}
				// The ids an Op holds as a value are renamed with their
				// items: one left as it was would name nothing, and would
				// keep the words a name is made of.
				switch {
				case op.Kind == "move":
					op.New = memRenamed(renamed, op.New)
				case op.Kind == "set" && (op.Field == "resume" || op.Field == "frame"):
					op.Old, op.New = memRenamed(renamed, op.Old), memRenamed(renamed, op.New)
				}
			}
			ops = append(ops, op)
		}
		e.Ops = ops
		if wipe != "" {
			e.Code = wipe
		} else {
			e.Code = er.scrub(e.Code)
		}
		if len(e.Frames) > 0 {
			frames := make([]MemFrame, len(e.Frames))
			for i, f := range e.Frames {
				if er.forgets("item", f.Id) {
					if f.Purpose != "" {
						f.Purpose = memForgotten
					}
					if f.Result != "" {
						f.Result = memForgotten
					}
				} else {
					f.Purpose, f.Result = er.scrub(f.Purpose), er.scrub(f.Result)
				}
				f.Id = memRenamed(renamed, f.Id)
				if f.To != "" {
					f.To = memRenamed(renamed, f.To)
				}
				frames[i] = f
			}
			e.Frames = frames
		}
		out = append(out, e)
	}
	gone.Renamed = renamed
	return out, gone
}

// memMoves is what the moves in entries come to, in order: each id an item
// had before a move, to the id it has after them all (movesOf).
func memMoves(entries []memEntry) map[string]string {
	var moves []memOp
	for _, e := range entries {
		for _, op := range e.Ops {
			if op.Kind == "move" {
				moves = append(moves, op)
			}
		}
	}
	if len(moves) == 0 {
		return nil
	}
	return movesOf(moves)
}

// memNow is the id the item that had id has after moves (memMoves): id as
// its nearest moved ancestor has it, and so on while one was moved. An item
// under a moved one moved with it, and may have been moved again since.
func memNow(moves map[string]string, id string) string {
	for n := 0; n < 64; n++ {
		next := renamedUnder(moves, id)
		if next == id {
			break
		}
		id = next
	}
	return id
}

// memParentOf is the id of the item id is under; "" for a goal.
func memParentOf(id string) string {
	if i := strings.LastIndexByte(id, '/'); i >= 0 {
		return id[:i]
	}
	return ""
}

// memRenamed is id as renamed has it, or id.
func memRenamed(renamed map[string]string, id string) string {
	if r := renamed[id]; r != "" {
		return r
	}
	return id
}

// memJoinID is parent and name as an id.
func memJoinID(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "/" + name
}

// memTextOp reports whether an Op on an item carries the item's text: its
// title, result, wait or a note, not a status, a session or "user".
func memTextOp(op memOp) bool {
	switch op.Kind {
	case "add", "unadd", "note", "unnote":
		return true
	case "set":
		return op.Field == "result" || op.Field == "wait"
	}
	return false
}

// rewriteMemJournal writes entries as mem's journal at path, under a new
// generation and the same instance, durably and at once: the commit point
// of an erasure. It returns the new journal.
func rewriteMemJournal(path, instance string, entries []memEntry, now time.Time) (*journal, error) {
	hdr := journalHeader{Version: journalVersion, Generation: newGeneration(), Created: now.UTC(), Gno: stdlibVersion(), Kind: memJournalKind, Instance: instance}
	line, err := json.Marshal(hdr)
	if err != nil {
		return nil, err
	}
	data := append(line, '\n')
	last := data
	for _, e := range entries {
		line, err := json.Marshal(e)
		if err != nil {
			return nil, err
		}
		last = append(line, '\n')
		data = append(data, last...)
	}
	if err := writeFileSync(path, data); err != nil {
		return nil, err
	}
	j := &journal{path: path, generation: hdr.Generation, gno: hdr.Gno, instance: instance, size: int64(len(data)), lastHash: lineHash(last)}
	if len(entries) > 0 {
		j.seq = entries[len(entries)-1].Seq
	}
	return j, nil
}

// goalPart is the goal an item's name is in: its first segment (a
// thought's address, item#name, names its item's goal).
func goalPart(name string) string {
	g, _, _ := strings.Cut(memItemOf(name), "/")
	return g
}

// memItemOf is the item a thought's address, item#name, is on; a plain
// item name as it is.
func memItemOf(name string) string {
	item, _, _ := strings.Cut(name, "#")
	return item
}

// quotedInner is s as it sits inside a Go-quoted string: strconv.Quote
// without the quotes.
func quotedInner(s string) string {
	q := strconv.Quote(s)
	return q[1 : len(q)-1]
}

// memNameForm is s in a name's form, as gnomem makes names (names.gno):
// lowercase words of letters and digits, accents folded, joined by "-".
func memNameForm(s string) string {
	const from, to = "àáâãäåçèéêëìíîïñòóôõöùúûüýÿ", "aaaaaaceeeeiiiinooooouuuuyy"
	var words []string
	var w strings.Builder
	flush := func() {
		if w.Len() > 0 {
			words = append(words, w.String())
			w.Reset()
		}
	}
	for _, r := range strings.ToLower(s) {
		if i := strings.IndexRune(from, r); i >= 0 {
			r = []rune(to)[utf8.RuneCountInString(from[:i])]
		}
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			w.WriteRune(r)
		case r == '\'' || r == '’':
		default:
			flush()
		}
	}
	flush()
	return strings.Join(words, "-")
}
