// Copyright (C) 2026 Jae Kwon
//
// This file is part of gnosh's GnoVM machine subsystem. It is licensed under
// the GNO Network General Public License, version 6, as published by
// NewTendermint, LLC or its successor, or any later version of that License
// that the Licensor accepts as the proxy under its section 14, by a statement
// published in the canonical copy of internal/gnovm/LICENSE.md; together with
// the Additional Terms (Strong Attribution) in that file.

package gnovm

import (
	"bytes"
	"cmp"
	_ "embed"
	"fmt"
	"iter"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// mem keeps no secrets: the text about mem says "Never keep a secret, or
// offer to". A model told so still keeps one now and then. On box 2, Qwen
// with its thinking off kept "the staging API key is sk-staging-9f3a2c" as
// a fact, and a new session read it back to the person. So an input of the
// agent's that would keep text that looks like a secret is refused whole
// and keeps nothing (memHost.call); its code would be journaled with it.
// The person's own inputs (/mem) are not held to it. A text that only looks
// made at random may be no secret, and the agent may say so
// (memnotsecret.go).

// secretPrefixes begin the tokens that services hand out as secrets. A
// token that begins with one, at a word's start, is a secret when at
// least 8 characters follow and one of them is a digit: "sk-learn" and
// "task-list" are not.
var secretPrefixes = []string{
	"sk-", "sk_live_", "sk_test_", "rk_live_", "rk_test_",
	"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_", "glpat-",
	"xoxb-", "xoxp-", "xoxa-", "xoxr-", "xapp-",
	"hf_", "npm_", "pypi-", "dop_v1_", "shpat_", "dckr_pat_", "CCIPAT_",
	"AKIA", "ASIA", "AIza", "ya29.", "GOCSPX-",
	"xkeysib-", "xsmtpsib-", "FLWSECK-", "FLWSECK_TEST-",
}

// secretNames are the words that name a secret, alone or in a longer name:
// "API key", DB_PASSWORD, PGPASSWORD, clientSecret. One of them followed by
// "=", ":", "is" or "was" and a value of 8 characters or more (a password's
// may be 6) that mixes letters with digits or signs is a secret kept with
// its name: "password: hunter22" (namedValue). 1Password, which keeps them,
// is found so as to be passed over.
var secretNames = regexp.MustCompile(`(?i)1password|(?:api|access|secret|private)[ _-]?key|passw(?:or)?d|passphrase|pass|pwd|secret|token|credentials?`)

// harmlessNames are names that hold such a word and name no secret: a
// public key, a cache's key, a coin's address ("the token's mint"), the
// tokens a model reads and writes, and what a chart calls the name of a
// secret (existingSecret).
var harmlessNames = regexp.MustCompile(`(?i)(?:public|cache|foreign|partition|sort|object|row|idempotency)[ _-]?keys?|` +
	`tokens?(?:'s)?[ _/-](?:mint|address|contract|program|account)|` +
	`(?:first|next|last|eos|bos|pad|stop|max)[_-]?tokens?|\b\d[\d.,]*[km]?\s+tokens\b|existing[_-]?secret`)

// withoutHarmless is text with "-" for the letters of harmlessNames where one
// begins (an ESCROW_KEY is no row's key), every other byte where it was.
func withoutHarmless(text string) string {
	low := lowerASCII(text)
	if !slices.ContainsFunc([]string{"key", "token", "secret"}, func(w string) bool { return strings.Contains(low, w) }) {
		return text // each of them has one of these in it, and is slow to look for
	}
	b := []byte(text)
	for _, at := range harmlessNames.FindAllStringIndex(text, -1) {
		if i := at[0]; i == 0 || !wordByte(text[i-1]) || strings.IndexByte("_0123456789", text[i-1]) >= 0 || camel(text, i) {
			copy(b[i:], bytes.Repeat([]byte("-"), at[1]-i))
		}
	}
	return string(b)
}

// urlPassword is the password in a URL: postgres://app:hunter22@db/app.
var urlPassword = regexp.MustCompile(`://[^/\s:@]*:([^/\s@]+)@`)

// secretIn says why an input may not be kept, when what its ops would keep,
// or its code, holds what looks like a secret; "" when nothing does, or when
// it keeps nothing. The code is looked at since the journal keeps it. What
// an input takes out of mem is not looked for: the agent may erase a secret.
func secretIn(ops []memOp, code string) string {
	if len(ops) == 0 {
		return ""
	}
	const inCode = "the input's code"
	lines, comments := readCode(code)
	var said []string // the texts the comments say are no secret
	for _, c := range comments {
		toks, words := randomTokens(c)
		if word := speaksOfSecret(words); word == "" {
			// All it names: what looks random behind a name (SESSION=…) may
			// not by itself.
			said = append(said, tokens(c)...)
		} else if len(toks) > 0 {
			return randomRefusal(toks[0], "its comment", word)
		}
	}

	inOps := map[string]bool{} // the random-looking texts the ops may keep
	for _, op := range ops {
		kind := cmp.Or(op.Field, op.Kind)
		texts, about := []string{op.New, op.Name}, op.New
		switch op.Kind {
		case "forget":
			continue
		case "redact":
			// Its text is taken out of the journaled code too.
			for i := range lines {
				lines[i].text = strings.ReplaceAll(lines[i].text, op.Old, " ")
			}
			continue
		case "add":
			kind = "todo"
		case "fact", "rule":
			// Its name says what its text is, and of a text of one word it
			// is the value. A todo's says what the work is.
			about = op.Name + " " + op.New
			if !strings.ContainsAny(op.New, " \t\n") {
				texts = append(texts, op.Name+": "+op.New)
				about = op.Name + ": " + op.New
			}
		}
		where := func(secret string) string {
			if repeats(op.Name, secret) {
				return "the name of a " + kind
			}
			return "the " + kind + " " + op.Name
		}
		for _, text := range texts {
			if what, secret := knownSecret(text); what != "" {
				return secretRefusal(what, secret, where(secret))
			}
		}
		toks, words := randomTokens(about)
		word := speaksOfSecret(words)
		for _, tok := range toks {
			if word != "" || !covers(said, tok) {
				return randomRefusal(tok, where(tok), word)
			}
			inOps[tok] = true
		}
	}

	var all strings.Builder
	for _, line := range lines {
		all.WriteString(line.text + "\n")
	}
	if what, secret := knownSecret(all.String() + strings.Join(comments, "\n")); what != "" {
		return secretRefusal(what, secret, inCode)
	}
	for _, line := range lines {
		toks, words := randomTokens(line.text)
		if len(toks) == 0 {
			continue
		}
		_, outside := randomTokens(line.outside)
		inLine, besideOp := speaksOfSecret(words), speaksOfSecret(outside)
		for _, tok := range toks {
			word := inLine
			if inOps[tok] {
				word = besideOp // the words it is kept in were looked at with its op
			}
			if word != "" || !covers(said, tok) {
				return randomRefusal(tok, inCode, word)
			}
		}
	}
	return ""
}

// repeats says whether an item's name holds the start of a secret: a todo is
// named by its title, in small letters and with "-" for a sign.
func repeats(name, secret string) bool {
	plain := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
				return unicode.ToLower(r)
			}
			return -1
		}, s)
	}
	start := plain(secret)
	return start != "" && strings.Contains(plain(name), start[:min(8, len(start))])
}

