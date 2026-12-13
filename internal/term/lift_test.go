package term

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/term/vtest"
)

// The live region gnosh shows when nothing is asked: the task list, the
// prompt box and the status line.
var restRegion = []string{"tasks", "> prompt", "status"}

// liftRig is a renderer on an emulated terminal of 30 by 10 that knows
// which row its cursor is on, with twenty lines of conversation said: the
// screen shows the last seven above the live region, and the scrollback
// the rest.
func liftRig(t *testing.T) (*Renderer, *vtest.Screen, []string) {
	t.Helper()
	scr := vtest.New(30, 10)
	// tmux's way with clearing is the one that punishes a mistake.
	scr.SetScrollOnClear(true)
	r := NewRenderer(scr, 30, 10, vtest.Width)
	told(r, scr)
	var said []string
	for i := 0; i < 20; i++ {
		l := fmt.Sprint("line ", i)
		said = append(said, l)
		if err := r.CommitLive([]string{l}, restRegion, 1, 2); err != nil {
			t.Fatal(err)
		}
	}
	sameRow(t, r, scr, "the conversation")
	want := []string{"line 13", "line 14", "line 15", "line 16", "line 17", "line 18", "line 19", "tasks", "> prompt", "status"}
	if got := scr.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the rig's screen is\n  %q\nwant\n  %q", got, want)
	}
	return r, scr, said
}

// wholeOnce fails unless the terminal holds every line said, once and in
// order, then the live region on the bottom rows, and no blank row
// anywhere: in the scrollback and on the screen alike.
func wholeOnce(t *testing.T, scr *vtest.Screen, said, region []string, after string) {
	t.Helper()
	want := append(append([]string{}, said...), region...)
	if got := scr.AllLines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after %s the terminal holds\n  %q\nwant\n  %q\n%s", after, got, want, scr.Dump())
	}
	if got := lastRows(scr, len(region)); !reflect.DeepEqual(got, region) {
		t.Fatalf("after %s the region is not on the bottom rows: %q\n%s", after, got, scr.Dump())
	}
	sane(t, scr, after)
}

// sane fails if the renderer left the terminal otherwise than it found
// it, or wrote what the terminal does not know.
func sane(t *testing.T, scr *vtest.Screen, after string) {
	t.Helper()
	if u := scr.Unhandled(); len(u) > 0 {
		t.Fatalf("after %s: sequences the terminal does not know: %q", after, u)
	}
	if scr.AltScreenEver() || scr.MouseEver() {
		t.Fatalf("after %s: the alternate screen or mouse reporting was turned on", after)
	}
	if !scr.Mode(7) {
		t.Fatalf("after %s: the terminal's line wrapping was left off", after)
	}
	if scr.WrapPending() {
		t.Fatalf("after %s: the cursor was left waiting to wrap", after)
	}
}

// A question taller than the rows below the conversation lifts the
// conversation: nothing goes into the scrollback. Taken back, it leaves
// no blank rows: the conversation is where it was, the line that records
// the question goes under it, and the box is on the bottom rows (Jae, 13
// December 2026: "[it] ux is broken right now", of twenty-one blank rows
// a release question left in his chat at home). Before, the question
// scrolled seven rows of the conversation into the scrollback, and when
// it went the rows it had taken stood blank above the box.
func TestQuestionLeavesNoBlankRows(t *testing.T) {
	r, scr, said := liftRig(t)
	back := scr.Scrollback()

	question := []string{
		"? Install gnosh 1.3.0?",
		"  what it changes, 1",
		"  what it changes, 2",
		"  what it changes, 3",
		"> 1. Not now",
		"  2. Yes",
		"  3. Skip",
		"keys",
		"status",
	}
	r.SetTransient(true)
	if err := r.SetLive(question, 4, 2); err != nil {
		t.Fatal(err)
	}
	sameRow(t, r, scr, "the question")
	if got := scr.Scrollback(); !reflect.DeepEqual(got, back) {
		t.Fatalf("the question pushed rows into the scrollback:\n  %q\nwas\n  %q", got, back)
	}
	want := append([]string{"line 19"}, question...)
	if got := scr.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("with the question up the screen is\n  %q\nwant\n  %q", got, want)
	}
	if row, col := scr.Cursor(); row != 5 || col != 2 {
		t.Fatalf("the cursor is on row %d col %d, want the question's row 5 col 2", row, col)
	}
	sane(t, scr, "the question")

	// Taken back unanswered: one line records it, and the box is back.
	r.SetTransient(false)
	record := "? Install 1.3.0? taken back"
	if err := r.CommitLive([]string{record}, restRegion, 1, 2); err != nil {
		t.Fatal(err)
	}
	sameRow(t, r, scr, "the question was taken back")
	said = append(said, record)
	wholeOnce(t, scr, said, restRegion, "the question was taken back")

	// The next lines go on from there, as always.
	for i := 20; i < 23; i++ {
		l := fmt.Sprint("line ", i)
		said = append(said, l)
		if err := r.CommitLive([]string{l}, restRegion, 1, 2); err != nil {
			t.Fatal(err)
		}
	}
	sameRow(t, r, scr, "more lines")
	wholeOnce(t, scr, said, restRegion, "more lines")
}

