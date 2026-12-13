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
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The tests of a woken turn's fence (memfence.go, spec/DECISIONS.md item
// 436). Jae, 12 December 2026, of his chat on ai2: "how can we improve
// something about gnosh so this kind of stuff doesn't happen again?".

// memRunner runs the calls of one session on a test host's mem, each with
// the stack and the fence given.
type memRunner struct {
	t     *testing.T
	h     *Host
	names map[string]string
}

func newMemRunner(t *testing.T, names map[string]string) *memRunner {
	return &memRunner{t: t, h: newTestHost(t, t.TempDir()), names: names}
}

func (m *memRunner) run(code string, frames []string, fence *Fence) (*RunResult, error) {
	m.t.Helper()
	return m.h.Run(context.Background(), RunRequest{Project: "/proj", Session: "s1", Name: MemVM, Code: code, Frames: frames, Fence: fence, Names: m.names})
}

func (m *memRunner) must(code string, frames []string, fence *Fence) *RunResult {
	m.t.Helper()
	res, err := m.run(code, frames, fence)
	require.NoError(m.t, err, code)
	require.NoError(m.t, res.Err, code)
	return res
}

func (m *memRunner) fenced(code string, frames []string, fence *Fence) string {
	m.t.Helper()
	_, err := m.run(code, frames, fence)
	var fe *FenceError
	require.True(m.t, errors.As(err, &fe), "%s: want a fence's refusal, got %v", code, err)
	return fe.Msg
}

// His case, as mem saw it on ai2 at 05:42 UTC on 12 December: a plan two
// days old (the video fixes), other work filed under it (face recognition),
// and the inbox audit under that, where the session stood when its Monitor
// was set. The Monitor's turn closed the inbox audit, then the todo above
// it, and went on to the old plan's next todo. Now it may close the inbox
// audit, which ends the turn; the todo above it and the old plan are other
// work, and mem keeps nothing of a call that reaches them. Adding a todo,
// or a thought, anywhere stays allowed: it files work and starts none.
func TestFenceKeepsAWokenTurnToItsWork(t *testing.T) {
	t.Parallel()
	m := newMemRunner(t, map[string]string{
		"fix the video issues":    "fix-video",
		"read the video code":     "read-code",
		"forum face recognition":  "faces",
		"audit the inbox":         "inbox",
		"harden the inbox server": "harden",
	})
	m.must(`v := mem.Todo("fix the video issues", "read the video code")
f := v.Todo("forum face recognition")
f.Todo("audit the inbox", "harden the inbox server")`, nil, nil)
	m.must(`mem.Frame("fix-video").Push()`, nil, nil)
	m.must(`mem.Frame("fix-video/faces").Push()`, []string{"fix-video"}, nil)
	m.must(`mem.Frame("fix-video/faces/inbox").Push()`, []string{"fix-video", "fix-video/faces"}, nil)
	stack := []string{"fix-video", "fix-video/faces", "fix-video/faces/inbox"}
	m.must(`mem.Done("fix-video/faces/inbox/harden", "hardened")`, stack, nil)

	monitor := &Fence{Roots: []string{"fix-video/faces/inbox"}, Why: "Monitor bg37"}
	const why = "this turn was woken by Monitor bg37, set for `fix-video/faces/inbox`, and may change only that"

	// It closes its own work: that ends the turn, and no hint sends it on.
	res := m.must(`mem.Pop("the inbox is audited")`, stack, monitor)
	require.True(t, res.FenceDone)
	require.Contains(t, res.Output, "That closes `fix-video/faces/inbox`, the work this turn was woken for (Monitor bg37): the turn ends here.")
	require.NotContains(t, res.Output, "next:")

	// Had it gone on, as it did on ai2: the todo above, the old plan's next
	// todo by Next, by name, by a push, and the old plan itself.
	faces := stack[:2]
	for _, c := range []struct {
		code   string
		frames []string
		reach  string
	}{
		{`mem.Pop("face recognition done")`, faces, "fix-video/faces"},
		{`mem.Next()`, stack[:1], "fix-video/read-code"},
		{`mem.Done("fix-video/read-code", "read")`, faces, "fix-video/read-code"},
		{`mem.Frame("fix-video/read-code").Push()`, faces, "fix-video/read-code"},
	} {
		msg := m.fenced(c.code, c.frames, monitor)
		require.Contains(t, msg, "not this turn's work: "+why+", and `"+c.reach+"` is outside it. Nothing of this call was kept, and the turn ends here", c.code)
	}
	require.Contains(t, m.fenced(`mem.Drop("fix-video/read-code", "old")`, faces, monitor), "`fix-video/read-code` is outside it")
	show := m.must(`mem.Show("fix-video")`, faces, monitor).Output
	require.Contains(t, show, "[ ] `fix-video/read-code`", "nothing of a refused call is kept")
	require.Contains(t, show, "[ ] `fix-video/faces`")

	// Filing work and thoughts stays allowed anywhere.
	m.must(`mem.Frame("fix-video").Todo("check the player on a phone")
mem.Note("fix-video/read-code", "the seek handler is in chansite.gno")`, faces, monitor)

	// The person's turn has no fence: the same pop of the todo above is
	// theirs to make.
	m.must(`mem.Pop("face recognition done")`, faces, nil)
}

