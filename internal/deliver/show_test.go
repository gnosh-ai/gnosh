package deliver

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/app/apptest"
	"github.com/gnosh-ai/gnosh/internal/picture"
)

// These tests join the Deliver tool and the Read tool to what the session
// does with their pictures (internal/app's show.go): what goes to the
// person's own machine as a turn of theirs ends, and what /show opens.

// overSSH is a person who came over ssh.
const overSSH = "SSH_CONNECTION=203.0.113.5 50000 203.0.113.6 22"

// square is a PNG of n by n pixels in one shade, so that two differ.
func square(t *testing.T, n int, shade uint8) string {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, n, n))
	for i := range img.Pix {
		img.Pix[i] = shade
	}
	img.SetGray(0, 0, color.Gray{Y: 255 - shade})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// pieceForm is a sequence that carries a piece of pictures ("show") or of
// files of text ("text"), as it reaches the terminal.
var pieceForm = regexp.MustCompile("^\x1b\\]46674;(show|text);([0-9a-f]{32});[0-9]+;[0-9]+;([A-Za-z0-9+/=]+)\x1b\\\\")

// arrives is the batch of pictures that comes out at the other end of a
// show's pieces: tmux's wrapping taken off, as tmux takes it off, when
// inTmux says it is there.
func arrives(t *testing.T, show *app.PictureShow, inTmux bool) picture.Batch {
	t.Helper()
	return arrivals(t, show, inTmux, "show")
}

// arrivesText is the batch of files of text that comes out so.
func arrivesText(t *testing.T, show *app.PictureShow, inTmux bool) picture.Batch {
	t.Helper()
	return arrivals(t, show, inTmux, "text")
}

// arrivals is the batch of the kind given ("show" or "text") that comes out
// at the other end of a show's pieces, of which each batch is whole and of
// one kind, and those of the same kind one batch.
func arrivals(t *testing.T, show *app.PictureShow, inTmux bool, kind string) picture.Batch {
	t.Helper()
	payloads := sent(t, show, inTmux)
	payload, ok := payloads[kind]
	if !ok {
		t.Fatalf("no batch of %s was sent, but of %d kinds", kind, len(payloads))
	}
	b, err := picture.Decode(payload)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// sent is what a show's pieces carry, by kind ("show" or "text").
func sent(t *testing.T, show *app.PictureShow, inTmux bool) map[string][]byte {
	t.Helper()
	if show == nil || len(show.Pieces) == 0 {
		t.Fatalf("nothing was sent: %+v", show)
	}
	stream := strings.Join(show.Pieces, "")
	if inTmux {
		if n := strings.Count(stream, "\x1bPtmux;\x1b\x1b]46674;"); n == 0 {
			t.Fatalf("in tmux the pieces are not wrapped for it: %.80q", stream)
		}
		stream = strings.ReplaceAll(strings.ReplaceAll(stream, "\x1bPtmux;", ""), "\x1b\x1b\\\x1b\\", "\x1b\\")
		stream = strings.ReplaceAll(stream, "\x1b\x1b", "\x1b")
	}
	payloads := map[string][]byte{}
	last := ""
	for stream != "" {
		m := pieceForm.FindStringSubmatch(stream)
		if m == nil {
			t.Fatalf("not a piece of pictures or text: %.80q", stream)
		}
		if _, ok := payloads[m[1]]; ok && m[1] != last {
			t.Fatalf("the pieces of the %s batch are not together", m[1])
		}
		data, err := base64.StdEncoding.DecodeString(m[3])
		if err != nil {
			t.Fatal(err)
		}
		payloads[m[1]], stream, last = append(payloads[m[1]], data...), stream[len(m[0]):], m[1]
	}
	return payloads
}

// names are the names of a batch's pictures.
func names(b picture.Batch) []string {
	var out []string
	for _, p := range b.Pictures {
		out = append(out, p.Name)
	}
	return out
}

// lastTurn is the id of the turn that ended last.
func (f *front) lastTurn() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, ev := range slices.Backward(f.events) {
		if e, ok := ev.(*agent.TurnEndEvent); ok {
			return e.Result.Turn
		}
	}
	return ""
}

