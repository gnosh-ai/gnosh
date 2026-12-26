package relay

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/drive"
)

// TestMain runs the test program as drive-link when it is started so: the
// login a test's stand-in for ssh makes runs it, as the far side's gnosh.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == drive.LinkWord {
		os.Exit(drive.LinkMain(os.Args[2:]))
	}
	os.Exit(m.Run())
}

// windowsFake is a Terminal that opens nothing and says what it was asked.
type windowsFake struct {
	mu    sync.Mutex
	asked []string
}

func (f *windowsFake) note(what string, a drive.TerminalArgs) (drive.Window, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, what+":"+a.Command+a.Window)
	return drive.Window{Window: "ttys042", Command: a.Command, Text: "ran " + a.Command}, nil
}

func (f *windowsFake) Run(_ context.Context, a drive.TerminalArgs) (drive.Window, error) {
	return f.note("run", a)
}

func (f *windowsFake) Read(_ context.Context, a drive.TerminalArgs) (drive.Window, error) {
	return f.note("read", a)
}

func (f *windowsFake) Type(_ context.Context, a drive.TerminalArgs) (drive.Window, error) {
	return f.note("type", a)
}

func (f *windowsFake) Key(_ context.Context, a drive.TerminalArgs) (drive.Window, error) {
	return f.note("key", a)
}

func (f *windowsFake) Close(_ context.Context, a drive.TerminalArgs) (drive.Window, error) {
	return f.note("close", a)
}

func (f *windowsFake) List(context.Context) ([]drive.Window, error) { return nil, nil }

