// Command linescan makes the line measures, for every file in
// lists/targets.tsv, against each corpus.
//
// The measures are the earlier inventory's, computed by its own scan
// (sim.ScanLines, a port of its taintscan.py), so that its thresholds carry
// over:
//
//	sigd        the file's distinct significant lines (25 characters or more
//	            and 12 letters or digits after whitespace is normalised and
//	            the brand names are folded, not an import-path line, and not
//	            a line that Go's own source, golang.org/x, gno, testify,
//	            cobra or pflag also has)
//	share       how many of those also stand in the corpus, as a percentage
//	run         the longest run of 4 or more consecutive content lines (12
//	            characters or more) that stand consecutively, in the same
//	            order, in one corpus file, counted when the run holds at
//	            least 2 significant lines
//	run_lines   lines in such runs, in all
//	lrun        the longest run of 4 or more consecutive lines that each
//	            stand somewhere in the corpus (any file), with at least one
//	            of them significant
//
// and, added because the "significant" filter leaves nothing of a file of
// Go's standard library (every line of it is in the generic reference), the
// same without that filter:
//
//	rawd          distinct lines of 25 characters or more and 12 letters or
//	              digits that are not import-path lines
//	rawshare      how many of those stand in the corpus, as a percentage
//	rawrun        the longest run of consecutive content lines standing
//	              consecutively in one corpus file, whether or not its lines
//	              are significant, counted when at least 4 of its lines are
//	              not imports or a package clause
//	rawrun_lines  lines in such runs, in all
//
//	linescan scan [corpus ...]   -> WORK/lines.tsv (all corpora by default)
//	linescan show PATH CORPUS    the runs of one file of the new tree, with
//	                             both sides' line numbers
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

var cols = []string{"lines", "content", "sig", "sigd", "sigd_match", "share", "run", "run_n", "run_lines", "run_pct",
	"lrun", "lrun_lines", "rawd", "rawd_match", "rawshare", "rawrun", "rawrun_lines", "best_src_n", "best_src", "top"}

var all = []string{"core", "ext", "libs", "since", "old", "deps"}

func main() {
	cmd := "scan"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "scan":
		names := os.Args[2:]
		if len(names) == 0 {
			names = all
		}
		scan(names)
	case "show":
		if len(os.Args) < 4 {
			sim.Fail("usage: linescan show PATH CORPUS")
		}
		show(os.Args[2], os.Args[3])
	}
}

// measure is the columns of one file against one corpus, as str() writes
// them.
func measure(lines []string, c *sim.Corpus, tier string) map[string]string {
	r := sim.ScanLines(lines, c, false)
	w := sim.Raw(lines, c, tier)
	t := r.Tier[tier]
	itoa := strconv.Itoa
	return map[string]string{
		"lines": itoa(r.Lines), "content": itoa(r.Content), "sig": itoa(r.Sig), "sigd": itoa(r.Sigd),
		"sigd_match": itoa(t.SigdMatch), "share": py.Float(t.SigdPct),
		"run": itoa(t.SrunLongest), "run_n": itoa(t.SrunN), "run_lines": itoa(t.SrunLines), "run_pct": py.Float(t.SrunPct),
		"lrun": itoa(t.LrunLongest), "lrun_lines": itoa(t.LrunLines),
		"best_src_n": itoa(r.BestSrcN), "best_src": r.BestSrc, "top": t.Top,
		"rawd": itoa(w.Rawd), "rawd_match": itoa(w.RawdMatch), "rawshare": py.Float(w.RawShare),
		"rawrun": itoa(w.RawRun), "rawrun_lines": itoa(w.RawRunLines),
	}
}

func targets() [][]string {
	var rows [][]string
	for _, p := range sim.ReadList(sim.Work("lists", "targets.tsv")) {
		if len(p) == 5 && p[2] != "binary" {
			rows = append(rows, p)
		}
	}
	return rows
}

