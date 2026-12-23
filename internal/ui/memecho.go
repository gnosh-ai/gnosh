package ui

import (
	"encoding/json"
	"go/scanner"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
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

// receipt is what a Gno call that went well returned, as the person is shown
// it: without what its code says, and, while detail is off, brief.
func (s *session) receipt(text string, input json.RawMessage) string {
	code := str(argsOf(input), "code")
	text = withoutEchoes(text, code)
	if s.detail {
		return text
	}
	return briefReceipt(text, code)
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
	for _, line := range lines {
		if forModel.MatchString(line) {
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
