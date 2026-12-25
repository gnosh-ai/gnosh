package update

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// place is a stand-in for the address releases are published at: it
// serves one release, its release.json at /latest/download/ and its files
// under /download/<tag>/.
type place struct {
	t     *testing.T
	srv   *httptest.Server
	files map[string][]byte
	asked []string
}

func newPlace(t *testing.T) *place {
	t.Helper()
	p := &place{t: t, files: map[string][]byte{}}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.asked = append(p.asked, r.URL.Path)
		data, ok := p.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *place) source() Source { return Source{Base: p.srv.URL + "/releases"} }

// publish makes program the release's program for platform, packed, and
// returns the release as its release.json then reads.
func (p *place) publish(version string, platform string, program []byte) *Release {
	p.t.Helper()
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	_, _ = z.Write(program)
	_ = z.Close()
	sum := sha256.Sum256(program)
	number, err := ParseVersion(version)
	if err != nil {
		p.t.Fatal(err)
	}
	r := &Release{
		Number:   number,
		Semver:   version,
		Count:    2,
		Commit:   "0123456789abcdef0123456789abcdef01234567",
		Time:     time.Date(2026, 12, 8, 7, 29, 0, 0, time.UTC),
		Released: time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC),
		Changes:  []string{"The newest change", "The one before it"},
		Files: map[string]File{platform: {
			Name: "gnosh-" + platform + ".gz", Size: int64(len(program)), SHA256: hex.EncodeToString(sum[:]), Packed: int64(packed.Len()),
		}},
	}
	p.files["/releases/download/"+r.Tag()+"/gnosh-"+platform+".gz"] = packed.Bytes()
	p.say(r)
	return r
}

// say makes r what the newest release says of itself.
func (p *place) say(r *Release) {
	p.t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		p.t.Fatal(err)
	}
	p.files["/releases/latest/download/"+Manifest] = data
}

func TestLatest(t *testing.T) {
	p := newPlace(t)
	if _, err := p.source().Latest(context.Background()); !errors.Is(err, ErrNone) {
		t.Fatalf("with nothing released, Latest said %v, want ErrNone", err)
	}
	want := p.publish("1.1.0", "linux-amd64", []byte("the program"))
	got, err := p.source().Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Number != (Version{1, 1, 0}) || got.Count != 2 || got.Tag() != "v1.1.0" || got.Commit != want.Commit || !got.Time.Equal(want.Time) || len(got.Changes) != 2 {
		t.Errorf("Latest read %+v", got)
	}
	if f := got.Files["linux-amd64"]; f != want.Files["linux-amd64"] {
		t.Errorf("Latest read the program as %+v, want %+v", f, want.Files["linux-amd64"])
	}
	if page := p.source().Page(got); page != p.srv.URL+"/releases/tag/v1.1.0" {
		t.Errorf("the release's page is %s", page)
	}
	if (Source{}).base() != Home {
		t.Errorf("a Source with no address asks %s, want %s", (Source{}).base(), Home)
	}

	// A release.json too long to be one is not read.
	p.files["/releases/latest/download/"+Manifest] = bytes.Repeat([]byte(" "), manifestMost+1)
	if _, err := p.source().Latest(context.Background()); err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Errorf("a release.json past the limit: %v", err)
	}
	// A server in trouble is said as it answered.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()
	if _, err := (Source{Base: srv.URL}).Latest(context.Background()); err == nil || !strings.Contains(err.Error(), "502") {
		t.Errorf("a server that answers 502: %v", err)
	}
}

