package app

import (
	"context"
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/clipboard"
	"github.com/gnosh-ai/gnosh/internal/term"
)

// Ctrl+V's picture: a clipboard tool on the PATH (a stand-in for xclip
// here) hands out a PNG, the session keeps it as image-1 in its folder,
// and a prompt that mentions @image-1 sends it as the picture. The next
// one is image-2; with no display there is no clipboard to read.
func TestPastePicture(t *testing.T) {
	w := apptest.NewWorld(t, apptest.Reply{Text: "A dot."})
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	pic := w.Write("../clip/pic.png", string(png))
	w.Script("../fakebin/xclip", "cat "+pic)
	w.PathFirst = append(w.PathFirst, filepath.Dir(w.Path("../fakebin/xclip")))
	type paster interface {
		PastePicture(ctx context.Context) (string, error)
	}
	var kept string
	attach(t, w, func(o *Options) { o.Environ = append(o.Environ, "DISPLAY=:0") }, func(ctx context.Context, c SessionControls, f *scripted) int {
		pp, ok := c.(paster)
		if !ok {
			t.Error("the session's controls take no picture")
			return 1
		}
		name, err := pp.PastePicture(ctx)
		if err != nil || name != "image-1" {
			t.Errorf("PastePicture = %q, %v", name, err)
			return 1
		}
		if name, err = pp.PastePicture(ctx); err != nil || name != "image-2" {
			t.Errorf("the second PastePicture = %q, %v", name, err)
		}
		kept = c.(*controls).cur().pastedPicture("image-1")
		if _, err := c.Submit(agent.Prompt{Text: "what is in @image-1?"}); err != nil {
			t.Errorf("Submit: %v", err)
			return 1
		}
		find(f, "the turn's end", func(e *agent.TurnEndEvent) bool { return true })
		return 0
	})
	if data, err := os.ReadFile(kept); err != nil || string(data) != string(png) {
		t.Errorf("the kept picture %s: %v", kept, err)
	}
	body := string(w.Model.Requests()[0].Body)
	has(t, "the request", body, "image/png", "iVBORw0KGgo")

	// No display, no clipboard.
	v := apptest.NewWorld(t)
	attach(t, v, nil, func(ctx context.Context, c SessionControls, f *scripted) int {
		if _, err := c.(paster).PastePicture(ctx); !errors.Is(err, ErrNoClipboard) {
			t.Errorf("with no display: %v, want ErrNoClipboard", err)
		}
		return 0
	})
}

