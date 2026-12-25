package permission

import (
	"os"
	"os/exec"
	"path"
	"strings"
)

// inboxChanges are the words after gnosh inbox that change whose words
// this machine's sessions are told as another machine's, which machines
// may message it, or what its sessions are told at all; allow changes it
// only with --write (spec/DECISIONS.md items 456, 457, 460 and 461).
var inboxChanges = map[string]string{
	"take":  "This leaves a message in this machine's inbox as another machine's (gnosh inbox take): its sessions would be told words of this one as that machine's.",
	"pair":  "This lets another machine's inbox key in on this machine, and this one's there, for good (gnosh inbox pair).",
	"drop":  "This takes messages out of this machine's inbox (gnosh inbox drop): its sessions would not be told them.",
	"clear": "This takes messages out of this machine's inbox (gnosh inbox clear): its sessions would not be told them.",
	"read":  "This marks the messages of this machine's inbox as told (gnosh inbox read): a session that starts would not be told them.",
	"trust": "This marks another machine as trusted (gnosh inbox trust): its messages, those told already included, would hold no session here, and could act in the session's own permission mode.",
	// (untrust only takes trust away, and still is the person's to do: a
	// model that could would be one more way to change what holds it.)
	"untrust": "This takes another machine's trust away (gnosh inbox untrust): the person's list of the machines whose messages may act here.",
}

// inboxChange says why the command c changes what this machine's
// sessions are told as other machines' words, or which machines may
// message it, or returns "": gnosh inbox take, pair, drop, clear and read,
// and allow with --write. Such a call harms no file, and still no rule
// approves it, and it asks in every mode, skipping permissions included,
// as a dangerous removal does: a model that could make it on its own
// could have its own words told to its sessions as another machine's, let
// a machine in nobody chose, or keep a message from the person. gnosh is
// the program named gnosh, the very file this gnosh runs from under any
// name (a link to it), and a program only known when the line runs
// ("$(command -v gnosh)"). A word after inbox that is only known when the
// line runs is read as any of them. gnosh inbox with its other words
// (send, the listing, senders, key, allow without --write) is judged as
// any command is. (gnosh itself refuses those commands to its own shell
// tool, whatever the engine decides: feature.go of the inbox.)
func (e *Engine) inboxChange(c *simpleCmd) string {
	ws := c.words
	if len(ws) < 3 {
		return ""
	}
	at := -1
	for i, w := range ws[1:] {
		if w.static() && w.joined() == "inbox" {
			at = i + 1
			break
		}
	}
	if at < 0 || at+1 >= len(ws) || !e.isGnosh(ws[0]) {
		return ""
	}
	sub := ws[at+1]
	if !sub.static() {
		return "This runs gnosh inbox with a word known only when it runs, which may let another machine in, leave a message as one, or take messages out (gnosh inbox take, allow --write, pair, drop, clear, read)."
	}
	if why, ok := inboxChanges[sub.joined()]; ok {
		return why
	}
	if sub.joined() == "allow" {
		for _, w := range ws[at+2:] {
			if !w.static() || w.joined() == "--write" || strings.HasPrefix(w.joined(), "--write=") {
				return "This lets another machine's inbox key in on this machine for good (gnosh inbox allow --write)."
			}
		}
	}
	return ""
}

// isGnosh says whether the program word w may run gnosh: its name is
// gnosh, it is only known when the line runs, or it is the file this
// gnosh runs from (Options.Self) under another name.
func (e *Engine) isGnosh(w word) bool {
	if !w.static() {
		return true
	}
	name := w.joined()
	if baseName(name) == "gnosh" {
		return true
	}
	if e.self == "" {
		return false
	}
	p := name
	switch {
	case strings.HasPrefix(p, "~/"):
		p = path.Join(e.home, p[2:])
	case !strings.Contains(p, "/"):
		found, err := exec.LookPath(p)
		if err != nil {
			return false
		}
		p = found
	case !strings.HasPrefix(p, "/"):
		p = path.Join(e.cur, p)
	}
	if netWhy(p, false) != "" {
		// Not looked at (network.go): what runs from there is not known.
		return true
	}
	a, err := os.Stat(p)
	if err != nil {
		return false
	}
	b, err := os.Stat(e.self)
	return err == nil && os.SameFile(a, b)
}

// inboxChangeIn says whether the words of a piece of a line gnosh could not
// read whole may change the inbox: inbox, then one of the words that do,
// after any program, since what runs is not known.
func inboxChangeIn(fields []string) bool {
	for i := 1; i+1 < len(fields); i++ {
		if fields[i] != "inbox" {
			continue
		}
		if _, ok := inboxChanges[fields[i+1]]; ok || fields[i+1] == "allow" {
			return true
		}
	}
	return false
}

