package pushlook

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gnosh-ai/gnosh/internal/config"
)

const (
	// lookTime is the longest a look takes, and askTime how long the
	// repository's host has besides, to say whether anyone can read it and what
	// it has.
	lookTime = 30 * time.Second
	askTime  = 5 * time.Second
	// latest is how many of a history's latest commits the host is asked
	// about, and are looked at for who made a repository's commits.
	latest = "--max-count=1000"
	// pieceBytes is how much of a file is looked at at once.
	pieceBytes = 1 << 20
	// placesShown is the most names the answer gives a place of.
	placesShown = 5
)

// Main is gnosh run by its pre-push hook: args are the hook's folder and what
// git gives the hook, the remote and its address; stdin has a line for each
// branch or tag (githooks(5)). It returns stopped, once it has said why, for a
// push git is not to make. One it cannot begin to look at goes.
func Main(args []string, stdin io.Reader, stderr io.Writer) int {
	if len(args) != 3 {
		fmt.Fprintf(stderr, "gnosh %s is started by a git hook of gnosh's own\n", Word)
		return 2
	}
	var names Names
	data, err := os.ReadFile(filepath.Join(args[0], namesFile))
	if err == nil {
		err = json.Unmarshal(data, &names)
	}
	lines, readErr := io.ReadAll(stdin)
	if err = errors.Join(err, readErr); err != nil {
		fmt.Fprintf(stderr, "gnosh did not look at what this push sends: %v\n", err)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookTime)
	defer cancel()
	address := webAddress(args[2], func(name string) string { return sshHost(ctx, name) })
	why := names.shows(ctx, args[1], address, string(lines), askHost)
	if why == "" {
		return 0
	}
	fmt.Fprintf(stderr, "gnosh stopped this push. %s A push the user wants as it is goes past this look with %s=off before it, and they are asked first.\n", why, Var)
	return stopped
}

// shows says what a push to a remote puts before everyone that names the
// person's machines; "" for nothing. address is where the repository is for
// anyone (webAddress), and ask asks there (askHost).
func (n Names) shows(ctx context.Context, remote, address, lines string, ask func(context.Context, string, []string) told) string {
	var sent, had []string
	var made strings.Builder // the names of the branches and tags it makes
	for line := range strings.Lines(lines) {
		// Its name here, which may have blanks in it, what it is here, and the
		// same two there.
		w := strings.Split(strings.TrimSuffix(line, "\n"), " ")
		if len(w) < 4 || none(w[len(w)-3]) {
			continue // (deleted there)
		}
		sent = append(sent, w[len(w)-3])
		if was := w[len(w)-1]; none(was) {
			made.WriteString(w[len(w)-2] + "\n")
		} else {
			had = append(had, was)
		}
	}
	slices.Sort(had)
	had = slices.Compact(had)
	if address == "" || len(sent) == 0 {
		return ""
	}
	who := strings.TrimSuffix(address[strings.Index(address, "//")+2:], ".git")
	host, _, _ := strings.Cut(who, "/")
	// What the address itself says everyone knows, and what the mail address
	// says that the person has git put in each commit.
	mail, _ := git(ctx, "config", "--get", "user.email").Output()
	known := newFinds(n)
	known.scan(strings.NewReader(who+" "+string(mail)), "")
	n = slices.DeleteFunc(slices.Clone(n), func(name string) bool { return known.at[name] != nil })
	if len(n) == 0 {
		return ""
	}
	// What only goes on from what is there is looked at first: a host is not
	// asked about a push with nothing to find in it. (Where somebody else has
	// pushed, what is there is not here.)
	fresh := made.Len() > 0 || len(commits(ctx, since(had, nil), []string{"--no-walk"})) < len(had)
	if !fresh && n.look(ctx, sent, had).clean() {
		return ""
	}
	asking, cancel := context.WithTimeout(context.WithoutCancel(ctx), askTime)
	t := ask(asking, address, commits(ctx, since(sent, nil), []string{latest}))
	cancel()
	switch {
	case t.read == byNobody, t.read == cannotTell && !isForge(host):
		return ""
	case t.read == cannotTell:
		who = "gnosh could not find out whether anyone can read " + who
	default:
		who = "Anyone can read " + who
	}
	var there []string
	if !t.all { // what this repository says its remote has counts
		there = []string{"--not", "--remotes=" + remote}
	}
	has := slices.Concat(had, t.has)
	f := n.look(ctx, sent, has, there...)
	f.scan(strings.NewReader(made.String()), "a branch's or tag's name")
	if len(f.order) > 0 {
		// Everyone reads what is where this push changes something, at what is
		// checked out there, and at what is sent goes on from.
		at := slices.Concat(had, t.has[:min(len(t.has), 1)])
		for _, c := range commits(ctx, since(sent, has), []string{"--boundary"}, there...) {
			if c, ok := strings.CutPrefix(c, "-"); ok {
				at = append(at, c)
			}
		}
		f.forget(ctx, at)
	}
	switch {
	case f.clean():
		return ""
	case len(f.order) == 0:
		return who + ", and gnosh could not read all that this push sends, to see whether it names the user's own machines."
	}
	return who + ", and what this push sends names the user's own machines: " + f.String() + ". Take that out of the commits and names it sends."
}

