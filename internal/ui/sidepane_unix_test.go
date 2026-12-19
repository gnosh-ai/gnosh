//go:build unix

package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/term/vtest"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// The side pane's program, gnosh --side-pane=<file>, on a screen of the
// test's own: it shows what the file says, and anew when the file
// changes; a click on an artifact puts its address on the clipboard, says
// so on the last row and gives the keys back to gnosh's pane; it ends at q,
// and when the gnosh that writes the file, or the file, is gone.
func TestSidePaneProgram(t *testing.T) {
	file := filepath.Join(t.TempDir(), "side.json")
	write := func(f sideFile) {
		t.Helper()
		data, _ := json.Marshal(f)
		if err := os.WriteFile(file+".next", data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(file+".next", file); err != nil {
			t.Fatal(err)
		}
	}
	f := sideFile{Owner: 4242, Pane: "%7", Home: "/home/jae", Artifacts: []app.Deliverable{
		{Label: "next video", Pending: true},
		{Label: "demo video", Path: "/home/jae/out/demo.mp4", URL: "http://127.0.0.1:7777/tok/demo.mp4"},
	}}
	write(f)

	scr := vtest.New(50, 20)
	scr.SetWidth(func(s string) int { return text.Width(s) })
	var m text.Metrics
	p, err := term.OpenView(scr, 50, 20, m.Width, false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	var copied, focused []string
	owner := true
	v := &sideView{
		p: p, m: m, rows: 20, file: file, now: func() time.Time { return now },
		copy:  func(words string) bool { copied = append(copied, words); return true },
		osc:   func(string) error { t.Error("the terminal was asked to copy, with the clipboard there"); return nil },
		focus: func(pane string) { focused = append(focused, pane) },
		alive: func(pid int) bool { return pid == 4242 && owner },
	}
	shown := func() string { return strings.Join(scr.Lines(), "\n") }
	rowOf := func(piece string) int {
		t.Helper()
		for i, l := range scr.Lines() {
			if strings.Contains(l, piece) {
				return i + 1
			}
		}
		t.Fatalf("the pane does not show %q:\n%s", piece, shown())
		return 0
	}
	if !v.load() {
		t.Fatal("the file was not read")
	}
	v.draw()
	for _, want := range []string{"Artifacts", "✧ next video · pending", "✦ demo video", "http://127.0.0.1:7777/tok/demo.mp4", "~/out/demo.mp4", "Files changed", "click an artifact to copy its address · q closes"} {
		if !strings.Contains(shown(), want) {
			t.Errorf("the pane does not show %q:\n%s", want, shown())
		}
	}
	if rowOf("demo video") > rowOf("next video") {
		t.Errorf("the newest artifact is not at the top:\n%s", shown())
	}

	// A click on the demo's address: it is copied, and the keys go back.
	v.input(term.Mouse{Action: term.MousePress, Button: 1, Col: 8, Row: rowOf("127.0.0.1")})
	if len(copied) != 1 || copied[0] != "http://127.0.0.1:7777/tok/demo.mp4" || len(focused) != 1 || focused[0] != "%7" {
		t.Fatalf("the click copied %q and gave the keys to %q", copied, focused)
	}
	if !strings.Contains(shown(), "Copied the address of “demo video”.") {
		t.Errorf("the pane does not say what was copied:\n%s", shown())
	}
	// A click on what is pending copies nothing, and says why.
	v.input(term.Mouse{Action: term.MousePress, Button: 1, Col: 8, Row: rowOf("next video")})
	if len(copied) != 1 || !strings.Contains(shown(), "is pending: nothing to copy yet") {
		t.Errorf("a click on a pending artifact: copied %q:\n%s", copied, shown())
	}
	// A click on the heading copies nothing.
	v.input(term.Mouse{Action: term.MousePress, Button: 1, Col: 2, Row: rowOf("Artifacts")})
	if len(copied) != 1 {
		t.Errorf("a click on the heading copied %q", copied)
	}

	// The file changes: the pane shows it anew; when it does not, nothing
	// is read.
	if v.load() {
		t.Error("the file was read again though it had not changed")
	}
	f.Artifacts[0] = app.Deliverable{Label: "next video", Path: "/home/jae/out/next.mp4", URL: "http://127.0.0.1:7777/tok/next.mp4"}
	f.Changed = []sideChange{{Path: "/work/main.go", Added: 2}}
	write(f)
	if !v.load() {
		t.Fatal("the changed file was not read")
	}
	v.draw()
	for _, want := range []string{"http://127.0.0.1:7777/tok/next.mp4", "/work/main.go +2 -0"} {
		if !strings.Contains(shown(), want) {
			t.Errorf("after the change the pane does not show %q:\n%s", want, shown())
		}
	}
	if strings.Contains(shown(), "· pending") {
		t.Errorf("the pane still shows the claim:\n%s", shown())
	}

	// It ends at q, and when the gnosh behind it or its file is gone.
	if v.gone() {
		t.Fatal("the pane would end with its gnosh still there")
	}
	if !v.input(term.Key{Code: term.KeyRune, Rune: 'q'}) {
		t.Error("q did not end the pane")
	}
	owner = false
	if !v.gone() {
		t.Error("the pane would go on after its gnosh was gone")
	}
	owner = true
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if !v.gone() {
		t.Error("the pane would go on after its file was gone")
	}
}
