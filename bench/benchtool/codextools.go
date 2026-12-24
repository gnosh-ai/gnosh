package main

// Codex's own kinds of tools, on a server that takes functions only.
//
// Codex offers its patch tool as a tool of type "custom" (free text, held to
// a grammar) and its sub-agents' tools inside one of type "namespace".
// OpenAI's server takes both. vLLM takes neither for gpt-oss, and a tool
// with a grammar for no model (0.35.0; 0.33.0 took neither at all), and
// llama.cpp takes neither. A harness measured without the tool it edits
// with is not measured, so the proxy sends each on as a function, and turns
// the model's calls of them, and what later requests say of those calls,
// from the one form into the other. A patch tool that is a function is
// Codex's own idea: up to 0.125 it offered one to the models that could not
// take the other, and --patch-text gives this one the same words.
//
// Codex has to be told that the model has a patch tool at all: for a model
// its catalog does not know it offers none. codexmodel writes the catalog
// entry that says so, and is otherwise what Codex assumes of such a model.

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
)

// toolForms says which tools of a request were sent on as functions.
type toolForms struct {
	free   map[string]bool      // the free-text tools, by the function's name
	spaced map[string][2]string // a function's name: its namespace, and its name there
	calls  map[string]bool      // this answer's calls of free-text tools, by item id
	args   *sentArgs
}

// sentArgs keeps the arguments of the calls of free-text tools as the model
// wrote them, by call id. A later request gives a call back as the text
// alone; written anew it could differ from what the model wrote in a space,
// and the server would read everything after it again.
type sentArgs struct {
	mu     sync.Mutex
	byCall map[string]string
}

func (a *sentArgs) keep(call, args string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.byCall == nil {
		a.byCall = map[string]string{}
	}
	a.byCall[call] = args
}

// of is the arguments that say input in the call, as the model wrote them
// if they are kept.
func (a *sentArgs) of(call, input string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if was, ok := a.byCall[call]; ok && freeText(was) == input {
		return was
	}
	return pyDumpsText.dumps(kv("input", input))
}

const patchTool = "apply_patch"

// freeText is the text in a call's arguments: their "input", or their one
// string under another name (gpt-oss-120b wrote "patch" in one of 14), or,
// when the model wrote the text itself where the object belongs, all of them.
func freeText(args string) string {
	o, err := parseObj([]byte(args))
	if err != nil {
		return args
	}
	if s, ok := o.get("input").(string); ok {
		return s
	}
	if o.len() == 1 {
		if s, ok := o.get(o.keys[0]).(string); ok {
			return s
		}
	}
	return args
}

