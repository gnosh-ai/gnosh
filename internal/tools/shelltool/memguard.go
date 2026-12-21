package shelltool

import (
	"strings"
	"time"
)

// The memory guard.
//
// Near any memory bound everything crawls, and past a soft limit (a
// control group's memory.high, systemd's MemoryHigh) the kernel kills
// nothing: it slows every program under the limit, gnosh too, for as long
// as the memory stays taken. A chat once stood frozen that way for twelve
// hours behind a job it had left running. A soft limit wants a watcher,
// and gnosh knows which programs are its own.
//
// So once a second after the first command, the guard reads what is left
// under each bound: for each control group gnosh is in that has a limit
// (cgroup v2), the lower of memory.high and memory.max less what is in use,
// which is memory.current without the file cache and reclaimable slab the
// kernel can drop; for the machine, MemAvailable. When less than a bound's
// reserve is left, it weighs its sessions (a command that runs, in the
// foreground or the background; what a finished one left running; and a
// session a command's child started of its own with no terminal, found by
// the mark every command carries) by the memory only their processes hold,
// in RAM and in swap. If together they hold a quarter of the bound or more,
// gnosh is what fills it: the heaviest is killed at once, if it holds at
// least the reserve, and the guard waits for it to be gone before it looks
// again.
//
// The model is told what was stopped, what it held and the bound: in a
// foreground result, in the news of a background command's end, or in a
// note (Options.OnGuardStop) for what was left running. Commands on other
// machines are not weighed. Linux only: macOS has no such limits.

// memCheck is how often the guard looks, unless Options.MemoryCheck says
// otherwise.
const memCheck = time.Second

// memBound is one bound on the memory gnosh's programs may hold: a limit
// on a control group gnosh is in, or the machine's own memory.
type memBound struct {
	limit int64 // the bound, in bytes
	used  int64 // what is in use under it, less what the kernel can drop at once
	group bool  // a control group's limit, not the machine's memory
}

// reserve is how much of the bound the guard keeps free: a sixteenth of it,
// and at least 256 MiB or an eighth of it, whichever is less. At one look a
// second, 256 MiB is room for a program that takes a quarter of a gigabyte
// a second, and a sixteenth of a large bound is room for a larger one.
func (b memBound) reserve() int64 {
	return max(b.limit/16, min(256<<20, b.limit/8))
}

// nearlyFull returns the bound that is nearly reached: of those with less
// than their reserve left, the one with the lowest limit, the one nearest
// to the programs. ok is false when none is.
func nearlyFull(bounds []memBound) (b memBound, ok bool) {
	for _, c := range bounds {
		if c.limit <= 0 || c.limit-c.used >= c.reserve() {
			continue
		}
		if !ok || c.limit < b.limit {
			b, ok = c, true
		}
	}
	return b, ok
}

// guardStop is why a guard stopped a command, and the bound it nearly
// reached. The memory guard's says what it held, and how much of that in
// swap; the disk guard's (disk) what it wrote between two looks, on a
// filesystem whose size and use the bound holds, and its biggest files
// open there.
type guardStop struct {
	disk       bool
	held, swap int64
	bound      memBound
	wrote      int64         // what it wrote between the looks
	over       time.Duration // how far apart they were
	where      string        // where the filesystem is mounted
	files      []string      // its files there that grew, biggest first: "/data/out.bin (35 GiB)"
}

// why says it for the model, after "because". Swap is named when it is a
// tenth of what was held or more, so that more than the limit can be read.
func (s *guardStop) why() string {
	if s == nil {
		return "memory or the disk ran low"
	}
	if s.disk {
		text := "it wrote " + byteSize(s.wrote) + " in " + seconds(s.over) + " to the disk mounted at " + s.where + ", which had " +
			byteSize(max(s.bound.limit-s.bound.used, 0)) + " left of " + byteSize(s.bound.limit)
		if len(s.files) > 0 {
			text += "; its files there: " + strings.Join(s.files, ", ")
		}
		return text
	}
	held := byteSize(s.held)
	if s.swap > 0 && s.swap >= s.held/10 {
		held += ", " + byteSize(s.swap) + " of it in swap,"
	}
	if s.bound.group {
		return "it held " + held + " when memory ran low under a limit of " + byteSize(s.bound.limit)
	}
	return "it held " + held + " when the machine's " + byteSize(s.bound.limit) + " ran low"
}

// advice goes under the result of a command a guard stopped.
func (s *guardStop) advice() string {
	if s != nil && s.disk {
		return diskAdvice
	}
	return memAdvice
}

