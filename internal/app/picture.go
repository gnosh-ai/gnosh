package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/clipboard"
	"github.com/gnosh-ai/gnosh/internal/term"
)

// This file is the picture the person pastes into the prompt box with
// Ctrl+V, as Claude Code's Ctrl+V pastes one (spec/cc/interactive.md 2.7):
// the picture on this machine's clipboard is kept in the session's folder
// as pictures/image-N.png, and the box mentions it as @image-N, which the
// @ mentions read as that file, and send as a picture. The name stays good
// for the session, a resumed one too.

// ErrNoPicture says the clipboard holds no picture; ErrNoClipboard that
// this machine has no clipboard gnosh can read (no tool for it is
// installed); ErrClipboardFar that the person came over ssh, and their
// clipboard is on their own machine.
var (
	ErrNoPicture    = clipboard.ErrNoPicture
	ErrNoClipboard  = errors.New("no clipboard of this machine can be read")
	ErrClipboardFar = errors.New("the clipboard is on the machine ssh came from")
)

// pictureName is the name a pasted picture is mentioned by.
var pictureName = regexp.MustCompile(`^image-[0-9]{1,6}$`)

// pictureEndings are the file endings a kept picture may have.
var pictureEndings = []string{".png", ".jpg", ".gif", ".webp"}

// picturesDir is where the session keeps the pictures pasted into it.
func (l *live) picturesDir() string {
	return filepath.Join(l.st.dirs(l.ts.ID()).Session, "pictures")
}

// pastedPicture is the file of the pasted picture a mention names, or "".
func (l *live) pastedPicture(name string) string {
	if !pictureName.MatchString(name) {
		return ""
	}
	for _, ending := range pictureEndings {
		p := filepath.Join(l.picturesDir(), name+ending)
		if info, err := os.Lstat(p); err == nil && info.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// keepPicture keeps a picture in the session's folder under the next free
// name, and returns the name.
func (l *live) keepPicture(data []byte, ending string) (string, error) {
	dir := l.picturesDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	for n := 1; n < 1_000_000; n++ {
		name := fmt.Sprintf("image-%d", n)
		if l.pastedPicture(name) != "" {
			continue
		}
		f, err := os.OpenFile(filepath.Join(dir, name+ending), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(f.Name())
			return "", err
		}
		return name, nil
	}
	return "", errors.New("the session holds too many pictures")
}

// Over ssh the clipboard is on the person's own machine, and Ctrl+V asks
// that machine for its picture (spec/DECISIONS.md item 444): the box
// writes a request to the terminal (term.PictureAsk), which gnosh ssh on
// the person's machine finds on its way through. gnosh ssh takes the
// picture off that machine's clipboard and sends it back over a login of
// the person's own, which writes it here as ~/.gnosh/incoming/<name>.png,
// the name the request gave. A key that asks for a touch (Touch ID) asks
// for it then, so what runs here can ask for a picture but never take
// one. The picture is then kept as a pasted one is.

// PictureRequest is Ctrl+V's request, over ssh, for the picture on the
// clipboard of the machine the person's terminal is on.
type PictureRequest struct {
	// Seq is what to write to the terminal: the request, wrapped for
	// tmux's passthrough inside tmux.
	Seq string
	// Name is the request's nonce, the name its picture comes as.
	Name string
}

// ErrPictureNotCame says no picture came in answer to a request in the
// time it was given.
var ErrPictureNotCame = errors.New("no picture came from the machine your terminal is on")

// incomingKept is how long a picture that came for a request nobody waits
// for any more (or half of one) is left in ~/.gnosh/incoming.
const incomingKept = 10 * time.Minute

// incomingLook is how often a request looks for its picture.
const incomingLook = 100 * time.Millisecond

// pictureRequestName is a request's name: 32 lower-case hexadecimal
// digits, the only kind gnosh ssh takes.
var pictureRequestName = regexp.MustCompile(`^[0-9a-f]{32}$`)

// incomingDir is where the pictures asked of the person's own machine
// come: gnosh ssh's login writes them there.
func (l *live) incomingDir() string {
	return filepath.Join(l.cfg.Paths.Home, ".gnosh", "incoming")
}

// AskPicture readies a request for the picture on the clipboard of the
// machine the person's terminal is on, for when PastePicture has said
// ErrClipboardFar: the caller writes its Seq to the terminal, and then
// TakePicture waits for the picture. Inside tmux it lets gnosh's pane
// pass the request on (allow-passthrough, which tmux 3.3 and later keep
// off): tmux drops an OSC it does not know otherwise.
func (c *controls) AskPicture(ctx context.Context) (PictureRequest, error) {
	l := c.cur()
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return PictureRequest{}, err
	}
	name := hex.EncodeToString(b[:])
	sweepIncoming(l.incomingDir(), l.p.now())
	seq := term.PictureAsk(name)
	if l.p.getenv("TMUX") != "" {
		l.allowPassthrough(ctx)
		seq = term.TmuxWrap(seq)
	}
	return PictureRequest{Seq: seq, Name: name}, nil
}

// allowPassthrough turns tmux's passthrough on for gnosh's own pane. It is
// left on: a request is read by tmux after gnosh has written it, so
// turning it off again soon after could drop the request, and it would
// keep out nothing a program of the same person's could not turn on
// itself. Where tmux is older (no such option) or not found, the request
// goes as it is.
func (l *live) allowPassthrough(ctx context.Context) {
	pane := l.p.getenv("TMUX_PANE")
	tmux, err := l.p.lookPath("tmux")
	if pane == "" || err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tmux, "set-option", "-p", "-t", pane, "allow-passthrough", "on")
	cmd.Env = l.p.o.Environ
	_ = cmd.Run()
}

