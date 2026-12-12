// Configsurface compares the names of gnosh's configuration with Crush's.
//
// gnosh reads one JSON file, gnosh.json. Crush reads a JSON file
// (crush.json, which schema.json describes) and a file of shell-like lines
// (crushrc), and takes its providers' and models' fields from Charm's
// catwalk library. A config surface is names, not code, so the line and
// token measures say little about it. This compares the names themselves.
//
//	configsurface names   every name of gnosh's configuration (the keys of
//	                      gnosh.json, the option names, the provider types,
//	                      the hook events and fields, the permission modes,
//	                      the environment variables, and every other
//	                      word-like string of internal/config that is not a
//	                      test's) against every name of Crush's
//	                      configuration, in every version of its files:
//	                        json     a json, yaml, toml or mapstructure
//	                                 struct tag of Crush's internal/config
//	                        schema   a property of schema.json, or one of
//	                                 its enum values
//	                        rc       a flag or word of the crushrc language
//	                                 (a string of internal/shellconfig)
//	                        catwalk  a struct tag or string constant of
//	                                 catwalk's package of provider and
//	                                 model types
//	                        discover a string of internal/discover (the
//	                                 local model servers Crush looks for)
//	                        env      an environment-variable name that
//	                                 stands as a string in Crush's Go code
//	                        string   any other word-like string of Crush's
//	                                 internal/config
//	                      Two names are the same when they are equal once
//	                      letter case, dashes, underscores, dots and a
//	                      leading -- or $ are set aside (base_url,
//	                      --base-url and baseUrl are one name), and once
//	                      the brand names are folded (GNOSH_X and CRUSH_X
//	                      are one name), which is how the line scan folds
//	                      them. For each name of gnosh's that Crush has
//	                      too, it says who else has it: Claude Code's
//	                      documented interface (the name stands in the
//	                      tree's spec/cc), the model providers' Go SDKs,
//	                      and unrelated Go code (the generic-Go reference
//	                      and the control programs).
//	                      -> config-surface.tsv (one row per name of
//	                      gnosh's), config-near.tsv (names that are not the
//	                      same and share most of their words)
//	configsurface flags   the commands and flags of gnosh's command line
//	                      (internal/cli/table.go) against the cobra commands
//	                      and flags of Crush's internal/cmd, with whether
//	                      Claude Code's documented command line (spec/cc)
//	                      has the flag. -> config-flags.tsv
//	configsurface idents  the names internal/config declares (types,
//	                      functions, methods, constants, variables, struct
//	                      fields) that a file of Crush's config packages
//	                      (internal/config, internal/shellconfig,
//	                      internal/env, internal/discover) also declares,
//	                      with whether unrelated Go code declares the name
//	                      as well. Needs the idents tool and decl-ref.tsv.
//	                      -> config-idents.tsv
//	configsurface brand   names in strings of the tree's Go code (a string
//	                      with no space in it) that hold the name gnosh and
//	                      that stand in Crush's code with the name crush in
//	                      its place (gnosh.json and crush.json), and the
//	                      same for file names. Needs strings-ext-all.tsv.
//	                      -> config-brand.tsv
//
// With no command it does all four, in that order. The outputs hold names,
// paths and counts only. It was configsurface.py, and gives the same files.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

func main() {
	cmds := map[string]func(){"names": names, "flags": flags, "idents": idents, "brand": brand}
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"names", "flags", "idents", "brand"}
	}
	for _, c := range args {
		f, ok := cmds[c]
		if !ok {
			sim.Fail("configsurface: no command %s (names, flags, idents, brand)", c)
		}
		f()
	}
}

var (
	wc = "[" + py.WordClass + "]"
	sc = "[" + py.SpaceClass + "]"
	qs = `"((?:[^"\\]|\\.)*)"`

	cfgDirs   = []string{"internal/config/", "internal/shellconfig/", "internal/env/", "internal/discover/"}
	wordishRe = regexp.MustCompile(`^(?:--?|\$|\.)?[A-Za-z][A-Za-z0-9]*(?:[-_./][A-Za-z0-9]+)*$`)
	envNameRe = regexp.MustCompile(`^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+$`)
	goStrRe   = regexp.MustCompile(qs)
	tagRe     = regexp.MustCompile(`(json|yaml|toml|mapstructure|env|flag):"([^"]*)"`) // after a word boundary
	rawRe     = regexp.MustCompile("`([^`]*)`")
	tierWords = map[string]string{"base": "fork point", "up": "upstream", "now": "upstream since", "hist": "history only", "nowhist": "a branch, since"}
)

func w(name string) string { return sim.Work(name) }

// ---- Python's re, where Go's differs ----------------------------------------

// boundaryBefore is \b before s[i], when s[i] is a word character: the
// start of the text, or a character before it that is not one.
func boundaryBefore(s string, i int) bool {
	if i == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return !py.IsWord(r)
}

// findAllBounded is re.findall of a pattern that begins with \b and a word
// character: each match of re that starts at a word boundary, leftmost
// first, the search going on after each match.
func findAllBounded(re *regexp.Regexp, s string) [][]string {
	var out [][]string
	for pos := 0; pos <= len(s); {
		loc := re.FindStringSubmatchIndex(s[pos:])
		if loc == nil {
			break
		}
		start := pos + loc[0]
		if !boundaryBefore(s, start) {
			_, n := utf8.DecodeRuneInString(s[start:])
			pos = start + max(n, 1)
			continue
		}
		m := make([]string, len(loc)/2)
		for g := range m {
			if loc[2*g] >= 0 {
				m[g] = s[pos+loc[2*g] : pos+loc[2*g+1]]
			}
		}
		out = append(out, m)
		pos += max(loc[1], loc[0]+1)
	}
	return out
}

// searchBounded is re.search of such a pattern: its first match, or nil.
func searchBounded(re *regexp.Regexp, s string) []string {
	for pos := 0; pos <= len(s); {
		loc := re.FindStringSubmatchIndex(s[pos:])
		if loc == nil {
			return nil
		}
		start := pos + loc[0]
		if boundaryBefore(s, start) {
			m := make([]string, len(loc)/2)
			for g := range m {
				if loc[2*g] >= 0 {
					m[g] = s[pos+loc[2*g] : pos+loc[2*g+1]]
				}
			}
			return m
		}
		_, n := utf8.DecodeRuneInString(s[start:])
		pos = start + max(n, 1)
	}
	return nil
}

// foldByte is how Python's re, with IGNORECASE, sees a character when it
// compares it with a small ASCII letter: letters of either case as the
// small one, and the four characters Unicode ties to i, s and k (capital I
// with a dot, the dotless i, the long s, the Kelvin sign) as those. Every
// other character outside ASCII is 0xff, which no pattern letter is.
func foldByte(r rune) byte {
	switch {
	case r >= 'A' && r <= 'Z':
		return byte(r) + 'a' - 'A'
	case r < 0x80:
		return byte(r)
	case r == 0x130 || r == 0x131:
		return 'i'
	case r == 0x17f:
		return 's'
	case r == 0x212a:
		return 'k'
	}
	return 0xff
}

// hasWordFold is re.search(word, s, re.I) for a small ASCII word.
func hasWordFold(s string, words ...string) bool {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		b = append(b, foldByte(r))
	}
	f := string(b)
	for _, word := range words {
		if strings.Contains(f, word) {
			return true
		}
	}
	return false
}

// ---- names ------------------------------------------------------------------

var (
	prefixRe = regexp.MustCompile(`^(?:--?|\$)`)
	sepRe    = regexp.MustCompile(`[-_.` + py.SpaceClass + `/]`)
	sepsRe   = regexp.MustCompile(`[-_.` + py.SpaceClass + `/]+`)
)

// fold is a name with its spelling set aside: case, separators, a leading
// -- or $, and the brand.
func fold(s string) string {
	s = sim.Brand(s)
	s = prefixRe.ReplaceAllLiteralString(s, "")
	f := py.Lower(sepRe.ReplaceAllLiteralString(s, ""))
	if f == "@" { // nothing but the brand: keep the punctuation, so
		return py.Lower(s) // that .gnosh meets .crush and gnosh meets nothing new
	}
	return f
}

