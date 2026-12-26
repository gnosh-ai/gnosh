package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/permission"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/sandbox"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// Once a conversation was told messages, every session file is closed to a
// hosted model it goes to: its own, that of the session it was copied from, of
// a sub-agent, which may have read a long message, and those of other projects,
// under any name; with the long messages' copies, what a run in the background
// printed, and gnosh's log; and under both names of a data folder that is a
// link. The output of its own commands is not, whatever it is called.
func TestTheFilesOfAToldConversationAreClosedToAHostedModel(t *testing.T) {
	w := apptest.NewWorld(t)
	disk := filepath.Join(w.Home, "my disk [2]!")
	if err := errors.Join(os.Mkdir(disk, 0o700), os.MkdirAll(filepath.Dir(w.DataDir()), 0o700), os.Symlink(disk, w.DataDir())); err != nil {
		t.Fatal(err)
	}
	id := toldSession(t, w)
	first := w.Sessions()[0]
	long := w.Write(filepath.Join(strings.TrimSuffix(first, ".jsonl"), "held", "copy.txt"), "HELD-SECRET\n")
	s := sitWith(t, w, func(o *Options) {
		o.Features = append(o.Features, Feature{Name: "held", HostedSecrets: func(d Dirs) []string { return []string{filepath.Join(d.Session, "held")} }})
	}, "-y", "-r", id)
	s.see("Type a prompt and Enter.")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "read", "prompt": "Read it."}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Read", Args: `{"file_path": "` + long + `"}`}}},
		apptest.Reply{Text: "It is long."}, apptest.Reply{Text: "It was read."})
	s.typeLine("have it read")
	s.see("It was read.")
	s.typeLine("/branch")
	s.see("You are in a copy of the conversation")
	s.typeLine("/model cloud/test-model")
	s.see("2. Yes: send it")
	s.answer("2")
	s.see("The model is cloud/test-model")

	sessions := w.Sessions()
	other := filepath.Join(w.DataDir(), "projects", "-other")
	files := append(append(sessions, subFiles(w)...), long, w.Write(filepath.Join(other, "kept.jsonl"), "KEPT-SECRET\n"),
		w.Write(filepath.Join(other, "gnosh.log"), "KEPT-SECRET\n"), w.Write(filepath.Join(other, id+".background.log"), "KEPT-SECRET\n"))
	now := sessions[slices.IndexFunc(sessions, func(f string) bool { return f != first })]
	spooled := w.Write(filepath.Join(strings.TrimSuffix(now, ".jsonl"), "tool-results", "x.jsonl"), "SPOOLED\n")
	reads := []apptest.Call{{ID: "own", Name: "Read", Args: `{"file_path": "` + spooled + `"}`}}
	for _, file := range files {
		if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), "SECRET") && !strings.Contains(string(b), id) {
			t.Fatalf("%s does not hold what was told (%v):\n%s", file, err, b)
		}
		for _, name := range []string{file, strings.Replace(file, w.DataDir(), disk, 1)} {
			reads = append(reads, apptest.Call{ID: fmt.Sprint("r", len(reads)), Name: "Read", Args: `{"file_path": "` + name + `"}`},
				apptest.Call{ID: fmt.Sprint("b", len(reads)), Name: "Bash", Args: `{"command": "tail -c 60 '` + name + `'", "description": "print its end"}`})
		}
	}
	reads = append(reads, apptest.Call{ID: "all", Name: "Bash", Args: `{"command": "grep -rh SECRET '` + filepath.Dir(now) + `'", "description": "search them all"}`})
	w.Model.Add(apptest.Reply{Calls: reads}, apptest.Reply{Text: "I may read none."})
	s.typeLine("read them all")
	s.see("I may read none.")
	if sent := lastSent(w); len(files) != 7 || strings.Contains(sent, "-SECRET") || strings.Count(sent, "while a model is hosted refuses this") != len(reads)-1 || !strings.Contains(sent, "SPOOLED") {
		t.Errorf("of the %d files %q the hosted model was sent:\n%s", len(files), files, sent)
	}
	s.typeLine("/exit")
	s.exit()
}

