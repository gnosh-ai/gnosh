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

// maxJSONGoals is how many open goals JSON() lists, in the order made: more than
// the <mem> block shows, and few enough to compute after every change; and
// maxJSONDays and maxJSONAsks how many items waiting for a day, and
// questions for the user (counts.for_user counts them all).
const (
	maxJSONGoals = 20
	maxJSONDays  = 50
	maxJSONAsks  = 50
	maxJSONWords = 50
	maxJSONSteps = 100
	// maxJSONTops is how many of a session's other todos at the top
	// Tasks lists.
	maxJSONTops = 20
	// maxJSONTree is how many todos a tree of Tasks gives under the todos
	// it starts from, every level together (treeOf).
	maxJSONTree = 500
)

// JSON returns, for gnosh and hooks, the goals with names, or with no names:
// the counts, the rules, the open items waiting for a day (soonest first,
// with the day, so a reader can tell what is due on any day), those
// waiting for words (by name, with the words), the questions for the user, the newest 20 open goals and the newest facts. A goal comes
// with its status, result, wait, for and doing, who made it and when it
// changed, how many of its steps are open and done, its next for caller()
// and that item's title, and, when its next is "", what holds back the open
// items Next passed over: "day", "user", "words" or "session", each with its
// title, the wait on it or above it, and who started it. A goal asked for by
// name also comes with the questions for the user open under it, and its
// steps, at most 100.
func (m *Mem) JSON(names ...string) string {
	var j jsonWriter
	j.open("{")
	if len(names) > 0 {
		j.key("goals")
		j.open("[")
		for _, n := range names {
			m.goalJSON(&j, m.now(n), true, nil)
		}
		j.close("]")
		j.close("}")
		return j.String()
	}
	c := m.counts
	j.key("counts")
	j.open("{")
	for _, kv := range []struct {
		k string
		v int
	}{{"open", c.Open}, {"done", c.Done}, {"dropped", c.Dropped}, {"forgotten", c.Forgotten}, {"waits", c.Waits}, {"for_user", c.ForUser}, {"facts", m.facts.Size()}, {"rules", m.rules.Size()}} {
		j.key(kv.k)
		j.num(int64(kv.v))
	}
	j.close("}")
	j.key("rules")
	j.open("[")
	m.rules.Iterate("", "", func(n string, v any) bool {
		r := v.(*Rule)
		j.open("{")
		j.field("name", n)
		j.field("text", r.Text)
		j.field("by", r.By)
		j.key("changed")
		j.num(r.Changed)
		j.close("}")
		return false
	})
	j.close("]")
	j.key("days")
	j.open("[")
	i := 0
	m.days.Iterate("", "", func(_ string, v any) bool {
		n := v.(string)
		j.open("{")
		j.field("name", n)
		j.field("title", m.get(n).Title)
		j.field("wait", m.get(n).Wait)
		j.close("}")
		i++
		return i == maxJSONDays
	})
	j.close("]")
	j.key("words")
	j.open("[")
	i = 0
	m.words.Iterate("", "", func(n string, _ any) bool {
		j.open("{")
		j.field("name", n)
		j.field("title", m.get(n).Title)
		j.field("wait", m.get(n).Wait)
		j.close("}")
		i++
		return i == maxJSONWords
	})
	j.close("]")
	j.key("asks")
	j.open("[")
	i = 0
	m.asks.Iterate("", "", func(n string, _ any) bool {
		j.open("{")
		j.field("name", n)
		j.field("title", m.get(n).Title)
		j.close("}")
		i++
		return i == maxJSONAsks
	})
	j.close("]")
	j.key("goals")
	j.open("[")
	i = 0
	m.eachTask(func(task string, _ *Todo) bool {
		m.goalJSON(&j, task, false, nil)
		i++
		return i == maxJSONGoals
	})
	j.close("]")
	j.key("facts")
	j.open("[")
	i = 0
	m.recent.ReverseIterate("", "", func(_ string, v any) bool {
		n := v.(string)
		f := m.getFact(n)
		j.open("{")
		j.field("name", n)
		j.field("text", f.Text)
		j.key("changed")
		j.num(f.Changed)
		j.close("}")
		i++
		return i == maxShowFacts
	})
	j.close("]")
	j.close("}")
	return j.String()
}

