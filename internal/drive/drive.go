// Package drive is how gnosh on a machine the person reaches with ssh
// drives a browser and Terminal windows on the person's own machine, the one
// their terminal is on, where gnosh ssh runs (spec/DECISIONS.md item 512).
//
// The far side asks for a link by writing gnosh's own OSC to the terminal
// (term.DriveAsk), with a name it made up, a secret that goes nowhere but
// through the terminal, and its process id. gnosh ssh finds it on its way
// through and, where the person's own gnosh.json lists the far machine in
// driveFrom, makes a login of its own with the person's key, as it does for
// a picture (item 444): a key that asks for a touch (Touch ID) asks for it
// then, so the far side can ask to drive but never begin unseen. The login
// runs the far side's installed gnosh with LinkWord (LinkMain), the link's
// ID and the process id, never the name; drive-link waits on a Unix socket
// only the person may reach for that process, which shows the name's token
// (Dial). From then on that gnosh's requests go down the login to the
// person's machine, where gnosh ssh carries them out (Mac) and answers, each
// way sealed with the name's key (Seal), which neither drive-link nor the
// login holds.
//
// What the person's machine does is a short list (the Op constants): open,
// read and type into Terminal windows of its own, and drive a Brave of its
// own, in a profile of its own. Nothing else of the machine is reached, but
// through what those run, and a far machine is listed in driveFrom only by
// the person's own hand.
package drive

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Version is the link's own: a gnosh at either end that speaks a newer one
// says so in hello, and the other keeps to what both know.
const Version = 1

// The requests the person's machine carries out. hello comes first: its
// answer is a Hello.
const (
	OpHello = "hello"

	OpTerminalRun   = "terminal.run"
	OpTerminalRead  = "terminal.read"
	OpTerminalType  = "terminal.type"
	OpTerminalKey   = "terminal.key"
	OpTerminalClose = "terminal.close"
	OpTerminalList  = "terminal.list"

	OpBrowserOpen       = "browser.open"
	OpBrowserGo         = "browser.go"
	OpBrowserRead       = "browser.read"
	OpBrowserClick      = "browser.click"
	OpBrowserType       = "browser.type"
	OpBrowserKey        = "browser.key"
	OpBrowserScroll     = "browser.scroll"
	OpBrowserScreenshot = "browser.screenshot"
	OpBrowserEval       = "browser.eval"
	OpBrowserConsole    = "browser.console"
	OpBrowserTabs       = "browser.tabs"
)

// Request is one request of the far side's: Op, with Args for it.
type Request struct {
	ID   int64           `json:"id"`
	Op   string          `json:"op"`
	Args json.RawMessage `json:"args,omitempty"`
}

