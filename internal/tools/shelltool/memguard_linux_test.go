package shelltool

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// hogScript takes 64 MiB and holds it: a shell variable of 64 Mi letters.
// It writes its pid to the file "pid", touches "ready" once it holds the
// memory, and then waits.
const hogScript = `echo $$ > pid
x=$(head -c 67108864 /dev/zero | tr '\0' a)
: > ready
sleep 600
echo "${#x}"
`

// nearlyFullWhen returns bounds for a test's manager: none until full is
// set, and then a control group's limit of 160 MiB with 1 MiB left, a
// quarter of which, 40 MiB, the hog holds well past.
func nearlyFullWhen(full *atomic.Bool) func() []memBound {
	return func() []memBound {
		if !full.Load() {
			return nil
		}
		return []memBound{{limit: 160 << 20, used: 159 << 20, group: true}}
	}
}

// guarded makes a manager whose guard looks every 20 ms at the bounds of
// nearlyFullWhen, and a working directory that holds the hog.
func guarded(t *testing.T, o Options) (*Manager, *atomic.Bool, string) {
	t.Helper()
	o.MemoryCheck = 20 * time.Millisecond
	m := newManager(t, o)
	full := new(atomic.Bool)
	m.bounds = nearlyFullWhen(full)
	env := newEnv(t)
	if err := os.WriteFile(filepath.Join(env.Cwd, "hog.sh"), []byte(hogScript), 0o600); err != nil {
		t.Fatal(err)
	}
	return m, full, env.Cwd
}

