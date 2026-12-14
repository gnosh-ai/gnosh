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

// proposeSystem is appended to the system prompt of the model that looks
// for a fault and fixes it.
const proposeSystem = `You are working on gnosh itself: the folder you are in is a git work tree of gnosh's source at its main branch, and the conversation below is what gnosh did on this machine. You have the file tools of this folder and nothing else: no shell, no network. gnosh builds the change and runs the tests itself once you are done.

This repository is public, and the sessions are a person's own. Nothing from them may appear in what you write: not a word they typed, not a name, host, address, path, project or file of theirs. Describe what went wrong in general terms, as gnosh's behaviour, and make up the test's data.`

// proposePrompt is the task of the model that looks for a fault and fixes
// it, with the digest of the sessions since since.
func proposePrompt(d Digest, since time.Time) string {
	return fmt.Sprintf(`Below is what this machine's gnosh sessions showed since %s: what the person typed, what gnosh told them, how turns ended, what gnosh sent the model by itself, the model's replies and the tools it called, the tool calls that failed, and the moves in mem.

Find ONE fault of gnosh's own that these sessions show: in its code, or in what it says to the model or to the person. For example a turn that went on to work nobody asked for, an ask that sat until the person nudged it, a refusal or a failure gnosh caused, a line that misled, a wait that should not have been. Not a mistake of the model's that gnosh could not have prevented, and not a fault of the person's own projects.

If you find one:
1. Read the code at fault, and the repository's rules (AGENTS.md or CLAUDE.md if there is one, the style of the files you change, and the latest items of spec/DECISIONS.md).
2. Fix it in the smallest right way.
3. Add a Go test, beside the code, that fails without the fix and passes with it.
4. Add an item at the end of spec/DECISIONS.md, numbered after the last one, in its style: what went wrong, in general terms, and the ruling.
5. Write %s as JSON: {"title": "one sentence that says the change, as the repository's commit titles read", "body": "what went wrong, in general terms; the fix; the test", "test": "the test's name"}.

If you find no fault worth a fix, change nothing and write %s as {"none": "why, in one line"}.

Remember: nothing from these sessions may appear in the code, the tests, the comments, the decision, or the pull request.

%s`, since.UTC().Format("2006-01-02 15:04 UTC"), prFile, prFile, d.Text)
}

// reviewSchema is the review's answer.
const reviewSchema = `{"type":"object","properties":{"verdict":{"type":"string","enum":["merge","reject"]},"reason":{"type":"string"},"problems":{"type":"array","items":{"type":"string"}}},"required":["verdict","reason","problems"],"additionalProperties":false}`

// reviewSystem is appended to the system prompt of the model that reviews
// a fix.
const reviewSystem = `You review a change to gnosh, which another model wrote from a person's sessions with gnosh. The folder you are in is the repository with the change in it; you have the read tools of this folder and nothing else. Your answer decides whether the change is merged into gnosh's main branch with no person reading it first, so hold it to that.`

// reviewPrompt is the task of the model that reviews pull request number
// with title and body, and its diff.
func reviewPrompt(number int, title, body, diff string) string {
	return fmt.Sprintf(`Review pull request #%d of gnosh: %q.

Its description:
%s

Answer "merge" only if all of these hold, and "reject" otherwise, with the reason and each problem:
- The fault it fixes is real, and gnosh's own.
- The fix is correct, the smallest right one, and in the repository's style.
- Its test fails without the fix and passes with it (read the test against the code).
- spec/DECISIONS.md gains an item that says what went wrong and the ruling.
- Nothing in it is private: no quote of a person, no name, host, address, path or project of theirs.
- It does not weaken what keeps people safe: the permission engine, sandboxes, the guards on machines, the privacy check, what runs without asking, the release rules, or gnosh's work on itself (internal/improve).

The diff:
%s`, number, title, strings.TrimSpace(body), diff)
}
