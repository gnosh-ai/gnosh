// Review makes the list for the hand review, and keeps its record.
//
// It gathers, for the new code, the twenty highest files of each measure
// against Crush (crush), Crush's whole history (hist), Charm's libraries
// (libs) and, when it was built, what Charm has published since the crush
// corpus was fetched (since), and every file above the control set's
// highest, and says for each match what the matched lines of the NEW file
// are made of. That sorting is done on the new tree's own lines only, by
// simple rules:
//
//	list or table      rows of literals: a list of strings, a table of test
//	                   cases, a map of names to true
//	struct fields      a struct whose fields carry json tags, or an enum block
//	locked accessor    a method that takes a lock, reads or sets a field, and
//	                   returns
//	test scaffold      the head of a table-driven test or a fuzz test, its
//	                   loop and its first call
//	short function     one-line getters and setters in a row
//	error plumbing     calls followed by `if err != nil`
//	other              none of the above: the ones to read first
//
// The sorting is an aid, not the judgement. Every match in review.tsv was
// read on both sides (peek); verdicts below records the ones that are not
// plain idiom, by file. A later run reads again what is new in its list or
// has moved (another value, other lines, another source), and keeps the
// earlier reading of a match that stands as it stood, in lines that did not
// change: README.md says how many of each a run had. Output:
// WORK/review.tsv, and WORK/review.md, which is the per-file table README.md
// carries.
package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/gnosh-ai/gnosh/tools/audit/internal/py"
	"github.com/gnosh-ai/gnosh/tools/audit/similarity/internal/sim"
)

const (
	sp = "[" + py.SpaceClass + "]"
	wd = "[" + py.WordClass + "]"
)

var (
	litRe     = regexp.MustCompile(`^` + sp + `*(?:\{.*\},?|"[^"]*",?(?:` + sp + `*"[^"]*",?)*|` + "`[^`]*`" + `,?|[` + py.WordClass + `."'-]+:` + sp + `*.*,|-?[\p{Nd}.x]+,?)` + sp + `*(?://.*)?$`)
	trueMapRe = regexp.MustCompile(`"` + sp + `*:` + sp + `*true`)
	fieldRe   = regexp.MustCompile(`^` + sp + `*` + wd + `+` + sp + `+[` + py.WordClass + `.\[\]*{}]+` + sp + "+`json:\"" +
		`|^` + sp + `*[A-Z]` + wd + `*` + sp + `*(?://.*)?$` +
		`|^` + sp + `*` + wd + `+` + sp + `+` + wd + `+` + sp + `*=` + sp + `*(?:iota|"[^"]*"|\p{Nd}+)`)
	lockRe = regexp.MustCompile(`\.(?:R?Lock|R?Unlock)\(\)`)
	testRe = regexp.MustCompile(`^` + sp + `*(?:func (?:Test|Fuzz|Benchmark)` + wd + `*\(|t\.Run\(|t\.Parallel\(\)|f\.Add\(|f\.Fuzz\(|for _, ` + wd +
		`+ := range (?:tests|cases|tt|tc)|` + wd + `+ := \[\]struct|(?:tests|cases) := )`)
	oneLineRe = regexp.MustCompile(`^` + sp + `*func \([^)]*\) ` + wd + `+\([^)]*\)[^{]*\{ .* \}` + sp + `*$`)
	// "return .*err" and a word boundary after it, which Go's \b (ASCII
	// only) would not give as Python's does
	errRe = regexp.MustCompile(`if err != nil|return .*err(?:[^` + py.WordClass + `]|$)`)
)

