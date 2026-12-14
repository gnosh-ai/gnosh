package privacy

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// kinds is the findings as "kind@line: excerpt".
func kinds(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, fmt.Sprintf("%s@%d: %s", f.Kind, f.Line, f.Excerpt))
	}
	return out
}

// only is the findings of kind.
func only(kind string, fs []Finding) []Finding {
	var out []Finding
	for _, f := range fs {
		if f.Kind == kind {
			out = append(out, f)
		}
	}
	return out
}

const said = "Please make the inbox watcher stop waking the chat for old video work, it redeployed my site."

// A run of eight words or more copied from what the sessions held is one
// finding however long it is; seven are none; case, punctuation and line
// breaks hide nothing; and what the repository holds already is public.
func TestCopied(t *testing.T) {
	in := Input{Private: []string{said}}

	in.Added = "// first line\n// The person: please make the INBOX watcher, stop waking the chat for old video work.\n"
	fs := only("copied", Check(in))
	require.Equal(t, []string{"copied@2: please make the inbox watcher stop waking the chat for old video work"}, kinds(fs))

	in.Added = "please make the inbox\nwatcher stop waking the chat"
	require.Equal(t, []string{"copied@1: please make the inbox watcher stop waking the chat"}, kinds(only("copied", Check(in))), "a line break hides nothing")

	in.Added = "make the inbox watcher stop waking the"
	require.Empty(t, only("copied", Check(in)), "seven words are no copy")

	in.Added = "the chat for old video work, it redeployed"
	in.Public = "Some file says: the CHAT for old video work it redeployed, as a test."
	require.Empty(t, only("copied", Check(in)), "what is public already is no finding")

	in.Added = "x the chat for old video work it redeployed my site"
	require.Len(t, only("copied", Check(in)), 1, "a run that goes past what is public is a finding")

	require.Empty(t, Check(Input{Added: said}), "with nothing private, nothing is copied, and nothing is a topic")
}

// Each kind of secret is found and masked; a placeholder is not a secret.
func TestSecrets(t *testing.T) {
	for _, s := range []string{
		"-----BEGIN OPENSSH PRIVATE KEY-----",
		"key AKIAABCDEFGHIJKLMNOP here",
		"ghp_abcdefghijklmnopqrstuvwxyz0123",
		"github_pat_11ABCDEFG0123456789_abcdefghij",
		"sk-ant-api03-abcdefghijklmnopqrstuvwxyz",
		"sk-abcdefghijklmnopqrstuvwxyz0123456789",
		"xoxb-1234567890-abcdefghij",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U",
		`password = "hunter2hunter2"`,
		`"apiKey": "realvalue12345"`,
	} {
		fs := Check(Input{Added: s})
		require.Len(t, fs, 1, s)
		require.Equal(t, "secret", fs[0].Kind, s)
		require.True(t, strings.HasSuffix(fs[0].Excerpt, "…"), "a secret is masked: %q", fs[0].Excerpt)
		require.LessOrEqual(t, len([]rune(fs[0].Excerpt)), 5)
	}
	for _, s := range []string{
		`password = "your-password-here"`,
		`token: "test-token-1234"`,
		`"apiKey": "${ANTHROPIC_API_KEY}"`,
		`secret := "<secret goes here>"`,
		"token := ghapi.LoadToken(c.Getenv, s.Token)",
		"sk-ant-short",
	} {
		require.Empty(t, Check(Input{Added: s}), s)
	}
}

// E-mail addresses are found, but for examples and no-reply ones.
func TestEmails(t *testing.T) {
	require.Equal(t, []string{"email@1: someone@gmail.com"}, kinds(Check(Input{Added: "write to someone@gmail.com today"})))
	for _, s := range []string{"a@example.com", "b@sub.example.com", "x@example.org", "12345+bot@users.noreply.github.com", "noreply@anthropic.com", "gnosh@users.noreply.github.com"} {
		require.Empty(t, Check(Input{Added: s}), s)
	}
}

// IPv4 addresses are found, but for loopback, the unspecified address,
// broadcast and the documentation ranges; a version is none.
func TestAddresses(t *testing.T) {
	require.Equal(t, []string{"address@1: 157.245.185.86", "address@2: 192.168.1.65"},
		kinds(Check(Input{Added: "ssh root@157.245.185.86\nthe box at 192.168.1.65 answers"})))
	for _, s := range []string{"127.0.0.1:7777", "0.0.0.0", "255.255.255.255", "192.0.2.10", "198.51.100.7", "203.0.113.9", "go 1.2.3.4.5", "v10.20.30.40.1", "999.1.1.1"} {
		require.Empty(t, Check(Input{Added: s}), s)
	}
}

// The words never to publish are found whole, whatever their case, and a
// phrase across any run of spaces.
func TestWords(t *testing.T) {
	in := Input{Words: []string{"skin4", "big secret", "", "  "}, Added: "the SKIN4 site\nthe big   secret is out\nskin45 and secretive are other words"}
	require.Equal(t, []string{"word@1: SKIN4", "word@2: big   secret"}, kinds(Check(in)))
}

// Findings come in the order of the lines, at most twenty.
func TestOrderAndCap(t *testing.T) {
	var b strings.Builder
	for i := range 30 {
		fmt.Fprintf(&b, "mail person%d@gmail.com\n", i)
	}
	fs := Check(Input{Added: b.String()})
	require.Len(t, fs, 20)
	for i, f := range fs {
		require.Equal(t, i+1, f.Line)
	}
}

// A repository's worth of public text still checks fast.
func TestLargePublic(t *testing.T) {
	var pub strings.Builder
	for i := pub.Len(); pub.Len() < 4<<20; i++ {
		fmt.Fprintf(&pub, "func f%d() { return the value of thing %d and more words here }\n", i, i)
	}
	added := strings.Repeat("a line of code that adds nothing private at all here\n", 200)
	private := []string{strings.Repeat("the person typed many words about their own private business today ", 50), "nothing about code"}
	start := time.Now()
	fs := Check(Input{Added: added + said, Private: append(private, said), Public: pub.String()})
	require.Len(t, only("copied", fs), 1)
	require.Less(t, time.Since(start), 3*time.Second)
}

// A word the sessions use and the repository never does tells what they
// were about, and is a finding, once, on the line it first comes; a word
// the repository uses, a short one and a number are none.
func TestTopics(t *testing.T) {
	in := Input{
		Private: []string{"fix the catalog page of my archive site skinsite, thread 31527806"},
		Public:  "package app // a catalog of the turns, the page and the fix",
		Added:   "// fixes the page\nfunc skinsite() {} // skinsite again\n// 31527806 and the archive",
	}
	require.Equal(t, []string{"topic@2: skinsite", "topic@3: archive"}, kinds(only("topic", Check(in))))
	in.Private = nil
	require.Empty(t, only("topic", Check(in)), "with nothing private, nothing is a topic")
}
