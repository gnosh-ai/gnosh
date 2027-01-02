package memjoin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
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
// its own todo; under the todo in hand, as a line under its line; and taken
// up at once, as the todo in hand with the way back under it: the tree the
// session goes back to, as it stood in hand, and in it the todo it goes on
// with as it closes the ones above, marked as the way back next. The task
// in hand is a tree: its own line, and its todos under it. Closed, it is
// gone from the list, and the session stands where it stood. (Jae, 7
// December 2026: he asked a session for something while it worked five
// todos deep on something else, "and yet i don't see it in the list". The
// list was the last task a call changed, with its direct todos: a todo
// filed anywhere else was in none of its lines, and one filed at the top
// replaced the list with a single line. Jae, 1 January 2027, when that one
// line was all that stood for the tree: "i don't see that previous todo
// tree anymore", spec/DECISIONS.md item 525.)
func TestTaskListShowsWorkAskedForMeanwhile(t *testing.T) {
	const (
		todo1  = "rename-greeting/change-hello-hi-greet"
		inHand = "[>] rename the greeting | · [>>] change hello to hi in greet.txt"
		under  = "· · [ ] check the spelling of hi"
		rest   = "· [ ] note the change in NOTES.md"
		back   = "then back to \"change hello to hi in greet.txt\""
		way    = "[ ] rename the greeting | · [<] " + back + " | " + under + " | " + rest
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
		inHand+" | "+under+" | "+rest+" | [ ] improve the task list")

	// The session's file keeps the list with what each line is, and it
	// reads back the same.
	j.mu.Lock()
	list := append([]gnovmtools.TaskLine(nil), j.tasks.list...)
	j.mu.Unlock()
	kept := encodeTasks(list)
	for _, piece := range []string{
		`{"name":"rename-greeting","title":"rename the greeting","state":"working"}`,
		`{"name":"` + todo1 + `","title":"change hello to hi in greet.txt","state":"working","depth":1}`,
		`{"name":"` + todo1 + `/check-spelling-hi","title":"check the spelling of hi","state":"open","depth":2}`,
		`{"name":"improve-task-list","title":"improve the task list","state":"open","kind":"top"}`,
	} {
		if !strings.Contains(kept, piece) {
			t.Errorf("the list as the session's file keeps it lacks %s:\n%s", piece, kept)
		}
	}
	if read, ok := decodeTasks(kept); !ok || !slices.Equal(read, list) {
		t.Errorf("the kept list read back: %v, %v\nwant:\n%v", read, ok, list)
	}
	if _, ok := decodeTasks(`[{"title":"tag it","state":"open","kind":"sideways"}]`); ok {
		t.Error("a line of a kind this build does not know was read as a task list")
	}
	if _, ok := decodeTasks(`[{"title":"tag it","state":"open","depth":-1}]`); ok {
		t.Error("a line less deep than the task was read as a task list")
	}
	// A list an older gnosh kept, with a todo under the one in hand as a
	// line of a kind of its own, is still read.
	if read, ok := decodeTasks(`[{"name":"a/b","title":"b","state":"working"},{"name":"a/b/c","title":"c","state":"open","kind":"under"}]`); !ok || len(read) != 2 || lineWords(read[1]) != "under it: c" {
		t.Errorf("a list an older gnosh kept was read as %v, %v", read, ok)
	}

	// Taken up: it is the todo in hand, and the tree the session goes back
	// to follows it, with the todo it stood in as the way back, and nothing
	// in progress there; that task is not listed a second time.
	b.mem(`mem.Frame("improve-task-list").Push()`)
	want("in the other work", "[>>] improve the task list | "+way)
	b.work("list.txt")
	b.mem(`mem.Pop("the list shows every todo the session has open")`)
	want("back from the other work", inHand+" | "+under+" | "+rest)

	// Other work made at the top and entered in one call, which is what the
	// frame line asks for; and one more from inside it: the way back is
	// every step of it, nearest first, the nearest marked.
	b.mem(`mem.Later("answer the port question").Push()`)
	want("in other work entered at once", "[>>] answer the port question | "+way)
	b.work("ports.txt")
	b.mem(`mem.Later("look up the port list").Push()`)
	want("in other work entered from other work",
		"[>>] look up the port list | [<] then back to \"answer the port question\" | "+strings.Replace(way, "[<]", "[ ]", 1))
	b.work("portlist.txt")
	b.mem(`mem.Pop("8080 and 9090 are taken")`)
	want("one step back", "[>>] answer the port question | "+way)
	b.work("answer.txt")
	b.mem(`mem.Pop("told the user: 8080 and 9090 are taken")`)
	want("all the way back", inHand+" | "+under+" | "+rest)

	// Left open, the other work is still the session's, at the top.
	b.mem(`mem.Later("tidy the changelog").Push()`)
	b.work("changelog.txt")
	b.mem(`mem.Leave("the user wants it after the release")`)
	want("with other work left open", inHand+" | "+under+" | "+rest+" | [ ] tidy the changelog")

	// The reminder of mem numbers the todos for the model, in a list that
	// has no tree: the task's own todos, the one filed under the todo in
	// hand as "under it: …", and the one at the top.
	j.mu.Lock()
	j.remind.replies = remindAfter
	j.mu.Unlock()
	reminder := j.memReminder()
	for _, piece := range []string{
		"1. change hello to hi in greet.txt (in progress)\n2. under it: check the spelling of hi (pending)\n3. note the change in NOTES.md (pending)\n4. tidy the changelog (pending)",
	} {
		if !strings.Contains(reminder, piece) {
			t.Errorf("the reminder of mem lacks %q:\n%s", piece, reminder)
		}
	}
	if strings.Contains(reminder, "rename the greeting (") {
		t.Errorf("the reminder of mem numbers the task's own line among its todos:\n%s", reminder)
	}
}

