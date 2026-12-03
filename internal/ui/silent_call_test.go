package ui

import (
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// A silent call (mem, a slow tool) shows how long it has been at it,
// so the person does not read the still row as a hang.
func TestSilentCallShowsElapsed(t *testing.T) {
	g := newRig(t, 100, 24, text.NoColor)
	g.keys(`"run mem" <Enter>`).start()
	g.ev(toolCall("c1", "gnovm_run"), replyEnd(core.StopToolUse), toolStart("c1", "gnovm_run", map[string]any{"code": "mem.Show()"}))
	g.liveLacks("so far")
	g.now = g.now.Add(3 * time.Second)
	// force a redraw by another event the session handles without output
	g.ev(&agent.ToolProgressEvent{CallID: "c1", Stream: "stdout", Text: ""})
	g.liveHas("3s so far")
}
