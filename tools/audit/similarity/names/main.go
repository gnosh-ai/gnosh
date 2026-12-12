// Names is the part of the similarity audit that checks by name and by
// whole file.
//
//	names gitsim     git's own copy detection. A scratch repository holds one
//	                 commit with Crush's fork-point tree under base/ and
//	                 upstream's tree under up/, and a second that adds the new
//	                 tree under new/. `git diff -C --find-copies-harder` then
//	                 says which new file git takes for a copy of which Crush
//	                 file, at 20% similarity and up. The same again with the
//	                 earlier gnosh's whole tree as the first commit.
//	                 -> gitsim-crush.txt, gitsim-old.txt
//	names basenames  new Go files whose file name is also a Crush file's, with
//	                 how much each pair shares. -> basenames.tsv
//	names idents     names Crush declares (packages, types, functions,
//	                 methods, constants, variables, fields, struct-tag keys)
//	                 that no unrelated Go code in the reference declares (Go's
//	                 own source, golang.org/x, gno, testify, cobra, pflag and
//	                 the control programs), and that stand in the new tree.
//	                 Needs decl-*.tsv and use-*.tsv from idents.go.
//	                 -> idents.tsv
//	names api        for each package of new code, the Charm package that
//	                 declares the most of the same exported names, with the
//	                 control programs' packages beside it. -> api.tsv
//	names rc         the words of Crush's config-file language (flags and
//	                 option names) that Crush's package for it and the new
//	                 internal/config both hold; the names of the JSON file
//	                 gnosh reads now are compared by configsurface.
//	                 -> rc.tsv
//	names terms      brand words, environment-variable names and config keys
//	                 of Crush's, counted in every text file of the new tree.
//	                 -> terms.tsv
//	names gomod      what go.mod, go.sum and the import graph say about
//	                 Charm's modules. -> gomod.txt
//
// With no command it does all of them, in that order. It was names.py, and
// gives the same files.
package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/difflib"
	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

func main() {
	cmds := map[string]func(){
		"gitsim": gitsim, "basenames": basenames, "idents": idents, "api": api,
		"rc": rc, "terms": terms, "gomod": gomod,
	}
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"gitsim", "basenames", "idents", "api", "rc", "terms", "gomod"}
	}
	for _, c := range args {
		f, ok := cmds[c]
		if !ok {
			sim.Fail("names: no command %s (gitsim, basenames, idents, api, rc, terms, gomod)", c)
		}
		f()
	}
}

func w(name string) string { return sim.Work(name) }

// run runs a command and returns what it printed, as Python's subprocess
// gave it as text; a failure ends the program.
func run(dir string, env []string, name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		sim.Fail("%s %s: %v: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return text(out)
}

// text is bytes as Python's subprocess reads them with text=True: line ends
// made \n.
func text(b []byte) string {
	s := py.Decode(b)
	if strings.IndexByte(s, '\r') >= 0 {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
	}
	return s
}

// ---- git's copy detection ---------------------------------------------------

func gitsim() {
	ident := []string{"GIT_AUTHOR_NAME=audit", "GIT_AUTHOR_EMAIL=audit@example.com",
		"GIT_COMMITTER_NAME=audit", "GIT_COMMITTER_EMAIL=audit@example.com"}
	type tree struct{ prefix, rev string }
	crush := []tree{{"base", sim.Env("FORK_POINT")}, {"up", sim.Env("UPSTREAM")}}
	if sim.Env("SINCE_REPO") != "" && sim.Env("UPSTREAM_NOW") != "" {
		crush = append(crush, tree{"now", sim.Env("UPSTREAM_NOW")}) // upstream's tree as fetched later
	}
	for _, set := range []struct {
		label string
		trees []tree
	}{{"crush", crush}, {"old", []tree{{"old", sim.Env("OLD_MAIN")}}}} {
		all := true
		for _, t := range set.trees {
			if t.rev == "" {
				all = false
			}
		}
		if !all {
			continue
		}
		d := w("gitsim-" + set.label)
		os.RemoveAll(d)
		if err := os.MkdirAll(d, 0o755); err != nil {
			sim.Fail("%v", err)
		}
		run(d, nil, "git", "init", "-q", ".")
		run(d, nil, "git", "config", "core.autocrlf", "false")
		objects := func(repo string) string {
			o := py.Strip(run("", nil, "git", "-C", repo, "rev-parse", "--git-path", "objects"))
			if !filepath.IsAbs(o) {
				o = filepath.Join(repo, o)
			}
			return o + "\n"
		}
		alt := objects(sim.Env("CRUSH_REPO"))
		if sim.Env("SINCE_REPO") != "" {
			alt += objects(sim.Env("SINCE_REPO"))
		}
		if err := os.WriteFile(filepath.Join(d, ".git", "objects", "info", "alternates"), []byte(alt), 0o644); err != nil {
			sim.Fail("%v", err)
		}
		for _, t := range set.trees {
			run(d, nil, "git", "read-tree", "--prefix="+t.prefix+"/", t.rev+"^{tree}")
		}
		a := py.Strip(run(d, ident, "git", "commit-tree", "-m", "crush", py.Strip(run(d, nil, "git", "write-tree"))))
		copyTree(sim.Env("NEW_TREE"), filepath.Join(d, "new"))
		run(d, nil, "git", "add", "-f", "new")
		b := py.Strip(run(d, ident, "git", "commit-tree", "-p", a, "-m", "new", py.Strip(run(d, nil, "git", "write-tree"))))
		out := run(d, nil, "git", "diff-tree", "-r", "-l0", "-C20%", "--find-copies-harder", "--diff-filter=CR", "--name-status", a, b)
		added := strings.Split(run(d, nil, "git", "diff-tree", "-r", "--no-renames", "--diff-filter=A", "--name-only", a, b), "\n")
		if err := os.WriteFile(w("gitsim-"+set.label+".txt"), []byte(out), 0o644); err != nil {
			sim.Fail("%v", err)
		}
		hist := map[int]int{}
		rows := 0
		for _, l := range py.SplitLines(out) {
			r := strings.Split(l, "\t")
			n, err := strconv.Atoi(r[0][1:])
			if err != nil {
				sim.Fail("gitsim: %q", l)
			}
			hist[n/10*10]++
			rows++
		}
		nadded := 0
		for _, x := range added {
			if x != "" {
				nadded++
			}
		}
		keys := make([]int, 0, len(hist))
		for k := range hist {
			keys = append(keys, k)
		}
		sort.Ints(keys)
		h := py.NewDict()
		for _, k := range keys {
			h.Set(k, hist[k])
		}
		fmt.Printf("%s: %d files of the new tree added; git pairs %d of them with a source at 20%% or more: %s\n",
			set.label, nadded, rows, py.Repr(h))
		os.RemoveAll(filepath.Join(d, "new"))
	}
}

// copyTree is shutil.copytree(src, dst, symlinks=True): folders, files
// with their modes, and links as links.
func copyTree(src, dst string) {
	err := filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(target, to)
		case info.IsDir():
			return os.MkdirAll(to, info.Mode().Perm()|0o700)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, data, info.Mode().Perm())
	})
	if err != nil {
		sim.Fail("copying %s: %v", src, err)
	}
}

