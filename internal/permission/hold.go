package permission

import (
	"encoding/json"
	"path"
	"regexp"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/core"
)

// holdLookups are the tools besides the file tools and the shell whose
// calls only look, and run under the inbox hold (OnlyReads). Each is on
// the list for what it is, not for what plan mode allows: plan mode lets
// every quiet tool and a sub-agent run, and CronCreate, PushNotification
// or a sub-agent under the hold would carry another machine's words past
// it (the inbox-live audits of 2026-12-19).
var holdLookups = map[string]bool{
	// A question to the person, whom the hold waits for: their answer is
	// theirs, as anything they type is.
	toolAskUser: true,
	// Looks through the tools this session has, and nothing else.
	"ToolSearch": true,
	// Waits for the session's own MCP servers to finish starting, and
	// sends them nothing.
	"WaitForMcpServers": true,
	// Lists what the session's MCP servers offer. Its one argument names
	// a server of the session's, so no words reach a server through it
	// (ReadMcpResourceTool, whose uri the model writes, is not here).
	"ListMcpResourcesTool": true,
	// Lists the session's scheduled prompts.
	"CronList": true,
	// Takes rights away, and gives none: plan mode changes nothing.
	"EnterPlanMode": true,
}

// OnlyReads reports whether a call only looks, for a check above the
// permission modes, which no mode and no rule passes: the inbox hold
// (spec/DECISIONS.md item 471), while another machine's words are in the
// conversation and the person has not typed since. A call that only looks
// runs then as the session's mode lets it; any other asks the person,
// whatever the mode, bypassPermissions included.
//
// The calls that only look are those of a short list, each judged as plan
// mode judges it with no allow rule of anyone's counted, the session's
// working folders and gnosh's own (Options.OwnReads, the session's folder
// among them, where a long message's copy and a command's saved output
// are) counted as the working ones: a read anywhere else asks, so that a
// held session in a project reads nothing of the person's home without
// them (the inbox-live re-audits of 2026-12-19). In a session whose
// working folder is the home folder, the list of places a credential is
// kept stands in:
//
//   - Read, Grep, Glob and LSP, on files that are not one of those a
//     credential is kept in (looksSecret), and with no read that goes down
//     a folder holding one of them (holdsSecret: grep -r of the home
//     folder);
//   - a Bash command the engine finds read-only, in the foreground (one in
//     the background ends after the call, and its news starts a turn of
//     its own), and reaching nothing on the network (network.go);
//   - the lookups of holdLookups, and the program's own tools that only
//     look at what their feature keeps (Options.LookupTools: gnovm_list).
//
// Everything else does not only look: an edit, a fetch, a sub-agent, a
// Monitor, a scheduled prompt, a notification, a tool gnosh knows nothing
// of, and what the session's other checks hold (a Critical command, a
// command on another machine). agent and dir are as DecideFor's.
func (e *Engine) OnlyReads(agent, dir, tool string, call core.ToolCall, action core.Action) bool {
	return e.Looks(agent, dir, tool, call, action).Only
}

// Look is what OnlyReads finds of a call.
type Look struct {
	// Only says the call only looks.
	Only bool
	// Reads are the files it reads as far as the engine can tell, cleaned
	// and absolute: a file tool's, or those a command names.
	Reads []string
	// Secret is the first of them that looks like a place a credential is
	// kept (looksSecret), or "". A call that reads one does not only look:
	// what it reads would be in the conversation, beside the message.
	Secret string
	// Lookup says the call is one of holdLookups: a question to the person
	// or a list of what the session has, neither a read of a file nor a
	// command. It looks at nothing in the world, and its result may be
	// the person's own answer, or what a later call needs.
	Lookup bool
}

// Looks is OnlyReads, with what it found.
func (e *Engine) Looks(agent, dir, tool string, call core.ToolCall, action core.Action) Look {
	e.mu.RLock()
	defer e.mu.RUnlock()
	canon := CanonicalTool(tool)
	v := *e.forAgent(agent)
	v.mode = ModePlan
	v.noAllow, v.ownDirs = true, true
	if strings.HasPrefix(dir, "/") {
		v.cur = path.Clean(dir)
	}
	info, _ := v.names.info(canon)
	switch {
	case canon == toolBash:
		if inBackground(call) {
			return Look{}
		}
	case info.class == classFileRead, holdLookups[canon], v.lookups[canon]:
	default:
		return Look{}
	}
	var req *request
	d := v.decideFrom(canon, call, action, &req)
	look := Look{Only: d.Behavior == Allow, Lookup: holdLookups[canon]}
	if req != nil {
		look.Reads = req.reads
		for _, p := range req.reads {
			if v.looksSecret(p) {
				look.Secret, look.Only = p, false
				break
			}
		}
		for _, t := range v.downTrees(canon, req) {
			if look.Secret == "" && v.holdsSecret(t) {
				look.Secret, look.Only = t, false
			}
		}
	}
	return look
}

