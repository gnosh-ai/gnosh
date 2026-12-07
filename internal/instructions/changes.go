package instructions

import "strings"

// ChangeKind says how a file in effect from the start came to differ.
type ChangeKind string

const (
	// ChangeAdded marks a file that is in effect now and was not before.
	ChangeAdded ChangeKind = "added"
	// ChangeEdited marks a file whose text is not what it was.
	ChangeEdited ChangeKind = "edited"
	// ChangeRemoved marks a file that is no longer in effect: taken away,
	// emptied, or no longer brought in by the file that imported it.
	ChangeRemoved ChangeKind = "removed"
)

// Change is one way in which the files in effect from the start differ
// between two readings. See Changes.
type Change struct {
	Kind ChangeKind
	// File is the file as it is now, and for a removed one as it was.
	File File
	// Appended is the text an edit added after what was there, when that
	// is all the edit did. It is empty for every other edit.
	Appended string
}

// Changes compares two readings of the files in effect from the start, as
// Files returns them, and returns what a model that was given the first
// must be told to hold the second: the files that came and those whose
// text changed, in the order they are in effect now, then the ones that
// went. Late files are left aside in both. A file that reads the same in
// both readings is no change, whatever its time on disk says.
//
// Without this a running session never learned of an edit: Reload was
// called only after a summary, and a session that slides instead of
// summarizing never has one (a Mac Studio session, 7 December: rules added
// to the person's file at 04:21 were broken by the session at 04:43, which
// was still working from the file as it stood days before).
func Changes(before, after []File) []Change {
	was := map[string]File{}
	for _, f := range before {
		if !f.Late && shownText(f) != "" {
			was[fileKey(f)] = f
		}
	}
	var out []Change
	still := map[string]bool{}
	for _, f := range after {
		if f.Late {
			continue
		}
		now := shownText(f)
		if now == "" {
			continue
		}
		key := fileKey(f)
		still[key] = true
		old, had := was[key]
		switch then := shownText(old); {
		case !had:
			out = append(out, Change{Kind: ChangeAdded, File: f})
		case then == now && old.Truncated == f.Truncated:
		case !old.Truncated && !f.Truncated && strings.HasPrefix(now, then+"\n"):
			out = append(out, Change{Kind: ChangeEdited, File: f, Appended: strings.TrimLeft(now[len(then):], "\n")})
		default:
			out = append(out, Change{Kind: ChangeEdited, File: f})
		}
	}
	for _, f := range before {
		if key := fileKey(f); !f.Late && shownText(f) != "" && !still[key] {
			still[key] = true
			out = append(out, Change{Kind: ChangeRemoved, File: f})
		}
	}
	return out
}

// fileKey tells one file from another across two readings: by its path
// with every link followed, as the loader does.
func fileKey(f File) string {
	if f.RealPath != "" {
		return f.RealPath
	}
	return f.Path
}

// RenderChanges returns the text to hand the model for files in effect
// from the start that changed while the session ran: a preamble that says
// what follows replaces what it was given, then each file under a line
// that says what happened to it. A file that only grew at its end is
// given by what was added. With no change it returns the empty string.
func RenderChanges(changes []Change) string {
	var b strings.Builder
	for _, c := range changes {
		var note, body string
		switch c.Kind {
		case ChangeAdded:
			note, body = addedNote, Block(c.File)
		case ChangeRemoved:
			note, body = removedNote, header(c.File)
		case ChangeEdited:
			if c.Appended != "" {
				note, body = appendedNote, block(c.File, c.Appended)
			} else {
				note, body = editedNote, Block(c.File)
			}
		}
		if body == "" {
			continue
		}
		if b.Len() == 0 {
			b.WriteString(changedIntro)
		}
		b.WriteString(body)
		b.WriteString(note)
		b.WriteString("\n")
	}
	return b.String()
}

// Holds reports whether text, a conversation as the model reads it, holds
// block, a file's Block as it was stored there, as the whole of the file:
// followed by the line that introduces another file, by the note
// RenderChanges puts under a file it gives whole, or by end, the mark that
// closes what gnosh wrote (a text that ends with a file is stored without
// its last line break). A file that has lost its last lines since begins
// as what the conversation holds does, and is not held: the conversation
// goes on with the lines it lost. No line of a file's own text has the
// shape of the line that introduces one (see guard), so the text of one
// file cannot pass for the end of another.
func Holds(text, block, end string) bool {
	body := strings.TrimSuffix(block, "\n")
	if body == "" {
		return false
	}
	for at := 0; at < len(text); {
		i := strings.Index(text[at:], body)
		if i < 0 {
			return false
		}
		rest := text[at+i+len(body):]
		at += i + 1
		if end != "" && strings.HasPrefix(rest, end) {
			return true
		}
		rest, ok := strings.CutPrefix(rest, "\n")
		if !ok {
			continue
		}
		if strings.HasPrefix(rest, addedNote) || strings.HasPrefix(rest, editedNote) {
			return true
		}
		if next, ok := strings.CutPrefix(rest, "\n=== "); ok {
			if line, _, _ := strings.Cut(next, "\n"); strings.HasSuffix(line, ") ===") {
				return true
			}
		}
	}
	return false
}
