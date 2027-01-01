package memjoin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// The label request reads the list as the reminder of mem does: of a tree
// of the way back, only the way back's own line, so that the tree leaves
// no message of the person's out of what the request is shown
// (spec/DECISIONS.md item 525).
func TestLabelReadsTheWayBackAsOneLine(t *testing.T) {
	b := newBench(t, Options{}, nil)
	j := b.join()
	line := func(depth int, kind gnovmtools.LineKind, name, title string, state gnovmtools.LineState) gnovmtools.TaskLine {
		return gnovmtools.TaskLine{Name: name, Title: title, AtWork: title, State: state, Kind: kind, Depth: depth}
	}
	j.mu.Lock()
	j.tasks.list = []gnovmtools.TaskLine{
		line(0, gnovmtools.LineStep, "asked-login", "asked: fix the login page", gnovmtools.LineWorking),
		line(0, gnovmtools.LineWay, "build", "build the feature", gnovmtools.LineOpen),
		line(1, gnovmtools.LineBack, "build/code", "write the code", gnovmtools.LineOpen),
		line(1, gnovmtools.LineWay, "build/test", "test it", gnovmtools.LineOpen),
	}
	j.mu.Unlock()
	if in := j.labelInput(askRecord{Name: "asked-go-back", Words: "go back to the code"}); !slices.Equal(in.Open, []string{"fix the login page", "write the code"}) {
		t.Errorf("the label request is shown %q as open", in.Open)
	}
}

// labelling is the side model of these tests: it labels as label says, by
// what it is shown, and finds every message in progress.
func labelling(label func(shown string) string) func(string, apptest.Request) *apptest.Reply {
	return func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideLabel:
			msgs := messagesOf(r)
			return &apptest.Reply{Text: label(msgs[len(msgs)-1].text)}
		case sideAsks:
			return verdicts(r, "in progress", "it waits for the photo")
		}
		return nil
	}
}

// His case (spec/DECISIONS.md item 493). What he typed is filed by its
// first words; as the model takes it up, it is labelled: his list, and the
// names of the todos planned under it, say what it asks for. The list read
// "asked: the first frame is good but everything else is junk. just".
func TestMessageIsLabelledAsItIsTakenUp(t *testing.T) {
	const (
		words = "the first slide is good but everything else is junk. just redo them"
		old   = "asked-first-slide-good"
		now   = "redo-later-slides"
	)
	w := newWorld(t,
		reply(memCall("c1", `mem.Frame("`+old+`").Push()`+"\n"+`mem.Todo("redo slide two")`+"\n"+`mem.Todo("redo slide three")`)),
		// The name it was filed under still reaches it.
		reply(memCall("c2", `mem.Frame("`+old+`/redo-slide-two").Push()`)),
		reply(call("c3", "Write", map[string]any{"file_path": "slide2.txt", "content": "redone\n"})),
		reply(memCall("c4", `mem.Pop("slide2.txt is redone")`)),
		says("Slide two is redone. Which photo goes on slide three?"),
		says("The harbour, then."),
	)
	w.script.onSide = labelling(func(shown string) string {
		if strings.Contains(shown, "harbour") {
			return "Use the harbour photo."
		}
		return "\"Redo later slides\"\n"
	})
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, words)
		f.say(ctx, c, "the harbour")
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	reqs := w.script.requests()
	has(t, "the answer to the push", lastResult(t, reqs[1]),
		"`"+old+"` is `"+now+"` now; both names reach it.",
		"in `"+now+"` \"asked: Redo later slides\"",
		"the user's words: "+words,
		"added `redo-slide-two` \"redo slide two\"")
	has(t, "the push by the name it was filed under", lastResult(t, reqs[2]), "in `redo-slide-two` \"redo slide two\"")
	has(t, "the pop", lastResult(t, reqs[4]), "done `redo-slide-two`\n")
	// (Its answer does not say the result back: the pop itself has it, and stays.)
	has(t, "what the model still has of the pop", conversation(reqs[4]), "slide2.txt is redone")
	has(t, "the next prompt", lastUser(t, reqs[5]), "`"+now+"`")

	// The person's list, from its first line on.
	lists := f.taskLists(0)
	if want := "[>] Redo later slides | · [>>] redo slide two | · [ ] redo slide three"; !slices.Contains(lists, want) {
		t.Errorf("no list reads %q:\n%s", want, strings.Join(lists, "\n"))
	}
	for _, l := range lists {
		hasNot(t, "the person's list", l, "asked", "junk")
	}

	// One request for each message; what was said before the second is in
	// it, since its words alone say little.
	sides := w.script.sides(sideLabel)
	if len(sides) != 2 {
		t.Fatalf("%d labels were asked for, want one for each message", len(sides))
	}
	if got, want := lastUser(t, sides[0]), "The message:\n  "+words; got != want {
		t.Errorf("the first label's request shows\n%s\nwant\n%s", got, want)
	}
	has(t, "the second label's request", lastUser(t, sides[1]), "the harbour", "Still open:\n  Redo later slides\n  redo slide three\n", "Said just before it:", "Which photo goes on slide three?")

	book := w.askBookOf(w.Sessions()[0])
	if len(book) != 2 || book[0]["name"] != now || book[0]["label"] != "Redo later slides" || book[0]["words"] != words || book[1]["label"] != "Use the harbour photo" {
		t.Errorf("the session keeps of the messages: %v", book)
	}
	has(t, "mem's view of it", w.memShows(old), "`"+old+"` was moved: it is `"+now+"` now", "`"+now+"/redo-slide-two`")
}

