package shelltool

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// handOver lets go of a's commands and has b take them over, as a restart
// does it but for the exec: the file is written, read and gone.
func handOver(t *testing.T, a, b *Manager, tag string) (lost []string) {
	t.Helper()
	h, err := a.HandOver(tag)
	if err != nil {
		t.Fatalf("HandOver: %v", err)
	}
	path, err := h.Commit()
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	got, err := ReadHandoff(path)
	if err != nil {
		t.Fatalf("ReadHandoff: %v", err)
	}
	if got.Tag != tag {
		t.Errorf("the handover's tag is %q, want %q", got.Tag, tag)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the handover's file is still there once it is read (%v)", err)
	}
	return b.Adopt(got)
}

// endOf waits for the news of an end.
func endOf(t *testing.T, ended <-chan Ended) Ended {
	t.Helper()
	select {
	case e := <-ended:
		return e
	case <-time.After(15 * time.Second):
		t.Fatal("gave up waiting for the news of a command's end")
	}
	return Ended{}
}

// A command that runs in the background runs on when its manager hands it
// to another (Jae, 7 December 2026: "it should be easier to restart. i'd
// rather not have to do it manually on every one, nor to kill tasks"):
// nothing is sent to it, what it printed before and after is one output in
// one file, and the manager that took it over tells of its end, with its
// exit status.
func TestBackgroundCommandRunsOnThroughAHandover(t *testing.T) {
	if !canHandOver {
		t.Skip("no handover on this system")
	}
	a := newManager(t, Options{OnEnd: func(e Ended) { t.Errorf("the manager that handed over told of an end: %s", e.Summary) }})
	env := newEnv(t)
	res := run(t, t.Context(), a, BashName, env, args{argCommand: "printf one; sleep 0.5; printf two; exit 3", argDescription: "count to two", argBackground: true})
	if res.IsError {
		t.Fatalf("the command did not start: %v", res.Content)
	}
	eventually(t, "the first of the output", func() bool { ts := a.Tasks(); return len(ts) == 1 && ts[0].OutputBytes == 3 })
	was := a.Tasks()[0]
	if !was.HandsOver || !a.Carries() {
		t.Fatalf("a command in the background is not said to run on through a handover: HandsOver %v, Carries %v", was.HandsOver, a.Carries())
	}

	ended := make(chan Ended, 4)
	b := newManager(t, Options{OnEnd: func(e Ended) { ended <- e }})
	if lost := handOver(t, a, b, "session-1"); len(lost) > 0 {
		t.Fatalf("lost in the handover: %q", lost)
	}
	ts := b.Tasks()
	if len(ts) != 1 || ts[0].ID != "bg1" || ts[0].PID != was.PID || ts[0].OutputFile != was.OutputFile || !ts[0].Started.Equal(was.Started) || ts[0].Description != "count to two" {
		t.Fatalf("the manager that took over lists %+v, want the command as it was: %+v", ts, was)
	}
	e := endOf(t, ended)
	if e.ID != "bg1" || e.Reason != ReasonExited || e.ExitCode != 3 || e.Tail != "onetwo" {
		t.Errorf("the end told of is %+v, want bg1 exited with code 3 and the tail \"onetwo\"", e)
	}
	if !strings.Contains(e.Summary, "bg1 (count to two) failed with exit code 3") {
		t.Errorf("the summary is %q", e.Summary)
	}
	if out, err := os.ReadFile(was.OutputFile); err != nil || string(out) != "onetwo" {
		t.Errorf("the output file holds %q (%v), want what was printed before and after the handover", out, err)
	}
	// The ids go on where they were, and so do the files' names.
	res = run(t, t.Context(), b, BashName, env, args{argCommand: "true", argBackground: true})
	if id, _ := res.Meta[metaTaskID].(string); id != "bg2" {
		t.Errorf("the next background command is %q, want bg2: %v", id, res.Content)
	}
	endOf(t, ended)
	if got := bash(t, b, env, "echo here"); printed(got) != "here" {
		t.Errorf("a command after the handover printed %q", printed(got))
	}
	// Nothing more starts in the manager that handed over.
	input, _ := json.Marshal(args{argCommand: "echo late"})
	if got, err := toolNamed(t, a, BashName).Run(t.Context(), core.ToolCall{ID: "late", Name: BashName, Input: input}, env); err == nil {
		t.Errorf("the manager that handed over still runs commands: %v", got.Content)
	}
}