// attachWith is attach with more in the environment.
func (w *world) attachWith(env []string, run func(ctx context.Context, c app.SessionControls, f *front) int, args ...string) (*front, result) {
	w.t.Helper()
	f := &front{t: w.t, run: run, answer: yes}
	o := w.options(args...)
	o.Environ = append(o.Environ, env...)
	o.StdinIsTerminal, o.StdoutIsTerminal = true, true
	o.Signals = make(chan os.Signal, 4)
	o.Interactive = func(app.FrontendInfo) app.Frontend { return f }
	return f, w.runWith(o)
}

// read is a scripted reply that reads files, one call each.
func read(id string, paths ...string) apptest.Reply {
	var r apptest.Reply
	for i, p := range paths {
		r.Calls = append(r.Calls, call(id+string(rune('a'+i)), "Read", map[string]any{"file_path": p}))
	}
	return r
}

// The pictures a turn delivered go to the machine the person's terminal is
// on, whole and under their labels, and nothing else it delivered does. A
// version delivered again in the turn is the one that goes. The model is
// told what becomes of a picture, the person which went and who opens them;
// with the option off, and for a person at the machine itself, nothing goes
// by itself.
func TestATurnsPicturesAreSent(t *testing.T) {
	w := newWorld(t)
	chart, photo, second := square(t, 30, 10), square(t, 40, 90), square(t, 50, 200)
	w.Write("chart.png", chart)
	w.Write("photo.png", photo)
	w.Write("second.png", second)
	w.Write("data.bin", "\x00\x01data")
	replies := func() []apptest.Reply {
		return []apptest.Reply{
			{Calls: []apptest.Call{
				call("1", "Deliver", map[string]any{"label": "the chart", "target": "photo.png"}),
				call("2", "Deliver", map[string]any{"label": "the data", "target": "data.bin"}),
				call("3", "Deliver", map[string]any{"label": "the photo", "target": "second.png"}),
				call("4", "Deliver", map[string]any{"label": "The  chart", "target": "chart.png"}),
				call("5", "Deliver", map[string]any{"label": "a page", "target": "https://example.com/a.png"}),
			}},
			says("There they are."), says("Nothing more."),
		}
	}
	w.Model.Add(replies()...)
	f, r := w.attachWith([]string{overSSH}, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "show me the pictures")
		turn := f.lastTurn()
		show, err := c.ShowTurn(ctx, turn, true)
		if err != nil {
			t.Fatal(err)
		}
		b := arrives(t, show, false)
		if got := names(b); !slices.Equal(got, []string{"the photo", "The chart"}) || !b.Front {
			t.Errorf("sent were %q, front %v", got, b.Front)
		} else if string(b.Pictures[0].Data) != second || string(b.Pictures[1].Data) != chart {
			t.Error("a picture is not the file that was delivered")
		}
		if want := "Sent to the machine your terminal is on, where gnosh ssh opens them: the photo and The chart. /show sends them again."; show.Said != want {
			t.Errorf("the person is told %q, want %q", show.Said, want)
		}
		if show, err = c.ShowTurn(ctx, turn, false); err != nil || arrives(t, show, false).Front {
			t.Errorf("for a person who is elsewhere they open in front (%v)", err)
		}
		// A turn that delivered none sends none.
		f.say(ctx, c, "anything else?")
		if show, err := c.ShowTurn(ctx, f.lastTurn(), true); show != nil || err != nil {
			t.Errorf("a turn with no picture sends %+v, %v", show, err)
		}
		// With the option off none goes by itself, and /show still sends.
		if _, err := c.Command(ctx, "/config showPictures=false"); err != nil {
			t.Fatal(err)
		}
		if show, err := c.ShowTurn(ctx, turn, true); show != nil || err != nil {
			t.Errorf("with the option off: %+v, %v", show, err)
		}
		if res, err := c.Command(ctx, "/show"); err != nil || len(arrives(t, res.Show, false).Pictures) != 2 {
			t.Errorf("with the option off /show says %q, %v", res.Text, err)
		}
		return 0
	})
	r.wantCode(t, 0)
	opens := "It is a picture, so it is also sent to the user's own machine when this turn ends, if they began it, and opens there"
	for i, want := range []bool{true, false, true, true, false} {
		e := f.ends()[i]
		if got := strings.Contains(text(e), opens); got != want {
			t.Errorf("call %d: the model is told that it opens: %v, want %v\n%s", i+1, got, want, text(e))
		}
		if got, _ := e.Result.Meta[app.MetaOpens].(bool); got != want {
			t.Errorf("call %d: the interface is told that it opens: %v, want %v", i+1, got, want)
		}
	}

	// At the machine itself.
	w.Model.Add(replies()...)
	f, r = w.attachWith(nil, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "show me the pictures")
		if show, err := c.ShowTurn(ctx, f.lastTurn(), true); show != nil || err != nil {
			t.Errorf("at the machine itself: %+v, %v", show, err)
		}
		return 0
	})
	r.wantCode(t, 0)
	if strings.Contains(text(f.ends()[0]), "sent to the user's own machine") {
		t.Errorf("at the machine itself the model is told: %s", text(f.ends()[0]))
	}
}

