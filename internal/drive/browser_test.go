package drive

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeBrowser stands in for a browser at the far end of the DevTools pipe:
// it keeps each command it is sent and answers it with answer, and as a
// browser does by itself, it tells of each tab's page's script context, the
// context "C-" and the tab's id, its session "S-" and the tab's id ("S1" and
// "C1" for "T1"), and answers a script that asks for location.href with the
// page the tab shows (shown, a page of the web where it names none).
type fakeBrowser struct {
	t       *testing.T
	w       io.Writer // to the Browser
	wmu     sync.Mutex
	mu      sync.Mutex
	sent    []cdpMessage
	shown   map[string]string // a tab's id to the address its page is at
	origins map[string]string // a tab's id to its page's origin, where it is not its address's
	gone    map[string]bool   // the script contexts whose pages went
	tabs    int               // the tabs opened so far
	answer  func(m cdpMessage) (result any, err string)
}

// originOf is the origin a browser tells of a page at the address u: its
// scheme and host for one of the web's or a file's, and "://" for one of no
// origin of its own (about:blank, data:).
func originOf(u string) string {
	p, err := url.Parse(u)
	switch {
	case err != nil:
		return ""
	case p.Scheme == "http" || p.Scheme == "https":
		return p.Scheme + "://" + p.Host
	case p.Scheme == "about" || p.Scheme == "data":
		return "://"
	}
	return p.Scheme + "://" + p.Host
}

// show has the tab target show the page at u, in a script context of the
// fake's own naming (ctx), as a browser tells when a page comes.
func (f *fakeBrowser) show(target, u, ctx string) {
	f.mu.Lock()
	f.shown[target] = u
	origin, ok := f.origins[target]
	f.mu.Unlock()
	if !ok {
		origin = originOf(u)
	}
	session := "S-" + target
	if target == "T1" {
		session = "S1"
	}
	f.event(session, "Runtime.executionContextCreated", map[string]any{"context": map[string]any{"uniqueId": ctx, "origin": origin, "auxData": map[string]any{"isDefault": true, "frameId": target}}})
}

// newFakeBrowser is a Browser whose pipe goes to a fakeBrowser, with one tab,
// "T1", attached as session "S1" and current.
func newFakeBrowser(t *testing.T, answer func(m cdpMessage) (any, string)) (*Browser, *fakeBrowser) {
	toR, toW := io.Pipe()
	fromR, fromW := io.Pipe()
	f := &fakeBrowser{t: t, w: fromW, shown: map[string]string{}, origins: map[string]string{}, gone: map[string]bool{}}
	targetOf := func(session string) string {
		if session == "S1" {
			return "T1"
		}
		return strings.TrimPrefix(session, "S-")
	}
	f.answer = func(m cdpMessage) (any, string) {
		var p struct {
			TargetID, Expression, UniqueContextID string
		}
		_ = json.Unmarshal(m.Params, &p)
		f.mu.Lock()
		at, ok := f.shown[targetOf(m.SessionID)]
		if p.TargetID != "" {
			at, ok = f.shown[p.TargetID]
		}
		gone := f.gone[p.UniqueContextID]
		f.mu.Unlock()
		if !ok {
			at = "https://example.test/"
		}
		switch {
		case m.Method == "Runtime.evaluate" && gone:
			return nil, "Cannot find context with specified id"
		case m.Method == "Runtime.evaluate" && p.Expression == "location.href":
			return evaluated(at), ""
		}
		res, e := answer(m)
		if res == nil && e == "" {
			switch m.Method {
			case "Target.getTargetInfo":
				res = map[string]any{"targetInfo": map[string]any{"targetId": p.TargetID, "type": "page", "url": at}}
			case "Target.attachToTarget":
				res = map[string]any{"sessionId": "S-" + p.TargetID}
				f.show(p.TargetID, at, "C-"+p.TargetID)
			case "Target.createTarget":
				f.mu.Lock()
				f.tabs++
				id := fmt.Sprintf("N%d", f.tabs)
				f.shown[id] = "about:blank"
				f.mu.Unlock()
				res = map[string]any{"targetId": id}
			}
		}
		return res, e
	}
	b := &Browser{Name: "Fake", sessions: map[string]string{"T1": "S1"}, contexts: map[string]pageContext{}, origins: map[string]map[int]string{}, scale: map[string]float64{}, cur: "T1"}
	b.c = newCDP(toW, fromR, b.onEvent)
	f.show("T1", "https://example.test/", "C1")
	go func() {
		r := bufio.NewReader(toR)
		for {
			line, err := r.ReadBytes(0)
			if err != nil {
				return
			}
			var m cdpMessage
			if json.Unmarshal(line[:len(line)-1], &m) != nil {
				continue
			}
			f.mu.Lock()
			f.sent = append(f.sent, m)
			f.mu.Unlock()
			res, e := f.answer(m)
			out := map[string]any{"id": m.ID}
			if e != "" {
				out["error"] = map[string]any{"code": -32000, "message": e}
			} else {
				if res == nil {
					res = map[string]any{}
				}
				out["result"] = res
			}
			b, _ := json.Marshal(out)
			f.wmu.Lock()
			_, _ = f.w.Write(append(b, 0))
			f.wmu.Unlock()
		}
	}()
	t.Cleanup(func() { toW.Close(); fromW.Close() })
	return b, f
}

