package inbox

import (
	"fmt"
	"strings"
	"testing"
)

// ch is the character n, and esc how gnosh writes it as an escape: the
// test builds the characters it refuses from their numbers, so that none
// of them stands in its source.
func ch(n rune) string  { return string(n) }
func esc(n rune) string { return fmt.Sprintf("\\u%04x", n) }

func TestCheckName(t *testing.T) {
	for _, name := range []string{"box2", "desk", "a", "0", "build-box-7", strings.Repeat("a", 32)} {
		if err := CheckName(name); err != nil {
			t.Errorf("CheckName(%q) = %v, want nil", name, err)
		}
	}
	for _, name := range []string{"", "AI2", "-box2", "ai_2", "ai 2", "box2\n", "ai/2", "../x", "box2;rm", "é", strings.Repeat("a", 33), "box2\x1b[2J"} {
		err := CheckName(name)
		if err == nil {
			t.Errorf("CheckName(%q) = nil, want a refusal", name)
			continue
		}
		if strings.ContainsRune(err.Error(), 0x1b) {
			t.Errorf("the refusal of %q carries the escape it refuses: %q", name, err)
		}
	}
}

func TestCheckText(t *testing.T) {
	for _, text := range []string{
		"hello",
		"two\nlines\twith a tab",
		"Ünïcödé, 日本語, emoji 🎉, a no-break" + ch(0xa0) + "space",
		strings.Repeat("x", MaxText),
	} {
		if err := CheckText(text); err != nil {
			t.Errorf("CheckText(%.40q) = %v, want nil", text, err)
		}
	}
	for _, c := range []struct{ name, text, says string }{
		{"one byte too many", strings.Repeat("x", MaxText+1), "16 KiB"},
		{"empty", "", "empty"},
		{"blank", " \n\t ", "empty"},
		{"not UTF-8", "abc\xffdef", "not UTF-8"},
		{"an escape", "red \x1b[31mtext", `\x1b`},
		{"a carriage return", "line\r\n", `\x0d`},
		{"a NUL", "a\x00b", `\x00`},
		{"a bell", "ding\a", `\x07`},
		{"DEL", "a\x7fb", `\x7f`},
		{"a C1 control (CSI)", "a" + ch(0x9b) + "31m", esc(0x9b)},
		{"a mark that turns text around", "abc" + ch(0x202e) + "dcba", esc(0x202e)},
		{"an isolate", "a" + ch(0x2066) + "b", esc(0x2066)},
		{"a byte order mark", ch(0xfeff) + "hello", esc(0xfeff)},
	} {
		err := CheckText(c.text)
		if err == nil {
			t.Errorf("%s: CheckText = nil, want a refusal", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: the refusal %q does not say %q", c.name, err, c.says)
		}
		for _, r := range err.Error() {
			if r == 0x1b || r == 0x202e || r == 0x9b || r == 0xfeff {
				t.Errorf("%s: the refusal holds the character it refuses: %q", c.name, err)
			}
		}
	}
}

func TestNormal(t *testing.T) {
	if got := Normal("a\r\nb\rc\nd"); got != "a\nb\nc\nd" {
		t.Errorf("Normal = %q", got)
	}
}

func TestCheckHost(t *testing.T) {
	for _, host := range []string{"box2", "desk", "me@box2", "198.51.100.65", "[2001:db8::1]", "host.example.com", "u@203.0.113.7"} {
		if err := checkHost(host); err != nil {
			t.Errorf("checkHost(%q) = %v, want nil", host, err)
		}
	}
	for _, host := range []string{"", "-oProxyCommand=touch /tmp/x", "-p", "box2 extra", "box2;id", "box2\n", "$(id)", "a`b`", "@box2"} {
		if err := checkHost(host); err == nil {
			t.Errorf("checkHost(%q) = nil, want a refusal", host)
		}
	}
}

func TestOneLine(t *testing.T) {
	got := oneLine("a\n\nb\tc \x1b[2J"+strings.Repeat("z", 300), 20)
	if strings.ContainsAny(got, "\n\t\x1b") || !strings.HasPrefix(got, `a b c \x1b[2J`) || !strings.HasSuffix(got, "…") {
		t.Errorf("oneLine = %q", got)
	}
}
