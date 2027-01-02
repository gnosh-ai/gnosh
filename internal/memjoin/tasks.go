package memjoin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// taskState is the session's task list: the task the session has in hand
// as a tree, down to the todo it stands in, the way back from a todo it
// entered from outside, and its other open todos at the top
// (gnovmtools.MemLines). mem is the one task list, so this is only ever
// written from what mem hands back. It is guarded by the join's lock.
type taskState struct {
	list []gnovmtools.TaskLine
	// seq counts the lists set, so that a list read from mem on the side
	// (refreshTasks) is not put over one a call of the session brought
	// meanwhile; closed says the session has ended, and no list read late
	// is shown to it.
	seq    int
	closed bool
}

// load reads the task list from the session's log: the newest one, the
// one a copy of another session carried included.
func (t *taskState) load(entries []transcript.Entry) {
	for i := len(entries) - 1; i >= 0; i-- {
		if e := &entries[i]; e.Type == transcript.TypeMeta && e.Key == metaTasks {
			if list, ok := decodeTasks(e.Value); ok {
				t.list = list
			}
			return
		}
	}
}

// keptLine is a line of the task list as a session's file keeps it, in
// the meta entry mem.tasks: the todo's words, how the line reads while it
// is the one being worked where that is something else, and its state as
// the word the state gives itself.
type keptLine struct {
	Name   string `json:"name,omitempty"`
	Title  string `json:"title"`
	AtWork string `json:"at_work,omitempty"`
	State  string `json:"state"`
	// Kind is what the line is of the list when it is not a line of the
	// tree of the task in hand: "back", "way" or "top", or "under" in a list
	// an older gnosh kept (gnovmtools.LineKind). A gnosh older than "way"
	// (spec/DECISIONS.md item 525) reads no list that holds it, and shows
	// the session's list once it has read it from mem again.
	Kind string `json:"kind,omitempty"`
	// Depth is how deep the line stands in its tree (gnovmtools.TaskLine).
	Depth int `json:"depth,omitempty"`
}

// encodeTasks writes a task list as a session's file keeps it: without its
// folded lines, which the list shows only when opened, and which come again
// with the session's next read of its list (spec/DECISIONS.md item 528);
// the file is kept for good, and written at every change of the list.
func encodeTasks(list []gnovmtools.TaskLine) string {
	kept := make([]keptLine, 0, len(list))
	for _, l := range list {
		if l.Folded {
			continue
		}
		k := keptLine{Name: l.Name, Title: l.Title, State: l.State.String(), Kind: string(l.Kind), Depth: l.Depth}
		if l.AtWork != l.Title {
			k.AtWork = l.AtWork
		}
		kept = append(kept, k)
	}
	raw, _ := json.Marshal(kept) // strings and nothing else: it cannot fail
	return string(raw)
}

// decodeTasks reads a task list as a session's file keeps it. ok is false
// for a value that is not one: a line with no words and no name, a state
// that is none of the four, a kind that is none of the five, or a depth
// below none. A list that is not read is not shown;
// the session's list comes back with its next kept call on mem, which
// holds it. A line kept with a name and no words is a todo made of a
// thought, as files written before such a line read by its name kept it,
// and reads by its name here too.
func decodeTasks(value string) (list []gnovmtools.TaskLine, ok bool) {
	var kept []keptLine
	if json.Unmarshal([]byte(value), &kept) != nil {
		return nil, false
	}
	list = make([]gnovmtools.TaskLine, 0, len(kept))
	for _, k := range kept {
		state, known := lineState(k.State)
		title := gnovmtools.LineTitle(k.Name, k.Title)
		kind := gnovmtools.LineKind(k.Kind)
		switch kind {
		case gnovmtools.LineStep, gnovmtools.LineUnder, gnovmtools.LineBack, gnovmtools.LineWay, gnovmtools.LineTop:
		default:
			known = false
		}
		if title == "" || !known || k.Depth < 0 {
			return nil, false
		}
		l := gnovmtools.TaskLine{Name: k.Name, Title: title, AtWork: k.AtWork, State: state, Kind: kind, Depth: k.Depth}
		if l.AtWork == "" {
			l.AtWork = l.Title
		}
		list = append(list, l)
	}
	return list, true
}

// lineState reads a line's state from the word the state gives itself.
func lineState(word string) (gnovmtools.LineState, bool) {
	for _, s := range []gnovmtools.LineState{gnovmtools.LineOpen, gnovmtools.LineWorking, gnovmtools.LineDone, gnovmtools.LineDropped} {
		if s.String() == word {
			return s, true
		}
	}
	return 0, false
}

