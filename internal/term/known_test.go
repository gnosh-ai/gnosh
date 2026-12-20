package term

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/term/vtest"
)

// tallList is a list of commands as typing "/" opens it, with the prompt
// box and the status line under it: taller than the rows the rigs have
// below their conversation.
var tallList = []string{"/help", "/exit", "/restart", "/update", "/clear", "/model", "> /", "status"}

// tmuxRig is liftRig on a terminal that wraps its lines again when it is
// resized, as tmux does, with lines of conversation too long for a
// narrower window.
func tmuxRig(t *testing.T) (*Renderer, *vtest.Screen, []string) {
	t.Helper()
	scr := vtest.New(30, 10)
	scr.SetScrollOnClear(true)
	scr.SetReflow(true)
	r := NewRenderer(scr, 30, 10, vtest.Width)
	told(r, scr)
	var said []string
	for i := 0; i < 20; i++ {
		l := fmt.Sprint("line ", i)
		if i%4 == 1 {
			l = (fmt.Sprintf("line %d, a long one ", i) + strings.Repeat("x", 28))[:28]
		}
		said = append(said, l)
		if err := r.CommitLive([]string{l}, restRegion, 1, 2); err != nil {
			t.Fatal(err)
		}
	}
	sameRow(t, r, scr, "the conversation")
	return r, scr, said
}

// noGap fails if the screen has a blank row with text above and below it.
func noGap(t *testing.T, scr *vtest.Screen, after string) {
	t.Helper()
	lines := scr.Lines()
	seen, blank := false, 0
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			if seen {
				blank++
			}
			continue
		}
		if seen && blank > 0 {
			t.Fatalf("after %s the screen has %d blank rows in the middle:\n%s", after, blank, scr.Dump())
		}
		seen = true
	}
}

// readsOn fails unless the rows above the region read as the end of what
// was said: no line left out, none twice, none out of order. Spaces are
// left out of the reading, since a row the terminal wrapped a line onto
// ends where the screen's rows lose their trailing spaces.
func readsOn(t *testing.T, scr *vtest.Screen, said []string, regionRows int, after string) {
	t.Helper()
	lines := scr.Lines()
	squeeze := func(rows []string) string { return strings.ReplaceAll(strings.Join(rows, ""), " ", "") }
	got := squeeze(lines[:len(lines)-regionRows])
	if !strings.HasSuffix(squeeze(said), got) {
		t.Fatalf("after %s the rows above the region do not read as the end of the conversation:\n  %q\n%s", after, lines, scr.Dump())
	}
}

// keptInOrder fails unless every line said is in the terminal, in order.
func keptInOrder(t *testing.T, scr *vtest.Screen, said []string, after string) {
	t.Helper()
	// Spaces are left out, as in readsOn: a wrapped line's rows lose them.
	all := strings.ReplaceAll(strings.Join(scr.AllLines(), ""), " ", "")
	at := 0
	for _, l := range said {
		l = strings.ReplaceAll(l, " ", "")
		i := strings.Index(all[at:], l)
		if i < 0 {
			t.Fatalf("after %s the terminal lost %q:\n%s", after, l, scr.Dump())
		}
		at += i + len(l)
	}
}

// pieces breaks a line where a terminal that wraps it breaks it, and each
// row keeps the line's colours from where it begins.
func TestPiecesWrapAsTheTerminalDoes(t *testing.T) {
	r := NewRenderer(&strings.Builder{}, 10, 5, vtest.Width)
	r.cols = 25
	l := r.prepare("\x1b[2mdim and \x1b[1mbold\x1b[0m plain words after it")
	r.cols = 10
	p := r.pieces(l)
	rows, _ := r.wrapRows(l.plain, 10, 0)
	if len(p) != rows {
		t.Fatalf("%d pieces, the terminal wraps it onto %d rows", len(p), rows)
	}
	var plain strings.Builder
	for _, q := range p {
		if q.width > 10 {
			t.Fatalf("a piece is %d cells wide, more than the 10 there are: %q", q.width, q.plain)
		}
		plain.WriteString(q.plain)
	}
	if plain.String() != l.plain {
		t.Fatalf("the pieces read %q, the line %q", plain.String(), l.plain)
	}
	if !strings.HasPrefix(p[1].text, "\x1b[2m\x1b[1m") {
		t.Fatalf("the second piece does not open with the styles in force: %q", p[1].text)
	}
	if !strings.HasPrefix(p[2].text, "\x1b[0m") || strings.Contains(p[2].text, "\x1b[2m") {
		t.Fatalf("the third piece carries styles that ended before it: %q", p[2].text)
	}
	r.SetReflow(false)
	if p := r.pieces(l); len(p) != 1 || p[0].plain != "dim and bo" {
		t.Fatalf("a terminal that cuts lines shows %q", p[0].plain)
	}
}