// A message a turn leaves open is labelled as the turn ends, for the list
// that shows it from then on; the same words typed again are the same
// message, and no second label is asked for.
func TestMessageLeftOpenIsLabelled(t *testing.T) {
	w := newWorld(t, says("I will, once the photo is here."), says("Still no photo."))
	w.script.onSide = labelling(func(string) string { return "Finish slide three" })
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "slide three needs the photo, finish it when it comes")
		f.say(ctx, c, "slide three needs the photo, finish it when it comes")
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	lists := f.taskLists(0)
	if want := "[ ] Finish slide three (waits on you)"; len(lists) == 0 || lists[len(lists)-1] != want {
		t.Errorf("the lists are:\n%s\nwant the last to read %q", strings.Join(lists, "\n"), want)
	}
	// Nor is it listed by its words while the label is on the way.
	hasNot(t, "the lists", strings.Join(lists, "\n"), "needs the photo")
	if n := len(w.script.sides(sideLabel)); n != 1 {
		t.Errorf("%d labels were asked for, want 1", n)
	}
	if book := w.askBookOf(w.Sessions()[0]); len(book) != 1 || book[0]["name"] != "finish-slide-three" {
		t.Errorf("the session keeps of the message: %v", book)
	}

	// With no label to be had, its words are listed after all.
	w = newWorld(t, says("I will, once the photo is here."))
	w.script.onSide = labelling(func(string) string { return "!!!" })
	f, res = w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "slide three needs the photo, finish it when it comes")
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	lists = f.taskLists(0)
	if want := "[ ] slide three needs the photo, finish it when it comes (waits on you)"; len(lists) == 0 || lists[len(lists)-1] != want {
		t.Errorf("with no label, the lists are:\n%s\nwant the last to read %q", strings.Join(lists, "\n"), want)
	}
}

// "continue" is labelled by the work it goes on with (spec/DECISIONS.md item
// 494): Jae's list read "[>] asked: continue". The request shows what the
// person's list has open, or with nothing open what they asked before, a
// "yes" passed over; and the end of the last reply. A todo that is started
// is labelled as one that is entered.
func TestContinueIsLabelledByItsWork(t *testing.T) {
	const order = "find out why the nightly backup takes six hours"
	for _, takeUp := range []string{`mem.Frame("asked-continue").Push()`, `mem.Start("asked-continue")`} {
		w := newWorld(t,
			says("It copies every file each night."),
			says("Good."),
			reply(memCall("c1", takeUp)),
			reply(memCall("c2", `mem.Frame("asked-continue").Todo("copy only what changed")`)),
			says("Shall I try it on one folder?"),
			says("I will, once you name the folder."),
		)
		w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
			switch n := len(w.script.reqs); {
			case kind == sideAsks && n < 4:
				return verdicts(r, "answered", "the reply says it")
			case kind == sideAsks:
				return verdicts(r, "in progress", "it waits for the folder")
			case kind == sideLabel && n < 4:
				return &apptest.Reply{Text: "Speed up nightly backup"}
			case kind == sideLabel:
				return &apptest.Reply{Text: "Try new backup"}
			}
			return nil
		}
		f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
			for _, words := range []string{order, "yes", "continue", "go on"} {
				f.say(ctx, c, words)
			}
			c.Quit("prompt_input_exit")
			return 0
		}, "-y")
		res.wantCode(t, 0)
		w.script.done()

		sides := w.script.sides(sideLabel)
		if len(sides) != 2 {
			t.Fatalf("%s: %d labels were asked for, want one for each message taken up or left open", takeUp, len(sides))
		}
		for i, want := range []string{
			"Asked before it:\n  " + order + "\n\nSaid just before it:\n  Good.\n\nThe message:\n  continue",
			"Still open:\n  Speed up nightly backup\n  copy only what changed\n\nSaid just before it:\n  Shall I try it on one folder?\n\nThe message:\n  go on",
		} {
			if got := lastUser(t, sides[i]); got != want {
				t.Errorf("%s: label %d is asked for with\n%s\nwant\n%s", takeUp, i+1, got, want)
			}
		}
		lists := strings.Join(f.taskLists(0), "\n")
		has(t, "the person's lists", lists, "Speed up nightly backup | · [", "] Try new backup (waits on you)")
		hasNot(t, "the person's lists", lists, "asked", "continue", "go on")
	}
}

