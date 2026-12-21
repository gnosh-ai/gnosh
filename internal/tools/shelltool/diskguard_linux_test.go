package shelltool

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// writerScript writes its pid, then 1 MiB to out.bin, which it holds open,
// a hundred times a second, 128 MiB at the most, so that a guard that fails
// fills no disk.
const writerScript = `echo $$ > pid
exec 3>>out.bin
: > ready
i=0
while [ $i -lt 128 ]; do head -c 1048576 /dev/urandom >&3; sleep 0.01; i=$((i + 1)); done
sleep 600
`

// diskOf returns the filesystem that holds dir, as readDisks reads it, found
// the way the guard finds a file's: through the mount of a file held open
// for writing there (stat's device is not mountinfo's on btrfs).
func diskOf(t *testing.T, dir string) diskBound {
	t.Helper()
	disks := readDisks()
	all := make(map[uint64]bool)
	for _, d := range disks {
		all[d.dev] = true
	}
	f, err := os.CreateTemp(dir, "probe")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	defer f.Close()
	for _, h := range heldFiles(os.Getpid(), all, make(mountTables)) {
		if h.path == f.Name() {
			for _, d := range disks {
				if d.dev == h.disk {
					return d
				}
			}
		}
	}
	t.Skipf("the filesystem of %s is not one the disk guard watches", dir)
	return diskBound{}
}

// diskFullWhen returns, for a test's manager, the filesystem that holds dir
// as roomy until full is set, and then as 10 GiB with 100 MiB left, losing
// 1 MiB at each look as if something filled it fast.
func diskFullWhen(t *testing.T, full *atomic.Bool, dir string) func() []diskBound {
	t.Helper()
	d := diskOf(t, dir)
	free := atomic.Int64{}
	free.Store(100 << 20)
	return func() []diskBound {
		e := d
		e.size, e.free = 10<<30, 9<<30
		if full.Load() {
			e.free = free.Add(-1 << 20)
		}
		return []diskBound{e}
	}
}

// diskGuarded makes a manager whose guards look every 20 ms, its disk the
// one diskFullWhen gives, and a working directory that holds the writer.
func diskGuarded(t *testing.T, o Options) (*Manager, *atomic.Bool, *core.ToolEnv) {
	t.Helper()
	o.MemoryCheck = 20 * time.Millisecond
	m := newManager(t, o)
	m.bounds = func() []memBound { return nil }
	env := newEnv(t)
	if err := os.WriteFile(filepath.Join(env.Cwd, "writer.sh"), []byte(writerScript), 0o600); err != nil {
		t.Fatal(err)
	}
	full := new(atomic.Bool)
	m.disks = diskFullWhen(t, full, env.Cwd)
	return m, full, env
}

// The command that fills a disk is stopped, and its result says what it
// wrote, where, and its file there, and what to do.
func TestDiskGuardStopsTheWriter(t *testing.T) {
	m, full, env := diskGuarded(t, Options{})
	done := begin(t, t.Context(), m, BashName, env, args{argCommand: "bash writer.sh", argTimeout: 120_000})
	waitReady(t, env.Cwd)
	full.Store(true)
	var res core.ToolResult
	select {
	case res = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the writer was not stopped within 30 s")
	}
	if got := res.Meta[metaReason]; got != ReasonDisk {
		t.Fatalf("the command ended for %v, want %q; result:\n%s", got, ReasonDisk, core.TextOf(res.Content))
	}
	headline, _, _ := parts(res)
	if !strings.Contains(headline, "because it wrote ") || !strings.Contains(headline, "to the disk mounted at ") ||
		!strings.Contains(headline, "its files there: "+filepath.Join(env.Cwd, "out.bin")) {
		t.Errorf("the headline does not say what, where and which file:\n%s", headline)
	}
	if !hasNote(res, "remove what of it is not needed") {
		t.Errorf("no note says what to do:\n%s", core.TextOf(res.Content))
	}
}

