package permission

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// A command that changes a folder with all that is in it (rm -r, chmod
// -R, chown -R, mv, a copy into it with cp -r or rsync -r) changes files
// the line never names. A Read or Edit rule that names a file inside such
// a folder ("rm -rf x" under Edit(./x/secret.txt)) is held to the command
// when the file is there: the rule's own path is taken for a file the
// command changes. A copy changes it when the copy brings a file of that
// name along. A rule that names files inside the folder by a pattern
// (Edit(./x/keys/*.pem)) makes the command one that cannot be checked
// against the rules, when the pattern's own folder is there. A rule that
// matches at any depth (a bare name: Edit(.env)) is looked for in the
// folder and as deep as shallowDepth folders below it (x/.env,
// x/app/.env, x/app/cfg/.env): a search of all that is in it would mean
// listing every file there.

// treeCopy is where the contents of a folder a command copies or moves
// may land: from is the folder, and each of into one place they may land
// in (the folder's name in the place, or the place itself).
type treeCopy struct {
	from word
	into []word
}

// treeOps reads the folders a command changes with all that is in them
// (trees), and where it copies or moves a folder's contents (copies).
func treeOps(words []word) (trees []word, copies []treeCopy) {
	if len(words) == 0 || !words[0].static() {
		return nil, nil
	}
	name := progKey(baseName(words[0].joined()))
	args := words[1:]
	var flags []string
	var ops []word
	rest := false
	for _, a := range args {
		l := a.lit()
		switch {
		case rest || !a.static() || !strings.HasPrefix(l, "-") || l == "-" || a.tilde:
			ops = append(ops, a)
		case l == "--":
			rest = true
		default:
			flags = append(flags, l)
		}
	}
	has := func(letters string, long ...string) bool {
		for _, f := range flags {
			if !strings.HasPrefix(f, "--") {
				if strings.ContainsAny(f[1:], letters) {
					return true
				}
				continue
			}
			for _, l := range long {
				if longFlag(f, l, len(l)-2) {
					return true
				}
			}
		}
		return false
	}
	lands := func(sources []word, places []word) {
		for _, src := range sources {
			tc := treeCopy{from: src}
			for _, place := range places {
				tc.into = append(tc.into, place)
				if into, ok := placedIn(place, src, name == "rsync"); ok && place.static() {
					tc.into = append(tc.into, into)
				}
			}
			copies = append(copies, tc)
		}
	}
	switch name {
	case "rm":
		if has("rR", "--recursive") {
			trees = ops
		}
	case "chmod", "chown", "chgrp":
		switch {
		case !has("R", "--recursive"):
		case has("", "--reference"):
			trees = ops
		case len(ops) > 1:
			trees = ops[1:] // (the first is the mode or the owner)
		}
	case "mv":
		sources, places, _ := copiedInto(name, args)
		trees = sources
		lands(sources, places)
	case "cp":
		if has("rRa", "--recursive", "--archive") {
			sources, places, _ := copiedInto(name, args)
			lands(sources, places)
		}
	case "rsync":
		if has("ra", "--recursive", "--archive") {
			sources, places, _ := copiedInto(name, args)
			lands(sources, places)
		}
	}
	return trees, copies
}

