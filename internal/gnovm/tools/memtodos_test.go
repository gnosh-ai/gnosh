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
	"slices"
	"strings"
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
// nothing, and a dropped step shows as dropped (spec/DECISIONS.md item
// 527).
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
		todo("tag", LineDropped),
	}, setter.todos["session-1"])

	delete(setter.todos, "session-1")
	call(t, run, `{"name": "mem", "code": "mem.Show()"}`)
	require.Empty(t, setter.todos, "a read changes nothing")

	call(t, run, `{"name": "mem", "code": "mem.Done(\"ship/test\", \"ok\")\nmem.Done(\"ship\", \"shipped\")"}`)
	require.Equal(t, []TaskLine{
		todo("build", LineDone),
		todo("test", LineDone),
		todo("tag", LineDropped),
	}, setter.todos["session-1"])
}

// A session's task list as mem gives it (mem.md section 15): the task in
// hand first, as a tree: its own line, its todos one deeper, and under each
// todo on the way down to the one the session stands in, that todo's own;
// then the way back, a line of the tree that holds it reading as that; and
// the session's other open todos at the top last.
func TestMemLines(t *testing.T) {
	line := func(depth int, name, title string, state LineState) TaskLine {
		return TaskLine{Name: name, Title: title, AtWork: title, State: state, Depth: depth}
	}
	of := func(kind LineKind, name, title string) TaskLine {
		return TaskLine{Name: name, Title: title, AtWork: title, State: LineOpen, Kind: kind}
	}
	ship := gnovm.MemGoal{Name: "ship", Title: "ship it", Next: "ship/docs", Steps: []gnovm.MemStep{
		{Name: "ship/build", Title: "build", Status: "done"},
		{Name: "ship/test", Title: "test", Doing: "s1"},
		{Name: "ship/docs", Title: "docs"},
	}}

	// Nothing but the task: its own line, in progress while one under it
	// is, and its todos under it, as MemTodos gives them.
	require.Equal(t, []TaskLine{
		line(0, "ship", "ship it", LineWorking),
		line(1, "ship/build", "build", LineDone),
		line(1, "ship/test", "test", LineWorking),
		line(1, "ship/docs", "docs", LineOpen),
	}, MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{ship}, In: "ship/test"}, "s1"))
	require.Empty(t, MemLines(gnovm.MemList{}, "s1"))

	// At the root, with nothing started: the todo mem would give next is the
	// line in progress, and the task's line with it.
	idle := ship
	idle.Steps = []gnovm.MemStep{{Name: "ship/build", Title: "build", Status: "done"}, {Name: "ship/test", Title: "test"}, {Name: "ship/docs", Title: "docs"}}
	idle.Next = "ship/test"
	require.Equal(t, []TaskLine{
		line(0, "ship", "ship it", LineWorking),
		line(1, "ship/build", "build", LineDone),
		line(1, "ship/test", "test", LineWorking),
		line(1, "ship/docs", "docs", LineOpen),
	}, MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{idle}}, "s1"))

	// A task that is done is ticked with its todos.
	done := gnovm.MemGoal{Name: "ship", Title: "ship it", Status: "done", Steps: []gnovm.MemStep{{Name: "ship/build", Title: "build", Status: "done"}}}
	require.Equal(t, []TaskLine{
		line(0, "ship", "ship it", LineDone),
		line(1, "ship/build", "build", LineDone),
	}, MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{done}}, "s1"))

	// Standing two todos down in a step: every todo on the way down has a
	// line under the one it is a todo of, with its own todos beside it, so
	// the session's stack reads down the tree. A todo on the way is in
	// progress though the session only passed through it; one that was
	// dropped shows as dropped. What else the session has open at the top
	// comes last.
	list := gnovm.MemList{
		Goals: []gnovm.MemGoal{ship},
		In:    "ship/test/race",
		Path: []gnovm.MemLevel{
			{Name: "ship/test", Steps: []gnovm.MemStep{
				{Name: "ship/test/unit", Title: "the unit tests", Status: "done"},
				{Name: "ship/test/race", Title: "find the race"},
				{Name: "ship/test/old", Title: "an old idea", Status: "dropped"},
				{Name: "ship/test/lint", Title: "lint", Doing: "s2"},
			}},
			{Name: "ship/test/race", Steps: []gnovm.MemStep{
				{Name: "ship/test/race/rerun", Title: "run it again", Doing: "s1"},
				{Name: "ship/test/race/why"},
			}},
		},
		Tops: []gnovm.MemRow{{Name: "rename-port-flag", Title: "rename the port flag"}},
	}
	require.Equal(t, []TaskLine{
		line(0, "ship", "ship it", LineWorking),
		line(1, "ship/build", "build", LineDone),
		line(1, "ship/test", "test", LineWorking),
		line(2, "ship/test/unit", "the unit tests", LineDone),
		line(2, "ship/test/race", "find the race", LineWorking),
		line(3, "ship/test/race/rerun", "run it again", LineWorking),
		line(3, "ship/test/race/why", "`why`", LineOpen),
		line(2, "ship/test/old", "an old idea", LineDropped),
		line(2, "ship/test/lint", "lint", LineOpen),
		line(1, "ship/docs", "docs", LineOpen),
		of(LineTop, "rename-port-flag", "rename the port flag"),
	}, MemLines(list, "s1"))

	// Other work taken up from inside the task: it is the task in hand, a
	// todo with none under it, and the todo the session stood in is the
	// way back, after it.
	flag := gnovm.MemGoal{Name: "rename-port-flag", Title: "rename the port flag"}
	require.Equal(t, []TaskLine{
		line(0, "rename-port-flag", "rename the port flag", LineWorking),
		of(LineBack, "ship/test/race", "find the race"),
		of(LineBack, "old-task/a", "an older one"),
		of(LineTop, "tidy-changelog", "tidy the changelog"),
	}, MemLines(gnovm.MemList{
		Goals: []gnovm.MemGoal{flag},
		In:    "rename-port-flag",
		Back:  []gnovm.MemBack{{Name: "ship/test/race", Title: "find the race"}, {Name: "old-task/a", Title: "an older one"}},
		Tops:  []gnovm.MemRow{{Name: "tidy-changelog", Title: "tidy the changelog"}},
	}, "s1"))

	// A todo entered where it belongs, under another todo of the same
	// task: the step the session stood in reads as the way back, in its
	// own place in the tree, and is not in progress while the session is
	// elsewhere. The task's own line, which holds them both, stays.
	ship.Steps = append(ship.Steps, gnovm.MemStep{Name: "ship/readme", Title: "a README", Doing: "s1"})
	back := of(LineBack, "ship/test/race", "find the race")
	back.Depth = 1
	require.Equal(t, []TaskLine{
		line(0, "ship", "ship it", LineWorking),
		line(1, "ship/build", "build", LineDone),
		back,
		line(1, "ship/docs", "docs", LineOpen),
		line(1, "ship/readme", "a README", LineWorking),
	}, MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{ship}, In: "ship/readme", Back: []gnovm.MemBack{{Name: "ship/test/race", Title: "find the race"}}}, "s1"))

	// The way back into the very step the session stands in is a line of
	// its own: the step's line is one in progress, with the todo the
	// session stands in under it.
	require.Equal(t, []TaskLine{
		line(0, "ship", "ship it", LineWorking),
		line(1, "ship/build", "build", LineDone),
		line(1, "ship/test", "test", LineWorking),
		line(2, "ship/test/lint", "lint", LineWorking),
		line(1, "ship/docs", "docs", LineOpen),
		line(1, "ship/readme", "a README", LineWorking),
		of(LineBack, "ship/test/race", "find the race"),
	}, MemLines(gnovm.MemList{
		Goals: []gnovm.MemGoal{ship},
		In:    "ship/test/lint",
		Path:  []gnovm.MemLevel{{Name: "ship/test", Steps: []gnovm.MemStep{{Name: "ship/test/lint", Title: "lint"}}}},
		Back:  []gnovm.MemBack{{Name: "ship/test/race", Title: "find the race"}},
	}, "s1"))
}

