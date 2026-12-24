package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/tools/shelltool"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

const noteWords = "the kettle is filled to the line"

// notesWorld is a world with a model of the person's own, a hosted one
// (cloud/test-model), and a folder of notes that mem's search reads. It
// gives the folder's one note.
func notesWorld(t *testing.T, more ...string) (w *apptest.World, note string) {
	t.Helper()
	w = apptest.NewWorld(t)
	note = filepath.Join(w.Home, "notes", "tea.md")
	w.Write(note, noteWords+"\n")
	reads, err := json.Marshal(append([]string{filepath.Dir(note)}, more...))
	if err != nil {
		t.Fatal(err)
	}
	cloud := strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1)
	w.Settings(`{"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + cloud + `"}}, "options": {"memReads": ` + string(reads) + `}}`)
	return w, note
}

func readCall(id, path string) apptest.Call {
	return apptest.Call{ID: id, Name: "Read", Args: `{"file_path": "` + path + `"}`}
}

func bashCall(id, command string) apptest.Call {
	args, _ := json.Marshal(map[string]string{"command": command, "description": "look"})
	return apptest.Call{ID: id, Name: "Bash", Args: string(args)}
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

// answer types a line for the question on the screen, once it may be one.
func (s *seat) answer(line string) {
	s.t.Helper()
	time.Sleep(answerWait + 100*time.Millisecond)
	s.typeLine(line)
}

// A model of the person's own reads the notes mem's search reads without a
// question, by Read and by a command, and what it read is withheld from
// every request to a hosted model the conversation goes to on the person's
// yes. There a note is no longer read without a question; back on their own
// model the conversation holds what it held.
func TestNotesReadAreWithheldFromAHostedModel(t *testing.T) {
	w, note := notesWorld(t)
	w.Write("plain.txt", "PLAIN-WORDS\n")
	s := sit(t, w)
	s.see("Type a prompt and Enter.")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{
		readCall("c1", note), bashCall("c2", "cat "+note), readCall("c3", filepath.Join(w.Dir, "plain.txt")),
	}}, apptest.Reply{Text: "I read it all."})
	s.typeLine("read them")
	s.see("I read it all.")
	if sent := lastSent(w); strings.Count(sent, noteWords) != 2 || !strings.Contains(sent, "PLAIN-WORDS") {
		t.Fatalf("the person's own model was sent:\n%s", sent)
	}

	s.typeLine("/model cloud/test-model")
	s.see("Send this conversation to a hosted model?")
	s.see("what gnosh found in your notes")
	s.see("1. No, keep local/test-model")
	s.answer("1")
	s.see("the model was not changed: it is still local/test-model")
	s.typeLine("/model cloud/test-model")
	s.see("2. Yes: send it")
	s.answer("2")
	s.see("The model is cloud/test-model")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{readCall("c4", note)}}, apptest.Reply{Text: "I may not."})
	s.typeLine("go on")
	s.see("Allow Read?")
	if sent := lastSent(w); strings.Contains(sent, noteWords) || strings.Count(sent, prompt.PrivateWithheld) != 2 || !strings.Contains(sent, "PLAIN-WORDS") {
		t.Errorf("the hosted model was sent:\n%s", sent)
	}
	s.answer("4 leave it")
	s.see("I may not.")

	s.typeLine("/model local/test-model")
	s.see("The model is local/test-model")
	w.Model.Add(apptest.Reply{Text: "Here again."})
	s.typeLine("and now?")
	s.see("Here again.")
	if sent := lastSent(w); strings.Count(sent, noteWords) != 2 {
		t.Errorf("back on the person's own model it was sent:\n%s", sent)
	}
	s.typeLine("/exit")
	s.exit()
}

