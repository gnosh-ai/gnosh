package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/clipboard"
	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/picture"
	"github.com/gnosh-ai/gnosh/internal/term"
	"github.com/gnosh-ai/gnosh/internal/tools/fstools"
	"github.com/gnosh-ai/gnosh/internal/transcript"
)

// This file is the session's pictures on the person's own screen
// (spec/DECISIONS.md item 448). The terminal draws none, and over ssh the
// person cannot open a file of the machine gnosh runs on: what Deliver
// gives them is an address, which wants a forwarded port, a click and a
// browser. So the pictures themselves go through the terminal, in gnosh's
// own sequence (term.PictureShow), and gnosh ssh on the person's machine
// opens them there with that machine's own program.
//
// They go by themselves as a turn of the person's ends that delivered some
// (ShowTurn, the showPictures option), and when the person asks, with /show,
// which also opens what the model has only looked at. Where gnosh runs on
// the person's own machine, /show opens them with the same viewer, and
// nothing goes by itself: the file is theirs to open.
//
// An animation goes whole, so that it moves there too (item 451), and where
// it is too large for that the person is told that they see a still of it.
//
// The far side never learns whether they were opened: gnosh ssh has no way
// to say so, and an older one, or plain ssh, passes the sequence on to a
// terminal that does not know it. What the person is told is therefore that
// the pictures were sent, and who opens them.
//
// A file of text the agent delivered goes the same way (item 485): a script
// over ssh was an address the person could not reach, where they wanted to
// copy it. It goes whole, in a sequence of its own (term.TextShow), and opens
// in TextEdit on a Mac; the showText option, /show and what is said of
// it are a picture's. A file of text is UTF-8 of at most picture.MostText
// bytes (picture.IsText); a larger one stays at its address.

const (
	// showEdge and showBytes are how long on a side and how large a
	// picture may be that goes through the terminal as it is: a larger
	// one is made smaller first, as Read makes one smaller for a model.
	showEdge  = 2560
	showBytes = 2 << 20
	// showPiece is about how much of them a front end writes to the
	// terminal at once.
	showPiece = 64 << 10
	// showFileMost is the largest picture file that is read for it.
	showFileMost = 64 << 20
)

// PictureShow is pictures on their way through the terminal to the machine
// the person's terminal is on.
type PictureShow struct {
	// Pieces are what to write to the terminal, in order. Each is whole
	// sequences, about 64 KB of them, so that a front end can take in keys
	// and draw between two; the pieces of one show are never mixed with
	// those of another.
	Pieces []string
	// Said is what to tell the person once they are written, or empty
	// when they have been told.
	Said string
}

// sessionPicture is a picture of the session: one the agent delivered, or
// one that a tool's result brought to the model.
type sessionPicture struct {
	// name is what it is shown under: its deliverable's label, or the
	// name of its file.
	name string
	// path is its file on this machine, which is read when the picture is
	// wanted, unless data holds the picture: what the model was given.
	// path is empty for one that came without a file.
	path string
	data []byte
	// moments says that data is moments of an animation, side by side, as
	// Read shows a model one (item 450). The file at path is the animation.
	moments bool
	// delivered says the agent handed it over, under a label.
	delivered bool
	// text says it is no picture but a file of text (TextFile), which opens
	// in TextEdit on the person's Mac; only a delivered file, or one /show
	// names, is.
	text bool
	// turn is the turn it belongs to, and at its place in the session.
	turn string
	at   int
}

// TextFile reports whether the file at path is a file of text that can be
// opened on the person's machine (picture.IsText): UTF-8 of at most
// picture.MostText bytes.
func TextFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > picture.MostText {
		return false
	}
	data, err := os.ReadFile(path)
	return err == nil && picture.IsText(data)
}

// kindOf is what a file of the session's is: a picture, or a file of text.
func kindOf(path string) (isPicture, isText bool) {
	if PictureFile(path) {
		return true, false
	}
	return false, TextFile(path)
}

