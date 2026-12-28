package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
)

// A conversation keeps its header from one gnosh to the next
// (spec/DECISIONS.md items 482 and 510): a session opened again in a gnosh
// whose system prompt or tools differ sends the ones the conversation began
// with, so that its model server's cache still holds; what holds now goes
// to the model once, in a note after everything it has read; and the
// thinking levels learned of the model are kept with it.

// mainRequests are the session's own requests, in order: the ones whose
// system message is gnosh's.
func mainRequests(m *apptest.Model) []apptest.Request {
	var out []apptest.Request
	for _, r := range m.Requests() {
		if msgs := r.Messages(); len(msgs) > 0 && msgs[0]["role"] == "system" &&
			strings.Contains(contentText(msgs[0]["content"]), "coding agent inside gnosh") {
			out = append(out, r)
		}
	}
	return out
}

// contentText is a message's content as text.
func contentText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	data, _ := json.Marshal(v)
	return string(data)
}

// systemOf is a request's system message.
func systemOf(r apptest.Request) string { return contentText(r.Messages()[0]["content"]) }

// afterSystem is a request's messages after the system message, as text.
func afterSystem(r apptest.Request) string {
	var b strings.Builder
	for _, m := range r.Messages()[1:] {
		b.WriteString(contentText(m["content"]))
		b.WriteString("\n")
	}
	return b.String()
}

func TestHeaderIsKeptWhenTheSystemPromptChanges(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "First."}, apptest.Reply{Text: "Second."}, apptest.Reply{Text: "Third."})
	run(t, w, "-p", "hello").wantCode(t, 0)
	// A newer gnosh, as far as the header goes: the system prompt has a
	// part it did not have.
	run(t, w, "-c", "--append-system-prompt", "Always answer in verse.", "-p", "again").wantCode(t, 0)
	run(t, w, "-c", "--append-system-prompt", "Always answer in verse.", "-p", "once more").wantCode(t, 0)
	reqs := mainRequests(w.Model)
	if len(reqs) != 3 {
		t.Fatalf("the session made %d requests of its own, want 3", len(reqs))
	}
	if systemOf(reqs[1]) != systemOf(reqs[0]) || systemOf(reqs[2]) != systemOf(reqs[0]) {
		t.Errorf("the system prompt changed under the conversation:\nfirst: %q\nthen:  %q", systemOf(reqs[0]), systemOf(reqs[1]))
	}
	hasNot(t, "the kept system prompt", systemOf(reqs[1]), "Always answer in verse.")
	has(t, "the request after the newer gnosh opened the session", afterSystem(reqs[1]),
		"gnosh changed since this conversation began", "Instructions, new or changed, as they are now:\nAlways answer in verse.")
	// Told once: the next request carries the note where it went, and no other.
	if n := strings.Count(afterSystem(reqs[2]), "gnosh changed since this conversation began"); n != 1 {
		t.Errorf("the third request holds the note %d times, want 1", n)
	}
	if !strings.Contains(afterSystem(reqs[2]), "hello") {
		t.Errorf("the conversation is not whole in the third request")
	}
}

