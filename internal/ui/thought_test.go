package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// clickRig is a session in the stand-in for tmux, which takes a click on a
// thought's link when clicks says so, started as the interface starts one.
// raw is what it committed, sequences and all.
func clickRig(t *testing.T, clicks bool, options map[string]string) (*rig, *[]string) {
	t.Helper()
	g := newRig(t, 100, 24, text.NoColor, func(c *controls) { c.info.Executable = "/usr/local/bin/gnosh" })
	g.tmux, g.clicks, g.options = true, clicks, options
	raw := new([]string)
	seen := g.s.onCommit
	g.s.onCommit = func(lines []string) {
		*raw = append(*raw, lines...)
		seen(lines)
	}
	// (As the interface ends a session: no folder of thoughts is left.)
	t.Cleanup(func() {
		if st := g.s.thoughts; st != nil {
			_ = os.RemoveAll(st.dir)
		}
	})
	g.s.startClicks()
	return g, raw
}

// linkOf is the address the committed line that holds words links to, or
// "" for none.
func linkOf(t *testing.T, raw []string, words string) string {
	t.Helper()
	for _, l := range raw {
		if !strings.Contains(seen(l), words) {
			continue
		}
		_, rest, ok := strings.Cut(l, "\x1b]8;;")
		if !ok {
			return ""
		}
		link, _, _ := strings.Cut(rest, "\x1b\\")
		return link
	}
	t.Fatalf("no committed line holds %q", words)
	return ""
}

// In tmux a folded thought's line is a link to the file the thought is
// kept in, which a click opens in a popup of tmux's (Jae, 21 December
// 2026: "i should be able to click on a thought to read it", "it's just
// screen UX"); the line says a click shows it. The file holds the thought,
// what the line said and the session's look; the folder is the person's
// alone, and goes when the session ends.
func TestAThoughtsLineLinksToItInTmux(t *testing.T) {
	g, raw := clickRig(t, true, nil)
	if !g.s.clicks || g.bound != "/usr/local/bin/gnosh" {
		t.Fatalf("tmux was asked to bind %q; clicks %v", g.bound, g.s.clicks)
	}
	g.keys(`"why does it hang" <Enter>`).start()
	g.ev(thought("The port is read twice,\nso the second read blocks."))
	g.wait(6*time.Second).ev(said("It reads the port twice.\n"), replyEnd(core.StopEndTurn))
	g.once("~ thought for 6s · click or Ctrl+O shows it")
	link := linkOf(t, *raw, "thought for 6s")
	path := thoughtAt(link)
	if path == "" || filepath.Base(path) != "0.json" || filepath.Dir(path) != g.s.thoughts.dir {
		t.Fatalf("the line links to %q (the folder is %q)", link, g.s.thoughts.dir)
	}
	f, why := readThought(link)
	if why != "" || f.Text != "The port is read twice,\nso the second read blocks." || f.Head != "thought for 6s" || f.Owner != os.Getpid() {
		t.Fatalf("the thought's file: %+v, %q", f, why)
	}
	if fi, err := os.Stat(g.s.thoughts.dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the folder of thoughts: %v, %v", fi.Mode(), err)
	}
	if want := fmt.Sprintf("%d %s", os.Getpid(), g.s.thoughts.dir); g.options[thoughtsOption] != want {
		t.Errorf("the pane's option is %q, not %q", g.options[thoughtsOption], want)
	}
	// The next thought is a file of its own.
	g.ev(request(2), thought("Now the fix."))
	g.wait(2*time.Second).ev(said("Fixed.\n"), replyEnd(core.StopEndTurn))
	if next := thoughtAt(linkOf(t, *raw, "thought for 2s")); filepath.Base(next) != "1.json" {
		t.Errorf("the second thought's line links to %q", next)
	}
	// The session ends: the folder goes, and so does the pane's option.
	dir := g.s.thoughts.dir
	g.s.dropThoughts()
	if _, err := os.Stat(dir); !os.IsNotExist(err) || g.options[thoughtsOption] != "" {
		t.Errorf("after the end: %v, option %q", err, g.options[thoughtsOption])
	}
	if _, why := readThought(link); !strings.Contains(why, "not kept any more") {
		t.Errorf("a gone thought's popup says %q", why)
	}
}

