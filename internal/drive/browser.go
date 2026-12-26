package drive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Browser is the browser a far machine drives on the person's machine: Brave
// where there is one, or Chrome, Chromium or Edge, started by gnosh ssh in a
// profile of the far machine's own (Dir), so that the person's own browser,
// its logins and its tabs, are out of reach; they sign it in to what they
// like. gnosh speaks to it on its pipe (cdp.go): nothing else on the machine
// can reach it, unless the far side asks for its DevTools port to be opened
// too (BrowserArgs.Port), for the person's own tools.
type Browser struct {
	// Name and Path are the browser's name ("Brave Browser") and program.
	Name, Path string
	// Dir is the profile it runs in.
	Dir string
	// AskPort asks the person whether the browser may start with its
	// DevTools port open on port, and says what they answered; nil, and it
	// never does. While the port is open any program of the machine can drive
	// the browser, and through it read the person's files.
	AskPort func(port int) bool

	mu       sync.Mutex
	cmd      *exec.Cmd
	exited   chan struct{} // closed once the program has ended
	c        *cdp
	port     int
	flags    []string
	sessions map[string]string         // a tab's target to the session attached to it
	contexts map[string]pageContext    // a tab's session to its page's script context, as last told
	origins  map[string]map[int]string // a tab's session to the origins of all its scripts' contexts, by number
	probed   map[string]bool           // the origins of this machine's own asked whether they are DevTools ports, and their answers
	cur      string                    // the tab requests go to
	fresh    string                    // the tab the browser opened by itself, not used yet
	scale    map[string]float64
	console  []ConsoleEntry
	dropped  int

	// What the browser told of itself and not taken in yet (onEvent): the
	// reading goroutine leaves it here, never waiting on mu, which a
	// request holds while it waits for its answer from that goroutine.
	qmu   sync.Mutex
	queue []browserEvent
	lost  int
}

