package app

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

	"github.com/gnosh-ai/gnosh/internal/core"
	"github.com/gnosh-ai/gnosh/internal/drive"
	"github.com/gnosh-ai/gnosh/internal/term"
)

// This file is the Browser and Terminal tools, by which gnosh on a machine
// the person reaches with ssh drives a browser and Terminal windows on the
// person's own computer, the one their terminal is on (spec/DECISIONS.md
// item 512, internal/drive). The first call asks that computer for a link:
// gnosh writes its own OSC to the terminal (term.DriveAsk), and gnosh ssh
// there, where the person's own gnosh.json lists this machine in
// driveFrom, logs in with their key (a touch, where the key asks for one)
// and runs drive-link here for this process alone, which connects to it.
// The calls are judged as any tool's of gnosh's own: asked about unless a
// rule of the person's own or the mode lets them run (a project's rules do
// not count for them).
//
// What the computer shows goes to the session's model. Unless the person's
// driveFrom holds the word "hosted", that is a model of their own machines
// alone: a call under a hosted one is refused, and every result that came
// over the link is marked (core.MetaDriven), so that no request to a hosted
// model taking the conversation over later holds it (private.go).

const (
	browserToolName  = "Browser"
	terminalToolName = "Terminal"
)

// linkWait is how long the first call waits for the link to come: the touch
// takes time. (A picture asked for so is waited for as long.)
const linkWait = time.Minute

// driveLink is the session's link to the person's computer, shared by the
// two tools, made at the first call that needs it.
type driveLink struct {
	l *live

	mu    sync.Mutex
	conn  *drive.Conn
	hello drive.Hello
}

// get is the link, asked for when there is none, with what the computer
// said of itself.
func (d *driveLink) get(ctx context.Context, env *core.ToolEnv, callID string) (*drive.Conn, drive.Hello, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn != nil {
		select {
		case <-d.conn.Done():
			d.conn = nil
		default:
			return d.conn, d.hello, nil
		}
	}
	l := d.l
	if !l.overSSH(ctx) {
		return nil, drive.Hello{}, errors.New("this session is not reached over ssh, so there is no computer of the user's to drive from here")
	}
	if !l.paneSeen(ctx) {
		return nil, drive.Hello{}, errors.New("this session's tmux pane is on nobody's screen, and the request for a link goes to the user's computer through it: ask the user to look at this session, and try again")
	}
	if !drive.SocketFits(l.cfg.Paths.Home) {
		return nil, drive.Hello{}, fmt.Errorf("this machine's home folder (%s) has a path too long for the link's socket under it, so no link can be made here", l.cfg.Paths.Home)
	}
	name, err := drive.NewName()
	if err != nil {
		return nil, drive.Hello{}, err
	}
	// (The link takes this process alone: the socket says which one
	// connects.)
	seq := term.DriveAsk(name, os.Getpid())
	if l.p.getenv("TMUX") != "" {
		l.allowPassthrough(ctx)
		seq = term.TmuxWrap(seq)
	}
	reply := make(chan string, 1)
	l.deliver(&DriveAskEvent{Seq: seq, Reply: reply})
	select {
	case why := <-reply:
		if why != "" {
			return nil, drive.Hello{}, errors.New("the request for a link could not be written to the terminal: " + why)
		}
	case <-time.After(pushWait):
		return nil, drive.Hello{}, errors.New("this session's interface writes nothing of gnosh's own to the terminal, so no link can be asked for")
	case <-ctx.Done():
		return nil, drive.Hello{}, ctx.Err()
	}
	if env != nil && env.Progress != nil {
		env.Progress(core.Progress{CallID: callID, Stream: "status", Text: "Asking your computer for a link, request " + drive.Code(name) + ": allow it there only if its dialog shows this code. gnosh ssh there then logs in with your key (Touch ID, if it asks)."})
	}
	dctx, cancel := context.WithTimeout(ctx, linkWait)
	defer cancel()
	conn, err := drive.Dial(dctx, l.cfg.Paths.Home, name)
	if errors.Is(err, drive.ErrNoLink) {
		return nil, drive.Hello{}, fmt.Errorf("no link came from the user's computer in %s. It takes gnosh ssh there, from a gnosh as new as this one, with this machine's name in driveFrom in its gnosh.json, and the user's key to log in (gnosh's README: \"Driving your own machine\"); gnosh ssh there says in a desktop notice what stood in the way", linkWait)
	}
	if err != nil {
		return nil, drive.Hello{}, err
	}
	var h drive.Hello
	hctx, hcancel := context.WithTimeout(ctx, helloWait)
	defer hcancel()
	if err := conn.Call(hctx, drive.OpHello, map[string]int{"version": drive.Version}, &h); err != nil {
		conn.Close()
		return nil, drive.Hello{}, fmt.Errorf("the link came, and the user's computer did not answer on it: %v", err)
	}
	d.conn, d.hello = conn, h
	return conn, h, nil
}

