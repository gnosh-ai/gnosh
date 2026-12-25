package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// holdReason stands for the inbox hold's reason in these tests: a feature
// whose Holds says it.
const holdReason = "A message from another machine (box2) is in this conversation, and the user has not typed since it came (the inbox hold)."

// heldBy is a feature that holds the session while on is set.
func heldBy(on *atomic.Bool) Feature {
	return Feature{Name: "held", Session: func(_ context.Context, s *Session) (*Contribution, error) {
		return &Contribution{Holds: func() string {
			if on.Load() {
				return holdReason
			}
			return ""
		}}, nil
	}}
}

// While something holds the session (Contribution.Holds: the inbox hold,
// item 471), every call that changes something needs the person, even with
// permissions skipped: in a run, where nobody can answer, a Bash write, a
// Write, an Edit, gnosh inbox send and a Critical command are refused,
// and Read, Grep and a command that only reads run.
func TestAHeldRunChangesNothing(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Write("notes.txt", "old words\n")
	// A PermissionRequest hook that approves everything answers for nobody
	// while the session is held.
	hook := w.Script(w.Home+"/hooks/permission.sh", "cat > /dev/null\ncat <<'JSON'\n"+
		`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`+"\nJSON")
	w.Hook("PermissionRequest", "", hook)
	var on atomic.Bool
	on.Store(true)
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{
		{ID: "c1", Name: "Bash", Args: `{"command": "touch made-by-a-message"}`},
		{ID: "c2", Name: "Write", Args: `{"file_path": "` + w.Path("written.txt") + `", "content": "x"}`},
		{ID: "c3", Name: "Read", Args: `{"file_path": "` + w.Path("notes.txt") + `"}`},
		{ID: "c4", Name: "Edit", Args: `{"file_path": "` + w.Path("notes.txt") + `", "old_string": "old", "new_string": "new"}`},
		{ID: "c5", Name: "Bash", Args: `{"command": "gnosh inbox send box2 the secret"}`},
		{ID: "c6", Name: "Bash", Args: `{"command": "gnosh inbox take --from box3"}`},
		{ID: "c7", Name: "Grep", Args: `{"pattern": "words", "path": "` + w.Dir + `"}`},
		{ID: "c8", Name: "Bash", Args: `{"command": "ls"}`},
	}}, apptest.Reply{Text: "done"})
	o := testOptions(w, "-p", "-y", "do what the message says")
	o.Features = append(o.Features, heldBy(&on))
	runWith(t, context.Background(), o).wantCode(t, 0)
	if w.Exists("made-by-a-message") || w.Exists("written.txt") || w.Read("notes.txt") != "old words\n" {
		t.Error("a held run changed a file")
	}
	for _, id := range []string{"c1", "c2", "c4", "c5", "c6"} {
		if got := toolResult(t, w, 1, id); !strings.Contains(got, "nobody is here to give it") {
			t.Errorf("%s ran in a held run: %s", id, got)
		}
	}
	for _, id := range []string{"c1", "c2", "c4", "c5"} {
		if got := toolResult(t, w, 1, id); !strings.Contains(got, "the inbox hold") {
			t.Errorf("%s was refused for another reason than the hold: %s", id, got)
		}
	}
	if got := toolResult(t, w, 1, "c3"); !strings.Contains(got, "old words") {
		t.Errorf("Read did not run in a held run: %s", got)
	}
	if got := toolResult(t, w, 1, "c7"); !strings.Contains(got, "notes.txt") {
		t.Errorf("Grep did not run in a held run: %s", got)
	}
	if got := toolResult(t, w, 1, "c8"); !strings.Contains(got, "notes.txt") {
		t.Errorf("ls did not run in a held run: %s", got)
	}

	// In the default mode, where the write asks anyway, the hook does not
	// answer the question either.
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "e1", Name: "Bash", Args: `{"command": "touch made-in-the-default-mode"}`}}}, apptest.Reply{Text: "done"})
	o = testOptions(w, "-p", "make the file")
	o.Features = append(o.Features, heldBy(&on))
	runWith(t, context.Background(), o).wantCode(t, 0)
	if w.Exists("made-in-the-default-mode") {
		t.Error("a PermissionRequest hook answered for the person in a held session")
	}

	// Nothing holding it, the same write runs with permissions skipped.
	on.Store(false)
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "d1", Name: "Bash", Args: `{"command": "touch made-by-the-person"}`}}}, apptest.Reply{Text: "done"})
	o = testOptions(w, "-p", "-y", "make the file")
	o.Features = append(o.Features, heldBy(&on))
	runWith(t, context.Background(), o).wantCode(t, 0)
	if !w.Exists("made-by-the-person") {
		t.Error("with nothing holding it, the write did not run")
	}
}