// The files of text a turn delivered go too, whole and under their labels,
// in a batch of their own beside the pictures', to open with the person's
// editor of text: a script whose address they cannot reach (item 485). One
// too large, and what is no text, stay at their addresses. The model is told
// what becomes of it; the showText option turns it off alone, and /show
// still sends it.
func TestATurnsTextIsSent(t *testing.T) {
	w := newWorld(t)
	script, chart := "import sys\nprint(sys.argv)\n", square(t, 30, 10)
	w.Write("fetch.py", script)
	w.Write("chart.png", chart)
	w.Write("big.log", strings.Repeat("x\n", picture.MostText/2+1))
	w.Write("data.bin", "\x00\x01data")
	w.Model.Add(apptest.Reply{Calls: []apptest.Call{
		call("1", "Deliver", map[string]any{"label": "the script", "target": "fetch.py"}),
		call("2", "Deliver", map[string]any{"label": "the chart", "target": "chart.png"}),
		call("3", "Deliver", map[string]any{"label": "the log", "target": "big.log"}),
		call("4", "Deliver", map[string]any{"label": "the data", "target": "data.bin"}),
	}}, says("There they are."))
	f, r := w.attachWith([]string{overSSH}, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "write me a script")
		turn := f.lastTurn()
		show, err := c.ShowTurn(ctx, turn, true)
		if err != nil {
			t.Fatal(err)
		}
		if b := arrivesText(t, show, false); !slices.Equal(names(b), []string{"the script"}) || string(b.Pictures[0].Data) != script || !b.Front {
			t.Errorf("sent as text were %q, front %v", names(b), b.Front)
		}
		if b := arrives(t, show, false); !slices.Equal(names(b), []string{"the chart"}) {
			t.Errorf("sent as pictures were %q", names(b))
		}
		if want := "Sent to the machine your terminal is on, where gnosh ssh opens them: the script and the chart. /show sends them again."; show.Said != want {
			t.Errorf("the person is told %q, want %q", show.Said, want)
		}
		// With showText off the picture goes alone, and /show still sends
		// the script.
		if _, err := c.Command(ctx, "/config showText=false"); err != nil {
			t.Fatal(err)
		}
		show, err = c.ShowTurn(ctx, turn, true)
		if err != nil {
			t.Fatal(err)
		}
		if kinds := sent(t, show, false); len(kinds) != 1 || kinds["show"] == nil {
			t.Errorf("with showText off %d kinds were sent", len(kinds))
		}
		res, err := c.Command(ctx, "/show the script")
		if err != nil || string(arrivesText(t, res.Show, false).Pictures[0].Data) != script {
			t.Errorf("/show the script says %q, %v", res.Text, err)
		}
		has(t, "/show the script", res.Text, "Sent to the machine your terminal is on: the script.", `"Pictures and text over ssh"`)
		if _, err := c.Command(ctx, "/config showPictures=false"); err != nil {
			t.Fatal(err)
		}
		if show, err := c.ShowTurn(ctx, turn, true); show != nil || err != nil {
			t.Errorf("with both options off: %+v, %v", show, err)
		}
		return 0
	})
	r.wantCode(t, 0)
	const textOpens = "It is text, so it is also sent to the user's own machine when this turn ends, if they began it, and opens there in their text editor"
	for i, want := range []bool{true, false, false, false} {
		e := f.ends()[i]
		if got := strings.Contains(text(e), textOpens); got != want {
			t.Errorf("call %d: the model is told that it opens as text: %v, want %v\n%s", i+1, got, want, text(e))
		}
		if got, _ := e.Result.Meta[app.MetaOpens].(bool); got != (i < 2) {
			t.Errorf("call %d: the interface is told that it opens: %v", i+1, got)
		}
	}
}

