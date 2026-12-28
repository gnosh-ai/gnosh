package memjoin

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	gnovmtools "github.com/gnosh-ai/gnosh/internal/gnovm/tools"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

const token = "tok-live-8842-zebra"

// holders lists the files under dir that hold text, by path relative to
// dir.
func holders(t *testing.T, dir, text string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(data), text) {
			rel, _ := filepath.Rel(dir, path)
			out = append(out, rel)
		}
		return nil
	})
	return out
}

// An erasure, end to end. A secret was kept in mem by mistake in one
// session, and another session was told it in its digest. The person
// redacts it with /mem: mem forgets it, gnosh's own copy in the other
// session's file is written again without it, and the session whose
// visible messages still hold it is named. Nothing of the erasure is
// logged or stored.
func TestErasureScrubsTheDigestInAnotherSessionsFile(t *testing.T) {
	w := newWorld(t)

	// The first session keeps the secret: the call that kept it is a
	// message the person saw.
	w.script.add(
		reply(memCall("c1", `mem.Fact("deploy/token", "deploy with `+token+`")`)),
		says("Kept."),
	)
	w.run("-y", "-p", "keep the deploy token").wantCode(t, 0)

	// The call that kept it is in the first session's file and in mem,
	// and not in gnosh's log: what gnovm_run is given and what it answers
	// is kept out of the log, because no erasure could take it out again.
	// The log still says that the tool was called.
	logs, _ := filepath.Glob(filepath.Join(w.DataDir(), "projects", "*", "gnosh.log"))
	if len(logs) != 1 {
		t.Fatalf("the project's logs: %v", logs)
	}
	logged, _ := os.ReadFile(logs[0])
	has(t, "the log", string(logged), "gnovm_run")
	hasNot(t, "the log", string(logged), token, "deploy/token", "mem.Fact")

	// The second session is told it with its first prompt.
	w.script.add(says("Hello."))
	w.run("-p", "hello there").wantCode(t, 0)
	sessions := w.Sessions()
	if len(sessions) != 2 {
		t.Fatalf("session files: %v", sessions)
	}
	one, two := sessions[0], sessions[1]
	reqs := w.script.requests()
	has(t, "the second session's first prompt", lastUser(t, reqs[len(reqs)-1]), "<mem>", "`deploy/token` = deploy with "+token)
	if data, _ := os.ReadFile(two); !strings.Contains(string(data), token) {
		t.Fatalf("the second session's file does not hold the digest's text")
	}

	// The person redacts it, in a third session.
	r := w.run("-p", "/mem redact "+token)
	r.wantCode(t, 0)
	has(t, "what /mem redact says", r.out,
		"what you saw of it is still in 1 session(s), \"keep the deploy token\", and reaches the model again in them: start a new session, or delete those")
	hasNot(t, "what /mem redact says", r.out+r.err, token)

	// The second session's file no longer holds it, and still reads as
	// the conversation it was.
	data, _ := os.ReadFile(two)
	if strings.Contains(string(data), token) {
		t.Errorf("the second session's file still holds the secret")
	}
	has(t, "the second session's file", string(data), "`deploy/token` = deploy with (redacted)", "hello there")
	s := w.session(two)
	if warn := s.Warnings(); len(warn) != 0 {
		t.Errorf("the redacted session's file needed mending: %v", warn)
	}
	msgs, _ := s.View(transcript.ViewOptions{})
	if err := transcript.Check(msgs); err != nil {
		t.Errorf("the redacted session does not hold a conversation a provider accepts: %v", err)
	}

	// The secret stands in one place only: the first session's file,
	// where the person saw it. Not in mem, not in the log, which holds
	// neither the call that kept it nor what was typed after /mem
	// redact, and not in a leftover of the rewrite.
	for _, name := range holders(t, w.Root, token) {
		if filepath.Join(w.Root, name) != one {
			t.Errorf("%s holds the secret after the redaction", name)
		}
	}

	// The second session, taken up again, sends the model the digest
	// without the secret.
	w.script.add(says("Hello again."))
	id := strings.TrimSuffix(filepath.Base(two), ".jsonl")
	w.run("-r", id, "-p", "and again").wantCode(t, 0)
	reqs = w.script.requests()
	body := string(reqs[len(reqs)-1].Body)
	hasNot(t, "the request of the scrubbed session", body, token)
	has(t, "the request of the scrubbed session", body, "deploy with (redacted)")

	// Typing the same again finds nothing left in mem, and says so
	// without repeating the secret.
	r = w.run("-p", "/mem redact "+token)
	hasNot(t, "the second /mem redact", r.out+r.err, token)
	w.script.done()
}

// The agent's own erasure is followed the same way, and the person is
// told where the secret is still shown.
func TestAgentRedactIsFollowed(t *testing.T) {
	w := newWorld(t,
		reply(memCall("c1", `mem.Fact("deploy/token", "deploy with `+token+`")`)),
		says("Kept."),
	)
	w.run("-y", "-p", "keep the deploy token").wantCode(t, 0)
	w.script.add(says("Hello."))
	w.run("-p", "hello there").wantCode(t, 0)
	two := w.Sessions()[1]

	w.script.add(
		reply(memCall("c2", `mem.Redact("`+token+`")`)),
		says("Redacted."),
	)
	r := w.run("-y", "-p", "that token should not be in mem: take it out")
	r.wantCode(t, 0)
	has(t, "stderr", r.err, "what you saw of it is still in 2 session(s), \"keep the deploy token\", \"that token should not be in mem: take it out\", and reaches the model again in them")
	if data, _ := os.ReadFile(two); strings.Contains(string(data), token) {
		t.Errorf("the session that was told the secret in its digest still holds it in its file")
	}
	w.script.done()
}

