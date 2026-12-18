//go:build unix

package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// TestSkipPermissionsFromThePickerInTmux is the whole program in a real
// tmux, started without -y, as a login with flags of its own starts it, and
// at work on a turn: the person switches it to skipping permissions in
// /permissions at a hand's pace, with the yes, and the write the model then
// asks for runs with no question. It runs only with GNOSH_UI_TMUX=1, on a
// machine with tmux.
func TestSkipPermissionsFromThePickerInTmux(t *testing.T) {
	ps := startPanes(t)
	hold := make(chan struct{})
	held := false
	defer func() {
		if !held {
			close(hold)
		}
	}()
	arrived := make(chan struct{}, 1)
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "Writing it now.", Calls: []apptest.Call{{ID: "c1", Name: "Write", Args: `{"file_path":"made.txt","content":"made with no question\n"}`}},
			Hold: hold, Arrived: func() { arrived <- struct{}{} }},
		apptest.Reply{Text: "The file is written."},
	)
	p := ps.start(w, "skip", "TERM=tmux-256color")
	p.see("manual mode", "idle")
	p.send("write the file", "Enter")
	select {
	case <-arrived:
	case <-time.After(30 * time.Second):
		t.Fatalf("the model was never asked. tmux shows:\n%s", p.screen())
	}
	// A hand: a key every quarter of a second or so.
	hand := func(keys ...string) {
		for _, k := range keys {
			time.Sleep(250 * time.Millisecond)
			p.send("", k)
		}
	}
	p.send("/permissions")
	hand("Enter")
	p.see("Change the mode: manual mode, accept edits, plan mode or BYPASS PERMISSIONS")
	hand("Enter")
	p.see("Which permission mode?", "BYPASS PERMISSIONS")
	hand("Down", "Down", "Down", "Enter")
	p.see("Skip every permission question from now on?", "No, keep asking", "Yes, skip them")
	hand("Down", "Enter")
	p.see("The permission mode is now BYPASS PERMISSIONS", "[BYPASS PERMISSIONS]")
	held = true
	close(hold)
	p.see("The file is written.", "done in")
	if shown := p.screen(); strings.Contains(shown, "Allow Write?") {
		t.Errorf("the write asked after the yes:\n%s", shown)
	}
	if got := w.Read("made.txt"); got != "made with no question\n" {
		t.Fatalf("the file holds %q", got)
	}
}
