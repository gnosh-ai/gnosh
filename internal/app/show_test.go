package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/gnosh-ai/gnosh/internal/picture"
)

// noise is a picture of w by h pixels that no encoder makes small.
func noise(w, h int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	rnd := rand.New(rand.NewPCG(3, 4))
	for i := 0; i < len(img.Pix); i += 4 {
		v := rnd.Uint32()
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = uint8(v), uint8(v>>8), uint8(v>>16), 255
	}
	return img
}

// fileOf is img as a file of the kind given.
func fileOf(t *testing.T, kind string, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	var err error
	switch kind {
	case "png":
		err = png.Encode(&b, img)
	case "jpeg":
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: 100})
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// moving is a GIF of n frames of noise, w by h.
func moving(t *testing.T, n, w, h int) []byte {
	t.Helper()
	var pal color.Palette
	for i := range 256 {
		pal = append(pal, color.Gray{Y: uint8(i)})
	}
	rnd := rand.New(rand.NewPCG(5, 6))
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
	return b.Bytes()
}

// webp is the form of a WebP of about n bytes.
func webp(n int) []byte {
	body := append([]byte("WEBPVP8L"), make([]byte, n)...)
	binary.LittleEndian.PutUint32(body[8:], uint32(n-4))
	out := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body)))
	return append(out, body...)
}

// A picture goes as it is when it is small enough to; a larger one is made
// smaller, and stays a picture; a GIF keeps its frames and a WebP its
// bytes, up to the most that goes; and one that cannot go says why.
func TestFitPicture(t *testing.T) {
	ctx := context.Background()
	for what, data := range map[string][]byte{
		"a small PNG":                   fileOf(t, "png", image.NewGray(image.Rect(0, 0, 100, 50))),
		"a PNG as long as goes":         fileOf(t, "png", image.NewGray(image.Rect(0, 0, showEdge, 10))),
		"a JPEG of a megabyte and more": fileOf(t, "jpeg", noise(800, 600)),
		"a GIF that moves":              moving(t, 12, 500, 500),
		"a WebP":                        webp(3 << 20),
	} {
		if what == "a GIF that moves" && len(data) <= showBytes {
			t.Fatalf("the GIF has %d bytes: too few to test with", len(data))
		}
		if got, err := fitPicture(ctx, data); err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s of %d bytes goes as %d (%v), want as it is", what, len(data), len(got), err)
		}
	}
	for what, data := range map[string][]byte{
		"a long PNG":   fileOf(t, "png", image.NewGray(image.Rect(0, 0, 4000, 1000))),
		"a heavy PNG":  fileOf(t, "png", noise(1100, 1000)),
		"a heavy JPEG": fileOf(t, "jpeg", noise(3000, 2000)),
	} {
		got, err := fitPicture(ctx, data)
		if err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		w, h := picture.Size(got)
		if _, ok := picture.Kind(got); !ok || max(w, h) > showEdge || w == 0 || len(got) >= len(data) || len(got) > picture.Most {
			t.Errorf("%s of %d bytes goes as %d bytes, %d by %d", what, len(data), len(got), w, h)
		}
	}
	if _, err := fitPicture(ctx, webp(picture.Most+1)); err == nil || !strings.Contains(err.Error(), "a WebP is not made smaller here") {
		t.Errorf("a WebP that is too large: %v", err)
	}
	// Of a GIF that is too large to go whole, its first frame.
	if got, err := fitPicture(ctx, moving(t, 40, 500, 500)); err != nil || picture.Type(got) == "image/gif" {
		t.Errorf("a GIF that is too large goes as %s (%v)", picture.Type(got), err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := fitPicture(stopped, fileOf(t, "png", image.NewGray(image.Rect(0, 0, 4000, 1000)))); err == nil {
		t.Error("one that was stopped goes")
	}
}

// The newest of a file's pictures stands for it, and the newest version of
// a deliverable for its label; a picture without a file is always its own.
func TestOncePerPicture(t *testing.T) {
	ps := []sessionPicture{
		{name: "a", path: "/a"}, {name: "shot"}, {name: "Chart", path: "/v1", delivered: true},
		{name: "a again", path: "/a"}, {name: "shot"}, {name: "the  chart", path: "/other", delivered: true},
		{name: "chart", path: "/v2", delivered: true}, {name: "chart", path: "/looked"},
	}
	var got []string
	for _, p := range once(ps) {
		got = append(got, p.name+p.path)
	}
	if want := []string{"shot", "a again/a", "shot", "the  chart/other", "chart/v2", "chart/looked"}; !slices.Equal(got, want) {
		t.Errorf("left are %q, want %q", got, want)
	}
}

// Many names are cut to the first few.
func TestNameList(t *testing.T) {
	for _, c := range []struct {
		names string
		want  string
	}{
		{"a", "a"}, {"a b", "a and b"}, {"a b c d e f", "a, b, c, d, e and f"}, {"a b c d e f g h", "a, b, c, d, e, f and 2 more"},
	} {
		if got := nameList(strings.Fields(c.names)); got != c.want {
			t.Errorf("%s: %q, want %q", c.names, got, c.want)
		}
	}
}
