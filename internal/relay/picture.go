package relay

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/internal/clipboard"
)

// This file is the relay's part in Ctrl+V over ssh (spec/DECISIONS.md item
// 443). gnosh on the far side, whose clipboard is out of its reach, writes
// a request for the picture on this machine's clipboard to the terminal:
// its own OSC (term.PictureAsk) with a name it made up. The scanner finds
// the request on its way through; the relay takes the picture off the
// clipboard then, and only then, and sends it back through a login of its
// own: ssh with the person's own arguments, which runs a fixed command on
// the far side that writes the picture, whole or not at all, to
// ~/.gnosh/incoming/<name>.png, where gnosh waits for it.
//
// The login is the consent. The person's key logs it in: one that asks
// for a touch (Touch ID) asks for it for each picture, so what runs on
// the far side can ask for a picture, but never take one unseen. (With a
// key that asks nothing, the picture goes without asking.) The login is
// kept to that one command: no terminal, no forwarding of any kind, no
// shared connection, no command of the person's, and nothing it says
// reaches the terminal, whose screen is gnosh's on the far side.

// pictureOptions come first in the login's arguments: ssh takes the first
// value an option is given, so these hold whatever the person's
// arguments or configuration say. A connection of the person's that
// others share (ControlMaster) is not used: the login is its own, and
// asks for the key, and its touch, itself.
var pictureOptions = []string{
	"-T",
	"-o", "ClearAllForwardings=yes",
	"-o", "RequestTTY=no",
	"-o", "RemoteCommand=none",
	"-o", "ControlMaster=no",
	"-o", "ControlPath=none",
	"-o", "PermitLocalCommand=no",
	"-o", "ForwardAgent=no",
	"-o", "ForwardX11=no",
	"-o", "Tunnel=no",
	"-o", "BatchMode=yes",
	"-o", "ConnectTimeout=15",
}

// pictureDrops are the flags of the person's that the login leaves out:
// each would give it a terminal (-t), no command or no input (-N, -n, -s,
// -f), a connection or a socket of its own to share (-M, -S), or forward
// X11, the agent or a tunnel (-X, -Y, -A, -w); ssh takes each of them
// whatever an -o before it says.
const pictureDrops = "tTNnsfMSXYAw"

// notLogins are the flags that have ssh do something else than log in
// (-W forwards its input, -O talks to a shared connection, -G and -Q
// print, -V says its version): with one of them no picture is sent.
const notLogins = "WOGQV"

// pictureArgs is ssh's arguments for the login that sends a picture:
// pictureOptions, then the person's own options less pictureDrops (and
// an -o that would run no command, or take no input), then their host,
// and command in place of theirs. ok is false where their arguments name
// no host, or do something else than log in. ssh reads options after the
// host too; the command begins at the next word that is no option, and
// nothing after -- is one.
func pictureArgs(args []string, command string) (out []string, host string, ok bool) {
	out = append(out, pictureOptions...)
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			if host == "" && i+1 < len(args) {
				host = args[i+1]
			}
			i = len(args)
			continue
		case len(a) < 2 || a[0] != '-':
			if host != "" {
				i = len(args) // their command
				continue
			}
			host = a
			continue
		}
		for j := 1; j < len(a); j++ {
			c := a[j]
			valued := strings.IndexByte(sshValued, c) >= 0
			val := ""
			if valued {
				if val = a[j+1:]; val == "" {
					if i+1 >= len(args) {
						return nil, "", false
					}
					i++
					val = args[i]
				}
			}
			switch {
			case strings.IndexByte(notLogins, c) >= 0:
				return nil, "", false
			case strings.IndexByte(pictureDrops, c) >= 0:
			case c == 'o' && droppedOption(val):
			case valued:
				out = append(out, "-"+string(c), val)
			default:
				out = append(out, "-"+string(c))
			}
			if valued {
				break
			}
		}
	}
	if host == "" {
		return nil, "", false
	}
	return append(out, "--", host, command), host, true
}

// droppedOption reports whether an -o's value, "key=value" or "key
// value", is one the login leaves out: a session of no command or of
// no input (SessionType, StdinNull), or one that goes on in the
// background (ForkAfterAuthentication). Older ssh does not know these
// keys, so they are left out rather than held by an -o of the login's.
func droppedOption(s string) bool {
	s = strings.TrimSpace(s)
	k, _, ok := strings.Cut(s, "=")
	if !ok {
		k, _, _ = strings.Cut(s, " ")
	}
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "sessiontype", "stdinnull", "forkafterauthentication":
		return true
	}
	return false
}

// homeIncoming is the folder on the far side a picture goes to, as its
// shell reads it: gnosh there waits for it in ~/.gnosh/incoming.
const homeIncoming = `$HOME/.gnosh/incoming`

// plainFolder reports whether dir can go into the receiving command as it
// is: homeIncoming, or a path of letters, digits and / . _ - only.
func plainFolder(dir string) bool {
	if dir == homeIncoming {
		return true
	}
	if dir == "" {
		return false
	}
	for i := 0; i < len(dir); i++ {
		c := dir[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("/._-", c) >= 0) {
			return false
		}
	}
	return true
}