// What an erasure does to each kind of entry: gnosh's own copies lose the
// text, what the person saw keeps it, and a session's binding and task
// list follow a rename.
func TestScrubberEdit(t *testing.T) {
	e := gnovm.MemErasure{
		Texts:   map[string]string{token: "(redacted)", "ship the release on friday": "(forgotten)"},
		Names:   []string{"old-fact"},
		Renamed: map[string]string{"deploy-" + "secret": "forgotten-1"},
	}
	sc := &scrubber{e: e}
	hidden := transcript.UserEntry(coreText("<mem>\n- `old-fact` = something\nfacts: the token is "+token+"\n</mem>"), transcript.SourceNotice)
	if !sc.edit(&hidden) {
		t.Fatalf("a hidden part that holds the secret was not changed")
	}
	if got := hidden.Message.Text(); got != "<mem>\nfacts: the token is (redacted)\n</mem>" {
		t.Errorf("the hidden part after the erasure: %q", got)
	}

	typed := transcript.PromptEntry("the token is " + token)
	if sc.edit(&typed) || !strings.Contains(typed.Message.Text(), token) {
		t.Errorf("what the person typed was changed")
	}
	if !sc.shown {
		t.Errorf("a secret in a visible message was not noted")
	}

	summary := transcript.SummaryEntry("We agreed to ship the release on friday.", "")
	if !sc.edit(&summary) || summary.Summary != "We agreed to (forgotten)." {
		t.Errorf("the summary after the erasure: %q", summary.Summary)
	}

	binding := transcript.MetaEntry(metaGoal, encodeGoal(gnovm.GoalBinding{Condition: "use " + token, Name: "deploy-secret", Title: "use " + token, Verdict: "it says " + token}))
	if !sc.edit(&binding) {
		t.Fatalf("a binding that holds the secret was not changed")
	}
	if strings.Contains(binding.Value, token) || !strings.Contains(binding.Value, `"name":"forgotten-1"`) || !strings.Contains(binding.Value, `"condition":"use (redacted)"`) {
		t.Errorf("the binding after the erasure: %s", binding.Value)
	}

	list := []gnovmtools.TaskLine{
		{Title: "ship the release on friday", AtWork: "ship the release on friday"},
		{Title: "tag it", AtWork: "tag it", State: gnovmtools.LineWorking},
	}
	tasks := transcript.MetaEntry(metaTasks, encodeTasks(list))
	if !sc.edit(&tasks) || tasks.Value != encodeTasks(list[1:]) {
		t.Errorf("the task list after the erasure: %s", tasks.Value)
	}
	// A list kept in a shape this build does not read loses the erased
	// text all the same.
	other := transcript.MetaEntry(metaTasks, `[{"words":"we ship the release on friday","where":"waiting"},{"words":"tag it"}]`)
	if !sc.edit(&other) || other.Value != `[{"where":"waiting","words":"we (forgotten)"},{"words":"tag it"}]` {
		t.Errorf("a task list of another shape after the erasure: %s", other.Value)
	}

	frame := transcript.PopEntry("deploy-secret/rotate", "rotate "+token, "rotated "+token, "c1")
	if !sc.edit(&frame) || frame.Frame != "forgotten-1/rotate" || frame.Label != "rotate (redacted)" || frame.Result != "rotated (redacted)" {
		t.Errorf("the frame entry after the erasure: %+v", frame)
	}

	foreign := transcript.MetaEntry("model", "a model named "+token)
	if sc.edit(&foreign) {
		t.Errorf("a note that is not the join's own was changed")
	}

	// A line gnosh said for itself about mem is a copy of mem's text, kept
	// under the loop's own key. Its text loses what was erased, and the
	// loop's other fields stay as they were, whatever was erased.
	said := func(src, text string) transcript.Entry {
		raw, err := json.Marshal(map[string]string{"kind": "notice", "id": "n1", "src": src, "level": "warning", "text": text})
		if err != nil {
			t.Fatal(err)
		}
		return transcript.Entry{Type: "notice", Extra: map[string]json.RawMessage{"loop": raw}}
	}
	fields := func(en transcript.Entry) map[string]string {
		var f map[string]string
		if err := json.Unmarshal(en.Extra["loop"], &f); err != nil {
			t.Fatalf("the loop's fields no longer read as they were written: %v: %s", err, en.Extra["loop"])
		}
		return f
	}
	sc.held = false
	due := said("mem", `mem due: "ship the release on friday" (ship-release) (since 2026-12-01) <`+token+`>`)
	if !sc.edit(&due) || !sc.held {
		t.Fatalf("a line gnosh said about mem that holds what was erased was not changed")
	}
	if f := fields(due); f["text"] != `mem due: "(forgotten)" (ship-release) (since 2026-12-01) <(redacted)>` || f["kind"] != "notice" || f["id"] != "n1" || f["src"] != "mem" || f["level"] != "warning" {
		t.Errorf("the line after the erasure: %v", f)
	}
	verdict := said("goal", "Goal not met yet: nothing shows that we ship the release on friday")
	if !sc.edit(&verdict) || fields(verdict)["text"] != "Goal not met yet: nothing shows that we (forgotten)" {
		t.Errorf("a goal's line after the erasure: %s", verdict.Extra["loop"])
	}
	// An erased text that is one of the loop's own words changes none of
	// them.
	words := &scrubber{e: gnovm.MemErasure{Texts: map[string]string{"notice": "(redacted)", "warning": "(redacted)"}}}
	plain := said("mem", "mem due: a notice of a warning")
	if !words.edit(&plain) {
		t.Fatalf("a line that holds an erased word was not changed")
	}
	if f := fields(plain); f["kind"] != "notice" || f["level"] != "warning" || f["text"] != "mem due: a (redacted) of a (redacted)" {
		t.Errorf("the loop's own words after an erasure of the same words: %v", f)
	}
	// A line from anywhere else is not mem's text.
	elsewhere := said("config", "the token is "+token)
	if sc.edit(&elsewhere) || !strings.Contains(string(elsewhere.Extra["loop"]), token) {
		t.Errorf("a line that did not come from mem was changed: %s", elsewhere.Extra["loop"])
	}

	// A session is named to the person without what was erased, whether
	// its name is its title or the start of what was first typed in it.
	// The secret stands where the clipping of a long first line would cut
	// it in two: it is taken out before the line is cut.
	named := &scrubber{e: e, prompt: "the deploy token of the staging cluster is now " + token + "\nand more"}
	if got := named.name("0123456789"); got != "the deploy token of the staging cluster is now (redacted)" {
		t.Errorf("a session named by its first prompt: %q", got)
	}
	named = &scrubber{e: e, title: "the " + token + " session"}
	if got := named.name("0123456789"); got != "the (redacted) session" {
		t.Errorf("a session named by its title: %q", got)
	}
	named = &scrubber{e: gnovm.MemErasure{Names: []string{"old-fact"}}, prompt: "forget `old-fact`"}
	if got := named.name("0123456789"); got != "01234567" {
		t.Errorf("a session whose name is all erased: %q", got)
	}
}