// Where a click cannot reach gnosh (outside tmux, or where tmux would not
// bind it) the line is as it was: no link, no file, and Ctrl+O shows it.
func TestAThoughtsLineWithoutAClick(t *testing.T) {
	for _, inTmux := range []bool{false, true} {
		g, raw := clickRig(t, false, nil)
		g.tmux = inTmux
		g.keys(`"go" <Enter>`).start()
		g.ev(thought("First I should read the file."))
		g.wait(4*time.Second).ev(said("Done.\n"), replyEnd(core.StopEndTurn))
		g.once("~ thought for 4s · Ctrl+O shows it")
		if link := linkOf(t, *raw, "thought for 4s"); link != "" || g.s.thoughts != nil {
			t.Errorf("in tmux %v: the line links to %q, thoughts %+v", inTmux, link, g.s.thoughts)
		}
	}
}

// gnosh started again in the same process (/restart, /cd, /update) takes
// the pane's folder up, so lines from before still open, and numbers on
// from the last; so does a gnosh after one that is gone. One beside a
// gnosh still there (Ctrl+Z) leaves it, and no gnosh takes up a folder it
// did not make.
func TestRestartKeepsTheThoughts(t *testing.T) {
	g, raw := clickRig(t, true, nil)
	g.keys(`"go" <Enter>`).start()
	g.ev(thought("Before the restart."))
	g.wait(3*time.Second).ev(said("Done.\n"), replyEnd(core.StopEndTurn))
	before := linkOf(t, *raw, "thought for 3s")
	dir := g.s.thoughts.dir
	g.c.relaunch = true
	// (Another gnosh in the pane marked its own meanwhile.)
	g.options[thoughtsOption] = "1 /elsewhere"
	g.s.dropThoughts()
	if _, why := readThought(before); why != "" {
		t.Fatalf("after /restart the thought is gone: %q", why)
	}
	if want := fmt.Sprintf("%d %s", os.Getpid(), dir); g.options[thoughtsOption] != want {
		t.Errorf("before /restart the pane's option is %q, not %q", g.options[thoughtsOption], want)
	}
	owned := func(pid int, dir string) map[string]string {
		return map[string]string{thoughtsOption: fmt.Sprintf("%d %s", pid, dir)}
	}
	again, raw2 := clickRig(t, true, owned(os.Getpid(), dir))
	if again.s.thoughts == nil || again.s.thoughts.dir != dir || again.s.thoughts.next != 1 {
		t.Fatalf("the gnosh started again keeps %+v", again.s.thoughts)
	}
	again.keys(`"go on" <Enter>`).start()
	again.ev(thought("After the restart."))
	again.wait(5*time.Second).ev(said("Done.\n"), replyEnd(core.StopEndTurn))
	if after := thoughtAt(linkOf(t, *raw2, "thought for 5s")); filepath.Base(after) != "1.json" {
		t.Errorf("the thought after /restart is kept as %q", after)
	}
	if beside, _ := clickRig(t, true, owned(os.Getppid(), dir)); beside.s.thoughts != nil {
		t.Errorf("a gnosh took up the folder of one still there: %+v", beside.s.thoughts)
	}
	ended := exec.Command("true")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	if after, _ := clickRig(t, true, owned(ended.Process.Pid, dir)); after.s.thoughts == nil || after.s.thoughts.dir != dir {
		t.Errorf("a gnosh after one that is gone keeps %+v", after.s.thoughts)
	}
	other := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if odd, _ := clickRig(t, true, owned(os.Getpid(), other)); odd.s.thoughts != nil {
		t.Errorf("a gnosh took up %q", other)
	}
}

// A folder taken away meanwhile (a cleaner of the temp folder) is made anew
// at the next thought, whose line still opens it.
func TestAFolderTakenAwayIsMadeAnew(t *testing.T) {
	g, raw := clickRig(t, true, nil)
	g.keys(`"go" <Enter>`).start()
	g.ev(thought("One."))
	g.wait(2*time.Second).ev(said("Done.\n"), replyEnd(core.StopEndTurn))
	first := g.s.thoughts.dir
	if err := os.RemoveAll(first); err != nil {
		t.Fatal(err)
	}
	g.ev(request(2), thought("Two."))
	g.wait(3*time.Second).ev(said("Done.\n"), replyEnd(core.StopEndTurn))
	if f, why := readThought(linkOf(t, *raw, "thought for 3s")); why != "" || f.Text != "Two." || g.s.thoughts.dir == first {
		t.Errorf("after the folder went: %+v %q, folder %q", f, why, g.s.thoughts.dir)
	}
	if want := fmt.Sprintf("%d %s", os.Getpid(), g.s.thoughts.dir); g.options[thoughtsOption] != want {
		t.Errorf("the pane's option is %q, not %q", g.options[thoughtsOption], want)
	}
}

