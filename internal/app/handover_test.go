package app

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/app/apptest"
)

// restarts stands in for the exec of a restart. The gnosh that goes waits
// in Relaunch, as a process that became another program never comes back,
// while the test runs the gnosh that starts with what Relaunch was given.
type restarts struct {
	t      *testing.T
	starts chan [2][]string
	goOn   chan struct{}
	once   sync.Once
}

func newRestarts(t *testing.T) *restarts {
	return &restarts{t: t, starts: make(chan [2][]string, 4), goOn: make(chan struct{})}
}

// relaunch is Options.Relaunch.
func (r *restarts) relaunch(args, env []string) error {
	r.starts <- [2][]string{args, env}
	<-r.goOn
	return errors.New("the gnosh that took over has ended")
}

// next waits for the gnosh that goes to start the next one, and returns
// the arguments and the environment it gave it.
func (r *restarts) next() (args, env []string) {
	r.t.Helper()
	select {
	case st := <-r.starts:
		return st[0], st[1]
	case <-time.After(patience):
		r.t.Fatal("gnosh did not start again")
	}
	return nil, nil
}

// release lets the gnosh that went come back from Relaunch, and end.
func (r *restarts) release() { r.once.Do(func() { close(r.goOn) }) }

// processRuns reports whether pid is a process that runs (a zombie has
// ended).
func processRuns(pid int) bool {
	if err := syscall.Kill(pid, 0); err != nil {
		return false
	}
	if runtime.GOOS == "linux" {
		stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			return false
		}
		if i := strings.LastIndexByte(string(stat), ')'); i >= 0 && strings.HasPrefix(string(stat[i+1:]), " Z") {
			return false
		}
	}
	return true
}

// waitsForGo is a command that prints its shell's pid, then waits for a
// file named go in the folder it runs in, prints "two" and ends with exit
// status 3: a test lets it end when it has looked at it.
const waitsForGo = `echo shell=$$; until [ -e go ]; do sleep 0.05; done; echo two; exit 3`

var shellPid = regexp.MustCompile(`shell=(\d+)`)

