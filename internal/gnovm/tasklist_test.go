// Copyright (C) 2026 Jae Kwon
//
// This file is part of gnosh's GnoVM machine subsystem. It is licensed under
// the GNO Network General Public License, version 6, as published by
// NewTendermint, LLC or its successor, or any later version of that License
// that the Licensor accepts as the proxy under its section 14, by a statement
// published in the canonical copy of internal/gnovm/LICENSE.md; together with
// the Additional Terms (Strong Attribution) in that file.

package gnovm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// tasks is the task list mem gives who, with who's stack as it stands:
// mem.Tasks(), or mem.Tasks(task) when a task is named.
func (s *framesStory) tasks(t *testing.T, who string, task ...string) MemList {
	t.Helper()
	arg := ""
	if len(task) > 0 {
		arg = strconv.Quote(task[0])
	}
	call, err := s.r.call("print(mem.Tasks("+arg+"))", memContext{caller: who, stack: s.stacks[who], holding: s.holding})
	require.NoError(t, err, call.Output)
	require.Empty(t, call.Ops, "reading the task list changes nothing")
	var list MemList
	require.NoError(t, json.Unmarshal([]byte(call.Output), &list), call.Output)
	return list
}

// names lists the todos of rows, in order.
func rowNames(rows []MemRow) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Name)
	}
	return out
}

// backNames lists the todos of a way back, in order, each with the task
// whose tree it brings, if any: "todo" or "todo in task".
func backNames(rows []MemBack) []string {
	out := []string{}
	for _, r := range rows {
		name := r.Name
		if r.Goal != nil {
			name += " in " + r.Goal.Name
		}
		out = append(out, name)
	}
	return out
}

// wayDown writes a list's path on one line: each todo on it with the todos
// directly under it, by their words and how they stand.
func wayDown(path []MemLevel) string {
	var levels []string
	for _, l := range path {
		var steps []string
		for _, s := range l.Steps {
			word := s.Title
			if s.Status != "" {
				word += " (" + s.Status + ")"
			}
			if s.Doing != "" {
				word += " [" + s.Doing + "]"
			}
			steps = append(steps, word)
		}
		levels = append(levels, l.Name+": "+strings.Join(steps, ", "))
	}
	return strings.Join(levels, " | ")
}

