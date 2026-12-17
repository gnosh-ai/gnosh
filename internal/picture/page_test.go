package picture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"html"
	"image"
	"image/color"
	"image/gif"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests of what moves (spec/DECISIONS.md item 451).

// shades are the colours of the test animation's frames, in their order: no
// two that follow one another are alike, and none is near a page's white or
// black.
var shades = []color.RGBA{{R: 0xe0, A: 0xff}, {G: 0xb0, A: 0xff}, {B: 0xe0, A: 0xff}}

// anim is a GIF of n frames, w by h, each all of one shade and shown for
// delay hundredths of a second, over and over.
func anim(t *testing.T, n, w, h, delay int) []byte {
	t.Helper()
	g := &gif.GIF{}
	for i := range n {
		// (A palette of its own for each frame, so that the file holds
		// colours for all and colours for one.)
		g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{shades[i%len(shades)], color.Black}))
		g.Delay = append(g.Delay, delay)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// animatedPNG is a PNG with the chunk that says it is an animation, put in
// at byte at: 33 is the end of its header.
func animatedPNG(t *testing.T, at int) []byte {
	t.Helper()
	raw := dot(t, "png", 4, 3)
	if at < 0 {
		at += len(raw)
	}
	// (Two frames, played without end.)
	body := append([]byte("acTL"), 0, 0, 0, 2, 0, 0, 0, 0)
	chunk := append(binary.BigEndian.AppendUint32(nil, 8), body...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(body))
	return slices.Concat(raw[:at], chunk, raw[at:])
}

// extendedWebP is the form of a WebP whose header holds flags.
func extendedWebP(flags byte) []byte {
	return append([]byte("RIFF\x16\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00"), flags, 0, 0, 0, 0, 0, 0, 0, 0, 0)
}

// What moves is told from how its file is laid out.
func TestMoves(t *testing.T) {
	two := anim(t, 2, 20, 10, 10)
	// Where the second frame begins: after the first one's data.
	second := bytes.LastIndexByte(two, 0x2C)
	for what, c := range map[string]struct {
		data []byte
		want bool
	}{
		"nothing":                              {nil, false},
		"words":                                {[]byte("GIF89a and then nothing a GIF holds"), false},
		"a PNG":                                {dot(t, "png", 4, 3), false},
		"a JPEG":                               {dot(t, "jpeg", 4, 3), false},
		"a WebP":                               {dot(t, "webp", 4, 3), false},
		"a GIF of one frame":                   {anim(t, 1, 20, 10, 10), false},
		"a GIF of two":                         {two, true},
		"a GIF of many":                        {anim(t, 40, 20, 10, 10), true},
		"a GIF cut in its second frame":        {two[:second+12], true},
		"a GIF cut before it":                  {two[:second], false},
		"an animated PNG":                      {animatedPNG(t, 33), true},
		"a PNG that says so after its picture": {animatedPNG(t, -12), false},
		"a PNG with a chunk longer than the file":      {append([]byte("\x89PNG\r\n\x1a\n\xff\xff\xff\xffIHDR"), make([]byte, 40)...), false},
		"an animated WebP":                             {extendedWebP(0x02), true},
		"a WebP with a longer header that does not":    {extendedWebP(0x10), false},
		"a WebP cut before its flags":                  {extendedWebP(0x02)[:20], false},
		"a file that is no picture but says it is one": {[]byte("not a picture: acTL \x2c\x2c"), false},
	} {
		if got := Moves(c.data); got != c.want {
			t.Errorf("%s: it moves: %v, want %v", what, got, c.want)
		}
	}
	// Cut anywhere, it neither fails nor counts a frame that is not there.
	for n := range len(two) {
		if Moves(two[:n]) && n <= second {
			t.Fatalf("cut at %d, before the second frame at %d, it moves", n, second)
		}
	}
}

// onPage are the files the pictures on a page are in, in their order.
func onPage(t *testing.T, path string) (body string, files []string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`<img src="([^"]*)"`).FindAllStringSubmatch(string(b), -1) {
		name, err := url.PathUnescape(html.UnescapeString(m[1]))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, filepath.Join(filepath.Dir(path), name))
	}
	return string(b), files
}