// How long a request waits for its answer: hello, a request of the
// browser's (a page loads in less), and one of Terminal's beyond the wait it
// was given.
const (
	helloWait   = 30 * time.Second
	browserWait = 90 * time.Second
	beyondWait  = time.Minute
)

// callWait is how long the request op, with args, waits for its answer.
func callWait(op string, args any) time.Duration {
	if a, ok := args.(drive.TerminalArgs); ok {
		w := 3.0
		if a.Wait > 0 {
			w = a.Wait
		}
		return time.Duration(w*float64(time.Second)) + beyondWait
	}
	return browserWait
}

// close ends the link, as the session ends.
func (d *driveLink) close() {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn != nil {
		d.conn.Close()
		d.conn = nil
	}
}

// call is one call's request to the computer: the link, the hosted check,
// and the request itself. what the computer answered goes in out.
func (d *driveLink) call(ctx context.Context, env *core.ToolEnv, callID, op string, args, out any) (hello drive.Hello, err error) {
	conn, h, err := d.get(ctx, env, callID)
	if err != nil {
		return h, err
	}
	if model := d.l.hosted(); model != "" && !h.Hosted {
		return drive.Hello{}, fmt.Errorf("the user's computer lets what it shows go only to models on their own machines, and %s is not one: the link is open, and nothing was asked of the computer through it. To let it, the user adds the word \"hosted\" to driveFrom in gnosh.json on their computer", strings.TrimSuffix(model, ","))
	}
	if !slices.Contains(h.Ops, op) {
		return h, d.missing(h, op)
	}
	ctx, cancel := context.WithTimeout(ctx, callWait(op, args))
	defer cancel()
	if err := conn.Call(ctx, op, args, out); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return h, fmt.Errorf("the user's computer did not answer in %s", callWait(op, args))
		}
		return h, err
	}
	return h, nil
}

// missing says why the computer does not do op.
func (d *driveLink) missing(h drive.Hello, op string) error {
	switch {
	case strings.HasPrefix(op, "terminal.") && !slices.ContainsFunc(h.Ops, func(s string) bool { return strings.HasPrefix(s, "terminal.") }):
		return errors.New("the user's computer has no Terminal gnosh can drive: Terminal windows are Apple's Terminal, on a Mac")
	case strings.HasPrefix(op, "browser.") && !slices.ContainsFunc(h.Ops, func(s string) bool { return strings.HasPrefix(s, "browser.") }):
		return errors.New("gnosh found no browser it can drive on the user's computer (Brave, Chrome, Chromium or Edge)")
	}
	return fmt.Errorf("the user's computer's gnosh does not know %q: it is older than this one, and gnosh ssh there needs updating", op)
}

