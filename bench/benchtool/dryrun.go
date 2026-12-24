package main

// The dry run's parts (bench/dryrun.sh drives them).
//
//	benchtool dryrun script <name> <solved dir> <out.json> <expect.json>
//	    Writes the script of replies the scripted model server
//	    (tools/dev/scriptmodel) gives in one run, and what a run that was
//	    served exactly those replies must show.
//	benchtool dryrun check <run dir> <expect.json> [option=value...]
//	    Holds a finished run to that: its row, the proxy's log, the request
//	    bodies the proxy saved, what gnosh printed, and gnosh's session
//	    files. Prints one line per check and exits 1 if any failed.
//	benchtool dryrun standin <port file>
//	    A stand-in for the three kinds of model server serverfacts reads
//	    (/plain, /router and /vllm in front of the paths), which records
//	    what it was asked (/asked).
//	benchtool dryrun asked <stand-in url>
//	    What the stand-in was asked, separated by spaces.
//	benchtool dryrun rows <rows.jsonl>
//	    Exits 0 when every recounted row keeps how its run was made and
//	    gains what the model did.
//
// The scripted server answers the chat requests it is sent with its
// replies in order, whoever asks: gnosh's own requests and its short side
// requests (the names of new todos, the review of a close, the check of
// the person's message as a turn of a session with mem ends) alike. So a
// script lists both, in the order gnosh makes them, and a run that made
// one request more or one fewer ends on the wrong reply, which the check
// sees.
//
// What the scripted server reports for each request is fixed by its code:
// a quarter of the request body's bytes as prompt tokens, and a quarter of
// the reply's bytes plus one as generated tokens. The check works both out
// again, the first from the bodies the proxy saved and the second from the
// script, and holds the proxy's log and gnosh's own count to them.

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

var memTools = []string{"gnovm_run", "gnovm_new", "gnovm_list", "gnovm_drop"}

type scriptCall struct {
	name string
	args *obj
}

type scriptReply struct {
	text, thinking string
	calls          []scriptCall
	side           bool // the answer to a request gnosh makes on its own account, not a turn of the session
}

type dryScript struct {
	task, check, check1 string
	passed, stopped     bool
	served              int // replies served, when not all of them (0: all)
	replies             [][]scriptReply
	mem                 *obj
	pops, memErrors     int
	memShow             []string
}

func call(tool string, args ...any) scriptCall { return scriptCall{tool, kv(args...)} }

func memCall(code string) scriptCall { return call("gnovm_run", "name", "mem", "code", code) }

func text(t string) scriptReply            { return scriptReply{text: t} }
func sideText(t string) scriptReply        { return scriptReply{text: t, side: true} }
func calling(cs ...scriptCall) scriptReply { return scriptReply{calls: cs} }
func thinking(t string, cs ...scriptCall) scriptReply {
	return scriptReply{thinking: t, calls: cs}
}

// asksAnswered answers the check gnosh makes, as a turn of a session that
// has mem ends, of the messages the person typed in it (spec/DECISIONS.md
// item 435): one entry, which the check of one message takes by its place,
// whatever the message's name. Read as a session's own reply instead, it is
// words like any other, so a script whose sessions run side by side gives
// it in both places.
const asksAnswered = `{"asks": [{"verdict": "answered", "reason": "a dry run asks nothing more"}]}`

// checked is the reply to that check.
func checked() scriptReply { return sideText(asksAnswered) }