// event sends the Browser an event, as the browser does by itself.
func (f *fakeBrowser) event(session, method string, params any) {
	p, _ := json.Marshal(params)
	b, _ := json.Marshal(cdpMessage{Method: method, SessionID: session, Params: p})
	f.wmu.Lock()
	_, _ = f.w.Write(append(b, 0))
	f.wmu.Unlock()
}

// calls are the commands of method the fake was sent, their params.
func (f *fakeBrowser) calls(method string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	for _, m := range f.sent {
		if m.Method == method {
			var p map[string]any
			_ = json.Unmarshal(m.Params, &p)
			out = append(out, p)
		}
	}
	return out
}

// evaluated answers Runtime.evaluate with value.
func evaluated(value any) any { return map[string]any{"result": map[string]any{"value": value}} }

// A loaded page: what settle asks.
func loaded(m cdpMessage) (any, string) {
	if m.Method == "Runtime.evaluate" {
		return evaluated(map[string]any{"state": "complete", "url": "https://example.test/", "title": "Example"}), ""
	}
	return nil, ""
}

func TestBrowserPressesKeys(t *testing.T) {
	b, f := newFakeBrowser(t, loaded)
	ctx := context.Background()
	for _, k := range []string{"Enter", "Shift+Tab", "Cmd+A", "a", "Space", "Esc", "ctrl+z", "+"} {
		if _, err := b.Key(ctx, BrowserArgs{Key: k}); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
	got := f.calls("Input.dispatchKeyEvent")
	if len(got) != 16 {
		t.Fatalf("%d key events for 8 keys", len(got))
	}
	want := []string{
		`keyDown Enter mods 0 text "\r"`, `rawKeyDown Tab mods 8 text ""`, `rawKeyDown A mods 4 text "" selectAll`, `keyDown a mods 0 text "a"`,
		`keyDown   mods 0 text " "`, `rawKeyDown Escape mods 0 text ""`, `rawKeyDown z mods 2 text "" undo`, `keyDown + mods 0 text "+"`,
	}
	for i, w := range want {
		d := got[2*i]
		text, _ := d["text"].(string)
		s := fmt.Sprintf("%s %s mods %v text %q", d["type"], d["key"], d["modifiers"], text)
		if cmds, ok := d["commands"].([]any); ok {
			s += fmt.Sprint(" ", cmds[0])
		}
		if s != w {
			t.Errorf("key %d went as %s, want %s", i, s, w)
		}
		if got[2*i+1]["type"] != "keyUp" {
			t.Errorf("key %d was not let go", i)
		}
	}
	for _, bad := range []string{"Hyper+A", "Banana", "Ctrl+"} {
		if _, err := b.Key(ctx, BrowserArgs{Key: bad}); err == nil {
			t.Errorf("%q was pressed", bad)
		}
	}
	// The clipboard's keys are not pressed: a paste would hand the page what
	// is on the person's clipboard, a copy or a cut write over it.
	before := len(f.calls("Input.dispatchKeyEvent"))
	for _, clip := range []string{"Ctrl+V", "Cmd+V", "Meta+v", "Ctrl+C", "Cmd+X", "Shift+Delete", "Ctrl+Shift+V"} {
		if _, err := b.Key(ctx, BrowserArgs{Key: clip}); err == nil || !strings.Contains(err.Error(), "clipboard") {
			t.Errorf("%s: %v", clip, err)
		}
	}
	if after := len(f.calls("Input.dispatchKeyEvent")); after != before {
		t.Errorf("%d key events went for the clipboard's keys", after-before)
	}
}

func TestBrowserGoesOnlyToAddresses(t *testing.T) {
	for u, ok := range map[string]bool{
		"https://example.com": true, "http://localhost:3000/x": true, "about:blank": true, "data:text/html,<p>hi": true,
		"file:///tmp/a.html": false, "FILE:///Users/x/.ssh/id_ed25519": false, "view-source:file:///etc/passwd": false,
		"view-source:https://example.com": false, "javascript:alert(1)": false, "example.com": false, "chrome://settings": false,
	} {
		if err := goodURL(u); (err == nil) != ok {
			t.Errorf("goodURL(%q) = %v", u, err)
		}
	}
	b, f := newFakeBrowser(t, loaded)
	if _, err := b.Go(context.Background(), BrowserArgs{URL: "javascript:alert(1)"}); err == nil {
		t.Error("the tab was sent to javascript:")
	}
	if n := len(f.calls("Page.navigate")); n != 0 {
		t.Errorf("%d navigations for a refused address", n)
	}
	d, err := b.Go(context.Background(), BrowserArgs{URL: "https://example.test/"})
	if err != nil || d.(Done).Title != "Example" || d.(Done).Tab != "T1" {
		t.Errorf("go: %+v, %v", d, err)
	}
}

// A screenshot is a pixel to each of the page's, shrunk to shotEdge on its
// longest side; a point of it is a point for click, as it is shown.
func TestBrowserScreenshotAndClicks(t *testing.T) {
	b, f := newFakeBrowser(t, func(m cdpMessage) (any, string) {
		switch m.Method {
		case "Runtime.evaluate":
			var p struct{ Expression string }
			_ = json.Unmarshal(m.Params, &p)
			if strings.Contains(p.Expression, "devicePixelRatio") {
				return evaluated(map[string]any{"W": 3136, "H": 1000, "X": 0, "Y": 40, "DPR": 2}), ""
			}
			return loaded(m)
		case "Page.captureScreenshot":
			return map[string]any{"data": []byte("png bytes")}, ""
		}
		return nil, ""
	})
	ctx := context.Background()
	s, err := b.Screenshot(ctx, BrowserArgs{})
	if err != nil {
		t.Fatal(err)
	}
	shot := s.(Shot)
	if shot.Width != shotEdge || shot.Height != 500 || string(shot.PNG) != "png bytes" {
		t.Errorf("the shot: %dx%d %q", shot.Width, shot.Height, shot.PNG)
	}
	clip := f.calls("Page.captureScreenshot")[0]["clip"].(map[string]any)
	if math.Abs(clip["scale"].(float64)-0.25) > 1e-9 || clip["y"].(float64) != 40 {
		t.Errorf("the clip: %v", clip)
	}
	if _, err := b.Click(ctx, BrowserArgs{X: 100, Y: 50}); err != nil {
		t.Fatal(err)
	}
	press := f.calls("Input.dispatchMouseEvent")[1]
	if press["type"] != "mousePressed" || press["x"].(float64) != 200 || press["y"].(float64) != 100 {
		t.Errorf("the click went to %v", press)
	}
}

// What the pages log is kept, each line with its tab, and taken once; what
// a page logs past the limit loses the oldest, and says how many.
func TestBrowserConsole(t *testing.T) {
	b, f := newFakeBrowser(t, loaded)
	f.event("S1", "Runtime.consoleAPICalled", map[string]any{"type": "log", "args": []any{map[string]any{"type": "string", "value": "hello"}, map[string]any{"type": "number", "value": 42}},
		"stackTrace": map[string]any{"callFrames": []any{map[string]any{"url": "https://example.test/app.js", "lineNumber": 9}}}})
	f.event("S1", "Runtime.exceptionThrown", map[string]any{"exceptionDetails": map[string]any{"text": "Uncaught", "exception": map[string]any{"description": "TypeError: x is undefined"}, "url": "https://example.test/app.js", "lineNumber": 3}})
	f.event("S1", "Log.entryAdded", map[string]any{"entry": map[string]any{"level": "error", "text": "Failed to load resource: 404", "url": "https://example.test/missing.png"}})
	f.event("S1", "Page.frameNavigated", map[string]any{})
	time.Sleep(200 * time.Millisecond)
	c, err := b.Console(context.Background(), BrowserArgs{})
	if err != nil {
		t.Fatal(err)
	}
	got := c.(Console)
	want := []ConsoleEntry{
		{Tab: "T1", Level: "log", Text: "hello 42", Where: "https://example.test/app.js:10"},
		{Tab: "T1", Level: "exception", Text: "TypeError: x is undefined", Where: "https://example.test/app.js:4"},
		{Tab: "T1", Level: "error", Text: "Failed to load resource: 404", Where: "https://example.test/missing.png"},
	}
	if fmt.Sprint(got.Entries) != fmt.Sprint(want) || got.Dropped != 0 {
		t.Errorf("the console: %+v", got)
	}
	if c, _ := b.Console(context.Background(), BrowserArgs{}); len(c.(Console).Entries) != 0 {
		t.Error("what was taken came again")
	}
	for i := range eventsKept + 30 {
		f.event("S1", "Log.entryAdded", map[string]any{"entry": map[string]any{"level": "info", "text": fmt.Sprint(i)}})
	}
	time.Sleep(500 * time.Millisecond)
	c, _ = b.Console(context.Background(), BrowserArgs{})
	if got := c.(Console); len(got.Entries) != consoleKept || got.Dropped != eventsKept+30-consoleKept {
		t.Errorf("%d entries, %d dropped", len(got.Entries), got.Dropped)
	}
}

// Nothing is done in a tab that shows what the browser is not sent to: a
// file, the browser's own pages, its DevTools port's pages (a page there can
// open any address, files' among them); and the list of tabs does not tell
// what such a tab shows. A tab is not sent to the DevTools port either.
func TestBrowserDoesNothingInTabsItIsNotSentTo(t *testing.T) {
	shown := map[string]string{"T2": "chrome://settings", "T3": "http://127.0.0.1:9222/json/version", "T4": "http://localhost.:9222/", "T6": "http://[::ffff:0:0]:9222/json/list", "T5": "http://localhost:3000/"}
	b, f := newFakeBrowser(t, func(m cdpMessage) (any, string) {
		if m.Method == "Target.getTargets" {
			var infos []any
			for _, id := range []string{"T1", "T5"} {
				infos = append(infos, map[string]any{"targetId": id, "type": "page", "url": map[string]string{"T1": "file:///Users/x/.ssh/id_ed25519", "T5": shown["T5"]}[id], "title": "id_ed25519"})
			}
			return map[string]any{"targetInfos": infos}, ""
		}
		return loaded(m)
	})
	f.mu.Lock()
	for k, v := range shown {
		f.shown[k] = v
	}
	f.mu.Unlock()
	// (T1, attached, comes to show a file.)
	f.show("T1", "file:///Users/x/.ssh/id_ed25519", "C1b")
	b.port = 9222
	ctx := context.Background()
	modelRan := func() int {
		n := 0
		for _, c := range f.calls("Runtime.evaluate") {
			if c["expression"] != "location.href" {
				n++
			}
		}
		return n
	}
	for _, tab := range []string{"T1", "T2", "T3", "T4", "T6"} {
		if _, err := b.Read(ctx, BrowserArgs{Tab: tab}); err == nil || !strings.Contains(err.Error(), "gnosh does nothing in") {
			t.Errorf("read of %s: %v", tab, err)
		}
		if _, err := b.Eval(ctx, BrowserArgs{Tab: tab, JS: "document.body.innerText"}); err == nil {
			t.Errorf("eval in %s was let through", tab)
		}
		if _, err := b.Tabs(ctx, BrowserArgs{Tab: tab}); err == nil {
			t.Errorf("switching to %s was let through", tab)
		}
	}
	if n := modelRan(); n != 0 {
		t.Errorf("%d scripts ran in tabs that show what gnosh does nothing in", n)
	}
	if _, err := b.Read(ctx, BrowserArgs{Tab: "T5"}); err != nil {
		t.Errorf("read of a page on localhost:3000: %v", err)
	}
	ts, err := b.Tabs(ctx, BrowserArgs{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tab := range ts.([]Tab) {
		if tab.ID == "T1" && (strings.Contains(tab.URL, "ssh") || tab.Title != "") {
			t.Errorf("the list tells what a file tab shows: %+v", tab)
		}
	}
	for _, u := range []string{"http://127.0.0.1:9222/json/version", "http://localhost:9222", "http://[::1]:9222/", "http://127.0.0.2:9222/", "http://localhost.:9222/", "http://[::ffff:0.0.0.0]:9222/", "https://example.test:9222/"} {
		if _, err := b.Go(ctx, BrowserArgs{Tab: "T5", URL: u}); err == nil || err != errDevtools {
			t.Errorf("go %s: %v", u, err)
		}
	}
	if b.onPort("http://localhost:3000/") || b.onPort("http://localhost/") {
		t.Error("an address not on the DevTools port is taken for one")
	}
	if _, err := (&Browser{Name: "Fake", Path: "/nonexistent/browser", Dir: t.TempDir()}).start(ctx, 80, nil); err == nil || !strings.Contains(err.Error(), "1024") {
		t.Errorf("a DevTools port an address leaves out: %v", err)
	}
	// Such a tab is not sent on, which would keep its page up meanwhile: the
	// address opens in a new tab; and it is not loaded again, nor sent back
	// or forward, which would show it.
	if d, err := b.Go(ctx, BrowserArgs{Tab: "T1", URL: "https://example.test/"}); err != nil || d.(Done).Tab == "T1" || !strings.Contains(d.(Done).Said, "new tab") {
		t.Errorf("sending a file tab elsewhere: %+v, %v", d, err)
	}
	for _, how := range []string{"reload", "back", "forward"} {
		if _, err := b.Go(ctx, BrowserArgs{Tab: "T1", URL: how}); err == nil || !strings.Contains(err.Error(), "gnosh does nothing in") {
			t.Errorf("%s in a file tab: %v", how, err)
		}
	}
}

// A script runs in the page that was checked, and in no other: each one goes
// with that page's script context, so that when the page goes, as the script
// is sent or while it waits, it fails rather than run in the page that came;
// and the page that came is checked before anything runs in it.
func TestBrowserRunsScriptsInTheCheckedPageAlone(t *testing.T) {
	b, f := newFakeBrowser(t, func(m cdpMessage) (any, string) {
		if m.Method == "Runtime.evaluate" {
			return evaluated("the page's own words"), ""
		}
		return nil, ""
	})
	b.port = 9222
	ctx := context.Background()
	if e, err := b.Eval(ctx, BrowserArgs{JS: "document.title"}); err != nil || string(e.(Eval).Value) != `"the page's own words"` {
		t.Fatalf("eval: %+v, %v", e, err)
	}
	for _, c := range f.calls("Runtime.evaluate") {
		if c["uniqueContextId"] != "C1" {
			t.Errorf("a script went without the checked page's context: %v", c)
		}
	}
	// The page goes, to one of the DevTools port, and the browser has not told
	// of the new page's context yet: nothing runs.
	f.mu.Lock()
	f.gone["C1"] = true
	f.shown["T1"] = "http://localhost.:9222/json/version"
	f.mu.Unlock()
	before := len(f.calls("Runtime.evaluate"))
	go func() {
		time.Sleep(300 * time.Millisecond)
		f.show("T1", "http://localhost.:9222/json/version", "C2")
	}()
	if _, err := b.Eval(ctx, BrowserArgs{JS: "fetch('/json/new?file:///etc/passwd', {method: 'PUT'})"}); err == nil || !strings.Contains(err.Error(), "gnosh does nothing in") {
		t.Errorf("eval after the page went to the DevTools port: %v", err)
	}
	for _, c := range f.calls("Runtime.evaluate")[before:] {
		if c["expression"] != "location.href" {
			t.Errorf("the model's script was sent: %v", c)
		}
	}
	if err := b.evaluate(ctx, view{target: "T1", session: "S1", ctx: "C1"}, "1", nil); err != errPageWent {
		t.Errorf("a script for a page that went: %v", err)
	}
}

// A tab that closed is forgotten: the next request asks for one.
func TestBrowserForgetsClosedTabs(t *testing.T) {
	b, f := newFakeBrowser(t, loaded)
	f.event("", "Target.detachedFromTarget", map[string]any{"sessionId": "S1", "targetId": "T1"})
	time.Sleep(200 * time.Millisecond)
	if _, err := b.Read(context.Background(), BrowserArgs{}); err == nil || !strings.Contains(err.Error(), "no tab") {
		t.Errorf("a request with its tab gone: %v", err)
	}
}

// The browser's switches: those for working on a page go on; gnosh's own,
// and any that runs a program, writes files where it is told or outside its
// profile (an incognito window's downloads), hides the browser, sends its
// requests elsewhere, or opens it to every page's reach, do not.
func TestBrowserSwitches(t *testing.T) {
	for _, f := range []string{"--auto-open-devtools-for-tabs", "--window-size=1200,800", "--lang=de", "--user-agent=gnosh test", "--disable-gpu"} {
		if err := goodFlag(f); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	for _, f := range []string{"--user-data-dir=/tmp/x", "--remote-debugging-port=9", "--remote-debugging-pipe", "disable-gpu",
		"--renderer-cmd-prefix=/bin/sh -c id", "--gpu-launcher=/bin/sh", "--utility-cmd-prefix=x", "--browser-subprocess-path=/tmp/x",
		"--headless", "--headless=new", "--disable-web-security", "--log-file=/tmp/x", "--load-extension=/tmp/x", "--no-sandbox",
		"--blink-settings=allowFileAccessFromFileURLs=true", "--enable-features=x", "--disable-features=x", "--allow-file-access-from-files",
		"--host-resolver-rules=MAP localhost:1234 127.0.0.1:9222", "--proxy-server=http://127.0.0.1:9222", "--proxy-bypass-list=*", "--incognito"} {
		if err := goodFlag(f); err == nil {
			t.Errorf("the switch %s was taken", f)
		}
	}
	b := &Browser{Name: "Fake", Path: "/nonexistent/browser", Dir: t.TempDir()}
	if _, err := b.start(context.Background(), 0, []string{"--renderer-cmd-prefix=/bin/sh"}); err == nil || !strings.Contains(err.Error(), "not among") {
		t.Errorf("start with a switch that runs a program: %v", err)
	}
}

// A page that logs much, and long, is kept to a few short lines: what it
// logs is cut as it comes, and the oldest let go.
func TestBrowserConsoleIsBounded(t *testing.T) {
	b, f := newFakeBrowser(t, loaded)
	long := strings.Repeat("é", 1<<20)
	f.event("S1", "Log.entryAdded", map[string]any{"entry": map[string]any{"level": "info", "text": long, "url": long}})
	kept := -1
	for deadline := time.Now().Add(20 * time.Second); kept < 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		b.qmu.Lock()
		for _, ev := range b.queue {
			if ev.entry.Text != "" {
				kept = len(ev.entry.Text) + len(ev.entry.Where)
			}
		}
		b.qmu.Unlock()
	}
	if kept > 2*entryMost+10 {
		t.Errorf("%d bytes of one line are kept", kept)
	}
	c, _ := b.Console(context.Background(), BrowserArgs{})
	if e := c.(Console).Entries[0]; !strings.HasSuffix(e.Text, "…") || len(e.Text) > entryMost+5 {
		t.Errorf("a long line came back as %d bytes", len(e.Text))
	}
}

// A message of the browser's longer than maxMessage is let go, and the
// next is read.
func TestBrowserMessagesHaveALimit(t *testing.T) {
	r := bytes.NewReader(append(append(bytes.Repeat([]byte("x"), maxMessage+10), 0), []byte(`{"id":7,"result":{}}`+"\x00")...))
	c := &cdp{r: bufio.NewReaderSize(r, 1<<20)}
	if _, err := c.message(); err != errTooLong {
		t.Errorf("the long message: %v", err)
	}
	if m, err := c.message(); err != nil || string(m) != `{"id":7,"result":{}}` {
		t.Errorf("the next one: %q, %v", m, err)
	}
}

// A page whose address is one gnosh acts in, but whose origin is a file's
// (an about:blank a file's page went to, which may show that file in a
// frame), is refused, as is a page of the browser's own origin; and the
// DevTools port opens only on the person's yes.
func TestBrowserLooksAtThePagesOrigin(t *testing.T) {
	b, f := newFakeBrowser(t, loaded)
	f.mu.Lock()
	f.origins["T7"] = "file://"
	f.origins["T8"] = "chrome://settings"
	f.shown["T7"], f.shown["T8"] = "about:blank", "about:blank"
	f.mu.Unlock()
	ctx := context.Background()
	for _, tab := range []string{"T7", "T8"} {
		if _, err := b.Screenshot(ctx, BrowserArgs{Tab: tab}); err == nil || !strings.Contains(err.Error(), "gnosh does nothing in") {
			t.Errorf("a picture of %s: %v", tab, err)
		}
		if _, ok := b.sessions[tab]; ok {
			t.Errorf("%s, refused, is still attached to", tab)
		}
	}
	if !b.allowedOrigin("://") || !b.allowedOrigin("https://example.test") || b.allowedOrigin("file://") || b.allowedOrigin("chrome://settings") {
		t.Error("allowedOrigin")
	}
	b.port = 9222
	if b.allowedOrigin("http://localhost.:9222") || !b.onPort("http://127.0.0.1:09222/") {
		t.Error("the DevTools port's origin, or its number written otherwise")
	}
	asked := 0
	nb := &Browser{Name: "Fake", Path: "/nonexistent/browser", Dir: t.TempDir()}
	for _, yes := range []bool{false, true} {
		nb.AskPort = func(port int) bool { asked++; return yes }
		_, err := nb.start(ctx, 9333, nil)
		if !yes && (err == nil || !strings.Contains(err.Error(), "did not let")) || yes && (err == nil || strings.Contains(err.Error(), "did not let")) {
			t.Errorf("the person said %v: %v", yes, err)
		}
	}
	nb.AskPort = nil
	if _, err := nb.start(ctx, 9333, nil); err == nil || !strings.Contains(err.Error(), "did not let") || asked != 2 {
		t.Errorf("with nobody to ask: %v (asked %d times)", err, asked)
	}
}

// What a page logs is taken only of a page gnosh acts in: of a page of the
// web's and its frames, but not of a script context never told of, nor
// anything of a file's page the person opened in the tab (its own lines, its
// frames', the browser's of it), nor of a tab let go of with lines still to
// take; and a tab is not sent back or forward to a page gnosh does nothing in.
func TestBrowserTakesNothingOfPagesItDoesNothingIn(t *testing.T) {
	b, f := newFakeBrowser(t, func(m cdpMessage) (any, string) {
		if m.Method == "Page.getNavigationHistory" {
			return map[string]any{"currentIndex": 1, "entries": []any{
				map[string]any{"id": 1, "url": "file:///Users/x/notes.html"},
				map[string]any{"id": 2, "url": "https://example.test/"},
				map[string]any{"id": 3, "url": "https://example.test/next"},
			}}, ""
		}
		return loaded(m)
	})
	ctx := context.Background()
	came := func(session string, id int, unique, origin, frame string) {
		f.event(session, "Runtime.executionContextCreated", map[string]any{"context": map[string]any{"id": id, "uniqueId": unique, "origin": origin, "auxData": map[string]any{"isDefault": true, "frameId": frame}}})
	}
	logged := func(session string, id int, text, where string) {
		f.event(session, "Runtime.consoleAPICalled", map[string]any{"type": "log", "executionContextId": id,
			"args":       []any{map[string]any{"type": "string", "value": text}},
			"stackTrace": map[string]any{"callFrames": []any{map[string]any{"url": where, "lineNumber": 0}}}})
	}
	taken := func() string {
		time.Sleep(200 * time.Millisecond)
		c, err := b.Console(ctx, BrowserArgs{})
		if err != nil {
			t.Fatal(err)
		}
		var texts []string
		for _, e := range c.(Console).Entries {
			texts = append(texts, e.Text)
		}
		return strings.Join(texts, ",")
	}
	came("S1", 7, "C1w", "https://example.test", "T1")
	came("S1", 8, "C1d", "null", "F1")
	logged("S1", 7, "web", "https://example.test/app.js")
	logged("S1", 8, "frame", "data:text/html,x")
	logged("S1", 99, "SECRET of no context told of", "https://example.test/app.js")
	if got := taken(); got != "web,frame" {
		t.Errorf("of a page of the web's: %q", got)
	}
	// (The person opens a file in the tab.)
	f.event("S1", "Runtime.executionContextsCleared", map[string]any{})
	came("S1", 9, "C1f", "file://", "T1")
	came("S1", 10, "C1fd", "null", "F2")
	logged("S1", 9, "SECRET of the file", "file:///Users/x/notes.html")
	logged("S1", 10, "SECRET of its frame", "data:text/html,y")
	f.event("S1", "Log.entryAdded", map[string]any{"entry": map[string]any{"level": "error", "text": "SECRET the file asked for", "url": "https://example.test/x.png"}})
	if got := taken(); got != "" {
		t.Errorf("of a file's page the person opened: %q", got)
	}
	// (A tab of the web's, attached, logs; it is let go of before the line
	// is taken.)
	f.mu.Lock()
	f.shown["T5"] = "https://example.test/five"
	f.mu.Unlock()
	if _, err := b.Read(ctx, BrowserArgs{Tab: "T5"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	logged("S-T5", 0, "SECRET of a tab let go of", "https://example.test/five")
	time.Sleep(100 * time.Millisecond)
	b.mu.Lock()
	b.letGo(ctx, "T5")
	b.mu.Unlock()
	if got := taken(); got != "" {
		t.Errorf("of a tab let go of: %q", got)
	}
	// (T1 shows a page of the web's again, the file behind it.)
	f.show("T1", "https://example.test/", "C1x")
	if _, err := b.Go(ctx, BrowserArgs{Tab: "T1", URL: "back"}); err == nil || !strings.Contains(err.Error(), "gnosh does nothing in") {
		t.Errorf("back to the file: %v", err)
	}
	if n := len(f.calls("Page.navigateToHistoryEntry")); n != 0 {
		t.Errorf("the tab was sent back to the file (%d)", n)
	}
	if _, err := b.Go(ctx, BrowserArgs{Tab: "T1", URL: "forward"}); err != nil {
		t.Fatal(err)
	}
	if c := f.calls("Page.navigateToHistoryEntry"); len(c) != 1 || c[0]["entryId"].(float64) != 3 {
		t.Errorf("forward went to %v", c)
	}
}

// The list of tabs tells a tab's title from its page, the one checked, not
// from the list the browser keeps, which may hold the page before it.
func TestBrowserTellsTitlesFromThePage(t *testing.T) {
	b, f := newFakeBrowser(t, func(m cdpMessage) (any, string) {
		var p struct{ Expression string }
		_ = json.Unmarshal(m.Params, &p)
		switch {
		case m.Method == "Target.getTargets":
			return map[string]any{"targetInfos": []any{map[string]any{"targetId": "T1", "type": "page", "url": "https://example.test/", "title": "notes.html, the file before it"}}}, ""
		case m.Method == "Runtime.evaluate" && p.Expression == "document.title":
			return evaluated("Example"), ""
		}
		return loaded(m)
	})
	_ = f
	ts, err := b.Tabs(context.Background(), BrowserArgs{})
	if err != nil {
		t.Fatal(err)
	}
	if got := ts.([]Tab); len(got) != 1 || got[0].Title != "Example" {
		t.Errorf("the tabs: %+v", got)
	}
}

// No tab is sent to a DevTools port of this computer's, another browser's
// than gnosh's, nor is anything done in a page of one: a page there could
// have that browser open any address, files' among them. A server of the
// person's own that is no such port is gone to and read.
func TestBrowserLeavesOtherBrowsersPortsAlone(t *testing.T) {
	port := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/json/version" {
			fmt.Fprint(w, `{"Browser": "Chrome/141", "Protocol-Version": "1.3", "webSocketDebuggerUrl": "ws://127.0.0.1/devtools/browser/x"}`)
			return
		}
		fmt.Fprint(w, `[]`)
	}))
	defer port.Close()
	own := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer own.Close()
	b, f := newFakeBrowser(t, loaded)
	ctx := context.Background()
	for _, u := range []string{port.URL + "/json/list", strings.Replace(port.URL, "127.0.0.1", "localhost", 1) + "/"} {
		if _, err := b.Go(ctx, BrowserArgs{URL: u}); err != errDevtools {
			t.Errorf("go %s: %v", u, err)
		}
		if _, err := b.Open(ctx, BrowserArgs{URL: u}); err != errDevtools {
			t.Errorf("open %s: %v", u, err)
		}
	}
	f.mu.Lock()
	f.shown["T7"] = port.URL + "/json/list"
	f.mu.Unlock()
	if _, err := b.Read(ctx, BrowserArgs{Tab: "T7"}); err == nil || !strings.Contains(err.Error(), "gnosh does nothing in") {
		t.Errorf("read of a page of another browser's port: %v", err)
	}
	if _, err := b.Go(ctx, BrowserArgs{URL: own.URL + "/"}); err != nil {
		t.Errorf("go to a server of the person's own: %v", err)
	}
}

// An expression whose promise never settles is let go of, and said so: not
// taken for a page that went, which only the browser's own words for that
// are.
func TestBrowserLetsANeverSettlingPromiseGo(t *testing.T) {
	was := evalWait
	evalWait = 300 * time.Millisecond
	t.Cleanup(func() { evalWait = was })
	hold := make(chan struct{})
	b, _ := newFakeBrowser(t, func(m cdpMessage) (any, string) {
		if m.Method == "Runtime.evaluate" {
			<-hold
		}
		return loaded(m)
	})
	t.Cleanup(func() { close(hold) })
	_, err := b.Eval(context.Background(), BrowserArgs{JS: "new Promise(() => {})"})
	if err == nil || errors.Is(err, errPageWent) || !strings.Contains(err.Error(), "never settles") {
		t.Errorf("a promise that never settles: %v", err)
	}
	if wentOr(errors.New("context deadline exceeded")) == errPageWent || wentOr(errors.New("Cannot find context with specified id")) != errPageWent {
		t.Error("an error is taken for a page that went, or one of a page that went is not")
	}
}
