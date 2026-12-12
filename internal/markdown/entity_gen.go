//go:build ignore

// entity_gen writes entity.go: the named character references of HTML 4.01
// (the 252 that the three entity sets of its section 24 declare) and
// "apos", which XML and HTML5 added.
//
//	go run entity_gen.go -fetch
//
// The entity sets are read from -dir; with -fetch, any that is missing is
// first downloaded there from www.w3.org. Each is checked against the
// SHA-256 recorded below before it is read, so the table can only come
// from the files this program names. The table is written to -o, entity.go
// unless it says otherwise ("-" for standard output).
//
// HTML5's list of named references (https://html.spec.whatwg.org/entities.json)
// has all of these names, but gives two of them other characters: lang and
// rang stand there for U+27E8 and U+27E9, where HTML 4.01 has U+2329 and
// U+232A.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"
)

// baseURL is where the HTML 4.01 recommendation publishes its entity sets.
const baseURL = "https://www.w3.org/TR/html401/"

// sets are the three entity sets of section 24, each with the SHA-256 its
// contents must have.
var sets = []struct{ name, sha256 string }{
	{"HTMLlat1.ent", "bfb513fc45ce86e68361f3a11893bcbd1063c585ef693939a5a70014ef89fe4a"},
	{"HTMLsymbol.ent", "b0d99924bd738f4dee504e1f640a5cec163e66ea2a87b180159ae71c0ab2551d"},
	{"HTMLspecial.ent", "85e168c5057a0db368d36df1841c87132a5eaca89663cbd86f63b1c192d283d3"},
}

// declaration is an entity's declaration in a set, as
// <!ENTITY nbsp   CDATA "&#160;" -- no-break space ... -->.
var declaration = regexp.MustCompile(`<!ENTITY\s+([A-Za-z][A-Za-z0-9]*)\s+CDATA\s+"&#([0-9]+);"`)

// header is entity.go up to the table's entries.
const header = `package markdown

//go:generate go run entity_gen.go -fetch

// entities maps the name of a character reference, as in "&amp;", to the
// text it stands for. These are the 252 named references of HTML 4.01
// (section 24 of the W3C recommendation) and "apos". The table was written
// out by entity_gen.go from the recommendation's three entity sets. A name
// that is not here is shown as it was written.
var entities = map[string]string{
`

func main() {
	dir := flag.String("dir", filepath.Join(os.TempDir(), "gnosh-html401"), "directory that holds the entity sets")
	fetch := flag.Bool("fetch", false, "download any entity set that is missing from -dir")
	out := flag.String("o", "entity.go", `file to write the table to ("-" for standard output)`)
	flag.Parse()
	if err := run(*dir, *fetch, *out); err != nil {
		fmt.Fprintln(os.Stderr, "entity_gen:", err)
		os.Exit(1)
	}
}

func run(dir string, fetch bool, out string) error {
	codes := map[string]int{"apos": 0x27}
	for _, set := range sets {
		data, err := load(dir, set.name, set.sha256, fetch)
		if err != nil {
			return err
		}
		for _, m := range declaration.FindAllSubmatch(data, -1) {
			name := string(m[1])
			code, err := strconv.Atoi(string(m[2]))
			if err != nil {
				return fmt.Errorf("%s: the entity %s: %w", set.name, name, err)
			}
			if _, ok := codes[name]; ok {
				return fmt.Errorf("%s: the entity %s is declared twice", set.name, name)
			}
			codes[name] = code
		}
	}
	names := make([]string, 0, len(codes))
	for name := range codes {
		names = append(names, name)
	}
	sort.Strings(names)
	var b bytes.Buffer
	b.WriteString(header)
	for _, name := range names {
		fmt.Fprintf(&b, "\t\"%s\": \"\\u%04x\",\n", name, codes[name])
	}
	b.WriteString("}\n")
	src, err := format.Source(b.Bytes())
	if err != nil {
		return err
	}
	if out == "-" {
		_, err = os.Stdout.Write(src)
		return err
	}
	return os.WriteFile(out, src, 0o644)
}

// load returns an entity set from dir, after downloading it there if it is
// missing and fetch is set. Its contents are refused unless they hash to
// sum.
func load(dir, name, sum string, fetch bool) ([]byte, error) {
	path := filepath.Join(dir, name)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) && fetch {
		if data, err = download(baseURL + name); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("%w (run with -fetch to download it from %s)", err, baseURL+name)
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != sum {
		return nil, fmt.Errorf("%s has SHA-256 %x, but %s is recorded for %s; the file was not used", path, got, sum, baseURL+name)
	}
	return data, nil
}

// download fetches one entity set.
func download(url string) ([]byte, error) {
	client := &http.Client{Timeout: time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading %s: the server answered %s", url, resp.Status)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", url, err)
	}
	return data, nil
}
