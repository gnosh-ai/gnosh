package shelltool

import (
	"testing"
	"time"
)

// From the moment a background command has ended until Options.OnEnd has
// been told of it, the manager says the news is still to come: the task is
// not Announced, or Telling is true. A session that closes when nothing
// runs in the background, to start again, waits for that too: one that
// closed in between lost the end of the command (the first run of app's
// TestOwnRestartWaitsForWorkInTheBackground on a busy machine, 7 December
// 2026: gnosh started again before the model had been told).
func TestTheNewsOfAnEndIsToldOfUntilItIsOut(t *testing.T) {
	t.Parallel()
	told := make(chan Ended, 1)
	release := make(chan struct{})
	m := newManager(t, Options{OnEnd: func(e Ended) {
		told <- e
		<-release
	}})
	env := newEnv(t)
	id, _ := startBackground(t, m, env, `echo done`)
	task := func() Task {
		t.Helper()
		for _, tk := range m.Tasks() {
			if tk.ID == id {
				return tk
			}
		}
		t.Fatalf("the manager lists no task %s", id)
		return Task{}
	}
	// While it runs it is neither announced nor being told of.
	if tk := task(); tk.Running && (tk.Announced || m.Telling()) {
		t.Errorf("a running command: announced %v, telling %v", tk.Announced, m.Telling())
	}
	// From its end on, at every look, the news is still to come or on its
	// way, until OnEnd has it.
	deadline := time.Now().Add(20 * time.Second)
	for {
		tk := task()
		if !tk.Running && tk.Announced && !m.Telling() {
			t.Fatalf("the command has ended, and nothing says its end is still to be told, before OnEnd was done")
		}
		select {
		case e := <-told:
			if e.ID != id {
				t.Fatalf("OnEnd was told of %s, want %s", e.ID, id)
			}
			// OnEnd is being told now, and has not returned.
			if tk := task(); tk.Running || !tk.Announced || !m.Telling() {
				t.Errorf("while OnEnd is told: running %v, announced %v, telling %v; want false, true, true", tk.Running, tk.Announced, m.Telling())
			}
			close(release)
			for m.Telling() {
				if time.Now().After(deadline) {
					t.Fatal("the manager still says it is telling, after OnEnd returned")
				}
				time.Sleep(time.Millisecond)
			}
			if tk := task(); tk.Running || !tk.Announced {
				t.Errorf("after OnEnd: running %v, announced %v", tk.Running, tk.Announced)
			}
			return
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("OnEnd was never told that the command ended")
		}
		time.Sleep(200 * time.Microsecond)
	}
}
