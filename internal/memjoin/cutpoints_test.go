package memjoin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
)

// The cut points gnosh names in its requests (spec/gnosh/frames.md section
// 12.11, spec/DECISIONS.md item 483), held against a model server that keeps
// save points at them: whole sessions, each with cuts of its own, whose every
// request is to be read anew from the first message that changed on
// (apptest.Model.CheckCuts, which also writes the requests down for a real
// server).

// looks is n replies that each read a file of its own, of size bytes, whose
// every line holds word.
func (w *world) looks(word string, n, size int) []apptest.Reply {
	var out []apptest.Reply
	for i := range n {
		name := fmt.Sprintf("%s%d.txt", word, i)
		w.Write(name, filler(fmt.Sprintf("%s%d", word, i), size))
		out = append(out, reply(call(fmt.Sprintf("%s%d", word, i), "Read", map[string]any{"file_path": name})))
	}
	return out
}

// plays gives the model its replies.
func (w *world) plays(replies ...[]apptest.Reply) {
	for _, r := range replies {
		w.script.add(r...)
	}
}

// these are replies, for plays.
func these(r ...apptest.Reply) []apptest.Reply { return r }

// sits runs an interactive session with do at its controls.
func (w *world) sits(do func(ctx context.Context, c app.SessionControls, f *front), args ...string) {
	w.t.Helper()
	_, res := w.attach(func(ctx context.Context, c app.SessionControls, f *front) int {
		do(ctx, c, f)
		c.Quit("prompt_input_exit")
		return 0
	}, append(args, "-y")...)
	res.wantCode(w.t, 0)
}

// talks is a session in which the person types the prompts, each once the
// one before it is answered.
func (w *world) talks(prompts ...string) {
	w.t.Helper()
	w.sits(func(ctx context.Context, c app.SessionControls, f *front) {
		for _, p := range prompts {
			f.say(ctx, c, p)
		}
	})
}