// /show alone sends what the last turn that delivered something delivered,
// a file of text as much as a picture; /show all sends both kinds.
func TestShowAfterATurnOfText(t *testing.T) {
	w := newWorld(t,
		deliver("1", map[string]any{"label": "the chart", "target": "chart.png"}), says("A chart."),
		deliver("2", map[string]any{"label": "the script", "target": "fetch.py"}), says("A script."),
	)
	chart, script := square(t, 30, 10), "print('hi')\n"
	w.Write("chart.png", chart)
	w.Write("fetch.py", script)
	_, r := w.attachWith([]string{overSSH}, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "draw a chart")
		f.say(ctx, c, "write a script")
		res, err := c.Command(ctx, "/show")
		if err != nil {
			t.Fatal(err)
		}
		if kinds := sent(t, res.Show, false); len(kinds) != 1 || kinds["text"] == nil {
			t.Errorf("/show after a turn of text sends %d kinds", len(kinds))
		} else if b := arrivesText(t, res.Show, false); string(b.Pictures[0].Data) != script {
			t.Errorf("/show sends %q", names(b))
		}
		res, err = c.Command(ctx, "/show all")
		if err != nil {
			t.Fatal(err)
		}
		if b := arrives(t, res.Show, false); !slices.Equal(names(b), []string{"the chart"}) {
			t.Errorf("/show all sends pictures %q", names(b))
		}
		if b := arrivesText(t, res.Show, false); !slices.Equal(names(b), []string{"the script"}) {
			t.Errorf("/show all sends text %q", names(b))
		}
		has(t, "/show all", res.Text, "Sent to the machine your terminal is on: the chart and the script.")
		return 0
	})
	r.wantCode(t, 0)
}

// A picture delivered from another machine goes as gnosh's copy of it
// here, also in a session that is opened again.
func TestAHostsPictureIsSent(t *testing.T) {
	w := newWorld(t, deliver("1", map[string]any{"label": "a render", "target": "renders/frame.png", "host": "render"}), says("Done."))
	far := w.FarMachine()
	w.Settings(`{"options": {"deliverablesServer": "127.0.0.1:0"}, "hosts": {"render": {"ssh": "root@203.0.113.7"}}}`)
	frame := square(t, 25, 77)
	if err := os.MkdirAll(filepath.Join(far.Home, "renders"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(far.Home, "renders", "frame.png"), []byte(frame), 0o644); err != nil {
		t.Fatal(err)
	}
	_, r := w.attachWith([]string{overSSH}, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "render a frame")
		show, err := c.ShowTurn(ctx, f.lastTurn(), true)
		if err != nil {
			t.Fatal(err)
		}
		if b := arrives(t, show, false); len(b.Pictures) != 1 || b.Pictures[0].Name != "a render" || string(b.Pictures[0].Data) != frame {
			t.Errorf("sent were %q", names(b))
		}
		return 0
	})
	r.wantCode(t, 0)
	_, r = w.attachWith([]string{overSSH}, func(ctx context.Context, c app.SessionControls, f *front) int {
		res, err := c.Command(ctx, "/show a  RENDER")
		if err != nil {
			t.Fatalf("/show in the session opened again: %v", err)
		}
		if b := arrives(t, res.Show, false); string(b.Pictures[0].Data) != frame {
			t.Error("/show sends something else than the picture")
		}
		return 0
	}, "-c")
	r.wantCode(t, 0)
}

