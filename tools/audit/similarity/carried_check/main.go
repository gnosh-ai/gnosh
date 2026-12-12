// Command carried_check checks the carried files again from the outside.
//
// For every row of CARRIED.md's tables (the table of files, the tools, the
// bench):
//
//	bytes     the file in the new tree against the earlier gnosh's file at
//	          the row's old path (git blob at OLD_MAIN): identical, or how
//	          many lines differ; and whether that blob's SHA-256 is the one
//	          the row records for the staged original.
//	numbers   the row's "line share" and "longest run" against the same two
//	          measures taken again (the inventory's own line scan, its "ext"
//	          tier): (a) of the earlier gnosh's blob against the inventory's
//	          own corpus, which must give the row's numbers exactly; (b) of
//	          the file as it stands in the new tree against that same corpus;
//	          and (c) of the file as it stands against this audit's corpus,
//	          which was built against a later commit of upstream.
//
// The inventory's corpus is its corpus.pkl, beside INVENTORY, read as the
// pickle it is. This audit's is WORK/corpus.gob.
//
// It also runs the tree's own check, tools/audit/carried check, when the
// tree has it in Go; a tree from before that port has it as a Python
// script, which this audit does not run.
//
// Output: WORK/carried.tsv, and a summary on standard output and in
// WORK/carried.txt.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/difflib"
	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

type measured struct {
	share float64
	run   int
}

type row struct {
	path, kind, state string
	shaOK             bool
	share             *float64
	run               *int
	m                 [3]*measured // inv_old, inv_new, now_new
}

