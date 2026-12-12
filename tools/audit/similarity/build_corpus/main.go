// Command build_corpus gathers what the new tree is compared against, and the
// lists of files to compare.
//
//	build_corpus crush    Charm's code, the way the earlier inventory built it
//	                      (sim's line scan): "core" = the fork-point tree plus
//	                      every file version an upstream commit since then
//	                      brought in (so upstream's tree today and every line it
//	                      has added); "ext" = core plus every file version
//	                      reachable from any upstream branch or tag. Writes
//	                      corpus.gob, and every text blob to blobs/ with
//	                      lists/crush-{core,ext}.tsv.
//	build_corpus libs     corpus (d): Charm's libraries at the pinned versions
//	build_corpus old      corpus (e): the earlier gnosh's tree, less the files
//	                      CARRIED.md lists (those are in the new tree)
//	build_corpus deps     corpus (f): the earlier gnosh's other dependencies
//	                      that the new go.mod no longer requires
//	build_corpus since    corpus "since", when SINCE_REPO is set: every text
//	                      blob that upstream's branches and tags reach in
//	                      SINCE_REPO (a later fetch) and that the crush corpus
//	                      does not hold. It keeps the first audit's corpora as
//	                      they were and still compares against what Charm has
//	                      published after them.
//	build_corpus targets  lists/targets.tsv: the new tree's files, the control
//	                      set and the calibration sets
//	build_corpus ref      lists/ref.tsv: unrelated Go code (the generic-Go
//	                      reference and the control programs), for the check
//	                      of names
//	build_corpus all      all of the above
//	build_corpus need     print the modules missing from the module caches
//
// Lists are tab-separated: path on disk, name to show. A Crush file is shown
// as tier:path@blob, where tier is base (the fork-point tree), up (brought in
// by an upstream commit since) or hist (the rest of Crush's history) and blob
// is the start of its git blob id, since one path has many versions.
// targets.tsv has the set, the group and the kind in front.
//
// The corpora are kept in WORK as corpus.gob and corpus-NAME.gob; the counts
// of what was gathered go to corpus-stats.json.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

func main() {
	cmd := "all"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if cmd == "need" {
		need()
		return
	}
	statsFn := sim.OutPath("corpus-stats.json")
	stats := map[string]any{}
	if data, err := os.ReadFile(statsFn); err == nil {
		d := json.NewDecoder(strings.NewReader(py.Decode(data)))
		d.UseNumber()
		if err := d.Decode(&stats); err != nil {
			sim.Fail("%s: %v", statsFn, err)
		}
		stats = fromJSON(stats).(map[string]any)
	}
	commits := py.NewDict()
	commits.Set("fork_point", sim.Env("FORK_POINT"))
	commits.Set("upstream", sim.Env("UPSTREAM"))
	commits.Set("old_main", sim.Env("OLD_MAIN"))
	stats["commits"] = commits
	for _, step := range []struct {
		name string
		fn   func() any
	}{{"crush", crush}, {"libs", libs}, {"old", old}, {"deps", deps}, {"since", since}, {"targets", targets}, {"ref", ref}} {
		if cmd == step.name || cmd == "all" {
			stats[step.name] = step.fn()
			if err := os.WriteFile(statsFn, []byte(py.JSON(stats, 1, true, true)), 0o644); err != nil {
				sim.Fail("%v", err)
			}
		}
	}
}

// fromJSON turns what encoding/json read into the values py.JSON writes:
// numbers stay integers when they were.
func fromJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = fromJSON(e)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = fromJSON(e)
		}
		return x
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n
		}
		f, _ := x.Float64()
		return f
	}
	return v
}

func secs(t0 time.Time) string { return fmt.Sprintf("%.0fs", time.Since(t0).Seconds()) }

// blobName is where a blob is written: its id, and the path's extension
// when that is a short one.
func blobName(dir, sha, path string) string {
	ext := sim.SplitExt(path)
	if py.Len(ext) > 12 || strings.Contains(ext, "/") {
		ext = ""
	}
	return sim.OutPath(dir, sha[:2], sha+ext)
}

