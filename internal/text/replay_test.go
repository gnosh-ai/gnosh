package text

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/term/vtest"
)

func TestReplay(t *testing.T) {
	red, green, off := "\x1b[31m", "\x1b[32m", "\x1b[0m"
	for _, c := range []struct {
		name string
		in   string
		want string
		over int
	}{
		// How a manual page marks bold and underline, which is what "man
		// diff" and "git help log" print.
		{"bold", "N\bNA\bAM\bME\bE", "NAME", 0},
		{"underline", "_\bN_\bA_\bM_\bE", "NAME", 0},
		{"bold and underline", "_\bN\bN_\bA\bA", "NA", 0},
		{"among plain text", "the N\bNA\bAM\bME\bE line", "the NAME line", 0},
		{"bold in a wide character", "日\b\b日本\b\b本", "日本", 0},

		// Backspace.
		{"at the start of the line there is nothing to go back over", "\babc", "abc", 0},
		{"more backspaces than characters", "ab\b\b\b\bc", "cb", 1},
		{"it does not cross a line ending", "ab\n\bc", "ab\nc", 0},
		{"with nothing drawn after it", "abc\b", "abc", 0},
		{"a spinner", "|\b/\b-\b\\", "\\", 3},
		{"over an underscore, then erased", "_\b_\b\x1b[K", "", 1},

		// Carriage return.
		{"a meter's last state", "10%\r 50%\r100%", "100%", 4},
		{"a shorter state leaves the end of the longer one", "abcdef\rxy", "xycdef", 2},
		{"the same state drawn again", "50%\r50%", "50%", 0},
		{"a line ending is not a return", "one\r\ntwo\r\n", "one\r\ntwo\r\n", 0},
		{"each line is its own", "10%\r100%\ndone", "100%\ndone", 1},
		{"with nothing after it", "abc\r", "abc", 0},
		{"before a line ending", "10%\r100%\r\n", "100%\r\n", 1},
		{"two returns before a line feed", "abc\r\r\n", "abc\r\n", 0},
		{"spaces a command wrote stay", "abc   \rxyz", "xyz   ", 3},
		{"drawing spaces over text", "abc\r   \rx", "x  ", 3},

		// Erase in line.
		{"to the end of the line", "Downloading 10%\r\x1b[KDone", "Done", 14},
		{"where there is nothing to erase, as git writes it", "remote: done.\x1b[K\n", "remote: done.\n", 0},
		{"to the end, from the middle", "abcdef\b\b\b\x1b[0K", "abc", 3},
		{"from the start through the cursor", "abcdef\b\b\x1b[1Kx", "    xf", 5},
		{"all of the line, with the cursor left where it was", "abc\x1b[2Kd", "   d", 3},
		{"again and again", "abc\x1b[2K\x1b[2K\x1b[K\x1b[1K", "", 3},
		{"the selective erase of the DEC terminals is another sequence", "ab\x1b[?Kc", "ab\x1b[?Kc", 0},
		{"half of a wide character", "日本\b\b\b\x1b[K", "", 2},

		// Tabs.
		{"a tab nothing draws over stays a tab", "a\tb\x1b[K", "a\tb", 0},
		{"a tab drawn into becomes the blanks it showed as", "a\tb\b\bX", "a      Xb", 0},
		{"a return, then text over a tab", "a\tb\rxyz", "xyz     b", 1},
		{"over what is drawn a tab only moves the cursor", "abcdefghij\r\tX", "abcdefghXj", 1},
		{"a tab past the end of what is drawn", "ab\r\t\tX", "ab      \tX", 0},
		{"an erased tab", "ab\t\r\x1b[Kc", "c", 2},

		// Wide characters and marks.
		{"over a wide character", "日本\b\bx", "日x", 1},
		{"over the second half of one", "日\bx", " x", 1},
		{"a wide character over two narrow ones", "ab\r日", "日", 2},
		{"a character and its mark go together", "e\u0301\bx", "x", 1},
		{"a mark after the cursor moved joins the character to its left", "ab\b\u0301", "a\u0301b", 0},
		{"a mark with nothing to join stays", "ab\r\u0301", "ab\u0301", 0},

		// Everything else stays.
		{"colours, in the order they were set", red + "10%" + off + "\r" + green + "100%" + off, red + off + green + "100%" + off, 1},
		{"a colour set before text that was erased", red + "abc\r\x1b[K" + off + "ok", red + off + "ok", 3},
		{"clearing the screen is not replayed", "ab\x1b[2Jc\bd", "ab\x1b[2Jd", 1},
		{"moving the cursor is not replayed", "ab\x1b[5;10Hc\bd", "ab\x1b[5;10Hd", 1},
		{"a backspace inside a window title is the title's", "\x1b]0;a\bb\x07text", "\x1b]0;a\bb\x07text", 0},
		{"a bell stays, before what was drawn next", "a\x07\rb", "\x07b", 1},
		{"a sequence at the end of a line has no cell", "ab\bc" + off, "ac" + off, 1},
		{"a sequence before a line ending", "a\bb\x1b[0m\r\n", "b\x1b[0m\r\n", 1},
		{"a return, a sequence, then the line feed", "ab\bc\r" + off + "\n", "ac\r" + off + "\n", 1},

		// A sequence that was cut short ends the replaying of its line.
		{"nothing is moved up against it", "ab\rX\x1b[\b\bK", "Xb\x1b[\b\bK", 1},
		// So does a byte that is not UTF-8. Here the two bytes of a combining
		// mark stand apart; with the return between them gone they would
		// read as the mark, which was never written.
		{"a byte that is not text", "ab\bc\xd9\r\x95\bx", "ac\xd9\r\x95\bx", 1},
		{"bytes that are not text at the start of a line", "\xfe\xff\bx\nab\bc", "\xfe\xff\bx\nac", 1},
		{"a character an escape sequence stands inside is still a character", "a\xc3\x1b[1m\xa9\bx", "ax", 1},
		{"but not one that a sequence cut short stands inside", "ab\bce\x1b\u0301\bx", "ace\x1b\u0301\bx", 1},
		{"the next line is replayed again", "a\x1b[\bb\nc\bd", "a\x1b[\bb\nd", 1},
		{"at the end of the output", "ab\bc\x1b[3", "ac\x1b[3", 1},
		{"a lone escape", "ab\bc\x1bé\bx", "ac\x1bé\bx", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, over := Replay(c.in)
			if got != c.want || over != c.over {
				t.Errorf("Replay(%q) = %q, %d; want %q, %d", c.in, got, over, c.want, c.over)
			}
			if again, more := Replay(got); again != got || more != 0 {
				t.Errorf("Replay(%q), replayed again, = %q, %d", c.in, again, more)
			}
		})
	}
}