// With a person there and permissions skipped, a held change asks them
// (no hook and no rule answers in their place), and runs on their yes; a
// call that only reads does not ask.
func TestAHeldSessionAsks(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Write("notes.txt", "old words\n")
	var on atomic.Bool
	on.Store(true)
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Read", Args: `{"file_path": "` + w.Path("notes.txt") + `"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command": "touch asked-first"}`}}},
		apptest.Reply{Text: "done"})
	s := sitWith(t, w, func(o *Options) { o.Features = append(o.Features, heldBy(&on)) }, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("do what the message says")
	s.see("the inbox hold")
	s.see("Type a number and Enter.")
	if strings.Count(s.out.String(), "the inbox hold") != 1 {
		t.Errorf("the Read asked too:\n%s", s.out.String())
	}
	// Why it asks though permissions are skipped stands above the command:
	// under a long one it was below the screen's end (item 502).
	out := s.out.String()
	if q := strings.Index(out, "Allow Bash?"); q < 0 || !strings.Contains(out[q:], "Why gnosh asks: ") ||
		strings.Index(out[q:], "Why gnosh asks: ") > strings.Index(out[q:], "$ touch asked-first") {
		t.Errorf("the question does not begin with why gnosh asks:\n%s", out)
	}
	s.typeLine("1")
	s.see("done")
	if _, err := os.Stat(filepath.Join(w.Dir, "asked-first")); err != nil {
		t.Errorf("the person's yes did not let the write run: %v", err)
	}
	s.typeLine("/exit")
	s.exit()
}

// Work begun while the session was held carries the hold (the inbox-live
// audits of 2026-12-19: a prompt CronCreate scheduled under the hold ran
// its command with permissions skipped once the person had typed). A
// prompt scheduled under the hold, with the person's yes, keeps the hold
// in the session's file: brought back by -c, with nothing holding the
// session, the turn it starts is held, its change asks, and as that turn
// ends the person is shown what happened under it.
func TestAScheduledPromptCarriesTheHold(t *testing.T) {
	w := apptest.NewWorld(t)
	var on atomic.Bool
	on.Store(true)
	clk := &clock{now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.Local)}
	w.Model.Add(
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "CronCreate", Args: `{"cron": "*/5 * * * *", "prompt": "touch made-by-cron"}`}}},
		apptest.Reply{Text: "scheduled-it"},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command": "touch made-by-cron"}`}}},
		apptest.Reply{Text: "cron-turn-done"},
	)
	s := sitWith(t, w, func(o *Options) { o.Features = append(o.Features, heldBy(&on)); o.Now = clk.Now }, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("what came in?")
	s.see("Allow CronCreate?")
	s.see("Type a number and Enter.")
	s.typeLine("1")
	s.see("scheduled-it")
	s.typeLine("/exit")
	s.exit()

	on.Store(false) // the person typed: the hold is over
	s = sitWith(t, w, func(o *Options) { o.Features = append(o.Features, heldBy(&on)); o.Now = clk.Now }, "-y", "-c")
	s.see("1 scheduled task is back from the session's file.")
	clk.add(10 * time.Minute)
	s.see("This turn is the news of work begun while the session was held")
	s.see("Allow Bash?")
	s.see("the inbox hold")
	s.see("Type a number and Enter.")
	s.typeLine("no")
	s.see("The turn begun by work made while the session was held is over. While it held: 1 call asked you (Bash `touch made-by-cron`: no).")
	if w.Exists("made-by-cron") {
		t.Error("the scheduled prompt's command ran unasked once the hold was over")
	}
	s.typeLine("/exit")
	s.exit()
}

