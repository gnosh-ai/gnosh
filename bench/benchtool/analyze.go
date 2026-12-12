package main

// What the model did in a bench run: tool calls by name, and for gnosh the
// mem statements it ran (pushes, pops, todos, facts), the todos it popped
// and the slides.
//
// Usage: benchtool analyze <run dir>...   -> one JSON line per run
//
// Reads the harness's own session store in the run directory:
//
//	gnosh  home/.local/share/gnosh/projects/*/*.jsonl   (sessions.go)
//	crush  data/crush.db, with the sqlite3 command
//	codex  home/.codex/sessions/**/rollout-*.jsonl

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// memRE finds mem's statements in Gno code: mem.Todo(, mem.Pop (, ... It is
// Python's \bmem\.([A-Z][A-Za-z]*)\s*\( with the word boundary checked
// apart (memVerbs), as Go's regular expressions know none of Unicode's.
var memRE = regexp.MustCompile(`mem\.([A-Z][A-Za-z]*)[\s\x0b\x1c-\x1f\x{85}\p{Z}]*\(`)

// memVerbs are the verbs of every mem statement in code, in order.
func memVerbs(code string) []string {
	var out []string
	for _, m := range memRE.FindAllStringSubmatchIndex(code, -1) {
		if m[0] > 0 {
			r, _ := utf8.DecodeLastRuneInString(code[:m[0]])
			if r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) {
				continue // inside a word: no boundary before "mem"
			}
		}
		out = append(out, code[m[2]:m[3]])
	}
	return out
}

func runAnalyze(args []string) int {
	for _, d := range args {
		a, err := analyze(strings.TrimRight(d, "/"))
		if err != nil {
			fmt.Println(pyDumps.dumps(kv("dir", d, "error", head(err.Error(), 200))))
			continue
		}
		fmt.Println(pyDumps.dumps(a))
	}
	return 0
}

// analyze is what the model did in run d.
func analyze(d string) (*obj, error) {
	res := kv("dir", d)
	if len(sessionFiles(store(d))) > 0 {
		res.update(fromSessions(store(d)))
		return res, nil
	}
	dbs := glob(filepath.Join(d, "data*", "crush.db"))
	sort.Strings(dbs)
	if len(dbs) > 0 {
		total := newObj()
		for _, db := range dbs {
			part, err := fromDB(db)
			if err != nil {
				return nil, err
			}
			merge(total, part)
		}
		res.update(total)
		return res, nil
	}
	if st, err := os.Stat(filepath.Join(d, "home", ".codex")); err == nil && st.IsDir() {
		res.update(fromCodex(filepath.Join(d, "home")))
	}
	return res, nil
}

// fromSessions is what gnosh's session files under root say: every session
// of the run, its sub-agents' included (a swarm's sessions share one store).
func fromSessions(root string) *obj {
	tools, mem := newCounter(), newCounter()
	main, subs := sessionFiles(root), subagentFiles(root)
	var pops, slides, summaries int
	for _, path := range append(append([]string(nil), main...), subs...) {
		ents := entries(path)
		for _, e := range ents {
			if e.get("type") == "summary" {
				summaries++
			}
		}
		pops += frames(ents, "pop")
		slides += frames(ents, "slide")
		for _, c := range calls(ents) {
			tools.add(c.name, 1)
			if c.name == "gnovm_run" {
				for _, verb := range memVerbs(asString(c.input.get("code"))) {
					mem.add(verb, 1)
				}
			}
		}
	}
	out := kv("pops", pops, "slides", slides, "summary_messages", summaries, "sessions", len(main), "subagents", len(subs))
	out.set("tools", tools.obj())
	if len(mem.keys) > 0 {
		out.set("mem", mem.obj())
	}
	return out
}

// sqlite runs a query on a crush database with the sqlite3 command, read
// only, and gives its rows.
func sqlite(uri, query string) ([]*obj, error) {
	cmd := exec.Command("sqlite3", "-readonly", "-json", uri, query)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("a crush run's database is read with the sqlite3 command, and there is none")
		}
		return nil, fmt.Errorf("sqlite3: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	if len(bytes.TrimSpace(out)) == 0 {
		return nil, nil
	}
	v, err := parseJSON(out)
	if err != nil {
		return nil, fmt.Errorf("sqlite3: %v", err)
	}
	var rows []*obj
	for _, r := range asList(v) {
		if o, ok := r.(*obj); ok {
			rows = append(rows, o)
		}
	}
	return rows, nil
}