// The window of a tmux session two windows of different sizes are on is
// resized to the one typed into, and the key typed opens the list of
// commands: the list lifts the conversation as soon as the terminal has
// said where the cursor is, and leaves no blank rows when it narrows
// (Jae, 19 December 2026: "fix the whitespace issue, too many blank lines
// etc."). The renderer used to forget every row above the prompt box at a
// resize, so the list pushed the conversation into the scrollback, and
// the rows it gave up as it narrowed stood blank.
func TestListAfterAResizeLeavesNoBlankRows(t *testing.T) {
	r, scr, said := tmuxRig(t)
	scr.Resize(24, 9)
	if err := r.Resize(24, 9); err != nil {
		t.Fatal(err)
	}
	r.AskedCursor()
	asked, _ := scr.Cursor()
	back := len(scr.Scrollback())

	// The key comes before the answer: the list waits for it, at the
	// rows the region has.
	r.SetTransient(true)
	if err := r.SetLive(tallList, 6, 3); err != nil {
		t.Fatal(err)
	}
	if !r.held {
		t.Fatal("the list was drawn whole before the terminal said where the cursor is")
	}
	if got := len(scr.Scrollback()); got != back {
		t.Fatalf("the list pushed %d rows into the scrollback before the answer", got-back)
	}
	r.CursorAnswer(asked + 1)
	if r.lift == nil {
		t.Fatalf("the answer did not lift the conversation for the list\n%s", scr.Dump())
	}
	sameRow(t, r, scr, "the answer")
	if got := lastRows(scr, len(tallList)); !reflect.DeepEqual(got, tallList) {
		t.Fatalf("the list is not drawn whole on the bottom rows: %q\n%s", got, scr.Dump())
	}

	// Narrowed by typing, and closed.
	narrow := []string{"/restart", "> /restart", "status"}
	if err := r.SetLive(narrow, 1, 10); err != nil {
		t.Fatal(err)
	}
	noGap(t, scr, "the list narrowed")
	r.SetTransient(false)
	if err := r.SetLive(restRegion, 1, 2); err != nil {
		t.Fatal(err)
	}
	sameRow(t, r, scr, "the list closed")
	noGap(t, scr, "the list closed")
	readsOn(t, scr, said, len(restRegion), "the list closed")
	keptInOrder(t, scr, said, "the list closed")
	sane(t, scr, "the list closed")
}