// pidOfShell finds the pid waitsForGo printed in the output file the
// session names.
func pidOfShell(t *testing.T, w *apptest.World) int {
	t.Helper()
	deadline := time.Now().Add(patience)
	for {
		for _, body := range w.Model.Requests() {
			if m := regexp.MustCompile(`[^\s"\\]+bg1\.out`).FindString(string(body.Body)); m != "" {
				if data, err := os.ReadFile(m); err == nil {
					if p := shellPid.FindSubmatch(data); p != nil {
						pid, _ := strconv.Atoi(string(p[1]))
						return pid
					}
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the background command's shell was not found")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A command that runs in the background runs on through a restart, where
// it held one back before (Jae, 7 December 2026: "it should be easier to
// restart. i'd rather not have to do it manually on every one, nor to kill
// tasks"): /restart happens at once and says what runs on, the gnosh that
// starts lists the command as running, by the same id, and when the
// command ends there, the model is told how, with the whole of its
// output.
func TestCommandInTheBackgroundRunsOnThroughARestart(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no handover on this system")
	}
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"` + waitsForGo + `","description":"count to two","run_in_background":true}`}}},
		apptest.Reply{Text: "It counts."},
		apptest.Reply{Text: "It failed with 3."},
	)
	exe := filepath.Join(t.TempDir(), "gnosh")
	if err := os.WriteFile(exe, []byte("the build that runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	asked := 0
	set := func(o *Options) {
		o.Executable = exe
		o.RestartLook = 20 * time.Millisecond
		o.HandsOver = func(program string) error {
			mu.Lock()
			defer mu.Unlock()
			if program != exe {
				t.Errorf("the program asked about a handover is %s, want %s", program, exe)
			}
			asked++
			return nil
		}
	}
	r := newRestarts(t)
	s := sitWith(t, w, func(o *Options) {
		set(o)
		o.Relaunch = r.relaunch
	}, "-y", "count to two in the background")
	t.Cleanup(r.release)
	s.see("It counts.")
	s.see("-- done in ")
	pid := pidOfShell(t, w)

	s.typeLine("/restart")
	s.see("gnosh starts again, in this session. In the background bg1 (count to two) runs on through it.")
	args, env := r.next()
	id := strings.TrimSuffix(filepath.Base(w.Sessions()[0]), ".jsonl")
	if !slices.Contains(args, "--resume="+id) {
		t.Errorf("gnosh started again with %q, want the session resumed", args)
	}
	file := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, HandoffEnv+"="); ok {
			file = v
		}
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the gnosh that starts is not handed the background commands: %q (%v)", file, err)
	}
	if !processRuns(pid) {
		t.Fatalf("the command was stopped by the restart")
	}
	if strings.Contains(s.out.String(), "once this has ended") {
		t.Errorf("the restart waited for the command:\n%s", s.out.String())
	}

	// The gnosh that starts.
	s2 := sitWith(t, w, func(o *Options) {
		set(o)
		o.Environ = env
		o.Relaunch = func(args, env []string) error { return os.ErrPermission }
	}, args...)
	s2.seeAnywhere("Through the restart bg1 (count to two) went on running in the background.")
	if _, err := os.Stat(file); err == nil {
		t.Errorf("the handover's file is still there once it is taken")
	}
	s2.typeLine("/tasks")
	s2.see("bg1  running")
	s2.see("/tasks stop <id> stops one.")
	if !processRuns(pid) {
		t.Fatalf("the command did not come through the restart")
	}
	// It ends, in the gnosh that took it over, and the model is told.
	if err := os.WriteFile(filepath.Join(w.Dir, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s2.see("It failed with 3.")
	reqs := w.Model.Requests()
	told := string(reqs[len(reqs)-1].Body)
	has(t, "what the model was told of the command's end", told, "bg1", "count to two", "exit code 3")
	out := regexp.MustCompile(`[^\s"\\]+bg1\.out`).FindString(told)
	if data, err := os.ReadFile(out); err != nil || !regexp.MustCompile(`^shell=\d+\ntwo\n$`).Match(data) {
		t.Errorf("the output file %s holds %q (%v), want what was printed before and after the restart", out, data, err)
	}
	s2.typeLine("/exit")
	if code := s2.exit(); code != 0 {
		t.Errorf("the gnosh that took over ended with %d", code)
	}
	r.release()
	s.exit()
	if strings.Contains(s.errs.String(), "were stopped") {
		t.Errorf("the gnosh that went stopped what another had taken over:\n%s", s.errs.String())
	}
	for _, screen := range []string{s.out.String(), s2.out.String()} {
		if strings.Contains(screen, "was stopped") {
			t.Errorf("something was stopped for the restart:\n%s", screen)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if asked != 1 {
		t.Errorf("the program file was asked %d times whether a handover to it works, want once", asked)
	}
}

// A Monitor's command runs on through a restart as well (Jae, 12 December
// 2026, of a /restart that waited for a Monitor watching for messages from
// other machines: "can't it restart immediately?"): /restart happens at
// once and says so, and what the command prints after the restart reaches
// the model in the gnosh that took it over.
func TestMonitorRunsOnThroughARestart(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no handover on this system")
	}
	const watches = `until [ -e go ]; do sleep 0.05; done; echo a-message-came; until [ -e end ]; do sleep 0.05; done`
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Monitor", Args: `{"command":"` + watches + `","description":"messages"}`}}},
		apptest.Reply{Text: "Watching."},
		apptest.Reply{Text: "A message came."},
	)
	exe := filepath.Join(t.TempDir(), "gnosh")
	if err := os.WriteFile(exe, []byte("the build that runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	set := func(o *Options) {
		o.Executable = exe
		o.RestartLook = 20 * time.Millisecond
		o.HandsOver = func(string) error { return nil }
	}
	r := newRestarts(t)
	s := sitWith(t, w, func(o *Options) {
		set(o)
		o.Relaunch = r.relaunch
	}, "-y", "watch for messages")
	t.Cleanup(r.release)
	s.see("Watching.")
	s.see("-- done in ")

	s.typeLine("/restart")
	s.see("gnosh starts again, in this session. In the background bg1 (messages) runs on through it.")
	args, env := r.next()
	if strings.Contains(s.out.String(), "once this has ended") {
		t.Errorf("the restart waited for the Monitor:\n%s", s.out.String())
	}

	// The gnosh that starts.
	s2 := sitWith(t, w, func(o *Options) {
		set(o)
		o.Environ = env
		o.Relaunch = func(args, env []string) error { return os.ErrPermission }
	}, args...)
	s2.seeAnywhere("Through the restart bg1 (messages) went on running in the background.")
	if err := os.WriteFile(filepath.Join(w.Dir, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s2.see("A message came.")
	reqs := w.Model.Requests()
	has(t, "what the model was passed after the restart", string(reqs[len(reqs)-1].Body), "bg1", "a-message-came")
	s2.typeLine("/exit")
	s2.exit()
	r.release()
	s.exit()
	if screen := s.out.String() + s.errs.String(); strings.Contains(screen, "was stopped") || strings.Contains(screen, "were stopped") {
		t.Errorf("something was stopped for the restart:\n%s", screen)
	}
}

// A session goes over to a newer gnosh by itself with a command running in
// the background, and says beforehand that the command runs on; and the
// model's Restart is not put off by one either: it happens as its turn
// ends, and the gnosh that starts tells the model that the command went on
// running.
func TestRestartsByThemselvesCarryACommandInTheBackground(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no handover on this system")
	}
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"` + waitsForGo + `","description":"count to two","run_in_background":true}`}}},
		apptest.Reply{Text: "It counts."},
		// In the second gnosh: the person asks, and the model restarts.
		apptest.Reply{Calls: []apptest.Call{{ID: "c2", Name: "Restart", Args: `{"reason":"a setting changed"}`}}},
		// In the third: the turn after the restart, and the command's end.
		apptest.Reply{Text: "Back."},
		apptest.Reply{Text: "It failed with 3."},
	)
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
	set := func(o *Options) {
		o.Executable = exe
		o.RestartLook = 20 * time.Millisecond
		o.Starts = func(string) error { return nil }
		o.HandsOver = func(string) error { return nil }
	}
	r := newRestarts(t)
	s := sitWith(t, w, func(o *Options) {
		set(o)
		o.Relaunch = r.relaunch
	}, "-y", "count to two in the background")
	t.Cleanup(r.release)
	s.see("It counts.")
	s.see("-- done in ")
	pid := pidOfShell(t, w)

	// A newer gnosh is installed: the session goes over to it, with the
	// command running.
	install("a newer build")
	s.seeAnywhere("A newer gnosh has been installed since this one started: this session starts again in it by itself, once no turn runs and nothing is typed. Nothing is stopped for it. In the background bg1 (count to two) runs on through it.")
	s.seeAnywhere("gnosh starts again in this session by itself, in the newer one that was installed. In the background bg1 (count to two) runs on through it.")
	args, env := r.next()

	r2 := newRestarts(t)
	s2 := sitWith(t, w, func(o *Options) {
		set(o)
		o.Environ = env
		o.Relaunch = r2.relaunch
	}, args...)
	t.Cleanup(r2.release)
	s2.seeAnywhere("Through the restart bg1 (count to two) went on running in the background.")
	if !processRuns(pid) {
		t.Fatalf("the command did not come through the session's own restart")
	}

	// The model's Restart, with the command still running.
	s2.typeLine("restart yourself")
	s2.seeAnywhere("gnosh starts again in this session, at the model's call (a setting changed). In the background bg1 (count to two) runs on through it.")
	args, env = r2.next()
	s3 := sitWith(t, w, func(o *Options) {
		set(o)
		o.Environ = env
		o.Relaunch = func(args, env []string) error { return os.ErrPermission }
	}, args...)
	s3.see("Back.")
	if !processRuns(pid) {
		t.Fatalf("the command did not come through the model's restart")
	}
	reqs := w.Model.Requests()
	has(t, "what the model was told after its restart", string(reqs[len(reqs)-1].Body),
		"gnosh has started again in this session, at your Restart call (a setting changed)",
		"In the background bg1 (count to two) went on running through the restart; you are told when it ends, as before.")
	if err := os.WriteFile(filepath.Join(w.Dir, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s3.see("It failed with 3.")
	reqs = w.Model.Requests()
	has(t, "what the model was told of the command's end", string(reqs[len(reqs)-1].Body), "bg1", "exit code 3")
	s3.typeLine("/exit")
	s3.exit()
	r2.release()
	s2.exit()
	r.release()
	s.exit()
	for _, screen := range []string{s.out.String(), s2.out.String(), s3.out.String()} {
		if strings.Contains(screen, "was stopped") || strings.Contains(screen, "once this has ended") {
			t.Errorf("a restart stopped something, or waited for the command:\n%s", screen)
		}
	}
}

// Where the program file says no to a handover, a restart waits for the
// command, as it did before there was one; and when gnosh cannot start
// again after all, the commands it would have carried over are stopped
// with the session, and it says so.
func TestRestartWithoutAHandover(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no handover on this system")
	}
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"` + waitsForGo + `","description":"count to two","run_in_background":true}`}}},
		apptest.Reply{Text: "It counts."},
		apptest.Reply{Text: "Noted that it was stopped."},
	)
	exe := filepath.Join(t.TempDir(), "gnosh")
	if err := os.WriteFile(exe, []byte("the build that runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var no error = errors.New("this gnosh takes over a handover of form 2, not of form \"1\"")
	started := 0
	s := sitWith(t, w, func(o *Options) {
		o.Executable = exe
		o.RestartLook = 20 * time.Millisecond
		o.HandsOver = func(string) error {
			mu.Lock()
			defer mu.Unlock()
			return no
		}
		o.Relaunch = func(args, env []string) error {
			mu.Lock()
			defer mu.Unlock()
			started++
			for _, kv := range env {
				if strings.HasPrefix(kv, HandoffEnv+"=") && no != nil {
					t.Errorf("a gnosh that takes no handover over was handed one")
				}
			}
			return os.ErrPermission
		}
	}, "-y", "count to two in the background")
	s.see("It counts.")
	s.see("-- done in ")
	pid := pidOfShell(t, w)
	s.typeLine("/restart")
	s.see("gnosh starts again in this session by itself once this has ended: bg1 (count to two). Nothing is stopped for it; /tasks stop <id> ends a command sooner.")
	time.Sleep(150 * time.Millisecond)
	mu.Lock()
	early := started
	mu.Unlock()
	if early != 0 || !processRuns(pid) {
		t.Fatalf("with no handover the restart did not wait for the command: started %d times, the command runs: %v", early, processRuns(pid))
	}
	s.typeLine("/tasks stop bg1")
	s.see("bg1 is stopped")
	s.see("Noted that it was stopped.")
	if code := s.exit(); code != 1 {
		t.Errorf("exit code %d, want 1 for a start that failed", code)
	}

	// With a handover, and a start that fails: nothing is stopped for it
	// either. gnosh stays with the command until it has ended, and says
	// so: a restart that fails must not cost a command that ran for hours.
	w = apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"` + waitsForGo + `","description":"count to two","run_in_background":true}`}}},
		apptest.Reply{Text: "It counts."},
	)
	mu.Lock()
	no = nil
	mu.Unlock()
	s = sitWith(t, w, func(o *Options) {
		o.Executable = exe
		o.HandsOver = func(string) error { return nil }
		o.Relaunch = func(args, env []string) error { return os.ErrPermission }
	}, "-y", "count to two in the background")
	s.see("It counts.")
	s.see("-- done in ")
	pid = pidOfShell(t, w)
	s.typeLine("/restart")
	s.see("gnosh starts again, in this session. In the background bg1 (count to two) runs on through it.")
	stays := "in the background bg1 (count to two) still runs, and nothing is stopped: gnosh stays here until that has ended (a signal, Ctrl+C, stops it). The output goes on into "
	deadline := time.Now().Add(patience)
	for !strings.Contains(s.errs.String(), stays) {
		if time.Now().After(deadline) {
			t.Fatalf("gnosh did not say that it stays with the command:\n%s", s.errs.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	has(t, "a start that failed", s.errs.String(), "gnosh could not start again (permission denied). The session is kept: gnosh ", "opens it again.")
	time.Sleep(100 * time.Millisecond)
	select {
	case code := <-s.done:
		t.Fatalf("gnosh ended (%d) while the command it stays with ran", code)
	default:
	}
	if !processRuns(pid) {
		t.Fatalf("the command was stopped by a restart that failed")
	}
	out := regexp.MustCompile(`The output goes on into (\S+bg1\.out), and stays there\.`).FindStringSubmatch(s.errs.String())
	if out == nil {
		t.Fatalf("no output file named:\n%s", s.errs.String())
	}
	if err := os.WriteFile(filepath.Join(w.Dir, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if code := s.exit(); code != 1 {
		t.Errorf("exit code %d, want 1 for a start that failed", code)
	}
	if processRuns(pid) {
		t.Errorf("the command (pid %d) outlived the gnosh that stayed with it", pid)
	}
	// Its output is whole, and still there: nobody has read how it ended.
	if data, err := os.ReadFile(out[1]); err != nil || !regexp.MustCompile(`^shell=\d+\ntwo\n$`).Match(data) {
		t.Errorf("the output file %s holds %q (%v), want all the command printed", out[1], data, err)
	}
}

// When the gnosh that starts does not come to open the session (here: it
// is started with a flag it does not know), the commands it was handed
// are not stopped either: it stays with them until they have ended.
func TestGnoshThatDoesNotOpenTheSessionStaysWithItsCommands(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no handover on this system")
	}
	w := apptest.NewWorld(t,
		apptest.Reply{Calls: []apptest.Call{{ID: "c1", Name: "Bash", Args: `{"command":"` + waitsForGo + `","description":"count to two","run_in_background":true}`}}},
		apptest.Reply{Text: "It counts."},
	)
	exe := filepath.Join(t.TempDir(), "gnosh")
	if err := os.WriteFile(exe, []byte("the build that runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := newRestarts(t)
	s := sitWith(t, w, func(o *Options) {
		o.Executable = exe
		o.HandsOver = func(string) error { return nil }
		o.Relaunch = r.relaunch
	}, "-y", "count to two in the background")
	t.Cleanup(r.release)
	s.see("It counts.")
	s.see("-- done in ")
	pid := pidOfShell(t, w)
	s.typeLine("/restart")
	args, env := r.next()

	o := testOptions(w, append([]string{"--no-such-flag"}, args...)...)
	o.Environ = env
	go func() {
		// The command ends a moment after the gnosh that stays with it has
		// said so.
		time.Sleep(400 * time.Millisecond)
		os.WriteFile(filepath.Join(w.Dir, "go"), nil, 0o644)
	}()
	res := runWith(t, t.Context(), o)
	if res.code == 0 {
		t.Errorf("a gnosh started with a flag it does not know ended with 0")
	}
	has(t, "what the gnosh that did not open the session said", res.err,
		"in the background bg1 (count to two) still runs, and nothing is stopped: gnosh stays here until that has ended (a signal, Ctrl+C, stops it). The output goes on into ")
	if processRuns(pid) {
		t.Errorf("the command (pid %d) outlived the gnosh that stayed with it", pid)
	}
	out := regexp.MustCompile(`The output goes on into (\S+bg1\.out), and stays there\.`).FindStringSubmatch(res.err)
	if out == nil {
		t.Fatalf("no output file named:\n%s", res.err)
	}
	if data, err := os.ReadFile(out[1]); err != nil || !regexp.MustCompile(`^shell=\d+\ntwo\n$`).Match(data) {
		t.Errorf("the output file %s holds %q (%v), want what the command printed before and after the restart", out[1], data, err)
	}
	r.release()
	s.exit()
	if strings.Contains(s.errs.String(), "still runs") {
		t.Errorf("the gnosh that went stayed with commands another had taken over:\n%s", s.errs.String())
	}
}