// Preview shows an animation as stills. So where that is what opens
// pictures, a batch with an animation in it is opened as one page of all its
// pictures, which lies with them in their folder and is as private; a batch
// of stills is opened as it was, and so is an animation where the machine's
// own program plays it.
func TestWhatMovesOpensAsAPage(t *testing.T) {
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	walk, chart := anim(t, 3, 30, 10, 10), dot(t, "png", 3, 3)
	moving := Batch{Front: true, Pictures: []Picture{{Name: "chart #1 at 50%", Data: chart}, {Name: "the walk.gif", Data: walk}, {Name: "the walk", Data: animatedPNG(t, 33)}}}

	v, opened, fronts := viewer(t, now)
	v.Stills = true
	files, err := v.Show(context.Background(), moving)
	if err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 1 || len((*opened)[0]) != 1 || !(*fronts)[0] {
		t.Fatalf("opened were %q, front %v, want one page", *opened, *fronts)
	}
	path := (*opened)[0][0]
	if want := filepath.Join(filepath.Dir(files[0]), "pictures.html"); path != want {
		t.Errorf("opened was %s, want %s", path, want)
	}
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the page: %v, %v", info.Mode(), err)
	}
	body, shown := onPage(t, path)
	if !slices.Equal(shown, files) || len(files) != 3 {
		t.Errorf("on the page are %q, and the pictures are %q", shown, files)
	}
	if got, err := os.ReadFile(shown[1]); err != nil || !bytes.Equal(got, walk) {
		t.Errorf("the animation on the page is not the one that came: %d bytes, %v", len(got), err)
	}
	for _, want := range []string{"<title>chart #1 at 50% and 2 more</title>", "<figcaption>the walk</figcaption>", "<figcaption>the walk 2</figcaption>"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page has no %s:\n%s", want, body)
		}
	}

	// Stills alone, and a machine whose own program plays what moves.
	v, opened, _ = viewer(t, now)
	v.Stills = true
	if files, err = v.Show(context.Background(), Batch{Pictures: []Picture{{Name: "a", Data: chart}, {Name: "b", Data: dot(t, "gif", 4, 4)}}}); err != nil || len(*opened) != 1 || !slices.Equal((*opened)[0], files) {
		t.Errorf("stills are opened as %q, want %q (%v)", *opened, files, err)
	}
	v, opened, _ = viewer(t, now)
	if files, err = v.Show(context.Background(), moving); err != nil || len(*opened) != 1 || !slices.Equal((*opened)[0], files) {
		t.Errorf("where no page is needed, opened were %q, want %q (%v)", *opened, files, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(files[0]), pageName)); err == nil {
		t.Error("where no page is needed, one is written")
	}
}

// The page runs nothing and takes nothing from a network: its policy lets
// it show pictures from files, in its own style, and no more.
func TestPagePolicy(t *testing.T) {
	body := string(page([]string{"/d/a.gif"}))
	if m := regexp.MustCompile(`<script|javascript:|https?://|unsafe|\son[a-z]+=`).FindString(body); m != "" {
		t.Errorf("the page holds %q:\n%s", m, body)
	}
	policy := regexp.MustCompile(`<meta http-equiv="Content-Security-Policy" content="([^"]*)">`).FindStringSubmatch(body)
	style := regexp.MustCompile(`(?s)<style>(.*)</style>`).FindStringSubmatch(body)
	if policy == nil || style == nil {
		t.Fatalf("no policy or no style:\n%s", body)
	}
	sum := sha256.Sum256([]byte(style[1]))
	want := "default-src 'none'; img-src file:; style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; base-uri 'none'; form-action 'none'"
	if policy[1] != want {
		t.Errorf("the policy is\n%s\nwant\n%s", policy[1], want)
	}
	if strings.Index(body, "Content-Security-Policy") > strings.Index(body, "<style>") {
		t.Error("the policy comes after what it is to hold")
	}
}

// Whatever a picture is called, the page shows the file it is kept in, and
// its name adds no markup.
func FuzzPage(f *testing.F) {
	for _, s := range []string{"a.gif", `"><script>alert(1)</script>`, "javascript:alert(1)", "..%2f..%2fx", "a#b?c=d&amp;e", "100% \u202egnp", "사진", "'", "&lt;", "http://example.com/x"} {
		f.Add(s)
	}
	tags := regexp.MustCompile(`<[^<>]*>`)
	plain := len(tags.FindAllString(string(page([]string{"d/a.gif"})), -1))
	f.Fuzz(func(t *testing.T, name string) {
		file := filepath.Join("d", fileName(name)+".gif")
		body := string(page([]string{file}))
		if got := len(tags.FindAllString(body, -1)); got != plain {
			t.Fatalf("%q makes a page of %d tags, want %d:\n%s", name, got, plain, body)
		}
		src := regexp.MustCompile(`<img src="([^"]*)" alt="`).FindStringSubmatch(body)
		if src == nil {
			t.Fatalf("%q: no picture on the page:\n%s", name, body)
		}
		u, err := url.Parse(html.UnescapeString(src[1]))
		if err != nil || u.Scheme != "" || u.Host != "" || u.RawQuery != "" || u.Fragment != "" || filepath.Join("d", u.Path) != file {
			t.Fatalf("%q: the page shows %q (%v), and the file is %q", name, src[1], err, file)
		}
	})
}