// ---- same file names --------------------------------------------------------

// crushList is the rows of the crush list and, when that corpus was built,
// of what Charm has published since.
func crushList() [][2]string {
	var out [][2]string
	add := func(fn string) {
		for _, l := range sim.MustLines(fn) {
			p := strings.Split(l, "\t")
			if len(p) != 2 {
				sim.Fail("%s: a row is not a path and a name: %q", fn, l)
			}
			out = append(out, [2]string{p[0], p[1]})
		}
	}
	add(w("lists/crush-core.tsv"))
	if sim.Exists(w("lists/since.tsv")) {
		add(w("lists/since.tsv"))
	}
	return out
}

// longLines is long_lines: the normalized lines long enough to be
// significant, before the generic-Go filter.
func longLines(lines []string) []string {
	nl, _ := sim.NormLines(lines)
	var out []string
	for _, n := range nl {
		if sim.IsLong(n) {
			out = append(out, n)
		}
	}
	return out
}

func contentLines(lines []string) []string {
	nl, _ := sim.NormLines(lines)
	var out []string
	for _, n := range nl {
		if py.Len(n) >= sim.MinContent {
			out = append(out, n)
		}
	}
	return out
}

func strSet(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func basenames() {
	type file struct{ shown, path string }
	crush := map[string][]file{} // basename -> files
	for _, r := range crushList() {
		path, shown := r[0], r[1]
		name := sim.RSplitAt(shown, "@")
		if strings.HasSuffix(name, ".go") {
			base := sim.AfterLast(name, "/")
			crush[base] = append(crush[base], file{shown, path})
		}
	}
	type row struct {
		rel, group   string
		mset, shared int
		pct          float64
		ratio        float64 // rounded to three places
		ratioSkipped bool    // the pair was too long to compare: -1
		nfiles       int
		best         string
	}
	var rows []row
	nGo, nHit := 0, 0
	tree := sim.Env("NEW_TREE")
	for _, f := range sim.NewTreeFiles("") {
		if !strings.HasSuffix(f.Rel, ".go") || f.Group == "third-party" {
			continue
		}
		nGo++
		base := sim.AfterLast(f.Rel, "/")
		cands, ok := crush[base]
		if !ok {
			continue
		}
		nHit++
		mine := sim.ReadText(filepath.Join(tree, f.Rel))
		mset := strSet(longLines(mine))
		mcontent := contentLines(mine)
		type best struct {
			shared  int
			ratio   float64
			skipped bool
			shown   string
		}
		var b *best
		for _, c := range cands {
			theirs := sim.ReadText(c.path)
			if theirs == nil {
				continue
			}
			tset := strSet(longLines(theirs))
			shared := 0
			for x := range mset {
				if tset[x] {
					shared++
				}
			}
			tcontent := contentLines(theirs)
			cand := best{shared: shared, shown: c.shown}
			if len(mcontent)*len(tcontent) < 4_000_000 {
				cand.ratio = difflib.New(nil, mcontent, tcontent, false).Ratio()
			} else {
				cand.ratio, cand.skipped = -1, true
			}
			if b == nil || cand.shared > b.shared || cand.shared == b.shared && cand.ratio > b.ratio {
				cc := cand
				b = &cc
			}
		}
		if b == nil {
			continue
		}
		r := row{rel: f.Rel, group: f.Group, mset: len(mset), shared: b.shared, nfiles: len(cands), best: b.shown,
			ratioSkipped: b.skipped}
		if len(mset) > 0 {
			r.pct = py.Round(100.0*float64(b.shared)/float64(len(mset)), 1)
		}
		if b.skipped {
			r.ratio = -1
		} else {
			r.ratio = py.Round(b.ratio, 3)
		}
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].pct != rows[j].pct {
			return rows[i].pct > rows[j].pct
		}
		return rows[i].ratio > rows[j].ratio
	})
	out := sim.Create(w("basenames.tsv"))
	out.WriteString("path\tgroup\tdistinct_long_lines\tshared_with_best\tshared_pct\tline_sequence_ratio\tcrush_files_of_that_name\tbest_crush_file\n")
	ratioStr := func(r row) string {
		if r.ratioSkipped {
			return "-1"
		}
		return py.Float(r.ratio)
	}
	for _, r := range rows {
		out.Line(r.rel, r.group, strconv.Itoa(r.mset), strconv.Itoa(r.shared), py.Float(r.pct), ratioStr(r), strconv.Itoa(r.nfiles), r.best)
	}
	out.Close()
	fmt.Printf("Go files of the new tree (third-party left out): %d; with a file name Crush also has: %d\n", nGo, nHit)
	for i, r := range rows {
		if i == 15 {
			break
		}
		fmt.Printf("  %5.1f%% lines, ratio %.3f  %s [%s] <- %s\n", r.pct, r.ratio, r.rel, r.group, r.best)
	}
}