// The same question with the region not called transient scrolls the
// conversation and leaves the blank rows: what the interface does with
// what goes into the scrollback for good, such as a reply's rows.
func TestRegionNotTransientScrolls(t *testing.T) {
	r, scr, _ := liftRig(t)
	tall := []string{"a", "b", "c", "d", "e", "f", "g", "status"}
	if err := r.SetLive(tall, 0, 0); err != nil {
		t.Fatal(err)
	}
	if got := len(scr.Scrollback()); got != 13+5 {
		t.Fatalf("the scrollback has %d lines, want 18: the tall region scrolls\n%s", got, scr.Dump())
	}
	if err := r.SetLive(restRegion, 1, 2); err != nil {
		t.Fatal(err)
	}
	sameRow(t, r, scr, "the region shrank")
	want := []string{"line 18", "line 19", "", "", "", "", "", "tasks", "> prompt", "status"}
	if got := scr.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the screen is\n  %q\nwant\n  %q", got, want)
	}
}

// What is committed while the conversation is lifted shows above the
// region and stays out of the scrollback; when the region goes, it is
// committed for good, in order, after the conversation.
func TestLiftHoldsWhatIsCommitted(t *testing.T) {
	r, scr, said := liftRig(t)
	back := scr.Scrollback()
	menu := []string{"/model", "  a", "  b", "  c", "  d", "  e", "  f", "status"}
	r.SetTransient(true)
	if err := r.SetLive(menu, 1, 2); err != nil {
		t.Fatal(err)
	}
	if err := r.CommitLive([]string{"note: one"}, menu, 1, 2); err != nil {
		t.Fatal(err)
	}
	sameRow(t, r, scr, "a note while the menu is up")
	want := append([]string{"line 19", "note: one"}, menu...)
	if got := scr.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the screen is\n  %q\nwant\n  %q", got, want)
	}
	if err := r.CommitLive([]string{"note: two", "note: three"}, menu, 1, 2); err != nil {
		t.Fatal(err)
	}
	want = append([]string{"note: two", "note: three"}, menu...)
	if got := scr.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("the screen is\n  %q\nwant\n  %q", got, want)
	}
	if got := scr.Scrollback(); !reflect.DeepEqual(got, back) {
		t.Fatalf("lines went into the scrollback during the lift:\n  %q\nwas\n  %q", got, back)
	}

	// The menu closes.
	r.SetTransient(false)
	if err := r.SetLive(restRegion, 1, 2); err != nil {
		t.Fatal(err)
	}
	sameRow(t, r, scr, "the menu closed")
	said = append(said, "note: one", "note: two", "note: three")
	wholeOnce(t, scr, said, restRegion, "the menu closed")
}

// A transient region that grows and shrinks while it is up, as a menu
// whose list is filtered does, stays lifted only while it needs to.
func TestLiftFollowsTheRegion(t *testing.T) {
	r, scr, said := liftRig(t)
	r.SetTransient(true)
	long := []string{"/", "  /a", "  /b", "  /c", "  /d", "  /e", "status"}
	short := []string{"/c", "  /c", "status"}
	steps := [][]string{long, short, long, restRegion}
	for i, region := range steps {
		if err := r.SetLive(region, 0, 1); err != nil {
			t.Fatal(err)
		}
		sameRow(t, r, scr, fmt.Sprint("step ", i))
		if got := lastRows(scr, len(region)); !reflect.DeepEqual(got, region) {
			t.Fatalf("step %d: the region is not on the bottom rows: %q\n%s", i, got, scr.Dump())
		}
		if (r.lift != nil) != (len(region) > 3) {
			t.Fatalf("step %d: lifted is %v for a region of %d rows below 7 rows of conversation", i, r.lift != nil, len(region))
		}
	}
	r.SetTransient(false)
	if err := r.SetLive(restRegion, 1, 2); err != nil {
		t.Fatal(err)
	}
	wholeOnce(t, scr, said, restRegion, "the list closed")
}

// Clear ends a lift first: the conversation is drawn back, and only the
// region is erased.
func TestClearEndsALift(t *testing.T) {
	r, scr, said := liftRig(t)
	r.SetTransient(true)
	if err := r.SetLive([]string{"q", "1", "2", "3", "4", "keys"}, 1, 0); err != nil {
		t.Fatal(err)
	}
	if r.lift == nil {
		t.Fatal("the question did not lift the conversation")
	}
	if err := r.Clear(); err != nil {
		t.Fatal(err)
	}
	if r.lift != nil {
		t.Fatal("Clear left the lift on")
	}
	if got := scr.AllLines(); !reflect.DeepEqual(got, said) {
		t.Fatalf("after Clear the terminal holds\n  %q\nwant\n  %q\n%s", got, said, scr.Dump())
	}
	if row, _ := scr.Cursor(); row != 7 {
		t.Fatalf("after Clear the cursor is on row %d, want 7, where the region began\n%s", row, scr.Dump())
	}
	sane(t, scr, "Clear")
}

