package inbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/cli"
)

// takeWait is how long gnosh inbox take waits for a whole message on its
// standard input, and sendWait how long gnosh inbox send waits for one
// piped to it.
const (
	takeWait = 30 * time.Second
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
	// TakeWait stands in for takeWait when not zero.
	TakeWait time.Duration
}

// New is the feature.
func New(o Options) app.Feature {
	f := &feature{o: o}
	return app.Feature{
		Name:     "inbox",
		Built:    []string{string(cli.CmdInbox), "inbox --from", "inbox --write", "inbox --as", "inbox --name"},
		Commands: []app.Command{{Command: cli.CmdInbox, Run: f.command}},
		Session:  f.session,
	}
}

type feature struct{ o Options }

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
	if c.Invocation.From != "" && what != "take" {
		fmt.Fprintln(c.Stderr, "gnosh inbox: --from belongs to take alone")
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
	}
	fmt.Fprintf(c.Stderr, "gnosh inbox: %q is not one of send, take, pair, allow, key, senders\n", app.PlainText(what))
	return cli.ExitFailure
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
	text, err := Listing(f.box(c.Dirs.State), 10)
	if err != nil {
		return fail(c, "", err)
	}
	fmt.Fprint(c.Stdout, text)
	return cli.ExitOK
}

// Listing is the messages of the inbox b as a person reads them: every
// message no session was told yet and the last told ones, oldest first,
// each with whom it came from and when, and its text, indented, with
// whatever would act on a terminal written as its escape.
func Listing(b *Box, told int) (string, error) {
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
		fmt.Fprintf(&w, "\n%s  from %s%s\n", m.At.Local().Format("Jan 2 15:04:05 MST"), m.From, state)
		for _, line := range strings.Split(strings.TrimRight(m.Text, "\n"), "\n") {
			fmt.Fprintf(&w, "    %s\n", app.PlainText(line))
		}
	}
	if skipped > 0 {
		fmt.Fprintf(&w, "\n%d %s in the inbox's folders %s no message's, and %s not read.\n", skipped, plural(skipped, "file", "files"), plural(skipped, "is", "are"), plural(skipped, "was", "were"))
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
	wait := takeWait
	if f.o.TakeWait > 0 {
		wait = f.o.TakeWait
	}
	text, err := readLimited(c.Stdin, MaxText, wait)
	if err != nil {
		return fail(c, "take", err)
	}
	m, err := f.box(c.Dirs.State).Put(ctx, from, text)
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
		return fail(c, "send", errors.New("this machine has no inbox key yet. gnosh inbox key makes it and prints its public half, and on "+host+", gnosh inbox allow <a name for this machine> '<that public key>' --write lets it in"))
	}
	ssh := f.o.SSH
	if ssh == "" {
		ssh = "ssh"
	}
	// -T: no terminal; BatchMode: no question (a password, a host key
	// not seen before) that nobody may be there to answer; the inbox's key
	// first, and none of the agent's. What runs there is the line's
	// command, whatever is asked for here; gnosh inbox take is asked for,
	// so that a login with no such line says what it was for.
	cmd := exec.CommandContext(ctx, ssh, "-T", "-o", "BatchMode=yes", "-o", "IdentitiesOnly=yes", "-i", b.KeyPath(), "--", host, "gnosh", "inbox", "take")
	cmd.Stdin = strings.NewReader(text)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = c.Stderr
	err := cmd.Run()
	if err == nil {
		fmt.Fprintf(c.Stdout, "Sent to %s's inbox (%d bytes)%s.\n", host, len(text), receipt(out.String()))
		return cli.ExitOK
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 255:
			fmt.Fprintf(c.Stderr, "gnosh inbox send: ssh could not reach %s, or %s did not let this machine's inbox key in. There, gnosh inbox allow <a name for this machine> '<the key gnosh inbox key prints here>' --write lets it in.\n", host, host)
		case 127:
			fmt.Fprintf(c.Stderr, "gnosh inbox send: %s let the key in without the inbox's line (its command), and found no gnosh to run. gnosh inbox allow on %s prints the line that lets the key in for the inbox alone.\n", host, host)
		}
		return max(exit.ExitCode(), cli.ExitFailure)
	}
	return fail(c, "send", err)
}

// receipt is what gnosh inbox take printed, as the end of the line that
// says the message was sent.
func receipt(out string) string {
	id, ok := strings.CutPrefix(strings.TrimSpace(out), "taken ")
	if !ok || !idRule.MatchString(id) {
		return ""
	}
	return ", kept there as " + id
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
		data, err := readLimited(c.Stdin, 16<<10, sendWait)
		if err != nil {
			return fail(c, "allow", err)
		}
		keyText = data
	case len(args) == 2 && !strings.Contains(args[1], " "):
		if data, err := os.ReadFile(args[1]); err == nil {
			keyText = string(data)
		}
	}
	k, err := ParsePublicKey(keyText)
	if err != nil {
		return fail(c, "allow", err)
	}
	line, err := f.keyLine(c, name, k)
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
	added, err := AddLine(path, line, name, k)
	if err != nil {
		return fail(c, "allow", err)
	}
	if added {
		fmt.Fprintf(c.Stdout, "Added to %s: the key %s may now leave messages here as %s, and do nothing else. Take the line out to let it in no more.\n", path, k.Fingerprint(), name)
	} else {
		fmt.Fprintf(c.Stdout, "%s lets the key %s in as %s already: nothing was changed.\n", path, k.Fingerprint(), name)
	}
	return cli.ExitOK
}

// keyLine is the line of authorized_keys that lets k leave messages here as
// name (KeyLine): its command runs this program, or the gnosh the options
// name, with gnosh's data folder when that is not where gnosh looks by
// itself. gnosh inbox allow prints it, and it and gnosh inbox pair add it.
func (f *feature) keyLine(c *app.CommandContext, name string, k PublicKey) (string, error) {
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
	return KeyLine(gnosh, data, name, k)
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
	if len(list) == 0 {
		fmt.Fprintf(c.Stdout, "No machine may send to this inbox: no line of %s runs gnosh inbox take. gnosh inbox allow <name> '<its key>' prints the line that lets one in.\n", path)
		return cli.ExitOK
	}
	fmt.Fprintf(c.Stdout, "The machines %s lets send to this inbox:\n", path)
	for _, s := range list {
		fmt.Fprintf(c.Stdout, "  %-16s %s  line %d\n", s.Name, s.Fingerprint, s.Line)
		for _, p := range s.Problems {
			fmt.Fprintf(c.Stdout, "      but %s\n", p)
		}
	}
	return cli.ExitOK
}
