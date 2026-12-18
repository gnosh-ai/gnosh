package inbox

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/shellquote"
)

// KeyPath is where this machine's key for sending to other inboxes is
// kept, and its public half beside it with ".pub".
func (b *Box) KeyPath() string { return filepath.Join(b.Dir, "key") }

// keyComment is the comment the key is made with.
const keyComment = "gnosh-inbox"

// Key returns this machine's key for sending, as one line of a .pub file,
// and makes it first when there is none (made reports that it was made
// now): an Ed25519 key with no passphrase, of its own, which only gnosh
// inbox send uses. keygen is the program that makes it, ssh-keygen.
func (b *Box) Key(ctx context.Context, keygen string) (line string, made bool, err error) {
	if err := b.ready(); err != nil {
		return "", false, err
	}
	private := b.KeyPath()
	if _, err := os.Lstat(private); errors.Is(err, fs.ErrNotExist) {
		cmd := exec.CommandContext(ctx, keygen, "-q", "-t", "ed25519", "-N", "", "-C", keyComment, "-f", private)
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Run(); err != nil {
			os.Remove(private)
			os.Remove(private + ".pub")
			return "", false, fmt.Errorf("the key could not be made with %s: %v: %s", keygen, err, strings.TrimSpace(out.String()))
		}
		made = true
	} else if err != nil {
		return "", false, err
	}
	info, err := os.Lstat(private)
	if err != nil {
		return "", false, err
	}
	if !info.Mode().IsRegular() || !mine(info) {
		return "", false, fmt.Errorf("%s is not a plain file of this account's, so it is not used as the inbox's key", private)
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(private, 0o600); err != nil {
			return "", false, err
		}
	}
	data, err := os.ReadFile(private + ".pub")
	if err != nil {
		return "", false, fmt.Errorf("the public half of the inbox's key could not be read: %w", err)
	}
	k, err := ParsePublicKey(string(data))
	if err != nil {
		return "", false, fmt.Errorf("%s.pub: %w", private, err)
	}
	return k.Type + " " + k.Data + " " + keyComment, made, nil
}

// HasKey reports whether this machine has its key for sending.
func (b *Box) HasKey() bool {
	info, err := os.Lstat(b.KeyPath())
	return err == nil && info.Mode().IsRegular()
}

// PublicKey is an ssh public key, as an authorized_keys line or a .pub
// file holds it.
type PublicKey struct {
	// Type is its type, as ssh-ed25519, and Data its base64.
	Type, Data string
	blob       []byte
}

// keyTypes are the types of key an inbox lets in.
var keyTypes = []string{
	"ssh-ed25519", "sk-ssh-ed25519@openssh.com",
	"ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521", "sk-ecdsa-sha2-nistp256@openssh.com",
	"ssh-rsa",
}

// ParsePublicKey reads a public key: its type, its base64 and maybe a
// comment, as gnosh inbox key prints it and a .pub file holds it. Options
// before it, more than one key, and characters that would act on a
// terminal are refused, so that nothing but the key itself can come into a
// line made of it.
func ParsePublicKey(text string) (PublicKey, error) {
	text = strings.TrimSpace(text)
	for _, r := range text {
		if app.ActsOnTerminal(r) || r == '\n' {
			return PublicKey{}, errors.New("a public key is one line, with no control characters")
		}
	}
	fields := strings.Fields(text)
	if len(fields) < 2 {
		return PublicKey{}, errors.New("a public key is its type and its base64, as a .pub file holds it (ssh-ed25519 AAAA...)")
	}
	if !slices.Contains(keyTypes, fields[0]) {
		if strings.ContainsAny(fields[0], `=,"`) {
			return PublicKey{}, fmt.Errorf("the key begins with options (%s): give the public key alone, as gnosh inbox key prints it", oneLine(fields[0], 60))
		}
		return PublicKey{}, fmt.Errorf("%s is not a type of key the inbox takes (%s)", oneLine(fields[0], 60), strings.Join(keyTypes, ", "))
	}
	blob, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil {
		return PublicKey{}, fmt.Errorf("the key's base64 does not read: %v", err)
	}
	if len(blob) < 4 {
		return PublicKey{}, errors.New("the key is too short to be one")
	}
	n := binary.BigEndian.Uint32(blob)
	if uint64(n) > uint64(len(blob)-4) || string(blob[4:4+n]) != fields[0] {
		return PublicKey{}, fmt.Errorf("the key's base64 does not hold a key of the type %s", fields[0])
	}
	return PublicKey{Type: fields[0], Data: fields[1], blob: blob}, nil
}

