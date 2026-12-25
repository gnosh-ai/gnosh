//go:build unix

package inbox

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

// A file is this account's only when the system says so: the private key
// and the inbox's folders are used on that word, so one whose owner cannot
// be told is refused as another account's is.
func TestMine(t *testing.T) {
	info, err := os.Lstat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !mine(info) {
		t.Error("a folder this account made is not taken for its own")
	}
	if mine(ownedInfo{info, &syscall.Stat_t{Uid: uint32(os.Getuid()) + 1}}) {
		t.Error("another account's file is taken for this one's")
	}
	if mine(ownedInfo{info, nil}) {
		t.Error("a file whose owner cannot be told is taken for this account's")
	}
}