// /show opens the pictures of the last turn that delivered any, and says
// when the model has looked at others since; all opens the newest of both
// kinds, in order; and a label, a path or a file's name opens that one.
// What it cannot open it says.
func TestShowChoosesPictures(t *testing.T) {
	w := newWorld(t)
	file := map[string]string{"a.png": square(t, 20, 1), "shots/b.png": square(t, 21, 2), "c.png": square(t, 22, 3), "chart.png": square(t, 23, 4), "never.png": square(t, 24, 5)}
	for name, data := range file {
		w.Write(name, data)
	}
	w.Write("notes.txt", "words\n")
	w.Write("blob.bin", "a\x00b")
	w.Write("broken.png", "\x89PNG\r\n\x1a\nand then words")
	w.Model.Add(
		read("1", "a.png"), says("One."),
		read("2", "a.png", "shots/b.png"), says("Two."),
		deliver("3", map[string]any{"label": "The Chart", "target": "chart.png"}), says("Three."),
		read("4", "c.png", "chart.png"), deliver("5", map[string]any{"label": "a video"}), says("Four."),
	)
	_, r := w.attachWith([]string{overSSH}, func(ctx context.Context, c app.SessionControls, f *front) int {
		show := func(line string) (picture.Batch, string) {
			t.Helper()
			res, err := c.Command(ctx, line)
			if err != nil {
				t.Errorf("%s: %v", line, err)
				return picture.Batch{}, ""
			}
			return arrives(t, res.Show, false), res.Text
		}
		refused := func(line string, words ...string) {
			t.Helper()
			res, err := c.Command(ctx, line)
			if err == nil || res.Show != nil {
				t.Errorf("%s: %q, and not refused", line, res.Text)
				return
			}
			has(t, line, err.Error(), words...)
		}
		refused("/show", "there is no picture or text file in this session")
		refused("/show all", "there is no picture or text file in this session")
		f.say(ctx, c, "look at one")
		f.say(ctx, c, "look at two")
		// Nothing delivered yet: what the model looked at last.
		b, said := show("/show")
		if got := names(b); !slices.Equal(got, []string{"a.png", "b.png"}) || !b.Front || string(b.Pictures[1].Data) != file["shots/b.png"] {
			t.Errorf("/show before any was delivered sends %q", got)
		}
		has(t, "/show", said, "Sent to the machine your terminal is on: a.png and b.png. gnosh ssh there opens them.", "too old for it")
		f.say(ctx, c, "make a chart")
		if b, said = show("/show"); !slices.Equal(names(b), []string{"The Chart"}) || strings.Contains(said, "since") {
			t.Errorf("/show after a delivery sends %q and says %q", names(b), said)
		}
		f.say(ctx, c, "look at another")
		if b, said = show("/show"); !slices.Equal(names(b), []string{"The Chart"}) {
			t.Errorf("/show a turn after the delivery sends %q", names(b))
		}
		has(t, "/show", said, "The model has looked at 1 picture since: /show all has it too.")
		if b, _ = show("/show ALL"); !slices.Equal(names(b), []string{"a.png", "b.png", "The Chart", "c.png"}) {
			t.Errorf("/show all sends %q", names(b))
		}
		for line, want := range map[string]string{
			"/show the chart":   "chart.png",
			"/show shots/b.png": "shots/b.png",
			"/show b.png":       "shots/b.png",
			"/show never.png":   "never.png",
			"/show @never.png":  "never.png",
			`/show "` + filepath.Join(w.Dir, "c.png") + `"`: "c.png",
		} {
			if b, _ := show(line); len(b.Pictures) != 1 || string(b.Pictures[0].Data) != file[want] {
				t.Errorf("%s sends %q, want %s", line, names(b), want)
			}
		}
		// A file of text by its path opens as one.
		if res, err := c.Command(ctx, "/show notes.txt"); err != nil || string(arrivesText(t, res.Show, false).Pictures[0].Data) != "words\n" {
			t.Errorf("/show notes.txt says %q, %v", res.Text, err)
		}
		refused("/show blob.bin", "blob.bin (it is no PNG, JPEG, GIF or WebP picture, and no text of at most 1 MiB)")
		refused("/show broken.png", "broken.png (it is no PNG, JPEG, GIF or WebP picture, or one of more than 268 million pixels)")
		refused("/show a video", `"a video" is not there yet: it is pending`)
		refused("/show nothing.png", "there is no picture or text file nothing.png", filepath.Join(w.Dir, "nothing.png"))
		// Its file is gone.
		if err := os.Remove(filepath.Join(w.Dir, "chart.png")); err != nil {
			t.Fatal(err)
		}
		refused("/show the chart", "The Chart (its file is gone)")
		return 0
	})
	r.wantCode(t, 0)
}

