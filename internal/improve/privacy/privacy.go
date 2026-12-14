// Package privacy decides whether text may be published in a public
// repository (spec/DECISIONS.md item 443). gnosh's work on itself reads a
// person's sessions, writes a change to gnosh, and opens a pull request on
// GitHub, where anybody reads it: before anything is pushed, the lines the
// change adds and the pull request's words are held to this check, and any
// finding keeps them back.
//
// It looks for six things: a run of MinWords words or more copied from
// what the sessions held that is not in the repository already; a word the
// sessions use that the repository never does, which tells what they were
// about; a secret; an e-mail address; an IPv4 address; and the words the
// person named as never to publish. It is deterministic and asks no model.
package privacy

import (
	"hash/fnv"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// MinWords is the shortest run of words that counts as copied.
const MinWords = 8

// maxFindings is the most findings a check returns.
const maxFindings = 20

// Input is what one check looks at.
type Input struct {
	// Added is the text that would be published.
	Added string
	// Private are the texts that may hold the person's matter: what they
	// typed, the model's replies, the output of tools.
	Private []string
	// Public is the text that is public already: the repository's own
	// files, joined. It may be many megabytes.
	Public string
	// Words are words and phrases never to publish, matched whole and
	// whatever their case.
	Words []string
}

// Finding is one thing the check found.
type Finding struct {
	// Kind is "copied", "topic", "secret", "email", "address" or "word".
	Kind string
	// Line is the line of Added it is on, from 1.
	Line int
	// Excerpt shows what matched, in 80 characters at most; a secret's
	// value is cut after its first four characters.
	Excerpt string
}

// Check returns what Added holds that must not be published, in the order
// of its lines; at most maxFindings.
func Check(in Input) []Finding {
	var public map[string]bool
	if len(in.Private) > 0 {
		public = vocabulary(in.Public)
	}
	out := copied(in)
	out = append(out, topics(in, public)...)
	for i, line := range strings.Split(in.Added, "\n") {
		n := i + 1
		out = append(out, secrets(line, n)...)
		out = append(out, emails(line, n)...)
		out = append(out, addresses(line, n)...)
		out = append(out, words(line, n, in.Words)...)
	}
	sort.SliceStable(out, func(i, k int) bool { return out[i].Line < out[k].Line })
	if len(out) > maxFindings {
		out = out[:maxFindings]
	}
	return out
}

// token is a word of a text, with the line it is on.
type token struct {
	w    string
	line int
}

// tokenize splits s into its words: lowercase runs of letters and digits.
// Everything else (white space, punctuation, line breaks) only separates
// them, so neither case nor punctuation nor a line break hides a copy.
func tokenize(s string) []token {
	var out []token
	line := 1
	start := -1
	for i, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			out = append(out, token{strings.ToLower(s[start:i]), line})
			start = -1
		}
		if r == '\n' {
			line++
		}
	}
	if start >= 0 {
		out = append(out, token{strings.ToLower(s[start:]), line})
	}
	return out
}

// shingle is the hash of MinWords words from ws[i].
func shingle(ws []token, i int) uint64 {
	h := fnv.New64a()
	for _, t := range ws[i : i+MinWords] {
		h.Write([]byte(t.w))
		h.Write([]byte{0})
	}
	return h.Sum64()
}

// joined is words as one string, a space before and after each.
func joined(ws []token) string {
	var b strings.Builder
	b.WriteByte(' ')
	for _, t := range ws {
		b.WriteString(t.w)
		b.WriteByte(' ')
	}
	return b.String()
}

// copied finds the maximal runs of Added's words that Private holds and
// Public does not: one finding for each run.
func copied(in Input) []Finding {
	added := tokenize(in.Added)
	if len(added) < MinWords || len(in.Private) == 0 {
		return nil
	}
	seen := map[uint64]bool{}
	for _, p := range in.Private {
		ws := tokenize(p)
		for i := 0; i+MinWords <= len(ws); i++ {
			seen[shingle(ws, i)] = true
		}
	}
	hit := make([]bool, len(added))
	found := false
	for i := 0; i+MinWords <= len(added); i++ {
		if seen[shingle(added, i)] {
			hit[i], found = true, true
		}
	}
	if !found {
		return nil
	}
	public := joined(tokenize(in.Public))
	var out []Finding
	for i := 0; i < len(hit); {
		if !hit[i] {
			i++
			continue
		}
		start := i
		for i < len(hit) && hit[i] {
			i++
		}
		// Windows start..i-1 match, so the run is the words start to
		// i-1+MinWords. It is public when every window of it is.
		private := false
		for k := start; k < i; k++ {
			if !strings.Contains(public, joined(added[k:k+MinWords])) {
				private = true
				break
			}
		}
		if !private {
			continue
		}
		var ws []string
		for _, t := range added[start : i-1+MinWords] {
			ws = append(ws, t.w)
		}
		out = append(out, Finding{Kind: "copied", Line: added[start].line, Excerpt: clip(strings.Join(ws, " "))})
	}
	return out
}

// minTopic is the fewest letters a word needs to count as a topic: shorter
// ones are too common to say anything.
const minTopic = 4

// vocabulary is the set of words of s.
func vocabulary(s string) map[string]bool {
	v := map[string]bool{}
	for _, t := range tokenize(s) {
		v[t.w] = true
	}
	return v
}