// A trigger gnosh kept no work for leaves its turn no todo to change; a
// fence of two roots ends the turn only when both are closed; and a hint
// that names a todo outside the fence is put as a stop.
func TestFenceWithNoRootsAndWithTwo(t *testing.T) {
	t.Parallel()
	m := newMemRunner(t, map[string]string{"ship the site": "ship", "write the page": "page", "deploy it": "deploy", "asked: ship the site": "asked-ship", "look at the logs": "logs"})
	m.must(`mem.Todo("asked: ship the site")
mem.Todo("ship the site", "write the page", "deploy it").Push()`, nil, nil)
	m.must(`mem.Next()`, []string{"ship"}, nil)
	page := []string{"ship", "ship/page"}

	none := &Fence{Why: "scheduled task 02808fb4"}
	require.Contains(t, m.fenced(`mem.Pop("written")`, page, none),
		"not this turn's work: this turn was woken by scheduled task 02808fb4, which was set before gnosh kept what work it was set for, so it may change no todo, and `ship/page` is outside it")
	m.must(`mem.Later("look at the logs")`, page, none)

	// Two roots: the page, and the plan's other todo. Closing the page
	// leaves the other open, and its hint, which names only that, stands.
	res := m.must(`mem.Pop("written")`, page, &Fence{Roots: []string{"ship/page", "ship/deploy"}, Why: "Monitor bg2"})
	require.False(t, res.FenceDone)
	require.Contains(t, res.Output, "next: `ship/deploy`")

	// The page and the person's message: closing the page leaves the
	// message open, and the hint to the plan's next todo is a stop.
	m.must(`mem.Frame("ship/page").Reopen("not yet")`, []string{"ship"}, nil)
	m.must(`mem.Frame("ship/page").Push()`, []string{"ship"}, nil)
	res = m.must(`mem.Pop("written again")`, page, &Fence{Roots: []string{"ship/page", "asked-ship"}, Why: "Monitor bg3"})
	require.False(t, res.FenceDone)
	require.Contains(t, res.Output, "Stop here, and say in a line what is done: what comes next is other work, and this turn was woken by Monitor bg3, set for `ship/page` and `asked-ship`, and may change only that.")
}

