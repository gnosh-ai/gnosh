package relay

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gnosh-ai/gnosh/internal/config"
	"github.com/gnosh-ai/gnosh/internal/drive"
)

// This file is the relay's part in driving this machine from the far side
// (spec/DECISIONS.md item 512, internal/drive). gnosh there asks for a link
// in its own OSC (term.DriveAsk), with a name it made up and its own
// process id. Where the person's own gnosh.json lists the far machine in
// driveFrom, the relay asks the person, in a dialog of this machine's own,
// whether to let it now: any process of theirs on the far machine can write
// the request, the far session's own model among them where it may run
// commands there, so their rules there are no gate for it, and the person's
// yes is. It then makes a login of its own with the person's arguments, as
// for a picture (picture.go): a key that asks for a touch asks for it too.
// The login runs drive-link on the far side with the link's ID; what comes
// down it are the far side's requests, which this machine carries out
// (drive.Mac), and what goes up are the answers.

// DriveAccess is what the person's own settings say of a far machine: Allowed
// lets it drive this machine, Hosted lets what comes of that go to a hosted
// model there, and StateDir is where gnosh keeps its state here, under which
// the far machine's browser has its profile. Why says why it is not
// allowed, for a notice.
type DriveAccess struct {
	Allowed, Hosted bool
	StateDir, Home  string
	Why             string
}

// driveAccess reads the person's own driveFrom for host, when the far side
// first asks: plain ssh, and gnosh ssh with nothing asked of it, read no
// settings.
func driveAccess(host string) DriveAccess {
	home, err := os.UserHomeDir()
	if err != nil {
		return DriveAccess{Why: "the home folder is not known: " + err.Error()}
	}
	cfg, _, err := config.Load(config.Inputs{FS: config.OS{}, Environ: os.Environ(), Home: home, Cwd: home})
	if err != nil || cfg == nil {
		return DriveAccess{Why: "gnosh's settings could not be read"}
	}
	a := DriveAccess{StateDir: cfg.Paths.StateDir, Home: home}
	names := make([]string, 0, len(cfg.Options.DriveFrom))
	for _, it := range cfg.Options.DriveFrom {
		names = append(names, it.V)
	}
	a.Allowed, a.Hosted = DriveFrom(names, host)
	if !a.Allowed {
		a.Why = host + ` asked to drive this machine's browser and Terminal windows. To let it, add "` + bareHost(host) + `" to driveFrom in ` + filepath.Join(cfg.Paths.ConfigDir, "gnosh.json") + ` (gnosh's README: "Driving your own machine").`
	}
	return a
}

// DriveFrom reports whether driveFrom's names let the far machine host
// drive this one, and whether they hold the word "hosted". host is the
// destination as the person's arguments name it: a name matches it, or the
// host after its user ("crush@ai2"), in any letter case.
func DriveFrom(names []string, host string) (allowed, hosted bool) {
	bare := bareHost(host)
	for _, n := range names {
		switch {
		case strings.EqualFold(n, "hosted"):
			hosted = true
		case strings.EqualFold(n, host) || strings.EqualFold(n, bare):
			allowed = true
		}
	}
	return allowed, hosted
}

// bareHost is host without the user before an @.
func bareHost(host string) string {
	if i := strings.LastIndexByte(host, '@'); i >= 0 {
		return host[i+1:]
	}
	return host
}

// Limits on links: how many may be open at once, how long one may go
// without a request before it is ended, and how long the login is given to
// come up (a touch takes time).
const (
	mostLinks = 4
	linkIdle  = 30 * time.Minute
	linkCome  = 2 * time.Minute
)

// driver opens the links the far side asks for and serves them, one Mac
// for them all.
type driver struct {
	o      Options
	path   string // ssh
	host   string // the far machine, as the person's arguments name it
	access func(host string) DriveAccess
	newMac func(host string, a DriveAccess) *drive.Mac

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	mac     *drive.Mac
	links   map[string]bool // the names whose links are open, or opening
	asking  bool            // a request is being looked at
	refused bool            // the person was told the far machine is not let in
	full    bool            // the person was told no more links are taken
	quiet   time.Time       // until when requests are let go, after a no
	dropped bool            // the person was told of a request let go while asked
}

func newDriver(o Options, path, host string) *driver {
	ctx, cancel := context.WithCancel(context.Background())
	return &driver{o: o, path: path, host: host, access: o.DriveAccess, newMac: o.NewMac, ctx: ctx, cancel: cancel, links: map[string]bool{}}
}

// quietAfterNo is how long requests from the far machine are let go after
// the person said no to one: a process there that asks on and on does not
// keep a dialog on their screen.
const quietAfterNo = 2 * time.Minute

