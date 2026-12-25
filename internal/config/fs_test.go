package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A file is replaced whole, with just the mode it is given, and nothing is
// left beside it; a link in its place is replaced, not written through. A
// write that fails, at its end (the rename is refused) or at its start (no
// temporary file can be made), leaves what was there as it was, and no
// temporary file.
func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	holds := func(when string, want ...string) {
		t.Helper()
		list, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range list {
			names = append(names, e.Name())
		}
		if strings.Join(names, " ") != strings.Join(want, " ") {
			t.Errorf("%s the folder holds %q, want %q", when, names, want)
		}
	}
	is := func(when, path, content string, mode fs.FileMode) {
		t.Helper()
		if data, err := os.ReadFile(path); err != nil || string(data) != content {
			t.Errorf("%s the file holds %q (%v), want %q", when, data, err, content)
		}
		if info, err := os.Lstat(path); err != nil {
			t.Error(err)
		} else if info.Mode() != mode {
			t.Errorf("%s the file is %v, want %v", when, info.Mode(), mode)
		}
	}
	path := filepath.Join(dir, "kept.json")
	for _, c := range []struct {
		content string
		mode    fs.FileMode
	}{
		{"one, and longer than the next\n", 0o666}, // (whatever the umask)
		{"", 0o755 | fs.ModeSetuid},
		{"three\n", 0o600},
	} {
		if err := WriteFileAtomic(path, []byte(c.content), c.mode); err != nil {
			t.Fatal(err)
		}
		is("written,", path, c.content, c.mode)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(link, []byte("a link's\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	is("written over a link,", link, "a link's\n", 0o600)
	is("where the link led,", path, "three\n", 0o600)
	holds("after these,", "kept.json", "link.json")

	// A folder in the file's place: the rename is refused.
	folder := filepath.Join(dir, "folder.json")
	if err := os.MkdirAll(filepath.Join(folder, "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(folder, []byte("new\n"), 0o600); err == nil {
		t.Error("a folder was replaced by a file")
	}
	if _, err := os.Stat(filepath.Join(folder, "inside")); err != nil {
		t.Errorf("the folder is not as it was: %v", err)
	}
	holds("after a rename refused,", "folder.json", "kept.json", "link.json")

	// The longest name a file may have, which a temporary file's beside it
	// would pass.
	name := strings.Repeat("n", 255)
	long := filepath.Join(dir, name)
	if err := os.WriteFile(long, []byte("old\n"), 0o600); err != nil {
		t.Skip("a name of 255 bytes is not taken here: ", err)
	}
	if err := WriteFileAtomic(long, []byte("new\n"), 0o644); err == nil {
		t.Error("a temporary file was made under a name too long for one")
	}
	is("after a write that failed,", long, "old\n", 0o600)
	holds("with no temporary file to be made,", "folder.json", "kept.json", "link.json", name)
}
