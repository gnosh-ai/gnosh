package inbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/gnosh-ai/gnosh/internal/agent"
	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/cli"
	"github.com/gnosh-ai/gnosh/internal/tools/shelltool"
)

// takeWait is how long gnosh inbox take waits for a whole message on its
// standard input, and sendWait how long gnosh inbox send waits for one
// piped to it.
const (
	takeWait = 10 * time.Second
	sendWait = time.Minute
)

// Options are the feature's options, for tests.
type Options struct {
	// SSH and Keygen are the programs gnosh inbox send and gnosh inbox key
	// run: "ssh" and "ssh-keygen" when empty, looked up on the PATH.
	SSH, Keygen string
	// Gnosh is the path the line gnosh inbox allow prints names; empty
	// means this program's own.
	Gnosh string
	// Hostname is this machine's name, of which gnosh inbox pair makes the
	// name it is let in under; empty means the one the system gives.
	Hostname string
	// Limits stand in for DefaultLimits when not zero.
	Limits Limits
	// Look is how often a session looks at the inbox; zero means
	// lookEvery.
	Look time.Duration
	// TakeWait stands in for takeWait when not zero, and SendWait for
	// sendDeadline.
	TakeWait, SendWait time.Duration
}

// New is the feature.
func New(o Options) app.Feature {
	f := &feature{o: o}
	return app.Feature{
		Name:     "inbox",
		Built:    []string{string(cli.CmdInbox), "inbox --from", "inbox --write", "inbox --as", "inbox --name", "inbox --replace", "inbox --addresses"},
		Commands: []app.Command{{Command: cli.CmdInbox, Run: f.command}},
		Session:  f.session,
		// The inbox's folder, its private key in it: with the key, the
		// model could leave messages in the other machines' inboxes as
		// this machine; with the rest, it could read what a hosted model
		// is not told, or write a message in as another machine's.
		Secrets: func(d app.Dirs) []string {
			if d.State == "" {
				return nil
			}
			return []string{f.box(d.State).Dir}
		},
		// The long messages' copies in the session's folder: a hosted model
		// reads none, since a Read of part of one holds none of its block's
		// tags and its words could not be withheld.
		HostedSecrets: func(d app.Dirs) []string {
			if d.Session == "" {
				return nil
			}
			return []string{filepath.Join(d.Session, copiesDir)}
		},
	}
}

type feature struct {
	o Options
	// roomLeft, in tests, stands in for the room the conversation has left
	// (chat.room).
	roomLeft func() int
	// hostedModel, in tests, stands in for chat.hosted.
	hostedModel func() string
	// busy and tell, in tests, stand in for the agent's State().Busy and
	// Tell (chat.busy, chat.tell).
	busy func() bool
	tell func(agent.Note) error
}

// command is `gnosh inbox [send|take|pair|allow|key|senders]`: the word
// after inbox says which, and the words after it are that one's. A flag
// that belongs to another of them is refused, so that --from is never
// taken anywhere but in take.
func (f *feature) command(ctx context.Context, c *app.CommandContext) int {
	what := ""
	if len(c.Invocation.Args) > 0 {
		what = c.Invocation.Args[0]
		c.Invocation.Args = c.Invocation.Args[1:]
	}
	if c.Invocation.From != "" && what != "take" && what != "clear" {
		fmt.Fprintln(c.Stderr, "gnosh inbox: --from belongs to take and clear alone")
		return cli.ExitFailure
	}
	if c.Invocation.Write && what != "allow" {
		fmt.Fprintln(c.Stderr, "gnosh inbox: --write belongs to allow alone")
		return cli.ExitFailure
	}
	if (c.Invocation.As != "" || c.Invocation.PairName != "") && what != "pair" {
		fmt.Fprintln(c.Stderr, "gnosh inbox: --as and --name belong to pair alone")
		return cli.ExitFailure
	}
	if c.Invocation.Replace && what != "allow" && what != "pair" {
		fmt.Fprintln(c.Stderr, "gnosh inbox: --replace belongs to allow and pair alone")
		return cli.ExitFailure
	}
	if c.Invocation.Addresses != "" && what != "allow" {
		fmt.Fprintln(c.Stderr, "gnosh inbox: --addresses belongs to allow alone")
		return cli.ExitFailure
	}
	if changes(what, c.Invocation.Write) && byModel(c.Getenv) {
		fmt.Fprintf(c.Stderr, "gnosh inbox %s: refused here: gnosh's shell tool runs this (GNOSH=1, AGENT=gnosh), as it runs every command of a model's and every ! line typed in a session. It changes what this machine's sessions are told, or which machines may message it, which only the person does, from a terminal of their own outside gnosh. A model: ask the person to run it there.\n", what)
		return cli.ExitFailure
	}
	switch what {
	case "", "list":
		return f.list(ctx, c)
	case "send":
		return f.send(ctx, c)
	case "take":
		return f.take(ctx, c)
	case "pair":
		return f.pair(ctx, c)
	case "allow":
		return f.allow(ctx, c)
	case "key":
		return f.key(ctx, c)
	case "senders":
		return f.senders(ctx, c)
	case "drop":
		return f.drop(ctx, c)
	case "clear":
		return f.clear(ctx, c)
	case "read":
		return f.read(ctx, c)
	case "trust":
		return f.trust(ctx, c, true)
	case "untrust":
		return f.trust(ctx, c, false)
	}
	fmt.Fprintf(c.Stderr, "gnosh inbox: %q is not one of send, take, pair, allow, key, senders, drop, clear, read, trust, untrust\n", app.PlainText(what))
	return cli.ExitFailure
}

