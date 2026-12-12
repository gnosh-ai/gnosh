// Command carried writes and checks the tables of carried files in
// CARRIED.md. Run it from the repository root:
//
//	go run ./tools/audit/carried check [files] [tools] [bench]
//	    Needs only this repository. For every row of the table of files it
//	    hashes the file in the tree, first undoing the edits this program
//	    lists for that file, and compares the result with the SHA-256 of the
//	    staged original that the row records. It also checks that the
//	    carried directories hold nothing but the files in the table and the
//	    files listed as written fresh, and that the summary table adds up.
//	    For the tools in internal/gnovm/tools, which were made from their
//	    staged files with changes too large to undo, it checks what can be
//	    checked without the originals; "The tools" below says what. The
//	    files of bench have a rule of their own; "The bench" below says it.
//	    It exits non-zero and says why if anything differs. Named, files,
//	    tools and bench hold it to the table of files, the tools' section or
//	    the bench's alone.
//
//	go run ./tools/audit/carried write --staged DIR --scan FILE
//	    Needs the inventory's staging folder: DIR is its files/ directory
//	    and FILE its scan.tsv. It compares every file in the carried
//	    directories with its staged original, requires each difference to be
//	    exactly the edits listed in record.go, and rewrites the tables of
//	    CARRIED.md, each between its pair of marker lines. The rest of
//	    CARRIED.md is written by hand. For the tools it checks the record
//	    against the staged originals and the scan, and writes the list of
//	    their strings. It then runs the check.
//
//	go run ./tools/audit/carried tools --staged DIR --scan FILE
//	    The part of "write" that is about the tools, alone: of the staging
//	    folder it reads only DIR/internal/gnovm/tools and the scan's rows for
//	    those files, and of CARRIED.md it rewrites only the tools' table. It
//	    then runs the check.
//
//	go run ./tools/audit/carried bench --staged DIR --scan FILE
//	    The part of "write" that is about the bench, alone: of the staging
//	    folder it reads only DIR/bench and the scan's rows for those files,
//	    and of CARRIED.md it rewrites only the bench's table. It then runs
//	    the check.
//
// The table of files has one row per carried file: its path here, its path
// in the earlier gnosh, its kind, the size of the staged original, the
// scan's two measures for it (the share of its distinct significant lines
// that also stand in Charm's code, and the longest run of consecutive lines
// the two share), the SHA-256 of the staged original, and what was changed.
//
// The tools. The seven files of internal/gnovm/tools (the gnovm_run,
// gnovm_new, gnovm_list and gnovm_drop tools and their tests) were written
// against the earlier harness's tool interface. Each file here was made from
// the staged file of the same name by replacing every call into that
// harness, so no list of one-line edits gives the original back, and the
// files have a table of their own in CARRIED.md. What "check" holds them to:
//
//   - the directory holds exactly the files this program lists for it, each
//     made from a staged file or written fresh, and every staged file of the
//     directory is the source of one;
//   - the table in CARRIED.md is the one this program writes from its own
//     record of the staged originals (size, SHA-256, the scan's numbers), so
//     neither can be changed without the other;
//   - every string the staged tools.go and memtodos.go held (what a model is
//     told about the tools, their argument names, every result and error
//     text) is still, byte for byte, a string of the files here that are not
//     tests, but for the few this program lists as dropped, with the reason.
//     The strings are kept in tools/audit/gnovm-tools-strings.json, which
//     "write" and "tools" make from the staged files.
//
// "write" and "tools" check more, since they have the originals: that each
// staged file has the size and SHA-256 recorded here and the scan's numbers,
// and that every string of the staged tools.go and memtodos.go is either
// kept or listed as dropped. What none of the three can check is that the
// code around the strings does what the staged code did; the package's
// tests are for that.
//
// The bench. The staged files of bench (the harness bench: its metering
// proxy, its runners, four tasks, scoring scripts and the earlier results)
// came in three ways, and each has a row in a table of its own in
// CARRIED.md:
//
//   - carried: byte for byte. "check" hashes the file and compares it with
//     the SHA-256 of the staged original, as for the table of files.
//   - carried with changes: the staged file with lines replaced, added or
//     left out, so that it drives this repository's gnosh and not the
//     earlier one. The lines that were replaced are not kept anywhere, this
//     program included: some of them named the earlier program's files, and
//     one block quoted words of other programs' prompts. So "check" cannot
//     undo the changes. It holds each such file to the lines that were kept
//     instead: tools/audit/bench-kept.json lists, for each file, the runs of
//     consecutive lines of the staged original that stand in the file here
//     (where each begins in the original, how many lines it is, and the
//     SHA-256 of its bytes), and "check" finds every run in the file, byte
//     for byte and in order. A changed line of the original is thus seen,
//     and a line added between two runs is not: the lines that are new are
//     this repository's and are read in the file itself.
//   - not brought: staged, and left behind. "check" fails if it appears.
//
// A fourth way is ready for files that were brought and later written
// again in Go ("brought, then rewritten in Go"): such a file is held, as
// one not brought is, to be absent, and the Go that does its work is listed
// as fresh.
//
// "check" also holds bench to exactly those files and the ones this program
// lists as written fresh, one by one or as a folder of them
// (benchFreshDirs), and the table in CARRIED.md to this program's record.
// "write" and "bench", which have the originals, check that record
// against them (size, SHA-256, the scan's verdict and numbers), that a
// carried file is its original, and make the list of kept runs by comparing
// each changed file with its original, line by line, as Python's
// difflib.SequenceMatcher does (tools/audit/internal/difflib), so that the
// list is the one the earlier Python script made.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/difflib"
	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
)