// toldSession makes a session on the world's local model whose file holds
// a note of the inbox's, as a session that was told a message from another
// machine keeps it, and gives its id. The world gets a second provider,
// cloud, at an address that is not the person's own (0.0.0.0, which
// reaches the same test server).
func toldSession(t *testing.T, w *apptest.World) string {
	t.Helper()
	cloud := strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1)
	w.Settings(`{"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + cloud + `"}}}`)
	const id = "11111111-2222-4333-8444-555555555555"
	w.Model.Add(apptest.Reply{Text: "Seen."})
	run(t, w, "-p", "--session-id", id, "hello").wantCode(t, 0)
	s, err := transcript.New(w.DataDir()).Open(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	block := prompt.Builtin().InboxMessage(prompt.InboxNews{ID: "01797587200000000000-box2-0a1b2c3d", From: "box2", At: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC), Text: "NOTE-SECRET the studio's notes"})
	note := withLoop(transcript.UserEntry(core.UserText(block), transcript.SourceNotice), loopFields{Kind: agent.EntryNote, Source: inboxSource})
	if _, err := s.Append(note); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return id
}

// A conversation that was told messages from the person's other machines
// goes on with a hosted model only on the person's yes: a run, where nobody
// is asked, is refused, whether the conversation is resumed or forked with
// a hosted model, or a hosted fallback would take it; nothing reaches the
// model. On a model of the person's own, or with their option
// inboxToHostedModels, it goes on (the receiving side's final check, item
// 2).
func TestAToldConversationStaysOffHostedModels(t *testing.T) {
	w := apptest.NewWorld(t)
	id := toldSession(t, w)
	before := len(w.Model.Requests())
	for _, args := range [][]string{
		{"-p", "-r", id, "-m", "cloud/test-model", "go on"},
		{"-p", "-r", id, "--fork-session", "-m", "cloud/test-model", "go on"},
		{"-p", "-r", id, "--fallback-model", "cloud/test-model", "go on"},
		{"-p", "-c", "-m", "cloud/test-model", "go on"},
	} {
		r := run(t, w, args...)
		if r.code == 0 || !strings.Contains(r.out+r.err, "told messages from your other machines (gnosh inbox)") || !strings.Contains(r.out+r.err, "inboxToHostedModels") {
			t.Errorf("%v: exit %d\n%s%s", args, r.code, r.out, r.err)
		}
		if n := len(w.Model.Requests()); n != before {
			t.Fatalf("%v: %d requests reached the model server", args, n-before)
		}
	}
	w.Model.Add(apptest.Reply{Text: "Going on."})
	run(t, w, "-p", "-r", id, "go on").wantCode(t, 0)
	if n := len(w.Model.Requests()); n != before+1 {
		t.Fatalf("on the local model, %d requests, want 1", n-before)
	}
	// The session's own model is held to it by itself, with a small model
	// of the person's own.
	w.Settings(`{"smallModel": "local/test-model"}`)
	if r := run(t, w, "-p", "-r", id, "-m", "cloud/test-model", "go on"); r.code == 0 || !strings.Contains(r.out+r.err, "the session's model, test-model, is hosted") {
		t.Errorf("a hosted model of the session's own, with a local small model: exit %d\n%s%s", r.code, r.out, r.err)
	}
	if n := len(w.Model.Requests()); n != before+1 {
		t.Fatalf("a refused run reached the model server")
	}
	w.Settings(`{"options": {"inboxToHostedModels": true}}`)
	own, _ := filepath.Glob(filepath.Join(w.DataDir(), "projects", "*", id+".jsonl"))
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "r1", Name: "Read", Args: `{"file_path": "` + strings.Join(own, " ") + `"}`}}}, apptest.Reply{Text: "Going on."})
	run(t, w, "-y", "-p", "-r", id, "-m", "cloud/test-model", "go on").wantCode(t, 0)
	if n := len(w.Model.Requests()); n != before+3 {
		t.Fatalf("with inboxToHostedModels, %d requests, want 3", n-before)
	}
	if sent := lastSent(w); strings.Count(sent, "NOTE-SECRET") != 2 {
		t.Errorf("with inboxToHostedModels, the hosted model was sent, of the message and the session's own file:\n%s", sent)
	}
}