// ---- names ------------------------------------------------------------------

type declVal struct {
	n     int
	first string
}

// declKinds is what a decl file says of one name: its kinds in the order the
// file gives them, with how many files declare it so and the first.
type declKinds struct {
	order []string
	v     map[string]declVal
}

type decls struct {
	order []string
	m     map[string]*declKinds
}

// readDecl is read_decl: name -> kind -> (files, first) of an idents -decl
// file; nothing when the file is not there.
func readDecl(fn string) *decls {
	d := &decls{m: map[string]*declKinds{}}
	lines, err := sim.ReadLines(fn)
	if err != nil {
		return d
	}
	for _, l := range lines {
		p := strings.Split(l, "\t")
		if len(p) != 4 || !py.IsDigits(p[2]) {
			continue
		}
		n, _ := strconv.Atoi(p[2])
		e := d.m[p[1]]
		if e == nil {
			e = &declKinds{v: map[string]declVal{}}
			d.m[p[1]] = e
			d.order = append(d.order, p[1])
		}
		if _, ok := e.v[p[0]]; !ok {
			e.order = append(e.order, p[0])
		}
		e.v[p[0]] = declVal{n, p[3]}
	}
	return d
}

var kindOrder = []string{"package", "type", "func", "method", "const", "var", "field"}

func kindIndex(k string) int {
	for i, x := range kindOrder {
		if x == k {
			return i
		}
	}
	return 9
}

func idents() {
	crush := readDecl(w("decl-core.tsv"))
	ext := readDecl(w("decl-ext.tsv"))
	libs := readDecl(w("decl-libs.tsv"))
	since := readDecl(w("decl-since.tsv"))
	ref := readDecl(w("decl-ref.tsv"))
	type use struct {
		files, count int
		examples     []string
	}
	type uses struct {
		groups map[string]*use
	}
	byName := map[string]*uses{}
	var names []string
	for _, l := range sim.MustLines(w("use-targets.tsv")) {
		p := strings.Split(l, "\t")
		if len(p) != 5 {
			sim.Fail("use-targets.tsv: %q", l)
		}
		s, g, shown, name, n := p[0], p[1], p[2], p[3], p[4]
		if s != "new-tree" {
			continue
		}
		if g == "new" && (strings.HasSuffix(shown, "_test.go") || strings.Contains(shown, "/apptest/") || strings.Contains(shown, "/vtest/")) {
			g = "new (tests)"
		}
		u := byName[name]
		if u == nil {
			u = &uses{groups: map[string]*use{}}
			byName[name] = u
			names = append(names, name)
		}
		e := u.groups[g]
		if e == nil {
			e = &use{}
			u.groups[g] = e
		}
		e.files++
		e.count += sim.Int(n)
		if len(e.examples) < 3 {
			e.examples = append(e.examples, shown)
		}
	}
	type row struct {
		name, kind, all, src string
		nf                   int
		first                string
		counts               [5]int
		examples             string
	}
	var rows []row
	for _, name := range names {
		groups := byName[name].groups
		type kv struct {
			src   string
			nf    int
			first string
		}
		kinds := map[string]kv{}
		var korder []string
		for _, sd := range []struct {
			src string
			d   *decls
		}{{"core", crush}, {"since", since}, {"ext", ext}, {"libs", libs}} {
			e, ok := sd.d.m[name]
			if !ok {
				continue
			}
			for _, k := range e.order {
				if strings.HasPrefix(k, "tag:") {
					continue
				}
				if _, ok := kinds[k]; !ok {
					kinds[k] = kv{sd.src, e.v[k].n, e.v[k].first}
					korder = append(korder, k)
				}
			}
		}
		if len(kinds) == 0 {
			continue
		}
		if _, ok := ref.m[name]; ok {
			continue // unrelated Go code declares it too: an ordinary name
		}
		byIdx := append([]string(nil), korder...)
		sort.SliceStable(byIdx, func(i, j int) bool { return kindIndex(byIdx[i]) < kindIndex(byIdx[j]) })
		k := byIdx[0]
		all := append([]string(nil), korder...)
		sort.Strings(all)
		r := row{name: name, kind: k, all: strings.Join(all, ","), src: kinds[k].src, nf: kinds[k].nf, first: kinds[k].first}
		for i, g := range []string{"new", "new (tests)", "carried", "carried-tools", "third-party"} {
			if e := groups[g]; e != nil {
				r.counts[i] = e.files
			}
		}
		for _, g := range []string{"new", "new (tests)", "carried-tools", "carried"} {
			if e := groups[g]; e != nil {
				r.examples = strings.Join(e.examples, "; ")
				break
			}
		}
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if a, b := kindIndex(rows[i].kind), kindIndex(rows[j].kind); a != b {
			return a < b
		}
		return rows[i].name < rows[j].name
	})
	out := sim.Create(w("idents.tsv"))
	out.WriteString("name\tkind\tall_kinds\tfirst_corpus\tcrush_files_declaring\tfirst_declared_in\tnew_files\tnew_test_files\tcarried_files\tcarried_tools_files\tthird_party_files\texamples\n")
	type key struct{ kind, src string }
	counts := map[key]int{}
	for _, r := range rows {
		out.Line(r.name, r.kind, r.all, r.src, strconv.Itoa(r.nf), r.first,
			strconv.Itoa(r.counts[0]), strconv.Itoa(r.counts[1]), strconv.Itoa(r.counts[2]), strconv.Itoa(r.counts[3]), strconv.Itoa(r.counts[4]), r.examples)
		if r.counts[0] > 0 || r.counts[1] > 0 {
			counts[key{r.kind, r.src}]++
		}
	}
	out.Close()
	keys := make([]key, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].kind != keys[j].kind {
			return keys[i].kind < keys[j].kind
		}
		return keys[i].src < keys[j].src
	})
	d := py.NewDict()
	for _, k := range keys {
		d.Set(py.Tuple{k.kind, k.src}, counts[k])
	}
	fmt.Printf("names Crush or a Charm library declares, that no reference code declares, and that stand in the new tree: %d\n", len(rows))
	fmt.Println("of them in new code, by kind and corpus:", py.Repr(d))
}

