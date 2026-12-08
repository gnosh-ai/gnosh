// Package update looks for a newer release of gnosh, and puts one in the
// place of the program that runs.
//
// A release is a numbered version of gnosh, numbered as semantic
// versioning numbers one: 1.0.0, 1.1.0, 1.1.1 (version.go). It is
// published at github.com/gnosh-ai/gnosh as the GitHub release v1.1.0,
// which holds the program for each kind of machine, packed with gzip, and
// one small file, release.json, that says what the release is: its
// version, the commit it was built from, what changed since the release
// before, and for each program its size and its SHA-256.
//
// The first release was numbered with a whole number, 1, and is the
// release v1: it is 1.0.0. The gnosh of that release knows a release only
// by such a number, so every release.json still holds one, its count
// ("version": 2 for the second release), beside its version ("semver":
// "1.1.0"); see Release.
//
// This package reads that file (Source.Latest), says whether the release
// is newer than a build (Release.Newer), fetches the program for a machine
// and holds it against the file's word (Source.Fetch), and swaps it in by
// rename, keeping the program it replaces (Install).
//
// It asks nobody anything: whether to look, and whether the person agreed
// to an install, is the caller's to see to. It reads no clock, no
// environment and no home directory, and it reaches the network only
// through the client it is handed.
//
// What a program fetched this way is trusted on: that it came over HTTPS
// from the address releases are published at, and that its bytes are the
// ones release.json names. Nothing is signed. Who can publish a release
// there can change what the next install fetches, which is why an install
// waits for the person's yes.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Home is where gnosh's releases are published.
const Home = "https://github.com/gnosh-ai/gnosh/releases"

// Manifest is the name of the file of a release that says what it is.
const Manifest = "release.json"

// ErrNone says nothing has been released yet at the address asked.
var ErrNone = errors.New("no release of gnosh has been published there yet")

// Release is what a release says of itself in its release.json.
type Release struct {
	// Number is the release's version. Parse fills it in: from Semver,
	// or, for the first release, which wrote none, from Count (1.0.0).
	Number Version `json:"-"`
	// Semver is the version as the file writes it, "1.1.0". Count is the
	// release's place in the row of releases, 1 for the first, under the
	// name "version": it is all the gnosh of the first release reads of a
	// release's number, and what that gnosh takes a later release to be
	// newer by. Nothing else here goes by it.
	Semver string `json:"semver,omitempty"`
	Count  int    `json:"version"`
	// Commit is the commit the release was built from, by its full hash,
	// and Time that commit's time. Released is when the release was made.
	Commit   string    `json:"commit"`
	Time     time.Time `json:"time"`
	Released time.Time `json:"released"`
	// Go is the Go toolchain the programs were built with ("go1.27.1"),
	// for whoever builds the commit again to compare.
	Go string `json:"go,omitempty"`
	// Changes are the subjects of the commits this release has that the
	// one before it had not, the newest first.
	Changes []string `json:"changes"`
	// Files are the programs, each under the kind of machine it is for,
	// as Platform names it: "linux-amd64".
	Files map[string]File `json:"files"`
}

// File is one program of a release.
type File struct {
	// Name is the file's name in the release: "gnosh-linux-amd64.gz". A
	// name that ends in .gz is the program packed with gzip.
	Name string `json:"name"`
	// Size and SHA256 are the program's own, unpacked: its length in
	// bytes and its SHA-256 in hex.
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	// Packed is how many bytes are fetched: the length of the file as the
	// release holds it.
	Packed int64 `json:"packed,omitempty"`
}

// Tag is the release's name at the place it is published: "v1.1.0", and
// "v1" for the first release.
func (r *Release) Tag() string {
	if r.Semver != "" {
		return "v" + r.Semver
	}
	return "v" + strconv.Itoa(r.Count)
}

// Platform names the kind of machine this program runs on, as a release
// names its programs: the operating system, a dash, the architecture.
func Platform() string {
	return runtime.GOOS + "-" + runtime.GOARCH
}