// changes says whether gnosh inbox what changes what this machine's
// sessions are told, or which machines may message it: take, pair, drop,
// clear, read, and allow with --write.
func changes(what string, write bool) bool {
	switch what {
	case "take", "pair", "drop", "clear", "read", "trust", "untrust":
		return true
	case "allow":
		return write
	}
	return false
}

// byModel says whether gnosh's own shell tool runs this gnosh, by the marks
// it sets on every command (shelltool's fixedEnv): a model asked for it.
// sshd's forced command, which runs take, sets none of them, and neither
// does the person's own terminal.
func byModel(getenv func(string) string) bool {
	if getenv == nil {
		getenv = os.Getenv
	}
	return getenv("GNOSH") == "1" || getenv("AGENT") == "gnosh" || getenv("AI_AGENT") == "gnosh"
}

// box is the inbox kept in the data folder dir.
func (f *feature) box(dir string) *Box {
	b := Open(dir)
	if f.o.Limits != (Limits{}) {
		b.Limits = f.o.Limits
	}
	return b
}

// fail prints the command's failure on its standard error and returns the
// exit code for it.
func fail(c *app.CommandContext, command string, err error) int {
	fmt.Fprintf(c.Stderr, "%s: %v\n", strings.TrimSpace("gnosh inbox "+command), err)
	return cli.ExitFailure
}

// noWords refuses the words left after a command that takes none.
func noWords(c *app.CommandContext, command string) bool {
	if len(c.Invocation.Args) == 0 {
		return true
	}
	fail(c, command, fmt.Errorf("it takes no words after it, and %q was given", oneLine(strings.Join(c.Invocation.Args, " "), 80)))
	return false
}

// list is `gnosh inbox`: the messages that came, the newest last.
func (f *feature) list(_ context.Context, c *app.CommandContext) int {
	if c.Dirs.State == "" {
		return fail(c, "", errors.New("gnosh's data folder is not known"))
	}
	if len(c.Invocation.Args) > 0 {
		fmt.Fprintln(c.Stderr, "gnosh inbox: listing the messages takes no words after it")
		return cli.ExitFailure
	}
	// Run by gnosh's shell tool, it says what came and not what it says:
	// what that tool prints goes to the session's model, which may be
	// hosted, and the words are the person's.
	text, err := Listing(f.box(c.Dirs.State), 10, !byModel(c.Getenv))
	if err != nil {
		return fail(c, "", err)
	}
	fmt.Fprint(c.Stdout, text)
	return cli.ExitOK
}

