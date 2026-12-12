// Command unseen lists invisible, control and bidirectional characters
// written literally in gnosh's own Go sources.
//
// A source file should show everything it holds: such a character belongs in
// a string as an escape (\x00, or a \u escape), where a reader can see it.
// Carried and third-party code and test data are left alone. Run it from
// anywhere in the repository:
//
//	go run ./tools/audit/unseen                           # lists them; exit 1 if any
//	go run ./tools/audit/unseen --allow internal/markdown # skip a directory
//
// A character is listed when it is a format, control, private-use or
// surrogate character, a line or paragraph separator, or one of the spaces
// U+00A0, U+2007, U+202F and U+3000; tabs and line ends are not. Lines end at
// \n, \r\n and \r, as Python's text files read them, which the earlier
// script was.
//
// Emoji joined by U+200D in a test's sample text are a judgement call: write
// them as escapes too, so a diff shows what changed.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"
)

var skip = []string{"internal/gnovm/", "internal/gnochain/", "internal/swarm/", "gno/"}

func unseen(r rune) bool {
	if r == '\t' || r == '\n' {
		return false
	}
	switch r {
	case 0x00a0, 0x2007, 0x202f, 0x3000:
		return true
	}
	return unicode.In(r, unicode.Cf, unicode.Cc, unicode.Co, unicode.Cs, unicode.Zl, unicode.Zp)
}

// root is the repository: the folder three above this file, as the script
// found it, or else the one git names for the current folder.
func root() string {
	if _, file, _, ok := runtime.Caller(0); ok {
		r := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(file))))
		if st, err := os.Stat(filepath.Join(r, "go.mod")); err == nil && !st.IsDir() {
			return r
		}
	}
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "unseen: run it inside the repository")
		os.Exit(2)
	}
	return strings.TrimSpace(string(out))
}

func main() {
	var allow []string
	if len(os.Args) > 1 && os.Args[1] == "--allow" {
		for _, a := range os.Args[2:] {
			allow = append(allow, strings.TrimRight(a, "/")+"/")
		}
	}
	top := root()
	out, err := exec.Command("git", "-C", top, "ls-files", "-z", "-co", "--exclude-standard", "*.go").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "unseen: git ls-files:", err)
		os.Exit(2)
	}
	total := 0
	for _, f := range strings.Split(string(out), "\x00") {
		if f == "" || hasPrefix(f, skip) || hasPrefix(f, allow) || strings.Contains(f, "/testdata/") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(top, f))
		if err != nil {
			continue // deleted in the working tree, not yet committed
		}
		if !utf8.Valid(data) {
			fmt.Fprintf(os.Stderr, "unseen: %s is not UTF-8\n", f)
			os.Exit(2)
		}
		text := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
		for n, line := range strings.SplitAfter(text, "\n") {
			var bad []string
			for _, r := range line {
				if unseen(r) {
					bad = append(bad, fmt.Sprintf("U+%04X", r))
				}
			}
			if len(bad) > 0 {
				total += len(bad)
				fmt.Printf("%s:%d: %s\n", f, n+1, strings.Join(bad, " "))
			}
		}
	}
	if total > 0 {
		fmt.Printf("%d character(s) a reader cannot see\n", total)
		os.Exit(1)
	}
}

func hasPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
