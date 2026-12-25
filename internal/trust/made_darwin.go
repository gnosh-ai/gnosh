//go:build darwin

package trust

import (
	"io/fs"
	"syscall"
	"time"
)

// madeAt is when a folder was made, and whether the system says. A program
// that gives the folder an older time of change (utimes) moves this back
// with it; nothing moves it forward.
func madeAt(_ string, info fs.FileInfo) (time.Time, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Birthtimespec.Sec <= 0 {
		return time.Time{}, false
	}
	return time.Unix(st.Birthtimespec.Sec, st.Birthtimespec.Nsec), true
}

// madeMovesBack says that a program can give a folder an earlier time of
// making than it has: tar and rsync do, with an older time of change.
const madeMovesBack = true