// A resize while the conversation is lifted ends the lift where it
// stands: the renderer finds the region again as after any resize, and
// draws it on the bottom rows once the terminal says where the cursor is.
func TestResizeEndsALift(t *testing.T) {
	r, scr, _ := liftRig(t)
	r.SetTransient(true)
	question := []string{"q", "1", "2", "3", "4", "5", "keys"}
	if err := r.SetLive(question, 1, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.CommitLive([]string{"note: held"}, question, 1, 0); err != nil {
		t.Fatal(err)
	}
	scr.Resize(30, 12)
	if err := r.Resize(30, 12); err != nil {
		t.Fatal(err)
	}
	if r.lift != nil {
		t.Fatal("the lift outlived the resize")
	}
	told(r, scr)
	if err := r.SetLive(question, 1, 0); err != nil {
		t.Fatal(err)
	}
	sameRow(t, r, scr, "the resize")
	if got := lastRows(scr, len(question)); !reflect.DeepEqual(got, question) {
		t.Fatalf("after the resize the question is not on the bottom rows: %q\n%s", got, scr.Dump())
	}
	n := 0
	for _, l := range scr.AllLines() {
		if l == "note: held" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the note held during the lift is in the terminal %d times, want once\n%s", n, scr.Dump())
	}
	sane(t, scr, "the resize")
}

// Without every row above the region drawn by the renderer, as just
// after gnosh starts under other output, a transient region scrolls as
// any region does.
func TestNoLiftOverRowsNotDrawn(t *testing.T) {
	scr := vtest.New(30, 10)
	scr.SetScrollOnClear(true)
	if _, err := scr.Write([]byte("shell 0\r\nshell 1\r\nshell 2\r\nshell 3\r\nshell 4\r\nshell 5\r\n")); err != nil {
		t.Fatal(err)
	}
	r := NewRenderer(scr, 30, 10, vtest.Width)
	told(r, scr)
	if err := r.CommitLive([]string{"header"}, restRegion, 1, 2); err != nil {
		t.Fatal(err)
	}
	r.SetTransient(true)
	question := []string{"q", "1", "2", "3", "keys"}
	if err := r.SetLive(question, 1, 0); err != nil {
		t.Fatal(err)
	}
	if r.lift != nil {
		t.Fatal("the renderer lifted rows it did not draw")
	}
	sameRow(t, r, scr, "the question")
	if got := lastRows(scr, len(question)); !reflect.DeepEqual(got, question) {
		t.Fatalf("the question is not on the bottom rows: %q\n%s", got, scr.Dump())
	}
	sane(t, scr, "the question")
}

// A question about the cursor's row asked before a lift is answered for a
// screen the lift has since drawn on: the answer no longer counts, and
// the renderer keeps its own count, which is right.
func TestLiftOutlivesACursorQuestion(t *testing.T) {
	r, scr, said := liftRig(t)
	r.AskedCursor()
	asked, _ := scr.Cursor()
	r.SetTransient(true)
	if err := r.SetLive([]string{"q", "1", "2", "3", "4", "keys"}, 1, 0); err != nil {
		t.Fatal(err)
	}
	r.CursorAnswer(asked + 1)
	sameRow(t, r, scr, "the answer")
	r.SetTransient(false)
	if err := r.SetLive(restRegion, 1, 2); err != nil {
		t.Fatal(err)
	}
	sameRow(t, r, scr, "the question closed")
	wholeOnce(t, scr, said, restRegion, "the question closed")
}

// Reset ends a lift without drawing: what it held and never showed is
// committed with the next update, and what it showed is not shown twice.
func TestResetEndsALift(t *testing.T) {
	r, _, _ := liftRig(t)
	r.SetTransient(true)
	question := []string{"q", "1", "2", "3", "4", "5", "6", "7", "keys"}
	if err := r.SetLive(question, 1, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.CommitLive([]string{"held 1", "held 2", "held 3"}, question, 1, 0); err != nil {
		t.Fatal(err)
	}
	r.Reset()
	if r.lift != nil || r.past != nil {
		t.Fatal("Reset left the lift or the rows it remembers")
	}
	// One row stood above the nine of the question: "held 3". The other
	// two wait.
	if got := len(r.waiting); got != 2 || r.waiting[0].plain != "held 1" || r.waiting[1].plain != "held 2" {
		t.Fatalf("after Reset %d lines wait, want held 1 and held 2", got)
	}
}
