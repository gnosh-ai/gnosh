package memjoin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
)

// work plays a round of work in the todo the session stands in, so that
// its close is no close of a todo nothing was done in.
func (b *bench) work(file string) {
	b.t.Helper()
	path := filepath.Join(b.project, file)
	if err := os.WriteFile(path, []byte(file+"\n"), 0o644); err != nil {
		b.t.Fatal(err)
	}
	b.call("Read", map[string]any{"file_path": path})
}

// The task list shows what the person asked for while the session worked
// on something else, wherever the model files it: at the top for later, as
// its own todo; under the todo in hand, as a todo under it; and taken up at
// once, as the todo in hand with the way back under it, one line for each
// todo the session goes on with as it closes the ones above. Closed, it is
// gone from the list, and the session stands where it stood. (Jae, 7
// December 2026: he asked a session for something while it worked five
// todos deep on something else, "and yet i don't see it in the list". The
// list was the last task a call changed, with its direct todos: a todo
// filed anywhere else was in none of its lines, and one filed at the top
// replaced the list with a single line.)
func TestTaskListShowsWorkAskedForMeanwhile(t *testing.T) {
	const (
		todo1  = "rename-greeting/change-hello-hi-greet"
		inHand = "[>] in `" + todo1 + "` \"change hello to hi in greet.txt\""
		rest   = "[ ] note the change in NOTES.md"
		back   = "[ ] then back to `" + todo1 + "` \"change hello to hi in greet.txt\""
	)
	b := newBench(t, Options{}, nil)
	j := b.join()
	b.mem(`mem.Todo("rename the greeting", "change hello to hi in greet.txt", "note the change in NOTES.md").Push()`)
	b.mem(`mem.Next()`)
	want := func(what, list string) {
		t.Helper()
		if got := b.list(); got != list {
			t.Errorf("the task list, %s:\n%s\nwant:\n%s", what, got, list)
		}
	}
	want("standing in the task's first todo", inHand+" | "+rest)

	// Filed at the top, for later: a line of its own, and the task in hand
	// stays the one that is listed by its todos.
	b.mem(`mem.Later("improve the task list")`)
	want("with other work filed at the top", inHand+" | "+rest+" | [ ] improve the task list")

	// Filed under the todo in hand, and not entered: a line under it.
	b.mem(`mem.Todo("check the spelling of hi")`)
	want("with a todo filed under the one in hand",
		inHand+" | [ ] under it: check the spelling of hi | "+rest+" | [ ] improve the task list")

	// The session's file keeps the list with what each line is, and it
	// reads back the same.
	j.mu.Lock()
	list := append([]gnovmtools.TaskLine(nil), j.tasks.list...)
	j.mu.Unlock()
	kept := encodeTasks(list)
	for _, piece := range []string{
		`{"name":"` + todo1 + `/check-spelling-hi","title":"check the spelling of hi","state":"open","kind":"under"}`,
		`{"name":"improve-task-list","title":"improve the task list","state":"open","kind":"top"}`,
	} {
		if !strings.Contains(kept, piece) {
			t.Errorf("the list as the session's file keeps it lacks %s:\n%s", piece, kept)
		}
	}
	if read, ok := decodeTasks(kept); !ok || !sameTasks(read, list) {
		t.Errorf("the kept list read back: %v, %v\nwant:\n%v", read, ok, list)
	}
	if _, ok := decodeTasks(`[{"title":"tag it","state":"open","kind":"sideways"}]`); ok {
		t.Error("a line of a kind this build does not know was read as a task list")
	}

	// Taken up: it is the todo in hand, and the todo the session stood in
	// is the way back. Its task is not listed a second time.
	b.mem(`mem.Frame("improve-task-list").Push()`)
	want("in the other work", "[>] in `improve-task-list` \"improve the task list\" | "+back)
	b.work("list.txt")
	b.mem(`mem.Pop("the list shows every todo the session has open")`)
	want("back from the other work", inHand+" | [ ] under it: check the spelling of hi | "+rest)

	// Other work made at the top and entered in one call, which is what the
	// frame line asks for; and one more from inside it: the way back is
	// every step of it, nearest first.
	b.mem(`mem.Later("answer the port question").Push()`)
	want("in other work entered at once", "[>] in `answer-port-question` \"answer the port question\" | "+back)
	b.work("ports.txt")
	b.mem(`mem.Later("look up the port list").Push()`)
	want("in other work entered from other work",
		"[>] in `look-up-port-list` \"look up the port list\" | [ ] then back to `answer-port-question` \"answer the port question\" | "+back)
	b.work("portlist.txt")
	b.mem(`mem.Pop("8080 and 9090 are taken")`)
	want("one step back", "[>] in `answer-port-question` \"answer the port question\" | "+back)
	b.work("answer.txt")
	b.mem(`mem.Pop("told the user: 8080 and 9090 are taken")`)
	want("all the way back", inHand+" | [ ] under it: check the spelling of hi | "+rest)

	// Left open, the other work is still the session's, at the top.
	b.mem(`mem.Later("tidy the changelog").Push()`)
	b.work("changelog.txt")
	b.mem(`mem.Leave("the user wants it after the release")`)
	want("with other work left open", inHand+" | [ ] under it: check the spelling of hi | "+rest+" | [ ] tidy the changelog")

	// The reminder of mem lists the same lines, in the same words.
	j.mu.Lock()
	j.remind.replies = remindAfter
	j.mu.Unlock()
	reminder := j.memReminder()
	for _, piece := range []string{"change hello to hi in greet.txt", "under it: check the spelling of hi", "note the change in NOTES.md", "tidy the changelog"} {
		if !strings.Contains(reminder, piece) {
			t.Errorf("the reminder of mem lacks %q:\n%s", piece, reminder)
		}
	}
}

