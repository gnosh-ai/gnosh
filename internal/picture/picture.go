// Package picture is the pictures of a session on their way to the person's
// eyes (spec/DECISIONS.md item 448): what counts as a picture, the form in
// which gnosh on a far machine hands them to gnosh ssh on the person's own,
// and the viewer that opens them there.
//
// A terminal may draw no picture at all (Apple's Terminal does not), and a
// session reached over ssh runs on a machine whose files the person cannot
// open. So gnosh there sends the pictures themselves, in an escape sequence
// of its own (term.PictureShow), through the ssh the person is already in;
// gnosh ssh (internal/relay) finds it on its way to the terminal, keeps the
// pictures in a folder for a day, and opens them with the machine's own
// program. Where gnosh runs on the person's own machine, /show opens them
// with the same viewer. An animation (Moves) is to be seen moving: where the
// machine's own program shows stills of it, as macOS's Preview does, it is
// opened as a page that a browser plays (page.go, item 451). Files of text
// the agent delivered go the same way, to TextEdit on a Mac
// (text.go, item 485).
//
// What comes from a far machine is not trusted. A picture is what its bytes
// say it is, never what its name says: the file it is kept in has an ending
// chosen here from what was found, so that nothing that comes this way is
// ever opened as a program, a page or a document. The one page that is
// opened is written here, and only shows those files.
package picture

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // (Their headers are read, to tell a picture from what only begins as one.)
	_ "image/jpeg" //
	_ "image/png"  //
)

const (
	// Most is the largest picture that goes through a terminal, MostCount
	// how many go together, and MostBatch how many bytes they may be then.
	Most      = 8 << 20
	MostCount = 20
	MostBatch = 32 << 20
	// MostPixels is how many pixels a picture may have, as many as the
	// largest WebP: a file within Most can claim billions, and the program
	// that shows it would make room for them.
	MostPixels = 1 << 28
	// MostPayload is the longest a batch may be as Encode writes it.
	MostPayload = MostBatch + mostHeader
	// mostHeader bounds the line in front of the pictures.
	mostHeader = 32 << 10
	// mostName is the longest name a picture is sent with, in bytes.
	mostName = 240
)

// Picture is one picture: the bytes of its file, and the name it is shown
// under, which says nothing about what it is.
type Picture struct {
	Name string
	Data []byte
}

// Batch is pictures that are opened together. A batch of files of text
// (Viewer.ShowText) has the same form, each Picture a file of text.
type Batch struct {
	// Front asks for them in front of the person's other windows, for one
	// who is at this terminal now. Without it they open behind the window
	// the person is in, and a desktop notice says that they are there.
	Front    bool
	Pictures []Picture
}

// header is the line in front of the pictures: what they are, in order.
type header struct {
	Front    bool   `json:"front"`
	Pictures []item `json:"pictures"`
}

type item struct {
	Name string `json:"name"`
	Size int    `json:"size"`
}

// Encode writes the batch as it travels: a line of JSON that says what
// comes, and then the pictures' bytes, one after the other. An error says
// which limit the batch is over.
func (b Batch) Encode() ([]byte, error) {
	h := header{Front: b.Front}
	total := 0
	for _, p := range b.Pictures {
		if len(p.Data) == 0 || len(p.Data) > Most {
			return nil, fmt.Errorf("a picture of %d bytes cannot be sent: the most is %d MiB", len(p.Data), Most>>20)
		}
		total += len(p.Data)
		h.Pictures = append(h.Pictures, item{Name: cut(p.Name, mostName), Size: len(p.Data)})
	}
	switch {
	case len(b.Pictures) == 0:
		return nil, errors.New("there is no picture to send")
	case len(b.Pictures) > MostCount:
		return nil, fmt.Errorf("%d pictures are more than go at once, which is %d", len(b.Pictures), MostCount)
	case total > MostBatch:
		return nil, fmt.Errorf("the pictures are more than %d MiB together", MostBatch>>20)
	}
	line, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(line)+1+total)
	out = append(append(out, line...), '\n')
	for _, p := range b.Pictures {
		out = append(out, p.Data...)
	}
	return out, nil
}

// Decode reads what Encode wrote, held to the same limits: it comes from
// another machine. Whether what it holds are pictures is not looked at
// here (Kind).
func Decode(payload []byte) (Batch, error) {
	head := payload[:min(len(payload), mostHeader)]
	line, _, ok := bytes.Cut(head, []byte("\n"))
	if !ok {
		return Batch{}, errors.New("it does not say what it holds")
	}
	var h header
	if err := json.Unmarshal(line, &h); err != nil {
		return Batch{}, errors.New("what it says it holds cannot be read")
	}
	rest := payload[len(line)+1:]
	if len(h.Pictures) == 0 || len(h.Pictures) > MostCount {
		return Batch{}, fmt.Errorf("it holds %d pictures, and from 1 to %d are taken", len(h.Pictures), MostCount)
	}
	b := Batch{Front: h.Front}
	for _, it := range h.Pictures {
		if it.Size < 1 || it.Size > Most || it.Size > len(rest) {
			return Batch{}, errors.New("the sizes it gives are not those of what came")
		}
		b.Pictures = append(b.Pictures, Picture{Name: it.Name, Data: rest[:it.Size:it.Size]})
		rest = rest[it.Size:]
	}
	if len(rest) > 0 {
		return Batch{}, errors.New("the sizes it gives are not those of what came")
	}
	return b, nil
}

// cut shortens s to at most n bytes, at a character's end.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

// Type is the media type of the pictures gnosh handles (PNG, JPEG, GIF and
// WebP), told from the first bytes of a file, or "" for anything else.
func Type(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		return "image/gif"
	case len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")):
		return "image/webp"
	}
	return ""
}

// endings are the endings of the pictures' files, by media type.
var endings = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// NotTaken says what Kind does not take, for a sentence about a file.
var NotTaken = fmt.Sprintf("no PNG, JPEG, GIF or WebP picture, or one of more than %d million pixels", MostPixels/1_000_000)

// Kind says what kind of picture data is, as the ending of a file that
// holds it. ok is false for what is no picture, and for one of more than
// MostPixels: the first bytes alone are not believed, its header is read, as
// far as Go reads one (a WebP's is looked at for its form).
func Kind(data []byte) (ending string, ok bool) {
	media := Type(data)
	switch media {
	case "":
		return "", false
	case "image/webp":
		return endings[media], webpHeader(data)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	return endings[media], err == nil && cfg.Width > 0 && cfg.Height > 0 && int64(cfg.Width)*int64(cfg.Height) <= MostPixels
}

// webpHeader reports whether data, which begins as a WebP file, goes on as
// one: its length is the one its header gives (a byte of padding aside),
// and a chunk with a picture in it comes first.
func webpHeader(data []byte) bool {
	if len(data) < 20 {
		return false
	}
	if n := int64(binary.LittleEndian.Uint32(data[4:])) + 8; n > int64(len(data)) || n < 20 {
		return false
	}
	switch string(data[12:16]) {
	case "VP8 ", "VP8L", "VP8X":
		return true
	}
	return false
}

// Size is how large a picture is, in pixels, as its header says: 0 by 0 for
// a WebP, which Go does not read, and for what is no picture.
func Size(data []byte) (w, h int) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}