func TestReplayReturnsItsArgument(t *testing.T) {
	// Output that draws over nothing is the common case, and is handed back
	// without a copy.
	for _, in := range []string{
		"",
		"one line\n",
		"crlf\r\nendings\r\n",
		"a\ttab\tand\tmore",
		"héllo wörld 日本語\n",
		"a\x1b[31mcoloured\x1b[0m word\n",
		"a title \x1b]0;with\ba backspace\x07 in it",
		"cut short \x1b[",
	} {
		if n := testing.AllocsPerRun(10, func() { Replay(in) }); n != 0 {
			t.Errorf("Replay(%q) allocated %v times", in, n)
		}
		if got, over := Replay(in); got != in || over != 0 {
			t.Errorf("Replay(%q) = %q, %d", in, got, over)
		}
	}
}

func TestReplayAmbiguousWidth(t *testing.T) {
	// "α" takes one cell, or two where ambiguous characters are wide, and a
	// backspace goes back one cell either way.
	in := "α\bx"
	if got, _ := Replay(in); got != "x" {
		t.Errorf("Replay(%q) = %q", in, got)
	}
	if got, _ := (Metrics{AmbiguousWide: true}).Replay(in); got != " x" {
		t.Errorf("with wide ambiguous characters, Replay(%q) = %q", in, got)
	}
}

// replayAlphabet is what the comparison with a terminal draws lines from:
// characters one and two cells wide, and everything Replay acts on.
var replayAlphabet = []string{
	"a", "b", "c", "_", " ", "日", "\t", "\b", "\b", "\r",
	"\x1b[K", "\x1b[0K", "\x1b[1K", "\x1b[2K", "\x1b[31m", "\x1b[0m",
}