// PictureFile reports whether the file at path is a picture that can be
// shown to the person (a PNG, JPEG, GIF or WebP), by its first bytes.
func PictureFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 16)
	n, _ := io.ReadFull(f, head)
	return picture.Type(head[:n]) != ""
}

// overSSH reports whether the person who looks at the session now came over
// ssh, so that their screen is another machine's. Inside tmux it is tmux
// that is asked: gnosh's own environment there is the pane's, from when it
// was made.
func (l *live) overSSH(ctx context.Context) bool {
	if l.p.getenv("TMUX") != "" {
		if tmux, err := l.p.lookPath("tmux"); err == nil {
			if ssh, ok := clipboard.TmuxSSH(ctx, tmux, l.p.o.Environ); ok {
				return ssh != ""
			}
		}
	}
	return clipboard.OverSSH(l.p.getenv)
}

// showsPictures is Session.ShowsPictures: a picture delivered in a turn of
// the person's is sent to their own machine as it ends.
func (l *live) showsPictures() bool {
	pictures, _ := l.shows()
	return pictures
}

// showsText is Session.ShowsText: a file of text delivered in a turn of the
// person's is sent to their own machine as it ends.
func (l *live) showsText() bool {
	_, text := l.shows()
	return text
}

// shows says which of what a turn of the person's delivered is sent to their
// own machine as it ends: pictures, and files of text, as their options say,
// to a person who came over ssh.
func (l *live) shows() (pictures, text bool) {
	if !l.interactive {
		return false, false
	}
	pictures = l.liveBool("showPictures", l.cfg.Options.ShowPictures.V)
	text = l.liveBool("showText", l.cfg.Options.ShowText.V)
	if !pictures && !text {
		return false, false
	}
	ctx := l.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if !l.overSSH(ctx) {
		return false, false
	}
	return pictures, text
}

// paneSeen reports whether the pane of tmux gnosh runs in is on somebody's
// screen: tmux passes on what is meant for the terminal (its passthrough)
// only from such a pane. Outside tmux, and when tmux does not say, it is.
func (l *live) paneSeen(ctx context.Context) bool {
	pane := l.p.getenv("TMUX_PANE")
	tmux, err := l.p.lookPath("tmux")
	if l.p.getenv("TMUX") == "" || pane == "" || err != nil {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tmux, "display-message", "-p", "-t", pane, "#{session_attached} #{window_active}")
	cmd.Env = l.p.o.Environ
	out, err := cmd.Output()
	attached, active, ok := strings.Cut(strings.TrimSpace(string(out)), " ")
	return err != nil || !ok || attached != "0" && active != "0"
}

// pictures lists the session's pictures, the oldest first: those the agent
// delivered, each as it is now, with the files of text it delivered among
// them, and those a tool's result brought to the model, as the model was
// given them. What a rewind cut off is in neither. A deliverable that is
// neither a picture nor a file of text, or whose file is gone, is left out.
// With a turn named, those of that turn alone are listed: telling a file of
// text reads it.
func (l *live) pictures(turn string) (delivered, looked []sessionPicture) {
	if l.ts == nil {
		return nil, nil
	}
	for i, te := range transcript.Conversation(l.ts.Entries()) {
		f, ok := loopOf(&te)
		if !ok || f.Kind != agent.EntryResult || f.Denied || f.Interrupted || turn != "" && f.Turn != turn {
			continue
		}
		if f.ToolName == DeliverToolName {
			d, _, ok := DeliverableOf(f.Meta)
			if !ok || d.Pending || d.Path == "" {
				continue
			}
			if path := l.deliveredFile(d); path != "" {
				if isPicture, isText := kindOf(path); isPicture || isText {
					delivered = append(delivered, sessionPicture{name: d.Label, path: path, delivered: true, text: isText, turn: f.Turn, at: i})
				}
			}
			continue
		}
		for _, b := range te.Message.Blocks {
			if b.Type != core.BlockToolResult || b.IsError {
				continue
			}
			n := 0
			for _, c := range b.Content {
				if c.Type != core.BlockImage || len(c.Data) == 0 {
					continue
				}
				n++
				p := sessionPicture{name: f.ToolName, data: c.Data, turn: f.Turn, at: i}
				if file, ok := f.Meta["file"].(map[string]any); ok {
					if path, _ := file["filePath"].(string); path != "" {
						p.name, p.path = filepath.Base(path), path
					}
					_, p.moments = file["moments"]
				}
				if n > 1 {
					p.name, p.path, p.moments = fmt.Sprintf("%s %d", p.name, n), "", false
				}
				looked = append(looked, p)
			}
		}
	}
	return delivered, looked
}

