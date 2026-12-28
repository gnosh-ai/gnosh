package memjoin

import (
	"encoding/json"
	"errors"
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

const farWords = "the kettle is filled to the line and no further"

// twoProjects is a world with a model of the person's own, a hosted one
// (cloud/other-model), an embedding server, and another project beside its
// own, whose mem keeps farWords.
type twoProjects struct {
	*world
	other, embed string
}

func newTwoProjects(t *testing.T) *twoProjects {
	t.Helper()
	p := newTwoByWords(t)
	p.embed = oneMeaning(t, p.world)
	p.reads("")
	return p
}

// newTwoByWords is that world without an embedding server: a prompt brings
// nothing, and mem.Find finds by words.
func newTwoByWords(t *testing.T) *twoProjects {
	t.Helper()
	w := newWorld(t)
	w.Model.SetModels("test-model", "other-model")
	p := &twoProjects{world: w, other: filepath.Join(w.Root, "other")}
	if err := os.MkdirAll(p.other, 0o755); err != nil {
		t.Fatal(err)
	}
	w.Settings(`{"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1) + `"}}}`)
	p.keeps("tea/kettle", farWords)
	return p
}

// reads sets the option memReads, or leaves it as it is by default for "",
// and the embedding server if there is one.
func (p *twoProjects) reads(word string) {
	options := map[string]any{}
	if word != "" {
		options["memReads"] = word
	}
	if p.embed != "" {
		options["memEmbeddingsUrl"] = p.embed
	}
	set, _ := json.Marshal(map[string]any{"options": options})
	p.Settings(string(set))
}

// in runs gnosh in another folder.
func (p *twoProjects) in(dir string, args ...string) result {
	o := p.options(args...)
	o.Cwd = dir
	return p.runWith(o)
}

// keeps has a session of the other project keep a fact.
func (p *twoProjects) keeps(name, words string) {
	p.t.Helper()
	p.script.add(reply(memCall("k1", `mem.Fact("`+name+`", "`+words+`")`)), says("Kept."))
	p.in(p.other, "-p", "keep that in mind").wantCode(p.t, 0)
}

// ask runs a session here, or in dir, whose model looks in mem, and gives all
// that the model was sent in it, and what mem.Find showed.
func (p *twoProjects) ask(dir string, args ...string) (sent, found string) {
	p.t.Helper()
	return p.look(dir, `print(mem.Find("kettle line"))`, args...)
}

// look is ask with code of its own.
func (p *twoProjects) look(dir, code string, args ...string) (sent, found string) {
	p.t.Helper()
	from := len(p.script.requests())
	p.script.add(reply(memCall("c1", code)), says("Done."))
	p.in(dir, append(args, "-p", "what about the tea?")...).wantCode(p.t, 0)
	reqs := p.script.requests()[from:]
	if len(reqs) != 2 {
		p.t.Fatalf("%v: %d requests, want 2", args, len(reqs))
	}
	var all []string
	for _, r := range reqs {
		for _, m := range r.Messages() {
			all = append(all, apptest.Text(m))
			if m["role"] == "tool" {
				found = apptest.Text(m)
			}
		}
	}
	return strings.Join(all, "\n"), found
}

// hostedGot fails the test when a request to the hosted model held words, and
// gives how many it was sent.
func (p *twoProjects) hostedGot(words string) (sent int) {
	p.t.Helper()
	for _, r := range p.Model.Requests() {
		if r.JSON["model"] != "other-model" {
			continue
		}
		sent++
		if strings.Contains(string(r.Body), words) {
			p.t.Errorf("the hosted model was sent %q:\n%s", words, r.Body)
		}
	}
	return sent
}

// What mem's search finds in another project is shown to a model of the
// person's own machine unasked for by any setting, with a prompt and by
// mem.Find. A hosted model is shown none of it, and a conversation that holds
// some goes to one only on the person's word.
func TestOtherProjectsAreShownToOnesOwnModelsAlone(t *testing.T) {
	const line = "also searches, and never changes, the mem of other projects here"
	p := newTwoProjects(t)
	// With the first prompt, once the vectors are made; by Find, always.
	var sent, found string
	for range 40 {
		if sent, found = p.ask(p.Dir); strings.Contains(sent, "<mem>\n"+gnovm.FarHead) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	has(t, "what the person's own model was sent", sent, "<mem>\n"+gnovm.FarHead, line, "- in "+p.other+": fact `tea/kettle` = "+farWords)
	has(t, "mem.Find", found, gnovm.FarHead, farWords)

	hosted, _ := p.ask(p.Dir, "-m", "cloud/other-model")
	hasNot(t, "what a hosted model was sent", hosted, gnovm.FarHead, farWords, line)

	id := ""
	for _, path := range p.Sessions() {
		if b, _ := os.ReadFile(path); strings.Contains(string(b), gnovm.FarHead) {
			id = strings.TrimSuffix(filepath.Base(path), ".jsonl")
		}
	}
	before := len(p.Model.Requests())
	r := p.run("-p", "-r", id, "-m", "cloud/other-model", "go on")
	if r.code == 0 || len(p.Model.Requests()) != before {
		t.Fatalf("exit %d, %d requests", r.code, len(p.Model.Requests())-before)
	}
	has(t, "the refusal", r.out+r.err, "what gnosh found in your other projects' memory", `set the option memReads to "hosted"`)

	p.reads("hosted")
	hosted, _ = p.ask(p.Dir, "-m", "cloud/other-model")
	has(t, "what a hosted model was sent", hosted, gnovm.FarHead, farWords, line)
	p.reads("none")
	sent, _ = p.ask(p.Dir)
	hasNot(t, "what was sent with the option at none", sent, gnovm.FarHead, farWords, line)
}

// A project whose own file says "none" is kept apart both ways, in a folder
// the person has not trusted as well: the others do not find what it keeps,
// and it finds nothing of theirs.
func TestAProjectsOwnFileKeepsItApart(t *testing.T) {
	p := newTwoByWords(t)
	_, found := p.ask(p.Dir)
	has(t, "mem.Find, before", found, farWords)
	p.Write(filepath.Join(p.other, "gnosh.json"), `{"options": {"memReads": "none"}}`)
	p.keeps("tea/pot", "the pot is warmed before the kettle is on the line")
	_, found = p.ask(p.Dir)
	hasNot(t, "mem.Find, after", found, gnovm.FarHead, farWords, "the pot is warmed")

	p.script.add(reply(memCall("k1", `mem.Fact("tea/cups", "four cups stand by the kettle, in line")`)), says("Kept."))
	p.run("-p", "keep the cups").wantCode(t, 0)
	_, found = p.ask(p.other)
	has(t, "mem.Find there", found, farWords)
	hasNot(t, "mem.Find there", found, gnovm.FarHead, "four cups")

	// One run's flags take nothing back.
	for _, flags := range [][]string{{"--setting-sources", "user"}, {"--settings", `{"options": {"memReads": "projects"}}`}} {
		_, found = p.ask(p.other, flags...)
		hasNot(t, "mem.Find there, "+flags[0], found, gnovm.FarHead, "four cups")
		_, found = p.ask(p.Dir)
		hasNot(t, "mem.Find after "+flags[0]+" there", found, gnovm.FarHead, farWords)
	}

	// A session goes by its own settings, also where what the others go by
	// cannot be kept.
	marks, _ := filepath.Glob(filepath.Join(p.DataDir(), "gnovm", "*", "mem", "apart"))
	if len(marks) != 1 {
		t.Fatalf("kept apart: %q", marks)
	}
	if err := errors.Join(os.RemoveAll(marks[0]), os.WriteFile(marks[0], nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	_, found = p.ask(p.other)
	has(t, "mem.Find there, with no mark", found, farWords)
	hasNot(t, "mem.Find there, with no mark", found, gnovm.FarHead, "four cups")
}

// finder is a sub-agent that looks in mem and says what it was shown, and a
// session's model that starts it, and has it go on when told "the cups".
func (p *twoProjects) finder(model string) {
	p.Write(filepath.Join(p.ConfigDir(), "agents", "finder.md"),
		"---\nname: finder\ndescription: Looks things up in mem.\ntools: gnovm_run\n"+model+"---\n\nYou are the finder.\n")
	id := regexp.MustCompile(`\[agent id: ([0-9a-f-]+)\]`)
	p.Model.Respond(func(i int, r apptest.Request) *apptest.Reply {
		body := string(r.Body)
		if tools, _ := r.JSON["tools"].([]any); len(tools) == 0 {
			return p.script.respond(i, r)
		}
		back := strings.Contains(body, `"role":"tool"`)
		var rep apptest.Reply
		switch found := id.FindStringSubmatch(body); {
		case strings.Contains(body, "You are the finder.") && strings.Contains(body, "now the cups"):
			rep = says("There are four cups.")
		case strings.Contains(body, "You are the finder.") && !back:
			rep = reply(memCall("s1", `print(mem.Find("kettle line"))`))
		case strings.Contains(body, "You are the finder."):
			rep = says("It was shown to me: " + fmt.Sprint(strings.Contains(body, farWords)))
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

// finderSaw reports whether the finder said it was shown farWords.
func (p *twoProjects) finderSaw() bool {
	for _, r := range p.Model.Requests() {
		if strings.Contains(string(r.Body), "It was shown to me: true") {
			return true
		}
	}
	return false
}

// A sub-agent is shown other projects by the models that read what it says:
// not one of a hosted session, though its own model is the person's.
func TestAHostedSessionsSubAgentIsShownNoOtherProject(t *testing.T) {
	p := newTwoProjects(t)
	p.finder("model: local/test-model\n")
	p.run("-p", "what about the tea?").wantCode(t, 0)
	if !p.finderSaw() {
		t.Fatal("in a session on the person's own model it was shown nothing")
	}
	p = newTwoProjects(t)
	p.finder("model: local/test-model\n")
	p.run("-m", "cloud/other-model", "-p", "what about the tea?").wantCode(t, 0)
	if sent := p.hostedGot(farWords); sent < 2 || p.finderSaw() {
		t.Fatalf("the hosted model was sent %d requests, want 2 or more; the finder was shown it: %v", sent, p.finderSaw())
	}
}

// Nor is one whose own model is hosted, in a session on the person's, or one
// that works for it: the hosted model reads what that says.
func TestAHostedSubAgentAndItsOwnAreShownNoOtherProject(t *testing.T) {
	// (By words: what a prompt brings would have the hosted one's task asked
	// about.)
	p := newTwoByWords(t)
	p.finder("model: cloud/other-model\n")
	p.run("-p", "what about the tea?").wantCode(t, 0)
	if sent := p.hostedGot(farWords); sent != 2 {
		t.Fatalf("the hosted finder was sent %d requests, want 2", sent)
	}

	p = newTwoByWords(t)
	p.finder("model: local/test-model\n")
	p.Write(filepath.Join(p.ConfigDir(), "agents", "asker.md"),
		"---\nname: asker\ndescription: Has things looked up.\ntools: Agent\nmodel: cloud/other-model\n---\n\nYou are the asker.\n")
	p.run("-p", "ask the asker about the tea").wantCode(t, 0)
	if sent := p.hostedGot(farWords); sent != 2 || p.finderSaw() {
		t.Fatalf("the hosted asker was sent %d requests, want 2; the finder was shown it: %v", sent, p.finderSaw())
	}
}

// What a prompt brought of another project is withheld from a hosted model
// that the conversation goes on with.
func TestWhatAPromptBroughtIsWithheld(t *testing.T) {
	p := newTwoProjects(t)
	id := ""
	for i := 0; id == "" && i < 40; i++ { // (until the vectors are made)
		p.script.add(says("It is about tea."))
		p.run("-p", "what about the tea?").wantCode(t, 0)
		for _, path := range p.Sessions() {
			if b, _ := os.ReadFile(path); strings.Contains(string(b), gnovm.FarHead) {
				id = strings.TrimSuffix(filepath.Base(path), ".jsonl")
			}
		}
	}
	if id == "" {
		t.Fatal("no prompt brought what the other project keeps")
	}
	s := p.sit("-r", id, "-m", "cloud/other-model")
	s.see("what gnosh found in your other projects' memory")
	s.see("2. Yes: send it")
	time.Sleep(500 * time.Millisecond) // (a line typed with the question is not its answer)
	s.typeLine("2")
	p.script.add(says("So it is."))
	s.typeLine("go on")
	s.see("So it is.")
	s.typeLine("/exit")
	s.exit()
	if sent := p.hostedGot(farWords); sent == 0 {
		t.Fatal("the hosted model was sent nothing")
	}
	reqs := p.script.requests()
	has(t, "what the hosted model was sent", string(reqs[len(reqs)-1].Body), "It is about tea.", prompt.PrivateWithheld)
}

// A sub-agent that was shown another project on the person's own model marks
// the session: /model to a hosted one asks, and the sub-agent, taken up again
// there, is sent that no more.
func TestASubAgentShownAnotherProjectGoesOnWithoutIt(t *testing.T) {
	p := newTwoProjects(t)
	p.finder("")
	s := p.sit()
	s.see("Type a prompt and Enter.")
	s.typeLine("what about the tea?")
	s.see("The finder is back.")
	s.typeLine("/model cloud/other-model")
	s.see("what gnosh found in your other projects' memory")
	s.see("2. Yes: send it")
	time.Sleep(500 * time.Millisecond) // (a line typed with the question is not its answer)
	s.typeLine("2")
	s.see("The model is cloud/other-model")
	s.typeLine("and the cups?")
	s.see("Four cups it is.")
	s.typeLine("/exit")
	s.exit()
	if sent := p.hostedGot(farWords); sent < 2 {
		t.Fatalf("the hosted model was sent %d requests, want 2 or more", sent)
	}
	withheld := 0
	for _, r := range p.Model.Requests() {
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
func TestFoundWhileTheModelSwitchesIsWithheld(t *testing.T) {
	p := newTwoByWords(t)
	asked, switched := make(chan struct{}), make(chan struct{})
	var once sync.Once
	// The server only holds Find up: it makes no vector, so that no prompt
	// brings anything before.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, _ := io.ReadAll(r.Body); strings.Contains(string(body), "Query:kettle line") {
			once.Do(func() { close(asked) })
			select {
			case <-switched:
			case <-time.After(450 * time.Millisecond): // (an embedding is waited for half a second)
			}
		}
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	p.embed = srv.URL + "/v1"
	p.reads("")
	p.script.add(reply(memCall("c1", `print(mem.Find("kettle line"))`)), says("It is filled to the line."))
	s := p.sit()
	s.see("Type a prompt and Enter.")
	s.typeLine("hello there, what about it?")
	<-asked
	s.typeLine("/model cloud/other-model")
	s.see("The model is cloud/other-model")
	close(switched)
	s.see("It is filled to the line.")
	s.typeLine("/exit")
	s.exit()
	if sent := p.hostedGot(farWords); sent == 0 {
		t.Fatal("the hosted model was sent nothing")
	}
}

// One call closes two todos, and /model goes to a hosted model while the first
// close is reviewed: the second review, which that model is asked for, holds
// nothing that was found.
func TestAReviewAfterTheSwitchHoldsNothingFound(t *testing.T) {
	p := newTwoByWords(t)
	p.Write("NOTES.md", "notes\n")
	p.script.add(plan(), reply(memCall("c2", `mem.Next()`)), reply(memCall("c3", `print(mem.Find("kettle line"))`)),
		reply(call("c4", "Read", map[string]any{"file_path": "NOTES.md"})),
		reply(memCall("c5", `mem.Pop("looked it up")`+"\n"+`mem.Done("`+docsEntry+`", "looked that up too")`)),
		says("Both are looked up."))
	reviewed, asked := make(chan struct{}), make(chan struct{})
	p.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
		if kind != sideReview || r.JSON["model"] == "other-model" {
			return nil
		}
		return &apptest.Reply{Text: `{"ok": true, "reason": "it was looked up"}`, Hold: reviewed, Arrived: func() { close(asked) }}
	}
	s := p.sit("-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("tidy the docs")
	<-asked
	s.typeLine("/model cloud/other-model")
	s.see("2. Yes: send it")
	time.Sleep(500 * time.Millisecond) // (a line typed with the question is not its answer)
	s.typeLine("2")
	s.see("The model is cloud/other-model")
	close(reviewed)
	s.see("Both are looked up.")
	s.typeLine("/exit")
	s.exit()
	sides := p.script.sides(sideReview)
	if len(sides) != 2 || !strings.Contains(string(sides[0].Body), farWords) || sides[1].JSON["model"] != "other-model" {
		t.Fatalf("%d reviews, want one of each model, the first with what was found", len(sides))
	}
	if body := string(sides[1].Body); strings.Contains(body, farWords) || !strings.Contains(body, prompt.PrivateWithheld) {
		t.Errorf("the hosted model was asked:\n%s", body)
	}
}

// The mem of other projects is sent to an embedding server on the person's
// own machine or network, named in their own settings, alone, or to any the
// option's "hosted" lets have it.
func TestWhoseEmbeddingServerIsSentOtherProjects(t *testing.T) {
	at := func(url string, layer config.Layer, word string) *config.Config {
		cfg := &config.Config{}
		cfg.Options.MemEmbeddingsURL.V = url
		cfg.Options.MemEmbeddingsURL.Origin.Layer = layer
		cfg.Options.MemReads.V = word
		return cfg
	}
	user, project := config.LayerUser, config.LayerProject
	for _, c := range []struct {
		cfg  *config.Config
		want bool
	}{
		{at("http://127.0.0.1:8081/v1", user, "projects"), true},
		{at("http://192.168.1.9:8081/v1", user, "projects"), true},
		{at("https://embed.example.com/v1", user, "projects"), false},
		{at("https://embed.example.com/v1", user, "hosted"), true},
		{at("http://127.0.0.1:8081/v1", project, "projects"), false},
		{at("https://embed.example.com/v1", project, "hosted"), false},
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
	if _, err := ts.AppendAll(calls, result("c1", farWords, map[string]any{core.MetaPrivate: true}), result("c2", "PLAIN-WORDS", nil)); err != nil {
		t.Fatal(err)
	}
	hosted := ""
	j := &join{ts: ts, id: ts.ID(), s: &app.Session{Config: &config.Config{}, Hosted: func() string { return hosted }}}
	text := func() string { return shownTo(j.events()) }
	if got := text(); !strings.Contains(got, farWords) || !strings.Contains(got, "PLAIN-WORDS") {
		t.Errorf("for the person's own models:\n%s", got)
	}
	hosted = "the session's model"
	if got := text(); strings.Contains(got, farWords) || !strings.Contains(got, prompt.PrivateWithheld) || !strings.Contains(got, "PLAIN-WORDS") {
		t.Errorf("for a hosted one:\n%s", got)
	}
}

// What the person's own computer showed (the Browser and Terminal tools,
// core.MetaDriven) is held back from a side question to a hosted model too,
// though the options here let the notes go (memReads holds "hosted"): the
// computer's settings kept it.
func TestSideQuestionsHoldNothingTheComputerShowed(t *testing.T) {
	ts, err := transcript.New(t.TempDir()).Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ts.Close() })
	e := transcript.UserEntry(core.Message{Blocks: []core.Block{core.ToolResultBlock("c1", core.TextResult("THE-BANK-PAGE"))}}, transcript.SourceToolResults)
	raw, _ := json.Marshal(map[string]any{"kind": "result", "tool": "Browser", "meta": map[string]any{core.MetaDriven: true}})
	e.Extra = map[string]json.RawMessage{loopKey: raw}
	calls := transcript.AssistantEntry(core.Message{Role: core.RoleAssistant, Blocks: []core.Block{
		{Type: core.BlockToolUse, ID: "c1", Name: "Browser", Input: json.RawMessage(`{"action":"read"}`)},
	}}, core.StopToolUse)
	if _, err := ts.AppendAll(calls, e); err != nil {
		t.Fatal(err)
	}
	hosted := ""
	cfg := &config.Config{}
	cfg.Options.MemReads.V = "hosted"
	j := &join{ts: ts, id: ts.ID(), s: &app.Session{Config: cfg, Hosted: func() string { return hosted }}}
	if got := shownTo(j.events()); !strings.Contains(got, "THE-BANK-PAGE") {
		t.Errorf("for the person's own models:\n%s", got)
	}
	hosted = "the session's model"
	if got := shownTo(j.events()); strings.Contains(got, "THE-BANK-PAGE") || !strings.Contains(got, prompt.DrivenWithheld) {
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
	p := newTwoProjects(t)
	p.keeps("plan/launch", words)
	// here is the text of this project's sessions.
	here := func() string {
		files, _ := filepath.Glob(filepath.Join(p.DataDir(), "projects", "*proj", "*.jsonl"))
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
		p.script.add(says("Hello."))
		p.run("-p", "when is the ninth of March?").wantCode(t, 0)
		if strings.Contains(here(), words) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	has(t, "a session of this project", here(), words, gnovm.FarHead)
	p.in(p.other, "-p", "/mem redact "+words).wantCode(t, 0)
	hasNot(t, "that session after the erasure", here(), words)
	has(t, "that session after the erasure", here(), "when is the ninth of March?", gnovm.FarHead, "(redacted)")
	// The part is still known for what it is.
	for _, f := range p.Sessions() {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), gnovm.FarHead) {
			continue
		}
		id := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		if r := p.run("-p", "-r", id, "-m", "cloud/other-model", "go on"); r.code == 0 {
			t.Errorf("the session went to a hosted model:\n%s%s", r.out, r.err)
		}
	}
}
