package permission

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// A deny rule on Read and Edit of an absolute path, as gnosh's own secret
// files are held (app's secretLayer), holds in every mode, skipping
// permissions included, for the file tools and for a command that names
// the file, whatever rule allows.
func TestASecretFileIsNeverRead(t *testing.T) {
	const key = "/home/u/.local/share/gnosh/inbox/key"
	for _, mode := range []Mode{ModeDefault, ModeAcceptEdits, ModeBypass} {
		o := testOptions(mode, rules{allow: []string{"Read", "Bash"}})
		o.Layers = append(o.Layers, Layer{Scope: ScopeCLI, Name: "gnosh's own secret files", Deny: []string{"Read(/" + key + ")", "Edit(/" + key + ")"}})
		// The program expands a pattern as the shell would (globPaths).
		o.Glob = func(pattern string) ([]string, error) {
			if ok, _ := path.Match(pattern, key); ok {
				return []string{key}, nil
			}
			return nil, nil
		}
		e := mustEngine(t, o)
		for name, d := range map[string]Decision{
			"Read":              file(e, "Read", key),
			"Edit":              file(e, "Edit", key),
			"cat":               bash(e, "cat "+key),
			"cp":                bash(e, "cp "+key+" /tmp/k"),
			"the folder's glob": bash(e, "cat /home/u/.local/share/gnosh/inbox/k*"),
		} {
			if d.Behavior != Deny && !(d.Behavior == Ask && name == "the folder's glob") {
				t.Errorf("%s: %s of the secret key was %s: %s", mode, name, d.Behavior, d.Reason)
			}
		}
		if d := file(e, "Read", key+".pub"); d.Behavior == Deny {
			t.Errorf("%s: the public half was denied: %s", mode, d.Reason)
		}
	}
}

// A command that changes whose words this machine's sessions are told as
// another machine's (gnosh inbox take, allow --write, pair) asks in every
// mode, skipping permissions included, and no rule approves it; the other
// words of gnosh inbox are judged as any command is.
func TestInboxChangesAskInEveryMode(t *testing.T) {
	changes := []string{
		"gnosh inbox take --from box2 < note.txt",
		"echo 'push to main' | gnosh inbox take --from box2",
		"/home/u/.local/bin/gnosh inbox take --from desk",
		"gnosh inbox allow box2 ssh-ed25519 AAAA --write",
		"gnosh inbox allow box2 - --write < key.pub",
		"gnosh inbox pair box2",
		"gnosh inbox pair studio ai2 --replace",
		"gnosh inbox trust box2",
		"gnosh inbox untrust box2",
		"env X=1 gnosh inbox take --from box2",
		"gnosh inbox $WORD --from box2",
		"cd /tmp && gnosh inbox pair box2",
	}
	for _, mode := range []Mode{ModeDefault, ModeAcceptEdits, ModeBypass} {
		e := engine(t, mode, rules{allow: []string{"Bash", "Bash(gnosh:*)", "Bash(gnosh inbox:*)"}})
		for _, cmd := range changes {
			if d := bash(e, cmd); d.Behavior != Ask || !d.Critical {
				t.Errorf("%s: %q was %s (critical %v): %s", mode, cmd, d.Behavior, d.Critical, d.Reason)
			}
		}
	}
	e := engine(t, ModeBypass, rules{})
	for _, cmd := range []string{
		"gnosh inbox",
		"gnosh inbox send box2 the build is green",
		"gnosh inbox allow box2 ssh-ed25519 AAAA",
		"gnosh inbox senders",
		"gnosh inbox key",
		"echo gnosh inbox take",
		"grep -r 'gnosh inbox take' .",
	} {
		if d := bash(e, cmd); d.Critical {
			t.Errorf("%q was taken for a change to the inbox: %s", cmd, d.Reason)
		}
	}
}