// secretRefusal is what the model is told, with the secret cut short.
func secretRefusal(what, secret, where string) string {
	return fmt.Sprintf("mem keeps no secrets, and this input would keep what looks like %s (%s, in %s), so nothing of it was kept. "+
		"Keep only that the secret exists and where the person keeps it, never its value: for example "+
		`mem.Fact("staging-api-key", "the person keeps it; ask them when it is needed").`, what, cut(secret), where)
}

// madeAtRandom is what a text is called that only looks made at random.
const madeAtRandom = "a key or token made at random"

// randomRefusal is what the model is told of such a text, tok: how to keep
// it if it is no secret, and, when it stands in words that speak of one,
// that it must be said without word, the one that does.
func randomRefusal(tok, where, word string) string {
	how := "run the input again with a line in it for each such text"
	if word != "" {
		where += fmt.Sprintf(", which says %q", word)
		how = fmt.Sprintf("say what it is without %q, and ", word) + how
	}
	return fmt.Sprintf("mem keeps no secrets, and this input would keep what looks like %s (%s, in %s), so nothing of it was kept. "+
		"If it is one, keep only that it exists and where the person keeps it. "+
		"If it is not (a model's name, a public key or address, a hash, an id), %s: `// not a secret: <the whole text>`.", madeAtRandom, cut(tok), where, how)
}

