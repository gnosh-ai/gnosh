package permission

import (
	"encoding/json"
	"strings"
)

// The outgoing check: a call that sends something out under gnosh's own
// name, to be seen or answered beyond this machine. It asks in every
// mode, bypassPermissions included, and no rule or hook approves one;
// where nobody can answer, the call is refused. Like the dangerous-
// removal check, it is a seat belt, not a wall: it catches the usual
// ways of speaking.

// sendTools are the tools whose call is itself a sending: their input
// names what goes out.
var sendTools = map[string]func(input map[string]json.RawMessage, str func(string) string) string{
	"SendMessage": func(input map[string]json.RawMessage, str func(string) string) string {
		if to := str("to"); to != "" {
			return "This sends a message to " + to + "."
		}
		return "This sends a message."
	},
	"PushNotification": func(input map[string]json.RawMessage, str func(string) string) string {
		return "This sends a notification out from gnosh."
	},
}

// outgoingDanger says why a call sends something out under gnosh's own
// name, or "".
func (e *Engine) outgoingDanger(req *request) string {
	if req.info.class == classFetch {
		// A fetch takes a page in; it is not a sending. What it hands a
		// server with the URL (a query string, a form) is the asking of
		// the page, which the fetch rules already judge.
		return ""
	}
	if req.info.class == classQuiet {
		// A quiet tool's whole point is that it never asks (names.go):
		// PushNotification tells the person the session is working for
		// them, and SendMessage speaks through a channel they set up. If
		// the outgoing gate asked for these, an unattended session could
		// neither report nor reach its person, and the plain interface's
		// own "sends no notifications" answer would never be heard (the
		// plain-mode test hung 60 s on the ask, found 2026-12-06).
		return ""
	}
	if why, ok := sendTools[req.canon]; ok {
		if f := why(req.input, func(key string) string {
			var s string
			if raw, ok := req.input[key]; ok {
				_ = json.Unmarshal(raw, &s)
			}
			return s
		}); f != "" {
			return f
		}
		return "This sends something out in gnosh's name."
	}
	if req.view == nil {
		return ""
	}
	for _, u := range req.view.units {
		if why := e.commandOutgoing(u.cmd); why != "" {
			return why
		}
	}
	return ""
}

// senders are the programs whose ordinary use sends a message out: ssh
// into another machine runs there as this user; mail and its like post;
// curl and its like put a request to a server, where a POST or a body
// makes it more than a read. A pipe into a program on another machine
// (ssh host cmd) is the ssh's.
func (e *Engine) commandOutgoing(c *simpleCmd) string {
	if len(c.words) == 0 {
		return ""
	}
	full, ok := e.progName(c.words[0])
	if !ok {
		// A program whose name is only known when the line runs may be
		// any of these.
		name := progKey(baseName(c.words[0].joined()))
		switch name {
		case "ssh", "mail", "mailx", "sendmail", "mutt", "curl", "wget", "nc", "netcat", "rsync", "scp", "post":
			return outgoingWhy(name, "")
		}
		return ""
	}
	name := progKey(baseName(full))
	switch name {
	case "ssh":
		// ssh with a command or a pipe runs on another machine; ssh with
		// none only opens a shell, which asks on its own elsewhere.
		for _, w := range c.words[1:] {
			l := w.lit()
			switch {
			case strings.HasPrefix(l, "-"):
			case w.tilde || !w.static():
				return outgoingWhy("ssh", "")
			default:
				return outgoingWhy("ssh", l)
			}
		}
		return ""
	case "mail", "mailx", "sendmail", "mutt", "post":
		return outgoingWhy(name, "")
	case "curl", "wget", "nc", "netcat":
		// A fetch that only reads is not a sending; curl's -d, -F, -T,
		// -X POST (and its like) and a data or an upload are.
		if name == "curl" && !curlSends(c.words[1:]) {
			return ""
		}
		return outgoingWhy(name, "")
	case "rsync", "scp":
		// A copy from this machine to a place on another is a sending;
		// a pull (one argument, or the remote first) is not.
		var args []string
		for _, w := range c.words[1:] {
			l := w.lit()
			if strings.HasPrefix(l, "-") {
				continue
			}
			if i := strings.IndexByte(l, ':'); i > 0 && !strings.Contains(l[:i], "/") {
				return outgoingWhy(name, l[:i])
			}
			args = append(args, l)
		}
		return ""
	case "git", "gh":
		// git push and gh's writes publish; git fetch and pull only take
		// in. A git whose subcommand is not known ahead of time is left
		// alone, as the removal check leaves what it cannot name.
		sub := ""
		for _, w := range c.words[1:] {
			l := w.lit()
			if strings.HasPrefix(l, "-") {
				continue
			}
			sub = l
			break
		}
		switch {
		case name == "gh" && (sub == "repo" || sub == "pr" || sub == "issue" || sub == "release" || sub == "gist" || sub == "label"):
			return outgoingWhy("gh", "")
		case name == "git" && (sub == "push" || sub == "remote" || sub == "notes"):
			return outgoingWhy("git", sub)
		}
		return ""
	}
	return ""
}