// The marks are the session's file's: resumed or forked, and with the option
// taken away, a conversation that was shown notes is not sent to a hosted
// model where nobody is asked. With "hosted" in the option, it is, whole.
func TestAConversationThatWasShownNotesKeepsItsMarks(t *testing.T) {
	w, note := notesWorld(t)
	const id = "11111111-2222-4333-8444-666666666666"
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{readCall("c1", note)}}, apptest.Reply{Text: "Read."})
	run(t, w, "-p", "--session-id", id, "read it").wantCode(t, 0)
	refused := func(when string) {
		t.Helper()
		before := len(w.Model.Requests())
		for _, args := range [][]string{
			{"-p", "-r", id, "-m", "cloud/test-model", "go on"},
			{"-p", "-r", id, "--fork-session", "-m", "cloud/test-model", "go on"},
			{"-p", "-r", id, "--fallback-model", "cloud/test-model", "go on"},
		} {
			r := run(t, w, args...)
			if r.code == 0 || !strings.Contains(r.out+r.err, `add "hosted" to the option memReads`) {
				t.Errorf("%s, %v: exit %d\n%s%s", when, args, r.code, r.out, r.err)
			}
		}
		if n := len(w.Model.Requests()) - before; n != 0 {
			t.Fatalf("%s: %d requests reached the model server", when, n)
		}
	}
	refused("with the option")
	reads := func(list string) {
		t.Helper()
		b, err := os.ReadFile(w.SettingsFile())
		if err != nil {
			t.Fatal(err)
		}
		var all map[string]any
		if err := json.Unmarshal(b, &all); err != nil {
			t.Fatal(err)
		}
		all["options"] = map[string]any{"memReads": json.RawMessage(list)}
		if b, err = json.Marshal(all); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(w.SettingsFile(), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reads(`[]`)
	refused("with the option taken away")
	reads(`["hosted"]`)
	w.Model.Add(apptest.Reply{Text: "Going on."})
	run(t, w, "-p", "-r", id, "-m", "cloud/test-model", "go on").wantCode(t, 0)
	if sent := lastSent(w); !strings.Contains(sent, noteWords) {
		t.Errorf("with hosted in the option, the hosted model was sent:\n%s", sent)
	}
}

// What a command read of the notes and was too long to show is in a file the
// model may read without a question, as any command's: what is read there is
// withheld from a hosted model too, whoever reads it.
func TestTheRestOfALongNoteIsWithheldToo(t *testing.T) {
	w, note := notesWorld(t)
	line := noteWords + strings.Repeat(" and on", 20) + "\n"
	w.Write(note, strings.Repeat(line, 2000))
	s := sit(t, w)
	s.see("Type a prompt and Enter.")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{bashCall("c1", "cat "+note)}}, apptest.Reply{Text: "It is long."})
	s.typeLine("read it")
	s.see("It is long.")
	files, err := filepath.Glob(filepath.Join(w.DataDir(), "projects", "*", "*", "tool-results", "*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("the command's output is in no file (%v)", err)
	}
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{readCall("c2", files[0])}}, apptest.Reply{Text: "I read on."})
	s.typeLine("read the rest")
	s.see("I read on.")
	if sent := lastSent(w); strings.Count(sent, noteWords) < 4 {
		t.Fatalf("the person's own model did not read the file:\n%s", clip(sent))
	}
	s.typeLine("/model cloud/test-model")
	s.see("2. Yes: send it")
	s.answer("2")
	s.see("The model is cloud/test-model")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{readCall("c3", files[0])}}, apptest.Reply{Text: "I see none of it."})
	s.typeLine("read it yourself")
	s.see("I see none of it.")
	if sent := lastSent(w); strings.Contains(sent, noteWords) || strings.Count(sent, prompt.PrivateWithheld) != 2 || !strings.Contains(sent, "This reads "+files[0]) {
		t.Errorf("the hosted model was sent:\n%s", clip(sent))
	}
	s.typeLine("/exit")
	s.exit()
}

