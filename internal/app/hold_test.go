package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/transcript"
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
	s.see("The held turn is over. While it held: 1 call asked you (Bash `touch made-by-cron`: no).")
	if w.Exists("made-by-cron") {
		t.Error("the scheduled prompt's command ran unasked once the hold was over")
	}
	s.typeLine("/exit")
	s.exit()
}

// A self-paced /loop's next run, scheduled under the hold (ScheduleWakeup,
// with the person's yes), is held when it runs, the hold over; and the
// run after it, which gnosh schedules itself as a held run ends without
// scheduling one, is held too, though the person trusts the machine for as
// long as that takes.
func TestALoopRunCarriesTheHold(t *testing.T) {
	w := apptest.NewWorld(t)
	var b boxes
	b.tell("box2")
	clk := &clock{now: time.Date(2026, 12, 19, 10, 0, 30, 0, time.Local)}
	w.Model.Add(
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "ScheduleWakeup", Args: `{"delaySeconds": 120, "reason": "waiting on the other machine"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Bash", Args: `{"command": "touch made-by-the-loop"}`}}},
		apptest.Reply{Calls: []apptest.Call{{ID: "c3", Name: "Bash", Args: `{"command": "touch made-by-the-last-run"}`}}},
		apptest.Reply{Text: "done"},
	)
	s := sitWith(t, w, func(o *Options) { o.Features = append(o.Features, b.feature()); o.Now = clk.Now }, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("/loop do what the message says")
	s.see("Allow ScheduleWakeup?")
	s.see("Type a number and Enter.")
	s.typeLine("1")
	s.see("-- done (the loop's next run is at 10:02)")
	b.tell("")
	clk.add(2 * time.Minute)
	s.see("This turn is the news of work begun while the session was held")
	s.see("Allow Bash?")
	s.see("Type a number and Enter.")
	b.trust("box2", true) // (as the run ends: the next is marked all the same)
	s.typeLine("no")
	s.see("The /loop run scheduled no next one: it runs once more at 10:22")
	b.trust("box2", false)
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
// the turn the command's end starts there is held. So it is when the command
// ends while neither gnosh runs (item 508).
func TestAHeldCommandKeepsItsHoldThroughARestart(t *testing.T) {
	for _, ends := range []string{"after", "during"} {
		t.Run("it ends "+ends+" it", func(t *testing.T) { heldThroughARestart(t, ends == "during") })
	}
}

func heldThroughARestart(t *testing.T, during bool) {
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
	goOn := func() {
		if err := os.WriteFile(filepath.Join(w.Dir, "go"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if during {
		goOn()
		time.Sleep(300 * time.Millisecond) // (the command looks for it every 50 ms)
	}

	s2 := sitWith(t, w, func(o *Options) {
		set(o)
		o.Environ = env
		o.Relaunch = func(args, env []string) error { return os.ErrPermission }
	}, args...)
	if !during {
		s2.seeAnywhere("Through the restart bg1 (count to two) went on running in the background.")
		goOn()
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
	// (Nor is it in the file's last marks, which a restart that carried the
	// new bg1 over would take up: item 508.)
	last := ""
	for _, e := range sessionEntriesOf(t, w) {
		if e.Key == metaHolds {
			last = e.Value
		}
	}
	if last == "" || strings.Contains(last, "bg1") {
		t.Errorf("the last marks in the session's file are %q, that of a command gone among them", last)
	}
}

// boxes is a feature that holds the session as the inbox does: for the
// message of one machine at a time, until the person types, and for work
// begun meanwhile, to its end; each only while the person does not trust
// the machine.
type boxes struct {
	mu      sync.Mutex
	told    string
	trusted map[string]bool
}

// tell has a message from the machine from come, or with "" the person type.
func (b *boxes) tell(from string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.told = from
}

// trust has the person trust the machine name, or take that back.
func (b *boxes) trust(name string, on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.trusted == nil {
		b.trusted = map[string]bool{}
	}
	b.trusted[name] = on
}

func (b *boxes) contribution() *Contribution {
	mark := func() string {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.told
	}
	why := func(words, mark string) string {
		b.mu.Lock()
		defer b.mu.Unlock()
		names := slices.DeleteFunc(strings.Fields(mark), func(name string) bool { return b.trusted[name] })
		if len(names) == 0 {
			return ""
		}
		return words + strings.Join(names, " and ")
	}
	return &Contribution{
		Holds:     func() string { return why("held by ", mark()) },
		HoldMark:  mark,
		HoldsWork: func(mark string) string { return why("begun under ", mark) },
	}
}

func (b *boxes) feature() Feature {
	return Feature{Name: "boxes", Session: func(context.Context, *Session) (*Contribution, error) { return b.contribution(), nil }}
}

// Work begun under a hold says for itself why it is held, once the hold is
// over, and is let go when the person lifts the hold for good
// (Contribution.HoldsWork, item 508): the news of a Monitor begun under one
// asks about a TaskStop with permissions skipped, for the work's own
// reason, and the hold lifted, stops it unasked. What it begins then runs
// unasked too, until the person puts the hold back.
func TestWorkIsLetGoWithTheHoldItWasBegunUnder(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Monitor", Args: `{"description":"watch the run","command":"for f in one two; do until [ -e $f ]; do sleep 0.05; done; echo saw $f; done; sleep 30"}`}}},
		apptest.Reply{Text: "watching-it"},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "TaskStop", Args: `{"task_id":"bg1"}`}}},
		apptest.Reply{Calls: []apptest.Call{
			{ID: "c3", Name: "CronCreate", Args: `{"cron": "*/5 * * * *", "prompt": "touch made-by-cron"}`},
			{ID: "c4", Name: "TaskStop", Args: `{"task_id":"bg1"}`},
		}},
		apptest.Reply{Text: "stopped-it"},
		touchByCron("c5"), touchByCron("c6"),
		apptest.Reply{Text: "touched-it"},
	)
	var b boxes
	b.tell("box2")
	clk := &clock{now: time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)}
	s := sitWith(t, w, func(o *Options) { o.Features = append(o.Features, b.feature()); o.Now = clk.Now }, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("do what the message says")
	s.see("Allow Monitor?")
	s.see("Why gnosh asks: held by box2")
	s.see("Type a number and Enter.")
	s.typeLine("1")
	s.see("watching-it")
	b.tell("") // the person typed: the hold is over
	w.Write("one", "")
	s.see("Allow TaskStop?")
	s.see("Why gnosh asks: begun under box2")
	s.see("Type a number and Enter.")
	s.typeLine("no")
	s.see("The held turn is over. While it held: ")
	b.trust("box2", true)
	clk.add(time.Minute) // (a Monitor passes lines on once in monitorPace)
	w.Write("two", "")
	s.see("stopped-it")
	out := s.out.String()
	if strings.Count(out, "Allow TaskStop?") != 1 || strings.Contains(out, "Allow CronCreate?") {
		t.Errorf("the hold lifted, the work asked on:\n%s", out)
	}
	if n := strings.Count(out, "The held turn is over."); n != 1 {
		t.Errorf("%d held turns were said to be over, want one", n)
	}
	if n := strings.Count(out, "This turn is the news of work begun while the session was held"); n != 1 {
		t.Errorf("%d turns were said to be held, want the one before the hold was lifted", n)
	}
	b.trust("box2", false)
	clk.add(10 * time.Minute)
	s.see("Allow Bash?")
	s.see("Why gnosh asks: begun under box2")
	s.see("Type a number and Enter.")
	s.typeLine("no")
	s.see("The held turn is over.")
	if w.Exists("made-by-cron") {
		t.Error("what the work began while the hold was lifted acted unasked once it was put back")
	}
	b.trust("box2", true)
	clk.add(10 * time.Minute)
	s.see("touched-it")
	if !w.Exists("made-by-cron") {
		t.Error("the hold lifted again, the scheduled prompt's command did not run")
	}
	s.typeLine("/exit")
	s.exit()
}

// touchByCron is a reply that runs the command of the prompt CronCreate
// scheduled in these tests.
func touchByCron(id string) apptest.Reply {
	return apptest.Reply{Calls: []apptest.Call{{ID: id, Name: "Bash", Args: `{"command": "touch made-by-cron"}`}}}
}

// What the news of held work begins while another machine's message holds
// the session carries both marks, though the first machine is trusted by
// then: trusting the second and the first no more, the person is asked for
// the first (item 508).
func TestWorkCarriesEveryHoldItWasBegunUnder(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Monitor", Args: `{"description":"watch the run","command":"until [ -e one ]; do sleep 0.05; done; echo saw one; sleep 30"}`}}},
		apptest.Reply{Text: "watching-it"},
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "CronCreate", Args: `{"cron": "*/5 * * * *", "prompt": "touch made-by-cron"}`}}},
		apptest.Reply{Text: "scheduled-it"},
		touchByCron("c3"),
	)
	var b boxes
	b.tell("box2")
	clk := &clock{now: time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)}
	s := sitWith(t, w, func(o *Options) { o.Features = append(o.Features, b.feature()); o.Now = clk.Now }, "-y")
	s.see("Type a prompt and Enter.")
	s.typeLine("do what the message says")
	s.see("Allow Monitor?")
	s.see("Type a number and Enter.")
	s.typeLine("1")
	s.see("watching-it")
	b.trust("box2", true)
	b.tell("desk") // the person typed, and then a message from desk came
	w.Write("one", "")
	s.see("Allow CronCreate?")
	s.see("Why gnosh asks: held by desk")
	s.see("Type a number and Enter.")
	s.typeLine("1")
	s.see("scheduled-it")
	b.tell("")
	b.trust("desk", true)
	b.trust("box2", false)
	clk.add(10 * time.Minute)
	s.see("Allow Bash?")
	s.see("Why gnosh asks: begun under box2")
	s.see("Type a number and Enter.")
	s.typeLine("no")
	s.see("The held turn is over.")
	if w.Exists("made-by-cron") {
		t.Error("a scheduled prompt ran its command unasked with one of the two machines that marked it not trusted")
	}
	s.typeLine("/exit")
	s.exit()
}

// A mark loses nothing when another comes to it: a sub-agent begun under
// one hold and sent a message under the next, and a turn that the news of
// two pieces of held work share, are held until both are lifted, and what
// they begin is marked with both whatever is lifted then.
func TestAMarkKeepsEveryHold(t *testing.T) {
	for name, who := range map[string]string{"a sub-agent": "a1", "a turn": ""} {
		var b boxes
		l := &live{contribs: []joined{{c: b.contribution()}}}
		l.hold.told.Store(true) // (there is nobody to tell that the turn is held)
		add := func(mark string) {
			t.Helper()
			if who != "" {
				l.keepHeld(&l.hold.agents, who, mark)
			} else if _, err := l.holdTurnLines(context.Background(), agent.LineInfo{Prompt: agent.Prompt{Meta: map[string]any{metaHeld: mark}}}); err != nil {
				t.Fatal(err)
			}
		}
		is := func(held, mark string) {
			t.Helper()
			if got := l.holdFor(who); got != held {
				t.Errorf("%s is held for %q, want %q", name, got, held)
			}
			if got := l.markFor(who); got != mark {
				t.Errorf("what %s begins is marked %q, want %q", name, got, mark)
			}
		}
		is("", "")
		add("box2")
		is("begun under box2", "box2")
		b.tell("desk")
		is("held by desk", "box2\ndesk") // the session's hold ends first
		add("desk")
		add("desk\nbox2")
		b.tell("")
		is("begun under box2 and desk", "box2\ndesk")
		b.trust("desk", true)
		is("begun under box2", "box2\ndesk")
		b.trust("box2", true)
		is("", "box2\ndesk")
		b.trust("desk", false)
		is("begun under desk", "box2\ndesk")
	}
}

// The marks of sub-agents come back as the session starts again, each from
// the last entry that has it, an older gnosh's with every mark in it among
// them, and the hundredth costs the session's file no more than the first
// (item 508).
func TestTheMarksOfSubAgentsStayInTheFile(t *testing.T) {
	ts, err := transcript.New(t.TempDir()).Create(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer ts.Close()
	if _, err := ts.Append(transcript.MetaEntry(metaHolds, `{"work":{"bg1":"box2"},"agents":{"a-1":"box2","a-2":"box2"}}`)); err != nil {
		t.Fatal(err)
	}
	size := func() int64 {
		t.Helper()
		info, err := os.Stat(ts.Path())
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	l := &live{ts: ts}
	l.restoreHolds()
	mark := func(id, mark string) (bytes int64) {
		was := size()
		l.keepHeld(&l.hold.agents, id, mark)
		return size() - was
	}
	first := mark("a000", "box2")
	for i := range 98 {
		mark(fmt.Sprintf("a%03d", i+1), "box2")
	}
	if last := mark("a099", "box2"); last != first {
		t.Errorf("the hundredth sub-agent's mark took %d bytes of the session's file, and the first's %d", last, first)
	}
	mark("a007", "desk")
	mark("a-2", "desk")

	l = &live{ts: ts}
	l.restoreHolds()
	if n := len(l.hold.agents); n != 102 {
		t.Errorf("%d sub-agents came back marked, want 102", n)
	}
	for id, want := range map[string]string{"a-1": "box2", "a-2": "box2\ndesk", "a000": "box2", "a007": "box2\ndesk", "a099": "box2"} {
		if got := l.workMark(id); got != want {
			t.Errorf("the sub-agent %s came back marked %q, want %q", id, got, want)
		}
	}
}
