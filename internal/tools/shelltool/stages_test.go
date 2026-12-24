package shelltool

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestLastPipeline(t *testing.T) {
	t.Parallel()
	for command, want := range map[string]string{
		"go test ./... 2>&1 | tail -5":          "go test ./... 2>&1~tail -5",
		"cd x && go build ./... |& head":        "go build ./...~head (cd x && head)",
		"a; b | c;\n":                           "b~c",
		"a\nb | c | d # it's a note; e | f\n\n": "b~c~d # it's a note; e | f",
		"# don't | mind\na | b":                 "a~b",
		"a | # why\n# not\n\n b":                "a~b",
		"a |\n b":                               "a~b",
		"(cd x; a | b) | c":                     "(cd x; a | b)~c",
		`echo "a | b" 'c | d' e\|f | cat`:       `echo "a | b" 'c | d' e\|f~cat`,
		"a >| f | b":                            "a >| f~b",
		"a &> f | b":                            "a &> f~b",
		"a | echo \"$(echo \"; b | c\")\"":      "a~echo \"$(echo \"; b | c\")\"",
		"a | echo \"${x:-\"; b | c\"}\"":        "a~echo \"${x:-\"; b | c\"}\"",
		"echo '\"$(' | b":                       "echo '\"$('~b",
		"a | (b}":                               "",
		"a || b | c":                            "b~c (a || c)",
		"x=$(a | b)":                            "x=$(a | b)",
		"a | b || true":                         "true (b || true)",
		"a | b &":                               "",
		"a | b; echo done":                      "echo done",
		"a":                                     "a",
		"":                                      "",
		"a | ":                                  "",
		"| a":                                   "",
		"a | b &&":                              "",
		"a | b ||\n":                            "",
		"cat <<EOF | b\nx | y\nEOF":             "",
		"a | cat <<< x":                         "",
		`a | b \`:                               "",
		`a | "b`:                                "",
		"a | (b":                                "",
		// An if, a loop and a case stand where they began, and end as the last list in them.
		"for f in *; do a | b; done | c":                              "done[b]~c",
		"for f; do [ -d $f ] && a; done | c":                          "done[do [ -d $f ], a]~c",
		"a && for f; do b; c; done | d":                               "done[c]~d (a && d)",
		"a; if b; then c; fi || d | e":                                "d~e (fi[then c] || e)",
		"a | while b; do c | d; done | e":                             "a~done[d]~e",
		"a; b | while c; do d && e | f; done":                         "b~done[do d, f]",
		"for f; do a; done | while b; do for g; do c; done; done | d": "done[do a]~done[done[do c]]~d",
		"if a; then ! time while b; do c; done; fi; d | e":            "d~e",
		"case x in x) a | b;; esac | c":                               "",
		"for f in 1 2; do a | b":                                      "",
		"if a; then b | c":                                            "",
		"if a; then b; else c | d":                                    "",
		"if a; then b; c | d":                                         "",
		"while a; do b; done; if c; then d | e":                       "",
		"done | a":                                                    "",
	} {
		p := lastPipeline(command)
		got := written(p.stages, "~")
		if len(p.list) > 1 && got != "" {
			got += " (" + written(p.list, " "+p.join+" ") + ")"
		}
		if got != want {
			t.Errorf("lastPipeline(%q) = %q, want %q", command, got, want)
		}
	}
}

// written is stages as text, those of an if, a loop and a case with the list
// they ended with.
func written(stages []stage, between string) string {
	var out []string
	for _, s := range stages {
		text := s.text
		if slices.Contains([]string{"fi", "done", "esac"}, firstWord(text)) {
			text += "[" + written(s.in, ", ") + "]"
		}
		out = append(out, text)
	}
	return strings.Join(out, between)
}

