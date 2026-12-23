package sandbox

import (
	"fmt"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
)

// StopSignal stops a sandboxed command from outside: sent to the sandbox's
// first process, where that is gnosh (TakesStop), it does what SIGTERM to
// its process group does for a command outside the sandbox (runChild). It
// is not SIGTERM: that ends bubblewrap, and with it at once everything
// inside, and the first process lets it be, as a command may send it one.
// LXC tells a container's first process to shut it down with this one.
//
// The first process leaves bubblewrap's process group for one of its own
// once it has told everything inside: whoever sent the signal can see that
// from outside, and sends nothing inside before. A program that got its
// SIGTERM ahead of the shell that runs it would end, and the shell, with no
// stop heard of, go on to its next step.
const StopSignal = syscall.SIGPWR

// isInit reports whether this process is the first of its pid namespace,
// as bubblewrap's --as-pid-1 starts the relay or the filter (bwrapArgs).
func isInit() bool { return os.Getpid() == 1 }

// runChild runs the program at path as this process's child and returns
// its status as a shell gives it (128 and the signal's number for one a
// signal ended). Meanwhile it takes what is sent to end it (SIGTERM,
// SIGINT, SIGHUP, SIGQUIT) and lets it be: the program is told by
// StopSignal, and the relay's connections go on serving it while it ends
// as it likes. As the pid namespace's first process it is the namespace's
// init, as bubblewrap's own is where bubblewrap has one: what is left to
// it is reaped, and when the program ends it ends, which ends whatever is
// left (DECISIONS 372).
//
// The program has a process group of its own, as a shell outside the
// sandbox does: in bubblewrap's, a signal it sent its own group (kill 0)
// would end bubblewrap, and everything inside with it.
//
// Told to stop (StopSignal), it sends every process inside SIGTERM, and
// SIGCONT, as a stopped one cannot act on the first; and it ends once all
// of them have, not with the program: the shell is often gone at once,
// while what it started still cleans up. How long that may take is for
// the gnosh outside, which kills the sandbox when it has waited enough
// (DECISIONS 491).
func runChild(path string, argv []string) int {
	// (One the process was started ignoring stays ignored, as the program
	// is given it: taken here, it would come back to the program as the
	// default, and end a command run under nohup at SIGHUP. The review of
	// 2026-11-20.)
	var take []os.Signal
	for _, s := range []os.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP, syscall.SIGQUIT} {
		if !signal.Ignored(s) {
			take = append(take, s)
		}
	}
	signal.Notify(make(chan os.Signal, 1), take...)
	stop := make(chan os.Signal, 1)
	if isInit() {
		// (Only then is everything it can signal what is in the sandbox.)
		signal.Notify(stop, StopSignal)
	}
	p, err := os.StartProcess(path, argv, &os.ProcAttr{
		Env:   os.Environ(),
		Files: []*os.File{os.Stdin, os.Stdout, os.Stderr},
		Sys:   &syscall.SysProcAttr{Setpgid: true},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "gnosh: %s: %v\n", argv[0], err)
		return 126
	}
	var stopping atomic.Bool
	go func() {
		// (A stop that came while the program was started waited in stop,
		// and reaches it.)
		for range stop {
			stopping.Store(true)
			_ = syscall.Kill(-1, syscall.SIGTERM)
			_ = syscall.Kill(-1, syscall.SIGCONT)
			_ = syscall.Setpgid(0, 0) // done, to be seen from outside (StopSignal)
		}
	}()
	status, ended := 0, false
	for {
		var ws syscall.WaitStatus
		pid, err := syscall.Wait4(-1, &ws, 0, nil)
		switch {
		case err == syscall.EINTR:
			continue
		case err == syscall.ECHILD && ended:
			return status
		case err != nil:
			fmt.Fprintf(os.Stderr, "gnosh: waiting for %s: %v\n", argv[0], err)
			return 127
		case pid != p.Pid || ended:
			// (A process left to the namespace's init, reaped.)
			continue
		case ws.Signaled():
			status = 128 + int(ws.Signal())
		default:
			status = ws.ExitStatus()
		}
		if !stopping.Load() {
			return status
		}
		ended = true
	}
}
