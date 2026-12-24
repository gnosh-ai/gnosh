package memjoin

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// oneMeaning is an embedding server to which every text means the same. Mem's
// vectors may still be written after a session's end, so the folders of the
// test's world go with the server, once nothing is written there.
func oneMeaning(t *testing.T, of *world) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		data := make([]map[string]any, len(in.Input))
		for i := range data {
			data[i] = map[string]any{"index": i, "embedding": []float32{1, 0.5}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "one", "data": data})
	}))
	t.Cleanup(func() {
		srv.Close()
		for range 200 {
			if os.RemoveAll(of.Root) == nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	return srv.URL + "/v1"
}

// What mem's search finds in the person's notes is shown to a model of
// their own machine, with a prompt and by mem.Find, and its file may be read
// without a question; a hosted model is shown none of it and reads no note,
// and a conversation that holds some goes to one only on the person's word.
func TestNotesAreShownToOnesOwnModelsAlone(t *testing.T) {
	const words = noteWords
	w := newWorld(t)
	notes := t.TempDir()
	note := filepath.Join(notes, "tea.md")
	if err := os.WriteFile(note, []byte(words+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cloud := strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1)
	embed := oneMeaning(t, w)
	settings := func(reads ...string) {
		list, _ := json.Marshal(append(reads, notes))
		w.Settings(`{"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + cloud + `"}}, "options": {"memEmbeddingsUrl": "` + embed + `", "memReads": ` + string(list) + `}}`)
	}
	settings()
	// ask runs a session whose model looks in mem and then reads the note,
	// and gives what the model was sent in it.
	ask := func(args ...string) (string, result) {
		w.script.mu.Lock()
		w.script.main = append(w.script.main,
			reply(memCall("c1", `print(mem.Find("kettle line"))`)),
			reply(call("c2", "Read", map[string]any{"file_path": note})),
			says("Done."))
		from := len(w.script.reqs)
		w.script.mu.Unlock()
		r := w.run(append(args, "-p", "what about the tea?")...)
		w.script.mu.Lock()
		defer w.script.mu.Unlock()
		var sent []string
		for _, q := range w.script.reqs[from:] {
			for _, m := range q.Messages() {
				sent = append(sent, apptest.Text(m))
			}
		}
		if len(w.script.reqs) != from+3 && r.code == 0 {
			t.Fatalf("%v: %d requests, want 3\n%s%s", args, len(w.script.reqs)-from, r.out, r.err)
		}
		return strings.Join(sent, "\n"), r
	}

	// With the first prompt, once the notes' vectors are made; by Find and
	// Read, always.
	var sent string
	for range 40 {
		var r result
		if sent, r = ask(); r.code != 0 {
			t.Fatalf("exit %d\n%s%s", r.code, r.out, r.err)
		}
		if strings.Contains(sent, "<mem>\n"+gnovm.FarHead) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	has(t, "what the person's own model was sent", sent, "<mem>\n"+gnovm.FarHead,
		"also searches, and never changes, the user's notes", "- note "+note)
	last := w.script.reqs[len(w.script.reqs)-1].Messages()
	var results []string
	for _, m := range last {
		if m["role"] == "tool" {
			results = append(results, apptest.Text(m))
		}
	}
	if len(results) != 2 {
		t.Fatalf("%d results, want Find's and Read's: %q", len(results), results)
	}
	has(t, "mem.Find", results[0], gnovm.FarHead, words)
	has(t, "Read of the note", results[1], words)

	// A hosted model is told of nothing.
	hosted, r := ask("-m", "cloud/test-model")
	r.wantCode(t, 0)
	hasNot(t, "what a hosted model was sent", hosted, gnovm.FarHead, words, "the user's notes")

	// The conversation that holds some does not go to one.
	sessions := w.Sessions()
	id := strings.TrimSuffix(filepath.Base(sessions[0]), ".jsonl")
	before := len(w.Model.Requests())
	r = w.run("-p", "-r", id, "-m", "cloud/test-model", "go on")
	if r.code == 0 || len(w.Model.Requests()) != before {
		t.Fatalf("exit %d, %d requests", r.code, len(w.Model.Requests())-before)
	}
	has(t, "the refusal", r.out+r.err, "was told what gnosh found in your notes", `add "hosted" to the option memReads`)

	// Unless the option says so.
	settings("hosted")
	hosted, r = ask("-m", "cloud/test-model")
	r.wantCode(t, 0)
	has(t, "what a hosted model was sent", hosted, gnovm.FarHead, words)
}

const noteWords = "the kettle is filled to the line and no further"

// notes is a world with a model of the person's own, a hosted one
// (cloud/other-model), an embedding server and a folder with one note.
type notes struct {
	*world
	dir, note, embed string
}

func newNotes(t *testing.T) *notes {
	t.Helper()
	w := newWorld(t)
	w.Model.SetModels("test-model", "other-model")
	n := &notes{world: w, dir: filepath.Join(w.Home, "notes"), embed: oneMeaning(t, w)}
	n.note = filepath.Join(n.dir, "tea.md")
	w.Write(n.note, noteWords+"\n")
	w.Settings(`{"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1) + `"}}}`)
	return n
}

// reads sets the option memReads, and the embedding server if there is one.
func (n *notes) reads(names ...string) {
	options := map[string]any{"memReads": names}
	if n.embed != "" {
		options["memEmbeddingsUrl"] = n.embed
	}
	set, _ := json.Marshal(map[string]any{"options": options})
	n.Settings(string(set))
}

// hostedGot fails the test when a request to the hosted model held words, and
// gives how many it was sent.
func (n *notes) hostedGot(t *testing.T, words string) (sent int) {
	t.Helper()
	for _, r := range n.Model.Requests() {
		if r.JSON["model"] != "other-model" {
			continue
		}
		sent++
		if strings.Contains(string(r.Body), words) {
			t.Errorf("the hosted model was sent %q:\n%s", words, r.Body)
		}
	}
	return sent
}

// finder is a sub-agent that looks in mem, reads the note and says what it was
// shown, and a session's model that starts it, and has it go on when told "the
// cups".
func (n *notes) finder(model string) {
	n.Write(filepath.Join(n.ConfigDir(), "agents", "finder.md"),
		"---\nname: finder\ndescription: Looks things up in mem.\ntools: gnovm_run, Read\n"+model+"---\n\nYou are the finder.\n")
	id := regexp.MustCompile(`\[agent id: ([0-9a-f-]+)\]`)
	n.Model.Respond(func(i int, r apptest.Request) *apptest.Reply {
		body := string(r.Body)
		if tools, _ := r.JSON["tools"].([]any); len(tools) == 0 {
			return n.script.respond(i, r)
		}
		back := strings.Contains(body, `"role":"tool"`)
		var rep apptest.Reply
		switch found := id.FindStringSubmatch(body); {
		case strings.Contains(body, "You are the finder.") && strings.Contains(body, "now the cups"):
			rep = says("There are four cups.")
		case strings.Contains(body, "You are the finder.") && !back:
			rep = reply(memCall("s1", `print(mem.Find("kettle line"))`), call("s2", "Read", map[string]any{"file_path": n.note}))
		case strings.Contains(body, "You are the finder."):
			rep = says("It was shown to me: " + fmt.Sprint(strings.Contains(body, noteWords)))
		case strings.Contains(body, "You are the asker.") && back:
			rep = says("The finder says: " + fmt.Sprint(strings.Contains(body, "It was shown to me: true")))
		case strings.Contains(body, "ask the asker") && back:
			rep = says("The asker is back.")
		case strings.Contains(body, "ask the asker"):
			rep = reply(call("m0", "Agent", map[string]any{"description": "have it looked up", "prompt": "Ask the finder what mem says of the kettle.", "subagent_type": "asker"}))
		case strings.Contains(body, "There are four cups."):
			rep = says("Four cups it is.")
		case strings.Contains(body, "and the cups?") && !strings.Contains(body, `"m2"`):
			rep = reply(apptest.Call{ID: "m2", Name: "SendMessage", Args: fmt.Sprintf(`{"to":%q,"message":"now the cups","summary":"count the cups"}`, found[1])})
		case strings.Contains(body, "and the cups?"):
			rep = says("Waiting for the finder.")
		case back:
			rep = says("The finder is back.")
		default:
			rep = reply(call("m1", "Agent", map[string]any{"description": "look it up", "prompt": "What does mem say of the kettle?", "subagent_type": "finder"}))
		}
		return &rep
	})
}

// A sub-agent is shown the notes by the models that read what it says: not
// one of a hosted session, though its own model is the person's.
func TestAHostedSessionsSubAgentIsShownNoNotes(t *testing.T) {
	n := newNotes(t)
	n.reads(n.dir)
	n.finder("model: local/test-model\n")
	n.run("-m", "cloud/other-model", "-p", "what about the tea?").wantCode(t, 0)
	if sent := n.hostedGot(t, noteWords); sent < 2 {
		t.Fatalf("the hosted model was sent %d requests, want 2 or more", sent)
	}
	n.hostedGot(t, "It was shown to me: true")
}

// Nor is one whose own model is hosted, in a session on the person's, or one
// that works for it: the hosted model reads what that says.
func TestAHostedSubAgentAndItsOwnAreShownNoNotes(t *testing.T) {
	n := newNotes(t)
	n.embed = "" // (what a prompt brings would have the hosted one's task asked about)
	n.reads(n.dir)
	n.finder("model: cloud/other-model\n")
	n.run("-p", "what about the tea?").wantCode(t, 0)
	if sent := n.hostedGot(t, noteWords); sent != 2 {
		t.Fatalf("the hosted finder was sent %d requests, want 2", sent)
	}

	n = newNotes(t)
	n.embed = ""
	n.reads(n.dir)
	n.finder("model: local/test-model\n")
	n.Write(filepath.Join(n.ConfigDir(), "agents", "asker.md"),
		"---\nname: asker\ndescription: Has things looked up.\ntools: Agent\nmodel: cloud/other-model\n---\n\nYou are the asker.\n")
	n.run("-p", "ask the asker about the tea").wantCode(t, 0)
	if sent := n.hostedGot(t, noteWords); sent != 2 {
		t.Fatalf("the hosted asker was sent %d requests, want 2", sent)
	}
	n.hostedGot(t, "It was shown to me: true")
}

// What a prompt brought of the notes is withheld from a hosted model that the
// conversation goes on with.
func TestWhatAPromptBroughtIsWithheld(t *testing.T) {
	n := newNotes(t)
	n.reads(n.dir)
	id := ""
	for i := 0; id == "" && i < 40; i++ { // (until the notes' vectors are made)
		n.script.add(says("It is about tea."))
		n.run("-p", "what about the tea?").wantCode(t, 0)
		for _, path := range n.Sessions() {
			if b, _ := os.ReadFile(path); strings.Contains(string(b), noteWords) {
				id = strings.TrimSuffix(filepath.Base(path), ".jsonl")
			}
		}
	}
	if id == "" {
		t.Fatal("no prompt brought the note")
	}
	s := n.sit("-r", id, "-m", "cloud/other-model")
	s.see("what gnosh found in your notes")
	s.see("2. Yes: send it")
	time.Sleep(500 * time.Millisecond) // (a line typed with the question is not its answer)
	s.typeLine("2")
	n.script.add(says("So it is."))
	s.typeLine("go on")
	s.see("So it is.")
	s.typeLine("/exit")
	s.exit()
	if sent := n.hostedGot(t, noteWords); sent == 0 {
		t.Fatal("the hosted model was sent nothing")
	}
	reqs := n.script.requests()
	has(t, "what the hosted model was sent", string(reqs[len(reqs)-1].Body), "It is about tea.", prompt.PrivateWithheld)
}

// A sub-agent that was shown notes on the person's own model marks the
// session: /model to a hosted one asks, and the sub-agent, taken up again
// there, is sent them no more.
func TestASubAgentShownNotesGoesOnWithoutThem(t *testing.T) {
	n := newNotes(t)
	n.reads(n.dir)
	n.finder("")
	s := n.sit()
	s.see("Type a prompt and Enter.")
	s.typeLine("what about the tea?")
	s.see("The finder is back.")
	s.typeLine("/model cloud/other-model")
	s.see("what gnosh found in your notes")
	s.see("2. Yes: send it")
	time.Sleep(500 * time.Millisecond) // (a line typed with the question is not its answer)
	s.typeLine("2")
	s.see("The model is cloud/other-model")
	s.typeLine("and the cups?")
	s.see("Four cups it is.")
	s.typeLine("/exit")
	s.exit()
	if sent := n.hostedGot(t, noteWords); sent < 2 {
		t.Fatalf("the hosted model was sent %d requests, want 2 or more", sent)
	}
	withheld := 0
	for _, r := range n.Model.Requests() {
		if r.JSON["model"] == "other-model" && strings.Contains(string(r.Body), prompt.PrivateWithheld) {
			withheld++
		}
	}
	if withheld == 0 {
		t.Error("nothing was withheld from the sub-agent's request")
	}
}

// What mem.Find shows as /model switches to a hosted model is withheld from
// the requests that follow.
func TestNotesFoundWhileTheModelSwitchesAreWithheld(t *testing.T) {
	n := newNotes(t)
	asked, switched := make(chan struct{}), make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var in struct {
			Input []string `json:"input"`
		}
		_ = json.Unmarshal(body, &in)
		if strings.Contains(string(body), "Query:kettle line") {
			once.Do(func() { close(asked) })
			select {
			case <-switched:
			case <-time.After(450 * time.Millisecond): // (an embedding is waited for half a second)
			}
		}
		data := make([]map[string]any, len(in.Input))
		for i := range data {
			data[i] = map[string]any{"index": i, "embedding": []float32{1, 0.5}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "one", "data": data})
	}))
	t.Cleanup(srv.Close)
	n.embed = srv.URL + "/v1"
	n.reads(n.dir)
	n.script.add(reply(memCall("c1", `print(mem.Find("kettle line"))`)), says("It is filled to the line."))
	s := n.sit()
	s.see("Type a prompt and Enter.")
	s.typeLine("hello there, what about it?")
	<-asked
	s.typeLine("/model cloud/other-model")
	s.see("The model is cloud/other-model")
	close(switched)
	s.see("It is filled to the line.")
	s.typeLine("/exit")
	s.exit()
	if sent := n.hostedGot(t, noteWords); sent == 0 {
		t.Fatal("the hosted model was sent nothing")
	}
}

// The paragraphs of the notes are sent to an embedding server on the
// person's own machine or network, named in their own settings, alone, or to
// any the option's "hosted" lets have them.
func TestWhoseEmbeddingServerIsSentTheNotes(t *testing.T) {
	at := func(url string, layer config.Layer, reads ...string) *config.Config {
		cfg := &config.Config{}
		cfg.Options.MemEmbeddingsURL.V = url
		cfg.Options.MemEmbeddingsURL.Origin.Layer = layer
		for _, r := range reads {
			cfg.Options.MemReads = append(cfg.Options.MemReads, config.ListItem{V: r})
		}
		return cfg
	}
	user, project := config.LayerUser, config.LayerProject
	for _, c := range []struct {
		cfg  *config.Config
		want bool
	}{
		{at("http://127.0.0.1:8081/v1", user, "/notes"), true},
		{at("http://192.168.1.9:8081/v1", user, "/notes"), true},
		{at("https://embed.example.com/v1", user, "/notes"), false},
		{at("https://embed.example.com/v1", user, "/notes", "hosted"), true},
		{at("http://127.0.0.1:8081/v1", project, "/notes"), false},
		{at("https://embed.example.com/v1", project, "/notes", "hosted"), false},
		{nil, false},
	} {
		if got := embedReads(c.cfg); got != c.want {
			t.Errorf("embedReads of %+v = %v, want %v", c.cfg, got, c.want)
		}
	}
}

// The side questions gnosh asks a model about the conversation hold nothing
// marked while a model of the session is hosted.
func TestSideQuestionsHoldNothingMarked(t *testing.T) {
	ts, err := transcript.New(t.TempDir()).Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ts.Close() })
	result := func(id, text string, meta map[string]any) transcript.Entry {
		e := transcript.UserEntry(core.Message{Blocks: []core.Block{core.ToolResultBlock(id, core.TextResult(text))}}, transcript.SourceToolResults)
		raw, _ := json.Marshal(map[string]any{"kind": "result", "tool": "Read", "meta": meta})
		e.Extra = map[string]json.RawMessage{loopKey: raw}
		return e
	}
	calls := transcript.AssistantEntry(core.Message{Role: core.RoleAssistant, Blocks: []core.Block{
		{Type: core.BlockToolUse, ID: "c1", Name: "Read", Input: json.RawMessage(`{}`)},
		{Type: core.BlockToolUse, ID: "c2", Name: "Read", Input: json.RawMessage(`{}`)},
	}}, core.StopToolUse)
	if _, err := ts.AppendAll(calls, result("c1", noteWords, map[string]any{core.MetaPrivate: true}), result("c2", "PLAIN-WORDS", nil)); err != nil {
		t.Fatal(err)
	}
	hosted := ""
	j := &join{ts: ts, id: ts.ID(), s: &app.Session{Config: &config.Config{}, Hosted: func() string { return hosted }}}
	text := func() string { return shownTo(j.events()) }
	if got := text(); !strings.Contains(got, noteWords) || !strings.Contains(got, "PLAIN-WORDS") {
		t.Errorf("for the person's own models:\n%s", got)
	}
	hosted = "the session's model"
	if got := text(); strings.Contains(got, noteWords) || !strings.Contains(got, prompt.PrivateWithheld) || !strings.Contains(got, "PLAIN-WORDS") {
		t.Errorf("for a hosted one:\n%s", got)
	}
}

// The harness knows the part of a prompt that shows what was found elsewhere
// by how mem begins it.
func TestTheHarnessKnowsMemsPart(t *testing.T) {
	if want := "<mem>\n" + gnovm.FarHead; app.ElsewhereHead != want {
		t.Errorf("app.ElsewhereHead = %q, want %q", app.ElsewhereHead, want)
	}
}

// What is erased from one project's mem is taken out of what mem's search
// showed the sessions of others, and of nothing else in them.
func TestAnErasureReachesWhatOtherProjectsWereShown(t *testing.T) {
	const words = "the launch is on the ninth of March"
	n := newNotes(t)
	n.reads("projects")
	other := filepath.Join(n.Root, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	in := func(dir string, args ...string) result {
		o := n.options(args...)
		o.Cwd = dir
		return n.runWith(o)
	}
	n.script.add(reply(memCall("c1", `mem.Fact("plan/launch", "`+words+`")`)), says("Kept."))
	in(other, "-p", "keep the launch date").wantCode(t, 0)
	// here is the text of this project's sessions.
	here := func() string {
		files, _ := filepath.Glob(filepath.Join(n.DataDir(), "projects", "*proj", "*.jsonl"))
		var all []byte
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, b...)
		}
		return string(all)
	}
	for range 40 { // (once the other project's vectors are made)
		n.script.add(says("Hello."))
		in(n.Dir, "-p", "when is the ninth of March?").wantCode(t, 0)
		if strings.Contains(here(), words) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	has(t, "a session of this project", here(), words, gnovm.FarHead)
	in(other, "-p", "/mem redact "+words).wantCode(t, 0)
	hasNot(t, "that session after the erasure", here(), words)
	has(t, "that session after the erasure", here(), "when is the ninth of March?", gnovm.FarHead, "(redacted)")
	// The part is still known for what it is.
	for _, f := range n.Sessions() {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), gnovm.FarHead) {
			continue
		}
		id := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		if r := in(n.Dir, "-p", "-r", id, "-m", "cloud/other-model", "go on"); r.code == 0 {
			t.Errorf("the session went to a hosted model:\n%s%s", r.out, r.err)
		}
	}
}