func TestParseRefuses(t *testing.T) {
	good := func() map[string]any {
		return map[string]any{
			"version": 3,
			"semver":  "1.2.0",
			"commit":  "0123456789abcdef0123456789abcdef01234567",
			"time":    "2026-12-08T07:29:00Z",
			"changes": []string{"A change"},
			"files": map[string]any{"linux-amd64": map[string]any{
				"name": "gnosh-linux-amd64.gz", "size": 10, "packed": 8, "sha256": strings.Repeat("ab", 32),
			}},
		}
	}
	file := func(m map[string]any) map[string]any {
		return m["files"].(map[string]any)["linux-amd64"].(map[string]any)
	}
	data, _ := json.Marshal(good())
	if r, err := Parse(data); err != nil || r.Number != (Version{1, 2, 0}) || r.Count != 3 || r.Tag() != "v1.2.0" {
		t.Fatalf("the good release.json is read as %+v: %v", r, err)
	}
	for _, c := range []struct {
		name string
		edit func(map[string]any)
		want string
	}{
		{"no count", func(m map[string]any) { m["version"] = 0 }, "does not say which release it is"},
		{"no version, and not the first release", func(m map[string]any) { delete(m, "semver") }, "names no version"},
		{"a version of two numbers", func(m map[string]any) { m["semver"] = "1.2" }, "is no version of the form 1.2.0"},
		{"a version with a v", func(m map[string]any) { m["semver"] = "v1.2.0" }, "is no version of the form 1.2.0"},
		{"a version with a zero in front", func(m map[string]any) { m["semver"] = "1.02.0" }, "is no version of the form 1.2.0"},
		{"the version that is none", func(m map[string]any) { m["semver"] = "0.0.0" }, "0.0.0 is no release's version"},
		{"a commit that is none", func(m map[string]any) { m["commit"] = "main" }, "no commit hash"},
		{"no time", func(m map[string]any) { delete(m, "time") }, "when its commit was made"},
		{"no program", func(m map[string]any) { m["files"] = map[string]any{} }, "lists no program"},
		{"a machine that is none", func(m map[string]any) {
			m["files"] = map[string]any{"../x": file(m)}
		}, "no kind of machine"},
		{"a name with a path", func(m map[string]any) { file(m)["name"] = "../gnosh" }, "no plain file name"},
		{"a name that hides", func(m map[string]any) { file(m)["name"] = ".gnosh" }, "no plain file name"},
		{"no size", func(m map[string]any) { file(m)["size"] = 0 }, "given as 0 bytes"},
		{"a size past belief", func(m map[string]any) { file(m)["size"] = programMost + 1 }, "bytes"},
		{"a negative length to fetch", func(m map[string]any) { file(m)["packed"] = -1 }, "bytes to fetch"},
		{"a short SHA-256", func(m map[string]any) { file(m)["sha256"] = "abcd" }, "SHA-256"},
		{"a SHA-256 in capitals", func(m map[string]any) { file(m)["sha256"] = strings.Repeat("AB", 32) }, "SHA-256"},
	} {
		m := good()
		c.edit(m)
		data, _ := json.Marshal(m)
		if _, err := Parse(data); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Parse said %v, want an error with %q", c.name, err, c.want)
		}
	}
	if _, err := Parse([]byte("{")); err == nil || !strings.Contains(err.Error(), "could not be read") {
		t.Errorf("half a file: %v", err)
	}
}

func TestNewer(t *testing.T) {
	at := time.Date(2026, 12, 8, 7, 29, 0, 0, time.UTC)
	r := &Release{Number: Version{1, 2, 0}, Time: at}
	for _, c := range []struct {
		name string
		b    Build
		want bool
	}{
		{"the first release", Build{Release: Version{1, 0, 0}, Time: at.Add(-time.Hour)}, true},
		{"the minor release before", Build{Release: Version{1, 1, 0}, Time: at.Add(-time.Hour)}, true},
		{"a patch of the minor release before", Build{Release: Version{1, 1, 9}, Time: at.Add(-time.Hour)}, true},
		{"the release itself", Build{Release: Version{1, 2, 0}, Time: at}, false},
		{"a patch of the release", Build{Release: Version{1, 2, 1}, Time: at.Add(time.Hour)}, false},
		{"the next major release", Build{Release: Version{2, 0, 0}, Time: at.Add(time.Hour)}, false},
		{"a release with a later clock is still judged by its version", Build{Release: Version{1, 1, 0}, Time: at.Add(time.Hour)}, true},
		{"a build of an older commit", Build{Time: at.Add(-time.Second)}, true},
		{"a build of the release's own commit", Build{Time: at}, false},
		{"a build of a later commit", Build{Time: at.Add(time.Second)}, false},
		{"a build that says nothing of itself", Build{}, false},
	} {
		if got := r.Newer(c.b); got != c.want {
			t.Errorf("%s: Newer is %v, want %v", c.name, got, c.want)
		}
	}
}