// A session several todos deep in its work has a line for each of them:
// the list is the task as a tree, down to the todo the session is in, with
// the todos of each on the way beside it and what is under the one in hand
// (Jae, 7 December 2026, of a session three todos deep in work it had
// filed under two other things: "Why don't i see todo frame stack/tree".
// The list had the task's own todos, and the whole of the work in hand was
// the name on one of its lines). Moved to the top, the work is the task in
// hand with its own tree, and what it was filed under is the way back.
func TestTaskListDrawsTheStackAsATree(t *testing.T) {
	b := newBench(t, Options{}, nil)
	j := b.join()
	want := func(what, list string) {
		t.Helper()
		if got := b.list(); got != list {
			t.Errorf("the task list, %s:\n%s\nwant:\n%s", what, strings.ReplaceAll(got, " | ", "\n"), strings.ReplaceAll(list, " | ", "\n"))
		}
	}
	b.mem(`mem.Todo("sort the photos", "find the folder", "name the albums").Push()`)
	b.mem(`mem.Next()`)
	b.work("a.txt")
	// Other work, filed under the todo in hand as it was before such work
	// went to the top, and work under that.
	b.mem(`mem.Todo("build the importer").Push()`)
	b.work("b.txt")
	b.mem(`mem.Todo("round one").Push()`)
	b.work("c.txt")
	b.mem(`mem.Pop("round one reads a file")`)
	b.mem(`mem.Todo("round two").Push()`)
	b.work("d.txt")
	b.mem(`mem.Todo("run every test").Push()`)
	b.work("e.txt")
	b.mem(`mem.Todo("fix the failing one")`)
	want("five todos deep", "[>] sort the photos"+
		" | · [>] find the folder"+
		" | · · [>] build the importer"+
		" | · · · [x] round one"+
		" | · · · [>] round two"+
		" | · · · · [>>] run every test"+
		" | · · · · · [ ] fix the failing one"+
		" | · [ ] name the albums")
	if got, _ := b.fact("frame"); got != "sort-photos/find-folder/build-importer/round-two/run-every-test" {
		t.Errorf("the status line's frame: %q", got)
	}

	// The model's reminder numbers its todos in a list with no tree, as it
	// did: the task's own, and the one under the todo in hand.
	j.mu.Lock()
	j.remind.replies = remindAfter
	j.mu.Unlock()
	if reminder := j.memReminder(); !strings.Contains(reminder, "1. find the folder (in progress)\n2. under it: fix the failing one (pending)\n3. name the albums (pending)") || strings.Contains(reminder, "round one") || strings.Contains(reminder, "sort the photos (") {
		t.Errorf("the reminder of mem:\n%s", reminder)
	}

	// Moved to the top by the person: the work is the task in hand, a tree
	// of its own, and the todo it was filed under is the way back, in its
	// own task's tree.
	var said []string
	if err := j.memSlash(context.Background(), &app.SlashContext{Args: "top build-importer", Session: b.s, Say: func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) }}); err != nil {
		t.Fatalf("/mem top: %v\n%s", err, strings.Join(said, "\n"))
	}
	const photos = " | [ ] sort the photos | · [<] then back to \"find the folder\" | · [ ] name the albums"
	want("moved to the top", "[>] build the importer"+
		" | · [x] round one"+
		" | · [>] round two"+
		" | · · [>>] run every test"+
		" | · · · [ ] fix the failing one"+photos)
	if got, _ := b.fact("frame"); got != "build-importer/round-two/run-every-test" {
		t.Errorf("the status line's frame after the move: %q", got)
	}

	// A todo closed is a ticked line under the one the session is back in,
	// and what was under it is no longer listed.
	b.mem(`mem.Drop("fix-failing-one", "none fails")`)
	b.mem(`mem.Pop("every test passes")`)
	want("back in round two", "[>] build the importer | · [x] round one | · [>>] round two | · · [x] run every test"+photos)
}

