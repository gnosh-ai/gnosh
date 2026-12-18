package inbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/cli"
	"github.com/gnosh-ai/gnosh/internal/shellquote"
	"github.com/gnosh-ai/gnosh/internal/update"
)

// inboxSince is the first release of gnosh that has the inbox (item 456).
// gnosh inbox pair sends no `gnosh inbox ...` to a machine whose gnosh is
// older, nor to one whose gnosh is no release: to a gnosh without the
// inbox those words are no command but a prompt, which it hands its model
// (the first setup by hand, on 18 December 2026, took that model's answer
// for the key). It is read as internal/update reads a release's version.
const inboxSince = "1.11.0"

// sshOptions are the options every ssh of the inbox's is run with, before
// the host and the command, whatever the person's ssh config says:
//
//	-T, RequestTTY=no                     no terminal on the other machine
//	StrictHostKeyChecking=yes             a machine whose host key this account's ssh
//	                                      does not know already, or whose key changed,
//	                                      is not logged in to: ssh to it by hand first,
//	                                      to see and take its key. The config's
//	                                      accept-new or no would let a machine that
//	                                      stands in for it answer
//	ClearAllForwardings=yes               no port is forwarded either way, and no agent,
//	ForwardAgent=no, ForwardX11=no,       X display or tunnel is lent to the other
//	Tunnel=no                             machine; a forward the config gives the host
//	                                      would also clash with a session of the
//	                                      person's that holds it already
//	ControlMaster=no, ControlPath=none    no connection the person shares is used, and
//	                                      none is made: with the config's ControlMaster
//	                                      auto, the inbox's login would become the
//	                                      master the person's next ssh rides, and that
//	                                      one would run the line's command too
//	RemoteCommand=none                    the command is the inbox's, whatever the
//	                                      config runs there
//	PermitLocalCommand=no                 nothing runs here after the login
//	PreferredAuthentications=publickey,   keys alone: no password is asked for, nor
//	PasswordAuthentication=no,            any other answer typed at a prompt of the
//	KbdInteractiveAuthentication=no,      other machine's
//	NumberOfPasswordPrompts=0
//	ConnectTimeout=15,                    a machine that does not answer, or a
//	ServerAliveInterval=10                connection that died, is given up on
var sshOptions = []string{
	"-T",
	"-o", "RequestTTY=no",
	"-o", "StrictHostKeyChecking=yes",
	"-o", "ClearAllForwardings=yes",
	"-o", "ForwardAgent=no",
	"-o", "ForwardX11=no",
	"-o", "Tunnel=no",
	"-o", "ControlMaster=no",
	"-o", "ControlPath=none",
	"-o", "RemoteCommand=none",
	"-o", "PermitLocalCommand=no",
	"-o", "PreferredAuthentications=publickey",
	"-o", "PasswordAuthentication=no",
	"-o", "KbdInteractiveAuthentication=no",
	"-o", "NumberOfPasswordPrompts=0",
	"-o", "ConnectTimeout=15",
	"-o", "ServerAliveInterval=10",
}

// pairSSH is what ssh is run with for each step of gnosh inbox pair, before
// "--", the host and the command: sshOptions, and otherwise the person's own
// ssh, with their config, keys and agent, so that a key that asks for a
// touch asks for it, as with ssh by hand. The host comes after "--", as
// checkHost took it, and then the command: fixed text and the names
// CheckName took, never a key nor anything a machine printed
// (remoteVersion, remoteInbox). A key goes on standard input.
var pairSSH = sshOptions

// findGnosh is the sh that finds gnosh on the other machine, the start of
// every command gnosh inbox pair runs there: the gnosh on the PATH a login
// without a terminal gets, which often leaves ~/.local/bin out, or else
// ~/.local/bin/gnosh, where a release is put; and when neither is there, a
// line on standard error and exit 127. It is fixed text, and /bin/sh runs
// it whatever the account's login shell is, so that it reads the same
// under zsh, bash or fish. It holds no single quote, so that it stands in
// one pair of them as it is.
const findGnosh = `g=$(command -v gnosh 2>/dev/null); case "$g" in /*) ;; *) g="$HOME/.local/bin/gnosh" ;; esac; if [ ! -f "$g" ] || [ ! -x "$g" ]; then echo "no gnosh: none on the PATH of a login without a terminal, nor at $g" >&2; exit 127; fi`

