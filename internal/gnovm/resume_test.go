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
	require.Contains(t, got, "`build-greet/go-mod` \"go.mod\" stays open under it, and held by you: mem keeps it as where you go on, and popping this one brings you back to it")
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
	require.Contains(t, got, "next: you are back in `build-greet/go-mod` \"go.mod\", where you took this one up: go on with it from where you left it, and pop it once it is done")
	require.Equal(t, []string{"build-greet", "build-greet/go-mod"}, s.stacks["s1"])
	show := s.said("s1", `println(mem.Show())`)
	require.NotContains(t, show, "then back to")
	require.Contains(t, show, "[ ] `build-greet/go-mod` \"go.mod\" (held by this session")
	require.Contains(t, show, "[x] `rename-port-flag`")

	// Where it belongs: under another todo of the plan, not the one in hand.
	got = s.said("s1", `mem.Frame("build-greet").Todo("a README").Push()`)
	require.Contains(t, got, "added `build-greet/readme` \"a README\"")
	require.Contains(t, got, "`build-greet/go-mod` \"go.mod\" stays open under it")
	require.Contains(t, s.said("s1", `println(mem.Show())`), "then back to `build-greet/go-mod`")
	got = s.said("s1", `mem.Pop("README.md says how to run it")`)
	require.Contains(t, got, "next: you are back in `build-greet/go-mod` \"go.mod\", where you took this one up")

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
	require.Contains(t, got, "next: you are back in `build-greet/go-mod`")

	// Left open, it is nobody's, nobody goes on from it, and the session is
	// told where it stands again.
	s.said("s1", `mem.Later("tidy the changelog").Push()`)
	got = s.said("s1", `mem.Leave("the user wants it after the release")`)
	require.Contains(t, got, "left `tidy-changelog` \"tidy the changelog\" open")
	require.Contains(t, got, "you are back in `build-greet/go-mod` \"go.mod\", where you took this one up: go on with it")
	show = s.said("s1", `println(mem.Show())`)
	require.NotContains(t, show, "then back to")
	require.Contains(t, show, "[ ] `tidy-changelog`")

	// Entered again from the root, it is no todo taken up from another.
	s.said("s3", `mem.Frame("tidy-changelog").Push()`)
	require.NotContains(t, s.said("s3", `println(mem.Show())`), "then back to")
	s.said("s3", `mem.Leave()`)

	// A todo under the one in hand is that todo's own work, as before.
	got = s.said("s1", `mem.Todo("pick the module path").Push()`)
	require.Contains(t, got, "added `build-greet/go-mod/pick-module-path`")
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
