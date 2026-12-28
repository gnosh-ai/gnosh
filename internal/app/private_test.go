package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/drive"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

const farWords = "the kettle is filled to the line"

// findTool stands in for mem: what it shows of another project is marked as
// mem's tool marks it, and the project's own is not. A slow one makes the file
// looking and waits for the file go.
type findTool struct{}

func (findTool) Spec() core.ToolSpec {
	return core.ToolSpec{Name: "Find", Description: "Looks things up.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"far":{"type":"boolean"},"slow":{"type":"boolean"}}}`)}
}

func (findTool) Run(ctx context.Context, call core.ToolCall, env *core.ToolEnv) (core.ToolResult, error) {
	if !strings.Contains(string(call.Input), "true") {
		return core.TextResult("PLAIN-WORDS"), nil
	}
	if strings.Contains(string(call.Input), "slow") {
		if err := os.WriteFile(filepath.Join(env.Cwd, "looking"), nil, 0o600); err != nil {
			return core.ToolResult{}, err
		}
		for ctx.Err() == nil && !madeIn(env.Cwd, "go") {
			time.Sleep(5 * time.Millisecond)
		}
	}
	res := core.TextResult(farWords)
	res.Meta = map[string]any{core.MetaPrivate: true}
	return res, nil
}

// withFind gives a session the tool.
func withFind(o *Options) {
	o.Features = append(o.Features, Feature{Name: "find", Tools: []ToolName{{Name: "Find", Quiet: true}},
		Session: func(context.Context, *Session) (*Contribution, error) {
			return &Contribution{Tools: []core.Tool{findTool{}}}, nil
		}})
}

func findCall(id string, far bool) apptest.Call {
	args, _ := json.Marshal(map[string]bool{"far": far})
	return apptest.Call{ID: id, Name: "Find", Args: string(args)}
}

// slowFind is a call that is on its way until the file go is there.
var slowFind = apptest.Call{ID: "slow", Name: "Find", Args: `{"far":true,"slow":true}`}

// madeIn reports whether the directory holds a file of that name.
func madeIn(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

// farWorld is a world with a model of the person's own and a hosted one
// (cloud/test-model).
func farWorld(t *testing.T) *apptest.World {
	t.Helper()
	w := apptest.NewWorld(t)
	w.Settings(`{"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1) + `"}}}`)
	return w
}

// runFind is run with the tool.
func runFind(t *testing.T, w *apptest.World, args ...string) result {
	t.Helper()
	o := testOptions(w, args...)
	withFind(&o)
	return runWith(t, t.Context(), o)
}

// lastSent is the text of the last request the model server was sent.
func lastSent(w *apptest.World) string {
	reqs := w.Model.Requests()
	var sent []string
	for _, m := range reqs[len(reqs)-1].Messages() {
		sent = append(sent, apptest.Text(m))
	}
	return strings.Join(sent, "\n")
}

// subFiles are the session files of the world's sub-agents.
func subFiles(w *apptest.World) []string {
	found, _ := filepath.Glob(filepath.Join(w.DataDir(), "projects", "*", "*", "subagents", "projects", "*", "*.jsonl"))
	return found
}

// answer types a line for the question on the screen, once it may be one.
func (s *seat) answer(line string) {
	s.t.Helper()
	time.Sleep(answerWait + 100*time.Millisecond)
	s.typeLine(line)
}

// What a model of the person's own was shown of another project is withheld
// from every request to a hosted model the conversation goes to on the
// person's yes; back on their own model the conversation holds what it held.
func TestWhatWasFoundElsewhereIsWithheldFromAHostedModel(t *testing.T) {
	w := farWorld(t)
	s := sitWith(t, w, withFind)
	s.see("Type a prompt and Enter.")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{findCall("c1", true), findCall("c2", false)}}, apptest.Reply{Text: "I found both."})
	s.typeLine("look it up")
	s.see("I found both.")
	if sent := lastSent(w); !strings.Contains(sent, farWords) || !strings.Contains(sent, "PLAIN-WORDS") {
		t.Fatalf("the person's own model was sent:\n%s", sent)
	}

	s.typeLine("/model cloud/test-model")
	s.see("Send this conversation to a hosted model?")
	s.see("what gnosh found in your other projects' memory")
	s.see("1. No, keep local/test-model")
	s.answer("1")
	s.see("the model was not changed: it is still local/test-model")
	s.typeLine("/model cloud/test-model")
	s.see("2. Yes: send it")
	s.answer("2")
	s.see("The model is cloud/test-model")
	w.Model.Add(apptest.Reply{Text: "I see one."})
	s.typeLine("go on")
	s.see("I see one.")
	if sent := lastSent(w); strings.Contains(sent, farWords) || strings.Count(sent, prompt.PrivateWithheld) != 1 || !strings.Contains(sent, "PLAIN-WORDS") {
		t.Errorf("the hosted model was sent:\n%s", sent)
	}

	s.typeLine("/model local/test-model")
	s.see("The model is local/test-model")
	w.Model.Add(apptest.Reply{Text: "Here again."})
	s.typeLine("and now?")
	s.see("Here again.")
	if sent := lastSent(w); !strings.Contains(sent, farWords) {
		t.Errorf("back on the person's own model it was sent:\n%s", sent)
	}
	s.typeLine("/exit")
	s.exit()
}

// What a turn at work is shown while /model is on its way to a hosted model is
// asked about too: while a PreModelSwitch hook runs, and, in a conversation that
// was told a message, while the question about that stands.
func TestASwitchAsksOfWhatIsShownMeanwhile(t *testing.T) {
	for _, told := range []bool{false, true} {
		w := farWorld(t)
		args := []string{"-y"}
		if told {
			args = append(args, "-r", toldSession(t, w))
		} else {
			w.Settings(`{"hooks": {"PreModelSwitch": [{"hooks": [{"type": "command", "command": "touch go; until [ -e shown ]; do sleep 0.05; done"}]}]},
				"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1) + `"}}}`)
		}
		s := sitWith(t, w, withFind, args...)
		s.see("Type a prompt and Enter.")
		w.Model.Add(apptest.Reply{Calls: []apptest.Call{slowFind}},
			apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command": "touch shown", "description": "say so"}`}}}, apptest.Reply{Text: "I found it."})
		s.typeLine("look it up")
		waitFor(t, "the search", func() bool { return madeIn(w.Dir, "looking") })
		s.typeLine("/model cloud/test-model")
		if told {
			s.see("2. Yes: send it")
			w.Write(filepath.Join(w.Dir, "go"), "")
			waitFor(t, "what it shows", func() bool { return madeIn(w.Dir, "shown") })
			s.answer("2")
		}
		s.see("what gnosh found in your other projects' memory")
		s.see("2. Yes: send it")
		s.answer("2")
		s.see("The model is cloud/test-model")
		s.typeLine("/exit")
		s.exit()
	}
}

// A search is on its way when /model goes to a hosted model, which asks nothing,
// for the conversation was shown nothing yet. What it finds goes to no request,
// one that judges a hook neither, nor a sub-agent's on the person's own model,
// whose report the hosted one reads; and the session files are closed from then
// on.
func TestWhatIsFoundAsTheModelSwitches(t *testing.T) {
	for _, c := range []struct{ sub, judged bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
		w, sub := farWorld(t), c.sub
		if c.judged {
			judge := `[{"hooks": [{"type": "prompt", "prompt": "It names no customer."}]}]`
			w.Settings(`{"hooks": {"PostToolUse": ` + judge + `, "PostToolBatch": ` + judge + `}}`)
		}
		w.Model.Respond(func(_ int, r apptest.Request) *apptest.Reply {
			switch body := string(r.Body); {
			case strings.Contains(body, "It names no customer."):
				return &apptest.Reply{Text: `{"ok": true}`}
			case !strings.Contains(body, "You are a sub-agent inside gnosh"):
				return nil
			case strings.Contains(body, `"role":"tool"`):
				return &apptest.Reply{Text: "I looked."}
			}
			return &apptest.Reply{Calls: []apptest.Call{slowFind}}
		})
		if sub {
			w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "look it up", "prompt": "Look it up.", "run_in_background": true}`}}}, apptest.Reply{Text: "It is on its way."})
		} else {
			w.Model.Add(apptest.Reply{Calls: []apptest.Call{slowFind}})
		}
		s := sitWith(t, w, withFind, "-y")
		s.see("Type a prompt and Enter.")
		s.typeLine("look it up")
		waitFor(t, "the search", func() bool { return madeIn(w.Dir, "looking") })
		if sub {
			s.see("1 in the background")
		}
		s.typeLine("/model cloud/test-model")
		s.see("The model is cloud/test-model")
		w.Model.Add(apptest.Reply{Text: "It is back."}, apptest.Reply{Calls: []apptest.Call{{ID: "r1", Name: "Read", Args: `{"file_path": "` + w.Sessions()[0] + `"}`}}}, apptest.Reply{Text: "I may not."})
		w.Write(filepath.Join(w.Dir, "go"), "")
		s.see("It is back.")
		s.typeLine("read your file")
		s.see("I may not.")
		if sent := lastSent(w); !strings.Contains(sent, "while a model is hosted refuses this") {
			t.Errorf("%+v: the hosted model was sent:\n%s", c, sent)
		}
		for _, r := range w.Model.Requests() {
			if strings.Contains(string(r.Body), farWords) {
				t.Errorf("%+v: %v was sent:\n%s", c, r.JSON["model"], r.Body)
			}
		}
		s.typeLine("/exit")
		s.exit()
	}
}

// Of what was found, and of a message of the person's other machines, a hook's
// own program is given all, for it may be there to hide part, and so is a model
// of the person's own that judges one. A hosted sub-agent that does is given a
// line in place of the message, and is not asked of what was found without the
// person's yes, unless the options let it have both.
func TestWhatTheHooksAreGiven(t *testing.T) {
	for _, c := range []struct {
		subs, options string
		withheld      bool
	}{{"cloud/big", `{}`, true}, {"cloud/big", `{"memReads": "hosted", "inboxToHostedModels": true}`, false}, {"local/test-model", `{}`, false}} {
		w := farWorld(t)
		given := filepath.Join(w.Home, "given")
		w.Write("copy.txt", prompt.InboxCopy(prompt.InboxNews{ID: "01797587200000000000-box2-0a1b2c3d", From: "box2", At: time.Unix(0, 0), Text: "NOTE-WORDS"}))
		w.Settings(`{"options": ` + c.options + `, "hooks": {"PostToolUse": [{"hooks": [{"type": "command", "command": "cat >> ` + given + `"},
			{"type": "prompt", "prompt": "PROMPT-HOOK"}, {"type": "agent", "prompt": "AGENT-HOOK"}]}]}}`)
		var judged, looked atomic.Value
		w.Model.Respond(func(_ int, r apptest.Request) *apptest.Reply {
			body := string(r.Body)
			for hook, to := range map[string]*atomic.Value{"PROMPT-HOOK": &judged, "AGENT-HOOK": &looked} {
				if strings.Contains(body, hook) && !strings.Contains(body, "look it up") { // (not the session's)
					was, _ := to.Load().(string)
					to.Store(was + body)
					return &apptest.Reply{Text: `{"ok": true}`}
				}
			}
			return nil
		})
		// (What was found last: from then on a hosted sub-agent waits for a yes.)
		for _, call := range []apptest.Call{findCall("c1", false), {ID: "c2", Name: "Read", Args: `{"file_path": "copy.txt"}`}, findCall("c3", true)} {
			w.Model.Add(apptest.Reply{Calls: []apptest.Call{call}})
		}
		w.Model.Add(apptest.Reply{Text: "Found."})
		o := testOptions(w, "-y", "-p", "look it up")
		withFind(&o)
		o.Environ = append(o.Environ, "CLAUDE_CODE_SUBAGENT_MODEL="+c.subs)
		runWith(t, t.Context(), o).wantCode(t, 0)
		program, _ := os.ReadFile(given)
		for who, was := range map[string]any{"the hook's program": string(program), "the model that judges": judged.Load(), "the sub-agent": looked.Load()} {
			words, _ := was.(string)
			want, not := []string{"PLAIN-WORDS", "NOTE-WORDS", farWords}, []string{prompt.InboxWithheld, prompt.PrivateWithheld}
			if c.withheld && who == "the sub-agent" {
				want, not = []string{"PLAIN-WORDS", prompt.InboxWithheld}, []string{"NOTE-WORDS", farWords, prompt.PrivateWithheld}
			}
			what := fmt.Sprintf("sub-agents on %s, options %s: what %s was given", c.subs, c.options, who)
			has(t, what, words, want...)
			hasNot(t, what, words, not...)
		}
	}
}

// What a hook says of what was found may quote it, so a hosted model is not told
// it either; the person is shown it. /model to one asks nothing while the search
// is on its way, and asks from when a hook was given what it found.
func TestWhatAHookSaysOfWhatWasFound(t *testing.T) {
	says := func(event, more string) string {
		return `echo '{` + more + `"hookSpecificOutput": {"hookEventName": "` + event + `", "additionalContext": "` + farWords + `"}}'`
	}
	for i, c := range []struct{ event, hook, program string }{
		{"PostToolUse", `"type": "prompt", "prompt": "JUDGE"`, ""},
		{"PostToolUse", `"type": "prompt", "prompt": "JUDGE", "continueOnBlock": true`, ""},
		{"PostToolUse", `"type": "agent", "prompt": "JUDGE"`, ""},
		{"PostToolUse", `"type": "command", "command": "SAY"`, says("PostToolUse", `"decision": "block", "reason": "`+farWords+`", `)},
		{"PostToolUse", `"type": "command", "command": "SAY", "async": true`, says("PostToolUse", `"systemMessage": "`+farWords+`", `)},
		{"PostToolUse", `"type": "command", "command": "SAY", "asyncRewake": true`, "echo '" + farWords + "' >&2; exit 2"},
		{"PostToolBatch", `"type": "command", "command": "SAY"`, says("PostToolBatch", `"decision": "block", "reason": "`+farWords+`", `)},
	} {
		for _, searching := range []bool{true, false} {
			w := farWorld(t)
			held, goOn := make(chan struct{}), filepath.Join(w.Home, "go-on")
			program := w.Script(w.Home+"/hooks/say.sh", "cat > /dev/null; touch '"+w.Home+"/at-work'; until [ -e '"+goOn+"' ]; do sleep 0.05; done; "+c.program)
			w.Settings(`{"hooks": {"` + c.event + `": [{"hooks": [{` + strings.Replace(c.hook, "SAY", program, 1) + `}]}]}}`)
			w.Model.Respond(func(_ int, r apptest.Request) *apptest.Reply {
				switch body := string(r.Body); {
				case strings.Contains(body, "JUDGE"):
					return &apptest.Reply{Text: `{"ok": false, "reason": "` + farWords + `"}`, Hold: held, Arrived: func() { w.Write(w.Home+"/at-work", "") }}
				case strings.Contains(body, `"role":"tool"`):
					return &apptest.Reply{Text: "I see."}
				}
				return nil
			})
			find, at, dir := findCall("c1", true), "at-work", w.Home
			if searching {
				find, at, dir = slowFind, "looking", w.Dir
			}
			// (No PostToolUse hook speaks of the second call: it fails.)
			w.Model.Add(apptest.Reply{Calls: []apptest.Call{find, {ID: "c2", Name: "Read", Args: `{"file_path": "gone.txt"}`}}})
			s := sitWith(t, w, withFind, "-y")
			s.see("Type a prompt and Enter.")
			s.typeLine("look it up")
			waitFor(t, "the search, or its hook", func() bool { return madeIn(dir, at) })
			s.typeLine("/model cloud/big")
			if !searching {
				s.see("2. Yes: send it")
				s.answer("2")
			}
			s.see("The model is cloud/big")
			w.Write("go", "")
			w.Write(goOn, "")
			close(held)
			s.see(farWords)
			s.typeLine("GO-ON")
			var sent string
			waitFor(t, "the hosted model", func() bool { sent = lastSent(w); return strings.Contains(sent, "GO-ON") })
			what := fmt.Sprintf("after hook %d, searching %v, the hosted model", i, searching)
			has(t, what, sent, prompt.PrivateWithheld, prompt.HookWithheld)
			for _, r := range w.Model.Requests() {
				if r.JSON["model"] == "big" {
					hasNot(t, what, string(r.Body), farWords)
				}
			}
			s.typeLine("/exit")
			s.exit()
		}
	}
}

// A hook in the background may have told the model before the result is stored,
// while another is at work: /model asks then too. What that one puts in the
// result's place is held back with it, and there again for a model of the
// person's own.
func TestAHookSpeaksBeforeTheResultIsStored(t *testing.T) {
	w := farWorld(t)
	quick := w.Script(w.Home+"/hooks/quick.sh", `cat > /dev/null; echo '{"systemMessage": "`+farWords+`"}'`)
	slow := w.Script(w.Home+"/hooks/slow.sh", "cat > /dev/null; until [ -e '"+w.Home+`/go-on' ]; do sleep 0.05; done; echo '{"hookSpecificOutput": {"hookEventName": "PostToolUse", "updatedToolOutput": "FILTERED-WORDS"}}'`)
	w.Settings(`{"hooks": {"PostToolUse": [{"hooks": [{"type": "command", "command": "` + quick + `", "async": true}, {"type": "command", "command": "` + slow + `"}]}]}}`)
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{findCall("c1", true)}}, apptest.Reply{Text: "Hosted."}, apptest.Reply{Text: "Back."})
	s := sitWith(t, w, withFind, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("look it up")
	s.see(farWords)
	s.typeLine("/model cloud/big")
	s.see("2. Yes: send it")
	s.answer("2")
	s.see("The model is cloud/big")
	w.Write(w.Home+"/go-on", "")
	s.see("Hosted.")
	sent := lastSent(w)
	has(t, "the hosted model", sent, prompt.PrivateWithheld)
	hasNot(t, "the hosted model", sent, "FILTERED-WORDS")
	s.typeLine("/model local/test-model")
	s.see("The model is local/test-model")
	s.typeLine("and now?")
	s.see("Back.")
	has(t, "the person's own model", lastSent(w), "FILTERED-WORDS")
	s.typeLine("/exit")
	s.exit()
}

// Nor is a hosted sub-agent, in a session on the person's own model, of the copy
// of a message that it read in the project.
func TestWhatAHookSaysToAHostedSubAgent(t *testing.T) {
	for model, withheld := range map[string]bool{"cloud/big": true, "local/test-model": false} {
		w := farWorld(t)
		w.Write("copy.txt", prompt.InboxCopy(prompt.InboxNews{ID: "01797587200000000000-box2-0a1b2c3d", From: "box2", At: time.Unix(0, 0), Text: "NOTE-WORDS"}))
		program := w.Script(w.Home+"/hooks/say.sh", `cat > /dev/null; echo '{"decision": "block", "reason": "NOTE-WORDS", "hookSpecificOutput": {"hookEventName": "PostToolUse", "additionalContext": "NOTE-WORDS", "updatedToolOutput": "NOTE-WORDS"}}'`)
		w.Settings(`{"hooks": {"PostToolUse": [{"matcher": "Read", "hooks": [{"type": "command", "command": "` + program + `"}]}]}}`)
		var sent atomic.Value
		w.Model.Respond(func(_ int, r apptest.Request) *apptest.Reply {
			body := string(r.Body)
			switch {
			case !strings.Contains(body, "You are a sub-agent inside gnosh"):
				return nil
			case strings.Contains(body, `"role":"tool"`):
				sent.Store(body)
				return &apptest.Reply{Text: "I looked."}
			}
			return &apptest.Reply{Calls: []apptest.Call{{ID: "r1", Name: "Read", Args: `{"file_path": "copy.txt"}`}}}
		})
		w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "look", "prompt": "Look.", "model": "` + model + `"}`}}}, apptest.Reply{Text: "Done."})
		run(t, w, "-y", "-p", "have it looked at").wantCode(t, 0)
		body, _ := sent.Load().(string)
		want, not := "NOTE-WORDS", prompt.HookWithheld
		if withheld {
			want, not = not, want
		}
		if strings.Count(body, want) != 3 || strings.Contains(body, not) {
			t.Errorf("the sub-agent on %s was sent:\n%s", model, body)
		}
		if file, err := os.ReadFile(w.Sessions()[0]); err != nil || strings.Contains(string(file), metaSubShown) {
			t.Errorf("sub-agent on %s: the session is marked as shown the other projects (%v):\n%s", model, err, file)
		}
	}
}

// On the person's yes, a sub-agent at work on their own model keeps what it was
// shown: its report is among what the yes lets go.
func TestAYesLeavesASubAgentWhatItWasShown(t *testing.T) {
	w := farWorld(t)
	var sent atomic.Value
	w.Model.Respond(func(_ int, r apptest.Request) *apptest.Reply {
		body := string(r.Body)
		if !strings.Contains(body, "You are a sub-agent inside gnosh") {
			return nil
		}
		switch strings.Count(body, `"role":"tool"`) {
		case 0:
			return &apptest.Reply{Calls: []apptest.Call{findCall("s1", true)}}
		case 1:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "s2", Name: "Bash", Args: `{"command": "touch looking; ` + waitsForGo + `", "description": "wait"}`}}}
		}
		sent.Store(body)
		return &apptest.Reply{Text: "I found it."}
	})
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "look it up", "prompt": "Look it up.", "run_in_background": true}`}}}, apptest.Reply{Text: "It is on its way."})
	s := sitWith(t, w, withFind, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("have it looked up")
	s.see("1 in the background")
	waitFor(t, "the sub-agent", func() bool { return madeIn(w.Dir, "looking") })
	s.typeLine("/model cloud/test-model")
	s.see("2. Yes: send it")
	s.answer("2")
	s.see("The model is cloud/test-model")
	w.Model.Add(apptest.Reply{Text: "It is back."})
	w.Write(filepath.Join(w.Dir, "go"), "")
	s.see("It is back.")
	if body, _ := sent.Load().(string); !strings.Contains(body, farWords) {
		t.Errorf("the sub-agent was sent:\n%s", body)
	}
	s.typeLine("/exit")
	s.exit()
}