// fromDB is what a crush database says.
func fromDB(path string) (*obj, error) {
	tools, mem := newCounter(), newCounter()
	// mode=ro reads a live database's WAL too; immutable=1 is the fallback
	// for a copy without its -shm file.
	uri := "file:" + path + "?mode=ro"
	cols, err := sqlite(uri, "select name from pragma_table_info('messages')")
	if err != nil {
		uri = "file:" + path + "?mode=ro&immutable=1"
		if cols, err = sqlite(uri, "select name from pragma_table_info('messages')"); err != nil {
			return nil, err
		}
	}
	popped := "0"
	for _, c := range cols {
		if c.get("name") == "popped" {
			popped = "popped"
		}
	}
	rows, err := sqlite(uri, "select parts, is_summary_message, "+popped+" as popped from messages")
	if err != nil {
		return nil, err
	}
	var poppedN, summaries int
	for _, r := range rows {
		if truthy(r.get("is_summary_message")) {
			summaries++
		}
		if truthy(r.get("popped")) {
			poppedN++
		}
		parts, ok := r.get("parts").(string)
		if !ok {
			continue
		}
		v, err := parseJSON([]byte(parts))
		if err != nil {
			continue
		}
		for _, p := range asList(v) {
			po := asObj(p)
			if po.get("type") != "tool_call" {
				continue
			}
			d := asObj(or(po.get("data"), newObj()))
			name := pyStr(or(d.get("name"), "?"))
			tools.add(name, 1)
			if name == "gnovm_run" {
				for _, verb := range memVerbs(asString(d.get("input"))) {
					mem.add(verb, 1)
				}
			}
		}
	}
	count, err := sqlite(uri, "select count(*) as n from sessions")
	if err != nil {
		return nil, err
	}
	var sessions any = int64(0)
	if len(count) > 0 {
		sessions = count[0].get("n")
	}
	out := kv("popped", poppedN, "summary_messages", summaries, "sessions", sessions, "tools", tools.obj())
	if len(mem.keys) > 0 {
		out.set("mem", mem.obj())
	}
	return out, nil
}

// fromCodex is what Codex's session files under home say.
func fromCodex(home string) *obj {
	tools := newCounter()
	compactions, sessions := 0, 0
	var files []string
	_ = filepath.WalkDir(filepath.Join(home, ".codex", "sessions"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		hidden := strings.HasPrefix(d.Name(), ".") && path != filepath.Join(home, ".codex", "sessions")
		if d.IsDir() {
			if hidden {
				return filepath.SkipDir
			}
			return nil
		}
		if !hidden && strings.HasSuffix(d.Name(), ".jsonl") {
			files = append(files, path)
		}
		return nil
	})
	for _, f := range files {
		sessions++
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.SplitAfter(string(data), "\n") {
			ev, err := parseObj([]byte(line))
			if err != nil {
				continue
			}
			p := asObj(or(ev.get("payload"), newObj()))
			t := ev.get("type")
			pt := p.get("type")
			if t == "response_item" && (pt == "function_call" || pt == "custom_tool_call" || pt == "local_shell_call") {
				tools.add(pyStr(or(p.get("name"), pt)), 1)
			}
			if t == "compacted" || pt == "compacted" || pt == "context_compacted" {
				compactions++
			}
		}
	}
	return kv("compactions", compactions, "sessions", sessions, "tools", tools.obj())
}

// merge adds part's counts into total (a run may hold more than one store).
func merge(total, part *obj) {
	for _, k := range part.keys {
		v := part.get(k)
		if o, ok := v.(*obj); ok {
			t, ok := total.get(k).(*obj)
			if !ok {
				t = newObj()
				total.set(k, t)
			}
			for _, kk := range o.keys {
				t.set(kk, numOr0(t.get(kk)).add(numOr0(o.get(kk))).val())
			}
		} else if n, ok := num(v); ok {
			total.set(k, numOr0(total.get(k)).add(n).val())
		}
	}
}