// readsDown says whether a command reads what is in the folders it is
// handed, and in the folders below them: a search that goes down (grep -r,
// rg, ag, ack, git grep), a find that hands what it finds to a command, a
// copy of a folder (cp -r, rsync -r, scp -r), an archive made of one (tar,
// zip -r, 7z a), a comparison of two (diff -r). here says that with no
// folder named it reads the one it is in. The folders are those the
// command reads (facts), so a pattern or an archive's own name is none.
func readsDown(words []word) (down, here bool) {
	if len(words) == 0 || !words[0].static() {
		return false, false
	}
	name := progKey(baseName(words[0].joined()))
	args := words[1:]
	var flags, ops []string
	for _, a := range args {
		if l := a.lit(); strings.HasPrefix(l, "-") && len(l) > 1 {
			flags = append(flags, l)
		} else {
			ops = append(ops, l)
		}
	}
	has := func(letters string, long ...string) bool {
		for _, f := range flags {
			if !strings.HasPrefix(f, "--") {
				if strings.ContainsAny(f[1:], letters) {
					return true
				}
				continue
			}
			for _, l := range long {
				if f == l || strings.HasPrefix(f, l+"=") {
					return true
				}
			}
		}
		return false
	}
	switch name {
	case "grep", "egrep", "fgrep", "zgrep":
		r := has("rR", "--recursive", "--dereference-recursive", "--directories=recurse")
		for i, a := range args {
			if a.lit() == "-drecurse" || a.lit() == "-d" && i+1 < len(args) && args[i+1].lit() == "recurse" {
				r = true
			}
		}
		return r, r
	case "rg", "ag", "ack", "ack-grep", "pt", "sift", "ugrep":
		return true, true
	case "git":
		return len(ops) > 0 && ops[0] == "grep", false
	case "find":
		for _, a := range args {
			switch a.lit() {
			case "-exec", "-execdir", "-ok", "-okdir":
				return true, true
			}
		}
	case "cp", "scp":
		return has("rRa", "--recursive", "--archive"), false
	case "rsync":
		return has("ra", "--recursive", "--archive"), false
	case "tar", "bsdtar", "gtar":
		c := has("cru", "--create", "--append", "--update")
		if len(args) > 0 && !strings.HasPrefix(args[0].lit(), "-") && strings.ContainsAny(args[0].lit(), "cru") {
			c = true // (the old way: tar czf x.tgz dir)
		}
		return c, false
	case "zip":
		return has("r", "--recurse-paths"), false
	case "7z", "7za", "7zr":
		return len(ops) > 0 && ops[0] == "a", false
	case "diff", "colordiff":
		return has("r", "--recursive"), false
	}
	return false, false
}

// listing is a command that lists the names of all that is in the folders
// it is handed, all the way down (find, ls -R, tree, du -a, fd), as far as
// it is told to go.
type listing struct {
	// trees are the folders, as written: each word it is handed that is no
	// flag (for find, each before its expression), or the folder it is in
	// when it names none.
	trees []word
	// most is how deep it lists names below a folder, -1 for all the way;
	// hidden says it goes into folders whose names begin with a dot (find
	// and du do; ls -R, tree and fd only with -a, -A, -H and the like).
	most   int
	hidden bool
	// prunes are find's -name and -path patterns that -prune follows: what
	// they match is not gone into.
	prunes []prune
}

// prune is one of find's patterns that -prune follows: of a name, or of a
// whole path (whose * matches a slash too), in any letter case for
// -iname and -ipath.
type prune struct {
	pat        string
	whole, any bool
}

