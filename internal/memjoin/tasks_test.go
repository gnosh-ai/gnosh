package memjoin

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// A session that holds several todos at once shows each in its own words,
// and one line at most is the one in hand: the line of the todo it stands
// in (Jae, 16 November 2026: one frame stood on three lines of the task
// list, "why is there repetition"). In a tree that line is the todo's own,
// as deep as the todo stands under the task. In a list an older gnosh kept,
// which had the task's own todos and no tree, it is the line in progress
// that holds the todo. No line reads the frame by its name: the tree says
// where the session stands, and the status line has the name.
func TestShowTasksMarksOneLineInHand(t *testing.T) {
	var got []app.Task
	j := &join{main: true, s: &app.Session{Tasks: func(ts []app.Task) { got = ts }}}
	line := func(depth int, name, title string, state gnovmtools.LineState) gnovmtools.TaskLine {
		return gnovmtools.TaskLine{Name: name, Title: title, AtWork: title, State: state, Depth: depth}
	}
	shown := func(stack ...transcript.Frame) []string {
		t.Helper()
		j.showTasks(stack)
		var out []string
		for _, task := range got {
			words := strings.Repeat("·", task.Depth)
			if task.InHand {
				words += "*"
			}
			out = append(out, words+task.ActiveForm)
		}
		return out
	}
	task := transcript.Frame{ID: "forum", Label: "the forum"}
	backend := transcript.Frame{ID: "forum/backend", Label: "build the backend and API"}
	api := transcript.Frame{ID: "forum/backend/api", Label: "build the API"}

	j.tasks.list = []gnovmtools.TaskLine{
		line(0, "forum", "the forum", gnovmtools.LineWorking),
		line(1, "forum/research", "research models", gnovmtools.LineDone),
		line(1, "forum/backend", "build the backend and API", gnovmtools.LineWorking),
		line(2, "forum/backend/api", "build the API", gnovmtools.LineWorking),
		line(1, "forum/frontend", "build the frontend", gnovmtools.LineWorking),
		line(1, "forum/deploy", "deploy it", gnovmtools.LineWorking),
		line(1, "forum/matchbox", "build the matchbox", gnovmtools.LineOpen),
	}
	tree := []string{"the forum", "·research models", "·build the backend and API", "··build the API", "·build the frontend", "·deploy it", "·build the matchbox"}
	mark := func(at int) []string {
		out := slices.Clone(tree)
		if at >= 0 {
			out[at] = strings.Repeat("·", j.tasks.list[at].Depth) + "*" + j.tasks.list[at].Title
		}
		return out
	}
	if got, want := shown(task, backend, api), mark(3); !slices.Equal(got, want) {
		t.Errorf("standing two todos down, with three todos held:\n%q\nwant:\n%q", got, want)
	}
	if got, want := shown(task, backend), mark(2); !slices.Equal(got, want) {
		t.Errorf("standing in a todo of the task:\n%q\nwant:\n%q", got, want)
	}
	if got, want := shown(task), mark(0); !slices.Equal(got, want) {
		t.Errorf("standing in the task:\n%q\nwant:\n%q", got, want)
	}
	if got, want := shown(), mark(-1); !slices.Equal(got, want) {
		t.Errorf("at the root:\n%q\nwant:\n%q", got, want)
	}
	// A frame the tree has no line of: the task's line holds every todo
	// under it, and is not taken for it.
	if got, want := shown(task, transcript.Frame{ID: "forum/frontend/css"}), mark(-1); !slices.Equal(got, want) {
		t.Errorf("standing in a todo the tree has no line of:\n%q\nwant:\n%q", got, want)
	}

	// The list as an older gnosh kept it: the task's own todos, side by side.
	j.tasks.list = []gnovmtools.TaskLine{
		line(0, "forum/research", "research models", gnovmtools.LineDone),
		line(0, "forum/backend", "build the backend and API", gnovmtools.LineWorking),
		line(0, "forum/frontend", "build the frontend", gnovmtools.LineWorking),
		line(0, "forum/deploy", "deploy it", gnovmtools.LineWorking),
		line(0, "forum/matchbox", "build the matchbox", gnovmtools.LineOpen),
	}
	if got, want := shown(task, api), []string{"research models", "*build the backend and API", "build the frontend", "deploy it", "build the matchbox"}; !slices.Equal(got, want) {
		t.Errorf("an older list, standing under one of three held todos:\n%q\nwant:\n%q", got, want)
	}
	if got, want := shown(task), []string{"research models", "build the backend and API", "build the frontend", "deploy it", "build the matchbox"}; !slices.Equal(got, want) {
		t.Errorf("an older list, standing in the task:\n%q\nwant:\n%q", got, want)
	}
}

