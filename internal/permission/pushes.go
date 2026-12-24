package permission

import (
	"path"
	"strings"
)

// MakesPublic reports whether a shell command run in dir on this machine puts
// a repository that is on its host before everyone: gh's repo edit
// --visibility public, and its api's.
func (e *Engine) MakesPublic(dir, command string) bool {
	if !strings.Contains(command, "gh ") {
		return false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	at := *e
	at.cur = path.Clean(dir)
	v := at.viewBash(command)
	if !v.sc.ok {
		// Too long, or not read to its end (a file written out in it, as a
		// rule): its lines of gh by themselves.
		var keep strings.Builder
		for line := range strings.Lines(command) {
			if strings.HasPrefix(strings.TrimSpace(line), "gh ") {
				keep.WriteString(line)
			}
		}
		v = at.viewBash(keep.String())
	}
	for _, u := range v.units {
		ws := u.cmd.words
		if len(ws) == 0 || at.runsElsewhere(v, u) {
			continue
		}
		if full, ok := at.progName(ws[0]); !ok || progKey(baseName(full)) != "gh" {
			continue
		}
		// (A word may have blanks in it: a description.)
		line := "\x00"
		for _, w := range ws[1:] {
			line += strings.ReplaceAll(strings.Trim(w.raw, `"'`), "=", "\x00") + "\x00"
		}
		has := func(words string) bool { return strings.Contains(line, strings.ReplaceAll(words, " ", "\x00")) }
		if strings.HasPrefix(line, "\x00repo\x00edit\x00") && has("--visibility public ") ||
			strings.HasPrefix(line, "\x00api\x00") && has("repos/") && (has("visibility public ") || has("private false ")) {
			return true
		}
	}
	return false
}

// runsElsewhere reports whether the command of u was found inside an ssh of
// the line, which runs it on another machine.
func (e *Engine) runsElsewhere(v *bashView, u *unit) bool {
	if !u.derived || u.origin < 0 || u.origin >= len(v.sc.cmds) {
		return false
	}
	for _, w := range v.sc.cmds[u.origin].words {
		if name, ok := e.progName(w); ok && progKey(baseName(name)) == "ssh" {
			return true
		}
	}
	return false
}

// ForPerson is d with a question in its place that only a person answers: no
// rule and no hook approves it. A refusal stands, and dontAsk mode refuses.
func (d Decision) ForPerson(why string) Decision {
	if d.Behavior == Deny {
		return d
	}
	q := Decision{Behavior: Ask, Stage: StageSafety, Critical: true, Mode: d.Mode, Reason: why + " No rule approves it; a person decides."}
	if d.Mode == ModeDontAsk {
		q.Behavior, q.Reason = Deny, why+" No rule approves it; dontAsk mode refuses what would otherwise ask."
	}
	return q
}
