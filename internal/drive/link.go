package drive

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// LinkWord is the word that starts gnosh as drive-link: what the login
// gnosh ssh makes for a link runs on the far side. It is spelled as a flag,
// so that a gnosh older than this, found where the login looks, refuses it
// as a flag it does not know: it would take a plain word, and what follows
// it, for a prompt, and answer it.
const LinkWord = "--drive-link"

// Dir is where, under the home folder, drive-link's sockets are: a folder
// only the person may enter.
const Dir = ".gnosh/drive"

// SocketPath is the socket the link of the request named by id waits on, in
// the home folder home.
func SocketPath(home, id string) string { return filepath.Join(home, Dir, id+".sock") }

// maxSocketPath is the longest path a Unix socket takes on every system
// gnosh runs on (macOS's 104 bytes, less the NUL that ends it).
const maxSocketPath = 103

// proofWait is how long drive-link waits for a gnosh that connected to say
// the name, badTries how many that cannot it lets try before it ends, and
// firstWait how long it waits for the gnosh that asked, which is waiting
// already, to come at all.
const (
	proofWait = 10 * time.Second
	badTries  = 5
)

var firstWait = time.Minute

// proof is the first thing a gnosh says on drive-link's socket, the
// request's token (Token), and taken the answer drive-link gives it.
type proof struct {
	Token string `json:"token"`
}

type taken struct {
	OK bool `json:"ok"`
}

// startLine is the first line drive-link writes to the person's machine,
// before which what a login prints (a shell's startup files that print, a
// banner) is passed over (Start).
const startLine = `{"link":"gnosh drive-link","version":1}`

// GoodPID reports whether s is a process id as a request for a link gives
// it: a decimal number from 2 to 2^22, the most Linux hands out.
func GoodPID(s string) (int, bool) {
	if len(s) == 0 || len(s) > 7 || s[0] == '0' {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, n >= 2 && n <= 1<<22
}

// LinkMain is gnosh run as drive-link, with the request's ID and the process
// id of the gnosh that asked: the far end of the login gnosh ssh made. It
// waits on SocketPath for that process, which proves itself with the
// request's name, and passes what it says to its own output, which goes to
// the person's machine, and what comes on its input back. No other process
// is let on: the socket says which process connected, and one not the
// asker's is turned away whatever it says. drive-link makes itself one no
// other process of the person's can look into, so that its pipes to the
// login cannot be opened from outside it. It serves that gnosh alone, once:
// it ends when that one goes (its session ended, or started again), or
// when its input ends (the person's machine ended the login, or the
// connection went), and the login with it.
func LinkMain(args []string) int {
	if len(args) != 2 || !GoodName(args[0]) {
		fmt.Fprintln(os.Stderr, "gnosh drive-link: the request's ID, 32 hexadecimal digits, and the process id of the gnosh that asked")
		return 2
	}
	pid, ok := GoodPID(args[1])
	if !ok {
		fmt.Fprintln(os.Stderr, "gnosh drive-link: the process id of the gnosh that asked is not one")
		return 2
	}
	keepToSelf()
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "gnosh drive-link: %v\n", err)
		return 1
	}
	if err := serveLink(home, args[0], pid, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "gnosh drive-link: %v\n", err)
		return 1
	}
	return 0
}