// Tasks returns, for gnosh, the task list of the session that calls it, as
// gnosh shows it above the prompt: the work in hand, and what else the
// session has open, wherever it filed it.
//
//   - goals: the task in hand with its steps, as JSON(name) gives it, and
//     each step with its own in turn (steps), as far as treeOf gives them,
//     "more" on one some of whose own it leaves out: the top-level todo
//     the session stands in, or, standing in none, task (gnosh names the
//     last one a call of the session changed); none when there is neither.
//   - in: the todo the session stands in; "" at the root.
//   - path: the way down from the task in hand to the todo the session
//     stands in, when that one is under the task: every todo on it, from
//     the task's own step to the one the session stands in, each with its
//     direct todos as goals gives the task's, "more" on one some of whose
//     own goals leaves out. gnosh draws the task as a tree with them: the
//     todos of each under its line.
//   - back: the way back, nearest first: for each todo on the session's
//     stack that it entered from outside it (Resume), the todo it goes on
//     with once that one is closed, while that one is open. One whose task
//     is neither the task in hand nor that of a nearer one also has that
//     task's tree down to it, as goals and path give the task in hand's:
//     goal and path (spec/DECISIONS.md item 525: the tree the session will
//     go back to stays in sight while it works on what it took up).
//   - tops: the session's other open todos at the top, the newest first,
//     each with its steps in turn as treeOf gives them, all together:
//     those it made or holds, which are neither the task in hand nor on its
//     stack. Other work the user asked it for is one of these, or in hand,
//     and what was asked last is the first of them: of more than gnosh has
//     rows for, the newest are the ones in sight.
//
// A todo is listed once: back and tops name nothing that goals or path, or
// a tree of the way back, shows as a step, but for a step the way back
// leads to, which gnosh then reads as that.
func (m *Mem) Tasks(task ...string) string {
	session := caller()
	stack := frames()
	in, t := "", ""
	if n := len(stack); n > 0 {
		in = stack[n-1]
		t = goalOf(in)
	} else if len(task) > 0 {
		t = task[0]
	}
	var j jsonWriter
	j.open("{")
	j.key("goals")
	j.open("[")
	var pick *treePick
	if t != "" && m.get(t) != nil {
		pick = m.taskPick(t)
		m.goalJSON(&j, t, true, pick)
	}
	j.close("]")
	j.field("in", in)
	j.key("path")
	m.pathJSON(&j, t, in, pick)
	j.key("back")
	j.open("[")
	on := map[string]bool{}
	if t != "" {
		on[t] = true
	}
	drawn := map[string]bool{t: true}
	for i := len(stack) - 1; i >= 0; i-- {
		on[goalOf(stack[i])] = true
		it := m.get(stack[i])
		if it == nil {
			continue
		}
		back := m.resumes(it)
		if back == "" {
			continue
		}
		j.open("{")
		j.field("name", back)
		j.field("title", m.get(back).Title)
		if g := goalOf(back); !drawn[g] && m.get(g) != nil {
			drawn[g] = true
			gp := m.taskPick(g)
			j.key("goal")
			m.goalJSON(&j, g, true, gp)
			j.key("path")
			m.pathJSON(&j, g, back, gp)
		}
		j.close("}")
	}
	j.close("]")
	var tops []string
	m.order.ReverseIterate("", "", func(_ string, v any) bool {
		name := v.(string)
		it := m.get(name)
		if on[name] || it.Status != "" || it.By != session && it.Doing != session {
			return false
		}
		tops = append(tops, name)
		return len(tops) == maxJSONTops
	})
	// Each with the todos under it, which the list opens on the person's
	// word (spec/DECISIONS.md item 528).
	topPick := m.treeOf(tops)
	j.key("tops")
	j.open("[")
	for _, name := range tops {
		j.open("{")
		j.field("name", name)
		j.field("title", m.get(name).Title)
		m.underJSON(&j, name, topPick)
		j.close("}")
	}
	j.close("]")
	j.close("}")
	return j.String()
}

