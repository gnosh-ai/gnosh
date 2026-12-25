package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// sideRig is a session in the stand-in for tmux, with the autoSidePanel
// option as set, started as the interface starts one.
func sideRig(t *testing.T, cols int, auto bool, set ...func(*controls)) *rig {
	t.Helper()
	g := newRig(t, cols, 30, text.NoColor, append([]func(*controls){func(c *controls) {
		c.info.AutoSidePanel = auto
		c.info.Executable = "/usr/local/bin/gnosh"
	}}, set...)...)
	g.tmux = true
	// (As the interface ends a session: no folder of a pane is left.)
	t.Cleanup(func() { g.s.closeSide(false) })
	g.s.startSide()
	g.frame()
	return g
}

// sideShown is what the side pane's file says now.
func (g *rig) sideShown() sideFile {
	g.t.Helper()
	if g.s.side == nil {
		g.t.Fatal("there is no side pane")
	}
	data, err := os.ReadFile(g.s.side.file)
	if err != nil {
		g.t.Fatal(err)
	}
	var f sideFile
	if err := json.Unmarshal(data, &f); err != nil {
		g.t.Fatal(err)
	}
	return f
}

var demo = app.Deliverable{Label: "demo video", Path: "/home/jae/out/demo.mp4", URL: "http://127.0.0.1:7777/tok123/demo.mp4"}

// In tmux gnosh's bar is a strip of tmux's own above gnosh's pane (Jae, 19
// December 2026: "make it more like a top right dropdown that can be
// minimized"; 20 December 2026: "the header bar should have the gnosh
// logo"): it opens by itself as the session starts, one row tall (the
// dropdown closed), and runs gnosh again in it, with nothing said of it;
// its file holds the session's look and the artifacts, with the size of
// each file gnosh can see, and is written anew as they change. An edit,
// which the strip does not show, writes nothing.
func TestTheBarOpensAsTheSessionStarts(t *testing.T) {
	g := sideRig(t, 150, true)
	if len(g.panes) != 1 {
		t.Fatalf("the session opened %d bars as it started", len(g.panes))
	}
	p := g.panes[0]
	if p.rows != 1 || !slices.Equal(p.argv, []string{"/usr/local/bin/gnosh", SidePaneFlag + "=" + g.s.side.file}) {
		t.Errorf("the strip is %d rows tall and runs %q", p.rows, p.argv)
	}
	if strings.Contains(g.s.hint, "bar") {
		t.Errorf("gnosh said %q as the bar opened by itself", g.s.hint)
	}
	dir, err := os.Stat(g.s.side.dir)
	if err != nil || dir.Mode().Perm() != 0o700 {
		t.Errorf("the strip's folder: %v, %v", dir.Mode(), err)
	}
	if f := g.sideShown(); f.Pane != "%0" || f.Owner != os.Getpid() || len(f.Artifacts) != 0 {
		t.Errorf("the strip's file: %+v", f)
	}
	claim := app.Deliverable{Label: "demo video", Pending: true}
	g.ev(&app.DeliverablesEvent{List: []app.Deliverable{claim}})
	if len(g.panes) != 1 {
		t.Fatalf("the first artifact opened another bar: %+v", g.panes)
	}
	f := g.sideShown()
	if len(f.Artifacts) != 1 || !f.Artifacts[0].Pending {
		t.Errorf("the strip's file: %+v", f)
	}

	// Delivered: the file says so, with the size of the file.
	video := filepath.Join(t.TempDir(), "demo.mp4")
	if err := os.WriteFile(video, make([]byte, 1234), 0o600); err != nil {
		t.Fatal(err)
	}
	done := app.Deliverable{Label: "demo video", Path: video, URL: "http://127.0.0.1:7777/tok123/demo.mp4"}
	g.ev(&app.DeliverablesEvent{List: []app.Deliverable{done}})
	f = g.sideShown()
	if len(f.Artifacts) != 1 || f.Artifacts[0].URL != done.URL || f.Artifacts[0].Size != 1234 {
		t.Errorf("the strip's file after the delivery: %+v", f)
	}
	before := g.s.side.wrote
	edit := map[string]any{"file_path": "/work/main.go"}
	diff := &core.Display{Kind: "diff", Path: "/work/main.go", Before: "a\n", After: "a\nb\n"}
	g.ev(toolStart("c1", "Edit", edit), toolEnd("c1", "Edit", edit, core.ToolResult{Content: []core.Block{core.Text("edited")}, Display: diff}, time.Second))
	if !slices.Equal(g.s.side.wrote, before) {
		t.Errorf("an edit rewrote the strip's file")
	}
	if len(g.panes) != 1 {
		t.Errorf("a second artifact opened another pane: %+v", g.panes)
	}

	// The session ends: the pane closes, and its file goes.
	side := g.s.side
	g.s.closeSide(false)
	if !slices.Equal(g.kills, []string{side.id}) || g.s.side != nil {
		t.Errorf("at the end the panes closed were %q", g.kills)
	}
	if _, err := os.Stat(side.dir); !os.IsNotExist(err) {
		t.Errorf("the side pane's folder is still there: %v", err)
	}
}

