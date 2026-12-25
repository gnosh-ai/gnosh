package picture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/internal/clipboard"
)

// Viewer opens pictures on this machine, and files of text (ShowText). Each
// batch is kept in a folder of its own, which the person alone may read, for
// a day: the program that shows a picture reads its file when it likes, and
// the person may want to keep one.
type Viewer struct {
	// Dir is the folder the batches' folders are made in, and TextDir the
	// one those of files of text are.
	Dir, TextDir string
	// Open opens files, which lie in one folder, together: in front of
	// the person's windows, or behind them.
	Open func(ctx context.Context, files []string, front bool) error
	// OpenText opens files of text as Open opens pictures, in TextEdit; nil
	// where the machine has no such way (on macOS alone it has: text.go).
	OpenText func(ctx context.Context, files []string, front bool) error
	// Stills says that the program Open starts shows an animation as stills,
	// as macOS's Preview does. A batch with one in it is then opened as a
	// page of its pictures, for the person's browser to play (page.go).
	Stills bool
	// Now reads the clock; nil is time.Now.
	Now func() time.Time
}

// kept is how long a batch's folder is left.
const kept = 24 * time.Hour

// stampForm is how a batch's folder begins, and folderName what one is
// called: nothing else in Dir is ever taken away.
const stampForm = "20060102T150405Z"

