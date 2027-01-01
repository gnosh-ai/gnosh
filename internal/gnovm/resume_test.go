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
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// said runs code as who and returns what that one call wrote to the
// story's transcript: its output, its pushes and pops, and the hint after
// a pop.
func (s *framesStory) said(who, code string) string {
	from := s.out.Len()
	s.run(who, "", code)
	return s.out.String()[from:]
}

// Other work the user asks for while a session stands in a todo is a todo
// of its own, at the top or where it belongs, entered from where the
// session stands: the todo it stood in stays open under it, mem keeps that
// todo as where the session goes on (Resume) and shows it, and closing the
// new todo, or leaving it, says the session is back there. (The Studio, 7
// December: such work was made a todo of the todo in hand, and the close of
// a todo at the top said nothing of the one the session stood in again.)
func TestOtherWorkIsTakenUpAndGoneBackFrom(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("build greet", "go.mod", "Hello in greet.go").Push()`)
	s.said("s1", `mem.Next()`)

	// At the top, entered at once.
	got := s.said("s1", `mem.Later("rename the port flag").Push()`)
	require.Contains(t, got, "added `rename-port-flag` \"rename the port flag\"")
	require.Contains(t, got, "[push `rename-port-flag`]")
	require.Contains(t, got, "`go-mod` \"go.mod\" stays open under it, and held by you: mem keeps it as where you go on, and popping this one brings you back to it")
	require.Equal(t, []string{"build-greet", "build-greet/go-mod", "rename-port-flag"}, s.stacks["s1"])
	last := s.calls[len(s.calls)-1].Ops
	require.Contains(t, last, memOp{Kind: "set", Name: "rename-port-flag", Field: "resume", New: "build-greet/go-mod"})

	// mem shows it, to the session and to any other.
	for _, who := range []string{"s1", "s2"} {
		show := s.said(who, `println(mem.Show())`)
		require.Contains(t, show, "then back to `build-greet/go-mod`", who)
		require.Equal(t, 1, strings.Count(show, "then back to"), who)
	}
	require.Contains(t, s.said("s2", `println(mem.Show("rename-port-flag"))`),
		"taken up from `build-greet/go-mod` \"go.mod\", which stays open: its session goes on there once this is closed")

	// Closed, a todo at the top says where the session stands again; the
	// todo it came from is as it was, and nothing points back any more.
	got = s.said("s1", `mem.Pop("the flag is --listen now, in main.go and the README")`)
	require.Contains(t, got, "done `rename-port-flag`")
	require.Contains(t, got, "next: you are back in `go-mod` \"go.mod\", where you took this one up: go on with it from where you left it, and pop it once it is done")
	require.Equal(t, []string{"build-greet", "build-greet/go-mod"}, s.stacks["s1"])
	show := s.said("s1", `println(mem.Show())`)
	require.NotContains(t, show, "then back to")
	require.Contains(t, show, "[ ] `build-greet/go-mod` \"go.mod\" (held by this session")
	require.Contains(t, show, "[x] `rename-port-flag`")

	// Where it belongs: under another todo of the plan, not the one in hand.
	got = s.said("s1", `mem.Frame("build-greet").Todo("a README").Push()`)
	require.Contains(t, got, "added `readme` \"a README\"")
	require.Contains(t, got, "`go-mod` \"go.mod\" stays open under it")
	require.Contains(t, s.said("s1", `println(mem.Show())`), "then back to `build-greet/go-mod`")
	got = s.said("s1", `mem.Pop("README.md says how to run it")`)
	require.Contains(t, got, "next: you are back in `go-mod` \"go.mod\", where you took this one up")

	// One from inside another: each keeps the one before it, and each
	// close steps back one.
	s.said("s1", `mem.Later("answer the port question").Push()`)
	got = s.said("s1", `mem.Later("look up the port list").Push()`)
	require.Contains(t, got, "`answer-port-question`")
	show = s.said("s2", `println(mem.Show())`)
	require.Contains(t, show, "then back to `build-greet/go-mod`")
	require.Contains(t, show, "then back to `answer-port-question`")
	got = s.said("s1", `mem.Pop("8080 and 9090 are taken")`)
	require.Contains(t, got, "next: you are back in `answer-port-question`")
	got = s.said("s1", `mem.Pop("told the user: 8080 and 9090 are taken")`)
	require.Contains(t, got, "next: you are back in `go-mod`")

	// Left open, it is nobody's, nobody goes on from it, and the session is
	// told where it stands again.
	s.said("s1", `mem.Later("tidy the changelog").Push()`)
	got = s.said("s1", `mem.Leave("the user wants it after the release")`)
	require.Contains(t, got, "left `tidy-changelog` open")
	require.Contains(t, got, "you are back in `go-mod` \"go.mod\", where you took this one up: go on with it")
	show = s.said("s1", `println(mem.Show())`)
	require.NotContains(t, show, "then back to")
	require.Contains(t, show, "[ ] `tidy-changelog`")

	// Entered again from the root, it is no todo taken up from another.
	s.said("s3", `mem.Frame("tidy-changelog").Push()`)
	require.NotContains(t, s.said("s3", `println(mem.Show())`), "then back to")
	s.said("s3", `mem.Leave()`)

	// A todo under the one in hand is that todo's own work, as before.
	got = s.said("s1", `mem.Todo("pick the module path").Push()`)
	require.Contains(t, got, "added `pick-module-path`")
	require.NotContains(t, got, "stays open under it")
	require.NotContains(t, s.said("s1", `println(mem.Show())`), "then back to")

	// A mem rebuilt from the journal alone shows the same.
	rebuilt, err := openMemRealm(newBase(), t.TempDir())
	require.NoError(t, err)
	defer rebuilt.close()
	rebuilt.clock = s.r.clock
	for _, c := range s.calls {
		require.NoError(t, rebuilt.applyNow(c.Ops, c.At))
	}
	s.check(rebuilt, "the rebuild")
	for _, code := range []string{`println(mem.Show())`, `println(mem.Show("tidy-changelog"))`, `println(mem.JSON())`} {
		live, err := s.r.run(code, "s2")
		require.NoError(t, err, live.Output)
		again, err := rebuilt.run(code, "s2")
		require.NoError(t, err, again.Output)
		require.Equal(t, live.Output, again.Output, code)
	}
}

// The way back from work taken up in the middle of a deep task is one call
// (spec/DECISIONS.md item 525; Jae, 1 January 2027: asked to "drop the new
// thing and work on the old thing again", his chat took long "thinking
// about how to get there"). Drop of the todo taken up, from a todo under
// it, pops every frame of it and drops it; mem.Frame(name).Leave leaves
// them all open; either lands where the work was taken up. Every refusal on
// the way there names that one call in the frame line's words: a push of
// the old work, a close of it, and a Leave that names a todo; and a
// mem.Leave that leaves one todo of the taken-up work, landing in that
// work, says the same.
func TestTheWayBackIsOneCall(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("build the feature", "write the code", "test it").Push()`)
	s.said("s1", `mem.Next()`)
	s.said("s1", `mem.Todo("the parser", "the lexer")`)
	s.said("s1", `mem.Next()`)
	old := []string{"build-feature", "build-feature/write-code", "build-feature/write-code/parser"}
	require.Equal(t, old, s.stacks["s1"])
	s.said("s1", `mem.Later("fix the login page").Push()`)
	s.said("s1", "mem.Todo(\"find the bug\")\nmem.Todo(\"fix it\")")
	s.said("s1", `mem.Next()`)
	s.said("s1", `mem.Think("bug", "the click handler is never attached")`)
	inner := append(slices.Clone(old), "fix-login-page", "fix-login-page/find-bug")
	require.Equal(t, inner, s.stacks["s1"])
	way := "if the user asked to go back to `parser`: mem.Drop(\"fix-login-page\", \"why\") if they gave it up, else mem.Frame(\"fix-login-page\").Leave(\"why\") to leave it open"

	// The old work pushed, closed, or named to mem.Leave: refused, each
	// with the way back, and the stack as it was.
	for _, c := range []struct{ code, says string }{
		{`mem.Frame("build-feature/write-code/parser").Push()`, "is on your stack already, under `find-bug`, the todo you are in now; " + way + "; if not, finish `find-bug` and pop it with what came of it"},
		{`mem.Frame("build-feature").Push()`, "is on your stack already, under `find-bug`, the todo you are in now; " + way + "; if not, finish `find-bug` and pop it with what came of it"},
		{`mem.Drop("build-feature", "the user wants the login page first")`, "you are still in `find-bug`: pop or drop it before `build-feature`; " + way},
		{`mem.Done("build-feature/write-code/parser", "done already")`, "you are still in `find-bug`: pop or drop it before `parser`; " + way},
		{`mem.Leave("build-feature/write-code/parser", "back to it")`, "mem.Leave(\"why\") leaves the todo you are in, `find-bug`, and no other; " + way},
		{`mem.Leave("fix-login-page", "back to the parser")`, "mem.Leave(\"why\") leaves the todo you are in, `find-bug`, and no other; to leave `fix-login-page` open with the todos of it above it: mem.Frame(\"fix-login-page\").Leave(\"why\")"},
		{`mem.Leave("fix-login-page")`, "and no other; to leave `fix-login-page` open"},
		{`mem.Frame("build-feature/write-code").Leave("back to it")`, "you are still in `find-bug`: mem.Leave(\"why\") leaves it, and so on down to `write-code`; " + way},
		{`mem.Frame("build-feature/test").Leave()`, "is not on your stack, so there is nothing of it to leave"},
	} {
		got := s.said("s1", c.code)
		require.Contains(t, got, "error: ", c.code)
		require.Contains(t, got, c.says, c.code)
		require.Equal(t, inner, s.stacks["s1"], c.code)
	}

	// Dropped: both frames pop, the topmost first, with their thoughts,
	// and the session is back in the parser.
	got := s.said("s1", `mem.Drop("fix-login-page", "the user dropped it, back to the parser")`)
	require.Contains(t, got, "dropped `fix-login-page`, with its open todos `fix` and `find-bug`\n")
	require.Contains(t, got, "the thoughts of `fix-login-page/find-bug`, kept: `bug`: the click handler is never attached\n")
	require.Contains(t, got, "  [pop `fix-login-page/find-bug` → dropped: the user dropped it, back to the parser]\n  [pop `fix-login-page` → dropped: the user dropped it, back to the parser]\n")
	require.Contains(t, got, "next: you are back in `parser` \"the parser\", where you took this one up: go on with it from where you left it, and pop it once it is done")
	require.Equal(t, old, s.stacks["s1"])
	show := s.said("s1", `println(mem.Show())`)
	require.Contains(t, show, "`fix-login-page` \"fix the login page\"")
	require.NotContains(t, show, "then back to")

	// Left open: both frames are left, nobody holds them, the reason is on
	// the one named, and the session is back in the parser.
	s.said("s1", `mem.Later("tidy the changelog", "read it", "fix the typos").Push()`)
	s.said("s1", `mem.Next()`)
	got = s.said("s1", `mem.Frame("tidy-changelog").Leave("the user wants it after the parser")`)
	require.Contains(t, got, "left `tidy-changelog` open, with `tidy-changelog/read`: they stay todos, held by nobody, and are off your stack; you are back in `parser` \"the parser\", where you took this one up: go on with it\n")
	require.Contains(t, got, "  [pop `tidy-changelog/read` → left open]\n  [pop `tidy-changelog` → left open: the user wants it after the parser]\n")
	require.NotContains(t, got, "thoughts", "the reason is the call's own words")
	require.Equal(t, old, s.stacks["s1"])
	show = s.said("s1", `println(mem.Show("tidy-changelog"))`)
	require.Contains(t, show, "left open: the user wants it after the parser")
	require.NotContains(t, show, "held by")

	// One todo of the taken-up work left with mem.Leave, landing in that
	// work: the receipt says how to go back, asked as the frame line asks.
	s.said("s1", `mem.Frame("tidy-changelog").Push()`)
	s.said("s1", `mem.Next()`)
	got = s.said("s1", `mem.Leave("tidy-changelog/read", "not now")`)
	require.Contains(t, got, "left `read` open: it stays a todo, held by nobody, and is off your stack; to take another todo of `tidy-changelog`:")
	require.Contains(t, got, "; if the user asked to go back to `parser`: mem.Drop(\"tidy-changelog\", \"why\") if they gave it up, else mem.Frame(\"tidy-changelog\").Leave(\"why\") to leave it open\n")
	require.Contains(t, got, "[pop `tidy-changelog/read` → left open: not now]", "the name given first is the todo left")

	// Taken up again inside it: a Drop of the first one is refused, naming
	// the todo the session is in and the nearest way back.
	s.said("s1", `mem.Later("look up the port").Push()`)
	got = s.said("s1", `mem.Drop("tidy-changelog", "not needed")`)
	require.Contains(t, got, "error: ")
	require.Contains(t, got, "you are still in `look-up-port`: pop or drop it before `tidy-changelog`; if the user asked to go back to `tidy-changelog`: mem.Drop(\"look-up-port\"")
	s.said("s1", `mem.Pop("it is 8080")`)
	s.said("s1", `mem.Leave("later")`)
	require.Equal(t, old, s.stacks["s1"])

	// A todo taken up by the name of one under it: dropping the task above
	// it, which is on no stack, pops it too.
	s.said("s1", `mem.Later("write the notes", "the intro")`)
	s.said("s1", `mem.Frame("write-notes/intro").Push()`)
	got = s.said("s1", `mem.Drop("write-notes", "not now")`)
	require.Contains(t, got, "dropped `write-notes`, with its open todos `intro`")
	require.Contains(t, got, "[pop `write-notes/intro` → dropped: not now]")
	require.Equal(t, old, s.stacks["s1"])
	s.check(s.r, "the way back")
}

