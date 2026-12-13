// Copyright (C) 2026 Jae Kwon
//
// This file is part of gnosh's GnoVM machine subsystem. It is licensed under
// the GNO Network General Public License, version 6, as published by
// NewTendermint, LLC or its successor, or any later version of that License
// that the Licensor accepts as the proxy under its section 14, by a statement
// published in the canonical copy of internal/gnovm/LICENSE.md; together with
// the Additional Terms (Strong Attribution) in that file.

package gnovm

import (
	"regexp"
	"strconv"
	"strings"
)

// A woken turn's fence (spec/DECISIONS.md item 436). A turn the person did
// not start, one that a Monitor's lines, a background command's end, a
// sub-agent's end or a scheduled task woke, is kept to the work whose turn
// set that trigger: the todo the session stood in then, and the person's
// messages that turn served. On ai2, 12 December 2026, a Monitor that
// watched an inbox woke a turn; the model popped the inbox work, popped the
// todo above it, which was other work, and went on, by the hint that
// followed, to a todo of a plan two days old, which it did from an old copy
// of the code and deployed, taking out what an order of Jae's had put live
// three hours before. Nothing held a woken turn to anything: the hint said
// "if what you were asked goes on to it", and no one had asked.
//
// mem holds the fence, since every move from one piece of work to another
// is a call to it: an input of the agent's that would enter, close, reopen,
// hold, move, forget or redact a todo outside the fence keeps nothing, and
// the turn ends there (FenceError). It may still add todos and thoughts
// anywhere, which files work for later and starts none, and read all of
// mem. A call that closes the last open todo of the fence ends the turn as
// well: what it was woken for is done, and no hint sends it on.

// fenceRefusal is why an input of the agent's that pushed and popped frames
// and made ops reaches outside fence; "" when it does not, or when there is
// no fence.
func fenceRefusal(f *Fence, frames []MemFrame, ops []memOp) string {
	if f == nil {
		return ""
	}
	for _, fr := range frames {
		if (fr.Kind == "push" || fr.Kind == "pop") && !f.Holds(fr.Id) {
			return fenceText(f, fr.Id)
		}
	}
	for _, op := range ops {
		if id := opReach(op); id != "" && !f.Holds(id) {
			return fenceText(f, id)
		}
		if op.Kind == "move" && op.New != "" && !f.Holds(op.New) {
			return fenceText(f, op.New)
		}
	}
	return ""
}

// opReach is the todo op changes as a move from one piece of work to
// another would: its status, result, holder, wait and the rest, a move, a
// forget or a redaction of it. "" for what files work or knowledge and
// starts none: an add, a thought (and a thought made a step), a fact, a
// rule.
func opReach(op memOp) string {
	switch op.Kind {
	case "set":
		if op.Field == "frame" {
			return ""
		}
		return op.Name
	case "move":
		return op.Name
	case "forget":
		if op.Field == "" {
			return op.Name
		}
	case "redact":
		if op.Field == "item" {
			return op.Name
		}
	}
	return ""
}

// fenceText is the refusal of an input that reached todo id, outside f.
func fenceText(f *Fence, id string) string {
	return "not this turn's work: " + fenceWhy(f) + ", and `" + id + "` is outside it. Nothing of this call was kept, and the turn ends here: that work waits for the person's next message, or for the session's own work while they are away."
}

// fenceWhy says what woke the turn and for what.
func fenceWhy(f *Fence) string {
	why := firstNonBlank(f.Why, "something the session ran beside its work")
	if len(f.Roots) == 0 {
		return "this turn was woken by " + why + ", which was set before gnosh kept what work it was set for, so it may change no todo"
	}
	return "this turn was woken by " + why + ", set for " + quotedNames(f.Roots) + ", and may change only that"
}

