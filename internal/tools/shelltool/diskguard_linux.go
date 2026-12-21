package shelltool

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// localTypes are the filesystems the disk guard watches: those on this
// machine's disks or in its memory. A network filesystem may hang a look,
// and a read-only or pseudo one never fills.
var localTypes = map[string]bool{
	"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true, "zfs": true, "f2fs": true,
	"bcachefs": true, "jfs": true, "reiserfs": true, "vfat": true, "exfat": true, "ntfs": true, "ntfs3": true,
	"tmpfs": true, "ramfs": true, "overlay": true,
}

// mountLine is a line of /proc/self/mountinfo, as much as the guard needs.
type mountLine struct {
	id     int
	dev    uint64
	path   string
	fstype string
	rw     bool
}

// parseMountinfo reads /proc/self/mountinfo: "36 35 98:0 /mnt1 /mnt/parent
// rw,noatime master:1 - ext3 /dev/root rw,errors=continue".
func parseMountinfo(data []byte) []mountLine {
	var out []mountLine
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		left, right, ok := bytes.Cut(line, []byte(" - "))
		if !ok {
			continue
		}
		f, r := bytes.Fields(left), bytes.Fields(right)
		if len(f) < 6 || len(r) < 1 {
			continue
		}
		id, err := strconv.Atoi(string(f[0]))
		if err != nil {
			continue
		}
		maj, min, ok := bytes.Cut(f[2], []byte{':'})
		major, err1 := strconv.ParseUint(string(maj), 10, 32)
		minor, err2 := strconv.ParseUint(string(min), 10, 32)
		if !ok || err1 != nil || err2 != nil {
			continue
		}
		opts := "," + string(f[5]) + ","
		out = append(out, mountLine{
			id:     id,
			dev:    mkdev(major, minor),
			path:   unescapeMount(string(f[4])),
			fstype: string(r[0]),
			rw:     strings.Contains(opts, ",rw,"),
		})
	}
	return out
}

// mkdev makes a device number as stat gives it on Linux.
func mkdev(major, minor uint64) uint64 {
	return (minor & 0xff) | ((major & 0xfff) << 8) | ((minor &^ 0xff) << 12) | ((major &^ 0xfff) << 32)
}

// unescapeMount undoes mountinfo's octal escapes of a path ("\040" for a
// space).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// readDisks reads the local filesystems that can be written, one for each
// device: where it is first mounted, its size and what is free to a user
// who is not root. A device none of whose mounts answers is left out.
func readDisks() []diskBound {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	var devs []uint64
	paths := make(map[uint64][]string)
	for _, ml := range parseMountinfo(data) {
		if !ml.rw || !localTypes[ml.fstype] {
			continue
		}
		if _, ok := paths[ml.dev]; !ok {
			devs = append(devs, ml.dev)
		}
		paths[ml.dev] = append(paths[ml.dev], ml.path)
	}
	var out []diskBound
	for _, dev := range devs {
		for _, p := range paths[dev] {
			if free, size, ok := statDisk(p); ok {
				out = append(out, diskBound{dev: dev, where: p, size: size, free: free})
				break
			}
		}
	}
	return out
}

// statDisk reads how much is free, to a user who is not root, on the
// filesystem that holds path, and its size.
func statDisk(path string) (free, size int64, ok bool) {
	var fs syscall.Statfs_t
	if syscall.Statfs(path, &fs) != nil {
		return 0, 0, false
	}
	block := int64(fs.Frsize)
	if block <= 0 {
		block = int64(fs.Bsize)
	}
	return int64(fs.Bavail) * block, int64(fs.Blocks) * block, true
}

// mountTables maps, for each mount namespace a look meets, its mount ids
// to the devices mounted (mountinfo's major:minor, which is the same in
// every namespace, where stat's own device is not: btrfs gives each
// subvolume one of its own). One serves one look.
type mountTables map[string]map[int]uint64

// of returns the table of the mount namespace process pid is in, or nil.
func (t mountTables) of(pid int) map[int]uint64 {
	dir := "/proc/" + strconv.Itoa(pid)
	ns, err := os.Readlink(dir + "/ns/mnt")
	if err != nil {
		return nil
	}
	if m, ok := t[ns]; ok {
		return m
	}
	m := make(map[int]uint64)
	if data, err := os.ReadFile(dir + "/mountinfo"); err == nil {
		for _, ml := range parseMountinfo(data) {
			m[ml.id] = ml.dev
		}
	}
	t[ns] = m
	return m
}

// heldFiles lists the regular files process pid holds open for writing on
// the filesystems named (by device), each with the filesystem it is on,
// its identity, and the space it takes (its blocks: a file with holes
// takes less than its length, one with space set aside more). A socket or
// a pipe is passed over by its name, and the mount of a file is read from
// fdinfo before it is looked at, so that a file on any other filesystem, a
// network one say, is never touched.
func heldFiles(pid int, near map[uint64]bool, tables mountTables) []heldFile {
	mounts := tables.of(pid)
	if mounts == nil {
		return nil
	}
	dir := "/proc/" + strconv.Itoa(pid)
	f, err := os.Open(dir + "/fd")
	if err != nil {
		return nil
	}
	fds, _ := f.Readdirnames(-1)
	f.Close()
	var out []heldFile
	for _, fd := range fds {
		path, err := os.Readlink(dir + "/fd/" + fd)
		if err != nil || !strings.HasPrefix(path, "/") {
			continue // a socket, a pipe, an anonymous inode
		}
		info, err := os.ReadFile(dir + "/fdinfo/" + fd)
		if err != nil {
			continue
		}
		flags, okF := fdinfoValue(info, "flags:", 8)
		mnt, okM := fdinfoValue(info, "mnt_id:", 10)
		disk, okD := mounts[int(mnt)]
		if !okF || !okM || !okD || flags&3 == 0 || !near[disk] {
			continue // read only, or on a filesystem not watched now
		}
		var st syscall.Stat_t
		if syscall.Stat(dir+"/fd/"+fd, &st) != nil || st.Mode&syscall.S_IFMT != syscall.S_IFREG {
			continue
		}
		out = append(out, heldFile{disk: disk, dev: uint64(st.Dev), ino: st.Ino, size: st.Blocks * 512, path: path})
	}
	return out
}

// fdinfoValue reads one number from a /proc/<pid>/fdinfo/<fd> file, in
// base.
func fdinfoValue(data []byte, key string, base int) (uint64, bool) {
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if rest, ok := bytes.CutPrefix(line, []byte(key)); ok {
			v, err := strconv.ParseUint(string(bytes.TrimSpace(rest)), base, 64)
			return v, err == nil
		}
	}
	return 0, false
}
