package main

// The rows' recount and the readings of a run's logs: rescore, memerrors,
// waitplan, reads and prefixdiff.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// readRows reads a JSON-lines file of objects, passing over blank lines. A
// line that is not a JSON object is an error, as it was for the scripts.
func readRows(path string) ([]*obj, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rows []*obj
	for i, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		r, err := parseObj([]byte(line))
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %v", path, i+1, err)
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// runRescore recounts bench rows from their run directories with today's
// proxy summary and analysis, so rows written by older versions count
// alike.
//
// Usage: benchtool rescore results.jsonl > results-rescored.jsonl
//
// It adds: mem (gnosh's mem verbs), gnovm_runs, pops, slides, subagents,
// summary_messages (the harness's own count), tools (calls by name), and
// for gnosh what each session printed of itself (sessions.go).
func runRescore(args []string) int {
	if len(args) != 1 {
		return usageOf("rescore")
	}
	rows, err := readRows(args[0])
	if err != nil {
		return fail("rescore: %v", err)
	}
	for _, row := range rows {
		d, _ := row.get("dir").(string)
		if _, err := os.Stat(filepath.Join(d, "proxy.jsonl")); d != "" && err == nil {
			if s, err := summarize(filepath.Join(d, "proxy.jsonl")); err == nil {
				row.update(s)
			}
			if a, err := analyze(d); err != nil { // keep the row even if its store is unreadable
				row.set("analyze_error", head(err.Error(), 200))
			} else {
				row.set("tools", a.get("tools"))
				var runs any = int64(0)
				if v, ok := asObj(or(a.get("tools"), newObj())).lookup("gnovm_run"); ok {
					runs = v
				}
				row.set("gnovm_runs", runs)
				for _, k := range []string{"mem", "pops", "popped", "slides", "subagents", "summary_messages", "compactions"} {
					if v, ok := a.lookup(k); ok {
						row.set(k, v)
					}
				}
				if strings.HasPrefix(pyStr(or(row.get("harness"), "")), "gnosh") {
					row.update(facts(d))
				}
			}
		}
		fmt.Println(pyDumps.dumps(row))
	}
	return 0
}

// memRules sort gnosh's refused mem calls by the words of their error.
var memRules = [][2]string{
	{"nothing came between your entering", "pop with no work since entering the todo"},
	{"you are in `", "pop or close aimed at another todo than the one it stands in"},
	{"not popped: the check of", "close refused by the close review"},
	{"not closed: the check of", "close refused by the close review"},
	{"is a name, not a task", "a todo name given where a task text is wanted"},
	{"has open todos", "pop of a todo whose own todos are still open"},
	{" open todos, ", "pop of a todo whose own todos are still open"},
	{" has an open todo, ", "pop of a todo whose own todos are still open"},
	{"name mem not declared", "mem code run without name \"mem\""},
	{"not declared", "undeclared name in the Gno code"},
	{"expected", "Gno syntax error"},
	{"cannot use", "Gno type error"},
	{"no such todo", "unknown todo name"},
	{"not found", "unknown todo name"},
}

func classify(text string) string {
	for _, r := range memRules {
		if strings.Contains(text, r[0]) {
			return r[1]
		}
	}
	return "other: " + strings.ReplaceAll(slice(text, 30, 120), "\n", " ")
}

// slice is s[from:to] in Python: characters, not bytes.
func slice(s string, from, to int) string {
	r := []rune(s)
	if from > len(r) {
		from = len(r)
	}
	if to > len(r) {
		to = len(r)
	}
	return string(r[from:to])
}

// runMemErrors says how gnosh's mem calls went: every gnovm_run call in the
// given runs' gnosh session files, and the errors they returned, by kind.
//
// Usage: benchtool memerrors <run dir>...
func runMemErrors(args []string) int {
	calls := 0
	kinds := newCounter()
	example := map[string]string{}
	var order []string
	for _, d := range args {
		root := store(strings.TrimRight(d, "/"))
		for _, path := range append(sessionFiles(root), subagentFiles(root)...) {
			ents := entries(path)
			res := results(ents)
			for _, c := range callsOf(ents) {
				if c.name != "gnovm_run" {
					continue
				}
				calls++
				r, _ := c.result(res)
				if strings.HasPrefix(r.text, "ERROR") {
					k := classify(r.text)
					kinds.add(k, 1)
					if _, ok := example[k]; !ok {
						example[k] = strings.ReplaceAll(head(r.text, 240), "\n", " | ")
						order = append(order, k)
					}
				}
			}
		}
	}
	errs := kinds.total()
	most := calls
	if most < 1 {
		most = 1
	}
	fmt.Printf("gnovm_run calls: %d, errors: %d (%.0f%%)\n", calls, errs, 100.0*float64(errs)/float64(most))
	for _, k := range kinds.mostCommon() {
		fmt.Printf("%4d  %s\n", kinds.n[k], k)
	}
	shown := 0
	for _, k := range order {
		if strings.HasPrefix(k, "other") && shown < 5 {
			fmt.Println("  e.g. " + example[k])
			shown++
		}
	}
	return 0
}

// callsOf is calls; the name calls is taken in memerrors by its count.
func callsOf(ents []*obj) []toolCall { return calls(ents) }

// planned is whether a gnosh session under root has made a plan in mem: a
// gnovm_run call on mem whose code plans todos (mem.Todo) and whose result
// is not an error.
func planned(root string) bool {
	for _, path := range sessionFiles(root) {
		ents := entries(path)
		res := results(ents)
		for _, c := range calls(ents) {
			if c.name == "gnovm_run" && c.input.get("name") == "mem" && strings.Contains(asString(c.input.get("code")), "mem.Todo(") {
				r, ok := c.result(res)
				if !ok {
					r = toolResult{"ERROR", true} // no result yet
				}
				if !r.isError && !strings.HasPrefix(r.text, "ERROR") {
					return true
				}
			}
		}
	}
	return false
}

// alive is whether process pid is there.
func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}