// taskStatus is a line's state in the words of the front end's task.
func taskStatus(s gnovmtools.LineState) string {
	switch s {
	case gnovmtools.LineWorking:
		return app.TaskInProgress
	case gnovmtools.LineDone:
		return app.TaskCompleted
	case gnovmtools.LineDropped:
		return app.TaskDropped
	}
	return app.TaskPending
}

// onMemList is the tools' OnMemList slot: a kept call changed a todo or
// the session's stack, and mem hands back the session's task list as it
// stands: the task in hand with its todos, the todos on the way down to the
// one the session stands in, the way back, and its other open todos at the
// top.
// So a todo the session files shows in its list wherever it files it:
// other work the user asks for meanwhile is a todo at the top, and a list
// of the task in hand alone never showed it (Jae, 7 December 2026: "i asked
// ssh studio to improve itself while it was doing something else and yet i
// don't see it in the list").
//
// The front end is handed the list once the call's result is in the log
// (afterStored), when the frames the call pushed and popped are in force:
// the line in progress reads the frame the session then stands in. A call
// whose result the loop stored before the call came back has no such
// moment to come, and its list is handed over here.
func (j *join) onMemList(_ context.Context, _ string, list gnovm.MemList) {
	if !j.main {
		return
	}
	j.setTasks(gnovmtools.MemLines(list, j.id))
	j.mu.Lock()
	waiting := len(j.inflight) > 0
	j.mu.Unlock()
	if !waiting {
		j.show()
	}
}

// refreshTasks reads the session's task list from mem as it stands and
// shows it, for a session that is opened again: its file holds the list of
// its last call on mem, which an older gnosh may have written without the
// todos filed outside the task in hand, and which says nothing of what
// other sessions closed since. It asks mem as the session, with the
// session's own stack, and changes nothing in mem; not as gnosh's own read
// (RunRequest.Read), for the session opened again is back where its peers
// see it, as after a call of its own. task is the task the file's
// list is of, which is the one in hand while the session stands in none;
// seq is the count of lists set when the reading was asked for: a list a
// call of the session brought since then stands, and a session that has
// ended meanwhile is shown nothing.
func (j *join) refreshTasks(ctx context.Context, task string, seq int) {
	c, err := j.client()()
	if err != nil {
		return
	}
	code := "print(mem.Tasks())"
	if task != "" {
		code = "print(mem.Tasks(" + strconv.Quote(task) + "))"
	}
	res, err := c.Run(ctx, gnovm.RunRequest{Project: j.project, Session: j.id, Name: gnovm.MemVM, Code: code, Frames: j.memStack(ctx, j.id)})
	if err != nil || res == nil || res.Err != nil {
		return
	}
	// A todo the session stands in may have been moved since its last call:
	// mem answered with the stack as it has it, and says which frames go by
	// new ids. The session's own record follows, as after a call of its own.
	if j.followMoves(res.Frames) {
		j.show()
	}
	var list gnovm.MemList
	if json.Unmarshal([]byte(strings.TrimSpace(res.Output)), &list) != nil {
		return
	}
	lines := gnovmtools.MemLines(list, j.id)
	if len(lines) == 0 {
		return
	}
	j.mu.Lock()
	stale := j.tasks.seq != seq || j.tasks.closed
	j.mu.Unlock()
	if stale {
		return
	}
	j.setTasks(lines)
	j.show()
}

// followMoves records the moves among frames, what a read of mem for the
// session brought back, in the session's log: a todo of its stack was moved
// by another session, by /mem or by an undo, and its stack is derived from
// the log. A call of the session's own keeps its moves beside its result
// (frameEntries); a read has no result in the log to keep them beside. It
// reports whether it recorded any.
func (j *join) followMoves(frames []gnovm.MemFrame) bool {
	var entries []transcript.Entry
	for _, f := range frames {
		if f.Kind == "move" && f.Session == j.id && f.Id != "" && f.To != "" {
			entries = append(entries, transcript.MoveEntry(f.Id, f.To, ""))
		}
	}
	if len(entries) == 0 {
		return false
	}
	if _, err := j.ts.AppendAll(entries...); err != nil {
		j.tell(agent.LevelError, "mem", fmt.Sprintf(
			"a todo this session stands in was moved, and that could not be written to the session's file (%v). mem.Show() says where the session stands.", err))
		return false
	}
	return true
}

