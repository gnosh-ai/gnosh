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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A todo filed under one it is no part of is moved to the top, with the
// todos under it, while its session stands in it: the names change and
// nothing else does, the session's stack follows, the names it had still
// reach it, and mem keeps the todo it was entered from as where the session
// goes on. (The Studio, 7 December: three things asked one after another
// stood one under the other, five todos deep, and every name of the last
// was the whole chain. mem had no way to take one out.)
func TestTodoFiledUnderAnotherIsMovedToTheTop(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("sort the photos").Push()`)
	s.said("s1", `mem.Todo("fix the login page").Push()`)
	s.said("s1", `mem.Todo("write the importer", "pass one", "pass two").Push()`)
	s.said("s1", `mem.Next()`)
	s.said("s1", `mem.Think("suite-time", "the suite takes ten minutes")`)
	const chain = "sort-photos/fix-login-page/write-importer"
	require.Equal(t, []string{"sort-photos", "sort-photos/fix-login-page", chain, chain + "/pass-one"}, s.stacks["s1"])

	// The innermost of the three first: it goes to the top with its todos,
	// and the session is in the same todo under its new name.
	got := s.said("s1", `mem.Frame("`+chain+`").Top()`)
	require.Contains(t, got, "moved `write-importer` \"write the importer\" to the top, with the 2 todos under it: it was `"+chain+"`, a name that still reaches it.")
	require.Contains(t, got, "`sort-photos/fix-login-page` no longer waits for it.")
	require.Contains(t, got, "`sort-photos/fix-login-page` \"fix the login page\" stays open, and held by you: mem keeps it as where you go on once `write-importer` is closed.")
	require.Contains(t, got, "You are in `write-importer/pass-one`, as before.")
	require.Contains(t, got, "[move `"+chain+"`]")
	require.Equal(t, []string{"sort-photos", "sort-photos/fix-login-page", "write-importer", "write-importer/pass-one"}, s.stacks["s1"])
	last := s.calls[len(s.calls)-1].Ops
	require.Equal(t, []memOp{
		{Kind: "move", Name: chain, New: "write-importer", Old: "0"},
		{Kind: "set", Name: "write-importer", Field: "resume", New: "sort-photos/fix-login-page"},
	}, last)

	// Then the one it was under: what named it follows, the way back too.
	got = s.said("s1", `mem.Frame("sort-photos/fix-login-page").Top()`)
	require.Contains(t, got, "moved `fix-login-page` \"fix the login page\" to the top: it was `sort-photos/fix-login-page`")
	require.Contains(t, got, "`sort-photos` \"sort the photos\" stays open, and held by you")
	require.NotContains(t, got, "as before", "the session is in another todo, which did not move")
	require.Equal(t, []string{"sort-photos", "fix-login-page", "write-importer", "write-importer/pass-one"}, s.stacks["s1"])
	for _, who := range []string{"s1", "s2"} {
		show := s.said(who, `println(mem.Show())`)
		require.Contains(t, show, "[ ] `write-importer` \"write the importer\" (0/2 done", who)
		require.Contains(t, show, "then back to `fix-login-page`", who)
		require.Contains(t, show, "then back to `sort-photos`", who)
		require.NotContains(t, show, chain, who)
		require.NotContains(t, show, "sort-photos/fix-login-page", who)
	}

	// The names they had still reach them, whole or as a todo under one;
	// what is shown is under the names they have.
	got = s.said("s1", `mem.Note("`+chain+`/pass-two", "starts from pass one's rows")`)
	require.Contains(t, got, "noted on `pass-two` as thought `")
	got = s.said("s2", `println(mem.Show("`+chain+`"))`)
	require.Contains(t, got, "`"+chain+"` was moved: it is `write-importer` now")
	require.Contains(t, got, "[ ] `write-importer` \"write the importer\"")
	require.Contains(t, got, "taken up from `fix-login-page` \"fix the login page\"")
	got = s.said("s2", `mem.Ask("sort-photos/fix-login-page", "which form?")`)
	require.Contains(t, got, "asked `fix-login-page/which-form` \"which form?\" (for the user); `fix-login-page` waits on it")
	s.said("s2", `mem.Drop("fix-login-page/which-form", "the short one")`)
	got = s.said("s1", `mem.Thought("suite-time")`)
	require.Contains(t, got, "thought `suite-time` on `write-importer/pass-one`: the suite takes ten minutes")

	// A name a moved todo had is not given again: it reaches that todo.
	got = s.said("s1", `mem.Frame("sort-photos").Todo("fix the login page")`)
	require.Contains(t, got, "added `fix-login-page-2` \"fix the login page\"")
	s.said("s1", `mem.Drop("sort-photos/fix-login-page-2", "made for the test")`)

	// At the top there is nowhere to move it to.
	got = s.said("s1", `mem.Frame("write-importer").Top()`)
	require.Contains(t, got, "`write-importer` \"write the importer\" is at the top already")
	got = s.said("s1", `mem.Frame("").Top()`)
	require.Contains(t, got, "error: no todo to move")

	// The pops step back one todo at a time, as after todos entered from
	// outside; the todo each was filed under closes without it.
	s.said("s1", `mem.Pop("pass one reads the rows")`)
	s.said("s1", `mem.Next()`)
	s.said("s1", `mem.Pop("pass two writes them")`)
	got = s.said("s1", `mem.Pop("the importer reads and writes")`)
	require.Contains(t, got, "done `write-importer`")
	require.Contains(t, got, "next: you are back in `fix-login-page` \"fix the login page\", where you took this one up")
	got = s.said("s1", `mem.Pop("the page logs in")`)
	require.Contains(t, got, "next: you are back in `sort-photos` \"sort the photos\", where you took this one up")
	got = s.said("s1", `mem.Pop("the photos are sorted")`)
	require.Contains(t, got, "done `sort-photos`")
	require.Empty(t, s.stacks["s1"])

	// A closed todo moves too, with what came of it.
	got = s.said("s2", `mem.Frame("write-importer/pass-one").Top()`)
	require.Contains(t, got, "moved `pass-one` \"pass one\" to the top: it was `write-importer/pass-one`")
	require.NotContains(t, got, "goes on in")
	require.Contains(t, s.said("s2", `println(mem.Show("pass-one"))`), "done → pass one reads the rows")

	// A mem rebuilt from the journal alone shows the same.
	rebuilt, err := openMemRealm(newBase(), t.TempDir())
	require.NoError(t, err)
	defer rebuilt.close()
	rebuilt.clock = s.r.clock
	for _, c := range s.calls {
		require.NoError(t, rebuilt.applyNow(c.Ops, c.At))
	}
	s.check(rebuilt, "the rebuild")
	for _, code := range []string{`println(mem.Show())`, `println(mem.Show("write-importer"))`, `println(mem.Show("` + chain + `/pass-one"))`, `println(mem.JSON())`, `println(mem.Now("` + chain + `/pass-two", "sort-photos/fix-login-page", "nothing/here"))`} {
		live, err := s.r.run(code, "s2")
		require.NoError(t, err, live.Output)
		again, err := rebuilt.run(code, "s2")
		require.NoError(t, err, again.Output)
		require.Equal(t, live.Output, again.Output, code)
	}
	now, err := s.r.run(`print(mem.Now("`+chain+`/pass-two", "sort-photos/fix-login-page", "nothing/here", ""))`, "klash")
	require.NoError(t, err)
	require.Equal(t, "write-importer/pass-two\nfix-login-page\nnothing/here\n", now.Output)
}