// runWaitPlan waits until a gnosh session has made a plan in mem.
//
// Usage: benchtool waitplan <sessions dir> [timeout seconds] [pid]
//
//	exit 0 = planned; 1 = timed out, or process pid (the planning session) ended first
//
// It reads the session files under <sessions dir> (a run's
// home/.local/share/gnosh/projects, see sessions.go) while gnosh writes
// them, every second.
func runWaitPlan(args []string) int {
	if len(args) < 1 || len(args) > 3 {
		return usageOf("waitplan")
	}
	root := args[0]
	secs := 900.0
	if len(args) > 1 {
		s, err := strconv.ParseFloat(strings.TrimSpace(args[1]), 64)
		if err != nil {
			return usageOf("waitplan")
		}
		secs = s
	}
	pid := 0
	if len(args) > 2 {
		p, err := strconv.Atoi(strings.TrimSpace(args[2]))
		if err != nil {
			return usageOf("waitplan")
		}
		pid = p
	}
	deadline := now() + secs
	for now() < deadline {
		if planned(root) {
			return 0
		}
		if pid != 0 && !alive(pid) {
			return 1
		}
		time.Sleep(time.Second)
	}
	return 1
}

// runReads says where a run's uncached reads come from: main-agent against
// side requests, and the main agent's big re-reads (cache misses after a
// slide, pop or compaction).
//
// Usage: benchtool reads <run dir>...
func runReads(args []string) int {
	for _, d := range args {
		all, err := readRows(d + "/proxy.jsonl")
		if err != nil {
			return fail("reads: %v", err)
		}
		var rows []*obj
		for _, r := range all {
			if r.get("method") != "GET" {
				rows = append(rows, r)
			}
		}
		if len(rows) == 0 {
			continue
		}
		shas := newCounter()
		for _, r := range rows {
			shas.add(setKey(r.get("sys_sha")), 1)
		}
		main := shas.mostCommon()[0]
		tot := newSums()
		type big struct {
			read, prompt pnum
			hasPrompt    bool
			user         string
		}
		var bigs []big
		for i, r := range rows {
			rd := numOr0(r.get("read"))
			switch {
			case setKey(r.get("sys_sha")) != main:
				tot.add("side requests (titles, naming, close checks, goal checks)", rd)
			case r.get("kind") == "summary":
				tot.add("summary requests", rd)
			case rd.cmp(intNum(3000)) > 0 && i != 0:
				tot.add("main: big re-reads (>3K, cache lost)", rd)
				p, ok := num(r.get("prompt_tokens"))
				bigs = append(bigs, big{rd, p, ok, strings.ReplaceAll(head(asString(or(r.get("user_head"), "")), 50), "\n", " ")})
			case i == 0:
				tot.add("main: first request", rd)
			default:
				tot.add("main: ordinary new tokens", rd)
			}
		}
		parts := strings.Split(d, "/")
		name := parts[len(parts)-1]
		if n := chars(name); n > 46 {
			name = slice(name, n-46, n)
		}
		fmt.Println("==", name, "total read", pyStr(tot.total()))
		for _, k := range tot.mostCommon() {
			fmt.Printf("   %7d  %s\n", tot.n[k].whole(), k)
		}
		sort.SliceStable(bigs, func(i, j int) bool {
			a, b := bigs[i], bigs[j]
			if c := a.read.cmp(b.read); c != 0 {
				return c > 0
			}
			if c := a.prompt.cmp(b.prompt); c != 0 {
				return c > 0
			}
			return a.user > b.user
		})
		for i, b := range bigs {
			if i == 4 {
				break
			}
			fmt.Printf("      big re-read %6d of %6d  user: %s\n", b.read.whole(), b.prompt.whole(), b.user)
		}
	}
	return 0
}

