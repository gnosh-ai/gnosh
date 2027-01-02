package memjoin

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The plan of the todo in hand comes back where the model lacks it
// (spec/DECISIONS.md item 526), end to end, at a small window. A slide
// that takes the round where a todo's first todo was popped gives the plan
// back once, in a note after the slide's line, and the note is marked in
// the session's file. In a later turn the todo above it is popped, which
// takes that note with its work, and the pop's answer gives the plan
// again. After /compact the plan follows the digest.
func TestThePlanComesBackWhereTheModelLacksIt(t *testing.T) {
	texts := wholeTexts
	read := func(name string) map[string]any { return map[string]any{"file_path": name} }
	w := newWorld(t,
		reply(memCall("c1", `mem.Todo("review the files", "check the names", "read the files").Push()`)),
		reply(memCall("c2", `mem.Next()`)),
		reply(memCall("c3", `mem.Think("names", "every name is lower case")`)),
		reply(memCall("c4", `mem.Pop("the names are fine")`)),
		reply(memCall("c5", `mem.Next()`)),
		reply(call("c6", "Read", read("alpha.txt"))),
		reply(call("c7", "Read", read("bravo.txt"))),
		reply(call("c8", "Read", read("charlie.txt"))),
		reply(call("c9", "Read", read("delta.txt"))),
		says("I am reading the files."),
	)
	for _, name := range []string{"alpha", "bravo", "charlie", "delta"} {
		w.Write(name+".txt", filler(name, 6000))
	}
	w.Model.SetWindow(windowWithRoom(startTokens(t, "review the files")))
	w.run("-y", "-p", "review the files").wantCode(t, 0)
	plan := "your plan so far:\n  (key: [x] done, [>] your todo or one above it)\n  [>] `review-files` \"review the files\"\n    [x] `check-names` \"check the names\" → the names are fine (thought `names`: every name is lower case)\n    [>] `read-files` \"read the files\"  ← you are here"
	reqs := w.script.requests()
	given := -1
	for i, req := range reqs {
		if strings.Contains(string(req.Body), "your plan so far:") {
			given = i
			break
		}
	}
	if given < 0 {
		t.Fatalf("no request after the slide gave the plan back")
	}
	has(t, "the request after the slide", texts(reqs[given]), plan)
	last := texts(reqs[len(reqs)-1])
	if n := strings.Count(last, "your plan so far:"); n != 1 {
		t.Errorf("the turn's last request gives the plan %d times, want once:\n%s", n, last)
	}

	// The note that gave it is marked, beside it in the session's file.
	if got := w.planMarks(w.Sessions()[0]); len(got) == 0 || !strings.Contains(got[0], "your plan so far:") {
		t.Fatalf("the note that gave the plan back is not marked: %q", got)
	}

	// The todo above is popped in a later turn: its work, and the note in
	// it, leave the context, and the pop's answer gives the plan again.
	w.script.add(reply(memCall("c10", `mem.Pop("read all four")`)), says("All four are read."))
	w.run("-y", "-c", "-p", "go on").wantCode(t, 0)
	reqs = w.script.requests()
	last = texts(reqs[len(reqs)-1])
	has(t, "the answer of the pop back into the todo", last, "your plan so far:\n  (key: [x] done, [>] your todo or one above it)\n  [>] `review-files` \"review the files\"  ← you are here\n    [x] `check-names` \"check the names\" → the names are fine (thought `names`: every name is lower case)\n    [x] `read-files` \"read the files\" → read all four")
	if n := strings.Count(last, "your plan so far:"); n != 1 {
		t.Errorf("after the pop the plan is in the view %d times, want once:\n%s", n, last)
	}

	// After a summary, the plan follows the digest, once.
	w.script.add(says("The files were reviewed."))
	w.run("-c", "-p", "/compact").wantCode(t, 0)
	w.script.add(says("Nothing is left."))
	w.run("-c", "-p", "what is left?").wantCode(t, 0)
	reqs = w.script.requests()
	last = texts(reqs[len(reqs)-1])
	if n := strings.Count(last, "your plan so far:"); n != 1 {
		t.Errorf("after the summary the plan is in the view %d times, want once:\n%s", n, last)
	}
	w.script.done()
}

