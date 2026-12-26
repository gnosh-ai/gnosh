// Command gnosh is an AI coding harness for the terminal: it takes a
// prompt, talks to a model, runs the tools the model asks for under the
// person's own rules, and keeps the session on disk.
//
// This file is the process's entry point and nothing more. The program
// itself is internal/app, which is handed everything it may touch (the
// arguments, the three streams, the environment, the signals) so that a
// test can hand it something else. How the program is put together is told
// in that package's doc.go.
package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"syscall"

	"golang.org/x/term"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/buildinfo"
	"github.com/gnosh-ai/gnosh/internal/cli"
	"github.com/gnosh-ai/gnosh/internal/drive"
	"github.com/gnosh-ai/gnosh/internal/gnovm"
	"github.com/gnosh-ai/gnosh/internal/pushlook"
	"github.com/gnosh-ai/gnosh/internal/relay"
	"github.com/gnosh-ai/gnosh/internal/sandbox"
	"github.com/gnosh-ai/gnosh/internal/tools/shelltool"
	"github.com/gnosh-ai/gnosh/internal/ui"
	"github.com/gnosh-ai/gnosh/internal/update"
)

func main() {
	// The GnoVM worker is this same program, started by gnosh itself with
	// one word. It is dispatched here, before the command line is read,
	// before any config or environment is looked at, and before a signal
	// is caught: the worker speaks a protocol on two pipes and must not be
	// touched by anything a user's settings could change.
	if len(os.Args) > 1 && os.Args[1] == "gnovm-worker" {
		os.Exit(gnovm.WorkerMain())
	}
	if len(os.Args) > 1 && os.Args[1] == sandbox.RelayWord {
		// The same program again, inside the sandbox, as the way out to
		// the sandbox's proxy (internal/sandbox): nothing else is read.
		os.Exit(sandbox.RelayMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == sandbox.FilterWord {
		// The same program again, inside the sandbox, putting on the
		// filter that refuses the command new Unix sockets and becoming
		// the command (internal/sandbox): nothing else is read.
		os.Exit(sandbox.FilterMain(os.Args[2:]))
	}
	if shelltool.IsHandoverCheck(os.Args[1:]) {
		// The same program again, asked by a gnosh about to start again
		// from this file whether its background commands would run on:
		// it tries, and says (internal/tools/shelltool). Nothing else is
		// read.
		os.Exit(shelltool.HandoverCheckMain(os.Args[1:]))
	}
	if ui.IsSidePane(os.Args[1:]) {
		// The same program again, in a pane of tmux's beside a gnosh's, as
		// that gnosh's side panel (internal/ui, sidepane.go): nothing else
		// is read.
		os.Exit(ui.SidePaneMain(os.Args[1:]))
	}
	if ui.IsThought(os.Args[1:]) {
		// The same program again, in a popup of tmux's that a click on a
		// thought's line opened (internal/ui, thought.go): nothing else is
		// read.
		os.Exit(ui.ThoughtMain(os.Args[1:]))
	}
	if len(os.Args) > 1 && os.Args[1] == drive.LinkWord {
		// The same program again, as the far end of a link gnosh ssh on
		// the person's own machine logged in for (internal/drive): nothing
		// else is read.
		os.Exit(drive.LinkMain(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == pushlook.Word {
		// The same program again, started by a git hook of a session's, to
		// look at what a push sends (internal/pushlook): nothing else is read.
		os.Exit(pushlook.Main(os.Args[2:], os.Stdin, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "ssh" && !sshHelp(os.Args[2:]) {
		// gnosh ssh: every word after ssh is ssh's, so nothing else is
		// read first (internal/relay).
		os.Exit(relay.Main(os.Args[2:]))
	}

	inheritedCloseOnExec()

	// SIGINT and SIGTERM stop a run in order (the turn, its commands, the
	// SessionEnd hooks, the session's file); a second one ends the process
	// at once. SIGHUP, which is what a dropped ssh connection sends, is
	// handled as SIGTERM is: without that, the commands a session started
	// in the background would be left running with nobody to stop them.
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

	cwd, _ := os.Getwd() // empty when it is not known; the program says so
	info, _ := debug.ReadBuildInfo()
	self := selfPath()
	// The program reads /restart's mark from Environ; nothing it starts
	// from the process's own environment (git, the editor, a worker) may
	// see it.
	environ := os.Environ()
	_ = os.Unsetenv(app.RestartedEnv)
	_ = os.Unsetenv(app.TrustedEnv)
	_ = os.Unsetenv(app.MovedEnv)
	_ = os.Unsetenv(app.TreeMoveEnv)
	_ = os.Unsetenv(app.AsksEnv)
	_ = os.Unsetenv(app.HandoffEnv)
	_ = os.Unsetenv(app.ScreenEnv)
	os.Exit(app.Main(context.Background(), app.Options{
		Args:             os.Args[1:],
		Stdin:            os.Stdin,
		Stdout:           os.Stdout,
		Stderr:           os.Stderr,
		StdinIsTerminal:  term.IsTerminal(int(os.Stdin.Fd())),
		StdoutIsTerminal: term.IsTerminal(int(os.Stdout.Fd())),
		Environ:          environ,
		Cwd:              cwd,
		Features:         features(),
		// The full interface, where there is a terminal it can draw on.
		// Where there is none (standard input or output is not a terminal,
		// or TERM says the terminal is dumb) this is nil, and an
		// interactive session is the plain one that reads lines.
		Interactive:  ui.New(ui.Options{In: os.Stdin, Out: os.Stdout, Getenv: os.Getenv}),
		AgentView:    ui.NewAgentView(ui.Options{In: os.Stdin, Out: os.Stdout, Getenv: os.Getenv}),
		OpenTerminal: func() (io.ReadCloser, error) { return os.Open("/dev/tty") },
		Signals:      signals,
		Exit:         os.Exit,
		Build:        cli.BuildFromInfo(info).WithLinkedTime(buildinfo.BuildTime).WithRelease(buildinfo.ReleaseVersion()),
		BuildID:      buildinfo.BuildID,
		Executable:   self,
		Releases:     update.Home,
		Relaunch: func(args, env []string) error {
			return syscall.Exec(self, append([]string{os.Args[0]}, args...), env)
		},
		Detach: func(args, env []string, log string) (int, error) {
			return detach(self, args, env, log)
		},
	}))
}

// selfPath is the program file gnosh runs from, as it was started: the
// name it was run by, looked up on the PATH as the shell looked it up, so
// that a gnosh installed in its place, by rename or behind a link, is the
// one /restart starts, when that is the file this process runs. Otherwise
// it is the file the system says this process runs: a launcher that ran
// /opt/x/gnosh as "gnosh" had /restart start whichever gnosh came first on
// the PATH (the cd review of 2026-11-19).
func selfPath() string {
	exe, _ := os.Executable()
	if p, err := exec.LookPath(os.Args[0]); err == nil {
		if abs, err := filepath.Abs(p); err == nil && sameFile(abs, exe) {
			return abs
		}
	}
	return exe
}

// sameFile reports whether a and b are paths of one file.
func sameFile(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	return aerr == nil && berr == nil && os.SameFile(ai, bi)
}

// sshHelp reports whether the words after gnosh ssh ask for gnosh's help
// for it: -h or --help alone, which ssh has no use for.
func sshHelp(args []string) bool {
	return len(args) == 1 && (args[0] == "-h" || args[0] == "--help")
}