func fail(format string, args ...any) {
	fmt.Fprintln(os.Stderr, "carried: "+fmt.Sprintf(format, args...))
	os.Exit(1)
}

func sha(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func read(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		fail("%v", err)
	}
	return data
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// comma is Python's format(n, ","): the digits in groups of three.
func comma(n int) string {
	s := strconv.Itoa(n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// walk lists the files under root (links to folders are not followed),
// leaving out the Finder's .DS_Store and, when skip says so, a folder.
func walk(root string, skip func(dir string) bool) []string {
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && skip != nil && skip(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 && isDir(p) {
			return nil
		}
		if d.Name() != ".DS_Store" {
			out = append(out, filepath.ToSlash(p))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// treeFiles is every file under the carried directories, and the single
// files, by path; but for the tools, which toolsFiles lists.
func treeFiles() []string {
	var out []string
	for _, p := range singleFiles {
		if !isFile(p) {
			fail("no file %s: run from the repository root", p)
		}
		out = append(out, p)
	}
	for _, root := range roots {
		if !isDir(root) {
			fail("no directory %s: run from the repository root", root)
		}
		for _, p := range walk(root, nil) {
			if !strings.HasPrefix(p, toolsDir+"/") {
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}

// toolsFiles is every file of the tools' directory, by path.
func toolsFiles() []string { return walk(toolsDir, nil) }

// toolsStringsHere is the strings of the tools' files here that are not
// tests.
func toolsStringsHere() map[string]bool {
	here := map[string]bool{}
	for _, p := range toolsFiles() {
		if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			for _, s := range goStrings(string(read(p)), p) {
				here[s] = true
			}
		}
	}
	return here
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// toolsTable is the table of the tools in CARRIED.md, from the record.
func toolsTable() []string {
	out := []string{
		"| file | made from the staged | the scan's verdict | symbols of the earlier harness it used | bytes | line share | longest run | SHA-256 of the staged original | what it is now |",
		"|---|---|---|---:|---:|---:|---:|---|---|",
	}
	for _, p := range sortedKeys(tools) {
		t := tools[p]
		out = append(out, fmt.Sprintf("| `%s` | `%s` | %s | %d | %s | %s%% | %s | `%s` | %s |", p, p, t.verdict, t.syms, comma(t.size), t.share, t.run, t.digest, t.now))
	}
	return out
}

func nonEmpty(lines []string) []string {
	var out []string
	for _, l := range lines {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// checkTools holds the tools' directory to its record; it returns how many
// of its files were made from staged files, how many are fresh, and how
// many strings of the staged ones stand in them.
func checkTools() (int, int, int) {
	inDir := map[string]bool{}
	for _, p := range toolsFiles() {
		inDir[p] = true
	}
	for p := range tools {
		if !inDir[p] {
			fail("%s is recorded as made from a staged file but is not in the tree", p)
		}
	}
	isFresh := map[string]bool{}
	for _, p := range toolsFresh {
		isFresh[p] = true
	}
	var extra []string
	for _, p := range sortedKeys(inDir) {
		if _, ok := tools[p]; !ok && !isFresh[p] {
			extra = append(extra, p)
		}
	}
	if len(extra) > 0 {
		fail("in %s but neither made from a staged file nor listed as fresh: %s", toolsDir, strings.Join(extra, ", "))
	}
	text := string(read(carriedMD))
	for _, p := range toolsFresh {
		if !inDir[p] {
			fail("%s is listed as fresh but is not in the tree", p)
		}
		if !strings.Contains(text, "`"+p+"`") {
			fail("%s is fresh but %s does not say why it exists", p, carriedMD)
		}
	}
	lines := strings.Split(text, "\n")
	a, b := block(lines, toolsBegin, toolsEnd)
	if !equal(nonEmpty(lines[a+1:b]), toolsTable()) {
		fail("the table of the tools in %s is not the one this program's record gives", carriedMD)
	}
	if !isFile(toolsStrings) {
		fail("no file %s: it lists the strings of the staged tools", toolsStrings)
	}
	var kept []string
	if err := json.Unmarshal(read(toolsStrings), &kept); err != nil {
		fail("%s: %v", toolsStrings, err)
	}
	ok := len(kept) > 0
	for i, s := range kept {
		if i > 0 && kept[i-1] >= s {
			ok = false
		}
		if _, dropped := toolsDropped[s]; dropped {
			ok = false
		}
	}
	if !ok {
		fail("%s is not a sorted list of strings, each once, none of them listed as dropped", toolsStrings)
	}
	here := toolsStringsHere()
	var gone []string
	for _, s := range kept {
		if !here[s] {
			gone = append(gone, py.StrRepr(s))
		}
	}
	if len(gone) > 0 {
		fail("strings of the staged tools that no longer stand in %s, byte for byte: %s", toolsDir, strings.Join(gone, "; "))
	}
	return len(tools), len(toolsFresh), len(kept)
}

// benchFiles is every file of the bench's directory, by path. What Python
// leaves beside a script it ran is passed over: it is never committed.
func benchFiles() []string {
	return walk(benchDir, func(name string) bool { return name == "__pycache__" })
}

// A keptRecord is what of a staged original stands in the file made from it.
type keptRecord struct {
	Lines  int     `json:"lines"`
	Kept   int     `json:"kept"`
	Blocks [][]any `json:"blocks"`
}

func blank(line []byte) bool { return len(bytes.Trim(line, " \t\n\r\v\f")) == 0 }

// benchKept is what of a staged original stands in the file made from it:
// the runs of consecutive lines the two share, in order, as [the run's
// first line in the original, its length in lines, the SHA-256 of its
// bytes], how many of the original's lines are not blank, and how many of
// those stand.
func benchKept(orig, here []byte) keptRecord {
	a, b := bytes.Split(orig, []byte("\n")), bytes.Split(here, []byte("\n"))
	as, bs := make([]string, len(a)), make([]string, len(b))
	for i := range a {
		as[i] = string(a[i])
	}
	for i := range b {
		bs[i] = string(b[i])
	}
	r := keptRecord{Blocks: [][]any{}}
	for _, m := range difflib.New(nil, as, bs, false).MatchingBlocks() {
		if m.Size == 0 {
			continue
		}
		run := a[m.I : m.I+m.Size]
		r.Blocks = append(r.Blocks, []any{m.I + 1, m.Size, sha(bytes.Join(run, []byte("\n")))})
		for _, l := range run {
			if !blank(l) {
				r.Kept++
			}
		}
	}
	for _, l := range a {
		if !blank(l) {
			r.Lines++
		}
	}
	return r
}

// benchStands finds every kept run of a staged original in the file here, in
// order, and returns how many lines that are not blank they hold.
func benchStands(path string, rec keptRecord) int {
	lines := bytes.Split(read(path), []byte("\n"))
	pos, kept := 0, 0
	for _, blk := range rec.Blocks {
		first, size, digest := toInt(blk[0]), toInt(blk[1]), fmt.Sprint(blk[2])
		at := -1
		for i := pos; i <= len(lines)-size; i++ {
			if sha(bytes.Join(lines[i:i+size], []byte("\n"))) == digest {
				at = i
				break
			}
		}
		if at < 0 {
			which := fmt.Sprintf("lines %d to %d", first, first+size-1)
			if size == 1 {
				which = fmt.Sprintf("line %d", first)
			}
			fail("%s: %s of its staged original no longer stand in it, byte for byte and after the lines before them", path, which)
		}
		for _, l := range lines[at : at+size] {
			if !blank(l) {
				kept++
			}
		}
		pos = at + size
	}
	return kept
}

func toInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case float64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	}
	fail("a run of %s is not [line, length, checksum]", benchKeptFile)
	return 0
}

// benchTable is the table of the bench in CARRIED.md, from the record and
// the list of kept runs.
func benchTable(kept map[string]keptRecord) []string {
	out := []string{
		"| path, as it was and as it is | how it came | bytes | line share | longest run | SHA-256 of the staged original | lines kept | what was changed, or why it was left |",
		"|---|---|---:|---:|---:|---|---:|---|",
	}
	count, sizeOf := map[string]int{}, map[string]int{}
	lines, stand, total := 0, 0, 0
	for _, p := range sortedKeys(bench) {
		r := bench[p]
		count[r.how]++
		sizeOf[r.how] += r.size
		total += r.size
		cell := map[string]string{howCarried: "all", howLeft: "none", howPorted: "none"}[r.how]
		if r.how == howChanged {
			cell = fmt.Sprintf("%d of %d", kept[p].Kept, kept[p].Lines)
			lines += kept[p].Lines
			stand += kept[p].Kept
		}
		out = append(out, fmt.Sprintf("| `%s` | %s | %s | %s%% | %s | `%s` | %s | %s |", p, r.how, comma(r.size), r.share, r.run, r.digest, cell, r.what))
	}
	var parts []string
	for _, h := range []string{howCarried, howChanged, howLeft, howPorted} {
		if count[h] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s (%s bytes)", count[h], h, comma(sizeOf[h])))
		}
	}
	out = append(out, fmt.Sprintf("| **all** | %s | **%s** | | | | %d of %d in the changed files | |", strings.Join(parts, ", "), comma(total), stand, lines))
	return out
}

// absent says whether a bench file is recorded as not in the tree.
func absent(how string) bool { return how == howLeft || how == howPorted }

func readKept() map[string]keptRecord {
	if !isFile(benchKeptFile) {
		fail("no file %s: it lists the lines kept of the bench's changed files", benchKeptFile)
	}
	var kept map[string]keptRecord
	d := json.NewDecoder(bytes.NewReader(read(benchKeptFile)))
	d.UseNumber()
	if err := d.Decode(&kept); err != nil {
		fail("%s: %v", benchKeptFile, err)
	}
	return kept
}

// checkBench holds the bench's directory to its record; it returns how many
// of its staged files are here byte for byte, how many with changes, how
// many of the changed files' lines stand and of how many, how many staged
// files are not here, and how many files are fresh.
func checkBench() []any {
	inDir := map[string]bool{}
	for _, p := range benchFiles() {
		inDir[p] = true
	}
	here := map[string]bool{}
	for p, r := range bench {
		if !absent(r.how) {
			here[p] = true
		}
	}
	for _, p := range sortedKeys(bench) {
		if here[p] != inDir[p] {
			fail("%s is recorded as %s, and the tree says otherwise", p, bench[p].how)
		}
	}
	isFresh := map[string]bool{}
	for _, p := range benchFresh {
		isFresh[p] = true
	}
	inFreshDir := func(p string) bool {
		for _, d := range benchFreshDirs {
			if strings.HasPrefix(p, d) {
				return true
			}
		}
		return false
	}
	var extra []string
	nfresh := len(benchFresh)
	for _, p := range sortedKeys(inDir) {
		if !here[p] && !isFresh[p] {
			if inFreshDir(p) {
				nfresh++
				continue
			}
			extra = append(extra, p)
		}
	}
	if len(extra) > 0 {
		fail("in %s but neither a staged file nor listed as fresh: %s", benchDir, strings.Join(extra, ", "))
	}
	text := string(read(carriedMD))
	for _, p := range benchFresh {
		if !inDir[p] {
			fail("%s is listed as fresh but is not in the tree", p)
		}
		if !strings.Contains(text, "`"+p+"`") {
			fail("%s is fresh but %s does not say why it exists", p, carriedMD)
		}
	}
	for _, d := range benchFreshDirs {
		if !strings.HasPrefix(d, benchDir+"/") || !strings.HasSuffix(d, "/") {
			fail("%s is listed as a fresh folder, but is not a folder of %s ending in /", d, benchDir)
		}
		n := 0
		for p := range inDir {
			if strings.HasPrefix(p, d) {
				n++
				if here[p] || isFresh[p] {
					fail("%s is in the fresh folder %s and is listed on its own as well", p, d)
				}
			}
		}
		if n == 0 {
			fail("%s is listed as a fresh folder but holds no file", d)
		}
		if !strings.Contains(text, "`"+d+"`") {
			fail("%s is a fresh folder but %s does not say why it exists", d, carriedMD)
		}
	}
	kept := readKept()
	var changed []string
	for _, p := range sortedKeys(bench) {
		if bench[p].how == howChanged {
			changed = append(changed, p)
		}
	}
	if !equal(sortedKeys(kept), changed) {
		fail("%s does not list exactly the bench's changed files", benchKeptFile)
	}
	carried, lines, stand := 0, 0, 0
	for _, p := range sortedKeys(here) {
		r := bench[p]
		data := read(p)
		if r.how == howCarried {
			if sha(data) != r.digest || len(data) != r.size {
				fail("%s is not its staged original, byte for byte", p)
			}
			carried++
			continue
		}
		if sha(data) == r.digest {
			fail("%s is its staged original, byte for byte: record it as carried", p)
		}
		if benchStands(p, kept[p]) != kept[p].Kept {
			fail("%s: the count of its kept lines is not the one %s gives", p, benchKeptFile)
		}
		lines += kept[p].Lines
		stand += kept[p].Kept
	}
	md := strings.Split(text, "\n")
	a, b := block(md, benchBegin, benchEnd)
	if !equal(nonEmpty(md[a+1:b]), benchTable(kept)) {
		fail("the table of the bench in %s is not the one this program's record gives", carriedMD)
	}
	left, ported := 0, 0
	for _, r := range bench {
		switch r.how {
		case howLeft:
			left++
		case howPorted:
			ported++
		}
	}
	gone := fmt.Sprintf("%d staged file was not brought", left)
	if ported > 0 {
		gone += fmt.Sprintf("; %d brought and since rewritten in Go", ported)
	}
	return []any{benchDir, carried, len(changed), stand, lines, gone, nfresh}
}

// originalOf is the staged original of a file, from its bytes here: its
// edits undone.
func originalOf(path string, here []byte) []byte {
	data := here
	es, _ := editsOf(path)
	for _, e := range es {
		if bytes.Count(data, []byte(e.new)) != 1 {
			fail("%s: the edited line is not there exactly once: %s", path, py.StrRepr(e.new))
		}
		data = bytes.Replace(data, []byte(e.new), []byte(e.old), 1)
	}
	return data
}

func changedCell(path string) string {
	es, ok := editsOf(path)
	if !ok || len(es) == 0 {
		return "nothing"
	}
	var notes []string
	for _, e := range es {
		notes = append(notes, e.note)
	}
	return strings.Join(notes, "; ")
}

// block is where the block between two marker lines starts and ends.
func block(lines []string, begin, end string) (int, int) {
	a, b := -1, -1
	for i, l := range lines {
		if a < 0 && l == begin {
			a = i
		}
		if b < 0 && l == end {
			b = i
		}
	}
	if a < 0 || b < 0 {
		fail("%s lacks the marker lines %s and %s", carriedMD, begin, end)
	}
	return a, b
}

type fileRow struct {
	path, oldPath, kind string
	size                int
	digest, changed     string
}

// fileRows are the rows of the table of files in CARRIED.md.
func fileRows() []fileRow {
	lines := strings.Split(string(read(carriedMD)), "\n")
	a, b := block(lines, filesBegin, filesEnd)
	var rows []fileRow
	for _, line := range lines[a+1 : b] {
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		raw := strings.Split(strings.Trim(py.Strip(line), "|"), " | ")
		cells := make([]string, len(raw))
		for i, c := range raw {
			cells[i] = py.Strip(c)
		}
		if len(cells) != 8 {
			fail("a row does not have 8 cells: %s", py.Repr(cells))
		}
		size, err := strconv.Atoi(strings.ReplaceAll(cells[3], ",", ""))
		if err != nil {
			fail("a row's size is not a number: %s", py.Repr(cells))
		}
		rows = append(rows, fileRow{strings.Trim(cells[0], "`"), strings.Trim(cells[1], "`"), cells[2], size, strings.Trim(cells[6], "`"), cells[7]})
	}
	if len(rows) == 0 {
		fail("the table of files in %s is empty", carriedMD)
	}
	return rows
}

type summaryRow struct {
	path, kind string
	size       int
}

// summary is the summary table for rows of path, kind and size.
func summary(rows []summaryRow) []string {
	type count struct {
		n, size int
		kinds   map[string]int
	}
	counts := make([]count, len(groups))
	for i := range counts {
		counts[i].kinds = map[string]int{}
	}
	for _, r := range rows {
		found := false
		for i, g := range groups {
			if strings.HasPrefix(r.path, g[0]) {
				counts[i].n++
				counts[i].size += r.size
				counts[i].kinds[r.kind]++
				found = true
				break
			}
		}
		if !found {
			fail("%s belongs to no row of the summary", r.path)
		}
	}
	out := []string{"| what | files | bytes | of which |", "|---|---:|---:|---|"}
	for i, g := range groups {
		var of []string
		for _, k := range kinds {
			if n := counts[i].kinds[k]; n > 0 {
				of = append(of, fmt.Sprintf("%d %s", n, k))
			}
		}
		out = append(out, fmt.Sprintf("| `%s`: %s | %d | %s | %s |", g[0], g[1], counts[i].n, comma(counts[i].size), strings.Join(of, ", ")))
	}
	totalN, totalSize := map[string]int{}, map[string]int{}
	all := 0
	for _, r := range rows {
		totalN[r.kind]++
		totalSize[r.kind] += r.size
		all += r.size
	}
	var of []string
	for _, k := range kinds {
		if totalN[k] > 0 {
			of = append(of, fmt.Sprintf("%d %s (%s bytes)", totalN[k], k, comma(totalSize[k])))
		}
	}
	out = append(out, fmt.Sprintf("| **all** | **%d** | **%s** | %s |", len(rows), comma(all), strings.Join(of, ", ")))
	return out
}

// check holds the tree to the record: the table of files, the tools and the
// bench, or those of the three that parts names.
func check(parts map[string]bool) {
	var out []string
	if parts["files"] {
		out = append(out, checkFiles())
	}
	if parts["tools"] {
		made, nfresh, strs := checkTools()
		out = append(out, fmt.Sprintf("carried: ok: %s holds the %d files made from its staged files and %d fresh ones, as recorded; all %d strings kept from the staged tools stand in them", toolsDir, made, nfresh, strs))
	}
	if parts["bench"] {
		out = append(out, fmt.Sprintf("carried: ok: %s holds %d of its staged files byte for byte and %d with changes, in which %d of the originals' %d lines stand in order; %s; %d fresh files beside them", checkBench()...))
	}
	for _, l := range out {
		fmt.Println(l)
	}
}

// checkFiles holds the tree to the table of files and its summary, and says
// so in a line.
func checkFiles() string {
	rows := fileRows()
	listed := map[string]bool{}
	isKind := map[string]bool{}
	for _, k := range kinds {
		isKind[k] = true
	}
	for _, r := range rows {
		if r.path != r.oldPath {
			fail("%s: carried files keep their paths, but the row says %s", r.path, r.oldPath)
		}
		if listed[r.path] {
			fail("%s is listed twice", r.path)
		}
		listed[r.path] = true
		if !isFile(r.path) {
			fail("%s is in the table but not in the tree", r.path)
		}
		here := read(r.path)
		orig := originalOf(r.path, here)
		if sha(orig) != r.digest {
			fail("%s is not its staged original with the listed edits", r.path)
		}
		if len(orig) != r.size {
			fail("%s: the size in the table is not the original's", r.path)
		}
		if !isKind[r.kind] {
			fail("%s: unknown kind %s", r.path, r.kind)
		}
		_, hasEdits := editsOf(r.path)
		if (r.kind == "carried with changes") != hasEdits {
			fail("%s: its kind, %s, does not fit the edits listed for it", r.path, r.kind)
		}
		if r.kind == "third-party" && !bytes.Equal(here, orig) {
			fail("%s is third-party and may not be changed", r.path)
		}
		if r.changed != changedCell(r.path) {
			fail("%s: the table's account of what changed is not this program's", r.path)
		}
	}
	for _, e := range edits {
		if !listed[e.path] {
			fail("%s has edits listed here but no row in the table", e.path)
		}
	}
	inTree := map[string]bool{}
	for _, p := range treeFiles() {
		inTree[p] = true
	}
	isFresh := map[string]bool{}
	for _, p := range fresh {
		isFresh[p] = true
	}
	var extra []string
	for _, p := range sortedKeys(inTree) {
		if !listed[p] && !isFresh[p] {
			extra = append(extra, p)
		}
	}
	if len(extra) > 0 {
		fail("in the carried directories but neither carried nor listed as fresh: %s", strings.Join(extra, ", "))
	}
	text := string(read(carriedMD))
	for _, p := range fresh {
		if !inTree[p] {
			fail("%s is listed as fresh but is not in the tree", p)
		}
		if !strings.Contains(text, "`"+p+"`") {
			fail("%s is fresh but %s does not say why it exists", p, carriedMD)
		}
	}
	lines := strings.Split(text, "\n")
	a, b := block(lines, summaryBegin, summaryEnd)
	var srows []summaryRow
	for _, r := range rows {
		srows = append(srows, summaryRow{r.path, r.kind, r.size})
	}
	if !equal(nonEmpty(lines[a+1:b]), summary(srows)) {
		fail("the summary table in %s does not add up to the table of files", carriedMD)
	}
	return fmt.Sprintf("carried: ok: %d carried files are their staged originals, but for the listed edits to %d of them; %d fresh files beside them", len(rows), len(edits), len(fresh))
}

// readScan reads the inventory's scan.tsv: a header and tab-separated rows
// (it holds no quotes, so no field is quoted), by path.
func readScan(fn string) map[string]map[string]string {
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(read(fn)), "\r\n", "\n"), "\n"), "\n")
	out := map[string]map[string]string{}
	if len(lines) == 0 {
		return out
	}
	cols := strings.Split(lines[0], "\t")
	for _, l := range lines[1:] {
		if l == "" {
			continue
		}
		f := strings.Split(l, "\t")
		r := map[string]string{}
		for i, c := range cols {
			if i < len(f) {
				r[c] = f[i]
			}
		}
		out[r["path"]] = r
	}
	return out
}

// stagedUnder lists the staged files under dir, relative to the staging
// folder.
func stagedUnder(staged, dir string) []string {
	var out []string
	for _, p := range walk(filepath.Join(staged, dir), nil) {
		rel, err := filepath.Rel(staged, p)
		if err != nil {
			fail("%v", err)
		}
		out = append(out, filepath.ToSlash(rel))
	}
	return out
}

// replaceBlock puts table between a pair of marker lines, with a blank line
// on each side.
func replaceBlock(lines []string, begin, end string, table []string) []string {
	a, b := block(lines, begin, end)
	out := append([]string{}, lines[:a+1]...)
	out = append(out, "")
	out = append(out, table...)
	out = append(out, "")
	return append(out, lines[b:]...)
}

func writeMD(lines []string) {
	if err := os.WriteFile(carriedMD, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		fail("%v", err)
	}
}

func write(staged, scanFn string) {
	scan := readScan(scanFn)
	isFresh := map[string]bool{}
	for _, p := range fresh {
		isFresh[p] = true
	}
	var files []string
	for _, p := range treeFiles() {
		if !isFresh[p] {
			files = append(files, p)
		}
	}
	stagedHere := map[string]bool{}
	for _, p := range singleFiles {
		stagedHere[p] = true
	}
	for _, root := range roots {
		for _, rel := range stagedUnder(staged, root) {
			left := false
			for _, lb := range leftBehind {
				if strings.HasPrefix(rel, lb) {
					left = true
				}
			}
			if !left {
				stagedHere[rel] = true
			}
		}
	}
	inFiles := map[string]bool{}
	for _, p := range files {
		inFiles[p] = true
	}
	var onlyStaged, onlyHere []string
	for _, p := range sortedKeys(stagedHere) {
		if !inFiles[p] {
			onlyStaged = append(onlyStaged, p)
		}
	}
	for _, p := range files {
		if !stagedHere[p] {
			onlyHere = append(onlyHere, p)
		}
	}
	if len(onlyStaged) > 0 || len(onlyHere) > 0 {
		fail("the tree and the staging folder differ: only staged %s; only here %s", py.Repr(nonNil(onlyStaged)), py.Repr(nonNil(onlyHere)))
	}
	table := []string{
		"| new path | old path | kind | bytes | line share | longest run | SHA-256 of the staged original | what was changed |",
		"|---|---|---|---:|---:|---:|---|---|",
	}
	var srows []summaryRow
	for _, p := range files {
		orig := read(filepath.Join(staged, p))
		here := read(p)
		if !bytes.Equal(originalOf(p, here), orig) {
			fail("%s differs from its staged original by more than the listed edits", p)
		}
		es, hasEdits := editsOf(p)
		for _, e := range es {
			if bytes.Count(orig, []byte(e.old)) != 1 {
				fail("%s: the original line is not in the original exactly once: %s", p, py.StrRepr(e.old))
			}
		}
		row, ok := scan[p]
		if !ok {
			fail("%s is not in the scan", p)
		}
		if n, err := strconv.Atoi(row["bytes"]); err != nil || n != len(orig) {
			fail("%s: the scan's size is not the staged file's", p)
		}
		var kind string
		switch row["verdict"] {
		case "THIRD-PARTY":
			kind = "third-party"
			if !bytes.Equal(here, orig) {
				fail("%s is third-party and may not be changed", p)
			}
		case "CARRY", "ADAPT":
			kind = "carried"
			if hasEdits {
				kind = "carried with changes"
			}
		default:
			fail("%s: the scan's verdict is %s", p, row["verdict"])
		}
		share, run := row["ext_sigd_pct"]+"%", row["ext_srun_longest"]
		if row["kind"] == "binary" {
			share, run = "n/a (binary)", "n/a (binary)"
		}
		table = append(table, fmt.Sprintf("| `%s` | `%s` | %s | %s | %s | %s | `%s` | %s |", p, p, kind, comma(len(orig)), share, run, sha(orig), changedCell(p)))
		srows = append(srows, summaryRow{p, kind, len(orig)})
	}
	lines := strings.Split(string(read(carriedMD)), "\n")
	lines = replaceBlock(lines, filesBegin, filesEnd, table)
	lines = replaceBlock(lines, summaryBegin, summaryEnd, summary(srows))
	writeMD(lines)
	fmt.Printf("carried: wrote %d rows to %s\n", len(files), carriedMD)
	writeTools(staged, scan)
	writeBench(staged, scan)
}

// atoi is Python's int() of a field of the scan; one that is not a number ends
// the program, as int() did.
func atoi(s string) int {
	n, err := strconv.Atoi(py.Strip(s))
	if err != nil {
		fail("not a number in the scan: %s", py.StrRepr(s))
	}
	return n
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// writeTools holds the record of the tools to the staged originals and the
// scan, writes the list of the staged tools' strings that the files here
// keep, and rewrites the tools' table in CARRIED.md.
func writeTools(staged string, scan map[string]map[string]string) {
	stagedTools := map[string]bool{}
	for _, p := range stagedUnder(staged, toolsDir) {
		stagedTools[p] = true
	}
	var onlyStaged, onlyRecorded []string
	for _, p := range sortedKeys(stagedTools) {
		if _, ok := tools[p]; !ok {
			onlyStaged = append(onlyStaged, p)
		}
	}
	for _, p := range sortedKeys(tools) {
		if !stagedTools[p] {
			onlyRecorded = append(onlyRecorded, p)
		}
	}
	if len(onlyStaged) > 0 || len(onlyRecorded) > 0 {
		fail("the staged files of %s are not the ones recorded here: only staged %s; only recorded %s", toolsDir, py.Repr(nonNil(onlyStaged)), py.Repr(nonNil(onlyRecorded)))
	}
	for _, p := range sortedKeys(tools) {
		t := tools[p]
		orig := read(filepath.Join(staged, p))
		if len(orig) != t.size || sha(orig) != t.digest {
			fail("%s: the staged original is not the one recorded here (%d bytes, %s)", p, len(orig), sha(orig))
		}
		row, ok := scan[p]
		if !ok {
			fail("%s is not in the scan", p)
		}
		got := py.Tuple{atoi(row["bytes"]), row["verdict"], atoi(row["n_crush_syms"]), row["ext_sigd_pct"], row["ext_srun_longest"]}
		if py.Repr(got) != py.Repr(py.Tuple{t.size, t.verdict, t.syms, t.share, t.run}) {
			fail("%s: the scan's numbers are not the ones recorded here: %s", p, py.Repr(got))
		}
	}
	was := map[string]bool{}
	for _, p := range toolsProgram {
		for _, s := range goStrings(string(read(filepath.Join(staged, p))), p) {
			if s != "" {
				was[s] = true
			}
		}
	}
	for _, s := range sortedKeys(toolsDropped) {
		if !was[s] {
			fail("%s is listed as dropped, but the staged tools never held it", py.StrRepr(s))
		}
	}
	here := toolsStringsHere()
	var gone, kept []string
	for _, s := range sortedKeys(was) {
		_, dropped := toolsDropped[s]
		if !here[s] && !dropped {
			gone = append(gone, py.StrRepr(s))
		}
		if !dropped {
			kept = append(kept, s)
		}
	}
	if len(gone) > 0 {
		fail("strings of the staged tools that are neither in %s nor listed as dropped: %s", toolsDir, strings.Join(gone, "; "))
	}
	if err := os.WriteFile(toolsStrings, []byte(py.JSON(nonNil(kept), 0, false, false)+"\n"), 0o644); err != nil {
		fail("%v", err)
	}
	lines := replaceBlock(strings.Split(string(read(carriedMD)), "\n"), toolsBegin, toolsEnd, toolsTable())
	writeMD(lines)
	fmt.Printf("carried: wrote the %d rows of the tools to %s, and the %d strings kept from the staged tools to %s\n", len(tools), carriedMD, len(kept), toolsStrings)
}

// writeBench holds the record of the bench to the staged originals and the
// scan, writes the list of the lines kept in the changed files, and
// rewrites the bench's table in CARRIED.md.
func writeBench(staged string, scan map[string]map[string]string) {
	stagedBench := map[string]bool{}
	for _, p := range stagedUnder(staged, benchDir) {
		stagedBench[p] = true
	}
	var onlyStaged, onlyRecorded []string
	for _, p := range sortedKeys(stagedBench) {
		if _, ok := bench[p]; !ok {
			onlyStaged = append(onlyStaged, p)
		}
	}
	for _, p := range sortedKeys(bench) {
		if !stagedBench[p] {
			onlyRecorded = append(onlyRecorded, p)
		}
	}
	if len(onlyStaged) > 0 || len(onlyRecorded) > 0 {
		fail("the staged files of %s are not the ones recorded here: only staged %s; only recorded %s", benchDir, py.Repr(nonNil(onlyStaged)), py.Repr(nonNil(onlyRecorded)))
	}
	kept := map[string]keptRecord{}
	for _, p := range sortedKeys(bench) {
		r := bench[p]
		orig := read(filepath.Join(staged, p))
		if len(orig) != r.size || sha(orig) != r.digest {
			fail("%s: the staged original is not the one recorded here (%d bytes, %s)", p, len(orig), sha(orig))
		}
		row, ok := scan[p]
		if !ok {
			fail("%s is not in the scan", p)
		}
		got := py.Tuple{atoi(row["bytes"]), row["verdict"], row["ext_sigd_pct"], row["ext_srun_longest"]}
		if py.Repr(got) != py.Repr(py.Tuple{r.size, r.verdict, r.share, r.run}) {
			fail("%s: the scan's numbers are not the ones recorded here: %s", p, py.Repr(got))
		}
		if absent(r.how) {
			if exists(p) {
				fail("%s is recorded as %s, and it is in the tree", p, r.how)
			}
			continue
		}
		if !isFile(p) {
			fail("%s is recorded as %s but is not in the tree", p, r.how)
		}
		here := read(p)
		if r.how == howCarried && !bytes.Equal(here, orig) {
			fail("%s is recorded as carried and differs from its staged original", p)
		}
		if r.how == howChanged {
			if bytes.Equal(here, orig) {
				fail("%s is recorded as changed and is its staged original, byte for byte", p)
			}
			kept[p] = benchKept(orig, here)
		}
	}
	if err := os.WriteFile(benchKeptFile, []byte(keptJSON(kept)+"\n"), 0o644); err != nil {
		fail("%v", err)
	}
	lines := replaceBlock(strings.Split(string(read(carriedMD)), "\n"), benchBegin, benchEnd, benchTable(kept))
	writeMD(lines)
	fmt.Printf("carried: wrote the %d rows of the bench to %s, and the lines kept of its %d changed files to %s\n", len(bench), carriedMD, len(kept), benchKeptFile)
}

// keptJSON writes the list of kept runs as the earlier script did, with
// Python's json.dumps(kept, indent=0, sort_keys=True).
func keptJSON(kept map[string]keptRecord) string {
	top := map[string]any{}
	for p, r := range kept {
		var blocks []any
		for _, b := range r.Blocks {
			blocks = append(blocks, []any{b[0], b[1], b[2]})
		}
		if blocks == nil {
			blocks = []any{}
		}
		top[p] = map[string]any{"lines": r.Lines, "kept": r.Kept, "blocks": blocks}
	}
	return py.JSON(top, 0, true, true)
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: carried check | write|tools|bench --staged DIR --scan FILE")
		os.Exit(2)
	}
	cmd := os.Args[1]
	switch cmd {
	case "check":
		if len(os.Args) > 2 {
			parts := map[string]bool{}
			for _, a := range os.Args[2:] {
				if !allParts[a] {
					fail("check takes files, tools or bench, or nothing for all three; not %s", a)
				}
				parts[a] = true
			}
			check(parts)
			return
		}
	case "write", "tools", "bench":
		fs := flag.NewFlagSet(cmd, flag.ExitOnError)
		staged := fs.String("staged", "", "the staging folder's files/ directory")
		scan := fs.String("scan", "", "the staging folder's scan.tsv")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(2)
		}
		if *staged == "" || *scan == "" {
			fail("%s needs --staged DIR and --scan FILE", cmd)
		}
		switch cmd {
		case "write":
			write(*staged, *scan)
		case "tools":
			writeTools(*staged, readScan(*scan))
		case "bench":
			writeBench(*staged, readScan(*scan))
		}
	default:
		fmt.Fprintf(os.Stderr, "carried: no command %s (check, write, tools, bench)\n", cmd)
		os.Exit(2)
	}
	check(allParts)
}

// allParts are the three parts of the check.
var allParts = map[string]bool{"files": true, "tools": true, "bench": true}