// Listing is the messages of the inbox b as a person reads them: every
// message no session was told yet and the last told ones, oldest first,
// each with whom it came from and when, its id, and, with words, its
// text, indented, with whatever would act on a terminal written as its
// escape. Without words, each says only how long it is.
func Listing(b *Box, told int, words bool) (string, error) {
	all, skipped, err := b.List()
	if err != nil {
		return "", err
	}
	var w strings.Builder
	if len(all) == 0 {
		fmt.Fprintf(&w, "No message has come to this machine's inbox (%s).\n", b.Dir)
	}
	keep, older, fresh := make([]bool, len(all)), 0, 0
	seen := 0
	for i := len(all) - 1; i >= 0; i-- {
		switch {
		case !all[i].Told:
			keep[i] = true
			fresh++
		case seen < told:
			keep[i] = true
			seen++
		default:
			older++
		}
	}
	if len(all) > 0 {
		fmt.Fprintf(&w, "%d %s in this machine's inbox, %d not told to a session yet.", len(all), plural(len(all), "message", "messages"), fresh)
		if older > 0 {
			fmt.Fprintf(&w, " The %d oldest told are not shown; they are in %s.", older, filepath.Join(b.Dir, "read"))
		}
		w.WriteString("\n")
	}
	for i, m := range all {
		if !keep[i] {
			continue
		}
		state := ""
		if !m.Told {
			state = "  (new)"
		}
		fmt.Fprintf(&w, "\n%s  from %s%s  %s\n", m.At.Local().Format("Jan 2 15:04:05 MST"), m.From, state, m.ID)
		if !words {
			fmt.Fprintf(&w, "    (%d bytes)\n", len(m.Text))
			continue
		}
		for _, line := range strings.Split(strings.TrimRight(m.Text, "\n"), "\n") {
			fmt.Fprintf(&w, "    %s\n", shown(line))
		}
	}
	if skipped > 0 {
		fmt.Fprintf(&w, "\n%d %s in the inbox's folders %s no message's, and %s not read.\n", skipped, plural(skipped, "file", "files"), plural(skipped, "is", "are"), plural(skipped, "was", "were"))
	}
	if !words && len(all) > 0 {
		w.WriteString("\nThe messages' words are not shown here: gnosh's shell tool runs this, and what it prints goes to the session's model, which may be hosted. A session tells a model of the person's own machine or network each message as it comes; the person reads them all with gnosh inbox in a terminal of their own, or /inbox in a session.\n")
	}
	return w.String(), nil
}

func plural(n int, one, more string) string {
	if n == 1 {
		return one
	}
	return more
}

// take is `gnosh inbox take --from NAME`, the command a sender's key runs:
// one message from standard input, kept in the inbox. The sender's name is
// what --from says, which the line of its key gave; SSH_ORIGINAL_COMMAND,
// what the sender asked to run, is never read.
func (f *feature) take(ctx context.Context, c *app.CommandContext) int {
	from := c.Invocation.From
	if !noWords(c, "take") {
		return cli.ExitFailure
	}
	if from == "" {
		fmt.Fprintln(c.Stderr, "gnosh inbox take: this login is no inbox key's: the line of a sender's key gives --from <name> (gnosh inbox allow prints that line), and nothing was taken")
		return cli.ExitFailure
	}
	if err := CheckName(from); err != nil {
		return fail(c, "take", err)
	}
	if c.Dirs.State == "" {
		return fail(c, "take", errors.New("gnosh's data folder is not known, so nothing was taken"))
	}
	// Before a byte is read: a place among the takes (one at a time from
	// each machine, takeAtOnce in all), and the sender's counts and room as
	// the names of its files say. A take that is refused ends at once, so
	// that no sender can hold processes open here by sending slowly.
	b := f.box(c.Dirs.State)
	release, err := b.TakePlace(from)
	if err != nil {
		return fail(c, "take", fmt.Errorf("%w; nothing was read", err))
	}
	defer release()
	if err := b.Admit(from); err != nil {
		return fail(c, "take", fmt.Errorf("%w; nothing was read", err))
	}
	wait := takeWait
	if f.o.TakeWait > 0 {
		wait = f.o.TakeWait
	}
	text, err := readLimited(c.Stdin, MaxText, wait)
	if err != nil {
		return fail(c, "take", err)
	}
	m, err := b.Put(ctx, from, text)
	if err != nil {
		return fail(c, "take", fmt.Errorf("%w; the message was not kept", err))
	}
	fmt.Fprintf(c.Stdout, "taken %s\n", m.ID)
	return cli.ExitOK
}

