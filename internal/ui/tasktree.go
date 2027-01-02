package ui

import (
	"strings"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/term"
)

// The task list as a tree the person walks (spec/DECISIONS.md item 528).
// Ctrl+T focuses it: ↑ ↓ move the cursor over the lines in sight, Home and
// End go to the first and the last, Space or Enter opens or closes the
// branch under the cursor, → opens it or steps into it, ← closes it or
// steps out to the line it is under, and Esc leaves. Any other key leaves
// and does what it does, so a turn is stopped, and a prompt typed, as
// ever. A branch comes open as the list draws it (the way down to the todo
// the session stands in) and closed otherwise, folded lines closed; what
// the person opens or closes stays so, by name, each time the list is
// walked while the session runs, but for the way to the line in hand,
// which each walk opens. Folded to its rows, the list is drawn as it came.

// taskKey is what a line of the list is known by, for the branches the
// person opened or closed: the todo's name, else its words.
func taskKey(t app.Task) string {
	if t.Name != "" {
		return t.Name
	}
	return t.Content
}

// hasKids reports whether row i of the list has lines under it: the line
// after it is one deeper.
func (s *session) hasKids(i int) bool {
	return i+1 < len(s.taskRows) && s.taskRows[i+1].Depth == s.taskRows[i].Depth+1
}

// isOpen reports whether row i, one with lines under it, is open: while
// the list is walked, as the person left it; else as it came, open when
// the line after it is not folded.
func (s *session) isOpen(i int) bool {
	if open, ok := s.branches[taskKey(s.taskRows[i])]; ok && s.treeFocus {
		return open
	}
	return !s.taskRows[i+1].Folded
}

// inSight sets the lines of the list in sight (tasks), each with its row
// (rowAt): those whose branch is open all the way up.
func (s *session) inSight() {
	s.tasks, s.rowAt = s.tasks[:0:0], s.rowAt[:0:0]
	shut := -1 // the depth of a closed line above, while the lines are under it
	for i, t := range s.taskRows {
		if shut >= 0 && t.Depth > shut {
			continue
		}
		shut = -1
		s.tasks = append(s.tasks, t)
		s.rowAt = append(s.rowAt, i)
		if s.hasKids(i) && !s.isOpen(i) {
			shut = t.Depth
		}
	}
}

// focusTree gives the list the keys, unfolded, with the cursor on the line
// in hand and the way to it open, and lets a Ctrl+X go that waited for its
// second key: the keys it would take are the list's now.
func (s *session) focusTree() {
	row := s.rowAt[s.taskInHand()]
	for r, depth := row-1, s.taskRows[row].Depth; r >= 0 && depth > 0; r-- {
		if d := s.taskRows[r].Depth; d < depth {
			if open, ok := s.branches[taskKey(s.taskRows[r])]; ok && !open {
				delete(s.branches, taskKey(s.taskRows[r]))
			}
			depth = d
		}
	}
	s.treeFocus, s.allTasks, s.chord = true, true, false
	s.inSight()
	s.treeAt = taskKey(s.taskRows[row])
}

// treeKeys names the keys of the list walked as a tree.
const treeKeys = "↑↓ move · → opens · ← closes · Space opens or closes · Esc leaves"

// leaveTree gives the keys back to the prompt box, the list folded as it
// came; its branches wait as the person left them for the next walk.
func (s *session) leaveTree() {
	s.treeFocus, s.allTasks = false, false
	s.inSight()
}

// treeCursor is the line in sight the cursor is on: the one it was put on,
// or, when that went out of sight, the nearest line above it that it is
// under and that is in sight.
func (s *session) treeCursor() int {
	at := -1
	for i, t := range s.taskRows {
		if taskKey(t) == s.treeAt {
			at = i
			break
		}
	}
	for i := len(s.rowAt) - 1; i >= 0; i-- {
		if s.rowAt[i] == at {
			return i
		}
	}
	for r := at - 1; at >= 0 && r >= 0; r-- {
		if s.taskRows[r].Depth < s.taskRows[at].Depth {
			at = r
			for i, ri := range s.rowAt {
				if ri == at {
					s.treeAt = taskKey(s.taskRows[at])
					return i
				}
			}
		}
	}
	return min(s.taskInHand(), len(s.tasks)-1)
}