// ---- exported names, package by package -------------------------------------

var (
	wc       = "[" + py.WordClass + "]"
	sc       = "[" + py.SpaceClass + "]"
	declRe   = regexp.MustCompile(`^(?:func (?:\([^)]*\) )?([A-Z]` + wc + `*)|type ([A-Z]` + wc + `*))`)
	memberRe = regexp.MustCompile(`^\t([A-Z]` + wc + `*)`) // the \b after a greedy \w* always holds
	cvRe     = regexp.MustCompile(`^(?:const|var) ([A-Z]` + wc + `*)`)
)

// exported is the exported names a Go file declares at top level:
// functions, methods, types, and the constants and variables of its blocks.
func exported(lines []string) map[string]bool {
	out := map[string]bool{}
	block := false
	for _, l := range lines {
		if block {
			if strings.HasPrefix(l, ")") {
				block = false
				continue
			}
			if m := memberRe.FindStringSubmatch(l); m != nil {
				out[m[1]] = true
			}
			continue
		}
		if strings.HasPrefix(l, "const (") || strings.HasPrefix(l, "var (") {
			block = true
			continue
		}
		if m := declRe.FindStringSubmatch(l); m != nil {
			if m[1] != "" {
				out[m[1]] = true
			} else {
				out[m[2]] = true
			}
			continue
		}
		if m := cvRe.FindStringSubmatch(l); m != nil {
			out[m[1]] = true
		}
	}
	return out
}

// dirname is os.path.dirname.
func dirname(p string) string {
	i := strings.LastIndex(p, "/") + 1
	head := p[:i]
	if head != "" && head != strings.Repeat("/", len(head)) {
		head = strings.TrimRight(head, "/")
	}
	return head
}