// The undo of a move puts the todo back under the one it was moved from,
// in the place it had there, under the name it had; undone again, it is at
// the top again.
func TestMoveIsUndone(t *testing.T) {
	s := newFramesStory(t)
	s.said("s1", `mem.Todo("build greet", "go.mod", "rename the port flag", "a test")`)
	s.said("s1", `mem.Frame("build-greet/rename-port-flag").Todo("in the README")`)
	// The outline of a todo, without when it last changed.
	outline := func(name string) string {
		call, err := s.r.run(`println(mem.Show("`+name+`"))`, "s2")
		require.NoError(t, err)
		var lines []string
		for _, l := range strings.Split(call.Output, "\n") {
			if !strings.Contains(l, "made by") {
				lines = append(lines, l)
			}
		}
		return strings.Join(lines, "\n")
	}
	before := outline("build-greet")
	s.said("s1", `mem.Frame("build-greet/rename-port-flag").Top()`)
	move := s.calls[len(s.calls)-1]
	require.Equal(t, []memOp{{Kind: "move", Name: "build-greet/rename-port-flag", New: "rename-port-flag", Old: "1"}}, move.Ops)
	moved, err := s.r.run(`println(mem.Show())`, "s2")
	require.NoError(t, err)
	require.Contains(t, moved.Output, "[ ] `rename-port-flag` \"rename the port flag\"")
	require.Contains(t, moved.Output, "`rename-port-flag/readme` \"in the README\"")

	back, why := memInverse(move.Ops)
	require.Empty(t, why)
	require.Equal(t, []memOp{{Kind: "move", Name: "rename-port-flag", New: "build-greet/rename-port-flag", Field: "1"}}, back)
	require.NoError(t, s.r.applyNow(back, s.now.Unix()))
	s.check(s.r, "the undo")
	require.Equal(t, before, outline("build-greet"))
	gone, err := s.r.run(`print(mem.Now("rename-port-flag/readme"))`, "klash")
	require.NoError(t, err)
	require.Equal(t, "build-greet/rename-port-flag/readme", gone.Output, "the name it had at the top reaches it where it is again")

	again, why := memInverse(back)
	require.Empty(t, why)
	require.NoError(t, s.r.applyNow(again, s.now.Unix()))
	s.check(s.r, "the undo undone")
	redone, err := s.r.run(`println(mem.Show())`, "s2")
	require.NoError(t, err)
	require.Contains(t, redone.Output, "[ ] `rename-port-flag` \"rename the port flag\"")

	// Moved back and to the top once more by its call, it has the name it
	// had there; a step of an old mem, named by a number, gets a name a
	// todo at the top may have.
	back, _ = memInverse(again)
	require.NoError(t, s.r.applyNow(back, s.now.Unix()))
	got := s.said("s1", `mem.Frame("build-greet/rename-port-flag").Top()`)
	require.Contains(t, got, "moved `rename-port-flag` \"rename the port flag\" to the top, with the 1 todo under it")
	require.NoError(t, s.r.applyNow([]memOp{{Kind: "add", Name: "build-greet/2", New: "the second step", By: "s1"}}, s.now.Unix()))
	got = s.said("s1", `mem.Frame("build-greet/2").Top()`)
	require.Contains(t, got, "moved `todo-2` \"the second step\" to the top: it was `build-greet/2`")

	// What does not fit is refused, and nothing is kept.
	for _, bad := range []memOp{
		{Kind: "move", Name: "nothing", New: "there"},
		{Kind: "move", Name: "build-greet", New: "build-greet/go-mod/inside"},
		{Kind: "move", Name: "build-greet/go-mod", New: "rename-port-flag"},
		{Kind: "move", Name: "build-greet/go-mod", New: "missing/go-mod"},
	} {
		require.Error(t, s.r.applyNow([]memOp{bad}, s.now.Unix()), bad)
	}
	s.check(s.r, "the refused moves")
}

