// Peek shows both sides of a match on the terminal, for the hand review.
//
// It prints the new tree's lines and the corpus file's lines side by side,
// to the terminal only. Nothing it prints belongs in a file of the public
// repository: one side is Charm's code.
//
//	peek pair NEWPATH A-B SOURCE C-D     the new tree's NEWPATH lines A-B and
//	                                     the corpus file SOURCE lines C-D
//	                                     (SOURCE as the scans show it, e.g.
//	                                     base:internal/x/y.go)
//	peek tok CORPUS FORM WHAT N [SKIP]   the N files of new code with the
//	                                     longest runs in tok-matches.tsv
//	                                     (FORM exact|abstract, WHAT
//	                                     run|varied), each with both sides
//	peek lines NEWPATH CORPUS            the line runs of one file, both sides
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

var srcs map[string]string

// sources maps a corpus file's name, as the lists show it and as the line
// scan names it (without the blob), to its path on disk.
func sources() map[string]string {
	if srcs != nil {
		return srcs
	}
	srcs = map[string]string{}
	set := func(k, v string) {
		if _, ok := srcs[k]; !ok {
			srcs[k] = v
		}
	}
	for _, fn := range []string{"crush-ext.tsv", "libs.tsv", "since.tsv", "old.tsv", "deps.tsv"} {
		p := sim.Work("lists", fn)
		if !sim.Exists(p) {
			continue
		}
		for _, l := range sim.MustLines(p) {
			a, b, ok := strings.Cut(l, "\t")
			if !ok || strings.Contains(b, "\t") {
				sim.Fail("peek: %s: not two fields: %q", fn, l)
			}
			set(b, a)
			set(sim.RSplitAt(b, "@"), a)
		}
	}
	return srcs
}

func rng(s string) (int, int) {
	ab := strings.Split(s, "-")
	if len(ab) != 2 {
		sim.Fail("peek: not a range of lines: %q", s)
	}
	a, err1 := strconv.Atoi(ab[0])
	b, err2 := strconv.Atoi(ab[1])
	if err1 != nil || err2 != nil {
		sim.Fail("peek: not a range of lines: %q", s)
	}
	return a, b
}

// head is s[:n] counted in characters.
func head(s string, n int) string {
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

func cut(lines []string, a, b, width int) []string {
	const pad, limit = 2, 40
	a = max(1, a-pad)
	b = min(len(lines), b+pad)
	var out []string
	for i := a; i <= b; i++ {
		out = append(out, fmt.Sprintf("%5d| %s", i, head(strings.ReplaceAll(lines[i-1], "\t", "  "), width)))
	}
	if len(out) > limit {
		short := append([]string(nil), out[:limit/2]...)
		short = append(short, "  ...")
		out = append(short, out[len(out)-limit/2:]...)
	}
	return out
}

func readOr(path string, alt []string) []string {
	if path == "" {
		return alt
	}
	if l := sim.ReadText(path); len(l) > 0 {
		return l
	}
	return alt
}

func pair(newpath, nr, source, sr string) {
	const width = 88
	mine := readOr(filepath.Join(sim.Env("NEW_TREE"), newpath), nil)
	theirs := readOr(sources()[source], []string{"(source not found: " + source + ")"})
	a, b := rng(nr)
	left := cut(mine, a, b, width)
	c, d := rng(sr)
	right := cut(theirs, c, d, width)
	fmt.Println(strings.Repeat("-", 8), "NEW", newpath, nr, "|", source, sr)
	for i := 0; i < max(len(left), len(right)); i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		fmt.Printf("%-*s || %s\n", width+7, l, r)
	}
}

func groupOf() map[string]string {
	g := map[string]string{}
	for _, l := range sim.MustLines(sim.Work("lists", "targets.tsv")) {
		p := strings.Split(l, "\t")
		if p[0] == "new-tree" {
			g[p[4]] = p[1]
		}
	}
	return g
}