// mark marks a result that came over the link, an error's too (a page's own
// words may be in it), where the computer keeps what it shows from hosted
// models (core.MetaDriven). h is zero where no link came.
func mark(res core.ToolResult, h drive.Hello) core.ToolResult {
	if h.Version != 0 && !h.Hosted {
		if res.Meta == nil {
			res.Meta = map[string]any{}
		}
		res.Meta[core.MetaDriven] = true
	}
	return res
}

// browserTool is Browser.
type browserTool struct{ link *driveLink }

// browserInput is Browser's input.
type browserInput struct {
	Action string   `json:"action"`
	URL    string   `json:"url"`
	Ref    int      `json:"ref"`
	X      *float64 `json:"x"`
	Y      *float64 `json:"y"`
	Text   string   `json:"text"`
	Submit bool     `json:"submit"`
	Key    string   `json:"key"`
	JS     string   `json:"js"`
	Tab    string   `json:"tab"`
	Close  bool     `json:"close"`
	Down   float64  `json:"down"`
	Port   int      `json:"port"`
	Flags  []string `json:"flags"`
}

// browserActions are Browser's actions, with the request each makes.
var browserActions = map[string]string{
	"open": drive.OpBrowserOpen, "go": drive.OpBrowserGo, "read": drive.OpBrowserRead, "click": drive.OpBrowserClick,
	"type": drive.OpBrowserType, "key": drive.OpBrowserKey, "scroll": drive.OpBrowserScroll, "screenshot": drive.OpBrowserScreenshot,
	"eval": drive.OpBrowserEval, "console": drive.OpBrowserConsole, "tabs": drive.OpBrowserTabs,
}

func (t *browserTool) Spec() core.ToolSpec {
	return core.ToolSpec{
		Name: browserToolName,
		Description: "Drives a browser on the user's own computer, the one their terminal is on (reached back through their ssh), not on this machine: a Brave of its own, with a profile of its own, signed in to nothing they did not sign it in to. " +
			"Actions: open (starts it, and opens url in a tab; port opens its DevTools port, flags adds its switches), go (url, or back, forward, reload), read (the page as text, its links, buttons and fields numbered [n]), " +
			"click (ref, or x and y in the last screenshot), type (text, into ref when given; submit presses Enter), key (\"Enter\", \"Shift+Tab\", \"Cmd+A\"), scroll (down, in views; up is less than 0; or ref into view), " +
			"screenshot, eval (js, an expression run in the page), console (what the pages logged since the last look), tabs (lists them; tab switches to one, and with close closes it). " +
			"The first call asks their computer for a link, which their key may confirm with Touch ID.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"action":{"type":"string","enum":["open","go","read","click","type","key","scroll","screenshot","eval","console","tabs"]},` +
			`"url":{"type":"string"},"ref":{"type":"integer","minimum":1},"x":{"type":"number"},"y":{"type":"number"},` +
			`"text":{"type":"string"},"submit":{"type":"boolean"},"key":{"type":"string"},"js":{"type":"string"},` +
			`"tab":{"type":"string"},"close":{"type":"boolean"},"down":{"type":"number"},` +
			`"port":{"type":"integer","minimum":1024,"maximum":65535},"flags":{"type":"array","items":{"type":"string"}}},` +
			`"required":["action"],"additionalProperties":false}`),
		CanWait: true,
	}
}

func (t *browserTool) Describe(call core.ToolCall, env *core.ToolEnv) (core.Action, error) {
	var in browserInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return core.Action{Kind: core.ActionOther, Summary: "Drive the browser on your computer"}, err
	}
	what := in.Action
	a := core.Action{Kind: core.ActionOther}
	switch in.Action {
	case "open", "go":
		what += " " + in.URL
		if in.Port != 0 {
			what += fmt.Sprintf(", its DevTools port open on %d", in.Port)
		}
		if len(in.Flags) > 0 {
			what += ", with " + strings.Join(in.Flags, " ")
		}
	case "click", "scroll":
		if in.Ref > 0 {
			what += fmt.Sprintf(" [%d]", in.Ref)
		}
	case "type":
		what += fmt.Sprintf(" %q", in.Text)
	case "key":
		what += " " + in.Key
	case "eval":
		// (The script whole, as a command is shown: what it does is in it.)
		a.Command = in.JS
	}
	a.Summary = "Browser on your computer: " + strings.TrimSpace(what)
	return a, nil
}