// Closed by the person (q in it), the bar opens by itself no more: not at
// the next artifact, nor in a gnosh started again in the same pane. /panel
// opens it again, and closes it.
func TestSidePaneClosedByThePerson(t *testing.T) {
	g := sideRig(t, 150, true)
	g.ev(&app.DeliverablesEvent{List: []app.Deliverable{demo}})
	if len(g.panes) != 1 {
		t.Fatalf("%d bars opened", len(g.panes))
	}
	file := g.s.side.dir
	g.closePane(g.panes[0].id)
	more := app.Deliverable{Label: "report", Path: "/home/jae/out/report.pdf"}
	g.ev(&app.DeliverablesEvent{List: []app.Deliverable{demo, more}})
	if g.s.side != nil || len(g.panes) != 1 || g.options[sideOffOption] != "1" {
		t.Fatalf("after the person closed it: side %v, panes %+v, options %v", g.s.side, g.panes, g.options)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the closed pane's folder is still there: %v", err)
	}
	// A gnosh started again in the pane, as /restart does, with the
	// artifacts it had: tmux kept the mark.
	again := newRig(t, 150, 30, text.NoColor, func(c *controls) {
		c.info.AutoSidePanel, c.info.Executable = true, "/usr/local/bin/gnosh"
		c.deliv = []app.Deliverable{demo, more}
	})
	again.tmux, again.options = true, map[string]string{sideOffOption: "1"}
	again.s.startSide()
	if again.s.side != nil || len(again.panes) != 0 {
		again.s.closeSide(false)
		t.Errorf("a gnosh started again opened the pane the person had closed")
	}
	// Without the mark, a gnosh started again opens it, with its artifacts.
	fresh := sideRig(t, 150, true, func(c *controls) { c.deliv = []app.Deliverable{demo} })
	if len(fresh.panes) != 1 || len(fresh.sideShown().Artifacts) != 1 {
		t.Errorf("a gnosh started again with an artifact opened %d bars", len(fresh.panes))
	}

	// /panel: open, as asked, and the mark is gone; /panel again: closed.
	g.keys(`"/panel" <Enter>`)
	if g.s.side == nil || len(g.panes) != 2 || g.options[sideOffOption] != "" {
		t.Fatalf("/panel did not open the side pane: %+v %v", g.panes, g.options)
	}
	if f := g.sideShown(); len(f.Artifacts) != 2 {
		t.Errorf("the reopened pane's file: %+v", f)
	}
	if !strings.Contains(g.s.hint, "a click on one copies its address") {
		t.Errorf("/panel said %q", g.s.hint)
	}
	g.keys(`"/panel" <Enter>`)
	if g.s.side != nil || g.options[sideOffOption] != "1" || !strings.Contains(g.s.hint, "/panel shows it again") {
		t.Errorf("/panel did not close the bar: %v %v %q", g.s.side, g.options, g.s.hint)
	}
	if g.scr.AltScreenEver() {
		t.Error("in tmux /panel took the whole screen")
	}
	// With tmux's mouse off no click opens it: /panel says how the keys do.
	g.mouseOff = true
	g.keys(`"/panel" <Enter>`)
	if g.s.side == nil || !strings.Contains(g.s.hint, "tmux's prefix and ↑ take the keys there, and Enter opens it") || strings.Contains(g.s.hint, "click") {
		t.Errorf("with tmux's mouse off /panel said %q", g.s.hint)
	}
}

