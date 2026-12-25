package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/app/skill"
)

// This file is gnosh's own skills, /simplify and /verify, as Claude Code ships
// them, in gnosh's words. The person types one, and the model loads one itself
// (the Skill tool) where their words, their notes or a standing order call for
// what it is for. One of theirs or of the project's that has the name is used
// in its place.
//
// Claude Code's /simplify runs four review agents at once; gnosh asks the one
// model once, since its boxes hold one model on one GPU.

// ownSkills are gnosh's own skills.
var ownSkills = []skill.Skill{
	{Name: "simplify", Scope: skill.BuiltIn, Source: "gnosh's own", ArgumentHint: "[what to simplify]", Body: simplifyBody,
		Description: "Make what changed, or what is named, simpler, doing what it did: reuse, less code, less work, the right place, true words. For any simplifying, DRYing, cleaning up or polishing of code, docs or tests; not for bugs."},
	{Name: "verify", Scope: skill.BuiltIn, Source: "gnosh's own", ArgumentHint: "[what to try]", Body: verifyBody,
		Description: "Try out what is done, or what is named: run the real thing as its user would, and add the tests that were missing. For when testing is the task, beyond running the tests there are; not for building something or fixing a bug."},
}

// simplifyBody is what /simplify asks for, after what it is to work on
// (workOn). It does not hunt for bugs; /review does.
const simplifyBody = `Make it simpler, but keep what it returns, prints, stores and refuses, a doc's facts, what a test catches, and the names, flags and formats used outside the repository.

First read it, what uses it and what is near it (if that is too much, take one part), and run its tests: which fail already?

Look for:
- reuse: code for what the repository already does elsewhere; the same thing written or kept twice, if both must always change together;
- simplicity: branches, layers, options or special cases the job does not need; what was in use and no longer is;
- efficiency: work done twice or for nothing, such as a file read again (but add no cache);
- place: a fix in one caller that all of them need; a special case in general code;
- words: a comment, doc or name that is no longer true, or that a newcomer would misread.

Simpler is easier to follow, not shorter. Leave what would only be different, and report a bug rather than mend it here.

Make one change at a time, with all that depends on it, then run its tests. If one fails now, leave the test as it is and undo the change, by editing: git would drop uncommitted work. Code that no test covers, test first or leave.

At the end run all the tests, and say what you went over, what you changed and why, and what you left. Nothing worth changing is a good result.`

// verifyBody is what /verify asks for, after what it is to work on.
const verifyBody = `See whether it does what it should: run the real thing as its user would. Neither its code nor passing tests show that.

1. Find the main things its user should see, from what was asked and the docs, not from the code.
2. Build it and run it on scratch data: change nothing real or live, spend nothing, contact nobody. Compare what comes out with 1: the usual case, then empty, huge or wrong input, twice, two at once, stopped halfway, after an upgrade, and what is next to it. Stop what you started.
3. Run its tests: which fail already? Then, for each thing in 1 that works, one by one, break its code and run them again. If none fails, write one that does, the project's way or, if need be, of a new kind. Put the code back by editing (git would drop uncommitted work) and see them pass.

Until you have reported, only add tests: fix nothing, loosen none. Say what you ran and saw; what does not work, and how to make it happen; the tests you added; and what you did not run.`

// skillParts is a skill's text for one run, cut into its text and its
// commands. One of gnosh's own begins with what it is to work on.
func (l *live) skillParts(sk skill.Skill, args string) ([]skill.Part, error) {
	if sk.Scope != skill.BuiltIn {
		return sk.Parts(args, l.skillVars(sk))
	}
	on, err := l.workOn(strings.TrimSpace(args))
	return []skill.Part{{Text: on + "\n\n" + sk.Body}}, err
}

// workOn says what one of gnosh's own skills is to work on: what was named
// after it, as it stands, or what changed on this branch. The changes are
// said beside what was named too, which may be a part of them ("the new
// function").
func (l *live) workOn(args string) (string, error) {
	var r reviewRange
	err := errors.New("it goes by what git says has changed, and this folder is not trusted: a repository's own settings can name programs git runs. gnosh trust trusts it")
	if l.st.trusted {
		r, err = l.reviewBase(l.ctx, l.cwd())
	}
	switch {
	case args == "" && err != nil:
		return "", fmt.Errorf("%w. Named after it, a file, a folder or anything else is worked on as it stands", err)
	case args == "":
		return fmt.Sprintf("On the changes %s. `%s` shows them; where the output is cut, go file by file.", r.what, r.diff), nil
	case err != nil:
		return "On " + args + ", as it stands.", nil
	}
	return fmt.Sprintf("On %s. (If this branch changed it, `%s` shows how.)", args, r.diff), nil
}

// whoseSkill says to the model whose instructions a skill is.
func whoseSkill(sk skill.Skill) string {
	if sk.Scope == skill.BuiltIn {
		return "gnosh's own"
	}
	return "the user's own"
}