// A far side that asks to drive this machine, as gnosh there does at the
// first Browser or Terminal call, is let in where the person's settings list
// it: a login of the relay's own runs the far side's gnosh as drive-link
// (the one the installers put in the home folder: this test's program
// stands in), the process that asked reaches this machine through it with
// the request's name, and what this machine does comes back. The person is
// told as it opens and as it ends. A far machine the settings do not list
// is told of once, and no login is made for it.
func TestRelayLetsTheFarSideDrive(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, allowed := range []bool{true, false} {
		t.Run(map[bool]string{true: "listed", false: "not listed"}[allowed], func(t *testing.T) {
			// (A short home: a socket's path under it has little room.)
			home, err := os.MkdirTemp("/tmp", "gd")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(home) })
			if err := os.MkdirAll(home+"/.local/bin", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(self, home+"/.local/bin/gnosh"); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			name, _ := drive.NewName()
			pid := os.Getpid()
			// As the person's session it asks for a link, for this process,
			// and waits for a line; as the login, it runs the command it was
			// given, in the far side's home.
			ssh := script(t, `case "$*" in
*ClearAllForwardings=yes*)
	printf '%s\n' "$@" > `+dir+`/args
	for last; do :; done
	HOME=`+home+` exec sh -c "$last" ;;
esac
printf '\033]46674;drive;`+name+`;`+strconv.Itoa(pid)+`\033\\'
IFS= read -r line
echo "got: $line"
`)
			scr := newScreen(t, 30, 100)
			var mu sync.Mutex
			var said []string
			fake := &windowsFake{}
			macs := 0
			done := make(chan int, 1)
			go func() {
				done <- Run(Options{SSH: ssh, Args: []string{"-t", "box", "tmux", "attach"}, In: scr.slave, Out: scr.slave, Err: scr.slave,
					DriveAccess: func(host string) DriveAccess {
						if host != "box" {
							t.Errorf("asked about %q", host)
						}
						if !allowed {
							return DriveAccess{Why: "box is not in driveFrom"}
						}
						return DriveAccess{Allowed: true, StateDir: t.TempDir(), Home: home}
					},
					NewMac: func(host string, a DriveAccess) *drive.Mac {
						macs++
						return &drive.Mac{Terminal: fake}
					},
					Confirm: func(_ context.Context, text string) bool {
						mu.Lock()
						said = append(said, "asked: "+text)
						mu.Unlock()
						return true
					},
					Notify: func(text string) {
						mu.Lock()
						said = append(said, text)
						mu.Unlock()
					}})
			}()
			notices := func() string {
				mu.Lock()
				defer mu.Unlock()
				return strings.Join(said, "\n")
			}
			waitFor := func(what string) {
				t.Helper()
				deadline := time.Now().Add(20 * time.Second)
				for !strings.Contains(notices(), what) {
					if time.Now().After(deadline) {
						t.Fatalf("the notices %q never said %q", notices(), what)
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			if allowed {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				c, err := drive.Dial(ctx, home, name)
				if err != nil {
					t.Fatal(err)
				}
				var h drive.Hello
				if err := c.Call(ctx, drive.OpHello, nil, &h); err != nil || len(h.Ops) != 6 || h.Hosted {
					t.Fatalf("hello: %+v, %v", h, err)
				}
				var w drive.Window
				if err := c.Call(ctx, drive.OpTerminalRun, drive.TerminalArgs{Command: "make test"}, &w); err != nil || w.Text != "ran make test" {
					t.Fatalf("run: %+v, %v", w, err)
				}
				b, _ := os.ReadFile(filepath.Join(dir, "args"))
				args := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
				if want := linkCommand(drive.ID(name), pid); args[len(args)-1] != want || args[len(args)-2] != "box" || strings.Contains(string(b), name) {
					t.Errorf("the login ran %q", args)
				}
				waitFor("asked: box asks to drive this computer")
				waitFor("Request " + drive.Code(name) + ".")
				waitFor("box is opening a link to drive this machine")
				c.Close()
				waitFor("box stopped driving this machine.")
			} else {
				waitFor("box is not in driveFrom")
			}
			if _, err := io.WriteString(scr.master, "bye\r"); err != nil {
				t.Fatal(err)
			}
			scr.see("got: bye")
			select {
			case code := <-done:
				if code != 0 {
					t.Errorf("gnosh ssh ended with %d", code)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("gnosh ssh did not end")
			}
			if !allowed {
				if _, err := os.Stat(filepath.Join(dir, "args")); err == nil {
					t.Error("a login was made for a far machine the settings do not list")
				}
				if macs != 0 {
					t.Error("a far machine the settings do not list was given this machine")
				}
			}
		})
	}
}

func TestDriveFrom(t *testing.T) {
	for _, c := range []struct {
		names           []string
		host            string
		allowed, hosted bool
	}{
		{nil, "ai2", false, false},
		{[]string{"ai2"}, "ai2", true, false},
		{[]string{"AI2", "hosted"}, "crush@ai2", true, true},
		{[]string{"ai"}, "ai2", false, false},
		{[]string{"hosted"}, "hosted", false, true}, // (the word, not a machine: that one is listed as user@hosted)
		{[]string{"jae@hosted"}, "jae@hosted", true, false},
		{[]string{"crush@ai2"}, "crush@ai2", true, false},
		{[]string{"crush@ai2"}, "ai2", false, false},
	} {
		if a, h := DriveFrom(c.names, c.host); a != c.allowed || h != c.hosted {
			t.Errorf("DriveFrom(%q, %q) = %v, %v", c.names, c.host, a, h)
		}
	}
	for host, want := range map[string]string{"ai2": "ai2", "Jae.Studio": "jae.studio", "10.0.0.5": "10.0.0.5", "a/b c": "a_b_c", "..": "far"} {
		if got := profileName(host); got != want {
			t.Errorf("profileName(%q) = %q, want %q", host, got, want)
		}
	}
}

// The scanner finds a request for a link, and passes over one whose name or
// process id is not one: a program named in it, as an older request named
// one, is never taken.
func TestScannerFindsDriveRequests(t *testing.T) {
	name := strings.Repeat("ab", 16)
	var got []string
	f := finds{drive: func(n string, pid int) { got = append(got, n+" "+strconv.Itoa(pid)) }}
	var s scanner
	for _, seq := range []string{
		"\x1b]46674;drive;" + name + ";4242\x1b\\",
		"\x1b]46674;drive;" + name + ";/home/crush/.local/bin/gnosh\x1b\\",
		"\x1b]46674;drive;" + name + ";4242;id\x1b\\",
		"\x1b]46674;drive;" + name + ";1\a",
		"\x1b]46674;drive;" + name[:30] + ";4242\a",
		"\x1b]46674;drive;" + name + ";" + strings.Repeat("9", 2000) + "\a",
	} {
		s.feed([]byte("before "+seq+" after"), f)
	}
	if len(got) != 1 || got[0] != name+" 4242" {
		t.Errorf("the scanner found %q", got)
	}
}

// The login's command is sh's, whatever the far side's own shell is, and
// names nothing that came through the terminal but the ID and the process
// id, which end no quote.
func TestLinkCommand(t *testing.T) {
	id := strings.Repeat("0f", 16)
	got := linkCommand(id, 4242)
	if !strings.HasPrefix(got, "exec /bin/sh -c '") || !strings.HasSuffix(got, "'") || strings.Count(got, "'") != 2 {
		t.Errorf("the command does not quote its script whole: %s", got)
	}
	for _, want := range []string{`"$HOME/.local/bin/gnosh"`, drive.LinkWord + " " + id + " 4242", "g=gnosh"} {
		if !strings.Contains(got, want) {
			t.Errorf("the command %s holds no %s", got, want)
		}
	}
}

// The person says no, or nothing can ask them: no login is made, and while
// the no stands, further requests are let go without asking again.
func TestADriveLinkWaitsForThePersonsYes(t *testing.T) {
	for _, c := range []struct {
		what    string
		confirm func(context.Context, string) bool
		said    string
	}{
		{"no", func(context.Context, string) bool { return false }, ""},
		{"nothing to ask with", nil, "gnosh ssh has no way to ask you here"},
	} {
		t.Run(c.what, func(t *testing.T) {
			dir := t.TempDir()
			var mu sync.Mutex
			asked, logins := 0, 0
			var said []string
			o := Options{SSH: "/nonexistent/ssh", Args: []string{"box"},
				DriveAccess: func(string) DriveAccess { return DriveAccess{Allowed: true, StateDir: dir, Home: dir} },
				NewMac: func(string, DriveAccess) *drive.Mac {
					mu.Lock()
					logins++
					mu.Unlock()
					return &drive.Mac{}
				},
				Notify: func(text string) {
					mu.Lock()
					said = append(said, text)
					mu.Unlock()
				}}
			if c.confirm != nil {
				o.Confirm = func(ctx context.Context, text string) bool {
					mu.Lock()
					asked++
					mu.Unlock()
					return c.confirm(ctx, text)
				}
			}
			d := newDriver(o, "/nonexistent/ssh", "box")
			first, _ := drive.NewName()
			d.offer(first, 4242)
			d.wg.Wait()
			second, _ := drive.NewName()
			d.offer(second, 4242)
			d.finish()
			mu.Lock()
			defer mu.Unlock()
			if logins != 0 {
				t.Errorf("%d links were made", logins)
			}
			if c.confirm != nil && asked != 1 {
				t.Errorf("the person was asked %d times, want once: the second request comes while the no stands", asked)
			}
			if c.said != "" && !strings.Contains(strings.Join(said, "\n"), c.said) {
				t.Errorf("the notices: %q", said)
			}
		})
	}
	if confirmer("linux", func(string) (string, error) { return "", os.ErrNotExist }, time.Second) != nil {
		t.Error("a way to ask was found where there is none")
	}
}

// A request that comes while the person is asked about another is let go,
// and they are told of it, with its code, once: the one they are asked about
// may be another process's, and gnosh's own the one let go.
func TestARequestWhileThePersonIsAskedIsToldOf(t *testing.T) {
	dir := t.TempDir()
	release := make(chan struct{})
	var mu sync.Mutex
	var said []string
	asked := 0
	o := Options{SSH: "/nonexistent/ssh", Args: []string{"box"},
		DriveAccess: func(string) DriveAccess { return DriveAccess{Allowed: true, StateDir: dir, Home: dir} },
		NewMac:      func(string, DriveAccess) *drive.Mac { return &drive.Mac{} },
		Confirm: func(ctx context.Context, text string) bool {
			mu.Lock()
			asked++
			mu.Unlock()
			<-release
			return false
		},
		Notify: func(text string) {
			mu.Lock()
			said = append(said, text)
			mu.Unlock()
		}}
	d := newDriver(o, "/nonexistent/ssh", "box")
	first, _ := drive.NewName()
	d.offer(first, 4242)
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		n := asked
		mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the person was never asked")
		}
		time.Sleep(10 * time.Millisecond)
	}
	second, third := "", ""
	second, _ = drive.NewName()
	third, _ = drive.NewName()
	d.offer(second, 4343)
	d.offer(third, 4444)
	time.Sleep(200 * time.Millisecond)
	close(release)
	d.finish()
	mu.Lock()
	defer mu.Unlock()
	got := strings.Join(said, "\n")
	if asked != 1 || strings.Count(got, "while you were asked about one") != 1 || !strings.Contains(got, drive.Code(second)) {
		t.Errorf("asked %d times; the notices: %q", asked, said)
	}
}