// wordsOf is the words of a name: split at separators and at camelCase
// humps.
func wordsOf(s string) []string {
	s = sim.Brand(prefixRe.ReplaceAllLiteralString(s, ""))
	var out []string
	for _, part := range sepsRe.Split(s, -1) {
		for _, x := range humps(part) {
			if x != "" {
				out = append(out, py.Lower(x))
			}
		}
	}
	return out
}

// humps is re.findall(r'[A-Z]+(?![a-z])|[A-Z]?[a-z]+|\d+|@', part).
func humps(part string) []string {
	rs := []rune(part)
	up := func(i int) bool { return i < len(rs) && rs[i] >= 'A' && rs[i] <= 'Z' }
	lo := func(i int) bool { return i < len(rs) && rs[i] >= 'a' && rs[i] <= 'z' }
	var out []string
	for i := 0; i < len(rs); {
		// [A-Z]+(?![a-z]): the longest run of capitals not followed by a
		// small letter.
		j := i
		for up(j) {
			j++
		}
		if j > i {
			if !lo(j) {
				out = append(out, string(rs[i:j]))
				i = j
				continue
			}
			if j-i >= 2 {
				out = append(out, string(rs[i:j-1]))
				i = j - 1
				continue
			}
		}
		// [A-Z]?[a-z]+
		if up(i) && lo(i+1) || lo(i) {
			j = i + 1
			for lo(j) {
				j++
			}
			out = append(out, string(rs[i:j]))
			i = j
			continue
		}
		// \d+
		if unicode.IsDigit(rs[i]) {
			j = i + 1
			for j < len(rs) && unicode.IsDigit(rs[j]) {
				j++
			}
			out = append(out, string(rs[i:j]))
			i = j
			continue
		}
		if rs[i] == '@' {
			out = append(out, "@")
		}
		i++
	}
	return out
}

// ---- gnosh's side -----------------------------------------------------------

var fromNames = map[string]string{"fromClaudeCode": "Claude Code", "fromAPIs": "provider APIs", "fromPlain": "plain words"}

var fromRe = regexp.MustCompile(`^(from` + wc + `+)(?:` + sc + `*\+` + sc + `*` + qs + `)?$`)

// fromWords is the builder's own account of where a name comes from, as
// table.go and options.go write it: fromPlain + ", after the --data-dir
// flag".
func fromWords(expr string) string {
	expr = py.Strip(expr)
	if expr == `""` || expr == "" {
		return ""
	}
	m := fromRe.FindStringSubmatch(expr)
	if m == nil {
		return expr
	}
	name, ok := fromNames[m[1]]
	if !ok {
		name = m[1]
	}
	return name + strings.ReplaceAll(m[2], `\"`, `"`)
}

var varBlockRe = regexp.MustCompile(`^var (` + wc + `+) = .*\{` + sc + `*$`)

type block struct {
	name  string
	first int
	body  []string
}

// blocks gives each top-level `var NAME = ...{` block of a Go file, to its
// closing brace.
func blocks(lines []string) []block {
	var out []block
	for i := 0; i < len(lines); i++ {
		m := varBlockRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		j := i + 1
		for j < len(lines) && !strings.HasPrefix(lines[j], "}") {
			j++
		}
		out = append(out, block{m[1], i + 1, lines[i+1 : j]})
		i = j
	}
	return out
}

// A gname is one name of gnosh's configuration.
type gname struct {
	name, shown, where, from, file string
	line                           int
}

var (
	keyRowRe    = regexp.MustCompile(`^\t\{` + qs + `, (?:""|` + wc + `+), .*, ((?:from` + wc + `+|"")(?:` + sc + `*\+` + sc + `*` + qs + `)?)\},$`)
	provTypeRe  = regexp.MustCompile(`^\t\{name: ` + qs + `, wire: ` + qs)
	hookEventRe = regexp.MustCompile(`^\t\{` + qs + `, "[^"]*", (?:true|false)\},$`)
	hookFieldRe = regexp.MustCompile(`^\t` + qs + `:` + sc)
	ownEnvRe    = regexp.MustCompile(`^\t\{` + qs + `, "(reads|sets|tests)", ` + qs + `, (.*)\},$`)
	oneLineRe   = regexp.MustCompile(`^var (permissionModes|claudeCodePermissionKeys|ownEnvPrefixes) = \[\]string\{(.*)\}$`)
	optionRe    = regexp.MustCompile(`\{key: ` + qs + `, kind: ` + wc + `+, def: ` + qs + `,` + sc + `+what: ` + qs + `, from: ((?:from` + wc + `+)(?:` + sc + `*\+` + sc + `*` + qs + `)?),`)
	limitVarRe  = regexp.MustCompile(`^\t\{` + qs + `, ` + qs + `, (.*)\},$`)
)

// gnoshNames is every name of gnosh's configuration, from the tables the
// reader works from (internal/config/table.go, options.go, env.go).
func gnoshNames(tree string) []gname {
	var out []gname
	add := func(name, shown, where, from, file string, line int) {
		out = append(out, gname{name, shown, where, from, file, line})
	}
	keydefs := map[string][2]string{
		"topKeys":        {"", "top-level key"},
		"providerFields": {"providers.<id>.", "provider field"},
		"modelFields":    {"models.<provider>/<model id>.", "model field"},
		"slotFields":     {"model. / smallModel.", `field of "model" and "smallModel"`},
		"hostFields":     {"hosts.<name>.", "host field"},
		"permissionKeys": {"permissions.", "permissions key"},
	}
	refused := "a Claude Code key gnosh names only to refuse it"
	fn := "internal/config/table.go"
	lines := sim.ReadText(filepath.Join(tree, fn))
	for _, b := range blocks(lines) {
		at := func(k int) int { return b.first + 1 + k }
		if kd, ok := keydefs[b.name]; ok {
			for k, l := range b.body {
				if m := keyRowRe.FindStringSubmatch(l); m != nil {
					add(m[1], kd[0]+m[1], kd[1], fromWords(m[2]), fn, at(k))
				}
			}
			continue
		}
		switch b.name {
		case "providerTypes":
			for k, l := range b.body {
				if m := provTypeRe.FindStringSubmatch(l); m != nil {
					add(m[1], "provider type "+m[1], "provider type", "plain words: the server's own name", fn, at(k))
				}
			}
		case "hookEvents":
			for k, l := range b.body {
				if m := hookEventRe.FindStringSubmatch(l); m != nil {
					add(m[1], "hook event "+m[1], "hook event", "Claude Code", fn, at(k))
				}
			}
		case "hookFields":
			for k, l := range b.body {
				if m := hookFieldRe.FindStringSubmatch(l); m != nil {
					add(m[1], "hooks: handler field "+m[1], "hook handler field", "Claude Code", fn, at(k))
				}
			}
		case "claudeCodeKeys", "claudeCodePermissionKeys", "ownEnvPrefixes":
			for k, l := range b.body {
				for _, s := range goStrRe.FindAllStringSubmatch(l, -1) {
					if b.name == "ownEnvPrefixes" {
						add(s[1], "$"+s[1]+"*", "environment prefix kept for tests", "", fn, at(k))
					} else {
						add(s[1], s[1]+" (refused)", refused, "Claude Code", fn, at(k))
					}
				}
			}
		case "ownEnv":
			uses := map[string]string{"reads": "environment variable gnosh reads", "sets": "environment variable gnosh sets for hooks and commands",
				"tests": "environment switch of gnosh's own tests"}
			for k, l := range b.body {
				if m := ownEnvRe.FindStringSubmatch(l); m != nil {
					add(m[1], "$"+m[1], uses[m[2]], fromWords(m[4]), fn, at(k))
				}
			}
		}
	}
	// one-line lists
	for k, l := range lines {
		m := oneLineRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		for _, s := range goStrRe.FindAllStringSubmatch(m[2], -1) {
			switch m[1] {
			case "permissionModes":
				add(s[1], "permission mode "+s[1], "permission mode", "Claude Code", fn, k+1)
			case "ownEnvPrefixes":
				add(s[1], "$"+s[1]+"*", "environment prefix kept for tests", "", fn, k+1)
			default:
				add(s[1], s[1]+" (refused)", refused, "Claude Code", fn, k+1)
			}
		}
	}
	fn = "internal/config/options.go"
	text := strings.Join(sim.ReadText(filepath.Join(tree, fn)), "\n")
	for _, loc := range optionRe.FindAllStringSubmatchIndex(text, -1) {
		g := func(i int) string {
			if loc[2*i] < 0 {
				return ""
			}
			return text[loc[2*i]:loc[2*i+1]]
		}
		add(g(1), "options."+g(1), "option", fromWords(g(4)), fn, strings.Count(text[:loc[0]], "\n")+1)
	}
	fn = "internal/config/env.go"
	lines = sim.ReadText(filepath.Join(tree, fn))
	for _, b := range blocks(lines) {
		if b.name != "limitVars" {
			continue
		}
		for k, l := range b.body {
			if m := limitVarRe.FindStringSubmatch(l); m != nil {
				add(m[1], "$"+m[1], "environment variable gnosh reads", fromWords(m[3]), fn, b.first+1+k)
			}
		}
	}
	return out
}