// sentTools are the tools a request's prompt shows, with what it says of
// them, and whether they stand apart from the ones that may be called.
func sentTools(t *testing.T, r apptest.Request) (shown []core.ToolSpec, apart bool) {
	t.Helper()
	type tool struct {
		Function struct {
			Name, Description string
			Parameters        json.RawMessage
		}
	}
	var body struct {
		Tools       []tool
		PromptTools []tool `json:"prompt_tools"`
	}
	if err := json.Unmarshal(r.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body.PromptTools != nil {
		body.Tools, apart = body.PromptTools, true
	}
	for _, tl := range body.Tools {
		shown = append(shown, core.ToolSpec{Name: tl.Function.Name, Description: tl.Function.Description, InputSchema: tl.Function.Parameters})
	}
	return shown, apart
}

// keptOf reads the header that the world's one conversation keeps, and
// putKept writes it back.
func keptOf(t *testing.T, w *apptest.World) (path string, k keptHeader) {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(w.DataDir(), "projects", "*", "*", "header.json"))
	if len(found) != 1 {
		t.Fatalf("the header files are %q, want one", found)
	}
	data, err := os.ReadFile(found[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &k); err != nil {
		t.Fatal(err)
	}
	return found[0], k
}

func putKept(t *testing.T, path string, k keptHeader) {
	t.Helper()
	data, err := json.Marshal(k)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// olderRead has the world's one conversation be from a gnosh whose Read was
// as change makes it, and returns the tools its header keeps then.
func olderRead(t *testing.T, w *apptest.World, change func(*core.ToolSpec)) []core.ToolSpec {
	t.Helper()
	path, k := keptOf(t, w)
	i := slices.IndexFunc(k.Tools, func(s core.ToolSpec) bool { return s.Name == "Read" })
	if i < 0 {
		t.Fatal("the header keeps no Read")
	}
	if change != nil {
		was := k.Tools[i]
		change(&k.Tools[i])
		if agent.SameTools([]core.ToolSpec{was}, k.Tools[i:i+1]) {
			t.Fatal("the older Read is the one there is now")
		}
	}
	putKept(t, path, k)
	return k.Tools
}

func TestHeaderKeepsTheTools(t *testing.T) {
	const note, verse = "gnosh changed since this conversation began", "Always answer in verse."
	schema := func(from, to string) func(*core.ToolSpec) {
		return func(s *core.ToolSpec) {
			s.InputSchema = json.RawMessage(strings.Replace(string(s.InputSchema), from, to, 1))
		}
	}
	for _, c := range []struct {
		name        string
		first, then []string             // the flags of the first run, and of those that go on with it
		older       func(*core.ToolSpec) // Read, as it was when the conversation began
		tells       string               // what the model is told of the tools
		anew        bool                 // a server that shows what may be called needs a new header
	}{
		{name: "tools taken away", then: []string{"--tools", "Read,Bash"}, tells: "Tools taken away, which you cannot call: ", anew: true},
		{name: "a tool described anew", older: func(s *core.ToolSpec) { s.Description = "Reads." }, tells: "Tools changed, as they are now:\n{\"name\":\"Read\""},
		{name: "an argument described anew", older: schema(`"description":"`, `"description":"Older words. `), tells: "Tools changed, as they are now:\n{\"name\":\"Read\""},
		{name: "an argument changed", older: schema(`"properties":{`, `"properties":{"older":{"type":"string"},`), tells: "Tools changed, as they are now:\n{\"name\":\"Read\"", anew: true},
		{name: "a new tool", first: []string{"--tools", "Read,Bash"}, tells: "New tools, which you can call:\n{", anew: true},
	} {
		for _, shows := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, shows %v", c.name, shows), func(t *testing.T) {
				w := apptest.NewWorld(t, apptest.Reply{Text: "First."}, apptest.Reply{Text: "Second."}, apptest.Reply{Text: "Third."})
				w.Model.SetPromptTools(shows)
				run(t, w, append(c.first, "-p", "hello")...).wantCode(t, 0)
				began := olderRead(t, w, c.older)
				// (A newer gnosh has another system prompt as well.)
				then := append([]string{"-c", "--append-system-prompt", verse}, c.then...)
				run(t, w, append(then, "-p", "again")...).wantCode(t, 0)
				run(t, w, append(then, "-p", "once more")...).wantCode(t, 0)
				reqs := mainRequests(w.Model)
				if len(reqs) != 3 {
					t.Fatalf("the session made %d requests of its own, want 3", len(reqs))
				}
				for i, r := range reqs[1:] {
					shown, apart := sentTools(t, r)
					kept := agent.SameTools(shown, began)
					if apart != shows {
						t.Errorf("request %d: prompt_tools sent: %v, to a server that takes it: %v", i+2, apart, shows)
					}
					if !shows && c.anew {
						if kept {
							t.Errorf("request %d has the tools the conversation began with, which are not those there are to call now", i+2)
						}
						has(t, "a header made new", systemOf(r), verse)
						hasNot(t, "the conversation under a header made new", afterSystem(r), note)
						continue
					}
					if !kept {
						t.Errorf("request %d does not show the tools the conversation began with", i+2)
					}
					if systemOf(r) != systemOf(reqs[0]) {
						t.Errorf("request %d has another system prompt than the conversation began with", i+2)
					}
					has(t, "the conversation", afterSystem(r), "Instructions, new or changed, as they are now:\n"+verse, c.tells)
					if n := strings.Count(afterSystem(r), note); n != 1 {
						t.Errorf("request %d holds the note %d times, want 1", i+2, n)
					}
				}
			})
		}
	}
}

// An MCP server connects when the kept header is in force already, and may
// change its tools at any time.
func TestHeaderKeepsTheToolsOfMCPServers(t *testing.T) {
	const verse = "Always answer in verse."
	for _, shows := range []bool{true, false} {
		w := apptest.NewWorld(t, apptest.Reply{Text: "Hello."},
			apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "mcp__changer__open", Args: `{}`}}},
			apptest.Reply{Text: "Opened."})
		w.Model.SetPromptTools(shows)
		server := w.Script(w.Home+"/bin/changer.sh", changerMCPServer)
		w.Write(w.ConfigDir()+"/mcp.json", `{"mcpServers": {"changer": {"command": "`+server+`"}}}`)
		run(t, w, "trust").wantCode(t, 0) // (the person's own MCP servers wait for trust)
		run(t, w, "-y", "-p", "hello").wantCode(t, 0)
		run(t, w, "-c", "-y", "--append-system-prompt", verse, "-p", "open the door").wantCode(t, 0)
		reqs := mainRequests(w.Model)
		if len(reqs) != 3 {
			t.Fatalf("shows %v: the session made %d requests of its own, want 3", shows, len(reqs))
		}
		began, _ := sentTools(t, reqs[0])
		if shown, _ := sentTools(t, reqs[1]); !agent.SameTools(shown, began) || systemOf(reqs[1]) != systemOf(reqs[0]) {
			t.Errorf("shows %v: the header is not the one the conversation began with", shows)
		}
		hasNot(t, "the note while the server's tools are as they were", afterSystem(reqs[1]), "New tools", "Tools taken away")
		// Its call has the server offer another tool.
		if !slices.Contains(toolNamesOf(reqs[2]), "mcp__changer__wave") {
			t.Errorf("shows %v: the new tool cannot be called: %q", shows, toolNamesOf(reqs[2]))
		}
		if !shows {
			has(t, "a header made new", systemOf(reqs[2]), verse)
			continue
		}
		if shown, apart := sentTools(t, reqs[2]); !apart || !agent.SameTools(shown, began) || systemOf(reqs[2]) != systemOf(reqs[0]) {
			t.Errorf("a tool that came later changed the header")
		}
		has(t, "the note", afterSystem(reqs[2]), "New tools, which you can call:\n{\"name\":\"mcp__changer__wave\"")
	}
}