// Fingerprint is the key's SHA-256 fingerprint, as ssh-keygen -l writes
// it.
func (k PublicKey) Fingerprint() string {
	sum := sha256.Sum256(k.blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// lineComment is the comment of the line that lets the sender name in.
func lineComment(name string) string { return "gnosh-inbox-from-" + name }

// KeyLine is the authorized_keys line that lets k leave messages here as
// the machine name, and do nothing else: restrict takes away the terminal
// and every forwarding, and command= runs gnosh inbox take --from name in
// place of whatever the sender asks for. gnosh is this program's path, and
// dataDir, when it is not "", the data folder the command is to use, for
// one that is not where gnosh looks by itself.
func KeyLine(gnosh, dataDir, name string, k PublicKey) (string, error) {
	return KeyLineFrom(gnosh, dataDir, name, "", k)
}

// KeyLineFrom is KeyLine for a key that may come only from the addresses
// given (sshd's from= option: patterns of addresses and host names, CIDR
// ranges, and ! for a pattern refused), or from anywhere when addresses is
// "". CheckAddresses holds them first.
func KeyLineFrom(gnosh, dataDir, name, addresses string, k PublicKey) (string, error) {
	if err := CheckName(name); err != nil {
		return "", err
	}
	if !filepath.IsAbs(gnosh) {
		return "", fmt.Errorf("gnosh's path %q is not absolute", gnosh)
	}
	from := ""
	if addresses != "" {
		if err := CheckAddresses(addresses); err != nil {
			return "", err
		}
		from = `from="` + addresses + `",`
	}
	command := shellquote.Word(gnosh) + " inbox take --from " + name
	if dataDir != "" {
		command = "/usr/bin/env GNOSH_DATA_DIR=" + shellquote.Word(dataDir) + " " + command
	}
	for _, r := range command {
		if r == '"' || r == '\\' || app.ActsOnTerminal(r) || r == '\n' || r == '\t' {
			return "", fmt.Errorf("the command %s holds a quote, a backslash or a control character, which an authorized_keys line cannot carry: run it from gnosh at a plain path", oneLine(command, 200))
		}
	}
	return `restrict,` + from + `command="` + command + `" ` + k.Type + " " + k.Data + " " + lineComment(name), nil
}

// addressRule is one pattern of a from= list as gnosh writes one: an
// address or a host name, with * and ? for any characters, or a CIDR range,
// and ! before it for one refused.
var addressRule = regexp.MustCompile(`^!?[A-Za-z0-9.:*?-]+(/[0-9]{1,3})?$`)

// CheckAddresses says what is wrong with addresses as the places a key may
// come from (a from= list), or nil: patterns joined by commas, each an
// address, a host name or a CIDR range, * and ? for any characters, ! for
// one refused, and nothing a line of authorized_keys could read otherwise.
func CheckAddresses(addresses string) error {
	if addresses == "" || len(addresses) > 512 {
		return fmt.Errorf("%q is no list of addresses: give one to a few addresses, host names or ranges (10.0.0.0/8), joined by commas", app.PlainText(clipBytes(addresses, 80)))
	}
	for _, p := range strings.Split(addresses, ",") {
		ok := addressRule.MatchString(p)
		if ok && strings.Contains(p, "/") {
			_, err := netip.ParsePrefix(strings.TrimPrefix(p, "!"))
			ok = err == nil
		}
		if !ok {
			return fmt.Errorf("%q is no address, host name or range (10.0.0.0/8) a key may come from", app.PlainText(clipBytes(p, 80)))
		}
	}
	return nil
}

// authLine is a line of authorized_keys, taken apart.
type authLine struct {
	// n is the line's number, from 1, and text the line.
	n    int
	text string
	// options are its options as they were written, each a word.
	options []string
	key     PublicKey
	// command is the command its command= option names, unquoted, from
	// its from= option, unquoted, and sender the name gnosh inbox take
	// --from gives in the command, if it is such a line. commands counts
	// its command= options: sshd lets no key in by a line with two.
	command, from, sender string
	commands              int
}

// restricted reports whether the line has the option restrict.
func (l authLine) restricted() bool {
	return slices.ContainsFunc(l.options, func(o string) bool { return strings.EqualFold(o, "restrict") })
}

// takeRule finds the sender in a command that runs gnosh inbox take,
// wherever it stands in the command: a line whose command runs more after
// it (take; touch x) is a sender's line too, and is listed with what is
// wrong with it.
var takeRule = regexp.MustCompile(`(?:^|\s)inbox take --from ([a-z0-9][a-z0-9-]{0,31})(?:[^a-z0-9-]|$)`)

// parseAuthLine takes a line of authorized_keys apart, as sshd reads one
// (sshkey_advance_past_options, opt_dequote): the key first when the line
// begins with a key's type, ended by a blank or a tab; else options first,
// up to the first blank or tab outside double quotes, where \" is a quote
// that neither opens nor closes, inside quotes or out; then the key and a
// comment. A line that is blank, a comment, has a quote left open, or is
// no key line of a type the inbox knows gives false.
func parseAuthLine(n int, text string) (authLine, bool) {
	line := strings.TrimSpace(text)
	if line == "" || strings.HasPrefix(line, "#") {
		return authLine{}, false
	}
	l := authLine{n: n, text: line}
	rest := line
	first := rest
	if i := strings.IndexAny(rest, " \t"); i >= 0 {
		first = rest[:i]
	}
	if !slices.Contains(keyTypes, first) {
		end, quoted := 0, false
		for end < len(rest) && (quoted || rest[end] != ' ' && rest[end] != '\t') {
			if rest[end] == '\\' && end+1 < len(rest) && rest[end+1] == '"' {
				end += 2
				continue
			}
			if rest[end] == '"' {
				quoted = !quoted
			}
			end++
		}
		if quoted {
			return authLine{}, false
		}
		l.options = splitOptions(rest[:end])
		rest = strings.TrimLeft(rest[end:], " \t")
	}
	fields := strings.Fields(rest)
	if len(fields) < 2 {
		return authLine{}, false
	}
	k, err := ParsePublicKey(fields[0] + " " + fields[1])
	if err != nil {
		return authLine{}, false
	}
	l.key = k
	for _, o := range l.options {
		name, value, ok := strings.Cut(o, "=")
		switch {
		case ok && strings.EqualFold(name, "command"):
			l.commands++
			l.command = unquote(value)
		case ok && strings.EqualFold(name, "from"):
			l.from = unquote(value)
		}
	}
	if l.commands == 1 {
		if m := takeRule.FindStringSubmatch(l.command); m != nil {
			l.sender = m[1]
		}
	}
	return l, true
}

// splitOptions splits an options field at the commas outside double
// quotes, where \" is a quote that neither opens nor closes.
func splitOptions(s string) []string {
	var out []string
	start, quoted := 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s) && s[i+1] == '"':
			i++
		case c == '"':
			quoted = !quoted
		case c == ',' && !quoted:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// unquote is an option's value without its double quotes, with \" read
// as a quote and every other backslash as itself, as sshd reads it.
func unquote(v string) string {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		v = v[1 : len(v)-1]
	}
	return strings.ReplaceAll(v, `\"`, `"`)
}

// loosening are the options of an authorized_keys line that give a key
// more than restrict leaves it, each with what it gives, as sshd reads
// them (auth-options.c): a line with any of these is no inbox line.
var loosening = map[string]string{
	"pty":               "a terminal (pty)",
	"port-forwarding":   "ports forwarded (port-forwarding)",
	"agent-forwarding":  "the agent of the machine that sends (agent-forwarding)",
	"x11-forwarding":    "an X display (x11-forwarding)",
	"user-rc":           "~/.ssh/rc run first (user-rc)",
	"permitopen":        "ports forwarded (permitopen)",
	"permitlisten":      "ports listened on (permitlisten)",
	"environment":       "variables of its own in the command's environment (environment)",
	"tunnel":            "a tunnel (tunnel)",
	"cert-authority":    "any certificate it signs taken for a key of its own (cert-authority)",
	"principals":        "certificates of the names given (principals)",
	"no-touch-required": "its touch not asked for (no-touch-required)",
}

// inboxCommand reports whether command is what KeyLine writes for the
// sender name: this program's path, maybe after GNOSH_DATA_DIR, and gnosh
// inbox take --from name, with nothing before or after it.
func inboxCommand(command, name string) bool {
	words, err := shellquote.Split(command)
	if err != nil || shellquote.Words(words) != command {
		return false
	}
	if len(words) == 7 && words[0] == "/usr/bin/env" && strings.HasPrefix(words[1], "GNOSH_DATA_DIR=") {
		words = words[2:]
	}
	return len(words) == 5 && filepath.IsAbs(words[0]) && slices.Equal(words[1:], []string{"inbox", "take", "--from", name})
}

// problems says what is wrong with the line l of a sender as a line of
// the inbox's, whose key earlier holds first (0 when no earlier line holds
// it): anything that lets its key do more than leave a message, or keeps
// sshd from using the line.
func (l authLine) problems(earlier int) []string {
	var out []string
	if earlier > 0 {
		out = append(out, fmt.Sprintf("line %d holds the same key first, and sshd lets the key in by that line, not this one", earlier))
	}
	if !l.restricted() {
		out = append(out, "it has no restrict option, so the key may also forward ports and have a terminal")
	}
	for _, o := range l.options {
		name, _, _ := strings.Cut(o, "=")
		if what, ok := loosening[strings.ToLower(name)]; ok {
			out = append(out, "it gives the key "+what)
		}
	}
	if !inboxCommand(l.command, l.sender) {
		out = append(out, "its command runs more than gnosh inbox take: "+oneLine(l.command, 200))
	}
	return out
}

// readAuthLines reads the key lines of the authorized_keys file at path. A
// file that is not there holds none.
func readAuthLines(path string) ([]authLine, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []authLine
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for n := 1; sc.Scan(); n++ {
		if l, ok := parseAuthLine(n, sc.Text()); ok {
			out = append(out, l)
		}
	}
	return out, sc.Err()
}

// AddLine puts line, which lets k in as the sender name, at the end of the
// authorized_keys file at path, unless it is there already (added is then
// false). It refuses when another line holds the same key: sshd takes the
// first line of a key, so a second would never be used, and a key that
// opens a login is no key for the inbox. The folder is made, 0700, and the
// file 0600, when they are not there; a file that is a link is not written
// through.
func AddLine(path, line, name string, k PublicKey) (added bool, err error) {
	present, err := hasLine(path, line, name, k)
	if err != nil || present {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|noFollow, 0o600)
	if err != nil {
		return false, fmt.Errorf("%s could not be opened to add the line (a link is not written through): %w", path, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("%s is not a plain file", path)
	}
	text := line + "\n"
	if info.Size() > 0 {
		last := make([]byte, 1)
		if r, err := os.Open(path); err == nil {
			if _, err := r.ReadAt(last, info.Size()-1); err == nil && last[0] != '\n' {
				text = "\n" + text
			}
			r.Close()
		}
	}
	if _, err := f.WriteString(text); err != nil {
		return false, err
	}
	return true, f.Sync()
}

// hasLine reports whether the authorized_keys file at path holds line
// already, and refuses as AddLine does when another line holds its key. It
// writes nothing: AddLine asks it first, and gnosh inbox pair asks it
// before any machine is changed, for the line it will add here last.
func hasLine(path, line, name string, k PublicKey) (bool, error) {
	lines, err := readAuthLines(path)
	if err != nil {
		return false, err
	}
	for _, l := range lines {
		same := l.key.Type == k.Type && l.key.Data == k.Data
		switch {
		case same && l.text == line:
			return true, nil
		case same && l.sender != "":
			return false, fmt.Errorf("line %d of %s already lets this key in as %s, with another line (%s): --replace puts this line in its place", l.n, path, l.sender, oneLine(l.text, 200))
		case same:
			return false, fmt.Errorf("line %d of %s already holds this key: sshd takes the first line of a key, so a line for the inbox after it would never be used. The inbox wants a key of its own: gnosh inbox key, on the machine that sends, makes one", l.n, path)
		case l.sender == name:
			return false, fmt.Errorf("line %d of %s already lets another key (%s) in as %s, and a name is one machine's: --replace takes that line out and puts this one in its place", l.n, path, l.key.Fingerprint(), name)
		}
	}
	return false, nil
}

// ReplaceLine puts line, which lets k in as the sender name, in the
// authorized_keys file at path in the place of every line of the inbox's
// (one whose command runs gnosh inbox take) that lets k or the name in, and
// says how many it took out, and whether it added line: when line is there
// already and no other line is to go, nothing is written. A line that lets
// k in some other way, for a login, is never taken out: ReplaceLine
// refuses then, as AddLine does. The file is written anew beside itself
// and renamed into place, 0600; one that is a link is not written through.
func ReplaceLine(path, line, name string, k PublicKey) (removed int, added bool, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		added, err := AddLine(path, line, name, k)
		return 0, added, err
	}
	if err != nil {
		return 0, false, err
	}
	if !info.Mode().IsRegular() {
		return 0, false, fmt.Errorf("%s is not a plain file, and is not written through", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false, err
	}
	var kept []string
	there := false
	for i, text := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		l, ok := parseAuthLine(i+1, text)
		same := ok && l.key.Type == k.Type && l.key.Data == k.Data
		switch {
		case ok && l.text == line && !there:
			there = true
		case ok && l.sender != "" && (same || l.sender == name):
			removed++
			continue
		case same:
			return 0, false, fmt.Errorf("line %d of %s holds this key for a login, which --replace does not take out. The inbox wants a key of its own: gnosh inbox key, on the machine that sends, makes one", l.n, path)
		}
		kept = append(kept, text)
	}
	if there && removed == 0 {
		return 0, false, nil
	}
	if !there {
		kept = append(kept, line)
	}
	tmp := path + ".gnosh-inbox"
	os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|noFollow, 0o600)
	if err != nil {
		return 0, false, err
	}
	_, err = f.WriteString(strings.Join(kept, "\n") + "\n")
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return 0, false, err
	}
	return removed, !there, nil
}