type crushRow struct{ tier, fn, disp string }

func crush() any {
	t0 := time.Now()
	c := sim.LoadCorpus() // builds WORK/corpus.gob if it is not there
	sizes, _ := c.Stats.Get("sizes")
	fmt.Println("line corpus:", py.Repr(sizes))
	// The same walk again, writing each text blob to disk for the token and
	// text scans. Same order as the corpus build, so a blob keeps the tier
	// and the path it was first seen with.
	repo := sim.Env("CRUSH_REPO")
	cat := sim.NewCat(repo)
	seen := map[string]struct{}{}
	var rows []crushRow
	take := func(sha, path, tier string) {
		if _, ok := seen[sha]; ok {
			return
		}
		seen[sha] = struct{}{}
		data := cat.Get(sha)
		if data == nil || sim.TextLines(data) == nil {
			return
		}
		fn := blobName("blobs", sha, path)
		if !sim.Exists(fn) {
			if err := os.WriteFile(fn, data, 0o644); err != nil {
				sim.Fail("%v", err)
			}
		}
		rows = append(rows, crushRow{tier, fn, fmt.Sprintf("%s:%s@%s", tier, path, sha[:8])})
	}
	for _, r := range sim.LsTree(sim.Git(repo, "ls-tree", "-r", sim.Env("FORK_POINT"))) {
		if r[0] == "blob" {
			take(r[1], r[2], "base")
		}
	}
	for _, l := range py.SplitLines(sim.Git(repo, "rev-list", "--objects", sim.Env("FORK_POINT")+".."+sim.Env("UPSTREAM"))) {
		if sha, path, ok := strings.Cut(l, " "); ok {
			take(sha, path, "up")
		}
	}
	for _, l := range py.SplitLines(sim.Git(repo, "rev-list", "--objects", "--remotes=upstream", "--tags")) {
		if sha, path, ok := strings.Cut(l, " "); ok {
			take(sha, path, "hist")
		}
	}
	cat.Close()
	core := sim.Create(sim.OutPath("lists", "crush-core.tsv"))
	ext := sim.Create(sim.OutPath("lists", "crush-ext.tsv"))
	for _, r := range rows {
		if r.tier != "hist" {
			core.Line(r.fn, r.disp)
		}
		ext.Line(r.fn, r.disp)
	}
	core.Close()
	ext.Close()
	n, g := py.NewDict(), py.NewDict()
	for _, t := range []string{"base", "up", "hist"} {
		nn, gg := 0, 0
		for _, r := range rows {
			if r.tier == t {
				nn++
				if strings.HasSuffix(sim.RSplitAt(r.disp, "@"), ".go") {
					gg++
				}
			}
		}
		n.Set(t, nn)
		g.Set(t, gg)
	}
	fmt.Println("text blobs written:", py.Repr(n), "of which .go:", py.Repr(g), secs(t0))
	out := py.NewDict()
	out.Set("text_blobs", n)
	out.Set("go_blobs", g)
	out.Set("sizes", sizes)
	return out
}

