package shelltool

import (
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
)

// A pipeline ends with the exit code of its last stage alone: "go test
// ./... | tail" ends with 0 whatever the tests did, and a model that reads
// that 0 goes on as if they had passed. So the shell is asked how each stage
// of the pipeline a command ends with did, and what failed is named where
// the exit code does not tell of it (decision 496). That is done on this
// machine, in bash and in zsh, for a command that lastPipeline can read to
// its end; every other command ends as it always did.

// afterCommand is the line put after such a command, in the same eval: it
// keeps the stages' exit codes, which the shell forgets as the eval ends,
// for the wrapper's trap to write down, and ends as the command did, with no
// word to a trap for errors, which has had it. (Ending by the shell's own exit
// made zsh 5.9 crash, nearly always, with a job still in the background.) It
// is "" for a shell that does not tell them, and for any other command.
func afterCommand(shell, command string) string {
	codes := ""
	switch base := path.Base(shell); {
	case strings.HasPrefix(base, "bash"):
		codes = "${PIPESTATUS[*]}"
	case strings.HasPrefix(base, "zsh"):
		codes = "${pipestatus[*]}"
	}
	// (A trap of the command's own would run once more for this line.)
	if codes == "" || strings.Contains(command, "trap") || len(lastPipeline(command).stages) < 2 {
		return ""
	}
	return "\n{ __gnosh_rc=$? __gnosh_ps=\"" + codes + "\"; [ \"$__gnosh_rc\" = 0 ] || { trap - ERR; (builtin exit \"$__gnosh_rc\"); }; } 2>/dev/null"
}

// pipeline is the pipeline a command ends with.
type pipeline struct {
	stages []stage
	join   string  // what joins it to the one before: && or ||, or neither
	list   []stage // the last of each of those so joined, its own too
}

// stage is a stage of a pipeline.
type stage struct {
	text string  // as it is written; of an if, a loop or a case, its last word
	in   []stage // the last list in such a one, which it ended with
}

// lastPipeline returns the pipeline a command ends with, which may be of one
// stage. It has none when it was put in the background, and when the command
// cannot be read well enough to put a line after it, or goes on: a
// here-document, a quote or a parenthesis left open, a backslash, && or || at
// its end, a "then" with no "fi".
func lastPipeline(command string) pipeline {
	var p pipeline
	var stages []stage
	start, join := 0, ""
	var open []byte      // the quotes, parentheses and braces it is in
	seen := false        // the stage in hand holds more than blanks and comments
	var outer []pipeline // what each if, loop and case it is in stands in
	lost := false        // one ends that did not begin
	// take adds the stage in hand, which ends at i, to the pipeline in hand.
	take := func(i int) {
		s := stage{text: strings.TrimSpace(command[start:i])}
		if stages == nil && join != "&&" && join != "||" { // a list begins
			s.in, p.list = p.list, nil
		}
		for rest := s.text; rest != ""; {
			word := firstWord(rest)
			switch word {
			case "if", "for", "while", "until", "case", "select":
				outer = append(outer, pipeline{stages, join, p.list})
			case "fi", "done", "esac":
				if n := len(outer) - 1; n < 0 {
					lost = true
				} else {
					stages, join, p.list, outer = outer[n].stages, outer[n].join, outer[n].list, outer[:n]
				}
			case "then", "elif", "else", "do", "!", "time":
				rest = strings.TrimSpace(rest[len(word):])
				continue
			}
			break
		}
		stages = append(stages, s)
	}
	// end ends the pipeline in hand at i; the next begins at next.
	end := func(i, next int, sep string) {
		if seen || stages != nil {
			take(i)
			p.join, p.stages, p.list = join, stages, append(p.list, stages[len(stages)-1])
			if sep == "&" {
				p.stages = nil
			}
		}
		join, stages, start, seen = sep, nil, next, false
	}
	at := func(i int) byte {
		if i < 0 || i >= len(command) {
			return 0
		}
		return command[i]
	}
	for i := 0; i < len(command); i++ {
		c, in := command[i], byte(0)
		if len(open) > 0 {
			in = open[len(open)-1]
		}
		if c != ' ' && c != '\t' && c != '\n' && c != '#' {
			seen = true
		}
		switch {
		case c == '\\' && in != '\'':
			if i++; i == len(command) {
				return pipeline{}
			}
		case c == in: // a quote's end
			open = open[:len(open)-1]
		case in == '"' && c == '$' && (at(i+1) == '(' || at(i+1) == '{'):
			i++
			open = append(open, command[i])
		case in == '"' || in == '\'' || in == '`':
		case strings.IndexByte("'\"`({", c) >= 0:
			open = append(open, c)
		case c == ')' && in == '(', c == '}' && in == '{':
			open = open[:len(open)-1]
		case c == ')', c == '}':
			return pipeline{}
		case c == '#' && strings.IndexByte("\x00 \t\n;&|()", at(i-1)) >= 0:
			for i+1 < len(command) && command[i+1] != '\n' {
				i++
			}
		case c == '<' && at(i+1) == '<':
			return pipeline{}
		case in != 0:
		case c == '\n' && !seen:
			start = i + 1 // a pipe goes on over the lines after it
		case c == ';' || c == '\n':
			end(i, i+1, "")
		case c == '&' && at(i+1) == '&', c == '|' && at(i+1) == '|':
			end(i, i+2, command[i:i+2])
			i++
		case c == '&' && at(i-1) != '>' && at(i-1) != '<' && at(i+1) != '>':
			end(i, i+1, "&")
		case c == '|' && at(i-1) != '>':
			take(i)
			if at(i+1) == '&' {
				i++
			}
			start, seen = i+1, false
		}
	}
	if len(open) > 0 || !seen && stages == nil && len(join) == 2 {
		return pipeline{}
	}
	end(len(command), len(command), "")
	if lost || len(outer) > 0 || slices.ContainsFunc(p.stages, func(s stage) bool { return s.text == "" }) {
		return pipeline{}
	}
	return p
}