func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func api() {
	corp := map[string]map[string]bool{} // package -> exported names
	var corder []string
	for _, ls := range []struct {
		fn    string
		strip bool
	}{{"crush-core.tsv", true}, {"since.tsv", true}, {"libs.tsv", false}} {
		if !sim.Exists(w("lists/" + ls.fn)) {
			continue
		}
		for _, l := range sim.MustLines(w("lists/" + ls.fn)) {
			p := strings.Split(l, "\t")
			if len(p) != 2 {
				sim.Fail("lists/%s: %q", ls.fn, l)
			}
			path, shown := p[0], p[1]
			name := shown
			if ls.strip {
				name = sim.RSplitAt(shown, "@")
			}
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			if ls.strip {
				_, rest, ok := strings.Cut(name, ":")
				if !ok {
					sim.Fail("lists/%s: %q", ls.fn, l)
				}
				name = "crush:" + rest
			}
			lines := sim.ReadText(path)
			if lines != nil {
				pkg := sim.RSplitAt(name, "/")
				s, ok := corp[pkg]
				if !ok {
					s = map[string]bool{}
					corp[pkg] = s
					corder = append(corder, pkg)
				}
				for x := range exported(lines) {
					s[x] = true
				}
			}
		}
	}
	type pkey struct{ set, dir string }
	pk := map[pkey]map[string]bool{}
	var porder []pkey
	for _, l := range sim.MustLines(w("lists/targets.tsv")) {
		p := strings.Split(l, "\t")
		if len(p) != 5 {
			sim.Fail("lists/targets.tsv: %q", l)
		}
		s, g, path, shown := p[0], p[1], p[3], p[4]
		if !strings.HasSuffix(shown, ".go") || strings.HasSuffix(shown, "_test.go") {
			continue
		}
		if s == "new-tree" && g != "new" {
			continue
		}
		if strings.HasPrefix(s, "cal:") {
			continue
		}
		lines := sim.ReadText(path)
		if lines != nil {
			d := dirname(shown)
			if d == "" {
				d = "."
			}
			k := pkey{s, d}
			set, ok := pk[k]
			if !ok {
				set = map[string]bool{}
				pk[k] = set
				porder = append(porder, k)
			}
			for x := range exported(lines) {
				set[x] = true
			}
		}
	}
	type row struct {
		set, pkg  string
		n, shared int
		pct       float64
		best      string
		names     []string
	}
	var rows []row
	for _, k := range porder {
		names := pk[k]
		if len(names) < 8 {
			continue
		}
		bestN, bestC := 0, ""
		var bestSh map[string]bool
		for _, c := range corder {
			sh := map[string]bool{}
			for x := range names {
				if corp[c][x] {
					sh[x] = true
				}
			}
			if len(sh) > bestN {
				bestN, bestC, bestSh = len(sh), c, sh
			}
		}
		rows = append(rows, row{k.set, k.dir, len(names), bestN, py.Round(100.0*float64(bestN)/float64(len(names)), 1), bestC, sortedSet(bestSh)})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i].set != "new-tree", rows[j].set != "new-tree"
		if a != b {
			return !a
		}
		return rows[i].pct > rows[j].pct
	})
	out := sim.Create(w("api.tsv"))
	out.WriteString("set\tpackage\texported_names\tshared_with_best\tshared_pct\tbest_charm_package\tshared_names\n")
	for _, r := range rows {
		out.Line(r.set, r.pkg, strconv.Itoa(r.n), strconv.Itoa(r.shared), py.Float(r.pct), r.best, strings.Join(r.names, " "))
	}
	out.Close()
	for _, sel := range []struct {
		label string
		mine  bool
	}{{"new code", true}, {"control", false}} {
		var pct []float64
		for _, r := range rows {
			if (r.set == "new-tree") == sel.mine {
				pct = append(pct, r.pct)
			}
		}
		fmt.Printf("%s: %d packages with 8 or more exported names; share of them a single Charm package also declares: p50 %.1f%% p95 %.1f%% max %.1f%%\n",
			sel.label, len(pct), py.Quantile(pct, 50), py.Quantile(pct, 95), py.Quantile(pct, 100))
	}
	n := 0
	for _, r := range rows {
		if r.set != "new-tree" {
			continue
		}
		if n == 14 {
			break
		}
		n++
		fmt.Printf("  %5.1f%% %3d/%-3d %-28s <- %-60s %s\n", r.pct, r.shared, r.n, r.pkg, lastRunes(r.best, 60), firstRunes(strings.Join(r.names, " "), 150))
	}
	// the packages that stand out, against unrelated libraries of the same trade
	app := sim.Append(w("api.tsv"))
	for _, m := range sim.NameControls {
		d := sim.ModDir(m, sim.Env("CTLCACHE"), sim.Env("MODCACHE"))
		if d == "" {
			fmt.Println("  not in the module caches:", m)
			continue
		}
		theirs := map[string]bool{}
		for _, p := range sim.WalkFiles(d, ".go") {
			if !strings.HasSuffix(p, "_test.go") {
				for x := range exported(sim.ReadText(p)) {
					theirs[x] = true
				}
			}
		}
		for _, r := range rows {
			if r.set != "new-tree" || r.n < 30 || r.pct < 30.0 {
				continue
			}
			mine := pk[pkey{"new-tree", r.pkg}]
			sh := map[string]bool{}
			for x := range mine {
				if theirs[x] {
					sh[x] = true
				}
			}
			app.Line("unrelated-library", r.pkg, strconv.Itoa(len(mine)), strconv.Itoa(len(sh)),
				py.Fixed(100.0*float64(len(sh))/float64(len(mine)), 1), m, strings.Join(sortedSet(sh), " "))
			_, after, ok := strings.Cut(r.best, ":")
			if !ok {
				after = r.best
			}
			fmt.Printf("  %s shares %d of its %d exported names with %s (and %d with %s)\n", r.pkg, len(sh), len(mine), m, r.shared, after)
		}
	}
	app.Close()
	var ctl []row
	for _, r := range rows {
		if r.set != "new-tree" {
			ctl = append(ctl, r)
		}
	}
	sort.SliceStable(ctl, func(i, j int) bool { return ctl[i].pct > ctl[j].pct })
	for i, r := range ctl {
		if i == 8 {
			break
		}
		fmt.Printf("  ctl %5.1f%% %3d/%-3d %-40s <- %s\n", r.pct, r.shared, r.n, lastRunes(r.set+" "+r.pkg, 40), lastRunes(r.best, 60))
	}
}

// lastRunes is s[-n:].
func lastRunes(s string, n int) string {
	rs := []rune(s)
	if len(rs) > n {
		rs = rs[len(rs)-n:]
	}
	return string(rs)
}

