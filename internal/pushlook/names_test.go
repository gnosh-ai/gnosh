package pushlook

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWhatNamesAMachine(t *testing.T) {
	want := "/home/somebody desk-9 192.0.2.44 osprey-1 git-osprey 203.0.113.7 shop.example.org 198.51.100.77 heron-4 root@ann.example 198.51.100.9"
	if got := strings.Join(testNames(), " "); got != want {
		t.Errorf("names = %q\nwant    %q", got, want)
	}
	if n := NewNames("/Users/ann", "Osprey-1.fritz.box", nil, nil); !slices.Equal(n, Names{"/Users/ann", "osprey-1.fritz.box", "osprey-1"}) {
		t.Errorf("where the network adds a domain: %q", n)
	}
	for host, want := range map[string]string{"Osprey-1.intranet": "osprey-1", "Acme-Corp.example": "root@acme-corp.example"} {
		if n := NewNames("/root", host, nil, nil); !slices.Equal(n, Names{want}) {
			t.Errorf("on %s: names %q", host, n)
		}
	}
	for home, host := range map[string]string{"/root": "localhost", "/home/ubuntu": "web-server-2", "/home/pi": "raspberrypi.local", "/home/vagrant": "ubuntu-22.04",
		"/home/vscode": "pop-os", "/home/codespace": "instance-1", "/home/coder": "MacBookPro-2.local"} {
		if n := NewNames(home, host, []string{"me@host.docker.internal"}, []byte("Host arm64 debian-12 aur.archlinux.org aws-prod gitlab-runner-2 pi-hole .example.org\n  User me\n  ProxyJump none\n")); len(n) != 0 {
			t.Errorf("%s on %s: names %q", home, host, n)
		}
	}
	for to, want := range map[string]Names{
		"ann@203.0.113.7:22": {"203.0.113.7"}, "ssh://ann@osprey-1:22": {"osprey-1"}, "[2001:db8::1]:22": {"2001:db8::1"}, "2001:db8::1": {"2001:db8::1"},
		"ann@ann-lee.example": {"root@ann-lee.example"}, "ann.example.co.uk": {"ann.example.co.uk"}, "example.co.uk": {"root@example.co.uk"},
		"db.ann.example": {"db.ann.example"}, "a.b.uk": {"a.b.uk"}, "ann.me.uk": {"root@ann.me.uk"}, "www.ann.example": {"root@www.ann.example"},
		"db-7.acme.corp": {"db-7.acme"}, "acme.corp": nil, "osprey-1.localdomain": {"osprey-1"},
	} {
		if n := NewNames("/root", "localhost", []string{to}, nil); !slices.Equal(n, want) {
			t.Errorf("a host %q: names %q, want %q", to, n, want)
		}
	}
}

// An ssh configuration is read as ssh reads it, however it is written, with
// what it includes.
func TestSSHConfig(t *testing.T) {
	home := t.TempDir()
	write := func(name, text string) {
		must(0, os.MkdirAll(filepath.Dir(filepath.Join(home, name)), 0o755))
		must(0, os.WriteFile(filepath.Join(home, name), []byte(text), 0o600))
	}
	write(".ssh/config", "Include conf.d/*.conf ~/more /none\nHost\tosprey-1 # by big-iron-2\n\tHostName\t203.0.113.7 # rack-12\nInclude config")
	write(".ssh/conf.d/a.conf", "Host \"work-2\" work-3\n  HostName \"github.com\"")
	write(".ssh/conf.d/b.conf", "Host heron-4\n  Include deep\n")
	write(".ssh/conf.d/c.txt", "Host none-5\n")
	write(".ssh/deep", "HostName=\"198.51.100.9\"\n")
	write("more", "  host heron-6\n")
	n := NewNames("/root", "localhost", nil, SSHConfig(home))
	if want := (Names{"heron-4", "198.51.100.9", "heron-6", "osprey-1", "203.0.113.7"}); !slices.Equal(n, want) {
		t.Errorf("names = %q\nwant    %q", n, want)
	}
	if n := NewNames("/root", "localhost", nil, SSHConfig(filepath.Join(home, "none"))); len(n) != 0 {
		t.Errorf("with none: %q", n)
	}
}