// A session that another gnosh has open is not written under its writer.
// An erasure leaves that session's copies as they are, names the session,
// and says what takes a text out of it later. In a session that is
// closed, the line gnosh said at its start about what waits on the person
// loses the text with everything else.
func TestErasureAndTheSessionOpenElsewhere(t *testing.T) {
	const ask = "which key did " + token + " replace?"
	w := newWorld(t,
		reply(memCall("c1", `mem.Todo("rotate the key").Ask("`+ask+`")`)),
		says("Noted."),
	)
	w.run("-y", "-p", "remind me to rotate the key").wantCode(t, 0)

	// A second session starts and ends without a prompt. gnosh said what
	// waits on the person, and the line is in its file.
	r := w.run("-p", "/mem")
	r.wantCode(t, 0)
	has(t, "stderr as the second session starts", r.err, `mem waiting on you: "`+ask+`"`)
	if n := len(w.Sessions()); n != 2 {
		t.Fatalf("%d session files after the second session: %v", n, w.Sessions())
	}
	two := w.Sessions()[1]
	if data, _ := os.ReadFile(two); !strings.Contains(string(data), token) {
		t.Fatalf("the second session's file does not hold the line gnosh said as it started")
	}

	// A person sits in a third, which is told the same with its first
	// prompt, and stays in it.
	w.script.add(says("Hello."))
	s := w.sit()
	s.see("Type a prompt and Enter.")
	s.typeLine("hello there")
	s.see("Hello.")
	if n := len(w.Sessions()); n != 3 {
		t.Fatalf("%d session files with the third session open: %v", n, w.Sessions())
	}
	three := w.Sessions()[2]

	// The secret is redacted from a fourth while the third is open.
	r = w.run("-p", "/mem redact "+token)
	r.wantCode(t, 0)
	has(t, "what /mem redact says", r.out,
		`1 session(s) are open in another gnosh or cannot be written, "hello there", so gnosh's own copies in them were left as they are: to take a text out of them too, close them and run /mem redact with that text`)
	hasNot(t, "what /mem redact says", r.out, token)

	// The closed session's line went; the open session's file is as its
	// writer left it.
	data, _ := os.ReadFile(two)
	hasNot(t, "the second session's file", string(data), token)
	has(t, "the second session's file", string(data), `mem waiting on you: \"which key did (redacted) replace?\"`)
	if data, _ := os.ReadFile(three); !strings.Contains(string(data), token) {
		t.Fatalf("the open session's file was written under its writer")
	}

	// The person leaves the third, and types the same again: now it is
	// reached, and the secret stands only where the person saw it, in the
	// first session's file.
	s.typeLine("/exit")
	if code := s.exit(); code != 0 {
		t.Fatalf("the third session ended with code %d\n%s", code, s.out.String())
	}
	r = w.run("-p", "/mem redact "+token)
	r.wantCode(t, 0)
	has(t, "the second /mem redact", r.out, "It was taken out of gnosh's own copies in 1 session(s).")
	hasNot(t, "the second /mem redact", r.out+r.err, token, "open in another gnosh")
	one := w.Sessions()[0]
	for _, name := range holders(t, w.Root, token) {
		if filepath.Join(w.Root, name) != one {
			t.Errorf("%s holds the secret after the second redaction", name)
		}
	}
	for _, path := range w.Sessions() {
		sess := w.session(path)
		if warn := sess.Warnings(); len(warn) != 0 {
			t.Errorf("%s needed mending after the redactions: %v", filepath.Base(path), warn)
		}
	}
	w.script.done()
}

