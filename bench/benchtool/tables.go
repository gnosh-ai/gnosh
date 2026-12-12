package main

// The tables: table, compare and rounds.

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// lit is a value of a row as Python's %s writes it.
func lit(v any) string { return pyStr(v) }

// medianOf is the median of a field over rows, its None left out.
func medianOf(rows []*obj, key string) (pnum, bool) {
	var xs []pnum
	for _, r := range rows {
		if n, ok := num(r.get(key)); ok {
			xs = append(xs, n)
		}
	}
	return median(xs)
}

// stoppedRun is whether a cap ended run r before its check could pass.
func stoppedRun(r *obj) bool {
	return !truthy(r.get("passed")) && (r.get("outcome") == "stopped" || truthy(r.get("timed_out")))
}

func kTokens(n pnum, ok bool) string {
	if !ok {
		return ""
	}
	x := n.fl()
	if x >= 10000 {
		return fmt.Sprintf("%.0fK", x/1000.0)
	}
	return fmt.Sprintf("%.1fK", x/1000.0)
}

func seconds(n pnum, ok bool) string {
	if !ok {
		return ""
	}
	return fmt.Sprintf("%.0f s", n.fl())
}

// medLit is a median as %s writes it: None when there is none.
func medLit(n pnum, ok bool) string {
	if !ok {
		return "None"
	}
	return lit(n.val())
}

func sumOf(rows []*obj, key string) pnum {
	var t pnum
	for _, r := range rows {
		t = t.add(numOr0(r.get(key)))
	}
	return t
}

// runTable writes Markdown tables from bench rows (results.jsonl from
// run.sh).
//
// Usage: benchtool table results.jsonl [--lane=SUBSTR]...
//
// Per lane: one table per task (harness rows) and one overall table.
// Numbers are medians over reps, except "passed", "summaries", "slides"
// and "mem calls", which add up. Tokens in thousands. Give it rescore's
// rows to have slides and mem calls.
//
// A run that a cap ended (its wall time, or its turns) and whose check did
// not pass was stopped, not failed: "passed" counts it apart, and it is
// listed as STOPPED under its task.
func runTable(args []string) int {
	if len(args) < 1 {
		return usageOf("table")
	}
	var filters []string
	for _, a := range args[1:] {
		if strings.HasPrefix(a, "--lane=") {
			filters = append(filters, strings.SplitN(a, "=", 2)[1])
		}
	}
	rows, err := readRows(args[0])
	if err != nil {
		return fail("table: %v", err)
	}
	var lanes []string
	byLane := map[string][]*obj{}
	for _, r := range rows {
		lane := lit(r.get("lane"))
		if len(filters) > 0 {
			hit := false
			for _, f := range filters {
				if strings.Contains(lane, f) {
					hit = true
				}
			}
			if !hit {
				continue
			}
		}
		if _, ok := byLane[lane]; !ok {
			lanes = append(lanes, lane)
		}
		byLane[lane] = append(byLane[lane], r)
	}
	var out []string
	for _, lane := range lanes {
		rs := byLane[lane]
		out = append(out, fmt.Sprintf("### %s (window %s)", lane, lit(rs[0].get("window"))))
		out = append(out, harnessTable(rs, "All tasks (medians per run)")...)
		for _, task := range []string{"rename", "algos", "bugs", "continue"} {
			var t []*obj
			for _, r := range rs {
				if r.get("task") == task {
					t = append(t, r)
				}
			}
			if len(t) == 0 {
				continue
			}
			var fails, cuts []string
			for _, r := range t {
				msg := head(lit(r.get("check_msg")), 90)
				if !truthy(r.get("passed")) && !stoppedRun(r) {
					fails = append(fails, fmt.Sprintf("%s r%d: %s", lit(r.get("harness")), numOr0(r.get("rep")).whole(), msg))
				}
				if stoppedRun(r) {
					cuts = append(cuts, fmt.Sprintf("%s r%d (%s): %s", lit(r.get("harness")), numOr0(r.get("rep")).whole(), lit(or(r.get("stopped_by"), "wall cap")), msg))
				}
			}
			out = append(out, harnessTable(t, task)...)
			if len(fails) > 0 || len(cuts) > 0 {
				out = append(out, "")
				for _, f := range fails {
					out = append(out, "- FAIL "+f)
				}
				for _, c := range cuts {
					out = append(out, "- STOPPED "+c)
				}
			}
		}
		out = append(out, "")
	}
	fmt.Println(strings.Join(out, "\n"))
	return 0
}