func scan(names []string) {
	t0 := time.Now()
	rows := targets()
	texts := map[string][]string{}
	for _, r := range rows {
		if _, ok := texts[r[3]]; ok {
			continue
		}
		if lines := sim.ReadText(r[3]); lines != nil {
			texts[r[3]] = lines
		}
	}
	fn := sim.Work("lines.tsv")
	var keep []string
	if sim.Exists(fn) && strings.Join(names, " ") != strings.Join(all, " ") {
		// keep the rows of the corpora not being scanned again
		for _, l := range sim.MustLines(fn) {
			f := strings.Split(l, "\t")
			scanned := false
			if len(f) > 5 {
				for _, n := range names {
					if f[5] == n {
						scanned = true
					}
				}
			}
			if !scanned && !strings.HasPrefix(l, "set\t") {
				keep = append(keep, l)
			}
		}
	}
	out := sim.Create(fn)
	defer out.Close()
	out.Line(append([]string{"set", "group", "kind", "path", "bytes", "corpus"}, cols...)...)
	for _, l := range keep {
		out.WriteString(l + "\n")
	}
	for _, name := range names {
		if name != "core" && name != "ext" && !sim.Exists(sim.Work("corpus-"+name+".gob")) {
			fmt.Printf("no corpus %s here: left out\n", name)
			continue
		}
		c, tier := sim.Load(name)
		for _, r := range rows {
			s, path, shown := r[0], r[3], r[4]
			lines, ok := texts[path]
			if !ok {
				continue
			}
			if (name == "old" || name == "deps") && s != "new-tree" {
				continue // the calibration sets are the earlier tree, and a control may be a dependency
			}
			m := measure(lines, c, tier)
			f := []string{s, r[1], r[2], shown, strconv.FormatInt(sim.Size(path), 10), name}
			for _, col := range cols {
				f = append(f, m[col])
			}
			out.Line(f...)
		}
		fmt.Printf("scanned against %s, %.0fs\n", name, time.Since(t0).Seconds())
	}
}

// show prints where a file of the new tree and a corpus share runs: line
// numbers on both sides, and the new tree's own lines. The corpus's lines
// are not printed; peek shows both sides on the terminal.
func show(path, name string) {
	c, tier := sim.Load(name)
	lines := sim.ReadText(filepath.Join(sim.Env("NEW_TREE"), path))
	r := sim.ScanLines(lines, c, true)
	fmt.Println(path, "against", name)
	m := measure(lines, c, tier)
	d := py.NewDict()
	// measure()'s own order: the scan's columns, then the raw ones.
	for _, col := range []string{"lines", "content", "sig", "sigd", "sigd_match", "share", "run", "run_n", "run_lines", "run_pct",
		"lrun", "lrun_lines", "best_src_n", "best_src", "top", "rawd", "rawd_match", "rawshare", "rawrun", "rawrun_lines"} {
		v := m[col]
		switch col {
		case "share", "run_pct", "rawshare":
			f, _ := strconv.ParseFloat(v, 64)
			d.Set(col, f)
		case "best_src", "top":
			d.Set(col, v)
		default:
			n, _ := strconv.Atoi(v)
			d.Set(col, n)
		}
	}
	fmt.Println(py.Repr(d))
	t := r.Tier[tier]
	for _, s := range t.SR {
		fmt.Printf("--- counted run, lines %d-%d (%d content lines, %d significant) <- %s\n", s.First, s.Last, s.N, s.W, s.Src)
	}
	for _, run := range sim.Raw(lines, c, tier).Runs {
		fmt.Printf("--- raw run, lines %d-%d (%d content lines) <- %s\n", run.First, run.Last, run.N, run.Src)
	}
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
	fmt.Printf("--- significant lines that stand in the corpus, outside counted runs: %d\n", len(rest))
	for k, i := range rest {
		if k == 80 {
			break
		}
		line := []rune(lines[i-1])
		if len(line) > 150 {
			line = line[:150]
		}
		fmt.Printf("   %5d| %s\n", i, string(line))
	}
}