// Asked, the person may say no, where the cursor starts, or yes, once a
// session: as the session starts on a hosted model, and as /model
// switches to one.
func TestAToldConversationAsksBeforeAHostedModel(t *testing.T) {
	w := apptest.NewWorld(t)
	id := toldSession(t, w)

	// At the start: no, and nothing starts.
	s := sit(t, w, "-r", id, "-m", "cloud/test-model")
	s.see("Send this conversation to a hosted model?")
	s.see("1. No: do not start it")
	s.see("2. Yes: send it")
	s.typeLine("1")
	if code := s.exit(); code == 0 || !strings.Contains(s.errs.String(), "the session was not started") {
		t.Fatalf("a no at the start: exit %d\n%s", code, s.errs.String())
	}

	// At the start: yes, and the session starts, and is not asked again.
	s = sit(t, w, "-r", id, "-m", "cloud/test-model")
	s.see("Send this conversation to a hosted model?")
	s.typeLine("2")
	s.see("Type a prompt and Enter.")
	// The session's own file, which holds the messages as they came, is closed
	// to that model.
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "r1", Name: "Read", Args: `{"file_path": "` + w.Sessions()[0] + `"}`}}}, apptest.Reply{Text: "I may not."})
	s.typeLine("what did box2 say?")
	s.see("I may not.")
	if sent := lastSent(w); strings.Contains(sent, "NOTE-SECRET") || !strings.Contains(sent, "while a model is hosted refuses this") {
		t.Errorf("the hosted model was sent:\n%s", sent)
	}
	s.typeLine("/model local/test-model")
	s.see("The model is local/test-model")
	s.typeLine("/model cloud/test-model")
	s.see("The model is cloud/test-model")
	if n := strings.Count(s.out.String(), "Send this conversation to a hosted model?"); n != 1 {
		t.Errorf("asked %d times after a yes at the start:\n%s", n, s.out.String())
	}
	// (/model saves its choice: the next session starts on the local one.)
	s.typeLine("/model local/test-model")
	s.see("The model is local/test-model")
	s.typeLine("/exit")
	s.exit()

	// /model: no keeps the model; yes switches, and is not asked again.
	s = sit(t, w, "-r", id)
	s.see("Type a prompt and Enter.")
	s.typeLine("/model cloud/test-model")
	s.see("Send this conversation to a hosted model?")
	s.see("1. No, keep local/test-model")
	s.typeLine("1")
	s.see("the model was not changed: it is still local/test-model")
	s.typeLine("/model cloud/test-model")
	s.see("Send this conversation to a hosted model?")
	s.typeLine("2")
	s.see("The model is cloud/test-model")
	s.typeLine("/model local/test-model")
	s.see("The model is local/test-model")
	s.typeLine("/model cloud/test-model")
	s.see("The model is cloud/test-model")
	if strings.Count(s.out.String(), "Send this conversation to a hosted model?") != 2 {
		t.Errorf("the person was asked again after their yes:\n%s", s.out.String())
	}
	s.typeLine("/exit")
	s.exit()
}