// Of another project's session only what mem's search showed it is gone
// through, and its summary for the erased text alone: what is its own may
// hold the same words, and its todos may have the same names.
func TestScrubberEditsAnotherProjectsSession(t *testing.T) {
	e := gnovm.MemErasure{Texts: map[string]string{"on the ninth of March": "(redacted)"}, Names: []string{"plan/launch"}}
	const line = "- in /home/u/other: fact `plan/date` = on the ninth of March\n"
	sc := &scrubber{e: e, far: true}
	found := transcript.UserEntry(coreText(app.ElsewhereHead+", read-only.\n"+line+"</mem>"), transcript.SourceNotice)
	if !sc.edit(&found) || !sc.held || found.Message.Text() != app.ElsewhereHead+", read-only.\n- in /home/u/other: fact `plan/date` = (redacted)\n</mem>" {
		t.Errorf("what was found elsewhere: %q", found.Message.Text())
	}
	const own = "<mem>\n- fact `plan/launch` = on the ninth of March\n</mem>"
	digest := transcript.UserEntry(coreText(own), transcript.SourceNotice)
	frame := transcript.PopEntry("plan/launch", "launch on the ninth of March", "done on the ninth of March", "c1")
	if sc.edit(&digest) || sc.edit(&frame) || digest.Message.Text() != own || !strings.Contains(frame.Result, "March") {
		t.Errorf("the session's own: %q, %+v", digest.Message.Text(), frame)
	}
	summary := transcript.SummaryEntry("The other project launches on the ninth of March.\nOurs is `plan/launch`.", "")
	if !sc.edit(&summary) || summary.Summary != "The other project launches (redacted).\nOurs is `plan/launch`." {
		t.Errorf("the summary: %q", summary.Summary)
	}
}

// What was erased from mem is found in no past chat of the project, one that was
// moved here and one that is open in another gnosh among them; nor, for a
// secret, in another project's. What else was said there is found as before, and
// no chat is written to.
func TestWhatWasErasedIsFoundInNoPastChat(t *testing.T) {
	const fact = "the launch is on the ninth of March"
	p := newTwoByWords(t)
	_, ours := p.chat(p.Dir,
		theyTyped("the saucer key is "+token), itSaid("I will keep the saucer key."),
		theyTyped("and the cups?"), itSaid("Every saucer has a cup."),
		theyTyped("when do we launch the saucer?"), itSaid("So "+fact+", saucer and all."),
		transcript.TitleEntry("Launch: "+fact, transcript.SourceUser))
	_, theirs := p.chat(p.other,
		theyTyped("show the saucer key"), itSaid("The saucer is opened so.", "open saucer --key "+token),
		theyTyped("when is their launch?"), itSaid("I hear "+fact+", with the saucer."))
	_, moved := p.chat(p.other, theyTyped("hello"), itSaid("Hello."), movedTo(p.Dir),
		theyTyped("when is it?"), itSaid("Mem says that "+fact+", with the saucer."))
	id, open := p.chat(p.Dir, theyTyped("which key is it?"), itSaid("The saucer opens with "+token))
	s, err := transcript.New(p.DataDir()).Open(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	files := []string{ours, theirs, moved, open}
	var before []string
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		before = append(before, string(b))
	}
	p.script.add(reply(memCall("k1", `mem.Fact("plan/launch", "`+fact+`")`)), says("Kept."))
	p.run("-p", "keep the date").wantCode(t, 0)

	r := p.run("-p", "/mem redact "+token).wantCode(t, 0)
	has(t, "/mem redact", r.out, "what you saw of it is still in 3 session(s)")
	hasNot(t, "/mem redact", r.out, "It was taken out of", "are open in another gnosh", token)
	// (One that has the secret only as a name made of it.)
	p.chat(p.other, theyTyped("which branch?"), itSaid("The saucer is on fix-blue-teapot-8842 there."))
	has(t, "/mem redact", p.run("-p", "/mem redact Blue Teapot 8842").wantCode(t, 0).out, "what you saw of it is still in 1 session(s)")
	// (By the call that then looks for it.)
	_, found := p.look(p.Dir, `mem.Forget("plan/launch"); print(mem.Find("saucer"))`)
	has(t, "what is found", found, "you: Every saucer has a cup.", "you: I hear "+fact+", with the saucer.")
	hasNot(t, "what is found", found, "saucer key", "So "+fact, "Mem says", "Launch: ", token, "8842")
	for i, path := range files {
		if b, err := os.ReadFile(path); err != nil || string(b) != before[i] {
			t.Errorf("%s was written to: %v", path, err)
		}
	}
}