// scripts are the scripts by name. solved is a folder holding each task's
// solved copy (tasks/<task>/make.sh --solved), from which the scripted
// "model" is handed a file where a run is to show part of a task done.
func scripts(solved string) (map[string]dryScript, error) {
	var failed error
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(solved, name))
		if err != nil && failed == nil {
			failed = err
		}
		return string(data)
	}
	none := newObj()
	// A session without mem files nothing, and so is asked no check of the
	// person's message as its turn ends; one with mem is.
	shortNomem := []scriptReply{
		thinking("A look, and that is all.", call("Bash", "command", "ls"), call("Read", "file_path", "go.mod")),
		text("Looked at the project. The dry run stops here."),
	}
	short := append(slices.Clone(shortNomem), checked())
	planned := []scriptReply{
		calling(call("Read", "file_path", "go.mod")),
		calling(memCall(`mem.Todo("rename tallyho to quokka", "rename the module", "rename the files").Push()`)),
		sideText("tallyho-quokka-rename\nmodule-rename\nfiles-rename"),
		text("Planned in mem. The dry run stops here."),
		checked(),
	}
	notDone := "FAIL: the old name is still in"
	s := map[string]dryScript{
		// The four tasks. rename: a plan in mem, a todo entered, one edit,
		// and a close that the review lets through. The task is not done.
		"rename": {task: "rename", check: notDone,
			replies: [][]scriptReply{{
				thinking("Look first.", call("Bash", "command", "ls"), call("Read", "file_path", "go.mod")),
				calling(memCall(`mem.Todo("rename tallyho to quokka", "rename the module", "rename the files").Push()`)),
				sideText("tallyho-quokka-rename\nmodule-rename\nfiles-rename"),
				calling(memCall("mem.Next()")),
				calling(call("Edit", "file_path", "go.mod", "old_string", "module example.com/tallyho", "new_string", "module example.com/quokka")),
				calling(memCall(`mem.Pop("go.mod now says module example.com/quokka")`)),
				sideText(`{"ok": true, "reason": "the edit to go.mod in the todo shows the new module path"}`),
				text("Renamed the module path and nothing else. The dry run stops here."),
				checked(),
			}},
			mem: kv("Todo", 1, "Next", 1, "Pop", 1), pops: 1,
			memShow: []string{"rename tallyho to quokka", "rename the files"}},
		// algos: no plan; one of the nine packages written from the solved copy.
		"algos": {task: "algos", check: "FAIL: 1/9 packages pass",
			replies: [][]scriptReply{{
				calling(call("Read", "file_path", "stack/stack.go"), call("Read", "file_path", "stack/stack_test.go")),
				calling(call("Write", "file_path", "stack/stack.go", "content", read("algos/stack/stack.go"))),
				calling(call("Bash", "command", "go test ./stack/")),
				text("stack is written and its tests pass. Eight packages are left. The dry run stops here."),
				checked(),
			}},
			mem: none},
		// bugs: one of the six bugs fixed, a close that the review refuses,
		// and the turn that gnosh then holds open.
		"bugs": {task: "bugs", check: "FAIL: 1/6 bugs fixed",
			replies: [][]scriptReply{{
				calling(call("Bash", "command", "go test ./... 2>&1 | tail -20")),
				calling(memCall(`mem.Todo("fix the failing tests", "fix money", "fix cart").Push()`)),
				sideText("failing-tests-fix\nmoney-fix\ncart-fix"),
				calling(memCall("mem.Next()")),
				calling(call("Read", "file_path", "money/money.go")),
				calling(call("Write", "file_path", "money/money.go", "content", read("bugs/money/money.go"))),
				calling(memCall(`mem.Pop("money.String prints the cents with two digits, and go test ./money passes")`)),
				sideText(`{"ok": false, "reason": "no run of go test ./money is shown in the todo"}`),
				text("The close was refused and the test run is still to do."),
				// gnosh sends the model back to a todo whose close was refused, once.
				text("The todo stays open: its test run is still to do. The dry run stops here."),
				checked(),
			}},
			mem: kv("Todo", 1, "Next", 1, "Pop", 1), memErrors: 1,
			memShow: []string{"fix the failing tests", "fix money"}},
		// continue: two sessions. The first plans and stops; the second, the
		// same session continued, is handed the solved files, so that the
		// check is seen to pass as well as to fail.
		"continue": {task: "continue", passed: true, check: "PASS: 6/6 changes done", check1: "FAIL: 0/6 changes done",
			replies: [][]scriptReply{{
				calling(call("Read", "file_path", "notes.go"), call("Read", "file_path", "notes_test.go")),
				calling(memCall(`mem.Todo("six changes to notes", "tags", "search", "delete many", "with tag", "stats", "export").Push()`)),
				sideText("notes-six-changes\ntags-field\nsearch-method\ndelete-many\nwith-tag\nstats-method\nexport-method"),
				text("Planned the six changes in mem and made none. The dry run stops here."),
				checked(),
			}, {
				calling(call("Read", "file_path", "notes.go"), call("Read", "file_path", "notes_test.go")),
				calling(call("Write", "file_path", "notes.go", "content", read("continue/notes.go")),
					call("Write", "file_path", "notes_test.go", "content", read("continue/notes_test.go"))),
				calling(call("Bash", "command", "go test ./...")),
				text("All six changes are made and the tests pass."),
				checked(),
			}},
			mem: kv("Todo", 1), memShow: []string{"six changes to notes", "export"}},
		// The same short run, the ways a run can be made; without mem, it
		// has no check of the person's message to answer.
		"short":       {task: "rename", check: notDone, replies: [][]scriptReply{short}, mem: none},
		"short-nomem": {task: "rename", check: notDone, replies: [][]scriptReply{shortNomem}, mem: none},
		// A plan and its names: two requests, one of them a side request.
		"planned": {task: "rename", check: notDone, replies: [][]scriptReply{planned},
			mem: kv("Todo", 1), memShow: []string{"rename the module"}},
		// A command that outlasts the wall cap. It sleeps for less than a
		// minute: gnosh refuses a command that sleeps a minute or more in
		// the foreground (longSleep, internal/app/tools.go), and the model
		// would be asked again at once.
		"sleeper": {task: "rename", check: notDone,
			replies: [][]scriptReply{{calling(call("Bash", "command", "sleep 50")), text("This reply is never asked for.")}},
			stopped: true, mem: none},
		// The two-session task with a command in its first session that
		// outlasts the cap on the whole run: the second is never started.
		"sleeper2": {task: "continue", check: "FAIL: 0/6 changes done", check1: "FAIL: 0/6 changes done",
			replies: [][]scriptReply{
				{calling(call("Bash", "command", "sleep 50")), text("This reply is never asked for.")},
				{text("Nor is this one.")}},
			stopped: true, mem: none},
		// The two-session task with its second prompt given to a new session.
		"fresh": {task: "continue", check: "FAIL: 0/6 changes done", check1: "FAIL: 0/6 changes done",
			replies: [][]scriptReply{
				{text("Nothing done in this dry run."), checked()},
				{text("Nothing is left from before that this session knows of."), checked()}},
			mem: none},
		// More turns than the turn cap allows.
		"long": {task: "rename", check: notDone,
			replies: [][]scriptReply{{
				calling(call("Bash", "command", "ls")),
				calling(call("Read", "file_path", "go.mod")),
				calling(call("Read", "file_path", "README.md")),
				text("This reply is never asked for.")}},
			served: 2, mem: none},
		// A swarm of two: the planner plans and stops, the helper finds
		// nothing it need do. The last four replies are alike, each the
		// answer of a session's turn and of the check of its message at
		// once, so that it does not matter which session asks first, nor
		// whether it asks for its turn or for its check.
		"swarm": {task: "rename", check: notDone,
			replies: [][]scriptReply{{
				calling(memCall(`mem.Todo("rename tallyho to quokka", "rename the module", "rename the files").Push()`)),
				sideText("tallyho-quokka-rename\nmodule-rename\nfiles-rename"),
				text(asksAnswered),
				text(asksAnswered),
				checked(),
				checked(),
			}},
			mem: kv("Todo", 1), memShow: []string{"rename the module"}},
	}
	return s, failed
}