func TestFetchAndInstall(t *testing.T) {
	p := newPlace(t)
	program := bytes.Repeat([]byte("new gnosh "), 300000) // three megabytes: progress is told
	r := p.publish("1.1.0", "linux-amd64", program)

	dir := t.TempDir()
	exe := filepath.Join(dir, "gnosh")
	if err := os.WriteFile(exe, []byte("old gnosh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if Installed(exe, r.Files["linux-amd64"]) {
		t.Fatal("the old program counts as the release's")
	}
	into, err := Dir(exe)
	if err != nil {
		t.Fatal(err)
	}
	var told []int64
	fetched, err := p.source().Fetch(context.Background(), r, "linux-amd64", into, func(got, of int64) {
		if of != r.Files["linux-amd64"].Packed {
			t.Errorf("progress is told of %d bytes, want %d", of, r.Files["linux-amd64"].Packed)
		}
		told = append(told, got)
	})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(fetched) != into {
		t.Errorf("the program was fetched to %s, not into %s", fetched, into)
	}
	if fi, err := os.Stat(fetched); err != nil || fi.Mode().Perm()&0o077 != 0 {
		t.Errorf("the fetched file is open to others before it is installed: %v %v", fi.Mode(), err)
	}
	if data, _ := os.ReadFile(exe); string(data) != "old gnosh" {
		t.Errorf("fetching changed the program that runs: %q", data)
	}

	kept, err := Install(fetched, exe, "20261208T090000Z")
	if err != nil {
		t.Fatal(err)
	}
	if kept != exe+".before-20261208T090000Z" {
		t.Errorf("the old program is kept as %s", kept)
	}
	if data, _ := os.ReadFile(kept); string(data) != "old gnosh" {
		t.Errorf("what is kept is not the old program: %q", data)
	}
	if data, _ := os.ReadFile(exe); !bytes.Equal(data, program) {
		t.Errorf("the program in place is not the release's (%d bytes)", len(data))
	}
	if fi, _ := os.Stat(exe); fi.Mode().Perm() != 0o755 {
		t.Errorf("the new program's mode is %v, want the old one's 0755", fi.Mode().Perm())
	}
	if !Installed(exe, r.Files["linux-amd64"]) {
		t.Error("the release's program, installed, does not count as it")
	}
	if _, err := os.Stat(fetched); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the fetched file is still there after the install: %v", err)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 2 {
		t.Errorf("the folder holds %d files after the install, want the program and the one kept", len(left))
	}

	// A second install at the same moment keeps the program it replaces
	// under another name: nothing kept is written over.
	again, err := p.source().Fetch(context.Background(), r, "linux-amd64", into, nil)
	if err != nil {
		t.Fatal(err)
	}
	kept2, err := Install(again, exe, "20261208T090000Z")
	if err != nil {
		t.Fatal(err)
	}
	if kept2 != exe+".before-20261208T090000Z-2" {
		t.Errorf("the second program kept is %s", kept2)
	}
	if data, _ := os.ReadFile(kept); string(data) != "old gnosh" {
		t.Errorf("the first program kept was written over: %d bytes", len(data))
	}
}