// asFunctions rewrites a Responses request so that every tool in it is a
// function, and gives nil when there was nothing to rewrite.
func asFunctions(body *obj, patchText string, args *sentArgs) *toolForms {
	f := &toolForms{free: map[string]bool{}, spaced: map[string][2]string{}, calls: map[string]bool{}, args: args}
	changed := false
	var tools []any
	var add func(t any, space string)
	add = func(t any, space string) {
		o, ok := t.(*obj)
		if !ok {
			tools = append(tools, t)
			return
		}
		name := asString(o.get("name"))
		typ := asString(o.get("type"))
		if typ == "namespace" {
			for _, in := range asList(o.get("tools")) {
				add(in, name)
			}
			changed = true
			return
		}
		if space != "" {
			flat := space + "__" + name
			f.spaced[flat] = [2]string{space, name}
			name = flat
			o.set("name", flat)
		}
		if typ == "custom" {
			f.free[name] = true
			o = freeTextFunction(o, name, patchText)
			changed = true
		}
		tools = append(tools, o)
	}
	for _, t := range asList(body.get("tools")) {
		add(t, "")
	}
	for _, it := range asList(body.get("input")) {
		o, ok := it.(*obj)
		if !ok {
			continue
		}
		switch asString(o.get("type")) {
		case "custom_tool_call":
			call := args.of(asString(o.get("call_id")), asString(o.get("input")))
			o.set("type", "function_call").set("arguments", call).del("input")
			flatten(o)
			changed = true
		case "custom_tool_call_output":
			o.set("type", "function_call_output").del("name")
			changed = true
		case "function_call":
			if flatten(o) {
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	if len(tools) > 0 {
		body.set("tools", tools)
	}
	return f
}

// flatten gives a call of a namespace's tool the function's name.
func flatten(o *obj) bool {
	space := asString(o.get("namespace"))
	if space == "" {
		return false
	}
	o.set("name", space+"__"+asString(o.get("name"))).del("namespace")
	return true
}

// freeTextFunction is a free-text tool as a function of one text. Its
// words are Codex's: the ones it is sent with and its grammar, or, for the
// patch tool, patchText.
func freeTextFunction(o *obj, name, patchText string) *obj {
	desc := asString(o.get("description"))
	if format := asObj(o.get("format")); asString(format.get("definition")) != "" {
		desc = strings.TrimSpace(desc + "\n\nThe text must follow this " + asString(format.get("syntax")) + " grammar:\n" + asString(format.get("definition")))
	}
	if patchText != "" && strings.HasSuffix(name, patchTool) {
		desc = patchText
	}
	return kv("type", "function", "name", name, "description", desc, "strict", false,
		"parameters", kv("type", "object",
			"properties", kv("input", kv("type", "string", "description", "The entire contents of the "+name+" command")),
			"required", []any{"input"}, "additionalProperties", false))
}

// back turns one event of an answer, or a whole answer, from functions
// into the kinds the request had. It is false for an event that has no
// counterpart there: a piece of the arguments of a free-text tool's call.
func (f *toolForms) back(v any) bool {
	o, ok := v.(*obj)
	if !ok {
		return true
	}
	if strings.HasPrefix(asString(o.get("type")), "response.function_call_arguments.") && f.calls[asString(o.get("item_id"))] {
		return false
	}
	f.item(o.get("item"))
	for _, it := range asList(asObj(o.get("response")).get("output")) {
		f.item(it)
	}
	for _, it := range asList(o.get("output")) {
		f.item(it)
	}
	return true
}

func (f *toolForms) item(v any) {
	o, ok := v.(*obj)
	if !ok || asString(o.get("type")) != "function_call" {
		return
	}
	name := asString(o.get("name"))
	if at, ok := f.spaced[name]; ok {
		o.set("namespace", at[0]).set("name", at[1])
	}
	if !f.free[name] {
		return
	}
	f.calls[asString(o.get("id"))] = true
	args := asString(o.get("arguments"))
	if args != "" {
		f.args.keep(asString(o.get("call_id")), args)
	}
	o.set("type", "custom_tool_call").set("input", freeText(args)).del("arguments")
}

// eventLines passes an event stream's lines on, each event turned back on
// its way. An event's lines are held until its data has come.
type eventLines struct {
	forms *toolForms
	held  []byte
	skip  bool // the event had no counterpart: its last, empty line goes too
}

// next is what to send on now that line has come.
func (e *eventLines) next(line []byte) []byte {
	s := pyStrip(line)
	switch {
	case bytes.HasPrefix(s, []byte("event:")):
		e.held = append(e.held, line...)
		return nil
	case bytes.HasPrefix(s, []byte("data:")):
		head := e.held
		e.held = nil
		v, err := parseJSON(pyStrip(s[5:]))
		if err != nil {
			return append(head, line...)
		}
		if !e.forms.back(v) {
			e.skip = true
			return nil
		}
		return append(append(head, "data: "...), pyDumps.dumps(v)+"\n"...)
	case len(s) == 0 && e.skip:
		e.skip = false
		return nil
	}
	return line
}

// runCodexModel prints a catalog for Codex (model_catalog_json) with one
// model in it: what Codex 0.180 assumes of a model it does not know
// (model_info_from_slug), its window, and a patch tool. The instructions
// are Codex's own for such models, models-manager/prompt.md of its source,
// without what they say of the plan tool.
func runCodexModel(args []string) int {
	if len(args) != 3 {
		return usageOf("codexmodel")
	}
	n, err := parseJSON([]byte(args[1]))
	window, ok := n.(int64)
	if err != nil || !ok {
		return fail("codexmodel: WINDOW is a number, not %s", args[1])
	}
	prompt, err := os.ReadFile(args[2])
	if err != nil {
		return fail("codexmodel: %v", err)
	}
	fmt.Println(pyDumps.dumps(kv("models", []any{kv(
		"slug", args[0], "display_name", args[0], "description", nil,
		"supported_reasoning_levels", []any{},
		"shell_type", "unified_exec",
		"visibility", "none",
		"supported_in_api", true,
		"priority", 99,
		"base_instructions", withoutPlanTool(string(prompt)),
		"include_apps_usage_instructions", false,
		"supports_reasoning_summary_parameter", true,
		"default_reasoning_summary", "auto",
		"support_verbosity", false,
		"apply_patch_tool_type", "freeform",
		"web_search_tool_type", "text",
		"truncation_policy", kv("mode", "bytes", "limit", 10000),
		"context_window", window, "max_context_window", window,
		"effective_context_window_percent", 95,
		"experimental_supported_tools", []any{},
	)})))
	return 0
}

// withoutPlanTool is instructions without what they say of update_plan, the
// plan tool that Codex 0.180 offers only when its config asks for it. Codex
// leaves the same parts out of what it sends (without_update_plan_instructions
// of its source), but not for a model from a catalog of the user's own. Left
// in, they have a model call a tool that is not there: in the runs of
// 2026-12-23 that were void for it, Gemma 4 31B did so 623 times.
func withoutPlanTool(instructions string) string {
	lines := strings.SplitAfter(instructions, "\n")
	starts := func(i int, with ...string) bool {
		for _, w := range with {
			if i < len(lines) && strings.HasPrefix(lines[i], w) {
				return true
			}
		}
		return false
	}
	var kept strings.Builder
	for i := 0; i < len(lines); {
		line := strings.TrimRight(lines[i], " \t\r\n")
		switch line {
		case "## Planning", "## `update_plan`", "## Plan tool", "## Plan Mode vs update_plan tool":
			end, about := i+1, line != "## Planning"
			for ; end < len(lines) && !starts(end, "# ", "## "); end++ {
				about = about || starts(end, "You have access to an `update_plan` tool", "When `update_plan` is available, follow this section")
			}
			if about {
				i = end
				continue
			}
		case "Progress visibility:":
			if starts(i+1, "If update_plan is available") {
				i += 2
				if i < len(lines) && strings.TrimSpace(lines[i]) == "" {
					i++
				}
				continue
			}
		}
		if starts(i, "- Use the plan tool ", "- If you create a checklist or task list,") {
			for i++; starts(i, " ", "\t"); i++ {
			}
			continue
		}
		kept.WriteString(lines[i])
		i++
	}
	return kept.String()
}
