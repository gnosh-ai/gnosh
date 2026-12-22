package relay

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/picture"
	"github.com/gnosh-ai/gnosh/internal/term"
)

// png1 is a PNG of one pixel.
var png1 = func() []byte {
	b, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")
	if err != nil {
		panic(err)
	}
	return b
}()

// batchOf is a batch of pictures of one pixel as it travels, with extra
// bytes at the first one's end, which a PNG may have.
func batchOf(t *testing.T, front bool, extra int, names ...string) []byte {
	t.Helper()
	b := picture.Batch{Front: front}
	for i, n := range names {
		data := png1
		if i == 0 {
			data = append(slices.Clone(png1), bytes.Repeat([]byte{7}, extra)...)
		}
		b.Pictures = append(b.Pictures, picture.Picture{Name: n, Data: data})
	}
	payload, err := b.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

// joined feeds stream to a scanner and a joiner in pieces of n bytes, and
// returns the batches that came out whole, and the copies found.
func joined(stream string, n int) (batches [][]byte, copies []string) {
	var s scanner
	j := joiner{now: time.Now}
	f := finds{
		copied: func(text string) { copies = append(copies, text) },
		shown: func(piece []byte) {
			if b := j.add(piece); b != nil {
				batches = append(batches, b)
			}
		},
	}
	for len(stream) > 0 {
		k := min(n, len(stream))
		s.feed([]byte(stream[:k]), f)
		stream = stream[k:]
	}
	return batches, copies
}

// A batch comes out as it went in, however the stream is cut up and
// whatever is written between its pieces; one with a piece missing, out of
// order, of another batch or cut short does not come out, and does not
// keep the next from coming.
func TestPicturesAreJoined(t *testing.T) {
	one, two := strings.Repeat("a1", 16), strings.Repeat("b2", 16)
	batch := batchOf(t, true, 10_000, "chart")
	small := batchOf(t, false, 0, "dot")
	seqs := term.PictureShow(one, batch)
	if len(seqs) < 4 {
		t.Fatalf("the batch comes in %d pieces: too few to test with", len(seqs))
	}
	whole := strings.Join(seqs, "")
	next := strings.Join(term.PictureShow(two, small), "")
	without := func(i int) string { return strings.Join(slices.Delete(slices.Clone(seqs), i, i+1), "") }
	swapped := slices.Clone(seqs)
	swapped[1], swapped[2] = swapped[2], swapped[1]
	for _, c := range []struct {
		what, stream string
		batches      [][]byte
		copies       []string
	}{
		{"whole", whole, [][]byte{batch}, nil},
		{"drawing and copies between", strings.Join(seqs, "\x1b[2K\x1b[1mtext\x1b[0m\r\n"+osc52("c", "hi", "\x07")), [][]byte{batch}, slices.Repeat([]string{"hi"}, len(seqs)-1)},
		{"two batches", whole + next, [][]byte{batch, small}, nil},
		{"ended by BEL", strings.ReplaceAll(whole, "\x1b\\", "\x07"), [][]byte{batch}, nil},
		{"the first missing", without(0) + next, [][]byte{small}, nil},
		{"one missing", without(1) + next, [][]byte{small}, nil},
		{"the last missing", without(len(seqs)-1) + next, [][]byte{small}, nil},
		{"out of order", strings.Join(swapped, "") + next, [][]byte{small}, nil},
		{"one twice", seqs[0] + seqs[1] + strings.Join(seqs[1:], "") + next, [][]byte{small}, nil},
		{"begun again", seqs[0] + seqs[1] + whole, [][]byte{batch}, nil},
		{"another batch between", seqs[0] + seqs[1] + next + strings.Join(seqs[2:], ""), [][]byte{small}, nil},
		{"a piece cancelled", seqs[0] + seqs[1][:20] + "\x18" + strings.Join(seqs[2:], "") + next, [][]byte{small}, nil},
		{"inside tmux's wrapping", term.TmuxWrap(whole), nil, nil},
	} {
		for _, n := range []int{1, 7, 4096, 1 << 20} {
			batches, copies := joined(c.stream, n)
			if !slices.EqualFunc(batches, c.batches, bytes.Equal) || !slices.Equal(copies, c.copies) {
				t.Errorf("%s, in pieces of %d: %d batches and copies %q, want %d and %q", c.what, n, len(batches), copies, len(c.batches), c.copies)
			}
		}
	}
}

// textBatch is a batch of files of text as it travels, of names and texts
// in turn.
func textBatch(t *testing.T, front bool, namesAndTexts ...string) []byte {
	t.Helper()
	b := picture.Batch{Front: front}
	for i := 0; i+1 < len(namesAndTexts); i += 2 {
		b.Pictures = append(b.Pictures, picture.Picture{Name: namesAndTexts[i], Data: []byte(namesAndTexts[i+1])})
	}
	payload, err := b.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

// Files of text come in pieces of their own, joined apart from pictures': a
// batch of each comes out whole with the pieces of one between those of the
// other, and a scanner with nobody to take text passes them over.
func TestTextIsJoinedApart(t *testing.T) {
	pics := batchOf(t, true, 10_000, "chart")
	text := textBatch(t, true, "fetch.py", strings.Repeat("print('hi')\n", 1000))
	ps, ts := term.PictureShow(strings.Repeat("a1", 16), pics), term.TextShow(strings.Repeat("c3", 16), text)
	if len(ps) < 3 || len(ts) < 3 {
		t.Fatalf("%d and %d pieces: too few to test with", len(ps), len(ts))
	}
	var b strings.Builder
	for i := range max(len(ps), len(ts)) {
		if i < len(ps) {
			b.WriteString(ps[i])
		}
		if i < len(ts) {
			b.WriteString(ts[i])
		}
	}
	stream := b.String()
	for _, takesText := range []bool{true, false} {
		for _, n := range []int{1, 7, 4096, 1 << 20} {
			var s scanner
			jp, jt := joiner{now: time.Now}, joiner{now: time.Now}
			var gotP, gotT [][]byte
			f := finds{shown: func(p []byte) {
				if b := jp.add(p); b != nil {
					gotP = append(gotP, b)
				}
			}}
			if takesText {
				f.texts = func(p []byte) {
					if b := jt.add(p); b != nil {
						gotT = append(gotT, b)
					}
				}
			}
			for rest := stream; len(rest) > 0; {
				k := min(n, len(rest))
				s.feed([]byte(rest[:k]), f)
				rest = rest[k:]
			}
			wantT := [][]byte{text}
			if !takesText {
				wantT = nil
			}
			if !slices.EqualFunc(gotP, [][]byte{pics}, bytes.Equal) || !slices.EqualFunc(gotT, wantT, bytes.Equal) {
				t.Errorf("taking text %v, in pieces of %d: %d batches of pictures and %d of text", takesText, n, len(gotP), len(gotT))
			}
		}
	}
}

// A file of text for a person elsewhere opens behind their windows, with a
// notice that names it as text; what goes wrong is said so too.
func TestTextShower(t *testing.T) {
	s := newShowsOf(true)
	s.offer(textBatch(t, true, "fetch.py", "print('hi')\n"))
	got, said := s.settle(t)
	if len(got) != 1 || !got[0].Front || got[0].Pictures[0].Name != "fetch.py" || len(said) != 0 {
		t.Errorf("in front: %d batches, said %q", len(got), said)
	}
	s.offer(textBatch(t, false, "fetch.py", "a\n"))
	if _, said = s.settle(t); len(said) != 1 || said[0] != "box sent a text file, which is open behind this window: fetch.py." {
		t.Errorf("behind: said %q", said)
	}
	s.offer(textBatch(t, false, "fetch.py", "a\n", "notes.txt", "b\n"))
	if _, said = s.settle(t); len(said) != 1 || said[0] != "box sent 2 text files, which are open behind this window: fetch.py, notes." {
		t.Errorf("two behind: said %q", said)
	}
	s.fails = errors.New("open: no application knows how")
	s.offer(textBatch(t, true, "fetch.py", "a\n"))
	if _, said = s.settle(t); len(said) != 1 || said[0] != "Not every text file box sent was opened: open: no application knows how." {
		t.Errorf("a failure: said %q", said)
	}
	s.fails = nil
	s.offer([]byte("no batch at all\n"))
	if _, said = s.settle(t); len(said) != 1 || !strings.HasPrefix(said[0], "The text files box sent were not opened") {
		t.Errorf("no batch: said %q", said)
	}
}

// A piece that gnosh would not have written is none.
func TestReadPiece(t *testing.T) {
	name := strings.Repeat("0f", 16)
	full := base64.StdEncoding.EncodeToString(make([]byte, pieceBytes))
	for _, good := range []string{name + ";1;1;eA==", name + ";2;2;eA==", name + ";1;2;" + full, fmt.Sprintf("%s;%d;%d;%s", name, mostPieces-1, mostPieces, full)} {
		if _, _, _, _, ok := readPiece([]byte(good), mostPieces); !ok {
			t.Errorf("%.60q is not read", good)
		}
		if len(good) > maxPiece {
			t.Errorf("a good piece is %d bytes long, more than the scanner keeps", len(good))
		}
	}
	for _, bad := range []string{
		"", name, name + ";1;1", name + ";1;1;", name + ";0;1;eA==", name + ";2;1;eA==", name + ";-1;1;eA==", name + ";a;1;eA==",
		name + ";1;2;eA==", // not the last, and not full
		fmt.Sprintf("%s;1;%d;%s", name, mostPieces+1, full),
		name + ";1;1;e$==", strings.ToUpper(name) + ";1;1;eA==", name[:31] + ";1;1;eA==", "../../../../../../etc/passwd;1;1;eA==",
	} {
		if _, _, _, _, ok := readPiece([]byte(bad), mostPieces); ok {
			t.Errorf("%.60q is read as a piece", bad)
		}
	}
	// One longer than gnosh writes is not even kept, of pictures or of text.
	for _, body := range []string{term.PictureShowBody, term.TextShowBody} {
		long := "\x1b]" + body + name + ";1;1;" + strings.Repeat("A", 8192) + "\x07"
		var s scanner
		tooLong := func([]byte) { t.Errorf("%s: a piece that is too long was handed on", body) }
		s.feed([]byte(long), finds{shown: tooLong, texts: tooLong, copied: func(string) { t.Errorf("%s: a piece was taken for a copy", body) }})
		if cap(s.body) > keptRoom {
			t.Errorf("%s: the scanner keeps %d bytes of room", body, cap(s.body))
		}
	}
	// A batch of files of text comes in fewer pieces than one of pictures.
	if _, _, _, _, ok := readPiece([]byte(fmt.Sprintf("%s;1;%d;%s", name, mostTextPieces+1, full)), mostTextPieces); ok || mostTextPieces >= mostPieces {
		t.Errorf("a batch of text may come in %d pieces, and one of pictures in %d", mostTextPieces, mostPieces)
	}
	j := joiner{now: time.Now, most: mostTextPieces}
	if j.add([]byte(fmt.Sprintf("%s;1;%d;%s", name, mostTextPieces+1, full))) != nil || j.next != 0 {
		t.Error("the joiner of text began a batch of more pieces than text comes in")
	}
}

// A batch whose next piece is a long time coming has broken off.
func TestJoinerLetsGo(t *testing.T) {
	now := time.Unix(1e9, 0)
	j := joiner{now: func() time.Time { return now }}
	piece := func(s string) []byte {
		return []byte(strings.TrimSuffix(strings.TrimPrefix(s, "\x1b]"+term.PictureShowBody), "\x1b\\"))
	}
	seqs := term.PictureShow(strings.Repeat("c3", 16), batchOf(t, true, 5000, "x"))
	j.add(piece(seqs[0]))
	now = now.Add(pieceWait + time.Second)
	for _, s := range seqs[1:] {
		if j.add(piece(s)) != nil {
			t.Fatal("a batch that broke off came out")
		}
	}
	if j.data != nil || j.next != 0 {
		t.Error("what there was of it is kept")
	}
	var got []byte
	for _, s := range seqs {
		now = now.Add(pieceWait - time.Second)
		got = j.add(piece(s))
	}
	if got == nil {
		t.Error("a slow batch did not come out")
	}
}

// shows is a shower whose viewer keeps what it is asked to show.
type shows struct {
	*shower
	mu    sync.Mutex
	got   []picture.Batch
	said  []string
	fails error
	gate  chan struct{} // when not nil, each opening waits for one
}

func newShows() *shows { return newShowsOf(false) }

// newShowsOf is shows of pictures, or of files of text where text says so:
// a viewer of the other kind fails the test.
func newShowsOf(text bool) *shows {
	s := &shows{}
	show := func(ctx context.Context, b picture.Batch) ([]string, error) {
		if s.gate != nil {
			<-s.gate
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.got = append(s.got, b)
		return make([]string, len(b.Pictures)), s.fails
	}
	wrong := func(context.Context, picture.Batch) ([]string, error) {
		panic("opened with the viewer of the other kind")
	}
	o := Options{Show: show, ShowText: wrong, Notify: func(text string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.said = append(s.said, text)
	}}
	if text {
		o.Show, o.ShowText = wrong, show
	}
	s.shower = newShower(o, "box", text)
	return s
}

// settle waits until nothing is being opened, and returns what was shown
// and said.
func (s *shows) settle(t *testing.T) (got []picture.Batch, said []string) {
	t.Helper()
	for range 500 {
		s.shower.mu.Lock()
		busy := s.busy
		s.shower.mu.Unlock()
		if !busy {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	time.Sleep(10 * time.Millisecond) // (a notice of its own goes up beside)
	s.mu.Lock()
	defer s.mu.Unlock()
	got, said = s.got, s.said
	s.got, s.said = nil, nil
	return got, said
}

// Pictures for a person at the terminal open and nothing is said; those
// for one who is elsewhere open behind their windows, with a notice that
// names them; and what goes wrong is said in a notice.
func TestShower(t *testing.T) {
	s := newShows()
	s.offer(batchOf(t, true, 0, "chart", "photo"))
	got, said := s.settle(t)
	if len(got) != 1 || !got[0].Front || len(got[0].Pictures) != 2 || !bytes.Equal(got[0].Pictures[1].Data, png1) || len(said) != 0 {
		t.Errorf("in front: %d batches, said %q", len(got), said)
	}
	s.offer(batchOf(t, false, 0, "chart"))
	if got, said = s.settle(t); len(got) != 1 || len(said) != 1 || said[0] != "box sent a picture, which is open behind this window: chart." {
		t.Errorf("behind: %d batches, said %q", len(got), said)
	}
	s.offer(batchOf(t, false, 0, "a", "b", "c\x1b[31m", "d", "e", "f"))
	if _, said = s.settle(t); len(said) != 1 || said[0] != "box sent 6 pictures, which are open behind this window: a, b, c[31m, d and 2 more." {
		t.Errorf("many behind: said %q", said)
	}
	s.fails = errors.New("open: no application knows how")
	s.offer(batchOf(t, true, 0, "chart"))
	if _, said = s.settle(t); len(said) != 1 || said[0] != "Not every picture box sent was opened: open: no application knows how." {
		t.Errorf("a failure: said %q", said)
	}
	s.fails = nil
	s.offer([]byte("no batch at all\n"))
	if got, said = s.settle(t); len(got) != 0 || len(said) != 1 || !strings.Contains(said[0], "were not opened") {
		t.Errorf("no batch: %d shown, said %q", len(got), said)
	}
}

// No more are opened in a minute than a person could have asked for, and
// no more wait than a few: the rest is let go, said once a minute.
func TestShowerHasItsFill(t *testing.T) {
	s := newShows()
	now := time.Unix(1e9, 0)
	s.shower.now = func() time.Time { return now }
	names := strings.Fields(strings.Repeat("p ", picture.MostCount))
	shown := 0
	var said []string
	for range 6 {
		s.offer(batchOf(t, true, 0, names...))
		g, w := s.settle(t)
		shown, said = shown+len(g), append(said, w...)
	}
	if shown != mostShownAMinute/picture.MostCount {
		t.Errorf("%d batches of %d pictures were opened in a minute", shown, picture.MostCount)
	}
	if len(said) != 1 || !strings.Contains(said[0], "box sends more pictures than gnosh ssh opens in a minute") {
		t.Errorf("said %q", said)
	}
	now = now.Add(time.Minute)
	for range mostBatchesAMinute + 3 {
		s.offer(batchOf(t, true, 0, "p"))
		g, w := s.settle(t)
		shown, said = shown+len(g), append(said, w...)
	}
	if shown != mostShownAMinute/picture.MostCount+mostBatchesAMinute || len(said) != 2 {
		t.Errorf("after a minute: %d batches in all, said %q", shown, said)
	}

	// While one is being opened, a few wait.
	w := newShows()
	w.gate = make(chan struct{})
	for range mostWaiting + 4 {
		w.offer(batchOf(t, true, 0, "p"))
		time.Sleep(5 * time.Millisecond)
	}
	close(w.gate)
	if got, said := w.settle(t); len(got) != mostWaiting+1 || len(said) != 1 {
		t.Errorf("with one under way %d were opened and %q said, want %d and one notice", len(got), said, mostWaiting+1)
	}
}

// Fewer windows of text open in a minute than pictures, each file one: the
// rest is let go, and said once.
func TestTextShowerHasItsFill(t *testing.T) {
	s := newShowsOf(true)
	now := time.Unix(1e9, 0)
	s.shower.now = func() time.Time { return now }
	var namesAndTexts []string
	for i := range 8 {
		namesAndTexts = append(namesAndTexts, fmt.Sprintf("f%d.py", i), "x\n")
	}
	opened := 0
	var said []string
	for range 4 {
		s.offer(textBatch(t, true, namesAndTexts...))
		g, w := s.settle(t)
		for _, b := range g {
			opened += len(b.Pictures)
		}
		said = append(said, w...)
	}
	if opened != 16 || opened > mostTextsAMinute {
		t.Errorf("%d files of text were opened in a minute, the most being %d", opened, mostTextsAMinute)
	}
	if len(said) != 1 || !strings.Contains(said[0], "box sends more text files than gnosh ssh opens in a minute") {
		t.Errorf("said %q", said)
	}
}

// The end of ssh waits a moment for what is being opened, and no longer;
// nothing that comes after is opened.
func TestShowerEnds(t *testing.T) {
	s := newShows()
	s.finish(time.Second)
	s.offer(batchOf(t, true, 0, "late"))
	if got, _ := s.settle(t); len(got) != 0 {
		t.Error("a batch was opened after the end")
	}
	w := newShows()
	w.gate = make(chan struct{})
	defer close(w.gate)
	w.offer(batchOf(t, true, 0, "slow"))
	began := time.Now()
	w.finish(50 * time.Millisecond)
	if d := time.Since(began); d < 40*time.Millisecond || d > 3*time.Second {
		t.Errorf("the end took %v", d)
	}
}

// noisePNG is a PNG of n by n pixels of noise, which no encoder makes
// small.
func noisePNG(t *testing.T, n int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	rnd := rand.New(rand.NewPCG(8, 9))
	for i := range img.Pix {
		img.Pix[i] = uint8(rnd.Uint32())
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
