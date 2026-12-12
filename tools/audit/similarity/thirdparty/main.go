// Command thirdparty checks that the files CARRIED.md and PROVENANCE.md call
// third-party are what they are said to be.
//
//  1. gno's standard library (internal/gnovm/stdlibs) and gno's B+tree
//     (internal/gnovm/klashlibs/klash/bptree/v0): every .gno file is
//     compared, byte for byte, with the same file of the gno module at the
//     version the tree's VERSION and SOURCE files name; the licence files are
//     compared with gno's and Go's.
//  2. The Unicode tables and test files (internal/text): the tree's own
//     generator is run again, fetching the Unicode Character Database files
//     it names from unicode.org and checking each against the SHA-256 it
//     records; its output is compared with tables.go, and the test files it
//     fetches with the ones in testdata.
//  3. The Markdown specification examples (internal/markdown/testdata/spec):
//     CommonMark's spec.json is fetched and compared; the GFM page is
//     fetched and the tree's own extractor (gfm_extract.go) is run on it.
//  4. The HTML entity table (internal/markdown/entity.go): the tree's own
//     generator (entity_gen.go) is run again and compared. It reads HTML
//     4.01's three entity sets, which it checks by SHA-256; they are kept in
//     WORK/html401, and fetched from www.w3.org when they are not there.
//  5. The licence at the root (LICENSE.md): the text of the licence in it is
//     compared with gno's LICENSE.md at the version the tree pins.
//
// Steps 2 and 3 need the network (unicode.org, spec.commonmark.org,
// github.github.com) and a Go toolchain; pass --offline to leave them out.
// With --offline, step 4 uses the entity sets already in WORK/html401 and
// fetches none. A tree from before the Markdown generators were ported to Go
// has them as Python scripts, which this audit does not run; it says so.
//
// Output: WORK/thirdparty.txt, and the same on standard output.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

var out []string

func say(s string) {
	out = append(out, s)
	fmt.Println(s)
}

func sha(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// read is a file's bytes; a file that cannot be read ends the program, as it
// did the script.
func read(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		sim.Fail("%v", err)
	}
	return data
}

func pyBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

func fetch(url string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "similarity-audit")
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP Error %d: %s", resp.StatusCode, strings.TrimPrefix(resp.Status, fmt.Sprint(resp.StatusCode)+" "))
	}
	return io.ReadAll(resp.Body)
}

// goEnv is the environment the tree's generators are run in: the Go that
// GOROOT_SRC belongs to first on the PATH, and the module's own versions.
func goEnv(extra ...string) []string {
	bin := filepath.Join(filepath.Dir(sim.Env("GOROOT_SRC")), "bin")
	env := append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	return append(env, extra...)
}

// run runs a command in dir and returns what it printed on its standard
// output and on its errors.
func run(dir string, env []string, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// lastRunes is s[-n:] of a Python string.
func lastRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[len(r)-n:]
	}
	return string(r)
}

func gno() {
	tree := sim.Env("NEW_TREE")
	std := filepath.Join(tree, "internal/gnovm/stdlibs")
	version := py.Strip(string(read(filepath.Join(std, "VERSION"))))
	mod := sim.ModDir("github.com/gnolang/gno@" + version)
	found := "found in the module cache"
	if mod == "" {
		found = "NOT in the module cache"
	}
	say(fmt.Sprintf("gno standard library: VERSION says %s; module %s", version, found))
	if mod == "" {
		return
	}
	n, same := 0, 0
	diff := []string{}
	for _, p := range sim.WalkFiles(std, ".gno") {
		rel := sim.Rel(std, p)
		q := filepath.Join(mod, "gnovm/stdlibs", rel)
		n++
		if sim.Exists(q) && bytes.Equal(read(p), read(q)) {
			same++
		} else {
			diff = append(diff, rel)
		}
	}
	theirs := len(sim.WalkFiles(filepath.Join(mod, "gnovm/stdlibs"), ".gno"))
	first := diff
	if len(first) > 5 {
		first = first[:5]
	}
	say(fmt.Sprintf("  .gno files in the tree: %d; byte-identical to the module's gnovm/stdlibs: %d; different or missing there: %d %s", n, same, len(diff), py.Repr(first)))
	say(fmt.Sprintf("  .gno files in the module's gnovm/stdlibs: %d (the tree leaves out %d)", theirs, theirs-n))
	var other []string
	for _, p := range sim.WalkFiles(std) {
		if !strings.HasSuffix(p, ".gno") {
			other = append(other, sim.Rel(std, p))
		}
	}
	say("  other files there: " + strings.Join(other, ", "))
	lic := read(filepath.Join(std, "LICENSE.md"))
	glic := read(filepath.Join(mod, "LICENSE.md"))
	say(fmt.Sprintf("  LICENSE.md ends with gno's LICENSE.md, whole: %s (preface: %d bytes)", pyBool(bytes.HasSuffix(lic, glic)), len(lic)-len(glic)))
	golic := filepath.Join(filepath.Dir(sim.Env("GOROOT_SRC")), "LICENSE")
	if sim.Exists(golic) {
		say(fmt.Sprintf("  LICENSE-GO is Go's LICENSE: %s", pyBool(bytes.Equal(read(filepath.Join(std, "LICENSE-GO")), read(golic)))))
	}
	bp := filepath.Join(tree, "internal/gnovm/klashlibs/klash/bptree/v0")
	src := string(read(filepath.Join(bp, "SOURCE")))
	say("gno B+tree: SOURCE says: " + strings.Join(py.Fields(src), " "))
	n, same = 0, 0
	for _, p := range sim.WalkFiles(bp, ".gno") {
		q := filepath.Join(mod, "examples/gno.land/p/nt/bptree/v0", filepath.Base(p))
		n++
		if sim.Exists(q) && bytes.Equal(read(p), read(q)) {
			same++
		}
	}
	blic := read(filepath.Join(bp, "LICENSE.md"))
	say(fmt.Sprintf("  .gno files: %d; byte-identical to the module's examples/gno.land/p/nt/bptree/v0: %d; LICENSE.md ends with gno's: %s", n, same, pyBool(bytes.HasSuffix(blic, glic))))
}