// Answer answers the request of its ID: what came of it, or why nothing did.
type Answer struct {
	ID    int64           `json:"id"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// Hello is what the person's machine says of itself, in answer to hello.
type Hello struct {
	Version int `json:"version"`
	// Machine names the person's machine, as it calls itself.
	Machine string `json:"machine"`
	// Ops are the requests it carries out: on a machine with no Terminal
	// (Apple's) or no browser gnosh knows, theirs are left out.
	Ops []string `json:"ops"`
	// Hosted says the person lets what comes from the machine go to a model
	// that is not on their own machines (the word "hosted" in driveFrom).
	// Without it, the far side keeps it from one.
	Hosted bool `json:"hosted,omitempty"`
	// Browser names the browser it drives ("Brave Browser"), "" for none.
	Browser string `json:"browser,omitempty"`
}

// TerminalArgs are a terminal request's arguments.
type TerminalArgs struct {
	// Command is what terminal.run runs, in a new window, in the person's
	// own shell.
	Command string `json:"command,omitempty"`
	// Window names a window terminal.run opened: its terminal's device,
	// such as "ttys012".
	Window string `json:"window,omitempty"`
	// Text is the line terminal.type types; Enter follows it.
	Text string `json:"text,omitempty"`
	// Key is the key terminal.key presses: one of TerminalKeys.
	Key string `json:"key,omitempty"`
	// Lines is how many of the last lines terminal.read gives, and
	// terminal.run once it has waited.
	Lines int `json:"lines,omitempty"`
	// Wait is how many seconds terminal.run and terminal.type wait, at
	// most, for what was run to end, before they say what the window holds.
	Wait float64 `json:"wait,omitempty"`
}

// TerminalKeys are the keys terminal.key presses, and the signal each sends
// to what runs in front in the window.
var TerminalKeys = []string{"ctrl-c", "ctrl-z", `ctrl-\`}

// Window is a Terminal window terminal.run opened, as it stands.
type Window struct {
	Window string `json:"window"`
	// Command is what was run in it.
	Command string `json:"command"`
	// Busy says something other than the shell runs in it.
	Busy bool `json:"busy"`
	// Programs are what runs in it, as Terminal names them.
	Programs []string `json:"programs,omitempty"`
	// Gone says the window was closed.
	Gone bool `json:"gone,omitempty"`
	// Text is the end of what the window shows, for run, read and type;
	// Cut says lines before it were left out.
	Text string `json:"text,omitempty"`
	Cut  bool   `json:"cut,omitempty"`
}

// BrowserArgs are a browser request's arguments.
type BrowserArgs struct {
	// URL is where browser.open and browser.go go; browser.go also takes
	// "back", "forward" and "reload".
	URL string `json:"url,omitempty"`
	// Ref is an element of the page as browser.read numbered it.
	Ref int `json:"ref,omitempty"`
	// X and Y are a point of the page's view, in CSS pixels, as a
	// screenshot shows it.
	X float64 `json:"x,omitempty"`
	Y float64 `json:"y,omitempty"`
	// Text is what browser.type types.
	Text string `json:"text,omitempty"`
	// Submit has browser.type press Enter after the text.
	Submit bool `json:"submit,omitempty"`
	// Key is the key browser.key presses, with + between it and the keys
	// held down: "Enter", "Ctrl+A", "Shift+Tab".
	Key string `json:"key,omitempty"`
	// JS is the expression browser.eval runs in the page.
	JS string `json:"js,omitempty"`
	// Tab names a tab, as browser.tabs lists them.
	Tab string `json:"tab,omitempty"`
	// Close has browser.tabs close Tab.
	Close bool `json:"close,omitempty"`
	// Down is how many views browser.scroll scrolls down: less than 0 is
	// up. With Ref it scrolls that element into view instead.
	Down float64 `json:"down,omitempty"`
	// Port has browser.open start the browser with its DevTools port open
	// on this one (--remote-debugging-port), for the person's own tools.
	Port int `json:"port,omitempty"`
	// Flags are more of the browser's own switches for browser.open, as
	// they go on its command line.
	Flags []string `json:"flags,omitempty"`
}

// Page is a tab's page as browser.read reads it.
type Page struct {
	Tab   string `json:"tab"`
	URL   string `json:"url"`
	Title string `json:"title"`
	// Text is the page's text, its elements that can be clicked or typed
	// into numbered ([12] button "Send"); Cut says the end was left out.
	Text string `json:"text"`
	Cut  bool   `json:"cut,omitempty"`
}

// Shot is a screenshot of a tab's view: a PNG of Width by Height pixels,
// one to each CSS pixel of the view (shrunk to that when the screen has
// more).
type Shot struct {
	Tab    string `json:"tab"`
	PNG    []byte `json:"png"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Tab is a tab of the browser.
type Tab struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	Current bool   `json:"current,omitempty"`
}

// Done is what a request that changes something says: what the tab is now.
type Done struct {
	Tab   string `json:"tab,omitempty"`
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
	// Said is a line about what happened, when there is more to say.
	Said string `json:"said,omitempty"`
}

// Console is what pages of the browser logged since the last look.
type Console struct {
	Entries []ConsoleEntry `json:"entries"`
	// Dropped is how many were let go, the oldest, for room.
	Dropped int `json:"dropped,omitempty"`
}

// ConsoleEntry is one thing a page logged: console.log and its kin, an
// exception nobody caught, or the browser's own word (a load that failed).
type ConsoleEntry struct {
	Tab   string `json:"tab"`
	Level string `json:"level"`
	Text  string `json:"text"`
	// Where is the script and line it came from, when known.
	Where string `json:"where,omitempty"`
}

// Eval is what browser.eval's expression came to, as JSON, or the
// exception it threw.
type Eval struct {
	Value     json.RawMessage `json:"value,omitempty"`
	Exception string          `json:"exception,omitempty"`
	Cut       bool            `json:"cut,omitempty"`
}

// errOverLink says a message is more than the link takes; it was not sent.
var errOverLink = errors.New("a message is more than the link takes")

// maxLine bounds one message on the link: a screenshot is the largest
// thing that goes.
const maxLine = 32 << 20