// The way back into another task brings that task's tree (spec/DECISIONS.md
// item 525; Jae, of other work taken up deep in a tree: "i don't see that
// previous todo tree anymore"): after the tree in hand, drawn down to the
// todo the session goes back to, whose line reads as the way back, with no
// line in progress. A way back into a task drawn already reads so in that
// tree, by its own line or the line that holds it; a task with no todos is
// its one line; a tree that lacks the todo is followed by its line.
func TestMemLinesDrawTheWayBack(t *testing.T) {
	line := func(depth int, kind LineKind, name, title string, state LineState) TaskLine {
		return TaskLine{Name: name, Title: title, AtWork: title, State: state, Kind: kind, Depth: depth}
	}
	login := gnovm.MemGoal{Name: "asked-login", Title: "asked: fix the login page", Steps: []gnovm.MemStep{
		{Name: "asked-login/find-bug", Title: "find the bug", Doing: "s1"},
		{Name: "asked-login/fix", Title: "fix it"},
	}}
	build := gnovm.MemGoal{Name: "build", Title: "build the feature", Next: "build/code", Steps: []gnovm.MemStep{
		{Name: "build/design", Title: "design it", Status: "done"},
		{Name: "build/code", Title: "write the code", Doing: "s1"},
		{Name: "build/test", Title: "test it"},
	}}
	code := gnovm.MemLevel{Name: "build/code", Steps: []gnovm.MemStep{
		{Name: "build/code/parser", Title: "the parser", Doing: "s1"},
		{Name: "build/code/lexer", Title: "the lexer"},
	}}
	inHand := []TaskLine{
		line(0, LineStep, "asked-login", "asked: fix the login page", LineWorking),
		line(1, LineStep, "asked-login/find-bug", "find the bug", LineWorking),
		line(1, LineStep, "asked-login/fix", "fix it", LineOpen),
	}
	buildTree := []TaskLine{
		line(0, LineWay, "build", "build the feature", LineOpen),
		line(1, LineWay, "build/design", "design it", LineDone),
		line(1, LineWay, "build/code", "write the code", LineOpen),
		line(2, LineBack, "build/code/parser", "the parser", LineOpen),
		line(2, LineWay, "build/code/lexer", "the lexer", LineOpen),
		line(1, LineWay, "build/test", "test it", LineOpen),
	}
	require.Equal(t, append(slices.Clone(inHand), buildTree...), MemLines(gnovm.MemList{
		Goals: []gnovm.MemGoal{login},
		In:    "asked-login/find-bug",
		Back:  []gnovm.MemBack{{Name: "build/code/parser", Title: "the parser", Goal: &build, Path: []gnovm.MemLevel{code}}},
	}, "s1"))

	// Taken up from the task itself, a task with no todos, and a tree
	// that does not reach the todo.
	require.Equal(t, append(slices.Clone(inHand),
		line(0, LineBack, "build", "build the feature", LineOpen),
		line(1, LineWay, "build/design", "design it", LineDone),
		line(1, LineWay, "build/code", "write the code", LineOpen),
		line(1, LineWay, "build/test", "test it", LineOpen),
	), MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{login}, In: "asked-login/find-bug",
		Back: []gnovm.MemBack{{Name: "build", Title: "build the feature", Goal: &build}}}, "s1"))
	lone := gnovm.MemGoal{Name: "tidy", Title: "tidy up"}
	require.Equal(t, append(slices.Clone(inHand), line(0, LineBack, "tidy", "tidy up", LineOpen)),
		MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{login}, In: "asked-login/find-bug",
			Back: []gnovm.MemBack{{Name: "tidy", Title: "tidy up", Goal: &lone}}}, "s1"))
	require.Equal(t, append(slices.Clone(inHand),
		line(0, LineWay, "build", "build the feature", LineOpen),
		line(1, LineWay, "build/design", "design it", LineDone),
		line(1, LineWay, "build/code", "write the code", LineOpen),
		line(1, LineWay, "build/test", "test it", LineOpen),
		line(0, LineBack, "build/code/gone", "`gone`", LineOpen),
	), MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{login}, In: "asked-login/find-bug",
		Back: []gnovm.MemBack{{Name: "build/code/gone", Goal: &build}}}, "s1"))

	// Two taken up, one inside the other, from two tasks: each tree in
	// turn, the nearest first, and the tops after them.
	port := gnovm.MemGoal{Name: "asked-port", Title: "asked: which port?"}
	require.Equal(t, append(append([]TaskLine{
		line(0, LineStep, "asked-port", "asked: which port?", LineWorking),
	}, line(0, LineWay, "asked-login", "asked: fix the login page", LineOpen),
		line(1, LineBack, "asked-login/find-bug", "find the bug", LineOpen),
		line(1, LineWay, "asked-login/fix", "fix it", LineOpen)),
		append(slices.Clone(buildTree), line(0, LineTop, "tidy", "tidy up", LineOpen))...,
	), MemLines(gnovm.MemList{
		Goals: []gnovm.MemGoal{port},
		In:    "asked-port",
		Back: []gnovm.MemBack{
			{Name: "asked-login/find-bug", Title: "find the bug", Goal: &login},
			{Name: "build/code/parser", Title: "the parser", Goal: &build, Path: []gnovm.MemLevel{code}},
		},
		Tops: []gnovm.MemRow{{Name: "tidy", Title: "tidy up"}},
	}, "s1"))

	// A way back into a task a nearer one drew already (mem gives its
	// tree once): the line of that todo in that tree reads so, else the
	// nearest that holds it off that tree's way down; none of them twice.
	for _, c := range []struct {
		name, title string
		at          int
		depth       int
	}{
		{"build/test", "test it", 5, 1},
		{"build/code/lexer/tokens", "the tokens", 4, 2},
	} {
		want := append(slices.Clone(inHand), buildTree...)
		want[len(inHand)+c.at] = line(c.depth, LineBack, c.name, c.title, LineOpen)
		require.Equal(t, want, MemLines(gnovm.MemList{
			Goals: []gnovm.MemGoal{login},
			In:    "asked-login/find-bug",
			Back: []gnovm.MemBack{
				{Name: "build/code/parser", Title: "the parser", Goal: &build, Path: []gnovm.MemLevel{code}},
				{Name: c.name, Title: c.title},
			},
		}, "s1"), c.name)
	}
	// One that tree does not draw, which only lines on its way down hold:
	// a line of its own, and the way down stays as it was.
	require.Equal(t, slices.Concat(inHand, buildTree, []TaskLine{line(0, LineBack, "build/code/zzz", "the last one", LineOpen)}), MemLines(gnovm.MemList{
		Goals: []gnovm.MemGoal{login},
		In:    "asked-login/find-bug",
		Back: []gnovm.MemBack{
			{Name: "build/code/parser", Title: "the parser", Goal: &build, Path: []gnovm.MemLevel{code}},
			{Name: "build/code/zzz", Title: "the last one"},
		},
	}, "s1"))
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
			out = append(out, strings.Repeat("·", l.Depth)+string(l.Kind)+":"+l.State.String()+":"+l.Title)
		}
		return out
	}

	require.Equal(t, []string{":working:ship it", "·:working:build", "·:open:test"}, words(mem(`mem.Todo("ship it", "build", "test").Push()`)))
	require.Equal(t, []string{":working:ship it", "·:working:build", "·:open:test"}, words(mem(`mem.Next()`)))
	require.Equal(t, []string{"ship", "ship/build"}, stack)

	// Filed at the top, for later.
	require.Equal(t, []string{":working:ship it", "·:working:build", "·:open:test", "top:open:rename the port flag"},
		words(mem(`mem.Later("rename the port flag")`)))
	// Filed under the todo in hand: a line under its line.
	require.Equal(t, []string{":working:ship it", "·:working:build", "··:open:pick the compiler", "·:open:test", "top:open:rename the port flag"},
		words(mem(`mem.Todo("pick the compiler")`)))
	// A read hands over no list.
	handed := len(lists)
	mem(`println(mem.Show())`)
	require.Equal(t, handed, len(lists), "a read changes nothing")

	// The other work taken up: it is in hand, and the way back is shown,
	// in the tree it goes back to, with nothing there in progress.
	require.Equal(t, []string{":working:rename the port flag", "way:open:ship it", "·back:open:build", "··way:open:pick the compiler", "·way:open:test"},
		words(mem(`mem.Frame("rename-port-flag").Push()`)))
	// Closed: the session is back, and the list is the task's again.
	require.Equal(t, []string{":working:ship it", "·:working:build", "··:open:pick the compiler", "·:open:test"},
		words(mem(`mem.Pop("the flag is --listen now")`)))
	require.Equal(t, []string{"ship", "ship/build"}, stack)
}