// deliveredFile is where the file of a deliverable is on this machine: its
// path, or for one on another machine the copy gnosh keeps of it, if it
// keeps one.
func (l *live) deliveredFile(d Deliverable) string {
	if d.Host == "" {
		return d.Path
	}
	for _, now := range l.deliverables() {
		if now.Host == d.Host && now.Path == d.Path {
			return now.Copy
		}
	}
	return ""
}

// once leaves the newest of the pictures that are one: those of one file, and
// the versions of one deliverable.
func once(ps []sessionPicture) []sessionPicture {
	var out []sessionPicture
	for i, p := range ps {
		again := func(q sessionPicture) bool {
			return p.path != "" && q.path == p.path || p.delivered && q.delivered && labelKey(p.name) == labelKey(q.name)
		}
		if !slices.ContainsFunc(ps[i+1:], again) {
			out = append(out, p)
		}
	}
	return out
}

// labelKey is what two labels are compared by, as the Deliver tool compares
// them: letter case and blanks tell no two apart.
func labelKey(label string) string { return strings.ToLower(strings.Join(strings.Fields(label), " ")) }

// lookedAlone is what the model looked at and nobody was handed.
func lookedAlone(looked, delivered []sessionPicture) []sessionPicture {
	var out []sessionPicture
	for _, p := range looked {
		handed := func(d sessionPicture) bool { return p.path != "" && d.path == p.path }
		if !slices.ContainsFunc(delivered, handed) {
			out = append(out, p)
		}
	}
	return out
}

// ofTurn is the pictures of one turn.
func ofTurn(ps []sessionPicture, turn string) []sessionPicture {
	var out []sessionPicture
	for _, p := range ps {
		if p.turn == turn {
			out = append(out, p)
		}
	}
	return once(out)
}

// load reads the picture, if the model's copy of it is not at hand. Of an
// animation the model's copy is a still, and the person gets the animation
// while they can (whole). still says of one they cannot get what they get
// in its place, and why; it is empty for everything else.
func (p *sessionPicture) load(most int) (still string, err error) {
	if p.text {
		if p.data, err = readFile(p.path, picture.MostText); err == nil && !picture.IsText(p.data) {
			err = errors.New("it is " + picture.NotText)
		}
		return "", err
	}
	if p.data == nil {
		p.data, err = readPicture(p.path)
	} else if p.path != "" {
		still = p.whole(most)
	}
	if err != nil {
		return "", err
	}
	if _, ok := picture.Kind(p.data); !ok {
		if picture.Type(p.data) == "" {
			// (Neither by its first bytes: a file /show was given.)
			return "", errors.New("it is no PNG, JPEG, GIF or WebP picture, and " + picture.NotText)
		}
		return "", errors.New("it is " + picture.NotTaken)
	}
	return still, nil
}

// readPicture reads the file at path for the person to see.
func readPicture(path string) ([]byte, error) { return readFile(path, showFileMost) }

// readFile reads the file at path for the person to see, if it is no larger
// than most bytes.
func readFile(path string, most int64) ([]byte, error) {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, errors.New("its file is gone")
	case err != nil:
		return nil, err
	case !info.Mode().IsRegular():
		return nil, errors.New("it is not a file")
	case info.Size() > most:
		return nil, fmt.Errorf("its file is larger than %d MiB", most>>20)
	}
	return os.ReadFile(path)
}

