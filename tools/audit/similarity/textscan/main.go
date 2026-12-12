// Textscan is the audit's measure of words. Does any text of the new tree
// that a model or a person reads (the prompt texts, the built-in agent
// definitions, every string literal of the Go code, the help and golden
// files, the documents) share sentences or long runs of words with Crush's
// texts?
//
// What is compared: text is case-folded, the brand names (crush, crash,
// klash, gnosh) become one token, and everything but letters, digits and
// underscores separates words. A sentence ends at . ! or ? followed by a
// space or a line end, at a blank line, at the start of a list item, heading
// or quote, and at a table bar; sentences of fewer than 5 words are left out.
//
// Units: a text file is one unit; a Go file's unit is its string literals of
// 4 words or more (each literal on its own: a run of words does not cross
// from one literal to the next; literals joined with + are one).
//
// Corpora: "core" and "ext" are Crush's (every text file that is not Go
// source, and every string literal of its Go source), "libs" the same of
// Charm's libraries, "since" the same of what Charm has published after the
// crush corpus was fetched, "old" the same of the earlier gnosh's tree less
// the carried files.
//
// Per unit and corpus:
//
//	words        words in the unit
//	sentences    distinct sentences of 5 words or more
//	sent_shared  how many of them also stand, word for word, in the corpus
//	run          the longest run of consecutive words that also stands in one
//	             corpus text, in words (0 when under 5)
//	w8           words that lie in shared runs of 8 words or more
//
// text-matches.tsv (kept on the machine the audit ran on) has the words of
// each unit's longest runs and of its shared sentences, with where each
// stands in the corpus. A unit's shared sentences are listed in the order
// they first stand in the unit.
//
//	textscan [corpus ...]      -> WORK/text.tsv, WORK/text-matches.tsv
//
// The corpora are core, ext, libs and old when none is named. It reads
// WORK/lists (build_corpus) and the string literals tokscan -strings wrote
// (strings-targets.tsv, strings-CORPUS.tsv).
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

const (
	seed        = 5
	minSent     = 5
	minStrWords = 4
	maxBytes    = 3 << 20
)

// split ends a sentence: punctuation and closers before a space or the end,
// a blank line, the start of a list item, heading or quote, a table bar.
var split = regexp.MustCompile(`[.!?]+["')\]*_` + "`" + `]*(?:[` + py.SpaceClass + `]+|$)|\n[` + py.SpaceClass + `]*\n|\n[` + py.SpaceClass + `]*(?:[-*+>]|\p{Nd}+[.)]|#{1,6})[` + py.SpaceClass + `]+|\|`)

// fold is text case-folded with the brand names made one token.
func fold(text string) string { return sim.Brand(py.Casefold(text)) }

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '@' || c == '_'
}

// words is the findall of [a-z0-9@_]+ in s.
func words(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		if !isWordByte(s[i]) {
			i++
			continue
		}
		j := i + 1
		for j < len(s) && isWordByte(s[j]) {
			j++
		}
		out = append(out, s[i:j])
		i = j
	}
	return out
}

// countWords is len(words(s)).
func countWords(s string) int {
	n := 0
	for i := 0; i < len(s); {
		if !isWordByte(s[i]) {
			i++
			continue
		}
		n++
		for i < len(s) && isWordByte(s[i]) {
			i++
		}
	}
	return n
}

// sentences gives the sentences of a folded text that hold 5 words or
// more, each as its words joined by spaces, in order.
func sentences(folded string) []string {
	var out []string
	part := func(s string) {
		if w := words(s); len(w) >= minSent {
			out = append(out, strings.Join(w, " "))
		}
	}
	at := 0
	for _, m := range split.FindAllStringIndex(folded, -1) {
		part(folded[at:m[0]])
		at = m[1]
	}
	part(folded[at:])
	return out
}

// vocab gives every word of the units a number; a word of a corpus that no
// unit has is -1 and can stand in no shared run.
type vocab struct {
	id   map[string]int32
	word []string
}

