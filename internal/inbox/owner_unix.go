//go:build unix

package inbox

import (
	"os"
	"syscall"
)

// noFollow and noWait are the open flags that make an open fail on a link
// rather than follow it, and open a pipe at once rather than wait for a
// writer.
const (
	noFollow = syscall.O_NOFOLLOW
	noWait   = syscall.O_NONBLOCK
)

// mine reports whether the file belongs to the account this process runs
// as. One whose owner cannot be told does not: the inbox's key and its
// folders are used on this word.
func mine(info os.FileInfo) bool {
	s, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(s.Uid) == os.Getuid()
}