func TestInstallBehindALink(t *testing.T) {
	p := newPlace(t)
	r := p.publish("1.1.0", "linux-amd64", []byte("new gnosh"))
	real := filepath.Join(t.TempDir(), "gnosh")
	if err := os.WriteFile(real, []byte("old gnosh"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "gnosh")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no links here:", err)
	}
	into, err := Dir(link)
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := filepath.EvalSymlinks(filepath.Dir(real)); into != want {
		t.Errorf("a program behind a link is fetched into %s, want the folder of the file it leads to, %s", into, want)
	}
	fetched, err := p.source().Fetch(context.Background(), r, "linux-amd64", into, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Install(fetched, link, "t"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is no link any more: %v %v", fi, err)
	}
	if data, _ := os.ReadFile(link); string(data) != "new gnosh" {
		t.Errorf("behind the link is %q", data)
	}
	if fi, _ := os.Stat(real); fi.Mode().Perm() != 0o700 {
		t.Errorf("the new program's mode is %v, want the old one's 0700", fi.Mode().Perm())
	}
}

func TestFetchRefuses(t *testing.T) {
	program := []byte("the program a release names")
	for _, c := range []struct {
		name string
		edit func(p *place, r *Release)
		want string
	}{
		{"another program under the release's name", func(p *place, r *Release) {
			other := newPlace(t).publish("1.1.0", "linux-amd64", []byte("the program a release NAMES"))
			f := r.Files["linux-amd64"]
			f.SHA256 = other.Files["linux-amd64"].SHA256
			r.Files["linux-amd64"] = f
		}, "is not the one release 1.1.0 names"},
		{"a longer program", func(p *place, r *Release) {
			f := r.Files["linux-amd64"]
			f.Size--
			r.Files["linux-amd64"] = f
		}, "it is longer"},
		{"a shorter program", func(p *place, r *Release) {
			f := r.Files["linux-amd64"]
			f.Size += 5
			r.Files["linux-amd64"] = f
		}, "bytes came"},
		{"more to fetch than the release names", func(p *place, r *Release) {
			f := r.Files["linux-amd64"]
			f.Packed -= 3
			r.Files["linux-amd64"] = f
		}, ""},
		{"a file that is not packed", func(p *place, r *Release) {
			p.files["/releases/download/v1.1.0/gnosh-linux-amd64.gz"] = program
		}, "not packed as its name says"},
		{"no file", func(p *place, r *Release) {
			delete(p.files, "/releases/download/v1.1.0/gnosh-linux-amd64.gz")
		}, "is not there to fetch"},
	} {
		p := newPlace(t)
		r := p.publish("1.1.0", "linux-amd64", program)
		c.edit(p, r)
		dir := t.TempDir()
		path, err := p.source().Fetch(context.Background(), r, "linux-amd64", dir, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Fetch said %v (%s), want an error with %q", c.name, err, path, c.want)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s: a refused fetch left %d files behind", c.name, len(left))
		}
	}

	p := newPlace(t)
	r := p.publish("1.1.0", "linux-amd64", program)
	if _, err := p.source().Fetch(context.Background(), r, "plan9-mips", t.TempDir(), nil); err == nil || !strings.Contains(err.Error(), "no gnosh for plan9-mips (it has one for: linux-amd64)") {
		t.Errorf("a machine the release has nothing for: %v", err)
	}
	// A file the release does not pack is taken as it is.
	plain := []byte("a program that is not packed")
	sum := sha256.Sum256(plain)
	r.Files["linux-amd64"] = File{Name: "gnosh-linux-amd64", Size: int64(len(plain)), SHA256: hex.EncodeToString(sum[:])}
	p.files["/releases/download/v1.1.0/gnosh-linux-amd64"] = plain
	path, err := p.source().Fetch(context.Background(), r, "linux-amd64", t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); !bytes.Equal(data, plain) {
		t.Errorf("the program that is not packed arrived as %q", data)
	}
}

// A request is sent on only within the place itself: a release's address
// that points somewhere else is not followed there.
func TestFetchFollowsNowhereElse(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the request was followed to another server: %s", r.URL.Path)
	}))
	defer elsewhere.Close()
	here := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest/download/" + Manifest:
			http.Redirect(w, r, "/releases/download/v1.1.0/"+Manifest, http.StatusFound)
		case "/releases/download/v1.1.0/" + Manifest:
			http.Redirect(w, r, elsewhere.URL+"/x", http.StatusFound)
		}
	}))
	defer here.Close()
	_, err := (Source{Base: here.URL + "/releases"}).Latest(context.Background())
	if err == nil || !strings.Contains(err.Error(), "is not followed") {
		t.Errorf("a request sent on to another server: %v", err)
	}

	for _, c := range []struct {
		from, to string
		ok       bool
	}{
		{"https://github.com/a", "https://github.com/b", true},
		{"https://github.com/a", "https://release-assets.githubusercontent.com/b", true},
		{"https://github.com/a", "https://objects.githubusercontent.com/b", true},
		{"https://github.com/a", "http://objects.githubusercontent.com/b", false},
		{"https://github.com/a", "https://githubusercontent.com.example.com/b", false},
		{"https://github.com/a", "https://example.com/b", false},
		{"https://example.com/a", "https://objects.githubusercontent.com/b", false},
		{"http://203.0.113.7:8080/a", "http://203.0.113.7:8080/b", true},
		{"http://203.0.113.7:8080/a", "http://203.0.113.7:8081/b", false},
	} {
		from, _ := http.NewRequest(http.MethodGet, c.from, nil)
		to, _ := http.NewRequest(http.MethodGet, c.to, nil)
		if err := follow(to, []*http.Request{from}); (err == nil) != c.ok {
			t.Errorf("from %s on to %s: %v, want followed=%v", c.from, c.to, err, c.ok)
		}
	}
	from, _ := http.NewRequest(http.MethodGet, "https://github.com/a", nil)
	if err := follow(from, make([]*http.Request, 10)); err == nil {
		t.Error("the eleventh address is followed")
	}
}

