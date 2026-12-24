package pushlook

import (
	"bytes"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Names is what names the person's machines: their home folder, as it is
// written, and names and addresses in lower case.
type Names []string

// NewNames gathers them: the person's home folder, this machine's name, the
// hosts gnosh was told of (as ssh is given them), and the names and addresses
// in their ssh configuration.
func NewNames(home, hostname string, hosts []string, sshConfig []byte) (n Names) {
	add := func(name string) {
		name = strings.ToLower(strings.TrimSpace(name))
		site := isSite(name)
		if dot := strings.LastIndexByte(name, '.'); dot >= 0 && slices.Contains(privateEnds, name[dot+1:]) {
			name = name[:dot]
		}
		if !tellsMachine(name) {
			return
		}
		if site {
			name = "root@" + name // (links name a site; this names the machine it is on)
		}
		if !slices.Contains(n, name) {
			n = append(n, name)
		}
	}
	if h := filepath.Clean(home); filepath.IsAbs(h) && strings.Count(h, "/") > 1 && !slices.Contains(sharedHomes, strings.ToLower(filepath.Base(h))) {
		n = append(n, h)
	}
	add(hostname)
	if short, _, _ := strings.Cut(hostname, "."); net.ParseIP(hostname) == nil && !isSite(strings.ToLower(hostname)) {
		add(short) // (a network may add a domain of its own: box.fritz.box)
	}
	for _, h := range hosts {
		add(hostIn(h))
	}
	var here []string // the names of the section in hand
	for line := range strings.Lines(string(sshConfig)) {
		words := configWords(line)
		if len(words) < 2 {
			continue
		}
		switch strings.ToLower(words[0]) {
		case "host":
			here = words[1:]
			for _, w := range here {
				add(w)
			}
		case "match":
			here = nil
		case "proxyjump":
			for h := range strings.SplitSeq(words[1], ",") {
				add(hostIn(h))
			}
		case "hostname":
			if !isForge(strings.ToLower(words[1])) {
				add(words[1])
				continue
			}
			// What the person calls a forge is no machine of theirs either.
			n = slices.DeleteFunc(n, func(name string) bool {
				return slices.ContainsFunc(here, func(a string) bool { return strings.EqualFold(a, name) })
			})
		}
	}
	return n
}

// hostIn is the host in what ssh is told to go to: [user@]host[:port].
func hostIn(to string) string {
	to = to[strings.LastIndexAny(to, "@/")+1:] // (ssh://host too)
	if host, _, err := net.SplitHostPort(to); err == nil {
		return host
	}
	return to
}

// SSHConfig is the ssh configuration of the person whose home folder is home,
// with the files it includes in their places (ssh_config(5)).
func SSHConfig(home string) []byte {
	dir, seen := filepath.Join(home, ".ssh"), map[string]bool{}
	var read func(file string) []byte
	read = func(file string) (out []byte) {
		if seen[file] {
			return nil
		}
		seen[file] = true
		data, _ := os.ReadFile(file)
		for line := range strings.Lines(string(data)) {
			words := configWords(line)
			if len(words) < 2 || !strings.EqualFold(words[0], "include") {
				out = append(out, line...)
				continue
			}
			for _, at := range words[1:] {
				if rest, ok := strings.CutPrefix(at, "~/"); ok {
					at = filepath.Join(home, rest)
				} else if !filepath.IsAbs(at) {
					at = filepath.Join(dir, at)
				}
				files, _ := filepath.Glob(at)
				for _, f := range files {
					out = append(append(out, read(f)...), '\n')
				}
			}
		}
		return out
	}
	return read(filepath.Join(dir, "config"))
}

// configWords are the words of a line of an ssh configuration. Between them
// are blanks, tabs or one =, some are in quotes, and # begins a remark.
func configWords(line string) []string {
	words := strings.FieldsFunc(strings.Replace(line, "=", " ", 1), func(r rune) bool { return r == '"' || unicode.IsSpace(r) })
	if i := slices.IndexFunc(words, func(w string) bool { return w[0] == '#' }); i >= 0 {
		words = words[:i]
	}
	return words
}

// forges are the hosts everyone's repositories are on: they name no machine
// of the person's.
var forges = strings.Fields(`github.com gitlab.com bitbucket.org codeberg.org git.sr.ht gitea.com huggingface.co hf.co dev.azure.com visualstudio.com
	aur.archlinux.org salsa.debian.org gitlab.gnome.org gitlab.freedesktop.org invent.kde.org git.kernel.org googlesource.com launchpad.net gitee.com`)

func isForge(host string) bool {
	return slices.ContainsFunc(forges, func(f string) bool { return host == f || strings.HasSuffix(host, "."+f) })
}

// sharedHomes are the names a system gives a home folder by itself, on many
// machines alike: /home/ubuntu tells nothing of anyone.
var sharedHomes = strings.Fields(`user admin ubuntu debian centos fedora rocky alpine nixos kali ec2-user opc azureuser vagrant runner pi deck parallels
	node app git dev test vscode codespace gitpod coder jovyan nonroot nobody linuxbrew root`)

// plainNames are what machines are called everywhere, by what they do, what
// they are and where they are rented: a name made of these and of numbers
// (web-server, db-1, aws-prod) tells no one's from another's.
var plainNames = strings.Fields(`air api app backup bastion book box build builder cache ci client cloud cluster code container data database db demo
	deploy desktop dev development dns docker edge file files front frontend gateway git github gitlab gitea gpu hole home host image imac infra instance
	internal ip jenkins jump k8s key kube kubernetes lab laptop linux llm load local log logs mac machine macbook macbookair macbookpro mail main manager
	master mbp media mini model monitor my mysql name nas new nginx node old one ollama os pc pi pihole plex postgres primary pro prod production proxy
	public private queue redis registry remote replica router rpi runner sandbox search secondary server service site staging storage studio swarm test
	testing tools toolbox training two user vm vpn vps web win windows work worker workstation
	alma alpine amd arch arm centos debian fedora freebsd kali macos mint netbsd nixos openbsd pop raspberry raspberrypi riscv rocky suse ubuntu wsl
	aws azure digitalocean droplet ec2 gce gcp hetzner lambda linode oracle ovh runpod scaleway vast vultr
	asus dell framework hp intel lenovo nuc nvidia proxmox synology thinkpad truenas unraid xps`)

const digits = "0123456789"

// tellsMachine reports whether name, in lower case, tells one machine from
// others: an address that can be reached from anywhere, a name in a domain
// that is no forge's, or one with a dash or a digit that is not plainNames
// alone. A plain word (laptop) is in too many texts to mean one, and so is
// 192.168.1.1.
func tellsMachine(name string) bool {
	if ip := net.ParseIP(name); ip != nil {
		return ip.IsGlobalUnicast() && !ip.IsPrivate()
	}
	dot := strings.LastIndexByte(name, '.')
	switch {
	case len(name) < 5 || !part(name[0]) || strings.ContainsAny(name, "*?!%/ ") || strings.HasPrefix(name, "localhost") || name == "host.docker" || isForge(name):
		return false
	case dot >= 0 && strings.Trim(name[dot+1:], digits) != "": // (ubuntu-22.04 is no domain)
		return true
	}
	words := strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune("-_."+digits, r) })
	return strings.ContainsAny(name, "-"+digits) &&
		slices.ContainsFunc(words, func(w string) bool { return len(w) > 1 && !slices.Contains(plainNames, w) })
}