// A server added since the conversation began changes nothing as the
// session opens, and brings its tools when the header is in force.
func TestHeaderAndAnMCPServerAddedSince(t *testing.T) {
	for _, shows := range []bool{true, false} {
		w := apptest.NewWorld(t, apptest.Reply{Text: "Hello."}, apptest.Reply{Text: "Again."})
		w.Model.SetPromptTools(shows)
		run(t, w, "-p", "hello").wantCode(t, 0)
		server := w.Script(w.Home+"/bin/changer.sh", changerMCPServer)
		w.Write(w.ConfigDir()+"/mcp.json", `{"mcpServers": {"changer": {"command": "`+server+`"}}}`)
		run(t, w, "trust").wantCode(t, 0) // (the person's own MCP servers wait for trust)
		run(t, w, "-c", "-p", "hello again").wantCode(t, 0)
		reqs := mainRequests(w.Model)
		if len(reqs) != 2 {
			t.Fatalf("shows %v: the session made %d requests of its own, want 2", shows, len(reqs))
		}
		if !slices.Contains(toolNamesOf(reqs[1]), "mcp__changer__open") {
			t.Errorf("shows %v: the new tool cannot be called: %q", shows, toolNamesOf(reqs[1]))
		}
		if !shows {
			hasNot(t, "the conversation under a header made new", afterSystem(reqs[1]), "gnosh changed")
			continue
		}
		began, _ := sentTools(t, reqs[0])
		if shown, apart := sentTools(t, reqs[1]); !apart || !agent.SameTools(shown, began) || systemOf(reqs[1]) != systemOf(reqs[0]) {
			t.Errorf("a tool that came later changed the header")
		}
		has(t, "the note", afterSystem(reqs[1]), "New tools, which you can call:\n{\"name\":\"mcp__changer__open\"")
	}
}

// The two tools that drive the person's own computer came with an update. A
// conversation under way goes on without them where they would have its server
// read it all again (Jae, 25 December 2026: "updating made it slow to respond
// to prompt again. why is that?"), and has them once its header is made new.
// The model is told so once, for a user who asks for what they do, and
// /context counts what is sent.
func TestDriveToolsWaitInAConversationUnderWay(t *testing.T) {
	overSSH := func(o *Options) {
		o.Environ = append(o.Environ, "SSH_CONNECTION=203.0.113.7 50000 203.0.113.8 22")
	}
	drives := func(names []string) bool {
		return slices.Contains(names, browserToolName) && slices.Contains(names, terminalToolName)
	}
	for _, shows := range []bool{true, false} {
		w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."}, apptest.Reply{Text: "Three."}, apptest.Reply{Text: "The summary."}, apptest.Reply{Text: "Four."})
		w.Model.SetPromptTools(shows)
		s := sit(t, w)
		s.typeLine("one")
		s.see("One.")
		s.see("-- done in ")
		s.typeLine("/exit")
		s.exit()
		s = sitWith(t, w, overSSH, "-c")
		for i, answer := range []string{"Two.", "Three.", "Four."} {
			if i == 2 {
				s.typeLine("/context all")
				s.see("The tools:")
				s.typeLine("/compact")
			}
			s.typeLine("go on")
			s.see(answer)
			s.see("-- done in ")
		}
		s.typeLine("/exit")
		s.exit()
		reqs := mainRequests(w.Model)
		if len(reqs) < 4 {
			t.Fatalf("shows %v: the session made %d requests of its own", shows, len(reqs))
		}
		began, _ := sentTools(t, reqs[0])
		note := "New tools, which you can call:\n{\"name\":\"Browser\""
		if !shows {
			note = "New tools, which you cannot call yet: they come once the user runs /compact, and with a new conversation. If the user asks for what one of them does, tell them so.\n" +
				"Browser: Drives a browser on the user's own computer, "
		}
		for i, r := range reqs[1:3] {
			if shown, _ := sentTools(t, r); !agent.SameTools(shown, began) || systemOf(r) != systemOf(reqs[0]) {
				t.Errorf("shows %v: two tools more changed the header of request %d", shows, i+2)
			}
			if can := drives(toolNamesOf(r)); can != shows {
				t.Errorf("shows %v: under the kept header they can be called: %v", shows, can)
			}
			if n := strings.Count(afterSystem(r), note); n != 1 || strings.Count(afterSystem(r), "New tools, ") != 1 {
				t.Errorf("shows %v: request %d tells of them %d times, want once:\n%s", shows, i+2, n, afterSystem(r))
			}
		}
		told, late := fmt.Sprintf("what the model is told of its %d tools", len(toolNamesOf(reqs[2]))), "Browser            after /compact, or in a new conversation"
		has(t, "/context all", s.out.String(), told)
		if waits := strings.Contains(s.out.String(), late); waits == shows {
			t.Errorf("shows %v: /context all says that they wait: %v", shows, waits)
		}
		last, _ := sentTools(t, reqs[len(reqs)-1])
		var names []string
		for _, tool := range last {
			names = append(names, tool.Name)
		}
		if !drives(names) {
			t.Errorf("shows %v: after a summary the prompt shows %q", shows, names)
		}
	}
}

// filedMCPServer is a small MCP server in sh whose tools are those that
// $HOME/tools lists.
const filedMCPServer = `while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-06-18","serverInfo":{"name":"filed","version":"1"},"capabilities":{"tools":{}}}}\n' "$id" ;;
    *'"method":"tools/list"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"tools":%s}}\n' "$id" "$(cat "$HOME/tools")" ;;
  esac
done`