func tok(corpus, form, what string, n, skip int) {
	g := groupOf()
	best := map[string]sim.Row{}
	var order []string
	for _, r := range sim.ReadTable(sim.Work("tok-matches.tsv")) {
		if r["set"] != "new-tree" || g[r["path"]] != "new" || r["corpus"] != corpus || r["form"] != form || r["what"] != what {
			continue
		}
		b, ok := best[r["path"]]
		if !ok {
			order = append(order, r["path"])
		}
		if !ok || sim.Int(r["tokens"]) > sim.Int(b["tokens"]) {
			best[r["path"]] = r
		}
	}
	var top []sim.Row
	for _, p := range order {
		top = append(top, best[p])
	}
	sort.SliceStable(top, func(i, j int) bool { return sim.Int(top[i]["tokens"]) > sim.Int(top[j]["tokens"]) })
	lo, hi := min(skip, len(top)), min(skip+n, len(top))
	if lo < 0 || hi < lo {
		lo, hi = 0, 0
	}
	for _, r := range top[lo:hi] {
		fmt.Printf("\n==== %s tokens (%s distinct windows), %s %s vs %s, found in %s corpus files\n",
			r["tokens"], r["distinct_windows"], form, what, corpus, r["sources"])
		pair(r["path"], r["target_lines"], r["source"], r["source_lines"])
	}
}

func lines(newpath, corpus string) {
	c, tier := sim.Load(corpus)
	mine := sim.ReadText(filepath.Join(sim.Env("NEW_TREE"), newpath))
	if mine == nil {
		sim.Fail("peek: no text at %s", newpath)
	}
	det := sim.ScanLines(mine, c, true)
	runs := sim.Raw(mine, c, tier).Runs
	for _, run := range runs {
		theirs := readOr(sources()[run.Src], nil)
		// find the run's first four content lines in the source
		var want []string
		for _, l := range mine[run.First-1 : run.Last] {
			if n := sim.Norm(l); py.Len(n) >= sim.MinContent {
				want = append(want, n)
			}
		}
		if len(want) > sim.K {
			want = want[:sim.K]
		}
		nl, nos := sim.NormLines(theirs)
		type cl struct {
			x  string
			no int
		}
		var content []cl
		for i, x := range nl {
			if py.Len(x) >= sim.MinContent {
				content = append(content, cl{x, nos[i]})
			}
		}
		at := 0
		for i := 0; i+len(want) <= len(content); i++ {
			same := true
			for j, w := range want {
				if content[i+j].x != w {
					same = false
					break
				}
			}
			if same {
				at = content[i].no
				break
			}
		}
		if at == 0 {
			at = 1
		}
		fmt.Printf("\n==== line run of %d content lines\n", run.N)
		pair(newpath, fmt.Sprintf("%d-%d", run.First, run.Last), run.Src, fmt.Sprintf("%d-%d", at, at+(run.Last-run.First)))
	}
	fmt.Println("significant single lines that stand in the corpus:")
	for _, i := range det.Tier[tier].SigLines {
		fmt.Printf("   %5d| %s\n", i, head(mine[i-1], 150))
	}
}

func main() {
	if len(os.Args) < 2 {
		sim.Fail("usage: peek pair NEWPATH A-B SOURCE C-D | peek tok CORPUS FORM WHAT N [SKIP] | peek lines NEWPATH CORPUS")
	}
	args := os.Args[2:]
	need := func(n int) {
		if len(args) < n {
			sim.Fail("peek %s: %d arguments needed", os.Args[1], n)
		}
	}
	switch os.Args[1] {
	case "pair":
		need(4)
		pair(args[0], args[1], args[2], args[3])
	case "tok":
		need(4)
		n, err := strconv.Atoi(args[3])
		if err != nil {
			sim.Fail("peek tok: N is a number: %q", args[3])
		}
		skip := 0
		if len(args) > 4 {
			if skip, err = strconv.Atoi(args[4]); err != nil {
				sim.Fail("peek tok: SKIP is a number: %q", args[4])
			}
		}
		tok(args[0], args[1], args[2], n, skip)
	case "lines":
		need(2)
		lines(args[0], args[1])
	}
}