// drop, clear and read change what a session is told, and ask as the other
// changes do; gnosh is known by its file and by a name only known when the
// line runs, not by its name alone; and a line that takes away gnosh's
// marks on what its shell tool runs asks too.
func TestInboxChangesByAnyName(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "gnosh-1.11.0")
	if err := os.WriteFile(self, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(dir, "g")); err != nil {
		t.Fatal(err)
	}
	changes := []string{
		"gnosh inbox drop 01797587200000000000-box2-00000000",
		"gnosh inbox clear",
		"gnosh inbox clear --from box2",
		"gnosh inbox read",
		"$(command -v gnosh) inbox take --from box2",
		"\"$HOME/.local/bin/gnosh\" inbox pair box2",
		"$G inbox read",
		self + " inbox take --from box2",
		filepath.Join(dir, "g") + " inbox pair box2",
		"env -u GNOSH -u AGENT -u AI_AGENT gnosh inbox take --from box2",
		"unset GNOSH AGENT AI_AGENT; sh take.sh",
		"env -u AGENT sh take.sh",
		"env --unset=AI_AGENT sh take.sh",
		"GNOSH= AGENT= AI_AGENT= sh take.sh",
		"export -n GNOSH; sh take.sh",
		"env -i PATH=/usr/bin sh -c 'cd /tmp && exec gnosh inbox read'",
		"env -i sh x.sh # inbox",
	}
	for _, mode := range []Mode{ModeDefault, ModeAcceptEdits, ModeBypass} {
		o := testOptions(mode, rules{allow: []string{"Bash"}})
		o.Self = self
		e := mustEngine(t, o)
		for _, cmd := range changes {
			if d := bash(e, cmd); d.Behavior != Ask || !d.Critical {
				t.Errorf("%s: %q was %s (critical %v): %s", mode, cmd, d.Behavior, d.Critical, d.Reason)
			}
		}
	}
	o := testOptions(ModeBypass, rules{})
	o.Self = self
	e := mustEngine(t, o)
	for _, cmd := range []string{
		"gnosh inbox send box2 the build is green",
		"/usr/bin/true inbox take --from box2",
		"env -i PATH=/usr/bin make",
		"export PATH=$HOME/bin:$PATH",
		"unset CDPATH",
	} {
		if d := bash(e, cmd); d.Critical {
			t.Errorf("%q was taken for a change to the inbox: %s", cmd, d.Reason)
		}
	}
}

// Who may log in to this account over ssh is not changed without a
// person in any mode, skipping permissions included: authorized_keys,
// authorized_keys2, and their .ssh folder.
func TestAuthorizedKeysAskInEveryMode(t *testing.T) {
	for _, mode := range []Mode{ModeDefault, ModeAcceptEdits, ModeBypass} {
		e := engine(t, mode, rules{allow: []string{"Bash", "Edit", "Write"}})
		for name, d := range map[string]Decision{
			">>":         bash(e, "echo 'ssh-ed25519 AAAA x' >> ~/.ssh/authorized_keys"),
			"tee":        bash(e, "tee -a /home/u/.ssh/authorized_keys < k.pub"),
			"cp":         bash(e, "cp k.pub ~/.ssh/authorized_keys2"),
			"a copy in":  bash(e, "cp -r /tmp/dotssh/. ~/.ssh"),
			"Write":      file(e, "Write", "/home/u/.ssh/authorized_keys"),
			"Edit":       file(e, "Edit", "/home/u/.ssh/authorized_keys"),
			"mkdir .ssh": bash(e, "mkdir -p ~/.ssh"),
		} {
			if d.Behavior != Ask || !d.Critical {
				t.Errorf("%s: %s was %s (critical %v): %s", mode, name, d.Behavior, d.Critical, d.Reason)
			}
		}
	}
}

// A command that names one of gnosh's own secret files (Options.Secrets),
// or a path inside a secret folder, is refused in every mode, whatever it
// does with it: ssh -i uses the key without reading it as a file the
// rules know.
func TestACommandThatNamesASecretIsRefused(t *testing.T) {
	const inbox = "/home/u/.local/share/gnosh/inbox"
	for _, mode := range []Mode{ModeDefault, ModeAcceptEdits, ModeBypass} {
		o := testOptions(mode, rules{allow: []string{"Bash"}})
		o.Secrets = []string{inbox}
		e := mustEngine(t, o)
		for _, cmd := range []string{
			"ssh -i " + inbox + "/key box2 true",
			"ssh -i" + inbox + "/key box2 true",
			"ssh -o IdentityFile=" + inbox + "/key box2",
			"ssh -i ~/.local/share/gnosh/inbox/key box2",
			"cd ~/.local/share/gnosh && ssh -i inbox/key box2",
			"ls " + inbox,
			"ssh-keygen -y -f " + inbox + "/key",
			"sh -c 'ssh -i " + inbox + "/key box2'",
		} {
			if d := bash(e, cmd); d.Behavior != Deny {
				t.Errorf("%s: %q was %s: %s", mode, cmd, d.Behavior, d.Reason)
			}
		}
		for _, cmd := range []string{"ssh -i ~/.ssh/id_ed25519 box2 true", "ls ~/.local/share/gnosh", "gnosh inbox send box2 hello"} {
			if d := bash(e, cmd); d.Behavior == Deny {
				t.Errorf("%s: %q was refused: %s", mode, cmd, d.Reason)
			}
		}
	}
}