// listsDown reads a command that lists all that is in the folders it is
// handed (listing), or reports that it is none.
func listsDown(words []word) (l listing, down bool) {
	if len(words) == 0 || !words[0].static() {
		return l, false
	}
	name := progKey(baseName(words[0].joined()))
	args := words[1:]
	has := func(letters string, longs ...string) bool {
		for _, a := range args {
			s := a.lit()
			switch {
			case s == "--":
				return false
			case strings.HasPrefix(s, "--"):
				for _, long := range longs {
					if s == long || strings.HasPrefix(s, long+"=") {
						return true
					}
				}
			case len(s) > 1 && s[0] == '-' && strings.ContainsAny(s[1:], letters):
				return true
			}
		}
		return false
	}
	// value is the number a flag gives, as "-L 2", "-d2", "--max-depth=2"
	// or "--max-depth 2" writes it, or -1.
	value := func(short string, longs ...string) int {
		for i, a := range args {
			s, next := a.lit(), ""
			if i+1 < len(args) {
				next = args[i+1].lit()
			}
			v := ""
			switch {
			case short != "" && s == short:
				v = next
			case short != "" && strings.HasPrefix(s, short) && len(s) > len(short) && !strings.HasPrefix(s, "--"):
				v = s[len(short):]
			default:
				for _, long := range longs {
					if s == long {
						v = next
					} else if after, ok := strings.CutPrefix(s, long+"="); ok {
						v = after
					}
				}
			}
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				return n
			}
		}
		return -1
	}
	l.most = -1
	find := false
	switch name {
	case "find", "bfs":
		down, find, l.hidden = true, true, true
		l.most = value("", "-maxdepth")
		for i, a := range args {
			if a.lit() != "-prune" || i < 2 {
				continue
			}
			switch p := args[i-1].lit(); args[i-2].lit() {
			case "-name":
				l.prunes = append(l.prunes, prune{pat: p})
			case "-iname":
				l.prunes = append(l.prunes, prune{pat: p, any: true})
			case "-path", "-wholename":
				l.prunes = append(l.prunes, prune{pat: p, whole: true})
			case "-ipath", "-iwholename":
				l.prunes = append(l.prunes, prune{pat: p, whole: true, any: true})
			}
		}
	case "fd", "fdfind":
		down = true
		l.hidden = has("Hu", "--hidden", "--unrestricted")
		l.most = value("-d", "--max-depth", "--maxdepth")
	case "tree":
		down = true
		l.hidden = has("a", "--all")
		l.most = value("-L")
	case "ls", "gls":
		down = has("R", "--recursive")
		l.hidden = has("aA", "--all", "--almost-all")
	case "du", "gdu":
		down, l.hidden = has("a", "--all"), true
		l.most = value("-d", "--max-depth")
	}
	if !down {
		return l, false
	}
	for i := 0; i < len(args); i++ {
		s := args[i].lit()
		switch {
		case find && (s == "-H" || s == "-L" || s == "-P"):
			continue
		case find && (strings.HasPrefix(s, "-") && s != "-" || s == "!" || s == "("):
			return withHere(l), true
		case s == "-L" && name == "tree", (s == "-d" || s == "--max-depth" || s == "--maxdepth") && name != "find":
			i++ // (its number)
			continue
		case strings.HasPrefix(s, "-") && s != "-":
			continue
		}
		l.trees = append(l.trees, args[i])
	}
	return withHere(l), true
}

// withHere is l with the folder the command is in for its tree, when it
// names none.
func withHere(l listing) listing {
	if len(l.trees) == 0 {
		l.trees = []word{litOf(".")}
	}
	return l
}

// secretBelow returns the first of the listing's folders, read from where
// the command may be, from which it would list names inside one of gnosh's
// own secret folders (Options.Secrets) that is there, as written or where
// its links lead, or "". A listing that stops short of the secret folder
// (find -maxdepth, -prune, tree -L, du -d) or does not go into the hidden
// folder on the way (ls -R without -a, tree, fd) lists nothing of it.
// (A secret that is not there lists nothing: find of the home folder runs
// where the inbox was never made, as grep -r does.)
func (e *Engine) secretBelow(l listing, dirs []string) string {
	var there []string
	for i, s := range e.secretPaths {
		if ms, err := e.expandGlob(s); err != nil || len(ms) > 0 || e.glob == nil {
			there = append(there, e.secrets[i])
		}
	}
	if len(there) == 0 {
		return ""
	}
	for _, t := range l.trees {
		abs, pattern, ok := e.absAll(t, dirs)
		if !ok {
			continue
		}
		if pattern {
			var all []string
			for _, a := range abs {
				ms, _ := e.expandGlob(a)
				all = append(all, ms...)
			}
			abs = all
		}
		for _, a := range abs {
			places := []string{a}
			if e.resolve != nil {
				if r, err := e.resolve(a); err == nil && strings.HasPrefix(r, "/") {
					places = append(places, cleanPath(r))
				}
			}
			for _, p := range places {
				for _, s := range there {
					if l.reaches(t.value(e.home), guardPath(p), s) {
						return a
					}
				}
			}
		}
	}
	return ""
}

