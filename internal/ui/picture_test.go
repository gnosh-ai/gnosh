package ui

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// Ctrl+V puts the picture the session kept off the clipboard into the box
// as @image-N, and says why when there is none.
func TestCtrlVPastesAPicture(t *testing.T) {
	answers := []struct {
		name string
		err  error
	}{{"image-1", nil}, {"", app.ErrNoPicture}, {"image-2", nil}, {"", app.ErrClipboardFar}}
	n := 0
	g := newRig(t, 100, 24, text.NoColor, func(c *controls) {
		c.picture = func(context.Context) (string, error) {
			a := answers[min(n, len(answers)-1)]
			n++
			return a.name, a.err
		}
	})
	g.keys(`"what is in " <Ctrl+V>`)
	if got := g.box(); got != "what is in @image-1 " {
		t.Fatalf("the box holds %q", got)
	}
	g.liveHas("The picture goes with the prompt as @image-1.")
	g.keys(`<Ctrl+V>`)
	g.liveHas("The clipboard holds no picture.")
	if got := g.box(); got != "what is in @image-1 " {
		t.Errorf("a clipboard with no picture changed the box: %q", got)
	}
	// Right after a word, a space goes first: an @ glued to a word is no
	// mention, and the picture would not go.
	g.keys(`"and?" <Ctrl+V>`)
	if got := g.box(); got != "what is in @image-1 and? @image-2 " {
		t.Errorf("after a word the box holds %q", got)
	}
	// Over ssh the clipboard is the person's own machine's.
	g.keys(`<Ctrl+V>`)
	g.liveHas("Over ssh")
	// Without a clipboard to read.
	h := newRig(t, 100, 24, text.NoColor)
	h.keys(`<Ctrl+V>`)
	h.liveHas("finds no way to read this machine's clipboard")
}

// Picture files dragged into the terminal, which pastes their paths, are
// mentioned; a paste with anything else in it, and a shell line, are left
// as they are.
func TestDraggedPicturesAreMentioned(t *testing.T) {
	dir := t.TempDir()
	one := filepath.Join(dir, "shot one.png")
	two := filepath.Join(dir, "b.jpg")
	notes := filepath.Join(dir, "notes.txt")
	for _, p := range []string{one, two, notes} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paste := func(g *rig, text string) {
		t.Helper()
		g.keys(`<Paste ` + strconv.Quote(text) + `>`)
	}
	g := newRig(t, 100, 24, text.NoColor)
	paste(g, strings.ReplaceAll(one, " ", `\ `)+" "+two+" ")
	if got, want := g.box(), `@"`+one+`" @`+two+` `; got != want {
		t.Errorf("the box holds %q, want %q", got, want)
	}
	h := newRig(t, 100, 24, text.NoColor)
	paste(h, "file://"+strings.ReplaceAll(one, " ", "%20"))
	if got, want := h.box(), `@"`+one+`" `; got != want {
		t.Errorf("a file:// paste: %q, want %q", got, want)
	}
	for _, pasted := range []string{notes, one + " and more", filepath.Join(dir, "gone.png")} {
		k := newRig(t, 100, 24, text.NoColor)
		paste(k, pasted)
		if got := k.box(); got != pasted {
			t.Errorf("%q became %q", pasted, got)
		}
	}
	sh := newRig(t, 100, 24, text.NoColor)
	sh.keys(`"!open "`)
	paste(sh, two)
	if got := sh.box(); got != "!open "+two {
		t.Errorf("in a shell line: %q", got)
	}
	// A path a line, as some terminals drop several files; and after a
	// word, a space first.
	lines := newRig(t, 100, 24, text.NoColor)
	lines.keys(`"see"`)
	paste(lines, two+"\n"+strings.ReplaceAll(one, " ", `\ `)+"\n")
	if got, want := lines.box(), `see @`+two+` @"`+one+`" `; got != want {
		t.Errorf("paths a line: %q, want %q", got, want)
	}
	// No more than a prompt brings (10): eleven are left as they are.
	many := strings.TrimSpace(strings.Repeat(two+" ", 11))
	k := newRig(t, 100, 24, text.NoColor)
	paste(k, many)
	if got := k.box(); got != many {
		t.Errorf("eleven paths became %q", got)
	}
}

// Ctrl+V reads the clipboard away from the screen's loop; when the box
// has turned into a shell line meanwhile, the picture is kept and said,
// not put into the command.
func TestCtrlVReadsTheClipboardAside(t *testing.T) {
	g := newRig(t, 100, 24, text.NoColor, func(c *controls) {
		c.picture = func(context.Context) (string, error) { return "image-1", nil }
	})
	g.hold = true
	g.keys(`<Ctrl+V>`)
	g.keys(`<Ctrl+V>`)
	g.liveHas("The clipboard is still being read.")
	g.keys(`"!ls "`)
	g.release()
	g.liveHas("The picture is kept as @image-1: mention it in a prompt to send it.")
	if got := g.box(); got != "!ls " {
		t.Errorf("the mention went into a shell line: %q", got)
	}
}