// What came before a message is found by the message itself, not by a later
// one that holds its words.
func TestSaidBefore(t *testing.T) {
	events := []event{
		{kind: evPrompt, text: "draw the slides"},
		{kind: evSaid, text: "Slide one is drawn."},
		{kind: evPrompt, text: "ok"},
		{kind: evSaid, text: "Two are left."},
		{kind: evPrompt, text: "continue"},
		{kind: evSaid, text: "Slide two is drawn."},
		{kind: evPrompt, text: "continue with the cover"},
	}
	for words, want := range map[string][2]string{
		"continue":                {"draw the slides", "Two are left."},
		"continue with the cover": {"", "Slide two is drawn."},
		"ok":                      {"draw the slides", "Slide one is drawn."},
		"draw the slides":         {"", ""},
		"never typed":             {"", ""},
		"":                        {"", ""},
	} {
		if asked, said := saidBefore(events, words); asked != want[0] || said != want[1] {
			t.Errorf("before %q: asked %q and said %q, want %q", words, asked, said, want)
		}
	}
}

// With no label to be had, the list reads the message's own words, cut
// short, and a label is asked for once. A todo taken up without one, as
// those an older gnosh filed, is labelled for the person's list alone: its
// name is in use.
func TestMessageTakenUpBeforeItsLabel(t *testing.T) {
	const old = "asked-first-slide-good"
	w := newWorld(t,
		reply(memCall("c1", `mem.Frame("`+old+`").Push()`+"\n"+`mem.Todo("redo slide two")`)),
		says("Shall I start?"),
	)
	w.script.onSide = labelling(func(string) string { return "!!!" })
	f, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "the first slide is good but everything else is junk. just redo them, and make the light in each match the photo")
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	lists := f.taskLists(0)
	last := lists[len(lists)-1]
	has(t, "the list with no label", last, "[>>] the first slide is good but everything else is junk. just redo them, and", "… | · [>] redo slide two")
	hasNot(t, "the list with no label", last, "asked", "match the photo")
	if n := len(w.script.sides(sideLabel)); n != 1 {
		t.Errorf("%d labels were asked for, want 1", n)
	}

	w.script.add(
		reply(memCall("c2", `mem.Frame("`+old+`/redo-slide-two").Push()`)),
		says("Started."),
	)
	w.script.onSide = labelling(func(string) string { return "Redo later slides" })
	f, res = w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "yes")
		c.Quit("prompt_input_exit")
		return 0
	}, "-y", "-c")
	res.wantCode(t, 0)
	w.script.done()
	lists = f.taskLists(0)
	has(t, "the list with the label", lists[len(lists)-1], "[>] Redo later slides | · [>>] redo slide two")
	reqs := w.script.requests()
	hasNot(t, "the answer to the push", lastResult(t, reqs[len(reqs)-1]), "both names reach it")
	if book := w.askBookOf(w.Sessions()[0]); book[0]["name"] != old || book[0]["label"] != "Redo later slides" {
		t.Errorf("the session keeps of the message: %v", book)
	}
}