// onScreen is what a terminal shows after in is written to an empty line of
// it: the terminal the renderer's own tests are run against.
func onScreen(in string) string {
	scr := vtest.New(replayScreen, 2)
	scr.SetWidth(Width)
	scr.WriteString(in)
	return scr.Line(0)
}

// replayScreen is how wide the terminal of onScreen is: wider than any line
// the comparisons draw, since Replay knows no width and never wraps.
const replayScreen = 400

// shown is what Replay's result looks like on a screen, for comparing with
// one: without its colours, its tabs as the blanks they show as, and
// without the blanks at its end, which a screen does not tell from cells
// that were never drawn in.
func shown(out string) string {
	return strings.TrimRight(ExpandTabs(Strip(out), replayTabStop, 0), " ")
}

func TestReplayAgainstATerminal(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var in strings.Builder
		for range 1 + rng.IntN(24) {
			in.WriteString(replayAlphabet[rng.IntN(len(replayAlphabet))])
		}
		out, _ := Replay(in.String())
		if got, want := shown(out), onScreen(in.String()); got != want {
			t.Fatalf("Replay(%q) = %q, which shows as %q; a terminal shows %q", in.String(), out, got, want)
		}
	}
}

func FuzzReplay(f *testing.F) {
	for _, seed := range []string{
		"N\bNA\bA", "10%\r100%", "\x1b[31mred\x1b[0m", "a\r\nb", "e\u0301\bx", "\x1b[2J", "\xfe\r", "0\xd9\r\x1b\x95\r", "\ufe0f\r\x1b\ufe0f\r",
		"日\bx", "a\tb\rxyz", "abc\x1b[1K", "ab\x1b[\bK", "\x1b]0;a\bb\x07", "a\x07\rb", "ab\r\u0301",
	} {
		f.Add(seed)
	}
	for _, seed := range fuzzSeeds() {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out, over := Replay(in)
		if over < 0 {
			t.Fatalf("Replay(%q) counted %d", in, over)
		}
		// Replaying what was replayed changes nothing.
		if again, more := Replay(out); again != out || more != 0 {
			t.Fatalf("Replay(%q) = %q, and replayed again %q, %d", in, out, again, more)
		}
		// Replay settles what draws over a line and keeps every other byte:
		// what it leaves out is backspaces, returns, erases, and the
		// characters that were drawn over, never more than it was given.
		if len(out) > len(in)+blanksFor(in) {
			t.Fatalf("Replay(%q) = %q, which is longer than what it was given allows", in, out)
		}
		if needsReplay(in) {
			return
		}
		if out != in || over != 0 {
			t.Fatalf("Replay(%q) = %q, %d, though nothing in it draws over anything", in, out, over)
		}
		// A line that draws over nothing comes out as it went in, also when
		// another line of the same output is replayed.
		if got, _ := Replay("x\by\n" + in); got != "y\n"+in {
			t.Fatalf("Replay(%q) = %q", "x\by\n"+in, got)
		}
	})
}

// blanksFor is the most blanks Replay can write for cells that the output
// in moved the cursor over without drawing in them: a tab moves it at most
// one stop, and nothing else moves it forward without drawing.
func blanksFor(in string) int {
	return strings.Count(in, "\t") * replayTabStop
}

func FuzzReplayAgainstATerminal(f *testing.F) {
	f.Add([]byte{0, 7, 0, 9, 1, 10})
	f.Add([]byte{5, 7, 0, 6, 9, 2, 12})
	f.Fuzz(func(t *testing.T, picks []byte) {
		if len(picks) > 24 {
			picks = picks[:24]
		}
		var in strings.Builder
		for _, p := range picks {
			in.WriteString(replayAlphabet[int(p)%len(replayAlphabet)])
		}
		out, _ := Replay(in.String())
		if got, want := shown(out), onScreen(in.String()); got != want {
			t.Fatalf("Replay(%q) = %q, which shows as %q; a terminal shows %q", in.String(), out, got, want)
		}
	})
}