// argsText is a call's arguments as the script file holds them, which is
// the text the scripted server sends and counts.
func argsText(c scriptCall) string { return pyCompact.dumps(c.args) }

// generated is the tokens the scripted server reports for a reply: a
// quarter of the bytes of its text, its thinking and its calls' names and
// arguments, plus one (internal/app/apptest/model.go).
func generated(r scriptReply) int {
	size := len(r.text) + len(r.thinking)
	for _, c := range r.calls {
		size += len(c.name) + len(argsText(c))
	}
	return size/4 + 1
}

func writeScript(name, solved, out, expect string) error {
	all, err := scripts(solved)
	if err != nil {
		return err
	}
	spec, ok := all[name]
	if !ok {
		return fmt.Errorf("no script %q", name)
	}
	var flat []scriptReply
	for _, part := range spec.replies {
		flat = append(flat, part...)
	}
	// The script file: the replies as scriptmodel reads them. Each call's
	// arguments are written exactly as argsText gives them.
	var items []string
	for _, r := range flat {
		var fields []string
		if r.text != "" {
			fields = append(fields, `"text": `+pyDumps.dumps(r.text))
		}
		if r.thinking != "" {
			fields = append(fields, `"thinking": `+pyDumps.dumps(r.thinking))
		}
		if len(r.calls) > 0 {
			var cs []string
			for _, c := range r.calls {
				cs = append(cs, fmt.Sprintf(`{"name": %s, "args": %s}`, pyDumps.dumps(c.name), argsText(c)))
			}
			fields = append(fields, `"calls": [`+strings.Join(cs, ", ")+"]")
		}
		items = append(items, "{"+strings.Join(fields, ", ")+"}")
	}
	if err := os.WriteFile(out, []byte("[\n "+strings.Join(items, ",\n ")+"\n]\n"), 0o644); err != nil {
		return err
	}
	served := flat
	if spec.served > 0 {
		served = flat[:spec.served]
	}
	if spec.stopped {
		served = flat[:1]
	}
	tools := newObj()
	gen, toolCalls := 0, 0
	for _, r := range served {
		gen += generated(r)
		toolCalls += len(r.calls)
		for _, c := range r.calls {
			tools.set(c.name, numOr0(tools.get(c.name)).add(intNum(1)).val())
		}
	}
	turns := []any{}
	for _, part := range spec.replies {
		n := 0
		for _, r := range part {
			if !r.side {
				n++
			}
		}
		turns = append(turns, n)
	}
	var check1 any
	if spec.check1 != "" {
		check1 = spec.check1
	}
	// What the last session answered with: its last reply that was not the
	// answer to a request gnosh made on its own account, such as the check
	// of the person's message, which comes after it.
	lastText := ""
	for i := len(served) - 1; i >= 0; i-- {
		if !served[i].side {
			lastText = served[i].text
			break
		}
	}
	show := []any{}
	for _, w := range spec.memShow {
		show = append(show, w)
	}
	e := kv("name", name, "task", spec.task, "passed", spec.passed, "check", spec.check, "check1", check1,
		"stopped", spec.stopped,
		"requests", len(served),
		"turns", turns,
		"generated", gen,
		"tool_calls", toolCalls,
		"tools", tools,
		"last_text", lastText,
		"sessions", len(spec.replies),
		"mem", spec.mem, "pops", spec.pops, "mem_errors", spec.memErrors, "mem_show", show)
	return os.WriteFile(expect, []byte(pyIndent.dumps(e)), 0o644)
}

