package transcript

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// This file looks through session files without loading them, so that years of
// sessions are gone through in a moment: a line that need not be read is not
// decoded, and what the tools gave back, which is most of a file, never is.

// Holding calls found with the session files of every project that may hold
// each of words in what was said there, the one written to last first, until
// found returns false. What was said is the prompts and the replies, with
// their calls. Whoever opens a file sees whether it holds the words, in what
// case, and whether a rewind took them back.
//
// When ctx ends first, back is when the last file that was looked through was
// written to: those from before it were not. It is zero when none is left.
func (st *Store) Holding(ctx context.Context, words []string, found func(path string) bool) (back time.Time) {
	type file struct {
		path string
		at   time.Time
	}
	var files []file
	for _, dir := range st.ProjectDirs() {
		entries, _ := os.ReadDir(dir)
		for _, d := range entries {
			id, ok := strings.CutSuffix(d.Name(), ".jsonl")
			if !ok || !validID(id) || !d.Type().IsRegular() {
				continue
			}
			if fi, err := d.Info(); err == nil {
				files = append(files, file{filepath.Join(dir, d.Name()), fi.ModTime()})
			}
		}
	}
	slices.SortFunc(files, func(a, b file) int { return cmp.Or(b.at.Compare(a.at), cmp.Compare(b.path, a.path)) })
	parts := asWritten(words)
	for i := range parts {
		parts[i] = bytes.ToLower(parts[i])
	}
	back = time.Now()
	for _, f := range files {
		if mayHold(ctx, f.path, parts) && !found(f.path) {
			return time.Time{}
		}
		if ctx.Err() != nil {
			return back
		}
		back = f.at
	}
	return time.Time{}
}

// mayHold reports whether what was said in the session file at path holds
// every one of parts, which are in small letters, in any case.
func mayHold(ctx context.Context, path string, parts [][]byte) bool {
	left, small := slices.Clone(parts), []byte(nil)
	for line := range lines(path) {
		if ctx.Err() != nil {
			return false
		}
		if ofTool(line) {
			continue
		}
		small = inSmall(small, plain(line))
		if left = slices.DeleteFunc(left, func(p []byte) bool { return bytes.Contains(small, p) }); len(left) == 0 {
			return true
		}
	}
	return false
}

// HoldsAny reports whether the session file at path may hold any of texts,
// wherever it stands there.
func HoldsAny(path string, texts []string) bool {
	parts := asWritten(texts)
	for line := range lines(path) {
		line = plain(line)
		if slices.ContainsFunc(parts, func(p []byte) bool { return bytes.Contains(line, p) }) {
			return true
		}
	}
	return false
}

// Folders returns the folders the session in the file at path was in
// (FoldersIn), with those of what a branch inherited, where that can be read.
func (st *Store) Folders(ctx context.Context, path string) []string {
	var say []Entry
	for line := range lines(path) {
		if len(say) > 0 && !bytes.Contains(line, []byte(`"key":"`+MovedKey+`"`)) && !bytes.Contains(line, []byte(`"key":"`+StartedKey+`"`)) {
			continue
		}
		var e Entry
		if e.UnmarshalJSON(line) == nil {
			say = append(say, e)
		}
	}
	if len(say) > 0 && say[0].Type == TypeBranch {
		if all, err := st.ReadSaid(ctx, path); err == nil {
			say = all
		}
	}
	return FoldersIn(say)
}

// FoldersIn returns the folders a session was in, by its entries: the one it
// was started or branched in, those it was moved to (MovedKey), and those where
// gnosh went on with it (StartedKey). Those its shell was in are not among them.
func FoldersIn(entries []Entry) []string {
	var out []string
	for i := range entries {
		if e := &entries[i]; i == 0 || e.Type == TypeBranch || e.Type == TypeMeta && (e.Key == MovedKey || e.Key == StartedKey) {
			out = append(out, e.Cwd)
		}
	}
	return out
}

// lines yields the lines of the session file at path, each valid until the next.
func lines(path string) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()
		lr := lineReader{br: bufio.NewReaderSize(f, 256<<10)}
		for {
			if line, _, err := lr.read(); err != nil || !yield(line) {
				return
			}
		}
	}
}

// ofTool reports whether a line of a session file is what a tool gave back,
// which its source says before its message begins.
func ofTool(line []byte) bool {
	head, _, _ := bytes.Cut(line, []byte(`"message":`))
	return bytes.Contains(head, []byte(`"source":"`+SourceToolResults+`"`))
}

// asWritten is, for each of texts, the longest part of it that plain and
// inSmall leave as strings.ToLower has it: JSON writes some signs in another
// way, and the case of other letters than ASCII's is not looked at.
func asWritten(texts []string) [][]byte {
	var out [][]byte
	for _, text := range texts {
		longest := ""
		for _, part := range strings.FieldsFunc(text, func(r rune) bool {
			return r < ' ' || r == '"' || r == '\\' || r > unicode.MaxASCII && (unicode.ToUpper(r) != r || unicode.ToLower(r) != r)
		}) {
			if len(part) > len(longest) {
				longest = part
			}
		}
		out = append(out, []byte(longest))
	}
	return out
}