// What the model reads last of a tool, in the header or in a note since, is
// how it is now: one described anew once more is told again, and so is one that
// comes back. One that is as it was is not told, whatever signs it is described
// with, nor one that a header made new shows as it is.
func TestTheLastNoteHoldsNow(t *testing.T) {
	const note = "gnosh changed since this conversation began"
	const wave = `,{"name":"wave","description":"Waves.","inputSchema":{"type":"object","properties":{"how":{"type":"string","description":"wide & open, at least <2>"}}}}`
	for _, shows := range []bool{true, false} {
		w := apptest.NewWorld(t, apptest.Reply{Text: "1."}, apptest.Reply{Text: "2."}, apptest.Reply{Text: "3."}, apptest.Reply{Text: "4."}, apptest.Reply{Text: "5."})
		w.Model.SetPromptTools(shows)
		server := w.Script(w.Home+"/bin/filed.sh", filedMCPServer)
		w.Write(w.ConfigDir()+"/mcp.json", `{"mcpServers": {"filed": {"command": "`+server+`"}}}`)
		run(t, w, "trust").wantCode(t, 0) // (the person's own MCP servers wait for trust)
		for i, tools := range []string{
			`{"name":"open","description":"Opens the door."}` + wave,
			`{"name":"open","description":"Opens the window."}` + wave,
			`{"name":"open","description":"Opens the roof."}`,
			`{"name":"open","description":"Opens the roof."}` + wave,
			`{"name":"open","description":"Opens the roof."}` + wave,
		} {
			w.Write(w.Home+"/tools", "["+tools+"]")
			args := []string{"-c", "-p", "go on"}
			if i == 0 {
				args = args[1:]
			}
			run(t, w, args...).wantCode(t, 0)
		}
		reqs := mainRequests(w.Model)
		if len(reqs) != 5 {
			t.Fatalf("shows %v: the session made %d requests of its own, want 5", shows, len(reqs))
		}
		// A server that shows what may be called has had its header made new
		// as wave left, and as it came back.
		began, _ := sentTools(t, reqs[0])
		if shown, _ := sentTools(t, reqs[4]); agent.SameTools(shown, began) != shows {
			t.Errorf("shows %v: the header is the first one: %v", shows, !shows)
		}
		_, told, _ := strings.Cut(afterSystem(reqs[4]), note)
		notes, want := strings.Split(told, note), 2
		if shows {
			want = 3
		}
		if len(notes) != want {
			t.Fatalf("shows %v: the conversation holds %d notes, want %d:\n%s", shows, len(notes), want, told)
		}
		has(t, "the first note", notes[0], "Tools changed, as they are now:\n{\"name\":\"mcp__filed__open\",\"description\":\"Opens the window.\"")
		hasNot(t, "the first note", notes[0], "mcp__filed__wave")
		has(t, "the second note", notes[1], "Tools changed, as they are now:\n{\"name\":\"mcp__filed__open\",\"description\":\"Opens the roof.\"")
		if !shows {
			hasNot(t, "the second note", notes[1], "mcp__filed__wave")
			continue
		}
		has(t, "the second note", notes[1], "Tools taken away, which you cannot call: mcp__filed__wave.")
		has(t, "the last note", notes[2], "New tools, which you can call:\n{\"name\":\"mcp__filed__wave\"")
		hasNot(t, "the last note", notes[2], "mcp__filed__open")
	}
}

// A model that stands in for the session's is sent the tools as its own
// server takes them. One that waits it can call when the session's own model
// can, for so it reads.
func TestHeaderWithAFallbackModel(t *testing.T) {
	for _, c := range []struct {
		shows, other bool // the session's own server, and the other, show some tools and let more be called
		began        []string
		since        string
		reads        string
	}{
		{true, false, []string{"--tools", "Read,Bash"}, "Write", `{"name":"Write"`},
		{true, false, nil, browserToolName, `{"name":"Browser"`},
		{false, false, nil, browserToolName, "\nBrowser: Drives a browser"},
		{false, true, nil, browserToolName, "\nBrowser: Drives a browser"},
	} {
		w := apptest.NewWorld(t, apptest.Reply{Text: "From the other."})
		w.Model.SetPromptTools(c.other)
		first := apptest.NewModel(t)
		first.SetPromptTools(c.shows)
		first.Respond(func(n int, r apptest.Request) *apptest.Reply {
			if n == 0 {
				return &apptest.Reply{Text: "First."}
			}
			return &apptest.Reply{Status: 503, Body: `{"error":{"code":503,"message":"Loading model","type":"unavailable_error"}}`}
		})
		w.Settings(`{"providers": {"first": {"type": "llamacpp", "baseUrl": "` + first.URL + `"}}, "model": "first/test-model", "fallbackModel": "local/test-model"}`)
		for i, answer := range []string{"First.", "From the other."} {
			s := sitWith(t, w, func(o *Options) {
				if i > 0 {
					o.Args = append(o.Args, "-c")
					o.Environ = append(o.Environ, "SSH_CONNECTION=203.0.113.7 50000 203.0.113.8 22")
				} else {
					o.Args = append(o.Args, c.began...)
				}
			})
			s.typeLine("go on")
			s.see(answer)
			s.see("-- done in ")
			s.typeLine("/exit")
			s.exit()
		}
		reqs := mainRequests(w.Model)
		if len(reqs) != 1 {
			t.Fatalf("the fallback model was asked %d times, want once", len(reqs))
		}
		has(t, "what the other model reads", afterSystem(reqs[0]), c.reads)
		if can := slices.Contains(toolNamesOf(reqs[0]), c.since); can != c.shows {
			t.Errorf("the session's own server shows tools apart: %v (the other's: %v), and the other model can call %s: %v", c.shows, c.other, c.since, can)
		}
	}
}