func TestState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kept", "update.json")
	if s := ReadState(path); !s.Checked.IsZero() || s.Latest != nil || s.Skipped != "" {
		t.Errorf("with no file the state is %+v", s)
	}
	p := newPlace(t)
	r := p.publish("1.4.0", "linux-amd64", []byte("x"))
	at := time.Date(2026, 12, 9, 1, 2, 3, 0, time.UTC)
	if err := (State{Checked: at, Latest: r, Skipped: "1.3.0"}).Write(path); err != nil {
		t.Fatal(err)
	}
	s := ReadState(path)
	if !s.Checked.Equal(at) || s.Skipped != "1.3.0" || s.Latest == nil || s.Latest.Number != (Version{1, 4, 0}) || s.Latest.Files["linux-amd64"] != r.Files["linux-amd64"] {
		t.Errorf("the state read back is %+v", s)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("writing the state left %d files, want the one", len(left))
	}
	if info, err := os.Lstat(path); err != nil {
		t.Error(err)
	} else if info.Mode() != 0o600 {
		t.Errorf("the state is %v, want 0600", info.Mode())
	}
	// A file that holds a release no release.json could hold names
	// nothing to fetch; what the person said to pass over is kept.
	if err := os.WriteFile(path, []byte(`{"checked":"2026-12-09T01:02:03Z","skipped":"1.3.0","latest":{"version":5,"semver":"1.4.0","commit":"x","files":{"linux-amd64":{"name":"../../gnosh"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := ReadState(path); s.Latest != nil || s.Skipped != "1.3.0" {
		t.Errorf("a file that names a program outside the release is read as %+v", s)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := ReadState(path); !s.Checked.IsZero() || s.Latest != nil {
		t.Errorf("a file that is not one is read as %+v", s)
	}
	// Where it cannot be written, that is said, what is in its place
	// stands and nothing is left beside it.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := (State{Checked: at}).Write(path); err == nil || !strings.Contains(err.Error(), "could not be kept in "+path) {
		t.Errorf("a state written where a folder is: %v", err)
	}
	if _, err := os.Stat(filepath.Join(path, "inside")); err != nil {
		t.Errorf("what was in the state's place is not as it was: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 1 {
		t.Errorf("a write that failed left %v", left)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"version":1,"commit":"0123456789abcdef0123456789abcdef01234567","time":"2026-12-08T07:29:00Z","changes":["x"],"files":{"linux-amd64":{"name":"gnosh-linux-amd64.gz","size":1,"sha256":"` + strings.Repeat("0", 64) + `"}}}`))
	f.Add([]byte(`{"version":2,"semver":"1.1.0","commit":"0123456789abcdef0123456789abcdef01234567","time":"2026-12-08T07:29:00Z","changes":["x"],"files":{"linux-amd64":{"name":"gnosh-linux-amd64.gz","size":1,"sha256":"` + strings.Repeat("0", 64) + `"}}}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"files":{"../x":{"name":"/etc/passwd"}}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		r, err := Parse(data)
		if err != nil {
			return
		}
		if r.Count < 1 || r.Number.IsZero() || r.Time.IsZero() || len(r.Files) == 0 {
			t.Fatalf("Parse let through %+v", r)
		}
		for platform, file := range r.Files {
			if strings.ContainsAny(platform+file.Name, `/\`) || strings.HasPrefix(file.Name, ".") || file.Size < 1 || len(file.SHA256) != 64 {
				t.Fatalf("Parse let through the program %q: %+v", platform, file)
			}
		}
	})
}