// browsers are the programs a Browser may be, the first found taken.
var browsers = map[string][]struct{ name, path string }{
	"darwin": {
		{"Brave Browser", "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser"},
		{"Brave Browser", "~/Applications/Brave Browser.app/Contents/MacOS/Brave Browser"},
		{"Google Chrome", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		{"Chromium", "/Applications/Chromium.app/Contents/MacOS/Chromium"},
		{"Microsoft Edge", "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"},
	},
	"linux": {
		{"Brave", "brave-browser"}, {"Brave", "brave"}, {"Google Chrome", "google-chrome"},
		{"Google Chrome", "google-chrome-stable"}, {"Chromium", "chromium"}, {"Chromium", "chromium-browser"},
		{"Microsoft Edge", "microsoft-edge"},
	},
}

// FindBrowser is the Browser of this machine that runs in the profile dir,
// or nil where gnosh knows none here. look finds a program on the PATH.
func FindBrowser(home, dir string, look func(string) (string, error)) *Browser {
	for _, b := range browsers[runtime.GOOS] {
		p := b.path
		switch {
		case strings.HasPrefix(p, "~/"):
			p = filepath.Join(home, p[2:])
			fallthrough
		case filepath.IsAbs(p):
			if info, err := os.Stat(p); err != nil || info.IsDir() {
				continue
			}
		default:
			var err error
			if p, err = look(p); err != nil {
				continue
			}
		}
		return &Browser{Name: b.name, Path: p, Dir: dir}
	}
	return nil
}

// browserWait bounds the browser's start, and loadWait how long a request
// that goes to a page waits for it to load.
const (
	browserWait = 30 * time.Second
	loadWait    = 20 * time.Second
)

// start starts the browser, when it is not running, with its DevTools port
// open on port where port is not 0, and flags more. A browser that runs
// already, with another port or other flags, is not started again: the
// answer says so.
func (b *Browser) start(ctx context.Context, port int, flags []string) (said string, err error) {
	if b.c != nil {
		select {
		case <-b.c.done:
			b.stop()
		default:
			if port != 0 && port != b.port || len(flags) > 0 && !slices.Equal(flags, b.flags) {
				return "The browser was running already, and goes on as it was started: close it with browser.tabs (close every tab) to start it again otherwise.", nil
			}
			return "", nil
		}
	}
	for _, f := range flags {
		if err := goodFlag(f); err != nil {
			return "", err
		}
	}
	if port != 0 && (port < 1024 || port > 65535) {
		// (Not a port an address leaves out, 80 or 443, which would make
		// every page of the web one of the port's: onPort.)
		return "", fmt.Errorf("%d is not a port the browser's DevTools port is opened on: one from 1024 to 65535", port)
	}
	if port != 0 && (b.AskPort == nil || !b.AskPort(port)) {
		// (While it is open, any program of the machine can drive the
		// browser, its files' pages among what it can have it open: that is
		// the person's to let, each time.)
		return "", errors.New("the person did not let the browser's DevTools port open: open it without one")
	}
	if err := os.MkdirAll(b.Dir, 0o700); err != nil {
		return "", err
	}
	// (Descriptor 3 is what the browser reads, 4 what it writes.)
	toR, toW, err := os.Pipe()
	if err != nil {
		return "", err
	}
	fromR, fromW, err := os.Pipe()
	if err != nil {
		toR.Close()
		toW.Close()
		return "", err
	}
	args := []string{"--user-data-dir=" + b.Dir, "--remote-debugging-pipe", "--no-first-run", "--no-default-browser-check"}
	if port != 0 {
		args = append(args, "--remote-debugging-port="+strconv.Itoa(port))
	}
	// (Its first tab blank: a start page of its own, loading still, would
	// take the place of the page it is sent to.)
	args = append(append(args, flags...), "about:blank")
	cmd := exec.Command(b.Path, args...)
	cmd.ExtraFiles = []*os.File{toR, fromW}
	// (A group of its own: what the person's terminal sends the ssh in front
	// is not for it.)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		toR.Close()
		toW.Close()
		fromR.Close()
		fromW.Close()
		return "", err
	}
	toR.Close()
	fromW.Close()
	b.cmd, b.port, b.flags = cmd, port, slices.Clone(flags)
	b.sessions, b.contexts, b.origins, b.scale = map[string]string{}, map[string]pageContext{}, map[string]map[int]string{}, map[string]float64{}
	b.probed = map[string]bool{}
	b.c = newCDP(toW, fromR, b.onEvent)
	exited := make(chan struct{})
	b.exited = exited
	go func() {
		_ = cmd.Wait()
		fromR.Close()
		close(exited)
	}()

	// It is up when it answers; its first tab is the one it opened itself.
	ctx, cancel := context.WithTimeout(ctx, browserWait)
	defer cancel()
	for {
		var r struct {
			TargetInfos []targetInfo `json:"targetInfos"`
		}
		if err := b.c.call(ctx, "", "Target.getTargets", nil, &r); err != nil {
			b.stop()
			if errors.Is(err, context.DeadlineExceeded) {
				return "", fmt.Errorf("%s did not answer in %s. A copy of it already running in the far machine's profile (%s) keeps another from starting there: close that one", b.Name, browserWait, b.Dir)
			}
			return "", fmt.Errorf("%s did not start: %v. A copy of it already running in the far machine's profile (%s) keeps another from starting there: close that one", b.Name, err, b.Dir)
		}
		for _, t := range r.TargetInfos {
			if t.Type == "page" {
				// (What it downloads goes in its own profile, never in the
				// person's Downloads: a file put there is one they may open.)
				if err := b.c.call(ctx, "", "Browser.setDownloadBehavior", map[string]any{"behavior": "allow", "downloadPath": filepath.Join(b.Dir, "downloads")}, nil); err != nil {
					b.stop()
					return "", fmt.Errorf("%s would not keep its downloads apart: %v", b.Name, err)
				}
				b.fresh = t.TargetID
				if err := b.attach(ctx, t.TargetID); err != nil {
					return "", err
				}
				b.cur = t.TargetID
				return "", nil
			}
		}
		select {
		case <-ctx.Done():
			b.stop()
			return "", fmt.Errorf("%s opened no window in %s", b.Name, browserWait)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// browserFlags are the browser's own switches browser.open passes on: those
// that change how it shows and fetches pages, for working on a page. None
// runs a program (as --renderer-cmd-prefix, --gpu-launcher and their kin
// do), writes files where it is told (--log-file), hides the browser
// (--headless), lets a page read the machine's files (--blink-settings,
// --disable-web-security, and features turned on by name), or changes its
// profile or how gnosh speaks to it.
var browserFlags = []string{
	"--auto-open-devtools-for-tabs", "--window-size", "--window-position", "--start-maximized", "--start-fullscreen",
	"--disable-extensions", "--lang", "--user-agent",
	"--no-proxy-server", "--ignore-certificate-errors", "--allow-insecure-localhost",
	"--unsafely-treat-insecure-origin-as-secure", "--disable-gpu", "--force-dark-mode",
	"--disable-popup-blocking", "--mute-audio", "--autoplay-policy",
	"--force-device-scale-factor", "--hide-scrollbars", "--disable-cache", "--disk-cache-size",
	"--force-color-profile",
}

// goodFlag refuses a switch that is not one of browserFlags.
func goodFlag(f string) error {
	name, _, _ := strings.Cut(f, "=")
	if !strings.HasPrefix(f, "--") {
		return fmt.Errorf("%q is not a switch of the browser's: each begins with --", f)
	}
	if !slices.Contains(browserFlags, name) {
		return fmt.Errorf("%s is not among the browser's switches gnosh passes on (%s)", name, strings.Join(browserFlags, " "))
	}
	return nil
}

// stop forgets a browser that went away, and ends one that runs, waiting a
// while for it to be gone: until then it holds its profile.
func (b *Browser) stop() {
	if b.c != nil {
		b.c.close()
	}
	if b.cmd != nil && b.cmd.Process != nil {
		// (Not once it has ended: its group's id may be another's by then.)
		select {
		case <-b.exited:
		default:
			_ = syscall.Kill(-b.cmd.Process.Pid, syscall.SIGTERM)
			select {
			case <-b.exited:
			case <-time.After(5 * time.Second):
				_ = syscall.Kill(-b.cmd.Process.Pid, syscall.SIGKILL)
			}
		}
	}
	b.c, b.cmd, b.exited, b.sessions, b.contexts, b.origins, b.cur, b.fresh = nil, nil, nil, nil, nil, nil, "", ""
}

// Shut closes the browser, as the person's ssh ends: the profile is free for
// the next one.
func (b *Browser) Shut() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = b.c.call(ctx, "", "Browser.close", nil, nil)
	select {
	case <-b.c.done:
	case <-ctx.Done():
	}
	b.stop()
}

// targetInfo is a target as the browser lists it.
type targetInfo struct {
	TargetID string `json:"targetId"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	URL      string `json:"url"`
}

// attach attaches to the tab target, and has it tell what its page logs.
func (b *Browser) attach(ctx context.Context, target string) error {
	if _, ok := b.sessions[target]; ok {
		return nil
	}
	var r struct {
		SessionID string `json:"sessionId"`
	}
	if err := b.c.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": target, "flatten": true}, &r); err != nil {
		return err
	}
	b.sessions[target] = r.SessionID
	for _, m := range []string{"Page.enable", "Runtime.enable", "Log.enable"} {
		if err := b.c.call(ctx, r.SessionID, m, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// view is a tab as gnosh acts in it: the session it speaks to the tab on,
// and, once what the tab shows was checked (check), the script context of
// that very page, in which alone gnosh's scripts run: Runtime's uniqueId,
// which goes with its page, so that a script sent as the page goes, or
// waiting while it goes, fails, and never runs in the page that came after
// it. (A tab's address as the browser lists it may be the one it is on its
// way to, and a script waits for a page underway: a fourth review read a
// file so, through a page of the DevTools port.)
type view struct {
	target, session string
	ctx             string
}

// pageContext is a page's script context as the browser told of it: its
// uniqueId, and the origin of the page it belongs to.
type pageContext struct {
	unique, origin string
}

// tab is the tab named, or the current one for "", checked (check). One
// that shows what gnosh does nothing in is let go (letGo).
func (b *Browser) tab(ctx context.Context, name string) (view, error) {
	b.takeEvents()
	if b.c == nil {
		return view{}, errors.New("the browser is not open: open it first (action open)")
	}
	if name == "" {
		name = b.cur
	}
	if name == "" {
		return view{}, errors.New("no tab is open: open one (action open)")
	}
	var r struct {
		TargetInfo targetInfo `json:"targetInfo"`
	}
	if err := b.c.call(ctx, "", "Target.getTargetInfo", map[string]any{"targetId": name}, &r); err != nil {
		return view{}, fmt.Errorf("no such tab (%v): list them with action tabs", err)
	}
	if t := r.TargetInfo; t.Type != "page" {
		return view{}, fmt.Errorf("%s is no tab: list them with action tabs", name)
	} else if !b.allowed(t.URL) {
		// (Not attached to, or let go of where it was: what such a page logs
		// is not taken.)
		b.letGo(ctx, name)
		return view{}, refused(name, t.URL)
	}
	if err := b.attach(ctx, name); err != nil {
		return view{}, fmt.Errorf("no such tab (%v): list them with action tabs", err)
	}
	cv, err := b.check(ctx, view{target: name, session: b.sessions[name]})
	if err != nil && strings.Contains(err.Error(), "does nothing in") {
		b.letGo(ctx, name)
	}
	return cv, err
}

// letGo detaches from the tab target, which shows what gnosh does nothing
// in, and drops what its pages logged: nothing of such a page is taken.
func (b *Browser) letGo(ctx context.Context, target string) {
	if s, ok := b.sessions[target]; ok {
		_ = b.c.call(ctx, "", "Target.detachFromTarget", map[string]any{"sessionId": s}, nil)
		delete(b.contexts, s)
		delete(b.origins, s)
		delete(b.sessions, target)
	}
	b.console = slices.DeleteFunc(b.console, func(e ConsoleEntry) bool { return e.Tab == target })
}

// contextWait is how long check waits for the browser to tell of a page's
// script context, which it does as the page comes.
const contextWait = 3 * time.Second

// errPageWent says the page a script was for went, as it was sent or while
// it waited, so that it did not run.
var errPageWent = errors.New("the page changed while gnosh was at it, and nothing was done in the page that came: look again")

// check finds the script context of the page the tab of v shows now, and
// asks the page in it, where only the browser can answer, what its address
// is (location.href, which no page can make say other than it is): only a
// page of an address the browser is sent to, and not of its own DevTools
// port, and of an origin of the web's (allowedOrigin), is one gnosh acts in.
// (An about:blank a file's page went to keeps the file's origin, and shows
// what that may: a fifth review had one show a file in a frame.) v comes back
// with that context, in which alone its scripts are then run.
func (b *Browser) check(ctx context.Context, v view) (view, error) {
	deadline := time.Now().Add(contextWait)
	for {
		b.takeEvents()
		if c := b.contexts[v.session]; c.unique != "" {
			v.ctx = c.unique
			var at string
			switch err := b.evaluate(ctx, v, `location.href`, &at); {
			case err == nil:
				// (The context answered: its page is there, and the origin
				// told of it is that page's.)
				if !b.allowed(at) {
					return view{}, refused(v.target, at)
				}
				if !b.allowedOrigin(c.origin) {
					return view{}, refused(v.target, c.origin)
				}
				if b.devtoolsAt(c.origin) {
					return view{}, refused(v.target, "devtools:")
				}
				return v, nil
			case !errors.Is(err, errPageWent):
				return view{}, err
			}
			// (The context told of went: a newer one is told of soon.)
			delete(b.contexts, v.session)
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return view{}, errors.New("the page has no script context yet (it may still be on its way): look again")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// refused is why gnosh does nothing in the tab target, which shows the
// address at.
func refused(target, at string) error {
	return fmt.Errorf("the tab %s shows what gnosh does nothing in (%s): open another, or send it elsewhere (action go, with an address)", target, schemeOf(at))
}

// allowed reports whether gnosh acts in a page of the address s: one the
// browser is sent to (goodURL), and not one of its DevTools port (onPort).
func (b *Browser) allowed(s string) bool { return goodURL(s) == nil && !b.onPort(s) }

// allowedOrigin reports whether gnosh acts in a page of the origin o, as the
// browser told it of the page's script context: one of the web's, http or
// https and not on the DevTools port, or none of its own ("://", as an
// about:blank gnosh opened, or a data: page, has). Not a file's, nor the
// browser's own.
func (b *Browser) allowedOrigin(o string) bool {
	switch o {
	case "", "://", "null":
		return true
	}
	u, err := url.Parse(o)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && !b.onPort(o)
}

// errDevtools says a tab is not sent to the browser's own DevTools port.
var errDevtools = errors.New("the browser is not sent to a DevTools port, its own or another browser's on this computer: that is for your tools, and a page there could open any address, your files among them")

// schemeOf is what an address is, without the rest of it.
func schemeOf(s string) string {
	if u, err := url.Parse(s); err == nil && u.Scheme != "" {
		return u.Scheme + ": address"
	}
	return "no address"
}

// devtoolsAt reports whether the origin o, of this machine's own (a loopback
// host), is a browser's DevTools port: another browser's than this one's, the
// person's own, or another far machine's. A page there could have that
// browser open any address, files' among them, and tell every tab it has. It
// is asked once an origin, of the port itself, from here and not through the
// browser: a DevTools port answers /json/version with its
// webSocketDebuggerUrl.
func (b *Browser) devtoolsAt(o string) bool {
	u, err := url.Parse(o)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || !loopback(u.Hostname()) {
		return false
	}
	if is, asked := b.probed[o]; asked {
		return is
	}
	is := askDevtools(o)
	if b.probed != nil {
		b.probed[o] = is
	}
	return is
}

// addressOrigin is the origin of the address s, its scheme and host, or "".
func addressOrigin(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// loopback reports whether the host h names this machine itself.
func loopback(h string) bool {
	h = strings.TrimSuffix(strings.Trim(h, "[]"), ".")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// askDevtools asks the server of the origin o whether it is a DevTools port.
func askDevtools(o string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(o, "/")+"/json/version", nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var v map[string]any
	if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&v) != nil {
		return false
	}
	_, ws := v["webSocketDebuggerUrl"]
	_, pv := v["Protocol-Version"]
	return ws || pv
}

// onPort reports whether the address s is on the browser's own DevTools
// port, where it opened one, whatever host it names: a page there could have
// the browser open any address at all, its files' among them, and a host's
// spellings that come to this machine are many (localhost., [::ffff:0:0],
// 127.1). No page gnosh is to act in is on that port, which is never one an
// address leaves out (start).
func (b *Browser) onPort(s string) bool {
	if b.port == 0 {
		return false
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	// (As a number: :09222 is the port 9222.)
	p, err := strconv.Atoi(u.Port())
	return err == nil && p == b.port
}

// eventsKept is how many of the browser's events wait to be taken in at
// most: a page that logs on and on with nobody looking loses the oldest.
const eventsKept = 2000

// browserEvent is what the browser told that matters here, as it is kept
// until it is taken in: a line a page logged, cut to entryMost; a tab that
// closed; or the script context of a tab's page, come or gone.
type browserEvent struct {
	session string
	closed  string
	entry   ConsoleEntry
	// context is a page's script context that came (its uniqueId), in the
	// frame named frame, of the page whose origin is origin, and main says it
	// is the main frame's page's own; gone is one that went, or every one of
	// the session's for "*".
	context, frame, origin, gone string
	main                         bool
	// id is the context's number, of one that came or went, or the one a
	// logged line came from (0 for one of the browser's own).
	id int
}

// entryMost is the most of a logged line's text, or of where it came from,
// that is kept.
const entryMost = 4000

// onEvent keeps what the browser tells that matters here, for takeEvents:
// read now, and cut short, so that a page that logs much and long holds no
// more than eventsKept short lines.
func (b *Browser) onEvent(m cdpMessage) {
	ev, ok := parseEvent(m)
	if !ok {
		return
	}
	b.qmu.Lock()
	defer b.qmu.Unlock()
	b.queue = append(b.queue, ev)
	if over := len(b.queue) - eventsKept; over > 0 {
		b.queue = slices.Delete(b.queue, 0, over)
		b.lost += over
	}
}

// takeEvents takes in what the browser told since: what the pages logged is
// kept, and tabs that closed are forgotten. mu is held.
func (b *Browser) takeEvents() {
	b.qmu.Lock()
	q, lost := b.queue, b.lost
	b.queue, b.lost = nil, 0
	b.qmu.Unlock()
	b.dropped += lost
	for _, ev := range q {
		switch {
		case ev.closed != "":
			if s, ok := b.sessions[ev.closed]; ok {
				delete(b.contexts, s)
				delete(b.origins, s)
			}
			delete(b.sessions, ev.closed)
			if b.cur == ev.closed {
				b.cur = ""
			}
			continue
		case ev.context != "":
			if b.origins[ev.session] == nil {
				b.origins[ev.session] = map[int]string{}
			}
			b.origins[ev.session][ev.id] = ev.origin
			// (The page's own, of its main frame, whose id is the tab's: a
			// frame's of the page, or a world of an extension's, is none gnosh
			// runs in.)
			if ev.main && b.sessions[ev.frame] == ev.session {
				b.contexts[ev.session] = pageContext{unique: ev.context, origin: ev.origin}
			}
			continue
		case ev.gone != "":
			if ev.gone == "*" {
				delete(b.origins, ev.session)
			} else {
				delete(b.origins[ev.session], ev.id)
			}
			if ev.gone == "*" || b.contexts[ev.session].unique == ev.gone {
				delete(b.contexts, ev.session)
			}
			continue
		}
		e := ev.entry
		// (A line is kept only of a page gnosh acts in: the tab's page (known
		// only of a tab attached to) and the script context the line came
		// from (none for one of the browser's own) both of origins gnosh acts
		// in. What a file's page the person opened there logs, or a page gnosh
		// refused, is not taken. Where a line says it came from is the page's
		// own say, and tells nothing of a file's.)
		if page := b.contexts[ev.session]; page.unique == "" || !b.allowedOrigin(page.origin) {
			continue
		}
		if ev.id != 0 {
			if o, known := b.origins[ev.session][ev.id]; !known || !b.allowedOrigin(o) {
				continue
			}
		}
		for target, session := range b.sessions {
			if session == ev.session {
				e.Tab = target
			}
		}
		b.console = append(b.console, e)
		if over := len(b.console) - consoleKept; over > 0 {
			b.console = slices.Delete(b.console, 0, over)
			b.dropped += over
		}
	}
}

// cut is s at most entryMost bytes long.
func cut(s string) string { return short(s, entryMost) }

// The most of a page's title, and of its address, that goes back: a page
// sets both, and could make them as long as it liked.
const (
	titleMost = 300
	urlMost   = 2000
)

// short is s at most n bytes long, with … where it was cut.
func short(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}

// parseEvent reads one of the browser's events, and says whether it is one
// that matters here.
func parseEvent(m cdpMessage) (browserEvent, bool) {
	var e ConsoleEntry
	var id int
	switch m.Method {
	case "Runtime.consoleAPICalled":
		var p struct {
			Type    string `json:"type"`
			Context int    `json:"executionContextId"`
			Args    []struct {
				Value       json.RawMessage `json:"value"`
				Description string          `json:"description"`
				Type        string          `json:"type"`
			} `json:"args"`
			StackTrace *struct {
				CallFrames []struct {
					URL        string `json:"url"`
					LineNumber int    `json:"lineNumber"`
				} `json:"callFrames"`
			} `json:"stackTrace"`
		}
		if json.Unmarshal(m.Params, &p) != nil {
			return browserEvent{}, false
		}
		var parts []string
		for _, a := range p.Args {
			var s string
			if a.Type == "string" && json.Unmarshal(a.Value, &s) == nil {
				parts = append(parts, s)
			} else if len(a.Value) > 0 {
				parts = append(parts, string(a.Value))
			} else {
				parts = append(parts, a.Description)
			}
		}
		e = ConsoleEntry{Level: p.Type, Text: strings.Join(parts, " ")}
		id = p.Context
		if p.StackTrace != nil && len(p.StackTrace.CallFrames) > 0 {
			f := p.StackTrace.CallFrames[0]
			e.Where = f.URL + ":" + strconv.Itoa(f.LineNumber+1)
		}
	case "Runtime.exceptionThrown":
		var p struct {
			ExceptionDetails struct {
				Text       string `json:"text"`
				URL        string `json:"url"`
				LineNumber int    `json:"lineNumber"`
				Context    int    `json:"executionContextId"`
				Exception  *struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal(m.Params, &p) != nil {
			return browserEvent{}, false
		}
		d := p.ExceptionDetails
		e = ConsoleEntry{Level: "exception", Text: d.Text}
		id = d.Context
		if d.Exception != nil && d.Exception.Description != "" {
			e.Text = d.Exception.Description
		}
		if d.URL != "" {
			e.Where = d.URL + ":" + strconv.Itoa(d.LineNumber+1)
		}
	case "Log.entryAdded":
		var p struct {
			Entry struct {
				Level string `json:"level"`
				Text  string `json:"text"`
				URL   string `json:"url"`
			} `json:"entry"`
		}
		if json.Unmarshal(m.Params, &p) != nil {
			return browserEvent{}, false
		}
		e = ConsoleEntry{Level: p.Entry.Level, Text: p.Entry.Text, Where: p.Entry.URL}
	case "Target.detachedFromTarget", "Target.targetDestroyed":
		var p struct {
			TargetID string `json:"targetId"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.TargetID == "" {
			return browserEvent{}, false
		}
		return browserEvent{closed: p.TargetID}, true
	case "Runtime.executionContextCreated":
		// (Every one, for the origin of what it logs; the page's own, its
		// main frame's, is the one gnosh runs in.)
		var p struct {
			Context struct {
				ID       int    `json:"id"`
				UniqueID string `json:"uniqueId"`
				Origin   string `json:"origin"`
				AuxData  struct {
					IsDefault bool   `json:"isDefault"`
					FrameID   string `json:"frameId"`
				} `json:"auxData"`
			} `json:"context"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.Context.UniqueID == "" || m.SessionID == "" {
			return browserEvent{}, false
		}
		c := p.Context
		return browserEvent{session: m.SessionID, context: c.UniqueID, frame: c.AuxData.FrameID, origin: c.Origin, main: c.AuxData.IsDefault, id: c.ID}, true
	case "Runtime.executionContextDestroyed":
		var p struct {
			ID       int    `json:"executionContextId"`
			UniqueID string `json:"executionContextUniqueId"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.UniqueID == "" {
			return browserEvent{}, false
		}
		return browserEvent{session: m.SessionID, gone: p.UniqueID, id: p.ID}, true
	case "Runtime.executionContextsCleared":
		return browserEvent{session: m.SessionID, gone: "*"}, true
	default:
		return browserEvent{}, false
	}
	e.Text, e.Where, e.Level = cut(e.Text), cut(e.Where), cut(e.Level)
	return browserEvent{session: m.SessionID, entry: e, id: id}, true
}

// consoleKept is how many logged lines wait for a look at most.
const consoleKept = 500

// Open starts the browser when it is not running, and opens a.URL in a tab:
// the one it opened by itself, the first time, else a new one.
func (b *Browser) Open(ctx context.Context, a BrowserArgs) (any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	said, err := b.start(ctx, a.Port, a.Flags)
	if err != nil {
		return nil, err
	}
	u := a.URL
	if u == "" {
		u = "about:blank"
	}
	if err := goodURL(u); err != nil {
		return nil, err
	}
	if b.onPort(u) || b.devtoolsAt(addressOrigin(u)) {
		return nil, errDevtools
	}
	target := b.fresh
	b.fresh = ""
	if target == "" {
		if target, err = b.newTab(ctx); err != nil {
			return nil, err
		}
	}
	b.cur = target
	d, err := b.navigate(ctx, view{target: target, session: b.sessions[target]}, u)
	if err != nil {
		return nil, err
	}
	if said != "" {
		d.Said = strings.TrimSpace(said + " " + d.Said)
	}
	if a.Port != 0 && said == "" {
		d.Said = strings.TrimSpace(d.Said + " Its DevTools port is open on 127.0.0.1:" + strconv.Itoa(a.Port) + ".")
	}
	return d, nil
}

// newTab opens a blank tab, and attaches to it.
func (b *Browser) newTab(ctx context.Context) (string, error) {
	var r struct {
		TargetID string `json:"targetId"`
	}
	if err := b.c.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"}, &r); err != nil {
		return "", err
	}
	return r.TargetID, b.attach(ctx, r.TargetID)
}

// goodURL refuses an address a tab is not sent to: the machine's own files
// (file:, and view-source: of one), which the far side is not to read through
// the browser; javascript: (eval is for that); and what is no address. A page
// of the person's own files is served (a server run in Terminal) and opened
// at its address.
func goodURL(s string) error {
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("%q is not an address: %v", s, err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "about", "data":
		return nil
	case "":
		return fmt.Errorf("%q has no scheme: write it in full (https://…, http://localhost:3000)", s)
	case "file", "view-source":
		return fmt.Errorf("the browser is not sent to %s: this machine's files are not read through it; serve the folder (a server run with Terminal) and open its address", u.Scheme+":")
	}
	return fmt.Errorf("the browser is not sent to %s: addresses (http, https, about, data) only", u.Scheme+":")
}

// navigate sends the tab of v to u and waits, a while, for it to load.
func (b *Browser) navigate(ctx context.Context, v view, u string) (Done, error) {
	var r struct {
		ErrorText string `json:"errorText"`
	}
	if err := b.c.call(ctx, v.session, "Page.navigate", map[string]any{"url": u}, &r); err != nil {
		return Done{}, err
	}
	if r.ErrorText != "" {
		return Done{}, fmt.Errorf("%s did not load: %s", u, r.ErrorText)
	}
	return b.settle(ctx, v), nil
}

// settle waits, up to loadWait, for the tab's page to have loaded, and says
// where it is: of the page the tab shows by then, checked anew each time
// (check), since what was done may have brought another.
func (b *Browser) settle(ctx context.Context, v view) Done {
	deadline := time.Now().Add(loadWait)
	d := Done{Tab: v.target}
	for {
		var p struct {
			State, URL, Title string
		}
		cv, err := b.check(ctx, view{target: v.target, session: v.session})
		if err == nil {
			err = b.evaluate(ctx, cv, `({State: document.readyState, URL: location.href, Title: document.title})`, &p)
		}
		switch {
		case err == nil:
			d = Done{Tab: v.target, URL: short(p.URL, urlMost), Title: short(p.Title, titleMost)}
			if p.State == "complete" {
				return d
			}
		case strings.Contains(err.Error(), "does nothing in"):
			b.letGo(ctx, v.target)
			d = Done{Tab: v.target, Said: capital(err.Error()) + "."}
			return d
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			d.Said = strings.TrimSpace(d.Said + " The page had not finished loading when this was written.")
			return d
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// capital is s with its first letter a capital.
func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Go sends the current tab to a.URL, or back, forward, or loads it again.
func (b *Browser) Go(ctx context.Context, a BrowserArgs) (any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if a.URL != "reload" && a.URL != "back" && a.URL != "forward" {
		if err := goodURL(a.URL); err != nil {
			return nil, err
		}
		if b.onPort(a.URL) || b.devtoolsAt(addressOrigin(a.URL)) {
			return nil, errDevtools
		}
	}
	v, err := b.tab(ctx, a.Tab)
	if err != nil && a.URL != "reload" && a.URL != "back" && a.URL != "forward" && strings.Contains(err.Error(), "does nothing in") {
		// (A tab gnosh does nothing in is not sent on, which would keep its
		// page up, for gnosh to hear of, while the next one comes: the
		// address opens in a new tab, and that one is left as it is.)
		target, terr := b.newTab(ctx)
		if terr != nil {
			return nil, terr
		}
		b.cur = target
		d, nerr := b.navigate(ctx, view{target: target, session: b.sessions[target]}, a.URL)
		if nerr == nil {
			d.Said = strings.TrimSpace("The tab named showed what gnosh does nothing in, so the address opened in a new tab. " + d.Said)
		}
		return d, nerr
	}
	if err != nil {
		return nil, err
	}
	switch a.URL {
	case "reload":
		if err := b.c.call(ctx, v.session, "Page.reload", nil, nil); err != nil {
			return nil, err
		}
		time.Sleep(200 * time.Millisecond)
		return b.settle(ctx, v), nil
	case "back", "forward":
		var h struct {
			CurrentIndex int `json:"currentIndex"`
			Entries      []struct {
				ID  int    `json:"id"`
				URL string `json:"url"`
			} `json:"entries"`
		}
		if err := b.c.call(ctx, v.session, "Page.getNavigationHistory", nil, &h); err != nil {
			return nil, err
		}
		i := h.CurrentIndex - 1
		if a.URL == "forward" {
			i = h.CurrentIndex + 1
		}
		if i < 0 || i >= len(h.Entries) {
			return nil, fmt.Errorf("there is no page to go %s to", a.URL)
		}
		// (Not to a page gnosh does nothing in, which the person may have
		// opened there: it would show again, for gnosh to hear of.)
		if u := h.Entries[i].URL; !b.allowed(u) || b.devtoolsAt(addressOrigin(u)) {
			return nil, refused(v.target, u)
		}
		if err := b.c.call(ctx, v.session, "Page.navigateToHistoryEntry", map[string]any{"entryId": h.Entries[i].ID}, nil); err != nil {
			return nil, err
		}
		time.Sleep(200 * time.Millisecond)
		return b.settle(ctx, v), nil
	}
	return b.navigate(ctx, v, a.URL)
}

// evaluate runs expr in the page of v, in its script context alone (check),
// and puts what it came to in out. A page that went fails it with
// errPageWent.
func (b *Browser) evaluate(ctx context.Context, v view, expr string, out any) error {
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if v.ctx == "" {
		return errors.New("no page was checked to run it in")
	}
	if err := b.c.call(ctx, v.session, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true, "uniqueContextId": v.ctx}, &r); err != nil {
		return wentOr(err)
	}
	if e := r.ExceptionDetails; e != nil {
		if e.Exception != nil && e.Exception.Description != "" {
			return errors.New(e.Exception.Description)
		}
		return errors.New(e.Text)
	}
	if out == nil || len(r.Result.Value) == 0 {
		return nil
	}
	return json.Unmarshal(r.Result.Value, out)
}

// wentOr is err, or errPageWent where it says the script's context is gone.
func wentOr(err error) error {
	for _, said := range []string{"Cannot find context", "Execution context was destroyed", "Inspected target navigated or closed"} {
		if strings.Contains(err.Error(), said) {
			return errPageWent
		}
	}
	return err
}

// Read reads the current tab's page as text, its elements that can be used
// numbered for Click, Type and Scroll.
func (b *Browser) Read(ctx context.Context, a BrowserArgs) (any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, err := b.tab(ctx, a.Tab)
	if err != nil {
		return nil, err
	}
	var p Page
	if err := b.evaluate(ctx, v, pageJS, &p); err != nil {
		return nil, fmt.Errorf("the page could not be read: %v", err)
	}
	p.Tab, p.URL, p.Title = v.target, short(p.URL, urlMost), short(p.Title, titleMost)
	return p, nil
}

// point is where on the view the element numbered ref is, scrolled into
// view first, or a.X and a.Y as a screenshot of the tab showed them.
func (b *Browser) point(ctx context.Context, v view, a BrowserArgs) (x, y float64, err error) {
	if a.Ref == 0 {
		s := b.scale[v.target]
		if s == 0 {
			s = 1
		}
		return a.X * s, a.Y * s, nil
	}
	var r struct {
		X, Y    float64
		Covered string
	}
	expr := `(() => {
  const el = (window.__gnoshRefs || [])[` + strconv.Itoa(a.Ref) + `];
  if (!el || !el.isConnected) throw new Error("no element [` + strconv.Itoa(a.Ref) + `] on the page now: read the page again");
  el.scrollIntoView({block: "center", inline: "center"});
  const r = el.getBoundingClientRect();
  if (r.width === 0 || r.height === 0) throw new Error("the element [` + strconv.Itoa(a.Ref) + `] is not shown");
  const x = r.left + r.width / 2, y = r.top + r.height / 2;
  const at = document.elementFromPoint(x, y);
  let covered = "";
  if (at && at !== el && !el.contains(at) && !at.contains(el)) covered = at.tagName.toLowerCase() + (at.id ? "#" + at.id : "");
  return {X: x, Y: y, Covered: covered};
})()`
	if err := b.evaluate(ctx, v, expr, &r); err != nil {
		return 0, 0, err
	}
	if r.Covered != "" {
		return r.X, r.Y, &covered{what: r.Covered}
	}
	return r.X, r.Y, nil
}

// covered says another element lies over the one to be clicked.
type covered struct{ what string }

func (c *covered) Error() string { return "another element (" + c.what + ") lies over it" }

// Click clicks the element numbered a.Ref, or the point a.X, a.Y.
func (b *Browser) Click(ctx context.Context, a BrowserArgs) (any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, err := b.tab(ctx, a.Tab)
	if err != nil {
		return nil, err
	}
	x, y, err := b.point(ctx, v, a)
	var cov *covered
	if err != nil && !errors.As(err, &cov) {
		return nil, err
	}
	if err := b.click(ctx, v.session, x, y); err != nil {
		return nil, err
	}
	time.Sleep(300 * time.Millisecond)
	d := b.settle(ctx, v)
	if cov != nil {
		d.Said = strings.TrimSpace("Clicked where it is, but " + cov.Error() + ". " + d.Said)
	}
	return d, nil
}

// click presses and lets go of the left button at x, y of the view.
func (b *Browser) click(ctx context.Context, session string, x, y float64) error {
	for _, t := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
		p := map[string]any{"type": t, "x": x, "y": y}
		if t != "mouseMoved" {
			p["button"], p["clickCount"] = "left", 1
		}
		if err := b.c.call(ctx, session, "Input.dispatchMouseEvent", p, nil); err != nil {
			return err
		}
	}
	return nil
}

// Type types a.Text, into the element numbered a.Ref when there is one (it
// is clicked first), and presses Enter after it with a.Submit.
func (b *Browser) Type(ctx context.Context, a BrowserArgs) (any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, err := b.tab(ctx, a.Tab)
	if err != nil {
		return nil, err
	}
	if a.Ref != 0 {
		x, y, err := b.point(ctx, v, a)
		var cov *covered
		if err != nil && !errors.As(err, &cov) {
			return nil, err
		}
		if err := b.click(ctx, v.session, x, y); err != nil {
			return nil, err
		}
	}
	if a.Text != "" {
		if err := b.c.call(ctx, v.session, "Input.insertText", map[string]any{"text": a.Text}, nil); err != nil {
			return nil, err
		}
	}
	if a.Submit {
		if err := b.key(ctx, v.session, "Enter"); err != nil {
			return nil, err
		}
		time.Sleep(300 * time.Millisecond)
	}
	return b.settle(ctx, v), nil
}

// Key presses a.Key, with the keys named before it held down.
func (b *Browser) Key(ctx context.Context, a BrowserArgs) (any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, err := b.tab(ctx, a.Tab)
	if err != nil {
		return nil, err
	}
	if err := b.key(ctx, v.session, a.Key); err != nil {
		return nil, err
	}
	time.Sleep(150 * time.Millisecond)
	return b.settle(ctx, v), nil
}

// keyCodes are the keys pressed by name, with Windows' key codes, which the
// browser wants.
var keyCodes = map[string]int{
	"Enter": 13, "Tab": 9, "Escape": 27, "Backspace": 8, "Delete": 46, "Space": 32,
	"ArrowUp": 38, "ArrowDown": 40, "ArrowLeft": 37, "ArrowRight": 39,
	"Home": 36, "End": 35, "PageUp": 33, "PageDown": 34,
	"F1": 112, "F2": 113, "F3": 114, "F4": 115, "F5": 116, "F6": 117, "F7": 118, "F8": 119, "F9": 120, "F10": 121, "F11": 122, "F12": 123,
}

// keyNames are other names the keys go by.
var keyNames = map[string]string{"Return": "Enter", "Esc": "Escape", "Up": "ArrowUp", "Down": "ArrowDown", "Left": "ArrowLeft", "Right": "ArrowRight"}

// clipboardKey reports whether name, with the keys held down mods, is one of
// the clipboard's: a paste, a copy or a cut, as macOS and the others have
// them (Cmd or Ctrl with V, C or X; Shift with Insert or Delete; Ctrl with
// Insert).
func clipboardKey(name string, mods int) bool {
	ctrlOrCmd, shift := mods&(2|4) != 0, mods&8 != 0
	switch strings.ToLower(name) {
	case "v", "c", "x":
		return ctrlOrCmd
	case "insert":
		return shift || mods&2 != 0
	case "delete":
		return shift
	}
	return false
}

// key presses spec: a key's name or one character, after the keys held
// down, each ended by +: "Shift+Tab", "Ctrl+A".
func (b *Browser) key(ctx context.Context, session, spec string) error {
	parts := strings.Split(spec, "+")
	if spec == "+" || strings.HasSuffix(spec, "++") {
		parts = append(parts[:len(parts)-2], "+")
	}
	name := parts[len(parts)-1]
	mods := 0
	for _, m := range parts[:len(parts)-1] {
		switch strings.ToLower(m) {
		case "alt", "option":
			mods |= 1
		case "ctrl", "control":
			mods |= 2
		case "meta", "cmd", "command":
			mods |= 4
		case "shift":
			mods |= 8
		default:
			return fmt.Errorf("%q is no key that is held down: Alt, Ctrl, Cmd or Shift", m)
		}
	}
	if n, ok := keyNames[name]; ok {
		name = n
	}
	if clipboardKey(name, mods) {
		return fmt.Errorf("%s is a key of the clipboard's, which gnosh does not press: a paste would hand the page what is on the person's clipboard, and a copy or a cut write over it. Type text with action type", spec)
	}
	down := map[string]any{"modifiers": mods}
	var commands []string
	switch code, named := keyCodes[name]; {
	case named:
		down["key"], down["code"], down["windowsVirtualKeyCode"] = name, name, code
		switch name {
		case "Enter":
			down["text"] = "\r"
		case "Space":
			down["key"], down["code"], down["text"] = " ", "Space", " "
		}
	case len([]rune(name)) == 1:
		r := []rune(name)[0]
		down["key"] = name
		up := strings.ToUpper(name)
		if len(up) == 1 && (up[0] >= 'A' && up[0] <= 'Z' || up[0] >= '0' && up[0] <= '9') {
			down["windowsVirtualKeyCode"] = int(up[0])
			if up[0] >= 'A' && up[0] <= 'Z' {
				down["code"] = "Key" + up
			} else {
				down["code"] = "Digit" + up
			}
		}
		if mods&(2|4) == 0 {
			down["text"] = string(r)
		}
		// (The browser's own command for what the key does by hand.)
		if mods&(2|4) != 0 {
			switch strings.ToLower(name) {
			case "a":
				commands = []string{"selectAll"}
			case "z":
				commands = []string{"undo"}
			}
		}
	default:
		return fmt.Errorf("%q is no key gnosh knows: a key's name (Enter, Tab, Escape, Backspace, Delete, Space, ArrowUp…, Home, End, PageUp, PageDown, F1…F12) or one character", name)
	}
	if _, ok := down["text"]; ok {
		down["type"] = "keyDown"
	} else {
		down["type"] = "rawKeyDown"
	}
	if commands != nil {
		down["commands"] = commands
	}
	if err := b.c.call(ctx, session, "Input.dispatchKeyEvent", down, nil); err != nil {
		return err
	}
	up := map[string]any{"type": "keyUp", "modifiers": mods, "key": down["key"]}
	if c, ok := down["code"]; ok {
		up["code"] = c
	}
	if c, ok := down["windowsVirtualKeyCode"]; ok {
		up["windowsVirtualKeyCode"] = c
	}
	return b.c.call(ctx, session, "Input.dispatchKeyEvent", up, nil)
}

// Scroll scrolls the current tab's view a.Down views down (up for less than
// 0), or the element numbered a.Ref into view.
func (b *Browser) Scroll(ctx context.Context, a BrowserArgs) (any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, err := b.tab(ctx, a.Tab)
	if err != nil {
		return nil, err
	}
	if a.Ref != 0 {
		if _, _, err := b.point(ctx, v, a); err != nil {
			var cov *covered
			if !errors.As(err, &cov) {
				return nil, err
			}
		}
	} else {
		down := a.Down
		if down == 0 {
			down = 1
		}
		var w struct{ W, H float64 }
		if err := b.evaluate(ctx, v, `({W: innerWidth, H: innerHeight})`, &w); err != nil {
			return nil, err
		}
		if err := b.c.call(ctx, v.session, "Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": w.W / 2, "y": w.H / 2, "deltaX": 0, "deltaY": down * w.H * 0.9}, nil); err != nil {
			return nil, err
		}
		time.Sleep(200 * time.Millisecond)
	}
	var s struct{ Y, Max float64 }
	_ = b.evaluate(ctx, v, `({Y: scrollY, Max: Math.max(0, document.documentElement.scrollHeight - innerHeight)})`, &s)
	d := b.settle(ctx, v)
	d.Said = fmt.Sprintf("Scrolled to %.0f of %.0f pixels down.", s.Y, s.Max)
	return d, nil
}

// shotEdge is the longest side a screenshot is given: a model's eyes take no
// more in.
const shotEdge = 1568

// Screenshot is a picture of the current tab's view, a pixel to each of the
// page's, shrunk to shotEdge on its longest side; a point of it is a point
// for Click, as it is shown. The page is checked before and after it is
// taken, and a picture of a page that went meanwhile is let go.
func (b *Browser) Screenshot(ctx context.Context, a BrowserArgs) (any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	pv, err := b.tab(ctx, a.Tab)
	if err != nil {
		return nil, err
	}
	target, session := pv.target, pv.session
	var v struct{ W, H, X, Y, DPR float64 }
	if err := b.evaluate(ctx, pv, `({W: innerWidth, H: innerHeight, X: scrollX, Y: scrollY, DPR: devicePixelRatio})`, &v); err != nil {
		return nil, err
	}
	if v.W <= 0 || v.H <= 0 {
		return nil, errors.New("the tab has no view to take a picture of: it may be hidden behind another")
	}
	if v.DPR <= 0 {
		v.DPR = 1
	}
	scale := 1.0 // the page's pixels to each of the picture's
	if long := math.Max(v.W, v.H); long > shotEdge {
		scale = long / shotEdge
	}
	var r struct {
		Data []byte `json:"data"`
	}
	if err := b.c.call(ctx, session, "Page.captureScreenshot", map[string]any{
		"format": "png",
		"clip":   map[string]any{"x": v.X, "y": v.Y, "width": v.W, "height": v.H, "scale": 1 / (v.DPR * scale)},
	}, &r); err != nil {
		return nil, err
	}
	var after string
	if err := b.evaluate(ctx, pv, `location.href`, &after); err != nil || !b.allowed(after) {
		return nil, errPageWent
	}
	b.scale[target] = scale
	return Shot{Tab: target, PNG: r.Data, Width: int(math.Round(v.W / scale)), Height: int(math.Round(v.H / scale))}, nil
}

// evalWait is how long an expression's promise is waited for.
var evalWait = 30 * time.Second

// evalMost is the most of what an expression came to that goes back.
const evalMost = 32 << 10

// Eval runs a.JS in the current tab's page and says what it came to.
func (b *Browser) Eval(ctx context.Context, a BrowserArgs) (any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, err := b.tab(ctx, a.Tab)
	if err != nil {
		return nil, err
	}
	var r struct {
		Result struct {
			Type        string          `json:"type"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	// (In the page that was checked alone: one that came meanwhile, or comes
	// while the script waits, is not run in. The browser bounds the script's
	// run, and not the promise it may give: that is waited for evalWait.)
	ectx, cancel := context.WithTimeout(ctx, evalWait)
	defer cancel()
	if err := b.c.call(ectx, v.session, "Runtime.evaluate", map[string]any{
		"expression": a.JS, "returnByValue": true, "awaitPromise": true, "timeout": 10000, "uniqueContextId": v.ctx,
	}, &r); err != nil {
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return nil, fmt.Errorf("the expression did not come to anything in %s: a promise of its that never settles is let go", evalWait)
		}
		return nil, wentOr(err)
	}
	var e Eval
	if d := r.ExceptionDetails; d != nil {
		e.Exception = d.Text
		if d.Exception != nil && d.Exception.Description != "" {
			e.Exception = d.Exception.Description
		}
		return e, nil
	}
	e.Value = r.Result.Value
	if len(e.Value) == 0 && r.Result.Type != "undefined" {
		// (What cannot be put in JSON, a node or a function, is described.)
		e.Value, _ = json.Marshal(r.Result.Description)
	}
	if len(e.Value) > evalMost {
		cut, _ := json.Marshal(string(e.Value[:evalMost]))
		e.Value, e.Cut = cut, true
	}
	return e, nil
}

// Console says what the pages logged since the last look, a.Tab's alone
// when it names one.
func (b *Browser) Console(ctx context.Context, a BrowserArgs) (any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.takeEvents()
	if b.c == nil {
		return nil, errors.New("the browser is not open: open it first (action open)")
	}
	var c Console
	keep := b.console[:0]
	for _, e := range b.console {
		if a.Tab == "" || e.Tab == a.Tab {
			c.Entries = append(c.Entries, e)
		} else {
			keep = append(keep, e)
		}
	}
	b.console = keep
	c.Dropped, b.dropped = b.dropped, 0
	return c, nil
}

// gone waits, a while, for the tab target to be gone from the browser's
// targets.
func (b *Browser) gone(ctx context.Context, target string) {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var r struct {
			TargetInfos []targetInfo `json:"targetInfos"`
		}
		if err := b.c.call(ctx, "", "Target.getTargets", nil, &r); err != nil {
			return
		}
		if !slices.ContainsFunc(r.TargetInfos, func(t targetInfo) bool { return t.TargetID == target }) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Tabs lists the browser's tabs; with a.Tab it makes that one current, and
// with a.Close closes it.
func (b *Browser) Tabs(ctx context.Context, a BrowserArgs) (any, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.takeEvents()
	if b.c == nil {
		return nil, errors.New("the browser is not open: open it first (action open)")
	}
	if a.Tab != "" {
		if a.Close {
			if err := b.c.call(ctx, "", "Target.closeTarget", map[string]any{"targetId": a.Tab}, nil); err != nil {
				return nil, err
			}
			if s, ok := b.sessions[a.Tab]; ok {
				delete(b.contexts, s)
				delete(b.origins, s)
			}
			delete(b.sessions, a.Tab)
			if b.cur == a.Tab {
				b.cur = ""
			}
			// (The browser says it closes it before it is gone.)
			b.gone(ctx, a.Tab)
		} else {
			// (A tab is switched to only where gnosh would act in it.)
			if _, err := b.tab(ctx, a.Tab); err != nil {
				return nil, err
			}
			if err := b.c.call(ctx, "", "Target.activateTarget", map[string]any{"targetId": a.Tab}, nil); err != nil {
				return nil, err
			}
			b.cur = a.Tab
		}
	}
	var r struct {
		TargetInfos []targetInfo `json:"targetInfos"`
	}
	if err := b.c.call(ctx, "", "Target.getTargets", nil, &r); err != nil {
		return nil, err
	}
	var tabs []Tab
	for _, t := range r.TargetInfos {
		if t.Type != "page" {
			continue
		}
		// (A title is told of a tab gnosh acts in alone, checked now: the
		// address listed may be one a tab is on its way to, and the title the
		// page's still there, a file's among them.)
		tab := Tab{ID: t.TargetID, URL: short(t.URL, urlMost), Current: t.TargetID == b.cur}
		if !b.allowed(t.URL) {
			tab.URL = "(" + schemeOf(t.URL) + ", where gnosh does nothing)"
		} else if s := b.sessions[t.TargetID]; s != "" {
			// (Read in the page checked, not the listed one, which may be
			// the page before it.)
			cv, err := b.check(ctx, view{target: t.TargetID, session: s})
			var title string
			switch {
			case err == nil && b.evaluate(ctx, cv, `document.title`, &title) == nil:
				tab.Title = short(title, titleMost)
			case err != nil && strings.Contains(err.Error(), "does nothing in"):
				b.letGo(ctx, t.TargetID)
			}
		}
		tabs = append(tabs, tab)
	}
	if b.cur == "" && len(tabs) > 0 {
		b.cur = tabs[0].ID
		tabs[0].Current = true
	}
	if len(tabs) == 0 && a.Close {
		// (Every tab closed: the browser is closed, and starts afresh, with
		// a port or switches of its own, at the next open.)
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		_ = b.c.call(ctx, "", "Browser.close", nil, nil)
		cancel()
		b.stop()
	}
	return tabs, nil
}