// readLimited reads r to its end, which must come within wait and after no
// more than max bytes.
func readLimited(r io.Reader, max int, wait time.Duration) (string, error) {
	type read struct {
		data []byte
		err  error
	}
	done := make(chan read, 1)
	go func() {
		data, err := io.ReadAll(io.LimitReader(r, int64(max)+1))
		done <- read{data, err}
	}()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case got := <-done:
		if got.err != nil {
			return "", fmt.Errorf("the message could not be read: %w", got.err)
		}
		if len(got.data) > max {
			return "", fmt.Errorf("the message is more than %d bytes (16 KiB), the most one may be", max)
		}
		return string(got.data), nil
	case <-timer.C:
		return "", fmt.Errorf("no whole message came within %s", wait)
	}
}

// send is `gnosh inbox send HOST [message...]`: the message goes to HOST's
// inbox with ssh, logged in with this machine's inbox key.
func (f *feature) send(ctx context.Context, c *app.CommandContext) int {
	args := c.Invocation.Args
	if len(args) == 0 {
		return fail(c, "send", errors.New("name the host to send to"))
	}
	host, words := args[0], args[1:]
	if err := checkHost(host); err != nil {
		return fail(c, "send", err)
	}
	if c.Dirs.State == "" {
		return fail(c, "send", errors.New("gnosh's data folder is not known"))
	}
	var text string
	if len(words) > 0 {
		text = strings.Join(words, " ")
	} else {
		if file, ok := c.Stdin.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
			return fail(c, "send", errors.New("give the message after the host, or pipe it in"))
		}
		var err error
		if text, err = readLimited(c.Stdin, MaxText, sendWait); err != nil {
			return fail(c, "send", err)
		}
	}
	text = Normal(text)
	if err := CheckText(text); err != nil {
		return fail(c, "send", fmt.Errorf("%w; nothing was sent", err))
	}
	b := f.box(c.Dirs.State)
	if !b.HasKey() {
		return fail(c, "send", errors.New("this machine has no inbox key yet: gnosh inbox pair "+host+" sets this machine and "+host+" up to message each other, and nothing was sent"))
	}
	ssh := f.o.SSH
	if ssh == "" {
		ssh = "ssh"
	}
	wait := sendDeadline
	if f.o.SendWait > 0 {
		wait = f.o.SendWait
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	args, err := sendSSH(ctx, ssh, host, b.KeyPath())
	if err != nil {
		return fail(c, "send", fmt.Errorf("%w; nothing was sent", err))
	}
	// What runs there is the line's command, gnosh inbox take, whatever is
	// asked for here; what is asked for is askNothing, so that a login that
	// is no inbox line's runs nothing, and says so.
	cmd := exec.CommandContext(ctx, ssh, append(args, askNothing)...)
	cmd.Stdin = strings.NewReader(text)
	out, said := &capped{max: 4 << 10}, &capped{max: 4 << 10}
	cmd.Stdout, cmd.Stderr = out, said
	cmd.WaitDelay = 2 * time.Second
	runErr := cmd.Run()
	theirs := theirWords(host+" (or ssh)", said.b.String())
	code, ran := exitCode(runErr)
	switch {
	case ctx.Err() != nil:
		return fail(c, "send", fmt.Errorf("ssh did not end within %s, and was stopped: whether %s kept the message is not known%s", wait, host, theirs))
	case !ran:
		return fail(c, "send", fmt.Errorf("ssh could not be run: %v; nothing was sent", runErr))
	case code == 0:
		id, ok := receipt(out.b.String())
		if !ok {
			return fail(c, "send", fmt.Errorf("%s ended well but did not say that it kept the message (no receipt came back from gnosh inbox take), so it may not have: gnosh inbox there lists what came%s", host, theirs))
		}
		// (Bound to the mark of the session whose command this is: a person's
		// own terminal has none, and no session takes its receipt.)
		getenv := c.Getenv
		if getenv == nil {
			getenv = os.Getenv
		}
		proof, ok := b.receiptProof(getenv(shelltool.MarkVar), id)
		if !ok {
			proof = noProof
		}
		fmt.Fprintf(c.Stdout, sentLine, host, len(text), id, proof)
		return cli.ExitOK
	case code == notInbox:
		fmt.Fprintf(c.Stderr, "gnosh inbox send: not delivered: %s let this machine in as an ordinary login, not through an inbox line for its key, and nothing ran there. gnosh inbox pair %s sets the line up.\n", host, host)
	case code == 255:
		fmt.Fprintf(c.Stderr, "gnosh inbox send: not delivered: ssh could not reach %s, or does not know its host key, or %s did not let this machine's inbox key in (gnosh inbox pair %s sets that up)%s.\n", host, host, host, theirs)
	case code == 127:
		fmt.Fprintf(c.Stderr, "gnosh inbox send: not delivered: the line %s lets this machine's key in with runs a gnosh that is not there (gnosh inbox senders, there, says so)%s.\n", host, theirs)
	default:
		fmt.Fprintf(c.Stderr, "gnosh inbox send: %s did not keep the message (exit %d)%s.\n", host, code, theirs)
	}
	return max(code, cli.ExitFailure)
}