// In tmux the pieces are wrapped for its passthrough, which is turned on
// for gnosh's pane; it is tmux that says whether the person came over ssh;
// and with nobody looking at the pane nothing is written, since tmux would
// drop it, and that is said.
func TestPicturesThroughTmux(t *testing.T) {
	w := newWorld(t, deliver("1", map[string]any{"label": "chart", "target": "chart.png"}), says("Done."))
	chart := square(t, 30, 10)
	w.Write("chart.png", chart)
	said := filepath.Join(w.Root, "tmux.said")
	log := filepath.Join(w.Root, "tmux.log")
	w.Script("../fakebin/tmux", `echo "$*" >> `+log+`
case "$1" in
show-environment) sed -n 1p `+said+` ;;
display-message) sed -n 2p `+said+` ;;
esac`)
	w.PathFirst = append(w.PathFirst, filepath.Dir(w.Path("../fakebin/tmux")))
	tmux := func(ssh, seen string) {
		if err := os.WriteFile(said, []byte(ssh+"\n"+seen+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tmux(overSSH, "1 1")
	// (The pane was made at the machine itself: its environment knows no
	// ssh.)
	_, r := w.attachWith([]string{"TMUX=/tmp/tmux-0/default,1,0", "TMUX_PANE=%3"}, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "make a chart")
		turn := f.lastTurn()
		show, err := c.ShowTurn(ctx, turn, true)
		if err != nil {
			t.Fatal(err)
		}
		if b := arrives(t, show, true); len(b.Pictures) != 1 || string(b.Pictures[0].Data) != chart {
			t.Errorf("sent were %q", names(b))
		}
		if b, _ := os.ReadFile(log); !strings.Contains(string(b), "set-option -p -t %3 allow-passthrough on\n") {
			t.Errorf("tmux was run with %q", b)
		}
		for _, seen := range []string{"0 1", "1 0"} {
			tmux(overSSH, seen)
			show, err := c.ShowTurn(ctx, turn, true)
			if err != nil || show == nil || len(show.Pieces) != 0 {
				t.Fatalf("with nobody looking (%s): %+v, %v", seen, show, err)
			}
			has(t, "with nobody looking", show.Said, "was not sent to your machine", "/show sends it")
		}
		tmux("-SSH_CONNECTION", "1 1")
		if show, err := c.ShowTurn(ctx, turn, true); show != nil || err != nil {
			t.Errorf("for a person at the machine itself: %+v, %v", show, err)
		}
		return 0
	})
	r.wantCode(t, 0)
}

// Where the person sits at the machine, /show opens the pictures with its
// own program, kept in a folder of gnosh's; a file of text it opens on macOS
// alone, and elsewhere says where it is; and where it has no desktop it says
// where they are.
func TestShowAtTheMachineItself(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the stand-in is xdg-open")
	}
	w := newWorld(t, read("1", "a.png", "b.png"), says("Two."))
	a := square(t, 20, 1)
	w.Write("a.png", a)
	w.Write("b.png", square(t, 21, 2))
	w.Write("fetch.py", "print('hi')\n")
	log := filepath.Join(w.Root, "opened")
	w.Script("../fakebin/xdg-open", `echo "$*" >> `+log)
	w.PathFirst = append(w.PathFirst, filepath.Dir(w.Path("../fakebin/xdg-open")))
	_, r := w.attachWith([]string{"DISPLAY=:0"}, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "look at two")
		res, err := c.Command(ctx, "/show")
		if err != nil || res.Show != nil || res.Text != "Opened a.png and b.png." {
			t.Errorf("/show says %q, %v, and sends %+v", res.Text, err, res.Show)
		}
		dir := strings.TrimSpace(w.Read(log))
		if got, _ := os.ReadFile(filepath.Join(dir, "a.png")); string(got) != a || !strings.HasPrefix(dir, filepath.Join(w.Home, ".cache", "gnosh", "pictures")) {
			t.Errorf("opened was %s, where a.png holds %d bytes", dir, len(got))
		}
		if err := os.Remove(log); err != nil {
			t.Fatal(err)
		}
		res, err = c.Command(ctx, "/show fetch.py")
		if want := "Text files open on macOS alone. It is here:\n" + filepath.Join(w.Dir, "fetch.py"); err != nil || res.Show != nil || res.Text != want {
			t.Errorf("/show fetch.py says %q, %v, and sends %+v", res.Text, err, res.Show)
		}
		if _, err := os.Stat(log); err == nil {
			t.Errorf("xdg-open was run for a file of text: %q", w.Read(log))
		}
		return 0
	})
	r.wantCode(t, 0)

	_, r = w.attachWith(nil, func(ctx context.Context, c app.SessionControls, f *front) int {
		res, err := c.Command(ctx, "/show a.png")
		if err != nil || res.Text != "This machine has no desktop to open a picture on. It is here:\n"+filepath.Join(w.Dir, "a.png") {
			t.Errorf("with no desktop /show says %q, %v", res.Text, err)
		}
		return 0
	}, "-c")
	r.wantCode(t, 0)
}

