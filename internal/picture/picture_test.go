package picture

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// dot is a picture of w by h pixels, as a file of the kind given.
func dot(t *testing.T, kind string, w, h int) []byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.White, color.Black})
	var b bytes.Buffer
	var err error
	switch kind {
	case "png":
		err = png.Encode(&b, img)
	case "jpeg":
		err = jpeg.Encode(&b, img, nil)
	case "gif":
		err = gif.Encode(&b, img, nil)
	case "webp":
		// (Go writes none: its header, and a chunk of the kind a picture
		// is in.)
		body := append([]byte("WEBPVP8L"), 8, 0, 0, 0, 0x2f, 0, 0, 0, 0, 0, 0, 0)
		b.WriteString("RIFF")
		_ = binary.Write(&b, binary.LittleEndian, uint32(len(body)))
		b.Write(body)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A batch comes out of Decode as it went into Encode, whatever its names
// hold.
func TestBatchTravels(t *testing.T) {
	in := Batch{Front: true, Pictures: []Picture{
		{Name: "a \"quoted\" name\nin two lines", Data: dot(t, "png", 3, 2)},
		{Name: "사진", Data: dot(t, "jpeg", 2, 2)},
		{Name: strings.Repeat("é", 400), Data: []byte("x")},
	}}
	payload, err := in.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.IndexByte(payload, '\n'); n < 0 || n > mostHeader {
		t.Errorf("the line in front is %d bytes long", n)
	}
	out, err := Decode(payload)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Front || len(out.Pictures) != 3 {
		t.Fatalf("came out as %d pictures, front %v", len(out.Pictures), out.Front)
	}
	for i, p := range out.Pictures {
		if !bytes.Equal(p.Data, in.Pictures[i].Data) {
			t.Errorf("picture %d is not what it was", i)
		}
	}
	if out.Pictures[0].Name != in.Pictures[0].Name || out.Pictures[1].Name != "사진" {
		t.Errorf("the names came out as %q and %q", out.Pictures[0].Name, out.Pictures[1].Name)
	}
	if got := out.Pictures[2].Name; got != strings.Repeat("é", mostName/2) {
		t.Errorf("a long name came out %d bytes long", len(got))
	}
	in.Front = false
	if payload, _ = in.Encode(); payload == nil {
		t.Fatal("no payload")
	}
	if out, err = Decode(payload); err != nil || out.Front {
		t.Errorf("front came out %v, %v", out.Front, err)
	}
}

// What is over a limit is not sent, and what comes is held to the same
// limits and to what it says of itself.
func TestBatchLimits(t *testing.T) {
	big := Picture{Data: make([]byte, Most+1)}
	most := Picture{Data: make([]byte, Most)}
	for what, b := range map[string]Batch{
		"nothing":            {},
		"an empty picture":   {Pictures: []Picture{{Name: "x"}}},
		"one too large":      {Pictures: []Picture{big}},
		"too many":           {Pictures: slices.Repeat([]Picture{{Data: []byte("x")}}, MostCount+1)},
		"too large together": {Pictures: slices.Repeat([]Picture{most}, MostBatch/Most+1)},
	} {
		if p, err := b.Encode(); err == nil {
			t.Errorf("%s: sent as %d bytes", what, len(p))
		}
	}
	if p, err := (Batch{Pictures: slices.Repeat([]Picture{most}, MostBatch/Most)}).Encode(); err != nil || len(p) > MostPayload {
		t.Errorf("the largest batch: %d bytes, %v", len(p), err)
	}
	for what, payload := range map[string]string{
		"nothing":                    "",
		"no line":                    `{"front":true,"pictures":[{"name":"a","size":1}]}`,
		"a line that is no JSON":     "hello\nx",
		"no picture":                 "{\"front\":true}\n",
		"more than it says":          "{\"pictures\":[{\"name\":\"a\",\"size\":1}]}\nxy",
		"less than it says":          "{\"pictures\":[{\"name\":\"a\",\"size\":3}]}\nxy",
		"a size of nothing":          "{\"pictures\":[{\"name\":\"a\",\"size\":0}]}\n",
		"a size below nothing":       "{\"pictures\":[{\"name\":\"a\",\"size\":-1},{\"name\":\"b\",\"size\":3}]}\nxy",
		"too many pictures":          "{\"pictures\":[" + strings.TrimSuffix(strings.Repeat(`{"size":1},`, MostCount+1), ",") + "]}\n" + strings.Repeat("x", MostCount+1),
		"a line longer than it goes": strings.Repeat(" ", mostHeader) + "{\"pictures\":[{\"size\":1}]}\nx",
	} {
		if b, err := Decode([]byte(payload)); err == nil {
			t.Errorf("%s: taken as %d pictures", what, len(b.Pictures))
		}
	}
}

// A picture is told by what is in it: what only begins as one, and what is
// something else whatever it is called, is none.
func TestKind(t *testing.T) {
	for kind, ending := range map[string]string{"png": ".png", "jpeg": ".jpg", "gif": ".gif", "webp": ".webp"} {
		data := dot(t, kind, 4, 3)
		if got, ok := Kind(data); !ok || got != ending {
			t.Errorf("a %s is told as %q, %v", kind, got, ok)
		}
		if w, h := Size(data); kind != "webp" && (w != 4 || h != 3) {
			t.Errorf("a %s of 4 by 3 is told as %d by %d", kind, w, h)
		}
		if _, ok := Kind(data[:12]); ok {
			t.Errorf("the first bytes of a %s pass for one", kind)
		}
	}
	for what, data := range map[string]string{
		"nothing":            "",
		"a page":             "<html><script>alert(1)</script></html>",
		"a program":          "\x7fELF\x02\x01\x01",
		"a script":           "#!/bin/sh\nrm -rf /\n",
		"an SVG":             `<svg xmlns="http://www.w3.org/2000/svg"/>`,
		"a PNG's mark alone": "\x89PNG\r\n\x1a\n" + strings.Repeat("pixels ", 100),
		"a JPEG's alone":     "\xff\xd8\xff and then words",
		"a WebP that is cut": string(dot(t, "webp", 1, 1)[:24]),
		"a WebP with sound":  "RIFF\x14\x00\x00\x00WEBPsnd \x08\x00\x00\x0012345678",
	} {
		if got, ok := Kind([]byte(data)); ok {
			t.Errorf("%s passes for a picture (%s)", what, got)
		}
	}
}

// A small file that claims more pixels than there is room for is not taken.
func TestKindOfAHugePicture(t *testing.T) {
	claims := func(side uint32) []byte {
		data := dot(t, "png", 4, 3)
		// (The width and the height of its first chunk, and the sum over it.)
		binary.BigEndian.PutUint32(data[16:], side)
		binary.BigEndian.PutUint32(data[20:], side)
		binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
		return data
	}
	if _, ok := Kind(claims(1 << 14)); !ok {
		t.Error("a picture of the most pixels is not taken")
	}
	for _, side := range []uint32{1<<14 + 1, 1 << 16, 1<<31 - 1} {
		if _, ok := Kind(claims(side)); ok {
			t.Errorf("a picture that claims %d pixels a side is taken", side)
		}
	}
}

// A picture's name becomes a file's that no path, shell or eye is led
// astray by.
func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"demo chart":                      "demo chart",
		"chart.png":                       "chart",
		"chart.jpeg":                      "chart",
		"chart.png.app":                   "chart.png.app",
		"../../etc/passwd":                "etc-passwd",
		"/root/a.png":                     "root-a",
		"-g":                              "g",
		".hidden.png":                     "hidden",
		"a\x1b]0;x\x07b\nc":               "a]0xb c",
		"two  blanks\tand a tab":          "two blanks and a tab",
		"turned ‮gnp.exe":                 "turned gnp.exe",
		"사진 1":                            "사진 1",
		"$(id) `id` 'q' \"q\" a|b;c>d<e&": "(id) id q q abcde",
		"":                                "picture",
		"...":                             "picture",
		".png":                            "png",
		strings.Repeat("x", 100):          strings.Repeat("x", mostShown),
	} {
		if got := fileName(in); got != want {
			t.Errorf("%q becomes %q, want %q", in, got, want)
		}
	}
}