// Where a repository is on the web, whatever ssh calls its host.
func TestWebAddress(t *testing.T) {
	leads := map[string]string{"work-2": "github.com", "github.com": "ssh.github.com", "gitlab.com": "altssh.gitlab.com"}
	ssh := func(name string) string {
		if host, ok := leads[name]; ok {
			return host
		}
		return name
	}
	for at, want := range map[string]string{
		"git@github.com:o/r.git":            "https://github.com/o/r.git",
		"work-2:o/r.git":                    "https://github.com/o/r.git",
		"git@gitlab.com:g/s/r.git":          "https://gitlab.com/g/s/r.git",
		"https://u:tok@github.com/o/r.git/": "https://github.com/o/r.git",
		"https://gitlab.com/o/r.git":        "https://gitlab.com/o/r.git",
		"ssh://git@ssh.github.com:443/o/r":  "https://github.com/o/r",
		"ssh://git@work-2:22/o/r":           "https://github.com/o/r",
		"git+ssh://git@github.com/o/r.git":  "https://github.com/o/r.git",
		"git://git.example.com:9418/o/r":    "https://git.example.com/o/r",
		"https://git.example.com:8443/o/r":  "https://git.example.com:8443/o/r",
		"http://work-2/o/r":                 "http://work-2/o/r",
		"/srv/git/r.git":                    "",
		"../r":                              "",
		"file:///srv/git/r.git":             "",
		"ext::sh -c 'touch /tmp/x'":         "",
		"origin":                            "",
		"":                                  "",
	} {
		if got := webAddress(at, ssh); got != want {
			t.Errorf("webAddress(%q) = %q, want %q", at, got, want)
		}
	}
	dir := t.TempDir()
	must(0, os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\n[ \"$1 $2\" = '-G --' ] || exit 1\necho host $3\necho user me\necho hostname $3.example.com\necho port 22\n"), 0o755))
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	ctx, cancel := context.WithCancel(t.Context())
	if got := sshHost(ctx, "osprey-1"); got != "osprey-1.example.com" {
		t.Errorf("ssh leads to %q", got)
	}
	cancel()
	if got := sshHost(ctx, "osprey-1"); got != "osprey-1" {
		t.Errorf("an ssh that takes too long: %q", got)
	}
	t.Setenv("PATH", "/none")
	if got := sshHost(t.Context(), "osprey-1"); got != "osprey-1" {
		t.Errorf("without an ssh: %q", got)
	}
}

func TestHolds(t *testing.T) {
	for text, want := range map[string]bool{
		"ssh root@203.0.113.7 uptime": true, "203.0.113.70": false, "203.0.113.7.": true, "203.0.113.7.5": false, "203.0.113.70 203.0.113.7": true,
		"known_hosts_203.0.113.7": true, "backup-203.0.113.7.tar": true, "203.0.113.7-old": true, "1203.0.113.7": false, "a1-1203.0.113.7": false, "203.0.113.7a": false,
		"x-osprey-1": false, "(osprey-1)": true, "osprey-12": false, "osprey-1-old": false, "id_ed25519_osprey-1": true, "osprey-1_backup.sh": true,
		"osprey-1.": true, "osprey-1.sh": true, "osprey-1.2.tar.gz": false, "osprey-1.126_x": false, "osprey-1.12": false, "osprey-1.20261224.gz": true, "osprey-1.2026-12-24": true, "heron4": true, "x-heron4": false,
		"-v/home/u:/x": true, "/home/u2": false, "/home/uV": false, "/home/u": true, "/home/u_2": false, "/home/u-2": false, "/home/u.old": true,
	} {
		name := "203.0.113.7"
		if strings.Contains(text, "osprey") {
			name = "osprey-1"
		} else if strings.Contains(text, "heron") {
			name = "heron4"
		} else if strings.Contains(text, "home") {
			name = "/home/u"
		}
		if got := holds(text, name, false, false); got != want {
			t.Errorf("%q in %q: %v", name, text, got)
		}
	}
	// At the edge of a piece it is not told, but by the piece beside it.
	if holds("at osprey-1", "osprey-1", false, true) || holds("at osprey-1 now", "osprey-1", false, true) || holds("osprey-1 at", "osprey-1", true, false) ||
		!holds(" osprey-1 now.", "osprey-1", true, true) {
		t.Error("a name at the edge of a piece")
	}
	// However many names there are, a text is gone through once.
	var names Names
	for i := range 5000 {
		names = append(names, fmt.Sprintf("osprey-%d", i), fmt.Sprintf("198.18.%d.%d", i/250, i%250))
	}
	text, n := []byte(strings.Repeat("a line of osprey text, 203.0.113.7 in it\n", 1<<18)), 0
	began := time.Now()
	names.index().in(text, text, false, false, func(string) { n++ })
	if took := time.Since(began); n != 0 || took > 5*time.Second {
		t.Errorf("%d found in %v", n, took)
	}
}