// waitReady waits for the hog in dir to hold its memory.
func waitReady(t *testing.T, dir string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the hog did not take its memory within 30 s")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The heaviest command is stopped when memory is nearly full, and its
// result says why, with what to do instead. Here it runs in the
// foreground.
func TestMemoryGuardStopsTheHeaviestCommand(t *testing.T) {
	m, full, dir := guarded(t, Options{})
	env := newEnv(t)
	env.Cwd, env.Roots = dir, []string{dir}
	done := begin(t, t.Context(), m, BashName, env, args{argCommand: "echo begun; bash hog.sh", argTimeout: 120_000})
	waitReady(t, dir)
	full.Store(true)
	var res core.ToolResult
	select {
	case res = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the command was not stopped within 30 s")
	}
	if got := res.Meta[metaReason]; got != ReasonMemory {
		t.Fatalf("the command ended for %v, want %q; result:\n%s", got, ReasonMemory, core.TextOf(res.Content))
	}
	headline, body, _ := parts(res)
	if !strings.Contains(headline, "because it held ") || !strings.Contains(headline, "when memory ran low under a limit of 160 MiB") {
		t.Errorf("the headline does not say why:\n%s", headline)
	}
	if !hasNote(res, "do that work in smaller parts") {
		t.Errorf("no note says what to do instead:\n%s", core.TextOf(res.Content))
	}
	if body != "begun" {
		t.Errorf("the output so far is %q, want %q", body, "begun")
	}
	if !res.IsError {
		t.Errorf("a command the guard stopped is not an error")
	}
}

// A command that holds little is left alone however full memory is: it is
// not what fills it.
func TestMemoryGuardLeavesALightCommand(t *testing.T) {
	m, full, dir := guarded(t, Options{})
	full.Store(true)
	env := newEnv(t)
	env.Cwd, env.Roots = dir, []string{dir}
	res := bash(t, m, env, "sleep 0.5; echo done")
	if got := res.Meta[metaReason]; got != ReasonExited || printed(res) != "done" {
		t.Errorf("a light command ended for %v with %q; want it to finish", got, printed(res))
	}
}

// What a finished command left running is weighed too, and stopped, and
// the model told.
func TestMemoryGuardStopsWhatACommandLeftRunning(t *testing.T) {
	stops := make(chan MemoryStop, 4)
	m, full, dir := guarded(t, Options{OnMemoryStop: func(s MemoryStop) { stops <- s }})
	env := newEnv(t)
	env.Cwd, env.Roots = dir, []string{dir}
	res := bash(t, m, env, "nohup bash hog.sh >/dev/null 2>&1 &")
	if got := res.Meta[metaReason]; got != ReasonExited {
		t.Fatalf("the launcher ended for %v; result:\n%s", got, core.TextOf(res.Content))
	}
	waitReady(t, dir)
	if left := m.LeftRunning(); len(left) != 1 {
		t.Fatalf("LeftRunning = %q, want the hog's group", left)
	}
	full.Store(true)
	var s MemoryStop
	select {
	case s = <-stops:
	case <-time.After(30 * time.Second):
		t.Fatal("the guard told of no stop within 30 s")
	}
	if !strings.HasPrefix(s.What, "process group ") || !strings.Contains(s.What, "bash") {
		t.Errorf("What = %q, want the hog's process group", s.What)
	}
	if !strings.HasPrefix(s.Why, "it held ") {
		t.Errorf("Why = %q", s.Why)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(m.LeftRunning()) > 0 {
		if time.Now().After(deadline) {
			t.Fatalf("still left running after the stop: %q", m.LeftRunning())
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case again := <-stops:
		t.Errorf("the same stop was told twice: %+v", again)
	case <-time.After(200 * time.Millisecond):
	}
}

// A background command is stopped the same way, and the news of its end
// says why.
func TestMemoryGuardStopsABackgroundCommand(t *testing.T) {
	ended := make(chan Ended, 4)
	m, full, dir := guarded(t, Options{OnEnd: func(e Ended) { ended <- e }})
	env := newEnv(t)
	env.Cwd, env.Roots = dir, []string{dir}
	run(t, t.Context(), m, BashName, env, args{argCommand: "bash hog.sh", argDescription: "hold memory", argBackground: true})
	waitReady(t, dir)
	full.Store(true)
	var e Ended
	select {
	case e = <-ended:
	case <-time.After(30 * time.Second):
		t.Fatal("no end was told within 30 s")
	}
	if e.Reason != ReasonMemory || !strings.HasPrefix(e.Memory, "it held ") {
		t.Errorf("the end: reason %q, memory %q; want %q and why", e.Reason, e.Memory, ReasonMemory)
	}
	if !strings.Contains(e.Summary, "was stopped after ") || !strings.Contains(e.Summary, "because it held ") {
		t.Errorf("Summary = %q", e.Summary)
	}
}

// The bounds are read from the machine: its memory at least, and the
// limits of the control groups gnosh is in, if any. A process is weighed
// by what only it holds; one that is gone weighs nothing.
func TestMemoryGuardReadsThisMachine(t *testing.T) {
	bounds := readBounds()
	if len(bounds) == 0 || bounds[0].group || bounds[0].limit <= 0 || bounds[0].used < 0 || bounds[0].used > bounds[0].limit {
		t.Fatalf("readBounds = %+v, want the machine's memory first", bounds)
	}
	for _, b := range bounds[1:] {
		if !b.group || b.limit <= 0 || b.used < 0 {
			t.Errorf("a control group's bound reads %+v", b)
		}
	}
	if w, s := procWeight(os.Getpid()); w <= 0 || s < 0 || s > w {
		t.Errorf("this test weighs %d bytes, %d of them in swap", w, s)
	}
	if w, s := procWeight(1 << 30); w != 0 || s != 0 {
		t.Errorf("a process that is not there weighs %d bytes, %d in swap", w, s)
	}
}

// What is read from the kernel's files, read from copies of them.
func TestMemoryGuardReadsTheKernelsFiles(t *testing.T) {
	if p, ok := unifiedPath([]byte("12:memory:/old\n0::/user.slice/user-1001.slice/user@1001.service/tmux-spawn-x.scope\n")); !ok || p != "/user.slice/user-1001.slice/user@1001.service/tmux-spawn-x.scope" {
		t.Errorf("unifiedPath = %q, %v", p, ok)
	}
	for _, bad := range []string{"12:memory:/old\n", "0::relative\n", "0::/a/../../etc\n", ""} {
		if p, ok := unifiedPath([]byte(bad)); ok {
			t.Errorf("unifiedPath(%q) = %q", bad, p)
		}
	}
	meminfo := []byte("MemTotal:       131072000 kB\nMemFree:  1000 kB\nMemAvailable:   56623104 kB\n")
	if v, ok := kbField(meminfo, "MemAvailable:"); !ok || v != 56623104*1024 {
		t.Errorf("kbField = %d, %v", v, ok)
	}
	if _, ok := kbField(meminfo, "SwapTotal:"); ok {
		t.Errorf("kbField found a field that is not there")
	}
	if v, ok := statValue([]byte("anon 100\nfile 900\ninactive_file 400\nactive_file 500\n"), "inactive_file"); !ok || v != 400 {
		t.Errorf("statValue = %d, %v", v, ok)
	}

	// A control group with a hard limit of 1 GiB and a soft one of 768
	// MiB, 700 MiB in use of which 100 MiB are file cache, most of it on the
	// active list, and 10 MiB reclaimable slab: the soft one is the bound,
	// with 590 MiB used.
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("memory.max", "1073741824\n")
	write("memory.high", "805306368\n")
	write("memory.current", "734003200\n")
	write("memory.stat", "anon 629145600\nfile 104857600\nactive_file 73400320\ninactive_file 31457280\nslab_reclaimable 10485760\n")
	if b, ok := groupBound(dir); !ok || b != (memBound{limit: 805306368, used: 618659840, group: true}) {
		t.Errorf("groupBound = %+v, %v", b, ok)
	}
	write("memory.high", "max\n")
	write("memory.max", "max\n")
	if b, ok := groupBound(dir); ok {
		t.Errorf("a group with no limit gave the bound %+v", b)
	}
}

// waitGone waits for the hog in dir to be gone.
func waitGone(t *testing.T, dir string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if !alive(pid) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the hog (pid %d) is still there", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A job that a command's child started in a session of its own (setsid) is
// on no books, and is found by the mark every command carries: stopped
// and told of like what a command left running.
func TestMemoryGuardStopsAJobStartedWithSetsid(t *testing.T) {
	stops := make(chan MemoryStop, 4)
	m, full, dir := guarded(t, Options{OnMemoryStop: func(s MemoryStop) { stops <- s }})
	env := newEnv(t)
	env.Cwd, env.Roots = dir, []string{dir}
	bash(t, m, env, "setsid nohup bash hog.sh >/dev/null 2>&1 </dev/null &")
	waitReady(t, dir)
	if left := m.LeftRunning(); len(left) != 0 {
		t.Fatalf("the job started with setsid is on the books: %q", left)
	}
	full.Store(true)
	select {
	case s := <-stops:
		if !strings.Contains(s.What, "bash") || !strings.HasPrefix(s.Why, "it held ") {
			t.Errorf("the note: %+v", s)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the guard told of no stop within 30 s")
	}
	waitGone(t, dir)
}

// The news of a stop that comes while the news is held (a restart under
// way) waits, and goes out once it is released.
func TestMemoryGuardNewsWaitsWhileHeld(t *testing.T) {
	stops := make(chan MemoryStop, 4)
	m, full, dir := guarded(t, Options{OnMemoryStop: func(s MemoryStop) { stops <- s }})
	env := newEnv(t)
	env.Cwd, env.Roots = dir, []string{dir}
	bash(t, m, env, "nohup bash hog.sh >/dev/null 2>&1 &")
	waitReady(t, dir)
	m.HoldNews()
	full.Store(true)
	waitGone(t, dir)
	select {
	case s := <-stops:
		t.Fatalf("told while the news was held: %+v", s)
	case <-time.After(300 * time.Millisecond):
	}
	m.ReleaseNews()
	select {
	case <-stops:
	case <-time.After(10 * time.Second):
		t.Fatal("not told once the news was released")
	}
}

// The news of a stop that waits while a restart is planned goes with the
// handover, and the gnosh that takes over tells it once its news is let go.
func TestMemoryGuardNewsGoesThroughARestart(t *testing.T) {
	if !canHandOver {
		t.Skip("no handover on this system")
	}
	a, full, dir := guarded(t, Options{OnMemoryStop: func(s MemoryStop) { t.Errorf("the gnosh that handed over told of a stop: %+v", s) }})
	env := newEnv(t)
	env.Cwd, env.Roots = dir, []string{dir}
	bash(t, a, env, "nohup bash hog.sh >/dev/null 2>&1 &")
	waitReady(t, dir)
	a.HoldNews()
	full.Store(true)
	waitGone(t, dir)

	stops := make(chan MemoryStop, 4)
	b := newManager(t, Options{OnMemoryStop: func(s MemoryStop) { stops <- s }})
	b.HoldNews()
	handOver(t, a, b, "session-1")
	select {
	case s := <-stops:
		t.Fatalf("told while the news was held: %+v", s)
	case <-time.After(200 * time.Millisecond):
	}
	b.ReleaseNews()
	select {
	case s := <-stops:
		if !strings.Contains(s.What, "bash") || !strings.HasPrefix(s.Why, "it held ") {
			t.Errorf("the note: %+v", s)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the gnosh that took over did not tell of the stop")
	}
}