// A session's task list holds every todo it has open, wherever it filed it:
// the task in hand with its steps, the todos on the way down to the one it
// stands in with theirs, the way back from a todo it entered from outside,
// and its other open todos at the top. A list of the task in hand alone did not show a todo
// filed at the top, which is where other work the user asks for meanwhile
// goes (Jae, 7 December 2026: he asked a session for something while it
// worked on something else, "and yet i don't see it in the list").
func TestTasksListsWhatTheSessionHasOpen(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("build greet", "go.mod", "Hello in greet.go").Push()`)
	s.said("s1", `mem.Next()`)

	// Standing in a step of the task: the task with its steps, and nothing
	// else yet.
	list := s.tasks(t, "s1")
	require.Len(t, list.Goals, 1)
	require.Equal(t, "build-greet", list.Goals[0].Name)
	require.Len(t, list.Goals[0].Steps, 2)
	require.Equal(t, "build-greet/go-mod", list.In)
	require.Equal(t, "build-greet/go-mod: ", wayDown(list.Path), "the step it stands in has nothing under it yet")
	require.Empty(t, list.Back)
	require.Empty(t, list.Tops)

	// Filed for later, at the top: it is one of the session's other todos.
	s.said("s1", `mem.Later("rename the port flag")`)
	list = s.tasks(t, "s1")
	require.Equal(t, "build-greet", list.Goals[0].Name, "the task in hand stays the task in hand")
	require.Equal(t, []MemRow{{Name: "rename-port-flag", Title: "rename the port flag"}}, list.Tops)

	// Filed under the todo in hand, and not entered: it is under it.
	s.said("s1", `mem.Todo("pick the module path")`)
	list = s.tasks(t, "s1")
	require.Equal(t, []MemLevel{{Name: "build-greet/go-mod", Steps: []MemStep{{Name: "build-greet/go-mod/pick-module-path", Title: "pick the module path"}}}}, list.Path)
	require.Equal(t, []string{"rename-port-flag"}, rowNames(list.Tops))

	// Another session has none of it: the list is the session's own.
	list = s.tasks(t, "s2")
	require.Empty(t, list.Goals)
	require.Empty(t, list.In)
	require.Empty(t, list.Path)
	require.Empty(t, list.Back)
	require.Empty(t, list.Tops)
	// At the root, the task in hand is the one gnosh names.
	list = s.tasks(t, "s2", "build-greet")
	require.Len(t, list.Goals, 1)
	require.Equal(t, "build-greet", list.Goals[0].Name)
	require.Empty(t, list.Tops, "another session's todos at the top are not this one's")

	// Other work taken up at once: it is the task in hand, the todo the
	// session stood in is the way back, with its task's tree down to it
	// (item 525), and that task is not listed twice.
	s.said("s1", `mem.Later("answer the port question").Push()`)
	list = s.tasks(t, "s1")
	require.Equal(t, "answer-port-question", list.Goals[0].Name)
	require.Equal(t, "answer-port-question", list.In)
	require.Empty(t, list.Path, "a todo at the top has no way down to it")
	require.Equal(t, []string{"build-greet/go-mod in build-greet"}, backNames(list.Back))
	require.Equal(t, "go.mod", list.Back[0].Title)
	require.Len(t, list.Back[0].Goal.Steps, 2)
	require.Equal(t, "build-greet/go-mod: pick the module path", wayDown(list.Back[0].Path))
	require.Equal(t, []string{"rename-port-flag"}, rowNames(list.Tops))

	// One from inside another: the way back is each step of it, nearest
	// first, each with its task's tree.
	s.said("s1", `mem.Later("look up the port list").Push()`)
	list = s.tasks(t, "s1")
	require.Equal(t, "look-up-port-list", list.Goals[0].Name)
	require.Equal(t, []string{"answer-port-question in answer-port-question", "build-greet/go-mod in build-greet"}, backNames(list.Back))
	require.Empty(t, list.Back[0].Path, "the way back into a task's own line goes down nowhere")
	require.Equal(t, []string{"rename-port-flag"}, rowNames(list.Tops))

	// Closed one after the other, the way back shortens, and the session
	// stands where it stood: the task, the todo under the one in hand, and
	// what it filed at the top.
	s.said("s1", `mem.Pop("8080 and 9090 are taken")`)
	list = s.tasks(t, "s1")
	require.Equal(t, "answer-port-question", list.Goals[0].Name)
	require.Equal(t, []string{"build-greet/go-mod in build-greet"}, backNames(list.Back))
	s.said("s1", `mem.Pop("told the user: 8080 and 9090 are taken")`)
	list = s.tasks(t, "s1")
	require.Equal(t, "build-greet", list.Goals[0].Name)
	require.Equal(t, "build-greet/go-mod", list.In)
	require.Equal(t, "build-greet/go-mod: pick the module path", wayDown(list.Path))
	require.Empty(t, list.Back)
	require.Equal(t, []string{"rename-port-flag"}, rowNames(list.Tops), "a todo closed is no longer listed, and one still open is")

	// A todo entered where it belongs, under another todo of the plan: the
	// way back is the step the session stood in, which the task's own
	// steps hold.
	s.said("s1", `mem.Frame("build-greet").Todo("a README").Push()`)
	list = s.tasks(t, "s1")
	require.Equal(t, "build-greet", list.Goals[0].Name)
	require.Equal(t, "build-greet/readme", list.In)
	require.Equal(t, []string{"build-greet/go-mod"}, backNames(list.Back), "the task in hand's own tree holds the way back")
	require.Equal(t, "build-greet/readme: ", wayDown(list.Path))
	s.said("s1", `mem.Pop("README.md says how to run it")`)

	// Left open, a todo taken up is the session's still, at the top.
	s.said("s1", `mem.Later("tidy the changelog").Push()`)
	s.said("s1", `mem.Leave("the user wants it after the release")`)
	list = s.tasks(t, "s1")
	require.Empty(t, list.Back)
	require.Equal(t, []string{"tidy-changelog", "rename-port-flag"}, rowNames(list.Tops), "what was filed last comes first")

	// A todo of the session's that another session took up is still listed
	// for the one that made it, and for the one that holds it, it is in
	// hand.
	s.said("s3", `mem.Frame("tidy-changelog").Push()`)
	require.Equal(t, []string{"tidy-changelog", "rename-port-flag"}, rowNames(s.tasks(t, "s1").Tops))
	list = s.tasks(t, "s3")
	require.Equal(t, "tidy-changelog", list.Goals[0].Name)
	require.Empty(t, list.Tops)
}

// The way down: for a session that stands several todos under its task, mem
// names every todo between the task and the one it stands in, each with the
// todos directly under it, done ones too, and who holds each. gnosh draws
// the list above the prompt as a tree with them, so that every frame of the
// session's stack has a line (Jae, 7 December 2026, of a session three
// todos deep: "Why don't i see todo frame stack/tree"). Until then the list
// had the task's own todos and the open todos under the one in hand, and
// nothing of what lay between.
func TestTasksNamesTheWayDown(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("build greet", "go.mod", "Hello in greet.go").Push()`)
	s.said("s1", `mem.Next()`)
	s.said("s1", `mem.Todo("pick the module path", "ask the registry", "note the path").Push()`)
	s.said("s1", `mem.Next()`)
	s.said("s1", `mem.Pop("the registry has greet free")`)
	s.said("s1", `mem.Next()`)
	s.said("s1", `mem.Todo("spell it out")`)

	list := s.tasks(t, "s1")
	require.Equal(t, "build-greet", list.Goals[0].Name)
	require.Equal(t, "build-greet/go-mod/pick-module-path/note-path", list.In)
	require.Equal(t, "build-greet/go-mod: pick the module path [s1]"+
		" | build-greet/go-mod/pick-module-path: ask the registry (done), note the path [s1]"+
		" | build-greet/go-mod/pick-module-path/note-path: spell it out", wayDown(list.Path))

	// At the root there is no way down, whatever task gnosh names.
	require.Empty(t, s.tasks(t, "s2", "build-greet").Path)
}

