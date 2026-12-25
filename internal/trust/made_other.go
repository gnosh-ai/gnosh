//go:build !linux && !darwin

package trust

import (
	"io/fs"
	"time"
)

// madeAt is when a folder was made, where the system says: here it does
// not.
func madeAt(string, fs.FileInfo) (time.Time, bool) { return time.Time{}, false }
