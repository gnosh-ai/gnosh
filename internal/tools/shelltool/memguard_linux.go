package shelltool

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// cgroupRoot is where the kernel shows control groups (cgroup v2).
const cgroupRoot = "/sys/fs/cgroup"

// readBounds reads the bounds on the memory of gnosh's programs: the
// machine's memory, and the limit of each control group gnosh is in that
// has one, from gnosh's own group out to the root. It returns what it
// could read, which may be nothing.
func readBounds() []memBound {
	var out []memBound
	if b, ok := machineBound(); ok {
		out = append(out, b)
	}
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return out
	}
	path, ok := unifiedPath(data)
	if !ok {
		return out
	}
	dir := filepath.Join(cgroupRoot, path)
	for strings.HasPrefix(dir, cgroupRoot) {
		if b, ok := groupBound(dir); ok {
			out = append(out, b)
		}
		if dir == cgroupRoot {
			break
		}
		dir = filepath.Dir(dir)
	}
	return out
}

// unifiedPath returns the path of a process's control group in the
// unified hierarchy (cgroup v2) from its /proc/<pid>/cgroup: the line
// "0::/user.slice/...". A machine with the older hierarchies alone has no
// such line, and gives no bound here.
func unifiedPath(data []byte) (string, bool) {
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if rest, ok := bytes.CutPrefix(line, []byte("0::")); ok {
			p := string(rest)
			if !strings.HasPrefix(p, "/") || strings.Contains(p, "..") {
				return "", false
			}
			return p, true
		}
	}
	return "", false
}

// machineBound reads the machine's memory and how much of it is in use:
// all of it, less what the kernel calls available, which counts the
// caches it can drop.
func machineBound() (memBound, bool) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return memBound{}, false
	}
	total, okT := kbField(data, "MemTotal:")
	avail, okA := kbField(data, "MemAvailable:")
	if !okT || !okA || total <= 0 || avail < 0 || avail > total {
		return memBound{}, false
	}
	return memBound{limit: total, used: total - avail}, true
}

// groupBound reads a control group's memory limit, the lower of its soft
// one (memory.high) and its hard one (memory.max), and what is in use
// under it (memory.current), less what the kernel can drop (active_file,
// inactive_file and slab_reclaimable of memory.stat), as MemAvailable
// counts it for the machine: a group that reads files sits at its limit with
// cache, which is no shortage. ok is false when the group has no limit, or
// none could be read.
func groupBound(dir string) (memBound, bool) {
	limit := int64(0)
	for _, name := range []string{"memory.high", "memory.max"} {
		if v, ok := limitFile(filepath.Join(dir, name)); ok && (limit == 0 || v < limit) {
			limit = v
		}
	}
	if limit <= 0 {
		return memBound{}, false
	}
	current, ok := intFile(filepath.Join(dir, "memory.current"))
	if !ok {
		return memBound{}, false
	}
	if stat, err := os.ReadFile(filepath.Join(dir, "memory.stat")); err == nil {
		for _, key := range []string{"active_file", "inactive_file", "slab_reclaimable"} {
			if v, ok := statValue(stat, key); ok {
				current -= v
			}
		}
	}
	return memBound{limit: limit, used: max(current, 0), group: true}, true
}

