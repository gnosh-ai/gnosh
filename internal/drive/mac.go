package drive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Mac is the person's machine as a link drives it: what gnosh ssh carries
// out of the far side's requests. One Mac serves every link of one gnosh
// ssh, one request at a time, so that two links of the same far machine
// share its browser and see each other's windows.
type Mac struct {
	// Terminal drives Apple's Terminal; nil where there is none.
	Terminal Terminal
	// Browser drives the browser of the far machine's own; nil where none
	// was found.
	Browser *Browser

	mu sync.Mutex
}

// Terminal is Apple's Terminal, as a link drives it (terminal_darwin.go).
type Terminal interface {
	Run(ctx context.Context, a TerminalArgs) (Window, error)
	Read(ctx context.Context, a TerminalArgs) (Window, error)
	Type(ctx context.Context, a TerminalArgs) (Window, error)
	Key(ctx context.Context, a TerminalArgs) (Window, error)
	Close(ctx context.Context, a TerminalArgs) (Window, error)
	List(ctx context.Context) ([]Window, error)
}

// The most a request may take on the person's machine: a browser's (a
// page may never let go), and a Terminal one beyond the wait it was given.
const (
	browserMost = 90 * time.Second
	beyondWait  = 30 * time.Second
)

// Handle carries out one request: Serve's handler. hello is the link's own
// (Hello), as only the link knows the person's word on hosted models.
func (m *Mac) Handle(ctx context.Context, op string, args json.RawMessage) (any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if op == OpHello {
		return m.hello(false), nil
	}
	if !slices.Contains(m.ops(), op) {
		switch {
		case strings.HasPrefix(op, "terminal.") && m.Terminal == nil:
			return nil, errors.New("this machine has no Terminal gnosh can drive: Terminal windows are Apple's Terminal, on a Mac")
		case strings.HasPrefix(op, "browser.") && m.Browser == nil:
			return nil, errors.New("gnosh found no browser it can drive on this machine (Brave, Chrome, Chromium or Edge)")
		}
		return nil, fmt.Errorf("this machine's gnosh does not know the request %q: it may be older than the far side's", op)
	}
	if strings.HasPrefix(op, "terminal.") {
		var a TerminalArgs
		if len(args) > 0 {
			if err := json.Unmarshal(args, &a); err != nil {
				return nil, err
			}
		}
		t := m.Terminal
		most := beyondWait
		if op == OpTerminalRun {
			most += waitOf(a, runWait)
		} else if op == OpTerminalType {
			most += waitOf(a, typeWait)
		}
		ctx, cancel := context.WithTimeout(ctx, most)
		defer cancel()
		switch op {
		case OpTerminalRun:
			return t.Run(ctx, a)
		case OpTerminalRead:
			return t.Read(ctx, a)
		case OpTerminalType:
			return t.Type(ctx, a)
		case OpTerminalKey:
			return t.Key(ctx, a)
		case OpTerminalClose:
			return t.Close(ctx, a)
		case OpTerminalList:
			return t.List(ctx)
		}
	}
	var a BrowserArgs
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, err
		}
	}
	b := m.Browser
	ctx, cancel := context.WithTimeout(ctx, browserMost)
	defer cancel()
	switch op {
	case OpBrowserOpen:
		return b.Open(ctx, a)
	case OpBrowserGo:
		return b.Go(ctx, a)
	case OpBrowserRead:
		return b.Read(ctx, a)
	case OpBrowserClick:
		return b.Click(ctx, a)
	case OpBrowserType:
		return b.Type(ctx, a)
	case OpBrowserKey:
		return b.Key(ctx, a)
	case OpBrowserScroll:
		return b.Scroll(ctx, a)
	case OpBrowserScreenshot:
		return b.Screenshot(ctx, a)
	case OpBrowserEval:
		return b.Eval(ctx, a)
	case OpBrowserConsole:
		return b.Console(ctx, a)
	case OpBrowserTabs:
		return b.Tabs(ctx, a)
	}
	return nil, fmt.Errorf("unknown request %q", op)
}

// ops are the requests this machine carries out.
func (m *Mac) ops() []string {
	var ops []string
	if m.Terminal != nil {
		ops = append(ops, OpTerminalRun, OpTerminalRead, OpTerminalType, OpTerminalKey, OpTerminalClose, OpTerminalList)
	}
	if m.Browser != nil {
		ops = append(ops, OpBrowserOpen, OpBrowserGo, OpBrowserRead, OpBrowserClick, OpBrowserType, OpBrowserKey,
			OpBrowserScroll, OpBrowserScreenshot, OpBrowserEval, OpBrowserConsole, OpBrowserTabs)
	}
	return ops
}

// Hello is what the machine says of itself to a link, with the person's
// word on what it shows going to a hosted model. (What it says is set as the
// Mac is made: a request under way does not hold it up.)
func (m *Mac) Hello(hosted bool) Hello { return m.hello(hosted) }

func (m *Mac) hello(hosted bool) Hello {
	h := Hello{Version: Version, Ops: m.ops(), Hosted: hosted}
	h.Machine, _ = os.Hostname()
	if m.Browser != nil {
		h.Browser = m.Browser.Name
	}
	return h
}

// The lines a window's text is given in: as many as asked, or
// defaultLines, at most mostLines, and at most textMost bytes.
const (
	defaultLines = 200
	mostLines    = 2000
	textMost     = 64 << 10
)

// lastLines is the end of text: its last n lines (defaultLines for 0), its
// empty ones at the end left out, and whether lines before were.
func lastLines(text string, n int) (string, bool) {
	if n <= 0 {
		n = defaultLines
	}
	n = min(n, mostLines)
	lines := strings.Split(strings.TrimRight(text, " \n\r\t"), "\n")
	cut := false
	if len(lines) > n {
		lines, cut = lines[len(lines)-n:], true
	}
	s := strings.Join(lines, "\n")
	for len(s) > textMost {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			s = s[len(s)-textMost:]
			break
		}
		s, cut = s[i+1:], true
	}
	return s, cut
}

// The waits of run and type: as asked, or these, and never more than
// mostWait.
const (
	runWait  = 3 * time.Second
	typeWait = 2 * time.Second
	mostWait = 120 * time.Second
)

// waitOf is how long a request waits, by its Wait, with def where it names
// none.
func waitOf(a TerminalArgs, def time.Duration) time.Duration {
	if a.Wait <= 0 {
		return def
	}
	return min(time.Duration(a.Wait*float64(time.Second)), mostWait)
}

// Shut closes the browser the links drove, as the person's ssh ends, so that
// the far machine's profile is free for the next. The Terminal windows stay:
// they are on the person's screen, theirs to close.
func (m *Mac) Shut() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Browser != nil {
		m.Browser.Shut()
	}
}