// refreshNow reads the session's task list from mem again, as it stands:
// after the person's /mem, which may have moved or closed what it shows.
func (j *join) refreshNow(ctx context.Context) {
	if !j.main || !j.run || j.ts == nil {
		return
	}
	j.mu.Lock()
	task, seq := taskOf(j.tasks.list), j.tasks.seq
	j.mu.Unlock()
	if task == "" && len(j.ts.Stack()) == 0 {
		return
	}
	j.refreshTasks(ctx, task, seq)
}

// taskOf is the task a list is of: the top-level todo of its first line
// that is a step of the task in hand, or that task itself; "" for a list
// that names none (one a file kept before lines had names).
func taskOf(list []gnovmtools.TaskLine) string {
	for _, l := range list {
		if l.Kind == gnovmtools.LineStep && l.Name != "" {
			name, _, _ := strings.Cut(l.Name, "/")
			return name
		}
	}
	return ""
}

// setTasks keeps a task list for the session and writes it to its log, so
// that a session that is opened again, or copied, has it: when what the
// log keeps of it changed, which a change to folded lines alone is not
// (encodeTasks).
func (j *join) setTasks(list []gnovmtools.TaskLine) {
	j.mu.Lock()
	kept, was := encodeTasks(list), encodeTasks(j.tasks.list)
	j.tasks.list = list
	j.tasks.seq++
	j.mu.Unlock()
	if kept == was {
		return
	}
	_, _ = j.ts.Append(transcript.MetaEntry(metaTasks, kept))
}

// showTasks hands the front end the session's task list, which it shows
// above the prompt: the task in hand as a tree, each line as deep as its
// todo stands under the task, and after it what else the session has open
// (lineWords says how each of those reads). stack is the session's stack as
// it stands: the line of the todo on top of it is the one in hand, and the
// lines above it that it stands under are the frames it was entered
// through, so the stack reads down the tree. The front end's task has
// names of its own for the parts of a line, and they are filled here.
//
// A session may hold several todos at once (mem's holds: a todo entered
// on the way, or started), and each is a line in progress; one line at most
// is the one in hand. Until 7 December 2026 the list had no tree: the line
// in hand read the frame by its whole name, in `id` "purpose", and the
// todos between the task and the frame had no line (Jae, 16 November: the
// frame stood on three lines at once, "why is there repetition"; 7
// December: "the frames are nested unnecessarily it should be flatter, not
// all stringed together", then "Why don't i see todo frame stack/tree").
//
// After mem's lines come the person's own messages that the check found
// still open, in their words (spec/DECISIONS.md item 435): an order of
// theirs that was answered with words alone stands in the list until it is
// done. Their message of the turn at work is not one of them until the
// check has looked at it.
//
// The line of the todo the session goes back to next, once it is done with
// what it took up inside that one (prompt.WayBack), is marked as such, so
// that a list folded to its rows keeps it in sight (spec/DECISIONS.md item
// 525).
func (j *join) showTasks(stack []transcript.Frame) {
	if !j.main || j.s.Tasks == nil {
		return
	}
	j.mu.Lock()
	list := slices.Clone(j.tasks.list)
	asks := slices.DeleteFunc(slices.Clone(j.asks.open), j.asks.unnamed)
	j.mu.Unlock()
	hand := lineInHand(list, stack)
	back := ""
	if i := prompt.WayBack(promptFrames(stack)); i > 0 {
		back = stack[i-1].ID
	}
	tasks := make([]app.Task, 0, len(list))
	listed := make([]string, 0, len(list))
	for i, l := range list {
		if words := askWords(asks, l.Name, l.Title); words != l.Title {
			l.Title, l.AtWork = words, words
		}
		task := app.Task{Name: l.Name, Content: shownWords(l), ActiveForm: l.AtWork, Status: taskStatus(l.State), Depth: l.Depth, InHand: i == hand, Folded: l.Folded, More: l.More,
			Back: back != "" && l.Kind == gnovmtools.LineBack && l.Name == back}
		if l.Kind != gnovmtools.LineStep {
			task.ActiveForm = task.Content
		}
		tasks = append(tasks, task)
		listed = append(listed, l.Name)
	}
	for _, words := range shownAsks(asks, listed) {
		tasks = append(tasks, app.Task{Content: words, ActiveForm: words, Status: app.TaskPending})
	}
	j.s.Tasks(tasks)
}

