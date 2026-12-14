package improve

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	lock "github.com/gnosh-ai/gnosh/internal/filelock"
)

// What a machine keeps of gnosh's work on itself, in the folder improve
// under gnosh's state directory: when it last ran, what it has spent, by
// day, and what each run did. Every session of the machine reads the same
// folder, and a lock there lets one run at a time.

// Store is the machine's folder of gnosh's work on itself.
type Store struct{ dir string }

// Open is the store under the state directory state.
func Open(state string) *Store { return &Store{dir: filepath.Join(state, "improve")} }

// Dir is the store's folder.
func (s *Store) Dir() string { return s.dir }

// State is when the work last ran, and which head of each pull request a
// review last took, so that one head is reviewed once.
type State struct {
	LastRun time.Time `json:"lastRun,omitzero"`
	// Reviewed maps a pull request's number to the head it was last
	// reviewed at, with what the review found.
	Reviewed map[string]Reviewed `json:"reviewed,omitempty"`
}

// Reviewed is one pull request head as a merge run left it.
type Reviewed struct {
	Head    string `json:"head"`
	Outcome string `json:"outcome"`
}

// Run is one thing a run did, as /improve lists it.
type Run struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"` // "propose", "merge" or "skip"
	Outcome string    `json:"outcome"`
	PR      int       `json:"pr,omitempty"`
	URL     string    `json:"url,omitempty"`
	Dollars float64   `json:"dollars,omitempty"`
}

// spend is one line of the spending book.
type spend struct {
	At      time.Time `json:"at"`
	Day     string    `json:"day"`
	Kind    string    `json:"kind"`
	Model   string    `json:"model"`
	Dollars float64   `json:"dollars"`
}

// Lock takes the store's lock if no run holds it. ok is false, with no
// error, when one does.
func (s *Store) Lock() (release func(), ok bool, err error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, false, err
	}
	release, err = lock.TryFile(filepath.Join(s.dir, "run.lock"))
	if errors.Is(err, lock.ErrContended) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return release, true, nil
}

// Running reports whether a run holds the store's lock now.
func (s *Store) Running() bool {
	release, ok, err := s.Lock()
	if err != nil || !ok {
		return err == nil
	}
	release()
	return false
}

// State reads the store's state; a store that has none yet has the zero
// state.
func (s *Store) State() (State, error) {
	var st State
	raw, err := os.ReadFile(filepath.Join(s.dir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return State{}, fmt.Errorf("improve: %s does not read: %v", filepath.Join(s.dir, "state.json"), err)
	}
	return st, nil
}

// SaveState writes st, whole, by a rename.
func (s *Store) SaveState(st State) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(s.dir, "state.json"), raw)
}

// Due reports whether a run is due at now: every has passed since the
// last one.
func Due(st State, every time.Duration, now time.Time) bool {
	return st.LastRun.IsZero() || now.Sub(st.LastRun) >= every
}

// day is the day a moment falls on, in UTC: the spending cap's day.
func day(t time.Time) string { return t.UTC().Format(time.DateOnly) }

// SpentOn is what the book holds as spent on the day of now, in dollars.
func (s *Store) SpentOn(now time.Time) (float64, error) {
	var total float64
	err := readLines(filepath.Join(s.dir, "spend.jsonl"), func(line []byte) {
		var sp spend
		if json.Unmarshal(line, &sp) == nil && sp.Day == day(now) {
			total += sp.Dollars
		}
	})
	return total, err
}

// Spend puts what a model request cost in the book.
func (s *Store) Spend(now time.Time, kind, model string, dollars float64) error {
	return s.appendJSON("spend.jsonl", spend{At: now, Day: day(now), Kind: kind, Model: model, Dollars: dollars})
}

// Record puts a run's outcome in the run log.
func (s *Store) Record(r Run) error { return s.appendJSON("runs.jsonl", r) }

// Runs are the run log's last n records, oldest first.
func (s *Store) Runs(n int) ([]Run, error) {
	var all []Run
	err := readLines(filepath.Join(s.dir, "runs.jsonl"), func(line []byte) {
		var r Run
		if json.Unmarshal(line, &r) == nil {
			all = append(all, r)
		}
	})
	if len(all) > n {
		all = all[len(all)-n:]
	}
	return all, err
}

// appendJSON appends v to the file name as one line.
func (s *Store) appendJSON(name string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(s.dir, name), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(raw, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// readLines hands each line of the file at path to fn; a file that is not
// there has none.
func readLines(path string, fn func([]byte)) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		fn(sc.Bytes())
	}
	return sc.Err()
}

// writeFile writes data to path by way of a file beside it and a rename.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
