//go:build !unix

package ui

import (
	"fmt"
	"os"
)

// SidePaneMain is gnosh --side-pane=<file>, which runs only where tmux does.
func SidePaneMain(args []string) int {
	fmt.Fprintln(os.Stderr, "gnosh: the side panel runs in tmux, which this system has not")
	return 1
}
