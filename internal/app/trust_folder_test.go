package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/trust"
)

// inItsPlace deletes the world's project folder and makes another there, one
// with the number the old one had where the file system gives it again
// (ext4 does). It skips the test where the system does not say when a
// folder was made, which is then all that tells the two apart.
func inItsPlace(t *testing.T, w *apptest.World) {
	t.Helper()
	was, err := trust.MarkOf(w.Dir)
	if err != nil || was.Made.IsZero() {
		t.Skip("this file system does not say when a folder was made")
	}
	if err := os.RemoveAll(w.Dir); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond) // (the clock of a file system ticks every few)
	for i := range 200 {
		if err := os.Mkdir(w.Dir, 0o755); err != nil {
			t.Fatal(err)
		}
		now, err := trust.MarkOf(w.Dir)
		if err != nil || now.Inode == was.Inode || i == 199 {
			return
		}
		// Another number: put away, so that the next folder has the next.
		if err := os.Rename(w.Dir, filepath.Join(w.Root, "tmp", fmt.Sprint("aside", now.Inode))); err != nil {
			t.Fatal(err)
		}
	}
}

// Another project put where a trusted one was deleted is not trusted: its
// hook does not run, and whoever starts gnosh there, or moves there with /cd,
// is asked, and told why a folder they trusted is asked about again.
func TestAProjectPutInATrustedOnesPlace(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."})
	ran := filepath.Join(w.Home, "ran")
	hook := `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "touch ` + ran + `"}]}]}}` + "\n"
	w.Write("gnosh.json", hook)
	run(t, w, "trust").wantCode(t, 0)
	run(t, w, "-p", "hi").wantCode(t, 0)
	if _, err := os.Stat(ran); err != nil {
		t.Fatal("the hook of the trusted project did not run")
	}
	if err := os.Remove(ran); err != nil {
		t.Fatal(err)
	}

	inItsPlace(t, w)
	w.Write("gnosh.json", hook)
	has(t, "a run's warnings", run(t, w, "-p", "hi").wantCode(t, 0).err, "is not trusted")
	s := sit(t, w)
	s.see("Do you trust the files in this folder?")
	s.see("is not the one you trusted")
	s.typeLine("1")
	s.see("Type a prompt and Enter.")
	s.typeLine("/exit")
	s.exit()
	s = sitWith(t, w, func(o *Options) { o.Relaunch = func(_, _ []string) error { return os.ErrPermission } }, "--cwd", w.Root)
	s.see("Type a prompt and Enter.")
	s.typeLine("/cd " + w.Dir)
	s.see("is not the one you trusted")
	s.typeLine("1")
	s.see("the session stays in " + w.Root)
	s.typeLine("/exit")
	s.exit()
	if _, err := os.Stat(ran); err == nil {
		t.Error("the hook of another project ran, in the place of the one that was trusted")
	}
}