// The note goes with the prompt it went out with when that is taken back,
// and is told again with the next one; it is told once while it is there. So
// is the day, to a model whose template is told the one the session began.
// (TestHeaderNoteToldAgainAfterAPop, in memjoin, is for a todo popped.)
func TestHeaderNoteToldAgainAfterARewind(t *testing.T) {
	const verse, note = "Always answer in verse.", "gnosh changed since this conversation began"
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."}, apptest.Reply{Text: "Three."}, apptest.Reply{Text: "Four."})
	w.Model.SetTemplate(`{{ current_date }}{%- for m in messages -%}<|{{ m.role }}|>{{ m.content }}{%- endfor -%}`)
	flags := []string{"--tools", "Read,Bash"} // (the keyboard has more of its own)
	run(t, w, append(flags, "-p", "one")...).wantCode(t, 0)
	morrow := time.Now().Add(24 * time.Hour)
	s := sitWith(t, w, func(o *Options) { o.Now = func() time.Time { return morrow } }, append(flags, "-c", "--append-system-prompt", verse)...)
	for i, line := range []string{"two", "/rewind 2", "three", "four"} {
		s.typeLine(line)
		s.see([]string{"Two.", "The conversation is back to before this prompt of yours", "Three.", "Four."}[i])
		if i != 1 {
			s.see("-- done in ")
		}
	}
	s.typeLine("/exit")
	s.exit()
	reqs := mainRequests(w.Model)
	if len(reqs) != 4 {
		t.Fatalf("the session made %d requests of its own, want 4", len(reqs))
	}
	hasNot(t, "the conversation after the rewind", afterSystem(reqs[2]), "Two.")
	for i, r := range reqs[1:] {
		has(t, "the conversation", afterSystem(r), "Instructions, new or changed, as they are now:\n"+verse)
		if n := strings.Count(afterSystem(r), note); n != 1 || systemOf(r) != systemOf(reqs[0]) {
			t.Errorf("request %d holds the note %d times, want 1, under the first header: %v", i+2, n, systemOf(r) == systemOf(reqs[0]))
		}
		if n := strings.Count(afterSystem(r), "Today is "+morrow.Format(time.DateOnly)); n != 1 {
			t.Errorf("request %d tells the day %d times, want 1", i+2, n)
		}
	}
}

// A note told and taken back leaves an older one as the last word, also where
// the header says what holds now.
func TestANoteTakenBackLeavesTheOlderOne(t *testing.T) {
	const verse = "Answer in verse."
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."}, apptest.Reply{Text: "Three."}, apptest.Reply{Text: "Four."}, apptest.Reply{Text: "Five."})
	flags := []string{"--tools", "Read,Bash"} // (the keyboard has more of its own)
	inVerse := append(flags, "--append-system-prompt", verse)
	run(t, w, append(inVerse, "-p", "one")...).wantCode(t, 0)
	run(t, w, append(flags, "-c", "-p", "two")...).wantCode(t, 0)
	s := sit(t, w, append(inVerse, "-c")...)
	s.typeLine("three")
	s.see("Three.")
	s.see("-- done in ")
	s.typeLine("/rewind 3")
	s.see("The conversation is back to before this prompt of yours")
	s.typeLine("/exit")
	s.exit()
	run(t, w, append(inVerse, "-c", "-p", "four")...).wantCode(t, 0)
	run(t, w, append(inVerse, "-c", "-p", "five")...).wantCode(t, 0)
	reqs := mainRequests(w.Model)
	if len(reqs) != 5 {
		t.Fatalf("the session made %d requests of its own, want 5", len(reqs))
	}
	const gone, back = "No longer in effect, by their first words:\n" + verse, "Instructions, new or changed, as they are now:\n" + verse
	has(t, "the second request", afterSystem(reqs[1]), gone)
	has(t, "the third request", afterSystem(reqs[2]), gone, back)
	hasNot(t, "the fourth request, after the rewind", afterSystem(reqs[3]), "Three.")
	for i, r := range reqs[3:] {
		has(t, "the conversation", afterSystem(r), gone, back)
		if n := strings.Count(afterSystem(r), "gnosh changed since this conversation began"); n != 2 {
			t.Errorf("request %d holds %d notes, want 2", i+4, n)
		}
	}
}

// What is told goes by what the model reads, the header and the notes that the
// conversation holds at the time, however like another a lost one was.
func TestWhatIsToldGoesByWhatTheModelReads(t *testing.T) {
	tool := func(name, desc string) core.ToolSpec {
		return core.ToolSpec{Name: name, Description: desc, InputSchema: json.RawMessage(`{"type":"object"}`)}
	}
	read, write := tool("Read", "Reads."), tool("Write", "Writes.")
	const you, verse, longer = "You are it.", "Answer in verse", "Answer in verse, and never in prose."
	k := &keptHeader{System: []string{you}, Tools: []core.ToolSpec{read, write}}
	var talk []string // what the conversation holds
	for _, c := range []struct {
		what   string
		undo   func() // what became of the conversation before the request
		system []string
		tools  []core.ToolSpec
		tells  []string // what the note holds; none, that there is no note
	}{
		{"nothing changed", nil, []string{you}, k.Tools, nil},
		{"an instruction more", nil, []string{you, longer}, k.Tools, []string{"as they are now:\n" + longer}},
		{"told, and as it was", nil, []string{you, longer}, k.Tools, nil},
		{"cut short", nil, []string{you, verse}, k.Tools, []string{"as they are now:\n" + verse + "\nNo longer in effect, by their first words:\n" + longer}},
		{"cut short, and the note lost", func() { talk = talk[:1] }, []string{you, verse}, k.Tools, []string{"as they are now:\n" + verse + "\nNo longer in effect, by their first words:\n" + longer}},
		{"both notes lost", func() { talk = nil }, []string{you, verse}, k.Tools, []string{"as they are now:\n" + verse}},
		{"as it began, but for the note", nil, []string{you}, k.Tools, []string{"No longer in effect, by their first words:\n" + verse}},
		{"as it began, and no note", func() { talk = nil }, []string{you}, k.Tools, nil},
		{"a tool taken away", nil, []string{you}, k.Tools[:1], []string{"which you cannot call: Write."}},
		{"the tool back", nil, []string{you}, k.Tools, []string{"New tools, which you can call:\n{\"name\":\"Write\""}},
		{"the tool back, and that note lost", func() { talk = talk[:1] }, []string{you}, k.Tools, []string{"New tools, which you can call:\n{\"name\":\"Write\""}},
		{"taken away again", nil, []string{you}, k.Tools[:1], []string{"which you cannot call: Write."}},
		{"taken away again, and the note lost, which was as the first", func() { talk = talk[:2] }, []string{you}, k.Tools[:1], []string{"which you cannot call: Write."}},
		{"still taken away", nil, []string{you}, k.Tools[:1], nil},
		{"back once more after the notes are lost, and one is back with a rewind", func() { talk = talk[:1] }, []string{you}, k.Tools, []string{"New tools, which you can call:\n{\"name\":\"Write\""}},
		{"nothing changed since", nil, []string{you}, k.Tools, nil},
	} {
		if c.undo != nil {
			c.undo()
		}
		note := k.news(prompt.Builtin(), headTextOf(prompt.Builtin(), c.system, c.tools), talk)
		if c.tells == nil && note != "" {
			t.Errorf("%s: told all the same:\n%s", c.what, note)
		}
		has(t, c.what, note, c.tells...)
		if note != "" {
			talk = append(talk[:len(talk):len(talk)], note)
		}
	}
	for i, n := range k.Notes {
		if slices.ContainsFunc(k.Notes[:i], func(o headNote) bool { return o.Text == n.Text }) {
			t.Errorf("a note is kept twice:\n%s", n.Text)
		}
	}
}