// goalJSON writes goal name's summary, and, withSteps, its steps: each
// with its name, title and status, whether it is for the user, and who
// started it; with pick, each with its own steps in turn, as far as pick
// gives them (stepsJSON).
func (m *Mem) goalJSON(j *jsonWriter, name string, withSteps bool, pick *treePick) {
	g := m.get(name)
	if g == nil {
		j.open("{")
		j.field("name", name)
		j.field("status", "missing")
		j.close("}")
		return
	}
	session := caller()
	j.open("{")
	for _, kv := range [][2]string{{"name", name}, {"title", g.Title}, {"status", g.Status}, {"result", g.Result}, {"wait", g.Wait}, {"for", g.For}, {"doing", m.doer(name, g)}, {"by", g.By}} {
		j.field(kv[0], kv[1])
	}
	j.key("changed")
	j.num(g.Changed)
	j.key("steps_open")
	j.num(int64(g.OpenSteps))
	j.key("steps_done")
	j.num(int64(g.DoneSteps))
	if g.Parallel {
		j.key("parallel")
		j.boolean(true)
	}
	next, nextTitle := "", ""
	if g.Status != "forgotten" {
		next = m.nextFor(name, g, session)
	}
	if next != "" {
		nextTitle = m.get(next).Title
	}
	j.field("next", next)
	j.field("next_title", nextTitle)
	if withSteps {
		// The questions for the user open anywhere under the goal: one under
		// a step holds back what comes after it, and Next may not say so.
		j.key("asks")
		j.open("[")
		m.eachBelow(name, false, func(n string, it *Todo) {
			if it.Status == "" && it.For != "" {
				j.open("{")
				j.field("name", n)
				j.field("title", it.Title)
				j.close("}")
			}
		})
		j.close("]")
		m.stepsJSON(j, name, pick, stepsOwn)
	}
	j.key("held")
	j.open("[")
	if next == "" && g.Status == "" {
		names, why := m.held(name, g, session)
		for i, n := range names {
			it := m.get(n)
			j.open("{")
			for _, kv := range [][2]string{{"name", n}, {"why", why[i]}, {"title", it.Title}, {"wait", m.waitOn(n)}, {"doing", m.doer(n, it)}} {
				j.field(kv[0], kv[1])
			}
			j.key("changed")
			j.num(it.Changed)
			j.close("}")
		}
	}
	j.close("]")
	j.close("}")
}

// pathJSON writes the way down from task to its todo to, when to is under
// it: every todo on the way, from task's own step to to, each with its
// direct todos, and, with pick, "more" on one some of whose own pick, the
// task's tree, leaves out; an empty list otherwise.
func (m *Mem) pathJSON(j *jsonWriter, task, to string, pick *treePick) {
	j.open("[")
	if task != "" && to != task && strings.HasPrefix(to, task+"/") {
		at := task
		for _, part := range strings.Split(to[len(task)+1:], "/") {
			at += "/" + part
			if m.get(at) == nil {
				break
			}
			j.open("{")
			j.field("name", at)
			m.stepsJSON(j, at, pick, stepsWay)
			j.close("}")
		}
	}
	j.close("]")
}

// What stepsJSON writes of a level of todos, with a tree's pick (treeOf).
const (
	// stepsOwn: a task's own todos, which the list always shows, each with
	// its own as the pick gives them.
	stepsOwn = iota
	// stepsUnder: the todos the pick gives under a todo, each with its own
	// in turn.
	stepsUnder
	// stepsWay: a level of the way down, all of it, whose own come in the
	// levels below it (pathJSON); each says whether the pick leaves its own
	// out, as it does those it never reached.
	stepsWay
)

// stepsJSON writes the key steps: the direct todos of item name, at most
// maxJSONSteps, each with its name, title and status, whether it is for the
// user, and who started it; with pick, as kind says.
func (m *Mem) stepsJSON(j *jsonWriter, name string, pick *treePick, kind int) {
	j.key("steps")
	j.open("[")
	n := 0
	m.eachStep(name, func(step string, s *Todo) bool {
		if pick != nil && kind == stepsUnder && !pick.given[step] {
			// (What a pick gives of a todo's own is the first of them.)
			return s.Status != "forgotten"
		}
		j.open("{")
		for _, kv := range [][2]string{{"name", step}, {"title", s.Title}, {"status", s.Status}, {"for", s.For}, {"doing", m.doer(step, s)}} {
			j.field(kv[0], kv[1])
		}
		if s.Parallel {
			j.key("parallel")
			j.boolean(true)
		}
		switch {
		case pick == nil:
		case kind != stepsWay:
			m.underJSON(j, step, pick)
		case pick.more[step] || !pick.kids[step] && m.anyUnder(step):
			j.key("more")
			j.boolean(true)
		}
		j.close("}")
		n++
		return n == maxJSONSteps
	})
	j.close("]")
}

