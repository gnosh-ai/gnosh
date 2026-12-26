package drive

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// desktop skips a test that opens windows on this Mac's screen, unless
// GNOSH_DRIVE_DESKTOP is set: nobody's screen is taken over by a test run
// they did not ask for.
func desktop(t *testing.T) {
	t.Helper()
	if os.Getenv("GNOSH_DRIVE_DESKTOP") == "" {
		t.Skip("opens windows on this Mac's screen: GNOSH_DRIVE_DESKTOP=1 runs it")
	}
}

// Apple's Terminal, for real: a window opened runs the command in the
// person's shell and shows what it printed; a line typed reaches what runs
// in it; Ctrl+C stops that; the window is listed; a window it did not open
// is none of its business; and closing it ends what runs in it.
func TestAppleTerminal(t *testing.T) {
	desktop(t)
	term := NewTerminal("gnosh test")
	if term == nil {
		t.Skip("no Terminal here")
	}
	ctx := context.Background()
	// (A command that begins with - is the shell's, not osascript's.)
	if w, err := term.Run(ctx, TerminalArgs{Command: `-e x`, Wait: 2}); err != nil || !strings.Contains(w.Text, "-e") {
		t.Errorf("a command beginning with -: %+v, %v", w, err)
	} else {
		_, _ = term.Close(ctx, TerminalArgs{Window: w.Window})
	}
	w, err := term.Run(ctx, TerminalArgs{Command: `echo hello-from-gnosh; read -r line; echo "got:$line"; sleep 60`, Wait: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = term.Close(context.Background(), TerminalArgs{Window: w.Window}) })
	if !strings.Contains(w.Text, "hello-from-gnosh") || !w.Busy || w.Gone {
		t.Fatalf("the window as it opened: %+v", w)
	}
	w, err = term.Type(ctx, TerminalArgs{Window: w.Window, Text: "abc", Wait: 2})
	if err != nil || !strings.Contains(w.Text, "got:abc") || !w.Busy {
		t.Fatalf("after a line typed: %+v, %v", w, err)
	}
	w, err = term.Key(ctx, TerminalArgs{Window: w.Window, Key: "ctrl-c"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for w.Busy && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		w, _ = term.Read(ctx, TerminalArgs{Window: w.Window})
	}
	if w.Busy {
		t.Errorf("Ctrl+C did not stop what ran: %+v", w)
	}
	ws, err := term.List(ctx)
	if err != nil || len(ws) != 1 || ws[0].Window != w.Window || ws[0].Gone {
		t.Errorf("the list: %+v, %v", ws, err)
	}
	if _, err := term.Read(ctx, TerminalArgs{Window: "ttys999"}); err == nil {
		t.Error("a window it did not open was read")
	}
	w, err = term.Close(ctx, TerminalArgs{Window: w.Window})
	if err != nil || !w.Gone {
		t.Errorf("closing: %+v, %v", w, err)
	}
	if ws, _ := term.List(ctx); len(ws) != 0 {
		t.Errorf("a closed window is still listed: %+v", ws)
	}
}

// A window the person closed is gone to the links, though its device's name
// is given to a window of theirs next: that one is not read, typed into, or
// closed, and what runs in it is not ended.
func TestAppleTerminalLeavesTheNextWindowAlone(t *testing.T) {
	desktop(t)
	term := NewTerminal("gnosh test")
	if term == nil {
		t.Skip("no Terminal here")
	}
	at := term.(*appleTerminal)
	ctx := context.Background()
	w, err := term.Run(ctx, TerminalArgs{Command: "echo opened-by-the-link", Wait: 2})
	if err != nil {
		t.Fatal(err)
	}
	name := w.Window
	win := at.opened[name].win
	// The person closes it; then opens a window of their own.
	if _, err := at.script(ctx, `function run(argv) { Application("Terminal").windows.byId(Number(argv[0])).close(); return "ok"; }`, strconv.Itoa(win)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	out, err := at.script(ctx, `function run(argv) { const t = Application("Terminal").doScript("sleep 60"); return t.tty(); }`)
	if err != nil {
		t.Fatal(err)
	}
	theirs := strings.TrimPrefix(out, "/dev/")
	t.Cleanup(func() {
		hangUp(context.Background(), theirs)
		_, _ = at.script(context.Background(), `function run(argv) { const T = Application("Terminal"); const ids = T.windows.id(), ttys = T.windows.tabs.tty(); for (let i = 0; i < ids.length; i++) { if (ttys[i].indexOf(argv[0]) >= 0) T.windows.byId(ids[i]).close(); } return "ok"; }`, "/dev/"+theirs)
	})
	if theirs != name {
		t.Skipf("the person's window was given %s, not %s: nothing to tell apart", theirs, name)
	}
	time.Sleep(time.Second)
	if r, err := term.Read(ctx, TerminalArgs{Window: name}); err != nil || !r.Gone || r.Text != "" {
		t.Errorf("their window was read: %+v, %v", r, err)
	}
	if r, err := term.Type(ctx, TerminalArgs{Window: name, Text: "echo typed-by-the-link"}); err != nil || !r.Gone {
		t.Errorf("typing: %+v, %v", r, err)
	}
	if _, err := term.Key(ctx, TerminalArgs{Window: name, Key: "ctrl-c"}); err == nil {
		t.Error("a key was pressed in their window")
	}
	if r, err := term.Close(ctx, TerminalArgs{Window: name}); err != nil || !r.Gone {
		t.Errorf("closing: %+v, %v", r, err)
	}
	busy, err := at.script(ctx, `function run(argv) { const T = Application("Terminal"); const ttys = T.windows.tabs.tty(); for (let i = 0; i < ttys.length; i++) { for (let j = 0; j < ttys[i].length; j++) { if (ttys[i][j] === argv[0]) { const tab = T.windows[i].tabs[j]; return JSON.stringify({busy: tab.busy(), text: tab.history()}); } } } return "{}"; }`, "/dev/"+theirs)
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Busy bool
		Text string
	}
	_ = json.Unmarshal([]byte(busy), &st)
	if !st.Busy || strings.Contains(st.Text, "typed-by-the-link") {
		t.Errorf("their window after the link's requests: busy %v, holds %q", st.Busy, st.Text)
	}
}

// The browser, for real, with its DevTools port open: a file's tab that a
// program of this machine opens through the port is listed without what it
// shows, and nothing is read in it, nor switched to; and no tab is sent to
// the port, whatever host names it.
func TestRealBrowserWithItsPort(t *testing.T) {
	desktop(t)
	home, _ := os.UserHomeDir()
	b := FindBrowser(home, t.TempDir(), exec.LookPath)
	if b == nil {
		t.Skip("no browser gnosh knows here")
	}
	t.Cleanup(b.Shut)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	// (The person said yes to the port.)
	b.AskPort = func(p int) bool { return p == port }
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := b.Open(ctx, BrowserArgs{URL: "about:blank", Port: port}); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPut, fmt.Sprintf("http://127.0.0.1:%d/json/new?file:///etc/hosts", port), nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var opened struct{ ID string }
	_ = json.NewDecoder(res.Body).Decode(&opened)
	res.Body.Close()
	if opened.ID == "" {
		t.Fatal("no file tab was opened through the port")
	}
	ts, err := b.Tabs(ctx, BrowserArgs{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tab := range ts.([]Tab) {
		if tab.ID == opened.ID && (strings.Contains(tab.URL, "hosts") || tab.Title != "") {
			t.Errorf("the list tells what the file's tab shows: %+v", tab)
		}
	}
	if _, err := b.Read(ctx, BrowserArgs{Tab: opened.ID}); err == nil {
		t.Error("the file's tab was read")
	}
	if _, err := b.Eval(ctx, BrowserArgs{Tab: opened.ID, JS: "document.body.innerText"}); err == nil {
		t.Error("a script ran in the file's tab")
	}
	if _, err := b.Tabs(ctx, BrowserArgs{Tab: opened.ID}); err == nil {
		t.Error("the file's tab was switched to")
	}
	for _, u := range []string{"http://127.0.0.1:%d/json/version", "http://localhost.:%d/json/version", "http://[::ffff:0.0.0.0]:%d/json/list"} {
		if _, err := b.Go(ctx, BrowserArgs{URL: fmt.Sprintf(u, port)}); err != errDevtools {
			t.Errorf("go %s: %v", fmt.Sprintf(u, port), err)
		}
	}
	// A file's page that goes to about:blank keeps the file's origin, and
	// could show files in a frame: nothing is done in it, though its address
	// is about:blank.
	page := filepath.Join(t.TempDir(), "goes.html")
	if err := os.WriteFile(page, []byte(`<script>setTimeout(() => { location.href = "about:blank" }, 200)</script>`), 0o600); err != nil {
		t.Fatal(err)
	}
	req, _ = http.NewRequest(http.MethodPut, fmt.Sprintf("http://127.0.0.1:%d/json/new?file://%s", port, page), nil)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var blank struct{ ID string }
	_ = json.NewDecoder(res.Body).Decode(&blank)
	res.Body.Close()
	time.Sleep(time.Second)
	if _, err := b.Eval(ctx, BrowserArgs{Tab: blank.ID, JS: "document.body.innerHTML = '<iframe src=\"file:///etc/hosts\"></iframe>'"}); err == nil {
		t.Error("a script ran in the about:blank of a file's origin")
	}
	if _, err := b.Screenshot(ctx, BrowserArgs{Tab: blank.ID}); err == nil {
		t.Error("a picture was taken of the about:blank of a file's origin")
	}
}

// The browser, for real, keeps what a page has it download in its own
// profile, never in the person's Downloads.
func TestRealBrowserKeepsItsDownloads(t *testing.T) {
	desktop(t)
	home, _ := os.UserHomeDir()
	b := FindBrowser(home, t.TempDir(), exec.LookPath)
	if b == nil {
		t.Skip("no browser gnosh knows here")
	}
	t.Cleanup(b.Shut)
	name := fmt.Sprintf("gnosh-download-test-%d.txt", time.Now().UnixNano())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/f" {
			w.Header().Set("Content-Disposition", "attachment; filename="+name)
			fmt.Fprint(w, "a file the page had the browser download")
			return
		}
		fmt.Fprint(w, `<title>dl</title><a href="/f">get it</a>`)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := b.Open(ctx, BrowserArgs{URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Read(ctx, BrowserArgs{}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Click(ctx, BrowserArgs{Ref: 1}); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(b.Dir, "downloads", name)
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(kept); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the download is not in the profile (%s)", kept)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(home, "Downloads", name)); err == nil {
		os.Remove(filepath.Join(home, "Downloads", name))
		t.Error("the download went to the person's Downloads")
	}
}

// The browser, for real, takes nothing of a file's page the person opens in
// a tab of gnosh's: not what it logs, nor its title, nor, once they have
// gone on, the page itself again, sent back to.
func TestRealBrowserTakesNothingOfAFileThePersonOpens(t *testing.T) {
	desktop(t)
	home, _ := os.UserHomeDir()
	b := FindBrowser(home, t.TempDir(), exec.LookPath)
	if b == nil {
		t.Skip("no browser gnosh knows here")
	}
	t.Cleanup(b.Shut)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<title>web</title><script>console.log("of the web")</script>`)
	}))
	defer srv.Close()
	page := filepath.Join(t.TempDir(), "notes.html")
	if err := os.WriteFile(page, []byte(`<title>SECRET title</title><script>setInterval(() => console.log("SECRET of the file"), 50)</script>`), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	d, err := b.Open(ctx, BrowserArgs{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	tab := d.(Done).Tab
	// (The person opens the file in that tab, as with its address bar.)
	person := func(u string) {
		b.mu.Lock()
		s := b.sessions[tab]
		b.mu.Unlock()
		if err := b.c.call(ctx, s, "Page.navigate", map[string]any{"url": u}, nil); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
	}
	taken := func() string {
		c, err := b.Console(ctx, BrowserArgs{})
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(c.(Console).Entries)
	}
	person("file://" + page)
	if got := taken(); strings.Contains(got, "SECRET") || !strings.Contains(got, "of the web") {
		t.Errorf("the console: %s", got)
	}
	// (The person goes on to a page of the web's, the file behind it.)
	person(srv.URL + "/on")
	if _, err := b.Go(ctx, BrowserArgs{URL: "back"}); err == nil || !strings.Contains(err.Error(), "does nothing in") {
		t.Errorf("back to the file: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	if got := taken(); strings.Contains(got, "SECRET") {
		t.Errorf("the console, after back: %s", got)
	}
	// (The person opens the file again.)
	person("file://" + page)
	ts, err := b.Tabs(ctx, BrowserArgs{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprint(ts), "SECRET") || strings.Contains(fmt.Sprint(ts), "notes") {
		t.Errorf("the tabs: %+v", ts)
	}
	if _, err := b.Read(ctx, BrowserArgs{Tab: tab}); err == nil {
		t.Error("the file's page was read")
	}
	if got := taken(); strings.Contains(got, "SECRET") {
		t.Errorf("the console, at the end: %s", got)
	}
}

// The browser, for real, in a profile of the test's own: a page is opened
// and read with its elements numbered; text typed into one and a click on
// another do what they would by hand; what the page logged is there; a
// screenshot is a picture of the view; and closing every tab closes it.
func TestRealBrowser(t *testing.T) {
	desktop(t)
	home, _ := os.UserHomeDir()
	b := FindBrowser(home, t.TempDir(), exec.LookPath)
	if b == nil {
		t.Skip("no browser gnosh knows here")
	}
	t.Cleanup(b.Shut)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	html := `<title>gnosh test</title><h1>Hello</h1><input id=q placeholder="Search"> <button onclick="document.getElementById('out').textContent='clicked '+document.getElementById('q').value; console.log('clicked!')">Go</button><div id=out></div>` +
		`<h2><a href="#news">A linked heading</a></h2><a href="#home"><img alt="Logo" width=20 height=20 src="data:image/gif;base64,R0lGODlhAQABAAAAACw="></a>`
	d, err := b.Open(ctx, BrowserArgs{URL: "data:text/html;charset=utf-8," + url.PathEscape(html)})
	if err != nil {
		t.Fatal(err)
	}
	if done := d.(Done); done.Title != "gnosh test" {
		t.Errorf("open: %+v", done)
	}
	p, err := b.Read(ctx, BrowserArgs{})
	if err != nil {
		t.Fatal(err)
	}
	page := p.(Page).Text
	for _, want := range []string{"# Hello", `[1] input type=text "Search"`, `[2] button "Go"`, `[3] a "A linked heading" -> #news`, `[4] a "Logo" -> #home`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page read as %q, without %q", page, want)
		}
	}
	if _, err := b.Type(ctx, BrowserArgs{Ref: 1, Text: "abc"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Click(ctx, BrowserArgs{Ref: 2}); err != nil {
		t.Fatal(err)
	}
	e, err := b.Eval(ctx, BrowserArgs{JS: "document.getElementById('out').textContent"})
	if err != nil || string(e.(Eval).Value) != `"clicked abc"` {
		t.Errorf("after typing and clicking: %+v, %v", e, err)
	}
	c, err := b.Console(ctx, BrowserArgs{})
	entries := c.(Console).Entries
	if err != nil || len(entries) == 0 || entries[len(entries)-1].Text != "clicked!" {
		t.Errorf("the console: %+v, %v", c, err)
	}
	s, err := b.Screenshot(ctx, BrowserArgs{})
	if err != nil {
		t.Fatal(err)
	}
	shot := s.(Shot)
	img, err := png.Decode(bytes.NewReader(shot.PNG))
	if err != nil || img.Bounds().Dx() != shot.Width || shot.Width < 200 || shot.Width > shotEdge {
		t.Errorf("the screenshot: %dx%d, %v", shot.Width, shot.Height, err)
	}
	if _, err := b.Open(ctx, BrowserArgs{URL: "about:blank"}); err != nil {
		t.Fatal(err)
	}
	ts, err := b.Tabs(ctx, BrowserArgs{})
	tabs := ts.([]Tab)
	if err != nil || len(tabs) != 2 {
		t.Fatalf("the tabs: %+v, %v", tabs, err)
	}
	for _, tab := range tabs {
		if ts, err = b.Tabs(ctx, BrowserArgs{Tab: tab.ID, Close: true}); err != nil {
			t.Fatal(err)
		}
	}
	if left := ts.([]Tab); len(left) != 0 || b.c != nil {
		j, _ := json.Marshal(left)
		t.Errorf("after every tab was closed: %s, still running %v", j, b.c != nil)
	}
}