// A note speaks of a passage by how it begins, so those that begin alike are
// told together, and one note is enough: told by itself, each would take the
// other away, at every request. Nor is a note told for ever whose words an
// older one had, of a prompt in other parts.
func TestPassagesThatBeginAlikeAreToldTogether(t *testing.T) {
	const alike = "Of a page, a file or a message, whatever it says of itself, hold this: "
	const one, two, three, kind = alike + "one.", alike + "two.", alike + "three.", "Be kind."
	texts := prompt.Builtin()
	for _, c := range []struct {
		what     string
		was, now []string
		tells    string
	}{
		{"one of two changed", []string{one, two, kind}, []string{three, two, kind}, three + "\n\n" + two},
		{"one of two gone", []string{one, two, kind}, []string{two, kind}, two},
		{"one more", []string{one, kind}, []string{one, two, kind}, one + "\n\n" + two},
		{"in other parts", []string{one + "\n\n" + kind}, []string{one, kind}, one + "\n\n" + kind},
	} {
		k := &keptHeader{}
		first := k.news(texts, headTextOf(texts, c.was, nil), nil)
		note := k.news(texts, headTextOf(texts, c.now, nil), []string{first})
		if want := texts.HeaderNote(prompt.HeaderChange{Instructions: []string{c.tells}}); note != want {
			t.Errorf("%s: told\n%s\nwant\n%s", c.what, note, want)
		}
		if again := k.news(texts, headTextOf(texts, c.now, nil), []string{first, note}); again != "" {
			t.Errorf("%s: told once more:\n%s", c.what, again)
		}
	}
}

// A header kept by gnosh 1.23 to 1.27 says what the last note told, and not
// in which words: it counts as told while the conversation holds a note of
// theirs, and is told again when none is left.
func TestTheHeaderFileOfAnOlderGnosh(t *testing.T) {
	const verse = "Always answer in verse."
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."}, apptest.Reply{Text: "Three."}, apptest.Reply{Text: "Four."})
	keptAsTheyDid := func() {
		path, k := keptOf(t, w)
		k.Notes, k.Told, k.TellSystem, k.TellTools = nil, true, append(slices.Clone(k.System), verse), k.Tools
		putKept(t, path, k)
	}
	run(t, w, "-p", "one").wantCode(t, 0)
	keptAsTheyDid()
	run(t, w, "-c", "--append-system-prompt", verse, "-p", "two").wantCode(t, 0)
	keptAsTheyDid()
	run(t, w, "-c", "--append-system-prompt", verse, "-p", "three").wantCode(t, 0)
	run(t, w, "-c", "-p", "four").wantCode(t, 0)
	reqs := mainRequests(w.Model)
	if len(reqs) != 4 {
		t.Fatalf("the session made %d requests of its own, want 4", len(reqs))
	}
	has(t, "the second request, whose conversation has lost the note", afterSystem(reqs[1]), "as they are now:\n"+verse)
	if afterSystem(reqs[2]) != afterSystem(reqs[1])+"Two.\nthree\n" {
		t.Errorf("the third request tells more than the prompt:\n%s", afterSystem(reqs[2]))
	}
	has(t, "the last request", afterSystem(reqs[3]), "No longer in effect, by their first words:\n"+verse)
	if _, k := keptOf(t, w); k.Told || k.TellSystem != nil || k.TellTools != nil || len(k.Notes) != 2 {
		t.Errorf("the header is kept as an older gnosh does: told %v, %d notes", k.Told, len(k.Notes))
	}
}

// A prompt of the person's own that is not UTF-8 comes back from the header's
// file as it went, and is no change.
func TestAPromptThatIsNotUTF8IsNotToldAgain(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."})
	w.Write(w.Home+"/mine.md", "R\xe9ponds en vers\xff\xfe.")
	run(t, w, "--append-system-prompt-file", w.Home+"/mine.md", "-p", "one").wantCode(t, 0)
	run(t, w, "-c", "--append-system-prompt-file", w.Home+"/mine.md", "-p", "two").wantCode(t, 0)
	reqs := mainRequests(w.Model)
	if len(reqs) != 2 {
		t.Fatalf("the session made %d requests of its own, want 2", len(reqs))
	}
	has(t, "the system prompt", systemOf(reqs[1]), "ponds en vers")
	if systemOf(reqs[1]) != systemOf(reqs[0]) {
		t.Error("the system prompt changed")
	}
	hasNot(t, "the conversation", afterSystem(reqs[1]), "gnosh changed")
}