// inboxKey reads an inbox key as gnosh inbox key prints it, and nothing
// else: one line, with one line end after it at most, holding an Ed25519
// key (ParsePublicKey) with the comment an inbox key is made with
// (keyComment), and nothing before, between or after. It is how gnosh
// inbox pair holds every key before it goes anywhere: a key with options,
// a second key, a key of another type or with another comment (the
// person's own login key, say), or anything a machine printed around it is
// refused, with what was wrong.
func inboxKey(text string) (PublicKey, error) {
	line := strings.TrimSuffix(text, "\n")
	switch {
	case strings.TrimSpace(line) == "":
		return PublicKey{}, errors.New("nothing was printed")
	case strings.Contains(line, "\n"):
		return PublicKey{}, fmt.Errorf("%d lines were printed, and an inbox key is one", strings.Count(line, "\n")+1)
	}
	k, err := ParsePublicKey(line)
	if err != nil {
		return PublicKey{}, err
	}
	if k.Type != "ssh-ed25519" {
		return PublicKey{}, fmt.Errorf("it is a key of the type %s, and an inbox key is an Ed25519 key (ssh-ed25519)", k.Type)
	}
	if line != k.Type+" "+k.Data+" "+keyComment {
		return PublicKey{}, fmt.Errorf("it is not written as gnosh inbox key writes an inbox key, the type, the key and %s, with one blank between them (%s)", keyComment, oneLine(line, 120))
	}
	return k, nil
}