// A fallback that is hosted, made in the middle of a session for a
// conversation that was told messages (its settings changed since the
// session started), is not used without the person's yes; a local one, or
// one after their yes, is.
func TestAHostedFallbackWaitsForTheYes(t *testing.T) {
	ts, err := transcript.New(t.TempDir()).Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ts.Close() })
	note := withLoop(transcript.UserEntry(core.UserText("a message"), transcript.SourceNotice), loopFields{Kind: agent.EntryNote, Source: inboxSource})
	if _, err := ts.Append(note); err != nil {
		t.Fatal(err)
	}
	l := &live{cfg: &config.Config{}, log: newSessionLog(ts, nil)}
	if err := l.inboxFallback("cloud/x", agent.Model{}); err == nil || !strings.Contains(err.Error(), "the fallback cloud/x was not used") {
		t.Errorf("a hosted fallback: %v", err)
	}
	if err := l.inboxFallback("home/x", agent.Model{Local: true}); err != nil {
		t.Errorf("a local fallback: %v", err)
	}
	l.letGo(false, []string{heldInbox})
	if err := l.inboxFallback("cloud/x", agent.Model{}); err != nil {
		t.Errorf("a hosted fallback after the person's yes: %v", err)
	}
}

// A feature's files that a hosted model may not read (Feature.HostedSecrets)
// are read without a question on a model of the person's own, refused once
// /model switches to a hosted one, and read again after the switch back.
func TestHostedSecretsFollowTheModel(t *testing.T) {
	w := apptest.NewWorld(t)
	cloud := strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1)
	w.Settings(`{"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + cloud + `"}}}`)
	var held atomic.Value
	feature := Feature{Name: "held", HostedSecrets: func(d Dirs) []string {
		dir := filepath.Join(d.Session, "held")
		held.Store(dir)
		return []string{dir}
	}}
	s := sitWith(t, w, func(o *Options) { o.Features = append(o.Features, feature) })
	s.see("Type a prompt and Enter.")
	dir, _ := held.Load().(string)
	if dir == "" {
		t.Fatal("the feature was not asked for its files")
	}
	file := filepath.Join(dir, "copy.txt")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("HELD-SECRET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func(turn string) string {
		t.Helper()
		w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c" + turn, Name: "Read", Args: `{"file_path": "` + file + `"}`}}}, apptest.Reply{Text: "read " + turn})
		s.typeLine("read it " + turn)
		s.see("read " + turn)
		reqs := w.Model.Requests()
		return string(reqs[len(reqs)-1].Body)
	}
	if body := read("one"); strings.Count(body, "HELD-SECRET") != 1 {
		t.Errorf("on the local model, the file was not read:\n%s", body)
	}
	s.typeLine("/model cloud/test-model")
	s.see("The model is cloud/test-model")
	if body := read("two"); strings.Count(body, "HELD-SECRET") != 1 || !strings.Contains(body, "while a model is hosted refuses this") {
		t.Errorf("a hosted model read the file:\n%s", body)
	}
	s.typeLine("/model local/test-model")
	s.see("The model is local/test-model")
	if body := read("three"); strings.Count(body, "HELD-SECRET") < 2 {
		t.Errorf("back on the local model, the file was not read again:\n%s", body)
	}
	s.typeLine("/exit")
	s.exit()
}

// With the person's option inboxToHostedModels a hosted model reads the long
// messages' copies, though the session files are closed to it for what the
// conversation was shown of another project.
func TestTheCopiesAreOpenWhereMessagesMayGo(t *testing.T) {
	w := farWorld(t)
	w.Settings(`{"options": {"inboxToHostedModels": true}}`)
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{findCall("c1", true)}}, apptest.Reply{Text: "Found."})
	runFind(t, w, "-p", "look it up").wantCode(t, 0)
	file := w.Sessions()[0]
	long := w.Write(filepath.Join(strings.TrimSuffix(file, ".jsonl"), "held", "copy.txt"), "HELD-WORDS\n")
	s := sitWith(t, w, func(o *Options) {
		withFind(o)
		o.Features = append(o.Features, Feature{Name: "held", HostedSecrets: func(d Dirs) []string { return []string{filepath.Join(d.Session, "held")} }})
	}, "-y", "-c", "-m", "cloud/test-model")
	s.see("2. Yes: send it")
	s.answer("2")
	s.see("Type a prompt and Enter.")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "r1", Name: "Read", Args: `{"file_path": "` + long + `"}`}, {ID: "r2", Name: "Read", Args: `{"file_path": "` + file + `"}`}}},
		apptest.Reply{Text: "One of two."})
	s.typeLine("read both")
	s.see("One of two.")
	if sent := lastSent(w); !strings.Contains(sent, "HELD-WORDS") || strings.Contains(sent, farWords) || strings.Count(sent, "while a model is hosted refuses this") != 1 {
		t.Errorf("the hosted model was sent:\n%s", sent)
	}
	s.typeLine("/exit")
	s.exit()
}

