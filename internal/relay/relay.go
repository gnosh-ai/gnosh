// Package relay is gnosh ssh: ssh as it runs by itself, with what it
// writes read on its way to the terminal, and the text of each clipboard
// write the far side sends (OSC 52) put on this machine's clipboard too.
// Apple's Terminal drops OSC 52, so without the relay what is copied on
// the far side (gnosh's /copy, tmux's copy mode) never reaches the Mac's
// clipboard; a shell function in Apple's Terminal can send each
// interactive ssh through gnosh ssh.
//
// ssh keeps the terminal it was given: it reads what is typed, sets the
// terminal up, asks for passwords on it, writes its own messages to it,
// and is stopped and continued with the shell's job, as it is by itself.
// Only its standard output passes through gnosh, which writes it on as it
// comes.
//
// Where there is no terminal, nothing on this machine to hand what comes to
// (a clipboard, a viewer for pictures), or ssh is to go on in the background
// once it has logged in (-f), gnosh ssh is ssh: gnosh hands its process over
// to it.
//
// The relay puts on the clipboard what the far side sends. It reads the
// clipboard itself only when the far side asks for its picture (Ctrl+V in
// gnosh over ssh, spec/DECISIONS.md item 444; what a machine driving this
// one runs in a Terminal window may read it as any program may, below),
// and then only the picture, which
// it sends through a login of its own with the person's own arguments: a
// key that asks for a touch (Touch ID) asks for it then, so the far side
// can ask for a picture but never take one unseen (picture.go). As in a
// terminal that takes OSC 52 itself, anything shown on the far side's
// screen may put text on the clipboard; plain ssh in Apple's Terminal
// keeps the clipboard out of the far side's reach.
//
// It opens pictures too (spec/DECISIONS.md item 448): those gnosh on the far
// side sends in the same way, through the ssh the person is in, which are
// kept here for a day and opened with this machine's own program (show.go);
// and files of text, in TextEdit on a Mac (item 485). Nothing
// goes back for them. The far side can put pictures and text on the
// person's screen so, and nothing else.
//
// A far machine the person lists in driveFrom, in their own gnosh.json
// here, may also drive a browser of its own and Terminal windows on this
// machine (drive.go, item 512): through a login of the relay's own, which
// the person's key makes, as a picture's (a touch for each link, where the
// key asks for one). A far machine not listed can ask, and is not let in.
package relay

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/gnosh-ai/gnosh/internal/clipboard"
	"github.com/gnosh-ai/gnosh/internal/drive"
	"github.com/gnosh-ai/gnosh/internal/picture"
	"github.com/gnosh-ai/gnosh/internal/term"
)

// Options is what Run needs.
type Options struct {
	// SSH is the ssh to run: a path, or a name on the PATH.
	SSH string
	// Args are ssh's arguments, as they were given.
	Args []string
	// In, Out and Err are gnosh's standard input, output and error.
	In, Out, Err *os.File
	// Copy puts text on this machine's clipboard, and gives up when ctx
	// ends.
	Copy func(ctx context.Context, text string) error
	// Picture takes the picture off this machine's clipboard, as PNG, for
	// a request of the far side's (picture.go); Notify tells the person
	// something about one, away from the terminal (a desktop notice), and
	// may be nil.
	Picture func(ctx context.Context) ([]byte, error)
	Notify  func(text string)
	// Show opens pictures the far side sends on this machine (show.go), and
	// returns the files they are kept in; nil where there is no desktop to
	// open them on. ShowText opens the files of text it sends so, in
	// TextEdit, and is nil but on macOS. When Copy, Picture, Show,
	// ShowText and DriveAccess are all nil, ssh runs with nothing in
	// between.
	Show, ShowText func(ctx context.Context, b picture.Batch) ([]string, error)
	// DriveAccess reads what the person's own settings say of a far
	// machine that asks to drive this one's browser and Terminal windows
	// (drive.go, spec/DECISIONS.md item 512); nil lets none ask. NewMac is
	// this machine as the links of the far machine host drive it.
	DriveAccess func(host string) DriveAccess
	NewMac      func(host string, a DriveAccess) *drive.Mac
	// Confirm asks the person, away from the terminal, whether a far
	// machine may open a link now, and says whether they let it; nil, and
	// no link is made.
	Confirm func(ctx context.Context, text string) bool
	// Incoming is the folder on the far side a picture is written to, as
	// its shell reads it; empty is $HOME/.gnosh/incoming, where gnosh
	// there waits for it.
	Incoming string
	// Exec lets gnosh hand its process over to ssh where there is nothing
	// to relay, as gnosh ssh does; otherwise ssh runs as gnosh's child.
	Exec bool
}

// drainWait is how long gnosh waits, once ssh has ended, for the rest of
// what it wrote: something it left running may hold its output open.
const drainWait = 2 * time.Second

// copyWait is how long the far side's last copy is given at the end.
const copyWait = 3 * time.Second