// curlSends reports whether curl's arguments make its request more than
// a read: a body, a form, an upload, a method written out other than
// GET or HEAD, or a header that carries something (a cookie aside).
func curlSends(args []word) bool {
	valued := map[string]bool{"-d": true, "--data": true, "--data-raw": true, "--data-binary": true, "--data-urlencode": true,
		"-F": true, "--form": true, "-T": true, "--upload-file": true, "-X": true, "--request": true, "--json": true,
		"-u": true, "--user": true, "-H": true, "--header": true, "--cookie": true, "-m": true, "--max-time": true}
	for i := 0; i < len(args); i++ {
		l := args[i].lit()
		if !args[i].static() {
			return true
		}
		if strings.HasPrefix(l, "--") {
			name, val, hasVal := strings.Cut(l[2:], "=")
			switch name {
			case "get", "head", "compressed", "silent", "fail", "location", "show-error", "insecure":
			case "request":
				if hasVal && (val == "GET" || val == "HEAD") {
					continue
				}
				return true
			default:
				return true
			}
			continue
		}
		if strings.HasPrefix(l, "-") && len(l) > 1 {
			if strings.ContainsAny(l[1:], "dFTX") {
				return true
			}
			if valued[l] {
				i++
			}
			continue
		}
	}
	return false
}

// allowCovers reports whether an allow rule in force covers the call: a
// rule naming the tool or a path is match's to judge; a rule naming a
// command is judged against the line itself, as the shell decision
// judges it. Such a rule is the person's confirmation of the sending.
func (e *Engine) allowCovers(req *request) bool {
	if e.match(ListAllow, req) != nil {
		return true
	}
	if req.view != nil {
		for _, c := range e.rules(ListAllow) {
			if c.kind == kindCommand && e.commandHit(c, req.view) {
				return true
			}
		}
	}
	return false
}

// outgoingSuggestions are the rules a yes-and-keep answer could add for
// a sending command, narrowest first: the command as written, and, where
// the program picks its work by a subcommand and both are written out,
// that subcommand. Only a line read whole and written plainly has them;
// anything else is a one-time yes.
func (e *Engine) outgoingSuggestions(req *request) []Suggestion {
	v := req.view
	if v == nil || !v.sc.ok || len(v.units) != 1 {
		return nil
	}
	u := v.units[0]
	if len(u.cmd.words) == 0 {
		return nil
	}
	for _, w := range u.cmd.words {
		if !w.static() {
			return nil
		}
	}
	text := strings.TrimSpace(v.text)
	if text == "" {
		return nil
	}
	out := []Suggestion{{Rules: []string{"Bash(" + text + ")"}, Scope: GrantLocal}}
	full, ok := e.progName(u.cmd.words[0])
	if !ok {
		return out
	}
	name := progKey(baseName(full))
	if !needsSubcommand[name] {
		return out
	}
	sub := ""
	for _, w := range u.cmd.words[1:] {
		if l := w.lit(); !strings.HasPrefix(l, "-") {
			sub = l
			break
		}
	}
	if sub != "" && !strings.ContainsAny(sub, "{}$*?[]~") {
		out = append(out, Suggestion{Rules: []string{"Bash(" + name + " " + sub + " *)"}, Scope: GrantLocal})
	}
	return out
}

// outgoingWhy is the reason text, by the program and, where it has one,
// its subcommand or the place it sends to.
func outgoingWhy(name, what string) string {
	switch name {
	case "ssh":
		if what != "" {
			return "This command would run on " + what + ", as this machine's gnosh acting there."
		}
		return "This command may run on another machine, as this machine's gnosh acting there."
	case "mail", "mailx", "sendmail", "mutt", "post":
		return "This command sends mail out from gnosh."
	case "curl", "wget", "nc", "netcat":
		return "This command sends a request out to a server in gnosh's name."
	case "rsync", "scp":
		if what != "" {
			return "This command sends files out to " + what + "."
		}
		return "This command sends files out to another machine."
	case "git":
		if what != "" {
			return "This git " + what + " publishes from gnosh to a remote."
		}
		return "This git command may publish from gnosh to a remote."
	case "gh":
		return "This gh command publishes from gnosh to a remote."
	}
	return "This command sends something out in gnosh's name."
}
