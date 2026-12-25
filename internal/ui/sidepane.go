package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/text"
	"github.com/gnosh-ai/gnosh/internal/ui/editor"
)

// gnosh's bar in tmux (Jae, 19 December 2026: "when i ask gnosh to do
// something, i want to see the artifacts i asked for on a side panel. it
// used to be there before charm crush was removed", spec/DECISIONS.md item
// 464; of the pane that came of it: "it looks ugly. make it more like a top
// right dropdown that can be minimized and make it look much better, using
// ghostty features, gnosh color theme, graceful degredation", item 466; and
// of the strip that came of that, 20 December 2026: "Last login: Wed Dec  9
// 22:16:11 on ttys019 should be avail only when expanding the header bar.
// the header bar should have the gnosh logo, in color theme, animated
// occasionally... and also show datetime in local timezone, and also once
// expanded show the hebrew calendar too. and see the 'gno' repl, comment
// about that", item 470).
//
// Where gnosh runs in tmux, as it does on his machines, the bar is a strip
// of tmux's own above gnosh's pane: the program again, as gnosh
// --side-pane=<file>, which shows what the file says and shows it anew
// whenever the file changes. Closed, the strip is one row: the GNOSH
// wordmark at its left, over which a glint runs now and then, and at its
// right the newest artifact, how many there are, and the day and the time
// where gnosh runs. Open, it drops down into a card at the top right with
// the day in full, the day in the Hebrew calendar (hebrew.go), the last
// login (lastlogin.go), and the artifacts, the newest first (sidecard.go).
// The file holds the session's look and its artifacts, as gnosh writes them.
// The conversation stays where it was, in the terminal's own scrollback,
// where scrolling, selecting and copying are the terminal's and tmux's as
// ever; the panel of item 44, which takes the whole screen and the mouse, is
// what /panel shows outside tmux, with the day at its top.
//
// The strip opens by itself, closed, as the session starts (the
// autoSidePanel option, on unless set off), or, where gnosh's pane was too
// small then, at the session's first artifact; /panel opens and closes it.
// A click on the wordmark, the count or the time opens and closes the
// dropdown; a click on an artifact puts its address on the clipboard, or its
// file when it has no address; after a click anywhere on the strip the keys
// are back in gnosh's pane.
// Where the terminal knows links (Ghostty, iTerm2, kitty, WezTerm; tmux
// passes them on to those), an artifact's place is a link to its address,
// which the terminal's own click opens. With the keys in the strip, where
// tmux's own keys put them and no click does, q closes the dropdown, and the
// strip when it is closed. With tmux's mouse off that is the way to it, and
// what gnosh says of the strip, and the card's foot, name those keys (sideHow,
// sideCard). Closed by the person, the strip stays closed in that
// pane of tmux, across /restart too (the pane's option @gnosh-side-off),
// until /panel. It closes when the session ends, and the program in it ends
// by itself when the gnosh that writes its file is gone.

// SidePaneFlag makes gnosh the side pane: gnosh --side-pane=<file> shows
// what the file says.
const SidePaneFlag = "--side-pane"

// IsSidePane reports whether args, the program's words after its name, make
// gnosh the side pane, as main asks before anything else is read.
func IsSidePane(args []string) bool {
	return len(args) == 1 && strings.HasPrefix(args[0], SidePaneFlag+"=")
}

// sideOffOption is the option of gnosh's pane of tmux that says the person
// closed its side pane.
const sideOffOption = "@gnosh-side-off"

// sideMinCols and sideMinRows are the smallest pane of gnosh's the strip
// opens above: the strip and its border take two rows of it.
const (
	sideMinCols = 40
	sideMinRows = 10
)

// The most of each the whole screen's panel lists.
const (
	panelFiles        = 12
	panelDeliverables = 8
)