// remoteVersion is the command that asks the other machine which gnosh it
// has: the path findGnosh found, on a line of its own, and what that gnosh
// --version prints. It is all that goes to a machine before its gnosh is
// known to have the inbox.
var remoteVersion = shellquote.Words([]string{"/bin/sh", "-c", findGnosh + `; printf "%s\n" "$g"; exec "$g" --version`})

// remoteInbox is the command that runs gnosh inbox there with words: fixed
// words, and names that CheckName took.
func remoteInbox(words ...string) string {
	return shellquote.Words(append([]string{"/bin/sh", "-c", findGnosh + `; exec "$g" "$@"`, "gnosh", "inbox"}, words...))
}

// versionRule is what gnosh --version prints (cli.VersionLine): the
// build's time and its commit, then gnosh's name in brackets, with the
// release's version after it when the build is a release.
var versionRule = regexp.MustCompile(`^\S+ \S+ \(gnosh(?: (\S+))?\)$`)

// The two answers of gnosh inbox allow --write (allow, in feature.go), as
// pair reads them from another machine: the file, the key's fingerprint and
// the name.
var (
	allowAdded   = regexp.MustCompile(`^Added to (.+): the key (SHA256:[A-Za-z0-9+/]{43}) may now leave messages here as ([a-z0-9][a-z0-9-]{0,31}), and do nothing else\. Take the line out to let it in no more\.$`)
	allowAlready = regexp.MustCompile(`^(.+) lets the key (SHA256:[A-Za-z0-9+/]{43}) in as ([a-z0-9][a-z0-9-]{0,31}) already: nothing was changed\.$`)
)

// side is one of the two machines gnosh inbox pair sets up: this one, when
// host is "", or the one ssh reaches as host.
type side struct {
	// host is the host as it was given, and name the name the machine is
	// let in under on the other.
	host, name string
	// gnosh and version are what the gnosh there said of itself: the path
	// it was found at and its release. They are only shown.
	gnosh, version string
	// key is its inbox key, and line that key as gnosh inbox key prints it.
	key  PublicKey
	line string
}

// where names the machine in what pair says.
func (s *side) where() string {
	switch {
	case s.host == "":
		return "this machine (" + s.name + ")"
	case s.host == s.name:
		return s.host
	}
	return s.name + " (" + s.host + ")"
}

