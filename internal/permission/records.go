package permission

import (
	"path"
	"slices"
	"strings"
)

// The records of what was done on a machine, what was typed at its shells
// and what its system logged, are how a person finds out later what
// happened, a break-in or a mistake of the model's own among it. A command
// that erases one harms no project, so nothing else here would hold it; it
// is put to the person in every mode, skipping permissions included, as a
// dangerous removal is, and no rule approves it (decision 496). A project's
// own logs and histories are files like any.

// recordFolders are where a system keeps its logs, on Linux and on macOS;
// ~ is the home directory.
var recordFolders = []string{
	"/var/log", "/private/var/log", "/run/log", "/var/audit", "/private/var/audit",
	"/var/db/diagnostics", "/private/var/db/diagnostics", "/Library/Logs", "~/Library/Logs",
}

// histories are the files, and zsh's and bash's folders of sessions, in
// which what was typed at a prompt is kept, by their usual names.
var histories = []string{
	".bash_history", ".zsh_history", ".sh_history", ".ash_history", ".history", ".histfile", ".zhistory",
	".zsh_sessions", ".bash_sessions", "fish_history", ".lesshst", ".viminfo",
}

// isRecord reports whether the cleaned absolute path p is a system's log or
// a history of what was typed, or a folder of them.
func (e *Engine) isRecord(p string) bool { return e.isLog(p) || e.isHistory(p) }

func (e *Engine) isLog(p string) bool {
	return slices.ContainsFunc(recordFolders, func(f string) bool {
		if strings.HasPrefix(f, "~") {
			if e.home == "" {
				return false
			}
			f = e.home + f[1:]
		}
		return inside(strings.ToLower(f), strings.ToLower(p))
	})
}

// isHistory goes by the name, and by the place: a home directory, where any
// .x_history counts, or a hidden folder in one (~/.local/state/zsh/history).
// Elsewhere a file of such a name is a project's. A pattern counts when it
// may match one.
func (e *Engine) isHistory(p string) bool {
	low, rest := strings.ToLower(p), ""
	for _, home := range []string{strings.ToLower(e.home), "/root", "/var/root", "/home/", "/users/"} {
		if below, ok := strings.CutPrefix(low, strings.TrimSuffix(home, "/")+"/"); ok && home != "" && rest == "" {
			if rest = below; strings.HasSuffix(home, "/") {
				_, rest, _ = strings.Cut(below, "/") // (anybody's)
			}
		}
	}
	if rest == "" || rest[0] != '.' && strings.Contains(rest, "/") {
		return false
	}
	parts := strings.Split(rest, "/")
	for i, name := range parts {
		switch {
		case slices.Contains(histories, name), i == 0 && name[0] == '.' && strings.HasSuffix(name, "_history"):
			return true
		case name == "history" && i > 0 && (parts[i-1] == "bash" || parts[i-1] == "zsh"):
			return true
		case hasPathMagic(name) && name[0] == '.' && slices.ContainsFunc(histories, func(h string) bool {
			ok, err := path.Match(name, h)
			return ok || err != nil
		}):
			return true
		}
	}
	fish, in := strings.CutPrefix(rest, ".local/share/fish") // (its made-up completions are there too)
	return in && (fish == "" || path.Dir(fish) == "/" && hasPathMagic(fish)) || inside(".local/share/atuin", rest)
}

