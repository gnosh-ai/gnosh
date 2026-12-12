package main

// What gnosh leaves behind in a bench run directory, read for scoring.
//
// A run directory (bench/run.sh) holds the run's own home, and gnosh keeps
// everything under it:
//
//	home/.local/share/gnosh/projects/<folder>/<session id>.jsonl   a session
//	home/.local/share/gnosh/projects/<folder>/<session id>/...     its sub-agents
//	home/.local/share/gnosh/gnovm/                                 mem
//	session-N.out                                                  what session N printed
//
// A session file is one JSON object a line (internal/transcript/doc.go says
// what each is). This reads the few kinds the scoring needs: a reply's tool
// calls, the results that answer them, and the frame and summary entries.
// session-N.out is the run's --output-format stream-json: the init line,
// the messages, and the result object last.
//
// Usage: benchtool sessions <run dir>...   -> one JSON line per run (what facts finds)

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func runSessions(args []string) int {
	for _, d := range args {
		f := facts(strings.TrimRight(d, "/"))
		f.set("dir", d)
		fmt.Println(pyDumps.dumps(f))
	}
	return 0
}

// store is where a run keeps gnosh's sessions.
func store(runDir string) string {
	return filepath.Join(runDir, "home", ".local", "share", "gnosh", "projects")
}

// glob is Python's glob.glob of a pattern: the paths that match it, a part
// at a time, where a name that begins with a dot is matched only by a part
// that does. The paths are written as the pattern is, names in the place
// of its wildcards.
func glob(pattern string) []string {
	sep := string(filepath.Separator)
	paths := []string{""}
	segs := strings.Split(pattern, sep)
	if strings.HasPrefix(pattern, sep) {
		paths, segs = []string{sep}, segs[1:]
	}
	join := func(p, name string) string {
		if p == "" || strings.HasSuffix(p, sep) {
			return p + name
		}
		return p + sep + name
	}
	for i, seg := range segs {
		var next []string
		for _, p := range paths {
			if !strings.ContainsAny(seg, "*?[") {
				q := join(p, seg)
				if _, err := os.Lstat(q); err == nil || i < len(segs)-1 {
					next = append(next, q)
				}
				continue
			}
			dir := p
			if dir == "" {
				dir = "."
			}
			ents, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range ents {
				name := e.Name()
				if strings.HasPrefix(name, ".") && !strings.HasPrefix(seg, ".") {
					continue
				}
				if ok, _ := filepath.Match(seg, name); ok {
					next = append(next, join(p, name))
				}
			}
		}
		paths = next
	}
	return paths
}

// mtime is a file's modification time as Python's os.path.getmtime gives
// it: seconds, a float.
func mtime(path string) float64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	t := st.ModTime()
	return float64(t.Unix()) + float64(t.Nanosecond())*1e-9
}

// sessionFiles are the session files under root, a run's store or any
// folder: the sessions a person or a script started, oldest first.
func sessionFiles(root string) []string {
	files := glob(filepath.Join(root, "*", "*.jsonl"))
	if len(files) == 0 { // root may be one project's folder, or hold a single file
		files = glob(filepath.Join(root, "*.jsonl"))
	}
	times := map[string]float64{}
	for _, f := range files {
		times[f] = mtime(f)
	}
	sort.SliceStable(files, func(i, j int) bool {
		a, b := files[i], files[j]
		if times[a] != times[b] {
			return times[a] < times[b]
		}
		return a < b
	})
	return files
}