// none reports whether a name git gives for a commit is that of none.
func none(oid string) bool { return strings.Trim(oid, "0") == "" }

// git is a git command that ends with ctx.
func git(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-replace-objects"}, args...)...)
	cmd.WaitDelay = time.Second
	return cmd
}

// revList is git rev-list for in, with the options before and after it. What
// this repository lacks, and could fetch, is left out.
func revList(ctx context.Context, in string, before []string, after ...string) *exec.Cmd {
	cmd := git(ctx, slices.Concat([]string{"rev-list", "--ignore-missing", "--missing=allow-promisor"}, before, []string{"--stdin"}, after)...)
	cmd.Stdin = strings.NewReader(in)
	return cmd
}

// since is, for git rev-list, what sent has and had has not.
func since(sent, had []string) string {
	var in strings.Builder
	for _, c := range sent {
		in.WriteString(c + "\n")
	}
	for _, c := range had {
		in.WriteString("^" + c + "\n")
	}
	return in.String()
}

// commits are the names git rev-list gives.
func commits(ctx context.Context, in string, before []string, after ...string) []string {
	out, _ := revList(ctx, in, before, after...).Output()
	return strings.Fields(string(out))
}

// look finds what names the person's machines in what sent has and had has
// not.
func (n Names) look(ctx context.Context, sent, had []string, known ...string) *finds {
	f := newFinds(n)
	f.read(ctx, since(sent, had), []string{"--objects"}, known...)
	return f
}

// finds is where names of the person's machines were found.
type finds struct {
	names  index
	order  Names                      // those found, the first first
	first  map[string]string          // where each was found first
	at     map[string]map[string]bool // and all such places
	partly bool                       // not all was read
	buf    []byte                     // a piece of a file
	low    []byte                     // the same in lower case
	keep   int                        // how much of a piece the next begins with
}

func newFinds(names Names) *finds {
	f := &finds{names: names.index(), first: map[string]string{}, at: map[string]map[string]bool{}, buf: make([]byte, 0, pieceBytes)}
	for _, name := range names {
		f.keep = max(f.keep, len(name)+beyond)
	}
	return f
}

func (f *finds) clean() bool { return len(f.order) == 0 && !f.partly }

// read looks at what git rev-list lists for in, with the options before and
// after it: each commit, folder, file and tag whole, as git keeps it and
// sends it.
func (f *finds) read(ctx context.Context, in string, before []string, after ...string) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	list := revList(ctx, in, before, after...)
	cat := git(ctx, "cat-file", "--buffer", "--batch=%(objecttype) %(objectsize) %(objectname) %(rest)")
	listed, err := list.StdoutPipe()
	if err != nil {
		f.partly = true
		return
	}
	cat.Stdin = listed
	out, err := cat.StdoutPipe()
	if err != nil || list.Start() != nil {
		f.partly = true
		return
	}
	if cat.Start() == nil {
		listed.Close() // (cat has its own)
		f.objects(bufio.NewReaderSize(out, 64<<10))
		f.partly = cat.Wait() != nil || f.partly
	} else {
		cancel()
	}
	f.partly = list.Wait() != nil || f.partly
}