// However a call reads the rest, the person's own model is shown it, a hosted
// one is refused it, and none of it comes in where nothing would mark it.
func TestNoWayToTheRestLeadsToAHostedModel(t *testing.T) {
	w, note := notesWorld(t)
	w.Settings(`{"permissions": {"allow": ["Bash(awk:*)"]}}`)
	w.Write(note, strings.Repeat(noteWords+strings.Repeat(" and on", 20)+"\n", 2000))
	s := sit(t, w)
	s.see("Type a prompt and Enter.")
	// (A command that ends in the background starts a turn of its own, so the
	// replies are made as they are asked for.)
	var mu sync.Mutex
	var calls []apptest.Call
	var last string
	w.Model.Respond(func(_ int, r apptest.Request) *apptest.Reply {
		mu.Lock()
		defer mu.Unlock()
		if now := calls; now != nil && r.JSON["tools"] != nil {
			calls = nil
			return &apptest.Reply{Calls: now}
		}
		return &apptest.Reply{Text: last}
	})
	// results is what the calls of a turn gave, by their ids.
	results := func(end string, turn ...apptest.Call) map[string]string {
		t.Helper()
		mu.Lock()
		calls, last = turn, end
		mu.Unlock()
		s.typeLine("next")
		s.see(end)
		// (On the wire a call has an id of gnosh's own, so they are matched by
		// their order.)
		got, names := map[string]string{}, map[string]string{}
		for _, r := range w.Model.Requests() {
			for _, m := range r.Messages() {
				if made, _ := m["tool_calls"].([]any); len(made) == len(turn) {
					got, names = map[string]string{}, map[string]string{}
					for i, c := range made {
						id, _ := c.(map[string]any)["id"].(string)
						names[id] = turn[i].ID
					}
				}
				if id, _ := m["tool_call_id"].(string); names[id] != "" {
					got[names[id]] = apptest.Text(m)
				}
			}
		}
		if len(got) != len(turn) {
			t.Fatalf("%d of %d calls have a result", len(got), len(turn))
		}
		return got
	}
	outputs := func() (files []string) {
		b, err := os.ReadFile(w.Sessions()[0])
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`"persistedOutputPath":"([^"]+)"`).FindAllSubmatch(b, -1) {
			files = append(files, string(m[1]))
		}
		return files
	}
	results("It is long.", bashCall("a", "cat "+note))
	file := outputs()[0]
	dir := filepath.Dir(file)
	ways := func(id string) []apptest.Call {
		return []apptest.Call{
			readCall(id+"-read", file),
			bashCall(id+"-tail", "tail -n 2 "+file),
			bashCall(id+"-grep", "grep -rh kettle "+filepath.Dir(dir)+" | tail -n 2"),
			bashCall(id+"-cd", "cd "+dir+" && grep -rh kettle . | tail -n 2"),
			bashCall(id+"-awk", "awk 'END {print}' "+file),
			{ID: id + "-Grep", Name: "Grep", Args: `{"pattern": "kettle", "output_mode": "content", "head_limit": 2, "path": "` + filepath.Dir(dir) + `"}`},
			{ID: id + "-behind", Name: "Bash", Args: `{"command": "tail -n 2 ` + file + `", "description": "look", "run_in_background": true}`},
			{ID: id + "-watch", Name: "Monitor", Args: `{"command": "tail -n 2 ` + file + `", "description": "look"}`},
		}
	}
	const closed = "the rest of a result that is held back from hosted models"
	got := results("I read it all.", ways("own")...)
	for id, text := range got {
		if id == "own-behind" {
			continue
		}
		if want := id != "own-watch"; strings.Contains(text, noteWords) != want || strings.Contains(text, closed) == want {
			t.Errorf("%s gave the person's own model:\n%s", id, clip(text))
		}
	}
	behind := outputs()
	if got = results("I read what it printed.", readCall("own-printed", behind[len(behind)-1])); !strings.Contains(got["own-printed"], noteWords) {
		t.Errorf("the command in the background printed:\n%s", clip(got["own-printed"]))
	}

	s.typeLine("/model cloud/test-model")
	s.see("2. Yes: send it")
	s.answer("2")
	s.see("The model is cloud/test-model")
	before := len(w.Model.Requests())
	got = results("I see none of it.", append(ways("hosted"), readCall("hosted-printed", behind[len(behind)-1]))...)
	for id, text := range got {
		if !strings.Contains(text, closed) {
			t.Errorf("%s gave the hosted model:\n%s", id, clip(text))
		}
	}
	for _, r := range w.Model.Requests()[before:] {
		if strings.Contains(string(r.Body), noteWords) {
			t.Fatalf("the hosted model was sent the note:\n%s", clip(string(r.Body)))
		}
	}
	s.typeLine("/exit")
	s.exit()
}