// viewer is a viewer in a folder of the test's, at the time given, with
// what it was asked to open.
func viewer(t *testing.T, now time.Time) (v *Viewer, opened *[][]string, fronts *[]bool) {
	opened, fronts = new([][]string), new([]bool)
	return &Viewer{
		Dir: filepath.Join(t.TempDir(), "gnosh", "pictures"),
		Now: func() time.Time { return now },
		Open: func(_ context.Context, files []string, front bool) error {
			*opened, *fronts = append(*opened, files), append(*fronts, front)
			return nil
		},
	}, opened, fronts
}

// The pictures of a batch are kept, for the person alone, in a folder of
// their own, under names that are theirs with the endings that are true,
// and opened together. What is no picture is neither kept nor opened, and
// said.
func TestShow(t *testing.T) {
	now := time.Date(2026, 12, 15, 22, 10, 0, 0, time.UTC)
	v, opened, fronts := viewer(t, now)
	pic, photo := dot(t, "png", 3, 3), dot(t, "jpeg", 5, 5)
	files, err := v.Show(context.Background(), Batch{Front: true, Pictures: []Picture{
		{Name: "chart.gif", Data: pic}, {Name: "Chart", Data: photo}, {Name: "page.png", Data: []byte("<html>")}, {Name: "chart", Data: pic},
	}})
	if err == nil || !strings.Contains(err.Error(), "page") || strings.Contains(err.Error(), "chart") {
		t.Errorf("the error says %v", err)
	}
	if len(*opened) != 1 || !slices.Equal((*opened)[0], files) || !(*fronts)[0] {
		t.Fatalf("opened %v, front %v", *opened, *fronts)
	}
	var names []string
	for _, f := range files {
		names = append(names, filepath.Base(f))
	}
	if want := []string{"chart.png", "Chart 2.jpg", "chart 3.png"}; !slices.Equal(names, want) {
		t.Errorf("the files are %q, want %q", names, want)
	}
	dir := filepath.Dir(files[0])
	if !folderName.MatchString(filepath.Base(dir)) || !strings.HasPrefix(filepath.Base(dir), "20261215T221000Z-") {
		t.Errorf("the folder is %s", dir)
	}
	if got, _ := os.ReadFile(files[1]); !bytes.Equal(got, photo) {
		t.Error("a file does not hold its picture")
	}
	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{v.Dir: 0o700, dir: 0o700, files[0]: 0o600} {
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
				t.Errorf("%s: %v %v, want %o", path, info.Mode(), err, want)
			}
		}
	}

	// A batch with no picture in it makes no folder and opens nothing.
	if files, err := v.Show(context.Background(), Batch{Pictures: []Picture{{Name: "x", Data: []byte("words")}}}); err == nil || files != nil {
		t.Errorf("a batch with no picture: %v, %v", files, err)
	}
	if entries, _ := os.ReadDir(v.Dir); len(entries) != 1 || len(*opened) != 1 {
		t.Errorf("a batch with no picture left %d folders and opened %v", len(entries), *opened)
	}
	// The program that opens them fails: that is said, and they are kept.
	v.Open = func(context.Context, []string, bool) error { return errors.New("no application knows how") }
	if files, err := v.Show(context.Background(), Batch{Pictures: []Picture{{Name: "x", Data: pic}}}); len(files) != 1 || err == nil || !strings.Contains(err.Error(), "no application") {
		t.Errorf("a viewer that fails: %v, %v", files, err)
	}
}

