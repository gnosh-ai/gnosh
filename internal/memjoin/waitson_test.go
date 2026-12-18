package memjoin

import (
	"context"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// What an ask in progress waits on (spec/DECISIONS.md item 455).

// His case, in other words. The model works, then ends its turn on what it
// will do next, with nothing running; the check calls his message in
// progress and names nothing it waits on, or a thing that is not running.
// On a machine where the session does not work on by itself, nothing ever
// came back to it. Now it is not done: the model is sent back, is told that
// nothing is waited on and how to wait for something outside, and does it.
func TestAnAskThatWaitsOnNothingIsNotDone(t *testing.T) {
	for _, waitsOn := range []string{"", "none", "the conversion", "bg9"} {
		t.Run("waits_on="+waitsOn, func(t *testing.T) {
			const order = "convert the talk to 1080p and put it in out/"
			w := newWorld(t,
				reply(call("c1", "Bash", map[string]any{"command": "echo fetched", "description": "fetch the talk"})),
				says("The talk is fetched. I'll convert it to 1080p next."),
				reply(call("c2", "Bash", map[string]any{"command": "echo converted", "description": "convert the talk"})),
				says("The talk is in out/talk-1080p.mp4."),
			)
			checks := 0
			w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
				if kind != sideAsks {
					return nil
				}
				checks++
				if checks == 1 {
					return verdictsWaiting(r, "in progress", "the conversion is under way", waitsOn)
				}
				return verdicts(r, "done", "the conversion's output shows the file")
			}
			w.run("-y", "-p", order).wantCode(t, 0)
			w.script.done()
			reqs := w.script.requests()
			if len(reqs) != 4 {
				t.Fatalf("the session made %d requests, want the order's two, a send-back and the work after it", len(reqs))
			}
			has(t, "the send-back", lastUser(t, reqs[2]), askSentBack, order,
				"it is not waiting on anything", "the conversion is under way",
				"start a command in the background that waits for it")
			if checks != 2 {
				t.Errorf("the asks were checked %d times, want twice", checks)
			}
		})
	}
}

// An ask that waits on a thing that runs beside the conversation, by its
// first word on the list the check is shown, is in progress: the turn ends,
// and the thing's end brings it back. So is one that waits on an answer
// asked of the person.
func TestAnAskThatWaitsOnSomethingIsInProgress(t *testing.T) {
	for _, c := range []struct {
		name, waitsOn string
		first         apptest.Reply
		last          string
	}{
		{"a command in the background", "bg1",
			reply(call("c1", "Bash", map[string]any{"command": untilGo, "description": "wait for the upload", "run_in_background": true})),
			"The upload runs; its end brings me back."},
		{"the same, as a check may copy it", "`bg1 (wait for the upload)`",
			reply(call("c1", "Bash", map[string]any{"command": untilGo, "description": "wait for the upload", "run_in_background": true})),
			"The upload runs; its end brings me back."},
		{"the person's answer", "user",
			says("Which size, 1080p or 720p?"), ""},
		{"the person's answer, in other words", "the user",
			says("Which size, 1080p or 720p?"), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			replies := []apptest.Reply{c.first}
			if c.last != "" {
				replies = append(replies, says(c.last))
			}
			w := newWorld(t, replies...)
			w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
				if kind == sideAsks {
					return verdictsWaiting(r, "in progress", "it waits", c.waitsOn)
				}
				return nil
			}
			_, res := w.attach(func(ctx context.Context, ctl app.SessionControls, f *front) int {
				f.say(ctx, ctl, "convert the talk")
				ctl.Quit("prompt_input_exit")
				return 0
			}, "-y")
			res.wantCode(t, 0)
			w.script.done()
			if n := len(w.script.requests()); n != len(replies) {
				t.Errorf("the session made %d requests, want %d: no send-back", n, len(replies))
			}
			for _, r := range w.script.requests() {
				if strings.Contains(lastUser(t, r), askSentBack) {
					t.Errorf("an ask that waits on %q was sent back:\n%s", c.waitsOn, lastUser(t, r))
				}
			}
			open := w.askBookOf(w.Sessions()[0])
			if len(open) != 1 || open[0]["waits"] != true || !strings.HasPrefix(open[0]["found"].(string), "in progress") {
				t.Errorf("the record of open asks: %v", open)
			}
		})
	}
}

// waitsOnSomething reads what a check names, as a small model writes it.
func TestWaitsOnSomething(t *testing.T) {
	beside := []string{
		"bg3 (Inbox messages from other boxes (new only))",
		`df3079fd  "*/28 * * * *"  recurring, next run at 21:28: Check the inbox`,
	}
	for on, want := range map[string]bool{
		"user": true, "User": true, "the user": true, "you": true, "`user`": true,
		"bg3": true, "BG3": true, "`bg3`": true, "bg3 (Inbox messages from other boxes (new only))": true,
		"df3079fd": true, `"df3079fd"`: true,
		"": false, "none": false, "nothing": false, "null": false,
		"bg4": false, "the conversion": false, "the upload": false, "outside": false, "the agent": false,
	} {
		if got := waitsOnSomething(on, beside); got != want {
			t.Errorf("waitsOnSomething(%q) = %v, want %v", on, got, want)
		}
	}
	if waitsOnSomething("bg3", nil) {
		t.Error("with nothing running, bg3 is waited on")
	}
}
