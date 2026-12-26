//go:build !darwin

package drive

// NewTerminal is Apple's Terminal, which only a Mac has.
func NewTerminal(title string) Terminal { return nil }