// confirm asks the person whether host may open a link now, for the request
// whose code is code, and says what they answered: no, where nothing on this
// machine can ask them.
func (d *driver) confirm(host, code string) bool {
	if d.o.Confirm == nil {
		d.o.notify(host + " asked to drive this machine, and gnosh ssh has no way to ask you here (on Linux it uses zenity): no link was made.")
		return false
	}
	return d.o.Confirm(d.ctx, host+" asks to drive this computer: a browser of its own, and Terminal windows in which it may run any command as you.\n\nRequest "+code+". Allow it only if you just asked gnosh on "+host+" to use your browser or Terminal, and gnosh there shows this very code. It lasts for that one gnosh session.")
}

// confirmWait is how long the person is given to answer, after which the
// answer is no.
const confirmWait = 60 * time.Second

// confirmer is how the relay asks the person a question that only they may
// answer, away from the terminal (whose screen is the far side's): a dialog
// of osascript's on macOS, of zenity's on Linux, Don't Allow the button that
// Return presses; nil where there is none. Yes is "Allow", pressed in time;
// anything else is no. The words go as an argument, never into the script.
func confirmer(goos string, look func(string) (string, error), wait time.Duration) func(ctx context.Context, text string) bool {
	secs := strconv.Itoa(int(wait / time.Second))
	var tool []string
	switch goos {
	case "darwin":
		if p, err := look("osascript"); err == nil {
			tool = []string{p, "-e", "on run argv", "-e",
				`display dialog (item 1 of argv) with title "gnosh ssh" buttons {"Don't Allow", "Allow"} default button "Don't Allow" cancel button "Don't Allow" giving up after ` + secs + ` with icon caution`,
				"-e", "return button returned of result", "-e", "end run"}
		}
	case "linux":
		// (kdialog has no way to make its no the button Return presses.)
		if p, err := look("zenity"); err == nil {
			tool = []string{p, "--question", "--default-cancel", "--title=gnosh ssh", "--ok-label=Allow", "--cancel-label=Don't Allow", "--timeout=" + secs, "--text"}
		}
	}
	if tool == nil {
		return nil
	}
	return func(ctx context.Context, text string) bool {
		ctx, cancel := context.WithTimeout(ctx, wait+10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, tool[0], append(tool[1:], text)...)
		out, err := cmd.Output()
		if goos == "darwin" {
			return err == nil && strings.TrimSpace(string(out)) == "Allow"
		}
		return err == nil
	}
}

// offer hands the driver a request for a link: its name and the process id
// of the gnosh that asked. It is called on the way to the terminal, and
// never waits.
func (d *driver) offer(name string, pid int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctx.Err() != nil || d.links[name] || time.Now().Before(d.quiet) {
		return
	}
	if d.asking {
		// (The person is told, once while they are asked: the request they
		// see may be another process's, and gnosh's own the one let go.)
		if !d.dropped {
			d.dropped = true
			go d.o.notify(d.host + " asked for another link (request " + drive.Code(name) + ") while you were asked about one: it was let go. Allow only the request whose code gnosh there shows you.")
		}
		return
	}
	if len(d.links) >= mostLinks {
		if !d.full {
			d.full = true
			go d.o.notify(d.host + " asked for another link to drive this machine, and " + strconv.Itoa(mostLinks) + " are open already: it was not made.")
		}
		return
	}
	d.asking = true
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		a := d.access(d.host)
		if !a.Allowed {
			d.mu.Lock()
			d.asking = false
			tell := !d.refused
			d.refused = true
			d.mu.Unlock()
			if tell {
				d.o.notify(a.Why)
			}
			return
		}
		// The person's yes, for this link: the far side cannot tell its own
		// request from one any process of the person's there wrote. While
		// they are asked, further requests are let go (asking), and for a
		// while after a no.
		yes := d.confirm(d.host, drive.Code(name))
		d.mu.Lock()
		d.asking, d.dropped = false, false
		if !yes || d.ctx.Err() != nil {
			if !yes {
				d.quiet = time.Now().Add(quietAfterNo)
			}
			d.mu.Unlock()
			return
		}
		if d.mac == nil {
			d.mac = d.newMac(d.host, a)
			if b := d.mac.Browser; b != nil {
				// (Opening its DevTools port is the person's to let too,
				// each time: while it is open any program here can drive the
				// browser, and through it read their files.)
				b.AskPort = func(port int) bool {
					return d.o.Confirm != nil && d.o.Confirm(d.ctx, d.host+" asks to open the DevTools port "+strconv.Itoa(port)+" of its browser here, for your tools.\n\nWhile it is open, any program on this computer can drive that browser, and "+d.host+" can have it read your files through it. Allow it only if you asked for the port.")
				}
			}
		}
		d.links[name] = true
		mac := d.mac
		d.mu.Unlock()
		d.serve(mac, name, pid, a.Hosted)
		d.mu.Lock()
		delete(d.links, name)
		d.full = false
		d.mu.Unlock()
	}()
}