// Main is gnosh ssh with args: it runs ssh, through the relay where there
// is a clipboard to relay to or take a picture off, or a desktop to open
// pictures on, and returns ssh's exit status. When a signal ended ssh,
// gnosh ends by the same signal, so that a shell that stops a loop at
// Ctrl+C stops it here too.
func Main(args []string) int {
	o := Options{SSH: "ssh", Args: args, In: os.Stdin, Out: os.Stdout, Err: os.Stderr, Exec: true}
	if tool := clipboard.Tool(runtime.GOOS, os.Getenv, exec.LookPath); tool != nil {
		o.Copy = func(ctx context.Context, text string) error { return clipboard.Copy(ctx, tool, nil, text) }
	}
	if tool := clipboard.PictureTool(runtime.GOOS, os.Getenv, exec.LookPath); tool != nil {
		o.Picture = func(ctx context.Context) ([]byte, error) { return clipboard.ReadPicture(ctx, tool, nil) }
	}
	if v := picture.NewViewer(runtime.GOOS, os.Getenv, exec.LookPath, nil); v != nil {
		o.Show = v.Show
		if v.OpenText != nil {
			o.ShowText = v.ShowText
		}
	}
	if home, err := os.UserHomeDir(); err == nil && drivable(home) {
		o.DriveAccess, o.NewMac = driveAccess, newMac
		o.Confirm = confirmer(runtime.GOOS, exec.LookPath, confirmWait)
	}
	if o.Picture != nil || o.Show != nil || o.ShowText != nil || o.DriveAccess != nil {
		o.Notify = notifier(runtime.GOOS, exec.LookPath)
	}
	code, sig := run(o)
	if sig != 0 {
		dieOf(sig)
	}
	return code
}

// Run runs ssh as o says and returns its exit status: 128 and the
// signal's number when a signal ended it, and, as a shell's, 127 when
// there is no such ssh and 126 when it cannot be run.
func Run(o Options) int {
	code, _ := run(o)
	return code
}

// run is Run, and says which signal ended ssh, if one did.
func run(o Options) (int, syscall.Signal) {
	path, err := exec.LookPath(o.SSH)
	if err != nil {
		fmt.Fprintf(o.Err, "gnosh ssh: %v\n", err)
		return 127, 0
	}
	if o.Copy == nil && o.Picture == nil && o.Show == nil && o.ShowText == nil && o.DriveAccess == nil || !term.IsTerminal(o.In) || !term.IsTerminal(o.Out) || forks(o.Args) {
		return plain(path, o)
	}
	return relay(path, o)
}

// command is ssh at path, run with o's arguments, input and output.
func command(path string, o Options) *exec.Cmd {
	cmd := exec.Command(path, o.Args...)
	// (Named as it was asked for, as a shell names what it runs.)
	cmd.Args[0] = o.SSH
	cmd.Stdin, cmd.Stdout, cmd.Stderr = o.In, o.Out, o.Err
	return cmd
}

// sshValued are the options of ssh that take a value.
const sshValued = "BDEFIJLOPQRSWbceilmopw"

// forks reports whether ssh's arguments have it go on in the background
// once it has logged in (-f, or -o ForkAfterAuthentication=yes): what it
// writes from then on is not for gnosh, which ends with ssh's first
// process, to pass on. ssh reads options after the host too; the command
// begins at the next word that is no option, and nothing after -- is one.
func forks(args []string) bool {
	host := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return false
		case len(a) < 2 || a[0] != '-':
			if host {
				return false
			}
			host = true
			continue
		}
		for j := 1; j < len(a); j++ {
			c := a[j]
			if c == 'f' {
				return true
			}
			if strings.IndexByte(sshValued, c) < 0 {
				continue
			}
			val := a[j+1:]
			if val == "" && i+1 < len(args) {
				i++
				val = args[i]
			}
			if c == 'o' && forkOption(val) {
				return true
			}
			break
		}
	}
	return false
}

// forkOption reports whether the value of an -o, "key=value" or "key
// value", is ForkAfterAuthentication yes (or true, which ssh takes as
// yes).
func forkOption(s string) bool {
	s = strings.TrimSpace(s)
	k, v, ok := strings.Cut(s, "=")
	if !ok {
		k, v, ok = strings.Cut(s, " ")
	}
	v = strings.TrimSpace(v)
	return ok && strings.EqualFold(strings.TrimSpace(k), "ForkAfterAuthentication") && (strings.EqualFold(v, "yes") || strings.EqualFold(v, "true"))
}

// pass writes what comes from r on to out as it comes, and hands f what it
// finds in it. When out takes no more (the terminal is gone), what comes is
// still read, so that ssh is never left waiting to write it.
func pass(r io.Reader, out io.Writer, f finds) {
	var sc scanner
	buf := make([]byte, 32*1024)
	shown := true
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if shown {
				_, werr := out.Write(buf[:n])
				shown = werr == nil
			}
			sc.feed(buf[:n], f)
		}
		if err != nil {
			return
		}
	}
}