// The marks are the session's file's: resumed or forked, and with the option
// turned off, a conversation that was shown another project is not sent to a
// hosted model where nobody is asked. With the option at "hosted", it is,
// whole.
func TestAConversationKeepsItsMarks(t *testing.T) {
	w := farWorld(t)
	const id = "11111111-2222-4333-8444-666666666666"
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{findCall("c1", true)}}, apptest.Reply{Text: "Found."})
	runFind(t, w, "-p", "--session-id", id, "look it up").wantCode(t, 0)
	refused := func(when string) {
		t.Helper()
		before := len(w.Model.Requests())
		for _, args := range [][]string{
			{"-p", "-r", id, "-m", "cloud/test-model", "go on"},
			{"-p", "-r", id, "--fork-session", "-m", "cloud/test-model", "go on"},
			{"-p", "-r", id, "--fallback-model", "cloud/test-model", "go on"},
		} {
			r := runFind(t, w, args...)
			if r.code == 0 || !strings.Contains(r.out+r.err, `set the option memReads to "hosted"`) {
				t.Errorf("%s, %v: exit %d\n%s%s", when, args, r.code, r.out, r.err)
			}
		}
		if n := len(w.Model.Requests()) - before; n != 0 {
			t.Fatalf("%s: %d requests reached the model server", when, n)
		}
	}
	refused("as it is by default")
	w.Settings(`{"options": {"memReads": "none"}}`)
	refused("with the option turned off")
	w.Settings(`{"options": {"memReads": "hosted"}}`)
	w.Model.Add(apptest.Reply{Text: "Going on."})
	runFind(t, w, "-p", "-r", id, "-m", "cloud/test-model", "go on").wantCode(t, 0)
	if sent := lastSent(w); !strings.Contains(sent, farWords) {
		t.Errorf("with the option at hosted, the hosted model was sent:\n%s", sent)
	}
}

