package memjoin

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// The tests of what the agent saw with its own eyes (sight.go,
// spec/DECISIONS.md item 450). Jae, 16 December 2026, of a chat on a machine
// at home: "I have repeatedly asked [it] to make the animations more
// realistic, but none of them are. ... figure out what is wrong with gnosh
// or is it the model?"

// The line of the check's request that says what the agent looked at.
const sightCounted = "Pictures the agent's tools showed it since, which gnosh counted: "

// looked is a call that showed the agent n pictures, edited a call that
// changed a file, and ran a command.
func looked(n int) event { return event{kind: evCall, tool: "Read", answered: true, pictures: n} }
func edited() event      { return event{kind: evCall, tool: "Edit", answered: true} }
func ran() event         { return event{kind: evCall, tool: "Bash", answered: true} }
func ranLine(line string) event {
	input, _ := json.Marshal(map[string]string{"command": line})
	return event{kind: evCall, tool: "Bash", answered: true, input: input}
}
func typed(s string) event {
	return event{kind: evPrompt, text: s}
}

// gnosh counts the pictures the agent was shown since the person typed a
// message, and how many came after its last call that may have changed
// something: a look from before the change shows nothing of the result.
func TestSightSince(t *testing.T) {
	const ask = "make it look real"
	for _, c := range []struct {
		name            string
		events          []event
		pictures, after int
	}{
		{"an edit, and nobody looked", []event{typed(ask), edited()}, 0, 0},
		{"a look after the edit", []event{typed(ask), edited(), ran(), looked(1)}, 1, 1},
		{"a look before the edit only", []event{typed(ask), looked(2), edited()}, 2, 0},
		{"looks before and after", []event{typed(ask), looked(1), ran(), looked(3)}, 4, 3},
		{"a command after the look", []event{typed(ask), edited(), looked(1), ran()}, 1, 0},
		{"a commit after the look changes nothing", []event{typed(ask), edited(), looked(1), ranLine(`git add -A && git commit -q -m ball && git push`)}, 1, 1},
		{"nor does a listing", []event{typed(ask), edited(), looked(2), ranLine(`ls -la out | head -3; git status`)}, 2, 2},
		{"a render after the look is a change", []event{typed(ask), edited(), looked(1), ranLine(`node render.js`)}, 1, 0},
		{"and so is anything written with a redirect", []event{typed(ask), looked(1), ranLine(`echo 'g = 9.81' > sim.cfg`)}, 1, 0},
		{"or a commit that runs something first", []event{typed(ask), looked(1), ranLine(`make frames && git commit -am frames`)}, 1, 0},
		{"or a git command that moves files", []event{typed(ask), looked(1), ranLine(`git checkout -- sim.js`)}, 1, 0},
		{"a sub-agent's work is a change", []event{typed(ask), looked(1), {kind: evCall, tool: "Agent", answered: true}}, 1, 0},
		{"a search after the look changes nothing", []event{typed(ask), edited(), looked(1), {kind: evCall, tool: "Grep", answered: true}}, 1, 1},
		{"looks from before the message do not count", []event{typed("something else"), looked(5), typed(ask), edited()}, 0, 0},
		{"a failed read showed nothing", []event{typed(ask), edited(), {kind: evCall, tool: "Read", answered: true, failed: true, pictures: 1}}, 0, 0},
		{"the same words typed twice: since the second", []event{typed(ask), edited(), looked(1), typed(ask), edited()}, 0, 0},
		{"a message kept cut short", []event{typed("x"), looked(1), typed(ask + " and then a long tail"), edited(), looked(1)}, 1, 1},
		{"no prompt of those words: since the newest", []event{typed("a"), looked(1), typed("b"), edited(), looked(2)}, 2, 2},
	} {
		words := ask
		if c.name == "a message kept cut short" {
			words = ask + " and then…"
		}
		if got := sightSince(c.events, words); got.pictures != c.pictures || got.after != c.after {
			t.Errorf("%s: %d pictures, %d after the last change; want %d and %d", c.name, got.pictures, got.after, c.pictures, c.after)
		}
	}
}