// What gnosh gives back after a summary of the files the model worked on
// stands in the conversation with no mark: a note is named there, to be read
// again.
func TestASummaryGivesNoNoteBack(t *testing.T) {
	for _, hostedFirst := range []bool{false, true} {
		w, note := notesWorld(t)
		plain := w.Write("plain.txt", "PLAIN-WORDS\n")
		s := sit(t, w)
		s.see("Type a prompt and Enter.")
		w.Model.Add(apptest.Reply{Calls: []apptest.Call{readCall("c1", note), readCall("c2", plain)}}, apptest.Reply{Text: "I read them."})
		s.typeLine("read them")
		s.see("I read them.")
		steps := []func(){func() {
			w.Model.Add(apptest.Reply{Text: "SUMMARY: two files were read."})
			s.typeLine("/compact")
			s.see("The conversation was summarized")
		}, func() {
			s.typeLine("/model cloud/test-model")
			s.see("2. Yes: send it")
			s.answer("2")
			s.see("The model is cloud/test-model")
		}}
		if hostedFirst {
			slices.Reverse(steps)
		}
		for _, step := range steps {
			step()
		}
		w.Model.Add(apptest.Reply{Text: "Going on."})
		s.typeLine("go on")
		s.see("Going on.")
		if sent := lastSent(w); strings.Contains(sent, noteWords) || !strings.Contains(sent, note) || !strings.Contains(sent, "PLAIN-WORDS") {
			t.Errorf("hosted first %v: the hosted model was sent:\n%s", hostedFirst, sent)
		}
		s.typeLine("/exit")
		s.exit()
	}
}

// restOf and readsRest: a command that went on in the background is asked for
// by its id, and a sub-agent's output file is known to the session by the
// meta entry kept for it.
func TestWhatReadsTheRestOfAMarkedResult(t *testing.T) {
	ts, err := transcript.New(t.TempDir()).Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ts.Close() })
	l := &live{ts: ts, log: newSessionLog(ts, nil)}
	store := func(id string, meta map[string]any) {
		t.Helper()
		err := l.log.Append(t.Context(), agent.Entry{Kind: agent.EntryResult, ToolUseID: id, ToolName: "Bash", Result: core.ToolResult{Content: []core.Block{core.Text("x")}, Meta: meta}})
		if err != nil {
			t.Fatal(err)
		}
	}
	asks := func(id string) bool {
		return l.readsRest("", "/", core.ToolCall{Name: shelltool.OutputName, Input: json.RawMessage(`{"task_id":"` + id + `"}`)}, core.Action{}) == id
	}
	store("c1", map[string]any{"backgroundTaskId": "b1"})
	if l.log.shownPrivate() || asks("b1") {
		t.Fatal("an ordinary command was taken for a private one")
	}
	store("c2", map[string]any{"backgroundTaskId": "b2", "persistedOutputPath": "/out/b2.txt", core.MetaPrivate: true})
	if !l.log.shownPrivate() || asks("b1") || !asks("b2") {
		t.Errorf("shown %v, b1 %v, b2 %v; want true, false, true", l.log.shownPrivate(), asks("b1"), asks("b2"))
	}
	l.subWasShown([]string{"/out/b3.txt", "b3"})
	l.subWasShown(nil)
	if !asks("b3") {
		t.Error("a sub-agent's command is not known")
	}
	if n := len(ts.Entries()); n != 5 {
		t.Errorf("%d entries, want 5: two results and what is kept of the sub-agent, once", n)
	}
	// Opened again, the file says the same.
	if again := newSessionLog(ts, nil); !again.shownPrivate() {
		t.Error("the marks are not read from the file")
	}
}