// topics finds the words of Added that the Private texts use and the
// repository (public) never does: what a person's sessions were about, a
// project, a site, a name, which no change to gnosh has a reason to carry.
// One finding for each such word, on the line it first comes.
func topics(in Input, public map[string]bool) []Finding {
	if len(in.Private) == 0 {
		return nil
	}
	private := map[string]bool{}
	for _, p := range in.Private {
		for _, t := range tokenize(p) {
			private[t.w] = true
		}
	}
	seen := map[string]bool{}
	var out []Finding
	for _, t := range tokenize(in.Added) {
		if seen[t.w] || !private[t.w] || public[t.w] || !topical(t.w) {
			continue
		}
		seen[t.w] = true
		out = append(out, Finding{Kind: "topic", Line: t.line, Excerpt: clip(t.w)})
	}
	return out
}

// topical reports whether a word is long enough, and holds a letter, to
// say what something was about.
func topical(w string) bool {
	if len([]rune(w)) < minTopic {
		return false
	}
	return strings.IndexFunc(w, unicode.IsLetter) >= 0
}

// secretPatterns are the secrets the check knows, each with the part that
// is the secret's value.
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\b(?:ghp|gho|ghs|ghu)_[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9]{32,}`),
	regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`),
}

// assignment is a password, secret, key or token given a quoted value.
var assignment = regexp.MustCompile(`(?i)\b(?:password|passwd|secret|api_?key|token)\b["']?\s*[:=]+\s*("[^"\s]{8,}"|'[^'\s]{8,}')`)

// placeholders mark a value as no real secret.
var placeholders = []string{"example", "placeholder", "xxx", "<", "${", "your-", "changeme", "redacted", "***", "test", "fake", "dummy"}

// secrets finds the secrets on line n.
func secrets(line string, n int) []Finding {
	var out []Finding
	for _, re := range secretPatterns {
		for _, m := range re.FindAllString(line, -1) {
			out = append(out, Finding{Kind: "secret", Line: n, Excerpt: mask(m)})
		}
	}
	for _, m := range assignment.FindAllStringSubmatch(line, -1) {
		value := strings.Trim(m[1], `"'`)
		low := strings.ToLower(value)
		if !containsAny(low, placeholders) {
			out = append(out, Finding{Kind: "secret", Line: n, Excerpt: mask(value)})
		}
	}
	return out
}

// emailPattern is an e-mail address.
var emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@([A-Za-z0-9-]+\.)+[A-Za-z]{2,}`)

// emails finds the e-mail addresses on line n that are not for
// examples or for no reply.
func emails(line string, n int) []Finding {
	var out []Finding
	for _, m := range emailPattern.FindAllString(line, -1) {
		low := strings.ToLower(m)
		local, domain, _ := strings.Cut(low, "@")
		switch {
		case domain == "example.com", domain == "example.org", domain == "example.net",
			strings.HasSuffix(domain, ".example.com"),
			domain == "users.noreply.github.com", strings.HasSuffix(domain, ".users.noreply.github.com"),
			local == "noreply", local == "no-reply":
			continue
		}
		out = append(out, Finding{Kind: "email", Line: n, Excerpt: clip(m)})
	}
	return out
}

// addressPattern is four dotted numbers.
var addressPattern = regexp.MustCompile(`\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}`)

// addresses finds the IPv4 addresses on line n, but for loopback, the
// unspecified address, broadcast, and the ranges kept for documentation;
// four numbers that are part of a longer dotted number (a version) are none.
func addresses(line string, n int) []Finding {
	var out []Finding
	for _, loc := range addressPattern.FindAllStringIndex(line, -1) {
		s, e := loc[0], loc[1]
		if s > 0 && (isDigit(line[s-1]) || line[s-1] == '.') {
			continue
		}
		if e < len(line) && (isDigit(line[e]) || (line[e] == '.' && e+1 < len(line) && isDigit(line[e+1]))) {
			continue
		}
		ip, err := netip.ParseAddr(line[s:e])
		if err != nil || !ip.Is4() {
			continue
		}
		switch {
		case ip.String() == "127.0.0.1", ip.String() == "0.0.0.0", ip.String() == "255.255.255.255",
			netip.MustParsePrefix("192.0.2.0/24").Contains(ip),
			netip.MustParsePrefix("198.51.100.0/24").Contains(ip),
			netip.MustParsePrefix("203.0.113.0/24").Contains(ip):
			continue
		}
		out = append(out, Finding{Kind: "address", Line: n, Excerpt: line[s:e]})
	}
	return out
}

// words finds the words never to publish on line n.
func words(line string, n int, never []string) []Finding {
	var out []Finding
	for _, w := range never {
		parts := strings.Fields(w)
		if len(parts) == 0 {
			continue
		}
		for i, p := range parts {
			parts[i] = regexp.QuoteMeta(p)
		}
		re, err := regexp.Compile(`(?i)(?:^|[^\pL\pN])(` + strings.Join(parts, `\s+`) + `)(?:$|[^\pL\pN])`)
		if err != nil {
			continue
		}
		for _, m := range re.FindAllStringSubmatch(line, -1) {
			out = append(out, Finding{Kind: "word", Line: n, Excerpt: clip(m[1])})
		}
	}
	return out
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// mask is a secret's first four characters and an ellipsis.
func mask(s string) string {
	r := []rune(s)
	if len(r) <= 4 {
		return s
	}
	return string(r[:4]) + "…"
}

// clip is s cut to 80 characters.
func clip(s string) string {
	r := []rune(s)
	if len(r) <= 80 {
		return s
	}
	return string(r[:79]) + "…"
}