// treeKey takes a key while the list has the cursor, and reports whether
// it did: a key it has no use for leaves the tree and is not taken.
func (s *session) treeKey(k term.Key) bool {
	if k.Mod&term.ModAlt != 0 && (k.Code == term.KeyRune || k.Code == term.KeyEscape) {
		// Esc with a key typed straight after it comes as that key with
		// Alt, as in find: the Esc, which leaves, and then the key.
		s.leaveTree()
		if k.Code == term.KeyRune {
			s.passKey(withoutAlt(k))
		}
		return true
	}
	i := s.treeCursor()
	row := s.rowAt[i]
	kids := s.hasKids(row)
	toggle := func() {
		if s.branches == nil {
			s.branches = map[string]bool{}
		}
		s.branches[taskKey(s.taskRows[row])] = !s.isOpen(row)
		s.inSight()
	}
	switch {
	case k.IsKey(term.KeyUp, 0):
		i--
	case k.IsKey(term.KeyDown, 0):
		i++
	case k.IsKey(term.KeyHome, 0):
		i = 0
	case k.IsKey(term.KeyEnd, 0):
		i = len(s.tasks) - 1
	case k.Is(' ', 0), k.IsKey(term.KeyEnter, 0):
		if kids {
			toggle()
		}
	case k.IsKey(term.KeyRight, 0):
		switch {
		case kids && !s.isOpen(row):
			toggle()
		case kids:
			i++
		}
	case k.IsKey(term.KeyLeft, 0):
		if kids && s.isOpen(row) {
			toggle()
			break
		}
		for j := i - 1; j >= 0; j-- {
			if s.tasks[j].Depth < s.tasks[i].Depth {
				i = j
				break
			}
		}
	case k.IsKey(term.KeyEscape, 0):
		s.leaveTree()
		return true
	default:
		s.leaveTree()
		return false
	}
	i = max(0, min(i, len(s.tasks)-1))
	s.treeAt = taskKey(s.tasks[i])
	return true
}

// treeLines draws the list while it has the cursor: the lines in sight
// around the cursor, each branch with its mark, open or closed, the
// cursor's line picked out and pointed at, as a menu's is, a line whose
// todos mem left out for room saying where they are, then a row that
// names the keys, as the find bar does, on rows of two or more.
func (s *session) treeLines(width, rows int) []string {
	th := &s.th
	at := s.treeCursor()
	room := max(rows-1, 1)
	from := max(0, min(at-room/2, len(s.tasks)-room))
	out := make([]string, 0, room+1)
	pad := strings.Repeat(" ", s.m.Width(th.Menu.Pointer)+1)
	for i := from; i < min(from+room, len(s.tasks)); i++ {
		t, branch := s.tasks[i], " "
		if r := s.rowAt[i]; s.hasKids(r) {
			branch = th.TreeShut
			if s.isOpen(r) {
				branch = th.TreeOpen
			}
		}
		mark, words := th.TaskTodo, t.Content
		switch t.Status {
		case app.TaskCompleted:
			mark = th.TaskDone
		case app.TaskDropped:
			mark = th.TaskDropped
		case app.TaskInProgress:
			mark, words = th.TaskNow, firstNonEmpty(t.ActiveForm, t.Content)
		}
		row := branch + " " + mark + " " + oneLine(words)
		if t.More {
			row += th.Sep + "more under it: /mem show " + t.Name
		}
		lead := pad
		if i == at {
			lead, row = th.Menu.PointerStyle.Render(th.Menu.Pointer)+" ", th.Menu.Selected.Render(row)
		} else {
			row = th.Quiet.Render(row)
		}
		out = append(out, fit(s.m, "  "+strings.Repeat("  ", min(max(t.Depth, 0), maxTaskDepth))+lead+row, width))
	}
	if len(out) < rows {
		out = append(out, fit(s.m, "  "+th.Quiet.Render(treeKeys), width))
	}
	return out
}