// looksSecret says what kind of secret text holds, if it seems to hold
// one, and the start of it, cut short; "" when it does not.
func looksSecret(text string) (what, shown string) {
	if what, secret := knownSecret(text); what != "" {
		return what, cut(secret)
	}
	for tok := range randomIn(text) {
		return madeAtRandom, cut(tok)
	}
	return "", ""
}

// knownSecret is looksSecret for what is known for a secret by its form or
// by the name before it, and gives the secret whole, or the start of a long
// one.
func knownSecret(text string) (what, secret string) {
	if text == "" {
		return "", ""
	}
	if i := strings.Index(text, "-----BEGIN"); i >= 0 && strings.Contains(text[i:], "PRIVATE KEY-----") {
		return "a private key", text[i:]
	}
	if first, ok := seedPhrase(text); ok {
		return "a wallet's recovery phrase (seed words)", first
	}
	names := withoutHarmless(text)
	if tok, ok := hexKey(names); ok {
		return "a private key in hex", tok
	}
	for _, tok := range tokens(text) {
		for _, p := range secretPrefixes {
			if rest, ok := strings.CutPrefix(tok, p); ok && len(rest) >= 8 && strings.ContainsAny(rest, "0123456789") {
				return "an API key or token", tok
			}
		}
		if jwt(tok) {
			return "a signed token (JWT)", tok
		}
	}
	var denied [][]int
	at := secretNamesIn(names)
	if len(at) > 0 {
		denied = denials.FindAllStringIndex(names, -1)
	}
	for _, at := range at {
		name, value := names[at[0]:at[1]], namedValue(names, at[0], at[1])
		if value == "" {
			continue
		}
		// A long random text called "not an API key", or a token, which may
		// be a coin, is left to the guess: its refusal says how to keep it.
		no := slices.ContainsFunc(denied, func(d []int) bool { return d[0] <= at[0] && at[0] < d[1] })
		if (no || strings.EqualFold(name, "token")) && slices.ContainsFunc(tokens(value), func(tok string) bool { return random(tok, spokenTurns) }) {
			continue
		}
		return named(name) + " with its value", value
	}
	for _, m := range urlPassword.FindAllStringSubmatch(text, -1) {
		if len(m[1]) >= 8 && secretValue(m[1]) {
			return "a password in a URL", m[1]
		}
	}
	return "", ""
}

// secretNamesIn is where secretNames stand in text.
func secretNamesIn(text string) [][]int {
	low := lowerASCII(text)
	if !slices.ContainsFunc([]string{"pass", "pwd", "key", "secret", "token", "credential"}, func(w string) bool { return strings.Contains(low, w) }) {
		return nil // each of them has one of these in it, and is slow to look for
	}
	return secretNames.FindAllStringIndex(text, -1)
}

// The BIP-0039 English word list, the 2048 words wallets write a recovery
// (seed) phrase in: bip39english.txt, whose SHA-256 is the one BIP-0039
// gives, 2f5eed53a4727b4bf8880d8f3f199efc90e58503646d9ff8eff3a2ed3b24dbda,
// as trezor/python-mnemonic carries it (MIT, LICENSE-BIP39.txt).
//
//go:embed bip39english.txt
var bip39Text string

// bip39 is the word list as a set.
var bip39 = sync.OnceValue(func() map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.Fields(bip39Text) {
		words[w] = true
	}
	return words
})

// seedPhraseWords is how many words of the list in a row make a recovery
// phrase: the shortest a wallet writes is twelve.
const seedPhraseWords = 12

// seedPhrase says whether text holds a wallet's recovery phrase, and its
// first word: twelve or more words of the BIP-0039 list in a row, numbers
// between them aside, as a phrase is often written down ("1. legal 2.
// winner …"). The gno review of 2026-11-19 found mem kept a 24-word one.
// Prose does not run so: the words it is held together by (the, and, of,
// to, is) are not in the list.
func seedPhrase(text string) (first string, ok bool) {
	words := bip39()
	run := 0
	for _, f := range strings.FieldsFunc(lowerASCII(text), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) {
		switch {
		case strings.Trim(f, "0123456789") == "":
			// A number between the words.
		case words[f]:
			if run == 0 {
				first = f
			}
			if run++; run >= seedPhraseWords {
				return first, true
			}
		default:
			run = 0
		}
	}
	return "", false
}