// underJSON writes, of the todos under name, those pick gives, each with
// its own in turn (steps), and whether pick leaves some out (more).
func (m *Mem) underJSON(j *jsonWriter, name string, pick *treePick) {
	if pick.kids[name] {
		m.stepsJSON(j, name, pick, stepsUnder)
	}
	if pick.more[name] {
		j.key("more")
		j.boolean(true)
	}
}

// anyUnder reports whether a todo stands under todo name that is not
// forgotten.
func (m *Mem) anyUnder(name string) bool {
	found := false
	m.eachStep(name, func(_ string, s *Todo) bool {
		found = s.Status != "forgotten"
		return found
	})
	return found
}

// treePick is what a tree of Tasks gives under the todos it starts from
// (treeOf): given, the todos it gives; kids, the todos some of whose own it
// gives; more, the todos some of whose own it leaves out for room.
type treePick struct {
	given, kids, more map[string]bool
}

// taskPick is what a tree of Tasks gives under task's own todos.
func (m *Mem) taskPick(task string) *treePick {
	var own []string
	m.eachStep(task, func(step string, _ *Todo) bool {
		own = append(own, step)
		return len(own) == maxJSONSteps
	})
	return m.treeOf(own)
}

// treeOf picks the todos under roots that a tree of Tasks gives, so that
// gnosh can open any branch of the list (spec/DECISIONS.md item 528): level
// by level, every todo's own before any deeper, so that no branch takes the
// room of those after it; forgotten ones left out, the first maxJSONSteps
// under each todo, and maxJSONTree in all.
func (m *Mem) treeOf(roots []string) *treePick {
	t := &treePick{given: map[string]bool{}, kids: map[string]bool{}, more: map[string]bool{}}
	left, level := maxJSONTree, roots
	for len(level) > 0 {
		var next []string
		for _, n := range level {
			k := 0
			m.eachStep(n, func(step string, s *Todo) bool {
				if s.Status == "forgotten" {
					return false
				}
				if left == 0 || k == maxJSONSteps {
					t.more[n] = true
					return true
				}
				t.given[step] = true
				t.kids[n] = true
				next = append(next, step)
				left--
				k++
				return false
			})
		}
		level = next
	}
	return t
}

// jsonWriter writes JSON by hand: Gno has no encoding/json.
type jsonWriter struct {
	sb      strings.Builder
	first   []bool // per open object or array, whether nothing is in it yet
	inValue bool   // a key was just written, and its value comes next
}

// element starts a value: after a key, or as an element of what is open.
func (j *jsonWriter) element() {
	if j.inValue {
		j.inValue = false
		return
	}
	if n := len(j.first); n > 0 {
		if !j.first[n-1] {
			j.sb.WriteString(",")
		}
		j.first[n-1] = false
	}
}

func (j *jsonWriter) open(bracket string) {
	j.element()
	j.sb.WriteString(bracket)
	j.first = append(j.first, true)
}

func (j *jsonWriter) close(bracket string) {
	j.first = j.first[:len(j.first)-1]
	j.sb.WriteString(bracket)
}

// key writes a key of the open object; its value follows.
func (j *jsonWriter) key(k string) {
	j.element()
	j.sb.WriteString(jsonString(k) + ":")
	j.inValue = true
}

func (j *jsonWriter) field(k, v string) {
	j.key(k)
	j.element()
	j.sb.WriteString(jsonString(v))
}

func (j *jsonWriter) num(n int64) {
	j.element()
	j.sb.WriteString(strconv.FormatInt(n, 10))
}

func (j *jsonWriter) boolean(b bool) {
	j.element()
	if b {
		j.sb.WriteString("true")
	} else {
		j.sb.WriteString("false")
	}
}

func (j *jsonWriter) String() string { return j.sb.String() }
