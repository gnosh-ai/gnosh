package gnovm

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// gnosh files what the user asked under the first words of their message,
// with no model asked, and labels it before it is first seen (spec/DECISIONS.md
// item 493): the todo's title and name say then what it asks for, the
// message's words are kept on it, it keeps its place, and the name it had
// still reaches it.
func TestLabelAsk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := newTestMemHost(t, t.TempDir())
	at := time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC)
	file := func(words string) string {
		t.Helper()
		filed, _, err := h.fileAsk(ctx, "s1", words, at, nil)
		require.NoError(t, err)
		return filed.Name
	}
	refused := func(name, label, why string) {
		t.Helper()
		_, err := h.labelAsk(ctx, "s1", name, label)
		require.ErrorContains(t, err, why)
	}
	const words = "the first slide is good but everything else is junk. just redo them"
	first := file(words)
	require.Equal(t, "asked-first-slide-good", first)
	second := file("tidy the notes")

	got, err := h.labelAsk(ctx, "s1", first, " Redo later\nslides ")
	require.NoError(t, err)
	require.Equal(t, AskFiled{Name: "redo-later-slides", Title: "asked: Redo later slides"}, got)
	all := memOK(t, h, `print(mem.Check()); println(mem.Show())`).Output
	require.Contains(t, all, "`redo-later-slides` \"asked: Redo later slides\"")
	require.NotContains(t, all, first)
	require.Less(t, strings.Index(all, "`redo-later-slides`"), strings.Index(all, "`"+second+"`"), "it keeps its place")
	one := memOK(t, h, `println(mem.Show("`+first+`"))`).Output
	require.Contains(t, one, "`"+first+"` was moved: it is `redo-later-slides` now")
	require.Contains(t, one, "the user's words: "+words)
	states, err := h.askStates(ctx, "s1", []string{first}, false)
	require.NoError(t, err)
	require.Empty(t, states[0].Status, "open, by the name it had")

	// Everything planned under it is named after the label.
	res := memOK(t, h, `f := mem.Frame("`+first+`"); f.Todo("redo slide two")`)
	require.Contains(t, res.Output, "added `redo-later-slides/redo-slide-two`")

	// A message too long for a title has its words on it already.
	long := file("go through every slide after the first one " + strings.Repeat("and make the light in it match the photo ", 8))
	got, err = h.labelAsk(ctx, "s1", long, "Match the light")
	require.NoError(t, err)
	one = memOK(t, h, `println(mem.Show("`+got.Name+`"))`).Output
	require.Equal(t, 1, strings.Count(one, "the user's words"), one)
	require.Contains(t, one, "the user's words in full: go through every slide")

	// A thought kept on it before is no reason to lose the message's words.
	noted := file("paint the wall by the door green")
	memOK(t, h, `mem.Note("`+noted+`", "the paint is in the shed")`)
	got, err = h.labelAsk(ctx, "s1", noted, "Paint wall")
	require.NoError(t, err)
	one = memOK(t, h, `println(mem.Show("`+got.Name+`"))`).Output
	require.Contains(t, one, "the paint is in the shed")
	require.Contains(t, one, "the user's words: paint the wall by the door green")
	memOK(t, h, `mem.Done("`+got.Name+`", "painted")`)

	// Two messages may ask for the same.
	third, err := h.labelAsk(ctx, "s1", file("the slides after it, again please"), "Redo later slides")
	require.NoError(t, err)
	require.Equal(t, "redo-later-slides-2", third.Name)

	// In another script the label is the title, and the name is mem's own.
	other, err := h.labelAsk(ctx, "s1", file("첫 장 빼고 다시 그려 줘"), "나머지 장 다시 그리기")
	require.NoError(t, err)
	require.Equal(t, "asked: 나머지 장 다시 그리기", other.Title)
	require.NotContains(t, other.Name, "asked")

	// What is not labelled: with no words, with what may be a secret, a todo
	// of the agent's, and one that was taken up, which has its name in use.
	refused(second, " ", "a label needs words")
	refused(second, "Use key ghp_"+strings.Repeat("a1B2", 9), "the label holds what looks like")
	memOK(t, h, `mem.Todo("build the page")`)
	refused("build-page", "Build it", "is no message of the user's")
	refused("redo-later-slides", "Redo them", "was taken up already, and keeps its name")
	memOK(t, h, `mem.Frame("`+second+`").Push()`)
	refused(second, "Tidy notes", "was taken up already, and keeps its name")
	_, err = h.call(ctx, memRequest{Code: `mem.Label("` + second + `", "Mine")`, Session: "s1"})
	require.ErrorContains(t, err, "only gnosh labels what the user asked")

	// Rebuilt from its journal, mem shows the same; and the label is undone
	// as any change is.
	fourth := file("and a map on the last slide")
	fifth, err := h.labelAsk(ctx, "s1", fourth, "Add map")
	require.NoError(t, err)
	seq := memOK(t, h, `mem.Fact("port", "8080")`).Seq
	show := func() string {
		return memOK(t, h, `print(mem.Check()); println(mem.Show()); println(mem.JSON())`).Output
	}
	h.now = func() time.Time { return at.Add(24 * time.Hour) }
	was := show()
	_, err = h.repair(ctx)
	require.NoError(t, err)
	require.Equal(t, was, show())
	_, err = h.undo(ctx, "s1", seq-1)
	require.NoError(t, err)
	all = show()
	require.Contains(t, all, "`"+fourth+"` \"asked: and a map on the last slide\"")
	require.NotContains(t, all, "`"+fifth.Name+"`")
}