// keyWords are the words that, in a text that holds a 64-digit hex number,
// say it is a key and not a hash: a private key is written so, and a
// digest of a file is too.
var keyWords = []string{"priv", "secret", "seed", "wallet", "signing", "mnemonic", "keystore", "key"}

// hexKey says whether text holds a private key written in hex, and the
// key: 64 hex digits (0x before them or not) in a text that also names a
// key. A sha256 digest alone, a checksum, is not one.
func hexKey(text string) (string, bool) {
	var found string
	for _, tok := range tokens(text) {
		hex := strings.TrimPrefix(strings.TrimPrefix(tok, "0x"), "0X")
		if len(hex) == 64 && strings.Trim(strings.ToLower(hex), "0123456789abcdef") == "" {
			found = tok
			break
		}
	}
	if found == "" {
		return "", false
	}
	lower := lowerASCII(text)
	for _, w := range keyWords {
		for at := 0; ; {
			i := strings.Index(lower[at:], w)
			if i < 0 {
				break
			}
			i += at
			at = i + len(w)
			// The start of a word, in a longer name too ("private",
			// deployerPrivateKey), not the inside of one ("designing"). But
			// "key" stands alone: a partitionKey is no key.
			if i == 0 || !wordByte(text[i-1]) || w != "key" && (text[i-1] == '_' || camel(text, i)) {
				return found, true
			}
		}
	}
	return "", false
}

