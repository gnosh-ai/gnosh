package ui

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// withoutEchoes takes out of a Gno call's receipt, as the person is shown
// it, the quoted texts that the call's own code holds. mem's receipt names
// what a call made by its name and its title, and the title is words the
// code just above gave it: mem.Ask("x", "a long question") was shown with
// the question in the code, then again in "asked `x/a-long-question` "a
// long question…"" (Jae, 21 November 2026: "see clipboard... there's
// redundancy"). What mem decided stays: the name it chose, where the item
// went, what waits on it and what is next, with their titles, which the
// code does not hold. The model's copy of the receipt is not touched.
func withoutEchoes(receipt, code string) string {
	if !strings.Contains(receipt, `"`) {
		return receipt
	}
	lits := stringLiterals(code)
	if len(lits) == 0 {
		return receipt
	}
	var b strings.Builder
	for i := 0; i < len(receipt); {
		j := strings.IndexByte(receipt[i:], '"')
		if j < 0 {
			b.WriteString(receipt[i:])
			break
		}
		j += i
		q, err := strconv.QuotedPrefix(receipt[j:])
		if err != nil {
			b.WriteString(receipt[i : j+1])
			i = j + 1
			continue
		}
		v, err := strconv.Unquote(q)
		if err == nil && echoes(v, lits) {
			// The quoted text goes, and the space before it.
			b.WriteString(strings.TrimSuffix(receipt[i:j], " "))
		} else {
			b.WriteString(receipt[i : j+len(q)])
		}
		i = j + len(q)
	}
	return b.String()
}

// gnoResult is what a Gno call that went well came to, as the person is
// shown it: after the call's line when it is a few words (summary), else
// under it, led by the result mark (clipResult). With detail on it is the
// result whole, but for what its code says. With detail off (item 502):
//
//   - The status line is left out: how long the call ran, what it cost and
//     under which number it was kept is said to the model.
//   - A call that only read mem (onlyReads, and nothing was kept) returned
//     what the model reads: the search's rows, a todo in full, the outline.
//     Its line says how many lines came back, as a Read's does, and the
//     transcript view has them (Jae, 24 December 2026, of a mem.Find whose
//     rows filled the screen: "it is spamming the terminal. it should be
//     default folded up").
//   - What mem says of anything else is shown, brief (briefReceipt): a
//     change, and a call that changed nothing where it was meant to ("was
//     already done", "no next todo"). It stands under the call whatever its
//     length (item 518): a todo closed in a few words and one closed in a
//     line of the screen are read in one place (Jae, 29 December 2026, of
//     two pops, one shown on its call's line and one under it: "it's there
//     but inline, so inconsistent").
//
// below says the call's code has lines under its first: what would stand
// after that line then stands under the code, where it is read after it.
func (s *session) gnoResult(text string, input json.RawMessage, below bool) (summary string, under []string) {
	code := str(argsOf(input), "code")
	text = withoutEchoes(text, code)
	if s.detail {
		return "", s.clipResult(safeLines(text), detailLines)
	}
	said, status := splitStatus(briefReceipt(withoutNote(text), code))
	lines := nonBlank(safeLines(said))
	// A read whose answer was cut at the tool's limit has lost its status
	// line with its end.
	read := onlyReads(code) && (readOfMem.MatchString(status) || status == "" && len(lines) > 0 && cutShort.MatchString(lines[len(lines)-1]))
	// What mem says of any call but a read never stands on the call's line.
	receipt := !read && onMem.MatchString(status)
	// A search that could not look by meaning says so on its line too: what
	// it found, or did not, is by the words alone.
	caveat := ""
	if read && slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, wordsOnly) }) {
		caveat = " (" + wordsOnly + ")"
	}
	short := !receipt && len(lines) == 1 && s.m.Width(lines[0]) <= 60
	switch {
	case len(lines) == 0:
		return "", nil
	case read && len(lines) == 1 && nothingFound.MatchString(lines[0]):
		summary = "nothing found" + caveat
	case short && !below:
		summary = lines[0]
	case read && !short:
		summary = count(len(lines), "line", "lines") + caveat + s.detailTip()
	default:
		// (A few words under code are drawn as longer answers are.)
		return "", s.clipResult(lines, s.limit(receiptLines))
	}
	if below {
		return "", []string{s.resultNote(summary)}
	}
	return summary, nil
}