// whole puts an animation in the place of what the model was shown of it.
// That is a still, moments of it side by side or its first frame (Read,
// item 450): enough for a model to judge the motion by, while a person who
// asks to see it wants to see it move. It is the file that moves, as it is
// now, while it is an animation still and of at most most bytes. Otherwise
// what the model was shown stays, and still says so.
func (p *sessionPicture) whole(most int) (still string) {
	data, err := readPicture(p.path)
	moves := err == nil && picture.Moves(data)
	switch {
	case moves && len(data) <= most:
		p.data = data
		return ""
	case moves:
		err = tooLarge(len(data), most)
	case !p.moments:
		return "" // (A still, for all that is known of it.)
	case err == nil:
		err = errors.New("its file holds another picture now")
	}
	if p.moments {
		return "the moments of it that the model was shown: " + err.Error()
	}
	return "its first frame: " + err.Error()
}

// tooLarge says why an animation of size bytes does not go as it is.
func tooLarge(size, most int) error {
	return fmt.Errorf("whole it is %.1f MiB, and the most that goes through is %d MiB", math.Ceil(float64(size)/(1<<20)*10)/10, most>>20)
}

// playedAt says where the file at path can be seen to move, for an
// animation that went as a still: the address it was delivered at.
func (l *live) playedAt(path string) string {
	for _, d := range l.deliverables() {
		if path != "" && d.URL != "" && (d.Copy == path || d.Host == "" && d.Path == path) {
			return " Its address plays it: " + d.URL
		}
	}
	return ""
}

// fitPicture makes a picture small enough to go through the terminal, when
// it is not: at most showEdge on a side and showBytes. A WebP, which Go
// does not decode, goes as it is, and so do a GIF and what else moves, of
// which the first frame alone would be left; each up to the most that is
// taken at the other end. One that cannot be made smaller goes as it is too,
// if it may.
func fitPicture(ctx context.Context, data []byte) ([]byte, error) {
	media := picture.Type(data)
	fits := len(data) <= picture.Most
	w, h := picture.Size(data)
	switch {
	case fits && (media == "image/webp" || media == "image/gif" || picture.Moves(data)):
		return data, nil
	case media == "image/webp":
		return nil, fmt.Errorf("a WebP is not made smaller here, and the most that goes through is %d MiB", picture.Most>>20)
	case max(w, h) <= showEdge && len(data) <= showBytes:
		return data, nil
	}
	var err error
	for _, limit := range []int64{showBytes, picture.Most} {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var small []byte
		var ok bool
		if small, _, ok, err = fstools.ShrinkPicture(ctx, data, media, showEdge, limit); err == nil && ok {
			return small, nil
		}
	}
	if fits {
		return data, nil
	}
	if err == nil {
		err = fmt.Errorf("the most that goes through is %d MiB", picture.Most>>20)
	}
	return nil, err
}