func (v *vocab) add(w string) int32 {
	if i, ok := v.id[w]; ok {
		return i
	}
	i := int32(len(v.word))
	v.id[w] = i
	v.word = append(v.word, w)
	return i
}

func (v *vocab) look(w string) int32 {
	if i, ok := v.id[w]; ok {
		return i
	}
	return -1
}

type unit struct {
	set, group, kind, path, what string
	segs                         [][]int32 // each a list of words
	where                        []int     // for each seg: the line it starts on (0 for a whole file)
	sents                        map[string]struct{}
	sentOrder                    []string
	nwords                       int
}

func (u *unit) add(v *vocab, text string, line int) {
	f := fold(text)
	ws := words(f)
	seg := make([]int32, len(ws))
	for i, w := range ws {
		seg[i] = v.add(w)
	}
	u.segs = append(u.segs, seg)
	u.where = append(u.where, line)
	u.nwords += len(ws)
	for _, s := range sentences(f) {
		if _, ok := u.sents[s]; !ok {
			u.sents[s] = struct{}{}
			u.sentOrder = append(u.sentOrder, s)
		}
	}
}

func newUnit(set, group, kind, path, what string) *unit {
	return &unit{set: set, group: group, kind: kind, path: path, what: what, sents: map[string]struct{}{}}
}

// readDoc is a file's text as the scripts read it ('\n'.join(read_text)):
// false when it cannot be read or is not text.
func readDoc(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	if sim.TextLines(data) == nil {
		return "", false
	}
	return py.Decode(data), true
}

// A literal is one string literal of a strings list.
type literal struct {
	set, shown string
	line       int
	text       string
}

// readStrings reads tokscan -strings output: set, name, line and the
// string when five (a target list's), else name, line and string. A line
// that cannot be read is left out.
func readStrings(fn string, five bool) []literal {
	var out []literal
	if !sim.Exists(fn) {
		return out
	}
	for _, l := range sim.MustLines(fn) {
		p := strings.Split(l, "\t")
		var lit literal
		var ok bool
		if five {
			if len(p) < 4 {
				continue
			}
			lit.set, lit.shown = p[0], p[1]
			lit.line, ok = atoi(p[2])
			if !ok {
				continue
			}
			lit.text, ok = py.LiteralString(p[3])
		} else {
			if len(p) < 3 {
				continue
			}
			lit.shown = p[0]
			lit.line, ok = atoi(p[1])
			if !ok {
				continue
			}
			lit.text, ok = py.LiteralString(p[2])
		}
		if ok {
			out = append(out, lit)
		}
	}
	return out
}

func atoi(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil
}