// memReads are mem's calls that only read it (gnovm's memReads, and
// Recall). Fact reads a fact it is given the name of and keeps one it is
// given the text of, which the call's status line tells apart.
var memReads = map[string]bool{
	"Find": true, "Show": true, "Recall": true, "JSON": true, "Tasks": true, "Check": true, "String": true, "Help": true, "Fact": true,
}

// onlyReads reports whether Gno code is nothing but reads of mem, each a
// statement of its own, as gnosh shows what they return: mem.Find("…"),
// mem.Show(), mem alone, or one of them printed. That a call kept nothing
// does not make it a read: mem.Pop of a todo already closed, mem.Next with
// nothing to go on to and a second mem.Done keep nothing either, and what
// they answer is what became of the call. Code that does not parse as
// statements is no read.
func onlyReads(code string) bool {
	f, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc _() {\n"+code+"\n}\n", parser.SkipObjectResolution)
	if err != nil || len(f.Decls) != 1 {
		return false
	}
	fn, ok := f.Decls[0].(*ast.FuncDecl)
	if !ok || fn.Body == nil || len(fn.Body.List) == 0 {
		return false
	}
	for _, st := range fn.Body.List {
		if e, ok := st.(*ast.ExprStmt); !ok || !readsMem(e.X, true) {
			return false
		}
	}
	return true
}

// readsMem reports whether x is a read of mem; a statement may also print
// reads.
func readsMem(x ast.Expr, statement bool) bool {
	switch x := x.(type) {
	case *ast.Ident:
		return x.Name == "mem"
	case *ast.ParenExpr:
		return readsMem(x.X, statement)
	case *ast.CallExpr:
		if id, ok := x.Fun.(*ast.Ident); ok && statement && (id.Name == "print" || id.Name == "println") && len(x.Args) > 0 {
			return !slices.ContainsFunc(x.Args, func(a ast.Expr) bool { return !readsMem(a, false) })
		}
		sel, ok := x.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "mem" || !memReads[sel.Sel.Name] {
			return false
		}
		// What a read is given is words: a call among them could be any.
		calls := false
		for _, a := range x.Args {
			ast.Inspect(a, func(n ast.Node) bool {
				_, is := n.(*ast.CallExpr)
				calls = calls || is
				return !calls
			})
		}
		return !calls
	}
	return false
}

// withoutNote is a call's result without the note of gnosh's it may begin
// with, for the model (a mem call typed as a command, which the loop sent
// to gnovm_run and said so): the note stands in a block of its own, joined
// to the result with nothing between.
func withoutNote(text string) string {
	if rest, ok := strings.CutPrefix(text, prompt.Open); ok {
		if _, after, ok := strings.Cut(rest, prompt.Close); ok {
			return strings.TrimLeft(after, "\n")
		}
	}
	return text
}

var (
	// statusLine is the line a Gno call's result ends with, before its
	// notes: whether it went well, on which machine, at what cost, and
	// whether it was kept (gnovmtools' statusLine).
	statusLine = regexp.MustCompile("^(?:ok|failed) · (?:mem|VM \\S+|a fresh program VM) · ")
	// readOfMem is the status line of a call on mem that kept nothing.
	readOfMem = regexp.MustCompile("^ok · mem · .* · nothing to keep$")
	// cutShort ends a result that was cut at the tool's limit (gnovmtools'
	// truncate), its status line with it.
	cutShort = regexp.MustCompile("^… \\(\\d+ more characters not shown\\)$")
	// nothingFound begins what a search of mem that found nothing says
	// (gnomem's Find, and the Recall of a mem input).
	nothingFound = regexp.MustCompile("^nothing in mem (?:matches|is about)\\b")
)

// wordsOnly is in what a search says when it could not look by meaning
// (gnomem's Find): then nothing found is not nothing there.
const wordsOnly = "the embedding server did not answer"

// splitStatus takes the status line out of what a Gno call returned: said
// is the rest, the notes after the line too, and status the line, or "" for
// a result without one (cut short at its limit, or not a run's). The last
// such line counts: one before it is what the call's own code printed.
func splitStatus(text string) (said, status string) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if statusLine.MatchString(lines[i]) {
			return strings.Join(append(lines[:i:i], lines[i+1:]...), "\n"), lines[i]
		}
	}
	return text, ""
}

