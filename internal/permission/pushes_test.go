package permission

import (
	"strings"
	"testing"
)

// gh puts a repository that is on its host before everyone, with all its
// history.
func TestMakesPublic(t *testing.T) {
	e := mustEngine(t, testOptions(ModeBypass, rules{allow: []string{"Bash"}}))
	long := "cat > big.txt <<'E'\n" + strings.Repeat("0123456789\n", 1000) + "E\n"
	for cmd, want := range map[string]bool{
		"gh repo edit --visibility public --description none":       true,
		"cd x && gh repo edit o/r --visibility=public":              true,
		"gh repo edit o/r --visibility 'public'":                    true,
		"gh api -X PATCH repos/o/r -f visibility=public":            true,
		"gh api -X PATCH repos/o/r -F private=false":                true,
		"gh api -X PATCH /repos/{owner}/{repo} -Fprivate=false":     true,
		long + "gh repo edit --visibility public":                   true,
		"gh repo edit --visibility private":                         false,
		"gh repo edit --description 'its --visibility public now'":  false,
		"gh repo edit -d 'set visibility=public or not'":            false,
		"gh api user/repos -f name=new -F private=false":            false, // (nothing is in it)
		"gh repo view o/r --json visibility":                        false,
		"gh repo create o/r --public --source=. --push":             false, // (the push is looked at)
		"gh api -X PATCH repos/o/r -F private=true":                 false,
		"echo gh repo edit --visibility public":                     false,
		"ssh box 'gh repo edit --visibility public'":                false,
		"git commit -m 'gh repo edit --visibility public' && git x": false,
		"git push": false,
	} {
		if got := e.MakesPublic("/proj", cmd); got != want {
			t.Errorf("%.120q: %v", cmd, got)
		}
	}
}

// A question put over a decision is a person's to answer in every mode, and
// a refusal stands.
func TestForPerson(t *testing.T) {
	for _, mode := range []Mode{ModeDefault, ModeAcceptEdits, ModeBypass} {
		e := mustEngine(t, testOptions(mode, rules{allow: []string{"Bash", "Bash(git push:*)"}}))
		d := bash(e, "git push").ForPerson("It names a machine.").WithHook(HookAllow, "")
		if d.Behavior != Ask || !d.Critical || d.Mode != mode || d.Reason != "It names a machine. No rule approves it; a person decides." {
			t.Errorf("%s: %+v", mode, d)
		}
	}
	if d := bash(mustEngine(t, testOptions(ModeDontAsk, rules{allow: []string{"Bash"}})), "git push").ForPerson("It names a machine."); d.Behavior != Deny {
		t.Errorf("dontAsk: %+v", d)
	}
	if d := (Decision{Behavior: Deny, Reason: "No."}).ForPerson("It names a machine."); d.Behavior != Deny || d.Reason != "No." {
		t.Errorf("a refusal: %+v", d)
	}
}
