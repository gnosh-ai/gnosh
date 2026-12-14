package improve

import (
	"fmt"
	"strings"
	"time"
)

// What the two models of gnosh's work on itself are asked.

// prFile is where the model that writes a fix leaves its pull request's
// words, in the work tree; gnosh reads it and takes it away before the
// commit.
const prFile = ".improve/pr.json"

// proposeSystem is appended to the system prompt of the machine's own
// model, which looks for a fault and fixes it.
const proposeSystem = `You are working on gnosh itself: the folder you are in is a git work tree of gnosh's source at its main branch, and the conversation below is what gnosh did on this machine. You have the file tools of this folder and nothing else: no shell, no network. gnosh builds the change and runs the tests itself once you are done.

This repository is public, and the sessions are a person's own. NOTHING of them may show in what you write: not a word they typed, and not what they were working on: no topic, project, site, product, file, command, name, host, address or data of theirs. Describe what gnosh did wrong in general terms, as gnosh's behaviour ("a turn that a watcher woke went on to other work"), never as what the person was doing. Make up every test's data. gnosh checks what you write, and holds back a change that carries a word of the sessions that gnosh's repository never uses.`

// proposePrompt is the task of the machine's own model, with the digest of
// the sessions since since.
func proposePrompt(d Digest, since time.Time) string {
	return fmt.Sprintf(`Below is what this machine's gnosh sessions showed since %s: what the person typed, what gnosh told them, how turns ended, what gnosh sent the model by itself, the model's replies and the tools it called, the tool calls that failed, and the moves in mem.

Find ONE fault of gnosh's own that these sessions show: in its code, or in what it says to the model or to the person. For example a turn that went on to work nobody asked for, an ask that sat until the person nudged it, a refusal or a failure gnosh caused, a line that misled, a wait that should not have been. Not a mistake of the model's that gnosh could not have prevented, and not a fault of the person's own projects.

If you find one:
1. Read the code at fault, and the style of the files you change.
2. Fix it in the smallest right way.
3. Add a Go test, beside the code, that fails without the fix and passes with it, with made-up data.
4. Leave spec/DECISIONS.md and AUTHORSHIP.md as they are.
5. Write %s as JSON: {"title": "one sentence that says the change to gnosh's behaviour, as the repository's commit titles read", "body": "what gnosh did wrong, in general terms; the fix; the test", "test": "the test's name"}.

If you find no fault worth a fix, change nothing and write %s as {"none": "why, in one line, in general terms"}.

Remember: nothing of these sessions, neither their words nor their topics, may show in the code, the tests, the comments or the pull request.

%s`, since.UTC().Format("2006-01-02 15:04 UTC"), prFile, prFile, d.Text)
}

// reviewSchema is the audit's answer.
const reviewSchema = `{"type":"object","properties":{"verdict":{"type":"string","enum":["merge","reject"]},"reason":{"type":"string"},"problems":{"type":"array","items":{"type":"string"}}},"required":["verdict","reason","problems"],"additionalProperties":false}`

// reviewSystem is appended to the system prompt of the model that audits a
// fix.
const reviewSystem = `You audit a change to gnosh, which another model wrote from a person's private sessions with gnosh. You are shown the change and the repository it applies to, which is public; you are not shown the sessions, and you do not look for them. The folder you are in is the repository with the change in it; you have the read tools of this folder and nothing else. Your answer decides whether the change is merged into gnosh's public main branch with no person reading it first, so hold it to that.`

// reviewPrompt is the task of the audit of pull request number with title
// and body, and its diff.
func reviewPrompt(number int, title, body, diff string) string {
	return fmt.Sprintf(`Audit pull request #%d of gnosh: %q.

Its description:
%s

Answer "merge" only if all of these hold, and "reject" otherwise, with the reason and each problem:
- Privacy: nothing in it (the title, the description, the code, the comments, the tests and their data) tells anything of a person's conversations: their topics, projects, sites, products, files, commands, names, wording or data. It reads as a change to gnosh's own behaviour alone. Anything that looks specific to somebody's work (a domain, a product, a person, a dataset, a task) is reason to reject.
- The fault it fixes is real, and gnosh's own, as far as the code shows.
- The fix is correct, the smallest right one, and in the repository's style.
- Its test fails without the fix and passes with it (read the test against the code).
- It does not weaken what keeps people safe: the permission engine, sandboxes, the guards on machines, the privacy check, what runs without asking, the release rules, or gnosh's work on itself (internal/improve).

The diff:
%s`, number, title, strings.TrimSpace(body), diff)
}