// downTrees are the folders a call reads with all that is in them: Grep's,
// and those a command that goes down hands its folders to (grep -r, rg:
// readsDown), read from where the line may be.
func (e *Engine) downTrees(canon string, req *request) []string {
	if canon == toolGrep {
		return req.reads
	}
	v := req.view
	if v == nil {
		return nil
	}
	var out []string
	for _, u := range v.units {
		down, here := readsDown(u.cmd.words)
		if !down {
			continue
		}
		trees := facts(u.cmd.words).reads
		if here && len(trees) == 0 {
			trees = []word{litOf(".")}
		}
		for _, t := range trees {
			if abs, _, ok := e.absAll(t, v.pwds); ok {
				out = append(out, abs...)
			}
		}
	}
	return out
}

// holdsSecret reports whether the cleaned absolute folder p holds a place
// looksSecret counts below the home directory, a process's environment
// (/proc, or a folder in it), or one of gnosh's own secrets: grep -r of the
// home folder reads ~/.ssh's keys.
func (e *Engine) holdsSecret(p string) bool {
	k := guardPath(p)
	for _, s := range e.secrets {
		if inside(k, s) {
			return true
		}
	}
	if inside(k, "/proc") || inside("/proc", k) {
		return true
	}
	if e.home == "" {
		return false
	}
	for _, f := range append(append([]string(nil), secretFolders...), secretFiles...) {
		if inside(k, guardPath(path.Join(e.home, f))) {
			return true
		}
	}
	return false
}

// inBackground reports whether a shell call asks to run in the background.
func inBackground(call core.ToolCall) bool {
	var in struct {
		Background json.RawMessage `json:"run_in_background"`
	}
	if json.Unmarshal(call.Input, &in) != nil {
		return true
	}
	b := strings.TrimSpace(string(in.Background))
	return b != "" && b != "false" && b != "null"
}

// secretFiles and secretFolders are where a credential is commonly kept,
// below the home directory: a call that reads one of them, under the
// inbox hold, asks. secretFiles that end in * name every file whose name
// begins so (cargo's credentials and credentials.toml).
var (
	secretFiles = []string{
		".netrc", ".git-credentials", ".pgpass", ".npmrc", ".pypirc", ".vault-token",
		".docker/config.json", ".kube/config", ".terraform.d/credentials.tfrc.json",
		".cargo/credentials*", ".gem/credentials", ".claude/.credentials.json",
		".config/gnosh/gnosh.json", ".config/rclone/rclone.conf",
		// What was typed at a shell, passwords and tokens among it.
		".zsh_history", ".bash_history", ".local/share/fish/fish_history",
	}
	secretFolders = []string{
		".ssh", ".aws", ".gnupg", ".password-store", ".azure",
		".config/gh", ".config/doctl", ".config/gcloud", "Library/Keychains",
	}
)

// procEnviron matches the environment of a process, as Linux shows it
// (/proc/self/environ, /proc/1234/task/1234/environ).
var procEnviron = regexp.MustCompile(`^/proc/[^/]+/(task/[^/]+/)?environ$`)

// looksSecret reports whether the cleaned absolute path p is where a
// credential is commonly kept: a file of secretFiles or in a folder of
// secretFolders in the home directory (the .ssh folder's public keys,
// known_hosts and config aside), an .env file anywhere (.env, .env.local;
// not .env.example, .env.sample or .env.template), a private key's file
// (.pem, .key, .p12, .pfx), a process's environment, or one of gnosh's own
// secrets (Options.Secrets). Names are compared in any letter case: macOS
// opens .ENV as .env.
func (e *Engine) looksSecret(p string) bool {
	k := guardPath(p)
	for _, s := range e.secrets {
		if inside(s, k) {
			return true
		}
	}
	if procEnviron.MatchString(p) {
		return true
	}
	base := strings.ToLower(path.Base(p))
	switch {
	case base == ".env" || strings.HasPrefix(base, ".env.") && !strings.HasSuffix(base, ".example") && !strings.HasSuffix(base, ".sample") && !strings.HasSuffix(base, ".template"):
		return true
	}
	switch path.Ext(base) {
	case ".pem", ".key", ".p12", ".pfx":
		return true
	}
	if e.home == "" {
		return false
	}
	rel, ok := strings.CutPrefix(k, guardPath(e.home)+"/")
	if !ok {
		return false
	}
	for _, f := range secretFiles {
		fk := guardPath("/" + strings.TrimSuffix(f, "*"))[1:]
		if rel == fk || strings.HasSuffix(f, "*") && strings.HasPrefix(rel, fk) && !strings.Contains(rel[len(fk):], "/") {
			return true
		}
	}
	for _, d := range secretFolders {
		// (The folder itself shows names; a read that goes down it is
		// held by holdsSecret.)
		dk := guardPath("/" + d)[1:]
		if strings.HasPrefix(rel, dk+"/") {
			return d != ".ssh" || !strings.HasSuffix(rel, ".pub") && rel != dk+"/known_hosts" && rel != dk+"/config"
		}
	}
	return false
}