// Leaving hands back the thoughts of what it leaves, as a pop does, and
// the harness's line on the cut says they are listed above: one count, not
// counting the reason the call gives, which the call itself holds; and of
// several frames left in one call, each by its todo (spec/DECISIONS.md
// item 525).
func TestLeavingHandsBackTheThoughts(t *testing.T) {
	b := newBench(t, Options{}, nil)
	b.mem(`mem.Todo("ship it", "build it", "test it").Push()`)
	b.mem(`mem.Next()`)
	b.work("build.txt")
	b.mem(`mem.Think("flags", "the build needs -trimpath")`)
	got := b.mem(`mem.Leave("the user wants the tests first")`)
	has(t, "a leave with a reason", got, "its thoughts, kept: `flags`: the build needs -trimpath\n", "and so does its thought, listed above")
	hasNot(t, "a leave with a reason", got, "2 thoughts", "left open: the user wants the tests first")

	b.mem(`mem.Later("fix the login page").Push()`)
	b.work("login.txt")
	b.mem(`mem.Think("bug", "the handler is never attached")`)
	b.mem(`mem.Todo("find where").Push()`)
	b.work("where.txt")
	b.mem(`mem.Think("spot", "it belongs in init()")`)
	got = b.mem(`mem.Frame("fix-login-page").Leave("after the tests")`)
	has(t, "a leave of two frames", got,
		"the thoughts of `fix-login-page/find-where`, kept: `spot`: it belongs in init()\n",
		"the thoughts of `fix-login-page`, kept: `bug`: the handler is never attached\n")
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
		inHand = "[>] rename the greeting | · [>>] change hello to hi in greet.txt"
		under  = "· · [ ] check the spelling of hi"
		rest   = "· [ ] note the change in NOTES.md"
		// The list as an older gnosh kept it, which had no tree: the
		// task's own todos, side by side.
		kept = "[>>] change hello to hi in greet.txt | [ ] note the change in NOTES.md"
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
	full := inHand + " | " + under + " | " + rest + " | [ ] improve the task list"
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
	if got, want := b.list(), kept; got != want {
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
	newer := inHand + " | " + under + " | " + rest + " | [ ] tidy the changelog | [ ] improve the task list"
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

// A dropped todo shows as dropped: Jae, 1 January 2027, "dropped is its
// own status, so it should show as dropped" (item 527).
func TestTaskListShowsADroppedTodo(t *testing.T) {
	b := newBench(t, Options{}, nil)
	b.mem(`mem.Todo("ship", "build", "bisect", "test").Push()`)
	b.mem(`mem.Drop("ship/bisect", "no good commit")`)
	if got := b.list(); !strings.Contains(got, "· [-] bisect") || strings.Count(got, "bisect") != 1 {
		t.Errorf("the task list shows no dropped todo as dropped:\n%s", got)
	}
}

// A task whose todos were all dropped is still read to the model by its
// own line; a dropped line is never read (item 527).
func TestTheReminderKeepsATaskWhoseTodosWereDropped(t *testing.T) {
	list := []gnovmtools.TaskLine{
		{Name: "ship", Title: "ship it", State: gnovmtools.LineOpen},
		{Name: "ship/tag", Title: "tag", State: gnovmtools.LineDropped, Depth: 1},
	}
	got := remindLines(list, nil)
	if len(got) != 1 || got[0].Name != "ship" {
		t.Errorf("the reminder reads %+v, want the task alone", got)
	}
}

// A line folded under a todo off the way down is never read to the model,
// nor shown to the label request: the list they read is as it was before
// the list could be opened (item 528).
func TestFoldedLinesAreNotRead(t *testing.T) {
	list := []gnovmtools.TaskLine{
		{Name: "ship", Title: "ship it", State: gnovmtools.LineWorking},
		{Name: "ship/build", Title: "build", State: gnovmtools.LineDone, Depth: 1},
		{Name: "ship/build/lint", Title: "lint", State: gnovmtools.LineOpen, Depth: 2, Folded: true},
		{Name: "ship/test", Title: "test", State: gnovmtools.LineWorking, Depth: 1},
		{Name: "tidy", Title: "tidy up", State: gnovmtools.LineOpen, Kind: gnovmtools.LineTop},
		{Name: "tidy/log", Title: "the log", State: gnovmtools.LineOpen, Depth: 1, Folded: true},
	}
	var read []string
	for _, l := range remindLines(list, nil) {
		read = append(read, l.Name)
	}
	if want := []string{"ship/build", "ship/test", "tidy"}; !slices.Equal(read, want) {
		t.Errorf("the reminder reads %q, want %q", read, want)
	}
	j := newBench(t, Options{}, nil).join()
	j.mu.Lock()
	j.tasks.list = list
	j.mu.Unlock()
	if in := j.labelInput(askRecord{Name: "asked-go-back", Words: "go back to it"}); !slices.Equal(in.Open, []string{"ship it", "test", "tidy up"}) {
		t.Errorf("the label request is shown %q as open", in.Open)
	}
}

// The todos folded under a todo at the top are of its kind: a list with no
// task in hand is of no task, whatever the todos at the top hold, so that a
// reading of it asks mem for none (taskOf, refreshNow).
func TestAListWithNoTaskInHandIsOfNone(t *testing.T) {
	list := gnovmtools.MemLines(gnovm.MemList{Tops: []gnovm.MemRow{{Name: "tidy", Title: "tidy up",
		Steps: []gnovm.MemStep{{Name: "tidy/changelog", Title: "the changelog"}}}}}, "s1")
	if len(list) != 2 || !list[1].Folded {
		t.Fatalf("the list is %+v, want the todo at the top and the one folded under it", list)
	}
	if got := taskOf(list); got != "" {
		t.Errorf("a list with no task in hand is of %q", got)
	}
}
