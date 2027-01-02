// Copyright (C) 2026 Jae Kwon
//
// This file is part of gnosh's GnoVM machine subsystem. It is licensed under
// the GNO Network General Public License, version 6, as published by
// NewTendermint, LLC or its successor, or any later version of that License
// that the Licensor accepts as the proxy under its section 14, by a statement
// published in the canonical copy of internal/gnovm/LICENSE.md; together with
// the Additional Terms (Strong Attribution) in that file.

package gnovmtools

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/gnovm"
)

// TaskLine is one line of a session's task list, as a goal of mem's is
// shown in it: a step of the goal, or the goal itself when it has no
// steps.
type TaskLine struct {
	// Name is the todo's name in mem, as its frame goes by while a session
	// stands in it ("" in a list a session's file kept before names were).
	Name string
	// Title is the todo's words, as mem holds them; for a todo with none,
	// its name (LineTitle).
	Title string
	// AtWork is how the line reads while it is the one being worked. For
	// a todo of mem's that is the same words; whoever shows the list may
	// say more in their place, such as where the session stands.
	AtWork string
	// State is how far the todo has come.
	State LineState
	// Kind says what the line is of the list when it is not a step of the
	// task in hand, or that task itself (LineStep): see the kinds.
	Kind LineKind
	// Depth is how deep the line stands in the tree it is of, the task in
	// hand's or a tree of the way back: 0 for the task, 1 for its todos, one
	// more for the todos of a todo. The todos of a line are the lines after
	// it that are one deeper, up to the next line that is not deeper than
	// it. A line of the way back of its own, and the todos at the top, are
	// at 0, the todos under one of those one deeper each.
	Depth int
	// Folded says the line is in sight only once the line above it is
	// opened (Ctrl+T, spec/DECISIONS.md item 528): a todo under a todo off
	// the way down, or under a todo at the top, which the list keeps
	// closed until then. More says mem left some of the todos under it
	// out, for the room its trees have, which the list says while it is
	// walked.
	Folded, More bool
}

// LineKind is what a TaskLine is of its list.
type LineKind string

const (
	// LineStep is a line of the tree of the task in hand: the task, a todo
	// of it, or a todo on the way down to the one the session stands in or
	// under that one.
	LineStep LineKind = ""
	// LineUnder is an open todo directly under the todo the session stands
	// in, as a list kept before the task was drawn as a tree has it. No
	// list is made with it now: such a todo is a LineStep one deeper than
	// the line it is under.
	LineUnder LineKind = "under"
	// LineBack is a todo the session goes on with once it closes one it
	// entered from outside it: the way back, nearest first. Name is that
	// todo, and Title its words. A step of the task in hand that the way
	// back leads into is this line, in the step's place; so is the line of
	// that todo in a tree of the way back.
	LineBack LineKind = "back"
	// LineWay is a line of a tree of the way back, but for the way back's
	// own line: the task of a todo the session goes back to, when that task
	// is not the one in hand, drawn as the task in hand is, down to that
	// todo, with no line in progress.
	LineWay LineKind = "way"
	// LineTop is another open todo of the session's at the top: one it
	// made or holds, such as other work the user asked for meanwhile; or,
	// folded, a todo under one of those.
	LineTop LineKind = "top"
)

// LineState is how far the todo of a TaskLine has come, as the session
// that is shown the list sees it.
type LineState int

const (
	// LineOpen is a todo still to be done, and not the one being worked.
	LineOpen LineState = iota
	// LineWorking is the todo being worked: the one the session started,
	// or else the one mem would give it next.
	LineWorking
	// LineDone is a todo closed as done.
	LineDone
	// LineDropped is a todo closed as dropped (spec/DECISIONS.md item 527):
	// a dropped branch shows as its top todo, for nothing under a closed
	// todo is drawn.
	LineDropped
)

