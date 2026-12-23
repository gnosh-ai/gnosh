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
	"go/scanner"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A wallet's public address or a playlist's id looks as random as a key,
// and only who keeps it can tell. So the agent may say that such a text is
// no secret, in a comment of its input: "// not a secret: " and the whole
// text. It holds for a text that only looks made at random, never for one
// known for a secret by its form or by the name before it, nor for one kept
// in words that speak of a key or a password (spec/DECISIONS.md item 488).
// The journal keeps the comment with the code.

// notSecret is that comment, and what it says.
var notSecret = regexp.MustCompile(`(?is)^(?://|/\*)\s*not (?:a )?secret:?(.*)`)

// secretWords finds a word for a secret in a text, also as a part of a name:
// "the API keys", hf_token, deployKey, "SSHPASS=" (but "PASS: TestX" is a
// test's).
var secretWords = regexp.MustCompile(`(?i:passw|passphrase|passcode|pwd|[_-]pass(?:[^a-z]|$)|secret|credential|mnemonic|tokens?(?:[^a-z]|$)|` +
	`pass(?:_\w+)?["'\x60\]]*\s*=|(?:key|auth|pw)(?:_\w+)?["'\x60\]]*(?:\s*[:=]|\s+(?:is|was)\s)|` +
	`(?:api|auth|ssh|priv)keys?(?:[^a-z]|$)|(?:^|[^a-z])(?:keys?|creds?|pw|pswd?|psk|pat|jwt|hmac|salt|auth|authorization|bearer|cookie|private|recovery|seed)(?:[^a-z]|$))|` +
	`[a-z0-9](?:Key|Pass|Auth|Cred)s?(?:[^a-z]|$)`)

// denials find such a word where it is said that a text is none: "not an API
// key", "isn't a token or a password".
var denials = func() *regexp.Regexp {
	const secret = `(?:(?:api|private|secret|access|auth)[ _-]?)?(?:key|password|token|secret|credential)\b`
	return regexp.MustCompile(`(?i)\b(?:not|isn't)\s+an?\s+` + secret + `(?:\s+n?or\s+(?:an?\s+)?` + secret + `)*`)
}()

// speaksOfSecret is the word with which text speaks of a key, a password, a
// token or the like, with the name it is part of; "" when it does not.
func speaksOfSecret(text string) string {
	text = denials.ReplaceAllString(withoutHarmless(text), " ")
	at := secretWords.FindStringIndex(text)
	if at == nil {
		return ""
	}
	from := at[0]
	for !wordByte(text[from]) {
		from++
	}
	from, to := nameAround(text, from, from+1)
	return strings.Trim(text[from:to], "_")
}

// covers says whether tok is one of said, the texts the agent says are no
// secret, or the beginning of one: mem cuts a long text short.
func covers(said []string, tok string) bool {
	const edges = ".-_/+="
	tok = strings.Trim(tok, edges)
	return slices.ContainsFunc(said, func(s string) bool { return strings.HasPrefix(strings.Trim(s, edges), tok) })
}

// codeSays reports whether one string of code holds text word for word, runs
// of spaces and line breaks counted as one space.
func codeSays(code, text string) bool {
	text = strings.Join(strings.Fields(text), " ")
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile("", -1, len(code)), []byte(code), nil, 0)
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return false
		}
		if tok != token.STRING {
			continue
		}
		if v, err := strconv.Unquote(lit); err == nil && strings.Contains(strings.Join(strings.Fields(v), " "), text) {
			return true
		}
	}
}

// codeLine is a line of an input's code: its text, with what is in its
// strings as it reads, so that a text in one is the text mem would keep; and
// what of it stands outside its strings.
type codeLine struct{ text, outside string }

// readCode reads code, which ran, line by line. A string or a comment of
// several lines is of the line it begins on. The comments that say a text
// is no secret stand in no line: what they say is comments.
func readCode(code string) (lines []codeLine, comments []string) {
	var s scanner.Scanner
	file := token.NewFileSet().AddFile("", -1, len(code))
	s.Init(file, []byte(code), nil, scanner.ScanComments)
	for at := 0; ; {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return lines, comments
		}
		if n := file.Line(pos); n != at {
			lines, at = append(lines, codeLine{}), n
		}
		line := &lines[len(lines)-1]
		switch tok {
		case token.SEMICOLON:
			continue
		case token.COMMENT:
			if m := notSecret.FindStringSubmatch(lit); m != nil {
				comments = append(comments, m[1])
				continue
			}
		case token.STRING:
			if v, err := strconv.Unquote(lit); err == nil {
				line.text += ` "` + v + `"`
				continue
			}
		}
		if lit == "" {
			lit = tok.String()
		}
		line.text += " " + lit
		line.outside += " " + lit
	}
}
