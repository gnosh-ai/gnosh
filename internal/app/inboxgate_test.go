package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/prompt"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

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
	w.Model.Add(apptest.Reply{Text: "Going on."})
	run(t, w, "-p", "-r", id, "-m", "cloud/test-model", "go on").wantCode(t, 0)
	if n := len(w.Model.Requests()); n != before+2 {
		t.Fatalf("with inboxToHostedModels, %d requests, want 2", n-before)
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
	l := &live{cfg: &config.Config{}, ts: ts}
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

// Nor does a sub-agent with a hosted model of its own read them, in a session
// on the person's.
func TestHostedSecretsAreClosedToAHostedSubAgent(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Settings(`{"providers": {"cloud": {"type": "llamacpp", "baseUrl": "` + strings.Replace(w.Model.URL, "127.0.0.1", "0.0.0.0", 1) + `"}}}`)
	var file string
	o := testOptions(w, "-p", "have it read")
	o.Features = append(o.Features, Feature{Name: "held", HostedSecrets: func(d Dirs) []string {
		file = w.Write(filepath.Join(d.Session, "held", "copy.txt"), "HELD-SECRET\n")
		return []string{filepath.Dir(file)}
	}})
	var mu sync.Mutex
	n := 0
	w.Model.Respond(func(int, apptest.Request) *apptest.Reply {
		mu.Lock()
		defer mu.Unlock()
		n++
		switch n {
		case 1:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "read", "prompt": "Read it.", "model": "cloud/test-model"}`}}}
		case 2:
			return &apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Read", Args: `{"file_path": "` + file + `"}`}}}
		}
		return &apptest.Reply{Text: "Done."}
	})
	runWith(t, context.Background(), o).wantCode(t, 0)
	refused := false
	for _, r := range w.Model.Requests() {
		if strings.Contains(string(r.Body), "HELD-SECRET") {
			t.Errorf("the sub-agent read the file:\n%s", r.Body)
		}
		refused = refused || strings.Contains(string(r.Body), "of a sub-agent's refuses this")
	}
	if !refused {
		t.Error("the sub-agent was not refused the file")
	}
}