// Over ssh Ctrl+V asks the person's own machine for its picture: the
// request names the picture with 32 hexadecimal digits, and the picture
// gnosh ssh's login writes to ~/.gnosh/incoming/<name>.png is kept as a
// pasted one is, and taken away from there. Inside tmux the request is
// wrapped for tmux's passthrough, which gnosh turns on for its own pane.
// Nothing that is not the request's picture is taken: another request's,
// one that is no PNG, one too large, a link; and a request with no answer
// ends at its deadline, or when the person stops it.
func TestPictureFromThePersonsMachine(t *testing.T) {
	w := apptest.NewWorld(t)
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	tmuxLog := filepath.Join(w.Root, "tmux.log")
	w.Script("../fakebin/tmux", `echo "$*" >> `+tmuxLog)
	w.PathFirst = append(w.PathFirst, filepath.Dir(w.Path("../fakebin/tmux")))
	incoming := filepath.Join(w.Home, ".gnosh", "incoming")
	type far interface {
		PastePicture(ctx context.Context) (string, error)
		AskPicture(ctx context.Context) (PictureRequest, error)
		TakePicture(ctx context.Context, req PictureRequest) (string, error)
	}
	drop := func(name string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(incoming, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(incoming, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ssh := func(o *Options) {
		o.Environ = append(o.Environ, "SSH_CONNECTION=203.0.113.5 50000 203.0.113.6 22", "TMUX=/tmp/tmux-0/default,1,0", "TMUX_PANE=%3")
	}
	attach(t, w, ssh, func(ctx context.Context, c SessionControls, f *scripted) int {
		p, ok := c.(far)
		if !ok {
			t.Error("the session's controls ask no machine for a picture")
			return 1
		}
		if _, err := p.PastePicture(ctx); !errors.Is(err, ErrClipboardFar) {
			t.Errorf("over ssh PastePicture says %v, want ErrClipboardFar", err)
		}
		req, err := p.AskPicture(ctx)
		if err != nil || !pictureRequestName.MatchString(req.Name) {
			t.Fatalf("AskPicture = %+v, %v", req, err)
		}
		if want := term.TmuxWrap(term.PictureAsk(req.Name)); req.Seq != want {
			t.Errorf("the request in tmux is %q, want %q", req.Seq, want)
		}
		if log, _ := os.ReadFile(tmuxLog); string(log) != "set-option -p -t %3 allow-passthrough on\n" {
			t.Errorf("tmux was run with %q, want passthrough on for gnosh's pane", log)
		}
		other, _ := p.AskPicture(ctx)
		if other.Name == req.Name {
			t.Error("two requests have one name")
		}

		// Another request's picture is not this one's; this one's comes a
		// while after the request.
		drop(other.Name+".png", png)
		go func() {
			time.Sleep(300 * time.Millisecond)
			drop("."+req.Name+".part", png[:10])
			drop(req.Name+".png", png)
		}()
		wait, cancel := context.WithTimeout(ctx, 20*time.Second)
		name, err := p.TakePicture(wait, req)
		cancel()
		if err != nil || name != "image-1" {
			t.Fatalf("TakePicture = %q, %v", name, err)
		}
		kept := c.(*controls).cur().pastedPicture("image-1")
		if data, err := os.ReadFile(kept); err != nil || string(data) != string(png) {
			t.Errorf("the kept picture %s: %v", kept, err)
		}
		if _, err := os.Lstat(filepath.Join(incoming, req.Name+".png")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("the picture is still in incoming: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(incoming, other.Name+".png")); err != nil {
			t.Errorf("another request's picture was touched: %v", err)
		}

		// No answer: the deadline says so; a stop is a stop.
		none, _ := p.AskPicture(ctx)
		short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		_, err = p.TakePicture(short, none)
		cancel()
		if !errors.Is(err, ErrPictureNotCame) {
			t.Errorf("with no answer: %v, want ErrPictureNotCame", err)
		}
		stopped, stop := context.WithCancel(ctx)
		go func() { time.Sleep(100 * time.Millisecond); stop() }()
		if _, err = p.TakePicture(stopped, none); !errors.Is(err, context.Canceled) {
			t.Errorf("stopped: %v, want context.Canceled", err)
		}

		// What is no picture, or too large, or a link, is said and gone.
		for _, c := range []struct {
			what string
			make func(name string)
			want string
		}{
			{"no PNG", func(n string) { drop(n+".png", []byte("GIF89a....")) }, "holds no picture"},
			{"too large", func(n string) {
				drop(n+".png", png)
				if err := os.Truncate(filepath.Join(incoming, n+".png"), clipboard.PictureMost+1); err != nil {
					t.Fatal(err)
				}
			}, "larger than"},
			{"a link", func(n string) {
				if err := os.Symlink(kept, filepath.Join(incoming, n+".png")); err != nil {
					t.Fatal(err)
				}
			}, "not a file"},
		} {
			r, _ := p.AskPicture(ctx)
			c.make(r.Name)
			wait, cancel := context.WithTimeout(ctx, 10*time.Second)
			_, err := p.TakePicture(wait, r)
			cancel()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: %v, want %q", c.what, err, c.want)
			}
			if _, err := os.Lstat(filepath.Join(incoming, r.Name+".png")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s was left in incoming: %v", c.what, err)
			}
		}
		if _, err := p.TakePicture(ctx, PictureRequest{Name: "../../.ssh/id"}); err == nil {
			t.Error("a request named outside incoming was waited for")
		}
		return 0
	})
}

// What came for a request nobody waits for any more goes after ten
// minutes; what is newer, and what is not gnosh ssh's, stays.
func TestSweepIncoming(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := now.Add(-incomingKept - time.Minute)
	name := strings.Repeat("ab", 16)
	files := map[string]time.Time{
		name + ".png":                     old,
		"." + name + ".part":              old,
		strings.Repeat("cd", 16) + ".png": now,
		"notes.txt":                       old,
		"." + name + ".png":               old,
	}
	for f, at := range files {
		p := filepath.Join(dir, f)
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	sweepIncoming(dir, now)
	var left []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	want := []string{"." + name + ".png", strings.Repeat("cd", 16) + ".png", "notes.txt"}
	if !slices.Equal(left, want) {
		t.Errorf("left %q, want %q", left, want)
	}
	sweepIncoming(filepath.Join(dir, "none"), now) // (a folder that is not there)
}