// Over ssh Ctrl+V asks the person's own machine for its picture: the
// request goes to the terminal, a notice stands while the picture is
// waited for, and the picture that comes goes into the box as a pasted
// one does. A second Ctrl+V meanwhile says it still waits.
func TestCtrlVOverSSHAsksThePersonsMachine(t *testing.T) {
	name := strings.Repeat("a1", 16)
	req := app.PictureRequest{Seq: "\x1b]46674;picture;" + name + "\x1b\\", Name: name}
	var took []app.PictureRequest
	g := newRig(t, 100, 24, text.NoColor, func(c *controls) {
		c.picture = func(context.Context) (string, error) { return "", app.ErrClipboardFar }
		c.ask = func(context.Context) (app.PictureRequest, error) { return req, nil }
		c.take = func(ctx context.Context, r app.PictureRequest) (string, error) {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("the wait for the picture has no end")
			}
			took = append(took, r)
			return "image-1", nil
		}
	})
	g.hold = true
	g.keys(`"look at" <Ctrl+V>`)
	g.release()
	if len(g.requests) != 1 || g.requests[0] != req.Seq {
		t.Fatalf("the terminal was sent %q, want the request", g.requests)
	}
	g.liveHas("Asking the machine your terminal is on for the picture on its clipboard")
	g.keys(`<Ctrl+V>`)
	g.liveHas("Still waiting for the picture")
	if len(g.requests) != 1 {
		t.Errorf("a second Ctrl+V while waiting asked again: %q", g.requests)
	}
	g.release()
	if len(took) != 1 || took[0] != req {
		t.Errorf("waited for %+v, want the request", took)
	}
	if got := g.box(); got != "look at @image-1 " {
		t.Errorf("the box holds %q", got)
	}
	g.liveHas("The picture goes with the prompt as @image-1.")
	// The next Ctrl+V asks again.
	g.keys(`<Ctrl+V>`)
	g.release()
	if len(g.requests) != 2 {
		t.Errorf("the next Ctrl+V sent %q", g.requests)
	}
}

// Esc stops the wait for a picture from the person's own machine, and
// leaves what is typed, and a turn that runs, as they are; Esc again
// stops the turn. With no answer in time, the box says how pictures come
// over ssh.
func TestCtrlVOverSSHWaitStops(t *testing.T) {
	name := strings.Repeat("b2", 16)
	answer := func(c *controls) {
		c.picture = func(context.Context) (string, error) { return "", app.ErrClipboardFar }
		c.ask = func(context.Context) (app.PictureRequest, error) {
			return app.PictureRequest{Seq: "\x1b]46674;picture;" + name + "\x1b\\", Name: name}, nil
		}
		c.take = func(ctx context.Context, _ app.PictureRequest) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		}
	}
	g := newRig(t, 100, 24, text.NoColor, answer)
	g.ev(busy(), turnStart())
	g.hold = true
	g.keys(`"and this" <Ctrl+V>`)
	g.release()
	g.liveHas("Esc stops the wait.")
	g.keys(`<Esc>`)
	g.release()
	g.liveHas("Stopped waiting for the picture.")
	if got := g.box(); got != "and this" {
		t.Errorf("Esc changed the box: %q", got)
	}
	if g.c.stops != 0 {
		t.Errorf("Esc that stopped the wait stopped the turn too (%d)", g.c.stops)
	}
	g.keys(`<Esc>`)
	if g.c.stops != 1 {
		t.Errorf("Esc again did not stop the turn (%d)", g.c.stops)
	}

	// No answer in time.
	h := newRig(t, 100, 24, text.NoColor, func(c *controls) {
		answer(c)
		c.take = func(context.Context, app.PictureRequest) (string, error) { return "", app.ErrPictureNotCame }
	})
	h.keys(`<Ctrl+V>`)
	h.liveHas("No picture came from the machine your terminal is on.")
	if got := h.box(); got != "" {
		t.Errorf("with no picture the box holds %q", got)
	}
	// Where no request can be made, over ssh is said as before.
	k := newRig(t, 100, 24, text.NoColor, func(c *controls) {
		c.picture = func(context.Context) (string, error) { return "", app.ErrClipboardFar }
	})
	k.keys(`<Ctrl+V>`)
	k.liveHas("Over ssh")
	if len(k.requests) != 0 {
		t.Errorf("a request was sent with none made: %q", k.requests)
	}
}