// dirCorpus is a line corpus (the scan's own structure, everything in the
// "core" tier) from folders on disk. roots: shown prefix and folder.
func dirCorpus(name string, roots [][2]string) *py.Dict {
	const maxBytes = 3 << 20
	c := sim.NewCorpus()
	var rows [][2]string
	nfiles, nlines := 0, 0
	for _, root := range roots {
		prefix, d := root[0], root[1]
		for _, p := range sim.WalkFiles(d) {
			if sim.HasSuffix(strings.ToLower(p), sim.TextExtsSkip...) {
				continue
			}
			st, err := os.Stat(p)
			if err != nil || st.Size() > maxBytes {
				continue
			}
			lines := sim.ReadText(p)
			if lines == nil {
				continue
			}
			disp := name + ":" + prefix + "/" + sim.Rel(d, p)
			pid := int32(len(c.Paths))
			c.Paths = append(c.Paths, disp)
			nlines += c.Add(lines, pid, true)
			nfiles++
			rows = append(rows, [2]string{p, disp})
		}
	}
	st := py.NewDict()
	st.Set("files", nfiles)
	st.Set("lines", nlines)
	st.Set("distinct_lines", len(c.CoreLines))
	st.Set("shingles", len(c.CoreSh))
	c.Generic = map[uint64]struct{}{} // the one generic-Go reference is corpus.gob's; it is attached when loading
	c.Stats = st
	if err := sim.WriteCorpus(sim.OutPath("corpus-"+name+".gob"), c); err != nil {
		sim.Fail("%v", err)
	}
	w := sim.Create(sim.OutPath("lists", name+".tsv"))
	for _, r := range rows {
		w.Line(r[0], r[1])
	}
	w.Close()
	fmt.Printf("corpus %s: %s\n", name, py.Repr(st))
	return st
}

func copyDict(d *py.Dict) *py.Dict {
	out := py.NewDict()
	for i, k := range d.Keys {
		out.Set(k, d.Vals[i])
	}
	return out
}