// The reminder of mem numbers the todos for the model in a list that has no
// tree: of the tree it takes the task's own todos and the open todos under
// the one the session stands in, as "under it: …", and leaves out the task's
// own line and the todos between, whatever line follows the task's.
func TestRemindLinesAreAListWithNoTree(t *testing.T) {
	line := func(depth int, name, title string, state gnovmtools.LineState) gnovmtools.TaskLine {
		return gnovmtools.TaskLine{Name: name, Title: title, AtWork: title, State: state, Depth: depth}
	}
	list := []gnovmtools.TaskLine{
		line(0, "ship", "ship it", gnovmtools.LineWorking),
		{Name: "ship/test/race", Title: "find the race", AtWork: "find the race", State: gnovmtools.LineOpen, Kind: gnovmtools.LineBack, Depth: 1},
		line(1, "ship/docs", "docs", gnovmtools.LineWorking),
		line(2, "ship/docs/intro", "the intro", gnovmtools.LineWorking),
		line(3, "ship/docs/intro/draft", "draft it", gnovmtools.LineOpen),
		line(3, "ship/docs/intro/old", "an old draft", gnovmtools.LineDone),
		line(2, "ship/docs/index", "the index", gnovmtools.LineOpen),
		line(1, "ship/tag", "tag it", gnovmtools.LineOpen),
		{Name: "tidy", Title: "tidy up", AtWork: "tidy up", State: gnovmtools.LineOpen, Kind: gnovmtools.LineTop},
	}
	words := func(stack ...transcript.Frame) []string {
		var out []string
		for _, l := range remindLines(list, stack) {
			out = append(out, lineWords(l)+" ("+l.State.String()+")")
		}
		return out
	}
	want := []string{"then back to `ship/test/race` \"find the race\" (open)", "docs (working)", "under it: draft it (open)", "tag it (open)", "tidy up (open)"}
	if got := words(transcript.Frame{ID: "ship"}, transcript.Frame{ID: "ship/docs"}, transcript.Frame{ID: "ship/docs/intro"}); !slices.Equal(got, want) {
		t.Errorf("the reminder's lines, two todos down:\n%q\nwant:\n%q", got, want)
	}
	// At the root nothing is under a line in hand.
	want = []string{"then back to `ship/test/race` \"find the race\" (open)", "docs (working)", "tag it (open)", "tidy up (open)"}
	if got := words(); !slices.Equal(got, want) {
		t.Errorf("the reminder's lines at the root:\n%q\nwant:\n%q", got, want)
	}
	// A task with no todos is its one line, and a list an older gnosh kept
	// reads as it is.
	list = []gnovmtools.TaskLine{line(0, "tidy", "tidy up", gnovmtools.LineWorking)}
	if got := words(transcript.Frame{ID: "tidy"}); !slices.Equal(got, []string{"tidy up (working)"}) {
		t.Errorf("the reminder's lines of a task with no todos: %q", got)
	}
	list = []gnovmtools.TaskLine{
		line(0, "ship/build", "build", gnovmtools.LineDone),
		line(0, "ship/test", "test", gnovmtools.LineWorking),
		{Name: "ship/test/rerun", Title: "run it again", AtWork: "run it again", State: gnovmtools.LineOpen, Kind: gnovmtools.LineUnder},
	}
	if got := words(transcript.Frame{ID: "ship"}, transcript.Frame{ID: "ship/test"}); !slices.Equal(got, []string{"build (done)", "test (working)", "under it: run it again (open)"}) {
		t.Errorf("the reminder's lines of a list an older gnosh kept: %q", got)
	}
	// Of a tree of the way back, only the way back's own line, as it was
	// before the tree was drawn (spec/DECISIONS.md item 525).
	way := func(depth int, kind gnovmtools.LineKind, name, title string) gnovmtools.TaskLine {
		return gnovmtools.TaskLine{Name: name, Title: title, AtWork: title, State: gnovmtools.LineOpen, Kind: kind, Depth: depth}
	}
	list = []gnovmtools.TaskLine{
		line(0, "asked-login", "asked: fix the login page", gnovmtools.LineWorking),
		way(0, gnovmtools.LineWay, "build", "build the feature"),
		way(1, gnovmtools.LineWay, "build/code", "write the code"),
		way(2, gnovmtools.LineBack, "build/code/parser", "the parser"),
		way(2, gnovmtools.LineWay, "build/code/lexer", "the lexer"),
	}
	if got := words(transcript.Frame{ID: "build"}, transcript.Frame{ID: "build/code"}, transcript.Frame{ID: "build/code/parser"}, transcript.Frame{ID: "asked-login"}); !slices.Equal(got, []string{"asked: fix the login page (working)", "then back to `build/code/parser` \"the parser\" (open)"}) {
		t.Errorf("the reminder's lines with a tree of the way back: %q", got)
	}
}

// A prompt typed while the session stands in a todo is no longer told that
// a message which only asks something is answered and no more, whether it
// starts a turn or joins one at work. From 8 December 2026 one that started
// a turn was (Jae: "i asked it a question or something and instead of
// waiting for me to prompt again it started doing work. it shouldn't do
// that as much"); on 12 December his chat on a machine at home answered
// four orders of his with words alone, each typed inside a todo. The check
// of his messages keeps the wish now: a question is closed as answered,
// and nothing sends the agent on from it (spec/DECISIONS.md item 435).
func TestFrameLineLeavesQuestionsToTheCheck(t *testing.T) {
	const asked = "only asks you something"
	b := newBench(t, Options{}, nil)
	b.mem(`mem.Todo("rename the greeting", "change hello to hi in greet.txt").Push()`)
	line := func(folded bool) string {
		t.Helper()
		parts, err := b.c.PromptLines[0](context.Background(), agent.LineInfo{Prompt: agent.Prompt{Text: "how far is it?"}, Folded: folded})
		if err != nil {
			t.Fatal(err)
		}
		var texts []string
		for _, p := range parts {
			texts = append(texts, p.Text)
		}
		return strings.Join(texts, "\n")
	}
	for _, folded := range []bool{false, true} {
		if got := line(folded); !strings.Contains(got, "You are in `rename-greeting`") || strings.Contains(got, asked) {
			t.Errorf("the lines of a prompt typed in a todo (folded into a turn at work: %v):\n%s", folded, got)
		}
	}
}
