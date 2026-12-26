package drive

import "golang.org/x/sys/unix"

// socketPeer is the process at the other end of the Unix socket fd, as the
// kernel says (SO_PEERCRED): no process can claim another's.
func socketPeer(fd int) (int, error) {
	cred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return 0, err
	}
	return int(cred.Pid), nil
}

// keepToSelf makes this process one no other of the same user may look into
// (not dumpable): its files under /proc, the pipes to the login among them,
// are the system's alone, and nothing can be written into them from outside.
func keepToSelf() { _ = unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0) }