func (t *browserTool) Run(ctx context.Context, call core.ToolCall, env *core.ToolEnv) (core.ToolResult, error) {
	var in browserInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return core.ErrorResult("The input could not be read: " + err.Error()), nil
	}
	op, ok := browserActions[in.Action]
	if !ok {
		return core.ErrorResult(fmt.Sprintf("%q is no action of Browser's.", in.Action)), nil
	}
	a := drive.BrowserArgs{URL: in.URL, Ref: in.Ref, Text: in.Text, Submit: in.Submit, Key: in.Key, JS: in.JS, Tab: in.Tab, Close: in.Close, Down: in.Down, Port: in.Port, Flags: in.Flags}
	switch in.Action {
	case "go":
		if a.URL == "" {
			return core.ErrorResult("go wants url: an address, or back, forward or reload."), nil
		}
	case "click":
		if in.Ref == 0 && (in.X == nil || in.Y == nil) {
			return core.ErrorResult("click wants ref, a number of read's, or x and y in the last screenshot."), nil
		}
	case "key":
		if a.Key == "" {
			return core.ErrorResult("key wants key, such as \"Enter\"."), nil
		}
	case "eval":
		if strings.TrimSpace(a.JS) == "" {
			return core.ErrorResult("eval wants js: an expression to run in the page."), nil
		}
	case "type":
		if a.Text == "" && !a.Submit {
			return core.ErrorResult("type wants text."), nil
		}
	}
	if in.X != nil && in.Y != nil {
		a.X, a.Y = *in.X, *in.Y
	}
	var res core.ToolResult
	var h drive.Hello
	var err error
	switch op {
	case drive.OpBrowserRead:
		var p drive.Page
		if h, err = t.link.call(ctx, env, call.ID, op, a, &p); err == nil {
			res = core.TextResult(pageText(p))
		}
	case drive.OpBrowserScreenshot:
		var s drive.Shot
		if h, err = t.link.call(ctx, env, call.ID, op, a, &s); err == nil {
			res = core.ToolResult{Content: []core.Block{
				core.Text(fmt.Sprintf("Tab %s, %d×%d: a point of this picture is a point for click (x, y).", s.Tab, s.Width, s.Height)),
				{Type: core.BlockImage, MediaType: "image/png", Data: s.PNG},
			}}
		}
	case drive.OpBrowserEval:
		var e drive.Eval
		if h, err = t.link.call(ctx, env, call.ID, op, a, &e); err == nil {
			res = evalText(e)
		}
	case drive.OpBrowserConsole:
		var c drive.Console
		if h, err = t.link.call(ctx, env, call.ID, op, a, &c); err == nil {
			res = core.TextResult(consoleText(c))
		}
	case drive.OpBrowserTabs:
		var tabs []drive.Tab
		if h, err = t.link.call(ctx, env, call.ID, op, a, &tabs); err == nil {
			res = core.TextResult(tabsText(tabs))
		}
	default:
		var d drive.Done
		if h, err = t.link.call(ctx, env, call.ID, op, a, &d); err == nil {
			res = core.TextResult(doneText(d))
		}
	}
	if err != nil {
		return mark(core.ErrorResult(driveFailed(ctx, err)), h), nil
	}
	return mark(res, h), nil
}

// driveFailed is a call's failure, as the model is told it.
func driveFailed(ctx context.Context, err error) string {
	var far *drive.FarError
	switch {
	case ctx.Err() != nil:
		return "The call was stopped."
	case errors.As(err, &far):
		return "The user's computer said: " + far.Text
	}
	return capitalize(err.Error()) + "."
}

