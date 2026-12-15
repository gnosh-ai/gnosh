//go:build unix

package picture

import (
	"os/exec"
	"syscall"
)

// detach gives the program a session of its own: it has no terminal to
// read from or write over, and a viewer it leaves running goes on after
// gnosh has ended.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
