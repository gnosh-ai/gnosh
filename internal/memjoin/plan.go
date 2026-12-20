package memjoin

import (
	"context"
	"errors"
	"slices"

	"github.com/gnosh-ai/gnosh/internal/core"
	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
)

// This file says who is given which gnovm tools, and when they run
// (integration-contract.md 4.12, 5.1.2 and 7.2; mem.md section 17).
//
// A session's tools are fixed when the session starts: the loop is handed
// one list, and the model server reads that list as part of the prompt it
// keeps. So what a permission mode allows cannot be said by the list. It
// is said the way gnosh says it for its own tools: a tool that may not
// run in plan mode stays in the list and is refused when it is called.

// planMode reports whether the session is in plan mode at this moment.
// The person may switch the mode while the session runs, so nothing
// keeps the answer: whatever depends on it asks when it acts.
func (j *join) planMode() bool {
	if j.s.Mode != nil {
		return j.s.Mode() == "plan"
	}
	return j.s.Config != nil && j.s.Config.Permissions.Mode.V == "plan"
}

// held reports whether the session is held to the person's yes at this
// moment (Session.Held: the inbox hold, or work begun under it). mem is
// then treated as in plan mode: nothing in a machine or in mem changes, so
// that another machine's words cannot set a rule every session follows,
// plant a todo, or keep what was read for later sessions (the inbox-live
// audits of 2026-12-19). It asks when it acts, as planMode does.
func (j *join) held() bool {
	return j.s.Held != nil && j.s.Held() != ""
}

// frozen reports whether mem may not be changed now: plan mode, or the
// hold. The checks that would change mem as a turn ends (the asks, the
// closes, the goal) and the reminders that ask for a change of mem wait
// then, as they do in plan mode.
func (j *join) frozen() bool {
	return j.planMode() || j.held()
}

// refusal is why a gated tool does not run now, or "": plan mode, or the
// hold.
func (t gated) refusal() string {
	switch {
	case t.j.planMode():
		return t.j.texts.PlanRefusal(t.Spec().Name)
	case t.j.held():
		return t.j.texts.HoldRefusal(t.Spec().Name)
	}
	return ""
}

// gated is a gnovm tool that runs code or changes a machine, as a session
// has it. In plan mode the model may look and not change, and has
// gnovm_list alone: a call of any other gnovm tool is answered with what
// plan mode means for the machines and for mem, and nothing is run. The
// moment the session leaves plan mode the same call runs.
type gated struct {
	core.Tool
	j *join
}

// Describe says what the call would do, as the tool itself says it. In
// plan mode it says besides that the call cannot run, so that nobody is
// asked about a call that will be refused, and the model reads why.
func (t gated) Describe(call core.ToolCall, env *core.ToolEnv) (core.Action, error) {
	act := core.Action{Kind: core.ActionOther}
	var err error
	if d, ok := t.Tool.(core.Describer); ok {
		act, err = d.Describe(call, env)
	}
	if why := t.refusal(); why != "" {
		return act, errors.New(why)
	}
	return act, err
}

// Run runs the call, unless the session is in plan mode or held.
func (t gated) Run(ctx context.Context, call core.ToolCall, env *core.ToolEnv) (core.ToolResult, error) {
	if why := t.refusal(); why != "" {
		return core.ErrorResult(why), nil
	}
	res, err := t.Tool.Run(ctx, call, env)
	if err != nil {
		return res, err
	}
	if t.Spec().Name == gnovmtools.RunToolName && !res.IsError && t.j.main {
		// A todo this call closed is held to its checks (checks.go).
		if said := t.j.verifyCloses(context.WithoutCancel(ctx)); said != "" {
			res.Content = append(res.Content, core.Text(said))
		}
	}
	return t.j.haltFenced(res), nil
}

// given returns the gnovm tools of set that the session is given, in the
// order the model is told of them, and reports whether gnovm_run is among
// them.
//
// The session a person is in is given all four. A sub-agent is given the
// ones its definition names, and so the stock kinds, which name none, are
// given none: mem is the plan of the session the person is in, and a
// helper that was not written for it is kept out of it. The definition is
// the one the Agent tool found and the wiring hands over with the
// sub-agent's facts (Session.AgentDef), wherever it was read from:
// gnosh's own folders, Claude Code's, or gnosh itself. A sub-agent with
// no definition is given nothing. gnovm_list runs in every mode; the
// other three are gated.
func (j *join) given(set *gnovmtools.Set) (tools []core.Tool, run bool) {
	offered := func(name string) bool { return j.s.Offered == nil || j.s.Offered(name) }
	named := func(string) bool { return true }
	if !j.main {
		def := j.s.AgentDef
		named = func(name string) bool {
			return def != nil && def.ToolsSet && slices.Contains(def.Tools, name) && !slices.Contains(def.Disallowed, name)
		}
	}
	for _, t := range set.Tools() {
		name := t.Spec().Name
		if !named(name) {
			continue
		}
		if name == gnovmtools.RunToolName {
			run = offered(name)
		}
		if name != gnovmtools.ListToolName {
			t = gated{Tool: t, j: j}
		}
		tools = append(tools, t)
	}
	return tools, run
}