// Which exit code of which stage is a failure.
func TestHiddenFailures(t *testing.T) {
	t.Parallel()
	const one = " ended with exit code 1"
	for _, tt := range []struct {
		command, codes string
		code           int
		want           string
	}{
		{"go vet ./... | head", "1 0", 0, "`go vet ./...`" + one},
		{"a | b | c", "1 2 0", 0, "`a`" + one + ", `b` with 2"},
		{"a | b", "1 0 0", 0, ""},
		{"a | b", "", 0, ""},
		// The last pipeline may not have run: the codes are the one's before.
		{"cat x | head || cat y | head", "1 0", 0, ""},
		{"cat x | head || cat y | head -1", "1 2", 2, "`cat y`" + one},
		{"cat x | grep a && cat y | head", "1 1", 1, ""},
		{"cat x | grep a && cat y | head", "1 0", 0, "`cat y`" + one},
		{"cat x | grep a && for f in *; do go vet $f; done | head", "1 1", 1, ""},
		{"cat x | grep a && for f in *; do go vet $f; done | head", "1 0", 0, "the loop" + one},
		{"cat x | head || if true; then cat y; fi | head", "1 0", 0, ""},
		// A later stage stopped reading.
		{"yes | head -1", "141 0", 0, ""},
		{"(cd x && yes) | head -1", "141 0", 0, ""},
		{"curl -s http://h.example/ | head -c 10", "23 0", 0, ""},
		{"wget -qO- http://h.example/ | head -c 10", "3 0", 0, ""},
		{"wget http://h.example/ 2>&1 | tail -1", "3 0", 0, "`wget http://h.example/ 2>&1` ended with exit code 3"},
		{"find . | xargs ls | head -1", "0 125 0", 0, ""},
		{"curl -s http://h.example/ | head -c 10", "6 0", 0, "`curl -s http://h.example/` ended with exit code 6"},
		// Nothing was found.
		{"grep a $(ls) | head", "1 0", 0, ""},
		{"grep a f | head", "2 0", 0, "`grep a f` ended with exit code 2"},
		{"sudo timeout 5 grep a f | head", "1 0", 0, ""},
		{"time LC_ALL=C git -C x diff | head", "1 0", 0, ""},
		{"git push | head", "1 0", 0, "`git push`" + one},
		{"command -v a | head", "1 0", 0, ""},
		{"X=$(a) | head", "1 0", 0, "`X=$(a)`" + one},
		{"pgrep a | head", "1 0", 0, ""},
		{"find . | xargs -0 -n 1 grep a | head", "0 123 0", 0, ""},
		{"find . | xargs git grep a | head", "0 123 0", 0, ""},
		{"find . | xargs go vet | head", "0 123 0", 0, "`xargs go vet` ended with exit code 123"},
		// A loop and a group are what is in them.
		{"for f in *; do grep a $f; done 2>&1 | head", "1 0", 0, ""},
		{"for f in *; do [ -d $f ] && echo $f; done | head", "1 0", 0, ""},
		{"for f in *; do go vet $f; done 2>&1 | head", "1 0", 0, "the loop" + one},
		{"while read f; do grep a $f; done < <(ls) | head", "1 0", 0, ""},
		{"if [ -f a ]; then go vet; fi | head", "1 0", 0, "the if" + one},
		{"(cd x && grep a .) | head", "1 0", 0, ""},
		{"(cd x && go test ./...) 2>&1 | tail", "1 0", 0, "`(cd x && go test ./...) 2>&1`" + one},
		{"{ a; for f in *; do grep a $f; done; } | head", "1 0", 0, ""},
		{"for f in *; do grep a $f; done | for f in *; do go vet $f; done | cat", "1 1 0", 0, "the loop" + one},
		{"go test ./... | while read l; do echo $l; done | head", "1 0 0", 0, "`go test ./...`" + one},
		{"{ grep a f; go vet; } | head", "1 0", 0, "`{ grep a f; go vet; }`" + one},
	} {
		if got := hiddenFailures(tt.command, tt.codes, tt.code); got != tt.want {
			t.Errorf("hiddenFailures(%q, %q, %d) = %q, want %q", tt.command, tt.codes, tt.code, got, tt.want)
		}
	}
}

// The line put after a command changes nothing else about it: what it
// prints, how it ends, and where.
func TestTheLineAfterACommandChangesNothing(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"bash", "zsh"} {
		shell, err := exec.LookPath(name)
		if err != nil {
			t.Logf("no %s here", name)
			continue
		}
		for _, command := range []string{
			"echo hi | cat",
			"echo hi | (cat; exit 5)",
			"cd sub && echo hi | grep x",
			". ./err.sh; echo hi | grep x",
			"trap 'echo D' DEBUG; true | true",
			"trap 'echo E $?' EXIT; true | false",
			"set -e; echo hi | (cat; exit 6)",
			"set -x; echo hi | cat",
			"set -u -o pipefail; false | cat",
			"exit() { echo mine; }; echo hi | grep x",
			"echo hi | cat &&",
			"echo hi | cat ||",
			"echo hi | cat |",
			"if true; then false | cat",
			"if true; then echo hi; false | cat",
			"for i in 1 2; do echo $i | cat",
			"case x in x) echo hi | cat",
			"echo hi | cat; }",
			"echo hi | sh -c 'kill -9 $$'",
			"exec 2>&-; echo hi | cat",
			"echo $? | cat; false; echo $? | cat",
		} {
			run := func(after string) string {
				dir := t.TempDir()
				if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "err.sh"), []byte("trap 'echo \"ERR $?\"' ERR\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				at := filepath.Join(dir, "at")
				cmd := exec.Command(shell, "-c", wrapper, name, at, command, "", after)
				cmd.Dir = dir
				out, _ := cmd.CombinedOutput()
				ended, _ := os.ReadFile(at)
				where, _, _ := strings.Cut(string(ended), "\x00")
				told := regexp.MustCompile(`\d{3,}|(Done|Broken pipe) +`).ReplaceAllString(string(out), "N ") // (as bash tells of one killed)
				return strings.ReplaceAll(told+"\nended "+cmd.ProcessState.String()+" in "+where, dir, "DIR")
			}
			with, without := run(afterCommand(shell, command)), run("")
			if strings.Contains(command, "set -x") { // (which tells of the stages in either order)
				with, without = sorted(with), sorted(without)
			}
			if with != without {
				t.Errorf("%s: %s\nwith the line:    %q\nwithout the line: %q", name, command, with, without)
			}
		}
	}
}