func capitalize(s string) string {
	s = strings.TrimSuffix(s, ".")
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func doneText(d drive.Done) string {
	s := fmt.Sprintf("Tab %s: %s", d.Tab, firstOf(d.Title, "(no title)"))
	if d.URL != "" {
		s += " (" + d.URL + ")"
	}
	if d.Said != "" {
		s += "\n" + d.Said
	}
	return s
}

func pageText(p drive.Page) string {
	s := fmt.Sprintf("Tab %s: %s (%s)\n\n%s", p.Tab, firstOf(p.Title, "(no title)"), p.URL, p.Text)
	if p.Cut {
		s += "\n[the rest of the page was left out]"
	}
	return s
}

func evalText(e drive.Eval) core.ToolResult {
	if e.Exception != "" {
		return core.ErrorResult("The expression threw: " + e.Exception)
	}
	s := string(e.Value)
	if s == "" {
		s = "undefined"
	}
	if e.Cut {
		s += "\n[cut: the rest was left out]"
	}
	return core.TextResult(s)
}

func consoleText(c drive.Console) string {
	if len(c.Entries) == 0 && c.Dropped == 0 {
		return "Nothing was logged since the last look."
	}
	var b strings.Builder
	if c.Dropped > 0 {
		fmt.Fprintf(&b, "[%d older lines were let go]\n", c.Dropped)
	}
	for _, e := range c.Entries {
		fmt.Fprintf(&b, "[%s] %s", e.Level, e.Text)
		if e.Where != "" {
			fmt.Fprintf(&b, " (%s)", e.Where)
		}
		fmt.Fprintf(&b, " · tab %s\n", e.Tab)
	}
	return strings.TrimRight(b.String(), "\n")
}

func tabsText(tabs []drive.Tab) string {
	if len(tabs) == 0 {
		return "No tab is open: the browser is closed."
	}
	var b strings.Builder
	for _, t := range tabs {
		mark := "  "
		if t.Current {
			mark = "* "
		}
		fmt.Fprintf(&b, "%s%s  %s (%s)\n", mark, t.ID, firstOf(t.Title, "(no title)"), t.URL)
	}
	return strings.TrimRight(b.String(), "\n")
}

// terminalTool is Terminal.
type terminalTool struct{ link *driveLink }

// terminalInput is Terminal's input.
type terminalInput struct {
	Action  string  `json:"action"`
	Command string  `json:"command"`
	Window  string  `json:"window"`
	Text    string  `json:"text"`
	Key     string  `json:"key"`
	Lines   int     `json:"lines"`
	Wait    float64 `json:"wait"`
}

// terminalActions are Terminal's actions, with the request each makes.
var terminalActions = map[string]string{
	"run": drive.OpTerminalRun, "read": drive.OpTerminalRead, "type": drive.OpTerminalType,
	"key": drive.OpTerminalKey, "close": drive.OpTerminalClose, "list": drive.OpTerminalList,
}

func (t *terminalTool) Spec() core.ToolSpec {
	return core.ToolSpec{
		Name: terminalToolName,
		Description: "Runs programs in Terminal windows on the user's own computer, the one their terminal is on (reached back through their ssh), in their own shell, where they can watch: not on this machine, which Bash is for. " +
			"Actions: run (command, in a new window; waits up to wait seconds, 3 by default, and gives its last lines), read (window: its last lines, 200 by default), type (window, text: a line typed into it, Enter after), " +
			"key (window, key: ctrl-c, ctrl-z or ctrl-\\), close (window: ends what runs in it, and closes it), list (the windows opened for this session). " +
			"It reaches only the windows it opened. The first call asks their computer for a link, which their key may confirm with Touch ID.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"action":{"type":"string","enum":["run","read","type","key","close","list"]},` +
			`"command":{"type":"string"},"window":{"type":"string"},"text":{"type":"string"},` +
			`"key":{"type":"string","enum":["ctrl-c","ctrl-z","ctrl-\\"]},` +
			`"lines":{"type":"integer","minimum":1,"maximum":2000},"wait":{"type":"number","minimum":0,"maximum":120}},` +
			`"required":["action"],"additionalProperties":false}`),
		CanWait: true,
	}
}