// firstRunes is s[:n].
func firstRunes(s string, n int) string {
	rs := []rune(s)
	if len(rs) > n {
		rs = rs[:n]
	}
	return string(rs)
}

// ---- the words of the config file ------------------------------------------

var (
	rcWordRe = regexp.MustCompile(`^--?[a-z][a-z0-9]*(?:-[a-z0-9]+)*$|^[a-z][a-z0-9]*(?:-[a-z0-9]+)+$`)
	goStrRe  = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)
)

// rc: Crush reads a config file of shell-like lines ("crushrc": provider
// add ... --base-url ..., option request-timeout 900). At the first audit
// the new gnosh read the same language as "gnoshrc"; since then it reads
// one JSON file, and configsurface compares that file's names with Crush's.
// This count is kept so that a word of the old language that comes back is
// seen: the words of it (flags, and option names with a dash in them) that
// stand as string literals both in Crush's package for it
// (internal/shellconfig, at the fork point or upstream) and in the new
// internal/config, tests left out; and the same for the words the earlier
// gnosh added to that package.
func rc() {
	words := func(paths []string) map[string]bool {
		out := map[string]bool{}
		for _, p := range paths {
			for _, l := range sim.ReadText(p) {
				for _, m := range goStrRe.FindAllStringSubmatch(l, -1) {
					if rcWordRe.MatchString(m[1]) {
						out[m[1]] = true
					}
				}
			}
		}
		return out
	}
	var crush []string
	for _, r := range crushList() {
		path, shown := r[0], r[1]
		_, name, ok := strings.Cut(sim.RSplitAt(shown, "@"), ":")
		if !ok {
			sim.Fail("rc: %q", shown)
		}
		if strings.HasPrefix(name, "internal/shellconfig/") && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			crush = append(crush, path)
		}
	}
	var old []string
	if sim.IsDir(w("old/internal/shellconfig")) {
		for _, p := range sim.WalkFiles(w("old/internal/shellconfig"), ".go") {
			if !strings.HasSuffix(p, "_test.go") {
				old = append(old, p)
			}
		}
	}
	var mine []string
	for _, p := range sim.WalkFiles(filepath.Join(sim.Env("NEW_TREE"), "internal/config"), ".go") {
		if !strings.HasSuffix(p, "_test.go") {
			mine = append(mine, p)
		}
	}
	cw, ow, nw := words(crush), words(old), words(mine)
	all := map[string]bool{}
	for _, s := range []map[string]bool{cw, ow, nw} {
		for x := range s {
			all[x] = true
		}
	}
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return ""
	}
	out := sim.Create(w("rc.tsv"))
	out.WriteString("word\tkind\tin_crush\tin_earlier_gnosh_only\tin_new_config\n")
	for _, x := range sortedSet(all) {
		kind := "name"
		if strings.HasPrefix(x, "-") {
			kind = "flag"
		}
		out.Line(x, kind, yes(cw[x]), yes(ow[x] && !cw[x]), yes(nw[x]))
	}
	out.Close()
	for _, sel := range []struct {
		label string
		flag  bool
	}{{"flags", true}, {"names with a dash", false}} {
		pick := func(x string) bool { return strings.HasPrefix(x, "-") == sel.flag }
		c, o, n := map[string]bool{}, map[string]bool{}, map[string]bool{}
		for x := range cw {
			if pick(x) {
				c[x] = true
			}
		}
		for x := range ow {
			if !cw[x] && pick(x) {
				o[x] = true
			}
		}
		for x := range nw {
			if pick(x) {
				n[x] = true
			}
		}
		cn, on, own := 0, 0, 0
		for x := range n {
			if c[x] {
				cn++
			}
			if o[x] {
				on++
			}
			if !c[x] && !o[x] {
				own++
			}
		}
		fmt.Printf("%s: Crush's package has %d, of which the new internal/config also has %d; the earlier gnosh added %d more, of which %d; the new one has %d of its own\n",
			sel.label, len(c), cn, len(o), on, own)
	}
}

// ---- brand words, environment variables, config keys ------------------------

var brands = []string{"crush", "charm", "charmbracelet", "charmtone", "catwalk", "fantasy", "bubbletea", "bubble tea", "bubbles",
	"lipgloss", "lip gloss", "glamour", "ultraviolet", "opencode", "termai", "klash", "crash", "hyper"}

var (
	envNameRe = regexp.MustCompile(`^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+$`)
	upperRe   = regexp.MustCompile(`[A-Z][A-Z0-9_]*`)
	keyWordRe = regexp.MustCompile(`[a-z][a-z0-9]*(?:[_-][a-z0-9]+)+`)
	keyNameRe = regexp.MustCompile(`^[a-z][a-z0-9]*(?:[_-][a-z0-9]+)+$`)
)

// foldByte is how Python's re, with IGNORECASE, sees a character when it
// compares it with a small ASCII letter: letters of either case as the
// small one, and the four characters Unicode ties to i, s and k (capital I
// with a dot, the dotless i, the long s, the Kelvin sign) as those. Every
// other character outside ASCII is 0xff, which no pattern letter is.
func foldByte(r rune) byte {
	switch {
	case r >= 'A' && r <= 'Z':
		return byte(r) + 'a' - 'A'
	case r < 0x80:
		return byte(r)
	case r == 0x130 || r == 0x131:
		return 'i'
	case r == 0x17f:
		return 's'
	case r == 0x212a:
		return 'k'
	}
	return 0xff
}