// privateEnds are what names on private networks end with (RFC 6762, appendix
// G; .local and .localdomain are given to machines by themselves).
var privateEnds = strings.Fields("corp home internal intranet lan local localdomain private")

// isSite reports whether a name is a domain in its own right, as example.com
// and example.co.uk are: that of a site, more often than of one machine.
func isSite(name string) bool {
	at := strings.Split(strings.TrimPrefix(name, "www."), ".")
	last, second := at[len(at)-1], strings.Fields("ac co com edu gen gov id me ne net or org")
	return !strings.ContainsAny(last, "-_"+digits) && !slices.Contains(privateEnds, last) &&
		(len(at) == 2 || len(at) == 3 && len(last) == 2 && slices.Contains(second, at[1]))
}

// webAddress returns where the repository at a remote's address would be for
// anyone, on the web: "" for a folder, and for what is no address. ssh tells
// the host that a name leads ssh to (sshHost).
func webAddress(at string, ssh func(string) string) string {
	scheme, host, path := "https", "", ""
	if head, rest, ok := strings.Cut(at, "://"); ok {
		// (Who logs in, and with what, stays out of it: https://token@….)
		host, path, _ = strings.Cut(rest, "/")
		host = host[strings.LastIndexByte(host, '@')+1:]
		bare, _, _ := strings.Cut(host, ":")
		switch head {
		case "https", "http":
			scheme = head
		case "git":
			host = bare
		case "ssh", "git+ssh", "ssh+git":
			host = ssh(bare)
		default:
			return ""
		}
	} else if before, after, ok := strings.Cut(at, ":"); ok && before != "" && !strings.ContainsAny(before, "/\\") && !strings.HasPrefix(after, ":") {
		host, path = ssh(before[strings.LastIndexByte(before, '@')+1:]), after // git@host:path
	}
	if path = strings.Trim(path, "/"); host == "" || path == "" {
		return ""
	}
	// (Forges call their ssh host so where port 22 is shut.)
	return scheme + "://" + strings.TrimPrefix(strings.TrimPrefix(host, "altssh."), "ssh.") + "/" + path
}

