// Command taintscan is the earlier inventory's own command line for its line
// scan: how much of a file also exists in Charm's Crush code. The scan
// itself is in the package sim (taint.go), which the audit's programs use;
// this keeps the inventory's commands beside it. Its corpus is the audit's
// main one, WORK/corpus.gob, built when it is not there; the repository is
// CRUSH_REPO, the fork point FORK_POINT, upstream UPSTREAM and the earlier
// gnosh OLD_MAIN.
//
//	taintscan build                       build the corpus and print its counts
//	taintscan added --out FILE            every file OLD_MAIN added to the fork
//	                                      point, measured
//	taintscan tree --out FILE             every file of OLD_MAIN, as added,
//	                                      modified or unchanged
//	taintscan fs --root DIR [--label L] --out FILE [--limit N]
//	                                      the .go files under DIR, appended to
//	                                      FILE
//	taintscan show --path P [--rev R] [--tier T]
//	                                      the runs of one file at a commit,
//	                                      printed with its lines
//
// show prints the lines of the file it is given, which may be Crush's: it is
// for the terminal of a machine that may hold Crush's source.
package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

func main() {
	if len(os.Args) < 2 {
		sim.Fail("usage: taintscan build|added|tree|fs|show [flags]")
	}
	cmd := os.Args[1]
	fs := flag.NewFlagSet("taintscan", flag.ExitOnError)
	outFn := fs.String("out", "", "output file")
	root := fs.String("root", "", "folder to scan (fs)")
	label := fs.String("label", "", "the set's label (fs)")
	path := fs.String("path", "", "file to show (show)")
	tier := fs.String("tier", "ext", "tier to show (show)")
	rev := fs.String("rev", "", "commit (show; OLD_MAIN by default)")
	limit := fs.Int("limit", 0, "most files to scan (fs)")
	if err := fs.Parse(os.Args[2:]); err != nil {
		os.Exit(2)
	}
	if *rev == "" {
		*rev = sim.Env("OLD_MAIN")
	}
	c := sim.LoadCorpus()
	if cmd == "build" {
		fmt.Println(py.Repr(c.Stats))
		return
	}
	header := strings.Join(append([]string{"set", "path", "bytes", "kind", "exact_blob"}, sim.Cols...), "\t")
	repo, base, main := sim.Env("CRUSH_REPO"), sim.Env("FORK_POINT"), sim.Env("OLD_MAIN")
	switch cmd {
	case "added":
		added := py.SplitLines(sim.Git(repo, "diff", "--no-renames", "--diff-filter=A", "--name-only", base, main))
		w := sim.Create(*outFn)
		w.WriteString(header + "\n")
		scanGitPaths(c, repo, main, added, "added", w)
		w.Close()
	case "tree":
		st := map[string]string{}
		for _, l := range py.SplitLines(sim.Git(repo, "diff", "--no-renames", "--name-status", base, main)) {
			s, p, _ := strings.Cut(l, "\t")
			st[p] = map[string]string{"A": "added", "M": "modified", "D": "deleted"}[s]
		}
		all := py.SplitLines(sim.Git(repo, "ls-tree", "-r", "--name-only", main))
		w := sim.Create(*outFn)
		w.WriteString(header + "\n")
		for _, lab := range []string{"added", "modified", "unchanged"} {
			var paths []string
			for _, p := range all {
				s, ok := st[p]
				if !ok {
					s = "unchanged"
				}
				if s == lab {
					paths = append(paths, p)
				}
			}
			scanGitPaths(c, repo, main, paths, lab, w)
		}
		w.Close()
	case "fs":
		w := sim.Append(*outFn)
		scanFS(c, *root, *label, w, *limit)
		w.Close()
	case "show":
		show(c, repo, *rev, *path, *tier)
	default:
		sim.Fail("taintscan: no command %s", cmd)
	}
}