func (t *terminalTool) Describe(call core.ToolCall, env *core.ToolEnv) (core.Action, error) {
	var in terminalInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return core.Action{Kind: core.ActionOther, Summary: "Use Terminal on your computer"}, err
	}
	what := in.Action
	a := core.Action{Kind: core.ActionOther}
	switch in.Action {
	case "run":
		// (The command whole, as Bash's is shown, for the question.)
		what += " in a new window"
		a.Command = in.Command
	case "type":
		what += " a line into " + in.Window
		a.Command = in.Text
	case "key":
		what += " " + in.Key + " in " + in.Window
	case "read", "close":
		what += " " + in.Window
	}
	a.Summary = "Terminal on your computer: " + strings.TrimSpace(what)
	return a, nil
}

func (t *terminalTool) Run(ctx context.Context, call core.ToolCall, env *core.ToolEnv) (core.ToolResult, error) {
	var in terminalInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return core.ErrorResult("The input could not be read: " + err.Error()), nil
	}
	op, ok := terminalActions[in.Action]
	if !ok {
		return core.ErrorResult(fmt.Sprintf("%q is no action of Terminal's.", in.Action)), nil
	}
	switch {
	case in.Action == "run" && strings.TrimSpace(in.Command) == "":
		return core.ErrorResult("run wants command."), nil
	case in.Action != "run" && in.Action != "list" && in.Window == "":
		return core.ErrorResult(in.Action + " wants window, as run named it (list names them)."), nil
	case in.Action == "type" && in.Text == "":
		return core.ErrorResult("type wants text: the line to type."), nil
	case in.Action == "key" && !slices.Contains(drive.TerminalKeys, in.Key):
		return core.ErrorResult("key wants key: " + strings.Join(drive.TerminalKeys, ", ") + "."), nil
	}
	a := drive.TerminalArgs{Command: in.Command, Window: in.Window, Text: in.Text, Key: in.Key, Lines: in.Lines, Wait: in.Wait}
	var res core.ToolResult
	var h drive.Hello
	var err error
	if op == drive.OpTerminalList {
		var ws []drive.Window
		if h, err = t.link.call(ctx, env, call.ID, op, a, &ws); err == nil {
			res = core.TextResult(windowsText(ws))
		}
	} else {
		var w drive.Window
		if h, err = t.link.call(ctx, env, call.ID, op, a, &w); err == nil {
			res = core.TextResult(windowText(w))
		}
	}
	if err != nil {
		return mark(core.ErrorResult(driveFailed(ctx, err)), h), nil
	}
	return mark(res, h), nil
}

// windowLine says what a window is and how it stands.
func windowLine(w drive.Window) string {
	s := "Window " + w.Window
	if w.Command != "" {
		s += " (" + oneLine(w.Command, 120) + ")"
	}
	switch {
	case w.Gone:
		s += ": closed"
	case w.Busy:
		s += ": running " + strings.Join(w.Programs, ", ")
	default:
		s += ": at its shell's prompt"
	}
	return s
}

func windowText(w drive.Window) string {
	s := windowLine(w)
	if w.Cut {
		s += "\n[lines before these were left out]"
	}
	if w.Text != "" {
		s += "\n" + w.Text
	}
	return s
}

func windowsText(ws []drive.Window) string {
	if len(ws) == 0 {
		return "No window was opened for this session."
	}
	lines := make([]string, len(ws))
	for i, w := range ws {
		lines[i] = windowLine(w)
	}
	return strings.Join(lines, "\n")
}