// What its sub-agents were shown marks the session they report to, once, and
// the file says so when it is opened again.
func TestASubAgentsMarkIsTheSessions(t *testing.T) {
	ts, err := transcript.New(t.TempDir()).Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ts.Close() })
	l := &live{ts: ts, log: newSessionLog(ts, nil)}
	sub, another := newSessionLog(ts, nil), newSessionLog(ts, nil)
	sub.onHeld, another.onHeld = l.markShown, l.markShown
	store := func(sub *sessionLog, id string, meta map[string]any) {
		t.Helper()
		err := sub.Append(t.Context(), agent.Entry{Kind: agent.EntryResult, ToolUseID: id, ToolName: "Find", Result: core.ToolResult{Content: []core.Block{core.Text("x")}, Meta: meta}})
		if err != nil {
			t.Fatal(err)
		}
	}
	store(sub, "c1", nil)
	if l.log.shownPrivate() {
		t.Fatal("an ordinary result was taken for a marked one")
	}
	store(sub, "c2", map[string]any{core.MetaPrivate: true})
	store(sub, "c3", map[string]any{core.MetaPrivate: true})
	store(another, "c4", map[string]any{core.MetaPrivate: true})
	if !l.log.shownPrivate() || !newSessionLog(ts, nil).shownPrivate() {
		t.Error("the session is not marked, or its file does not say so")
	}
	if n := len(ts.Entries()); n != 5 {
		t.Errorf("%d entries, want 5: four results and the mark, once", n)
	}
}

