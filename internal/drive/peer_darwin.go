package drive

import "golang.org/x/sys/unix"

// socketPeer is the process at the other end of the Unix socket fd, as the
// kernel says (LOCAL_PEERPID): no process can claim another's.
func socketPeer(fd int) (int, error) {
	return unix.GetsockoptInt(fd, unix.SOL_LOCAL, unix.LOCAL_PEERPID)
}

// keepToSelf is nothing on macOS: it has no /proc, and no process opens
// another's pipes.
func keepToSelf() {}
