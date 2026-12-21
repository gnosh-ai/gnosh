package shelltool

import (
	"cmp"
	"slices"
	"time"
)

// The disk guard.
//
// A command that fills a disk breaks what writes there: gnosh's own session
// files, the model's server, the machine. So at each of the memory guard's
// looks (memguard.go), the guard also reads how much is free on each local
// filesystem that can be written (network ones are left alone: a look must
// not hang). While a filesystem within twice its reserve loses space, it
// notes the space each file gnosh's sessions hold open for writing there
// takes. When less than the reserve is free and the filesystem is filling
// fast (1 MiB a second or more, full within a minute at that rate), the
// session whose files there grew the most since the last look is killed at
// once, if they grew by at least half of what the filesystem lost: it is
// what fills the disk.
//
// What it wrote stays. The model is told what was stopped, how much it
// wrote, where, the files, and to remove what of them is not needed: in a
// foreground result, in the news of a background command's end, or in a
// note for what was left running. Linux only, as the memory guard.

// diskBound is one filesystem.
type diskBound struct {
	dev        uint64 // its device, as mountinfo gives it
	where      string // where it is mounted, for the words
	size, free int64  // its size, and what is free to a user who is not root
}

// reserve is how much of the filesystem the guard keeps free: a sixty-fourth
// of it, and at least 1 GiB or an eighth of it, whichever is less; at most
// 4 GiB, which is a few seconds of the fastest disk.
func (d diskBound) reserve() int64 {
	return min(max(d.size/64, min(1<<30, d.size/8)), 4<<30)
}

// diskFillRate is the least a filesystem must lose a second, and
// diskFillTime how soon it must be full at that rate, for the guard to act:
// a disk that sits nearly full, or fills slowly, is left alone.
const (
	diskFillRate = 1 << 20
	diskFillTime = time.Minute
)

// filling says whether a filesystem with free left, which lost gone in over,
// is filling fast: 1 MiB a second or more, and full within a minute at that
// rate.
func filling(free, gone int64, over time.Duration) bool {
	if gone <= 0 || over <= 0 {
		return false
	}
	rate := float64(gone) / over.Seconds()
	return rate >= diskFillRate && float64(free) <= rate*diskFillTime.Seconds()
}

// heldFile is a regular file a process holds open for writing: the
// filesystem it is on (disk), its identity (dev, ino), the space it takes.
type heldFile struct {
	disk, dev, ino uint64
	size           int64
	path           string
}

// fileKey names a file on its filesystem.
type fileKey struct{ dev, ino uint64 }

// fileSeen is a file as a look saw it: the filesystem it is on, the space
// it takes, and the session that holds it open for writing.
type fileSeen struct {
	disk uint64
	size int64
	sid  int
	path string
}

// diskLook is what the disk guard saw at one look, to compare the next with.
type diskLook struct {
	at    time.Time
	free  map[uint64]int64 // by device
	files map[fileKey]fileSeen
}