// quotedNames names todos in a line: `a`, `b` and `c`.
func quotedNames(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = "`" + n + "`"
	}
	switch len(q) {
	case 0:
		return ""
	case 1:
		return q[0]
	}
	return strings.Join(q[:len(q)-1], ", ") + " and " + q[len(q)-1]
}

// firstNonBlank is the first of ss that holds more than blanks, or "".
func firstNonBlank(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// fenceClosed reports whether ops, an input of the agent's kept in a woken
// turn, closed a root of fence f and left none of them open: what the turn
// was woken for is done. A root mem does not have, or forgot, counts as
// closed.
func fenceClosed(r *memRealm, caller string, f *Fence, ops []memOp) bool {
	if len(f.Roots) == 0 {
		return false
	}
	closed := false
	for _, op := range ops {
		if !f.isRoot(op.Name) {
			continue
		}
		closed = closed || op.Kind == "set" && op.Field == "status" && op.New != "" || op.Kind == "forget" && op.Field == ""
	}
	if !closed {
		return false
	}
	args := make([]string, len(f.Roots))
	for i, n := range f.Roots {
		args[i] = strconv.Quote(n)
	}
	call, err := r.call("print(mem.JSON("+strings.Join(args, ", ")+"))", memContext{caller: caller})
	if err != nil {
		return false
	}
	goals, err := lastGoalsJSON(call.Output, len(f.Roots))
	if err != nil {
		return false
	}
	for _, g := range goals {
		if g.Status == "" {
			return false
		}
	}
	return true
}

// isRoot reports whether id is one of the fence's roots.
func (f *Fence) isRoot(id string) bool {
	for _, r := range f.Roots {
		if r == id {
			return true
		}
	}
	return false
}

// fenceDoneLine ends the receipt of the call that closed the last open
// todo of f.
func fenceDoneLine(f *Fence) string {
	return "That closes " + quotedNames(f.Roots) + ", the work this turn was woken for (" + firstNonBlank(f.Why, "something the session ran beside its work") + "): the turn ends here. What else is open waits for the person's next message, or for the session's own work while they are away."
}

// hintNames are the todos a hint after a pop names, between backquotes.
var hintNames = regexp.MustCompile("`([^`]+)`")

// fencedHint is the hint after a pop in a woken turn: as mem gave it while
// every todo it names is inside fence f, and otherwise a line that stops
// the turn there, for the hint would send it on to other work. With no
// fence, the hint as it was.
func fencedHint(f *Fence, hint string) string {
	if f == nil {
		return hint
	}
	for _, m := range hintNames.FindAllStringSubmatch(hint, -1) {
		if !f.Holds(m[1]) {
			return "Stop here, and say in a line what is done: what comes next is other work, and " + fenceWhy(f) + "."
		}
	}
	return hint
}

// MemProbe is a probe a call kept on a todo (mem.Probe, spec/DECISIONS.md
// item 437): a shell command that exits 0 once what the todo promised
// holds, which gnosh runs itself.
type MemProbe struct {
	// Todo is the todo, Name the thought that keeps the probe.
	Todo string `json:"todo"`
	Name string `json:"name"`
	// Command is what runs.
	Command string `json:"command"`
}

// probeMark begins the text of a thought that is a probe (gnomem's
// probeMark).
const probeMark = "$ "

// probesOf are the probes ops keep: a thought, named probe or probe-N by
// mem.Probe, whose text begins with probeMark.
func probesOf(ops []memOp) []MemProbe {
	var out []MemProbe
	for _, op := range ops {
		if op.Kind != "note" || !strings.HasPrefix(op.New, probeMark) {
			continue
		}
		todo, name, ok := strings.Cut(op.Name, "#")
		if n, numbered := strings.CutPrefix(name, "probe-"); !ok || name != "probe" && (!numbered || n == "" || strings.Trim(n, "0123456789") != "") {
			continue
		}
		out = append(out, MemProbe{Todo: todo, Name: name, Command: strings.TrimPrefix(op.New, probeMark)})
	}
	return out
}