// A judge reads words alone, so a result that came with pictures says so.
func TestWrittenSaysAResultCameWithPictures(t *testing.T) {
	out := written([]event{
		{kind: evCall, tool: "Read", input: []byte(`{"file_path":"/w/frame.png"}`), answered: true, text: "[/w/frame.png: a PNG image, 80 KiB.]", pictures: 1},
		{kind: evCall, tool: "Read", input: []byte(`{"file_path":"/w/notes.txt"}`), answered: true, text: "1\tnotes"},
		{kind: evCall, tool: "shots", input: []byte(`{}`), answered: true, text: "three views", pictures: 3},
	}, clipLevels[0])
	has(t, "the laid-out conversation", out,
		"the tool returned, with 1 picture: [/w/frame.png: a PNG image, 80 KiB.]",
		"the tool returned: 1\tnotes",
		"the tool returned, with 3 pictures: three views")
}

// What the check is told of each message, in the words of its request.
func TestAskCheckIsToldWhatTheAgentLookedAt(t *testing.T) {
	set := prompt.Builtin()
	req := set.AskCheck(prompt.AskCheckInput{Asks: []prompt.AskShown{
		{Name: "a", Words: "make it prettier"},
		{Name: "b", Words: "make it smoother", Pictures: 3, PicturesAfter: 2},
		{Name: "c", Words: "make it bigger", Pictures: 3},
		{Name: "d", Words: "make it real", Pictures: 9, PicturesAfter: 9, Blind: true},
	}})
	has(t, "the check's request", req.Prompt,
		"make it prettier\n"+sightCounted+"none\n",
		"make it smoother\n"+sightCounted+"3, 2 of them after its last command or edit\n",
		"make it bigger\n"+sightCounted+"3, none of them after its last command or edit\n",
		"make it real\n"+sightCounted+"none: its model takes no pictures")
	has(t, "the check's instructions", req.System, "how something looks or moves", "gnosh counted them, so trust that count",
		"nobody has looked at the result", "pay the count no mind")
}

// onePixel is a PNG picture of one pixel.
func onePixel(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// His case. A message asks that something look better. The model changes a
// file and says that it looks better now: the check is told that the agent
// was shown no picture, finds the message not done, and the agent is sent
// back. It looks at the result, and the check is told of one picture after
// its last change. Before, the edit alone had the person told "Done", of a
// result nobody had looked at.
func TestAskAboutLooksIsCheckedAgainstWhatTheAgentSaw(t *testing.T) {
	const order = "make the ball look more real"
	w := newWorld(t,
		reply(call("c1", "Write", map[string]any{"file_path": "ball.svg", "content": "<svg/>\n"})),
		says("The ball looks more real now."),
		// Sent back to it: the look.
		reply(call("c2", "Read", map[string]any{"file_path": "ball.png"})),
		says("The picture shows a flat grey disc with no shadow: it does not look real yet."),
	)
	w.Write("ball.png", onePixel(t))
	var shown []string
	w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideAsks {
			return nil
		}
		shown = append(shown, lastUser(t, r))
		if len(shown) == 1 {
			return verdicts(r, "not done", "nobody has looked at the ball: make a picture of it as it is now, read it, and say what it shows")
		}
		return verdicts(r, "in progress", "the agent looked, says it is not real yet, and goes on")
	}
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, order)
		c.Quit("prompt_input_exit")
		return 0
	}, "-y")
	res.wantCode(t, 0)
	w.script.done()

	if len(shown) != 2 {
		t.Fatalf("the check of the asks ran %d times, want 2", len(shown))
	}
	// After the edit alone: nothing was looked at.
	has(t, "what the first check was shown", shown[0], order, sightCounted+"none\n", "The ball looks more real now.")
	hasNot(t, "what the first check was shown", shown[0], "with 1 picture")
	// After the look: one picture, after the last change, and the result
	// that came with it is marked in the conversation.
	has(t, "what the second check was shown", shown[1], sightCounted+"1, 1 of them after its last command or edit\n", "the tool returned, with 1 picture: ")
	// The send-back carries what is missing, in the check's words.
	reqs := w.script.requests()
	if len(reqs) != 4 {
		t.Fatalf("the session made %d requests, want 4", len(reqs))
	}
	has(t, "the send-back", lastUser(t, reqs[2]), askSentBack, "nobody has looked at the ball", "Do what is missing now")
	if !strings.Contains(conversation(reqs[3]), "a PNG image") {
		t.Errorf("the agent was not shown the picture it read:\n%s", conversation(reqs[3]))
	}
}
