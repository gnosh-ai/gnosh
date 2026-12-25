package trust

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// Mark tells a folder from any other that is put at its path later. What a
// person decides about a folder (that it is trusted, what they save for
// it) is kept with its mark, and counts for that very folder: a stranger's
// repository put where one was deleted starts with nothing.
type Mark struct {
	// Inode is the folder's inode number. It is not enough by itself: ext4
	// gives the number of a folder that was deleted to the next one made,
	// and the top folder of every disk has the same.
	Inode uint64 `json:"inode"`
	// Made is when the folder was made, and zero where the system does not
	// say.
	Made time.Time `json:"made,omitzero"`
}

// errNotTold is look's error on a system that does not tell folders apart.
var errNotTold = errors.New("this system does not say which folder is which")

// MarkOf returns the mark of the folder at path.
func MarkOf(path string) (Mark, error) {
	m, _, err := look(path)
	return m, err
}

// look returns the mark of the folder at path, and the number of the device
// it is on, which can change from one start of the machine to the next.
func look(path string) (m Mark, device uint64, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return Mark{}, 0, err
	}
	if !info.IsDir() {
		return Mark{}, 0, fmt.Errorf("%s is not a folder", path)
	}
	dev, ino, _, ok := identity(info)
	if !ok {
		return Mark{}, 0, errNotTold
	}
	m.Inode = ino
	if made, ok := madeAt(path, info); ok {
		m.Made = made.UTC()
	}
	return m, dev, nil
}

// Same reports whether m, taken of a folder earlier, is the mark of the
// folder that has the mark now. When it was made settles it, wherever the
// system said so as m was taken.
func (m Mark) Same(now Mark) bool {
	if m.Inode != now.Inode {
		return false
	}
	return m.Made.IsZero() || now.Made.Equal(m.Made) || madeMovesBack && !now.Made.IsZero() && now.Made.Before(m.Made)
}

// MadeAfter reports whether the folder was made after t, a time in whole
// seconds at which an older gnosh, which kept no marks, noted something
// about the folder then at its path: another one, if so.
func (m Mark) MadeAfter(t time.Time) bool {
	return !m.Made.IsZero() && m.Made.Truncate(time.Second).After(t)
}
