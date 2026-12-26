package app

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// gnosh's own skills, /simplify, /verify and /two-tree: the model is told of them beside
// the person's, and loads one with nobody asked, in plan mode too, since its
// words are gnosh's; the person's own of the name takes their leave. The text
// begins with what it is to work on: what changed on this branch, with the
// command that shows it, what was named, or both.
func TestOwnSkillLoadedByTheModel(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("there is no git on this machine")
	}
	w := apptest.NewWorld(t)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", w.Dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "HOME="+w.Home)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// load has the model load a skill in a run of its own, and gives what it
	// was sent before and what the call gave it.
	load := func(name, args string, flags ...string) (told, got string) {
		t.Helper()
		n := len(w.Model.Requests())
		w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Skill", Args: `{"skill":"` + name + `","args":"` + args + `"}`}}}, apptest.Reply{Text: "Done."})
		run(t, w, append(flags, "-p", "go on")...).wantCode(t, 0)
		return strings.Join(userTexts(w.Model.Requests()[n]), "\n"), toolResult(t, w, n+1, "c1")
	}

	// Nothing to go by: with nothing named the call says so, and what was
	// named is worked on as it stands.
	_, got := load("simplify", "")
	has(t, "a folder that is not trusted", got, "The skill was not loaded", "this folder is not trusted", "Named after it, a file, a folder or anything else is worked on as it stands")
	_, got = load("simplify", "the parser")
	has(t, "a folder that is not trusted, and a name", got, "On the parser, as it stands.\n\nMake it simpler, but keep")
	_, got = load("verify", "", "--trust-folder")
	has(t, "no repository", got, "The skill was not loaded", "not in a git repository")

	w.Write("a.go", "package a\n")
	git("init", "-q", "-b", "main")
	git("add", "a.go")
	git("commit", "-q", "-m", "one")
	_, got = load("simplify", "", "--trust-folder")
	has(t, "nothing changed", got, "The skill was not loaded", "there are no changes since this branch left main")
	base := git("rev-parse", "--short=12", "main")
	git("checkout", "-q", "-b", "feature")
	w.Write("a.go", "package a\n\nfunc F() {}\n")

	told, got := load("simplify", "", "--trust-folder", "--permission-mode", "plan")
	has(t, "what the model is told", told, "These are your skills", "- `simplify`: ", "- `verify`: ", "- `two-tree`: ")
	has(t, "simplify", got, "The skill simplify is loaded. What follows is its text: gnosh's own instructions",
		"On the changes from where this branch left main ("+base+")", "`git diff "+base+"` shows them; where the output is cut, go file by file.\n\nMake it simpler, but keep", "- reuse: ", "- words: ")
	_, got = load("verify", "the login page", "--trust-folder")
	has(t, "verify", got, "On the login page. (If this branch changed it, `git diff "+base+"` shows how.)\n\nSee whether it does what it should")
	_, got = load("two-tree", "", "--trust-folder", "--permission-mode", "plan")
	has(t, "two-tree", got, "The skill two-tree is loaded. What follows is its text: gnosh's own instructions",
		"On the changes from where this branch left main ("+base+")", "Solve the problem in two trees at once", "stepped leader", "streamer", "mem.Todo", "breadth-first", "mem.Drop", "mem.Pop")
	w.Write(w.ConfigDir()+"/skills/verify/SKILL.md", "The person's own.\n")
	_, got = load("verify", "", "--trust-folder")
	has(t, "the person's own verify", got, "needs a person's approval")
	w.Model.Done()
}

// The person types them as they type any skill, and reads what is worked on.
// Theirs of the same name is used in place of gnosh's. Safe mode keeps gnosh's
// own alone, and switched off they are gone.
func TestOwnSkillTypedByThePerson(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply { return &apptest.Reply{Text: "Done."} })
	asked := func() string {
		t.Helper()
		reqs := w.Model.Requests()
		return lastUser(t, reqs[len(reqs)-1])
	}
	r := run(t, w, "-p", "/simplify the parser").wantCode(t, 0)
	has(t, "what the person reads", r.out+r.err, "The skill simplify is in front of the model (gnosh's own). On the parser, as it stands.")
	has(t, "/simplify", asked(), `The user ran the skill "simplify" by typing: /simplify the parser`, "gnosh's own instructions", "On the parser, as it stands.", "Make it simpler")
	n := len(w.Model.Requests())
	r = run(t, w, "-p", "/verify")
	has(t, "nothing to go by", r.out+r.err, "this folder is not trusted")
	if len(w.Model.Requests()) != n {
		t.Error("the model was asked with nothing to work on")
	}
	has(t, "/help", run(t, w, "-p", "/help").wantCode(t, 0).out, "Skills, typed the same way (/skills says more of each): /simplify, /two-tree, /verify")
	has(t, "/skills", run(t, w, "-p", "/skills").wantCode(t, 0).out, "/simplify [what to simplify]", "gnosh's own (you type /simplify, and the model may load it)", "/two-tree [the problem]", "There are no skills but gnosh's own.")
	r = run(t, w, "-p", "/two-tree the parser is stuck")
	has(t, "two-tree typed", r.out+r.err, "The skill two-tree is in front of the model (gnosh's own). On the parser is stuck, as it stands.")
	has(t, "/two-tree", asked(), `The user ran the skill "two-tree" by typing: /two-tree the parser is stuck`, "Solve the problem in two trees at once")

	w.Write(w.ConfigDir()+"/skills/simplify/SKILL.md", "---\ndescription: OWN-DESC.\n---\nOWN-TEXT of $ARGUMENTS.\n")
	run(t, w, "-p", "/simplify the parser").wantCode(t, 0)
	has(t, "the person's own", asked(), "the user's own instructions", "OWN-TEXT of the parser.")
	hasNot(t, "the person's own", asked(), "Make it simpler")
	reqs := w.Model.Requests()
	told := strings.Join(userTexts(reqs[len(reqs)-1]), "\n")
	has(t, "the list", told, "- `simplify`: OWN-DESC.", "- `verify`: ")
	if n := strings.Count(told, "- `simplify`"); n != 1 {
		t.Errorf("the list names simplify %d times", n)
	}
	run(t, w, "--safe-mode", "-p", "/simplify the parser").wantCode(t, 0)
	has(t, "safe mode", asked(), "gnosh's own instructions", "Make it simpler")

	w.Settings(`{"skillOverrides": {"simplify": "off", "verify": "off", "two-tree": "off"}}`)
	run(t, w, "-p", "hi").wantCode(t, 0)
	reqs = w.Model.Requests()
	hasNot(t, "switched off", string(reqs[len(reqs)-1].Body), "`simplify`", "`verify`", "`two-tree`", `"name":"Skill"`)
}

// In front of a person two go together in a line, and each begins with what it
// is to work on.
func TestOwnSkillsStacked(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Both done."})
	s := sit(t, w)
	s.see("Type a prompt and Enter.")
	s.typeLine("/simplify /verify the parser")
	s.see("Both done.")
	has(t, "both in a line", lastUser(t, w.Model.Requests()[0]), "On the parser, as it stands.\n\nMake it simpler", "On the parser, as it stands.\n\nSee whether it does what it should")
	s.typeLine("/exit")
	if code := s.exit(); code != 0 {
		t.Errorf("exit code %d", code)
	}
	w.Model.Done()
}