// pair is `gnosh inbox pair HOST [HOST] [--as NAME] [--name NAME]`: two
// machines set up to send each other messages, this one and the host or
// two hosts, each one's inbox key let in on the other under its name.
//
// It goes in steps, and stops at the first that fails, saying what was
// and was not done. The gnosh on each host says which it is (gnosh
// --version) before anything else is sent there, and one older than
// inboxSince, or no release, is sent nothing more. Then each machine's
// inbox key, which its gnosh makes the first time, is held to be one
// (inboxKey). Then the first machine's key is let in on the second, and the
// second's on the first: on another machine by gnosh inbox allow there,
// with the key on standard input, here as gnosh inbox allow --write lets
// one in. What is there already is said to be so, and left as it is.
func (f *feature) pair(ctx context.Context, c *app.CommandContext) int {
	a, b, err := f.pairSides(c)
	if err != nil {
		return fail(c, "pair", fmt.Errorf("%w; nothing was done", err))
	}
	var path string
	if a.host == "" {
		if c.Dirs.State == "" {
			return fail(c, "pair", errors.New("gnosh's data folder is not known; nothing was done"))
		}
		if path, err = authorizedKeys(c); err != nil {
			return fail(c, "pair", fmt.Errorf("%w; nothing was done", err))
		}
	}

	far := []*side{b}
	if a.host != "" {
		far = []*side{a, b}
	}
	for _, s := range far {
		if err := f.gnoshAt(ctx, s); err != nil {
			return fail(c, "pair", fmt.Errorf("%w. Nothing was changed on any machine: none was asked more than gnosh --version", err))
		}
		fmt.Fprintf(c.Stdout, "%s runs gnosh %s (%s).\n", s.where(), s.version, oneLine(s.gnosh, 200))
	}

	for _, s := range []*side{a, b} {
		if s.host == "" {
			err = f.keyHere(ctx, c, s)
		} else {
			err = f.keyAt(ctx, s)
		}
		if err != nil {
			return fail(c, "pair", fmt.Errorf("%w. Nothing was let in on any machine", err))
		}
	}
	if a.key.Data == b.key.Data {
		return fail(c, "pair", fmt.Errorf("%s and %s have the same inbox key (%s): they are one machine, or share gnosh's data folder, and a machine is not paired with itself. Nothing was let in on any machine", a.where(), b.where(), a.key.Fingerprint()))
	}

	// The line this machine adds, last, is made and held against its file
	// now: what would refuse it here refuses before any machine is changed.
	var line string
	if a.host == "" {
		if line, err = f.keyLine(c, b.name, b.key); err == nil {
			_, err = hasLine(path, line, b.name, b.key)
		}
		if err != nil {
			return fail(c, "pair", fmt.Errorf("this machine would not let %s's inbox key in: %w. Nothing was let in on any machine", b.name, err))
		}
	}

	first, err := f.letIn(ctx, b, a, "", "")
	if err != nil {
		var lost lostError
		if errors.As(err, &lost) {
			return fail(c, "pair", fmt.Errorf("%w. Whether %s let %s's inbox key in is not known: gnosh inbox senders, there, lists the keys it lets in. Nothing else was let in, and %s again finishes the work either way", err, b.where(), a.name, rerun(c)))
		}
		return fail(c, "pair", fmt.Errorf("%w. Nothing was let in on any machine", err))
	}
	fmt.Fprintln(c.Stdout, first.text)
	second, err := f.letIn(ctx, a, b, path, line)
	if err != nil {
		whether := "it does not let " + b.name + "'s in"
		var lost lostError
		if errors.As(err, &lost) {
			whether = "whether it lets " + b.name + "'s in is not known (gnosh inbox senders, there, lists the keys it lets in)"
		}
		return fail(c, "pair", fmt.Errorf("%s lets %s's inbox key in, but on %s %s: %w. Once that is mended, %s again finishes it, and leaves what is done as it is", b.where(), a.name, a.where(), whether, err, rerun(c)))
	}
	fmt.Fprintln(c.Stdout, second.text)

	switch {
	case !first.added && !second.added:
		fmt.Fprintf(c.Stdout, "Nothing was changed: %s and %s were paired already.\n", a.name, b.name)
	case a.host == "":
		fmt.Fprintf(c.Stdout, "%s and %s may now leave messages in each other's inbox: gnosh inbox send %s \"...\" sends one from here.\n", a.name, b.name, b.host)
	default:
		fmt.Fprintf(c.Stdout, "%s and %s may now leave messages in each other's inbox, with gnosh inbox send on either. This machine was let in on neither.\n", a.name, b.name)
	}
	return cli.ExitOK
}