// plain is a line of a session file with the signs that JSON may write in more
// ways than one as they are: a letter that stands there as \uXXXX, a "/" as \/.
// (A call's arguments are kept as the model's server wrote them.)
func plain(line []byte) []byte {
	if !bytes.Contains(line, []byte(`\u`)) && !bytes.Contains(line, []byte(`\/`)) {
		return line
	}
	out := make([]byte, 0, len(line))
	for {
		i := bytes.IndexByte(line, '\\')
		if i < 0 || i+1 == len(line) {
			return append(out, line...)
		}
		out, line = append(out, line[:i]...), line[i:]
		switch line[1] {
		case '/':
			out, line = append(out, '/'), line[2:]
		case 'u':
			var units []uint16
			for len(line) >= 6 && line[0] == '\\' && line[1] == 'u' {
				n, err := strconv.ParseUint(string(line[2:6]), 16, 16)
				if err != nil {
					break
				}
				units, line = append(units, uint16(n)), line[6:]
			}
			if units == nil {
				units, line = []uint16{'\\', 'u'}, line[2:]
			}
			out = append(out, string(utf16.Decode(units))...)
		default:
			out, line = append(out, line[:2]...), line[2:]
		}
	}
}

// capitals are those whose small letter has another capital, or none: only
// these make one of a letter that is not of ASCII, or that asWritten leaves in.
var capitals = [][2][]byte{{[]byte("İ"), []byte("i")}, {[]byte("\u212a"), []byte("k")}, {[]byte("ẞ"), []byte("ß")}}

// inSmall writes line to buf in small letters, those of ASCII and what capitals
// has: a few times faster than bytes.ToLower.
func inSmall(buf, line []byte) []byte {
	buf = append(buf[:0], line...)
	ascii := true
	for i, c := range buf {
		if 'A' <= c && c <= 'Z' {
			buf[i] = c + 'a' - 'A'
		}
		ascii = ascii && c < utf8.RuneSelf
	}
	if !ascii {
		for _, c := range capitals {
			if bytes.Contains(buf, c[0]) {
				buf = bytes.ReplaceAll(buf, c[0], c[1])
			}
		}
	}
	return buf
}

// ReadSaid returns the entries of the session file at path, a branch's after
// those it inherited, without what the tools gave back: the messages that hold
// it are empty, but for a call's that was refused or stopped. It is an error
// when what a branch inherited cannot be read. A line that is not an entry is
// left out.
func (st *Store) ReadSaid(ctx context.Context, path string) ([]Entry, error) {
	var out []Entry
	for e, err := range readSaid(ctx, path, nil) {
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if len(out) == 0 || out[0].Type != TypeBranch || out[0].FromSession == "" {
		return out, nil
	}
	id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	before, warns, err := st.inherit(ctx, filepath.Dir(path), out[0].FromSession, out[0].FromUUID, map[string]bool{id: true}, readSaid)
	for _, w := range warns {
		if w.Kind == WarnBranch {
			err = cmp.Or(err, errors.New("transcript: "+w.Detail))
		}
	}
	if err != nil {
		return nil, err
	}
	return append(before, out...), nil
}

// readSaid is ReadFile for ReadSaid.
func readSaid(ctx context.Context, path string, _ func(Warning)) iter.Seq2[Entry, error] {
	return func(yield func(Entry, error) bool) {
		f, err := os.Open(path)
		if err != nil {
			yield(Entry{}, fmt.Errorf("transcript: opening the session file: %w", err))
			return
		}
		defer f.Close()
		lr := lineReader{br: bufio.NewReaderSize(f, 256<<10)}
		for {
			line, _, err := lr.read()
			if err == io.EOF {
				return
			}
			if err = cmp.Or(err, ctx.Err()); err != nil {
				yield(Entry{}, err)
				return
			}
			if ofTool(line) && !bytes.Contains(line, []byte(`"denied":true`)) && !bytes.Contains(line, []byte(`"interrupted":true`)) {
				line = withoutMessage(line)
			}
			var e Entry
			if e.UnmarshalJSON(line) == nil && !yield(e, nil) {
				return
			}
		}
	}
}

// withoutMessage is a line of a session file with an empty message.
func withoutMessage(line []byte) []byte {
	head, rest, _ := bytes.Cut(line, []byte(`"message":`))
	depth, i := 0, 0
	for i < len(rest) {
		switch rest[i] {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		case '"':
			i += 1 + stringEnd(rest[i+1:])
		}
		i++
		if depth == 0 {
			break
		}
	}
	return slices.Concat(head, []byte(`"message":{"role":"user","content":[]}`), rest[min(i, len(rest)):])
}

// stringEnd is where the JSON string that b is the rest of ends.
func stringEnd(b []byte) int {
	for i := 0; ; i++ {
		n := bytes.IndexByte(b[i:], '"')
		if n < 0 {
			return len(b)
		}
		i += n
		// (A quote after an odd number of backslashes is one of its signs.)
		if (i-len(bytes.TrimRight(b[:i], `\`)))%2 == 0 {
			return i
		}
	}
}

// passedOver is the list, beside the projects' folders, of the entries PassOver
// was given: an id on each line.
const passedOver = "erased"

// PassOver notes that the entries with ids say what was erased from mem. They
// stay as they are in their sessions, and a search of past chats passes over
// them (PassedOver).
func (st *Store) PassOver(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(st.projects(), passedOver), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // (No session was ever kept there.)
	}
	if err != nil {
		return fmt.Errorf("transcript: %w", err)
	}
	// (A line that was cut off, by a crash, does not take the next with it.)
	_, err = f.WriteString("\n" + strings.Join(ids, "\n") + "\n")
	if err = cmp.Or(err, f.Sync(), f.Close()); err != nil {
		return fmt.Errorf("transcript: %w", err)
	}
	return nil
}

// PassedOver returns the ids of the entries PassOver was given.
func (st *Store) PassedOver() (map[string]bool, error) {
	b, err := os.ReadFile(filepath.Join(st.projects(), passedOver))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("transcript: %w", err)
	}
	ids := map[string]bool{}
	for id := range strings.FieldsSeq(string(b)) {
		ids[id] = true
	}
	return ids, nil
}