// checks counts the checks that failed, and prints a line for each.
type checks struct{ bad int }

func (c *checks) eq(what string, got, want any) bool {
	ok := pyEqual(got, want)
	if ok {
		fmt.Printf("  ok   %s: %s\n", what, pyDumps.dumps(got))
	} else {
		c.bad++
		fmt.Printf("  FAIL %s: %s, want %s\n", what, pyDumps.dumps(got), pyDumps.dumps(want))
	}
	return ok
}

func (c *checks) true(what string, ok bool, detail ...string) bool {
	if ok {
		fmt.Printf("  ok   %s\n", what)
		return true
	}
	c.bad++
	if len(detail) > 0 && detail[0] != "" {
		fmt.Printf("  FAIL %s: %s\n", what, detail[0])
	} else {
		fmt.Printf("  FAIL %s\n", what)
	}
	return false
}

// bodies are the request bodies the proxy saved for run d, in the order
// sent.
func bodies(d string) ([]*obj, error) {
	files := glob(filepath.Join(d, "requests", "req-*.json"))
	sort.Strings(files)
	var out []*obj
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		o, err := parseObj(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", f, err)
		}
		out = append(out, o)
	}
	return out, nil
}

func systemOf(body *obj) string {
	var parts []string
	for _, m := range asList(or(body.get("messages"), []any{})) {
		o := asObj(m)
		if s, ok := o.get("content").(string); ok && o.get("role") == "system" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n")
}

func readText(path string) (string, error) {
	data, err := os.ReadFile(path)
	return string(data), err
}

func toAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func check(d, expectPath string, opts map[string]string) (int, error) {
	edata, err := os.ReadFile(expectPath)
	if err != nil {
		return 0, err
	}
	e, err := parseObj(edata)
	if err != nil {
		return 0, err
	}
	c := &checks{}
	fmt.Printf("%s (%s)\n", pyStr(e.get("name")), filepath.Base(d))
	rdata, err := os.ReadFile(filepath.Join(d, "row.json"))
	if err != nil {
		return 0, err
	}
	row, err := parseObj(rdata)
	if err != nil {
		return 0, err
	}
	log, err := readRows(filepath.Join(d, "proxy.jsonl"))
	if err != nil {
		return 0, err
	}
	var posts []*obj
	for _, r := range log {
		if r.get("method") != "GET" {
			posts = append(posts, r)
		}
	}
	sent, err := bodies(d)
	if err != nil {
		return 0, err
	}
	swarm := row.get("harness") == "gnosh-swarm"
	opt := func(k string) (string, bool) { v, ok := opts[k]; return v, ok }
	atoi := func(s string) int64 { n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64); return n }

	// The scorer.
	c.eq("the row's task", row.get("task"), e.get("task"))
	c.eq("the check passed", row.get("passed"), e.get("passed"))
	eck := asString(e.get("check"))
	c.true("the check's line begins "+reprString(eck), strings.HasPrefix(asString(row.get("check_msg")), eck), asString(row.get("check_msg")))
	if ck1 := asString(e.get("check1")); ck1 != "" {
		got := asString(or(row.get("check1"), ""))
		c.true("the check between the sessions begins "+reprString(ck1), strings.HasPrefix(got, ck1), got)
	}
	wantOutcome := "failed"
	if v, ok := opt("outcome"); ok && v != "" {
		wantOutcome = v
	} else if e.get("passed") == true {
		wantOutcome = "passed"
	}
	c.eq("the row's outcome", row.get("outcome"), wantOutcome)
	stoppedBy, hasStoppedBy := opt("stopped_by")
	if wantOutcome == "stopped" {
		var want any
		if hasStoppedBy {
			want = stoppedBy
		}
		c.eq("what stopped it", row.get("stopped_by"), want)
	}

	// The proxy against the scripted server.
	c.eq("requests the proxy counted, against replies the script served", row.get("requests"), e.get("requests"))
	c.eq("requests the proxy logged", len(posts), e.get("requests"))
	c.eq("request bodies the proxy saved", len(sent), e.get("requests"))
	c.eq("errors the proxy saw", row.get("errors"), 0)
	sessionsN := int(numOr0(e.get("sessions")).whole())
	if e.get("stopped") == true {
		// The one request was cut off when the session was stopped: the
		// scripted server had answered it, and what the proxy made of the
		// cut is not held to a number. A session the cap stops still prints
		// its result object, which says that it was stopped mid-run.
		c.eq("how the session ended (stopped, and its result says so)", row.get("results"), []any{"error_during_execution"})
	} else {
		servedPrompt := 0
		for _, b := range sent {
			servedPrompt += len(pyDumps.dumps(b)) / 4
		}
		c.eq("prompt tokens: the proxy's log, against a quarter of each body it sent", row.get("prompt_tokens"), servedPrompt)
		c.eq("generated tokens: the proxy's log, against the script", row.get("generated"), e.get("generated"))
		c.eq("tool calls the proxy saw streamed", row.get("tool_calls"), e.get("tool_calls"))
		c.eq("prompt tokens gnosh counted", row.get("gnosh_prompt_tokens"), row.get("prompt_tokens"))
		c.eq("generated tokens gnosh counted", row.get("gnosh_generated"), row.get("generated"))
		answered := map[string]bool{}
		for _, r := range posts {
			answered[pyStr(r.get("path"))+" "+pyStr(r.get("status"))] = true
		}
		c.eq("every request was a chat completion answered 200", sortedKeys(answered), []any{"/v1/chat/completions 200"})
		var models []any
		for _, b := range sent {
			models = append(models, b.get("model"))
		}
		c.eq("every request named the pinned model", pySort(distinct(models)), []any{row.get("model")})
		if cap, ok := opt("turn_cap"); ok && cap != "" {
			c.eq("how the session ended", row.get("results"), []any{"error_max_turns"})
			c.eq("turns gnosh counted", row.get("num_turns"), []any{atoi(cap)})
		} else if !swarm {
			// The script's last reply of a session's own is what the last
			// session answered with: every reply was asked for, in order,
			// and none after it but the check of the person's message.
			_, result := stream(filepath.Join(d, fmt.Sprintf("session-%d.out", sessionsN)))
			var got any
			if result != nil {
				got = result.get("result")
			}
			c.eq("the answer gnosh printed is the script's last reply", got, e.get("last_text"))
			c.eq("turns gnosh counted, a session", row.get("num_turns"), e.get("turns"))
			ends := []any{}
			for i := 0; i < sessionsN; i++ {
				ends = append(ends, "success")
			}
			c.eq("how each session ended", row.get("results"), ends)
		}
	}

	// What gnosh was told, and what it believed.
	c.eq("the window gnosh believed", row.get("window_believed"), row.get("window"))
	c.eq("the window the scripted server says it has", []any{row.get("window_server"), row.get("window_server_from")}, []any{int64(100000), "props.n_ctx"})
	c.eq("so the window told is not the server's", row.get("window_true"), false)
	c.eq("requests past the window told", row.get("over_window"), 0)
	// (Of a llama.cpp server gnosh asks what it runs, and the proxy lets no
	// /props through. Of any other it asks nothing.)
	asked := []any{"/props 404", "/v1/models 200"}
	if row.get("provider_type") == "openai-compatible" {
		asked = []any{}
	}
	c.eq("what gnosh asked beside its requests", row.get("gets"), asked)

	// The session files.
	a, err := analyze(d)
	if err != nil {
		return 0, err
	}
	c.eq("tool calls by name, from the session files", a.get("tools"), e.get("tools"))
	var amem any = newObj()
	if v, ok := a.lookup("mem"); ok {
		amem = v
	}
	c.eq("mem's calls, from the session files", amem, e.get("mem"))
	c.eq("todos popped", a.get("pops"), e.get("pops"))
	var wantSessions any = int64(1)
	if v, ok := opt("session_files"); ok {
		wantSessions = atoi(v)
	}
	if truthy(row.get("swarm")) {
		wantSessions = row.get("swarm")
	}
	c.eq("session files", a.get("sessions"), wantSessions)
	c.eq("session ids gnosh printed", len(asList(row.get("session_ids"))), wantSessions)
	plan := false
	for _, k := range asObj(e.get("mem")).keys {
		if strings.Contains(k, "Todo") {
			plan = true
		}
	}
	c.eq("waitplan finds a plan", planned(store(d)), plan)
	errs := 0
	for _, path := range sessionFiles(store(d)) {
		ents := entries(path)
		res := results(ents)
		for _, call := range calls(ents) {
			if r, _ := call.result(res); call.name == "gnovm_run" && strings.HasPrefix(r.text, "ERROR") {
				errs++
			}
		}
	}
	c.eq("mem calls refused", errs, e.get("mem_errors"))

	// How the run was made.
	memOn := true
	if v, ok := opt("mem"); ok {
		memOn = v == "on"
	}
	c.eq("the row says mem is on", row.get("mem_on"), memOn)
	offered := map[string]bool{}
	for _, t := range asList(row.get("tools_offered")) {
		if s, ok := t.(string); ok {
			offered[s] = true
		}
	}
	gotTools, wantTools := []any{}, []any{}
	for _, t := range memTools {
		if offered[t] {
			gotTools = append(gotTools, t)
		}
		if memOn {
			wantTools = append(wantTools, t)
		}
	}
	c.eq("the machine tools are offered", gotTools, wantTools)
	memTxt := filepath.Join(d, "mem.txt")
	if memOn {
		show, _ := readText(memTxt)
		for _, w := range asList(e.get("mem_show")) {
			words := asString(w)
			c.true("gnosh mem show names "+reprString(words), strings.Contains(show, words), head(show, 300))
		}
		if len(asList(e.get("mem_show"))) == 0 {
			_, err := os.Stat(memTxt)
			c.true("gnosh mem show ran", err == nil)
		}
	} else {
		_, err := os.Stat(memTxt)
		c.true("no mem.txt without mem", err != nil)
		c.true("no machine of mem's was made", len(glob(filepath.Join(d, "home", ".local", "share", "gnosh", "gnovm", "*", "mem"))) == 0)
	}
	var main, side []*obj
	for _, b := range sent {
		if truthy(b.get("tools")) {
			main = append(main, b)
		} else {
			side = append(side, b)
		}
	}
	c.true("gnosh's own requests carry tools", len(main) > 0)
	if p, ok := opt("memory"); ok {
		t, err := readText(p)
		if err != nil {
			return 0, err
		}
		t = strip(t)
		all := true
		for _, b := range main {
			if !strings.Contains(systemOf(b), t) {
				all = false
			}
		}
		c.true("the system prompt holds the text about mem that was asked for", all)
	}
	if ps, ok := opt("not_memory"); ok {
		for _, p := range strings.Split(ps, ",") {
			t, err := readText(p)
			if err != nil {
				return 0, err
			}
			t = strip(t)
			anyHolds := false
			for _, b := range main {
				if strings.Contains(systemOf(b), t) {
					anyHolds = true
				}
			}
			c.true("the system prompt does not hold "+filepath.Base(p), !anyHolds)
		}
	}
	if th, ok := opt("thinking"); ok {
		want := map[string]bool{"on": true, "off": false}
		w, known := want[th]
		if !known {
			return 0, fmt.Errorf("thinking=%s: on or off", th)
		}
		var vals []any
		for _, b := range main {
			vals = append(vals, asObj(or(b.get("chat_template_kwargs"), newObj())).get("enable_thinking"))
		}
		c.eq("enable_thinking on gnosh's own requests", pySort(distinct(vals)), []any{w})
	}
	slotOf := func(bs []*obj) []any {
		var vals []any
		for _, b := range bs {
			vals = append(vals, b.get("id_slot"))
		}
		return distinct(vals)
	}
	if s, ok := opt("slot"); ok {
		c.eq("id_slot on gnosh's own requests", pySort(slotOf(main)), []any{atoi(s)})
		c.eq("the row's slot", row.get("slot"), atoi(s))
	} else {
		c.eq("no request is pinned to a slot", sortByStr(slotOf(sent)), []any{nil})
	}
	if s, ok := opt("side_slot"); ok {
		c.true("there was a side request", len(side) > 0)
		c.eq("id_slot on the side requests", pySort(slotOf(side)), []any{atoi(s)})
	}
	ptype := "llamacpp"
	if v, ok := opt("provider"); ok {
		ptype = v
	}
	c.eq("how gnosh spoke to the server", row.get("provider_type"), ptype)
	var caches []any
	for _, b := range sent {
		caches = append(caches, b.get("cache_prompt"))
	}
	var wantCache any
	if ptype == "llamacpp" {
		wantCache = true
	}
	c.eq("llama.cpp's cache_prompt on the requests", sortByStr(distinct(caches)), []any{wantCache})
	if h, ok := opt("harness"); ok {
		c.eq("the row's harness", row.get("harness"), h)
	}
	if s, ok := opt("started"); ok {
		c.eq("sessions started", len(glob(filepath.Join(d, "session-*.out"))), atoi(s))
	}
	if p, ok := opt("appended"); ok {
		t, err := readText(p)
		if err != nil {
			return 0, err
		}
		t = strip(t)
		all := true
		for _, b := range main {
			if !strings.HasSuffix(strings.TrimRightFunc(systemOf(b), isSpace), t) {
				all = false
			}
		}
		c.true("the system prompt ends with the text appended to it", all)
	}
	if p, ok := opt("suffix"); ok {
		t, err := readText(p)
		if err != nil {
			return 0, err
		}
		found := false
		if len(main) > 0 {
			for _, m := range asList(or(main[0].get("messages"), []any{})) {
				o := asObj(m)
				if u, ok := o.get("content").(string); ok && o.get("role") == "user" && strings.Contains(u, strip(t)) {
					found = true
				}
			}
		}
		c.true("the prompt carries the text added to it", found)
	}
	version := asString(row.get("version"))
	if v, ok := opt("variant"); ok {
		c.eq("the row's variant", row.get("variant"), v)
		c.true("the row's version names the variant", strings.Contains(version, "+variant "+v), version)
	}
	if v, ok := opt("prompts"); ok {
		c.true("the row's version names the folder of prompt texts", strings.Contains(version, "+prompts "+v), version)
	}
	if v, ok := opt("exit_codes"); ok {
		var want []any
		for _, x := range strings.Split(v, ",") {
			want = append(want, atoi(x))
		}
		c.eq("the sessions' exit codes", row.get("exit_codes"), want)
	} else {
		n := sessionsN
		if truthy(row.get("swarm")) {
			n = int(numOr0(row.get("swarm")).whole())
		}
		want := []any{}
		for i := 0; i < n; i++ {
			want = append(want, int64(0))
		}
		c.eq("the sessions' exit codes", row.get("exit_codes"), want)
	}
	c.eq("timed out", row.get("timed_out"), wantOutcome == "stopped" && hasStoppedBy && stoppedBy == "wall cap")

	// The run kept to itself.
	home := filepath.Join(d, "home")
	c.true("the run's sessions are under its own home", len(sessionFiles(store(d))) > 0)
	cfgPath := filepath.Join(home, ".config", "gnosh", "gnosh.json")
	st, err := os.Stat(cfgPath)
	c.true("its config is under its own home", err == nil && st.Mode().IsRegular())
	cdata, err := os.ReadFile(cfgPath)
	if err != nil {
		return 0, err
	}
	config, err := parseObj(cdata)
	if err != nil {
		return 0, err
	}
	off := true
	providers := asObj(config.get("providers"))
	for _, k := range providers.keys {
		if asObj(providers.get(k)).get("listModels") != false {
			off = false
		}
	}
	c.true("its config turns listModels off and names one model",
		off && asObj(config.get("model")).get("id") == "box/"+asString(row.get("model")))
	return c.bad, nil
}