// pairSides reads the command line of gnosh inbox pair: the machines to
// pair and their names. With one host, the first machine is this one,
// named after its own name, and the second the host; with two, the first
// host and the second, each named after its host. --as and --name give
// the first's name and the second's.
func (f *feature) pairSides(c *app.CommandContext) (a, b *side, err error) {
	hosts := c.Invocation.Args
	if len(hosts) == 0 || len(hosts) > 2 {
		return nil, nil, errors.New("give the host to pair this machine with, or two hosts to pair with each other")
	}
	for _, h := range hosts {
		if err := checkHost(h); err != nil {
			return nil, nil, err
		}
	}
	own := ""
	if len(hosts) == 1 {
		if own = f.o.Hostname; own == "" {
			own, _ = os.Hostname()
		}
		a, b = &side{name: nameOf(own)}, &side{host: hosts[0], name: nameOf(hosts[0])}
	} else {
		if hosts[0] == hosts[1] {
			return nil, nil, fmt.Errorf("%s is given twice, and a machine is not paired with itself", hosts[0])
		}
		a, b = &side{host: hosts[0], name: nameOf(hosts[0])}, &side{host: hosts[1], name: nameOf(hosts[1])}
	}
	if as := c.Invocation.As; as != "" {
		if err := CheckName(as); err != nil {
			return nil, nil, fmt.Errorf("--as: %w", err)
		}
		a.name = as
	}
	if name := c.Invocation.PairName; name != "" {
		if err := CheckName(name); err != nil {
			return nil, nil, fmt.Errorf("--name: %w", err)
		}
		b.name = name
	}
	switch {
	case a.name == "" && a.host == "":
		return nil, nil, fmt.Errorf("no name for this machine can be made of its own name (%q): give it one with --as", app.PlainText(clipBytes(own, 80)))
	case a.name == "":
		return nil, nil, fmt.Errorf("no name can be made of the host %s: give it one with --as", a.host)
	case b.name == "":
		return nil, nil, fmt.Errorf("no name can be made of the host %s: give it one with --name", b.host)
	case a.name == b.name:
		return nil, nil, fmt.Errorf("both machines would be named %s: give one of them another name, with --as or --name", a.name)
	}
	return a, b, nil
}

// nameOf makes a sender's name (CheckName) of a machine's own name or of a
// host as ssh takes it: what comes after a user@, the first part of a name
// with dots (studio of studio.local), or an address whole, in small
// letters, with a dash for each run of anything else, 32 at most. It is ""
// when nothing is left.
func nameOf(host string) string {
	if i := strings.LastIndexByte(host, '@'); i >= 0 {
		host = host[i+1:]
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if address, _, _ := strings.Cut(host, "%"); net.ParseIP(address) == nil {
		host, _, _ = strings.Cut(host, ".")
	}
	var b strings.Builder
	for _, r := range strings.ToLower(host) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	name := strings.TrimRight(b.String(), "-")
	if len(name) > 32 {
		name = strings.TrimRight(name[:32], "-")
	}
	if CheckName(name) != nil {
		return ""
	}
	return name
}

// rerun is the command line that runs this pairing again.
func rerun(c *app.CommandContext) string {
	words := append([]string{"gnosh", "inbox", "pair"}, c.Invocation.Args...)
	if c.Invocation.As != "" {
		words = append(words, "--as", c.Invocation.As)
	}
	if c.Invocation.PairName != "" {
		words = append(words, "--name", c.Invocation.PairName)
	}
	return shellquote.Words(words)
}

// gnoshAt asks the gnosh on s.host which gnosh it is, and says what is
// wrong when it has no inbox: then nothing else is sent there.
func (f *feature) gnoshAt(ctx context.Context, s *side) error {
	r, err := f.onHost(ctx, s.host, remoteVersion, "")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return failedThere(s, "asked which gnosh it runs", r)
	}
	path, line, two := strings.Cut(strings.TrimSuffix(r.out, "\n"), "\n")
	m := versionRule.FindStringSubmatch(line)
	if r.long || !two || !strings.HasPrefix(path, "/") || m == nil {
		return fmt.Errorf("%s did not answer as gnosh says its version: it printed %s. A login there that prints something of its own (a shell's startup file that writes to its output) would do that", s.where(), printed(r.out))
	}
	s.gnosh = path
	if m[1] == "" {
		return fmt.Errorf("the gnosh on %s (%s) is no release (%s), so whether it has the inbox cannot be told: install a release there, %s or later, or let the keys in by hand with gnosh inbox allow", s.where(), oneLine(path, 200), oneLine(line, 120), inboxSince)
	}
	v, err := update.ParseVersion(m[1])
	if err != nil {
		return fmt.Errorf("the gnosh on %s (%s) says it is a release that is none (%s)", s.where(), oneLine(path, 200), oneLine(line, 120))
	}
	since, err := update.ParseVersion(inboxSince)
	if err != nil {
		return err
	}
	if v.Compare(since) < 0 {
		return fmt.Errorf("the gnosh on %s (%s) is %s, and the inbox came in %s: update gnosh there first (gnosh update, on %s), and run this again", s.where(), oneLine(path, 200), v, inboxSince, s.host)
	}
	s.version = v.String()
	return nil
}