// sendPictures makes pictures ready to go through the terminal, and the
// files of text among them, as many as go at once, and says which of them
// go. rest is what else the person is to be told, each on a line of its own:
// why the others do not go, and which animation went as a still. An error
// means that none goes.
func (l *live) sendPictures(ctx context.Context, ps []sessionPicture, front bool) (show *PictureShow, names []string, rest string, err error) {
	pictures, texts := picture.Batch{Front: front}, picture.Batch{Front: front}
	var left, stills []string
	picturesTotal, textsTotal := 0, 0
	for _, p := range ps {
		name := oneLine(p.name, 80)
		b, total := &pictures, &picturesTotal
		if p.text {
			b, total = &texts, &textsTotal
		}
		if len(b.Pictures) == picture.MostCount {
			left = append(left, name+" (no more than "+fmt.Sprint(picture.MostCount)+" go at once)")
			continue
		}
		still, err := p.load(picture.Most)
		if err == nil && !p.text {
			size, moved := len(p.data), picture.Moves(p.data)
			p.data, err = fitPicture(ctx, p.data)
			if err == nil && moved && !picture.Moves(p.data) {
				still = "its first frame: " + tooLarge(size, picture.Most).Error()
			}
		}
		if err == nil && *total+len(p.data) > picture.MostBatch {
			err = fmt.Errorf("no more than %d MiB go at once", picture.MostBatch>>20)
		}
		if err != nil {
			left = append(left, name+" ("+err.Error()+")")
			continue
		}
		*total += len(p.data)
		names = append(names, name)
		if still != "" {
			stills = append(stills, fmt.Sprintf("\n%s is an animation, and was sent as %s.%s", name, still, l.playedAt(p.path)))
		}
		b.Pictures = append(b.Pictures, picture.Picture{Name: p.name, Data: p.data})
	}
	if len(names) == 0 {
		one, _ := showWords(ps)
		return nil, nil, "", fmt.Errorf("no %s could be sent: %s", one, strings.Join(left, "; "))
	}
	inTmux := l.p.getenv("TMUX") != ""
	if inTmux {
		l.allowPassthrough(ctx)
	}
	show = &PictureShow{}
	var piece strings.Builder
	for _, kind := range []struct {
		b    picture.Batch
		seqs func(id string, batch []byte) []string
	}{{pictures, term.PictureShow}, {texts, term.TextShow}} {
		if len(kind.b.Pictures) == 0 {
			continue
		}
		batch, err := kind.b.Encode()
		if err != nil {
			return nil, nil, "", err
		}
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			return nil, nil, "", err
		}
		for _, seq := range kind.seqs(hex.EncodeToString(id[:]), batch) {
			if inTmux {
				seq = term.TmuxWrap(seq)
			}
			piece.WriteString(seq)
			if piece.Len() >= showPiece {
				show.Pieces = append(show.Pieces, piece.String())
				piece.Reset()
			}
		}
	}
	if piece.Len() > 0 {
		show.Pieces = append(show.Pieces, piece.String())
	}
	return show, names, leftOut(left) + strings.Join(stills, ""), nil
}

// showWords are the words for what ps holds, one and many of it: pictures,
// files of text, or both.
func showWords(ps []sessionPicture) (one, many string) {
	pictures, texts := false, false
	for _, p := range ps {
		texts = texts || p.text
		pictures = pictures || !p.text
	}
	switch {
	case pictures && texts:
		return "file", "files"
	case texts:
		return "text file", "text files"
	}
	return "picture", "pictures"
}

// nameList is names as a sentence holds them, the first few of many.
func nameList(names []string) string {
	const most = 6
	if more := len(names) - most; more > 0 {
		return strings.Join(names[:most], ", ") + " and " + countWords(more, "more", "more")
	}
	return andList(names)
}

// leftOut says which pictures do not go, or "".
func leftOut(left []string) string {
	if len(left) == 0 {
		return ""
	}
	return "\nLeft out: " + strings.Join(left, "; ") + "."
}

// ShowTurn makes the pictures and the files of text that the turn delivered
// ready to be sent to the machine the person's terminal is on, as a turn of
// theirs ends. front says that they are at this terminal now, so that they
// may open in front of what is on their screen. It returns nil where nothing
// is to be sent: the turn delivered neither, the person is at this machine,
// or the options (showPictures, showText) are off.
func (c *controls) ShowTurn(ctx context.Context, turn string, front bool) (*PictureShow, error) {
	l := c.cur()
	if turn == "" {
		return nil, nil
	}
	pictures, text := l.shows()
	if !pictures && !text {
		return nil, nil
	}
	delivered, _ := l.pictures(turn)
	ps := slices.DeleteFunc(ofTurn(delivered, turn), func(p sessionPicture) bool { return p.text && !text || !p.text && !pictures })
	if len(ps) == 0 {
		return nil, nil
	}
	if !l.paneSeen(ctx) {
		// (Written now, they would go nowhere: tmux drops them.)
		n := len(ps)
		one, many := showWords(ps)
		return &PictureShow{Said: fmt.Sprintf("This turn's %s not sent to your machine: nobody has this window of tmux on their screen. /show sends %s once you do.",
			oneOrMany(n, one+" was", many+" were"), oneOrMany(n, "it", "them"))}, nil
	}
	show, names, rest, err := l.sendPictures(ctx, ps, front)
	if err != nil {
		return nil, err
	}
	them := oneOrMany(len(names), "it", "them")
	show.Said = fmt.Sprintf("Sent to the machine your terminal is on, where gnosh ssh opens %s: %s. /show sends %s again.%s", them, nameList(names), them, rest)
	return show, nil
}

