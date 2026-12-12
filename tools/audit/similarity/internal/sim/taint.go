package sim

// The earlier inventory's line scan (its taintscan.py), in Go: how much of a
// file also exists in Charm's Crush code. Its thresholds and its numbers
// carry over, so it is ported step for step, the hashes included.
//
// Corpus (Charm's code), two tiers:
//
//	core = every blob of the fork-point tree
//	     + every blob that upstream commits in fork-point..upstream/main brought in
//	       (so: upstream/main's tree, and every line any of those commits added)
//	ext  = core + every blob reachable from ANY upstream branch or tag
//	       (Crush's whole history, unmerged branches, code deleted before the fork)
//
// Lines are whitespace-normalized (trimmed, inner runs of whitespace
// collapsed) and brand-folded (crush/crash/klash/gnosh, any case, become one
// token) so a copied line whose only change is the product name still
// matches.
//
// Measures per target file:
//
//	(a) share of SIGNIFICANT lines found in the corpus. Significant = at least
//	    25 characters and 12 letters/digits after normalizing, not an
//	    import-path line, and not found in the generic-Go reference (Go's own
//	    source, golang.org/x, gno, testify, cobra, pflag): a line that
//	    unrelated code also has is idiom, not evidence.
//	(b1) literal runs: >= 4 consecutive non-blank lines that are each
//	    somewhere in the corpus (and at least one of them significant).
//	(b2) shingle runs: 4 consecutive CONTENT lines (>= 12 characters) that
//	    appear consecutively, in the same order, in one corpus blob.
//	    Overlapping hits are merged into runs; a run counts when it holds >= 2
//	    significant lines. This is the real signal.

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
)

// The scan's settings.
const (
	K           = 4
	MinContent  = 12
	MinSig      = 25
	MinSigAlnum = 12
	RunMinSig   = 2
)

// GenericDirs is the generic-Go reference: Go's own source and a dozen
// modules of the module cache.
func GenericDirs() []string {
	mod := Env("MODCACHE")
	out := []string{Env("GOROOT_SRC")}
	for _, m := range []string{
		"golang.org/x/tools@v0.52.0",
		"golang.org/x/net@v0.61.0",
		"golang.org/x/sys@v0.49.0",
		"golang.org/x/crypto@v0.58.0",
		"golang.org/x/text@v0.43.0",
		"golang.org/x/sync@v0.24.0",
		"golang.org/x/mod@v0.42.0",
		"golang.org/x/term@v0.47.0",
		"golang.org/x/image@v0.47.0",
		"github.com/gnolang/gno@v1.5.1-0.20260928125126-5cdbc25fcde0",
		"github.com/stretchr/testify@v1.12.1",
		"github.com/spf13/cobra@v1.10.2",
		"github.com/spf13/pflag@v1.0.10",
	} {
		out = append(out, filepath.Join(mod, m))
	}
	return out
}

// TextLines is text_lines: nil for no data or data with a NUL byte in its
// first 8 KiB, else the text split at each \n.
func TextLines(data []byte) []string {
	if data == nil {
		return nil
	}
	head := data
	if len(head) > 8192 {
		head = head[:8192]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return nil
	}
	return strings.Split(py.Decode(data), "\n")
}

// Norm is norm(line): trimmed, every run of whitespace one space, and the
// brand names one token.
func Norm(line string) string {
	s := py.Strip(line)
	if s == "" {
		return ""
	}
	var sb strings.Builder
	sb.Grow(len(s))
	space := false
	for _, r := range s {
		if py.IsSpace(r) {
			space = true
			continue
		}
		if space {
			sb.WriteByte(' ')
			space = false
		}
		sb.WriteRune(r)
	}
	return Brand(sb.String())
}

// brandWords are the names BRAND folds, in the order of its alternatives.
var brandWords = []string{"crush", "klash", "crash", "gnosh"}

// brandFold says whether r is c in the case-insensitive matching of
// Python's re for the brand words' letters: either case, and the Kelvin
// sign for k and the long s for s, which Unicode folds to them.
func brandFold(r rune, c byte) bool {
	if r < 0x80 {
		b := byte(r)
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		return b == c
	}
	return (c == 'k' && r == 0x212a) || (c == 's' && r == 0x17f)
}