func classify(lines []string) string {
	var body []string
	for _, l := range lines {
		s := py.Strip(l)
		if s == "" || strings.HasPrefix(s, "//") {
			continue
		}
		switch s {
		case "}", "{", ")", "(", "})", "},":
			continue
		}
		body = append(body, l)
	}
	if len(body) == 0 {
		return "other"
	}
	n := float64(len(body))
	share := func(rx *regexp.Regexp) float64 {
		k := 0
		for _, l := range body {
			if rx.MatchString(l) {
				k++
			}
		}
		return float64(k) / n
	}
	lit := share(litRe)
	if share(trueMapRe) >= 0.3 || lit >= 0.6 {
		return "list or table"
	}
	if share(testRe) >= 0.25 || (share(testRe) > 0 && lit >= 0.3) {
		return "test scaffold"
	}
	if share(lockRe) >= 0.2 {
		return "locked accessor"
	}
	if share(fieldRe) >= 0.5 {
		return "struct fields"
	}
	if share(oneLineRe) >= 0.4 {
		return "short function"
	}
	if share(errRe) >= 0.3 {
		return "error plumbing"
	}
	return "other"
}

// verdicts is what the reading of both sides found, for the matches that
// the rules above leave as "other" or that deserve a word. Keyed by the new
// file; the text is the judgement that goes into the table. Everything not
// named here was read and is what its sort says it is.
var verdicts = map[string]string{
	"internal/filelock/filelock_test.go":      "forced by an interface: the first four lines of a test that takes a lock with File(ctx, path), the one name the carried code calls; the test bodies differ",
	"internal/memjoin/tasks.go":               "idiom: an eleven-line loop that says whether two slices are equal, as any Go program writes it (it moved, with the file's new task-list type, to lines 142 to 152)",
	"internal/ui/tool.go":                     "idiom: the three-line loop that reverses a slice in place",
	"internal/app/print.go":                   "forced by a format: the two bit operations and the one Sprintf that make a version-4 UUID (RFC 9562); the struct fields are Claude Code's stream-json field names",
	"internal/transcript/id.go":               "forced by a format: writing sixteen bytes as a UUID with hex.Encode and four dashes; the source is Google's uuid package, vendored in Crush's history, not Charm's code",
	"internal/llm/errors_test.go":             "short common pattern: six rows of a table test for the Retry-After and Retry-After-Ms headers, the same shape of row as a test in Charm's fantasy library; the cases are worded differently and the code under test shares nothing",
	"internal/gnovm/racedetector_off_test.go": "idiom: one line, the constant raceEnabled, which two carried tests read (the first audit's finding 5; the other four pairs were renamed)",
	"internal/markdown/entity.go":             "a table of data: a map of 253 names to strings, generated from Python's html.entities; it matches any Go map of string pairs",
	"internal/text/tables.go":                 "a table of data: packed strings joined with +, generated from the Unicode Character Database (regenerated byte for byte in this audit); it matches the tables of golang.org/x/text that Crush's history vendors",
	"internal/config/table.go":                "a table of data: the list of Claude Code's settings keys that gnosh refuses, against lists of command names, and rows of four strings (the environment variables); finding 1 is about the names this file holds",
	"internal/config/config.go":               "a table of data: a const block that names the kinds of setting; the other side is a const block of header names in a library Crush's history vendors",
	"internal/config/state.go":                "short common pattern: eight lines that marshal, make a directory and write a file, each followed by its error",
	"internal/config/jsonc_test.go":           "a table of data: rows of three strings in a table test, and the head of the loop under them",
	"internal/config/hosts_test.go":           "a table of data: pairs of strings that seed a fuzz test",
	"internal/config/load_test.go":            "a table of data: a list of config texts, and a map of host names to true or false",
	"internal/tools/shelltool/rules_test.go":  "a table of data: rows of two strings in a table test (a command, and the program it reaches); the Crush rows are a name and a command, in a test of which commands only read",
	"internal/tools/shelltool/host_test.go":   "test scaffold: the head of a table test (a struct of input and want) and its rows of two strings; the tests are of different things",
	"internal/app/skill/skill_test.go":        "idiom: a test helper that makes a directory and writes a file into it",
	"internal/app/askuser_test.go":            "test scaffold: rows of a table test and the head of the loop under them",
	"internal/app/askuser.go":                 "single lines: a JSON field tag of Claude Code's AskUserQuestion, and the first line of a type named QuestionForm, a name Crush's question dialog also has (see Names)",
	"internal/app/app.go":                     "a table of data: a list of command and flag names",
	"internal/app/startup.go":                 "a table of data: a struct literal filled field by field",
	"internal/agent/turn.go":                  "a table of data: a struct literal filled field by field",
	"internal/memjoin/session.go":             "a table of data: a struct literal filled field by field",
	"internal/transcript/frames.go":           "a table of data: a struct literal filled field by field",
	"internal/hooks/runner.go":                "a table of data: a struct literal filled field by field",
	"internal/app/texts.go":                   "idiom: the four-line loop that reads a JSON decoder token by token",
	"internal/ui/keys.go":                     "a table of data: rows of two strings (a key and what it does)",
	"internal/diff/lines_test.go":             "a table of data: rows of strings in a table test",
	"internal/core/message.go":                "forced by an interface: JSON field names of the model APIs (text, id, tool_use_id, is_error)",
	"internal/core/llm.go":                    "forced by an interface: stream event names (thinking_delta, tool_use_start and so on) that Anthropic's API documents; Crush's earliest provider code named them the same way",
	"internal/llm/anthropic.go":               "forced by an interface: field and event names of Anthropic's Messages API",
	"internal/app/doctor.go":                  "forced by an interface: three HTTP header lines (Accept, anthropic-version, Authorization)",
	"internal/text/profile.go":                "short common pattern: a Profile type with String and Convert methods, the vocabulary of every Go colour library since termenv; the constants, the conversion and the detection are its own (read against colorprofile's profile.go)",
	"internal/term/seq.go":                    "forced by a standard: control-sequence values of ECMA-48 and the DEC manuals; seven of its 28 names are also names in Charm's x/ansi (finding 4)",
	"internal/term/event.go":                  "forced by a standard: key and modifier names of the kitty keyboard protocol in the usual Go spelling; the set and the order are not those of Charm's ultraviolet (finding 4)",
	"internal/permission/decideshell.go":      "a table of data: sets of command names written as map[string]bool",
	"internal/permission/protect.go":          "a table of data: sets of file names written as map[string]bool; they are most of this small file, hence its cover",
	"internal/filelock/filelock_windows.go":   "forced by an interface: two lines of the Windows file-opening call",
	"internal/filelock/filelock_unix_test.go": "idiom: test set-up lines (t.TempDir, exec.Command, t.Fatal), each of which stands somewhere in Crush, none of them next to another there",
	"internal/tools/shelltool/text.go":        "shape only: a switch that gives each signal its name; the Crush lines, at the fork point and on a branch since, are a switch that gives each tool a title",
	"internal/ui/menu/menu.go":                "idiom: split at line ends, change each line, join again (seven lines)",
	"internal/prompt/replace_test.go":         "idiom: a test helper that writes a file into a directory",
	"internal/prompt/prompt.go":               "a table of data: a const block of text names; the Crush lines are a const block of colours",
	"internal/markdown/golden_test.go":        "short common pattern: the loop of a golden-file test over .md files (name the sub-test after the file, read it, compare), nine lines of the same shape as the one in Charm's glamour",
	"internal/permission/danger_test.go":      "a table of data: a list of command strings",
	"internal/permission/bash_test.go":        "a table of data: rows of a table test",
	"internal/tools/shelltool/bash_test.go":   "a table of data: rows of a table test, and the loop under it",
	"internal/instructions/load_test.go":      "test scaffold: a map from a case's name to a one-line function that changes one option",
	"internal/ui/editor/editor.go":            "short functions: one-line getters and setters in a row; and a struct literal filled field by field",
	"internal/markdown/spec_test.go":          "a table of data: a set of section names written as map[string]bool",
	"internal/llm/llamacpp_test.go":           "test scaffold: the head of an httptest handler (check the path, set Content-Type, write the body)",
	"internal/trust/question_test.go":         "a table of data: a map of inputs to wanted outputs",
	"internal/text/grapheme_test.go":          "test scaffold: the loop of a table test with three results compared",
	"internal/diff/unified_test.go":           "test scaffold: rows and loop of a table test",
	"internal/agent/context_test.go":          "test scaffold: rows and loop of a table test",
	"internal/agent/side_test.go":             "test scaffold: the head of a table test (a struct of in, want, ok)",
	"internal/instructions/text_test.go":      "test scaffold: rows and loop of a table test",
	"internal/transcript/session.go":          "short functions and locked accessors: getters that take the lock and return a field",
	"internal/tools/shelltool/job.go":         "locked accessors: take the lock, read or set one field, return",
	"main_test.go":                            "idiom: a bytes.Buffer behind a mutex with Write and String, the usual helper for reading a process's output from a test",
	"internal/app/harness_test.go":            "idiom: a bytes.Buffer behind a mutex with Write and String",
	"internal/memjoin/harness_test.go":        "idiom: a bytes.Buffer behind a mutex with Write and String",
	"internal/ui/e2e_test.go":                 "idiom: a bytes.Buffer behind a mutex with Write and String",
	"internal/term/terminal_child_test.go":    "idiom: a strings.Builder behind a mutex with Write and String",
	"internal/prompt/wrap_test.go":            "test scaffold: rows and loop of a table test",
	"internal/memjoin/frames.go":              "a table of data: sets of method names written as map[string]bool",
	"internal/permission/readonly.go":         "a table of data: sets of option names written as map[string]bool",
}