// A todo's new name goes wherever the session kept the old one, and
// nowhere else.
func TestLabelledRenamesWhatTheSessionKeeps(t *testing.T) {
	b := newBench(t, Options{}, nil)
	j := b.join()
	names := func() []string { return []string{"asked-x", "asked-x/part", "asked-xy"} }
	j.mu.Lock()
	j.asks.open = []askRecord{{Name: "asked-x", Words: "x"}, {Name: "asked-xy", Words: "xy"}}
	j.asks.told = map[string]bool{"asked-x": true}
	j.turn.asksBack = map[string]int{"asked-x": 1, "asked-xy": 2}
	j.lead.filed = map[string]string{"p1": "asked-x", "p2": "asked-xy"}
	j.lead.ask = "asked-x"
	j.probes.list = []probeRecord{{Todo: "asked-x/part"}, {Todo: "asked-xy"}}
	j.tasks.list = []gnovmtools.TaskLine{{Name: "asked-x", Title: "asked: x"}, {Name: "asked-x/part", Title: "part"}, {Name: "asked-xy", Title: "asked: xy"}}
	j.wakes.served, j.wakes.asks = names(), names()
	j.wakes.fence = &gnovm.Fence{Roots: names()}
	j.wakes.book = wakeBook{
		Triggers: map[string]wakeRecord{"bg1": {Kind: "Monitor", Roots: names(), Asks: names()}},
		Plans:    map[string][]string{"asked-x": {"build-x"}, "asked-xy": {"build-xy"}},
	}
	j.mu.Unlock()

	j.labelled("asked-x", "fix-x", "Fix x")
	j.mu.Lock()
	defer j.mu.Unlock()
	want := []string{"fix-x", "fix-x/part", "asked-xy"}
	for what, got := range map[string][]string{
		"served": j.wakes.served, "asks": j.wakes.asks, "the fence": j.wakes.fence.Roots,
		"a trigger's roots": j.wakes.book.Triggers["bg1"].Roots, "a trigger's asks": j.wakes.book.Triggers["bg1"].Asks,
		"the task list": {j.tasks.list[0].Name, j.tasks.list[1].Name, j.tasks.list[2].Name},
	} {
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	switch {
	case j.asks.open[0].Name != "fix-x" || j.asks.open[0].Label != "Fix x" || j.asks.open[1].Label != "" || !j.asks.told["fix-x"]:
		t.Errorf("the messages: %+v, told %v", j.asks.open, j.asks.told)
	case j.turn.asksBack["fix-x"] != 1 || j.turn.asksBack["asked-xy"] != 2 || len(j.turn.asksBack) != 2:
		t.Errorf("the send-backs: %v", j.turn.asksBack)
	case j.lead.filed["p1"] != "fix-x" || j.lead.filed["p2"] != "asked-xy" || j.lead.ask != "fix-x":
		t.Errorf("the prompts' messages: %v, %q", j.lead.filed, j.lead.ask)
	case j.probes.list[0].Todo != "fix-x/part" || j.probes.list[1].Todo != "asked-xy":
		t.Errorf("the probes: %+v", j.probes.list)
	case len(j.wakes.book.Plans) != 2 || !slices.Equal(j.wakes.book.Plans["fix-x"], []string{"build-x"}):
		t.Errorf("the plans: %v", j.wakes.book.Plans)
	case j.tasks.list[0].Title != "asked: Fix x" || j.tasks.list[2].Title != "asked: xy":
		t.Errorf("the task list: %+v", j.tasks.list)
	}
}

func TestCleanLabel(t *testing.T) {
	for answer, want := range map[string]string{
		"Redo later slides":                    "Redo later slides",
		"\n  \"Redo later slides.\"\nIt says":  "Redo later slides",
		"**Label: Redo later slides**":         "Redo later slides",
		"- `Fix login page`":                   "Fix login page",
		"Label: “Fix it”":                      "Fix it",
		"나머지 장 다시 그리기":                         "나머지 장 다시 그리기",
		"!!!":                                  "",
		"":                                     "",
		"42":                                   "",
		"Fix C++ build":                        "Fix C++ build",
		"Asked: redo slides":                   "redo slides",
		strings.Repeat("word ", 30):            "word word word word word word word word word word word word",
		"Update   the\tport flag, everywhere…": "Update the port flag, everywhere",
	} {
		if got := cleanLabel(answer); got != want {
			t.Errorf("cleanLabel(%q) = %q, want %q", answer, got, want)
		}
	}
}

func TestNamesTodo(t *testing.T) {
	for code, want := range map[string]bool{
		`mem.Frame("asked-x").Push()`:           true,
		"mem.Frame(`asked-x`).Todo(`y`)":        true,
		`mem.Frame("asked-x/part").Push()`:      true,
		`mem.Frame("asked-xy").Push()`:          false,
		`mem.Todo("do what asked-x says")`:      false,
		`mem.Done("asked-x", "it is answered")`: true,
	} {
		if got := namesTodo(code, "asked-x"); got != want {
			t.Errorf("namesTodo(%s) = %v, want %v", code, got, want)
		}
	}
}

// askOf is the session's one open message with these words.
func askOf(t *testing.T, j *join, words string) askRecord {
	t.Helper()
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []askRecord
	for _, r := range j.asks.open {
		if r.Words == words {
			out = append(out, r)
		}
	}
	if len(out) != 1 {
		t.Fatalf("%d of the session's messages read %q: %+v", len(out), words, j.asks.open)
	}
	return out[0]
}

// A label is made while the session goes on. By then the person may have
// taken words out of the message, which its label would bring back, or
// stopped the turn, which leaves no todo with a name the session does not
// know.
func TestLabelOfAMessageThatChanged(t *testing.T) {
	b := newBench(t, Options{}, nil)
	j, ctx := b.join(), context.Background()
	const words = "paint the wall by the door and write blue harbour seven on it"
	j.fileAsk(ctx, words, "")
	was := askOf(t, j, words)
	if err := j.memSlash(ctx, &app.SlashContext{Args: "redact blue harbour seven", Session: b.s, Say: func(string, ...any) {}}); err != nil {
		t.Fatal(err)
	}
	if got := j.giveLabel(ctx, was, "Write blue harbour seven"); got != was.Name {
		t.Errorf("a message whose words were taken out was named %q by its old label", got)
	}
	now := askOf(t, j, "paint the wall by the door and write (redacted) on it")
	if now.Label != "" || now.Name != was.Name {
		t.Errorf("the message: %+v", now)
	}
	hasNot(t, "mem after the redaction", b.mem(`println(mem.Show("`+was.Name+`"))`), "harbour")

	stopped, stop := context.WithCancel(ctx)
	stop()
	if got := j.giveLabel(stopped, now, "Paint the wall"); got != "paint-wall" {
		t.Errorf("the label of a turn that was stopped named the todo %q", got)
	}
	if r := askOf(t, j, now.Words); r.Name != "paint-wall" || r.Label != "Paint the wall" {
		t.Errorf("the session keeps of it: %+v", r)
	}
	has(t, "mem", b.mem(`println(mem.Show("paint-wall"))`), "`paint-wall` \"asked: Paint the wall\"")
}

// Two sessions may hold one message: a branch has those of the session it
// came from. The one that labels it renames the todo, and the other goes by
// the new name from its next prompt on, and knows the agent's close by it.
func TestMessageLabelledByAnotherSession(t *testing.T) {
	b := newBench(t, Options{}, nil)
	j, ctx := b.join(), context.Background()
	const words = "fix the lamp in the hall"
	j.fileAsk(ctx, words, "")
	old := askOf(t, j, words).Name
	client, err := j.vms.Get()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.LabelAsk(ctx, j.project, "another-session", old, "Repair hall lamp"); err != nil {
		t.Fatal(err)
	}
	j.fileAsk(ctx, "and then the door", "")
	if r := askOf(t, j, words); r.Name != "repair-hall-lamp" || r.Label != "Repair hall lamp" {
		t.Errorf("the session keeps of the message: %+v", r)
	}
	b.mem(`mem.Done("` + old + `", "it is lit")`)
	if r := askOf(t, j, words); !r.Closed {
		t.Errorf("the agent's close is not known: %+v", r)
	}
}

// The same words typed again are the same message, whatever its todo is
// called: one that was labelled, one that keeps its name in mem since it
// was taken up, and the second of two with one label.
func TestSameWordsAreOneMessage(t *testing.T) {
	b := newBench(t, Options{}, nil)
	j, ctx := b.join(), context.Background()
	const taken, first, second = "send the parcel once the box is here", "tidy the desk", "tidy the shelf"
	for _, words := range []string{taken, first, second} {
		j.fileAsk(ctx, words, "")
	}
	b.mem(`mem.Wait("` + askOf(t, j, taken).Name + `", "the box")`)
	for words, label := range map[string]string{taken: "Send parcel", first: "Tidy up", second: "Tidy up"} {
		j.giveLabel(ctx, askOf(t, j, words), label)
	}
	for _, words := range []string{taken, first, second} {
		was := askOf(t, j, words)
		if was.Label == "" {
			t.Errorf("%q has no label: %+v", words, was)
		}
		if _, name := j.fileAsk(ctx, words, ""); name != was.Name {
			t.Errorf("%q typed again is `%s`, and was `%s`", words, name, was.Name)
		}
		askOf(t, j, words)
	}
	if all := b.mem(`println(mem.Show())`); strings.Count(all, "\"asked: ") != 3 {
		t.Errorf("mem holds other than the three messages:\n%s", all)
	}
}

// What the session keeps of a labelled message on disk goes by the new name
// too: its probes, and the message itself, which a probe that fails later
// opens again with the words the person typed, and its prompt (for a
// rewind that takes it back: takenBack).
func TestLabelledMessageOpenedAgain(t *testing.T) {
	b := newBench(t, Options{}, nil)
	j, ctx := b.join(), context.Background()
	const words = "the banner is crooked, put it right"
	if _, err := b.ts.Append(transcript.Entry{Type: transcript.TypeUser, Message: core.UserText(words),
		Extra: map[string]json.RawMessage{loopKey: json.RawMessage(`{"kind":"prompt","id":"p-banner"}`)}}); err != nil {
		t.Fatal(err)
	}
	j.fileAsk(ctx, words, "p-banner")
	was := askOf(t, j, words)
	j.mu.Lock()
	j.probes.list = []probeRecord{{Todo: was.Name, Name: "straight", Command: "true", Guards: true}}
	j.mu.Unlock()
	j.keepProbes()
	name := j.giveLabel(ctx, was, "Fix banner")
	if name != "fix-banner" {
		t.Fatalf("the todo is called %q", name)
	}
	var again join
	again.probes.load(b.ts.Entries())
	if len(again.probes.list) != 1 || again.probes.list[0].Todo != name {
		t.Errorf("the session's file keeps the probes as %+v", again.probes.list)
	}

	j.mu.Lock()
	j.asks.open = nil
	j.mu.Unlock()
	j.keepAsks()
	if closed := closedAsks(b.ts.Entries(), b.ts.ID()); len(closed) != 1 || closed[0].Name != name {
		t.Errorf("the closed messages are %+v, want the one, by its new name", closed)
	}
	j.askAgain(name, "asked: Fix banner")
	r := askOf(t, j, words)
	if r.Name != name || r.Label != "Fix banner" || !r.At.Equal(was.At) || r.Prompt != "p-banner" || r.Found == "" {
		t.Errorf("the message opened again: %+v", r)
	}
	j.keepAsks()
	if closed := closedAsks(b.ts.Entries(), b.ts.ID()); len(closed) != 0 {
		t.Errorf("a message that is open is among the closed: %+v", closed)
	}
}

// The labels of what a turn leaves open are made one at a time, and a prompt
// typed meanwhile does not wait for the rest of them.
func TestLabelsGiveWayToAPrompt(t *testing.T) {
	w := newWorld(t, says("Once the box is here."), says("Once the desk is free."), says("The third."))
	var controls app.SessionControls
	var asked []string
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		switch kind {
		case sideAsks:
			return verdicts(r, "in progress", "it waits")
		case sideLabel:
			msgs := messagesOf(r)
			shown := msgs[len(msgs)-1].text
			asked = append(asked, fmt.Sprintf("%d: %s", len(w.script.reqs), shown))
			switch len(asked) {
			case 1:
				// No answer: asked for again as the next turn ends.
				return &apptest.Reply{Status: 400, Body: `{"error":{"message":"the request cannot be read"}}`}
			case 2:
				if _, err := controls.Submit(agent.Prompt{Text: "paint the third wall"}); err != nil {
					t.Errorf("the prompt could not be sent: %v", err)
				}
				for deadline := time.Now().Add(10 * time.Second); len(controls.Queued()) == 0 && time.Now().Before(deadline); {
					time.Sleep(5 * time.Millisecond)
				}
			}
			return &apptest.Reply{Text: fmt.Sprintf("Label number %d", len(asked))}
		}
		return nil
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		controls = c
		f.say(ctx, c, "send the first parcel")
		f.say(ctx, c, "tidy the second desk")
		w.waitRequests(3)
		if err := c.Wait(ctx); err != nil {
			t.Errorf("waiting for the third turn: %v", err)
		}
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()
	if len(asked) != 4 {
		t.Fatalf("the labels asked for: %q, want 4", asked)
	}
	for i, want := range []struct{ after, words string }{{"1: ", "first parcel"}, {"2: ", "first parcel"}, {"3: ", "second desk"}, {"3: ", "third wall"}} {
		if !strings.HasPrefix(asked[i], want.after) || !strings.Contains(asked[i], want.words) {
			t.Errorf("label %d was asked for so: %q, want after request %sof the %s", i+1, asked[i], want.after, want.words)
		}
	}
}