// Brand is BRAND.sub('@', s): crush, klash, crash and gnosh, in any case,
// become @.
func Brand(s string) string {
	if !strings.ContainsAny(s, "cCkKgG\U0000212a") {
		return s
	}
	var sb strings.Builder
	i := 0
	start := 0
	for i < len(s) {
		if n := brandAt(s, i); n > 0 {
			sb.WriteString(s[start:i])
			sb.WriteByte('@')
			i += n
			start = i
			continue
		}
		_, w := utf8.DecodeRuneInString(s[i:])
		i += w
	}
	if start == 0 {
		return s
	}
	sb.WriteString(s[start:])
	return sb.String()
}

// brandAt returns the length in bytes of a brand word at s[i:], or 0.
func brandAt(s string, i int) int {
	for _, w := range brandWords {
		j := i
		ok := true
		for k := 0; k < len(w); k++ {
			if j >= len(s) {
				ok = false
				break
			}
			r, n := utf8.DecodeRuneInString(s[j:])
			if !brandFold(r, w[k]) {
				ok = false
				break
			}
			j += n
		}
		if ok {
			return j - i
		}
	}
	return 0
}

// HasBrand is BRAND.search(s) is not None.
func HasBrand(s string) bool {
	for i := 0; i < len(s); {
		if brandAt(s, i) > 0 {
			return true
		}
		_, w := utf8.DecodeRuneInString(s[i:])
		i += w
	}
	return false
}

// H is h(s): the BLAKE2b hash of a normalized line, as the inventory took it.
func H(s string) uint64 { return py.Blake2b64([]byte(s)) }

// NormLines is norm_lines: the lines that are not blank once normalized,
// with their line numbers.
func NormLines(lines []string) ([]string, []int) {
	var out []string
	var nos []int
	for i, l := range lines {
		if n := Norm(l); n != "" {
			out = append(out, n)
			nos = append(nos, i+1)
		}
	}
	return out, nos
}

// Alnum counts the letters and digits of ASCII in s.
func Alnum(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			n++
		}
	}
	return n
}

// IsImportLine is IMPORT_LINE.match(s): an import path in quotes, with an
// optional name, dot or underscore before it, and nothing else.
func IsImportLine(s string) bool {
	if len(s) < 3 || s[len(s)-1] != '"' {
		return false
	}
	k := strings.LastIndexByte(s[:len(s)-1], '"')
	if k < 0 {
		return false
	}
	inner := s[k+1 : len(s)-1]
	if inner == "" || strings.ContainsAny(inner, "\" ") {
		return false
	}
	prefix := s[:k]
	if prefix == "" || prefix == ". " || prefix == "_ " {
		return true
	}
	if !strings.HasSuffix(prefix, " ") {
		return false
	}
	name := prefix[:len(prefix)-1]
	for i, r := range name {
		if i == 0 {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_') {
				return false
			}
			continue
		}
		if !(py.IsWord(r) || r == '.') {
			return false
		}
	}
	return name != ""
}

// IsLong says whether a normalized line is long enough to be significant:
// 25 characters, 12 letters or digits, and not an import line.
func IsLong(n string) bool {
	return py.Len(n) >= MinSig && Alnum(n) >= MinSigAlnum && !IsImportLine(n)
}

// ShingleKey is the key of four consecutive content lines: Python's hash of
// the tuple of their hashes.
func ShingleKey(h0, h1, h2, h3 uint64) int64 {
	return py.TupleHash(py.IntHash(h0), py.IntHash(h1), py.IntHash(h2), py.IntHash(h3))
}

