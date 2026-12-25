package update

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// State is what gnosh keeps between its looks for a release, in one small
// file for all of a person's sessions on a machine: so that five sessions
// started in a row ask the release's address once, and a release the
// person said to pass over is not offered in every one of them.
type State struct {
	// Checked is when the address was last asked and answered, and Latest
	// what it said then; nil when nothing had been released.
	Checked time.Time `json:"checked"`
	Latest  *Release  `json:"latest,omitempty"`
	// Skipped is the version of the release the person said not to be
	// asked about again, "1.1.0"; "" for none. A later release is offered
	// again.
	Skipped string `json:"skipped,omitempty"`
}

// ReadState reads the file at path. A file that is not there, or cannot
// be read as one, gives the empty State: what gnosh wrote itself never
// stops it, and the next look writes the file afresh.
func ReadState(path string) State {
	var s State
	data, err := os.ReadFile(path)
	if err != nil {
		return State{}
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return State{}
	}
	if s.Latest != nil {
		// What the file holds is held to the same rule as what a release
		// says: a file somebody else wrote names no program to fetch.
		data, err := json.Marshal(s.Latest)
		if err != nil {
			return State{Skipped: s.Skipped}
		}
		if s.Latest, err = Parse(data); err != nil {
			return State{Skipped: s.Skipped}
		}
	}
	return s
}

// Write writes the state to the file at path, whole or not at all: a
// session that reads it meanwhile, or after a crash, reads the old file or
// the new one.
func (s State) Write(path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("what gnosh knows of its releases could not be written down: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("what gnosh knows of its releases could not be kept in %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".update-*")
	if err != nil {
		return fmt.Errorf("what gnosh knows of its releases could not be kept in %s: %w", dir, err)
	}
	_, werr := tmp.Write(append(data, '\n'))
	if werr == nil {
		werr = tmp.Sync()
	}
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("what gnosh knows of its releases could not be kept in %s: %w", path, werr)
	}
	return nil
}