// The key reaches gnosh before the resize does: the list has lifted the
// conversation when the terminal rearranges the screen. The rows the lift
// drew off the top come back when the list narrows, in place of blank
// rows, and the screen reads on without a jump. Made shorter, the terminal
// pushes rows of the lifted screen into the scrollback; made taller, it
// brings rows back from it. Either way no row is lost from the screen and
// none is left blank.
func TestResizeDuringALiftLeavesNoBlankRows(t *testing.T) {
	for _, size := range []struct{ cols, rows int }{{24, 9}, {30, 13}, {20, 12}} {
		t.Run(fmt.Sprintf("%dx%d", size.cols, size.rows), func(t *testing.T) {
			r, scr, said := tmuxRig(t)
			r.SetTransient(true)
			if err := r.SetLive(tallList, 6, 3); err != nil {
				t.Fatal(err)
			}
			if r.lift == nil {
				t.Fatal("the list did not lift the conversation")
			}
			scr.Resize(size.cols, size.rows)
			if err := r.Resize(size.cols, size.rows); err != nil {
				t.Fatal(err)
			}
			if err := r.SetLive(tallList, 6, 3); err != nil {
				t.Fatal(err)
			}
			told(r, scr)
			if err := r.SetLive(tallList, 6, 3); err != nil {
				t.Fatal(err)
			}
			sameRow(t, r, scr, "the resize")

			narrow := []string{"/restart", "> /restart", "status"}
			if err := r.SetLive(narrow, 1, 10); err != nil {
				t.Fatal(err)
			}
			noGap(t, scr, "the list narrowed")
			r.SetTransient(false)
			if err := r.SetLive(restRegion, 1, 2); err != nil {
				t.Fatal(err)
			}
			sameRow(t, r, scr, "the list closed")
			noGap(t, scr, "the list closed")
			readsOn(t, scr, said, len(restRegion), "the list closed")
			keptInOrder(t, scr, said, "the list closed")
			if got := lastRows(scr, len(restRegion)); !reflect.DeepEqual(got, restRegion) {
				t.Fatalf("the region is not on the bottom rows: %q\n%s", got, scr.Dump())
			}
			sane(t, scr, "the list closed")
		})
	}
}

// /restart: the renderer of the gnosh that starts in the same terminal is
// handed what the one before it knew of the screen, and a list opened
// before it has drawn a screen's worth of its own lifts the conversation
// all the same. It used to scroll the conversation away and leave the
// rows it had taken blank: eleven of them between the "continue" Jae
// typed after a restart and the prompt box.
func TestRestartHandsTheScreenOn(t *testing.T) {
	r, scr, said := liftRig(t)
	if err := r.Clear(); err != nil {
		t.Fatal(err)
	}
	s, ok := r.State()
	if !ok {
		t.Fatal("the renderer said it knows nothing of the screen")
	}
	if s.Row != 7 || len(s.Lines) != 7 || s.Lines[6] != "line 19" {
		t.Fatalf("State is row %d with %q, want row 7 with the conversation's last seven rows", s.Row, s.Lines)
	}

	next := NewRenderer(scr, 30, 10, vtest.Width)
	next.Restore(s)
	told(next, scr)
	if len(next.past) != 7 {
		t.Fatalf("the new renderer took up %d rows, want 7", len(next.past))
	}
	banner := []string{"GNOSH", "model"}
	if err := next.CommitLive(banner, restRegion, 1, 2); err != nil {
		t.Fatal(err)
	}
	next.SetTransient(true)
	if err := next.SetLive(tallList, 6, 3); err != nil {
		t.Fatal(err)
	}
	if next.lift == nil {
		t.Fatalf("the list did not lift the conversation the gnosh before drew\n%s", scr.Dump())
	}
	next.SetTransient(false)
	if err := next.SetLive(restRegion, 1, 2); err != nil {
		t.Fatal(err)
	}
	wholeOnce(t, scr, append(said, banner...), restRegion, "the list closed")
}

// What a renderer is handed is taken up only when it fits: the terminal
// the same size, and the cursor where the other renderer left it.
func TestRestoreOnlyWhenItFits(t *testing.T) {
	r, scr, _ := liftRig(t)
	if err := r.Clear(); err != nil {
		t.Fatal(err)
	}
	s, _ := r.State()

	// A line written meanwhile: the cursor is a row lower.
	if _, err := scr.Write([]byte("someone else\r\n")); err != nil {
		t.Fatal(err)
	}
	moved := NewRenderer(scr, 30, 10, vtest.Width)
	moved.Restore(s)
	told(moved, scr)
	if len(moved.past) != 0 {
		t.Fatalf("rows taken up though the cursor was not where they were left: %d", len(moved.past))
	}

	// Another size.
	other := NewRenderer(scr, 40, 10, vtest.Width)
	other.Restore(s)
	if other.handed != nil {
		t.Fatal("rows drawn at another width were taken")
	}
}
