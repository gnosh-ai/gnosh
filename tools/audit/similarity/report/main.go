// Report puts the scans' outputs together.
//
// It reads WORK/lines.tsv (linescan), WORK/tok.tsv (tokscan) and
// WORK/text.tsv (textscan) and writes
//
//	WORK/results.tsv   one row per file of the new tree, with every measure
//	                   against every corpus (the column names are explained
//	                   in README.md)
//	WORK/summary.md    the tables README.md shows: how each measure is spread
//	                   in each set of files, the control range, the files of
//	                   new code above it, and the twenty highest of each
//	                   measure
//
// The corpora, by the prefix of their columns:
//
//	crush  Crush at the fork point, upstream's tree, and every file version
//	       an upstream commit since the fork point brought in: (a) to (c)
//	hist   crush plus the rest of Crush's history, branches and tags
//	libs   Charm's libraries at the pinned versions: (d)
//	since  what Charm has published after the crush corpus was fetched (a
//	       later fetch of upstream's branches and tags), when that corpus was
//	       built
//	old    the earlier gnosh's tree, less the carried files
//	deps   the earlier gnosh's other dependencies that the new go.mod dropped
//
//	report              -> results.tsv, summary.md
//	report calibrate    -> calibration.md: the table of README.md that says
//	                       how the setting for a "varied" window was chosen
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

var corp = [][2]string{{"core", "crush"}, {"ext", "hist"}, {"libs", "libs"}, {"since", "since"}, {"old", "old"}, {"deps", "deps"}}

var lineCols = []string{"share", "run", "run_lines", "lrun", "rawshare", "rawrun", "rawrun_lines"}
var tokX = [][2]string{{"single", "tok_run"}, {"cov", "tok_cov"}, {"vrun", "tok_vrun"}, {"vcov", "tok_vcov"}}
var tokA = [][2]string{{"single", "abs_run"}, {"cov", "abs_cov"}, {"vrun", "abs_vrun"}, {"vcov", "abs_vcov"}}

func atoi(s string) int     { return sim.Int(s) }
func atof(s string) float64 { return sim.Float(s) }

// qf is fmt(q(v, p)) of a list of floats: "%.1f", or "0" when the list is
// empty (q gives the integer 0 then).
func qf(v []float64, p float64) string {
	if len(v) == 0 {
		return "0"
	}
	return py.Fixed(py.Quantile(v, p), 1)
}

func qi(v []int, p float64) int { return py.Quantile(v, p) }

func key(parts ...string) string { return strings.Join(parts, "\x00") }

func setname(r sim.Row) string {
	if r["set"] != "new-tree" {
		return r["set"]
	}
	k := r["kind"]
	if r["group"] == "new" {
		if k == "code" {
			return "new code"
		}
		if n, ok := map[string]string{"prompt": "prompt texts", "testdata": "test data", "doc": "documents", "other": "go.mod, go.sum and the like"}[k]; ok {
			return "new: " + n
		}
		return "new: " + k
	}
	g, ok := map[string]string{"carried": "carried", "carried-tools": "carried with larger changes", "carried-bench": "carried with larger changes",
		"third-party": "third-party"}[r["group"]]
	if !ok {
		sim.Fail("report: no set for the group %q", r["group"])
	}
	if k == "code" {
		return g
	}
	return g + ": " + k
}

var orderHead = []string{"new code", "new: prompt texts", "new: test data", "new: documents", "new: go.mod, go.sum and the like",
	"carried", "carried with larger changes", "third-party"}