// The handover's check does a handover as a restart does it: the process
// becomes its own program again, in the middle of a command, and the
// command's output and exit status come through.
func TestHandoverCheck(t *testing.T) {
	if !canHandOver {
		t.Skip("no handover on this system")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHandoverCheckHelper$")
	cmd.Env = append(os.Environ(), checkHelperEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ok "+strconv.Itoa(HandoffVersion)+"\n") {
		t.Fatalf("the check failed (%v):\n%s", err, out)
	}
	// A form this gnosh does not take over is said, and nothing is tried.
	var said strings.Builder
	if code := handoverCheck("99", nil, &said, &said); code != 2 || !strings.Contains(said.String(), "takes over a handover of form 1, not of form \"99\"") {
		t.Errorf("another form: exit status %d, said %q", code, said.String())
	}
	if !IsHandoverCheck([]string{HandoverCheckFlag + "=1"}) || IsHandoverCheck([]string{HandoverCheckFlag}) || IsHandoverCheck([]string{HandoverCheckFlag + "=1", "x"}) {
		t.Errorf("IsHandoverCheck takes the wrong command lines")
	}
}

// checkHelperEnv marks the process TestHandoverCheck starts.
const checkHelperEnv = "GNOSH_SHELLTOOL_CHECK_HELPER"

// TestHandoverCheckHelper is the program of TestHandoverCheck: it runs the
// check, which becomes this test binary again half way.
func TestHandoverCheckHelper(t *testing.T) {
	if os.Getenv(checkHelperEnv) == "" {
		t.Skip("the helper of TestHandoverCheck")
	}
	os.Exit(handoverCheck(strconv.Itoa(HandoffVersion), []string{os.Args[0], "-test.run=^TestHandoverCheckHelper$"}, os.Stdout, os.Stderr))
}

// What had ended is listed after the handover as it was before, and an end
// the model was not told of is told by the manager that took over, once it
// lets the news go.
func TestHandoverCarriesWhatEndedAndItsNews(t *testing.T) {
	if !canHandOver {
		t.Skip("no handover on this system")
	}
	told := make(chan Ended, 4)
	a := newManager(t, Options{OnEnd: func(e Ended) { told <- e }})
	env := newEnv(t)
	run(t, t.Context(), a, BashName, env, args{argCommand: "echo first", argBackground: true})
	if e := endOf(t, told); e.ID != "bg1" {
		t.Fatalf("the first end told of is %s", e.ID)
	}
	// From here the news is held: a session about to close holds it.
	a.HoldNews()
	run(t, t.Context(), a, BashName, env, args{argCommand: "echo second; exit 4", argBackground: true})
	eventually(t, "the second command to end", func() bool { ts := a.Tasks(); return len(ts) == 2 && !ts[1].Running })
	if a.Telling() {
		t.Errorf("held news is said to be on its way")
	}
	select {
	case e := <-told:
		t.Fatalf("held news was told: %s", e.Summary)
	case <-time.After(50 * time.Millisecond):
	}
	before := a.Tasks()

	ended := make(chan Ended, 4)
	b := newManager(t, Options{OnEnd: func(e Ended) { ended <- e }})
	b.HoldNews()
	if lost := handOver(t, a, b, "s"); len(lost) > 0 {
		t.Fatalf("lost in the handover: %q", lost)
	}
	after := b.Tasks()
	if len(after) != 2 {
		t.Fatalf("the manager that took over lists %d commands, want 2", len(after))
	}
	for i := range after {
		x, y := before[i], after[i]
		// (To the millisecond: the times crossed as the wall's clock has them.)
		if x.ID != y.ID || y.Running || x.Reason != y.Reason || x.ExitCode != y.ExitCode || x.OutputFile != y.OutputFile || x.OutputBytes != y.OutputBytes || x.Announced != y.Announced || !x.Started.Equal(y.Started) || (x.Duration-y.Duration).Abs() > time.Millisecond {
			t.Errorf("after the handover %s is %+v, and was %+v", x.ID, y, x)
		}
	}
	select {
	case e := <-ended:
		t.Fatalf("news was told while it was held: %s", e.Summary)
	case <-time.After(50 * time.Millisecond):
	}
	b.ReleaseNews()
	e := endOf(t, ended)
	if e.ID != "bg2" || e.ExitCode != 4 || e.Tail != "second\n" || !strings.Contains(e.Summary, "failed with exit code 4") {
		t.Errorf("the end told of after the handover is %+v", e)
	}
	select {
	case e := <-ended:
		t.Fatalf("an end the model knew of was told again: %s", e.Summary)
	case <-time.After(100 * time.Millisecond):
	}
	// Its output can still be read, and stopping it says it had ended.
	res := run(t, t.Context(), b, OutputName, env, args{argTaskID: "bg1"})
	if text := core.TextOf(res.Content); !strings.Contains(text, "first") {
		t.Errorf("the output of a command that had ended reads %q after the handover", text)
	}
	res = run(t, t.Context(), b, StopName, env, args{argTaskID: "bg2"})
	if text := core.TextOf(res.Content); !strings.Contains(text, "bg2 had already ended") {
		t.Errorf("stopping a command that had ended says %q", text)
	}
}

// The time a background command was given runs on over a handover: it is
// stopped when that time is up, counted from when it was given.
func TestHandoverKeepsATimeLimit(t *testing.T) {
	if !canHandOver {
		t.Skip("no handover on this system")
	}
	a := newManager(t, Options{})
	env := newEnv(t)
	start := time.Now()
	run(t, t.Context(), a, BashName, env, args{argCommand: "echo pid=$$; sleep 30", argBackground: true, argTimeout: 1500})
	eventually(t, "its first line", func() bool { ts := a.Tasks(); return len(ts) == 1 && ts[0].OutputBytes > 0 })
	ended := make(chan Ended, 1)
	b := newManager(t, Options{OnEnd: func(e Ended) { ended <- e }})
	if lost := handOver(t, a, b, "s"); len(lost) > 0 {
		t.Fatalf("lost in the handover: %q", lost)
	}
	e := endOf(t, ended)
	took := time.Since(start)
	if e.Reason != ReasonTimeout || !strings.Contains(e.Summary, "was stopped when its time, 1.5 s, ran out") {
		t.Errorf("the end told of is %q (%s)", e.Summary, e.Reason)
	}
	if took < 1400*time.Millisecond || took > 6*time.Second {
		t.Errorf("it was stopped after %s, want its 1.5 s from when it started", took)
	}
	allGone(t, map[string]int{"the shell": e.PID})
}

// What finished commands left running, holding their output or not, is
// carried over too: it runs on, it is still what LeftRunning names, and
// the Close of the manager that took over stops it.
func TestHandoverCarriesWhatACommandLeftRunning(t *testing.T) {
	if !canHandOver {
		t.Skip("no handover on this system")
	}
	a := newManager(t, Options{})
	env := newEnv(t)
	held := bash(t, a, env, "sleep 300 & echo held=$!")
	free := bash(t, a, env, "sleep 301 >/dev/null 2>&1 & echo free=$!")
	pids := pidsIn(printed(held) + "\n" + printed(free))
	if len(pids) != 2 {
		t.Fatalf("the commands printed %q and %q", printed(held), printed(free))
	}
	eventually(t, "both to be on the books", func() bool { return len(a.LeftRunning()) == 2 })
	if !a.Carries() {
		t.Errorf("what commands left running is not said to be carried")
	}
	b := newManager(t, Options{})
	if lost := handOver(t, a, b, "s"); len(lost) > 0 {
		t.Fatalf("lost in the handover: %q", lost)
	}
	for name, pid := range pids {
		if !alive(pid) {
			t.Errorf("%s (pid %d) did not come through the handover", name, pid)
		}
	}
	if left := b.LeftRunning(); len(left) != 2 {
		t.Errorf("the manager that took over names as left running: %q, want both", left)
	}
	if err := b.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	allGone(t, pids)
}

// A handover nobody takes is stopped by the one that made it, as a
// session's end stops its commands: nothing is left running that no gnosh
// follows.
func TestAbandonedHandoverStopsItsCommands(t *testing.T) {
	if !canHandOver {
		t.Skip("no handover on this system")
	}
	for _, committed := range []bool{true, false} {
		a := newManager(t, Options{})
		env := newEnv(t)
		run(t, t.Context(), a, BashName, env, args{argCommand: "echo shell=$$; sleep 300", argBackground: true})
		left := bash(t, a, env, "sleep 302 >/dev/null 2>&1 & echo left=$!")
		eventually(t, "its first line", func() bool { ts := a.Tasks(); return len(ts) == 1 && ts[0].OutputBytes > 0 })
		task := a.Tasks()[0]
		pids := pidsIn(printed(left))
		pids["shell"] = task.PID
		h, err := a.HandOver("s")
		if err != nil {
			t.Fatalf("HandOver: %v", err)
		}
		if committed {
			path, err := h.Commit()
			if err != nil {
				t.Fatalf("Commit: %v", err)
			}
			h.Abandon()
			if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("an abandoned handover's file is still there (%v)", err)
			}
		} else if err := a.Close(); err != nil {
			// (Close does it too, for a handover that got no further.)
			t.Errorf("Close: %v", err)
		}
		allGone(t, pids)
		if _, err := os.Stat(task.OutputFile); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the output file of an abandoned command is still there (%v)", err)
		}
		h.Abandon() // (twice is once)
	}
}