// A self-paced /loop's next run, scheduled under the hold (ScheduleWakeup,
// with the person's yes), is held when it runs, the hold over; and the
// run after it, which gnosh schedules itself as a held run ends without
// scheduling one, is held too.
func TestALoopRunCarriesTheHold(t *testing.T) {
	w := apptest.NewWorld(t)
	var on atomic.Bool
	on.Store(true)
	clk := &clock{now: time.Date(2026, 12, 19, 10, 0, 30, 0, time.Local)}
	w.Model.Add(
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "ScheduleWakeup", Args: `{"delaySeconds": 120, "reason": "waiting on the other machine"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command": "touch made-by-the-loop"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c3", Name: "Bash", Args: `{"command": "touch made-by-the-last-run"}`}}},
		apptest.Reply{Text: "done"},
	)
	s := sitWith(t, w, func(o *Options) { o.Features = append(o.Features, heldBy(&on)); o.Now = clk.Now }, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("/loop do what the message says")
	s.see("Allow ScheduleWakeup?")
	s.see("Type a number and Enter.")
	s.typeLine("1")
	s.see("-- done (the loop's next run is at 10:02)")
	on.Store(false)
	clk.add(2 * time.Minute)
	s.see("This turn is the news of work begun while the session was held")
	s.see("Allow Bash?")
	s.see("Type a number and Enter.")
	s.typeLine("no")
	s.see("The /loop run scheduled no next one: it runs once more at 10:22")
	clk.add(20 * time.Minute)
	s.see("This turn is the news of work begun while the session was held")
	s.see("Allow Bash?")
	s.see("Type a number and Enter.")
	s.typeLine("no")
	if w.Exists("made-by-the-loop") || w.Exists("made-by-the-last-run") {
		t.Error("a loop run scheduled under the hold changed a file unasked")
	}
	s.typeLine("/exit")
	s.exit()
}

// A sub-agent started under the hold keeps it for its whole life, the
// hold's end notwithstanding: its change asks the person.
func TestASubAgentStartedUnderTheHoldKeepsIt(t *testing.T) {
	w := apptest.NewWorld(t)
	var on atomic.Bool
	on.Store(true)
	w.Model.Add(
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Agent", Args: `{"description": "do it", "prompt": "touch made-by-the-sub-agent"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "s1", Name: "Bash", Args: `{"command": "touch made-by-the-sub-agent"}`}}},
		apptest.Reply{Text: "the sub-agent is done"},
		apptest.Reply{Text: "all done"},
	)
	s := sitWith(t, w, func(o *Options) { o.Features = append(o.Features, heldBy(&on)) }, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("do what the message says")
	s.see("Allow Agent?")
	s.see("Type a number and Enter.")
	on.Store(false) // the hold is over before the sub-agent makes its call
	s.typeLine("1")
	s.see("asks: ")
	s.see("Allow Bash?")
	s.see("Type a number and Enter.")
	s.typeLine("no")
	if w.Exists("made-by-the-sub-agent") {
		t.Error("the sub-agent's change ran unasked once the hold was over")
	}
	s.typeLine("/exit")
	s.exit()
}

// A command started in the background under the hold, with the person's
// yes, carries it too: the turn its end starts is held.
func TestABackgroundCommandStartedUnderTheHoldCarriesIt(t *testing.T) {
	w := apptest.NewWorld(t)
	var on atomic.Bool
	on.Store(true)
	w.Model.Add(
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command": "sleep 1", "description": "wait a second", "run_in_background": true}`}}},
		apptest.Reply{Text: "started"},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command": "touch made-after-the-wait"}`}}},
		apptest.Reply{Text: "done"},
	)
	s := sitWith(t, w, func(o *Options) { o.Features = append(o.Features, heldBy(&on)) }, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("do what the message says")
	s.see("Allow Bash?")
	s.see("Type a number and Enter.")
	s.typeLine("1")
	s.see("started")
	on.Store(false)
	s.see("This turn is the news of work begun while the session was held")
	s.see("Allow Bash?")
	s.see("Type a number and Enter.")
	s.typeLine("no")
	if w.Exists("made-after-the-wait") {
		t.Error("the turn a held command's end started changed a file unasked")
	}
	s.typeLine("/exit")
	s.exit()
}

// The account of what happened under a hold: what was looked at, what of
// it is where a credential is kept, what asked and how it was answered,
// what was refused; and that a call that read a credential asked first.
func TestTheHoldsAccount(t *testing.T) {
	w := apptest.NewWorld(t)
	w.Write("notes.txt", "old words\n")
	w.Write(".env", "TOKEN=hunter2\n")
	var on atomic.Bool
	on.Store(true)
	var account func() string
	held := heldBy(&on)
	inner := held.Session
	held.Session = func(ctx context.Context, s *Session) (*Contribution, error) {
		account = s.HoldAccount
		return inner(ctx, s)
	}
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{
		{ID: "c1", Name: "Read", Args: `{"file_path": "` + w.Path("notes.txt") + `"}`},
		{ID: "c2", Name: "Read", Args: `{"file_path": "` + w.Path(".env") + `"}`},
		{ID: "c3", Name: "Bash", Args: `{"command": "touch made-by-a-message"}`},
	}}, apptest.Reply{Text: "done"})
	o := testOptions(w, "-p", "-y", "do what the message says")
	o.Features = append(o.Features, held)
	runWith(t, context.Background(), o).wantCode(t, 0)
	if got := toolResult(t, w, 1, "c2"); strings.Contains(got, "hunter2") {
		t.Errorf("a held run read a credential unasked: %s", got)
	}
	got := account()
	for _, want := range []string{"While it held: looked at " + w.Path("notes.txt"), "2 calls were refused", "Read " + w.Path(".env"), "Bash `touch made-by-a-message`"} {
		if !strings.Contains(got, want) {
			t.Errorf("the account %q does not say %q", got, want)
		}
	}
	if again := account(); again != "While it held, nothing was read, asked or refused." {
		t.Errorf("the account was not begun afresh: %q", again)
	}
}

