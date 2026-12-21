//go:build !unix

package ui

import (
	"fmt"
	"os"
)

// ThoughtMain is gnosh --thought, which runs only where tmux does.
func ThoughtMain(args []string) int {
	fmt.Fprintln(os.Stderr, "gnosh: a thought's popup runs in tmux, which this system has not")
	return 1
}

// alive, mine and readPlain are thought_unix.go's; without tmux nothing
// needs them.
func alive(int) bool { return false }

func mine(os.FileInfo) bool { return true }

func readPlain(string, int64) ([]byte, error) { return nil, errNotPlain }