// lowerASCII is text with its ASCII capitals made small, every byte where
// it was, so that a place found in it is the same place in text.
func lowerASCII(text string) string {
	b := []byte(text)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// wordByte says whether c is part of a word or a name: an ASCII letter, a
// digit or "_".
func wordByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// camel says whether a word begins at i with a capital, inside a longer
// name: clientSecret, s3Secret.
func camel(text string, i int) bool {
	upper := func(c byte) bool { return 'A' <= c && c <= 'Z' }
	return i > 0 && upper(text[i]) && wordByte(text[i-1]) && !upper(text[i-1])
}

// nameAround is where the name that text[from:to] is part of begins and
// ends. A name is not longer than 100 characters each way.
func nameAround(text string, from, to int) (int, int) {
	first, last := max(0, from-100), min(len(text), to+100)
	for from > first && wordByte(text[from-1]) {
		from--
	}
	for to < last && wordByte(text[to]) {
		to++
	}
	return from, to
}

// named is how a secret's name is said: "a password", "an API key".
func named(name string) string {
	name = lowerASCII(name)
	if of, ok := strings.CutSuffix(name, "key"); ok {
		name = strings.TrimRight(of, " _-") + " key"
	}
	switch name {
	case "api key":
		return "an API key"
	case "access key":
		return "an access key"
	case "credentials":
		return "a credential"
	case "pass", "pwd", "passwd":
		return "a password"
	}
	return "a " + name
}

// tokens are the runs of characters a key or token is made of. A "=" ends
// one, as in NAME=value, unless it pads it.
func tokens(text string) []string {
	var toks []string
	for _, run := range strings.FieldsFunc(text, func(r rune) bool { return !tokenRune(r) }) {
		body := strings.TrimRight(run, "=")
		parts := strings.FieldsFunc(body, func(r rune) bool { return r == '=' })
		if len(parts) > 0 {
			parts[len(parts)-1] += run[len(body):]
		}
		toks = append(toks, parts...)
	}
	return toks
}

// tokenRune says whether r can stand in a key or token.
func tokenRune(r rune) bool {
	return r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_-.+/=", r))
}

// namedValue is the value that the secret's name at text[from:to] is given,
// when it looks like one (secretValue).
func namedValue(text string, from, to int) string {
	name := lowerASCII(text[from:to])
	begin, end := nameAround(text, from, to)
	switch {
	case name == "1password":
		return ""
	case name == "pass" || name == "pwd":
		// DB_PASS, db-pwd and dbPass name one; "the tests pass: …" does not.
		if from == 0 || text[from-1] != '_' && text[from-1] != '-' && !camel(text, from) {
			return ""
		}
	}
	// "tokens", SECRET_NAME and password_hash name none; "passwords" and
	// DB_PASSWORD_PROD do.
	if rest := text[to:end]; rest != "" && !whichOne.MatchString(rest) && !(rest == "s" && strings.HasPrefix(name, "passw")) {
		return ""
	}
	value, quoted := valueAfter(text[end:])
	least := 8
	if (strings.HasPrefix(name, "pass") || name == "pwd") && shortPassword.MatchString(value) {
		least = 6
	}
	if len(value) < least || !secretValue(value) {
		return ""
	}
	// A key or a token has no brackets in it. A password may, but not where
	// code or a schema has it as part of a longer name in small letters.
	whole := text[begin:end]
	inCode := len(whole) > to-from && strings.ToUpper(whole) != whole
	if strings.HasSuffix(name, "key") || name == "token" || strings.HasPrefix(name, "credential") {
		inCode = true
	}
	if inCode && !quoted && codeValue.MatchString(value) {
		return ""
	}
	return value
}

// whichOne is what follows a secret's name when there are several of it.
var whichOne = regexp.MustCompile(`^(?i:_(?:prod|production|staging|dev|test|ci|\d+))$`)

// shortPassword is a password of fewer than 8 characters: "hunter2", but not
// "24-char" or "1500us".
var shortPassword = regexp.MustCompile(`^[A-Za-z]+\d+$`)

// valueAfter is the value that follows a secret's name, and whether it is in
// quotes: after what closes the name ("] in an index) and spaces, one of "=",
// ":", "is" or "was", and spaces again, the next run of characters without a
// space, to the end of its quotes when it is in quotes, and without what a
// sentence ends it with. After ":=", "=>" and "==", which are code's, only
// what is in quotes is a value.
func valueAfter(s string) (value string, quoted bool) {
	s = s[:min(len(s), 256)] // no more of a long line for each name in it
	ends := " \t\n"
	if strings.HasPrefix(s, "\"") {
		ends += "," // JSON, where a value may end with no space after it
	}
	s = strings.TrimLeft(s, "\"'`] \t")
	assigned := false
	switch {
	case strings.HasPrefix(s, "::"):
		return "", false // Rust's Secret::from_str(s)
	case strings.HasPrefix(s, ":="), strings.HasPrefix(s, "=>"), strings.HasPrefix(s, "=="):
		s, assigned = s[2:], true
	case strings.HasPrefix(s, "="), strings.HasPrefix(s, ":"):
		s = s[1:]
	case strings.HasPrefix(s, "is "), strings.HasPrefix(s, "was "):
		_, s, _ = strings.Cut(s, " ")
	default:
		return "", false
	}
	s = strings.TrimLeft(s, " \t")
	if len(s) > 1 && s[0] == '[' && (s[1] == '"' || s[1] == '\'') {
		s = s[1:] // the first of a list
	}
	if s != "" && strings.ContainsRune("\"'`", rune(s[0])) {
		ends = " \t\n" + s[:1]
		s, quoted = s[1:], true
	} else if assigned {
		return "", false
	}
	if i := strings.IndexAny(s, ends); i >= 0 {
		s = s[:i]
	}
	const stops = "\"'`,;:."
	s = strings.Trim(s, stops)
	for _, b := range []string{"()", "[]", "{}"} {
		if strings.HasSuffix(s, b[1:]) && !strings.Contains(s, b[:1]) {
			s = strings.TrimRight(s, b[1:]+stops)
		}
	}
	return s, quoted
}

// noValue finds what stands in a secret's place and is none: a variable
// ($X, or ${X} within), a place for one (<base58_key>, {password}, but not
// <hunter22>), "(redacted)", a model's own <|im_end|>, the beginning of a
// list or an object in JSON, a name with its version (DEPLOY_TOKEN_V2), a
// call or a literal of a package's in code (hex.EncodeToString(b), but not
// "Xk9(mP2$vL", a password), a count or a measure (24-characters, 1234.5ms),
// a way to write it (base64, argon2id), a key's file (id_ed25519), and
// 1Password or a place in it.
var noValue = regexp.MustCompile(`^\$|\$\{|^[<({\[%](?:[^0-9]*|\w+(?:[_-]\w+)+)[>)}\]%]$|^[\[{]["\[{\]}]|` +
	`^[A-Z]+(?:_[A-Z]+)*_V\d+$|^[&*]?[A-Za-z_]{3,}\d*(?:\.[A-Za-z_]{2,}\d*)+[({\[]|` +
	`^\d+-(?:char|word|day|bit|byte|digit)[a-z]*$|^\d+\.\d+[A-Za-z%/]{1,5}$|` +
	`^(?i:base|sha|argon|pbkdf|aes|rsa)\d+(?:url|id)?$|^id_ed25519|^(?i:in-)?(?i:1password)(?:'s|[:/].*)?$`)

// codeValue is what code gives a name, what it computes, or a type:
// get_token(user), tokens[i+1], Option<String>, VARCHAR(255).
var codeValue = regexp.MustCompile(`^[&*]?[A-Za-z_][\w.:]*[(<\[{]`)

// secretValue says whether a value after a secret's name, long enough for
// one, is one: letters with digits or with signs other than those that join
// a name's parts (".", "-", "_", ":"), and neither a path nor what says
// where a secret is (noValue). "session.expiry.mac" and "STAGING_TOKEN"
// say so too; "hunter22" and "hunter!!" are secrets. A path has no such
// sign as "!" in it and turns seldom from one kind of character to another,
// as a random text with a "/" in it does often (kindTurns).
func secretValue(v string) bool {
	if noValue.MatchString(v) {
		return false
	}
	if n, _ := kindTurns(v); strings.ContainsAny(v, "/\\") && !strings.ContainsAny(v, "!$*^|;()[]{}<>") && 5*n < len(v) {
		return false
	}
	var letter, digit, sign bool
	for _, r := range v {
		switch {
		case unicode.IsLetter(r):
			letter = true
		case unicode.IsDigit(r):
			digit = true
		case !strings.ContainsRune(".-_:", r):
			sign = true
		}
	}
	return letter && (digit || sign)
}

// jwt says whether tok is a JSON Web Token: three parts of base64, the
// first a JSON object.
func jwt(tok string) bool {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 || !strings.HasPrefix(parts[0], "eyJ") {
		return false
	}
	for _, p := range parts {
		if len(p) < 10 {
			return false
		}
	}
	return true
}

// given finds a name and the text it is given: NAME=text, "name": "text",
// names: ["text", the name is text, Authorization: Bearer text.
var given = regexp.MustCompile(`([\w.-]+)["'\x60\]]*(?:\s*(?::=|=>|==|[:=])|\s+(?:is|was)\s)\s*[\["'\x60]*(?:(?i:bearer|basic|token)\s+)?([\w.+/-]+=*)`)

// address is a gno account's, or another chain's of its kind, or Ethereum's,
// which is public whatever name it is given.
var address = regexp.MustCompile(`^(?:[a-z]{1,16}1[02-9ac-hj-np-z]{38}|0x[0-9a-fA-F]{40})$`)

// randomIn are the texts in text that look like keys made at random. Of a
// text that a name is given less will do: behind a name that speaks of a
// secret, 16 characters that turn at one place in five; and where text is
// long and mixed, together with its name if they are written as one
// (NAME=text), anything behind such a name, and behind another 16 that turn
// at one place in four. So nothing that item 46's guess refused is kept
// right behind a name that speaks of a secret, but an address.
func randomIn(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		// Few texts need these, and they are slow to find.
		names := sync.OnceValue(func() string { return withoutHarmless(text) })
		spoken := sync.OnceValue(func() bool { return speaksOfSecret(names()) != "" })
		for _, tok := range tokens(text) {
			if random(tok, spokenTurns) && (random(tok, bareTurns) || spoken()) && !yield(tok) {
				return
			}
		}
		var from, to int // the run of characters that a value is in
		var long bool
		for at := 0; ; {
			m := given.FindStringSubmatchIndex(text[at:])
			if m == nil {
				return
			}
			begin, value := at+m[2], text[at+m[4]:at+m[5]]
			at += m[4] // a value may be a name: "in .env: MASTER_KEY=…"
			if at >= to {
				for from = at; from > 0 && tokenRune(rune(text[from-1])); from-- {
				}
				for to = at; to < len(text) && tokenRune(rune(text[to])); to++ {
				}
				long = longAndMixed(text[from:to])
			}
			if address.MatchString(value) {
				continue
			}
			if (long && turning(hexRun.ReplaceAllString(value, "-"), 4) ||
				(long || turning(value, 5)) && speaksOfSecret(names()[begin:at]) != "") && !yield(value) {
				return
			}
		}
	}
}