// Platforms lists the kinds of machine the release has a program for, in
// order.
func (r *Release) Platforms() []string {
	out := make([]string, 0, len(r.Files))
	for k := range r.Files {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Build is what a gnosh knows of itself: the version of the release it
// is, or the zero Version when it is no release, and the time of the
// commit it was built from, or the zero time when it does not know.
type Build struct {
	Release Version
	Time    time.Time
}

// Newer reports whether the release is newer than the build b. A build
// that is a release is older than every release with a higher version. A
// build that is none (one made from the source as it stood on some day) is
// older than a release whose commit was made after its own; one that does
// not say when it was made is left alone.
func (r *Release) Newer(b Build) bool {
	if !b.Release.IsZero() {
		return r.Number.Compare(b.Release) > 0
	}
	if b.Time.IsZero() {
		return false
	}
	return r.Time.After(b.Time)
}

// The most a release.json and a program may measure. A release that says
// more is not believed.
const (
	manifestMost = 1 << 20
	programMost  = 1 << 30
	changesMost  = 2000
)

var (
	platformRe = regexp.MustCompile(`^[a-z0-9]+-[a-z0-9]+$`)
	nameRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	sha256Re   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	commitRe   = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
)

// Parse reads a release.json. It refuses one that does not say what a
// release must say, so that nothing after it has to doubt a field.
func Parse(data []byte) (*Release, error) {
	var r Release
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("the release's %s could not be read: %w", Manifest, err)
	}
	bad := func(format string, args ...any) (*Release, error) {
		return nil, fmt.Errorf("the release's %s is not one gnosh can use: %s", Manifest, fmt.Sprintf(format, args...))
	}
	switch {
	case r.Count < 1:
		return bad("it does not say which release it is (version %d)", r.Count)
	case r.Semver == "" && r.Count != 1:
		// Only the first release wrote no version: it is 1.0.0.
		return bad("it names no version (release %d of them)", r.Count)
	case r.Semver == "":
		r.Number = Version{Major: 1}
	}
	if r.Semver != "" {
		v, err := ParseVersion(r.Semver)
		if err != nil {
			return bad("%v", err)
		}
		r.Number = v
	}
	switch {
	case !commitRe.MatchString(r.Commit):
		return bad("its commit %q is no commit hash", r.Commit)
	case r.Time.IsZero():
		return bad("it does not say when its commit was made")
	case len(r.Files) == 0:
		return bad("it lists no program")
	case len(r.Changes) > changesMost:
		return bad("it lists %d changes, more than %d", len(r.Changes), changesMost)
	}
	for platform, f := range r.Files {
		switch {
		case !platformRe.MatchString(platform):
			return bad("%q is no kind of machine", platform)
		case !nameRe.MatchString(f.Name):
			return bad("the program for %s has the name %q, which is no plain file name", platform, f.Name)
		case f.Size < 1 || f.Size > programMost:
			return bad("the program for %s is given as %d bytes", platform, f.Size)
		case f.Packed < 0 || f.Packed > programMost:
			return bad("the program for %s is given as %d bytes to fetch", platform, f.Packed)
		case !sha256Re.MatchString(f.SHA256):
			return bad("the program for %s has no SHA-256 written in 64 small hex digits", platform)
		}
	}
	return &r, nil
}

// Source is a place releases are published at, and the way to it.
type Source struct {
	// Base is the address of the releases; "" is Home.
	Base string
	// HTTP makes the requests; nil is a client of this package's own.
	// Either way a request is sent on only within the place itself: to the
	// address it was made to, and from GitHub to GitHub's own file servers.
	HTTP *http.Client
	// Agent is the User-Agent sent; "" is "gnosh".
	Agent string
}

func (s Source) base() string {
	if s.Base == "" {
		return Home
	}
	return strings.TrimRight(s.Base, "/")
}

// Address is where the releases are published, for a person to read.
func (s Source) Address() string {
	return s.base()
}

// Page is the address of a release's page for a person to read.
func (s Source) Page(r *Release) string {
	return s.base() + "/tag/" + r.Tag()
}

// client is the client the requests are made with: the one given, or a
// plain one, with this package's rule for where a request may be sent on.
func (s Source) client() *http.Client {
	var c http.Client
	if s.HTTP != nil {
		c = *s.HTTP
	}
	c.CheckRedirect = follow
	return &c
}

// follow is the rule for a request that is sent on to another address: it
// is followed to the same server, and from github.com to GitHub's own
// servers over HTTPS, where a release's files are kept; nowhere else, and
// not more than ten times.
func follow(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("the request was sent on ten times, and is given up")
	}
	first := via[0].URL
	if req.URL.Scheme == first.Scheme && req.URL.Host == first.Host {
		return nil
	}
	if first.Scheme == "https" && first.Hostname() == "github.com" && req.URL.Scheme == "https" && gitHubHost(req.URL.Hostname()) {
		return nil
	}
	return fmt.Errorf("%s sent the request on to %s, which is not followed", first.Host, hostOf(req.URL))
}

// gitHubHost reports whether host is one of GitHub's own.
func gitHubHost(host string) bool {
	return host == "github.com" || strings.HasSuffix(host, ".github.com") || strings.HasSuffix(host, ".githubusercontent.com")
}

func hostOf(u *url.URL) string {
	if u.Host == "" {
		return u.String()
	}
	return u.Scheme + "://" + u.Host
}

// errNotThere says the server has no file at the address asked.
var errNotThere = errors.New("there is no such file")

// open asks for the file at address and returns its body, for the caller
// to close. A file that is not there is errNotThere.
func (s Source) open(ctx context.Context, address string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("%s is no address to ask: %w", address, err)
	}
	agent := s.Agent
	if agent == "" {
		agent = "gnosh"
	}
	req.Header.Set("User-Agent", agent)
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s did not answer: %w", address, err)
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %w", address, errNotThere)
	case resp.StatusCode != http.StatusOK:
		resp.Body.Close()
		return nil, fmt.Errorf("%s answered %s", address, resp.Status)
	}
	return resp.Body, nil
}

// Latest reads what the newest release says of itself. ErrNone (wrapped)
// says nothing has been released yet.
func (s Source) Latest(ctx context.Context) (*Release, error) {
	body, err := s.open(ctx, s.base()+"/latest/download/"+Manifest)
	if errors.Is(err, errNotThere) {
		// A place with no release has no newest one, and so no file there.
		return nil, fmt.Errorf("%s: %w", s.base(), ErrNone)
	}
	if err != nil {
		return nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, manifestMost+1))
	if err != nil {
		return nil, fmt.Errorf("the newest release's %s did not arrive whole: %w", Manifest, err)
	}
	if len(data) > manifestMost {
		return nil, fmt.Errorf("the newest release's %s is longer than %d bytes, and is not read", Manifest, manifestMost)
	}
	return Parse(data)
}
