package relay

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

// The person's question on a Mac, for real: a dialog comes up, and with no
// answer in its time the answer is no. It runs only with
// GNOSH_DRIVE_DESKTOP=1: it shows a dialog for a few seconds.
func TestConfirmOnAMac(t *testing.T) {
	if os.Getenv("GNOSH_DRIVE_DESKTOP") == "" {
		t.Skip("shows a dialog on this Mac's screen: GNOSH_DRIVE_DESKTOP=1 runs it")
	}
	ask := confirmer("darwin", exec.LookPath, 3*time.Second)
	if ask == nil {
		t.Skip("no osascript here")
	}
	began := time.Now()
	if ask(context.Background(), "gnosh's tests: this goes away by itself in 3 seconds. Leave it.") {
		t.Error("a question nobody answered came back yes")
	}
	if took := time.Since(began); took < 2*time.Second || took > 20*time.Second {
		t.Errorf("the dialog took %s to give up, want about 3 s: it may not have come up", took)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(time.Second); cancel() }()
	began = time.Now()
	if ask(ctx, "gnosh's tests: this goes away by itself in a second. Leave it.") || time.Since(began) > 10*time.Second {
		t.Error("a question did not end with its ssh")
	}
}