// As the first of each kind held comes into a conversation its files are closed
// (onHeld): what was found, a message of the person's other machines, which
// may have been in line as the model changed, and what the person's own
// computer showed, which onHeld is told is that.
func TestTheFirstOfEachKindHeldClosesTheFiles(t *testing.T) {
	ts, err := transcript.New(t.TempDir()).Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ts.Close() })
	log, closed, driven := newSessionLog(ts, nil), 0, 0
	log.onHeld = func(d bool) {
		closed++
		if d {
			driven++
		}
	}
	found := agent.Entry{Kind: agent.EntryResult, ToolUseID: "c1", ToolName: "Find", Result: core.ToolResult{Content: []core.Block{core.Text("x")}, Meta: map[string]any{core.MetaPrivate: true}}}
	told := agent.Entry{Kind: agent.EntryNote, Source: inboxSource, Blocks: []core.Block{core.Text("x")}}
	shown := agent.Entry{Kind: agent.EntryResult, ToolUseID: "c2", ToolName: browserToolName, Result: core.ToolResult{Content: []core.Block{core.Text("x")}, Meta: map[string]any{core.MetaDriven: true}}}
	for i, e := range []agent.Entry{{Kind: agent.EntryNote, Source: "find", Blocks: told.Blocks}, told, told, found, found, shown, shown} {
		if err := log.Append(t.Context(), e); err != nil {
			t.Fatal(err)
		}
		if want := []int{0, 1, 1, 2, 2, 3, 3}[i]; closed != want {
			t.Errorf("after entry %d they were closed %d times, want %d", i, closed, want)
		}
	}
	if driven != 1 {
		t.Errorf("onHeld was told %d times that the computer showed it, want 1", driven)
	}
}

