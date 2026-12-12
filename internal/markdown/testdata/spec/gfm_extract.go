//go:build ignore

// gfm_extract pulls the numbered examples out of the rendered GitHub
// Flavored Markdown specification (the HTML page) into the JSON shape
// CommonMark publishes: a list of {markdown, html, example, section}.
//
//	go run gfm_extract.go gfm.html > gfm-0.29.json
//
// The JSON is laid out as gfm-0.29.json is: a space of indent a level, and
// the characters past ASCII as they are.
package main

import (
	"bufio"
	"fmt"
	"html"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	heading = regexp.MustCompile(`(?s)<h[12] id="[^"]*"[^>]*>(.*?)</h[12]>`)
	example = regexp.MustCompile(`(?s)<div class="example" id="example-(\d+)">.*?` +
		`<pre><code class="language-markdown">(.*?)</code></pre>.*?` +
		`<pre><code class="language-html">(.*?)</code></pre>`)
	tag    = regexp.MustCompile(`<[^>]*>`)
	number = regexp.MustCompile(`(?s)<span class="number">.*?</span>`)
)

// plain is the text of an example's block: the spaces the page marks as
// spaces, no tags, the character references read, and the arrows that
// show tabs made tabs again.
func plain(s string) string {
	s = strings.ReplaceAll(s, `<span class="space"> </span>`, " ")
	s = tag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.ReplaceAll(s, "→", "\t")
}

// title is a heading's text, without its section number, with single
// spaces.
func title(s string) string {
	s = number.ReplaceAllString(s, "")
	s = tag.ReplaceAllString(s, "")
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}

// quote writes s as a JSON string: the quote, the backslash and the
// control characters escaped, and nothing else.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if r < ' ' {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run gfm_extract.go gfm.html > gfm.json")
		os.Exit(2)
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "gfm_extract:", err)
		os.Exit(1)
	}
	if !utf8.Valid(data) {
		fmt.Fprintln(os.Stderr, "gfm_extract:", os.Args[1], "is not UTF-8")
		os.Exit(1)
	}
	page := string(data)
	type mark struct {
		pos  int
		name string
	}
	var marks []mark
	for _, m := range heading.FindAllStringSubmatchIndex(page, -1) {
		marks = append(marks, mark{m[0], title(page[m[2]:m[3]])})
	}
	w := bufio.NewWriter(os.Stdout)
	open := "["
	for _, m := range example.FindAllStringSubmatchIndex(page, -1) {
		section := ""
		for _, k := range marks {
			if k.pos > m[0] {
				break
			}
			section = k.name
		}
		n, err := strconv.Atoi(page[m[2]:m[3]])
		if err != nil {
			fmt.Fprintln(os.Stderr, "gfm_extract:", err)
			os.Exit(1)
		}
		fmt.Fprintf(w, "%s\n {\n  \"markdown\": %s,\n  \"html\": %s,\n  \"example\": %d,\n  \"section\": %s\n }",
			open, quote(plain(page[m[4]:m[5]])), quote(plain(page[m[6]:m[7]])), n, quote(section))
		open = ","
	}
	if open == "[" {
		w.WriteString("[]\n")
	} else {
		w.WriteString("\n]\n")
	}
	if err := w.Flush(); err != nil {
		fmt.Fprintln(os.Stderr, "gfm_extract:", err)
		os.Exit(1)
	}
}