// A tree of the way back keeps what was dropped as dropped: only what was
// in progress there reads as open (item 527).
func TestAWayBackTreeKeepsWhatWasDropped(t *testing.T) {
	ship := gnovm.MemGoal{Name: "ship", Title: "ship it", Steps: []gnovm.MemStep{
		{Name: "ship/build", Title: "build", Status: "dropped"},
		{Name: "ship/test", Title: "test", Doing: "s1"},
	}}
	list := gnovm.MemList{
		Goals: []gnovm.MemGoal{{Name: "flag", Title: "rename the flag"}},
		In:    "flag",
		Back:  []gnovm.MemBack{{Name: "ship/test", Title: "test", Goal: &ship}},
	}
	states := map[string]LineState{}
	for _, l := range MemLines(list, "s1") {
		states[l.Name] = l.State
	}
	if states["ship/build"] != LineDropped || states["ship/test"] != LineOpen {
		t.Errorf("the tree of the way back reads %v, want the dropped todo dropped and the one in progress open", states)
	}
}

// A task dropped itself, with its todos, reads as dropped, its own line too
// (item 527).
func TestADroppedTaskReadsAsDropped(t *testing.T) {
	old := gnovm.MemGoal{Name: "old", Title: "the old plan", Status: "dropped", Steps: []gnovm.MemStep{
		{Name: "old/a", Title: "a", Status: "dropped"},
	}}
	lines := MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{old}}, "s1")
	if len(lines) != 2 || lines[0].State != LineDropped || lines[1].State != LineDropped {
		t.Errorf("a dropped task reads %+v, want its line and its todo dropped", lines)
	}
}