func TestCutPointsInSessions(t *testing.T) {
	const (
		small = 500  // the bytes of a file whose read is some 150 tokens,
		fair  = 2000 // and of one whose read is some 550
		moves = `{"providers": {"local": {"cacheReuse": true}}}`
	)
	start := startTokens(t, "review the files")
	// Loading mem into the GnoVM takes seconds, and a process has one client of
	// it (gnovm.Acquire). The sessions share this one, loaded once, and its
	// folder, where each project has a mem of its own.
	machines := t.TempDir()
	vms, err := gnovm.Acquire(gnovm.ClientOptions{Options: gnovm.Options{Dir: machines}, InProcess: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vms.Release)
	// fills sets the window so that room is made once a session has grown by
	// tokens from what it starts with.
	fills := func(w *world, tokens int) { w.Model.SetWindow(((start+tokens)*5 + 3) / 4) }
	// plan is a plan of one todo, entered, and done the todo and then the
	// plan popped.
	plan := these(
		reply(memCall("p1", `mem.Todo("review the files", "read them all").Push()`)),
		reply(memCall("p2", `mem.Next()`)),
	)
	done := these(
		reply(memCall("p3", `mem.Pop("they say nothing new")`)),
		reply(memCall("p4", `mem.Pop("read, and there is nothing to do")`)),
		says("Reviewed."),
	)
	// talk is twelve questions, each with an answer of some 1,100 tokens.
	talk := func(w *world) {
		var questions []string
		for i := range 12 {
			questions = append(questions, fmt.Sprintf("question %d?", i))
			w.plays(these(says(fmt.Sprintf("Answer %d. ", i) + strings.Repeat("It is a long answer, and it goes on. ", 90))))
		}
		w.script.onSide = asideSidesOf(asideQuestion)
		w.talks(questions...)
	}
	pop := []apptest.Cut{{Why: "pop"}, {Why: "pop"}} // the todo, and the plan
	for _, s := range []struct {
		name string
		play func(w *world)
		cuts []apptest.Cut
	}{
		// A question of eight replies typed in the middle of a todo, gone when
		// the person goes back to the work.
		{"question", func(w *world) {
			w.plays(asidePlan(), w.looks("fact", 7, fair), these(says(asideAnswer), says("Going on.")))
			w.talks(asideWork, asideQuestion, asideBack)
		}, []apptest.Cut{{Why: "exchange"}}},
		// A question the person goes on with for a turn, and both gone.
		{"question-gone-on-with", func(w *world) {
			w.plays(asidePlan(), w.looks("fact", 4, fair), these(says(asideAnswer)), w.looks("foot", 3, fair), these(says(asideMoreSaid), says("Going on.")))
			w.script.onSide = asideSides(asideMore)
			w.talks(asideWork, asideQuestion, asideMore, asideBack)
		}, []apptest.Cut{{Why: "exchange"}}},
		// The same, with gnosh started anew before the person goes back.
		{"question-then-restart", func(w *world) {
			w.plays(asidePlan(), w.looks("fact", 7, fair), these(says(asideAnswer), says("Going on.")))
			w.talks(asideWork, asideQuestion)
			w.sits(func(ctx context.Context, c app.SessionControls, f *front) { f.say(ctx, c, asideBack) }, "-c")
		}, []apptest.Cut{{Why: "exchange"}}},
		// A question whose answer the work needs: only its calls go. Its words
		// stay, and lie between its cut point and what changed.
		{"answered-question", func(w *world) {
			w.plays(asidePlan(), w.looks("fact", 7, fair), these(says(asideAnswer), says("Going on.")))
			w.script.onSide = needsOf(needsWords)
			w.talks(asideWork, asideQuestion, asideBack)
		}, []apptest.Cut{{Why: "exchange", Below: 1}}},
		// A question after a turn that a watcher woke and that mem ended: that
		// turn's last word is a call's result. (After such a turn, and after a
		// stop, the words of a question always stay.)
		{"question-after-a-halt", func(w *world) {
			w.plays(these(
				reply(memCall("c1", `mem.Todo("fix the video player", "read the player code").Push()`)),
				says("I stand in the plan."),
				reply(memCall("c2", `mem.Todo("audit the inbox").Push()`)),
				reply(call("c3", "Bash", map[string]any{"command": untilGo, "description": "watch the inbox", "run_in_background": true})),
				says("The watcher runs."),
				reply(memCall("c4", `mem.Pop("the inbox is audited")`)),
				reply(memCall("c5", `mem.Next()`)),
			), w.looks("fact", 7, fair), these(says(asideAnswer), says("Going on.")))
			var halted atomic.Bool
			w.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
				if rep := inProgress(kind, r); rep != nil && !halted.Load() {
					return rep
				}
				return asideSidesOf(asideQuestion)(kind, r)
			}
			w.sits(func(ctx context.Context, c app.SessionControls, f *front) {
				f.say(ctx, c, "fix the video player")
				f.say(ctx, c, "audit the inbox, and watch it")
				w.Write("go", "")
				w.waitRequests(7)
				if err := c.Wait(ctx); err != nil {
					w.t.Error(err)
				}
				halted.Store(true)
				f.say(ctx, c, asideQuestion)
				f.say(ctx, c, asideBack)
			})
		}, []apptest.Cut{{Why: "pop"}, {Why: "exchange", Below: 1}}},
		// The same after a turn that the person stopped in a tool.
		{"question-after-a-stop", func(w *world) {
			w.plays(asidePlan()[:2],
				these(reply(call("c3", "Bash", map[string]any{"command": "touch began; " + untilGo, "description": "wait"}))),
				w.looks("fact", 7, fair), these(says(asideAnswer), says("Going on.")))
			w.sits(func(ctx context.Context, c app.SessionControls, f *front) {
				if _, err := c.Submit(agent.Prompt{Text: asideWork}); err != nil {
					w.t.Error(err)
				}
				for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
					if _, err := os.Stat(w.Path("began")); err == nil {
						break
					}
				}
				c.Interrupt()
				if err := c.Wait(ctx); err != nil {
					w.t.Error(err)
				}
				f.say(ctx, c, asideQuestion)
				f.say(ctx, c, asideBack)
			})
		}, []apptest.Cut{{Why: "exchange", Below: 1}}},
		// A message of the person's own turn inside a todo, whose todo the
		// model enters after three reads for it, and pops: the frame begins at
		// the message (spec/DECISIONS.md item 486), and so does the cut. The
		// first reply after the message was read before the frame named it,
		// so the request is read anew from the message.
		{"asked", func(w *world) {
			w.plays(plan, w.looks("part", 2, fair), these(says("Two files read. Shall I go on?")),
				w.looks("license", 3, fair), these(
					reply(memCall("a1", `mem.Frame("asked-note-what-license").Push()`)),
					reply(memCall("a2", `mem.Pop("the license is MIT")`)),
					says("The license is MIT."),
				))
			w.talks("review the files", "note what the license says")
		}, []apptest.Cut{{Why: "pop", Below: 1}}},
		// A todo of eight replies popped, and the plan after it.
		{"todo", func(w *world) {
			w.plays(plan, w.looks("part", 7, fair), done)
			w.talks("review the files")
		}, pop},
		// The same, entered by one of three calls of a reply.
		{"todo-entered-among-calls", func(w *world) {
			a, b := w.looks("before", 1, fair)[0], w.looks("after", 1, fair)[0]
			w.plays(plan[:1], these(reply(a.Calls[0], memCall("p2", `mem.Next()`), b.Calls[0])),
				w.looks("part", 7, fair), done)
			w.talks("review the files")
		}, pop},
		// A todo whose oldest rounds slid out, popped.
		{"slide-then-pop", func(w *world) {
			fills(w, 8000)
			w.plays(plan, w.looks("part", 14, fair), done)
			w.talks("review the files")
		}, append([]apptest.Cut{{Why: "slide"}}, pop...)},
		// The same on a server that moves, for which a slide writes no note.
		{"plain-slide-then-pop", func(w *world) {
			w.Settings(moves)
			fills(w, 8000)
			w.plays(plan, w.looks("part", 14, fair), done)
			w.talks("review the files")
		}, append([]apptest.Cut{{Why: "slide", Below: 1}}, pop...)},
		// What slid out lay long before the todo: the save points at the cut
		// points after it come along.
		{"plain-slide-long-before-a-todo", func(w *world) {
			w.Settings(moves)
			fills(w, 12000)
			w.plays(w.looks("early", 15, fair), plan, w.looks("part", 6, fair), done)
			w.talks("review the files")
		}, append([]apptest.Cut{{Why: "slide"}}, pop...)},
		// It lay right before the todo: they do not.
		{"plain-slide-right-before-a-todo", func(w *world) {
			w.Settings(moves)
			fills(w, 10000)
			w.plays(w.looks("early", 6, fair), plan, w.looks("part", 10, fair), done)
			w.talks("review the files")
		}, []apptest.Cut{{Why: "slide"}, {Why: "pop", Dead: true}, {Why: "pop"}}},
		// No todo at all: slides of the turn before, and of the turn itself,
		// with a nudge in the middle of it.
		{"no-todo", func(w *world) {
			fills(w, 14000)
			w.plays(w.looks("early", 5, fair), these(says("Read.")), w.looks("late", 2, fair), these(apptest.Reply{}), w.looks("later", 25, fair), these(says("All read.")))
			w.script.onSide = asideSidesOf(asideQuestion)
			w.talks("read the first files", "now the others")
		}, []apptest.Cut{{Why: "slide"}, {Why: "slide"}}},
		{"plain-slide-with-no-todo", func(w *world) {
			w.Settings(moves)
			fills(w, 14000)
			w.plays(w.looks("early", 5, fair), these(says("Read.")), w.looks("late", 2, fair), these(apptest.Reply{}), w.looks("later", 25, fair), these(says("All read.")))
			w.script.onSide = asideSidesOf(asideQuestion)
			w.talks("read the first files", "now the others")
		}, []apptest.Cut{{Why: "slide"}, {Why: "slide"}}},
		// A talk with no call to a tool: its oldest exchanges slide out, after
		// the first. (That place is not named: the first is read again.)
		{"talk", func(w *world) {
			fills(w, 8000)
			talk(w)
		}, []apptest.Cut{{Why: "slide", Below: 2}}},
		{"plain-slide-of-a-talk", func(w *world) {
			w.Settings(moves)
			fills(w, 8000)
			talk(w)
		}, []apptest.Cut{{Why: "slide", Below: 2}}},
		// A summary the person asked for inside a todo, which is popped in the
		// turn after it.
		{"compact-then-pop", func(w *world) {
			w.plays(plan, w.looks("part", 7, fair), these(says("Seven files are read. Shall I go on?"), says("SUMMARY: seven files are read.")), w.looks("more", 10, small), done)
			w.script.onSide = asideSidesOf(asideQuestion)
			w.sits(func(ctx context.Context, c app.SessionControls, f *front) {
				f.say(ctx, c, "review the files")
				if _, err := c.Command(ctx, "/compact"); err != nil {
					w.t.Error(err)
				}
				f.say(ctx, c, "go on with the review")
			})
		}, append([]apptest.Cut{{Why: "summary"}}, pop...)},
		// A summary the person asked for after two turns, and their next prompt.
		{"compact", func(w *world) {
			w.plays(w.looks("early", 2, fair), these(says("Read.")), w.looks("part", 7, fair), these(says("Read too."), says("SUMMARY: nine files are read."), says("Nothing.")))
			w.script.onSide = asideSidesOf(asideQuestion)
			w.sits(func(ctx context.Context, c app.SessionControls, f *front) {
				f.say(ctx, c, "read the first files")
				f.say(ctx, c, "and the others")
				if _, err := c.Command(ctx, "/compact"); err != nil {
					w.t.Error(err)
				}
				f.say(ctx, c, "what is left?")
			})
		}, []apptest.Cut{{Why: "summary"}}},
		// The last prompt taken back, and another typed.
		{"rewind", func(w *world) {
			w.plays(w.looks("early", 2, fair), these(says("Read.")), w.looks("part", 7, fair), these(says("Read too."), says("As you say.")))
			w.script.onSide = asideSidesOf(asideQuestion)
			w.sits(func(ctx context.Context, c app.SessionControls, f *front) {
				f.say(ctx, c, "read the first files")
				f.say(ctx, c, "and the others")
				if _, err := c.Command(ctx, "/rewind 2"); err != nil {
					w.t.Error(err)
				}
				f.say(ctx, c, "leave the others")
			})
		}, []apptest.Cut{{Why: "other"}}},
		// A sub-agent that takes a todo.
		{"sub-agent", func(w *world) {
			w.Write(filepath.Join(w.Home, ".claude", "agents", "shaper.md"),
				"---\nname: shaper\ndescription: Takes a todo of the plan in mem and does it.\ntools: Read, gnovm_run\n---\n\nYou are the shaper. The plan is in mem: call gnovm_run with the name mem.\n")
			w.plays(these(
				reply(memCall("m1", `mem.Todo("build the shapes", "circle", "square").Parallel()`)),
				reply(call("m2", "Agent", map[string]any{"description": "take a todo", "prompt": "Take the next todo of the plan and do it.", "subagent_type": "shaper"})),
				reply(memCall("s1", `mem.Next()`)),
			), w.looks("part", 7, fair), these(
				reply(memCall("s2", `mem.Pop("the square is four lines")`)),
				says("The square is done."),
				says("The helper is back."),
			))
			w.talks("build the shapes")
		}, []apptest.Cut{{Why: "pop"}}},
	} {
		t.Run(s.name, func(t *testing.T) {
			w := newWorld(t)
			if err := os.MkdirAll(w.DataDir(), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(machines, filepath.Join(w.DataDir(), dataDirName)); err != nil {
				t.Fatal(err)
			}
			// (Nor is one's mem another's to find: it would change what each
			// session starts with.)
			w.Settings(`{"options": {"memReads": "none"}}`)
			w.script.onSide = asideSides()
			w.Model.SetKeep(apptest.Keep{Window: 2048, Stock: 8, Marks: 16, Moves: true})
			s.play(w)
			w.script.done()
			w.Model.CheckCuts(t, s.name, s.cuts...)
		})
	}
}