// A handover is taken over by the process that wrote it, become another
// program, and by no other; and a shell that is not this process's child
// is neither followed nor stopped.
func TestHandoverIsOnlyItsOwnProcesss(t *testing.T) {
	if !canHandOver {
		t.Skip("no handover on this system")
	}
	a := newManager(t, Options{})
	env := newEnv(t)
	run(t, t.Context(), a, BashName, env, args{argCommand: "echo shell=$$; sleep 300", argBackground: true})
	eventually(t, "its first line", func() bool { ts := a.Tasks(); return len(ts) == 1 && ts[0].OutputBytes > 0 })
	mine := a.Tasks()[0].PID
	h, err := a.HandOver("s")
	if err != nil {
		t.Fatalf("HandOver: %v", err)
	}
	path, err := h.Commit()
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}

	// Another process's.
	raw["pid"] = os.Getpid() + 1
	other, _ := json.Marshal(raw)
	if err := os.WriteFile(path, other, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadHandoff(path); err == nil || !strings.Contains(err.Error(), "was written by process") {
		t.Errorf("a handover another process wrote: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("a handover that was refused is gone: %v", err)
	}

	// This process's, naming a shell that is somebody else's child: a
	// grandchild of this process.
	stranger := exec.Command("sh", "-c", "sleep 303 & echo $!; wait")
	out, err := stranger.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := stranger.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stranger.Process.Kill()
		stranger.Wait()
	})
	buf := make([]byte, 32)
	n, _ := out.Read(buf)
	grandchild, err := strconv.Atoi(strings.TrimSpace(string(buf[:n])))
	if err != nil || grandchild <= 1 {
		t.Fatalf("the stand-in printed %q", buf[:n])
	}
	t.Cleanup(func() { syscall.Kill(grandchild, syscall.SIGKILL) })
	raw["pid"] = os.Getpid()
	jobs := raw["jobs"].([]any)
	jobs[0].(map[string]any)["pid"] = grandchild
	strange, _ := json.Marshal(raw)
	if err := os.WriteFile(path, strange, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadHandoff(path)
	if err != nil {
		t.Fatalf("ReadHandoff: %v", err)
	}
	b := newManager(t, Options{})
	lost := b.Adopt(got)
	if len(lost) != 1 || !strings.Contains(lost[0], "bg1 (echo shell=$$; sleep 300) did not come through the restart: its shell (pid "+strconv.Itoa(grandchild)+") is not this gnosh's to follow") {
		t.Errorf("lost: %q", lost)
	}
	if ts := b.Tasks(); len(ts) != 0 {
		t.Errorf("a command whose shell is not this process's is listed: %+v", ts)
	}
	if err := b.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if !alive(grandchild) {
		t.Errorf("a process that is not this gnosh's child was stopped")
	}
	// (The command the handover really carried is this test's to stop: the
	// file that named it was rewritten.)
	syscall.Kill(-mine, syscall.SIGKILL)
	allGone(t, map[string]int{"the shell": mine})
	if !alive(grandchild) {
		t.Errorf("the stranger went with it")
	}
}