// keyAt asks the gnosh on s.host for its inbox key, which it makes the
// first time, and holds what came back to be one inbox key.
func (f *feature) keyAt(ctx context.Context, s *side) error {
	r, err := f.onHost(ctx, s.host, remoteInbox("key"), "")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return failedThere(s, "asked for its inbox key", r)
	}
	if r.long {
		return fmt.Errorf("gnosh inbox key printed more than %d bytes on %s, and an inbox key is one short line", maxThere, s.where())
	}
	k, err := inboxKey(r.out)
	if err != nil {
		return fmt.Errorf("what gnosh inbox key printed on %s is no inbox key: %w", s.where(), err)
	}
	s.key, s.line = k, k.Type+" "+k.Data+" "+keyComment
	return nil
}

// keyHere is keyAt for this machine: its inbox key, made the first time,
// held to be one as a key from another machine is.
func (f *feature) keyHere(ctx context.Context, c *app.CommandContext, s *side) error {
	keygen := f.o.Keygen
	if keygen == "" {
		keygen = "ssh-keygen"
	}
	line, _, err := f.box(c.Dirs.State).Key(ctx, keygen)
	if err != nil {
		return fmt.Errorf("this machine's inbox key: %w", err)
	}
	k, err := inboxKey(line)
	if err != nil {
		return fmt.Errorf("this machine's inbox key is no inbox key: %w", err)
	}
	s.key, s.line = k, line
	return nil
}

// letDone is one machine letting the other's key in: what pair says of it,
// and whether a line was added (false when it was there already).
type letDone struct {
	text  string
	added bool
}

// lostError is a step that ssh may have lost after the other machine had
// done it: whether it was done is not known.
type lostError struct{ error }

func (e lostError) Unwrap() error { return e.error }

// letIn lets from's inbox key in on to, as from.name. On this machine it
// adds line, made and held against the file at path before; on another,
// gnosh inbox allow there adds its own, with the key on its standard input.
func (f *feature) letIn(ctx context.Context, to, from *side, path, line string) (letDone, error) {
	if to.host == "" {
		added, err := AddLine(path, line, from.name, from.key)
		if err != nil {
			return letDone{}, err
		}
		return letDone{text: letInText(to, from, path, added), added: added}, nil
	}
	r, err := f.onHost(ctx, to.host, remoteInbox("allow", from.name, "-", "--write"), from.line+"\n")
	if err != nil {
		return letDone{}, err
	}
	if r.code == 255 {
		return letDone{}, lostError{failedThere(to, "asked to let "+from.name+"'s inbox key in", r)}
	}
	if r.code != 0 {
		return letDone{}, failedThere(to, "asked to let "+from.name+"'s inbox key in", r)
	}
	out := strings.TrimSuffix(r.out, "\n")
	var m []string
	added := false
	if m = allowAdded.FindStringSubmatch(out); m != nil {
		added = true
	} else if m = allowAlready.FindStringSubmatch(out); m == nil {
		return letDone{text: fmt.Sprintf("On %s: gnosh inbox allow, asked to let %s's inbox key %s in as %s, ended well and said: %s", to.where(), from.name, from.key.Fingerprint(), from.name, printed(r.out)), added: true}, nil
	}
	if m[2] != from.key.Fingerprint() || m[3] != from.name {
		return letDone{}, fmt.Errorf("%s said it let in the key %s as %s, and the key sent was %s, for %s", to.where(), m[2], m[3], from.key.Fingerprint(), from.name)
	}
	return letDone{text: letInText(to, from, oneLine(m[1], 300), added), added: added}, nil
}