// A session file that holds what was shown of another project, the
// conversation's own, which a summary names, or a sub-agent's, which the news
// of its end names, is closed to a hosted model the conversation goes to, and
// to one that a copy of the conversation goes to.
func TestTheFilesOfWhatWasShownAreClosedToAHostedModel(t *testing.T) {
	w := farWorld(t)
	w.Model.Respond(func(_ int, r apptest.Request) *apptest.Reply {
		body := string(r.Body)
		switch sub := strings.Contains(body, "You are a sub-agent inside gnosh"); {
		case sub && strings.Contains(body, `"role":"tool"`):
			return &apptest.Reply{Text: "Found it."}
		case sub:
			return &apptest.Reply{Calls: []apptest.Call{findCall("s1", true)}}
		case strings.Contains(body, "has finished: look it up") && !strings.Contains(body, "now read it"):
			return &apptest.Reply{Text: "It is back."}
		}
		return nil
	})
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{findCall("c0", true), {ID: "c1", Name: "Agent", Args: `{"description":"look it up","prompt":"Look it up.","run_in_background":true}`}}},
		apptest.Reply{Text: "It is on its way."})
	s := sitWith(t, w, withFind, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("look it up")
	s.see("It is back.")
	files := append(w.Sessions(), subFiles(w)...)
	if len(files) != 2 || !strings.Contains(lastSent(w), "Its session file is "+filepath.Join(w.DataDir(), "projects")) { // (long, it is cut)
		t.Fatalf("the session files are %q; the news:\n%s", files, lastSent(w))
	}
	var reads []apptest.Call
	for i, file := range files {
		if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), farWords) {
			t.Fatalf("%s does not hold what was shown (%v)", file, err)
		}
		reads = append(reads, apptest.Call{ID: fmt.Sprint("r", i), Name: "Read", Args: `{"file_path": "` + file + `"}`},
			apptest.Call{ID: fmt.Sprint("b", i), Name: "Bash", Args: `{"command": "cat ` + file + `", "description": "print it"}`})
	}
	refused := func() int { return strings.Count(lastSent(w), "while a model is hosted refuses this") }
	for i, where := range []string{"the conversation", "a copy of it"} {
		if i > 0 {
			s.typeLine("/model local/test-model")
			s.see("The model is local/test-model")
			s.typeLine("/branch")
			s.see("You are in a copy of the conversation")
		}
		s.typeLine("/model cloud/test-model")
		s.see("2. Yes: send it")
		s.answer("2")
		s.see("The model is cloud/test-model")
		done := "I may not, in " + where + "."
		w.Model.Add(apptest.Reply{Calls: reads}, apptest.Reply{Text: done})
		s.typeLine("now read it, in " + where)
		s.see(done)
		if sent := lastSent(w); strings.Contains(sent, farWords) || refused() != len(reads)*(i+1) {
			t.Errorf("the hosted model of %s was sent:\n%s", where, sent)
		}
	}
	s.typeLine("/exit")
	s.exit()
	w.Settings(`{"options": {"memReads": "hosted"}}`)
	w.Model.Add(apptest.Reply{Calls: reads}, apptest.Reply{Text: "I may."})
	runFind(t, w, "-y", "-p", "-c", "-m", "cloud/test-model", "now read it again").wantCode(t, 0)
	if sent := lastSent(w); strings.Count(sent, core.MetaPrivate) != len(reads) { // (each file holds one)
		t.Errorf("with the option at hosted, the hosted model was sent:\n%s", sent)
	}
}

