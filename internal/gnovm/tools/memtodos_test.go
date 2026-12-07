// Copyright (C) 2026 Jae Kwon
//
// This file is part of gnosh's GnoVM machine subsystem. It is licensed under
// the GNO Network General Public License, version 6, as published by
// NewTendermint, LLC or its successor, or any later version of that License
// that the Licensor accepts as the proxy under its section 14, by a statement
// published in the canonical copy of internal/gnovm/LICENSE.md; together with
// the Additional Terms (Strong Attribution) in that file.

package gnovmtools

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/gnovm"
)

// todoSetter keeps what SessionTodos writes.
type todoSetter struct {
	mu    sync.Mutex
	todos map[string][]TaskLine
}

func (s *todoSetter) SetTodos(_ context.Context, sessionID string, todos []TaskLine) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.todos[sessionID] = todos
}

// mem is the one task list: a goal a call to it plans or changes is what
// the session's todos show, its next step in progress; a read changes
// nothing, and dropped steps are left out.
func TestMemGoalIsTheSessionsTodos(t *testing.T) {
	setter := &todoSetter{todos: map[string][]TaskLine{}}
	run := toolsOver(newLazy(t), Options{OnMemGoals: SessionTodos(setter)}).Tool(RunToolName)
	todo := func(title string, state LineState) TaskLine {
		return TaskLine{Name: "ship/" + title, Title: title, AtWork: title, State: state}
	}

	call(t, run, `{"name": "mem", "code": "s := mem.Todo(\"ship it\"); s.Todo(\"build\"); s.Todo(\"test\"); s.Todo(\"tag\")"}`)
	require.Equal(t, []TaskLine{
		todo("build", LineWorking),
		todo("test", LineOpen),
		todo("tag", LineOpen),
	}, setter.todos["session-1"])

	call(t, run, `{"name": "mem", "code": "mem.Done(\"ship/build\", \"built\")\nmem.Drop(\"ship/tag\", \"no tag this time\")"}`)
	require.Equal(t, []TaskLine{
		todo("build", LineDone),
		todo("test", LineWorking),
	}, setter.todos["session-1"])

	delete(setter.todos, "session-1")
	call(t, run, `{"name": "mem", "code": "mem.Show()"}`)
	require.Empty(t, setter.todos, "a read changes nothing")

	call(t, run, `{"name": "mem", "code": "mem.Done(\"ship/test\", \"ok\")\nmem.Done(\"ship\", \"shipped\")"}`)
	require.Equal(t, []TaskLine{
		todo("build", LineDone),
		todo("test", LineDone),
	}, setter.todos["session-1"])
}

// A session's task list as mem gives it (mem.md section 15): the task in
// hand first; the open todos under the todo the session stands in after the
// line that holds it; then the way back, a step of the task that holds it
// reading as that; and the session's other open todos at the top last.
func TestMemLines(t *testing.T) {
	step := func(name, title string, state LineState) TaskLine {
		return TaskLine{Name: name, Title: title, AtWork: title, State: state}
	}
	of := func(kind LineKind, name, title string) TaskLine {
		return TaskLine{Name: name, Title: title, AtWork: title, State: LineOpen, Kind: kind}
	}
	ship := gnovm.MemGoal{Name: "ship", Title: "ship it", Next: "ship/docs", Steps: []gnovm.MemStep{
		{Name: "ship/build", Title: "build", Status: "done"},
		{Name: "ship/test", Title: "test", Doing: "s1"},
		{Name: "ship/docs", Title: "docs"},
	}}

	// Nothing but the task: its todos, as MemTodos gives them.
	require.Equal(t, MemTodos(ship, "s1"), MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{ship}, In: "ship/test"}, "s1"))
	require.Empty(t, MemLines(gnovm.MemList{}, "s1"))

	// Standing two todos down in a step: what is open under that todo
	// follows the step's line, and what else the session has open at the
	// top comes last.
	list := gnovm.MemList{
		Goals: []gnovm.MemGoal{ship},
		In:    "ship/test/race",
		Under: []gnovm.MemRow{{Name: "ship/test/race/rerun", Title: "run it again"}, {Name: "ship/test/race/why"}},
		Tops:  []gnovm.MemRow{{Name: "rename-port-flag", Title: "rename the port flag"}},
	}
	require.Equal(t, []TaskLine{
		step("ship/build", "build", LineDone),
		step("ship/test", "test", LineWorking),
		of(LineUnder, "ship/test/race/rerun", "run it again"),
		of(LineUnder, "ship/test/race/why", "`why`"),
		step("ship/docs", "docs", LineOpen),
		of(LineTop, "rename-port-flag", "rename the port flag"),
	}, MemLines(list, "s1"))

	// Other work taken up from inside the task: it is the task in hand, a
	// todo with none under it, and the todo the session stood in is the
	// way back, after it.
	flag := gnovm.MemGoal{Name: "rename-port-flag", Title: "rename the port flag"}
	require.Equal(t, []TaskLine{
		step("rename-port-flag", "rename the port flag", LineWorking),
		of(LineBack, "ship/test/race", "find the race"),
		of(LineBack, "old-task/a", "an older one"),
		of(LineTop, "tidy-changelog", "tidy the changelog"),
	}, MemLines(gnovm.MemList{
		Goals: []gnovm.MemGoal{flag},
		In:    "rename-port-flag",
		Back:  []gnovm.MemRow{{Name: "ship/test/race", Title: "find the race"}, {Name: "old-task/a", Title: "an older one"}},
		Tops:  []gnovm.MemRow{{Name: "tidy-changelog", Title: "tidy the changelog"}},
	}, "s1"))

	// A todo entered where it belongs, under another todo of the same
	// task: the step the session stood in reads as the way back, in its
	// own place, and is not in progress while the session is elsewhere.
	ship.Steps = append(ship.Steps, gnovm.MemStep{Name: "ship/readme", Title: "a README", Doing: "s1"})
	require.Equal(t, []TaskLine{
		step("ship/build", "build", LineDone),
		of(LineBack, "ship/test/race", "find the race"),
		step("ship/docs", "docs", LineOpen),
		step("ship/readme", "a README", LineWorking),
	}, MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{ship}, In: "ship/readme", Back: []gnovm.MemRow{{Name: "ship/test/race", Title: "find the race"}}}, "s1"))

	// The way back into the very step the session stands in is a line of
	// its own: the step's line is the one in progress.
	require.Equal(t, []TaskLine{
		step("ship/build", "build", LineDone),
		step("ship/test", "test", LineWorking),
		step("ship/docs", "docs", LineOpen),
		step("ship/readme", "a README", LineWorking),
		of(LineBack, "ship/test/race", "find the race"),
	}, MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{ship}, In: "ship/test/lint", Back: []gnovm.MemRow{{Name: "ship/test/race", Title: "find the race"}}}, "s1"))
}

