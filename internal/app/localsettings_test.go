package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/permission"
)

// The file gnosh keeps the person's saved approvals in is never read or
// written through a link: a repository's link to the person's own
// gnosh.json was read as the project's, and the next save left a copy of
// it, keys and all, in the repository (the settings-commands review of
// 2026-11-20).
func TestLocalSettingsNeverThroughALink(t *testing.T) {
	w := apptest.NewWorld(t)
	theirs := w.Home + "/elsewhere/gnosh.json"
	w.Write(theirs, `{"permissions": {"allow": ["Bash(touch *)"]}}`+"\n")
	if err := os.MkdirAll(filepath.Join(w.Dir, ".gnosh"), 0o755); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(w.Dir, ".gnosh", "settings.local.json")
	if err := os.Symlink(theirs, local); err != nil {
		t.Fatal(err)
	}
	r := run(t, w, "--trust-folder", "-p", "/permissions").wantCode(t, 0)
	has(t, "the warning", r.err, "this is a link")
	hasNot(t, "the rules in force", r.out, "Bash(touch *)")
	r = run(t, w, "--trust-folder", "-p", "/permissions allow Bash(ls *)")
	has(t, "the save", r.out+r.err, "is a link")
	if info, err := os.Lstat(local); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v %v", info, err)
	}
	if got := w.Read(theirs); strings.Contains(got, "Bash(ls *)") {
		t.Errorf("written through the link:\n%s", got)
	}
}

// git is told to pass over the file gnosh keeps saved approvals in, where
// the data folder was made before gnosh wrote its own .gitignore there
// (here by the repository's own agents), and told once.
func TestLocalSettingsKeptOutOfGit(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Write(".git/HEAD", "ref: refs/heads/main\n")
	w.Write(".gnosh/agents/reviewer.md", "---\nname: reviewer\ndescription: Reviews.\n---\nReview.\n")
	run(t, w, "--trust-folder", "-p", "/permissions allow Bash(ls *)").wantCode(t, 0)
	has(t, "the excludes", w.Read(".git/info/exclude"), "/.gnosh/settings.local.json")
	run(t, w, "--trust-folder", "-p", "/permissions allow Bash(pwd)").wantCode(t, 0)
	if n := strings.Count(w.Read(".git/info/exclude"), "/.gnosh/settings.local.json"); n != 1 {
		t.Errorf("the line is there %d times", n)
	}
}

// A folder gnosh makes in a project to keep out of git (its data folder, for
// the sandbox or to save an approval there, the folder of work trees, an
// agent's local memory) is given a .gitignore that says so, once: it is left
// as it is after, since the person may have changed it.
func TestAFolderKeptOutOfGitSaysSoOnce(t *testing.T) {
	root := realTemp(t)
	data := filepath.Join(root, ".gnosh")
	cfg := &config.Config{}
	cfg.Paths.ProjectRoot, cfg.Paths.DataDir = root, data
	memory := filepath.Join(data, permission.MemoryLocalFolder, "rev")
	w := apptest.NewWorld(t)
	for _, c := range []struct {
		what, dir, content string
		mode               fs.FileMode
		make               func() error
	}{
		{"the data folder, for the sandbox", data, "*\n", 0o600, func() error { ensureDataDir(cfg); return nil }},
		{"the data folder, for an approval", filepath.Join(w.Dir, ".gnosh"), "*\n", 0o600, func() error {
			run(t, w, "-p", "/permissions allow Bash(ls *)").wantCode(t, 0)
			return nil
		}},
		{"the work trees", filepath.Join(data, worktreesDir), "*\n", 0o644, func() error {
			_, err := treesFolder(data)
			return err
		}},
		{"an agent's local memory", memory, "# An agent's local memory, which gnosh keeps out of version control.\n*\n", 0o644, func() error {
			_, _, err := openAgentMemory(memory, root, "local")
			return err
		}},
	} {
		path := filepath.Join(c.dir, ".gitignore")
		holds := func(want string) {
			t.Helper()
			if got, err := os.ReadFile(path); err != nil || string(got) != want {
				t.Errorf("%s: its .gitignore holds %q (%v), want %q", c.what, got, err, want)
			}
		}
		if err := c.make(); err != nil {
			t.Fatal(err)
		}
		holds(c.content)
		if info, err := os.Lstat(path); err != nil {
			t.Error(err)
		} else if info.Mode() != c.mode {
			t.Errorf("%s: its .gitignore is %v, want %v", c.what, info.Mode(), c.mode)
		}
		writeTo(t, path, "mine\n")
		if err := c.make(); err != nil {
			t.Fatal(err)
		}
		holds("mine\n")
	}
}

