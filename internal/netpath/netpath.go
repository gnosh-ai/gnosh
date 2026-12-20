// Package netpath knows the paths that reach off the machine the moment
// anything so much as looks at them, so that no check takes looking at
// one for reading (spec/DECISIONS.md item 465):
//
//   - /dev/tcp and /dev/udp: for a redirection to a path under them bash
//     opens a connection, to the host and port the rest of the path names,
//     and looks the host's name up first ("cat </dev/tcp/example.com/80").
//     No file system holds them.
//   - /net, where an automounter keeps the -hosts map (autofs on Linux
//     where it is set up, and on macOS where auto_master turns it on):
//     looking at /net/<name> looks <name> up on the network and mounts
//     what that host serves, so that "ls /net/<words>.example.com" sends
//     the words to whoever answers for example.com.
//   - on macOS also /home (auto_home, which the directory service answers:
//     a server's, where the Mac is bound to one) and /Network/Servers
//     (-fstab), each as written and where the data volume holds it
//     (/System/Volumes/Data/home).
//
// A root itself only lists what is mounted there now, and does not count.
// Automount roots that a machine's own maps add somewhere else are not
// known here.
package netpath

import (
	"path"
	"runtime"
	"strings"
)

// roots are the folders below which a name reaches the network, for this
// system.
var roots = rootsFor(runtime.GOOS)

// fold says that names are compared in any letter case: macOS's file
// systems take /NET for /net.
var fold = runtime.GOOS == "darwin"

// rootsFor returns the roots of the system goos.
func rootsFor(goos string) []string {
	r := []string{"/dev/tcp", "/dev/udp", "/net"}
	if goos == "darwin" {
		r = append(r, "/home", "/Network/Servers",
			"/System/Volumes/Data/net", "/System/Volumes/Data/home", "/System/Volumes/Data/Network/Servers")
	}
	return r
}

// Roots returns the folders below which a name reaches the network.
func Roots() []string { return append([]string(nil), roots...) }

// Under returns the root that the cleaned absolute path p lies below, or
// "" when it lies below none.
func Under(p string) string { return under(p, roots, fold) }

func under(p string, roots []string, fold bool) string {
	for _, r := range roots {
		if len(p) > len(r)+1 && p[len(r)] == '/' && same(p[:len(r)], r, fold) {
			return r
		}
	}
	return ""
}

// Reaches reports whether expanding the file name pattern pat (an absolute
// path with *, ? or [...] in it, as a shell reads one) could look at a
// path below one of the roots: one of its matches, or a name a shell
// looks for on the way ("/n*/host" looks for /net/host). A pattern that
// climbs with ".." after a part with magic in it could go anywhere, and
// is taken to reach.
func Reaches(pat string) bool { return reaches(pat, roots, fold) }

func reaches(pat string, roots []string, fold bool) bool {
	if !strings.HasPrefix(pat, "/") {
		return false
	}
	var parts []string
	magic := false
	for _, seg := range strings.Split(pat, "/") {
		switch seg {
		case "", ".":
			continue
		case "..":
			if magic {
				return true
			}
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
			continue
		}
		magic = magic || strings.ContainsAny(seg, `*?[\`)
		parts = append(parts, seg)
	}
	for _, r := range roots {
		rp := strings.Split(r[1:], "/")
		if len(parts) <= len(rp) {
			continue
		}
		all := true
		for i, seg := range rp {
			all = all && segMatch(parts[i], seg, fold)
		}
		if all {
			return true
		}
	}
	return false
}

// segMatch reports whether one part of a pattern may match the name seg.
// A part the matcher cannot read is taken to match.
func segMatch(pat, seg string, fold bool) bool {
	if fold {
		pat, seg = strings.ToLower(pat), strings.ToLower(seg)
	}
	ok, err := path.Match(pat, seg)
	return ok || err != nil
}

// same compares two names, in any letter case where fold is set.
func same(a, b string, fold bool) bool {
	if fold {
		return strings.EqualFold(a, b)
	}
	return a == b
}