// ownWords are the words for a secret that a random-looking text is read
// for itself: password-<text>, secret_<text>.
var ownWords = regexp.MustCompile(`(?i)passw(?:or)?d|passphrase|secret|credential|(?:api|access|private)[_-]?key`)

// randomTokens are the texts of randomIn, and words is what text says beside
// them.
func randomTokens(text string) (toks []string, words string) {
	var pairs []string // each text, and what stands for it in words
	seen := map[string]bool{}
	for tok := range randomIn(text) {
		if !seen[tok] {
			seen[tok] = true
			toks = append(toks, tok)
			pairs = append(pairs, tok, " "+strings.Join(ownWords.FindAllString(tok, -1), " ")+" ")
		}
	}
	return toks, strings.NewReplacer(pairs...).Replace(text)
}

// randomLength is how long a text is that is looked at for a key made at
// random by itself: a shorter one, a name or an id, can look as random.
const randomLength = 32

// bareTurns is at how many places some 16 characters in a row of a key turn
// from one kind of character to another, and spokenTurns where the text
// speaks of a secret (measured, spec/DECISIONS.md item 488).
const bareTurns, spokenTurns = 7, 5

// hexRun is a hash, an address or a UUID in hex, which is no key's look
// unless a name says so (hexKey, randomIn).
var hexRun = regexp.MustCompile(`[0-9a-fA-F-]{16,}`)