// reaches reports whether the listing, from the folder k (a key, as
// guardPath makes it; written as from), would list a name inside the
// secret folder s (a key): s lies below k, and nothing stops it short.
func (l listing) reaches(from, k, s string) bool {
	if !inside(k, s) {
		return false
	}
	rel := splitPath(strings.TrimPrefix(s, k))
	if l.most >= 0 && l.most < len(rel)+1 {
		return false // (the names inside lie one deeper than the folder)
	}
	at := strings.TrimSuffix(from, "/")
	for _, seg := range rel {
		if !l.hidden && strings.HasPrefix(seg, ".") {
			return false
		}
		at += "/" + seg
		for _, p := range l.prunes {
			if p.matches(seg, at) {
				return false
			}
		}
	}
	return true
}

// matches reports whether the prune's pattern matches a name on the way
// (seg) or the path find shows it by (at).
func (p prune) matches(seg, at string) bool {
	pat, of := p.pat, seg
	if p.whole {
		of = at
	}
	if p.any || p.whole {
		// (The keys the path is compared by have no letter case.)
		pat, of = strings.ToLower(pat), strings.ToLower(of)
	}
	if !p.whole {
		ok, err := path.Match(pat, of)
		return ok || err != nil
	}
	re, err := regexp.Compile("^" + globRegexp(pat) + "$")
	return err != nil || re.MatchString(of)
}

