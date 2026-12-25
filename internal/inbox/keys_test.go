package inbox

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	gtext "github.com/gnosh-ai/gnosh/internal/text"
)

// testKey is a made-up Ed25519 public key, as a .pub file's line.
func testKey(t testing.TB, seed byte) string {
	t.Helper()
	priv := ed25519.NewKeyFromSeed(append(make([]byte, 31), seed))
	pub := priv.Public().(ed25519.PublicKey)
	var blob []byte
	for _, part := range [][]byte{[]byte("ssh-ed25519"), pub} {
		blob = binary.BigEndian.AppendUint32(blob, uint32(len(part)))
		blob = append(blob, part...)
	}
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob) + " gnosh-inbox"
}

func mustParse(t *testing.T, text string) PublicKey {
	t.Helper()
	k, err := ParsePublicKey(text)
	if err != nil {
		t.Fatalf("ParsePublicKey(%.40q): %v", text, err)
	}
	return k
}

func TestParsePublicKey(t *testing.T) {
	line := testKey(t, 1)
	k := mustParse(t, line+"\n")
	if k.Type != "ssh-ed25519" || !strings.HasPrefix(k.Fingerprint(), "SHA256:") || len(k.Fingerprint()) != 50 {
		t.Errorf("parsed %+v, fingerprint %q", k, k.Fingerprint())
	}
	fields := strings.Fields(line)
	for name, text := range map[string]string{
		"nothing":                 "",
		"the type alone":          "ssh-ed25519",
		"options in front":        `command="sh" ` + line,
		"restrict in front":       "restrict " + line,
		"a type it does not know": "ssh-dss " + fields[1],
		"base64 that is not":      "ssh-ed25519 !!!notbase64",
		"another type inside":     "ssh-rsa " + fields[1],
		"a second line":           line + "\n" + testKey(t, 2),
		"an escape":               line + " \x1b[2J",
		"a carriage return":       line + "\rssh-ed25519 x",
		"too short":               "ssh-ed25519 AAAA",
	} {
		if _, err := ParsePublicKey(text); err == nil {
			t.Errorf("%s: ParsePublicKey took %.60q", name, text)
		}
	}
}

func TestKeyLine(t *testing.T) {
	k := mustParse(t, testKey(t, 1))
	line, err := KeyLineFrom("/home/u/.local/bin/gnosh", "", "box2", "", k)
	if err != nil {
		t.Fatal(err)
	}
	want := `restrict,command="/home/u/.local/bin/gnosh inbox take --from box2" ` + k.Type + " " + k.Data + " gnosh-inbox-from-box2"
	if line != want {
		t.Errorf("KeyLineFrom =\n%s\nwant\n%s", line, want)
	}
	l, ok := parseAuthLine(1, line)
	if !ok || l.sender != "box2" || !l.restricted() || l.key.Data != k.Data {
		t.Errorf("the line does not read back as box2's, restricted: %+v", l)
	}

	line, err = KeyLineFrom("/Users/Jane Doe/bin/gnosh", "/srv/gnosh data", "desk", "", k)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(line, `command="/usr/bin/env GNOSH_DATA_DIR='/srv/gnosh data' '/Users/Jane Doe/bin/gnosh' inbox take --from desk"`) {
		t.Errorf("a path with a blank, and a data folder of its own: %s", line)
	}
	if l, ok := parseAuthLine(1, line); !ok || l.sender != "desk" {
		t.Errorf("that line does not read back as desk's: %+v", l)
	}

	for _, bad := range []struct{ gnosh, name string }{
		{`/opt/"x"/gnosh`, "box2"},
		{`/opt/x\y/gnosh`, "box2"},
		{"/opt/x\n/gnosh", "box2"},
		{"gnosh", "box2"},
		{"/opt/gnosh", "AI2"},
		{"/opt/gnosh", "box2 --from desk"},
	} {
		if line, err := KeyLineFrom(bad.gnosh, "", bad.name, "", k); err == nil {
			t.Errorf("KeyLineFrom(%q, %q) = %s, want a refusal", bad.gnosh, bad.name, line)
		}
	}
}

