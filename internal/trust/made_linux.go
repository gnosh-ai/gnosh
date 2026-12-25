//go:build linux

package trust

import (
	"io/fs"
	"time"

	"golang.org/x/sys/unix"
)

// madeAt is when the folder at path was made, and whether the system says:
// ext4, xfs and btrfs do, and no program can change it there. A container's
// overlay passes it on. (A folder of the container's image is made anew, by
// its time, when something is first written in it, and is taken for another
// from then on: the person is asked once more. And the top folder of a FAT
// disk says 0, with the same number on every disk.)
func madeAt(path string, _ fs.FileInfo) (time.Time, bool) {
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_BTIME, &st); err != nil || st.Mask&unix.STATX_BTIME == 0 || st.Btime.Sec <= 0 {
		return time.Time{}, false
	}
	return time.Unix(st.Btime.Sec, int64(st.Btime.Nsec)), true
}