func libs() any {
	var roots [][2]string
	var missing []string
	for _, m := range sim.CharmLibs {
		if d := sim.ModDir(m); d != "" {
			roots = append(roots, [2]string{m, d})
		} else {
			missing = append(missing, m)
		}
	}
	if len(missing) > 0 {
		fmt.Println("MISSING Charm libraries (go mod download them into MODCACHE):", py.Repr(missing))
	}
	st := copyDict(dirCorpus("libs", roots))
	mods := []string{}
	for _, r := range roots {
		mods = append(mods, r[0])
	}
	st.Set("modules", mods)
	st.Set("missing", nonNil(missing))
	return st
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

var reqRe = regexp.MustCompile(`^[` + py.SpaceClass + `]*([` + py.WordClass + `./~-]+\.[` + py.WordClass + `./~-]+)[` + py.SpaceClass + `]+(v[` + py.WordClass + `.+-]+)`)

// requires is the module paths and versions a go.mod requires.
func requires(text string) [][2]string {
	var out [][2]string
	for _, line := range py.SplitLines(text) {
		line, _, _ = strings.Cut(line, "//")
		if sim.HasPrefix(py.Strip(line), "module", "go ", "toolchain", "replace", "exclude") {
			continue
		}
		if m := reqRe.FindStringSubmatch(strings.ReplaceAll(line, "require ", "")); m != nil {
			out = append(out, [2]string{m[1], m[2]})
		}
	}
	return out
}

func deps() any {
	if sim.Env("OLD_MAIN") == "" {
		return py.NewDict()
	}
	old := requires(sim.Git(sim.Env("CRUSH_REPO"), "show", sim.Env("OLD_MAIN")+":go.mod"))
	gomod, err := os.ReadFile(filepath.Join(sim.Env("NEW_TREE"), "go.mod"))
	if err != nil {
		sim.Fail("%v", err)
	}
	newReq := map[string]bool{}
	for _, r := range requires(py.Decode(gomod)) {
		newReq[r[0]] = true
	}
	var roots [][2]string
	var missing []string
	for _, r := range old {
		m, v := r[0], r[1]
		if sim.HasPrefix(m, "charm.land/", "github.com/charmbracelet/", "golang.org/x/") || newReq[m] {
			continue
		}
		if d := sim.ModDir(m + "@" + v); d != "" {
			roots = append(roots, [2]string{m + "@" + v, d})
		} else {
			missing = append(missing, m+"@"+v)
		}
	}
	st := copyDict(dirCorpus("deps", roots))
	mods := []string{}
	for _, r := range roots {
		mods = append(mods, r[0])
	}
	st.Set("modules", mods)
	st.Set("missing", nonNil(missing))
	fmt.Printf("deps: %d modules, %d not in the module cache\n", len(roots), len(missing))
	return st
}

func old() any {
	if sim.Env("OLD_MAIN") == "" {
		return py.NewDict()
	}
	carried := map[string]bool{}
	for _, r := range sim.CarriedTable("") {
		if r.Kind != "bench: not brought" {
			carried[r.Old] = true
		}
	}
	repo := sim.Env("CRUSH_REPO")
	cat := sim.NewCat(repo)
	root := filepath.Dir(sim.OutPath("old", ".keep"))
	for _, r := range sim.LsTree(sim.Git(repo, "ls-tree", "-r", sim.Env("OLD_MAIN"))) {
		if r[0] != "blob" || carried[r[2]] {
			continue
		}
		data := cat.Get(r[1])
		if data == nil || sim.TextLines(data) == nil {
			continue
		}
		fn := filepath.Join(root, r[2])
		if err := os.MkdirAll(filepath.Dir(fn), 0o755); err != nil {
			sim.Fail("%v", err)
		}
		if err := os.WriteFile(fn, data, 0o644); err != nil {
			sim.Fail("%v", err)
		}
	}
	cat.Close()
	st := copyDict(dirCorpus("old", [][2]string{{"gnosh-old", root}}))
	st.Set("left_out_as_carried", len(carried))
	return st
}

func refs(repo string) map[string]string {
	out := map[string]string{}
	for _, l := range py.SplitLines(sim.Git(repo, "for-each-ref", "--format=%(objectname) %(refname)", "refs/remotes/upstream", "refs/tags")) {
		sha, name, _ := strings.Cut(l, " ")
		out[name] = sha
	}
	return out
}

// since is what Charm has published since CRUSH_REPO was fetched. SINCE_REPO
// is a clone fetched later (it may borrow CRUSH_REPO's objects through
// objects/info/alternates). Every object its upstream branches and tags
// reach, and that no upstream ref of CRUSH_REPO reaches, is walked; a text
// blob the crush corpus does not already hold is written to blobs-since/
// and listed. A blob is shown as now:path@blob when a commit of upstream's
// main line after UPSTREAM brought it in (it would be in "crush" had the
// corpus been built today), else as nowhist:path@blob (another branch or a
// tag: it would be in "hist").
func since() any {
	sr := sim.Env("SINCE_REPO")
	if sr == "" {
		return py.NewDict()
	}
	have := sim.LoadCorpus().ExtBlobs
	then, newRefs := refs(sim.Env("CRUSH_REPO")), refs(sr)
	oldSet := map[string]bool{}
	for _, v := range then {
		oldSet[v] = true
	}
	oldRefs := sim.SortedKeys(oldSet)
	now := sim.Env("UPSTREAM_NOW")
	if now == "" {
		now = strings.TrimSpace(sim.Git(sr, "rev-parse", "refs/remotes/upstream/main"))
	}
	mainLine := map[string]bool{}
	for _, l := range py.SplitLines(sim.Git(sr, "rev-list", "--objects", sim.Env("UPSTREAM")+".."+now)) {
		if sha, _, ok := strings.Cut(l, " "); ok {
			mainLine[sha] = true
		}
	}
	cat := sim.NewCat(sr)
	c := sim.NewCorpus()
	var rows [][2]string
	seen := map[string]bool{}
	n, ngo := map[string]int{}, map[string]int{}
	nlines := 0
	args := append([]string{"rev-list", "--objects", "--remotes=upstream", "--tags", "--not"}, oldRefs...)
	walked := py.SplitLines(sim.Git(sr, args...))
	// main-line blobs first, so that a blob on both keeps the tier "now"
	for _, wantMain := range []bool{true, false} {
		for _, l := range walked {
			sha, path, ok := strings.Cut(l, " ")
			if !ok {
				continue
			}
			_, held := have[sha]
			if mainLine[sha] != wantMain || seen[sha] || held {
				continue
			}
			seen[sha] = true
			data := cat.Get(sha)
			var lines []string
			if data != nil {
				lines = sim.TextLines(data)
			}
			if lines == nil {
				continue
			}
			tier := "nowhist"
			if wantMain {
				tier = "now"
			}
			fn := blobName("blobs-since", sha, path)
			if err := os.WriteFile(fn, data, 0o644); err != nil {
				sim.Fail("%v", err)
			}
			disp := fmt.Sprintf("%s:%s@%s", tier, path, sha[:8])
			pid := int32(len(c.Paths))
			c.Paths = append(c.Paths, disp)
			nlines += c.Add(lines, pid, true)
			rows = append(rows, [2]string{fn, disp})
			n[tier]++
			if strings.HasSuffix(path, ".go") {
				ngo[tier]++
			}
		}
	}
	cat.Close()
	st := py.NewDict()
	st.Set("files", len(rows))
	st.Set("lines", nlines)
	st.Set("distinct_lines", len(c.CoreLines))
	st.Set("shingles", len(c.CoreSh))
	c.Stats = copyDict(st)
	if err := sim.WriteCorpus(sim.OutPath("corpus-since.gob"), c); err != nil {
		sim.Fail("%v", err)
	}
	w := sim.Create(sim.OutPath("lists", "since.tsv"))
	for _, r := range rows {
		w.Line(r[0], r[1])
	}
	w.Close()
	tiers := func(m map[string]int) *py.Dict {
		d := py.NewDict()
		d.Set("now", m["now"])
		d.Set("nowhist", m["nowhist"])
		return d
	}
	var added, moved, gone []string
	for r, sha := range newRefs {
		if old, ok := then[r]; !ok {
			added = append(added, r)
		} else if old != sha {
			moved = append(moved, r)
		}
	}
	for r := range then {
		if _, ok := newRefs[r]; !ok {
			gone = append(gone, r)
		}
	}
	sort.Strings(added)
	sort.Strings(moved)
	sort.Strings(gone)
	count := func(rng string) int {
		return sim.Int(strings.TrimSpace(sim.Git(sr, "rev-list", "--count", rng)))
	}
	st.Set("upstream_now", now)
	st.Set("text_blobs", tiers(n))
	st.Set("go_blobs", tiers(ngo))
	st.Set("refs_then", len(then))
	st.Set("refs_now", len(newRefs))
	st.Set("refs_new", nonNil(added))
	st.Set("refs_moved", nonNil(moved))
	st.Set("refs_gone", nonNil(gone))
	st.Set("main_commits_since", count(sim.Env("UPSTREAM")+".."+now))
	st.Set("main_commits_after_fork_point", count(sim.Env("FORK_POINT")+".."+now))
	fmt.Printf("corpus since: %s\n", py.Repr(st))
	return st
}

func targets() any {
	var rows [][5]string
	// the new tree
	tree := sim.Env("NEW_TREE")
	for _, f := range sim.NewTreeFiles(tree) {
		p := filepath.Join(tree, f.Rel)
		kind := f.Kind
		if sim.ReadText(p) == nil {
			kind = "binary"
		}
		rows = append(rows, [5]string{"new-tree", f.Group, kind, p, f.Rel})
	}
	// the control set
	for _, c := range sim.ControlDirs() {
		for _, p := range sim.WalkFiles(c.Dir, ".go") {
			rows = append(rows, [5]string{c.Name, "control", "code", p, sim.Rel(c.Dir, p)})
		}
	}
	// calibration: files known to be Crush's, from the earlier gnosh's tree
	if oldMain := sim.Env("OLD_MAIN"); oldMain != "" {
		repo := sim.Env("CRUSH_REPO")
		st := map[string]string{}
		for _, l := range py.SplitLines(sim.Git(repo, "diff", "--no-renames", "--name-status", sim.Env("FORK_POINT"), oldMain)) {
			s, p, _ := strings.Cut(l, "\t")
			st[p] = s
		}
		verdicts := map[string]string{}
		if inv := sim.Env("INVENTORY"); inv != "" {
			fn := filepath.Join(inv, "classified.json")
			if data, err := os.ReadFile(fn); err == nil {
				var cl map[string]map[string]any
				if err := json.Unmarshal([]byte(py.Decode(data)), &cl); err != nil {
					sim.Fail("%s: %v", fn, err)
				}
				for p, r := range cl {
					v, _ := r["verdict"].(string)
					if truthy(r["sub"]) {
						v += "-short"
					}
					verdicts[p] = v
				}
			}
		}
		cat := sim.NewCat(repo)
		for _, r := range sim.LsTree(sim.Git(repo, "ls-tree", "-r", oldMain)) {
			path := r[2]
			if r[0] != "blob" || !strings.HasSuffix(path, ".go") {
				continue
			}
			var label string
			switch s := st[path]; {
			case s == "":
				label = "cal:crush-unchanged"
			case s == "M":
				label = "cal:crush-modified"
			case verdicts[path] == "REWRITE":
				label = "cal:old-rewrite"
			case verdicts[path] == "REWRITE-short":
				label = "cal:old-shortblock"
			default:
				continue
			}
			data := cat.Get(r[1])
			if data == nil {
				continue
			}
			fn := sim.OutPath("cal", strings.SplitN(label, ":", 2)[1], path)
			if err := os.WriteFile(fn, data, 0o644); err != nil {
				sim.Fail("%v", err)
			}
			rows = append(rows, [5]string{label, "calibration", "code", fn, path})
		}
		cat.Close()
	}
	w := sim.Create(sim.OutPath("lists", "targets.tsv"))
	counts := map[[2]string]int{}
	for _, r := range rows {
		w.Line(r[:]...)
		counts[[2]string{r[0], r[1]}]++
	}
	w.Close()
	keys := make([][2]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][0] != keys[j][0] {
			return keys[i][0] < keys[j][0]
		}
		return keys[i][1] < keys[j][1]
	})
	out := py.NewDict()
	for _, k := range keys {
		fmt.Printf("  %-24s %-14s %d\n", k[0], k[1], counts[k])
	}
	// The dict is returned in the order its entries were first counted, as
	// a Counter keeps them; written with sorted keys, the order is lost.
	for _, r := range rows {
		k := [2]string{r[0], r[1]}
		out.Set(k[0]+"/"+k[1], counts[k])
	}
	return out
}

