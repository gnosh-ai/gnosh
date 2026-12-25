package relay

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/clipboard"
	"github.com/gnosh-ai/gnosh/internal/term"
)

// The login that sends a picture holds the person's own host and options,
// after options of its own that ssh takes first, and leaves out what would
// change what it does; their command gives way to the receiving one. Where
// their arguments do something else than log in, or name no host, no
// picture goes.
func TestPictureArgs(t *testing.T) {
	lead := strings.Join(pictureOptions, " ")
	for _, c := range []struct {
		args, want string // want is what follows pictureOptions, or "-" for none
	}{
		{"box2", "-- box2 CMD"},
		{"-p 2222 box", "-p 2222 -- box CMD"},
		{"-p2222 -l crush box", "-p 2222 -l crush -- box CMD"},
		{"box -p 2222 tmux attach", "-p 2222 -- box CMD"},
		{"-t box gnosh", "-- box CMD"},
		{"-tt -A -X -Y box", "-- box CMD"},
		{"-vtC box", "-v -C -- box CMD"},
		{"-N -n -f -s box", "-- box CMD"},
		{"-M -S /tmp/ctl -w 0:1 box", "-- box CMD"},
		{"-Snone box", "-- box CMD"},
		{"-L 8080:localhost:80 -R 9000:localhost:9000 -D 1080 box", "-L 8080:localhost:80 -R 9000:localhost:9000 -D 1080 -- box CMD"},
		{"-J backup -i ~/.ssh/key -F cfg -o ServerAliveInterval=30 box", "-J backup -i ~/.ssh/key -F cfg -o ServerAliveInterval=30 -- box CMD"},
		{"-o SessionType=none -oStdinNull=yes -o ForkAfterAuthentication=no box", "-- box CMD"},
		{"-o RemoteCommand=tmux -o RequestTTY=force box", "-o RemoteCommand=tmux -o RequestTTY=force -- box CMD"},
		{"-- box -f", "-- box CMD"},
		{"box -- -f", "-- box CMD"},
		{"me@192.0.2.10", "-- me@192.0.2.10 CMD"},
		{"-W localhost:22 jump", "-"},
		{"-O exit box", "-"},
		{"-G box", "-"},
		{"-V", "-"},
		{"-Q cipher", "-"},
		{"-p 22", "-"},
		{"-p", "-"},
		{"", "-"},
	} {
		got, host, ok := pictureArgs(strings.Fields(c.args), "CMD")
		if c.want == "-" {
			if ok {
				t.Errorf("ssh %s: a picture would go with %q", c.args, got)
			}
			continue
		}
		if !ok || strings.Join(got, " ") != lead+" "+c.want {
			t.Errorf("ssh %s:\n got %q (ok %v)\nwant %q", c.args, strings.Join(got, " "), ok, lead+" "+c.want)
		}
		if words := strings.Fields(c.want); host != words[len(words)-2] {
			t.Errorf("ssh %s: host %q", c.args, host)
		}
	}
	// The options of the login's own come first: ssh takes the first value
	// it is given.
	got, _, _ := pictureArgs([]string{"-o", "ControlMaster=auto", "box"}, "CMD")
	if i, j := slices.Index(got, "ControlMaster=no"), slices.Index(got, "ControlMaster=auto"); i < 0 || j < i {
		t.Errorf("the person's ControlMaster comes before the login's: %q", got)
	}
}

// requests feeds stream to a new scanner in pieces of size n and returns
// the names of the requests for a picture it found, and the copies.
func requests(stream string, n int) (names, copies []string) {
	var s scanner
	for len(stream) > 0 {
		k := min(n, len(stream))
		s.feed([]byte(stream[:k]), finds{
			copied: func(text string) { copies = append(copies, text) },
			asked:  func(name string) { names = append(names, name) },
		})
		stream = stream[k:]
	}
	return names, copies
}

