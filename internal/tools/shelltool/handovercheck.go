package shelltool

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// This file is the handover's check: gnosh --handover-check=<form>. A gnosh
// that is about to start again asks the program file it would start from,
// before it lets a restart happen with a command running in the
// background, and goes by the answer: exit status 0 and "ok", or a reason
// on standard error. Without the check a restart waits for the command, as
// it did before there was a handover.
//
// The program does not answer from what it believes: it does a handover,
// here, on this system. It starts a command in the background, lets go of
// it, becomes itself again by the same exec a restart is, takes the
// command over, and looks whether everything the command printed, before
// and after, is there, and its exit status. So a system on which the
// handover does not work says so before a command anyone cares about is
// trusted to it; and a program too old to know the flag refuses it as it
// refuses any flag it does not know.

const (
	// HandoverCheckFlag is the flag, which takes the form of the handover
	// the asking gnosh writes: --handover-check=1. It is the program's
	// first and only argument.
	HandoverCheckFlag = "--handover-check"
	// checkEnv names the handover's file to the program as it starts
	// again, in the middle of the check.
	checkEnv = "GNOSH_HANDOVER_CHECK"
	// checkDirPrefix starts the name of the check's own folder.
	checkDirPrefix = "gnosh-handover-check-"
	// The command the check hands over, and what it must have printed and
	// exited with.
	checkCommand = "printf one; sleep 0.3; printf two; exit 7"
	checkOutput  = "onetwo"
	checkCode    = 7
)

// IsHandoverCheck reports whether the program's arguments ask for the
// check.
func IsHandoverCheck(args []string) bool {
	return len(args) == 1 && strings.HasPrefix(args[0], HandoverCheckFlag+"=")
}

// HandoverCheckMain is gnosh --handover-check=<form>: args are the
// program's arguments, as IsHandoverCheck took them. It returns the
// program's exit status: 0 when a handover of that form to this gnosh
// works here, 2 when this gnosh does not take that form over, or has no
// handover on this system, and 1 when the handover was tried and failed.
func HandoverCheckMain(args []string) int {
	form := strings.TrimPrefix(args[0], HandoverCheckFlag+"=")
	return handoverCheck(form, append([]string{os.Args[0]}, args...), os.Stdout, os.Stderr)
}

// handoverCheck is the check. again is the command line that brings the
// program back here once it has become itself again.
func handoverCheck(form string, again []string, stdout, stderr io.Writer) int {
	if v, err := strconv.Atoi(form); err != nil || v != HandoffVersion {
		fmt.Fprintf(stderr, "this gnosh takes over a handover of form %d, not of form %q\n", HandoffVersion, form)
		return 2
	}
	if !canHandOver {
		fmt.Fprintln(stderr, "this gnosh has no handover on this system")
		return 2
	}
	if path := os.Getenv(checkEnv); path != "" {
		_ = os.Unsetenv(checkEnv)
		return checkTake(path, stdout, stderr)
	}
	return checkHand(again, stderr)
}

// checkHand is the first half: a command is started, let go of, and the
// program becomes itself again.
func checkHand(again []string, stderr io.Writer) int {
	dir, err := os.MkdirTemp("", checkDirPrefix)
	if err != nil {
		fmt.Fprintf(stderr, "the check could not make its folder: %v\n", err)
		return 1
	}
	m := New(Options{SpoolDir: dir})
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, format+"\n", a...)
		_ = m.Close()
		os.RemoveAll(dir)
		return 1
	}
	input, _ := json.Marshal(map[string]any{argCommand: checkCommand, argBackground: true})
	env := &core.ToolEnv{Cwd: dir, Roots: []string{dir}, SessionID: "handover-check", Store: &sync.Map{}}
	res, err := m.PersonsBash().Run(context.Background(), core.ToolCall{ID: "handover-check", Name: BashName, Input: input}, env)
	if err != nil {
		return fail("the check's command could not be started: %v", err)
	}
	if res.IsError {
		return fail("the check's command could not be started: %s", core.TextOf(res.Content))
	}
	// The first of its output is in: the rest crosses the handover.
	deadline := time.Now().Add(10 * time.Second)
	for {
		tasks := m.Tasks()
		if len(tasks) != 1 {
			return fail("the check's command is not among the background commands")
		}
		if tasks[0].OutputBytes >= int64(len("one")) {
			break
		}
		if !tasks[0].Running || time.Now().After(deadline) {
			return fail("the check's command printed nothing")
		}
		time.Sleep(2 * time.Millisecond)
	}
	h, err := m.HandOver(dir)
	if err != nil {
		return fail("the command could not be let go of: %v", err)
	}
	if len(h.Lost) > 0 {
		return fail("the command could not be let go of: %s", strings.Join(h.Lost, "; "))
	}
	path, err := h.Commit()
	if err != nil {
		return fail("the handover could not be written: %v", err)
	}
	self, err := os.Executable()
	if err != nil {
		return fail("the program's own file is not known: %v", err)
	}
	err = execSelf(self, again, append(os.Environ(), checkEnv+"="+path))
	return fail("the program could not start again in its own place: %v", err)
}

// checkTake is the second half, in the program become itself again: the
// command is taken over, and must end as it would have.
func checkTake(path string, stdout, stderr io.Writer) int {
	h, err := ReadHandoff(path)
	if err != nil {
		fmt.Fprintf(stderr, "the handover could not be read: %v\n", err)
		return 1
	}
	// The check's own folder, by the name the first half gave it: nothing
	// else is ever removed.
	dir := filepath.Clean(h.Tag)
	if !filepath.IsAbs(dir) || !strings.HasPrefix(filepath.Base(dir), checkDirPrefix) || filepath.Dir(h.Dir) != dir {
		dir = ""
	}
	ended := make(chan Ended, 4)
	m := New(Options{SpoolDir: dir, OnEnd: func(e Ended) { ended <- e }})
	lost := m.Adopt(h)
	code := 1
	switch {
	case len(lost) > 0:
		fmt.Fprintf(stderr, "the command was not taken over: %s\n", strings.Join(lost, "; "))
	default:
		wait := time.NewTimer(20 * time.Second)
		defer wait.Stop()
		select {
		case e := <-ended:
			out, readErr := os.ReadFile(e.OutputFile)
			switch {
			case readErr != nil:
				fmt.Fprintf(stderr, "the output of the command taken over could not be read: %v\n", readErr)
			case e.Reason != ReasonExited || e.ExitCode != checkCode || string(out) != checkOutput:
				fmt.Fprintf(stderr, "the command taken over ended as %q with exit code %d and the output %q; it should have ended as %q with exit code %d and the output %q\n",
					e.Reason, e.ExitCode, out, ReasonExited, checkCode, checkOutput)
			default:
				code = 0
			}
		case <-wait.C:
			fmt.Fprintln(stderr, "the command taken over was not seen to end")
		}
	}
	_ = m.Close()
	if dir != "" {
		os.RemoveAll(dir)
	}
	if code == 0 {
		fmt.Fprintln(stdout, "ok", HandoffVersion)
	}
	return code
}
