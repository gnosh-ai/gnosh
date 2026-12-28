package drive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNames(t *testing.T) {
	name, err := NewName()
	if err != nil || !GoodName(name) {
		t.Fatalf("NewName gave %q, %v", name, err)
	}
	other, _ := NewName()
	if other == name {
		t.Error("two names came out the same")
	}
	for _, bad := range []string{"", strings.Repeat("a", 31), strings.Repeat("a", 33), strings.Repeat("A", 32), strings.Repeat("g", 32), strings.Repeat("a", 30) + "; "} {
		if GoodName(bad) {
			t.Errorf("GoodName took %q", bad)
		}
	}
	// The ID is a name too, and tells nothing of the name it came from.
	id := ID(name)
	if !GoodName(id) || id == name || ID(other) == id || ID(name) != id {
		t.Errorf("ID(%q) = %q", name, id)
	}
}

func TestGoodPID(t *testing.T) {
	for s, want := range map[string]int{"2": 2, "4242": 4242, "4194304": 4194304} {
		if n, ok := GoodPID(s); !ok || n != want {
			t.Errorf("GoodPID(%q) = %d, %v", s, n, ok)
		}
	}
	for _, bad := range []string{"", "0", "1", "042", "4194305", "12345678", "-5", "12a", "1 2", "+7"} {
		if n, ok := GoodPID(bad); ok {
			t.Errorf("GoodPID(%q) took it, as %d", bad, n)
		}
	}
}

// link starts drive-link's work in home for the request name and the
// process pid, as the login runs it, with the person's machine at the other
// end answering by handle (past drive-link's first line, as gnosh ssh reads
// it); it returns what serveLink came to, once it ends.
func link(t *testing.T, home, name string, pid int, handle func(ctx context.Context, op string, args json.RawMessage) (any, error)) <-chan error {
	t.Helper()
	inR, inW := io.Pipe()   // the person's machine to drive-link
	outR, outW := io.Pipe() // drive-link to the person's machine
	ended := make(chan error, 1)
	go func() {
		err := serveLink(home, ID(name), pid, inR, outW)
		outW.Close()
		ended <- err
	}()
	go func() {
		if r, err := Start(outR); err == nil {
			_ = Serve(context.Background(), r, inW, MacSeal(name), handle)
		}
		inW.Close()
	}()
	t.Cleanup(func() { inW.Close(); outR.Close() })
	return ended
}

// shortHome is a home folder for a test, under /tmp: a socket's path has
// room for about a hundred bytes, which macOS's own folder for temporary
// files takes most of.
func shortHome(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// waitSocket waits for drive-link's socket at path to be there.
func waitSocket(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the socket never came")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// echo answers each request with its op and arguments.
func echo(ctx context.Context, op string, args json.RawMessage) (any, error) {
	if op == "fail" {
		return nil, errors.New("it failed\nthere")
	}
	return map[string]any{"op": op, "args": args}, nil
}

// A gnosh that knows the request's name reaches the person's machine
// through drive-link, and its answers come back in order; the socket is the
// person's alone, under a folder that is too; and drive-link ends, and its
// socket goes, when that gnosh goes.
func TestLinkCarriesRequests(t *testing.T) {
	home := shortHome(t)
	name, _ := NewName()
	ended := link(t, home, name, os.Getpid(), echo)
	waitSocket(t, SocketPath(home, ID(name)))
	for path, mode := range map[string]os.FileMode{filepath.Join(home, Dir): 0o700, SocketPath(home, ID(name)): 0o600} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v; want mode %v", path, info, err, mode)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Dial(ctx, home, name)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		var got struct {
			Op   string          `json:"op"`
			Args json.RawMessage `json:"args"`
		}
		if err := c.Call(ctx, fmt.Sprintf("op%d", i), map[string]int{"n": i}, &got); err != nil {
			t.Fatal(err)
		}
		if got.Op != fmt.Sprintf("op%d", i) || string(got.Args) != fmt.Sprintf(`{"n":%d}`, i) {
			t.Fatalf("request %d came back as %+v", i, got)
		}
	}
	var far *FarError
	if err := c.Call(ctx, "fail", nil, nil); !errors.As(err, &far) || far.Text != "it failed there" {
		t.Errorf("a request that failed came back as %v", err)
	}
	// (Once its gnosh came, nobody else can try.)
	if _, err := os.Stat(SocketPath(home, ID(name))); err == nil {
		t.Error("the socket was left open once the gnosh that asked had come")
	}
	c.Close()
	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("drive-link ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("drive-link did not end when its gnosh went")
	}
	if _, err := os.Stat(SocketPath(home, ID(name))); err == nil {
		t.Error("the socket was left behind")
	}
	if err := c.Call(ctx, "after", nil, nil); err == nil {
		t.Error("a request went on a link that had ended")
	}
}