const (
	memAdvice  = "near a memory limit everything slows to a crawl, gnosh too: do that work in smaller parts, or ask the user for more memory"
	diskAdvice = "what it wrote is still there: remove what of it is not needed, or ask the user for room"
)

// GuardStop is the news that a guard stopped what a command had left
// running, as Options.OnGuardStop gets it. (A command that runs is stopped
// like any other, and says so in its result or in the news of its end.)
type GuardStop struct {
	// What names what was stopped, by process group, the way a result
	// names what a command left running: "process group 4242 (python3)".
	What string
	// Why says why, after "because": "it held 17.2 GiB when memory ran low
	// under a limit of 18 GiB".
	Why string
	// Disk says the disk guard stopped it; otherwise the memory guard did.
	Disk bool `json:",omitempty"`
}

// Room is how much more memory the commands on this machine may take before
// the memory guard stops the one that holds the most, as it stands when
// asked.
type Room struct {
	// Free is what may still be taken, in bytes.
	Free int64
	// Limit is the bound that leaves the least: the limit of a control
	// group gnosh is in, or the machine's memory, in bytes.
	Limit int64
	// Group says Limit is a control group's limit, not the machine's
	// memory.
	Group bool
}

// MemoryRoom returns the Room on this machine now. ok is false where the
// guard is off, or nothing could be read.
func MemoryRoom() (r Room, ok bool) {
	return roomOf(readBounds())
}

// roomOf is MemoryRoom over the bounds given.
func roomOf(bounds []memBound) (r Room, ok bool) {
	for _, b := range bounds {
		if b.limit <= 0 {
			continue
		}
		free := max(b.limit-b.used-b.reserve(), 0)
		if !ok || free < r.Free {
			r, ok = Room{Free: free, Limit: b.limit, Group: b.group}, true
		}
	}
	return r, ok
}

// watchMemory starts the guard, once, unless it is off. It is called, with
// mu held, as a command is let in, or as commands are taken over from
// another gnosh: until then there is nothing to watch.
func (m *Manager) watchMemory() {
	m.guardOnce.Do(func() {
		if m.bounds == nil || m.opt.MemoryCheck < 0 {
			return
		}
		done := make(chan struct{})
		m.guardDone = done
		m.wg.Go(func() {
			defer close(done)
			m.guard()
		})
	})
}

// guardGone returns a channel that is closed once the guard is not
// running: it has ended, or it never started.
func (m *Manager) guardGone() <-chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.guardDone == nil {
		done := make(chan struct{})
		close(done)
		return done
	}
	return m.guardDone
}

// guard looks at the memory every Options.MemoryCheck until the manager
// closes or hands over.
func (m *Manager) guard() {
	every := m.opt.MemoryCheck
	if every == 0 {
		every = memCheck
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-m.quit:
			return
		case <-tick.C:
			m.checkMemory()
			m.checkDisk()
		}
	}
}

// checkMemory looks once: when a bound is nearly reached and gnosh's
// sessions together hold a quarter of it or more, it stops the heaviest,
// if that holds at least the bound's reserve, and waits for it to go.
func (m *Manager) checkMemory() {
	m.mu.Lock()
	idle := m.closed || m.handoff != nil
	m.mu.Unlock()
	if idle {
		return
	}
	b, ok := nearlyFull(m.bounds())
	if !ok {
		return
	}
	ws := m.weighAll()
	i, ok := victim(ws, b)
	if !ok {
		return
	}
	// Weighing takes a while. Another gnosh under the same bound may have
	// stopped what filled it meanwhile, or the last victim's memory come
	// back: look once more.
	if _, ok := nearlyFull(m.bounds()); ok {
		m.stopForGuard(ws[i], &guardStop{held: ws[i].held, swap: ws[i].swap, bound: b})
	}
}

// victim picks, of sessions weighed under a bound nearly reached, the one
// to stop: the heaviest, when together they hold a quarter of the bound or
// more (gnosh is what fills it), and it holds at least the bound's reserve
// (stopping it gives the room back).
func victim(ws []weighed, b memBound) (int, bool) {
	var total int64
	best := -1
	for i, w := range ws {
		total += w.held
		if best < 0 || w.held > ws[best].held {
			best = i
		}
	}
	if best < 0 || total < b.limit/4 || ws[best].held < b.reserve() {
		return 0, false
	}
	return best, true
}

// markSeen is whether a process carries the manager's mark, as the program
// it was when its environment was read.
type markSeen struct {
	image  string
	marked bool
}