// A message of the person's that mem is made to forget is found no more, and a
// text that anyone may say hides no chat: what a todo came to, a day, a name.
func TestAForgetHidesWhatItIsAboutAlone(t *testing.T) {
	const words = "the launch is on the ninth of March"
	p := newTwoByWords(t)
	p.script.add(says("Good: I will have the saucer ready."))
	p.run("-p", words).wantCode(t, 0)
	p.script.add(
		reply(memCall("k1", `mem.Todo("rotate the gateway key"); mem.Done("rotate-gateway-key", "not needed")`)),
		reply(memCall("k2", `mem.Fact("db/kind", "postgres"); mem.Todo("order the paint"); mem.Wait("order-paint", "2027-03-14")`)),
		says("Kept."))
	p.run("-p", "keep that").wantCode(t, 0)
	// (One in which the model looked at all that mem holds.)
	p.script.add(reply(memCall("k3", `print(mem.Show())`)), says("The rim of the kettle comes next."))
	p.run("-p", "what is next?").wantCode(t, 0)
	p.chat(p.Dir, theyTyped("is the pot glazed?"), itSaid("A second coat of glaze is not needed on the pot."))
	p.chat(p.Dir, theyTyped("how do I start the database?"), itSaid("Start it like so.", "docker run --name pot-db postgres:16"))
	p.chat(p.Dir, theyTyped("when is the kiln ours?"), itSaid("The kiln is booked for 2027-03-14, `order-paint` or not."))
	has(t, "the message", p.find("launch saucer"), "the user: "+words+"\n  you: Good: I will have the saucer ready.\n")

	for _, words := range []string{"ninth of March", "rotate the gateway", "postgres", "order the paint"} {
		p.forgets(words)
	}
	found := p.finds(nil, "launch saucer", "glaze pot", "docker pot-db", "kiln booked", "rim kettle")
	hasNot(t, "the message forgotten", found[0], inChats, words)
	for i, want := range []string{"A second coat", "your command: docker run", "The kiln is booked", "The rim of the kettle"} {
		has(t, "what is not about it", found[i+1], want)
	}
}

// A chat goes by its id alone once something in it tells of what was erased: its
// name may be the start of just that, in a branch of it too. A name that tells of
// it hides nothing that was said when it was given.
func TestAnErasedMessageNamesNoPastChat(t *testing.T) {
	const words = "the launch is on the ninth of March at the old harbour"
	p := newTwoByWords(t)
	p.script.add(says("Good."), says("The teapot is blue."))
	p.talks(words+"\nand Ana must not hear of it before then", "which teapot?")
	id := p.newest()
	p.chat(p.Dir, theyTyped("which cup?"), itSaid("The cup is red."), transcript.TitleEntry("So "+words+" and Ana must not hear of it before then", transcript.SourceUser))
	found := p.finds(nil, "teapot blue", "cup red")
	has(t, "a chat before", found[0], `, "`+words+`" (chat `+app.RunShort(id)+")\n")
	has(t, "a chat before", found[1], `, "So `+words)
	p.forgets("old harbour")
	p.script.add(says("The mug is white."))
	p.sits(func(ctx context.Context, c app.SessionControls, f *front) {
		if _, err := c.Command(ctx, "/branch"); err != nil {
			t.Error(err)
		}
		f.say(ctx, c, "which mug?")
	}, "-r", id)
	found = p.finds(nil, "teapot blue", "mug white", "cup red")
	for i, want := range []string{"chat " + app.RunShort(id) + "\n  the user: which teapot?\n  you: The teapot is blue.\n", "The mug is white.", "The cup is red."} {
		has(t, "a chat after", found[i], want)
		hasNot(t, "a chat after", found[i], "ninth of March")
	}
}

// tidier gives the world a sub-agent of that name, and tidy has the model start it.
func (w *world) tidier() {
	w.Write(filepath.Join(w.ConfigDir(), "agents", "tidier.md"), "---\nname: tidier\ndescription: Tidies mem.\ntools: gnovm_run\n---\n\nYou are the tidier.\n")
}

func tidy(background bool) apptest.Reply {
	return reply(call("a1", "Agent", map[string]any{"description": "tidy", "prompt": "Tidy mem.", "subagent_type": "tidier", "run_in_background": background}))
}