func firstWord(s string) string {
	if i := strings.IndexAny(s, " \t\n<>"); i >= 0 {
		return s[:i]
	}
	return s
}

// hiddenFailures names the stages before the last of the pipeline command
// ends with that failed, by the exit codes the shell gave for its stages, and
// code, the command's own: "`go test ./...` ended with exit code 1". It is ""
// when none did, and when the codes may be another pipeline's: this one did
// not run if the one before settled the && or the || between them.
func hiddenFailures(command, codes string, code int) string {
	given := strings.FieldsFunc(codes, func(r rune) bool { return r < '0' || r > '9' })
	p := lastPipeline(command)
	if len(p.stages) == 0 || len(given) != len(p.stages) || p.join == "||" && code == 0 || p.join == "&&" && code != 0 {
		return ""
	}
	var failed []string
	for i, s := range p.stages[:len(p.stages)-1] {
		code, err := strconv.Atoi(given[i])
		if err != nil || code == 0 || answers(s, code) {
			continue
		}
		name := "`" + oneLine(s.text, 80) + "`"
		switch firstWord(s.text) {
		case "done":
			name = "the loop"
		case "fi":
			name = "the if"
		case "esac":
			name = "the case"
		}
		if len(failed) == 0 {
			failed = append(failed, fmt.Sprintf("%s ended with exit code %d", name, code))
		} else {
			failed = append(failed, fmt.Sprintf("%s with %d", name, code))
		}
	}
	return strings.Join(failed, ", ")
}

// answers reports whether a stage's exit code is an answer and no failure:
// the 1 of what looks something up and does not find it, which xargs makes
// 123; and what says that a later stage stopped reading, as every "yes |
// head -1" does: SIGPIPE's 141, which xargs makes 125, curl's own 23, and
// the 3 of a wget that prints what it fetches. A group, an if and a loop end
// as a command of the last list in them does.
func answers(s stage, code int) bool {
	so := func(s stage) bool { return answers(s, code) }
	switch word := firstWord(s.text); {
	case code == 141:
		return true
	case word == "done", word == "fi", word == "esac":
		return slices.ContainsFunc(s.in, so)
	case word == "{" || strings.HasPrefix(word, "("):
		return slices.ContainsFunc(lastPipeline(s.text[1:max(1, strings.LastIndexAny(s.text, ")}"))]).list, so)
	}
	words := commandWords(s.text)
	if len(words) == 0 {
		return code == 1 && strings.Contains(s.text, "command -") // (command -v)
	}
	switch path.Base(words[0]) {
	case "curl":
		return code == 23
	case "wget":
		line := strings.Join(words, " ") + " "
		return code == 3 && (strings.Contains(line, "O- ") || strings.Contains(line, "O - ") || strings.Contains(line, "=- "))
	case "xargs":
		for i := range words {
			if code == 123 && saysNo(words[i:]) {
				return true
			}
		}
		return code == 125
	}
	return code == 1 && saysNo(words)
}

// saysNo reports whether 1 is no failure of a program: of harmlessExit's, and
// of these, which end with it when they find nothing.
func saysNo(words []string) bool {
	switch path.Base(words[0]) {
	case "which", "type", "hash", "cmp", "pgrep", "pidof", "lsof", "zgrep", "locate", "expr", "[[":
		return true
	}
	return meansNo(words) != ""
}