func unicodeData() {
	tree := sim.Env("NEW_TREE")
	d := sim.Work("ucd")
	t := sim.Work("ucd-testdata")
	for _, dir := range []string{d, t} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			sim.Fail("%v", err)
		}
	}
	stdout, stderr, err := run(tree, goEnv("GOFLAGS=-mod=readonly", "GOTOOLCHAIN=local"), "go", "run", "./internal/text/gen", "-fetch", "-dir", d, "-testdata", t)
	if err != nil {
		say("Unicode tables: the generator failed: " + lastRunes(py.Decode(stderr), 400))
		return
	}
	mine := read(filepath.Join(tree, "internal/text/tables.go"))
	say(fmt.Sprintf("Unicode tables: the tree's generator, run again on files fetched from unicode.org (each checked against the SHA-256 it records), writes tables.go byte for byte: %s (%d bytes)", pyBool(bytes.Equal(stdout, mine)), len(mine)))
	names := listDir(t)
	for _, f := range names {
		p := filepath.Join(tree, "internal/text/testdata", f)
		fetched := read(filepath.Join(t, f))
		say(fmt.Sprintf("  testdata/%s is the file fetched from unicode.org: %s (sha256 %s)", f, pyBool(sim.Exists(p) && bytes.Equal(read(p), fetched)), sha(fetched)[:16]))
	}
	have := map[string]bool{}
	for _, f := range names {
		have[f] = true
	}
	var extra []string
	for _, f := range listDir(filepath.Join(tree, "internal/text/testdata")) {
		if !have[f] {
			extra = append(extra, f)
		}
	}
	shown := "none"
	if len(extra) > 0 {
		shown = py.Repr(extra)
	}
	say("  files in testdata the generator does not fetch: " + shown)
	lic := py.Decode(read(filepath.Join(tree, "internal/text/LICENSE-UNICODE.txt")))
	say(fmt.Sprintf("  LICENSE-UNICODE.txt: %d bytes, names the Unicode License V3: %s", py.Len(lic), pyBool(strings.Contains(strings.ToUpper(lic), "UNICODE LICENSE V3"))))
}

