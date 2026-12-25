package config

import (
	"net/url"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/hooks"
)

// secrets remembers every secret value a load came across, so that none of
// them can leave in a message or a dump. Values are kept out of messages by
// how the messages are written; this is the second line of defence.
type secrets struct {
	vals []string
}

// leastSecret is the shortest value scrub looks for. A shorter one would
// match by accident all over ordinary text.
const leastSecret = 6

// add remembers a secret value.
func (s *secrets) add(v string) {
	if s == nil || len(v) < leastSecret {
		return
	}
	for _, have := range s.vals {
		if have == v {
			return
		}
	}
	s.vals = append(s.vals, v)
}

// addURL remembers the parts of an address that can hold a secret: the
// password, and the query string. (A long piece of the path can too, and
// can as well be a model's name, which messages have to say: DisplayURL
// alone keeps it back.)
func (s *secrets) addURL(raw string) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	if u.User != nil {
		if pw, ok := u.User.Password(); ok {
			s.add(pw)
		}
	}
	for _, vals := range u.Query() {
		for _, v := range vals {
			s.add(v)
		}
	}
}

// scrub replaces every remembered secret in text.
func (s *secrets) scrub(text string) string {
	if s == nil {
		return text
	}
	for _, v := range s.vals {
		if strings.Contains(text, v) {
			text = strings.ReplaceAll(text, v, hidden)
		}
	}
	return text
}

// DisplayURL is the address of a server the configuration names (a model
// server, an embedding or a search server) as it is shown and logged,
// without the parts that can hold a secret: by the one rule an http hook's
// address is shown by (hooks.ShownURL).
func DisplayURL(raw string) string { return hooks.ShownURL(raw) }