func TestAddLine(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".ssh", "authorized_keys")
	k := mustParse(t, testKey(t, 1))
	line, err := KeyLineFrom("/opt/gnosh", "", "box2", "", k)
	if err != nil {
		t.Fatal(err)
	}
	added, err := AddLine(path, line, "box2", k)
	if err != nil || !added {
		t.Fatalf("AddLine to a home with no .ssh: %v, %v", added, err)
	}
	for p, want := range map[string]os.FileMode{filepath.Dir(path): 0o700, path: 0o600} {
		if info, err := os.Stat(p); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v, %v; want %v", p, info.Mode().Perm(), err, want)
		}
	}
	before, _ := os.ReadFile(path)
	added, err = AddLine(path, line, "box2", k)
	if err != nil || added {
		t.Fatalf("AddLine again: %v, %v; want nothing added", added, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("the file changed on the second AddLine:\n%s", after)
	}

	// The same key under the same name with another command.
	other, _ := KeyLineFrom("/usr/local/bin/gnosh", "", "box2", "", k)
	if _, err := AddLine(path, other, "box2", k); err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Errorf("a second command for box2's key: %v, want a refusal naming line 1", err)
	}
	// A key that opens a login is no key for the inbox.
	login := mustParse(t, testKey(t, 2))
	if err := os.WriteFile(path, []byte("# my keys\nno-pty "+login.Type+" "+login.Data+" laptop"), 0o600); err != nil {
		t.Fatal(err)
	}
	loginLine, _ := KeyLineFrom("/opt/gnosh", "", "laptop", "", login)
	if _, err := AddLine(path, loginLine, "laptop", login); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("the inbox's line for a key that opens a login: %v, want a refusal naming line 2", err)
	}
	// A file with no line end at its end gets one before the new line.
	added, err = AddLine(path, line, "box2", k)
	if err != nil || !added {
		t.Fatal(added, err)
	}
	data, _ := os.ReadFile(path)
	if want := "# my keys\nno-pty " + login.Type + " " + login.Data + " laptop\n" + line + "\n"; string(data) != want {
		t.Errorf("the file is\n%q\nwant\n%q", data, want)
	}

	// A file that is a link is not written through.
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(t.TempDir(), "authorized_keys")
	if err := os.Symlink(target, linked); err != nil {
		t.Fatal(err)
	}
	if _, err := AddLine(linked, line, "box2", k); err == nil {
		t.Error("AddLine wrote through a link")
	}
	if data, _ := os.ReadFile(target); len(data) != 0 {
		t.Errorf("the link's target got %q", data)
	}
}

