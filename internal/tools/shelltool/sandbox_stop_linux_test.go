package shelltool

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/sandbox"
)

// underBubblewrap are the ways a command on this machine runs under
// bubblewrap, each as a change to a manager's options: in the sandbox,
// behind the relay to the proxy, the filter for Unix sockets or both
// (gnosh, the test binary here, is then the sandbox's first process); and
// outside it with processes of its own, as the app's scrub isolates one.
// "plain" is a command that runs under neither, to compare. Skips where
// bubblewrap cannot run.
func underBubblewrap(t *testing.T) map[string]func(*Options) {
	t.Helper()
	st := sandbox.Check()
	if !st.OK {
		t.Skip(st.Why)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	sandboxed := func(relay, filter string) func(*Options) {
		return func(o *Options) {
			// (A short name: a Unix socket's path has room for 107 bytes.)
			temp, err := os.MkdirTemp("", "gnosh-stop-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(temp) })
			policy := sandbox.Policy{Temp: temp, Relay: relay, Filter: filter}
			if relay != "" {
				proxy, err := net.Listen("unix", filepath.Join(temp, "proxy"))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { proxy.Close() })
				policy.Proxy = proxy.Addr().String()
			}
			o.Sandbox = &Sandbox{Wrap: func(_, dir string, roots, argv []string, expose []sandbox.Exposed) ([]string, []string, error) {
				p := policy
				p.Write, p.Expose = roots, expose
				out, err := sandbox.Wrap(p, dir, argv)
				if err == nil && !sandbox.TakesStop(out) {
					t.Errorf("no gnosh is the sandbox's first process: %q", out)
				}
				return out, sandbox.Env(p), err
			}}
		}
	}
	return map[string]func(*Options){
		"relay and filter": sandboxed(exe, exe),
		"relay":            sandboxed(exe, ""),
		"filter":           sandboxed("", exe),
		"isolated": func(o *Options) {
			o.Isolate = func(argv []string) []string {
				return append([]string{st.Tool, "--dev-bind", "/", "/", "--unshare-pid", "--proc", "/proc", "--"}, argv...)
			}
		},
		"plain": func(*Options) {},
	}
}

// cleanScript is a program that takes a while to clean up when it is told
// to stop, without starting another to pass the time: one started then is
// told to stop as well (outwait).
const cleanScript = `mkfifo never; exec 3<>never
trap 'read -t 0.4 <&3; echo cleaned up; exit 3' TERM
echo ready
sleep 300 & wait`

// A command stopped under bubblewrap has the time to clean up that one
// outside it has, whether the shell cleans up or a program it started,
// which goes on when the shell has gone; what it says then is in the
// result; and nothing that was to come after it runs.
func TestStoppedInTheSandboxACommandCleansUp(t *testing.T) {
	t.Parallel()
	for how, wrap := range underBubblewrap(t) {
		for who, command := range map[string]string{
			"the shell":           cleanScript,
			"a program":           "bash clean.sh; echo came after",
			"one behind the call": "bash clean.sh & wait; echo came after",
			"one that tells its own group": `mkfifo never; exec 3<>never
trap 'trap "" TERM; kill 0; read -t 0.4 <&3; echo cleaned up; exit 3' TERM
echo ready
sleep 300 & wait`,
		} {
			t.Run(how+"/"+who, func(t *testing.T) {
				t.Parallel()
				o := Options{TermGrace: 10 * time.Second}
				wrap(&o)
				m := newManager(t, o)
				env := newEnv(t)
				if err := os.WriteFile(filepath.Join(env.Cwd, "clean.sh"), []byte(cleanScript), 0o600); err != nil {
					t.Fatal(err)
				}
				live := newCollector()
				env.Progress = live.take
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				done := begin(t, ctx, m, BashName, env, args{argCommand: command, argTimeout: 60_000})
				live.waitFor(t, "ready\n")
				start := time.Now()
				cancel()
				res := <-done
				took := time.Since(start)
				headline, body, notes := parts(res)
				if !strings.HasPrefix(headline, "interrupted after ") || body != "ready\ncleaned up" {
					t.Errorf("stopped in %v: %q, output %q", took, headline, body)
				}
				if took < 300*time.Millisecond || took > 8*time.Second {
					t.Errorf("it took %v to stop: not the time it cleaned up", took)
				}
				// How the shell ended comes back through the sandbox: with
				// a code of its own, or by the stop's signal, of which
				// nothing is said. (An isolated one's is bubblewrap's.)
				code, note := 128+15, "[]"
				if (who == "the shell" || who == "one that tells its own group") && how != "isolated" {
					code, note = 3, "[exit code 3]"
				}
				if got := exitCode(t, res); got != code || fmt.Sprint(notes) != note || (res.Meta[metaSignal] == "SIGTERM") != (code != 3) {
					t.Errorf("exit code %d, notes %q, signal %v; want %d and %s", got, notes, res.Meta[metaSignal], code, note)
				}
			})
		}
	}
}

// A command that will not end when it is told to is killed under
// bubblewrap once the grace is over, with all it started, a process that
// left its session among them.
func TestStoppedInTheSandboxACommandHasNoLonger(t *testing.T) {
	t.Parallel()
	for how, wrap := range underBubblewrap(t) {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			o := Options{TermGrace: 600 * time.Millisecond}
			wrap(&o)
			m := newManager(t, o)
			env := newEnv(t)
			live := newCollector()
			env.Progress = live.take
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			command := `trap '' TERM; sleep 301 & sleep 301 & echo ready; wait`
			if o.Sandbox != nil {
				// (A plain command's is left alone, and an isolated one's
				// ends with the rest, once the grace is over.)
				command = "setsid sleep 301 & " + command
			}
			done := begin(t, ctx, m, BashName, env, args{argCommand: command, argTimeout: 60_000})
			live.waitFor(t, "ready\n")
			start := time.Now()
			cancel()
			res := <-done
			if took := time.Since(start); took < 500*time.Millisecond || took > 5*time.Second {
				t.Errorf("stopped in %v, with a grace of %v", took, o.TermGrace)
			}
			if headline, body, notes := parts(res); !strings.HasPrefix(headline, "interrupted after ") || body != "ready" || len(notes) != 0 {
				t.Errorf("%q, output %q, notes %q", headline, body, notes)
			}
			// (That nothing is left is TestMain's to see.)
		})
	}
}