// sideFile is what a side pane shows, as the gnosh beside it writes it.
type sideFile struct {
	// Owner is the process of the gnosh that writes the file, and Pane its
	// pane of tmux: the side pane ends when the one is gone, and gives the
	// keys back to the other after a click.
	Owner int    `json:"owner"`
	Pane  string `json:"pane"`
	// The session's look.
	savedLook
	// Home is the person's home, which paths are shown from.
	Home string `json:"home,omitempty"`
	// Artifacts are the session's deliverables, the oldest first, as the
	// session keeps them.
	Artifacts []sideItem `json:"artifacts"`
}

// savedLook is the session's look, as gnosh writes it down for a program of
// its own in another pane or a popup of tmux's (the bar, a thought):
// Theme, Profile, Light and Color are the theme option, the colours the
// terminal takes, whether its background is light, and /color's colour.
// Themed says the look is the theme option's.
type savedLook struct {
	Themed  bool   `json:"themed,omitempty"`
	Theme   string `json:"theme,omitempty"`
	Profile int    `json:"profile"`
	Light   bool   `json:"light,omitempty"`
	Color   string `json:"color,omitempty"`
}

// lookNow is the session's look as it stands, to write down.
func (s *session) lookNow() savedLook {
	return savedLook{Themed: s.themed, Theme: s.themeName, Profile: int(s.profile), Light: s.light, Color: s.color}
}

// sideItem is an artifact as the strip shows it: the deliverable, and the
// size of its file where gnosh can tell it.
type sideItem struct {
	app.Deliverable
	Size int64 `json:"size,omitempty"`
}

// look is the theme the session has, as written down.
func (f *savedLook) look() Theme {
	p := text.Profile(f.Profile)
	if !f.Themed {
		return DefaultTheme(p)
	}
	th := themeFor(strings.ToLower(strings.TrimSpace(f.Theme)), p, f.Light)
	if f.Color != "" {
		th.tintPrompt(f.Color)
	}
	return th
}

// sidePane is the side pane gnosh opened beside its own pane of tmux.
type sidePane struct {
	// id is the pane's in tmux (%N). dir is a folder of gnosh's own, which
	// only the person can read, and file the file in it the pane shows.
	id, dir, file string
	// wrote is what the file holds.
	wrote []byte
}