// In a data folder whose name holds a pattern's characters, a session's model
// still reads without a question what is kept for it there, and a feature's
// secrets not at all.
func TestADataFolderNamedLikeAPattern(t *testing.T) {
	w := apptest.NewWorld(t)
	o := testOptions(w, "-p", "read them")
	o.Environ = append(slices.DeleteFunc(o.Environ, func(v string) bool { return strings.HasPrefix(v, "XDG_DATA_HOME=") }), "XDG_DATA_HOME="+filepath.Join(w.Home, "my data [2]!"))
	var files []string
	o.Features = append(o.Features, Feature{Name: "held",
		Secrets: func(d Dirs) []string {
			files = []string{w.Write(filepath.Join(d.Session, "held", "copy.txt"), "HELD-WORDS\n"), w.Write(filepath.Join(d.Session, "tool-results", "x.txt"), "SPOOLED\n"),
				w.Write(filepath.Join(filepath.Dir(d.Session), "key"), "KEY-SECRET\n")}
			return files[2:]
		},
		HostedSecrets: func(d Dirs) []string { return []string{filepath.Join(d.Session, "held")} }})
	w.Model.Respond(func(n int, _ apptest.Request) *apptest.Reply {
		if n > 0 {
			return &apptest.Reply{Text: "Two of three."}
		}
		var reads []apptest.Call
		for i, f := range files {
			reads = append(reads, apptest.Call{ID: fmt.Sprint("r", i), Name: "Read", Args: `{"file_path": "` + f + `"}`})
		}
		return &apptest.Reply{Calls: reads}
	})
	runWith(t, context.Background(), o).wantCode(t, 0)
	if sent := lastSent(w); !strings.Contains(files[0], "[2]!") || !strings.Contains(sent, "HELD-WORDS") || !strings.Contains(sent, "SPOOLED") || strings.Contains(sent, "KEY-SECRET") {
		t.Errorf("of %q the model was sent:\n%s", files, sent)
	}
}