func targetUnits(v *vocab) []*unit {
	var units []*unit
	type gk struct{ group, kind string }
	meta := map[[2]string]gk{}
	for _, l := range sim.MustLines(sim.Work("lists", "targets.tsv")) {
		p := strings.Split(l, "\t")
		if len(p) != 5 {
			continue
		}
		s, g, k, path, shown := p[0], p[1], p[2], p[3], p[4]
		meta[[2]string{s, shown}] = gk{g, k}
		if s != "new-tree" || k == "binary" || sim.HasSuffix(shown, ".go", ".gno") {
			continue
		}
		if size := sim.Size(path); size < 0 || size > maxBytes {
			continue
		}
		text, ok := readDoc(path)
		if !ok {
			continue
		}
		u := newUnit(s, g, k, shown, "file")
		u.add(v, text, 0)
		units = append(units, u)
	}
	// the documents of the control programs, as controls for prose
	for _, c := range sim.ControlDirs() {
		for _, path := range sim.WalkFiles(c.Dir, ".md", ".txt", ".tpl", ".tmpl") {
			if sim.Size(path) > maxBytes || strings.Contains(path, "/testdata/") {
				continue
			}
			text, ok := readDoc(path)
			if !ok {
				continue
			}
			u := newUnit(c.Name, "control", "doc", sim.Rel(c.Dir, path), "file")
			u.add(v, text, 0)
			units = append(units, u)
		}
	}
	// calibration: the earlier gnosh's prompt templates and tool
	// descriptions, which are Crush's files as the earlier gnosh changed them
	old := sim.Work("old")
	for _, sub := range []string{"internal/agent/templates", "internal/agent/tools", "internal/agent/prompt", "internal/skills/builtin"} {
		d := filepath.Join(old, sub)
		if !sim.IsDir(d) {
			continue
		}
		for _, path := range sim.WalkFiles(d, ".md", ".tpl") {
			text, ok := readDoc(path)
			if !ok {
				continue
			}
			u := newUnit("cal:old-prompts", "calibration", "prompt", sim.Rel(old, path), "file")
			u.add(v, text, 0)
			units = append(units, u)
		}
	}
	// string literals of Go files
	by := map[[2]string]*unit{}
	var order []*unit
	for _, lit := range readStrings(sim.Work("strings-targets.tsv"), true) {
		if countWords(py.Casefold(lit.text)) < minStrWords {
			continue
		}
		key := [2]string{lit.set, lit.shown}
		u, ok := by[key]
		if !ok {
			m, ok := meta[key]
			if !ok {
				m = gk{"", "code"}
			}
			u = newUnit(lit.set, m.group, m.kind, lit.shown, "strings")
			by[key] = u
			order = append(order, u)
		}
		u.add(v, lit.text, lit.line)
	}
	return append(units, order...)
}

var lists = map[string]string{"core": "crush-core.tsv", "ext": "crush-ext.tsv", "libs": "libs.tsv", "since": "since.tsv", "old": "old.tsv"}

// corpusSegments calls fn for every text of a corpus.
func corpusSegments(name string, fn func(src, text string)) {
	list, ok := lists[name]
	if !ok {
		sim.Fail("textscan: no corpus %s", name)
	}
	for _, l := range sim.MustLines(sim.Work("lists", list)) {
		path, shown, _ := strings.Cut(l, "\t")
		if sim.HasSuffix(sim.RSplitAt(shown, "@"), ".go", ".gno", ".sum", ".svg", ".lock") {
			continue
		}
		if size := sim.Size(path); size < 0 || size > maxBytes {
			continue
		}
		if text, ok := readDoc(path); ok {
			fn(shown, text)
		}
	}
	for _, lit := range readStrings(sim.Work("strings-"+name+".tsv"), false) {
		fn(lit.shown+":"+strconv.Itoa(lit.line), lit.text)
	}
}

type posting struct{ ui, si, i int32 }

// A best is one run of a unit: its length, its seg, its start, its source.
type best struct {
	n, si, a int
	src      string
}

// less orders runs as Python orders the tuples (n, si, a, src).
func less(x, y best) bool {
	if x.n != y.n {
		return x.n < y.n
	}
	if x.si != y.si {
		return x.si < y.si
	}
	if x.a != y.a {
		return x.a < y.a
	}
	return x.src < y.src
}

func sortDesc(l []best) {
	sort.SliceStable(l, func(i, j int) bool { return less(l[j], l[i]) })
}

