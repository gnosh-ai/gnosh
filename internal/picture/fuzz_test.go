package picture

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// Whatever comes, Decode takes it apart into what it holds and no more, or
// refuses it; and what it takes is written again as it was, names aside.
func FuzzDecode(f *testing.F) {
	ok, _ := Batch{Front: true, Pictures: []Picture{{Name: "a", Data: []byte("xy")}, {Name: "b", Data: []byte("z")}}}.Encode()
	f.Add(ok)
	f.Add([]byte("{\"pictures\":[{\"name\":\"a\",\"size\":-1}]}\nxy"))
	f.Add([]byte("\n"))
	f.Fuzz(func(t *testing.T, payload []byte) {
		b, err := Decode(payload)
		if err != nil {
			return
		}
		total := 0
		for _, p := range b.Pictures {
			total += len(p.Data)
		}
		if n := bytes.IndexByte(payload, '\n'); total != len(payload)-n-1 || len(b.Pictures) == 0 || len(b.Pictures) > MostCount {
			t.Fatalf("%d pictures of %d bytes come out of %d bytes", len(b.Pictures), total, len(payload))
		}
		again, err := b.Encode()
		if err != nil {
			t.Fatalf("what was taken cannot be sent: %v", err)
		}
		if c, err := Decode(again); err != nil || len(c.Pictures) != len(b.Pictures) {
			t.Fatalf("what was taken does not come again: %v", err)
		}
	})
}

// No name leads out of the folder its file goes to, hides the file, or reads
// as an option, and none is empty.
func FuzzFileName(f *testing.F) {
	for _, s := range []string{"a.png", "../../x", "-g", ".", "\x00", "a\u202eb", "C:\\x", strings.Repeat("é", 99)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		got := fileName(name)
		if got == "" || strings.ContainsAny(got, "/\\:\x00\n") || strings.HasPrefix(got, ".") || strings.HasPrefix(got, "-") ||
			filepath.Base(filepath.Join("d", got+".png")) != got+".png" || len([]rune(got)) > mostShown {
			t.Fatalf("%q becomes %q", name, got)
		}
	})
}

// Kind, Size and Moves read whatever they are given without a panic, and what
// is a picture has an ending of one.
func FuzzKind(f *testing.F) {
	f.Add([]byte("\x89PNG\r\n\x1a\n"))
	f.Add([]byte("GIF89a\x01\x00\x01\x00\x80\x00\x00"))
	f.Add([]byte("RIFF\x14\x00\x00\x00WEBPVP8L\x08\x00\x00\x0012345678"))
	f.Add([]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00\x21\xf9\x04\x00\x00\x00\x00\x00\x2c\x00\x00\x00\x00\x01\x00\x01\x00\x80"))
	f.Fuzz(func(t *testing.T, data []byte) {
		Size(data)
		Moves(data)
		if ending, ok := Kind(data); ok && !strings.HasPrefix(ending, ".") {
			t.Fatalf("a picture with the ending %q", ending)
		}
	})
}