// String names the state in a word: "open", "working", "done" or
// "dropped".
func (s LineState) String() string {
	switch s {
	case LineOpen:
		return "open"
	case LineWorking:
		return "working"
	case LineDone:
		return "done"
	case LineDropped:
		return "dropped"
	}
	return "LineState(" + strconv.Itoa(int(s)) + ")"
}

// Closed reports whether the state is a todo's close: done or dropped.
func (s LineState) Closed() bool { return s == LineDone || s == LineDropped }

// TodoSetter is what SessionTodos writes a session's task list with. A
// list that cannot be written is the setter's to tell the person of.
type TodoSetter interface {
	SetTodos(ctx context.Context, sessionID string, todos []TaskLine)
}

// SessionTodos shows the goal a mem call changed as the session's task
// list, the pills under its prompt: mem is the one task list, and a
// session's todos are only ever written from it. Of several goals one call
// changed, the last is shown.
func SessionTodos(sessions TodoSetter) MemGoalsFunc {
	return func(ctx context.Context, sessionID string, goals []gnovm.MemGoal) {
		if sessionID == "" || len(goals) == 0 {
			return
		}
		sessions.SetTodos(ctx, sessionID, MemTodos(goals[len(goals)-1], sessionID))
	}
}

// LineTitle is the words a todo's line reads: its title, or, for a todo
// that has none, the last part of its name, in backticks as a name is
// written. A todo made of a thought has no title, and mem names it by its
// name alone (`fix-flaky/find-cause`); a line of it with no words was a
// box with nothing beside it.
func LineTitle(name, title string) string {
	if title != "" || name == "" {
		return title
	}
	return "`" + name[strings.LastIndex(name, "/")+1:] + "`"
}

