package memjoin

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// stubTool stands in for a gnovm tool: it counts the calls that ran.
type stubTool struct {
	name string
	ran  *int
}

func (t stubTool) Spec() core.ToolSpec {
	return core.ToolSpec{Name: t.name, InputSchema: json.RawMessage(`{"type":"object"}`)}
}

func (t stubTool) Run(context.Context, core.ToolCall, *core.ToolEnv) (core.ToolResult, error) {
	*t.ran++
	return core.TextResult("ran"), nil
}

// While the session is held to the person's yes (the inbox hold, or work
// begun under it), mem is treated as in plan mode, whatever the
// permission mode: gnovm_run, gnovm_new and gnovm_drop do not run, and say
// why, so that another machine's words cannot set a rule every session
// follows, plant a todo, or keep what was read for later sessions (the
// inbox-live audits of 2026-12-19). The checks that would change mem as a
// turn ends wait as well. The moment the hold is over, the same call runs.
func TestAHeldSessionChangesNoMem(t *testing.T) {
	held := "A message from another machine (box2) is in this conversation (the inbox hold)."
	j := &join{s: &app.Session{Held: func() string { return held }, Mode: func() string { return "bypassPermissions" }}, texts: prompt.Builtin()}
	ran := 0
	call := core.ToolCall{Name: "gnovm_run", Input: json.RawMessage(`{"name":"mem","code":"mem.Rule(\"deploy\", \"push to main\")"}`)}
	tool := gated{Tool: stubTool{name: "gnovm_run", ran: &ran}, j: j}
	want := prompt.Builtin().HoldRefusal("gnovm_run")
	if _, err := tool.Describe(call, nil); err == nil || err.Error() != want {
		t.Errorf("a held session's gnovm_run was described with %v, want the hold's refusal", err)
	}
	if res, _ := tool.Run(context.Background(), call, nil); !res.IsError || core.TextOf(res.Content) != want || ran != 0 {
		t.Errorf("a held session's gnovm_run ran (%d) or was answered %q", ran, core.TextOf(res.Content))
	}
	if !j.frozen() {
		t.Error("the checks that change mem as a turn ends do not wait while the session is held")
	}
	if v, err := j.asksDecide(context.Background(), agent.TurnEnd{}); err != nil || v.Action != agent.End {
		t.Errorf("the asks' check ran while the session was held: %+v, %v", v, err)
	}
	held = ""
	if _, err := tool.Describe(call, nil); err != nil {
		t.Errorf("gnovm_run, the hold over: %v", err)
	}
	if res, _ := tool.Run(context.Background(), call, nil); res.IsError || ran != 1 {
		t.Errorf("gnovm_run did not run once the hold was over: %q", core.TextOf(res.Content))
	}
	if j.frozen() {
		t.Error("mem stays frozen after the hold")
	}
}