// A stop that the sandbox's first process passes on late, as on a busy
// machine, is not sent by gnosh ahead of it to what was started meanwhile:
// the shell, which knows nothing of the stop yet, would see its program
// end, and go on to what comes next.
func TestStoppedInTheSandboxNothingGoesOn(t *testing.T) {
	t.Parallel()
	for how, wrap := range underBubblewrap(t) {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			o := Options{TermGrace: 10 * time.Second}
			wrap(&o)
			m := newManager(t, o)
			send := m.signal
			m.signal = func(pid int, sig syscall.Signal) error {
				if sig == sandbox.StopSignal {
					time.AfterFunc(200*time.Millisecond, func() { send(pid, sig) })
					return nil
				}
				return send(pid, sig)
			}
			env := newEnv(t)
			live := newCollector()
			env.Progress = live.take
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := begin(t, ctx, m, BashName, env, args{argCommand: "echo ready; while :; do /bin/sleep 0.005 || echo went on; done", argTimeout: 60_000})
			live.waitFor(t, "ready\n")
			time.Sleep(50 * time.Millisecond)
			cancel()
			if headline, body, _ := parts(<-done); !strings.HasPrefix(headline, "interrupted after ") || body != "ready" {
				t.Errorf("%q, output %q", headline, body)
			}
		})
	}
}

