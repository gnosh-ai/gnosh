package relay

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnosh-ai/gnosh/internal/picture"
	"github.com/gnosh-ai/gnosh/internal/term"
)

// This file is the relay's part in the pictures of a session on the far
// side (spec/DECISIONS.md item 448): gnosh there sends them in its own OSC
// (term.PictureShow), in pieces, through the ssh the person is in. The
// scanner finds the pieces on their way to the terminal, which passes over
// them; they are joined here, and once a batch is whole it is kept in a
// folder of this machine's for a day and opened with its own program
// (picture.Viewer).
//
// No login is made and no touch asked for: nothing of this machine's goes
// to the far side, not even that the pictures were opened. What the far
// side can do with it is put pictures on the person's screen, as it can
// put words there. It is held to that: what is no picture by its bytes is
// not opened, a file is named and given its ending here, and no more are
// opened in a minute than a person could have asked for.
//
// Files of text the agent delivered come the same way under a sequence of
// their own (term.TextShow, item 485), in pieces joined alike, and open with
// TextEdit (picture.Viewer.ShowText), held alike: what
// is no text is not opened, and each opens as a file of text alone.

// maxPiece is the longest body of a piece, after showBody: the batch's
// name, two numbers of at most six digits, and the base64.
const maxPiece = nameLen + 1 + 6 + 1 + 6 + 1 + term.PictureShowChunk

// pieceBytes is what a piece carries, the last one aside, and mostPieces
// how many the largest batch comes in; mostTextPieces, the largest batch of
// files of text.
const (
	pieceBytes     = term.PictureShowChunk / 4 * 3
	mostPieces     = picture.MostPayload/pieceBytes + 1
	mostTextPieces = picture.MostTextPayload/pieceBytes + 1
)

// readPiece reads a piece's body: name ; number ; count ; base64. ok is
// false for one gnosh would not have written, and for one of a batch of more
// than most pieces.
func readPiece(body []byte, most int) (name string, i, n int, data []byte, ok bool) {
	f := bytes.SplitN(body, []byte(";"), 4)
	if len(f) != 4 || !goodName(string(f[0])) {
		return "", 0, 0, nil, false
	}
	i, err1 := strconv.Atoi(string(f[1]))
	n, err2 := strconv.Atoi(string(f[2]))
	if err1 != nil || err2 != nil || i < 1 || i > n || n > most {
		return "", 0, 0, nil, false
	}
	data, err := base64.StdEncoding.DecodeString(string(f[3]))
	if err != nil || len(data) == 0 || len(data) > pieceBytes || i < n && len(data) != pieceBytes {
		return "", 0, 0, nil, false
	}
	return string(f[0]), i, n, data, true
}

// pieceWait is how long the next piece of a batch may take to come: one
// that comes later is of a batch that broke off.
const pieceWait = 30 * time.Second

// joiner puts a batch together from its pieces, which come in order. One
// batch is joined at a time: a first piece begins one, whatever was under
// way, and a piece that is not the next of it drops it.
type joiner struct {
	now func() time.Time
	// most is how many pieces a batch may come in: mostPieces when it is 0,
	// mostTextPieces for files of text.
	most int
	name string
	n    int // how many pieces it has
	next int // the number of the one to come, or 0 when none is under way
	data []byte
	last time.Time
}

// add takes a piece's body, and returns the batch when the piece made it
// whole.
func (j *joiner) add(body []byte) (whole []byte) {
	most := j.most
	if most == 0 {
		most = mostPieces
	}
	name, i, n, data, ok := readPiece(body, most)
	now := j.now()
	if !ok || i > 1 && (j.next != i || name != j.name || n != j.n || now.Sub(j.last) > pieceWait) {
		j.drop()
		return nil
	}
	if i == 1 {
		j.drop()
		j.name, j.n = name, n
	}
	j.data, j.next, j.last = append(j.data, data...), i+1, now
	if i < n {
		return nil
	}
	whole = j.data
	j.drop()
	return whole
}

// drop lets go of the batch under way.
func (j *joiner) drop() { j.name, j.n, j.next, j.data = "", 0, 0, nil }

// What is opened in a minute, and how many batches wait for the one that
// is being opened: more is let go, and the person told once a minute. A
// window of text is opened for each file, so fewer of them go.
const (
	mostShownAMinute       = 60
	mostBatchesAMinute     = 15
	mostTextsAMinute       = 20
	mostTextBatchesAMinute = 10
	mostWaiting            = 3
)