// mayName returns the absolute paths a word may name, as far as the line
// tells: with the values it gives its variables, and with $HOME and
// $HISTFILE, which are what they always are. Where the folder is not known,
// a history's own name is taken for one of the person's.
func (e *Engine) mayName(v *bashView, w word, dirs []string) (out []string) {
	ws := []word{w}
	if alts, ok := braceAlts(w); ok {
		ws = alts
	}
	for _, w := range ws {
		vals, _, ok := e.filledAll(v, w)
		for _, val := range vals {
			abs, _, _ := e.absAll(litOf(val.text), dirs)
			out = append(out, abs...)
		}
		if ok {
			continue
		}
		abs, _, ok := e.absAll(w, dirs)
		if out = append(out, abs...); ok {
			continue
		}
		home := e.home
		if home == "" {
			home = "/root"
		}
		p := strings.NewReplacer(`"`, "", `'`, "", "${HOME}", home, "$HOME", home,
			"${HISTFILE}", home+"/.history", "$HISTFILE", home+"/.history").Replace(w.raw)
		if name := path.Base(p); slices.Contains(histories, strings.ToLower(name)) {
			p = home + "/" + name
		}
		if strings.HasPrefix(p, "/") {
			out = append(out, path.Clean(p))
		}
	}
	return out
}

// erasesRecord says which record the command of u erases, or returns "". dirs
// are the directories it may be running in. It knows rm and its like, what
// overwrites a file with nothing, and a history with anything, find that
// deletes, an edit in place, and the commands that empty a log of their own
// (journalctl --vacuum-time, history -c, dmesg -C, macOS's log erase). Moving
// one aside erases nothing.
func (e *Engine) erasesRecord(v *bashView, u *unit, dirs []string) string {
	// named returns the first of ws that names a history, or, with logs, a
	// log.
	named := func(logs bool, ws ...word) string {
		for _, w := range ws {
			if strings.HasPrefix(w.lit(), "-") {
				continue
			}
			for _, p := range e.mayName(v, w, dirs) {
				if e.isHistory(p) || logs && e.isLog(p) {
					return w.raw
				}
			}
		}
		return ""
	}
	program := func(c *simpleCmd) (string, []word) {
		if len(c.words) == 0 {
			return "", nil
		}
		full, ok := e.progName(c.words[0])
		if !ok {
			return "?", nil
		}
		return progKey(baseName(full)), c.words[1:]
	}
	name, args := program(u.cmd)
	has := func(flags ...string) bool {
		return slices.ContainsFunc(args, func(w word) bool {
			return slices.ContainsFunc(flags, func(f string) bool {
				start, open := strings.CutSuffix(f, "*")
				return w.lit() == f || open && strings.HasPrefix(w.lit(), start)
			})
		})
	}
	// before is what a pipe hands it.
	before, given := "?", []word(nil)
	if own := v.sc.cmds; u.origin > 0 && u.origin < len(own) && own[u.origin].sep == sepPipe {
		before, given = program(own[u.origin-1])
	}
	nothing := name != "" && printsNothing(name, args) || name == "" && !u.cmd.compound
	for _, r := range u.cmd.redirs {
		switch r.op {
		case ">", ">|", "&>", ">&":
			if what := named(nothing, r.target); what != "" {
				return what
			}
		}
	}
	switch name {
	case "rm", "unlink", "shred", "truncate", "srm":
		if slices.ContainsFunc(args, xargsWord) {
			if before == "find" {
				return e.finds(v, given, dirs)
			}
			return named(true, given...)
		}
		return named(true, args...)
	case "dd":
		for _, a := range args {
			if w, ok := afterPrefix(a, "of="); ok {
				return named(true, w)
			}
		}
	case "tee", "sponge":
		if !has("-a", "--append") {
			empty := printsNothing(before, given) || slices.ContainsFunc(u.cmd.redirs, func(r redir) bool { return r.op == "<" && r.target.lit() == "/dev/null" })
			return named(empty, args...)
		}
	case "cp", "mv", "ln", "install":
		if n := len(args); n > 1 {
			return named(args[n-2].lit() == "/dev/null", args[n-1])
		}
	case "sort":
		if i := slices.IndexFunc(args, func(w word) bool { return w.lit() == "-o" }); i >= 0 && i+1 < len(args) {
			return named(false, args[i+1])
		}
	case "sed", "gsed", "perl", "ruby":
		// Of a word of letters, the first that takes a value ends them.
		ends := "iefl"
		if name == "perl" || name == "ruby" {
			ends = "ieEFmMICxdD"
		}
		if has("--in-place*") || slices.ContainsFunc(args, func(w word) bool {
			l := w.lit()
			k := strings.IndexAny(l, ends)
			return len(l) > 1 && l[0] == '-' && l[1] != '-' && k > 0 && l[k] == 'i'
		}) {
			return named(true, args...)
		}
	case "awk", "gawk":
		if has("inplace", "-iinplace", "--include=inplace") {
			return named(true, args...)
		}
	case "ed", "ex", "vi", "vim", "nvim":
		if !has("-R") { // (which only reads)
			return named(true, args...)
		}
	case "find":
		if at := slices.IndexFunc(args, func(w word) bool { return slices.Contains([]string{"-exec", "-execdir", "-ok", "-okdir"}, w.lit()) }); has("-delete") ||
			at >= 0 && slices.ContainsFunc(args[at:], func(w word) bool {
				l := w.lit()
				return strings.Contains(l, ">") || slices.ContainsFunc([]string{"rm", "shred", "truncate", "unlink"}, func(p string) bool { return baseName(l) == p || strings.HasPrefix(l, p+" ") })
			}) {
			return e.finds(v, args, dirs)
		}
	case "journalctl":
		if has("--vacuum-*") {
			return "the system's journal"
		}
	case "history":
		if has("-c*", "-d*") {
			return "the shell's history"
		}
	case "dmesg":
		if has("-C", "-c", "--clear", "--read-clear") {
			return "the kernel's log"
		}
	case "log":
		if len(args) > 0 && args[0].lit() == "erase" {
			return "the system's log"
		}
	}
	return ""
}