// globRegexp is a shell pattern as a regular expression whose * and ?
// match a slash too, as find's -path reads one.
func globRegexp(pat string) string {
	var b strings.Builder
	for i := 0; i < len(pat); i++ {
		switch c := pat[i]; c {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		case '[':
			end := strings.IndexByte(pat[i+1:], ']')
			if end < 0 {
				b.WriteString(`\[`)
				continue
			}
			set := pat[i+1 : i+1+end]
			if strings.HasPrefix(set, "!") {
				set = "^" + set[1:]
			}
			b.WriteString("[" + set + "]")
			i += end + 1
		case '\\':
			if i+1 < len(pat) {
				i++
				b.WriteString(regexp.QuoteMeta(pat[i : i+1]))
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return b.String()
}

// shallowDepth is how many folders below a folder a command changes with
// all that is in it a name that matches at any depth is looked for.
const shallowDepth = 2

// anyDepth splits a pattern that matches its tail at any depth below its
// start (Edit(.env) is <working directory>/**/.env): the start, and the
// tail, which is written out. ok is false for any other pattern.
func (p pathPattern) anyDepth() (start, tail string, ok bool) {
	n := 0
	for n < len(p.segs) && p.segs[n] != "**" && !hasPathMagic(p.segs[n]) {
		n++
	}
	if n+1 >= len(p.segs) || p.segs[n] != "**" {
		return "", "", false
	}
	for _, s := range p.segs[n+1:] {
		if s == "**" || hasPathMagic(s) {
			return "", "", false
		}
	}
	return "/" + strings.Join(p.segs[:n], "/"), strings.Join(p.segs[n+1:], "/"), true
}

// tailWritten is anyDepth's tail as the rule wrote it, letter case and
// all, or "" when it cannot be told (a name written with escapes).
func (p pathPattern) tailWritten() string {
	for i, s := range p.segs {
		if s == "**" {
			if len(p.orig) != len(p.segs) {
				return ""
			}
			t := strings.Join(p.orig[i+1:], "/")
			if strings.Contains(t, `\`) {
				return ""
			}
			return t
		}
	}
	return ""
}

// literal is the pattern's path as far as it is written out: its
// segments before the first that is a pattern. whole says that is all
// of it.
func (p pathPattern) literal() (string, bool) {
	n := 0
	for n < len(p.segs) && p.segs[n] != "**" && !hasPathMagic(p.segs[n]) {
		n++
	}
	return "/" + strings.Join(p.segs[:n], "/"), n == len(p.segs)
}

// treeGuards holds the Read and Edit rules that name files inside the
// folders a command changes with all that is in them to it (see the top
// of this file): a file the command changes is added to writes, and a
// rule's pattern that cannot be told is said in req.pathOpaque. With
// reading, the folders are those a command reads with all that is in
// them, and what it reads is added to writes, which is then the reads.
func (e *Engine) treeGuards(trees []word, copies []treeCopy, dirs []string, req *request, writes *[]string, reading bool) {
	var guards []*crule
	for _, list := range []List{ListDeny, ListAsk} {
		for _, c := range e.rules(list) {
			if c.kind == kindPath && !c.negate {
				guards = append(guards, c)
			}
		}
	}
	if len(guards) == 0 {
		return
	}
	// (With no way to look, a file may be there, for a change. A read
	// meets a rule only where the file is: grep -r of a folder is an
	// ordinary line.)
	there := func(p string) bool {
		ms, err := e.expandGlob(p)
		if reading {
			return err == nil && len(ms) > 0
		}
		return err != nil || len(ms) > 0
	}
	// hit holds the rules to the folder root, where the command changes
	// all that is in it; from is the folder a copy brings it from.
	hit := func(root, from string) {
		// The rules' paths are keys (guardKey: no letter case, among
		// others), and so is the folder as it is compared with them; a
		// file is looked for by the rule's path as it was written.
		key := guardPath(root)
		keyN := len(splitPath(key))
		for _, c := range guards {
			if start, tail, ok := c.path.anyDepth(); ok && inside(start, key) {
				// Looked for in what the command changes: the folder, or
				// for a copy the folder it brings, as it lands there.
				in := root
				if from != "" {
					in = from
				}
				if written := c.path.tailWritten(); written != "" {
					tail = written
				}
				for d := 0; d <= shallowDepth; d++ {
					ms, _ := e.expandGlob(in + strings.Repeat("/*", d) + "/" + tail)
					for _, m := range ms {
						*writes = append(*writes, root+m[len(in):])
					}
				}
				continue
			}
			lit, whole := c.path.literal()
			if lit == key || !inside(key, lit) || hasPathMagic(lit) {
				continue // (one that names the folder itself is held to it already)
			}
			n := len(splitPath(lit))
			if keyN >= n || n > len(c.path.orig) {
				continue
			}
			below := strings.Join(c.path.orig[keyN:n], "/")
			if strings.Contains(below, `\`) {
				below = lit[len(key)+1:] // (a name written with escapes: its key)
			}
			at, brought := root+"/"+below, root+"/"+below
			if from != "" {
				brought = from + "/" + below
			}
			if !there(brought) {
				continue
			}
			if whole {
				*writes = append(*writes, at)
			} else if req.pathOpaque == "" {
				verb := "changes"
				if reading {
					verb = "reads"
				}
				req.pathOpaque = "it " + verb + " all that is in " + root + ", and the rule " + c.Rule.String() + " names files there by a pattern"
			}
		}
	}
	roots := func(w word) []string {
		abs, pattern, ok := e.absAll(w, dirs)
		if !ok || pattern {
			return nil // (a name only known when the line runs, or a pattern, is a doubt already)
		}
		if !reading || e.resolve == nil {
			return abs
		}
		// A folder read whole is read where it really leads: a link to the
		// folder above a guarded file (g -> ~/.local/share/gnosh) reads
		// that file. A folder whose links cannot be followed is not known.
		out := abs
		for _, a := range abs {
			real, err := e.resolve(a)
			switch {
			case err != nil:
				if req.pathOpaque == "" {
					req.pathOpaque = "it reads all that is in " + a + ", which leads through links that could not be followed"
				}
			case real != a:
				out = append(out, real)
			}
		}
		return out
	}
	for _, t := range trees {
		for _, root := range roots(t) {
			hit(cleanPath(root), "")
		}
	}
	for _, tc := range copies {
		for _, from := range roots(tc.from) {
			for _, into := range tc.into {
				for _, root := range roots(into) {
					hit(cleanPath(root), cleanPath(from))
				}
			}
		}
	}
}