func main() {
	var out []string
	say := func(s string) {
		out = append(out, s)
		fmt.Println(s)
	}
	table := sim.CarriedTable("")
	var inv *sim.Corpus
	if dir := sim.Env("INVENTORY"); dir != "" {
		fn := filepath.Join(filepath.Dir(strings.TrimRight(dir, "/")), "corpus.pkl")
		if sim.Exists(fn) {
			c, err := sim.ReadPickledCorpus(fn)
			if err != nil {
				sim.Fail("%s: %v", fn, err)
			}
			inv = c
		}
	}
	now, err := sim.ReadCorpus(sim.Work("corpus.gob"))
	if err != nil {
		sim.Fail("%v", err)
	}
	if inv == nil {
		say("the inventory's corpus is not at hand: the numbers are taken against this audit's corpus only")
	}
	cat := sim.NewCat(sim.Env("CRUSH_REPO"))
	oldMain := sim.Env("OLD_MAIN")
	tree := sim.Env("NEW_TREE")
	var rows []row
	for _, path := range sim.SortedKeys(table) {
		r := table[path]
		var mine, old []byte
		if data, err := os.ReadFile(filepath.Join(tree, path)); err == nil {
			mine = data
		}
		if oldMain != "" {
			old = cat.Get(oldMain + ":" + r.Old)
		}
		var state string
		switch {
		case r.Kind == "bench: not brought" || r.Kind == "bench: brought, then rewritten in Go":
			if mine == nil {
				state = "not in the tree, as the table says"
			} else {
				state = "IN THE TREE, though the table says it was not brought"
			}
		case mine == nil:
			state = "MISSING from the new tree"
		case old == nil:
			state = "no such file in the earlier gnosh"
		case bytes.Equal(mine, old):
			state = "identical"
		default:
			a, b := bytes.Split(old, []byte("\n")), bytes.Split(mine, []byte("\n"))
			if len(a) == len(b) {
				n := 0
				for i := range a {
					if !bytes.Equal(a[i], b[i]) {
						n++
					}
				}
				state = fmt.Sprintf("%d of %d lines differ", n, len(a))
			} else {
				as, bs := make([]string, len(a)), make([]string, len(b))
				for i := range a {
					as[i] = string(a[i])
				}
				for i := range b {
					bs[i] = string(b[i])
				}
				kept := 0
				for _, m := range difflib.New(nil, as, bs, false).MatchingBlocks() {
					kept += m.Size
				}
				state = fmt.Sprintf("%d of %d lines kept in order", kept, len(a))
			}
		}
		shaOK := false
		if old != nil {
			sum := sha256.Sum256(old)
			shaOK = hex.EncodeToString(sum[:]) == r.SHA
		}
		var linesOld, linesNew []string
		if old != nil {
			linesOld = sim.TextLines(old)
		}
		if mine != nil {
			linesNew = sim.TextLines(mine)
		}
		var m [3]*measured
		for i, x := range []struct {
			c     *sim.Corpus
			lines []string
		}{{inv, linesOld}, {inv, linesNew}, {now, linesNew}} {
			if x.c != nil && x.lines != nil {
				s := sim.ScanLines(x.lines, x.c, false)
				m[i] = &measured{s.Tier["ext"].SigdPct, s.Tier["ext"].SrunLongest}
			}
		}
		rows = append(rows, row{path, r.Kind, state, shaOK, r.Share, r.Run, m})
	}
	cat.Close()

	cell := func(v *measured, i int) string {
		if v == nil {
			return ""
		}
		if i == 0 {
			return py.Float(v.share)
		}
		return fmt.Sprint(v.run)
	}
	w := sim.Create(sim.Work("carried.tsv"))
	w.Line("path", "kind", "against_earlier_gnosh", "sha256_as_recorded", "table_share", "share_original_inventory_corpus", "share_now_inventory_corpus", "share_now_this_corpus",
		"table_run", "run_original_inventory_corpus", "run_now_inventory_corpus", "run_now_this_corpus")
	for _, r := range rows {
		yes := "NO"
		if r.shaOK {
			yes = "yes"
		}
		share, run := "", ""
		if r.share != nil {
			share = py.Float(*r.share)
		}
		if r.run != nil {
			run = fmt.Sprint(*r.run)
		}
		w.Line(r.path, r.kind, r.state, yes, share, cell(r.m[0], 0), cell(r.m[1], 0), cell(r.m[2], 0), run, cell(r.m[0], 1), cell(r.m[1], 1), cell(r.m[2], 1))
	}
	w.Close()

	say(fmt.Sprintf("rows in CARRIED.md's tables: %d", len(rows)))
	sortOf := func(s string) string {
		if strings.HasSuffix(s, "lines differ") {
			if strings.HasPrefix(s, "1 of") {
				return "one line differs"
			}
			return "a few lines differ, none added or removed"
		}
		if strings.HasSuffix(s, "kept in order") {
			return "lines added or removed"
		}
		return s
	}
	by := map[[2]string]int{}
	for _, r := range rows {
		by[[2]string{r.kind, sortOf(r.state)}]++
	}
	keys := make([][2]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][0] != keys[j][0] {
			return keys[i][0] < keys[j][0]
		}
		return keys[i][1] < keys[j][1]
	})
	for _, k := range keys {
		say(fmt.Sprintf("  %-28s %-44s %d", k[0], k[1], by[k]))
	}
	for _, r := range rows {
		if strings.HasSuffix(r.state, "lines differ") && !strings.HasPrefix(r.state, "1 of") {
			say(fmt.Sprintf("    %s [%s]: %s", r.path, r.kind, r.state))
		}
	}
	nsha := 0
	for _, r := range rows {
		if r.shaOK {
			nsha++
		}
	}
	say(fmt.Sprintf("SHA-256 of the earlier gnosh's file equals the one recorded: %d of %d", nsha, len(rows)))
	var text []row
	for _, r := range rows {
		if r.share != nil {
			text = append(text, r)
		}
	}
	for idx, label := range []string{"the earlier gnosh's file against the inventory's corpus", "the file as it stands against the inventory's corpus", "the file as it stands against this audit's corpus"} {
		var have []row
		for _, r := range text {
			if r.m[idx] != nil {
				have = append(have, r)
			}
		}
		if len(have) == 0 {
			continue
		}
		sameShare, sameRun := 0, 0
		for _, r := range have {
			if math.Abs(r.m[idx].share-*r.share) < 0.05 {
				sameShare++
			}
			if r.m[idx].run == *r.run {
				sameRun++
			}
		}
		say(fmt.Sprintf("%s: line share equals the table's in %d of %d rows, longest run in %d of %d", label, sameShare, len(have), sameRun, len(have)))
		for _, r := range have {
			if math.Abs(r.m[idx].share-*r.share) >= 0.05 || r.m[idx].run != *r.run {
				say(fmt.Sprintf("    differs: %s [%s]: table %s%% / %d, measured %s%% / %d", r.path, r.kind, py.Fixed(*r.share, 1), *r.run, py.Fixed(r.m[idx].share, 1), r.m[idx].run))
			}
		}
	}
	say(fmt.Sprintf("rows with no numbers in the table (binary test data): %d", len(rows)-len(text)))
	if s := treeCheck(tree); s != "" {
		say(s)
	}
	if err := os.WriteFile(sim.Work("carried.txt"), []byte(strings.Join(out, "\n")+"\n"), 0o644); err != nil {
		sim.Fail("%v", err)
	}
}

// treeCheck runs the tree's own check of its carried files, and says how it
// went in one line: its exit status and the last three lines it printed
// (its standard output, then its errors). A tree with no such check gets no
// line.
func treeCheck(tree string) string {
	if sim.IsDir(filepath.Join(tree, "tools/audit/carried")) {
		cmd := exec.Command("go", "run", "./tools/audit/carried", "check")
		cmd.Dir = tree
		cmd.Env = append(os.Environ(), "GOFLAGS=-mod=readonly", "GOPROXY=off", "GOTOOLCHAIN=local")
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		code := 0
		if err := cmd.Run(); err != nil {
			code = -1
			if e, ok := err.(*exec.ExitError); ok {
				code = e.ExitCode()
			}
		}
		lines := py.SplitLines(strings.TrimSpace(stdout.String() + stderr.String()))
		if len(lines) > 3 {
			lines = lines[len(lines)-3:]
		}
		return fmt.Sprintf("tools/audit/carried check: exit %d: %s", code, strings.Join(lines, " | "))
	}
	if sim.Exists(filepath.Join(tree, "tools/audit/carried.py")) {
		return "tools/audit/carried.py check: not run: the tree's check is a Python script, from before it was ported to Go, and this audit runs no Python"
	}
	return ""
}
