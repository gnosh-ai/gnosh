package main

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The call of the patch tool as a model wrote it: no space after the colon,
// where the proxy would put one.
const patchArgs = `{"input":"*** Begin Patch\n*** Add File: a.txt\n+“hello”\n*** End Patch"}`

const patchInput = "*** Begin Patch\n*** Add File: a.txt\n+“hello”\n*** End Patch"

// TestCodexTools plays Codex on one side of the proxy and a server that
// takes only functions on the other: a turn with a call of the patch tool,
// which is free text under a grammar, and one of a tool in a namespace, and
// the request after it, which tells of both.
func TestCodexTools(t *testing.T) {
	str := func(s string) string { return pyDumpsText.dumps(s) }
	patchCall := func(args, status string) string {
		return `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"apply_patch","arguments":` + str(args) + `,"status":"` + status + `"}`
	}
	agentCall := `{"type":"function_call","id":"fc_2","call_id":"call_2","name":"agents__spawn_agent","arguments":"{\"message\":\"look\"}","status":"completed"}`
	events := []string{
		`{"type":"response.created","response":{"id":"r1","status":"in_progress","output":[]}}`,
		`{"type":"response.output_item.added","output_index":0,"item":` + patchCall("", "in_progress") + `}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":0,"delta":"{\"input\""}`,
		`{"type":"response.function_call_arguments.done","item_id":"fc_1","output_index":0,"arguments":` + str(patchArgs) + `}`,
		`{"type":"response.output_item.done","output_index":0,"item":` + patchCall(patchArgs, "completed") + `}`,
		`{"type":"response.function_call_arguments.delta","item_id":"fc_2","output_index":1,"delta":"{"}`,
		`{"type":"response.output_item.done","output_index":1,"item":` + agentCall + `}`,
		`{"type":"response.completed","response":{"id":"r1","status":"completed","output":[` + patchCall(patchArgs, "completed") + `,` + agentCall + `],"usage":{"input_tokens":100,"output_tokens":20}}}`,
	}
	var asked []*obj
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		o, err := parseObj(data)
		if err != nil {
			t.Error(err)
		}
		asked = append(asked, o)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range events {
			v, _ := parseObj([]byte(e))
			_, _ = io.WriteString(w, "event: "+asString(v.get("type"))+"\ndata: "+e+"\n\n")
		}
	}))
	defer up.Close()

	dir := t.TempDir()
	words := filepath.Join(dir, "words")
	if err := os.WriteFile(words, []byte("Use the `apply_patch` tool to edit files."), 0o644); err != nil {
		t.Fatal(err)
	}
	proxy := startProxy(t, dir, up.URL, "--patch-text", words)
	ask := func(body string) []*obj {
		t.Helper()
		resp, err := http.Post(proxy+"/v1/responses", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var got []*obj
		name, blank := "", true
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			switch line := sc.Text(); {
			case line == "":
				if blank {
					t.Error("two empty lines running")
				}
				blank = true
			case strings.HasPrefix(line, "event: "):
				name, blank = line[7:], false
			default:
				o, err := parseObj([]byte(strings.TrimPrefix(line, "data: ")))
				if err != nil {
					t.Fatalf("%q: %v", line, err)
				}
				if name != asString(o.get("type")) {
					t.Errorf("event %s carries %v", name, o.get("type"))
				}
				got = append(got, o)
			}
		}
		return got
	}

	tools := `[{"type":"function","name":"exec_command","parameters":{"type":"object"}},` +
		`{"type":"custom","name":"apply_patch","description":"Edits files.","format":{"type":"grammar","syntax":"lark","definition":"start: begin_patch"}},` +
		`{"type":"custom","name":"note","description":"Takes a note.","format":{"type":"grammar","syntax":"lark","definition":"start: line"}},` +
		`{"type":"namespace","name":"agents","description":"Sub-agents.","tools":[{"type":"function","name":"spawn_agent","description":"Starts one.","parameters":{"type":"object"}}]}]`
	got := ask(`{"model":"m","stream":true,"tools":` + tools + `,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"go"}]}]}`)

	// The server was offered functions, and the patch tool in the words given.
	var names []string
	for _, v := range asList(asked[0].get("tools")) {
		o := asObj(v)
		if o.get("type") != "function" {
			t.Errorf("a tool of type %v reached the server", o.get("type"))
		}
		names = append(names, asString(o.get("name")))
	}
	if g := strings.Join(names, " "); g != "exec_command apply_patch note agents__spawn_agent" {
		t.Errorf("the server was offered %s", g)
	}
	offered := asList(asked[0].get("tools"))
	if g := asObj(offered[1]).get("description"); g != "Use the `apply_patch` tool to edit files." {
		t.Errorf("the patch tool is described as %q", g)
	}
	if g := asObj(offered[2]).get("description"); g != "Takes a note.\n\nThe text must follow this lark grammar:\nstart: line" {
		t.Errorf("the other free-text tool is described as %q", g)
	}

	// Codex got its own kinds back, and no piece of the patch call's arguments.
	var types []string
	for _, o := range got {
		types = append(types, strings.TrimPrefix(asString(o.get("type")), "response."))
	}
	if g := strings.Join(types, " "); g != "created output_item.added output_item.done function_call_arguments.delta output_item.done completed" {
		t.Errorf("Codex was sent %s", g)
	}
	whole := asList(asObj(got[5].get("response")).get("output"))
	for i, v := range []any{got[2].get("item"), whole[0]} {
		o := asObj(v)
		if o.get("type") != "custom_tool_call" || o.get("name") != "apply_patch" || o.get("call_id") != "call_1" || o.get("input") != patchInput || o.has("arguments") {
			t.Errorf("%d: the patch call came back as %s", i, pyDumpsText.dumps(o))
		}
	}
	for i, v := range []any{got[4].get("item"), whole[1]} {
		o := asObj(v)
		if o.get("type") != "function_call" || o.get("name") != "spawn_agent" || o.get("namespace") != "agents" || o.get("arguments") != `{"message":"look"}` {
			t.Errorf("%d: the namespace's call came back as %s", i, pyDumpsText.dumps(o))
		}
	}

	// The next request tells of both, and the server reads what it wrote.
	ask(`{"model":"m","stream":true,"tools":` + tools + `,"input":[` +
		`{"type":"custom_tool_call","call_id":"call_1","name":"apply_patch","input":` + str(patchInput) + `},` +
		`{"type":"custom_tool_call_output","call_id":"call_1","output":"Success"},` +
		`{"type":"custom_tool_call","call_id":"call_0","name":"apply_patch","input":"x"},` +
		`{"type":"function_call","call_id":"call_2","name":"spawn_agent","namespace":"agents","arguments":"{}"}]}`)
	var items []string
	for _, v := range asList(asked[1].get("input")) {
		items = append(items, pyDumpsText.dumps(v))
	}
	want := []string{
		`{"type": "function_call", "call_id": "call_1", "name": "apply_patch", "arguments": ` + str(patchArgs) + `}`,
		`{"type": "function_call_output", "call_id": "call_1", "output": "Success"}`,
		`{"type": "function_call", "call_id": "call_0", "name": "apply_patch", "arguments": "{\"input\": \"x\"}"}`,
		`{"type": "function_call", "call_id": "call_2", "name": "agents__spawn_agent", "arguments": "{}"}`,
	}
	same(t, "what the next request told", strings.Join(items, "\n"), strings.Join(want, "\n"))
}

