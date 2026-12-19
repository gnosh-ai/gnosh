package permission

import (
	"path"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// OnlyReads reports whether a call only looks: whether plan mode would let
// it run with no question, no allow rule of anyone's counted, and every
// folder counted as a working one, so that a read runs wherever it reads.
// A change of any kind (an edit, a command not on the read-only list, a
// fetch, a tool gnosh knows nothing of) does not only look, and neither
// does what the session's other checks hold (a Critical command, a
// remote one).
//
// It is for a check above the permission modes, which no mode and no rule
// passes: the inbox hold (spec/DECISIONS.md item 465), while another
// machine's words are in the conversation and the person has not typed
// since. A call that only reads runs then as the session's mode lets it;
// any other asks the person, whatever the mode, bypassPermissions
// included. agent and dir are as DecideFor's.
func (e *Engine) OnlyReads(agent, dir, tool string, call core.ToolCall, action core.Action) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	v := *e.forAgent(agent)
	v.mode = ModePlan
	v.noAllow, v.readsAnywhere = true, true
	if strings.HasPrefix(dir, "/") {
		v.cur = path.Clean(dir)
	}
	return v.decideLocked(tool, call, action).Behavior == Allow
}
