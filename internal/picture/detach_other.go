//go:build !unix

package picture

import "os/exec"

// detach does nothing where gnosh opens no pictures (NewViewer).
func detach(*exec.Cmd) {}