type strLit struct {
	line int
	s    string
}

type tagLit struct {
	line     int
	key, val string
}

// literals gives the double-quoted strings of a Go file and its struct
// tags, with their line numbers. Comment lines are left out. A regular
// expression, not a parser: good enough for names.
func literals(path string) ([]strLit, []tagLit) {
	var strs []strLit
	var tags []tagLit
	imports := false
	for i, l := range sim.ReadText(path) {
		if strings.HasPrefix(strings.TrimLeftFunc(l, py.IsSpace), "//") {
			continue
		}
		if imports { // the paths of an import block are not names
			imports = !strings.HasPrefix(l, ")")
			continue
		}
		if strings.HasPrefix(l, "import (") {
			imports = true
			continue
		}
		if strings.HasPrefix(l, "import ") {
			continue
		}
		for _, raw := range rawRe.FindAllStringSubmatch(l, -1) {
			for _, t := range findAllBounded(tagRe, raw[1]) {
				val, _, _ := strings.Cut(t[2], ",")
				if val != "" && val != "-" {
					tags = append(tags, tagLit{i + 1, t[1], val})
				}
			}
		}
		for _, m := range goStrRe.FindAllStringSubmatch(rawRe.ReplaceAllLiteralString(l, "``"), -1) {
			strs = append(strs, strLit{i + 1, m[1]})
		}
	}
	return strs, tags
}

// gnoshOtherStrings is the word-like strings of internal/config's files
// that are not tests and that the tables did not give: file names, kinds,
// layer names.
func gnoshOtherStrings(tree string, known map[string]bool) []gname {
	var out []gname
	for _, p := range sim.WalkFiles(filepath.Join(tree, "internal/config"), ".go") {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		rel := sim.Rel(tree, p)
		seen := map[string]bool{}
		strs, tags := literals(p)
		for _, t := range tags {
			strs = append(strs, strLit{t.line, t.val})
		}
		for _, s := range strs {
			if known[s.s] || seen[s.s] || py.Len(s.s) < 2 || !wordishRe.MatchString(s.s) {
				continue
			}
			seen[s.s] = true
			out = append(out, gname{s.s, s.s, "another string of internal/config", "", rel, s.line})
		}
	}
	return out
}

// ---- Crush's side -----------------------------------------------------------

type crushFile struct{ disk, tier, path string }

// crushFiles is every version of every text file of Crush, in the corpora
// crush, hist and since.
func crushFiles() []crushFile {
	var out []crushFile
	for _, fn := range []string{"crush-ext.tsv", "since.tsv"} {
		if !sim.Exists(w("lists/" + fn)) {
			continue
		}
		for _, l := range sim.MustLines(w("lists/" + fn)) {
			p := strings.Split(l, "\t")
			if len(p) != 2 {
				sim.Fail("lists/%s: %q", fn, l)
			}
			tier, rest, ok := strings.Cut(p[1], ":")
			if !ok {
				sim.Fail("lists/%s: %q", fn, l)
			}
			out = append(out, crushFile{p[0], tier, sim.RSplitAt(rest, "@")})
		}
	}
	return out
}

func catwalkFiles() []crushFile {
	var out []crushFile
	for _, l := range sim.MustLines(w("lists/libs.tsv")) {
		p := strings.Split(l, "\t")
		if len(p) != 2 {
			sim.Fail("lists/libs.tsv: %q", l)
		}
		disk, shown := p[0], p[1]
		if strings.Contains(shown, "/catwalk@") && strings.HasSuffix(shown, ".go") && !strings.HasSuffix(shown, "_test.go") {
			_, rest, _ := strings.Cut(shown, ":")
			out = append(out, crushFile{disk, "catwalk", rest})
		}
	}
	return out
}

// jobj is a JSON object with its keys in the order Python's json module
// keeps them: a key given twice keeps its first place and its last value.
type jobj struct {
	keys []string
	vals []any
	idx  map[string]int
}

func (o *jobj) get(k string) (any, bool) {
	i, ok := o.idx[k]
	if !ok {
		return nil, false
	}
	return o.vals[i], true
}

// loadJSON is json.load of a file read as Python reads text.
func loadJSON(path string) (any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	text := py.Decode(data)
	return parseJSON(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"))
}

// parseJSON is json.loads, with every object's keys in Python's order.
func parseJSON(text string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	v, err := jsonValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("extra data")
	}
	return v, nil
}