// receipt is the name gnosh inbox take gave the message it kept, from what
// it printed: "taken" and the name, and nothing else.
func receipt(out string) (string, bool) {
	id, ok := strings.CutPrefix(strings.TrimSuffix(out, "\n"), "taken ")
	return id, ok && idRule.MatchString(id)
}

// key is `gnosh inbox key`: this machine's key for sending, made the first
// time.
func (f *feature) key(ctx context.Context, c *app.CommandContext) int {
	if !noWords(c, "key") {
		return cli.ExitFailure
	}
	if c.Dirs.State == "" {
		return fail(c, "key", errors.New("gnosh's data folder is not known"))
	}
	keygen := f.o.Keygen
	if keygen == "" {
		keygen = "ssh-keygen"
	}
	b := f.box(c.Dirs.State)
	line, made, err := b.Key(ctx, keygen)
	if err != nil {
		return fail(c, "key", err)
	}
	fmt.Fprintln(c.Stdout, line)
	if made {
		fmt.Fprintf(c.Stderr, "A new key was made for this machine's messages to other inboxes, in %s. On a machine that is to take messages from this one: gnosh inbox allow <a name for this machine> '%s' --write\n", b.KeyPath(), line)
	}
	return cli.ExitOK
}

// allow is `gnosh inbox allow NAME KEY... [--write]`: the line that lets
// the key leave messages here as NAME, printed or added.
func (f *feature) allow(_ context.Context, c *app.CommandContext) int {
	args := c.Invocation.Args
	if len(args) < 2 {
		return fail(c, "allow", errors.New("give a name for the machine and its public key"))
	}
	name := args[0]
	if err := CheckName(name); err != nil {
		return fail(c, "allow", err)
	}
	keyText := strings.Join(args[1:], " ")
	switch {
	case len(args) == 2 && args[1] == "-":
		data, err := readLimited(c.Stdin, maxKeyFile, sendWait)
		if err != nil {
			return fail(c, "allow", err)
		}
		keyText = data
	case len(args) == 2 && !strings.Contains(args[1], " "):
		data, err := readKeyFile(args[1])
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fail(c, "allow", err)
		}
		if err == nil {
			keyText = data
		}
	}
	k, err := ParsePublicKey(keyText)
	if err != nil {
		return fail(c, "allow", err)
	}
	line, err := f.keyLine(c, name, c.Invocation.Addresses, k)
	if err != nil {
		return fail(c, "allow", err)
	}
	if !c.Invocation.Write {
		fmt.Fprintln(c.Stdout, line)
		fmt.Fprintf(c.Stderr, "This line, at the end of ~/.ssh/authorized_keys, lets the key %s leave messages here as %s, and do nothing else. --write adds it.\n", k.Fingerprint(), name)
		return cli.ExitOK
	}
	path, err := authorizedKeys(c)
	if err != nil {
		return fail(c, "allow", err)
	}
	added, removed := false, 0
	if c.Invocation.Replace {
		removed, added, err = ReplaceLine(path, line, name, k)
	} else {
		added, err = AddLine(path, line, name, k)
	}
	if err != nil {
		return fail(c, "allow", err)
	}
	if added {
		fmt.Fprintf(c.Stdout, "Added to %s: the key %s may now leave messages here as %s, and do nothing else. Take the line out to let it in no more.\n", path, k.Fingerprint(), name)
		if removed > 0 {
			fmt.Fprintf(c.Stdout, "It took the place of %d %s that let %s or this key in before.\n", removed, plural(removed, "line", "lines"), name)
		}
	} else {
		fmt.Fprintf(c.Stdout, "%s lets the key %s in as %s already: nothing was changed.\n", path, k.Fingerprint(), name)
	}
	return cli.ExitOK
}