// A Corpus is the line scan's corpus: every normalized line and every run of
// four content lines of a set of files, by hash.
type Corpus struct {
	Paths     []string // id -> "tier:path"
	CoreLines map[uint64]struct{}
	ExtLines  map[uint64]struct{} // superset of CoreLines
	CoreSh    map[int64]int32     // shingle -> path id (first seen)
	ExtSh     map[int64]int32     // superset of CoreSh
	CoreBlobs map[string]struct{}
	ExtBlobs  map[string]struct{}
	Generic   map[uint64]struct{}
	LinePaths map[uint64][]int32 // long-line hash -> path ids (capped) that hold it
	Stats     *py.Dict
}

// NewCorpus makes an empty corpus.
func NewCorpus() *Corpus {
	return &Corpus{
		CoreLines: map[uint64]struct{}{}, ExtLines: map[uint64]struct{}{},
		CoreSh: map[int64]int32{}, ExtSh: map[int64]int32{},
		CoreBlobs: map[string]struct{}{}, ExtBlobs: map[string]struct{}{},
		Generic: map[uint64]struct{}{}, LinePaths: map[uint64][]int32{},
		Stats: py.NewDict(),
	}
}

func (c *Corpus) notePaths(hs []uint64, nl []string, pid int32) {
	for i, x := range hs {
		if py.Len(nl[i]) < MinSig {
			continue
		}
		s, ok := c.LinePaths[x]
		if !ok {
			c.LinePaths[x] = []int32{pid}
			continue
		}
		if len(s) < 40 {
			have := false
			for _, p := range s {
				if p == pid {
					have = true
					break
				}
			}
			if !have {
				c.LinePaths[x] = append(s, pid)
			}
		}
	}
}

// Add adds a file's lines under a path id; core says whether they are in
// the core tier too. It returns how many lines were not blank.
func (c *Corpus) Add(lines []string, pid int32, core bool) int {
	nl, _ := NormLines(lines)
	hs := make([]uint64, len(nl))
	for i, n := range nl {
		hs[i] = H(n)
	}
	for _, x := range hs {
		c.ExtLines[x] = struct{}{}
		if core {
			c.CoreLines[x] = struct{}{}
		}
	}
	c.notePaths(hs, nl, pid)
	var content []uint64
	for i, x := range hs {
		if py.Len(nl[i]) >= MinContent {
			content = append(content, x)
		}
	}
	for i := 0; i+K <= len(content); i++ {
		key := ShingleKey(content[i], content[i+1], content[i+2], content[i+3])
		if _, ok := c.ExtSh[key]; !ok {
			c.ExtSh[key] = pid
		}
		if core {
			if _, ok := c.CoreSh[key]; !ok {
				c.CoreSh[key] = pid
			}
		}
	}
	return len(nl)
}

// Cat reads objects of a repository through one git cat-file --batch.
type Cat struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
}