// subagentFiles are the session files of sub-agents under root: each lies
// in the folder named after the session that started it, or deeper.
func subagentFiles(root string) []string {
	var out []string
	for _, dir := range glob(filepath.Join(root, "*", "*")) {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			continue
		}
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if path != dir && strings.HasPrefix(name, ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.IsDir() && strings.HasSuffix(name, ".jsonl") {
				out = append(out, path)
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

// jsonLines are the JSON objects of a file, one a line; a line that is not
// one (a line torn by a kill, or one being written right now) is passed
// over.
func jsonLines(path string) []*obj {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []*obj
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if o, err := parseObj([]byte(line)); err == nil {
			out = append(out, o)
		}
	}
	return out
}

// entries are the entries of a session file, in order.
func entries(path string) []*obj { return jsonLines(path) }

// sessionText is the text of a block's content: a string, or text parts
// joined.
func sessionText(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, p := range c {
			if o, ok := p.(*obj); ok {
				parts = append(parts, asString(or(o.get("text"), "")))
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// blocks are the content blocks of a user or assistant entry.
func blocks(e *obj) []*obj {
	var out []*obj
	for _, b := range asList(asObj(or(e.get("message"), newObj())).get("content")) {
		if o, ok := b.(*obj); ok {
			out = append(out, o)
		}
	}
	return out
}

type toolCall struct {
	id    any
	name  string
	input *obj
}

// calls are every tool call of a session, in order.
func calls(ents []*obj) []toolCall {
	var out []toolCall
	for _, e := range ents {
		if e.get("type") != "assistant" {
			continue
		}
		for _, b := range blocks(e) {
			if b.get("type") != "tool_use" {
				continue
			}
			name := pyStr(or(b.get("name"), "?"))
			out = append(out, toolCall{id: b.get("id"), name: name, input: asObj(b.get("input"))})
		}
	}
	return out
}

type toolResult struct {
	text    string
	isError bool
}

// results are every tool result of a session, by the id of its call.
func results(ents []*obj) map[string]toolResult {
	out := map[string]toolResult{}
	for _, e := range ents {
		if e.get("type") != "user" {
			continue
		}
		for _, b := range blocks(e) {
			if b.get("type") == "tool_result" {
				out[setKey(b.get("tool_use_id"))] = toolResult{sessionText(b.get("content")), truthy(b.get("is_error"))}
			}
		}
	}
	return out
}

// result is the result of call c, and whether there is one.
func (c toolCall) result(res map[string]toolResult) (toolResult, bool) {
	r, ok := res[setKey(c.id)]
	return r, ok
}

// frames are the frame entries of one kind: "push", "pop" or "slide".
func frames(ents []*obj, op string) int {
	n := 0
	for _, e := range ents {
		if e.get("type") == "frame" && e.get("op") == op {
			n++
		}
	}
	return n
}

// stream is what a session printed (--output-format stream-json): its init
// line and its last result object, either nil when it is not there. A
// session stopped by a signal prints a result too
// ("error_during_execution"); one that was killed outright prints none.
func stream(path string) (init, result *obj) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	for _, line := range strings.SplitAfter(string(data), "\n") {
		o, err := parseObj([]byte(line))
		if err != nil {
			continue
		}
		if o.get("type") == "system" && o.get("subtype") == "init" {
			init = o
		} else if o.get("type") == "result" {
			result = o
		}
	}
	return init, result
}

// facts is what gnosh itself says of a run, from what each session
// printed: the session ids, how each session ended, the turns gnosh
// counted, the window it believed the model has, and the tokens it counted
// over every request (the main loop's and the side requests').
func facts(runDir string) *obj {
	var ids, res, turns []any
	var prompt, generated pnum
	out := kv("session_ids", nil, "results", nil, "num_turns", nil, "tools_offered", nil,
		"window_believed", nil, "gnosh_prompt_tokens", nil, "gnosh_generated", nil)
	type numbered struct {
		n    int
		path string
	}
	var outs []numbered
	for _, p := range glob(filepath.Join(runDir, "session-*.out")) {
		base := filepath.Base(p)
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(base, "session-"), ".out"))
		if err != nil {
			continue
		}
		outs = append(outs, numbered{n, p})
	}
	sort.SliceStable(outs, func(i, j int) bool { return outs[i].n < outs[j].n })
	for _, o := range outs {
		init, result := stream(o.path)
		if init != nil {
			id := init.get("session_id")
			seen := false
			for _, x := range ids {
				if pyEqual(x, id) {
					seen = true
				}
			}
			if !seen {
				ids = append(ids, id)
			}
			out.set("tools_offered", init.get("tools"))
			out.set("permission_mode", init.get("permissionMode"))
			out.set("gnosh_build", init.get("gnosh_version"))
		}
		if result == nil {
			res = append(res, nil)
			turns = append(turns, nil)
			continue
		}
		res = append(res, result.get("subtype"))
		turns = append(turns, result.get("num_turns"))
		usage := asObj(or(result.get("modelUsage"), newObj()))
		for _, k := range usage.keys {
			u := asObj(usage.get(k))
			prompt = prompt.add(numOr0(u.get("inputTokens")))
			generated = generated.add(numOr0(u.get("outputTokens")))
			if truthy(u.get("contextWindow")) {
				out.set("window_believed", u.get("contextWindow"))
			}
		}
	}
	if ids == nil {
		ids = []any{}
	}
	if res == nil {
		res, turns = []any{}, []any{}
	}
	out.set("session_ids", ids)
	out.set("results", res)
	out.set("num_turns", turns)
	out.set("gnosh_prompt_tokens", prompt)
	out.set("gnosh_generated", generated)
	return out
}