func main() {
	names := os.Args[1:]
	if len(names) == 0 {
		names = []string{"core", "ext", "libs", "old"}
	}
	t0 := time.Now()
	secs := func() string { return py.Fixed(time.Since(t0).Seconds(), 0) }
	v := &vocab{id: map[string]int32{}}
	units := targetUnits(v)
	index := map[[seed]int32][]posting{}
	for ui, u := range units {
		for si, w := range u.segs {
			for i := 0; i+seed <= len(w); i++ {
				var k [seed]int32
				copy(k[:], w[i:i+seed])
				index[k] = append(index[k], posting{int32(ui), int32(si), int32(i)})
			}
		}
	}
	fmt.Printf("units: %d, seeds: %d, %ss\n", len(units), len(index), secs())
	out := sim.Create(sim.Work("text.tsv"))
	det := sim.Create(sim.Work("text-matches.tsv"))
	out.Line("set", "group", "kind", "path", "what", "corpus", "words", "sentences", "sent_shared", "run", "run_line", "run_src", "w8")
	det.Line("set", "path", "what", "corpus", "type", "words", "line", "source", "text")
	for _, name := range names {
		sentSrc := map[string]string{}
		bests := make([][]best, len(units))
		cov := make([]map[[2]int32]struct{}, len(units))
		nseg, nw := 0, 0
		corpusSegments(name, func(src, text string) {
			f := fold(text)
			for _, s := range sentences(f) {
				if _, ok := sentSrc[s]; !ok {
					sentSrc[s] = src
				}
			}
			ws := words(f)
			cw := make([]int32, len(ws))
			for i, w := range ws {
				cw[i] = v.look(w)
			}
			nseg++
			nw += len(cw)
			done := map[[3]int32]int{}
			for ci := 0; ci+seed <= len(cw); ci++ {
				var k [seed]int32
				copy(k[:], cw[ci:ci+seed])
				ps := index[k]
				if len(ps) == 0 {
					continue
				}
				for _, p := range ps {
					ui, si, ti := int(p.ui), int(p.si), int(p.i)
					key := [3]int32{p.ui, p.si, int32(ti - ci)}
					if b, ok := done[key]; ok && b > ti {
						continue
					}
					tw := units[ui].segs[si]
					a, c := ti, ci
					for a > 0 && c > 0 && tw[a-1] == cw[c-1] {
						a--
						c--
					}
					b := ti + seed
					c = ci + seed
					for b < len(tw) && c < len(cw) && tw[b] == cw[c] {
						b++
						c++
					}
					done[key] = b
					n := b - a
					lst := bests[ui]
					have := false
					for _, x := range lst {
						if x.si == si && x.a == a && x.n == n {
							have = true
							break
						}
					}
					if !have {
						lst = append(lst, best{n, si, a, src})
						if len(lst) > 12 {
							sortDesc(lst)
							lst = lst[:8]
						}
						bests[ui] = lst
					}
					if n >= 8 {
						if cov[ui] == nil {
							cov[ui] = map[[2]int32]struct{}{}
						}
						for t := a; t < b; t++ {
							cov[ui][[2]int32{int32(si), int32(t)}] = struct{}{}
						}
					}
				}
			}
		})
		fmt.Printf("corpus %s: %d texts, %d words, %d distinct sentences, %ss\n", name, nseg, nw, len(sentSrc), secs())
		for ui, u := range units {
			var shared []string
			for _, s := range u.sentOrder {
				if _, ok := sentSrc[s]; ok {
					shared = append(shared, s)
				}
			}
			lst := append([]best(nil), bests[ui]...)
			sortDesc(lst)
			run, line, src := 0, "", ""
			if len(lst) > 0 {
				run, src = lst[0].n, lst[0].src
				line = strconv.Itoa(u.where[lst[0].si])
			}
			w8 := len(cov[ui])
			out.Line(u.set, u.group, u.kind, u.path, u.what, name, strconv.Itoa(u.nwords), strconv.Itoa(len(u.sents)), strconv.Itoa(len(shared)),
				strconv.Itoa(run), line, src, strconv.Itoa(w8))
			for i, x := range lst {
				if i >= 6 {
					break
				}
				if x.n >= 6 {
					ws := make([]string, x.n)
					for j := range ws {
						ws[j] = v.word[u.segs[x.si][x.a+j]]
					}
					det.Line(u.set, u.path, u.what, name, "run", strconv.Itoa(x.n), strconv.Itoa(u.where[x.si]), x.src, strings.Join(ws, " "))
				}
			}
			for _, s := range shared {
				det.Line(u.set, u.path, u.what, name, "sentence", strconv.Itoa(strings.Count(s, " ")+1), "", sentSrc[s], s)
			}
		}
	}
	out.Close()
	det.Close()
}
