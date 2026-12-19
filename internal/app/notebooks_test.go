package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// NotebookEdit is offered only in a project that holds a notebook
// (spec/DECISIONS.md item 462): a run in a folder with none has no such
// tool, the same folder with a notebook in it has it, and so does a run
// whose --tools list names it.
func TestNotebookEditOnlyWithNotebooks(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "ok"}, apptest.Reply{Text: "ok"}, apptest.Reply{Text: "ok"})
	offered := func(n int) bool {
		return strings.Contains(string(w.Model.Requests()[n].Body), `"NotebookEdit"`)
	}
	run(t, w, "-p", "hi").wantCode(t, 0)
	if offered(0) {
		t.Error("a project with no notebook was offered NotebookEdit")
	}
	run(t, w, "--tools", "Read,NotebookEdit", "-p", "hi").wantCode(t, 0)
	if !offered(1) {
		t.Error("a --tools list that names NotebookEdit did not get it")
	}
	w.Write(filepath.Join(w.Dir, "analysis", "plot.ipynb"), `{"cells": [], "metadata": {}, "nbformat": 4, "nbformat_minor": 5}`)
	run(t, w, "-p", "hi").wantCode(t, 0)
	if !offered(2) {
		t.Error("a project with a notebook was not offered NotebookEdit")
	}
}

func TestHasNotebook(t *testing.T) {
	file := func(t *testing.T, dir, name string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name  string
		files []string
		want  bool
	}{
		{"none", []string{"main.go", "docs/readme.md"}, false},
		{"deep", []string{"main.go", "a/b/c/plot.ipynb"}, true},
		{"only where gnosh never looks", []string{".git/x.ipynb", "node_modules/p/y.ipynb", "vendor/z.ipynb", "__pycache__/w.ipynb"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range c.files {
				file(t, dir, f)
			}
			if got := hasNotebook(dir); got != c.want {
				t.Errorf("hasNotebook = %v, want %v", got, c.want)
			}
		})
	}
	if !hasNotebook("") {
		t.Error("with no project folder, the tool did not stay")
	}
	t.Run("too many to look at", func(t *testing.T) {
		old := notebookLook
		notebookLook = 3
		defer func() { notebookLook = old }()
		dir := t.TempDir()
		for _, f := range []string{"a.go", "b.go", "c.go", "d.go", "e.go"} {
			file(t, dir, f)
		}
		if !hasNotebook(dir) {
			t.Error("a look that ran out said no; where gnosh cannot tell, the tool stays")
		}
	})
}
