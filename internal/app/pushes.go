package app

import (
	"fmt"
	"os"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/permission"
	"github.com/gnosh-ai/gnosh/internal/pushlook"
)

// withPush is what one of the model's commands on this machine is run with,
// so that gnosh looks at what it pushes (internal/pushlook): a folder that
// goes first on its PATH, and variables. Both are empty for a command that
// says nothing of a push, where there is nothing to look for, and in a gnosh
// that its person started with the look off. The names are gathered for each: a
// machine made a moment ago is what a new script names.
func (l *live) withPush(command string) (first string, env []string) {
	if l.p.o.Executable == "" || !l.cfg.Switches.PushLook.V || !pushlook.MayPush(command) {
		return "", nil
	}
	paths := l.cfg.Paths
	hostname, _ := os.Hostname()
	var hosts []string
	for _, h := range l.cfg.Hosts {
		hosts = append(hosts, h.SSH)
	}
	names := pushlook.NewNames(paths.Home, hostname, hosts, pushlook.SSHConfig(paths.Home))
	if len(names) == 0 {
		return "", nil
	}
	look, err := pushlook.Install(paths.StateDir, l.p.o.Executable, names)
	if err != nil {
		l.notice(agent.LevelWarning, "push", fmt.Sprintf("gnosh does not look at what this command pushes: %v", err))
		return "", nil
	}
	return look.For()
}

// askOfPush puts a question over d, the decision on a call that runs a
// command in cwd, when a push of its is to go past that look, or when it puts
// a whole repository before everyone by itself.
func (l *live) askOfPush(cwd string, call core.ToolCall, action core.Action, d permission.Decision) permission.Decision {
	switch {
	case d.Behavior == permission.Deny || action.Kind != core.ActionExecute || !onThisMachine(call):
		return d
	case pushlook.GoesPast(action.Command):
		return d.ForPerson("This push goes past the look gnosh takes at what a push puts before everyone.")
	case l.engine.MakesPublic(cwd, action.Command):
		return d.ForPerson("This puts a whole repository, with all its history, before everyone.")
	}
	return d
}
