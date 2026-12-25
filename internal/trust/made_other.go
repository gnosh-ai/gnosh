//go:build !linux && !darwin

package trust

import (
	"io/fs"
	"time"
)

// madeAt is when a folder was made, where the system says: here it does
// not.
func madeAt(string, fs.FileInfo) (time.Time, bool) { return time.Time{}, false }

// madeMovesBack says that a program can give a folder an earlier time of
// making than it has.
const madeMovesBack = false
