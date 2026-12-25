package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/trust"
)

// A project's instruction file that brings in a file from outside the
// project has the person asked, once for the project, as Claude Code asks:
// a yes loads it, in this session and the next ones, which are not asked
// again; the places keys are kept stay out all the same.
func TestOutsideImportsAreAskedOnce(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."})
	w.Write(w.Home+"/shared/notes.md", "Prefer tabs, from the shared notes.\n")
	w.Write(w.Home+"/.ssh/id_test", "KEY-SECRET-9\n")
	w.Write("AGENTS.md", "Read @~/shared/notes.md and @~/.ssh/id_test.\n")
	s := sit(t, w)
	s.see("Load files from outside the project?")
	s.see("~/shared/notes.md")
	s.typeLine("1")
	s.see("Type a prompt and Enter.")
	s.typeLine("hi")
	s.see("One.")
	s.typeLine("/exit")
	s.exit()
	first := string(w.Model.Requests()[0].Body)
	has(t, "the first request", first, "Prefer tabs, from the shared notes.")
	hasNot(t, "the first request", first, "KEY-SECRET-9")
	// (The key is not offered in the question either.)
	out := s.out.String()
	if i, j := strings.Index(out, "Load files"), strings.Index(out, "1. Yes"); i < 0 || j < i || strings.Contains(out[i:j], "id_test") {
		t.Errorf("the question:\n%s", out)
	}

	s = sit(t, w)
	s.see("Type a prompt and Enter.")
	s.typeLine("hi again")
	s.see("Two.")
	s.typeLine("/exit")
	s.exit()
	if strings.Count(s.out.String(), "Load files from outside the project?") != 0 {
		t.Error("the question was put again")
	}
	has(t, "the next session's request", string(w.Model.Requests()[1].Body), "Prefer tabs, from the shared notes.")
}

// A no leaves the files out, and is not asked again or warned of at each
// start; a run nobody attends loads them only after a yes.
func TestOutsideImportsLeftOut(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."})
	w.Write(w.Home+"/shared/notes.md", "Prefer tabs, from the shared notes.\n")
	w.Write("AGENTS.md", "Read @~/shared/notes.md.\n")
	r := run(t, w, "-p", "hi").wantCode(t, 0)
	has(t, "a run's warning", r.err, "outside the project")
	hasNot(t, "a run's request", string(w.Model.Requests()[0].Body), "from the shared notes")

	s := sit(t, w)
	s.see("Load files from outside the project?")
	s.typeLine("2")
	s.see("Type a prompt and Enter.")
	s.typeLine("hi")
	s.see("Two.")
	s.typeLine("/exit")
	s.exit()
	hasNot(t, "the request after a no", string(w.Model.Requests()[1].Body), "from the shared notes")

	w.Model.Add(apptest.Reply{Text: "Three."})
	r = run(t, w, "-p", "hi").wantCode(t, 0)
	hasNot(t, "a run's warnings after a no", r.err, "outside the project")
}

// The answer is kept whole, for the person alone: the next one takes its
// place with nothing left beside it, and one that cannot be kept leaves
// what was there, and is said.
func TestTheAnswerOnImportsIsKeptWhole(t *testing.T) {
	root := t.TempDir()
	l := &live{p: &program{now: time.Now}, cfg: &config.Config{}, st: &startup{folder: trust.Folder{Key: root}}}
	l.cfg.Paths.StateDir, l.cfg.Paths.ProjectRoot = t.TempDir(), root
	path := l.importsFile()
	for _, allow := range []bool{true, false} {
		if err := l.keepOutsideImports(allow); err != nil {
			t.Fatal(err)
		}
		if got, answered := l.outsideImports(); !answered || got != allow {
			t.Errorf("the answer %v reads back as %v (answered: %v)", allow, got, answered)
		}
		aloneIn(t, path, 0o600)
	}
	inTheWay(t, path)
	if err := l.keepOutsideImports(true); err == nil {
		t.Error("an answer that could not be kept was taken for kept")
	}
	stillInTheWay(t, path)
}

// The answer is for the project's folder as it was then: not for another
// put in its place, which had it by the path alone; but a repository's work
// tree has it each time it is made.
func TestTheAnswerOnImportsIsForThatFolder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	l := &live{p: &program{now: time.Now}, cfg: &config.Config{}, st: &startup{folder: trust.Folder{Key: root}}}
	l.cfg.Paths.StateDir, l.cfg.Paths.ProjectRoot = t.TempDir(), root
	again := func() {
		t.Helper()
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond) // (the clock of a file system ticks every few)
		if err := os.Mkdir(root, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	again()
	if m, err := trust.MarkOf(root); err != nil || m.Made.IsZero() {
		t.Skip("this file system does not say when a folder was made")
	}
	for range 5 {
		if err := l.keepOutsideImports(true); err != nil {
			t.Fatal(err)
		}
		if allow, answered := l.outsideImports(); !allow || !answered {
			t.Fatal("the answer does not count for the folder it was given for")
		}
		again()
		if _, answered := l.outsideImports(); answered {
			t.Fatal("a folder put in the place of another has the answer that was given for that one")
		}
	}
	// One without a mark, as gnosh kept them until December 2026, counts for a
	// folder that was there then, and from there on for that one alone.
	old := func(when time.Time) {
		t.Helper()
		data := `{"version":1,"project":"` + root + `","allow":true,"when":"` + when.UTC().Format(time.RFC3339) + `"}`
		if err := os.WriteFile(l.importsFile(), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old(time.Now().Add(-2 * time.Second))
	if _, answered := l.outsideImports(); answered {
		t.Error("an answer without a mark counts for a folder made after it")
	}
	old(time.Now().Add(time.Hour))
	if allow, answered := l.outsideImports(); !allow || !answered {
		t.Error("an answer without a mark does not count for the folder that was there then")
	}
	again()
	if _, answered := l.outsideImports(); answered {
		t.Error("an answer without a mark counts for a second folder")
	}
	l.st.folder.Key = t.TempDir()
	if err := l.keepOutsideImports(true); err != nil {
		t.Fatal(err)
	}
	again()
	if allow, answered := l.outsideImports(); !allow || !answered {
		t.Error("the answer for a repository's work tree is gone once the tree is made again")
	}
}