// MemLines is list as a session's task list. The task in hand comes first,
// as a tree: the task, its todos one deeper, and under each todo on the way
// down to the one the session stands in, that todo's own todos, so that
// every frame of the session's stack has a line and each stands under the
// one it was entered from (Jae, 7 December 2026, of a session three todos
// deep in its work: "Why don't i see todo frame stack/tree"). A task with
// no todos is one line. Then comes the way back, nearest first. A todo of
// it in another task brings that task's tree, drawn as the task in hand's
// is, down to that todo, whose line reads as the way back, and with no line
// in progress, since the session is in none of them now (Jae, 1 January
// 2027, of other work taken up deep in a tree: "i don't see that previous
// todo tree anymore"; spec/DECISIONS.md item 525). One in a task drawn
// already reads so in the place of the line that holds it, of the lines in
// sight (not those folded under another todo, TaskLine.Folded; the lines
// folded under the one it takes the place of go with it); else it is a
// line of its own. The session's other open todos at the top come last,
// the newest first, each with the todos under it folded.
//
// A line of the tree in hand is in progress when the session stands in its
// todo or under it, or holds it; a todo of the task itself also when the
// session holds none of them and mem would give it next (MemTodos); and the
// task's line when any line under it is.
func MemLines(list gnovm.MemList, sessionID string) []TaskLine {
	var lines []TaskLine
	// trees says where the tree of each task drawn so far begins and ends,
	// the one in hand's first.
	type tree struct{ from, to int }
	trees := map[string]tree{}
	// gone holds the lines folded under one a way back took the place of,
	// which are not the way back's own: they go once every way back is
	// placed, so that the trees' places hold till then.
	gone := map[int]bool{}
	if len(list.Goals) > 0 {
		lines = treeLines(list.Goals[0], list.In, list.Path, sessionID)
		trees[list.Goals[0].Name] = tree{0, len(lines)}
	}
	for _, r := range list.Back {
		title := LineTitle(r.Name, r.Title)
		back := TaskLine{Name: r.Name, Title: title, AtWork: title, State: LineOpen, Kind: LineBack}
		if r.Goal != nil {
			from, found := len(lines), false
			for _, l := range treeLines(*r.Goal, r.Name, r.Path, sessionID) {
				if l.State == LineWorking {
					l.State = LineOpen
				}
				l.Kind = LineWay
				if l.Name == r.Name {
					l.Kind, found = LineBack, true
				}
				lines = append(lines, l)
			}
			if !found {
				lines = append(lines, back)
			}
			trees[r.Goal.Name] = tree{from, len(lines)}
			continue
		}
		task, _, _ := strings.Cut(r.Name, "/")
		at := -1
		if t, ok := trees[task]; ok {
			in := lines[t.from:t.to]
			if len(list.Goals) > 0 && task == list.Goals[0].Name {
				// In the tree in hand, the line of a todo of the task that
				// holds it and is not on the way down to the todo the
				// session stands in. (The task's own line holds everything
				// under it, the todo the session stands in too, and is
				// never the one.)
				at = slices.IndexFunc(in, func(l TaskLine) bool {
					return l.Kind == LineStep && !l.Folded && !l.State.Closed() && holdsTodo(l.Name, r.Name) && !holdsTodo(l.Name, list.In)
				})
			} else {
				// In a tree of the way back, the line of that todo, else the
				// deepest under the task's own that holds it: the tree goes
				// down to another todo of the way back, and this one is no
				// todo of that one (a frame never stands above a todo of its
				// own).
				for i, l := range in {
					if l.Folded {
						continue
					}
					if l.Name == r.Name {
						at = i
						break
					}
					if l.Depth > 0 && !l.State.Closed() && holdsTodo(l.Name, r.Name) && (at < 0 || l.Depth > in[at].Depth) {
						at = i
					}
				}
			}
			if at >= 0 {
				at += t.from
			}
		}
		if at >= 0 {
			back.Depth = lines[at].Depth
			if lines[at].Name == r.Name {
				back.More = lines[at].More
			}
			for i := at + 1; lines[at].Name != r.Name && i < len(lines) && lines[i].Folded && lines[i].Depth > back.Depth; i++ {
				gone[i] = true
			}
			lines[at] = back
		} else {
			lines = append(lines, back)
		}
	}
	if len(gone) > 0 {
		kept := lines[:0]
		for i, l := range lines {
			if !gone[i] {
				kept = append(kept, l)
			}
		}
		lines = kept
	}
	for _, r := range list.Tops {
		title := LineTitle(r.Name, r.Title)
		lines = append(lines, TaskLine{Name: r.Name, Title: title, AtWork: title, State: LineOpen, Kind: LineTop, More: r.More})
		lines = folded(lines, r.Steps, 1, LineTop)
	}
	return lines
}

// holdsTodo reports whether the todo called name is id or stands above it.
func holdsTodo(name, id string) bool {
	return name != "" && (name == id || strings.HasPrefix(id, name+"/"))
}

