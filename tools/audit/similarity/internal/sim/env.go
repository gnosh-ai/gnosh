// Package sim is what the similarity audit's programs share: their
// settings, the lists of files they pass to each other, the grouping of the
// new tree's files by CARRIED.md, and the earlier inventory's line scan
// (taint.go), which the line measures are made with.
//
// Every place and commit comes from the environment, so that run.sh can
// point the audit at any checkout:
//
//	CRUSH_REPO   a git clone whose remote "upstream" is charmbracelet/crush,
//	             with all of its branches and tags fetched (the earlier
//	             gnosh's clone serves, and then OLD_MAIN is in it too)
//	FORK_POINT   the commit of Crush the earlier gnosh was forked from
//	UPSTREAM     the commit of Crush's main branch compared against
//	OLD_MAIN     the earlier gnosh's last commit (for calibration and for the
//	             "earlier gnosh" corpus); empty to leave those out
//	NEW_TREE     a clean copy of the commit of the new gnosh being audited
//	WORK         where raw working files and outputs go
//	GOROOT_SRC   Go's own source tree (default: go env GOROOT, then /src)
//	MODCACHE     a Go module cache holding the Charm libraries and the other
//	             dependencies at the versions the earlier gnosh pinned
//	             (default: go env GOMODCACHE)
//	CTLCACHE     a Go module cache holding the control programs
//	INVENTORY    the earlier inventory's output folder (scan.tsv,
//	             classified.json); empty to leave out what needs it
//	SINCE_REPO   a second clone (it may borrow CRUSH_REPO's objects) whose
//	             remote "upstream" was fetched later than CRUSH_REPO's; what
//	             it holds that CRUSH_REPO's upstream refs do not reach is the
//	             corpus "since". Empty to leave that corpus out.
//	UPSTREAM_NOW the commit of Crush's main branch in SINCE_REPO
//
// run.sh sets them all. A program run by hand needs the ones it reads.
package sim

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
)

var defaults = map[string]string{
	"FORK_POINT":   "52c75da8acbcd11dc269ae582f3ed7947ba3cff6",
	"UPSTREAM":     "7ef47d5c85f3b2b55eee234b51ba5275d61bab4a",
	"OLD_MAIN":     "1c77d2bd58482c37dd858b24326a6e1829117904",
	"INVENTORY":    "",
	"SINCE_REPO":   "",
	"UPSTREAM_NOW": "",
}

var (
	envMu    sync.Mutex
	envCache = map[string]string{}
)

// Env is a setting: the environment's value when the variable is set, even
// to nothing, else its default. A setting with no default that is not set
// ends the program with a message that names it.
func Env(name string) string {
	envMu.Lock()
	defer envMu.Unlock()
	if v, ok := envCache[name]; ok {
		return v
	}
	v, ok := os.LookupEnv(name)
	if !ok {
		switch name {
		case "GOROOT_SRC":
			v, ok = filepath.Join(goEnv("GOROOT"), "src"), true
		case "MODCACHE":
			v, ok = goEnv("GOMODCACHE"), true
		default:
			v, ok = defaults[name]
		}
	}
	if !ok {
		Fail("set %s (run.sh sets it; see the head of run.sh)", name)
	}
	envCache[name] = v
	return v
}