// With the first picture it reads in a run of the program the model is told
// that the person does not see it, and how to show them one: once, in the
// session a person attends, and that it opens on their machine only where
// it does. Neither the system prompt nor a tool's text says it.
func TestTheModelIsToldHowToShowAPicture(t *testing.T) {
	const line = "The user does not see a picture you read."
	told := func(w *world) (count int, last string) {
		reqs := w.Model.Requests()
		last = string(reqs[len(reqs)-1].Body)
		return strings.Count(last, line), last
	}
	for _, c := range []struct {
		what  string
		env   []string
		opens bool
	}{{"over ssh", []string{overSSH}, true}, {"at the machine itself", nil, false}} {
		w := newWorld(t, read("1", "notes.txt"), read("2", "a.png", "b.png"), read("3", "a.png"), says("Seen."), says("Yes."))
		w.Write("a.png", square(t, 20, 1))
		w.Write("b.png", square(t, 21, 2))
		w.Write("notes.txt", "words\n")
		_, r := w.attachWith(c.env, func(ctx context.Context, cs app.SessionControls, f *front) int {
			f.say(ctx, cs, "look")
			f.say(ctx, cs, "again?")
			return 0
		})
		r.wantCode(t, 0)
		n, body := told(w)
		if n != 1 {
			t.Errorf("%s the model is told %d times, want once", c.what, n)
		}
		if got := strings.Contains(body, "it is sent to their own machine and opens there"); got != c.opens {
			t.Errorf("%s it is told that a picture opens there: %v", c.what, got)
		}
		first := string(w.Model.Requests()[0].Body)
		if strings.Contains(first, line) || strings.Contains(string(w.Model.Requests()[1].Body), line) {
			t.Errorf("%s it is told before it read a picture", c.what)
		}
	}
	// A run has nobody to show a picture to.
	w := newWorld(t, read("1", "a.png"), says("Seen."))
	w.Write("a.png", square(t, 20, 1))
	w.run("-p", "look at a.png").wantCode(t, 0)
	if n, _ := told(w); n != 0 {
		t.Errorf("a run is told %d times", n)
	}
}

