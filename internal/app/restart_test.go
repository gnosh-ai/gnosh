package app

import (
	"github.com/gnosh-ai/gnosh/internal/buildinfo"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// /restart ends the session and starts gnosh again in it, once nothing
// runs that it would stop: the same flags, and --resume=<the session> for
// the prompt and the choice of conversation. While work runs in the
// background it is not refused: it waits, and happens by itself when the
// work has ended, with nothing stopped for it. A newer gnosh installed
// over the program file is said once.
func TestRestart(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Text: "Hi."},
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"sleep 60","run_in_background":true}`}}},
		apptest.Reply{Text: "It sleeps."},
		apptest.Reply{Text: "Noted that it was stopped."},
	)
	exe := filepath.Join(t.TempDir(), "gnosh")
	if err := os.WriteFile(exe, []byte("the build that runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	var started [][]string
	s := sitWith(t, w, func(o *Options) {
		o.Executable = exe
		o.RestartLook = 20 * time.Millisecond
		o.Relaunch = func(args, env []string) error {
			started = append(started, args)
			if !slices.Contains(env, RestartedEnv+"="+buildinfo.BuildID) {
				t.Errorf("the gnosh /restart starts is not told it was restarted, and from which build: %q", env)
			}
			if len(w.Sessions()) != 1 {
				t.Errorf("gnosh starts again with %d session files", len(w.Sessions()))
			}
			return os.ErrPermission
		}
	}, "-y", "--allowedTools", "Read", "say hi")
	s.see("Hi.")
	s.see("-- done in ")

	s.typeLine("start a long job")
	s.see("It sleeps.")
	// A newer gnosh is installed, by rename as an install does it. The
	// session says so, and that it goes over to it by itself; the work in
	// the background holds that back.
	if err := os.WriteFile(exe+".new", []byte("a newer build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(exe+".new", exe); err != nil {
		t.Fatal(err)
	}
	s.seeAnywhere("A newer gnosh has been installed since this one started: this session starts again in it by itself, once nothing runs in it and nothing is typed. Nothing is stopped for it.")

	// What runs in the background would be stopped, so /restart waits for
	// it, and says so (it was refused until 7 December 2026: "this is
	// still running in the background, and would be stopped ... /restart
	// once it has ended").
	s.typeLine("/restart")
	s.see("gnosh starts again in this session by itself once this has ended: bg1 (sleep 60). Nothing is stopped for it; /tasks stop <id> ends a command sooner.")
	time.Sleep(200 * time.Millisecond)
	if len(started) != 0 {
		t.Fatalf("gnosh started again with work in the background: %q", started)
	}
	s.typeLine("/tasks stop bg1")
	s.see("bg1 is stopped")
	// (Its end is a turn of its own, and the restart waits for turns.)
	s.see("Noted that it was stopped.")
	// Nobody asks again: it happens by itself.
	s.see("gnosh starts again, the newer one, in this session: what /restart waited for has ended.")
	if code := s.exit(); code != 1 {
		t.Errorf("exit code %d, want 1 for a start that failed", code)
	}
	id := strings.TrimSuffix(filepath.Base(w.Sessions()[0]), ".jsonl")
	want := []string{"--allowedTools=Read", "--dangerously-skip-permissions", "--resume=" + id}
	if len(started) != 1 || !slices.Equal(started[0], want) {
		t.Errorf("gnosh started again with %q, want %q", started, want)
	}
	has(t, "a start that failed", s.errs.String(), "gnosh could not start again (permission denied). The session is kept: gnosh --allowedTools=Read --dangerously-skip-permissions --resume="+id+" opens it again.")
	if n := strings.Count(s.out.String(), "A newer gnosh has been installed"); n != 1 {
		t.Errorf("the newer gnosh was said %d times", n)
	}

	// A session opened from its file is opened from its file again.
	path := w.Sessions()[0]
	started = nil
	s = sitWith(t, w, func(o *Options) {
		o.Executable = exe
		o.Relaunch = func(args, env []string) error {
			started = append(started, args)
			return os.ErrPermission
		}
	}, "-r", path)
	s.see("Type a prompt and Enter.")
	s.typeLine("/restart")
	s.see("gnosh starts again, in this session.")
	s.exit()
	if len(started) != 1 || !slices.Equal(started[0], []string{"--permission-mode=default", "--resume=" + path}) {
		t.Errorf("gnosh started again with %q", started)
	}

	// A gnosh that cannot start itself again says how to go on, and says
	// nothing of builds.
	w = apptest.NewWorld(t, apptest.Reply{Text: "Hi."})
	s = sit(t, w)
	s.see("Type a prompt and Enter.")
	s.typeLine("/restart")
	s.see("this gnosh cannot start itself again. /exit ends the session, and gnosh -r ")
	s.typeLine("/exit")
	if code := s.exit(); code != 0 {
		t.Errorf("exit code %d", code)
	}
}

// A session that has written nothing yet has no file to resume: /restart
// (and /background) start gnosh again under its id.
func TestRestartBeforeAnything(t *testing.T) {
	w := apptest.NewWorld(t)
	var started [][]string
	s := sitWith(t, w, func(o *Options) {
		o.Relaunch = func(args, env []string) error {
			started = append(started, args)
			return os.ErrPermission
		}
	})
	s.see("Type a prompt and Enter.")
	s.typeLine("/restart")
	s.see("gnosh starts again, in this session.")
	s.exit()
	m := regexp.MustCompile(`session (\S+) in `).FindStringSubmatch(s.out.String())
	if m == nil {
		t.Fatalf("no session id on the screen:\n%s", s.out.String())
	}
	if len(started) != 1 || !slices.Equal(started[0], []string{"--permission-mode=default", "--session-id=" + m[1]}) {
		t.Errorf("gnosh started again with %q", started)
	}
}

// A session goes over to a newer gnosh by itself: the person installs it
// once, and no session is restarted by hand (Jae, 7 December 2026: "it
// should be easier to restart. i'd rather not have to do it manually on
// every one, nor to kill tasks"). The program file is tried first: one
// that does not start is said once and not gone over to; the next one
// that starts is. A session that sits idle needs no turn for it.
func TestSessionGoesOverToANewerGnoshByItself(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "Hi."})
	exe := filepath.Join(t.TempDir(), "gnosh")
	install := func(contents string) {
		t.Helper()
		if err := os.WriteFile(exe+".new", []byte(contents), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(exe+".new", exe); err != nil {
			t.Fatal(err)
		}
	}
	install("the build that runs")
	var mu sync.Mutex
	var started [][]string
	var tried int
	var broken error
	s := sitWith(t, w, func(o *Options) {
		o.Executable = exe
		o.RestartLook = 20 * time.Millisecond
		o.Starts = func(program string) error {
			mu.Lock()
			defer mu.Unlock()
			if program != exe {
				t.Errorf("the program tried is %s, want %s", program, exe)
			}
			tried++
			return broken
		}
		o.Relaunch = func(args, env []string) error {
			mu.Lock()
			defer mu.Unlock()
			started = append(started, args)
			return os.ErrPermission
		}
	}, "-y", "say hi")
	s.see("Hi.")
	s.see("-- done in ")
	count := func() (int, int) {
		mu.Lock()
		defer mu.Unlock()
		return len(started), tried
	}

	// Nothing was installed: nothing is tried, and nothing starts.
	time.Sleep(150 * time.Millisecond)
	if n, tr := count(); n != 0 || tr != 0 {
		t.Fatalf("with no newer gnosh: started %d times, tried %d times", n, tr)
	}

	// One that does not start.
	mu.Lock()
	broken = os.ErrInvalid
	mu.Unlock()
	install("a newer build, which does not start")
	s.see("A newer gnosh has been installed since this one started: this session starts again in it by itself, once nothing runs in it and nothing is typed. Nothing is stopped for it.")
	s.see("The newer gnosh that was installed does not start (invalid argument), so this session stays in the one it runs. /restart goes over to it all the same.")
	time.Sleep(200 * time.Millisecond)
	if n, tr := count(); n != 0 || tr != 1 {
		t.Fatalf("with a gnosh that does not start: started %d times, tried %d times, want 0 and 1", n, tr)
	}
	if n := strings.Count(s.out.String(), "does not start"); n != 1 {
		t.Errorf("a gnosh that does not start was said %d times", n)
	}

	// One that starts: the idle session goes over to it, with nothing
	// typed and no turn.
	mu.Lock()
	broken = nil
	mu.Unlock()
	install("a newer build that starts")
	s.see("gnosh starts again in this session by itself, in the newer one that was installed.")
	if code := s.exit(); code != 1 {
		t.Errorf("exit code %d, want 1 for a start that failed", code)
	}
	id := strings.TrimSuffix(filepath.Base(w.Sessions()[0]), ".jsonl")
	mu.Lock()
	defer mu.Unlock()
	if len(started) != 1 || !slices.Contains(started[0], "--resume="+id) || !slices.Contains(started[0], "--dangerously-skip-permissions") {
		t.Errorf("gnosh started again with %q, want once, with --resume=%s and the permission mode", started, id)
	}
	if n := strings.Count(s.out.String(), "A newer gnosh has been installed"); n != 1 {
		t.Errorf("the newer gnosh was said %d times", n)
	}
}

// Work in the background holds the session's own restart back, and nothing
// is stopped for it: the command runs to its end, the model reads how it
// ended, and then gnosh starts again by itself.
func TestOwnRestartWaitsForWorkInTheBackground(t *testing.T) {
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"sleep 2; echo slept","run_in_background":true}`}}},
		apptest.Reply{Text: "It sleeps."},
		apptest.Reply{Text: "It has ended by itself."},
	)
	exe := filepath.Join(t.TempDir(), "gnosh")
	if err := os.WriteFile(exe, []byte("the build that runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var started [][]string
	s := sitWith(t, w, func(o *Options) {
		o.Executable = exe
		o.RestartLook = 20 * time.Millisecond
		o.Starts = func(string) error { return nil }
		o.Relaunch = func(args, env []string) error {
			mu.Lock()
			defer mu.Unlock()
			started = append(started, args)
			return os.ErrPermission
		}
	}, "-y", "sleep a little in the background")
	s.see("It sleeps.")
	if err := os.WriteFile(exe+".new", []byte("a newer build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(exe+".new", exe); err != nil {
		t.Fatal(err)
	}
	s.seeAnywhere("A newer gnosh has been installed since this one started")
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	early := len(started)
	mu.Unlock()
	if early != 0 {
		t.Fatalf("gnosh started again while the command ran in the background")
	}
	// The command ends by itself; its end is a turn; then the restart.
	s.see("It has ended by itself.")
	s.see("gnosh starts again in this session by itself, in the newer one that was installed.")
	if code := s.exit(); code != 1 {
		t.Errorf("exit code %d, want 1 for a start that failed", code)
	}
	has(t, "what the model was told of the command", string(w.Model.Requests()[2].Body), "bg1", "finished")
	if strings.Contains(s.out.String(), "was stopped") {
		t.Errorf("something was stopped for the restart:\n%s", s.out.String())
	}
}
