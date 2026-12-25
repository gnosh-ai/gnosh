//go:build unix

package deliver

import (
	"io/fs"
	"os"
	"syscall"
	"testing"
)

// ownedInfo describes a file with an owner of the test's choosing.
type ownedInfo struct {
	fs.FileInfo
	sys any
}

func (i ownedInfo) Sys() any { return i.sys }

// A delivered file is served while it is this account's or root's. Another
// account's is a stranger's, and so is one whose owner cannot be told.
func TestStrangerOwns(t *testing.T) {
	info, err := os.Lstat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if strangerOwns(info) {
		t.Error("a folder this account made is taken for a stranger's")
	}
	if strangerOwns(ownedInfo{info, &syscall.Stat_t{Uid: 0}}) {
		t.Error("root's file is taken for a stranger's")
	}
	if !strangerOwns(ownedInfo{info, &syscall.Stat_t{Uid: uint32(os.Getuid()) + 1}}) {
		t.Error("another account's file is not taken for a stranger's")
	}
	if !strangerOwns(ownedInfo{info, nil}) {
		t.Error("a file whose owner cannot be told is not taken for a stranger's")
	}
}
