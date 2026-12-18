package permission

import (
	"path"
	"testing"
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