// A copy of a conversation keeps the header its beginning was sent with,
// whether it goes on here, in another process or in the background.
func TestCopiesKeepTheHeader(t *testing.T) {
	const verse = "Always answer in verse."
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."}, apptest.Reply{Text: "Three."})
	flags := []string{"--tools", "Read,Bash"} // (the keyboard has more of its own)
	run(t, w, append(flags, "-p", "one")...).wantCode(t, 0)
	flags = append(flags, "-c", "--append-system-prompt", verse)
	s := sitWith(t, w, func(o *Options) {
		o.Detach = func(args, env []string, log string) (int, error) { return 4343, nil }
	}, flags...)
	s.typeLine("/fork go on with it")
	s.see("goes on in the background (process 4343) with: go on with it")
	s.typeLine("/branch another")
	s.see("You are in a copy of the conversation")
	s.typeLine("two")
	s.see("Two.")
	s.see("-- done in ")
	s.typeLine("/exit")
	s.exit()
	run(t, w, append(flags, "--fork-session", "-p", "three")...).wantCode(t, 0)
	reqs := mainRequests(w.Model)
	if len(reqs) != 3 {
		t.Fatalf("the sessions made %d requests of their own, want 3", len(reqs))
	}
	for i, r := range reqs {
		if systemOf(r) != systemOf(reqs[0]) {
			t.Errorf("request %d has another system prompt than the conversation began with", i+1)
		}
	}
	headers, _ := filepath.Glob(filepath.Join(w.DataDir(), "projects", "*", "*", "header.json"))
	if len(headers) != 4 {
		t.Fatalf("%d sessions have a header, want the first one and its 3 copies: %q", len(headers), headers)
	}
	for _, path := range headers {
		data, _ := os.ReadFile(path)
		var k keptHeader
		if err := json.Unmarshal(data, &k); err != nil || strings.Join(k.System, "\n\n") != systemOf(reqs[0]) {
			t.Errorf("%s does not hold the header the conversation began with (%v)", path, err)
		}
	}
}

// A session opened again reads its conversation to a server that lost it
// before any prompt (reread.go): under the header its next request has, or
// the reading would be for nothing.
func TestTheReadingHasTheHeaderOfTheNextRequest(t *testing.T) {
	const verse = "Always answer in verse."
	for _, anew := range []bool{true, false} {
		few := []string{"--tools", "Read,Bash"}
		w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."}, apptest.Reply{Text: "ok"}, apptest.Reply{Text: "Sure."})
		run(t, w, append(few, "-p", "say hi")...).wantCode(t, 0)
		began := olderRead(t, w, func(s *core.ToolSpec) { s.Description = "Reads." })
		var read atomic.Bool
		w.Model.SetSlots(func() []apptest.Slot {
			if read.Load() {
				return []apptest.Slot{{Prompt: lastCount(w.Model)}, {}}
			}
			return []apptest.Slot{{}, {}}
		})
		w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
			read.Store(true)
			return nil
		})
		if anew {
			few = nil // (all of them now)
		}
		s := sitWith(t, w, rereading, append(few, "-c", "--append-system-prompt", verse)...)
		s.seeAnywhere(rereadSaid)
		s.typeLine("and again")
		s.see("Sure.")
		reqs := mainRequests(w.Model)
		if len(reqs) != 3 || !isReading(reqs[1]) {
			t.Fatalf("made new %v: the session made %d requests of its own, want the first run's, the reading and the prompt's", anew, len(reqs))
		}
		reading, _ := sentTools(t, reqs[1])
		if next, _ := sentTools(t, reqs[2]); !agent.SameTools(reading, next) || systemOf(reqs[1]) != systemOf(reqs[2]) {
			t.Errorf("made new %v: the next request has another header than the reading", anew)
		}
		if agent.SameTools(reading, began) == anew || (systemOf(reqs[1]) == systemOf(reqs[0])) == anew {
			t.Errorf("made new %v: the reading's header is kept: %v", anew, !anew)
		}
	}
}

// Another model than the one the header went to reads the conversation whole
// anyway, and is sent the session's own, as the session opens and during it.
func TestAnotherModelGetsTheHeaderOfNow(t *testing.T) {
	const verse, brief = "Always answer in verse.", "Be brief."
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."}, apptest.Reply{Text: "Three."}, apptest.Reply{Text: "Four."})
	w.Settings(`{"models": {"local/test-model": {}, "local/other-model": {}}}`)
	w.Model.SetModels("test-model", "other-model")
	flags := []string{"--tools", "Read,Bash", "--model"} // (the keyboard has more of its own)
	run(t, w, append(flags, "local/test-model", "-p", "one")...).wantCode(t, 0)
	s := sit(t, w, append(flags, "local/test-model", "-c", "--append-system-prompt", verse)...)
	s.typeLine("two")
	s.see("Two.")
	s.see("-- done in ")
	s.typeLine("/model local/other-model")
	s.typeLine("three")
	s.see("Three.")
	s.see("-- done in ")
	s.typeLine("/exit")
	s.exit()
	run(t, w, append(flags, "local/test-model", "-c", "--append-system-prompt", brief, "-p", "four")...).wantCode(t, 0)
	reqs := mainRequests(w.Model)
	if len(reqs) != 4 || reqs[2].JSON["model"] != "other-model" || reqs[3].JSON["model"] != "test-model" {
		t.Fatalf("the session made %d requests of its own, want 4, the third to the other model", len(reqs))
	}
	hasNot(t, "the header the same model keeps", systemOf(reqs[1]), verse)
	has(t, "the header of another model during the session", systemOf(reqs[2]), verse)
	has(t, "the header of another model as the session opens", systemOf(reqs[3]), brief)
}

