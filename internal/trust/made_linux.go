//go:build linux

package trust

import (
	"io/fs"
	"time"

	"golang.org/x/sys/unix"
)

// madeAt is when the folder at path was made, and whether the system says:
// ext4, xfs and btrfs do, and no program can change it there. A container's
// overlay does not count: a folder of its image is made anew, by its time,
// when something is first written in it.
func madeAt(path string, _ fs.FileInfo) (time.Time, bool) {
	var on unix.Statfs_t
	if err := unix.Statfs(path, &on); err != nil || on.Type == unix.OVERLAYFS_SUPER_MAGIC {
		return time.Time{}, false
	}
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_BTIME, &st); err != nil || st.Mask&unix.STATX_BTIME == 0 {
		return time.Time{}, false
	}
	return time.Unix(st.Btime.Sec, int64(st.Btime.Nsec)), true
}

// madeMovesBack says that a program can give a folder an earlier time of
// making than it has.
const madeMovesBack = false