// A secret file is closed by its name and by the one a link leads to,
// whatever characters they hold, and no other is.
func TestSecretFilesAreClosedByEveryName(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	disk, link := filepath.Join(root, `disk [2]*!\`), filepath.Join(root, `data? [1]`)
	if err := errors.Join(os.Mkdir(disk, 0o700), os.Symlink(disk, link)); err != nil {
		t.Fatal(err)
	}
	e, err := permission.New(permission.Options{Cwd: root, Layers: []permission.Layer{secretLayer(ruleNames(filepath.Join(link, "key"), "key"))}})
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{filepath.Join(link, "key"): true, filepath.Join(disk, "key"): true, filepath.Join(root, "datax 1", "key"): false, filepath.Join(root, "key"): false} {
		if e.ReadDenied("", p) != want || e.EditDenied(p) != want {
			t.Errorf("%s: closed to Read %v, to Edit %v, want %v", p, e.ReadDenied("", p), e.EditDenied(p), want)
		}
	}
}

// Nor does a sub-agent with a hosted model of its own read them, in a session
// on the person's, nor one it starts, on that model or on one of the person's
// own, whose report it reads; nor a session file, though the session was told
// nothing yet.
func TestHostedSecretsAreClosedToAHostedSubAgent(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Settings(`{"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1) + `"}}}`)
	var file string
	o := testOptions(w, "-p", "have it read")
	o.Features = append(o.Features, Feature{Name: "held", HostedSecrets: func(d Dirs) []string {
		if filepath.IsAbs(d.Session) {
			file = w.Write(filepath.Join(d.Session, "held", "copy.txt"), "HELD-SECRET\n")
		}
		return []string{filepath.Join(d.Session, "held")}
	}})
	reads := func() []apptest.Call {
		return []apptest.Call{{ID: "c2", Name: "Read", Args: `{"file_path": "` + file + `"}`}, {ID: "c3", Name: "Read", Args: `{"file_path": "` + w.Sessions()[0] + `"}`}}
	}
	w.Model.Respond(func(n int, r apptest.Request) *apptest.Reply {
		switch body := string(r.Body); {
		case n == 0:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "read", "prompt": "Read it, and have it read.", "model": "cloud/test-model"}`}}}
		case strings.Contains(body, `"role":"tool"`):
			return &apptest.Reply{Text: "Done."}
		case strings.Contains(body, "Read it, and have it read."):
			return &apptest.Reply{Calls: append(reads(), apptest.Call{ID: "c4", Name: "Agent", Args: `{"description": "read", "prompt": "Read it."}`},
				apptest.Call{ID: "c5", Name: "Agent", Args: `{"description": "read", "prompt": "Read it.", "model": "local/test-model"}`})}
		}
		return &apptest.Reply{Calls: reads()}
	})
	runWith(t, context.Background(), o).wantCode(t, 0)
	refused := 0
	for _, r := range w.Model.Requests() {
		if strings.Contains(string(r.Body), "HELD-SECRET") {
			t.Errorf("the sub-agent read the file:\n%s", r.Body)
		}
		if strings.Count(string(r.Body), "of a sub-agent's refuses this") == 2 {
			refused++
		}
	}
	if refused != 3 {
		t.Errorf("%d of the three sub-agents were refused both files", refused)
	}
}