var folderName = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9]+$`)

// NewViewer is the viewer of the machine gnosh runs on, or nil where it has
// none: the person's terminal is on another machine, or there is no desktop
// to open a picture on. env is the environment the program that opens them
// gets (nil is this process's own).
func NewViewer(goos string, getenv func(string) string, look func(string) (string, error), env []string) *Viewer {
	if clipboard.OverSSH(getenv) {
		return nil
	}
	dir := cacheDir(goos, getenv)
	if dir == "" {
		return nil
	}
	v := &Viewer{Dir: filepath.Join(dir, "gnosh", "pictures"), TextDir: filepath.Join(dir, "gnosh", "text")}
	switch goos {
	case "darwin":
		open, err := look("open")
		if err != nil {
			return nil
		}
		v.Stills = true
		opener := func(flags ...string) func(ctx context.Context, files []string, front bool) error {
			return func(ctx context.Context, files []string, front bool) error {
				// (All in one go: Preview shows files it is handed
				// together in one window. They are whole paths, which
				// begin with a slash, so none is read as an option.)
				args := flags
				if !front {
					args = append([]string{"-g"}, args...)
				}
				return start(ctx, env, open, append(args, files...)...)
			}
		}
		v.Open = opener()
		// (-e: TextEdit, which shows a file that ends in .txt as plain
		// text, whatever else the person has for text: text.go.)
		v.OpenText = opener("-e")
	case "windows", "plan9", "js", "wasip1":
		return nil
	default:
		if getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
			return nil
		}
		open, err := look("xdg-open")
		if err != nil {
			return nil
		}
		v.Open = func(ctx context.Context, files []string, _ bool) error {
			// (It takes one thing at a time: for several, the folder
			// they are in, which a file manager shows with their
			// pictures. It knows no way to open behind.)
			what := files[0]
			if len(files) > 1 {
				what = filepath.Dir(files[0])
			}
			return start(ctx, env, open, what)
		}
		// (No files of text: xdg-open may choose the program by what a file
		// holds, so that a page kept as a .txt opens in a browser.)
	}
	return v
}

// cacheDir is the person's folder for what can be made again, as
// os.UserCacheDir gives it, from getenv's environment; "" when there is no
// home to have one in.
func cacheDir(goos string, getenv func(string) string) string {
	home := getenv("HOME")
	if goos != "darwin" {
		if d := getenv("XDG_CACHE_HOME"); filepath.IsAbs(d) {
			return d
		}
	}
	switch {
	case !filepath.IsAbs(home):
		return ""
	case goos == "darwin":
		return filepath.Join(home, "Library", "Caches")
	}
	return filepath.Join(home, ".cache")
}

// startWait is how long a program that opens pictures is given to fail:
// one that goes on longer is showing them (xdg-open may run the viewer
// itself), and is left to it.
const startWait = 5 * time.Second

// start runs a program that opens pictures, away from the terminal, and
// returns once it has ended or has gone on for startWait.
func start(ctx context.Context, env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Env = env
	var said tail
	cmd.Stdout, cmd.Stderr = &said, &said
	// (Whatever it leaves running may hold its output open.)
	cmd.WaitDelay = time.Second
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	t := time.NewTimer(startWait)
	defer t.Stop()
	select {
	case err := <-ended:
		if err == nil || errors.Is(err, exec.ErrWaitDelay) {
			return nil
		}
		if why := said.last(); why != "" {
			return fmt.Errorf("%s: %s", filepath.Base(name), why)
		}
		return fmt.Errorf("%s: %v", filepath.Base(name), err)
	case <-t.C:
	case <-ctx.Done():
	}
	return nil
}

// tail keeps the end of what a program says, from a character's start: its
// last words are why it failed.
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

// last is the last line that has words in it, or "".
func (t *tail) last() string {
	lines := bytes.Split(bytes.TrimSpace(t.b), []byte("\n"))
	l := strings.TrimSpace(string(lines[len(lines)-1]))
	if utf8.RuneCountInString(l) > 200 {
		l = string([]rune(l)[:200]) + "…"
	}
	return l
}

// Show keeps the pictures of b in a folder of their own and opens them
// together, and returns the files. What is no picture is left out, and the
// error says so; the others open all the same.
func (v *Viewer) Show(ctx context.Context, b Batch) ([]string, error) {
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	if err := os.MkdirAll(v.Dir, 0o700); err != nil {
		return nil, err
	}
	v.sweep(now())
	var left []string
	var dir string
	var files []string
	moves := false
	used := map[string]bool{}
	for _, p := range b.Pictures {
		ending, ok := Kind(p.Data)
		if !ok {
			left = append(left, ShownName(p.Name))
			continue
		}
		if dir == "" {
			// (Made for the person alone: 0700.)
			d, err := os.MkdirTemp(v.Dir, now().UTC().Format(stampForm)+"-*")
			if err != nil {
				return nil, err
			}
			dir = d
		}
		base := fileName(p.Name)
		name := base
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s %d", base, n)
		}
		used[strings.ToLower(name)] = true
		path := filepath.Join(dir, name+ending)
		if err := writeNew(path, p.Data); err != nil {
			return nil, err
		}
		files = append(files, path)
		moves = moves || Moves(p.Data)
	}
	var bad error
	if len(left) > 0 {
		bad = fmt.Errorf("%s: by what is in it %s, so it was not opened", strings.Join(left, ", "), NotTaken)
	}
	if len(files) == 0 {
		return nil, bad
	}
	open := files
	if v.Stills && moves {
		open = []string{filepath.Join(dir, pageName)}
		if err := writeNew(open[0], page(files)); err != nil {
			return files, errors.Join(err, bad)
		}
	}
	if err := v.Open(ctx, open, b.Front); err != nil {
		return files, errors.Join(err, bad)
	}
	return files, bad
}

// writeNew writes a file that was not there, for the person alone.
func writeNew(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// sweep takes away the folders of batches kept longer than a day.
func (v *Viewer) sweep(now time.Time) { sweepDir(v.Dir, now) }

// sweepDir takes away the folders in dir of batches kept longer than a day.
func sweepDir(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !folderName.MatchString(e.Name()) {
			continue
		}
		at, err := time.Parse(stampForm, e.Name()[:len(stampForm)])
		if err == nil && now.Sub(at) > kept {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

// mostShown is the longest name a picture's file is given, in characters.
const mostShown = 60

// fileName is a picture's name as the name of a file, without an ending:
// what a name may hold that a path, a shell or a person's eye could be led
// astray by is left out. A name's own picture ending goes too: the file
// gets the one that is true.
func fileName(name string) string {
	s := cleanName(name)
	for _, e := range []string{".png", ".jpg", ".jpeg", ".gif", ".webp"} {
		if len(s) > len(e) && strings.EqualFold(s[len(s)-len(e):], e) {
			s = s[:len(s)-len(e)]
			break
		}
	}
	if s = trimName(s); s == "" {
		return "picture"
	}
	return s
}

// cleanName is a name less what a path, a shell or a person's eye could be
// led astray by, its blanks made one.
func cleanName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == '/' || r == '\\' || r == ':':
			b.WriteByte('-')
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		case !unicode.IsPrint(r) || r == utf8.RuneError:
			// (Control characters, and those that turn the order text
			// is read in.)
		case strings.ContainsRune("*?\"'`<>|$&;", r):
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// trimName cuts a cleaned name to mostShown characters, and takes off the
// ends a file's name may not begin or end with.
func trimName(s string) string {
	if r := []rune(s); len(r) > mostShown {
		s = string(r[:mostShown])
	}
	// (A file that begins with a dot is hidden, and one that begins with a
	// dash reads as an option.)
	return strings.Trim(s, " .-")
}

// ShownName is a picture's name as a sentence may hold it: as its file is
// named, less the ending.
func ShownName(name string) string { return fileName(name) }