// The host's side of a move: a todo moved by the person's /mem while a
// session stands in it is, at the session's next call, on its stack under
// the name it has, and the call hands back the move for the session's own
// record; the index finds it by its new name, /mem log shows the move and
// /mem undo reverses it; a forgotten todo is forgotten under every name it
// had.
func TestHostFollowsAMovedTodo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := newTestHost(t, dir)
	ctx := context.Background()
	ok := func(session string, stack []string, code string) *RunResult {
		t.Helper()
		res, err := h.Run(ctx, RunRequest{Project: "/proj", Session: session, Name: MemVM, Code: code, Frames: stack})
		require.NoError(t, err, code)
		require.NoError(t, res.Err, res.Output)
		return res
	}
	mem := func(args string) string {
		t.Helper()
		out, err := h.MemCommand(ctx, "/proj", "s1", args, nil)
		require.NoError(t, err, args)
		return out
	}
	ok("s1", nil, `mem.Todo("sort the photos").Push()`)
	stack := []string{"sort-photos"}
	ok("s1", stack, `mem.Todo("fix the login page", "find the form", "pick a field").Push()`)
	stack = append(stack, "sort-photos/fix-login-page")
	res := ok("s1", stack, `mem.Next()`)
	stack = append(stack, "sort-photos/fix-login-page/find-form")
	require.Empty(t, res.Notes)

	// A store that holds no move is not asked what a stack goes by.
	require.False(t, h.mem("/proj").moves)

	// The person moves it, by the last part of the name the list shows:
	// one todo has it.
	ok("s2", nil, `mem.Later("write the notes", "find the form")`)
	require.Contains(t, mem("top find-form"), "more than one todo is named `find-form`: `sort-photos/fix-login-page/find-form`, `write-notes/find-form`. /mem top takes the whole name of one")
	require.Contains(t, mem("top no-such-todo"), "there is no frame `no-such-todo`")
	out := mem("top fix-login-page")
	require.Contains(t, out, "moved `fix-login-page` \"fix the login page\" to the top, with the 2 todos under it")
	require.Contains(t, out, "Whoever is in it goes on in `sort-photos` \"sort the photos\" once it is closed.")
	require.Contains(t, mem("top fix-login-page"), "is at the top already")
	require.Contains(t, mem("top"), "/mem top takes the name of a todo")

	// The session's next call runs with the stack as mem has it, and is
	// handed the move: its own record follows from there.
	res = ok("s1", stack, `mem.Think("tag", "the page posts a plain form")`)
	require.Equal(t, []MemFrame{{Kind: "move", Id: "sort-photos/fix-login-page", To: "fix-login-page", Session: "s1"}}, res.Frames)
	require.Contains(t, res.Output, "thought `tag` kept on `find-form`")
	require.NotNil(t, res.MemList)
	require.Equal(t, "fix-login-page/find-form", res.MemList.In)
	require.Equal(t, "fix-login-page", res.MemList.Goals[0].Name)
	require.Equal(t, []string{"sort-photos in sort-photos"}, backNames(res.MemList.Back))
	require.Equal(t, "sort the photos", res.MemList.Back[0].Title)
	// A session that has not followed yet is answered all the same, and
	// one that has is handed nothing more.
	res = ok("s1", stack, `mem.Pop("it is a plain form")`)
	require.Equal(t, []MemFrame{
		{Kind: "move", Id: "sort-photos/fix-login-page", To: "fix-login-page", Session: "s1"},
		{Kind: "pop", Id: "fix-login-page/find-form", Purpose: "find the form", Result: "it is a plain form", Thoughts: 1, Session: "s1"},
	}, res.Frames)
	stack = []string{"sort-photos", "fix-login-page"}
	res = ok("s1", stack, `mem.Next()`)
	require.Equal(t, []MemFrame{{Kind: "push", Id: "fix-login-page/pick-field", Purpose: "pick a field", Session: "s1"}}, res.Frames)
	stack = append(stack, "fix-login-page/pick-field")

	// The index goes by the names the todos have.
	res = ok("s2", nil, `println(mem.Find("field"))`)
	require.Contains(t, res.Output, "`fix-login-page/pick-field`")
	require.NotContains(t, res.Output, "sort-photos/fix-login-page")
	res = ok("s2", nil, `mem.Thought("tag")`)
	require.Contains(t, res.Output, "thought `tag` on `fix-login-page/find-form`")

	// /mem log shows the move, and /mem undo reverses it: the session's
	// stack follows back.
	log := mem("log 20")
	require.Contains(t, log, "move `sort-photos/fix-login-page` → `fix-login-page`")
	var seq string
	for _, line := range strings.Split(log, "\n") {
		if strings.Contains(line, "mem.Frame(\"sort-photos/fix-login-page\").Top()") {
			seq = strings.TrimPrefix(strings.Fields(line)[0], "#")
		}
	}
	require.NotEmpty(t, seq, log)
	require.Contains(t, mem("undo "+seq), "move `fix-login-page` → `sort-photos/fix-login-page`")
	res = ok("s1", stack, `println(mem.Frame().Id)`)
	require.Equal(t, "sort-photos/fix-login-page/pick-field\n", res.Output)
	require.Equal(t, []MemFrame{{Kind: "move", Id: "fix-login-page", To: "sort-photos/fix-login-page", Session: "s1"}}, res.Frames)
	stack = []string{"sort-photos", "sort-photos/fix-login-page", "sort-photos/fix-login-page/pick-field"}

	// Moved again and closed, it is forgotten under every name it had: the
	// journal holds its words under none of them.
	ok("s1", stack, `mem.Frame("sort-photos/fix-login-page").Top()`)
	stack = []string{"sort-photos", "fix-login-page", "fix-login-page/pick-field"}
	ok("s1", stack, `mem.Pop("the email field")`)
	ok("s1", stack[:2], `mem.Pop("the page logs in")`)
	require.Contains(t, mem("forget fix-login-page"), "forgot `fix-login-page`")
	journal, err := os.ReadFile(filepath.Join(memDir(dir, "/proj"), "journal.jsonl"))
	require.NoError(t, err)
	for _, gone := range []string{"fix the login page", "fix-login-page", "pick a field", "pick-field", "plain form"} {
		require.NotContains(t, string(journal), gone)
	}
	require.Contains(t, string(journal), `"kind":"move"`)
	res = ok("s1", stack[:1], `println(mem.Show())`)
	require.Contains(t, res.Output, "[ ] `sort-photos` \"sort the photos\"")
	require.NotContains(t, res.Output, "login")
	res = ok("s1", stack[:1], `println(mem.Check())`)
	require.Equal(t, "\n", res.Output)
}
