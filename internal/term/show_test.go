package term

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
)

// The sequences that carry pictures hold the batch whole, in order, each
// numbered and none longer than a piece may be; what a batch's name holds
// cannot end one early.
func TestPictureShow(t *testing.T) {
	id := strings.Repeat("d4", 16)
	for _, size := range []int{1, PictureShowChunk/4*3 - 1, PictureShowChunk / 4 * 3, PictureShowChunk/4*3 + 1, 10_000} {
		batch := []byte(strings.Repeat("\x1b\x07\\", size)[:size])
		seqs := PictureShow(id, batch)
		var got []byte
		for i, s := range seqs {
			body, ok := strings.CutPrefix(s, "\x1b]46674;show;"+id+";"+strconv.Itoa(i+1)+";"+strconv.Itoa(len(seqs))+";")
			body, end := strings.CutSuffix(body, "\x1b\\")
			if !ok || !end || len(body) > PictureShowChunk || strings.ContainsAny(body, "\x1b\x07;") {
				t.Fatalf("%d bytes: piece %d of %d is %.80q", size, i+1, len(seqs), s)
			}
			data, err := base64.StdEncoding.DecodeString(body)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, data...)
		}
		if string(got) != string(batch) {
			t.Errorf("%d bytes come out as %d", size, len(got))
		}
	}
	if seqs := PictureShow("a\x1b\\b", []byte("x")); seqs[0] != "\x1b]46674;show;a\\b;1;1;eA==\x1b\\" {
		t.Errorf("a name that would end the sequence: %q", seqs)
	}
	if seqs := PictureShow(id, nil); len(seqs) != 0 {
		t.Errorf("nothing is sent as %q", seqs)
	}
}

// Files of text go in the same pieces, under a body of their own, which a
// gnosh ssh that knows only pictures does not take for theirs.
func TestTextShow(t *testing.T) {
	id := strings.Repeat("e5", 16)
	batch := []byte(strings.Repeat("print('hi')\n", 700))
	seqs, pics := TextShow(id, batch), PictureShow(id, batch)
	if len(seqs) != len(pics) || len(seqs) < 2 {
		t.Fatalf("%d pieces of text, %d of pictures", len(seqs), len(pics))
	}
	for i, s := range seqs {
		if want := strings.Replace(pics[i], "\x1b]"+PictureShowBody, "\x1b]"+TextShowBody, 1); s != want {
			t.Fatalf("piece %d is %.80q", i+1, s)
		}
	}
	if strings.HasPrefix(TextShowBody, PictureShowBody) || strings.HasPrefix(TextShowBody, PictureAskBody) {
		t.Error("a body of text begins as one of pictures")
	}
}
