package ui

import (
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// A receipt does not quote again what the call's code says.
func TestWithoutEchoes(t *testing.T) {
	ask := `mem.Ask("decode-gothfry-lyrics", "Jarvis settled it: it holds no wallet, and the /agent studio-kid reservation only counts from your own browser (the key shows once to you).")`
	for _, c := range []struct{ code, receipt, want string }{
		{
			// Jae's screen, 2026-11-21: the question, then the question again.
			ask,
			"asked `decode-gothfry-lyrics/jarvis-settled-holds-no` \"Jarvis settled it: it holds no wallet, and the /agent studio-kid reservation onl…\" (for the user); `decode-gothfry-lyrics` waits on it; next: `decode-gothfry-lyrics/pull-comments-quoting-lyrics` \"pull comments quoting lyrics\"",
			"asked `decode-gothfry-lyrics/jarvis-settled-holds-no` (for the user); `decode-gothfry-lyrics` waits on it; next: `decode-gothfry-lyrics/pull-comments-quoting-lyrics` \"pull comments quoting lyrics\"",
		},
		{
			`t := mem.Todo("write the tests")` + "\nmem.Push(t)",
			"added `write-the-tests` \"write the tests\"\npushed `write-the-tests`",
			"added `write-the-tests`\npushed `write-the-tests`",
		},
		{
			// A title the code does not hold says something.
			`mem.Done("ship", "tagged v2")`,
			"done `ship` \"ship the release\" → tagged v2",
			"done `ship` \"ship the release\" → tagged v2",
		},
		{
			// Quotes inside the text, as mem quotes them.
			`mem.Ask("", "say \"hi\" to them")`,
			"asked `q-say-hi-to-them` \"say \\\"hi\\\" to them\" (for the user)",
			"asked `q-say-hi-to-them` (for the user)",
		},
		{
			// A raw string over two lines, which a receipt's line shows
			// with ⏎.
			"mem.Todo(`first line\nsecond line`)",
			"added `first-line` \"first line ⏎ second line\"",
			"added `first-line`",
		},
		{
			// Too short to be sure of.
			`mem.Todo("go")`,
			"added `go-2` \"go\"",
			"added `go-2` \"go\"",
		},
		{
			// A text cut short is the beginning of another text: not ours.
			`mem.Todo("write")`,
			"added `w` \"writes the docs…\"",
			"added `w` \"writes the docs…\"",
		},
		{"println(1)", "1", "1"},
		{`mem.Todo("unclosed`, "added `x` \"unclosed", "added `x` \"unclosed"},
	} {
		if got := withoutEchoes(c.receipt, c.code); got != c.want {
			t.Errorf("withoutEchoes(%q, %q)\n got %q\nwant %q", c.receipt, c.code, got, c.want)
		}
	}
}

// A mem call's receipt is brief: what came of the call, and nothing that its
// code says or that is said to the model alone.
func TestBriefReceipt(t *testing.T) {
	const kept = "ok · mem · ran 13ms · kept as entry 7"
	const cut = "Everything since you entered `write-page` was removed from your context: this result stays; the user still sees all of it."
	for _, c := range []struct{ name, code, receipt, want string }{
		{
			// Jae's screen, 2026-12-23, as mem now writes it.
			"a todo of a plan is done", `mem.Done("redo-page/read-app", "read app.py: the parser stands alone")`,
			"done `read-app`; next: `add-page`", "done; next: `add-page`",
		},
		{
			"done from the top, where names are whole", `mem.Done("redo-page/new-page/read-app", "read app.py: the parser stands alone")`,
			"done `redo-page/new-page/read-app`; next: `redo-page/new-page/add-page`", "done; next: `add-page`",
		},
		{
			"a refusal at the top", `mem.Done("redo-page/new-page", "done")`,
			"ERROR — nothing from this call was kept: `redo-page/new-page` has 3 open todos, `redo-page/new-page/read-app`, `redo-page/new-page/add-page` and `redo-page/new-page/test-page`: do or drop them first",
			"nothing kept: `new-page` has 3 open todos, `read-app`, `add-page` and `test-page`: do or drop them first",
		},
		{
			"names that end alike stay whole", `mem.Frame("a/test").Done("ok")`,
			"done `a/test`; next: `b/test`", "done; next: `b/test`",
		},
		{
			"what came of a todo is no name", `mem.Todo("x"); mem.Frame("a/b").Push()`,
			"ERROR — nothing from this call was kept: `a/b` is done → see `cmd/page`. That is what came of it",
			"nothing kept: `b` is done → see `cmd/page`. That is what came of it",
		},
		{
			"the command of a probe is no todo", `mem.Probe("page-builds", "scripts/check")`,
			"probe `page-builds` kept on `redo-page/new-page`: gnosh runs `scripts/check` as the todo closes",
			"probe `page-builds` kept on `new-page`: gnosh runs `scripts/check` as the todo closes",
		},
		{
			"nor is a fact", `mem.Fact("cmd/test")`,
			"ERROR — nothing from this call was kept: no fact `cmd/test`; mem.Fact(\"cmd/test\", \"…\") keeps one",
			"nothing kept: no fact `cmd/test`; mem.Fact(\"cmd/test\", \"…\") keeps one",
		},
		{
			"what the code printed is its own", `println("in docs, the port is 80")`,
			"in `docs/readme` the port is 80\ndone `docs/readme` twice", "in `docs/readme` the port is 80\ndone `docs/readme` twice",
		},
		{
			"a todo entered with nothing to do in it now", `mem.Frame("redo-page/new-page").Push()`,
			"in `redo-page/new-page` \"the new page\": its todos are its work, and none can be done now (mem.Show(\"redo-page/new-page\") says why); once they are closed, pop it.",
			"in `new-page` \"the new page\"; none of its todos can be done now",
		},
		{
			"a result the code computed", `mem.Pop("the sum is " + strconv.Itoa(n))`,
			"done `redo-page/sum-lines` → the sum is 42\nnext: `redo-page/print-sum`: mem.Next(), if what you were asked goes on to it",
			"done `sum-lines` → the sum is 42; next: `print-sum`",
		},
		{
			"dropped with its todos", `mem.Drop("redo-page/new-page", "not now")`,
			"dropped `redo-page/new-page`, with its open todos `redo-page/new-page/read-app` and `redo-page/new-page/add-page`; next: `redo-page/test-page`",
			"dropped `new-page`, with its open todos `read-app` and `add-page`; next: `test-page`",
		},
		{
			"a pop, whose code names nothing", `mem.Pop("wrote it")`,
			"done `write-page`\nits thoughts, kept: `port`: 8080\n" + cut + "\nnext: `test-page`: mem.Frame(\"test-page\").Push(), if what you were asked goes on to it; if not, stop and say what is done",
			"done `write-page`; next: `test-page`",
		},
		{
			"two todos done keep their names", `mem.Done("a1", "x"); mem.Done("b1", "y")`,
			"done `a1`; next: `b1`\ndone `b1`", "done `a1`; next: `b1`\ndone `b1`",
		},
		{
			"a result cut to what mem keeps", `mem.Done("a1", "long")`,
			"done `a1`, its result cut to 1000 bytes; next: `b1`", "done, its result cut to 1000 bytes; next: `b1`",
		},
		{
			"the last of a plan", `mem.Pop("all of it holds")`,
			"done `redo-page`\nThat closes `redo-page`, the whole plan: its work is done and stays done, though it is out of your context now. Tell the user what came of it.",
			"done `redo-page`",
		},
		{
			"a todo entered", `mem.Frame("asked-first-slide").Push()`,
			"in `redo-later-slides` \"asked: Redo later slides\": do it now, with your tools; once what they return shows it done, pop it with that and what the next todo needs. Everything from here until the pop is removed.\nthoughts on it: `words`: the user's words: the first slide is good\n`asked-first-slide` is `redo-later-slides` now; both names reach it.",
			"in `redo-later-slides` \"Redo later slides\"",
		},
		{
			"another's thought on it is news", `mem.Next()`,
			"in `x`: its todos are done; pop it with what came of them.\nthoughts on it: `spec`: the flag is --loud",
			"in `x`\nthoughts on it: `spec`: the flag is --loud",
		},
		{
			// The plan given the model where it lacks it is the model's
			// (spec/DECISIONS.md item 526): the person has the task list.
			"a todo entered with its plan", `mem.Frame("flaky/cause").Push()`,
			"in `cause` \"cause\": do it now, with your tools; once what they return shows it done, pop it.\nits plan so far:\n  `flaky` \"flaky\"\n    [x] `repro` \"repro\" → fails 1 in 20 (done by session s1)\n    `cause` \"cause\"  ← you are here\nsession p3 also works on this plan now: keep to this todo's files.",
			"in `cause` \"cause\"\nsession p3 also works on this plan now: keep to this todo's files.",
		},
		{
			"a pop back with the plan", `mem.Pop("read all four")`,
			"done `read-files`\nEverything since you entered `read-files` was removed from your context: this result stays; the user still sees all of it.\nyour plan so far:\n  `review-files` \"review the files\"  ← you are here\n    [x] `check-names` \"check the names\" → the names are fine",
			"done `read-files`",
		},
		{
			"a refusal", `mem.Pop("done")`,
			"ERROR — nothing from this call was kept: `new-page` has 3 open todos, `read-app`, `add-page` and `test-page`: do or drop them first\nfailed · mem · ran 13ms\n",
			"nothing kept: `new-page` has 3 open todos, `read-app`, `add-page` and `test-page`: do or drop them first",
		},
	} {
		if !strings.Contains(c.receipt, " · mem · ran ") {
			c.receipt, c.want = c.receipt+"\n"+kept, c.want+"\n"+kept
		}
		if got := briefReceipt(c.receipt, c.code); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	// What code that is not on mem prints is its own.
	other := "done `a`\nnext: `b`: mem.Next(), if what you were asked goes on to it\nok · VM scratch · 1k of 1G gas"
	if got := briefReceipt(other, `println("done")`); got != other {
		t.Errorf("the output of other code was changed: %q", got)
	}
}

// A mem call that asks the user something shows the question once: in its
// code. Its receipt says what mem did with it.
func TestGnoCallQuestionShownOnce(t *testing.T) {
	g := newRig(t, 100, 30, text.NoColor)
	g.keys(`"ask me" <Enter>`).start()
	code := `mem.Ask("decode", "Open the gno.world chat and run /agent studio-kid from your browser, then paste me the key.")`
	args := map[string]any{"name": "mem", "code": code}
	g.ev(toolCall("c1", "gnovm_run"), replyEnd(core.StopToolUse), toolStart("c1", "gnovm_run", args), toolEnd("c1", "gnovm_run", args,
		core.ToolResult{Content: []core.Block{core.Text("asked `decode/open-the-gno-world-chat` \"Open the gno.world chat and run /agent studio-kid from your browser, then pas…\" (for the user); `decode` waits on it\n")}}, 0))
	g.once("Open the gno.world chat and run /agent studio-kid")
	g.committedHas("asked `decode/open-the-gno-world-chat` (for the user); `decode` waits on it")
}