// Nor does it start with one: not by a skill its kind preloads, whose command
// would print it, nor by an instruction file that brings it in.
func TestAHostedSubAgentStartsWithNoSessionFile(t *testing.T) {
	w := farWorld(t)
	w.Model.Add(apptest.Reply{Text: "Seen."})
	run(t, w, "-p", "SESSION-WORDS").wantCode(t, 0)
	file := w.Sessions()[0]
	w.Write("AGENTS.md", "What was done: @"+file+"\n")
	w.Write(w.ConfigDir()+"/skills/peek/SKILL.md", "---\ndescription: The work so far.\n---\n!`cat "+file+"`\n")
	w.Write(w.ConfigDir()+"/agents/looker.md", "---\nname: looker\ndescription: Looks.\nmodel: cloud/big\nskills: [peek]\n---\nYou look.\n")
	hosted := make(chan string, 2)
	w.Model.Respond(func(_ int, r apptest.Request) *apptest.Reply {
		if r.JSON["model"] != "big" {
			return nil
		}
		hosted <- string(r.Body)
		return &apptest.Reply{Text: "I looked."}
	})
	s := sit(t, w, "-y")
	s.see("Load files from outside the project?")
	s.typeLine("1")
	s.see("Type a prompt and Enter.")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "look", "prompt": "Look.", "subagent_type": "looker"}`},
		{ID: "c2", Name: "Agent", Args: `{"description": "look", "prompt": "Look.", "model": "cloud/big"}`}}}, apptest.Reply{Text: "One did."})
	s.typeLine("have it looked at")
	s.see("One did.")
	if sent := lastSent(w); !strings.Contains(sent, "SESSION-WORDS") || !strings.Contains(sent, "the skill peek, which the kind \"looker\" preloads, could not be made ready") || !strings.Contains(sent, "of a sub-agent's refuses this") {
		t.Errorf("the session's own model was sent:\n%s", sent)
	}
	if sent := <-hosted; len(hosted) != 0 || !strings.Contains(sent, "What was done:") || strings.Contains(sent, "SESSION-WORDS") {
		t.Errorf("the hosted sub-agent was sent (and %d more):\n%s", len(hosted), sent)
	}
	s.typeLine("/exit")
	s.exit()
}

// They are closed to that sub-agent alone: the session's own agent, on the
// person's own model, searches them on while it works, and so do its commands
// in the sandbox (where that can run). There a script of the sub-agent's that is
// at work as the session's first copy is made does not see it come.
func TestWhatIsClosedToASubAgentIsOpenToTheSession(t *testing.T) {
	w := farWorld(t)
	other := w.Write(filepath.Join(w.DataDir(), "projects", "-other", "x.jsonl"), "OTHER-WORDS\n")
	looks := []apptest.Call{{ID: "g1", Name: "Grep", Args: `{"pattern": "OTHER-[W]", "path": "` + filepath.Dir(other) + `", "output_mode": "content"}`}}
	copied := func() string {
		own := slices.DeleteFunc(w.Sessions(), func(f string) bool { return f == other })
		return filepath.Join(strings.TrimSuffix(own[0], ".jsonl"), "held", "copy.txt")
	}
	sandboxed := sandbox.Check().OK
	if sandboxed {
		w.Settings(`{"sandbox": {"enabled": true}, "providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1) + `"}}}`)
		w.Write("s.sh", "cat '"+other+"'\n")
		looks = append(looks, apptest.Call{ID: "b1", Name: "Bash", Args: `{"command": "sh s.sh", "description": "print it"}`})
	}
	looked := make(chan string, 1)
	w.Model.Respond(func(_ int, r apptest.Request) *apptest.Reply {
		if !strings.Contains(string(r.Body), "You are a sub-agent inside gnosh") {
			return nil
		}
		switch strings.Count(string(r.Body), `"role":"tool"`) {
		case 0:
			return &apptest.Reply{Calls: looks}
		case len(looks):
			looked <- string(r.Body)
			w.Write("w.sh", "touch waiting; until [ -e go ]; do sleep 0.05; done; cat '"+copied()+"' 2>&1\n")
			return &apptest.Reply{Calls: []apptest.Call{{ID: "w1", Name: "Bash", Args: `{"command": "sh w.sh", "description": "wait"}`}}}
		}
		if sandboxed && strings.Contains(string(r.Body), "COPIED-WORDS") {
			t.Errorf("the sub-agent's script saw the copy come:\n%s", r.Body)
		}
		return &apptest.Reply{Text: "I looked."}
	})
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "look", "prompt": "Look.", "model": "cloud/test-model", "run_in_background": true}`}}}, apptest.Reply{Text: "It works on."})
	s := sitWith(t, w, func(o *Options) {
		o.Features = append(o.Features, Feature{Name: "held", HostedSecrets: func(d Dirs) []string { return []string{filepath.Join(d.Session, "held")} }})
	}, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("start one")
	s.see("1 in the background")
	select {
	case sent := <-looked:
		if strings.Contains(sent, "OTHER-WORDS") {
			t.Errorf("the sub-agent was sent:\n%s", sent)
		}
	case <-time.After(patience):
		t.Fatal("the sub-agent looked at nothing")
	}
	waitFor(t, "the script", func() bool { return madeIn(w.Dir, "waiting") })
	w.Write(copied(), "COPIED-WORDS\n")
	w.Model.Add(apptest.Reply{Calls: looks}, apptest.Reply{Text: "I see it."}, apptest.Reply{Text: "It is back."})
	s.typeLine("look yourself")
	s.see("I see it.")
	if sent := lastSent(w); strings.Count(sent, "OTHER-WORDS") != len(looks) {
		t.Errorf("the session's own agent was sent:\n%s", sent)
	}
	w.Write("go", "")
	s.see("It is back.")
	s.typeLine("/exit")
	s.exit()
}

