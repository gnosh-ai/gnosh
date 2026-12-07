// Copyright (C) 2026 Jae Kwon
//
// This file is part of gnosh's GnoVM machine subsystem. It is licensed under
// the GNO Network General Public License, version 6, as published by
// NewTendermint, LLC or its successor, or any later version of that License
// that the Licensor accepts as the proxy under its section 14, by a statement
// published in the canonical copy of internal/gnovm/LICENSE.md; together with
// the Additional Terms (Strong Attribution) in that file.

package gnomem

import (
	"strconv"
	"strings"
)

// Moving a todo. Where a todo is filed is part of its id, so a move gives
// it, and every todo under it, a new id (the Op "move", apply.gno). Nothing
// else of them changes, and whoever is in one stays in it: gnosh is told,
// and a session's stack follows. The ids they had still reach them
// (Mem.moved, now), so a name read before the move may be written after
// it.

// Top moves the todo to the top, with the todos under it: for work filed
// under a todo it is no part of, as other work the user asked for meanwhile
// is when it was made with mem.Todo(…) from inside another todo. Its name is
// its last part then (`fix-flaky/rename-port-flag` becomes
// `rename-port-flag`), the todos under it follow, and the names they had
// still reach them. Nothing else changes: results, thoughts and holds stay,
// and you stay in it if you are in it. The todo it was under no longer waits
// for it; when a session is in the moved todo, mem keeps the todo it was
// entered from as where that session goes on (Show says "then back to").
// It returns the todo: mem.Frame("fix-flaky/rename-port-flag").Top().
func (f *Frame) Top() *Frame {
	f.todo("to move")
	return f.m.frame(f.m.top(f.Id))
}

// top moves item id to the top and returns the id it has then.
func (m *Mem) top(id string) string {
	it := m.item(id)
	from := parentOf(id)
	if from == "" {
		println(ref(id, it.Title) + " is at the top already")
		return id
	}
	name := stepName(id)
	if !validName(name) {
		// A step's name may be digits alone, as the steps of an old mem are;
		// a todo's at the top has a letter.
		name = "todo-" + name
	}
	// A name it had at the top before is its own, and it takes it again;
	// any other name ever given at the top is not given twice.
	name = m.freeName(name, func(n string) bool {
		return m.freeTop(n) || m.get(n) == nil && m.moved.Get(n) != nil && m.now(n) == id
	})
	// Where this session stands, before the ids change: the frame under
	// the moved one on its stack is the one it entered it from.
	me := caller()
	stack := frames()
	on, below := false, ""
	for i, f := range stack {
		if f == id {
			on = true
			if i > 0 {
				below = stack[i-1]
			}
		}
	}
	under := 0
	m.eachBelow(id, false, func(string, *Todo) { under++ })
	m.do(Op{Kind: "move", Name: id, New: name, Old: strconv.Itoa(m.place(id))})
	moved(id, name)
	it = m.get(name)
	msg := "moved " + ref(name, it.Title) + " to the top"
	if under > 0 {
		msg += ", with the " + plural(under, "todo") + " under it"
	}
	msg += ": it was `" + id + "`, a name that still reaches it. `" + from + "` no longer waits for it."
	// Whoever is in it got there from the frame under it on their stack,
	// which for another session is the todo it was filed under: that is
	// where its session goes on once it is closed (Resume), as after a todo
	// entered from outside.
	back := ""
	switch {
	case it.Status != "" || it.Resume != "":
	case on:
		back = below
	case it.Doing != "" && it.Doing != me || it.Via != "" && it.Via != me:
		back = from
	}
	if b := m.get(back); back != "" && b != nil && b.Status == "" {
		m.do(Op{Kind: "set", Name: name, Field: "resume", New: back})
		if on {
			msg += " " + ref(back, b.Title) + " stays open, and held by you: mem keeps it as where you go on once `" + name + "` is closed."
		} else {
			msg += " Whoever is in it goes on in " + ref(back, b.Title) + " once it is closed."
		}
	}
	if p := top(frames()); p == name || strings.HasPrefix(p, name+"/") {
		msg += " You are in `" + p + "`, as before."
	}
	println(msg)
	return name
}

// place is where step id stands among the steps of the item it is under,
// from 0.
func (m *Mem) place(id string) int {
	p := m.get(parentOf(id))
	name := stepName(id)
	for i, s := range p.Steps {
		if s == name {
			return i
		}
	}
	return len(p.Steps)
}

// now is the id the item that had id has now: id itself while an item has
// it, or when nothing that had it was moved; else the id its item was moved
// to, through every move since. A name under a moved item's old id is the
// name under its new one. A name that reaches nothing comes back as far as
// the moves take it.
func (m *Mem) now(id string) string {
	if m.moved.Size() == 0 {
		return id
	}
	for n := 0; n < 64 && m.get(id) == nil; n++ {
		at := id
		for at != "" && (m.moved.Get(at) == nil || m.get(at) != nil) {
			at = parentOf(at)
		}
		if at == "" {
			break
		}
		id = m.moved.Get(at).(string) + id[len(at):]
	}
	return id
}

// Now is the name each of names goes by now, one a line: a todo that was
// moved since a session read its name is reached by the name it has now.
// gnosh asks it for a session's stack before the session's call runs. Only
// gnosh calls it.
func (m *Mem) Now(names ...string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = m.now(n)
	}
	return strings.Join(out, "\n")
}

// Named is the todos whose last name is name, or whose whole name it is,
// one a line, twenty at most: the person's /mem top takes the last part of
// a name where one todo has it, since the names of todos filed one under
// another are long. Only gnosh calls it.
func (m *Mem) Named(name string) string {
	var out []string
	m.items.Iterate("", "", func(id string, v any) bool {
		if v.(*Todo).Status != "forgotten" && (id == name || strings.HasSuffix(id, "/"+name)) {
			out = append(out, id)
		}
		return len(out) == 20
	})
	return strings.Join(out, "\n")
}