// maxKeyFile is the most of a public key's file, or standard input, that
// gnosh inbox allow reads: a .pub file is a line.
const maxKeyFile = 16 << 10

// readKeyFile reads a public key's file, a plain file of maxKeyFile bytes
// at most: not a device such as /dev/zero, which would never end.
func readKeyFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxKeyFile {
		return "", fmt.Errorf("%s is no public key's file: a plain file of a line, %d KiB at most", oneLine(path, 200), maxKeyFile>>10)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxKeyFile+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxKeyFile {
		return "", fmt.Errorf("%s is more than %d KiB, and no public key's file", oneLine(path, 200), maxKeyFile>>10)
	}
	return string(data), nil
}

// keyLine is the line of authorized_keys that lets k leave messages here as
// name (KeyLineFrom): its command runs this program, or the gnosh the options
// name, with gnosh's data folder when that is not where gnosh looks by
// itself. gnosh inbox allow prints it, and it and gnosh inbox pair add it.
func (f *feature) keyLine(c *app.CommandContext, name, addresses string, k PublicKey) (string, error) {
	gnosh := f.o.Gnosh
	if gnosh == "" {
		var err error
		if gnosh, err = os.Executable(); err != nil {
			return "", fmt.Errorf("this program's path is not known: %w", err)
		}
	}
	data := ""
	if c.Dirs.Home != "" && filepath.Clean(c.Dirs.State) != filepath.Join(c.Dirs.Home, ".local", "share", "gnosh") {
		data = c.Dirs.State
	}
	return KeyLineFrom(gnosh, data, name, addresses, k)
}

// authorizedKeys is the path of the person's ~/.ssh/authorized_keys.
func authorizedKeys(c *app.CommandContext) (string, error) {
	if c.Dirs.Home == "" {
		return "", errors.New("the home folder is not known")
	}
	return filepath.Join(c.Dirs.Home, ".ssh", "authorized_keys"), nil
}

// senders is `gnosh inbox senders`: the machines let in to send here.
func (f *feature) senders(_ context.Context, c *app.CommandContext) int {
	if !noWords(c, "senders") {
		return cli.ExitFailure
	}
	path, err := authorizedKeys(c)
	if err != nil {
		return fail(c, "senders", err)
	}
	list, err := Senders(path)
	if err != nil {
		return fail(c, "senders", err)
	}
	// sshd reads more than this file in some setups, and gnosh cannot.
	const elsewhere = "gnosh reads ~/.ssh/authorized_keys alone: a key in ~/.ssh/authorized_keys2, in another file sshd_config's AuthorizedKeysFile names, or given by its AuthorizedKeysCommand is not listed here, and sshd may let it in all the same."
	if len(list) == 0 {
		fmt.Fprintf(c.Stdout, "No machine may send to this inbox: no line of %s runs gnosh inbox take. gnosh inbox pair <host> sets one up.\n%s\n", path, elsewhere)
		return cli.ExitOK
	}
	fmt.Fprintf(c.Stdout, "The machines %s lets send to this inbox:\n", path)
	var trusted []string
	if c.Dirs.State != "" {
		if trusted, err = f.box(c.Dirs.State).Trusted(); err != nil {
			fmt.Fprintf(c.Stdout, "  (%s: every machine is taken as not trusted)\n", oneLine(err.Error(), 300))
		}
	}
	for _, s := range list {
		trust := ""
		if slices.Contains(trusted, s.Name) {
			trust = "  trusted: its messages start no inbox hold"
		}
		fmt.Fprintf(c.Stdout, "  %-16s %s  line %d%s\n", s.Name, s.Fingerprint, s.Line, trust)
		problems := s.Problems
		// A line is the inbox's own only as this gnosh writes it, byte for
		// byte: what else it holds is said above, and a line that differs
		// in no way named there names another gnosh or data folder.
		if want, err := f.keyLine(c, s.Name, s.From, s.Key); err == nil && want != s.Text && len(problems) == 0 {
			problems = append(problems, "it is not the line this gnosh writes for it ("+oneLine(want, 300)+")")
		}
		for _, p := range problems {
			fmt.Fprintf(c.Stdout, "      but %s\n", p)
		}
	}
	fmt.Fprintln(c.Stdout, elsewhere)
	return cli.ExitOK
}