func holds(text, name string, before, after bool) (held bool) {
	Names{name}.index().in([]byte(text), []byte(strings.ToLower(text)), before, after, func(string) { held = true })
	return held
}

// The web address of a repository says what anyone may read there, and which
// of some commits it has.
func TestAskHost(t *testing.T) {
	const one, two, three = "7217a7c7e582c46cec22a130adf4b9d7d950fba0", "87fc70dc0b6bd84b8b5c8dbbd3db4f1ad1dd8f0f", "00000000000000000000000000000000000000ff"
	long := strings.Repeat("ab", 32)
	const host, forge = "http://git.example.com", "http://github.com" // (a forge may have another name, which it leads to)
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if at := r.URL.Scheme + "://" + r.URL.Host; at != host && at != forge || r.Header.Get("Authorization") != "" {
			t.Errorf("asked %s with %v", r.URL, r.Header)
		}
		if r.Method == http.MethodPost {
			said, _ := io.ReadAll(r.Body)
			if want := "0045want " + one + " multi_ack_detailed\n00000032have " + two + "\n0032have " + three + "\n0000"; r.URL.Path == "/o/pub/git-upload-pack" && string(said) != want {
				t.Errorf("asked %q\nwant  %q", said, want)
			}
			switch r.URL.Path {
			case "/o/pub/git-upload-pack":
				_, _ = w.Write([]byte("0038ACK " + two + " common\n0037ACK " + three + " ready\n0008NAK\n"))
			case "/o/sha256/git-upload-pack":
				_, _ = w.Write([]byte("0008NAK\n"))
			default:
				w.WriteHeader(http.StatusForbidden)
			}
			return
		}
		git := func(s string) {
			w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
			_, _ = w.Write([]byte("001e# service=git-upload-pack\n0000" + s))
		}
		switch name, _ := strings.CutSuffix(r.URL.Path+"?"+r.URL.RawQuery, "/info/refs?service=git-upload-pack"); name {
		case "/o/pub":
			git("0100" + one + " HEAD\x00multi_ack agent=git/2\n003f" + one + " refs/heads/main\n0041" + three + " refs/pull/1/head\n003d" + two + " refs/tags/x\n0000")
		case "/o/new":
			git("0000")
		case "/o/sha256":
			git("0057" + long + " refs/heads/main\n0000")
		case "/o/plain":
			_, _ = w.Write([]byte(two + "\trefs/heads/main\n"))
		case "/o/moved":
			http.Redirect(w, r, "/o/pub/info/refs?"+r.URL.RawQuery, http.StatusMovedPermanently)
		case "/o/round":
			http.Redirect(w, r, r.URL.String(), http.StatusFound)
		case "/o/away":
			http.Redirect(w, r, "http://git.example.org/o/pub", http.StatusFound)
		case "/o/site":
			_, _ = w.Write([]byte("<html>Welcome</html>"))
		case "/o/no":
			git("0030ERR FATAL: R any o/no t DENIED by fallthru\n")
		case "/o/named":
			http.Redirect(w, r, forge+"/o/pub/info/refs?"+r.URL.RawQuery, http.StatusTemporaryRedirect)
		case "/o/broken":
			w.WriteHeader(http.StatusBadGateway)
		case "/o/secret":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	t.Setenv("http_proxy", "http://127.0.0.1:1") // (what git is told of one, be it that there is none, goes before this)
	proxy := func(name, at string) {
		t.Setenv("GIT_CONFIG_COUNT", "1")
		t.Setenv("GIT_CONFIG_KEY_0", name)
		t.Setenv("GIT_CONFIG_VALUE_0", at)
	}
	proxy("http."+host+".proxy", srv.URL)
	pub := told{byAnyone, []string{one, one, two, two}, true}
	for name, want := range map[string]told{
		"pub": pub, "moved": pub, "named": pub, "new": {read: byAnyone, all: true}, "sha256": {byAnyone, []string{long}, true}, "plain": {byAnyone, []string{two}, false},
		"site": {read: byNobody}, "no": {read: byNobody}, "secret": {read: byNobody}, "none": {read: byNobody}, "broken": {}, "round": {}, "away": {},
	} {
		if got := askHost(t.Context(), host+"/o/"+name, []string{two, three}); got.read != want.read || got.all != want.all || !slices.Equal(got.has, want.has) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	proxy("http.proxy", strings.TrimPrefix(srv.URL, "http://"))
	if got := askHost(t.Context(), host+"/o/new", nil); got.read != byAnyone {
		t.Errorf("a proxy's address without a scheme: %v", got)
	}
	// What is on the person's own network nobody else reads, and it is not
	// asked. (Where a proxy is gone through, what a name leads to here is not
	// known, nor of use.)
	proxy("http.proxy", "")
	defer func(was func(context.Context, string) ([]string, error)) { lookup = was }(lookup)
	leads := map[string][]string{"git.corp.example": {"10.1.2.3", "fd00::1"}, "git.both.example": {"10.1.2.3", "203.0.113.7"}, "git.out.example": {"203.0.113.7"}}
	lookup = func(_ context.Context, name string) ([]string, error) {
		if at := leads[name]; at != nil {
			return at, nil
		}
		return nil, errors.New("no such host")
	}
	for name, want := range map[string]bool{"git.corp.example": true, "git.both.example": false, "git.out.example": false, "git.none.example": false} {
		if got := leadsInside(t.Context(), name); got != want {
			t.Errorf("%s leads inside: %v", name, got)
		}
	}
	before := asked
	for _, at := range []string{srv.URL, "http://git.corp.example", "http://git.lan"} {
		if at == "http://git.lan" {
			proxy("http.proxy", srv.URL)
		}
		if got := askHost(t.Context(), at+"/o/pub", nil); got.read != byNobody || asked != before {
			t.Errorf("%s: %v, asked %d times", at, got, asked-before)
		}
	}
	proxy("http.proxy", "")
	leads["github.com"] = leads["git.corp.example"]
	direct := http.DefaultTransport.(*http.Transport)
	dial := direct.DialContext
	direct.DialContext = func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("nobody there") }
	got := askHost(t.Context(), forge+"/o/pub", nil)
	direct.DialContext = dial
	if got.read != cannotTell {
		t.Errorf("a forge whose name is led to a program here: %v", got)
	}
	for at, want := range map[string]string{"socks://127.0.0.1:1080/": "socks5", "socks4a://127.0.0.1:1080": "socks5", "socks5h://127.0.0.1:1080": "socks5h", "127.0.0.1:1080": "http"} {
		proxy("http.proxy", at)
		if to, err := proxyTo(t.Context(), host)(&http.Request{}); err != nil || to.Scheme != want || to.Host != "127.0.0.1:1080" {
			t.Errorf("the proxy %s: %v, %v", at, to, err)
		}
	}
	proxy("http.proxy", srv.URL)
	leads["git.example.com"] = leads["git.corp.example"]
	if got := askHost(t.Context(), host+"/o/new", nil); got.read != byAnyone {
		t.Errorf("a host behind a proxy: %v", got)
	}
	srv.Close()
	if got := askHost(t.Context(), host+"/o/pub", nil); got.read != cannotTell {
		t.Errorf("a host that is down: %v", got)
	}
}

// A name is found wherever the pieces a file is read in are cut, and a longer
// one is not taken for it. The home folder is found as it is written: a
// site's /users/ann is somebody else's.
func TestPieces(t *testing.T) {
	names := append(testNames(), "/Users/ann")
	for text, want := range map[string]bool{
		"on Osprey-1.": true, "-I/home/somebody/x": true, "203.0.113.7.": true, "203.0.113.7": true, "/Users/ann/x": true,
		"x-osprey-1": false, "osprey-12": false, "osprey-1.2.tar": false, "osprey-1.226_x": false, "osprey-1.2026-12-24.gz": true, "/home/somebody2": false, "203.0.113.7.9": false, "1203.0.113.7": false, "example.com/users/ann": false,
	} {
		for before := range 150 {
			for _, after := range []int{0, 1, 2, 90} {
				f := newFinds(names)
				f.buf = make([]byte, 0, 64)
				f.scan(strings.NewReader(strings.Repeat(" ", before)+text+strings.Repeat(" ", after)), "x")
				if found := len(f.order) > 0; found != want {
					t.Fatalf("%q after %d bytes and before %d: found %v", text, before, after, found)
				}
			}
		}
	}
}

// Where a name was found is told by the start of it, cut between two
// characters.
func TestFindsString(t *testing.T) {
	f := newFinds(testNames())
	f.scan(strings.NewReader("ssh osprey-1 uptime"), "notes/"+strings.Repeat("語", 30)+".md")
	if got, want := f.String(), "`osprey-1` in notes/"+strings.Repeat("語", 24)+"…"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