func jsonValue(dec *json.Decoder) (any, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	d, ok := t.(json.Delim)
	if !ok {
		return t, nil
	}
	switch d {
	case '{':
		o := &jobj{idx: map[string]int{}}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			k, ok := kt.(string)
			if !ok {
				return nil, errors.New("a key that is not a string")
			}
			v, err := jsonValue(dec)
			if err != nil {
				return nil, err
			}
			if i, ok := o.idx[k]; ok {
				o.vals[i] = v
				continue
			}
			o.idx[k] = len(o.keys)
			o.keys = append(o.keys, k)
			o.vals = append(o.vals, v)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return o, nil
	case '[':
		l := []any{}
		for dec.More() {
			v, err := jsonValue(dec)
			if err != nil {
				return nil, err
			}
			l = append(l, v)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return l, nil
	}
	return nil, fmt.Errorf("unexpected %v", d)
}

// schemaNames is the property names and enum values of a JSON schema,
// recursively.
func schemaNames(v any, out *[]string) {
	switch x := v.(type) {
	case *jobj:
		if props, ok := x.get("properties"); ok {
			if p, ok := props.(*jobj); ok {
				for i, k := range p.keys {
					*out = append(*out, k)
					schemaNames(p.vals[i], out)
				}
			}
		}
		if en, ok := x.get("enum"); ok {
			if l, ok := en.([]any); ok {
				for _, e := range l {
					if s, ok := e.(string); ok && s != "" {
						*out = append(*out, s)
					}
				}
			}
		}
		for i, k := range x.keys {
			if k != "properties" && k != "enum" {
				schemaNames(x.vals[i], out)
			}
		}
	case []any:
		for _, e := range x {
			schemaNames(e, out)
		}
	}
}

type centry struct {
	kinds, tiers map[string]bool
	where        string
}

// crushNames is Crush's configuration names: name -> kinds, tiers, an
// example.
type crushNames struct {
	by     map[string]*centry
	order  []string
	folded map[string][]string
}

func (n *crushNames) add(name, kind, tier, where string) {
	e := n.by[name]
	if e == nil {
		e = &centry{kinds: map[string]bool{}, tiers: map[string]bool{}, where: where}
		n.by[name] = e
		n.order = append(n.order, name)
		f := fold(name)
		n.folded[f] = append(n.folded[f], name)
	}
	e.kinds[kind] = true
	e.tiers[tier] = true
}

// ocount is a Python Counter of strings, printed as a dict in the order its
// keys were first counted.
type ocount struct {
	keys []string
	n    map[string]int
}

func newCount() *ocount { return &ocount{n: map[string]int{}} }

func (c *ocount) inc(k string) {
	if _, ok := c.n[k]; !ok {
		c.keys = append(c.keys, k)
	}
	c.n[k]++
}

func (c *ocount) repr() string {
	d := py.NewDict()
	for _, k := range c.keys {
		d.Set(k, c.n[k])
	}
	return py.Repr(d)
}

func readCrushNames() (*crushNames, *ocount) {
	N := &crushNames{by: map[string]*centry{}, folded: map[string][]string{}}
	nfiles := newCount()
	kindOf := map[string]string{"config": "string", "shellconfig": "rc", "discover": "discover", "env": "string"}
	for _, f := range crushFiles() {
		if f.path == "schema.json" {
			nfiles.inc("schema.json")
			v, err := loadJSON(f.disk)
			if err != nil {
				continue
			}
			var found []string
			schemaNames(v, &found)
			for _, name := range found {
				N.add(name, "schema", f.tier, f.tier+":"+f.path)
			}
			continue
		}
		if !strings.HasSuffix(f.path, ".go") {
			continue
		}
		strs, tags := literals(f.disk)
		// environment-variable names anywhere in Crush's Go code
		for _, s := range strs {
			if envNameRe.MatchString(s.s) {
				N.add(s.s, "env", f.tier, fmt.Sprintf("%s:%s:%d", f.tier, f.path, s.line))
			}
		}
		if !sim.HasPrefix(f.path, cfgDirs...) || strings.HasSuffix(f.path, "_test.go") {
			continue
		}
		pkg := strings.Split(f.path, "/")[1]
		nfiles.inc(pkg)
		for _, t := range tags {
			kind := pkg
			if pkg == "config" {
				kind = "json"
			}
			N.add(t.val, kind, f.tier, fmt.Sprintf("%s:%s:%d", f.tier, f.path, t.line))
		}
		for _, s := range strs {
			if py.Len(s.s) < 2 || !wordishRe.MatchString(s.s) || envNameRe.MatchString(s.s) {
				continue
			}
			N.add(s.s, kindOf[pkg], f.tier, fmt.Sprintf("%s:%s:%d", f.tier, f.path, s.line))
		}
	}
	for _, f := range catwalkFiles() {
		nfiles.inc("catwalk")
		strs, tags := literals(f.disk)
		for _, t := range tags {
			N.add(t.val, "catwalk", "libs", fmt.Sprintf("libs:%s:%d", f.path, t.line))
		}
		for _, s := range strs {
			if py.Len(s.s) >= 2 && wordishRe.MatchString(s.s) {
				N.add(s.s, "catwalk", "libs", fmt.Sprintf("libs:%s:%d", f.path, s.line))
			}
		}
	}
	return N, nfiles
}

// earlierGnoshNames is the same names from the earlier gnosh's copies of
// those packages, so that a name the earlier gnosh added to Crush's can be
// told from one Crush has.
func earlierGnoshNames() map[string]bool {
	out := map[string]bool{}
	root := w("old")
	for _, d := range cfgDirs {
		dir := filepath.Join(root, d)
		if !sim.IsDir(dir) {
			continue
		}
		for _, p := range sim.WalkFiles(dir, ".go") {
			if strings.HasSuffix(p, "_test.go") {
				continue
			}
			strs, tags := literals(p)
			for _, t := range tags {
				out[t.val] = true
			}
			for _, s := range strs {
				if py.Len(s.s) >= 2 && wordishRe.MatchString(s.s) {
					out[s.s] = true
				}
			}
		}
	}
	if p := filepath.Join(root, "schema.json"); sim.Exists(p) {
		if v, err := loadJSON(p); err == nil {
			var found []string
			schemaNames(v, &found)
			for _, n := range found {
				out[n] = true
			}
		}
	}
	return out
}

// ---- who else has a name ----------------------------------------------------

var sdks = []string{"github.com/anthropics/anthropic-sdk-go@", "github.com/openai/openai-go", "github.com/charmbracelet/openai-go@",
	"google.golang.org/genai@", "github.com/aws/aws-sdk-go-v2/service/bedrockruntime@", "github.com/ollama/ollama@"}

var (
	sdkFuncRe  = regexp.MustCompile(`^func (?:\([^)]*\) )?(?:With)?([A-Z]` + wc + `*)\(`)
	sdkFieldRe = regexp.MustCompile(`^\t([A-Z]` + wc + `*)` + sc + `+[` + py.WordClass + `.\[\]*]+`)
)

// sdkNames is the folded names the model providers' Go SDKs declare
// (struct tags are the wire names; identifiers are the SDKs' option names),
// from the lists of the dropped dependencies, the Charm libraries (its
// fork of openai-go) and the control programs (ollama's API package): fold
// -> example.
func sdkNames() (map[string]string, *ocount) {
	out := map[string]string{}
	setdefault := func(k, v string) {
		if _, ok := out[k]; !ok {
			out[k] = v
		}
	}
	var lists [][2]string
	for _, fn := range []string{"deps.tsv", "libs.tsv"} {
		if !sim.Exists(w("lists/" + fn)) {
			continue
		}
		for _, l := range sim.MustLines(w("lists/" + fn)) {
			p := strings.Split(l, "\t")
			if len(p) != 2 {
				sim.Fail("lists/%s: %q", fn, l)
			}
			shown := p[1]
			if strings.HasSuffix(shown, ".go") && !strings.HasSuffix(shown, "_test.go") {
				for _, s := range sdks {
					if strings.Contains(shown, s) {
						lists = append(lists, [2]string{p[0], shown})
						break
					}
				}
			}
		}
	}
	if sim.Exists(w("lists/targets.tsv")) {
		for _, l := range sim.MustLines(w("lists/targets.tsv")) {
			p := strings.Split(l, "\t")
			if p[0] == "ctl:ollama" && strings.HasPrefix(p[4], "api/") && !strings.HasSuffix(p[4], "_test.go") {
				lists = append(lists, [2]string{p[3], "ctl:ollama/" + p[4]})
			}
		}
	}
	mods := newCount()
	for _, ds := range lists {
		disk, shown := ds[0], ds[1]
		var mod string
		if strings.Contains(shown, "@") {
			_, rest, _ := strings.Cut(shown, ":")
			mod, _, _ = strings.Cut(rest, "@")
		} else {
			mod, _, _ = strings.Cut(shown, "/")
		}
		mods.inc(mod)
		short := sim.AfterLast(mod, "/")
		_, tags := literals(disk)
		for _, t := range tags {
			if t.key == "json" {
				setdefault(fold(t.val), fmt.Sprintf("wire name %s in %s", t.val, short))
			}
		}
		for _, l := range sim.ReadText(disk) {
			m := sdkFuncRe.FindStringSubmatch(l)
			if m == nil {
				m = sdkFieldRe.FindStringSubmatch(l)
			}
			if m != nil {
				setdefault(fold(m[1]), fmt.Sprintf("identifier %s in %s", m[1], short))
			}
		}
	}
	return out, mods
}

// refNames is the folded names unrelated Go code declares: the generic-Go
// reference and the control programs (decl-ref.tsv). fold -> kind and
// where.
func refNames() map[string]string {
	out := map[string]string{}
	lines, err := sim.ReadLines(w("decl-ref.tsv"))
	if err != nil {
		return out
	}
	for _, l := range lines {
		p := strings.Split(l, "\t")
		if len(p) != 4 {
			continue
		}
		f := fold(p[1])
		if _, ok := out[f]; !ok {
			out[f] = p[0] + " " + p[3]
		}
	}
	return out
}

type ccFile struct{ rel, text string }

// specCC is the text of the tree's spec/cc: Claude Code's documented
// interface, as the spec side wrote it down.
func specCC(tree string) []ccFile {
	var out []ccFile
	d := filepath.Join(tree, "spec/cc")
	if !sim.IsDir(d) {
		return nil
	}
	for _, p := range sim.WalkFiles(d) {
		if lines := sim.ReadText(p); lines != nil {
			out = append(out, ccFile{sim.Rel(tree, p), strings.Join(lines, "\n")})
		}
	}
	return out
}

// inCC is the files of spec/cc in which a name stands as a whole word. A
// flag is not found inside a longer flag (--session in --session-id).
func inCC(name string, cc []ccFile) []string {
	flag := strings.HasPrefix(name, "-")
	near := func(c byte) bool {
		return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || flag && c == '-'
	}
	var out []string
	for _, f := range cc {
		for i := 0; i <= len(f.text); {
			j := strings.Index(f.text[i:], name)
			if j < 0 {
				break
			}
			at := i + j
			end := at + len(name)
			if (at == 0 || !near(f.text[at-1])) && (end == len(f.text) || !near(f.text[end])) {
				out = append(out, f.rel)
				break
			}
			i = at + 1
		}
	}
	return out
}

// ---- names ------------------------------------------------------------------

// checkTable: table.tsv is config.Table() as the program prints it
// (tabledump.go, run by run.sh). Every entry of it must be a name read from
// the source text above, and every key, type, event and variable read from
// the tables must be an entry of it.
func checkTable(G []gname) {
	fn := w("table.tsv")
	if !sim.Exists(fn) || sim.Size(fn) == 0 {
		fmt.Println("config.Table() was not printed (table.tsv): the tables were read from the source text alone")
		return
	}
	lines := sim.MustLines(fn)
	theirs := map[string]bool{}
	for _, l := range lines {
		name, _, _ := strings.Cut(l, "\t")
		for _, ab := range [][2]string{{"model.", "model. / smallModel."}, {"smallModel.", "model. / smallModel."}} {
			if strings.HasPrefix(name, ab[0]) {
				name = ab[1] + name[len(ab[0]):]
				break
			}
		}
		theirs[name] = true
	}
	kinds := map[string]bool{"top-level key": true, "provider field": true, "model field": true, `field of "model" and "smallModel"`: true,
		"host field": true, "permissions key": true, "option": true, "provider type": true, "hook event": true, "environment variable gnosh reads": true}
	mine := map[string]bool{}
	for _, g := range G {
		if kinds[g.where] {
			mine[g.shown] = true
		}
	}
	var diff []string
	for x := range theirs {
		if !mine[x] {
			diff = append(diff, x)
		}
	}
	for x := range mine {
		if !theirs[x] {
			diff = append(diff, x)
		}
	}
	sort.Strings(diff)
	shown := "none"
	if len(diff) > 0 {
		shown = py.Repr(diff)
	}
	fmt.Printf("config.Table() has %d entries (%d distinct names once model. and smallModel. are one); read from the source text: %d; in one and not the other: %s\n",
		len(lines), len(theirs), len(mine), shown)
}

func bare(s string) string { return prefixRe.ReplaceAllLiteralString(s, "") }

// howSame says how a name of gnosh's and the names of Crush's with the same
// fold differ: not at all, in the brand alone, in letter case alone, or in
// spelling (dashes, underscores, capitals).
func howSame(mine string, theirs []string) string {
	if len(theirs) == 0 {
		return ""
	}
	m := bare(mine)
	t := make([]string, len(theirs))
	for i, x := range theirs {
		t[i] = bare(x)
	}
	for _, x := range t {
		if x == m {
			return "same"
		}
	}
	if sim.HasBrand(m) {
		for _, x := range t {
			if sim.Brand(x) == sim.Brand(m) {
				return "same but for the brand"
			}
		}
		return "respelled, and the brand"
	}
	ml := py.Lower(m)
	for _, x := range t {
		if py.Lower(x) == ml {
			return "same but for letter case"
		}
	}
	return "respelled"
}

var tierOrder = []string{"base", "up", "now", "hist", "nowhist", "libs"}

func tiersOf(names []string, N *crushNames) []string {
	t := map[string]bool{}
	for _, n := range names {
		for x := range N.by[n].tiers {
			t[x] = true
		}
	}
	var out []string
	for _, x := range tierOrder {
		if t[x] {
			out = append(out, x)
		}
	}
	return out
}

func tierText(tiers []string) string {
	words := make([]string, len(tiers))
	for i, t := range tiers {
		if wd, ok := tierWords[t]; ok {
			words[i] = wd
		} else {
			words[i] = t
		}
	}
	return strings.Join(words, ", ")
}

var stem = map[string]string{"directory": "dir", "directories": "dir", "dirs": "dir", "compatible": "compat", "disabled": "disable", "disables": "disable",
	"enabled": "enable", "models": "model", "providers": "provider", "tokens": "token", "tasks": "task", "jobs": "job",
	"files": "file", "paths": "path", "skills": "skill", "tools": "tool", "hooks": "hook", "levels": "level", "headers": "header",
	"timeouts": "timeout", "urls": "url", "uri": "url", "endpoint": "url", "maximum": "max", "minimum": "min", "config": "cfg",
	"configuration": "cfg", "ctx": "context", "auto": "auto", "thinking": "think", "reasoning": "think", "reason": "think"}

// wset is a name's words, each by its stem, as a set.
func wset(s string) map[string]bool {
	out := map[string]bool{}
	for _, x := range wordsOf(s) {
		if st, ok := stem[x]; ok {
			x = st
		}
		out[x] = true
	}
	return out
}

func setKey(s map[string]bool) string {
	ks := make([]string, 0, len(s))
	for k := range s {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return strings.Join(ks, "\x00")
}

func names() {
	tree := sim.Env("NEW_TREE")
	G := gnoshNames(tree)
	known := map[string]bool{}
	for _, g := range G {
		known[g.name] = true
	}
	G = append(G, gnoshOtherStrings(tree, known)...)
	N, nfiles := readCrushNames()
	old := earlierGnoshNames()
	sdk, mods := sdkNames()
	ref := refNames()
	cc := specCC(tree)
	inKnown := 0
	for _, g := range G {
		if known[g.name] {
			inKnown++
		}
	}
	fmt.Printf("gnosh: %d names from the tables, %d other word-like strings of internal/config\n", len(known), len(G)-inKnown)
	checkTable(G)
	fmt.Printf("Crush: %d distinct names; files read: %s\n", len(N.by), nfiles.repr())
	fmt.Printf("provider SDKs read: %s\n", mods.repr())
	cols := []string{"name", "what_it_is", "where_in_gnosh", "builder_says_from", "match", "crush_names", "crush_kinds", "crush_tiers",
		"crush_example", "earlier_gnosh_only", "in_spec_cc", "in_provider_sdks", "in_unrelated_go"}
	var oldFolds map[string]bool
	var rows [][]string
	seen := map[[2]string]bool{}
	for _, g := range G {
		key := [2]string{g.name, g.where}
		if seen[key] {
			continue
		}
		seen[key] = true
		f := fold(g.name)
		theirs := N.folded[f]
		match := howSame(g.name, theirs)
		kset := map[string]bool{}
		for _, t := range theirs {
			for k := range N.by[t].kinds {
				kset[k] = true
			}
		}
		kinds := make([]string, 0, len(kset))
		for k := range kset {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		onlyOld := ""
		if len(theirs) == 0 {
			if oldFolds == nil {
				oldFolds = map[string]bool{}
				for o := range old {
					oldFolds[fold(o)] = true
				}
			}
			if oldFolds[f] {
				onlyOld = "yes"
			}
		}
		ccf := inCC(strings.TrimLeft(g.name, "$"), cc)
		example := ""
		if len(theirs) > 0 {
			example = N.by[theirs[0]].where
		}
		inSpec := ""
		if len(ccf) > 0 {
			inSpec = fmt.Sprintf("%d files", len(ccf))
		}
		rows = append(rows, []string{g.shown, g.where, fmt.Sprintf("%s:%d", g.file, g.line), g.from, match, strings.Join(theirs, " "),
			strings.Join(kinds, " "), tierText(tiersOf(theirs, N)), example, onlyOld, inSpec, sdk[f], ref[f]})
	}
	out := sim.Create(w("config-surface.tsv"))
	out.Line(cols...)
	for _, r := range rows {
		out.Line(r...)
	}
	out.Close()
	type wm struct{ where, m string }
	by := map[wm]int{}
	for _, r := range rows {
		m := r[4]
		if m == "" {
			m = "not in Crush"
		}
		by[wm{r[1], m}]++
	}
	keys := make([]wm, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].where != keys[j].where {
			return keys[i].where < keys[j].where
		}
		return keys[i].m < keys[j].m
	})
	for _, k := range keys {
		fmt.Printf("  %-58s %-24s %d\n", k.where, k.m, by[k])
	}
	// near misses: names that are not the same and share most of their words
	type cgroup struct {
		ws map[string]bool
		ns []string
	}
	cw := map[string]*cgroup{}
	var corder []string
	near := map[string]bool{}
	nearKinds := map[string]bool{"json": true, "schema": true, "rc": true, "catwalk": true, "discover": true, "shellconfig": true}
	for _, n := range N.order {
		e := N.by[n]
		hit := false
		for k := range e.kinds {
			if nearKinds[k] {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		ws := wset(n)
		if len(ws) == 0 {
			continue
		}
		k := setKey(ws)
		g := cw[k]
		if g == nil {
			g = &cgroup{ws: ws}
			cw[k] = g
			corder = append(corder, k)
		}
		g.ns = append(g.ns, n)
	}
	var nearRows [][]string
	for _, g := range G {
		if sim.HasPrefix(g.where, "a Claude Code key", "another string", "hook event", "environment") {
			continue
		}
		f := fold(g.name)
		if len(N.folded[f]) > 0 {
			continue
		}
		gw := wset(g.name)
		if len(gw) < 2 {
			continue
		}
		for _, k := range corder {
			c := cw[k]
			if len(c.ws) < 2 {
				continue
			}
			common, sym := 0, 0
			for x := range gw {
				if c.ws[x] {
					common++
				} else {
					sym++
				}
			}
			for x := range c.ws {
				if !gw[x] {
					sym++
				}
			}
			same := sym == 0
			if same || common >= 2 && sym <= 1 {
				ns := append([]string(nil), c.ns...)
				sort.Strings(ns)
				if len(ns) > 6 {
					ns = ns[:6]
				}
				how := "one word apart"
				if same {
					how = "same words"
				}
				r := []string{g.shown, g.where, strings.Join(ns, " "), how, tierText(tiersOf(c.ns, N))}
				if k := strings.Join(r, "\x00"); !near[k] {
					near[k] = true
					nearRows = append(nearRows, r)
				}
			}
		}
	}
	sort.Slice(nearRows, func(i, j int) bool {
		for k := range nearRows[i] {
			if nearRows[i][k] != nearRows[j][k] {
				return nearRows[i][k] < nearRows[j][k]
			}
		}
		return false
	})
	nf := sim.Create(w("config-near.tsv"))
	nf.WriteString("name\twhat_it_is\tcrush_names\thow_near\tcrush_tiers\n")
	for _, r := range nearRows {
		nf.Line(r...)
	}
	nf.Close()
	fmt.Printf("near misses (not the same name; the same words in another order or form, or one word apart): %d\n", len(nearRows))
}

// ---- the command line -------------------------------------------------------

var (
	cobraRe   = regexp.MustCompile(`Flags\(\)\.(` + wc + `+)\(` + sc + `*(?:&[` + py.WordClass + `.]+,` + sc + `*)?"([a-z][` + py.WordClass + `-]*)"(?:,` + sc + `*"([^"]?)")?`)
	useRe     = regexp.MustCompile(`Use:` + sc + `*"([` + py.WordClass + `-]+)`) // after a word boundary
	flagRowRe = regexp.MustCompile(`&flag\{names: ` + qs)
	idRe      = regexp.MustCompile(`id: ` + qs) // after a word boundary
	cmdRowRe  = regexp.MustCompile(`&command\{name: ` + qs)
)

// flags: gnosh's commands and flags (internal/cli/table.go) against the
// ones Crush's command line declares (the cobra commands and flags of its
// internal/cmd, in every version), with whether Claude Code's documented
// command line has the flag (spec/cc).
func flags() {
	tree := sim.Env("NEW_TREE")
	cc := specCC(tree)
	type flagInfo struct {
		tiers, short map[string]bool
		where        string
	}
	theirsLong := map[string]*flagInfo{}
	var longOrder []string
	theirsCmd := map[string]*flagInfo{}
	var cmdOrder []string
	for _, f := range crushFiles() {
		p := f.path
		if !(strings.HasPrefix(p, "internal/cmd/") || p == "main.go" || p == "cmd/root.go" || strings.HasPrefix(p, "cmd/")) || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			continue
		}
		for i, l := range sim.ReadText(f.disk) {
			where := fmt.Sprintf("%s:%s:%d", f.tier, p, i+1)
			for _, m := range cobraRe.FindAllStringSubmatch(l, -1) {
				meth, long, short := m[1], m[2], m[3]
				e := theirsLong[long]
				if e == nil {
					e = &flagInfo{tiers: map[string]bool{}, short: map[string]bool{}}
					theirsLong[long] = e
					longOrder = append(longOrder, long)
				}
				e.tiers[f.tier] = true
				if e.where == "" {
					e.where = where
				}
				if strings.HasSuffix(meth, "P") && short != "" {
					e.short[short] = true
				}
			}
			for _, m := range findAllBounded(useRe, l) {
				e := theirsCmd[m[1]]
				if e == nil {
					e = &flagInfo{tiers: map[string]bool{}}
					theirsCmd[m[1]] = e
					cmdOrder = append(cmdOrder, m[1])
				}
				e.tiers[f.tier] = true
				if e.where == "" {
					e.where = where
				}
			}
		}
	}
	order := []string{"base", "up", "now", "hist", "nowhist"}
	tw := func(t map[string]bool) string {
		var words []string
		for _, x := range order {
			if t[x] {
				words = append(words, tierWords[x])
			}
		}
		return strings.Join(words, ", ")
	}
	var cliCC []ccFile
	for _, f := range cc {
		if strings.HasSuffix(f.rel, "cli.md") {
			cliCC = append(cliCC, f)
		}
	}
	files := func(ccf []string) string {
		if len(ccf) == 0 {
			return ""
		}
		return fmt.Sprintf("%d files", len(ccf))
	}
	var rows [][]string
	fn := "internal/cli/table.go"
	seen := map[[3]string]bool{}
	for i, l := range sim.ReadText(filepath.Join(tree, fn)) {
		if m := flagRowRe.FindStringSubmatch(l); m != nil {
			idm := searchBounded(idRe, l)
			sp := py.Fields(m[1])
			var longs, shorts []string
			for _, x := range sp {
				if strings.HasPrefix(x, "--") {
					longs = append(longs, x[2:])
				} else {
					shorts = append(shorts, x[1:])
				}
			}
			id := ""
			of := "a session"
			if idm != nil {
				id, of = idm[1], idm[1]
			}
			for _, lg := range longs {
				e := theirsLong[lg]
				spelled := lg
				if e == nil {
					spelled = ""
					for _, k := range longOrder {
						if fold(k) == fold(lg) {
							spelled = k
							e = theirsLong[k]
							break
						}
					}
				}
				key := [3]string{"flag", lg, id}
				if seen[key] {
					continue
				}
				seen[key] = true
				ccf := inCC("--"+lg, cc)
				var short []string
				for _, x := range shorts {
					short = append(short, "-"+x)
				}
				r := []string{"flag", "--" + lg, strings.Join(short, " "), of, fmt.Sprintf("%s:%d", fn, i+1), "", "", "", "", "", files(ccf)}
				if e != nil {
					r[5] = "--" + spelled
					var theirShort, same []string
					for _, x := range sortedSet(e.short) {
						theirShort = append(theirShort, "-"+x)
					}
					for _, x := range shorts {
						if e.short[x] {
							same = append(same, "-"+x)
						}
					}
					r[6], r[7], r[8], r[9] = strings.Join(theirShort, " "), strings.Join(same, " "), tw(e.tiers), e.where
				}
				rows = append(rows, r)
			}
		}
		if m := cmdRowRe.FindStringSubmatch(l); m != nil {
			name := m[1]
			e := theirsCmd[name]
			ccf := inCC(name, cliCC)
			r := []string{"command", name, "", "", fmt.Sprintf("%s:%d", fn, i+1), "", "", "", "", "", files(ccf)}
			if e != nil {
				r[5], r[8], r[9] = name, tw(e.tiers), e.where
			}
			rows = append(rows, r)
		}
	}
	out := sim.Create(w("config-flags.tsv"))
	out.WriteString("what\tname\tshort\tof\twhere_in_gnosh\tcrush_has\tcrush_short\tsame_short\tcrush_tiers\tcrush_example\tin_spec_cc\n")
	for _, r := range rows {
		out.Line(r...)
	}
	out.Close()
	for _, what := range []string{"flag", "command"} {
		var sel, both []([]string)
		for _, r := range rows {
			if r[0] == what {
				sel = append(sel, r)
				if r[5] != "" {
					both = append(both, r)
				}
			}
		}
		inDoc := 0
		var notDoc []string
		for _, r := range both {
			if r[10] != "" {
				inDoc++
				continue
			}
			s := r[1]
			if r[7] != "" {
				s += "/" + r[7]
			}
			notDoc = append(notDoc, s)
		}
		fmt.Printf("%ss of gnosh: %d; that Crush's command line also has: %d, of which Claude Code's documentation has: %d\n", what, len(sel), len(both), inDoc)
		fmt.Printf("   in Crush and not in Claude Code's documentation: %s\n", strings.Join(notDoc, " "))
	}
	fmt.Printf("Crush's command line: %d flags, %d commands\n", len(theirsLong), len(theirsCmd))
}

func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ---- declared Go names ------------------------------------------------------

type declVal struct {
	n     int
	first string
}

type declKinds struct {
	order []string
	v     map[string]declVal
}

type decls map[string]*declKinds

func readDecl(lines []string) decls {
	d := decls{}
	for _, l := range lines {
		p := strings.Split(l, "\t")
		if len(p) != 4 || !py.IsDigits(p[2]) {
			continue
		}
		n, _ := strconv.Atoi(p[2])
		e := d[p[1]]
		if e == nil {
			e = &declKinds{v: map[string]declVal{}}
			d[p[1]] = e
		}
		if _, ok := e.v[p[0]]; !ok {
			e.order = append(e.order, p[0])
		}
		e.v[p[0]] = declVal{n, p[3]}
	}
	return d
}

// runDecl runs the idents tool over a list of files: name -> kind -> (files,
// first).
func runDecl(rows [][2]string, name string) decls {
	lst := w("lists/" + name + ".tsv")
	f := sim.Create(lst)
	for _, r := range rows {
		f.Line(r[0], r[1])
	}
	f.Close()
	out := w("decl-" + name + ".tsv")
	cmd := exec.Command(w("idents"), "-decl", lst, "-out", out)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		sim.Fail("idents -decl %s: %v", lst, err)
	}
	return readDecl(sim.MustLines(out))
}

func idents() {
	tree := sim.Env("NEW_TREE")
	var mineRows, mineTest [][2]string
	for _, p := range sim.WalkFiles(filepath.Join(tree, "internal/config"), ".go") {
		r := [2]string{p, sim.Rel(tree, p)}
		if strings.HasSuffix(p, "_test.go") {
			mineTest = append(mineTest, r)
		} else {
			mineRows = append(mineRows, r)
		}
	}
	mine := runDecl(mineRows, "cfg-new")
	mineT := runDecl(mineTest, "cfg-new-tests")
	type tierSet struct {
		label string
		tiers []string
		d     decls
	}
	theirs := []*tierSet{
		{label: "fork point or upstream", tiers: []string{"base", "up"}},
		{label: "upstream since", tiers: []string{"now", "nowhist"}},
		{label: "history only", tiers: []string{"hist"}},
	}
	files := crushFiles()
	for _, t := range theirs {
		var rows [][2]string
		for _, f := range files {
			in := false
			for _, x := range t.tiers {
				if f.tier == x {
					in = true
				}
			}
			if in && sim.HasPrefix(f.path, cfgDirs...) && strings.HasSuffix(f.path, ".go") {
				rows = append(rows, [2]string{f.disk, f.tier + ":" + f.path})
			}
		}
		t.d = runDecl(rows, "cfg-crush-"+strings.ReplaceAll(t.label, " ", "-"))
	}
	ref := readDecl(sim.MustLines(w("decl-ref.tsv")))
	kinds := []string{"type", "func", "method", "const", "var", "field"}
	in := func(e *declKinds) []string {
		var out []string
		if e == nil {
			return nil
		}
		for _, k := range kinds {
			if _, ok := e.v[k]; ok {
				out = append(out, k)
			}
		}
		return out
	}
	type row struct {
		name, exp, src, mk, file, label, tk, tfile string
		nfiles                                     int
		ref, refWhere                              string
	}
	var rows []row
	type mk2 struct{ src, exp string }
	nMine := map[mk2]int{}
	for _, sd := range []struct {
		src string
		d   decls
	}{{"code", mine}, {"tests", mineT}} {
		names := make([]string, 0, len(sd.d))
		for n := range sd.d {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, name := range names {
			ks := sd.d[name]
			mk := in(ks)
			if len(mk) == 0 {
				continue
			}
			exp := "unexported"
			if py.IsUpperStart(name) {
				exp = "exported"
			}
			nMine[mk2{sd.src, exp}]++
			for _, t := range theirs {
				te := t.d[name]
				tk := in(te)
				if len(tk) == 0 {
					continue
				}
				rk := in(ref[name])
				sum := 0
				for _, k := range te.order {
					for _, kk := range kinds {
						if k == kk {
							sum += te.v[k].n
						}
					}
				}
				r := row{name: name, exp: exp, src: sd.src, mk: strings.Join(mk, ","), file: ks.v[mk[0]].first, label: t.label,
					tk: strings.Join(tk, ","), tfile: te.v[tk[0]].first, nfiles: sum}
				if len(rk) > 0 {
					r.ref, r.refWhere = "yes", ref[name].v[rk[0]].first
				}
				rows = append(rows, r)
				break // the earliest tier that has it
			}
		}
	}
	sorted := append([]row(nil), rows...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if x, y := a.exp != "unexported", b.exp != "unexported"; x != y {
			return !x
		}
		if x, y := a.src != "code", b.src != "code"; x != y {
			return !x
		}
		if x, y := a.ref != "", b.ref != ""; x != y {
			return !x
		}
		return py.Lower(a.name) < py.Lower(b.name)
	})
	out := sim.Create(w("config-idents.tsv"))
	out.WriteString("name\texported\tin_gnosh\tgnosh_kinds\tgnosh_file\tcrush_tier\tcrush_kinds\tcrush_file\tcrush_files_declaring\tunrelated_go_declares_it\twhere\n")
	for _, r := range sorted {
		out.Line(r.name, r.exp, r.src, r.mk, r.file, r.label, r.tk, r.tfile, strconv.Itoa(r.nfiles), r.ref, r.refWhere)
	}
	out.Close()
	nkeys := make([]mk2, 0, len(nMine))
	for k := range nMine {
		nkeys = append(nkeys, k)
	}
	sort.Slice(nkeys, func(i, j int) bool {
		if nkeys[i].src != nkeys[j].src {
			return nkeys[i].src < nkeys[j].src
		}
		return nkeys[i].exp < nkeys[j].exp
	})
	d := py.NewDict()
	for _, k := range nkeys {
		d.Set(py.Tuple{k.src, k.exp}, nMine[k])
	}
	fmt.Printf("names internal/config declares: %s\n", py.Repr(d))
	type ck struct{ exp, src, label, ref string }
	c := map[ck]int{}
	for _, r := range rows {
		k := ck{r.exp, r.src, r.label, "not in unrelated Go"}
		if r.ref != "" {
			k.ref = "unrelated Go has it too"
		}
		c[k]++
	}
	ckeys := make([]ck, 0, len(c))
	for k := range c {
		ckeys = append(ckeys, k)
	}
	sort.Slice(ckeys, func(i, j int) bool {
		a, b := ckeys[i], ckeys[j]
		for _, p := range [][2]string{{a.exp, b.exp}, {a.src, b.src}, {a.label, b.label}, {a.ref, b.ref}} {
			if p[0] != p[1] {
				return p[0] < p[1]
			}
		}
		return false
	})
	for _, k := range ckeys {
		fmt.Printf("  %-11s %-6s %-24s %-26s %d\n", k.exp, k.src, k.label, k.ref, c[k])
	}
	byName := append([]row(nil), rows...)
	sort.SliceStable(byName, func(i, j int) bool { return py.Lower(byName[i].name) < py.Lower(byName[j].name) })
	for _, r := range byName {
		if r.exp == "unexported" && r.ref == "" {
			fmt.Printf("    %s [%s, %s] <- %s (%s; %d Crush files)\n", r.name, r.mk, r.src, r.tfile, r.tk, r.nfiles)
		}
	}
}

// ---- the brand in a name ----------------------------------------------------

// jsonString is json.loads(s) for the text of one JSON string: its value,
// or false where Python's json module would raise or give no string.
func jsonString(s string) (string, bool) {
	ws := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }
	i := 0
	for i < len(s) && ws(s[i]) {
		i++
	}
	if i >= len(s) || s[i] != '"' {
		return "", false
	}
	i++
	var sb strings.Builder
	hex4 := func(at int) (rune, bool) {
		if at+4 > len(s) {
			return 0, false
		}
		v, err := strconv.ParseUint(s[at:at+4], 16, 32)
		if err != nil || strings.ContainsAny(s[at:at+4], "+-") {
			return 0, false
		}
		return rune(v), true
	}
	for {
		if i >= len(s) {
			return "", false
		}
		c := s[i]
		switch {
		case c == '"':
			i++
			for i < len(s) && ws(s[i]) {
				i++
			}
			if i != len(s) {
				return "", false
			}
			return sb.String(), true
		case c < 0x20:
			return "", false
		case c != '\\':
			r, n := utf8.DecodeRuneInString(s[i:])
			sb.WriteRune(r)
			i += n
			continue
		}
		if i+1 >= len(s) {
			return "", false
		}
		e := s[i+1]
		i += 2
		switch e {
		case '"', '\\', '/':
			sb.WriteByte(e)
		case 'b':
			sb.WriteByte('\b')
		case 'f':
			sb.WriteByte('\f')
		case 'n':
			sb.WriteByte('\n')
		case 'r':
			sb.WriteByte('\r')
		case 't':
			sb.WriteByte('\t')
		case 'u':
			r, ok := hex4(i)
			if !ok {
				return "", false
			}
			i += 4
			if r >= 0xd800 && r <= 0xdbff && i+6 <= len(s) && s[i] == '\\' && s[i+1] == 'u' {
				if r2, ok := hex4(i + 2); ok && r2 >= 0xdc00 && r2 <= 0xdfff {
					r = (r-0xd800)<<10 + (r2 - 0xdc00) + 0x10000
					i += 6
				}
			}
			sb.WriteRune(r)
		default:
			return "", false
		}
	}
}