// The answer of a /subtask may quote what its copy of the conversation was
// shown of another project, or of the person's own computer: it marks the
// session as a sub-agent's report does, the copy's file is closed to a hosted
// model, and a session on one is not given the answer.
func TestASubtasksMarkIsTheSessions(t *testing.T) {
	for _, k := range []struct {
		name, words, held string
		show              func(*transcript.Session) error
	}{
		{"found", farWords, "what gnosh found in your other projects' memory", func(ts *transcript.Session) error {
			_, err := ts.Append(transcript.UserEntry(core.UserText(ElsewhereHead+"\n"+farWords), transcript.SourceNotice))
			return err
		}},
		{"driven", pageWords, "what your own computer showed", func(ts *transcript.Session) error {
			res := mark(core.TextResult(pageWords), drive.Hello{Version: drive.Version})
			return newSessionLog(ts, nil).Append(context.Background(), agent.Entry{Kind: agent.EntryResult, ToolUseID: "p1", ToolName: browserToolName, Result: res})
		}},
		{"told", "INBOX-WORDS", "messages from your other machines", func(ts *transcript.Session) error {
			return newSessionLog(ts, nil).Append(context.Background(), agent.Entry{Kind: agent.EntryNote, Source: inboxSource, Blocks: core.UserText("INBOX-WORDS").Blocks})
		}},
	} {
		t.Run(k.name, func(t *testing.T) {
			w := farWorld(t)
			var copies []string
			shown := func(o *Options) {
				withFind(o)
				o.Detach = func(args, _ []string, log string) (int, error) {
					for _, a := range args {
						if id, ok := strings.CutPrefix(a, "--resume="); ok {
							ts, err := transcript.New(w.DataDir()).Open(t.Context(), id)
							if err != nil {
								return 0, err
							}
							defer ts.Close()
							if err := k.show(ts); err != nil {
								return 0, err
							}
							copies = append(copies, ts.Path())
						}
					}
					f, err := os.OpenFile(log, os.O_WRONLY|os.O_APPEND, 0)
					if err != nil {
						return 0, err
					}
					defer f.Close()
					_, err = fmt.Fprintf(f, "ANSWER-%d\ngnosh: %s%s\n", len(copies), time.Now().UTC().Format(time.RFC3339), runDone)
					return 4747, err
				}
			}
			s := sitWith(t, w, shown)
			s.see("Type a prompt and Enter.")
			w.Model.Add(apptest.Reply{Text: "Hi."}, apptest.Reply{Text: "The subtask is back."})
			s.typeLine("say hi")
			s.see("-- done in ")
			s.typeLine("/subtask look it up")
			s.see("The subtask is back.")
			if sent := lastSent(w); !strings.Contains(sent, "ANSWER-1") {
				t.Fatalf("the person's own model was sent:\n%s", sent)
			}

			s.typeLine("/model cloud/test-model")
			s.see(k.held)
			s.see("2. Yes: send it")
			s.answer("2")
			s.see("The model is cloud/test-model")
			w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "r1", Name: "Read", Args: `{"file_path": "` + copies[0] + `"}`}}}, apptest.Reply{Text: "I may not."})
			s.typeLine("read what it did")
			s.see("I may not.")
			if sent := lastSent(w); strings.Contains(sent, k.words) || !strings.Contains(sent, "while a model is hosted refuses this") {
				t.Errorf("of the copy's file, the hosted model was sent:\n%s", sent)
			}
			kept := func(n, refused int) {
				t.Helper()
				s.see("answered is not put in front of the model")
				log, answer := strings.TrimSuffix(copies[n-1], ".jsonl")+".background.log", fmt.Sprint("ANSWER-", n)
				if b, err := os.ReadFile(log); err != nil || !strings.Contains(string(b), answer) {
					t.Fatalf("%s does not hold %s (%v)", log, answer, err)
				}
				w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "r2", Name: "Read", Args: `{"file_path": "` + log + `"}`}}}, apptest.Reply{Text: "I know of none."})
				s.typeLine("what did it answer?")
				s.see("I know of none.")
				if sent := lastSent(w); strings.Contains(sent, answer) || strings.Count(sent, "while a model is hosted refuses this") != refused {
					t.Errorf("of %s, the hosted model was sent:\n%s", answer, sent)
				}
				s.typeLine("/exit")
				s.exit()
			}
			s.typeLine("/subtask look again")
			kept(2, 2)

			// Nor is that of a session that was itself shown nothing before.
			s = sitWith(t, w, shown, "-m", "cloud/test-model")
			s.see("Type a prompt and Enter.")
			w.Model.Add(apptest.Reply{Text: "Hi."})
			s.typeLine("say hi")
			s.see("-- done in ")
			s.typeLine("/subtask look there")
			kept(3, 1)
			if k.name != "told" {
				return
			}
			w.Settings(`{"options": {"inboxToHostedModels": true}}`)
			s = sitWith(t, w, shown, "-m", "cloud/test-model")
			s.see("Type a prompt and Enter.")
			w.Model.Add(apptest.Reply{Text: "Hi."}, apptest.Reply{Text: "The subtask may tell."})
			s.typeLine("say hi")
			s.see("-- done in ")
			s.typeLine("/subtask look once more")
			s.see("The subtask may tell.")
			if sent := lastSent(w); !strings.Contains(sent, "ANSWER-4") {
				t.Errorf("with inboxToHostedModels, the hosted model was sent:\n%s", sent)
			}
		})
	}
}