// folded is a text as foldByte sees it, one byte per character.
func folded(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		b = append(b, foldByte(r))
	}
	return string(b)
}

// countWord is len(re.findall(r'(?<![a-z])WORD(?![a-z])', text, re.I)) for a
// text already folded: the times word stands with no letter on either side.
func countWord(f, word string) int {
	n := 0
	isLetter := func(c byte) bool { return c >= 'a' && c <= 'z' }
	for i := 0; ; {
		j := strings.Index(f[i:], word)
		if j < 0 {
			return n
		}
		at := i + j
		end := at + len(word)
		if (at == 0 || !isLetter(f[at-1])) && (end == len(f) || !isLetter(f[end])) {
			n++
			i = end
		} else {
			i = at + 1
		}
		if i > len(f) {
			return n
		}
	}
}

// counter is a Python Counter of strings.
type counter map[string]int

func countAll(re *regexp.Regexp, text string) counter {
	c := counter{}
	for _, m := range re.FindAllString(text, -1) {
		c[m]++
	}
	return c
}

func terms() {
	type file struct {
		rel, group, kind string
		folded           string
		upper, keys      counter
	}
	var files []file
	tree := sim.Env("NEW_TREE")
	for _, f := range sim.NewTreeFiles("") {
		lines := sim.ReadText(filepath.Join(tree, f.Rel))
		if lines == nil {
			continue
		}
		kind := f.Kind
		if f.Group == "new" && kind == "code" && (strings.HasSuffix(f.Rel, "_test.go") || strings.Contains(f.Rel, "/apptest/") || strings.Contains(f.Rel, "/vtest/")) {
			kind = "test"
		}
		text := strings.Join(lines, "\n")
		files = append(files, file{f.Rel, f.Group, kind, folded(text), countAll(upperRe, text), countAll(keyWordRe, text)})
	}
	out := sim.Create(w("terms.tsv"))
	out.WriteString("class\tterm\tgroup\tkind\tfiles\toccurrences\texamples\n")
	emit := func(cls, term string, count func(f *file) int) int {
		type agg struct {
			files, n int
			ex       []string
		}
		type gk struct{ group, kind string }
		aggs := map[gk]*agg{}
		for i := range files {
			f := &files[i]
			n := count(f)
			if n == 0 {
				continue
			}
			k := gk{f.group, f.kind}
			e := aggs[k]
			if e == nil {
				e = &agg{}
				aggs[k] = e
			}
			e.files++
			e.n += n
			if len(e.ex) < 4 {
				e.ex = append(e.ex, fmt.Sprintf("%s(%d)", f.rel, n))
			}
		}
		keys := make([]gk, 0, len(aggs))
		for k := range aggs {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].group != keys[j].group {
				return keys[i].group < keys[j].group
			}
			return keys[i].kind < keys[j].kind
		})
		total := 0
		for _, k := range keys {
			e := aggs[k]
			out.Line(cls, term, k.group, k.kind, strconv.Itoa(e.files), strconv.Itoa(e.n), strings.Join(e.ex, "; "))
			total += e.n
		}
		return total
	}
	for _, b := range brands {
		emit("brand", b, func(f *file) int { return countWord(f.folded, b) })
	}
	// environment-variable names that stand as string literals in Crush's code
	env := map[string]bool{}
	if !sim.Exists(w("strings-ext-all.tsv")) {
		fmt.Println("missing strings-ext-all.tsv (tokscan -strings -uniq -minstr 3 of the ext list)")
	} else {
		for _, fn := range []string{"strings-ext-all.tsv", "strings-since-all.tsv"} {
			if !sim.Exists(w(fn)) {
				continue
			}
			for _, l := range sim.MustLines(w(fn)) {
				p := strings.Split(l, "\t")
				if len(p) >= 3 {
					if s := strings.Trim(p[2], `"`); envNameRe.MatchString(s) {
						env[s] = true
					}
				}
			}
		}
	}
	refEnv := map[string]bool{}
	if sim.Exists(w("strings-ref-all.tsv")) {
		for _, l := range sim.MustLines(w("strings-ref-all.tsv")) {
			p := strings.Split(l, "\t")
			if len(p) >= 3 {
				if s := strings.Trim(p[len(p)-1], `"`); envNameRe.MatchString(s) {
					refEnv[s] = true
				}
			}
		}
	}
	var envOnly []string
	for e := range env {
		if !refEnv[e] {
			envOnly = append(envOnly, e)
		}
	}
	sort.Strings(envOnly)
	nEnv := 0
	for _, e := range envOnly {
		if emit("env", e, func(f *file) int { return f.upper[e] }) > 0 {
			nEnv++
		}
	}
	for _, prefix := range []string{"CRUSH_", "CHARM_", "CATWALK_", "FANTASY_", "OPENCODE_", "BUBBLETEA_", "GLAMOUR_", "LIPGLOSS_", "KLASH_", "CRASH_", "GNOSH_"} {
		emit("env-prefix", prefix, func(f *file) int {
			n := 0
			for t, c := range f.upper {
				if strings.HasPrefix(t, prefix) && len(t) > len(prefix) {
					n += c
				}
			}
			return n
		})
	}
	// config keys: what Crush's struct tags name under json, yaml and toml,
	// less what unrelated code's tags also name
	crush := readDecl(w("decl-core.tsv"))
	ext := readDecl(w("decl-ext.tsv"))
	since := readDecl(w("decl-since.tsv"))
	ref := readDecl(w("decl-ref.tsv"))
	refTags := map[string]bool{}
	for _, n := range ref.order {
		for _, k := range ref.m[n].order {
			if strings.HasPrefix(k, "tag:") {
				refTags[n] = true
				break
			}
		}
	}
	keys := map[string]bool{}
	tagKinds := map[string]bool{"tag:json": true, "tag:yaml": true, "tag:toml": true, "tag:env": true, "tag:flag": true, "tag:mapstructure": true}
	for _, d := range []*decls{crush, ext, since} {
		for _, n := range d.order {
			has := false
			for _, k := range d.m[n].order {
				if tagKinds[k] {
					has = true
					break
				}
			}
			if has && !refTags[n] && keyNameRe.MatchString(n) {
				keys[n] = true
			}
		}
	}
	nKey := 0
	for _, k := range sortedSet(keys) {
		if emit("config-key", k, func(f *file) int { return f.keys[k] }) > 0 {
			nKey++
		}
	}
	out.Close()
	fmt.Printf("environment names in Crush strings and in no reference string: %d, of which in the new tree: %d\n", len(envOnly), nEnv)
	fmt.Printf("config keys (multi-word struct-tag names of Crush, in no reference tag): %d, of which in the new tree: %d\n", len(keys), nKey)
}