// letInText says that to lets from's key in: by a line added to file now,
// or one there already.
func letInText(to, from *side, file string, added bool) string {
	if !added {
		return fmt.Sprintf("On %s: %s lets %s's inbox key %s in as %s already; nothing was changed.", to.where(), file, from.name, from.key.Fingerprint(), from.name)
	}
	place := "there"
	if to.host == "" {
		place = "here"
	}
	return fmt.Sprintf("On %s: added to %s the line that lets %s's inbox key %s leave messages %s as %s, and do nothing else.", to.where(), file, from.name, from.key.Fingerprint(), place, from.name)
}

// maxThere is the most that is kept of what a command on another machine
// prints on each of its outputs: a version and a key are short lines.
const maxThere = 64 << 10

// there is how a command on another machine ended: what it printed on its
// standard output and its standard error, each kept to maxThere bytes, and
// its exit code, which is ssh's own 255 when ssh could not reach the
// machine or log in to it.
type there struct {
	out, err string
	code     int
	// long says more than maxThere bytes came on standard output.
	long bool
}

// onHost runs command on host with the person's ssh (pairSSH), with stdin
// on its standard input, or nothing when stdin is "", and says how it
// ended. An error is ssh that could not be run, or was stopped.
func (f *feature) onHost(ctx context.Context, host, command, stdin string) (there, error) {
	if err := checkHost(host); err != nil {
		return there{}, err
	}
	ssh := f.o.SSH
	if ssh == "" {
		ssh = "ssh"
	}
	args := append(append(append([]string{}, pairSSH...), "--", host), command)
	cmd := exec.CommandContext(ctx, ssh, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, errOut := &capped{max: maxThere}, &capped{max: maxThere}
	cmd.Stdout, cmd.Stderr = out, errOut
	runErr := cmd.Run()
	r := there{out: out.b.String(), err: errOut.b.String(), long: out.over}
	var exit *exec.ExitError
	switch {
	case runErr == nil:
	case ctx.Err() != nil:
		return r, ctx.Err()
	case errors.As(runErr, &exit) && exit.ExitCode() >= 0:
		r.code = exit.ExitCode()
	default:
		return r, fmt.Errorf("ssh could not be run: %w", runErr)
	}
	return r, nil
}

// failedThere says what went wrong with a step on s that ended with an exit
// code other than zero: ssh's 255, the 127 of findGnosh, or the command's
// own, with what was said on standard error.
func failedThere(s *side, step string, r there) error {
	said := "nothing more was said"
	if words := strings.TrimSuffix(oneLine(r.err, 300), "."); words != "" {
		said = "it said: " + words
	}
	switch r.code {
	case 255:
		return fmt.Errorf("ssh could not reach %s, or did not know its host key, or was not let in with your keys, when %s was %s (gnosh inbox pair logs in as ssh %s does, by key alone, asks for no password, and takes no host key it has not seen: ssh there by hand first to take one); %s", s.where(), s.where(), step, s.host, said)
	case 127:
		return fmt.Errorf("no gnosh was found on %s: none on the PATH a login without a terminal gets there, and none at ~/.local/bin/gnosh, where a release is put. Install gnosh there, or put the folder it is in on that PATH", s.where())
	}
	return fmt.Errorf("%s, %s, ended with exit %d; %s", s.where(), step, r.code, said)
}

// printed is what a machine printed, in one line that does nothing to a
// terminal, or "nothing".
func printed(out string) string {
	if strings.TrimSpace(out) == "" {
		return "nothing"
	}
	return oneLine(out, 200)
}

// capped keeps what is written to it, up to max bytes, and notes that more
// came.
type capped struct {
	b    bytes.Buffer
	max  int
	over bool
}

func (w *capped) Write(p []byte) (int, error) {
	n := len(p)
	if room := w.max - w.b.Len(); n > room {
		w.over = true
		p = p[:max(room, 0)]
	}
	w.b.Write(p)
	return n, nil
}