// A sub-agent on a hosted model is given a task by a conversation that was
// shown notes only on the person's yes: refused where nobody is asked, once a
// session where they are, and that yes is not one for the conversation.
func TestAHostedSubAgentIsGivenATaskOnlyOnTheYes(t *testing.T) {
	w, note := notesWorld(t)
	task := func(id string) apptest.Reply {
		return apptest.Reply{Calls: []apptest.Call{{ID: id, Name: "Agent", Args: `{"description": "count", "prompt": "Count the cups.", "model": "cloud/test-model"}`}}}
	}
	read := apptest.Reply{Calls: []apptest.Call{readCall("c1", note)}}
	w.Model.Add(read, task("c2"), apptest.Reply{Text: "Not without you."})
	r := run(t, w, "-p", "read it, then count")
	r.wantCode(t, 0)
	if sent := lastSent(w); !strings.Contains(sent, "it is given a task only with their yes: nobody is here to ask") || strings.Contains(sent, "Count the cups.\n") {
		t.Errorf("the model was told:\n%s", sent)
	}

	s := sit(t, w)
	s.see("Type a prompt and Enter.")
	w.Model.Add(read, task("c2"), apptest.Reply{Text: "You said no."})
	s.typeLine("read it, then count")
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
		if b := string(q.Body); strings.Contains(b, "Count the cups.") && !strings.Contains(b, "read it, then count") && strings.Contains(b, noteWords) {
			t.Errorf("a hosted sub-agent was sent the note:\n%s", b)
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

// A yes to sending the messages of the person's machines is none for the
// notes that come into the conversation after it.
func TestAYesIsForWhatItNamed(t *testing.T) {
	w, note := notesWorld(t)
	options, err := os.ReadFile(w.SettingsFile())
	if err != nil {
		t.Fatal(err)
	}
	id := toldSession(t, w)
	if err := os.WriteFile(w.SettingsFile(), options, 0o600); err != nil {
		t.Fatal(err)
	}
	s := sit(t, w, "-r", id)
	s.see("Type a prompt and Enter.")
	s.typeLine("/model cloud/test-model")
	s.see("Send this conversation to a hosted model?")
	s.see("2. Yes: send it")
	if strings.Contains(s.out.String(), "found in your notes") {
		t.Errorf("the first question names notes:\n%s", s.out.String())
	}
	s.answer("2")
	s.see("The model is cloud/test-model")
	s.typeLine("/model local/test-model")
	s.see("The model is local/test-model")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{readCall("c1", note)}}, apptest.Reply{Text: "Read."})
	s.typeLine("read it")
	s.see("Read.")
	s.typeLine("/model cloud/test-model")
	s.see("Send this conversation to a hosted model?")
	s.see("what gnosh found in your notes")
	s.see("2. Yes: send it")
	s.answer("2")
	s.see("The model is cloud/test-model")
	s.typeLine("/exit")
	s.exit()
}