// harnessTable is one table: a line for each harness, gnosh as it ships
// first, then gnosh run its other ways, then the rest.
func harnessTable(rows []*obj, title string) []string {
	out := []string{"", "**" + title + "**", "",
		"| harness | passed | wall | requests | prompt sent | read (uncached) | generated | peak context | summaries | slides | mem calls | errors |",
		"|---|---|---|---|---|---|---|---|---|---|---|---|"}
	var names []string
	by := map[string][]*obj{}
	for _, r := range rows {
		h := lit(r.get("harness"))
		if _, ok := by[h]; !ok {
			names = append(names, h)
		}
		by[h] = append(by[h], r)
	}
	rank := func(h string) [2]bool { return [2]bool{!strings.HasPrefix(h, "gnosh"), h != "gnosh"} }
	sort.SliceStable(names, func(i, j int) bool {
		a, b := rank(names[i]), rank(names[j])
		if a != b {
			return !a[0] && b[0] || a[0] == b[0] && !a[1] && b[1]
		}
		return names[i] < names[j]
	})
	for _, h := range names {
		rs := by[h]
		passed, cut := 0, 0
		for _, r := range rs {
			if truthy(r.get("passed")) {
				passed++
			}
			if stoppedRun(r) {
				cut++
			}
		}
		gn := strings.HasPrefix(h, "gnosh")
		stopped := ""
		if cut > 0 {
			stopped = fmt.Sprintf(", %d stopped", cut)
		}
		slides, mem := "", ""
		if gn {
			slides = lit(sumOf(rs, "slides").val())
			runs := 0
			for _, r := range rs {
				if truthy(r.get("gnovm_runs")) {
					runs++
				}
			}
			mem = fmt.Sprintf("%d in %d runs", sumOf(rs, "gnovm_runs").whole(), runs)
		}
		out = append(out, fmt.Sprintf("| %s | %d/%d%s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |",
			h, passed, len(rs), stopped, seconds(medianOf(rs, "wall_s")),
			medLit(medianOf(rs, "requests")),
			kTokens(medianOf(rs, "prompt_tokens")), kTokens(medianOf(rs, "read_tokens")),
			kTokens(medianOf(rs, "generated")), kTokens(medianOf(rs, "peak_context")),
			lit(sumOf(rs, "summaries").val()), slides, mem,
			lit(sumOf(rs, "errors").val())))
	}
	return out
}

// compareMetrics are compare's columns: a row's key, its title, its scale
// and how it is written.
var compareMetrics = []struct {
	key, title string
	scale      float64
	kind       string
}{
	{"wall_s", "wall", 1, "time"},
	{"requests", "requests", 1, "int"},
	{"prompt_tokens", "prompt K", 1e-3, "f1"},
	{"read_tokens", "read K", 1e-3, "f1"},
	{"generated", "gen K", 1e-3, "f1"},
	{"gpu_ms", "GPU s", 1e-3, "int"},
	{"peak_context", "peak K", 1e-3, "f1"},
	{"summaries", "summaries", 1, "f1"},
}