// A model that writes the patch where the object belongs has written the
// patch, and so has one that gives it another name; any other arguments go to
// Codex as they are, for it to refuse.
func TestFreeText(t *testing.T) {
	for args, want := range map[string]string{
		patchArgs:         patchInput,
		patchInput:        patchInput,
		`{"patch":"x"}`:   "x",
		`{"input":["x"]}`: `{"input":["x"]}`,
		`{"a":"x","b":1}`: `{"a":"x","b":1}`,
		`{}`:              `{}`,
		``:                ``,
	} {
		if got := freeText(args); got != want {
			t.Errorf("freeText(%q) = %q, want %q", args, got, want)
		}
	}
}

// TestWithoutPlanTool: what Codex's instructions say of its plan tool is left
// out, and nothing else.
func TestWithoutPlanTool(t *testing.T) {
	const in = "# How you work\n\n## Planning\n\nYou have access to an `update_plan` tool.\n\n### Examples\n\n1. One\n\n" +
		"## Task execution\n\nKeep going.\n- Use the plan tool to explain.\n  In more words.\n- Fix the cause.\n\n" +
		"Progress visibility:\nIf update_plan is available, use it.\n\n# Tools\n\n## `update_plan`\n\nA tool.\n\n## Shell\n\nUse rg."
	const want = "# How you work\n\n## Task execution\n\nKeep going.\n- Fix the cause.\n\n# Tools\n\n## Shell\n\nUse rg."
	if got := withoutPlanTool(in); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	for _, same := range []string{"", "You are Codex.\n", "## Planning\n\nPlan the party.\n"} {
		if got := withoutPlanTool(same); got != same {
			t.Errorf("%q became %q", same, got)
		}
	}
}

// TestCodexModel: the catalog names the model, its window, its patch tool
// and Codex's instructions.
func TestCodexModel(t *testing.T) {
	file := filepath.Join(t.TempDir(), "prompt.md")
	if err := os.WriteFile(file, []byte("You are Codex.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := bt(t, "", nil, "codexmodel", "gpt-oss-120b", "65536", file)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	o, err := parseObj([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	m := asObj(asList(o.get("models"))[0])
	for k, want := range map[string]any{
		"slug": "gpt-oss-120b", "context_window": int64(65536), "apply_patch_tool_type": "freeform", "base_instructions": "You are Codex.\n",
	} {
		if m.get(k) != want {
			t.Errorf("%s = %v, want %v", k, m.get(k), want)
		}
	}
	if _, code := bt(t, "", nil, "codexmodel", "m", "many", file); code != 1 {
		t.Errorf("a window that is no number: exit %d, want 1", code)
	}
}
