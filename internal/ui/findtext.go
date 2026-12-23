package ui

import (
	"regexp"
	"regexp/syntax"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// What the find bar (find.go) searches: the words of the transcript view, as
// they were said and not as they were wrapped, and where on its rows a match
// is.

// passageKind is what a passage is, for the ticks that leave some out.
type passageKind uint8

const (
	passWords   passageKind = iota // what the person, the model and gnosh said
	passThought                    // the model's reasoning
	passTool                       // a call: its name, its input, its result
)

// A passage is a stretch of the view that is searched as one text: a prompt,
// a thought, an answer, a call's input, a result. No match runs from one
// passage into the next.
type passage struct {
	kind passageKind
	// entry is the entry of the conversation it is of, and piece which of that
	// entry's texts it is. A call's result has its number before it comes, so
	// that the texts after it keep theirs. arriving says the model writes it
	// still.
	entry, piece int
	arriving     bool
	// lines are its rows, row the first of them in the view, and runs where
	// its words are on them (Line counted from its first).
	lines []string
	row   int
	runs  []text.Run

	// words is the runs joined, made when a search first wants it, and lower
	// the same in lower case, byte for byte as long. at and end are where
	// each run begins and ends in words, and skip how many bytes of its row's
	// plain text stand before it.
	made          bool
	words, lower  string
	at, end, skip []int32
	// inOrder says the runs are in the order of their rows, which a table's,
	// a cell after the other, are not.
	inOrder bool

	// hits are the matches in it of the search numbered search.
	search int
	hits   []hit
}

// A hit is a match: the bytes of a passage's words it takes.
type hit struct{ from, to int32 }

// make joins the runs into the passage's words.
func (p *passage) make(m text.Metrics) {
	if p.made {
		return
	}
	p.made, p.inOrder = true, true
	var b strings.Builder
	n := len(p.runs)
	p.at, p.end, p.skip = make([]int32, n), make([]int32, n), make([]int32, n)
	line, plain := -1, ""
	for i, r := range p.runs {
		if i > 0 {
			switch r.Join {
			case text.JoinLine:
				b.WriteByte('\n')
			case text.JoinSpace:
				b.WriteByte(' ')
			}
		}
		if r.Line != line {
			p.inOrder = p.inOrder && r.Line > line
			line, plain = r.Line, text.Strip(p.lines[r.Line])
		} else {
			p.inOrder = false
		}
		from, to := byteAt(m, plain, r.From), len(plain)
		if r.To > 0 {
			to = max(byteAt(m, plain, r.To), from)
		}
		p.skip[i] = int32(from)
		p.at[i] = int32(b.Len())
		b.WriteString(plain[from:to])
		p.end[i] = int32(b.Len())
	}
	p.words = b.String()
}

// byteAt is where the cell of s begins, in bytes, or the end of s when s
// has fewer cells.
func byteAt(m text.Metrics, s string, cell int) int {
	if cell <= 0 {
		return 0
	}
	at, i := 0, 0
	for i < len(s) && at < cell {
		if s[i] < utf8.RuneSelf && (i+1 == len(s) || s[i+1] < utf8.RuneSelf) {
			at++
			i++
			continue
		}
		cl, w, _ := m.NextGrapheme(s[i:])
		at += w
		i += len(cl)
	}
	return i
}

// lowered is the passage's words in lower case.
func (p *passage) lowered() string {
	if p.lower == "" {
		p.lower = lowered(p.words)
	}
	return p.lower
}

// lowered is s in lower case, with every character as many bytes long as it
// was, so that a place in the one is the same place in the other. The few
// characters whose lower case is longer or shorter stay as they are.
func lowered(s string) string {
	change := func(r rune) rune {
		if l := unicode.ToLower(r); l != r && utf8.RuneLen(l) == utf8.RuneLen(r) {
			return l
		}
		return r
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= utf8.RuneSelf || c >= 'A' && c <= 'Z' {
			if !utf8.ValidString(s) {
				// (strings.Map writes what is not UTF-8 longer than it was.)
				return lowerASCII(s)
			}
			return strings.Map(change, s)
		}
	}
	return s
}

// lowerASCII is s with the letters A to Z in lower case.
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// rowOf is the row of the view that the byte at of the passage's words is on.
func (p *passage) rowOf(at int32) int {
	if len(p.runs) == 0 {
		return p.row
	}
	i := sort.Search(len(p.at), func(i int) bool { return p.at[i] > at }) - 1
	return p.row + p.runs[max(i, 0)].Line
}

// on is the place in the passage's words where the view's row begins, or
// where the last row of them over it does, and how many rows under that the
// row is: less than none over the first of them.
func (p *passage) on(row int) (at int32, below int) {
	below = row - p.rowOf(0)
	for i, r := range p.runs {
		if over := row - p.row - r.Line; over >= 0 {
			at, below = p.at[i], over
		}
	}
	return at, below
}

// after is where, in the passage's words, what is on the view's row and over
// it ends.
func (p *passage) after(row int) int32 {
	var at int32
	for i, r := range p.runs {
		if p.row+r.Line <= row {
			at = max(at, p.end[i])
		}
	}
	return at
}

// marks are the cells of the view's row that the passage's matches take, as
// bytes of the row's plain text; now is the match the view is at, or -1.
func (p *passage) marks(row, now int, look, lookNow string) (out []term.Mark) {
	line := row - p.row
	from, to := 0, len(p.runs)
	if p.inOrder {
		from = sort.Search(len(p.runs), func(i int) bool { return p.runs[i].Line >= line })
		to = min(from+1, to)
	}
	for i := from; i < to; i++ {
		if p.runs[i].Line != line {
			continue
		}
		first := sort.Search(len(p.hits), func(h int) bool { return p.hits[h].to > p.at[i] })
		for h := first; h < len(p.hits) && p.hits[h].from < p.end[i]; h++ {
			on := look
			if h == now {
				on = lookNow
			}
			a, b := max(p.hits[h].from, p.at[i]), min(p.hits[h].to, p.end[i])
			out = append(out, term.Mark{From: int(a - p.at[i] + p.skip[i]), To: int(b - p.at[i] + p.skip[i]), On: on})
		}
	}
	slices.SortFunc(out, func(a, b term.Mark) int { return a.From - b.From })
	return out
}

// findOptions are the ticks of the find bar. The zero value is how they
// stand at first: thoughts and tools are searched.
type findOptions struct {
	matchCase, word, regex bool
	noThoughts, noTools    bool
}

// leavesOut reports whether the options leave passages of that kind out.
func (o findOptions) leavesOut(k passageKind) bool {
	return k == passThought && o.noThoughts || k == passTool && o.noTools
}

// A pattern finds what the find bar asks for in a passage.
type pattern struct {
	words string
	opt   findOptions
	// re is the regular expression, and atWord the same held to the place it
	// is tried at and to the end of a word.
	re, atWord *regexp.Regexp
}

// newPattern reads what was typed. An expression that cannot be read is an
// error in a few words.
func newPattern(query string, opt findOptions) (*pattern, error) {
	pt := &pattern{words: query, opt: opt}
	if !opt.regex {
		if !opt.matchCase {
			pt.words = lowered(query)
		}
		return pt, nil
	}
	if _, err := syntax.Parse(query, syntax.Perl); err != nil {
		if se, ok := err.(*syntax.Error); ok {
			return nil, regexError(se.Code.String())
		}
		return nil, err
	}
	// ^ and $ are the ends of a line, as in every search of a file.
	flags := "(?m)"
	if !opt.matchCase {
		flags = "(?mi)"
	}
	var err error
	if pt.re, err = regexp.Compile(flags + query); err != nil {
		return nil, err
	}
	if opt.word {
		pt.atWord, err = regexp.Compile(flags + `\A(?:` + query + `)\b`)
	}
	return pt, err
}

// regexError is what is wrong with a regular expression.
type regexError string

func (e regexError) Error() string { return string(e) }

// in returns the matches in the passage's words, in their order.
func (pt *pattern) in(p *passage) (out []hit) {
	s := p.words
	if pt.re != nil {
		last := 0
		for _, at := range pt.re.FindAllStringIndex(s, -1) {
			from, to := at[0], at[1]
			if from < last {
				continue // (In the longer reading of the one before.)
			}
			if pt.opt.word && !wholeWord(s, from, to) {
				// Another way to read it may end with the word: of
				// err|error, the longer.
				alt := pt.atWord.FindStringIndex(s[from:])
				if alt == nil || !wholeWord(s, from, from+alt[1]) {
					continue
				}
				to = from + alt[1]
			}
			if to > from {
				out = append(out, hit{int32(from), int32(to)})
				last = to
			}
		}
		return out
	}
	if pt.words == "" {
		return nil
	}
	if !pt.opt.matchCase {
		s = p.lowered()
	}
	for at := 0; ; {
		i := strings.Index(s[at:], pt.words)
		if i < 0 {
			return out
		}
		from, to := at+i, at+i+len(pt.words)
		if pt.opt.word && !wholeWord(s, from, to) {
			_, size := utf8.DecodeRuneInString(s[from:])
			at = from + size
			continue
		}
		out = append(out, hit{int32(from), int32(to)})
		at = to
	}
}

// wholeWord reports whether s[from:to] ends no word in its middle: where it
// begins or ends with a letter or a digit, none goes on beside it. (The n of
// a \n before it, as a call's input has at the start of every line, is part of
// no word.)
func wholeWord(s string, from, to int) bool {
	first, _ := utf8.DecodeRuneInString(s[from:to])
	last, _ := utf8.DecodeLastRuneInString(s[from:to])
	before, _ := utf8.DecodeLastRuneInString(s[:from])
	after, _ := utf8.DecodeRuneInString(s[to:])
	return !(inWord(first) && inWord(before) && !escaped(s[:from])) && !(inWord(last) && inWord(after))
}

// escaped reports whether s ends with one of the escape sequences JSON has
// for a character: \n or \u003c, and not \\n, a backslash and an n.
func escaped(s string) bool {
	n := len(s)
	switch {
	case n >= 2 && s[n-2] == '\\' && strings.IndexByte("nrtbf", s[n-1]) >= 0:
		n--
	case n >= 6 && s[n-6] == '\\' && s[n-5] == 'u':
		n -= 5
	default:
		return false
	}
	slashes := n - len(strings.TrimRight(s[:n], `\`))
	return slashes%2 == 1
}

// inWord reports whether r is part of a word.
func inWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}