func goEnv(name string) string {
	out, err := exec.Command("go", "env", name).Output()
	if err != nil {
		Fail("go env %s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}

// Fail prints a message and ends the program.
func Fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// Work is a path inside WORK.
func Work(parts ...string) string {
	return filepath.Join(append([]string{Env("WORK")}, parts...)...)
}

// OutPath is a path inside WORK whose directory is made first.
func OutPath(parts ...string) string {
	p := Work(parts...)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		Fail("%v", err)
	}
	return p
}

// Exists reports whether a path exists.
func Exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// IsDir reports whether a path is a directory (through a link).
func IsDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// Size is os.path.getsize: -1 when it cannot be read.
func Size(p string) int64 {
	st, err := os.Stat(p)
	if err != nil {
		return -1
	}
	return st.Size()
}

// CharmLibs is Charm's separately published libraries, at the versions the
// earlier gnosh's go.mod pinned. Corpus (d).
var CharmLibs = []string{
	"charm.land/bubbles/v2@v2.2.1",
	"charm.land/bubbletea/v2@v2.1.0",
	"charm.land/catwalk@v0.52.49",
	"charm.land/fang/v2@v2.0.1",
	"charm.land/fantasy@v0.45.1",
	"charm.land/glamour/v2@v2.0.1",
	"charm.land/lipgloss/v2@v2.0.6",
	"charm.land/log/v2@v2.0.1",
	"charm.land/x/vcr@v0.1.1",
	"github.com/charmbracelet/colorprofile@v0.4.3",
	"github.com/charmbracelet/openai-go@v0.0.0-20260921175203-216db9e71b83",
	"github.com/charmbracelet/ultraviolet@v0.0.0-20261008173134-6b8d4baf91b4",
	"github.com/charmbracelet/x/ansi@v0.11.9",
	"github.com/charmbracelet/x/editor@v0.2.0",
	"github.com/charmbracelet/x/etag@v0.2.0",
	"github.com/charmbracelet/x/exp/charmtone@v0.1.0",
	"github.com/charmbracelet/x/exp/golden@v0.1.0",
	"github.com/charmbracelet/x/exp/ordered@v0.1.0",
	"github.com/charmbracelet/x/exp/slice@v0.1.0",
	"github.com/charmbracelet/x/exp/strings@v0.1.0",
	"github.com/charmbracelet/x/powernap@v0.1.6",
	"github.com/charmbracelet/x/term@v0.2.2",
	"github.com/charmbracelet/x/termios@v0.1.1",
	"github.com/charmbracelet/x/windows@v0.2.2",
}

// A Control is one program of the control set: unrelated Go code of a
// similar kind. The first three are packages of Go's standard library, the
// rest are permissively licensed command-line programs.
type Control struct {
	Name, Dir, Licence, Module string
}

var controlModules = []Control{
	{"ctl:fzf", "", "MIT", "github.com/junegunn/fzf@v0.75.0"},
	{"ctl:ollama", "", "MIT", "github.com/ollama/ollama@v0.40.16"},
	{"ctl:gh", "", "MIT", "github.com/cli/cli/v2@v2.104.0"},
	{"ctl:mvdan-sh", "", "BSD-3-Clause", "mvdan.cc/sh/v3@v3.14.1"},
}

// Controls is the control set as it is named: the three packages of Go's
// own source with their folders, the four programs with their modules.
func Controls() []Control {
	src := Env("GOROOT_SRC")
	out := []Control{
		{"ctl:go-net-http", filepath.Join(src, "net/http"), "BSD-3-Clause", ""},
		{"ctl:go-os-exec", filepath.Join(src, "os/exec"), "BSD-3-Clause", ""},
		{"ctl:go-text-template", filepath.Join(src, "text/template"), "BSD-3-Clause", ""},
	}
	return append(out, controlModules...)
}

// NameControls is unrelated libraries that do what a Charm library does,
// for one comparison only: how many exported names a package of new code
// shares with them (names api). Not part of the control set.
var NameControls = []string{
	"github.com/gdamore/tcell/v2@v2.13.10", // a terminal library, Apache-2.0
	"github.com/muesli/termenv@v0.16.0",    // a terminal colour library, MIT
}

// TextExtsSkip is the endings of files that are never text.
var TextExtsSkip = []string{".png", ".jpg", ".jpeg", ".gif", ".ico", ".pdf", ".gz", ".zip", ".db", ".ldb", ".wasm", ".ttf", ".woff", ".woff2"}

// HasSuffix is Python's s.endswith(tuple).
func HasSuffix(s string, suffixes ...string) bool {
	for _, x := range suffixes {
		if strings.HasSuffix(s, x) {
			return true
		}
	}
	return false
}

// HasPrefix is Python's s.startswith(tuple).
func HasPrefix(s string, prefixes ...string) bool {
	for _, x := range prefixes {
		if strings.HasPrefix(s, x) {
			return true
		}
	}
	return false
}

// ModPath is a module path with a version as the module cache spells its
// folder: a capital becomes an exclamation mark and the small letter.
func ModPath(mod string) string {
	var sb strings.Builder
	for _, r := range mod {
		if r >= 'A' && r <= 'Z' {
			sb.WriteByte('!')
			sb.WriteRune(unicode.ToLower(r))
			continue
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// ModDir is the folder of a module in the first of the caches that has it
// (MODCACHE, then CTLCACHE, when none are named), or "".
func ModDir(mod string, caches ...string) string {
	if len(caches) == 0 {
		caches = []string{Env("MODCACHE"), Env("CTLCACHE")}
	}
	for _, c := range caches {
		d := filepath.Join(c, ModPath(mod))
		if IsDir(d) {
			return d
		}
	}
	return ""
}

// ControlDirs is the control set's programs that are at hand, with their
// folders; one that is missing is reported.
func ControlDirs() []Control {
	var out []Control
	for _, c := range Controls() {
		if c.Module == "" {
			out = append(out, c)
			continue
		}
		if d := ModDir(c.Module, Env("CTLCACHE"), Env("MODCACHE")); d != "" {
			c.Dir = d
			out = append(out, c)
		} else {
			fmt.Fprintln(os.Stderr, "control missing from the module caches:", c.Module)
		}
	}
	return out
}

// Git runs git in a repository and returns what it printed; a failure ends
// the program, as Python's check=True did.
func Git(repo string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		Fail("git -C %s %s: %v: %s", repo, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return py.Decode(out)
}

// ReadText is the earlier inventory's text_lines of a file: nil when the
// file cannot be read or holds a NUL byte in its first 8 KiB, else its text,
// read as Python reads UTF-8 with errors replaced, split at each \n.
func ReadText(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return TextLines(data)
}

// WalkFiles is the scripts' walk_files: every file under root, a folder's
// own files (sorted) before its folders (sorted), leaving out .git, and,
// when exts are given, the files whose names do not end with one of them.
// A link to a folder is not followed; a link to a file is listed.
func WalkFiles(root string, exts ...string) []string {
	var out []string
	var walk func(dir string)
	walk = func(dir string) {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		var dirs []string
		for _, e := range ents {
			p := filepath.Join(dir, e.Name())
			isDir := e.IsDir()
			if e.Type()&os.ModeSymlink != 0 {
				if IsDir(p) {
					continue // listed among the folders and not walked
				}
			} else if isDir {
				if e.Name() != ".git" {
					dirs = append(dirs, p)
				}
				continue
			}
			if len(exts) > 0 && !HasSuffix(e.Name(), exts...) {
				continue
			}
			out = append(out, p)
		}
		for _, d := range dirs {
			walk(d)
		}
	}
	if IsDir(root) {
		walk(filepath.Clean(root))
	}
	return out
}

// Rel is os.path.relpath(p, base).
func Rel(base, p string) string {
	r, err := filepath.Rel(base, p)
	if err != nil {
		return p
	}
	return r
}

// ReadLines reads a text file a line at a time as Python's open() does:
// \r\n and \r end lines too, and each line is given without its end. The
// bytes are read with errors replaced.
func ReadLines(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return TextFileLines(data), nil
}

// TextFileLines splits a file's bytes into lines as ReadLines does.
func TextFileLines(data []byte) []string {
	s := py.Decode(data)
	if strings.IndexByte(s, '\r') >= 0 {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
	}
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}

// MustLines is ReadLines that ends the program when the file cannot be
// read, as Python's open() did.
func MustLines(path string) []string {
	l, err := ReadLines(path)
	if err != nil {
		Fail("%v", err)
	}
	return l
}

// ReadList reads one of the lists the audit writes: tab-separated fields,
// one row per line.
func ReadList(path string) [][]string {
	var out [][]string
	for _, l := range MustLines(path) {
		out = append(out, strings.Split(l, "\t"))
	}
	return out
}

// A Row is one row of a table with a header, as Python's csv.DictReader
// with tabs and no quoting gives it.
type Row map[string]string

// ReadTable reads a tab-separated table whose first line names its columns.
func ReadTable(path string) []Row {
	lines := MustLines(path)
	if len(lines) == 0 {
		return nil
	}
	cols := strings.Split(lines[0], "\t")
	out := make([]Row, 0, len(lines)-1)
	for _, l := range lines[1:] {
		if l == "" {
			continue
		}
		f := strings.Split(l, "\t")
		r := make(Row, len(cols))
		for i, c := range cols {
			if i < len(f) {
				r[c] = f[i]
			}
		}
		out = append(out, r)
	}
	return out
}

// Int is Python's int() of a field the tools wrote: 0 when it is empty.
func Int(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		if s == "" {
			return 0
		}
		Fail("not a number: %q", s)
	}
	return n
}

// Float is Python's float() of a field the tools wrote.
func Float(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		Fail("not a number: %q", s)
	}
	return f
}

// Writer is a buffered file, made with its folder.
type Writer struct {
	*bufio.Writer
	f *os.File
}

// Create makes a file for writing.
func Create(path string) *Writer {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		Fail("%v", err)
	}
	f, err := os.Create(path)
	if err != nil {
		Fail("%v", err)
	}
	return &Writer{bufio.NewWriterSize(f, 1<<20), f}
}

// Append opens a file to add to its end.
func Append(path string) *Writer {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		Fail("%v", err)
	}
	return &Writer{bufio.NewWriterSize(f, 1<<20), f}
}

// Close flushes and closes the file.
func (w *Writer) Close() {
	if err := w.Flush(); err != nil {
		Fail("%v", err)
	}
	if err := w.f.Close(); err != nil {
		Fail("%v", err)
	}
}

// Line writes fields joined by tabs, and a line end.
func (w *Writer) Line(fields ...string) {
	for i, f := range fields {
		if i > 0 {
			w.WriteByte('\t')
		}
		w.WriteString(f)
	}
	w.WriteByte('\n')
}

// Copy writes what r reads.
func (w *Writer) Copy(r io.Reader) { _, _ = io.Copy(w, r) }

// SortedKeys returns a map's keys in order.
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ---- the new tree's files, grouped ------------------------------------------

// The three kinds of row of CARRIED.md's tables.
var (
	bt      = "`"
	rowRe   = regexp.MustCompile("^\\| " + bt + "([^" + bt + "]+)" + bt + " \\| " + bt + "([^" + bt + "]+)" + bt + " \\| ([^|]+?) \\| ([0-9,]+) \\| ([0-9.]+%|n/a \\(binary\\)) \\| ([0-9]+|n/a \\(binary\\)) \\| " + bt + "([0-9a-f]{64})" + bt + " \\| (.*?) \\|$")
	toolRe  = regexp.MustCompile("^\\| " + bt + "([^" + bt + "]+)" + bt + " \\| " + bt + "([^" + bt + "]+)" + bt + " \\| ([" + py.WordClass + "]+) \\| ([0-9]+) \\| ([0-9,]+) \\| ([0-9.]+)% \\| ([0-9]+) \\| " + bt + "([0-9a-f]{64})" + bt + " \\| (.*?) \\|$")
	benchRe = regexp.MustCompile("^\\| " + bt + "([^" + bt + "]+)" + bt + " \\| (carried|carried with changes|not brought|brought, then rewritten in Go) \\| ([0-9,]+) \\| ([0-9.]+)% \\| ([0-9]+) \\| " + bt + "([0-9a-f]{64})" + bt + " \\| ([^|]*?) \\| (.*?) \\|$")
)

// A Carried is one row of CARRIED.md's tables. Kind is carried, carried
// with changes or third-party (the table of files); carried with larger
// changes (the tools); or, for the bench, "bench: carried", "bench: carried
// with changes", "bench: not brought" (a file that was staged and is not in
// the tree) and "bench: brought, then rewritten in Go" (a file that was
// brought and is not in the tree any more). Share and Run are nil for
// binary test data.
type Carried struct {
	Old, Kind, Verdict string
	Bytes              int
	Share              *float64
	Run                *int
	SHA, Kept, Change  string
}

// CarriedTable reads CARRIED.md's three tables from a tree.
func CarriedTable(tree string) map[string]Carried {
	if tree == "" {
		tree = Env("NEW_TREE")
	}
	out := map[string]Carried{}
	num := func(s string) int { return Int(strings.ReplaceAll(s, ",", "")) }
	for _, line := range MustLines(filepath.Join(tree, "CARRIED.md")) {
		if m := rowRe.FindStringSubmatch(line); m != nil {
			c := Carried{Old: m[2], Kind: strings.TrimSpace(m[3]), Bytes: num(m[4]), SHA: m[7], Change: m[8]}
			if !strings.HasPrefix(m[5], "n/a") {
				s, r := Float(strings.TrimRight(m[5], "%")), Int(m[6])
				c.Share, c.Run = &s, &r
			}
			out[m[1]] = c
			continue
		}
		if m := toolRe.FindStringSubmatch(line); m != nil {
			s, r := Float(m[6]), Int(m[7])
			out[m[1]] = Carried{Old: m[2], Kind: "carried with larger changes", Verdict: m[3], Bytes: num(m[5]), Share: &s, Run: &r, SHA: m[8], Change: m[9]}
			continue
		}
		if m := benchRe.FindStringSubmatch(line); m != nil {
			s, r := Float(m[4]), Int(m[5])
			out[m[1]] = Carried{Old: m[1], Kind: "bench: " + m[2], Bytes: num(m[3]), Share: &s, Run: &r, SHA: m[6], Kept: strings.TrimSpace(m[7]), Change: m[8]}
		}
	}
	return out
}

// ThirdPartyData is the data PROVENANCE.md says is not gnosh's, beyond what
// CARRIED.md lists.
var ThirdPartyData = []string{
	"internal/text/testdata/",
	"internal/text/LICENSE-UNICODE.txt",
	"internal/markdown/testdata/spec/commonmark-0.31.2.json",
	"internal/markdown/testdata/spec/gfm-0.29.json",
}

// Generated is the Go files that hold tables generated from someone else's
// data. They are new code for the scan; the tables are named so a reader
// can tell.
var Generated = []string{"internal/text/tables.go", "internal/markdown/entity.go"}

// KindOf says what sort of file it is: code, prompt (model-facing text the
// program embeds), testdata, doc or other.
func KindOf(path string) string {
	base := path[strings.LastIndex(path, "/")+1:]
	switch {
	case strings.HasPrefix(path, "internal/prompt/texts/") || strings.HasPrefix(path, "internal/app/agentdef/builtin/"):
		return "prompt"
	case strings.Contains(path, "/testdata/"):
		return "testdata"
	case HasSuffix(base, ".go", ".gno", ".sh", ".py"):
		return "code"
	case strings.HasSuffix(base, ".md"):
		return "doc"
	}
	return "other"
}

// A TreeFile is one file of the new tree: its path, its group (new,
// carried, carried-tools, carried-bench or third-party) and its kind.
type TreeFile struct{ Rel, Group, Kind string }

// NewTreeFiles lists every file of the new tree. carried holds the files
// that are byte for byte the earlier gnosh's or differ by the few lines
// CARRIED.md names; carried-tools (internal/gnovm/tools) and carried-bench
// (the bench files CARRIED.md calls carried with changes) are the ones
// whose changes are larger.
func NewTreeFiles(tree string) []TreeFile {
	if tree == "" {
		tree = Env("NEW_TREE")
	}
	car := CarriedTable(tree)
	var out []TreeFile
	for _, p := range WalkFiles(tree) {
		rel := Rel(tree, p)
		group := "new"
		if c, ok := car[rel]; ok {
			switch c.Kind {
			case "third-party":
				group = "third-party"
			case "carried with larger changes":
				group = "carried-tools"
			case "bench: carried with changes":
				group = "carried-bench"
			default:
				group = "carried"
			}
		} else if HasPrefix(rel, ThirdPartyData...) {
			group = "third-party"
		}
		out = append(out, TreeFile{rel, group, KindOf(rel)})
	}
	return out
}

// SplitExt is Python's os.path.splitext(p)[1]: the last dot and what
// follows it in the file name, unless the name has nothing but dots before
// it.
func SplitExt(p string) string {
	sep := strings.LastIndex(p, "/")
	dot := strings.LastIndex(p, ".")
	if dot > sep {
		for i := sep + 1; i < dot; i++ {
			if p[i] != '.' {
				return p[dot:]
			}
		}
	}
	return ""
}

// RSplitAt is Python's s.rsplit(sep, 1)[0].
func RSplitAt(s, sep string) string {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i]
	}
	return s
}

// AfterLast is Python's s.rsplit(sep, 1)[-1].
func AfterLast(s, sep string) string {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[i+len(sep):]
	}
	return s
}
