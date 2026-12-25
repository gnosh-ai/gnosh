//go:build darwin

package trust

import (
	"io/fs"
	"syscall"
	"time"
)

// madeAt is when a folder was made, and whether the system says. A program
// that gives the folder an older time of change (tar and rsync do) moves this
// back with it, and the folder is taken for another from then on: the person
// is asked once more.
func madeAt(_ string, info fs.FileInfo) (time.Time, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Birthtimespec.Sec <= 0 {
		return time.Time{}, false
	}
	return time.Unix(st.Birthtimespec.Sec, st.Birthtimespec.Nsec), true
}