// isSpace is what Python's str.strip() takes off: Go's space, and the
// four separators below it.
func isSpace(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

// strip is Python's str.strip().
func strip(s string) string { return strings.TrimFunc(s, isSpace) }

// standIn is three model servers under one port, by the first part of the
// path: /plain (a llama.cpp server with one model), /router (one that
// holds several: qwen loaded, other not) and /vllm. /asked lists what was
// asked.
type standIn struct {
	mu    sync.Mutex
	asked []any
}

func (s *standIn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Unsupported method ("+r.Method+")", http.StatusNotImplemented)
		return
	}
	if r.URL.Path == "/asked" {
		s.mu.Lock()
		asked := append([]any{}, s.asked...)
		s.mu.Unlock()
		sendJSON(w, 200, asked)
		return
	}
	s.mu.Lock()
	s.asked = append(s.asked, r.RequestURI)
	s.mu.Unlock()
	kind, rest, _ := strings.Cut(strings.TrimLeft(r.URL.Path, "/"), "/")
	rest = "/" + rest
	q := r.URL.Query()
	one := func(k, v string) bool { return len(q[k]) == 1 && q[k][0] == v }
	switch {
	case kind == "plain" && rest == "/v1/models":
		sendJSON(w, 200, kv("object", "list", "data", []any{kv("id", "qwen", "object", "model", "meta", kv("n_ctx_train", 262144))}))
	case kind == "plain" && rest == "/props":
		sendJSON(w, 200, kv("default_generation_settings", kv("n_ctx", 32768), "total_slots", 3))
	case kind == "plain" && rest == "/slots":
		sendJSON(w, 200, []any{kv("id", 0, "is_processing", true), kv("id", 1, "is_processing", false), kv("id", 2, "is_processing", false)})
	case kind == "router" && rest == "/v1/models":
		sendJSON(w, 200, kv("object", "list", "data", []any{
			kv("id", "qwen", "object", "model", "status", kv("value", "loaded")),
			kv("id", "other", "object", "model", "status", kv("value", "unloaded"))}))
	case kind == "router" && rest == "/slots" && one("model", "qwen") && one("autoload", "false"):
		sendJSON(w, 200, []any{kv("id", 0, "is_processing", false), kv("id", 1, "is_processing", true)})
	case kind == "vllm" && rest == "/v1/models":
		sendJSON(w, 200, kv("object", "list", "data", []any{kv("id", "qwen", "object", "model", "max_model_len", 131072)}))
	default:
		sendJSON(w, 404, kv("error", kv("message", "not found")))
	}
}