// treeLines is goal g as a tree of lines, down to the todo in: the task,
// its todos one deeper, and under each todo on the way down to in (path
// holds their own todos), that todo's own todos. Under each other todo
// come its own, as far down as g gives them, folded (TaskLine.Folded). A
// task with no todos is one line (MemTodos).
func treeLines(g gnovm.MemGoal, in string, path []gnovm.MemLevel, sessionID string) []TaskLine {
	lines := MemTodos(g, sessionID)
	if len(g.Steps) == 0 {
		return lines
	}
	levels := make(map[string][]gnovm.MemStep, len(path))
	for _, l := range path {
		levels[l.Name] = l.Steps
	}
	// Each todo as g gives it: with the todos under it, as far down as mem
	// gave them, and whether it left some out.
	deep := map[string]gnovm.MemStep{}
	var index func(steps []gnovm.MemStep)
	index = func(steps []gnovm.MemStep) {
		for _, s := range steps {
			deep[s.Name] = s
			index(s.Steps)
		}
	}
	index(g.Steps)
	// under writes the todos of one todo on the way down, and under the one
	// of them that is on the way too, its own.
	var under func(out []TaskLine, steps []gnovm.MemStep, depth int) []TaskLine
	under = func(out []TaskLine, steps []gnovm.MemStep, depth int) []TaskLine {
		for _, s := range steps {
			state, on := LineOpen, in != "" && holdsTodo(s.Name, in)
			switch {
			case s.Status == "done":
				state = LineDone
			case s.Status == "dropped":
				state = LineDropped
			case s.Status != "":
				continue
			case on || s.Doing == sessionID:
				state = LineWorking
			}
			title := LineTitle(s.Name, s.Title)
			line := TaskLine{Name: s.Name, Title: title, AtWork: title, State: state, Depth: depth}
			if on {
				out = under(append(out, line), levels[s.Name], depth+1)
			} else {
				line.More = deep[s.Name].More
				out = folded(append(out, line), deep[s.Name].Steps, depth+1, LineStep)
			}
		}
		return out
	}
	task := TaskLine{Name: g.Name, Title: LineTitle(g.Name, g.Title), State: LineOpen}
	switch g.Status {
	case "done":
		task.State = LineDone
	case "dropped":
		task.State = LineDropped
	}
	task.AtWork = task.Title
	tree := []TaskLine{task}
	for _, l := range lines {
		l.Depth = 1
		on := in != "" && holdsTodo(l.Name, in)
		if on && l.State == LineOpen {
			l.State = LineWorking
		}
		if on {
			tree = under(append(tree, l), levels[l.Name], 2)
		} else {
			l.More = deep[l.Name].More
			tree = folded(append(tree, l), deep[l.Name].Steps, 2, LineStep)
		}
	}
	for _, l := range tree[1:] {
		if l.State == LineWorking && tree[0].State == LineOpen {
			tree[0].State = LineWorking
		}
	}
	if in == g.Name && tree[0].State == LineOpen {
		tree[0].State = LineWorking
	}
	return tree
}

// folded writes steps, the todos under a todo off the way down or at the
// top, at depth, of kind, and under each its own, as far down as mem gave
// them: lines the list keeps out of sight until the line above is opened
// (TaskLine.Folded). Forgotten ones are left out.
func folded(out []TaskLine, steps []gnovm.MemStep, depth int, kind LineKind) []TaskLine {
	for _, s := range steps {
		state := LineOpen
		switch s.Status {
		case "":
		case "done":
			state = LineDone
		case "dropped":
			state = LineDropped
		default:
			continue
		}
		title := LineTitle(s.Name, s.Title)
		out = append(out, TaskLine{Name: s.Name, Title: title, AtWork: title, State: state, Kind: kind, Depth: depth, Folded: true, More: s.More})
		out = folded(out, s.Steps, depth+1, kind)
	}
	return out
}

// MemTodos is goal g as a session's todos: its steps, the one this session
// started, or else the one its next is in, in progress; the other open ones
// pending; the done ones completed, the dropped ones dropped. Steps forgotten
// are left out. A goal with no steps is one todo. A todo with no title reads by its
// name (LineTitle).
func MemTodos(g gnovm.MemGoal, sessionID string) []TaskLine {
	if len(g.Steps) == 0 {
		state := LineWorking
		switch g.Status {
		case "done":
			state = LineDone
		case "dropped":
			state = LineDropped
		}
		title := LineTitle(g.Name, g.Title)
		return []TaskLine{{Name: g.Name, Title: title, AtWork: title, State: state}}
	}
	started := false
	for _, s := range g.Steps {
		started = started || s.Status == "" && s.Doing == sessionID
	}
	var todos []TaskLine
	for _, s := range g.Steps {
		state := LineOpen
		switch {
		case s.Status == "done":
			state = LineDone
		case s.Status == "dropped":
			state = LineDropped
		case s.Status != "":
			continue
		case started && s.Doing == sessionID,
			!started && (g.Next == s.Name || strings.HasPrefix(g.Next, s.Name+"/")):
			state = LineWorking
		}
		title := LineTitle(s.Name, s.Title)
		todos = append(todos, TaskLine{Name: s.Name, Title: title, AtWork: title, State: state})
	}
	return todos
}