// limitFile reads a limit file of a control group: a number of bytes, or
// "max" for none, which gives ok false.
func limitFile(path string) (int64, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

// intFile reads a file that holds one number.
func intFile(path string) (int64, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	return v, err == nil
}

// statValue reads one value, "key 1234", from a memory.stat.
func statValue(data []byte, key string) (int64, bool) {
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		k, v, ok := bytes.Cut(line, []byte{' '})
		if ok && string(k) == key {
			n, err := strconv.ParseInt(string(bytes.TrimSpace(v)), 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}

// kbField reads one value from a file of "Name:   1234 kB" lines, such as
// /proc/meminfo, in bytes.
func kbField(data []byte, name string) (int64, bool) {
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		rest, ok := bytes.CutPrefix(line, []byte(name))
		if !ok {
			continue
		}
		f := bytes.Fields(rest)
		if len(f) == 0 {
			return 0, false
		}
		n, err := strconv.ParseInt(string(f[0]), 10, 64)
		if err != nil {
			return 0, false
		}
		if len(f) > 1 && string(f[1]) == "kB" {
			n *= 1024
		}
		return n, true
	}
	return 0, false
}

// procWeight is the memory only process pid holds, in RAM and in swap, and
// how much of it is in swap: its share of the anonymous and shared memory
// it maps and of what of that is swapped out (Pss_Anon, Pss_Shmem and
// SwapPss of smaps_rollup), so that what a forked worker shares with its
// parent counts once; where smaps_rollup does not say, its own counts
// (RssAnon, RssShmem, VmSwap of status). 0 when the process is gone. File
// pages it maps are not counted: the kernel can drop them.
func procWeight(pid int) (held, swap int64) {
	dir := "/proc/" + strconv.Itoa(pid)
	if data, err := os.ReadFile(dir + "/smaps_rollup"); err == nil {
		if anon, ok := kbField(data, "Pss_Anon:"); ok {
			shmem, _ := kbField(data, "Pss_Shmem:")
			swap, _ = kbField(data, "SwapPss:")
			return anon + shmem + swap, swap
		}
	}
	data, err := os.ReadFile(dir + "/status")
	if err != nil {
		return 0, 0
	}
	anon, _ := kbField(data, "RssAnon:")
	shmem, _ := kbField(data, "RssShmem:")
	swap, _ = kbField(data, "VmSwap:")
	return anon + shmem + swap, swap
}

// guardHere says the memory guard works on this system.
const guardHere = true

// scanSessions looks at /proc once, and lists by session the live
// processes of the sessions in want, and in every other session the
// processes of this user with no controlling terminal that carry mark
// ("NAME=value") in their environment: what a command's child started in a
// session of its own. (A terminal's shell, or a tmux pane, is the person's
// to keep, even where the mark has reached it through a server a command
// started.) An environment is read once for each program a process runs,
// and seen keeps what was found, for the next look.
func scanSessions(want map[int]bool, mark string, seen map[procKey]markSeen) map[int][]procInfo {
	out := make(map[int][]procInfo)
	dir, err := os.Open("/proc")
	if err != nil {
		return out
	}
	names, err := dir.Readdirnames(-1)
	dir.Close()
	if err != nil {
		return out
	}
	uid, self := uint32(os.Getuid()), os.Getpid()
	here := make(map[procKey]bool)
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil || pid <= 1 || pid == self {
			continue
		}
		s, _, errno := syscall.RawSyscall(syscall.SYS_GETSID, uintptr(pid), 0, 0)
		if errno != 0 {
			continue // gone
		}
		sid := int(s)
		booked := want[sid]
		if !booked {
			var fi syscall.Stat_t
			if syscall.Stat("/proc/"+name, &fi) != nil || fi.Uid != uid {
				continue
			}
		}
		data, err := os.ReadFile("/proc/" + name + "/stat")
		if err != nil {
			continue
		}
		st, ok := parseStat(data)
		if !ok || st.session != sid || st.state == 'Z' || st.state == 'X' {
			continue
		}
		p := procInfo{
			pid:   pid,
			ppid:  st.ppid,
			pgid:  st.pgid,
			start: st.start,
			name:  st.name,
			image: st.name + "@" + strconv.FormatUint(st.stack, 16),
		}
		if !booked {
			if st.tty != 0 {
				continue
			}
			key := procKey{pid, st.start}
			here[key] = true
			v, ok := seen[key]
			if !ok || v.image != p.image {
				has, err := procEnvHas(pid, mark)
				if err != nil {
					continue
				}
				v = markSeen{image: p.image, marked: has}
				seen[key] = v
			}
			if !v.marked {
				continue
			}
		}
		out[sid] = append(out[sid], p)
	}
	for k := range seen {
		if !here[k] {
			delete(seen, k)
		}
	}
	return out
}