// A Monitor's command is not handed over, and says so beforehand
// (Task.HandsOver), so that a session waits for it instead: its lines go
// to a session that is closing. One still there at a handover is stopped,
// and the handover says so.
func TestMonitorIsNotHandedOver(t *testing.T) {
	if !canHandOver {
		t.Skip("no handover on this system")
	}
	a := newManager(t, Options{OnMonitor: func(Watched) bool { return true }, OnEnd: func(Ended) {}})
	env := newEnv(t)
	res := run(t, t.Context(), a, MonitorName, env, args{argCommand: "echo shell=$$; sleep 300", argDescription: "watch nothing"})
	if res.IsError {
		t.Fatalf("Monitor did not start: %v", res.Content)
	}
	eventually(t, "its first line", func() bool { ts := a.Tasks(); return len(ts) == 1 && ts[0].OutputBytes > 0 })
	task := a.Tasks()[0]
	if task.HandsOver || a.Carries() {
		t.Errorf("a Monitor's command is said to run on through a handover: HandsOver %v, Carries %v", task.HandsOver, a.Carries())
	}
	h, err := a.HandOver("s")
	if err != nil {
		t.Fatalf("HandOver: %v", err)
	}
	if len(h.Lost) != 1 || !strings.Contains(h.Lost[0], "bg1 (echo shell=$$; sleep 300) was stopped: it could not be carried over the restart (it is a Monitor's command)") {
		t.Errorf("lost: %q", h.Lost)
	}
	allGone(t, map[string]int{"the shell": task.PID})
	if len(h.Running()) != 0 {
		t.Errorf("the handover names as running: %q", h.Running())
	}
}