// oneOrMany is a word for a number of things.
func oneOrMany(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// slashShow is /show [all | name | file]: pictures and files of text of the
// session, opened on the machine the person sits at.
func (l *live) slashShow(ctx context.Context, c *SlashContext) error {
	ps, more, err := l.wantedPictures(strings.TrimSpace(c.Args))
	if err != nil {
		return err
	}
	if l.overSSH(ctx) {
		show, names, rest, err := l.sendPictures(ctx, ps, true)
		if err != nil {
			return err
		}
		c.Show(show)
		c.Say("Sent to the machine your terminal is on: %s. gnosh ssh there opens %s. If nothing opens, that gnosh is too old for it, or ssh runs without it (gnosh's README, \"Pictures and text over ssh\").%s%s",
			nameList(names), oneOrMany(len(names), "it", "them"), rest, more)
		return nil
	}
	return l.openHere(ctx, c, ps, more)
}

// openHere opens pictures and files of text on this machine, which is the
// one the person sits at, or says where their files are when it has no
// desktop, or no way to open text (only macOS has one: picture's text.go).
func (l *live) openHere(ctx context.Context, c *SlashContext, ps []sessionPicture, more string) error {
	// (They did not come over ssh, whatever the environment of a pane of
	// tmux made in an earlier login still says.)
	getenv := func(name string) string {
		switch name {
		case "SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY":
			return ""
		}
		return l.p.getenv(name)
	}
	v := picture.NewViewer(runtime.GOOS, getenv, l.p.lookPath, l.p.o.Environ)
	pictures, texts := picture.Batch{Front: true}, picture.Batch{Front: true}
	var names, left, stills, where, unopened []string
	for _, p := range ps {
		name := oneLine(p.name, 80)
		if p.text && v != nil && v.OpenText == nil {
			unopened = append(unopened, p.path)
			continue
		}
		still, err := p.load(showFileMost)
		if err != nil {
			left = append(left, name+" ("+err.Error()+")")
			continue
		}
		names = append(names, name)
		if still != "" {
			stills = append(stills, fmt.Sprintf("\n%s is an animation, and was opened as %s.", name, still))
		}
		if p.path != "" {
			where = append(where, p.path)
		}
		b := &pictures
		if p.text {
			b = &texts
		}
		b.Pictures = append(b.Pictures, picture.Picture{Name: p.name, Data: p.data})
	}
	one, _ := showWords(ps)
	// (Files of text this machine opens none of: where they are.)
	textsHere := ""
	if len(unopened) > 0 {
		textsHere = fmt.Sprintf("Text files open on macOS alone. %s here:\n%s", oneOrMany(len(unopened), "It is", "They are"), strings.Join(unopened, "\n"))
	}
	switch {
	case len(names) == 0 && textsHere != "":
		c.Say("%s%s", textsHere, leftOut(left))
		return nil
	case len(names) == 0:
		return fmt.Errorf("no %s could be opened: %s", one, strings.Join(left, "; "))
	case v == nil && len(where) == 0:
		return fmt.Errorf("this machine has no desktop to open a %s on, and %s came to the model without a file", one, nameList(names))
	case v == nil:
		c.Say("This machine has no desktop to open a %s on. %s here:\n%s%s", one, oneOrMany(len(where), "It is", "They are"), strings.Join(where, "\n"), leftOut(left))
		return nil
	}
	// (Each kind opens whether or not the other did.)
	var failed []error
	if len(pictures.Pictures) > 0 {
		if _, err := v.Show(ctx, pictures); err != nil {
			failed = append(failed, err)
		}
	}
	if len(texts.Pictures) > 0 {
		if _, err := v.ShowText(ctx, texts); err != nil {
			failed = append(failed, err)
		}
	}
	if len(failed) > 0 {
		return errors.Join(failed...)
	}
	if textsHere != "" {
		textsHere = "\n" + textsHere
	}
	c.Say("Opened %s.%s%s%s%s", nameList(names), leftOut(left), strings.Join(stills, ""), textsHere, more)
	return nil
}

// wantedPictures is the pictures /show was asked for, the oldest first, with
// the files of text among them. Nothing after it means those of the last
// turn that delivered any, and in a session that delivered none the
// pictures the model looked at last; all means the newest there are; and
// anything else names one: by the label it was delivered under, by its
// path, or by the name of its file. more says what else there is to see, or
// is empty.
func (l *live) wantedPictures(arg string) (ps []sessionPicture, more string, err error) {
	delivered, looked := l.pictures("")
	switch {
	case arg == "":
		if n := len(delivered); n > 0 {
			last := delivered[n-1]
			since := slices.DeleteFunc(lookedAlone(looked, delivered), func(p sessionPicture) bool { return p.at < last.at })
			if k := len(once(since)); k > 0 {
				more = fmt.Sprintf("\nThe model has looked at %s since: /show all has %s too.", countWords(k, "picture", "pictures"), oneOrMany(k, "it", "them"))
			}
			return ofTurn(delivered, last.turn), more, nil
		}
		if n := len(looked); n > 0 {
			return ofTurn(looked, looked[n-1].turn), "", nil
		}
		return nil, "", errors.New("there is no picture or text file in this session: none was delivered, and the model has looked at no picture. /show and a file's path opens one")
	case strings.EqualFold(arg, "all"):
		all := append(lookedAlone(looked, delivered), delivered...)
		slices.SortStableFunc(all, func(a, b sessionPicture) int { return a.at - b.at })
		all = once(all)
		if len(all) == 0 {
			return nil, "", errors.New("there is no picture or text file in this session: none was delivered, and the model has looked at no picture")
		}
		return all[max(0, len(all)-picture.MostCount):], "", nil
	}
	p, err := l.namedPicture(arg, append(delivered, looked...))
	if err != nil {
		return nil, "", err
	}
	return []sessionPicture{p}, "", nil
}

// namedPicture is the picture, or the file of text, arg names: a
// deliverable, a file, or one of the session's by the name of its file.
func (l *live) namedPicture(arg string, all []sessionPicture) (sessionPicture, error) {
	// (As a path is mentioned in a prompt, or pasted by a terminal.)
	name := strings.TrimPrefix(arg, "@")
	if n := len(name); n > 1 && (name[0] == '"' || name[0] == '\'') && name[n-1] == name[0] {
		name = name[1 : n-1]
	}
	for _, d := range l.deliverables() {
		if labelKey(d.Label) != labelKey(name) {
			continue
		}
		path := ""
		if d.Path != "" {
			path = l.deliveredFile(d)
		}
		switch {
		case !d.Delivered():
			return sessionPicture{}, fmt.Errorf("%q is not there yet: it is pending", oneLine(d.Label, 80))
		case d.Link():
			return sessionPicture{}, fmt.Errorf("%q is an address, not a file: %s", oneLine(d.Label, 80), d.URL)
		case path == "":
			return sessionPicture{}, fmt.Errorf("%q is %s, and there is no copy of it on this machine", oneLine(d.Label, 80), d.Where())
		}
		_, isText := kindOf(path)
		return sessionPicture{name: d.Label, path: path, text: isText}, nil
	}
	path := name
	if rest, ok := strings.CutPrefix(path, "~/"); ok && l.cfg.Paths.Home != "" {
		path = filepath.Join(l.cfg.Paths.Home, rest)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(l.cwd(), path)
	}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		_, isText := kindOf(path)
		return sessionPicture{name: filepath.Base(path), path: path, text: isText}, nil
	}
	for _, p := range slices.Backward(all) {
		if strings.EqualFold(filepath.Base(p.path), name) || strings.EqualFold(p.name, name) {
			if p.path != "" && PictureFile(p.path) {
				p.data = nil // (The file itself, not what was made of it for the model.)
			}
			return p, nil
		}
	}
	return sessionPicture{}, fmt.Errorf("there is no picture or text file %s: nothing was delivered under that name, the model has looked at no picture of that name, and there is no file at %s", oneLine(name, 80), oneLine(path, 300))
}