// writeMessage writes v as one line of JSON, sealed with s where s is not
// nil.
func writeMessage(w io.Writer, s *Seal, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	// (Measured as it would go, before it is sealed: one too long is not
	// numbered, nor written, and the link goes on.)
	if n := base64.RawStdEncoding.EncodedLen(len(b) + 16); len(b) >= maxLine || s != nil && n >= maxLine {
		return fmt.Errorf("%w (%d bytes)", errOverLink, len(b))
	}
	if s != nil {
		b = s.seal(b)
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// reader reads the link's messages, a line of JSON each.
type reader struct{ r *bufio.Reader }

func newReader(r io.Reader) *reader {
	if br, ok := r.(*bufio.Reader); ok && br.Size() >= 64<<10 {
		return &reader{r: br}
	}
	return &reader{r: bufio.NewReaderSize(r, 64<<10)}
}

// next reads the next message into v, opened with s where s is not nil. A
// line longer than maxLine is an error, and the link is not read on after
// one.
func (m *reader) next(s *Seal, v any) error {
	var line []byte
	for {
		part, isPrefix, err := m.r.ReadLine()
		if err != nil {
			if err == io.EOF && len(line) > 0 {
				err = io.ErrUnexpectedEOF
			}
			return err
		}
		line = append(line, part...)
		if len(line) >= maxLine {
			return errors.New("a message on the link was too long")
		}
		if !isPrefix {
			break
		}
	}
	if s != nil {
		plain, err := s.open(line)
		if err != nil {
			return err
		}
		line = plain
	}
	return json.Unmarshal(line, v)
}

// NewName is a new request's name: 32 lower-case hexadecimal digits, from
// the system's random source. It is the link's secret.
func NewName() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// GoodName reports whether s is one NewName makes: 32 lower-case
// hexadecimal digits. Only such a name, and its ID, go into a command.
func GoodName(s string) bool {
	if len(s) != 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// The three things a request's name gives, each a hash from which the one
// before it cannot be worked out: the token the gnosh that asked shows
// drive-link (Token), the ID drive-link and the socket are known by, on the
// login's command line and as the socket's file name (ID), and the key the
// two ends seal what goes between them with (Seal), which only they hold.
// drive-link and the login carry the messages and can neither read nor
// forge one.

// Code is what the person is shown of a request, on both machines (the
// dialog of the one their terminal is on, the call's line on the far one),
// so that they let the very request gnosh made, and not one another process
// wrote: six hexadecimal digits of a hash of its own.
func Code(name string) string { return hashOf("gnosh drive code", name)[:6] }

// Token is what the gnosh that asked shows drive-link, to be taken.
func Token(name string) string { return hashOf("gnosh drive token", name) }

// ID is what the link is known by where it can be seen.
func ID(name string) string { return idOf(Token(name)) }

// idOf is the ID of a token.
func idOf(token string) string { return hashOf("gnosh drive id", token) }

func hashOf(what, of string) string {
	sum := sha256.Sum256([]byte(what + "\x00" + of))
	return hex.EncodeToString(sum[:16])
}

// Seal seals what one end of a link sends, and opens what the other end
// sent: AES-GCM with the key the name gives, each message numbered in its
// own direction, so that one changed, taken out, put in, sent again or out
// of its order does not open, and the link ends. drive-link and the login
// between the ends (a process of the person's on the far machine could open
// the login's pipes before drive-link made them its own) carry what they
// cannot read.
type Seal struct {
	aead      cipher.AEAD
	out, in   byte
	sent, got uint64
}

// The ends of a link, as a message's direction says.
const (
	farEnd = 1 // gnosh on the far machine
	macEnd = 2 // gnosh ssh on the person's machine
)

// MacSeal is the Seal of the person's machine's end of the link of name.
func MacSeal(name string) *Seal { return newSeal(name, macEnd) }

func newSeal(name string, end byte) *Seal {
	key := sha256.Sum256([]byte("gnosh drive key\x00" + name))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err) // (a 32-byte key always makes one)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	s := &Seal{aead: aead, out: end, in: farEnd}
	if end == farEnd {
		s.in = macEnd
	}
	return s
}

// nonce is the nonce of the message numbered n going from end.
func nonce(end byte, n uint64) []byte {
	b := make([]byte, 12)
	b[0] = end
	binary.BigEndian.PutUint64(b[4:], n)
	return b
}

// seal seals the next message going out.
func (s *Seal) seal(plain []byte) []byte {
	ct := s.aead.Seal(nil, nonce(s.out, s.sent), plain, nil)
	s.sent++
	return []byte(base64.RawStdEncoding.EncodeToString(ct))
}

// open opens the next message coming in.
func (s *Seal) open(line []byte) ([]byte, error) {
	ct, err := base64.RawStdEncoding.DecodeString(string(line))
	if err == nil {
		var plain []byte
		if plain, err = s.aead.Open(nil, nonce(s.in, s.got), ct, nil); err == nil {
			s.got++
			return plain, nil
		}
	}
	return nil, errors.New("a message on the link was not the other end's, or not the one it sent next: the link ends")
}