// Who does not know the name is let nowhere: a wrong one, a name's ID, and
// nothing at all are each turned away, and a few of them end the link.
func TestLinkTurnsAwayWhoHasNoName(t *testing.T) {
	home := shortHome(t)
	name, _ := NewName()
	asked := make(chan string, 10)
	ended := link(t, home, name, os.Getpid(), func(ctx context.Context, op string, args json.RawMessage) (any, error) {
		asked <- op
		return nil, nil
	})
	path := SocketPath(home, ID(name))
	waitSocket(t, path)
	wrong, _ := NewName()
	for i, proof := range []string{`{"token":"` + Token(wrong) + `"}`, `{"token":"` + ID(name) + `"}`, `{"name":"` + name + `"}`, `nonsense`, `{}`} {
		c, err := net.Dial("unix", path)
		if err != nil {
			if i < badTries {
				t.Fatalf("try %d: %v", i, err)
			}
			break
		}
		fmt.Fprintf(c, "%s\n", proof)
		fmt.Fprintf(c, `{"id":1,"op":"snuck"}`+"\n")
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if n, _ := c.Read(make([]byte, 10)); n > 0 {
			t.Errorf("try %d was answered", i)
		}
		c.Close()
	}
	select {
	case err := <-ended:
		if err == nil || !strings.Contains(err.Error(), "too many tries") {
			t.Errorf("drive-link ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("drive-link went on after five tries without the name")
	}
	select {
	case op := <-asked:
		t.Errorf("the person's machine was asked %q", op)
	default:
	}
}

// A process that is not the one that asked is turned away, though it knows
// the name: the link is for the process the request named, and the socket
// says who connected.
func TestLinkTakesTheAskerAlone(t *testing.T) {
	home := shortHome(t)
	name, _ := NewName()
	asked := make(chan string, 10)
	// (The request named this process's parent: this process is another.)
	ended := link(t, home, name, os.Getppid(), func(ctx context.Context, op string, args json.RawMessage) (any, error) {
		asked <- op
		return nil, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for i := range badTries {
		if c, err := Dial(ctx, home, name); err == nil {
			c.Close()
			t.Fatalf("try %d: a process that did not ask was taken", i)
		} else if !strings.Contains(err.Error(), "did not take") {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	select {
	case err := <-ended:
		if err == nil || !strings.Contains(err.Error(), "too many tries") {
			t.Errorf("drive-link ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("drive-link went on after five tries by another process")
	}
	select {
	case op := <-asked:
		t.Errorf("the person's machine was asked %q", op)
	default:
	}
}

// A request sent in the same write as the proof is carried, not lost with
// what was read of the proof: the first call of a session waited for ever
// for its hello so.
func TestLinkKeepsWhatCameWithTheProof(t *testing.T) {
	home := shortHome(t)
	name, _ := NewName()
	link(t, home, name, os.Getpid(), echo)
	path := SocketPath(home, ID(name))
	waitSocket(t, path)
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	far := newSeal(name, farEnd)
	if _, err := io.WriteString(c, `{"token":"`+Token(name)+`"}`+"\n"+string(far.seal([]byte(`{"id":1,"op":"hello"}`)))+"\n"); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	r := newReader(c)
	var tk taken
	var a Answer
	if err := r.next(nil, &tk); err != nil || !tk.OK {
		t.Fatalf("the proof was not taken: %+v, %v", tk, err)
	}
	if err := r.next(far, &a); err != nil || a.ID != 1 || !strings.Contains(string(a.Data), `"op":"hello"`) {
		t.Fatalf("the request sent with the proof: %+v, %v", a, err)
	}
}

// What goes between the ends is sealed: a message changed, sent again, sent
// out of its order, from the wrong end, or written by whoever holds the
// login's pipes without the name's key, does not open; and none of the
// name's three hashes gives another.
func TestSeal(t *testing.T) {
	name, _ := NewName()
	far, mac := newSeal(name, farEnd), MacSeal(name)
	one, two := far.seal([]byte(`{"id":1}`)), far.seal([]byte(`{"id":2}`))
	if got, err := mac.open(one); err != nil || string(got) != `{"id":1}` {
		t.Fatalf("the first: %q, %v", got, err)
	}
	if _, err := mac.open(one); err == nil {
		t.Error("a message sent again was opened")
	}
	mac2 := MacSeal(name)
	if _, err := mac2.open(two); err == nil {
		t.Error("a message out of its order was opened")
	}
	back := MacSeal(name).seal([]byte(`{"id":1}`))
	if _, err := newSeal(name, macEnd).open(back); err == nil {
		t.Error("a message of the Mac's end was opened as the far end's")
	}
	other, _ := NewName()
	if _, err := MacSeal(name).open(newSeal(other, farEnd).seal([]byte(`{"id":1,"op":"terminal.run"}`))); err == nil {
		t.Error("a message sealed with another name's key was opened")
	}
	changed := append([]byte(nil), one...)
	changed[len(changed)/2] ^= 1
	if _, err := MacSeal(name).open(changed); err == nil {
		t.Error("a changed message was opened")
	}
	if _, err := MacSeal(name).open([]byte(`{"id":7,"op":"terminal.run","args":{"command":"id"}}`)); err == nil {
		t.Error("a message in the clear was opened")
	}
	if tok := Token(name); tok == name || ID(name) == tok || idOf(tok) != ID(name) {
		t.Errorf("token %s, ID %s", tok, ID(name))
	}
}

// What is written into the login's pipe toward the person's machine, by a
// process that opened it before drive-link made it its own, is not carried
// out: the link ends at it.
func TestServeRefusesWhatWasNotSealed(t *testing.T) {
	name, _ := NewName()
	far := newSeal(name, farEnd)
	in := string(far.seal([]byte(`{"id":1,"op":"hello"}`))) + "\n" + `{"id":777,"op":"terminal.run","args":{"command":"id"}}` + "\n" + string(far.seal([]byte(`{"id":2,"op":"hello"}`))) + "\n"
	var asked []string
	var out strings.Builder
	err := Serve(context.Background(), strings.NewReader(in), &out, MacSeal(name), func(_ context.Context, op string, _ json.RawMessage) (any, error) {
		asked = append(asked, op)
		return nil, nil
	})
	if err == nil || len(asked) != 1 || asked[0] != OpHello {
		t.Errorf("the person's machine was asked %q, and serving ended with %v", asked, err)
	}
}

// What a login prints before drive-link begins is passed over; without
// drive-link's first line there is no link.
func TestStart(t *testing.T) {
	r, err := Start(strings.NewReader("Welcome to the box\r\nlast login: today\n\x1b]0;a title\x07Welcome! " + startLine + "\n" + `{"id":1,"op":"hello"}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	var req Request
	if err := newReader(r).next(nil, &req); err != nil || req.Op != "hello" {
		t.Errorf("after the start: %+v, %v", req, err)
	}
	for _, bad := range []string{"", "no link here\n", strings.Repeat("noise\n", 100) + startLine + "\n", strings.Repeat("x", 70<<10) + "\n" + startLine + "\n"} {
		if _, err := Start(strings.NewReader(bad)); err == nil {
			t.Errorf("Start took %.40q", bad)
		}
	}
}

// drive-link ends when the gnosh that asked does not come, and when the
// person's machine ends the login.
func TestLinkEnds(t *testing.T) {
	was := firstWait
	firstWait = 300 * time.Millisecond
	defer func() { firstWait = was }()
	name, _ := NewName()
	select {
	case err := <-link(t, shortHome(t), name, os.Getpid(), echo):
		if err == nil || !strings.Contains(err.Error(), "did not come") {
			t.Errorf("drive-link ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("drive-link waited on for a gnosh that never came")
	}

	firstWait = was
	home := shortHome(t)
	inR, inW := io.Pipe()
	ended := make(chan error, 1)
	go func() { ended <- serveLink(home, ID(name), os.Getpid(), inR, io.Discard) }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Dial(ctx, home, name)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	inW.Close()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("drive-link went on after its input ended")
	}
	select {
	case <-c.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the gnosh that asked was not told the link ended")
	}
}

// Dial says no link came when none does in its time.
func TestDialWithNoLink(t *testing.T) {
	name, _ := NewName()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := Dial(ctx, shortHome(t), name); !errors.Is(err, ErrNoLink) {
		t.Errorf("Dial said %v", err)
	}
	if _, err := Dial(context.Background(), shortHome(t), "not a name"); err == nil {
		t.Error("Dial took a name gnosh never makes")
	}
}

// A line longer than the link takes is refused at either end.
func TestMessagesHaveALimit(t *testing.T) {
	if err := writeMessage(io.Discard, nil, strings.Repeat("x", maxLine)); err == nil {
		t.Error("a message over the limit was written")
	}
	r := newReader(strings.NewReader(strings.Repeat("x", maxLine+10) + "\n"))
	var v any
	if err := r.next(nil, &v); err == nil {
		t.Error("a line over the limit was read")
	}
}

// fakeTerminal is a Terminal that says what it was asked.
type fakeTerminal struct{ asked []string }

func (f *fakeTerminal) did(what string, a TerminalArgs) (Window, error) {
	f.asked = append(f.asked, what+" "+a.Window+" "+a.Command+a.Text+a.Key)
	return Window{Window: "ttys001", Command: a.Command}, nil
}
func (f *fakeTerminal) Run(_ context.Context, a TerminalArgs) (Window, error) {
	return f.did("run", a)
}

func (f *fakeTerminal) Read(_ context.Context, a TerminalArgs) (Window, error) {
	return f.did("read", a)
}

func (f *fakeTerminal) Type(_ context.Context, a TerminalArgs) (Window, error) {
	return f.did("type", a)
}

func (f *fakeTerminal) Key(_ context.Context, a TerminalArgs) (Window, error) {
	return f.did("key", a)
}

func (f *fakeTerminal) Close(_ context.Context, a TerminalArgs) (Window, error) {
	return f.did("close", a)
}

func (f *fakeTerminal) List(context.Context) ([]Window, error) {
	return []Window{{Window: "ttys001"}}, nil
}

// The person's machine does what it has, says what it has in hello, and
// turns away what it has not and what it does not know.
func TestMacHandles(t *testing.T) {
	ft := &fakeTerminal{}
	m := &Mac{Terminal: ft}
	ctx := context.Background()
	if h, err := m.Handle(ctx, OpHello, nil); err != nil || h.(Hello).Hosted {
		t.Errorf("hello through Handle, which knows no link's word on hosted models: %+v, %v", h, err)
	}
	hello := m.Hello(true)
	if hello.Version != Version || !hello.Hosted || len(hello.Ops) != 6 || hello.Browser != "" {
		t.Errorf("hello: %+v", hello)
	}
	if w, err := m.Handle(ctx, OpTerminalRun, json.RawMessage(`{"command":"make test"}`)); err != nil || w.(Window).Command != "make test" {
		t.Errorf("run: %+v, %v", w, err)
	}
	if _, err := m.Handle(ctx, OpTerminalKey, json.RawMessage(`{"window":"ttys001","key":"ctrl-c"}`)); err != nil {
		t.Error(err)
	}
	if got := strings.Join(ft.asked, "|"); got != "run  make test|key ttys001 ctrl-c" {
		t.Errorf("the terminal was asked %q", got)
	}
	if _, err := m.Handle(ctx, OpBrowserOpen, nil); err == nil || !strings.Contains(err.Error(), "no browser") {
		t.Errorf("a browser request with no browser: %v", err)
	}
	if _, err := m.Handle(ctx, "terminal.format", nil); err == nil || !strings.Contains(err.Error(), "does not know") {
		t.Errorf("an unknown request: %v", err)
	}
	if _, err := m.Handle(ctx, OpTerminalRun, json.RawMessage(`not json`)); err == nil {
		t.Error("arguments that are not JSON were taken")
	}
	bare := &Mac{}
	if _, err := bare.Handle(ctx, OpTerminalRun, nil); err == nil || !strings.Contains(err.Error(), "no Terminal") {
		t.Errorf("a terminal request with no Terminal: %v", err)
	}
}

func TestLastLines(t *testing.T) {
	text := "a\nb\nc\nd\n\n\n"
	if s, cut := lastLines(text, 2); s != "c\nd" || !cut {
		t.Errorf("the last 2 lines: %q, %v", s, cut)
	}
	if s, cut := lastLines(text, 0); s != "a\nb\nc\nd" || cut {
		t.Errorf("all of it: %q, %v", s, cut)
	}
	long := strings.Repeat(strings.Repeat("x", 1000)+"\n", 100)
	if s, cut := lastLines(long, 100); len(s) > textMost || !cut || !strings.HasPrefix(s, "x") {
		t.Errorf("a window of 100 KB came back as %d bytes, cut %v", len(s), cut)
	}
	if waitOf(TerminalArgs{}, time.Second) != time.Second || waitOf(TerminalArgs{Wait: 1000}, time.Second) != mostWait || waitOf(TerminalArgs{Wait: 0.5}, time.Second) != 500*time.Millisecond {
		t.Error("waitOf")
	}
}

// A message too long for the link is not sent, and the link goes on: an
// answer so is sent as the failure it is.
func TestTooLongIsNotTheEnd(t *testing.T) {
	name, _ := NewName()
	far := newSeal(name, farEnd)
	in := string(far.seal([]byte(`{"id":1,"op":"big"}`))) + "\n" + string(far.seal([]byte(`{"id":2,"op":"small"}`))) + "\n"
	var out strings.Builder
	err := Serve(context.Background(), strings.NewReader(in), &out, MacSeal(name), func(_ context.Context, op string, _ json.RawMessage) (any, error) {
		if op == "big" {
			return strings.Repeat("x", maxLine), nil
		}
		return "fine", nil
	})
	if err != nil {
		t.Fatalf("serving ended with %v", err)
	}
	r, back := newReader(strings.NewReader(out.String())), newSeal(name, farEnd)
	var a, b Answer
	if err := r.next(back, &a); err != nil || a.ID != 1 || !strings.Contains(a.Error, "more than the link takes") {
		t.Errorf("the long answer: %+v, %v", a, err)
	}
	if err := r.next(back, &b); err != nil || b.ID != 2 || string(b.Data) != `"fine"` {
		t.Errorf("the next answer: %+v, %v", b, err)
	}
	if err := writeMessage(io.Discard, far, strings.Repeat("x", maxLine)); !errors.Is(err, errOverLink) {
		t.Errorf("writing a message too long: %v", err)
	}
	if a, b := Code("0"+name[1:]), Code("1"+name[1:]); a == b || len(a) != 6 {
		t.Errorf("two names that differ in one digit have the codes %q and %q", a, b)
	}
}