// wholeTexts is every message of a request, whole.
func wholeTexts(r apptest.Request) string {
	var b strings.Builder
	for _, m := range messagesOf(r) {
		b.WriteString(m.text + "\n")
	}
	return b.String()
}

// planMarks is the text of each row the session's file marks as having
// given a frame's plan back, in order.
func (w *world) planMarks(path string) []string {
	var rows []string
	entries := w.session(path).Entries()
	for i, e := range entries {
		if e.Type != transcript.TypeMeta || e.Key != metaSaid || !strings.HasPrefix(e.Value, markLevel) {
			continue
		}
		for k := i - 1; k >= 0; k-- {
			if ty := entries[k].Type; ty != transcript.TypeMeta && ty != transcript.TypeFrame {
				text := ""
				for _, b := range entries[k].Message.Blocks {
					text += b.Text
				}
				rows = append(rows, text)
				break
			}
		}
	}
	return rows
}

// The plan given back stays while its note is in the view, and comes back
// when it is not. A later slide that takes the note gives it again; a pop
// in the same turn spares the note, and its answer gives nothing.
func TestThePlanIsGivenAgainOnlyWhenItsNoteGoes(t *testing.T) {
	read := func(name string) map[string]any { return map[string]any{"file_path": name} }
	files := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel"}
	replies := []apptest.Reply{
		reply(memCall("c1", `mem.Todo("review the files", "check the names", "read the files").Push()`)),
		reply(memCall("c2", `mem.Next()`)),
		reply(memCall("c3", `mem.Think("names", "every name is lower case")`)),
		reply(memCall("c4", `mem.Pop("the names are fine")`)),
		reply(memCall("c5", `mem.Next()`)),
	}
	for i, name := range files {
		replies = append(replies, reply(call(fmt.Sprintf("r%d", i), "Read", read(name+".txt"))))
	}
	replies = append(replies, reply(memCall("c6", `mem.Pop("all eight read")`)), says("All eight are read."))
	w := newWorld(t, replies...)
	for _, name := range files {
		w.Write(name+".txt", filler(name, 6000))
	}
	w.Model.SetWindow(windowWithRoom(startTokens(t, "review the files")))
	w.run("-y", "-p", "review the files").wantCode(t, 0)
	w.script.done()
	if marks := w.planMarks(w.Sessions()[0]); len(marks) < 2 {
		t.Errorf("the plan was given %d times, want again after the later slide took its note: %q", len(marks), marks)
	}
	reqs := w.script.requests()
	last := wholeTexts(reqs[len(reqs)-1])
	if n := strings.Count(last, "your plan so far:"); n != 1 {
		t.Errorf("the last request holds the plan %d times, want once: the pop in the same turn spared its note:\n%s", n, last)
	}
}

// While other work runs on top of the old tree, a slide of the old tree
// gives nothing of it; the way back, in a later turn, lands with its plan.
func TestTheWayBackLandsWithThePlan(t *testing.T) {
	read := func(name string) map[string]any { return map[string]any{"file_path": name} }
	w := newWorld(t,
		reply(memCall("c1", `mem.Todo("review the files", "check the names", "read the files").Push()`)),
		reply(memCall("c2", `mem.Next()`)),
		reply(memCall("c3", `mem.Think("names", "every name is lower case")`)),
		reply(memCall("c4", `mem.Pop("the names are fine")`)),
		reply(memCall("c5", `mem.Next()`)),
		reply(memCall("c6", `mem.Later("fix the login page").Push()`)),
		reply(call("c7", "Read", read("alpha.txt"))),
		reply(call("c8", "Read", read("bravo.txt"))),
		reply(call("c9", "Read", read("charlie.txt"))),
		reply(call("c10", "Read", read("delta.txt"))),
		says("I am on the login page."),
	)
	for _, name := range []string{"alpha", "bravo", "charlie", "delta"} {
		w.Write(name+".txt", filler(name, 6000))
	}
	w.Model.SetWindow(windowWithRoom(startTokens(t, "review the files")))
	w.run("-y", "-p", "review the files").wantCode(t, 0)
	for i, req := range w.script.requests() {
		hasNot(t, fmt.Sprintf("request %d, in the other work", i), wholeTexts(req), "your plan so far:")
	}
	w.script.add(reply(memCall("c11", `mem.Drop("fix-login-page", "back to the files")`)), says("Back to the files."))
	w.run("-y", "-c", "-p", "drop that and go back to the files").wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	has(t, "the answer of the way back", wholeTexts(reqs[len(reqs)-1]),
		"your plan so far:\n  (key: [x] done, [>] your todo or one above it)\n  [>] `review-files` \"review the files\"\n    [x] `check-names` \"check the names\" → the names are fine (thought `names`: every name is lower case)\n    [>] `read-files` \"read the files\" (held by this session", "  ← you are here\n")
}