// ---- go.mod -----------------------------------------------------------------

var importRe = regexp.MustCompile(`^` + sc + `*(?:[` + py.WordClass + `.]+` + sc + `+)?"((?:charm\.land|github\.com/charmbracelet)/[^"]+)"`)

// namesCharm is re.search(r'charm', s, re.I).
func namesCharm(s string) bool { return strings.Contains(folded(s), "charm") }

func gomod() {
	tree := sim.Env("NEW_TREE")
	var out []string
	for _, fn := range []string{"go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join(tree, fn))
		if err != nil {
			sim.Fail("%v", err)
		}
		all := py.SplitLines(text(data))
		var hits []string
		for _, l := range all {
			if namesCharm(l) {
				hits = append(hits, l)
			}
		}
		out = append(out, fmt.Sprintf("%s: %d lines, %d naming charm", fn, len(all), len(hits)))
		for _, h := range hits {
			out = append(out, "   "+h)
		}
	}
	path := "/usr/local/go/bin:" + os.Getenv("PATH")
	env := []string{"GOFLAGS=-mod=readonly", "GOPROXY=off", "GOTOOLCHAIN=local", "PATH=" + path}
	for _, c := range []struct {
		title string
		args  []string
	}{
		{"modules in the build list (go list -m all)", []string{"list", "-m", "all"}},
		{"packages in the import graph, tests included (go list -deps -test ./...)", []string{"list", "-deps", "-test", "./..."}},
	} {
		goBin, err := lookPath("go", path)
		if err != nil {
			out = append(out, fmt.Sprintf("%s: could not run go: %s", c.title, err))
			continue
		}
		cmd := exec.Command(goBin, c.args...)
		cmd.Dir = tree
		cmd.Env = append(os.Environ(), env...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		code := 0
		if err := cmd.Run(); err != nil {
			ee, ok := err.(*exec.ExitError)
			if !ok {
				out = append(out, fmt.Sprintf("%s: could not run go: %s", c.title, err))
				continue
			}
			code = ee.ExitCode()
		}
		var names, hits []string
		for _, l := range py.SplitLines(text(stdout.Bytes())) {
			if l != "" {
				names = append(names, l)
				if namesCharm(l) {
					hits = append(hits, l)
				}
			}
		}
		tail := ""
		if code != 0 {
			tail = fmt.Sprintf(" (go exited %d: %s)", code, firstRunes(py.Strip(text(stderr.Bytes())), 300))
		}
		out = append(out, fmt.Sprintf("%s: %d, %d naming charm%s", c.title, len(names), len(hits), tail))
		for _, h := range hits {
			out = append(out, "   "+h)
		}
	}
	// an import of a Charm module anywhere in the tree's Go files
	n := 0
	for _, f := range sim.NewTreeFiles("") {
		if !sim.HasSuffix(f.Rel, ".go", ".gno") {
			continue
		}
		for i, l := range sim.ReadText(filepath.Join(tree, f.Rel)) {
			if m := importRe.FindStringSubmatch(l); m != nil {
				n++
				out = append(out, fmt.Sprintf("   import of %s at %s:%d", m[1], f.Rel, i+1))
			}
		}
	}
	out = append(out, fmt.Sprintf("import lines naming a Charm module in the tree's Go files: %d", n))
	if err := os.WriteFile(w("gomod.txt"), []byte(strings.Join(out, "\n")+"\n"), 0o644); err != nil {
		sim.Fail("%v", err)
	}
	fmt.Println(strings.Join(out, "\n"))
}

// lookPath finds a program in a PATH, as Python's subprocess does when it is
// given an environment of its own.
func lookPath(name, path string) (string, error) {
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("[Errno 2] No such file or directory: %s", py.StrRepr(name))
}