// serveLink is LinkMain's work, with the login's input and output.
func serveLink(home, id string, pid int, in io.Reader, out io.Writer) error {
	if _, err := io.WriteString(out, startLine+"\n"); err != nil {
		return err
	}
	dir := filepath.Join(home, Dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// (A folder made before keeps its mode: it is the person's to have
	// opened.)
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	path := SocketPath(home, id)
	if len(path) > maxSocketPath {
		return fmt.Errorf("the home folder's path is too long for a Unix socket under it (%s)", path)
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	defer ln.Close()
	if err := os.Chmod(path, 0o600); err != nil {
		return err
	}

	// The gnosh that asked is waiting: it comes within firstWait, or the
	// link ends.
	if ul, ok := ln.(*net.UnixListener); ok {
		_ = ul.SetDeadline(time.Now().Add(firstWait))
	}
	var c net.Conn
	var r *bufio.Reader
	for bad := 0; ; {
		c, err = ln.Accept()
		if err != nil {
			return errors.New("the gnosh that asked for the link did not come")
		}
		if r = proven(c, id, pid); r != nil {
			break
		}
		c.Close()
		if bad++; bad >= badTries {
			return errors.New("too many tries by a process that was not the one that asked, or without the request's name")
		}
	}
	ln.Close()
	defer c.Close()
	if err := writeMessage(c, nil, taken{OK: true}); err != nil {
		return err
	}
	// Both ways, until either ends. (What the gnosh said after its proof,
	// read with it, is in r.)
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(c, in)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(out, r)
		done <- struct{}{}
	}()
	<-done
	return nil
}

// proven reads the proof a process that connected gives, and returns what
// it reads on with when that process is the one of pid, and its proof the
// token whose ID is id; nil otherwise.
func proven(c net.Conn, id string, pid int) *bufio.Reader {
	if got, err := peerPID(c); err != nil || got != pid {
		return nil
	}
	_ = c.SetReadDeadline(time.Now().Add(proofWait))
	defer c.SetReadDeadline(time.Time{})
	r := bufio.NewReaderSize(c, 64<<10)
	line, err := r.ReadSlice('\n')
	if err != nil || len(line) > 256 {
		return nil
	}
	var p proof
	if json.Unmarshal(line, &p) != nil || !GoodName(p.Token) {
		return nil
	}
	if subtle.ConstantTimeCompare([]byte(idOf(p.Token)), []byte(id)) != 1 {
		return nil
	}
	return r
}

// peerPID is the process that connected on c, as the system says.
func peerPID(c net.Conn) (int, error) {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return 0, errors.New("not a Unix socket")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, err
	}
	var pid int
	var perr error
	if err := raw.Control(func(fd uintptr) { pid, perr = socketPeer(int(fd)) }); err != nil {
		return 0, err
	}
	return pid, perr
}

// Start reads on r past what a login printed before drive-link's first line
// (startLine), at most a few dozen lines, and returns r ready for the
// requests that follow. Without that line the link is no link.
func Start(r io.Reader) (io.Reader, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	for range 64 {
		line, err := br.ReadSlice('\n')
		// (At the end of a line: what printed before it without a line end of
		// its own, a title, a prompt, shares its line.)
		if bytes.HasSuffix(trimLine(line), []byte(startLine)) {
			return br, nil
		}
		if err == bufio.ErrBufferFull {
			return nil, errors.New("the login printed a line too long before drive-link began")
		}
		if err != nil {
			return nil, errors.New("drive-link did not begin on the far machine")
		}
	}
	return nil, errors.New("the login printed too much before drive-link began")
}

// trimLine is line without its line ending.
func trimLine(line []byte) []byte {
	for len(line) > 0 && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r') {
		line = line[:len(line)-1]
	}
	return line
}

// ErrNoLink says no link came: the socket the far side waits for was never
// made, in the time given.
var ErrNoLink = errors.New("no link came from the machine your terminal is on")

// Conn is a link to the person's machine, as the gnosh that asked for it
// holds it: requests go, and their answers come back.
type Conn struct {
	c    net.Conn
	r    *reader
	seal *Seal      // (what goes out under wmu, what comes in on read's goroutine)
	wmu  sync.Mutex // (one request is written at a time)
	mu   sync.Mutex
	next int64
	wait map[int64]chan Answer
	done chan struct{}
	err  error
}

// dialLook is how often Dial looks for the socket.
const dialLook = 100 * time.Millisecond

// SocketFits reports whether the socket of a link fits under the home folder
// home: a Unix socket's path has little room.
func SocketFits(home string) bool { return len(SocketPath(home, ID(""))) <= maxSocketPath }