// objects looks at each object git cat-file prints.
func (f *finds) objects(rd *bufio.Reader) {
	for {
		head, err := rd.ReadString('\n')
		if err != nil {
			f.partly = f.partly || err != io.EOF || head != ""
			return
		}
		w := strings.SplitN(strings.TrimSuffix(head, "\n"), " ", 4)
		if len(w) < 4 {
			f.partly = true // ("… missing")
			continue
		}
		size, err := strconv.ParseInt(w[1], 10, 64)
		if err != nil {
			f.partly = true
			return
		}
		body := &io.LimitedReader{R: rd, N: size}
		switch name := w[2][:min(len(w[2]), 10)]; w[0] {
		case "commit":
			data, _ := io.ReadAll(body)
			who, message, _ := bytes.Cut(data, []byte("\n\n"))
			f.scan(bytes.NewReader(who), "who made commit "+name)
			f.scan(bytes.NewReader(message), "the message of commit "+name)
		case "tree":
			f.scan(body, "a file's name")
		case "tag":
			f.scan(body, "a tag's message")
		default:
			f.scan(strings.NewReader("/"+w[3]), "a file's name") // (a home in a copy of a disk: home/u/x)
			f.scan(body, cmp.Or(w[3], "a file"))
		}
		if _, err := rd.Discard(1); err != nil || body.N > 0 {
			f.partly = true
			return
		}
	}
}