// write puts data in the pane's file whole, through a file beside it that
// is renamed over it, so that the pane never reads half of it.
func (sp *sidePane) write(data []byte) error {
	if bytes.Equal(data, sp.wrote) {
		return nil
	}
	next := sp.file + ".next"
	if err := os.WriteFile(next, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(next, sp.file); err != nil {
		return err
	}
	sp.wrote = data
	return nil
}

// sideData is what the strip is to show, as its file holds it.
func (s *session) sideData() []byte {
	f := sideFile{
		Owner: os.Getpid(), savedLook: s.lookNow(),
		Home: s.home, Artifacts: make([]sideItem, 0, len(s.deliv)),
	}
	if mp := s.host.mux(); mp != nil {
		f.Pane = mp.id()
	}
	for _, d := range s.deliv {
		it := sideItem{Deliverable: d}
		// (The size of a file on this machine: the file, or gnosh's copy of
		// one from another.)
		for _, p := range []string{d.Copy, d.Path} {
			if fi, err := os.Stat(p); p != "" && (d.Host == "" || p == d.Copy) && err == nil && fi.Mode().IsRegular() {
				it.Size = fi.Size()
				break
			}
		}
		f.Artifacts = append(f.Artifacts, it)
	}
	data, _ := json.Marshal(f)
	return data
}

// startSide opens the bar as the session starts, where it is to be open:
// in tmux by the autoSidePanel option, unless the person closed it in this
// pane, and by the sidePanel option, which outside tmux is the whole
// screen's panel.
func (s *session) startSide() {
	mp := s.host.mux()
	if mp == nil {
		if s.info.SidePanel {
			s.openPanel()
		}
		return
	}
	s.sideOff = mp.marked(sideOffOption) == "1"
	if s.info.SidePanel {
		s.openSide(true)
		return
	}
	if s.info.AutoSidePanel && !s.sideOff {
		s.openSide(false)
	}
}

// sideNews takes in a change to what the bar shows, the session's
// artifacts: it writes them for the bar, or, at the session's first
// artifact, opens the bar where it could not open as the session started.
func (s *session) sideNews() {
	if s.side != nil {
		s.writeSide()
		return
	}
	if len(s.deliv) == 0 || !s.info.AutoSidePanel || s.sideOff || s.host.mux() == nil {
		return
	}
	if s.openSide(false) {
		s.flash("Your artifacts are in gnosh's bar at the top: " +
			s.sideHow("a click on the count lists them, a click on one copies its address", "lists them") + ". /panel hides the bar.")
	}
}

// sideHow says what the person does with the bar: clicks, or, with tmux's
// mouse off, how the keys get there and what Enter does.
func (s *session) sideHow(clicks, enter string) string {
	if s.host.mux().mouse() {
		return clicks
	}
	return "with tmux's mouse off, tmux's prefix and ↑ take the keys there, and Enter " + enter
}

// openSide opens the side pane beside gnosh's pane, and reports whether it
// could. asked says the person asked for it (/panel, the sidePanel
// option): then whatever stands in the way is said.
func (s *session) openSide(asked bool) bool {
	mp := s.host.mux()
	if mp == nil {
		return false
	}
	no := func(why string) bool {
		if asked {
			s.flash(why)
		}
		return false
	}
	if s.info.Executable == "" {
		return no("gnosh's bar cannot be shown: this gnosh does not know its own program file.")
	}
	if s.termCols < sideMinCols || s.rows < sideMinRows {
		return no(fmt.Sprintf("gnosh's bar needs gnosh's pane to be at least %d columns wide and %d rows tall, and it is %d by %d.", sideMinCols, sideMinRows, s.termCols, s.rows))
	}
	dir, err := os.MkdirTemp("", "gnosh-side-")
	if err != nil {
		return no("gnosh's bar could not be shown: " + err.Error())
	}
	sp := &sidePane{dir: dir, file: filepath.Join(dir, "side.json")}
	if err := sp.write(s.sideData()); err != nil {
		_ = os.RemoveAll(dir)
		return no("gnosh's bar could not be shown: " + err.Error())
	}
	// (One row above gnosh's pane: the strip closed, which opens itself.)
	id, err := mp.split(1, []string{s.info.Executable, SidePaneFlag + "=" + sp.file})
	if err != nil {
		_ = os.RemoveAll(dir)
		return no("gnosh's bar could not be shown: " + err.Error())
	}
	sp.id = id
	s.side = sp
	return true
}

// writeSide writes what the side pane shows, when that changed. A pane that
// is no longer there was closed by the person: it is let go, and opens
// again only by /panel.
func (s *session) writeSide() {
	sp := s.side
	data := s.sideData()
	if bytes.Equal(data, sp.wrote) {
		return
	}
	if mp := s.host.mux(); mp == nil || !mp.alive(sp.id) {
		s.dropSide(true)
		return
	}
	s.keep(sp.write(data))
}

// toggleSide is /panel in tmux: it closes the bar when it is open, and opens
// it otherwise, as the person asked.
func (s *session) toggleSide() {
	mp := s.host.mux()
	if s.side != nil && mp.alive(s.side.id) {
		s.closeSide(true)
		s.flash("gnosh's bar is hidden; /panel shows it again.")
		return
	}
	s.dropSide(false)
	s.sideOff = false
	s.keep(mp.mark(sideOffOption, ""))
	if s.openSide(true) {
		s.flash("gnosh's bar is at the top: " +
			s.sideHow("a click opens it, with the day and your artifacts, and a click on one copies its address", "opens it, with the day and your artifacts") + ". /panel hides it.")
	}
}

// closeSide closes the side pane. byPerson says the person closed it: it
// stays closed until /panel.
func (s *session) closeSide(byPerson bool) {
	if s.side == nil {
		return
	}
	if mp := s.host.mux(); mp != nil {
		_ = mp.kill(s.side.id)
	}
	s.dropSide(byPerson)
}

// dropSide forgets the side pane, which is closed, and takes its file
// away. byPerson says the person closed it.
func (s *session) dropSide(byPerson bool) {
	if sp := s.side; sp != nil {
		_ = os.RemoveAll(sp.dir)
		s.side = nil
	}
	if !byPerson {
		return
	}
	s.sideOff = true
	if mp := s.host.mux(); mp != nil {
		s.keep(mp.mark(sideOffOption, "1"))
	}
}

// sideLines lays out what a side panel shows, width cells wide: the
// session's artifacts, the newest first, each with its address and its
// file, and then the files it changed. most is how many of each are
// listed at most, 0 for all. at says of each line which artifact it
// shows, by its place in deliv, or -1.
func sideLines(th *Theme, m text.Metrics, cwd, home string, deliv []app.Deliverable, changed []changedFile, width, mostArtifacts, mostFiles int) (lines []string, at []int) {
	add := func(of int, rows ...string) {
		lines = append(lines, rows...)
		for range rows {
			at = append(at, of)
		}
	}
	add(-1, th.ToolName.Render("Artifacts"))
	if len(deliv) == 0 {
		add(-1, th.Quiet.Render("  none yet"))
	}
	shown := 0
	for i := len(deliv) - 1; i >= 0; i-- {
		if mostArtifacts > 0 && shown == mostArtifacts {
			add(-1, th.Quiet.Render(fmt.Sprintf("  and %d more: /artifacts lists them", len(deliv)-mostArtifacts)))
			break
		}
		shown++
		add(i, sideArtifact(th, m, home, deliv[i], width)...)
	}
	add(-1, "")
	add(-1, th.ToolName.Render("Files changed"))
	if len(changed) == 0 {
		add(-1, th.Quiet.Render("  none yet"))
	}
	for i, f := range changed {
		if mostFiles > 0 && i == mostFiles {
			add(-1, th.Quiet.Render(fmt.Sprintf("  and %d more", len(changed)-mostFiles)))
			break
		}
		counts := th.DeliverFile.Render(fmt.Sprintf("+%d", f.added)) + " " + th.Fail.Render(fmt.Sprintf("-%d", f.removed))
		name := showPath(cwd, home, f.path)
		room := width - 2 - m.Width(fmt.Sprintf("+%d -%d", f.added, f.removed)) - 1
		add(-1, "  "+cutStart(name, room, m.Width)+" "+counts)
	}
	return lines, at
}

// sideArtifact is one artifact in a side panel: its mark and its label,
// then its address, whole, over as many rows as it takes, each row a link
// to the whole address; then its file.
func sideArtifact(th *Theme, m text.Metrics, home string, d app.Deliverable, width int) []string {
	mark := th.DeliverFile.Render(th.DeliverMark)
	switch {
	case !d.Delivered():
		mark = th.Quiet.Render(th.PendingMark)
	case d.Link():
		mark = th.DeliverLink.Render(th.DeliverMark)
	}
	room := max(width-4, 8)
	head := "  " + mark + " " + th.DeliverLabel.Render(oneLine(d.Label))
	if d.Pending {
		head += th.Quiet.Render(th.Sep + "pending")
	}
	out := wrap(m, head, width, "", "    ")
	if d.URL != "" {
		for _, chunk := range chunks(editor.Visible(d.URL), room) {
			piece := th.Link.Render(chunk)
			if strings.HasPrefix(d.URL, "http://") || strings.HasPrefix(d.URL, "https://") {
				piece = th.Profile.Hyperlink(d.URL, piece)
			}
			out = append(out, "    "+piece)
		}
	}
	if d.Path != "" {
		where := showPath("", home, d.Path)
		if d.Host != "" {
			where = editor.Visible(d.Path) + " on " + oneLine(d.Host)
		}
		out = append(out, "    "+th.Quiet.Render(cutStart(where, room, m.Width)))
	}
	return out
}

// sideCopy is what a click on an artifact puts on the clipboard: its
// address, or else its file.
func sideCopy(d app.Deliverable) string {
	if d.URL != "" {
		return d.URL
	}
	return d.Path
}
