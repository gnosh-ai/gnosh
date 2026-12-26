package app

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/permission"
	"github.com/gnosh-ai/gnosh/internal/tools/shelltool"
)

// runProbe is Session.RunProbe: a todo's check (spec/DECISIONS.md item
// 437), which gnosh runs itself, as the todo closes and after. It is judged
// as a call of the Bash tool by the session's own agent would be, and as a
// skill's command is (injectOne): it runs only when that call would run
// without asking. A check only looks, so one that names a file to write is
// refused too. It runs as a skill's command runs, in a process group of its
// own, with the Bash tool's environment, for two minutes at most.
func (l *live) runProbe(_ context.Context, command string) (string, int, string, error) {
	var bash core.Tool
	for _, t := range l.tools {
		if t.Spec().Name == shelltool.BashName {
			bash = t
		}
	}
	if bash == nil || l.engine == nil {
		return "", -1, "this session has no Bash tool", nil
	}
	input, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		return "", -1, err.Error(), nil
	}
	call := core.ToolCall{ID: newCallID(), Name: shelltool.BashName, Input: input}
	env := l.env()
	action, err := describe(bash, call, env)
	if err != nil {
		return "", -1, err.Error(), nil
	}
	cwd := firstOf(env.Cwd, l.cwd())
	if writes, unknown := l.engine.CommandWrites(cwd, command); len(writes) > 0 || unknown != "" {
		return "", -1, "a probe only looks, and this one writes " + firstOf(strings.Join(writes, ", "), "a file it names as it runs"), nil
	}
	if d := l.askOfPush(cwd, call, action, l.reach("", cwd, call, action, l.engine.DecideFor("", cwd, call.Name, call, action))); d.Behavior != permission.Allow {
		return "", -1, "the user's permissions would ask before it runs (" + firstOf(strings.TrimRight(d.Reason, "."), "no rule lets it run") + "), and gnosh runs a probe without asking", nil
	}
	out, code, err := l.runInjected(command, cwd)
	return out, code, "", err
}