// finds says from where a find with these words comes upon a record: a start
// that is one, or that holds one of a name it looks for.
func (e *Engine) finds(v *bashView, args []word, dirs []string) string {
	var starts []word
	var names []string
	any, named := false, false // it takes any name; it goes by one, or by a path
	for i, w := range args {
		l := w.lit()
		if named = named || strings.HasPrefix(l, "-") && len(l) > 2 || l == "(" || l == "!"; !named && !strings.HasPrefix(l, "-") {
			starts = append(starts, w)
		}
		switch {
		case l == "!" || l == "-not":
			any = true
		case i+1 == len(args):
		case l == "-name" || l == "-iname":
			names = append(names, strings.ToLower(args[i+1].lit()))
		case strings.HasSuffix(l, "path") || strings.HasSuffix(l, "regex") || l == "-wholename":
			names = append(names, "/")
		}
	}
	if starts == nil {
		starts = []word{litOf(".")}
	}
	known := []string{"/var/log/syslog", "/var/log/x.log", "/var/log/x.log.1.gz", "/private/var/log/x.log", "/root/.bash_history", "/home/x/.bash_history"}
	if e.home != "" {
		known = append(known, strings.ToLower(e.home)+"/.bash_history", strings.ToLower(e.home)+"/.zsh_history")
	}
	for _, w := range starts {
		for _, start := range e.mayName(v, w, dirs) {
			if e.isRecord(start) || slices.ContainsFunc(known, func(p string) bool {
				return inside(strings.ToLower(start), p) && (any || names == nil || slices.ContainsFunc(names, func(n string) bool {
					ok, _ := path.Match(n, path.Base(p))
					return ok
				}))
			}) {
				return w.raw
			}
		}
	}
	return ""
}

// printsNothing reports whether the program name with args prints nothing,
// so that what its output is written to is emptied: : and true, cat
// /dev/null, echo and printf of nothing.
func printsNothing(name string, args []word) bool {
	switch name {
	case ":", "true":
		return true
	case "cat":
		return len(args) == 1 && args[0].lit() == "/dev/null"
	case "echo", "printf":
		return !slices.ContainsFunc(args, func(a word) bool { return !a.static() || a.lit() != "" && a.lit() != "-n" })
	}
	return false
}