// trust is `gnosh inbox trust NAME` and `gnosh inbox untrust NAME`: the
// machine put on the list of those whose messages start no inbox hold
// here, or taken off it (trust.go).
func (f *feature) trust(ctx context.Context, c *app.CommandContext, trusted bool) int {
	what := map[bool]string{true: "trust", false: "untrust"}[trusted]
	if len(c.Invocation.Args) != 1 {
		return fail(c, what, errors.New("name one machine, as gnosh inbox senders lists it"))
	}
	if c.Dirs.State == "" {
		return fail(c, what, errors.New("gnosh's data folder is not known"))
	}
	name := c.Invocation.Args[0]
	changed, err := f.box(c.Dirs.State).SetTrusted(ctx, name, trusted)
	switch {
	case err != nil:
		return fail(c, what, err)
	case !changed && trusted:
		fmt.Fprintf(c.Stdout, "%s is trusted already: nothing was changed.\n", name)
	case !changed:
		fmt.Fprintf(c.Stdout, "%s is not trusted: nothing was changed.\n", name)
	case trusted:
		fmt.Fprintf(c.Stdout, "Trusted %s: its messages hold no session here, those told already included, so one told only them goes on in its own permission mode. A prompt injection on %s can then act here as this session may. gnosh inbox untrust %s takes it back.\n", name, name, name)
	default:
		fmt.Fprintf(c.Stdout, "%s is no longer trusted: a session told its messages asks you before every change until you type, and work begun under them to its end.\n", name)
	}
	return cli.ExitOK
}

// drop is `gnosh inbox drop ID...`: those messages taken out of the inbox,
// told or not.
func (f *feature) drop(ctx context.Context, c *app.CommandContext) int {
	if len(c.Invocation.Args) == 0 {
		return fail(c, "drop", errors.New("name the messages to take out, as gnosh inbox lists them"))
	}
	if c.Dirs.State == "" {
		return fail(c, "drop", errors.New("gnosh's data folder is not known"))
	}
	b := f.box(c.Dirs.State)
	for _, id := range c.Invocation.Args {
		if err := b.Drop(ctx, id); err != nil {
			return fail(c, "drop", err)
		}
		fmt.Fprintf(c.Stdout, "Took %s out of the inbox.\n", id)
	}
	return cli.ExitOK
}

// clear is `gnosh inbox clear [--from NAME]`: every message taken out of
// the inbox, or every one from that machine.
func (f *feature) clear(ctx context.Context, c *app.CommandContext) int {
	if !noWords(c, "clear") {
		return cli.ExitFailure
	}
	if c.Dirs.State == "" {
		return fail(c, "clear", errors.New("gnosh's data folder is not known"))
	}
	from := c.Invocation.From
	n, err := f.box(c.Dirs.State).Clear(ctx, from)
	if err != nil {
		return fail(c, "clear", fmt.Errorf("%w (%d taken out before it)", err, n))
	}
	whose := ""
	if from != "" {
		whose = " from " + from
	}
	fmt.Fprintf(c.Stdout, "Took %d %s%s out of the inbox.\n", n, plural(n, "message", "messages"), whose)
	return cli.ExitOK
}

// read is `gnosh inbox read`: every message no session was told yet marked
// as told, so that none is told it.
func (f *feature) read(ctx context.Context, c *app.CommandContext) int {
	if !noWords(c, "read") {
		return cli.ExitFailure
	}
	if c.Dirs.State == "" {
		return fail(c, "read", errors.New("gnosh's data folder is not known"))
	}
	n, err := f.box(c.Dirs.State).ReadAll(ctx)
	if err != nil {
		return fail(c, "read", err)
	}
	fmt.Fprintf(c.Stdout, "Marked %d %s as read: a session that starts from now on is not told %s, while one that runs now may still tell what it found. gnosh inbox clear takes messages out for every session.\n", n, plural(n, "message", "messages"), plural(n, "it", "them"))
	return cli.ExitOK
}
