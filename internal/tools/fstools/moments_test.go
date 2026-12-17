package fstools

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// The tests of what moves (moments.go, spec/DECISIONS.md item 450). Jae, 16
// December 2026, of a chat on a machine at home: "I have repeatedly asked
// [it] to make the animations more realistic, but none of them are."

// The colours of the test pictures.
var (
	testWhite = color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	testRed   = color.RGBA{R: 0xff, A: 0xff}
	testBlue  = color.RGBA{B: 0xff, A: 0xff}
	testClear = color.RGBA{}
)

// slidingGIF is a GIF of n frames, w by h, each a tenth of a second long:
// a white ground on which a red square of size by size stands size further
// to the right in each frame.
func slidingGIF(t *testing.T, n, w, h, size int) []byte {
	t.Helper()
	g := &gif.GIF{Config: image.Config{Width: w, Height: h}}
	for i := range n {
		frame := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{testWhite, testRed})
		for y := range size {
			for x := range size {
				frame.SetColorIndex(i*size+x, y, 1)
			}
		}
		g.Image = append(g.Image, frame)
		g.Delay = append(g.Delay, 10)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// pictureOf is the one picture a result holds, decoded.
func pictureOf(t *testing.T, res core.ToolResult) image.Image {
	t.Helper()
	for _, b := range res.Content {
		if b.Type == core.BlockImage {
			img, _, err := image.Decode(bytes.NewReader(b.Data))
			if err != nil {
				t.Fatalf("the picture handed on does not decode: %v", err)
			}
			return img
		}
	}
	t.Fatalf("the result holds no picture: %s", core.TextOf(res.Content))
	return nil
}

// isRed reports whether the pixel of img at x, y is the test red.
func isRed(img image.Image, x, y int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return r > 0xc000 && g < 0x4000 && b < 0x4000
}

// His case: the model reads the animation it made. A GIF of twelve frames
// goes on as nine moments of it in one picture, the first frame and the
// last among them, in their order, with the times they begin; before, the
// model was shown the first frame alone, the moment before anything moves.
func TestReadShowsAGIFAsMoments(t *testing.T) {
	f := newFixture(t, Options{})
	// Twelve frames of 120 by 40: the square of 10 moves from x 0 to x 110.
	p := f.file("ball.gif", string(slidingGIF(t, 12, 120, 40, 10)))
	res := f.run(f.read, in{"file_path": p})
	text := core.TextOf(res.Content)
	mustContain(t, text, "a GIF image", "120x40, of 12 frames over 1.20 s", "Shown are 9 moments of it in one picture",
		"from left to right and from the top down", "0.00, ", " and 1.10 s")
	mustNotContain(t, text, "first frame")

	sheet := pictureOf(t, res)
	// Three columns of moments 120 wide, with the gap around each.
	if got, want := sheet.Bounds().Dx(), 3*120+4*momentsGap; got != want {
		t.Fatalf("the picture of moments is %d wide, want %d", got, want)
	}
	cell := func(k int) (x, y int) {
		return momentsGap + (k%3)*(120+momentsGap), momentsGap + (k/3)*(40+7*2+8+momentsGap)
	}
	// The first moment is the first frame: the square at the left edge.
	x, y := cell(0)
	if !isRed(sheet, x+5, y+5) || isRed(sheet, x+115, y+5) {
		t.Errorf("the first moment does not show the first frame")
	}
	// The last moment is the last frame: the square at the right edge.
	x, y = cell(8)
	if !isRed(sheet, x+115, y+5) || isRed(sheet, x+5, y+5) {
		t.Errorf("the last moment does not show the last frame")
	}
	// In between the square moves on, moment after moment.
	last := -1
	for k := range 9 {
		x, y := cell(k)
		at := -1
		for dx := 5; dx < 120; dx += 10 {
			if isRed(sheet, x+dx, y+5) {
				at = dx
				break
			}
		}
		if at <= last {
			t.Errorf("moment %d shows the square at %d, no further on than the moment before (%d)", k+1, at, last)
		}
		last = at
	}
	// Its time stands under each moment, in white on the dark ground.
	x, y = cell(0)
	marked := false
	for dy := 40 + 4; dy < 40+4+14 && !marked; dy++ {
		for dx := range 60 {
			if r, g, b, _ := sheet.At(x+dx, y+dy).RGBA(); r > 0xf000 && g > 0xf000 && b > 0xf000 {
				marked = true
				break
			}
		}
	}
	if !marked {
		t.Errorf("no time is written under the first moment")
	}

	file, _ := metaOf(t, res, "file").(map[string]any)
	if file["frames"] != 12 || file["moments"] != 9 {
		t.Errorf("the result's record says frames %v, moments %v, want 12 and 9", file["frames"], file["moments"])
	}
}

// A frame of a GIF may cover a part of the picture only, and say what
// becomes of its part before the next frame: left as it is, cleared, or
// put back as it was. Each moment shows the picture as a viewer of the GIF
// does at that moment.
func TestMomentsLayFramesOverOneAnother(t *testing.T) {
	pal := color.Palette{testClear, testRed, testBlue, testWhite}
	full := image.NewPaletted(image.Rect(0, 0, 40, 20), pal)
	for i := range full.Pix {
		full.Pix[i] = 3
	}
	patch := func(x int, c uint8) *image.Paletted {
		p := image.NewPaletted(image.Rect(x, 0, x+10, 10), pal)
		for i := range p.Pix {
			p.Pix[i] = c
		}
		return p
	}
	g := &gif.GIF{
		Config: image.Config{Width: 40, Height: 20},
		Image:  []*image.Paletted{full, patch(0, 1), patch(10, 2), patch(20, 1), patch(30, 2)},
		Delay:  []int{10, 10, 10, 10, 10},
		// The white ground stays; the red patch at 0 stays; the blue one at
		// 10 is cleared after it; the red one at 20 is taken back after it.
		Disposal: []byte{gif.DisposalNone, gif.DisposalNone, gif.DisposalBackground, gif.DisposalPrevious, gif.DisposalNone},
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	m, ok, err := gifMoments(context.Background(), b.Bytes(), imageEdge, 1<<20)
	if err != nil || !ok {
		t.Fatalf("gifMoments: ok %v, err %v", ok, err)
	}
	if m.frames != 5 || len(m.times) != 5 {
		t.Fatalf("%d frames, %d moments, want 5 and 5", m.frames, len(m.times))
	}
	sheet, err := png.Decode(bytes.NewReader(m.data))
	if err != nil {
		t.Fatal(err)
	}
	// What the picture shows at x, 5 in moment k: r red, b blue, w white, c
	// clear (white, as what shows through is white on the sheet).
	// (A moment of 40 across stands in a column as wide as its time, 72.)
	look := func(k, x int) byte {
		cx := momentsGap + (k%3)*(72+momentsGap) + x
		cy := momentsGap + (k/3)*(20+momentsStrip+momentsGap) + 5
		r, g, bl, _ := sheet.At(cx, cy).RGBA()
		switch {
		case r > 0xc000 && g < 0x4000:
			return 'r'
		case bl > 0xc000 && g < 0x4000:
			return 'b'
		}
		return 'w'
	}
	want := []string{
		"wwww", // the ground alone
		"rwww", // the red patch at 0
		"rbww", // the blue one beside it
		"rwrw", // the blue one cleared, the red one at 20
		"rwwb", // the red one at 20 taken back, the blue one at 30
	}
	for k, w := range want {
		got := string([]byte{look(k, 5), look(k, 15), look(k, 25), look(k, 35)})
		if got != w {
			t.Errorf("moment %d shows %q across its four parts, want %q", k+1, got, w)
		}
	}
}

// A GIF of one frame is a still, and goes on as it did.
func TestReadShowsAGIFOfOneFrameAsItIs(t *testing.T) {
	f := newFixture(t, Options{})
	p := f.file("still.gif", string(slidingGIF(t, 1, 60, 40, 10)))
	res := f.run(f.read, in{"file_path": p})
	text := core.TextOf(res.Content)
	mustContain(t, text, "a GIF image")
	mustNotContain(t, text, "moments", "frame")
	if b := res.Content[len(res.Content)-1]; b.MediaType != "image/gif" {
		t.Errorf("the still GIF went on as %s, want as it is", b.MediaType)
	}
}

// A GIF with more frames or pixels than are decoded here goes on as its
// first frame, and the model is told that it sees no more of it: without
// that it took the still for the whole.
func TestReadSaysWhenAGIFIsShownAsItsFirstFrame(t *testing.T) {
	old := gifPixelsMost
	gifPixelsMost = 1000
	defer func() { gifPixelsMost = old }()
	f := newFixture(t, Options{})
	p := f.file("big.gif", string(slidingGIF(t, 6, 120, 40, 10)))
	res := f.run(f.read, in{"file_path": p})
	mustContain(t, core.TextOf(res.Content), "a GIF image", "it has 6 frames, which could not be shown as moments here, so only its first frame is shown")
}

// The same for a GIF whose data is cut short after its first frames: what
// can be decoded of it is shown, and said to be its first frame.
func TestReadShowsACutGIFAsItsFirstFrame(t *testing.T) {
	f := newFixture(t, Options{})
	whole := slidingGIF(t, 6, 120, 40, 10)
	p := f.file("cut.gif", string(whole[:len(whole)*2/3]))
	res := f.run(f.read, in{"file_path": p})
	text := core.TextOf(res.Content)
	mustContain(t, text, "a GIF image", "only its first frame is shown")
	mustNotContain(t, text, "Shown are")
}

// gifParts finds the frames without decoding them, each with how long it
// is shown, and stops at data that is not laid out as a GIF: cut anywhere,
// it neither fails nor runs past the end, and no cut GIF passes for whole.
func TestGIFPartsFindsFramesAndTakesAnyCut(t *testing.T) {
	whole := slidingGIF(t, 5, 30, 20, 5)
	head, parts, pixels, ok := gifParts(whole)
	if !ok || len(parts) != 5 || pixels != 5*30*20 {
		t.Fatalf("gifParts = %d frames, %d pixels, ok %v; want 5, %d, true", len(parts), pixels, ok, 5*30*20)
	}
	for i, p := range parts {
		if p.delay != 10 {
			t.Errorf("frame %d is shown for %d hundredths of a second, want 10", i+1, p.delay)
		}
		// Each frame, with what all share and the trailer, is a GIF of its
		// own: that is how it is decoded.
		one := append(append(append([]byte{}, head...), p.bytes...), 0x3B)
		g, err := gif.DecodeAll(bytes.NewReader(one))
		if err != nil || len(g.Image) != 1 {
			t.Fatalf("frame %d does not decode by itself: %v", i+1, err)
		}
	}
	for cut := range len(whole) {
		if _, parts, _, ok := gifParts(whole[:cut]); ok || len(parts) > 5 {
			t.Fatalf("cut at %d of %d: %d frames, ok %v", cut, len(whole), len(parts), ok)
		}
	}
	if _, _, _, ok := gifParts([]byte("GIF89a and then nothing a GIF holds")); ok {
		t.Errorf("text that begins as a GIF was taken for one")
	}
}

// What a frame costs is its own part of the picture, never the whole of
// it: a small file of very many small frames on a very large picture, each
// to be taken back after it is shown, is laid out in the time of its
// frames. (With the whole picture kept and put back at each frame, this
// one moved some 140 GB.)
func TestMomentsOfManySmallFramesOnALargePicture(t *testing.T) {
	const side, n = 3000, 2000
	pal := color.Palette{testClear, testRed}
	g := &gif.GIF{Config: image.Config{Width: side, Height: side}}
	for i := range n {
		frame := image.NewPaletted(image.Rect(i, i, i+1, i+1), pal)
		frame.Pix[0] = 1
		g.Image = append(g.Image, frame)
		g.Delay = append(g.Delay, 2)
		g.Disposal = append(g.Disposal, gif.DisposalPrevious)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m, ok, err := gifMoments(ctx, b.Bytes(), imageEdge, 5<<20)
	if err != nil || !ok {
		t.Fatalf("gifMoments: ok %v, err %v", ok, err)
	}
	if m.frames != n || len(m.times) != momentsMost {
		t.Errorf("%d frames, %d moments, want %d and %d", m.frames, len(m.times), n, momentsMost)
	}
}

// An animated PNG is decoded, by Go and by a model's server, as its first
// frame: the model is told.
func TestReadSaysAnAnimatedPNGIsItsFirstFrame(t *testing.T) {
	f := newFixture(t, Options{})
	var still bytes.Buffer
	if err := png.Encode(&still, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	raw := still.Bytes()
	// The animation chunk goes after the header chunk, which ends at byte
	// 33: a length, the name, eight bytes (2 frames, played without end)
	// and the checksum of name and bytes.
	body := append([]byte("acTL"), 0, 0, 0, 2, 0, 0, 0, 0)
	chunk := binary.BigEndian.AppendUint32(nil, 8)
	chunk = append(chunk, body...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(body))
	moving := append(append(append([]byte{}, raw[:33]...), chunk...), raw[33:]...)

	text := core.TextOf(f.run(f.read, in{"file_path": f.file("moving.png", string(moving))}).Content)
	mustContain(t, text, "a PNG image", "it is animated, and only its first frame is shown")
	text = core.TextOf(f.run(f.read, in{"file_path": f.file("still.png", string(raw))}).Content)
	mustNotContain(t, text, "animated")
}

// A video is no picture Read can show, and "a binary file: look at it with
// xxd" told an agent nothing of how to see what it had rendered. The
// refusal says what the file is and gives the command that makes one
// picture of moments of it, with the path as a shell reads it.
func TestReadRefusesAVideoWithTheWayToLookAtIt(t *testing.T) {
	f := newFixture(t, Options{})
	mp4 := "\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isomiso2" + strings.Repeat("\x00\x01\x02\x03", 64)
	p := f.file("out/the clip.mp4", mp4)
	got := f.fails(f.read, in{"file_path": p}, "is a video (MP4, ", "does not show", "make one picture of moments of it",
		"ffmpeg -v error -y -i '"+p+"' -vf \"fps=2,scale=480:-1,tile=4x3\" -frames:v 1 /tmp/moments.png", "read that picture")
	mustNotContain(t, got, "xxd", "looks like a binary file")

	// Told by how it begins, and by its name where that does not tell.
	for _, c := range []struct{ name, head, kind string }{
		{"a.mov", "\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00", "QuickTime"},
		{"b.webm", "\x1a\x45\xdf\xa3\x01\x00\x00\x00", "WebM or Matroska"},
		{"c.bin", "RIFF\x00\x00\x00\x00AVI LIST", "AVI"},
		{"d.mpg", "\x00\x00\x01\xba\x44\x00\x04\x00", "MPEG"},
		{"e.dat", "\x00\x00\x01\xba\x44\x00\x04\x00", ""},
		{"f.ts", "\x47\x40\x00\x10\x00\x00\xb0\x0d", "MPEG"},
		{"g.m2ts", "\x00\x00\x00\x00\x47\x40\x00\x10", "MPEG"},
		// A name alone does not make a video of what begins otherwise.
		{"h.ts", "\xff\xfec\x00o\x00n\x00s\x00t\x00", ""},
		{"i.mpg", "\x7fELF\x02\x01\x01\x00", ""},
		{"j.mp4", "\x00\x01\x02\x03\x04\x05\x06\x07", "MP4"},
	} {
		if got := videoKind([]byte(c.head), c.name); got != c.kind {
			t.Errorf("videoKind of %s = %q, want %q", c.name, got, c.kind)
		}
	}
	// A file of text named as a video's is read as text: only what looks
	// binary is asked whether it is a video.
	text := f.ok(f.read, in{"file_path": f.file("notes.ts", "const x = 1\n")})
	mustContain(t, text, "const x = 1")
	// And a TypeScript file in UTF-16, which looks binary, is still told to
	// be text in UTF-16, with the way to read it.
	utf16 := "\xff\xfe" + strings.Join(strings.Split("const x = 1\n", ""), "\x00") + "\x00"
	got = f.fails(f.read, in{"file_path": f.file("wide.ts", utf16)}, "UTF-16", "iconv")
	mustNotContain(t, got, "video")
	// What is binary and no video is refused as before.
	f.fails(f.read, in{"file_path": f.file("blob.dat", "\x00\x01\x02\x03\x04\x05\x06\x07")}, "looks like a binary file", "xxd")
}

// The times of the moments read as a list.
func TestMomentTimes(t *testing.T) {
	for _, c := range []struct {
		times []float64
		want  string
	}{
		{nil, ""},
		{[]float64{0}, "0.00 s"},
		{[]float64{0, 0.5}, "0.00 and 0.50 s"},
		{[]float64{0, 0.5, 1.25}, "0.00, 0.50 and 1.25 s"},
	} {
		if got := momentTimes(c.times); got != c.want {
			t.Errorf("momentTimes(%v) = %q, want %q", c.times, got, c.want)
		}
	}
}