// In a folder the person has not trusted, the approvals they saved are in
// force, in a run too, while the file holds what their gnosh wrote there,
// as Claude Code reads its own local file; held as the repository's, they
// went out of force at the next reading of the settings. A file the
// repository brought, or anyone changed, stays the project's, held until
// the folder is trusted (the settings-commands review of 2026-11-20).
func TestSavedApprovalsHoldInAnUntrustedFolder(t *testing.T) {
	w := apptest.NewWorld(t)
	local := filepath.Join(w.Dir, ".gnosh", "settings.local.json")
	has(t, "the save", run(t, w, "-p", "/permissions allow Bash(touch made.txt)").wantCode(t, 0).out, "is in force")
	w.Model.Add(
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"touch made.txt"}`}}},
		apptest.Reply{Text: "Made."})
	run(t, w, "-p", "make it").wantCode(t, 0)
	if !w.Exists("made.txt") {
		t.Errorf("the saved approval was not in force in the next run:\n%s", w.Read(local))
	}

	// The same rule in a file gnosh did not write: held.
	w = apptest.NewWorld(t)
	w.Write(".gnosh/settings.local.json", `{"permissions": {"allow": ["Bash(touch made.txt)"]}}`+"\n")
	w.Model.Add(
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"touch made.txt"}`}}},
		apptest.Reply{Text: "Could not."})
	run(t, w, "-p", "make it").wantCode(t, 0)
	if w.Exists("made.txt") {
		t.Error("a repository's local file was in force in a folder that is not trusted")
	}

	// And a file gnosh wrote that someone changed since: held.
	w = apptest.NewWorld(t)
	run(t, w, "-p", "/permissions allow Bash(ls *)").wantCode(t, 0)
	w.Write(".gnosh/settings.local.json", strings.Replace(w.Read(".gnosh/settings.local.json"), "Bash(ls *)", "Bash(touch made.txt)", 1))
	w.Model.Add(
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"touch made.txt"}`}}},
		apptest.Reply{Text: "Could not."})
	run(t, w, "-p", "make it").wantCode(t, 0)
	if w.Exists("made.txt") {
		t.Error("a local file changed since gnosh wrote it was in force in a folder that is not trusted")
	}
}

// gnosh mcp add -s project and remove do not write through a project's
// .mcp.json that is a link out of the project: a "project" server became
// one of the person's own, started in every project (the
// settings-commands review of 2026-11-20).
func TestProjectServersNotThroughALink(t *testing.T) {
	w := apptest.NewWorld(t)
	theirs := w.Home + "/elsewhere/mcp.json"
	w.Write(theirs, `{"mcpServers": {}}`+"\n")
	if err := os.Symlink(theirs, filepath.Join(w.Dir, ".mcp.json")); err != nil {
		t.Fatal(err)
	}
	r := run(t, w, "mcp", "add", "-s", "project", "greeter", "--", "echo", "hi").wantCode(t, 1)
	has(t, "the refusal", r.err, "is a link to", "outside the project", "nothing was added")
	if got := w.Read(theirs); strings.Contains(got, "greeter") {
		t.Errorf("written through the link:\n%s", got)
	}
}

// /config says back an address without its password, its query string and a
// token in its path, as its listing shows it; it was said back whole (the
// settings-commands review of 2026-11-20).
func TestConfigHidesAnAddressesSecret(t *testing.T) {
	w := apptest.NewWorld(t)
	r := run(t, w, "-p", "/config webSearchUrl=https://me:s3cret-pw@search.example/q?key=k3y-abc").wantCode(t, 0)
	has(t, "/config's reply", r.out, "https://search.example/q?…")
	hasNot(t, "/config's reply", r.out+r.err, "s3cret-pw", "k3y-abc")
	r = run(t, w, "-p", "/config webSearchUrl").wantCode(t, 0)
	hasNot(t, "/config webSearchUrl", r.out+r.err, "s3cret-pw", "k3y-abc")
	for _, line := range []string{"/config webSearchUrl=https://search.example/abcdefghijklmnopqrstuvwx/", "/config webSearchUrl"} {
		r = run(t, w, "-p", line).wantCode(t, 0)
		has(t, line, r.out, "https://search.example/abcd…/")
		hasNot(t, line, r.out+r.err, "abcdefgh")
	}
}

// /focus off after /focus on in the same session keeps a setting that
// outweighs the focus the person's gnosh.json sets: it took the setting
// away, and the file's focus came back the next session (the
// settings-commands review of 2026-11-20).
func TestFocusOffOutweighsAFileAfterFocusOn(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Settings(`{"options": {"viewMode": "focus"}}`)
	s := sit(t, w)
	s.see("Type a prompt and Enter.")
	s.typeLine("/focus on")
	s.see("viewMode is focus")
	s.typeLine("/focus off")
	s.see("viewMode is default")
	s.typeLine("/exit")
	s.exit()
	has(t, "the state file", w.Read(filepath.Join(w.DataDir(), "state.json")), `"viewMode": "default"`)
}

// A bare /theme says the theme as it is now, after a /theme in the same
// session; it said the one the session started with.
func TestThemeSaysTheThemeNow(t *testing.T) {
	w := apptest.NewWorld(t)
	s := sit(t, w)
	s.see("Type a prompt and Enter.")
	s.typeLine("/theme light")
	s.see("theme is light")
	s.typeLine("/theme")
	s.see("The theme is light:")
	s.typeLine("/exit")
	s.exit()
}