// A labelled message is erased as any todo is: it was moved from one name at
// the top to another, and both names go. The first of these left a journal
// that said a todo moved to where it was, and no session could read the
// project's mem again.
func TestLabelledAskIsErased(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const secret = "blue harbour seven"
	filed := func(t *testing.T, label string) (dir string, h *memHost, name string) {
		dir = t.TempDir()
		h = newTestMemHost(t, dir)
		ask, _, err := h.fileAsk(ctx, "s1", secret+" goes on the wall", h.now(), nil)
		require.NoError(t, err)
		require.Equal(t, "asked-blue-harbour-seven", ask.Name)
		memOK(t, h, `mem.Todo("buy milk")`)
		got, err := h.labelAsk(ctx, "s1", ask.Name, label)
		require.NoError(t, err)
		return dir, h, got.Name
	}
	user := func(t *testing.T, h *memHost, code string) {
		t.Helper()
		res, err := h.call(ctx, memRequest{Code: code, User: true})
		require.NoError(t, err, res.Output)
	}
	// Read as it stands, by another gnosh, and built from the journal again.
	reads := func(t *testing.T, dir string, h *memHost) string {
		t.Helper()
		shown := func(h *memHost) string {
			return memOK(t, h, `print(mem.Check()); println(mem.Show())`).Output
		}
		h.now = func() time.Time { return time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC) }
		all := shown(h)
		other := newTestMemHost(t, dir)
		other.now = h.now
		require.Equal(t, all, shown(other))
		_, err := h.repair(ctx)
		require.NoError(t, err)
		require.Equal(t, all, shown(h))
		require.Contains(t, all, "`buy-milk`")
		requireNowhere(t, dir, secret)
		return all
	}
	t.Run("forgotten while it is open", func(t *testing.T) {
		dir, h, name := filed(t, "Paint the wall")
		user(t, h, `mem.Forget("`+name+`")`)
		require.NotContains(t, reads(t, dir, h), "aint")
	})
	t.Run("forgotten by the agent once it is done", func(t *testing.T) {
		dir, h, name := filed(t, "Paint the wall")
		memOK(t, h, `mem.Done("`+name+`", "painted")`)
		memOK(t, h, `mem.Forget("asked-blue-harbour-seven")`)
		require.NotContains(t, reads(t, dir, h), "aint")
	})
	t.Run("redacted, in both of its names", func(t *testing.T) {
		dir, h, name := filed(t, secret+" on the wall")
		require.Equal(t, "blue-harbour-seven-wall", name)
		memOK(t, h, `mem.Note("`+name+`", "the paint is in the shed")`)
		user(t, h, `mem.Redact("`+secret+`")`)
		all := reads(t, dir, h)
		require.Contains(t, all, "asked: (redacted) on the wall")
		require.Less(t, strings.Index(all, "(redacted) on the wall"), strings.Index(all, "`buy-milk`"), "it keeps its place")
		require.NotContains(t, all, "blue-harbour")
	})
}

