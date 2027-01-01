package memjoin

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// Jae's story (spec/DECISIONS.md item 525; 1 January 2027: "while i was
// working on a deep todo frame tree, i asked it to do something else
// entirely, and well i don't see that previous todo tree anymore. and when
// i asked it to drop the new thing and work on the old thing again, it
// seems to take forever thinking about how to get there"). Three todos deep
// in a task, the person asks for other work, which the session takes up at
// once on top of its stack: the list shows the work in hand and, under it,
// the tree the session goes back to. They say to drop it and go back: the
// frame line of that message names the way back, and counts a word to go
// back as no work of its own; one mem.Drop brings the session back into the
// todo it stood in, with what it had read there and none of the other
// work; the old tree is in hand again; the dropped message stays dropped
// and the one that asked to go back is closed, with nobody sent back to
// either. The same with work left for later: one Frame(…).Leave, the
// message held for the person.
func TestGoingBackFromOtherWorkIsOneCall(t *testing.T) {
	const (
		parser = "build-feature/write-code/parser"
		login  = "asked-fix-login-page"
		footer = "asked-fix-footer"
	)
	w := newWorld(t)
	w.Write("parser.go", "package parser // reads tokens\n")
	w.Write("login.js", "// the login page's button\n")
	w.Write("footer.html", "<footer>the footer</footer>\n")

	// The check of the person's messages, as the test rules it: done, but
	// for those named here.
	verdict := map[string]string{}
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		type entry struct {
			Name    string `json:"name"`
			Verdict string `json:"verdict"`
			WaitsOn string `json:"waits_on,omitempty"`
			Reason  string `json:"reason"`
		}
		var list []entry
		for _, name := range checked(r) {
			v := verdict[name]
			if v == "" {
				v = verdictDone
			}
			e := entry{Name: name, Verdict: v, Reason: "as the test rules it"}
			if v == verdictWaits {
				e.WaitsOn = "user"
			}
			list = append(list, e)
		}
		raw, _ := json.Marshal(map[string]any{"asks": list})
		return &apptest.Reply{Text: string(raw)}
	}
	// list is the session's task list as its file keeps it, a line each:
	// its depth, its state, and how it reads.
	list := func() string {
		t.Helper()
		sessions := w.Sessions()
		if len(sessions) != 1 {
			t.Fatalf("session files: %v", sessions)
		}
		entries := w.session(sessions[0]).Entries()
		for i := len(entries) - 1; i >= 0; i-- {
			if e := entries[i]; e.Type == transcript.TypeMeta && e.Key == metaTasks {
				lines, ok := decodeTasks(e.Value)
				if !ok {
					t.Fatalf("the kept list does not read: %s", e.Value)
				}
				var out []string
				for _, l := range lines {
					mark := map[gnovmtools.LineState]string{gnovmtools.LineOpen: "[ ]", gnovmtools.LineWorking: "[>]", gnovmtools.LineDone: "[x]"}[l.State]
					out = append(out, strings.Repeat("· ", l.Depth)+mark+" "+lineWords(l))
				}
				return strings.Join(out, " | ")
			}
		}
		return ""
	}
	stack := func() string {
		t.Helper()
		return stackIDs(w.session(w.Sessions()[0]).Stack())
	}
	const oldTree = "[>] build the feature | · [>] write the code | · · [>] the parser | · · [ ] the lexer | · [ ] test it"
	const wayTree = "[ ] build the feature | · [ ] write the code | · · [ ] then back to `" + parser + "` \"the parser\" | · · [ ] the lexer | · [ ] test it"

	// Three todos deep in the task.
	verdict["asked-build-feature"] = verdictWaits
	w.script.add(
		reply(memCall("c1", `mem.Todo("build the feature", "write the code", "test it").Push()`)),
		reply(memCall("c2", `mem.Next()`)),
		reply(memCall("c3", "mem.Todo(\"the parser\")\nmem.Todo(\"the lexer\")\nmem.Next()")),
		reply(call("c4", "Read", map[string]any{"file_path": "parser.go"})),
		says("The parser reads tokens one at a time; its errors come next."),
	)
	w.run("-y", "-p", "build the feature").wantCode(t, 0)
	if got := stack(); got != "build-feature build-feature/write-code "+parser {
		t.Fatalf("the stack after the first run: %q", got)
	}
	if got := list(); got != oldTree {
		t.Errorf("the list in the task:\n%s\nwant:\n%s", got, oldTree)
	}

	// Other work, taken up at once: it is in hand, and the tree the
	// session goes back to is under it.
	verdict[login] = verdictWaits
	w.script.add(
		reply(memCall("c5", `mem.Frame("`+login+`").Push()`)),
		reply(memCall("c6", "mem.Todo(\"find the bug\")\nmem.Todo(\"fix it\")\nmem.Next()")),
		reply(call("c7", "Read", map[string]any{"file_path": "login.js"})),
		says("The button's handler is never attached; where it should be comes next."),
	)
	w.run("-y", "-c", "-p", "fix the login page").wantCode(t, 0)
	inLogin := "[>] asked: fix the login page | · [>] find the bug | · [ ] fix it | " + wayTree
	if got := list(); got != inLogin {
		t.Errorf("the list in the other work:\n%s\nwant:\n%s", strings.ReplaceAll(got, " | ", "\n"), strings.ReplaceAll(inLogin, " | ", "\n"))
	}
	before := len(w.script.requests())

	// "Drop it and go back": the line says how, one call does it.
	verdict[login] = verdictDone
	w.script.add(
		reply(memCall("c8", `mem.Drop("`+login+`", "the user dropped it and asked to go back to the parser")`)),
		reply(call("c9", "Read", map[string]any{"file_path": "parser.go"})),
		says("Back on the parser: its errors come next."),
	)
	w.run("-y", "-c", "-p", "drop the login page and go back to the parser").wantCode(t, 0)
	third := w.script.requests()[before:]
	if len(third) != 3 {
		t.Fatalf("the third run made %d requests, want 3: nobody is sent back", len(third))
	}
	msgs := messagesOf(third[0])
	typed := msgs[len(msgs)-1].text
	has(t, "the frame line of the message that asks to go back", typed,
		"If the user asks to go back to `"+parser+"`: mem.Drop(\""+login+"\", \"why\") if they give it up, else mem.Frame(\""+login+"\").Leave(\"why\") to leave it open.",
		"a go-ahead, a word to go back to `"+parser+"` or a pause is no such work.")
	dropped := find(third[1], "the user dropped it")
	if dropped < 0 {
		t.Fatalf("the request after the drop does not hold its call:\n%s", conversation(third[1]))
	}
	has(t, "what the drop returned", messagesOf(third[1])[dropped+1].text,
		"dropped `"+login+"`, with its open todos",
		"next: you are back in `parser` \"the parser\", where you took this one up",
		"Everything since you entered `"+login+"` was removed from your context")
	after := conversation(third[1])
	has(t, "the conversation after the drop", after, "package parser // reads tokens")
	hasNot(t, "the conversation after the drop", after, "the login page's button", "find the bug")
	if got := stack(); got != "build-feature build-feature/write-code "+parser {
		t.Errorf("the stack after the drop: %q", got)
	}
	if got := list(); got != oldTree {
		t.Errorf("the list back in the task:\n%s\nwant:\n%s", got, oldTree)
	}
	has(t, "mem's outline after the drop", w.memShows(login), "dropped")
	book := w.bookOf(w.Sessions()[0])
	for _, r := range book.Open {
		if r.Name == login || strings.HasPrefix(r.Name, "asked-drop-login-page") {
			t.Errorf("an ask is still open after the turn: %+v", r)
		}
	}

	// Left for later: one call, back in the parser, the message held.
	verdict[footer] = verdictWaits
	w.script.add(
		reply(memCall("c10", `mem.Frame("`+footer+`").Push()`)),
		reply(call("c11", "Read", map[string]any{"file_path": "footer.html"})),
		says("The footer is one line of HTML."),
		reply(memCall("c12", `mem.Frame("`+footer+`").Leave("the user wants it after the parser")`)),
		says("Back on the parser; the footer waits."),
	)
	w.run("-y", "-c", "-p", "fix the footer").wantCode(t, 0)
	before = len(w.script.requests())
	w.run("-y", "-c", "-p", "leave the footer for later and go back to the parser").wantCode(t, 0)
	if fifth := w.script.requests()[before:]; len(fifth) != 2 {
		t.Errorf("the fifth run made %d requests, want 2: nobody is sent back", len(fifth))
	}
	if got := stack(); got != "build-feature build-feature/write-code "+parser {
		t.Errorf("the stack after the leave: %q", got)
	}
	shows := w.memShows(footer)
	has(t, "mem's outline after the leave", shows, "left open: the user wants it after the parser")
	hasNot(t, "mem's outline after the leave", shows, "held by")
	if got := list(); got != oldTree {
		t.Errorf("the list after the leave:\n%s\nwant:\n%s", got, oldTree)
	}
	held := false
	for _, r := range w.bookOf(w.Sessions()[0]).Open {
		held = held || r.Name == footer && r.held()
	}
	if !held {
		t.Errorf("the message left for later is not held for the person: %+v", w.bookOf(w.Sessions()[0]).Open)
	}
	w.script.done()
}
