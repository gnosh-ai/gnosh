package netpath

import "testing"

// What lies below a root reaches the network, the root itself and what
// only begins like one does not; on macOS in any letter case, with its
// own automount roots besides.
func TestUnder(t *testing.T) {
	linux, mac := rootsFor("linux"), rootsFor("darwin")
	for _, c := range []struct {
		p          string
		linux, mac string
	}{
		{"/dev/tcp/example.com/80", "/dev/tcp", "/dev/tcp"},
		{"/dev/udp/203.0.113.7/53", "/dev/udp", "/dev/udp"},
		{"/net/secret.example.com", "/net", "/net"},
		{"/net/secret.example.com/x/y", "/net", "/net"},
		{"/net", "", ""},
		{"/dev/tcp", "", ""},
		{"/network/x", "", ""},
		{"/netx/y", "", ""},
		{"/dev/null", "", ""},
		{"/home/u/proj", "", "/home"},
		{"/System/Volumes/Data/home/u", "", "/System/Volumes/Data/home"},
		{"/Network/Servers/box", "", "/Network/Servers"},
		{"/NET/secret.example.com", "", "/net"},
		{"/proj/net/x", "", ""},
	} {
		if got := under(c.p, linux, false); got != c.linux {
			t.Errorf("linux: Under(%q) = %q, want %q", c.p, got, c.linux)
		}
		if got := under(c.p, mac, true); got != c.mac {
			t.Errorf("macOS: Under(%q) = %q, want %q", c.p, got, c.mac)
		}
	}
}

// A pattern reaches a root when any of its matches, or a name a shell
// looks for on the way, lies below one.
func TestReaches(t *testing.T) {
	r := rootsFor("linux")
	for _, c := range []struct {
		pat  string
		want bool
	}{
		// A pattern that matches nothing stays as written, and the shell
		// hands the command its text: below a root, that is a name too.
		{"/net/*", true},
		{"/net/host/*", true},
		{"/n*/host", true},
		{"/*/host/x", true},
		{"/de?/tcp/h/80", true},
		{"/dev/*/h/80", true},
		{"/dev/*", false},
		{"/proj/*.go", false},
		{"/proj/*/../../net/x", true},
		{"/proj/../net/h*", true},
		{"/proj/x/../y/*", false},
		{"/[n]et/host", true},
		{"/[a-m]et/host", false},
		{"relative/*", false},
	} {
		if got := reaches(c.pat, r, false); got != c.want {
			t.Errorf("Reaches(%q) = %v, want %v", c.pat, got, c.want)
		}
	}
	if !reaches("/N*/host", rootsFor("darwin"), true) {
		t.Error("on macOS a pattern in another letter case does not reach /net")
	}
}