// whole is the number as Python's %d writes it: a float cut to its whole
// part.
func (a pnum) whole() int64 {
	if a.float {
		return int64(a.f)
	}
	return a.i
}

// runPrefixDiff takes the dumped requests of one run in turn, and says
// where the message list stops being a prefix of the one before (the first
// changed message), and what changed there. A request whose messages are
// the previous ones plus new ones at the end keeps the server's prefix
// cache; any earlier change breaks it.
//
// Usage: benchtool prefixdiff <run dir>
func runPrefixDiff(args []string) int {
	if len(args) != 1 {
		return usageOf("prefixdiff")
	}
	files := glob(args[0] + "/requests/req-*.json")
	sort.Strings(files)
	var prev []any
	var prevSys any
	first := true
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return fail("prefixdiff: %v", err)
		}
		v, err := parseJSON(data)
		if err != nil {
			return fail("prefixdiff: %s: %v", f, err)
		}
		b := asObj(v)
		msgs := asList(or(b.get("messages"), []any{}))
		var sysm any
		if len(msgs) > 0 && asObj(msgs[0]).get("role") == "system" {
			sysm = asObj(msgs[0]).get("content")
		}
		if !first && len(prev) > 3 && pyEqual(sysm, prevSys) {
			n := len(prev)
			if len(msgs) < n {
				n = len(msgs)
			}
			at := -1
			for i := 0; i < n; i++ {
				if pySorted.dumps(prev[i]) != pySorted.dumps(msgs[i]) {
					at = i
					break
				}
			}
			if at >= 0 {
				a, c := asObj(prev[at]), asObj(msgs[at])
				short := func(m *obj) string {
					keys := newObj()
					for _, k := range m.keys {
						if k == "tool_calls" {
							continue
						}
						v := m.get(k)
						if s, ok := v.(string); ok {
							v = head(s, 120)
						}
						keys.set(k, v)
					}
					return head(pyDumps.dumps(keys), 300)
				}
				name := f
				if n := chars(f); n > 12 {
					name = slice(f, n-12, n)
				}
				fmt.Printf("%s: msgs %d -> %d, first change at message %d (%s)\n", name, len(prev), len(msgs), at, pyStr(a.get("role")))
				fmt.Println("    before:", short(a))
				fmt.Println("    after: ", short(c))
				var diff []string
				seen := map[string]bool{}
				for _, k := range append(append([]string(nil), a.keys...), c.keys...) {
					if seen[k] {
						continue
					}
					seen[k] = true
					if pySorted.dumps(a.get(k)) != pySorted.dumps(c.get(k)) {
						diff = append(diff, k)
					}
				}
				sort.Strings(diff)
				if diff == nil {
					diff = []string{}
				}
				fmt.Println("    keys that differ:", pyRepr(diff))
			}
		}
		prev, prevSys, first = msgs, sysm, false
	}
	return 0
}

// sums adds numbers up by key and keeps the order each key was first added
// in, as a Python Counter of numbers does: a float added makes its sum a
// float.
type sums struct {
	keys []string
	n    map[string]pnum
}

func newSums() *sums { return &sums{n: map[string]pnum{}} }

func (s *sums) add(k string, v pnum) {
	if _, ok := s.n[k]; !ok {
		s.keys = append(s.keys, k)
	}
	s.n[k] = s.n[k].add(v)
}

func (s *sums) total() pnum {
	var t pnum
	for _, k := range s.keys {
		t = t.add(s.n[k])
	}
	return t
}

// mostCommon is Counter.most_common(): the largest first, keys alike in
// the order they were first added.
func (s *sums) mostCommon() []string {
	keys := append([]string(nil), s.keys...)
	sort.SliceStable(keys, func(i, j int) bool { return s.n[keys[i]].cmp(s.n[keys[j]]) > 0 })
	return keys
}