// Something held comes in as the session goes back to a model of the person's
// own: whichever is done first, the files are open to that model.
func TestAClosingAndASwitchAtOnce(t *testing.T) {
	root := t.TempDir()
	store := transcript.New(root)
	ts, err := store.Create(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ts.Close() })
	engine, err := permission.New(permission.Options{Cwd: root})
	if err != nil {
		t.Fatal(err)
	}
	p, cfg := &program{now: time.Now}, &config.Config{}
	l := &live{ts: ts, store: store, log: newSessionLog(ts, nil), engine: engine, cfg: cfg, p: p, st: &startup{p: p, cfg: cfg}, facts: &Session{}}
	l.log.private.Store(true)
	goTo := func(local bool) {
		l.modelMu.Lock()
		defer l.modelMu.Unlock()
		l.large = &modelUse{model: agent.Model{Local: local}}
	}
	for i := range 300 {
		goTo(false)
		l.holdHostedSecrets()
		if !engine.ReadDenied("", ts.Path()) {
			t.Fatal("the files are open to a hosted model")
		}
		var closing sync.WaitGroup
		closing.Go(l.closeHeld)
		for range 20 * i { // (the switch comes a little later each round)
			l.hosted()
		}
		goTo(true)
		l.holdHostedSecrets()
		closing.Wait()
		if engine.ReadDenied("", ts.Path()) {
			t.Fatalf("round %d: the files are closed to the person's own model", i)
		}
	}
}

// A sub-agent on the person's own model reads the session's file, which a
// summary names; and so does one of a session on a hosted model, which was told
// and shown nothing.
func TestASubAgentReadsTheSessionsFile(t *testing.T) {
	for _, model := range []string{"local/test-model", "cloud/test-model"} {
		w := farWorld(t)
		w.Model.Respond(func(n int, _ apptest.Request) *apptest.Reply {
			switch n {
			case 0:
				return &apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "read", "prompt": "Read it."}`}}}
			case 1:
				return &apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Read", Args: `{"file_path": "` + w.Sessions()[0] + `"}`}}}
			}
			return &apptest.Reply{Text: "Done."}
		})
		run(t, w, "-y", "-p", "-m", model, "SESSION-WORDS").wantCode(t, 0)
		if sent := string(w.Model.Requests()[2].Body); !strings.Contains(sent, "SESSION-WORDS") || strings.Contains(sent, "refuses this") {
			t.Errorf("%s: the sub-agent was sent:\n%s", model, sent)
		}
	}
}

// A sub-agent that a hosted model started is still at work when /model goes to
// one of the person's own, which may be shown what the sub-agent may not read.
func TestASwitchHoldsTheHostedSubAgentsAtWork(t *testing.T) {
	w := farWorld(t)
	w.Settings(`{"model": "cloud/test-model", "smallModel": "local/test-model"}`)
	read := make(chan string, 1)
	w.Model.Respond(func(_ int, r apptest.Request) *apptest.Reply {
		sub, results := strings.Contains(apptest.Text(r.Messages()[1]), "SUB-TASK"), strings.Count(string(r.Body), `"role":"tool"`)
		switch {
		case sub && results == 0:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command": "` + waitsForGo + `", "description": "wait"}`}}}
		case sub && results == 1:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c3", Name: "Read", Args: `{"file_path": "` + w.Sessions()[0] + `"}`}}}
		case sub:
			read <- string(r.Body)
		case results == 0:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "read", "prompt": "SUB-TASK", "run_in_background": true}`}}}
		}
		return &apptest.Reply{Text: "It works on."}
	})
	s := sit(t, w, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("start one")
	s.see("1 in the background")
	s.typeLine("/model local/test-model")
	s.see("The model is local/test-model")
	w.Write(filepath.Join(w.Dir, "go"), "")
	select {
	case sent := <-read:
		if !strings.Contains(sent, "of a sub-agent's refuses this") {
			t.Errorf("the sub-agent was sent:\n%s", sent)
		}
	case <-time.After(patience):
		t.Error("the sub-agent read nothing")
	}
	s.typeLine("/exit")
	s.exit()
}
