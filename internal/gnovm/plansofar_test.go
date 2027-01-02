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
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A push gives the plan of the todo it enters where the model lacks it
// (spec/DECISIONS.md item 526). Another session that takes up a todo deep
// in a tree is given the todos above it, each with its thoughts, and at
// each of their levels what was closed or begun, with who did it, those
// not begun counted. A push from the todo's parent gives only what was
// closed or begun under it before, which a leave had cut, and nothing
// when there is none. mem.PlanSoFar gives a level with its own thoughts,
// for gnosh.
func TestAPushGivesItsPlanSoFar(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("flaky", "repro", "cause", "rerun").Push()`)
	s.said("s1", `mem.Think("race", "flakes only under -race")`)
	first := s.said("s1", `mem.Next()`)
	require.NotContains(t, first, "so far:", "a push from the parent with nothing under it gives nothing")
	s.said("s1", `mem.Pop("fails 1 in 20")`)
	s.said("s1", `mem.Next()`)
	s.said("s1", "mem.Todo(\"timers\")\nmem.Todo(\"bisect\")\nmem.Todo(\"locks\")\nmem.Todo(\"env\")")
	s.said("s1", `mem.Next()`)
	s.said("s1", `mem.Pop("timers fine")`)
	s.said("s1", `mem.Drop("flaky/cause/bisect", "no good commit")`)
	s.said("s1", `mem.Next()`)
	s.said("s1", "mem.Todo(\"mu\")\nmem.Todo(\"rw\")")
	s.said("s1", `mem.Next()`)
	s.said("s1", `mem.Pop("mu is fine")`)
	s.said("s1", `mem.Leave("not now")`)
	require.Equal(t, []string{"flaky", "flaky/cause"}, s.stacks["s1"])

	got := s.said("s2", `mem.Frame("flaky/cause/env").Push()`)
	plan := "its plan so far:\n" +
		"  (key: [x] done, [-] dropped, [>] your todo or one above it, [ ] open)\n" +
		"  [>] `flaky` \"flaky\"; its thoughts: `race`: flakes only under -race\n" +
		"    [x] `repro` \"repro\" → fails 1 in 20 (done by session s1)\n" +
		"    [>] `cause` \"cause\"\n" +
		"      [x] `timers` \"timers\" → timers fine (done by session s1)\n" +
		"      [-] `bisect` \"bisect\" → no good commit\n" +
		"      [ ] `locks` \"locks\" (1/2 done · thought `"
	require.Contains(t, got, plan, "another session taking up a todo deep in the tree")
	require.Contains(t, got, "      [>] `env` \"env\"  ← you are here\n    1 todo not begun\n")
	require.NotContains(t, got, "its todo `", "what others did is in the plan, not beside it")

	// The todo left open, entered again from its parent: what was closed
	// under it, which the leave cut from the context, comes back.
	got = s.said("s1", `mem.Frame("flaky/cause/locks").Push()`)
	require.Contains(t, got, "its todos so far:\n  (key: [x] done)\n  [x] `mu` \"mu\" → mu is fine\n  1 todo not begun\n")
	s.said("s1", `mem.Leave()`)

	// For gnosh, a level with its own thoughts and where the session is.
	got = s.said("s1", `print(mem.PlanSoFar("flaky", "flaky"))`)
	require.Contains(t, got, "  [>] `flaky` \"flaky\"; its thoughts: `race`: flakes only under -race\n")
	require.Contains(t, got, "    [x] `repro` \"repro\" → fails 1 in 20\n", "this session's own work says no one")
	require.Empty(t, strings.TrimSpace(strings.SplitN(s.said("s1", `print(mem.PlanSoFar("flaky/cause", "flaky"))`), "\n", 2)[1]),
		"a from that is not above to gives nothing")
}

