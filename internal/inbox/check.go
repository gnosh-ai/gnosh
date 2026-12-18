package inbox

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/internal/app"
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
// line end and the tab.
func CheckText(text string) error {
	if len(text) > MaxText {
		return fmt.Errorf("the message is %d bytes, and one may be %d (16 KiB) at most", len(text), MaxText)
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("the message is empty")
	}
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if r == utf8.RuneError && size == 1 {
			return fmt.Errorf("the message is not UTF-8 text: byte %d is \\x%02x", i, text[i])
		}
		if app.ActsOnTerminal(r) {
			return fmt.Errorf("the message holds %s at byte %d: a message is text with no control characters but line ends and tabs", app.PlainText(string(r)), i)
		}
		i += size
	}
	return nil
}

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
// line ends is one space, and whatever would act on a terminal is written
// as its escape.
func oneLine(s string, n int) string {
	return app.PlainText(clipBytes(strings.Join(strings.Fields(s), " "), n))
}
