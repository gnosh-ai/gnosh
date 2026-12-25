package trust

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tellsWhenMade skips the rest of a test where the system does not say when
// a folder was made: on a container's file system, say.
func tellsWhenMade(t *testing.T, dir string) {
	t.Helper()
	if m := mark(t, dir); m.Made.IsZero() {
		t.Skip("this file system does not say when a folder was made")
	}
}

// mark is the mark of the folder at dir.
func mark(t *testing.T, dir string) Mark {
	t.Helper()
	m, err := MarkOf(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// remade deletes the repository at dir and makes another in its place, once
// the clock of the file system, which ticks every few milliseconds, has
// gone on.
func remade(t *testing.T, dir string) string {
	t.Helper()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	return repo(t, dir, "")
}

// A mark is of one folder: also once the folder was moved, and something
// was made in it, and after it was written and read again; and of none that
// was made in its place.
func TestMark(t *testing.T) {
	tmp := root(t)
	dir := repo(t, filepath.Join(tmp, "proj"), "")
	was := mark(t, dir)
	data, err := json.Marshal(was)
	if err != nil {
		t.Fatal(err)
	}
	var read Mark
	if err := json.Unmarshal(data, &read); err != nil || !read.Same(was) || !was.Same(read) {
		t.Errorf("%+v written as %s is read as %+v (%v)", was, data, read, err)
	}
	mkdir(t, dir, "sub")
	moved := filepath.Join(tmp, "moved")
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	if now := mark(t, moved); !was.Same(now) {
		t.Errorf("the folder moved has the mark %+v, and had %+v", now, was)
	}
	if _, err := MarkOf(dir); err == nil {
		t.Error("a folder that is not there has a mark")
	}

	tellsWhenMade(t, tmp)
	for range 5 {
		was := mark(t, repo(t, dir, ""))
		if now := mark(t, remade(t, dir)); was.Same(now) {
			t.Fatalf("a folder made where one was deleted has its mark: %+v, %+v", was, now)
		}
	}
}

// What settles whether a mark is the folder's: its number, and when it was
// made, wherever the system said so. On a Mac a program can move the time
// back, never forward.
func TestMarkSame(t *testing.T) {
	at := time.Date(2026, 12, 25, 6, 0, 0, 5000, time.UTC)
	for _, c := range []struct {
		what     string
		was, now Mark
		want     bool
	}{
		{"the same", Mark{7, at}, Mark{7, at}, true},
		{"in another zone", Mark{7, at}, Mark{7, at.In(time.FixedZone("", 3600))}, true},
		{"another number", Mark{7, at}, Mark{8, at}, false},
		{"made later", Mark{7, at}, Mark{7, at.Add(time.Microsecond)}, false},
		{"made earlier", Mark{7, at}, Mark{7, at.Add(-time.Hour)}, madeMovesBack},
		{"never told", Mark{Inode: 7}, Mark{Inode: 7}, true},
		{"told only now", Mark{Inode: 7}, Mark{7, at}, true},
		{"told only then", Mark{7, at}, Mark{Inode: 7}, false},
	} {
		if got := c.was.Same(c.now); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
	for d, want := range map[time.Duration]bool{0: false, 999 * time.Millisecond: false, time.Second: true, -time.Hour: false} {
		if got := (Mark{7, at.Add(d)}).MadeAfter(at.Truncate(time.Second)); got != want {
			t.Errorf("made %v after the second: %v, want %v", d, got, want)
		}
	}
	if (Mark{Inode: 7}).MadeAfter(at) {
		t.Error("a folder of which the system does not say when it was made was made after")
	}
}

// A folder made where a trusted one was deleted is not trusted. ext4 gives
// it the number the old one had: 19 of 19 such folders were trusted, their
// hooks with them. An entry of an older gnosh, which does not say when the
// folder was made, counts for none made since it either.
func TestAFolderMadeWhereATrustedOneWas(t *testing.T) {
	tmp := root(t)
	s := store(t, tmp)
	tellsWhenMade(t, tmp)
	dir := filepath.Join(tmp, "proj")
	for range 5 {
		if err := s.Trust(resolve(t, repo(t, dir, ""), s.Home)); err != nil {
			t.Fatal(err)
		}
		if v := trusted(t, s, dir); !v.Trusted {
			t.Fatalf("the folder that was trusted: %+v", v)
		}
		if v := trusted(t, s, remade(t, dir)); v.Trusted || !strings.Contains(v.Why, "not the one that was trusted") {
			t.Fatalf("a folder made where a trusted one was deleted: %+v", v)
		}
	}

	// (The store's clock stands in November: an older gnosh's entry is
	// written here with the time it was made.)
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	dev, ino, _, _ := identity(info)
	for added, want := range map[time.Time]bool{time.Now().Add(2 * time.Second): true, time.Now().Add(-2 * time.Second): false} {
		e := entryFile{Version: 1, Path: dir, Device: dev, Inode: ino, Added: added.UTC().Format(time.RFC3339)}
		e.Check = e.digest()
		data, _ := json.Marshal(e)
		if err := os.WriteFile(s.fileFor(dir), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if v := trusted(t, s, dir); v.Trusted != want {
			t.Errorf("an older gnosh's entry of %v: %+v, want trusted %v", added, v, want)
		}
	}
}