// A push into a part of a tree where nothing is done yet still gives the
// todos above it that are on no stack: their lines are the why, which
// nothing else in the context gives. A todo whose only closed todo was
// forgotten is not begun.
func TestAPushGivesTheTodosAboveItOnAFreshPlan(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("fresh", "part")`)
	s.said("s1", "mem.Frame(\"fresh/part\").Todo(\"leaf\")\nmem.Frame(\"fresh/part\").Todo(\"other\")")
	s.said("s1", `mem.Frame("fresh/part/other").Todo("gone")`)
	s.said("s1", `mem.Forget("fresh/part/other/gone")`)
	got := s.said("s2", `mem.Frame("fresh/part/leaf").Push()`)
	require.Contains(t, got, "its plan so far:\n  (key: [>] your todo or one above it)\n  [>] `fresh` \"fresh\"\n    [>] `part` \"part\"\n      [>] `leaf` \"leaf\"  ← you are here\n      1 todo not begun\n")
}

// Next from the root enters the todos above the next one on the way, and
// the push's answer gives their plan from the top, once; a /goal session's
// steps give nothing of the goal, whose work is the session's own.
func TestNextFromTheRootGivesThePlanFromTheTop(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("tidy", "sweep", "mop").Push()`)
	s.said("s1", `mem.Next()`)
	s.said("s1", `mem.Pop("swept")`)
	s.said("s1", `mem.Leave()`)
	got := s.said("s2", `mem.Next()`)
	require.Contains(t, got, "in `tidy` \"tidy\", the todo above the next one\n")
	require.Contains(t, got, "its plan so far:\n  (key: [x] done, [>] your todo or one above it)\n  [>] `tidy` \"tidy\"\n    [x] `sweep` \"sweep\" → swept (done by session s1)\n    [>] `mop` \"mop\"  ← you are here\n")
	require.Equal(t, 1, strings.Count(got, "so far:"))

	g := newFramesStory(t)
	g.said("g1", `mem.Todo("goal", "one", "two")`)
	from := g.out.Len()
	g.run("g1", "goal", `mem.Next()`)
	g.run("g1", "goal", `mem.Pop("one done")`)
	g.run("g1", "goal", `mem.Next()`)
	out := g.out.String()[from:]
	require.Contains(t, out, "in `two` \"two\"")
	require.NotContains(t, out, "so far:", "a /goal's steps are pushed in the goal's own context")
}

// A long run of closed todos folds as Show's outline does, and past its
// room the plan keeps the levels nearest the todo and says where the rest
// is.
func TestThePlanFoldsAndKeepsToItsRoom(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("big", "a", "b", "c", "d", "e", "f", "g", "h").Push()`)
	for range 7 {
		s.said("s1", `mem.Next()`)
		s.said("s1", `mem.Pop("ok")`)
	}
	s.said("s1", `mem.Leave()`)
	got := s.said("s2", `mem.Frame("big/h").Push()`)
	require.Contains(t, got, "    [x] `a` … `e`: 5 done\n    [x] `f` \"f\" → ok (done by session s1)\n    [x] `g` \"g\" → ok (done by session s1)\n    [>] `h` \"h\"  ← you are here\n")

	w := newFramesStory(t)
	w.said("s1", `mem.Todo("wide", "deep").Push()`)
	long := strings.Repeat("a long title that fills the line ", 2)
	for i := range 20 {
		w.said("s1", "mem.Todo(\""+long+string(rune('a'+i))+"\").Push()")
		w.said("s1", `mem.Leave()`)
	}
	w.said("s1", `mem.Frame("wide/deep").Push()`)
	w.said("s1", `mem.Todo("inner").Push()`)
	w.said("s1", `mem.Pop("inner done")`)
	w.said("s1", `mem.Leave()`)
	w.said("s1", `mem.Leave()`)
	got = w.said("s2", `mem.Frame("wide/deep").Push()`)
	require.Contains(t, got, "its plan so far:\n  (key: [x] done, [>] your todo or one above it)\n  [>] `wide` \"wide\"\n    [>] `deep` \"deep\"  ← you are here\n      [x] `inner` \"inner\" → inner done (done by session s1)\n  … mem.Show(\"wide\") has the rest\n",
		"the todo's own level whole, the one above cut to its own line")
}