// stepTree writes steps on one line, each by its words and how it stands,
// with the steps under it in brackets.
func stepTree(steps []MemStep) string {
	var out []string
	for _, s := range steps {
		word := s.Title
		if s.Status != "" {
			word += " (" + s.Status + ")"
		}
		if len(s.Steps) > 0 {
			word += " [" + stepTree(s.Steps) + "]"
		}
		out = append(out, word)
	}
	return strings.Join(out, ", ")
}

// stepCount is how many steps steps holds, at every level.
func stepCount(steps []MemStep) int {
	n := len(steps)
	for _, s := range steps {
		n += stepCount(s.Steps)
	}
	return n
}

// The trees of a task list give each todo with the todos under it, as far
// down as they go, so that gnosh can open any branch of the list (Jae, 1
// January 2027: "ctrl+T should let me use arrows and space to close, dive
// in, collapse, etc."; spec/DECISIONS.md item 528): the task in hand's,
// the one the way back brings, and those of the other todos at the top.
// Below a task's own todos, forgotten ones are left out, and a tree gives
// 500 at most (maxJSONTree), level by level, saying where it left some
// out; the way down gives the todos directly under each of its todos, as
// before.
func TestTasksGivesTheTodosUnderEachTodo(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("build greet", "go.mod", "Hello in greet.go").Push()`)
	hello := s.tasks(t, "s1").Goals[0].Steps[1].Name
	s.said("s1", `mem.Frame("`+hello+`").Todo("write the func", "name it")`)
	s.said("s1", `mem.Frame("`+hello+`").Todo("test it")`)
	s.said("s1", `mem.Frame("`+hello+`").Todo("bench it")`)
	bench := s.tasks(t, "s1").Goals[0].Steps[1].Steps[2].Name
	s.said("s1", `mem.Drop("`+bench+`", "no need")`)
	s.said("s1", `mem.Forget("`+bench+`")`)
	s.said("s1", `mem.Later("tidy the changelog", "sort it")`)

	list := s.tasks(t, "s1")
	const tree = "go.mod, Hello in greet.go [write the func [name it], test it]"
	require.Equal(t, tree, stepTree(list.Goals[0].Steps))
	require.Equal(t, []string{"tidy-changelog"}, rowNames(list.Tops))
	require.Equal(t, "sort it", stepTree(list.Tops[0].Steps))

	// Other work taken up: the tree the way back brings is as deep.
	s.said("s1", `mem.Later("answer the port question").Push()`)
	list = s.tasks(t, "s1")
	require.Equal(t, []string{"build-greet in build-greet"}, backNames(list.Back))
	require.Equal(t, tree, stepTree(list.Back[0].Goal.Steps))

	// Standing two todos under the task: the way down is as it was, the
	// todos directly under each of its todos, a forgotten one too, its words
	// gone.
	s.said("s2", `mem.Frame("`+hello+`").Push()`)
	list = s.tasks(t, "s2")
	require.Equal(t, hello+": write the func, test it,  (forgotten)", wayDown(list.Path))
	for _, l := range list.Path {
		for _, step := range l.Steps {
			require.Empty(t, step.Steps, "the way down gives the todos directly under each of its todos")
		}
	}
	require.Equal(t, tree, stepTree(list.Goals[0].Steps))

	// A tree of more: 500 under the task's own todos, which take none of
	// them, level by level, so that every todo's own come before any
	// deeper; a todo some of whose own were left out says so (more).
	ops := []memOp{{Kind: "add", Name: "wide", New: "a wide task", By: "user"}, {Kind: "add", Name: "wide/a", New: "its one todo", By: "user"}}
	for i := range 30 {
		at := "wide/a/" + strconv.Itoa(i)
		ops = append(ops, memOp{Kind: "add", Name: at, New: "todo " + strconv.Itoa(i), By: "user"})
		for j := range 20 {
			ops = append(ops, memOp{Kind: "add", Name: at + "/" + strconv.Itoa(j), New: "todo " + strconv.Itoa(j), By: "user"})
		}
	}
	// And a todo of more than a level has room for: 100 of its own.
	ops = append(ops, memOp{Kind: "add", Name: "wide/b", New: "a long todo", By: "user"})
	for i := range 120 {
		ops = append(ops, memOp{Kind: "add", Name: "wide/b/" + strconv.Itoa(i), New: "turn " + strconv.Itoa(i), By: "user"})
	}
	require.NoError(t, s.r.applyNow(ops, s.now.Unix()))
	wide := s.tasks(t, "s3", "wide").Goals[0].Steps
	require.Len(t, wide, 2)
	require.Equal(t, 500, stepCount(wide[0].Steps)+stepCount(wide[1].Steps))
	a, b := wide[0], wide[1]
	require.False(t, a.More, "every todo under wide/a is given")
	require.Len(t, a.Steps, 30)
	require.Len(t, b.Steps, 100)
	require.True(t, b.More, "a level gives 100 of a todo's own")
	// 130 one level down, then 370 of 600 two levels down: 18 todos' 20,
	// 10 of the next's, and none of the last 11's.
	require.Len(t, a.Steps[17].Steps, 20)
	require.False(t, a.Steps[17].More)
	require.Len(t, a.Steps[18].Steps, 10)
	require.True(t, a.Steps[18].More)
	require.Empty(t, a.Steps[19].Steps)
	require.True(t, a.Steps[19].More)

	// Standing deeper than the tree reaches: each level of the way down
	// says which of its todos have todos under them that the tree left out,
	// those it never reached too.
	require.NoError(t, s.r.applyNow([]memOp{{Kind: "add", Name: "wide/a/25/0/x", New: "under a todo the tree never reached", By: "user"}}, s.now.Unix()))
	s.said("s3", `mem.Frame("wide/a/25/3").Push()`)
	path := s.tasks(t, "s3").Path
	require.Equal(t, []string{"wide/a", "wide/a/25", "wide/a/25/3"}, []string{path[0].Name, path[1].Name, path[2].Name})
	require.False(t, path[0].Steps[17].More)
	require.True(t, path[0].Steps[18].More)
	require.True(t, path[1].Steps[0].More, "a todo the tree never reached, with one under it")
	require.False(t, path[1].Steps[1].More, "a todo with none under it")
}

// An outline is cut once it is long enough. It starts with the todos the
// session that asks stands in, the one it works in first and then the ones
// it goes back to, and says how many open todos it had no room for. Until
// 7 December 2026 it listed the open todos in the order made and stopped: in
// a mem with many of them the newest were the ones left out, among them a
// todo just moved to the top with a session in it, and nothing said how
// many were left out (Jae, of a session's work he could not find: "Why
// don't i see todo frame stack/tree"). The person who types /mem in a
// session reads it the same way, with the session's stack as its last call
// left it.
func TestOutlineStartsWithTheTodosTheSessionStandsIn(t *testing.T) {
	t.Parallel()
	h := newTestHost(t, t.TempDir())
	ctx := context.Background()
	ok := func(session string, stack []string, code string) string {
		t.Helper()
		res, err := h.Run(ctx, RunRequest{Project: "/proj", Session: session, Name: MemVM, Code: code, Frames: stack})
		require.NoError(t, err, code)
		require.NoError(t, res.Err, res.Output)
		return res.Output
	}
	typed := func(session, args string) string {
		t.Helper()
		out, err := h.MemCommand(ctx, "/proj", session, args, nil)
		require.NoError(t, err, args)
		return out
	}
	// Thirty things asked long ago and never done: more than an outline has
	// room for.
	for i := range 30 {
		ok("s0", nil, fmt.Sprintf(`mem.Later("an older thing number %d that was asked long ago and never done", "its first step %d", "its second step %d")`, i, i, i))
	}
	// The newest todo at the top is the one a session works in.
	ok("s1", nil, `mem.Todo("build the importer", "read the file", "write the rows").Push()`)
	stack := []string{"build-importer"}
	ok("s1", stack, `mem.Next()`)
	stack = append(stack, "build-importer/read-file")

	const head = "mem: 31 todos open\ntodos:\n  [ ] `build-importer` \"build the importer\""
	left := regexp.MustCompile(`… \(cut: (\d+) more open todos at the top not listed; `)
	out := ok("s1", stack, `println(mem.Show())`)
	require.True(t, strings.HasPrefix(out, head), out)
	require.Contains(t, out, "`build-importer/read-file` \"read the file\"")
	require.Contains(t, out, "`older-thing-number-0`", "the rest follows in the order made")
	require.Regexp(t, left, out)
	require.Contains(t, out, `not listed; mem.Show("name") shows one todo, mem.Find("words") searches)`)

	// Typed by the person in that session: the same order, and the way to
	// the rest in the person's own commands.
	out = typed("s1", "")
	require.True(t, strings.HasPrefix(out, head), out)
	require.Regexp(t, left, out)
	require.Contains(t, out, "not listed; /mem show name shows one todo, /mem find words searches)")

	// A session that stands in none of it reads the order made, in which the
	// newest todo is among the ones not listed; so does the person there.
	out = ok("s2", nil, `println(mem.Show())`)
	require.True(t, strings.HasPrefix(out, "mem: 31 todos open\ntodos:\n  [ ] `older-thing-number-0`"), out)
	require.NotContains(t, out, "build-importer")
	require.Regexp(t, left, out)
	require.NotContains(t, typed("s2", ""), "build-importer")

	// Other work taken up from inside it: that is first, then the todo the
	// session goes back to.
	ok("s1", stack, `mem.Later("answer the port question").Push()`)
	stack = append(stack, "answer-port-question")
	for _, out := range []string{ok("s1", stack, `println(mem.Show())`), typed("s1", "")} {
		first, second := strings.Index(out, "`answer-port-question`"), strings.Index(out, "`build-importer` \"build the importer\"")
		older := strings.Index(out, "`older-thing-number-0`")
		require.True(t, first > 0 && first < second && second < older, out)
	}

	// An outline that has room for every todo says nothing of a cut, and is
	// in the order made but for the session's own.
	h2 := newTestHost(t, t.TempDir())
	run := func(session string, stack []string, code string) string {
		t.Helper()
		res, err := h2.Run(ctx, RunRequest{Project: "/proj", Session: session, Name: MemVM, Code: code, Frames: stack})
		require.NoError(t, err, code)
		require.NoError(t, res.Err, res.Output)
		return res.Output
	}
	run("s1", nil, `mem.Later("tidy the changelog")`)
	run("s1", nil, `mem.Todo("build the importer").Push()`)
	out = run("s1", []string{"build-importer"}, `println(mem.Show())`)
	require.NotContains(t, out, "cut:")
	require.Less(t, strings.Index(out, "`build-importer`"), strings.Index(out, "`tidy-changelog`"), out)
	out = run("s2", nil, `println(mem.Show())`)
	require.Less(t, strings.Index(out, "`tidy-changelog`"), strings.Index(out, "`build-importer`"), out)
}
