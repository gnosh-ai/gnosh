package ui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// While a command runs, the line that says what is under way names the
// programs its shell runs just now, once the tool says, in place of the
// command's first line, which may be a file the command wrote at once
// (Jae, 26 November 2026, of `cat > main.go <<'EOF'` shown for minutes
// while `go run main.go | tail -15` ran: "why is it stuck seemingly").
func TestWorkingLineNamesWhatACommandRuns(t *testing.T) {
	g := newRig(t, 120, 24, text.NoColor)
	cmd := map[string]any{"command": "cat > /tmp/b/main.go <<'EOF'\npackage main\nEOF\ngo run main.go | tail -15"}
	g.keys(`"check the keys" <Enter>`).start()
	g.ev(toolCall("c1", "Bash"), replyEnd(core.StopToolUse), toolStart("c1", "Bash", cmd))
	g.liveHas("running cat > /tmp/b/main.go <<'EOF'")
	g.ev(&agent.ToolRunningEvent{CallID: "c1", Text: "go run main.go, tail -15"})
	g.liveHas("running go run main.go, tail -15").liveLacks("running cat >")
	// Said of a call that is not there, it changes nothing.
	g.ev(&agent.ToolRunningEvent{CallID: "c9", Text: "something else"})
	g.liveHas("running go run main.go, tail -15").liveLacks("something else")
}

// A command line too long for the line is cut, and how long it has run
// still shows: a line whose time cannot be seen looks stuck (Jae, 26
// November 2026: "is it stuck now?", of a script sent over ssh as one
// argument that took the whole line).
func TestWorkingLineKeepsItsTime(t *testing.T) {
	g := newRig(t, 80, 24, text.NoColor)
	g.keys(`"scan again" <Enter>`).start()
	g.ev(toolCall("c1", "Bash"), replyEnd(core.StopToolUse), toolStart("c1", "Bash", map[string]any{"command": "ssh workbench python3"}))
	g.ev(&agent.ToolRunningEvent{CallID: "c1", Text: `ssh workbench "python3 - <<'PYEOF' …" ` + strings.Repeat("x", 200)})
	g.wait(5 * time.Second)
	g.liveHas("running ssh workbench", "…", "5s")
}

// A command that runs with nothing printed yet keeps under its heading the
// last rows of its code, as it had them while the model wrote it, until
// its output takes them. Those rows went blank as it started, and the
// renderer, which keeps the live region on the bottom of the screen, stood
// as many blank rows between the call and the working line for as long as
// it ran (Jae, 28 November 2026: "newline gap", of a heredoc sent over
// ssh that printed nothing for two minutes).
func TestRunningCallKeepsItsCodeUntilItsOutputComes(t *testing.T) {
	g := newRig(t, 120, 24, text.NoColor)
	cmd := map[string]any{"command": "ssh box 'cat > /root/job/sign.js' <<'EOF'\nconst a = 1;\nconsole.log(a + 2);\nEOF\nssh box 'node /root/job/sign.js | head -20'"}
	in, _ := json.Marshal(cmd)
	g.keys(`"run it" <Enter>`).start()
	g.ev(toolCall("c1", "Bash"), toolInput("c1", string(in)))
	// row says whether the live region has a row that reads want. (The
	// heading ends with <<'EOF' too: the row of its own is "  EOF".)
	row := func(want string) bool {
		for _, l := range g.live {
			if strings.TrimRight(l, " ") == want {
				return true
			}
		}
		return false
	}
	g.liveHas("console.log(a + 2);", "node /root/job/sign.js | head -20")
	if !row("  EOF") {
		t.Errorf("the code's EOF row is not there as the model writes it:\n%s", g.region())
	}
	written := len(g.live)

	g.ev(replyEnd(core.StopToolUse), toolStart("c1", "Bash", cmd))
	g.liveHas("console.log(a + 2);", "node /root/job/sign.js | head -20")
	if !row("  EOF") {
		t.Errorf("the code's EOF row went as the call started:\n%s", g.region())
	}
	if len(g.live) < written {
		t.Errorf("the live region went from %d rows to %d as the call started:\n%s", written, len(g.live), g.region())
	}

	// The output takes the rows from the top, a row at a time.
	g.ev(progress("c1", "3\n"))
	g.liveHas("node /root/job/sign.js | head -20").liveLacks("console.log(a + 2);")
	if !row("  EOF") || !row("  3") {
		t.Errorf("with one row of output, the code's last two rows and the output:\n%s", g.region())
	}
	g.ev(progress("c1", "4\n5\n"))
	g.liveLacks("node /root/job/sign.js | head -20")
	if row("  EOF") || !row("  3") || !row("  4") || !row("  5") {
		t.Errorf("with three rows of output, the output alone:\n%s", g.region())
	}
}