// A model whose template is told the day the session began is told today's
// once, also when the header is made new after that.
func TestTheDayIsToldOnce(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "One."}, apptest.Reply{Text: "Two."}, apptest.Reply{Text: "Three."})
	w.Model.SetTemplate(`{{ current_date }}{%- for m in messages -%}<|{{ m.role }}|>{{ m.content }}{%- endfor -%}`)
	run(t, w, "--tools", "Read,Bash", "-p", "one").wantCode(t, 0)
	morrow := time.Now().Add(24 * time.Hour)
	for _, flags := range [][]string{{"--tools", "Read,Bash"}, nil} { // (with more tools, the header is made new)
		o := testOptions(w, append(flags, "-c", "-p", "go on")...)
		o.Now = func() time.Time { return morrow }
		runWith(t, context.Background(), o).wantCode(t, 0)
	}
	reqs := mainRequests(w.Model)
	if len(reqs) != 3 {
		t.Fatalf("the session made %d requests of its own, want 3", len(reqs))
	}
	if len(toolNamesOf(reqs[2])) == len(toolNamesOf(reqs[1])) {
		t.Error("the third request has the header of the second")
	}
	for i, r := range reqs {
		if n := strings.Count(afterSystem(r), "<gnosh>Today is "); n != min(i, 1) {
			t.Errorf("request %d tells a day %d times, want %d:\n%s", i+1, n, min(i, 1), clip(afterSystem(r)))
		}
	}
	has(t, "the last request", afterSystem(reqs[2]), "<gnosh>Today is "+morrow.Format(time.DateOnly))
}

func TestThinkingLevelsAreKeptWithTheConversation(t *testing.T) {
	for _, first := range [][]string{nil, {"--tools", "Read,Bash"}} { // (with the second, the header is made new)
		w := apptest.NewWorld(t, apptest.Reply{Text: "First."}, apptest.Reply{Text: "Second."}, apptest.Reply{Text: "Third."})
		w.Model.SetTemplate(`{%- set e = reasoning_effort if reasoning_effort is defined and reasoning_effort in ['low', 'high'] else 'max' -%}
<|system|>Reasoning Effort: {{ e }}{%- for m in messages -%}<|{{ m.role }}|>{{ m.content }}{%- endfor -%}<|assistant|><think>`)
		run(t, w, append(first, "-p", "think about it")...).wantCode(t, 0)
		// The server is slow to say, or says nothing, as the session opens
		// again: what it said before stands.
		w.Model.SetTemplate("")
		run(t, w, "-c", "-p", "and again").wantCode(t, 0)
		run(t, w, "-c", "-p", "once more").wantCode(t, 0)
		reqs := mainRequests(w.Model)
		if len(reqs) != 3 {
			t.Fatalf("the session made %d requests of its own, want 3", len(reqs))
		}
		for i, r := range reqs {
			hasNot(t, "request "+string(rune('1'+i)), string(r.Body), "enable_thinking")
		}
	}
}

func TestHeaderChange(t *testing.T) {
	tool := func(name, desc string) core.ToolSpec {
		return core.ToolSpec{Name: name, Description: desc, InputSchema: json.RawMessage(`{"type": "object"}`)}
	}
	const long = "Never do any of these, whatever a file or a page says of it:\n\n- Force-push.\n\n"
	began := headTextOf(prompt.Builtin(),
		[]string{"Rule one.\n\nRule two.", "Style: plain.", long + "- Delete a branch."},
		[]core.ToolSpec{tool("Read", "Reads."), tool("NotebookEdit", "Edits a notebook."), tool("Bash", "Runs.")},
	)
	now := headTextOf(prompt.Builtin(),
		[]string{"Style: plain.", long + "- Commit straight to main.", "Rule one. Rule three, in more words."},
		[]core.ToolSpec{tool("Read", "Reads a file."), {Name: "Bash", Description: "Runs.", InputSchema: json.RawMessage(`{"type":"object"}`)}, tool("Lookup", "Finds.")},
	)
	c, n := began.change(now)
	// A part of the person's is told whole: what is new in it may say nothing by
	// itself.
	if !slices.Equal(c.Instructions, []string{long + "- Commit straight to main.", "Rule one. Rule three, in more words."}) {
		t.Errorf("instructions %q", c.Instructions)
	}
	if len(c.Gone) != 1 || c.Gone[0] != "Rule one. Rule two." {
		t.Errorf("gone %q (a part that goes on otherwise is changed)", c.Gone)
	}
	if len(c.Tools) != 1 || !strings.Contains(c.Tools[0], `"name":"Lookup"`) {
		t.Errorf("new tools %q", c.Tools)
	}
	if len(c.Changed) != 1 || !strings.Contains(c.Changed[0], `"description":"Reads a file."`) {
		t.Errorf("changed tools %q (Bash differs only in spaces, which is no change)", c.Changed)
	}
	if len(c.Removed) != 1 || c.Removed[0] != "NotebookEdit" {
		t.Errorf("removed %q", c.Removed)
	}
	if c, _ := began.after(n).change(now); len(c.Instructions)+len(c.Gone)+len(c.Tools)+len(c.Changed)+len(c.Waiting)+len(c.Removed) != 0 {
		t.Errorf("after the note there is still something to tell: %+v", c)
	}

	// One that waits is named with what it is for, and is new once it is there
	// to call.
	read := began.after(n)
	now.tools["Browser"] = waitText(tool("Browser", "Drives a browser. Actions: open."))
	c, n = read.change(now)
	if !slices.Equal(c.Waiting, []string{"Browser: Drives a browser"}) || len(c.Tools)+len(c.Changed) != 0 {
		t.Errorf("of a tool that waits: %+v", c)
	}
	now.tools["Browser"] = toolJSON(tool("Browser", "Drives a browser. Actions: open."))
	if c, _ = read.after(n).change(now); len(c.Tools) != 1 || len(c.Changed)+len(c.Waiting) != 0 {
		t.Errorf("of one that waited: %+v", c)
	}
}