// weighed is one of gnosh's sessions, weighed.
type weighed struct {
	sid        int
	held, swap int64 // the memory only its processes hold, in RAM and in swap, and how much in swap
	// job is the command, while it runs; nil for what was left running.
	job *job
	// then is what was left running, as the books hold it (or as found,
	// for a session of its own); procs is what is there now, as weighed.
	then, procs []procInfo
}

// weighAll weighs gnosh's sessions (sessions) by the memory only their
// processes hold.
func (m *Manager) weighAll() []weighed {
	out := m.sessions()
	for i := range out {
		for _, p := range out[i].procs {
			held, swap := m.weigh(p.pid)
			out[i].held += held
			out[i].swap += swap
		}
	}
	return out
}

// sessions finds gnosh's sessions, with their processes: those on the
// books (a command that runs, what a finished one left) and any other
// where a process of this user carries the manager's mark (a command's
// child that started a session of its own). A command not started yet is
// left out, and one a guard is stopping, with what it leaves; what a
// finished command left counts only while it can be shown to be the
// command's, as Close would stop it (sweep). Commands on other machines
// are left out.
func (m *Manager) sessions() []weighed {
	var running, far []*job
	var left []weighed
	m.mu.Lock()
	for j := range m.running {
		if j.host == nil {
			running = append(running, j)
		} else {
			far = append(far, j)
		}
	}
	for j, procs := range m.lingering {
		left = append(left, weighed{sid: j.pid, then: procs})
	}
	for sid, procs := range m.detached {
		left = append(left, weighed{sid: sid, then: procs})
	}
	m.mu.Unlock()
	// (A job's own lock is not taken under the manager's.) A command for
	// another machine is booked, so that its ssh here is not taken for
	// something left running, and not weighed.
	booked := make(map[int]bool)
	for _, j := range far {
		if j.launched.Load() {
			booked[j.pid] = true
		}
	}
	var list []weighed
	for _, j := range running {
		switch {
		case !j.launched.Load():
		case j.guarded.Load() != nil, closed(j.exited), j.ending() != nil:
			// Being stopped by the guard, or its shell reaped (as while a
			// command stopped for its time has its children in their
			// grace): neither it nor what it leaves is weighed until that
			// is on the books.
			booked[j.pid] = true
		default:
			booked[j.pid] = true
			list = append(list, weighed{sid: j.pid, job: j})
		}
	}
	for _, w := range left {
		if !booked[w.sid] {
			booked[w.sid] = true
			list = append(list, w)
		}
	}
	sessions := m.scan(booked, m.markEntry(), m.memSeen)
	var out []weighed
	for _, w := range list {
		now := sessions[w.sid]
		if len(now) == 0 {
			continue
		}
		if w.job == nil && !sameProcess(now, w.then) {
			if now = m.marked(now); len(now) == 0 {
				continue
			}
		}
		w.procs = now
		out = append(out, w)
	}
	for sid, procs := range sessions {
		if !booked[sid] {
			out = append(out, weighed{sid: sid, then: procs, procs: procs})
		}
	}
	return out
}

// stopForGuard stops a session the guard weighed, and returns once it is
// gone, so that the memory it frees is seen before the next look. A command
// that runs is asked to stop, and its result, or the news of its end, says
// why. What was left running is killed here, and Options.OnGuardStop is
// told, once for the same processes.
func (m *Manager) stopForGuard(w weighed, s *guardStop) {
	if w.job != nil {
		if w.job.guarded.CompareAndSwap(nil, s) {
			why := endMemory
			if s.disk {
				why = endDisk
			}
			w.job.ask(why)
		}
		wait := time.NewTimer(m.opt.KillWait + 2*time.Second)
		defer wait.Stop()
		select {
		case <-w.job.done:
		case <-m.quit:
		case <-wait.C:
		}
		return
	}
	m.sweepWith(w.sid, w.then, true)
	m.mu.Lock()
	fresh := false
	for _, p := range w.procs {
		key := procKey{p.pid, p.start}
		if !m.guardTold[key] {
			m.guardTold[key] = true
			fresh = true
		}
	}
	m.mu.Unlock()
	if fresh {
		what, _ := describeGroups(w.procs)
		m.notes.sendStop(GuardStop{What: what, Why: s.why(), Disk: s.disk})
	}
}

// stopQuit ends the guard, once. The manager calls it as it closes or
// hands over.
func (m *Manager) stopQuit() {
	m.quitOnce.Do(func() { close(m.quit) })
}