// A todo of the same task taken up from another of its todos is left back
// into that other one, and the receipt says so, not "another todo of" the
// task, whose line is lower on the stack; a name given to mem.Leave of a
// todo between says how to leave down to it; and the list gives each task
// of the way back its tree once, the nearest way back first.
func TestTheWayBackWithinATaskAndAcrossTasks(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("ship the release", "build it", "write the docs").Push()`)
	s.said("s1", `mem.Next()`)
	s.said("s1", `mem.Todo("fix the flags").Push()`)
	got := s.said("s1", `mem.Leave("ship-release/build", "later")`)
	require.Contains(t, got, "error: ")
	require.Contains(t, got, "mem.Leave(\"why\") leaves the todo you are in, `fix-flags`, and no other; to leave `build` too: mem.Leave(\"why\") once for each todo down to it")
	s.said("s1", `mem.Frame("ship-release/write-docs").Push()`)
	s.said("s1", `mem.Todo("the intro").Push()`)
	require.Equal(t, []string{"ship-release", "ship-release/build", "ship-release/build/fix-flags", "ship-release/write-docs", "ship-release/write-docs/intro"}, s.stacks["s1"])
	got = s.said("s1", `mem.Frame("ship-release/write-docs").Leave("the flags first")`)
	require.Contains(t, got, "left `write-docs` open, with `write-docs/intro`: they stay todos, held by nobody, and are off your stack; you are back in `fix-flags` \"fix the flags\", where you took this one up: go on with it\n")
	require.NotContains(t, got, "to take another todo of")
	require.Equal(t, []string{"ship-release", "ship-release/build", "ship-release/build/fix-flags"}, s.stacks["s1"])

	// Across tasks, one taken up inside another: each task's tree once.
	s.said("s1", `mem.Later("answer the port question").Push()`)
	s.said("s1", `mem.Frame("ship-release/write-docs").Push()`)
	s.said("s1", `mem.Later("look up the ports").Push()`)
	list := s.tasks(t, "s1")
	require.Equal(t, "look-up-ports", list.In)
	require.Equal(t, []string{"ship-release/write-docs in ship-release", "answer-port-question in answer-port-question", "ship-release/build/fix-flags"}, backNames(list.Back))
	require.Equal(t, "ship-release/write-docs: the intro", wayDown(list.Back[0].Path))
}