func scanGitPaths(c *sim.Corpus, repo, rev string, paths []string, label string, w *sim.Writer) {
	cat := sim.NewCat(repo)
	type entry struct{ sha, size string }
	tree := map[string]entry{}
	for _, l := range py.SplitLines(sim.Git(repo, "ls-tree", "-r", "-l", rev)) {
		meta, path, _ := strings.Cut(l, "\t")
		f := py.Fields(meta)
		if len(f) < 4 {
			continue
		}
		tree[path] = entry{f[2], f[3]}
	}
	for _, p := range paths {
		e, ok := tree[p]
		if !ok {
			continue
		}
		exact := ""
		if _, ok := c.CoreBlobs[e.sha]; ok {
			exact = "core"
		} else if _, ok := c.ExtBlobs[e.sha]; ok {
			exact = "ext"
		}
		lines := sim.TextLines(cat.Get(e.sha))
		kind := "text"
		if lines == nil {
			kind = "binary"
		}
		row := []string{label, p, e.size, kind, exact}
		if lines == nil {
			row = append(row, make([]string, len(sim.Cols))...)
		} else {
			r := sim.ScanLines(lines, c, false)
			for _, col := range sim.Cols {
				row = append(row, r.Col(col))
			}
		}
		w.Line(row...)
	}
	cat.Close()
}

func scanFS(c *sim.Corpus, root, label string, w *sim.Writer, limit int) {
	k := 0
	for _, p := range sim.WalkFiles(root, ".go") {
		data, err := os.ReadFile(p)
		if err != nil {
			sim.Fail("%v", err)
		}
		lines := sim.TextLines(data)
		if lines == nil {
			continue
		}
		r := sim.ScanLines(lines, c, false)
		row := []string{label, sim.Rel(root, p), fmt.Sprint(len(data)), "text", ""}
		for _, col := range sim.Cols {
			row = append(row, r.Col(col))
		}
		w.Line(row...)
		k++
		if limit > 0 && k >= limit {
			return
		}
	}
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

func show(c *sim.Corpus, repo, rev, path, tier string) {
	const maxrun = 400
	cat := sim.NewCat(repo)
	lines := sim.TextLines(cat.Get(rev + ":" + path))
	cat.Close()
	r := sim.ScanLines(lines, c, true)
	fmt.Println(path)
	d := py.NewDict()
	for _, col := range sim.Cols {
		v := r.Col(col)
		switch {
		case col == "best_src" || strings.HasSuffix(col, "_top"):
			d.Set(col, v)
		case strings.HasSuffix(col, "_pct"):
			f, _ := strconv.ParseFloat(v, 64)
			d.Set(col, f)
		default:
			n, _ := strconv.Atoi(v)
			d.Set(col, n)
		}
	}
	fmt.Println(py.Repr(d))
	t := r.Tier[tier]
	for _, s := range t.SR {
		fmt.Printf("--- shingle run lines %d-%d (%d content lines, %d significant) <- %s\n", s.First, s.Last, s.N, s.W, s.Src)
		for i := s.First; i <= min(s.Last, s.First+maxrun); i++ {
			fmt.Printf("   %5d| %s\n", i, cut(lines[i-1], 160))
		}
	}
	var lr []any
	for _, x := range t.LR {
		lr = append(lr, py.Tuple{x[0], x[1], x[2]})
	}
	if lr == nil {
		lr = []any{}
	}
	fmt.Println("--- literal runs:", py.Repr(lr))
	covered := map[int]bool{}
	for _, s := range t.SR {
		for i := s.First; i <= s.Last; i++ {
			covered[i] = true
		}
	}
	var rest []int
	for _, i := range t.SigLines {
		if !covered[i] {
			rest = append(rest, i)
		}
	}
	fmt.Printf("--- significant single-line matches outside shingle runs: %d\n", len(rest))
	for k, i := range rest {
		if k == 60 {
			break
		}
		fmt.Printf("   %5d| %s\n", i, cut(lines[i-1], 160))
	}
}