// Only a call whose result comes back marked is let read the notes without a
// question: not a skill's command, whose output is part of a prompt, and not
// a command that changes something or runs in the background.
func TestNotesAreReadWithoutAQuestionByMarkedCallsAlone(t *testing.T) {
	w, note := notesWorld(t)
	w.Write(filepath.Join(w.ConfigDir(), "skills", "tea", "SKILL.md"), "---\ndescription: Tea.\n---\nThe note: !`cat "+note+"`\n")
	n := len(w.Model.Requests())
	if r := run(t, w, "-p", "/tea"); r.code == 0 || len(w.Model.Requests()) != n || !strings.Contains(r.out+r.err, "A skill's commands never ask") {
		t.Errorf("a skill's command read a note: exit %d, %d requests\n%s%s", r.code, len(w.Model.Requests())-n, r.out, r.err)
	}
	background, _ := json.Marshal(map[string]any{"command": "cat " + note, "description": "look", "run_in_background": true})
	for _, c := range []apptest.Call{
		{ID: "c1", Name: "Bash", Args: string(background)},
		bashCall("c1", "cp "+note+" copy.md"),
	} {
		w.Model.Add(apptest.Reply{Calls: []apptest.Call{c}}, apptest.Reply{Text: "Done."})
		run(t, w, "-p", "go").wantCode(t, 0)
		if sent := lastSent(w); !strings.Contains(sent, "it needs a person's approval") {
			t.Errorf("%s ran without a question:\n%s", c.Args, sent)
		}
	}
}

// The look a model takes at how the work goes is shown the first words of
// each result, but none of a marked one.
func TestThePaceCheckQuotesNoMarkedResult(t *testing.T) {
	ev := &agent.ToolEndEvent{Name: "Read", Result: core.ToolResult{Content: []core.Block{core.Text(noteWords)}}}
	if got := paceOutcome(ev); got != "ok: "+noteWords {
		t.Errorf("an ordinary result: %q", got)
	}
	ev.Result.Meta = map[string]any{core.MetaPrivate: true}
	if got := paceOutcome(ev); got != "ok" {
		t.Errorf("a marked one: %q", got)
	}
}

// A folder of notes is read where its links lead too.
func TestRealPaths(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if got := realPaths([]string{real, link, filepath.Join(dir, "gone")}); len(got) != 1 || got[0] != real {
		t.Errorf("realPaths = %q, want %q alone", got, real)
	}
}

// probeFeature runs a todo's check, cmd, as the session's agent is ready, and
// keeps why it was refused.
func probeFeature(cmd string, refused *string) Feature {
	return Feature{Name: "probe", Session: func(_ context.Context, s *Session) (*Contribution, error) {
		return &Contribution{Ready: func(*agent.Agent) { _, _, *refused, _ = s.RunProbe(context.Background(), cmd) }}, nil
	}}
}

// Nor is a todo's check, which gnosh runs by itself.
func TestATodosCheckReadsNoNote(t *testing.T) {
	w, note := notesWorld(t)
	w.Write("where.txt", w.Home+"/src\n")
	for _, c := range []struct{ cmd, want string }{
		{"cat " + w.Path("where.txt"), ""},
		{"cat " + note, "would ask before it runs"},
	} {
		refused := "it was not run"
		o := testOptions(w, "--trust-folder", "-p", "hello")
		o.Features = append(o.Features, probeFeature(c.cmd, &refused))
		w.Model.Add(apptest.Reply{Text: "Hello."})
		runWith(t, context.Background(), o).wantCode(t, 0)
		if (c.want == "") != (refused == "") || !strings.Contains(refused, c.want) {
			t.Errorf("%s: refused with %q, want %q", c.cmd, refused, c.want)
		}
	}
}

// Notes behind a link are read by the link's path without a question.
func TestNotesBehindALinkAreRead(t *testing.T) {
	w, note := notesWorld(t)
	disk := filepath.Join(w.Root, "disk")
	if err := os.Rename(filepath.Dir(note), disk); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(disk, filepath.Dir(note)); err != nil {
		t.Fatal(err)
	}
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{readCall("c1", note)}}, apptest.Reply{Text: "Read."})
	run(t, w, "-p", "read it").wantCode(t, 0)
	if sent := lastSent(w); !strings.Contains(sent, noteWords) {
		t.Errorf("the note was not read:\n%s", sent)
	}
}