func compareCell(n pnum, ok bool, scale float64, kind string) string {
	if !ok {
		return "-"
	}
	v := n
	if scale != 1 {
		v = pnum{f: n.fl() * scale, float: true}
	}
	switch kind {
	case "time":
		s := roundInt(v)
		return fmt.Sprintf("%d:%02d", floorDiv(s, 60), floorMod(s, 60))
	case "int":
		return fmt.Sprint(roundInt(v))
	}
	return fmt.Sprintf("%.1f", v.fl())
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

func floorMod(a, b int64) int64 { return a - floorDiv(a, b)*b }

// runCompare writes one Markdown table per lane, a row per task and
// harness. Each row shows medians over the runs and how many runs passed,
// with the runs a cap stopped before their check could pass counted apart.
// Under each task there is a line comparing gnosh with every other
// harness: the ratio of gnosh's median to theirs (below 1 means gnosh used
// less).
//
// Usage: benchtool compare RESULTS.jsonl...
func runCompare(args []string) int {
	if len(args) < 1 {
		return usageOf("compare")
	}
	var rows []*obj
	for _, p := range args {
		data, err := os.ReadFile(p)
		if err != nil {
			return fail("compare: %v", err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if r, err := parseObj([]byte(line)); err == nil {
				rows = append(rows, r)
			}
		}
	}
	type group struct{ lane, task, harness string }
	by := map[group][]*obj{}
	laneSet := map[string]bool{}
	for _, r := range rows {
		g := group{lit(r.get("lane")), lit(r.get("task")), lit(r.get("harness"))}
		by[g] = append(by[g], r)
		laneSet[g.lane] = true
	}
	var lanes []string
	for l := range laneSet {
		lanes = append(lanes, l)
	}
	sort.Strings(lanes)
	for _, lane := range lanes {
		fmt.Printf("### %s\n\n", lane)
		head := []string{"task", "harness", "passed"}
		for _, m := range compareMetrics {
			head = append(head, m.title)
		}
		fmt.Println("| " + strings.Join(head, " | ") + " |")
		fmt.Println("|" + strings.Repeat("---|", len(head)))
		taskSet := map[string]bool{}
		for g := range by {
			if g.lane == lane {
				taskSet[g.task] = true
			}
		}
		var tasks []string
		for t := range taskSet {
			tasks = append(tasks, t)
		}
		sort.Strings(tasks)
		var notes []string
		for _, task := range tasks {
			hset := map[string]bool{}
			for g := range by {
				if g.lane == lane && g.task == task {
					hset[g.harness] = true
				}
			}
			var harnesses []string
			for h := range hset {
				harnesses = append(harnesses, h)
			}
			sort.Slice(harnesses, func(i, j int) bool {
				a, b := harnesses[i] != "gnosh", harnesses[j] != "gnosh"
				if a != b {
					return !a
				}
				return harnesses[i] < harnesses[j]
			})
			type med struct {
				n  pnum
				ok bool
			}
			meds := map[string]map[string]med{}
			for _, h := range harnesses {
				rs := by[group{lane, task, h}]
				passed, cut := 0, 0
				for _, r := range rs {
					if truthy(r.get("passed")) {
						passed++
					}
					if !truthy(r.get("passed")) && (r.get("outcome") == "stopped" || truthy(r.get("timed_out"))) {
						cut++
					}
				}
				meds[h] = map[string]med{}
				stopped := ""
				if cut > 0 {
					stopped = fmt.Sprintf(", %d stopped", cut)
				}
				cells := []string{task, h, fmt.Sprintf("%d/%d%s", passed, len(rs), stopped)}
				for _, m := range compareMetrics {
					n, ok := medianOf(rs, m.key)
					meds[h][m.key] = med{n, ok}
					cells = append(cells, compareCell(n, ok, m.scale, m.kind))
				}
				fmt.Println("| " + strings.Join(cells, " | ") + " |")
			}
			if _, ok := meds["gnosh"]; ok {
				for _, h := range harnesses {
					if h == "gnosh" {
						continue
					}
					var parts []string
					for _, m := range compareMetrics {
						a, b := meds["gnosh"][m.key], meds[h][m.key]
						if a.ok && b.ok && b.n.fl() != 0 {
							parts = append(parts, fmt.Sprintf("%s %.2f", m.title, a.n.fl()/b.n.fl()))
						}
					}
					notes = append(notes, fmt.Sprintf("%s, gnosh/%s: %s", task, h, strings.Join(parts, ", ")))
				}
			}
		}
		fmt.Println()
		for _, n := range notes {
			fmt.Println("- " + n)
		}
		fmt.Println()
	}
	return 0
}

// runRounds lists wall time per round and the median, by task, lane,
// harness and swarm size, from rescored rows.
//
// Usage: benchtool rounds rows.jsonl
func runRounds(args []string) int {
	if len(args) != 1 {
		return usageOf("rounds")
	}
	rows, err := readRows(args[0])
	if err != nil {
		return fail("rounds: %v", err)
	}
	type key struct {
		task, lane, harness string
		swarm               int64
	}
	var keys []key
	groups := map[key][]*obj{}
	for _, r := range rows {
		k := key{lit(r.get("task")), lit(r.get("lane")), lit(r.get("harness")), numOr0(r.get("swarm")).whole()}
		if k.swarm == 0 {
			k.swarm = 1
		}
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], r)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		switch {
		case a.task != b.task:
			return a.task < b.task
		case a.lane != b.lane:
			return a.lane < b.lane
		case a.harness != b.harness:
			return a.harness < b.harness
		}
		return a.swarm < b.swarm
	})
	for _, k := range keys {
		rs := groups[k]
		var walls []pnum
		var rounds, requests, plans []string
		passed := 0
		for _, r := range rs {
			w := numOr0(r.get("wall_s"))
			walls = append(walls, w)
			rounds = append(rounds, fmt.Sprintf("r%s=%.0f", lit(r.get("rep")), w.fl()))
			if truthy(r.get("passed")) {
				passed++
			}
			requests = append(requests, lit(r.get("requests")))
			if p := r.get("planned_s"); p != nil {
				plans = append(plans, lit(p))
			} else {
				plans = append(plans, "-")
			}
		}
		m, _ := median(walls)
		fmt.Printf("%-6s %-22s %-12s x%d  rounds %s  median %.0f  passed %d/%d  requests %s  plan %s\n",
			k.task, k.lane, k.harness, k.swarm, strings.Join(rounds, " "), m.fl(), passed, len(rs),
			strings.Join(requests, "/"), strings.Join(plans, "/"))
	}
	return 0
}