// How the lines that are not steps of the task in hand read.
func TestLineWords(t *testing.T) {
	for _, c := range []struct {
		line gnovmtools.TaskLine
		want string
	}{
		{gnovmtools.TaskLine{Name: "ship/test", Title: "test"}, "test"},
		{gnovmtools.TaskLine{Name: "rename-port-flag", Title: "rename the port flag", Kind: gnovmtools.LineTop}, "rename the port flag"},
		{gnovmtools.TaskLine{Name: "ship/test/race/rerun", Title: "run it again", Kind: gnovmtools.LineUnder}, "under it: run it again"},
		{gnovmtools.TaskLine{Name: "ship/test/race", Title: "find the race", Kind: gnovmtools.LineBack}, "then back to `ship/test/race` \"find the race\""},
		// A todo made of a thought has no words of its own: the line names it.
		{gnovmtools.TaskLine{Name: "ship/test/why", Title: "`why`", Kind: gnovmtools.LineBack}, "then back to `ship/test/why`"},
	} {
		if got := lineWords(c.line); got != c.want {
			t.Errorf("the line %+v reads %q, want %q", c.line, got, c.want)
		}
	}
}

// A session that is opened again reads its task list from mem: the file of
// a session an older gnosh ran holds the todos of the task alone, and the
// todos the session filed elsewhere show as soon as it is opened, before
// the model calls mem again. The file's own list is on the screen until
// the reading is done; the reading changes nothing in mem; a list a call
// of the session brought meanwhile stands; and a new session, which has
// neither a stack nor a list, reads nothing.
func TestReopenedSessionReadsItsTaskListFromMem(t *testing.T) {
	const (
		todo1  = "rename-greeting/change-hello-hi-greet"
		todo2  = "rename-greeting/note-change-notes-md"
		inHand = "[>] in `" + todo1 + "` \"change hello to hi in greet.txt\""
		rest   = "[ ] note the change in NOTES.md"
	)
	var reads []func()
	b := newBench(t, Options{refresh: func(read func()) { reads = append(reads, read) }}, nil)
	j := b.join()

	// A new session: nothing to read.
	b.c.Ready(nil)
	if len(reads) != 0 {
		t.Fatalf("a new session asked for its task list to be read %d times", len(reads))
	}

	b.mem(`mem.Todo("rename the greeting", "change hello to hi in greet.txt", "note the change in NOTES.md").Push()`)
	b.mem(`mem.Next()`)
	b.mem(`mem.Later("improve the task list")`)
	b.mem(`mem.Todo("check the spelling of hi")`)
	full := inHand + " | [ ] under it: check the spelling of hi | " + rest + " | [ ] improve the task list"
	if got := b.list(); got != full {
		t.Fatalf("the task list:\n%s\nwant:\n%s", got, full)
	}

	// The list as an older gnosh kept it: the task's own todos.
	old := []gnovmtools.TaskLine{
		{Name: todo1, Title: "change hello to hi in greet.txt", AtWork: "change hello to hi in greet.txt", State: gnovmtools.LineWorking},
		{Name: todo2, Title: "note the change in NOTES.md", AtWork: "note the change in NOTES.md", State: gnovmtools.LineOpen},
	}
	j.setTasks(old)
	sent := len(b.sent)
	b.c.Ready(nil)
	if got, want := b.list(), inHand+" | "+rest; got != want {
		t.Errorf("the list on the screen as the session is opened again:\n%s\nwant the file's:\n%s", got, want)
	}
	if len(reads) != 1 {
		t.Fatalf("the session that was opened again asked for its task list to be read %d times, want once", len(reads))
	}
	if len(b.sent) != sent {
		t.Errorf("mem was asked before the reading ran")
	}
	reads[0]()
	if got := b.list(); got != full {
		t.Errorf("the list once it was read from mem:\n%s\nwant:\n%s", got, full)
	}
	req := b.lastSent()
	if req.Code != `print(mem.Tasks("rename-greeting"))` || strings.Join(req.Frames, " ") != "rename-greeting "+todo1 || req.Session != j.id {
		t.Errorf("what mem was asked: %q as %s with the stack %q", req.Code, req.Session, req.Frames)
	}
	if out := b.mem(`println(mem.Show("` + todo1 + `"))`); strings.Contains(out, "Tasks") {
		t.Errorf("the reading left a trace in mem:\n%s", out)
	}

	// A list a call of the session brought after the reading was asked for
	// stands: the reading does not put an older one over it.
	j.setTasks(old)
	b.c.Ready(nil)
	if len(reads) != 2 {
		t.Fatalf("the reading was asked for %d times, want twice", len(reads))
	}
	b.mem(`mem.Later("tidy the changelog")`)
	// (What was filed last is the first of the todos at the top.)
	newer := inHand + " | [ ] under it: check the spelling of hi | " + rest + " | [ ] tidy the changelog | [ ] improve the task list"
	if got := b.list(); got != newer {
		t.Fatalf("the task list after another call:\n%s\nwant:\n%s", got, newer)
	}
	shown := len(b.lists)
	reads[1]()
	if got := b.list(); got != newer || len(b.lists) != shown {
		t.Errorf("the late reading changed the list:\n%s\nwant it left as:\n%s", got, newer)
	}

	// Nor is a session that has ended shown a list read late.
	j.setTasks(old)
	b.c.Ready(nil)
	if len(reads) != 3 {
		t.Fatalf("the reading was asked for %d times, want three times", len(reads))
	}
	shown = len(b.lists)
	b.c.Close(context.Background())
	reads[2]()
	if len(b.lists) != shown {
		t.Errorf("a session that had ended was shown a list: %s", b.list())
	}
}
