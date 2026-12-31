package ui

import (
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// The screen holds what a person wants of a call, and what the model alone
// is told is left to the transcript view (spec/DECISIONS.md item 502).

// gno is a call of gnovm_run on mem from its start to its end.
func (g *rig) gno(id, code, result string) *rig {
	g.t.Helper()
	args := map[string]any{"name": "mem", "code": code}
	return g.ev(toolCall(id, "gnovm_run"), replyEnd(core.StopToolUse), toolStart(id, "gnovm_run", args),
		toolEnd(id, "gnovm_run", args, core.ToolResult{Content: []core.Block{core.Text(result)}}, 0))
}

// found is what a search of mem returns: rows as gnomem's Find writes them,
// each two or three rows of the screen wide, and the call's status line.
func found(rows int) string {
	var b strings.Builder
	for i := range rows {
		b.WriteString("[x] `redo-the-page/measure-it/publish-and-verify-" + string(rune('a'+i)) + "` \"publish the page with its numbers and the log, then verify what is live\" → " +
			"Synced the local copy with the live one first (the diff showed it behind by one entry), appended the measured run, and checked the live page for both… (2026-12-22)\n")
	}
	return b.String() + "ok · mem · ran 47ms · nothing to keep\n"
}

// A read of mem is one row: what was asked, and how many lines came back.
// Jae, 24 December 2026, of a search whose rows filled his screen: "it is
// spamming the terminal. it should be default folded up".
func TestGnoReadFolds(t *testing.T) {
	g := newRig(t, 127, 40, text.NoColor)
	g.keys(`"what do we know" <Enter>`).start()
	g.gno("c1", `mem.Find("publish page verify live")`, found(9))
	g.once(`▸ mem.Find("publish page verify live") · 9 lines (Ctrl+O shows all of it)`)
	g.committedLacks("gnovm_run", "Synced the local copy", "ok · mem", "nothing to keep", "not shown")

	// A todo in full, and the outline: the same, and the key is said once.
	todo := "[?] `redo-the-page/ask-which-numbers` \"Which of the two runs should the page show, the first or the one after the fix?\" (under `redo-the-page` \"redo the page\")\n" +
		"  for the user\n  made by this session, changed 1d ago\nok · mem · ran 12ms · nothing to keep\n"
	g.gno("c2", `mem.Show("redo-the-page/ask-which-numbers")`, todo)
	g.once(`▸ mem.Show("redo-the-page/ask-which-numbers") · 3 lines`)
	g.committedLacks("for the user", "made by this session")
	// Reads stand right under each other, a row each.
	if !strings.Contains(g.scroll(), "(Ctrl+O shows all of it)\n▸ mem.Show(") {
		t.Fatalf("two reads of mem are not a row each, one under the other:\n%s", g.dump())
	}

	// A search that found nothing says so, and a few words are shown as
	// they are.
	g.gno("c3", `mem.Find("zebra crossing")`, "nothing in mem matches \"zebra crossing\", in its words or in meaning; mem.Show() lists 12 todos, 3 rules and 40 facts\nok · mem · ran 20ms · nothing to keep\n")
	g.once(`▸ mem.Find("zebra crossing") · nothing found`)
	g.gno("c4", `mem.Show()`, "mem is empty\nok · mem · ran 2ms · nothing to keep\n")
	g.once(`▸ mem.Show() · mem is empty`)

	// Code of several lines keeps its lines, and the count stands under
	// them, led by the result mark (item 518).
	g.gno("c5", "mem.Show(\"redo-the-page\")\nmem.Find(\"numbers\")", found(4))
	g.once("▸ mem.Show(\"redo-the-page\")\n  mem.Find(\"numbers\")\n  ⎿ 4 lines")
	g.show("reads of mem")
}

// With detail on a read is shown whole, its status line too, and the
// result mark leads the first line of a result that has words (item 518).
func TestGnoReadWholeWithDetail(t *testing.T) {
	g := newRig(t, 127, 60, text.NoColor)
	g.keys(`"what do we know" <Enter>`).start()
	g.s.detail = true
	g.gno("c1", `mem.Find("publish page verify live")`, found(3))
	g.committedHas(`mem.Find("publish page verify live")`, "publish-and-verify-a", "publish-and-verify-c", "Synced the local copy", "ok · mem · ran 47ms · nothing to keep")
	args := map[string]any{"code": "println()\nprintln(42)"}
	g.ev(toolCall("c2", "gnovm_run"), replyEnd(core.StopToolUse), toolStart("c2", "gnovm_run", args),
		toolEnd("c2", "gnovm_run", args, core.ToolResult{Content: []core.Block{core.Text("\n42\nok · VM scratch-1a2b3c4d · 5.69k of 1G gas (≈6µs at 1 ns/gas; ran 12µs) · memory 0.0 MB of 16.0 MB · nothing to keep\n")}}, 0))
	if !strings.Contains(g.scroll(), "\n  ⎿ 42\n    ok · VM scratch-1a2b3c4d") {
		t.Errorf("the mark does not lead the first line with words, four cells in:\n%s", g.dump())
	}
}

// What mem says of a change is shown, without the line that says how long
// the call ran and under which number it was kept: under the call, led by
// the result mark, however few its words (item 518).
func TestGnoChangeShown(t *testing.T) {
	g := newRig(t, 100, 40, text.NoColor)
	g.keys(`"plan it" <Enter>`).start()
	g.gno("c1", `mem.Todo("write the tests")`, "added `write-the-tests` \"write the tests\"\nok · mem · ran 3ms · kept as entry 12\n")
	g.once("▸ mem.Todo(\"write the tests\")\n  ⎿ added `write-the-tests`")
	g.gno("c2", `mem.Done("ship", "tagged v2")`,
		"done `ship` \"ship the release\" → tagged v2\nnext: `add-the-page`: mem.Next(), if what you were asked goes on to it\nok · mem · ran 13ms · kept as entry 13\n")
	g.once("▸ mem.Done(\"ship\", \"tagged v2\")\n  ⎿ done \"ship the release\" → tagged v2; next: `add-the-page`")
	// A change with a read after it: mem's words of both, on no more rows
	// than a receipt has.
	g.gno("c3", "mem.Think(\"the page is stale\")\nmem.Find(\"publish page\")", "noted on `redo-the-page` as thought `page-is-stale`\n"+strings.Replace(found(9), "nothing to keep", "kept as entry 14", 1))
	g.committedHas("noted on `redo-the-page` as thought `page-is-stale`", "more lines not shown")
	g.committedLacks("ok · mem", "kept as entry", "gnovm_run")
	block := g.scroll()[strings.LastIndex(g.scroll(), "▸ mem.Think("):]
	if rows := strings.Count(block, "\n") + 1; rows > 2+receiptLines+1 {
		t.Fatalf("a call's receipt took %d rows:\n%s", rows, block)
	}
	g.show("changes of mem")
}

// Two pops, one whose receipt is a few words and one whose receipt is a
// line of the screen, read alike: each under its call, led by the result
// mark, and neither taken for the code above it, which wraps onto rows set
// in two cells, as a result's were. A pop that failed and a call that was
// refused read the same way. Jae, 29 December 2026, of the first
// shown under its call and the second after it: "it's there but inline, so
// inconsistent", and "it should be visually distinguishable from the pop
// body" (item 518).
func TestGnoPopsReadAlike(t *testing.T) {
	g := newRig(t, 100, 40, text.NoColor)
	g.keys(`"draft and publish" <Enter>`).start()
	result := strings.Repeat("the page is drafted, published and checked; ", 4)
	g.gno("c1", `print(mem.Pop("`+result+`"))`,
		"done `documents-draft-publish`, its result cut to 1000 bytes; next: pop `patent-portfolio-review` with the evidence that it holds\nok · mem · ran 22ms · kept as entry 40\n")
	g.once("  \"))\n  ⎿ done `documents-draft-publish`, its result cut to 1000 bytes; next: pop `patent-portfolio-\n    review` with the evidence that it holds")
	if !strings.Contains(g.scroll(), "\n    review` with the evidence that it holds") {
		t.Errorf("the receipt's second row does not stand four cells in:\n%s", g.dump())
	}
	g.gno("c2", `print(mem.Pop("`+result+`"))`,
		"done `patent-portfolio-review`\nThat closes `patent-portfolio-review`, the whole plan: its work is done and stays done, though it is out of your context now. Tell the user what came of it.\nok · mem · ran 9ms · kept as entry 41\n")
	g.once("  \"))\n  ⎿ done `patent-portfolio-review`")
	// A pop that failed reads the same way, under its mark of failure.
	args := map[string]any{"name": "mem", "code": `mem.Pop("filed")`}
	g.ev(toolCall("c3", "gnovm_run"), replyEnd(core.StopToolUse), toolStart("c3", "gnovm_run", args),
		toolEnd("c3", "gnovm_run", args, core.ToolResult{IsError: true, Content: []core.Block{core.Text("ERROR — nothing from this call was kept: `file-it` has an open todo, `pay-the-fee`: do or drop it first\nfailed · mem · ran 3ms\n")}}, 0))
	g.once("✗ mem.Pop(\"filed\") · failed\n  ⎿ nothing kept: `file-it` has an open todo, `pay-the-fee`: do or drop it first")
	// So does why a call of several lines did not run.
	args = map[string]any{"name": "mem", "code": "mem.Todo(\"one\")\nmem.Todo(\"two\")"}
	no := toolEnd("c4", "gnovm_run", args, core.ErrorResult("This call did not run: the user refused it"), 0)
	no.Denied, no.Ran = true, false
	g.ev(toolStart("c4", "gnovm_run", args), no)
	g.once("✗ mem.Todo(\"one\") · not run\n  mem.Todo(\"two\")\n  ⎿ the user refused it")
	g.committedLacks("· done", "That closes")
	g.show("two pops")
}

// A machine of a name heads its call, and the session's own machine is
// headed by its code, without the status line.
func TestGnoOtherMachines(t *testing.T) {
	g := newRig(t, 100, 40, text.NoColor)
	g.keys(`"work it out" <Enter>`).start()
	status := "ok · VM scratch-1a2b3c4d · 5.69k of 1G gas (≈6µs at 1 ns/gas; ran 12µs) · memory 0.0 MB of 16.0 MB · nothing to keep\n"
	args := map[string]any{"code": "println(6 * 7)"}
	g.ev(toolCall("c1", "gnovm_run"), replyEnd(core.StopToolUse), toolStart("c1", "gnovm_run", args),
		toolEnd("c1", "gnovm_run", args, core.ToolResult{Content: []core.Block{core.Text("42\n" + status)}}, 0))
	g.once("▸ println(6 * 7) · 42")
	// What a program printed is its own: several lines of it are shown,
	// under the code and led by the result mark, so that none is taken for
	// the code.
	args = map[string]any{"code": "for i := 0; i < 3; i++ {\n\tprintln(i)\n}"}
	g.ev(toolCall("c2", "gnovm_run"), replyEnd(core.StopToolUse), toolStart("c2", "gnovm_run", args),
		toolEnd("c2", "gnovm_run", args, core.ToolResult{Content: []core.Block{core.Text("0\n1\n2\n" + status)}}, 0))
	g.once("▸ for i := 0; i < 3; i++ {\n      println(i)\n  }\n  ⎿ 0\n    1\n    2")
	// (once flattens the spaces: the rows are looked for as they stand.)
	if !strings.Contains(g.scroll(), "\n  }\n  ⎿ 0\n    1\n    2") {
		t.Errorf("a program's lines do not stand four cells in under the code's two:\n%s", g.dump())
	}
	args = map[string]any{"name": "calc", "code": "println(total)"}
	g.ev(toolCall("c3", "gnovm_run"), replyEnd(core.StopToolUse), toolStart("c3", "gnovm_run", args),
		toolEnd("c3", "gnovm_run", args, core.ToolResult{Content: []core.Block{core.Text("1200\nok · VM calc · 1k of 1G gas (≈1µs at 1 ns/gas; ran 9µs) · memory 0.1 MB of 16.0 MB · kept as entry 4\n")}}, 0))
	g.once("▸ gnovm_run calc\n  println(total)\n  ⎿ 1200")
	g.committedLacks("of 1G gas", "nothing to keep", "kept as entry")
	g.show("other machines")
}

// A call the gate refused says why, and not what the model is told to do
// about it. Jae's screen, 24 December 2026: "in general there's too much
// noise in the gnosh terminal".
func TestRefusalShowsWhy(t *testing.T) {
	g := newRig(t, 127, 40, text.NoColor)
	g.keys(`"look at it" <Enter>`).start()
	args := map[string]any{"command": "cat notes/send.sh; ls -la ~/.local/share/gnosh/inbox/"}
	refused := toolEnd("c1", "Bash", args, core.ErrorResult("This call did not run. The deny rule Read(//home/user/.local/share/gnosh/inbox) from gnosh's own secret files refuses this. Do what you can without it, and say what you could not do."), 0)
	refused.Denied, refused.Ran = true, false
	g.ev(toolStart("c1", "Bash", args), refused)
	g.once("· not run\n  The deny rule Read(//home/user/.local/share/gnosh/inbox) from gnosh's own secret files refuses this.\n")
	g.committedLacks("This call did not run", "Do what you can", "say what you could not do")

	// As a session's file of before holds it, and a no the person gave.
	old := toolEnd("c2", "Bash", args, core.ErrorResult("This call did not run. The deny rule Bash(cat:*) from the user's settings refuses this. Do the work another way if there is one, or say what you could not do."), 0)
	old.Denied, old.Ran = true, false
	g.ev(toolStart("c2", "Bash", args), old)
	g.committedHas("The deny rule Bash(cat:*) from the user's settings refuses this.").committedLacks("another way")
	no := toolEnd("c3", "Bash", args, core.ErrorResult("This call did not run: the user refused it, and said: not that folder"), 0)
	no.Denied, no.Ran = true, false
	g.ev(toolStart("c3", "Bash", args), no)
	g.committedHas("the user refused it, and said: not that folder")

	// With detail on, the refusal as the model read it.
	g.s.detail = true
	whole := toolEnd("c4", "Bash", args, core.ErrorResult("This call did not run. The deny rule Bash(ls:*) from the user's settings refuses this. Do what you can without it, and say what you could not do."), 0)
	whole.Denied, whole.Ran = true, false
	g.ev(toolStart("c4", "Bash", args), whole)
	g.committedHas("This call did not run. The deny rule Bash(ls:*)", "say what you could not do.")
	g.show("refusals")
}

// What stands under a call is limited in rows of the screen: lines that
// wrap take the rows they wrap to.
func TestLimitsCountRows(t *testing.T) {
	g := newRig(t, 80, 60, text.NoColor)
	g.keys(`"run it" <Enter>`).start()
	long := func(c string) string { return strings.Repeat(c+" ", 100) } // 200 cells: three rows of 78
	// A command's output: whole lines from its end, in five rows.
	args := map[string]any{"command": "./report"}
	out := long("a") + "\n" + long("b") + "\n" + long("c") + "\nshort-line\n"
	g.ev(toolStart("c1", "Bash", args), toolEnd("c1", "Bash", args, core.ToolResult{
		Content: []core.Block{core.Text(out)}, Meta: map[string]any{"exitCode": 0},
	}, 0))
	// (The line before them by its beginning, on the row that is left: an
	// error's own long line is not lost behind the short one that ends it.)
	g.once("1 earlier line and the rest of the next not shown").committedHas("b b b", "c c c", "short-line")
	g.committedLacks("a a a")
	block := g.scroll()[strings.LastIndex(g.scroll(), "$ ./report"):]
	if rows := strings.Count(block[:strings.Index(block, "short-line")], "\n"); rows != 1+tailLines {
		t.Fatalf("a command's output was shown on %d rows, not %d:\n%s", rows-1, tailLines, block)
	}
	// One line longer than the limit: its beginning, and that it goes on.
	args = map[string]any{"command": "./blob"}
	g.ev(toolStart("c2", "Bash", args), toolEnd("c2", "Bash", args, core.ToolResult{
		Content: []core.Block{core.Text(strings.Repeat("d ", 400) + "\n")}, Meta: map[string]any{"exitCode": 0},
	}, 0))
	g.once("the rest of that line not shown")
	block = g.scroll()[strings.LastIndex(g.scroll(), "$ ./blob"):]
	if rows := strings.Count(block[:strings.Index(block, "the rest of that line")], "\n"); rows != 1+tailLines {
		t.Fatalf("a line of ten rows was shown on %d rows, not %d:\n%s", rows-1, tailLines, block)
	}
	if !strings.Contains(block, "…") {
		t.Fatalf("the cut line does not say that it goes on:\n%s", block)
	}
	// A failure: the first lines, the last of them cut where the rows end.
	args = map[string]any{"pattern": "x"}
	g.ev(toolStart("c3", "Grep", args), toolEnd("c3", "Grep", args, core.ToolResult{
		Content: []core.Block{core.Text("alpha-line\n" + long("e") + "\n" + long("f") + "\nomega-line\n")}, IsError: true,
	}, 0))
	g.once("the rest of that line and 1 more line not shown")
	g.committedHas("alpha-line", "e e e", "f f f").committedLacks("omega-line")
	g.show("rows")
}

// That a call kept nothing does not make it a read: what mem answers a
// close of a todo already closed, or a Next with nothing to go on to, is
// what became of the call, and is shown. Only code that is nothing but
// reads folds.
func TestGnoKeptNothingIsNoRead(t *testing.T) {
	g := newRig(t, 127, 60, text.NoColor)
	g.keys(`"go on" <Enter>`).start()
	const nothing = "ok · mem · ran 9ms · nothing to keep\n"
	g.gno("c1", `mem.Pop("released 2.0.0")`, "`release` was already done → released 2.0.0 on the first of the month, with its notes: it is off your stack now\n"+nothing)
	g.committedHas("`release` was already done → released 2.0.0 on the first of the month, with its notes: it is off your stack now")
	g.gno("c2", `mem.Next()`, "no next todo: `ask-which-numbers` \"Which of the two runs should the page show?\" is asked of the user, and nothing else is open\n"+nothing)
	g.committedHas("no next todo: `ask-which-numbers`", "is asked of the user, and nothing else is open")
	g.committedLacks("1 line", "nothing to keep")

	// A read that is printed is a read; one whose words a call makes is not
	// known to be one.
	g.gno("c3", `println(mem.Find("publish page"))`, found(4))
	g.once(`▸ println(mem.Find("publish page")) · 4 lines`)
	g.gno("c4", `mem.Find(next())`, found(2))
	g.committedHas("publish-and-verify-b")

	// A search that could not look by meaning says so, whatever it found.
	g.gno("c5", `mem.Find("zebra crossing")`, "nothing in mem matches \"zebra crossing\": the embedding server did not answer this search, so it matched the words only; mem.Show() lists 12 todos, 3 rules and 40 facts\n"+nothing)
	g.once(`▸ mem.Find("zebra crossing") · nothing found (the embedding server did not answer)`)
	rows := found(3)
	rows = rows[:strings.Index(rows, "ok · mem")]
	g.gno("c6", `mem.Find("page numbers")`, rows+"(the embedding server did not answer this search, so it matched the words only)\n"+nothing)
	g.once(`▸ mem.Find("page numbers") · 4 lines (the embedding server did not answer)`)

	// A mem call typed as a command, which the loop sent here with a note
	// for the model in a block of its own.
	args := map[string]any{"name": "mem", "code": `mem.Find("lemur")`}
	g.ev(toolStart("c7", "gnovm_run", args), toolEnd("c7", "gnovm_run", args, core.ToolResult{Content: []core.Block{
		core.Text(prompt.Wrap("mem is called with gnovm_run, not as a command: it ran there.")),
		core.Text("nothing in mem matches \"lemur\", in its words or in meaning; mem.Show() lists 12 todos\n" + nothing),
	}}, 0))
	g.once(`▸ mem.Find("lemur") · nothing found`).committedLacks("mem is called with gnovm_run")

	// A read's answer cut at the tool's limit, its status line with it.
	g.gno("c8", `mem.Show()`, strings.Repeat("[ ] `a-todo` \"a todo\"\n", 40)+"… (1234 more characters not shown)")
	g.once("▸ mem.Show() · 41 lines")
	g.show("kept nothing")
}

// What is nothing but reads of mem, and what is not.
func TestOnlyReads(t *testing.T) {
	for code, want := range map[string]bool{
		`mem.Find("release key")`: true,
		`mem.Show()`:              true,
		"mem":                     true,
		"mem.Show(\"a\")\nmem.Find(\"b\") // both":   true,
		`println(mem.Find("x"))`:                     true,
		`print(mem.Show(), mem.Tasks())`:             true,
		`mem.Recall("x")`:                            true,
		`mem.Fact("release-day")`:                    true,
		`(mem.JSON("x"))`:                            true,
		`mem.Next()`:                                 false,
		`mem.Pop("done")`:                            false,
		`mem.Done("x", "y")`:                         false,
		"mem.Think(\"x\")\nmem.Find(\"y\")":          false,
		`x := mem.Find("y")`:                         false,
		`mem.Find(next())`:                           false,
		`println("hello")`:                           false,
		`println(mem.Find("x"), mem.Next())`:         false,
		`mem.Frame("x").Push()`:                      false,
		`other.Find("x")`:                            false,
		"package main\nfunc main() { mem.Show() }\n": false,
		`mem.Find("unclosed`:                         false,
		"":                                           false,
	} {
		if got := onlyReads(code); got != want {
			t.Errorf("onlyReads(%q) = %v, want %v", code, got, want)
		}
	}
}

// In the agent view a question's one line, and the watch screen's few
// rows, are for what is asked about, and a call on mem is its code's first
// line there too.
func TestAgentViewAskedAboutAndCallLine(t *testing.T) {
	text := app.WhyAsks + "A message from another machine (box2) is in this conversation.\nSee what came\n  $ rm -rf build"
	if got := askedAbout(text); got != "See what came\n  $ rm -rf build" {
		t.Errorf("askedAbout took %q of a question that begins with why", got)
	}
	// The reason last, as a mode that asks puts it, and a reason alone.
	for _, same := range []string{"  $ rm -rf build\n" + app.WhyAsks + "it removes files.", app.WhyAsks + "it removes files.", ""} {
		if got := askedAbout(same); got != same {
			t.Errorf("askedAbout(%q) = %q", same, got)
		}
	}
	h := callHead("/w", "/home/u", "gnovm_run", []byte(`{"name":"mem","code":"t := mem.Todo(\"write the tests\")\nmem.Push(t)"}`), nil)
	if got := callLine(h); got != `t := mem.Todo("write the tests")` {
		t.Errorf("a call on mem is %q in one line", got)
	}
	h = callHead("/w", "/home/u", "gnovm_run", []byte(`{"name":"calc","code":"println(total)"}`), nil)
	if got := callLine(h); got != "gnovm_run calc: println(total)" {
		t.Errorf("a call on a machine of a name is %q in one line", got)
	}
}