// marks are what gnosh's shell tool sets on every command it runs
// (shelltool's fixedEnv). gnosh's own inbox commands that change what is
// told, or who may tell it, look for them and refuse a model.
var marks = map[string]bool{"GNOSH": true, "AGENT": true, "AI_AGENT": true}

// markGone says how the command c takes away, or changes, one of the marks
// for what it runs, or returns "": unset, export -n, env -u, an assignment
// of one. env -i (and env -) takes them all away, and counts where the
// line names gnosh's inbox (inboxLine): it has uses of its own.
func markGone(c *simpleCmd, inboxLine bool) string {
	for _, a := range c.assigns {
		if marks[a.name] {
			return "it sets " + a.name
		}
	}
	if len(c.words) == 0 || !c.words[0].static() {
		return ""
	}
	prog, args := baseName(c.words[0].joined()), c.words[1:]
	named := func(w word) string {
		n, _, _ := strings.Cut(w.lit(), "=")
		return n
	}
	switch prog {
	case "unset", "export", "declare", "typeset", "local", "readonly":
		for _, a := range args {
			n := named(a)
			if marks[n] || prog == "unset" && strings.ContainsAny(n, "$`") {
				return prog + " " + n
			}
		}
	case "env":
	words:
		for i := 0; i < len(args); i++ {
			l := args[i].lit()
			next := func() string {
				if i+1 >= len(args) {
					return ""
				}
				i++
				if !args[i].static() {
					return "$"
				}
				return args[i].joined()
			}
			switch {
			case l == "--":
			case l == "-" || l == "--ignore-environment":
				if inboxLine {
					return "env " + l + " takes every variable away"
				}
			case l == "-u" || l == "--unset":
				if n := next(); marks[n] || n == "$" {
					return "env " + l + " " + n
				}
			case strings.HasPrefix(l, "--unset="):
				if marks[strings.TrimPrefix(l, "--unset=")] {
					return "env " + l
				}
			case l == "-C" || l == "--chdir" || l == "-S" || l == "--split-string":
				next()
			case strings.HasPrefix(l, "--"):
			case strings.HasPrefix(l, "-"):
				// One-letter flags written together: -i, -iu NAME, -uNAME.
				before, after, hasU := strings.Cut(l[1:], "u")
				if strings.Contains(before, "i") && inboxLine {
					return "env " + l + " takes every variable away"
				}
				if hasU && after == "" {
					after = next()
				}
				if hasU && (marks[after] || after == "$") {
					return "env -u " + after
				}
			case strings.Contains(l, "="):
				if n := named(args[i]); marks[n] {
					return "env sets " + n
				}
			default:
				break words
			}
		}
	}
	return ""
}

// namedSecret returns the path of one of gnosh's own secret files
// (Options.Secrets) that a command names, whatever it does with it, or
// "": "ssh -i <key>" uses the key, and so does any command handed its
// name.
func (e *Engine) namedSecret(req *request) string {
	for _, p := range req.names {
		k := guardPath(p)
		for _, s := range e.secrets {
			if inside(s, k) {
				return p
			}
		}
	}
	return ""
}

// nameWords are the words of a command that may name a file it uses: each
// word, what follows the = of one with an = in it (IdentityFile=<key>,
// --key=<key>), and what follows a one-letter flag written onto it
// (-i<key>).
func nameWords(ws []word) []word {
	var out []word
	for _, w := range ws {
		if !w.static() || w.glob {
			continue
		}
		out = append(out, w)
		l := w.joined()
		if _, after, ok := strings.Cut(l, "="); ok && after != "" {
			part := litOf(after)
			part.tilde = strings.HasPrefix(after, "~")
			out = append(out, part)
		}
		if len(l) > 2 && l[0] == '-' && l[1] != '-' {
			part := litOf(l[2:])
			part.tilde = strings.HasPrefix(l[2:], "~")
			out = append(out, part)
		}
	}
	return out
}

// sshDoor says why a change to the cleaned absolute path p would change
// who may log in to this account over ssh, or returns "": the files of the
// keys sshd lets in (authorized_keys, authorized_keys2), and the .ssh
// folder they are in. Such a change asks in every mode, as a dangerous
// removal does: the inbox's key, or any, would log in by it.
func sshDoor(p string) string {
	segs := splitPath(guardPath(p))
	n := len(segs)
	switch {
	case n >= 1 && segs[n-1] == ".ssh":
		return "it is a .ssh folder, which holds the keys that may log in to this account"
	case n >= 2 && segs[n-2] == ".ssh" && (segs[n-1] == "authorized_keys" || segs[n-1] == "authorized_keys2"):
		return "it says which keys may log in to this account over ssh"
	}
	return ""
}