// What was said of something is found no more whoever erased it: the model, a
// sub-agent, the person as a reply is on its way, or a run of which nothing is
// kept. Nor is what tells of it again in that chat, until the person says it again
// themselves, which a message they typed ahead does not.
func TestAReplyThatSaysItAgainIsPassedOver(t *testing.T) {
	p := newTwoByWords(t)
	p.tidier()
	forgets, forgot := reply(memCall("s1", `mem.Forget("plan/launch")`)), says("Done.")
	p.Model.Respond(func(i int, r apptest.Request) *apptest.Reply {
		switch body := string(r.Body); {
		case !strings.Contains(body, "You are the tidier."):
			return p.script.respond(i, r)
		case strings.Contains(body, `"role":"tool"`):
			return &forgot
		}
		return &forgets
	})
	fact, again := "", apptest.Reply{}
	// during has the person do something while the answer to a prompt of theirs
	// is on its way.
	during := func(prompt string, answer apptest.Reply, do func(context.Context, app.SessionControls) error, then ...apptest.Reply) {
		hold, arrived := make(chan struct{}), make(chan struct{})
		answer.Hold, answer.Arrived = hold, func() { close(arrived) }
		p.script.add(append([]apptest.Reply{answer}, then...)...)
		p.sits(func(ctx context.Context, c app.SessionControls, f *front) {
			if _, err := c.Submit(agent.Prompt{Text: prompt}); err != nil {
				t.Error(err)
			}
			<-arrived
			if err := do(ctx, c); err != nil {
				t.Error(err)
			}
			close(hold)
			if err := c.Wait(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	for who, erase := range map[string]func(){
		"the model": func() {
			p.script.add(forgets, again)
			p.run("-p", "forget when it is").wantCode(t, 0)
		},
		"a sub-agent": func() {
			p.script.add(tidy(false), again)
			p.run("-y", "-p", "have it forgotten").wantCode(t, 0)
		},
		"a sub-agent in the background": func() {
			p.script.add(tidy(true), says("It is on its way."), again)
			from := len(p.script.requests())
			p.attend(func(s standSteps, f *front) {
				s.send("have it forgotten")
				s.until("its report was answered", func() bool { return len(p.script.requests()) == from+3 })
				s.settle("after it")
			}, "-y")
		},
		"the person": func() {
			during("when is it?", again, func(ctx context.Context, c app.SessionControls) error {
				_, err := c.Command(ctx, "/mem forget plan/launch")
				return err
			})
		},
		"the model as the person types ahead": func() {
			during("forget when it is", forgets, func(_ context.Context, c app.SessionControls) error {
				_, err := c.Submit(agent.Prompt{Text: "and how many cups are there?"})
				return err
			}, again)
		},
		"a run of which nothing is kept": func() { p.run("-p", "--no-session-persistence", "/mem forget plan/launch").wantCode(t, 0) },
	} {
		fact = "the launch that " + who + " forgets is on the ninth of March"
		again = says("Forgotten: " + fact + ", saucer and all.")
		p.script.add(reply(memCall("k1", `mem.Fact("plan/launch", "`+fact+`")`)), says("Kept: "+fact+", saucer and all."))
		p.run("-p", "keep it").wantCode(t, 0)
		erase()
	}
	p.script.add(reply(memCall("k1", `mem.Fact("plan/launch", "`+fact+`")`)), says("Kept."), forgets, again, says("That "+fact+", and the saucer."), says("So "+fact+", with a saucer."))
	p.talks("keep it", "forget when it is", "what did you forget?", fact+" after all")

	found := p.find("launch saucer")
	has(t, "what is found of what was said after", found, "\n  the user: "+fact+" after all\n  you: So "+fact)
	hasNot(t, "what is found of what was said after", found, "Kept", "Forgotten", "That the launch")
}

// A message the model closed is checked as its turn ends, though something was
// erased from mem in between.
func TestACloseIsCheckedThoughSomethingWasErased(t *testing.T) {
	p := newTwoByWords(t)
	p.tidier()
	forgets := reply(memCall("s1", `mem.Forget("plan/launch")`))
	for gate, erase := range map[string][]apptest.Reply{"red": {forgets}, "blue": {tidy(false), forgets, says("Done.")}} {
		p.script.add(reply(memCall("k1", `mem.Fact("plan/launch", "the launch is on the ninth of March")`)), says("Kept."))
		p.run("-p", "keep the date").wantCode(t, 0)
		p.script.add(reply(memCall("k2", `mem.Done("asked-paint-`+gate+`-gate", "painted")`)))
		p.script.add(append(erase, says("I painted it."))...)
		var judged []string
		p.script.onSide = func(kind string, r apptest.Request) *apptest.Reply {
			if kind != sideAsks {
				return nil
			}
			judged = append(judged, checked(r)...)
			return verdicts(r, "done", "the call shows it")
		}
		p.run("-y", "-p", "paint the "+gate+" gate").wantCode(t, 0)
		if !slices.Equal(judged, []string{"asked-paint-" + gate + "-gate"}) {
			t.Errorf("the %s gate: %q was checked as the turn ended, want the message", gate, judged)
		}
	}
}

// What tells of it again is listed for a search to pass over: of a forgotten text
// until the person says it again themselves, of a secret always.
func TestSaidErased(t *testing.T) {
	b := newBench(t, Options{}, nil)
	b.say("Hello.")
	b.j.takeOut(gnovm.MemErasure{Texts: map[string]string{"buy a ring for Ana": "(forgotten)"}})
	b.j.takeOut(gnovm.MemErasure{Texts: map[string]string{token: redactedMark}})
	for i, said := range []struct {
		en     transcript.Entry
		listed bool
	}{
		{itSaid("I will not buy a ring for Ana."), true},
		{theyTyped("what did you forget?"), false},
		{itSaid("To buy a ring for Ana."), true},
		{theyTyped("the key is " + token), true},
		{itSaid("It is " + token), true},
		{theyTyped("do buy a ring for Ana"), false},
		{itSaid("I will buy a ring for Ana."), false},
		{itSaid("It is " + token), true},
	} {
		kind := agent.EntryAssistant
		if said.en.Type == transcript.TypeUser {
			kind = agent.EntryPrompt
		}
		said.en.UUID = "e" + strconv.Itoa(i)
		b.j.saidErased(agent.Entry{Kind: kind}, []transcript.Entry{said.en})
		if ids, err := b.j.theirChats().PassedOver(); err != nil || ids[said.en.UUID] != said.listed {
			t.Errorf("%d, %q: listed %v (%v), want %v", i, said.en.Message.Text(), ids[said.en.UUID], err, said.listed)
		}
	}
}

// An erasure reaches what an open session holds of mem's text, and lets go of
// nothing else that its file has not got yet.
func TestAnErasureReachesWhatASessionHolds(t *testing.T) {
	const words = "buy a ring for Ana"
	b := newBench(t, Options{}, nil)
	if !b.j.swapGoal("", encodeGoal(gnovm.GoalBinding{Name: "trip", Condition: words + " and book it", Title: "the trip"})) {
		t.Fatal("the goal was not set")
	}
	b.j.mu.Lock()
	b.j.asks.open = []askRecord{
		{Name: "asked-rotate-key", Words: "rotate the key"},
		{Name: "asked-buy-ring-ana", Words: words},
		{Name: "asked-tell-ben", Words: "tell Ben to " + words, Due: true},
	}
	b.j.asks.look = []askRecord{{Name: "asked-ask-cleo", Words: "ask Cleo to " + words}}
	b.j.mu.Unlock()
	b.j.keepAsks()
	b.j.setTasks([]gnovmtools.TaskLine{{Name: "trip", Title: "the trip"}, {Name: "trip/ring", Title: words}})
	b.j.mu.Lock()
	b.j.asks.open[0].Due, b.j.asks.open[0].Closed = true, true
	b.j.mu.Unlock()

	if told := b.j.scrub(t.Context(), gnovm.MemErasure{Texts: map[string]string{words: "(forgotten)"}, Names: []string{"asked-buy-ring-ana"}}).told(); told != "" {
		t.Errorf("the person is told %q", told)
	}
	want := []askRecord{{Name: "asked-rotate-key", Words: "rotate the key", Due: true, Closed: true}, {Name: "asked-tell-ben", Words: "tell Ben to (forgotten)", Due: true}}
	if !slices.Equal(b.j.asks.open, want) || !slices.Equal(b.j.asks.look, []askRecord{{Name: "asked-ask-cleo", Words: "ask Cleo to (forgotten)"}}) {
		t.Errorf("the person's messages are %+v and %+v", b.j.asks.open, b.j.asks.look)
	}
	if goal, _, _ := b.j.binding(); goal.Condition != "(forgotten) and book it" || goal.Name != "trip" {
		t.Errorf("the goal is %+v", goal)
	}
	if list := b.j.tasks.list; len(list) != 1 || list[0].Title != "the trip" {
		t.Errorf("the task list is %+v", list)
	}
	if held := holders(t, b.state, words); len(held) > 0 {
		t.Errorf("%q still hold it", held)
	}
	b.mu.Lock()
	if n := len(b.lists); n == 0 || strings.Contains(b.lists[n-1], words) {
		t.Errorf("the front end was shown %q", b.lists)
	}
	b.mu.Unlock()
	// (What the check has still to look at, alone.)
	b.j.scrub(t.Context(), gnovm.MemErasure{Texts: map[string]string{"ask Cleo to": "(forgotten)"}})
	if held := holders(t, b.state, "ask Cleo to"); len(held) > 0 {
		t.Errorf("%q still hold what was erased then", held)
	}
}

// A chat of another project that is open in the same gnosh keeps what it holds of
// what is forgotten here, though mem's search showed it some of this project's: the
// same words may be its own.
func TestAForgetLeavesWhatAnotherProjectsSessionHolds(t *testing.T) {
	const words = "buy a ring for Ana"
	b := newBench(t, Options{}, nil)
	there := *b.s
	there.Dirs.Cwd = filepath.Join(b.root, "other")
	there.Dirs.ProjectRoot = there.Dirs.Cwd
	if err := os.MkdirAll(there.Dirs.Cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	ts, err := b.s.Sessions.Create(there.Dirs.Cwd)
	if err != nil {
		t.Fatal(err)
	}
	defer ts.Close()
	there.ID, there.Transcript = ts.ID(), ts
	c, err := b.feature.Session(t.Context(), &there)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	theirs := b.j.p.open(ts.ID())
	if !theirs.swapGoal("", encodeGoal(gnovm.GoalBinding{Name: "trip", Condition: words, Title: "the trip"})) {
		t.Fatal("the goal was not set")
	}
	if _, err := ts.Append(transcript.UserEntry(coreText("<mem>\n"+gnovm.FarHead+"\n- in "+b.project+": `ring` \""+words+"\"\n</mem>"), transcript.SourceNotice)); err != nil {
		t.Fatal(err)
	}

	b.j.scrub(t.Context(), gnovm.MemErasure{Texts: map[string]string{words: "(forgotten)"}})
	if strings.Contains(ts.Entries()[len(ts.Entries())-1].Message.Text(), words) {
		t.Error("what mem's search showed there still holds it")
	}
	if goal, _, _ := theirs.binding(); goal.Condition != words {
		t.Errorf("the goal there is %+v", goal)
	}
	if len(theirs.erased) > 0 {
		t.Error("what is said there from now on is passed over")
	}
}

// Of two erasures at once, as two sub-agents may make them, neither finds a
// session's file locked by the other.
func TestTwoErasuresAtOnce(t *testing.T) {
	b := newBench(t, Options{}, nil)
	secrets := []string{"blue-teapot-8842", "red-saucer-1177"}
	for i := range 40 {
		ts, err := transcript.New(b.state).Create(b.project)
		if err != nil {
			t.Fatal(err)
		}
		entries := []transcript.Entry{transcript.UserEntry(core.Message{Blocks: []core.Block{core.Text("<mem>\n- fact `a` = " + strings.Join(secrets, "\n- fact `b` = ") + "\n</mem>")}}, transcript.SourceNotice)}
		for range 200 {
			entries = append(entries, theyTyped("question "+strconv.Itoa(i)), itSaid(strings.Repeat("some words ", 50)))
		}
		if _, err := ts.AppendAll(entries...); err != nil {
			t.Fatal(err)
		}
		ts.Close()
	}
	var both sync.WaitGroup
	for _, secret := range secrets {
		both.Go(func() {
			if told := b.j.scrub(context.Background(), gnovm.MemErasure{Texts: map[string]string{secret: redactedMark}}).told(); told != "" {
				t.Errorf("the person is told %.300q", told)
			}
		})
	}
	both.Wait()
	for _, secret := range secrets {
		if held := holders(t, b.state, secret); len(held) > 0 {
			t.Errorf("%d files still hold a secret", len(held))
		}
	}
}

// What a sub-agent erases is taken out of its own file too.
func TestASubAgentsErasureReachesItsOwnFile(t *testing.T) {
	w := newWorld(t,
		tidy(false),
		reply(memCall("s1", `mem.Todo("rotate `+token+`", "ask Ana")`+"\nmem.Next()")),
		reply(memCall("s2", `mem.Redact("`+token+`")`)),
		says("Done."),
		says("It is tidy."),
	)
	w.tidier()
	w.run("-y", "-p", "have mem tidied").wantCode(t, 0)
	its := w.Read(subagentFiles(w)[0])
	has(t, "the sub-agent's file", its, `"label":"rotate (redacted)"`)
	hasNot(t, "the sub-agent's file", its, `"label":"rotate `+token)
}

// The person is told when what was said of it cannot be noted, and of a session
// that cannot be written; and with no list to go by, no past chat is shown.
func TestAnErasureThatCannotBeFollowedIsSaid(t *testing.T) {
	p := newTwoByWords(t)
	p.script.add(reply(memCall("k1", `mem.Fact("deploy/token", "deploy with `+token+`")`)), says("Kept."))
	p.run("-p", "keep the key").wantCode(t, 0)
	p.script.add(says("The saucer opens with " + token))
	p.run("-p", "hello there").wantCode(t, 0)
	files := p.Sessions()
	if err := os.Chmod(files[len(files)-1], 0o400); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(p.DataDir(), "projects", "erased")
	if err := os.MkdirAll(filepath.Join(list, "in the way"), 0o700); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() == 0 {
		t.Log("root writes to every file: that a session cannot be written is not tried")
	}
	r := p.run("-p", "/mem redact "+token).wantCode(t, 0)
	has(t, "/mem redact", r.out, "a search of past chats may still find what was said of it, for that could not be noted (transcript: open ")
	if os.Getuid() != 0 {
		has(t, "/mem redact", r.out, `1 session(s) are open in another gnosh or cannot be written, "hello there", so`)
	}
	found := p.find("saucer")
	has(t, "what is found", found, "(Past chats were not looked through: transcript: ")
	hasNot(t, "what is found", found, inChats, token)
}

// The scrubber notes what the person saw of something erased, and a title that
// says it, however it was written there: of a secret, anywhere, and it is told
// from what a search would show, which no tool's output is.
func TestScrubberNotesWhatThePersonSaw(t *testing.T) {
	const words = "the launch is on\nthe ninth of March"
	secret := `pa"ss/8842`
	e := gnovm.MemErasure{Texts: map[string]string{"the launch is on the ninth of March": "(forgotten)", secret: redactedMark}}
	quoted, _ := json.Marshal(map[string]string{"code": `mem.Fact("k", ` + strconv.Quote(secret) + `)`})
	command := json.RawMessage(`{"command":"login pa\"ss\/8842"}`)
	uses := func(name string, input []byte) transcript.Entry {
		return transcript.AssistantEntry(core.Message{Blocks: []core.Block{core.ToolUse("c1", name, input)}}, core.StopToolUse)
	}
	gave := func(text string) transcript.Entry {
		return transcript.UserEntry(core.Message{Blocks: []core.Block{core.ToolResultBlock("c1", core.TextResult(text))}}, transcript.SourceToolResults)
	}
	for _, tt := range []struct {
		what             string
		en               transcript.Entry
		ours, far, shown bool
	}{
		{"a prompt", theyTyped("so " + words), true, false, false},
		{"a reply that has it on one line", itSaid("so the launch is on the ninth  of March"), true, false, false},
		{"what a tool gave back", gave(words), false, false, false},
		{"a prompt with the secret", theyTyped("it is " + secret), true, true, true},
		{"a command with the secret", uses("Bash", command), true, true, true},
		{"another call with the secret", uses("gnovm_run", quoted), false, false, true},
		{"what a tool gave back with the secret", gave("is " + secret), false, false, true},
		{"a title", transcript.TitleEntry("Key "+secret, transcript.SourceUser), true, true, true},
		{"another prompt", theyTyped("the launch is in March"), false, false, false},
		{"another title", transcript.TitleEntry("Launch", transcript.SourceAuto), false, false, false},
	} {
		for _, far := range []bool{false, true} {
			sc, en, want := &scrubber{e: e, far: far}, tt.en, tt.ours
			if far {
				want = tt.far
			}
			en.UUID = "e1"
			if before := en.Message.Text() + en.Title; sc.edit(&en) || en.Message.Text()+en.Title != before {
				t.Errorf("%s was changed: %+v", tt.what, en)
			}
			if got := slices.Equal(sc.tells, []string{"e1"}); got != want || sc.shown != tt.shown || sc.held {
				t.Errorf("%s, of another project %v: noted %q, want %v; shown %v, want %v; held %v", tt.what, far, sc.tells, want, sc.shown, tt.shown, sc.held)
			}
		}
	}
}