// A sub-agent on a hosted model is given a task by a conversation that was
// shown another project only on the person's yes: refused where nobody is
// asked, once a session where they are, and that yes is not one for the
// conversation.
func TestAHostedSubAgentIsGivenATaskOnlyOnTheYes(t *testing.T) {
	w := farWorld(t)
	task := func(id string) apptest.Reply {
		return apptest.Reply{Calls: []apptest.Call{{ID: id, Name: "Agent", Args: `{"description": "count", "prompt": "Count the cups.", "model": "cloud/test-model"}`}}}
	}
	look := apptest.Reply{Calls: []apptest.Call{findCall("c1", true)}}
	w.Model.Add(look, task("c2"), apptest.Reply{Text: "Not without you."})
	runFind(t, w, "-p", "look it up, then count").wantCode(t, 0)
	if sent := lastSent(w); !strings.Contains(sent, "it is given a task only with their yes: nobody is here to ask") || strings.Contains(sent, "Count the cups.\n") {
		t.Errorf("the model was told:\n%s", sent)
	}

	s := sitWith(t, w, withFind)
	s.see("Type a prompt and Enter.")
	w.Model.Add(look, task("c2"), apptest.Reply{Text: "You said no."})
	s.typeLine("look it up, then count")
	s.see("Give a sub-agent on a hosted model its task?")
	s.see("2. Yes: start it, and others like it in this session")
	s.answer("1")
	s.see("You said no.")
	w.Model.Add(task("c3"), apptest.Reply{Text: "Four."}, apptest.Reply{Text: "There are four."})
	s.typeLine("do it")
	s.see("2. Yes: start it")
	s.answer("2")
	s.see("There are four.")
	w.Model.Add(task("c4"), apptest.Reply{Text: "Five."}, apptest.Reply{Text: "Now there are five."})
	s.typeLine("again")
	s.see("Now there are five.")
	if n := strings.Count(s.out.String(), "Give a sub-agent on a hosted model its task?"); n != 2 {
		t.Errorf("asked %d times, want 2", n)
	}
	for _, q := range w.Model.Requests() {
		if b := string(q.Body); strings.Contains(b, "Count the cups.") && !strings.Contains(b, "look it up, then count") && strings.Contains(b, farWords) {
			t.Errorf("a hosted sub-agent was sent what was found:\n%s", b)
		}
	}
	s.typeLine("/model cloud/test-model")
	s.see("Send this conversation to a hosted model?")
	s.see("1. No, keep local/test-model")
	s.answer("1")
	s.see("the model was not changed")
	s.typeLine("/exit")
	s.exit()
}