// withoutStatus is what a Gno call returned without its status line.
func withoutStatus(text string) string {
	said, _ := splitStatus(text)
	return said
}

// The lines of a mem receipt that brief ones do without, or cut short.
var (
	// A close, the name of what it closed, and the rest of its line.
	closeLine = regexp.MustCompile("^(done|answered) `([^`]+)`(.*)$")
	// What is said to the model alone: what left its context, what a plan's
	// close means, a todo's new name, the thoughts and the words it was
	// given before, and, under a heading that says the call failed, that it
	// failed.
	forModel = regexp.MustCompile("^(?:Everything since you entered `|nothing came between, so nothing was removed from your context|" +
		"That closes `[^`]+`, the whole plan: |`[^`]+` is `[^`]+` now; both names reach it|its thoughts, kept: |" +
		"thoughts on it: `[^`]+`: the user's words(?: in full)?: [^`]*$|failed · mem · ran )")
	// The head of the plan given the model where it lacks it: what a push
	// or a pop back into a frame gives, its lines indented under it
	// (spec/DECISIONS.md item 526). The person has the task list.
	planHead = regexp.MustCompile("^(?:its plan|its todos|your plan) so far:$")
	// How to work the todo entered, with no todo of its own to do now, and
	// when to go on to the next.
	pushWork = regexp.MustCompile("^(in `[^`]+`(?: \"(?:[^\"\\\\]|\\\\.)*\")?): (?:do it now, with your tools|its todos are ).*$")
	noneNow  = regexp.MustCompile("^(in `[^`]+`(?: \"(?:[^\"\\\\]|\\\\.)*\")?): its todos are its work, and none can be done now .*$")
	goesOnTo = regexp.MustCompile("^(next: `[^`]+`): mem\\.(?:Next\\(\\)|Frame\\([^)]*\\)\\.Push\\(\\)), if what you were asked .*$")
	// The status line of a call on mem: what any other code printed is its
	// own.
	onMem = regexp.MustCompile("(?m)^(?:ok|failed) · mem · ran ")
	// A name in backticks.
	aName = regexp.MustCompile(todoName)
	// Where mem's lines name todos. What else they name (the command of a
	// probe, a fact), and what the call's own code printed, is left whole.
	todosNamed = []*regexp.Regexp{
		regexp.MustCompile("^(?:done|answered|dropped|reopened) " + todoName + "(?:, with (?:its open todos )?" + todoNames + ")?(?:$|[,;]| →)"),
		regexp.MustCompile("^(?:started|added|asked|left) " + todoName + "(?:$| \"| open: | \\(for the user\\))"),
		regexp.MustCompile("^in " + todoName + "(?:$|: | \"| \\(thought: |, the todo above )"),
		regexp.MustCompile("^noted on " + todoName + " as thought "),
		regexp.MustCompile("^(?:thought|probe) " + todoName + " (?:kept on|is now the todo) " + todoName),
		regexp.MustCompile("^nothing kept: " + todoName + " (?:has (?:an open todo|\\d+ open todos), " + todoNames + ": do or drop |" +
			"(?:is (?:done|dropped|held|asked of|for the user|on your stack)|was dropped|already has|waits)\\b)"),
		regexp.MustCompile("^no next todo: (?:nothing in )?" + todoName),
		regexp.MustCompile("^" + todoName + " (?:was already|is already done|is started already|waits|no longer waits|stays open)\\b"),
		regexp.MustCompile("(?:^|; )next: (?:pop |nothing in |you are back in )?" + todoName),
		regexp.MustCompile("; " + todoName + " waits on it$"),
		regexp.MustCompile("^its todo " + todoName + " was done by "),
	}
)

// A name in backticks, and a list of them, in the lines of a receipt.
const (
	todoName  = "`[\\p{Ll}\\p{Lo}\\p{N}-]+(?:/[\\p{Ll}\\p{Lo}\\p{N}-]+)*`"
	todoNames = todoName + "(?:(?:, | and )" + todoName + ")*(?: and \\d+ more)?"
)

// nothingKept begins what the model reads of a call that failed.
const nothingKept = "ERROR — nothing from this call was kept: "

