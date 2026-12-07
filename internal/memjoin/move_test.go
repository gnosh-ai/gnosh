package memjoin

import (
	"testing"
)

// A todo that was filed under one it is no part of is moved to the top
// while the session stands in it: the session's stack, which is derived
// from its file, goes by the new name from the move on, so the pop that
// follows finds its frame, cuts what was done in it, and says the session
// is back in the todo it was filed under. (The Studio, 7 December: three
// things asked one after another stood one under the other, and the list
// above the prompt named the last by the whole chain.)
func TestTodoMovedToTheTopKeepsItsSessionInIt(t *testing.T) {
	const (
		task   = "sort-photos"
		nested = "sort-photos/fix-login-page"
		moved  = "fix-login-page"
	)
	w := newWorld(t)
	w.Write("page.html", "<form action=/login>\n")

	// The session files the second thing under the first, and stops with a
	// question, standing in it.
	w.script.add(
		reply(memCall("c1", `mem.Todo("sort the photos").Push()`)),
		reply(memCall("c2", `mem.Todo("fix the login page").Push()`)),
		reply(call("c3", "Read", map[string]any{"file_path": "page.html"})),
		says("The form has no method. Shall I add it?"),
	)
	w.run("-y", "-p", "sort the photos; and the login page does not work").wantCode(t, 0)
	first := len(w.script.requests())
	sessions := w.Sessions()
	if len(sessions) != 1 {
		t.Fatalf("session files: %v", sessions)
	}
	if got := stackIDs(w.session(sessions[0]).Stack()); got != task+" "+nested {
		t.Fatalf("the stack before the move is %q", got)
	}

	// It moves the todo to the top, does its work, and closes it.
	w.script.add(
		reply(memCall("c4", `mem.Frame("`+nested+`").Top()`)),
		reply(call("c5", "Write", map[string]any{"file_path": "page.html", "content": "<form method=post action=/login>\n"})),
		reply(memCall("c6", `mem.Pop("page.html posts its form")`)),
		reply(memCall("c7", `println(mem.Show())`)),
		says("The page logs in now. Back to the photos."),
	)
	w.run("-y", "-c", "-p", "yes; and the page is no part of the photos, file it by itself").wantCode(t, 0)
	second := w.script.requests()[first:]
	if len(second) != 5 {
		t.Fatalf("the second run made %d requests, want 5", len(second))
	}

	at := find(second[1], ".Top()")
	if at < 0 {
		t.Fatalf("the request after the move does not hold its call:\n%s", conversation(second[1]))
	}
	has(t, "the answer to the move", messagesOf(second[1])[at+1].text,
		"moved `"+moved+"` \"fix the login page\" to the top: it was `"+nested+"`, a name that still reaches it.",
		"`"+task+"` no longer waits for it.",
		"`"+task+"` \"sort the photos\" stays open, and held by you: mem keeps it as where you go on once `"+moved+"` is closed.",
		"You are in `"+moved+"`, as before.")

	// The pop names the frame by its new name, and finds it: what was done
	// in the todo leaves the context, from where it was entered under the
	// name it had.
	popped := find(second[3], "page.html posts its form")
	if popped < 0 {
		t.Fatalf("the request after the pop does not hold its call:\n%s", conversation(second[3]))
	}
	has(t, "the pop's result", messagesOf(second[3])[popped+1].text,
		"done `"+moved+"` \"fix the login page\" → page.html posts its form",
		"next: you are back in `"+task+"` \"sort the photos\", where you took this one up: go on with it from where you left it, and pop it once it is done",
		"Everything since you entered `"+moved+"` was removed from your context")
	if find(second[3], "<form action=/login>") >= 0 {
		t.Errorf("the work done in the todo before it was moved is still in the model's view after its pop:\n%s", conversation(second[3]))
	}

	shown := find(second[4], "mem.Show()")
	if shown < 0 {
		t.Fatalf("the last request does not hold the outline's call:\n%s", conversation(second[4]))
	}
	outline := messagesOf(second[4])[shown+1].text
	has(t, "the outline", outline,
		"[x] `"+moved+"` \"fix the login page\"",
		"[ ] `"+task+"` \"sort the photos\" (this session")
	hasNot(t, "the outline", outline, "`"+nested+"`", "then back to")

	if got := stackIDs(w.session(sessions[0]).Stack()); got != task {
		t.Errorf("the stack read from disk is %q, want the first todo alone", got)
	}
}

// The person moves it, with /mem top, in the session that stands in it:
// the session's stack follows at once, and its next pop is of the todo
// under its new name.
func TestTodoMovedByThePersonKeepsItsSessionInIt(t *testing.T) {
	const (
		task   = "sort-photos"
		nested = "sort-photos/fix-login-page"
		moved  = "fix-login-page"
	)
	w := newWorld(t)
	w.Write("page.html", "<form action=/login>\n")
	w.script.add(
		reply(memCall("c1", `mem.Todo("sort the photos").Push()`)),
		reply(memCall("c2", `mem.Todo("fix the login page").Push()`)),
		reply(call("c3", "Read", map[string]any{"file_path": "page.html"})),
		says("The form has no method. Shall I add it?"),
	)
	w.run("-y", "-p", "sort the photos; and the login page does not work").wantCode(t, 0)
	first := len(w.script.requests())
	sessions := w.Sessions()
	if len(sessions) != 1 {
		t.Fatalf("session files: %v", sessions)
	}

	r := w.run("-c", "-p", "/mem top "+nested)
	r.wantCode(t, 0)
	has(t, "/mem top", r.out,
		"moved `"+moved+"` \"fix the login page\" to the top: it was `"+nested+"`",
		"Whoever is in it goes on in `"+task+"` \"sort the photos\" once it is closed.")
	if got := w.Sessions(); len(got) != 1 {
		t.Fatalf("/mem top was typed in the session, and there are %d session files", len(got))
	}
	if got := stackIDs(w.session(sessions[0]).Stack()); got != task+" "+moved {
		t.Errorf("the stack read from disk after /mem top is %q, want %q", got, task+" "+moved)
	}

	w.script.add(
		reply(call("c4", "Write", map[string]any{"file_path": "page.html", "content": "<form method=post action=/login>\n"})),
		reply(memCall("c5", `mem.Pop("page.html posts its form")`)),
		says("The page logs in now. Back to the photos."),
	)
	w.run("-y", "-c", "-p", "yes").wantCode(t, 0)
	second := w.script.requests()[first:]
	if len(second) != 3 {
		t.Fatalf("the run after /mem top made %d requests, want 3", len(second))
	}
	popped := find(second[2], "page.html posts its form")
	if popped < 0 {
		t.Fatalf("the request after the pop does not hold its call:\n%s", conversation(second[2]))
	}
	has(t, "the pop's result", messagesOf(second[2])[popped+1].text,
		"done `"+moved+"` \"fix the login page\" → page.html posts its form",
		"next: you are back in `"+task+"` \"sort the photos\", where you took this one up",
		"Everything since you entered `"+moved+"` was removed from your context")
	if got := stackIDs(w.session(sessions[0]).Stack()); got != task {
		t.Errorf("the stack read from disk is %q, want the first todo alone", got)
	}
}