// The list reaches whoever shows it after every kept call that changed a
// todo or the session's stack, through the tool and the real mem: a todo
// filed at the top while the session stands in another is in it, and so is
// one filed under the todo in hand (the Studio, 7 December 2026: neither
// was in a list made of the last task changed alone).
func TestMemListReachesTheSessionsList(t *testing.T) {
	var stack []string
	var lists []gnovm.MemList
	run := toolsOver(newLazy(t), Options{
		MemStack: func(context.Context, string) []string { return stack },
		OnMemFrames: func(_ context.Context, _, _ string, events []gnovm.MemFrame) string {
			for _, e := range events {
				if e.Kind == "push" {
					stack = append(stack, e.Id)
				} else if n := len(stack); n > 0 && stack[n-1] == e.Id {
					stack = stack[:n-1]
				}
			}
			return ""
		},
		OnMemList: func(_ context.Context, s string, list gnovm.MemList) {
			require.Equal(t, "session-1", s)
			lists = append(lists, list)
		},
	}).Tool(RunToolName)
	mem := func(code string) []TaskLine {
		t.Helper()
		input, _ := json.Marshal(map[string]string{"name": "mem", "code": code})
		before := len(lists)
		resp := call(t, run, string(input))
		require.False(t, resp.IsError, resp.Content)
		if len(lists) == before {
			return nil
		}
		return MemLines(lists[len(lists)-1], "session-1")
	}
	words := func(lines []TaskLine) []string {
		var out []string
		for _, l := range lines {
			out = append(out, string(l.Kind)+":"+l.State.String()+":"+l.Title)
		}
		return out
	}

	require.Equal(t, []string{":working:build", ":open:test"}, words(mem(`mem.Todo("ship it", "build", "test").Push()`)))
	require.Equal(t, []string{":working:build", ":open:test"}, words(mem(`mem.Next()`)))
	require.Equal(t, []string{"ship", "ship/build"}, stack)

	// Filed at the top, for later.
	require.Equal(t, []string{":working:build", ":open:test", "top:open:rename the port flag"},
		words(mem(`mem.Later("rename the port flag")`)))
	// Filed under the todo in hand.
	require.Equal(t, []string{":working:build", "under:open:pick the compiler", ":open:test", "top:open:rename the port flag"},
		words(mem(`mem.Todo("pick the compiler")`)))
	// A read hands over no list.
	handed := len(lists)
	mem(`println(mem.Show())`)
	require.Equal(t, handed, len(lists), "a read changes nothing")

	// The other work taken up: it is in hand, and the way back is shown.
	require.Equal(t, []string{":working:rename the port flag", "back:open:build"},
		words(mem(`mem.Frame("rename-port-flag").Push()`)))
	// Closed: the session is back, and the list is the task's again.
	require.Equal(t, []string{":working:build", "under:open:pick the compiler", ":open:test"},
		words(mem(`mem.Pop("the flag is --listen now")`)))
	require.Equal(t, []string{"ship", "ship/build"}, stack)
}
