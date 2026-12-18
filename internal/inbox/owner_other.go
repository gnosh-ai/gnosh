//go:build !unix

package inbox

import "os"

// noFollow and noWait have no counterpart here: the inbox is for the Unix
// machines gnosh is released for.
const (
	noFollow = 0
	noWait   = 0
)

// mine reports whether the file belongs to this account; here, where
// files carry no owner gnosh reads, it always does.
func mine(os.FileInfo) bool { return true }