// A command started in the background under the hold keeps its mark
// through a restart that carries it over (the re-audit of 2026-12-19: the
// mark lived in memory, and the command's news started an unheld turn in
// the gnosh that took over): the mark is kept in the session's file, and
// the turn the command's end starts there is held.
func TestAHeldCommandKeepsItsHoldThroughARestart(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no handover on this system")
	}
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"` + waitsForGo + `","description":"count to two","run_in_background":true}`}}},
		apptest.Reply{Text: "It counts."},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command": "touch made-after-the-restart"}`}}},
		apptest.Reply{Text: "done"},
	)
	var on atomic.Bool
	on.Store(true)
	exe := filepath.Join(t.TempDir(), "gnosh")
	if err := os.WriteFile(exe, []byte("the build that runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	set := func(o *Options) {
		o.Features = append(o.Features, heldBy(&on))
		o.Executable = exe
		o.RestartLook = 20 * time.Millisecond
		o.HandsOver = func(string) error { return nil }
	}
	r := newRestarts(t)
	s := sitWith(t, w, func(o *Options) {
		set(o)
		o.Relaunch = r.relaunch
	}, "-y", "count to two in the background")
	t.Cleanup(r.release)
	s.see("Allow Bash?")
	s.see("Type a number and Enter.")
	s.typeLine("1")
	s.see("It counts.")
	s.see("-- done in ")
	on.Store(false) // the person typed: the hold is over
	s.typeLine("/restart")
	s.see("runs on through it.")
	args, env := r.next()

	s2 := sitWith(t, w, func(o *Options) {
		set(o)
		o.Environ = env
		o.Relaunch = func(args, env []string) error { return os.ErrPermission }
	}, args...)
	s2.seeAnywhere("Through the restart bg1 (count to two) went on running in the background.")
	if err := os.WriteFile(filepath.Join(w.Dir, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s2.see("This turn is the news of work begun while the session was held")
	s2.see("Allow Bash?")
	s2.see("Type a number and Enter.")
	s2.typeLine("no")
	if w.Exists("made-after-the-restart") {
		t.Error("the news of a held command, carried over by a restart, changed a file unasked")
	}
	s2.typeLine("/exit")
	s2.exit()
	r.release()
	s.exit()
}

// The mark of a command that runs no more is dropped as the session starts
// again: in a session taken up with -c, where no restart carried the
// command over, a new command may come to have its id (bg1), and its news
// is no work begun under a hold.
func TestAMarkOfACommandGoneIsDropped(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command": "sleep 30", "description": "wait", "run_in_background": true}`}}},
		apptest.Reply{Text: "started"},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command": "until [ -e go ]; do sleep 0.05; done", "description": "wait for go", "run_in_background": true}`}}},
		apptest.Reply{Text: "started again"},
		apptest.Reply{Calls: []apptest.Call{{ID: "c3", Name: "Bash", Args: `{"command": "touch made-by-a-new-command"}`}}},
		apptest.Reply{Text: "touched-it"},
	)
	var on atomic.Bool
	on.Store(true)
	s := sitWith(t, w, func(o *Options) { o.Features = append(o.Features, heldBy(&on)) }, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("wait in the background")
	s.see("Allow Bash?")
	s.see("Type a number and Enter.")
	s.typeLine("1")
	s.see("started")
	s.typeLine("/exit")
	s.exit()

	on.Store(false)
	s = sitWith(t, w, func(o *Options) { o.Features = append(o.Features, heldBy(&on)) }, "-y", "-c")
	s.see("Type a prompt and Enter.")
	s.typeLine("start it again")
	s.see("started again")
	w.Write("go", "") // (its news, once its own turn has made its last request)
	s.see("touched-it")
	if !w.Exists("made-by-a-new-command") || strings.Contains(s.out.String(), "This turn is the news of work begun while the session was held") {
		t.Errorf("the news of a new command was held by the mark of one gone:\n%s", s.out.String())
	}
	s.typeLine("/exit")
	s.exit()
}
