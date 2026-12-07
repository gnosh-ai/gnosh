//go:build !linux && !darwin

package shelltool

import (
	"os"
)

// canHandOver says no handover is built for this system.
const canHandOver = false

func dupPipe(f *os.File) (int, error) { return -1, errNoHandover }

func adoptPipe(fd int) (*os.File, error) { return nil, errNoHandover }

func closeFd(fd int) {}

// How a process that should be this one's child stands.
const (
	childNotOurs = iota
	childRuns
	childExited
)

func childState(pid int) (state int, st exitStatus, err error) {
	return childNotOurs, exitStatus{code: -1}, errNoHandover
}

func (j *job) reapTaken() {
	defer j.m.wg.Done()
	j.waitErr = errNoHandover
	close(j.exited)
}

func execSelf(self string, argv, env []string) error { return errNoHandover }
