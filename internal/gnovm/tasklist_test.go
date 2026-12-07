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
	"encoding/json"
	"strconv"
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

// A session's task list holds every todo it has open, wherever it filed it:
// the task in hand with its steps, the open todos under the one it stands
// in, the way back from a todo it entered from outside, and its other open
// todos at the top. A list of the task in hand alone did not show a todo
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
	require.Empty(t, list.Under)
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
	require.Equal(t, []MemRow{{Name: "build-greet/go-mod/pick-module-path", Title: "pick the module path"}}, list.Under)
	require.Equal(t, []string{"rename-port-flag"}, rowNames(list.Tops))

	// Another session has none of it: the list is the session's own.
	list = s.tasks(t, "s2")
	require.Empty(t, list.Goals)
	require.Empty(t, list.In)
	require.Empty(t, list.Under)
	require.Empty(t, list.Back)
	require.Empty(t, list.Tops)
	// At the root, the task in hand is the one gnosh names.
	list = s.tasks(t, "s2", "build-greet")
	require.Len(t, list.Goals, 1)
	require.Equal(t, "build-greet", list.Goals[0].Name)
	require.Empty(t, list.Tops, "another session's todos at the top are not this one's")

	// Other work taken up at once: it is the task in hand, the todo the
	// session stood in is the way back, and its task is not listed twice.
	s.said("s1", `mem.Later("answer the port question").Push()`)
	list = s.tasks(t, "s1")
	require.Equal(t, "answer-port-question", list.Goals[0].Name)
	require.Equal(t, "answer-port-question", list.In)
	require.Empty(t, list.Under)
	require.Equal(t, []MemRow{{Name: "build-greet/go-mod", Title: "go.mod"}}, list.Back)
	require.Equal(t, []string{"rename-port-flag"}, rowNames(list.Tops))

	// One from inside another: the way back is each step of it, nearest
	// first.
	s.said("s1", `mem.Later("look up the port list").Push()`)
	list = s.tasks(t, "s1")
	require.Equal(t, "look-up-port-list", list.Goals[0].Name)
	require.Equal(t, []string{"answer-port-question", "build-greet/go-mod"}, rowNames(list.Back))
	require.Equal(t, []string{"rename-port-flag"}, rowNames(list.Tops))

	// Closed one after the other, the way back shortens, and the session
	// stands where it stood: the task, the todo under the one in hand, and
	// what it filed at the top.
	s.said("s1", `mem.Pop("8080 and 9090 are taken")`)
	list = s.tasks(t, "s1")
	require.Equal(t, "answer-port-question", list.Goals[0].Name)
	require.Equal(t, []string{"build-greet/go-mod"}, rowNames(list.Back))
	s.said("s1", `mem.Pop("told the user: 8080 and 9090 are taken")`)
	list = s.tasks(t, "s1")
	require.Equal(t, "build-greet", list.Goals[0].Name)
	require.Equal(t, "build-greet/go-mod", list.In)
	require.Equal(t, []string{"build-greet/go-mod/pick-module-path"}, rowNames(list.Under))
	require.Empty(t, list.Back)
	require.Equal(t, []string{"rename-port-flag"}, rowNames(list.Tops), "a todo closed is no longer listed, and one still open is")

	// A todo entered where it belongs, under another todo of the plan: the
	// way back is the step the session stood in, which the task's own
	// steps hold.
	s.said("s1", `mem.Frame("build-greet").Todo("a README").Push()`)
	list = s.tasks(t, "s1")
	require.Equal(t, "build-greet", list.Goals[0].Name)
	require.Equal(t, "build-greet/readme", list.In)
	require.Equal(t, []string{"build-greet/go-mod"}, rowNames(list.Back))
	require.Empty(t, list.Under)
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