// Batches kept longer than a day go as the next comes, and nothing else in
// the folder does.
func TestSweep(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	v, _, _ := viewer(t, now)
	keep := []string{"20261214T120001Z-7", "notes", "20261213T120000Z", "20261213T120000Z-7b"}
	for _, d := range append([]string{"20261214T115959Z-1", "20260101T000000Z-22"}, keep...) {
		if err := os.MkdirAll(filepath.Join(v.Dir, d, "in"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// (A file of such a name, and a link to a folder elsewhere, are not
	// folders of ours.)
	if err := os.WriteFile(filepath.Join(v.Dir, "20260101T000000Z-3"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(v.Dir, "20260101T000000Z-4")); err != nil {
		t.Fatal(err)
	}
	v.sweep(now)
	var left []string
	entries, _ := os.ReadDir(v.Dir)
	for _, e := range entries {
		left = append(left, e.Name())
	}
	want := append([]string{"20260101T000000Z-3", "20260101T000000Z-4"}, keep...)
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("left are %q, want %q", left, want)
	}
	if _, err := os.Stat(elsewhere); err != nil {
		t.Error(err)
	}
}

// A machine's viewer is its own program: open on macOS, all files at once
// and behind the person's windows when asked; xdg-open on a desktop of
// Linux, which is given one file, or the folder of several. Without a
// desktop, over ssh and without the program there is none.
func TestNewViewer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	for _, name := range []string{"open", "xdg-open"} {
		script := "#!/bin/sh\nfor a; do printf '%s\\n' \"" + name + " $a\"; done >> " + log + "\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	look := func(name string) (string, error) {
		p := filepath.Join(bin, name)
		_, err := os.Stat(p)
		return p, err
	}
	none := func(string) (string, error) { return "", errors.New("not found") }
	env := func(kv ...string) func(string) string {
		return func(name string) string {
			for _, s := range append(kv, "HOME="+bin+"/home") {
				if v, ok := strings.CutPrefix(s, name+"="); ok {
					return v
				}
			}
			return ""
		}
	}
	for _, c := range []struct {
		what, goos string
		env        func(string) string
		look       func(string) (string, error)
		dir        string // "" for no viewer
	}{
		{"macOS", "darwin", env(), look, bin + "/home/Library/Caches/gnosh/pictures"},
		{"macOS over ssh", "darwin", env("SSH_CONNECTION=203.0.113.5 1 203.0.113.6 22"), look, ""},
		{"macOS with no open", "darwin", env(), none, ""},
		{"X", "linux", env("DISPLAY=:0"), look, bin + "/home/.cache/gnosh/pictures"},
		{"Wayland, a cache of its own", "linux", env("WAYLAND_DISPLAY=wayland-0", "XDG_CACHE_HOME=/var/cache/me"), look, "/var/cache/me/gnosh/pictures"},
		{"a relative cache", "linux", env("DISPLAY=:0", "XDG_CACHE_HOME=cache"), look, bin + "/home/.cache/gnosh/pictures"},
		{"Linux with no desktop", "linux", env(), look, ""},
		{"a desktop over ssh", "linux", env("DISPLAY=:0", "SSH_TTY=/dev/pts/1"), look, ""},
		{"no xdg-open", "linux", env("DISPLAY=:0"), none, ""},
		{"no home", "linux", func(n string) string { return map[string]string{"DISPLAY": ":0"}[n] }, look, ""},
		{"Windows", "windows", env("DISPLAY=:0"), look, ""},
	} {
		v := NewViewer(c.goos, c.env, c.look, nil)
		if got := ""; v != nil {
			if got = v.Dir; got != filepath.FromSlash(c.dir) {
				t.Errorf("%s: the folder is %s, want %q", c.what, got, c.dir)
			}
			if want := filepath.Join(filepath.Dir(v.Dir), "text"); v.TextDir != want || (v.OpenText != nil) != (c.goos == "darwin") {
				t.Errorf("%s: the folder of text is %s, want %s (opens text: %v)", c.what, v.TextDir, want, v.OpenText != nil)
			}
		} else if c.dir != "" {
			t.Errorf("%s: no viewer", c.what)
		}
	}
	open := func(goos string, text, front bool, files ...string) string {
		t.Helper()
		_ = os.Remove(log)
		v := NewViewer(goos, env("DISPLAY=:0"), look, nil)
		if v.Stills != (goos == "darwin") {
			t.Errorf("on %s the program that opens pictures shows an animation as stills: %v", goos, v.Stills)
		}
		opener := v.Open
		if text {
			opener = v.OpenText
		}
		if err := opener(context.Background(), files, front); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(log)
		return string(b)
	}
	for _, c := range []struct{ got, want string }{
		{open("darwin", false, true, "/p/a 1.png", "/p/b.jpg"), "open /p/a 1.png\nopen /p/b.jpg\n"},
		{open("darwin", false, false, "/p/a.png"), "open -g\nopen /p/a.png\n"},
		{open("linux", false, true, "/p/a.png"), "xdg-open /p/a.png\n"},
		{open("linux", false, false, "/p/a.png", "/p/b.png"), "xdg-open /p\n"},
		// Files of text, in TextEdit; elsewhere none.
		{open("darwin", true, true, "/p/fetch.py.txt", "/p/b.txt"), "open -e\nopen /p/fetch.py.txt\nopen /p/b.txt\n"},
		{open("darwin", true, false, "/p/a.txt"), "open -g\nopen -e\nopen /p/a.txt\n"},
	} {
		if c.got != c.want {
			t.Errorf("run as %q, want %q", c.got, c.want)
		}
	}
}

// A program's last words are its last line, cut to 200 characters; the end
// that is kept of a longer line begins with a whole one.
func TestTailsLastWords(t *testing.T) {
	for _, c := range []struct{ what, wrote, want string }{
		{"nothing", " \n\n", ""},
		{"two lines", "a warning\nno application knows it\n\n", "no application knows it"},
		{"more than is kept", strings.Repeat("a warning\n", tailKept) + "no application knows it\n", "no application knows it"},
		{"a long line", "one\n" + strings.Repeat("語", 201), strings.Repeat("語", 200) + "…"},
		{"a line longer than is kept", strings.Repeat("語", tailKept), strings.Repeat("語", 200) + "…"},
	} {
		// (In pieces that end inside characters, as a pipe is read.)
		var said tail
		for p := []byte(c.wrote); len(p) > 0; p = p[min(1000, len(p)):] {
			_, _ = said.Write(p[:min(1000, len(p))])
		}
		if got := said.last(); got != c.want {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
		if len(said.b) > tailKept {
			t.Errorf("%s: %d bytes are kept", c.what, len(said.b))
		}
	}
}

// A program that fails says why; one that goes on showing the picture is
// left to it.
func TestStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	if err := start(context.Background(), nil, "/bin/sh", "-c", "echo one; echo 'no application knows it' >&2; exit 1"); err == nil || err.Error() != "sh: no application knows it" {
		t.Errorf("a program that fails: %v", err)
	}
	// Its last words are why, however much it warned of before them.
	if err := start(context.Background(), nil, "/bin/sh", "-c", "i=0; while [ $i -lt 200 ]; do i=$((i+1)); echo \"warning $i: a theme is missing\"; done; echo 'no application knows it' >&2; exit 1"); err == nil || err.Error() != "sh: no application knows it" {
		t.Errorf("a program that fails after many warnings: %v", err)
	}
	if err := start(context.Background(), nil, "/no/such/program"); err == nil {
		t.Error("a program that is not there did not fail")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	if err := start(ctx, nil, "/bin/sh", "-c", "sleep 3"); err != nil || time.Since(began) > 2*time.Second {
		t.Errorf("a viewer that goes on: %v after %v", err, time.Since(began))
	}
}