// random says whether tok looks like a key made at random, or holds one:
// whether some 32 characters in a row of it have capitals, small letters and
// digits in them, and turn from one to another at more than one place in
// four, or some 16 do at turns places. A path or a URL does not.
func random(tok string, turns int) bool {
	if len(tok) < randomLength || strings.Count(tok, "/") > 2 {
		return false
	}
	tok = hexRun.ReplaceAllString(tok, "-")
	has := func(i, long, least int) bool {
		if i+long > len(tok) {
			return false
		}
		n, mixed := kindTurns(tok[i : i+long])
		return mixed && n >= least
	}
	for i := range len(tok) {
		if has(i, 32, 9) || has(i, 16, turns) {
			return true
		}
	}
	return false
}

// turning says whether v is 16 characters or more, with a digit, that turn
// from one kind to another at one place in every so many. Random hex does,
// at nearly half of them.
func turning(v string, every int) bool {
	n, _ := kindTurns(v)
	return len(v) >= 16 && strings.ContainsAny(v, "0123456789") && every*n >= len(v)
}

// longAndMixed says whether s is 32 characters or more with capitals, small
// letters and digits in it, and no path or URL: most of item 46's guess.
func longAndMixed(s string) bool {
	_, mixed := kindTurns(s)
	return mixed && len(s) >= randomLength && strings.Count(s, "/") <= 2
}

// kindTurns is how often s turns from one kind of character to another, and
// whether it has all three in it: capitals, small letters and digits. Random
// text turns at four places in ten or so. A name turns seldom: a capital
// begins a word of it and a sign parts two, which are no turns, and its
// digits stand together.
func kindTurns(s string) (n int, mixed bool) {
	const capital, small, digit, sign = 0, 1, 2, 3
	var has [4]bool
	last := sign
	for i := range len(s) {
		k := sign
		switch c := s[i]; {
		case 'A' <= c && c <= 'Z':
			k = capital
		case 'a' <= c && c <= 'z':
			k = small
		case '0' <= c && c <= '9':
			k = digit
		}
		if k != last && k != sign && last != sign && !(last == capital && k == small) {
			n++
		}
		has[k], last = true, k
	}
	return n, has[capital] && has[small] && has[digit]
}

// cut is the start of a secret, enough to say which it is.
func cut(s string) string {
	if utf8.RuneCountInString(s) <= 6 {
		return "…"
	}
	return string([]rune(s)[:5]) + "…"
}
