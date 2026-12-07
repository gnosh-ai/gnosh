//go:build linux || darwin

package shelltool

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

// canHandOver says a handover is built for this system: the process id
// outlives an exec, with the children and the open files that go by it.
const canHandOver = true

// dupPipe opens the reading end of a command's output pipe a second time,
// under a descriptor that is not closed on exec: the one the program that
// takes this process's place reads on from. The first stays as it is, so
// that nothing this process still starts inherits it.
func dupPipe(f *os.File) (int, error) {
	conn, err := f.SyscallConn()
	if err != nil {
		return -1, err
	}
	fd, dupErr := -1, error(nil)
	if err := conn.Control(func(old uintptr) {
		for {
			if fd, dupErr = syscall.Dup(int(old)); dupErr != syscall.EINTR {
				return
			}
		}
	}); err != nil {
		return -1, err
	}
	if dupErr != nil {
		return -1, dupErr
	}
	return fd, nil
}

// adoptPipe makes the descriptor a handover named this process's file to
// read a command's output from: it must be a pipe, and one that can be
// waited on. It is closed on exec from here on. A descriptor that is no
// pipe is left alone: it is not what the handover said, and so not this
// function's to close.
func adoptPipe(fd int) (*os.File, error) {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return nil, fmt.Errorf("descriptor %d is not open: %w", fd, err)
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFIFO {
		return nil, fmt.Errorf("descriptor %d is not a pipe", fd)
	}
	syscall.CloseOnExec(fd)
	// In non-blocking mode the file is one the runtime can wait on, as the
	// pipe was in the gnosh that made it.
	if err := syscall.SetNonblock(fd, true); err != nil {
		syscall.Close(fd)
		return nil, fmt.Errorf("descriptor %d: %w", fd, err)
	}
	f := os.NewFile(uintptr(fd), "|0")
	if f == nil {
		return nil, fmt.Errorf("descriptor %d cannot be used", fd)
	}
	if err := f.SetReadDeadline(time.Time{}); err != nil {
		f.Close()
		return nil, fmt.Errorf("the pipe cannot be waited on here: %w", err)
	}
	return f, nil
}

// closeFd closes a descriptor a handover named.
func closeFd(fd int) {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err == nil && st.Mode&syscall.S_IFMT == syscall.S_IFIFO {
		syscall.Close(fd)
	}
}

// How a process that should be this one's child stands.
const (
	childNotOurs = iota // it is not this process's child (any more)
	childRuns           // it is, and has not exited
	childExited         // it had exited: it is reaped by the asking
)

// childState asks the kernel how the process pid stands, as only its parent
// can ask: a process that is not this one's child is not this one's to
// follow, or to signal. One that has exited is reaped by the asking, and st
// is how it exited.
func childState(pid int) (state int, st exitStatus, err error) {
	if pid <= 1 {
		return childNotOurs, exitStatus{code: -1}, errors.New("no such child")
	}
	var ws syscall.WaitStatus
	for {
		got, err := syscall.Wait4(pid, &ws, syscall.WNOHANG, nil)
		switch {
		case err == syscall.EINTR:
			continue
		case err != nil:
			return childNotOurs, exitStatus{code: -1}, err
		case got == 0:
			return childRuns, exitStatus{}, nil
		}
		return childExited, statusOf(ws), nil
	}
}

// statusOf is a wait status as an exitStatus.
func statusOf(ws syscall.WaitStatus) exitStatus {
	if ws.Signaled() {
		return exitStatus{code: 128 + int(ws.Signal()), sig: ws.Signal()}
	}
	return exitStatus{code: ws.ExitStatus()}
}

// reapTaken waits for the shell of a command taken over from another gnosh
// to exit, as reap does for one this gnosh started.
func (j *job) reapTaken() {
	defer j.m.wg.Done()
	var ws syscall.WaitStatus
	for {
		_, err := syscall.Wait4(j.pid, &ws, 0, nil)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			j.waitErr = err
		} else {
			st := statusOf(ws)
			j.exit = &st
		}
		break
	}
	close(j.exited)
}

// execSelf puts the program at self in place of this process.
func execSelf(self string, argv, env []string) error {
	return syscall.Exec(self, argv, env)
}