// Dial waits, until ctx ends, for the socket of the request name in the
// home folder home, connects to it, proves itself with the name's token, and
// waits for drive-link to take it. What then goes between it and the
// person's machine is sealed with the name's key (Seal).
func Dial(ctx context.Context, home, name string) (*Conn, error) {
	if !GoodName(name) {
		return nil, errors.New("the request's name is not one gnosh makes")
	}
	path := SocketPath(home, ID(name))
	tick := time.NewTicker(dialLook)
	defer tick.Stop()
	var d net.Dialer
	for {
		if c, err := d.DialContext(ctx, "unix", path); err == nil {
			return prove(ctx, c, name)
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, ErrNoLink
			}
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}

// errNotTaken says drive-link turned this gnosh away: it shuts the socket
// on a process it does not take, before the proof or after it.
var errNotTaken = errors.New("drive-link did not take this gnosh: another process took the link first, or it is not the one that asked")

// prove shows name's token on c and waits, a while, for drive-link to take
// it.
func prove(ctx context.Context, c net.Conn, name string) (*Conn, error) {
	if err := writeMessage(c, nil, proof{Token: Token(name)}); err != nil {
		c.Close()
		return nil, errNotTaken
	}
	deadline := time.Now().Add(proofWait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.SetReadDeadline(deadline)
	r := newReader(c)
	var t taken
	if err := r.next(nil, &t); err != nil || !t.OK {
		c.Close()
		return nil, errNotTaken
	}
	_ = c.SetReadDeadline(time.Time{})
	return newConn(c, r, newSeal(name, farEnd)), nil
}

// newConn reads c's answers, on r, as they come, opening them with seal.
func newConn(c net.Conn, r *reader, seal *Seal) *Conn {
	k := &Conn{c: c, r: r, seal: seal, wait: map[int64]chan Answer{}, done: make(chan struct{})}
	go k.read()
	return k
}

func (k *Conn) read() {
	var err error
	for {
		var a Answer
		if err = k.r.next(k.seal, &a); err != nil {
			break
		}
		k.mu.Lock()
		ch := k.wait[a.ID]
		delete(k.wait, a.ID)
		k.mu.Unlock()
		if ch != nil {
			ch <- a
		}
	}
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		err = errors.New("the link to the machine your terminal is on ended")
	}
	k.mu.Lock()
	k.err = err
	for _, ch := range k.wait {
		close(ch)
	}
	k.wait = nil
	k.mu.Unlock()
	// (A link that read what did not open is no link: the person's machine
	// is told so, by its end, and frees what it held for it.)
	k.c.Close()
	close(k.done)
}

// Done is closed when the link has ended.
func (k *Conn) Done() <-chan struct{} { return k.done }

// Close ends the link from this end.
func (k *Conn) Close() error { return k.c.Close() }

// Call sends the request op with args and waits for its answer, which it
// puts in out (when out is not nil), until ctx ends. What the person's
// machine said went wrong is the error.
func (k *Conn) Call(ctx context.Context, op string, args, out any) error {
	var raw json.RawMessage
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			return err
		}
		raw = b
	}
	ch := make(chan Answer, 1)
	k.mu.Lock()
	if k.wait == nil {
		err := k.err
		k.mu.Unlock()
		return err
	}
	k.next++
	id := k.next
	k.wait[id] = ch
	k.mu.Unlock()
	k.wmu.Lock()
	// (A write the person's machine does not take in ends with ctx; a write
	// that failed may have been half done, which leaves the link broken, and
	// it is closed.)
	fired := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = k.c.SetWriteDeadline(time.Now())
		close(fired)
	})
	err := writeMessage(k.c, k.seal, Request{ID: id, Op: op, Args: raw})
	if !stop() {
		<-fired
		_ = k.c.SetWriteDeadline(time.Time{})
	}
	if err != nil && !errors.Is(err, errOverLink) {
		_ = k.c.Close()
	}
	k.wmu.Unlock()
	if err != nil {
		k.forget(id)
		return err
	}
	select {
	case a, ok := <-ch:
		if !ok {
			k.mu.Lock()
			err := k.err
			k.mu.Unlock()
			return err
		}
		if a.Error != "" {
			return &FarError{Text: a.Error}
		}
		if out != nil && len(a.Data) > 0 {
			return json.Unmarshal(a.Data, out)
		}
		return nil
	case <-ctx.Done():
		k.forget(id)
		return ctx.Err()
	}
}

func (k *Conn) forget(id int64) {
	k.mu.Lock()
	if k.wait != nil {
		delete(k.wait, id)
	}
	k.mu.Unlock()
}

// FarError is what the person's machine said a request could not do.
type FarError struct{ Text string }

func (e *FarError) Error() string { return e.Text }

// Serve answers the requests that come on r with h, writing the answers to
// w, one request at a time, until r ends or ctx does: each opened and sealed
// with seal, the person's machine's end of the link (MacSeal). A request h
// does not know is answered with that. One that does not open ends it.
func Serve(ctx context.Context, r io.Reader, w io.Writer, seal *Seal, h func(ctx context.Context, op string, args json.RawMessage) (any, error)) error {
	rd := newReader(r)
	for {
		var req Request
		if err := rd.next(seal, &req); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		a := Answer{ID: req.ID}
		data, err := h(ctx, req.Op, req.Args)
		switch {
		case err != nil:
			a.Error = oneLine(err.Error())
		case data != nil:
			b, merr := json.Marshal(data)
			if merr != nil {
				a.Error = merr.Error()
			} else {
				a.Data = b
			}
		}
		err = writeMessage(w, seal, a)
		if errors.Is(err, errOverLink) {
			// (An answer too long goes as the failure it is.)
			err = writeMessage(w, seal, Answer{ID: req.ID, Error: "the answer was more than the link takes"})
		}
		if err != nil {
			return err
		}
	}
}

// oneLine is s on one line, for an answer's error.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 2000 {
		s = s[:2000] + "…"
	}
	return s
}