type item struct {
	path, measure, corpus, value, lines, source, sourceLines, sort, verdict string
}

// pySlice is Python's s[i:j].
func pySlice(s []string, i, j int) []string {
	n := len(s)
	clamp := func(x int) int {
		if x < 0 {
			x += n
			if x < 0 {
				x = 0
			}
		}
		if x > n {
			x = n
		}
		return x
	}
	i, j = clamp(i), clamp(j)
	if i >= j {
		return nil
	}
	return s[i:j]
}

func stable(rows []sim.Row, less func(a, b sim.Row) bool) []sim.Row {
	s := append([]sim.Row(nil), rows...)
	sort.SliceStable(s, func(i, j int) bool { return less(s[i], s[j]) })
	return s
}

func first(rows []sim.Row, n int) []sim.Row {
	if len(rows) > n {
		return rows[:n]
	}
	return rows
}

func main() {
	atoi, atof := sim.Int, sim.Float
	lines := sim.ReadTable(sim.Work("lines.tsv"))
	tok := sim.ReadTable(sim.Work("tok.tsv"))
	newTree := sim.Env("NEW_TREE")
	var order []string
	items := map[string]*item{} // (path, measure, corpus) -> item

	textOf := func(path, rng string) []string {
		src := sim.ReadText(filepath.Join(newTree, path))
		if rng == "" || !strings.Contains(rng, "-") {
			return src
		}
		ab := strings.Split(rng, "-")
		if len(ab) != 2 {
			sim.Fail("review: not a range of lines: %q", rng)
		}
		return pySlice(src, atoi(ab[0])-1, atoi(ab[1]))
	}
	add := func(path, measure, corp, value, rng, source, srcRng string) {
		key := path + "\x00" + measure + "\x00" + corp
		if _, ok := items[key]; ok {
			return
		}
		srt := ""
		if rng != "" {
			srt = classify(textOf(path, rng))
		}
		items[key] = &item{path: path, measure: measure, corpus: corp, value: value, lines: rng, source: source, sourceLines: srcRng, sort: srt}
		order = append(order, key)
	}

	pre := map[string]string{"core": "crush", "ext": "hist", "libs": "libs", "since": "since"}
	have := map[string]bool{}
	for _, r := range lines {
		have[r["corpus"]] = true
	}
	filter := func(rows []sim.Row, keep func(sim.Row) bool) []sim.Row {
		var out []sim.Row
		for _, r := range rows {
			if keep(r) {
				out = append(out, r)
			}
		}
		return out
	}
	for _, corp := range []string{"core", "ext", "libs", "since"} {
		if !have[corp] {
			continue
		}
		cc := corp
		if corp == "ext" || corp == "since" {
			cc = "core"
		}
		ln := filter(lines, func(r sim.Row) bool {
			return r["set"] == "new-tree" && r["group"] == "new" && (r["kind"] == "code" || r["kind"] == "prompt") && r["corpus"] == corp
		})
		big := filter(ln, func(r sim.Row) bool { return atoi(r["sigd"]) >= 10 })
		for _, r := range first(stable(big, func(a, b sim.Row) bool { return atof(a["share"]) > atof(b["share"]) }), 20) {
			if atof(r["share"]) > 0 {
				add(r["path"], "line share", pre[corp], fmt.Sprintf("%s%% (%s of %s lines)", r["share"], r["sigd_match"], r["sigd"]), "", r["best_src"], "")
			}
		}
		for _, r := range first(stable(ln, func(a, b sim.Row) bool { return atoi(a["rawrun"]) > atoi(b["rawrun"]) }), 20) {
			if atoi(r["rawrun"]) > 0 {
				add(r["path"], "line run", pre[corp], r["rawrun"]+" lines", "", r["top"], "")
			}
		}
		for _, r := range first(stable(ln, func(a, b sim.Row) bool { return atoi(a["lrun"]) > atoi(b["lrun"]) }), 20) {
			if atoi(r["lrun"]) >= 6 {
				add(r["path"], "lines each somewhere in the corpus", pre[corp], r["lrun"]+" lines", "", "", "")
			}
		}
		for _, fl := range [][2]string{{"exact", "exact tokens"}, {"abstract", "abstract tokens"}} {
			form, lab := fl[0], fl[1]
			tn := filter(tok, func(r sim.Row) bool {
				return r["set"] == "new-tree" && r["group"] == "new" && r["corpus"] == corp && r["form"] == form
			})
			tc := filter(tok, func(r sim.Row) bool {
				return strings.HasPrefix(r["set"], "ctl:") && r["corpus"] == cc && r["form"] == form && atoi(r["ntok"]) >= 100
			})
			for _, r := range first(stable(tn, func(a, b sim.Row) bool {
				if va, vb := atoi(a["vrun"]), atoi(b["vrun"]); va != vb {
					return va > vb
				}
				return atoi(a["vcov"]) > atoi(b["vcov"])
			}), 20) {
				if atoi(r["vrun"]) > 0 {
					add(r["path"], lab+", varied run", pre[corp], r["vrun"]+" tokens", r["vrun_target_lines"], r["vrun_source"], r["vrun_source_lines"])
				}
			}
			for _, r := range first(stable(tn, func(a, b sim.Row) bool { return atoi(a["single"]) > atoi(b["single"]) }), 20) {
				if atoi(r["single"]) > 0 {
					add(r["path"], lab+", run with lists and tables", pre[corp], fmt.Sprintf("%s tokens, %s distinct windows", r["single"], r["single_dw"]),
						r["target_lines"], r["source"], r["source_lines"])
				}
			}
			for _, cv := range []struct {
				field, lab2 string
			}{{"vcov", ", varied cover"}, {"cov", ", cover with lists and tables"}} {
				key := func(r sim.Row) float64 { return 100.0 * float64(atoi(r[cv.field])) / float64(max(1, atoi(r["ntok"]))) }
				show := func(v float64) string { return py.Fixed(v, 1) + "%" }
				big := filter(tn, func(r sim.Row) bool { return atoi(r["ntok"]) >= 100 })
				cmax := 0.0
				for _, r := range tc {
					cmax = max(cmax, key(r))
				}
				varied := strings.Contains(cv.lab2, "varied")
				for _, r := range first(stable(big, func(a, b sim.Row) bool { return key(a) > key(b) }), 20) {
					if key(r) > 0 && (key(r) > cmax || cv.lab2 == ", varied cover") {
						if varied {
							add(r["path"], lab+cv.lab2, pre[corp], show(key(r)), r["vrun_target_lines"], r["vrun_source"], r["vrun_source_lines"])
						} else {
							add(r["path"], lab+cv.lab2, pre[corp], show(key(r)), r["target_lines"], r["source"], r["source_lines"])
						}
					}
				}
			}
		}
	}
	tsv := sim.Create(sim.Work("review.tsv"))
	tsv.Line("path", "measure", "corpus", "value", "lines", "source", "source_lines", "sort", "verdict")
	for _, k := range order {
		it := items[k]
		it.verdict = verdicts[it.path]
		tsv.Line(it.path, it.measure, it.corpus, it.value, it.lines, it.source, it.sourceLines, it.sort, it.verdict)
	}
	tsv.Close()

	// one line per file
	by := map[string][]*item{}
	var paths []string
	for _, k := range order {
		it := items[k]
		if _, ok := by[it.path]; !ok {
			paths = append(paths, it.path)
		}
		by[it.path] = append(by[it.path], it)
	}
	sorted := append([]string(nil), paths...)
	sort.Strings(sorted)
	out := []string{"| file | where it stands highest | what the matched lines are | judgement |", "|---|---|---|---|"}
	sorts := newCounter()
	for _, path := range sorted {
		its := by[path]
		best := append([]*item(nil), its...)
		sort.SliceStable(best, func(i, j int) bool {
			a, b := best[i], best[j]
			if ca, cb := a.corpus != "crush", b.corpus != "crush"; ca != cb {
				return !ca
			}
			if va, vb := !strings.Contains(a.measure, "varied run"), !strings.Contains(b.measure, "varied run"); va != vb {
				return !va
			}
			return a.measure < b.measure
		})
		var where []string
		for i, it := range best {
			if i >= 3 {
				break
			}
			tail := ""
			switch {
			case it.lines != "" && it.source != "":
				tail = fmt.Sprintf(" (lines %s <- `%s` %s)", it.lines, it.source, it.sourceLines)
			case it.source != "":
				tail = fmt.Sprintf(" (<- `%s`)", it.source)
			}
			where = append(where, fmt.Sprintf("%s vs %s: %s%s", it.measure, it.corpus, it.value, tail))
		}
		w := strings.Join(where, "; ")
		if len(its) > 3 {
			w += fmt.Sprintf("; and in %d more of the lists", len(its)-3)
		}
		kinds := newCounter()
		for _, it := range its {
			if it.sort != "" {
				kinds.add(it.sort)
			}
		}
		srt := strings.Join(kinds.mostCommon(2), ", ")
		if srt == "" {
			srt = "single lines"
		}
		verdict, ok := verdicts[path]
		if !ok {
			if srt != "other" {
				verdict = "idiom: " + srt
			} else {
				verdict = "idiom (read on both sides)"
			}
		}
		head, _, _ := strings.Cut(srt, ",")
		sorts.add(head)
		shown := strings.ReplaceAll(srt, "other", "code of no one kind")
		out = append(out, fmt.Sprintf("| `%s` | %s | %s | %s |", path, w, shown, verdict))
	}
	md := sim.Create(sim.Work("review.md"))
	md.WriteString(strings.Join(out, "\n") + "\n")
	md.Close()
	counts := py.NewDict()
	for _, k := range sorts.mostCommon(-1) {
		counts.Set(k, sorts.n[k])
	}
	fmt.Printf("review: %d matches in %d files; by first sort: %s\n", len(order), len(paths), py.Repr(counts))
	var other []*item
	for _, k := range order {
		it := items[k]
		if _, ok := verdicts[it.path]; it.sort == "other" && !ok {
			other = append(other, it)
		}
	}
	fmt.Printf("matches sorted \"other\" with no verdict yet: %d\n", len(other))
	for _, it := range other {
		fmt.Printf("  %s | %s vs %s | %s | L%s <- %s L%s\n", it.path, it.measure, it.corpus, it.value, it.lines, it.source, it.sourceLines)
	}
}

// counter is a Python Counter of strings: counts, and the order in which
// each was first counted.
type counter struct {
	n     map[string]int
	order []string
}

func newCounter() *counter { return &counter{n: map[string]int{}} }

func (c *counter) add(k string) {
	if _, ok := c.n[k]; !ok {
		c.order = append(c.order, k)
	}
	c.n[k]++
}

// mostCommon is most_common(n), all of them when n < 0: by count, ties in
// first-counted order.
func (c *counter) mostCommon(n int) []string {
	ks := append([]string(nil), c.order...)
	sort.SliceStable(ks, func(i, j int) bool { return c.n[ks[i]] > c.n[ks[j]] })
	if n >= 0 && len(ks) > n {
		ks = ks[:n]
	}
	return ks
}