// TakePicture waits for the picture req asked for to come, keeps it in the
// session's folder as PastePicture keeps one, and returns its name. It
// says ErrPictureNotCame when none came before ctx's deadline, and ctx's
// error when ctx was cancelled (the person stopped the wait).
func (c *controls) TakePicture(ctx context.Context, req PictureRequest) (string, error) {
	l := c.cur()
	if !pictureRequestName.MatchString(req.Name) {
		return "", errors.New("the request's name is not one gnosh makes")
	}
	dir := l.incomingDir()
	path := filepath.Join(dir, req.Name+".png")
	tick := time.NewTicker(incomingLook)
	defer tick.Stop()
	for {
		data, err := readIncoming(path)
		if err == nil || !errors.Is(err, fs.ErrNotExist) {
			_ = os.Remove(path)
			sweepIncoming(dir, l.p.now())
			if err != nil {
				return "", err
			}
			return l.keepPicture(data, ".png")
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", ErrPictureNotCame
			}
			return "", ctx.Err()
		case <-tick.C:
		}
	}
}

// readIncoming reads a picture that came: a regular file (not a link) of
// at most the size a clipboard's picture may be, which is a PNG.
func readIncoming(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("what came is not a file")
	}
	if info.Size() > clipboard.PictureMost {
		return nil, fmt.Errorf("the picture that came is larger than %d MiB", clipboard.PictureMost>>20)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if now, err := f.Stat(); err != nil || !os.SameFile(info, now) {
		return nil, fmt.Errorf("what came changed while it was read")
	}
	data, err := io.ReadAll(io.LimitReader(f, clipboard.PictureMost+1))
	if err != nil {
		return nil, err
	}
	if err := clipboard.CheckPicture(data); err != nil {
		return nil, err
	}
	return data, nil
}

// sweepIncoming removes what came to dir longer ago than incomingKept: the
// pictures of requests nobody waits for any more, and the halves of ones
// whose sending broke off. Nothing else is touched, and a dir that is not
// there is left so.
func sweepIncoming(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		base, ok := strings.CutSuffix(name, ".png")
		if !ok {
			// (gnosh ssh's login writes .<name>.part, and renames it.)
			if base, ok = strings.CutSuffix(name, ".part"); ok {
				base, ok = strings.CutPrefix(base, ".")
			}
		}
		if !ok || !pictureRequestName.MatchString(base) {
			continue
		}
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > incomingKept {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

// PastePicture takes the picture off the clipboard of the machine gnosh
// runs on, keeps it in the session's folder, and returns the name a
// prompt mentions it by ("image-1"). ErrNoClipboard and ErrNoPicture say
// why there is none.
func (c *controls) PastePicture(ctx context.Context) (string, error) {
	l := c.cur()
	if clipboard.OverSSH(l.p.getenv) {
		return "", ErrClipboardFar
	}
	tool := clipboard.PictureTool(runtime.GOOS, l.p.getenv, l.p.lookPath)
	if tool == nil {
		return "", ErrNoClipboard
	}
	data, err := clipboard.ReadPicture(ctx, tool, l.p.o.Environ)
	if err != nil {
		return "", err
	}
	return l.keepPicture(data, ".png")
}