// receive is the command the login runs on the far side: what comes on
// its input is written to dir/.<name>.part, which only the person may
// read, and renamed dir/<name>.png once it is whole. name is a request's
// name (goodName) and dir a plainFolder, so neither can end the quotes.
func receive(dir, name string) string {
	part := `"` + dir + `/.` + name + `.part"`
	return `umask 077 && mkdir -p "` + dir + `" && cat > ` + part + ` && mv -f ` + part + ` "` + dir + `/` + name + `.png"`
}

// sendWait bounds one picture's sending: the clipboard, the touch, the
// login and the copy.
const sendWait = 2 * time.Minute

// sender sends the pictures the far side asks for, one at a time, in the
// background: a request that comes while one is being sent is let go
// (Ctrl+V there asks again), and none is taken once the relay ends.
type sender struct {
	send   func(ctx context.Context, name string)
	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	busy   bool
	closed bool
	done   chan struct{} // closed when the last send ended
}

// newSender is a sender that sends with send.
func newSender(send func(ctx context.Context, name string)) *sender {
	ctx, cancel := context.WithCancel(context.Background())
	return &sender{send: send, ctx: ctx, cancel: cancel}
}

// offer hands the sender a request's name.
func (s *sender) offer(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy || s.closed {
		return
	}
	s.busy = true
	done := make(chan struct{})
	s.done = done
	go func() {
		defer close(done)
		ctx, cancel := context.WithTimeout(s.ctx, sendWait)
		defer cancel()
		s.send(ctx, name)
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}()
}

// finish takes no more requests, waits up to wait for a picture under way,
// and then stops it. It says whether none was left under way.
func (s *sender) finish(wait time.Duration) bool {
	s.mu.Lock()
	s.closed = true
	done := s.done
	s.mu.Unlock()
	defer s.cancel()
	if done == nil {
		return true
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
	}
	s.cancel()
	select {
	case <-done:
	case <-time.After(drainWait):
	}
	return false
}

// tail keeps the end of what is written to it, from a character's start:
// the last words of the login's errors, for a notice.
type tail struct{ b []byte }

// tailKept is how much of the end a tail keeps.
const tailKept = 4 << 10

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if over := len(t.b) - tailKept; over > 0 {
		for over < len(t.b) && !utf8.RuneStart(t.b[over]) {
			over++
		}
		t.b = append(t.b[:0], t.b[over:]...)
	}
	return len(p), nil
}

// last is the last line written that has words in it, cut to a notice's
// length, or "".
func (t *tail) last() string {
	lines := bytes.Split(bytes.TrimSpace(t.b), []byte("\n"))
	l := strings.TrimSpace(string(lines[len(lines)-1]))
	if utf8.RuneCountInString(l) > 200 {
		l = string([]rune(l)[:200]) + "…"
	}
	return l
}

// notifyWait is how long a desktop notice is given to go up.
const notifyWait = 5 * time.Second

// notifier is how the relay tells the person something about a picture,
// away from the terminal: a desktop notice (osascript on macOS,
// notify-send elsewhere), or nil where there is none. The words go as an
// argument, never into the script.
func notifier(goos string, look func(string) (string, error)) func(text string) {
	var tool []string
	switch goos {
	case "darwin":
		if p, err := look("osascript"); err == nil {
			tool = []string{p, "-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", "gnosh ssh"}
		}
	case "windows", "plan9", "js", "wasip1":
	default:
		if p, err := look("notify-send"); err == nil {
			tool = []string{p, "gnosh ssh"}
		}
	}
	if tool == nil {
		return nil
	}
	return func(text string) {
		ctx, cancel := context.WithTimeout(context.Background(), notifyWait)
		defer cancel()
		_ = exec.CommandContext(ctx, tool[0], append(tool[1:], text)...).Run()
	}
}

// pictureTransport takes a picture to the far side, as name.png in the
// folder gnosh there waits on, and says what went wrong. It is the one
// step that knows the way there: a login of its own (loginTransport) is
// the way there is, and another would take its place here.
type pictureTransport func(ctx context.Context, name string, data []byte) error

// sendPicture answers the far side's request name: it takes the picture
// off this machine's clipboard, now and only for this, and hands it to
// send. What goes wrong, and a clipboard that holds no picture, is said
// in a notice: nothing of it reaches the terminal.
func sendPicture(ctx context.Context, o Options, host string, send pictureTransport, name string) {
	data, err := o.Picture(ctx)
	switch {
	case errors.Is(err, clipboard.ErrNoPicture):
		o.notify(host + " asked for the picture on your clipboard, and the clipboard holds none.")
		return
	case err != nil:
		o.notify("The picture " + host + " asked for could not be taken off the clipboard: " + err.Error() + ".")
		return
	}
	if err := send(ctx, name, data); err != nil {
		o.notify("The picture did not reach " + host + ": " + err.Error())
	}
}

// notify tells the person text away from the terminal, where o has a way.
func (o Options) notify(text string) {
	if o.Notify != nil {
		o.Notify(text)
	}
}
