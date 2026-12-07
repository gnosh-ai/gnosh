package instructions

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
)

// A session that was given its instruction files at the start is told of
// each way they differ once they are read again: a file that grew at its
// end by what was added, a file edited elsewhere whole, a new file whole,
// and a file that went by its name alone. A file saved again with the
// same text is nothing to tell.
func TestChangesAfterReload(t *testing.T) {
	fsys := tree(map[string]string{
		"/home/ana/GNOSH.md":      "Be brief.\n",
		"/home/ana/rules/tone.md": "Plain words.\n",
		"/home/ana/rules/gone.md": "Deploy by hand.\n",
		"/p/GNOSH.md":             "Tests live in ./tests.\n",
		"/p/CLAUDE.local.md":      "My notes.\n",
		"/p/sub/GNOSH.md":         "A folder nobody works in.\n",
		"/p/sub/x":                "",
	})
	o := Options{
		Cwd:          "/p",
		UserFiles:    []string{"/home/ana/GNOSH.md", "/home/ana/rules"},
		ProjectNames: []string{"GNOSH.md"},
		LocalNames:   []string{"CLAUDE.local.md"},
		Trusted:      true,
		FS:           fsys,
	}
	ctx := context.Background()
	file := func(content string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(content), Mode: 0o644, ModTime: t0.Add(1)}
	}
	s := load(t, o)
	touch(s, "/p/sub/x") // a late file is in the list, and is no part of this
	before := s.Files()
	if got := Changes(before, before); got != nil {
		t.Fatalf("nothing changed, and Changes says %+v", got)
	}

	fsys["home/ana/GNOSH.md"] = file("Be brief.\n\n# The site\n\nNever restart it by hand.\n")      // grew at its end
	fsys["home/ana/rules/tone.md"] = file("Plain words, and short ones.\n")                         // edited
	delete(fsys, "home/ana/rules/gone.md")                                                          // removed
	fsys["home/ana/rules/new.md"] = file("=== not a header ===\nSeed only with the seed script.\n") // new
	fsys["p/GNOSH.md"] = file("Tests live in ./tests.\n")                                           // saved again, same text
	fsys["p/CLAUDE.local.md"] = file("\n \n")                                                       // emptied

	if len(s.Changed(ctx)) == 0 {
		t.Fatal("Changed sees none of it")
	}
	if _, err := s.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	got := Changes(before, s.Files())
	type row struct {
		kind     ChangeKind
		path     string
		appended bool
	}
	var rows []row
	for _, c := range got {
		rows = append(rows, row{c.Kind, c.File.Path, c.Appended != ""})
	}
	want := []row{
		{ChangeEdited, "/home/ana/GNOSH.md", true},
		{ChangeAdded, "/home/ana/rules/new.md", false},
		{ChangeEdited, "/home/ana/rules/tone.md", false},
		{ChangeRemoved, "/home/ana/rules/gone.md", false},
		{ChangeRemoved, "/p/CLAUDE.local.md", false},
	}
	if len(rows) != len(want) {
		t.Fatalf("Changes: %+v\nwant: %+v", rows, want)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("change %d: %+v, want %+v", i, rows[i], want[i])
		}
	}

	text := RenderChanges(got)
	for _, has := range []string{
		"Changed standing instructions\n",
		// what was added, not the file's old text
		"\n=== /home/ana/GNOSH.md (the person's own instructions, for every project) ===\n# The site\n\nNever restart it by hand.\n" + appendedNote + "\n",
		// a new file whole, its own header-shaped line guarded as in Render
		"\n=== /home/ana/rules/new.md (one of the person's own rules, for every project) ===\n\\=== not a header ===\nSeed only with the seed script.\n" + addedNote + "\n",
		"\n=== /home/ana/rules/tone.md (one of the person's own rules, for every project) ===\nPlain words, and short ones.\n" + editedNote + "\n",
		"\n=== /home/ana/rules/gone.md (one of the person's own rules, for every project) ===\n" + removedNote + "\n",
		"\n=== /p/CLAUDE.local.md (the person's private notes on this project) ===\n" + removedNote + "\n",
	} {
		if !strings.Contains(text, has) {
			t.Errorf("RenderChanges lacks %q in:\n%s", has, text)
		}
	}
	for _, hasNot := range []string{"Be brief.", "Deploy by hand.", "My notes.", "Tests live in", "nobody works in"} {
		if strings.Contains(text, hasNot) {
			t.Errorf("RenderChanges holds %q, which did not change or is gone:\n%s", hasNot, text)
		}
	}
	if got := RenderChanges(nil); got != "" {
		t.Errorf("no change: %q", got)
	}
}

// Block is what Render and RenderFiles give of one file, so that a
// conversation can be asked whether it holds the file as it is now.
func TestBlockIsWhatRenderGives(t *testing.T) {
	s := load(t, renderOptions())
	text := s.Render()
	n := 0
	for _, f := range s.Files() {
		b := Block(f)
		if b == "" {
			continue
		}
		n++
		if !strings.Contains(text, b) {
			t.Errorf("Render does not hold the block of %s:\n%s", f.Path, b)
		}
		if !strings.HasPrefix(b, Shown(f)) {
			t.Errorf("the block of %s does not begin as Shown says: %q", f.Path, b)
		}
	}
	if n == 0 {
		t.Fatal("no file had a block")
	}
	if got := Block(File{Path: "/p/empty.md", Text: " \n"}); got != "" {
		t.Errorf("an empty file's block: %q", got)
	}
}

// Holds tells a conversation that holds a file as it is from one that
// holds more of it, or less: a file that lost its last lines is not held
// by the text it begins like.
func TestHolds(t *testing.T) {
	a := File{Path: "/p/GNOSH.md", Text: "First rule.\nSecond rule.\n"}
	shorter := File{Path: "/p/GNOSH.md", Text: "First rule.\n"}
	b := File{Path: "/p/rules/b.md", Kind: KindRule, Text: "Third rule.\n[A line in brackets.]\n"}
	const end = "</end>"
	start := strings.TrimSpace(render(startIntro, []File{a, b})) + end
	for _, c := range []struct {
		what string
		text string
		f    File
		want bool
	}{
		{"a file followed by another", start, a, true},
		{"the last file, before the closing mark", start, b, true},
		{"a file that lost its last line", start, shorter, false},
		{"a file that is not there", start, File{Path: "/p/other.md", Text: "First rule.\n"}, false},
		{"a file given whole as a change", RenderChanges([]Change{{Kind: ChangeEdited, File: a}}), a, true},
		{"a file given by what was added to it", RenderChanges([]Change{{Kind: ChangeEdited, File: a, Appended: "Second rule."}}), a, false},
		{"the last file with lines lost, where its next line was in brackets", start, File{Path: "/p/rules/b.md", Kind: KindRule, Text: "Third rule.\n"}, false},
		{"no text", "", a, false},
	} {
		if got := Holds(c.text, Block(c.f), end); got != c.want {
			t.Errorf("%s: Holds says %v, want %v", c.what, got, c.want)
		}
	}
}