// checkDisk looks once: when a filesystem is nearly full and filling fast,
// it stops the session of gnosh's whose files there grew the most since
// the last look, if they grew by at least half of what the filesystem lost.
func (m *Manager) checkDisk() {
	m.mu.Lock()
	idle := m.closed || m.handoff != nil
	m.mu.Unlock()
	if idle || m.disks == nil {
		return
	}
	ds := m.disks()
	// Files are noted on the filesystems within twice their reserve, and
	// only at a look where one of them lost space since the last: one that
	// sits nearly full, a small /boot say, costs no look at the processes.
	// A quiet look keeps what was noted, so that a writer in bursts is
	// measured over the whole time since.
	// A look loses space when it lost at least what the fill rate would in
	// one look: less can never come to a kill.
	every := m.opt.MemoryCheck
	if every <= 0 {
		every = memCheck
	}
	least := int64(diskFillRate * every.Seconds())
	was := m.diskFree
	m.diskFree = make(map[uint64]int64, len(ds))
	near := make(map[uint64]bool)
	losing := false
	for _, d := range ds {
		m.diskFree[d.dev] = d.free
		if d.size > 0 && d.free < 2*d.reserve() {
			near[d.dev] = true
			if prev, ok := was[d.dev]; ok && prev-d.free >= least {
				losing = true
			}
		}
	}
	if len(near) == 0 {
		m.diskSeen = nil
		return
	}
	if !losing {
		return
	}
	ws := m.sessions()
	now := &diskLook{at: m.opt.Now(), free: make(map[uint64]int64), files: make(map[fileKey]fileSeen)}
	for _, d := range ds {
		now.free[d.dev] = d.free
	}
	// A file several sessions hold counts for none of them (sid -1): which
	// of them writes it is not known.
	tables := make(mountTables)
	for _, w := range ws {
		for _, p := range w.procs {
			for _, f := range m.held(p.pid, near, tables) {
				key := fileKey{f.dev, f.ino}
				if cur, ok := now.files[key]; ok && cur.sid != w.sid {
					cur.sid = -1
					now.files[key] = cur
				} else if !ok {
					now.files[key] = fileSeen{disk: f.disk, size: f.size, sid: w.sid, path: f.path}
				}
			}
		}
	}
	last := m.diskSeen
	m.diskSeen = now
	if last == nil {
		return
	}
	over := now.at.Sub(last.at)
	if over <= 0 {
		return
	}
	// The filesystem that lost the most first.
	lost := func(d diskBound) int64 {
		was, ok := last.free[d.dev]
		if !ok {
			return 0
		}
		return was - d.free
	}
	slices.SortFunc(ds, func(a, b diskBound) int { return cmp.Compare(lost(b), lost(a)) })
	for _, d := range ds {
		gone := lost(d)
		if d.size <= 0 || d.free >= d.reserve() || gone <= 0 {
			continue
		}
		if !filling(d.free, gone, over) {
			continue
		}
		i, grew, files, ok := filler(ws, last.files, now.files, d.dev, gone)
		if !ok {
			continue
		}
		s := &guardStop{disk: true, wrote: grew, over: over, where: d.where,
			bound: memBound{limit: d.size, used: d.size - d.free}, files: files}
		m.diskSeen = nil
		m.stopForGuard(ws[i], s)
		return
	}
}

// filler picks, of sessions between two looks, the one whose files on
// device dev grew the most, if they grew by at least half of what the
// filesystem lost: what fills it. A file first seen at the second look is
// not counted: how much of it was there before is not known. It returns
// the session, how much its files grew, and the biggest of those that grew,
// at most three, as "path (size)".
func filler(ws []weighed, last, now map[fileKey]fileSeen, dev uint64, lost int64) (int, int64, []string, bool) {
	grew := make(map[int]int64)
	for key, f := range now {
		if was, ok := last[key]; ok && f.disk == dev && was.sid == f.sid {
			grew[f.sid] += max(f.size-was.size, 0)
		}
	}
	best, most := -1, int64(0)
	for i, w := range ws {
		if g := grew[w.sid]; g > most {
			best, most = i, g
		}
	}
	if best < 0 || 2*most < lost {
		return 0, 0, nil, false
	}
	var files []fileSeen
	for key, f := range now {
		if was, ok := last[key]; ok && f.disk == dev && f.sid == ws[best].sid && f.size > was.size {
			files = append(files, f)
		}
	}
	slices.SortFunc(files, func(a, b fileSeen) int { return cmp.Compare(b.size, a.size) })
	var names []string
	for _, f := range files[:min(len(files), 3)] {
		names = append(names, f.path+" ("+byteSize(f.size)+")")
	}
	return best, most, names, true
}

// DiskRoom returns how much is free on the filesystem that holds path, and
// its size. ok is false where the guard is off, or nothing could be read.
func DiskRoom(path string) (free, size int64, ok bool) {
	if !guardHere {
		return 0, 0, false
	}
	return statDisk(path)
}