type pair struct{ a, b string }

func minPair(s map[pair]bool) pair {
	var best pair
	first := true
	for p := range s {
		if first || p.a < best.a || p.a == best.a && p.b < best.b {
			best, first = p, false
		}
	}
	return best
}

// brand: names in strings of the tree's Go code that hold gnosh, klash or
// crash and that stand in Crush's Go code with crush in its place; and the
// same for file names. (crash is an earlier name of the fork and also a
// word: a row for it is the word.)
func brand() {
	theirs := map[string]map[pair]bool{}
	for _, fn := range []string{"strings-ext-all.tsv", "strings-since-all.tsv"} {
		if !sim.Exists(w(fn)) {
			continue
		}
		for _, l := range sim.MustLines(w(fn)) {
			p := strings.Split(l, "\t")
			if len(p) < 3 {
				continue
			}
			s, ok := jsonString(p[2])
			if !ok {
				s = strings.Trim(p[2], `"`)
			}
			if hasWordFold(s, "crush") && py.Len(s) <= 80 {
				k := sim.Brand(py.Lower(s))
				if theirs[k] == nil {
					theirs[k] = map[pair]bool{}
				}
				theirs[k][pair{s, p[0]}] = true
			}
		}
	}
	theirFiles := map[string]map[pair]bool{}
	for _, f := range crushFiles() {
		base := sim.AfterLast(f.path, "/")
		if hasWordFold(base, "crush") {
			k := sim.Brand(py.Lower(base))
			if theirFiles[k] == nil {
				theirFiles[k] = map[pair]bool{}
			}
			theirFiles[k][pair{base, f.tier + ":" + f.path}] = true
		}
	}
	tree := sim.Env("NEW_TREE")
	var rows [][]string
	seen := map[pair]bool{}
	for _, f := range sim.NewTreeFiles("") {
		base := sim.AfterLast(f.Rel, "/")
		if hasWordFold(base, "gnosh", "klash", "crash") {
			k := sim.Brand(py.Lower(base))
			if tf, ok := theirFiles[k]; ok && !seen[pair{"file", base}] {
				seen[pair{"file", base}] = true
				ex := minPair(tf)
				rows = append(rows, []string{"file name", base, f.Group, f.Rel, ex.a, ex.b, strconv.Itoa(len(tf))})
			}
		}
		if !strings.HasSuffix(f.Rel, ".go") || f.Group == "third-party" {
			continue
		}
		strs, _ := literals(filepath.Join(tree, f.Rel))
		for _, s := range strs {
			// names only: a string with a space in it is a phrase, and what
			// Crush's code says in phrases is not written into a file here
			if py.Len(s.s) > 80 || strings.Contains(py.Strip(s.s), " ") || !hasWordFold(s.s, "gnosh", "klash", "crash") {
				continue
			}
			k := sim.Brand(py.Lower(s.s))
			label := f.Group
			if strings.HasSuffix(f.Rel, "_test.go") {
				label += " (test)"
			}
			if t, ok := theirs[k]; ok && !seen[pair{label, s.s}] {
				seen[pair{label, s.s}] = true
				ex := minPair(t)
				rows = append(rows, []string{"string", s.s, label, fmt.Sprintf("%s:%d", f.Rel, s.line), ex.a, ex.b, strconv.Itoa(len(t))})
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		if a[2] != b[2] {
			return a[2] < b[2]
		}
		return py.Lower(a[1]) < py.Lower(b[1])
	})
	out := sim.Create(w("config-brand.tsv"))
	out.WriteString("what\tin_gnosh\tgroup\twhere\tin_crush\tcrush_example\tcrush_spellings\n")
	for _, r := range rows {
		out.Line(r...)
	}
	out.Close()
	type gk struct{ what, group string }
	c := map[gk]int{}
	for _, r := range rows {
		c[gk{r[0], r[2]}]++
	}
	keys := make([]gk, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].what != keys[j].what {
			return keys[i].what < keys[j].what
		}
		return keys[i].group < keys[j].group
	})
	d := py.NewDict()
	for _, k := range keys {
		d.Set(py.Tuple{k.what, k.group}, c[k])
	}
	fmt.Printf("names of gnosh's that Crush has with its own name in place: %s\n", py.Repr(d))
}
