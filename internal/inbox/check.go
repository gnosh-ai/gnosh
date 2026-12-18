package inbox

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/internal/app"
	"github.com/gnosh-ai/gnosh/internal/text"
)

// MaxText is the most bytes one message may hold.
const MaxText = 16 << 10

// nameRule is what a sender's name may be: small letters, digits and
// dashes, 32 at most, beginning with a letter or a digit, so that it can
// stand in a file's name, a command line and a sentence as it is.
var nameRule = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// CheckName says what is wrong with name as the name of a machine that
// sends messages, or nil.
func CheckName(name string) error {
	if nameRule.MatchString(name) {
		return nil
	}
	return fmt.Errorf("%q is no name for a machine that sends messages: a name is small letters, digits and dashes, 32 at most, and begins with a letter or a digit", app.PlainText(clipBytes(name, 80)))
}

// CheckText says what is wrong with text as a message, or nil: a message
// is UTF-8 text of MaxText bytes at most, not blank, with no character
// that would act on a terminal or turn the order text is drawn in, but the
// line end and the tab, and none that a terminal draws as nothing
// (text.CleanInvisible, the rule a person's own prompt is cleaned by): tag
// characters, zero-width characters, stray variation selectors, the soft
// hyphen and the like can spell words the person reading the message
// never sees and the model reads.
func CheckText(t string) error {
	if len(t) > MaxText {
		return fmt.Errorf("the message is %d bytes, and one may be %d (16 KiB) at most", len(t), MaxText)
	}
	if strings.TrimSpace(t) == "" {
		return errors.New("the message is empty")
	}
	for i := 0; i < len(t); {
		r, size := utf8.DecodeRuneInString(t[i:])
		if r == utf8.RuneError && size == 1 {
			return fmt.Errorf("the message is not UTF-8 text: byte %d is \\x%02x", i, t[i])
		}
		if app.ActsOnTerminal(r) {
			return fmt.Errorf("the message holds %s at byte %d: a message is text with no control characters but line ends and tabs", app.PlainText(string(r)), i)
		}
		i += size
	}
	if clean, found := text.CleanInvisible(t); found.Removed > 0 || found.Hiding || clean != t {
		shown := invisibleRule.FindAllString(text.ShowInvisible(t), 4)
		if len(shown) == 4 {
			shown[3] = "…"
		}
		return fmt.Errorf("the message holds %d %s a terminal draws as nothing (%s), which can spell words the person who reads it never sees", found.Removed, plural(found.Removed, "character", "characters"), strings.Join(shown, " "))
	}
	return nil
}

// invisibleRule finds a character text.ShowInvisible wrote as its code
// point.
var invisibleRule = regexp.MustCompile(`<U\+[0-9A-F]{4,6}>`)

// Normal makes text that is meant as a message plain: line ends written
// \r\n or \r become \n, as an editor on another system may have written
// them. Nothing else changes; CheckText still says what is wrong.
func Normal(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

// hostRule is what gnosh inbox send takes for a host: a name of the ssh
// config, an address, or either with user@ before it, which never begins
// with a dash, so that ssh cannot read it as an option.
var hostRule = regexp.MustCompile(`^[A-Za-z0-9_.%:\[\]][A-Za-z0-9_.%:@\[\]-]{0,254}$`)

// checkHost says what is wrong with host as where to send a message, or
// nil.
func checkHost(host string) error {
	if hostRule.MatchString(host) {
		return nil
	}
	return fmt.Errorf("%q is no host to send to: give a name from your ssh config or an address, as ssh takes it (user@ before it is fine), which does not begin with a dash", app.PlainText(clipBytes(host, 80)))
}

// clipBytes cuts s to at most n bytes, at a character's start, and ends a
// cut text with "…".
func clipBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// oneLine is s in one line of at most n bytes: every run of blanks and
// line ends is one space, and the rest as shown writes it.
func oneLine(s string, n int) string {
	return shown(clipBytes(strings.Join(strings.Fields(s), " "), n))
}

// shown is text that came from outside gnosh, as a person is shown it:
// what a terminal draws as nothing written as its code point, <U+E0041>
// (text.ShowInvisible), and whatever would act on a terminal as its
// escape (app.PlainText).
func shown(s string) string { return app.PlainText(text.ShowInvisible(s)) }
