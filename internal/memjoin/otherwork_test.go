package memjoin

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// Other work the person asks for while the session stands in a todo: gnosh
// files their message as a todo of its own at the top, and the prompt
// carries the frame line, which names that todo and says to do it first by
// entering it; mem keeps the todo in hand as where the session goes on; and
// the close of the message's todo says the session is back in the one it
// stood in, which is still on its stack. (The Studio, 7 December: the line
// said mem.Todo("…").Push(), which made such work a todo of whatever the
// session was in. 20 December: the line said mem.Later("…").Push(), which
// made a second todo of a message gnosh had filed already, and a model that
// left out the Push filed it for later and went back to the old work: Jae,
// "it should do what i ask first, since i just asked it", item 474.)
func TestOtherWorkAskedInATodoIsATodoOfItsOwn(t *testing.T) {
	const (
		task  = "rename-greeting"
		todo1 = "rename-greeting/change-hello-hi-greet"
		other = "asked-note-what-license"
	)
	w := newWorld(t)
	w.Write("greet.txt", "hello, world\n")
	w.Write("LICENSE", "MIT License\n")

	// The first process stops with a question, standing in the first todo.
	w.script.add(
		reply(memCall("c1", `mem.Todo("rename the greeting", "change hello to hi in greet.txt", "note the change in NOTES.md").Push()`)),
		reply(memCall("c2", `mem.Next()`)),
		reply(call("c3", "Read", map[string]any{"file_path": "greet.txt"})),
		says("greet.txt says hello. Shall I change it?"),
	)
	w.run("-y", "-p", "rename the greeting to hi").wantCode(t, 0)
	first := len(w.script.requests())

	// The person asks for something else. The model does as the frame line
	// says: it enters the todo gnosh filed the message as, does the work,
	// and closes it.
	w.script.add(
		reply(memCall("c4", `mem.Frame("`+other+`").Push()`)),
		reply(call("c5", "Read", map[string]any{"file_path": "LICENSE"})),
		reply(call("c6", "Write", map[string]any{"file_path": "LICENSE-NOTES.md", "content": "The license is MIT.\n"})),
		reply(memCall("c7", `mem.Pop("LICENSE-NOTES.md says the license is MIT")`)),
		reply(memCall("c8", `println(mem.Show())`)),
		says("The license is MIT, noted in LICENSE-NOTES.md. Back to the greeting: shall I change it?"),
	)
	w.run("-y", "-c", "-p", "note what the license says").wantCode(t, 0)
	second := w.script.requests()[first:]
	if len(second) != 6 {
		t.Fatalf("the second run made %d requests, want 6", len(second))
	}

	// The prompt typed inside the todo ends with the frame line, and the
	// line names the message's own todo, says to do it first, and that its
	// pop brings the session back. Nothing asks for a todo more.
	msgs := messagesOf(second[0])
	typed := msgs[len(msgs)-1]
	frameLine := prompt.Builtin().FrameLineFor([]prompt.Frame{
		{ID: task, Purpose: "rename the greeting"},
		{ID: todo1, Purpose: "change hello to hi in greet.txt"},
	}, nil, other)
	if typed.role != "user" || !strings.HasSuffix(typed.text, frameLine) {
		t.Errorf("the prompt typed inside a todo does not end with the frame line:\n%s", typed.text)
	}
	has(t, "the frame line", frameLine, "`"+other+"`", `mem.Frame("`+other+`").Push()`, "its pop brings you back here")
	hasNot(t, "the frame line", frameLine, "mem.Later(", "mem.Todo(")

	// The message's todo is at the top, and the one the session stood in
	// stays under it, kept as where it goes on; no other todo is made.
	pushed := find(second[1], `mem.Frame(\"`+other+`\").Push()`)
	if pushed < 0 {
		t.Fatalf("the request after the push does not hold its call:\n%s", conversation(second[1]))
	}
	has(t, "the answer to the push", messagesOf(second[1])[pushed+1].text,
		"in `"+other+"`",
		"`"+todo1+"` \"change hello to hi in greet.txt\" stays open under it, and held by you: mem keeps it as where you go on, and popping this one brings you back to it")
	hasNot(t, "the answer to the push", messagesOf(second[1])[pushed+1].text, "added `")

	// Its close says where the session stands again.
	popped := find(second[4], "LICENSE-NOTES.md says the license is MIT")
	if popped < 0 {
		t.Fatalf("the request after the pop does not hold its call:\n%s", conversation(second[4]))
	}
	has(t, "the pop's result", messagesOf(second[4])[popped+1].text,
		"done `"+other+"` \"asked: note what the license says\" → LICENSE-NOTES.md says the license is MIT",
		"next: you are back in `"+todo1+"` \"change hello to hi in greet.txt\", where you took this one up: go on with it from where you left it, and pop it once it is done",
		"Everything since you entered `"+other+"` was removed from your context")

	// mem's outline: the other work done at the top, the first todo open
	// and held, and nothing pointing back once the other work is closed.
	shown := find(second[5], "mem.Show()")
	if shown < 0 {
		t.Fatalf("the last request does not hold the outline's call:\n%s", conversation(second[5]))
	}
	outline := messagesOf(second[5])[shown+1].text
	has(t, "the outline", outline,
		"[x] `"+other+"` \"asked: note what the license says\"",
		"[ ] `"+todo1+"` \"change hello to hi in greet.txt\" (held by this session")
	hasNot(t, "the outline", outline, "then back to", "`"+todo1+"/")

	// The session stands where it stood before the other work.
	sessions := w.Sessions()
	if len(sessions) != 1 {
		t.Fatalf("session files: %v", sessions)
	}
	if got := stackIDs(w.session(sessions[0]).Stack()); got != task+" "+todo1 {
		t.Errorf("the stack read from disk is %q, want the task and its first todo", got)
	}
	if got := w.Read("LICENSE-NOTES.md"); got != "The license is MIT.\n" {
		t.Errorf("the other work's file: %q", got)
	}
}