// A receipt names a todo by the end of its name that reaches it from where
// the session stands (item 493). Such a name, read in one todo and written
// in another, never closes the wrong one.
func TestShortNamesMeanOneTodo(t *testing.T) {
	t.Parallel()
	h := newTestMemHost(t, t.TempDir())
	call := func(code string, stack ...string) (string, error) {
		res, err := h.call(context.Background(), memRequest{Code: code, Session: "s1", Frames: stack})
		return res.Output, err
	}
	says := func(want, code string, stack ...string) {
		t.Helper()
		out, err := call(code, stack...)
		require.NoError(t, err, out)
		require.Contains(t, out, want)
	}
	refuses := func(want, code string, stack ...string) {
		t.Helper()
		_, err := call(code, stack...)
		require.ErrorContains(t, err, want)
	}
	const alpha, beta = "alpha-work", "alpha-work/beta-part"
	memOK(t, h, `a := mem.Todo("alpha work"); a.Todo("beta part").Todo("tests"); a.Todo("docs")`)

	// The todo's own, then the one it is told from.
	says("added `tests`", `mem.Todo("tests")`, alpha)
	refuses("`tests` may be `alpha-work/beta-part/tests` or `alpha-work/tests`: write the whole name", `mem.Done("tests", "they pass")`, alpha, beta)
	says("done `beta-part/tests`", `mem.Done("beta-part/tests", "they pass")`, alpha, beta)
	refuses("write the whole name", `mem.Done("tests", "they pass")`, alpha, beta)
	says("done `tests`", `mem.Done("tests", "they pass")`, alpha)
	says("`tests` is already done", `mem.Done("tests", "they pass")`, alpha, beta)

	// Two plans on the stack: the one entered last does not hide the other.
	memOK(t, h, `mem.Todo("bravo work").Todo("fix build"); mem.Frame("bravo-work").Todo("run checks"); mem.Frame("alpha-work").Todo("run checks")`)
	refuses("`run-checks` may be `alpha-work/run-checks` or `bravo-work/run-checks`", `mem.Done("run-checks", "ran")`, alpha, "bravo-work/fix-build")

	// What is closed is named from where the session is then.
	memOK(t, h, `mem.Todo("release").Todo("smoke"); mem.Todo("hotfix").Todo("smoke")`)
	says("done `hotfix/smoke`", `mem.Pop("no smoke")`, "release", "hotfix/smoke")
	memOK(t, h, `p := mem.Frame("release").Todo("pack"); p.Todo("smoke"); p.Todo("zip")`)
	says("dropped `pack`, with its open todos `zip` and `pack/smoke`", `mem.Drop("release/pack", "not now")`, "release", "release/pack")

	// Every call takes the names receipts give.
	says("`alpha-work/docs`", `println(mem.Show("docs"))`, alpha)
	says("true", `println(mem.Has("docs"))`, alpha)
	says("asked `docs/which-page`", `mem.Ask("docs", "which page?")`, alpha)
	says("dropped `docs`", `mem.Drop("docs", "no page")`, alpha)
	says("forgot `alpha-work/docs`", `mem.Forget("docs")`, alpha)
	says("no item `docs`", `println(mem.Show("docs"))`, alpha)

	// A receipt says a result only where the code computed it.
	says("done `run-checks` → 42 lines", `n := 40 + 2; mem.Done("run-checks", strconv.Itoa(n)+" lines")`, alpha)
	out, err := call(`r := "nothing but dust"; mem.Pop(r)`, "bravo-work", "bravo-work/fix-build")
	require.NoError(t, err, out)
	require.Contains(t, out, "done `fix-build`\n")
	require.NotContains(t, out, "dust")
}
