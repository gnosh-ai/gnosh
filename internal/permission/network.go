package permission

import (
	"errors"
	"strings"

	"github.com/gnosh-ai/gnosh/internal/netpath"
)

// This file is the paths below which looking at a name reaches the network
// (netpath): bash's /dev/tcp and /dev/udp, where a redirection opens a
// connection, and the automount roots such as /net, where looking at
// /net/<name> looks <name> up. Such a path is never a read, in any mode,
// the inbox hold's view included (OnlyReads, where every folder counts as
// a working one): a command or a file tool that names one asks as reaching
// the network does, and runs unasked only where that does
// (bypassPermissions, the hold aside). Nothing the engine does to decide
// looks at one either: Options.Resolve and Options.Glob are never handed
// one, which is an error as for a path that cannot be followed, so that
// deciding about "cat /net/<words>.example.com/x" sends nothing anywhere
// (the inbox-live audits of 2026-12-19).

// errOnNetwork is what the engine's Resolve and Glob answer for a path or
// pattern that would look below a network root.
var errOnNetwork = errors.New("it would look below a folder where looking at a name reaches the network")

// offNetwork is Options.Resolve, never asked about a path below a network
// root.
func offNetwork(resolve func(string) (string, error)) func(string) (string, error) {
	if resolve == nil {
		return nil
	}
	return func(p string) (string, error) {
		if netpath.Under(cleanPath(p)) != "" || netpath.Reaches(p) {
			return "", errOnNetwork
		}
		return resolve(p)
	}
}

// offNetworkGlob is Options.Glob, never asked about a pattern that could
// look below a network root ("/n*/host" looks for /net/host).
func offNetworkGlob(glob func(string) ([]string, error)) func(string) ([]string, error) {
	if glob == nil {
		return nil
	}
	return func(pattern string) ([]string, error) {
		if netpath.Under(cleanPath(pattern)) != "" || netpath.Reaches(pattern) {
			return nil, errOnNetwork
		}
		return glob(pattern)
	}
}

// netShell is the question about a command that names a path below a
// network root, to read, to write or to hand over, ahead of the sandbox
// and the allow rules: Bash(cat:*) allows cat, and not a connection made
// through it, and an automounter looks a name up outside any sandbox.
func (e *Engine) netShell(req *request) (Decision, bool) {
	for _, list := range [][]string{req.reads, req.writes, req.names} {
		for _, p := range list {
			if why := netWhy(p, true); why != "" {
				return Decision{Behavior: Ask, Stage: StageMode, Reason: "This command reaches the network: " + why + "."}, true
			}
		}
	}
	return Decision{}, false
}

// netWhy says why the absolute path p, or the pattern p, is no read: it
// lies below a folder where looking at a name reaches the network, or a
// pattern that could look there. It is "" for anything else.
func netWhy(p string, pattern bool) string {
	if root := netpath.Under(cleanPath(p)); root != "" {
		if strings.HasPrefix(root, "/dev/") {
			return p + " is no file: for it bash opens a network connection (" + root + "), to the host the path names"
		}
		return p + " lies below " + root + ", where looking at a name looks it up on the network"
	}
	if pattern && netpath.Reaches(p) {
		return "the pattern " + p + " may look below a folder where looking at a name reaches the network (" + strings.Join(netpath.Roots(), ", ") + ")"
	}
	return ""
}