func listDir(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		sim.Fail("%v", err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

var shaRe = regexp.MustCompile("`([0-9a-f]{64})`")

func markdownSpec() {
	tree := sim.Env("NEW_TREE")
	d := filepath.Join(tree, "internal/markdown/testdata/spec")
	notice := string(read(filepath.Join(d, "NOTICE.md")))
	shas := map[string]bool{}
	for _, m := range shaRe.FindAllStringSubmatch(notice, -1) {
		shas[m[1]] = true
	}
	cm := read(filepath.Join(d, "commonmark-0.31.2.json"))
	say(fmt.Sprintf("CommonMark examples: sha256 %s; the NOTICE records it: %s", sha(cm)[:16], pyBool(shas[sha(cm)])))
	if got, err := fetch("https://spec.commonmark.org/0.31.2/spec.json"); err != nil {
		say(fmt.Sprintf("  could not fetch spec.json: %v", err))
	} else {
		say(fmt.Sprintf("  byte-identical to https://spec.commonmark.org/0.31.2/spec.json fetched now: %s", pyBool(bytes.Equal(got, cm))))
	}
	gfm := read(filepath.Join(d, "gfm-0.29.json"))
	say(fmt.Sprintf("GFM examples: sha256 %s; the NOTICE records it: %s", sha(gfm)[:16], pyBool(shas[sha(gfm)])))
	page, err := fetch("https://github.github.com/gfm/")
	if err != nil {
		say(fmt.Sprintf("  could not fetch the GFM page: %v", err))
		return
	}
	fn := sim.Work("gfm.html")
	if err := os.WriteFile(fn, page, 0o644); err != nil {
		sim.Fail("%v", err)
	}
	say(fmt.Sprintf("  the GFM page fetched now has the SHA-256 the NOTICE records: %s", pyBool(shas[sha(page)])))
	switch {
	case sim.Exists(filepath.Join(d, "gfm_extract.go")):
		stdout, _, err := run(d, goEnv("GOFLAGS=-mod=readonly", "GOTOOLCHAIN=local"), "go", "run", "gfm_extract.go", fn)
		say(fmt.Sprintf("  the tree's extractor, run on that page, writes gfm-0.29.json byte for byte: %s", pyBool(err == nil && bytes.Equal(stdout, gfm))))
	case sim.Exists(filepath.Join(d, "gfm_extract.py")):
		say("  the tree's extractor is a Python script (gfm_extract.py), and this audit runs no Python: not run")
	default:
		say("  the tree has no extractor for gfm-0.29.json")
	}
}

// rootLicence holds the text of the licence in the root LICENSE.md to gno's.
// The root LICENSE.md is the licence of the whole program: the GNO Network
// General Public License, which is gno's, between a preface and notes that
// are gnosh's.
func rootLicence() {
	tree := sim.Env("NEW_TREE")
	p := filepath.Join(tree, "LICENSE.md")
	if !sim.Exists(p) {
		say("root LICENSE.md: there is none")
		return
	}
	version := py.Strip(string(read(filepath.Join(tree, "internal/gnovm/stdlibs/VERSION"))))
	mod := sim.ModDir("github.com/gnolang/gno@" + version)
	if mod == "" {
		say(fmt.Sprintf("root LICENSE.md: gno %s is not in the module cache, so its licence text was not compared", version))
		return
	}
	head := []byte("# GNO NETWORK GENERAL PUBLIC LICENSE")
	mine, theirs := read(p), read(filepath.Join(mod, "LICENSE.md"))
	i, j := bytes.Index(mine, head), bytes.Index(theirs, head)
	var body []byte
	if j >= 0 {
		body = bytes.TrimRight(theirs[j:], " \t\n\r\v\f")
	}
	ok := i >= 0 && j >= 0 && bytes.HasPrefix(mine[i:], body)
	after := 0
	if ok {
		after = len(mine) - i - len(body)
	}
	say(fmt.Sprintf("root LICENSE.md: %d bytes; from its heading \"GNO NETWORK GENERAL PUBLIC LICENSE\" it holds the whole of that text of gno's LICENSE.md, byte for byte: %s (%d bytes of licence; %d bytes of gnosh's own before it and %d after)",
		len(mine), pyBool(ok), len(body), max(i, 0), after))
}

// entities runs the tree's generator of the HTML entity table again and
// compares what it writes with entity.go.
func entities(offline bool) {
	d := filepath.Join(sim.Env("NEW_TREE"), "internal/markdown")
	switch {
	case sim.Exists(filepath.Join(d, "entity_gen.go")):
		args := []string{"run", "entity_gen.go", "-dir", sim.Work("html401"), "-o", "-"}
		if !offline {
			args = append(args, "-fetch")
		}
		stdout, stderr, err := run(d, goEnv("GOFLAGS=-mod=readonly", "GOTOOLCHAIN=local"), "go", args...)
		say(fmt.Sprintf("HTML entity table: the tree's generator, run again, writes entity.go byte for byte: %s", pyBool(err == nil && bytes.Equal(stdout, read(filepath.Join(d, "entity.go"))))))
		if err != nil {
			lines := py.SplitLines(strings.TrimSpace(py.Decode(stderr)))
			why := err.Error()
			if len(lines) > 0 {
				why = lines[len(lines)-1]
			}
			say("  the generator failed: " + why)
		}
	case sim.Exists(filepath.Join(d, "entity_gen.py")):
		say("HTML entity table: the tree's generator is a Python script (entity_gen.py), and this audit runs no Python: not run")
	default:
		say("HTML entity table: the tree has no generator for entity.go")
	}
}

func main() {
	offline := false
	for _, a := range os.Args[1:] {
		if a == "--offline" {
			offline = true
		}
	}
	gno()
	rootLicence()
	entities(offline)
	if !offline {
		unicodeData()
		markdownSpec()
	}
	if err := os.WriteFile(sim.Work("thirdparty.txt"), []byte(strings.Join(out, "\n")+"\n"), 0o644); err != nil {
		sim.Fail("%v", err)
	}
}