// What only the signals beside the first SIGTERM can end is ended by them
// under bubblewrap too, long before the grace is over: a program a cleanup
// starts, which was not there at the stop, and one that was stopped, alone
// or with bubblewrap and all it runs.
func TestStoppedInTheSandboxNothingWaits(t *testing.T) {
	t.Parallel()
	for how, wrap := range underBubblewrap(t) {
		for what, command := range map[string]string{
			"a program the cleanup starts": `trap 'sleep 300; echo cleaned up; exit 3' TERM; echo ready; sleep 300 & wait`,
			"a stopped program":            `sleep 300 & kill -STOP $!; echo ready; wait`,
			"all of it stopped":            `echo ready; sleep 300`,
		} {
			t.Run(how+"/"+what, func(t *testing.T) {
				t.Parallel()
				o := Options{TermGrace: 10 * time.Second}
				wrap(&o)
				m := newManager(t, o)
				env := newEnv(t)
				id, _ := startBackground(t, m, env, command)
				task := m.Tasks()[0]
				eventually(t, "the command to be ready", func() bool {
					out, _ := os.ReadFile(task.OutputFile)
					return string(out) == "ready\n"
				})
				if what == "all of it stopped" {
					procs, err := sessionProcs(task.PID)
					if err != nil || len(procs) == 0 {
						t.Fatal(procs, err)
					}
					for _, p := range procs {
						syscall.Kill(p.pid, syscall.SIGSTOP)
					}
				}
				start := time.Now()
				if _, err := m.Stop(t.Context(), id); err != nil {
					t.Fatal(err)
				}
				if took := time.Since(start); took > 5*time.Second {
					t.Errorf("it took %v to stop: something sat out the grace", took)
				}
			})
		}
	}
}

// TestStoppedInTheSandboxAtAnyMoment is TestStopComesAtAnyMoment under
// bubblewrap, where there is more to start before the shell: bubblewrap
// itself, the relay, the filter. A stop that comes before one of them can
// take it must not sit out the grace, nor leave bubblewrap's one half
// waiting for the other.
func TestStoppedInTheSandboxAtAnyMoment(t *testing.T) {
	t.Parallel()
	for how, wrap := range underBubblewrap(t) {
		if how == "plain" {
			continue
		}
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			o := Options{TermGrace: 5 * time.Second}
			wrap(&o)
			m := newManager(t, o)
			env := newEnv(t)
			for i := range 200 {
				// Most of them in the first 3 ms, where bubblewrap sets out;
				// the rest as gnosh and the shell start, up to 40 ms.
				after := time.Duration(i) * 20 * time.Microsecond
				if i >= 150 {
					after = time.Duration(i-147) * time.Millisecond * 3 / 4
				}
				id, _ := startBackground(t, m, env, "sleep 300")
				time.Sleep(after)
				start := time.Now()
				if _, err := m.Stop(t.Context(), id); err != nil {
					t.Fatal(err)
				}
				if took := time.Since(start); took > 3*time.Second {
					t.Fatalf("stop %d, after %v, took %v: something sat out the grace", i, after, took)
				}
			}
		})
	}
}

// What an isolated command leaves running is there after it, to be stopped
// when the session ends, as after any command outside the sandbox; and the
// model is not told to stop it with a kill, which no later command, with
// processes of its own, could.
func TestLeftRunningByAnIsolatedCommand(t *testing.T) {
	t.Parallel()
	o := Options{}
	underBubblewrap(t)["isolated"](&o)
	m := newManager(t, o)
	res := run(t, t.Context(), m, BashName, newEnv(t), args{argCommand: "sleep 300 > /dev/null 2>&1 & echo done"})
	if !hasNote(res, "left a process running") || !hasNote(res, "no later command can stop it") || hasNote(res, "kill -- ") {
		t.Errorf("the notes: %q", core.TextOf(res.Content))
	}
	left, _ := res.Meta[metaLeftRunning].([]int)
	if len(left) != 1 || !alive(left[0]) && syscall.Kill(-left[0], 0) != nil {
		t.Errorf("left running: %v", res.Meta[metaLeftRunning])
	}
}