func order(names map[string][]sim.Row) []string {
	var head, rest, ctl, cal []string
	for _, n := range orderHead {
		if _, ok := names[n]; ok {
			head = append(head, n)
		}
	}
	isHead := map[string]bool{}
	for _, n := range head {
		isHead[n] = true
	}
	for n := range names {
		switch {
		case strings.HasPrefix(n, "ctl:"):
			ctl = append(ctl, n)
		case strings.HasPrefix(n, "cal:"):
			cal = append(cal, n)
		case !isHead[n]:
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	sort.Strings(ctl)
	sort.Strings(cal)
	return append(append(append(head, rest...), ctl...), cal...)
}

// group is a defaultdict(list) of rows by name.
func group(rows []sim.Row, name func(sim.Row) (string, bool)) map[string][]sim.Row {
	g := map[string][]sim.Row{}
	for _, r := range rows {
		if n, ok := name(r); ok {
			g[n] = append(g[n], r)
		}
	}
	return g
}

func pct(v float64) string { return py.Fixed(v, 1) + "%" }
func num(v float64) string { return strconv.Itoa(int(v)) }

func main() {
	if len(os.Args) == 2 && os.Args[1] == "calibrate" {
		calibrate()
		return
	}
	lines := sim.ReadTable(sim.Work("lines.tsv"))
	tok := sim.ReadTable(sim.Work("tok.tsv"))
	text := sim.ReadTable(sim.Work("text.tsv"))
	L := map[string]sim.Row{}
	for _, r := range lines {
		L[key(r["set"], r["path"], r["corpus"])] = r
	}
	Tk := map[string]sim.Row{}
	for _, r := range tok {
		Tk[key(r["set"], r["path"], r["corpus"], r["form"])] = r
	}
	Tx := map[string]sim.Row{}
	for _, r := range text {
		Tx[key(r["set"], r["path"], r["corpus"])] = r
	}
	// the corpora that are Charm's: crush, hist, libs, and since when it was built
	have := map[string]bool{}
	for _, r := range lines {
		have[r["corpus"]] = true
	}
	var charm [][2]string
	for _, cp := range corp[:4] {
		if have[cp[0]] {
			charm = append(charm, cp)
		}
	}

	// ---- results.tsv: the new tree --------------------------------------
	type file struct{ path, group, kind, disk string }
	var files []file
	for _, l := range sim.MustLines(sim.Work("lists", "targets.tsv")) {
		p := strings.Split(l, "\t")
		if p[0] == "new-tree" {
			files = append(files, file{p[4], p[1], p[2], p[3]})
		}
	}
	cols := []string{"path", "group", "kind", "bytes", "sig_lines", "long_lines", "tokens", "words", "sentences"}
	for _, cp := range corp {
		c, pre := cp[0], cp[1]
		if c == "since" && !have[c] {
			continue // no later fetch was compared: the columns are the first audit's
		}
		for _, x := range lineCols {
			cols = append(cols, pre+"_"+x)
		}
		for _, x := range tokX {
			cols = append(cols, pre+"_"+x[1])
		}
		for _, x := range tokA {
			cols = append(cols, pre+"_"+x[1])
		}
		if pre != "deps" {
			cols = append(cols, pre+"_word_run", pre+"_sent_shared")
		}
	}
	cols = append(cols, "crush_line_source", "crush_tok_vrun_source", "crush_abs_vrun_source", "libs_abs_vrun_source")
	res := sim.Create(sim.Work("results.tsv"))
	res.Line(cols...)
	nrows := 0
	for _, f := range files {
		row := map[string]string{"path": f.path, "group": f.group, "kind": f.kind, "bytes": strconv.FormatInt(sim.Size(f.disk), 10)}
		if base, ok := L[key("new-tree", f.path, "core")]; ok {
			row["sig_lines"] = base["sigd"]
			row["long_lines"] = base["rawd"]
			if atoi(base["best_src_n"]) != 0 {
				row["crush_line_source"] = base["best_src"]
			}
		}
		if tb, ok := Tk[key("new-tree", f.path, "core", "exact")]; ok {
			row["tokens"] = tb["ntok"]
			if atoi(tb["vrun"]) != 0 {
				row["crush_tok_vrun_source"] = fmt.Sprintf("%s L%s", tb["vrun_source"], tb["vrun_source_lines"])
			}
			ta, ok := Tk[key("new-tree", f.path, "core", "abstract")]
			if !ok {
				sim.Fail("report: %s has exact tokens against core and no abstract ones", f.path)
			}
			if atoi(ta["vrun"]) != 0 {
				row["crush_abs_vrun_source"] = fmt.Sprintf("%s L%s", ta["vrun_source"], ta["vrun_source_lines"])
			}
			if tl, ok := Tk[key("new-tree", f.path, "libs", "abstract")]; ok && atoi(tl["vrun"]) != 0 {
				row["libs_abs_vrun_source"] = fmt.Sprintf("%s L%s", tl["vrun_source"], tl["vrun_source_lines"])
			}
		}
		if xb, ok := Tx[key("new-tree", f.path, "core")]; ok {
			row["words"] = xb["words"]
			row["sentences"] = xb["sentences"]
		}
		for _, cp := range corp {
			c, pre := cp[0], cp[1]
			if r, ok := L[key("new-tree", f.path, c)]; ok {
				for _, x := range lineCols {
					row[pre+"_"+x] = r[x]
				}
			}
			for _, fn := range []struct {
				form  string
				names [][2]string
			}{{"exact", tokX}, {"abstract", tokA}} {
				if t, ok := Tk[key("new-tree", f.path, c, fn.form)]; ok {
					for _, x := range fn.names {
						row[pre+"_"+x[1]] = t[x[0]]
					}
				}
			}
			if x, ok := Tx[key("new-tree", f.path, c)]; ok && pre != "deps" {
				row[pre+"_word_run"] = x["run"]
				row[pre+"_sent_shared"] = x["sent_shared"]
			}
		}
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = row[c]
		}
		res.Line(vals...)
		nrows++
	}
	res.Close()

	// ---- summary.md ------------------------------------------------------
	var out []string
	w := func(s string) { out = append(out, s) }

	for _, cp := range charm {
		c, pre := cp[0], cp[1]
		w(fmt.Sprintf("\n### Lines, against %s\n", pre))
		w("| set | files | with 10+ significant lines | share p50 | p95 | max | files with a counted run | longest | files with any run of 4+ | longest | raw share p95 | max |")
		w("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
		G := group(lines, func(r sim.Row) (string, bool) {
			if r["corpus"] != c {
				return "", false
			}
			return setname(r), true
		})
		for _, name := range order(G) {
			ds := G[name]
			var sh, rs []float64
			nbig, nrun, nraw, maxrun, maxraw := 0, 0, 0, 0, 0
			for i, d := range ds {
				if atoi(d["sigd"]) >= 10 {
					nbig++
					sh = append(sh, atof(d["share"]))
				}
				if atoi(d["rawd"]) >= 10 {
					rs = append(rs, atof(d["rawshare"]))
				}
				run, raw := atoi(d["run"]), atoi(d["rawrun"])
				if run > 0 {
					nrun++
				}
				if raw > 0 {
					nraw++
				}
				if i == 0 || run > maxrun {
					maxrun = run
				}
				if i == 0 || raw > maxraw {
					maxraw = raw
				}
			}
			w(fmt.Sprintf("| %s | %d | %d | %s%% | %s%% | %s%% | %d | %d | %d | %d | %s%% | %s%% |",
				name, len(ds), nbig, qf(sh, 50), qf(sh, 95), qf(sh, 100), nrun, maxrun, nraw, maxraw, qf(rs, 95), qf(rs, 100)))
		}
	}
	for _, fm := range []struct{ form, label string }{{"exact", "Exact tokens (windows of 40)"}, {"abstract", "Identifier-insensitive tokens (windows of 60)"}} {
		for _, cp := range charm {
			c, pre := cp[0], cp[1]
			w(fmt.Sprintf("\n### %s, against %s\n", fm.label, pre))
			w("| set | files of 100+ tokens | with a varied shared window | longest varied run p95 | p99 | max | varied cover p99 | max | with any shared window | longest run p99 | max | cover p99 | max |")
			w("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
			G := group(tok, func(r sim.Row) (string, bool) {
				if r["corpus"] != c || r["form"] != fm.form || atoi(r["ntok"]) < 100 {
					return "", false
				}
				return setname(r), true
			})
			for _, name := range order(G) {
				ds := G[name]
				var vr, sr []int
				var vc, cv []float64
				nv, nn := 0, 0
				for _, d := range ds {
					ntok := float64(atoi(d["ntok"]))
					vr = append(vr, atoi(d["vrun"]))
					vc = append(vc, 100.0*float64(atoi(d["vcov"]))/ntok)
					sr = append(sr, atoi(d["single"]))
					cv = append(cv, 100.0*float64(atoi(d["cov"]))/ntok)
					if atoi(d["vwin"]) > 0 {
						nv++
					}
					if atoi(d["nwin"]) > 0 {
						nn++
					}
				}
				w(fmt.Sprintf("| %s | %d | %d | %d | %d | %d | %s%% | %s%% | %d | %d | %d | %s%% | %s%% |",
					name, len(ds), nv, qi(vr, 95), qi(vr, 99), qi(vr, 100), qf(vc, 99), qf(vc, 100),
					nn, qi(sr, 99), qi(sr, 100), qf(cv, 99), qf(cv, 100)))
			}
		}
	}
	for _, cp := range charm {
		c, pre := cp[0], cp[1]
		w(fmt.Sprintf("\n### Words, against %s\n", pre))
		w("| set | units of 20+ words | longest shared word run p50 | p95 | p99 | max | units with a run of 12+ words | sentences | of them also in the corpus |")
		w("|---|---:|---:|---:|---:|---:|---:|---:|---:|")
		G := group(text, func(r sim.Row) (string, bool) {
			if r["corpus"] != c || atoi(r["words"]) < 20 {
				return "", false
			}
			n := setname(r)
			if r["what"] == "strings" {
				n += " (string literals)"
			}
			return n, true
		})
		names := make([]string, 0, len(G))
		for n := range G {
			names = append(names, n)
		}
		sort.Slice(names, func(i, j int) bool {
			a, b := names[i], names[j]
			ka := [2]bool{strings.HasPrefix(a, "cal:"), strings.HasPrefix(a, "ctl:")}
			kb := [2]bool{strings.HasPrefix(b, "cal:"), strings.HasPrefix(b, "ctl:")}
			if ka != kb {
				if ka[0] != kb[0] {
					return !ka[0]
				}
				return !ka[1]
			}
			return a < b
		})
		for _, name := range names {
			ds := G[name]
			var rn []int
			n12, sents, shared := 0, 0, 0
			for _, d := range ds {
				x := atoi(d["run"])
				rn = append(rn, x)
				if x >= 12 {
					n12++
				}
				sents += atoi(d["sentences"])
				shared += atoi(d["sent_shared"])
			}
			w(fmt.Sprintf("| %s | %d | %d | %d | %d | %d | %d | %d | %d |", name, len(ds), qi(rn, 50), qi(rn, 95), qi(rn, 99), qi(rn, 100), n12, sents, shared))
		}
	}

	// the control range and what lies above it
	w("\n### The control range, and new code above it\n")
	w("| measure | corpus | highest in the control set | new code: highest | files of new code above the control set's highest |")
	w("|---|---|---:|---:|---|")
	var abovePaths []string
	above := map[string][]string{}
	rng := func(label, pre string, ctl, nw []sim.Row, val func(sim.Row) float64, show func(float64) string) {
		cmax := 0.0
		for _, r := range ctl {
			if v := val(r); v > cmax {
				cmax = v
			}
		}
		var hi []sim.Row
		nmax := 0.0
		for _, r := range nw {
			v := val(r)
			if v > cmax {
				hi = append(hi, r)
			}
			if v > nmax {
				nmax = v
			}
		}
		sort.SliceStable(hi, func(i, j int) bool { return val(hi[i]) > val(hi[j]) })
		cell := "none"
		if len(hi) > 0 {
			var parts []string
			for i, r := range hi {
				if i >= 12 {
					break
				}
				parts = append(parts, fmt.Sprintf("`%s` (%s)", r["path"], show(val(r))))
			}
			cell = strings.Join(parts, "; ")
			if len(hi) > 12 {
				cell += fmt.Sprintf(" and %d more", len(hi)-12)
			}
		}
		w(fmt.Sprintf("| %s | %s | %s | %s | %s |", label, pre, show(cmax), show(nmax), cell))
		for _, r := range hi {
			p := r["path"]
			if _, ok := above[p]; !ok {
				abovePaths = append(abovePaths, p)
			}
			above[p] = append(above[p], fmt.Sprintf("%s vs %s: %s (control %s)", label, pre, show(val(r)), show(cmax)))
		}
	}
	filter := func(rows []sim.Row, keep func(sim.Row) bool) []sim.Row {
		var out []sim.Row
		for _, r := range rows {
			if keep(r) {
				out = append(out, r)
			}
		}
		return out
	}
	field := func(name string) func(sim.Row) float64 {
		return func(r sim.Row) float64 { return float64(atoi(r[name])) }
	}
	fieldF := func(name string) func(sim.Row) float64 {
		return func(r sim.Row) float64 { return atof(r[name]) }
	}
	cover := func(name string) func(sim.Row) float64 {
		return func(r sim.Row) float64 { return 100.0 * float64(atoi(r[name])) / float64(atoi(r["ntok"])) }
	}
	for _, cp := range charm {
		c, pre := cp[0], cp[1]
		// hist's controls are in part inside Crush's history (vendored code), so the yardstick for hist is crush's;
		// and since is a few dozen files of Crush's, too few for the controls to have a range against: crush's again
		cc := c
		if c == "ext" || c == "since" {
			cc = "core"
		}
		lc := filter(lines, func(r sim.Row) bool { return strings.HasPrefix(r["set"], "ctl:") && r["corpus"] == cc })
		ln := filter(lines, func(r sim.Row) bool {
			return r["set"] == "new-tree" && r["group"] == "new" && r["kind"] == "code" && r["corpus"] == c
		})
		sig10 := func(r sim.Row) bool { return atoi(r["sigd"]) >= 10 }
		raw10 := func(r sim.Row) bool { return atoi(r["rawd"]) >= 10 }
		rng("line share (10+ significant lines)", pre, filter(lc, sig10), filter(ln, sig10), fieldF("share"), pct)
		rng("line share, no generic-Go filter (10+ long lines)", pre, filter(lc, raw10), filter(ln, raw10), fieldF("rawshare"), pct)
		rng("longest counted line run", pre, lc, ln, field("run"), num)
		rng("longest line run, counted or not", pre, lc, ln, field("rawrun"), num)
		for _, fl := range [][2]string{{"exact", "exact tokens"}, {"abstract", "abstract tokens"}} {
			form, lab := fl[0], fl[1]
			tc := filter(tok, func(r sim.Row) bool {
				return strings.HasPrefix(r["set"], "ctl:") && r["corpus"] == cc && r["form"] == form && atoi(r["ntok"]) >= 100
			})
			tn := filter(tok, func(r sim.Row) bool {
				return r["set"] == "new-tree" && r["group"] == "new" && r["corpus"] == c && r["form"] == form && atoi(r["ntok"]) >= 100
			})
			rng(lab+": longest varied run", pre, tc, tn, field("vrun"), num)
			rng(lab+": varied cover", pre, tc, tn, cover("vcov"), pct)
			rng(lab+": longest run, lists and tables included", pre, tc, tn, field("single"), num)
			rng(lab+": cover, lists and tables included", pre, tc, tn, cover("cov"), pct)
		}
	}
	w(fmt.Sprintf("\nFiles of new code above the control set on any measure: %d\n", len(abovePaths)))
	for _, p := range abovePaths {
		w(fmt.Sprintf("- `%s`: %s", p, strings.Join(above[p], "; ")))
	}

	// the twenty highest of each measure, new code against crush, hist, libs
	w("\n### The twenty highest of each measure (new code)\n")
	type item struct{ path, val, src string }
	type top struct {
		label, pre string
		items      []item
	}
	var tops []top
	for _, cp := range charm {
		c, pre := cp[0], cp[1]
		ln := filter(lines, func(r sim.Row) bool {
			return r["set"] == "new-tree" && r["group"] == "new" && (r["kind"] == "code" || r["kind"] == "prompt") && r["corpus"] == c
		})
		for _, m := range []struct {
			label string
			sel   []sim.Row
			val   func(sim.Row) float64
			show  func(float64) string
			src   func(sim.Row) string
		}{
			{"line share", filter(ln, func(r sim.Row) bool { return atoi(r["sigd"]) >= 10 }), fieldF("share"), pct, func(r sim.Row) string { return r["best_src"] }},
			{"longest line run of 4+ (counted or not)", ln, field("rawrun"), num, func(r sim.Row) string { return r["top"] }},
			{"longest run of lines each somewhere in the corpus", ln, field("lrun"), num, func(r sim.Row) string { return "" }},
		} {
			s := append([]sim.Row(nil), m.sel...)
			sort.SliceStable(s, func(i, j int) bool { return m.val(s[i]) > m.val(s[j]) })
			var items []item
			for i, r := range s {
				if i >= 20 {
					break
				}
				if m.val(r) > 0 {
					items = append(items, item{r["path"], m.show(m.val(r)), m.src(r)})
				}
			}
			tops = append(tops, top{m.label, pre, items})
		}
		for _, fl := range [][2]string{{"exact", "exact tokens"}, {"abstract", "abstract tokens"}} {
			form, lab := fl[0], fl[1]
			tn := filter(tok, func(r sim.Row) bool {
				return r["set"] == "new-tree" && r["group"] == "new" && r["corpus"] == c && r["form"] == form
			})
			s := append([]sim.Row(nil), tn...)
			sort.SliceStable(s, func(i, j int) bool {
				a, b := s[i], s[j]
				if va, vb := atoi(a["vrun"]), atoi(b["vrun"]); va != vb {
					return va > vb
				}
				return atoi(a["vcov"]) > atoi(b["vcov"])
			})
			var items []item
			for i, r := range s {
				if i >= 20 {
					break
				}
				if atoi(r["vrun"]) > 0 {
					items = append(items, item{r["path"], fmt.Sprintf("%s tokens, lines %s", r["vrun"], r["vrun_target_lines"]),
						fmt.Sprintf("%s lines %s", r["vrun_source"], r["vrun_source_lines"])})
				}
			}
			tops = append(tops, top{lab + ": longest varied run", pre, items})
			s = append([]sim.Row(nil), tn...)
			sort.SliceStable(s, func(i, j int) bool { return atoi(s[i]["single"]) > atoi(s[j]["single"]) })
			items = nil
			for i, r := range s {
				if i >= 20 {
					break
				}
				if atoi(r["single"]) > 0 {
					items = append(items, item{r["path"], fmt.Sprintf("%s tokens (%s distinct windows), lines %s", r["single"], r["single_dw"], r["target_lines"]),
						fmt.Sprintf("%s lines %s", r["source"], r["source_lines"])})
				}
			}
			tops = append(tops, top{lab + ": longest run, lists and tables included", pre, items})
		}
	}
	for _, t := range tops {
		w(fmt.Sprintf("\n**%s, against %s** (%d files above zero shown)\n", t.label, t.pre, len(t.items)))
		for _, it := range t.items {
			src := ""
			if it.src != "" {
				src = " <- " + it.src
			}
			w(fmt.Sprintf("- `%s`: %s%s", it.path, it.val, src))
		}
	}
	sum := sim.Create(sim.Work("summary.md"))
	sum.WriteString(strings.Join(out, "\n") + "\n")
	sum.Close()
	fmt.Printf("results.tsv: %d rows, %d columns; summary.md: %d lines; new-code files above the control range: %d\n", nrows, len(cols), len(out), len(abovePaths))
}

var divRe = regexp.MustCompile(`tok-div-([0-9]+)-([0-9]+)\.tsv$`)

// calibrate writes the table of README.md that says how the setting for a
// "varied" window was chosen: for each setting (the one run.sh uses, in
// tok.tsv, and the others, in tok-div-E-A.tsv, which run.sh writes when
// CALIBRATE is set), how many files of each set share a varied window with
// crush, and the longest varied run. Files of 100 tokens or more, against
// crush only.
func calibrate() {
	type run struct {
		e, a int
		fn   string
	}
	runs := []run{{12, 9, sim.Work("tok.tsv")}}
	matches, _ := filepath.Glob(sim.Work("tok-div-*.tsv"))
	for _, fn := range matches {
		if m := divRe.FindStringSubmatch(fn); m != nil {
			e, _ := strconv.Atoi(m[1])
			a, _ := strconv.Atoi(m[2])
			runs = append(runs, run{e, a, fn})
		}
	}
	sort.SliceStable(runs, func(i, j int) bool {
		x, y := runs[i], runs[j]
		if x.e != y.e {
			return x.e < y.e
		}
		if x.a != y.a {
			return x.a < y.a
		}
		return x.fn < y.fn
	})
	sets := []struct {
		name string
		sel  func(sim.Row) bool
	}{
		{"Crush files the earlier gnosh modified", func(r sim.Row) bool { return r["set"] == "cal:crush-modified" }},
		{"short-block files", func(r sim.Row) bool { return r["set"] == "cal:old-shortblock" }},
		{"control files", func(r sim.Row) bool { return strings.HasPrefix(r["set"], "ctl:") }},
		{"new code", func(r sim.Row) bool { return r["set"] == "new-tree" && r["group"] == "new" }},
	}
	var heads []string
	for _, s := range sets {
		heads = append(heads, s.name+": with a varied window, exact / abstract; longest run")
	}
	out := []string{"| a window is varied at (exact / abstract) | " + strings.Join(heads, " | ") + " |",
		"|---|" + strings.Repeat("---|", len(sets))}
	for _, r := range runs {
		var rows []sim.Row
		for _, x := range sim.ReadTable(r.fn) {
			if x["corpus"] == "core" && atoi(x["ntok"]) >= 100 {
				rows = append(rows, x)
			}
		}
		var cells []string
		for _, s := range sets {
			nex, vex, vab, mex, mab := 0, 0, 0, 0, 0
			for _, x := range rows {
				if !s.sel(x) {
					continue
				}
				switch x["form"] {
				case "exact":
					nex++
					if atoi(x["vwin"]) > 0 {
						vex++
					}
					mex = max(mex, atoi(x["vrun"]))
				case "abstract":
					if atoi(x["vwin"]) > 0 {
						vab++
					}
					mab = max(mab, atoi(x["vrun"]))
				}
			}
			cells = append(cells, fmt.Sprintf("%d / %d of %d; %d / %d", vex, vab, nex, mex, mab))
		}
		mark := ""
		if r.e == 12 && r.a == 9 {
			mark = "**"
		}
		out = append(out, fmt.Sprintf("| %s%d / %d%s | %s |", mark, r.e, r.a, mark, strings.Join(cells, " | ")))
	}
	f := sim.Create(sim.Work("calibration.md"))
	f.WriteString(strings.Join(out, "\n") + "\n")
	f.Close()
	fmt.Println(strings.Join(out, "\n"))
}