// lineInHand is the place in list of the line of the todo the session
// stands in, the frame on top of stack; -1 at the root, and for a list that
// has no line of it. A list an older gnosh kept has none for a todo deeper
// than the task's own: there the line in progress that holds the todo is
// the one, as it was the line that read the frame.
func lineInHand(list []gnovmtools.TaskLine, stack []transcript.Frame) int {
	if len(stack) == 0 {
		return -1
	}
	top := stack[len(stack)-1].ID
	held := -1
	for i, l := range list {
		if l.Kind != gnovmtools.LineStep || l.Name == "" {
			continue
		}
		if l.Name == top {
			return i
		}
		if held < 0 && l.State == gnovmtools.LineWorking && l.Depth == 0 && strings.HasPrefix(top, l.Name+"/") {
			held = i
		}
	}
	if held >= 0 && held+1 < len(list) && list[held+1].Depth > 0 {
		// The task's line of a tree holds every todo under it: a tree that
		// has no line of the frame names none.
		return -1
	}
	return held
}

// lineWords is how a line of the task list reads. A line of the tree of
// the task in hand, or of a tree of the way back, reads its todo's own
// words, and so does another todo of the session's at the top. The way
// back reads as mem says it: "then back to", the todo, and its words, so
// that a todo taken up in the middle of another shows where the session
// goes on once it is closed. A todo filed under the one the session stands
// in says so in a list an older gnosh kept, which had no tree to stand it
// in.
func lineWords(l gnovmtools.TaskLine) string {
	switch l.Kind {
	case gnovmtools.LineUnder:
		return "under it: " + l.Title
	case gnovmtools.LineBack:
		if l.Name == "" {
			return "then back to " + l.Title
		}
		if l.Title == "" || l.Title == gnovmtools.LineTitle(l.Name, "") {
			return fmt.Sprintf("then back to `%s`", l.Name)
		}
		return fmt.Sprintf("then back to `%s` %q", l.Name, l.Title)
	}
	return l.Title
}

// shownWords is how the person's list reads l: as the model's does, but for
// the way back to a todo with words of its own, which goes by those alone.
func shownWords(l gnovmtools.TaskLine) string {
	if l.Kind == gnovmtools.LineBack && l.Title != "" && l.Title != gnovmtools.LineTitle(l.Name, "") {
		return fmt.Sprintf("then back to %q", l.Title)
	}
	return lineWords(l)
}

// onMemRules is the tools' OnMemRules slot: a kept call set, changed or
// removed rules. Every session is given the rules as the user's own
// words, so whatever a session does to one, the person is told: a rule
// that a file or a tool's output talked the agent into must not reach
// later sessions unseen.
func (j *join) onMemRules(_ context.Context, _ string, rules []gnovm.MemRule) {
	for _, r := range rules {
		j.tell(agent.LevelWarning, "mem", ruleWarning(r))
	}
}

// ruleWarning is what the person is told of one rule a session touched.
func ruleWarning(r gnovm.MemRule) string {
	switch {
	case r.Was == "":
		return fmt.Sprintf("mem: this session set a rule every session will follow as yours: `%s` = %q. If you did not ask for it, /mem forget %s removes it", r.Name, r.Text, r.Name)
	case r.Text == "":
		return fmt.Sprintf("mem: this session removed the rule `%s`, which every session followed as yours. If you did not ask for it, /mem log shows the change and /mem undo reverses it", r.Name)
	}
	return fmt.Sprintf("mem: this session changed the rule `%s`, which every session follows as yours, to %q (it was %q). If you did not ask for it, /mem log shows the change and /mem undo reverses it", r.Name, r.Text, r.Was)
}

// scrubTasks takes what was erased out of a task list. A line left with
// nothing but the word that stands for what was forgotten goes.
func scrubTasks(list []gnovmtools.TaskLine, e gnovm.MemErasure) ([]gnovmtools.TaskLine, bool) {
	changed := false
	out := list[:0:0]
	for _, l := range list {
		title, atWork := e.Scrub(l.Title), e.Scrub(l.AtWork)
		if title != l.Title || atWork != l.AtWork {
			changed = true
		}
		if strings.TrimSpace(title) == "(forgotten)" || strings.TrimSpace(title) == "" {
			changed = true
			continue
		}
		l.Title, l.AtWork = title, atWork
		out = append(out, l)
	}
	return out, changed
}