// sshHost is the host that a name leads ssh to, as ssh itself reads its
// configuration.
func sshHost(ctx context.Context, name string) string {
	cmd := exec.CommandContext(ctx, "ssh", "-G", "--", name) // (it may run a command: Match exec)
	cmd.WaitDelay = time.Second
	out, _ := cmd.Output()
	for line := range strings.Lines(string(out)) {
		if host, ok := strings.CutPrefix(line, "hostname "); ok {
			return strings.TrimSpace(host)
		}
	}
	return name
}

// index is Names by the first word of each: a text is gone through once,
// however many names there are.
type index map[string][]string

// part reports whether c is a part of a word, as words are told apart here. _ is
// none, as no host has one in its name: id_osprey-1 holds osprey-1.
func part(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-'
}

// wordEnd is where the word that text begins with ends.
func wordEnd[T string | []byte](text T) int {
	n := 0
	for n < len(text) && part(text[n]) {
		n++
	}
	return n
}

func (n Names) index() index {
	x := index{}
	for _, name := range n {
		first := strings.ToLower(strings.TrimPrefix(name, "/"))
		first = first[:wordEnd(first)]
		x[first] = append(x[first], name)
	}
	return x
}

// goesOn finds that what a name begins is a longer number, or a version:
// 203.0.113.7.5, osprey-1.2.tar.gz. (Four digits are a date: osprey-1.20261224.)
// It looks at beyond bytes after the name.
var goesOn = regexp.MustCompile(`^\.[0-9]{1,3}(?:[^0-9]|$)`)

const beyond = 5

// in calls found for each place where text holds a name as a word of its own,
// not as a part of a longer one. low is text in lower case; a folder counts as
// it is written (/Users/ann is one, and a site's /users/ann is none). before and
// after say that text is a piece out of a longer one: a name at the edge of it is
// then not counted, as the piece beside this one holds it whole.
func (x index) in(text, low []byte, before, after bool, found func(name string)) {
	look := func(word []byte, at int, dashed bool) {
		for _, name := range x[string(word)] {
			at, in := at, low
			if name[0] == '/' {
				at, in = at-1, text
			}
			end := at + len(name)
			if at < 0 || end > len(in) || string(in[at:end]) != name {
				continue
			}
			next := byte(' ')
			if end < len(in) {
				next = in[end]
			}
			address := net.ParseIP(name) != nil // (a dash beside one is none of it: backup-203.0.113.7-old)
			switch {
			case at == 0 && before, after && end+beyond > len(in):
			case dashed && !address, part(next) && !(address && next == '-'), name[0] == '/' && next == '_':
			case goesOn.Match(in[end:min(end+beyond, len(in))]):
			default:
				found(name)
			}
		}
	}
	for i := 0; i < len(low); i++ {
		n := wordEnd(low[i:])
		if n == 0 {
			continue
		}
		look(low[i:i+n], i, false)
		if dash := bytes.LastIndexByte(low[i:i+n], '-') + 1; dash > 0 {
			look(low[i+dash:i+n], i+dash, true)
		}
		i += n
	}
}