// A pane of gnosh's too narrow for the bar above it opens none by itself,
// and /panel says why; when the pane has grown by the first artifact, the
// bar opens then, and says so. With autoSidePanel off none opens by itself,
// and /panel still opens one.
func TestSidePaneNarrowOrOff(t *testing.T) {
	g := sideRig(t, 30, true)
	g.ev(&app.DeliverablesEvent{List: []app.Deliverable{demo}})
	if len(g.panes) != 0 {
		t.Fatalf("a bar opened above a pane 30 wide")
	}
	g.keys(`"/panel" <Enter>`)
	if len(g.panes) != 0 || !strings.Contains(g.s.hint, "gnosh's bar needs gnosh's pane to be at least 40 columns wide and 10 rows tall, and it is 30 by 30") {
		t.Errorf("/panel in a narrow pane: %+v, %q", g.panes, g.s.hint)
	}

	grown := sideRig(t, 30, true)
	grown.s.termCols = 150
	grown.ev(&app.DeliverablesEvent{List: []app.Deliverable{demo}})
	if len(grown.panes) != 1 || !strings.Contains(grown.s.hint, "Your artifacts are in gnosh's bar at the top") {
		t.Errorf("a pane grown by the first artifact: %+v, %q", grown.panes, grown.s.hint)
	}

	off := sideRig(t, 150, false)
	off.ev(&app.DeliverablesEvent{List: []app.Deliverable{demo}})
	if len(off.panes) != 0 {
		t.Fatalf("with autoSidePanel off a bar opened by itself")
	}
	off.keys(`"/panel" <Enter>`)
	if len(off.panes) != 1 {
		t.Errorf("with autoSidePanel off /panel opened no bar")
	}
}

// The side panel's lines: the artifacts first, the newest at the top, each
// with its address whole over as many rows as it takes and its file; then
// the files changed. Each line says which artifact it shows, for a click.
func TestSideLines(t *testing.T) {
	th := DefaultTheme(text.NoColor)
	deliv := []app.Deliverable{
		{Label: "old report", Path: "/home/jae/out/report.pdf"},
		{Label: "demo video", Path: "/home/jae/out/demo.mp4", URL: "http://127.0.0.1:7777/" + strings.Repeat("t", 43) + "/demo.mp4"},
		{Label: "next video", Pending: true},
	}
	changed := []changedFile{{path: "/work/main.go", added: 3, removed: 1}}
	lines, at := sideLines(&th, text.Metrics{}, "/work", "/home/jae", deliv, changed, 40, 0, panelFiles)
	if len(lines) != len(at) {
		t.Fatalf("%d lines and %d places", len(lines), len(at))
	}
	got := strings.Join(lines, "\n")
	want := []string{
		"Artifacts",
		"  ✧ next video · pending",
		"  ✦ demo video",
		"    http://127.0.0.1:7777/tttttttttttttt",
		"    ttttttttttttttttttttttttttttt/demo.m",
		"    p4",
		"    ~/out/demo.mp4",
		"  ✦ old report",
		"    ~/out/report.pdf",
		"",
		"Files changed",
		"  main.go +3 -1",
	}
	if got != strings.Join(want, "\n") {
		t.Errorf("the side panel's lines:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	wantAt := []int{-1, 2, 1, 1, 1, 1, 1, 0, 0, -1, -1, -1}
	if !slices.Equal(at, wantAt) {
		t.Errorf("the lines show the artifacts %v, want %v", at, wantAt)
	}
	if c := sideCopy(deliv[1]); c != deliv[1].URL {
		t.Errorf("a click on the demo copies %q", c)
	}
	if c := sideCopy(deliv[0]); c != "/home/jae/out/report.pdf" {
		t.Errorf("a click on the report copies %q", c)
	}
}