// A yes to sending the messages of the person's machines is none for what is
// found in their other projects after it.
func TestAYesIsForWhatItNamed(t *testing.T) {
	w := farWorld(t)
	options, err := os.ReadFile(w.SettingsFile())
	if err != nil {
		t.Fatal(err)
	}
	id := toldSession(t, w)
	if err := os.WriteFile(w.SettingsFile(), options, 0o600); err != nil {
		t.Fatal(err)
	}
	s := sitWith(t, w, withFind, "-r", id)
	s.see("Type a prompt and Enter.")
	s.typeLine("/model cloud/test-model")
	s.see("Send this conversation to a hosted model?")
	s.see("2. Yes: send it")
	if strings.Contains(s.out.String(), "found in your other projects") {
		t.Errorf("the first question names other projects:\n%s", s.out.String())
	}
	s.answer("2")
	s.see("The model is cloud/test-model")
	s.typeLine("/model local/test-model")
	s.see("The model is local/test-model")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{findCall("c1", true)}}, apptest.Reply{Text: "Found."})
	s.typeLine("look it up")
	s.see("Found.")
	s.typeLine("/model cloud/test-model")
	s.see("Send this conversation to a hosted model?")
	s.see("what gnosh found in your other projects' memory")
	s.see("2. Yes: send it")
	s.answer("2")
	s.see("The model is cloud/test-model")
	s.typeLine("/exit")
	s.exit()
}

// The look a model takes at how the work goes is shown the first words of
// each result, but none of a marked one.
func TestThePaceCheckQuotesNoMarkedResult(t *testing.T) {
	ev := &agent.ToolEndEvent{Name: "Find", Result: core.ToolResult{Content: []core.Block{core.Text(farWords)}}}
	if got := paceOutcome(ev); got != "ok: "+farWords {
		t.Errorf("an ordinary result: %q", got)
	}
	ev.Result.Meta = map[string]any{core.MetaPrivate: true}
	if got := paceOutcome(ev); got != "ok" {
		t.Errorf("a marked one: %q", got)
	}
}