// truthy is Python's bool() of a value read from JSON.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

func ref() any {
	n := 0
	w := sim.Create(sim.OutPath("lists", "ref.tsv"))
	for _, d := range sim.GenericDirs() {
		for _, p := range sim.WalkFiles(d, ".go") {
			w.Line(p, "ref:"+sim.Rel(filepath.Dir(d), p))
			n++
		}
	}
	for _, c := range sim.ControlDirs() {
		for _, p := range sim.WalkFiles(c.Dir, ".go") {
			w.Line(p, c.Name+"/"+sim.Rel(c.Dir, p))
			n++
		}
	}
	w.Close()
	fmt.Println("reference Go files:", n)
	out := py.NewDict()
	out.Set("files", n)
	return out
}

// need prints the modules (path@version) that are in neither module cache:
// the Charm libraries and the control programs. run.sh downloads them.
func need() {
	for _, m := range sim.CharmLibs {
		if sim.ModDir(m) == "" {
			fmt.Println(m)
		}
	}
	for _, c := range sim.Controls() {
		if c.Module != "" && sim.ModDir(c.Module, sim.Env("CTLCACHE"), sim.Env("MODCACHE")) == "" {
			fmt.Println(c.Module)
		}
	}
	for _, m := range sim.NameControls {
		if sim.ModDir(m, sim.Env("CTLCACHE"), sim.Env("MODCACHE")) == "" {
			fmt.Println(m)
		}
	}
}