// What a command left running that fills a disk is stopped too, and told
// of; a command that writes nothing is left alone though the disk fills.
func TestDiskGuardStopsWhatWasLeftRunning(t *testing.T) {
	stops := make(chan GuardStop, 4)
	m, full, env := diskGuarded(t, Options{OnGuardStop: func(s GuardStop) { stops <- s }})
	bash(t, m, env, "nohup bash writer.sh >/dev/null 2>&1 &")
	waitReady(t, env.Cwd)
	quiet := begin(t, t.Context(), m, BashName, env, args{argCommand: "sleep 1; echo still here", argTimeout: 60_000})
	full.Store(true)
	select {
	case s := <-stops:
		if !s.Disk || !strings.Contains(s.What, "bash") || !strings.HasPrefix(s.Why, "it wrote ") {
			t.Errorf("the note: %+v", s)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no stop was told within 30 s")
	}
	waitGone(t, env.Cwd)
	if res := <-quiet; printed(res) != "still here" {
		t.Errorf("the quiet command was stopped: %s", core.TextOf(res.Content))
	}
}

// A background writer is stopped, and the news of its end says why.
func TestDiskGuardStopsABackgroundWriter(t *testing.T) {
	ended := make(chan Ended, 4)
	m, full, env := diskGuarded(t, Options{OnEnd: func(e Ended) { ended <- e }})
	run(t, t.Context(), m, BashName, env, args{argCommand: "bash writer.sh", argDescription: "write", argBackground: true})
	waitReady(t, env.Cwd)
	full.Store(true)
	select {
	case e := <-ended:
		if e.Reason != ReasonDisk || !strings.HasPrefix(e.Guard, "it wrote ") || !strings.Contains(e.Summary, "because it wrote ") {
			t.Errorf("the end: reason %q, guard %q, summary %q", e.Reason, e.Guard, e.Summary)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no end was told within 30 s")
	}
}

// The filesystems and the files a process holds open for writing are read
// from the kernel.
func TestDiskGuardReadsTheKernel(t *testing.T) {
	for _, d := range readDisks() {
		if d.size <= 0 || d.free < 0 || d.free > d.size || d.where == "" {
			t.Errorf("a filesystem reads %+v", d)
		}
	}
	dir := t.TempDir()
	d := diskOf(t, dir)
	if free, size, ok := statDisk(dir); !ok || size <= 0 || free < 0 {
		t.Errorf("statDisk(%s) = %d, %d, %v", dir, free, size, ok)
	}
	w, err := os.Create(filepath.Join(dir, "written"))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	data := make([]byte, 3<<20)
	rand.Read(data)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	r, err := os.Open(filepath.Join(dir, "written"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var held []heldFile
	for _, f := range heldFiles(os.Getpid(), map[uint64]bool{d.dev: true}, make(mountTables)) {
		if strings.HasPrefix(f.path, dir) {
			held = append(held, f)
		}
	}
	if len(held) != 1 || held[0].path != filepath.Join(dir, "written") || held[0].disk != d.dev || held[0].size < 3<<20 || held[0].size > 4<<20 {
		t.Errorf("heldFiles = %+v, want the file open for writing, once, on %d, not the one open for reading", held, d.dev)
	}
	if got := heldFiles(os.Getpid(), map[uint64]bool{}, make(mountTables)); len(got) != 0 {
		t.Errorf("heldFiles on no filesystem = %+v", got)
	}
}

// mountinfo's lines, read from a copy.
func TestDiskGuardReadsMountinfo(t *testing.T) {
	data := []byte("22 1 252:1 / / rw,relatime shared:1 - ext4 /dev/vda1 rw\n" +
		"30 22 0:27 / /tmp rw,nosuid shared:5 - tmpfs tmpfs rw,size=1024k\n" +
		"31 22 7:2 / /snap/core/1 ro,nodev shared:6 - squashfs /dev/loop2 ro\n" +
		"40 22 259:3 / /mnt/my\\040disk rw - xfs /dev/nvme0n1p3 rw\n" +
		"garbage\n")
	got := parseMountinfo(data)
	if len(got) != 4 {
		t.Fatalf("parseMountinfo = %+v", got)
	}
	if got[0] != (mountLine{id: 22, dev: mkdev(252, 1), path: "/", fstype: "ext4", rw: true}) {
		t.Errorf("the root: %+v", got[0])
	}
	if got[2].rw || got[2].fstype != "squashfs" || got[3].path != "/mnt/my disk" || got[3].dev != mkdev(259, 3) {
		t.Errorf("the snap and the escaped path: %+v, %+v", got[2], got[3])
	}
}

// A writer in bursts, quiet looks between them, is measured over the whole
// time since the first look that saw the disk lose space, and stopped.
func TestDiskGuardMeasuresBurstsOverQuietLooks(t *testing.T) {
	var tick atomic.Int64
	start := time.Now()
	m := newManager(t, Options{MemoryCheck: -1, Now: func() time.Time { return start.Add(time.Duration(tick.Load()) * time.Second) }})
	env := newEnv(t)
	run(t, t.Context(), m, BashName, env, args{argCommand: "sleep 60", argBackground: true})
	pid := m.Tasks()[0].PID
	const mib = int64(1) << 20
	frees := []int64{100 * mib, 99 * mib, 99 * mib, 90 * mib}
	sizes := []int64{0, 10 * mib, 10 * mib, 19 * mib}
	m.disks = func() []diskBound {
		return []diskBound{{dev: 7, where: "/d", size: 10 << 30, free: frees[tick.Load()]}}
	}
	m.held = func(p int, near map[uint64]bool, _ mountTables) []heldFile {
		if p != pid || !near[7] {
			return nil
		}
		return []heldFile{{disk: 7, dev: 7, ino: 1, size: sizes[tick.Load()], path: "/d/out.bin"}}
	}
	for i := range frees {
		tick.Store(int64(i))
		m.checkDisk()
	}
	var task Task
	deadline := time.Now().Add(10 * time.Second)
	for {
		task = m.Tasks()[0]
		if !task.Running || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if task.Reason != ReasonDisk || !strings.Contains(task.Guard, "it wrote 9 MiB in 2 s") {
		t.Errorf("the burst writer: running %v, reason %q, guard %q; want stopped for the disk, 9 MiB in 2 s", task.Running, task.Reason, task.Guard)
	}
}