func TestSenders(t *testing.T) {
	dir := t.TempDir()
	gnosh := filepath.Join(dir, "gnosh")
	if err := os.WriteFile(gnosh, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	k1, k2, k3, k4 := mustParse(t, testKey(t, 1)), mustParse(t, testKey(t, 2)), mustParse(t, testKey(t, 3)), mustParse(t, testKey(t, 4))
	good, _ := KeyLineFrom(gnosh, "", "box2", "", k1)
	gone, _ := KeyLineFrom(filepath.Join(dir, "old", "gnosh"), "", "ai", "", k2)
	loose := `command="` + gnosh + ` inbox take --from desk" ` + k3.Type + " " + k3.Data + " loose"
	path := filepath.Join(dir, "authorized_keys")
	text := strings.Join([]string{
		"# comments and plain logins are not senders",
		k4.Type + " " + k4.Data + " laptop",
		good,
		"",
		gone,
		loose,
		"garbage that is no key line",
	}, "\n")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := Senders(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("Senders = %+v, want three", list)
	}
	if s := list[0]; s.Name != "box2" || s.Line != 3 || len(s.Problems) != 0 || s.Fingerprint != k1.Fingerprint() {
		t.Errorf("first sender %+v", s)
	}
	if s := list[1]; s.Name != "ai" || len(s.Problems) != 1 || !strings.Contains(s.Problems[0], "not there") {
		t.Errorf("a sender whose gnosh is gone: %+v", s)
	}
	if s := list[2]; s.Name != "desk" || len(s.Problems) != 1 || !strings.Contains(s.Problems[0], "restrict") {
		t.Errorf("a sender with no restrict: %+v", s)
	}
	if list, err := Senders(filepath.Join(dir, "none")); err != nil || len(list) != 0 {
		t.Errorf("Senders of a file that is not there = %v, %v", list, err)
	}
}

// A line is read as sshd reads it (sshkey_advance_past_options,
// opt_dequote): a tab ends a key's type as a blank does, \" is a quote that
// neither opens nor closes, inside quotes or out, any other backslash is
// itself, and a quote left open is no line.
func TestParseAuthLineAsSSHDReadsIt(t *testing.T) {
	k := mustParse(t, testKey(t, 1))
	for _, c := range []struct {
		name, line    string
		ok            bool
		options       int
		command, from string
	}{
		{"a tab after the type", k.Type + "\t" + k.Data + " laptop", true, 0, "", ""},
		{"tabs around the options", "restrict,command=\"/opt/gnosh inbox take --from box2\"\t" + k.Type + "\t" + k.Data, true, 2, "/opt/gnosh inbox take --from box2", ""},
		{"an escaped quote in a command", `restrict,command="echo \"a, b\" done" ` + k.Type + " " + k.Data, true, 2, `echo "a, b" done`, ""},
		{"a backslash before something else", `command="a\b" ` + k.Type + " " + k.Data, true, 1, `a\b`, ""},
		{"an escaped quote outside quotes", `no-pty,x=\" ` + k.Type + " " + k.Data, true, 2, "", ""},
		{"a from list", `restrict,from="10.0.0.0/8,!10.0.0.5",command="/opt/gnosh inbox take --from box2" ` + k.Type + " " + k.Data, true, 3, "/opt/gnosh inbox take --from box2", "10.0.0.0/8,!10.0.0.5"},
		{"a quote left open", `restrict,command="/opt/gnosh inbox take ` + k.Type + " " + k.Data, false, 0, "", ""},
	} {
		l, ok := parseAuthLine(1, c.line)
		if ok != c.ok || ok && (len(l.options) != c.options || l.command != c.command || l.from != c.from || l.key.Data != k.Data) {
			t.Errorf("%s: %v, %+v", c.name, ok, l)
		}
	}
}

// What sshd lets a key do by a line is read from its options as sshd reads
// them, and a sender's line is clean only as gnosh writes it: the cases
// the audit of 18 December 2026 reproduced, each listed with what is wrong.
func TestSendersSayWhatALineLets(t *testing.T) {
	dir := t.TempDir()
	gnosh := filepath.Join(dir, "gnosh")
	if err := os.WriteFile(gnosh, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	keys := make([]PublicKey, 8)
	for i := range keys {
		keys[i] = mustParse(t, testKey(t, byte(20+i)))
	}
	at := func(k PublicKey) string { return k.Type + " " + k.Data }
	clean, _ := KeyLineFrom(gnosh, "", "box2", "", keys[0])
	text := strings.Join([]string{
		clean,
		`restrict,command="touch ` + dir + `/pwned; ` + gnosh + ` inbox take --from desk" ` + at(keys[1]),
		`restrict,port-forwarding,command="` + gnosh + ` inbox take --from ai" ` + at(keys[2]),
		`restrict,command="` + gnosh + ` inbox take --from two",command="` + gnosh + ` inbox take --from two" ` + at(keys[3]),
		keys[4].Type + "\t" + keys[4].Data + " a-login",
		`restrict,command="` + gnosh + ` inbox take --from late" ` + at(keys[4]),
		`restrict,pty,user-rc,environment="X=1",command="` + gnosh + ` inbox take --from loose" ` + at(keys[5]),
		`restrict,command="` + gnosh + ` inbox take --from after; touch ` + dir + `/pwned2" ` + at(keys[6]),
		`restrict,command="` + gnosh + ` inbox allow x - --write" ` + at(keys[7]),
	}, "\n")
	path := filepath.Join(dir, "authorized_keys")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := Senders(path)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, s := range list {
		got[s.Name] = s.Problems
	}
	want := map[string][]string{
		"box2":  nil,
		"desk":  {"its command runs more than gnosh inbox take"},
		"ai":    {"it gives the key ports forwarded (port-forwarding)"},
		"late":  {"line 5 holds the same key first, and sshd lets the key in by that line"},
		"loose": {"a terminal (pty)", "~/.ssh/rc run first (user-rc)", "variables of its own"},
		// A command that runs more after take is seen too.
		"after": {"its command runs more than gnosh inbox take", "pwned2"},
		// And a line that runs gnosh for something else is no sender's, and
		// is listed all the same.
		"?": {"its command is no line gnosh writes, and names no machine gnosh can read", "inbox allow x - --write"},
	}
	if _, ok := got["two"]; ok {
		t.Error("a line with two commands, which sshd lets no key in by, was listed as a sender")
	}
	for name, says := range want {
		problems, ok := got[name]
		if !ok {
			t.Errorf("%s is not listed", name)
			continue
		}
		if len(says) == 0 && len(problems) != 0 {
			t.Errorf("%s's clean line has problems: %q", name, problems)
		}
		all := strings.Join(problems, "; ")
		for _, s := range says {
			if !strings.Contains(all, s) {
				t.Errorf("%s: %q does not say %q", name, all, s)
			}
		}
	}

	// The login line written with a tab is seen: its key is no inbox key.
	line, _ := KeyLineFrom(gnosh, "", "k5", "", keys[4])
	if _, err := AddLine(path, line, "k5", keys[4]); err == nil || !strings.Contains(err.Error(), "line 5") {
		t.Errorf("AddLine of a key a login line holds, written with a tab: %v", err)
	}
}

// --replace puts a line in the place of the inbox's lines for the same name
// or key, and never of a login's; done again, it changes nothing.
func TestReplaceLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "authorized_keys")
	old, fresh, login := mustParse(t, testKey(t, 30)), mustParse(t, testKey(t, 31)), mustParse(t, testKey(t, 32))
	oldLine, _ := KeyLineFrom("/opt/gnosh", "", "box2", "", old)
	freshLine, _ := KeyLineFrom("/opt/gnosh", "", "box2", "", fresh)
	loginLine := "no-pty " + login.Type + " " + login.Data + " laptop"
	if err := os.WriteFile(path, []byte(loginLine+"\n"+oldLine+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AddLine(path, freshLine, "box2", fresh); err == nil || !strings.Contains(err.Error(), "--replace") {
		t.Errorf("AddLine of a second key for box2: %v, want a refusal that names --replace", err)
	}
	removed, added, err := ReplaceLine(path, freshLine, "box2", fresh)
	if err != nil || removed != 1 || !added {
		t.Fatalf("ReplaceLine: %d, %v, %v", removed, added, err)
	}
	if data, _ := os.ReadFile(path); string(data) != loginLine+"\n"+freshLine+"\n" {
		t.Errorf("the file holds\n%s", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("the file is %v", info.Mode().Perm())
	}
	if removed, added, err := ReplaceLine(path, freshLine, "box2", fresh); err != nil || removed != 0 || added {
		t.Errorf("ReplaceLine again: %d, %v, %v; want nothing changed", removed, added, err)
	}
	loginInbox, _ := KeyLineFrom("/opt/gnosh", "", "laptop", "", login)
	if _, _, err := ReplaceLine(path, loginInbox, "laptop", login); err == nil || !strings.Contains(err.Error(), "for a login") {
		t.Errorf("ReplaceLine of a login's key: %v", err)
	}
	if data, _ := os.ReadFile(path); !strings.HasPrefix(string(data), loginLine+"\n") {
		t.Errorf("the login line went: %s", data)
	}
}

// A key may be held to the addresses it comes from: a from= list gnosh
// writes only as sshd reads it, and refuses anything else.
func TestKeyLineFrom(t *testing.T) {
	k := mustParse(t, testKey(t, 1))
	line, err := KeyLineFrom("/opt/gnosh", "", "box2", "10.0.0.0/8,!10.0.0.5,*.lan,box2", k)
	if err != nil || !strings.HasPrefix(line, `restrict,from="10.0.0.0/8,!10.0.0.5,*.lan,box2",command="/opt/gnosh inbox take --from box2" `) {
		t.Fatalf("KeyLineFrom = %s, %v", line, err)
	}
	if l, ok := parseAuthLine(1, line); !ok || l.sender != "box2" || l.from != "10.0.0.0/8,!10.0.0.5,*.lan,box2" || len(l.problems(0)) != 0 {
		t.Errorf("the line reads back as %+v, problems %q", l, l.problems(0))
	}
	for _, bad := range []string{"", "10.0.0.0/99", `a"b`, "a b", "a,,b", "10.0.0.1\n", "a\\b", strings.Repeat("a,", 300)} {
		if err := CheckAddresses(bad); err == nil {
			t.Errorf("CheckAddresses(%q) took it", bad)
		}
	}
}

func TestKeyIsMadeOnceAndKeptPrivate(t *testing.T) {
	keygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("no ssh-keygen here")
	}
	b, _ := testBox(t)
	if b.HasKey() {
		t.Fatal("a new inbox has a key")
	}
	line, made, err := b.Key(context.Background(), keygen)
	if err != nil || !made {
		t.Fatalf("Key: %q, %v, %v", line, made, err)
	}
	k := mustParse(t, line)
	if k.Type != "ssh-ed25519" || !strings.HasSuffix(line, " "+keyComment) {
		t.Errorf("the key's line: %s", line)
	}
	info, err := os.Stat(b.KeyPath())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the private key: %v, %v", info.Mode().Perm(), err)
	}
	again, made, err := b.Key(context.Background(), keygen)
	if err != nil || made || again != line {
		t.Errorf("Key again: %q, %v, %v; want the same line, not made", again, made, err)
	}
	if !b.HasKey() {
		t.Error("HasKey is false with a key")
	}
}

// FuzzParseAuthLine reads made-up authorized_keys lines: nothing panics,
// and a sender is only ever a name the inbox takes.
func FuzzParseAuthLine(f *testing.F) {
	k := testKey(f, 1)
	for _, s := range []string{
		`restrict,command="/opt/gnosh inbox take --from box2" ` + k,
		`command="a \"quoted\" word, and a comma" ` + k,
		`no-pty,from="10.0.0.0/8" ` + k,
		k,
		`"unclosed ` + k,
		"",
		"# comment",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		l, ok := parseAuthLine(1, s)
		if ok && l.sender != "" && CheckName(l.sender) != nil {
			t.Errorf("sender %q from %q", l.sender, s)
		}
	})
}

// FuzzCheckText holds every text CheckText takes to what a message may be.
func FuzzCheckText(f *testing.F) {
	for _, s := range []string{"hello", "a\nb", "\x1b[2J", ch(0x202e), "é", "a" + ch(0xe0041), ch(0x1F469) + ch(0x200D) + ch(0x1F4BB)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if CheckText(s) != nil {
			return
		}
		if len(s) > MaxText || strings.TrimSpace(s) == "" || !utf8.ValidString(s) {
			t.Errorf("took %q", s)
		}
		for _, r := range s {
			if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f || r >= 0x80 && r < 0xa0 || r >= 0x202a && r <= 0x202e {
				t.Errorf("took %q with %U", s, r)
			}
		}
		if clean, found := gtext.CleanInvisible(s); found.Removed > 0 || found.Hiding || clean != s {
			t.Errorf("took %q, which holds characters a terminal draws as nothing", s)
		}
	})
}