// Sender is a machine let in to send to this inbox: a line of
// authorized_keys whose command is gnosh inbox take.
type Sender struct {
	// Name is the name the line gives it, Line the line's number, and
	// Fingerprint its key's.
	Name        string
	Line        int
	Fingerprint string
	// Text is the line, Key its key, and From the addresses its from=
	// option lets the key come from ("" for anywhere).
	Text, From string
	Key        PublicKey
	// Problems says what is wrong with the line: a key it lets do more than
	// leave a message, a command that runs more or is not there, a line of
	// the same key before it.
	Problems []string
}

// Senders reads the senders out of the authorized_keys file at path, as
// sshd reads its lines: a line whose command runs gnosh inbox take,
// wherever in the command it stands, and not one with two commands, which
// sshd lets no key in by. A line whose command names gnosh, or inbox take,
// with no sender's name gnosh can read in it is listed too, under the name
// "?", with its command: whatever it lets, it is no line gnosh writes.
func Senders(path string) ([]Sender, error) {
	lines, err := readAuthLines(path)
	if err != nil {
		return nil, err
	}
	first := map[string]int{}
	var out []Sender
	for _, l := range lines {
		earlier := first[l.key.Data]
		if earlier == 0 {
			first[l.key.Data] = l.n
		}
		if l.sender == "" {
			if l.commands == 1 && (strings.Contains(l.command, "inbox take") || strings.Contains(l.command, "gnosh")) {
				out = append(out, Sender{Name: "?", Line: l.n, Fingerprint: l.key.Fingerprint(), Text: l.text, Key: l.key,
					Problems: []string{"its command is no line gnosh writes, and names no machine gnosh can read: " + oneLine(l.command, 200)}})
			}
			continue
		}
		s := Sender{Name: l.sender, Line: l.n, Fingerprint: l.key.Fingerprint(), Text: l.text, From: l.from, Key: l.key, Problems: l.problems(earlier)}
		if words, err := shellquote.Split(l.command); err == nil {
			for i, w := range words {
				if i+1 < len(words) && words[i+1] == "inbox" {
					if _, err := os.Stat(w); err != nil {
						s.Problems = append(s.Problems, "its command names "+oneLine(w, 200)+", which is not there")
					}
					break
				}
			}
		}
		out = append(out, s)
	}
	return out, nil
}