// The todos under a todo off the way down come after its line, as far
// down as mem gave them, folded: the list keeps them out of sight until
// the line above is opened (Jae, 1 January 2027: "ctrl+T should let me use
// arrows and space to close, dive in, collapse, etc."; spec/DECISIONS.md
// item 528). So do those under the todos at the top, of their kind, and
// under a todo off the way in a tree of the way back. The way down's own
// todos are in sight, and forgotten ones are left out. A line some of whose
// todos mem left out for room says so, but on the way down, whose todos
// are the way's own. A way back that takes the place of a line that holds
// it (item 525) is never a folded line, and the lines folded under the
// line it takes the place of go with that line, unless they are its own.
func TestMemLinesFoldWhatIsUnderATodoOffTheWay(t *testing.T) {
	line := func(depth int, name, title string, state LineState) TaskLine {
		return TaskLine{Name: name, Title: title, AtWork: title, State: state, Depth: depth}
	}
	fold := func(depth int, name, title string, state LineState) TaskLine {
		l := line(depth, name, title, state)
		l.Folded = true
		return l
	}
	// more is a line some of whose todos mem left out: so it says, but on
	// the way down, whose todos are the way's own.
	more := func(l TaskLine) TaskLine {
		l.More = true
		return l
	}
	ship := gnovm.MemGoal{Name: "ship", Title: "ship it", Steps: []gnovm.MemStep{
		{Name: "ship/build", Title: "build", Status: "done", Steps: []gnovm.MemStep{
			{Name: "ship/build/lint", Title: "lint", Status: "done", More: true, Steps: []gnovm.MemStep{
				{Name: "ship/build/lint/vet", Title: "vet", Status: "done"},
			}},
			{Name: "ship/build/gone", Status: "forgotten"},
			{Name: "ship/build/old", Title: "an old idea", Status: "dropped"},
		}},
		{Name: "ship/test", Title: "test", Doing: "s1", More: true, Steps: []gnovm.MemStep{
			{Name: "ship/test/race", Title: "find the race", Doing: "s1"},
			{Name: "ship/test/flaky", Title: "the flaky one", Steps: []gnovm.MemStep{
				{Name: "ship/test/flaky/log", Title: "read its log"},
			}},
		}},
		{Name: "ship/docs", Title: "docs", More: true, Steps: []gnovm.MemStep{
			{Name: "ship/docs/readme", Title: "the README"},
		}},
	}}
	built := []TaskLine{
		line(1, "ship/build", "build", LineDone),
		more(fold(2, "ship/build/lint", "lint", LineDone)),
		fold(3, "ship/build/lint/vet", "vet", LineDone),
		fold(2, "ship/build/old", "an old idea", LineDropped),
	}
	tidy := gnovm.MemRow{Name: "tidy", Title: "tidy up", More: true, Steps: []gnovm.MemStep{{Name: "tidy/changelog", Title: "the changelog", Status: "done"}}}
	require.Equal(t, slices.Concat([]TaskLine{line(0, "ship", "ship it", LineWorking)}, built, []TaskLine{
		line(1, "ship/test", "test", LineWorking),
		line(2, "ship/test/race", "find the race", LineWorking),
		line(2, "ship/test/flaky", "the flaky one", LineOpen),
		fold(3, "ship/test/flaky/log", "read its log", LineOpen),
		more(line(2, "ship/test/slow", "the slow one", LineOpen)),
		more(line(1, "ship/docs", "docs", LineOpen)),
		fold(2, "ship/docs/readme", "the README", LineOpen),
		{Name: "tidy", Title: "tidy up", AtWork: "tidy up", State: LineOpen, Kind: LineTop, More: true},
		{Name: "tidy/changelog", Title: "the changelog", AtWork: "the changelog", State: LineDone, Kind: LineTop, Depth: 1, Folded: true},
	}), MemLines(gnovm.MemList{
		Goals: []gnovm.MemGoal{ship},
		In:    "ship/test/race",
		Path: []gnovm.MemLevel{{Name: "ship/test", Steps: []gnovm.MemStep{
			{Name: "ship/test/race", Title: "find the race", Doing: "s1"},
			{Name: "ship/test/flaky", Title: "the flaky one"},
			{Name: "ship/test/slow", Title: "the slow one", More: true},
		}}},
		Tops: []gnovm.MemRow{tidy},
	}, "s1"))

	// Other work taken up in the same task from a todo off the way down to
	// it: the way back takes the place of the line that holds it, without
	// the lines folded under that one; a way back to a todo of the task
	// itself keeps its own.
	readme := ship
	readme.Steps = append(slices.Clone(ship.Steps), gnovm.MemStep{Name: "ship/readme", Title: "a README", Doing: "s1"})
	back := func(depth int, name, title string) TaskLine {
		return TaskLine{Name: name, Title: title, AtWork: title, State: LineOpen, Kind: LineBack, Depth: depth}
	}
	require.Equal(t, slices.Concat([]TaskLine{line(0, "ship", "ship it", LineWorking)}, built, []TaskLine{
		back(1, "ship/test/race", "find the race"),
		more(line(1, "ship/docs", "docs", LineOpen)),
		fold(2, "ship/docs/readme", "the README", LineOpen),
		line(1, "ship/readme", "a README", LineWorking),
	}), MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{readme}, In: "ship/readme",
		Back: []gnovm.MemBack{{Name: "ship/test/race", Title: "find the race"}}}, "s1"))
	readme.Steps[1].Doing = ""
	require.Equal(t, slices.Concat([]TaskLine{line(0, "ship", "ship it", LineWorking)}, built, []TaskLine{
		more(line(1, "ship/test", "test", LineOpen)),
		fold(2, "ship/test/race", "find the race", LineOpen),
		fold(2, "ship/test/flaky", "the flaky one", LineOpen),
		fold(3, "ship/test/flaky/log", "read its log", LineOpen),
		more(back(1, "ship/docs", "docs")),
		fold(2, "ship/docs/readme", "the README", LineOpen),
		line(1, "ship/readme", "a README", LineWorking),
	}), MemLines(gnovm.MemList{Goals: []gnovm.MemGoal{readme}, In: "ship/readme",
		Back: []gnovm.MemBack{{Name: "ship/docs", Title: "docs"}}}, "s1"))

	// In a tree of the way back, the lines under a todo off the way are
	// folded too; a way back into that tree whose todo is one of them
	// takes the place of the line in sight that holds it.
	way := func(depth int, name, title string, state LineState, folded bool) TaskLine {
		return TaskLine{Name: name, Title: title, AtWork: title, State: state, Kind: LineWay, Depth: depth, Folded: folded}
	}
	build := gnovm.MemGoal{Name: "build", Title: "build the feature", Steps: []gnovm.MemStep{
		{Name: "build/code", Title: "write the code", Doing: "s1", Steps: []gnovm.MemStep{
			{Name: "build/code/parser", Title: "the parser", Doing: "s1"},
		}},
		{Name: "build/test", Title: "test it", Steps: []gnovm.MemStep{
			{Name: "build/test/unit", Title: "unit tests", Steps: []gnovm.MemStep{
				{Name: "build/test/unit/fast", Title: "the fast ones"},
			}},
		}},
	}}
	flag := gnovm.MemGoal{Name: "flag", Title: "rename the flag"}
	list := gnovm.MemList{
		Goals: []gnovm.MemGoal{flag},
		In:    "flag",
		Back: []gnovm.MemBack{{Name: "build/code/parser", Title: "the parser", Goal: &build, Path: []gnovm.MemLevel{
			{Name: "build/code", Steps: []gnovm.MemStep{{Name: "build/code/parser", Title: "the parser", Doing: "s1"}}},
		}}},
	}
	tree := []TaskLine{
		line(0, "flag", "rename the flag", LineWorking),
		way(0, "build", "build the feature", LineOpen, false),
		way(1, "build/code", "write the code", LineOpen, false),
		back(2, "build/code/parser", "the parser"),
		way(1, "build/test", "test it", LineOpen, false),
	}
	require.Equal(t, slices.Concat(tree, []TaskLine{
		way(2, "build/test/unit", "unit tests", LineOpen, true),
		way(3, "build/test/unit/fast", "the fast ones", LineOpen, true),
	}), MemLines(list, "s1"))
	list.Back = append(list.Back, gnovm.MemBack{Name: "build/test/unit/fast", Title: "the fast ones"})
	tree[4] = back(1, "build/test/unit/fast", "the fast ones")
	require.Equal(t, tree, MemLines(list, "s1"))
}
