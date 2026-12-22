package picture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// This file is the files of text of a session on their way to the person's
// eyes (spec/DECISIONS.md item 485): a script, a note or a page the agent
// delivered, which over ssh is a file of another machine and an address that
// wants a forwarded port. gnosh there sends the file itself, in a batch of
// the pictures' form (Batch: each Picture a file of text) under a sequence of
// its own (term.TextShow), and gnosh ssh opens it here in TextEdit, to
// be read and copied.
//
// It is held as a picture is: what is no text by its bytes is not opened, and
// the file it is kept in is named here and ends in .txt whatever its name
// says, so that it opens as text and as nothing else: a script is not run, a
// page is not shown as one. It opens in TextEdit alone (open -e), whatever
// else the person has for text: an editor that reads a file's own lines as
// commands to it (a modeline) or fetches what a page names would let the
// far side do more than show words. And since what is read there is copied,
// the text is held to what it shows: no character that hides itself, or
// turns the order in which the text is shown from the order in which it is
// copied (Trojan Source).

// MostText is the largest file of text that is opened: code or prose of a
// few hundred pages. A larger one stays at its address. MostTextPayload is
// the longest a batch of them may be as Batch.Encode writes it.
const (
	MostText        = 1 << 20
	MostTextPayload = MostCount*MostText + mostHeader
)

// NotText says what IsText does not take, for a sentence about a file.
var NotText = fmt.Sprintf("no text of at most %d MiB", MostText>>20)

// IsText reports whether data is a file of text: UTF-8 of at most MostText
// bytes, with no control character but tab, line and page ends (a NUL above
// all marks a file of another kind, and ESC and DEL show as nothing), and
// none of the characters that turn the order the text is shown in: the
// embeddings, overrides and isolates (U+202A to U+202E, U+2066 to U+2069).
func IsText(data []byte) bool {
	if len(data) == 0 || len(data) > MostText || !utf8.Valid(data) {
		return false
	}
	for _, c := range data {
		if c < 0x20 && !strings.ContainsRune("\t\n\v\f\r", rune(c)) || c == 0x7f {
			return false
		}
	}
	return !bytes.ContainsFunc(data, func(r rune) bool {
		return r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069
	})
}

// ShowText keeps the files of text of b in a folder of their own for a day
// and opens them together in TextEdit, and returns the
// files. What is no text is left out, and the error says so; the others open
// all the same.
func (v *Viewer) ShowText(ctx context.Context, b Batch) ([]string, error) {
	if v.OpenText == nil || v.TextDir == "" {
		return nil, errors.New("files of text open on macOS alone")
	}
	now := time.Now
	if v.Now != nil {
		now = v.Now
	}
	if err := os.MkdirAll(v.TextDir, 0o700); err != nil {
		return nil, err
	}
	sweepDir(v.TextDir, now())
	var left, files []string
	var dir string
	used := map[string]bool{}
	for _, p := range b.Pictures {
		if !IsText(p.Data) {
			left = append(left, TextName(p.Name))
			continue
		}
		if dir == "" {
			d, err := os.MkdirTemp(v.TextDir, now().UTC().Format(stampForm)+"-*")
			if err != nil {
				return nil, err
			}
			dir = d
		}
		base := TextName(p.Name)
		name := base
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s %d", base, n)
		}
		used[strings.ToLower(name)] = true
		path := filepath.Join(dir, name+".txt")
		if err := writeNew(path, p.Data); err != nil {
			return nil, err
		}
		files = append(files, path)
	}
	var bad error
	if len(left) > 0 {
		bad = fmt.Errorf("%s: by what is in it %s, so it was not opened", strings.Join(left, ", "), NotText)
	}
	if len(files) == 0 {
		return nil, bad
	}
	if err := v.OpenText(ctx, files, b.Front); err != nil {
		return files, errors.Join(err, bad)
	}
	return files, bad
}

// TextName is a file of text's name as the name of the file it is kept in,
// less the .txt that file ends in, and as a sentence holds it: cleaned as
// fileName cleans a picture's, its own ending kept (a script stays
// fetch.py, in fetch.py.txt), and a .txt of its own let go.
func TextName(name string) string {
	s := cleanName(name)
	if e := ".txt"; len(s) > len(e) && strings.EqualFold(s[len(s)-len(e):], e) {
		s = s[:len(s)-len(e)]
	}
	if s = trimName(s); s == "" {
		return "text"
	}
	return s
}