// The fence's rule, op by op, and its error across the worker's wire.
func TestFenceRule(t *testing.T) {
	t.Parallel()
	f := &Fence{Roots: []string{"a/b", "c"}, Why: "Monitor bg1"}
	for id, in := range map[string]bool{"a/b": true, "a/b/x": true, "c": true, "c/d/e": true, "a": false, "a/bc": false, "cc": false, "": false} {
		require.Equal(t, in, f.Holds(id), id)
	}
	for _, c := range []struct {
		op    memOp
		reach string
	}{
		{memOp{Kind: "add", Name: "z/new"}, ""},
		{memOp{Kind: "note", Name: "z"}, ""},
		{memOp{Kind: "fact", Name: "k"}, ""},
		{memOp{Kind: "rule", Name: "k"}, ""},
		{memOp{Kind: "set", Name: "z", Field: "frame"}, ""},
		{memOp{Kind: "forget", Name: "k", Field: "fact"}, ""},
		{memOp{Kind: "redact", Name: "k", Field: "fact"}, ""},
		{memOp{Kind: "set", Name: "c/d", Field: "status", New: "done"}, ""},
		{memOp{Kind: "set", Name: "z", Field: "status", New: "done"}, "z"},
		{memOp{Kind: "set", Name: "z", Field: "doing", New: "s1"}, "z"},
		{memOp{Kind: "forget", Name: "z"}, "z"},
		{memOp{Kind: "redact", Name: "z", Field: "item"}, "z"},
		{memOp{Kind: "move", Name: "c/d", New: "z"}, "z"},
		{memOp{Kind: "move", Name: "z", New: "c/z"}, "z"},
	} {
		got := fenceRefusal(f, nil, []memOp{c.op})
		if c.reach == "" {
			require.Empty(t, got, "%+v", c.op)
		} else {
			require.Contains(t, got, "`"+c.reach+"` is outside it", "%+v", c.op)
		}
	}
	require.Empty(t, fenceRefusal(nil, []MemFrame{{Kind: "push", Id: "z"}}, nil), "no fence, no refusal")
	require.Contains(t, fenceRefusal(f, []MemFrame{{Kind: "push", Id: "a/b/x"}, {Kind: "pop", Id: "a"}}, nil), "`a` is outside it")

	require.Equal(t, "next: `a/b/y`", fencedHint(f, "next: `a/b/y`"))
	require.Contains(t, fencedHint(f, "next: pop `a` with the evidence that it holds"), "what comes next is other work")
	require.Equal(t, "next: `z`", fencedHint(nil, "next: `z`"))

	var back *FenceError
	require.True(t, errors.As(fromWire(toWire(&FenceError{Msg: "not this turn's work"})), &back))
	require.Equal(t, "not this turn's work", back.Msg)
}

// mem.Probe keeps a probe on a todo as a thought of its own, which the
// call's result hands to gnosh (spec/DECISIONS.md item 437); a thought that
// only looks like one is none.
func TestProbeIsKept(t *testing.T) {
	t.Parallel()
	m := newMemRunner(t, map[string]string{"make the banner red": "banner"})
	m.must(`mem.Todo("make the banner red").Push()`, nil, nil)
	res := m.must(`mem.Probe("grep -q red banner.txt")`, []string{"banner"}, nil)
	require.Equal(t, []MemProbe{{Todo: "banner", Name: "probe", Command: "grep -q red banner.txt"}}, res.Probes)
	require.Contains(t, res.Output, "probe `probe` kept on `banner`: gnosh runs `grep -q red banner.txt` as the todo closes")
	res = m.must(`mem.Frame("banner").Probe("  test -s banner.txt  ")`, nil, nil)
	require.Equal(t, []MemProbe{{Todo: "banner", Name: "probe-2", Command: "test -s banner.txt"}}, res.Probes)
	require.Empty(t, m.must(`mem.Think("probe-results", "$ it passed")`, []string{"banner"}, nil).Probes)
	require.Contains(t, m.must(`mem.Show("banner")`, []string{"banner"}, nil).Output, "$ grep -q red banner.txt")

	for code, want := range map[string]string{
		`mem.Probe("")`:                                 "a probe is one shell command",
		"mem.Probe(\"ls\\nrm x\")":                      "a probe is one line",
		`mem.Frame("").Probe("ls")`:                     "no todo to probe",
		`mem.Probe("` + strings.Repeat("x", 501) + `")`: "a probe is at most 500 bytes",
	} {
		res, err := m.run(code, []string{"banner"}, nil)
		require.NoError(t, err, code)
		require.ErrorContains(t, res.Err, want, code)
	}
	res, err := m.run(`mem.Probe("ls")`, nil, nil)
	require.NoError(t, err)
	require.ErrorContains(t, res.Err, "you are at the root, in no frame, so a probe has no todo to go on")
}
