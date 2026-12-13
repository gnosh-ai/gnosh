package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// A question taller than the rows below the conversation, taken back
// unanswered, leaves no blank rows between the conversation and the
// prompt box, which stays on the bottom rows (Jae, 13 December 2026, of
// twenty-one blank rows that a release question nobody answered left in
// his chat on a machine at home: "[it] ux is broken right now"). On
// the old code the question scrolled the conversation into the
// scrollback, and the rows it had taken stood blank when it went.
func TestQuestionTakenBackLeavesNoHole(t *testing.T) {
	g := newRig(t, 100, 30, text.NoColor)
	// The region on the bottom rows, as when the terminal says which row
	// the cursor is on; the checks of the scrollback assume it is not.
	g.free = true
	r := g.s.r.(*term.Renderer)
	row, _ := g.scr.Cursor()
	r.AskedCursor()
	r.CursorAnswer(row + 1)
	g.frame()

	g.keys(`"speed up the build" <Enter>`).start()
	// Forty paragraphs: the conversation fills the screen.
	var reply strings.Builder
	for i := range 40 {
		fmt.Fprintf(&reply, "Row %d of the reply.\n\n", i)
	}
	reply.WriteString("The build keeps its modules between runs now.\n")
	g.ev(said(reply.String()), replyEnd(core.StopEndTurn), turnEnd(agent.EndCompleted), idle())

	q := release("u1", g.now.Add(2*time.Minute))
	q.Text = strings.TrimSpace(strings.Repeat("A change this release brings.\n", 14))
	g.ev(&agent.QuestionEvent{Question: q})
	g.liveHas("Install gnosh 1.2.0?", "Not now")
	g.wait(3 * time.Minute)
	g.ev(&agent.AnswerEvent{ID: "u1", Withdrawn: true})
	g.liveLacks("Not now")

	if blanks := blankRowsBetween(t, g, "nobody answered in time", "Ask for something"); blanks > 1 {
		t.Fatalf("after the question was taken back %d blank rows stand between the conversation and the prompt box, want at most one\n%s", blanks, g.scr.Dump())
	}
	lines := g.scr.Lines()
	if last := strings.TrimSpace(seen(lines[len(lines)-1])); last == "" {
		t.Fatalf("the bottom row is blank: the box left the bottom rows\n%s", g.scr.Dump())
	}
	n := 0
	for _, l := range g.scr.AllLines() {
		if strings.Contains(seen(l), "Row 20 of the reply.") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("a row of the reply is in the terminal %d times, want once\n%s", n, g.scr.Dump())
	}
}