// walking is a GIF of n frames of noise, w by h, that no encoder makes small.
func walking(t *testing.T, n, w, h int) string {
	t.Helper()
	var pal color.Palette
	for i := range 256 {
		pal = append(pal, color.Gray{Y: uint8(i)})
	}
	rnd := rand.New(rand.NewPCG(7, 8))
	g := &gif.GIF{}
	for range n {
		f := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		for i := range f.Pix {
			f.Pix[i] = uint8(rnd.Uint32())
		}
		g.Image, g.Delay = append(g.Image, f), append(g.Delay, 10)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// The model reads an animation as a still, moments of it side by side. The
// person who asks to see it gets the animation, from /show and from /show
// all; once its file is gone they get what the model saw, and are told.
func TestShowSendsTheAnimation(t *testing.T) {
	w := newWorld(t, read("1", "walk.gif"), says("It walks."))
	walk := walking(t, 4, 60, 40)
	w.Write("walk.gif", walk)
	_, r := w.attachWith([]string{overSSH}, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "does it walk?")
		for _, line := range []string{"/show", "/show all", "/show walk.gif"} {
			res, err := c.Command(ctx, line)
			if err != nil {
				t.Fatalf("%s: %v", line, err)
			}
			if b := arrives(t, res.Show, false); !slices.Equal(names(b), []string{"walk.gif"}) || string(b.Pictures[0].Data) != walk {
				t.Errorf("%s sends %q, %s of %d bytes, and the animation has %d", line, names(b), picture.Type(b.Pictures[0].Data), len(b.Pictures[0].Data), len(walk))
			}
			if strings.Contains(res.Text, "is an animation") {
				t.Errorf("%s says of one that went whole: %s", line, res.Text)
			}
		}
		if err := os.Remove(filepath.Join(w.Dir, "walk.gif")); err != nil {
			t.Fatal(err)
		}
		res, err := c.Command(ctx, "/show")
		if err != nil {
			t.Fatal(err)
		}
		if b := arrives(t, res.Show, false); picture.Type(b.Pictures[0].Data) != "image/png" || picture.Moves(b.Pictures[0].Data) {
			t.Errorf("with its file gone /show sends %s", picture.Type(b.Pictures[0].Data))
		}
		has(t, "/show", res.Text, "\nwalk.gif is an animation, and was sent as the moments of it that the model was shown: its file is gone.")
		return 0
	})
	r.wantCode(t, 0)
}

// An animation that is too large to go whole goes as its first frame, as a
// turn ends and with /show; and the person, who would take that for all of
// it, is told why and where it plays.
func TestALargeAnimationIsSaidToBeAStill(t *testing.T) {
	w := newWorld(t, apptest.Reply{Calls: []apptest.Call{
		call("1", "Deliver", map[string]any{"label": "the long walk", "target": "long.gif"}),
		call("2", "Deliver", map[string]any{"label": "the chart", "target": "chart.png"}),
	}}, says("There it is."))
	w.Settings(`{"options": {"deliverablesServer": "127.0.0.1:0"}}`)
	long := walking(t, 40, 500, 500)
	if len(long) <= picture.Most {
		t.Fatalf("the GIF has %d bytes: too few to test with", len(long))
	}
	w.Write("long.gif", long)
	w.Write("chart.png", square(t, 30, 10))
	_, r := w.attachWith([]string{overSSH}, func(ctx context.Context, c app.SessionControls, f *front) int {
		f.say(ctx, c, "make it walk")
		address := regexp.MustCompile(`http://127\.0\.0\.1:\S+/long\.gif`).FindString(text(f.ends()[0]))
		if address == "" {
			t.Fatalf("it was delivered at no address: %s", text(f.ends()[0]))
		}
		want := regexp.MustCompile(`\nthe long walk is an animation, and was sent as its first frame: whole it is 1[0-9]\.[0-9] MiB, and the most that goes through is 8 MiB\. Its address plays it: ` + regexp.QuoteMeta(address) + `$`)
		show, err := c.ShowTurn(ctx, f.lastTurn(), true)
		if err != nil {
			t.Fatal(err)
		}
		b := arrives(t, show, false)
		if !slices.Equal(names(b), []string{"the long walk", "the chart"}) || picture.Moves(b.Pictures[0].Data) {
			t.Errorf("sent were %q, the first a %s that moves: %v", names(b), picture.Type(b.Pictures[0].Data), picture.Moves(b.Pictures[0].Data))
		}
		if !want.MatchString(show.Said) || strings.Count(show.Said, "is an animation") != 1 {
			t.Errorf("as the turn ends the person is told %q", show.Said)
		}
		for _, line := range []string{"/show", "/show the long walk", "/show long.gif"} {
			res, err := c.Command(ctx, line)
			if err != nil {
				t.Fatalf("%s: %v", line, err)
			}
			if !strings.Contains(res.Text, "is an animation, and was sent as its first frame: ") || !strings.HasSuffix(res.Text, " Its address plays it: "+address) {
				t.Errorf("%s says %q", line, res.Text)
			}
		}
		return 0
	})
	r.wantCode(t, 0)
}