// NewCat starts git cat-file --batch in repo.
func NewCat(repo string) *Cat {
	cmd := exec.Command("git", "-C", repo, "cat-file", "--batch")
	in, err := cmd.StdinPipe()
	if err != nil {
		Fail("%v", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		Fail("%v", err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		Fail("git cat-file: %v", err)
	}
	return &Cat{cmd: cmd, in: in, out: bufio.NewReaderSize(out, 1<<20)}
}

// Get returns a blob's bytes, or nil when name is not a blob.
func (c *Cat) Get(name string) []byte {
	if _, err := io.WriteString(c.in, name+"\n"); err != nil {
		Fail("git cat-file: %v", err)
	}
	line, err := c.out.ReadString('\n')
	if err != nil {
		Fail("git cat-file: %v", err)
	}
	hdr := strings.Fields(line)
	if len(hdr) < 3 {
		return nil
	}
	n, err := strconv.Atoi(hdr[2])
	if err != nil {
		Fail("git cat-file: %q", line)
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(c.out, data); err != nil {
		Fail("git cat-file: %v", err)
	}
	if _, err := c.out.ReadByte(); err != nil {
		Fail("git cat-file: %v", err)
	}
	if hdr[1] != "blob" {
		return nil
	}
	return data
}

// Close ends the git process.
func (c *Cat) Close() {
	c.in.Close()
	_ = c.cmd.Wait()
}

// LsTree parses git ls-tree -r output: (type, sha, path) per line.
func LsTree(out string) [][3]string {
	var rows [][3]string
	for _, l := range py.SplitLines(out) {
		meta, path, _ := strings.Cut(l, "\t")
		f := py.Fields(meta)
		if len(f) < 3 {
			continue
		}
		rows = append(rows, [3]string{f[1], f[2], path})
	}
	return rows
}

// BuildCorpus builds the main corpus from CRUSH_REPO: the fork-point tree,
// upstream's commits since, the rest of its history, and the generic-Go
// reference.
func BuildCorpus() *Corpus {
	t0 := time.Now()
	repo := Env("CRUSH_REPO")
	c := NewCorpus()
	cat := NewCat(repo)
	seen := map[string]struct{}{}
	take := func(sha, path, tier string, core bool) int {
		if _, ok := seen[sha]; ok {
			return 0
		}
		seen[sha] = struct{}{}
		data := cat.Get(sha)
		if data == nil {
			return 0
		}
		c.ExtBlobs[sha] = struct{}{}
		if core {
			c.CoreBlobs[sha] = struct{}{}
		}
		lines := TextLines(data)
		if lines == nil {
			return 0
		}
		pid := int32(len(c.Paths))
		c.Paths = append(c.Paths, tier+":"+path)
		return c.Add(lines, pid, core)
	}
	pair := func(a, b int) py.Tuple { return py.Tuple{a, b} }
	since := func() float64 { return time.Since(t0).Seconds() }

	n, b := 0, 0
	for _, r := range LsTree(Git(repo, "ls-tree", "-r", Env("FORK_POINT"))) {
		if r[0] != "blob" {
			continue
		}
		n += take(r[1], r[2], "base", true)
		b++
	}
	c.Stats.Set("base", pair(b, n))
	fmt.Printf("base tree: %d blobs, %d lines, %.0fs\n", b, n, since())

	n, b = 0, 0
	for _, l := range py.SplitLines(Git(repo, "rev-list", "--objects", Env("FORK_POINT")+".."+Env("UPSTREAM"))) {
		sha, path, ok := strings.Cut(l, " ")
		if !ok {
			continue
		}
		k := take(sha, path, "up", true)
		n += k
		if k > 0 {
			b++
		}
	}
	c.Stats.Set("range", pair(b, n))
	fmt.Printf("upstream range: %d text blobs, %d lines, %.0fs\n", b, n, since())

	n, b = 0, 0
	for _, l := range py.SplitLines(Git(repo, "rev-list", "--objects", "--remotes=upstream", "--tags")) {
		sha, path, ok := strings.Cut(l, " ")
		if !ok {
			continue
		}
		k := take(sha, path, "hist", false)
		n += k
		if k > 0 {
			b++
		}
		if b%2000 == 0 && k > 0 {
			fmt.Printf("  hist %d blobs, %.0fs\n", b, since())
		}
	}
	c.Stats.Set("hist", pair(b, n))
	fmt.Printf("upstream history+branches: %d text blobs, %d lines, %.0fs\n", b, n, since())
	cat.Close()

	nfiles, nlines := 0, 0
	for _, d := range GenericDirs() {
		if !IsDir(d) {
			fmt.Println("  generic dir missing:", d)
			continue
		}
		for _, p := range walkAll(d) {
			if !strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, ".gno") {
				continue
			}
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			lines := TextLines(data)
			if lines == nil {
				continue
			}
			nfiles++
			for _, l := range lines {
				if nrm := Norm(l); py.Len(nrm) >= MinSig {
					c.Generic[H(nrm)] = struct{}{}
					nlines++
				}
			}
		}
	}
	c.Stats.Set("generic", pair(nfiles, nlines))
	fmt.Printf("generic: %d files, %d long lines, %d distinct, %.0fs\n", nfiles, nlines, len(c.Generic), since())
	sizes := py.NewDict()
	for _, kv := range []struct {
		k string
		v int
	}{
		{"core_lines", len(c.CoreLines)}, {"ext_lines", len(c.ExtLines)},
		{"core_sh", len(c.CoreSh)}, {"ext_sh", len(c.ExtSh)},
		{"core_blobs", len(c.CoreBlobs)}, {"ext_blobs", len(c.ExtBlobs)},
		{"generic", len(c.Generic)},
	} {
		sizes.Set(kv.k, kv.v)
	}
	c.Stats.Set("sizes", sizes)
	fmt.Println(py.Repr(c.Stats))
	return c
}

// walkAll is os.walk over a folder as the generic reference reads it: every
// file, in the order the folder lists them, links to folders not followed.
func walkAll(root string) []string {
	var out []string
	var walk func(dir string)
	walk = func(dir string) {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		var dirs []string
		for _, e := range ents {
			p := filepath.Join(dir, e.Name())
			if e.Type()&os.ModeSymlink != 0 {
				if IsDir(p) {
					continue
				}
			} else if e.IsDir() {
				dirs = append(dirs, p)
				continue
			}
			out = append(out, p)
		}
		for _, d := range dirs {
			walk(d)
		}
	}
	walk(root)
	return out
}

// LoadCorpus is load_corpus: WORK/corpus.gob when it is there, else the
// corpus built and saved there.
func LoadCorpus() *Corpus {
	fn := Work("corpus.gob")
	if Exists(fn) {
		c, err := ReadCorpus(fn)
		if err != nil {
			Fail("%s: %v", fn, err)
		}
		return c
	}
	c := BuildCorpus()
	if err := os.MkdirAll(Env("WORK"), 0o755); err != nil {
		Fail("%v", err)
	}
	if err := WriteCorpus(fn, c); err != nil {
		Fail("%s: %v", fn, err)
	}
	return c
}

// IsSig is is_sig: a long line that the generic reference does not hold.
func (c *Corpus) IsSig(nrm string, hv uint64) bool {
	if !IsLong(nrm) {
		return false
	}
	_, gen := c.Generic[hv]
	return !gen
}

// RunsOf gives the maximal runs of true in flags, as [start, end).
func RunsOf(flags []bool) [][2]int {
	var out [][2]int
	for i, n := 0, len(flags); i < n; {
		if flags[i] {
			j := i
			for j < n && flags[j] {
				j++
			}
			out = append(out, [2]int{i, j})
			i = j
		} else {
			i++
		}
	}
	return out
}

// A Scan is what scan_lines measured of one file.
type Scan struct {
	Lines, Content, Sig, Sigd int
	BestSrc                   string
	BestSrcN                  int
	Tier                      map[string]*TierScan // "core", "ext"
}

// A TierScan is scan_lines's measures against one tier.
type TierScan struct {
	SigMatch                                  int
	SigPct                                    float64
	SigdMatch                                 int
	SigdPct                                   float64
	LrunLongest, LrunN, LrunLines             int
	SrunLongest, SrunSigmax, SrunN, SrunLines int
	SrunPct                                   float64
	SrunWeak                                  int
	Top                                       string
	// With detail: the counted runs (first and last line, content lines,
	// significant lines, source), the literal runs, and the significant
	// lines that stand in the corpus.
	SR       []SRun
	LR       [][3]int
	SigLines []int
}

// An SRun is one counted shingle run.
type SRun struct {
	First, Last, N, W int
	Src               string
}

// pct is round(100.0 * a / b, 1), or 0.0 when b is 0.
func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return py.Round(100.0*float64(a)/float64(b), 1)
}

// counter is a Python Counter of path ids: counts, and the order in which
// each id was first counted.
type counter struct {
	n     map[int32]int
	order []int32
}

func newCounter() *counter { return &counter{n: map[int32]int{}} }

func (c *counter) add(k int32) {
	if _, ok := c.n[k]; !ok {
		c.order = append(c.order, k)
	}
	c.n[k]++
}

// mostCommon is Counter.most_common(n): by count, ties in first-counted
// order.
func (c *counter) mostCommon(n int) []int32 {
	ks := append([]int32(nil), c.order...)
	sort.SliceStable(ks, func(i, j int) bool { return c.n[ks[i]] > c.n[ks[j]] })
	if len(ks) > n {
		ks = ks[:n]
	}
	return ks
}

var tierRank = map[string]int{"base": 0, "up": 1, "hist": 2}

// ScanLines is scan_lines: the measures of a file's lines against both
// tiers of a corpus. With detail, it also keeps where the runs are.
func ScanLines(lines []string, c *Corpus, detail bool) *Scan {
	nl, nos := NormLines(lines)
	n := len(nl)
	hs := make([]uint64, n)
	sig := make([]bool, n)
	res := &Scan{Lines: n, Tier: map[string]*TierScan{}}
	for i, s := range nl {
		hs[i] = H(s)
		sig[i] = c.IsSig(s, hs[i])
		if sig[i] {
			res.Sig++
		}
	}
	var cidx []int
	for i := range nl {
		if py.Len(nl[i]) >= MinContent {
			cidx = append(cidx, i)
		}
	}
	res.Content = len(cidx)
	dsig := map[uint64]int{}
	var dorder []uint64
	for i := 0; i < n; i++ {
		if sig[i] {
			if _, ok := dsig[hs[i]]; !ok {
				dsig[hs[i]] = i
				dorder = append(dorder, hs[i])
			}
		}
	}
	res.Sigd = len(dsig)
	pc := map[int32]int{}
	for _, x := range dorder {
		for _, pid := range c.LinePaths[x] {
			pc[pid]++
		}
	}
	if len(pc) > 0 {
		var best int32 = -1
		rank := func(pid int32) int {
			t, _, _ := strings.Cut(c.Paths[pid], ":")
			if r, ok := tierRank[t]; ok {
				return r
			}
			return 3
		}
		for pid, cnt := range pc {
			if best < 0 {
				best = pid
				continue
			}
			bc := pc[best]
			if cnt > bc || cnt == bc && (rank(pid) < rank(best) || rank(pid) == rank(best) && pid < best) {
				best = pid
			}
		}
		res.BestSrc = c.Paths[best]
		res.BestSrcN = pc[best]
	}
	for _, tier := range []string{"core", "ext"} {
		lineset, shmap := c.CoreLines, c.CoreSh
		if tier == "ext" {
			lineset, shmap = c.ExtLines, c.ExtSh
		}
		t := &TierScan{}
		res.Tier[tier] = t
		inl := make([]bool, n)
		for i, x := range hs {
			_, inl[i] = lineset[x]
			if sig[i] && inl[i] {
				t.SigMatch++
			}
		}
		t.SigPct = pct(t.SigMatch, res.Sig)
		for _, x := range dorder {
			if _, ok := lineset[x]; ok {
				t.SigdMatch++
			}
		}
		t.SigdPct = pct(t.SigdMatch, len(dsig))
		var lr [][2]int
		for _, r := range RunsOf(inl) {
			if r[1]-r[0] < 4 {
				continue
			}
			any := false
			for i := r[0]; i < r[1]; i++ {
				if sig[i] {
					any = true
					break
				}
			}
			if any {
				lr = append(lr, r)
			}
		}
		for _, r := range lr {
			t.LrunLongest = max(t.LrunLongest, r[1]-r[0])
			t.LrunLines += r[1] - r[0]
		}
		t.LrunN = len(lr)
		cov := make([]bool, len(cidx))
		hitpid := make([]int32, len(cidx))
		for i := range hitpid {
			hitpid[i] = -1
		}
		for j := 0; j+K <= len(cidx); j++ {
			key := ShingleKey(hs[cidx[j]], hs[cidx[j+1]], hs[cidx[j+2]], hs[cidx[j+3]])
			pid, ok := shmap[key]
			if !ok {
				continue
			}
			for u := j; u < j+K; u++ {
				cov[u] = true
				if hitpid[u] < 0 {
					hitpid[u] = pid
				}
			}
		}
		srAll := RunsOf(cov)
		type srun struct{ a, b, w int }
		var sr []srun
		allLines := 0
		for _, r := range srAll {
			allLines += r[1] - r[0]
			w := 0
			for u := r[0]; u < r[1]; u++ {
				if sig[cidx[u]] {
					w++
				}
			}
			if w >= RunMinSig {
				sr = append(sr, srun{r[0], r[1], w})
			}
		}
		for _, r := range sr {
			t.SrunLongest = max(t.SrunLongest, r.b-r.a)
			t.SrunSigmax = max(t.SrunSigmax, r.w)
			t.SrunLines += r.b - r.a
		}
		t.SrunN = len(sr)
		t.SrunPct = pct(t.SrunLines, len(cidx))
		t.SrunWeak = allLines - t.SrunLines
		top := newCounter()
		for _, r := range sr {
			for u := r.a; u < r.b; u++ {
				if hitpid[u] >= 0 {
					top.add(hitpid[u])
				}
			}
		}
		var parts []string
		for _, p := range top.mostCommon(3) {
			parts = append(parts, fmt.Sprintf("%s(%d)", c.Paths[p], top.n[p]))
		}
		t.Top = strings.Join(parts, "; ")
		if detail {
			for _, r := range sr {
				src := ""
				if hitpid[r.a] >= 0 {
					src = c.Paths[hitpid[r.a]]
				}
				t.SR = append(t.SR, SRun{nos[cidx[r.a]], nos[cidx[r.b-1]], r.b - r.a, r.w, src})
			}
			for _, r := range lr {
				t.LR = append(t.LR, [3]int{nos[r[0]], nos[r[1]-1], r[1] - r[0]})
			}
			for i := 0; i < n; i++ {
				if sig[i] && inl[i] {
					t.SigLines = append(t.SigLines, nos[i])
				}
			}
		}
	}
	return res
}

// Cols is the scan's columns, in the order the inventory wrote them.
var Cols = []string{"lines", "content", "sig", "sigd",
	"core_sig_match", "core_sig_pct", "core_sigd_match", "core_sigd_pct", "core_lrun_longest", "core_lrun_n", "core_lrun_lines",
	"core_srun_longest", "core_srun_sigmax", "core_srun_n", "core_srun_lines", "core_srun_pct", "core_srun_weak",
	"ext_sig_match", "ext_sig_pct", "ext_sigd_match", "ext_sigd_pct", "ext_lrun_longest", "ext_lrun_n", "ext_lrun_lines",
	"ext_srun_longest", "ext_srun_sigmax", "ext_srun_n", "ext_srun_lines", "ext_srun_pct", "ext_srun_weak",
	"best_src_n", "best_src", "core_top", "ext_top"}

// Col is one of Cols, as str() writes it.
func (s *Scan) Col(name string) string {
	switch name {
	case "lines":
		return strconv.Itoa(s.Lines)
	case "content":
		return strconv.Itoa(s.Content)
	case "sig":
		return strconv.Itoa(s.Sig)
	case "sigd":
		return strconv.Itoa(s.Sigd)
	case "best_src_n":
		return strconv.Itoa(s.BestSrcN)
	case "best_src":
		return s.BestSrc
	}
	tier, rest, _ := strings.Cut(name, "_")
	t := s.Tier[tier]
	switch rest {
	case "sig_match":
		return strconv.Itoa(t.SigMatch)
	case "sig_pct":
		return py.Float(t.SigPct)
	case "sigd_match":
		return strconv.Itoa(t.SigdMatch)
	case "sigd_pct":
		return py.Float(t.SigdPct)
	case "lrun_longest":
		return strconv.Itoa(t.LrunLongest)
	case "lrun_n":
		return strconv.Itoa(t.LrunN)
	case "lrun_lines":
		return strconv.Itoa(t.LrunLines)
	case "srun_longest":
		return strconv.Itoa(t.SrunLongest)
	case "srun_sigmax":
		return strconv.Itoa(t.SrunSigmax)
	case "srun_n":
		return strconv.Itoa(t.SrunN)
	case "srun_lines":
		return strconv.Itoa(t.SrunLines)
	case "srun_pct":
		return py.Float(t.SrunPct)
	case "srun_weak":
		return strconv.Itoa(t.SrunWeak)
	case "top":
		return t.Top
	}
	panic("taint: no column " + name)
}
