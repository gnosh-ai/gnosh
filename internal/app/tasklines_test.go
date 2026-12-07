package app

import (
	"slices"
	"testing"
)

// The plain interface writes a task under another two columns to the right
// of it, as the terminal interface draws it: the tasks the session is in
// read down the list as a stack.
func TestTaskLinesStandATaskUnderAnother(t *testing.T) {
	got := taskLines([]Task{
		{Content: "ship it", Status: TaskInProgress},
		{Content: "build", Status: TaskCompleted, Depth: 1},
		{Content: "test", ActiveForm: "testing", Status: TaskInProgress, Depth: 1},
		{Content: "run it again", Status: TaskPending, Depth: 2, InHand: true},
		{Content: "then back to `docs`", Status: TaskPending},
	})
	want := []string{"[>] ship it", "  [x] build", "  [>] testing", "    [ ] run it again", "[ ] then back to `docs`"}
	if !slices.Equal(got, want) {
		t.Errorf("the task list as lines:\n%q\nwant:\n%q", got, want)
	}
}