// shower opens what the far side sends, a batch at a time, away from the
// way to the terminal.
type shower struct {
	show   func(ctx context.Context, b picture.Batch) ([]string, error)
	notify func(text string)
	host   string
	w      words
	now    func() time.Time
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	waiting [][]byte
	busy    bool
	closed  bool
	done    chan struct{} // closed when the last of them was opened
	// opened is how many pictures each batch of the last minute had, and
	// told when the person was last told that some were let go.
	opened []opening
	told   time.Time
}

type opening struct {
	at time.Time
	n  int
}

// words are what a shower calls what it opens, as it tells the person, how
// it names one, and how many it opens in a minute, in how many batches.
type words struct {
	one, many        string
	name             func(string) string
	aMinute, batches int
}

var (
	pictureWords = words{"picture", "pictures", picture.ShownName, mostShownAMinute, mostBatchesAMinute}
	textWords    = words{"text file", "text files", picture.TextName, mostTextsAMinute, mostTextBatchesAMinute}
)

// newShower is a shower of the pictures host sends, or of its files of text
// where text says so.
func newShower(o Options, host string, text bool) *shower {
	ctx, cancel := context.WithCancel(context.Background())
	s := &shower{show: o.Show, notify: o.notify, host: host, w: pictureWords, now: time.Now, ctx: ctx, cancel: cancel}
	if text {
		s.show, s.w = o.ShowText, textWords
	}
	return s
}

// offer hands the shower a whole batch.
func (s *shower) offer(batch []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if len(s.waiting) >= mostWaiting {
		s.tooMany()
		return
	}
	s.waiting = append(s.waiting, batch)
	if s.busy {
		return
	}
	s.busy, s.done = true, make(chan struct{})
	go s.run(s.done)
}

// run opens what waits until nothing does.
func (s *shower) run(done chan struct{}) {
	defer close(done)
	for {
		s.mu.Lock()
		if len(s.waiting) == 0 || s.ctx.Err() != nil {
			s.busy, s.waiting = false, nil
			s.mu.Unlock()
			return
		}
		batch := s.waiting[0]
		s.waiting = s.waiting[1:]
		s.mu.Unlock()
		s.open(batch)
	}
}

// open opens one batch, and tells the person what they could not see for
// themselves: that it opened behind their windows, or did not open.
func (s *shower) open(batch []byte) {
	b, err := picture.Decode(batch)
	if err != nil {
		s.notify("The " + s.w.many + " " + s.host + " sent were not opened: " + err.Error() + ".")
		return
	}
	if !s.allowed(len(b.Pictures)) {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, showWait)
	defer cancel()
	files, err := s.show(ctx, b)
	if err != nil {
		s.notify("Not every " + s.w.one + " " + s.host + " sent was opened: " + err.Error() + ".")
		return
	}
	if !b.Front {
		what := "a " + s.w.one + ", which is"
		if len(files) > 1 {
			what = fmt.Sprintf("%d %s, which are", len(files), s.w.many)
		}
		s.notify(s.host + " sent " + what + " open behind this window: " + named(b.Pictures, s.w.name) + ".")
	}
}

// showWait bounds the opening of one batch.
const showWait = 30 * time.Second

// named is the names of what a batch holds, for a notice, the first few of
// them, each as name gives it. They are the far side's words.
func named(pictures []picture.Picture, name func(string) string) string {
	const most = 4
	var names []string
	for _, p := range pictures[:min(len(pictures), most)] {
		names = append(names, name(p.Name))
	}
	s := strings.Join(names, ", ")
	if more := len(pictures) - most; more > 0 {
		s += fmt.Sprintf(" and %d more", more)
	}
	return s
}

// allowed reports whether n more pictures may be opened in this minute,
// and counts them.
func (s *shower) allowed(n int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var lately []opening
	sum := n
	for _, o := range s.opened {
		if now.Sub(o.at) < time.Minute {
			lately = append(lately, o)
			sum += o.n
		}
	}
	if sum > s.w.aMinute || len(lately) >= s.w.batches {
		s.opened = lately
		s.tooMany()
		return false
	}
	s.opened = append(lately, opening{at: now, n: n})
	return true
}

// tooMany tells the person, once a minute at most, that some were let go.
// It is called with mu held.
func (s *shower) tooMany() {
	if now := s.now(); s.told.IsZero() || now.Sub(s.told) >= time.Minute {
		s.told = now
		go s.notify(s.host + " sends more " + s.w.many + " than gnosh ssh opens in a minute, so some were left out. /show there sends them again.")
	}
}

// finish takes no more, waits up to wait for what has come to be opened, and
// then lets the rest go.
func (s *shower) finish(wait time.Duration) {
	s.mu.Lock()
	s.closed = true
	done := s.done
	s.mu.Unlock()
	defer s.cancel()
	if done == nil {
		return
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
}