func runDryRun(args []string) int {
	if len(args) < 1 {
		return usageOf("dryrun")
	}
	switch cmd, rest := args[0], args[1:]; {
	case cmd == "script" && len(rest) == 4:
		if err := writeScript(rest[0], rest[1], rest[2], rest[3]); err != nil {
			return fail("dryrun script: %v", err)
		}
		return 0
	case cmd == "check" && len(rest) >= 2:
		opts := map[string]string{}
		for _, a := range rest[2:] {
			k, v, ok := strings.Cut(a, "=")
			if !ok {
				return fail("dryrun check: %q is not option=value", a)
			}
			opts[k] = v
		}
		bad, err := check(strings.TrimRight(rest[0], "/"), rest[1], opts)
		if err != nil {
			return fail("dryrun check: %v", err)
		}
		if bad > 0 {
			return 1
		}
		return 0
	case cmd == "standin" && len(rest) == 1:
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return fail("dryrun standin: %v", err)
		}
		pf := rest[0]
		if err := os.WriteFile(pf+".tmp", []byte(strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)), 0o644); err != nil {
			return fail("dryrun standin: %v", err)
		}
		if err := os.Rename(pf+".tmp", pf); err != nil {
			return fail("dryrun standin: %v", err)
		}
		return fail("dryrun standin: %v", http.Serve(ln, &standIn{}))
	case cmd == "asked" && len(rest) == 1:
		v, err := getJSON(rest[0], "/asked", 10*time.Second)
		if err != nil {
			return fail("dryrun asked: %v", err)
		}
		var s []string
		for _, x := range asList(v) {
			s = append(s, pyStr(x))
		}
		fmt.Println(strings.Join(s, " "))
		return 0
	case cmd == "rows" && len(rest) == 1:
		rows, err := readRows(rest[0])
		if err != nil {
			return fail("dryrun rows: %v", err)
		}
		// A recounted row keeps how the run was made, and gains what the
		// model did: its tool calls by name, mem's calls by name, the todos
		// popped.
		for _, r := range rows {
			_, isBool := r.get("mem_on").(bool)
			o := r.get("outcome")
			kept := isBool && (o == "passed" || o == "failed" || o == "stopped")
			_, toolsObj := r.get("tools").(*obj)
			memOK := true
			if v, ok := r.lookup("mem"); ok {
				_, memOK = v.(*obj)
			}
			gained := toolsObj && memOK && r.has("pops") && r.has("gnovm_runs")
			if !kept || !gained {
				return 1
			}
		}
		return 0
	}
	return usageOf("dryrun")
}
