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
}

// LineKind is what a TaskLine is of its list.
type LineKind string

const (
	// LineStep is a step of the task in hand, or the task itself when it
	// has no steps.
	LineStep LineKind = ""
	// LineUnder is an open todo directly under the todo the session stands
	// in, which is not a step of the task: what was filed under the work
	// in hand.
	LineUnder LineKind = "under"
	// LineBack is a todo the session goes on with once it closes one it
	// entered from outside it: the way back, nearest first. Name is that
	// todo, and Title its words. A step of the task in hand that the way
	// back leads into is this line, in the step's place.
	LineBack LineKind = "back"
	// LineTop is another open todo of the session's at the top: one it
	// made or holds, such as other work the user asked for meanwhile.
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
)

// String names the state in a word: "open", "working" or "done".
func (s LineState) String() string {
	switch s {
	case LineOpen:
		return "open"
	case LineWorking:
		return "working"
	case LineDone:
		return "done"
	}
	return "LineState(" + strconv.Itoa(int(s)) + ")"
}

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
// as MemTodos gives it. The open todos under the todo the session stands in
// follow the line that holds that todo. Then comes the way back, nearest
// first, each todo a line of its own unless a step of the task holds it:
// that step's line then reads as the way back, and is no longer in
// progress, since the session is not in it now. The session's other open
// todos at the top come last, the newest first.
func MemLines(list gnovm.MemList, sessionID string) []TaskLine {
	var lines []TaskLine
	if len(list.Goals) > 0 {
		lines = MemTodos(list.Goals[0], sessionID)
	}
	holds := func(l TaskLine, id string) bool {
		return l.Name != "" && (l.Name == id || strings.HasPrefix(id, l.Name+"/"))
	}
	// The line that holds the todo the session stands in: the one in
	// progress when several do (a session may hold steps it is not in).
	at := -1
	for i, l := range lines {
		if list.In != "" && holds(l, list.In) && (at < 0 || l.State == LineWorking && lines[at].State != LineWorking) {
			at = i
		}
	}
	if len(list.Under) > 0 {
		under := make([]TaskLine, 0, len(list.Under))
		for _, r := range list.Under {
			title := LineTitle(r.Name, r.Title)
			under = append(under, TaskLine{Name: r.Name, Title: title, AtWork: title, State: LineOpen, Kind: LineUnder})
		}
		after := len(lines)
		if at >= 0 {
			after = at + 1
		}
		lines = slices.Insert(lines, after, under...)
	}
	for _, r := range list.Back {
		title := LineTitle(r.Name, r.Title)
		back := TaskLine{Name: r.Name, Title: title, AtWork: title, State: LineOpen, Kind: LineBack}
		step := slices.IndexFunc(lines, func(l TaskLine) bool {
			return l.Kind == LineStep && l.State != LineDone && holds(l, r.Name) && !holds(l, list.In)
		})
		if step >= 0 {
			lines[step] = back
		} else {
			lines = append(lines, back)
		}
	}
	for _, r := range list.Tops {
		title := LineTitle(r.Name, r.Title)
		lines = append(lines, TaskLine{Name: r.Name, Title: title, AtWork: title, State: LineOpen, Kind: LineTop})
	}
	return lines
}

// MemTodos is goal g as a session's todos: its steps, the one this session
// started, or else the one its next is in, in progress; the other open ones
// pending; the done ones completed. Steps dropped or forgotten are left
// out. A goal with no steps is one todo. A todo with no title reads by its
// name (LineTitle).
func MemTodos(g gnovm.MemGoal, sessionID string) []TaskLine {
	if len(g.Steps) == 0 {
		state := LineWorking
		if g.Status == "done" {
			state = LineDone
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