// scan looks at what r reads, a piece at a time.
func (f *finds) scan(r io.Reader, place string) {
	buf, later := f.buf[:0], false
	for {
		n, err := io.ReadFull(r, buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		f.low = append(f.low[:0], buf...)
		for i, c := range f.low {
			if 'A' <= c && c <= 'Z' {
				f.low[i] = c + 'a' - 'A'
			}
		}
		f.names.in(buf, f.low, later, err == nil, func(name string) {
			if f.at[name] == nil {
				f.order = append(f.order, name)
				f.first[name], f.at[name] = place, map[string]bool{}
			}
			f.at[name][place] = true
		})
		if err != nil {
			return
		}
		buf, later = buf[:copy(buf, buf[len(buf)-f.keep:])], true
	}
}

// forget takes from f the names that everyone reads at one of the commits at
// already, in a file, a file's name or its latest commits: they are no news.
func (f *finds) forget(ctx context.Context, at []string) {
	had := newFinds(f.order)
	had.read(ctx, since(at, nil), []string{"--objects", "--no-walk"})
	had.read(ctx, since(at, nil), []string{latest})
	f.order = slices.DeleteFunc(f.order, func(name string) bool { return had.at[name] != nil })
}

// String lists the names, each with where it is.
func (f *finds) String() string {
	var out []string
	for i, name := range f.order {
		if i == placesShown {
			out = append(out, fmt.Sprintf("and %d more", len(f.order)-i))
			break
		}
		at := f.first[name]
		if cut := 80; len(at) > cut {
			for cut > 0 && !utf8.RuneStart(at[cut]) {
				cut--
			}
			at = at[:cut] + "…"
		}
		text := "`" + name + "` in " + strings.ToValidUTF8(at, "?")
		switch n := len(f.at[name]) - 1; n {
		case 0:
		case 1:
			text += " and 1 other place"
		default:
			text += fmt.Sprintf(" and %d other places", n)
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

// readable is who can read a repository.
type readable int

const (
	cannotTell readable = iota
	byNobody            // without a login
	byAnyone
)

// told is what a repository's host tells one who has no login.
type told struct {
	read readable
	// has are commits it has: those its branches and tags are at, the one
	// checked out first, and of those it was asked about. all says that it
	// told of each of these.
	has []string
	all bool
}

var (
	// refLine is a branch's or tag's line of a repository's list, in git's
	// framing or as a plain file, and hasLine one that says it has a commit. (A
	// forge lists each request to pull too, a hundred thousand of them.)
	refLine = regexp.MustCompile(`^(?:[0-9a-f]{4}){0,2}([0-9a-f]{40}|[0-9a-f]{64})[ \t](?:HEAD|refs/heads/|refs/tags/)`)
	hasLine = regexp.MustCompile(`ACK ([0-9a-f]+) common`)
)

// askHost asks the web address of a repository for its branches and tags, as
// git does before a fetch, and then which of these commits it has.
func askHost(ctx context.Context, address string, commits []string) (t told) {
	at, err := url.Parse(address)
	if err != nil {
		return t
	}
	// (Behind a proxy a name leads where the proxy says; and a forge is
	// everyone's, though its name be led to a program here that goes on to it.)
	through := proxyTo(ctx, address)
	proxy, err := through(&http.Request{URL: at})
	if config.IsLocal(at.Hostname()) || proxy == nil && err == nil && !isForge(at.Hostname()) && leadsInside(ctx, at.Hostname()) {
		return told{read: byNobody} // outside the person's own network
	}
	by := http.DefaultTransport.(*http.Transport).Clone()
	by.Proxy = through
	// (One that moved is at the same host, or under a forge's other name. No
	// other is asked.)
	client := http.Client{Transport: by, CheckRedirect: func(to *http.Request, via []*http.Request) error {
		if to.URL.Host != via[0].URL.Host && !isForge(to.URL.Host) || len(via) > 5 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	send := func(method, to, say string) (*http.Response, []byte) {
		req, err := http.NewRequestWithContext(ctx, method, to, strings.NewReader(say))
		if err != nil {
			return nil, nil
		}
		req.Header.Set("User-Agent", "git/2 (gnosh)")
		if say != "" {
			req.Header.Set("Content-Type", "application/x-git-upload-pack-request")
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, nil
		}
		defer resp.Body.Close()
		answer, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		return resp, answer
	}
	resp, list := send(http.MethodGet, address+"/info/refs?service=git-upload-pack", "")
	if resp == nil {
		return t
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusGone:
		return told{read: byNobody}
	default:
		return t
	}
	for line := range bytes.Lines(list) {
		if m := refLine.FindSubmatch(line); m != nil {
			t.has = append(t.has, string(m[1]))
		}
	}
	if len(t.has) == 0 {
		if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/x-git-") || bytes.Contains(list, []byte("ERR ")) {
			return told{read: byNobody} // a site's page, whatever is asked, or a no in git's own words
		}
		return told{read: byAnyone, all: true} // an empty one
	}
	// This is what one says who wants the first of them (gitprotocol-pack(5)).
	// A host answers at the end of each such list, and sends no commit before
	// it is told that there is no more.
	line := func(s string) string { return fmt.Sprintf("%04x%s\n", len(s)+5, s) }
	var say strings.Builder
	say.WriteString(line("want "+t.has[0]+" multi_ack_detailed") + "0000")
	for _, c := range commits {
		say.WriteString(line("have " + c))
	}
	say.WriteString("0000")
	moved, _, _ := strings.Cut(resp.Request.URL.String(), "/info/refs?")
	_, answer := send(http.MethodPost, moved+"/git-upload-pack", say.String())
	for _, m := range hasLine.FindAllSubmatch(answer, -1) {
		t.has = append(t.has, string(m[1]))
	}
	t.read, t.all = byAnyone, bytes.Contains(answer, []byte("NAK"))
	return t
}

// proxyTo is the proxy git goes through to an address: the one its settings
// name, which may be none, or else the environment.
func proxyTo(ctx context.Context, address string) func(*http.Request) (*url.URL, error) {
	through := http.ProxyFromEnvironment
	out, _ := git(ctx, "config", "--get-urlmatch", "http.proxy", address).Output()
	switch at := strings.TrimSpace(string(out)); {
	case len(out) == 0:
		// (git takes all_proxy where there is no other, which Go does not.)
		for _, name := range []string{"http_proxy", "https_proxy"} {
			_ = os.Setenv(name, cmp.Or(os.Getenv(name), os.Getenv(strings.ToUpper(name)), os.Getenv("all_proxy"), os.Getenv("ALL_PROXY")))
		}
	case at == "":
		through = http.ProxyURL(nil)
	default:
		if !strings.Contains(at, "://") {
			at = "http://" + at
		}
		to, err := url.Parse(at)
		through = func(*http.Request) (*url.URL, error) { return to, err }
	}
	return func(r *http.Request) (*url.URL, error) {
		to, err := through(r)
		if to != nil && slices.Contains([]string{"socks", "socks4", "socks4a"}, to.Scheme) {
			// (Go does not speak the older SOCKS. What serves it serves the newer
			// as well, nearly always.)
			newer := *to
			newer.Scheme, to = "socks5", &newer
		}
		return to, err
	}
}

// lookup finds the addresses of a host.
var lookup = net.DefaultResolver.LookupHost

// leadsInside reports whether a name leads to the person's own network, or to
// that of the company they are in: nobody outside it reads what is there.
func leadsInside(ctx context.Context, name string) bool {
	at, err := lookup(ctx, name)
	return err == nil && !slices.ContainsFunc(at, func(ip string) bool { return !config.IsLocal(ip) })
}