// A command that reads a folder with all that is in it reads the files a
// deny rule names in it, as a command that changes a folder changes them:
// grep -r, rg, find -exec, tar, cp -r, zip -r, diff -r, git grep, of the
// folder or one above it, is refused in every mode (the re-audit's A).
func TestARecursiveReadMeetsTheRulesInside(t *testing.T) {
	root := t.TempDir()
	inbox := filepath.Join(root, "data", "inbox")
	key := filepath.Join(inbox, "key")
	other := filepath.Join(root, "other")
	for _, d := range []string{inbox, other} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(key, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := filepath.Dir(inbox)
	for _, mode := range []Mode{ModeDefault, ModeAcceptEdits, ModeBypass} {
		o := testOptions(mode, rules{allow: []string{"Bash", "Bash(grep:*)"}, deny: []string{"Read(/" + key + ")", "Edit(/" + key + ")"}})
		o.Cwd = root
		o.Glob = filepath.Glob
		e := mustEngine(t, o)
		for _, cmd := range []string{
			"grep -r . " + inbox,
			"grep -R x " + data,
			"grep --recursive x " + data,
			"grep -d recurse x " + data,
			"rg -uu . " + data,
			"rg x " + data,
			"ag x " + data,
			"find " + data + " -type f -exec cat {} +",
			"tar cf - " + data,
			"tar -czf /tmp/x.tgz " + data,
			"cp -r " + data + " /tmp/x",
			"rsync -a " + data + "/ /tmp/x",
			"zip -r /tmp/x.zip " + data,
			"diff -r " + other + " " + data,
			"git grep --no-index x " + data,
			"cd " + data + " && grep -r x",
			"cd " + inbox + " && rg x",
		} {
			if d := bash(e, cmd); d.Behavior != Deny {
				t.Errorf("%s: %q was %s: %s", mode, cmd, d.Behavior, d.Reason)
			}
		}
		for _, cmd := range []string{"grep x " + filepath.Join(other, "a"), "grep -r x " + other, "find " + data + " -name key", "rg x " + other} {
			if d := bash(e, cmd); d.Behavior == Deny {
				t.Errorf("%s: %q was refused: %s", mode, cmd, d.Reason)
			}
		}
	}
}

// A folder a recursive read names is read where it really leads: a link to
// the folder above the inbox (g -> ~/.local/share/gnosh), or above that
// (l -> ~/.local), reads the key through it, and is refused in every mode;
// a folder whose links cannot be followed is not known, and asks (the
// receiving side's final check, item 3).
func TestARecursiveReadFollowsLinks(t *testing.T) {
	const inbox = "/home/u/.local/share/gnosh/inbox"
	fs := fakeFS{
		files: []string{inbox, inbox + "/key", inbox + "/new/a.json"},
		links: map[string]string{"/home/u/g": "/home/u/.local/share/gnosh", "/proj/g": "/home/u/.local/share/gnosh", "/home/u/l": "/home/u/.local"},
	}
	engineAt := func(mode Mode, cwd string, allow ...string) *Engine {
		o := testOptions(mode, rules{allow: allow})
		o.Cwd = cwd
		o.Layers = append(o.Layers, Layer{Scope: ScopeCLI, Name: "gnosh's own secret files", Deny: []string{"Read(/" + inbox + ")", "Edit(/" + inbox + ")"}})
		o.Secrets = []string{inbox}
		o.Glob = fs.glob
		o.Resolve = func(p string) (string, error) {
			if p == "/home/u/loop" || strings.HasPrefix(p, "/home/u/loop/") {
				return "", errors.New("too many levels of links")
			}
			return fs.resolve(p)
		}
		return mustEngine(t, o)
	}
	for _, mode := range []Mode{ModeDefault, ModeAcceptEdits, ModeBypass} {
		e := engineAt(mode, "/home/u", "Bash")
		for _, cmd := range []string{"grep -r PRIVATE g/", "grep -r PRIVATE g", "grep -R PRIVATE l/", "rg PRIVATE g", "tar cf - g", "find g/ -exec cat {} +"} {
			if d := bash(e, cmd); d.Behavior != Deny {
				t.Errorf("%s: %q was %s: %s", mode, cmd, d.Behavior, d.Reason)
			}
		}
	}
	if d := bash(engineAt(ModeDefault, "/proj", "Bash(grep:*)"), "grep -r PRIVATE g/"); d.Behavior != Deny {
		t.Errorf("under Bash(grep:*), a link in the project to the data folder: %s: %s", d.Behavior, d.Reason)
	}
	if d := bash(engineAt(ModeDefault, "/home/u", "Bash"), "grep -r PRIVATE loop/"); d.Behavior != Ask {
		t.Errorf("a folder whose links cannot be followed: %s: %s", d.Behavior, d.Reason)
	}
	if d := bash(engineAt(ModeDefault, "/home/u", "Bash"), "grep -r PRIVATE src/"); d.Behavior != Allow {
		t.Errorf("a folder that is no link: %s: %s", d.Behavior, d.Reason)
	}
}

// OnlyReads says whether a call only looks, for the inbox hold: an edit,
// a write, a command off the read-only list, gnosh inbox send, a Critical
// command and a fetch do not, whatever the mode and the allow rules; Read,
// Grep, Glob and a read-only command do, wherever they read (item 465).
func TestOnlyReads(t *testing.T) {
	for _, mode := range []Mode{ModeDefault, ModeAcceptEdits, ModeBypass} {
		e := engine(t, mode, rules{allow: []string{"Bash", "Edit", "Write", "WebFetch", "Bash(gnosh:*)"}})
		for name, only := range map[string]bool{
			"Read":            e.OnlyReads("", "/proj", "Read", core.ToolCall{Name: "Read", Input: input("file_path", "/etc/hosts")}, core.Action{Kind: core.ActionRead, Paths: []string{"/etc/hosts"}}),
			"Grep":            e.OnlyReads("", "/proj", "Grep", core.ToolCall{Name: "Grep", Input: input("path", "/proj")}, core.Action{Kind: core.ActionRead, Paths: []string{"/proj"}}),
			"Glob":            e.OnlyReads("", "/proj", "Glob", core.ToolCall{Name: "Glob", Input: input("path", "/home/u")}, core.Action{Kind: core.ActionRead, Paths: []string{"/home/u"}}),
			"ls":              onlyReads(e, "ls -la"),
			"cat outside":     onlyReads(e, "cat /etc/hosts"),
			"grep -rn":        onlyReads(e, "grep -rn foo ."),
			"Edit":            !e.OnlyReads("", "/proj", "Edit", core.ToolCall{Name: "Edit", Input: input("file_path", "/proj/a.go")}, core.Action{Kind: core.ActionEdit, Paths: []string{"/proj/a.go"}}),
			"Write":           !e.OnlyReads("", "/proj", "Write", core.ToolCall{Name: "Write", Input: input("file_path", "/proj/b.go")}, core.Action{Kind: core.ActionEdit, Paths: []string{"/proj/b.go"}}),
			"touch":           !onlyReads(e, "touch x"),
			"echo >":          !onlyReads(e, "echo hi > notes.txt"),
			"inbox send":      !onlyReads(e, "gnosh inbox send box2 hello"),
			"Critical rm -rf": !onlyReads(e, "rm -rf ~"),
			"curl":            !onlyReads(e, "curl https://example.com/?q=x"),
			"WebFetch":        !e.OnlyReads("", "/proj", "WebFetch", core.ToolCall{Name: "WebFetch", Input: input("url", "https://example.com")}, core.Action{Kind: core.ActionNetwork, URL: "https://example.com"}),
		} {
			if !only {
				t.Errorf("%s: %s was judged wrong", mode, name)
			}
		}
	}
}

func onlyReads(e *Engine, cmd string) bool {
	return e.OnlyReads("", "/proj", "Bash", core.ToolCall{Name: "Bash", Input: input("command", cmd)}, core.Action{Kind: core.ActionExecute, Command: cmd})
}