// The scanner finds gnosh's requests for a picture as gnosh writes them,
// among copies and other sequences, however the stream is cut up; and
// none whose name is not 32 lower-case hexadecimal digits.
func TestScannerFindsRequests(t *testing.T) {
	name := strings.Repeat("0123456789abcdef", 2)
	ask := term.PictureAsk(name)
	for _, c := range []struct {
		what, stream string
		names        []string
		copies       []string
	}{
		{"alone", ask, []string{name}, nil},
		{"BEL", "\x1b]46674;picture;" + name + "\x07", []string{name}, nil},
		{"among copies", osc52("c", "one", "\x07") + "text\x1b[1m" + ask + osc52("c", "two", "\x1b\\"), []string{name}, []string{"one", "two"}},
		{"two", ask + ask, []string{name, name}, nil},
		{"upper case", term.PictureAsk(strings.ToUpper(name)), nil, nil},
		{"short", term.PictureAsk(name[:31]), nil, nil},
		{"long", term.PictureAsk(name + "a"), nil, nil},
		{"not hex", term.PictureAsk(strings.Repeat("g", 32)), nil, nil},
		{"with more", term.PictureAsk(name[:16] + ";" + name[:15]), nil, nil},
		{"no name", term.PictureAsk(""), nil, nil},
		{"cancelled", "\x1b]46674;picture;" + name + "\x18" + osc52("c", "after", "\x07"), nil, []string{"after"}},
		{"another number", "\x1b]46675;picture;" + name + "\x07", nil, nil},
		{"another word", "\x1b]46674;pictures" + name + "\x07", nil, nil},
		{"inside tmux's wrapping", term.TmuxWrap(ask), nil, nil},
	} {
		for _, n := range []int{1, 2, 5, 13, 4096} {
			names, copies := requests(c.stream, n)
			if !slices.Equal(names, c.names) || !slices.Equal(copies, c.copies) {
				t.Errorf("%s, in pieces of %d: requests %q and copies %q, want %q and %q", c.what, n, names, copies, c.names, c.copies)
			}
		}
	}
}

// The receiving command writes what comes on its input to the folder,
// whole, for the person alone, under the request's name: nothing is left
// half written, and a home's folder is made where there is none.
func TestReceive(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	home := t.TempDir()
	name := strings.Repeat("ab", 16)
	run := func(dir, input string) {
		t.Helper()
		cmd := exec.Command(sh, "-c", receive(dir, name))
		cmd.Env = append(os.Environ(), "HOME="+home)
		cmd.Stdin = strings.NewReader(input)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v, %s", receive(dir, name), err, out)
		}
	}
	run(homeIncoming, "picture bytes")
	dir := filepath.Join(home, ".gnosh", "incoming")
	if b, err := os.ReadFile(filepath.Join(dir, name+".png")); err != nil || string(b) != "picture bytes" {
		t.Errorf("the picture: %q, %v", b, err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the folder: %v, %v", info.Mode(), err)
	}
	if info, err := os.Stat(filepath.Join(dir, name+".png")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the picture's mode: %v, %v", info.Mode(), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "."+name+".part")); err == nil {
		t.Error("the half-written file was left")
	}
	other := filepath.Join(t.TempDir(), "in-coming_2.d")
	run(other, "again")
	if b, err := os.ReadFile(filepath.Join(other, name+".png")); err != nil || string(b) != "again" {
		t.Errorf("in a folder named: %q, %v", b, err)
	}
	for _, dir := range []string{"", "a b", `a"b`, "a$b", "a;b", "`x`", "a\nb", "~/x"} {
		if plainFolder(dir) {
			t.Errorf("%q would go into the command as it is", dir)
		}
	}
}

// The sender sends one picture at a time: a request that comes while one
// is under way is let go. finish waits for one under way, stops one that
// takes too long, and takes no more requests after it.
func TestSender(t *testing.T) {
	var mu sync.Mutex
	var sent []string
	release := make(chan struct{})
	s := newSender(func(ctx context.Context, name string) {
		mu.Lock()
		sent = append(sent, name)
		mu.Unlock()
		select {
		case <-release:
		case <-ctx.Done():
		}
	})
	s.offer("first")
	time.Sleep(50 * time.Millisecond)
	s.offer("second")
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		busy := s.busy
		s.mu.Unlock()
		if !busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first send never ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.offer("third")
	if !s.finish(5 * time.Second) {
		t.Error("finish says a send was left under way")
	}
	s.offer("after")
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	if !slices.Equal(sent, []string{"first", "third"}) {
		t.Errorf("sent %q, want the first and the one after it ended", sent)
	}
	mu.Unlock()

	stuck := newSender(func(ctx context.Context, _ string) { <-ctx.Done() })
	stuck.offer("hangs")
	time.Sleep(20 * time.Millisecond)
	if stuck.finish(100 * time.Millisecond) {
		t.Error("finish says a send that hung had ended")
	}
}