func sorted(text string) string {
	return strings.Join(slices.Sorted(strings.Lines(text)), "")
}

// What fails in the pipe a command ends with is named, whatever the shell's
// state, and nothing else about the command changes.
func TestAPipeHidesNoFailure(t *testing.T) {
	t.Parallel()
	const hides = "the pipe hides a failure: "
	tests := []struct {
		command string
		code    int
		output  string
		note    string // "" for none
	}{
		{"(echo FAIL; exit 1) | tail -1", 0, "FAIL", hides + "`(echo FAIL; exit 1)` ended with exit code 1; exit code 0 is only that of its last stage"},
		{"cd / && sh -c 'exit 2' | (exit 3) | cat", 0, "", hides + "`sh -c 'exit 2'` ended with exit code 2, `(exit 3)` with 3; exit code 0"},
		{"false | grep x", 1, "", "before that, in its pipe, `false` ended with exit code 1"},
		{"false | (exit 7)", 7, "", "before that, in its pipe, `false` ended with exit code 1"},
		{"set -eu; false | true", 0, "", hides + "`false` ended"},
		{"set -o pipefail; false | true", 1, "", "`false` ended"},
		{"IFS=,; false | false | true", 0, "", hides + "`false` ended with exit code 1, `false` with 1"},
		{"printf() { echo no; }; false | true", 0, "", hides + "`false` ended"},
		{"for i in 1; do false; done | cat", 0, "", hides + "the loop ended with exit code 1"},
		{"false | while read x; do echo $x; done | cat", 0, "", hides + "`false` ended with exit code 1"},
		{"(echo a; exit 3) | while read x; do echo $x | cat; done", 0, "a", hides + "`(echo a; exit 3)` ended with exit code 3"},
		{"false | true # a note", 0, "", hides + "`false` ended"},

		{"yes | head -1", 0, "y", ""},
		{"cat none 2>/dev/null | head -5 || echo b | head -5", 0, "", ""},
		{"echo a | grep b && for i in 1; do false; done | cat", 1, "", ""},
		{"for f in a b; do echo $f | grep a; done | cat", 0, "a", ""},
		{"(cd / && ls none-such) 2>&1 | grep -c none", 0, "1", hides + "`(cd / && ls none-such) 2>&1` ended with exit code"},
		{"echo a | cat", 0, "a", ""},
		{"echo a | grep b | cat", 0, "", ""},
		{"command -v no-such-program-here | cat", 0, "", ""},
		{"false | true; echo done", 0, "done", ""},
		{"false | true || true", 0, "", ""},
		{"true || false | true", 0, "", ""},
		{"trap 'echo mine' EXIT; false | true", 0, "mine", ""},
		{"set -x; true | true", 0, "*", ""},
	}
	for _, shell := range []string{"bash", "zsh"} {
		path, err := exec.LookPath(shell)
		if err != nil {
			t.Logf("no %s here", shell)
			continue
		}
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			m := newManager(t, Options{Shell: path})
			for _, tt := range tests {
				res := bash(t, m, newEnv(t), tt.command)
				_, body, notes := parts(res)
				if got := exitCode(t, res); got != tt.code {
					t.Errorf("%s: exit code %d, want %d", tt.command, got, tt.code)
				}
				if body != tt.output && tt.output != "*" {
					t.Errorf("%s: output %q, want %q", tt.command, body, tt.output)
				}
				if strings.Contains(body, "__gnosh") {
					t.Errorf("%s: the wrapper shows in the output: %q", tt.command, body)
				}
				told := slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "pipe") })
				if told != (tt.note != "") || tt.note != "" && !hasNote(res, tt.note) {
					t.Errorf("%s: notes %q, want one with %q", tt.command, notes, tt.note)
				}
			}
		})
	}
	// A shell that does not tell them, and a command too long to be an
	// argument.
	m := newManager(t, Options{Shell: "/bin/sh"})
	if res := bash(t, m, newEnv(t), "false | true"); len(res.Content) == 0 || res.IsError {
		t.Errorf("in sh: %+v", res)
	}
	long := newManager(t, Options{})
	res := bash(t, long, newEnv(t), ": "+strings.Repeat("x", longCommand)+"\nfalse | true")
	if !hasNote(res, hides+"`false` ended with exit code 1") {
		_, _, notes := parts(res)
		t.Errorf("a long command: notes %q", notes)
	}
}