// linkCommand is what the login for a link runs on the far side: gnosh as
// drive-link, for the request named by id and the process pid alone. Which
// gnosh is this machine's to say, never what came through the terminal,
// which anything shown there could have written: the one the installers put
// in the home folder, then the usual places, then the one on the PATH. It
// runs under sh, whatever the far side's own shell is; id and pid are hex
// digits and a number, which end no quote.
func linkCommand(id string, pid int) string {
	run := `exec "$g" ` + drive.LinkWord + ` ` + id + ` ` + strconv.Itoa(pid)
	return `exec /bin/sh -c 'for g in "$HOME/.local/bin/gnosh" /usr/local/bin/gnosh /opt/homebrew/bin/gnosh; do if [ -x "$g" ]; then ` + run + `; fi; done; g=gnosh; ` + run + `'`
}

// serve makes the login for the link name, runs drive-link on the far side
// for the process pid, and carries out what comes down it until it ends, the
// relay ends, drive-link has not begun in linkCome, or it goes linkIdle
// without a request. hosted is the person's word, as the link opens, on
// what it shows going to a hosted model: hello carries it.
func (d *driver) serve(mac *drive.Mac, name string, pid int, hosted bool) {
	go d.o.notify(d.host + " is opening a link to drive this machine: a browser of its own and Terminal windows it opens. It logs in with your key, which may ask for Touch ID.")
	args, _, ok := pictureArgs(d.o.Args, linkCommand(drive.ID(name), pid))
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(d.ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, d.path, args...)
	cmd.Args[0] = d.o.SSH
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var said tail
	cmd.Stderr = &said
	in, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		d.o.notify("The link for " + d.host + " did not start: " + err.Error())
		return
	}
	// The clock: drive-link begins within linkCome, and each request sets
	// it back to linkIdle.
	seen := make(chan struct{}, 1)
	go func() {
		t := time.NewTimer(linkCome)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-seen:
				t.Reset(linkIdle)
			case <-t.C:
				cancel()
				return
			}
		}
	}()
	set := func() {
		select {
		case seen <- struct{}{}:
		default:
		}
	}
	served := false
	handle := func(ctx context.Context, op string, args json.RawMessage) (any, error) {
		set()
		served = true
		if op == drive.OpHello {
			return mac.Hello(hosted), nil
		}
		return mac.Handle(ctx, op, args)
	}
	var why string
	if r, err := drive.Start(out); err == nil {
		set()
		_ = drive.Serve(ctx, r, in, drive.MacSeal(name), handle)
	} else {
		why = err.Error()
	}
	in.Close()
	cancel()
	err = cmd.Wait()
	switch {
	case served:
		d.o.notify(d.host + " stopped driving this machine.")
	case d.ctx.Err() == nil:
		if last := said.last(); last != "" {
			why = last
		}
		if why == "" && err != nil {
			why = err.Error()
		}
		d.o.notify("The link for " + d.host + " did not come up: " + firstOf(why, "drive-link did not begin"))
	}
}

// firstOf is the first of ss that is not empty.
func firstOf(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// finish takes no more requests, ends the links, and closes the browser
// they drove.
func (d *driver) finish() {
	d.mu.Lock()
	d.cancel()
	d.mu.Unlock()
	d.wg.Wait()
	if d.mac != nil {
		d.mac.Shut()
	}
}

// newMac is this machine as the links of the far machine host drive it:
// Apple's Terminal, and a browser in a profile of the far machine's own under
// the state folder.
func newMac(host string, a DriveAccess) *drive.Mac {
	m := &drive.Mac{Terminal: drive.NewTerminal("gnosh · " + bareHost(host))}
	if a.StateDir != "" {
		dir := filepath.Join(a.StateDir, "browser", profileName(bareHost(host)))
		if b := drive.FindBrowser(a.Home, dir, exec.LookPath); b != nil {
			m.Browser = b
		}
	}
	return m
}

// drivable reports whether there is anything on this machine a far side
// could drive: Apple's Terminal, or a browser gnosh knows.
func drivable(home string) bool {
	return drive.NewTerminal("") != nil || drive.FindBrowser(home, "", exec.LookPath) != nil
}

// profileName is host made safe as a folder's name.
func profileName(host string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(host) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	s := strings.Trim(b.String(), ".")
	if s == "" {
		s = "far"
	}
	return s
}