// A command taken over is stopped as one this manager started is: by its
// id, with everything it started.
func TestCommandTakenOverIsStoppedByItsID(t *testing.T) {
	if !canHandOver {
		t.Skip("no handover on this system")
	}
	a := newManager(t, Options{})
	env := newEnv(t)
	run(t, t.Context(), a, BashName, env, args{argCommand: "echo shell=$$; sleep 300 & echo child=$!; wait", argBackground: true})
	eventually(t, "its first line", func() bool { ts := a.Tasks(); return len(ts) == 1 && ts[0].OutputBytes > 0 })
	b := newManager(t, Options{})
	if lost := handOver(t, a, b, "s"); len(lost) > 0 {
		t.Fatalf("lost in the handover: %q", lost)
	}
	// (Its second line may come before the handover or after it: either
	// way the manager that took over reads it into the file.)
	var pids map[string]int
	eventually(t, "both lines in the output file", func() bool {
		out, err := os.ReadFile(b.Tasks()[0].OutputFile)
		pids = pidsIn(string(out))
		return err == nil && len(pids) == 2
	})
	res := run(t, t.Context(), b, StopName, env, args{argTaskID: "bg1"})
	if text := core.TextOf(res.Content); res.IsError || !strings.Contains(text, "Stopped bg1") {
		t.Errorf("stopping a command taken over: %q", text)
	}
	allGone(t, pids)
	if ts := b.Tasks(); ts[0].Running || ts[0].Reason != ReasonStopped {
		t.Errorf("after the stop it is %+v", ts[0])
	}
}

// What is held of a command's output in memory crosses a handover as it
// was, whether all of it is still held, the ring has wrapped, or the file
// took only its start.
func TestOutputCrossesAHandoverAsItWas(t *testing.T) {
	for _, size := range []int{0, 5, 16, 17, 31, 32, 33, 47, 48, 49, 200} {
		dir := t.TempDir()
		path := dir + "/out"
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		// 16 bytes are kept at each end, and the file takes 40.
		was := newOutput(path, file, 40, 16)
		var all []byte
		for i := 0; i < size; i++ {
			all = append(all, "0123456789abcdefghijklmnopqrstuvwxyz\n"[i%37])
		}
		for i := 0; i < len(all); i += 7 {
			was.add(all[i:min(i+7, len(all))])
		}
		data, err := json.Marshal(was.hand())
		if err != nil {
			t.Fatal(err)
		}
		was.closeFile()
		var carried handOutput
		if err := json.Unmarshal(data, &carried); err != nil {
			t.Fatal(err)
		}
		now := carried.output(true)
		// The same from here on: the same views, and the same after more.
		for step := 0; step < 3; step++ {
			wt, ws, _ := was.size()
			nt, ns, nerr := now.size()
			if wt != nt || ws != ns || nerr != nil {
				t.Fatalf("size %d, step %d: %d bytes (%d in the file), want %d (%d); %v", size, step, nt, ns, wt, ws, nerr)
			}
			wv, wc, _, _ := was.view(24)
			nv, nc, _, _ := now.view(24)
			if wv != nv || wc != nc || was.end(10) != now.end(10) {
				t.Fatalf("size %d, step %d: the view is %q (cut %v, end %q), want %q (cut %v, end %q)", size, step, nv, nc, now.end(10), wv, wc, was.end(10))
			}
			for _, off := range []int64{0, 3, 16, 20, 40, int64(size)} {
				we, wr, wl, wtot := was.from(off)
				ne, nr, nl, ntot := now.from(off)
				if we != ne || string(wr) != string(nr) || wl != nl || wtot != ntot {
					t.Fatalf("size %d, step %d, from %d: (%d %q %d %d), want (%d %q %d %d)", size, step, off, ne, nr, nl, ntot, we, wr, wl, wtot)
				}
			}
			more := []byte("more-" + strconv.Itoa(step) + "\n")
			was.file = nil // (the first is written no further: one file, one writer)
			if w2, s2, _ := was.size(); s2 < 40 && w2 == s2 {
				// It would have gone to the file: count it as the other does.
				was.spooled += int64(min(len(more), int(40-s2)))
			}
			was.add(more)
			now.add(more)
		}
		now.closeFile()
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		want := append(append([]byte{}, all...), "more-0\nmore-1\nmore-2\n"...)
		if len(want) > 40 {
			want = want[:40]
		}
		if string(got) != string(want) {
			t.Errorf("size %d: the file holds %q, want %q", size, got, want)
		}
	}
}
