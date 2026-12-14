package relay

import (
	"bytes"
	"encoding/base64"

	"github.com/gnosh-ai/gnosh/internal/term"
)

// maxCopy bounds the body of one clipboard write the scanner keeps. A
// longer one still reaches the terminal, as everything does, but is not
// copied.
const maxCopy = 8 << 20

// The states of a scanner.
const (
	stGround = iota // outside any sequence
	stEsc           // after ESC
	stOSC           // in the body of an operating system command, ESC ] ...
	stOSCEsc        // in such a body, after ESC: ESC \ ends it
)

// copyBody and askBody are how the bodies the scanner looks for begin: a
// clipboard write (OSC 52), and gnosh's request for a picture (its own
// OSC, term.PictureOSC), whose name follows.
var (
	copyBody = []byte("52;")
	askBody  = []byte(term.PictureAskBody)
)

// nameLen is how long a request's name is: 32 hexadecimal digits.
const nameLen = 32

// scanner finds the clipboard writes in what the far side sends: OSC 52,
// ESC ] 52 ; selections ; base64 text, ended by BEL or by ESC \. It only
// reads; what it reads is passed on whole by its caller. Queries (the
// text "?") and clears (no text) are not acted on, and neither are the
// 8-bit forms of the sequence, whose bytes are also parts of UTF-8
// characters. It finds gnosh's requests for a picture too (Ctrl+V over
// ssh, spec/DECISIONS.md item 444): ESC ] 46674 ; picture ; name, ended
// the same way, the name 32 lower-case hexadecimal digits.
type scanner struct {
	st   int
	body []byte
	// skip says the body is none the scanner looks for, or is too long
	// to keep: the rest of it is not kept.
	skip bool
}

// feed reads p, the next piece of what the far side sent, and calls found
// with the text of each clipboard write that ends in it, and asked (when
// it is not nil) with the name of each request for a picture.
func (s *scanner) feed(p []byte, found func(text string), asked func(name string)) {
	for _, b := range p {
		switch s.st {
		case stGround:
			if b == 0x1b {
				s.st = stEsc
			}
		case stEsc:
			s.afterEsc(b)
		case stOSC:
			switch b {
			case 0x07:
				s.end(found, asked)
			case 0x1b:
				s.st = stOSCEsc
			case 0x18, 0x1a:
				// CAN and SUB cancel a sequence.
				s.st = stGround
			default:
				if s.skip {
					continue
				}
				s.body = append(s.body, b)
				s.skip = !s.wanted()
			}
		case stOSCEsc:
			if b == '\\' {
				s.end(found, asked)
				continue
			}
			// Any other byte cancels the body, and the ESC begins
			// whatever comes next.
			s.afterEsc(b)
		}
	}
}

// wanted says whether the body so far may still be one the scanner looks
// for, and is not too long for it.
func (s *scanner) wanted() bool {
	n := len(s.body)
	switch {
	case n > maxCopy:
		return false
	case n <= len(askBody):
		// Not told apart yet, or only just.
		return begins(s.body, copyBody) || begins(s.body, askBody)
	case bytes.HasPrefix(s.body, askBody):
		return n <= len(askBody)+nameLen
	}
	return true // (a clipboard write: what else began is skipped by now)
}

// begins reports whether body and prefix agree as far as both go.
func begins(body, prefix []byte) bool {
	n := min(len(body), len(prefix))
	return bytes.Equal(body[:n], prefix[:n])
}

// afterEsc takes the byte after an ESC.
func (s *scanner) afterEsc(b byte) {
	switch b {
	case ']':
		if cap(s.body) > keptRoom {
			// (A long body that never ended gives its room back too.)
			s.body = nil
		}
		s.st, s.body, s.skip = stOSC, s.body[:0], false
	case 0x1b:
		s.st = stEsc
	default:
		s.st = stGround
	}
}

// keptRoom is the most room the scanner keeps for the next body once one
// has ended: a long copy's room is given back.
const keptRoom = 64 << 10

// end takes the end of a body, and calls found when it was a clipboard
// write with text in it, or asked when it was a request for a picture
// with a good name.
func (s *scanner) end(found func(text string), asked func(name string)) {
	s.st = stGround
	defer func() {
		if cap(s.body) > keptRoom {
			s.body = nil
		}
	}()
	if s.skip {
		return
	}
	if name, ok := bytes.CutPrefix(s.body, askBody); ok {
		if asked != nil && goodName(string(name)) {
			asked(string(name))
		}
		return
	}
	rest, ok := bytes.CutPrefix(s.body, copyBody)
	if !ok {
		return
	}
	_, data, ok := bytes.Cut(rest, []byte(";"))
	if !ok || len(data) == 0 || string(data) == "?" {
		return
	}
	text, err := base64.StdEncoding.DecodeString(string(data))
	if err != nil {
		text, err = base64.RawStdEncoding.DecodeString(string(data))
	}
	if err == nil && len(text) > 0 {
		found(string(text))
	}
}

// goodName reports whether name is one gnosh gives a request: 32
// lower-case hexadecimal digits. Only such a name goes into the command
// that writes the picture on the far side.
func goodName(name string) bool {
	if len(name) != nameLen {
		return false
	}
	for i := 0; i < len(name); i++ {
		if c := name[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