// A model told to do what was asked first often looks first and enters the
// message's todo after: Jae, 22 December 2026, "read, and then gnovm_run
// mem.Frame("asked-…").Push() … and then pop. doesn't that defeat the point
// of the frame if it reads before frame?" With nothing but looks between the
// message and the push, the frame begins at the message (item 486): the push
// names it, and the pop takes the look out with the rest. Once something was
// changed before the push, the frame begins at the push, as any other.
func TestAnAskedFrameBeginsAtTheMessage(t *testing.T) {
	const (
		task  = "rename-greeting"
		other = "asked-note-what-license"
		asked = "note what the license says"
	)
	for _, c := range []struct {
		name   string
		before []string // what the model does before entering the todo
		begins bool
	}{
		{"only looks", []string{"Read"}, true},
		{"a change first", []string{"Read", "Write"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.Write("greet.txt", "hello, world\n")
			w.Write("LICENSE", "MIT License, the words of the license\n")
			w.script.add(
				reply(memCall("c1", `mem.Todo("rename the greeting", "change hello to hi in greet.txt").Push()`)),
				reply(memCall("c2", `mem.Next()`)),
				reply(call("c3", "Read", map[string]any{"file_path": "greet.txt"})),
				says("greet.txt says hello. Shall I change it?"),
			)
			w.run("-y", "-p", "rename the greeting to hi").wantCode(t, 0)
			first := len(w.script.requests())

			for i, tool := range c.before {
				id := fmt.Sprintf("b%d", i)
				switch tool {
				case "Read":
					w.script.add(reply(call(id, "Read", map[string]any{"file_path": "LICENSE"})))
				case "Write":
					w.script.add(reply(call(id, "Write", map[string]any{"file_path": "LICENSE-NOTES.md", "content": "MIT.\n"})))
				}
			}
			w.script.add(
				reply(memCall("c5", `mem.Frame("`+other+`").Push()`)),
				reply(memCall("c6", `mem.Pop("the license is MIT")`)),
				says("The license is MIT. Back to the greeting: shall I change it?"),
			)
			w.run("-y", "-c", "-p", asked).wantCode(t, 0)
			reqs := w.script.requests()[first:]
			if len(reqs) != len(c.before)+3 {
				t.Fatalf("the second run made %d requests, want %d", len(reqs), len(c.before)+3)
			}

			// The push names the message, or not.
			sessions := w.Sessions()
			if len(sessions) != 1 {
				t.Fatalf("session files: %v", sessions)
			}
			entries := w.session(sessions[0]).Entries()
			message, anchor := "", "-"
			for _, e := range entries {
				if e.Type == transcript.TypeUser && e.Source == transcript.SourcePrompt && strings.Contains(core.TextOf(e.Message.Blocks), asked) {
					message = e.UUID
				}
				if e.Type == transcript.TypeFrame && e.Op == transcript.OpPush && e.Frame == other {
					anchor = e.Anchor
				}
			}
			if want := map[bool]string{true: message, false: ""}[c.begins]; message == "" || anchor != want {
				t.Errorf("the push names %q, want %q (the message is %q)", anchor, want, message)
			}

			// What the model is sent after the pop: the message and the
			// pop stay; what it read for the message before the push goes
			// with the frame, or stays before it.
			last := conversation(reqs[len(reqs)-1])
			has(t, "after the pop", last, asked, "the license is MIT", "greet.txt says hello")
			if read := strings.Contains(last, "the words of the license"); read == c.begins {
				t.Errorf("after the pop the read is there: %v, and the frame begins at the message: %v\n%s", read, c.begins, last)
			}
			if got := stackIDs(w.session(sessions[0]).Stack()); got != task+" "+task+"/change-hello-hi-greet" {
				t.Errorf("the stack read from disk is %q", got)
			}
		})
	}
}