// A session /goal binds stands in its goal: a slide of the root rounds
// takes the goal's own work, and gives its plan back.
func TestARootSlideGivesTheGoalsPlan(t *testing.T) {
	read := func(name string) map[string]any { return map[string]any{"file_path": name} }
	w := newWorld(t,
		reply(memCall("c1", `mem.Todo("check the names")`)),
		reply(memCall("c2", `mem.Next()`)),
		reply(memCall("c3", `mem.Think("names", "every name is lower case")`)),
		reply(memCall("c4", `mem.Pop("the names are fine")`)),
		reply(call("c5", "Read", read("alpha.txt"))),
		reply(call("c6", "Read", read("bravo.txt"))),
		reply(call("c7", "Read", read("charlie.txt"))),
		reply(call("c8", "Read", read("delta.txt"))),
		reply(memCall("c9", `mem.Done("`+goalName+`", "the names are fine and the files are read")`)),
		says("Done."),
	)
	for _, name := range []string{"alpha", "bravo", "charlie", "delta"} {
		w.Write(name+".txt", filler(name, 6000))
	}
	w.Model.SetWindow(windowWithRoom(startTokens(t, "review the files")))
	w.run("-y", "-p", "--goal", "greeting says hi", "check the names, then read the four files").wantCode(t, 0)
	w.script.done()
	reqs := w.script.requests()
	found := false
	for _, req := range reqs {
		if text := wholeTexts(req); strings.Contains(text, "your plan so far:") {
			has(t, "the plan after the root's slide", text, "`"+goalName+"` \"greeting says hi\"", "[x] `check-names` \"check the names\" → the names are fine")
			found = true
			break
		}
	}
	if !found {
		t.Errorf("no request after the root's slide gave the goal's plan back")
	}
}

// The active tree is the work in hand: the whole stack with no way back,
// the work taken up alone with one, and a /goal under them while its tree
// is the goal's.
func TestTheActiveTreeIsTheWorkInHand(t *testing.T) {
	frames := func(ids ...string) []transcript.Frame {
		out := make([]transcript.Frame, len(ids))
		for i, id := range ids {
			out[i] = transcript.Frame{ID: id, UUID: "push-" + id, ToolUseID: "call-" + id}
		}
		return out
	}
	ids := func(fs []planFrame) string {
		var s []string
		for _, f := range fs {
			s = append(s, f.key)
		}
		return strings.Join(s, " ")
	}
	for _, c := range []struct {
		name, goal string
		stack      []transcript.Frame
		want       string
	}{
		{"no way back", "", frames("a", "a/b"), "push-a push-a/b"},
		{"work taken up", "", frames("a", "a/b", "c", "c/d"), "push-c push-c/d"},
		{"a /goal's own tree", "g", frames("g/a", "g/a/b"), "goal:g push-g/a push-g/a/b"},
		{"a /goal standing at its root", "g", nil, "goal:g"},
		{"other work in a /goal session", "g", frames("g/a", "c"), "push-c"},
	} {
		if got := ids(activeTree(c.stack, c.goal)); got != c.want {
			t.Errorf("%s: the active tree is %q, want %q", c.name, got, c.want)
		}
	}
}