// A login's last words are its last line, cut to 200 characters; the end
// that is kept of a longer line begins with a whole one.
func TestTailsLastWords(t *testing.T) {
	for _, c := range []struct{ what, wrote, want string }{
		{"nothing", " \n\n", ""},
		{"two lines", "Warning: a new host key\nPermission denied (publickey).\n\n", "Permission denied (publickey)."},
		{"a line of a notice's length", strings.Repeat("語", 200), strings.Repeat("語", 200)},
		{"a longer line", "one\n" + strings.Repeat("語", 201), strings.Repeat("語", 200) + "…"},
		{"a line longer than is kept", strings.Repeat("語", tailKept), strings.Repeat("語", 200) + "…"},
	} {
		// (In pieces that end inside characters, as a pipe is read.)
		var said tail
		for p := []byte(c.wrote); len(p) > 0; p = p[min(1000, len(p)):] {
			_, _ = said.Write(p[:min(1000, len(p))])
		}
		if got := said.last(); got != c.want {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
		if len(said.b) > tailKept {
			t.Errorf("%s: %d bytes are kept", c.what, len(said.b))
		}
	}
}

// A notice's words go to the desktop as an argument of the tool's, never
// inside its script.
func TestNotifier(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "said")
	tool := filepath.Join(dir, "osascript")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > "+log+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	look := func(name string) (string, error) { return filepath.Join(dir, name), nil }
	notify := notifier("darwin", look)
	if notify == nil {
		t.Fatal("no notifier on macOS with osascript")
	}
	words := `box2 said "hi" & display dialog "boo"`
	notify(words)
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if args[len(args)-1] != words || strings.Contains(strings.Join(args[:len(args)-1], " "), "boo") {
		t.Errorf("osascript was given %q", args)
	}
	if notifier("linux", func(string) (string, error) { return "", os.ErrNotExist }) != nil {
		t.Error("a notifier with no tool")
	}
}

// A request is answered with the clipboard's picture, handed to the way
// to the far side, whatever that way is; a clipboard with no picture, or a
// way that fails, is said in a notice, and the way is not taken for
// nothing.
func TestSendPicture(t *testing.T) {
	type sent struct {
		name string
		data string
	}
	for _, c := range []struct {
		what    string
		picture func(context.Context) ([]byte, error)
		fail    error
		sends   bool
		said    string
	}{
		{"a picture", func(context.Context) ([]byte, error) { return []byte("png"), nil }, nil, true, ""},
		{"none", func(context.Context) ([]byte, error) { return nil, clipboard.ErrNoPicture }, nil, false, "box2 asked for the picture on your clipboard, and the clipboard holds none."},
		{"a broken clipboard", func(context.Context) ([]byte, error) { return nil, errors.New("osascript: no") }, nil, false, "The picture box2 asked for could not be taken off the clipboard: osascript: no."},
		{"a way that fails", func(context.Context) ([]byte, error) { return []byte("png"), nil }, errors.New("Permission denied (publickey)"), true, "The picture did not reach box2: Permission denied (publickey)"},
	} {
		var got []sent
		var said []string
		o := Options{Picture: c.picture, Notify: func(text string) { said = append(said, text) }}
		send := func(_ context.Context, name string, data []byte) error {
			got = append(got, sent{name, string(data)})
			return c.fail
		}
		sendPicture(t.Context(), o, "box2", send, "n1")
		if c.sends != (len(got) == 1) || c.sends && got[0] != (sent{"n1", "png"}) {
			t.Errorf("%s: the way was taken with %+v", c.what, got)
		}
		if strings.Join(said, "\n") != c.said {
			t.Errorf("%s: the notices %q, want %q", c.what, said, c.said)
		}
	}
	// With no way to give notice, nothing is said, and nothing breaks.
	sendPicture(t.Context(), Options{Picture: func(context.Context) ([]byte, error) { return nil, clipboard.ErrNoPicture }}, "box2", nil, "n1")
}
