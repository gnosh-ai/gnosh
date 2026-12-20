package app

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
)

// /restart hands what the front end knew of the screen to the gnosh it
// starts (DECISIONS 468): in a file of its own that ScreenEnv names,
// which that gnosh reads and removes as it starts, and gives its first
// front end. A gnosh that /restart did not start takes nothing from it,
// and nothing it runs sees the variable.
func TestRestartHandsTheScreenOn(t *testing.T) {
	screen := []byte(`{"Cols":80,"Rows":24,"Row":20,"Lines":["a","b"]}`)
	p := newProgram(Options{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}})
	p.keepScreen(screen)
	var env []string
	p.o.Relaunch = func(args, e []string) error {
		env = e
		return os.ErrPermission
	}
	p.relaunch([]string{"--resume=x"})
	file := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, ScreenEnv+"="); ok {
			file = v
		}
	}
	if file == "" {
		t.Fatalf("the gnosh that starts again is not told where the screen is: %q", env)
	}
	if _, err := os.Stat(file); err == nil {
		t.Errorf("the screen's file outlived a restart that did not happen")
	}

	// The gnosh that starts.
	file = p.screenFile()
	defer os.Remove(file)
	next := newProgram(Options{
		Stdout:  &bytes.Buffer{},
		Stderr:  &bytes.Buffer{},
		Environ: []string{"HOME=/nowhere", RestartedEnv + "=1", ScreenEnv + "=" + file},
	})
	if !bytes.Equal(next.screenFrom, screen) {
		t.Errorf("the gnosh that started again took %q, want %q", next.screenFrom, screen)
	}
	if _, err := os.Stat(file); err == nil {
		t.Errorf("the screen's file is still there once it is taken")
	}
	if slices.ContainsFunc(next.o.Environ, func(kv string) bool { return strings.HasPrefix(kv, ScreenEnv+"=") }) {
		t.Errorf("the variable is left for what gnosh runs: %q", next.o.Environ)
	}

	// One that /restart did not start.
	file = p.screenFile()
	defer os.Remove(file)
	other := newProgram(Options{
		Stdout:  &bytes.Buffer{},
		Stderr:  &bytes.Buffer{},
		Environ: []string{"HOME=/nowhere", ScreenEnv + "=" + file},
	})
	if other.screenFrom != nil {
		t.Errorf("a gnosh /restart did not start took the screen")
	}
	if _, err := os.Stat(file); err == nil {
		t.Errorf("the screen's file is left behind")
	}

	// Nothing kept, nothing handed.
	p.keepScreen(nil)
	if f := p.screenFile(); f != "" {
		os.Remove(f)
		t.Errorf("a screen file was written with nothing kept")
	}
}