// briefReceipt is what mem returned for a call, as the person is shown it
// while detail is off: what came of the call, without what is said to the
// model alone, and without the name of the one todo it closed when the code
// just above names it. Jae, 23 December 2026, of done lines that gave a
// todo's whole name, its task, its result and the next one's task: "way too
// verbose, most of that is already printed before". A mem.Done of one of a
// plan's todos reads "done; next: `add-the-page`".
func briefReceipt(receipt, code string) string {
	if !onMem.MatchString(receipt) {
		return receipt
	}
	lines := strings.Split(strings.TrimRight(receipt, "\n"), "\n")
	closes := 0
	for _, line := range lines {
		if closeLine.MatchString(line) {
			closes++
		}
	}
	lits := stringLiterals(code)
	var out []string
	closed := false // the last line kept is a close that names no next todo
	plan := false   // in a plan given the model, under its header
	for _, line := range lines {
		if plan = planHead.MatchString(line) || plan && strings.HasPrefix(line, "  "); plan || forModel.MatchString(line) {
			continue
		}
		if rest, ok := strings.CutPrefix(line, nothingKept); ok {
			line = "nothing kept: " + rest
		}
		line = noneNow.ReplaceAllString(line, "$1; none of its todos can be done now")
		line = pushWork.ReplaceAllString(line, "$1")
		line = goesOnTo.ReplaceAllString(line, "$1")
		line = strings.ReplaceAll(line, "` \"asked: ", "` \"")
		if closed && strings.HasPrefix(line, "next: ") {
			out[len(out)-1] += "; " + line
			closed = false
			continue
		}
		m := closeLine.FindStringSubmatch(line)
		closed = m != nil && !strings.Contains(m[3], "; ")
		if m != nil && closes == 1 && slices.ContainsFunc(lits, func(l string) bool { return l == m[2] || strings.HasSuffix(l, "/"+m[2]) }) {
			line = m[1] + m[3]
		}
		out = append(out, line)
	}
	return strings.Join(shortNames(out, lines), "\n")
}

// shortNames names todos by the last part of their names where the lines out
// say what became of them, but for those that end as another in receipt
// does: a model at the top of its plan is given names whole, to type, and
// the person reads only which todo it was.
func shortNames(out, receipt []string) []string {
	ends := map[string]string{} // a last part, and the one name that has it
	for _, line := range receipt {
		for _, n := range aName.FindAllString(line, -1) {
			n = strings.Trim(n, "`")
			end := lastPart(n)
			if was, ok := ends[end]; ok && was != n {
				n = ""
			}
			ends[end] = n
		}
	}
	shorten := func(part string) string {
		return aName.ReplaceAllStringFunc(part, func(s string) string {
			if n := strings.Trim(s, "`"); ends[lastPart(n)] == n {
				return "`" + lastPart(n) + "`"
			}
			return s
		})
	}
	for i := range out {
		for _, re := range todosNamed {
			out[i] = re.ReplaceAllStringFunc(out[i], shorten)
		}
	}
	return out
}

// lastPart is a todo's name without the names of the todos above it.
func lastPart(name string) string { return name[strings.LastIndexByte(name, '/')+1:] }

// echoes reports whether v, a text a receipt quotes, is one of the code's
// own texts: the same, or its beginning when the receipt cut it short
// ("…"). Line breaks and runs of spaces count as one space, as a receipt's
// line shows them (it writes a line break as " ⏎ "). A text of fewer than
// three letters is left: it says too little to be sure of.
func echoes(v string, lits []string) bool {
	cut := strings.HasSuffix(v, "…")
	v = oneSpaced(strings.TrimSuffix(v, "…"))
	if utf8.RuneCountInString(v) < 3 {
		return false
	}
	for _, l := range lits {
		l = oneSpaced(l)
		if l == v || cut && strings.HasPrefix(l, v) {
			return true
		}
	}
	return false
}

// oneSpaced is s with its line breaks and runs of spaces made single spaces.
func oneSpaced(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "⏎", " ")), " ")
}

// stringLiterals is the texts of the string literals in Gno code, which is
// Go's syntax. Code that does not scan whole gives what scanned.
func stringLiterals(code string) []string {
	if !strings.ContainsAny(code, "\"`") {
		return nil
	}
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(code))
	var s scanner.Scanner
	s.Init(file, []byte(code), func(token.Position, string) {}, 0)
	var out []string
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return out
		}
		if tok != token.STRING {
			continue
		}
		if v, err := strconv.Unquote(lit); err == nil {
			out = append(out, v)
		}
	}
}