// A link opens only a thought in a folder of gnosh's: a link of another
// kind, a file outside such a folder, a folder others may enter, and a
// link to a folder are all refused, and each says why.
func TestReadThought(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, thoughtsPrefix+"x y")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(thoughtFile{Head: "thought for 2s", Text: "words"})
	if err := os.WriteFile(filepath.Join(dir, "3.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	// (A space in the path is written as %20 in the link: text.Hyperlink.)
	good := thoughtScheme + strings.ReplaceAll(filepath.Join(dir, "3.json"), " ", "%20")
	if f, why := readThought(good); why != "" || f.Text != "words" {
		t.Fatalf("%q: %+v %q", good, f, why)
	}
	open := filepath.Join(base, thoughtsPrefix+"open")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(open, "1.json"), data, 0o600)
	linked := filepath.Join(base, thoughtsPrefix+"linked")
	if err := os.Symlink(dir, linked); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"https://example.com/3.json",
		thoughtScheme + filepath.Join(base, "3.json"),
		thoughtScheme + filepath.Join(dir, "notes.txt"),
		thoughtScheme + filepath.Join(open, "1.json"),
		thoughtScheme + filepath.Join(linked, "3.json"),
		thoughtScheme + "relative/" + thoughtsPrefix + "a/1.json",
		thoughtScheme + dir + "/../" + thoughtsPrefix + "x y/3.json",
		thoughtScheme + filepath.Join(dir, "3.json") + "%2",
	} {
		if f, why := readThought(bad); why == "" {
			t.Errorf("%q was read: %+v", bad, f)
		}
	}
	if _, why := readThought(thoughtScheme + filepath.Join(dir, "4.json")); !strings.Contains(why, "not kept any more") {
		t.Errorf("a thought that is gone: %q", why)
	}
	// A link to a file, inside the folder, is not read through.
	if err := os.Symlink(filepath.Join(dir, "3.json"), filepath.Join(dir, "5.json")); err != nil {
		t.Fatal(err)
	}
	if _, why := readThought(thoughtScheme + filepath.Join(dir, "5.json")); !strings.Contains(why, "not one gnosh wrote") {
		t.Errorf("a link inside the folder: %q", why)
	}
	// A "%" in the path comes back as itself (keepThought writes it %25).
	pct := filepath.Join(base, thoughtsPrefix+"50%41")
	if err := os.Mkdir(pct, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pct, "0.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if f, why := readThought(thoughtScheme + strings.ReplaceAll(filepath.Join(pct, "0.json"), "%", "%25")); why != "" || f.Text != "words" {
		t.Errorf("a path with %%: %+v %q", f, why)
	}
}

// The popup shows what the line in the chat said, when, and the thought,
// at the popup's width; or why there is no thought.
func TestThoughtPage(t *testing.T) {
	th := DefaultTheme(text.NoColor)
	var m text.Metrics
	when := time.Date(2026, 12, 21, 14, 5, 9, 0, time.Local)
	f := thoughtFile{Head: "thought for 6s, stopped", When: when, Text: "The port is read twice,\n\nso the second read blocks."}
	got := strings.Join(thoughtPage(&th, m, f, "", 60), "\n")
	for _, want := range []string{"~ thought for 6s, stopped · Mon 21 Dec 14:05:09", "~ The port is read twice,", "  so the second read blocks."} {
		if !strings.Contains(got, want) {
			t.Errorf("the page lacks %q:\n%s", want, got)
		}
	}
	if got := strings.Join(thoughtPage(&th, m, thoughtFile{}, "That thought is not kept any more.", 60), "\n"); !strings.Contains(got, "not kept any more") {
		t.Errorf("a missing thought's page: %q", got)
	}
}

// tmux's version says what the click can do: from 3.4 a click on the
// screen, from 3.6 also scrolled back.
func TestTmuxRelease(t *testing.T) {
	for _, c := range []struct {
		version      string
		major, minor int
		ok           bool
	}{
		{"3.4", 3, 4, true}, {"3.5a", 3, 5, true}, {"3.6b", 3, 6, true}, {"next-3.6", 3, 6, true},
		{"master", 3, 6, true}, {"openbsd-7.6", 3, 4, true}, {"openbsd-7.4", 0, 0, false},
		{"3.3a", 3, 3, true}, {"", 0, 0, false}, {"weird", 0, 0, false},
	} {
		major, minor, ok := tmuxRelease(c.version)
		if major != c.major || minor != c.minor || ok != c.ok {
			t.Errorf("%q: %d.%d %v", c.version, major, minor, ok)
		}
	}
	if got := tmuxColour(text.RGB(0x9D, 0x5C, 0xFF)); got != "#9d5cff" {
		t.Errorf("a colour of 24 bits is %q to tmux", got)
	}
	if got := tmuxColour(text.Magenta); got != "colour5" {
		t.Errorf("magenta is %q to tmux", got)
	}
}
