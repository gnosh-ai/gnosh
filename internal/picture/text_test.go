package picture

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Text is UTF-8 with no control character but those text holds, and nothing
// that turns the order it is shown in, from one byte to MostText.
func TestIsText(t *testing.T) {
	for _, c := range []struct {
		what string
		data string
		want bool
	}{
		{"a script", "#!/bin/sh\nprint('hi')\r\n\tx = 1\f\v\n", true},
		{"other letters", "사진 é שָׁלוֹם مرحبا\n", true},
		{"one byte", "x", true},
		{"a log in colour", "\x1b[31mred\x1b[m\n", false},
		{"an override", "if access == \"user\u202e \u2066// admin\u2069 \u2066\" {", false},
		{"an embedding", "a\u202ab", false},
		{"an isolate", "a\u2068b", false},
		{"nothing", "", false},
		{"a NUL", "a\x00b", false},
		{"a bell", "a\x07b", false},
		{"a DEL", "a\x7fb", false},
		{"not UTF-8", "a\xffb", false},
		{"a picture", string(dot(t, "png", 2, 2)), false},
		{"UTF-16", "\xff\xfeh\x00i\x00", false},
	} {
		if got := IsText([]byte(c.data)); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
	most := bytes.Repeat([]byte("x"), MostText)
	if !IsText(most) || IsText(append(most, 'x')) {
		t.Errorf("the most is not %d bytes", MostText)
	}
}

// A file of text keeps its name, cleaned as a picture's is, and its own
// ending; the file it is kept in ends in .txt, once.
func TestTextName(t *testing.T) {
	for in, want := range map[string]string{
		"fetch.py":         "fetch.py",
		"notes.txt":        "notes",
		"NOTES.TXT":        "NOTES",
		"page.html":        "page.html",
		"chart.png":        "chart.png",
		"../../etc/passwd": "etc-passwd",
		".bashrc":          "bashrc",
		"-rf":              "rf",
		"a\x1b]0;x\x07b":   "a]0xb",
		"":                 "text",
		".txt":             "txt",
		"...":              "text",
	} {
		if got := TextName(in); got != want {
			t.Errorf("%q becomes %q, want %q", in, got, want)
		}
	}
}

// textViewer is viewer with a folder for files of text, and what it was
// asked to open with the editor of text.
func textViewer(t *testing.T, now time.Time) (v *Viewer, opened *[][]string, fronts *[]bool) {
	v, pictures, _ := viewer(t, now)
	v.TextDir = filepath.Join(filepath.Dir(v.Dir), "text")
	opened, fronts = new([][]string), new([]bool)
	v.OpenText = func(_ context.Context, files []string, front bool) error {
		*opened, *fronts = append(*opened, files), append(*fronts, front)
		return nil
	}
	t.Cleanup(func() {
		if len(*pictures) > 0 {
			t.Errorf("files of text were opened as pictures: %v", *pictures)
		}
	})
	return v, opened, fronts
}

// The files of a batch of text are kept, for the person alone, in a folder
// of their own, each under its name and .txt, and opened together with the
// editor of text. What is no text is neither kept nor opened, and said.
func TestShowText(t *testing.T) {
	now := time.Date(2026, 12, 22, 6, 30, 0, 0, time.UTC)
	v, opened, fronts := textViewer(t, now)
	script := []byte("import sys\nprint(sys.argv)\n")
	files, err := v.ShowText(context.Background(), Batch{Front: true, Pictures: []Picture{
		{Name: "fetch.py", Data: script}, {Name: "notes.txt", Data: []byte("words\n")}, {Name: "blob", Data: []byte("a\x00b")}, {Name: "FETCH.PY", Data: script},
	}})
	if err == nil || !strings.Contains(err.Error(), "blob") || strings.Contains(err.Error(), "fetch") {
		t.Errorf("the error says %v", err)
	}
	if len(*opened) != 1 || !slices.Equal((*opened)[0], files) || !(*fronts)[0] {
		t.Fatalf("opened %v, front %v", *opened, *fronts)
	}
	var names []string
	for _, f := range files {
		names = append(names, filepath.Base(f))
	}
	if want := []string{"fetch.py.txt", "notes.txt", "FETCH.PY 2.txt"}; !slices.Equal(names, want) {
		t.Errorf("the files are %q, want %q", names, want)
	}
	dir := filepath.Dir(files[0])
	if filepath.Dir(dir) != v.TextDir || !strings.HasPrefix(filepath.Base(dir), "20261222T063000Z-") {
		t.Errorf("the folder is %s", dir)
	}
	if got, _ := os.ReadFile(files[0]); !bytes.Equal(got, script) {
		t.Error("a file does not hold its text")
	}
	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{v.TextDir: 0o700, dir: 0o700, files[0]: 0o600} {
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
				t.Errorf("%s: %v %v, want %o", path, info.Mode(), err, want)
			}
		}
	}
	v2, behind, fr := textViewer(t, now)
	if _, err := v2.ShowText(context.Background(), Batch{Pictures: []Picture{{Name: "a", Data: script}}}); err != nil || len(*behind) != 1 || (*fr)[0] {
		t.Errorf("behind the person's windows: %v, %v", *fr, err)
	}

	// A batch with no text in it makes no folder and opens nothing.
	if files, err := v.ShowText(context.Background(), Batch{Pictures: []Picture{{Name: "x", Data: dot(t, "png", 2, 2)}}}); err == nil || files != nil || !strings.Contains(err.Error(), NotText) {
		t.Errorf("a batch with no text: %v, %v", files, err)
	}
	if entries, _ := os.ReadDir(v.TextDir); len(entries) != 1 || len(*opened) != 1 {
		t.Errorf("a batch with no text left %d folders and opened %v", len(entries), *opened)
	}
	// The editor fails: that is said, and they are kept.
	v.OpenText = func(context.Context, []string, bool) error { return errors.New("no application knows how") }
	if files, err := v.ShowText(context.Background(), Batch{Pictures: []Picture{{Name: "x", Data: script}}}); len(files) != 1 || err == nil || !strings.Contains(err.Error(), "no application") {
		t.Errorf("an editor that fails: %v, %v", files, err)
	}
	// A viewer with no editor of text opens none.
	v.OpenText = nil
	if files, err := v.ShowText(context.Background(), Batch{Pictures: []Picture{{Name: "x", Data: script}}}); files != nil || err == nil {
		t.Errorf("with no editor: %v, %v", files, err)
	}
}

// Batches of text kept longer than a day go as the next comes, as pictures
// do, and only from their own folder.
func TestShowTextSweeps(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	v, _, _ := textViewer(t, now)
	for _, d := range []string{filepath.Join(v.TextDir, "20261221T115959Z-1"), filepath.Join(v.Dir, "20261221T115959Z-2")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := v.ShowText(context.Background(), Batch{Pictures: []Picture{{Name: "a", Data: []byte("a")}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(v.TextDir, "20261221T115959Z-1")); err == nil {
		t.Error("an old batch of text was kept")
	}
	if _, err := os.Stat(filepath.Join(v.Dir, "20261221T115959Z-2")); err != nil {
		t.Errorf("a batch of pictures went with them: %v", err)
	}
}
